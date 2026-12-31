-- V1 SQLite 空库基线。仅在迁移器确认 user_version = 0 后执行一次。
PRAGMA foreign_keys = ON;
BEGIN IMMEDIATE;
CREATE TABLE users (
 id TEXT PRIMARY KEY, login TEXT NOT NULL UNIQUE COLLATE NOCASE,
 password_hash TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('admin','designer','operator','viewer')),
 enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1)),
 version INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
) STRICT;
CREATE TABLE sessions (
 token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 csrf_hash TEXT NOT NULL, expires_at INTEGER NOT NULL, created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX sessions_by_user ON sessions(user_id);
CREATE INDEX sessions_expiry ON sessions(expires_at);

CREATE TABLE targets (
 id TEXT PRIMARY KEY, endpoint TEXT NOT NULL, workspace TEXT NOT NULL, environment TEXT NOT NULL,
 domain TEXT NOT NULL, formal INTEGER NOT NULL DEFAULT 0 CHECK(formal IN (0,1)),
 active INTEGER NOT NULL DEFAULT 0 CHECK(active IN (0,1)), locked_at INTEGER,
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
 execution_revision INTEGER NOT NULL DEFAULT 1 CHECK(execution_revision BETWEEN 1 AND revision),
 created_at INTEGER NOT NULL, UNIQUE(endpoint,workspace,environment)
) STRICT;
CREATE UNIQUE INDEX one_active_target ON targets(active) WHERE active=1;
CREATE TRIGGER target_identity BEFORE UPDATE ON targets
WHEN OLD.endpoint<>NEW.endpoint OR OLD.workspace<>NEW.workspace OR OLD.environment<>NEW.environment
 OR (OLD.locked_at IS NOT NULL AND (NEW.domain<>OLD.domain OR NEW.locked_at IS NOT OLD.locked_at))
BEGIN SELECT RAISE(ABORT,'immutable target identity'); END;

CREATE TABLE credentials (
 target_id TEXT NOT NULL REFERENCES targets(id), owner TEXT NOT NULL
 CHECK(owner IN ('umodel','cmdb','log','metric','trace','alert')),
 version INTEGER NOT NULL, key_id TEXT NOT NULL, nonce BLOB NOT NULL, ciphertext BLOB NOT NULL,
 updated_at INTEGER NOT NULL, PRIMARY KEY(target_id,owner)
) STRICT;
CREATE TABLE schedules (
 target_id TEXT PRIMARY KEY REFERENCES targets(id), enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN (0,1)),
 interval_seconds INTEGER NOT NULL DEFAULT 300 CHECK(interval_seconds>=60),
 retry_count INTEGER NOT NULL DEFAULT 0 CHECK(retry_count>=0),
 retry_delay_seconds INTEGER NOT NULL DEFAULT 60 CHECK(retry_delay_seconds>0),
 next_at INTEGER, CHECK(enabled=0 OR next_at IS NOT NULL)
) STRICT;
CREATE TABLE model_snapshots (
 id TEXT PRIMARY KEY, target_id TEXT NOT NULL REFERENCES targets(id),
 fingerprint TEXT NOT NULL, compatibility TEXT NOT NULL, document TEXT NOT NULL CHECK(json_valid(document)),
 read_at INTEGER NOT NULL, UNIQUE(target_id,id), UNIQUE(target_id,fingerprint)
) STRICT;
CREATE INDEX models_latest ON model_snapshots(target_id,read_at DESC);
CREATE TABLE model_drafts (
 id TEXT PRIMARY KEY, target_id TEXT NOT NULL REFERENCES targets(id),
 base_fingerprint TEXT NOT NULL, document TEXT NOT NULL CHECK(json_valid(document)),
 validation TEXT CHECK(json_valid(validation)), created_by TEXT NOT NULL REFERENCES users(id),
 created_at INTEGER NOT NULL, UNIQUE(target_id,id)
) STRICT;
-- 每行是一个组件的不可变版本。非模型相关配置 compatibility 取空串。
CREATE TABLE config_versions (
 target_id TEXT NOT NULL REFERENCES targets(id), revision INTEGER NOT NULL CHECK(revision>0),
 component TEXT NOT NULL CHECK(component IN ('settings','connection','selection','mapping','composition','schedule')),
 source TEXT NOT NULL DEFAULT '' CHECK(source IN ('','cmdb','log','metric','trace','alert')),
 compatibility TEXT NOT NULL DEFAULT '', body TEXT NOT NULL CHECK(json_valid(body)),
 created_by TEXT REFERENCES users(id), created_at INTEGER NOT NULL,
 CHECK((component IN ('connection','selection','mapping'))=(source<>'')),
 CHECK((component IN ('mapping','composition'))=(compatibility<>'')),
 PRIMARY KEY(target_id,component,source,compatibility,revision)
) STRICT;
CREATE INDEX config_history ON config_versions(target_id,revision DESC);
CREATE TRIGGER config_no_update BEFORE UPDATE ON config_versions
BEGIN SELECT RAISE(ABORT,'append a config version'); END;

