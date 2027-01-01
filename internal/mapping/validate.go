package mapping

import (
	"fmt"
	"strings"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
)

// ValidateRules 保存映射配置前按当前模型与字段目录校验（mapping-engine
// Requirement 3）：目标实体类型/字段/关系元素必须在模型中；必填字段必须配置
// 映射；候选路径写法与模板占位符按目录白名单检查。错误阻止保存，警告允许保存。
func ValidateRules(rules domain.Rules, model domain.Model, catalog []domain.CatalogField) []domain.Issue {
	issues := []domain.Issue{}
	catalogNames := map[string]bool{}
	for _, f := range catalog {
		catalogNames[f.Name] = true
	}
	declared := map[string]domain.EntitySet{}
	for _, es := range model.EntitySets {
		declared[es.Kind] = es
	}

	// 实体映射：目标实体类型必须在模型里；'*' 通配允许空类型（不转换）。
	perKind := map[string]bool{}
	for _, e := range rules.Entities {
		if e.EntityType == "" {
			continue
		}
		if _, ok := declared[e.EntityType]; !ok {
			issues = append(issues, domain.Issue{
				Level: "error", Source: domain.SourceCMDB, Code: "INVALID_RULE",
				Message: fmt.Sprintf("实体类型 %s 不在当前模型中", e.EntityType),
				Path:    "entities." + e.Record,
			})
			continue
		}
		perKind[e.EntityType] = true
	}

	// 业务键：每类映射实体一条规则；模板占位符在目录白名单内。
	for kind := range perKind {
		rule, ok := rules.Keys[kind]
		if !ok {
			issues = append(issues, domain.Issue{
				Level: "error", Source: domain.SourceCMDB, Code: "INVALID_RULE",
				Message: fmt.Sprintf("实体类型 %s 缺少业务键规则", kind),
				Path:    "keys." + kind,
			})
			continue
		}
		issues = append(issues, validateValueRulePaths(rule, catalogNames, "keys."+kind)...)
	}

	// 字段映射：目标字段必须为模型声明；必填字段必须配置；paths 写法按目录。
	for kind, fields := range rules.Fields {
		es, ok := declared[kind]
		if !ok {
			continue // 未映射的实体类型字段由实体映射错误覆盖
		}
		declaredFields := map[string]bool{}
		for _, f := range es.Fields {
			declaredFields[f.Name] = true
		}
		required := map[string]bool{}
		for _, f := range fields {
			if f.Name == "" {
				issues = append(issues, domain.Issue{
					Level: "error", Source: domain.SourceCMDB, Code: "INVALID_RULE",
					Message: "字段映射缺少 name", Path: "fields." + kind,
				})
				continue
			}
			if !declaredFields[f.Name] {
				issues = append(issues, domain.Issue{
					Level: "error", Source: domain.SourceCMDB, Code: "INVALID_RULE",
					Message: fmt.Sprintf("目标字段 %s 不是模型为实体类型 %s 声明的字段", f.Name, kind),
					Path:    "fields." + kind + "." + f.Name,
				})
				continue
			}
			if f.Required {
				required[f.Name] = true
			}
			if f.Mode == "paths" {
				issues = append(issues, validateValueRulePaths(f, catalogNames, "fields."+kind+"."+f.Name)...)
			}
		}
		for name := range required {
			configured := false
			for _, f := range fields {
				if f.Name == name {
					configured = true
				}
			}
			if !configured {
				issues = append(issues, domain.Issue{
					Level: "error", Source: domain.SourceCMDB, Code: "INVALID_RULE",
					Message: fmt.Sprintf("必填字段 %s 必须配置映射", name),
					Path:    "fields." + kind + "." + name,
				})
			}
		}
	}

	// 关系映射：类型必须在模型关系元素里（端点组合由模型推导）。
	for i, r := range rules.Relations {
		if r.Type == "" {
			continue // 显式不映射
		}
		if len(model.RelationsOf(r.Type)) == 0 {
			issues = append(issues, domain.Issue{
				Level: "error", Source: domain.SourceCMDB, Code: "INVALID_RULE",
				Message: fmt.Sprintf("关系类型 %s 不在当前模型的关系元素中", r.Type),
				Path:    fmt.Sprintf("relations.%d", i),
			})
		}
		for name, attr := range r.Attrs {
			if attr.Mode != "template" {
				continue
			}
			for _, ph := range placeholdersOf(attr.Template) {
				if !containsString(relationTemplateVars, ph) {
					issues = append(issues, domain.Issue{
						Level: "error", Source: domain.SourceCMDB, Code: "INVALID_RULE",
						Message: fmt.Sprintf("关系属性 %s 的模板占位符 {%s} 不在可用列表里", name, ph),
						Path:    fmt.Sprintf("relations.%d.attrs.%s", i, name),
					})
				}
			}
		}
	}
	return issues
}

// validateValueRulePaths 检查候选路径写法（保存时与设备无关的部分）；
// 写法问题按警告处理（允许保存），目录字段缺失信息随运行时警告报告。
func validateValueRulePaths(rule domain.ValueRule, catalogNames map[string]bool, path string) []domain.Issue {
	issues := []domain.Issue{}
	if rule.Mode != "paths" {
		if rule.Mode == "template" {
			for _, ph := range placeholdersOf(rule.Template) {
				if !containsString(cmdbRootKeys, ph) && !catalogNames[ph] && ph != "key" {
					issues = append(issues, domain.Issue{
						Level: "warning", Source: domain.SourceCMDB, Code: "INVALID_RULE",
						Message: fmt.Sprintf("模板占位符 {%s} 不在字段目录或根字段白名单内", ph),
						Path:    path,
					})
				}
			}
		}
		return issues
	}
	for _, p := range rule.Paths {
		if msg := staticPathFormError(p, catalogNames); msg != "" {
			issues = append(issues, domain.Issue{
				Level: "warning", Source: domain.SourceCMDB, Code: "INVALID_RULE",
				Message: msg, Path: path,
			})
		}
	}
	return issues
}

// staticPathFormError 与设备无关的路径写法检查（与运行时 pathFormError 一致口径）。
func staticPathFormError(p string, catalogNames map[string]bool) string {
	if rest, ok := strings.CutPrefix(p, "field_values."); ok {
		if rest == "" {
			return "“field_values.” 后面没有写字段名"
		}
		if containsString(cmdbRootKeys, rest) && !catalogNames[rest] {
			return rest + " 是设备的根字段，去掉前缀，写成 " + rest
		}
		return ""
	}
	if containsString(cmdbRootKeys, p) {
		return ""
	}
	if containsString(cmdbCommonKeys, p) {
		return p + " 是通用字段，要写成 field_values." + p
	}
	if catalogNames[p] {
		return p + " 是设备的自定义字段，要写成 field_values." + p
	}
	return "“" + p + "”既不是设备的根字段，也没有带 field_values. 前缀"
}
