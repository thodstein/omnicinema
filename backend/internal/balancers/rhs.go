package balancers

// Адаптировано из lampac-nextgen/lampac, модуль Modules/OnlineRUS/Redheadsound
// (AGPL-3.0).
// Оригинал: https://github.com/lampac-nextgen/lampac/tree/main/Modules/OnlineRUS/Redheadsound
// Лицензия AGPL-3.0: распространение модифицированных версий допускается
// только с сохранением исходного кода под той же лицензией.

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
	rhsProviderName   = "rhs"
	rhsDefaultID      = "rhs_adapter"
	rhsDefaultVoice   = "Red Head Sound"
	rhsBrowserUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	rhsMaxResponse    = 4 << 20
	rhsMasterLimit    = 1 << 20
	rhsMaxCards       = 10
	rhsMaxLatRefs     = 4
	rhsCacheLimit     = 256
	rhsAliveTTL       = 30 * time.Minute
	rhsSearchCacheTTL = 30 * time.Minute
	rhsEmptyCacheTTL  = 10 * time.Minute
	rhsCardCacheTTL   = 12 * time.Hour
	rhsLatCacheTTL    = 3 * time.Minute
)

// RHSOptions declares the manifest-driven Redheadsound (RHS) configuration:
// BaseURL and Mirrors are the website roots tried in order; the ladoni player
// host is discovered from the /lat/{id} iframe URL on each card page.
type RHSOptions struct {
	BaseURL string
	Mirrors []string
	ID      string
	HTTP    *http.Client
}

var (
	errRHSStub = errors.New("rhs: заглушка плеера")

	reRHSH1               = regexp.MustCompile(`(?is)<h1[^>]*>([\s\S]*?)</h1>`)
	reRHSTitle            = regexp.MustCompile(`(?is)<title>([^<]+)</title>`)
	reRHSTagStrip         = regexp.MustCompile(`<[^>]+>`)
	reRHSSeasonInTitle    = regexp.MustCompile(`(?i)(\d+)\s*(?:-?й\s*)?сезон`)
	reRHSSeasonAlt        = regexp.MustCompile(`(?i)сезон\s*(\d+)`)
	reRHSEpisode          = regexp.MustCompile(`(?i)(\d+)(?:\s*[-–—]\s*(\d+))?\s*сери`)
	reRHSEpisodeSuffix    = regexp.MustCompile(`(?i)сери[яий]\s*(\d+)(?:\s*[-–—]\s*(\d+))?`)
	reRHSDescNameFirst    = regexp.MustCompile(`(?is)<meta[^>]+name="description"[^>]+content="([^"]*)"`)
	reRHSDescContentFirst = regexp.MustCompile(`(?is)<meta[^>]+content="([^"]*)"[^>]+name="description"`)
	reRHSLinkEpisode      = regexp.MustCompile(`(?i)-(\d+)-sezon-(\d+)-seri`)
	reRHSLatURL           = regexp.MustCompile(`(?i)(?:https?:)?//[^"'\s<>]+?/lat/\d+[^"'\s<>]*`)
	reRHSLatPath          = regexp.MustCompile(`(?i)^/lat/(\d+)/?$`)
	reRHSYear             = regexp.MustCompile(`\b(19|20)\d{2}\b`)
	reRHSCardLink         = regexp.MustCompile(`(?i)href="(https?://[^"]+?/(\d+-[^"/?#]+?)\.html)"`)
	reRHSCID              = regexp.MustCompile(`^\d+-[a-zA-Z0-9_-]+$`)
	reRHSLatInSource      = regexp.MustCompile(`(?i)/lat/(\d+)/?$`)
	reRHSCardInSource     = regexp.MustCompile(`(?i)/(\d+-[a-zA-Z0-9_-]+)\.html$`)
	reRHSRestPrefix       = regexp.MustCompile(`(?i)^(\d|сезон|серия|серии|фильм|сериал|мультфильм|movie|season)`)
	reRHSRHSName          = regexp.MustCompile(`(?i)red\s*head`)
	reRHSResolution       = regexp.MustCompile(`(?i)RESOLUTION=\d+x(\d+)`)
	reRHSVariantPath      = regexp.MustCompile(`/(\d{3,4})/[^/]*\.m3u8`)
	reRHSOrigin           = regexp.MustCompile(`^https?://[^/]+`)
)

type rhsLatVoice struct {
	VideoID int64
	VoiceID int
}

type rhsLatEpisode struct {
	Num    int
	Voices []rhsLatVoice
}

// rhsLatRef points at a ladoni player page discovered on a site card.
type rhsLatRef struct {
	Host       string // scheme://host
	ID         int
	Adult      bool
	CardSeason int
	CardName   string
	CID        string
}

type rhsCard struct {
	CID      string
	URL      string
	Name     string
	Season   int
	Episodes int
	LatURL   string
	Lat      *rhsLatRef
}

type rhsLatPlayerData struct {
	Video   string
	Season  int
	Episode int
	Voice   int
	Voices  map[int]string
	Seasons [][]rhsLatEpisode
}

type rhsSearchCacheEntry struct {
	cards   []rhsCard
	expires time.Time
}

type rhsCardCacheEntry struct {
	card    rhsCard
	expires time.Time
}

type rhsLatCacheEntry struct {
	page    *rhsLatPlayerData
	expires time.Time
}

// RHS is a balancer adapter for RedHeadSound. Title search runs against the
// site's DLE search across mirrors, cards expose a ladoni.pro /lat/{id} player
// iframe; the player HTML embeds window.playerData with a signed master m3u8,
// seasons/episodes and voice tracks. All responses are cached (search 30m,
// cards 12h, player page 3m, alive mirror 30m). Mirrors that fail with a
// network error or non-2xx response are skipped until one answers.
type RHS struct {
	id         string
	bases      []string
	http       *http.Client
	categories []string

	mu        sync.Mutex
	aliveRoot string
	aliveAt   time.Time

	searchMu    sync.Mutex
	searchCache map[string]rhsSearchCacheEntry

	cardMu    sync.Mutex
	cardCache map[string]rhsCardCacheEntry

	latMu       sync.Mutex
	latCache    map[string]rhsLatCacheEntry
	latHostByID map[int]string
}

