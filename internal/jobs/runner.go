package jobs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// Runner 是统一任务入口与执行驱动（架构 §3）。M2a 在调用方请求内同步执行；
// 活动任务唯一由 runs 表 single_job 唯一索引兜底。
type Runner struct {
	Store      *storage.Store
	Secrets    secretManager
	Connectors map[string]domain.Connector
	Reader     modelReader
	Writer     domain.Writer
	Now        func() time.Time
	Logger     *slog.Logger
}

// secretManager 是运行器需要的凭据解密能力（internal/secret.Manager 满足）。
type secretManager interface {
	Decrypt(keyID, aad string, nonce, ciphertext []byte) ([]byte, error)
}

// modelReader 是运行器需要的模型读取能力（internal/model.Reader 满足）。
type modelReader interface {
	Read(ctx context.Context, targetID string, target domain.Target) (domain.Model, bool, error)
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runner) log() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.Default()
}

// Submit 统一准入（T1 单短事务）：幂等检查、活动任务唯一、目标活动状态、
// confirm_workspace 匹配、试算资格；冻结配置修订、模型兼容指纹、来源集与
// 批大小后插入 runs 与 run_sources。M2a 在返回前同步执行任务。
func (r *Runner) Submit(ctx context.Context, in domain.RunRequest) (storage.RunRow, error) {
	now := r.now()
	if in.IdempotencyScope == "" {
		in.IdempotencyScope = "jobs:" + in.TargetID + ":" + in.Kind
	}

	var accepted storage.RunRow
	err := r.Store.Tx(ctx, func(tx *sql.Tx) error {
		store := r.Store
		// 1. 幂等：24 小时内同 scope+key 且内容一致返回首次受理；不一致 409 KEY_REUSED。
		if in.IdempotencyKey != "" {
			digest, _, response, err := store.IdempotencyGetTx(tx, in.IdempotencyScope, in.IdempotencyKey)
			if err == nil {
				if digest != in.IdempotencyDigest {
					return keyReused()
				}
				var replay struct {
					RunID string `json:"run_id"`
				}
				_ = json.Unmarshal([]byte(response), &replay)
				row, err := store.RunByIDAnyTx(tx, replay.RunID)
				if err == nil {
					accepted = row
					return nil
				}
			} else if err != storage.ErrNotFound {
				return fmt.Errorf("jobs: 读取幂等记录: %w", err)
			}
		}
		// 2. 活动任务唯一。
		if _, err := store.ActiveRunTx(tx); err == nil {
			return jobBusy()
		} else if err != storage.ErrNotFound {
			return fmt.Errorf("jobs: 检查活动任务: %w", err)
		}
		// 3. 目标活动状态与身份。
		target, err := store.TargetByIDTx(tx, in.TargetID)
		if err != nil {
			if err == storage.ErrNotFound {
				return notFound("目标")
			}
			return fmt.Errorf("jobs: 读取目标: %w", err)
		}
		if !target.Active {
			return targetInactive()
		}
		if (in.Kind == "sync" || in.Kind == "trial") && in.Entry != "" && in.ConfirmWorkspace != "" {
			if in.ConfirmWorkspace != target.Workspace {
				return invalidScope("confirm_workspace 与目标工作空间不一致")
			}
		}

		// 4. 冻结设置与模型兼容指纹。
		settingsBody, _, err := store.LatestConfigTx(tx, in.TargetID, "settings", "", "", target.Revision)
		if err != nil && err != storage.ErrNotFound {
			return fmt.Errorf("jobs: 读取设置: %w", err)
		}
		var settings struct {
			BatchSize      int      `json:"batch_size"`
			EnabledSources []string `json:"enabled_sources"`
		}
		if settingsBody != nil {
			_ = json.Unmarshal(settingsBody, &settings)
		}
		if settings.BatchSize < 1 {
			settings.BatchSize = 100
		}
		var compatibility, fingerprint string
		if snap, err := store.LatestModelSnapshotTx(tx, in.TargetID); err == nil {
			compatibility, fingerprint = snap.Compatibility, snap.Fingerprint
		} else if err != storage.ErrNotFound {
			return fmt.Errorf("jobs: 读取模型副本: %w", err)
		}

		frozen := frozenContext{
			Workspace: target.Workspace, Environment: target.Environment, Domain: target.Domain,
			BatchSize: settings.BatchSize, Entry: in.Entry,
			Revision: target.Revision, ExecutionRevision: target.ExecutionRevision,
			Compatibility: compatibility, ModelFingerprint: fingerprint,
			ConnectionDigests: map[string]string{},
		}

		// 5. 来源集合与试算依据。
		switch in.Kind {
		case "collection":
			if len(in.Sources) != 1 {
				return invalidScope("独立采集一次只允许一个来源")
			}
			frozen.Sources = in.Sources
		case "trial":
			if len(in.Sources) < 1 {
				return invalidScope("试算至少需要一个来源")
			}
			frozen.Sources = in.Sources
			// 试算读现有快照：T1 即冻结参与快照与代次（确认入口据此判定失效）。
			for _, source := range frozen.Sources {
				snap, err := store.CurrentSnapshotTx(tx, in.TargetID, source)
				if err != nil {
					if err == storage.ErrNotFound {
						return invalidScope("来源 " + source + " 没有可用快照，先执行采集")
					}
					return fmt.Errorf("jobs: 读取快照: %w", err)
				}
				frozen.Trial.SnapshotIDs = append(frozen.Trial.SnapshotIDs, snap.ID)
				frozen.Trial.Generations = append(frozen.Trial.Generations, snap.Generation)
			}
		case "sync":
			switch in.Entry {
			case "manual":
				if in.TrialID != "" {
					return invalidScope("公共入口不引用试算")
				}
				frozen.Sources = settings.EnabledSources
				if len(frozen.Sources) == 0 {
					return invalidScope("没有启用来源，不能同步")
				}
			case "input":
				if in.TrialID == "" {
					return invalidScope("输入页入口必须引用试算")
				}
				if len(in.Sources) > 0 {
					return invalidScope("正式请求禁止传 sources")
				}
				trialRow, err := store.RunByIDAnyTx(tx, in.TrialID)
				if err != nil {
					if err == storage.ErrNotFound {
						return notFound("试算")
					}
					return fmt.Errorf("jobs: 读取试算: %w", err)
				}
				if trialRow.TargetID != in.TargetID {
					return notFound("试算")
				}
				if trialRow.Kind != "trial" || trialRow.Status != "succeeded" {
					return invalidScope("引用的试算未成功完成")
				}
				var trialCtx frozenContext
				if err := json.Unmarshal([]byte(trialRow.Context), &trialCtx); err != nil {
					return fmt.Errorf("jobs: 解析试算上下文: %w", err)
				}
				var trialSummary struct {
					Eligible bool     `json:"eligible"`
					Stale    []string `json:"stale_reasons"`
				}
				_ = json.Unmarshal([]byte(trialRow.Summary), &trialSummary)
				// F-04：确认入口先查有效性；三失效（快照/代次、执行配置、兼容模型）均 409。
				stale := map[string]any{}
				if !trialSummary.Eligible {
					stale["reason"] = "trial_not_eligible"
				}
				if trialCtx.ExecutionRevision != target.ExecutionRevision {
					stale["execution_revision"] = target.ExecutionRevision
				}
				if trialCtx.Compatibility != compatibility {
					stale["model"] = "compatibility_changed"
				}
				for i, source := range trialCtx.Sources {
					snap, err := store.CurrentSnapshotTx(tx, in.TargetID, source)
					if err != nil {
						stale[source] = "no_snapshot"
						break
					}
					if i < len(trialCtx.Trial.SnapshotIDs) && snap.ID != trialCtx.Trial.SnapshotIDs[i] {
						stale[source] = "snapshot_updated"
						break
					}
					if i < len(trialCtx.Trial.Generations) && snap.Generation != trialCtx.Trial.Generations[i] {
						stale[source] = "generation_changed"
						break
					}
				}
				if len(stale) > 0 {
					return trialStale(stale)
				}
				frozen.Sources = trialCtx.Sources
				frozen.Trial.RunID = trialRow.ID
				frozen.Trial.SnapshotIDs = trialCtx.Trial.SnapshotIDs
				frozen.Trial.Generations = trialCtx.Trial.Generations
				frozen.Trial.ExecutionRevision = trialCtx.ExecutionRevision
				frozen.Trial.Compatibility = trialCtx.Compatibility
			default:
				return invalidScope("entry 只允许 manual 或 input")
			}
		default:
			return invalidScope("任务种类只允许 collection、trial、sync")
		}

		// 连接摘要冻结（代次判定依据）。
		for _, source := range frozen.Sources {
			connBody, _, err := store.LatestConfigTx(tx, in.TargetID, "connection", source, "", target.Revision)
			if err != nil && err != storage.ErrNotFound {
				return fmt.Errorf("jobs: 读取连接配置: %w", err)
			}
			frozen.ConnectionDigests[source] = connectionDigest(connBody)
		}

		// 6. 插入 runs 与 run_sources。
		runID := domain.NewID()
		run := storage.RunRow{
			ID: runID, TargetID: in.TargetID, Kind: in.Kind,
			TriggerType: triggerOf(in.TriggerType), ActorID: in.ActorID,
			TrialID: in.TrialID, Revision: target.Revision,
			ExecutionRevision: target.ExecutionRevision,
			Compatibility:     compatibility, ModelFingerprint: fingerprint,
			Context: frozen.toJSON(), Status: "queued", Phase: "queued",
			WriteState: "none", Summary: "{}", CreatedAt: now.Unix(),
		}
		sources := []storage.RunSourceRow{}
		for _, source := range frozen.Sources {
			sources = append(sources, storage.RunSourceRow{
				RunID: runID, TargetID: in.TargetID, Source: source,
				Generation: 1, Detail: "{}",
			})
		}
		if err := store.InsertRunTx(tx, run, sources); err != nil {
			return fmt.Errorf("jobs: 插入运行: %w", err)
		}

		// 7. 登记幂等受理。
		if in.IdempotencyKey != "" {
			response, _ := json.Marshal(map[string]any{
				"run_id": runID, "target_id": in.TargetID, "status": run.Status,
			})
			if err := store.PutIdempotencyTx(tx, in.IdempotencyScope, in.IdempotencyKey,
				in.IdempotencyDigest, 202, string(response), now.Add(24*time.Hour).Unix()); err != nil {
				return fmt.Errorf("jobs: 登记幂等: %w", err)
			}
		}
		accepted = run
		return nil
	})
	if err != nil {
		return storage.RunRow{}, err
	}
	if accepted.Status == "succeeded" || accepted.Status == "failed" || accepted.Status == "partial" || accepted.Status == "unknown" {
		// 幂等重放：直接返回首次受理的运行，不再执行。
		return accepted, nil
	}
	// M2a：受理后同步执行。
	return r.execute(ctx, accepted, in)
}

