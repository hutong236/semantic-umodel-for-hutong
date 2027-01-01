// 业务逻辑层：api 包内的 Service 只编排事务与规则，SQL 全部在 internal/storage；
// HTTP 适配由各 handler 完成。SYNC_* 部署参数不进入本包（入口装配注入依赖）。
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/auth"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/secret"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// sources 是五源枚举（DDL 与 OpenAPI 同步维护）。
var sources = map[string]bool{"cmdb": true, "log": true, "metric": true, "trace": true, "alert": true}

// owners 是凭据归属枚举。
var owners = map[string]bool{"umodel": true, "cmdb": true, "log": true, "metric": true, "trace": true, "alert": true}

// roles 是账号角色枚举。
var roles = map[string]bool{"admin": true, "designer": true, "operator": true, "viewer": true}

// Service 聚合 M1 全部业务操作。
type Service struct {
	store    *storage.Store
	secret   *secret.Manager
	sessions *auth.Sessions
	auditLog *audit.Recorder
	now      func() time.Time
}

func newService(store *storage.Store, key *secret.Manager, sessions *auth.Sessions, auditLog *audit.Recorder, now func() time.Time) *Service {
	return &Service{store: store, secret: key, sessions: sessions, auditLog: auditLog, now: now}
}

func (s *Service) record(ctx context.Context, e audit.Entry) {
	e.Outcome = audit.OutcomeSuccess
	if err := s.auditLog.Record(ctx, e); err != nil {
		// 审计写失败不应静默吞掉，但也不阻断已成功的业务；以显式错误上抛由日志层记录。
		fmt.Printf("audit: 写入失败 action=%s err=%v\n", e.Action, err)
	}
}

// TargetCreateInput 对齐 TargetCreate schema。
type TargetCreateInput struct {
	Endpoint    string  `json:"endpoint"`
	Workspace   string  `json:"workspace"`
	Environment string  `json:"environment"`
	Domain      string  `json:"domain"`
	Formal      bool    `json:"formal"`
	Token       *string `json:"token,omitempty"`
}

