// handlers_model.go / handlers_runs.go：P/model、P/model/check、P/trials、
// P/sync-runs、P/runs 与 R/* 运行详情。产物按固定任务目标返回脱敏内容；
// results 标注为计划集；历史图不可用返回 410。
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// ---------------------------------------------------------------- P/model

func (rt *Router) handleGetModel(c *gin.Context) {
	targetID := c.Param("target_id")
	target, err := rt.svc.store.TargetByID(c.Request.Context(), targetID)
	if err != nil {
		failOrInternal(c, err)
		return
	}
	m, cached, err := rt.deps.Runner.Reader.Read(c.Request.Context(), targetID, domain.Target{
		Endpoint: target.Endpoint, Workspace: target.Workspace,
		Environment: target.Environment, DomainName: target.Domain,
	})
	if err != nil {
		// 模型完全不可读且无本地副本：503 MODEL_UNAVAILABLE（openapi.yaml 该端点
		// 已声明 503）。有本地副本时 Reader 返回 200 cached=true，不走此分支。
		if errors.Is(err, model.ErrModelUnavailable) {
			writeError(c, apiErrf(http.StatusServiceUnavailable, "MODEL_UNAVAILABLE", err.Error(), nil))
			return
		}
		failOrInternal(c, err)
		return
	}
	c.JSON(http.StatusOK, modelDTO{
		Fingerprint: m.Fingerprint, Compatibility: m.Compatibility,
		ReadAt: unixTime(m.ReadAt), Cached: cached, Document: m.Document,
	})
}

func (rt *Router) handleModelCheck(c *gin.Context) {
	targetID := c.Param("target_id")
	target, err := rt.svc.store.TargetByID(c.Request.Context(), targetID)
	if err != nil {
		failOrInternal(c, err)
		return
	}
	_, cached, err := rt.deps.Runner.Reader.Read(c.Request.Context(), targetID, domain.Target{
		Endpoint: target.Endpoint, Workspace: target.Workspace,
		Environment: target.Environment, DomainName: target.Domain,
	})
	if err != nil {
		c.JSON(http.StatusOK, checkDTO{OK: false, Issues: []domain.Issue{{
			Level: "error", Code: "MODEL_UNAVAILABLE", Message: err.Error(),
		}}})
		return
	}
	issues := []domain.Issue{}
	if cached {
		issues = append(issues, domain.Issue{
			Level: "warning", Code: "MODEL_CACHED",
			Message: "线上模型不可读，当前为本地副本（带原读取时间标记）",
		})
	}
	c.JSON(http.StatusOK, checkDTO{OK: true, Issues: issues})
}

// ---------------------------------------------------------------- P/trials、P/sync-runs

type trialInput struct {
	Sources []string `json:"sources"`
}

// syncInput 对齐 SyncInput schema：confirm_workspace 是 required 的工作空间
// 人工确认。缺失（含空串）或与目标工作空间不一致由 Runner 准入统一拒绝
// （422 INVALID_SCOPE 并记 failure 审计），处理器不做第二处比对。
type syncInput struct {
	Entry            string `json:"entry"`
	ConfirmWorkspace string `json:"confirm_workspace"`
	TrialID          string `json:"trial_id,omitempty"`
}

func (rt *Router) handleCreateTrial(c *gin.Context) {
	actor := authFrom(c).User
	targetID := c.Param("target_id")
	var in trialInput
	if !bindJSON(c, &in) {
		return
	}
	key := c.GetHeader("Idempotency-Key")
	if key == "" {
		writeError(c, apiErrf(http.StatusBadRequest, "INVALID_JSON", "缺少 Idempotency-Key", nil))
		return
	}
	for _, s := range in.Sources {
		if !sources[s] {
			writeError(c, invalidScope("未知来源 "+s))
			return
		}
	}
	run, err := rt.deps.Runner.Submit(c.Request.Context(), domain.RunRequest{
		Kind: "trial", TriggerType: "manual", ActorID: actor.ID,
		TargetID: targetID, Sources: in.Sources, Entry: "input",
		IdempotencyKey:    key,
		IdempotencyScope:  idemScope(actor.ID, c, targetID),
		IdempotencyDigest: requestDigest(c),
		RequestID:         requestID(c),
	})
	if err != nil {
		rt.auditFailure(c, auditActionTrial, err)
		failOrInternal(c, err)
		return
	}
	c.Set("run_id", run.ID)
	c.JSON(http.StatusAccepted, acceptedDTO{RunID: run.ID, TargetID: run.TargetID, Status: acceptedStatus(run.Status)})
}

