package ratelimit

import (
	"sync"
	"time"
)

// WindowLimiter enforces per-key sliding-window rate limits with bounded memory.
type WindowLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	maxKeys int
	pruneAt int
	buckets map[string][]time.Time
}

// NewWindowLimiter constructs a sliding-window limiter.
// maxKeys caps distinct tracked keys to prevent OOM under key-spraying attacks.
func NewWindowLimiter(window time.Duration, maxKeys int) *WindowLimiter {
	if window <= 0 {
		window = time.Minute
	}
	if maxKeys <= 0 {
		maxKeys = 4096
	}
	pruneAt := maxKeys / 4
	if pruneAt < 200 {
		pruneAt = 200
	}
	return &WindowLimiter{
		window:  window,
		maxKeys: maxKeys,
		pruneAt: pruneAt,
		buckets: make(map[string][]time.Time),
	}
}

func (l *WindowLimiter) pruneLocked(cutoff time.Time) {
	for k, times := range l.buckets {
		fresh := times[:0]
		for _, t := range times {
			if t.After(cutoff) {
				fresh = append(fresh, t)
			}
		}
		if len(fresh) == 0 {
			delete(l.buckets, k)
		} else {
			l.buckets[k] = fresh
		}
	}
}

// evictLeastActiveLocked removes up to target keys with the lowest recent hit count
// (never wiping the entire map, so active attackers cannot reset their own bucket by spraying keys).
func (l *WindowLimiter) evictLeastActiveLocked(target int) {
	for removed := 0; removed < target && len(l.buckets) > 0; removed++ {
		var victimKey string
		victimHits := int(^uint(0) >> 1)
		var victimLast time.Time
		for k, times := range l.buckets {
			hits := len(times)
			var last time.Time
			if hits > 0 {
				last = times[hits-1]
			}
			if hits < victimHits || (hits == victimHits && last.Before(victimLast)) {
				victimKey = k
				victimHits = hits
				victimLast = last
				if hits <= 1 {
					break
				}
			}
		}
		if victimKey == "" {
			break
		}
		delete(l.buckets, victimKey)
	}
}

// Allow records a hit for key and returns true if total hits in the current window do not exceed limit.
func (l *WindowLimiter) Allow(key string, limit int) bool {
	if key == "" || limit <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-l.window)
	if len(l.buckets) > l.pruneAt {
		l.pruneLocked(cutoff)
		if len(l.buckets) >= l.maxKeys {
			if _, exists := l.buckets[key]; !exists {
				evictCount := l.maxKeys / 16
				if evictCount < 1 {
					evictCount = 1
				}
				l.evictLeastActiveLocked(evictCount)
			}
		}
	}
	list := l.buckets[key][:0]
	for _, t := range l.buckets[key] {
		if t.After(cutoff) {
			list = append(list, t)
		}
	}
	if len(list) >= limit {
		l.buckets[key] = list
		return false
	}
	l.buckets[key] = append(list, now)
	return true
}

// FailTracker tracks sliding-window authentication/action failures per key with bounded memory.
type FailTracker struct {
	mu      sync.Mutex
	window  time.Duration
	maxKeys int
	pruneAt int
	fails   map[string][]time.Time
}

// NewFailTracker constructs a sliding-window failure tracker (e.g., 5m window, 4096 max keys).
func NewFailTracker(window time.Duration, maxKeys int) *FailTracker {
	if window <= 0 {
		window = 5 * time.Minute
	}
	if maxKeys <= 0 {
		maxKeys = 4096
	}
	return &FailTracker{
		window:  window,
		maxKeys: maxKeys,
		pruneAt: 200,
		fails:   make(map[string][]time.Time),
	}
}

func (f *FailTracker) pruneLocked(cutoff time.Time) {
	for k, times := range f.fails {
		fresh := times[:0]
		for _, t := range times {
			if t.After(cutoff) {
				fresh = append(fresh, t)
			}
		}
		if len(fresh) == 0 {
			delete(f.fails, k)
		} else {
			f.fails[k] = fresh
		}
	}
}

func (f *FailTracker) evictOneLowHitLocked() {
	var victimKey string
	victimHits := int(^uint(0) >> 1)
	var victimLast time.Time
	for k, times := range f.fails {
		hits := len(times)
		var last time.Time
		if hits > 0 {
			last = times[hits-1]
		}
		if hits < victimHits || (hits == victimHits && last.Before(victimLast)) {
			victimKey = k
			victimHits = hits
			victimLast = last
			if hits <= 1 {
				break
			}
		}
	}
	if victimKey != "" {
		delete(f.fails, victimKey)
	}
}

// IsExceeded reports whether key has reached or exceeded limit failures within the window.
func (f *FailTracker) IsExceeded(key string, limit int) bool {
	if limit <= 0 {
		limit = 10
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	cutoff := time.Now().Add(-f.window)
	if len(f.fails) > f.pruneAt {
		f.pruneLocked(cutoff)
	}
	list := f.fails[key][:0]
	for _, t := range f.fails[key] {
		if t.After(cutoff) {
			list = append(list, t)
		}
	}
	if len(list) == 0 {
		delete(f.fails, key)
	} else {
		f.fails[key] = list
	}
	return len(list) >= limit
}

// Record appends a failure timestamp for key while keeping per-key history bounded to the active window.
func (f *FailTracker) Record(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-f.window)
	if len(f.fails) >= f.maxKeys {
		f.pruneLocked(cutoff)
		if len(f.fails) >= f.maxKeys {
			if _, exists := f.fails[key]; !exists {
				f.evictOneLowHitLocked()
			}
		}
	}
	list := f.fails[key][:0]
	for _, t := range f.fails[key] {
		if t.After(cutoff) {
			list = append(list, t)
		}
	}
	list = append(list, now)
	const maxPerKey = 256
	if len(list) > maxPerKey {
		list = append([]time.Time(nil), list[len(list)-maxPerKey:]...)
	}
	f.fails[key] = list
}

// Clear removes failure history for key (e.g. after successful login).
func (f *FailTracker) Clear(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.fails, key)
}

// ConnLimiter bounds simultaneous active connections per key (e.g., per-IP WebSocket exhaustion guard).
type ConnLimiter struct {
	mu     sync.Mutex
	active map[string]int
}

func NewConnLimiter() *ConnLimiter {
	return &ConnLimiter{active: make(map[string]int)}
}

func (c *ConnLimiter) Acquire(key string, limit int) bool {
	if key == "" || limit <= 0 {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active[key] >= limit {
		return false
	}
	c.active[key]++
	return true
}

func (c *ConnLimiter) Release(key string) {
	if key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.active[key]
	if n <= 1 {
		delete(c.active, key)
	} else {
		c.active[key] = n - 1
	}
}

func (c *ConnLimiter) Count(key string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active[key]
}
