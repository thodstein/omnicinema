package balancers

import (
	"context"
	"encoding/json"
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

// Collaps is a balancer adapter for the Collaps catalog/embed API
// (https://api.bhcesh.me + rotating embed hosts such as api.luxembd.ws /
// api.datavex.ws). Endpoints, Origin header and token come from the manifest
// and env (COLLAPS_TOKEN); response formats verified against live embeds and
// the current lampac-nextgen/alpac_source implementations.
type Collaps struct {
	id         string
	baseURL    string
	embedHost  string
	origin     string
	token      string
	http       *http.Client
	categories []string
}

// NewCollaps creates a Collaps balancer adapter.
func NewCollaps(baseURL, embedHost, origin, token, id string, httpClient *http.Client) *Collaps {
	if strings.TrimSpace(id) == "" {
		id = "collaps_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Collaps{
		id:        id,
		baseURL:   strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		embedHost: strings.TrimRight(strings.TrimSpace(embedHost), "/"),
		origin:    strings.TrimRight(strings.TrimSpace(origin), "/"),
		token:     strings.TrimSpace(token),
		http:      httpClient,
	}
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

// SearchRequest implements streams.RequestBalancer.
func (c *Collaps) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if c.token == "" {
		return nil, fmt.Errorf("COLLAPS_TOKEN не задан")
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("collaps: base_url не задан в манифесте")
	}
	title := firstNonEmpty(req.Title, req.OriginalTitle, req.IMDBID)
	if title == "" {
		return nil, fmt.Errorf("collaps: пустой запрос")
	}
	params := url.Values{}
	params.Set("token", c.token)
	params.Set("name", title)
	params.Set("limit", "12")
	endpoint := c.baseURL + "/list?" + params.Encode()
	body, err := c.get(ctx, endpoint, "application/json")
	if err != nil {
		return nil, err
	}
	var root collapsSearchRoot
	if err := json.Unmarshal([]byte(body), &root); err != nil {
		return nil, fmt.Errorf("collaps: разбор списка: %w", err)
	}
	if len(root.Results) == 0 {
		return nil, fmt.Errorf("collaps: %w", streams.ErrNoMatch)
	}
	item, ok := pickCollapsItem(root.Results, req)
	if !ok {
		return nil, fmt.Errorf("collaps: %w по названию", streams.ErrNoMatch)
	}
	embedURLs := c.embedCandidates(item)
	if len(embedURLs) == 0 {
		return nil, fmt.Errorf("collaps: не удалось определить ссылку embed")
	}
	var html string
	var lastErr error
	for _, embedURL := range embedURLs {
		fetched, err := c.get(ctx, embedURL, "text/html")
		if err == nil && strings.TrimSpace(fetched) != "" {
			html = fetched
			break
		}
		lastErr = err
	}
	if html == "" {
		if lastErr != nil {
			return nil, fmt.Errorf("collaps: embed недоступен: %w", lastErr)
		}
		return nil, fmt.Errorf("collaps: пустой embed")
	}
	return c.parseEmbed(html, item, req)
}

func pickCollapsItem(items []collapsSearchItem, req streams.ResolveRequest) (collapsSearchItem, bool) {
	imdb := strings.TrimSpace(req.IMDBID)
	if imdb != "" {
		for _, item := range items {
			if strings.EqualFold(strings.TrimSpace(item.IMDBID), imdb) {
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

func (c *Collaps) embedCandidates(item collapsSearchItem) []string {
	var out []string
	add := func(raw string) {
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
		validated, err := validateEmbedURL(raw, c.baseURL)
		if err != nil {
			return
		}
		raw = validated
		if c.token != "" && !strings.Contains(raw, "token=") {
			raw = withQueryParam(raw, "token", c.token)
		}
		for _, existing := range out {
			if existing == raw {
				return
			}
		}
		out = append(out, raw)
	}
	// The manifest host is the live embed endpoint; bhcesh.me rotates
	// iframe_url hosts and now often returns a dead host (api.datavex.ws),
	// so try the configured host first to avoid wasting the resolve deadline.
	if item.ID > 0 && c.embedHost != "" {
		add(fmt.Sprintf("%s/embed/movie/%d", c.embedHost, item.ID))
	}
	add(item.IframeURL)
	if parsed, err := url.Parse(strings.TrimSpace(item.IframeURL)); err == nil && parsed.Host != "" {
		if path := parsed.Path; path != "" && c.embedHost != "" {
			add(c.embedHost + path)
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

func (c *Collaps) parseEmbed(html string, item collapsSearchItem, req streams.ResolveRequest) ([]streams.StreamOption, error) {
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
					return c.serialOptions(seasons, item, baseTitle, req)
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
	voice := "Русский дубляж"
	if raw := firstMatch(reCollapsAudio, content); raw != "" {
		if names := parseJSONStrings("[" + raw + "]"); len(names) > 0 {
			voice = strings.Join(names, ", ")
		}
	}
	hasSubs := strings.Contains(content, "cc:") || strings.Contains(content, "cc :")
	if opt, ok := option(c.id, fmt.Sprintf("%s:collaps:%d:movie", c.id, item.ID), baseTitle+" — "+voice, qualityFromURL(streamURL), streamURL, voice, hasSubs); ok {
		opt.Headers = c.streamHeaders()
		return []streams.StreamOption{opt}, nil
	}
	return nil, fmt.Errorf("collaps: некорректный URL потока")
}

func (c *Collaps) serialOptions(seasons []collapsSeason, item collapsSearchItem, baseTitle string, req streams.ResolveRequest) ([]streams.StreamOption, error) {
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
	opt, ok := option(c.id, sourceID, title, qualityFromURL(streamURL), streamURL, voice, len(episode.CC) > 0)
	if !ok {
		return nil, fmt.Errorf("collaps: некорректный URL потока серии")
	}
	opt.Headers = c.streamHeaders()
	return []streams.StreamOption{opt}, nil
}

const collapsBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"

const collapsOriginHeader = `"Chromium";v="142", "Google Chrome";v="142", "Not_A Brand";v="99"`

func (c *Collaps) get(ctx context.Context, rawURL, accept string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	// Embed servers require the full browser header set; bare Origin/Referer
	// requests are answered with HTTP 422.
	req.Header.Set("User-Agent", collapsBrowserUA)
	req.Header.Set("Accept", accept)
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
	req.Header.Set("DNT", "1")
	req.Header.Set("sec-ch-ua", collapsOriginHeader)
	req.Header.Set("sec-ch-ua-mobile", "?0")
	req.Header.Set("sec-ch-ua-platform", `"Windows"`)
	req.Header.Set("Priority", "u=0, i")
	req.Header.Set("sec-fetch-dest", "empty")
	req.Header.Set("sec-fetch-mode", "cors")
	req.Header.Set("sec-fetch-site", "same-origin")
	if c.origin != "" {
		req.Header.Set("Origin", c.origin)
		req.Header.Set("Referer", c.origin+"/")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("collaps: запрос за потоком не выполнен: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("collaps: embed HTTP %d", resp.StatusCode)
	}
	return string(body), nil
}

func (c *Collaps) streamHeaders() map[string]string {
	headers := map[string]string{
		"User-Agent":         collapsBrowserUA,
		"Accept":             "*/*",
		"Cache-Control":      "no-cache",
		"Pragma":             "no-cache",
		"DNT":                "1",
		"sec-ch-ua":          collapsOriginHeader,
		"sec-ch-ua-mobile":   "?0",
		"sec-ch-ua-platform": `"Windows"`,
		"sec-fetch-dest":     "empty",
		"sec-fetch-mode":     "cors",
		"sec-fetch-site":     "cross-site",
		"Priority":           "u=0, i",
	}
	if c.origin != "" {
		headers["Origin"] = c.origin
		headers["Referer"] = c.origin + "/"
	}
	return headers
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
