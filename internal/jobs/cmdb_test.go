package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// relationsDropWriter 模拟关系批 sending 后断连：请求已发出（服务端可能已生效）
// 但客户端收不到回执——Submit 返回错误，回执状态按协议只能判 unknown。
type relationsDropWriter struct{ inner domain.Writer }

func (w *relationsDropWriter) Check(ctx context.Context, target domain.Target, use domain.ModelUse) error {
	return w.inner.Check(ctx, target, use)
}

func (w *relationsDropWriter) Submit(ctx context.Context, target domain.Target, batch domain.Batch) (domain.Receipt, error) {
	receipt, err := w.inner.Submit(ctx, target, batch)
	if batch.Kind == domain.BatchRelation {
		return domain.Receipt{}, fmt.Errorf("模拟 sending 后断连")
	}
	return receipt, err
}

// submit 简化提交：固定 digest。
func (e *env) submit(req domain.RunRequest) (storage.RunRow, error) {
	if req.IdempotencyDigest == "" {
		req.IdempotencyDigest = digestOf([]byte(req.Kind + strings.Join(req.Sources, ",")))
	}
	return e.runner.Submit(context.Background(), req)
}

// collection 提交一次独立采集并等待完成（M2a 同步执行）。
func (e *env) collect() storage.RunRow {
	e.t.Helper()
	run, err := e.submit(domain.RunRequest{
		Kind: "collection", TriggerType: "manual", ActorID: "u-admin",
		TargetID: e.targetID, Sources: []string{"cmdb"}, Entry: "manual",
	})
	if err != nil {
		e.t.Fatalf("提交采集: %v", err)
	}
	final := e.wait(run.ID)
	if final.Status != "succeeded" {
		e.t.Fatalf("采集应成功: %s %s %s", final.Status, final.ErrorCode, final.Summary)
	}
	return final
}

// trial 提交一次试算并返回最终运行行。
func (e *env) trial(sources ...string) storage.RunRow {
	e.t.Helper()
	run, err := e.submit(domain.RunRequest{
		Kind: "trial", TriggerType: "manual", ActorID: "u-designer",
		TargetID: e.targetID, Sources: sources, Entry: "input",
	})
	if err != nil {
		e.t.Fatalf("提交试算: %v", err)
	}
	return e.wait(run.ID)
}

// syncManual 提交公共入口同步。
func (e *env) syncManual() (storage.RunRow, error) {
	run, err := e.submit(domain.RunRequest{
		Kind: "sync", TriggerType: "manual", ActorID: "u-operator",
		TargetID: e.targetID, Entry: "manual", ConfirmWorkspace: "ymall-test",
	})
	if err != nil {
		return storage.RunRow{}, err
	}
	return e.wait(run.ID), nil
}

// syncFromTrial 以试算确认入口提交同步。
func (e *env) syncFromTrial(trialID string) (storage.RunRow, error) {
	run, err := e.submit(domain.RunRequest{
		Kind: "sync", TriggerType: "manual", ActorID: "u-operator",
		TargetID: e.targetID, Entry: "input", TrialID: trialID,
		ConfirmWorkspace: "ymall-test",
	})
	if err != nil {
		return storage.RunRow{}, err
	}
	return e.wait(run.ID), nil
}

// wait 轮询等待运行进入终态（受理后异步执行，有界等待 10 秒）。
func (e *env) wait(runID string) storage.RunRow {
	e.t.Helper()
	run, ok := eventually(e.t, 10*time.Second, func() (storage.RunRow, bool) {
		run, err := e.store.RunByID(context.Background(), e.targetID, runID)
		if err != nil {
			e.t.Fatalf("读取运行 %s: %v", runID, err)
		}
		return run, run.Status != "queued" && run.Status != "running"
	})
	if !ok {
		e.t.Fatalf("运行 %s 未在期限内进入终态: %s/%s", runID, run.Status, run.Phase)
	}
	return run
}

