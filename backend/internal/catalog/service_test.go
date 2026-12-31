package catalog

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/health"
)

type fakeProvider struct {
	id         string
	categories []string
	searchFn   func(ctx context.Context, query string, limit int) ([]MediaCard, error)
	homeFn     func(ctx context.Context, category string) ([]Shelf, error)
	calls      atomic.Int32
}

func (f *fakeProvider) ID() string           { return f.id }
func (f *fakeProvider) Categories() []string { return f.categories }
func (f *fakeProvider) Search(ctx context.Context, query string, limit int) ([]MediaCard, error) {
	f.calls.Add(1)
	if f.searchFn != nil {
		return f.searchFn(ctx, query, limit)
	}
	return nil, nil
}
func (f *fakeProvider) Home(ctx context.Context, category string) ([]Shelf, error) {
	f.calls.Add(1)
	if f.homeFn != nil {
		return f.homeFn(ctx, category)
	}
	return nil, nil
}

func intPtr(v int) *int { return &v }

func TestSearchMergesAndDeduplicates(t *testing.T) {
	providerA := &fakeProvider{id: "tmdb", categories: []string{"movies", "series"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{
			{ID: "tmdb:1", TMDBID: intPtr(1), MediaType: "movie", Category: "movies", Title: "Дюна", Year: 2021, AgeRating: "12+"},
			{ID: "tmdb:2", TMDBID: intPtr(2), MediaType: "series", Category: "series", Title: "Сериал", Year: 2020},
		}, nil
	}}
	providerB := &fakeProvider{id: "kinopoisk", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{
			{ID: "kp:100", KPID: intPtr(100), IMDBID: strPtr("tt1"), MediaType: "movie", Category: "movies", Title: "Дюна", Year: 2021},
			{ID: "kp:200", KPID: intPtr(200), MediaType: "movie", Category: "movies", Title: "Другое кино", Year: 2022},
		}, nil
	}}
	service := NewService(Options{Providers: []Provider{providerA, providerB}})

	got, err := service.Search(context.Background(), "дюна", ProfileStandard, "movies")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 deduplicated movies, got %d: %+v", len(got), got)
	}
	if providerA.calls.Load() != 1 || providerB.calls.Load() != 1 {
		t.Fatal("both providers must be queried")
	}
	// Cached second call must not hit providers again.
	if _, err := service.Search(context.Background(), "дюна", ProfileStandard, "movies"); err != nil {
		t.Fatal(err)
	}
	if providerA.calls.Load() != 1 {
		t.Fatal("second search must be served from cache")
	}
}

func TestSearchDeduplicatesSameCardIDAcrossProviders(t *testing.T) {
	clips := &fakeProvider{id: "dailymotion_clips", categories: []string{"clips"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{{ID: "dailymotion:x1", MediaType: "clip", Category: "clips", Title: "Клип", Year: 2024}}, nil
	}}
	concerts := &fakeProvider{id: "dailymotion_concerts", categories: []string{"concerts"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{{ID: "dailymotion:x1", MediaType: "concert", Category: "concerts", Title: "Концерт", Year: 2024}}, nil
	}}
	service := NewService(Options{Providers: []Provider{clips, concerts}})
	got, err := service.Search(context.Background(), "matrix", ProfileStandard, "")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 1 || got[0].ID != "dailymotion:x1" {
		t.Fatalf("duplicate card ID must be deduplicated, got %+v", got)
	}
}

