package catalog_test

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/providers/okru"
	"github.com/thodstein/omnicinema/backend/internal/providers/peertube"
	"github.com/thodstein/omnicinema/backend/internal/providers/rutube"
	"github.com/thodstein/omnicinema/backend/internal/providers/vkvideo"
	"github.com/thodstein/omnicinema/backend/internal/providers/youtube"
)

// TestLiveCatalogVideoSources wires the five live video metadata providers
// into the catalog service and verifies merged search and the shared
// "Все источники" home shelf. Enabled by OMNICINEMA_LIVE_VIDEO_SOURCES.
func TestLiveCatalogVideoSources(t *testing.T) {
	if strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_VIDEO_SOURCES")) == "" {
		t.Skip("OMNICINEMA_LIVE_VIDEO_SOURCES не задан")
	}
	httpClient := &http.Client{Timeout: 20 * time.Second}
	providers := []catalog.Provider{
		vkvideo.New(vkvideo.Options{
			ID: "vkvideo", BaseURL: "https://web.api.vk.ru",
			AuthURL: "https://login.vk.ru/?act=get_anonym_token", ClientID: "6287487",
			Query: "фильм", ShelfTitle: "VK Видео",
			SourceURLTemplate: "https://vk.com/video{owner_id}_{video_id}",
			HTTPClient:        httpClient,
		}),
		okru.New(okru.Options{
			ID: "okru", BaseURL: "https://ok.ru", Query: "фильм", ShelfTitle: "OK.ru",
			SourceURLTemplate: "https://ok.ru/video/{video_id}", HTTPClient: httpClient,
		}),
		peertube.New(peertube.Options{
			ID: "peertube", BaseURL: "https://sepiasearch.org", Query: "documentary", ShelfTitle: "PeerTube",
			SourceURLTemplate: "https://{host}/w/{uuid}", HTTPClient: httpClient,
		}),
		rutube.New(rutube.Options{
			ID: "rutube", BaseURL: "https://rutube.ru", Query: "фильм", ShelfTitle: "RuTube",
			SourceURLTemplate: "https://rutube.ru/video/{video_id}/", HTTPClient: httpClient,
		}),
		youtube.New(youtube.Options{
			ID: "youtube", BaseURL: "https://www.youtube.com",
			Instances: []string{"https://api.piped.private.coffee", "https://pipedapi.ducks.party"},
			Query:     "документальный фильм", ShelfTitle: "YouTube",
			SourceURLTemplate:    "https://www.youtube.com/watch?v={video_id}",
			ThumbnailURLTemplate: "https://i.ytimg.com/vi/{video_id}/hqdefault.jpg",
			HTTPClient:           httpClient,
		}),
	}
	service := catalog.NewService(catalog.Options{
		Providers: providers,
		Allowlist: []string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"},
		Timeout:   4500 * time.Millisecond,
	})

	searchCtx, searchCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer searchCancel()
	cards, err := service.Search(searchCtx, "матрица", "standard", "")
	if err != nil {
		t.Fatalf("catalog search: %v", err)
	}
	searchPrefixes := map[string]int{}
	for _, card := range cards {
		searchPrefixes[sourcePrefix(card.ID)]++
	}
	t.Logf("catalog search «матрица»: %d cards, sources=%v", len(cards), searchPrefixes)
	if len(searchPrefixes) == 0 {
		t.Fatal("catalog search returned no cards from video sources")
	}

	homeCtx, homeCancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer homeCancel()
	shelves, err := service.Home(homeCtx, "standard", "")
	if err != nil {
		t.Fatalf("catalog home: %v", err)
	}
	var allSources *catalog.Shelf
	var shelfIDs []string
	for i := range shelves {
		shelfIDs = append(shelfIDs, shelves[i].ID)
		if shelves[i].ID == "all_sources" {
			allSources = &shelves[i]
		}
	}
	if allSources == nil {
		t.Fatalf("home shelves missing all_sources: %v", shelfIDs)
	}
	if allSources.Title != "Все источники" {
		t.Fatalf("all_sources title = %q", allSources.Title)
	}
	homePrefixes := map[string]int{}
	for _, card := range allSources.Items {
		homePrefixes[sourcePrefix(card.ID)]++
	}
	t.Logf("catalog home all_sources: %d cards, sources=%v, shelves=%v", len(allSources.Items), homePrefixes, shelfIDs)
	if len(homePrefixes) == 0 {
		t.Fatal("all_sources shelf has no cards from video sources")
	}
	if len(homePrefixes) < 2 {
		t.Logf("warning: only %d video source contributed to all_sources (network dependent)", len(homePrefixes))
	}

	// Kids profile is fail-closed: cards carry no age rating, so nothing from
	// these sources may leak into the kids home.
	kidsCtx, kidsCancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer kidsCancel()
	kidsShelves, err := service.Home(kidsCtx, "kids", "")
	if err != nil {
		t.Fatalf("catalog kids home: %v", err)
	}
	for _, shelf := range kidsShelves {
		for _, card := range shelf.Items {
			if isVideoSourceCard(card.ID) {
				t.Fatalf("video source card leaked into kids profile: %s (%s)", card.ID, card.Title)
			}
		}
	}
}

func sourcePrefix(id string) string {
	if idx := strings.Index(id, ":"); idx > 0 {
		return id[:idx]
	}
	return id
}

func isVideoSourceCard(id string) bool {
	switch sourcePrefix(id) {
	case "vkvideo", "okru", "peertube", "rutube", "youtube":
		return true
	}
	return false
}
