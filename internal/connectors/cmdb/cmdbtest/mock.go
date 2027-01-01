// Package cmdbtest 提供以 testdata/snapshot/cmdb.json 构造的模拟 CMDB 服务
// （httptest），按 docs/product/cmdb-logic.md 3.1/3.3/3.4 的实测响应形状分页供数，
// 记录全部请求序并支持故障注入（401 重登、重复页、503、必填字段缺失）。
// 响应形状说明：列表在 data.devices / data.relations / data.list，总数在 data.total；
// 设备记录由根字段、field_values 与 tags 组成；关系记录为对象字段。原始字段定义的
// 响应形状是夹具缺口（testdata/README.md），首次真实接入按需调整本包与解析适配点。
// 仅供测试使用，不进入生产路径。
package cmdbtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// Mock 是模拟 CMDB 服务。
type Mock struct {
	srv *httptest.Server

	mu       sync.Mutex
	token    string
	requests []Req

	// 故障注入。
	Devices401Once   bool // 首个设备请求返回 401
	Devices401Always bool // 设备请求恒 401（重登后仍失败）
	DuplicatePage    bool // 关系列表第 2 页返回第 1 页内容
	Page500          bool // 设备第 1 页返回 503
	DropAppCode      bool // 移除设备 54 的 field_values.app_code（必填缺失用例）

	snapshot struct {
		models        []map[string]any
		commonFields  []map[string]any
		categories    []map[string]any
		relationTypes []map[string]any
		devices       []map[string]any
		relations     []map[string]any
	}
}

// Req 是一次请求的记录。
type Req struct {
	Method string
	Path   string
	Query  string
}

// New 构造模拟服务并注册清理。
func New(t interface {
	Helper()
	Fatalf(format string, args ...any)
	Cleanup(func())
}) *Mock {
	t.Helper()
	data, err := testkit.LoadBytes("snapshot/cmdb.json")
	if err != nil {
		t.Fatalf("读取 CMDB 夹具: %v", err)
	}
	m := &Mock{token: "tok-fixture"}
	if err := m.load(data); err != nil {
		t.Fatalf("解析 CMDB 夹具: %v", err)
	}
	m.start()
	t.Cleanup(m.srv.Close)
	return m
}

