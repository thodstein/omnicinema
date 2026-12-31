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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	vkVideoProviderName     = "vkvideo"
	vkVideoBrowserUA        = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	vkVideoMaxResponseBytes = 12 << 20
	vkVideoMaxCandidates    = 3
	vkVideoMaxOptions       = 6
	vkVideoMaxFallbacks     = 8
	vkVideoMinMovieSeconds  = 1200
	vkVideoMinSeriesSeconds = 600
	vkVideoMinConcertSecs   = 300
	vkVideoMinClipSeconds   = 15
	vkVideoTokenSafety      = 60 * time.Second
	vkVideoTokenFallbackTTL = 24 * time.Hour
	vkVideoTokenFormScopes  = "audio_anonymous,video_anonymous,photos_anonymous,profile_anonymous"
)

var (
	reVKVideoNoisePhrases  = regexp.MustCompile(`(?i)blu[\s-]?ray|bd[\s-]?rip|web[\s-]?dl|web[\s-]?rip|full[\s-]?hd|hevc|h[\s.]?265|x265|avc|h[\s.]?264|x264|dvdrip|hdtv|remux`)
	reVKVideoNoiseCyrillic = regexp.MustCompile(`(?i)дубляж\w*|многоголос\w*|лиценз\w*|озвуч\w*|субтитр\w*|смотреть|онлайн|бесплатно`)
	reVKVideoAgeMarker     = regexp.MustCompile(`\b\d{1,2}\s*\+`)
	reVKVideoMediaRef      = regexp.MustCompile(`^(-?\d+)_(\d+)$`)
	reVKVideoSourcePath    = regexp.MustCompile(`(?i)^/video(-?\d+)_(\d+)/?$`)

	vkVideoNoiseTokens = map[string]bool{
		"4k": true, "uhd": true, "hdr": true, "hdr10": true, "sdr": true,
		"hd": true, "fhd": true, "fullhd": true, "bluray": true, "bdrip": true,
		"webdl": true, "webrip": true, "hdtv": true, "dvdrip": true, "remux": true,
		"hevc": true, "h265": true, "x265": true, "avc": true, "h264": true, "x264": true,
		"1080p": true, "1080i": true, "720p": true, "2160p": true, "1440p": true,
		"480p": true, "360p": true, "240p": true, "144p": true,
	}
	vkVideoNoiseNumbers = map[string]bool{
		"144": true, "240": true, "360": true, "480": true, "720": true, "1080": true, "1440": true, "2160": true,
	}
)

// vkVideoBadTitleMarkers identifies clips, trailers and reviews rather than a
// full movie or series episode. They are applied to movies/series/concerts;
// the clips category intentionally accepts short clips.
var vkVideoBadTitleMarkers = []string{
	"трейлер", "trailer", "тизер", "teaser", "обзор", "реакц", "reaction",
	"разбор", "прохожд", "летсплей", "letsplay", "сборник", "нарезк",
	"лучшие моменты", "прикол", "смешн", "анонс", "промо", "promo", "реклама",
	"интервью", "подкаст", "podcast", "викторин", "квиз", "quiz",
}

// vkVideoAPIError is a structured VK API error (HTTP 200 envelope with error).
type vkVideoAPIError struct {
	Method  string
	Code    int
	Message string
}

func (e *vkVideoAPIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("vkvideo: %s: ошибка API %d", e.Method, e.Code)
	}
	return fmt.Sprintf("vkvideo: %s: ошибка API %d: %s", e.Method, e.Code, e.Message)
}

// VKVideo is a key-free balancer adapter for VK Video. It obtains an anonymous
// token from the declarative auth_url, searches public videos via
// catalog.getVideoSearchWeb2 and resolves fresh, IP-bound playback URLs via
// video.get. Tokens are cached in memory until expiry (or invalidated on
// API error 1116 / HTTP 401); stream URLs are never cached by the adapter
// because they are IP-bound and expire after ~3 days.
type VKVideo struct {
	id         string
	baseURL    string
	authURL    string
	clientID   string
	http       *http.Client
	categories []string
	now        func() time.Time

	mu           sync.Mutex
	token        string
	tokenExpires time.Time
}