// NewRHS creates a Redheadsound balancer adapter.
func NewRHS(opts RHSOptions) *RHS {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = rhsDefaultID
	}
	httpClient := opts.HTTP
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	bases := rhsCleanBases(opts.BaseURL, opts.Mirrors)
	validationBase := ""
	if len(bases) > 0 {
		validationBase = bases[0]
	}
	return &RHS{
		id:          id,
		bases:       bases,
		http:        newRedirectValidatingClient(httpClient, validationBase),
		searchCache: map[string]rhsSearchCacheEntry{},
		cardCache:   map[string]rhsCardCacheEntry{},
		latCache:    map[string]rhsLatCacheEntry{},
		latHostByID: map[int]string{},
	}
}

func rhsCleanBases(primary string, mirrors []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, candidate := range append([]string{primary}, mirrors...) {
		trimmed := strings.TrimRight(strings.TrimSpace(candidate), "/")
		if trimmed == "" {
			continue
		}
		parsed, err := url.Parse(trimmed)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			continue
		}
		normalized := parsed.String()
		key := strings.ToLower(normalized)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, normalized)
	}
	return out
}

// ID implements streams.Balancer.
func (r *RHS) ID() string { return r.id }

// SetCategories applies the declarative categories from the manifest.
func (r *RHS) SetCategories(categories []string) {
	r.categories = normalizeCategories(categories)
}

// AppliesTo restricts RHS to its manifest categories (movies/series by
// default). Explicit rhsh requests (MediaID "rhs:…" or a redheadsound source
// URL) always apply; Kids profile requests are rejected (fail-closed).
func (r *RHS) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if rhsExplicitTarget(req) {
		return true
	}
	if len(r.categories) > 0 {
		return categoryAllows(req, r.categories...)
	}
	return categoryAllows(req, "movies", "series", "doramas")
}

func rhsExplicitTarget(req streams.ResolveRequest) bool {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.MediaID)), "rhs:") {
		return true
	}
	sourceURL := strings.ToLower(strings.TrimSpace(req.SourceURL))
	return strings.Contains(sourceURL, "redheadsound")
}

// Search implements streams.Balancer.
func (r *RHS) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return r.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer.
func (r *RHS) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if len(r.bases) == 0 {
		return nil, errors.New("rhs: base_url не задан в манифесте")
	}
	cid, lat, hasExplicit := r.parseTarget(req)
	if hasExplicit {
		if lat != nil {
			return r.resolveLatDirect(ctx, *lat, req)
		}
		if cid != "" {
			card, err := r.cardByCID(ctx, cid)
			if err != nil {
				return nil, err
			}
			return r.resolveCards(ctx, []rhsCard{card}, req)
		}
	}
	queries := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if len(queries) == 0 {
		return nil, errors.New("rhs: пустой запрос")
	}
	var (
		matched  []rhsCard
		lastErr  error
		anyAlive bool
	)
	for _, query := range queries {
		raw, err := r.rawCards(ctx, query)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !errors.Is(err, streams.ErrNoMatch) {
				lastErr = err
			}
			continue
		}
		anyAlive = true
		filtered := filterRHSCards(raw, req)
		if len(filtered) > 0 {
			matched = filtered
			break
		}
	}
	if len(matched) == 0 {
		if !anyAlive && lastErr != nil {
			return nil, lastErr
		}
		return nil, fmt.Errorf("rhs: %w", streams.ErrNoMatch)
	}
	return r.resolveCards(ctx, matched, req)
}

// parseTarget extracts an explicit card cid or ladoni /lat/{id} target from
// MediaID ("rhs:<cid>", "rhs:lat:<id>", "rhs:<numeric>") or SourceURL
// (redheadsound card URL or ladoni /lat/{id} URL).
func (r *RHS) parseTarget(req streams.ResolveRequest) (cid string, lat *rhsLatRef, ok bool) {
	mediaID := strings.TrimSpace(req.MediaID)
	if strings.HasPrefix(strings.ToLower(mediaID), "rhs:") {
		rest := strings.TrimSpace(mediaID[len("rhs:"):])
		if strings.HasPrefix(strings.ToLower(rest), "lat:") {
			rest = strings.TrimSpace(rest[len("lat:"):])
		}
		if id, err := strconv.Atoi(rest); err == nil && id > 0 {
			host := r.latHostFromSource(req.SourceURL)
			if host == "" {
				host = r.lastLatHost(id)
			}
			adult := false
			if parsed, parseErr := url.Parse(strings.TrimSpace(req.SourceURL)); parseErr == nil {
				adult = strings.Contains(parsed.RawQuery, "adult_mode=1")
			}
			if host != "" {
				return "", &rhsLatRef{Host: host, ID: id, Adult: adult}, true
			}
			return "", nil, false
		}
		if reRHSCID.MatchString(rest) {
			return rest, nil, true
		}
		if rest != "" {
			return "", nil, true
		}
	}
	sourceURL := strings.TrimSpace(req.SourceURL)
	if sourceURL == "" {
		return "", nil, false
	}
	parsed, err := url.Parse(sourceURL)
	if err != nil || parsed.User != nil || parsed.Host == "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", nil, false
	}
	if m := reRHSLatInSource.FindStringSubmatch(parsed.Path); len(m) == 2 {
		id, err := strconv.Atoi(m[1])
		if err != nil || id <= 0 {
			return "", nil, false
		}
		ref := &rhsLatRef{
			Host:  parsed.Scheme + "://" + parsed.Host,
			ID:    id,
			Adult: strings.Contains(parsed.RawQuery, "adult_mode=1"),
		}
		return "", ref, true
	}
	if m := reRHSCardInSource.FindStringSubmatch(parsed.Path); len(m) == 2 && reRHSCID.MatchString(m[1]) {
		return m[1], nil, true
	}
	return "", nil, false
}

