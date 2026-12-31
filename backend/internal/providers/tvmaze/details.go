package tvmaze

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	showCacheTTL        = 30 * time.Minute
	maxScheduleEpisodes = 200
	scheduleConcurrency = 6
)

var (
	_ catalog.SeasonsProvider  = (*Client)(nil)
	_ catalog.ScheduleProvider = (*Client)(nil)
)

type episodeDetails struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Season  *int   `json:"season"`
	Number  *int   `json:"number"`
	Airdate string `json:"airdate"`
	Airtime string `json:"airtime"`
	Runtime *int   `json:"runtime"`
	Rating  struct {
		Average *float64 `json:"average"`
	} `json:"rating"`
	Image *struct {
		Medium   string `json:"medium"`
		Original string `json:"original"`
	} `json:"image"`
	Summary string `json:"summary"`
}

type showDetails struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Premiered string `json:"premiered"`
	Image     *struct {
		Medium   string `json:"medium"`
		Original string `json:"original"`
	} `json:"image"`
	Network *struct {
		Name string `json:"name"`
	} `json:"network"`
	WebChannel *struct {
		Name string `json:"name"`
	} `json:"webChannel"`
	Embedded struct {
		Episodes []episodeDetails `json:"episodes"`
	} `json:"_embedded"`
}

type cachedShowEntry struct {
	show    showDetails
	expires time.Time
}

var (
	showCacheMu sync.Mutex
	showCache   = make(map[string]cachedShowEntry)
	showNow     = time.Now
)

func validImageURL(medium, original string) string {
	if candidate := strings.TrimSpace(medium); isHTTPURL(candidate) {
		return candidate
	}
	if candidate := strings.TrimSpace(original); isHTTPURL(candidate) {
		return candidate
	}
	return ""
}

func isoAirdate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if len(raw) > 10 {
		raw = raw[:10]
	}
	if _, err := time.Parse("2006-01-02", raw); err != nil {
		return ""
	}
	return raw
}

func episodeNumber(episode episodeDetails) int {
	if episode.Number == nil {
		return 0
	}
	return *episode.Number
}

func (c *Client) fetchShowDetails(ctx context.Context, showID int) (showDetails, error) {
	if c.baseURL == "" {
		return showDetails{}, errors.New("TVMaze: base_url не задан")
	}
	cacheKey := c.baseURL + "#" + strconv.Itoa(showID)
	showCacheMu.Lock()
	if entry, ok := showCache[cacheKey]; ok && showNow().Before(entry.expires) {
		show := entry.show
		showCacheMu.Unlock()
		return show, nil
	}
	showCacheMu.Unlock()

	endpoint := c.baseURL + "/shows/" + strconv.Itoa(showID) + "?embed=episodes"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return showDetails{}, fmt.Errorf("TVMaze: не удалось создать запрос: %w", transport.SafeNetworkError(err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return showDetails{}, fmt.Errorf("TVMaze: запрос не выполнен: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return showDetails{}, fmt.Errorf("TVMaze: HTTP %d: превышен лимит запросов", resp.StatusCode)
		}
		return showDetails{}, fmt.Errorf("TVMaze: ошибка HTTP %d", resp.StatusCode)
	}
	var payload showDetails
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return showDetails{}, fmt.Errorf("TVMaze: некорректный JSON в ответе: %w", err)
	}
	if payload.ID <= 0 {
		payload.ID = showID
	}
	showCacheMu.Lock()
	if len(showCache) >= 512 {
		now := showNow()
		for key, entry := range showCache {
			if !now.Before(entry.expires) {
				delete(showCache, key)
			}
		}
	}
	if _, exists := showCache[cacheKey]; !exists && len(showCache) >= 512 {
		// Hard cap: evict the entry closest to expiry so the cache cannot grow
		// unbounded when all entries are still fresh.
		oldestKey := ""
		var oldest time.Time
		for key, entry := range showCache {
			if oldestKey == "" || entry.expires.Before(oldest) {
				oldestKey, oldest = key, entry.expires
			}
		}
		if oldestKey != "" {
			delete(showCache, oldestKey)
		}
	}
	showCache[cacheKey] = cachedShowEntry{show: payload, expires: showNow().Add(showCacheTTL)}
	showCacheMu.Unlock()
	return payload, nil
}

