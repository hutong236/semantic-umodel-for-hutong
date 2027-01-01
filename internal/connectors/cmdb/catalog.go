package cmdb

import (
	"sort"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
)

// buildCatalog 汇总字段目录（cmdb-engineering.md 第 2 节）：设备模型里定义的字段
// 加上通用字段，每个字段标注出现在哪些模型里、有多少台设备有值。
// 目录只覆盖 field_values 下的自定义字段；设备根字段是固定结构（id、cmdb_id、name、
// status、model_id、model_name、model_category），由转换层按固定清单校验。
func buildCatalog(models, commonFields, devices []map[string]any) []domain.CatalogField {
	byName := map[string]*domain.CatalogField{}
	add := func(name, label, fieldType string, modelID int64) {
		f, ok := byName[name]
		if !ok {
			f = &domain.CatalogField{Name: name, Label: label, Type: fieldType, Group: "field_values"}
			byName[name] = f
		}
		if label != "" && f.Label == "" {
			f.Label = label
		}
		if fieldType != "" && f.Type == "" {
			f.Type = fieldType
		}
		if modelID > 0 {
			f.InModels = append(f.InModels, modelID)
		}
	}
	for _, m := range models {
		id := int64Of(m["id"])
		fields, _ := m["fields"].([]any)
		for _, raw := range fields {
			f, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			name, _ := f["name"].(string)
			label, _ := f["label"].(string)
			fieldType, _ := f["type"].(string)
			add(name, label, fieldType, id)
		}
	}
	for _, f := range commonFields {
		name, _ := f["name"].(string)
		label, _ := f["label"].(string)
		fieldType, _ := f["type"].(string)
		add(name, label, fieldType, 0)
	}
	// 统计有多少台设备有值。
	for _, d := range devices {
		values, _ := d["field_values"].(map[string]any)
		for name, v := range values {
			if emptyValue(v) {
				continue
			}
			if f, ok := byName[name]; ok {
				f.WithValues++
			}
		}
	}
	out := make([]domain.CatalogField, 0, len(byName))
	for _, f := range byName {
		sort.Slice(f.InModels, func(i, j int) bool { return f.InModels[i] < f.InModels[j] })
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func int64Of(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case int64:
		return t
	case int:
		return int64(t)
	}
	return 0
}

// emptyValue 报告值是否为空：nil、空串、空数组与空对象不算“有值”。
func emptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}
