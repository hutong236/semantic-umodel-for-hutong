package api

import (
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// 响应 DTO 严格对齐 docs/development/openapi.yaml 的 schema（snake_case 字段）。

type userDTO struct {
	ID      string `json:"id"`
	Login   string `json:"login"`
	Role    string `json:"role"`
	Enabled bool   `json:"enabled"`
	Version int    `json:"version"`
}

func toUserDTO(u storage.User) userDTO {
	return userDTO{ID: u.ID, Login: u.Login, Role: u.Role, Enabled: u.Enabled, Version: u.Version}
}

type sessionDTO struct {
	User           userDTO   `json:"user"`
	ExpiresAt      time.Time `json:"expires_at"`
	CSRFToken      string    `json:"csrf_token"`
	ActiveTargetID string    `json:"active_target_id,omitempty"`
}

type targetDTO struct {
	ID                string  `json:"id"`
	Endpoint          string  `json:"endpoint"`
	Workspace         string  `json:"workspace"`
	Environment       string  `json:"environment"`
	Domain            string  `json:"domain"`
	Formal            bool    `json:"formal"`
	Active            bool    `json:"active"`
	Revision          int     `json:"revision"`
	LockedAt          *string `json:"locked_at,omitempty"`
	ExecutionRevision int     `json:"execution_revision"`
}

func toTargetDTO(t storage.Target) targetDTO {
	dto := targetDTO{
		ID:                t.ID,
		Endpoint:          t.Endpoint,
		Workspace:         t.Workspace,
		Environment:       t.Environment,
		Domain:            t.Domain,
		Formal:            t.Formal,
		Active:            t.Active,
		Revision:          t.Revision,
		ExecutionRevision: t.ExecutionRevision,
	}
	if t.LockedAt != nil {
		at := time.Unix(*t.LockedAt, 0).UTC().Format(time.RFC3339)
		dto.LockedAt = &at
	}
	return dto
}

type pageDTO struct {
	Items      any    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

type revisionDTO struct {
	Revision int `json:"revision"`
}

// settingsDTO 与 Settings schema 一致；也是 config_versions settings 组件的持久化形态。
type settingsDTO struct {
	Domain               string   `json:"domain"`
	Formal               bool     `json:"formal"`
	BatchSize            int      `json:"batch_size"`
	HistoryRetentionDays int      `json:"history_retention_days"`
	EnabledSources       []string `json:"enabled_sources"`
	UmodelAuth           string   `json:"umodel_auth"`
	UmodelTimeoutSeconds int      `json:"umodel_timeout_seconds"`
	UmodelRetries        int      `json:"umodel_retries"`
}

// scheduleDTO 与 Schedule schema 一致。
type scheduleDTO struct {
	Enabled               bool `json:"enabled"`
	SyncIntervalSeconds   int  `json:"sync_interval_seconds"`
	SyncRetryCount        int  `json:"sync_retry_count"`
	SyncRetryDelaySeconds int  `json:"sync_retry_delay_seconds"`
}

type credentialStatusDTO struct {
	Configured bool `json:"configured"`
	Version    int  `json:"version,omitempty"`
}

type auditDTO struct {
	ID        string         `json:"id"`
	TargetID  string         `json:"target_id,omitempty"`
	ActorID   string         `json:"actor_id,omitempty"`
	RequestID string         `json:"request_id"`
	Action    string         `json:"action"`
	Resource  string         `json:"resource"`
	Outcome   string         `json:"outcome"`
	CreatedAt string         `json:"created_at"`
	Detail    map[string]any `json:"detail,omitempty"`
}

func toAuditDTO(i audit.Item) auditDTO {
	return auditDTO{
		ID:        i.ID,
		TargetID:  i.TargetID,
		ActorID:   i.ActorID,
		RequestID: i.RequestID,
		Action:    i.Action,
		Resource:  i.Resource,
		Outcome:   i.Outcome,
		CreatedAt: time.Unix(i.CreatedAt, 0).UTC().Format(time.RFC3339),
		Detail:    i.Detail,
	}
}
