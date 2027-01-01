package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// RunRow 是 runs 表行（02-database.md 第 1 节）。
type RunRow struct {
	ID                string
	TargetID          string
	Kind              string
	TriggerType       string
	ActorID           string
	ParentID          string
	TrialID           string
	Revision          int
	ExecutionRevision int
	Compatibility     string
	ModelFingerprint  string
	Context           string // JSON：冻结的工作空间、环境、domain、来源、配置引用、批大小、试算依据
	Status            string
	Phase             string
	WriteState        string
	Summary           string // JSON
	ErrorCode         string
	CreatedAt         int64
	StartedAt         *int64
	FinishedAt        *int64
	RetryAt           *int64
}

// RunSourceRow 是 run_sources 表行。
type RunSourceRow struct {
	RunID      string
	TargetID   string
	Source     string
	SnapshotID string
	Generation int64
	ObservedAt *int64
	OK         *bool
	Count      *int
	Detail     string
}

// RunStepRow 是 run_steps 表行。
type RunStepRow struct {
	RunID      string
	Seq        int
	Phase      string
	Source     string
	StartedAt  int64
	FinishedAt *int64
	Status     string
	Detail     string
}

// WriteBatchRow 是 write_batches 表行。
type WriteBatchRow struct {
	RunID      string
	Seq        int
	Kind       string
	State      string
	RequestKey string
	Digest     string
	Planned    int
	Confirmed  int
	ErrorCode  string
	SentAt     *int64
	EndedAt    *int64
}

// InsertRunTx 在 T1 准入事务内插入 runs 与 run_sources 行。
func (s *Store) InsertRunTx(tx *sql.Tx, r RunRow, sources []RunSourceRow) error {
	var actor, parent, trial any
	if r.ActorID != "" {
		actor = r.ActorID
	}
	if r.ParentID != "" {
		parent = r.ParentID
	}
	if r.TrialID != "" {
		trial = r.TrialID
	}
	var compatibility, fingerprint any
	if r.Compatibility != "" {
		compatibility = r.Compatibility
	}
	if r.ModelFingerprint != "" {
		fingerprint = r.ModelFingerprint
	}
	if _, err := tx.Exec(`INSERT INTO runs
		(id, target_id, kind, trigger_type, actor_id, parent_id, trial_id, revision, execution_revision,
		 compatibility, model_fingerprint, context, status, phase, write_state, summary, error_code, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?)`,
		r.ID, r.TargetID, r.Kind, r.TriggerType, actor, parent, trial,
		r.Revision, r.ExecutionRevision, compatibility, fingerprint, r.Context,
		r.Status, r.Phase, r.WriteState, r.Summary, r.CreatedAt); err != nil {
		return fmt.Errorf("storage: 插入运行: %w", err)
	}
	for _, src := range sources {
		if err := s.UpsertRunSourceTx(tx, src); err != nil {
			return err
		}
	}
	return nil
}

// UpsertRunSourceTx 写入或更新 run_sources（采集完成后回填快照 ID 与代次；
// 触发器禁止在运行结束后追加）。
func (s *Store) UpsertRunSourceTx(tx *sql.Tx, r RunSourceRow) error {
	var snapshotID, observedAt, ok, count any
	if r.SnapshotID != "" {
		snapshotID = r.SnapshotID
	}
	if r.ObservedAt != nil {
		observedAt = *r.ObservedAt
	}
	if r.OK != nil {
		ok = boolToInt(*r.OK)
	}
	if r.Count != nil {
		count = *r.Count
	}
	_, err := tx.Exec(`INSERT INTO run_sources
		(run_id, target_id, source, snapshot_id, generation, observed_at, ok, count, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(run_id, source) DO UPDATE SET
			snapshot_id = excluded.snapshot_id, generation = excluded.generation,
			observed_at = excluded.observed_at, ok = excluded.ok, count = excluded.count,
			detail = excluded.detail`,
		r.RunID, r.TargetID, r.Source, snapshotID, r.Generation, observedAt, ok, count, r.Detail)
	if err != nil {
		return fmt.Errorf("storage: 写入运行来源 %s: %w", r.Source, err)
	}
	return nil
}

