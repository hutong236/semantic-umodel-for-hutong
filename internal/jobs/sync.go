package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// executeSync 正式同步：重新采集全部启用来源（任一失败整轮停，write_state=none）
// → 转换合成 → 复核提交（在线核对）→ T3 固化计划 → T4 按序分批提交 → T5 收尾。
func (r *Runner) executeSync(ctx context.Context, run storage.RunRow) (storage.RunRow, error) {
	f, err := loadFrozenContext(run.Context)
	if err != nil {
		return r.finishFailed(ctx, run, "INVALID_CONTEXT", err)
	}

	// 1. 采集：重新采集全部冻结来源。
	snapshots := map[string]storage.SnapshotRow{}
	seq := 1
	for _, source := range sortedSources(f.Sources) {
		row, err := r.collectSource(ctx, run.ID, run.TargetID, source, f, seq)
		if err != nil {
			return r.finishFailed(ctx, run, "SOURCE_FAILED", err)
		}
		snapshots[source] = row
		seq++
	}

	// 2. 模型在线读取（同步执行前独立在线复查，写请求前零远端副作用）。
	m, cached, err := r.readModelForSync(ctx, run)
	if err != nil {
		return r.finishFailed(ctx, run, "MODEL_UNAVAILABLE", err)
	}
	if cached {
		return r.finishFailed(ctx, run, "MODEL_UNAVAILABLE",
			fmt.Errorf("同步执行前模型必须在线复核，当前仅有缓存副本"))
	}

	// 3. 转换与合成（基于本轮重新采集的快照）。
	result, err := r.buildPlan(ctx, run, f, snapshots, m)
	if err != nil {
		return r.finishFailed(ctx, run, "CONVERSION_FAILED", err)
	}
	if result.Errors > 0 {
		return r.finishFailed(ctx, run, "CONVERSION_FAILED",
			fmt.Errorf("转换存在 %d 个阻断错误，本轮不合成、不写入", result.Errors))
	}

	// 3. 复核提交：写入前在线核对映射引用（首个写请求前失败）。
	if err := r.checkBeforeWrite(ctx, run, f, m, result); err != nil {
		if jerr, ok := err.(*Error); ok {
			return r.finishFailed(ctx, run, jerr.Code, err)
		}
		return r.finishFailed(ctx, run, "MODEL_CHANGED", err)
	}

	// 4. 差异视图。
	diffView := r.buildDiffView(ctx, run, f, &result.Graph)

	// 5. T3：固化产物与全部 planned 批次，验证引用后方可发请求。
	if err := r.planBatches(ctx, run, f, result, diffView); err != nil {
		return r.finishFailed(ctx, run, "PLAN_FAILED", err)
	}

	// 6. T4：按序发送（sending 标记 → 事务外请求 → 新事务记录回执）。
	writeState, errorCode, failedSeq := r.submitBatches(ctx, run)

	// 6.5 回读核对（AC13 核对载体）：全部批次确认成功后按实体 ID 集合与关系
	// 三元组读回远端图，与 T3 计划集对比；结果只记入 summary.readback，
	// 回读失败或不一致不影响终态与基线（仅核对，不替代基线）。
	var readback map[string]any
	if writeState == "complete" {
		readback = r.verifyReadback(ctx, run, result.Graph)
	}

	// 7. T5：全部确认才 succeeded + 推进基线；否则 partial/unknown 且基线不动。
	return r.finishSync(ctx, run, f, result, writeState, errorCode, failedSeq, readback)
}

func (r *Runner) readModelForSync(ctx context.Context, run storage.RunRow) (domain.Model, bool, error) {
	target, err := r.modelTarget(ctx, run.TargetID)
	if err != nil {
		return domain.Model{}, false, err
	}
	m, cached, err := r.Reader.Read(ctx, run.TargetID, target)
	if err != nil {
		return domain.Model{}, false, errModelUnavailable(err)
	}
	return m, cached, nil
}

// checkBeforeWrite 构建 ModelUse 并调用 Writer.Check。
func (r *Runner) checkBeforeWrite(ctx context.Context, run storage.RunRow, f frozenContext, m domain.Model, result planResult) error {
	use := modelUseOf(f, m, result.Graph)
	target, err := r.modelTarget(ctx, run.TargetID)
	if err != nil {
		return err
	}
	return r.Writer.Check(ctx, target, use)
}