func triggerOf(t string) string {
	if t == "schedule" || t == "retry" {
		return t
	}
	return "manual"
}

// execute 驱动任务执行路径：受理冻结 → 采集 → 转换合成 → 复核提交 → 收尾。
func (r *Runner) execute(ctx context.Context, run storage.RunRow, in domain.RunRequest) (storage.RunRow, error) {
	if err := r.Store.Tx(ctx, func(tx *sql.Tx) error { return r.Store.BeginRunTx(tx, run.ID, r.now().Unix()) }); err != nil {
		return run, fmt.Errorf("jobs: 启动运行: %w", err)
	}
	switch run.Kind {
	case "collection":
		return r.executeCollection(ctx, run)
	case "trial":
		return r.executeTrial(ctx, run)
	case "sync":
		return r.executeSync(ctx, run)
	default:
		return r.finishFailed(ctx, run, "INVALID_SCOPE", fmt.Errorf("未知任务种类 %s", run.Kind))
	}
}

// finishFailed 写入失败终态（write_state=none：能证明没有任何远端提交）。
func (r *Runner) finishFailed(ctx context.Context, run storage.RunRow, code string, cause error) (storage.RunRow, error) {
	summary, _ := json.Marshal(map[string]any{"error": cause.Error()})
	err := r.Store.Tx(ctx, func(tx *sql.Tx) error {
		return r.Store.FinishRunTx(tx, run.ID, "failed", "none", string(summary), code, r.now().Unix())
	})
	if err != nil {
		return run, err
	}
	r.log().Warn("任务失败", "run_id", run.ID, "kind", run.Kind, "code", code, "err", cause)
	updated, readErr := r.Store.RunByID(ctx, run.TargetID, run.ID)
	if readErr != nil {
		return run, nil
	}
	return updated, nil
}

