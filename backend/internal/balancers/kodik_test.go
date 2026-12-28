package balancers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func inverseRot18(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'A' && r <= 'Z':
			prev := int(r) - 18
			if prev < 'A' {
				prev += 26
			}
			b.WriteRune(rune(prev))
		case r >= 'a' && r <= 'z':
			prev := int(r) - 18
			if prev < 'a' {
				prev += 26
			}
			b.WriteRune(rune(prev))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func TestKodikMovieAndSeriesSelection(t *testing.T) {
	var postedMu sync.Mutex
	var postedForm map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search":
			if r.URL.Query().Get("token") != "kodik-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"id": "movie-1", "type": "foreign-movie", "link": "//" + r.Host + "/video/1/hash/720p",
						"title": "Дюна", "title_orig": "Dune", "year": 2021,
						"translation": map[string]any{"id": 1, "title": "Дубляж", "type": "voice"},
					},
					{
						"id": "series-2", "type": "foreign-serial", "last_season": 1,
						"title": "Дюна: Пророчество", "year": 2024,
						"translation": map[string]any{"id": 2, "title": "LostFilm", "type": "voice"},
						"seasons": map[string]any{
							"1": map[string]any{"episodes": map[string]string{
								"1": "//" + r.Host + "/video/s1e1",
								"2": "//" + r.Host + "/video/s1e2",
							}},
						},
					},
				},
			})
		case r.URL.Path == "/video/1/hash/720p":
			_, _ = io.WriteString(w, `<script src="/assets/js/app.player_abc.js"></script>
<script>advertDebug domain="cdn1" d_sign="ds" pd="pd" pd_sign="pds" ref="ref" ref_sign="refs" vInfo.type='foreign-movie' vInfo.hash='hhh' vInfo.id='42' preview-icons</script>`)
		case strings.HasPrefix(r.URL.Path, "/assets/js/app.player_"):
			enc := base64.StdEncoding.EncodeToString([]byte("/ftor"))
			_, _ = fmt.Fprintf(w, `$.ajax({type:"POST",url:atob("%s"),cache:false})`, enc)
		case r.URL.Path == "/ftor":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			_ = r.ParseForm()
			form := map[string]string{}
			for k := range r.Form {
				form[k] = r.Form.Get(k)
			}
			postedMu.Lock()
			postedForm = form
			postedMu.Unlock()
			obfuscated := inverseRot18(base64.StdEncoding.EncodeToString([]byte("https://cdn.example/kodik/1080.m3u8")))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"default": 720,
				"links": map[string]any{
					"720":  []map[string]string{{"src": "https://cdn.example/kodik/720.m3u8", "type": "application/x-mpegURL"}},
					"1080": []map[string]string{{"src": obfuscated, "type": "application/x-mpegURL"}},
				},
			})
		case r.URL.Path == "/video/s1e1" || r.URL.Path == "/video/s1e2":
			ep := "1"
			if strings.HasSuffix(r.URL.Path, "e2") {
				ep = "2"
			}
			_, _ = fmt.Fprintf(w, `<script src="/assets/js/app.player_abc.js"></script>
<script>advertDebug domain="cdn1" d_sign="ds" pd="pd" pd_sign="pds" ref="ref" ref_sign="refs" vInfo.type='foreign-serial' vInfo.hash='hhh' vInfo.id='%s' preview-icons</script>`, ep)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewKodik(server.URL, server.URL, "kodik-token", "kodik", server.Client())
	if adapter.ID() != "kodik" {
		t.Fatalf("id = %q", adapter.ID())
	}
	options, err := adapter.Search(context.Background(), "Дюна")
	if err != nil {
		t.Fatalf("Search movie: %v", err)
	}
	if len(options) != 2 {
		t.Fatalf("options = %d, want 2: %+v", len(options), options)
	}
	seenQuality := map[string]bool{}
	for _, opt := range options {
		if opt.ProviderName != "kodik" || opt.SourceType != "hls" || !strings.HasPrefix(opt.PlayURL, "https://cdn.example/kodik/") {
			t.Fatalf("unexpected option: %+v", opt)
		}
		if opt.VoiceStudio == nil || *opt.VoiceStudio != "Дубляж" {
			t.Fatalf("voice studio lost: %+v", opt)
		}
		seenQuality[opt.Quality] = true
	}
	if !seenQuality["1080p"] || !seenQuality["720p"] {
		t.Fatalf("qualities = %v", seenQuality)
	}
	postedMu.Lock()
	gotForm := postedForm
	postedMu.Unlock()
	if gotForm["d"] != "cdn1" || gotForm["d_sign"] != "ds" || gotForm["pd_sign"] != "pds" || gotForm["hash"] != "hhh" || gotForm["id"] != "42" || gotForm["type"] != "foreign-movie" {
		t.Fatalf("POST form mismatch: %+v", gotForm)
	}

	// Series: episode 2 of season 1 must select the matching link.
	episodeOptions, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна: Пророчество", Season: 1, Episode: 2,
	})
	if err != nil {
		t.Fatalf("SearchRequest series: %v", err)
	}
	if len(episodeOptions) != 2 {
		t.Fatalf("episode options = %d: %+v", len(episodeOptions), episodeOptions)
	}
	if episodeOptions[0].SourceType != "hls" || !strings.Contains(episodeOptions[0].SourceID, ":s1:e2:") || !strings.Contains(episodeOptions[0].Title, "сезон 1, серия 2") {
		t.Fatalf("episode metadata wrong: %+v", episodeOptions[0])
	}
	if episodeOptions[0].VoiceStudio == nil || *episodeOptions[0].VoiceStudio != "LostFilm" {
		t.Fatalf("series voice studio wrong: %+v", episodeOptions[0])
	}
}

func TestKodikValidationAndErrors(t *testing.T) {
	if _, err := NewKodik("https://kodik.example", "https://player.example", "", "kodik", nil).Search(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "KODIK_TOKEN") {
		t.Fatalf("missing token error = %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			_, _ = io.WriteString(w, `{"results":[]}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	if _, err := NewKodik(server.URL, server.URL, "tok", "kodik", server.Client()).Search(context.Background(), "нет такого"); err == nil {
		t.Fatal("empty results must fail")
	}
}
