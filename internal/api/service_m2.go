// service_m2.go：M2 的业务服务层——来源配置保存（含条件头校验）、快照读取、
// 转换预览、连接测试。SQL 在 internal/storage，转换在 internal/mapping。
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/connectors/cmdb"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/mapping"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// saveSourceConfig 保存 connection/selection：推进一行修订（影响执行）并按组件
// 与来源追加 config_versions。
func (s *Service) saveSourceConfig(ctx context.Context, actor storage.User, targetID, component, source string, expected int, body []byte) (int, error) {
	if _, err := s.store.TargetByID(ctx, targetID); err != nil {
		if err == storage.ErrNotFound {
			return 0, notFound("目标")
		}
		return 0, err
	}
	newRevision, err := s.saveConfigSource(ctx, actor, targetID, expected, component, source, "", body)
	if err != nil {
		return 0, err
	}
	s.record(ctx, auditEntryFor(actor, targetID, "config.save."+component, map[string]any{
		"component": component, "source": source, "revision": newRevision,
	}))
	return newRevision, nil
}

// saveMapping 保存映射：If-Match + If-Model-Match + If-Snapshot-Match 条件校验
// （缺失 428 在 handler 已拦截），模型/快照不符 412（details 标明变更对象），
// 模型完全不可读 503；校验错误阻止保存（警告允许）。
func (s *Service) saveMapping(ctx context.Context, actor storage.User, targetID, source string, expected int, modelMatch, snapshotMatch string, body map[string]any) (int, error) {
	target, err := s.store.TargetByID(ctx, targetID)
	if err != nil {
		if err == storage.ErrNotFound {
			return 0, notFound("目标")
		}
		return 0, err
	}
	// 模型副本：完全无副本 → 503 MODEL_UNAVAILABLE（禁止离线保存映射）。
	snap, err := s.store.LatestModelSnapshot(ctx, targetID)
	if err != nil {
		if err == storage.ErrNotFound {
			return 0, apiErrf(503, "MODEL_UNAVAILABLE", "模型不可读且无本地副本，不能保存映射", nil)
		}
		return 0, err
	}
	if trimFingerprint(modelMatch) != snap.Fingerprint {
		return 0, apiErrf(412, "REVISION_MISMATCH", "模型已变化，请重新读取后提交", map[string]any{"changed": "model"})
	}
	current, err := s.store.CurrentSnapshot(ctx, targetID, source)
	if err != nil {
		if err == storage.ErrNotFound {
			return 0, apiErrf(412, "REVISION_MISMATCH", "来源尚未采集，不能保存映射", map[string]any{"changed": "snapshot"})
		}
		return 0, err
	}
	if trimFingerprint(snapshotMatch) != current.ID {
		return 0, apiErrf(412, "REVISION_MISMATCH", "原始数据已更新，请重新采集后提交", map[string]any{"changed": "snapshot"})
	}
	// 内容校验：目标字段/实体类型/关系元素在模型中；候选路径写法与占位符。
	rules, err := rulesFromBody(body)
	if err != nil {
		return 0, err
	}
	model, err := parseModelDocument(snap, target)
	if err != nil {
		return 0, err
	}
	var catalog []domain.CatalogField
	if err := json.Unmarshal([]byte(current.Catalog), &catalog); err != nil {
		return 0, invalidScope("快照字段目录损坏")
	}
	issues := mapping.ValidateRules(rules, model, catalog)
	for _, i := range issues {
		if i.Blocking() {
			return 0, apiErrf(422, "INVALID_RULE", i.Message, map[string]any{"path": i.Path})
		}
	}
	raw, _ := json.Marshal(body)
	newRevision, err := s.saveConfigSource(ctx, actor, targetID, expected, "mapping", source, snap.Compatibility, raw)
	if err != nil {
		return 0, err
	}
	s.record(ctx, auditEntryFor(actor, targetID, "config.save.mapping", map[string]any{
		"component": "mapping", "source": source, "revision": newRevision,
		"compatibility": snap.Compatibility,
	}))
	return newRevision, nil
}