func TestSearchRanksMoviesAboveClipsAndKeepsHomeOrder(t *testing.T) {
	concert := MediaCard{ID: "dailymotion:clip1", MediaType: "concert", Category: "concerts", Title: "Matrix", Year: 2010}
	obscure := MediaCard{
		ID: "ia:matrix1971", MediaType: "movie", Category: "movies",
		Title: "Matrix", OriginalTitle: "Matrix", Year: 1971, Rating: 7.3,
		PosterURL: "https://img/old.jpg",
	}
	movie := MediaCard{
		ID: "tmdb:603", TMDBID: intPtr(603), MediaType: "movie", Category: "movies",
		Title: "Матрица", OriginalTitle: "The Matrix", Year: 1999, RatingTMDB: 8.2,
		PosterURL: "https://img/p.jpg", Overview: "Нео узнаёт правду о реальности.",
	}
	providers := []Provider{
		&fakeProvider{id: "dailymotion_concerts", categories: []string{"concerts"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
			return []MediaCard{concert}, nil
		}},
		&fakeProvider{id: "tmdb", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
			return []MediaCard{obscure, movie}, nil
		}, homeFn: func(ctx context.Context, category string) ([]Shelf, error) {
			// Provider order inside a shelf is popularity order and must be preserved.
			return []Shelf{{ID: "trending", Title: "Тренды", Items: []MediaCard{
				{ID: "tmdb:2", MediaType: "movie", Category: "movies", Title: "Я"},
				{ID: "tmdb:1", MediaType: "movie", Category: "movies", Title: "А"},
			}}}, nil
		}},
	}
	service := NewService(Options{Providers: providers})

	got, err := service.Search(context.Background(), "matrix", ProfileStandard, "")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 3 || got[0].ID != "tmdb:603" {
		t.Fatalf("The Matrix movie must rank above clip and obscure exact-title card for 'matrix': %+v", got)
	}
	if got[2].ID != "dailymotion:clip1" {
		t.Fatalf("concert clip must rank below movies: %+v", got)
	}

	ru, err := service.Search(context.Background(), "матрица", ProfileStandard, "movies")
	if err != nil || len(ru) != 2 || ru[0].ID != "tmdb:603" {
		t.Fatalf("russian title search: %+v, %v", ru, err)
	}

	shelves, err := service.Home(context.Background(), ProfileStandard, "movies")
	if err != nil || len(shelves) != 1 || shelves[0].Items[0].Title != "Я" {
		t.Fatalf("home shelf order must stay provider-defined: %+v, %v", shelves, err)
	}
}

func TestSearchExactMatchClipBeatsNonMatchingRichMovie(t *testing.T) {
	clip := MediaCard{
		ID: "dailymotion:clip", MediaType: "concert", Category: "concerts",
		Title: "Matrix", Year: 2010, PosterURL: "https://img/c.jpg",
	}
	unrelatedMovie := MediaCard{
		ID: "tmdb:999", TMDBID: intPtr(999), MediaType: "movie", Category: "movies",
		Title: "Совсем другой фильм", OriginalTitle: "Another Film", Year: 2020,
		RatingTMDB: 9.5, PosterURL: "https://img/p.jpg", Overview: "Описание",
	}
	service := NewService(Options{Providers: []Provider{
		&fakeProvider{id: "dailymotion_concerts", categories: []string{"concerts"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
			return []MediaCard{clip}, nil
		}},
		&fakeProvider{id: "tmdb", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
			return []MediaCard{unrelatedMovie}, nil
		}},
	}})
	got, err := service.Search(context.Background(), "matrix", ProfileStandard, "")
	if err != nil || len(got) != 2 {
		t.Fatalf("Search: %+v, %v", got, err)
	}
	if got[0].ID != "dailymotion:clip" {
		t.Fatalf("exact title match must dominate metadata bonuses: %+v", got)
	}
}

func TestSearchDeduplicatesLocalizedAndOriginalTitleCards(t *testing.T) {
	tmdbProvider := &fakeProvider{id: "tmdb", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{{
			ID: "tmdb:603", TMDBID: intPtr(603), MediaType: "movie", Category: "movies",
			Title: "Матрица", OriginalTitle: "The Matrix", Year: 1999, RatingTMDB: 8.2,
			PosterURL: "https://img/p.jpg", Overview: "Нео узнаёт правду о реальности.",
		}}, nil
	}}
	ytsProvider := &fakeProvider{id: "yts", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{{
			ID: "yts:1", IMDBID: strPtr("tt0133093"), MediaType: "movie", Category: "movies",
			Title: "The Matrix", OriginalTitle: "The Matrix", Year: 1999, Rating: 8.7,
			PosterURL: "https://img/y.jpg", Overview: "A computer hacker.",
		}}, nil
	}}
	service := NewService(Options{Providers: []Provider{tmdbProvider, ytsProvider}})
	got, err := service.Search(context.Background(), "matrix", ProfileStandard, "movies")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 1 || got[0].ID != "tmdb:603" || got[0].Title != "Матрица" {
		t.Fatalf("localized TMDB card must win dedupe against YTS duplicate: %+v", got)
	}
}

