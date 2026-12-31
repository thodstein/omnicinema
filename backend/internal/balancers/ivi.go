package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	iviProviderName     = "ivi"
	iviBrowserUA        = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	iviAppVersion       = "870"
	iviMaxResponseBytes = 8 << 20
	iviMaxCandidates    = 3
	iviMaxFallbacks     = 8
	iviEpisodePageSize  = 100
	iviMaxEpisodePages  = 20
)

var iviBadTitleMarkers = []string{
	"трейлер", "trailer", "тизер", "teaser", "обзор", "реакц", "разбор",
	"прохожд", "летсплей", "нарезк", "лучшие моменты", "прикол", "смешн",
}

// IVI is a key-free balancer adapter backed by the public IVI mobile API and
// the AVOD light playback endpoint. Endpoints come from the manifest; stream
// URLs live ~10 hours and are never cached by the adapter.
type IVI struct {
	id         string
	baseURL    string
	referer    string
	http       *http.Client
	categories []string
}

var (
	_ streams.Balancer           = (*IVI)(nil)
	_ streams.RequestBalancer    = (*IVI)(nil)
	_ streams.ApplicableBalancer = (*IVI)(nil)
)

// NewIVI creates the IVI balancer adapter. baseURL and referer come from the
// manifest.
func NewIVI(baseURL, referer, id string, httpClient *http.Client) *IVI {
	if strings.TrimSpace(id) == "" {
		id = "ivi_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	ref := strings.TrimSpace(referer)
	if ref == "" && base != "" {
		ref = base + "/"
	}
	return &IVI{
		id:      id,
		baseURL: base,
		referer: ref,
		http:    newRedirectValidatingClient(httpClient, base),
	}
}

// ID implements streams.Balancer.
func (i *IVI) ID() string { return i.id }

// SetCategories applies the declarative categories from the manifest.
func (i *IVI) SetCategories(categories []string) {
	i.categories = normalizeCategories(categories)
}

// AppliesTo restricts IVI to its manifest categories and rejects Kids profile
// requests (the profile is served by the Kids allowlist providers only).
func (i *IVI) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if len(i.categories) > 0 {
		return categoryAllows(req, i.categories...)
	}
	return categoryAllows(req, "movies", "series")
}

// Search implements streams.Balancer.
func (i *IVI) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return i.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type iviFlexString string

func (v *iviFlexString) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*v = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		*v = iviFlexString(text)
		return nil
	}
	*v = iviFlexString(strings.Trim(trimmed, `"`))
	return nil
}

type iviSeason struct {
	Number           int      `json:"number"`
	EpisodeCount     int      `json:"episode_count"`
	ContentPaidTypes []string `json:"content_paid_types"`
	Fake             bool     `json:"fake"`
}

type iviItem struct {
	ID               int         `json:"id"`
	Kind             int         `json:"kind"`
	ObjectType       string      `json:"object_type"`
	Title            string      `json:"title"`
	OrigTitle        string      `json:"orig_title"`
	Year             int         `json:"year"`
	Years            []int       `json:"years"`
	Duration         int         `json:"duration"`
	DrmOnly          bool        `json:"drm_only"`
	ContentPaidTypes []string    `json:"content_paid_types"`
	Seasons          []iviSeason `json:"seasons"`
}

type iviSearchResponse struct {
	Result []iviItem `json:"result"`
}

type iviEpisode struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
}

type iviEpisodesResponse struct {
	Result []iviEpisode `json:"result"`
}

type iviLightFile struct {
	ContentFormat string        `json:"content_format"`
	URL           string        `json:"url"`
	SizeInBytes   int64         `json:"size_in_bytes"`
	Width         iviFlexString `json:"width"`
	Height        iviFlexString `json:"height"`
}