// CreateTarget 登记目标：三元组唯一，初始 revision=1，同时写入 settings/schedule
// 初始配置版本与关闭的调度行；可选只写 token 以密文落为 owner=umodel 凭据。
func (s *Service) CreateTarget(ctx context.Context, actor storage.User, in TargetCreateInput) (storage.Target, error) {
	if in.Endpoint == "" {
		return storage.Target{}, requiredField("endpoint")
	}
	parsed, err := url.Parse(in.Endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return storage.Target{}, invalidScope("endpoint 必须是 http(s) 地址")
	}
	if in.Workspace == "" {
		return storage.Target{}, requiredField("workspace")
	}
	if in.Environment == "" {
		return storage.Target{}, requiredField("environment")
	}
	if in.Domain == "" {
		return storage.Target{}, requiredField("domain")
	}
	now := s.now().Unix()
	target := storage.Target{
		ID:                domain.NewID(),
		Endpoint:          in.Endpoint,
		Workspace:         in.Workspace,
		Environment:       in.Environment,
		Domain:            in.Domain,
		Formal:            in.Formal,
		Revision:          1,
		ExecutionRevision: 1,
		CreatedAt:         now,
	}
	settings := defaultSettings(in.Domain, in.Formal)
	schedule := defaultSchedule()
	settingsBody, _ := json.Marshal(settings)
	scheduleBody, _ := json.Marshal(schedule)
	_, err = storage.TxResult(ctx, s.store, func(tx *sql.Tx) (struct{}, error) {
		if err := s.store.CreateTargetTx(tx, target, settingsBody, scheduleBody, actor.ID, now); err != nil {
			return struct{}{}, err
		}
		if in.Token != nil && *in.Token != "" {
			if _, err := s.putCredentialTx(tx, target.ID, "umodel", []byte(*in.Token), now); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		if mapped := mapStorageError(err); mapped != nil {
			return storage.Target{}, mapped
		}
		return storage.Target{}, err
	}
	s.record(ctx, audit.Entry{
		TargetID: target.ID, ActorID: actor.ID, Action: audit.ActionTargetCreate,
		Resource: "/api/v1/targets/" + target.ID,
		Detail:   map[string]any{"workspace": target.Workspace, "environment": target.Environment, "formal": target.Formal},
	})
	return target, nil
}

// ActivateTargetInput 对齐 Activate schema。
type ActivateTargetInput struct {
	ConfirmWorkspace string `json:"confirm_workspace"`
}

// ActivateTarget 原子切换活动目标：核名精确匹配、两侧修订各推进一次、旧目标调度停用。
func (s *Service) ActivateTarget(ctx context.Context, actor storage.User, targetID, confirm string, expectedRevision int) (storage.Target, error) {
	target, err := s.store.TargetByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return storage.Target{}, notFound("目标")
		}
		return storage.Target{}, err
	}
	if confirm != target.Workspace {
		return storage.Target{}, invalidScope("confirm_workspace 与目标工作空间不一致")
	}
	scheduleBody, _, err := s.store.LatestConfig(ctx, targetID, "schedule", "", "", target.Revision)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			schedule := defaultSchedule()
			scheduleBody, _ = json.Marshal(schedule)
		} else {
			return storage.Target{}, err
		}
	}
	now := s.now().Unix()
	updated, err := storage.TxResult(ctx, s.store, func(tx *sql.Tx) (storage.Target, error) {
		return s.store.ActivateTargetTx(tx, targetID, expectedRevision, scheduleBody, actor.ID, now)
	})
	if err != nil {
		if mapped := mapStorageError(err); mapped != nil {
			return storage.Target{}, mapped
		}
		return storage.Target{}, err
	}
	s.record(ctx, audit.Entry{
		TargetID: targetID, ActorID: actor.ID, Action: audit.ActionTargetActivate,
		Resource: "/api/v1/targets/" + targetID + "/activate",
		Detail:   map[string]any{"workspace": updated.Workspace, "revision": updated.Revision},
	})
	return updated, nil
}

// SaveSettings 校验并保存 settings：推进 revision 与 execution_revision，追加配置版本。
func (s *Service) SaveSettings(ctx context.Context, actor storage.User, targetID string, expected int, in settingsDTO) (int, error) {
	if in.Domain == "" {
		return 0, requiredField("domain")
	}
	if in.BatchSize < 1 {
		return 0, invalidScope("batch_size 必须 >= 1")
	}
	if in.HistoryRetentionDays < 1 {
		return 0, invalidScope("history_retention_days 必须 >= 1")
	}
	seen := map[string]bool{}
	for _, src := range in.EnabledSources {
		if !sources[src] {
			return 0, invalidScope("enabled_sources 含未知来源 " + src)
		}
		if seen[src] {
			return 0, invalidScope("enabled_sources 含重复来源 " + src)
		}
		seen[src] = true
	}
	if in.UmodelAuth != "none" && in.UmodelAuth != "token" {
		return 0, invalidScope("umodel_auth 只允许 none 或 token")
	}
	if in.UmodelTimeoutSeconds < 1 {
		return 0, invalidScope("umodel_timeout_seconds 必须 >= 1")
	}
	if in.UmodelRetries < 0 {
		return 0, invalidScope("umodel_retries 必须 >= 0")
	}
	if _, err := s.store.TargetByID(ctx, targetID); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return 0, notFound("目标")
		}
		return 0, err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return 0, fmt.Errorf("api: 序列化 settings: %w", err)
	}
	newRevision, err := s.saveConfig(ctx, actor, targetID, expected, "settings", body)
	if err != nil {
		return 0, err
	}
	s.record(ctx, audit.Entry{
		TargetID: targetID, ActorID: actor.ID, Action: audit.ActionSettingsSave,
		Resource: "/api/v1/targets/" + targetID + "/settings",
		Detail:   map[string]any{"revision": newRevision, "enabled_sources": in.EnabledSources},
	})
	return newRevision, nil
}