// modelUseOf 从冻结规则与计划图提取实际引用：实体集、字段与关系端点。
func modelUseOf(f frozenContext, m domain.Model, graph domain.Graph) domain.ModelUse {
	use := domain.ModelUse{Fields: map[string][]string{}}
	seenSet := map[string]bool{}
	seenField := map[string]bool{}
	for _, e := range graph.Entities {
		typ, _ := e["__entity_type__"].(string)
		if !seenSet[typ] {
			seenSet[typ] = true
			use.EntitySets = append(use.EntitySets, typ)
		}
		for name := range e {
			if stringsStartsWith(name, "__") || name == "id" || name == "environment" ||
				name == "source" || name == "observed_sources" {
				continue
			}
			key := typ + "|" + name
			if !seenField[key] {
				seenField[key] = true
				use.Fields[typ] = append(use.Fields[typ], name)
			}
		}
	}
	seenRel := map[string]bool{}
	for _, rel := range graph.Relations {
		src, _ := rel["__src_entity_type__"].(string)
		dst, _ := rel["__dest_entity_type__"].(string)
		typ, _ := rel["__relation_type__"].(string)
		key := src + "|" + typ + "|" + dst
		if !seenRel[key] {
			seenRel[key] = true
			use.Relations = append(use.Relations, domain.RelationElem{Src: src, Type: typ, Dst: dst})
		}
	}
	sortStrings(use.EntitySets)
	for k := range use.Fields {
		sortStrings(use.Fields[k])
	}
	return use
}

func sortStrings(list []string) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j] < list[j-1]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

