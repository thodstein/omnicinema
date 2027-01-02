package balancers

import (
	"bytes"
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

	"github.com/thodstein/omnicinema/backend/internal/innertube"
	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	youtubeProviderName     = "YouTube"
	youtubeMaxCandidates    = 3
	youtubeMaxOptions       = 6
	youtubeMaxFallbacks     = 8
	youtubeMinSeconds       = 60
	youtubeMinMovieSeconds  = 300
	youtubeMaxResponseBytes = 6 << 20
	youtubePipedCooldown    = 60 * time.Second
	youtubeVisitorTTL       = 6 * time.Hour
	// youtubeVisitorFailCooldown keeps a burst of resolves from hammering
	// /youtubei/v1/visitor_id while it is failing.
	youtubeVisitorFailCooldown = 2 * time.Second
)

var (
	reYouTubeVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{6,64}$`)
)

type youtubeClientProfile struct {
	Name          string
	Version       string
	HeaderName    string
	HeaderVersion string
	DeviceMake    string
	DeviceModel   string
	AndroidSDK    int
	OSName        string
	OSVersion     string
	UserAgent     string
	// NeedsVisitorData marks the guest VISIONOS client: its player request
	// must carry a visitorData token obtained from /youtubei/v1/visitor_id.
	NeedsVisitorData bool
}

// Clients are tried in order. VISIONOS (guest + visitorData) serves the
// adaptive formats and the HLS master playlist (up to 4K with a separate
// audio group) without any signature unlocking; ANDROID_VR usually serves
// playable muxed MP4 formats without a PoToken; ANDROID/IOS are fallbacks.
var youtubeClients = []youtubeClientProfile{
	{
		Name: "VISIONOS", Version: "0.1",
		DeviceMake: "Apple", DeviceModel: "RealityDevice14,1",
		OSName: "visionOS", OSVersion: "1.3.21O771",
		UserAgent:        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15",
		NeedsVisitorData: true,
	},
	{
		Name: "ANDROID_VR", Version: "1.65.10", HeaderName: "28", HeaderVersion: "1.65.10",
		DeviceMake: "Oculus", DeviceModel: "Quest 3", AndroidSDK: 32,
		OSName: "Android", OSVersion: "12L",
		UserAgent: "com.google.android.apps.youtube.vr.oculus/1.65.10 (Linux; U; Android 12L; eureka-user Build/SQ3A.220605.009.A1) gzip",
	},
	{
		Name: "ANDROID", Version: "21.26.364", HeaderName: "3", HeaderVersion: "21.26.364",
		DeviceMake: "Google", DeviceModel: "Pixel 7", AndroidSDK: 30,
		OSName: "Android", OSVersion: "11",
		UserAgent: "com.google.android.youtube/21.26.364 (Linux; U; Android 11) gzip",
	},
	{
		Name: "IOS", Version: "21.26.4", HeaderName: "5", HeaderVersion: "21.26.4",
		DeviceMake: "Apple", DeviceModel: "iPhone16,2",
		OSName: "iPhone", OSVersion: "18.3.2",
		UserAgent: "com.google.ios.youtube/21.26.4 (iPhone16,2; U; CPU iOS 18_3_2 like Mac OS X;)",
	},
}

// YouTube is a key-free balancer adapter for YouTube. Piped instances (from
// the manifest) provide title search; the InnerTube player endpoint is called
// through the manifest's SNI-fronted client (front_sni) with the standard
// Android/iOS client profiles. Stream URLs (googlevideo) are never proxied by
// the Hub.
type YouTube struct {
	id         string
	baseURL    string
	instances  []string
	piped      *http.Client
	player     *http.Client
	categories []string

	mu        sync.Mutex
	cooldowns map[string]time.Time
	now       func() time.Time

	visitorMu        sync.Mutex
	visitorData      string
	visitorUntil     time.Time
	visitorWait      chan struct{}
	visitorFailUntil time.Time
}

var (
	_ streams.Balancer           = (*YouTube)(nil)
	_ streams.RequestBalancer    = (*YouTube)(nil)
	_ streams.ApplicableBalancer = (*YouTube)(nil)
)

// NewYouTube creates the YouTube balancer adapter. baseURL (InnerTube origin)
// and instances (Piped mirrors) come from the manifest; pipedClient is used
// for Piped search (split.Proxied), playerClient for InnerTube (SNI-fronted).
func NewYouTube(baseURL string, instances []string, id string, pipedClient, playerClient *http.Client) *YouTube {
	if strings.TrimSpace(id) == "" {
		id = "youtube_adapter"
	}
	if pipedClient == nil {
		pipedClient = &http.Client{}
	}
	if playerClient == nil {
		playerClient = pipedClient
	}
	cleaned := make([]string, 0, len(instances))
	for _, instance := range instances {
		if trimmed := strings.TrimRight(strings.TrimSpace(instance), "/"); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	return &YouTube{
		id:        id,
		baseURL:   strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		instances: cleaned,
		piped:     pipedClient,
		player:    playerClient,
		cooldowns: make(map[string]time.Time),
		now:       time.Now,
	}
}

// ID implements streams.Balancer.
func (y *YouTube) ID() string { return y.id }

// SetCategories applies the declarative categories from the manifest.
func (y *YouTube) SetCategories(categories []string) {
	y.categories = normalizeCategories(categories)
}

// AppliesTo restricts YouTube to its manifest categories and rejects Kids
// profile requests entirely (user-uploaded content is not age-verified).
func (y *YouTube) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if len(y.categories) > 0 {
		return categoryAllows(req, y.categories...)
	}
	return categoryAllows(req, "movies", "series", "concerts", "clips")
}

// Search implements streams.Balancer.
func (y *YouTube) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return y.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type youtubePipedItem struct {
	URL          string `json:"url"`
	Type         string `json:"type"`
	Title        string `json:"title"`
	UploaderName string `json:"uploaderName"`
	Duration     int    `json:"duration"`
	IsShort      bool   `json:"isShort"`
}

type youtubePipedResponse struct {
	Items []youtubePipedItem `json:"items"`
}

type youtubeCandidate struct {
	ID       string
	Title    string
	Duration int
	score    int
}

// SearchRequest implements streams.RequestBalancer.
func (y *YouTube) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if y.baseURL == "" {
		return nil, errors.New("youtube: base_url не задан в манифесте")
	}
	queries := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if videoID := youtubeVideoIDFromRequest(req); videoID != "" {
		options, err := y.resolveVideo(ctx, videoID, req)
		if len(options) > 0 {
			return options, nil
		}
		if len(queries) == 0 {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("youtube: %w", streams.ErrNoMatch)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if len(queries) == 0 {
		return nil, errors.New("youtube: пустой запрос")
	}
	if len(y.instances) == 0 {
		return nil, errors.New("youtube: instances не заданы в манифесте")
	}
	var (
		lastErr    error
		anySuccess bool
		candidates []youtubeCandidate
	)
	for _, query := range queries {
		items, err := y.pipedSearch(ctx, query)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		anySuccess = true
		filtered := filterYouTubeCandidates(items, req)
		if len(filtered) > 0 {
			candidates = filtered
			break
		}
	}
	if len(candidates) == 0 {
		if lastErr != nil && !anySuccess {
			return nil, lastErr
		}
		return nil, fmt.Errorf("youtube: %w", streams.ErrNoMatch)
	}
	if len(candidates) > youtubeMaxCandidates {
		candidates = candidates[:youtubeMaxCandidates]
	}
	options, err := y.resolveCandidates(ctx, candidates, req)
	if len(options) > 0 {
		return options, nil
	}
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("youtube: %w", streams.ErrNoMatch)
}

func (y *YouTube) resolveCandidates(ctx context.Context, candidates []youtubeCandidate, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	options, errs := resolveCandidatesConcurrently(ctx, candidates, func(candidateCtx context.Context, candidate youtubeCandidate) ([]streams.StreamOption, error) {
		return y.resolveVideo(candidateCtx, candidate.ID, req)
	})
	if len(options) > 0 {
		return dedupeCandidateOptions(options, 0), nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var errMsgs []string
	anyNoMatch := false
	for _, err := range errs {
		if err == nil {
			continue
		}
		if errors.Is(err, streams.ErrNoMatch) {
			anyNoMatch = true
			continue
		}
		if len(errMsgs) < 3 {
			errMsgs = append(errMsgs, err.Error())
		}
	}
	if len(errMsgs) > 0 && !anyNoMatch {
		return nil, fmt.Errorf("youtube: %s", strings.Join(errMsgs, "; "))
	}
	if anyNoMatch {
		return nil, fmt.Errorf("youtube: %w", streams.ErrNoMatch)
	}
	return nil, nil
}

func (y *YouTube) resolveVideo(ctx context.Context, videoID string, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	return y.playerOptions(ctx, videoID, req)
}

// pipedSearch searches YouTube: the manifest Piped instances are tried first
// (lightweight JSON mirrors), and when every instance fails or is cooling down
// the InnerTube WEB search is used as a fallback, so search keeps working even
// when the public Piped mirrors are down.
func (y *YouTube) pipedSearch(ctx context.Context, query string) ([]youtubePipedItem, error) {
	items, err := y.pipedSearchInstances(ctx, query)
	if err == nil {
		return items, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	fallback, fallbackErr := y.innertubeSearch(ctx, query)
	if fallbackErr == nil {
		return fallback, nil
	}
	return nil, errors.Join(err, fallbackErr)
}

func (y *YouTube) pipedSearchInstances(ctx context.Context, query string) ([]youtubePipedItem, error) {
	var lastErr error
	for _, instance := range y.instances {
		if y.inCooldown(instance) {
			continue
		}
		items, err := y.pipedSearchInstance(ctx, instance, query)
		if err != nil {
			y.markFailure(instance)
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		y.markSuccess(instance)
		return items, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("youtube: все Piped-инстансы временно недоступны")
}

// innertubeSearch queries YouTube's own WEB search endpoint (internal/innertube)
// and maps the items to the same shape Piped search returns.
func (y *YouTube) innertubeSearch(ctx context.Context, query string) ([]youtubePipedItem, error) {
	found, err := innertube.Search(ctx, y.player, y.baseURL, query)
	if err != nil {
		return nil, fmt.Errorf("youtube: %w", safeNetworkError(err))
	}
	out := make([]youtubePipedItem, 0, len(found))
	for _, item := range found {
		out = append(out, youtubePipedItem{
			URL:          "/watch?v=" + item.VideoID,
			Type:         "stream",
			Title:        item.Title,
			UploaderName: item.Uploader,
			Duration:     item.Duration,
			IsShort:      item.IsShort,
		})
	}
	return out, nil
}

func (y *YouTube) pipedSearchInstance(ctx context.Context, instance, query string) ([]youtubePipedItem, error) {
	endpoint := instance + "/search?" + url.Values{
		"q":      {query},
		"filter": {"videos"},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("youtube: некорректный запрос поиска")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := y.piped.Do(req)
	if err != nil {
		return nil, fmt.Errorf("youtube: Piped недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, youtubeMaxResponseBytes))
	if readErr != nil {
		return nil, fmt.Errorf("youtube: чтение ответа Piped: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube: Piped HTTP %d", resp.StatusCode)
	}
	var payload youtubePipedResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("youtube: разбор ответа Piped: %w", err)
	}
	return payload.Items, nil
}

func (y *YouTube) inCooldown(instance string) bool {
	y.mu.Lock()
	defer y.mu.Unlock()
	until, ok := y.cooldowns[instance]
	if !ok {
		return false
	}
	if y.now().Before(until) {
		return true
	}
	delete(y.cooldowns, instance)
	return false
}

func (y *YouTube) markFailure(instance string) {
	y.mu.Lock()
	y.cooldowns[instance] = y.now().Add(youtubePipedCooldown)
	y.mu.Unlock()
}

func (y *YouTube) markSuccess(instance string) {
	y.mu.Lock()
	delete(y.cooldowns, instance)
	y.mu.Unlock()
}

func filterYouTubeCandidates(items []youtubePipedItem, req streams.ResolveRequest) []youtubeCandidate {
	category := strings.ToLower(strings.TrimSpace(req.Category))
	minDuration := youtubeMinSeconds
	if category == "movies" {
		minDuration = youtubeMinMovieSeconds
	}
	wanted := uniqueNonEmpty(req.Title, req.OriginalTitle)
	seen := map[string]bool{}
	var out []youtubeCandidate
	for _, item := range items {
		if kind := strings.ToLower(strings.TrimSpace(item.Type)); kind != "" && kind != "stream" {
			continue
		}
		if item.IsShort {
			continue
		}
		videoID := youtubeIDFromPipedURL(item.URL)
		if videoID == "" || seen[videoID] {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(item.Title))
		if title == "" {
			continue
		}
		if item.Duration > 0 && item.Duration < minDuration {
			continue
		}
		if req.Year > 0 {
			years := extractTitleYears(title)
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
		if len(wanted) > 0 && !youtubeTitleMatches(title, wanted, req.Year) {
			continue
		}
		seen[videoID] = true
		out = append(out, youtubeCandidate{
			ID:       videoID,
			Title:    title,
			Duration: item.Duration,
			score:    youtubeCandidateScore(title, item.Duration, wanted, req.Year),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	return out
}

func youtubeTitleMatches(title string, wanted []string, year int) bool {
	stripped := stripTitleDecorations(title)
	if titlesMatch(stripped, wanted...) || titlesMatch(title, wanted...) {
		return true
	}
	if year > 0 {
		years := extractTitleYears(title)
		if len(years) == 0 {
			return false
		}
		near := false
		for _, candidate := range years {
			if absInt(candidate-year) <= 1 {
				near = true
				break
			}
		}
		if !near {
			return false
		}
		normalized := normalizeTitle(stripped)
		for _, want := range wanted {
			normalizedWant := normalizeTitle(want)
			if normalizedWant != "" && strings.HasPrefix(normalized, normalizedWant+" ") {
				return true
			}
		}
	}
	return false
}

func youtubeCandidateScore(title string, duration int, wanted []string, year int) int {
	score := 10
	normalized := normalizeTitle(stripTitleDecorations(title))
	for _, want := range wanted {
		if normalizedWant := normalizeTitle(want); normalizedWant != "" && normalized == normalizedWant {
			score += 40
			break
		}
	}
	years := extractTitleYears(title)
	if len(years) > 0 {
		score += 20
	}
	if year > 0 {
		for _, candidate := range years {
			if candidate == year {
				score += 100
				break
			}
		}
	}
	if duration >= 600 {
		score += 10
	}
	return score
}

func youtubeVideoIDFromRequest(req streams.ResolveRequest) string {
	mediaID := strings.TrimSpace(req.MediaID)
	if strings.HasPrefix(strings.ToLower(mediaID), "youtube:") {
		rest := strings.TrimSpace(mediaID[len("youtube:"):])
		if idx := strings.Index(rest, ":"); idx >= 0 {
			rest = rest[:idx]
		}
		if reYouTubeVideoID.MatchString(rest) {
			return rest
		}
		return ""
	}
	return youtubeVideoIDFromURL(req.SourceURL)
}

func youtubeVideoIDFromURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")
	host = strings.TrimPrefix(host, "music.")
	if host == "youtu.be" {
		id := strings.Trim(parsed.Path, "/")
		if idx := strings.Index(id, "/"); idx >= 0 {
			id = id[:idx]
		}
		if reYouTubeVideoID.MatchString(id) {
			return id
		}
		return ""
	}
	if host != "youtube.com" && host != "youtube-nocookie.com" && !strings.HasSuffix(host, ".youtube.com") {
		return ""
	}
	if id := strings.TrimSpace(parsed.Query().Get("v")); reYouTubeVideoID.MatchString(id) {
		return id
	}
	path := strings.Trim(parsed.Path, "/")
	for _, prefix := range []string{"shorts/", "embed/", "live/", "v/"} {
		if strings.HasPrefix(path, prefix) {
			id := strings.TrimPrefix(path, prefix)
			if idx := strings.Index(id, "/"); idx >= 0 {
				id = id[:idx]
			}
			if reYouTubeVideoID.MatchString(id) {
				return id
			}
		}
	}
	return ""
}

func youtubeIDFromPipedURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if id := strings.TrimSpace(parsed.Query().Get("v")); reYouTubeVideoID.MatchString(id) {
		return id
	}
	path := strings.Trim(parsed.Path, "/")
	for _, prefix := range []string{"watch/", "shorts/", "embed/"} {
		if strings.HasPrefix(path, prefix) {
			id := strings.TrimPrefix(path, prefix)
			if idx := strings.IndexAny(id, "/?#"); idx >= 0 {
				id = id[:idx]
			}
			if reYouTubeVideoID.MatchString(id) {
				return id
			}
		}
	}
	return ""
}

type youTubePlayerResponse struct {
	PlayabilityStatus struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"playabilityStatus"`
	StreamingData struct {
		Formats         []youTubeFormat `json:"formats"`
		AdaptiveFormats []youTubeFormat `json:"adaptiveFormats"`
		HLSManifestURL  string          `json:"hlsManifestUrl"`
	} `json:"streamingData"`
	VideoDetails struct {
		Title         string `json:"title"`
		Author        string `json:"author"`
		LengthSeconds string `json:"lengthSeconds"`
	} `json:"videoDetails"`
	Captions struct {
		Tracklist struct {
			CaptionTracks []struct {
				LanguageCode string `json:"languageCode"`
				Kind         string `json:"kind"`
			} `json:"captionTracks"`
		} `json:"playerCaptionsTracklistRenderer"`
	} `json:"captions"`
}

