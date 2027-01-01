package catalog

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/cache"
)

type extrasProvider struct {
	id         string
	categories []string
	searchFn   func(ctx context.Context, query string, limit int) ([]MediaCard, error)
	seasonsFn  func(ctx context.Context, mediaID string, season int) ([]Season, error)
	videosFn   func(ctx context.Context, req VideoRequest) ([]Video, error)
	peopleFn   func(ctx context.Context, query string, limit int) ([]Person, error)
	worksFn    func(ctx context.Context, personID, limit int) (Person, []MediaCard, error)
	scheduleFn func(ctx context.Context, shows []ScheduleShow, from, to time.Time) ([]ScheduleEpisode, error)
	airingFn   func(ctx context.Context) ([]MediaCard, error)
	calls      atomic.Int32
}

func (p *extrasProvider) ID() string { return p.id }

func (p *extrasProvider) Categories() []string { return p.categories }

func (p *extrasProvider) Search(ctx context.Context, query string, limit int) ([]MediaCard, error) {
	p.calls.Add(1)
	if p.searchFn != nil {
		return p.searchFn(ctx, query, limit)
	}
	return nil, nil
}

func (p *extrasProvider) Seasons(ctx context.Context, mediaID string, season int) ([]Season, error) {
	p.calls.Add(1)
	if p.seasonsFn != nil {
		return p.seasonsFn(ctx, mediaID, season)
	}
	return nil, nil
}

func (p *extrasProvider) Videos(ctx context.Context, req VideoRequest) ([]Video, error) {
	p.calls.Add(1)
	if p.videosFn != nil {
		return p.videosFn(ctx, req)
	}
	return nil, nil
}

func (p *extrasProvider) SearchPeople(ctx context.Context, query string, limit int) ([]Person, error) {
	p.calls.Add(1)
	if p.peopleFn != nil {
		return p.peopleFn(ctx, query, limit)
	}
	return nil, nil
}

func (p *extrasProvider) PersonWorks(ctx context.Context, personID, limit int) (Person, []MediaCard, error) {
	p.calls.Add(1)
	if p.worksFn != nil {
		return p.worksFn(ctx, personID, limit)
	}
	return Person{}, nil, nil
}

func (p *extrasProvider) ScheduleEpisodes(ctx context.Context, shows []ScheduleShow, from, to time.Time) ([]ScheduleEpisode, error) {
	p.calls.Add(1)
	if p.scheduleFn != nil {
		return p.scheduleFn(ctx, shows, from, to)
	}
	return nil, nil
}

func (p *extrasProvider) AiringToday(ctx context.Context) ([]MediaCard, error) {
	p.calls.Add(1)
	if p.airingFn != nil {
		return p.airingFn(ctx)
	}
	return nil, nil
}

type airingOnlyProvider struct {
	cards []MediaCard
	err   error
	calls atomic.Int32
}

func (p *airingOnlyProvider) ID() string           { return "tmdb" }
func (p *airingOnlyProvider) Categories() []string { return []string{"series"} }
func (p *airingOnlyProvider) Search(context.Context, string, int) ([]MediaCard, error) {
	return nil, nil
}
func (p *airingOnlyProvider) AiringToday(context.Context) ([]MediaCard, error) {
	p.calls.Add(1)
	return p.cards, p.err
}

