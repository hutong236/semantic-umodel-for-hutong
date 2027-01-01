package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/composition"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/mapping"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// executeCollection 独立采集：单来源采集 + T2 发布快照，write_state=none。
func (r *Runner) executeCollection(ctx context.Context, run storage.RunRow) (storage.RunRow, error) {
	f, err := loadFrozenContext(run.Context)
	if err != nil {
		return r.finishFailed(ctx, run, "INVALID_CONTEXT", err)
	}
	source := f.Sources[0]
	if _, err := r.collectSource(ctx, run.ID, run.TargetID, source, f, 1); err != nil {
		return r.finishFailed(ctx, run, "SOURCE_FAILED", err)
	}
	counts := map[string]any{"source": source}
	summary, _ := json.Marshal(counts)
	if err := r.Store.Tx(ctx, func(tx *sql.Tx) error {
		return r.Store.FinishRunTx(tx, run.ID, "succeeded", "none", string(summary), "", r.now().Unix())
	}); err != nil {
		return run, err
	}
	return r.Store.RunByID(ctx, run.TargetID, run.ID)
}

// executeTrial 试算：读现有快照执行转换与合成并落盘 run_outputs，全程零远端写。
func (r *Runner) executeTrial(ctx context.Context, run storage.RunRow) (storage.RunRow, error) {
	f, err := loadFrozenContext(run.Context)
	if err != nil {
		return r.finishFailed(ctx, run, "INVALID_CONTEXT", err)
	}
	run, err = r.convertAndStore(ctx, run, f, true)
	if err != nil {
		return r.finishFailed(ctx, run, "CONVERSION_FAILED", err)
	}
	return run, nil
}

// planResult 是转换合成的产物。
type planResult struct {
	Graph    domain.Graph
	Issues   []domain.Issue
	Skipped  int
	Warnings int
	Errors   int
	Cached   bool // 模型是否来自缓存副本（试算不可确认）
}

// convertAndStore 执行“读取快照 → 转换 → 合成 → 固化产物”路径（试算与同步共用）。
// trial=true 时模型可用缓存副本（带时间标记，不可确认）；trial=false 时模型必须在线。
func (r *Runner) convertAndStore(ctx context.Context, run storage.RunRow, f frozenContext, trial bool) (storage.RunRow, error) {
	seq := 1
	stepNo := 0
	// 1. 读取快照（试算）或重新采集（同步）。
	snapshots := map[string]storage.SnapshotRow{}
	for _, source := range sortedSources(f.Sources) {
		stepNo++
		if trial {
			row, err := r.Store.CurrentSnapshot(ctx, run.TargetID, source)
			if err != nil {
				return run, fmt.Errorf("来源 %s 没有可用快照，先执行采集", source)
			}
			snapshots[source] = row
			payload, err := loadSnapshotPayload(row)
			if err != nil {
				return run, fmt.Errorf("解压 %s 快照: %w", source, err)
			}
			count := 0
			for _, n := range payload.Records {
				count += len(n)
			}
			if err := r.Store.Tx(ctx, func(tx *sql.Tx) error {
				r.step(ctx, tx, run.ID, seq, "collect", source, "succeeded", map[string]any{"snapshot_id": row.ID, "records": count})
				return r.Store.UpsertRunSourceTx(tx, storage.RunSourceRow{
					RunID: run.ID, TargetID: run.TargetID, Source: source,
					SnapshotID: row.ID, Generation: row.Generation,
					ObservedAt: &row.ObservedAt, OK: boolPtr(true), Count: &count, Detail: "{}",
				})
			}); err != nil {
				return run, err
			}
			seq++
		} else {
			row, err := r.collectSource(ctx, run.ID, run.TargetID, source, f, seq)
			if err != nil {
				return run, err // 采集失败整轮停止，write_state=none
			}
			snapshots[source] = row
			seq++
		}
	}
	// 2. 读模型（试算允许缓存；同步必须在线）。
	target, err := r.modelTarget(ctx, run.TargetID)
	if err != nil {
		return run, err
	}
	m, cached, err := r.Reader.Read(ctx, run.TargetID, target)
	if err != nil {
		return run, errModelUnavailable(err)
	}
	if !trial && cached {
		return run, errModelUnavailable(fmt.Errorf("同步执行前模型必须在线复核，当前仅有缓存副本"))
	}

	// 3. 转换 + 合成（纯函数）。
	result, err := r.buildPlan(ctx, run, f, snapshots, m)
	if err != nil {
		return run, err
	}
	result.Cached = cached

	// 4. 差异（与最近成功基线、引用试算）。
	diffView := r.buildDiffView(ctx, run, f, &result.Graph)

	// 5. 固化产物（T3：无远端副作用）。
	if err := r.storeOutputs(ctx, run, f, result, diffView); err != nil {
		return run, err
	}

	// 6. 终态：试算 succeeded/none；资格另计（输入页确认入口）。
	summary := r.trialSummary(ctx, run, f, result)
	status := "succeeded"
	writeState := "none"
	if !trial {
		// 同步的批次提交在 executeSync 中处理；此处仅试算收尾。
		return run, fmt.Errorf("jobs: convertAndStore 不适用于同步任务")
	}
	if err := r.Store.Tx(ctx, func(tx *sql.Tx) error {
		r.step(ctx, tx, run.ID, seq, "finish", "", "succeeded", map[string]any{})
		return r.Store.FinishRunTx(tx, run.ID, status, writeState, summary, "", r.now().Unix())
	}); err != nil {
		return run, err
	}
	return r.Store.RunByID(ctx, run.TargetID, run.ID)
}

