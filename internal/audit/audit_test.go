package audit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage/storagetest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

func baseAt() time.Time { return time.Unix(1_800_000_000, 0).UTC() }

func newRecorder(t *testing.T) (*Recorder, *storage.Store) {
	t.Helper()
	store := storagetest.MustOpen(t, "audit.db")
	return NewRecorder(store, func() time.Time { return baseAt() }), store
}

// seedRefs 插入被审计引用的用户与目标行（audit_logs 外键指向真实主键）。
func seedRefs(t *testing.T, store *storage.Store, targetID, userID string) {
	t.Helper()
	ctx := context.Background()
	if userID != "" {
		if _, err := store.Write().ExecContext(ctx, `INSERT INTO users
			(id, login, password_hash, role, enabled, version, created_at, updated_at)
			VALUES (?, ?, 'hash', 'viewer', 1, 1, ?, ?)`, userID, userID, baseAt().Unix(), baseAt().Unix()); err != nil {
			t.Fatalf("插入用户 %s: %v", userID, err)
		}
	}
	if targetID != "" {
		if _, err := store.Write().ExecContext(ctx, `INSERT INTO targets
			(id, endpoint, workspace, environment, domain, formal, active, revision, execution_revision, created_at)
			VALUES (?, 'http://umodel.test', ?, 'prod', 'aiops', 0, 0, 1, 1, ?)`,
			targetID, targetID, baseAt().Unix()); err != nil {
			t.Fatalf("插入目标 %s: %v", targetID, err)
		}
	}
}

func TestRecordWritesSanitizedEntry(t *testing.T) {
	r, store := newRecorder(t)
	seedRefs(t, store, "t1", "u1")
	ctx := context.Background()
	err := r.Record(ctx, Entry{
		ActorID:   "u1",
		RequestID: "req-1",
		Action:    ActionCredentialSave,
		Resource:  "/api/v1/targets/t1/credentials/umodel",
		Outcome:   OutcomeSuccess,
		Detail: map[string]any{
			"target_id": "t1",
			"owner":     "umodel",
			"version":   2,
			"password":  "super-secret",
			"token":     "tok-123",
			"nested":    map[string]any{"authorization": "Bearer abc", "count": 3},
			"cookie":    "umodel_session=leak",
		},
	})
	if err != nil {
		t.Fatalf("写审计: %v", err)
	}
	items, _, err := r.Query(ctx, Filter{Limit: 10})
	if err != nil {
		t.Fatalf("查审计: %v", err)
	}
	testkit.Expect(t, len(items), 1)
	row := items[0]
	testkit.Expect(t, row.Action, ActionCredentialSave)
	testkit.Expect(t, row.Outcome, OutcomeSuccess)
	// 脱敏后不含任何秘密原文。
	raw, err := json.Marshal(row.Detail)
	if err != nil {
		t.Fatalf("序列化 detail: %v", err)
	}
	for _, leak := range []string{"super-secret", "tok-123", "Bearer abc", "umodel_session=leak"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("审计 detail 泄漏 %q: %s", leak, raw)
		}
	}
	// 非敏感字段保留。
	var detail map[string]any
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatalf("解析 detail: %v", err)
	}
	testkit.Expect(t, detail["target_id"], "t1")
	testkit.Expect(t, detail["version"], float64(2))
	nested := detail["nested"].(map[string]any)
	testkit.Expect(t, nested["count"], float64(3))
	testkit.Expect(t, nested["authorization"], redactedPlaceholder)
	testkit.Expect(t, detail["password"], redactedPlaceholder)
}

func TestRecordSystemEventAllowsEmptyActor(t *testing.T) {
	r, _ := newRecorder(t)
	err := r.Record(context.Background(), Entry{
		RequestID: "req-2",
		Action:    "startup.migrate",
		Resource:  "database",
		Outcome:   OutcomeSuccess,
	})
	if err != nil {
		t.Fatalf("系统事件审计: %v", err)
	}
}