func TestExtrasValidation(t *testing.T) {
	service := NewService(Options{Providers: []Provider{&extrasProvider{id: "tmdb"}}})

	seasonCases := []struct {
		profile string
		mediaID string
		season  int
	}{
		{"teen", "tmdb:1", 0},
		{"standard", "", 0},
		{"standard", strings.Repeat("a", 201), 0},
		{"standard", "../tmdb:1", 0},
		{"standard", "tmdb:1/../../etc", 0},
		{"standard", "tmdb:1", 101},
		{"standard", "tmdb:1", -1},
	}
	for _, tc := range seasonCases {
		if _, err := service.Seasons(context.Background(), tc.profile, tc.mediaID, tc.season); !errors.Is(err, ErrInvalidParameter) {
			t.Errorf("Seasons(%q,%q,%d) error = %v, want ErrInvalidParameter", tc.profile, tc.mediaID, tc.season, err)
		}
	}

	videoCases := []struct {
		profile string
		req     VideoRequest
	}{
		{"teen", VideoRequest{MediaID: "tmdb:1"}},
		{"standard", VideoRequest{}},
		{"standard", VideoRequest{MediaID: strings.Repeat("a", 201)}},
		{"standard", VideoRequest{MediaID: "bad id!"}},
		{"standard", VideoRequest{Title: strings.Repeat("я", 301)}},
		{"standard", VideoRequest{MediaID: "tmdb:1", Year: 1700}},
		{"standard", VideoRequest{MediaID: "tmdb:1", MediaType: "clip"}},
	}
	for _, tc := range videoCases {
		if _, err := service.Videos(context.Background(), tc.profile, tc.req); !errors.Is(err, ErrInvalidParameter) {
			t.Errorf("Videos(%q,%+v) error = %v, want ErrInvalidParameter", tc.profile, tc.req, err)
		}
	}

	if _, err := service.SearchPeople(context.Background(), "teen", "нолан", 10); !errors.Is(err, ErrInvalidParameter) {
		t.Errorf("SearchPeople bad profile error = %v", err)
	}
	if _, err := service.SearchPeople(context.Background(), "standard", "   ", 10); !errors.Is(err, ErrInvalidParameter) {
		t.Errorf("SearchPeople empty query error = %v", err)
	}
	if _, err := service.SearchPeople(context.Background(), "standard", strings.Repeat("я", 101), 10); !errors.Is(err, ErrInvalidParameter) {
		t.Errorf("SearchPeople long query error = %v", err)
	}
	for _, personID := range []int{0, -5, 2_000_000_000} {
		if _, _, err := service.PersonWorks(context.Background(), "standard", personID, 10); !errors.Is(err, ErrInvalidParameter) {
			t.Errorf("PersonWorks id %d error = %v", personID, err)
		}
	}
	if _, _, err := service.PersonWorks(context.Background(), "teen", 525, 10); !errors.Is(err, ErrInvalidParameter) {
		t.Errorf("PersonWorks bad profile error = %v", err)
	}

	show := ScheduleShow{Title: "Дом Дракона", Year: 2022}
	if _, err := service.Schedule(context.Background(), "teen", []ScheduleShow{show}, time.Time{}, 7); !errors.Is(err, ErrInvalidParameter) {
		t.Errorf("Schedule bad profile error = %v", err)
	}
	if _, err := service.Schedule(context.Background(), "standard", []ScheduleShow{show}, time.Time{}, 15); !errors.Is(err, ErrInvalidParameter) {
		t.Errorf("Schedule days 15 error = %v", err)
	}
	if _, err := service.Schedule(context.Background(), "standard", []ScheduleShow{show}, time.Time{}, -1); !errors.Is(err, ErrInvalidParameter) {
		t.Errorf("Schedule days -1 error = %v", err)
	}
	manyShows := make([]ScheduleShow, 31)
	for i := range manyShows {
		manyShows[i] = ScheduleShow{Title: "Show", MediaID: "tvmaze:1"}
	}
	if _, err := service.Schedule(context.Background(), "standard", manyShows, time.Time{}, 7); !errors.Is(err, ErrInvalidParameter) {
		t.Errorf("Schedule 31 shows error = %v", err)
	}
	badShows := [][]ScheduleShow{
		{{}},
		{{Title: strings.Repeat("я", 301)}},
		{{MediaID: "bad id!"}},
		{{MediaID: strings.Repeat("a", 201)}},
		{{Title: "Show", Year: 1700}},
	}
	for i, shows := range badShows {
		if _, err := service.Schedule(context.Background(), "standard", shows, time.Time{}, 7); !errors.Is(err, ErrInvalidParameter) {
			t.Errorf("Schedule bad show case %d error = %v", i, err)
		}
	}
}

