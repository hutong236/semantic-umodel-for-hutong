package mapping

import (
	"sort"
	"strconv"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/config"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model/modeltest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// fixtureSnapshot 以 testdata/snapshot/cmdb.json 构造 Convert 的输入快照。
// 设备记录的压缩键 fv 展开为协议字段 field_values；关系列元组展开为对象记录
// （与连接器解析后的形态一致，mock 见 internal/connectors/cmdb）。
func fixtureSnapshot(t *testing.T) domain.RawSnapshot {
	fixture := testkit.Load(t, "snapshot/cmdb.json")
	var raw struct {
		Models        []map[string]any `json:"models"`
		CommonFields  []map[string]any `json:"commonFields"`
		RelationTypes []map[string]any `json:"relationTypes"`
		Devices       []map[string]any `json:"devices"`
		Relations     [][]any          `json:"relations"`
	}
	if err := fixture.JSON(&raw); err != nil {
		t.Fatalf("解析 CMDB 夹具: %v", err)
	}
	devices := make([]map[string]any, 0, len(raw.Devices))
	for _, d := range raw.Devices {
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
		devices = append(devices, rec)
	}
	relations := make([]map[string]any, 0, len(raw.Relations))
	for _, row := range raw.Relations {
		relations = append(relations, map[string]any{
			"id": row[0], "relation_type": row[1],
			"source_device_id": row[2], "target_device_id": row[3], "status": row[4],
		})
	}
	return domain.RawSnapshot{
		Source:     domain.SourceCMDB,
		ObservedAt: fixture.Manifest.CollectedAt, // 时钟 = 夹具 collected_at
		Records: map[string][]map[string]any{
			"device_models":  raw.Models,
			"common_fields":  raw.CommonFields,
			"relation_types": raw.RelationTypes,
			"devices":        devices,
			"relations":      relations,
		},
		BaseURL: "http://cmdb.observe.io",
	}
}

func defaultRules() domain.Rules {
	rules := config.DefaultCMDBMapping()
	rules.Selection = domain.Selection{IncludeDeviceIDs: config.DefaultCMDBSelection()}
	return rules
}

type convertResult struct {
	entities []domain.Candidate
	edges    []domain.Edge
	issues   []domain.Issue
}

func convertFixture(t *testing.T) (domain.RawSnapshot, convertResult) {
	t.Helper()
	snap := fixtureSnapshot(t)
	entities, edges, issues := Convert(snap, defaultRules(), modeltest.AiopsModel(t))
	return snap, convertResult{entities, edges, issues}
}

// C-01 首断言（计划文档 M2 节）：CMDB 固定样本 7 实体、7 关系、1 条跳过。
func TestConvertC01Counts(t *testing.T) {
	_, got := convertFixture(t)
	skipped := 0
	for _, i := range got.issues {
		if i.Code == codeRelationSkipped {
			skipped++
		}
	}
	testkit.Expect(t, []int{len(got.entities), len(got.edges), skipped}, []int{7, 7, 1})
}

// C-01：候选逐字段等于 testdata/aiops/convert/cmdb.json。
func TestConvertEntitiesMatchFixture(t *testing.T) {
	fixture := testkit.Load(t, "aiops/convert/cmdb.json")
	var want struct {
		Entities []struct {
			Kind   string            `json:"kind"`
			Key    string            `json:"key"`
			Source string            `json:"source"`
			Fields map[string]string `json:"fields"`
		} `json:"entities"`
	}
	if err := fixture.JSON(&want); err != nil {
		t.Fatalf("解析期望夹具: %v", err)
	}
	_, got := convertFixture(t)
	byKey := map[string]domain.Candidate{}
	for _, c := range got.entities {
		byKey[c.Kind+"|"+c.Key] = c
	}
	testkit.Expect(t, len(got.entities), len(want.Entities))
	for _, we := range want.Entities {
		c, ok := byKey[we.Kind+"|"+we.Key]
		if !ok {
			t.Fatalf("缺少候选 %s/%s，现有键: %v", we.Kind, we.Key, keysOf(got.entities))
		}
		testkit.Expect(t, c.Source, we.Source)
		testkit.Expect(t, c.Fields, we.Fields)
	}
}

// C-01：关系候选逐字段等于夹具（含 evidence_url 模板取 CMDB 地址）。
func TestConvertRelationsMatchFixture(t *testing.T) {
	fixture := testkit.Load(t, "aiops/convert/cmdb.json")
	var want struct {
		Relations []struct {
			SrcKind string            `json:"srcKind"`
			SrcKey  string            `json:"srcKey"`
			Type    string            `json:"type"`
			DstKind string            `json:"dstKind"`
			DstKey  string            `json:"dstKey"`
			Source  string            `json:"source"`
			Fields  map[string]string `json:"fields"`
		} `json:"relations"`
	}
	if err := fixture.JSON(&want); err != nil {
		t.Fatalf("解析期望夹具: %v", err)
	}
	_, got := convertFixture(t)
	type edgeKey struct{ srcKind, srcKey, typ, dstKind, dstKey string }
	gotEdges := map[edgeKey]domain.Edge{}
	for _, e := range got.edges {
		gotEdges[edgeKey{e.SrcKind, e.SrcKey, e.Type, e.DstKind, e.DstKey}] = e
	}
	testkit.Expect(t, len(got.edges), len(want.Relations))
	for _, wr := range want.Relations {
		e, ok := gotEdges[edgeKey{wr.SrcKind, wr.SrcKey, wr.Type, wr.DstKind, wr.DstKey}]
		if !ok {
			t.Fatalf("缺少关系候选 %+v，现有: %v", wr, got.edges)
		}
		testkit.Expect(t, e.Source, wr.Source)
		testkit.Expect(t, e.Fields, wr.Fields)
	}
}

// C-01：7 条字段取值警告逐条等于夹具文本；跳过清单与原因一致。
func TestConvertWarningsAndSkips(t *testing.T) {
	fixture := testkit.Load(t, "aiops/convert/cmdb.json")
	var want struct {
		Skipped []struct {
			ID       any    `json:"id"`
			Type     string `json:"type"`
			TypeName string `json:"typeName"`
			Src      any    `json:"src"`
			Dst      any    `json:"dst"`
			SrcName  string `json:"srcName"`
			DstName  string `json:"dstName"`
			Reason   string `json:"reason"`
			Detail   string `json:"detail"`
		} `json:"skipped"`
		Warnings []struct {
			Field string   `json:"field"`
			Paths []string `json:"paths"`
			Text  string   `json:"text"`
		} `json:"warnings"`
	}
	if err := fixture.JSON(&want); err != nil {
		t.Fatalf("解析期望夹具: %v", err)
	}
	_, got := convertFixture(t)

	warnings := []domain.Issue{}
	for _, i := range got.issues {
		if i.Code == codeFieldStructure {
			warnings = append(warnings, i)
		}
	}
	testkit.Expect(t, len(warnings), len(want.Warnings))
	gotTexts := make([]string, 0, len(warnings))
	wantTexts := make([]string, 0, len(want.Warnings))
	for _, w := range warnings {
		gotTexts = append(gotTexts, w.Message)
	}
	for _, w := range want.Warnings {
		wantTexts = append(wantTexts, w.Text)
	}
	sort.Strings(gotTexts)
	sort.Strings(wantTexts)
	testkit.Expect(t, gotTexts, wantTexts)

	skips := []domain.SkipReason{}
	for _, i := range got.issues {
		if i.Code == codeRelationSkipped && i.Skip != nil {
			skips = append(skips, *i.Skip)
		}
	}
	testkit.Expect(t, len(skips), len(want.Skipped))
	if len(skips) == 1 {
		ws := want.Skipped[0]
		testkit.Expect(t, []string{skips[0].Type, skips[0].TypeName, skips[0].Src, skips[0].Dst, skips[0].SrcName, skips[0].DstName, skips[0].Reason, skips[0].Detail},
			[]string{ws.Type, ws.TypeName, anyString(ws.Src), anyString(ws.Dst), ws.SrcName, ws.DstName, ws.Reason, ws.Detail})
	}
}

// 必填字段缺失阻断：54 号应用的 app_code 无值时报错并指明设备与字段。
func TestConvertRequiredMissingBlocks(t *testing.T) {
	snap := fixtureSnapshot(t)
	for _, d := range snap.Records["devices"] {
		if d["id"] == 54.0 {
			fv := d["field_values"].(map[string]any)
			delete(fv, "app_code")
		}
	}
	entities, edges, issues := Convert(snap, defaultRules(), modeltest.AiopsModel(t))
	testkit.Expect(t, len(entities), 7)
	// 转换仍产出完整候选集（业务键不受影响），由运行层按阻断错误停止合成与
	// 写入（AC2：remote.Writes == 0）。
	testkit.Expect(t, len(edges), 7)
	blocked := false
	for _, i := range issues {
		if i.Level == "error" && i.Code == codeRequiredMissing {
			blocked = true
			if !containsAll(i.Message, "54") || !stringContains(i.Path, "app_code") {
				t.Fatalf("必填错误应指明设备与字段: %s (%s)", i.Message, i.Path)
			}
		}
	}
	if !blocked {
		t.Fatal("缺 app_code 应产生阻断错误")
	}
}

// 可选文本缺失写空字符串且不产生警告：54 的 owner/department、59 的 hostname/ip_address。
func TestConvertOptionalMissingEmptyString(t *testing.T) {
	_, got := convertFixture(t)
	empty := map[string][]string{}
	for _, c := range got.entities {
		for f, v := range c.Fields {
			if v == "" {
				empty[c.Kind] = append(empty[c.Kind], c.Key+"."+f)
			}
		}
	}
	testkit.Expect(t, contains(empty["application"], "cmdb:54.owner"), true)
	testkit.Expect(t, contains(empty["application"], "cmdb:54.department"), true)
	testkit.Expect(t, contains(empty["resource"], "cmdb:59.hostname"), true)
	testkit.Expect(t, contains(empty["resource"], "cmdb:59.ip_address"), true)
	testkit.Expect(t, contains(empty["resource"], "cmdb:59.version"), true)
	testkit.Expect(t, contains(empty["resource"], "cmdb:60.ip_address"), true)
	for _, i := range got.issues {
		if i.Code == codeFieldStructure && (stringContains(i.Record, "owner") || stringContains(i.Record, "department")) {
			t.Fatalf("通用字段缺值不应告警: %+v", i)
		}
	}
}

// 跳过分类（另一端不在范围）：夹具 117 的记录已在 C-01 断言；这里补两端都不在范围不记提示。
func TestConvertBothOutOfScopeSilent(t *testing.T) {
	_, got := convertFixture(t)
	for _, i := range got.issues {
		if i.Code == codeRelationSkipped && stringContains(i.Message, "supports") {
			t.Fatalf("两端都不在范围内的关系不应计入提示: %+v", i)
		}
	}
}

// 同键异设备阻断：两台不同设备映射出同类型同业务键时列出双方设备 ID。
func TestConvertDuplicateKeyBlocks(t *testing.T) {
	snap := fixtureSnapshot(t)
	rules := defaultRules()
	rules.Entities = []domain.EntityRule{
		{Record: "22", EntityType: "application"}, // 54 应用系统
		{Record: "5", EntityType: "application"},  // 60 数据库服务器
		{Record: "*", EntityType: "resource"},
	}
	rules.Keys["application"] = domain.ValueRule{Mode: "const", Value: "same-key"}
	_, _, issues := Convert(snap, rules, modeltest.AiopsModel(t))
	dup := false
	for _, i := range issues {
		if i.Level == "error" && i.Code == codeDuplicateKey {
			dup = true
			if !containsAll(i.Message, "54", "60") {
				t.Fatalf("同键冲突应列出双方设备: %s", i.Message)
			}
		}
	}
	if !dup {
		t.Fatal("同键异设备应阻断")
	}
}

// keysOf 汇总候选键，便于失败信息定位。
func keysOf(entities []domain.Candidate) []string {
	out := make([]string, 0, len(entities))
	for _, c := range entities {
		out = append(out, c.Kind+"|"+c.Key)
	}
	sort.Strings(out)
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !stringContains(s, sub) {
			return false
		}
	}
	return true
}

func stringContains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func anyString(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
