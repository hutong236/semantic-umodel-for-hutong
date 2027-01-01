package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// settingsInput 是合法 settings 载荷。
func validSettings(domain string) settingsDTO {
	return settingsDTO{
		Domain:               domain,
		Formal:               false,
		BatchSize:            100,
		HistoryRetentionDays: 90,
		EnabledSources:       []string{"cmdb"},
		UmodelAuth:           "none",
		UmodelTimeoutSeconds: 20,
		UmodelRetries:        3,
	}
}

func etagOf(revision int) string { return "\"" + strconv.Itoa(revision) + "\"" }

func strPtr(s string) *string { return &s }

// TestTargetAuthorizationAndRevision 是 M1 的 TDD 首断言组（计划文档 M1 第 2 条）：
// viewer 激活 403、过期 If-Match 412、切换后旧目标历史 workspace 不变。
func TestTargetAuthorizationAndRevision(t *testing.T) {
	h := newHarness(t)
	admin := h.loginAdmin()
	viewer := h.loginViewer()
	ctx := context.Background()

	// 登记 ymall-test 目标并激活。
	targetA, etagA, _ := h.createTarget(admin, "ymall-test", "prod", false)
	activateA := h.activate(admin, targetA, etagA)
	etagA = activateA.Header.Get("ETag")
	testkit.Expect(t, etagA, etagOf(2)) // 激活推进修订

	// AC7：viewer 调用 activate 必须 403，活动目标不变。
	viewerActivate := h.request("POST", "/api/v1/targets/"+targetA+"/activate",
		viewer.token, viewer.csrf, etagA, ActivateTargetInput{ConfirmWorkspace: "ymall-test"})
	testkit.Expect(t, viewerActivate.Code, 403)
	active, err := h.store.TargetByID(ctx, targetA)
	if err != nil {
		t.Fatalf("读取目标: %v", err)
	}
	testkit.Expect(t, active.Active, true)

	// AC10：过期 If-Match 保存 settings 必须 412，配置与修订不变。
	staleUpdate := h.request("PUT", "/api/v1/targets/"+targetA+"/settings",
		admin.token, admin.csrf, etagOf(1), validSettings("aiops"))
	testkit.Expect(t, staleUpdate.Code, 412)
	testkit.Expect(t, staleUpdate.str("code"), "REVISION_MISMATCH")

	// M1 携带项（Gate A 第 4 节 ⑤）：非 admin 角色保存 settings 必须 403，
	// 修订与配置不变（settings PUT 属管理员，权限矩阵见 03-api.md 第 2 节）。
	viewerSettings := h.request("PUT", "/api/v1/targets/"+targetA+"/settings",
		viewer.token, viewer.csrf, etagA, validSettings("aiops"))
	testkit.Expect(t, viewerSettings.Code, 403)
	testkit.Expect(t, viewerSettings.str("code"), "FORBIDDEN")
	targetAfterForbidden, err := h.store.TargetByID(ctx, targetA)
	if err != nil {
		t.Fatalf("读取目标: %v", err)
	}
	testkit.Expect(t, targetAfterForbidden.Revision, 2)

	// 缺失 If-Match 必须 428。
	missingIfMatch := h.request("PUT", "/api/v1/targets/"+targetA+"/settings",
		admin.token, admin.csrf, "", validSettings("aiops"))
	testkit.Expect(t, missingIfMatch.Code, 428)
	testkit.Expect(t, missingIfMatch.str("code"), "REVISION_REQUIRED")

	// 正确保存：修订推进到 3，config_versions 追加 settings 行。
	goodUpdate := h.request("PUT", "/api/v1/targets/"+targetA+"/settings",
		admin.token, admin.csrf, etagA, validSettings("aiops"))
	testkit.Expect(t, goodUpdate.Code, 200)
	testkit.Expect(t, goodUpdate.num("revision"), 3)
	etagA = goodUpdate.Header.Get("ETag")
	testkit.Expect(t, etagA, etagOf(3))

	// AC11：A 上插入历史运行，切换到 B 后旧运行的 context.workspace 不变。
	runContext, _ := json.Marshal(map[string]any{
		"workspace": "ymall-test", "environment": "prod", "domain": "aiops",
	})
	err = h.store.Tx(ctx, func(tx *sql.Tx) error {
		return h.store.InsertFinishedRunTx(tx, "run-old", targetA, "collection", "u-admin", 2, runContext, h.now.Unix())
	})
	if err != nil {
		t.Fatalf("插入历史运行: %v", err)
	}
	targetB, etagB, _ := h.createTarget(admin, "ymall", "prod", true)
	h.activate(admin, targetB, etagB)

	oldRun, err := h.store.RunByID(ctx, targetA, "run-old")
	if err != nil {
		t.Fatalf("读取旧运行: %v", err)
	}
	var frozen struct {
		Workspace string `json:"workspace"`
	}
	if err := json.Unmarshal([]byte(oldRun.Context), &frozen); err != nil {
		t.Fatalf("解析运行上下文: %v", err)
	}
	testkit.Expect(t, frozen.Workspace, "ymall-test")

	// 目标隔离：A 不再活动、调度被停用；B 活动。
	targetAfter, _ := h.store.TargetByID(ctx, targetA)
	testkit.Expect(t, targetAfter.Active, false)
	testkit.Expect(t, targetAfter.Revision, 4) // A: 1 登记 → 2 激活 → 3 settings → 4 被切换
	targetBAfter, _ := h.store.TargetByID(ctx, targetB)
	testkit.Expect(t, targetBAfter.Active, true)
	testkit.Expect(t, targetBAfter.Revision, 2)
	schedule, err := h.store.Schedule(ctx, targetA)
	if err != nil {
		t.Fatalf("读取调度: %v", err)
	}
	testkit.Expect(t, schedule.Enabled, false)

	// 非活动目标启用调度被拒。
	scheduleOn := h.request("PUT", "/api/v1/targets/"+targetA+"/schedule",
		admin.token, admin.csrf, etagOf(targetAfter.Revision),
		scheduleDTO{Enabled: true, SyncIntervalSeconds: 300, SyncRetryCount: 0, SyncRetryDelaySeconds: 60})
	testkit.Expect(t, scheduleOn.Code, 409)
	testkit.Expect(t, scheduleOn.str("code"), "TARGET_INACTIVE")

	// 非活动目标插入 queued/running 任务被 run_target 触发器拒绝。
	queuedContext, _ := json.Marshal(map[string]any{"workspace": "ymall-test", "environment": "prod"})
	err = h.store.Tx(ctx, func(tx *sql.Tx) error {
		return h.store.InsertFinishedRunTx(tx, "run-queued", targetA, "collection", "u-admin", targetAfter.Revision, queuedContext, h.now.Unix())
	})
	if err != nil {
		t.Fatalf("已结束运行插入（对照，应成功）: %v", err)
	}
	_, err = h.store.Write().Exec(`INSERT INTO runs
		(id, target_id, kind, trigger_type, actor_id, revision, execution_revision, context, status, phase,
		 write_state, summary, created_at)
		VALUES ('run-active', ?, 'collection', 'manual', NULL, ?, ?, ?, 'queued', 'queued', 'none', '{}', ?)`,
		targetA, targetAfter.Revision, targetAfter.Revision, string(queuedContext), h.now.Unix())
	if err == nil {
		t.Fatalf("非活动目标插入 queued 任务应被 run_target 触发器拒绝")
	}
	if !strings.Contains(err.Error(), "inactive or stale target") {
		t.Fatalf("触发器错误信息不符: %v", err)
	}
	// 活动目标上修订不符的 queued 任务同样被拒（冻结修订）。
	_, err = h.store.Write().Exec(`INSERT INTO runs
		(id, target_id, kind, trigger_type, actor_id, revision, execution_revision, context, status, phase,
		 write_state, summary, created_at)
		VALUES ('run-stale', ?, 'collection', 'manual', NULL, 1, 1, ?, 'queued', 'queued', 'none', '{}', ?)`,
		targetB, string(queuedContext), h.now.Unix())
	if err == nil {
		t.Fatalf("修订不符的 queued 任务应被 run_target 触发器拒绝")
	}
}

