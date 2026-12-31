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
	"sync"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// Alloha is a balancer adapter for the Alloha TV API v2
// (https://apbugall.org/v2). Tokens come from env (ALLOHA_TOKEN). Playback
// links are served by the rotating embed player host from translations[].iframe:
// the embed page carries a scrambled challenge (<meta name="viewporti">) which
// the player unscrambles into the "Borth" header for POST /bnsi/movies/{id}.
// Endpoints and flow verified live (2026-12).
type Alloha struct {
	id          string
	baseURL     string
	linkHost    string
	tokens      []string
	tokenMu     sync.Mutex
	activeToken int
	secretToken string
	publicIP    string
	http        *http.Client
	now         func() time.Time
	categories  []string

	cacheMu sync.Mutex
	cache   map[string]allohaCacheEntry
}

type allohaTokenAttempt struct {
	index int
	value string
}

const allohaMaxCacheEntries = 128

const allohaResultTTL = 5 * time.Minute

type allohaCacheEntry struct {
	options []streams.StreamOption
	expires time.Time
}

// NewAlloha creates an Alloha balancer adapter with a single API token.
func NewAlloha(baseURL, linkHost, token, secretToken, publicIP, id string, httpClient *http.Client) *Alloha {
	return NewAllohaWithTokens(baseURL, linkHost, []string{token}, secretToken, publicIP, id, httpClient)
}

// NewAllohaWithTokens creates an Alloha balancer adapter with an ordered pool
// of API tokens (primary first, then ALLOHA_TOKEN_FALLBACKS). linkHost,
// secretToken and publicIP are retained for configuration compatibility;
// current playback uses the per-translation embed iframe.
func NewAllohaWithTokens(baseURL, linkHost string, tokens []string, secretToken, publicIP, id string, httpClient *http.Client) *Alloha {
	if strings.TrimSpace(id) == "" {
		id = "alloha_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Alloha{
		id:          id,
		baseURL:     strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		linkHost:    strings.TrimRight(strings.TrimSpace(linkHost), "/"),
		tokens:      normalizeAllohaTokens(tokens),
		secretToken: strings.TrimSpace(secretToken),
		publicIP:    strings.TrimSpace(publicIP),
		http:        httpClient,
		now:         time.Now,
	}
}

func normalizeAllohaTokens(tokens []string) []string {
	seen := make(map[string]bool, len(tokens))
	var out []string
	for _, raw := range tokens {
		token := strings.TrimSpace(raw)
		if token == "" || seen[token] {
			continue
		}
		seen[token] = true
		out = append(out, token)
	}
	return out
}

// orderedTokens returns the token pool starting from the currently active
// token so a successful fallback sticks for subsequent calls.
func (a *Alloha) orderedTokens() []allohaTokenAttempt {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	if len(a.tokens) == 0 {
		return nil
	}
	start := a.activeToken
	if start < 0 || start >= len(a.tokens) {
		start = 0
	}
	out := make([]allohaTokenAttempt, 0, len(a.tokens))
	for i := 0; i < len(a.tokens); i++ {
		idx := (start + i) % len(a.tokens)
		out = append(out, allohaTokenAttempt{index: idx, value: a.tokens[idx]})
	}
	return out
}

func (a *Alloha) setActiveToken(index int) {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	if index >= 0 && index < len(a.tokens) {
		a.activeToken = index
	}
}

// ID implements streams.Balancer.
func (a *Alloha) ID() string { return a.id }

// SetCategories applies the declarative categories from the manifest.
func (a *Alloha) SetCategories(categories []string) {
	a.categories = normalizeCategories(categories)
}

// AppliesTo restricts Alloha to its manifest video categories.
func (a *Alloha) AppliesTo(req streams.ResolveRequest) bool {
	if len(a.categories) > 0 {
		return categoryAllows(req, a.categories...)
	}
	return categoryAllows(req, "movies", "series", "doramas", "kids")
}

// Search implements streams.Balancer.
func (a *Alloha) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return a.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type allohaTranslation struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Quality string `json:"quality,omitempty"`
	UHD     bool   `json:"uhd,omitempty"`
	Iframe  string `json:"iframe"`
}

