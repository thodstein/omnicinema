package intro

import (
	"sync"
	"time"
)

const (
	defaultBreakerFailures = 3
	defaultBreakerCooldown = 30 * time.Minute
)

// breaker is a small per-provider circuit breaker mirroring the Hub health
// tracker policy: after maxFailures consecutive failures the provider is
// skipped for cooldown. Once the cooldown expires a single half-open probe is
// allowed; a success resets the failure counter, a failure re-opens the
// circuit immediately.
type breaker struct {
	mu          sync.Mutex
	maxFailures int
	cooldown    time.Duration
	failures    int
	openUntil   time.Time
}

func newBreaker(maxFailures int, cooldown time.Duration) *breaker {
	b := &breaker{}
	b.configure(maxFailures, cooldown)
	return b
}

func (b *breaker) configure(maxFailures int, cooldown time.Duration) {
	if maxFailures < 1 {
		maxFailures = defaultBreakerFailures
	}
	if cooldown <= 0 {
		cooldown = defaultBreakerCooldown
	}
	b.mu.Lock()
	b.maxFailures = maxFailures
	b.cooldown = cooldown
	b.failures = 0
	b.openUntil = time.Time{}
	b.mu.Unlock()
}

// allow reports whether a provider call may be attempted at now.
func (b *breaker) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.openUntil.IsZero() {
		return true
	}
	if now.Before(b.openUntil) {
		return false
	}
	// Cooldown expired: allow a half-open probe. A single failure from here
	// reaches the threshold again and re-opens the circuit.
	b.openUntil = time.Time{}
	if b.failures >= b.maxFailures {
		b.failures = b.maxFailures - 1
	}
	return true
}

func (b *breaker) success() {
	b.mu.Lock()
	b.failures = 0
	b.openUntil = time.Time{}
	b.mu.Unlock()
}

func (b *breaker) failure(now time.Time) {
	b.mu.Lock()
	b.failures++
	if b.failures >= b.maxFailures {
		b.openUntil = now.Add(b.cooldown)
	}
	b.mu.Unlock()
}
