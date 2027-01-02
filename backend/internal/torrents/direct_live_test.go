package torrents

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Живые проверки прямых торрент-поисковиков запускаются только при
// OMNICINEMA_LIVE_DIRECT_TRACKERS=1 (VPN/сеть разработчика). Для каждого
// трекера запрос "matrix" обязателен; дополнительно проверяется локальный
// запрос, чтобы убедиться в реальном разборе выдачи.
var directLiveDefaults = map[string]string{
	"anidub":     "https://tr.anidub.com",
	"anifilm":    "https://anifilm.pro",
	"aniliberty": "https://aniliberty.top",
	"anistar":    "https://anistar.org",
	"megapeer":   "https://megapeer.vip",
	"rutor":      "https://rutor.is",
	"selezen":    "https://use.selezen.club",
}

var directLiveNativeQuery = map[string]string{
	"anidub":     "наруто",
	"anifilm":    "ван",
	"aniliberty": "наруто",
	"anistar":    "наруто",
	"megapeer":   "матрица",
	"rutor":      "матрица",
	"selezen":    "матрица",
}

func directLiveBaseURL(name string) string {
	envName := "OMNICINEMA_LIVE_DIRECT_" + strings.ToUpper(name) + "_URL"
	if override := strings.TrimSpace(os.Getenv(envName)); override != "" {
		return override
	}
	return directLiveDefaults[name]
}

func validateDirectLiveResults(t *testing.T, label string, results []Result) {
	t.Helper()
	for i, res := range results {
		lowerMagnet := strings.ToLower(res.MagnetURI)
		if !strings.HasPrefix(lowerMagnet, "magnet:?xt=urn:btih:") {
			t.Fatalf("%s[%d] invalid magnet: %q", label, i, res.MagnetURI)
		}
		if !validInfoHash(res.InfoHash) || strings.ToLower(res.InfoHash) != res.InfoHash {
			t.Fatalf("%s[%d] invalid info hash: %q", label, i, res.InfoHash)
		}
		if !strings.Contains(lowerMagnet, res.InfoHash) {
			t.Fatalf("%s[%d] magnet %q does not contain hash %q", label, i, res.MagnetURI, res.InfoHash)
		}
		if strings.TrimSpace(res.Title) == "" {
			t.Fatalf("%s[%d] empty title", label, i)
		}
		if strings.TrimSpace(res.Tracker) == "" {
			t.Fatalf("%s[%d] empty tracker", label, i)
		}
		if res.Seeders < 0 || res.SizeBytes < 0 {
			t.Fatalf("%s[%d] negative counters: %+v", label, i, res)
		}
	}
	if len(results) > 0 {
		first := results[0]
		t.Logf("%s: %d results; first: title=%q hash=%s seeders=%d size=%d tracker=%q category=%q date=%s",
			label, len(results), first.Title, first.InfoHash, first.Seeders, first.SizeBytes,
			first.Tracker, first.Category, first.PublishDate)
	} else {
		t.Logf("%s: 0 results", label)
	}
}

func TestLiveDirectTrackers(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_DIRECT_TRACKERS") != "1" {
		t.Skip("OMNICINEMA_LIVE_DIRECT_TRACKERS не задан")
	}
	for _, name := range SupportedDirectTrackers() {
		name := name
		t.Run(name, func(t *testing.T) {
			baseURL := directLiveBaseURL(name)
			if baseURL == "" {
				t.Fatalf("%s: base URL не задан", name)
			}
			searcher, ok := NewDirectTracker(name, baseURL, "", &http.Client{Timeout: 15 * time.Second})
			if !ok {
				t.Fatalf("%s: не зарегистрирован", name)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			results, err := searcher.Search(ctx, "matrix")
			if err != nil {
				t.Errorf("%s: поиск matrix: %v", name, err)
			} else {
				validateDirectLiveResults(t, name+" matrix", results)
			}
			nativeQuery := directLiveNativeQuery[name]
			if nativeQuery == "" {
				return
			}
			nativeCtx, nativeCancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer nativeCancel()
			nativeResults, err := searcher.Search(nativeCtx, nativeQuery)
			if err != nil {
				t.Errorf("%s: поиск %q: %v", name, nativeQuery, err)
				return
			}
			if len(nativeResults) == 0 {
				t.Errorf("%s: поиск %q вернул 0 результатов", name, nativeQuery)
			}
			validateDirectLiveResults(t, name+" "+nativeQuery, nativeResults)
		})
	}
}