CREATE TABLE snapshots (
 id TEXT PRIMARY KEY, target_id TEXT NOT NULL REFERENCES targets(id),
 source TEXT NOT NULL CHECK(source IN ('cmdb','log','metric','trace','alert')),
 generation INTEGER NOT NULL, observed_at INTEGER NOT NULL,
 catalog TEXT NOT NULL CHECK(json_valid(catalog)), meta TEXT NOT NULL CHECK(json_valid(meta)),
 payload BLOB NOT NULL, current INTEGER NOT NULL DEFAULT 1 CHECK(current IN (0,1)),
 UNIQUE(target_id,source,id)
) STRICT;
CREATE UNIQUE INDEX current_snapshot ON snapshots(target_id,source) WHERE current=1;
CREATE TABLE alert_events (
 target_id TEXT NOT NULL REFERENCES targets(id), generation INTEGER NOT NULL, event_id TEXT NOT NULL,
 episode_key TEXT NOT NULL, recovered INTEGER NOT NULL CHECK(recovered IN (0,1)),
 payload TEXT NOT NULL CHECK(json_valid(payload)), first_seen INTEGER NOT NULL, last_seen INTEGER NOT NULL,
 CHECK(last_seen>=first_seen), PRIMARY KEY(target_id,generation,event_id)
) STRICT;
CREATE INDEX episode ON alert_events(target_id,generation,episode_key);
CREATE INDEX events_expiry ON alert_events(target_id,last_seen);
CREATE TABLE alert_cursors (
 target_id TEXT NOT NULL REFERENCES targets(id), generation INTEGER NOT NULL,
 window_end INTEGER NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(target_id,generation)
) STRICT;

CREATE TABLE runs (
 id TEXT PRIMARY KEY, target_id TEXT NOT NULL REFERENCES targets(id),
 kind TEXT NOT NULL CHECK(kind IN ('collection','trial','sync','model_apply')),
 trigger_type TEXT NOT NULL CHECK(trigger_type IN ('manual','schedule','retry')),
 actor_id TEXT REFERENCES users(id), parent_id TEXT, trial_id TEXT,
 revision INTEGER NOT NULL, execution_revision INTEGER NOT NULL DEFAULT 1 CHECK(execution_revision BETWEEN 1 AND revision),
 compatibility TEXT, model_fingerprint TEXT, context TEXT NOT NULL CHECK(json_valid(context)),
 status TEXT NOT NULL CHECK(status IN ('queued','running','succeeded','failed','partial','unknown','skipped')),
 phase TEXT NOT NULL CHECK(phase IN ('queued','collect','convert','compose','check','write','finish')),
 write_state TEXT NOT NULL DEFAULT 'none' CHECK(write_state IN ('none','complete','partial','unknown')),
 summary TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(summary)), error_code TEXT, created_at INTEGER NOT NULL,
 started_at INTEGER, finished_at INTEGER, retry_at INTEGER, UNIQUE(target_id,id),
 CHECK((status IN ('queued','running'))=(finished_at IS NULL)),
 CHECK((status='partial')=(write_state='partial') AND (status='unknown')=(write_state='unknown')),
 CHECK((status='succeeded' AND kind IN ('sync','model_apply'))=(write_state='complete')),
 CHECK(kind IN ('sync','model_apply') OR write_state='none')
) STRICT;
CREATE UNIQUE INDEX single_job ON runs((1)) WHERE status IN ('queued','running');
CREATE INDEX runs_history ON runs(target_id,created_at DESC,id DESC);
CREATE INDEX runs_cleanup ON runs(finished_at);
CREATE TRIGGER run_frozen BEFORE UPDATE ON runs
WHEN OLD.target_id<>NEW.target_id OR OLD.revision<>NEW.revision OR OLD.context<>NEW.context
 OR OLD.execution_revision<>NEW.execution_revision OR OLD.compatibility IS NOT NEW.compatibility
 OR OLD.model_fingerprint IS NOT NEW.model_fingerprint OR OLD.kind<>NEW.kind OR OLD.actor_id IS NOT NEW.actor_id OR OLD.finished_at IS NOT NULL
