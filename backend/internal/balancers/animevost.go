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

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// AnimeVost is a balancer adapter for the public AnimeVost API
// (GET {base}/animevost/api/v0.2/GetInfo/{id}) and its player frame page.
// API/player endpoints verified live (2027-01-02): GetInfo returns a Python-repr
// `series` dict ("{'1 серия':'<play_id>',...}"), the frame page
// {player}/frame5.php?play=<play_id> embeds a Playerjs config whose "file"
// field lists `[SD (480p)]std.miskuzi.link... or ...` / `[HD (720р)]hd.miskuzi.link...`
// MP4 URLs (RU voice-over). The GetInfo -> frame chain takes 4–6 s, longer than
// the 4.5 s resolve deadline, so resolution runs detached (singleflight) and
// its result is cached: the first resolve returns partial, the client top-up
// is served from the cache.
type AnimeVost struct {
	id         string
	baseURL    string
	playerBase string
	http       *http.Client
	categories []string
	now        func() time.Time

	mu       sync.Mutex
	metadata map[string]animeVostMetadataEntry
	streams  map[string]animeVostStreamEntry
	inflight map[string]*animeVostCall
}

var (
	_ streams.Balancer           = (*AnimeVost)(nil)
	_ streams.RequestBalancer    = (*AnimeVost)(nil)
	_ streams.ApplicableBalancer = (*AnimeVost)(nil)
)

const (
	animeVostProviderName     = "animevost"
	animeVostVoiceStudio      = "AnimeVost (RU)"
	animeVostAPIUserAgent     = "OmniCinema-Hub/1.0"
	animeVostBrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	animeVostRequestTimeout   = 4 * time.Second
	animeVostChainTimeout     = 40 * time.Second
	animeVostMetadataTTL      = 30 * time.Minute
	animeVostStreamTTL        = 5 * time.Minute
	animeVostMaxCacheEntries  = 256
	animeVostMaxResponseBytes = 4 << 20
	animeVostMaxOptions       = 8
	animeVostExpirySkew       = 60 * time.Second
)

var (
	reAnimeVostID         = regexp.MustCompile(`^\d{1,12}$`)
	reAnimeVostSeriesPair = regexp.MustCompile(`['"]([^'"]+)['"]\s*:\s*['"]?([A-Za-z0-9_-]+)['"]?`)
	reAnimeVostEpisodeNum = regexp.MustCompile(`\d+`)
	reAnimeVostPlayerFile = regexp.MustCompile(`"file"\s*:\s*"((?:[^"\\]|\\.)*)"`)
)

type animeVostEpisode struct {
	Number   int
	Label    string
	PlayID   string
	FrameURL string
}

type animeVostInfo struct {
	ID       string
	Title    string
	Episodes []animeVostEpisode
}

type animeVostMetadataEntry struct {
	info    animeVostInfo
	expires time.Time
}

type animeVostStreamEntry struct {
	options []streams.StreamOption
	expires time.Time
}

type animeVostCall struct {
	done    chan struct{}
	options []streams.StreamOption
	err     error
}

type animeVostInfoResponse struct {
	State []struct {
		Status string `json:"status"`
	} `json:"state"`
	Data []animeVostInfoRecord `json:"data"`
}

type animeVostInfoRecord struct {
	ID     json.RawMessage `json:"id"`
	Title  string          `json:"title"`
	Year   json.RawMessage `json:"year"`
	Series json.RawMessage `json:"series"`
	URL    string          `json:"url"`
	Frame  string          `json:"frame"`
	Player string          `json:"player"`
}

// NewAnimeVost creates an AnimeVost balancer adapter. baseURL comes from the
// manifest (https://api.animevost.org in production); the player frame host is
// derived from it (api.animevost.org -> animevost.org) unless overridden with
// SetPlayerHost.
func NewAnimeVost(baseURL, id string, httpClient *http.Client) *AnimeVost {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "animevost_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &AnimeVost{
		id:         id,
		baseURL:    base,
		playerBase: animeVostDefaultPlayerBase(base),
		http:       newRedirectValidatingClient(httpClient, base),
		now:        time.Now,
		metadata:   map[string]animeVostMetadataEntry{},
		streams:    map[string]animeVostStreamEntry{},
		inflight:   map[string]*animeVostCall{},
	}
}

