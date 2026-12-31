package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

const (
	personProfileBase = "https://image.tmdb.org/t/p/w185"
	stillImageBase    = "https://image.tmdb.org/t/p/w300"
	fallbackLanguage  = "en-US"
	maxExtraVideos    = 8
)

var (
	_ catalog.SeasonsProvider = (*Client)(nil)
	_ catalog.VideosProvider  = (*Client)(nil)
	_ catalog.PeopleProvider  = (*Client)(nil)
	_ catalog.AiringProvider  = (*Client)(nil)
)

// withLanguage returns a shallow copy of the client with an overridden
// language so fallback requests (en-US) reuse the same transport and key
// without mutating the shared client.
func (c *Client) withLanguage(language string) *Client {
	copied := *c
	if strings.TrimSpace(language) != "" {
		copied.language = strings.TrimSpace(language)
	}
	return &copied
}

type tvSeason struct {
	SeasonNumber int         `json:"season_number"`
	Name         string      `json:"name"`
	Overview     string      `json:"overview"`
	AirDate      string      `json:"air_date"`
	EpisodeCount int         `json:"episode_count"`
	PosterPath   string      `json:"poster_path"`
	Episodes     []tvEpisode `json:"episodes"`
}

type tvEpisode struct {
	SeasonNumber  int     `json:"season_number"`
	EpisodeNumber int     `json:"episode_number"`
	Name          string  `json:"name"`
	Overview      string  `json:"overview"`
	AirDate       string  `json:"air_date"`
	StillPath     string  `json:"still_path"`
	Runtime       int     `json:"runtime"`
	VoteAverage   float64 `json:"vote_average"`
}

type tvDetails struct {
	ID      int        `json:"id"`
	Name    string     `json:"name"`
	Seasons []tvSeason `json:"seasons"`
}

// Seasons implements catalog.SeasonsProvider for TMDB TV ids (`tmdb:<num>`).
// Other prefixes return (nil, nil) so the catalog service can try the matching
// provider; malformed numeric ids are treated as handled-but-empty.
func (c *Client) Seasons(ctx context.Context, mediaID string, season int) ([]catalog.Season, error) {
	if c.id != "tmdb" {
		return nil, nil
	}
	if !strings.HasPrefix(mediaID, "tmdb:") {
		return nil, nil
	}
	rawID := strings.TrimPrefix(mediaID, "tmdb:")
	showID, err := strconv.Atoi(rawID)
	if err != nil || showID <= 0 || strconv.Itoa(showID) != rawID {
		return []catalog.Season{}, nil
	}
	if season < 0 || season > 100 {
		return nil, fmt.Errorf("TMDB: некорректный номер сезона")
	}

	details, seasonDetail, err := c.fetchTVSeasons(ctx, showID, season, c.language)
	if err != nil {
		return nil, err
	}
	seasons := buildSeasons(details, seasonDetail, season)
	if seasonsNeedFallback(seasons) && !strings.EqualFold(c.language, fallbackLanguage) {
		enDetails, enSeasonDetail, enErr := c.fetchTVSeasons(ctx, showID, season, fallbackLanguage)
		if enErr == nil {
			mergeSeasonFallback(seasons, buildSeasons(enDetails, enSeasonDetail, season))
		}
	}
	return ensureSeasonEpisodes(seasons), nil
}

