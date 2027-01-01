// Package umodeltest 提供模拟 uModel 服务（httptest），按 docs/product/umodel-model.md
// 第 8 节写入协议实现五端点：validate、elements、entities:write、relations:write、query。
// 内存图存储按 8.4：Update 保留原 __first_observed_time__、整体替换、校验 32 位小写
// hex ID；按 failed/accepted/items.ok 判批。记录全部请求序供断言；支持故障注入
// （query 不可用、某条记录失败、sending 后断连）。仅供测试使用，不进入生产路径。
package umodeltest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model/modeltest"
)

// Mock 是模拟 uModel 服务。
type Mock struct {
	srv *httptest.Server

	mu        sync.Mutex
	requests  []Req
	entities  map[string]map[string]any // __entity_id__ → 记录
	relations map[string]map[string]any // src|type|dst → 记录

	// 故障注入。
	QueryFail       bool   // query 端点返回 503
	QueryOmitEntity string // 回读查询时省略该实体（回读核对 mismatch 用例）
	FailRecord      string
	FailField       string // 需要失败的记录里的一个字段（如 __entity_id__），命中即让该条失败
	DropAfterRead   bool   // 读到请求体后直接断连（模拟 sending 后未知结果）
}

// Req 是一次请求的记录。
type Req struct {
	Method string
	Path   string
	Body   string
}

func New() *Mock {
	m := &Mock{
		entities:  map[string]map[string]any{},
		relations: map[string]map[string]any{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/query/", m.handleQuery)
	mux.HandleFunc("POST /api/v1/umodel/", m.handleModel)
	mux.HandleFunc("POST /api/v1/entitystore/", m.handleWrite)
	m.srv = httptest.NewServer(mux)
	return m
}

func (m *Mock) URL() string { return m.srv.URL }

func (m *Mock) Close() { m.srv.Close() }

// Requests 返回请求序快照。
func (m *Mock) Requests() []Req {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Req(nil), m.requests...)
}

// SetQueryFail 注入 query 端点故障。
func (m *Mock) SetQueryFail(v bool) { m.mu.Lock(); m.QueryFail = v; m.mu.Unlock() }

// SetQueryOmitEntity 注入回读查询省略指定实体（回读核对 mismatch 用例）。
func (m *Mock) SetQueryOmitEntity(id string) {
	m.mu.Lock()
	m.QueryOmitEntity = id
	m.mu.Unlock()
}

// SetFailRecord 注入某条记录失败（按 field 字段值匹配）。
func (m *Mock) SetFailRecord(field, value string) {
	m.mu.Lock()
	m.FailField = field
	m.FailRecord = value
	m.mu.Unlock()
}

// SetDropAfterRead 注入 sending 后断连。
func (m *Mock) SetDropAfterRead(v bool) { m.mu.Lock(); m.DropAfterRead = v; m.mu.Unlock() }

// EntityCount 返回内存图中的实体数。
func (m *Mock) EntityCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entities)
}

// RelationCount 返回内存图中的关系数。
func (m *Mock) RelationCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.relations)
}

// Entity 读取一条已写入的实体记录。
func (m *Mock) Entity(id string) (map[string]any, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entities[id]
	return e, ok
}

func (m *Mock) log(method, path, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests = append(m.requests, Req{Method: method, Path: path, Body: body})
}

// handleQuery 处理模型/图记录查询；故障注入返回 503。按查询语句区分：模型语句
// 返回 aiops 元素清单；其余语句视为图回读，返回内存图中的实体与关系记录（按
// __entity_id__ 升序，保证回读确定性）。响应形状是推断的适配点（Gate A scope
// 决策 5）：data 直接是元素/记录列表。
func (m *Mock) handleQuery(w http.ResponseWriter, r *http.Request) {
	body := readAll(r)
	m.log("POST", r.URL.Path, body)
	m.mu.Lock()
	fail := m.QueryFail
	omit := m.QueryOmitEntity
	isModelQuery := strings.Contains(body, model.QueryStatement)
	m.mu.Unlock()
	if fail {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "message": "query unavailable"})
		return
	}
	if isModelQuery {
		// 返回 aiops 模型元素清单（查询响应按文档推断：data 为元素数组）。
		raw, err := modeltest.AiopsQueryBytes()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "message": "夹具缺失"})
			return
		}
		writeJSON(w, http.StatusOK, json.RawMessage(raw))
		return
	}
	// 图回读：返回已写入的实体与关系记录（写入核对查询）。
	entities := []map[string]any{}
	for id, rec := range m.entities {
		if id == omit {
			continue
		}
		entities = append(entities, rec)
	}
	sort.Slice(entities, func(i, j int) bool {
		a, _ := entities[i]["__entity_id__"].(string)
		b, _ := entities[j]["__entity_id__"].(string)
		return a < b
	})
	relations := []map[string]any{}
	for _, rec := range m.relations {
		relations = append(relations, rec)
	}
	sort.Slice(relations, func(i, j int) bool {
		return relID(relations[i]) < relID(relations[j])
	})
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
		"entities": entities, "relations": relations,
	}})
}

