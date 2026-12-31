package wikipedia

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const wikiPagesFixture = `{
  "query": {
    "pages": {
      "42958": {
        "pageid": 42958,
        "title": "Матрица (фильм)",
        "index": 1,
        "fullurl": "https://ru.wikipedia.org/wiki/Матрица_(фильм)",
        "pageprops": {"wikibase_item": "Q83495", "page_image": "Matrix-DVD.jpg"},
        "extract": "«Матрица» — научно-фантастический боевик.\n\nВторая строка."
      },
      "19999": {
        "pageid": 19999,
        "title": "Матрица",
        "index": 2,
        "fullurl": "https://ru.wikipedia.org/wiki/Матрица",
        "pageprops": {"wikibase_item": "Q12826875"},
        "extract": "Значения."
      },
      "777": {
        "pageid": 777,
        "title": "Игра престолов (телесериал)",
        "index": 3,
        "fullurl": "https://ru.wikipedia.org/wiki/Игра_престолов",
        "pageprops": {"wikibase_item": "Q23572"},
        "thumbnail": {"source": "https://thumb.wikimedia.org/got.jpg"},
        "extract": "Сериал."
      },
      "888": {
        "pageid": 888,
        "title": "Без викиданных",
        "index": 4,
        "fullurl": "https://ru.wikipedia.org/wiki/Без_викиданных",
        "extract": "x"
      }
    }
  }
}`

func sparqlRow(qid, label, description, enLabel string, fields map[string]string) map[string]any {
	row := map[string]any{
		"item":            map[string]string{"type": "uri", "value": "http://www.wikidata.org/entity/" + qid},
		"itemLabel":       map[string]string{"type": "literal", "value": label},
		"itemDescription": map[string]string{"type": "literal", "value": description},
		"enLabel":         map[string]string{"type": "literal", "value": enLabel},
	}
	for key, value := range fields {
		valueType := "literal"
		if key == "instance" {
			valueType = "uri"
			value = "http://www.wikidata.org/entity/" + value
		}
		row[key] = map[string]string{"type": valueType, "value": value}
	}
	return row
}