type allohaEpisode struct {
	Episode      int                 `json:"episode"`
	Iframe       string              `json:"iframe,omitempty"`
	Translations []allohaTranslation `json:"translations"`
}

type allohaSeason struct {
	Season       int                 `json:"season"`
	Iframe       string              `json:"iframe,omitempty"`
	Episodes     []allohaEpisode     `json:"episodes"`
	Translations []allohaTranslation `json:"translations"`
}

type allohaItem struct {
	Name         string `json:"name"`
	OriginalName string `json:"original_name"`
	Year         int    `json:"year"`
	Token        string `json:"token"`
	Poster       string `json:"poster"`
	Category     struct {
		Slug string `json:"slug"`
	} `json:"category"`
	Translations []allohaTranslation `json:"translations"`
	Seasons      []allohaSeason      `json:"seasons"`
	Flags        struct {
		UHD          bool `json:"uhd"`
		DirectorsCut bool `json:"directors_cut"`
	} `json:"flags"`
}

type allohaListRoot struct {
	Data []allohaItem `json:"data"`
}

type allohaItemRoot struct {
	Data json.RawMessage `json:"data"`
}

const allohaBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"

var (
	reAllohaViewport    = regexp.MustCompile(`(?s)<meta[^>]*name=["']viewporti["'][^>]*content=["']([^"']+)["']`)
	reAllohaViewportAlt = regexp.MustCompile(`(?s)<meta[^>]*content=["']([^"']+)["'][^>]*name=["']viewporti["']`)
	reAllohaToken       = regexp.MustCompile(`token\s*:\s*['"]([^'"]+)['"]`)
	reAllohaLoadID      = regexp.MustCompile(`loadId\s*:\s*['"]([^'"]+)['"]`)
	reAllohaRefToken    = regexp.MustCompile(`refToken\s*:\s*['"]([^'"]+)['"]`)
	reAllohaNumericID   = regexp.MustCompile(`token_movie=[A-Za-z0-9]+&id=(\d+)`)
	reAllohaAnyID       = regexp.MustCompile(`[?&]id=(\d+)`)
	reAllohaLangPrefix  = regexp.MustCompile(`^\([^)]*\)\s*`)
	reAllohaURLSep      = regexp.MustCompile(`(?i)\s+or\s+`)
)

// SearchRequest implements streams.RequestBalancer.
func (a *Alloha) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if len(a.tokens) == 0 {
		return nil, fmt.Errorf("ALLOHA_TOKEN не задан")
	}
	if a.baseURL == "" {
		return nil, fmt.Errorf("alloha: base_url не задан в манифесте")
	}
	cacheKey := allohaCacheKey(req)
	if cached, ok := a.cachedOptions(cacheKey); ok {
		return cached, nil
	}
	item, err := a.findItem(ctx, req)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, fmt.Errorf("alloha: %w", streams.ErrNoMatch)
	}
	if strings.TrimSpace(item.Token) == "" {
		return nil, fmt.Errorf("alloha: у элемента нет token")
	}
	var (
		options  []streams.StreamOption
		complete bool
	)
	if a.isSerial(item) {
		options, complete, err = a.serialOptions(ctx, item, req)
	} else {
		options, complete, err = a.movieOptions(ctx, item, req)
	}
	if err != nil {
		return nil, err
	}
	if complete && ctx.Err() == nil {
		a.storeOptions(cacheKey, options)
	}
	return options, nil
}

// allohaCacheKey scopes cached embed options to the exact title/episode query
// so repeated card opens do not pay the 3-hop embed flow again.
func allohaCacheKey(req streams.ResolveRequest) string {
	return strings.Join([]string{
		strings.ToLower(strings.TrimSpace(req.Title)),
		strings.ToLower(strings.TrimSpace(req.OriginalTitle)),
		strings.ToLower(strings.TrimSpace(req.IMDBID)),
		strings.ToLower(strings.TrimSpace(req.PreferredStudio)),
		strconv.Itoa(req.Year),
		strconv.Itoa(req.Season),
		strconv.Itoa(req.Episode),
	}, "|")
}