BEGIN SELECT RAISE(ABORT,'immutable run'); END;
CREATE TABLE run_sources (
 run_id TEXT NOT NULL, target_id TEXT NOT NULL, source TEXT NOT NULL CHECK(source IN ('cmdb','log','metric','trace','alert')),
 snapshot_id TEXT, generation INTEGER NOT NULL, observed_at INTEGER, ok INTEGER CHECK(ok IN (0,1)),
 count INTEGER CHECK(count>=0), detail TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(detail)),
 PRIMARY KEY(run_id,source), FOREIGN KEY(target_id,run_id) REFERENCES runs(target_id,id) ON DELETE CASCADE
) STRICT;
CREATE TABLE run_steps (
 run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE, seq INTEGER NOT NULL, phase TEXT NOT NULL,
 source TEXT, started_at INTEGER NOT NULL, finished_at INTEGER, status TEXT NOT NULL,
 detail TEXT NOT NULL CHECK(json_valid(detail)), PRIMARY KEY(run_id,seq)
) STRICT;
CREATE TABLE write_batches (
 run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE, seq INTEGER NOT NULL CHECK(seq>0),
 kind TEXT NOT NULL CHECK(kind IN ('model','entities','relations')),
 state TEXT NOT NULL CHECK(state IN ('planned','sending','accepted','rejected','partial','unknown')),
 request_key TEXT NOT NULL UNIQUE, digest TEXT NOT NULL, planned INTEGER NOT NULL CHECK(planned>0),
 confirmed INTEGER NOT NULL DEFAULT 0 CHECK(confirmed BETWEEN 0 AND planned),
 error_code TEXT, sent_at INTEGER, ended_at INTEGER, PRIMARY KEY(run_id,seq),
 CHECK(state<>'accepted' OR confirmed=planned)
) STRICT;
CREATE TABLE run_outputs (
 target_id TEXT NOT NULL, run_id TEXT NOT NULL, part TEXT NOT NULL
 CHECK(part IN ('graph','lineage','diff','issues','sample')),
 digest TEXT NOT NULL, codec TEXT NOT NULL CHECK(codec IN ('json','gzip')), content BLOB NOT NULL,
 PRIMARY KEY(run_id,part), FOREIGN KEY(target_id,run_id) REFERENCES runs(target_id,id) ON DELETE CASCADE
) STRICT;
CREATE TABLE baselines (
 target_id TEXT PRIMARY KEY REFERENCES targets(id), run_id TEXT NOT NULL UNIQUE,
 FOREIGN KEY(target_id,run_id) REFERENCES runs(target_id,id)
) STRICT;
CREATE TRIGGER baseline_insert BEFORE INSERT ON baselines WHEN NOT EXISTS (
 SELECT 1 FROM runs JOIN run_outputs ON runs.id=run_outputs.run_id
 WHERE runs.id=NEW.run_id AND runs.target_id=NEW.target_id AND runs.kind='sync'
 AND runs.status='succeeded' AND runs.write_state='complete' AND run_outputs.part='graph')
BEGIN SELECT RAISE(ABORT,'incomplete baseline'); END;
CREATE TRIGGER baseline_update BEFORE UPDATE ON baselines WHEN NOT EXISTS (
 SELECT 1 FROM runs JOIN run_outputs ON runs.id=run_outputs.run_id
 WHERE runs.id=NEW.run_id AND runs.target_id=NEW.target_id AND runs.kind='sync'
 AND runs.status='succeeded' AND runs.write_state='complete' AND run_outputs.part='graph')
BEGIN SELECT RAISE(ABORT,'incomplete baseline'); END;

CREATE TRIGGER preserve_baseline_graph BEFORE DELETE ON run_outputs
WHEN OLD.part='graph' AND EXISTS(SELECT 1 FROM baselines WHERE run_id=OLD.run_id)
BEGIN SELECT RAISE(ABORT,'current baseline is protected'); END;
CREATE TRIGGER output_no_update BEFORE UPDATE ON run_outputs
BEGIN SELECT RAISE(ABORT,'immutable output'); END;
CREATE TRIGGER writable_job_only BEFORE INSERT ON write_batches
WHEN NOT EXISTS (SELECT 1 FROM runs WHERE id=NEW.run_id AND status='running'
 AND (kind='sync' OR (kind='model_apply' AND NEW.kind='model')))
BEGIN SELECT RAISE(ABORT,'not a running write job'); END;

