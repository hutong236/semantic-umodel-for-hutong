// runs_recover_test.go：孤儿任务启动恢复（AbortActiveRuns）的单测——queued/running
// 写入终态（sync→unknown、collection/trial→failed）、中断步骤记录、不再有活动任务。
package storage

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

func presetActiveRun(t *testing.T, s *Store, run RunRow) {
	t.Helper()
	err := s.Tx(context.Background(), func(tx *sql.Tx) error {
		if err := s.CreateTargetTx(tx, Target{
			ID: run.TargetID, Endpoint: "http://umodel.test", Workspace: "ymall-test",
			Environment: "prod", Domain: "aiops", Revision: 1, ExecutionRevision: 1,
			CreatedAt: time.Now().Unix(),
		}, []byte(`{"domain":"aiops"}`), []byte(`{"enabled":false}`), "", time.Now().Unix()); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE targets SET active=1 WHERE id=?`, run.TargetID)
		return err
	})
	// 目标已存在时忽略（多运行共用目标）。
	if err != nil && !strings.Contains(err.Error(), "TARGET_EXISTS") &&
		!strings.Contains(err.Error(), "UNIQUE constraint failed: targets.endpoint") {
		t.Fatalf("建立目标: %v", err)
	}
	if err := s.Tx(context.Background(), func(tx *sql.Tx) error {
		return s.InsertRunTx(tx, run, nil)
	}); err != nil {
		t.Fatalf("预置运行 %s: %v", run.ID, err)
	}
}

// TestAbortActiveRunsMarksTerminalByKind：single_job 唯一索引下至多一个活动任务，
// 按种类分两个库验证终态映射——sync（可能有远端写入）→ unknown/unknown，
// trial（零远端写）→ failed/none。
func TestAbortActiveRunsMarksTerminalByKind(t *testing.T) {
	ctxBody := `{"workspace":"ymall-test","environment":"prod","domain":"aiops","sources":["cmdb"],"batch_size":100}`
	cases := []struct {
		name       string
		kind       string
		wantStatus string
		wantState  string
	}{
		{"syncRunningToUnknown", "sync", "unknown", "unknown"},
		{"trialQueuedToFailed", "trial", "failed", "none"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openForTest(t)
			ctx := context.Background()
			now := time.Now().Unix()
			presetActiveRun(t, s, RunRow{ID: "r-" + tc.kind, TargetID: "t-r", Kind: tc.kind, TriggerType: "manual",
				Revision: 1, ExecutionRevision: 1, Context: ctxBody,
				Status: "running", Phase: "collect", WriteState: "none", Summary: "{}", CreatedAt: now})

			aborted, err := s.AbortActiveRuns(ctx, "RESTART_INTERRUPTED", "进程重启中断", now+1)
			if err != nil {
				t.Fatalf("启动恢复: %v", err)
			}
			testkit.Expect(t, len(aborted), 1)

			run, err := s.RunByID(ctx, "t-r", "r-"+tc.kind)
			if err != nil {
				t.Fatalf("读取运行: %v", err)
			}
			testkit.Expect(t, [2]string{run.Status, run.WriteState}, [2]string{tc.wantStatus, tc.wantState})
			testkit.Expect(t, run.ErrorCode, "RESTART_INTERRUPTED")
			if run.FinishedAt == nil {
				t.Fatalf("运行应有 finished_at")
			}

			// 中断步骤：一条 failed 步骤，detail 记录原因。
			steps, err := s.RunStepList(ctx, "r-"+tc.kind)
			if err != nil {
				t.Fatalf("读取步骤: %v", err)
			}
			testkit.Expect(t, len(steps), 1)
			testkit.Expect(t, steps[0].Status, "failed")
			if !strings.Contains(steps[0].Detail, "进程重启中断") {
				t.Fatalf("中断步骤应记录原因: %s", steps[0].Detail)
			}

			// 活动任务清空（single_job 索引释放，受理不再 JOB_BUSY）。
			if _, err := s.ActiveRun(ctx); err == nil {
				t.Fatal("恢复后不应有活动任务")
			}
		})
	}
}