func (c *Client) fetchTVSeasons(ctx context.Context, showID, season int, language string) (tvDetails, *tvSeason, error) {
	client := c.withLanguage(language)
	var (
		details      tvDetails
		seasonDetail *tvSeason
		group        errgroup.Group
	)
	group.Go(func() error {
		return client.getJSON(ctx, fmt.Sprintf("/tv/%d", showID), nil, &details)
	})
	if season > 0 {
		group.Go(func() error {
			var payload tvSeason
			if err := client.getJSON(ctx, fmt.Sprintf("/tv/%d/season/%d", showID, season), nil, &payload); err != nil {
				return err
			}
			seasonDetail = &payload
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return tvDetails{}, nil, err
	}
	return details, seasonDetail, nil
}

func buildSeasons(details tvDetails, seasonDetail *tvSeason, requested int) []catalog.Season {
	seasons := make([]catalog.Season, 0, len(details.Seasons))
	index := make(map[int]int, len(details.Seasons))
	for _, item := range details.Seasons {
		if item.SeasonNumber < 0 {
			continue
		}
		seasons = append(seasons, catalog.Season{
			SeasonNumber: item.SeasonNumber,
			Name:         strings.TrimSpace(item.Name),
			EpisodeCount: item.EpisodeCount,
			AirDate:      strings.TrimSpace(item.AirDate),
			PosterURL:    imageURL(defaultImageBase, item.PosterPath),
			Episodes:     []catalog.Episode{},
		})
		index[item.SeasonNumber] = len(seasons) - 1
	}
	if requested > 0 && seasonDetail != nil {
		if seasonDetail.SeasonNumber == 0 {
			seasonDetail.SeasonNumber = requested
		}
		mapped := mapSeasonDetail(*seasonDetail)
		if pos, ok := index[requested]; ok {
			current := &seasons[pos]
			if current.Name == "" {
				current.Name = mapped.Name
			}
			if current.AirDate == "" {
				current.AirDate = mapped.AirDate
			}
			if current.PosterURL == "" {
				current.PosterURL = mapped.PosterURL
			}
			current.EpisodeCount = len(mapped.Episodes)
			current.Episodes = mapped.Episodes
		} else if mapped.SeasonNumber > 0 {
			seasons = append(seasons, mapped)
		}
	}
	return seasons
}

func mapSeasonDetail(detail tvSeason) catalog.Season {
	episodes := make([]catalog.Episode, 0, len(detail.Episodes))
	for _, ep := range detail.Episodes {
		seasonNumber := ep.SeasonNumber
		if seasonNumber == 0 {
			seasonNumber = detail.SeasonNumber
		}
		episodes = append(episodes, catalog.Episode{
			SeasonNumber:  seasonNumber,
			EpisodeNumber: ep.EpisodeNumber,
			Name:          strings.TrimSpace(ep.Name),
			Overview:      strings.TrimSpace(ep.Overview),
			AirDate:       strings.TrimSpace(ep.AirDate),
			StillURL:      imageURL(stillImageBase, ep.StillPath),
			Runtime:       ep.Runtime,
			Rating:        ep.VoteAverage,
		})
	}
	sort.SliceStable(episodes, func(i, j int) bool {
		if episodes[i].SeasonNumber != episodes[j].SeasonNumber {
			return episodes[i].SeasonNumber < episodes[j].SeasonNumber
		}
		return episodes[i].EpisodeNumber < episodes[j].EpisodeNumber
	})
	return catalog.Season{
		SeasonNumber: detail.SeasonNumber,
		Name:         strings.TrimSpace(detail.Name),
		EpisodeCount: len(episodes),
		AirDate:      strings.TrimSpace(detail.AirDate),
		PosterURL:    imageURL(defaultImageBase, detail.PosterPath),
		Episodes:     episodes,
	}
}

func seasonsNeedFallback(seasons []catalog.Season) bool {
	for _, season := range seasons {
		if strings.TrimSpace(season.Name) == "" {
			return true
		}
		for _, episode := range season.Episodes {
			if strings.TrimSpace(episode.Name) == "" || strings.TrimSpace(episode.Overview) == "" {
				return true
			}
		}
	}
	return false
}

func mergeSeasonFallback(seasons []catalog.Season, fallback []catalog.Season) {
	fallbackIndex := make(map[int]int, len(fallback))
	for i, season := range fallback {
		fallbackIndex[season.SeasonNumber] = i
	}
	for i := range seasons {
		pos, ok := fallbackIndex[seasons[i].SeasonNumber]
		if !ok {
			continue
		}
		fb := fallback[pos]
		if strings.TrimSpace(seasons[i].Name) == "" {
			seasons[i].Name = fb.Name
		}
		if strings.TrimSpace(seasons[i].AirDate) == "" {
			seasons[i].AirDate = fb.AirDate
		}
		if strings.TrimSpace(seasons[i].PosterURL) == "" {
			seasons[i].PosterURL = fb.PosterURL
		}
		if seasons[i].EpisodeCount == 0 {
			seasons[i].EpisodeCount = fb.EpisodeCount
		}
		fbEpisodes := make(map[int]catalog.Episode, len(fb.Episodes))
		for _, episode := range fb.Episodes {
			fbEpisodes[episode.EpisodeNumber] = episode
		}
		for j := range seasons[i].Episodes {
			episode := &seasons[i].Episodes[j]
			fbEpisode, ok := fbEpisodes[episode.EpisodeNumber]
			if !ok {
				continue
			}
			if strings.TrimSpace(episode.Name) == "" {
				episode.Name = fbEpisode.Name
			}
			if strings.TrimSpace(episode.Overview) == "" {
				episode.Overview = fbEpisode.Overview
			}
			if strings.TrimSpace(episode.StillURL) == "" {
				episode.StillURL = fbEpisode.StillURL
			}
		}
	}
}

func ensureSeasonEpisodes(seasons []catalog.Season) []catalog.Season {
	if seasons == nil {
		seasons = []catalog.Season{}
	}
	for i := range seasons {
		if seasons[i].Episodes == nil {
			seasons[i].Episodes = []catalog.Episode{}
		}
	}
	return seasons
}

type tmdbVideo struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Site        string `json:"site"`
	Type        string `json:"type"`
	Official    bool   `json:"official"`
	ISO639      string `json:"iso_639_1"`
	Language    string `json:"language"`
	PublishedAt string `json:"published_at"`
}

type tmdbVideosResponse struct {
	Results []tmdbVideo `json:"results"`
}

// videoTMDBType maps catalog media types to TMDB endpoint families.
func videoTMDBType(mediaType string) string {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "series", "dorama", "anime", "ai_series":
		return "tv"
	default:
		return "movie"
	}
}

func isoDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if idx := strings.IndexByte(raw, 'T'); idx > 0 {
		return raw[:idx]
	}
	return raw
}

func videoTypeRank(videoType string) int {
	switch strings.ToLower(strings.TrimSpace(videoType)) {
	case "trailer":
		return 0
	case "teaser":
		return 1
	case "clip":
		return 2
	case "featurette":
		return 3
	default:
		return 4
	}
}

func sortVideos(videos []catalog.Video) {
	sort.SliceStable(videos, func(i, j int) bool {
		ri, rj := videoTypeRank(videos[i].Type), videoTypeRank(videos[j].Type)
		if ri != rj {
			return ri < rj
		}
		if videos[i].Official != videos[j].Official {
			return videos[i].Official
		}
		li := strings.HasPrefix(strings.ToLower(videos[i].Language), "ru")
		lj := strings.HasPrefix(strings.ToLower(videos[j].Language), "ru")
		if li != lj {
			return li
		}
		if videos[i].PublishedAt != videos[j].PublishedAt {
			return videos[i].PublishedAt > videos[j].PublishedAt
		}
		return false
	})
}

// Videos implements catalog.VideosProvider: YouTube trailers/teasers/clips for
// a `tmdb:<id>` media id or via TMDB title search (title + media_type).
// Language falls back to en-US when the primary language yields no YouTube
// videos.
func (c *Client) Videos(ctx context.Context, req catalog.VideoRequest) ([]catalog.Video, error) {
	if c.id != "tmdb" {
		return nil, nil
	}
	mediaID := strings.TrimSpace(req.MediaID)
	mediaType := strings.ToLower(strings.TrimSpace(req.MediaType))
	title := strings.TrimSpace(req.Title)
	var (
		tmdbID   int
		tmdbType string
		handled  bool
	)
	if strings.HasPrefix(mediaID, "tmdb:") {
		rawID := strings.TrimPrefix(mediaID, "tmdb:")
		parsed, err := strconv.Atoi(rawID)
		if err != nil || parsed <= 0 || strconv.Itoa(parsed) != rawID {
			return []catalog.Video{}, nil
		}
		tmdbID = parsed
		tmdbType = videoTMDBType(mediaType)
		handled = true
	} else if title != "" && mediaType != "" {
		id, resolvedType, err := c.searchVideoSource(ctx, title, req.Year, mediaType)
		if err != nil {
			return nil, err
		}
		if id <= 0 {
			return []catalog.Video{}, nil
		}
		tmdbID, tmdbType = id, resolvedType
		handled = true
	}
	if !handled {
		// Not a TMDB media id and no title/media_type lookup was requested:
		// report "not handled" (nil) so other providers and their errors are
		// not masked.
		return nil, nil
	}
	videos, err := c.fetchYouTubeVideos(ctx, tmdbType, tmdbID, c.language)
	if err != nil {
		return nil, err
	}
	if len(videos) == 0 && !strings.EqualFold(c.language, fallbackLanguage) {
		if fallback, fallbackErr := c.fetchYouTubeVideos(ctx, tmdbType, tmdbID, fallbackLanguage); fallbackErr == nil {
			videos = fallback
		}
	}
	if videos == nil {
		videos = []catalog.Video{}
	}
	return videos, nil
}

func (c *Client) searchVideoSource(ctx context.Context, title string, year int, mediaType string) (int, string, error) {
	tmdbType := videoTMDBType(mediaType)
	endpoint := "/search/movie"
	if tmdbType == "tv" {
		endpoint = "/search/tv"
	}
	params := url.Values{}
	params.Set("query", title)
	params.Set("page", "1")
	if year > 0 {
		if tmdbType == "tv" {
			params.Set("first_air_date_year", strconv.Itoa(year))
		} else {
			params.Set("year", strconv.Itoa(year))
		}
	}
	var payload tmdbResponse
	if err := c.getJSON(ctx, endpoint, params, &payload); err != nil {
		return 0, "", err
	}
	for _, item := range payload.Results {
		if item.Adult || item.ID <= 0 {
			continue
		}
		return item.ID, tmdbType, nil
	}
	return 0, tmdbType, nil
}