// RunSourceList 读取运行的来源结果行。
func (s *Store) RunSourceList(ctx context.Context, runID string) ([]RunSourceRow, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT run_id, target_id, source, snapshot_id, generation,
		observed_at, ok, count, detail FROM run_sources WHERE run_id = ? ORDER BY source`, runID)
	if err != nil {
		return nil, fmt.Errorf("storage: 读取运行来源: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []RunSourceRow{}
	for rows.Next() {
		var r RunSourceRow
		var snapshot sql.NullString
		var observed sql.NullInt64
		var ok sql.NullInt64
		var count sql.NullInt64
		if err := rows.Scan(&r.RunID, &r.TargetID, &r.Source, &snapshot, &r.Generation,
			&observed, &ok, &count, &r.Detail); err != nil {
			return nil, fmt.Errorf("storage: 读取运行来源行: %w", err)
		}
		if snapshot.Valid {
			r.SnapshotID = snapshot.String
		}
		if observed.Valid {
			v := observed.Int64
			r.ObservedAt = &v
		}
		if ok.Valid {
			v := ok.Int64 == 1
			r.OK = &v
		}
		if count.Valid {
			v := int(count.Int64)
			r.Count = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// InsertRunStepTx 追加一个运行步骤。
func (s *Store) InsertRunStepTx(tx *sql.Tx, r RunStepRow) error {
	var source any
	if r.Source != "" {
		source = r.Source
	}
	var finished any
	if r.FinishedAt != nil {
		finished = *r.FinishedAt
	}
	var seq any = r.Seq
	_, err := tx.Exec(`INSERT INTO run_steps
		(run_id, seq, phase, source, started_at, finished_at, status, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.RunID, seq, r.Phase, source, r.StartedAt, finished, r.Status, r.Detail)
	if err != nil {
		return fmt.Errorf("storage: 插入运行步骤: %w", err)
	}
	return nil
}

