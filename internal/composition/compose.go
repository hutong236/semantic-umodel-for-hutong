// Package composition 实现合成（sync-engine.md 第 4 节）：按实体类型与业务键归并
// 候选，关系按起点 ID + 关系类型 + 终点 ID 去重，输出可直接分批提交 uModel 的
// 写入协议记录。纯函数：同一输入与时钟得到相同结果；无网络与数据库访问。
package composition

import (
	"sort"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
)

// Compose 实现 domain.Composer（架构 §2.1）：签名冻结，纯函数。
func Compose(candidates []domain.Candidate, edges []domain.Edge, comp domain.Composition, model domain.Model) (domain.Graph, []domain.Issue) {
	issues := []domain.Issue{}
	graph := domain.Graph{
		Workspace:   comp.Workspace,
		Environment: comp.Environment,
		DomainName:  comp.DomainName,
		ObservedAt:  comp.ObservedAt,
		Lineage:     map[string]map[string]domain.LineageEntry{},
	}

	// 1. 候选按类型与键归并：source 取 providers 顺序首个完整候选，
	// observed_sources 取并集，观测时间取最大值。
	type merged struct {
		cands    []domain.Candidate
		observed int64
	}
	byGroup := map[string]*merged{}
	for _, c := range candidates {
		group := c.Kind + "|" + c.Key
		m, ok := byGroup[group]
		if !ok {
			m = &merged{}
			byGroup[group] = m
		}
		m.cands = append(m.cands, c)
		if c.ObservedAt > m.observed {
			m.observed = c.ObservedAt
		}
	}

	groups := make([]string, 0, len(byGroup))
	for g := range byGroup {
		groups = append(groups, g)
	}
	sort.Strings(groups)

	for _, g := range groups {
		m := byGroup[g]
		first := firstComplete(m.cands, comp)
		if first == nil {
			issues = append(issues, domain.Issue{
				Level: "error", Code: "NO_PROVIDER",
				Message: "实体 " + g + " 没有完整候选提供方",
			})
			continue
		}
		record, lineage := buildEntity(*first, m.cands, m.observed, comp, model)
		graph.Entities = append(graph.Entities, record)
		objectID := record["__entity_id__"].(string)
		for name, entry := range lineage {
			if graph.Lineage[objectID] == nil {
				graph.Lineage[objectID] = map[string]domain.LineageEntry{}
			}
			graph.Lineage[objectID][name] = entry
		}
	}

	// 2. 关系按起点 ID + 关系类型 + 终点 ID 去重归并；仅保留两端都在本轮的边。
	entityByID := map[string]bool{}
	for _, e := range graph.Entities {
		entityByID[e["__entity_id__"].(string)] = true
	}
	type relGroup struct {
		edges []domain.Edge
	}
	relByTriple := map[string]*relGroup{}
	for _, e := range edges {
		srcID := entityIDOf(comp, e.SrcKind, e.SrcKey)
		dstID := entityIDOf(comp, e.DstKind, e.DstKey)
		if !entityByID[srcID] || !entityByID[dstID] {
			// 悬空边由运行层计提示（Compose 不重复转换层的跳过清单）。
			continue
		}
		triple := srcID + "|" + e.Type + "|" + dstID
		m, ok := relByTriple[triple]
		if !ok {
			m = &relGroup{}
			relByTriple[triple] = m
		}
		m.edges = append(m.edges, e)
	}
	triples := make([]string, 0, len(relByTriple))
	for t := range relByTriple {
		triples = append(triples, t)
	}
	sort.Strings(triples)
	for _, t := range triples {
		m := relByTriple[t]
		first := firstEdgeByProvider(m.edges, comp)
		if first == nil {
			first = &m.edges[0]
		}
		record, lineage := buildRelation(*first, comp, model)
		graph.Relations = append(graph.Relations, record)
		id := record["__src_entity_id__"].(string) + "->" + record["__dest_entity_id__"].(string)
		for name, entry := range lineage {
			if graph.Lineage[id] == nil {
				graph.Lineage[id] = map[string]domain.LineageEntry{}
			}
			graph.Lineage[id][name] = entry
		}
	}
	return graph, issues
}

// firstComplete 按 providers 顺序选首个完整候选（非占位且有业务键）。
func firstComplete(cands []domain.Candidate, comp domain.Composition) *domain.Candidate {
	order := providersOf(comp, kindOfCandidate(cands))
	for _, source := range order {
		for i := range cands {
			if cands[i].Source == source && !cands[i].Placeholder && cands[i].Key != "" {
				return &cands[i]
			}
		}
	}
	for i := range cands {
		if !cands[i].Placeholder && cands[i].Key != "" {
			return &cands[i]
		}
	}
	return nil
}

// firstEdgeByProvider 关系冲突按固定来源顺序取首个候选的属性。
func firstEdgeByProvider(edges []domain.Edge, comp domain.Composition) *domain.Edge {
	for _, source := range domain.Sources() {
		for i := range edges {
			if edges[i].Source == source {
				return &edges[i]
			}
		}
	}
	if len(edges) > 0 {
		return &edges[0]
	}
	return nil
}