var (
	_ streams.Balancer           = (*VKVideo)(nil)
	_ streams.RequestBalancer    = (*VKVideo)(nil)
	_ streams.ApplicableBalancer = (*VKVideo)(nil)
)

// NewVKVideo creates the VK Video balancer adapter. baseURL, authURL and
// clientID come from the manifest (client_id is mandatory, there is no
// hardcoded fallback application id).
func NewVKVideo(baseURL, authURL, clientID, id string, httpClient *http.Client) *VKVideo {
	if strings.TrimSpace(id) == "" {
		id = "vkvideo_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &VKVideo{
		id:       id,
		baseURL:  base,
		authURL:  strings.TrimSpace(authURL),
		clientID: strings.TrimSpace(clientID),
		http:     newRedirectValidatingClient(httpClient, base),
		now:      time.Now,
	}
}

// ID implements streams.Balancer.
func (v *VKVideo) ID() string { return v.id }

// SetCategories applies the declarative categories from the manifest.
func (v *VKVideo) SetCategories(categories []string) {
	v.categories = normalizeCategories(categories)
}

// AppliesTo restricts VK Video to its manifest categories and rejects Kids
// profile requests entirely (user-uploaded content is not age-verified).
func (v *VKVideo) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if len(v.categories) > 0 {
		return categoryAllows(req, v.categories...)
	}
	return categoryAllows(req, "movies", "series", "concerts", "clips")
}

// Search implements streams.Balancer.
func (v *VKVideo) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return v.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type vkVideoFiles struct {
	MP4144  string `json:"mp4_144"`
	MP4240  string `json:"mp4_240"`
	MP4360  string `json:"mp4_360"`
	MP4480  string `json:"mp4_480"`
	MP4720  string `json:"mp4_720"`
	MP41080 string `json:"mp4_1080"`
	MP41440 string `json:"mp4_1440"`
	MP42160 string `json:"mp4_2160"`
	HLS     string `json:"hls"`
	HLSFMP4 string `json:"hls_fmp4"`
}

type vkVideoSubtitle struct {
	Lang         string `json:"lang"`
	Title        string `json:"title"`
	ManifestName string `json:"manifest_name"`
	URL          string `json:"url"`
	IsAuto       bool   `json:"is_auto"`
}

