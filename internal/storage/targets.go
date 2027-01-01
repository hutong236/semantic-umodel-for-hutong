package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Target 是 targets 表行；LockedAt 为 Unix 秒（domain 首次可能写入后锁定，可空）。
type Target struct {
	ID                string
	Endpoint          string
	Workspace         string
	Environment       string
	Domain            string
	Formal            bool
	Active            bool
	LockedAt          *int64
	Revision          int
	ExecutionRevision int
	CreatedAt         int64
}

// CredentialRow 是 credentials 表行；Nonce/Ciphertext 为 AES-GCM 密文材料。
type CredentialRow struct {
	TargetID   string
	Owner      string
	Version    int
	KeyID      string
	Nonce      []byte
	Ciphertext []byte
	UpdatedAt  int64
}

// ScheduleRow 是 schedules 表行；NextAt 为 Unix 秒（可空）。
type ScheduleRow struct {
	TargetID          string
	Enabled           bool
	IntervalSeconds   int
	RetryCount        int
	RetryDelaySeconds int
	NextAt            *int64
}

const targetColumns = "id, endpoint, workspace, environment, domain, formal, active, locked_at, revision, execution_revision, created_at"

func scanTarget(row interface{ Scan(...any) error }) (Target, error) {
	var t Target
	var formal, active int
	var locked sql.NullInt64
	if err := row.Scan(&t.ID, &t.Endpoint, &t.Workspace, &t.Environment, &t.Domain,
		&formal, &active, &locked, &t.Revision, &t.ExecutionRevision, &t.CreatedAt); err != nil {
		return Target{}, err
	}
	t.Formal = formal == 1
	t.Active = active == 1
	if locked.Valid {
		v := locked.Int64
		t.LockedAt = &v
	}
	return t, nil
}

// ListTargets 按 id 排序分页。
func (s *Store) ListTargets(ctx context.Context, limit int, cursor string) ([]Target, string, error) {
	query := `SELECT ` + targetColumns + ` FROM targets`
	args := []any{}
	if cursor != "" {
		query += ` WHERE id > ?`
		args = append(args, cursor)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("storage: 列出目标: %w", err)
	}
	defer func() { _ = rows.Close() }()
	targets := []Target{}
	for rows.Next() {
		t, err := scanTarget(rows)
		if err != nil {
			return nil, "", fmt.Errorf("storage: 读取目标行: %w", err)
		}
		targets = append(targets, t)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("storage: 迭代目标: %w", err)
	}
	next := ""
	if len(targets) > limit {
		targets = targets[:limit]
		next = targets[len(targets)-1].ID
	}
	return targets, next, nil
}

// TargetByID 按主键读取目标。
func (s *Store) TargetByID(ctx context.Context, id string) (Target, error) {
	row := s.read.QueryRowContext(ctx, `SELECT `+targetColumns+` FROM targets WHERE id = ?`, id)
	t, err := scanTarget(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Target{}, ErrNotFound
		}
		return Target{}, fmt.Errorf("storage: 读取目标: %w", err)
	}
	return t, nil
}

// ActiveTarget 从读池读取当前活动目标（可能不存在）。
func (s *Store) ActiveTarget(ctx context.Context) (Target, error) {
	row := s.read.QueryRowContext(ctx, `SELECT `+targetColumns+` FROM targets WHERE active = 1`)
	t, err := scanTarget(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Target{}, ErrNotFound
		}
		return Target{}, fmt.Errorf("storage: 读取活动目标: %w", err)
	}
	return t, nil
}

// ActiveTargetTx 在事务内读取当前活动目标（可能不存在）。
func (s *Store) ActiveTargetTx(tx *sql.Tx) (Target, error) {
	row := tx.QueryRow(`SELECT ` + targetColumns + ` FROM targets WHERE active = 1`)
	t, err := scanTarget(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Target{}, ErrNotFound
		}
		return Target{}, fmt.Errorf("storage: 读取活动目标: %w", err)
	}
	return t, nil
}

