package balancers

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/release"
	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// Rezka is a balancer adapter for HDrezka/Rezka HTML pages and the
// /ajax/get_cdn_series/ endpoint (verified against lampac-nextgen Rezka module).
// base_url, mirrors, cookie env and mirror_auto_resolve are declarative.
type Rezka struct {
	id         string
	baseURL    []string
	cookie     string
	http       *http.Client
	categories []string

	anubisMu     sync.Mutex
	anubisPrimed time.Time
}

// NewRezka creates a Rezka balancer adapter. The first baseURL is primary,
// mirrors are tried on network/5xx failures when mirror_auto_resolve is on.
func NewRezka(baseURL string, mirrors []string, cookie, id string, httpClient *http.Client) *Rezka {
	if strings.TrimSpace(id) == "" {
		id = "rezka_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	if httpClient.Jar == nil {
		jar, _ := cookiejar.New(nil)
		cloned := *httpClient
		cloned.Jar = jar
		httpClient = &cloned
	}
	var bases []string
	for _, candidate := range append([]string{baseURL}, mirrors...) {
		trimmed := strings.TrimRight(strings.TrimSpace(candidate), "/")
		if trimmed == "" {
			continue
		}
		duplicate := false
		for _, existing := range bases {
			if existing == trimmed {
				duplicate = true
				break
			}
		}
		if !duplicate {
			bases = append(bases, trimmed)
		}
	}
	return &Rezka{id: id, baseURL: bases, cookie: strings.TrimSpace(cookie), http: httpClient}
}

// ID implements streams.Balancer.
func (r *Rezka) ID() string { return r.id }

// AppliesTo restricts Rezka to movie/series/dorama/kids requests.
func (r *Rezka) SetCategories(categories []string) {
	r.categories = normalizeCategories(categories)
}

func (r *Rezka) AppliesTo(req streams.ResolveRequest) bool {
	if len(r.categories) > 0 {
		return categoryAllows(req, r.categories...)
	}
	return categoryAllows(req, "movies", "series", "doramas", "kids")
}

// Search implements streams.Balancer.
func (r *Rezka) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return r.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type rezkaSearchItem struct {
	Href  string
	Title string
	Year  int
}