func TestQueryPaginationOrderAndCursor(t *testing.T) {
	r, store := newRecorder(t)
	seedRefs(t, store, "", "u1")
	ctx := context.Background()
	// 25 条递增时间记录。
	for i := range 25 {
		at := baseAt().Add(time.Duration(i) * time.Second)
		r.now = func() time.Time { return at }
		if err := r.Record(ctx, Entry{
			ActorID: "u1", RequestID: "req", Action: "user.create", Resource: "/users",
			Outcome: OutcomeSuccess,
		}); err != nil {
			t.Fatalf("写入第 %d 条: %v", i, err)
		}
	}
	r.now = func() time.Time { return baseAt() }

	seen := []int64{}
	cursor := ""
	page := 0
	for {
		items, next, err := r.Query(ctx, Filter{Limit: 10, Cursor: cursor})
		if err != nil {
			t.Fatalf("第 %d 页查询: %v", page, err)
		}
		page++
		if len(items) == 0 && next == "" {
			break
		}
		for _, item := range items {
			seen = append(seen, item.CreatedAt)
		}
		if next == "" {
			break
		}
		cursor = next
	}
	// 时间倒序、无重复、不遗漏。
	testkit.Expect(t, len(seen), 25)
	for i := 1; i < len(seen); i++ {
		if seen[i-1] <= seen[i] {
			t.Fatalf("分页顺序不是严格倒序: %v", seen)
		}
	}
}

func TestQueryFilters(t *testing.T) {
	r, store := newRecorder(t)
	seedRefs(t, store, "t1", "u1")
	seedRefs(t, store, "t2", "u2")
	ctx := context.Background()
	base := baseAt().Unix()
	write := func(target, actor, action string, offset int64) {
		at := baseAt().Add(time.Duration(offset) * time.Second)
		r.now = func() time.Time { return at }
		e := Entry{ActorID: actor, RequestID: "req", Action: action, Resource: "/x", Outcome: OutcomeSuccess}
		if target != "" {
			e.TargetID = target
		}
		if err := r.Record(ctx, e); err != nil {
			t.Fatalf("写审计: %v", err)
		}
	}
	write("t1", "u1", "target.create", 0)
	write("t1", "u2", "target.activate", 10)
	write("t2", "u1", "target.create", 20)
	write("t2", "u2", "settings.save", 30)
	r.now = func() time.Time { return baseAt() }

	items, _, err := r.Query(ctx, Filter{Limit: 50, Action: "target.create"})
	if err != nil {
		t.Fatalf("按 action 过滤: %v", err)
	}
	testkit.Expect(t, len(items), 2)
	items, _, err = r.Query(ctx, Filter{Limit: 50, ActorID: "u2"})
	if err != nil {
		t.Fatalf("按 actor 过滤: %v", err)
	}
	testkit.Expect(t, len(items), 2)
	items, _, err = r.Query(ctx, Filter{Limit: 50, TargetID: "t2"})
	if err != nil {
		t.Fatalf("按 target 过滤: %v", err)
	}
	testkit.Expect(t, len(items), 2)
	// from 闭、to 开。
	items, _, err = r.Query(ctx, Filter{Limit: 50, From: &[]int64{base + 10}[0], To: &[]int64{base + 30}[0]})
	if err != nil {
		t.Fatalf("按时间过滤: %v", err)
	}
	testkit.Expect(t, len(items), 2) // offset 10 与 20，不含 0 与 30
	testkit.Expect(t, items[0].CreatedAt, base+20)
	testkit.Expect(t, items[1].CreatedAt, base+10)
}

func TestRedactText(t *testing.T) {
	cases := [][2]string{
		{"Authorization: Bearer abc.def", "Authorization: [redacted]"},
		{"cookie: umodel_session=xyz", "cookie: [redacted]"},
		{"password=hunter2", "password=[redacted]"},
		{"https://user:pw@host/path", "[redacted]"},
		{"普通日志文本", "普通日志文本"},
	}
	for _, c := range cases {
		if got := RedactText(c[0]); got != c[1] {
			t.Fatalf("RedactText(%q) = %q，期望 %q", c[0], got, c[1])
		}
	}
}