func (c *Client) searchShows(ctx context.Context, query string) ([]searchResult, error) {
	if c.baseURL == "" {
		return nil, errors.New("TVMaze: base_url не задан")
	}
	params := url.Values{}
	params.Set("q", query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/search/shows?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("TVMaze: не удалось создать запрос: %w", transport.SafeNetworkError(err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("TVMaze: запрос не выполнен: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("TVMaze: HTTP %d: превышен лимит запросов", resp.StatusCode)
		}
		return nil, fmt.Errorf("TVMaze: ошибка HTTP %d", resp.StatusCode)
	}
	var payload []searchResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("TVMaze: некорректный JSON в ответе: %w", err)
	}
	return payload, nil
}

// Seasons implements catalog.SeasonsProvider for TVMaze ids (`tvmaze:<num>`).
// Episodes are grouped by season (specials season 0 included only when they
// exist); episodes are populated only for the requested season.
func (c *Client) Seasons(ctx context.Context, mediaID string, season int) ([]catalog.Season, error) {
	if !strings.HasPrefix(mediaID, "tvmaze:") {
		return nil, nil
	}
	rawID := strings.TrimPrefix(mediaID, "tvmaze:")
	showID, err := strconv.Atoi(rawID)
	if err != nil || showID <= 0 || strconv.Itoa(showID) != rawID {
		return []catalog.Season{}, nil
	}
	if season < 0 || season > 100 {
		return nil, fmt.Errorf("TVMaze: некорректный номер сезона")
	}
	details, err := c.fetchShowDetails(ctx, showID)
	if err != nil {
		return nil, err
	}
	grouped := make(map[int][]episodeDetails)
	for _, episode := range details.Embedded.Episodes {
		number := 0
		if episode.Season != nil {
			number = *episode.Season
		}
		if number < 0 {
			continue
		}
		grouped[number] = append(grouped[number], episode)
	}
	numbers := make([]int, 0, len(grouped))
	for number := range grouped {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)
	poster := ""
	if details.Image != nil {
		poster = validImageURL(details.Image.Medium, details.Image.Original)
	}
	seasons := make([]catalog.Season, 0, len(numbers))
	for _, number := range numbers {
		episodes := grouped[number]
		sort.SliceStable(episodes, func(i, j int) bool {
			ni, nj := episodeNumber(episodes[i]), episodeNumber(episodes[j])
			if ni != nj {
				return ni < nj
			}
			ai, aj := isoAirdate(episodes[i].Airdate), isoAirdate(episodes[j].Airdate)
			if ai != aj {
				return ai < aj
			}
			return episodes[i].ID < episodes[j].ID
		})
		airDate := ""
		for _, episode := range episodes {
			if date := isoAirdate(episode.Airdate); date != "" && (airDate == "" || date < airDate) {
				airDate = date
			}
		}
		if airDate == "" && number == 1 {
			airDate = isoAirdate(details.Premiered)
		}
		name := "Сезон " + strconv.Itoa(number)
		if number == 0 {
			name = "Спецвыпуски"
		}
		entry := catalog.Season{
			SeasonNumber: number,
			Name:         name,
			EpisodeCount: len(episodes),
			AirDate:      airDate,
			PosterURL:    poster,
			Episodes:     []catalog.Episode{},
		}
		if season > 0 && season == number {
			mapped := make([]catalog.Episode, 0, len(episodes))
			for _, episode := range episodes {
				episodeNumberValue := episodeNumber(episode)
				episodeName := strings.TrimSpace(episode.Name)
				if episodeName == "" {
					episodeName = "Серия " + strconv.Itoa(episodeNumberValue)
				}
				still := ""
				if episode.Image != nil {
					still = validImageURL(episode.Image.Medium, episode.Image.Original)
				}
				runtime := 0
				if episode.Runtime != nil {
					runtime = *episode.Runtime
				}
				rating := 0.0
				if episode.Rating.Average != nil {
					rating = *episode.Rating.Average
				}
				mapped = append(mapped, catalog.Episode{
					SeasonNumber:  number,
					EpisodeNumber: episodeNumberValue,
					Name:          episodeName,
					Overview:      cleanSummary(episode.Summary),
					AirDate:       isoAirdate(episode.Airdate),
					StillURL:      still,
					Runtime:       runtime,
					Rating:        rating,
				})
			}
			entry.Episodes = mapped
		}
		seasons = append(seasons, entry)
	}
	if seasons == nil {
		seasons = []catalog.Season{}
	}
	return seasons, nil
}

func normalizeShowTitle(value string) string {
	value = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "ё", "е"))
	var builder strings.Builder
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
		} else {
			builder.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(builder.String()), " ")
}