func providersOf(comp domain.Composition, kind string) []string {
	if list, ok := comp.Providers[kind]; ok && len(list) > 0 {
		return list
	}
	return domain.Sources()
}

func kindOfCandidate(cands []domain.Candidate) string {
	if len(cands) > 0 {
		return cands[0].Kind
	}
	return ""
}

func entityIDOf(comp domain.Composition, kind, key string) string {
	return domain.EntityID(comp.Workspace, comp.Environment, kind, key)
}

// buildEntity 组装一条写入协议实体记录（umodel-model.md 8.2）与字段证据。
func buildEntity(first domain.Candidate, cands []domain.Candidate, observed int64, comp domain.Composition, model domain.Model) (map[string]any, map[string]domain.LineageEntry) {
	entityID := entityIDOf(comp, first.Kind, first.Key)
	keepAlive := keepAliveOf(comp, first.Kind)
	sources := observedSources(cands)

	record := map[string]any{
		"__domain__":              comp.DomainName,
		"__entity_type__":         first.EntitySet,
		"__entity_id__":           entityID,
		"__category__":            "entity",
		"__method__":              "Update",
		"__first_observed_time__": observed,
		"__last_observed_time__":  observed,
		"__keep_alive_seconds__":  keepAlive,
		"id":                      entityID,
		"environment":             comp.Environment,
		"source":                  first.Source,
		"observed_sources":        sources,
	}

	// 业务字段：显式指定字段来源优先，未命中按 providers 顺序取首个有值候选。
	for name, value := range first.Fields {
		record[name] = value
	}
	// 派生字段：身份状态（封闭集合，模型适配 4.2/4.3）。
	if es, ok := model.EntitySetByName(first.EntitySet); ok {
		for _, f := range es.Fields {
			owner, declared := comp.Fields[first.Kind][f.Name]
			if !declared {
				continue
			}
			switch owner.Mode {
			case "derived":
				if owner.Derived == "identityStatus" {
					record[f.Name] = identityStatus(first, comp)
				}
			case "key":
				record[f.Name] = first.Key
			case "rawKey":
				record[f.Name] = first.RawKey
			case "const":
				record[f.Name] = owner.Value
			}
		}
	}

	lineage := map[string]domain.LineageEntry{}
	for name, ev := range first.FieldMeta {
		rule := "source:" + first.Source
		if owner, ok := comp.Fields[first.Kind][name]; ok {
			rule = "owner:" + owner.Mode
		}
		lineage[name] = domain.LineageEntry{Rule: rule, Inputs: []domain.FieldEvidence{ev}}
	}
	return record, lineage
}

// identityStatus 派生：CMDB 提供→verified，在服务名单里→mapped，否则→discovered。
func identityStatus(c domain.Candidate, comp domain.Composition) string {
	if c.Source == domain.SourceCMDB {
		return "verified"
	}
	for _, k := range comp.ServiceKeys {
		if k == c.Key {
			return "mapped"
		}
	}
	return "discovered"
}

// buildRelation 组装一条写入协议关系记录（umodel-model.md 8.3）。
func buildRelation(e domain.Edge, comp domain.Composition, model domain.Model) (map[string]any, map[string]domain.LineageEntry) {
	srcID := entityIDOf(comp, e.SrcKind, e.SrcKey)
	dstID := entityIDOf(comp, e.DstKind, e.DstKey)
	record := map[string]any{
		"__src_domain__":          comp.DomainName,
		"__src_entity_type__":     fullNameOf(model, e.SrcKind),
		"__src_entity_id__":       srcID,
		"__dest_domain__":         comp.DomainName,
		"__dest_entity_type__":    fullNameOf(model, e.DstKind),
		"__dest_entity_id__":      dstID,
		"__relation_type__":       e.Type,
		"__category__":            "entity_link",
		"__method__":              "Update",
		"__first_observed_time__": e.ObservedAt,
		"__last_observed_time__":  e.ObservedAt,
		"__keep_alive_seconds__":  keepAliveOf(comp, e.Type),
		"source":                  e.Source,
		"environment":             comp.Environment,
	}
	for name, value := range e.Fields {
		record[name] = value
	}
	lineage := map[string]domain.LineageEntry{}
	for name, ev := range e.FieldMeta {
		lineage[name] = domain.LineageEntry{Rule: "attrs:" + name, Inputs: []domain.FieldEvidence{ev}}
	}
	return record, lineage
}

// fullNameOf 解析实体类型短名 → 实体集全名。
func fullNameOf(model domain.Model, kind string) string {
	for _, es := range model.EntitySets {
		if es.Kind == kind {
			return es.Name
		}
	}
	return kind
}

func keepAliveOf(comp domain.Composition, key string) int64 {
	if v, ok := comp.KeepAlive[key]; ok {
		return v
	}
	if v, ok := comp.KeepAlive["default"]; ok {
		return v
	}
	return 86400
}