// RunStepList 按序读取运行步骤。
func (s *Store) RunStepList(ctx context.Context, runID string) ([]RunStepRow, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT run_id, seq, phase, source, started_at, finished_at, status, detail
		FROM run_steps WHERE run_id = ? ORDER BY seq`, runID)
	if err != nil {
		return nil, fmt.Errorf("storage: 读取运行步骤: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []RunStepRow{}
	for rows.Next() {
		var r RunStepRow
		var source sql.NullString
		var finished sql.NullInt64
		if err := rows.Scan(&r.RunID, &r.Seq, &r.Phase, &source, &r.StartedAt, &finished, &r.Status, &r.Detail); err != nil {
			return nil, fmt.Errorf("storage: 读取运行步骤行: %w", err)
		}
		if source.Valid {
			r.Source = source.String
		}
		if finished.Valid {
			v := finished.Int64
			r.FinishedAt = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ErrRunNotQueued 表示运行已不在 queued（并发下已有胜方启动、幂等重放或停机/
// 启动恢复已写入终态），调用方必须终止执行，禁止二次驱动采集与写入。
var ErrRunNotQueued = errors.New("storage: 运行不在 queued 状态")

// BeginRunTx 将运行转入 running 并记录 started_at。影响 0 行（运行已被并发胜方
// 启动或已写入终态）返回 ErrRunNotQueued，保证同一运行至多被驱动一次。
func (s *Store) BeginRunTx(tx *sql.Tx, runID string, now int64) error {
	res, err := tx.Exec(`UPDATE runs SET status='running', started_at=?
		WHERE id=? AND status='queued'`, now, runID)
	if err != nil {
		return fmt.Errorf("storage: 启动运行: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrRunNotQueued
	}
	return nil
}

// AbortActiveRuns 把全部孤儿 queued/running 运行写入终态并追加中断步骤，
// 供进程启动恢复与停机兜底使用；返回被终止的运行 ID 列表。
// 终态按 DDL 约束与远端副作用取诚实值：sync/model_apply 可能有远端写入
// （write_state 不可证伪）→ unknown/unknown；collection/trial 全程零远端写
// → failed/none。返回错误时整个操作回滚。
func (s *Store) AbortActiveRuns(ctx context.Context, errorCode, stepDetail string, now int64) ([]string, error) {
	var aborted []string
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		ids, err := s.AbortActiveRunsTx(tx, errorCode, stepDetail, now)
		aborted = ids
		return err
	})
	if err != nil {
		return nil, err
	}
	return aborted, nil
}

// AbortActiveRunsTx 在事务内终止全部孤儿 queued/running 运行。步骤行先于终态
// 写入（触发器禁止向已结束任务追加执行详情），seq 取该运行现有最大值 +1。
func (s *Store) AbortActiveRunsTx(tx *sql.Tx, errorCode, stepDetail string, now int64) ([]string, error) {
	rows, err := tx.Query(`SELECT id FROM runs WHERE status IN ('queued','running')`)
	if err != nil {
		return nil, fmt.Errorf("storage: 读取活动任务: %w", err)
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("storage: 读取活动任务行: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("storage: 迭代活动任务: %w", err)
	}
	_ = rows.Close()
	for _, id := range ids {
		detail, _ := json.Marshal(map[string]any{"reason": stepDetail})
		var seq int
		if err := tx.QueryRow(`SELECT COALESCE(MAX(seq), 0) + 1 FROM run_steps WHERE run_id = ?`, id).Scan(&seq); err != nil {
			return nil, fmt.Errorf("storage: 读取运行步骤序号: %w", err)
		}
		if err := s.InsertRunStepTx(tx, RunStepRow{
			RunID: id, Seq: seq, Phase: "finish", StartedAt: now,
			Status: "failed", Detail: string(detail),
		}); err != nil {
			return nil, err
		}
		// 终态满足全部 CHECK 约束：unknown ⇔ write_state=unknown；非写入种类恒 none。
		if _, err := tx.Exec(`UPDATE runs SET
			status = CASE WHEN kind IN ('sync','model_apply') THEN 'unknown' ELSE 'failed' END,
			write_state = CASE WHEN kind IN ('sync','model_apply') THEN 'unknown' ELSE 'none' END,
			phase = 'finish', error_code = ?, finished_at = ?
			WHERE id = ? AND status IN ('queued','running')`, errorCode, now, id); err != nil {
			return nil, fmt.Errorf("storage: 终止运行 %s: %w", id, err)
		}
	}
	return ids, nil
}

// UpdateRunProgressTx 推进运行状态：phase/write_state/summary/error_code。
func (s *Store) UpdateRunProgressTx(tx *sql.Tx, runID, phase, writeState, summary, errorCode string) error {
	var errCode any
	if errorCode != "" {
		errCode = errorCode
	}
	if _, err := tx.Exec(`UPDATE runs SET phase=?, write_state=?, summary=?, error_code=?
		WHERE id=?`, phase, writeState, summary, errCode, runID); err != nil {
		return fmt.Errorf("storage: 推进运行: %w", err)
	}
	return nil
}

// FinishRunTx 写入运行终态（T5）：status、write_state、summary、error_code、finished_at。
// run_frozen 触发器保证冻结字段不可变；终态后 run_sources/run_steps/run_outputs
// 的写入被触发器拒绝（已结束任务不可追加执行详情）。
func (s *Store) FinishRunTx(tx *sql.Tx, runID, status, writeState, summary, errorCode string, now int64) error {
	var errCode any
	if errorCode != "" {
		errCode = errorCode
	}
	res, err := tx.Exec(`UPDATE runs SET status=?, write_state=?, summary=?, error_code=?, finished_at=?, phase='finish'
		WHERE id=?`, status, writeState, summary, errCode, now, runID)
	if err != nil {
		return fmt.Errorf("storage: 写入运行终态: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("storage: 运行 %s 终态更新影响 %d 行", runID, n)
	}
	return nil
}

// RunByID 读取运行行。
func (s *Store) RunByID(ctx context.Context, targetID, runID string) (RunRow, error) {
	row := s.read.QueryRowContext(ctx, runColumns+` FROM runs WHERE target_id=? AND id=?`, targetID, runID)
	r, err := scanRun(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RunRow{}, ErrNotFound
		}
		return RunRow{}, fmt.Errorf("storage: 读取运行: %w", err)
	}
	return r, nil
}

// RunByIDAny 读取任意目标的运行（审计与恢复路径）。
func (s *Store) RunByIDAny(ctx context.Context, runID string) (RunRow, error) {
	row := s.read.QueryRowContext(ctx, runColumns+` FROM runs WHERE id=?`, runID)
	r, err := scanRun(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RunRow{}, ErrNotFound
		}
		return RunRow{}, fmt.Errorf("storage: 读取运行: %w", err)
	}
	return r, nil
}

const runColumns = `SELECT id, target_id, kind, trigger_type, actor_id, parent_id, trial_id, revision,
	execution_revision, compatibility, model_fingerprint, context, status, phase, write_state,
	summary, error_code, created_at, started_at, finished_at, retry_at`

func scanRun(row interface{ Scan(...any) error }) (RunRow, error) {
	var r RunRow
	var actor, parent, trial sql.NullString
	var compatibility, fingerprint, errorCode sql.NullString
	var started, finished, retry sql.NullInt64
	err := row.Scan(&r.ID, &r.TargetID, &r.Kind, &r.TriggerType, &actor, &parent, &trial,
		&r.Revision, &r.ExecutionRevision, &compatibility, &fingerprint, &r.Context,
		&r.Status, &r.Phase, &r.WriteState, &r.Summary, &errorCode, &r.CreatedAt,
		&started, &finished, &retry)
	if err != nil {
		return RunRow{}, err
	}
	r.ActorID, r.ParentID, r.TrialID = actor.String, parent.String, trial.String
	r.Compatibility, r.ModelFingerprint, r.ErrorCode = compatibility.String, fingerprint.String, errorCode.String
	if started.Valid {
		v := started.Int64
		r.StartedAt = &v
	}
	if finished.Valid {
		v := finished.Int64
		r.FinishedAt = &v
	}
	if retry.Valid {
		v := retry.Int64
		r.RetryAt = &v
	}
	return r, nil
}

// ActiveRun 读取当前活动任务（queued/running）；ErrNotFound 表示无活动任务。
// single_job 唯一索引保证至多一行。
func (s *Store) ActiveRun(ctx context.Context) (RunRow, error) {
	row := s.read.QueryRowContext(ctx, runColumns+` FROM runs WHERE status IN ('queued','running')`)
	r, err := scanRun(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RunRow{}, ErrNotFound
		}
		return RunRow{}, fmt.Errorf("storage: 读取活动任务: %w", err)
	}
	return r, nil
}

// RunList 按目标分页列出历史（created_at、id 倒序，from 闭、to 开）。
func (s *Store) RunList(ctx context.Context, targetID, kind string, limit int, cursor string) ([]RunRow, string, error) {
	query := runColumns + ` FROM runs WHERE target_id = ?`
	args := []any{targetID}
	if kind != "" {
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	if cursor != "" {
		query += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		// 游标形态 "<created_at>:<id>"。
		at, id, err := splitRunCursor(cursor)
		if err != nil {
			return nil, "", invalidCursor()
		}
		args = append(args, at, at, id)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("storage: 列出运行: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []RunRow{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, "", fmt.Errorf("storage: 读取运行行: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("storage: 迭代运行: %w", err)
	}
	next := ""
	if len(out) > limit {
		last := out[limit-1]
		out = out[:limit]
		next = fmt.Sprintf("%d:%s", last.CreatedAt, last.ID)
	}
	return out, next, nil
}

func splitRunCursor(cursor string) (int64, string, error) {
	for i := 0; i < len(cursor); i++ {
		if cursor[i] == ':' {
			at, err := jsonNumber(cursor[:i])
			if err != nil {
				return 0, "", err
			}
			return at, cursor[i+1:], nil
		}
	}
	return 0, "", errors.New("invalid cursor")
}

func jsonNumber(s string) (int64, error) {
	var n int64
	_, err := fmt.Sscanf(s, "%d", &n)
	if err != nil {
		return 0, errors.New("invalid cursor")
	}
	return n, nil
}

func invalidCursor() error { return ErrInvalidCursor }

// ErrInvalidCursor 表示列表游标不合法。
var ErrInvalidCursor = errors.New("storage: 游标不合法")

// InsertWriteBatchTx 在 T3 计划事务内插入 planned 批次。
func (s *Store) InsertWriteBatchTx(tx *sql.Tx, r WriteBatchRow) error {
	_, err := tx.Exec(`INSERT INTO write_batches
		(run_id, seq, kind, state, request_key, digest, planned, confirmed)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0)`,
		r.RunID, r.Seq, r.Kind, r.State, r.RequestKey, r.Digest, r.Planned)
	if err != nil {
		return fmt.Errorf("storage: 插入批次: %w", err)
	}
	return nil
}

// MarkBatchSendingTx 在 T4 发送前标记 sending。
func (s *Store) MarkBatchSendingTx(tx *sql.Tx, runID string, seq int, now int64) error {
	if _, err := tx.Exec(`UPDATE write_batches SET state='sending', sent_at=?
		WHERE run_id=? AND seq=?`, now, runID, seq); err != nil {
		return fmt.Errorf("storage: 标记批次 sending: %w", err)
	}
	return nil
}

// SettleBatchTx 在 T4 响应后的新事务记录回执：accepted/rejected/partial/unknown 与计数。
func (s *Store) SettleBatchTx(tx *sql.Tx, runID string, seq int, state string, confirmed int, errorCode string, now int64) error {
	var errCode any
	if errorCode != "" {
		errCode = errorCode
	}
	res, err := tx.Exec(`UPDATE write_batches SET state=?, confirmed=?, error_code=?, ended_at=?
		WHERE run_id=? AND seq=? AND state='sending'`, state, confirmed, errCode, now, runID, seq)
	if err != nil {
		return fmt.Errorf("storage: 记录批次回执: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("storage: 批次 %d 回执更新影响 %d 行（sending 状态不匹配）", seq, n)
	}
	return nil
}

// WriteBatchList 读取运行的批次。
func (s *Store) WriteBatchList(ctx context.Context, runID string) ([]WriteBatchRow, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT run_id, seq, kind, state, request_key, digest, planned, confirmed,
		error_code, sent_at, ended_at FROM write_batches WHERE run_id=? ORDER BY seq`, runID)
	if err != nil {
		return nil, fmt.Errorf("storage: 读取批次: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []WriteBatchRow{}
	for rows.Next() {
		var r WriteBatchRow
		var errorCode sql.NullString
		var sentAt, endedAt sql.NullInt64
		if err := rows.Scan(&r.RunID, &r.Seq, &r.Kind, &r.State, &r.RequestKey, &r.Digest,
			&r.Planned, &r.Confirmed, &errorCode, &sentAt, &endedAt); err != nil {
			return nil, fmt.Errorf("storage: 读取批次行: %w", err)
		}
		r.ErrorCode = errorCode.String
		if sentAt.Valid {
			v := sentAt.Int64
			r.SentAt = &v
		}
		if endedAt.Valid {
			v := endedAt.Int64
			r.EndedAt = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PutRunOutputTx 在 T3/T5 事务内写入运行产物（graph/lineage/diff/issues/sample）。
func (s *Store) PutRunOutputTx(tx *sql.Tx, runID, targetID, part, digest, codec string, content []byte) error {
	_, err := tx.Exec(`INSERT INTO run_outputs (target_id, run_id, part, digest, codec, content)
		VALUES (?, ?, ?, ?, ?, ?)`, targetID, runID, part, digest, codec, content)
	if err != nil {
		return fmt.Errorf("storage: 写入运行产物 %s: %w", part, err)
	}
	return nil
}

// RunOutput 读取运行产物；ErrNotFound 表示不存在或已清理。
func (s *Store) RunOutput(ctx context.Context, targetID, runID, part string) (digest, codec string, content []byte, err error) {
	row := s.read.QueryRowContext(ctx, `SELECT digest, codec, content FROM run_outputs
		WHERE target_id=? AND run_id=? AND part=?`, targetID, runID, part)
	if err := row.Scan(&digest, &codec, &content); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", nil, ErrNotFound
		}
		return "", "", nil, fmt.Errorf("storage: 读取运行产物 %s: %w", part, err)
	}
	return digest, codec, content, nil
}

// HasRunOutput 报告产物是否存在（避免解压判断历史图可用性）。
func (s *Store) HasRunOutput(ctx context.Context, targetID, runID, part string) (bool, error) {
	var n int
	err := s.read.QueryRowContext(ctx, `SELECT count(*) FROM run_outputs
		WHERE target_id=? AND run_id=? AND part=?`, targetID, runID, part).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("storage: 检查运行产物: %w", err)
	}
	return n > 0, nil
}

// UpsertBaselineTx 在 T5 成功事务内推进基线（触发器校验运行完整成功且有 graph）。
func (s *Store) UpsertBaselineTx(tx *sql.Tx, targetID, runID string) error {
	if _, err := tx.Exec(`INSERT INTO baselines (target_id, run_id) VALUES (?, ?)
		ON CONFLICT(target_id) DO UPDATE SET run_id = excluded.run_id`, targetID, runID); err != nil {
		return fmt.Errorf("storage: 推进基线: %w", err)
	}
	return nil
}

// Baseline 读取目标当前基线；ErrNotFound 表示尚无成功基线。
func (s *Store) Baseline(ctx context.Context, targetID string) (string, error) {
	var runID string
	err := s.read.QueryRowContext(ctx, `SELECT run_id FROM baselines WHERE target_id=?`, targetID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("storage: 读取基线: %w", err)
	}
	return runID, nil
}

// IdempotencyGet 按 scope+key 读取幂等记录；ErrNotFound 表示未登记。
func (s *Store) IdempotencyGet(ctx context.Context, scope, requestKey string) (digest string, statusCode int, response string, err error) {
	row := s.read.QueryRowContext(ctx, `SELECT body_digest, status_code, response FROM idempotency
		WHERE scope=? AND request_key=?`, scope, requestKey)
	if err := row.Scan(&digest, &statusCode, &response); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", 0, "", ErrNotFound
		}
		return "", 0, "", fmt.Errorf("storage: 读取幂等记录: %w", err)
	}
	return digest, statusCode, response, nil
}