type vkVideo struct {
	ID          int64             `json:"id"`
	OwnerID     int64             `json:"owner_id"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Duration    int               `json:"duration"`
	Type        string            `json:"type"`
	Width       int               `json:"width"`
	Height      int               `json:"height"`
	ShareURL    string            `json:"share_url"`
	Files       vkVideoFiles      `json:"files"`
	Subtitles   []vkVideoSubtitle `json:"subtitles"`
}

type vkVideoCatalogItem struct {
	Video vkVideo `json:"video"`
}

type vkVideoSearchResponse struct {
	CatalogVideos []vkVideoCatalogItem `json:"catalog_videos"`
	Videos        []vkVideoCatalogItem `json:"videos"`
}

type vkVideoGetResponse struct {
	Items []vkVideo `json:"items"`
}

// SearchRequest implements streams.RequestBalancer.
func (v *VKVideo) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if v.baseURL == "" {
		return nil, errors.New("vkvideo: base_url не задан в манифесте")
	}
	if strings.TrimSpace(v.clientID) == "" {
		return nil, errors.New("vkvideo: client_id не задан в манифесте")
	}
	queries := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if ownerID, videoID, ok := vkVideoExactRef(req); ok {
		options, err := v.resolveExact(ctx, ownerID, videoID, req)
		if len(options) > 0 {
			return options, nil
		}
		if len(queries) == 0 {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("vkvideo: %w", streams.ErrNoMatch)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if len(queries) == 0 {
		return nil, errors.New("vkvideo: пустой запрос")
	}
	var (
		lastErr    error
		anySuccess bool
		candidates []vkVideo
	)
	for _, query := range queries {
		videos, err := v.search(ctx, query)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		anySuccess = true
		filtered := filterVKVideoCandidates(videos, req)
		if len(filtered) > 0 {
			candidates = filtered
			break
		}
	}
	if len(candidates) == 0 {
		if lastErr != nil && !anySuccess {
			return nil, lastErr
		}
		return nil, fmt.Errorf("vkvideo: %w", streams.ErrNoMatch)
	}
	if len(candidates) > vkVideoMaxCandidates {
		candidates = candidates[:vkVideoMaxCandidates]
	}
	options, err := v.resolveCandidates(ctx, candidates, req)
	if len(options) > 0 {
		return options, nil
	}
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("vkvideo: %w", streams.ErrNoMatch)
}

func vkVideoExactRef(req streams.ResolveRequest) (int64, int64, bool) {
	mediaID := strings.TrimSpace(req.MediaID)
	if strings.HasPrefix(strings.ToLower(mediaID), "vkvideo:") {
		rest := strings.TrimSpace(mediaID[len("vkvideo:"):])
		if match := reVKVideoMediaRef.FindStringSubmatch(rest); len(match) == 3 {
			ownerID, ownerErr := strconv.ParseInt(match[1], 10, 64)
			videoID, videoErr := strconv.ParseInt(match[2], 10, 64)
			if ownerErr == nil && videoErr == nil && ownerID != 0 && videoID > 0 {
				return ownerID, videoID, true
			}
		}
		return 0, 0, false
	}
	sourceURL := strings.TrimSpace(req.SourceURL)
	if sourceURL == "" {
		return 0, 0, false
	}
	parsed, err := url.Parse(sourceURL)
	if err != nil || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return 0, 0, false
	}
	host := strings.ToLower(parsed.Hostname())
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")
	if host != "vk.com" && host != "vkvideo.ru" {
		return 0, 0, false
	}
	match := reVKVideoSourcePath.FindStringSubmatch(parsed.Path)
	if len(match) != 3 {
		return 0, 0, false
	}
	ownerID, ownerErr := strconv.ParseInt(match[1], 10, 64)
	videoID, videoErr := strconv.ParseInt(match[2], 10, 64)
	if ownerErr != nil || videoErr != nil || ownerID == 0 || videoID <= 0 {
		return 0, 0, false
	}
	return ownerID, videoID, true
}

func (v *VKVideo) resolveExact(ctx context.Context, ownerID, videoID int64, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	fresh, err := v.videoGet(ctx, ownerID, videoID)
	if err != nil {
		return nil, err
	}
	if fresh == nil || fresh.ID <= 0 {
		return nil, nil
	}
	video := *fresh
	if video.Title == "" {
		video.Title = firstNonEmpty(req.Title, req.OriginalTitle)
	}
	return v.buildOptions(video, req)
}

func (v *VKVideo) search(ctx context.Context, query string) ([]vkVideo, error) {
	form := url.Values{"q": {query}}
	var payload vkVideoSearchResponse
	if err := v.postVideoAPI(ctx, "catalog.getVideoSearchWeb2", form, &payload); err != nil {
		return nil, fmt.Errorf("vkvideo: поиск: %w", err)
	}
	items := payload.CatalogVideos
	if len(items) == 0 {
		items = payload.Videos
	}
	seen := map[string]bool{}
	videos := make([]vkVideo, 0, len(items))
	for _, item := range items {
		video := item.Video
		if video.ID <= 0 || video.OwnerID == 0 {
			continue
		}
		key := vkVideoIDKey(video)
		if seen[key] {
			continue
		}
		seen[key] = true
		videos = append(videos, video)
	}
	return videos, nil
}

func (v *VKVideo) resolveCandidates(ctx context.Context, candidates []vkVideo, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	options, errs := resolveCandidatesConcurrently(ctx, candidates, func(candidateCtx context.Context, candidate vkVideo) ([]streams.StreamOption, error) {
		return v.resolveCandidate(candidateCtx, candidate, req)
	})
	if len(options) > 0 {
		return dedupeCandidateOptions(options, vkVideoMaxOptions), nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var errMsgs []string
	for _, err := range errs {
		if err == nil {
			continue
		}
		if len(errMsgs) < 3 {
			errMsgs = append(errMsgs, err.Error())
		}
	}
	if len(errMsgs) > 0 {
		return nil, fmt.Errorf("vkvideo: %s", strings.Join(errMsgs, "; "))
	}
	return nil, nil
}

func (v *VKVideo) resolveCandidate(ctx context.Context, candidate vkVideo, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	video := candidate
	fresh, err := v.videoGet(ctx, candidate.OwnerID, candidate.ID)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if fresh != nil && fresh.ID > 0 {
		if video.Title == "" {
			video.Title = fresh.Title
		}
		if len(vkVideoPlayableFiles(*fresh)) > 0 {
			// Prefer fresh URLs; keep search metadata when video.get omits it.
			if fresh.Title == "" {
				fresh.Title = candidate.Title
			}
			if fresh.Duration == 0 {
				fresh.Duration = candidate.Duration
			}
			if len(fresh.Subtitles) == 0 {
				fresh.Subtitles = candidate.Subtitles
			}
			if fresh.Height == 0 {
				fresh.Height = candidate.Height
			}
			video = *fresh
		}
	}
	options, err := v.buildOptions(video, req)
	if err != nil {
		return nil, err
	}
	return options, nil
}

func (v *VKVideo) videoGet(ctx context.Context, ownerID, videoID int64) (*vkVideo, error) {
	form := url.Values{"videos": {fmt.Sprintf("%d_%d", ownerID, videoID)}}
	var payload vkVideoGetResponse
	if err := v.postVideoAPI(ctx, "video.get", form, &payload); err != nil {
		return nil, fmt.Errorf("vkvideo: video.get: %w", err)
	}
	if len(payload.Items) == 0 {
		return nil, nil
	}
	video := payload.Items[0]
	return &video, nil
}

func (v *VKVideo) buildOptions(video vkVideo, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	entries := v.playableFiles(video)
	if len(entries) == 0 {
		return nil, nil
	}
	title := strings.TrimSpace(html.UnescapeString(firstNonEmpty(video.Title, req.Title, req.OriginalTitle)))
	if title == "" {
		title = req.Title
	}
	if req.Season > 0 && req.Episode > 0 {
		title = fmt.Sprintf("%s — сезон %d, серия %d", title, req.Season, req.Episode)
	}
	hasRUSubs := vkVideoHasRUSubs(video)
	headers := map[string]string{"User-Agent": vkVideoBrowserUA}
	primary := entries[0]
	fallbacks := make([]string, 0, vkVideoMaxFallbacks)
	seenURL := map[string]bool{strings.ToLower(primary.url): true}
	for _, entry := range entries[1:] {
		key := strings.ToLower(entry.url)
		if seenURL[key] || len(fallbacks) >= vkVideoMaxFallbacks {
			continue
		}
		seenURL[key] = true
		fallbacks = append(fallbacks, entry.url)
	}
	sourceID := fmt.Sprintf("%s:%d_%d:%s", v.id, video.OwnerID, video.ID, primary.key)
	opt, ok := option(vkVideoProviderName, sourceID, title, primary.quality, primary.url, "", hasRUSubs)
	if !ok {
		return nil, nil
	}
	opt.SourceType = primary.sourceType
	opt.Headers = copyStreamHeaders(headers)
	if len(fallbacks) > 0 {
		opt.FallbackURLs = fallbacks
	}
	return []streams.StreamOption{opt}, nil
}

type vkVideoFileEntry struct {
	key        string
	url        string
	quality    string
	sourceType string
	rank       int
}

func vkVideoPlayableFiles(video vkVideo) []vkVideoFileEntry {
	adaptiveQuality := vkVideoAdaptiveQuality(video)
	raw := []struct {
		key        string
		url        string
		quality    string
		sourceType string
		rank       int
	}{
		{"mp4_2160", video.Files.MP42160, "4K", "mp4", 100},
		{"mp4_1440", video.Files.MP41440, "1080p", "mp4", 90},
		{"mp4_1080", video.Files.MP41080, "1080p", "mp4", 80},
		{"hls_fmp4", video.Files.HLSFMP4, adaptiveQuality, "hls", 70},
		{"hls", video.Files.HLS, adaptiveQuality, "hls", 60},
		{"mp4_720", video.Files.MP4720, "720p", "mp4", 50},
		{"mp4_480", video.Files.MP4480, "SD", "mp4", 40},
		{"mp4_360", video.Files.MP4360, "SD", "mp4", 30},
		{"mp4_240", video.Files.MP4240, "SD", "mp4", 20},
		{"mp4_144", video.Files.MP4144, "SD", "mp4", 10},
	}
	seen := map[string]bool{}
	entries := make([]vkVideoFileEntry, 0, len(raw))
	for _, candidate := range raw {
		trimmed := strings.TrimSpace(candidate.url)
		if trimmed == "" || !isPlayableURL(trimmed) {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		entries = append(entries, vkVideoFileEntry{
			key:        candidate.key,
			url:        trimmed,
			quality:    candidate.quality,
			sourceType: candidate.sourceType,
			rank:       candidate.rank,
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].rank != entries[j].rank {
			return entries[i].rank > entries[j].rank
		}
		return entries[i].key < entries[j].key
	})
	return entries
}

// playableFiles validates file URLs against the adapter base URL (SSRF policy
// shared with the rest of the balancer package).
func (v *VKVideo) playableFiles(video vkVideo) []vkVideoFileEntry {
	entries := vkVideoPlayableFiles(video)
	if len(entries) == 0 {
		return nil
	}
	out := make([]vkVideoFileEntry, 0, len(entries))
	for _, entry := range entries {
		validated, err := validateEmbedURL(entry.url, v.baseURL)
		if err != nil {
			continue
		}
		entry.url = validated
		out = append(out, entry)
	}
	return out
}

func vkVideoAdaptiveQuality(video vkVideo) string {
	if video.Height > 0 {
		if quality := normalizeQuality(strconv.Itoa(video.Height) + "p"); quality != "Auto" {
			return quality
		}
	}
	if video.Files.MP42160 != "" {
		return "4K"
	}
	if video.Files.MP41440 != "" || video.Files.MP41080 != "" {
		return "1080p"
	}
	if video.Files.MP4720 != "" {
		return "720p"
	}
	return "Auto"
}

func vkVideoHasRUSubs(video vkVideo) bool {
	for _, subtitle := range video.Subtitles {
		if strings.EqualFold(strings.TrimSpace(subtitle.Lang), "ru") ||
			strings.Contains(strings.ToLower(subtitle.ManifestName), "рус") {
			return true
		}
	}
	return false
}

func vkVideoIDKey(video vkVideo) string {
	return fmt.Sprintf("%d_%d", video.OwnerID, video.ID)
}

func filterVKVideoCandidates(videos []vkVideo, req streams.ResolveRequest) []vkVideo {
	category := strings.ToLower(strings.TrimSpace(req.Category))
	isSeries := category == "series" || req.Season > 0 || req.Episode > 0
	minDuration := vkVideoMinDuration(category, isSeries)
	season := req.Season
	if season <= 0 {
		season = 1
	}
	episode := req.Episode
	if episode <= 0 {
		episode = 1
	}
	seen := map[string]bool{}
	var out []vkVideo
	for _, video := range videos {
		if video.ID <= 0 || video.OwnerID == 0 {
			continue
		}
		key := vkVideoIDKey(video)
		if seen[key] {
			continue
		}
		if kind := strings.ToLower(strings.TrimSpace(video.Type)); kind != "" && kind != "video" {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(video.Title))
		if title == "" {
			continue
		}
		if category != "clips" && hasVKVideoBadMarker(title) {
			continue
		}
		if minDuration > 0 && video.Duration > 0 && video.Duration < minDuration {
			continue
		}
		if req.Year > 0 {
			years := vkVideoYears(video)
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
		if isSeries {
			if !seriesTitleMatches(vkVideoCleanTitle(title), req, season, episode) &&
				!seriesTitleMatches(title, req, season, episode) {
				continue
			}
		} else if !vkVideoTitleMatches(title, req) {
			continue
		}
		seen[key] = true
		video.Title = title
		out = append(out, video)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return vkVideoCandidateScore(out[i], req) > vkVideoCandidateScore(out[j], req)
	})
	return out
}

func vkVideoMinDuration(category string, isSeries bool) int {
	switch category {
	case "movies":
		if isSeries {
			return vkVideoMinSeriesSeconds
		}
		return vkVideoMinMovieSeconds
	case "series":
		return vkVideoMinSeriesSeconds
	case "concerts":
		return vkVideoMinConcertSecs
	case "clips":
		return vkVideoMinClipSeconds
	}
	if isSeries {
		return vkVideoMinSeriesSeconds
	}
	return vkVideoMinSeriesSeconds
}

func hasVKVideoBadMarker(title string) bool {
	lower := strings.ToLower(title)
	for _, marker := range vkVideoBadTitleMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func vkVideoYears(video vkVideo) []int {
	if years := extractTitleYears(video.Title); len(years) > 0 {
		return years
	}
	return extractTitleYears(video.Description)
}

func vkVideoTitleMatches(rawTitle string, req streams.ResolveRequest) bool {
	wanted := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if len(wanted) == 0 {
		return false
	}
	cleaned := vkVideoCleanTitle(rawTitle)
	if titlesMatch(cleaned, wanted...) {
		return true
	}
	if titleMatchesRequest(rawTitle, req) {
		return true
	}
	// Exact match after cleaning handles titles with quality/noise suffixes
	// ("Матрица (1999) 4K UHD" → "Матрица") even without a year in the request.
	return titlesMatch(vkVideoCleanTitle(rawTitle), wanted...)
}

func vkVideoCleanTitle(raw string) string {
	cleaned := stripTitleDecorations(raw)
	cleaned = reVKVideoNoisePhrases.ReplaceAllString(cleaned, " ")
	cleaned = reVKVideoNoiseCyrillic.ReplaceAllString(cleaned, " ")
	cleaned = reVKVideoAgeMarker.ReplaceAllString(cleaned, " ")
	tokens := strings.FieldsFunc(cleaned, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	kept := make([]string, 0, len(tokens))
	for _, token := range tokens {
		lower := strings.ToLower(token)
		if vkVideoNoiseTokens[lower] || vkVideoNoiseNumbers[lower] {
			continue
		}
		kept = append(kept, token)
	}
	return strings.Join(kept, " ")
}

func vkVideoCandidateScore(video vkVideo, req streams.ResolveRequest) int {
	score := 10
	cleaned := normalizeTitle(vkVideoCleanTitle(video.Title))
	for _, want := range uniqueNonEmpty(req.Title, req.OriginalTitle) {
		if normalized := normalizeTitle(want); normalized != "" && cleaned == normalized {
			score += 40
			break
		}
	}
	years := vkVideoYears(video)
	if len(years) > 0 {
		score += 20
	}
	if req.Year > 0 {
		for _, year := range years {
			if year == req.Year {
				score += 100
				break
			}
		}
	}
	if video.Duration >= vkVideoMinMovieSeconds {
		score += 10
	}
	if len(vkVideoPlayableFiles(video)) > 0 {
		score += 5
	}
	if vkVideoHasRUSubs(video) {
		score += 5
	}
	return score
}

// accessToken returns a cached anonymous token or fetches a new one. force
// bypasses the cache (used after HTTP 401 / API error 1116).
func (v *VKVideo) accessToken(ctx context.Context, force bool) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !force && v.token != "" && v.now().Before(v.tokenExpires.Add(-vkVideoTokenSafety)) {
		return v.token, nil
	}
	if v.authURL == "" {
		return "", errors.New("vkvideo: auth_url не задан в манифесте")
	}
	if strings.TrimSpace(v.clientID) == "" {
		return "", errors.New("vkvideo: client_id не задан в манифесте")
	}
	form := url.Values{
		"app_id":                  {v.clientID},
		"version":                 {"1"},
		"client_id":               {v.clientID},
		"isApiOauthAnonymEnabled": {"false"},
		"scopes":                  {vkVideoTokenFormScopes},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.authURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("vkvideo: некорректный запрос токена")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", vkVideoBrowserUA)
	req.Header.Set("Accept", "application/json")
	resp, err := v.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("vkvideo: получение анонимного токена: %w", safeNetworkError(err))
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return "", fmt.Errorf("vkvideo: чтение токена: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("vkvideo: токен HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Type  string `json:"type"`
		Error string `json:"error"`
		Data  struct {
			AccessToken string `json:"access_token"`
			Expires     int64  `json:"expires"`
			ExpiredAt   int64  `json:"expired_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("vkvideo: некорректный ответ токена: %w", err)
	}
	token := strings.TrimSpace(payload.Data.AccessToken)
	if token == "" || (payload.Type != "" && !strings.EqualFold(payload.Type, "okay")) {
		return "", errors.New("vkvideo: пустой анонимный токен")
	}
	expiresUnix := payload.Data.Expires
	if expiresUnix == 0 {
		expiresUnix = payload.Data.ExpiredAt
	}
	expires := v.now().Add(vkVideoTokenFallbackTTL)
	if expiresUnix > 0 {
		candidate := time.Unix(expiresUnix, 0)
		if candidate.After(v.now()) {
			expires = candidate
		}
	}
	v.token = token
	v.tokenExpires = expires
	return token, nil
}