// SearchRequest implements streams.RequestBalancer.
func (r *Rezka) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if len(r.baseURL) == 0 {
		return nil, fmt.Errorf("rezka: base_url не задан в манифесте")
	}
	title := firstNonEmpty(req.Title, req.OriginalTitle)
	if title == "" {
		return nil, fmt.Errorf("rezka: пустой запрос")
	}
	r.ensureAnubis(ctx)
	item, err := r.findItem(ctx, req, title)
	if err != nil {
		return nil, err
	}
	pagePath := sitePath(item.Href)
	pageBase, pageHTML, pageStatus, err := r.request(ctx, http.MethodGet, pagePath, nil, r.primaryBase()+"/", false)
	if err != nil {
		return nil, err
	}
	if pageStatus != http.StatusOK {
		return nil, fmt.Errorf("rezka: страница HTTP %d", pageStatus)
	}
	page := pageHTML
	pageURL := ajaxBasePath(pageBase, pagePath)
	itemID := firstMatch(reRezkaItemID, item.Href)
	if itemID == "" {
		itemID = firstMatch(reRezkaItemID, page)
	}
	if itemID == "" {
		return nil, fmt.Errorf("rezka: не удалось определить id фильма")
	}
	translators := parseRezkaTranslators(page)
	defaultTranslator := firstMatch(reRezkaInitTranslator, page)
	translatorID, translatorName := pickRezkaTranslator(translators, defaultTranslator, req.PreferredStudio)
	if translatorID == "" {
		return nil, fmt.Errorf("rezka: не найдена озвучка")
	}
	episodes := parseRezkaEpisodes(page)
	isSeries := len(episodes) > 0 || strings.Contains(page, "data-season_id=")
	var season, episode int
	action := "get_movie"
	if isSeries {
		if len(episodes) == 0 {
			return nil, fmt.Errorf("rezka: серии не найдены")
		}
		season, episode, err = pickRezkaEpisode(episodes, req)
		if err != nil {
			return nil, err
		}
		action = "get_stream"
	}
	form := url.Values{}
	form.Set("id", itemID)
	form.Set("translator_id", translatorID)
	favs := firstMatch(reRezkaFavs, page)
	if action == "get_movie" {
		form.Set("is_camrip", "0")
		form.Set("is_ads", "0")
		form.Set("is_director", "0")
		form.Set("favs", favs)
	} else {
		form.Set("season", strconv.Itoa(season))
		form.Set("episode", strconv.Itoa(episode))
		form.Set("favs", favs)
	}
	form.Set("action", action)
	ajaxPath := fmt.Sprintf("/ajax/get_cdn_series/?t=%d101", time.Now().Unix())
	_, body, status, err := r.request(ctx, http.MethodPost, ajaxPath, form, pageURL, true)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("rezka: ajax HTTP %d", status)
	}
	var payload struct {
		URL      json.RawMessage `json:"url"`
		Subtitle json.RawMessage `json:"subtitle"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return nil, fmt.Errorf("rezka: разбор ajax: %w", err)
	}
	var encoded string
	if len(payload.URL) > 0 {
		_ = json.Unmarshal(payload.URL, &encoded)
	}
	subtitle := ""
	if len(payload.Subtitle) > 0 {
		_ = json.Unmarshal(payload.Subtitle, &subtitle)
	}
	if strings.TrimSpace(encoded) == "" || strings.Contains(strings.ToLower(encoded), "false") {
		return nil, fmt.Errorf("rezka: ajax не вернул ссылку на поток")
	}
	decoded := decodeRezkaStream(encoded)
	links := parseRezkaLinks(decoded)
	if len(links) == 0 {
		return nil, fmt.Errorf("rezka: не найдены качества потока")
	}
	hasSubs := strings.Contains(subtitle, ".vtt") || strings.Contains(decoded, ".vtt")
	baseTitle := item.Title
	if episode > 0 {
		baseTitle += fmt.Sprintf(" — сезон %d, серия %d", season, episode)
	}
	options := make([]streams.StreamOption, 0, len(links))
	for _, link := range links {
		if !isPlayableURL(link.url) {
			continue
		}
		sourceID := fmt.Sprintf("%s:rezka:%s:%s", r.id, itemID, translatorID)
		if episode > 0 {
			sourceID += fmt.Sprintf(":s%d:e%d", season, episode)
		}
		sourceID += ":" + link.quality
		if opt, ok := option(r.id, sourceID, baseTitle, link.quality, link.url, translatorName, hasSubs); ok {
			options = append(options, opt)
		}
	}
	if len(options) == 0 {
		return nil, fmt.Errorf("rezka: нет валидных ссылок потоков")
	}
	return options, nil
}

func (r *Rezka) primaryBase() string {
	if len(r.baseURL) == 0 {
		return ""
	}
	return r.baseURL[0]
}

func ajaxBasePath(base, path string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return base + "/" + strings.TrimLeft(path, "/")
}

var (
	reRezkaItemID             = regexp.MustCompile(`/(\d+)-[^/]+\.html`)
	reRezkaBlockSplit         = regexp.MustCompile(`(?s)b-content__inline_item`)
	reRezkaSearchHref         = regexp.MustCompile(`href="(?:https?://[^/]+)?/([^"]+)"[^>]*>([^<]+)</a>`)
	reRezkaSearchHrefAbsolute = regexp.MustCompile(`href="(https?://[^"]+)"[^>]*>([^<]+)</a>`)
	reRezkaYear               = regexp.MustCompile(`>((?:19|20)\d{2})<`)
	reRezkaTranslator         = regexp.MustCompile(`<[a-z]+[^>]*data-translator_id="(\d+)"[^>]*>([^<]+)`)
	reRezkaInitTranslator     = regexp.MustCompile(`initCDNSeriesEvents\(\d+,\s*(\d+),`)
	reRezkaEpisodeTag         = regexp.MustCompile(`(?s)<[^>]*data-season_id="\d+"[^>]*>`)
	reRezkaAttrSeason         = regexp.MustCompile(`data-season_id="(\d+)"`)
	reRezkaAttrEpisode        = regexp.MustCompile(`data-episode_id="(\d+)"`)
	reRezkaSubtitle           = regexp.MustCompile(`\[([^\]]+)\](https?://[^\n\r,']+\.vtt)`)
	reRezkaFavs               = regexp.MustCompile(`id="ctrl_favs"\s+value="([^"]*)"`)
)