func (r *RHS) latHostFromSource(sourceURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(sourceURL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	if reRHSLatInSource.MatchString(parsed.Path) {
		return parsed.Scheme + "://" + parsed.Host
	}
	return ""
}

func (r *RHS) rememberLatHost(id int, host string) {
	host = strings.TrimRight(strings.TrimSpace(host), "/")
	if id <= 0 || host == "" {
		return
	}
	r.latMu.Lock()
	if len(r.latHostByID) >= rhsCacheLimit {
		r.latHostByID = map[int]string{}
	}
	r.latHostByID[id] = host
	r.latMu.Unlock()
}

func (r *RHS) lastLatHost(id int) string {
	r.latMu.Lock()
	defer r.latMu.Unlock()
	if host := r.latHostByID[id]; host != "" {
		return host
	}
	// A single previously seen player host is a reasonable fallback for a
	// numeric MediaID when the exact id was not seen yet.
	var only string
	for _, host := range r.latHostByID {
		if only == "" {
			only = host
			continue
		}
		if only != host {
			return ""
		}
	}
	return only
}

// --- Site mirror ordering and caching ---

func (r *RHS) roots() []string {
	r.mu.Lock()
	alive := r.aliveRoot
	fresh := alive != "" && time.Now().Before(r.aliveAt)
	r.mu.Unlock()
	out := make([]string, 0, len(r.bases))
	if fresh {
		out = append(out, alive)
	}
	for _, base := range r.bases {
		if fresh && base == alive {
			continue
		}
		out = append(out, base)
	}
	return out
}

func (r *RHS) markAlive(root string) {
	r.mu.Lock()
	r.aliveRoot = root
	r.aliveAt = time.Now().Add(rhsAliveTTL)
	r.mu.Unlock()
}

func (r *RHS) siteReferer() string {
	r.mu.Lock()
	alive := r.aliveRoot
	fresh := alive != "" && time.Now().Before(r.aliveAt)
	r.mu.Unlock()
	if fresh {
		return alive + "/"
	}
	if len(r.bases) > 0 {
		return r.bases[0] + "/"
	}
	return ""
}

func (r *RHS) validationBase() string {
	if len(r.bases) > 0 {
		return r.bases[0]
	}
	return ""
}

func (r *RHS) searchCacheGet(key string) ([]rhsCard, bool) {
	r.searchMu.Lock()
	defer r.searchMu.Unlock()
	entry, ok := r.searchCache[key]
	if !ok || time.Now().After(entry.expires) {
		return nil, false
	}
	out := make([]rhsCard, len(entry.cards))
	copy(out, entry.cards)
	return out, true
}

func (r *RHS) searchCachePut(key string, cards []rhsCard, ttl time.Duration) {
	copied := make([]rhsCard, len(cards))
	copy(copied, cards)
	r.searchMu.Lock()
	if len(r.searchCache) >= rhsCacheLimit {
		r.searchCache = map[string]rhsSearchCacheEntry{}
	}
	r.searchCache[key] = rhsSearchCacheEntry{cards: copied, expires: time.Now().Add(ttl)}
	r.searchMu.Unlock()
}

func (r *RHS) cardCacheGet(cid string) (rhsCard, bool) {
	r.cardMu.Lock()
	defer r.cardMu.Unlock()
	entry, ok := r.cardCache[cid]
	if !ok || time.Now().After(entry.expires) {
		return rhsCard{}, false
	}
	return entry.card, true
}

func (r *RHS) cardCachePut(card rhsCard) {
	r.cardMu.Lock()
	if len(r.cardCache) >= rhsCacheLimit {
		r.cardCache = map[string]rhsCardCacheEntry{}
	}
	r.cardCache[card.CID] = rhsCardCacheEntry{card: card, expires: time.Now().Add(rhsCardCacheTTL)}
	r.cardMu.Unlock()
}

func (r *RHS) latCacheGet(key string) (*rhsLatPlayerData, bool) {
	r.latMu.Lock()
	defer r.latMu.Unlock()
	entry, ok := r.latCache[key]
	if !ok || time.Now().After(entry.expires) {
		return nil, false
	}
	return entry.page, true
}

func (r *RHS) latCachePut(key string, page *rhsLatPlayerData) {
	r.latMu.Lock()
	if len(r.latCache) >= rhsCacheLimit {
		r.latCache = map[string]rhsLatCacheEntry{}
	}
	r.latCache[key] = rhsLatCacheEntry{page: page, expires: time.Now().Add(rhsLatCacheTTL)}
	r.latMu.Unlock()
}

// --- HTTP helper ---

func (r *RHS) getText(ctx context.Context, target, referer string, extra map[string]string, limit int64) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", errors.New("rhs: некорректный запрос")
	}
	req.Header.Set("User-Agent", rhsBrowserUA)
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	if strings.TrimSpace(referer) != "" {
		req.Header.Set("Referer", referer)
	}
	for key, value := range extra {
		if strings.TrimSpace(value) != "" {
			req.Header.Set(key, value)
		}
	}
	resp, err := r.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("запрос не выполнен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		if _, validateErr := validateEmbedURL(resp.Request.URL.String(), r.validationBase()); validateErr != nil {
			return "", fmt.Errorf("редирект отклонён: %w", validateErr)
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", fmt.Errorf("чтение ответа: %w", err)
	}
	return string(data), nil
}

// --- Search, cards and mirrors ---

func rhsNorm(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	value = strings.ReplaceAll(strings.ToLower(value), "ё", "е")
	var b strings.Builder
	for _, ch := range value {
		if unicode.IsLetter(ch) || unicode.IsDigit(ch) {
			b.WriteRune(ch)
		}
	}
	return b.String()
}

func rhsTitleMatch(name, wanted string) bool {
	if name == "" || wanted == "" || !strings.HasPrefix(name, wanted) {
		return false
	}
	rest := name[len(wanted):]
	if rest == "" {
		return true
	}
	return reRHSRestPrefix.MatchString(rest)
}

