package auth

import (
	"sync"
	"time"
)

// 登录限速（docs/04 §4.2）：按“来源 IP + 用户名”计数。
// 连续失败 5 次后，每次失败的响应延迟逐次翻倍；15 分钟内失败 10 次，锁定 15 分钟。
const (
	freeFailures  = 5
	maxDelay      = 30 * time.Second
	lockFailures  = 10
	failureWindow = 15 * time.Minute
	lockDuration  = 15 * time.Minute
)

type limitEntry struct {
	streak      int         // 连续失败次数，成功后清零
	failures    []time.Time // 窗口内的失败时间
	lockedUntil time.Time
}

type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]*limitEntry
	now     func() time.Time
}

func newLoginLimiter(now func() time.Time) *loginLimiter {
	return &loginLimiter{entries: map[string]*limitEntry{}, now: now}
}

// locked 返回该组合还要锁定多久，0 表示未锁定。
func (l *loginLimiter) locked(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	if e == nil {
		return 0
	}
	if d := e.lockedUntil.Sub(l.now()); d > 0 {
		return d
	}
	return 0
}

// fail 记录一次失败，返回这次失败的响应应延迟多久，以及是否因此被锁定。
func (l *loginLimiter) fail(key string) (delay time.Duration, lockedNow bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e := l.entries[key]
	if e == nil {
		e = &limitEntry{}
		l.entries[key] = e
	}
	e.streak++
	kept := e.failures[:0]
	for _, t := range e.failures {
		if now.Sub(t) < failureWindow {
			kept = append(kept, t)
		}
	}
	e.failures = append(kept, now)
	if len(e.failures) >= lockFailures {
		e.lockedUntil = now.Add(lockDuration)
		e.failures = nil
		lockedNow = true
	}
	if e.streak > freeFailures {
		delay = time.Second << min(e.streak-freeFailures-1, 5)
		delay = min(delay, maxDelay)
	}
	return delay, lockedNow
}

func (l *loginLimiter) succeed(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// prune 删除已经过期的记录，由后台任务定期调用，防止表无限增长。
func (l *loginLimiter) prune() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, e := range l.entries {
		recent := len(e.failures) > 0 && now.Sub(e.failures[len(e.failures)-1]) < failureWindow
		if !recent && !now.Before(e.lockedUntil) {
			delete(l.entries, k)
		}
	}
}