func (a *Alloha) cachedOptions(key string) ([]streams.StreamOption, bool) {
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	entry, ok := a.cache[key]
	if !ok {
		return nil, false
	}
	if !a.now().Before(entry.expires) {
		delete(a.cache, key)
		return nil, false
	}
	return cloneAllohaOptions(entry.options), true
}

func cloneAllohaOptions(options []streams.StreamOption) []streams.StreamOption {
	out := make([]streams.StreamOption, len(options))
	for i, opt := range options {
		cp := opt
		if opt.VoiceStudio != nil {
			voice := *opt.VoiceStudio
			cp.VoiceStudio = &voice
		}
		if opt.Seeders != nil {
			seeders := *opt.Seeders
			cp.Seeders = &seeders
		}
		if opt.MagnetURI != nil {
			magnet := *opt.MagnetURI
			cp.MagnetURI = &magnet
		}
		if opt.Headers != nil {
			headers := make(map[string]string, len(opt.Headers))
			for key, value := range opt.Headers {
				headers[key] = value
			}
			cp.Headers = headers
		}
		if opt.FallbackURLs != nil {
			cp.FallbackURLs = append([]string(nil), opt.FallbackURLs...)
		}
		out[i] = cp
	}
	return out
}

func (a *Alloha) storeOptions(key string, options []streams.StreamOption) {
	if len(options) == 0 {
		return
	}
	stored := cloneAllohaOptions(options)
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	if a.cache == nil {
		a.cache = make(map[string]allohaCacheEntry)
	}
	now := a.now()
	for existingKey, existing := range a.cache {
		if !now.Before(existing.expires) {
			delete(a.cache, existingKey)
		}
	}
	for len(a.cache) >= allohaMaxCacheEntries {
		for existingKey := range a.cache {
			delete(a.cache, existingKey)
			break
		}
	}
	a.cache[key] = allohaCacheEntry{options: stored, expires: now.Add(allohaResultTTL)}
}

func (a *Alloha) isSerial(item *allohaItem) bool {
	slug := strings.ToLower(strings.TrimSpace(item.Category.Slug))
	if slug == "serial" || slug == "tv-show" || slug == "anime-serial" || slug == "multi-part" {
		return true
	}
	return len(item.Seasons) > 0
}

