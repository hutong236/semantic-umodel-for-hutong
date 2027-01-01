// Package mapping 实现统一映射配置的执行（模型适配第 3 节、映射执行规范）：
// 纯函数 Convert 把原始快照转换为实体候选与关系候选。转换代码不含写死的
// 字段对应——实体归属、业务键、字段取值与关系元素全部来自配置，目标字段
// 必须是当前模型声明的字段；合法端点组合从模型关系元素推导。
package mapping

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
)

// 问题代码（run_outputs issues 与 API 的 code 字段）。
const (
	codeFieldStructure  = "FIELD_STRUCTURE" // 字段取值警告：候选路径在该设备上无此字段
	codeRequiredMissing = "REQUIRED_FIELD"  // 必填字段取不到值，阻断本轮合成
	codeRelationSkipped = "RELATION_SKIPPED"
	codeDuplicateKey    = "DUPLICATE_KEY"  // 不同原始记录映射出同类型同业务键
	codeEmptyKey        = "EMPTY_KEY"      // 业务键解析为空
	codeEntitySkipped   = "ENTITY_SKIPPED" // 记录种类未映射或指定不转换（提示级别）
)

// CMDB 设备根字段（cmdb-logic.md 3.2，固定结构）。
var cmdbRootKeys = []string{"id", "cmdb_id", "name", "status", "model_id", "model_name", "model_category"}

// CMDB 通用字段（对所有设备模型生效）。
var cmdbCommonKeys = []string{"department", "owner"}

// 关系属性模板允许的占位符。
var relationTemplateVars = []string{"url", "source_device_id", "target_device_id", "relation_id"}

// Convert 实现 domain.Transformer（架构 §2.1）：签名冻结，纯函数。
// 同一输入与时钟得到相同结果；无网络与数据库访问。
func Convert(snapshot domain.RawSnapshot, rules domain.Rules, model domain.Model) ([]domain.Candidate, []domain.Edge, []domain.Issue) {
	switch snapshot.Source {
	case domain.SourceCMDB:
		return convertCMDB(snapshot, rules, model)
	default:
		// M2a 仅交付 CMDB 纵切；其余来源在 M4 按各自工程文档接入。
		return nil, nil, []domain.Issue{{
			Level: "error", Source: snapshot.Source, Code: "SOURCE_NOT_IMPLEMENTED",
			Message: "来源 " + snapshot.Source + " 的转换尚未实现",
		}}
	}
}

// cmdbCtx 是 CMDB 快照的查询索引。
type cmdbCtx struct {
	byID       map[float64]map[string]any
	modelByID  map[float64]map[string]any
	modelName  map[float64]string
	modelField map[float64]map[string]bool
	allFields  map[string]bool
	relTypes   map[string]string
}

func buildCtx(snapshot domain.RawSnapshot) *cmdbCtx {
	c := &cmdbCtx{
		byID:       map[float64]map[string]any{},
		modelByID:  map[float64]map[string]any{},
		modelName:  map[float64]string{},
		modelField: map[float64]map[string]bool{},
		allFields:  map[string]bool{},
		relTypes:   map[string]string{},
	}
	for _, m := range snapshot.Records["device_models"] {
		id := numOf(m["id"])
		c.modelByID[id] = m
		if name, ok := m["name"].(string); ok {
			c.modelName[id] = name
		}
		fields := map[string]bool{}
		if list, ok := m["fields"].([]any); ok {
			for _, raw := range list {
				if f, ok := raw.(map[string]any); ok {
					if name, ok := f["name"].(string); ok && name != "" {
						fields[name] = true
						c.allFields[name] = true
					}
				}
			}
		}
		c.modelField[id] = fields
	}
	for _, d := range snapshot.Records["devices"] {
		c.byID[numOf(d["id"])] = d
	}
	for _, rt := range snapshot.Records["relation_types"] {
		if code, ok := rt["code"].(string); ok {
			name, _ := rt["name"].(string)
			c.relTypes[code] = name
		}
	}
	return c
}