func (v *VKVideo) invalidateToken(token string) {
	v.mu.Lock()
	if v.token == token {
		v.token = ""
		v.tokenExpires = time.Time{}
	}
	v.mu.Unlock()
}

func (v *VKVideo) postVideoAPI(ctx context.Context, method string, form url.Values, dest any) error {
	if v.baseURL == "" {
		return errors.New("vkvideo: base_url не задан в манифесте")
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		token, err := v.accessToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		payload := url.Values{}
		for key, values := range form {
			for _, value := range values {
				payload.Add(key, value)
			}
		}
		payload.Set("access_token", token)
		endpoint := v.baseURL + "/method/" + method + "?v=5.264&client_id=" + url.QueryEscape(v.clientID)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(payload.Encode()))
		if err != nil {
			return errors.New("vkvideo: некорректный запрос")
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", vkVideoBrowserUA)
		req.Header.Set("Accept", "application/json")
		resp, err := v.http.Do(req)
		if err != nil {
			return fmt.Errorf("vkvideo: %s: %w", method, safeNetworkError(err))
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, vkVideoMaxResponseBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("vkvideo: чтение ответа %s: %w", method, readErr)
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			v.invalidateToken(token)
			lastErr = fmt.Errorf("vkvideo: %s HTTP %d", method, resp.StatusCode)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("vkvideo: %s HTTP %d", method, resp.StatusCode)
		}
		var envelope struct {
			Response json.RawMessage `json:"response"`
			Error    *struct {
				Code    int    `json:"error_code"`
				Message string `json:"error_msg"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			return fmt.Errorf("vkvideo: некорректный ответ %s: %w", method, err)
		}
		if envelope.Error != nil {
			apiErr := &vkVideoAPIError{Method: method, Code: envelope.Error.Code, Message: envelope.Error.Message}
			if envelope.Error.Code == 1116 || envelope.Error.Code == 5 {
				v.invalidateToken(token)
				lastErr = apiErr
				if ctx.Err() != nil {
					return ctx.Err()
				}
				continue
			}
			return apiErr
		}
		if len(envelope.Response) == 0 || string(envelope.Response) == "null" {
			return nil
		}
		if err := json.Unmarshal(envelope.Response, dest); err != nil {
			return fmt.Errorf("vkvideo: разбор данных %s: %w", method, err)
		}
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("vkvideo: не удалось выполнить запрос")
}
