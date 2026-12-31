package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

// ErrCapabilityUnavailable is returned when no registered metadata provider
// implements the requested optional catalog capability (seasons, videos,
// people, schedule or airing).
var ErrCapabilityUnavailable = errors.New("раздел каталога недоступен: нет подходящего источника")

// ErrInvalidParameter wraps extras request validation failures; HTTP handlers
// map it to 400 Bad Request with the wrapped Russian message.
var ErrInvalidParameter = errors.New("некорректный параметр запроса")

const (
	maxExtraMediaIDRunes = 200
	maxExtraTitleRunes   = 300
	maxScheduleShows     = 30
	maxScheduleDays      = 14
	defaultScheduleDays  = 7
	maxScheduleEpisodes  = 200
	maxPopularCards      = 12
)

func invalidExtraParameter(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidParameter, fmt.Sprintf(format, args...))
}

func normalizeExtraProfile(profileType string) (string, error) {
	profileType = strings.TrimSpace(strings.ToLower(profileType))
	if profileType == "" {
		return ProfileStandard, nil
	}
	if profileType != ProfileStandard && profileType != ProfileKids {
		return "", invalidExtraParameter("profile_type должен быть standard или kids")
	}
	return profileType, nil
}

func isValidExtraMediaID(mediaID string) bool {
	if mediaID == "" || len([]rune(mediaID)) > maxExtraMediaIDRunes {
		return false
	}
	for i, r := range mediaID {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if i == 0 {
			if !isAlphaNum {
				return false
			}
			continue
		}
		if !isAlphaNum && r != ':' && r != '_' && r != '.' && r != '-' {
			return false
		}
	}
	return true
}

func knownExtraVideoMediaType(value string) bool {
	switch value {
	case "movie", "series", "dorama", "anime", "ai_series":
		return true
	default:
		return false
	}
}

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:8])
}

func (s *Service) persistentJSON(ctx context.Context, memKey string, out any) bool {
	if s.persistent == nil {
		return false
	}
	data, found, err := s.persistent.Get(ctx, "catalog:"+memKey)
	if err != nil || !found {
		return false
	}
	return json.Unmarshal(data, out) == nil
}

func (s *Service) storeJSON(ctx context.Context, memKey string, value any, ttl time.Duration) {
	s.cache.Set(memKey, value, ttl)
	if s.persistent == nil {
		return
	}
	if data, err := json.Marshal(value); err == nil {
		_ = s.persistent.Set(ctx, "catalog:"+memKey, data, ttl)
	}
}

func cloneSeasons(in []Season) []Season {
	out := make([]Season, len(in))
	for i, season := range in {
		out[i] = season
		out[i].Episodes = append([]Episode{}, season.Episodes...)
	}
	return out
}

func cloneVideos(in []Video) []Video {
	out := make([]Video, len(in))
	copy(out, in)
	return out
}

func clonePeople(in []Person) []Person {
	out := make([]Person, len(in))
	for i, person := range in {
		out[i] = person
		out[i].KnownFor = append([]string{}, person.KnownFor...)
	}
	return out
}

func cloneScheduleEpisodes(in []ScheduleEpisode) []ScheduleEpisode {
	out := make([]ScheduleEpisode, len(in))
	copy(out, in)
	return out
}

func cloneScheduleResult(result ScheduleResult) ScheduleResult {
	result.Episodes = cloneScheduleEpisodes(result.Episodes)
	result.Popular = cloneCards(result.Popular)
	return result
}

func normalizeSeasons(seasons []Season) []Season {
	if seasons == nil {
		seasons = []Season{}
	}
	for i := range seasons {
		if seasons[i].Episodes == nil {
			seasons[i].Episodes = []Episode{}
		}
	}
	return seasons
}

func normalizePeople(people []Person) []Person {
	if people == nil {
		people = []Person{}
	}
	for i := range people {
		if people[i].KnownFor == nil {
			people[i].KnownFor = []string{}
		}
	}
	return people
}

type providerError struct {
	provider string
	err      error
}

func describeProviderErrors(errs []providerError) string {
	parts := make([]string, 0, len(errs))
	for _, item := range errs {
		parts = append(parts, item.provider+": "+item.err.Error())
	}
	return strings.Join(parts, "; ")
}