// animeVostDefaultPlayerBase derives the public site frame host from the API
// base URL: the API lives on the "api." subdomain while frame5.php is served
// by the main site. Local/test bases (no "api." prefix) stay unchanged.
func animeVostDefaultPlayerBase(apiBase string) string {
	apiBase = strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if apiBase == "" {
		return ""
	}
	parsed, err := url.Parse(apiBase)
	if err != nil || parsed.Host == "" {
		return apiBase
	}
	host := parsed.Host
	if strings.HasPrefix(strings.ToLower(host), "api.") {
		host = host[len("api."):]
	}
	scheme := parsed.Scheme
	if scheme == "" {
		scheme = "https"
	}
	return scheme + "://" + host
}

// ID implements streams.Balancer.
func (a *AnimeVost) ID() string { return a.id }

// SetCategories applies the declarative categories from the manifest.
func (a *AnimeVost) SetCategories(categories []string) {
	a.categories = normalizeCategories(categories)
}

// SetPlayerHost overrides the player frame host (manifest player_host, e.g.
// https://animevost.org). A bare hostname defaults to https.
func (a *AnimeVost) SetPlayerHost(host string) {
	host = strings.TrimSpace(host)
	if host == "" {
		return
	}
	if !strings.Contains(host, "://") {
		host = "https://" + host
	}
	a.playerBase = strings.TrimRight(host, "/")
}

// AppliesTo restricts AnimeVost to animevost:<numeric id> requests (explicit
// catalog ids only) and never serves Kids profiles.
func (a *AnimeVost) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if animeVostMediaID(req.MediaID) == "" {
		return false
	}
	if len(a.categories) > 0 {
		return categoryAllows(req, a.categories...)
	}
	return true
}

// Search implements streams.Balancer: a numeric legacy query is treated as an
// AnimeVost id.
func (a *AnimeVost) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	if id := animeVostMediaID("animevost:" + strings.TrimSpace(query)); id != "" {
		return a.SearchRequest(ctx, streams.ResolveRequest{MediaID: "animevost:" + id})
	}
	return a.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer. Slow API/player work runs
// in a detached singleflight chain bounded by animeVostChainTimeout; when the
// caller's resolve deadline expires first, the call returns ctx.Err() while
// the chain keeps running and stores its result for the follow-up top-up.
func (a *AnimeVost) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if a.baseURL == "" {
		return nil, errors.New("animevost: base_url не задан в манифесте")
	}
	animeID := animeVostMediaID(req.MediaID)
	if animeID == "" {
		return nil, fmt.Errorf("animevost: %w", streams.ErrNoMatch)
	}
	season := req.Season
	if season < 0 {
		season = 0
	}
	episode := req.Episode
	if episode < 0 {
		episode = 0
	}
	key := animeVostStreamKey(animeID, season, episode)
	if cached, ok := a.cachedStreams(key); ok {
		return cached, nil
	}
	fallbackTitle := firstNonEmpty(req.Title, req.OriginalTitle)
	call := a.startCall(key, animeID, season, episode, fallbackTitle)
	select {
	case <-call.done:
		if len(call.options) > 0 {
			return cloneRezkaOptions(call.options), nil
		}
		if call.err != nil {
			return nil, call.err
		}
		return nil, fmt.Errorf("animevost: %w", streams.ErrNoMatch)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func animeVostMediaID(raw string) string {
	raw = strings.TrimSpace(raw)
	const prefix = "animevost:"
	if len(raw) <= len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return ""
	}
	id := strings.TrimSpace(raw[len(prefix):])
	if !reAnimeVostID.MatchString(id) {
		return ""
	}
	return id
}

func animeVostStreamKey(animeID string, season, episode int) string {
	return fmt.Sprintf("%s|%d|%d", animeID, season, episode)
}

func (a *AnimeVost) currentTime() time.Time {
	if a.now == nil {
		return time.Now()
	}
	return a.now()
}