func sparqlFixture() string {
	rows := []map[string]any{
		sparqlRow("Q83495", "Матрица", "фильм братьев Вачовски (1999)", "The Matrix", map[string]string{
			"instance": "Q11424", "imdb": "tt0133093", "tmdbMovie": "603", "kp": "301",
			"pub": "+1999-03-31T00:00:00Z", "genreLabel": "научно-фантастический фильм",
		}),
		sparqlRow("Q83495", "Матрица", "фильм братьев Вачовски (1999)", "The Matrix", map[string]string{
			"pub": "+1999-06-17T00:00:00Z", "genreLabel": "боевик",
		}),
		sparqlRow("Q83495", "Матрица", "фильм братьев Вачовски (1999)", "The Matrix", map[string]string{
			"genreLabel": "научно-фантастический фильм",
		}),
		sparqlRow("Q23572", "Игра престолов", "телесериал", "Game of Thrones", map[string]string{
			"instance": "Q5398426", "imdb": "tt0944947", "tmdbTv": "1399", "kp": "464963",
			"pub": "+2011-04-17T00:00:00Z", "genreLabel": "фэнтези",
		}),
		sparqlRow("Q23572", "Игра престолов", "телесериал", "Game of Thrones", map[string]string{
			"genreLabel": "драма",
		}),
		sparqlRow("Q12826875", "Матрица", "значения", "", map[string]string{
			"instance": "Q4167410",
		}),
	}
	payload := map[string]any{
		"results": map[string]any{"bindings": rows},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func TestSearchSuccess(t *testing.T) {
	var mu sync.Mutex
	var accept, userAgent, sparqlQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/w/api.php":
			query := r.URL.Query()
			if query.Get("action") != "query" || query.Get("generator") != "search" ||
				query.Get("gsrsearch") != "Матрица" || query.Get("exintro") != "1" ||
				query.Get("explaintext") != "1" || !strings.Contains(query.Get("prop"), "pageprops") ||
				!strings.Contains(query.Get("ppprop"), "wikibase_item") {
				t.Errorf("unexpected wikipedia query: %s", r.URL.RawQuery)
			}
			if query.Get("gsrlimit") == "" {
				t.Errorf("gsrlimit missing")
			}
			mu.Lock()
			accept = r.Header.Get("Accept")
			userAgent = r.Header.Get("User-Agent")
			mu.Unlock()
			_, _ = io.WriteString(w, wikiPagesFixture)
		case "/sparql":
			mu.Lock()
			sparqlQuery = r.URL.Query().Get("query")
			mu.Unlock()
			if r.Header.Get("Accept") != "application/sparql-results+json" {
				t.Errorf("SPARQL Accept = %q", r.Header.Get("Accept"))
			}
			if r.URL.Query().Get("format") != "json" {
				t.Errorf("SPARQL format = %q", r.URL.Query().Get("format"))
			}
			_, _ = io.WriteString(w, sparqlFixture())
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := New(Options{
		WikipediaBaseURL: server.URL,
		WikidataURL:      server.URL + "/sparql",
		Language:         "ru",
		HTTPClient:       server.Client(),
	})
	if client.ID() != "wikipedia_wikidata" {
		t.Fatalf("ID = %q", client.ID())
	}
	if cats := client.Categories(); len(cats) != 2 || cats[0] != "movies" || cats[1] != "series" {
		t.Fatalf("Categories = %v", cats)
	}

	cards, err := client.Search(context.Background(), "  Матрица  ", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if accept != "application/json" || !strings.Contains(userAgent, "OmniCinema") {
		t.Fatalf("headers accept=%q ua=%q", accept, userAgent)
	}
	mu.Lock()
	query := sparqlQuery
	mu.Unlock()
	if !strings.Contains(query, "wd:Q83495 wd:Q12826875 wd:Q23572") {
		t.Fatalf("SPARQL VALUES missing expected items: %s", query)
	}
	if !strings.Contains(query, `wikibase:language "ru,en"`) {
		t.Fatalf("SPARQL language missing: %s", query)
	}

	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2 (film + series, disambiguation skipped): %+v", len(cards), cards)
	}
	movie := cards[0]
	if movie.ID != "wikidata:Q83495" || movie.MediaType != "movie" || movie.Category != "movies" {
		t.Fatalf("unexpected movie identity: %+v", movie)
	}
	if movie.Title != "Матрица" || movie.OriginalTitle != "The Matrix" || movie.Year != 1999 {
		t.Fatalf("unexpected movie title/year: %+v", movie)
	}
	if movie.IMDBID == nil || *movie.IMDBID != "tt0133093" ||
		movie.TMDBID == nil || *movie.TMDBID != 603 ||
		movie.KPID == nil || *movie.KPID != 301 {
		t.Fatalf("unexpected movie ids: imdb=%v tmdb=%v kp=%v", movie.IMDBID, movie.TMDBID, movie.KPID)
	}
	if movie.Overview != "«Матрица» — научно-фантастический боевик. Вторая строка." {
		t.Fatalf("overview = %q", movie.Overview)
	}
	if len(movie.Genres) != 2 || movie.Genres[0] != "научно-фантастический фильм" || movie.Genres[1] != "боевик" {
		t.Fatalf("genres = %v", movie.Genres)
	}
	wantPoster := server.URL + "/wiki/Special:FilePath/Matrix-DVD.jpg?width=400"
	if movie.PosterURL != wantPoster {
		t.Fatalf("poster = %q, want %q", movie.PosterURL, wantPoster)
	}
	if movie.SourceURL != "https://ru.wikipedia.org/wiki/Матрица_(фильм)" {
		t.Fatalf("source url = %q", movie.SourceURL)
	}

	series := cards[1]
	if series.ID != "wikidata:Q23572" || series.MediaType != "series" || series.Category != "series" {
		t.Fatalf("unexpected series identity: %+v", series)
	}
	if series.Title != "Игра престолов" || series.OriginalTitle != "Game of Thrones" || series.Year != 2011 {
		t.Fatalf("unexpected series title/year: %+v", series)
	}
	if series.TMDBID == nil || *series.TMDBID != 1399 || series.KPID == nil || *series.KPID != 464963 ||
		series.IMDBID == nil || *series.IMDBID != "tt0944947" {
		t.Fatalf("unexpected series ids: %+v", series)
	}
	if series.PosterURL != "https://thumb.wikimedia.org/got.jpg" {
		t.Fatalf("series poster = %q", series.PosterURL)
	}
	if len(series.Genres) != 2 || series.Genres[0] != "фэнтези" || series.Genres[1] != "драма" {
		t.Fatalf("series genres = %v", series.Genres)
	}

	limited, err := client.Search(context.Background(), "Матрица", 1)
	if err != nil || len(limited) != 1 || limited[0].ID != "wikidata:Q83495" {
		t.Fatalf("limited search = %+v, %v", limited, err)
	}
}

func TestSearchEmptyAndNoFilmMatches(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/w/api.php":
			_, _ = io.WriteString(w, `{"query":{"pages":{"1":{"pageid":1,"title":"Матрица","index":1,"pageprops":{"wikibase_item":"Q12826875"}}}}}`)
		case "/sparql":
			_, _ = io.WriteString(w, sparqlFixture())
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(Options{WikipediaBaseURL: server.URL, WikidataURL: server.URL + "/sparql", Language: "ru", HTTPClient: server.Client()})
	if cards, err := client.Search(context.Background(), "Матрица", 5); err != nil || len(cards) != 0 {
		t.Fatalf("non-film pages must yield no cards: %+v, %v", cards, err)
	}
	emptyWiki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"query":{"pages":{}}}`)
	}))
	defer emptyWiki.Close()
	emptyClient := New(Options{WikipediaBaseURL: emptyWiki.URL, WikidataURL: emptyWiki.URL + "/sparql", HTTPClient: emptyWiki.Client()})
	if cards, err := emptyClient.Search(context.Background(), "нет такого", 5); err != nil || len(cards) != 0 {
		t.Fatalf("empty search must yield no cards: %+v, %v", cards, err)
	}
}

func TestSearchErrors(t *testing.T) {
	clientNoConfig := New(Options{})
	if _, err := clientNoConfig.Search(context.Background(), "Матрица", 5); err == nil {
		t.Fatal("missing endpoints must fail")
	}
	if _, err := New(Options{WikipediaBaseURL: "https://ru.wikipedia.org", WikidataURL: "https://query.wikidata.org/sparql"}).Search(context.Background(), "   ", 5); err == nil {
		t.Fatal("empty query must fail")
	}

	cases := []struct {
		name      string
		wikiCode  int
		wikiBody  string
		sparqlErr bool
	}{
		{name: "wiki-500", wikiCode: http.StatusInternalServerError, wikiBody: "err"},
		{name: "wiki-429", wikiCode: http.StatusTooManyRequests, wikiBody: "limit"},
		{name: "wiki-bad-json", wikiCode: http.StatusOK, wikiBody: "{broken"},
		{name: "sparql-500", wikiCode: http.StatusOK, wikiBody: wikiPagesFixture, sparqlErr: true},
		{name: "sparql-bad-json", wikiCode: http.StatusOK, wikiBody: wikiPagesFixture, sparqlErr: false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/w/api.php" {
					w.WriteHeader(tc.wikiCode)
					_, _ = io.WriteString(w, tc.wikiBody)
					return
				}
				if tc.sparqlErr {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				_, _ = io.WriteString(w, `{not-json`)
			}))
			defer server.Close()
			client := New(Options{WikipediaBaseURL: server.URL, WikidataURL: server.URL + "/sparql", Language: "ru", HTTPClient: server.Client()})
			if _, err := client.Search(context.Background(), "Матрица", 5); err == nil {
				t.Fatal("expected error")
			}
		})
	}

	timeoutServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer timeoutServer.Close()
	timeoutClient := New(Options{WikipediaBaseURL: timeoutServer.URL, WikidataURL: timeoutServer.URL + "/sparql", HTTPClient: timeoutServer.Client()})
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	_, err := timeoutClient.Search(ctx, "Матрица", 5)
	if err == nil || !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "deadline") && !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("timeout error = %v", err)
	}
}

func TestSearchRetriesBusyAndFailsFastOnApiErrors(t *testing.T) {
	var mu sync.Mutex
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/w/api.php":
			mu.Lock()
			attempts++
			current := attempts
			mu.Unlock()
			if current == 1 {
				_, _ = io.WriteString(w, `{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy. Please try again later."}}`)
				return
			}
			_, _ = io.WriteString(w, wikiPagesFixture)
		case "/sparql":
			_, _ = io.WriteString(w, sparqlFixture())
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(Options{WikipediaBaseURL: server.URL, WikidataURL: server.URL + "/sparql", Language: "ru", HTTPClient: server.Client()})
	cards, err := client.Search(context.Background(), "Матрица", 5)
	if err != nil {
		t.Fatalf("busy retry Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("busy retry cards = %d, want 2", len(cards))
	}
	mu.Lock()
	gotAttempts := attempts
	mu.Unlock()
	if gotAttempts != 2 {
		t.Fatalf("wiki attempts = %d, want 2 (one retry after busy)", gotAttempts)
	}

	var badAttempts int
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badAttempts++
		_, _ = io.WriteString(w, `{"error":{"code":"badquery","info":"bad search"}}`)
	}))
	defer badServer.Close()
	badClient := New(Options{WikipediaBaseURL: badServer.URL, WikidataURL: badServer.URL + "/sparql", Language: "ru", HTTPClient: badServer.Client()})
	if _, err := badClient.Search(context.Background(), "Матрица", 5); err == nil {
		t.Fatal("non-retryable API error must fail")
	}
	if badAttempts != 1 {
		t.Fatalf("non-retryable API error attempts = %d, want 1", badAttempts)
	}
}