// TestTargetRegistration 覆盖登记校验与三元组唯一。
func TestTargetRegistration(t *testing.T) {
	h := newHarness(t)
	admin := h.loginAdmin()
	ctx := context.Background()

	target, etag, resp := h.createTarget(admin, "ymall-test", "prod", false)
	testkit.Expect(t, etag, etagOf(1))
	testkit.Expect(t, resp.num("revision"), 1)
	testkit.Expect(t, resp.boolField("active"), false)

	duplicate := h.request("POST", "/api/v1/targets", admin.token, admin.csrf, "", TargetCreateInput{
		Endpoint: "http://umodel.test", Workspace: "ymall-test", Environment: "prod",
		Domain: "aiops", Formal: false,
	})
	testkit.Expect(t, duplicate.Code, 409)
	testkit.Expect(t, duplicate.str("code"), "TARGET_EXISTS")

	missingWorkspace := h.request("POST", "/api/v1/targets", admin.token, admin.csrf, "", TargetCreateInput{
		Endpoint: "http://umodel.test", Environment: "prod", Domain: "aiops", Formal: false,
	})
	testkit.Expect(t, missingWorkspace.Code, 422)
	testkit.Expect(t, missingWorkspace.str("code"), "REQUIRED_FIELD")

	badEndpoint := h.request("POST", "/api/v1/targets", admin.token, admin.csrf, "", TargetCreateInput{
		Endpoint: "ftp://x", Workspace: "w", Environment: "prod", Domain: "aiops", Formal: false,
	})
	testkit.Expect(t, badEndpoint.Code, 422)

	// 初始 settings/schedule 配置版本存在，GET 返回默认值与 ETag。
	settings := h.request("GET", "/api/v1/targets/"+target+"/settings", admin.token, "", "", nil)
	testkit.Expect(t, settings.Code, 200)
	testkit.Expect(t, settings.str("domain"), "aiops")
	testkit.Expect(t, settings.Header.Get("ETag"), etagOf(1))
	schedule := h.request("GET", "/api/v1/targets/"+target+"/schedule", admin.token, "", "", nil)
	testkit.Expect(t, schedule.Code, 200)
	testkit.Expect(t, schedule.boolField("enabled"), false)

	// 登记目标写入审计。
	items, _, err := h.auditLog.Query(ctx, audit.Filter{Action: "target.create", Limit: 50})
	if err != nil {
		t.Fatalf("查审计: %v", err)
	}
	testkit.Expect(t, len(items), 1)

	// confirm_workspace 不匹配拒绝切换，活动目标与修订不变。
	wrongConfirm := h.request("POST", "/api/v1/targets/"+target+"/activate",
		admin.token, admin.csrf, etagOf(1), ActivateTargetInput{ConfirmWorkspace: "ymall"})
	testkit.Expect(t, wrongConfirm.Code, 422)
	after, _ := h.store.TargetByID(ctx, target)
	testkit.Expect(t, after.Revision, 1)
	testkit.Expect(t, after.Active, false)
}