func (a *AnimeVost) startCall(key, animeID string, season, episode int, fallbackTitle string) *animeVostCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.inflight == nil {
		a.inflight = map[string]*animeVostCall{}
	}
	if existing, ok := a.inflight[key]; ok {
		return existing
	}
	call := &animeVostCall{done: make(chan struct{})}
	a.inflight[key] = call
	go func() {
		chainCtx, cancel := context.WithTimeout(context.Background(), animeVostChainTimeout)
		defer cancel()
		options, err := a.fetchOptions(chainCtx, animeID, season, episode, fallbackTitle)
		a.mu.Lock()
		if err == nil && len(options) > 0 {
			a.storeStreamsLocked(key, options)
		}
		call.options, call.err = options, err
		delete(a.inflight, key)
		a.mu.Unlock()
		close(call.done)
	}()
	return call
}

func (a *AnimeVost) cachedStreams(key string) ([]streams.StreamOption, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, ok := a.streams[key]
	if !ok || !a.currentTime().Before(entry.expires) {
		return nil, false
	}
	return cloneRezkaOptions(entry.options), true
}

func (a *AnimeVost) storeStreamsLocked(key string, options []streams.StreamOption) {
	if a.streams == nil {
		a.streams = map[string]animeVostStreamEntry{}
	}
	now := a.currentTime()
	for existingKey, entry := range a.streams {
		if !now.Before(entry.expires) {
			delete(a.streams, existingKey)
		}
	}
	for len(a.streams) >= animeVostMaxCacheEntries {
		for existingKey := range a.streams {
			delete(a.streams, existingKey)
			break
		}
	}
	a.streams[key] = animeVostStreamEntry{
		options: cloneRezkaOptions(options),
		expires: now.Add(animeVostStreamTTL),
	}
}

func (a *AnimeVost) fetchOptions(ctx context.Context, animeID string, season, episode int, fallbackTitle string) ([]streams.StreamOption, error) {
	info, err := a.animeInfo(ctx, animeID)
	if err != nil {
		return nil, err
	}
	picked, err := pickAnimeVostEpisode(info.Episodes, season, episode)
	if err != nil {
		return nil, err
	}
	frameURL, err := a.animeFrameURL(picked)
	if err != nil {
		return nil, err
	}
	page, err := a.fetchFrame(ctx, frameURL)
	if err != nil {
		return nil, err
	}
	return a.buildOptions(info, picked, episode, fallbackTitle, page)
}

func (a *AnimeVost) animeInfo(ctx context.Context, animeID string) (animeVostInfo, error) {
	now := a.currentTime()
	a.mu.Lock()
	entry, ok := a.metadata[animeID]
	a.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry.info, nil
	}
	info, err := a.fetchInfo(ctx, animeID)
	if err != nil {
		return animeVostInfo{}, err
	}
	a.mu.Lock()
	a.storeMetadataLocked(animeID, info)
	a.mu.Unlock()
	return info, nil
}

func (a *AnimeVost) storeMetadataLocked(animeID string, info animeVostInfo) {
	if a.metadata == nil {
		a.metadata = map[string]animeVostMetadataEntry{}
	}
	now := a.currentTime()
	for key, entry := range a.metadata {
		if !now.Before(entry.expires) {
			delete(a.metadata, key)
		}
	}
	for len(a.metadata) >= animeVostMaxCacheEntries {
		for key := range a.metadata {
			delete(a.metadata, key)
			break
		}
	}
	a.metadata[animeID] = animeVostMetadataEntry{
		info:    info,
		expires: now.Add(animeVostMetadataTTL),
	}
}

