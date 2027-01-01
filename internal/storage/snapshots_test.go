package storage

import (
	"context"
	"database/sql"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// seedTarget 建立目标行，满足 snapshots/runs 的外键约束。
func seedTarget(t *testing.T, store *Store, id string) {
	t.Helper()
	err := store.Tx(context.Background(), func(tx *sql.Tx) error {
		return store.CreateTargetTx(tx, Target{
			ID: id, Endpoint: "http://umodel.test", Workspace: "ymall-test",
			Environment: "prod", Domain: "aiops",
			Revision: 1, ExecutionRevision: 1, CreatedAt: 1798473797,
		}, []byte(`{}`), []byte(`{}`), "", 1798473797)
	})
	if err != nil {
		t.Fatalf("建立目标: %v", err)
	}
}

func snapshotRow(targetID, source, id string, generation int64, current bool) SnapshotRow {
	payload, err := GzipJSON(SnapshotPayload{
		Records: map[string][]map[string]any{"devices": {{"id": 54.0}}},
	})
	if err != nil {
		panic(err)
	}
	return SnapshotRow{
		ID: id, TargetID: targetID, Source: source,
		Generation: generation, ObservedAt: 1798473797,
		Catalog: `[{"name":"owner","with_values":0}]`,
		Meta:    `{"connection_digest":"d1","counts":{"devices":1}}`,
		Payload: payload, Current: current,
	}
}

// T2 成功路径：同一事务撤销旧 current 并插入新快照。
func TestPublishSnapshotReplacesCurrent(t *testing.T) {
	store := openForTest(t)
	ctx := context.Background()
	seedTarget(t, store, "t1")
	if err := store.PublishSnapshot(ctx, snapshotRow("t1", "cmdb", "snap-1", 1, true)); err != nil {
		t.Fatalf("首次发布: %v", err)
	}
	if err := store.PublishSnapshot(ctx, snapshotRow("t1", "cmdb", "snap-2", 1, true)); err != nil {
		t.Fatalf("第二次发布: %v", err)
	}
	cur, err := store.CurrentSnapshot(ctx, "t1", "cmdb")
	if err != nil {
		t.Fatalf("读取当前快照: %v", err)
	}
	testkit.Expect(t, cur.ID, "snap-2")
	old, err := store.SnapshotByID(ctx, "t1", "snap-1")
	if err != nil {
		t.Fatalf("读取旧快照: %v", err)
	}
	testkit.Expect(t, old.Current, false) // 旧快照保留带标识查看

	// 来源隔离：log 源的 current 与 cmdb 无关。
	if err := store.PublishSnapshot(ctx, snapshotRow("t1", "log", "snap-log", 1, true)); err != nil {
		t.Fatalf("log 源发布: %v", err)
	}
	cur, err = store.CurrentSnapshot(ctx, "t1", "cmdb")
	if err != nil {
		t.Fatalf("读取 cmdb 快照: %v", err)
	}
	testkit.Expect(t, cur.ID, "snap-2")
}

// T2 失败路径：事务失败回滚后旧 current 与数据时间保持不变。
func TestPublishSnapshotRollbackKeepsOld(t *testing.T) {
	store := openForTest(t)
	ctx := context.Background()
	seedTarget(t, store, "t1")
	if err := store.PublishSnapshot(ctx, snapshotRow("t1", "cmdb", "snap-1", 1, true)); err != nil {
		t.Fatalf("首次发布: %v", err)
	}
	// 模拟采集成功但落库失败：先撤销旧 current，再插入重复主键使事务失败。
	err := store.Tx(ctx, func(tx *sql.Tx) error {
		if err := store.PublishSnapshotTx(tx, snapshotRow("t1", "cmdb", "snap-2", 2, true)); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO snapshots
			(id, target_id, source, generation, observed_at, catalog, meta, payload, current)
			VALUES ('snap-2','t1','cmdb',2,0,'{}','{}',x'00',1)`)
		return err
	})
	if err == nil {
		t.Fatal("重复主键应使事务失败")
	}
	cur, err := store.CurrentSnapshot(ctx, "t1", "cmdb")
	if err != nil {
		t.Fatalf("读取当前快照: %v", err)
	}
	testkit.Expect(t, cur.ID, "snap-1") // 旧 current 保持
	testkit.Expect(t, cur.Generation, int64(1))
	testkit.Expect(t, cur.ObservedAt, int64(1798473797))
}

// 代次推进：连接摘要未变沿用原代次，变更后 +1。
func TestNextGeneration(t *testing.T) {
	store := openForTest(t)
	ctx := context.Background()
	seedTarget(t, store, "t1")
	if g, _, err := store.NextGeneration(ctx, "t1", "cmdb", "d1"); err != nil || g != 1 {
		t.Fatalf("首次代次应为 1: %d %v", g, err)
	}
	if err := store.PublishSnapshot(ctx, snapshotRow("t1", "cmdb", "snap-1", 1, true)); err != nil {
		t.Fatalf("发布: %v", err)
	}
	if g, _, err := store.NextGeneration(ctx, "t1", "cmdb", "d1"); err != nil || g != 1 {
		t.Fatalf("摘要未变沿用代次 1: %d %v", g, err)
	}
	if g, _, err := store.NextGeneration(ctx, "t1", "cmdb", "d2"); err != nil || g != 2 {
		t.Fatalf("摘要变更后代次应为 2: %d %v", g, err)
	}
}