func rhsLastEpisode(text string) int {
	max := 0
	record := func(raw string) {
		n, err := strconv.Atoi(raw)
		if err == nil && n > max && n < 1000 {
			max = n
		}
	}
	for _, match := range reRHSEpisode.FindAllStringSubmatch(text, -1) {
		if match[2] != "" {
			record(match[2])
		} else {
			record(match[1])
		}
	}
	for _, match := range reRHSEpisodeSuffix.FindAllStringSubmatch(text, -1) {
		if match[2] != "" {
			record(match[2])
		} else {
			record(match[1])
		}
	}
	return max
}

func rhsParseLatURL(raw string) (*rhsLatRef, bool) {
	raw = strings.TrimSpace(html.UnescapeString(raw))
	if raw == "" {
		return nil, false
	}
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, false
	}
	match := reRHSLatPath.FindStringSubmatch(parsed.Path)
	if len(match) != 2 {
		return nil, false
	}
	id, err := strconv.Atoi(match[1])
	if err != nil || id <= 0 {
		return nil, false
	}
	return &rhsLatRef{
		Host:  parsed.Scheme + "://" + parsed.Host,
		ID:    id,
		Adult: strings.Contains(parsed.RawQuery, "adult_mode=1"),
	}, true
}

// parseRHSCardHTML extracts the card fields from a site card page: title/name
// (h1 or <title>), season number, last episode, and the ladoni player URL.
func parseRHSCardHTML(cid, pageURL, page string) rhsCard {
	card := rhsCard{CID: cid, URL: pageURL}
	name := ""
	if match := reRHSH1.FindStringSubmatch(page); len(match) == 2 {
		name = match[1]
	} else if match := reRHSTitle.FindStringSubmatch(page); len(match) == 2 {
		name = match[1]
	}
	name = html.UnescapeString(reRHSTagStrip.ReplaceAllString(name, " "))
	card.Name = strings.Join(strings.Fields(name), " ")

	if match := reRHSSeasonInTitle.FindStringSubmatch(card.Name); len(match) == 2 {
		card.Season, _ = strconv.Atoi(match[1])
	} else if match := reRHSSeasonAlt.FindStringSubmatch(card.Name); len(match) == 2 {
		card.Season, _ = strconv.Atoi(match[1])
	}

	card.Episodes = rhsLastEpisode(card.Name)
	if card.Episodes == 0 {
		meta := ""
		if match := reRHSTitle.FindStringSubmatch(page); len(match) == 2 {
			meta += match[1] + " "
		}
		if match := reRHSDescNameFirst.FindStringSubmatch(page); len(match) == 2 {
			meta += match[1] + " "
		} else if match := reRHSDescContentFirst.FindStringSubmatch(page); len(match) == 2 {
			meta += match[1] + " "
		}
		card.Episodes = rhsLastEpisode(html.UnescapeString(meta))
	}
	if card.Season > 0 {
		for _, match := range reRHSLinkEpisode.FindAllStringSubmatch(page, -1) {
			if len(match) != 3 {
				continue
			}
			ss, _ := strconv.Atoi(match[1])
			ee, _ := strconv.Atoi(match[2])
			if ss == card.Season && ee > card.Episodes && ee < 1000 {
				card.Episodes = ee
			}
		}
	}
	if match := reRHSLatURL.FindString(page); match != "" {
		latURL := strings.TrimSpace(html.UnescapeString(match))
		if strings.HasPrefix(latURL, "//") {
			latURL = "https:" + latURL
		}
		card.LatURL = latURL
		if ref, ok := rhsParseLatURL(latURL); ok {
			card.Lat = ref
		}
	}
	return card
}

func (r *RHS) loadCard(ctx context.Context, cardURL, cid, root string) (rhsCard, error) {
	if cached, ok := r.cardCacheGet(cid); ok {
		return cached, nil
	}
	validated, err := validateEmbedURL(cardURL, r.validationBase())
	if err != nil {
		return rhsCard{}, fmt.Errorf("rhs: ссылка карточки отклонена: %w", err)
	}
	page, err := r.getText(ctx, validated, root+"/", map[string]string{
		"Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
	}, rhsMaxResponse)
	if err != nil {
		return rhsCard{}, fmt.Errorf("rhs: карточка %s: %w", cid, err)
	}
	card := parseRHSCardHTML(cid, validated, page)
	if card.Lat != nil {
		r.rememberLatHost(card.Lat.ID, card.Lat.Host)
	}
	r.cardCachePut(card)
	return card, nil
}

