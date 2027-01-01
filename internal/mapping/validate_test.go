package mapping

import (
	"strings"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model/modeltest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// fixtureCatalog 与 CMDB 快照字段目录同构：自定义字段全部挂在 field_values 下
// （设备的根字段 id/name/status 等不在目录里）。
func fixtureCatalog() []domain.CatalogField {
	return []domain.CatalogField{
		{Name: "app_code"}, {Name: "hostname"}, {Name: "ip_address"},
		{Name: "department"}, {Name: "owner"}, {Name: "version"},
	}
}

// baseRules 是无告警的基线规则：aiops 模型 application/resource 两类实体。
func baseRules() domain.Rules {
	return domain.Rules{
		Entities: []domain.EntityRule{
			{Record: "22", EntityType: "application"},
			{Record: "*", EntityType: "resource"},
		},
		Keys: map[string]domain.ValueRule{
			"application": {Mode: "template", Template: "cmdb:{id}"},
			"resource":    {Mode: "paths", Paths: []string{"field_values.hostname"}},
		},
		Fields: map[string][]domain.ValueRule{
			"application": {
				{Name: "cmdb_id", Mode: "paths", Paths: []string{"id"}},
				{Name: "app_code", Mode: "paths", Paths: []string{"field_values.app_code"}, Required: true},
			},
			"resource": {
				{Name: "resource_type", Mode: "paths", Paths: []string{"model_category"}},
				{Name: "hostname", Mode: "paths", Paths: []string{"field_values.hostname"}},
			},
		},
		Relations: []domain.RelationRule{
			{From: "runs_on", Type: "runs_on", Attrs: map[string]domain.ValueRule{
				"evidence_url": {Mode: "template", Template: "{url}/devices/{source_device_id}"},
			}},
		},
	}
}

// TestValidateRulesCleanRulesPass：合法规则零问题（对照组）。
func TestValidateRulesCleanRulesPass(t *testing.T) {
	issues := ValidateRules(baseRules(), modeltest.AiopsModel(t), fixtureCatalog())
	testkit.Expect(t, len(issues), 0)
}

// TestValidateRulesWarnings：告警路径允许保存（非阻断）——缺 field_values 前缀、
// 根字段带前缀、占位符越界、通用字段裸写、空前缀、完全未知路径。
func TestValidateRulesWarnings(t *testing.T) {
	model := modeltest.AiopsModel(t)
	catalog := fixtureCatalog()
	cases := []struct {
		name    string
		mutate  func(r domain.Rules) domain.Rules
		path    string
		contain string
	}{
		{
			name: "自定义字段缺 field_values 前缀",
			mutate: func(r domain.Rules) domain.Rules {
				r.Fields["application"][1].Paths = []string{"app_code"}
				return r
			},
			path: "fields.application.app_code", contain: "要写成 field_values.app_code",
		},
		{
			name: "根字段带 field_values 前缀",
			mutate: func(r domain.Rules) domain.Rules {
				r.Fields["application"][1].Paths = []string{"field_values.status"}
				return r
			},
			path: "fields.application.app_code", contain: "status 是设备的根字段",
		},
		{
			name: "通用字段裸写",
			mutate: func(r domain.Rules) domain.Rules {
				r.Fields["application"][1].Paths = []string{"owner"}
				return r
			},
			path: "fields.application.app_code", contain: "owner 是通用字段",
		},
		{
			name: "field_values 后缺字段名",
			mutate: func(r domain.Rules) domain.Rules {
				r.Fields["application"][1].Paths = []string{"field_values."}
				return r
			},
			path: "fields.application.app_code", contain: "后面没有写字段名",
		},
		{
			name: "完全未知的路径",
			mutate: func(r domain.Rules) domain.Rules {
				r.Fields["application"][1].Paths = []string{"totally_unknown"}
				return r
			},
			path: "fields.application.app_code", contain: "totally_unknown",
		},
		{
			name: "业务键模板占位符越界",
			mutate: func(r domain.Rules) domain.Rules {
				r.Keys["application"] = domain.ValueRule{Mode: "template", Template: "cmdb:{no_such_field}"}
				return r
			},
			path: "keys.application", contain: "{no_such_field} 不在字段目录或根字段白名单内",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			issues := ValidateRules(tc.mutate(baseRules()), model, catalog)
			found := false
			for _, i := range issues {
				if i.Level == "warning" && i.Path == tc.path && strings.Contains(i.Message, tc.contain) {
					found = true
				}
				if i.Blocking() {
					t.Fatalf("告警场景不应有阻断错误: %+v", i)
				}
			}
			if !found {
				t.Fatalf("应有告警（path=%s, 含 %q）: %+v", tc.path, tc.contain, issues)
			}
		})
	}
}

// TestValidateRulesErrors：错误路径阻断保存——未知实体类型、关系类型不在模型、
// 关系属性占位符越界。
func TestValidateRulesErrors(t *testing.T) {
	model := modeltest.AiopsModel(t)
	catalog := fixtureCatalog()

	// 未知实体类型。
	r1 := baseRules()
	r1.Entities[1].EntityType = "unknown_kind"
	issues := ValidateRules(r1, model, catalog)
	expectIssue(t, issues, "error", "entities.*", "unknown_kind 不在当前模型中")

	// 关系类型不在模型关系元素中。
	r2 := baseRules()
	r2.Relations[0].Type = "no_such_rel"
	issues = ValidateRules(r2, model, catalog)
	expectIssue(t, issues, "error", "relations.0", "no_such_rel 不在当前模型的关系元素中")

	// 关系属性模板占位符越界。
	r3 := baseRules()
	r3.Relations[0].Attrs["evidence_url"] = domain.ValueRule{Mode: "template", Template: "{bogus}"}
	issues = ValidateRules(r3, model, catalog)
	expectIssue(t, issues, "error", "relations.0.attrs.evidence_url", "{bogus} 不在可用列表里")
}

func expectIssue(t *testing.T, issues []domain.Issue, level, path, contain string) {
	t.Helper()
	for _, i := range issues {
		if i.Level == level && i.Path == path && strings.Contains(i.Message, contain) {
			if !i.Blocking() {
				t.Fatalf("error 级问题应阻断: %+v", i)
			}
			return
		}
	}
	t.Fatalf("应有 %s（path=%s, 含 %q）: %+v", level, path, contain, issues)
}