// buildPlan 转换与合成。
func (r *Runner) buildPlan(ctx context.Context, run storage.RunRow, f frozenContext, snapshots map[string]storage.SnapshotRow, m domain.Model) (planResult, error) {
	result := planResult{Issues: []domain.Issue{}}
	candidates := []domain.Candidate{}
	edges := []domain.Edge{}
	for _, source := range sortedSources(f.Sources) {
		row := snapshots[source]
		payload, err := loadSnapshotPayload(row)
		if err != nil {
			return result, fmt.Errorf("解压 %s 快照: %w", source, err)
		}
		configs, err := loadSourceConfigs(ctx, r.Store, run.TargetID, f, source)
		if err != nil {
			return result, err
		}
		snap := domain.RawSnapshot{
			Source:     source,
			ObservedAt: row.ObservedAt,
			Records:    payload.Records,
			Hints:      payload.Hints,
		}
		var c []domain.Candidate
		var e []domain.Edge
		var issues []domain.Issue
		switch source {
		case domain.SourceCMDB:
			snap.BaseURL = configs.Connection.URL
			c, e, issues = mapping.Convert(snap, configs.Rules, m)
		default:
			issues = []domain.Issue{{
				Level: "error", Source: source, Code: "SOURCE_NOT_IMPLEMENTED",
				Message: "来源 " + source + " 的转换尚未实现",
			}}
		}
		candidates = append(candidates, c...)
		edges = append(edges, e...)
		result.Issues = append(result.Issues, issues...)
	}
	comp, err := loadComposition(ctx, r.Store, run.TargetID, f)
	if err != nil {
		return result, err
	}
	comp.ObservedAt = maxObserved(candidates)
	if comp.ObservedAt == 0 {
		comp.ObservedAt = r.now().Unix()
	}
	comp.Now = r.now().Unix()
	graph, composeIssues := composition.Compose(candidates, edges, comp, m)
	result.Issues = append(result.Issues, composeIssues...)
	// 图的 Skipped 清单来自转换层的跳过原因（API 输出用）。
	for _, i := range result.Issues {
		if i.Skip != nil {
			graph.Skipped = append(graph.Skipped, *i.Skip)
		}
		switch i.Level {
		case "error":
			result.Errors++
		case "warning":
			result.Warnings++
		}
		if i.Skip != nil && i.Skip.Silent {
			continue
		}
		if i.Code == "RELATION_SKIPPED" {
			result.Skipped++
		}
	}
	result.Graph = graph
	return result, nil
}

func maxObserved(candidates []domain.Candidate) int64 {
	var max int64
	for _, c := range candidates {
		if c.ObservedAt > max {
			max = c.ObservedAt
		}
	}
	return max
}

// storeOutputs 固化 graph、lineage、diff、issues 产物（run_outputs）。
func (r *Runner) storeOutputs(ctx context.Context, run storage.RunRow, f frozenContext, result planResult, diffView map[string]any) error {
	graphPayload := map[string]any{
		"workspace":   result.Graph.Workspace,
		"environment": result.Graph.Environment,
		"run_id":      run.ID,
		"entities":    result.Graph.Entities,
		"relations":   result.Graph.Relations,
		"elements":    result.Graph.Elements,
		"skipped":     result.Graph.Skipped,
	}
	lineage := map[string]any{}
	for id, fields := range result.Graph.Lineage {
		lineage[id] = fields
	}
	issues := result.Issues
	if issues == nil {
		issues = []domain.Issue{}
	}
	parts := []struct {
		part string
		v    any
	}{
		{"graph", graphPayload},
		{"lineage", lineage},
		{"diff", diffView},
		{"issues", issues},
	}
	return r.Store.Tx(ctx, func(tx *sql.Tx) error {
		for _, p := range parts {
			payload, err := gzipAny(p.v)
			if err != nil {
				return err
			}
			if err := r.Store.PutRunOutputTx(tx, run.ID, run.TargetID, p.part, digestOf(payload), "gzip", payload); err != nil {
				return err
			}
		}
		return nil
	})
}

