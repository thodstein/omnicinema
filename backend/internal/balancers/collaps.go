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
	"sync"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// Collaps is a balancer adapter for the Collaps catalog/embed API.
// List endpoints (base_url + mirrors), the rotating embed host pool
// (embed_host + embed_hosts), Origin header and token come from the manifest
// and env (COLLAPS_TOKEN); response formats were verified against live embeds
// (api.datavex.ws / api.luxembd.ws / ... /embed/movie|kp|imdb) and the current
// lampac-nextgen/alpac_source implementations.
type Collaps struct {
	id         string
	baseURLs   []string
	embedHosts []string
	origin     string
	token      string
	http       *http.Client
	categories []string

	mu            sync.Mutex
	preferredList int
}

// CollapsOptions declares the manifest-driven Collaps configuration.
type CollapsOptions struct {
	BaseURL    string
	Mirrors    []string
	EmbedHost  string
	EmbedHosts []string
	Origin     string
	Token      string
	ID         string
	HTTP       *http.Client
}

const (
	collapsBrowserUA          = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	collapsSecChUA            = `"Chromium";v="142", "Google Chrome";v="142", "Not_A Brand";v="99"`
	maxCollapsEmbedCandidates = 10
	collapsListAttemptTimeout = 2 * time.Second
	collapsMasterProbeTimeout = 2 * time.Second
	collapsMasterProbeLimit   = 256 << 10
)

// NewCollapsWithOptions creates a Collaps balancer adapter from the full
// manifest entry (list mirrors and rotating embed host pool included).
func NewCollapsWithOptions(opts CollapsOptions) *Collaps {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = "collaps_adapter"
	}
	httpClient := opts.HTTP
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	baseURLs := buildCollapsURLList(opts.BaseURL, opts.Mirrors)
	base := ""
	if len(baseURLs) > 0 {
		base = baseURLs[0]
	}
	// Redirect guard shared with all adapters: a redirect hop into a local or
	// private address must never be followed (embeds/master playlists are
	// upstream-controlled).
	httpClient = newRedirectValidatingClient(httpClient, base)
	return &Collaps{
		id:         id,
		baseURLs:   baseURLs,
		embedHosts: buildCollapsEmbedHosts(opts.EmbedHost, opts.EmbedHosts),
		origin:     strings.TrimRight(strings.TrimSpace(opts.Origin), "/"),
		token:      strings.TrimSpace(opts.Token),
		http:       httpClient,
	}
}

// NewCollaps keeps the legacy single-embed-host constructor used by existing
// callers/tests; the host joins the pool as a fallback.
func NewCollaps(baseURL, embedHost, origin, token, id string, httpClient *http.Client) *Collaps {
	return NewCollapsWithOptions(CollapsOptions{
		BaseURL:   baseURL,
		EmbedHost: embedHost,
		Origin:    origin,
		Token:     token,
		ID:        id,
		HTTP:      httpClient,
	})
}

func buildCollapsURLList(baseURL string, mirrors []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, raw := range append([]string{baseURL}, mirrors...) {
		trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
		if trimmed == "" || seen[strings.ToLower(trimmed)] {
			continue
		}
		seen[strings.ToLower(trimmed)] = true
		out = append(out, trimmed)
	}
	return out
}

// buildCollapsEmbedHosts builds the ordered embed-host pool. Manifest
// embed_hosts come first, then the legacy embed_host if it is not a duplicate.
func buildCollapsEmbedHosts(embedHost string, embedHosts []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, raw := range append(append([]string{}, embedHosts...), embedHost) {
		trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
		if trimmed == "" || seen[strings.ToLower(trimmed)] {
			continue
		}
		seen[strings.ToLower(trimmed)] = true
		out = append(out, trimmed)
	}
	return out
}

// ID implements streams.Balancer.
func (c *Collaps) ID() string { return c.id }

// SetCategories applies the declarative categories from the manifest.
func (c *Collaps) SetCategories(categories []string) {
	c.categories = normalizeCategories(categories)
}

// AppliesTo restricts Collaps to its manifest video categories.
func (c *Collaps) AppliesTo(req streams.ResolveRequest) bool {
	if len(c.categories) > 0 {
		return categoryAllows(req, c.categories...)
	}
	return categoryAllows(req, "movies", "series", "kids")
}

