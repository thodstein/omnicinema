package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

type extrasStubProvider struct {
	id         string
	seasonsFn  func(ctx context.Context, mediaID string, season int) ([]catalog.Season, error)
	videosFn   func(ctx context.Context, req catalog.VideoRequest) ([]catalog.Video, error)
	peopleFn   func(ctx context.Context, query string, limit int) ([]catalog.Person, error)
	worksFn    func(ctx context.Context, personID, limit int) (catalog.Person, []catalog.MediaCard, error)
	scheduleFn func(ctx context.Context, shows []catalog.ScheduleShow, from, to time.Time) ([]catalog.ScheduleEpisode, error)
	airingFn   func(ctx context.Context) ([]catalog.MediaCard, error)
	calls      atomic.Int32
}

func (p *extrasStubProvider) ID() string           { return p.id }
func (p *extrasStubProvider) Categories() []string { return []string{"movies", "series"} }
func (p *extrasStubProvider) Search(context.Context, string, int) ([]catalog.MediaCard, error) {
	return nil, nil
}
func (p *extrasStubProvider) Seasons(ctx context.Context, mediaID string, season int) ([]catalog.Season, error) {
	p.calls.Add(1)
	if p.seasonsFn != nil {
		return p.seasonsFn(ctx, mediaID, season)
	}
	return nil, nil
}
func (p *extrasStubProvider) Videos(ctx context.Context, req catalog.VideoRequest) ([]catalog.Video, error) {
	p.calls.Add(1)
	if p.videosFn != nil {
		return p.videosFn(ctx, req)
	}
	return nil, nil
}
func (p *extrasStubProvider) SearchPeople(ctx context.Context, query string, limit int) ([]catalog.Person, error) {
	p.calls.Add(1)
	if p.peopleFn != nil {
		return p.peopleFn(ctx, query, limit)
	}
	return nil, nil
}
func (p *extrasStubProvider) PersonWorks(ctx context.Context, personID, limit int) (catalog.Person, []catalog.MediaCard, error) {
	p.calls.Add(1)
	if p.worksFn != nil {
		return p.worksFn(ctx, personID, limit)
	}
	return catalog.Person{}, nil, nil
}
func (p *extrasStubProvider) ScheduleEpisodes(ctx context.Context, shows []catalog.ScheduleShow, from, to time.Time) ([]catalog.ScheduleEpisode, error) {
	p.calls.Add(1)
	if p.scheduleFn != nil {
		return p.scheduleFn(ctx, shows, from, to)
	}
	return nil, nil
}
func (p *extrasStubProvider) AiringToday(ctx context.Context) ([]catalog.MediaCard, error) {
	p.calls.Add(1)
	if p.airingFn != nil {
		return p.airingFn(ctx)
	}
	return nil, nil
}

func newExtrasRouter(t *testing.T, providers ...catalog.Provider) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	service := catalog.NewService(catalog.Options{
		Providers: providers,
		Allowlist: []string{"0+", "G"},
	})
	return NewRouter(Deps{Token: "secret-token", Catalog: service})
}

func doBodyRequest(router http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestCatalogExtrasAuthRequired(t *testing.T) {
	provider := &extrasStubProvider{id: "tmdb"}
	router := newExtrasRouter(t, provider)
	endpoints := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399", ""},
		{http.MethodGet, "/api/v1/catalog/videos?media_id=tmdb:603", ""},
		{http.MethodGet, "/api/v1/catalog/people?q=нолан", ""},
		{http.MethodPost, "/api/v1/catalog/schedule", `{"shows":[]}`},
	}
	for _, endpoint := range endpoints {
		if rec := doBodyRequest(router, endpoint.method, endpoint.path, "", endpoint.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without token = %d, want 401", endpoint.method, endpoint.path, rec.Code)
		}
		if rec := doBodyRequest(router, endpoint.method, endpoint.path, "wrong", endpoint.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s wrong token = %d, want 401", endpoint.method, endpoint.path, rec.Code)
		}
	}
}