func (r *Rezka) findItem(ctx context.Context, req streams.ResolveRequest, title string) (rezkaSearchItem, error) {
	queries := uniqueNonEmpty(req.OriginalTitle, req.Title)
	if len(queries) == 0 {
		queries = []string{title}
	}
	var items []rezkaSearchItem
	var lastErr error
	for _, query := range queries {
		// Live search endpoint returns the site's own AJAX suggestions and is
		// not blocked by the Anubis challenge or Rezka's HTML search rate limit.
		livePath := "/engine/ajax/search.php?q=" + url.QueryEscape(query)
		_, liveBody, liveStatus, liveErr := r.request(ctx, http.MethodGet, livePath, nil, r.primaryBase()+"/", true)
		if liveErr == nil && liveStatus == http.StatusOK {
			items = parseRezkaLiveSearch(liveBody)
			if len(items) > 0 {
				break
			}
		} else if liveErr != nil {
			lastErr = liveErr
		}
		searchPath := "/search/?" + url.Values{"do": {"search"}, "subaction": {"search"}, "q": {query}}.Encode()
		_, body, status, err := r.request(ctx, http.MethodGet, searchPath, nil, r.primaryBase()+"/", false)
		if err != nil {
			lastErr = err
			continue
		}
		if status != http.StatusOK {
			lastErr = fmt.Errorf("rezka: поиск HTTP %d", status)
			continue
		}
		items = parseRezkaSearch(body)
		if len(items) > 0 {
			break
		}
	}
	if len(items) == 0 {
		if lastErr != nil {
			return rezkaSearchItem{}, lastErr
		}
		return rezkaSearchItem{}, fmt.Errorf("rezka: %w", streams.ErrNoMatch)
	}
	// Prefer exact title/year matches.
	sort.SliceStable(items, func(i, j int) bool {
		mi := titlesMatch(items[i].Title, req.Title, req.OriginalTitle)
		mj := titlesMatch(items[j].Title, req.Title, req.OriginalTitle)
		if mi != mj {
			return mi
		}
		if req.Year > 0 && items[i].Year != items[j].Year {
			return items[i].Year == req.Year
		}
		return false
	})
	return items[0], nil
}

var (
	reRezkaLiveItem = regexp.MustCompile(`(?s)<a href="([^"]*/\d+-[^"]+\.html)"[^>]*>(.*?)</a>`)
	reRezkaTagStrip = regexp.MustCompile(`<[^>]+>`)
	reRezkaLiveYear = regexp.MustCompile(`(?:19|20)\d{2}`)
)

// parseRezkaLiveSearch parses /engine/ajax/search.php HTML suggestions, where
// each item looks like `<a href=".../981-matrica-1999-latest.html"><span
// class="enty">Матрица</span> (The Matrix, 1999)</a>`.
func parseRezkaLiveSearch(body string) []rezkaSearchItem {
	var out []rezkaSearchItem
	seen := map[string]bool{}
	for _, match := range reRezkaLiveItem.FindAllStringSubmatch(body, -1) {
		href := strings.TrimSpace(match[1])
		if href == "" || seen[href] {
			continue
		}
		text := strings.TrimSpace(html.UnescapeString(reRezkaTagStrip.ReplaceAllString(match[2], " ")))
		text = strings.Join(strings.Fields(text), " ")
		if text == "" {
			continue
		}
		title := text
		year := 0
		if idx := strings.Index(text, " ("); idx > 0 {
			title = strings.TrimSpace(text[:idx])
			if ym := reRezkaLiveYear.FindString(text[idx:]); ym != "" {
				year, _ = strconv.Atoi(ym)
			}
		}
		if title == "" {
			continue
		}
		seen[href] = true
		out = append(out, rezkaSearchItem{Href: href, Title: title, Year: year})
	}
	return out
}

