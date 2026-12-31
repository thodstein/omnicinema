package balancers

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// TestLiveIVI resolves a real AVOD film and an AVOD series episode through the
// public IVI API and probes the returned MP4 URLs with a Range request (206).
// Disabled unless OMNICINEMA_LIVE_IVI_BASE is set ("1" uses https://api.ivi.ru).
func TestLiveIVI(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_IVI_BASE"))
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_IVI_BASE не задан")
	}
	if base == "1" {
		base = "https://api.ivi.ru"
	}
	referer := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_IVI_REFERER"))
	if referer == "" {
		referer = "http://movie.opera.ivi.ru/"
	}
	adapter := NewIVI(base, referer, "ivi_adapter", &http.Client{Timeout: 25 * time.Second})
	adapter.SetCategories([]string{"movies", "series"})

	filmCtx, filmCancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer filmCancel()
	filmOptions, err := adapter.SearchRequest(filmCtx, streams.ResolveRequest{
		Title: "Матрица времени", Year: 2017, Category: "movies",
	})
	if err != nil {
		t.Fatalf("IVI live film: %v", err)
	}
	if len(filmOptions) == 0 {
		t.Fatal("IVI live film: no options")
	}
	film := filmOptions[0]
	t.Logf("IVI live film OK: %d options, first=%s %s play=%s fallbacks=%d",
		len(filmOptions), film.Quality, film.SourceType, film.PlayURL[:minIntLive(len(film.PlayURL), 80)], len(film.FallbackURLs))
	probeLiveStream(filmCtx, t, film)

	seriesCtx, seriesCancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer seriesCancel()
	seriesOptions, err := adapter.SearchRequest(seriesCtx, streams.ResolveRequest{
		Title: "Волшебная кухня", Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("IVI live series: %v", err)
	}
	if len(seriesOptions) == 0 {
		t.Fatal("IVI live series: no options")
	}
	episode := seriesOptions[0]
	t.Logf("IVI live series OK: %d options, first=%s %s title=%q fallbacks=%d",
		len(seriesOptions), episode.Quality, episode.SourceType, episode.Title, len(episode.FallbackURLs))
	probeLiveStream(seriesCtx, t, episode)
}