type youTubeFormat struct {
	Itag         int    `json:"itag"`
	URL          string `json:"url"`
	MimeType     string `json:"mimeType"`
	Quality      string `json:"quality"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Bitrate      int    `json:"bitrate"`
	AudioQuality string `json:"audioQuality"`
}

func (y *YouTube) playerOptions(ctx context.Context, videoID string, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	var (
		lastErr   error
		nonOK     bool
		noFormats bool
	)
	for i := range youtubeClients {
		client := youtubeClients[i]
		visitor := ""
		if client.NeedsVisitorData {
			visitor = y.guestVisitorData(ctx)
			if visitor == "" {
				lastErr = errors.New("youtube: не получен visitorData гостя")
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				continue
			}
		}
		resp, status, err := y.innertubePlayer(ctx, videoID, client, visitor)
		if err != nil && client.NeedsVisitorData && status == http.StatusBadRequest && ctx.Err() == nil {
			// The VISIONOS guest occasionally rejects a freshly issued
			// visitorData token with HTTP 400; drop only that rejected token
			// and retry once with a new guest before falling back to the next
			// client.
			y.invalidateVisitorData(visitor)
			if fresh := y.guestVisitorData(ctx); fresh != "" {
				resp, status, err = y.innertubePlayer(ctx, videoID, client, fresh)
			}
		}
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		if status == http.StatusOK && resp != nil && strings.EqualFold(strings.TrimSpace(resp.PlayabilityStatus.Status), "OK") {
			options := y.buildOptions(videoID, resp, client, req)
			if len(options) > 0 {
				return options, nil
			}
			noFormats = true
			continue
		}
		nonOK = true
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if nonOK || noFormats {
		return nil, fmt.Errorf("youtube: %w", streams.ErrNoMatch)
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("youtube: %w", streams.ErrNoMatch)
}

// invalidateVisitorData forgets the cached guest token when it is still the
// rejected one (compare-and-clear, so a concurrent resolve that already
// refreshed the cache keeps its fresh token).
func (y *YouTube) invalidateVisitorData(used string) {
	y.visitorMu.Lock()
	if y.visitorData == used {
		y.visitorData = ""
		y.visitorUntil = time.Time{}
	}
	y.visitorMu.Unlock()
}

// guestVisitorData returns the guest visitorData token required by the
// VISIONOS player client. The token is kept for a few hours; concurrent
// resolves share a single in-flight fetch (waiters honour their context) and
// the mutex is never held during the network call. Errors are swallowed (an
// empty string is returned) so the player loop simply falls back to the next
// client.
func (y *YouTube) guestVisitorData(ctx context.Context) string {
	for {
		y.visitorMu.Lock()
		if y.visitorData != "" && y.now().Before(y.visitorUntil) {
			value := y.visitorData
			y.visitorMu.Unlock()
			return value
		}
		if y.now().Before(y.visitorFailUntil) {
			y.visitorMu.Unlock()
			return ""
		}
		if wait := y.visitorWait; wait != nil {
			y.visitorMu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return ""
			}
		}
		wait := make(chan struct{})
		y.visitorWait = wait
		y.visitorMu.Unlock()

		visitor := y.fetchVisitorData(ctx)

		y.visitorMu.Lock()
		if y.visitorWait == wait {
			y.visitorWait = nil
		}
		if visitor != "" {
			y.visitorData = visitor
			y.visitorUntil = y.now().Add(youtubeVisitorTTL)
			y.visitorFailUntil = time.Time{}
		} else {
			y.visitorFailUntil = y.now().Add(youtubeVisitorFailCooldown)
		}
		y.visitorMu.Unlock()
		close(wait)
		return visitor
	}
}

// fetchVisitorData performs the WEB /youtubei/v1/visitor_id call.
func (y *YouTube) fetchVisitorData(ctx context.Context) string {
	payload := map[string]any{
		"context": map[string]any{"client": map[string]any{
			"clientName":    innertube.WebClientName,
			"clientVersion": innertube.WebClientVersion,
			"hl":            "ru",
			"gl":            "RU",
		}},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	endpoint := y.baseURL + "/youtubei/v1/visitor_id?prettyPrint=false"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return ""
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Origin", y.baseURL)
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", innertube.WebUserAgent)
	resp, err := y.player.Do(httpReq)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if readErr != nil || resp.StatusCode != http.StatusOK {
		return ""
	}
	var parsed struct {
		ResponseContext struct {
			VisitorData string `json:"visitorData"`
		} `json:"responseContext"`
	}
	if json.Unmarshal(body, &parsed) != nil {
		return ""
	}
	return strings.TrimSpace(parsed.ResponseContext.VisitorData)
}

func (y *YouTube) innertubePlayer(ctx context.Context, videoID string, profile youtubeClientProfile, visitor string) (*youTubePlayerResponse, int, error) {
	clientContext := map[string]any{
		"clientName":       profile.Name,
		"clientVersion":    profile.Version,
		"hl":               "ru",
		"timeZone":         "UTC",
		"utcOffsetMinutes": 0,
	}
	if profile.DeviceMake != "" {
		clientContext["deviceMake"] = profile.DeviceMake
	}
	if profile.DeviceModel != "" {
		clientContext["deviceModel"] = profile.DeviceModel
	}
	if profile.AndroidSDK > 0 {
		clientContext["androidSdkVersion"] = profile.AndroidSDK
	}
	if profile.OSName != "" {
		clientContext["osName"] = profile.OSName
	}
	if profile.OSVersion != "" {
		clientContext["osVersion"] = profile.OSVersion
	}
	if profile.UserAgent != "" {
		clientContext["userAgent"] = profile.UserAgent
	}
	if profile.NeedsVisitorData {
		if visitor == "" {
			return nil, 0, errors.New("youtube: не получен visitorData гостя")
		}
		clientContext["visitorData"] = visitor
	}
	payload := map[string]any{
		"context":        map[string]any{"client": clientContext},
		"videoId":        videoID,
		"contentCheckOk": true,
		"racyCheckOk":    true,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, errors.New("youtube: некорректный запрос плеера")
	}
	endpoint := y.baseURL + "/youtubei/v1/player?prettyPrint=false"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, 0, errors.New("youtube: некорректный запрос плеера")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Origin", y.baseURL)
	httpReq.Header.Set("Accept", "application/json")
	if profile.HeaderName != "" {
		httpReq.Header.Set("X-YouTube-Client-Name", profile.HeaderName)
	}
	if profile.HeaderVersion != "" {
		httpReq.Header.Set("X-YouTube-Client-Version", profile.HeaderVersion)
	}
	httpReq.Header.Set("User-Agent", profile.UserAgent)
	resp, err := y.player.Do(httpReq)
	if err != nil {
		return nil, 0, fmt.Errorf("youtube: InnerTube недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, youtubeMaxResponseBytes))
	if readErr != nil {
		return nil, resp.StatusCode, fmt.Errorf("youtube: чтение ответа InnerTube: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("youtube: InnerTube HTTP %d", resp.StatusCode)
	}
	var parsed youTubePlayerResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("youtube: разбор ответа InnerTube: %w", err)
	}
	return &parsed, resp.StatusCode, nil
}

type youTubeMP4Entry struct {
	url     string
	itag    int
	height  int
	bitrate int
	quality string
}

func (y *YouTube) buildOptions(videoID string, resp *youTubePlayerResponse, profile youtubeClientProfile, req streams.ResolveRequest) []streams.StreamOption {
	title := strings.TrimSpace(html.UnescapeString(resp.VideoDetails.Title))
	if title == "" {
		title = firstNonEmpty(req.Title, req.OriginalTitle)
	}
	if title == "" {
		title = youtubeProviderName
	}
	if req.Season > 0 && req.Episode > 0 {
		title = fmt.Sprintf("%s — сезон %d, серия %d", title, req.Season, req.Episode)
	}
	hasRUSubs := youtubeHasRUSubs(resp)
	headers := map[string]string{"User-Agent": profile.UserAgent}

	hlsURL := ""
	if raw := strings.TrimSpace(resp.StreamingData.HLSManifestURL); raw != "" {
		if validated, err := validateEmbedURL(raw, y.baseURL); err == nil {
			hlsURL = validated
		}
	}
	seenURL := map[string]bool{}
	var mp4Entries []youTubeMP4Entry
	for _, format := range resp.StreamingData.Formats {
		raw := strings.TrimSpace(format.URL)
		if raw == "" {
			continue
		}
		mime := strings.ToLower(strings.TrimSpace(format.MimeType))
		if strings.HasPrefix(mime, "audio/") || (mime != "" && !strings.Contains(mime, "mp4")) {
			continue
		}
		validated, err := validateEmbedURL(raw, y.baseURL)
		if err != nil || seenURL[validated] {
			continue
		}
		height := youtubeFormatHeight(format)
		seenURL[validated] = true
		mp4Entries = append(mp4Entries, youTubeMP4Entry{
			url:     validated,
			itag:    format.Itag,
			height:  height,
			bitrate: format.Bitrate,
			quality: youtubeQualityForHeight(height),
		})
	}
	sort.SliceStable(mp4Entries, func(i, j int) bool {
		if mp4Entries[i].height != mp4Entries[j].height {
			return mp4Entries[i].height > mp4Entries[j].height
		}
		return mp4Entries[i].bitrate > mp4Entries[j].bitrate
	})
	maxHeight := 0
	for _, format := range resp.StreamingData.AdaptiveFormats {
		if height := youtubeFormatHeight(format); height > maxHeight {
			maxHeight = height
		}
	}
	if maxHeight == 0 {
		for _, format := range resp.StreamingData.Formats {
			if height := youtubeFormatHeight(format); height > maxHeight {
				maxHeight = height
			}
		}
	}
	hlsQuality := youtubeQualityForHeight(maxHeight)

	var allURLs []string
	if hlsURL != "" {
		allURLs = append(allURLs, hlsURL)
	}
	for _, entry := range mp4Entries {
		allURLs = append(allURLs, entry.url)
	}
	if len(allURLs) == 0 {
		return nil
	}
	fallbacksFor := func(primary string) []string {
		out := make([]string, 0, youtubeMaxFallbacks)
		for _, candidate := range allURLs {
			if strings.EqualFold(candidate, primary) {
				continue
			}
			out = append(out, candidate)
			if len(out) >= youtubeMaxFallbacks {
				break
			}
		}
		return out
	}

	var options []streams.StreamOption
	if hlsURL != "" {
		if opt, ok := option(youtubeProviderName, fmt.Sprintf("youtube:%s:hls", videoID), title, hlsQuality, hlsURL, "", hasRUSubs); ok {
			opt.SourceType = "hls"
			opt.Headers = copyStreamHeaders(headers)
			if fallbacks := fallbacksFor(hlsURL); len(fallbacks) > 0 {
				opt.FallbackURLs = fallbacks
			}
			options = append(options, opt)
		}
	}
	for _, entry := range mp4Entries {
		if len(options) >= youtubeMaxOptions {
			break
		}
		sourceID := fmt.Sprintf("youtube:%s:mp4:%d", videoID, entry.itag)
		if entry.itag <= 0 {
			sourceID = fmt.Sprintf("youtube:%s:%s", videoID, entry.quality)
		}
		if opt, ok := option(youtubeProviderName, sourceID, title, entry.quality, entry.url, "", hasRUSubs); ok {
			opt.SourceType = "mp4"
			opt.Headers = copyStreamHeaders(headers)
			if fallbacks := fallbacksFor(entry.url); len(fallbacks) > 0 {
				opt.FallbackURLs = fallbacks
			}
			options = append(options, opt)
		}
	}
	return options
}

func youtubeHasRUSubs(resp *youTubePlayerResponse) bool {
	for _, track := range resp.Captions.Tracklist.CaptionTracks {
		lang := strings.ToLower(strings.TrimSpace(track.LanguageCode))
		if lang == "ru" || strings.HasPrefix(lang, "ru-") {
			return true
		}
	}
	return false
}

func youtubeFormatHeight(format youTubeFormat) int {
	if format.Height > 0 {
		return format.Height
	}
	switch format.Itag {
	case 18, 43:
		return 360
	case 22, 45:
		return 720
	case 37:
		return 1080
	case 44:
		return 480
	case 5, 6:
		return 240
	}
	switch strings.ToLower(strings.TrimSpace(format.Quality)) {
	case "hd2160":
		return 2160
	case "hd1440":
		return 1440
	case "hd1080":
		return 1080
	case "hd720":
		return 720
	case "large":
		return 480
	case "medium":
		return 360
	case "small":
		return 240
	}
	return 0
}

func youtubeQualityForHeight(height int) string {
	if height <= 0 {
		return ""
	}
	return normalizeQuality(strconv.Itoa(height) + "p")
}