// observedSources 按固定来源顺序取并集。
func observedSources(cands []domain.Candidate) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, source := range domain.Sources() {
		for _, c := range cands {
			if c.Source == source && !seen[source] {
				seen[source] = true
				out = append(out, source)
			}
		}
	}
	for _, c := range cands {
		if !seen[c.Source] {
			seen[c.Source] = true
			out = append(out, c.Source)
		}
	}
	return out
}

// Diff 比较当前图与基线图（键并集，新增、消失、字段变化分别计数）。
// 仅忽略首末观测时间与本地索引；保活、来源和类型变化必须显示
// （映射执行规范“合成及比较”）。
func Diff(current domain.Graph, baseline *domain.Graph) domain.DiffResult {
	res := domain.DiffResult{HasBaseline: baseline != nil}
	if baseline == nil {
		return res
	}
	cur := indexByID(current)
	base := indexByID(*baseline)
	for id, rec := range cur {
		old, ok := base[id]
		if !ok {
			res.Added = append(res.Added, rec)
			continue
		}
		if !sameRecord(rec, old) {
			res.Changed = append(res.Changed, rec)
		}
	}
	for id, rec := range base {
		if _, ok := cur[id]; !ok {
			res.Removed = append(res.Removed, rec)
		}
	}
	sortMaps(res.Added)
	sortMaps(res.Changed)
	sortMaps(res.Removed)
	return res
}

func indexByID(g domain.Graph) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, e := range g.Entities {
		if id, ok := e["__entity_id__"].(string); ok {
			out[id] = e
		}
	}
	for _, r := range g.Relations {
		id := relationKey(r)
		out[id] = r
	}
	return out
}

func relationKey(r map[string]any) string {
	src, _ := r["__src_entity_id__"].(string)
	dst, _ := r["__dest_entity_id__"].(string)
	typ, _ := r["__relation_type__"].(string)
	return src + "|" + typ + "|" + dst
}

// comparableFields 是参与比较的字段集合：排除首末观测时间。
func comparableFields(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k == "__first_observed_time__" || k == "__last_observed_time__" {
			continue
		}
		out[k] = v
	}
	return out
}

func sameRecord(a, b map[string]any) bool {
	ca, cb := comparableFields(a), comparableFields(b)
	if len(ca) != len(cb) {
		return false
	}
	for k, v := range ca {
		ov, ok := cb[k]
		if !ok || !equalValue(v, ov) {
			return false
		}
	}
	return true
}

// equalValue 按“值”比较而非按具体类型比较。Diff 的两侧类型口径天然不同：
// 当前图是内存态（__keep_alive_seconds__ 为 int64、observed_sources 为 []string），
// 基线图来自 gzip JSON 解码（encoding/json 把数值统一退化为 float64、数组为 []any）。
// 按具体类型分支匹配会把同值异型一律判不等（stored diff 全量误报 changed 的根因，
// Tester 黑盒 REQ-3 返工第 1 轮 D2 实证）。这里做类型对称化：数值统一按数值比较
// （int/int64/float64；Unix 秒级时间与保活秒数远小于 float64 精度边界），
// 切片统一按元素递归比较（[]string 与 []any 双向），对象递归比较，其余回退 ==。
func equalValue(a, b any) bool {
	switch av := a.(type) {
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, v := range av {
			ov, ok := bv[k]
			if !ok || !equalValue(v, ov) {
				return false
			}
		}
		return true
	case []string, []any:
		return equalSliceValues(a, b)
	default:
		an, aok := numericOf(a)
		bn, bok := numericOf(b)
		if aok && bok {
			return an == bn
		}
		return a == b
	}
}

// numericOf 把数值类型统一为 float64；非数值返回 false。
func numericOf(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// equalSliceValues 比较切片：[]string（内存态）与 []any（解码态）双向对称，
// 元素递归走 equalValue。
func equalSliceValues(a, b any) bool {
	at := func(v any, i int) (any, bool) {
		switch s := v.(type) {
		case []string:
			return s[i], true
		case []any:
			return s[i], true
		}
		return nil, false
	}
	lenOf := func(v any) (int, bool) {
		switch s := v.(type) {
		case []string:
			return len(s), true
		case []any:
			return len(s), true
		}
		return 0, false
	}
	la, ok := lenOf(a)
	if !ok {
		return false
	}
	lb, ok := lenOf(b)
	if !ok {
		return false
	}
	if la != lb {
		return false
	}
	for i := range la {
		va, _ := at(a, i)
		vb, _ := at(b, i)
		if !equalValue(va, vb) {
			return false
		}
	}
	return true
}

func sortMaps(list []map[string]any) {
	sort.Slice(list, func(i, j int) bool {
		return mapKey(list[i]) < mapKey(list[j])
	})
}

func mapKey(m map[string]any) string {
	if id, ok := m["__entity_id__"].(string); ok {
		return id
	}
	return relationKey(m)
}
