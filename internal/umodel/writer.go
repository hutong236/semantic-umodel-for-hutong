// Package umodel 隔离上游写入协议（架构 §2.1）：写前在线核对模型（Check）、
// 按批提交（Submit，默认每批 100 条由任务层切分）、回执三态
// confirmed/rejected/unknown。Submit 返回的 error 只描述调用故障，不能单独
// 推断远端是否生效——远端生效状态以 Receipt.State 为准。
package umodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
)

// ErrModelUnavailable 表示写入前在线核对时模型不可读。
var ErrModelUnavailable = errors.New("umodel: 写入前在线核对失败：模型不可读")

// ErrReferenceMissing 表示映射引用的实体集、字段或关系元素不在当前模型中。
var ErrReferenceMissing = errors.New("umodel: 写入前在线核对失败：模型引用缺失")

// Writer 实现 domain.Writer。
type Writer struct {
	HTTP *httpclient.Client
	// Now 供测试注入；幂等键生成在任务层。
	Now func() time.Time
}

// Check 在任何写请求前从线上读取模型并核对映射引用的实体集、字段与关系元素
// 仍在模型中（sync-engine.md 第 5 节“写入前核对模型”）。
func (w *Writer) Check(ctx context.Context, target domain.Target, use domain.ModelUse) error {
	body := map[string]any{"query": model.QueryStatement}
	res, err := w.HTTP.PostJSON(ctx, queryURL(target), nil, body)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrModelUnavailable, err)
	}
	if !res.OK() {
		return fmt.Errorf("%w: query 响应 %d", ErrModelUnavailable, res.Status)
	}
	m, err := model.ParseQueryResponse(target.Workspace, target.DomainName, res.Body, w.now().Unix())
	if err != nil {
		return fmt.Errorf("%w: %v", ErrModelUnavailable, err)
	}
	sets := map[string]domain.EntitySet{}
	for _, es := range m.EntitySets {
		sets[es.Name] = es
	}
	for _, name := range use.EntitySets {
		es, ok := sets[name]
		if !ok {
			return fmt.Errorf("%w: 实体集 %s 不在当前模型中", ErrReferenceMissing, name)
		}
		for _, field := range use.Fields[name] {
			found := false
			for _, f := range es.Fields {
				if f.Name == field {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("%w: 实体集 %s 的字段 %s 不在当前模型中", ErrReferenceMissing, name, field)
			}
		}
	}
	relKeys := map[string]bool{}
	for _, r := range m.Relations {
		relKeys[r.Src+"|"+r.Type+"|"+r.Dst] = true
	}
	for _, rel := range use.Relations {
		if !relKeys[rel.Src+"|"+rel.Type+"|"+rel.Dst] {
			return fmt.Errorf("%w: 关系元素 %s（%s → %s）不在当前模型中", ErrReferenceMissing, rel.Type, rel.Src, rel.Dst)
		}
	}
	return nil
}

// Submit 提交一个批次。响应 failed!=0、accepted!=批大小或任一 item 失败判为
// 明确拒绝；sending 后断连或超时返回 unknown——不自动重发。
func (w *Writer) Submit(ctx context.Context, target domain.Target, batch domain.Batch) (domain.Receipt, error) {
	key := batch.Kind
	payload := map[string]any{
		"partial_success": false,
		"idempotency_key": batch.IdempotencyKey,
	}
	switch batch.Kind {
	case domain.BatchEntities:
		payload["entities"] = batch.Records
	case domain.BatchRelation:
		payload["relations"] = batch.Records
	default:
		return domain.Receipt{}, fmt.Errorf("umodel: 不支持的批次种类 %q", key)
	}
	res, err := w.HTTP.PostJSON(ctx, submitURL(target, batch.Kind), nil, payload)
	if err != nil {
		// 调用故障：无法排除远端已生效，一律 unknown。
		return domain.Receipt{State: domain.ReceiptUnknown}, fmt.Errorf("umodel: 提交 %s 批次: %w", batch.Kind, err)
	}
	if !res.OK() {
		return domain.Receipt{State: domain.ReceiptUnknown},
			fmt.Errorf("umodel: 提交 %s 批次响应 %d，结果未知", batch.Kind, res.Status)
	}
	var parsed struct {
		Code int `json:"code"`
		Data struct {
			Accepted int `json:"accepted"`
			Failed   int `json:"failed"`
			Items    []struct {
				OK      bool   `json:"ok"`
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body, &parsed); err != nil {
		return domain.Receipt{State: domain.ReceiptUnknown},
			fmt.Errorf("umodel: %s 批次响应不是合法 JSON: %w", batch.Kind, err)
	}
	data := parsed.Data
	receipt := domain.Receipt{Accepted: data.Accepted, Failed: data.Failed}
	for _, item := range data.Items {
		receipt.Items = append(receipt.Items, domain.ItemResult{OK: item.OK, Code: item.Code, Message: item.Message})
	}
	switch {
	case data.Failed != 0 || data.Accepted != len(batch.Records) || anyItemFailed(data.Items):
		receipt.State = domain.ReceiptRejected
	default:
		receipt.State = domain.ReceiptConfirmed
	}
	return receipt, nil
}

// Query 回读目标工作空间的实体与关系（按实体 ID 集合与关系三元组），仅用于
// 写入核对，不替代本地基线。M2a 以查询语句读取全量图记录；响应结构是推断的
// 适配点（Gate A scope 决策 5），首次真实回读人工核对后按需微调。
func (w *Writer) Query(ctx context.Context, target domain.Target, statement string) (entities, relations []map[string]any, err error) {
	body := map[string]any{"query": statement}
	res, err := w.HTTP.PostJSON(ctx, queryURL(target), nil, body)
	if err != nil {
		return nil, nil, fmt.Errorf("umodel: 回读查询: %w", err)
	}
	if !res.OK() {
		return nil, nil, fmt.Errorf("umodel: 回读查询响应 %d", res.Status)
	}
	var envelope struct {
		Data struct {
			Entities  []map[string]any `json:"entities"`
			Relations []map[string]any `json:"relations"`
			Records   []map[string]any `json:"records"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body, &envelope); err != nil {
		return nil, nil, fmt.Errorf("umodel: 回读响应不是合法 JSON: %w", err)
	}
	if len(envelope.Data.Records) > 0 && envelope.Data.Entities == nil && envelope.Data.Relations == nil {
		// 单一记录列表：按 __category__ 拆分。
		for _, rec := range envelope.Data.Records {
			if cat, _ := rec["__category__"].(string); cat == "entity_link" {
				relations = append(relations, rec)
			} else {
				entities = append(entities, rec)
			}
		}
		return entities, relations, nil
	}
	return envelope.Data.Entities, envelope.Data.Relations, nil
}

func anyItemFailed(items []struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code"`
	Message string `json:"message"`
}) bool {
	for _, it := range items {
		if !it.OK {
			return true
		}
	}
	return false
}

func (w *Writer) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func queryURL(target domain.Target) string {
	return strings.TrimSuffix(target.Endpoint, "/") + "/api/v1/query/" + target.Workspace + "/execute"
}

func submitURL(target domain.Target, kind string) string {
	return strings.TrimSuffix(target.Endpoint, "/") + "/api/v1/entitystore/" + target.Workspace + "/" + kind + ":write"
}