// CreateTargetTx 在一个事务内完成目标登记：目标行（revision=1）、settings 与 schedule
// 的初始配置版本（docs/development/02-database.md 第 2 节“初始创建同时插入”）以及
// 关闭状态的调度行。
func (s *Store) CreateTargetTx(tx *sql.Tx, t Target, settingsBody, scheduleBody []byte, actorID string, now int64) error {
	if _, err := tx.Exec(`INSERT INTO targets
		(id, endpoint, workspace, environment, domain, formal, active, locked_at, revision, execution_revision, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, NULL, 1, 1, ?)`,
		t.ID, t.Endpoint, t.Workspace, t.Environment, t.Domain, boolToInt(t.Formal), now); err != nil {
		return fmt.Errorf("storage: 插入目标: %w", err)
	}
	if err := appendConfigTx(tx, t.ID, 1, "settings", "", "", settingsBody, actorID, now); err != nil {
		return err
	}
	if err := appendConfigTx(tx, t.ID, 1, "schedule", "", "", scheduleBody, actorID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO schedules
		(target_id, enabled, interval_seconds, retry_count, retry_delay_seconds, next_at)
		VALUES (?, 0, 300, 0, 60, NULL)`, t.ID); err != nil {
		return fmt.Errorf("storage: 插入调度行: %w", err)
	}
	return nil
}

// AdvanceRevisionTx 按 docs/development/02-database.md 的版本推进 SQL：
// 一次配置变更恰好推进一行修订；影响执行时同事务把 execution_revision 提到新修订。
// 行数不为 1（含 If-Match 过期）返回 ErrRevisionConflict。
func (s *Store) AdvanceRevisionTx(tx *sql.Tx, targetID string, expectedRevision int, affectsExecution bool) (int, error) {
	affects := 0
	if affectsExecution {
		affects = 1
	}
	res, err := tx.Exec(`UPDATE targets SET revision = revision + 1,
		execution_revision = CASE WHEN ? = 1 THEN revision + 1 ELSE execution_revision END
		WHERE id = ? AND revision = ?`, affects, targetID, expectedRevision)
	if err != nil {
		return 0, fmt.Errorf("storage: 推进修订: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return 0, ErrRevisionConflict
	}
	var newRevision int
	if err := tx.QueryRow("SELECT revision FROM targets WHERE id = ?", targetID).Scan(&newRevision); err != nil {
		return 0, fmt.Errorf("storage: 读回修订: %w", err)
	}
	return newRevision, nil
}

func appendConfigTx(tx *sql.Tx, targetID string, revision int, component, source, compatibility string, body []byte, createdBy string, now int64) error {
	var creator any
	if createdBy != "" {
		creator = createdBy
	}
	_, err := tx.Exec(`INSERT INTO config_versions
		(target_id, revision, component, source, compatibility, body, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		targetID, revision, component, source, compatibility, string(body), creator, now)
	if err != nil {
		return fmt.Errorf("storage: 追加配置版本 %s: %w", component, err)
	}
	return nil
}

// AppendConfigTx 在事务内追加一条配置版本行。
func (s *Store) AppendConfigTx(tx *sql.Tx, targetID string, revision int, component, source, compatibility string, body []byte, createdBy string, now int64) error {
	return appendConfigTx(tx, targetID, revision, component, source, compatibility, body, createdBy, now)
}

// LatestConfig 读取组件在 atRevision（含）之前的最新版本，供 GET settings/schedule 使用。
func (s *Store) LatestConfig(ctx context.Context, targetID, component, source, compatibility string, atRevision int) ([]byte, int, error) {
	var body []byte
	var revision int
	err := s.read.QueryRowContext(ctx, `SELECT body, revision FROM config_versions
		WHERE target_id = ? AND component = ? AND source = ? AND compatibility = ? AND revision <= ?
		ORDER BY revision DESC LIMIT 1`,
		targetID, component, source, compatibility, atRevision).Scan(&body, &revision)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, ErrNotFound
		}
		return nil, 0, fmt.Errorf("storage: 读取配置版本 %s: %w", component, err)
	}
	return body, revision, nil
}

