// handlers_sources.go：S/* 来源端点（connection、test、collections、snapshot、
// records、selection、mapping、preview）。本文件只做 HTTP 适配：权限、
// If-Match/If-Model-Match/If-Snapshot-Match 条件、请求解码与响应信封；
// 业务规则在 jobs/mapping，SQL 全部在 storage。
package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/jobs"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// toAPIError 把任务层稳定错误映射为 HTTP 错误信封。
func toAPIError(err error) *apiError {
	var jerr *jobs.Error
	var e *apiError
	switch {
	case errorsAs(err, &e):
		return e
	case errorsAs(err, &jerr):
		return apiErrf(jerr.Status, jerr.Code, jerr.Message, jerr.Details)
	}
	return nil
}

// failOrInternal 统一错误出口。
func failOrInternal(c *gin.Context, err error) {
	if apiErr := toAPIError(err); apiErr != nil {
		writeError(c, apiErr)
		return
	}
	writeError(c, apiErrf(http.StatusInternalServerError, "INTERNAL", "服务器内部错误", nil))
}

// ---------------------------------------------------------------- connection

func (rt *Router) handleGetConnection(c *gin.Context) {
	targetID, source := c.Param("target_id"), c.Param("source")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	target, err := rt.svc.store.TargetByID(c.Request.Context(), targetID)
	if err != nil {
		failOrInternal(c, err)
		return
	}
	body, _, err := rt.svc.store.LatestConfig(c.Request.Context(), targetID, "connection", source, "", target.Revision)
	if err != nil {
		if err == storage.ErrNotFound {
			// 未配置 404 同样携带 ETag：If-Match 基线是目标共享修订而非连接自身
			// 版本，前端未配置时的首存依赖此头（BUG-9）。
			setETag(c, target.Revision)
			writeError(c, apiErrf(http.StatusNotFound, "NOT_FOUND", "来源尚未配置连接", nil))
			return
		}
		failOrInternal(c, err)
		return
	}
	var dto connectionDTO
	if err := json.Unmarshal(body, &dto); err != nil {
		failOrInternal(c, err)
		return
	}
	// ETag=目标修订，与 selection/mapping GET（getConfigComponent）同口径（BUG-9）。
	setETag(c, target.Revision)
	c.JSON(http.StatusOK, dto)
}

type connectionInput struct {
	URL            string         `json:"url"`
	Auth           string         `json:"auth"`
	TimeoutSeconds int            `json:"timeout_seconds"`
	Retries        int            `json:"retries"`
	Options        map[string]any `json:"options"`
}