// eventually 有界轮询：cond 返回 true 时返回其结果；超时返回最后一次结果与 false。
func eventually[T any](t *testing.T, limit time.Duration, cond func() (T, bool)) (T, bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		v, ok := cond()
		if ok {
			return v, true
		}
		if time.Now().After(deadline) {
			return v, false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestCMDBNormal 是计划文档 M2 的首断言：固定样本 7 实体、7 关系、跳过 1；
// 试算零远端写入；确认入口重新采集并完整写入 ymall-test。
func TestCMDBNormal(t *testing.T) {
	e := newEnv(t)

	// 独立采集 → 快照落库。
	e.collect()
	snap, err := e.store.CurrentSnapshot(context.Background(), e.targetID, "cmdb")
	if err != nil {
		t.Fatalf("读取快照: %v", err)
	}
	if snap.Generation != 1 {
		t.Fatalf("首次采集代次应为 1: %d", snap.Generation)
	}

	// 试算：读现有快照，零远端写入。
	trial := e.trial("cmdb")
	testkit.Expect(t, trial.Status, "succeeded")
	testkit.Expect(t, trial.WriteState, "none")
	entities, relations, issues := e.graphOutput(trial.ID)
	testkit.Expect(t, []int{len(entities), len(relations), skippedOf(issues)}, []int{7, 7, 1})
	testkit.Expect(t, e.remoteWrites(), 0) // AC4：试算零写
	// 试算可确认（来源集合等于启用集合、无阻断、模型在线）。
	summary := parseSummary(t, trial.Summary)
	testkit.Expect(t, summary["eligible"], true)

	// 确认入口（entry=input）正式执行：重新采集后写入。
	syncRun, err := e.syncFromTrial(trial.ID)
	if err != nil {
		t.Fatalf("确认同步: %v", err)
	}
	testkit.Expect(t, syncRun.Status, "succeeded")
	testkit.Expect(t, syncRun.WriteState, "complete")
	// AC6：请求序 = query（check 阶段读模型）→ entities:write → relations:write，每批 100。
	paths := requestPaths(e.umodel.Requests())
	writePaths := []string{}
	for _, p := range paths {
		if strings.HasSuffix(p, ":write") {
			writePaths = append(writePaths, p)
		}
	}
	testkit.Expect(t, len(writePaths), 2)
	testkit.Expect(t, strings.HasSuffix(writePaths[0], "entities:write"), true)
	testkit.Expect(t, strings.HasSuffix(writePaths[1], "relations:write"), true)
	testkit.Expect(t, e.umodel.EntityCount(), 7)
	batches, err := e.store.WriteBatchList(context.Background(), syncRun.ID)
	if err != nil {
		t.Fatalf("读取批次: %v", err)
	}
	testkit.Expect(t, len(batches), 2)
	for _, b := range batches {
		testkit.Expect(t, b.Planned, 7)
		testkit.Expect(t, b.Confirmed, 7)
		if !strings.Contains(b.RequestKey, "ymall-test|"+syncRun.ID) {
			t.Fatalf("幂等键应包含工作空间与任务: %s", b.RequestKey)
		}
	}
	// AC7：全部确认成功推进基线。
	baseline, err := e.store.Baseline(context.Background(), e.targetID)
	if err != nil {
		t.Fatalf("读取基线: %v", err)
	}
	testkit.Expect(t, baseline, syncRun.ID)

	// AC13 核对载体：回读核对 matched（实体 ID 集合与关系三元组与计划一致）。
	readback := readbackOfSummary(t, syncRun.Summary)
	testkit.Expect(t, readback["status"], "matched")
	testkit.Expect(t, int(toFloat(readback["planned_entities"])), 7)
	testkit.Expect(t, int(toFloat(readback["readback_entities"])), 7)
}

// TestCMDBTrialMissingAppCode：缺 app_code 试算报错且远端写入数为 0（AC2）。
func TestCMDBTrialMissingAppCode(t *testing.T) {
	e := newEnv(t)
	e.cmdb.SetDropAppCode(true)
	e.collect()

	trial := e.trial("cmdb")
	summary := parseSummary(t, trial.Summary)
	testkit.Expect(t, summary["eligible"], false)
	testkit.Expect(t, int(toFloat(summary["errors"])), 1)
	// 错误指明设备与字段。
	_, _, issues := e.graphOutput(trial.ID)
	found := false
	for _, i := range issues {
		if i.Level == "error" && i.Code == "REQUIRED_FIELD" && strings.Contains(i.Path, "app_code") {
			found = true
			if !strings.Contains(i.Record, "54") {
				t.Fatalf("必填错误应指明设备: %+v", i)
			}
		}
	}
	if !found {
		t.Fatalf("应有 app_code 必填错误: %v", issues)
	}
	testkit.Expect(t, e.remoteWrites(), 0)

	// 确认被拒：无阻断错误才有资格（F-04）。
	if _, err := e.syncFromTrial(trial.ID); err == nil {
		t.Fatal("含阻断错误的试算不可确认")
	} else if !strings.Contains(err.Error(), "TRIAL_STALE") {
		t.Fatalf("应返回 TRIAL_STALE: %v", err)
	}

	// 正式任务同样阻断：write_state=none、零写入。
	syncRun, err := e.syncManual()
	if err != nil {
		t.Fatalf("提交同步: %v", err)
	}
	testkit.Expect(t, syncRun.Status, "failed")
	testkit.Expect(t, syncRun.WriteState, "none")
	testkit.Expect(t, syncRun.ErrorCode, "CONVERSION_FAILED")
	testkit.Expect(t, e.remoteWrites(), 0)
}

// TestCMDBModelOffline：模型离线 check 失败且远端写入数为 0（AC3/F-05）。
func TestCMDBModelOffline(t *testing.T) {
	e := newEnv(t)
	e.collect()
	e.umodel.SetQueryFail(true)

	syncRun, err := e.syncManual()
	if err != nil {
		t.Fatalf("提交同步: %v", err)
	}
	testkit.Expect(t, syncRun.Status, "failed")
	testkit.Expect(t, syncRun.ErrorCode, "MODEL_UNAVAILABLE")
	testkit.Expect(t, syncRun.WriteState, "none")
	testkit.Expect(t, e.remoteWrites(), 0)
	// 基线未建立。
	if _, err := e.store.Baseline(context.Background(), e.targetID); err == nil {
		t.Fatal("失败同步不应推进基线")
	}
}

// F-04 三失效均 409 TRIAL_STALE（AC5）：快照更新、执行配置变更、模型不兼容。
func TestCMDBTrialStale(t *testing.T) {
	e := newEnv(t)
	e.collect()

	// 试算资格依赖启用来源集合等于试算来源集合：先保存 mapping 推进执行修订前，
	// 试算应可确认。
	trial := e.trial("cmdb")
	testkit.Expect(t, trial.Status, "succeeded")

	// 失效一：重新采集产生新快照。
	e.collect()
	if _, err := e.syncFromTrial(trial.ID); err == nil || !strings.Contains(err.Error(), "TRIAL_STALE") {
		t.Fatalf("重新采集后确认应 409 TRIAL_STALE: %v", err)
	}

	// 失效二：保存 mapping 推进 execution_revision（重新试算后再验证）。
	trial2 := e.trial("cmdb")
	if err := e.store.Tx(context.Background(), func(tx *sql.Tx) error {
		_, err := e.store.AdvanceRevisionTx(tx, e.targetID, 1, true)
		return err
	}); err != nil {
		t.Fatalf("推进修订: %v", err)
	}
	if _, err := e.syncFromTrial(trial2.ID); err == nil || !strings.Contains(err.Error(), "TRIAL_STALE") {
		t.Fatalf("执行修订变化后确认应 TRIAL_STALE: %v", err)
	}

	// 失效三：线上模型兼容指纹变化（模拟服务返回修改过的模型）。
	trial3 := e.trial("cmdb")
	snap, err := e.store.LatestModelSnapshot(context.Background(), e.targetID)
	if err != nil {
		t.Fatalf("读取模型副本: %v", err)
	}
	if err := e.store.Tx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO model_snapshots (id, target_id, fingerprint, compatibility, document, read_at)
			VALUES ('ms-changed', ?, 'fp-drift', 'compat-drift', ?, ?)
			ON CONFLICT(target_id, fingerprint) DO UPDATE SET read_at = excluded.read_at`,
			e.targetID, snap.Document, testNow.Unix()+10)
		return err
	}); err != nil {
		t.Fatalf("写入漂移模型副本: %v", err)
	}
	if _, err := e.syncFromTrial(trial3.ID); err == nil || !strings.Contains(err.Error(), "TRIAL_STALE") {
		t.Fatalf("模型不兼容确认应 TRIAL_STALE: %v", err)
	}
}

// TestCMDBRelationsBatchUnknown：关系批 sending 后断连——run 终态 unknown、
// 批次落 unknown、不自动重发、基线不动（Tester 黑盒实证的固化为单测）。
func TestCMDBRelationsBatchUnknown(t *testing.T) {
	e := newEnv(t)
	e.collect()
	e.runner.Writer = &relationsDropWriter{inner: e.runner.Writer}

	syncRun, err := e.syncManual()
	if err != nil {
		t.Fatalf("提交同步: %v", err)
	}
	testkit.Expect(t, syncRun.Status, "unknown")
	testkit.Expect(t, syncRun.WriteState, "unknown")
	testkit.Expect(t, syncRun.ErrorCode, "WRITE_UNKNOWN")

	// 批次状态：实体批已确认，关系批 unknown（failed_seq 指向关系批）。
	batches, err := e.store.WriteBatchList(context.Background(), syncRun.ID)
	if err != nil {
		t.Fatalf("读取批次: %v", err)
	}
	testkit.Expect(t, len(batches), 2)
	testkit.Expect(t, batches[0].State, "accepted")
	testkit.Expect(t, batches[1].State, "unknown")
	summary := parseSummary(t, syncRun.Summary)
	testkit.Expect(t, int(toFloat(summary["failed_seq"])), 2)

	// 不自动重发：relations:write 恰好发出一次。
	relWrites := 0
	for _, r := range e.umodel.Requests() {
		if strings.HasSuffix(r.Path, "relations:write") {
			relWrites++
		}
	}
	testkit.Expect(t, relWrites, 1)

	// 基线不动：unknown 轮不推进基线。
	if _, err := e.store.Baseline(context.Background(), e.targetID); err == nil {
		t.Fatal("unknown 轮不应推进基线")
	}
}

// TestCMDBJobBusy：活动任务唯一——已有 queued 任务时再次提交返回 JOB_BUSY。
func TestCMDBJobBusy(t *testing.T) {
	e := newEnv(t)
	// 插入一个 queued 运行占用唯一活动任务位（run_target 触发器要求目标活动且修订匹配）。
	if err := e.store.Tx(context.Background(), func(tx *sql.Tx) error {
		ctx := map[string]any{"workspace": "ymall-test", "environment": "prod", "domain": "aiops",
			"sources": []string{"cmdb"}, "batch_size": 100}
		return e.store.InsertRunTx(tx, storage.RunRow{
			ID: "run-busy", TargetID: e.targetID, Kind: "sync", TriggerType: "manual",
			ActorID: "u-admin", Revision: 1, ExecutionRevision: 1,
			Context: string(mustJSON(ctx)), Status: "queued", Phase: "queued",
			WriteState: "none", Summary: "{}", CreatedAt: testNow.Unix(),
		}, nil)
	}); err != nil {
		t.Fatalf("插入 queued 运行: %v", err)
	}
	if _, err := e.submit(domain.RunRequest{
		Kind: "sync", TriggerType: "manual", ActorID: "u-operator",
		TargetID: e.targetID, Entry: "manual", ConfirmWorkspace: "ymall-test",
	}); err == nil || !strings.Contains(err.Error(), "JOB_BUSY") {
		t.Fatalf("应返回 JOB_BUSY: %v", err)
	}
}

// TestCMDBIdempotentReplay：同键同内容重放返回首次受理信息，未新增任务；
// 受理后立即重放（运行尚未终态）同样不二次驱动。
func TestCMDBIdempotentReplay(t *testing.T) {
	e := newEnv(t)
	e.collect()
	drivesBefore := e.collectDrives()
	req := domain.RunRequest{
		Kind: "trial", TriggerType: "manual", ActorID: "u-designer",
		TargetID: e.targetID, Sources: []string{"cmdb"}, Entry: "input",
		IdempotencyKey: "trial-click-1", IdempotencyDigest: "digest-1",
	}
	first, err := e.runner.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("首次提交: %v", err)
	}
	// 受理后立即重放（非终态）：返回首次受理的运行，不重复驱动。
	replayEarly, err := e.runner.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("非终态重放: %v", err)
	}
	testkit.Expect(t, replayEarly.ID, first.ID)
	final := e.wait(first.ID)
	testkit.Expect(t, final.Status, "succeeded")
	testkit.Expect(t, e.collectDrives(), drivesBefore) // 试算与重放都不驱动采集

	replay, err := e.runner.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("重放: %v", err)
	}
	testkit.Expect(t, replay.ID, first.ID)
	testkit.Expect(t, e.collectDrives(), drivesBefore)

	// 同键不同内容 → 409 KEY_REUSED。
	req.IdempotencyDigest = "digest-2"
	if _, err := e.runner.Submit(context.Background(), req); err == nil || !strings.Contains(err.Error(), "KEY_REUSED") {
		t.Fatalf("同键不同内容应 KEY_REUSED: %v", err)
	}
}

// collectDrives 统计采集驱动次数（每次采集恰请求一次设备列表第 1 页）。
func (e *env) collectDrives() int {
	n := 0
	for _, req := range e.cmdb.Requests() {
		if req.Path == "/api/v1/devices" && strings.Contains(req.Query, "page=1") {
			n++
		}
	}
	return n
}

// TestCMDBConcurrentSameKey：并发同键双提交——双方均受理同一运行，恰一个
// runs 行、恰一次采集驱动（Major-4：受理后异步执行，重放不得重复驱动）。
func TestCMDBConcurrentSameKey(t *testing.T) {
	e := newEnv(t)
	e.collect() // 试算依据：先有快照
	submit := func() storage.RunRow {
		e.t.Helper()
		run, err := e.runner.Submit(context.Background(), domain.RunRequest{
			Kind: "trial", TriggerType: "manual", ActorID: "u-designer",
			TargetID: e.targetID, Sources: []string{"cmdb"}, Entry: "input",
			IdempotencyKey: "same-key", IdempotencyDigest: "digest-1",
		})
		if err != nil {
			e.t.Fatalf("并发提交: %v", err)
		}
		return run
	}
	var wg sync.WaitGroup
	runs := make([]storage.RunRow, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			runs[i] = submit()
		}(i)
	}
	wg.Wait()
	testkit.Expect(t, runs[0].ID, runs[1].ID)

	var count int
	if err := e.store.Read().QueryRow(`SELECT count(*) FROM runs WHERE kind = 'trial'`).Scan(&count); err != nil {
		t.Fatalf("统计 runs: %v", err)
	}
	testkit.Expect(t, count, 1) // 恰一个运行行（e.collect 的采集行不计）
	final := e.wait(runs[0].ID)
	testkit.Expect(t, final.Status, "succeeded")
}

// TestCMDBSingleDriveWhenNotQueued：同一运行被并发驱动两次（BeginRunTx 行数
// 校验场景）——恰一次采集驱动，禁止与胜方竞争终态（Major-4 变异靶）。
func TestCMDBSingleDriveWhenNotQueued(t *testing.T) {
	e := newEnv(t)
	e.collect()
	drivesBefore := e.collectDrives()
	run := storage.RunRow{
		ID: "run-once", TargetID: e.targetID, Kind: "collection", TriggerType: "manual",
		ActorID: "u-admin", Revision: 1, ExecutionRevision: 1,
		Context: string(mustJSON(map[string]any{
			"workspace": "ymall-test", "environment": "prod", "domain": "aiops",
			"sources": []string{"cmdb"}, "batch_size": 100, "revision": 1, "execution_revision": 1,
		})), Status: "queued", Phase: "queued",
		WriteState: "none", Summary: "{}", CreatedAt: testNow.Unix(),
	}
	if err := e.store.Tx(context.Background(), func(tx *sql.Tx) error {
		return e.store.InsertRunTx(tx, run, nil)
	}); err != nil {
		t.Fatalf("预置 queued 运行: %v", err)
	}

	var wg sync.WaitGroup
	outcomes := make([]storage.RunRow, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			row, err := e.runner.execute(context.Background(), run, domain.RunRequest{})
			if err != nil {
				e.t.Errorf("并发 execute: %v", err)
			}
			outcomes[i] = row
		}(i)
	}
	wg.Wait()

	final := e.wait(run.ID)
	testkit.Expect(t, final.Status, "succeeded")
	testkit.Expect(t, e.collectDrives(), drivesBefore+1) // 仅胜方驱动一次
}

// TestCMDBReadbackMismatch：回读缺一个实体——核对记录 mismatched 且列出缺失
// 清单，终态与基线不受影响（仅核对，不替代基线）。
func TestCMDBReadbackMismatch(t *testing.T) {
	e := newEnv(t)
	e.collect()
	// 写入完成后回读前难以精确插桩：直接让回读查询省略一个已写入实体。
	missingID := ""
	syncManual := func() storage.RunRow {
		e.t.Helper()
		run, err := e.submit(domain.RunRequest{
			Kind: "sync", TriggerType: "manual", ActorID: "u-operator",
			TargetID: e.targetID, Entry: "manual", ConfirmWorkspace: "ymall-test",
		})
		if err != nil {
			e.t.Fatalf("提交同步: %v", err)
		}
		return e.wait(run.ID)
	}

	// 首轮正常成功，取得应用实体 ID 作为回读省略目标。
	first := syncManual()
	testkit.Expect(t, first.Status, "succeeded")
	entities, _, _ := e.graphOutput(first.ID)
	for _, en := range entities {
		if typ, _ := en["__entity_type__"].(string); typ == "aiops.application" {
			id, _ := en["__entity_id__"].(string)
			missingID = id
		}
	}
	if missingID == "" {
		t.Fatal("夹具应产生应用实体")
	}
	e.umodel.SetQueryOmitEntity(missingID)

	second := syncManual()
	// 终态与基线不受回读不一致影响。
	testkit.Expect(t, second.Status, "succeeded")
	testkit.Expect(t, second.WriteState, "complete")
	baseline, err := e.store.Baseline(context.Background(), e.targetID)
	if err != nil {
		t.Fatalf("读取基线: %v", err)
	}
	testkit.Expect(t, baseline, second.ID)

	readback := readbackOfSummary(t, second.Summary)
	testkit.Expect(t, readback["status"], "mismatched")
	missing, _ := readback["missing_entities"].([]any)
	if len(missing) != 1 || missing[0] != missingID {
		t.Fatalf("mismatch 清单应恰含缺失实体 %s: %v", missingID, missing)
	}
}

func readbackOfSummary(t *testing.T, summary string) map[string]any {
	t.Helper()
	var parsed struct {
		Readback map[string]any `json:"readback"`
	}
	if err := jsonUnmarshal([]byte(summary), &parsed); err != nil {
		t.Fatalf("解析 summary: %v", err)
	}
	if parsed.Readback == nil {
		t.Fatalf("summary 应含 readback 核对记录: %s", summary)
	}
	return parsed.Readback
}

// TestCMDBCollectionFailureKeepsOldSnapshot：采集失败整轮停止，旧快照保留。
func TestCMDBCollectionFailureKeepsOldSnapshot(t *testing.T) {
	e := newEnv(t)
	e.collect()
	old, err := e.store.CurrentSnapshot(context.Background(), e.targetID, "cmdb")
	if err != nil {
		t.Fatalf("读取旧快照: %v", err)
	}

	e.cmdb.SetPage500(true)
	run, err := e.submit(domain.RunRequest{
		Kind: "collection", TriggerType: "manual", ActorID: "u-admin",
		TargetID: e.targetID, Sources: []string{"cmdb"},
	})
	if err != nil {
		t.Fatalf("提交采集: %v", err)
	}
	final := e.wait(run.ID)
	testkit.Expect(t, final.Status, "failed")
	testkit.Expect(t, final.WriteState, "none")
	cur, err := e.store.CurrentSnapshot(context.Background(), e.targetID, "cmdb")
	if err != nil {
		t.Fatalf("读取当前快照: %v", err)
	}
	testkit.Expect(t, cur.ID, old.ID) // T2 失败回滚保留旧 current
}

// TestCMDBBatchRejectedPartial：writer 明确拒绝 → sync 级 partial（REQ-4 补显式断言）。
// write_state=partial、第 11… 批停发（relations 批保持 planned）、基线不推进。
func TestCMDBBatchRejectedPartial(t *testing.T) {
	e := newEnv(t)
	e.collect()
	// 应用实体（设备 54）的 display_name 在远端明确拒绝：accepted!=批大小 → ReceiptRejected。
	e.umodel.SetFailRecord("display_name", "电子商城")

	syncRun, err := e.syncManual()
	if err != nil {
		t.Fatalf("提交同步: %v", err)
	}
	testkit.Expect(t, syncRun.Status, "partial")
	testkit.Expect(t, syncRun.WriteState, "partial")
	testkit.Expect(t, syncRun.ErrorCode, "BATCH_REJECTED")

	// 批次：实体批 rejected（远端确认 6 条），关系批停发保持 planned。
	batches, err := e.store.WriteBatchList(context.Background(), syncRun.ID)
	if err != nil {
		t.Fatalf("读取批次: %v", err)
	}
	testkit.Expect(t, len(batches), 2)
	testkit.Expect(t, batches[0].State, "rejected")
	testkit.Expect(t, batches[0].Confirmed, 6)
	testkit.Expect(t, batches[0].ErrorCode, "BATCH_REJECTED")
	testkit.Expect(t, batches[1].State, "planned")
	testkit.Expect(t, batches[1].Confirmed, 0)

	// 停发：relations:write 一次都没有发出。
	relWrites := 0
	for _, r := range e.umodel.Requests() {
		if strings.HasSuffix(r.Path, "relations:write") {
			relWrites++
		}
	}
	testkit.Expect(t, relWrites, 0)

	// 基线不推进。
	if _, err := e.store.Baseline(context.Background(), e.targetID); err == nil {
		t.Fatal("partial 轮不应推进基线")
	}
}

// TestCMDBTrialSourceNotEnabled：未启用来源的单源试算分支（REQ-4 补显式断言）——
// 试算照常读现有快照完成（succeeded、write_state=none、零远端写），但
// eligible=false、stale_reasons=[sources_not_enabled]，确认入口被 409 拒绝。
func TestCMDBTrialSourceNotEnabled(t *testing.T) {
	e := newEnv(t)
	e.collect()

	// 启用来源清空（settings 新修订），试算来源仍是 cmdb。
	if err := e.store.Tx(context.Background(), func(tx *sql.Tx) error {
		_, err := e.store.AdvanceRevisionTx(tx, e.targetID, 1, false)
		return err
	}); err != nil {
		t.Fatalf("推进修订: %v", err)
	}
	e.putConfig("settings", "", "", map[string]any{
		"domain": "aiops", "formal": false, "batch_size": 100,
		"history_retention_days": 90, "enabled_sources": []string{},
		"umodel_auth": "none", "umodel_timeout_seconds": 5, "umodel_retries": 0,
	}, 2)

	trial := e.trial("cmdb")
	testkit.Expect(t, trial.Status, "succeeded")
	testkit.Expect(t, trial.WriteState, "none")
	summary := parseSummary(t, trial.Summary)
	testkit.Expect(t, summary["eligible"], false)
	reasons, _ := summary["stale_reasons"].([]any)
	if len(reasons) != 1 || reasons[0] != "sources_not_enabled" {
		t.Fatalf("stale_reasons 应为 [sources_not_enabled]: %v", summary)
	}
	testkit.Expect(t, e.remoteWrites(), 0)

	// 确认入口：资格不满足 → 409 TRIAL_STALE。
	if _, err := e.syncFromTrial(trial.ID); err == nil || !strings.Contains(err.Error(), "TRIAL_STALE") {
		t.Fatalf("未启用来源的试算不可确认: %v", err)
	}
}

func skippedOf(issues []domain.Issue) int {
	n := 0
	for _, i := range issues {
		if i.Code == "RELATION_SKIPPED" {
			n++
		}
	}
	return n
}

func parseSummary(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := jsonUnmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("解析 summary: %v", err)
	}
	return m
}

func toFloat(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func requestPaths(reqs []umodelReq) []string {
	out := make([]string, 0, len(reqs))
	for _, r := range reqs {
		out = append(out, r.Path)
	}
	return out
}

var _ = sql.ErrNoRows // 占位：保持 database/sql import（事务辅助在 harness 中使用）
