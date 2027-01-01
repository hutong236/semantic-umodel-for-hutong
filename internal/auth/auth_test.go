package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage/storagetest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// newAuthForTest 组装已迁移存储与会话服务，并预置一个 admin 账号。
func newAuthForTest(t *testing.T) (*Sessions, *storage.Store, storage.User) {
	t.Helper()
	store := storagetest.MustOpen(t, "auth.db")
	hasher := NewPasswordHasher()
	admin := storage.User{
		ID: "u-admin", Login: "admin", Role: "admin", Enabled: true,
		Version: 1, CreatedAt: nowForTest().Unix(), UpdatedAt: nowForTest().Unix(),
	}
	if err := store.CreateUser(context.Background(), admin, hasher.Hash("admin-pw-1")); err != nil {
		t.Fatalf("创建 admin: %v", err)
	}
	sessions := NewSessions(store, hasher, SessionTTL, nil)
	return sessions, store, admin
}

func nowForTest() time.Time { return time.Unix(1_800_000_000, 0).UTC() }

func TestPasswordHashRoundTrip(t *testing.T) {
	h := NewPasswordHasher()
	hash := h.Hash("correct horse battery")
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=") {
		t.Fatalf("哈希格式不是 argon2id: %q", hash)
	}
	if !h.Verify(hash, "correct horse battery") {
		t.Fatalf("正确口令校验失败")
	}
	if h.Verify(hash, "wrong password") {
		t.Fatalf("错误口令不应通过校验")
	}
	// 盐随机：同一口令两次哈希结果不同。
	testkit.Expect(t, h.Hash("correct horse battery") == hash, false)
	// 非法哈希串校验失败而不是 panic。
	if h.Verify("not-a-hash", "correct horse battery") {
		t.Fatalf("非法哈希串应校验失败")
	}
}

func TestLoginIssuesSessionAndStoresOnlyHash(t *testing.T) {
	sessions, store, admin := newAuthForTest(t)
	result, err := sessions.Login(context.Background(), admin.Login, "admin-pw-1", nowForTest(), "10.0.0.1")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	testkit.Expect(t, result.User.ID, admin.ID)
	testkit.Expect(t, result.ExpiresAt, nowForTest().Add(SessionTTL))

	// sessions 表仅存 token 摘要：SHA-256(token) 的十六进制。
	sum := sha256.Sum256([]byte(result.Token))
	var stored string
	if err := store.Read().QueryRow(
		"SELECT token_hash FROM sessions WHERE user_id=?", admin.ID,
	).Scan(&stored); err != nil {
		t.Fatalf("读取会话行: %v", err)
	}
	testkit.Expect(t, stored, hex.EncodeToString(sum[:]))
	// 明文 token 与 CSRF 令牌绝不落库。
	var tokenInDB int
	_ = store.Read().QueryRow(
		"SELECT count(*) FROM sessions WHERE token_hash=?", result.Token,
	).Scan(&tokenInDB)
	testkit.Expect(t, tokenInDB, 0)

	// Authenticate 用同一 token 通过，并回带 CSRF 摘要。
	authCtx, err := sessions.Authenticate(context.Background(), result.Token, nowForTest())
	if err != nil {
		t.Fatalf("会话校验: %v", err)
	}
	testkit.Expect(t, authCtx.User.ID, admin.ID)
	testkit.Expect(t, authCtx.CSRFHash, hex.EncodeToString(sha256Sum(result.CSRFToken)))
}