func (a *AnimeVost) fetchInfo(ctx context.Context, animeID string) (animeVostInfo, error) {
	endpoint := strings.TrimRight(a.baseURL, "/") + "/animevost/api/v0.2/GetInfo/" + url.PathEscape(animeID)
	reqCtx, cancel := context.WithTimeout(ctx, animeVostRequestTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return animeVostInfo{}, errors.New("animevost: некорректный запрос API")
	}
	httpReq.Header.Set("User-Agent", animeVostAPIUserAgent)
	httpReq.Header.Set("Accept", "application/json")
	resp, err := a.http.Do(httpReq)
	if err != nil {
		return animeVostInfo{}, fmt.Errorf("animevost: API недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, animeVostMaxResponseBytes))
	if err != nil {
		return animeVostInfo{}, fmt.Errorf("animevost: чтение ответа API: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return animeVostInfo{}, fmt.Errorf("animevost: API HTTP %d", resp.StatusCode)
	}
	var payload animeVostInfoResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return animeVostInfo{}, fmt.Errorf("animevost: разбор ответа API: %w", err)
	}
	if len(payload.Data) == 0 {
		return animeVostInfo{}, fmt.Errorf("animevost: %w", streams.ErrNoMatch)
	}
	var chosen *animeVostInfoRecord
	for i := range payload.Data {
		rec := &payload.Data[i]
		if strings.TrimSpace(rec.Title) != "" ||
			strings.TrimSpace(string(rec.Series)) != "" ||
			firstNonEmpty(rec.Frame, rec.URL, rec.Player) != "" {
			chosen = rec
			break
		}
	}
	if chosen == nil {
		chosen = &payload.Data[0]
	}
	episodes := parseAnimeVostSeries(chosen.Series)
	if len(episodes) == 0 {
		if frameRef := firstNonEmpty(chosen.Frame, chosen.URL, chosen.Player); frameRef != "" {
			episodes = []animeVostEpisode{{Number: 1, Label: "Серия 1", FrameURL: frameRef}}
		}
	}
	if len(episodes) == 0 {
		return animeVostInfo{}, fmt.Errorf("animevost: %w", streams.ErrNoMatch)
	}
	return animeVostInfo{
		ID:       animeID,
		Title:    html.UnescapeString(strings.TrimSpace(chosen.Title)),
		Episodes: episodes,
	}, nil
}

// parseAnimeVostSeries understands all observed shapes of the API `series`
// field: a Python-repr single-quoted dict string (live API), a JSON object, a
// JSON array or a bare play id.
func parseAnimeVostSeries(raw json.RawMessage) []animeVostEpisode {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == `""` {
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			trimmed = strings.TrimSpace(text)
		}
	}
	if trimmed == "" || trimmed == "{}" || trimmed == "[]" {
		return nil
	}
	var episodes []animeVostEpisode
	switch {
	case strings.HasPrefix(trimmed, "{"):
		var object map[string]json.RawMessage
		if json.Unmarshal([]byte(trimmed), &object) == nil && len(object) > 0 {
			labels := make([]string, 0, len(object))
			for label := range object {
				labels = append(labels, label)
			}
			sort.SliceStable(labels, func(i, j int) bool {
				ni, nj := animeVostEpisodeNumber(labels[i]), animeVostEpisodeNumber(labels[j])
				if ni != nj {
					if ni == 0 {
						return false
					}
					if nj == 0 {
						return true
					}
					return ni < nj
				}
				return labels[i] < labels[j]
			})
			for index, label := range labels {
				playID := animeVostScalarString(object[label])
				if playID == "" {
					continue
				}
				number := animeVostEpisodeNumber(label)
				if number <= 0 {
					number = index + 1
				}
				episodes = append(episodes, animeVostEpisode{Number: number, Label: label, PlayID: playID})
			}
			if len(episodes) > 0 {
				return episodes
			}
		}
	case strings.HasPrefix(trimmed, "["):
		var list []json.RawMessage
		if json.Unmarshal([]byte(trimmed), &list) == nil && len(list) > 0 {
			for index, item := range list {
				playID := animeVostScalarString(item)
				if playID == "" {
					continue
				}
				episodes = append(episodes, animeVostEpisode{
					Number: index + 1,
					Label:  fmt.Sprintf("Серия %d", index+1),
					PlayID: playID,
				})
			}
			if len(episodes) > 0 {
				return episodes
			}
		}
	}
	for index, match := range reAnimeVostSeriesPair.FindAllStringSubmatch(trimmed, -1) {
		label := strings.TrimSpace(match[1])
		playID := strings.TrimSpace(match[2])
		if playID == "" {
			continue
		}
		number := animeVostEpisodeNumber(label)
		if number <= 0 {
			number = index + 1
		}
		episodes = append(episodes, animeVostEpisode{Number: number, Label: label, PlayID: playID})
	}
	if len(episodes) == 0 {
		if playID := strings.Trim(strings.TrimSpace(trimmed), `'"`); reAnimeVostID.MatchString(playID) {
			episodes = append(episodes, animeVostEpisode{Number: 1, Label: "Серия 1", PlayID: playID})
		}
	}
	sort.SliceStable(episodes, func(i, j int) bool { return episodes[i].Number < episodes[j].Number })
	return episodes
}

func animeVostScalarString(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	if strings.HasPrefix(trimmed, `"`) || strings.HasPrefix(trimmed, "`") {
		return strings.Trim(trimmed, `"'`)
	}
	return trimmed
}

func animeVostEpisodeNumber(label string) int {
	match := reAnimeVostEpisodeNum.FindString(label)
	if match == "" {
		return 0
	}
	number, err := strconv.Atoi(match)
	if err != nil {
		return 0
	}
	return number
}

func pickAnimeVostEpisode(episodes []animeVostEpisode, season, episode int) (animeVostEpisode, error) {
	if len(episodes) == 0 {
		return animeVostEpisode{}, fmt.Errorf("animevost: серии не найдены: %w", streams.ErrNoMatch)
	}
	if season > 1 {
		return animeVostEpisode{}, fmt.Errorf("animevost: сезон %d не найден: %w", season, streams.ErrNoMatch)
	}
	if episode > 0 {
		for _, ep := range episodes {
			if ep.Number == episode {
				return ep, nil
			}
		}
		return animeVostEpisode{}, fmt.Errorf("animevost: серия %d не найдена: %w", episode, streams.ErrNoMatch)
	}
	return episodes[0], nil
}

func (a *AnimeVost) animeFrameURL(ep animeVostEpisode) (string, error) {
	playerBase := a.playerBase
	if playerBase == "" {
		playerBase = a.baseURL
	}
	if ep.FrameURL != "" {
		joined := joinURL(playerBase, ep.FrameURL)
		validated, err := validateEmbedURL(joined, playerBase)
		if err != nil {
			return "", fmt.Errorf("animevost: ссылка на плеер: %w", err)
		}
		return validated, nil
	}
	if ep.PlayID == "" {
		return "", fmt.Errorf("animevost: не найден идентификатор видео: %w", streams.ErrNoMatch)
	}
	raw := strings.TrimRight(playerBase, "/") + "/frame5.php?play=" + url.QueryEscape(ep.PlayID)
	validated, err := validateEmbedURL(raw, playerBase)
	if err != nil {
		return "", fmt.Errorf("animevost: ссылка на плеер: %w", err)
	}
	return validated, nil
}

func (a *AnimeVost) fetchFrame(ctx context.Context, frameURL string) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, animeVostRequestTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, frameURL, nil)
	if err != nil {
		return "", errors.New("animevost: некорректный запрос страницы плеера")
	}
	playerBase := a.playerBase
	if playerBase == "" {
		playerBase = a.baseURL
	}
	httpReq.Header.Set("User-Agent", animeVostBrowserUserAgent)
	httpReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	httpReq.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	httpReq.Header.Set("Referer", strings.TrimRight(playerBase, "/")+"/")
	resp, err := a.http.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("animevost: плеер недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, animeVostMaxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("animevost: чтение страницы плеера: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("animevost: плеер HTTP %d", resp.StatusCode)
	}
	return string(body), nil
}

