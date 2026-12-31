package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	rutubeProviderName      = "rutube"
	rutubeBrowserUA         = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	rutubeMinMovieSeconds   = 600
	rutubeMinEpisodeSeconds = 300
	rutubeMinConcertSeconds = 300
	rutubeMinClipSeconds    = 15
	rutubeMaxCandidates     = 3
	rutubeSearchLimit       = 20
	rutubeMaxResponseBytes  = 8 << 20
)

var (
	reRutubeVideoID       = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	reRutubeParens        = regexp.MustCompile(`\([^()]*\)`)
	reRutubeExtension     = regexp.MustCompile(`(?i)\.(?:mp4|mkv|webm|avi|mov|m4v)\s*$`)
	reRutubeYear          = regexp.MustCompile(`(?:19|20)\d{2}`)
	reRutubeDigits        = regexp.MustCompile(`\d+`)
	reRutubeHLSResolution = regexp.MustCompile(`RESOLUTION=\d+x(\d+)`)
	reRutubeURLResolution = regexp.MustCompile(`(\d{3,4})x(\d{3,4})`)
	reRutubeSourcePath    = regexp.MustCompile(`^/(?:video|play/embed)/([A-Za-z0-9_-]{16,64})/?$`)
)

// rutubeBadTitleMarkers lists title fragments that identify clips, trailers,
// audiobooks and review/commentary uploads rather than a full feature film or
// series episode. Rutube content is user-uploaded, so the adapter only accepts
// exact title matches that pass these checks.
var rutubeBadTitleMarkers = []string{
	"трейлер", "trailer", "аудиокниг", "аудиокнига", "обзор", "реакц", "разбор",
	"прохожд", "летсплей", "lets play", "кавер", "cover", "дабстеп", "тифлокомментар",
	"постельная сцена", "лучшие моменты", "сборник", "нарезк", "сцен",
}

// Rutube is a key-free balancer adapter for Rutube's search and play options
// APIs (https://rutube.ru). Results are filtered strictly by exact title/year
// and licensed flag so user-uploaded clips and unrelated videos never reach
// the player. Kids profile requests are rejected (fail-closed).
type Rutube struct {
	id         string
	baseURL    string
	http       *http.Client
	categories []string
}

// NewRutube creates a Rutube balancer adapter.
func NewRutube(baseURL, id string, httpClient *http.Client) *Rutube {
	if strings.TrimSpace(id) == "" {
		id = "rutube_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &Rutube{
		id:      id,
		baseURL: base,
		http:    newRedirectValidatingClient(httpClient, base),
	}
}

// ID implements streams.Balancer.
func (r *Rutube) ID() string { return r.id }

// SetCategories applies the declarative categories from the manifest.
func (r *Rutube) SetCategories(categories []string) {
	r.categories = normalizeCategories(categories)
}

// AppliesTo restricts Rutube to its supported categories and rejects Kids
// profile requests entirely (user-uploaded content is not age-verified).
func (r *Rutube) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if len(r.categories) > 0 {
		return categoryAllows(req, r.categories...)
	}
	return categoryAllows(req, "movies", "series", "concerts", "clips")
}

// Search implements streams.Balancer.
func (r *Rutube) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return r.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type rutubeAuthor struct {
	Name string `json:"name"`
}

type rutubeCategory struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	ForKids bool   `json:"for_kids"`
}

// rutubePgRating accepts Rutube's object form ({"age":18,"logo":...}) as well
// as plain string/number age ratings.
type rutubePgRating struct {
	Age int `json:"age"`
}

func (p *rutubePgRating) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var payload struct {
			Age json.RawMessage `json:"age"`
		}
		if err := json.Unmarshal(data, &payload); err != nil {
			return nil
		}
		ageRaw := strings.Trim(strings.TrimSpace(string(payload.Age)), `"`)
		if age, err := strconv.Atoi(ageRaw); err == nil {
			p.Age = age
		}
		return nil
	}
	raw := strings.Trim(trimmed, `"`)
	if idx := reRutubeDigits.FindStringIndex(raw); idx != nil {
		if age, err := strconv.Atoi(raw[idx[0]:idx[1]]); err == nil {
			p.Age = age
		}
	}
	return nil
}