func TestExtrasSeasonsRoutingCacheAndFallbacks(t *testing.T) {
	tmdbSeasons := []Season{{
		SeasonNumber: 1,
		Name:         "Сезон 1",
		EpisodeCount: 1,
		Episodes:     []Episode{{SeasonNumber: 1, EpisodeNumber: 1, Name: "Пилот"}},
	}}
	tvmazeSeasons := []Season{{SeasonNumber: 0, Name: "Спецвыпуски", EpisodeCount: 0}}
	tmdb := &extrasProvider{id: "tmdb", categories: []string{"movies", "series"}, seasonsFn: func(ctx context.Context, mediaID string, season int) ([]Season, error) {
		if strings.HasPrefix(mediaID, "tmdb:") {
			out := make([]Season, len(tmdbSeasons))
			copy(out, tmdbSeasons)
			return out, nil
		}
		return nil, nil
	}}
	tvmaze := &extrasProvider{id: "tvmaze", categories: []string{"series"}, seasonsFn: func(ctx context.Context, mediaID string, season int) ([]Season, error) {
		if strings.HasPrefix(mediaID, "tvmaze:") {
			return tvmazeSeasons, nil
		}
		return nil, nil
	}}
	service := NewService(Options{Providers: []Provider{tmdb, tvmaze}})

	seasons, err := service.Seasons(context.Background(), ProfileStandard, "tmdb:1399", 1)
	if err != nil {
		t.Fatalf("Seasons tmdb: %v", err)
	}
	if len(seasons) != 1 || seasons[0].Name != "Сезон 1" || len(seasons[0].Episodes) != 1 {
		t.Fatalf("tmdb seasons = %+v", seasons)
	}
	if tmdb.calls.Load() != 1 || tvmaze.calls.Load() != 1 {
		t.Fatalf("calls tmdb=%d tvmaze=%d, want 1/1 (both providers queried, prefix-skipping)", tmdb.calls.Load(), tvmaze.calls.Load())
	}
	// Kids profile is fail-closed: empty seasons without provider calls.
	kidsSeasons, err := service.Seasons(context.Background(), ProfileKids, "tmdb:1399", 1)
	if err != nil || kidsSeasons == nil || len(kidsSeasons) != 0 {
		t.Fatalf("kids seasons = %+v, %v (want empty non-nil)", kidsSeasons, err)
	}
	if tmdb.calls.Load() != 1 || tvmaze.calls.Load() != 1 {
		t.Fatalf("kids seasons must not call providers: tmdb=%d tvmaze=%d", tmdb.calls.Load(), tvmaze.calls.Load())
	}
	// Cache hit: a repeated standard call does not query providers again.
	callsAfterStandard := tmdb.calls.Load()
	if _, err := service.Seasons(context.Background(), ProfileStandard, "tmdb:1399", 1); err != nil {
		t.Fatalf("cached Seasons tmdb: %v", err)
	}
	if tmdb.calls.Load() != callsAfterStandard || tvmaze.calls.Load() != callsAfterStandard {
		t.Fatalf("cache hit called providers again: tmdb=%d tvmaze=%d", tmdb.calls.Load(), tvmaze.calls.Load())
	}
	viaTVMaze, err := service.Seasons(context.Background(), ProfileStandard, "tvmaze:82", 0)
	if err != nil || len(viaTVMaze) != 1 || viaTVMaze[0].Name != "Спецвыпуски" {
		t.Fatalf("tvmaze seasons = %+v, %v", viaTVMaze, err)
	}
	unknown, err := service.Seasons(context.Background(), ProfileStandard, "anilibria:3401", 0)
	if err != nil || unknown == nil || len(unknown) != 0 {
		t.Fatalf("unknown prefix must be handled empty: %+v, %v", unknown, err)
	}

	// Provider returning nil episodes gets normalized to non-nil arrays.
	normalizing := &extrasProvider{id: "norm", seasonsFn: func(ctx context.Context, mediaID string, season int) ([]Season, error) {
		return []Season{{SeasonNumber: 1, Name: "Сезон 1", Episodes: nil}}, nil
	}}
	normService := NewService(Options{Providers: []Provider{normalizing}})
	normalized, err := normService.Seasons(context.Background(), ProfileStandard, "norm:1", 0)
	if err != nil || normalized[0].Episodes == nil {
		t.Fatalf("episodes must be normalized to non-nil: %+v, %v", normalized, err)
	}

	// First non-empty result in provider order wins; earlier empty handled result does not block later.
	emptyFirst := &extrasProvider{id: "empty", seasonsFn: func(ctx context.Context, mediaID string, season int) ([]Season, error) {
		return []Season{}, nil
	}}
	nonEmpty := &extrasProvider{id: "full", seasonsFn: func(ctx context.Context, mediaID string, season int) ([]Season, error) {
		return []Season{{SeasonNumber: 2, Name: "Второй провайдер"}}, nil
	}}
	orderService := NewService(Options{Providers: []Provider{emptyFirst, nonEmpty}})
	fromSecond, err := orderService.Seasons(context.Background(), ProfileStandard, "x:1", 0)
	if err != nil || len(fromSecond) != 1 || fromSecond[0].Name != "Второй провайдер" {
		t.Fatalf("first non-empty must win: %+v, %v", fromSecond, err)
	}

	// Error-only providers surface an error; a handled empty provider absorbs the failure.
	failing := &extrasProvider{id: "failing", seasonsFn: func(ctx context.Context, mediaID string, season int) ([]Season, error) {
		return nil, errors.New("upstream timeout")
	}}
	skipping := &extrasProvider{id: "skip", seasonsFn: func(ctx context.Context, mediaID string, season int) ([]Season, error) {
		return nil, nil
	}}
	errorService := NewService(Options{Providers: []Provider{failing, skipping}})
	if _, err := errorService.Seasons(context.Background(), ProfileStandard, "tmdb:1", 0); err == nil || !strings.Contains(err.Error(), "не ответили") {
		t.Fatalf("all-failing error = %v", err)
	}
	handledEmpty := &extrasProvider{id: "empty2", seasonsFn: func(ctx context.Context, mediaID string, season int) ([]Season, error) {
		return []Season{}, nil
	}}
	partialService := NewService(Options{Providers: []Provider{failing, handledEmpty}})
	partial, err := partialService.Seasons(context.Background(), ProfileStandard, "tmdb:1", 0)
	if err != nil || partial == nil || len(partial) != 0 {
		t.Fatalf("handled empty provider must absorb other error: %+v, %v", partial, err)
	}

	// No provider implements the capability.
	noCapability := NewService(Options{Providers: []Provider{&fakeProvider{id: "plain"}}})
	if _, err := noCapability.Seasons(context.Background(), ProfileStandard, "tmdb:1", 0); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("no capability error = %v, want ErrCapabilityUnavailable", err)
	}
}

