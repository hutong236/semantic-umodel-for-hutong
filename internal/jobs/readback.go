// readback.go：同步成功后的回读核对（AC13 核对载体）。Query 读回远端图的实体
// ID 集合与关系三元组，与 T3 计划集对比，结果记入 runs.summary.readback（GET
// runs/{id} 可查）。核对失败或不一致只记录 mismatch 清单，不影响终态与基线
// ——「仅核对，不替代基线」。真实回读的查询语言与响应结构仍是适配点
// （Gate A scope 决策 5），首次真实回读人工核对前停在模拟验收。
package jobs

import (
	"context"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// readbackStatement 是回读查询语句。真实 uModel 读模型走查询接口，回读图记录的
// 查询语句未经真实核对（与模型查询语句区分开），首次真实回读人工核对后调整。
const readbackStatement = ".umodel"

// readbackQuerier 是回读核对需要的查询能力（umodel.Writer 满足）；写入协议
// 适配器未提供查询时核对按不可用记录，不影响任务。
type readbackQuerier interface {
	Query(ctx context.Context, target domain.Target, statement string) (entities, relations []map[string]any, err error)
}

// verifyReadback 执行回读核对并返回 summary.readback 记录：
// matched（计划集与回读完全一致）/ mismatched（含缺失与多余清单）/ unavailable（查询失败）。
func (r *Runner) verifyReadback(ctx context.Context, run storage.RunRow, graph domain.Graph) map[string]any {
	record := func(status string) map[string]any {
		return map[string]any{
			"status":            status,
			"planned_entities":  len(graph.Entities),
			"planned_relations": len(graph.Relations),
		}
	}
	q, ok := r.Writer.(readbackQuerier)
	if !ok {
		rec := record("unavailable")
		rec["cause"] = "写入适配器不支持回读查询"
		return rec
	}
	target, err := r.modelTarget(ctx, run.TargetID)
	if err != nil {
		rec := record("unavailable")
		rec["cause"] = err.Error()
		return rec
	}
	entities, relations, err := q.Query(ctx, target, readbackStatement)
	if err != nil {
		rec := record("unavailable")
		rec["cause"] = err.Error()
		return rec
	}

	// 实体按 ID 集合对比，关系按三元组（起点|类型|终点）对比。
	missingEntities, extraEntities := diffSet(plannedEntityIDs(graph.Entities), recordIDs(entities))
	missingRelations, extraRelations := diffSet(plannedRelationKeys(graph.Relations), relationKeys(relations))
	rec := record("planned")
	rec["readback_entities"] = len(entities)
	rec["readback_relations"] = len(relations)
	if len(missingEntities) == 0 && len(extraEntities) == 0 &&
		len(missingRelations) == 0 && len(extraRelations) == 0 {
		rec["status"] = "matched"
		return rec
	}
	rec["status"] = "mismatched"
	rec["missing_entities"] = missingEntities
	rec["extra_entities"] = extraEntities
	rec["missing_relations"] = missingRelations
	rec["extra_relations"] = extraRelations
	return rec
}

// plannedEntityIDs 提取计划集的实体 ID（保持计划顺序，便于 mismatch 清单可读）。
func plannedEntityIDs(entities []map[string]any) []string {
	ids := make([]string, 0, len(entities))
	for _, e := range entities {
		if id, ok := e["__entity_id__"].(string); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// plannedRelationKeys 提取计划集的关系三元组键。
func plannedRelationKeys(relations []map[string]any) []string {
	keys := make([]string, 0, len(relations))
	for _, rel := range relations {
		src, _ := rel["__src_entity_id__"].(string)
		dst, _ := rel["__dest_entity_id__"].(string)
		typ, _ := rel["__relation_type__"].(string)
		keys = append(keys, src+"|"+typ+"|"+dst)
	}
	return keys
}

// recordIDs 提取回读记录的实体 ID。
func recordIDs(records []map[string]any) []string {
	ids := make([]string, 0, len(records))
	for _, rec := range records {
		if id, ok := rec["__entity_id__"].(string); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// relationKeys 提取回读记录的关系三元组键。
func relationKeys(relations []map[string]any) []string {
	keys := make([]string, 0, len(relations))
	for _, rel := range relations {
		src, _ := rel["__src_entity_id__"].(string)
		dst, _ := rel["__dest_entity_id__"].(string)
		typ, _ := rel["__relation_type__"].(string)
		keys = append(keys, src+"|"+typ+"|"+dst)
	}
	return keys
}

// diffSet 返回 want 有而 got 没有的清单（缺失）与 got 有而 want 没有的清单（多余）。
func diffSet(want, got []string) (missing, extra []string) {
	gotSet := map[string]bool{}
	for _, v := range got {
		gotSet[v] = true
	}
	wantSet := map[string]bool{}
	for _, v := range want {
		wantSet[v] = true
		if !gotSet[v] {
			missing = append(missing, v)
		}
	}
	for _, v := range got {
		if !wantSet[v] {
			extra = append(extra, v)
		}
	}
	return missing, extra
}