// Seasons returns season metadata for a media id. When season is 0 every
// season carries an empty episodes array; when season is 1..100 the matching
// season is populated with episodes. Providers are queried in parallel by
// prefix capability: the first non-empty result in provider order wins, and an
// unknown prefix yields an empty list (HTTP 200).
func (s *Service) Seasons(ctx context.Context, profileType, mediaID string, season int) ([]Season, error) {
	profileType, err := normalizeExtraProfile(profileType)
	if err != nil {
		return nil, err
	}
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" {
		return nil, invalidExtraParameter("укажите параметр media_id")
	}
	if len([]rune(mediaID)) > maxExtraMediaIDRunes {
		return nil, invalidExtraParameter("слишком длинный media_id")
	}
	if !isValidExtraMediaID(mediaID) {
		return nil, invalidExtraParameter("media_id содержит недопустимые символы")
	}
	if season < 0 || season > 100 {
		return nil, invalidExtraParameter("season должен быть числом от 1 до 100")
	}
	// Kids profile is fail-closed: season/episode metadata is not age-filtered
	// and the providers implementing it (TMDB/TVMaze/AniLibria) are not
	// kids-scoped, so no provider is queried and an empty list is returned.
	if profileType == ProfileKids {
		return []Season{}, nil
	}

	providers, version, namespace := s.snapshot()
	memKey := fmt.Sprintf("%s:v%d:seasons:%s:%s:%d", namespace, version, profileType, mediaID, season)
	if cached, ok := s.cache.Get(memKey); ok {
		if seasons, ok := cached.([]Season); ok {
			return cloneSeasons(normalizeSeasons(seasons)), nil
		}
	}
	var stored []Season
	if s.persistentJSON(ctx, memKey, &stored) {
		stored = normalizeSeasons(stored)
		s.cache.Set(memKey, stored, DynamicTTL)
		return cloneSeasons(stored), nil
	}

	type seasonsHandler struct {
		provider Provider
		impl     SeasonsProvider
	}
	handlers := make([]seasonsHandler, 0, len(providers))
	for _, provider := range providers {
		if impl, ok := provider.(SeasonsProvider); ok {
			handlers = append(handlers, seasonsHandler{provider: provider, impl: impl})
		}
	}
	if len(handlers) == 0 {
		return nil, ErrCapabilityUnavailable
	}

	groupCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	results := make([][]Season, len(handlers))
	errResults := make([]error, len(handlers))
	var group errgroup.Group
	for i, handler := range handlers {
		i, handler := i, handler
		group.Go(func() error {
			seasons, callErr := handler.impl.Seasons(groupCtx, mediaID, season)
			if callErr != nil {
				s.logger.Warn("provider seasons failed",
					zap.String("provider", handler.provider.ID()), zap.String("media_id", mediaID), zap.Error(callErr))
				errResults[i] = callErr
				return nil
			}
			results[i] = seasons
			return nil
		})
	}
	_ = group.Wait()

	var (
		chosen         []Season
		handled        bool
		providerErrors []providerError
	)
	for i, handler := range handlers {
		if errResults[i] != nil {
			providerErrors = append(providerErrors, providerError{provider: handler.provider.ID(), err: errResults[i]})
			continue
		}
		if results[i] == nil {
			// nil slice means the provider does not handle this media_id prefix.
			continue
		}
		handled = true
		if chosen == nil && len(results[i]) > 0 {
			chosen = results[i]
		}
	}
	if chosen == nil {
		if !handled && len(providerErrors) > 0 {
			return nil, fmt.Errorf("провайдеры метаданных не ответили: %s", describeProviderErrors(providerErrors))
		}
		chosen = []Season{}
	}
	chosen = normalizeSeasons(chosen)
	s.storeJSON(ctx, memKey, chosen, DynamicTTL)
	return cloneSeasons(chosen), nil
}