func TestExtrasPersistentCacheAndNamespace(t *testing.T) {
	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer store.Close()

	provider := &extrasProvider{id: "tmdb", seasonsFn: func(ctx context.Context, mediaID string, season int) ([]Season, error) {
		return []Season{{SeasonNumber: 1, Name: "Сезон 1", EpisodeCount: 2, Episodes: []Episode{}}}, nil
	}}
	first := NewService(Options{Providers: []Provider{provider}}).WithCacheStore(store)
	if seasons, err := first.Seasons(context.Background(), ProfileStandard, "tmdb:1399", 0); err != nil || len(seasons) != 1 {
		t.Fatalf("first Seasons: %+v, %v", seasons, err)
	}
	if provider.calls.Load() != 1 {
		t.Fatalf("first call count = %d", provider.calls.Load())
	}
	// New service instance (Hub restart) hits SQLite persistent cache.
	second := NewService(Options{Providers: []Provider{provider}}).WithCacheStore(store)
	seasons, err := second.Seasons(context.Background(), ProfileStandard, "tmdb:1399", 0)
	if err != nil || len(seasons) != 1 || seasons[0].Name != "Сезон 1" || seasons[0].Episodes == nil {
		t.Fatalf("persistent Seasons corrupted: %+v, %v", seasons, err)
	}
	if provider.calls.Load() != 1 {
		t.Fatalf("persistent cache hit called provider: %d", provider.calls.Load())
	}
	second.SetCacheNamespace("manifest-gen-2")
	if _, err := second.Seasons(context.Background(), ProfileStandard, "tmdb:1399", 0); err != nil {
		t.Fatalf("namespaced Seasons: %v", err)
	}
	if provider.calls.Load() != 2 {
		t.Fatalf("namespace change must bypass cache: calls = %d", provider.calls.Load())
	}
}

func TestExtrasVideosKidsFilterAndCache(t *testing.T) {
	allVideos := []Video{
		{Key: "trailer-official", Name: "Трейлер", Site: "YouTube", Type: "Trailer", Official: true, Language: "ru", PublishedAt: "2020-01-01"},
		{Key: "teaser-official", Name: "Тизер", Site: "YouTube", Type: "Teaser", Official: true, Language: "ru"},
		{Key: "clip-official", Name: "Отрывок", Site: "YouTube", Type: "Clip", Official: true, Language: "ru"},
		{Key: "trailer-fan", Name: "Фан-трейлер", Site: "YouTube", Type: "Trailer", Official: false, Language: "ru"},
		{Key: "teaser-fan", Name: "Фан-тизер", Site: "YouTube", Type: "Teaser", Official: false, Language: "en"},
	}
	provider := &extrasProvider{id: "tmdb", videosFn: func(ctx context.Context, req VideoRequest) ([]Video, error) {
		return allVideos, nil
	}}
	service := NewService(Options{Providers: []Provider{provider}})

	standard, err := service.Videos(context.Background(), ProfileStandard, VideoRequest{MediaID: "tmdb:603"})
	if err != nil || len(standard) != 5 {
		t.Fatalf("standard videos = %+v, %v", standard, err)
	}
	// Kids profile is fail-closed: empty videos without provider calls.
	kids, err := service.Videos(context.Background(), ProfileKids, VideoRequest{MediaID: "tmdb:603"})
	if err != nil {
		t.Fatalf("kids videos: %v", err)
	}
	if kids == nil || len(kids) != 0 {
		t.Fatalf("kids videos must be empty: %+v", kids)
	}
	if provider.calls.Load() != 1 {
		t.Fatalf("kids videos must not call provider: calls = %d", provider.calls.Load())
	}
	if _, err := service.Videos(context.Background(), ProfileStandard, VideoRequest{MediaID: "tmdb:603"}); err != nil {
		t.Fatalf("cached videos: %v", err)
	}
	if provider.calls.Load() != 1 {
		t.Fatalf("cached standard videos must not call provider: %d", provider.calls.Load())
	}

	emptyProvider := &extrasProvider{id: "tmdb", videosFn: func(ctx context.Context, req VideoRequest) ([]Video, error) {
		return []Video{}, nil
	}}
	emptyService := NewService(Options{Providers: []Provider{emptyProvider}})
	empty, err := emptyService.Videos(context.Background(), ProfileStandard, VideoRequest{MediaID: "tmdb:1"})
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("handled empty videos = %+v, %v", empty, err)
	}

	noCapability := NewService(Options{Providers: []Provider{&fakeProvider{id: "plain"}}})
	if _, err := noCapability.Videos(context.Background(), ProfileStandard, VideoRequest{MediaID: "tmdb:1"}); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("videos no capability error = %v", err)
	}
	failingProvider := &extrasProvider{id: "tmdb", videosFn: func(ctx context.Context, req VideoRequest) ([]Video, error) {
		return nil, errors.New("boom")
	}}
	failingService := NewService(Options{Providers: []Provider{failingProvider}})
	if _, err := failingService.Videos(context.Background(), ProfileStandard, VideoRequest{MediaID: "tmdb:1"}); err == nil || !strings.Contains(err.Error(), "не ответили") {
		t.Fatalf("videos failing error = %v", err)
	}
}