// TestCredentialsLifecycle 覆盖凭据写入、状态返回与删除。
func TestCredentialsLifecycle(t *testing.T) {
	h := newHarness(t)
	admin := h.loginAdmin()
	viewer := h.loginViewer()
	ctx := context.Background()

	target, etag, _ := h.createTarget(admin, "ymall-test", "prod", false)
	owner := "umodel"
	base := "/api/v1/targets/" + target + "/credentials/" + owner

	// viewer 先读：未配置。
	status := h.request("GET", base, viewer.token, "", "", nil)
	testkit.Expect(t, status.Code, 200)
	testkit.Expect(t, status.boolField("configured"), false)

	// 空表单不隐式删除也不允许保存。
	empty := h.request("PUT", base, admin.token, admin.csrf, etag, SecretInput{})
	testkit.Expect(t, empty.Code, 422)

	// admin 保存凭据：返回新修订；GET 仅返回 configured+version。
	save := h.request("PUT", base, admin.token, admin.csrf, etag, SecretInput{Username: "svc", Password: strPtr("p@ss")})
	testkit.Expect(t, save.Code, 200)
	testkit.Expect(t, save.num("revision"), 2)
	etag = save.Header.Get("ETag")

	status = h.request("GET", base, viewer.token, "", "", nil)
	testkit.Expect(t, status.boolField("configured"), true)
	testkit.Expect(t, status.num("version"), 1)
	testkit.Expect(t, status.Body["username"], nil) // 非管理员不见用户名

	// 非 admin 不能写凭据。
	viewerSave := h.request("PUT", base, viewer.token, viewer.csrf, etag, SecretInput{Token: strPtr("tok")})
	testkit.Expect(t, viewerSave.Code, 403)

	// 数据库只存密文与 key_id，不含明文。
	credential, err := h.store.Credential(ctx, target, owner)
	if err != nil {
		t.Fatalf("读取凭据行: %v", err)
	}
	requireNoSecret(t, credential.Ciphertext, "p@ss") // 密文不等于明文
	testkit.Expect(t, len(credential.Nonce) > 0, true)

	// 删除凭据推进修订。
	del := h.request("DELETE", base, admin.token, admin.csrf, etag, nil)
	testkit.Expect(t, del.Code, 200)
	testkit.Expect(t, del.num("revision"), 3)
	status = h.request("GET", base, admin.token, "", "", nil)
	testkit.Expect(t, status.boolField("configured"), false)

	// 删除不存在凭据 404。
	delAgain := h.request("DELETE", base, admin.token, admin.csrf, del.Header.Get("ETag"), nil)
	testkit.Expect(t, delAgain.Code, 404)

	// 审计含凭据写删，且不含秘密内容。
	items, _, err := h.auditLog.Query(ctx, audit.Filter{Action: "credential.save", Limit: 50})
	if err != nil {
		t.Fatalf("查审计: %v", err)
	}
	testkit.Expect(t, len(items), 1)
	raw, _ := json.Marshal(items[0].Detail)
	requireNoSecret(t, raw, "p@ss", "svc")
}