func (m *Mock) load(data []byte) error {
	var raw struct {
		Models        []map[string]any `json:"models"`
		CommonFields  []map[string]any `json:"commonFields"`
		Categories    []map[string]any `json:"categories"`
		RelationTypes []map[string]any `json:"relationTypes"`
		Devices       []map[string]any `json:"devices"`
		Relations     [][]any          `json:"relations"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.snapshot.models = raw.Models
	m.snapshot.commonFields = raw.CommonFields
	m.snapshot.categories = raw.Categories
	m.snapshot.relationTypes = raw.RelationTypes
	m.snapshot.devices = raw.Devices
	for _, row := range raw.Relations {
		m.snapshot.relations = append(m.snapshot.relations, map[string]any{
			"id":               row[0],
			"relation_type":    row[1],
			"source_device_id": row[2],
			"target_device_id": row[3],
			"status":           row[4],
		})
	}
	return nil
}

func (m *Mock) start() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/login", m.handleLogin)
	mux.HandleFunc("GET /api/v1/device-models", m.handleModels)
	mux.HandleFunc("GET /api/v1/common-fields", m.handleList(func() []map[string]any { return m.snapshot.commonFields }))
	mux.HandleFunc("GET /api/v1/model-categories/tree", m.handleCategories)
	mux.HandleFunc("GET /api/v1/relation-types", m.handleList(func() []map[string]any { return m.snapshot.relationTypes }))
	mux.HandleFunc("GET /api/v1/devices", m.handleDevices)
	mux.HandleFunc("GET /api/v1/device-relations", m.handleRelations)
	m.srv = httptest.NewServer(mux)
}

func (m *Mock) URL() string { return m.srv.URL }

func (m *Mock) Close() { m.srv.Close() }

// Requests 返回请求序快照。
func (m *Mock) Requests() []Req {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Req(nil), m.requests...)
}

// SetDevices401Once、SetDevices401Always、SetDuplicatePage、SetPage500、SetDropAppCode
// 是故障注入入口。
func (m *Mock) SetDevices401Once(v bool)   { m.mu.Lock(); m.Devices401Once = v; m.mu.Unlock() }
func (m *Mock) SetDevices401Always(v bool) { m.mu.Lock(); m.Devices401Always = v; m.mu.Unlock() }
func (m *Mock) SetDuplicatePage(v bool)    { m.mu.Lock(); m.DuplicatePage = v; m.mu.Unlock() }
func (m *Mock) SetPage500(v bool)          { m.mu.Lock(); m.Page500 = v; m.mu.Unlock() }
func (m *Mock) SetDropAppCode(v bool)      { m.mu.Lock(); m.DropAppCode = v; m.mu.Unlock() }

func (m *Mock) log(method, path, query string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests = append(m.requests, Req{Method: method, Path: path, Query: query})
}

func (m *Mock) handleLogin(w http.ResponseWriter, r *http.Request) {
	m.log("POST", "/api/v1/auth/login", "")
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Username == "" || body.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "message": "bad login"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{"token": m.token}})
}

func (m *Mock) authorized(r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		return true // auth=none 的匿名访问（observe.io 的 CMDB 也支持匿名读取）
	}
	if !strings.HasPrefix(auth, "Bearer ") {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.TrimPrefix(auth, "Bearer ") == m.token
}

func (m *Mock) requireAuth(w http.ResponseWriter, r *http.Request) bool {
	m.log("GET", r.URL.Path, r.URL.RawQuery)
	if m.authorized(r) {
		return true
	}
	writeJSON(w, http.StatusUnauthorized, map[string]any{"code": 401, "message": "token expired"})
	return false
}

func (m *Mock) handleModels(w http.ResponseWriter, r *http.Request) {
	if !m.requireAuth(w, r) {
		return
	}
	if r.URL.Query().Get("all") != "true" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "message": "需要 all=true"})
		return
	}
	m.mu.Lock()
	models := m.snapshot.models
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
		"list": models, "total": len(models),
	}})
}

func (m *Mock) handleList(items func() []map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !m.requireAuth(w, r) {
			return
		}
		list := items()
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
			"list": list, "total": len(list),
		}})
	}
}

func (m *Mock) handleCategories(w http.ResponseWriter, r *http.Request) {
	if !m.requireAuth(w, r) {
		return
	}
	m.mu.Lock()
	categories := m.snapshot.categories
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": categories})
}

func (m *Mock) page(items []map[string]any, page, size int) ([]map[string]any, int) {
	start := (page - 1) * size
	if start > len(items) {
		return []map[string]any{}, len(items)
	}
	end := min(start+size, len(items))
	return items[start:end], len(items)
}

func (m *Mock) handleDevices(w http.ResponseWriter, r *http.Request) {
	if !m.requireAuth(w, r) {
		return
	}
	m.mu.Lock()
	fail401 := m.Devices401Always
	failOnce := m.Devices401Once && !fail401
	m.Devices401Once = false
	fail500 := m.Page500
	devices := devicesWithFieldValues(m.snapshot.devices)
	dropAppCode := m.DropAppCode
	m.mu.Unlock()
	if failOnce || fail401 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"code": 401, "message": "token expired"})
		return
	}
	if fail500 {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "message": "cmdb unavailable"})
		return
	}
	if dropAppCode {
		for _, d := range devices {
			if id, _ := d["id"].(float64); id == 54 {
				if fv, ok := d["field_values"].(map[string]any); ok {
					delete(fv, "app_code")
				}
			}
		}
	}
	pageN, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	if pageN < 1 {
		pageN = 1
	}
	if size < 1 {
		size = 100
	}
	items, total := m.page(devices, pageN, size)
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
		"devices": items, "total": total, "page": pageN, "size": size,
	}})
}

func (m *Mock) handleRelations(w http.ResponseWriter, r *http.Request) {
	if !m.requireAuth(w, r) {
		return
	}
	m.mu.Lock()
	duplicate := m.DuplicatePage
	relations := m.snapshot.relations
	m.mu.Unlock()
	pageN, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	if pageN < 1 {
		pageN = 1
	}
	if size < 1 {
		size = 100
	}
	if duplicate && pageN == 2 {
		// 故障注入：第 2 页返回第 1 页内容，模拟接口不翻页。
		pageN = 1
	}
	items, total := m.page(relations, pageN, size)
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
		"relations": items, "total": total, "page": pageN, "size": size,
	}})
}

// devicesWithFieldValues 把夹具的压缩键 fv 还原为协议字段 field_values。
func devicesWithFieldValues(devices []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(devices))
	for _, d := range devices {
		rec := make(map[string]any, len(d)+1)
		for k, v := range d {
			if k == "fv" {
				rec["field_values"] = v
				continue
			}
			rec[k] = v
		}
		if _, ok := rec["field_values"]; !ok {
			rec["field_values"] = map[string]any{}
		}
		out = append(out, rec)
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		fmt.Println("mock write:", err)
	}
}
