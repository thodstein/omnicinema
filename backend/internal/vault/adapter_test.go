package vault

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/torrents"
)

type fakeVaultSearcher struct {
	results []torrents.Result
	err     error
}

func (f fakeVaultSearcher) ID() string { return "prowlarr_local" }
func (f fakeVaultSearcher) Search(context.Context, string) ([]torrents.Result, error) {
	return f.results, f.err
}

type fakeVaultAdapter struct {
	id    string
	items []Item
	err   error
}

func (f fakeVaultAdapter) ID() string { return f.id }
func (f fakeVaultAdapter) Search(context.Context, string) ([]Item, error) {
	return f.items, f.err
}

func TestVaultMergesIsolatedTorrentsAndAdapters(t *testing.T) {
	searcher := fakeVaultSearcher{results: []torrents.Result{
		{Title: "Allowed", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Tracker: "pornolab"},
		{Title: "Leak", MagnetURI: "magnet:?xt=urn:btih:bbbb", InfoHash: "bbbb", Tracker: "rutracker"},
	}}
	adapter := fakeVaultAdapter{id: "tube_test", items: []Item{
		{ID: "tube:1", Title: "Tube Clip", PlayURL: "https://cdn.example/1.m3u8", PosterURL: "https://img.example/1.jpg", Duration: 300},
		{ID: "tube:2", Title: "Broken"}, // no play/magnet still allowed as metadata? kept if title exists
	}}
	svc := NewService(searcher, []string{"pornolab", "sukebei_nyaa"}, time.Second).WithAdapters(adapter)
	items, err := svc.Catalog(context.Background(), "test")
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3 (1 isolated torrent + 2 adapter): %+v", len(items), items)
	}
	if items[0].ID != "adult:aaaa" || items[1].Provider != "tube_test" || items[1].MediaType != "adult" || items[1].Category != "adult" {
		t.Fatalf("unexpected merged items: %+v", items)
	}
	if items[1].PlayURL != "https://cdn.example/1.m3u8" || items[1].PosterURL != "https://img.example/1.jpg" || items[1].Duration != 300 {
		t.Fatalf("adapter fields lost: %+v", items[1])
	}
	for _, item := range items {
		if item.Title == "Leak" {
			t.Fatal("non-isolated torrent leaked into Vault")
		}
	}
}

func TestVaultHotSwapAdaptersAndIndexers(t *testing.T) {
	searcher := fakeVaultSearcher{results: []torrents.Result{
		{Title: "Allowed", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Tracker: "sukebei_nyaa"},
	}}
	svc := NewService(searcher, []string{"pornolab"}, time.Second)
	if items, err := svc.Catalog(context.Background(), "q"); err != nil || len(items) != 0 {
		t.Fatalf("sukebei_nyaa must be filtered before allowlist update: %+v, %v", items, err)
	}
	svc.SetIsolatedIndexers([]string{"sukebei_nyaa"})
	svc.SetAdapters(fakeVaultAdapter{id: "tube_new", items: []Item{{ID: "t1", Title: "New", PlayURL: "https://cdn.example/t1.m3u8"}}})
	items, err := svc.Catalog(context.Background(), "q")
	if err != nil || len(items) != 2 {
		t.Fatalf("hot-swapped Vault adapters/indexers not applied: %+v, %v", items, err)
	}
}

func TestVaultPartialFailureAndIsolation(t *testing.T) {
	// Prowlarr failed but adapter works: return adapter items.
	failing := fakeVaultSearcher{err: errors.New("prowlarr down")}
	adapter := fakeVaultAdapter{id: "tube", items: []Item{{ID: "1", Title: "Clip", PlayURL: "https://cdn.example/1.m3u8"}}}
	svc := NewService(failing, []string{"pornolab"}, time.Second).WithAdapters(adapter)
	items, err := svc.Catalog(context.Background(), "test")
	if err != nil || len(items) != 1 || items[0].PlayURL == "" {
		t.Fatalf("partial failure: %+v, %v", items, err)
	}
	// Adapter only (no Prowlarr configured) works.
	adapterOnly := NewService(nil, []string{"pornolab"}, time.Second).WithAdapters(adapter)
	if items, err := adapterOnly.Catalog(context.Background(), "test"); err != nil || len(items) != 1 {
		t.Fatalf("adapter-only vault: %+v, %v", items, err)
	}
	// All sources fail -> honest error without leaking upstream query URLs.
	allFail := NewService(failing, []string{"pornolab"}, time.Second).WithAdapters(fakeVaultAdapter{id: "bad", err: errors.New("down")})
	if _, err := allFail.Catalog(context.Background(), "test"); err == nil || strings.Contains(err.Error(), "prowlarr down") {
		t.Fatalf("all failing Vault sources must return sanitized error: %v", err)
	}
	if _, err := NewService(nil, nil, time.Second).Catalog(context.Background(), "test"); err == nil {
		t.Fatal("unconfigured vault must return error")
	}
}