// TestSchedulePureRevision 覆盖纯调度修改不推进 execution_revision。
func TestSchedulePureRevision(t *testing.T) {
	h := newHarness(t)
	admin := h.loginAdmin()
	ctx := context.Background()

	target, etag, _ := h.createTarget(admin, "ymall-test", "prod", false)
	before, _ := h.store.TargetByID(ctx, target)

	save := h.request("PUT", "/api/v1/targets/"+target+"/schedule", admin.token, admin.csrf, etag,
		scheduleDTO{Enabled: false, SyncIntervalSeconds: 120, SyncRetryCount: 1, SyncRetryDelaySeconds: 30})
	testkit.Expect(t, save.Code, 200)
	testkit.Expect(t, save.num("revision"), 2)

	after, _ := h.store.TargetByID(ctx, target)
	testkit.Expect(t, after.Revision, 2)
	testkit.Expect(t, after.ExecutionRevision, before.ExecutionRevision) // 纯调度不变
	testkit.Expect(t, save.Header.Get("ETag"), etagOf(2))

	// interval 最小 60。
	invalid := h.request("PUT", "/api/v1/targets/"+target+"/schedule", admin.token, admin.csrf, etagOf(2),
		scheduleDTO{Enabled: false, SyncIntervalSeconds: 59, SyncRetryCount: 0, SyncRetryDelaySeconds: 60})
	testkit.Expect(t, invalid.Code, 422)
}

func TestTargetListPagination(t *testing.T) {
	h := newHarness(t)
	admin := h.loginAdmin()
	for i := 0; i < 3; i++ {
		h.createTarget(admin, "ws-"+strconv.Itoa(i), "prod", false)
	}
	page := h.request("GET", "/api/v1/targets?limit=2", admin.token, "", "", nil)
	testkit.Expect(t, page.Code, http.StatusOK)
	items := page.Body["items"].([]any)
	testkit.Expect(t, len(items), 2)
	next := page.str("next_cursor")
	testkit.Expect(t, next != "", true)
	page2 := h.request("GET", "/api/v1/targets?limit=2&cursor="+next, admin.token, "", "", nil)
	items2 := page2.Body["items"].([]any)
	testkit.Expect(t, len(items2), 1)
}
