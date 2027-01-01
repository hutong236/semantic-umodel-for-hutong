// Package cmdb 实现 CMDB 连接器（docs/product/cmdb-engineering.md 第 2 节）：
// 按登录 → 设备模型(all=true) → 通用字段 → 模型分类树 → 关系类型 → 设备（分页）→
// 设备关系（分页）的固定顺序采集七份数据。连接器只交付原始数据与字段目录：
// 不传 project_id、不做同步范围过滤、不决定实体归属与字段对应、零远端写入。
package cmdb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
)

// 读取参数默认值（cmdb-engineering.md 5.2）。
const (
	defaultLoginPath         = "/api/v1/auth/login"
	defaultTokenPath         = "data.token"
	defaultDevicesPath       = "/api/v1/devices"
	defaultRelationsPath     = "/api/v1/device-relations"
	defaultDeviceModelsPath  = "/api/v1/device-models"
	defaultCommonFieldsPath  = "/api/v1/common-fields"
	defaultCategoryTreePath  = "/api/v1/model-categories/tree"
	defaultRelationTypesPath = "/api/v1/relation-types"
	defaultPageSize          = 100
	defaultPageSizeParam     = "size"
	defaultMaxPages          = 100
)

// 记录种类（RawSnapshot.Records 的键）。
const (
	kindDeviceModels  = "device_models"
	kindCommonFields  = "common_fields"
	kindCategoryTree  = "category_tree"
	kindRelationTypes = "relation_types"
	kindDevices       = "devices"
	kindRelations     = "relations"
)

// Client 是 CMDB 连接器，实现 domain.Connector。
type Client struct {
	http *httpclient.Client
}

// New 构造连接器；底层 HTTP 客户端的超时与读取重试按连接配置传入。
func New(c *httpclient.Client) *Client { return &Client{http: c} }

// options 是连接配置 Options 的解析结果。
type options struct {
	loginPath     string
	tokenPath     string
	devicesPath   string
	relationsPath string
	pageSize      int
	pageSizeParam string
	maxPages      int
}

func parseOptions(opts map[string]any) options {
	o := options{
		loginPath:     defaultLoginPath,
		tokenPath:     defaultTokenPath,
		devicesPath:   defaultDevicesPath,
		relationsPath: defaultRelationsPath,
		pageSize:      defaultPageSize,
		pageSizeParam: defaultPageSizeParam,
		maxPages:      defaultMaxPages,
	}
	str := func(key, def string) string {
		if v, ok := opts[key].(string); ok && v != "" {
			return v
		}
		return def
	}
	intv := func(key string, def int) int {
		switch v := opts[key].(type) {
		case float64:
			return int(v)
		case int:
			return v
		}
		return def
	}
	o.loginPath = str("login_path", o.loginPath)
	o.tokenPath = str("token_path", o.tokenPath)
	o.devicesPath = str("devices_path", o.devicesPath)
	o.relationsPath = str("relations_path", o.relationsPath)
	o.pageSize = intv("page_size", o.pageSize)
	o.pageSizeParam = str("page_size_param", o.pageSizeParam)
	o.maxPages = intv("max_pages", o.maxPages)
	return o
}

// session 是一次采集的连接状态：基地址、选项、凭据与当前 token。
// 401 时重登一次再试，仍 401 报错终止（cmdb-logic.md 2.1）。
type session struct {
	c     *Client
	base  string
	o     options
	auth  string
	creds domain.Credentials
	token string
}