// Videos returns YouTube trailer/teaser/clip entries for a media id or by
// title+type lookup. The kids profile is fail-closed and returns an empty
// list without querying providers.
func (s *Service) Videos(ctx context.Context, profileType string, req VideoRequest) ([]Video, error) {
	profileType, err := normalizeExtraProfile(profileType)
	if err != nil {
		return nil, err
	}
	req.MediaID = strings.TrimSpace(req.MediaID)
	req.Title = strings.TrimSpace(req.Title)
	req.MediaType = strings.ToLower(strings.TrimSpace(req.MediaType))
	if len([]rune(req.MediaID)) > maxExtraMediaIDRunes {
		return nil, invalidExtraParameter("слишком длинный media_id")
	}
	if req.MediaID != "" && !isValidExtraMediaID(req.MediaID) {
		return nil, invalidExtraParameter("media_id содержит недопустимые символы")
	}
	if len([]rune(req.Title)) > maxExtraTitleRunes {
		return nil, invalidExtraParameter("слишком длинное название")
	}
	if req.MediaID == "" && req.Title == "" {
		return nil, invalidExtraParameter("укажите media_id или title")
	}
	if req.Year != 0 && (req.Year < 1800 || req.Year > 2200) {
		return nil, invalidExtraParameter("некорректный год")
	}
	if req.MediaType != "" && !knownExtraVideoMediaType(req.MediaType) {
		return nil, invalidExtraParameter("некорректный media_type")
	}
	// Kids profile is fail-closed: trailers are not age-verified and the
	// videos capability is backed by the non-kids TMDB client, so kids
	// clients get an empty list without any provider call.
	if profileType == ProfileKids {
		return []Video{}, nil
	}

	providers, version, namespace := s.snapshot()
	memKey := fmt.Sprintf("%s:v%d:videos:%s:%s:%s:%d:%s", namespace, version, profileType,
		req.MediaID, req.MediaType, req.Year, shortHash(strings.ToLower(req.Title)))
	if cached, ok := s.cache.Get(memKey); ok {
		if videos, ok := cached.([]Video); ok {
			return cloneVideos(videos), nil
		}
	}
	var stored []Video
	if s.persistentJSON(ctx, memKey, &stored) {
		if stored == nil {
			stored = []Video{}
		}
		s.cache.Set(memKey, stored, DynamicTTL)
		return cloneVideos(stored), nil
	}

	type videosHandler struct {
		provider Provider
		impl     VideosProvider
	}
	handlers := make([]videosHandler, 0, len(providers))
	for _, provider := range providers {
		if impl, ok := provider.(VideosProvider); ok {
			handlers = append(handlers, videosHandler{provider: provider, impl: impl})
		}
	}
	if len(handlers) == 0 {
		return nil, ErrCapabilityUnavailable
	}

	groupCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	results := make([][]Video, len(handlers))
	errResults := make([]error, len(handlers))
	var group errgroup.Group
	for i, handler := range handlers {
		i, handler := i, handler
		group.Go(func() error {
			videos, callErr := handler.impl.Videos(groupCtx, req)
			if callErr != nil {
				s.logger.Warn("provider videos failed",
					zap.String("provider", handler.provider.ID()), zap.String("media_id", req.MediaID), zap.Error(callErr))
				errResults[i] = callErr
				return nil
			}
			results[i] = videos
			return nil
		})
	}
	_ = group.Wait()

	var (
		chosen         []Video
		handled        bool
		providerErrors []providerError
	)
	for i, handler := range handlers {
		if errResults[i] != nil {
			providerErrors = append(providerErrors, providerError{provider: handler.provider.ID(), err: errResults[i]})
			continue
		}
		if results[i] == nil {
			continue
		}
		handled = true
		if chosen == nil && len(results[i]) > 0 {
			chosen = results[i]
		}
	}
	if chosen == nil {
		if !handled && len(providerErrors) > 0 {
			return nil, fmt.Errorf("провайдеры метаданных не ответили: %s", describeProviderErrors(providerErrors))
		}
		chosen = []Video{}
	}
	s.storeJSON(ctx, memKey, chosen, DynamicTTL)
	return cloneVideos(chosen), nil
}

type peopleHandler struct {
	provider Provider
	impl     PeopleProvider
}

