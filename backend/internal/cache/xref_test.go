package cache

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestXRefMergesTransitivelyAndPersists(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cache.db")
	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	now := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)
	store.WithClock(func() time.Time { return now })

	if merged, err := store.UpsertXRef(ctx, XRef{}); err != nil || !merged.Empty() {
		t.Fatalf("empty upsert: %+v, %v", merged, err)
	}
	// Learn TMDB <-> IMDB from Trakt-like provider.
	if merged, err := store.UpsertXRef(ctx, XRef{TMDBID: 438631, IMDBID: "TT1160419"}); err != nil || merged.TMDBID != 438631 || merged.IMDBID != "tt1160419" {
		t.Fatalf("first upsert: %+v, %v", merged, err)
	}
	// Learn TMDB <-> KP; must keep IMDB too (union row).
	merged, err := store.UpsertXRef(ctx, XRef{TMDBID: 438631, KPID: 409424})
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if merged.TMDBID != 438631 || merged.KPID != 409424 || merged.IMDBID != "tt1160419" {
		t.Fatalf("merged = %+v", merged)
	}
	// Any identifier resolves to the full canonical set.
	for _, query := range []XRef{{TMDBID: 438631}, {KPID: 409424}, {IMDBID: "tt1160419"}} {
		got, err := store.LookupXRef(ctx, query)
		if err != nil {
			t.Fatalf("Lookup %+v: %v", query, err)
		}
		if got.TMDBID != 438631 || got.KPID != 409424 || got.IMDBID != "tt1160419" {
			t.Fatalf("Lookup %+v = %+v", query, got)
		}
	}
	count, err := store.CountXRefs(ctx)
	if err != nil || count != 1 {
		t.Fatalf("count=%d err=%v, want one canonical row", count, err)
	}

	// Persistence across reopen.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.LookupXRef(ctx, XRef{KPID: 409424})
	if err != nil || got.TMDBID != 438631 || got.IMDBID != "tt1160419" {
		t.Fatalf("after reopen: %+v, %v", got, err)
	}
	unknown, err := reopened.LookupXRef(ctx, XRef{TMDBID: 999999})
	if err != nil || unknown.TMDBID != 999999 || unknown.KPID != 0 || unknown.IMDBID != "" {
		t.Fatalf("unknown lookup: %+v, %v", unknown, err)
	}
}