func (rt *Router) handleCreateSync(c *gin.Context) {
	actor := authFrom(c).User
	targetID := c.Param("target_id")
	var in syncInput
	if !bindJSON(c, &in) {
		return
	}
	key := c.GetHeader("Idempotency-Key")
	if key == "" {
		writeError(c, apiErrf(http.StatusBadRequest, "INVALID_JSON", "缺少 Idempotency-Key", nil))
		return
	}
	if in.Entry != "manual" && in.Entry != "input" {
		writeError(c, invalidScope("entry 只允许 manual 或 input"))
		return
	}
	if in.Entry == "input" && in.TrialID == "" {
		writeError(c, invalidScope("输入页入口必须引用 trial_id"))
		return
	}
	run, err := rt.deps.Runner.Submit(c.Request.Context(), domain.RunRequest{
		Kind: "sync", TriggerType: "manual", ActorID: actor.ID,
		TargetID: targetID, Entry: in.Entry, TrialID: in.TrialID,
		ConfirmWorkspace:  in.ConfirmWorkspace,
		IdempotencyKey:    key,
		IdempotencyScope:  idemScope(actor.ID, c, targetID),
		IdempotencyDigest: requestDigest(c),
		RequestID:         requestID(c),
	})
	if err != nil {
		rt.auditFailure(c, auditActionSync, err)
		failOrInternal(c, err)
		return
	}
	c.Set("run_id", run.ID)
	c.JSON(http.StatusAccepted, acceptedDTO{RunID: run.ID, TargetID: run.TargetID, Status: acceptedStatus(run.Status)})
}

// acceptedStatus 把受理响应的 status 收敛进 Accepted schema 枚举（queued|running）。
// 受理即异步：新任务恒为 queued；幂等重放到已终态的运行也只表示「该请求已受理」，
// 按 run_id 查询真实结果。
func acceptedStatus(status string) string {
	switch status {
	case "queued", "running":
		return status
	default:
		return "queued"
	}
}

// ---------------------------------------------------------------- P/runs 与 R/*

func (rt *Router) handleListRuns(c *gin.Context) {
	targetID := c.Param("target_id")
	limit, err := parseLimit(c)
	if err != nil {
		writeError(c, err)
		return
	}
	kind := c.Query("kind")
	runs, next, err := rt.svc.store.RunList(c.Request.Context(), targetID, kind, limit, c.Query("cursor"))
	if err != nil {
		failOrInternal(c, err)
		return
	}
	items := make([]runDTO, 0, len(runs))
	for _, run := range runs {
		sources, _ := rt.svc.store.RunSourceList(c.Request.Context(), run.ID)
		items = append(items, toRunDTO(run, sources))
	}
	resp := gin.H{"items": items}
	if next != "" {
		resp["next_cursor"] = next
	}
	c.JSON(http.StatusOK, resp)
}

// runOr404 读取路径中的运行（跨目标引用返回 404）。
func (rt *Router) runOr404(c *gin.Context) (storage.RunRow, bool) {
	targetID, runID := c.Param("target_id"), c.Param("run_id")
	run, err := rt.svc.store.RunByID(c.Request.Context(), targetID, runID)
	if err != nil {
		if err == storage.ErrNotFound {
			writeError(c, apiErrf(http.StatusNotFound, "NOT_FOUND", "运行不存在", nil))
			return storage.RunRow{}, false
		}
		failOrInternal(c, err)
		return storage.RunRow{}, false
	}
	return run, true
}