func (s *Service) peopleHandlers(providers []Provider) []peopleHandler {
	handlers := make([]peopleHandler, 0, len(providers))
	for _, provider := range providers {
		if impl, ok := provider.(PeopleProvider); ok {
			handlers = append(handlers, peopleHandler{provider: provider, impl: impl})
		}
	}
	return handlers
}

// SearchPeople searches TMDB persons. The kids profile is fail-closed: people
// search is not kid-filtered by TMDB, so an empty list is returned without
// querying providers.
func (s *Service) SearchPeople(ctx context.Context, profileType, query string, limit int) ([]Person, error) {
	profileType, err := normalizeExtraProfile(profileType)
	if err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, invalidExtraParameter("укажите параметр q")
	}
	if len([]rune(query)) > 100 {
		return nil, invalidExtraParameter("слишком длинный запрос")
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 20 {
		limit = 20
	}

	providers, version, namespace := s.snapshot()
	memKey := fmt.Sprintf("%s:v%d:people-search:%s:%d:%s", namespace, version, profileType, limit,
		shortHash(strings.ToLower(query)))
	if cached, ok := s.cache.Get(memKey); ok {
		if people, ok := cached.([]Person); ok {
			return clonePeople(normalizePeople(people)), nil
		}
	}
	var stored []Person
	if s.persistentJSON(ctx, memKey, &stored) {
		stored = normalizePeople(stored)
		s.cache.Set(memKey, stored, DynamicTTL)
		return clonePeople(stored), nil
	}

	handlers := s.peopleHandlers(providers)
	if len(handlers) == 0 {
		return nil, ErrCapabilityUnavailable
	}
	if profileType == ProfileKids {
		empty := []Person{}
		s.storeJSON(ctx, memKey, empty, DynamicTTL)
		return []Person{}, nil
	}

	groupCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	results := make([][]Person, len(handlers))
	errResults := make([]error, len(handlers))
	var group errgroup.Group
	for i, handler := range handlers {
		i, handler := i, handler
		group.Go(func() error {
			people, callErr := handler.impl.SearchPeople(groupCtx, query, limit)
			if callErr != nil {
				s.logger.Warn("provider people search failed",
					zap.String("provider", handler.provider.ID()), zap.Error(callErr))
				errResults[i] = callErr
				return nil
			}
			results[i] = people
			return nil
		})
	}
	_ = group.Wait()

	var (
		chosen         []Person
		handled        bool
		providerErrors []providerError
	)
	for i, handler := range handlers {
		if errResults[i] != nil {
			providerErrors = append(providerErrors, providerError{provider: handler.provider.ID(), err: errResults[i]})
			continue
		}
		if results[i] == nil {
			continue
		}
		handled = true
		if chosen == nil && len(results[i]) > 0 {
			chosen = results[i]
		}
	}
	if !handled {
		if len(providerErrors) > 0 {
			return nil, fmt.Errorf("провайдеры метаданных не ответили: %s", describeProviderErrors(providerErrors))
		}
		return nil, ErrCapabilityUnavailable
	}
	if chosen == nil {
		chosen = []Person{}
	}
	chosen = normalizePeople(chosen)
	s.storeJSON(ctx, memKey, chosen, DynamicTTL)
	return clonePeople(chosen), nil
}

type personWorksCache struct {
	Person Person      `json:"person"`
	Items  []MediaCard `json:"items"`
}