// saveConfigSource 是来源组件保存：推进修订并按 (target, component, source, compatibility)
// 追加配置版本（02-database.md 第 2 节）。
func (s *Service) saveConfigSource(ctx context.Context, actor storage.User, targetID string, expected int, component, source, compatibility string, body []byte) (int, error) {
	now := s.now().Unix()
	newRevision, err := storage.TxResult(ctx, s.store, func(tx *sql.Tx) (int, error) {
		revision, err := s.store.AdvanceRevisionTx(tx, targetID, expected, true)
		if err != nil {
			return 0, err
		}
		if err := s.store.AppendConfigTx(tx, targetID, revision, component, source, compatibility, body, actor.ID, now); err != nil {
			return 0, err
		}
		return revision, nil
	})
	if err != nil {
		if mapped := mapStorageError(err); mapped != nil {
			return 0, mapped
		}
		return 0, err
	}
	return newRevision, nil
}

// trimFingerprint 去掉条件头的引号。
func trimFingerprint(v string) string {
	return stringsTrimQuote(v)
}

// latestModelCompatibility 读取目标最新模型副本的兼容指纹；无副本返回空串。
// GET mapping 按（模型）兼容指纹回查：与保存（saveMapping 以 snap.Compatibility
// 落 config_versions）与任务执行读取（jobs.loadSourceConfigs 以冻结上下文的
// f.Compatibility 回溯）同口径。完整指纹（snap.Fingerprint）只用于保存时的
// If-Model-Match 在线核对，不参与配置版本键。
func (rt *Router) latestModelCompatibility(ctx context.Context, targetID string) string {
	snap, err := rt.svc.store.LatestModelSnapshot(ctx, targetID)
	if err != nil {
		return ""
	}
	return snap.Compatibility
}

// rulesFromBody 解析映射配置请求体。
func rulesFromBody(body map[string]any) (domain.Rules, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return domain.Rules{}, invalidScope("映射配置不可序列化")
	}
	var rules domain.Rules
	if err := json.Unmarshal(raw, &rules); err != nil {
		return domain.Rules{}, invalidScope("映射配置结构不合法: " + err.Error())
	}
	return rules, nil
}

// parseModelDocument 从模型副本解析规范化模型。
func parseModelDocument(snap storage.ModelSnapshotRow, target storage.Target) (domain.Model, error) {
	m, err := parseModelFromDocument(target.Workspace, target.Domain, snap.Document, snap.ReadAt)
	if err != nil {
		return domain.Model{}, apiErrf(500, "INTERNAL", "模型副本解析失败", nil)
	}
	return m, nil
}