func (c *Client) fetchYouTubeVideos(ctx context.Context, tmdbType string, id int, language string) ([]catalog.Video, error) {
	var payload tmdbVideosResponse
	endpoint := fmt.Sprintf("/%s/%d/videos", tmdbType, id)
	if err := c.withLanguage(language).getJSON(ctx, endpoint, nil, &payload); err != nil {
		return nil, err
	}
	videos := make([]catalog.Video, 0, len(payload.Results))
	for _, item := range payload.Results {
		if !strings.EqualFold(strings.TrimSpace(item.Site), "YouTube") {
			continue
		}
		key := strings.TrimSpace(item.Key)
		if key == "" {
			continue
		}
		languageCode := strings.TrimSpace(item.ISO639)
		if languageCode == "" {
			languageCode = strings.TrimSpace(item.Language)
		}
		videos = append(videos, catalog.Video{
			Key:         key,
			Name:        strings.TrimSpace(item.Name),
			Site:        "YouTube",
			Type:        strings.TrimSpace(item.Type),
			Official:    item.Official,
			Language:    languageCode,
			PublishedAt: isoDate(item.PublishedAt),
		})
	}
	sortVideos(videos)
	if len(videos) > maxExtraVideos {
		videos = videos[:maxExtraVideos]
	}
	return videos, nil
}

type personSearchResponse struct {
	Results []personSearchItem `json:"results"`
}

type personSearchItem struct {
	ID                 int        `json:"id"`
	Name               string     `json:"name"`
	ProfilePath        string     `json:"profile_path"`
	KnownForDepartment string     `json:"known_for_department"`
	Adult              bool       `json:"adult"`
	KnownFor           []tmdbItem `json:"known_for"`
}

type personDetailsPayload struct {
	ID                 int    `json:"id"`
	Name               string `json:"name"`
	ProfilePath        string `json:"profile_path"`
	KnownForDepartment string `json:"known_for_department"`
}

type creditItem struct {
	tmdbItem
	Popularity float64 `json:"popularity"`
	VoteCount  int     `json:"vote_count"`
}

type creditsPayload struct {
	Cast []creditItem `json:"cast"`
	Crew []creditItem `json:"crew"`
}