func stringsStartsWith(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

// planBatches 在 T3 事务内固化产物与全部 planned 批次。
func (r *Runner) planBatches(ctx context.Context, run storage.RunRow, f frozenContext, result planResult, diffView map[string]any) error {
	// 产物固化。
	if err := r.storeOutputs(ctx, run, f, result, diffView); err != nil {
		return err
	}
	// 批次计划：动态模型元素（M2a 无）→ 实体批 → 关系批，每批默认 100。
	seq := 0
	requestKey := func(kind string, records []map[string]any) string {
		return result.Graph.Workspace + "|" + run.ID + "|" + kind + "|" + fmtInt(seq) + "|" + batchDigest(records)
	}
	err := r.Store.Tx(ctx, func(tx *sql.Tx) error {
		for _, kind := range []string{domain.BatchEntities, domain.BatchRelation} {
			records := result.Graph.Entities
			if kind == domain.BatchRelation {
				records = result.Graph.Relations
			}
			for start := 0; start < len(records); start += f.BatchSize {
				end := min(start+f.BatchSize, len(records))
				batch := records[start:end]
				seq++
				if err := r.Store.InsertWriteBatchTx(tx, storage.WriteBatchRow{
					RunID: run.ID, Seq: seq, Kind: kind, State: "planned",
					RequestKey: requestKey(kind, batch), Digest: batchDigest(batch),
					Planned: len(batch),
				}); err != nil {
					return err
				}
			}
		}
		if seq == 0 {
			return fmt.Errorf("计划集为空，不能提交")
		}
		return nil
	})
	if err != nil {
		return err
	}
	r.log().Info("批次计划固化", "run_id", run.ID, "planned_batches", seq)
	return nil
}

// submitBatches 按 T4 顺序发送：发送前标记 sending，响应后新事务记录回执。
// 第一处失败或未知即停（rejected→partial 停发后续；unknown→unknown）。
func (r *Runner) submitBatches(ctx context.Context, run storage.RunRow) (writeState string, errorCode string, failedSeq int) {
	batches, err := r.Store.WriteBatchList(ctx, run.ID)
	if err != nil {
		return "none", "PLAN_FAILED", 0
	}
	confirmed := 0
	target, err := r.modelTarget(ctx, run.TargetID)
	if err != nil {
		return "none", "MODEL_UNAVAILABLE", 0
	}
	for _, b := range batches {
		// T4a：sending 标记（短事务）。
		if err := r.Store.Tx(ctx, func(tx *sql.Tx) error {
			return r.Store.MarkBatchSendingTx(tx, run.ID, b.Seq, r.now().Unix())
		}); err != nil {
			return "unknown", "WRITE_UNKNOWN", b.Seq
		}
		// 发送（事务外）。
		records := []map[string]any{}
		kind := b.Kind
		// 批次内容从产物重建（write_batches 只存摘要）。
		records, err = r.batchRecords(ctx, run, b)
		if err != nil {
			return "unknown", "WRITE_UNKNOWN", b.Seq
		}
		receipt, submitErr := r.Writer.Submit(ctx, target, domain.Batch{
			Kind: kind, Seq: b.Seq, Records: records,
			IdempotencyKey: b.RequestKey,
		})
		// T4b：新事务记录回执。
		state := "unknown"
		confirmedCount := 0
		errCode := ""
		switch {
		case submitErr != nil:
			state, errCode = "unknown", "WRITE_UNKNOWN"
		case receipt.State == domain.ReceiptConfirmed:
			state, confirmedCount = "accepted", receipt.Accepted
		case receipt.State == domain.ReceiptRejected:
			state, confirmedCount, errCode = "rejected", receipt.Accepted, "BATCH_REJECTED"
		default:
			state, confirmedCount, errCode = "unknown", receipt.Accepted, "WRITE_UNKNOWN"
		}
		if state == "accepted" && confirmedCount != b.Planned {
			state, errCode = "unknown", "WRITE_UNKNOWN"
		}
		if settleErr := r.Store.Tx(ctx, func(tx *sql.Tx) error {
			return r.Store.SettleBatchTx(tx, run.ID, b.Seq, state, confirmedCount, errCode, r.now().Unix())
		}); settleErr != nil {
			return "unknown", "WRITE_UNKNOWN", b.Seq
		}
		confirmed += confirmedCount
		switch state {
		case "rejected":
			return "partial", "BATCH_REJECTED", b.Seq
		case "unknown":
			return "unknown", "WRITE_UNKNOWN", b.Seq
		}
	}
	return "complete", "", 0
}

// batchRecords 从产物重建批次内容（write_batches 只存摘要）。
func (r *Runner) batchRecords(ctx context.Context, run storage.RunRow, b storage.WriteBatchRow) ([]map[string]any, error) {
	return r.sliceForBatch(ctx, run.TargetID, run.ID, b)
}

// sliceForBatch 按批次序号切出对应记录（批次序号在 T3 计划时即固定）。
func (r *Runner) sliceForBatch(ctx context.Context, targetID, runID string, b storage.WriteBatchRow) ([]map[string]any, error) {
	_, codec, content, err := r.Store.RunOutput(ctx, targetID, runID, "graph")
	if err != nil {
		return nil, err
	}
	if codec != "gzip" {
		return nil, fmt.Errorf("jobs: graph 产物 codec 异常")
	}
	var graph struct {
		Entities  []map[string]any `json:"entities"`
		Relations []map[string]any `json:"relations"`
	}
	if err := storage.DecodeGzipJSON(content, &graph); err != nil {
		return nil, err
	}
	// 批次大小从 runs.context 读取。
	run, err := r.Store.RunByID(ctx, targetID, runID)
	if err != nil {
		return nil, err
	}
	f, err := loadFrozenContext(run.Context)
	if err != nil {
		return nil, err
	}
	// 重建计划时的切分：seq 从 1 连续，跨种类连续。
	batchesBefore := b.Seq - 1
	idx := 0
	for _, kind := range []string{domain.BatchEntities, domain.BatchRelation} {
		records := graph.Entities
		if kind == domain.BatchRelation {
			records = graph.Relations
		}
		n := (len(records) + f.BatchSize - 1) / f.BatchSize
		if kind == b.Kind {
			local := batchesBefore - idx
			if local < 0 || local >= n {
				return nil, fmt.Errorf("jobs: 批次 %d 与计划不一致", b.Seq)
			}
			start := local * f.BatchSize
			end := min(start+f.BatchSize, len(records))
			return records[start:end], nil
		}
		idx += n
	}
	return nil, fmt.Errorf("jobs: 批次种类 %s 不在计划内", b.Kind)
}

// finishSync T5 收尾：终态、必要时推进基线、写齐统计（含回读核对记录）。
func (r *Runner) finishSync(ctx context.Context, run storage.RunRow, f frozenContext, result planResult, writeState, errorCode string, failedSeq int, readback map[string]any) (storage.RunRow, error) {
	status := map[string]string{
		"complete": "succeeded",
		"partial":  "partial",
		"unknown":  "unknown",
	}[writeState]
	summary := map[string]any{
		"entity_counts":   entityCounts(result.Graph),
		"relation_counts": relationCounts(result.Graph),
		"skipped":         result.Skipped,
		"warnings":        result.Warnings,
		"model_read_at":   r.modelReadAt(ctx, run.TargetID),
	}
	if readback != nil {
		summary["readback"] = readback
	}
	err := r.Store.Tx(ctx, func(tx *sql.Tx) error {
		batches, err := r.Store.WriteBatchListTx(tx, run.ID)
		if err != nil {
			return err
		}
		confirmedBatches := 0
		confirmedRecords := 0
		for _, b := range batches {
			if b.State == "accepted" {
				confirmedBatches++
				confirmedRecords += b.Confirmed
			}
		}
		summary["planned_batches"] = len(batches)
		summary["confirmed_batches"] = confirmedBatches
		summary["confirmed_records"] = confirmedRecords
		if failedSeq > 0 {
			summary["failed_seq"] = failedSeq
		}
		body, _ := json.Marshal(summary)
		if err := r.Store.FinishRunTx(tx, run.ID, status, writeState, string(body), errorCode, r.now().Unix()); err != nil {
			return err
		}
		if writeState == "complete" {
			if err := r.Store.UpsertBaselineTx(tx, run.TargetID, run.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return run, err
	}
	r.log().Info("同步收尾", "run_id", run.ID, "status", status, "write_state", writeState)
	return r.Store.RunByID(ctx, run.TargetID, run.ID)
}

func fmtInt(n int) string {
	return fmt.Sprintf("%d", n)
}

// modelReaderAdapter 使 model.Reader 满足 modelReader 接口（编译期断言）。
var _ modelReader = (*model.Reader)(nil)