func sha256Sum(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

func TestLoginErrorsAreUniform(t *testing.T) {
	sessions, _, _ := newAuthForTest(t)
	ctx := context.Background()
	_, errWrongPw := sessions.Login(ctx, "admin", "nope", nowForTest(), "10.0.0.1")
	_, errNoUser := sessions.Login(ctx, "ghost", "nope", nowForTest(), "10.0.0.2")
	if !errors.Is(errWrongPw, ErrInvalidCredentials) {
		t.Fatalf("错误口令应返回 ErrInvalidCredentials: %v", errWrongPw)
	}
	// 账号不存在与口令错误返回同一错误值，不给枚举账号的旁路。
	testkit.Expect(t, errors.Is(errNoUser, ErrInvalidCredentials), true)
}

// TestUnknownAccountTimingMatchesWrongPassword 断言未知账号路径同样执行了
// 一次完整 argon2id 校验（dummy 哈希）：耗时与错误口令路径同量级。
// 只做宽松断言（量级与倍数），避免脆弱的精确计时。
func TestUnknownAccountTimingMatchesWrongPassword(t *testing.T) {
	sessions, _, _ := newAuthForTest(t)
	ctx := context.Background()
	// 预热：首次未知账号登录触发 dummy 哈希惰性生成，不计入对比。
	if _, err := sessions.Login(ctx, "warmup", "nope", nowForTest(), "10.0.0.9"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("预热登录: %v", err)
	}
	wrongStart := time.Now()
	if _, err := sessions.Login(ctx, "admin", "nope", nowForTest(), "10.0.0.1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("错误口令登录: %v", err)
	}
	wrongElapsed := time.Since(wrongStart)
	unknownStart := time.Now()
	if _, err := sessions.Login(ctx, "ghost", "nope", nowForTest(), "10.0.0.2"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("未知账号登录: %v", err)
	}
	unknownElapsed := time.Since(unknownStart)
	// 两条路径都应包含一次 64MiB/3 轮 argon2id 校验（远大于 10ms）：
	// 未知账号路径若跳过校验会落在微秒量级，此处直接暴露。
	if wrongElapsed < 10*time.Millisecond || unknownElapsed < 10*time.Millisecond {
		t.Fatalf("两条路径都应执行 argon2id 校验: wrong=%v unknown=%v", wrongElapsed, unknownElapsed)
	}
	ratio := float64(unknownElapsed) / float64(wrongElapsed)
	if ratio > 4 || ratio < 0.25 {
		t.Fatalf("未知账号与错误口令路径耗时应同量级: wrong=%v unknown=%v ratio=%.2f",
			wrongElapsed, unknownElapsed, ratio)
	}
}

func TestLoginCleansExpiredSessions(t *testing.T) {
	sessions, store, admin := newAuthForTest(t)
	ctx := context.Background()
	// 直接插入一条过期会话行。
	err := store.CreateSession(ctx, storage.SessionRow{
		TokenHash: "expired-hash", UserID: admin.ID, CSRFHash: "expired-csrf",
		ExpiresAt: nowForTest().Add(-time.Hour).Unix(), CreatedAt: nowForTest().Add(-25 * time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("插入过期会话: %v", err)
	}
	if _, err := sessions.Login(ctx, admin.Login, "admin-pw-1", nowForTest(), "10.0.0.1"); err != nil {
		t.Fatalf("登录: %v", err)
	}
	var rows int
	if err := store.Read().QueryRow("SELECT count(*) FROM sessions WHERE token_hash='expired-hash'").Scan(&rows); err != nil {
		t.Fatalf("查询过期会话: %v", err)
	}
	testkit.Expect(t, rows, 0) // 登录事务内清理过期会话行
}

func TestChangePasswordRevokesSessions(t *testing.T) {
	sessions, _, admin := newAuthForTest(t)
	ctx := context.Background()
	result, err := sessions.Login(ctx, admin.Login, "admin-pw-1", nowForTest(), "10.0.0.1")
	if err != nil {
		t.Fatalf("登录: %v", err)
	}
	if _, err := sessions.ChangePassword(ctx, admin.ID, "admin-pw-1", "new-pw-9", nowForTest()); err != nil {
		t.Fatalf("改密: %v", err)
	}
	// 旧会话失效。
	if _, err := sessions.Authenticate(ctx, result.Token, nowForTest()); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("改密后旧会话应失效: %v", err)
	}
	// 新口令可登录，旧口令不可。
	if _, err := sessions.Login(ctx, admin.Login, "admin-pw-1", nowForTest(), "10.0.0.1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("旧口令应登录失败: %v", err)
	}
	if _, err := sessions.Login(ctx, admin.Login, "new-pw-9", nowForTest(), "10.0.0.1"); err != nil {
		t.Fatalf("新口令登录: %v", err)
	}
}

func TestDisableUserRevokesSessions(t *testing.T) {
	sessions, store, admin := newAuthForTest(t)
	ctx := context.Background()
	result, err := sessions.Login(ctx, admin.Login, "admin-pw-1", nowForTest(), "10.0.0.1")
	if err != nil {
		t.Fatalf("登录: %v", err)
	}
	// 模拟管理员禁用：与吊销会话同一事务。
	err = store.Tx(ctx, func(tx *sql.Tx) error {
		return store.DisableUserTx(tx, admin.ID, nowForTest().Unix())
	})
	if err != nil {
		t.Fatalf("禁用: %v", err)
	}
	if _, err := sessions.Authenticate(ctx, result.Token, nowForTest()); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("禁用后旧会话应失效: %v", err)
	}
}

func TestAuthenticateRejectsExpiredSession(t *testing.T) {
	sessions, store, admin := newAuthForTest(t)
	ctx := context.Background()
	result, err := sessions.Login(ctx, admin.Login, "admin-pw-1", nowForTest(), "10.0.0.1")
	if err != nil {
		t.Fatalf("登录: %v", err)
	}
	// 把会话行改到过去，模拟过期。
	if _, err := store.Write().Exec(
		"UPDATE sessions SET expires_at=? WHERE token_hash=?",
		nowForTest().Add(-time.Second).Unix(), hex.EncodeToString(sha256Sum(result.Token)),
	); err != nil {
		t.Fatalf("构造过期会话: %v", err)
	}
	if _, err := sessions.Authenticate(ctx, result.Token, nowForTest()); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("过期会话应被拒绝: %v", err)
	}
}

