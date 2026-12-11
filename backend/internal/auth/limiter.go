package auth

import (
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/dusansimic/piggy-bank/backend/internal/clock"
)

// Limiter is an in-memory token bucket per key (for example one IP or one username).
// It is safe for concurrent use. State is lost on restart, which is fine for this use.
type Limiter struct {
	clock    clock.Clock
	limit    rate.Limit
	burst    int
	idleTTL  time.Duration
	sweepGap time.Duration

	mu        sync.Mutex
	entries   map[string]*limiterEntry
	lastSweep time.Time
}

type limiterEntry struct {
	lim  *rate.Limiter
	last time.Time
}

// NewLimiter allows perMinute events per key. The bucket holds perMinute events, so a key can
// do perMinute events at once and then one event every 60s/perMinute.
func NewLimiter(c clock.Clock, perMinute int) *Limiter {
	return &Limiter{
		clock:    c,
		limit:    rate.Every(time.Minute / time.Duration(perMinute)),
		burst:    perMinute,
		idleTTL:  10 * time.Minute, // longer than the time a bucket needs to refill
		sweepGap: time.Minute,
		entries:  make(map[string]*limiterEntry),
	}
}

// Allow reports whether one more event for key is allowed, and counts it.
func (l *Limiter) Allow(key string) bool {
	now := l.clock.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	e, ok := l.entries[key]
	if !ok {
		e = &limiterEntry{lim: rate.NewLimiter(l.limit, l.burst)}
		l.entries[key] = e
	}
	e.last = now
	return e.lim.AllowN(now, 1)
}

// sweep removes idle keys so an attacker cannot grow the map without limit over time.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < l.sweepGap {
		return
	}
	l.lastSweep = now
	for k, e := range l.entries {
		if now.Sub(e.last) > l.idleTTL {
			delete(l.entries, k)
		}
	}
}

// Len returns the number of tracked keys (for tests).
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}