func (rt *Router) handlePutConnection(c *gin.Context) {
	actor := authFrom(c).User
	targetID, source := c.Param("target_id"), c.Param("source")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	expected, err := parseIfMatch(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var in connectionInput
	if !bindJSON(c, &in) {
		return
	}
	if in.URL == "" || (in.Auth != "none" && in.Auth != "login" && in.Auth != "basic" && in.Auth != "bearer") {
		writeError(c, invalidScope("connection 需要 url 与合法 auth（none/basic/login/bearer）"))
		return
	}
	if in.TimeoutSeconds < 1 || in.Retries < 0 {
		writeError(c, invalidScope("timeout_seconds >= 1，retries >= 0"))
		return
	}
	body, _ := json.Marshal(in)
	revision, err := rt.svc.saveSourceConfig(c.Request.Context(), actor, targetID, "connection", source, expected, body)
	if err != nil {
		rt.auditFailure(c, auditActionConfigSave, err)
		failOrInternal(c, err)
		return
	}
	setETag(c, revision)
	c.JSON(http.StatusOK, revisionDTO{Revision: revision})
}

// ---------------------------------------------------------------- S/test

type connectionTestInput struct {
	Connection  connectionInput `json:"connection"`
	Credentials *SecretInput    `json:"credentials,omitempty"`
}

func (rt *Router) handleTestConnection(c *gin.Context) {
	targetID, source := c.Param("target_id"), c.Param("source")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	var in connectionTestInput
	if !bindJSON(c, &in) {
		return
	}
	ok, issues, details, _ := rt.svc.testConnection(c.Request.Context(), targetID, source, in)
	c.JSON(http.StatusOK, checkDTO{OK: ok, Issues: issues, Details: details})
}

// ---------------------------------------------------------------- S/collections

func (rt *Router) handleCollect(c *gin.Context) {
	actor := authFrom(c).User
	targetID, source := c.Param("target_id"), c.Param("source")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	key := c.GetHeader("Idempotency-Key")
	if key == "" {
		writeError(c, apiErrf(http.StatusBadRequest, "INVALID_JSON", "缺少 Idempotency-Key", nil))
		return
	}
	run, err := rt.deps.Runner.Submit(c.Request.Context(), domain.RunRequest{
		Kind: "collection", TriggerType: "manual", ActorID: actor.ID,
		TargetID: targetID, Sources: []string{source},
		IdempotencyKey:    key,
		IdempotencyScope:  idemScope(actor.ID, c, targetID),
		IdempotencyDigest: requestDigest(c),
		RequestID:         requestID(c),
	})
	if err != nil {
		rt.auditFailure(c, auditActionCollect, err)
		failOrInternal(c, err)
		return
	}
	c.Set("run_id", run.ID)
	setETag(c, run.Revision)
	c.JSON(http.StatusAccepted, acceptedDTO{RunID: run.ID, TargetID: run.TargetID, Status: acceptedStatus(run.Status)})
}

// ---------------------------------------------------------------- snapshot

func (rt *Router) handleGetSnapshot(c *gin.Context) {
	targetID, source := c.Param("target_id"), c.Param("source")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	row, err := rt.svc.store.CurrentSnapshot(c.Request.Context(), targetID, source)
	if err != nil {
		if err == storage.ErrNotFound {
			writeError(c, apiErrf(http.StatusNotFound, "NOT_FOUND", "来源尚未采集", nil))
			return
		}
		failOrInternal(c, err)
		return
	}
	c.JSON(http.StatusOK, toSnapshotDTO(row))
}

func toSnapshotDTO(row storage.SnapshotRow) snapshotDTO {
	var items []map[string]any
	_ = json.Unmarshal([]byte(row.Catalog), &items)
	meta := map[string]any{}
	_ = json.Unmarshal([]byte(row.Meta), &meta)
	return snapshotDTO{
		ID: row.ID, Source: row.Source, Generation: row.Generation,
		ObservedAt: unixTime(row.ObservedAt), Current: row.Current,
		Catalog: map[string]any{"items": items}, Meta: meta,
	}
}

// ---------------------------------------------------------------- records

func (rt *Router) handleListRecords(c *gin.Context) {
	targetID, source := c.Param("target_id"), c.Param("source")
	snapshotID := c.Param("snapshot_id")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	row, err := rt.svc.store.SnapshotByID(c.Request.Context(), targetID, snapshotID)
	if err != nil {
		if err == storage.ErrNotFound {
			writeError(c, apiErrf(http.StatusNotFound, "NOT_FOUND", "快照不存在", nil))
			return
		}
		failOrInternal(c, err)
		return
	}
	payload, err := loadSnapshot(row)
	if err != nil {
		failOrInternal(c, err)
		return
	}
	kind := c.Query("kind")
	if kind == "" {
		kind = "devices"
	}
	records := payload.Records[kind]
	if records == nil {
		records = []map[string]any{}
	}
	if filterRaw := c.Query("filter"); filterRaw != "" {
		filter := map[string]any{}
		decoded, decodeErr := url.QueryUnescape(filterRaw)
		if decodeErr == nil {
			_ = json.Unmarshal([]byte(decoded), &filter)
		} else {
			_ = json.Unmarshal([]byte(filterRaw), &filter)
		}
		allowed := map[string]bool{}
		var catalog []map[string]any
		_ = json.Unmarshal([]byte(row.Catalog), &catalog)
		for _, f := range catalog {
			if name, ok := f["name"].(string); ok {
				allowed[name] = true
				allowed["field_values."+name] = true
			}
		}
		for _, k := range []string{"id", "cmdb_id", "name", "status", "model_id", "model_name", "model_category"} {
			allowed[k] = true
		}
		for key := range filter {
			if !allowed[key] {
				writeError(c, apiErrf(http.StatusUnprocessableEntity, "INVALID_SCOPE",
					"过滤字段 "+key+" 不在字段目录内", map[string]any{"field": key}))
				return
			}
		}
		records = filterRecords(records, filter)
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
	resp := gin.H{"items": items}
	if end < len(records) {
		resp["next_cursor"] = strconv.Itoa(end)
	}
	c.JSON(http.StatusOK, resp)
}

func filterRecords(records []map[string]any, filter map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, rec := range records {
		match := true
		for key, want := range filter {
			if got, ok := lookupRecordField(rec, key); !ok || equalScalar(got, want) == false {
				match = false
				break
			}
		}
		if match {
			out = append(out, rec)
		}
	}
	return out
}

func lookupRecordField(rec map[string]any, key string) (any, bool) {
	if rest, ok := strings.CutPrefix(key, "field_values."); ok {
		values, _ := rec["field_values"].(map[string]any)
		v, ok := values[rest]
		return v, ok
	}
	v, ok := rec[key]
	return v, ok
}

func equalScalar(a, b any) bool {
	return jsonScalarOf(a) == jsonScalarOf(b)
}

func jsonScalarOf(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		raw, _ := json.Marshal(v)
		return string(raw)
	}
}

// ---------------------------------------------------------------- selection / mapping

func (rt *Router) handleGetSelection(c *gin.Context) {
	rt.getConfigComponent(c, "selection")
}

func (rt *Router) handleGetMapping(c *gin.Context) {
	rt.getConfigComponent(c, "mapping")
}

func (rt *Router) getConfigComponent(c *gin.Context, component string) {
	targetID := c.Param("target_id")
	source := c.Param("source")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	target, err := rt.svc.store.TargetByID(c.Request.Context(), targetID)
	if err != nil {
		failOrInternal(c, err)
		return
	}
	compat := ""
	if component == "mapping" {
		// mapping 按（模型）兼容指纹回查：与保存、jobs 执行读取同口径
		// （见 latestModelCompatibility 注释）。
		compat = rt.latestModelCompatibility(c.Request.Context(), targetID)
	}
	body, _, err := rt.svc.store.LatestConfig(c.Request.Context(), targetID, component, source, compat, target.Revision)
	if err != nil {
		if err == storage.ErrNotFound {
			setETag(c, target.Revision)
			c.JSON(http.StatusOK, gin.H{})
			return
		}
		failOrInternal(c, err)
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		failOrInternal(c, err)
		return
	}
	setETag(c, target.Revision)
	c.JSON(http.StatusOK, payload)
}

type sourceConfigInput struct {
	Body map[string]any
}

func (rt *Router) handlePutSelection(c *gin.Context) {
	actor := authFrom(c).User
	targetID, source := c.Param("target_id"), c.Param("source")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	expected, err := parseIfMatch(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var body map[string]any
	if !bindJSON(c, &body) {
		return
	}
	if err := validateSelection(source, body); err != nil {
		writeError(c, err)
		return
	}
	raw, _ := json.Marshal(body)
	revision, err := rt.svc.saveSourceConfig(c.Request.Context(), actor, targetID, "selection", source, expected, raw)
	if err != nil {
		rt.auditFailure(c, auditActionConfigSave, err)
		failOrInternal(c, err)
		return
	}
	setETag(c, revision)
	c.JSON(http.StatusOK, revisionDTO{Revision: revision})
}

func (rt *Router) handlePutMapping(c *gin.Context) {
	actor := authFrom(c).User
	targetID, source := c.Param("target_id"), c.Param("source")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	expected, err := parseIfMatch(c)
	if err != nil {
		writeError(c, err)
		return
	}
	modelMatch := c.GetHeader("If-Model-Match")
	snapshotMatch := c.GetHeader("If-Snapshot-Match")
	if modelMatch == "" || snapshotMatch == "" {
		writeError(c, apiErrf(http.StatusPreconditionRequired, "REVISION_REQUIRED",
			"保存映射需要 If-Model-Match 与 If-Snapshot-Match", nil))
		return
	}
	var body map[string]any
	if !bindJSON(c, &body) {
		return
	}
	revision, err := rt.svc.saveMapping(c.Request.Context(), actor, targetID, source, expected, modelMatch, snapshotMatch, body)
	if err != nil {
		rt.auditFailure(c, auditActionConfigSave, err)
		failOrInternal(c, err)
		return
	}
	setETag(c, revision)
	c.JSON(http.StatusOK, revisionDTO{Revision: revision})
}

// ---------------------------------------------------------------- preview

type previewInput struct {
	SnapshotID string         `json:"snapshot_id"`
	Selection  map[string]any `json:"selection"`
	Mapping    map[string]any `json:"mapping"`
	Record     string         `json:"record,omitempty"`
}

func (rt *Router) handlePreview(c *gin.Context) {
	targetID, source := c.Param("target_id"), c.Param("source")
	if !sources[source] {
		writeError(c, invalidScope("未知来源 "+source))
		return
	}
	var in previewInput
	if !bindJSON(c, &in) {
		return
	}
	out, err := rt.svc.previewConversion(c.Request.Context(), targetID, source, in.SnapshotID, in.Selection, in.Mapping)
	if err != nil {
		failOrInternal(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// ---------------------------------------------------------------- helpers

func idemScope(actorID string, c *gin.Context, targetID string) string {
	return "user:" + actorID + ":" + c.Request.Method + ":" + c.Request.URL.Path + ":" + targetID
}

// requestDigest 计算请求摘要（body + If-Match），供幂等重放比较。
func requestDigest(c *gin.Context) string {
	raw := c.Request.Method + "|" + c.Request.URL.Path
	if c.Request.Body != nil {
		buf := make([]byte, 0, 4096)
		tmp := make([]byte, 1024)
		for {
			n, err := c.Request.Body.Read(tmp)
			buf = append(buf, tmp[:n]...)
			if err != nil {
				break
			}
		}
		raw += "|" + string(buf)
	}
	if ifMatch := c.GetHeader("If-Match"); ifMatch != "" {
		raw += "|" + ifMatch
	}
	return sha256Hex(raw)
}