func TestCatalogSeasonsHandler(t *testing.T) {
	var (
		mu       sync.Mutex
		lastID   string
		lastSeas int
	)
	provider := &extrasStubProvider{id: "tmdb"}
	provider.seasonsFn = func(ctx context.Context, mediaID string, season int) ([]catalog.Season, error) {
		mu.Lock()
		lastID = mediaID
		lastSeas = season
		mu.Unlock()
		switch mediaID {
		case "tmdb:1399":
			episodes := []catalog.Episode{}
			if season == 1 {
				episodes = []catalog.Episode{{
					SeasonNumber:  1,
					EpisodeNumber: 1,
					Name:          "Зима близко",
					Overview:      "Пилот",
					AirDate:       "2011-04-17",
					StillURL:      "https://image.tmdb.org/t/p/w300/e1.jpg",
					Runtime:       62,
					Rating:        8.1,
				}}
			}
			return []catalog.Season{
				{SeasonNumber: 1, Name: "Сезон 1", EpisodeCount: 1, AirDate: "2011-04-17", PosterURL: "https://image.tmdb.org/t/p/w500/s1.jpg", Episodes: episodes},
				{SeasonNumber: 2, Name: "Сезон 2", EpisodeCount: 0, AirDate: "2012-04-01", PosterURL: "https://image.tmdb.org/t/p/w500/s2.jpg", Episodes: []catalog.Episode{}},
			}, nil
		default:
			return []catalog.Season{}, nil
		}
	}
	router := newExtrasRouter(t, provider)

	invalid := []string{
		"/api/v1/catalog/seasons",
		"/api/v1/catalog/seasons?media_id=",
		"/api/v1/catalog/seasons?media_id=" + strings.Repeat("a", 201),
		"/api/v1/catalog/seasons?media_id=../etc",
		"/api/v1/catalog/seasons?media_id=tmdb:1399&season=0",
		"/api/v1/catalog/seasons?media_id=tmdb:1399&season=101",
		"/api/v1/catalog/seasons?media_id=tmdb:1399&season=abc",
		"/api/v1/catalog/seasons?media_id=tmdb:1399&profile_type=teen",
	}
	for _, path := range invalid {
		rec := doRequest(router, http.MethodGet, path, "secret-token")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s status = %d, want 400 (%s)", path, rec.Code, rec.Body.String())
			continue
		}
		payload := decode(t, rec)
		message, _ := payload["error"].(string)
		if message == "" {
			t.Errorf("GET %s missing Russian error message: %s", path, rec.Body.String())
		}
	}

	rec := doRequest(router, http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399&profile_type=standard", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("seasons summary status = %d: %s", rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	if payload["media_id"] != "tmdb:1399" || payload["source"] != "tmdb" {
		t.Fatalf("seasons header = %v", payload)
	}
	seasons := payload["seasons"].([]any)
	if len(seasons) != 2 {
		t.Fatalf("seasons = %d, want 2", len(seasons))
	}
	firstSeason := seasons[0].(map[string]any)
	for _, key := range []string{"season_number", "name", "episode_count", "air_date", "poster_url", "episodes"} {
		if _, ok := firstSeason[key]; !ok {
			t.Fatalf("season missing key %q: %v", key, firstSeason)
		}
	}
	if firstSeason["name"] != "Сезон 1" || firstSeason["episode_count"].(float64) != 1 || firstSeason["poster_url"] != "https://image.tmdb.org/t/p/w500/s1.jpg" {
		t.Fatalf("season payload wrong: %v", firstSeason)
	}
	if eps, ok := firstSeason["episodes"].([]any); !ok || len(eps) != 0 {
		t.Fatalf("summary episodes must be []: %v", firstSeason["episodes"])
	}
	mu.Lock()
	if lastSeas != 0 {
		t.Fatalf("summary must pass season=0, got %d", lastSeas)
	}
	mu.Unlock()

	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399&season=1&profile_type=standard", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("seasons season=1 status = %d: %s", rec.Code, rec.Body.String())
	}
	payload = decode(t, rec)
	withEpisodes := payload["seasons"].([]any)[0].(map[string]any)["episodes"].([]any)
	if len(withEpisodes) != 1 {
		t.Fatalf("episodes = %d, want 1", len(withEpisodes))
	}
	episode := withEpisodes[0].(map[string]any)
	for _, key := range []string{"season_number", "episode_number", "name", "overview", "air_date", "still_url", "runtime", "rating"} {
		if _, ok := episode[key]; !ok {
			t.Fatalf("episode missing key %q: %v", key, episode)
		}
	}
	if episode["name"] != "Зима близко" || episode["episode_number"].(float64) != 1 || episode["runtime"].(float64) != 62 || episode["rating"].(float64) != 8.1 {
		t.Fatalf("episode payload wrong: %v", episode)
	}
	mu.Lock()
	if lastID != "tmdb:1399" {
		t.Fatalf("media_id passed = %q", lastID)
	}
	mu.Unlock()

	// Kids profile is fail-closed for seasons: empty list, no provider call.
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399&season=2&profile_type=kids", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("kids seasons status = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"seasons":[]`) {
		t.Fatalf("kids seasons must be empty: %s", rec.Body.String())
	}

	// Unknown prefix is handled empty with source from the prefix.
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/seasons?media_id=foo:1", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("unknown prefix status = %d: %s", rec.Code, rec.Body.String())
	}
	payload = decode(t, rec)
	if payload["source"] != "foo" || len(payload["seasons"].([]any)) != 0 {
		t.Fatalf("unknown prefix payload = %v", payload)
	}

	// No provider capability => 503.
	noCapability := newExtrasRouter(t, stubProvider{})
	rec = doRequest(noCapability, http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399", "secret-token")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no capability status = %d, want 503: %s", rec.Code, rec.Body.String())
	}
	if msg, _ := decode(t, rec)["error"].(string); msg == "" {
		t.Fatal("503 must include Russian error message")
	}

	// Provider failure => 502.
	failing := &extrasStubProvider{id: "tmdb", seasonsFn: func(context.Context, string, int) ([]catalog.Season, error) {
		return nil, errors.New("boom")
	}}
	rec = doRequest(newExtrasRouter(t, failing), http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399", "secret-token")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("provider failure status = %d, want 502: %s", rec.Code, rec.Body.String())
	}

	// Nil catalog => 503.
	rec = doRequest(NewRouter(Deps{Token: "secret-token"}), http.MethodGet, "/api/v1/catalog/seasons?media_id=tmdb:1399", "secret-token")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil catalog status = %d, want 503", rec.Code)
	}
}

func TestCatalogVideosHandler(t *testing.T) {
	provider := &extrasStubProvider{id: "tmdb", videosFn: func(ctx context.Context, req catalog.VideoRequest) ([]catalog.Video, error) {
		return []catalog.Video{
			{Key: "yt1", Name: "Трейлер", Site: "YouTube", Type: "Trailer", Official: true, Language: "ru", PublishedAt: "2010-01-01"},
			{Key: "yt2", Name: "Отрывок", Site: "YouTube", Type: "Clip", Official: true, Language: "ru", PublishedAt: "2010-02-02"},
			{Key: "yt3", Name: "Фан-трейлер", Site: "YouTube", Type: "Trailer", Official: false, Language: "en"},
		}, nil
	}}
	router := newExtrasRouter(t, provider)

	invalid := []string{
		"/api/v1/catalog/videos",
		"/api/v1/catalog/videos?media_id=",
		"/api/v1/catalog/videos?media_id=" + strings.Repeat("a", 201),
		"/api/v1/catalog/videos?media_id=bad%20id",
		"/api/v1/catalog/videos?title=" + strings.Repeat("я", 301),
		"/api/v1/catalog/videos?media_id=tmdb:1&year=1700",
		"/api/v1/catalog/videos?media_id=tmdb:1&year=2300",
		"/api/v1/catalog/videos?media_id=tmdb:1&year=abc",
		"/api/v1/catalog/videos?media_id=tmdb:1&media_type=clip",
		"/api/v1/catalog/videos?media_id=tmdb:1&profile_type=teen",
	}
	for _, path := range invalid {
		rec := doRequest(router, http.MethodGet, path, "secret-token")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s status = %d, want 400 (%s)", path, rec.Code, rec.Body.String())
		}
	}

	rec := doRequest(router, http.MethodGet, "/api/v1/catalog/videos?media_id=tmdb:603&media_type=movie&year=2010&profile_type=standard", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("videos standard status = %d: %s", rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	if payload["media_id"] != "tmdb:603" {
		t.Fatalf("videos media_id = %v", payload["media_id"])
	}
	videos := payload["videos"].([]any)
	if len(videos) != 3 {
		t.Fatalf("standard videos = %d, want 3", len(videos))
	}
	first := videos[0].(map[string]any)
	for _, key := range []string{"key", "name", "site", "type", "official", "language", "published_at"} {
		if _, ok := first[key]; !ok {
			t.Fatalf("video missing key %q: %v", key, first)
		}
	}
	if first["key"] != "yt1" || first["official"] != true || first["language"] != "ru" || first["published_at"] != "2010-01-01" {
		t.Fatalf("video payload wrong: %v", first)
	}

	// Title-only request is accepted.
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/videos?title=Матрица&media_type=movie", "secret-token")
	if rec.Code != http.StatusOK || len(decode(t, rec)["videos"].([]any)) != 3 {
		t.Fatalf("title-only videos status = %d: %s", rec.Code, rec.Body.String())
	}

	// Kids profile is fail-closed for trailers: empty list without provider calls.
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/videos?media_id=tmdb:603&profile_type=kids", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("kids videos status = %d: %s", rec.Code, rec.Body.String())
	}
	kidsVideos := decode(t, rec)["videos"].([]any)
	if len(kidsVideos) != 0 {
		t.Fatalf("kids videos must be empty: %v", kidsVideos)
	}

	rec = doRequest(newExtrasRouter(t, stubProvider{}), http.MethodGet, "/api/v1/catalog/videos?media_id=tmdb:603", "secret-token")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("videos no capability status = %d, want 503", rec.Code)
	}
	failing := &extrasStubProvider{id: "tmdb", videosFn: func(context.Context, catalog.VideoRequest) ([]catalog.Video, error) {
		return nil, errors.New("boom")
	}}
	rec = doRequest(newExtrasRouter(t, failing), http.MethodGet, "/api/v1/catalog/videos?media_id=tmdb:603", "secret-token")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("videos provider failure status = %d, want 502: %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(NewRouter(Deps{Token: "secret-token"}), http.MethodGet, "/api/v1/catalog/videos?media_id=tmdb:603", "secret-token")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("videos nil catalog status = %d, want 503", rec.Code)
	}
}

func TestCatalogPeopleHandler(t *testing.T) {
	var (
		mu         sync.Mutex
		lastQuery  string
		lastLimit  int
		lastPerson int
	)
	provider := &extrasStubProvider{id: "tmdb"}
	provider.peopleFn = func(ctx context.Context, query string, limit int) ([]catalog.Person, error) {
		mu.Lock()
		lastQuery, lastLimit = query, limit
		mu.Unlock()
		return []catalog.Person{{
			ID:                 525,
			Name:               "Кристофер Нолан",
			ProfileURL:         "https://image.tmdb.org/t/p/w185/nolan.jpg",
			KnownForDepartment: "Directing",
			KnownFor:           []string{"Начало", "Интерстеллар"},
		}}, nil
	}
	provider.worksFn = func(ctx context.Context, personID, limit int) (catalog.Person, []catalog.MediaCard, error) {
		mu.Lock()
		lastPerson = personID
		mu.Unlock()
		return catalog.Person{
			ID:                 personID,
			Name:               "Кристофер Нолан",
			ProfileURL:         "https://image.tmdb.org/t/p/w185/nolan.jpg",
			KnownForDepartment: "Directing",
			KnownFor:           []string{"Начало"},
		}, []catalog.MediaCard{
			{ID: "tmdb:27205", MediaType: "movie", Category: "movies", Title: "Начало", Year: 2010},
			{ID: "tmdb:1399", MediaType: "series", Category: "series", Title: "Игра престолов", Year: 2011},
		}, nil
	}
	router := newExtrasRouter(t, provider)

	invalid := []string{
		"/api/v1/catalog/people",
		"/api/v1/catalog/people?q=%20%20",
		"/api/v1/catalog/people?q=" + strings.Repeat("я", 101),
		"/api/v1/catalog/people?id=abc",
		"/api/v1/catalog/people?id=0",
		"/api/v1/catalog/people?id=-5",
		"/api/v1/catalog/people?q=нолан&id=525",
		"/api/v1/catalog/people?q=нолан&limit=0",
		"/api/v1/catalog/people?q=нолан&limit=21",
		"/api/v1/catalog/people?q=нолан&limit=abc",
		"/api/v1/catalog/people?id=525&limit=0",
		"/api/v1/catalog/people?id=525&limit=31",
		"/api/v1/catalog/people?q=нолан&profile_type=teen",
	}
	for _, path := range invalid {
		rec := doRequest(router, http.MethodGet, path, "secret-token")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s status = %d, want 400 (%s)", path, rec.Code, rec.Body.String())
		}
	}

	rec := doRequest(router, http.MethodGet, "/api/v1/catalog/people?q=нолан&limit=5", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("people search status = %d: %s", rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	if payload["total"].(float64) != 1 {
		t.Fatalf("people total = %v", payload["total"])
	}
	people := payload["people"].([]any)
	person := people[0].(map[string]any)
	for _, key := range []string{"id", "name", "profile_url", "known_for_department", "known_for"} {
		if _, ok := person[key]; !ok {
			t.Fatalf("person missing key %q: %v", key, person)
		}
	}
	if person["name"] != "Кристофер Нолан" || person["known_for_department"] != "Directing" || len(person["known_for"].([]any)) != 2 {
		t.Fatalf("person payload wrong: %v", person)
	}
	mu.Lock()
	if lastQuery != "нолан" || lastLimit != 5 {
		t.Fatalf("search passed query=%q limit=%d", lastQuery, lastLimit)
	}
	mu.Unlock()

	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/people?id=525&limit=10", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("person works status = %d: %s", rec.Code, rec.Body.String())
	}
	payload = decode(t, rec)
	worksPerson := payload["person"].(map[string]any)
	if worksPerson["id"].(float64) != 525 || worksPerson["name"] != "Кристофер Нолан" {
		t.Fatalf("works person = %v", worksPerson)
	}
	items := payload["items"].([]any)
	if payload["total"].(float64) != 2 || len(items) != 2 {
		t.Fatalf("works items = %v, total=%v", items, payload["total"])
	}
	firstItem := items[0].(map[string]any)
	if firstItem["id"] != "tmdb:27205" || firstItem["media_type"] != "movie" || firstItem["title"] != "Начало" {
		t.Fatalf("works item payload = %v", firstItem)
	}
	mu.Lock()
	if lastPerson != 525 {
		t.Fatalf("works person id passed = %d", lastPerson)
	}
	mu.Unlock()

	// Kids profile is fail-closed: empty people/items without provider calls.
	callsBefore := provider.calls.Load()
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/people?q=нолан&profile_type=kids", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("kids people status = %d: %s", rec.Code, rec.Body.String())
	}
	payload = decode(t, rec)
	if payload["total"].(float64) != 0 || len(payload["people"].([]any)) != 0 {
		t.Fatalf("kids people must be empty: %v", payload)
	}
	rec = doRequest(router, http.MethodGet, "/api/v1/catalog/people?id=525&profile_type=kids", "secret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("kids works status = %d: %s", rec.Code, rec.Body.String())
	}
	payload = decode(t, rec)
	if payload["total"].(float64) != 0 || len(payload["items"].([]any)) != 0 {
		t.Fatalf("kids works items must be empty: %v", payload)
	}
	if p := payload["person"].(map[string]any); p["id"].(float64) != 0 || p["name"] != "" {
		t.Fatalf("kids works person must be zero: %v", p)
	}
	if provider.calls.Load() != callsBefore {
		t.Fatalf("kids people requests must not call providers: %d -> %d", callsBefore, provider.calls.Load())
	}

	rec = doRequest(newExtrasRouter(t, stubProvider{}), http.MethodGet, "/api/v1/catalog/people?q=нолан", "secret-token")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("people no capability status = %d, want 503", rec.Code)
	}
	rec = doRequest(newExtrasRouter(t, stubProvider{}), http.MethodGet, "/api/v1/catalog/people?id=525", "secret-token")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("works no capability status = %d, want 503", rec.Code)
	}
	failing := &extrasStubProvider{id: "tmdb"}
	failing.peopleFn = func(context.Context, string, int) ([]catalog.Person, error) {
		return nil, errors.New("boom")
	}
	failing.worksFn = func(context.Context, int, int) (catalog.Person, []catalog.MediaCard, error) {
		return catalog.Person{}, nil, errors.New("boom")
	}
	rec = doRequest(newExtrasRouter(t, failing), http.MethodGet, "/api/v1/catalog/people?q=нолан", "secret-token")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("people provider failure status = %d, want 502: %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(newExtrasRouter(t, failing), http.MethodGet, "/api/v1/catalog/people?id=525", "secret-token")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("works provider failure status = %d, want 502: %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(NewRouter(Deps{Token: "secret-token"}), http.MethodGet, "/api/v1/catalog/people?q=нолан", "secret-token")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("people nil catalog status = %d, want 503", rec.Code)
	}
}

func TestCatalogScheduleHandler(t *testing.T) {
	var (
		mu      sync.Mutex
		gotFrom time.Time
		gotTo   time.Time
	)
	provider := &extrasStubProvider{id: "tvmaze"}
	provider.scheduleFn = func(ctx context.Context, shows []catalog.ScheduleShow, from, to time.Time) ([]catalog.ScheduleEpisode, error) {
		mu.Lock()
		gotFrom, gotTo = from, to
		mu.Unlock()
		return []catalog.ScheduleEpisode{{
			ShowTitle: "Дом Дракона",
			MediaID:   "tvmaze:900",
			Season:    1,
			Episode:   1,
			Name:      "Наследник",
			Airdate:   "2027-01-03",
			Airtime:   "21:00",
			Network:   "HBO",
			ImageURL:  "https://static.tvmaze.com/e1.jpg",
			Overview:  "Пилот",
		}}, nil
	}
	provider.airingFn = func(ctx context.Context) ([]catalog.MediaCard, error) {
		return []catalog.MediaCard{
			{ID: "tmdb:1", MediaType: "series", Category: "series", Title: "В эфире 1"},
			{ID: "tmdb:2", MediaType: "series", Category: "series", Title: "В эфире 2"},
		}, nil
	}
	router := newExtrasRouter(t, provider)
	post := func(path, token, body string) *httptest.ResponseRecorder {
		return doBodyRequest(router, http.MethodPost, path, token, body)
	}

	// Invalid JSON / empty body.
	for _, body := range []string{"{bad", ""} {
		rec := post("/api/v1/catalog/schedule", "secret-token", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q status = %d, want 400 (%s)", body, rec.Code, rec.Body.String())
		}
	}
	// Oversized body (>64 KiB).
	oversized := `{"shows":[],"padding":"` + strings.Repeat("a", 70<<10) + `"}`
	if rec := post("/api/v1/catalog/schedule", "secret-token", oversized); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized schedule body status = %d, want 413", rec.Code)
	}
	// Validation matrix.
	manyShows := make([]string, 31)
	for i := range manyShows {
		manyShows[i] = `{"title":"Show","media_id":"tvmaze:1"}`
	}
	invalidRequests := []struct {
		path string
		body string
	}{
		{"/api/v1/catalog/schedule", `{"shows":[],"days":-1}`},
		{"/api/v1/catalog/schedule", `{"shows":[],"days":15}`},
		{"/api/v1/catalog/schedule", `{"shows":[` + strings.Join(manyShows, ",") + `]}`},
		{"/api/v1/catalog/schedule", `{"shows":[{}]}`},
		{"/api/v1/catalog/schedule", `{"shows":[{"title":"x","media_id":"bad id"}]}`},
		{"/api/v1/catalog/schedule", `{"shows":[],"profile_type":"teen"}`},
		{"/api/v1/catalog/schedule?profile_type=teen", `{"shows":[]}`},
		{"/api/v1/catalog/schedule?from=2027-13-40", `{"shows":[]}`},
		{"/api/v1/catalog/schedule?from=2027-1-1", `{"shows":[]}`},
	}
	for _, tc := range invalidRequests {
		rec := post(tc.path, "secret-token", tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("POST %s %s status = %d, want 400 (%s)", tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}

	// Default days=7 and default from=today UTC.
	rec := post("/api/v1/catalog/schedule", "secret-token", `{"shows":[{"title":"Дом Дракона","year":2022,"media_id":"tmdb:94997"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("schedule default status = %d: %s", rec.Code, rec.Body.String())
	}
	payload := decode(t, rec)
	today := time.Now().UTC().Format("2006-01-02")
	if payload["from"] != today || payload["days"].(float64) != 7 {
		t.Fatalf("schedule default header = %v (today %s)", payload, today)
	}
	episodes := payload["episodes"].([]any)
	if len(episodes) != 1 {
		t.Fatalf("episodes = %d, want 1", len(episodes))
	}
	episode := episodes[0].(map[string]any)
	for _, key := range []string{"show_title", "media_id", "season", "episode", "name", "airdate", "airtime", "network", "image_url", "overview"} {
		if _, ok := episode[key]; !ok {
			t.Fatalf("schedule episode missing key %q: %v", key, episode)
		}
	}
	if episode["show_title"] != "Дом Дракона" || episode["network"] != "HBO" || episode["season"].(float64) != 1 {
		t.Fatalf("schedule episode payload wrong: %v", episode)
	}
	if popular := payload["popular"].([]any); len(popular) != 2 {
		t.Fatalf("popular = %d, want 2", len(popular))
	}
	mu.Lock()
	todayStart := time.Now().UTC().Truncate(24 * time.Hour)
	wantFrom := todayStart.AddDate(0, 0, -1).Format("2006-01-02")
	wantTo := todayStart.AddDate(0, 0, 6).Format("2006-01-02")
	if gotFrom.Format("2006-01-02") != wantFrom || gotTo.Format("2006-01-02") != wantTo {
		t.Fatalf("default window = [%s, %s], want [%s, %s]",
			gotFrom.Format("2006-01-02"), gotTo.Format("2006-01-02"), wantFrom, wantTo)
	}
	mu.Unlock()

	// Explicit from/days; query profile_type overrides body profile_type.
	rec = post("/api/v1/catalog/schedule?from=2027-01-01&profile_type=standard", "secret-token",
		`{"shows":[{"title":"Дом Дракона"}],"days":3,"profile_type":"kids"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("schedule explicit status = %d: %s", rec.Code, rec.Body.String())
	}
	payload = decode(t, rec)
	if payload["from"] != "2027-01-01" || payload["days"].(float64) != 3 || len(payload["episodes"].([]any)) != 1 {
		t.Fatalf("explicit schedule payload = %v", payload)
	}
	mu.Lock()
	if gotFrom.Format("2006-01-02") != "2026-12-31" || gotTo.Format("2006-01-02") != "2027-01-03" {
		t.Fatalf("explicit window = [%s, %s]", gotFrom.Format("2006-01-02"), gotTo.Format("2006-01-02"))
	}
	mu.Unlock()

	// Body profile_type=kids with query absent => fail-closed empty arrays, no provider calls.
	callsBefore := provider.calls.Load()
	rec = post("/api/v1/catalog/schedule", "secret-token", `{"shows":[{"media_id":"tvmaze:900"}],"profile_type":"kids"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("kids schedule status = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"episodes":[]`) || !strings.Contains(body, `"popular":[]`) {
		t.Fatalf("kids schedule must return empty arrays: %s", body)
	}
	// Query profile_type=kids overrides body standard.
	rec = post("/api/v1/catalog/schedule?profile_type=kids", "secret-token", `{"shows":[{"media_id":"tvmaze:900"}]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"episodes":[]`) {
		t.Fatalf("query kids override status = %d: %s", rec.Code, rec.Body.String())
	}
	if provider.calls.Load() != callsBefore {
		t.Fatalf("kids schedule must not call providers: %d -> %d", callsBefore, provider.calls.Load())
	}

	// No schedule provider: 503 for non-empty shows, 200 for empty shows.
	noCapability := newExtrasRouter(t, stubProvider{})
	rec = doBodyRequest(noCapability, http.MethodPost, "/api/v1/catalog/schedule", "secret-token", `{"shows":[{"title":"Дом Дракона"}]}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("schedule no capability status = %d, want 503: %s", rec.Code, rec.Body.String())
	}
	rec = doBodyRequest(noCapability, http.MethodPost, "/api/v1/catalog/schedule", "secret-token", `{"shows":[]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("schedule empty shows without provider status = %d: %s", rec.Code, rec.Body.String())
	}
	if payload := decode(t, rec); len(payload["episodes"].([]any)) != 0 || len(payload["popular"].([]any)) != 0 {
		t.Fatalf("empty schedule payload = %v", payload)
	}

	// Provider failure => 502.
	failing := &extrasStubProvider{id: "tvmaze", scheduleFn: func(context.Context, []catalog.ScheduleShow, time.Time, time.Time) ([]catalog.ScheduleEpisode, error) {
		return nil, errors.New("schedule down")
	}}
	rec = doBodyRequest(newExtrasRouter(t, failing), http.MethodPost, "/api/v1/catalog/schedule", "secret-token", `{"shows":[{"media_id":"tvmaze:900"}]}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("schedule provider failure status = %d, want 502: %s", rec.Code, rec.Body.String())
	}

	// Nil catalog => 503.
	rec = doBodyRequest(NewRouter(Deps{Token: "secret-token"}), http.MethodPost, "/api/v1/catalog/schedule", "secret-token", `{"shows":[]}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("schedule nil catalog status = %d, want 503", rec.Code)
	}
}
