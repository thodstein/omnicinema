package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/config"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/streams"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

func newRedirectToLocalServer(t *testing.T) (redirector *httptest.Server, localHits *atomic.Int32) {
	t.Helper()
	hits := &atomic.Int32{}
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("secret"))
	}))
	t.Cleanup(local.Close)
	redirector = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, local.URL+"/secret", http.StatusFound)
	}))
	t.Cleanup(redirector.Close)
	return redirector, hits
}

func TestBuildSearchersGuardsKnabenAndApibayRedirects(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	redirector, localHits := newRedirectToLocalServer(t)

	m := &manifest.Manifest{
		TorrentProviders: manifest.TorrentProviders{
			Aggregators: []manifest.Aggregator{
				{ID: "knaben_public", Type: "knaben", BaseURL: redirector.URL, Priority: 1, Enabled: true},
				{ID: "apibay_public", Type: "apibay", BaseURL: redirector.URL, Priority: 2, Enabled: true},
				{ID: "torrents_csv_public", Type: "torrents_csv", BaseURL: redirector.URL, Priority: 3, Enabled: true},
			},
		},
	}
	searchers := buildSearchers(config.Config{}, m, split, zap.NewNop())
	if len(searchers) != 3 {
		t.Fatalf("searchers = %d, want 3", len(searchers))
	}
	for _, searcher := range searchers {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, searchErr := searcher.Search(ctx, "matrix")
		cancel()
		if searchErr == nil {
			t.Fatalf("%s: redirect to localhost must fail, got nil error", searcher.ID())
		}
	}
	if got := localHits.Load(); got != 0 {
		t.Fatalf("redirect target (local listener) was contacted %d times", got)
	}
}

func TestBuildBalancersGuardsRezkaAndCollapsRedirects(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	redirector, localHits := newRedirectToLocalServer(t)

	m := &manifest.Manifest{
		HTTPBalancers: []manifest.HTTPBalancer{
			{
				ID: "rezka_adapter", Priority: 1, Categories: []string{"movies"},
				BaseURL: redirector.URL, Enabled: true,
			},
			{
				ID: "collaps_adapter", Priority: 2, Categories: []string{"movies"},
				BaseURL: redirector.URL, Enabled: true,
			},
			{
				// Missing client_id must not register the adapter.
				ID: "vkvideo_adapter", Priority: 3, Categories: []string{"movies"},
				BaseURL: "https://web.api.vk.ru", AuthURL: "https://login.vk.ru/?act=get_anonym_token", Enabled: true,
			},
		},
	}
	cfg := config.Config{CollapsToken: "collaps-token"}
	adapters, ids := buildBalancers(cfg, m, split, 2*time.Second, zap.NewNop())
	byID := map[string]streams.Balancer{}
	for _, adapter := range adapters {
		byID[adapter.ID()] = adapter
	}
	if byID["rezka_adapter"] == nil || byID["collaps_adapter"] == nil {
		t.Fatalf("expected rezka/collaps adapters, got ids=%v", ids)
	}
	if byID["vkvideo_adapter"] != nil {
		t.Fatalf("vkvideo_adapter without client_id must not be registered: %v", ids)
	}
	for _, id := range []string{"rezka_adapter", "collaps_adapter"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, searchErr := byID[id].Search(ctx, "Фильм")
		cancel()
		if searchErr == nil {
			t.Fatalf("%s: redirect to localhost must fail, got nil error", id)
		}
	}
	if got := localHits.Load(); got != 0 {
		t.Fatalf("redirect target (local listener) was contacted %d times", got)
	}
}

func TestEmbeddedConfigSkipsJacRedSearcher(t *testing.T) {
	cfg := config.FromLookup(func(key string) string {
		if key == "OMNICINEMA_EMBEDDED" {
			return "1"
		}
		return ""
	})
	if cfg.JacRedURL != "" {
		t.Fatalf("embedded JacRedURL = %q, want empty", cfg.JacRedURL)
	}
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	m := &manifest.Manifest{
		TorrentProviders: manifest.TorrentProviders{
			Aggregators: []manifest.Aggregator{
				{ID: "jacred_local", Type: "jacred", Priority: 1, Enabled: true},
			},
		},
	}
	if searchers := buildSearchers(cfg, m, split, zap.NewNop()); len(searchers) != 0 {
		t.Fatalf("embedded Hub must not register jacred_local on the docker hostname: %v", searchers)
	}
}

func TestHealthProviderRegistryTracksHotReload(t *testing.T) {
	registry := &healthProviderRegistry{}
	registry.setSearchers([]string{"knaben_public"})
	registry.setBalancers([]string{"kodik"})
	names := strings.Join(registry.names(), ",")
	for _, want := range []string{"torrserver", "prowlarr", "jacred", "pocketbase", "knaben_public", streams.BalancerHealthID("kodik")} {
		if !strings.Contains(names, want) {
			t.Fatalf("initial health names %q missing %q", names, want)
		}
	}
	registry.setSearchers([]string{"jacred_local"})
	registry.setBalancers([]string{"rezka_adapter"})
	names = strings.Join(registry.names(), ",")
	if strings.Contains(names, "knaben_public") || strings.Contains(names, streams.BalancerHealthID("kodik")) {
		t.Fatalf("stale provider names after reload: %q", names)
	}
	for _, want := range []string{"jacred_local", streams.BalancerHealthID("rezka_adapter")} {
		if !strings.Contains(names, want) {
			t.Fatalf("reloaded health names %q missing %q", names, want)
		}
	}
}