CREATE TABLE idempotency (
 scope TEXT NOT NULL, request_key TEXT NOT NULL, body_digest TEXT NOT NULL,
 status_code INTEGER NOT NULL, response TEXT NOT NULL CHECK(json_valid(response)),
 expires_at INTEGER NOT NULL, PRIMARY KEY(scope,request_key)
) STRICT;
CREATE INDEX idem_expiry ON idempotency(expires_at);
CREATE TABLE audit_logs (
 id TEXT PRIMARY KEY, target_id TEXT REFERENCES targets(id), actor_id TEXT REFERENCES users(id),
 request_id TEXT NOT NULL, action TEXT NOT NULL, resource TEXT NOT NULL, outcome TEXT NOT NULL,
 detail TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(detail)), created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX audit_history ON audit_logs(target_id,created_at DESC,id DESC);
CREATE INDEX audit_time ON audit_logs(created_at);

-- 目标激活、调度和历史记录
CREATE TRIGGER target_deactivate AFTER UPDATE OF active ON targets
WHEN OLD.active=1 AND NEW.active=0
BEGIN UPDATE schedules SET enabled=0,next_at=NULL WHERE target_id=OLD.id; END;
CREATE TRIGGER target_switch_busy BEFORE UPDATE OF active ON targets
WHEN OLD.active<>NEW.active AND EXISTS(SELECT 1 FROM runs WHERE status IN ('queued','running'))
BEGIN SELECT RAISE(ABORT,'job in progress'); END;
CREATE TRIGGER run_target BEFORE INSERT ON runs
WHEN NEW.status IN ('queued','running') AND NOT EXISTS(
 SELECT 1 FROM targets WHERE id=NEW.target_id AND active=1 AND revision=NEW.revision
 AND execution_revision=NEW.execution_revision)
BEGIN SELECT RAISE(ABORT,'inactive or stale target'); END;
CREATE UNIQUE INDEX config_revision ON config_versions(target_id,revision,component,source);

-- 异常核查按 seq 追加，结案与原始写入事实分别保存。
CREATE TABLE run_reviews (
 target_id TEXT NOT NULL, run_id TEXT NOT NULL, seq INTEGER NOT NULL CHECK(seq>0),
 action TEXT NOT NULL CHECK(action IN ('inspect','close')),
 evidence TEXT NOT NULL CHECK(length(trim(evidence)) BETWEEN 1 AND 1000),
 followup_id TEXT, actor_id TEXT NOT NULL REFERENCES users(id), created_at INTEGER NOT NULL,
 PRIMARY KEY(run_id,seq), FOREIGN KEY(target_id,run_id) REFERENCES runs(target_id,id) ON DELETE CASCADE
) STRICT;
CREATE TRIGGER review_scope BEFORE INSERT ON run_reviews
WHEN NOT EXISTS (SELECT 1 FROM runs WHERE target_id=NEW.target_id AND id=NEW.run_id
 AND status IN ('partial','unknown'))
 OR EXISTS (SELECT 1 FROM run_reviews WHERE run_id=NEW.run_id AND action='close')
 OR NEW.seq<>(SELECT coalesce(max(seq),0)+1 FROM run_reviews WHERE run_id=NEW.run_id)
 OR (NEW.action='close' AND NEW.seq=1)
 OR (NEW.followup_id IS NOT NULL AND NOT EXISTS(
 SELECT 1 FROM runs a JOIN runs b ON a.target_id=b.target_id AND a.kind=b.kind
 WHERE a.id=NEW.run_id AND b.id=NEW.followup_id AND b.status='succeeded'
 AND b.write_state='complete' AND b.created_at>=a.finished_at))
BEGIN SELECT RAISE(ABORT,'invalid review'); END;
CREATE TRIGGER review_frozen BEFORE UPDATE ON run_reviews
BEGIN SELECT RAISE(ABORT,'append review'); END;
CREATE TRIGGER preserve_unreviewed BEFORE DELETE ON runs
WHEN OLD.status IN ('partial','unknown') AND NOT EXISTS(
 SELECT 1 FROM run_reviews WHERE run_id=OLD.id AND action='close')
BEGIN SELECT RAISE(ABORT,'pending review'); END;

