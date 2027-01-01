package api

import (
	"encoding/json"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// M2 响应 DTO：对齐 OpenAPI（Accepted、Snapshot、Preview、Model、Run、Step、Batch 等）。

type acceptedDTO struct {
	RunID    string `json:"run_id"`
	TargetID string `json:"target_id"`
	Status   string `json:"status"`
}

type connectionDTO struct {
	URL            string         `json:"url"`
	Auth           string         `json:"auth"`
	TimeoutSeconds int            `json:"timeout_seconds"`
	Retries        int            `json:"retries"`
	Options        map[string]any `json:"options"`
}

type checkDTO struct {
	OK        bool           `json:"ok"`
	Issues    []domain.Issue `json:"issues"`
	LatencyMs int64          `json:"latency_ms,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
}

type snapshotDTO struct {
	ID         string         `json:"id"`
	Source     string         `json:"source"`
	Generation int64          `json:"generation"`
	ObservedAt time.Time      `json:"observed_at"`
	Current    bool           `json:"current"`
	Catalog    map[string]any `json:"catalog"`
	Meta       map[string]any `json:"meta"`
}

// CatalogPayload 是快照 catalog 列的 JSON 形态（字段目录数组）。
type CatalogPayload []map[string]any

type previewDTO struct {
	Counts   map[string]int   `json:"counts"`
	Examples []map[string]any `json:"examples"`
	Issues   []domain.Issue   `json:"issues"`
}

type modelDTO struct {
	Fingerprint   string         `json:"fingerprint"`
	Compatibility string         `json:"compatibility"`
	ReadAt        time.Time      `json:"read_at"`
	Cached        bool           `json:"cached"`
	Document      map[string]any `json:"document"`
}

type sourceResultDTO struct {
	Source     string         `json:"source"`
	Generation int64          `json:"generation"`
	SnapshotID string         `json:"snapshot_id,omitempty"`
	ObservedAt time.Time      `json:"observed_at,omitempty"`
	OK         *bool          `json:"ok,omitempty"`
	Count      *int           `json:"count,omitempty"`
	Detail     map[string]any `json:"detail,omitempty"`
}

type runDTO struct {
	ID                string            `json:"id"`
	TargetID          string            `json:"target_id"`
	Workspace         string            `json:"workspace"`
	Environment       string            `json:"environment"`
	Revision          int               `json:"revision"`
	ModelFingerprint  string            `json:"model_fingerprint,omitempty"`
	ActorID           string            `json:"actor_id,omitempty"`
	TriggerType       string            `json:"trigger_type"`
	Kind              string            `json:"kind"`
	Status            string            `json:"status"`
	Phase             string            `json:"phase"`
	WriteState        string            `json:"write_state"`
	CreatedAt         time.Time         `json:"created_at"`
	StartedAt         *time.Time        `json:"started_at,omitempty"`
	FinishedAt        *time.Time        `json:"finished_at,omitempty"`
	Sources           []sourceResultDTO `json:"sources,omitempty"`
	TrialID           string            `json:"trial_id,omitempty"`
	Eligible          *bool             `json:"eligible,omitempty"`
	ErrorCode         string            `json:"error_code,omitempty"`
	Summary           map[string]any    `json:"summary,omitempty"`
	ExecutionRevision int               `json:"execution_revision"`
	Compatibility     string            `json:"compatibility,omitempty"`
}

func toRunDTO(run storage.RunRow, sources []storage.RunSourceRow) runDTO {
	dto := runDTO{
		ID: run.ID, TargetID: run.TargetID,
		Revision: run.Revision, ModelFingerprint: run.ModelFingerprint,
		ActorID: run.ActorID, TriggerType: run.TriggerType, Kind: run.Kind,
		Status: run.Status, Phase: run.Phase, WriteState: run.WriteState,
		CreatedAt: unixTime(run.CreatedAt),
		StartedAt: unixTimePtr(run.StartedAt), FinishedAt: unixTimePtr(run.FinishedAt),
		TrialID: run.TrialID, ErrorCode: run.ErrorCode,
		ExecutionRevision: run.ExecutionRevision, Compatibility: run.Compatibility,
		Sources: []sourceResultDTO{},
	}
	var ctx struct {
		Workspace   string `json:"workspace"`
		Environment string `json:"environment"`
	}
	_ = jsonUnmarshalString(run.Context, &ctx)
	dto.Workspace = ctx.Workspace
	dto.Environment = ctx.Environment
	if run.Summary != "" && run.Summary != "{}" {
		_ = jsonUnmarshalString(run.Summary, &dto.Summary)
	}
	var eligible struct {
		Eligible *bool `json:"eligible"`
	}
	_ = jsonUnmarshalString(run.Summary, &eligible)
	dto.Eligible = eligible.Eligible
	for _, s := range sources {
		sr := sourceResultDTO{Source: s.Source, Generation: s.Generation, SnapshotID: s.SnapshotID}
		if s.ObservedAt != nil {
			t := unixTime(*s.ObservedAt)
			sr.ObservedAt = t
		}
		sr.OK = s.OK
		sr.Count = s.Count
		dto.Sources = append(dto.Sources, sr)
	}
	return dto
}

func jsonUnmarshalString(raw string, v any) error {
	return json.Unmarshal([]byte(raw), v)
}

type stepDTO struct {
	Seq        int            `json:"seq"`
	Phase      string         `json:"phase"`
	Status     string         `json:"status"`
	Source     string         `json:"source,omitempty"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at,omitempty"`
	Detail     map[string]any `json:"detail,omitempty"`
}

func toStepDTO(r storage.RunStepRow) stepDTO {
	dto := stepDTO{
		Seq: r.Seq, Phase: r.Phase, Status: r.Status, Source: r.Source,
		StartedAt: unixTime(r.StartedAt), FinishedAt: unixTimePtr(r.FinishedAt),
	}
	_ = jsonUnmarshalString(r.Detail, &dto.Detail)
	return dto
}

type batchDTO struct {
	Seq       int        `json:"seq"`
	Kind      string     `json:"kind"`
	State     string     `json:"state"`
	Planned   int        `json:"planned"`
	Confirmed int        `json:"confirmed"`
	ErrorCode string     `json:"error_code,omitempty"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
}

func toBatchDTO(r storage.WriteBatchRow) batchDTO {
	return batchDTO{
		Seq: r.Seq, Kind: r.Kind, State: r.State, Planned: r.Planned, Confirmed: r.Confirmed,
		ErrorCode: r.ErrorCode, SentAt: unixTimePtr(r.SentAt), EndedAt: unixTimePtr(r.EndedAt),
	}
}

func issueDTOList(issues []domain.Issue) []map[string]any {
	out := make([]map[string]any, 0, len(issues))
	for _, i := range issues {
		m := map[string]any{"level": i.Level, "code": i.Code, "message": i.Message}
		if i.Source != "" {
			m["source"] = i.Source
		}
		if i.Path != "" {
			m["path"] = i.Path
		}
		if i.Record != "" {
			m["record"] = i.Record
		}
		out = append(out, m)
	}
	return out
}

func unixTime(sec int64) time.Time { return time.Unix(sec, 0).UTC() }

func unixTimePtr(sec *int64) *time.Time {
	if sec == nil {
		return nil
	}
	t := unixTime(*sec)
	return &t
}
