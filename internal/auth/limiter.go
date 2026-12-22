package auth

import (
	"sync"
	"time"
)

// defaultMaxKeys caps how many keys a Limiter tracks at once.
const defaultMaxKeys = 100_000

// Limiter counts events per key in a fixed window. Once a key reaches max
// events, Allow returns false until the window that started with the key's
// first event ends. State is in memory: it resets on restart, which is fine
// for a single-instance server.
//
// Memory is bounded: expired entries are swept at most once per window
// (triggered lazily from Allow/Hit), and at most maxKeys keys are tracked.
// When the table is still full after sweeping, events for NEW keys are not
// recorded, i.e. the limiter fails open for them until the next sweep frees
// space. Keys already tracked keep being counted and limited. This trades
// some protection under a key-flooding attack (which needs very many distinct
// IPs/usernames, themselves limited elsewhere) for a hard memory ceiling and
// O(1) amortised cost per call; failing closed would let such an attacker
// lock everyone out instead.
type Limiter struct {
	max     int
	window  time.Duration
	maxKeys int
	now     func() time.Time

	mu        sync.Mutex
	entries   map[string]*limiterEntry
	nextSweep time.Time
}

type limiterEntry struct {
	count int
	reset time.Time
}

// NewLimiter allows up to max events per key per window.
func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{
		max: max, window: window, maxKeys: defaultMaxKeys,
		now: time.Now, entries: map[string]*limiterEntry{},
	}
}

// Allow reports whether key is under the limit. When it isn't, retryAfter is
// how long until the key's window resets.
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.maybeSweepLocked(now)
	e := l.entries[key]
	if e == nil || !now.Before(e.reset) {
		return true, 0
	}
	if e.count < l.max {
		return true, 0
	}
	return false, e.reset.Sub(now)
}

// Hit records one event for key.
func (l *Limiter) Hit(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.maybeSweepLocked(now)
	e := l.entries[key]
	if e != nil && now.Before(e.reset) {
		e.count++
		return
	}
	if e != nil { // expired but not yet swept: reuse the slot
		e.count, e.reset = 1, now.Add(l.window)
		return
	}
	if len(l.entries) >= l.maxKeys {
		return // full: fail open for new keys (see type comment)
	}
	l.entries[key] = &limiterEntry{count: 1, reset: now.Add(l.window)}
}

// Reservation identifies one event counted by Reserve, so it can be refunded.
// The zero value (event not tracked) refunds nothing.
type Reservation struct {
	tracked bool
	key     string
	reset   time.Time // window the event was counted in
}

// Reserve atomically checks the limit and, if key is under it, counts one
// event. Unlike Allow followed by Hit, concurrent callers can't all pass the
// check before any of them is counted. When key is at the limit, nothing is
// counted and retryAfter is how long until the key's window resets.
func (l *Limiter) Reserve(key string) (r Reservation, ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.maybeSweepLocked(now)
	e := l.entries[key]
	switch {
	case e != nil && now.Before(e.reset):
		if e.count >= l.max {
			return Reservation{}, false, e.reset.Sub(now)
		}
		e.count++
	case e != nil: // expired but not yet swept: reuse the slot
		e.count, e.reset = 1, now.Add(l.window)
	case len(l.entries) >= l.maxKeys:
		return Reservation{}, true, 0 // full: fail open for new keys (see type comment)
	default:
		e = &limiterEntry{count: 1, reset: now.Add(l.window)}
		l.entries[key] = e
	}
	return Reservation{tracked: true, key: key, reset: e.reset}, true, 0
}

// Refund un-counts an event recorded by Reserve. It is a no-op if the event
// was not tracked or its window has since ended (or the key was reset).
func (l *Limiter) Refund(r Reservation) {
	if !r.tracked {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.entries[r.key]; e != nil && e.reset.Equal(r.reset) && e.count > 0 {
		e.count--
	}
}

// Reset clears key (e.g. after a successful login).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// Len returns the number of tracked keys (expired ones included until swept).
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// maybeSweepLocked drops expired entries, at most once per window.
func (l *Limiter) maybeSweepLocked(now time.Time) {
	if now.Before(l.nextSweep) {
		return
	}
	l.nextSweep = now.Add(l.window)
	for k, e := range l.entries {
		if !now.Before(e.reset) {
			delete(l.entries, k)
		}
	}
}