// SaveSchedule 全量保存调度策略：纯调度变更不推进 execution_revision；enabled=1
// 要求目标处于活动状态。
func (s *Service) SaveSchedule(ctx context.Context, actor storage.User, targetID string, expected int, in scheduleDTO) (int, error) {
	if in.SyncIntervalSeconds < 60 {
		return 0, invalidScope("sync_interval_seconds 最小 60")
	}
	if in.SyncRetryCount < 0 {
		return 0, invalidScope("sync_retry_count 必须 >= 0")
	}
	if in.SyncRetryDelaySeconds < 1 {
		return 0, invalidScope("sync_retry_delay_seconds 必须 >= 1")
	}
	target, err := s.store.TargetByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return 0, notFound("目标")
		}
		return 0, err
	}
	if in.Enabled && !target.Active {
		return 0, conflict("TARGET_INACTIVE", "非活动目标不能启用调度")
	}
	body, _ := json.Marshal(in)
	now := s.now()
	nextAt := (*int64)(nil)
	if in.Enabled {
		at := now.Add(time.Duration(in.SyncIntervalSeconds) * time.Second).Unix()
		nextAt = &at
	}
	newRevision, err := storage.TxResult(ctx, s.store, func(tx *sql.Tx) (int, error) {
		revision, err := s.store.AdvanceRevisionTx(tx, targetID, expected, false)
		if err != nil {
			return 0, err
		}
		if err := s.store.UpsertScheduleTx(tx, storage.ScheduleRow{
			TargetID:          targetID,
			Enabled:           in.Enabled,
			IntervalSeconds:   in.SyncIntervalSeconds,
			RetryCount:        in.SyncRetryCount,
			RetryDelaySeconds: in.SyncRetryDelaySeconds,
			NextAt:            nextAt,
		}, now.Unix()); err != nil {
			return 0, err
		}
		if err := s.store.AppendConfigTx(tx, targetID, revision, "schedule", "", "", body, actor.ID, now.Unix()); err != nil {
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
	s.record(ctx, audit.Entry{
		TargetID: targetID, ActorID: actor.ID, Action: audit.ActionScheduleSave,
		Resource: "/api/v1/targets/" + targetID + "/schedule",
		Detail:   map[string]any{"revision": newRevision, "enabled": in.Enabled},
	})
	return newRevision, nil
}

// saveConfig 是 settings 共用的“推进一行修订 + 追加配置版本”事务。
func (s *Service) saveConfig(ctx context.Context, actor storage.User, targetID string, expected int, component string, body []byte) (int, error) {
	now := s.now().Unix()
	newRevision, err := storage.TxResult(ctx, s.store, func(tx *sql.Tx) (int, error) {
		revision, err := s.store.AdvanceRevisionTx(tx, targetID, expected, true)
		if err != nil {
			return 0, err
		}
		if err := s.store.AppendConfigTx(tx, targetID, revision, component, "", "", body, actor.ID, now); err != nil {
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

// SecretInput 对齐 SecretInput schema：username+password 或 token 二选一，禁止空表单。
type SecretInput struct {
	Username string  `json:"username"`
	Password *string `json:"password,omitempty"`
	Token    *string `json:"token,omitempty"`
}

func (in SecretInput) isEmpty() bool {
	return in.Username == "" && (in.Password == nil || *in.Password == "") && (in.Token == nil || *in.Token == "")
}

// SaveCredential 写入或轮换凭据：密文落库、推进修订、审计不含任何秘密内容。
func (s *Service) SaveCredential(ctx context.Context, actor storage.User, targetID, owner string, expected int, in SecretInput) (int, error) {
	if !owners[owner] {
		return 0, invalidScope("owner 只允许 umodel 与五个来源")
	}
	if in.isEmpty() {
		return 0, invalidScope("凭据表单为空；保存空表单不会删除已有凭据")
	}
	if _, err := s.store.TargetByID(ctx, targetID); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return 0, notFound("目标")
		}
		return 0, err
	}
	now := s.now().Unix()
	newRevision, err := storage.TxResult(ctx, s.store, func(tx *sql.Tx) (int, error) {
		if _, err := s.putCredentialTx(tx, targetID, owner, secretPayload(in), now); err != nil {
			return 0, err
		}
		revision, err := s.store.AdvanceRevisionTx(tx, targetID, expected, true)
		if err != nil {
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
	s.record(ctx, audit.Entry{
		TargetID: targetID, ActorID: actor.ID, Action: audit.ActionCredentialSave,
		Resource: "/api/v1/targets/" + targetID + "/credentials/" + owner,
		Detail:   map[string]any{"owner": owner, "revision": newRevision, "form": credentialForm(in)},
	})
	return newRevision, nil
}

// DeleteCredential 删除凭据并推进修订；不存在返回 404。
func (s *Service) DeleteCredential(ctx context.Context, actor storage.User, targetID, owner string, expected int) (int, error) {
	if !owners[owner] {
		return 0, invalidScope("owner 只允许 umodel 与五个来源")
	}
	if _, err := s.store.TargetByID(ctx, targetID); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return 0, notFound("目标")
		}
		return 0, err
	}
	newRevision, err := storage.TxResult(ctx, s.store, func(tx *sql.Tx) (int, error) {
		if err := s.store.DeleteCredentialTx(tx, targetID, owner); err != nil {
			return 0, err
		}
		return s.store.AdvanceRevisionTx(tx, targetID, expected, true)
	})
	if err != nil {
		if mapped := mapStorageError(err); mapped != nil {
			return 0, mapped
		}
		return 0, err
	}
	s.record(ctx, audit.Entry{
		TargetID: targetID, ActorID: actor.ID, Action: audit.ActionCredentialDelete,
		Resource: "/api/v1/targets/" + targetID + "/credentials/" + owner,
		Detail:   map[string]any{"owner": owner, "revision": newRevision},
	})
	return newRevision, nil
}

// putCredentialTx 组装明文载荷并加密落库。载荷只含用户名与秘密本身。
func (s *Service) putCredentialTx(tx *sql.Tx, targetID, owner string, plaintext []byte, now int64) (int, error) {
	aad := targetID + "\x00" + owner
	nonce, ciphertext, err := s.secret.Encrypt(aad, plaintext)
	if err != nil {
		return 0, err
	}
	return s.store.PutCredentialTx(tx, targetID, owner, s.secret.KeyID(), nonce, ciphertext, now)
}

func secretPayload(in SecretInput) []byte {
	if in.Token != nil && *in.Token != "" {
		payload, _ := json.Marshal(map[string]string{"token": *in.Token})
		return payload
	}
	secretValue := ""
	if in.Password != nil {
		secretValue = *in.Password
	}
	payload, _ := json.Marshal(map[string]string{"username": in.Username, "secret": secretValue})
	return payload
}

func credentialForm(in SecretInput) string {
	if in.Token != nil && *in.Token != "" {
		return "token"
	}
	return "username_password"
}

// UserCreateInput 对齐 UserCreate schema。
type UserCreateInput struct {
	Login    string `json:"login"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

// CreateUser 创建账号；登录名唯一。
func (s *Service) CreateUser(ctx context.Context, actor storage.User, in UserCreateInput) (storage.User, error) {
	if in.Login == "" || len(in.Login) > 128 {
		return storage.User{}, requiredField("login")
	}
	if in.Password == "" {
		return storage.User{}, requiredField("password")
	}
	if !roles[in.Role] {
		return storage.User{}, invalidScope("role 只允许 admin、designer、operator、viewer")
	}
	now := s.now().Unix()
	user := storage.User{
		ID:        domain.NewID(),
		Login:     in.Login,
		Role:      in.Role,
		Enabled:   true,
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	hash := s.sessions.Hasher().Hash(in.Password)
	if err := s.store.CreateUser(ctx, user, hash); err != nil {
		if mapped := mapStorageError(err); mapped != nil {
			return storage.User{}, mapped
		}
		return storage.User{}, err
	}
	s.record(ctx, audit.Entry{
		ActorID: actor.ID, Action: audit.ActionUserCreate, Resource: "/api/v1/users/" + user.ID,
		Detail: map[string]any{"login": user.Login, "role": user.Role},
	})
	return user, nil
}

// UserEditInput 对齐 UserEdit schema（至少一项）。
type UserEditInput struct {
	Role        *string `json:"role,omitempty"`
	Enabled     *bool   `json:"enabled,omitempty"`
	NewPassword *string `json:"new_password,omitempty"`
}

// UpdateUser 修改角色/启停/重置口令；同一事务吊销该用户全部会话；保护最后一个可用管理员。
func (s *Service) UpdateUser(ctx context.Context, actor storage.User, userID string, expected int, in UserEditInput) (storage.User, error) {
	target, _, err := s.store.UserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return storage.User{}, notFound("账号")
		}
		return storage.User{}, err
	}
	if in.Role != nil && !roles[*in.Role] {
		return storage.User{}, invalidScope("role 只允许 admin、designer、operator、viewer")
	}
	demoting := in.Role != nil && *in.Role != "admin"
	disabling := in.Enabled != nil && !*in.Enabled
	var passwordHash *string
	if in.NewPassword != nil && *in.NewPassword != "" {
		h := s.sessions.Hasher().Hash(*in.NewPassword)
		passwordHash = &h
	}
	newRole := (*string)(nil)
	if in.Role != nil {
		newRole = in.Role
	}
	now := s.now().Unix()
	updated, err := storage.TxResult(ctx, s.store, func(tx *sql.Tx) (storage.User, error) {
		// 最后一个可用管理员保护在事务内复核，避免并发创建/停用绕过。
		if target.Role == "admin" && target.Enabled && (demoting || disabling) {
			n, err := s.store.EnabledAdminCountTx(tx)
			if err != nil {
				return storage.User{}, err
			}
			if n <= 1 {
				return storage.User{}, conflict("LAST_ADMIN", "不能停用或降级最后一个可用管理员")
			}
		}
		return s.store.UpdateUserTx(tx, userID, expected, newRole, in.Enabled, passwordHash, now)
	})
	if err != nil {
		if mapped := mapStorageError(err); mapped != nil {
			return storage.User{}, mapped
		}
		return storage.User{}, err
	}
	detail := map[string]any{"version": updated.Version}
	if in.Role != nil {
		detail["role"] = *in.Role
	}
	if in.Enabled != nil {
		detail["enabled"] = *in.Enabled
	}
	if in.NewPassword != nil {
		detail["password_reset"] = true
	}
	s.record(ctx, audit.Entry{
		ActorID: actor.ID, Action: audit.ActionUserUpdate, Resource: "/api/v1/users/" + userID, Detail: detail,
	})
	return updated, nil
}

// defaultSettings 按产品默认值组装初始 settings（global-settings.md 2.1）。
func defaultSettings(domain string, formal bool) settingsDTO {
	return settingsDTO{
		Domain:               domain,
		Formal:               formal,
		BatchSize:            100,
		HistoryRetentionDays: 90,
		EnabledSources:       []string{},
		UmodelAuth:           "none",
		UmodelTimeoutSeconds: 20,
		UmodelRetries:        3,
	}
}

func defaultSchedule() scheduleDTO {
	return scheduleDTO{Enabled: false, SyncIntervalSeconds: 300, SyncRetryCount: 0, SyncRetryDelaySeconds: 60}
}