type rutubeVideo struct {
	ID           string         `json:"id"`
	Title        string         `json:"title"`
	Duration     int            `json:"duration"`
	Author       rutubeAuthor   `json:"author"`
	Category     rutubeCategory `json:"category"`
	IsAdult      bool           `json:"is_adult"`
	IsHidden     bool           `json:"is_hidden"`
	IsDeleted    bool           `json:"is_deleted"`
	IsLocked     bool           `json:"is_locked"`
	IsAudio      bool           `json:"is_audio"`
	IsPaid       bool           `json:"is_paid"`
	IsLivestream bool           `json:"is_livestream"`
	IsOnAir      bool           `json:"is_on_air"`
	IsOfficial   bool           `json:"is_official"`
	PgRating     rutubePgRating `json:"pg_rating"`
}

type rutubeSearchResponse struct {
	Results []rutubeVideo `json:"results"`
}

type rutubePlayOptions struct {
	// Rutube returns the video id as a JSON number in play options, while
	// search returns it as a string. The id is not needed for playback, so the
	// raw value is accepted without constraining the type.
	ID               json.RawMessage            `json:"id"`
	Title            string                     `json:"title"`
	IsAdult          bool                       `json:"is_adult"`
	IsHidden         bool                       `json:"is_hidden"`
	IsLocked         bool                       `json:"is_locked"`
	IsAudio          bool                       `json:"is_audio"`
	IsLicensed       *bool                      `json:"is_licensed"`
	VideoBalancer    map[string]json.RawMessage `json:"video_balancer"`
	VideoBalancerAlt json.RawMessage            `json:"video_balancer_alt"`
}