// Search implements streams.Balancer.
func (c *Collaps) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return c.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type collapsSearchItem struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	OriginName  string `json:"origin_name"`
	Year        int    `json:"year"`
	IframeURL   string `json:"iframe_url"`
	KinopoiskID string `json:"kinopoisk_id"`
	IMDBID      string `json:"imdb_id"`
}

type collapsSearchRoot struct {
	Results []collapsSearchItem `json:"results"`
}

type collapsSeason struct {
	Season   int              `json:"season"`
	Episodes []collapsEpisode `json:"episodes"`
}

type collapsEpisode struct {
	Episode string `json:"episode"`
	HLS     string `json:"hls"`
	Dash    string `json:"dash"`
	Dasha   string `json:"dasha"`
	Audio   struct {
		Names []string `json:"names"`
	} `json:"audio"`
	CC []struct {
		URL  string `json:"url"`
		Name string `json:"name"`
	} `json:"cc"`
}

// collapsHTTPError carries the upstream HTTP status code without the request
// URL (which contains the API token).
type collapsHTTPError struct {
	Status int
}

func (e *collapsHTTPError) Error() string {
	return fmt.Sprintf("HTTP %d", e.Status)
}

// SearchRequest implements streams.RequestBalancer.
func (c *Collaps) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if c.token == "" {
		return nil, fmt.Errorf("COLLAPS_TOKEN не задан")
	}
	if len(c.baseURLs) == 0 {
		return nil, fmt.Errorf("collaps: base_url не задан в манифесте")
	}
	title := firstNonEmpty(req.Title, req.OriginalTitle, req.IMDBID)
	if title == "" {
		return nil, fmt.Errorf("collaps: пустой запрос")
	}
	root, err := c.searchList(ctx, title)
	if err != nil {
		return nil, err
	}
	if len(root.Results) == 0 {
		return nil, fmt.Errorf("collaps: %w", streams.ErrNoMatch)
	}
	item, ok := pickCollapsItem(root.Results, req)
	if !ok {
		return nil, fmt.Errorf("collaps: %w по названию", streams.ErrNoMatch)
	}
	embedURLs := c.embedCandidates(item, req)
	if len(embedURLs) == 0 {
		return nil, fmt.Errorf("collaps: не удалось определить ссылку embed")
	}
	var lastErr error
	for _, embedURL := range embedURLs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fetched, err := c.get(ctx, embedURL, "text/html")
		if err != nil {
			lastErr = fmt.Errorf("collaps: embed: %w", err)
			continue
		}
		if strings.TrimSpace(fetched) == "" {
			lastErr = fmt.Errorf("collaps: пустой embed")
			continue
		}
		options, parseErr := c.parseEmbed(ctx, fetched, item, req)
		if parseErr == nil && len(options) > 0 {
			return options, nil
		}
		if parseErr != nil {
			lastErr = parseErr
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("collaps: embed недоступен")
}

// searchList queries the primary list endpoint and its mirrors. Network
// errors, non-2xx answers and non-JSON bodies fail over to the next domain;
// the last working domain is remembered to avoid hammering a dead mirror.
func (c *Collaps) searchList(ctx context.Context, title string) (collapsSearchRoot, error) {
	params := url.Values{}
	params.Set("token", c.token)
	params.Set("name", title)
	params.Set("limit", "12")
	query := params.Encode()
	var lastErr error
	for _, idx := range c.listOrder() {
		if err := ctx.Err(); err != nil {
			if lastErr != nil {
				return collapsSearchRoot{}, lastErr
			}
			return collapsSearchRoot{}, err
		}
		base := c.baseURLs[idx]
		attemptCtx, cancel := context.WithTimeout(ctx, collapsListAttemptTimeout)
		body, err := c.get(attemptCtx, base+"/list?"+query, "application/json")
		cancel()
		if err != nil {
			lastErr = fmt.Errorf("collaps: список: %w", err)
			if ctx.Err() != nil {
				return collapsSearchRoot{}, lastErr
			}
			continue
		}
		var root collapsSearchRoot
		if err := json.Unmarshal([]byte(body), &root); err != nil {
			lastErr = fmt.Errorf("collaps: разбор списка: %w", err)
			continue
		}
		c.setPreferredList(idx)
		return root, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("collaps: список недоступен")
	}
	return collapsSearchRoot{}, lastErr
}

