package vault

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/torrents"
)

type fakeSearcher struct {
	results []torrents.Result
	err     error
	calls   int
}

func (f *fakeSearcher) ID() string { return "prowlarr_local" }
func (f *fakeSearcher) Search(ctx context.Context, query string) ([]torrents.Result, error) {
	f.calls++
	return f.results, f.err
}

func TestCatalogReturnsOnlyIsolatedIndexers(t *testing.T) {
	searcher := &fakeSearcher{results: []torrents.Result{
		{Title: "Vault item 1", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 30, Tracker: "pornolab", SizeBytes: 1000},
		{Title: "Public tracker leak", MagnetURI: "magnet:?xt=urn:btih:bbbb", InfoHash: "bbbb", Seeders: 500, Tracker: "rutracker"},
		{Title: "Vault item 2", MagnetURI: "magnet:?xt=urn:btih:cccc", InfoHash: "cccc", Seeders: 10, Tracker: "Sukebei_Nyaa"},
		{Title: "Duplicate", MagnetURI: "magnet:?xt=urn:btih:aaaa", InfoHash: "aaaa", Seeders: 30, Tracker: "pornolab"},
	}}
	service := NewService(searcher, []string{"pornolab", "sukebei_nyaa"}, time.Second)
	items, err := service.Catalog(context.Background(), "запрос")
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2 (public tracker and duplicate must be dropped): %+v", len(items), items)
	}
	if items[0].ID != "adult:aaaa" || items[0].MediaType != "adult" || items[0].Category != "adult" || items[0].Tracker != "pornolab" {
		t.Fatalf("unexpected first item: %+v", items[0])
	}
	if items[1].Tracker != "Sukebei_Nyaa" || items[1].ID != "adult:cccc" {
		t.Fatalf("tracker match must be case-insensitive: %+v", items[1])
	}
}

func TestCatalogValidationAndErrors(t *testing.T) {
	searcher := &fakeSearcher{}
	service := NewService(searcher, []string{"pornolab"}, time.Second)
	if _, err := service.Catalog(context.Background(), "   "); !errors.Is(err, ErrEmptyQuery) {
		t.Fatalf("empty query error = %v", err)
	}
	if searcher.calls != 0 {
		t.Fatal("searcher must not be called for an empty query")
	}
	failing := NewService(&fakeSearcher{err: errors.New("prowlarr down")}, []string{"pornolab"}, time.Second)
	if _, err := failing.Catalog(context.Background(), "q"); err == nil {
		t.Fatal("searcher failure must be returned")
	}
	noSearcher := NewService(nil, []string{"pornolab"}, time.Second)
	if _, err := noSearcher.Catalog(context.Background(), "q"); err == nil {
		t.Fatal("missing searcher must fail")
	}
	// No isolated indexers configured => nothing can leak.
	empty := NewService(&fakeSearcher{results: []torrents.Result{{Title: "x", MagnetURI: "magnet:?xt=urn:btih:dddd", Tracker: "pornolab"}}}, nil, time.Second)
	items, err := empty.Catalog(context.Background(), "q")
	if err != nil || len(items) != 0 {
		t.Fatalf("without isolated indexers catalog must be empty: %+v, %v", items, err)
	}
}