// PutIdempotencyTx 登记幂等记录。
func (s *Store) PutIdempotencyTx(tx *sql.Tx, scope, requestKey, digest string, statusCode int, response string, expiresAt int64) error {
	_, err := tx.Exec(`INSERT INTO idempotency (scope, request_key, body_digest, status_code, response, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(scope, request_key) DO UPDATE SET
			body_digest=excluded.body_digest, status_code=excluded.status_code,
			response=excluded.response, expires_at=excluded.expires_at`,
		scope, requestKey, digest, statusCode, response, expiresAt)
	if err != nil {
		return fmt.Errorf("storage: 登记幂等记录: %w", err)
	}
	return nil
}

// RunContextView 是运行上下文 JSON 的解析视图（01-architecture.md 第 3 节冻结内容）。
type RunContextView struct {
	Workspace   string   `json:"workspace"`
	Environment string   `json:"environment"`
	Domain      string   `json:"domain"`
	Sources     []string `json:"sources"`
	BatchSize   int      `json:"batch_size"`
	Entry       string   `json:"entry,omitempty"`
	TrialID     string   `json:"trial_id,omitempty"`
}

// ParseRunContext 解析运行上下文 JSON。
func ParseRunContext(raw []byte) (RunContextView, error) {
	var v RunContextView
	if err := json.Unmarshal(raw, &v); err != nil {
		return RunContextView{}, fmt.Errorf("storage: 解析运行上下文: %w", err)
	}
	return v, nil
}