func (c *Collaps) listOrder() []int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(c.baseURLs)
	out := make([]int, 0, n)
	if n == 0 {
		return out
	}
	start := c.preferredList
	if start < 0 || start >= n {
		start = 0
	}
	for i := 0; i < n; i++ {
		out = append(out, (start+i)%n)
	}
	return out
}

func (c *Collaps) setPreferredList(idx int) {
	c.mu.Lock()
	c.preferredList = idx
	c.mu.Unlock()
}

func (c *Collaps) primaryBaseURL() string {
	if len(c.baseURLs) == 0 {
		return ""
	}
	return c.baseURLs[0]
}

func pickCollapsItem(items []collapsSearchItem, req streams.ResolveRequest) (collapsSearchItem, bool) {
	if imdb := normalizeIMDBDigits(req.IMDBID); imdb != "" {
		for _, item := range items {
			if candidate := normalizeIMDBDigits(item.IMDBID); candidate != "" && candidate == imdb {
				return item, true
			}
		}
	}
	if req.KPID > 0 {
		want := strconv.Itoa(req.KPID)
		for _, item := range items {
			if strings.TrimSpace(item.KinopoiskID) == want {
				return item, true
			}
		}
	}
	yearMatch := func(item collapsSearchItem) bool {
		if req.Year <= 0 {
			return true
		}
		if item.Year == req.Year {
			return true
		}
		return item.Year != 0 && absInt(item.Year-req.Year) <= 1
	}
	for _, item := range items {
		nameMatches := titlesMatch(item.Name, req.Title, req.OriginalTitle) || titlesMatch(item.OriginName, req.Title, req.OriginalTitle)
		if nameMatches && yearMatch(item) {
			return item, true
		}
	}
	return collapsSearchItem{}, false
}

var reIMDBDigits = regexp.MustCompile(`(?i)^(?:tt)?(\d{4,12})$`)

// normalizeIMDBDigits turns "tt0133093" into "0133093" (leading zeros are
// preserved, the optional "tt" prefix is dropped) for /embed/imdb/{id}.
func normalizeIMDBDigits(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	match := reIMDBDigits.FindStringSubmatch(raw)
	if len(match) != 2 {
		return ""
	}
	return match[1]
}

// tokenHosts returns the configured base/mirror and embed-host hostnames that
// may receive the Collaps API token. Upstream iframe_url values on foreign
// hosts must never receive the token.
func (c *Collaps) tokenHosts() map[string]bool {
	hosts := make(map[string]bool)
	add := func(raw string) {
		parsed, err := url.Parse(strings.TrimSpace(raw))
		if err != nil {
			return
		}
		host := normalizeTargetHost(parsed.Hostname())
		if host != "" {
			hosts[host] = true
		}
	}
	for _, base := range c.baseURLs {
		add(base)
	}
	for _, host := range c.embedHosts {
		add(host)
	}
	return hosts
}