// PersonWorks returns a person card and their filmography. The kids profile
// is fail-closed: a zero person and an empty items list are returned without
// querying providers.
func (s *Service) PersonWorks(ctx context.Context, profileType string, personID, limit int) (Person, []MediaCard, error) {
	profileType, err := normalizeExtraProfile(profileType)
	if err != nil {
		return Person{}, nil, err
	}
	if personID <= 0 || personID > 1_000_000_000 {
		return Person{}, nil, invalidExtraParameter("некорректный параметр id")
	}
	if limit <= 0 {
		limit = 12
	}
	if limit > 30 {
		limit = 30
	}

	providers, version, namespace := s.snapshot()
	memKey := fmt.Sprintf("%s:v%d:person-works:%s:%d:%d", namespace, version, profileType, personID, limit)
	if cached, ok := s.cache.Get(memKey); ok {
		if cachedWorks, ok := cached.(personWorksCache); ok {
			person := cachedWorks.Person
			person.KnownFor = append([]string{}, person.KnownFor...)
			return person, cloneCards(cachedWorks.Items), nil
		}
	}
	var stored personWorksCache
	if s.persistentJSON(ctx, memKey, &stored) {
		stored.Person.KnownFor = append([]string{}, stored.Person.KnownFor...)
		if stored.Items == nil {
			stored.Items = []MediaCard{}
		}
		s.cache.Set(memKey, stored, DynamicTTL)
		return stored.Person, cloneCards(stored.Items), nil
	}

	handlers := s.peopleHandlers(providers)
	if len(handlers) == 0 {
		return Person{}, nil, ErrCapabilityUnavailable
	}
	if profileType == ProfileKids {
		works := personWorksCache{Person: Person{KnownFor: []string{}}, Items: []MediaCard{}}
		s.storeJSON(ctx, memKey, works, DynamicTTL)
		return works.Person, cloneCards(works.Items), nil
	}

	groupCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	type worksResult struct {
		person Person
		items  []MediaCard
	}
	results := make([]worksResult, len(handlers))
	errResults := make([]error, len(handlers))
	var group errgroup.Group
	for i, handler := range handlers {
		i, handler := i, handler
		group.Go(func() error {
			person, items, callErr := handler.impl.PersonWorks(groupCtx, personID, limit)
			if callErr != nil {
				s.logger.Warn("provider person works failed",
					zap.String("provider", handler.provider.ID()), zap.Error(callErr))
				errResults[i] = callErr
				return nil
			}
			results[i] = worksResult{person: person, items: items}
			return nil
		})
	}
	_ = group.Wait()

	var (
		chosen         *worksResult
		handled        bool
		providerErrors []providerError
	)
	for i, handler := range handlers {
		if errResults[i] != nil {
			providerErrors = append(providerErrors, providerError{provider: handler.provider.ID(), err: errResults[i]})
			continue
		}
		if results[i].person.ID <= 0 && results[i].items == nil {
			continue
		}
		handled = true
		if chosen == nil && (results[i].person.ID > 0 || len(results[i].items) > 0) {
			result := results[i]
			chosen = &result
		}
	}
	if !handled {
		if len(providerErrors) > 0 {
			return Person{}, nil, fmt.Errorf("провайдеры метаданных не ответили: %s", describeProviderErrors(providerErrors))
		}
		return Person{}, nil, ErrCapabilityUnavailable
	}
	if chosen == nil {
		empty := worksResult{person: Person{KnownFor: []string{}}, items: []MediaCard{}}
		chosen = &empty
	}
	items := chosen.items
	if items == nil {
		items = []MediaCard{}
	}
	person := chosen.person
	if person.KnownFor == nil {
		person.KnownFor = []string{}
	}
	if len(items) > 0 {
		items = s.finalize(ctx, items, profileType)
	}
	if len(items) > limit {
		items = items[:limit]
	}
	if items == nil {
		items = []MediaCard{}
	}
	works := personWorksCache{Person: person, Items: items}
	s.storeJSON(ctx, memKey, works, DynamicTTL)
	return person, cloneCards(items), nil
}

func scheduleShowsKey(shows []ScheduleShow) string {
	var builder strings.Builder
	for _, show := range shows {
		builder.WriteString(strings.ToLower(strings.TrimSpace(show.Title)))
		builder.WriteByte('|')
		fmt.Fprintf(&builder, "%d|%s\n", show.Year, strings.ToLower(strings.TrimSpace(show.MediaID)))
	}
	return shortHash(builder.String())
}