func parseAnimeVostPlayerFiles(page string) []string {
	var out []string
	for _, match := range reAnimeVostPlayerFile.FindAllStringSubmatch(page, -1) {
		if len(match) != 2 {
			continue
		}
		var decoded string
		if err := json.Unmarshal([]byte(`"`+match[1]+`"`), &decoded); err != nil {
			continue
		}
		decoded = strings.TrimSpace(decoded)
		if decoded == "" || !strings.Contains(decoded, "http") {
			// Skip concatenated JS expressions such as `"[SD]"+mlink+...`.
			continue
		}
		out = append(out, decoded)
	}
	return out
}

func (a *AnimeVost) buildOptions(info animeVostInfo, ep animeVostEpisode, requestedEpisode int, fallbackTitle, page string) ([]streams.StreamOption, error) {
	files := parseAnimeVostPlayerFiles(page)
	if len(files) == 0 {
		return nil, fmt.Errorf("animevost: плеер не вернул ссылки на поток: %w", streams.ErrNoMatch)
	}
	links := parseRezkaLinks(strings.Join(files, ","))
	if len(links) == 0 {
		return nil, fmt.Errorf("animevost: плеер не вернул ссылки на поток: %w", streams.ErrNoMatch)
	}
	now := a.currentTime()
	validationBase := a.playerBase
	if validationBase == "" {
		validationBase = a.baseURL
	}
	title := strings.TrimSpace(html.UnescapeString(info.Title))
	if title == "" {
		title = strings.TrimSpace(fallbackTitle)
	}
	if title == "" {
		title = animeVostProviderName
	}
	if ep.Number > 0 && (len(info.Episodes) > 1 || requestedEpisode > 0) {
		title = fmt.Sprintf("%s — серия %d", title, ep.Number)
	}
	type animeVostCandidate struct {
		quality   string
		primary   string
		fallbacks []string
	}
	var candidates []animeVostCandidate
	primarySet := map[string]bool{}
	for _, link := range links {
		primary := ""
		var fallbacks []string
		for _, raw := range append([]string{link.url}, link.fallbacks...) {
			if !isPlayableURL(raw) || animeVostURLExpired(raw, now) {
				continue
			}
			validated, err := validateEmbedURL(raw, validationBase)
			if err != nil {
				continue
			}
			if primary == "" {
				primary = validated
				continue
			}
			if validated == primary || animeVostStringInSlice(fallbacks, validated) {
				continue
			}
			fallbacks = append(fallbacks, validated)
		}
		if primary == "" || primarySet[primary] {
			continue
		}
		primarySet[primary] = true
		candidates = append(candidates, animeVostCandidate{quality: link.quality, primary: primary, fallbacks: fallbacks})
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("animevost: нет валидных ссылок потоков: %w", streams.ErrNoMatch)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		ri, rj := qualityRank(candidates[i].quality), qualityRank(candidates[j].quality)
		if ri != rj {
			return ri > rj
		}
		return candidates[i].primary < candidates[j].primary
	})
	options := make([]streams.StreamOption, 0, len(candidates))
	for index, candidate := range candidates {
		sourceID := fmt.Sprintf("%s:%s:%s:%s:%d", a.id, info.ID, ep.PlayID, candidate.quality, index)
		opt, ok := option(animeVostProviderName, sourceID, title, candidate.quality, candidate.primary, animeVostVoiceStudio, false)
		if !ok {
			continue
		}
		for _, fallback := range candidate.fallbacks {
			if fallback == candidate.primary || primarySet[fallback] || animeVostStringInSlice(opt.FallbackURLs, fallback) {
				continue
			}
			opt.FallbackURLs = append(opt.FallbackURLs, fallback)
		}
		options = append(options, opt)
		if len(options) >= animeVostMaxOptions {
			break
		}
	}
	if len(options) == 0 {
		return nil, fmt.Errorf("animevost: нет валидных ссылок потоков: %w", streams.ErrNoMatch)
	}
	return options, nil
}

func animeVostURLExpired(raw string, now time.Time) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return true
	}
	value := strings.TrimSpace(parsed.Query().Get("time"))
	if value == "" {
		return false
	}
	ts, err := strconv.ParseInt(value, 10, 64)
	if err != nil || ts <= 0 {
		return false
	}
	return now.Unix() > ts+int64(animeVostExpirySkew/time.Second)
}

func animeVostStringInSlice(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