func (rt *Router) handleGetRun(c *gin.Context) {
	run, ok := rt.runOr404(c)
	if !ok {
		return
	}
	sources, _ := rt.svc.store.RunSourceList(c.Request.Context(), run.ID)
	c.JSON(http.StatusOK, toRunDTO(run, sources))
}

func (rt *Router) handleListSteps(c *gin.Context) {
	run, ok := rt.runOr404(c)
	if !ok {
		return
	}
	steps, err := rt.svc.store.RunStepList(c.Request.Context(), run.ID)
	if err != nil {
		failOrInternal(c, err)
		return
	}
	items := make([]stepDTO, 0, len(steps))
	for _, s := range steps {
		items = append(items, toStepDTO(s))
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (rt *Router) handleListBatches(c *gin.Context) {
	run, ok := rt.runOr404(c)
	if !ok {
		return
	}
	batches, err := rt.svc.store.WriteBatchList(c.Request.Context(), run.ID)
	if err != nil {
		failOrInternal(c, err)
		return
	}
	items := make([]batchDTO, 0, len(batches))
	for _, b := range batches {
		items = append(items, toBatchDTO(b))
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// graphOr410 读取运行产物；缺失（清理/过期）返回 410 OUTPUT_EXPIRED。
func (rt *Router) graphOr410(c *gin.Context, run storage.RunRow, part string) (string, []byte, bool) {
	digest, codec, content, err := rt.svc.store.RunOutput(c.Request.Context(), c.Param("target_id"), run.ID, part)
	if err != nil {
		if err == storage.ErrNotFound {
			writeError(c, apiErrf(http.StatusGone, "OUTPUT_EXPIRED", "运行产物已清理或不存在", nil))
			return "", nil, false
		}
		failOrInternal(c, err)
		return "", nil, false
	}
	_ = digest
	if codec != "gzip" {
		writeError(c, apiErrf(http.StatusGone, "OUTPUT_EXPIRED", "运行产物编码异常", nil))
		return "", nil, false
	}
	return codec, content, true
}

func (rt *Router) handleListIssues(c *gin.Context) {
	run, ok := rt.runOr404(c)
	if !ok {
		return
	}
	_, content, ok2 := rt.graphOr410(c, run, "issues")
	if !ok2 {
		return
	}
	var issues []domain.Issue
	if err := storage.DecodeGzipJSON(content, &issues); err != nil {
		failOrInternal(c, err)
		return
	}
	items := issueDTOList(issues)
	limit, err := parseLimit(c)
	if err != nil {
		writeError(c, err)
		return
	}
	offset := 0
	if cur := c.Query("cursor"); cur != "" {
		offset, _ = strconv.Atoi(cur)
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	page := []map[string]any{}
	if offset < len(items) {
		page = items[offset:end]
	}
	resp := gin.H{"items": page}
	if end < len(items) {
		resp["next_cursor"] = strconv.Itoa(end)
	}
	c.JSON(http.StatusOK, resp)
}

// handleResults 返回计划集（graph 的实体/关系/元素），标注 planned 而非成功写入结果。
func (rt *Router) handleResults(c *gin.Context) {
	run, ok := rt.runOr404(c)
	if !ok {
		return
	}
	_, content, ok2 := rt.graphOr410(c, run, "graph")
	if !ok2 {
		return
	}
	var graph struct {
		Entities  []map[string]any `json:"entities"`
		Relations []map[string]any `json:"relations"`
		Elements  []map[string]any `json:"elements"`
	}
	if err := storage.DecodeGzipJSON(content, &graph); err != nil {
		failOrInternal(c, err)
		return
	}
	part := c.Query("part")
	var records []map[string]any
	switch part {
	case "entities", "":
		records = graph.Entities
	case "relations":
		records = graph.Relations
	case "elements":
		records = graph.Elements
	default:
		writeError(c, invalidScope("part 只允许 entities、relations、elements"))
		return
	}
	if q := c.Query("q"); q != "" {
		records = filterByText(records, q)
	}
	if t := c.Query("entity_type"); t != "" {
		records = filterByField(records, "__entity_type__", t)
	}
	if id := c.Query("object_id"); id != "" {
		records = filterByField(records, "__entity_id__", id)
	}
	limit, err := parseLimit(c)
	if err != nil {
		writeError(c, err)
		return
	}
	offset := 0
	if cur := c.Query("cursor"); cur != "" {
		offset, _ = strconv.Atoi(cur)
	}
	end := offset + limit
	if end > len(records) {
		end = len(records)
	}
	items := []map[string]any{}
	if offset < len(records) {
		items = records[offset:end]
	}
	resp := gin.H{"items": items, "planned": true}
	if end < len(records) {
		resp["next_cursor"] = strconv.Itoa(end)
	}
	c.JSON(http.StatusOK, resp)
}

func filterByText(records []map[string]any, q string) []map[string]any {
	out := []map[string]any{}
	for _, rec := range records {
		if strings.Contains(jsonString(rec), q) {
			out = append(out, rec)
		}
	}
	return out
}

func filterByField(records []map[string]any, field, want string) []map[string]any {
	out := []map[string]any{}
	for _, rec := range records {
		if v, _ := rec[field].(string); v == want {
			out = append(out, rec)
		}
	}
	return out
}

func jsonString(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// handleDiff 返回两类差异（against=baseline|trial），无基线 has_baseline=false。
func (rt *Router) handleDiff(c *gin.Context) {
	run, ok := rt.runOr404(c)
	if !ok {
		return
	}
	against := c.Query("against")
	if against != "baseline" && against != "trial" {
		writeError(c, invalidScope("against 只允许 baseline 或 trial"))
		return
	}
	_, content, ok2 := rt.graphOr410(c, run, "diff")
	if !ok2 {
		return
	}
	var view struct {
		Baseline map[string]any `json:"baseline"`
		Trial    map[string]any `json:"trial"`
	}
	if err := storage.DecodeGzipJSON(content, &view); err != nil {
		failOrInternal(c, err)
		return
	}
	var selected map[string]any
	if against == "baseline" {
		selected = view.Baseline
	} else {
		selected = view.Trial
	}
	// ChangePage：转换为 {path, change, before, after} 列表；无基线时为空列表。
	items := []map[string]any{}
	hasBaseline := false
	if selected != nil {
		if v, ok := selected["has_baseline"].(bool); ok {
			hasBaseline = v
		}
		if v, ok := selected["added"]; ok {
			items = append(items, changeItems(v, "add", nil)...)
		}
		if v, ok := selected["removed"]; ok {
			items = append(items, changeItems(v, "remove", nil)...)
		}
		if v, ok := selected["changed"]; ok {
			items = append(items, changeItems(v, "replace", nil)...)
		}
	}
	resp := gin.H{"items": items, "has_baseline": hasBaseline}
	c.JSON(http.StatusOK, resp)
}

func changeItems(raw any, change string, _ any) []map[string]any {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	items := []map[string]any{}
	for _, item := range list {
		rec, ok := item.(map[string]any)
		if !ok {
			continue
		}
		path := ""
		if id, ok := rec["__entity_id__"].(string); ok {
			path = "entity:" + id
		} else {
			path = "relation:" + str3(rec["__src_entity_id__"]) + "|" + str3(rec["__relation_type__"]) + "|" + str3(rec["__dest_entity_id__"])
		}
		items = append(items, map[string]any{"path": path, "change": change, "after": rec})
	}
	return items
}

func str3(v any) string {
	s, _ := v.(string)
	return s
}

// handleLineage 按对象 ID 与字段名过滤返回字段证据。
func (rt *Router) handleLineage(c *gin.Context) {
	run, ok := rt.runOr404(c)
	if !ok {
		return
	}
	_, content, ok2 := rt.graphOr410(c, run, "lineage")
	if !ok2 {
		return
	}
	var lineage map[string]map[string]struct {
		Rule   string           `json:"rule"`
		Inputs []map[string]any `json:"inputs"`
	}
	if err := storage.DecodeGzipJSON(content, &lineage); err != nil {
		failOrInternal(c, err)
		return
	}
	objectID := c.Query("object_id")
	field := c.Query("field")
	items := []map[string]any{}
	for oid, fields := range lineage {
		if objectID != "" && oid != objectID {
			continue
		}
		for name, entry := range fields {
			if field != "" && name != field {
				continue
			}
			items = append(items, map[string]any{
				"object_id": oid, "field": name, "rule": entry.Rule, "inputs": entry.Inputs,
			})
		}
	}
	limit, err := parseLimit(c)
	if err != nil {
		writeError(c, err)
		return
	}
	if len(items) > limit {
		items = items[:limit]
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// handleNeighbors 按 graph 两端 ID 建索引返回相邻实体。
func (rt *Router) handleNeighbors(c *gin.Context) {
	run, ok := rt.runOr404(c)
	if !ok {
		return
	}
	objectID := c.Query("object_id")
	if objectID == "" {
		writeError(c, invalidScope("object_id 必填"))
		return
	}
	direction := c.Query("direction")
	if direction != "in" && direction != "out" {
		writeError(c, invalidScope("direction 只允许 in 或 out"))
		return
	}
	relationFilter := c.Query("relation")
	_, content, ok2 := rt.graphOr410(c, run, "graph")
	if !ok2 {
		return
	}
	var graph struct {
		Entities  []map[string]any `json:"entities"`
		Relations []map[string]any `json:"relations"`
	}
	if err := storage.DecodeGzipJSON(content, &graph); err != nil {
		failOrInternal(c, err)
		return
	}
	entitiesByID := map[string]map[string]any{}
	for _, e := range graph.Entities {
		if id, _ := e["__entity_id__"].(string); id != "" {
			entitiesByID[id] = e
		}
	}
	if _, ok := entitiesByID[objectID]; !ok {
		writeError(c, apiErrf(http.StatusNotFound, "NOT_FOUND", "实体不存在", nil))
		return
	}
	items := []map[string]any{}
	for _, rel := range graph.Relations {
		typ, _ := rel["__relation_type__"].(string)
		if relationFilter != "" && typ != relationFilter {
			continue
		}
		src, _ := rel["__src_entity_id__"].(string)
		dst, _ := rel["__dest_entity_id__"].(string)
		var neighborID, dir string
		switch {
		case direction == "out" && src == objectID:
			neighborID, dir = dst, "out"
		case direction == "in" && dst == objectID:
			neighborID, dir = src, "in"
		default:
			continue
		}
		neighbor := entitiesByID[neighborID]
		if neighbor == nil {
			continue
		}
		typName, _ := neighbor["__entity_type__"].(string)
		attrs := map[string]any{}
		for k, v := range rel {
			if strings.HasPrefix(k, "__") || k == "id" || k == "environment" || k == "source" || k == "observed_sources" {
				continue
			}
			attrs[k] = v
		}
		fields := map[string]any{}
		for k, v := range neighbor {
			fields[k] = v
		}
		items = append(items, map[string]any{
			"direction": dir, "relation": typ, "object_id": neighborID,
			"entity_type": typName, "fields": fields, "attributes": attrs,
		})
	}
	limit, err := parseLimit(c)
	if err != nil {
		writeError(c, err)
		return
	}
	if len(items) > limit {
		items = items[:limit]
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// routeNow 供 M2 处理器统一时间源。
func (rt *Router) routeNow() time.Time { return rt.now() }