func normalizeScheduleEpisodes(episodes []ScheduleEpisode) []ScheduleEpisode {
	if episodes == nil {
		return []ScheduleEpisode{}
	}
	seen := make(map[string]bool, len(episodes))
	deduped := make([]ScheduleEpisode, 0, len(episodes))
	for _, episode := range episodes {
		showKey := strings.TrimSpace(episode.MediaID)
		if showKey == "" {
			showKey = strings.ToLower(strings.TrimSpace(episode.ShowTitle))
		}
		key := fmt.Sprintf("%s|%d|%d", showKey, episode.Season, episode.Episode)
		if episode.Episode <= 0 {
			key += "|" + strings.ToLower(strings.TrimSpace(episode.Name))
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, episode)
	}
	sort.SliceStable(deduped, func(i, j int) bool {
		if deduped[i].Airdate != deduped[j].Airdate {
			return deduped[i].Airdate < deduped[j].Airdate
		}
		ai, aj := deduped[i].Airtime, deduped[j].Airtime
		if ai != aj {
			if ai == "" {
				return false
			}
			if aj == "" {
				return true
			}
			return ai < aj
		}
		if deduped[i].ShowTitle != deduped[j].ShowTitle {
			return deduped[i].ShowTitle < deduped[j].ShowTitle
		}
		if deduped[i].Season != deduped[j].Season {
			return deduped[i].Season < deduped[j].Season
		}
		return deduped[i].Episode < deduped[j].Episode
	})
	if len(deduped) > maxScheduleEpisodes {
		deduped = deduped[:maxScheduleEpisodes]
	}
	return deduped
}

