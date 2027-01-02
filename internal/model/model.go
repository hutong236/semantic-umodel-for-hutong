// Package model 读取并规范化 uModel 线上模型：查询接口读取、完整副本与规范化摘要、
// 完整/兼容两份指纹（模型适配第 1、9 节 MA1）。读取失败有副本时降级 cached=true。
package model

import (
	"encoding/json"
	"fmt"
	"maps"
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

// ParseQueryResponse 从查询响应中解析规范化模型。真实形状（BUG-6 ymall-test 实测）：
// 元素列表在 data.data 行式数组，data.header 按列声明 kind/domain/name/version/spec，
// 实体集与关系的定义在 spec 列（fields、src/dest、entity_link_type 等）。
// 兼容回退：元素列表仍按 data/items/elements/result 的推断对象形状提取
// （Gate A scope 决策 5）。只解析 entity_set 与 entity_set_link 两类元素入模型，
// 其余 kind 不入元素但完整响应 envelope 保留在 Document。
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
			spec := specOf(el)
			es := domain.EntitySet{Name: name, Kind: shortName(name)}
			es.Label = elementLabel(el, spec)
			fields, _ := spec["fields"].([]any)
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
				es.Fields = append(es.Fields, domain.ModelField{Name: fieldName, Type: fieldType, Label: fieldLabel(f)})
			}
			m.EntitySets = append(m.EntitySets, es)
		case "entity_set_link":
			spec := specOf(el)
			// 关系语义对齐 domain.RelationElem 与消费方口径：Type 取短关系类型
			// （真实形状 entity_link_type，如 contains；映射规则、派生关系与
			// validate.RelationsOf 均按短类型匹配），Src/Dst 取端点实体集全名
			// （isLegalPair 按全名比较端点）。
			src := linkEndpoint(spec["src"])
			dst := linkEndpoint(spec["dest"])
			if dst == "" {
				dst = linkEndpoint(spec["dst"])
			}
			relType, _ := spec["entity_link_type"].(string)
			if relType == "" {
				relType, _ = spec["relation_type"].(string)
			}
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

// specOf 返回元素的定义对象：真实形状（行式列）在 spec 列里，旧推断形状的
// 字段直接在元素上。
func specOf(el map[string]any) map[string]any {
	if spec, ok := el["spec"].(map[string]any); ok {
		return spec
	}
	return el
}

// extractElements 提取元素列表：真实形状 data.data 行式数组（header 声明列名）
// 优先，其余按 items/elements/result 与 data 的推断形状回退。
func extractElements(envelope map[string]any) []map[string]any {
	if elements := rowEnvelopeElements(envelope); elements != nil {
		return elements
	}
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

// rowEnvelopeElements 提取真实查询响应（data.data 行式数组）的元素列表：
// 每行按 data.header 的列名转为元素映射；对象行直接作为元素。
// 无法按列定位（无 header 的数组行）或无有效行时返回 nil，走旧形状回退。
func rowEnvelopeElements(envelope map[string]any) []map[string]any {
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil
	}
	rows, ok := data["data"].([]any)
	if !ok {
		return nil
	}
	header := headerNames(data["header"])
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		switch t := row.(type) {
		case []any:
			if len(header) == 0 {
				continue // 无列名可定位，交由旧形状回退判定
			}
			el := make(map[string]any, len(t))
			for i, cell := range t {
				if i >= len(header) {
					break
				}
				if header[i] == "" {
					continue // 无名列：保留位置但跳过命名
				}
				el[header[i]] = cell
			}
			out = append(out, el)
		case map[string]any:
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// headerNames 按位置对齐 header 列名：非字符串项视为无名列（保留位置、置空名），
// 不压缩索引，避免压缩列表导致后续列名映射整体错位；全部无名时视为无 header。
func headerNames(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	names := make([]string, len(arr))
	named := 0
	for i, raw := range arr {
		if name, ok := raw.(string); ok {
			names[i] = name
			named++
		}
	}
	if named == 0 {
		return nil
	}
	return names
}

// linkEndpoint 取关系端点实体集全名：真实形状是 {domain,kind,name} 对象（取
// name），旧推断形状是全名字符串。
func linkEndpoint(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		name, _ := t["name"].(string)
		return name
	}
	return ""
}

// elementLabel 取实体集显示名：旧形状顶层 label；真实形状 spec.label（实测为
// 字符串，display_name 为 null）或 spec.display_name。字符串与双语对象统一经
// displayNameLabel 归一，旧形状（字符串 label）行为不变。
func elementLabel(el, spec map[string]any) string {
	if label := displayNameLabel(el["label"]); label != "" {
		return label
	}
	if label := displayNameLabel(spec["label"]); label != "" {
		return label
	}
	return displayNameLabel(spec["display_name"])
}

// fieldLabel 取字段显示名：旧形状 label；真实形状 display_name。
func fieldLabel(f map[string]any) string {
	if label, _ := f["label"].(string); label != "" {
		return label
	}
	return displayNameLabel(f["display_name"])
}

// displayNameLabel 解析 display_name：字符串直接用；双语对象中文优先、英文兜底。
func displayNameLabel(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		if zh, ok := t["zh_cn"].(string); ok && zh != "" {
			return zh
		}
		en, _ := t["en_us"].(string)
		return en
	}
	return ""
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
// 剔除动态指标列表（metrics）与纯版本漂移（顶层 version）。真实形状的规格在
// spec 列内，其动态指标一并剔除。
func compatibilityFingerprint(elements []map[string]any) string {
	normalized := make([]map[string]any, 0, len(elements))
	for _, el := range elements {
		clone := map[string]any{}
		for k, v := range el {
			if k == "metrics" || k == "version" {
				continue // 动态指标清单与版本漂移不参与兼容判定
			}
			if spec, ok := v.(map[string]any); ok && k == "spec" {
				specClone := maps.Clone(spec)
				delete(specClone, "metrics")
				clone[k] = specClone
				continue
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