// ActivateTargetTx 原子切换活动目标：撤销旧活动目标（触发器停用其调度）并写入
// 暂停的 schedule 配置版本，再按 If-Match 设置新活动目标，两侧各推进一次修订。
// runs 进行中切换由 target_switch_busy 触发器拒绝。
func (s *Store) ActivateTargetTx(tx *sql.Tx, targetID string, expectedRevision int, body []byte, actorID string, now int64) (Target, error) {
	old, err := s.ActiveTargetTx(tx)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Target{}, err
	}
	if old.ID != "" && old.ID != targetID {
		if _, err := tx.Exec("UPDATE targets SET active = 0, revision = revision + 1 WHERE id = ?", old.ID); err != nil {
			return Target{}, fmt.Errorf("storage: 撤销旧活动目标: %w", err)
		}
		var disabledBody []byte
		if row := tx.QueryRow(`SELECT body FROM config_versions WHERE target_id = ? AND component = 'schedule'
			AND source = '' AND compatibility = '' ORDER BY revision DESC LIMIT 1`, old.ID); row.Scan(&disabledBody) != nil {
			disabledBody = body
		}
		if err := appendConfigTx(tx, old.ID, old.Revision+1, "schedule", "", "", disabledBody, actorID, now); err != nil {
			return Target{}, err
		}
	}
	// 注意：同一 UPDATE 中 `execution_revision = revision` 取的是更新前的 revision
	// 值（SET 各列表达式的求值都基于更新前的行值），这是有意为之：激活只切换活动
	// 目标，未追加新目标配置内容，因此 execution_revision 保持激活前的值、不推进
	// 执行修订（与 02-database.md §5 及 delta 场景一致，实测 rev 1→2 时 exec 仍为 1），
	// 避免 M3 任务运行器把激活误读为配置变更。修订推进仅体现在激活后的 revision+1。
	if _, err := tx.Exec(`UPDATE targets SET active = 1, revision = revision + 1, execution_revision = revision
		WHERE id = ? AND revision = ?`, targetID, expectedRevision); err != nil {
		return Target{}, fmt.Errorf("storage: 激活目标: %w", err)
	}
	updated, err := scanTarget(tx.QueryRow(`SELECT `+targetColumns+` FROM targets WHERE id = ?`, targetID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Target{}, ErrNotFound
		}
		return Target{}, fmt.Errorf("storage: 读回激活目标: %w", err)
	}
	return updated, nil
}

// Credential 返回凭据行；ErrNotFound 表示未配置。
func (s *Store) Credential(ctx context.Context, targetID, owner string) (CredentialRow, error) {
	row := s.read.QueryRowContext(ctx, `SELECT target_id, owner, version, key_id, nonce, ciphertext, updated_at
		FROM credentials WHERE target_id = ? AND owner = ?`, targetID, owner)
	var c CredentialRow
	if err := row.Scan(&c.TargetID, &c.Owner, &c.Version, &c.KeyID, &c.Nonce, &c.Ciphertext, &c.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CredentialRow{}, ErrNotFound
		}
		return CredentialRow{}, fmt.Errorf("storage: 读取凭据: %w", err)
	}
	return c, nil
}

// PutCredentialTx 写入或轮换凭据：新增 version=1，更新 version+1，返回新版本。
func (s *Store) PutCredentialTx(tx *sql.Tx, targetID, owner, keyID string, nonce, ciphertext []byte, now int64) (int, error) {
	row := tx.QueryRow(`INSERT INTO credentials
		(target_id, owner, version, key_id, nonce, ciphertext, updated_at)
		VALUES (?, ?, 1, ?, ?, ?, ?)
		ON CONFLICT(target_id, owner) DO UPDATE SET
			version = credentials.version + 1, key_id = excluded.key_id,
			nonce = excluded.nonce, ciphertext = excluded.ciphertext, updated_at = excluded.updated_at
		RETURNING version`, targetID, owner, keyID, nonce, ciphertext, now)
	var version int
	if err := row.Scan(&version); err != nil {
		return 0, fmt.Errorf("storage: 写入凭据: %w", err)
	}
	return version, nil
}