// step 追加运行步骤。
func (r *Runner) step(ctx context.Context, tx *sql.Tx, runID string, seq int, phase string, source string, status string, detail map[string]any) {
	body, _ := json.Marshal(detail)
	if err := r.Store.InsertRunStepTx(tx, storage.RunStepRow{
		RunID: runID, Seq: seq, Phase: phase, Source: source,
		StartedAt: r.now().Unix(), Status: status, Detail: string(body),
	}); err != nil {
		r.log().Warn("记录运行步骤失败", "run_id", runID, "err", err)
	}
}

// collectSource 采集一个来源并按 T2 发布快照：采集在事务外，落库同事务。
// 返回发布后的快照行；失败返回错误并保留旧快照（另开事务记录失败步骤）。
func (r *Runner) collectSource(ctx context.Context, runID, targetID, source string, f frozenContext, seq int) (storage.SnapshotRow, error) {
	configs, err := loadSourceConfigs(ctx, r.Store, targetID, f, source)
	if err != nil {
		return storage.SnapshotRow{}, err
	}
	connector, ok := r.Connectors[source]
	if !ok {
		return storage.SnapshotRow{}, fmt.Errorf("来源 %s 没有已注册的连接器", source)
	}
	creds, err := getCredentials(ctx, r.Store, r.Secrets, targetID, source)
	if err != nil {
		return storage.SnapshotRow{}, err
	}
	generation, _, err := r.Store.NextGeneration(ctx, targetID, source, f.ConnectionDigests[source])
	if err != nil {
		return storage.SnapshotRow{}, err
	}
	windowEnd := r.now()
	req := domain.CollectRequest{
		Source:      source,
		Connection:  configs.Connection,
		Credentials: creds,
		Generation:  generation,
		WindowEnd:   windowEnd,
	}
	snap, err := connector.Collect(ctx, req)
	if err != nil {
		// 另开事务记录失败步骤（T2 失败处理）。
		_ = r.Store.Tx(ctx, func(tx *sql.Tx) error {
			r.step(ctx, tx, runID, seq, "collect", source, "failed", map[string]any{"error": err.Error()})
			return r.Store.UpsertRunSourceTx(tx, storage.RunSourceRow{
				RunID: runID, TargetID: targetID, Source: source,
				Generation: generation, OK: boolPtr(false), Detail: fmt.Sprintf("%q", err.Error()),
			})
		})
		return storage.SnapshotRow{}, sourceFailed(source, err)
	}

	meta, _ := json.Marshal(map[string]any{
		"connection_digest": f.ConnectionDigests[source],
		"counts":            recordCounts(snap),
		"window_end":        windowEnd.Unix(),
	})
	catalog, _ := json.Marshal(snap.Catalog)
	payload, err := gzipSnapshot(snap)
	if err != nil {
		return storage.SnapshotRow{}, err
	}
	row := storage.SnapshotRow{
		ID: domain.NewID(), TargetID: targetID, Source: source,
		Generation: generation, ObservedAt: snap.ObservedAt,
		Catalog: string(catalog), Meta: string(meta), Payload: payload, Current: true,
	}
	counts := recordCounts(snap)
	total := 0
	for _, n := range counts {
		total += n
	}
	if err := r.Store.Tx(ctx, func(tx *sql.Tx) error {
		if err := r.Store.PublishSnapshotTx(tx, row); err != nil {
			return err
		}
		r.step(ctx, tx, runID, seq, "collect", source, "succeeded", map[string]any{"counts": counts})
		return r.Store.UpsertRunSourceTx(tx, storage.RunSourceRow{
			RunID: runID, TargetID: targetID, Source: source,
			SnapshotID: row.ID, Generation: generation,
			ObservedAt: &row.ObservedAt, OK: boolPtr(true), Count: &total, Detail: "{}",
		})
	}); err != nil {
		return storage.SnapshotRow{}, fmt.Errorf("jobs: 发布 %s 快照: %w", source, err)
	}
	return row, nil
}