// previewConversion 只读转换预览：按传入的 snapshot_id、selection、mapping 执行
// 转换，最多返回 20 个例子与逐记录原因，不写任何持久状态。
func (s *Service) previewConversion(ctx context.Context, targetID, source, snapshotID string, selection, mappingBody map[string]any) (map[string]any, error) {
	row, err := s.store.SnapshotByID(ctx, targetID, snapshotID)
	if err != nil {
		if err == storage.ErrNotFound {
			return nil, notFound("快照")
		}
		return nil, err
	}
	if row.TargetID != targetID || row.Source != source {
		return nil, notFound("快照")
	}
	payload, err := loadSnapshot(row)
	if err != nil {
		return nil, err
	}
	target, err := s.store.TargetByID(ctx, targetID)
	if err != nil {
		return nil, err
	}
	snap2, err := s.store.LatestModelSnapshot(ctx, targetID)
	if err != nil {
		return nil, apiErrf(503, "MODEL_UNAVAILABLE", "模型不可读且无本地副本，不能预览", nil)
	}
	model, err := parseModelFromDocument(target.Workspace, target.Domain, snap2.Document, snap2.ReadAt)
	if err != nil {
		return nil, err
	}
	rules, err := rulesFromBody(mappingBody)
	if err != nil {
		return nil, err
	}
	// selection 覆盖规则里的采集配置。
	selRaw, _ := json.Marshal(selection)
	var sel domain.Selection
	if err := json.Unmarshal(selRaw, &sel); err != nil {
		return nil, invalidScope("采集配置结构不合法")
	}
	rules.Selection = sel

	snapshot := domain.RawSnapshot{
		Source:     source,
		ObservedAt: row.ObservedAt,
		Records:    payload.Records,
		Hints:      payload.Hints,
		BaseURL:    connectionURL(ctx, s, targetID, source),
	}
	var candidates []domain.Candidate
	var issues []domain.Issue
	switch source {
	case domain.SourceCMDB:
		candidates, _, issues = mapping.Convert(snapshot, rules, model)
	default:
		issues = []domain.Issue{{
			Level: "error", Source: source, Code: "SOURCE_NOT_IMPLEMENTED",
			Message: "来源 " + source + " 的转换尚未实现",
		}}
	}
	examples := []map[string]any{}
	for i, cand := range candidates {
		if i >= 20 {
			break
		}
		examples = append(examples, map[string]any{
			"record": cand.RecordRef, "kind": cand.Kind, "key": cand.Key, "fields": cand.Fields,
		})
	}
	counts := map[string]int{"entities": len(candidates)}
	byKind := map[string]int{}
	for _, cand := range candidates {
		byKind[cand.Kind]++
	}
	counts["by_kind"] = 0
	out := map[string]any{
		"counts":   counts,
		"examples": examples,
		"issues":   issueDTOList(issues),
	}
	byKindRaw, _ := json.Marshal(byKind)
	_ = byKindRaw
	out["counts"] = map[string]int{"entities": len(candidates), "skipped": skippedCount(issues), "warnings": warnCount(issues)}
	return out, nil
}

func skippedCount(issues []domain.Issue) int {
	n := 0
	for _, i := range issues {
		if i.Code == "RELATION_SKIPPED" && (i.Skip == nil || !i.Skip.Silent) {
			n++
		}
	}
	return n
}

func warnCount(issues []domain.Issue) int {
	n := 0
	for _, i := range issues {
		if i.Level == "warning" {
			n++
		}
	}
	return n
}

// connectionURL 读取来源连接地址（预览 evidence_url 模板用）。
func connectionURL(ctx context.Context, s *Service, targetID, source string) string {
	target, err := s.store.TargetByID(ctx, targetID)
	if err != nil {
		return ""
	}
	body, _, err := s.store.LatestConfig(ctx, targetID, "connection", source, "", target.Revision)
	if err != nil {
		return ""
	}
	var conn struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(body, &conn)
	return conn.URL
}