func parseRezkaSearch(html string) []rezkaSearchItem {
	parts := reRezkaBlockSplit.Split(html, -1)
	var out []rezkaSearchItem
	for _, part := range parts[1:] {
		part = part[:minInt(len(part), 1600)]
		var href, title string
		if m := reRezkaSearchHrefAbsolute.FindStringSubmatch(part); len(m) == 3 {
			href, title = m[1], strings.TrimSpace(m[2])
		} else if m := reRezkaSearchHref.FindStringSubmatch(part); len(m) == 3 {
			href, title = m[1], strings.TrimSpace(m[2])
		}
		if href == "" || title == "" {
			continue
		}
		year := 0
		if m := reRezkaYear.FindStringSubmatch(part); len(m) == 2 {
			year, _ = strconv.Atoi(m[1])
		}
		// Join multi-title "RU / EN" by picking the full string; titlesMatch extracts.
		out = append(out, rezkaSearchItem{Href: href, Title: title, Year: year})
	}
	return out
}

type rezkaTranslator struct {
	ID   string
	Name string
}

func parseRezkaTranslators(page string) []rezkaTranslator {
	matches := reRezkaTranslator.FindAllStringSubmatch(page, -1)
	seen := map[string]bool{}
	var out []rezkaTranslator
	for _, match := range matches {
		full := match[0]
		if strings.Contains(full, "prem_translator") {
			continue
		}
		id, name := match[1], strings.TrimSpace(match[2])
		if id == "" || name == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, rezkaTranslator{ID: id, Name: name})
	}
	return out
}

func pickRezkaTranslator(translators []rezkaTranslator, defaultID, preferredStudio string) (string, string) {
	preferred := release.NormalizeStudio(preferredStudio)
	if preferred != "" {
		for _, tr := range translators {
			if release.NormalizeStudio(tr.Name) == preferred {
				return tr.ID, tr.Name
			}
		}
	}
	if defaultID != "" {
		for _, tr := range translators {
			if tr.ID == defaultID {
				return tr.ID, tr.Name
			}
		}
	}
	if len(translators) > 0 {
		return translators[0].ID, translators[0].Name
	}
	if defaultID != "" {
		return defaultID, ""
	}
	return "", ""
}

type rezkaEpisode struct {
	Season  int
	Episode int
}

func parseRezkaEpisodes(page string) []rezkaEpisode {
	tags := reRezkaEpisodeTag.FindAllString(page, -1)
	seen := map[string]bool{}
	var out []rezkaEpisode
	for _, tag := range tags {
		sm := reRezkaAttrSeason.FindStringSubmatch(tag)
		em := reRezkaAttrEpisode.FindStringSubmatch(tag)
		if len(sm) != 2 || len(em) != 2 {
			continue
		}
		season, _ := strconv.Atoi(sm[1])
		episode, _ := strconv.Atoi(em[1])
		key := fmt.Sprintf("%d:%d", season, episode)
		if season <= 0 || episode <= 0 || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, rezkaEpisode{Season: season, Episode: episode})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Season != out[j].Season {
			return out[i].Season < out[j].Season
		}
		return out[i].Episode < out[j].Episode
	})
	return out
}

func pickRezkaEpisode(episodes []rezkaEpisode, req streams.ResolveRequest) (int, int, error) {
	season := episodes[0].Season
	if req.Season > 0 {
		found := false
		for _, ep := range episodes {
			if ep.Season == req.Season {
				season = req.Season
				found = true
				break
			}
		}
		if !found {
			return 0, 0, fmt.Errorf("rezka: сезон %d не найден", req.Season)
		}
	}
	chosen := 0
	for _, ep := range episodes {
		if ep.Season != season {
			continue
		}
		if req.Episode > 0 && ep.Episode != req.Episode {
			continue
		}
		chosen = ep.Episode
		break
	}
	if chosen == 0 {
		return 0, 0, fmt.Errorf("rezka: серия %d не найдена", req.Episode)
	}
	return season, chosen, nil
}