func (a *Alloha) findItem(ctx context.Context, req streams.ResolveRequest) (*allohaItem, error) {
	if imdb := strings.TrimSpace(req.IMDBID); imdb != "" {
		endpoint := a.baseURL + "/movies/search?" + url.Values{"imdb": {imdb}}.Encode()
		body, err := a.apiGet(ctx, endpoint)
		if err == nil {
			var root allohaItemRoot
			if json.Unmarshal([]byte(body), &root) == nil {
				var item allohaItem
				if json.Unmarshal(root.Data, &item) == nil && item.Token != "" && item.Name != "" {
					if picked := pickAllohaItem([]allohaItem{item}, req); picked != nil {
						return picked, nil
					}
				}
				var list []allohaItem
				if json.Unmarshal(root.Data, &list) == nil {
					if picked := pickAllohaItem(list, req); picked != nil {
						return picked, nil
					}
				}
			}
		} else if ctx.Err() != nil {
			return nil, err
		}
	}
	queries := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if len(queries) == 0 {
		return nil, fmt.Errorf("alloha: пустой запрос")
	}
	var lastErr error
	for _, title := range queries {
		endpoint := a.baseURL + "/movies/name/list?" + url.Values{"name": {title}}.Encode()
		body, err := a.apiGet(ctx, endpoint)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		var root allohaListRoot
		if err := json.Unmarshal([]byte(body), &root); err != nil {
			lastErr = fmt.Errorf("alloha: разбор списка: %w", err)
			continue
		}
		if item := pickAllohaItem(root.Data, req); item != nil {
			return item, nil
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

// pickAllohaItem selects a result whose title (or original title) matches the
// request and, when a year is supplied, matches that year as well. Unrelated
// search hits are never returned to avoid playing the wrong movie.
func pickAllohaItem(items []allohaItem, req streams.ResolveRequest) *allohaItem {
	var fallback *allohaItem
	for i := range items {
		candidate := &items[i]
		nameMatch := titlesMatch(candidate.Name, req.Title, req.OriginalTitle) ||
			titlesMatch(candidate.OriginalName, req.Title, req.OriginalTitle)
		if !nameMatch {
			continue
		}
		if req.Year > 0 {
			if candidate.Year == req.Year {
				return candidate
			}
			if fallback == nil && candidate.Year != 0 && absInt(candidate.Year-req.Year) <= 1 {
				fallback = candidate
			}
			continue
		}
		return candidate
	}
	return fallback
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func (a *Alloha) fetchItemToken(ctx context.Context, token string) (*allohaItem, error) {
	endpoint := a.baseURL + "/movies/token/" + url.PathEscape(token)
	body, err := a.apiGet(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var root allohaItemRoot
	if err := json.Unmarshal([]byte(body), &root); err != nil {
		return nil, err
	}
	var item allohaItem
	if err := json.Unmarshal(root.Data, &item); err != nil {
		return nil, err
	}
	if item.Token == "" {
		item.Token = token
	}
	return &item, nil
}

func (a *Alloha) movieOptions(ctx context.Context, item *allohaItem, req streams.ResolveRequest) ([]streams.StreamOption, bool, error) {
	translations := item.Translations
	if !hasAllohaIframes(translations) {
		if detailed, err := a.fetchItemToken(ctx, item.Token); err == nil && detailed != nil && hasAllohaIframes(detailed.Translations) {
			item = detailed
			translations = detailed.Translations
		}
	}
	if len(translations) == 0 {
		return nil, false, fmt.Errorf("alloha: нет озвучек для фильма")
	}
	return a.embedOptions(ctx, item, translations, 0, 0, req)
}

func (a *Alloha) serialOptions(ctx context.Context, item *allohaItem, req streams.ResolveRequest) ([]streams.StreamOption, bool, error) {
	picked, err := selectAllohaEpisode(item.Seasons, req)
	if err != nil {
		// List responses may omit episode details; fetch full card once.
		if detailed, derr := a.fetchItemToken(ctx, item.Token); derr == nil && detailed != nil {
			if retry, rerr := selectAllohaEpisode(detailed.Seasons, req); rerr == nil {
				item = detailed
				picked, err = retry, nil
			}
		}
	}
	if err != nil {
		return nil, false, err
	}
	if len(picked.translations) == 0 {
		return nil, false, fmt.Errorf("alloha: у серии нет озвучек")
	}
	return a.embedOptions(ctx, item, picked.translations, picked.season, picked.episode, req)
}

type allohaEpisodePick struct {
	translations []allohaTranslation
	season       int
	episode      int
}

func selectAllohaEpisode(seasons []allohaSeason, req streams.ResolveRequest) (allohaEpisodePick, error) {
	if len(seasons) == 0 {
		return allohaEpisodePick{}, fmt.Errorf("alloha: у сериала нет сезонов")
	}
	ordered := append([]allohaSeason(nil), seasons...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Season < ordered[j].Season })
	chosenSeason := ordered[0]
	if req.Season > 0 {
		found := false
		for _, season := range ordered {
			if season.Season == req.Season {
				chosenSeason = season
				found = true
				break
			}
		}
		if !found {
			return allohaEpisodePick{}, fmt.Errorf("alloha: сезон %d не найден", req.Season)
		}
	}
	if len(chosenSeason.Episodes) == 0 {
		return allohaEpisodePick{}, fmt.Errorf("alloha: в сезоне %d нет серий", chosenSeason.Season)
	}
	episodes := append([]allohaEpisode(nil), chosenSeason.Episodes...)
	sort.SliceStable(episodes, func(i, j int) bool { return episodes[i].Episode < episodes[j].Episode })
	chosenEpisode := episodes[0]
	if req.Episode > 0 {
		found := false
		for _, episode := range episodes {
			if episode.Episode == req.Episode {
				chosenEpisode = episode
				found = true
				break
			}
		}
		if !found {
			return allohaEpisodePick{}, fmt.Errorf("alloha: серия %d не найдена", req.Episode)
		}
	}
	translations := chosenEpisode.Translations
	if len(translations) == 0 {
		return allohaEpisodePick{}, fmt.Errorf("alloha: у серии нет озвучек")
	}
	return allohaEpisodePick{
		translations: translations,
		season:       chosenSeason.Season,
		episode:      chosenEpisode.Episode,
	}, nil
}

func hasAllohaIframes(translations []allohaTranslation) bool {
	for _, tr := range translations {
		if strings.TrimSpace(tr.Iframe) != "" {
			return true
		}
	}
	return false
}

func (a *Alloha) embedOptions(
	ctx context.Context,
	item *allohaItem,
	translations []allohaTranslation,
	season, episode int,
	req streams.ResolveRequest,
) ([]streams.StreamOption, bool, error) {
	ordered := make([]allohaTranslation, 0, len(translations))
	seen := map[string]bool{}
	preferredIframe := map[string]bool{}
	for _, tr := range translations {
		raw := strings.TrimSpace(tr.Iframe)
		if raw == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		if req.PreferredStudio != "" && (titlesMatch(tr.Name, req.PreferredStudio) ||
			strings.Contains(strings.ToLower(tr.Name), strings.ToLower(strings.TrimSpace(req.PreferredStudio)))) {
			preferredIframe[raw] = true
		}
		ordered = append(ordered, tr)
	}
	if len(ordered) == 0 {
		return nil, false, fmt.Errorf("alloha: нет embed-ссылок для озвучек")
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		leftPreferred := preferredIframe[strings.TrimSpace(ordered[i].Iframe)]
		rightPreferred := preferredIframe[strings.TrimSpace(ordered[j].Iframe)]
		if leftPreferred != rightPreferred {
			return leftPreferred
		}
		return allohaTranslationRank(ordered[i]) > allohaTranslationRank(ordered[j])
	})
	if len(ordered) > 3 {
		ordered = ordered[:3]
	}
	// A rich embed response lists every audio track at once; a translation
	// that only has a single track (author dubs) is kept and the next
	// translation is probed for the full multi-voice list.
	var merged []streams.StreamOption
	seenKey := map[string]bool{}
	var errs []string
	for _, translation := range ordered {
		options, err := a.resolveEmbed(ctx, item, translation, season, episode, req)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if len(options) >= 3 && len(merged) == 0 {
			return options, true, nil
		}
		for _, opt := range options {
			voice := ""
			if opt.VoiceStudio != nil {
				voice = strings.ToLower(strings.TrimSpace(*opt.VoiceStudio))
			}
			key := voice + "|" + strings.ToLower(strings.TrimSpace(opt.Quality))
			if seenKey[key] {
				continue
			}
			seenKey[key] = true
			merged = append(merged, opt)
		}
		if len(options) >= 3 {
			break
		}
	}
	if len(merged) == 0 {
		if len(errs) > 0 {
			if len(errs) > 3 {
				errs = errs[:3]
			}
			return nil, false, fmt.Errorf("alloha: %s", strings.Join(errs, "; "))
		}
		return nil, false, fmt.Errorf("alloha: потоки не найдены")
	}
	if preferredStudio := strings.TrimSpace(req.PreferredStudio); preferredStudio != "" {
		sort.SliceStable(merged, func(i, j int) bool {
			leftVoice := ""
			if merged[i].VoiceStudio != nil {
				leftVoice = *merged[i].VoiceStudio
			}
			rightVoice := ""
			if merged[j].VoiceStudio != nil {
				rightVoice = *merged[j].VoiceStudio
			}
			left := titlesMatch(leftVoice, preferredStudio) || strings.Contains(strings.ToLower(leftVoice), strings.ToLower(preferredStudio))
			right := titlesMatch(rightVoice, preferredStudio) || strings.Contains(strings.ToLower(rightVoice), strings.ToLower(preferredStudio))
			return left && !right
		})
	}
	const maxAllohaOptions = 40
	if len(merged) > maxAllohaOptions {
		merged = merged[:maxAllohaOptions]
	}
	// A result assembled while another translation failed or the shared
	// deadline expired is incomplete and must not be cached for 5 minutes.
	complete := len(errs) == 0 && ctx.Err() == nil
	return merged, complete, nil
}

// allohaTranslationRank prefers full dubbing/multi-voice translations over
// subtitles/original/author tracks when picking the first embed to probe.
func allohaTranslationRank(translation allohaTranslation) int {
	name := strings.ToLower(strings.TrimSpace(translation.Name))
	switch {
	case strings.Contains(name, "дубл"):
		return 100
	case strings.Contains(name, "многоголос"):
		return 90
	case strings.Contains(name, "проф"):
		return 80
	case strings.Contains(name, "субтитр"):
		return 10
	case strings.Contains(name, "оригинал"):
		return 20
	case strings.Contains(name, "украин"):
		return 30
	case name != "":
		return 50
	default:
		return 40
	}
}

type allohaBnsiResponse struct {
	HLSSource []struct {
		Label   string            `json:"label"`
		Quality map[string]string `json:"quality"`
	} `json:"hlsSource"`
	Tracks []json.RawMessage `json:"tracks"`
}

func (a *Alloha) resolveEmbed(
	ctx context.Context,
	item *allohaItem,
	translation allohaTranslation,
	season, episode int,
	req streams.ResolveRequest,
) ([]streams.StreamOption, error) {
	validated, err := validateEmbedURL(translation.Iframe, a.baseURL)
	if err != nil {
		return nil, fmt.Errorf("alloha: %w", err)
	}
	iframeRaw := validated
	iframeURL, err := url.Parse(iframeRaw)
	if err != nil || iframeURL.Host == "" {
		return nil, fmt.Errorf("alloha: некорректная embed-ссылка")
	}
	origin := iframeURL.Scheme + "://" + iframeURL.Host
	page, err := a.embedGet(ctx, iframeRaw)
	if err != nil {
		return nil, err
	}
	meta := firstMatch(reAllohaViewport, page)
	if meta == "" {
		meta = firstMatch(reAllohaViewportAlt, page)
	}
	token := firstMatch(reAllohaToken, page)
	loadID := firstMatch(reAllohaLoadID, page)
	refToken := firstMatch(reAllohaRefToken, page)
	decodedPage := strings.NewReplacer(`\u003D`, "=", `\u0026`, "&").Replace(page)
	numericID := firstMatch(reAllohaNumericID, decodedPage)
	if numericID == "" {
		numericID = firstMatch(reAllohaAnyID, decodedPage)
	}
	if meta == "" || token == "" || loadID == "" || refToken == "" || numericID == "" {
		return nil, fmt.Errorf("alloha: embed-страница не содержит параметров плеера")
	}
	borth, err := allohaBorthFromMeta(meta)
	if err != nil {
		return nil, err
	}
	body := "token=" + url.QueryEscape(token) +
		"&av1=true&autoplay=0&_ref=" + url.QueryEscape(refToken) +
		"&lid=" + url.QueryEscape(loadID) + "&audio=&subtitle="
	headers := map[string]string{
		"User-Agent":         allohaBrowserUA,
		"Referer":            iframeRaw,
		"Origin":             origin,
		"Content-Type":       "application/x-www-form-urlencoded; charset=UTF-8",
		"X-Requested-With":   "XMLHttpRequest",
		"Accept":             "*/*",
		"Accept-Language":    "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7",
		"sec-ch-ua":          `"Chromium";v="142", "Google Chrome";v="142", "Not_A Brand";v="99"`,
		"sec-ch-ua-mobile":   "?0",
		"sec-ch-ua-platform": `"Windows"`,
		"sec-fetch-dest":     "empty",
		"sec-fetch-mode":     "cors",
		"sec-fetch-site":     "same-origin",
		"Borth":              strings.Repeat("0", 64) + "|" + borth,
	}
	apiURL := origin + "/bnsi/movies/" + numericID
	payload, err := a.doEmbed(ctx, http.MethodPost, apiURL, headers, body)
	if err != nil {
		return nil, err
	}
	var root allohaBnsiResponse
	if err := json.Unmarshal(payload, &root); err != nil {
		return nil, fmt.Errorf("alloha: разбор ответа плеера: %w", err)
	}
	if len(root.HLSSource) == 0 {
		return nil, fmt.Errorf("alloha: плеер вернул пустой список потоков")
	}
	baseTitle := firstNonEmpty(item.Name, item.OriginalName, req.Title)
	if season > 0 {
		baseTitle = fmt.Sprintf("%s — сезон %d, серия %d", baseTitle, season, episode)
	}
	hasSubs := len(root.Tracks) > 0
	streamHeaders := allohaStreamHeaders(origin)
	type voiceGroup struct {
		label   string
		options []streams.StreamOption
	}
	groups := make([]voiceGroup, 0, len(root.HLSSource))
	seenURL := map[string]bool{}
	for sourceIndex, source := range root.HLSSource {
		qualityKeys := make([]string, 0, len(source.Quality))
		for key := range source.Quality {
			qualityKeys = append(qualityKeys, key)
		}
		sort.SliceStable(qualityKeys, func(i, j int) bool {
			left, _ := strconv.Atoi(qualityKeys[i])
			right, _ := strconv.Atoi(qualityKeys[j])
			return left > right
		})
		voice := cleanAllohaLabel(source.Label)
		if len(root.HLSSource) == 1 && strings.TrimSpace(translation.Name) != "" {
			// Single-track responses carry technical labels like "(eng) 1";
			// the translation name is the user-facing voice description.
			voice = strings.TrimSpace(translation.Name)
		}
		if voice == "" {
			voice = strings.TrimSpace(translation.Name)
		}
		group := voiceGroup{label: voice}
		// Two best qualities per audio track keep the list usable on mobile
		// while preserving every voice track returned by the player.
		added := 0
		for _, qualityKey := range qualityKeys {
			if added >= 2 {
				break
			}
			urls := allohaPlayURLs(source.Quality[qualityKey])
			if len(urls) == 0 || seenURL[urls[0]] {
				continue
			}
			playURL := urls[0]
			quality := normalizeQuality(qualityKey + "p")
			sourceID := fmt.Sprintf("%s:alloha:%s:%d:%s", a.id, item.Token, translation.ID, qualityKey)
			if sourceIndex > 0 {
				sourceID += fmt.Sprintf(":%d", sourceIndex)
			}
			if season > 0 {
				sourceID += fmt.Sprintf(":s%d:e%d", season, episode)
			}
			opt, ok := option(a.id, sourceID, baseTitle, quality, playURL, voice, hasSubs)
			if !ok {
				continue
			}
			opt.Headers = streamHeaders
			for _, mirrorURL := range urls {
				seenURL[mirrorURL] = true
			}
			if len(urls) > 1 {
				opt.FallbackURLs = append([]string(nil), urls[1:]...)
			}
			group.options = append(group.options, opt)
			added++
		}
		if len(group.options) > 0 {
			groups = append(groups, group)
		}
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("alloha: нет валидных потоков")
	}
	if preferred := strings.TrimSpace(req.PreferredStudio); preferred != "" {
		sort.SliceStable(groups, func(i, j int) bool {
			left := titlesMatch(groups[i].label, preferred) || strings.Contains(strings.ToLower(groups[i].label), strings.ToLower(preferred))
			right := titlesMatch(groups[j].label, preferred) || strings.Contains(strings.ToLower(groups[j].label), strings.ToLower(preferred))
			return left && !right
		})
	}
	const maxAllohaOptions = 40
	options := make([]streams.StreamOption, 0, maxAllohaOptions)
	for _, group := range groups {
		for _, opt := range group.options {
			if len(options) >= maxAllohaOptions {
				return options, nil
			}
			options = append(options, opt)
		}
	}
	return options, nil
}

// siteReferer derives the site referer from the manifest base URL instead of
// hardcoding the production host.
func (a *Alloha) siteReferer() string {
	if parsed, err := url.Parse(a.baseURL); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		return parsed.Scheme + "://" + parsed.Host + "/"
	}
	return "https://apbugall.org/"
}

func (a *Alloha) embedGet(ctx context.Context, rawURL string) (string, error) {
	headers := map[string]string{
		"User-Agent":                allohaBrowserUA,
		"Referer":                   a.siteReferer(),
		"Accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8",
		"Accept-Language":           "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7",
		"sec-ch-ua":                 `"Chromium";v="142", "Google Chrome";v="142", "Not_A Brand";v="99"`,
		"sec-ch-ua-mobile":          "?0",
		"sec-ch-ua-platform":        `"Windows"`,
		"Upgrade-Insecure-Requests": "1",
		"sec-fetch-dest":            "iframe",
		"sec-fetch-mode":            "navigate",
		"sec-fetch-site":            "cross-site",
	}
	payload, err := a.doEmbed(ctx, http.MethodGet, rawURL, headers, "")
	if err != nil {
		return "", fmt.Errorf("alloha: embed-страница недоступна: %w", err)
	}
	return string(payload), nil
}

func (a *Alloha) doEmbed(ctx context.Context, method, rawURL string, headers map[string]string, body string) ([]byte, error) {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		if value != "" {
			req.Header.Set(key, value)
		}
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("alloha: запрос плеера: %w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("alloha: плеер HTTP %d", resp.StatusCode)
	}
	return payload, nil
}

func (a *Alloha) apiGet(ctx context.Context, rawURL string) (string, error) {
	attempts := a.orderedTokens()
	if len(attempts) == 0 {
		return "", fmt.Errorf("ALLOHA_TOKEN не задан")
	}
	var lastErr error
	for _, attempt := range attempts {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+attempt.value)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
		resp, err := a.http.Do(req)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", ctxErr
			}
			lastErr = fmt.Errorf("alloha: запрос %s: %w", rawURL, err)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode == http.StatusOK {
			a.setActiveToken(attempt.index)
			return string(body), nil
		}
		statusErr := fmt.Errorf("alloha: %s HTTP %d", rawURL, resp.StatusCode)
		if allohaRetryableStatus(resp.StatusCode) {
			lastErr = statusErr
			continue
		}
		return "", statusErr
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", fmt.Errorf("alloha: токены недоступны")
}

// allohaRetryableStatus reports whether an API status should trigger token
// rotation (invalid/expired token, rate limit, upstream failure).
func allohaRetryableStatus(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return status >= 500
	}
}

func allohaStreamHeaders(origin string) map[string]string {
	return map[string]string{
		"Origin":          origin,
		"Referer":         origin + "/",
		"User-Agent":      allohaBrowserUA,
		"Accept":          "*/*",
		"Accept-Language": "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7",
	}
}

func cleanAllohaLabel(raw string) string {
	label := strings.TrimSpace(raw)
	if label == "" {
		return ""
	}
	label = reAllohaLangPrefix.ReplaceAllString(label, "")
	if idx := strings.LastIndex(label, " - "); idx >= 0 {
		label = strings.TrimSpace(label[idx+3:])
	}
	return strings.TrimSpace(label)
}

// allohaPlayURLs splits a quality entry of the player response which may list
// several equivalent CDN mirrors separated by " or ". The first URL is primary
// and the rest are exposed as fallback_urls for client failover.
func allohaPlayURLs(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for _, candidate := range reAllohaURLSep.Split(raw, -1) {
		candidate = strings.TrimSpace(strings.ReplaceAll(candidate, `\/`, "/"))
		if !isPlayableURL(candidate) || seen[candidate] {
			continue
		}
		seen[candidate] = true
		out = append(out, candidate)
	}
	return out
}