// buildDiffView 计算与最近成功基线、引用试算两份差异（试算差异仅同步记录）。
func (r *Runner) buildDiffView(ctx context.Context, run storage.RunRow, f frozenContext, graph *domain.Graph) map[string]any {
	view := map[string]any{}
	// 与基线。
	view["baseline"] = r.diffAgainstRun(ctx, run.TargetID, baselineRun(ctx, r, run.TargetID), graph)
	// 与试算（entry=input）。
	if f.Trial.RunID != "" {
		view["trial"] = r.diffAgainstRun(ctx, run.TargetID, f.Trial.RunID, graph)
	} else {
		view["trial"] = nil
	}
	return view
}

func baselineRun(ctx context.Context, r *Runner, targetID string) string {
	runID, err := r.Store.Baseline(ctx, targetID)
	if err != nil {
		return ""
	}
	return runID
}

// diffAgainstRun 与某个历史运行的 graph 比较；无基线 has_baseline=false。
func (r *Runner) diffAgainstRun(ctx context.Context, targetID, refRunID string, graph *domain.Graph) map[string]any {
	if refRunID == "" {
		return map[string]any{"has_baseline": false}
	}
	_, codec, content, err := r.Store.RunOutput(ctx, targetID, refRunID, "graph")
	if err != nil {
		return map[string]any{"has_baseline": false, "available": false}
	}
	if codec != "gzip" {
		return map[string]any{"has_baseline": false}
	}
	var ref struct {
		Entities  []map[string]any `json:"entities"`
		Relations []map[string]any `json:"relations"`
	}
	if err := storage.DecodeGzipJSON(content, &ref); err != nil {
		return map[string]any{"has_baseline": false}
	}
	res := composition.Diff(*graph, &domain.Graph{Entities: ref.Entities, Relations: ref.Relations})
	added, _ := json.Marshal(res.Added)
	removed, _ := json.Marshal(res.Removed)
	changed, _ := json.Marshal(res.Changed)
	return map[string]any{
		"has_baseline":  res.HasBaseline,
		"added":         json.RawMessage(added),
		"removed":       json.RawMessage(removed),
		"changed":       json.RawMessage(changed),
		"added_count":   len(res.Added),
		"removed_count": len(res.Removed),
		"changed_count": len(res.Changed),
	}
}

// trialSummary 组装试算 summary：资格判定（trial-validation Requirement 2）。
func (r *Runner) trialSummary(ctx context.Context, run storage.RunRow, f frozenContext, result planResult) string {
	stale := []string{}
	// 来源集合等于启用集合。
	enabled := r.enabledSources(ctx, run.TargetID, f.Revision)
	if !sameStringSet(f.Sources, enabled) {
		stale = append(stale, "sources_not_enabled")
	}
	// 最近采集成功：每个参与来源都有 current 快照。
	for _, source := range f.Sources {
		if _, err := r.Store.CurrentSnapshot(ctx, run.TargetID, source); err != nil {
			stale = append(stale, "no_snapshot:"+source)
		}
	}
	// 无阻断错误。
	if result.Errors > 0 {
		stale = append(stale, "blocking_errors")
	}
	// 模型在线（缓存试算带时间标记且不可确认）。
	if result.Cached {
		stale = append(stale, "model_cached")
	}
	eligible := len(stale) == 0
	summary, _ := json.Marshal(map[string]any{
		"entity_counts":   entityCounts(result.Graph),
		"relation_counts": relationCounts(result.Graph),
		"skipped":         result.Skipped,
		"warnings":        result.Warnings,
		"errors":          result.Errors,
		"eligible":        eligible,
		"stale_reasons":   stale,
		"model_cached":    result.Cached,
		"model_read_at":   r.modelReadAt(ctx, run.TargetID),
	})
	return string(summary)
}

func (r *Runner) enabledSources(ctx context.Context, targetID string, revision int) []string {
	body, _, err := r.Store.LatestConfig(ctx, targetID, "settings", "", "", revision)
	if err != nil {
		return nil
	}
	var settings struct {
		EnabledSources []string `json:"enabled_sources"`
	}
	_ = json.Unmarshal(body, &settings)
	return settings.EnabledSources
}

func (r *Runner) modelReadAt(ctx context.Context, targetID string) int64 {
	snap, err := r.Store.LatestModelSnapshot(ctx, targetID)
	if err != nil {
		return 0
	}
	return snap.ReadAt
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, v := range a {
		seen[v]++
	}
	for _, v := range b {
		seen[v]--
		if seen[v] < 0 {
			return false
		}
	}
	return true
}

func entityCounts(g domain.Graph) map[string]int {
	counts := map[string]int{}
	for _, e := range g.Entities {
		if typ, ok := e["__entity_type__"].(string); ok {
			counts[typ]++
		}
	}
	return counts
}

func relationCounts(g domain.Graph) map[string]int {
	counts := map[string]int{}
	for _, e := range g.Relations {
		if typ, ok := e["__relation_type__"].(string); ok {
			counts[typ]++
		}
	}
	return counts
}

func errModelUnavailable(err error) error {
	return jobErr(503, "MODEL_UNAVAILABLE", "模型不可读且无本地副本，或仅有缓存副本不能用于写入", map[string]any{"cause": err.Error()})
}
