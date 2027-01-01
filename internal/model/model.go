// Package model 读取并规范化 uModel 线上模型：查询接口读取、完整副本与规范化摘要、
// 完整/兼容两份指纹（模型适配第 1、9 节 MA1）。读取失败有副本时降级 cached=true。
package model

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
)

// 程序生成的公共字段：映射配置不映射它们，由合成层直接写入。
var programFields = map[string]bool{
	"id": true, "environment": true, "source": true, "observed_sources": true,
}

// QueryStatement 是读取线上元素清单的查询语句（umodel-model.md 配置来源节）。
const QueryStatement = ".umodel | sort name | limit 2000"

// ParseQueryResponse 从查询响应中解析规范化模型。响应形状是推断的适配点
// （Gate A scope 决策 5）：元素列表按 data/data.items/data.elements/data.result 顺序
// 提取，每个元素取 name、kind、fields、src/dst/relation_type；首次真实读取后按
// 实际结构微调本函数即可，其余层不受影响。
func ParseQueryResponse(workspace, domainName string, response []byte, readAt int64) (domain.Model, error) {
	var envelope map[string]any
	if err := json.Unmarshal(response, &envelope); err != nil {
		return domain.Model{}, fmt.Errorf("model: 查询响应不是 JSON: %w", err)
	}
	items := extractElements(envelope)
	if items == nil {
		return domain.Model{}, fmt.Errorf("model: 查询响应缺少元素列表")
	}

	m := domain.Model{
		Workspace:  workspace,
		DomainName: domainName,
		ReadAt:     readAt,
		Document:   envelope,
	}
	for _, el := range items {
		kind, _ := el["kind"].(string)
		name, _ := el["name"].(string)
		if name == "" {
			continue
		}
		switch kind {
		case "entity_set":
			es := domain.EntitySet{Name: name, Kind: shortName(name)}
			es.Label, _ = el["label"].(string)
			fields, _ := el["fields"].([]any)
			for _, raw := range fields {
				f, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				fieldName, _ := f["name"].(string)
				if fieldName == "" || strings.HasPrefix(fieldName, "__") {
					continue // 协议字段与观测时间字段不入映射候选
				}
				fieldType, _ := f["type"].(string)
				fieldLabel, _ := f["label"].(string)
				es.Fields = append(es.Fields, domain.ModelField{Name: fieldName, Type: fieldType, Label: fieldLabel})
			}
			m.EntitySets = append(m.EntitySets, es)
		case "entity_set_link":
			src, _ := el["src"].(string)
			dst, _ := el["dst"].(string)
			relType, _ := el["relation_type"].(string)
			if src == "" || dst == "" || relType == "" {
				continue
			}
			m.Relations = append(m.Relations, domain.RelationElem{Name: name, Type: relType, Src: src, Dst: dst})
		}
	}
	m.Fingerprint = fullFingerprint(items)
	m.Compatibility = compatibilityFingerprint(items)
	return m, nil
}

func extractElements(envelope map[string]any) []map[string]any {
	for _, key := range []string{"items", "elements", "result"} {
		if v, ok := envelope[key]; ok {
			if arr, ok := v.([]any); ok {
				return toMaps(arr)
			}
		}
	}
	switch v := envelope["data"].(type) {
	case []any:
		return toMaps(v)
	case map[string]any:
		for _, key := range []string{"items", "elements", "list"} {
			if arr, ok := v[key].([]any); ok {
				return toMaps(arr)
			}
		}
	}
	return nil
}

func toMaps(arr []any) []map[string]any {
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func shortName(full string) string {
	if idx := strings.LastIndex(full, "."); idx >= 0 {
		return full[idx+1:]
	}
	return full
}

// fullFingerprint 是完整指纹：元素名、版本与规范化内容（仅对象键排序）。
func fullFingerprint(elements []map[string]any) string {
	return "fp-full-" + sha256hex(canonical(elements))
}

// compatibilityFingerprint 是兼容指纹：保留结构、类型、关系端点、存储与引用，
// 剔除动态指标列表（metrics）与纯版本漂移（顶层 version）。
func compatibilityFingerprint(elements []map[string]any) string {
	normalized := make([]map[string]any, 0, len(elements))
	for _, el := range elements {
		clone := map[string]any{}
		for k, v := range el {
			if k == "metrics" || k == "version" {
				continue // 动态指标清单与版本漂移不参与兼容判定
			}
			clone[k] = v
		}
		normalized = append(normalized, clone)
	}
	return "fp-compat-" + sha256hex(canonical(normalized))
}

// canonical 序列化任意 JSON 值：对象键排序，数组顺序保留。
func canonical(v any) string {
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
			key, _ := json.Marshal(k)
			b.Write(key)
			b.WriteByte(':')
			b.WriteString(canonical(t[k]))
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
			b.WriteString(canonical(item))
		}
		b.WriteByte(']')
		return b.String()
	default:
		raw, err := json.Marshal(t)
		if err != nil {
			return "null"
		}
		return string(raw)
	}
}

// FieldsInclude 报告实体集是否声明了该业务字段（含公共字段）。
func FieldsInclude(es domain.EntitySet, name string) bool {
	for _, f := range es.Fields {
		if f.Name == name {
			return true
		}
	}
	return false
}

// IsProgramField 报告字段是否程序生成（id、environment、source、observed_sources）。
func IsProgramField(name string) bool { return programFields[name] }
