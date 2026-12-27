package streams

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/cache"
	"github.com/thodstein/omnicinema/backend/internal/torrents"
)

func TestResolverPersistentSQLiteCacheAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "cache.db")
	store, err := cache.Open(path)
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer store.Close()

	searcher := &fakeSearcher{id: "prowlarr_local", results: []torrents.Result{
		{Title: "Film.2024.1080p.WEB-DL", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 20, Tracker: "rutracker"},
	}}
	first := NewResolver([]torrents.Searcher{searcher}, nil, time.Second).WithCacheStore(store)
	options, err := first.Resolve(context.Background(), ResolveRequest{Title: "Фильм"})
	if err != nil || len(options) != 1 {
		t.Fatalf("first resolve: %+v, %v", options, err)
	}
	if searcher.calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", searcher.calls.Load())
	}

	// A brand-new Resolver instance (modeling a Hub restart) shares only the
	// SQLite store: the cached options must be served from disk without providers.
	second := NewResolver([]torrents.Searcher{searcher}, nil, time.Second).WithCacheStore(store)
	cached, err := second.Resolve(context.Background(), ResolveRequest{Title: "Фильм"})
	if err != nil || len(cached) != 1 {
		t.Fatalf("cached resolve: %+v, %v", cached, err)
	}
	if searcher.calls.Load() != 1 {
		t.Fatalf("SQLite cache hit must not call providers again: calls = %d", searcher.calls.Load())
	}
	if cached[0].Title != "Film.2024.1080p.WEB-DL" || cached[0].MagnetURI == nil || *cached[0].MagnetURI != "magnet:?xt=urn:btih:aaaa" {
		t.Fatalf("cached option corrupted after JSON round-trip: %+v", cached[0])
	}
	if cached[0].Seeders == nil || *cached[0].Seeders != 20 || cached[0].Quality != "1080p" || cached[0].PlayURL == "" {
		t.Fatalf("cached option fields lost: %+v", cached[0])
	}
}

func TestResolverExcludedTrackersBumpPersistentNamespace(t *testing.T) {
	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer store.Close()

	searcher := &fakeSearcher{id: "prowlarr_local", results: []torrents.Result{
		{Title: "Film.2024.1080p", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 50, Tracker: "rutracker"},
		{Title: "Vault.2024.1080p", MagnetURI: "magnet:?xt=urn:btih:bbbb", InfoHash: "bbbb", Seeders: 500, Tracker: "pornolab"},
	}}
	resolver := NewResolver([]torrents.Searcher{searcher}, nil, time.Second).WithCacheStore(store)
	first, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Film"})
	if err != nil || len(first) != 2 {
		t.Fatalf("initial resolve: %+v, %v", first, err)
	}
	// Isolation change must invalidate the persistent entry, not serve the
	// previously cached adult tracker result from SQLite.
	resolver.SetExcludedTrackers("pornolab")
	second, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Film"})
	if err != nil || len(second) != 1 || second[0].PlayURL != "magnet:?xt=urn:btih:aaaa" {
		t.Fatalf("resolve after SetExcludedTrackers: %+v, %v", second, err)
	}
	if searcher.calls.Load() != 2 {
		t.Fatalf("excluded-tracker change must bypass persistent cache: calls = %d", searcher.calls.Load())
	}
	// Namespace change also must not reuse the cached entry.
	resolver.SetCacheNamespace("manifest-2")
	if _, err := resolver.Resolve(context.Background(), ResolveRequest{Title: "Film"}); err != nil {
		t.Fatalf("resolve after SetCacheNamespace: %v", err)
	}
	if searcher.calls.Load() != 3 {
		t.Fatalf("namespace change must invalidate cache: calls = %d", searcher.calls.Load())
	}
}