// SearchPeople implements catalog.PeopleProvider via /search/person. The
// primary tmdb client handles the capability; tmdb_asia/tmdb_kids skip it.
func (c *Client) SearchPeople(ctx context.Context, query string, limit int) ([]catalog.Person, error) {
	if c.id != "tmdb" {
		return nil, nil
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("TMDB: пустой поисковый запрос")
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 20 {
		limit = 20
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("page", "1")
	var payload personSearchResponse
	if err := c.getJSON(ctx, "/search/person", params, &payload); err != nil {
		return nil, err
	}
	people := make([]catalog.Person, 0, limit)
	for _, item := range payload.Results {
		if len(people) >= limit {
			break
		}
		if item.Adult || item.ID <= 0 {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		knownFor := make([]string, 0, len(item.KnownFor))
		seen := make(map[string]bool, len(item.KnownFor))
		for _, credit := range item.KnownFor {
			title := firstNonEmpty(strings.TrimSpace(credit.Title), strings.TrimSpace(credit.Name))
			if title == "" || seen[title] {
				continue
			}
			seen[title] = true
			knownFor = append(knownFor, title)
		}
		people = append(people, catalog.Person{
			ID:                 item.ID,
			Name:               name,
			ProfileURL:         imageURL(personProfileBase, item.ProfilePath),
			KnownForDepartment: strings.TrimSpace(item.KnownForDepartment),
			KnownFor:           knownFor,
		})
	}
	return people, nil
}

// PersonWorks implements catalog.PeopleProvider via /person/{id} and
// /person/{id}/combined_credits. Credits are mapped with the same toCard
// helper as search results, deduplicated, restricted to movie/tv and sorted by
// popularity then vote_count descending.
func (c *Client) PersonWorks(ctx context.Context, personID, limit int) (catalog.Person, []catalog.MediaCard, error) {
	if c.id != "tmdb" {
		return catalog.Person{}, nil, nil
	}
	if personID <= 0 {
		return catalog.Person{}, nil, fmt.Errorf("TMDB: некорректный id персоны")
	}
	if limit <= 0 {
		limit = 12
	}
	if limit > 30 {
		limit = 30
	}
	var (
		personPayload personDetailsPayload
		credits       creditsPayload
		group         errgroup.Group
	)
	group.Go(func() error {
		return c.getJSON(ctx, fmt.Sprintf("/person/%d", personID), nil, &personPayload)
	})
	group.Go(func() error {
		return c.getJSON(ctx, fmt.Sprintf("/person/%d/combined_credits", personID), nil, &credits)
	})
	if err := group.Wait(); err != nil {
		return catalog.Person{}, nil, err
	}
	if personPayload.ID <= 0 {
		personPayload.ID = personID
	}
	type rankedCard struct {
		card       catalog.MediaCard
		popularity float64
		votes      int
	}
	entries := make([]rankedCard, 0, len(credits.Cast)+len(credits.Crew))
	seen := make(map[string]bool, len(credits.Cast)+len(credits.Crew))
	add := func(item creditItem) {
		if item.Adult || item.ID <= 0 {
			return
		}
		if item.MediaType != "movie" && item.MediaType != "tv" {
			return
		}
		if strings.TrimSpace(item.Title) == "" && strings.TrimSpace(item.Name) == "" {
			return
		}
		card := toCard(item.tmdbItem)
		if card.ID == "" || seen[card.ID] {
			return
		}
		seen[card.ID] = true
		entries = append(entries, rankedCard{card: card, popularity: item.Popularity, votes: item.VoteCount})
	}
	for _, item := range credits.Cast {
		add(item)
	}
	for _, item := range credits.Crew {
		add(item)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].popularity != entries[j].popularity {
			return entries[i].popularity > entries[j].popularity
		}
		if entries[i].votes != entries[j].votes {
			return entries[i].votes > entries[j].votes
		}
		if entries[i].card.RatingTMDB != entries[j].card.RatingTMDB {
			return entries[i].card.RatingTMDB > entries[j].card.RatingTMDB
		}
		return entries[i].card.Title < entries[j].card.Title
	})
	knownFor := make([]string, 0, 3)
	for _, entry := range entries {
		if len(knownFor) >= 3 {
			break
		}
		if title := strings.TrimSpace(entry.card.Title); title != "" {
			knownFor = append(knownFor, title)
		}
	}
	person := catalog.Person{
		ID:                 personPayload.ID,
		Name:               strings.TrimSpace(personPayload.Name),
		ProfileURL:         imageURL(personProfileBase, personPayload.ProfilePath),
		KnownForDepartment: strings.TrimSpace(personPayload.KnownForDepartment),
		KnownFor:           knownFor,
	}
	if len(entries) > limit {
		entries = entries[:limit]
	}
	items := make([]catalog.MediaCard, 0, len(entries))
	for _, entry := range entries {
		items = append(items, entry.card)
	}
	return person, items, nil
}

// AiringToday implements catalog.AiringProvider via /tv/airing_today and
// /tv/on_the_air. Only the primary tmdb client handles the capability.
func (c *Client) AiringToday(ctx context.Context) ([]catalog.MediaCard, error) {
	if c.id != "tmdb" {
		return nil, nil
	}
	endpoints := []string{"/tv/airing_today", "/tv/on_the_air"}
	results := make([][]catalog.MediaCard, len(endpoints))
	errs := make([]error, len(endpoints))
	var group errgroup.Group
	for i, endpoint := range endpoints {
		i, endpoint := i, endpoint
		group.Go(func() error {
			items, err := c.fetch(ctx, endpoint, url.Values{}, "tv")
			if err != nil {
				errs[i] = err
				return nil
			}
			cards := make([]catalog.MediaCard, 0, len(items))
			for _, item := range items {
				if item.Adult {
					continue
				}
				cards = append(cards, toCard(item))
			}
			results[i] = cards
			return nil
		})
	}
	_ = group.Wait()
	seen := make(map[string]bool)
	merged := make([]catalog.MediaCard, 0)
	anyOK := false
	var errMessages []string
	for i := range endpoints {
		if errs[i] != nil {
			errMessages = append(errMessages, errs[i].Error())
			continue
		}
		if results[i] == nil {
			continue
		}
		anyOK = true
		for _, card := range results[i] {
			if seen[card.ID] {
				continue
			}
			seen[card.ID] = true
			merged = append(merged, card)
		}
	}
	if !anyOK && len(errMessages) > 0 {
		return nil, fmt.Errorf("TMDB: %s", strings.Join(errMessages, "; "))
	}
	return merged, nil
}