type rezkaLink struct {
	quality string
	url     string
}

func parseRezkaLinks(decoded string) []rezkaLink {
	reAny := regexp.MustCompile(`\[([^\]]+)\]([^,\[]+)`)
	var out []rezkaLink
	seen := map[string]bool{}
	for _, match := range reAny.FindAllStringSubmatch(decoded, -1) {
		label := strings.TrimSpace(match[1])
		value := match[2]
		if strings.Contains(label, "mp4") || strings.Contains(label, "hls") || strings.Contains(label, "dash") {
			continue
		}
		quality := normalizeQuality(label)
		if quality == "Auto" || quality == "SD" && !strings.Contains(strings.ToLower(label), "360") && !strings.Contains(strings.ToLower(label), "480") {
			// Only accept explicit quality buckets; skip markers like [x] or [sub].
			if !strings.ContainsAny(label, "0123456789") && !strings.Contains(strings.ToLower(label), "4k") {
				continue
			}
		}
		urlMatch := regexp.MustCompile(`https?://[^\[\n\r, ]+`).FindString(value)
		if urlMatch == "" {
			continue
		}
		if idx := strings.Index(urlMatch, " or "); idx >= 0 {
			urlMatch = urlMatch[:idx]
		}
		urlMatch = strings.TrimSpace(strings.Trim(urlMatch, `"'`))
		if !isPlayableURL(urlMatch) || seen[urlMatch] {
			continue
		}
		seen[urlMatch] = true
		out = append(out, rezkaLink{quality: quality, url: urlMatch})
	}
	return out
}

var (
	reRezkaTrashToken = regexp.MustCompile(`//[^/]+_//`)
	reRezkaTrashBase  = []string{
		"JCQhIUAkJEBeIUAjJCRA", "QEBAQEAhIyMhXl5e", "IyMjI14hISMjIUBA", "Xl5eIUAjIyEhIyM=", "JCQjISFAIyFAIyM=",
	}
	reRezkaTrashOld = []string{
		"QEBA", "QEAj", "QEAh", "QEBe", "QEAk", "QCNA", "QCMj", "QCMh", "QCNe", "QCMk",
		"QCFA", "QCEj", "QCEh", "QCFe", "QCEk", "QF5A", "QF4j", "QF4h", "QF5e", "QF4k",
	}
)

func decodeRezkaStream(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "#") {
		return strings.ReplaceAll(raw, `\/`, "/")
	}
	payload := raw
	if len(payload) >= 2 {
		payload = payload[2:]
	} else {
		payload = payload[1:]
	}
	// APK v2.2.5 algorithm: remove 21-char chunks at each //_// marker (up to 20).
	apkCleaned := payload
	for i := 0; i < 20; i++ {
		idx := strings.Index(apkCleaned, "//_//")
		if idx < 0 {
			break
		}
		end := idx + 21
		if end > len(apkCleaned) {
			end = len(apkCleaned)
		}
		apkCleaned = apkCleaned[:idx] + apkCleaned[end:]
	}
	for _, trash := range reRezkaTrashBase {
		payload = strings.ReplaceAll(payload, "//_//"+trash, "")
	}
	attempts := []string{
		apkCleaned,
		payload,
		reRezkaTrashToken.ReplaceAllString(strings.ReplaceAll(payload, "//_//", ""), ""),
	}
	cleanedOld := payload
	for _, trash := range reRezkaTrashOld {
		if strings.Contains(cleanedOld, trash) {
			cleanedOld = strings.ReplaceAll(cleanedOld, trash, "")
		}
	}
	cleanedOld = reRezkaTrashToken.ReplaceAllString(strings.ReplaceAll(cleanedOld, "//_//", ""), "")
	attempts = append(attempts, cleanedOld)
	for _, attempt := range attempts {
		if decoded, err := decodeBase64Flexible(attempt); err == nil && decoded != "" {
			return strings.ReplaceAll(decoded, `\/`, "/")
		}
		if decoded, err := decodeLegacyBase64(attempt); err == nil && decoded != "" {
			return strings.ReplaceAll(decoded, `\/`, "/")
		}
	}
	return strings.ReplaceAll(raw, `\/`, "/")
}