func TestHelpers(t *testing.T) {
	if got := cleanWikipediaTitle("Матрица (фильм)"); got != "Матрица" {
		t.Fatalf("cleanWikipediaTitle = %q", got)
	}
	if got := cleanWikipediaTitle("Матрица: Воскрешение"); got != "Матрица: Воскрешение" {
		t.Fatalf("cleanWikipediaTitle = %q", got)
	}
	if got := cleanWikipediaTitle("Оно (фильм, 2017)"); got != "Оно" {
		t.Fatalf("cleanWikipediaTitle = %q", got)
	}
	if got := parseWikidataYear("+1999-03-31T00:00:00Z"); got != 1999 {
		t.Fatalf("parseWikidataYear = %d", got)
	}
	if got := parseWikidataYear("-0300-01-01T00:00:00Z"); got != 0 {
		t.Fatalf("parseWikidataYear BC = %d", got)
	}
	genres := limitGenres([]string{"боевик", "Боевик", " ", "драма", "триллер", "ужасы"}, 3)
	if len(genres) != 3 || genres[0] != "боевик" || genres[1] != "драма" || genres[2] != "триллер" {
		t.Fatalf("limitGenres = %v", genres)
	}
	long := strings.Repeat("слово ", 400)
	cleaned := cleanExtract(long)
	if !strings.HasSuffix(cleaned, "…") || len([]rune(cleaned)) > maxOverviewRunes {
		t.Fatalf("cleanExtract length = %d", len([]rune(cleaned)))
	}
}
