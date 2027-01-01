// Package audit 负责操作审计的写入、脱敏与查询。审计覆盖登录成功与失败、登出、
// 账号增改改密、目标创建与激活、settings/schedule 保存、凭据写入与删除以及 403
// 授权失败（docs/product/security-permissions.md）。任何记录不包含凭据、
// Authorization、Cookie、口令与完整原始响应。
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// Outcome 取值。
const (
	OutcomeSuccess  = "success"
	OutcomeFailure  = "failure"
	OutcomeDenied   = "denied" // 403 授权失败
	OutcomeConflict = "conflict"
)

// M1 覆盖的动作名。
const (
	ActionSessionLogin      = "session.login"
	ActionSessionLogout     = "session.logout"
	ActionPasswordChange    = "user.password_change"
	ActionUserCreate        = "user.create"
	ActionUserUpdate        = "user.update"
	ActionTargetCreate      = "target.create"
	ActionTargetActivate    = "target.activate"
	ActionSettingsSave      = "settings.save"
	ActionScheduleSave      = "schedule.save"
	ActionCredentialSave    = "credential.save"
	ActionCredentialDelete  = "credential.delete"
	ActionForbidden         = "auth.forbidden"
	ActionRateLimited       = "auth.rate_limited"
	ActionLoginRateLimited  = "auth.login_rate_limited"
	ActionInitAdminCreate   = "init.admin_create"
)

// Entry 是调用方构造的审计事件；Detail 内容必须已经过 Redact 或为安全元数据。
type Entry struct {
	TargetID  string
	ActorID   string
	RequestID string
	Action    string
	Resource  string
	Outcome   string
	Detail    map[string]any
}

// Item 是查询返回的审计记录。
type Item struct {
	ID        string
	TargetID  string
	ActorID   string
	RequestID string
	Action    string
	Resource  string
	Outcome   string
	Detail    map[string]any
	CreatedAt int64
}

// Filter 是审计查询条件。
type Filter struct {
	TargetID string
	Action   string
	ActorID  string
	From     *int64
	To       *int64
	Limit    int
	Cursor   string
}

// Recorder 写入并查询审计。
type Recorder struct {
	store *storage.Store
	now   func() time.Time
}

func NewRecorder(store *storage.Store, now func() time.Time) *Recorder {
	if now == nil {
		now = time.Now
	}
	return &Recorder{store: store, now: now}
}

// Record 脱敏 detail 后追加审计；失败返回错误，由调用方决定是否阻断业务。
func (r *Recorder) Record(ctx context.Context, e Entry) error {
	detail := RedactValue(e.Detail)
	raw, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("audit: 序列化 detail: %w", err)
	}
	return r.store.AppendAudit(ctx, storage.AuditEntry{
		ID:        domain.NewID(),
		TargetID:  e.TargetID,
		ActorID:   e.ActorID,
		RequestID: e.RequestID,
		Action:    e.Action,
		Resource:  e.Resource,
		Outcome:   e.Outcome,
		Detail:    raw,
		CreatedAt: r.now().Unix(),
	})
}

// Query 按过滤条件分页查询（created_at 倒序），limit 上限 100。
func (r *Recorder) Query(ctx context.Context, f Filter) ([]Item, string, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	entries, next, err := r.store.QueryAudits(ctx, storage.AuditFilter{
		TargetID: f.TargetID,
		Action:   f.Action,
		ActorID:  f.ActorID,
		From:     f.From,
		To:       f.To,
		Limit:    limit,
		Cursor:   f.Cursor,
	})
	if err != nil {
		return nil, "", err
	}
	items := make([]Item, 0, len(entries))
	for _, e := range entries {
		detail := map[string]any{}
		if len(e.Detail) > 0 {
			_ = json.Unmarshal(e.Detail, &detail)
		}
		items = append(items, Item{
			ID:        e.ID,
			TargetID:  e.TargetID,
			ActorID:   e.ActorID,
			RequestID: e.RequestID,
			Action:    e.Action,
			Resource:  e.Resource,
			Outcome:   e.Outcome,
			Detail:    detail,
			CreatedAt: e.CreatedAt,
		})
	}
	return items, next, nil
}