func pickBestShow(candidates []searchResult, title string, year int) (show, bool) {
	queryNorm := normalizeShowTitle(title)
	if queryNorm == "" {
		return show{}, false
	}
	var (
		best      show
		bestScore int
		found     bool
	)
	for _, candidate := range candidates {
		if candidate.Show.ID <= 0 {
			continue
		}
		nameNorm := normalizeShowTitle(candidate.Show.Name)
		if nameNorm == "" {
			continue
		}
		titleScore := 0
		switch {
		case nameNorm == queryNorm:
			titleScore = 100
		case strings.HasPrefix(nameNorm, queryNorm) || strings.HasPrefix(queryNorm, nameNorm):
			titleScore = 60
		case strings.Contains(nameNorm, queryNorm) || strings.Contains(queryNorm, nameNorm):
			titleScore = 40
		default:
			continue
		}
		showYear := parseYear(candidate.Show.Premiered)
		if year > 0 && showYear > 0 {
			diff := year - showYear
			if diff < 0 {
				diff = -diff
			}
			if diff > 1 {
				continue
			}
			if diff == 0 {
				titleScore += 20
			} else {
				titleScore += 10
			}
		}
		if titleScore > bestScore {
			bestScore = titleScore
			best = candidate.Show
			found = true
		}
	}
	return best, found
}

func (c *Client) scheduleForShow(ctx context.Context, requested catalog.ScheduleShow, fromDate, toDate string) ([]catalog.ScheduleEpisode, error) {
	mediaID := strings.TrimSpace(requested.MediaID)
	title := strings.TrimSpace(requested.Title)
	showID := 0
	if strings.HasPrefix(mediaID, "tvmaze:") {
		rawID := strings.TrimPrefix(mediaID, "tvmaze:")
		parsed, err := strconv.Atoi(rawID)
		if err != nil || parsed <= 0 || strconv.Itoa(parsed) != rawID {
			return nil, nil
		}
		showID = parsed
	}
	if showID == 0 {
		if title == "" {
			return nil, nil
		}
		candidates, err := c.searchShows(ctx, title)
		if err != nil {
			return nil, err
		}
		matched, ok := pickBestShow(candidates, title, requested.Year)
		if !ok {
			return nil, nil
		}
		showID = matched.ID
	}
	details, err := c.fetchShowDetails(ctx, showID)
	if err != nil {
		return nil, err
	}
	showTitle := title
	if showTitle == "" {
		showTitle = strings.TrimSpace(details.Name)
	}
	network := ""
	if details.Network != nil {
		network = strings.TrimSpace(details.Network.Name)
	}
	if network == "" && details.WebChannel != nil {
		network = strings.TrimSpace(details.WebChannel.Name)
	}
	showImage := ""
	if details.Image != nil {
		showImage = validImageURL(details.Image.Medium, details.Image.Original)
	}
	episodes := make([]catalog.ScheduleEpisode, 0, len(details.Embedded.Episodes))
	for _, episode := range details.Embedded.Episodes {
		airdate := isoAirdate(episode.Airdate)
		if airdate == "" || airdate < fromDate || airdate > toDate {
			continue
		}
		season := 0
		if episode.Season != nil {
			season = *episode.Season
		}
		number := episodeNumber(episode)
		name := strings.TrimSpace(episode.Name)
		if name == "" {
			name = "Серия " + strconv.Itoa(number)
		}
		image := ""
		if episode.Image != nil {
			image = validImageURL(episode.Image.Medium, episode.Image.Original)
		}
		if image == "" {
			image = showImage
		}
		episodes = append(episodes, catalog.ScheduleEpisode{
			ShowTitle: showTitle,
			MediaID:   "tvmaze:" + strconv.Itoa(showID),
			Season:    season,
			Episode:   number,
			Name:      name,
			Airdate:   airdate,
			Airtime:   strings.TrimSpace(episode.Airtime),
			Network:   network,
			ImageURL:  image,
			Overview:  cleanSummary(episode.Summary),
		})
	}
	return episodes, nil
}