func (c *Collaps) embedCandidates(item collapsSearchItem, req streams.ResolveRequest) []string {
	out := make([]string, 0, maxCollapsEmbedCandidates)
	allowedTokenHosts := c.tokenHosts()
	add := func(raw string) {
		if len(out) >= maxCollapsEmbedCandidates {
			return
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		if strings.HasPrefix(raw, "//") {
			raw = "https:" + raw
		}
		if !isPlayableURL(raw) {
			return
		}
		validated, err := validateEmbedURL(raw, c.primaryBaseURL())
		if err != nil {
			return
		}
		raw = validated
		if c.token != "" && !strings.Contains(raw, "token=") {
			if parsed, parseErr := url.Parse(raw); parseErr == nil && allowedTokenHosts[normalizeTargetHost(parsed.Hostname())] {
				raw = withQueryParam(raw, "token", c.token)
			}
		}
		for _, existing := range out {
			if existing == raw {
				return
			}
		}
		out = append(out, raw)
	}

	// 1. The API-provided iframe_url first. Its host is chosen upstream, so
	// the token is attached only when it matches the configured host pool.
	add(item.IframeURL)

	iframePath := ""
	if parsed, err := url.Parse(strings.TrimSpace(item.IframeURL)); err == nil {
		iframePath = parsed.Path
	}

	// 2. Every manifest embed host: the iframe_url path plus the canonical
	// /embed/movie/{id} path.
	for _, host := range c.embedHosts {
		if iframePath != "" {
			add(host + iframePath)
		}
		if item.ID > 0 {
			add(fmt.Sprintf("%s/embed/movie/%d", host, item.ID))
		}
	}

	// 3. Direct identifier embeds (IMDB without the "tt" prefix, Kinopoisk id)
	// on the same live host pool.
	imdbDigits := normalizeIMDBDigits(req.IMDBID)
	if imdbDigits == "" {
		imdbDigits = normalizeIMDBDigits(item.IMDBID)
	}
	if imdbDigits != "" {
		for _, host := range c.embedHosts {
			add(host + "/embed/imdb/" + imdbDigits)
		}
	}
	kpID := req.KPID
	if kpID <= 0 {
		if parsed, err := strconv.Atoi(strings.TrimSpace(item.KinopoiskID)); err == nil {
			kpID = parsed
		}
	}
	if kpID > 0 {
		for _, host := range c.embedHosts {
			add(fmt.Sprintf("%s/embed/kp/%d", host, kpID))
		}
	}
	return out
}

var (
	reCollapsMakePlayer = regexp.MustCompile(`makePlayer\(\{`)
	reCollapsHLS        = regexp.MustCompile(`(?s)hls:\s*"([^"]+)"`)
	reCollapsDash       = regexp.MustCompile(`(?s)dasha?:\s*"([^"]+)"`)
	reCollapsAudio      = regexp.MustCompile(`(?s)audio:\s*\{\s*"names"\s*:\s*\[([^\]]*)\]`)
)

func (c *Collaps) parseEmbed(ctx context.Context, html string, item collapsSearchItem, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	normalizedHTML := strings.ReplaceAll(html, `\u0026`, "&")
	normalizedHTML = strings.ReplaceAll(normalizedHTML, `\u003d`, "=")
	normalizedHTML = strings.ReplaceAll(normalizedHTML, `\/`, "/")
	baseTitle := firstNonEmpty(item.Name, item.OriginName, req.Title)

	if idx := strings.Index(normalizedHTML, "seasons:"); idx >= 0 {
		start := strings.Index(normalizedHTML[idx:], "[")
		if start >= 0 {
			start += idx
			end := matchingBracket(normalizedHTML, start)
			if end > start {
				var seasons []collapsSeason
				if err := json.Unmarshal([]byte(normalizedHTML[start:end+1]), &seasons); err == nil && len(seasons) > 0 {
					return c.serialOptions(ctx, seasons, item, baseTitle, req)
				}
			}
		}
	}

	loc := reCollapsMakePlayer.FindStringIndex(normalizedHTML)
	if len(loc) != 2 {
		return nil, fmt.Errorf("collaps: не найдены данные плеера")
	}
	content := normalizedHTML[loc[1]:]
	hls := normalizeCollapsURL(firstMatch(reCollapsHLS, content))
	dash := normalizeCollapsURL(firstMatch(reCollapsDash, content))
	streamURL := hls
	if streamURL == "" {
		streamURL = dash
	}
	if streamURL == "" {
		return nil, fmt.Errorf("collaps: в embed нет потока")
	}
	validatedStream, validateErr := validateEmbedURL(streamURL, c.primaryBaseURL())
	if validateErr != nil {
		return nil, fmt.Errorf("collaps: некорректный URL потока: %w", validateErr)
	}
	streamURL = validatedStream
	voice := "Русский дубляж"
	if raw := firstMatch(reCollapsAudio, content); raw != "" {
		if names := parseJSONStrings("[" + raw + "]"); len(names) > 0 {
			voice = strings.Join(names, ", ")
		}
	}
	hasSubs := strings.Contains(content, "cc:") || strings.Contains(content, "cc :")
	quality := c.refineStreamQuality(ctx, streamURL, qualityFromURL(streamURL))
	if opt, ok := option(c.id, fmt.Sprintf("%s:collaps:%d:movie", c.id, item.ID), baseTitle+" — "+voice, quality, streamURL, voice, hasSubs); ok {
		opt.Headers = c.streamHeaders()
		return []streams.StreamOption{opt}, nil
	}
	return nil, fmt.Errorf("collaps: некорректный URL потока")
}

func (c *Collaps) serialOptions(ctx context.Context, seasons []collapsSeason, item collapsSearchItem, baseTitle string, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	sort.SliceStable(seasons, func(i, j int) bool { return seasons[i].Season < seasons[j].Season })
	chosen := seasons[0]
	if req.Season > 0 {
		found := false
		for _, season := range seasons {
			if season.Season == req.Season {
				chosen = season
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("collaps: сезон %d не найден", req.Season)
		}
	}
	if len(chosen.Episodes) == 0 {
		return nil, fmt.Errorf("collaps: в сезоне нет серий")
	}
	sortedEpisodes := append([]collapsEpisode(nil), chosen.Episodes...)
	sort.SliceStable(sortedEpisodes, func(i, j int) bool {
		return episodeNumber(sortedEpisodes[i].Episode) < episodeNumber(sortedEpisodes[j].Episode)
	})
	episode := sortedEpisodes[0]
	if req.Episode > 0 {
		found := false
		for _, candidate := range sortedEpisodes {
			if episodeNumber(candidate.Episode) == req.Episode || strings.TrimSpace(candidate.Episode) == strconv.Itoa(req.Episode) {
				episode = candidate
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("collaps: серия %d не найдена", req.Episode)
		}
	}
	streamURL := normalizeCollapsURL(firstNonEmpty(episode.HLS, episode.Dasha, episode.Dash))
	if streamURL == "" {
		return nil, fmt.Errorf("collaps: у серии нет потока")
	}
	validatedStream, validateErr := validateEmbedURL(streamURL, c.primaryBaseURL())
	if validateErr != nil {
		return nil, fmt.Errorf("collaps: некорректный URL потока: %w", validateErr)
	}
	streamURL = validatedStream
	voice := strings.Join(nonEmptyStrings(episode.Audio.Names), ", ")
	if voice == "" {
		voice = "Русский дубляж"
	}
	episodeNum := episodeNumber(episode.Episode)
	title := fmt.Sprintf("%s — сезон %d, серия %d", baseTitle, chosen.Season, episodeNum)
	if episodeNum == 0 {
		title = fmt.Sprintf("%s — сезон %d, серия %s", baseTitle, chosen.Season, strings.TrimSpace(episode.Episode))
	}
	sourceID := fmt.Sprintf("%s:collaps:%d:s%d:e%s", c.id, item.ID, chosen.Season, strings.TrimSpace(episode.Episode))
	quality := c.refineStreamQuality(ctx, streamURL, qualityFromURL(streamURL))
	opt, ok := option(c.id, sourceID, title, quality, streamURL, voice, len(episode.CC) > 0)
	if !ok {
		return nil, fmt.Errorf("collaps: некорректный URL потока серии")
	}
	opt.Headers = c.streamHeaders()
	return []streams.StreamOption{opt}, nil
}

var reCollapsResolution = regexp.MustCompile(`(?im)RESOLUTION=\d+x(\d+)`)

// parseMasterPlaylistQuality extracts the highest video height advertised by
// an HLS master playlist and maps it to the StreamOption quality enum.
func parseMasterPlaylistQuality(body []byte) string {
	best := 0
	for _, match := range reCollapsResolution.FindAllSubmatch(body, -1) {
		height, err := strconv.Atoi(string(match[1]))
		if err != nil {
			continue
		}
		if height > best {
			best = height
		}
	}
	switch {
	case best <= 0:
		return ""
	case best >= 2160:
		return "4K"
	case best >= 1080:
		return "1080p"
	case best >= 720:
		return "720p"
	default:
		return "SD"
	}
}

// refineStreamQuality resolves the real quality of a master.m3u8 URL from its
// EXT-X-STREAM-INF RESOLUTION attributes. Best-effort: any error or timeout
// keeps the URL-derived quality, and the probe is bounded to one small request.
func (c *Collaps) refineStreamQuality(ctx context.Context, streamURL, current string) string {
	if current != "SD" && current != "Auto" {
		return current
	}
	if !strings.Contains(strings.ToLower(streamURL), ".m3u8") {
		return current
	}
	// Defense in depth: never send a probe to a local/private target even if
	// the stream URL bypassed the embed validation above.
	if _, err := validateEmbedURL(streamURL, c.primaryBaseURL()); err != nil {
		return current
	}
	probeCtx, cancel := context.WithTimeout(ctx, collapsMasterProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, streamURL, nil)
	if err != nil {
		return current
	}
	for key, value := range c.streamHeaders() {
		req.Header.Set(key, value)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return current
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return current
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, collapsMasterProbeLimit))
	if err != nil {
		return current
	}
	if quality := parseMasterPlaylistQuality(body); quality != "" {
		return quality
	}
	return current
}

// collapsHeaders builds the browser header set shared by the embed/list
// requests and the player stream headers (the CDN binds URLs to the UA).
func collapsHeaders(accept, fetchSite, origin string) map[string]string {
	headers := map[string]string{
		"User-Agent":         collapsBrowserUA,
		"Accept":             accept,
		"Cache-Control":      "no-cache",
		"Pragma":             "no-cache",
		"DNT":                "1",
		"sec-ch-ua":          collapsSecChUA,
		"sec-ch-ua-mobile":   "?0",
		"sec-ch-ua-platform": `"Windows"`,
		"Priority":           "u=0, i",
		"sec-fetch-dest":     "empty",
		"sec-fetch-mode":     "cors",
		"sec-fetch-site":     fetchSite,
	}
	if origin != "" {
		headers["Origin"] = origin
		headers["Referer"] = origin + "/"
	}
	return headers
}

func (c *Collaps) get(ctx context.Context, rawURL, accept string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	// Embed servers require the full browser header set; bare Origin/Referer
	// requests are answered with HTTP 422.
	for key, value := range collapsHeaders(accept, "same-origin", c.origin) {
		req.Header.Set(key, value)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", c.requestError(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", fmt.Errorf("collaps: чтение ответа: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", &collapsHTTPError{Status: resp.StatusCode}
	}
	return string(body), nil
}

// collapsRequestError carries a sanitized transport error message while
// preserving errors.Is/As on the wrapped cause (context deadlines etc.).
type collapsRequestError struct {
	msg   string
	cause error
}

func (e *collapsRequestError) Error() string { return e.msg }
func (e *collapsRequestError) Unwrap() error { return e.cause }

// requestError keeps transport errors useful without leaking the API token
// that is part of the upstream list URL (url.Error.Error() embeds the URL).
func (c *Collaps) requestError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		cause := context.Canceled
		if errors.Is(err, context.DeadlineExceeded) {
			cause = context.DeadlineExceeded
		}
		return &collapsRequestError{msg: "collaps: запрос не выполнен: " + cause.Error(), cause: cause}
	}
	msg := err.Error()
	if c.token != "" {
		msg = strings.ReplaceAll(msg, c.token, "***")
		msg = strings.ReplaceAll(msg, url.QueryEscape(c.token), "***")
	}
	return &collapsRequestError{msg: "collaps: запрос не выполнен: " + msg, cause: err}
}

func (c *Collaps) streamHeaders() map[string]string {
	return collapsHeaders("*/*", "cross-site", c.origin)
}

func normalizeCollapsURL(raw string) string {
	raw = strings.TrimSpace(raw)
	for _, variant := range decodeVariants(raw) {
		if isPlayableURL(variant) {
			return variant
		}
	}
	return ""
}

func matchingBracket(text string, openIndex int) int {
	depth := 0
	inString := false
	escaped := false
	for i := openIndex; i < len(text); i++ {
		ch := text[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inString {
			escaped = true
			continue
		}
		if ch == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch ch {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func parseJSONStrings(raw string) []string {
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil
	}
	return nonEmptyStrings(values)
}

func nonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if v := strings.TrimSpace(value); v != "" {
			out = append(out, v)
		}
	}
	return out
}

var reDigits = regexp.MustCompile(`\d+`)

func episodeNumber(raw string) int {
	digits := reDigits.FindString(strings.TrimSpace(raw))
	if digits == "" {
		return 0
	}
	n, _ := strconv.Atoi(digits)
	return n
}
