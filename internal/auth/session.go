package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// SessionTTL 是会话固定有效期（Gate A 默认建议 #1）：24 小时、无滑动续期，过期重登。
const SessionTTL = 24 * time.Hour

var (
	// ErrInvalidCredentials 统一表示账号不存在、被禁用或口令错误，不给枚举旁路。
	ErrInvalidCredentials = errors.New("auth: 登录名或口令不正确")
	// ErrUnauthenticated 表示会话缺失、过期或所属账号已不可用。
	ErrUnauthenticated = errors.New("auth: 会话无效或已过期")
	// ErrRateLimited 表示登录失败次数过多，携带等待时长。
	ErrRateLimited = errors.New("auth: 登录尝试过于频繁")
)

// RateLimitError 附带建议等待秒数（429 RATE_LIMITED 的 details.retry_after_seconds）。
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("%s，请等待 %s 后重试", ErrRateLimited, e.RetryAfter)
}

func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

// LoginResult 是一次成功登录的产出：明文令牌只在内存与响应中出现一次。
type LoginResult struct {
	Token     string
	CSRFToken string
	ExpiresAt time.Time
	User      storage.User
}

// Sessions 组合存储与会话策略。limiter 为单实例内存登录限速，可为 nil（测试关闭限速）。
type Sessions struct {
	store   *storage.Store
	hasher  PasswordHasher
	ttl     time.Duration
	limiter *Limiter
}

func NewSessions(store *storage.Store, hasher PasswordHasher, ttl time.Duration, limiter *Limiter) *Sessions {
	return &Sessions{store: store, hasher: hasher, ttl: ttl, limiter: limiter}
}

// Hasher 暴露口令哈希器（账号管理服务复用同一套参数）。
func (s *Sessions) Hasher() PasswordHasher { return s.hasher }

// dummyHash 进程内惰性预生成一次固定随机口令的 argon2id 哈希：未知账号登录
// 路径用它执行一次完整 Verify，与存在账号路径（同样一次 argon2id 校验）对齐
// 耗时，杜绝按响应时间枚举登录名。生成失败属于进程级故障（crypto/rand 不可用）。
var dummyHash = sync.OnceValue(func() string {
	password, err := randomToken()
	if err != nil {
		panic("auth: 生成计时对齐口令: " + err.Error())
	}
	return PasswordHasher{}.Hash(password)
})

// Login 校验登录名与口令；成功后在同一事务内清理过期会话并写入新会话行。
// 失败路径统一返回 ErrInvalidCredentials，不区分账号不存在与口令错误。
func (s *Sessions) Login(ctx context.Context, login, password string, now time.Time, ip string) (LoginResult, error) {
	key := limiterKey(login, ip)
	if s.limiter != nil {
		ok, wait := s.limiter.Allow(key, now)
		if !ok {
			return LoginResult{}, &RateLimitError{RetryAfter: wait}
		}
	}
	user, hash, err := s.store.UserByLogin(ctx, login)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			s.recordFailure(key, now)
			// 未知账号同样执行一次完整 argon2id 校验，抹平与存在账号路径的时序差异。
			_ = PasswordHasher{}.Verify(dummyHash(), password)
			return LoginResult{}, ErrInvalidCredentials
		}
		return LoginResult{}, err
	}
	// 禁用账号与口令错误返回同一错误；先跑一次哈希避免用户存在性时序旁路。
	if !user.Enabled || !s.hasher.Verify(hash, password) {
		s.recordFailure(key, now)
		return LoginResult{}, ErrInvalidCredentials
	}
	token, err := randomToken()
	if err != nil {
		return LoginResult{}, err
	}
	tokenHash := hashToken(token)
	// CSRF 令牌由会话令牌推导（HMAC），服务端只存其 SHA-256 摘要；GET /session 可重推导。
	csrf := csrfTokenFor(token, tokenHash)
	row := storage.SessionRow{
		TokenHash: tokenHash,
		UserID:    user.ID,
		CSRFHash:  hashToken(csrf),
		ExpiresAt: now.Add(s.ttl).Unix(),
		CreatedAt: now.Unix(),
	}
	err = s.store.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := s.store.DeleteExpiredSessionsTx(tx, now.Unix()); err != nil {
			return err
		}
		return s.store.CreateSessionTx(tx, row)
	})
	if err != nil {
		return LoginResult{}, err
	}
	if s.limiter != nil {
		s.limiter.Success(key)
	}
	return LoginResult{Token: token, CSRFToken: csrf, ExpiresAt: now.Add(s.ttl), User: user}, nil
}

func (s *Sessions) recordFailure(key string, now time.Time) {
	if s.limiter != nil {
		s.limiter.Failure(key, now)
	}
}

// AuthContext 是通过会话校验后的请求上下文；Token 原文只存在于内存。
type AuthContext struct {
	User      storage.User
	CSRFHash  string
	ExpiresAt time.Time
	Token     string
}

// Authenticate 按 token 摘要取会话；过期、缺失或账号不可用统一 ErrUnauthenticated。
// 返回 csrf 摘要供变更请求比对（CSRF 原文由客户端携带，服务端只比对摘要）。
func (s *Sessions) Authenticate(ctx context.Context, token string, now time.Time) (*AuthContext, error) {
	if token == "" {
		return nil, ErrUnauthenticated
	}
	row, user, err := s.store.SessionWithUser(ctx, hashToken(token))
	if err != nil {
		return nil, ErrUnauthenticated
	}
	if row.ExpiresAt <= now.Unix() || !user.Enabled {
		return nil, ErrUnauthenticated
	}
	return &AuthContext{User: user, CSRFHash: row.CSRFHash, ExpiresAt: time.Unix(row.ExpiresAt, 0).UTC(), Token: token}, nil
}

// Logout 按 token 摘要删除会话行；幂等。
func (s *Sessions) Logout(ctx context.Context, token string) error {
	return s.store.DeleteSession(ctx, hashToken(token))
}

// ChangePassword 校验当前口令后更新哈希并在同一事务内吊销全部会话。
func (s *Sessions) ChangePassword(ctx context.Context, userID, currentPassword, newPassword string, now time.Time) (storage.User, error) {
	user, hash, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return storage.User{}, err
	}
	if !s.hasher.Verify(hash, currentPassword) {
		return storage.User{}, ErrInvalidCredentials
	}
	newHash := s.hasher.Hash(newPassword)
	err = s.store.Tx(ctx, func(tx *sql.Tx) error {
		_, err := s.store.UpdateUserTx(tx, userID, user.Version, nil, nil, &newHash, now.Unix())
		return err
	})
	if err != nil {
		return storage.User{}, err
	}
	return user, nil
}

// hashToken 计算 SHA-256 十六进制摘要；sessions 表只保存该摘要。
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CSRFToken 由会话令牌重新推导 CSRF 令牌（csrf = HMAC-SHA256(key=token_hash, msg=token)），
// 供 GET /session 返回；明文不落库。
func (s *Sessions) CSRFToken(token string) string {
	if token == "" {
		return ""
	}
	return csrfTokenFor(token, hashToken(token))
}

func csrfTokenFor(token, tokenHash string) string {
	mac := hmac.New(sha256.New, []byte(tokenHash))
	_, _ = mac.Write([]byte(token))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func limiterKey(login, ip string) string {
	return login + "\x1f" + ip
}