// SearchRequest implements streams.RequestBalancer.
func (r *Rutube) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if r.baseURL == "" {
		return nil, errors.New("rutube: base_url не задан в манифесте")
	}
	title := firstNonEmpty(req.Title, req.OriginalTitle)
	isSeries := strings.EqualFold(strings.TrimSpace(req.Category), "series") ||
		req.Season > 0 || req.Episode > 0 ||
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.MediaID)), "series:") ||
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.MediaID)), "tvmaze:")
	season, episode := 0, 0
	if isSeries {
		season = req.Season
		if season <= 0 {
			season = 1
		}
		episode = req.Episode
		if episode <= 0 {
			episode = 1
		}
	}
	if exactID := rutubeExactID(req); exactID != "" {
		options, err, _ := r.resolveCandidate(ctx, rutubeVideo{ID: exactID, Title: title}, req, isSeries, season, episode)
		if len(options) > 0 {
			return options, nil
		}
		if title == "" {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("rutube: %w", streams.ErrNoMatch)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if title == "" {
		return nil, errors.New("rutube: пустой запрос")
	}
	queries := buildRutubeQueries(req, isSeries, season, episode)
	var (
		lastErr    error
		anySuccess bool
		candidates []rutubeVideo
	)
	for _, query := range queries {
		response, err := r.search(ctx, query)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		anySuccess = true
		filtered := filterRutubeCandidates(response.Results, req, isSeries, season, episode)
		if len(filtered) > 0 {
			candidates = filtered
			break
		}
	}
	if len(candidates) == 0 {
		if lastErr != nil && !anySuccess {
			return nil, lastErr
		}
		return nil, fmt.Errorf("rutube: %w", streams.ErrNoMatch)
	}
	if len(candidates) > rutubeMaxCandidates {
		candidates = candidates[:rutubeMaxCandidates]
	}
	options, err := r.resolveCandidates(ctx, candidates, req, isSeries, season, episode)
	if len(options) > 0 {
		return options, nil
	}
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("rutube: %w", streams.ErrNoMatch)
}

func rutubeExactID(req streams.ResolveRequest) string {
	mediaID := strings.TrimSpace(req.MediaID)
	if strings.HasPrefix(strings.ToLower(mediaID), "rutube:") {
		id := strings.TrimSpace(mediaID[len("rutube:"):])
		if reRutubeVideoID.MatchString(id) {
			return id
		}
		return ""
	}
	sourceURL := strings.TrimSpace(req.SourceURL)
	if sourceURL == "" {
		return ""
	}
	parsed, err := url.Parse(sourceURL)
	if err != nil || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	host = strings.TrimPrefix(host, "www.")
	if host != "rutube.ru" && !strings.HasSuffix(host, ".rutube.ru") {
		return ""
	}
	if match := reRutubeSourcePath.FindStringSubmatch(parsed.Path); len(match) == 2 && reRutubeVideoID.MatchString(match[1]) {
		return match[1]
	}
	return ""
}

func buildRutubeQueries(req streams.ResolveRequest, isSeries bool, season, episode int) []string {
	seen := map[string]bool{}
	var queries []string
	add := func(query string) {
		query = strings.TrimSpace(query)
		if query == "" || seen[query] {
			return
		}
		seen[query] = true
		queries = append(queries, query)
	}
	for _, title := range uniqueNonEmpty(req.Title, req.OriginalTitle) {
		if isSeries {
			add(fmt.Sprintf("%s %d сезон %d серия", title, season, episode))
		} else {
			add(title)
		}
	}
	if isSeries && len(queries) == 0 && strings.TrimSpace(req.Title) != "" {
		add(fmt.Sprintf("%s %d сезон %d серия", strings.TrimSpace(req.Title), season, episode))
	}
	return queries
}

func (r *Rutube) search(ctx context.Context, query string) (rutubeSearchResponse, error) {
	endpoint := r.baseURL + "/api/search/video/?" + url.Values{
		"query": {query},
		"limit": {strconv.Itoa(rutubeSearchLimit)},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return rutubeSearchResponse{}, errors.New("rutube: некорректный запрос поиска")
	}
	req.Header.Set("User-Agent", rutubeBrowserUA)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", r.baseURL+"/")
	resp, err := r.http.Do(req)
	if err != nil {
		return rutubeSearchResponse{}, fmt.Errorf("rutube: поиск недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, rutubeMaxResponseBytes))
	if readErr != nil {
		return rutubeSearchResponse{}, fmt.Errorf("rutube: чтение ответа поиска: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return rutubeSearchResponse{}, fmt.Errorf("rutube: поиск HTTP %d", resp.StatusCode)
	}
	var payload rutubeSearchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return rutubeSearchResponse{}, fmt.Errorf("rutube: разбор ответа поиска: %w", err)
	}
	return payload, nil
}

func filterRutubeCandidates(videos []rutubeVideo, req streams.ResolveRequest, isSeries bool, season, episode int) []rutubeVideo {
	requestCategory := strings.ToLower(strings.TrimSpace(req.Category))
	var candidates []rutubeVideo
	for _, video := range videos {
		if !reRutubeVideoID.MatchString(strings.TrimSpace(video.ID)) {
			continue
		}
		if video.IsAdult || video.IsHidden || video.IsDeleted || video.IsLocked ||
			video.IsAudio || video.IsPaid || video.IsLivestream || video.IsOnAir {
			continue
		}
		// Russian age ratings (12+/16+/18+) are informational for the standard
		// profile; explicit adult content is rejected by IsAdult above, and the
		// Kids profile is rejected entirely in AppliesTo (fail-closed).
		ruCategory := strings.ToLower(strings.TrimSpace(video.Category.Name))
		minDuration := 0
		switch {
		case isSeries:
			if ruCategory != "сериалы" {
				continue
			}
			minDuration = rutubeMinEpisodeSeconds
		case requestCategory == "concerts":
			if ruCategory != "концерты" {
				continue
			}
			minDuration = rutubeMinConcertSeconds
		case requestCategory == "clips":
			if ruCategory != "клипы" && ruCategory != "музыка" {
				continue
			}
			minDuration = rutubeMinClipSeconds
		default:
			if ruCategory != "фильмы" && ruCategory != "кино" {
				continue
			}
			minDuration = rutubeMinMovieSeconds
		}
		if video.Duration < minDuration {
			continue
		}
		lowerTitle := strings.ToLower(video.Title)
		bad := false
		for _, marker := range rutubeBadTitleMarkers {
			if strings.Contains(lowerTitle, marker) {
				bad = true
				break
			}
		}
		if bad {
			continue
		}
		years := extractRutubeYears(video.Title)
		if req.Year > 0 && len(years) > 0 {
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
		if isSeries {
			if !rutubeSeriesTitleMatches(video.Title, req, season, episode) {
				continue
			}
		} else if !rutubeMovieTitleMatches(video.Title, req) {
			continue
		}
		candidates = append(candidates, video)
	}
	// Stable sort by score descending while preserving API order for ties.
	sort.SliceStable(candidates, func(i, j int) bool {
		return rutubeCandidateScore(candidates[i], req, isSeries) > rutubeCandidateScore(candidates[j], req, isSeries)
	})
	return candidates
}

func rutubeCandidateScore(video rutubeVideo, req streams.ResolveRequest, isSeries bool) int {
	score := 10
	years := extractRutubeYears(video.Title)
	if req.Year > 0 {
		for _, year := range years {
			if year == req.Year {
				score += 100
				break
			}
		}
	}
	if len(years) > 0 {
		score += 20
	}
	if video.IsOfficial {
		score += 50
	}
	ruCategory := strings.ToLower(strings.TrimSpace(video.Category.Name))
	requestCategory := strings.ToLower(strings.TrimSpace(req.Category))
	switch {
	case isSeries && ruCategory == "сериалы":
		score += 20
	case requestCategory == "concerts" && ruCategory == "концерты":
		score += 20
	case requestCategory == "clips" && (ruCategory == "клипы" || ruCategory == "музыка"):
		score += 20
	case !isSeries && ruCategory == "фильмы" && (requestCategory == "" || requestCategory == "movies"):
		score += 20
	}
	return score
}

func extractRutubeYears(rawTitle string) []int {
	var years []int
	for _, group := range reRutubeParens.FindAllString(rawTitle, -1) {
		for _, match := range reRutubeYear.FindAllString(group, -1) {
			if year, err := strconv.Atoi(match); err == nil && year >= 1900 && year <= 2100 {
				years = append(years, year)
			}
		}
	}
	return years
}

func rutubeBaseTitle(rawTitle string) string {
	base := reRutubeParens.ReplaceAllString(rawTitle, " ")
	base = reRutubeExtension.ReplaceAllString(base, "")
	return strings.Join(strings.Fields(base), " ")
}

func rutubeMovieTitleMatches(candidateTitle string, req streams.ResolveRequest) bool {
	wanted := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if len(wanted) == 0 {
		return false
	}
	base := rutubeBaseTitle(candidateTitle)
	parts := strings.FieldsFunc(base, func(r rune) bool { return r == '|' || r == '/' })
	for _, part := range parts {
		normalized := normalizeTitle(part)
		if normalized == "" {
			continue
		}
		for _, want := range wanted {
			if normalized == normalizeTitle(want) {
				return true
			}
		}
	}
	return false
}

func rutubeSeriesTitleMatches(candidateTitle string, req streams.ResolveRequest, season, episode int) bool {
	wanted := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if len(wanted) == 0 || season <= 0 || episode <= 0 {
		return false
	}
	normalized := normalizeTitle(rutubeBaseTitle(candidateTitle))
	if normalized == "" {
		return false
	}
	matchedPrefix := false
	for _, want := range wanted {
		normalizedWant := normalizeTitle(want)
		if normalizedWant == "" {
			continue
		}
		if normalized == normalizedWant || strings.HasPrefix(normalized, normalizedWant+" ") {
			matchedPrefix = true
			break
		}
	}
	if !matchedPrefix {
		return false
	}
	seasonRe := regexp.MustCompile(fmt.Sprintf(`(?:(?:^|\s)сезон\s*%d(?:\s|$)|(?:^|\s)%d\s*й?\s*сезон(?:\s|$))`, season, season))
	episodeRe := regexp.MustCompile(fmt.Sprintf(`(?:(?:^|\s)серия\s*%d(?:\s|$)|(?:^|\s)%d\s*я?\s*серия(?:\s|$)|(?:^|\s)s%d\s*e%d(?:\s|$))`, episode, episode, season, episode))
	return seasonRe.MatchString(normalized) && episodeRe.MatchString(normalized)
}

func (r *Rutube) resolveCandidates(
	ctx context.Context,
	candidates []rutubeVideo,
	req streams.ResolveRequest,
	isSeries bool,
	season, episode int,
) ([]streams.StreamOption, error) {
	options, errs := resolveCandidatesConcurrently(ctx, candidates, func(candidateCtx context.Context, candidate rutubeVideo) ([]streams.StreamOption, error) {
		opts, err, _ := r.resolveCandidate(candidateCtx, candidate, req, isSeries, season, episode)
		return opts, err
	})
	if len(options) > 0 {
		return dedupeCandidateOptions(options, 0), nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var networkErrors []string
	for _, err := range errs {
		if err == nil {
			continue
		}
		if len(networkErrors) < 3 {
			networkErrors = append(networkErrors, err.Error())
		}
	}
	if len(networkErrors) > 0 {
		return nil, fmt.Errorf("rutube: %s", strings.Join(networkErrors, "; "))
	}
	return nil, nil
}

func (r *Rutube) resolveCandidate(
	ctx context.Context,
	video rutubeVideo,
	req streams.ResolveRequest,
	isSeries bool,
	season, episode int,
) ([]streams.StreamOption, error, bool) {
	options, err := r.fetchPlayOptions(ctx, video.ID)
	if err != nil {
		return nil, err, false
	}
	if options.IsAdult || options.IsHidden || options.IsLocked || options.IsAudio {
		return nil, nil, true
	}
	if options.IsLicensed != nil && !*options.IsLicensed {
		return nil, nil, true
	}
	urls := rutubeBalancerURLs(options.VideoBalancer, options.VideoBalancerAlt)
	if len(urls) == 0 {
		return nil, fmt.Errorf("rutube: нет hls-ссылки для %s", video.ID), false
	}
	headers := map[string]string{
		"Referer":    r.baseURL + "/video/" + video.ID + "/",
		"User-Agent": rutubeBrowserUA,
		"Accept":     "*/*",
	}
	var (
		validURLs   []string
		playURL     string
		quality     string
		probeErrors []string
	)
	for _, raw := range urls {
		validated, err := validateEmbedURL(raw, r.baseURL)
		if err != nil {
			probeErrors = append(probeErrors, err.Error())
			continue
		}
		if !strings.Contains(strings.ToLower(validated), ".m3u8") {
			continue
		}
		validURLs = append(validURLs, validated)
	}
	if len(validURLs) == 0 {
		if len(probeErrors) > 0 {
			return nil, fmt.Errorf("rutube: %s", strings.Join(probeErrors, "; ")), false
		}
		return nil, nil, true
	}
	for i, candidateURL := range validURLs {
		height, probeErr := r.probeManifest(ctx, candidateURL, headers)
		if probeErr != nil {
			probeErrors = append(probeErrors, probeErr.Error())
			continue
		}
		playURL = candidateURL
		if height > 0 {
			quality = normalizeQuality(strconv.Itoa(height) + "p")
		} else if match := reRutubeURLResolution.FindStringSubmatch(candidateURL); len(match) == 3 {
			if h, convErr := strconv.Atoi(match[2]); convErr == nil && h > 0 {
				quality = normalizeQuality(strconv.Itoa(h) + "p")
			}
		}
		if quality == "" {
			quality = "Auto"
		}
		validURLs = append(validURLs[:i], validURLs[i+1:]...)
		break
	}
	if playURL == "" {
		if len(probeErrors) > 0 {
			return nil, fmt.Errorf("rutube: %s", strings.Join(probeErrors, "; ")), false
		}
		return nil, nil, true
	}
	title := firstNonEmpty(req.Title, req.OriginalTitle, video.Title)
	if isSeries && season > 0 && episode > 0 {
		title = fmt.Sprintf("%s — сезон %d, серия %d", title, season, episode)
	}
	sourceID := fmt.Sprintf("%s:%s", r.id, video.ID)
	opt, ok := option(rutubeProviderName, sourceID, title, quality, playURL, "", false)
	if !ok {
		return nil, errors.New("rutube: некорректная ссылка потока"), false
	}
	opt.SourceType = "hls"
	opt.Headers = headers
	if len(validURLs) > 0 {
		opt.FallbackURLs = validURLs
	}
	return []streams.StreamOption{opt}, nil, false
}

func (r *Rutube) fetchPlayOptions(ctx context.Context, videoID string) (rutubePlayOptions, error) {
	if !reRutubeVideoID.MatchString(videoID) {
		return rutubePlayOptions{}, errors.New("rutube: некорректный id видео")
	}
	endpoint := r.baseURL + "/api/play/options/" + url.PathEscape(videoID) + "/?format=json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return rutubePlayOptions{}, errors.New("rutube: некорректный запрос play options")
	}
	req.Header.Set("User-Agent", rutubeBrowserUA)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", r.baseURL+"/video/"+videoID+"/")
	resp, err := r.http.Do(req)
	if err != nil {
		return rutubePlayOptions{}, fmt.Errorf("rutube: play options недоступны: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, rutubeMaxResponseBytes))
	if readErr != nil {
		return rutubePlayOptions{}, fmt.Errorf("rutube: чтение play options: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return rutubePlayOptions{}, fmt.Errorf("rutube: play options HTTP %d", resp.StatusCode)
	}
	var options rutubePlayOptions
	if err := json.Unmarshal(body, &options); err != nil {
		return rutubePlayOptions{}, fmt.Errorf("rutube: разбор play options: %w", err)
	}
	return options, nil
}

func rutubeBalancerURLs(balancer map[string]json.RawMessage, alt json.RawMessage) []string {
	var ordered []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] {
			return
		}
		seen[raw] = true
		ordered = append(ordered, raw)
	}
	collectString := func(raw json.RawMessage) {
		if len(raw) == 0 {
			return
		}
		var direct string
		if err := json.Unmarshal(raw, &direct); err == nil {
			add(direct)
			return
		}
		var list []string
		if err := json.Unmarshal(raw, &list); err == nil {
			for _, item := range list {
				add(item)
			}
			return
		}
		var generic any
		if err := json.Unmarshal(raw, &generic); err == nil {
			collectRutubeGenericURLs(generic, add)
		}
	}
	priority := []string{"default", "m3u8", "hls"}
	used := map[string]bool{}
	for _, key := range priority {
		if raw, ok := balancer[key]; ok {
			used[key] = true
			collectString(raw)
		}
	}
	keys := make([]string, 0, len(balancer))
	for key := range balancer {
		if !used[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		collectString(balancer[key])
	}
	collectString(alt)
	return ordered
}

func collectRutubeGenericURLs(value any, add func(string)) {
	switch typed := value.(type) {
	case string:
		if strings.HasPrefix(typed, "http://") || strings.HasPrefix(typed, "https://") {
			add(typed)
		}
	case []any:
		for _, item := range typed {
			collectRutubeGenericURLs(item, add)
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			collectRutubeGenericURLs(typed[key], add)
		}
	}
}

func (r *Rutube) probeManifest(ctx context.Context, rawURL string, headers map[string]string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, errors.New("rutube: некорректная ссылка на плейлист")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := r.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("rutube: плейлист недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		if _, validateErr := validateEmbedURL(resp.Request.URL.String(), r.baseURL); validateErr != nil {
			return 0, fmt.Errorf("rutube: %w", validateErr)
		}
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return 0, fmt.Errorf("rutube: чтение плейлиста: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("rutube: плейлист HTTP %d", resp.StatusCode)
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(body), "\ufeff"))
	if !strings.HasPrefix(text, "#EXTM3U") {
		return 0, errors.New("rutube: ответ не является HLS-плейлистом")
	}
	maxHeight := 0
	for _, match := range reRutubeHLSResolution.FindAllStringSubmatch(text, -1) {
		if len(match) != 2 {
			continue
		}
		if height, convErr := strconv.Atoi(match[1]); convErr == nil && height > maxHeight {
			maxHeight = height
		}
	}
	return maxHeight, nil
}