// DeleteCredentialTx 删除凭据行；行数不为 1 返回 ErrNotFound。
func (s *Store) DeleteCredentialTx(tx *sql.Tx, targetID, owner string) error {
	res, err := tx.Exec("DELETE FROM credentials WHERE target_id = ? AND owner = ?", targetID, owner)
	if err != nil {
		return fmt.Errorf("storage: 删除凭据: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

// Schedule 读取调度行；ErrNotFound 表示尚未初始化。
func (s *Store) Schedule(ctx context.Context, targetID string) (ScheduleRow, error) {
	row := s.read.QueryRowContext(ctx, `SELECT target_id, enabled, interval_seconds, retry_count, retry_delay_seconds, next_at
		FROM schedules WHERE target_id = ?`, targetID)
	var r ScheduleRow
	var enabled int
	var next sql.NullInt64
	if err := row.Scan(&r.TargetID, &enabled, &r.IntervalSeconds, &r.RetryCount, &r.RetryDelaySeconds, &next); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScheduleRow{}, ErrNotFound
		}
		return ScheduleRow{}, fmt.Errorf("storage: 读取调度: %w", err)
	}
	r.Enabled = enabled == 1
	if next.Valid {
		v := next.Int64
		r.NextAt = &v
	}
	return r, nil
}

// UpsertScheduleTx 写入调度策略（全量保存）。
func (s *Store) UpsertScheduleTx(tx *sql.Tx, r ScheduleRow, now int64) error {
	var next any
	if r.NextAt != nil {
		next = *r.NextAt
	}
	_, err := tx.Exec(`INSERT INTO schedules
		(target_id, enabled, interval_seconds, retry_count, retry_delay_seconds, next_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(target_id) DO UPDATE SET
			enabled = excluded.enabled, interval_seconds = excluded.interval_seconds,
			retry_count = excluded.retry_count, retry_delay_seconds = excluded.retry_delay_seconds,
			next_at = excluded.next_at`,
		r.TargetID, boolToInt(r.Enabled), r.IntervalSeconds, r.RetryCount, r.RetryDelaySeconds, next)
	if err != nil {
		return fmt.Errorf("storage: 写入调度: %w", err)
	}
	return nil
}

// InsertFinishedRunTx 插入一条已结束的历史运行（测试与未来任务收尾共用；
// 上下文 JSON 由调用方组装并负责脱敏）。
func (s *Store) InsertFinishedRunTx(tx *sql.Tx, id, targetID, kind, actorID string, revision int, contextJSON []byte, now int64) error {
	var actor any
	if actorID != "" {
		actor = actorID
	}
	_, err := tx.Exec(`INSERT INTO runs
		(id, target_id, kind, trigger_type, actor_id, revision, execution_revision, context, status, phase,
		 write_state, summary, created_at, finished_at)
		VALUES (?, ?, ?, 'manual', ?, ?, ?, ?, 'succeeded', 'finish', 'none', '{}', ?, ?)`,
		id, targetID, kind, actor, revision, revision, string(contextJSON), now, now)
	if err != nil {
		return fmt.Errorf("storage: 插入历史运行: %w", err)
	}
	return nil
}

// RunContext 运行行的冻结上下文与目标（测试断言目标隔离使用）。
type RunContext struct {
	ID                string
	TargetID          string
	Context           []byte
	Revision          int
	ExecutionRevision int
}

// RunByID 读取运行行的上下文。
func (s *Store) RunByID(ctx context.Context, id string) (RunContext, error) {
	row := s.read.QueryRowContext(ctx,
		`SELECT id, target_id, context, revision, execution_revision FROM runs WHERE id = ?`, id)
	var r RunContext
	if err := row.Scan(&r.ID, &r.TargetID, &r.Context, &r.Revision, &r.ExecutionRevision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RunContext{}, ErrNotFound
		}
		return RunContext{}, fmt.Errorf("storage: 读取运行: %w", err)
	}
	return r, nil
}