func decodeLegacyBase64(raw string) (string, error) {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '+', r == '/':
			return r
		case r == '=', r == '-', r == '_':
			return r
		default:
			return -1
		}
	}, raw)
	clean = strings.NewReplacer("-", "+", "_", "/").Replace(clean)
	if pad := (4 - len(clean)%4) % 4; pad > 0 {
		clean += strings.Repeat("=", pad)
	}
	data, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (r *Rezka) get(ctx context.Context, rawURL, accept string) (string, error) {
	base, body, status, err := r.request(ctx, http.MethodGet, rawURL, nil, r.primaryBase()+"/", false)
	_ = base
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("rezka: %s HTTP %d", rawURL, status)
	}
	_ = accept
	return body, nil
}

func sitePath(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		if parsed, err := url.Parse(rawURL); err == nil {
			path := parsed.EscapedPath()
			if path == "" {
				path = "/"
			}
			if parsed.RawQuery != "" {
				path += "?" + parsed.RawQuery
			}
			return path
		}
	}
	if !strings.HasPrefix(rawURL, "/") {
		rawURL = "/" + rawURL
	}
	return rawURL
}

const (
	rezkaBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	rezkaAnubisAPI = "/.within.website/x/cmd/anubis/api/pass-challenge"
)

var reAnubisChallenge = regexp.MustCompile(`(?s)<script[^>]*id="anubis_challenge"[^>]*>(.*?)</script>`)

type anubisChallengeDoc struct {
	Rules struct {
		Algorithm  string `json:"algorithm"`
		Difficulty int    `json:"difficulty"`
	} `json:"rules"`
	Challenge struct {
		ID         string `json:"id"`
		Method     string `json:"method"`
		RandomData string `json:"randomData"`
		Difficulty int    `json:"difficulty"`
	} `json:"challenge"`
}

// solveAnubisChallenge parses the Anubis proof-of-work challenge page and
// returns the solution parameters for pass-challenge (fast algorithm:
// hex(sha256(randomData + nonce)) with the configured leading zero nibbles).
func solveAnubisChallenge(html string, elapsed time.Duration) (id, nonce, response string, err error) {
	match := reAnubisChallenge.FindStringSubmatch(html)
	if len(match) != 2 {
		return "", "", "", fmt.Errorf("anubis: challenge not found")
	}
	var doc anubisChallengeDoc
	if err := json.Unmarshal([]byte(strings.TrimSpace(match[1])), &doc); err != nil {
		return "", "", "", fmt.Errorf("anubis: challenge json: %w", err)
	}
	if doc.Challenge.ID == "" || doc.Challenge.RandomData == "" {
		return "", "", "", fmt.Errorf("anubis: incomplete challenge")
	}
	if doc.Challenge.Method != "" && doc.Challenge.Method != "fast" {
		return "", "", "", fmt.Errorf("anubis: unsupported method %q", doc.Challenge.Method)
	}
	difficulty := doc.Challenge.Difficulty
	if difficulty <= 0 {
		difficulty = doc.Rules.Difficulty
	}
	if difficulty < 0 || difficulty > 16 {
		return "", "", "", fmt.Errorf("anubis: unsupported difficulty %d", difficulty)
	}
	prefix := strings.Repeat("0", difficulty)
	sum := sha256.New()
	limit := 20_000_000
	for n := 0; n < limit; n++ {
		nonce = strconv.Itoa(n)
		sum.Reset()
		_, _ = sum.Write([]byte(doc.Challenge.RandomData))
		_, _ = sum.Write([]byte(nonce))
		response = hex.EncodeToString(sum.Sum(nil))
		if strings.HasPrefix(response, prefix) {
			_ = elapsed
			return doc.Challenge.ID, nonce, response, nil
		}
	}
	return "", "", "", fmt.Errorf("anubis: solution not found")
}

