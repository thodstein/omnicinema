// Package health tracks provider availability and implements the circuit
// breaker described in docs/03_SOURCES_AND_PARSERS.md: after N consecutive
// failures a provider is put into cooldown for a fixed duration.
package health

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Status is the circuit breaker state of a provider or mirror.
type Status string

const (
	StatusOK       Status = "ok"
	StatusDegraded Status = "degraded"
	StatusCooldown Status = "cooldown"
)

// DefaultCooldown is the cooldown duration required by the specification.
const DefaultCooldown = 30 * time.Minute

// ProviderState is a point-in-time view of a provider's health.
type ProviderState struct {
	Name                string     `json:"name"`
	Status              Status     `json:"status"`
	LatencyMS           int64      `json:"latency_ms"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	LastOKAt            *time.Time `json:"last_ok_at,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	CooldownUntil       *time.Time `json:"cooldown_until,omitempty"`
}

type providerRecord struct {
	state ProviderState
}

// Tracker is a concurrency-safe registry of provider health states.
type Tracker struct {
	mu          sync.Mutex
	records     map[string]*providerRecord
	maxFailures int
	cooldown    time.Duration
	now         func() time.Time
}

// NewTracker creates a tracker that opens the circuit after maxFailures
// consecutive failures and keeps it open for cooldown.
func NewTracker(maxFailures int, cooldown time.Duration) *Tracker {
	if maxFailures < 1 {
		maxFailures = 3
	}
	if cooldown <= 0 {
		cooldown = DefaultCooldown
	}
	return &Tracker{
		records:     make(map[string]*providerRecord),
		maxFailures: maxFailures,
		cooldown:    cooldown,
		now:         time.Now,
	}
}

// WithClock overrides the time source (used in tests).
func (t *Tracker) WithClock(now func() time.Time) *Tracker {
	t.now = now
	return t
}

func (t *Tracker) ensure(name string) *providerRecord {
	rec, ok := t.records[name]
	if !ok {
		rec = &providerRecord{state: ProviderState{Name: name, Status: StatusOK}}
		t.records[name] = rec
	}
	return rec
}

// RecordSuccess marks a provider as healthy and resets its failure counter.
func (t *Tracker) RecordSuccess(name string, latency time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec := t.ensure(name)
	now := t.now()
	rec.state.Status = StatusOK
	rec.state.LatencyMS = latency.Milliseconds()
	rec.state.ConsecutiveFailures = 0
	rec.state.LastOKAt = &now
	rec.state.LastError = ""
	rec.state.CooldownUntil = nil
}

// RecordFailure records a failed probe. When the consecutive failure count
// reaches the threshold the provider enters cooldown.
func (t *Tracker) RecordFailure(name string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec := t.ensure(name)
	rec.state.ConsecutiveFailures++
	if err != nil {
		rec.state.LastError = err.Error()
	}
	if rec.state.ConsecutiveFailures >= t.maxFailures {
		until := t.now().Add(t.cooldown)
		rec.state.Status = StatusCooldown
		rec.state.CooldownUntil = &until
		return
	}
	rec.state.Status = StatusDegraded
}

// IsAvailable reports whether the provider may be used for requests right now.
// A cooldown provider becomes available for a half-open probe once its cooldown
// expires; the next recorded result decides its new state.
func (t *Tracker) IsAvailable(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec, ok := t.records[name]
	if !ok {
		return true
	}
	if rec.state.Status != StatusCooldown {
		return true
	}
	if rec.state.CooldownUntil != nil && !t.now().Before(*rec.state.CooldownUntil) {
		// Cooldown expired: allow a half-open probe.
		rec.state.ConsecutiveFailures = t.maxFailures - 1
		return true
	}
	return false
}

// Get returns a copy of the provider state.
func (t *Tracker) Get(name string) (ProviderState, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec, ok := t.records[name]
	if !ok {
		return ProviderState{}, false
	}
	return rec.state, true
}

// Snapshot returns states for the given names (in order). Unknown names are
// reported as ok with zero latency, since they have not failed yet.
func (t *Tracker) Snapshot(names []string) []ProviderState {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]ProviderState, 0, len(names))
	for _, name := range names {
		if rec, ok := t.records[name]; ok {
			out = append(out, rec.state)
		} else {
			out = append(out, ProviderState{Name: name, Status: StatusOK})
		}
	}
	return out
}

// Names returns all tracked provider names.
func (t *Tracker) Names() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	names := make([]string, 0, len(t.records))
	for name := range t.records {
		names = append(names, name)
	}
	return names
}

// Target is a single thing the background checker probes.
type Target struct {
	Name  string
	Check func(ctx context.Context) error
}

// Checker periodically probes targets and feeds results into the tracker.
type Checker struct {
	tracker  *Tracker
	targets  []Target
	interval time.Duration
	timeout  time.Duration
}

// NewChecker creates a background health checker.
func NewChecker(tracker *Tracker, interval, timeout time.Duration, targets []Target) *Checker {
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	if timeout <= 0 {
		timeout = 4500 * time.Millisecond
	}
	return &Checker{tracker: tracker, targets: targets, interval: interval, timeout: timeout}
}

// ProbeOnce runs all targets sequentially and records the results.
func (c *Checker) ProbeOnce(ctx context.Context) {
	for _, target := range c.targets {
		probeCtx, cancel := context.WithTimeout(ctx, c.timeout)
		started := time.Now()
		err := target.Check(probeCtx)
		cancel()
		if err != nil {
			c.tracker.RecordFailure(target.Name, err)
			continue
		}
		c.tracker.RecordSuccess(target.Name, time.Since(started))
	}
}

// Run probes immediately and then every interval until ctx is cancelled.
func (c *Checker) Run(ctx context.Context) {
	c.ProbeOnce(ctx)
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.ProbeOnce(ctx)
		}
	}
}

// HTTPReachableTarget builds a target that treats any HTTP response with
// status < 500 as reachable. Headers may carry an API key (e.g. Prowlarr).
func HTTPReachableTarget(name, url string, client *http.Client, headers map[string]string) Target {
	return Target{
		Name: name,
		Check: func(ctx context.Context) error {
			if client == nil {
				client = http.DefaultClient
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return err
			}
			for key, value := range headers {
				if value != "" {
					req.Header.Set(key, value)
				}
			}
			resp, err := client.Do(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode >= 500 {
				return fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			return nil
		},
	}
}

// ErrUnavailable is returned when a provider is in cooldown.
var ErrUnavailable = errors.New("провайдер временно недоступен (cooldown)")