-- 原始运行可过期，保留可检索的问题摘要。处置轨迹写 audit_logs。
CREATE TABLE quality_issues (
 target_id TEXT NOT NULL REFERENCES targets(id), id TEXT NOT NULL,
 source TEXT NOT NULL CHECK(source IN ('cmdb','log','metric','trace','alert','global')),
 code TEXT NOT NULL, object_key TEXT NOT NULL, path TEXT NOT NULL, message TEXT NOT NULL,
 level TEXT NOT NULL CHECK(level IN ('info','warning','error')),
 state TEXT NOT NULL DEFAULT 'open' CHECK(state IN ('open','ignored','resolved')),
 execution_revision INTEGER NOT NULL CHECK(execution_revision>0),
 first_run TEXT NOT NULL, last_run TEXT NOT NULL, occurrences INTEGER NOT NULL DEFAULT 1 CHECK(occurrences>0),
 reason TEXT, updated_at INTEGER NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK(version>0),
 CHECK(state<>'ignored' OR (level<>'error' AND length(trim(coalesce(reason,'')))>0)),
 PRIMARY KEY(target_id,id), UNIQUE(target_id,source,code,object_key,path)
) STRICT;
CREATE INDEX quality_queue ON quality_issues(target_id,state,level,updated_at DESC,id);
CREATE TRIGGER schedule_active_insert BEFORE INSERT ON schedules
WHEN NEW.enabled=1 AND NOT EXISTS(SELECT 1 FROM targets WHERE id=NEW.target_id AND active=1)
BEGIN SELECT RAISE(ABORT,'inactive schedule'); END;
CREATE TRIGGER quality_scope_insert BEFORE INSERT ON quality_issues
WHEN NOT EXISTS(SELECT 1 FROM runs WHERE target_id=NEW.target_id AND id=NEW.first_run)
 OR (NOT EXISTS(
 SELECT 1 FROM runs WHERE target_id=NEW.target_id AND id=NEW.last_run))
BEGIN SELECT RAISE(ABORT,'invalid issue reference or version'); END;
CREATE TRIGGER frozen_run_sources_insert BEFORE INSERT ON run_sources
WHEN EXISTS(SELECT 1 FROM runs WHERE id=NEW.run_id AND finished_at IS NOT NULL)
BEGIN SELECT RAISE(ABORT,'closed run'); END;
CREATE TRIGGER frozen_run_steps_insert BEFORE INSERT ON run_steps
WHEN EXISTS(SELECT 1 FROM runs WHERE id=NEW.run_id AND finished_at IS NOT NULL)
BEGIN SELECT RAISE(ABORT,'closed run'); END;
CREATE TRIGGER frozen_run_outputs_insert BEFORE INSERT ON run_outputs
WHEN EXISTS(SELECT 1 FROM runs WHERE id=NEW.run_id AND finished_at IS NOT NULL)
BEGIN SELECT RAISE(ABORT,'closed run'); END;
CREATE TRIGGER schedule_active_update BEFORE UPDATE ON schedules
WHEN NEW.enabled=1 AND NOT EXISTS(SELECT 1 FROM targets WHERE id=NEW.target_id AND active=1)
BEGIN SELECT RAISE(ABORT,'inactive schedule'); END;
CREATE TRIGGER quality_scope_update BEFORE UPDATE ON quality_issues
WHEN NEW.target_id<>OLD.target_id OR NEW.id<>OLD.id OR NEW.first_run<>OLD.first_run OR NEW.version<>OLD.version+1
 OR (NEW.last_run<>OLD.last_run AND NOT EXISTS(
 SELECT 1 FROM runs WHERE target_id=NEW.target_id AND id=NEW.last_run))
BEGIN SELECT RAISE(ABORT,'invalid issue reference or version'); END;
CREATE TRIGGER frozen_run_sources_update BEFORE UPDATE ON run_sources
WHEN NEW.run_id<>OLD.run_id OR EXISTS(SELECT 1 FROM runs WHERE id=NEW.run_id AND finished_at IS NOT NULL)
BEGIN SELECT RAISE(ABORT,'closed run'); END;
CREATE TRIGGER frozen_run_steps_update BEFORE UPDATE ON run_steps
WHEN NEW.run_id<>OLD.run_id OR EXISTS(SELECT 1 FROM runs WHERE id=NEW.run_id AND finished_at IS NOT NULL)
BEGIN SELECT RAISE(ABORT,'closed run'); END;
CREATE TRIGGER frozen_write_batches_update BEFORE UPDATE ON write_batches
WHEN NEW.run_id<>OLD.run_id OR EXISTS(SELECT 1 FROM runs WHERE id=NEW.run_id AND finished_at IS NOT NULL)
BEGIN SELECT RAISE(ABORT,'closed run'); END;
PRAGMA user_version = 1;
COMMIT;
