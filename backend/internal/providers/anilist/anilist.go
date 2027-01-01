// Package anilist implements the AniList GraphQL public metadata provider for
// the anime/dorama catalog segment. AniList requires no API key; requests are
// POSTed as GraphQL queries and adult titles are excluded and filtered out.
package anilist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

var htmlTagPattern = regexp.MustCompile(`(?s)<[^>]*>`)

// cleanDescription strips HTML markup/entities from AniList descriptions.
func cleanDescription(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	stripped := htmlTagPattern.ReplaceAllString(raw, " ")
	return strings.Join(strings.Fields(html.UnescapeString(stripped)), " ")
}

func cleanGenres(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

const (
	providerID        = "anilist"
	defaultCategory   = "doramas"
	defaultMediaType  = "dorama"
	defaultShelfTitle = "Аниме"
	defaultLimit      = 20
	maxLimit          = 50
	homeLimit         = 20
	userAgent         = "OmniCinema-Hub/1.0"
	// maxBodyBytes bounds the GraphQL response body (4 MiB).
	maxBodyBytes = 4 << 20

	// Schedule capability tuning: AniList caps Page.perPage at 50, so media
	// ids are queried in batches of at most 50 and each batch is paginated
	// while pageInfo.hasNextPage stays true (bounded by scheduleMaxPages).
	schedulePerPage     = 50
	scheduleIDBatchSize = 50
	scheduleSearchLimit = 3
	scheduleConcurrency = 4
	// scheduleMaxTitleLookups bounds how many AniList title searches one
	// schedule request may perform (AniList has a strict rate limit).
	scheduleMaxTitleLookups = 12
	scheduleMaxPages        = 10
	scheduleMaxEpisodes     = 200
	scheduleNetworkLabel    = "AniList"
	scheduleDateLayout      = "2006-01-02"
	scheduleTimeLayout      = "15:04"

	mediaSelection      = `id idMal title { romaji english native } seasonYear averageScore episodes format status coverImage { large } siteUrl isAdult description genres`
	searchQuery         = `query ($search: String, $perPage: Int) { Page(page: 1, perPage: $perPage) { media(search: $search, type: ANIME, isAdult: false) { ` + mediaSelection + ` } } }`
	homeQuery           = `query ($perPage: Int) { Page(page: 1, perPage: $perPage) { media(type: ANIME, isAdult: false, sort: [POPULARITY_DESC]) { ` + mediaSelection + ` } } }`
	airingScheduleQuery = `query ($ids: [Int], $from: Int, $to: Int, $page: Int, $perPage: Int) { Page(page: $page, perPage: $perPage) { pageInfo { hasNextPage } airingSchedules(mediaId_in: $ids, airingAt_greater: $from, airingAt_lesser: $to, sort: TIME) { airingAt episode media { id title { english romaji native } isAdult coverImage { large } } } } }`
)

// Options configures an AniList provider instance. Zero values fall back to
// the doramas defaults matching the manifest provider id "anilist".
type Options struct {
	ID         string
	Category   string
	MediaType  string
	ShelfTitle string
}

// Client is an AniList GraphQL client implementing catalog.Provider,
// catalog.HomeProvider and catalog.ScheduleProvider.
type Client struct {
	baseURL    string
	id         string
	category   string
	mediaType  string
	shelfTitle string
	http       *http.Client
}

var (
	_ catalog.Provider         = (*Client)(nil)
	_ catalog.HomeProvider     = (*Client)(nil)
	_ catalog.ScheduleProvider = (*Client)(nil)
)

// New creates an AniList client. baseURL comes from the manifest and is
// required; when it is empty Search and Home return "AniList: base_url не задан".
func New(baseURL string, opts Options, httpClient *http.Client) *Client {
	opts.ID = strings.TrimSpace(opts.ID)
	if opts.ID == "" {
		opts.ID = providerID
	}
	opts.Category = strings.TrimSpace(opts.Category)
	if opts.Category == "" {
		opts.Category = defaultCategory
	}
	opts.MediaType = strings.TrimSpace(opts.MediaType)
	if opts.MediaType == "" {
		opts.MediaType = defaultMediaType
	}
	opts.ShelfTitle = strings.TrimSpace(opts.ShelfTitle)
	if opts.ShelfTitle == "" {
		opts.ShelfTitle = defaultShelfTitle
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:         opts.ID,
		category:   opts.Category,
		mediaType:  opts.MediaType,
		shelfTitle: opts.ShelfTitle,
		http:       httpClient,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{c.category} }

type gqlRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

type gqlResponse struct {
	Data struct {
		Page struct {
			PageInfo struct {
				HasNextPage bool `json:"hasNextPage"`
			} `json:"pageInfo"`
			Media           []media          `json:"media"`
			AiringSchedules []airingSchedule `json:"airingSchedules"`
		} `json:"Page"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type airingSchedule struct {
	AiringAt int64 `json:"airingAt"`
	Episode  int   `json:"episode"`
	Media    media `json:"media"`
}

type media struct {
	ID    int `json:"id"`
	Title struct {
		Romaji  string `json:"romaji"`
		English string `json:"english"`
		Native  string `json:"native"`
	} `json:"title"`
	SeasonYear   int `json:"seasonYear"`
	AverageScore int `json:"averageScore"`
	CoverImage   struct {
		Large string `json:"large"`
	} `json:"coverImage"`
	SiteURL     string   `json:"siteUrl"`
	IsAdult     bool     `json:"isAdult"`
	Description string   `json:"description"`
	Genres      []string `json:"genres"`
}

// Search implements catalog.Provider via a GraphQL media search restricted to
// non-adult ANIME titles.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("AniList: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("AniList: base_url не задан")
	}
	perPage := limit
	if perPage <= 0 {
		perPage = defaultLimit
	} else if perPage > maxLimit {
		perPage = maxLimit
	}

	payload, err := c.query(ctx, searchQuery, map[string]any{
		"search":  query,
		"perPage": perPage,
	})
	if err != nil {
		return nil, err
	}
	return c.toCards(payload.Data.Page.Media, perPage), nil
}

// Home implements catalog.HomeProvider with a popularity-ordered shelf of
// non-adult ANIME titles.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	category = strings.TrimSpace(category)
	if category != "" && category != c.category {
		return nil, nil
	}
	if c.baseURL == "" {
		return nil, errors.New("AniList: base_url не задан")
	}

	payload, err := c.query(ctx, homeQuery, map[string]any{"perPage": homeLimit})
	if err != nil {
		return nil, err
	}
	cards := c.toCards(payload.Data.Page.Media, homeLimit)
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: c.category, Title: c.shelfTitle, Items: cards}}, nil
}

func (c *Client) query(ctx context.Context, queryText string, variables map[string]any) (*gqlResponse, error) {
	body, err := json.Marshal(gqlRequest{Query: queryText, Variables: variables})
	if err != nil {
		return nil, fmt.Errorf("AniList: не удалось сформировать запрос: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("AniList: не удалось создать запрос: %w", transport.SafeNetworkError(err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("AniList: запрос не выполнен: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("AniList: HTTP %d: превышен лимит запросов", resp.StatusCode)
		}
		return nil, fmt.Errorf("AniList: ошибка HTTP %d", resp.StatusCode)
	}
	raw, err := readLimitedBody(resp.Body, maxBodyBytes)
	if err != nil {
		return nil, fmt.Errorf("AniList: не удалось прочитать ответ: %w", transport.SafeNetworkError(err))
	}
	var payload gqlResponse
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("AniList: некорректный JSON в ответе: %w", err)
	}
	if len(payload.Errors) > 0 {
		messages := make([]string, 0, len(payload.Errors))
		for _, item := range payload.Errors {
			if message := strings.TrimSpace(item.Message); message != "" {
				messages = append(messages, message)
			}
		}
		if len(messages) == 0 {
			messages = append(messages, "неизвестная ошибка GraphQL")
		}
		return nil, fmt.Errorf("AniList: ошибка GraphQL: %s", strings.Join(messages, "; "))
	}
	return &payload, nil
}

func (c *Client) toCards(items []media, limit int) []catalog.MediaCard {
	cards := make([]catalog.MediaCard, 0, len(items))
	for _, item := range items {
		card, ok := c.toCard(item)
		if !ok {
			continue
		}
		cards = append(cards, card)
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards
}

func (c *Client) toCard(item media) (catalog.MediaCard, bool) {
	if item.IsAdult || item.ID <= 0 {
		return catalog.MediaCard{}, false
	}
	title := firstNonEmpty(item.Title.English, item.Title.Romaji, item.Title.Native)
	if title == "" {
		return catalog.MediaCard{}, false
	}
	year := item.SeasonYear
	if year < 0 {
		year = 0
	}
	rating := 0.0
	if item.AverageScore > 0 && item.AverageScore <= 100 {
		rating = float64(item.AverageScore) / 10
	}
	card := catalog.MediaCard{
		ID:            "anilist:" + strconv.Itoa(item.ID),
		MediaType:     c.mediaType,
		Category:      c.category,
		Title:         title,
		OriginalTitle: firstNonEmpty(item.Title.Native, item.Title.Romaji),
		Year:          year,
		Rating:        rating,
		RatingSource:  "anilist",
		PosterURL:     httpURL(item.CoverImage.Large),
		SourceURL:     httpURL(item.SiteURL),
		Overview:      cleanDescription(item.Description),
		Genres:        cleanGenres(item.Genres),
		// AgeRating stays empty: AniList has no age-rating field and this
		// provider is not used for the kids profile.
	}
	return card, true
}

// parseAniListMediaID extracts a strict numeric AniList media id from the
// canonical "anilist:<id>" form. It returns 0 for any other value.
func parseAniListMediaID(mediaID string) int {
	trimmed := strings.TrimSpace(mediaID)
	if !strings.HasPrefix(trimmed, providerID+":") {
		return 0
	}
	raw := strings.TrimPrefix(trimmed, providerID+":")
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 || strconv.Itoa(parsed) != raw {
		return 0
	}
	return parsed
}

// normalizeScheduleTitle lowercases a title, strips punctuation/symbols and
// collapses whitespace so "Sword Art Online: Alicization" and
// "sword art online alicization" compare equal.
func normalizeScheduleTitle(value string) string {
	var out strings.Builder
	pendingSpace := false
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if pendingSpace && out.Len() > 0 {
				out.WriteByte(' ')
			}
			out.WriteRune(r)
			pendingSpace = false
			continue
		}
		pendingSpace = true
	}
	return out.String()
}

// scheduleTitleMatches reports whether the requested title (case/punctuation
// insensitive) equals the card title or its original title.
func scheduleTitleMatches(title string, card catalog.MediaCard) bool {
	needle := normalizeScheduleTitle(title)
	if needle == "" {
		return false
	}
	return needle == normalizeScheduleTitle(card.Title) ||
		needle == normalizeScheduleTitle(card.OriginalTitle)
}

// selectScheduleMediaID picks the AniList media id from title-search cards.
// Exact year matches win; when Year is set, candidates without a year or with
// a ±1 year difference are accepted only as a fallback and candidates farther
// away are rejected. Without a year the returned card must at least have a
// matching title, because AniList search is fuzzy and may return unrelated
// anime for the first hit.
func selectScheduleMediaID(cards []catalog.MediaCard, title string, year int) int {
	fallback := 0
	for _, card := range cards {
		if !strings.HasPrefix(card.ID, providerID+":") {
			continue
		}
		id := parseAniListMediaID(card.ID)
		if id <= 0 {
			continue
		}
		if year <= 0 {
			if scheduleTitleMatches(title, card) {
				return id
			}
			continue
		}
		if card.Year == year {
			return id
		}
		if fallback == 0 && (card.Year == 0 || absInt(card.Year-year) == 1) {
			fallback = id
		}
	}
	return fallback
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

// ScheduleEpisodes implements catalog.ScheduleProvider via the AniList
// airingSchedules GraphQL field. Requested shows are resolved from an explicit
// "anilist:<id>" media id or by a title/year search restricted to non-adult
// ANIME entries. Episodes airing in the inclusive UTC calendar-date window
// [from, to] are deduplicated and sorted by airing time; unrecognized shows
// are skipped and an empty non-nil slice is returned when nothing resolves.
func (c *Client) ScheduleEpisodes(ctx context.Context, shows []catalog.ScheduleShow, from, to time.Time) ([]catalog.ScheduleEpisode, error) {
	if c.baseURL == "" {
		return nil, errors.New("AniList: base_url не задан")
	}
	if len(shows) == 0 {
		return []catalog.ScheduleEpisode{}, nil
	}
	utcFrom := from.UTC()
	utcTo := to.UTC()
	fromDay := time.Date(utcFrom.Year(), utcFrom.Month(), utcFrom.Day(), 0, 0, 0, 0, time.UTC)
	toDay := time.Date(utcTo.Year(), utcTo.Month(), utcTo.Day(), 0, 0, 0, 0, time.UTC)
	if fromDay.After(toDay) {
		return []catalog.ScheduleEpisode{}, nil
	}

	idSet := make(map[int]bool, len(shows))
	type showLookup struct {
		title string
		year  int
	}
	pending := make([]showLookup, 0, len(shows))
	seenLookups := make(map[string]bool, len(shows))
	for _, show := range shows {
		mediaID := strings.TrimSpace(show.MediaID)
		if strings.HasPrefix(mediaID, providerID+":") {
			if id := parseAniListMediaID(mediaID); id > 0 {
				idSet[id] = true
			}
			continue
		}
		title := strings.TrimSpace(show.Title)
		if title == "" {
			continue
		}
		key := normalizeScheduleTitle(title) + "|" + strconv.Itoa(show.Year)
		if seenLookups[key] {
			continue
		}
		if len(pending) >= scheduleMaxTitleLookups {
			continue
		}
		seenLookups[key] = true
		pending = append(pending, showLookup{title: title, year: show.Year})
	}

	resolved := make([]int, len(pending))
	searchErrors := make([]error, len(pending))
	if len(pending) > 0 {
		var group errgroup.Group
		group.SetLimit(scheduleConcurrency)
		for i, lookup := range pending {
			i, lookup := i, lookup
			group.Go(func() error {
				cards, err := c.Search(ctx, lookup.title, scheduleSearchLimit)
				if err != nil {
					searchErrors[i] = err
					return nil
				}
				resolved[i] = selectScheduleMediaID(cards, lookup.title, lookup.year)
				return nil
			})
		}
		_ = group.Wait()
	}
	var failures []string
	for i := range pending {
		if searchErrors[i] != nil {
			failures = append(failures, searchErrors[i].Error())
			continue
		}
		if resolved[i] > 0 {
			idSet[resolved[i]] = true
		}
	}
	if len(idSet) == 0 {
		if len(failures) > 0 {
			return nil, fmt.Errorf("AniList: не удалось разрешить сериалы: %s", strings.Join(failures, "; "))
		}
		return []catalog.ScheduleEpisode{}, nil
	}
	ids := make([]int, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	sort.Ints(ids)

	windowStart := fromDay.Unix()
	windowEnd := time.Date(toDay.Year(), toDay.Month(), toDay.Day(), 23, 59, 59, 0, time.UTC).Unix()
	type scheduleEntry struct {
		airingAt int64
		episode  catalog.ScheduleEpisode
	}
	entries := make([]scheduleEntry, 0, len(ids)*2)
	for start := 0; start < len(ids); start += scheduleIDBatchSize {
		end := start + scheduleIDBatchSize
		if end > len(ids) {
			end = len(ids)
		}
		batch := ids[start:end]
		for page := 1; page <= scheduleMaxPages; page++ {
			payload, err := c.query(ctx, airingScheduleQuery, map[string]any{
				"ids": batch,
				// airingAt_lesser is exclusive; +1 keeps 23:59:59 inside the
				// inclusive [from, to] calendar-date window.
				"from":    windowStart - 1,
				"to":      windowEnd + 1,
				"page":    page,
				"perPage": schedulePerPage,
			})
			if err != nil {
				return nil, err
			}
			schedules := payload.Data.Page.AiringSchedules
			if len(schedules) == 0 {
				break
			}
			for _, item := range schedules {
				if item.Media.IsAdult || item.Media.ID <= 0 {
					continue
				}
				if item.AiringAt < windowStart || item.AiringAt > windowEnd {
					continue
				}
				title := firstNonEmpty(item.Media.Title.English, item.Media.Title.Romaji, item.Media.Title.Native)
				if title == "" {
					continue
				}
				episodeName := ""
				if item.Episode > 0 {
					episodeName = "Эпизод " + strconv.Itoa(item.Episode)
				}
				airedAt := time.Unix(item.AiringAt, 0).UTC()
				entries = append(entries, scheduleEntry{
					airingAt: item.AiringAt,
					episode: catalog.ScheduleEpisode{
						ShowTitle: title,
						MediaID:   providerID + ":" + strconv.Itoa(item.Media.ID),
						Season:    0,
						Episode:   item.Episode,
						Name:      episodeName,
						Airdate:   airedAt.Format(scheduleDateLayout),
						Airtime:   airedAt.Format(scheduleTimeLayout),
						Network:   scheduleNetworkLabel,
						ImageURL:  httpURL(item.Media.CoverImage.Large),
						Overview:  "",
					},
				})
			}
			if !payload.Data.Page.PageInfo.HasNextPage || len(entries) >= scheduleMaxEpisodes {
				break
			}
		}
		if len(entries) >= scheduleMaxEpisodes {
			break
		}
	}
	if len(entries) == 0 {
		return []catalog.ScheduleEpisode{}, nil
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].airingAt != entries[j].airingAt {
			return entries[i].airingAt < entries[j].airingAt
		}
		if entries[i].episode.ShowTitle != entries[j].episode.ShowTitle {
			return entries[i].episode.ShowTitle < entries[j].episode.ShowTitle
		}
		if entries[i].episode.Episode != entries[j].episode.Episode {
			return entries[i].episode.Episode < entries[j].episode.Episode
		}
		return entries[i].episode.MediaID < entries[j].episode.MediaID
	})
	seen := make(map[string]bool, len(entries))
	episodes := make([]catalog.ScheduleEpisode, 0, len(entries))
	for _, entry := range entries {
		key := fmt.Sprintf("%s|%d|%d", entry.episode.MediaID, entry.episode.Season, entry.episode.Episode)
		if entry.episode.Episode <= 0 {
			key += "|" + strings.ToLower(strings.TrimSpace(entry.episode.Name))
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		episodes = append(episodes, entry.episode)
		if len(episodes) >= scheduleMaxEpisodes {
			break
		}
	}
	return episodes, nil
}

func readLimitedBody(r io.Reader, maxBytes int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("ответ превышает лимит %d байт", maxBytes)
	}
	return body, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func httpURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return trimmed
	}
	return ""
}