// Collect 执行一次完整采集（T2 的“事务外完成全部分页与解析”部分）。
func (c *Client) Collect(ctx context.Context, req domain.CollectRequest) (domain.RawSnapshot, error) {
	s := &session{
		c:     c,
		base:  strings.TrimSuffix(req.Connection.URL, "/"),
		o:     parseOptions(req.Connection.Options),
		auth:  req.Connection.Auth,
		creds: req.Credentials,
	}
	if s.auth == "login" {
		if err := s.login(ctx); err != nil {
			return domain.RawSnapshot{}, fmt.Errorf("cmdb: 登录失败: %w", err)
		}
	}

	snap := domain.RawSnapshot{
		Source:     domain.SourceCMDB,
		ObservedAt: req.WindowEnd.Unix(),
		Records:    map[string][]map[string]any{},
	}

	// 固定顺序：设备模型(all=true) → 通用字段 → 分类树 → 关系类型 → 设备 → 设备关系。
	for _, step := range []struct {
		kind  string
		path  string
		query string
	}{
		{kindDeviceModels, defaultDeviceModelsPath, "all=true"},
		{kindCommonFields, defaultCommonFieldsPath, ""},
		{kindCategoryTree, defaultCategoryTreePath, ""},
		{kindRelationTypes, defaultRelationTypesPath, ""},
	} {
		items, err := s.fetchList(ctx, step.path, step.query)
		if err != nil {
			return domain.RawSnapshot{}, err
		}
		snap.Records[step.kind] = items
	}
	devices, err := s.fetchPaged(ctx, s.o.devicesPath, kindDevices)
	if err != nil {
		return domain.RawSnapshot{}, err
	}
	snap.Records[kindDevices] = devices
	relations, err := s.fetchPaged(ctx, s.o.relationsPath, kindRelations)
	if err != nil {
		return domain.RawSnapshot{}, err
	}
	snap.Records[kindRelations] = relations

	snap.BaseURL = s.base
	snap.Catalog = buildCatalog(snap.Records[kindDeviceModels], snap.Records[kindCommonFields], devices)
	return snap, nil
}

func (s *session) login(ctx context.Context) error {
	body := map[string]any{"username": s.creds.Username, "password": s.creds.Secret}
	res, err := s.c.http.PostJSON(ctx, s.base+s.o.loginPath, nil, body)
	if err != nil {
		return err
	}
	if !res.OK() {
		return fmt.Errorf("登录响应 %d", res.Status)
	}
	v, ok := dotPath(res.Body, s.o.tokenPath)
	if !ok {
		return fmt.Errorf("登录响应缺少 %s", s.o.tokenPath)
	}
	token, _ := v.(string)
	if token == "" {
		return fmt.Errorf("登录响应 %s 为空", s.o.tokenPath)
	}
	s.token = token
	return nil
}

// get 执行带鉴权的 GET；启用登录且收到 401 时重登一次再试。
func (s *session) get(ctx context.Context, path, query string) (httpclient.Result, error) {
	headers := map[string]string{}
	if s.token != "" {
		headers["Authorization"] = "Bearer " + s.token
	}
	res, err := s.c.http.Get(ctx, s.url(path, query), headers)
	if err == nil && res.Status != 401 {
		return res, nil
	}
	if err == nil && s.auth != "login" {
		return res, nil
	}
	if err != nil {
		return httpclient.Result{}, err
	}
	// 401：重新登录一次再试；仍 401 报错终止。
	if reloginErr := s.login(ctx); reloginErr != nil {
		return httpclient.Result{}, fmt.Errorf("cmdb: token 失效后重新登录失败: %w", reloginErr)
	}
	headers["Authorization"] = "Bearer " + s.token
	res2, err2 := s.c.http.Get(ctx, s.url(path, query), headers)
	if err2 == nil && res2.Status == 401 {
		return httpclient.Result{}, fmt.Errorf("cmdb: 重新登录后仍收到 401")
	}
	return res2, err2
}