// handleModel 处理 /umodel/{ws}/validate 与 /elements。
func (m *Mock) handleModel(w http.ResponseWriter, r *http.Request) {
	body := readAll(r)
	m.log("POST", r.URL.Path, body)
	if strings.HasSuffix(r.URL.Path, "/validate") {
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{"ok": true}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{"accepted": 1, "failed": 0}})
}

// handleWrite 处理 entities:write 与 relations:write。
func (m *Mock) handleWrite(w http.ResponseWriter, r *http.Request) {
	body := readAll(r)
	m.log("POST", r.URL.Path, body)
	if m.dropAfterRead() {
		// sending 后断连：客户端无法得知结果（unknown）。
		panic(http.ErrAbortHandler)
	}
	var payload struct {
		Entities       []map[string]any `json:"entities"`
		Relations      []map[string]any `json:"relations"`
		PartialSuccess bool             `json:"partial_success"`
		IdempotencyKey string           `json:"idempotency_key"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "message": "bad payload"})
		return
	}
	isEntity := strings.HasSuffix(r.URL.Path, "/entities:write")
	records := payload.Relations
	if isEntity {
		records = payload.Entities
	}
	items := []map[string]any{}
	accepted, failed := 0, 0
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range records {
		id, _ := rec["__entity_id__"].(string)
		if !isEntity {
			id = relID(rec)
		}
		if m.failRecord(rec) {
			failed++
			items = append(items, map[string]any{"ok": false, "code": "ID_INVALID", "message": "id 校验失败"})
			continue
		}
		if err := validateRecord(isEntity, rec); err != nil {
			failed++
			items = append(items, map[string]any{"ok": false, "code": "VALIDATION", "message": err.Error()})
			continue
		}
		if err := m.store(isEntity, rec, id); err != nil {
			failed++
			items = append(items, map[string]any{"ok": false, "code": "VALIDATION", "message": err.Error()})
			continue
		}
		accepted++
		items = append(items, map[string]any{"ok": true})
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
		"accepted": accepted, "failed": failed, "items": items,
	}})
}

func (m *Mock) dropAfterRead() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.DropAfterRead
}

func (m *Mock) failRecord(rec map[string]any) bool {
	if m.FailRecord == "" || m.FailField == "" {
		return false
	}
	v, _ := rec[m.FailField].(string)
	return v == m.FailRecord
}

// validateRecord 校验协议字段：实体校验 __entity_id__，关系校验两端实体 ID
// （32 位小写 hex）；__method__ 固定 Update（umodel-model.md 8.2/8.4）。
func validateRecord(isEntity bool, rec map[string]any) error {
	ids := []string{}
	if isEntity {
		v, _ := rec["__entity_id__"].(string)
		ids = append(ids, v)
	} else {
		for _, k := range []string{"__src_entity_id__", "__dest_entity_id__"} {
			v, _ := rec[k].(string)
			ids = append(ids, v)
		}
	}
	for _, id := range ids {
		if len(id) != 32 || !isLowerHex(id) {
			return fmt.Errorf("实体 ID 必须是 32 位小写十六进制")
		}
	}
	if rec["__method__"] != "Update" {
		return fmt.Errorf("__method__ 必须是 Update")
	}
	return nil
}

// store 按图存储写入语义保存：Update 整体替换，只保留原 __first_observed_time__。
func (m *Mock) store(isEntity bool, rec map[string]any, id string) error {
	if isEntity {
		if old, ok := m.entities[id]; ok {
			rec["__first_observed_time__"] = old["__first_observed_time__"]
			rec["__deleted__"] = false
			m.entities[id] = rec
			return nil
		}
		rec["__deleted__"] = false
		m.entities[id] = rec
		return nil
	}
	key := relID(rec)
	if old, ok := m.relations[key]; ok {
		rec["__first_observed_time__"] = old["__first_observed_time__"]
		rec["__deleted__"] = false
		m.relations[key] = rec
		return nil
	}
	rec["__deleted__"] = false
	m.relations[key] = rec
	return nil
}

func relID(rec map[string]any) string {
	src, _ := rec["__src_entity_id__"].(string)
	dst, _ := rec["__dest_entity_id__"].(string)
	typ, _ := rec["__relation_type__"].(string)
	return src + "|" + typ + "|" + dst
}

func isLowerHex(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return len(s) > 0
}

func readAll(r *http.Request) string {
	var buf strings.Builder
	bufRead := make([]byte, 4096)
	for {
		n, err := r.Body.Read(bufRead)
		if n > 0 {
			buf.Write(bufRead[:n])
		}
		if err != nil {
			break
		}
	}
	return buf.String()
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
