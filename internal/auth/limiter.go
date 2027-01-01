package auth

import (
	"sync"
	"time"
)

// LimiterPolicy 是登录失败限速参数（Gate A 默认建议 #2）：
// 连续失败达到阈值后按指数退避等待，上限封顶；仅内存态，不持久化黑名单。
type LimiterPolicy struct {
	Threshold int           // 放行失败次数；第 Threshold+1 次尝试前开始要求等待
	Base      time.Duration // 首段等待
	Max       time.Duration // 等待封顶
}

// DefaultLimiterPolicy 是 Gate A 批复的默认参数。
func DefaultLimiterPolicy() LimiterPolicy {
	return LimiterPolicy{Threshold: 3, Base: time.Second, Max: 15 * time.Minute}
}

type failState struct {
	count     int
	lastFail  time.Time
	firstFail time.Time
}

// Limiter 按「账号+来源 IP」维度做内存失败计数与指数退避判断。
type Limiter struct {
	mu      sync.Mutex
	entries map[string]*failState
	policy  LimiterPolicy
}

func NewLimiter(policy LimiterPolicy) *Limiter {
	return &Limiter{entries: make(map[string]*failState), policy: policy}
}

// Allow 返回该 key 当前是否放行；不放行时返回建议等待时长（0 表示策略缺省）。
func (l *Limiter) Allow(key string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	state, ok := l.entries[key]
	if !ok {
		return true, 0
	}
	if state.count < l.policy.Threshold {
		return true, 0
	}
	wait := l.waitDuration(state.count)
	elapsed := now.Sub(state.lastFail)
	if elapsed >= wait {
		return true, 0
	}
	return false, wait - elapsed
}

// Failure 记录一次失败；同时清理全表过旧条目避免内存无界增长。
func (l *Limiter) Failure(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	state, ok := l.entries[key]
	if !ok {
		state = &failState{firstFail: now}
		l.entries[key] = state
	}
	state.count++
	state.lastFail = now
	l.pruneLocked(now)
}

// Success 清除该 key 的失败计数。
func (l *Limiter) Success(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *Limiter) waitDuration(count int) time.Duration {
	shift := count - l.policy.Threshold
	if shift < 0 {
		shift = 0
	}
	wait := l.policy.Base
	for range shift {
		wait *= 2
		if wait >= l.policy.Max {
			return l.policy.Max
		}
	}
	if wait > l.policy.Max {
		return l.policy.Max
	}
	return wait
}

// pruneLocked 清理在 Max 期限（放大 4 倍保底）内无更新的条目。
func (l *Limiter) pruneLocked(now time.Time) {
	if len(l.entries) < 1024 {
		return
	}
	ttl := l.policy.Max * 4
	for key, state := range l.entries {
		if now.Sub(state.lastFail) > ttl {
			delete(l.entries, key)
		}
	}
}