func TestExtrasPeopleKidsFailClosedAndCache(t *testing.T) {
	people := []Person{{ID: 525, Name: "Кристофер Нолан", ProfileURL: "https://image.tmdb.org/t/p/w185/n.jpg", KnownForDepartment: "Directing", KnownFor: []string{"Начало"}}}
	var gotLimit atomic.Int32
	provider := &extrasProvider{
		id: "tmdb",
		peopleFn: func(ctx context.Context, query string, limit int) ([]Person, error) {
			gotLimit.Store(int32(limit))
			return people, nil
		},
		worksFn: func(ctx context.Context, personID, limit int) (Person, []MediaCard, error) {
			return Person{ID: 525, Name: "Кристофер Нолан", KnownForDepartment: "Directing", KnownFor: []string{"Начало"}},
				[]MediaCard{
					{ID: "tmdb:1", MediaType: "movie", Category: "movies", Title: "Первый"},
					{ID: "tmdb:2", MediaType: "series", Category: "series", Title: "Второй"},
					{ID: "tmdb:1", MediaType: "movie", Category: "movies", Title: "Дубль"},
					{ID: "tmdb:3", MediaType: "adult", Category: "adult", Title: "Взрослый"},
					{ID: "tmdb:4", MediaType: "movie", Category: "movies", Title: "Третий"},
				}, nil
		},
	}
	service := NewService(Options{Providers: []Provider{provider}})

	found, err := service.SearchPeople(context.Background(), ProfileStandard, "  нолан ", 0)
	if err != nil || len(found) != 1 || found[0].Name != "Кристофер Нолан" {
		t.Fatalf("SearchPeople = %+v, %v", found, err)
	}
	if gotLimit.Load() != 10 {
		t.Fatalf("default limit = %d, want 10", gotLimit.Load())
	}
	// Cache hit.
	if _, err := service.SearchPeople(context.Background(), ProfileStandard, "нолан", 50); err != nil {
		t.Fatalf("cached SearchPeople: %v", err)
	}
	if gotLimit.Load() != 20 {
		t.Fatalf("limit clamp = %d, want 20", gotLimit.Load())
	}
	callsAfterStandard := provider.calls.Load()

	kidsPeople, err := service.SearchPeople(context.Background(), ProfileKids, "нолан", 10)
	if err != nil || kidsPeople == nil || len(kidsPeople) != 0 {
		t.Fatalf("kids people must be empty: %+v, %v", kidsPeople, err)
	}
	if provider.calls.Load() != callsAfterStandard {
		t.Fatalf("kids people must not query providers: calls=%d want=%d", provider.calls.Load(), callsAfterStandard)
	}

	person, items, err := service.PersonWorks(context.Background(), ProfileStandard, 525, 2)
	if err != nil {
		t.Fatalf("PersonWorks: %v", err)
	}
	if person.ID != 525 || person.Name != "Кристофер Нолан" {
		t.Fatalf("person = %+v", person)
	}
	if len(items) != 2 || items[0].ID != "tmdb:1" || items[1].ID != "tmdb:2" {
		t.Fatalf("works items (limit/dedupe/adult filter) = %+v", items)
	}
	callsAfterWorks := provider.calls.Load()
	if _, _, err := service.PersonWorks(context.Background(), ProfileStandard, 525, 2); err != nil {
		t.Fatalf("cached PersonWorks: %v", err)
	}
	if provider.calls.Load() != callsAfterWorks {
		t.Fatalf("cached PersonWorks called provider: %d -> %d", callsAfterWorks, provider.calls.Load())
	}

	kidsPerson, kidsItems, err := service.PersonWorks(context.Background(), ProfileKids, 525, 10)
	if err != nil || kidsItems == nil || len(kidsItems) != 0 || kidsPerson.ID != 0 || kidsPerson.Name != "" || kidsPerson.KnownFor == nil {
		t.Fatalf("kids PersonWorks must be fail-closed: %+v | %+v | %v", kidsPerson, kidsItems, err)
	}
	if provider.calls.Load() != callsAfterWorks {
		t.Fatalf("kids works must not query providers: calls=%d want=%d", provider.calls.Load(), callsAfterWorks)
	}

	noCapability := NewService(Options{Providers: []Provider{&fakeProvider{id: "plain"}}})
	if _, err := noCapability.SearchPeople(context.Background(), ProfileStandard, "q", 5); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("people no capability error = %v", err)
	}
	if _, _, err := noCapability.PersonWorks(context.Background(), ProfileStandard, 525, 5); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("works no capability error = %v", err)
	}
	skipping := &extrasProvider{id: "tmdb_asia"}
	skipService := NewService(Options{Providers: []Provider{skipping}})
	if _, err := skipService.SearchPeople(context.Background(), ProfileStandard, "q", 5); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("skipping provider people error = %v, want ErrCapabilityUnavailable", err)
	}
	if _, _, err := skipService.PersonWorks(context.Background(), ProfileStandard, 525, 5); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("skipping provider works error = %v, want ErrCapabilityUnavailable", err)
	}
	failing := &extrasProvider{id: "tmdb", peopleFn: func(context.Context, string, int) ([]Person, error) {
		return nil, errors.New("boom")
	}}
	failService := NewService(Options{Providers: []Provider{failing}})
	if _, err := failService.SearchPeople(context.Background(), ProfileStandard, "q", 5); err == nil || !strings.Contains(err.Error(), "не ответили") {
		t.Fatalf("people provider error = %v", err)
	}
}