func TestHomeSingleflightSurvivesCallerCancelAndSkipsEmptyFailureCache(
	t *testing.T,
) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var failingCalls atomic.Int32
	provider := &fakeProvider{
		id:         "tmdb",
		categories: []string{"movies"},
		homeFn: func(ctx context.Context, category string) ([]Shelf, error) {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return []Shelf{{ID: "trending", Title: "Тренды", Items: []MediaCard{{
					ID: "tmdb:1", MediaType: "movie", Category: "movies", Title: "Дюна",
				}}}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	failingProvider := &fakeProvider{
		id:         "broken",
		categories: []string{"movies"},
		homeFn: func(ctx context.Context, category string) ([]Shelf, error) {
			failingCalls.Add(1)
			return nil, errors.New("upstream down")
		},
	}
	service := NewService(Options{Providers: []Provider{provider}})
	ctx1, cancel1 := context.WithCancel(context.Background())
	firstErr := make(chan error, 1)
	go func() {
		_, err := service.Home(ctx1, ProfileStandard, "")
		firstErr <- err
	}()
	<-started
	type result struct {
		shelves []Shelf
		err     error
	}
	second := make(chan result, 1)
	go func() {
		shelves, err := service.Home(context.Background(), ProfileStandard, "")
		second <- result{shelves: shelves, err: err}
	}()
	cancel1()
	close(release)
	if err := <-firstErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled caller must receive context error, got %v", err)
	}
	res := <-second
	if res.err != nil || len(res.shelves) != 1 || res.shelves[0].Title != "Тренды" {
		t.Fatalf("shared Home load must survive first caller cancel: %+v, %v", res.shelves, res.err)
	}
	if provider.calls.Load() != 1 {
		t.Fatalf("singleflight must query provider once, calls = %d", provider.calls.Load())
	}

	// All providers failing must not cache an empty catalog for an hour.
	emptyService := NewService(Options{Providers: []Provider{failingProvider}})
	if shelves, err := emptyService.Home(context.Background(), ProfileStandard, ""); err != nil || len(shelves) != 0 {
		t.Fatalf("all-failed Home = %+v, %v", shelves, err)
	}
	if shelves, err := emptyService.Home(context.Background(), ProfileStandard, ""); err != nil || len(shelves) != 0 {
		t.Fatalf("second all-failed Home = %+v, %v", shelves, err)
	}
	if failingCalls.Load() != 2 {
		t.Fatalf("empty failure result must not be cached: calls = %d", failingCalls.Load())
	}
}

func strPtr(v string) *string { return &v }

func TestSearchKidsFilterStrictAllowlist(t *testing.T) {
	provider := &fakeProvider{id: "tmdb", categories: []string{"movies", "kids"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{
			{ID: "1", MediaType: "movie", Category: "movies", Title: "Малыш", AgeRating: "0+"},
			{ID: "2", MediaType: "movie", Category: "movies", Title: "Семейный", AgeRating: "PG"},
			{ID: "3", MediaType: "movie", Category: "movies", Title: "Взрослый", AgeRating: "18+"},
			{ID: "4", MediaType: "movie", Category: "movies", Title: "Без рейтинга"},
			{ID: "5", MediaType: "movie", Category: "movies", Title: "TV-Y7", AgeRating: "tv-y7"},
			{ID: "6", MediaType: "adult", Category: "adult", Title: "Vault"},
		}, nil
	}}
	service := NewService(Options{Providers: []Provider{provider}, Allowlist: []string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"}})

	kids, err := service.Search(context.Background(), "x", ProfileKids, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 3 {
		t.Fatalf("kids must see exactly 3 allowed cards, got %d: %+v", len(kids), kids)
	}
	for _, card := range kids {
		if card.Title == "Взрослый" || card.Title == "Без рейтинга" || card.MediaType == "adult" {
			t.Fatalf("kids filter leaked %+v", card)
		}
	}

	standard, err := service.Search(context.Background(), "x", ProfileStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(standard) != 5 {
		t.Fatalf("standard must see 5 non-adult cards, got %d", len(standard))
	}
}

func TestSearchPartialFailureAndAllFailed(t *testing.T) {
	good := &fakeProvider{id: "tmdb", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return []MediaCard{{ID: "1", Title: "Ок", MediaType: "movie", Category: "movies"}}, nil
	}}
	bad := &fakeProvider{id: "kp", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		return nil, errors.New("boom")
	}}
	tracker := health.NewTracker(3, time.Minute)
	service := NewService(Options{Providers: []Provider{good, bad}, Tracker: tracker})
	got, err := service.Search(context.Background(), "ok", ProfileStandard, "movies")
	if err != nil || len(got) != 1 {
		t.Fatalf("partial result expected, got %v, %v", got, err)
	}
	state, ok := tracker.Get("catalog:kp")
	if !ok || state.Status != health.StatusDegraded || state.ConsecutiveFailures != 1 {
		t.Fatalf("failed provider must be recorded in tracker: %+v (tracked=%v)", state, ok)
	}

	onlyBad := NewService(Options{Providers: []Provider{bad}})
	if _, err := onlyBad.Search(context.Background(), "q", ProfileStandard, "movies"); err == nil {
		t.Fatal("all providers failed must return error")
	}
}

func TestSearchValidatesQueryAndSkipsCooldownProviders(t *testing.T) {
	if _, err := NewService(Options{}).Search(context.Background(), "   ", ProfileStandard, ""); err == nil {
		t.Fatal("empty query must fail")
	}
	tracker := health.NewTracker(1, time.Hour)
	tracker.RecordFailure("catalog:tmdb", errors.New("down"))
	provider := &fakeProvider{id: "tmdb", categories: []string{"movies"}, searchFn: func(ctx context.Context, query string, limit int) ([]MediaCard, error) {
		t.Fatal("provider in cooldown must not be called")
		return nil, nil
	}}
	service := NewService(Options{Providers: []Provider{provider}, Tracker: tracker})
	_, err := service.Search(context.Background(), "q", ProfileStandard, "movies")
	if err == nil {
		t.Fatal("all providers skipped by cooldown must return error")
	}
}

func TestHomeFiltersShelfItemsByCategoryBeforeMerge(t *testing.T) {
	var seenCategory atomic.Value
	categories := []string{"movies", "series", "concerts", "clips"}
	movieA := MediaCard{ID: "vm:1", MediaType: "movie", Category: "movies", Title: "Фильм A"}
	clipA := MediaCard{ID: "vc:1", MediaType: "clip", Category: "clips", Title: "Клип A"}
	concertA := MediaCard{ID: "vx:1", MediaType: "concert", Category: "concerts", Title: "Концерт A"}
	movieB := MediaCard{ID: "vk:1", MediaType: "movie", Category: "movies", Title: "Фильм B"}
	clipB := MediaCard{ID: "vl:1", MediaType: "clip", Category: "clips", Title: "Клип B"}

	providerA := &fakeProvider{
		id:         "video_a",
		categories: categories,
		homeFn: func(ctx context.Context, category string) ([]Shelf, error) {
			seenCategory.Store(category)
			// A provider that returns mixed categories must still be filtered.
			return []Shelf{
				{ID: "video_a", Title: "A", Items: []MediaCard{movieA, clipA, concertA}},
				{ID: "all_sources", Title: "Все источники", Items: []MediaCard{movieA, clipA, concertA}},
			}, nil
		},
	}
	providerB := &fakeProvider{
		id:         "video_b",
		categories: categories,
		homeFn: func(ctx context.Context, category string) ([]Shelf, error) {
			return []Shelf{
				{ID: "video_b", Title: "B", Items: []MediaCard{movieB, clipB}},
				{ID: "all_sources", Title: "Все источники", Items: []MediaCard{movieB, clipB}},
			}, nil
		},
	}
	service := NewService(Options{Providers: []Provider{providerA, providerB}})

	movies, err := service.Home(context.Background(), ProfileStandard, "movies")
	if err != nil {
		t.Fatalf("Home movies: %v", err)
	}
	if got := seenCategory.Load(); got != "movies" {
		t.Fatalf("provider received category %v, want movies", got)
	}
	totalMovies := 0
	for _, shelf := range movies {
		for _, item := range shelf.Items {
			if item.Category != "movies" {
				t.Fatalf("Home(movies) shelf %q leaked category %q: %+v", shelf.ID, item.Category, item)
			}
			totalMovies++
		}
	}
	if totalMovies != 4 {
		t.Fatalf("Home(movies) items = %d, want 4 (video_a, video_b, merged all_sources x2): %+v", totalMovies, movies)
	}
	allSources := 0
	for _, shelf := range movies {
		if shelf.ID == "all_sources" {
			allSources = len(shelf.Items)
		}
	}
	if allSources != 2 {
		t.Fatalf("merged all_sources shelf = %d items, want 2 movie cards: %+v", allSources, movies)
	}

	clips, err := service.Home(context.Background(), ProfileStandard, "clips")
	if err != nil {
		t.Fatalf("Home clips: %v", err)
	}
	totalClips := 0
	for _, shelf := range clips {
		for _, item := range shelf.Items {
			if item.Category != "clips" {
				t.Fatalf("Home(clips) shelf %q leaked category %q: %+v", shelf.ID, item.Category, item)
			}
			totalClips++
		}
	}
	if totalClips != 4 {
		t.Fatalf("Home(clips) items = %d, want 4: %+v", totalClips, clips)
	}
}

func TestHomeCacheTTLAndKidsFilter(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cache := NewCache().WithClock(func() time.Time { return now })
	provider := &fakeProvider{id: "tmdb", categories: []string{"movies", "kids"}, homeFn: func(ctx context.Context, category string) ([]Shelf, error) {
		return []Shelf{{ID: "trending", Title: "Тренды недели", Items: []MediaCard{
			{ID: "1", Title: "Мульт", MediaType: "movie", AgeRating: "0+"},
			{ID: "2", Title: "Хоррор", MediaType: "movie", AgeRating: "18+"},
		}}}, nil
	}}
	service := NewService(Options{Providers: []Provider{provider}, Cache: cache})
	shelves, err := service.Home(context.Background(), ProfileStandard, "")
	if err != nil || len(shelves) != 1 || len(shelves[0].Items) != 2 {
		t.Fatalf("standard home: %+v, %v", shelves, err)
	}
	// Cached: TTL is 1 hour for catalog shelves.
	now = now.Add(59 * time.Minute)
	if _, err := service.Home(context.Background(), ProfileStandard, ""); err != nil {
		t.Fatal(err)
	}
	if provider.calls.Load() != 1 {
		t.Fatalf("home cache must live 1 hour, calls = %d", provider.calls.Load())
	}
	now = now.Add(2 * time.Minute)
	if _, err := service.Home(context.Background(), ProfileStandard, ""); err != nil {
		t.Fatal(err)
	}
	if provider.calls.Load() != 2 {
		t.Fatalf("expired home cache must refetch, calls = %d", provider.calls.Load())
	}

	kids, err := service.Home(context.Background(), ProfileKids, "")
	if err != nil || len(kids) != 1 || len(kids[0].Items) != 1 || kids[0].Items[0].Title != "Мульт" {
		t.Fatalf("kids home: %+v, %v", kids, err)
	}
}
