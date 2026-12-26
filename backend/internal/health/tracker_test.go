package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCircuitBreakerCooldown(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	tracker := NewTracker(3, 30*time.Minute).WithClock(func() time.Time { return now })

	if !tracker.IsAvailable("prowlarr") {
		t.Fatal("unknown provider must be available")
	}
	tracker.RecordFailure("prowlarr", errors.New("timeout"))
	tracker.RecordFailure("prowlarr", errors.New("timeout"))
	state, _ := tracker.Get("prowlarr")
	if state.Status != StatusDegraded || state.ConsecutiveFailures != 2 {
		t.Fatalf("after 2 failures: %+v", state)
	}
	if !tracker.IsAvailable("prowlarr") {
		t.Fatal("degraded provider must still be available")
	}

	tracker.RecordFailure("prowlarr", errors.New("timeout"))
	state, _ = tracker.Get("prowlarr")
	if state.Status != StatusCooldown || state.CooldownUntil == nil {
		t.Fatalf("after 3 failures expected cooldown: %+v", state)
	}
	if !state.CooldownUntil.Equal(now.Add(30 * time.Minute)) {
		t.Fatalf("cooldown until = %v", state.CooldownUntil)
	}
	if tracker.IsAvailable("prowlarr") {
		t.Fatal("provider in cooldown must be unavailable")
	}

	now = now.Add(29 * time.Minute)
	if tracker.IsAvailable("prowlarr") {
		t.Fatal("provider must stay in cooldown before expiry")
	}
	now = now.Add(time.Minute)
	if !tracker.IsAvailable("prowlarr") {
		t.Fatal("half-open probe must be allowed after cooldown")
	}

	tracker.RecordSuccess("prowlarr", 120*time.Millisecond)
	state, _ = tracker.Get("prowlarr")
	if state.Status != StatusOK || state.ConsecutiveFailures != 0 || state.LatencyMS != 120 || state.CooldownUntil != nil {
		t.Fatalf("after success: %+v", state)
	}
}

func TestHalfOpenFailureReturnsToCooldown(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	tracker := NewTracker(3, 30*time.Minute).WithClock(func() time.Time { return now })
	for i := 0; i < 3; i++ {
		tracker.RecordFailure("jacred", errors.New("boom"))
	}
	now = now.Add(30 * time.Minute)
	if !tracker.IsAvailable("jacred") {
		t.Fatal("expected half-open probe to be available")
	}
	tracker.RecordFailure("jacred", errors.New("still down"))
	state, _ := tracker.Get("jacred")
	if state.Status != StatusCooldown {
		t.Fatalf("single failure after half-open must re-open the circuit: %+v", state)
	}
}

func TestSnapshotAndNames(t *testing.T) {
	tracker := NewTracker(3, time.Minute)
	tracker.RecordSuccess("prowlarr", 10*time.Millisecond)
	snap := tracker.Snapshot([]string{"prowlarr", "torrserver"})
	if len(snap) != 2 || snap[0].Status != StatusOK || snap[1].Status != StatusOK {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if snap[0].LastOKAt == nil || snap[1].LastOKAt != nil {
		t.Fatalf("unexpected LastOKAt: %+v", snap)
	}
	if len(tracker.Names()) != 1 {
		t.Fatalf("names = %v", tracker.Names())
	}
}

func TestHTTPReachableTarget(t *testing.T) {
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	target := HTTPReachableTarget("prowlarr", server.URL+"/ping", server.Client(), map[string]string{"X-Api-Key": "key"})
	if err := target.Check(context.Background()); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	fail.Store(true)
	if err := target.Check(context.Background()); err == nil {
		t.Fatal("expected error for HTTP 500")
	}
	// 401 counts as reachable (server answered, credentials may be wrong).
	badKey := HTTPReachableTarget("prowlarr", server.URL+"/ping", server.Client(), map[string]string{"X-Api-Key": "wrong"})
	if err := badKey.Check(context.Background()); err != nil {
		t.Fatalf("401 must be treated as reachable, got %v", err)
	}
}

func TestCheckerRunProbesAndStops(t *testing.T) {
	tracker := NewTracker(3, time.Minute)
	var calls atomic.Int32
	targets := []Target{{
		Name: "svc",
		Check: func(ctx context.Context) error {
			calls.Add(1)
			return nil
		},
	}}
	checker := NewChecker(tracker, 5*time.Millisecond, 100*time.Millisecond, targets)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		checker.Run(ctx)
		close(done)
	}()
	time.Sleep(40 * time.Millisecond)
	cancel()
	<-done
	if calls.Load() < 2 {
		t.Fatalf("expected repeated probes, got %d", calls.Load())
	}
	state, ok := tracker.Get("svc")
	if !ok || state.Status != StatusOK || state.LastOKAt == nil {
		t.Fatalf("unexpected state: %+v", state)
	}
}