// url 拼接请求地址：无查询参数时不追加 "?"；path 已带查询串时用 "&" 续接，
// 避免出现 "??"/双 "?"。
func (s *session) url(path, query string) string {
	if query == "" {
		return s.base + path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return s.base + path + sep + query
}

// fetchList 读取返回列表的全量接口（data.list/items/devices/models/relations 或 data 本身）。
func (s *session) fetchList(ctx context.Context, path, query string) ([]map[string]any, error) {
	res, err := s.get(ctx, path, query)
	if err != nil {
		return nil, err
	}
	if !res.OK() {
		return nil, fmt.Errorf("cmdb: GET %s 响应 %d", path, res.Status)
	}
	items := findList(res.Body)
	if items == nil {
		return nil, fmt.Errorf("cmdb: %s 响应缺少列表数据", path)
	}
	return items, nil
}

// fetchPaged 分页读取设备或关系列表：重复页与超过 max_pages 报错终止（禁止截断）。
func (s *session) fetchPaged(ctx context.Context, path, listKey string) ([]map[string]any, error) {
	var all []map[string]any
	seen := map[string]bool{}
	for page := 1; page <= s.o.maxPages; page++ {
		query := s.o.pageSizeParam + "=" + strconv.Itoa(s.o.pageSize) + "&page=" + strconv.Itoa(page)
		res, err := s.get(ctx, path, query)
		if err != nil {
			return nil, err
		}
		if !res.OK() {
			return nil, fmt.Errorf("cmdb: GET %s 第 %d 页响应 %d", path, page, res.Status)
		}
		items := findList(res.Body)
		if items == nil {
			return nil, fmt.Errorf("cmdb: %s 第 %d 页响应缺少列表数据", path, page)
		}
		digest := pageDigest(items)
		if seen[digest] {
			return nil, fmt.Errorf("cmdb: %s 第 %d 页与之前某页内容重复，接口未翻页", path, page)
		}
		seen[digest] = true
		all = append(all, items...)
		if total := totalOf(res.Body); total > 0 {
			if len(all) >= total {
				return all, nil
			}
		} else if len(items) < s.o.pageSize {
			return all, nil
		}
	}
	return nil, fmt.Errorf("cmdb: GET %s 超过 max_pages=%d 仍未取满，按契约禁止截断", path, s.o.maxPages)
}

// findList 按 cmdb-logic.md 3.1 的实测路径在响应里找列表：
// data.list、data.items、data.devices、data.models、data.relations，其次 data 本身。
func findList(body []byte) []map[string]any {
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil
	}
	switch data := envelope["data"].(type) {
	case []any:
		return toRecords(data)
	case map[string]any:
		for _, key := range []string{"list", "items", "devices", "models", "relations", "fields", "types"} {
			if arr, ok := data[key].([]any); ok {
				return toRecords(arr)
			}
		}
	}
	if arr, ok := envelope["list"].([]any); ok {
		return toRecords(arr)
	}
	return nil
}

func toRecords(arr []any) []map[string]any {
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// totalOf 从 data.total、pagination.total、total 里取总数。
func totalOf(body []byte) int {
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return 0
	}
	if v, ok := envelope["total"].(float64); ok {
		return int(v)
	}
	data, _ := envelope["data"].(map[string]any)
	if data == nil {
		return 0
	}
	if v, ok := data["total"].(float64); ok {
		return int(v)
	}
	if pag, ok := data["pagination"].(map[string]any); ok {
		if v, ok := pag["total"].(float64); ok {
			return int(v)
		}
	}
	return 0
}

// dotPath 按点分路径取嵌套值（登录响应 token_path）。
func dotPath(body []byte, path string) (any, bool) {
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, false
	}
	cur := any(envelope)
	for _, seg := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[seg]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

// pageDigest 计算一页记录的规范摘要：键排序 JSON 后取 SHA-256，用于重复页检测。
func pageDigest(items []map[string]any) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(canonicalJSON(item))
	}
	b.WriteByte(']')
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// canonicalJSON 序列化对象：键排序，保留值类型。仅用于分页内容比对。
func canonicalJSON(v any) string {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(canonicalJSON(k) + ":" + canonicalJSON(t[k]))
		}
		b.WriteByte('}')
		return b.String()
	case []any:
		var b strings.Builder
		b.WriteByte('[')
		for i, item := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(canonicalJSON(item))
		}
		b.WriteByte(']')
		return b.String()
	case string:
		raw, _ := json.Marshal(t)
		return string(raw)
	default:
		raw, _ := json.Marshal(t)
		return string(raw)
	}
}

// Test 以临时凭据测试连接（登录后读一次设备模型），不落库、不做范围过滤。
// 返回错误可定位到接口与 HTTP 状态（cmdb-engineering.md 第 3 节）。
func Test(ctx context.Context, req domain.CollectRequest) error {
	c := New(httpclient.New(time.Duration(req.Connection.TimeoutSeconds)*time.Second, req.Connection.Retries))
	s := &session{c: c, base: strings.TrimSuffix(req.Connection.URL, "/"),
		o: parseOptions(req.Connection.Options), auth: req.Connection.Auth, creds: req.Credentials}
	if s.auth == "login" {
		if err := s.login(ctx); err != nil {
			return fmt.Errorf("登录 %s 失败: %w", s.o.loginPath, err)
		}
	}
	res, err := s.get(ctx, defaultDeviceModelsPath, "all=true")
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", defaultDeviceModelsPath, err)
	}
	if !res.OK() {
		return fmt.Errorf("读取 %s 响应 %d", defaultDeviceModelsPath, res.Status)
	}
	if findList(res.Body) == nil {
		return fmt.Errorf("读取 %s 响应缺少列表数据", defaultDeviceModelsPath)
	}
	return nil
}