func finalizeScheduleEpisodes(episodes []catalog.ScheduleEpisode) []catalog.ScheduleEpisode {
	if episodes == nil {
		return []catalog.ScheduleEpisode{}
	}
	seen := make(map[string]bool, len(episodes))
	deduped := make([]catalog.ScheduleEpisode, 0, len(episodes))
	for _, episode := range episodes {
		key := fmt.Sprintf("%s|%d|%d", episode.MediaID, episode.Season, episode.Episode)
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

// ScheduleEpisodes implements catalog.ScheduleProvider: every requested show
// is resolved to a TVMaze show (direct `tvmaze:<id>` or best search match by
// normalized title and year ±1), its episodes are fetched via
// /shows/{id}?embed=episodes (cached per show for 30 minutes) and filtered to
// the inclusive [from, to] calendar-date window. Unmatched shows are skipped;
// a show fetch error is tolerated when another show resolves successfully.
func (c *Client) ScheduleEpisodes(ctx context.Context, shows []catalog.ScheduleShow, from, to time.Time) ([]catalog.ScheduleEpisode, error) {
	if c.baseURL == "" {
		return nil, errors.New("TVMaze: base_url не задан")
	}
	fromDate := from.UTC().Format("2006-01-02")
	toDate := to.UTC().Format("2006-01-02")
	if fromDate > toDate || len(shows) == 0 {
		return []catalog.ScheduleEpisode{}, nil
	}
	type showOutcome struct {
		episodes []catalog.ScheduleEpisode
		err      error
		resolved bool
	}
	outcomes := make([]showOutcome, len(shows))
	var group errgroup.Group
	group.SetLimit(scheduleConcurrency)
	for i, requested := range shows {
		i, requested := i, requested
		group.Go(func() error {
			episodes, err := c.scheduleForShow(ctx, requested, fromDate, toDate)
			if err != nil {
				outcomes[i] = showOutcome{err: err}
				return nil
			}
			if episodes == nil {
				return nil
			}
			outcomes[i] = showOutcome{episodes: episodes, resolved: true}
			return nil
		})
	}
	_ = group.Wait()
	var (
		merged   []catalog.ScheduleEpisode
		resolved int
		errs     []string
	)
	for _, outcome := range outcomes {
		if outcome.err != nil {
			errs = append(errs, outcome.err.Error())
			continue
		}
		if !outcome.resolved {
			continue
		}
		resolved++
		merged = append(merged, outcome.episodes...)
	}
	if resolved == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("TVMaze: %s", strings.Join(errs, "; "))
	}
	return finalizeScheduleEpisodes(merged), nil
}