func recordCounts(snap domain.RawSnapshot) map[string]int {
	counts := map[string]int{}
	for _, kind := range snap.RecordKinds() {
		counts[kind] = snap.Count(kind)
	}
	return counts
}

func boolPtr(v bool) *bool { return &v }

// loadSnapshotPayload 解压快照载荷。
func loadSnapshotPayload(row storage.SnapshotRow) (storage.SnapshotPayload, error) {
	var p storage.SnapshotPayload
	if err := storage.DecodeGzipJSON(row.Payload, &p); err != nil {
		return p, err
	}
	return p, nil
}

// batchDigest 计算批次内容的稳定摘要。
func batchDigest(records []map[string]any) string {
	raw, _ := json.Marshal(records)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// sortedSources 按固定顺序排列来源（cmdb、log、metric、trace、alert）。
func sortedSources(sources []string) []string {
	out := append([]string(nil), sources...)
	rank := map[string]int{}
	for i, s := range domain.Sources() {
		rank[s] = i
	}
	sort.Slice(out, func(i, j int) bool { return rank[out[i]] < rank[out[j]] })
	return out
}

// joinIDs 逗号连接 ID 列表（错误信息用）。
func joinIDs(ids []string) string { return strings.Join(ids, ",") }

// gzipAny 序列化并压缩任意产物。
func gzipAny(v any) ([]byte, error) {
	return storage.GzipJSON(v)
}

// gzipSnapshot 压缩快照载荷。
func gzipSnapshot(snap domain.RawSnapshot) ([]byte, error) {
	return storage.GzipJSON(storage.SnapshotPayload{Records: snap.Records, Hints: snap.Hints})
}

// digestOf 计算产物摘要。
func digestOf(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// modelTarget 从目标行组装写入目标（地址、工作空间、环境与 domain）。
func (r *Runner) modelTarget(targetID string) (domain.Target, error) {
	target, err := r.Store.TargetByID(context.Background(), targetID)
	if err != nil {
		return domain.Target{}, fmt.Errorf("jobs: 读取目标: %w", err)
	}
	return domain.Target{
		Endpoint: target.Endpoint, Workspace: target.Workspace,
		Environment: target.Environment, DomainName: target.Domain,
	}, nil
}