// rawCards searches the first responsive site mirror with the DLE GET search
// and loads up to 10 cards concurrently. Results are cached by query.
func (r *RHS) rawCards(ctx context.Context, query string) ([]rhsCard, error) {
	key := strings.ToLower(rhsNorm(query))
	if key == "" {
		return nil, errors.New("rhs: пустой поисковый запрос")
	}
	if cached, ok := r.searchCacheGet(key); ok {
		return cached, nil
	}
	searchPath := "/index.php?do=search&subaction=search&story=" + url.QueryEscape(query)
	var (
		root       string
		searchHTML string
		lastErr    error
	)
	for _, candidate := range r.roots() {
		target := candidate + searchPath
		if _, err := validateEmbedURL(target, r.validationBase()); err != nil {
			lastErr = err
			continue
		}
		page, err := r.getText(ctx, target, candidate+"/", map[string]string{
			"Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		}, rhsMaxResponse)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = fmt.Errorf("rhs: поиск на %s: %w", candidate, err)
			continue
		}
		root = candidate
		searchHTML = page
		r.markAlive(candidate)
		break
	}
	if root == "" {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, fmt.Errorf("rhs: сайт недоступен")
	}

	type cardLink struct {
		url string
		cid string
	}
	var links []cardLink
	seenCID := map[string]bool{}
	for _, match := range reRHSCardLink.FindAllStringSubmatch(searchHTML, -1) {
		if len(match) != 3 {
			continue
		}
		urlValue := strings.TrimSpace(html.UnescapeString(match[1]))
		cid := strings.TrimSpace(match[2])
		if !reRHSCID.MatchString(cid) || seenCID[cid] {
			continue
		}
		seenCID[cid] = true
		links = append(links, cardLink{url: urlValue, cid: cid})
		if len(links) >= rhsMaxCards {
			break
		}
	}
	if len(links) == 0 {
		r.searchCachePut(key, nil, rhsEmptyCacheTTL)
		return nil, nil
	}

	cards := make([]rhsCard, len(links))
	loadErrs := make([]error, len(links))
	var wg sync.WaitGroup
	for i := range links {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			card, err := r.loadCard(ctx, links[i].url, links[i].cid, root)
			if err != nil {
				loadErrs[i] = err
				return
			}
			cards[i] = card
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var (
		out      []rhsCard
		firstErr error
	)
	for i := range cards {
		if cards[i].CID != "" {
			out = append(out, cards[i])
			continue
		}
		if loadErrs[i] != nil && firstErr == nil {
			firstErr = loadErrs[i]
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	ttl := rhsSearchCacheTTL
	if len(out) == 0 {
		ttl = rhsEmptyCacheTTL
	}
	r.searchCachePut(key, out, ttl)
	return out, nil
}

// cardByCID loads a single site card by its cid (e.g. "47727-pacany-5-sezon-2026")
// across mirrors, caching the result.
func (r *RHS) cardByCID(ctx context.Context, cid string) (rhsCard, error) {
	cid = strings.TrimSpace(cid)
	if !reRHSCID.MatchString(cid) {
		return rhsCard{}, errors.New("rhs: некорректный идентификатор карточки")
	}
	if cached, ok := r.cardCacheGet(cid); ok {
		return cached, nil
	}
	var lastErr error
	for _, root := range r.roots() {
		target := root + "/" + cid + ".html"
		if _, err := validateEmbedURL(target, r.validationBase()); err != nil {
			lastErr = err
			continue
		}
		page, err := r.getText(ctx, target, root+"/", map[string]string{
			"Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		}, rhsMaxResponse)
		if err != nil {
			if ctx.Err() != nil {
				return rhsCard{}, ctx.Err()
			}
			lastErr = fmt.Errorf("rhs: карточка %s на %s: %w", cid, root, err)
			continue
		}
		r.markAlive(root)
		card := parseRHSCardHTML(cid, target, page)
		if card.Lat != nil {
			r.rememberLatHost(card.Lat.ID, card.Lat.Host)
		}
		r.cardCachePut(card)
		return card, nil
	}
	if lastErr != nil {
		return rhsCard{}, lastErr
	}
	return rhsCard{}, fmt.Errorf("rhs: карточка %s не найдена: %w", cid, streams.ErrNoMatch)
}

func filterRHSCards(cards []rhsCard, req streams.ResolveRequest) []rhsCard {
	titleNorm := rhsNorm(req.Title)
	origNorm := rhsNorm(req.OriginalTitle)
	var out []rhsCard
	for _, card := range cards {
		if card.CID == "" || strings.TrimSpace(card.Name) == "" {
			continue
		}
		if titleNorm != "" || origNorm != "" {
			nameNorm := rhsNorm(card.Name)
			if !rhsTitleMatch(nameNorm, titleNorm) && !rhsTitleMatch(nameNorm, origNorm) {
				continue
			}
		}
		if req.Year > 0 && card.Season <= 1 {
			if yearText := reRHSYear.FindString(card.Name); yearText != "" {
				if year, err := strconv.Atoi(yearText); err == nil && absInt(year-req.Year) > 1 {
					continue
				}
			}
		}
		out = append(out, card)
	}
	return out
}

// --- Ladoni player ---

type rhsLatVoiceJSON struct {
	VideoID rhsFlexInt64 `json:"video_id"`
	VoiceID rhsFlexInt   `json:"voice_id"`
}

type rhsLatEpisodeJSON struct {
	Num    rhsFlexInt        `json:"num"`
	Voices []rhsLatVoiceJSON `json:"voices"`
}

type rhsLatPageJSON struct {
	Config struct {
		Video string `json:"video"`
	} `json:"config"`
	Voices   map[string]json.RawMessage `json:"voices"`
	Playlist json.RawMessage            `json:"playlist"`
}

type rhsLatPlaylistJSON struct {
	Serial struct {
		Current struct {
			Season  rhsFlexInt `json:"season"`
			Episode rhsFlexInt `json:"episode"`
			VoiceID rhsFlexInt `json:"voiceId"`
		} `json:"current"`
		List []json.RawMessage `json:"list"`
	} `json:"serial"`
}

type rhsFlexInt int

func (v *rhsFlexInt) UnmarshalJSON(data []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if raw == "" || raw == "null" {
		*v = 0
		return nil
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		*v = 0
		return nil
	}
	*v = rhsFlexInt(int(n))
	return nil
}

type rhsFlexInt64 int64

func (v *rhsFlexInt64) UnmarshalJSON(data []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if raw == "" || raw == "null" {
		*v = 0
		return nil
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		*v = 0
		return nil
	}
	*v = rhsFlexInt64(int64(n))
	return nil
}

func rhsLooksLikeStub(page string) bool {
	lower := strings.ToLower(page)
	for _, marker := range []string{
		"player_unavailable", `reason = "geo"`, `reason="geo"`,
		"доступ запрещен", "access denied", "404 not found", "not available in your region",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return len(strings.TrimSpace(page)) <= 1024
}

// rhsParseLatPage parses a ladoni /lat/{id} HTML page: the embedded
// window.playerData JSON with config.video (signed master m3u8), voices map,
// playlist.serial.current and playlist.serial.list (seasons of episodes).
func rhsParseLatPage(page string) (*rhsLatPlayerData, error) {
	if strings.TrimSpace(page) == "" {
		return nil, fmt.Errorf("rhs: пустая страница плеера: %w", errRHSStub)
	}
	if !strings.Contains(page, "window.playerData") {
		if rhsLooksLikeStub(page) {
			return nil, fmt.Errorf("rhs: плеер вернул заглушку (геоблокировка или недоступность): %w", errRHSStub)
		}
		return nil, errors.New("rhs: в странице плеера нет window.playerData")
	}
	object := extractJSONObjectAfter(page, "window.playerData")
	if object == "" {
		return nil, errors.New("rhs: некорректный playerData: незавершённый JSON")
	}
	var doc rhsLatPageJSON
	if err := json.Unmarshal([]byte(object), &doc); err != nil {
		return nil, fmt.Errorf("rhs: некорректный playerData: %w", err)
	}
	data := &rhsLatPlayerData{
		Video:  strings.TrimSpace(doc.Config.Video),
		Voices: map[int]string{},
	}
	for key, raw := range doc.Voices {
		id, err := strconv.Atoi(strings.TrimSpace(key))
		if err != nil || id <= 0 {
			continue
		}
		var name string
		if err := json.Unmarshal(raw, &name); err != nil {
			name = strings.Trim(strings.TrimSpace(string(raw)), `"`)
		}
		if strings.TrimSpace(name) != "" {
			data.Voices[id] = name
		}
	}
	if len(doc.Playlist) > 0 {
		var pl rhsLatPlaylistJSON
		if err := json.Unmarshal(doc.Playlist, &pl); err == nil {
			data.Season = int(pl.Serial.Current.Season)
			data.Episode = int(pl.Serial.Current.Episode)
			data.Voice = int(pl.Serial.Current.VoiceID)
			for _, seasonRaw := range pl.Serial.List {
				var epsRaw []rhsLatEpisodeJSON
				if err := json.Unmarshal(seasonRaw, &epsRaw); err != nil {
					continue
				}
				episodes := make([]rhsLatEpisode, 0, len(epsRaw))
				for _, ep := range epsRaw {
					num := int(ep.Num)
					if num == 0 {
						continue
					}
					voices := make([]rhsLatVoice, 0, len(ep.Voices))
					for _, voice := range ep.Voices {
						voices = append(voices, rhsLatVoice{
							VideoID: int64(voice.VideoID),
							VoiceID: int(voice.VoiceID),
						})
					}
					episodes = append(episodes, rhsLatEpisode{Num: num, Voices: voices})
				}
				data.Seasons = append(data.Seasons, episodes)
			}
		}
	}
	if data.Video == "" && len(data.Seasons) == 0 {
		return nil, fmt.Errorf("rhs: playerData не содержит потоков: %w", streams.ErrNoMatch)
	}
	return data, nil
}

func (r *RHS) loadLat(ctx context.Context, latHost string, id, season, episode, voice int, adult bool) (*rhsLatPlayerData, error) {
	latHost = strings.TrimRight(strings.TrimSpace(latHost), "/")
	if latHost == "" || id <= 0 {
		return nil, fmt.Errorf("rhs: некорректный адрес плеера: %w", streams.ErrNoMatch)
	}
	target := latHost + "/lat/" + strconv.Itoa(id)
	query := url.Values{}
	if season > 0 {
		query.Set("season", strconv.Itoa(season))
	}
	if episode > 0 {
		query.Set("episode", strconv.Itoa(episode))
	}
	if voice > 0 {
		query.Set("voice", strconv.Itoa(voice))
	}
	if adult {
		query.Set("adult_mode", "1")
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	validated, err := validateEmbedURL(target, r.validationBase())
	if err != nil {
		return nil, fmt.Errorf("rhs: ссылка плеера отклонена: %w: %w", streams.ErrNoMatch, err)
	}
	if cached, ok := r.latCacheGet(validated); ok {
		r.rememberLatHost(id, latHost)
		return cached, nil
	}
	page, err := r.getText(ctx, validated, r.siteReferer(), map[string]string{
		"Accept":         "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"sec-fetch-dest": "iframe",
	}, rhsMaxResponse)
	if err != nil {
		return nil, fmt.Errorf("rhs: плеер %s: %w", hostFromBase(latHost), err)
	}
	parsed, err := rhsParseLatPage(page)
	if err != nil {
		return nil, err
	}
	r.latCachePut(validated, parsed)
	r.rememberLatHost(id, latHost)
	return parsed, nil
}

func rhsIsRHSVoice(name string) bool {
	return reRHSRHSName.MatchString(name)
}

func rhsPickVoice(ep rhsLatEpisode, voices map[int]string, preferred string) int {
	if len(ep.Voices) == 0 {
		return 0
	}
	pref := strings.ToLower(strings.TrimSpace(preferred))
	if pref != "" {
		for _, voice := range ep.Voices {
			name := strings.ToLower(strings.TrimSpace(voices[voice.VoiceID]))
			if name == "" {
				continue
			}
			if name == pref || strings.Contains(name, pref) || (len(name) >= 4 && strings.Contains(pref, name)) {
				return voice.VoiceID
			}
		}
	}
	for _, voice := range ep.Voices {
		if rhsIsRHSVoice(voices[voice.VoiceID]) {
			return voice.VoiceID
		}
	}
	for _, voice := range ep.Voices {
		if voice.VoiceID != 0 {
			return voice.VoiceID
		}
	}
	return 0
}

// --- Master playlist probing ---

type rhsVariant struct {
	Height int
	URL    string
}

// rhsParseMasterVariants extracts #EXT-X-STREAM-INF variants (resolution from
// RESOLUTION=WxH or the /{height}/ path segment), resolving relative URIs
// against the master URL, sorted by height descending.
func rhsParseMasterVariants(playlist, masterURL string) []rhsVariant {
	lines := strings.Split(playlist, "\n")
	origin := reRHSOrigin.FindString(masterURL)
	baseDir := masterURL
	if idx := strings.LastIndex(masterURL, "/"); idx >= 0 {
		baseDir = masterURL[:idx+1]
	}
	byHeight := map[int]string{}
	var heights []int
	for i := 0; i+1 < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "#EXT-X-STREAM-INF") {
			continue
		}
		uri := ""
		for j := i + 1; j < len(lines); j++ {
			candidate := strings.TrimSpace(lines[j])
			if candidate == "" || strings.HasPrefix(candidate, "#") {
				continue
			}
			uri = candidate
			break
		}
		if uri == "" {
			continue
		}
		if !strings.HasPrefix(uri, "http") {
			if strings.HasPrefix(uri, "/") {
				uri = origin + uri
			} else {
				uri = baseDir + uri
			}
		}
		height := 0
		if match := reRHSResolution.FindStringSubmatch(line); len(match) == 2 {
			height, _ = strconv.Atoi(match[1])
		}
		if height == 0 {
			if match := reRHSVariantPath.FindStringSubmatch(uri); len(match) == 2 {
				height, _ = strconv.Atoi(match[1])
			}
		}
		if height <= 0 {
			continue
		}
		if _, exists := byHeight[height]; !exists {
			byHeight[height] = uri
			heights = append(heights, height)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(heights)))
	out := make([]rhsVariant, 0, len(heights))
	for _, height := range heights {
		out = append(out, rhsVariant{Height: height, URL: byHeight[height]})
	}
	return out
}

func rhsMasterQuality(playlist, masterURL string) string {
	variants := rhsParseMasterVariants(playlist, masterURL)
	if len(variants) == 0 {
		return "Auto"
	}
	return normalizeQuality(strconv.Itoa(variants[0].Height) + "p")
}

func (r *RHS) probeRHSMaster(ctx context.Context, videoURL, latHost string) (string, error) {
	body, err := r.getText(ctx, videoURL, latHost+"/", map[string]string{
		"Origin": latHost,
		"Accept": "*/*",
	}, rhsMasterLimit)
	if err != nil {
		return "", fmt.Errorf("rhs: мастер-плейлист: %w", err)
	}
	text := strings.TrimSpace(strings.TrimPrefix(body, "\ufeff"))
	if !strings.HasPrefix(text, "#EXTM3U") {
		return "", errors.New("rhs: плеер вернул не HLS-плейлист")
	}
	return rhsMasterQuality(text, videoURL), nil
}

// --- Resolution ---

func rhsRefsFromCards(cards []rhsCard) []rhsLatRef {
	seen := map[int]bool{}
	var refs []rhsLatRef
	for _, card := range cards {
		if card.Lat == nil || seen[card.Lat.ID] {
			continue
		}
		seen[card.Lat.ID] = true
		ref := *card.Lat
		ref.CardSeason = card.Season
		ref.CardName = card.Name
		ref.CID = card.CID
		refs = append(refs, ref)
		if len(refs) >= rhsMaxLatRefs {
			break
		}
	}
	return refs
}

func (r *RHS) resolveCards(ctx context.Context, cards []rhsCard, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	refs := rhsRefsFromCards(cards)
	if len(refs) == 0 {
		return nil, fmt.Errorf("rhs: в карточках нет плеера ladoni: %w", streams.ErrNoMatch)
	}
	return r.resolveRefs(ctx, refs, req)
}

func (r *RHS) resolveLatDirect(ctx context.Context, ref rhsLatRef, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if ref.Host == "" || ref.ID <= 0 {
		return nil, fmt.Errorf("rhs: некорректная ссылка плеера: %w", streams.ErrNoMatch)
	}
	ref.CardName = firstNonEmpty(req.Title, req.OriginalTitle)
	return r.resolveRefs(ctx, []rhsLatRef{ref}, req)
}

func rhsWantsSeries(req streams.ResolveRequest, hasSeasons bool) bool {
	if req.Season > 0 || req.Episode > 0 {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(req.Category)) {
	case "series", "doramas":
		return true
	case "movies":
		return false
	}
	return hasSeasons
}

type rhsPageResult struct {
	ref  rhsLatRef
	page *rhsLatPlayerData
	err  error
}

type rhsLatSeason struct {
	ref       rhsLatRef
	latSeason int
	episodes  []rhsLatEpisode
	voices    map[int]string
}

func (r *RHS) resolveRefs(ctx context.Context, refs []rhsLatRef, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	results := make([]rhsPageResult, len(refs))
	var wg sync.WaitGroup
	for i := range refs {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			page, err := r.loadLat(ctx, refs[i].Host, refs[i].ID, 0, 0, 0, refs[i].Adult)
			results[i] = rhsPageResult{ref: refs[i], page: page, err: err}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	loaded := 0
	var pageErrs []error
	for _, res := range results {
		if res.page != nil {
			loaded++
			continue
		}
		if res.err != nil {
			pageErrs = append(pageErrs, res.err)
		}
	}
	if loaded == 0 {
		if len(pageErrs) == 0 {
			return nil, fmt.Errorf("rhs: плеер не вернул данных: %w", streams.ErrNoMatch)
		}
		allNoMatch := true
		for _, err := range pageErrs {
			if !errors.Is(err, streams.ErrNoMatch) {
				allNoMatch = false
				break
			}
		}
		if allNoMatch {
			return nil, pageErrs[0]
		}
		for _, err := range pageErrs {
			if !errors.Is(err, streams.ErrNoMatch) {
				return nil, err
			}
		}
		return nil, pageErrs[0]
	}

	seasons := map[int]rhsLatSeason{}
	for _, res := range results {
		if res.page == nil || len(res.page.Seasons) == 0 {
			continue
		}
		for idx, eps := range res.page.Seasons {
			if len(eps) == 0 {
				continue
			}
			lampa := idx + 1
			if len(res.page.Seasons) == 1 && res.ref.CardSeason > 1 {
				lampa = res.ref.CardSeason
			}
			if _, exists := seasons[lampa]; exists {
				continue
			}
			seasons[lampa] = rhsLatSeason{
				ref:       res.ref,
				latSeason: idx + 1,
				episodes:  eps,
				voices:    res.page.Voices,
			}
		}
	}

	if rhsWantsSeries(req, len(seasons) > 0) {
		if len(seasons) == 0 {
			return nil, fmt.Errorf("rhs: плеер не вернул сезонов: %w", streams.ErrNoMatch)
		}
		seasonNumber := req.Season
		if seasonNumber <= 0 {
			first := true
			for number := range seasons {
				if first || number < seasonNumber {
					seasonNumber = number
					first = false
				}
			}
		}
		season, ok := seasons[seasonNumber]
		if !ok {
			return nil, fmt.Errorf("rhs: сезон %d не найден: %w", seasonNumber, streams.ErrNoMatch)
		}
		episodeNumber := req.Episode
		var episode *rhsLatEpisode
		if episodeNumber > 0 {
			for i := range season.episodes {
				if season.episodes[i].Num == episodeNumber {
					episode = &season.episodes[i]
					break
				}
			}
			if episode == nil {
				return nil, fmt.Errorf("rhs: серия %d не найдена: %w", episodeNumber, streams.ErrNoMatch)
			}
		} else {
			first := true
			for i := range season.episodes {
				num := season.episodes[i].Num
				if num <= 0 {
					continue
				}
				if first || num < episodeNumber {
					episodeNumber = num
					first = false
				}
			}
			if episodeNumber <= 0 {
				return nil, fmt.Errorf("rhs: в сезоне %d нет серий: %w", seasonNumber, streams.ErrNoMatch)
			}
			for i := range season.episodes {
				if season.episodes[i].Num == episodeNumber {
					episode = &season.episodes[i]
					break
				}
			}
			if episode == nil {
				return nil, fmt.Errorf("rhs: серия %d не найдена: %w", episodeNumber, streams.ErrNoMatch)
			}
		}
		voiceID := rhsPickVoice(*episode, season.voices, req.PreferredStudio)
		page, err := r.loadLat(ctx, season.ref.Host, season.ref.ID, season.latSeason, episodeNumber, voiceID, season.ref.Adult)
		if err != nil {
			return nil, err
		}
		if len(page.Seasons) > 0 && (page.Season != season.latSeason || page.Episode != episodeNumber) {
			return nil, fmt.Errorf("rhs: плеер отдал сезон %d серию %d вместо %d/%d: %w",
				page.Season, page.Episode, season.latSeason, episodeNumber, streams.ErrNoMatch)
		}
		if strings.TrimSpace(page.Video) == "" {
			return nil, fmt.Errorf("rhs: плеер не вернул видеопоток серии: %w", streams.ErrNoMatch)
		}
		voiceName := strings.TrimSpace(season.voices[voiceID])
		if voiceName == "" {
			voiceName = strings.TrimSpace(page.Voices[page.Voice])
		}
		if voiceName == "" {
			voiceName = rhsDefaultVoice
		}
		titleBase := firstNonEmpty(season.ref.CardName, req.Title, req.OriginalTitle)
		title := fmt.Sprintf("%s — сезон %d, серия %d", titleBase, seasonNumber, episodeNumber)
		targetKey := firstNonEmpty(season.ref.CID, strconv.Itoa(season.ref.ID))
		sourceKey := fmt.Sprintf("%s:s%d:e%d:v%d", targetKey, seasonNumber, episodeNumber, voiceID)
		return r.buildOption(ctx, page.Video, season.ref.Host, title, voiceName, sourceKey)
	}

	// Movie path: the first player page without seasons that carries a video.
	var chosen *rhsPageResult
	for i := range results {
		if results[i].page == nil {
			continue
		}
		if len(results[i].page.Seasons) == 0 && strings.TrimSpace(results[i].page.Video) != "" {
			chosen = &results[i]
			break
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("rhs: плеер не вернул видеопоток: %w", streams.ErrNoMatch)
	}
	page := chosen.page
	ref := chosen.ref
	voiceName := strings.TrimSpace(page.Voices[page.Voice])
	pref := strings.ToLower(strings.TrimSpace(req.PreferredStudio))
	if pref != "" && len(page.Voices) > 0 {
		ids := make([]int, 0, len(page.Voices))
		for id := range page.Voices {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		for _, id := range ids {
			name := strings.ToLower(strings.TrimSpace(page.Voices[id]))
			if id == page.Voice || name == "" {
				continue
			}
			if name == pref || strings.Contains(name, pref) || (len(name) >= 4 && strings.Contains(pref, name)) {
				reloaded, err := r.loadLat(ctx, ref.Host, ref.ID, 0, 0, id, ref.Adult)
				if err != nil {
					continue
				}
				if strings.TrimSpace(reloaded.Video) != "" {
					page = reloaded
					voiceName = strings.TrimSpace(page.Voices[id])
				}
				break
			}
		}
	}
	if voiceName == "" {
		voiceName = rhsDefaultVoice
	}
	title := firstNonEmpty(ref.CardName, req.Title, req.OriginalTitle)
	targetKey := firstNonEmpty(ref.CID, strconv.Itoa(ref.ID))
	return r.buildOption(ctx, page.Video, ref.Host, title, voiceName, targetKey+":movie")
}

func (r *RHS) buildOption(ctx context.Context, videoURL, latHost, title, voiceName, sourceKey string) ([]streams.StreamOption, error) {
	latHost = strings.TrimRight(strings.TrimSpace(latHost), "/")
	videoURL = strings.TrimSpace(videoURL)
	if videoURL == "" {
		return nil, fmt.Errorf("rhs: плеер не вернул видеопоток: %w", streams.ErrNoMatch)
	}
	validated, err := validateEmbedURL(videoURL, r.validationBase())
	if err != nil {
		return nil, fmt.Errorf("rhs: ссылка потока отклонена: %w: %w", streams.ErrNoMatch, err)
	}
	quality, err := r.probeRHSMaster(ctx, validated, latHost)
	if err != nil {
		return nil, err
	}
	opt, ok := option(rhsProviderName, fmt.Sprintf("%s:%s", r.id, sourceKey), title, quality, validated, voiceName, false)
	if !ok {
		return nil, fmt.Errorf("rhs: некорректная ссылка потока: %w", streams.ErrNoMatch)
	}
	opt.SourceType = "hls"
	opt.Headers = map[string]string{
		"Origin":     latHost,
		"Referer":    latHost + "/",
		"User-Agent": rhsBrowserUA,
		"Accept":     "*/*",
	}
	return []streams.StreamOption{opt}, nil
}