func (c *cmdbCtx) pathExists(device map[string]any, p string) bool {
	if rest, ok := strings.CutPrefix(p, "field_values."); ok {
		if rest == "" {
			return false
		}
		if containsString(cmdbCommonKeys, rest) {
			return true
		}
		return c.modelField[numOf(device["model_id"])][rest]
	}
	return containsString(cmdbRootKeys, p)
}

// getPath 按 fixed 语义取值：field_values.<名> 从自定义字段取，其余从根字段取。
func getPath(device map[string]any, p string) any {
	if rest, ok := strings.CutPrefix(p, "field_values."); ok {
		values, _ := device["field_values"].(map[string]any)
		return values[rest]
	}
	return device[p]
}

// pathFormError 报告候选路径写法问题（与设备无关的部分）。
func (c *cmdbCtx) pathFormError(p string) string {
	if rest, ok := strings.CutPrefix(p, "field_values."); ok {
		if rest == "" {
			return "“field_values.” 后面没有写字段名"
		}
		if containsString(cmdbRootKeys, rest) && !c.allFields[rest] {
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
	if c.allFields[p] {
		return p + " 是设备的自定义字段，要写成 field_values." + p
	}
	return "“" + p + "”既不是设备的根字段，也没有带 field_values. 前缀"
}

func convertCMDB(snapshot domain.RawSnapshot, rules domain.Rules, model domain.Model) ([]domain.Candidate, []domain.Edge, []domain.Issue) {
	ctx := buildCtx(snapshot)
	issues := []domain.Issue{}
	now := snapshot.ObservedAt

	// 1. 范围与归属：只保留同步范围内的设备；范围外不产生实体也不记提示。
	type scoped struct {
		id   float64
		d    map[string]any
		kind string
	}
	scope := []scoped{}
	inScope := map[float64]bool{}
	// dropped 记录范围内设备未产生实体候选的实际原因，供关系跳过时按真实原因区分
	// 文案（无映射 / 必填的业务键取不到值），不再笼统归为「服务取不到业务键」。
	dropped := map[float64]string{}
	for _, id := range rules.Selection.IncludeDeviceIDs {
		d, ok := ctx.byID[float64(id)]
		if !ok {
			// 范围里的设备已不在 CMDB：记提示。
			issues = append(issues, domain.Issue{
				Level: "info", Source: domain.SourceCMDB, Code: "DEVICE_MISSING",
				Message: fmt.Sprintf("采集范围里的设备 %s 已不在 CMDB 里，转换时跳过它", formatNum(float64(id))),
				Record:  "device:" + formatNum(float64(id)),
			})
			continue
		}
		// CMDB 记录种类按设备模型判定：record 是设备模型 id。
		kind := entityTypeFor(rules, strconv.FormatInt(int64(numOf(d["model_id"])), 10))
		inScope[float64(id)] = true
		if kind == "" {
			// 显式不转换：不产生候选也不记提示；关系另一端引用它时按「无映射」说明。
			dropped[float64(id)] = "设备类型没有映射到实体类型"
			continue
		}
		if _, ok := model.EntitySetByName(fullNameOf(model, kind)); !ok {
			issues = append(issues, domain.Issue{
				Level: "error", Source: domain.SourceCMDB, Code: "INVALID_RULE",
				Message: fmt.Sprintf("实体类型 %s 不在当前模型中", kind),
				Path:    "entities", Record: "device:" + formatNum(float64(id)),
			})
			dropped[float64(id)] = "实体类型不在当前模型中"
			continue
		}
		scope = append(scope, scoped{id: float64(id), d: d, kind: kind})
	}

	// 2. 业务键与字段映射：逐台设备组装候选。
	kept := map[float64]struct {
		kind string
		key  string
	}{}
	entities := []domain.Candidate{}
	// 按设备数字 id 升序处理，保证同输入同输出。
	sort.Slice(scope, func(i, j int) bool { return scope[i].id < scope[j].id })
	for _, x := range scope {
		idStr := formatNum(x.id)
		key, keyErr := evalKeyRule(rules.Keys[x.kind], x.d, ctx, rules)
		if keyErr != nil {
			issues = append(issues, domain.Issue{
				Level: "error", Source: domain.SourceCMDB, Code: codeEmptyKey,
				Message: fmt.Sprintf("设备 %s 归为 %s，但业务键解析失败: %v，本轮不合成、不写入", idStr, x.kind, keyErr),
				Path:    "keys." + x.kind, Record: "device:" + idStr,
			})
			dropped[x.id] = "业务键解析失败"
			continue
		}
		if key == "" {
			issues = append(issues, domain.Issue{
				Level: "error", Source: domain.SourceCMDB, Code: codeEmptyKey,
				Message: fmt.Sprintf("设备 %s 归为 %s，但业务键为空，本轮不合成、不写入", idStr, x.kind),
				Path:    "keys." + x.kind, Record: "device:" + idStr,
			})
			dropped[x.id] = "必填的业务键取不到值"
			continue
		}
		fields := map[string]string{}
		meta := map[string]domain.FieldEvidence{}
		for _, entry := range rules.Fields[x.kind] {
			if entry.Name == "" {
				continue
			}
			value, evidence, warnText := evalFieldEntry(entry, x.d, ctx, key, model, x.kind, now)
			fields[entry.Name] = value
			if evidence != nil {
				meta[entry.Name] = *evidence
			}
			if entry.Required && value == "" {
				issues = append(issues, domain.Issue{
					Level: "error", Source: domain.SourceCMDB, Code: codeRequiredMissing,
					Message: fmt.Sprintf("设备 %s（%s）的“%s”没有值，它是必填字段，本轮不合成、不写入",
						idStr, ctx.modelName[numOf(x.d["model_id"])], labelOf(model, x.kind, entry.Name)),
					Path: "fields." + x.kind + "." + entry.Name, Record: "device:" + idStr,
				})
			}
			if warnText != "" {
				issues = append(issues, domain.Issue{
					Level: "warning", Source: domain.SourceCMDB, Code: codeFieldStructure,
					Message: warnText,
					Path:    "fields." + x.kind + "." + entry.Name, Record: x.d["name"].(string) + "（" + idStr + "）",
				})
			}
		}
		// 只写模型声明的字段：映射目标字段必须在模型里（保存时校验，此处兜底过滤）。
		if es, ok := model.EntitySetByName(fullNameOf(model, x.kind)); ok {
			for name := range fields {
				if !declaresField(es, name) {
					delete(fields, name)
					delete(meta, name)
				}
			}
		}
		kept[x.id] = struct {
			kind string
			key  string
		}{x.kind, key}
		entities = append(entities, domain.Candidate{
			EntitySet:  fullNameOf(model, x.kind),
			Kind:       x.kind,
			Key:        key,
			RawKey:     key,
			Source:     domain.SourceCMDB,
			RecordRef:  "device:" + idStr,
			Fields:     fields,
			FieldMeta:  meta,
			ObservedAt: now,
		})
	}

	// 同键异设备阻断：同一实体类型下不同原始记录映射出相同业务键时阻断。
	seenKey := map[string]string{} // kind|key → 首个设备 ID
	for _, x := range scope {
		k, ok := kept[x.id]
		if !ok {
			continue
		}
		idStr := formatNum(x.id)
		if first, dup := seenKey[x.kind+"|"+k.key]; dup {
			issues = append(issues, domain.Issue{
				Level: "error", Source: domain.SourceCMDB, Code: codeDuplicateKey,
				Message: fmt.Sprintf("设备 %s 与设备 %s 映射出同类型同业务键 %s/%s，禁止静默合并，本轮不合成、不写入",
					first, idStr, x.kind, k.key),
				Path: "keys." + x.kind, Record: "device:" + idStr,
			})
			continue
		}
		seenKey[x.kind+"|"+k.key] = idStr
	}

	// 3. 关系映射：先校验属性模板占位符（同一模板只报一次）。
	// from 的写法允许 "runs_on" 与 "cmdbRelation:runs_on" 两种（后者为文档示例形态）。
	relRules := map[string]domain.RelationRule{}
	seenTpl := map[string]bool{}
	for _, entry := range rules.Relations {
		relRules[entry.From] = entry
		if rest, ok := strings.CutPrefix(entry.From, "cmdbRelation:"); ok {
			relRules[rest] = entry
		} else {
			relRules["cmdbRelation:"+entry.From] = entry
		}
		for _, attr := range entry.Attrs {
			if attr.Mode != "template" || seenTpl[attr.Template] {
				continue
			}
			seenTpl[attr.Template] = true
			for _, ph := range placeholdersOf(attr.Template) {
				if !containsString(relationTemplateVars, ph) {
					issues = append(issues, domain.Issue{
						Level: "error", Source: domain.SourceCMDB, Code: "INVALID_RULE",
						Message: fmt.Sprintf("证据地址模板里的占位符 {%s} 不在可用列表里", ph),
						Path:    "relations",
					})
				}
			}
		}
	}

	// 4. 组装关系候选：按关系 id 升序保证确定性。
	edges := []domain.Edge{}
	relations := append([]map[string]any(nil), snapshot.Records["relations"]...)
	sort.Slice(relations, func(i, j int) bool {
		return numOf(relations[i]["id"]) < numOf(relations[j]["id"])
	})
	for _, rel := range relations {
		id := numOf(rel["id"])
		idStr := formatNum(id)
		relType, _ := rel["relation_type"].(string)
		src := numOf(rel["source_device_id"])
		dst := numOf(rel["target_device_id"])
		// 两端都不在同步范围（或未产生候选）：静默跳过，不计提示。
		_, srcKept := kept[src]
		_, dstKept := kept[dst]
		if !srcKept && !dstKept {
			continue
		}
		skip := domain.SkipReason{
			RecordRef: "relation:" + idStr, Type: relType,
			TypeName: ctx.relTypes[relType],
			Src:      formatNum(src), Dst: formatNum(dst),
		}
		if d, ok := ctx.byID[src]; ok {
			skip.SrcName, _ = d["name"].(string)
		}
		if d, ok := ctx.byID[dst]; ok {
			skip.DstName, _ = d["name"].(string)
		}
		sk := func(reason, detail string) {
			skip.Reason, skip.Detail = reason, detail
			issues = append(issues, domain.Issue{
				Level: "info", Source: domain.SourceCMDB, Code: codeRelationSkipped,
				Message: detail, Record: skip.RecordRef, Skip: &skip,
			})
		}
		if !srcKept || !dstKept {
			missing := src
			if srcKept {
				missing = dst
			}
			if !inScope[missing] {
				sk("另一端不在采集范围内", fmt.Sprintf("设备 %s 不在采集范围内", formatNum(missing)))
				continue
			}
			// 范围内却没有候选：按候选组装阶段的真实原因说明（无映射 / 业务键解析
			// 失败 / 必填的业务键取不到值）。
			reason, ok := dropped[missing]
			if !ok {
				reason = "没有产生实体候选"
			}
			sk(reason, fmt.Sprintf("设备 %s %s，这台设备本轮不合成，关系随之跳过", formatNum(missing), reason))
			continue
		}
		rule, mapped := relRules["cmdbRelation:"+relType]
		if !mapped || !rule.IsEnabled() || rule.Type == "" {
			sk("关系类型没有映射", fmt.Sprintf("CMDB 关系类型 %s 没有对应 UModel 关系类型", relType))
			continue
		}
		srcKind := kept[src].kind
		dstKind := kept[dst].kind
		if !isLegalPair(model, srcKind, rule.Type, dstKind) {
			sk("端点组合不合法", fmt.Sprintf("%s → %s 不是 %s 的合法端点",
				labelOf(model, srcKind, ""), labelOf(model, dstKind, ""), rule.Type))
			continue
		}
		attrs := map[string]string{}
		attrMeta := map[string]domain.FieldEvidence{}
		vars := map[string]any{
			"url": snapshot.BaseURL, "source_device_id": formatNum(src),
			"target_device_id": formatNum(dst), "relation_id": idStr,
		}
		for name, attr := range rule.Attrs {
			switch attr.Mode {
			case "template":
				attrs[name] = fillTemplate(attr.Template, vars)
			case "const":
				attrs[name] = textOf(attr.Value)
			}
			attrMeta[name] = domain.FieldEvidence{
				Source: domain.SourceCMDB, Record: "relation:" + idStr,
				Path: attr.Template, ObservedAt: now,
			}
		}
		edges = append(edges, domain.Edge{
			SrcKind: srcKind, SrcKey: kept[src].key,
			DstKind: dstKind, DstKey: kept[dst].key,
			Type: rule.Type, Source: domain.SourceCMDB,
			RecordRef: "relation:" + idStr,
			Fields:    attrs, FieldMeta: attrMeta,
			ObservedAt: now,
		})
	}

	return entities, edges, issues
}

// entityTypeFor 按实体映射判定记录种类：指定条目优先，否则 '*' 默认；空值不转换。
func entityTypeFor(rules domain.Rules, record string) string {
	var dflt string
	for _, e := range rules.Entities {
		if e.Record == "*" {
			dflt = e.EntityType
			continue
		}
		if e.Record == record {
			return e.EntityType
		}
	}
	return dflt
}

// evalKeyRule 计算业务键：template / paths / const。paths 按顺序取第一个有值
// （0 与 false 有值）；normalize 时按别名表归一并 trim。
func evalKeyRule(rule domain.ValueRule, device map[string]any, ctx *cmdbCtx, rules domain.Rules) (string, error) {
	switch rule.Mode {
	case "const":
		return strings.TrimSpace(textOf(rule.Value)), nil
	case "template":
		vars := map[string]any{}
		for _, k := range cmdbRootKeys {
			vars[k] = device[k]
		}
		key := fillTemplate(rule.Template, vars)
		if strings.Contains(key, "{") {
			return "", fmt.Errorf("模板 %s 存在未解析的占位符", rule.Template)
		}
		return key, nil
	case "paths":
		for _, p := range rule.Paths {
			if ctx.pathExists(device, p) {
				if v := getPath(device, p); hasVal(v) {
					raw := strings.TrimSpace(textOf(v))
					if rule.Normalize {
						return aliasNormalize(raw, rules), nil
					}
					return raw, nil
				}
			}
		}
		return "", nil
	default:
		return "", fmt.Errorf("业务键规则 mode %q 不受支持", rule.Mode)
	}
}

func aliasNormalize(raw string, rules domain.Rules) string {
	if mapped, ok := rules.Params["aliases"].(map[string]any); ok {
		if v, ok := mapped[raw].(string); ok {
			return v
		}
	}
	return raw
}

// evalFieldEntry 计算一个字段映射的取值；返回文本值、证据与结构警告文本。
// 可选文本缺失写空字符串；0 与 false 是有效值。
func evalFieldEntry(entry domain.ValueRule, device map[string]any, ctx *cmdbCtx, key string, model domain.Model, kind string, observedAt int64) (string, *domain.FieldEvidence, string) {
	idStr := formatNum(numOf(device["id"]))
	evidence := domain.FieldEvidence{
		Source:     domain.SourceCMDB,
		Record:     "device:" + idStr,
		ObservedAt: observedAt,
	}
	switch entry.Mode {
	case "paths":
		for _, p := range entry.Paths {
			if ctx.pathExists(device, p) {
				if v := getPath(device, p); hasVal(v) {
					evidence.Path = p
					return textOf(v), &evidence, ""
				}
			}
		}
		// 全部候选路径在这台设备上取不到值：区分“结构里没有这个字段”与“有字段没填值”。
		exists := false
		for _, p := range entry.Paths {
			if ctx.pathExists(device, p) {
				exists = true
				break
			}
		}
		if !exists {
			bad := []string{}
			for _, p := range entry.Paths {
				if msg := ctx.pathFormError(p); msg != "" {
					bad = append(bad, msg)
				}
			}
			label := labelOf(model, kind, entry.Name)
			var text string
			if len(bad) > 0 {
				text = fmt.Sprintf("候选路径的写法不对：%s。这台设备因此取不到“%s”，同步后%s会是空的",
					strings.Join(bad, "；"), label, label)
			} else {
				modelName, _ := device["model_name"].(string)
				text = fmt.Sprintf("设备 %s（%s）在 CMDB 里没有“%s”这个字段，同步后%s会是空的",
					idStr, modelName, label, label)
			}
			if entry.Required {
				text += "；它是必填字段，这一轮会报错"
			}
			return "", nil, text
		}
		return "", nil, "" // 有字段但没填值：写空字符串，不警告
	case "const":
		return textOf(entry.Value), &evidence, ""
	case "template":
		vars := map[string]any{}
		for _, k := range cmdbRootKeys {
			vars[k] = device[k]
		}
		vars["key"] = key
		return fillTemplate(entry.Template, vars), &evidence, ""
	case "key":
		return key, &evidence, ""
	default:
		return "", nil, ""
	}
}

// isLegalPair 从模型关系元素推导合法端点组合。
func isLegalPair(model domain.Model, srcKind, relType, dstKind string) bool {
	srcFull := fullNameOf(model, srcKind)
	dstFull := fullNameOf(model, dstKind)
	for _, r := range model.Relations {
		if r.Type == relType && r.Src == srcFull && r.Dst == dstFull {
			return true
		}
	}
	return false
}

func fullNameOf(model domain.Model, kind string) string {
	for _, es := range model.EntitySets {
		if es.Kind == kind {
			return es.Name
		}
	}
	return kind
}

func declaresField(es domain.EntitySet, name string) bool {
	for _, f := range es.Fields {
		if f.Name == name {
			return true
		}
	}
	return false
}

// labelOf 取模型字段显示名；kind 为空串时返回实体类型显示名。
func labelOf(model domain.Model, kind, field string) string {
	es, ok := model.EntitySetByName(fullNameOf(model, kind))
	if !ok {
		return field
	}
	if field == "" {
		if es.Label != "" {
			return es.Label
		}
		return kind
	}
	for _, f := range es.Fields {
		if f.Name == field {
			if f.Label != "" {
				return f.Label
			}
			return field
		}
	}
	return field
}

// hasVal 报告值是否有值：nil、缺失与纯空白无值；0 与 false 有值。
func hasVal(v any) bool {
	if v == nil {
		return false
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) != ""
	}
	return true
}

// textOf 把标量值转成文本（映射执行规范“值与缺失”表）。
func textOf(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	case []any, map[string]any:
		raw, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(raw)
	default:
		return fmt.Sprintf("%v", t)
	}
}

func numOf(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int64:
		return float64(t)
	case int:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	}
	return 0
}

func formatNum(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// placeholdersOf 提取模板占位符（{name} 形态，name 限 [a-z_]）。
func placeholdersOf(tpl string) []string {
	out := []string{}
	seen := map[string]bool{}
	for i := 0; i < len(tpl); i++ {
		if tpl[i] != '{' {
			continue
		}
		end := strings.IndexByte(tpl[i:], '}')
		if end < 0 {
			break
		}
		name := tpl[i+1 : i+end]
		if name != "" && isPlaceholderName(name) && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
		i += end
	}
	return out
}

func isPlaceholderName(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && r != '_' {
			return false
		}
	}
	return len(s) > 0
}

// fillTemplate 填充模板：有值占位符替换为文本，无值保留原样。
func fillTemplate(tpl string, vars map[string]any) string {
	out := tpl
	for _, ph := range placeholdersOf(tpl) {
		if v, ok := vars[ph]; ok && hasVal(v) {
			out = strings.ReplaceAll(out, "{"+ph+"}", textOf(v))
		}
	}
	return out
}