func (r *Rezka) doRequest(ctx context.Context, method, target string, form url.Values, referer string, xhr bool) (int, string, error) {
	var bodyReader io.Reader
	if method == http.MethodPost {
		bodyReader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bodyReader)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", rezkaBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,application/json;q=0.8,*/*;q=0.7")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("DNT", "1")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if xhr {
		req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("Pragma", "no-cache")
		req.Header.Set("Sec-Fetch-Dest", "empty")
		req.Header.Set("Sec-Fetch-Mode", "cors")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if parsed, perr := url.Parse(target); perr == nil && parsed.Scheme != "" {
			req.Header.Set("Origin", parsed.Scheme+"://"+parsed.Host)
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		}
	}
	if r.cookie != "" {
		req.Header.Set("Cookie", r.cookie)
	}
	resp, err := r.http.Do(req)
	if err != nil {
		return 0, "", err
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return resp.StatusCode, "", readErr
	}
	return resp.StatusCode, string(data), nil
}

func (r *Rezka) solveAnubis(ctx context.Context, base, html string) error {
	id, nonce, response, err := solveAnubisChallenge(html, 0)
	if err != nil {
		return err
	}
	params := url.Values{
		"id":          {id},
		"response":    {response},
		"nonce":       {nonce},
		"redir":       {"/"},
		"elapsedTime": {strconv.Itoa(10)},
	}
	passURL := strings.TrimRight(base, "/") + rezkaAnubisAPI + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, passURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", rezkaBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	client := *r.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("rezka: anubis pass-challenge: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound && resp.StatusCode != http.StatusSeeOther && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("rezka: anubis pass-challenge HTTP %d", resp.StatusCode)
	}
	return nil
}

// ensureAnubis primes the Anubis pass cookie by loading the site root and
// solving its proof-of-work challenge. Rezka may answer protected paths with
// HTTP 500 until the pass cookie is present.
func (r *Rezka) ensureAnubis(ctx context.Context) {
	r.anubisMu.Lock()
	defer r.anubisMu.Unlock()
	if !r.anubisPrimed.IsZero() && time.Since(r.anubisPrimed) < 15*time.Minute {
		return
	}
	_, body, status, err := r.request(ctx, http.MethodGet, "/", nil, r.primaryBase()+"/", false)
	if err == nil && status == http.StatusOK && !strings.Contains(body, "anubis_challenge") {
		r.anubisPrimed = time.Now()
	}
}

// request performs GET/POST across the primary base and mirrors. It retries
// the next mirror on transport errors or 5xx/429/403 responses.
func (r *Rezka) request(ctx context.Context, method, path string, form url.Values, referer string, xhr bool) (string, string, int, error) {
	if len(r.baseURL) == 0 {
		return "", "", 0, fmt.Errorf("rezka: нет base_url")
	}
	path = sitePath(path)
	var lastErr error
	var lastStatus int
	for _, base := range r.baseURL {
		target := ajaxBasePath(base, path)
		var data string
		var status int
		var err error
		for attempt := 0; attempt < 2; attempt++ {
			status, data, err = r.doRequest(ctx, method, target, form, referer, xhr)
			if err != nil {
				break
			}
			if !strings.Contains(data, "anubis_challenge") {
				break
			}
			if solveErr := r.solveAnubis(ctx, base, data); solveErr != nil {
				err = solveErr
				break
			}
		}
		if err != nil {
			lastErr = err
			continue
		}
		lastStatus = status
		if status == http.StatusForbidden || status == http.StatusTooManyRequests || status >= 500 {
			lastErr = fmt.Errorf("rezka: %s HTTP %d", target, status)
			continue
		}
		return base, data, status, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("rezka: HTTP %d", lastStatus)
	}
	return "", "", lastStatus, lastErr
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