func TestExtrasScheduleWindowPopularAndCaching(t *testing.T) {
	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	var gotFrom, gotTo time.Time
	var gotShows []ScheduleShow
	scheduleEpisodes := []ScheduleEpisode{
		{ShowTitle: "Дом Дракона", MediaID: "tvmaze:900", Season: 1, Episode: 2, Name: "Второй", Airdate: "2027-01-03", Airtime: "21:00"},
		{ShowTitle: "Дом Дракона", MediaID: "tvmaze:900", Season: 1, Episode: 2, Name: "Дубль", Airdate: "2027-01-03", Airtime: "21:00"},
		{ShowTitle: "Дом Дракона", MediaID: "tvmaze:900", Season: 1, Episode: 1, Name: "Первый", Airdate: "2027-01-02", Airtime: "21:00"},
		{ShowTitle: "Дом Дракона", MediaID: "tvmaze:900", Season: 1, Episode: 3, Name: "Утро", Airdate: "2027-01-02", Airtime: "09:00"},
	}
	popularCards := []MediaCard{{ID: "tmdb:1", MediaType: "series", Category: "series", Title: "Первый популярный"}}
	for i := 2; i <= 13; i++ {
		if i == 2 {
			popularCards = append(popularCards, MediaCard{ID: "tmdb:1", MediaType: "series", Category: "series", Title: "Дубль"})
		}
		popularCards = append(popularCards, MediaCard{ID: "tmdb:" + string(rune('a'+i)), MediaType: "series", Category: "series", Title: "Популярный " + string(rune('a'+i))})
	}
	popularCards = append(popularCards, MediaCard{ID: "tmdb:adult", MediaType: "adult", Category: "adult", Title: "Adults"})
	provider := &extrasProvider{
		id: "tvmaze",
		scheduleFn: func(ctx context.Context, shows []ScheduleShow, windowFrom, windowTo time.Time) ([]ScheduleEpisode, error) {
			gotShows = shows
			gotFrom, gotTo = windowFrom, windowTo
			return scheduleEpisodes, nil
		},
		airingFn: func(ctx context.Context) ([]MediaCard, error) {
			return popularCards, nil
		},
	}
	service := NewService(Options{Providers: []Provider{provider}})
	shows := []ScheduleShow{{Title: "Дом Дракона", Year: 2022, MediaID: "tmdb:94997"}}

	result, err := service.Schedule(context.Background(), ProfileStandard, shows, from, 3)
	if err != nil {
		t.Fatalf("Schedule: %v", err)
	}
	if result.From != "2027-01-01" || result.Days != 3 {
		t.Fatalf("schedule header wrong: %+v", result)
	}
	if !gotFrom.Equal(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)) || !gotTo.Equal(time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("window = [%s, %s], want [2026-12-31, 2027-01-03]", gotFrom.Format("2006-01-02"), gotTo.Format("2006-01-02"))
	}
	if len(gotShows) != 1 || gotShows[0].Title != "Дом Дракона" || gotShows[0].MediaID != "tmdb:94997" {
		t.Fatalf("shows passed to provider wrong: %+v", gotShows)
	}
	if len(result.Episodes) != 3 {
		t.Fatalf("episodes = %d, want 3 (dedupe): %+v", len(result.Episodes), result.Episodes)
	}
	if result.Episodes[0].Episode != 3 || result.Episodes[1].Episode != 1 || result.Episodes[2].Episode != 2 {
		t.Fatalf("episodes sort wrong: %+v", result.Episodes)
	}
	if len(result.Popular) != 12 {
		t.Fatalf("popular = %d, want 12 (dedupe + cap + adult filter): %+v", len(result.Popular), result.Popular)
	}
	if result.Popular[0].ID != "tmdb:1" {
		t.Fatalf("popular order changed: %+v", result.Popular)
	}
	for _, card := range result.Popular {
		if card.MediaType == "adult" || card.Category == "adult" || card.ID == "tmdb:2" {
			t.Fatalf("adult/duplicate leaked into popular: %+v", card)
		}
	}
	callsAfter := provider.calls.Load()
	if _, err := service.Schedule(context.Background(), ProfileStandard, shows, from, 3); err != nil {
		t.Fatalf("cached Schedule: %v", err)
	}
	if provider.calls.Load() != callsAfter {
		t.Fatalf("cached schedule must not call providers: %d -> %d", callsAfter, provider.calls.Load())
	}

	// days=0 defaults to 7; zero from defaults to today UTC.
	defaultResult, err := service.Schedule(context.Background(), ProfileStandard, nil, time.Time{}, 0)
	if err != nil {
		t.Fatalf("Schedule defaults: %v", err)
	}
	if defaultResult.Days != 7 || defaultResult.From != time.Now().UTC().Format("2006-01-02") {
		t.Fatalf("default schedule header = %+v", defaultResult)
	}
	if defaultResult.Episodes == nil || defaultResult.Popular == nil {
		t.Fatalf("default schedule arrays must be non-nil: %+v", defaultResult)
	}
}