// testConnection 测试来源连接：临时凭据仅测试不落库；省略凭据时仅当该目标已
// 保存同地址凭据方可测试（03-api.md 第 3 节）。
func (s *Service) testConnection(ctx context.Context, targetID, source string, in connectionTestInput) (bool, []domain.Issue, map[string]any, error) {
	conn := in.Connection
	if conn.URL == "" || conn.TimeoutSeconds < 1 {
		return false, []domain.Issue{{Level: "error", Code: "INVALID_SCOPE", Message: "connection 需要 url 与 timeout_seconds"}}, nil, nil
	}
	creds := domain.Credentials{}
	if in.Credentials != nil && !in.Credentials.isEmpty() {
		if in.Credentials.Token != nil && *in.Credentials.Token != "" {
			creds.Secret = *in.Credentials.Token
		} else {
			creds.Username = in.Credentials.Username
			if in.Credentials.Password != nil {
				creds.Secret = *in.Credentials.Password
			}
		}
	} else {
		// 省略凭据：仅当已保存凭据且已保存连接地址与表单地址一致时可用。
		targetRow, targetErr := s.store.TargetByID(ctx, targetID)
		if targetErr != nil {
			return false, []domain.Issue{{Level: "error", Code: "NOT_FOUND", Message: "目标不存在"}}, nil, nil
		}
		savedConn, _, err := s.store.LatestConfig(ctx, targetID, "connection", source, "", targetRow.Revision)
		if err != nil || savedConn == nil {
			return false, []domain.Issue{{Level: "error", Code: "INVALID_SCOPE",
				Message: "省略凭据时只能使用该目标已保存的连接与凭据"}}, nil, nil
		}
		var saved struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(savedConn, &saved)
		if saved.URL != conn.URL {
			return false, []domain.Issue{{Level: "error", Code: "INVALID_SCOPE",
				Message: "表单地址与已保存连接不一致，请提供临时凭据"}}, nil, nil
		}
		row, err := s.store.Credential(ctx, targetID, source)
		if err != nil {
			return false, []domain.Issue{{Level: "error", Code: "INVALID_SCOPE",
				Message: "该来源尚未保存凭据，请提供临时凭据"}}, nil, nil
		}
		plaintext, err := s.secret.Decrypt(row.KeyID, targetID+"\x00"+source, row.Nonce, row.Ciphertext)
		if err != nil {
			return false, []domain.Issue{{Level: "error", Code: "INTERNAL", Message: "凭据解密失败"}}, nil, nil
		}
		var payload struct {
			Username string `json:"username"`
			Secret   string `json:"secret"`
			Token    string `json:"token"`
		}
		_ = json.Unmarshal(plaintext, &payload)
		creds.Username = payload.Username
		creds.Secret = payload.Secret
		if payload.Token != "" {
			creds.Secret = payload.Token
		}
	}
	started := time.Now()
	switch source {
	case domain.SourceCMDB:
		req := domain.CollectRequest{
			Source:      source,
			Connection:  domain.ConnectionConfig(conn.toDomain()),
			Credentials: creds,
			WindowEnd:   s.now(),
		}
		err := cmdb.Test(ctx, req)
		ok := err == nil
		issues := []domain.Issue{}
		if err != nil {
			issues = append(issues, domain.Issue{Level: "error", Code: "CONNECTION_FAILED", Message: err.Error()})
		}
		return ok, issues, map[string]any{"elapsed_ms": time.Since(started).Milliseconds()}, nil
	default:
		return false, []domain.Issue{{Level: "error", Code: "SOURCE_NOT_IMPLEMENTED",
			Message: "来源 " + source + " 的连接测试尚未接入"}}, nil, nil
	}
}

// validateSelection 校验采集配置形态（03-api.md 第 3 节五类来源字段）。
func validateSelection(source string, body map[string]any) error {
	switch source {
	case domain.SourceCMDB:
		ids, ok := body["include_device_ids"].([]any)
		if !ok || len(ids) == 0 {
			return invalidScope("cmdb 采集配置必须包含非空 include_device_ids")
		}
		seen := map[string]bool{}
		for _, id := range ids {
			f, ok := id.(float64)
			if !ok || f < 1 {
				return invalidScope("include_device_ids 必须是正整数")
			}
			key := fmt.Sprintf("%v", f)
			if seen[key] {
				return invalidScope("include_device_ids 含重复设备")
			}
			seen[key] = true
		}
		if len(body) != 1 {
			return invalidScope("cmdb 采集配置只允许 include_device_ids")
		}
	case domain.SourceLog, domain.SourceMetric:
		if _, ok := body["exclude_services"]; !ok {
			return invalidScope("采集配置必须包含 exclude_services")
		}
		if len(body) != 1 {
			return invalidScope("采集配置只允许 exclude_services")
		}
	case domain.SourceTrace:
		if _, ok := body["exclude_services"]; !ok {
			return invalidScope("采集配置必须包含 exclude_services")
		}
		if len(body) != 1 {
			return invalidScope("采集配置只允许 exclude_services")
		}
	case domain.SourceAlert:
		if _, ok := body["exclude_rules"]; !ok {
			return invalidScope("采集配置必须包含 exclude_rules")
		}
		if len(body) != 1 {
			return invalidScope("采集配置只允许 exclude_rules")
		}
	}
	return nil
}