type iviLightResponse struct {
	Result *struct {
		ID    int            `json:"id"`
		Files []iviLightFile `json:"files"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// SearchRequest implements streams.RequestBalancer.
func (i *IVI) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if i.baseURL == "" {
		return nil, errors.New("ivi: base_url не задан в манифесте")
	}
	queries := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if contentID := iviExactID(req); contentID > 0 && req.Season == 0 && req.Episode == 0 &&
		!strings.EqualFold(strings.TrimSpace(req.Category), "series") {
		files, err := i.lightFiles(ctx, contentID)
		if err == nil && len(files) > 0 {
			item := iviItem{ID: contentID, Kind: 1, Title: firstNonEmpty(req.Title, req.OriginalTitle)}
			if options := i.buildOptions(item, contentID, files, req, false, 0, 0); len(options) > 0 {
				return options, nil
			}
		}
		if len(queries) == 0 {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("ivi: %w", streams.ErrNoMatch)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if len(queries) == 0 {
		return nil, errors.New("ivi: пустой запрос")
	}
	var (
		lastErr    error
		anySuccess bool
		candidates []iviItem
	)
	for _, query := range queries {
		items, err := i.search(ctx, query)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		anySuccess = true
		filtered := filterIVICandidates(items, req)
		if len(filtered) > 0 {
			candidates = filtered
			break
		}
	}
	if len(candidates) == 0 {
		if lastErr != nil && !anySuccess {
			return nil, lastErr
		}
		return nil, fmt.Errorf("ivi: %w", streams.ErrNoMatch)
	}
	if len(candidates) > iviMaxCandidates {
		candidates = candidates[:iviMaxCandidates]
	}
	options, err := i.resolveCandidates(ctx, candidates, req)
	if len(options) > 0 {
		return options, nil
	}
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("ivi: %w", streams.ErrNoMatch)
}

func iviExactID(req streams.ResolveRequest) int {
	mediaID := strings.TrimSpace(req.MediaID)
	lower := strings.ToLower(mediaID)
	if !strings.HasPrefix(lower, "ivi:") {
		return 0
	}
	raw := strings.TrimSpace(mediaID[len("ivi:"):])
	if idx := strings.Index(raw, ":"); idx >= 0 {
		raw = raw[:idx]
	}
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

func (i *IVI) search(ctx context.Context, query string) ([]iviItem, error) {
	params := url.Values{
		"query":       {query},
		"app_version": {iviAppVersion},
		"from":        {"0"},
		"to":          {"20"},
	}
	endpoint := i.baseURL + "/mobileapi/search/v7/?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("ivi: некорректный запрос поиска")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", iviBrowserUA)
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	resp, err := i.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ivi: поиск недоступен: %w", safeNetworkError(err))
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, iviMaxResponseBytes))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("ivi: чтение ответа поиска: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ivi: поиск HTTP %d", resp.StatusCode)
	}
	var payload iviSearchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("ivi: разбор ответа поиска: %w", err)
	}
	return payload.Result, nil
}

func filterIVICandidates(items []iviItem, req streams.ResolveRequest) []iviItem {
	category := strings.ToLower(strings.TrimSpace(req.Category))
	isSeries := category == "series" || req.Season > 0 || req.Episode > 0
	season := req.Season
	if season <= 0 {
		season = 1
	}
	episode := req.Episode
	if episode <= 0 {
		episode = 1
	}
	seen := map[int]bool{}
	var out []iviItem
	for _, item := range items {
		if item.ID <= 0 || seen[item.ID] {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(item.Title))
		if title == "" {
			continue
		}
		itemIsSeries := item.Kind == 2 || strings.EqualFold(strings.TrimSpace(item.ObjectType), "compilation")
		if item.Kind != 1 && item.Kind != 2 {
			continue
		}
		if itemIsSeries != isSeries {
			continue
		}
		if item.DrmOnly || !containsFold(item.ContentPaidTypes, "AVOD") {
			continue
		}
		if isSeries {
			if match, ok := iviSeasonFor(item.Seasons, season); ok {
				if len(match.ContentPaidTypes) > 0 && !containsFold(match.ContentPaidTypes, "AVOD") {
					continue
				}
			} else if len(item.Seasons) > 0 {
				continue
			}
		} else if hasIVIBadMarker(title) {
			continue
		}
		if req.Year > 0 {
			years := iviItemYears(item)
			if len(years) > 0 {
				near := false
				for _, year := range years {
					if absInt(year-req.Year) <= 1 {
						near = true
						break
					}
				}
				if !near {
					continue
				}
			}
		}
		if !iviTitleMatches(title, req) {
			continue
		}
		seen[item.ID] = true
		item.Title = title
		out = append(out, item)
	}
	sort.SliceStable(out, func(a, b int) bool {
		return iviCandidateScore(out[a], req) > iviCandidateScore(out[b], req)
	})
	return out
}

func iviSeasonFor(seasons []iviSeason, number int) (iviSeason, bool) {
	for _, season := range seasons {
		if season.Number == number && !season.Fake {
			return season, true
		}
	}
	return iviSeason{}, false
}

func iviItemYears(item iviItem) []int {
	if item.Year > 0 {
		return []int{item.Year}
	}
	years := make([]int, 0, len(item.Years))
	for _, year := range item.Years {
		if year > 0 {
			years = append(years, year)
		}
	}
	return years
}

func iviTitleMatches(rawTitle string, req streams.ResolveRequest) bool {
	wanted := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if len(wanted) == 0 {
		return false
	}
	cleaned := iviCleanTitle(rawTitle)
	if titlesMatch(cleaned, wanted...) || titlesMatch(rawTitle, wanted...) {
		return true
	}
	return titleMatchesRequest(rawTitle, req)
}

var iviNoiseTokens = map[string]bool{
	"трейлер": true, "trailer": true, "тизер": true, "teaser": true,
	"обзор": true, "реакц": true, "разбор": true, "hd": true, "4k": true, "1080p": true, "720p": true,
}

func iviCleanTitle(raw string) string {
	cleaned := stripTitleDecorations(raw)
	tokens := strings.FieldsFunc(cleaned, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	kept := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if iviNoiseTokens[strings.ToLower(token)] {
			continue
		}
		kept = append(kept, token)
	}
	return strings.Join(kept, " ")
}

func hasIVIBadMarker(title string) bool {
	lower := strings.ToLower(title)
	for _, marker := range iviBadTitleMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func iviCandidateScore(item iviItem, req streams.ResolveRequest) int {
	score := 20
	cleaned := normalizeTitle(iviCleanTitle(item.Title))
	for _, want := range uniqueNonEmpty(req.Title, req.OriginalTitle) {
		if normalized := normalizeTitle(want); normalized != "" && cleaned == normalized {
			score += 40
			break
		}
	}
	if req.Year > 0 {
		for _, year := range iviItemYears(item) {
			if year == req.Year {
				score += 100
				break
			}
		}
	}
	if !item.DrmOnly && containsFold(item.ContentPaidTypes, "AVOD") {
		score += 20
	}
	return score
}

func containsFold(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), target) {
			return true
		}
	}
	return false
}

func (i *IVI) resolveCandidates(ctx context.Context, candidates []iviItem, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	options, errs := resolveCandidatesConcurrently(ctx, candidates, func(candidateCtx context.Context, item iviItem) ([]streams.StreamOption, error) {
		return i.resolveCandidate(candidateCtx, item, req)
	})
	if len(options) > 0 {
		return dedupeCandidateOptions(options, 0), nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var errMsgs []string
	for _, err := range errs {
		if err == nil || errors.Is(err, streams.ErrNoMatch) {
			continue
		}
		if len(errMsgs) < 3 {
			errMsgs = append(errMsgs, err.Error())
		}
	}
	if len(errMsgs) > 0 {
		return nil, fmt.Errorf("ivi: %s", strings.Join(errMsgs, "; "))
	}
	return nil, nil
}

func (i *IVI) resolveCandidate(ctx context.Context, item iviItem, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	contentID := item.ID
	season := req.Season
	if season <= 0 {
		season = 1
	}
	episode := req.Episode
	if episode <= 0 {
		episode = 1
	}
	isSeries := item.Kind == 2 || strings.EqualFold(strings.TrimSpace(item.ObjectType), "compilation")
	if isSeries {
		episodeID, err := i.findEpisodeID(ctx, item, season, episode)
		if err != nil {
			return nil, err
		}
		if episodeID <= 0 {
			return nil, fmt.Errorf("ivi: %w", streams.ErrNoMatch)
		}
		contentID = episodeID
	}
	files, err := i.lightFiles(ctx, contentID)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("ivi: %w", streams.ErrNoMatch)
	}
	return i.buildOptions(item, contentID, files, req, isSeries, season, episode), nil
}

func (i *IVI) findEpisodeID(ctx context.Context, item iviItem, season, episode int) (int, error) {
	offset := iviSeriesOffset(item.Seasons, season)
	if offset >= 0 {
		episodes, err := i.fetchEpisodes(ctx, item.ID, offset, offset+iviEpisodePageSize)
		if err != nil {
			return 0, err
		}
		if id := pickIVIEpisode(episodes, season, episode); id > 0 {
			return id, nil
		}
	}
	for page := 0; page < iviMaxEpisodePages; page++ {
		from := page * iviEpisodePageSize
		episodes, err := i.fetchEpisodes(ctx, item.ID, from, from+iviEpisodePageSize)
		if err != nil {
			return 0, err
		}
		if id := pickIVIEpisode(episodes, season, episode); id > 0 {
			return id, nil
		}
		if len(episodes) < iviEpisodePageSize {
			break
		}
	}
	return 0, nil
}

func iviSeriesOffset(seasons []iviSeason, season int) int {
	if season <= 1 {
		return 0
	}
	offset := 0
	for _, entry := range seasons {
		if entry.Number <= 0 || entry.Number >= season {
			continue
		}
		if entry.Fake || entry.EpisodeCount <= 0 {
			return -1
		}
		offset += entry.EpisodeCount
	}
	if offset <= 0 {
		return -1
	}
	return offset
}

func pickIVIEpisode(episodes []iviEpisode, season, episode int) int {
	for _, entry := range episodes {
		if entry.ID <= 0 {
			continue
		}
		if entry.Episode != episode {
			continue
		}
		if entry.Season == season || entry.Season == 0 {
			return entry.ID
		}
	}
	return 0
}

func (i *IVI) fetchEpisodes(ctx context.Context, compilationID, from, to int) ([]iviEpisode, error) {
	params := url.Values{
		"id":          {strconv.Itoa(compilationID)},
		"from":        {strconv.Itoa(from)},
		"to":          {strconv.Itoa(to)},
		"fields":      {"id,title,season,episode"},
		"app_version": {iviAppVersion},
	}
	endpoint := i.baseURL + "/mobileapi/videofromcompilation/v5/?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("ivi: некорректный запрос серий")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", iviBrowserUA)
	resp, err := i.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ivi: серии недоступны: %w", safeNetworkError(err))
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, iviMaxResponseBytes))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("ivi: чтение серий: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ivi: серии HTTP %d", resp.StatusCode)
	}
	var payload iviEpisodesResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("ivi: разбор серий: %w", err)
	}
	return payload.Result, nil
}

func (i *IVI) lightFiles(ctx context.Context, contentID int) ([]iviLightFile, error) {
	body := fmt.Sprintf(
		`{"params":[%d,{"contentid":%d,"site":"s173","uid":"0","app_version":2022,"device":"OPERA_opera"}],"method":"da.content.get"}`,
		contentID, contentID,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, i.baseURL+"/light/", strings.NewReader(body))
	if err != nil {
		return nil, errors.New("ivi: некорректный запрос потоков")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", iviBrowserUA)
	if i.referer != "" {
		req.Header.Set("Referer", i.referer)
	}
	resp, err := i.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ivi: потоки недоступны: %w", safeNetworkError(err))
	}
	payloadBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, iviMaxResponseBytes))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("ivi: чтение потоков: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ivi: потоки HTTP %d", resp.StatusCode)
	}
	var payload iviLightResponse
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return nil, fmt.Errorf("ivi: разбор потоков: %w", err)
	}
	if payload.Error != nil {
		if payload.Error.Code == 4500 || payload.Error.Code == 4506 {
			return nil, fmt.Errorf("ivi: %w (код %d)", streams.ErrNoMatch, payload.Error.Code)
		}
		return nil, fmt.Errorf("ivi: ошибка API %d: %s", payload.Error.Code, payload.Error.Message)
	}
	if payload.Result == nil {
		return nil, fmt.Errorf("ivi: %w", streams.ErrNoMatch)
	}
	return payload.Result.Files, nil
}

type iviFileEntry struct {
	url     string
	format  string
	quality string
	rank    int
	size    int64
}

func (i *IVI) buildOptions(item iviItem, contentID int, files []iviLightFile, req streams.ResolveRequest, isSeries bool, season, episode int) []streams.StreamOption {
	seen := map[string]bool{}
	entries := make([]iviFileEntry, 0, len(files))
	for _, file := range files {
		raw := strings.TrimSpace(file.URL)
		if raw == "" {
			continue
		}
		validated, err := validateEmbedURL(raw, i.baseURL)
		if err != nil {
			continue
		}
		key := strings.ToLower(validated)
		if seen[key] {
			continue
		}
		seen[key] = true
		format := strings.TrimSpace(file.ContentFormat)
		quality := normalizeQuality(format)
		if quality == "Auto" {
			if height, err := strconv.Atoi(strings.TrimSpace(string(file.Height))); err == nil && height > 0 {
				quality = normalizeQuality(strconv.Itoa(height) + "p")
			}
		}
		entries = append(entries, iviFileEntry{
			url:     validated,
			format:  format,
			quality: quality,
			rank:    qualityRank(quality),
			size:    file.SizeInBytes,
		})
	}
	if len(entries) == 0 {
		return nil
	}
	sort.SliceStable(entries, func(a, b int) bool {
		if entries[a].rank != entries[b].rank {
			return entries[a].rank > entries[b].rank
		}
		if entries[a].size != entries[b].size {
			return entries[a].size > entries[b].size
		}
		return entries[a].format < entries[b].format
	})
	title := strings.TrimSpace(html.UnescapeString(item.Title))
	if title == "" {
		title = firstNonEmpty(req.Title, req.OriginalTitle)
	}
	if isSeries {
		title = fmt.Sprintf("%s — сезон %d, серия %d", title, season, episode)
	}
	best := entries[0]
	formatKey := sanitizeIVIFormat(best.format)
	sourceID := fmt.Sprintf("%s:%d:%s", i.id, contentID, formatKey)
	opt, ok := option(iviProviderName, sourceID, title, best.quality, best.url, "", false)
	if !ok {
		return nil
	}
	opt.SourceType = "mp4"
	opt.Headers = map[string]string{"User-Agent": iviBrowserUA}
	if best.size > 0 {
		opt.SizeBytes = best.size
	}
	fallbacks := make([]string, 0, iviMaxFallbacks)
	for _, entry := range entries[1:] {
		if entry.url == best.url || len(fallbacks) >= iviMaxFallbacks {
			continue
		}
		fallbacks = append(fallbacks, entry.url)
	}
	if len(fallbacks) > 0 {
		opt.FallbackURLs = fallbacks
	}
	return []streams.StreamOption{opt}
}

func sanitizeIVIFormat(format string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(format)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "file"
	}
	return b.String()
}