func TestExtrasScheduleKidsDegradationAndCapability(t *testing.T) {
	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	scheduleCalls := atomic.Int32{}
	airingCalls := atomic.Int32{}
	provider := &extrasProvider{
		id: "tvmaze",
		scheduleFn: func(ctx context.Context, shows []ScheduleShow, windowFrom, windowTo time.Time) ([]ScheduleEpisode, error) {
			scheduleCalls.Add(1)
			return []ScheduleEpisode{{ShowTitle: "Show", MediaID: "tvmaze:1", Season: 1, Episode: 1, Name: "Ep", Airdate: "2027-01-02"}}, nil
		},
		airingFn: func(ctx context.Context) ([]MediaCard, error) {
			airingCalls.Add(1)
			return []MediaCard{{ID: "tmdb:1", MediaType: "series", Category: "series", Title: "Популярный"}}, nil
		},
	}
	service := NewService(Options{Providers: []Provider{provider}})
	shows := []ScheduleShow{{Title: "Show", MediaID: "tvmaze:1"}}

	kids, err := service.Schedule(context.Background(), ProfileKids, shows, from, 7)
	if err != nil {
		t.Fatalf("kids schedule: %v", err)
	}
	if len(kids.Episodes) != 0 || kids.Episodes == nil || len(kids.Popular) != 0 || kids.Popular == nil {
		t.Fatalf("kids schedule must be fail-closed empty: %+v", kids)
	}
	if scheduleCalls.Load() != 0 || airingCalls.Load() != 0 {
		t.Fatalf("kids schedule must not call providers: schedule=%d airing=%d", scheduleCalls.Load(), airingCalls.Load())
	}

	// Airing failure is tolerated: episodes are still returned (partial result).
	partialProvider := &extrasProvider{
		id: "tvmaze",
		scheduleFn: func(ctx context.Context, shows []ScheduleShow, windowFrom, windowTo time.Time) ([]ScheduleEpisode, error) {
			return []ScheduleEpisode{{ShowTitle: "Show", MediaID: "tvmaze:1", Season: 1, Episode: 1, Name: "Ep", Airdate: "2027-01-02"}}, nil
		},
		airingFn: func(ctx context.Context) ([]MediaCard, error) {
			return nil, errors.New("airing down")
		},
	}
	partialService := NewService(Options{Providers: []Provider{partialProvider}})
	partial, err := partialService.Schedule(context.Background(), ProfileStandard, shows, from, 7)
	if err != nil {
		t.Fatalf("partial schedule must not fail: %v", err)
	}
	if len(partial.Episodes) != 1 || partial.Popular == nil || len(partial.Popular) != 0 {
		t.Fatalf("partial schedule = %+v", partial)
	}

	// All schedule providers failing surfaces an error.
	failingProvider := &extrasProvider{
		id: "tvmaze",
		scheduleFn: func(ctx context.Context, shows []ScheduleShow, windowFrom, windowTo time.Time) ([]ScheduleEpisode, error) {
			return nil, errors.New("schedule down")
		},
	}
	failingService := NewService(Options{Providers: []Provider{failingProvider}})
	if _, err := failingService.Schedule(context.Background(), ProfileStandard, shows, from, 7); err == nil || !strings.Contains(err.Error(), "не ответили") {
		t.Fatalf("failing schedule error = %v", err)
	}

	// Shows requested but no ScheduleProvider registered => ErrCapabilityUnavailable.
	noSchedule := NewService(Options{Providers: []Provider{&fakeProvider{id: "plain"}}})
	if _, err := noSchedule.Schedule(context.Background(), ProfileStandard, shows, from, 7); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("no schedule provider error = %v, want ErrCapabilityUnavailable", err)
	}
	// No shows and only an airing provider is fine: episodes empty, popular present.
	airingOnly := &airingOnlyProvider{cards: []MediaCard{{ID: "tmdb:7", MediaType: "series", Category: "series", Title: "В эфире"}}}
	airingService := NewService(Options{Providers: []Provider{airingOnly}})
	airingResult, err := airingService.Schedule(context.Background(), ProfileStandard, nil, from, 7)
	if err != nil {
		t.Fatalf("airing-only schedule: %v", err)
	}
	if len(airingResult.Episodes) != 0 || len(airingResult.Popular) != 1 || airingResult.Popular[0].ID != "tmdb:7" {
		t.Fatalf("airing-only schedule = %+v", airingResult)
	}
	if airingOnly.calls.Load() != 1 {
		t.Fatalf("airing calls = %d, want 1", airingOnly.calls.Load())
	}
	// Airing-only provider without shows must still 503 when shows are requested.
	if _, err := airingService.Schedule(context.Background(), ProfileStandard, shows, from, 7); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("shows without schedule provider error = %v", err)
	}

	// Merged episodes are capped at 200.
	many := make([]ScheduleEpisode, 0, 205)
	for i := 0; i < 205; i++ {
		many = append(many, ScheduleEpisode{
			ShowTitle: "Show",
			MediaID:   "tvmaze:1",
			Season:    1,
			Episode:   i + 1,
			Name:      "Ep",
			Airdate:   from.Format("2006-01-02"),
			Airtime:   "10:00",
		})
	}
	capProvider := &extrasProvider{id: "tvmaze", scheduleFn: func(ctx context.Context, shows []ScheduleShow, windowFrom, windowTo time.Time) ([]ScheduleEpisode, error) {
		return many, nil
	}}
	capService := NewService(Options{Providers: []Provider{capProvider}})
	capped, err := capService.Schedule(context.Background(), ProfileStandard, shows, from, 7)
	if err != nil || len(capped.Episodes) != 200 {
		t.Fatalf("episode cap = %d, err = %v", len(capped.Episodes), err)
	}
}

