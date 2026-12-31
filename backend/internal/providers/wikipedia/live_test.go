package wikipedia

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLiveWikipediaMetadata(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_WIKIPEDIA") == "" {
		t.Skip("OMNICINEMA_LIVE_WIKIPEDIA не задан")
	}
	wikiBase := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_WIKIPEDIA_BASE"))
	if wikiBase == "" {
		wikiBase = "https://ru.wikipedia.org"
	}
	wikidataURL := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_WIKIDATA_SPARQL"))
	if wikidataURL == "" {
		wikidataURL = "https://query.wikidata.org/sparql"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client := New(Options{
		WikipediaBaseURL: wikiBase,
		WikidataURL:      wikidataURL,
		Language:         "ru",
		HTTPClient:       &http.Client{Timeout: 20 * time.Second},
	})
	cards, err := client.Search(ctx, "Матрица", 5)
	if err != nil {
		t.Fatalf("live Wikipedia/Wikidata search: %v", err)
	}
	if len(cards) == 0 {
		t.Fatal("live Wikipedia/Wikidata search returned no cards")
	}
	var found bool
	for _, card := range cards {
		if card.IMDBID != nil && *card.IMDBID == "tt0133093" {
			found = true
			if card.Title == "" || card.Year == 0 || card.Overview == "" || len(card.Genres) == 0 ||
				card.TMDBID == nil || *card.TMDBID != 603 || card.KPID == nil || *card.KPID != 301 {
				t.Fatalf("incomplete live card: %+v", card)
			}
			t.Logf("Wikipedia/Wikidata live OK: %s (%d) tmdb=%d kp=%d genres=%s poster=%t overview_len=%d",
				card.Title, card.Year, *card.TMDBID, *card.KPID, strings.Join(card.Genres, ", "),
				card.PosterURL != "", len([]rune(card.Overview)))
			break
		}
	}
	if !found {
		t.Fatalf("live search did not return The Matrix (tt0133093): %+v", cards)
	}
}