func TestLogoutDeletesSession(t *testing.T) {
	sessions, _, admin := newAuthForTest(t)
	ctx := context.Background()
	result, err := sessions.Login(ctx, admin.Login, "admin-pw-1", nowForTest(), "10.0.0.1")
	if err != nil {
		t.Fatalf("登录: %v", err)
	}
	if err := sessions.Logout(ctx, result.Token); err != nil {
		t.Fatalf("登出: %v", err)
	}
	if _, err := sessions.Authenticate(ctx, result.Token, nowForTest()); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("登出后会话应失效: %v", err)
	}
}

func TestLimiterExponentialBackoff(t *testing.T) {
	l := NewLimiter(LimiterPolicy{Threshold: 3, Base: time.Second, Max: time.Minute})
	key := "admin\x1f10.0.0.9"
	now := nowForTest()
	for i := 0; i < 3; i++ {
		ok, wait := l.Allow(key, now)
		if !ok || wait != 0 {
			t.Fatalf("第 %d 次失败前应放行 (ok=%v wait=%v)", i, ok, wait)
		}
		l.Failure(key, now)
	}
	ok, wait := l.Allow(key, now)
	if ok || wait != time.Second {
		t.Fatalf("达到阈值后应限速 1s (ok=%v wait=%v)", ok, wait)
	}
	// 指数退避：继续失败翻倍。
	l.Failure(key, now)
	ok, wait = l.Allow(key, now)
	if ok || wait != 2*time.Second {
		t.Fatalf("继续失败应翻倍等待 (ok=%v wait=%v)", ok, wait)
	}
	// 登录成功清零。
	l.Success(key)
	ok, _ = l.Allow(key, now)
	testkit.Expect(t, ok, true)
	// 不同来源 IP 不受影响。
	ok, _ = l.Allow("admin\x1f10.0.0.8", now)
	testkit.Expect(t, ok, true)
	// 等待窗口过后放行。
	l2 := NewLimiter(LimiterPolicy{Threshold: 1, Base: time.Second, Max: time.Minute})
	key2 := "u\x1fip"
	l2.Failure(key2, now)
	ok, _ = l2.Allow(key2, now.Add(time.Second))
	testkit.Expect(t, ok, true)
	// 上限封顶。
	l3 := NewLimiter(LimiterPolicy{Threshold: 1, Base: time.Second, Max: 4 * time.Second})
	key3 := "u\x1fip3"
	for i := 0; i < 10; i++ {
		l3.Failure(key3, now)
	}
	_, wait3 := l3.Allow(key3, now)
	testkit.Expect(t, wait3, 4*time.Second)
}