func TestExtrasScheduleAggregatesAniListWithOtherProviders(t *testing.T) {
	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var tvmazeShows, anilistShows []ScheduleShow
	tvmaze := &extrasProvider{
		id:         "tvmaze",
		categories: []string{"series"},
		scheduleFn: func(ctx context.Context, shows []ScheduleShow, windowFrom, windowTo time.Time) ([]ScheduleEpisode, error) {
			mu.Lock()
			tvmazeShows = append([]ScheduleShow{}, shows...)
			mu.Unlock()
			return []ScheduleEpisode{
				{ShowTitle: "Дом Дракона", MediaID: "tvmaze:900", Season: 1, Episode: 1, Name: "Серия 1", Airdate: "2027-01-02", Airtime: "21:00", Network: "HBO"},
			}, nil
		},
		airingFn: func(ctx context.Context) ([]MediaCard, error) {
			return []MediaCard{{ID: "tmdb:1", MediaType: "series", Category: "series", Title: "Популярный"}}, nil
		},
	}
	anilist := &extrasProvider{
		id:         "anilist",
		categories: []string{"doramas"},
		scheduleFn: func(ctx context.Context, shows []ScheduleShow, windowFrom, windowTo time.Time) ([]ScheduleEpisode, error) {
			mu.Lock()
			anilistShows = append([]ScheduleShow{}, shows...)
			mu.Unlock()
			return []ScheduleEpisode{
				{ShowTitle: "One Piece", MediaID: "anilist:21", Season: 0, Episode: 1123, Name: "Эпизод 1123", Airdate: "2027-01-02", Airtime: "12:00", Network: "AniList", ImageURL: "https://cdn.example.test/21.jpg"},
				{ShowTitle: "Naruto", MediaID: "anilist:20", Season: 0, Episode: 5, Name: "Эпизод 5", Airdate: "2027-01-01", Airtime: "18:30", Network: "AniList"},
			}, nil
		},
	}
	service := NewService(Options{Providers: []Provider{tvmaze, anilist}})
	shows := []ScheduleShow{
		{Title: "Дом Дракона", Year: 2022, MediaID: "tmdb:94997"},
		{Title: "One Piece", MediaID: "anilist:21"},
		{Title: "Naruto", Year: 2002, MediaID: "anilist:20"},
	}
	result, err := service.Schedule(context.Background(), ProfileStandard, shows, from, 3)
	if err != nil {
		t.Fatalf("Schedule: %v", err)
	}
	if len(result.Episodes) != 3 {
		t.Fatalf("episodes = %d, want 3 (merged): %+v", len(result.Episodes), result.Episodes)
	}
	wantIDs := []string{"anilist:20", "anilist:21", "tvmaze:900"}
	wantTimes := []string{"18:30", "12:00", "21:00"}
	for i := range wantIDs {
		if result.Episodes[i].MediaID != wantIDs[i] || result.Episodes[i].Airtime != wantTimes[i] {
			t.Fatalf("episode %d = %+v, want media_id %s at %s", i, result.Episodes[i], wantIDs[i], wantTimes[i])
		}
	}
	if len(result.Popular) != 1 || result.Popular[0].ID != "tmdb:1" {
		t.Fatalf("popular = %+v", result.Popular)
	}
	mu.Lock()
	if len(tvmazeShows) != len(shows) || len(anilistShows) != len(shows) {
		mu.Unlock()
		t.Fatalf("providers must receive all shows: tvmaze=%+v anilist=%+v", tvmazeShows, anilistShows)
	}
	for i := range shows {
		if tvmazeShows[i] != shows[i] || anilistShows[i] != shows[i] {
			mu.Unlock()
			t.Fatalf("shows %d passed wrong: tvmaze=%+v anilist=%+v", i, tvmazeShows[i], anilistShows[i])
		}
	}
	mu.Unlock()

	// When one schedule provider fails, the other provider's episodes still
	// aggregate (partial result), and the kids profile stays fail-closed.
	failingTVMaze := &extrasProvider{
		id: "tvmaze",
		scheduleFn: func(ctx context.Context, shows []ScheduleShow, windowFrom, windowTo time.Time) ([]ScheduleEpisode, error) {
			return nil, errors.New("tvmaze down")
		},
	}
	partialService := NewService(Options{Providers: []Provider{failingTVMaze, anilist}})
	partial, err := partialService.Schedule(context.Background(), ProfileStandard, shows, from, 3)
	if err != nil {
		t.Fatalf("partial Schedule: %v", err)
	}
	if len(partial.Episodes) != 2 || partial.Episodes[0].MediaID != "anilist:20" || partial.Episodes[1].MediaID != "anilist:21" {
		t.Fatalf("partial episodes = %+v", partial.Episodes)
	}
	kids, err := service.Schedule(context.Background(), ProfileKids, shows, from, 3)
	if err != nil || kids.Episodes == nil || len(kids.Episodes) != 0 || kids.Popular == nil || len(kids.Popular) != 0 {
		t.Fatalf("kids schedule = %+v, err = %v", kids, err)
	}
}
