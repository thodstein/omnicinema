package balancers

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestLiveKodik(t *testing.T) {
	token := os.Getenv("KODIK_TOKEN")
	baseURL := os.Getenv("OMNICINEMA_LIVE_KODIK_BASE")
	if token == "" || baseURL == "" {
		t.Skip("KODIK_TOKEN/OMNICINEMA_LIVE_KODIK_BASE не заданы")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := NewKodik(baseURL, os.Getenv("OMNICINEMA_LIVE_KODIK_PLAYER"), token, "kodik", &http.Client{Timeout: 15 * time.Second})
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Мастер и Маргарита"})
	if err != nil {
		t.Fatalf("Kodik live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("Kodik live: no options")
	}
	t.Logf("Kodik live OK: %d options, first=%s %s", len(options), options[0].Quality, options[0].SourceType)
}

func TestLiveCollaps(t *testing.T) {
	token := os.Getenv("COLLAPS_TOKEN")
	baseURL := os.Getenv("OMNICINEMA_LIVE_COLLAPS_BASE")
	if token == "" || baseURL == "" {
		t.Skip("COLLAPS_TOKEN/OMNICINEMA_LIVE_COLLAPS_BASE не заданы")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := NewCollaps(baseURL, os.Getenv("OMNICINEMA_LIVE_COLLAPS_EMBED"), "https://kinokrad.my", token, "collaps_adapter", &http.Client{Timeout: 15 * time.Second})
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("Collaps live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("Collaps live: no options")
	}
	t.Logf("Collaps live OK: %d options, first=%s %s", len(options), options[0].Quality, options[0].SourceType)
}

func TestLiveAllohaSearch(t *testing.T) {
	token := os.Getenv("ALLOHA_TOKEN")
	baseURL := os.Getenv("OMNICINEMA_LIVE_ALLOHA_BASE")
	if token == "" || baseURL == "" {
		t.Skip("ALLOHA_TOKEN/OMNICINEMA_LIVE_ALLOHA_BASE не заданы")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := NewAlloha(baseURL, "", token, "", "", "alloha_adapter", &http.Client{Timeout: 15 * time.Second})
	item, err := adapter.findItem(ctx, streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("Alloha live search: %v", err)
	}
	if item == nil || item.Token == "" || item.Name == "" {
		t.Fatalf("Alloha live search returned empty item: %+v", item)
	}
	t.Logf("Alloha live search OK: %s (%d), translations=%d", item.Name, item.Year, len(item.Translations))
}

func TestLiveAlloha(t *testing.T) {
	token := os.Getenv("ALLOHA_TOKEN")
	baseURL := os.Getenv("OMNICINEMA_LIVE_ALLOHA_BASE")
	if token == "" || baseURL == "" {
		t.Skip("ALLOHA_TOKEN/OMNICINEMA_LIVE_ALLOHA_BASE не заданы")
	}
	if os.Getenv("ALLOHA_SECRET_TOKEN") == "" {
		t.Skip("ALLOHA_SECRET_TOKEN не задан — live direct-поток Alloha недоступен")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := NewAlloha(baseURL, os.Getenv("OMNICINEMA_LIVE_ALLOHA_LINK"), token, os.Getenv("ALLOHA_SECRET_TOKEN"), os.Getenv("ALLOHA_PUBLIC_IP"), "alloha_adapter", &http.Client{Timeout: 15 * time.Second})
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("Alloha live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("Alloha live: no options")
	}
	t.Logf("Alloha live OK: %d options", len(options))
}
