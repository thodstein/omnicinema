package streams

import (
	"context"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/torrents"
)

func TestResolverCachesDynamicResultsForFiveMinutes(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	searcher := &fakeSearcher{id: "prowlarr_local", results: []torrents.Result{
		{Title: "Dune.2021.1080p", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 30, Tracker: "rutracker"},
	}}
	resolver := NewResolver([]torrents.Searcher{searcher}, nil, time.Second)
	resolver.now = func() time.Time { return now }

	first, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Дюна"})
	if err != nil || len(first) != 1 {
		t.Fatalf("first resolve: %+v, %v", first, err)
	}
	if searcher.calls.Load() != 1 {
		t.Fatalf("expected one provider call, got %d", searcher.calls.Load())
	}

	// Same query within TTL is served from cache without touching providers.
	second, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "  дюна "})
	if err != nil || len(second) != 1 {
		t.Fatalf("second resolve: %+v, %v", second, err)
	}
	if searcher.calls.Load() != 1 {
		t.Fatalf("cache hit must not call providers again, calls = %d", searcher.calls.Load())
	}
	// Mutating the returned slice must not corrupt the cache.
	second[0].Title = "mutated"

	now = now.Add(4 * time.Minute)
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Дюна"}); err != nil {
		t.Fatal(err)
	}
	if searcher.calls.Load() != 1 {
		t.Fatal("cache must live 5 minutes")
	}

	now = now.Add(2 * time.Minute)
	third, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Дюна"})
	if err != nil {
		t.Fatal(err)
	}
	if searcher.calls.Load() != 2 {
		t.Fatalf("expired cache must refetch, calls = %d", searcher.calls.Load())
	}
	if third[0].Title != "Dune.2021.1080p" {
		t.Fatalf("cache must not be affected by caller mutations: %q", third[0].Title)
	}

	// Different preferred studio is a distinct cache key.
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Дюна", PreferredStudio: "Дубляж"}); err != nil {
		t.Fatal(err)
	}
	if searcher.calls.Load() != 3 {
		t.Fatalf("different preferred studio must not share the cache entry, calls = %d", searcher.calls.Load())
	}
}