// Schedule returns TV episodes airing in [from-1 day, from+days-1] plus a
// popular TV shelf. The kids profile is fail-closed: episodes and popular are
// always empty because TVMaze/TMDB airing data is not kid-rated.
func (s *Service) Schedule(ctx context.Context, profileType string, shows []ScheduleShow, from time.Time, days int) (ScheduleResult, error) {
	profileType, err := normalizeExtraProfile(profileType)
	if err != nil {
		return ScheduleResult{}, err
	}
	if days == 0 {
		days = defaultScheduleDays
	}
	if days < 1 || days > maxScheduleDays {
		return ScheduleResult{}, invalidExtraParameter("days должен быть числом от 1 до 14")
	}
	if len(shows) > maxScheduleShows {
		return ScheduleResult{}, invalidExtraParameter("слишком много сериалов: максимум 30")
	}
	normalized := make([]ScheduleShow, 0, len(shows))
	for _, show := range shows {
		show.Title = strings.TrimSpace(show.Title)
		show.MediaID = strings.TrimSpace(show.MediaID)
		if show.Title == "" && show.MediaID == "" {
			return ScheduleResult{}, invalidExtraParameter("каждый сериал должен содержать title или media_id")
		}
		if len([]rune(show.Title)) > maxExtraTitleRunes {
			return ScheduleResult{}, invalidExtraParameter("слишком длинное название сериала")
		}
		if show.MediaID != "" {
			if len([]rune(show.MediaID)) > maxExtraMediaIDRunes {
				return ScheduleResult{}, invalidExtraParameter("слишком длинный media_id")
			}
			if !isValidExtraMediaID(show.MediaID) {
				return ScheduleResult{}, invalidExtraParameter("media_id содержит недопустимые символы")
			}
		}
		if show.Year != 0 && (show.Year < 1800 || show.Year > 2200) {
			return ScheduleResult{}, invalidExtraParameter("некорректный год")
		}
		normalized = append(normalized, show)
	}
	if from.IsZero() {
		from = time.Now().UTC()
	}
	utcFrom := from.UTC()
	fromDate := time.Date(utcFrom.Year(), utcFrom.Month(), utcFrom.Day(), 0, 0, 0, 0, time.UTC)
	dateString := fromDate.Format("2006-01-02")

	providers, version, namespace := s.snapshot()
	hasSchedule := false
	type scheduleHandler struct {
		provider Provider
		impl     ScheduleProvider
	}
	type airingHandler struct {
		provider Provider
		impl     AiringProvider
	}
	var scheduleHandlers []scheduleHandler
	var airingHandlers []airingHandler
	for _, provider := range providers {
		if impl, ok := provider.(ScheduleProvider); ok {
			hasSchedule = true
			scheduleHandlers = append(scheduleHandlers, scheduleHandler{provider: provider, impl: impl})
		}
		if impl, ok := provider.(AiringProvider); ok {
			airingHandlers = append(airingHandlers, airingHandler{provider: provider, impl: impl})
		}
	}
	if len(normalized) > 0 && !hasSchedule {
		return ScheduleResult{}, ErrCapabilityUnavailable
	}

	memKey := fmt.Sprintf("%s:v%d:schedule:%s:%s:%d:%s", namespace, version, profileType, dateString, days,
		scheduleShowsKey(normalized))
	if cached, ok := s.cache.Get(memKey); ok {
		if result, ok := cached.(ScheduleResult); ok {
			return cloneScheduleResult(result), nil
		}
	}
	var stored ScheduleResult
	if s.persistentJSON(ctx, memKey, &stored) {
		if stored.Episodes == nil {
			stored.Episodes = []ScheduleEpisode{}
		}
		if stored.Popular == nil {
			stored.Popular = []MediaCard{}
		}
		s.cache.Set(memKey, stored, DynamicTTL)
		return cloneScheduleResult(stored), nil
	}

	if profileType == ProfileKids {
		result := ScheduleResult{
			From:     dateString,
			Days:     days,
			Episodes: []ScheduleEpisode{},
			Popular:  []MediaCard{},
		}
		s.storeJSON(ctx, memKey, result, DynamicTTL)
		return cloneScheduleResult(result), nil
	}

	windowFrom := fromDate.AddDate(0, 0, -1)
	windowTo := fromDate.AddDate(0, 0, days-1)

	groupCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	type scheduleOutcome struct {
		episodes []ScheduleEpisode
		err      error
	}
	scheduleResults := make([]scheduleOutcome, len(scheduleHandlers))
	airingResults := make([][]MediaCard, len(airingHandlers))
	airingErrors := make([]error, len(airingHandlers))
	var group errgroup.Group
	if len(normalized) > 0 {
		for i, handler := range scheduleHandlers {
			i, handler := i, handler
			group.Go(func() error {
				episodes, callErr := handler.impl.ScheduleEpisodes(groupCtx, normalized, windowFrom, windowTo)
				scheduleResults[i] = scheduleOutcome{episodes: episodes, err: callErr}
				return nil
			})
		}
	}
	for i, handler := range airingHandlers {
		i, handler := i, handler
		group.Go(func() error {
			cards, callErr := handler.impl.AiringToday(groupCtx)
			if callErr != nil {
				s.logger.Warn("provider airing failed", zap.String("provider", handler.provider.ID()), zap.Error(callErr))
				airingErrors[i] = callErr
				return nil
			}
			airingResults[i] = cards
			return nil
		})
	}
	_ = group.Wait()

	var (
		episodes         []ScheduleEpisode
		handledSchedule  bool
		scheduleFailures []providerError
	)
	if len(normalized) > 0 {
		for i, handler := range scheduleHandlers {
			if scheduleResults[i].err != nil {
				s.logger.Warn("provider schedule failed",
					zap.String("provider", handler.provider.ID()), zap.Error(scheduleResults[i].err))
				scheduleFailures = append(scheduleFailures, providerError{provider: handler.provider.ID(), err: scheduleResults[i].err})
				continue
			}
			if scheduleResults[i].episodes == nil {
				continue
			}
			handledSchedule = true
			episodes = append(episodes, scheduleResults[i].episodes...)
		}
		if !handledSchedule && len(scheduleFailures) > 0 {
			return ScheduleResult{}, fmt.Errorf("провайдеры расписания не ответили: %s", describeProviderErrors(scheduleFailures))
		}
	}
	episodes = normalizeScheduleEpisodes(episodes)

	var popularCards []MediaCard
	for i := range airingHandlers {
		if airingErrors[i] != nil {
			continue
		}
		popularCards = append(popularCards, airingResults[i]...)
	}
	popular := []MediaCard{}
	if len(popularCards) > 0 {
		popular = s.finalize(ctx, popularCards, ProfileStandard)
		if len(popular) > maxPopularCards {
			popular = popular[:maxPopularCards]
		}
		if popular == nil {
			popular = []MediaCard{}
		}
	}

	result := ScheduleResult{
		From:     dateString,
		Days:     days,
		Episodes: episodes,
		Popular:  popular,
	}
	s.storeJSON(ctx, memKey, result, DynamicTTL)
	return cloneScheduleResult(result), nil
}
