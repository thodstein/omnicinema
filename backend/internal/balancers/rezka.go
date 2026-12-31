package balancers

import (
	"context"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	"sync/atomic"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/release"
	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// Rezka is a balancer adapter for HDrezka/Rezka HTML pages and the
// /ajax/get_cdn_series/ endpoint (verified against lampac-nextgen Rezka module
// and the HDrezka Android app v2.2.5 HTTP profile). base_url, mirrors,
// app_headers_hosts, login_env/password_env and cookie env are declarative.
type Rezka struct {
	id              string
	baseURL         []string
	cookie          string
	loginName       string
	loginPassword   string
	appHeadersHosts map[string]bool
	http            *http.Client
	categories      []string

	anubisMu     sync.Mutex
	anubisPrimed time.Time

	baseMu        sync.Mutex
	preferredBase int

	loginMu  sync.Mutex
	loggedIn map[string]bool
}

// RezkaOptions declares the manifest-driven Rezka configuration.
type RezkaOptions struct {
	BaseURL         string
	Mirrors         []string
	Cookie          string
	Login           string
	Password        string
	AppHeadersHosts []string
	ID              string
	HTTP            *http.Client
}

const (
	rezkaBrowserUA    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	rezkaAPKUserAgent = "Mozilla/5.0 (Linux; Android 14; samsung) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	rezkaAPKVersion   = "2.2.5"
	rezkaAPKPackage   = "com.falcofemoralis.hdrezkaapp"
	rezkaAPKCookies   = "hdmbbs=1; dle_user_taken=1; allowed_comments=1; _ym_isad=1; _ym_visorc=b; dle_newpm=0"
	rezkaAnubisAPI    = "/.within.website/x/cmd/anubis/api/pass-challenge"
)

// NewRezkaWithOptions creates a Rezka balancer adapter from the full manifest
// entry (mirrors, APK-header hosts and account env credentials included).
func NewRezkaWithOptions(opts RezkaOptions) *Rezka {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = "rezka_adapter"
	}
	httpClient := opts.HTTP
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
	for _, candidate := range append([]string{opts.BaseURL}, opts.Mirrors...) {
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
	base := ""
	if len(bases) > 0 {
		base = bases[0]
	}
	// Redirect guard: upstream redirects must never reach local/private hosts.
	httpClient = newRedirectValidatingClient(httpClient, base)
	adapter := &Rezka{
		id:              id,
		baseURL:         bases,
		cookie:          strings.TrimSpace(opts.Cookie),
		loginName:       strings.TrimSpace(opts.Login),
		loginPassword:   strings.TrimSpace(opts.Password),
		appHeadersHosts: normalizeRezkaHosts(opts.AppHeadersHosts),
		http:            httpClient,
		loggedIn:        map[string]bool{},
	}
	// Prefer an APK-header mirror first when configured: the plain web hosts
	// are usually the login portal for anonymous clients.
	if adapter.preferredBase == 0 {
		for i, base := range bases {
			if adapter.isAppHost(hostFromBase(base)) {
				adapter.preferredBase = i
				break
			}
		}
	}
	return adapter
}

// NewRezka keeps the legacy constructor used by existing callers/tests.
func NewRezka(baseURL string, mirrors []string, cookie, id string, httpClient *http.Client) *Rezka {
	return NewRezkaWithOptions(RezkaOptions{
		BaseURL: baseURL,
		Mirrors: mirrors,
		Cookie:  cookie,
		ID:      id,
		HTTP:    httpClient,
	})
}

// ID implements streams.Balancer.
func (r *Rezka) ID() string { return r.id }

// SetCategories applies the declarative categories from the manifest.
func (r *Rezka) SetCategories(categories []string) {
	r.categories = normalizeCategories(categories)
}

// AppliesTo restricts Rezka to movie/series/dorama/kids requests.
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
	if favs == "" {
		// The Android app sends a random UUID when ctrl_favs is absent from
		// the page (new mirrors omit the hidden input).
		favs = randomUUIDv4()
	}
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
		Success  json.RawMessage `json:"success"`
		Message  string          `json:"message"`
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
		if message := sanitizeRezkaMessage(payload.Message); message != "" {
			return nil, fmt.Errorf("rezka: ajax: %s", message)
		}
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
		validated, validateErr := validateEmbedURL(link.url, r.primaryBase())
		if validateErr != nil {
			continue
		}
		link.url = validated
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

func (r *Rezka) baseOrder() []int {
	r.baseMu.Lock()
	defer r.baseMu.Unlock()
	n := len(r.baseURL)
	out := make([]int, 0, n)
	if n == 0 {
		return out
	}
	start := r.preferredBase
	if start < 0 || start >= n {
		start = 0
	}
	for i := 0; i < n; i++ {
		out = append(out, (start+i)%n)
	}
	return out
}

func (r *Rezka) setPreferredBase(idx int) {
	r.baseMu.Lock()
	r.preferredBase = idx
	r.baseMu.Unlock()
}

func hostFromBase(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return ""
	}
	return normalizeTargetHost(parsed.Hostname())
}

func normalizeRezkaHosts(hosts []string) map[string]bool {
	out := make(map[string]bool, len(hosts))
	for _, raw := range hosts {
		host := strings.TrimSpace(raw)
		if host == "" {
			continue
		}
		if strings.Contains(host, "://") || strings.Contains(host, "/") {
			host = hostFromBase(host)
		}
		host = normalizeTargetHost(host)
		if host != "" {
			out[host] = true
		}
	}
	return out
}

func (r *Rezka) isAppHost(host string) bool {
	if len(r.appHeadersHosts) == 0 {
		return false
	}
	return r.appHeadersHosts[normalizeTargetHost(host)]
}

func (r *Rezka) hasLoginCreds() bool {
	return r.loginName != "" && r.loginPassword != ""
}

func rezkaBaseKey(base string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(base), "/"))
}

func (r *Rezka) invalidateLogin(base string) {
	r.loginMu.Lock()
	delete(r.loggedIn, rezkaBaseKey(base))
	r.loginMu.Unlock()
}

// login authenticates the adapter's account on a single mirror. It posts the
// Android app login form (/ajax/login/) and relies on the cookie jar to keep
// PHPSESSID + dle_user_id/dle_password. The password never appears in errors.
func (r *Rezka) login(ctx context.Context, base string) error {
	if !r.hasLoginCreds() {
		return fmt.Errorf("rezka: не заданы логин/пароль аккаунта (REZKA_LOGIN/REZKA_PASSWORD)")
	}
	key := rezkaBaseKey(base)
	r.loginMu.Lock()
	defer r.loginMu.Unlock()
	if r.loggedIn[key] {
		return nil
	}
	trimmedBase := strings.TrimRight(base, "/")
	form := url.Values{}
	form.Set("login_name", r.loginName)
	form.Set("login_password", r.loginPassword)
	form.Set("login_not_save", "0")
	target := trimmedBase + "/ajax/login/"
	status, body, err := r.doRequest(ctx, http.MethodPost, target, form, trimmedBase+"/", true)
	if err != nil {
		var portal *rezkaPortalError
		if errors.As(err, &portal) {
			return portal
		}
		msg := err.Error()
		msg = strings.ReplaceAll(msg, r.loginPassword, "***")
		msg = strings.ReplaceAll(msg, r.loginName, "***")
		return fmt.Errorf("rezka: вход не выполнен: %s", msg)
	}
	if status != http.StatusOK {
		return fmt.Errorf("rezka: вход не выполнен: HTTP %d", status)
	}
	if !rezkaLoginSucceeded([]byte(body)) {
		message := sanitizeRezkaMessage(rezkaResponseMessage([]byte(body)))
		message = strings.ReplaceAll(message, r.loginPassword, "***")
		message = strings.ReplaceAll(message, r.loginName, "***")
		if message == "" {
			message = "некорректный ответ сервера"
		}
		return &rezkaAuthError{Message: message}
	}
	r.loggedIn[key] = true
	return nil
}

func rezkaLoginSucceeded(body []byte) bool {
	var payload struct {
		Success json.RawMessage `json:"success"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return false
	}
	return rezkaJSONBool(payload.Success)
}

func rezkaJSONBool(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return false
	}
	var flag bool
	if json.Unmarshal(raw, &flag) == nil {
		return flag
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return number.String() != "0" && number.String() != ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		switch strings.ToLower(strings.TrimSpace(text)) {
		case "true", "1", "yes":
			return true
		}
	}
	return false
}

func rezkaResponseMessage(body []byte) string {
	var payload struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	return firstNonEmpty(payload.Message, payload.Error)
}

func sanitizeRezkaMessage(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = html.UnescapeString(reRezkaTagStrip.ReplaceAllString(raw, " "))
	raw = strings.Join(strings.Fields(raw), " ")
	if len([]rune(raw)) > 200 {
		raw = string([]rune(raw)[:200])
	}
	return raw
}

type rezkaAuthError struct {
	Message string
}

func (e *rezkaAuthError) Error() string {
	msg := strings.TrimSpace(e.Message)
	if msg == "" {
		msg = "неверные учётные данные"
	}
	return "rezka: вход не выполнен: " + msg
}

type rezkaPortalError struct {
	Base     string
	Location string
}

func (e *rezkaPortalError) Error() string {
	host := ""
	if location := strings.TrimSpace(e.Location); location != "" {
		if parsed, err := url.Parse(location); err == nil && parsed.Host != "" {
			host = parsed.Host
		}
	}
	if host == "" {
		host = hostFromBase(e.Base)
	}
	if host == "" {
		return "rezka: требуется вход в аккаунт (login-портал)"
	}
	return fmt.Sprintf("rezka: требуется вход в аккаунт (%s login-портал)", host)
}

type rezkaForbiddenError struct {
	Base      string
	IPBlocked bool
}

func (e *rezkaForbiddenError) Error() string {
	if e.IPBlocked {
		return "rezka: доступ ограничен по IP/VPN (403/105)"
	}
	return "rezka: HTTP 403 (возможно, требуется вход в аккаунт)"
}

type rezkaSessionError struct{}

func (e *rezkaSessionError) Error() string {
	return "rezka: сессия истекла — задайте REZKA_LOGIN/REZKA_PASSWORD или REZKA_COOKIE"
}

var reRezkaLoginTitle = regexp.MustCompile(`(?is)<title>[^<]*вход[^<]*</title>`)

// isRezkaLoginPage detects the login-portal page (hdrezka.sb) so it is never
// parsed as a film/series page.
func isRezkaLoginPage(body string) bool {
	if body == "" {
		return false
	}
	if reRezkaLoginTitle.MatchString(body) {
		return true
	}
	lower := strings.ToLower(body)
	if strings.Contains(lower, "вход на hdrezka") {
		return true
	}
	if strings.Contains(lower, `name="login_name"`) && strings.Contains(lower, `name="login_password"`) {
		if !strings.Contains(lower, "data-translator_id") && !strings.Contains(lower, `id="ctrl_favs"`) &&
			!strings.Contains(lower, "b-content__inline_item") &&
			(strings.Contains(lower, "login_not_save") || strings.Contains(lower, `action="/ajax/login/"`) || strings.Contains(lower, "вход")) {
			return true
		}
	}
	return false
}

func isRezkaAccessBlocked(body string) bool {
	lower := strings.ToLower(body)
	if !strings.Contains(lower, "ошибка доступа") {
		return false
	}
	return strings.Contains(lower, "105") || strings.Contains(lower, "403")
}

func isRezkaSessionExpired(body string) bool {
	// Keep the check to short JSON/error bodies: full pages may embed JS
	// strings with similar wording.
	if len(body) > 8192 {
		return false
	}
	lower := strings.ToLower(body)
	return strings.Contains(lower, "сессия истекла") ||
		strings.Contains(lower, "время сессии истекло") ||
		strings.Contains(lower, "session expired") ||
		strings.Contains(lower, "session has expired")
}

func ajaxBasePath(base, path string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return base + "/" + strings.TrimLeft(path, "/")
}

func refererForBase(referer, base, primary string) string {
	referer = strings.TrimSpace(referer)
	if referer == "" {
		return strings.TrimRight(base, "/") + "/"
	}
	if primary != "" && strings.HasPrefix(referer, primary) {
		return strings.TrimRight(base, "/") + strings.TrimPrefix(referer, primary)
	}
	return referer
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

var (
	reRezkaLinkEntry = regexp.MustCompile(`\[([^\]]+)\]([^,\[]+)`)
	reRezkaLinkURL   = regexp.MustCompile(`https?://[^\[\n\r, ]+`)
)

func parseRezkaLinks(decoded string) []rezkaLink {
	var out []rezkaLink
	seen := map[string]bool{}
	for _, match := range reRezkaLinkEntry.FindAllStringSubmatch(decoded, -1) {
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
		urlMatch := reRezkaLinkURL.FindString(value)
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

const (
	// maxAnubisDifficulty bounds the proof-of-work work unit: 6 leading hex
	// zeros already need ~16.7M sha256 attempts on average, anything above
	// would stall the resolve pipeline instead of failing fast.
	maxAnubisDifficulty    = 6
	rezkaAnubisSolveBudget = 5 * time.Second
	rezkaAnubisIterations  = 20_000_000
	rezkaAnubisCheckEvery  = 2048
)

// solveAnubisChallenge parses the Anubis proof-of-work challenge page and
// returns the solution parameters for pass-challenge (fast algorithm:
// hex(sha256(randomData + nonce)) with the configured leading zero nibbles).
// The solver respects ctx cancellation and a bounded budget (elapsed, or
// rezkaAnubisSolveBudget when elapsed <= 0).
func solveAnubisChallenge(ctx context.Context, html string, elapsed time.Duration) (id, nonce, response string, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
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
	if difficulty < 0 {
		return "", "", "", fmt.Errorf("anubis: unsupported difficulty %d", difficulty)
	}
	if difficulty > maxAnubisDifficulty {
		return "", "", "", fmt.Errorf("anubis: слишком высокая сложность %d", difficulty)
	}
	budget := elapsed
	if budget <= 0 {
		budget = rezkaAnubisSolveBudget
	}
	deadline := time.Now().Add(budget)
	prefix := strings.Repeat("0", difficulty)
	sum := sha256.New()
	for n := 0; n < rezkaAnubisIterations; n++ {
		if n%rezkaAnubisCheckEvery == 0 {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", "", "", ctxErr
			}
			if time.Now().After(deadline) {
				return "", "", "", fmt.Errorf("anubis: превышен лимит времени решения")
			}
		}
		nonce = strconv.Itoa(n)
		sum.Reset()
		_, _ = sum.Write([]byte(doc.Challenge.RandomData))
		_, _ = sum.Write([]byte(nonce))
		response = hex.EncodeToString(sum.Sum(nil))
		if strings.HasPrefix(response, prefix) {
			return doc.Challenge.ID, nonce, response, nil
		}
	}
	return "", "", "", fmt.Errorf("anubis: solution not found")
}

// mergeRezkaCookies merges cookie strings ("a=1; b=2") preserving order; later
// values override earlier ones with the same name (env cookie over APK
// defaults, jar cookies appended afterwards by net/http).
func mergeRezkaCookies(parts ...string) string {
	type cookiePair struct{ name, value string }
	var pairs []cookiePair
	index := map[string]int{}
	for _, part := range parts {
		for _, segment := range strings.Split(part, ";") {
			segment = strings.TrimSpace(segment)
			if segment == "" {
				continue
			}
			eq := strings.Index(segment, "=")
			if eq <= 0 {
				continue
			}
			name := strings.TrimSpace(segment[:eq])
			value := strings.TrimSpace(segment[eq+1:])
			if name == "" {
				continue
			}
			if i, ok := index[name]; ok {
				pairs[i].value = value
				continue
			}
			index[name] = len(pairs)
			pairs = append(pairs, cookiePair{name: name, value: value})
		}
	}
	out := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		out = append(out, pair.name+"="+pair.value)
	}
	return strings.Join(out, "; ")
}

var rezkaUUIDCounter atomic.Uint64

// randomUUIDv4 returns a random RFC 4122 version 4 UUID for the favs form
// field when the page does not carry ctrl_favs.
func randomUUIDv4() string {
	var b [16]byte
	if _, err := crand.Read(b[:]); err != nil {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d-%d", time.Now().UnixNano(), rezkaUUIDCounter.Add(1))))
		copy(b[:], sum[:16])
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// doRequest performs a single HTTP request with either the browser profile or
// the HDrezka Android app profile (for app_headers_hosts), merging the APK
// static cookies, the env cookie and the cookie jar. Redirects into a login
// portal are stopped via a per-request CheckRedirect policy.
func (r *Rezka) doRequest(ctx context.Context, method, target string, form url.Values, referer string, xhr bool) (int, string, error) {
	var bodyReader io.Reader
	if method == http.MethodPost && form != nil {
		bodyReader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bodyReader)
	if err != nil {
		return 0, "", err
	}
	parsedTarget, _ := url.Parse(target)
	appHost := false
	targetHost := ""
	if parsedTarget != nil {
		targetHost = normalizeTargetHost(parsedTarget.Hostname())
		appHost = r.isAppHost(targetHost)
	}
	userAgent := rezkaBrowserUA
	if appHost {
		userAgent = rezkaAPKUserAgent
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,application/json;q=0.8,*/*;q=0.7")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("DNT", "1")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if appHost {
		req.Header.Set("X-Hdrezka-Android-App", "1")
		req.Header.Set("X-Hdrezka-Android-App-Version", rezkaAPKVersion)
		if xhr {
			req.Header.Set("X-Requested-With", "XMLHttpRequest")
		} else {
			req.Header.Set("X-Requested-With", rezkaAPKPackage)
		}
	}
	if xhr {
		req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
		if !appHost {
			req.Header.Set("X-Requested-With", "XMLHttpRequest")
		}
		req.Header.Set("Pragma", "no-cache")
		req.Header.Set("Sec-Fetch-Dest", "empty")
		req.Header.Set("Sec-Fetch-Mode", "cors")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if parsedTarget != nil && parsedTarget.Scheme != "" {
			req.Header.Set("Origin", parsedTarget.Scheme+"://"+parsedTarget.Host)
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		}
	}
	var cookieHeader string
	if appHost {
		cookieHeader = mergeRezkaCookies(rezkaAPKCookies, r.cookie)
	} else {
		cookieHeader = mergeRezkaCookies(r.cookie)
	}
	if cookieHeader != "" {
		req.Header.Set("Cookie", cookieHeader)
	}
	client := r.clientForHost(targetHost)
	resp, err := client.Do(req)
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

// clientForHost returns a shallow client clone that refuses redirects into a
// login portal (path /login or a host outside the configured mirrors).
func (r *Rezka) clientForHost(originalHost string) *http.Client {
	cloned := *r.http
	baseHosts := map[string]bool{}
	for _, base := range r.baseURL {
		if host := hostFromBase(base); host != "" {
			baseHosts[host] = true
		}
	}
	previous := r.http.CheckRedirect
	cloned.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("rezka: слишком много редиректов")
		}
		if req.URL == nil {
			return errors.New("rezka: некорректный редирект")
		}
		location := req.URL.String()
		targetHost := normalizeTargetHost(req.URL.Hostname())
		if strings.Contains(strings.ToLower(req.URL.Path), "/login") {
			return &rezkaPortalError{Base: originalHost, Location: location}
		}
		if targetHost != originalHost && !baseHosts[targetHost] {
			return &rezkaPortalError{Base: originalHost, Location: location}
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &cloned
}

func (r *Rezka) solveAnubis(ctx context.Context, base, html string) error {
	started := time.Now()
	id, nonce, response, err := solveAnubisChallenge(ctx, html, 0)
	if err != nil {
		return err
	}
	// Anubis expects a positive elapsed-time marker; report the measured solve
	// duration in milliseconds with a small floor.
	elapsedMS := time.Since(started).Milliseconds()
	if elapsedMS < 10 {
		elapsedMS = 10
	}
	params := url.Values{
		"id":          {id},
		"response":    {response},
		"nonce":       {nonce},
		"redir":       {"/"},
		"elapsedTime": {strconv.FormatInt(elapsedMS, 10)},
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

type rezkaBaseResult struct {
	body   string
	status int
}

// request performs GET/POST across the primary base and mirrors, preferring
// the last working mirror. Auth-required responses trigger one transparent
// login (when REZKA_LOGIN/REZKA_PASSWORD are configured) and then retry the
// same mirror; portal/403/session errors follow the mirror fallback chain.
func (r *Rezka) request(ctx context.Context, method, path string, form url.Values, referer string, xhr bool) (string, string, int, error) {
	if len(r.baseURL) == 0 {
		return "", "", 0, fmt.Errorf("rezka: нет base_url")
	}
	path = sitePath(path)
	var lastErr error
	var portalErr *rezkaPortalError
	var ipErr *rezkaForbiddenError
	var sessionErr *rezkaSessionError
	var lastStatus int
	for _, idx := range r.baseOrder() {
		if err := ctx.Err(); err != nil {
			if lastErr != nil {
				return "", "", lastStatus, lastErr
			}
			return "", "", lastStatus, err
		}
		base := r.baseURL[idx]
		baseReferer := refererForBase(referer, base, r.primaryBase())
		result, err := r.requestOnBase(ctx, base, method, path, form, baseReferer, xhr)
		if err == nil {
			r.setPreferredBase(idx)
			return base, result.body, result.status, nil
		}
		if result.status != 0 {
			lastStatus = result.status
		}
		var authErr *rezkaAuthError
		if errors.As(err, &authErr) {
			// Wrong credentials cannot be fixed by another mirror.
			return "", "", lastStatus, authErr
		}
		var portal *rezkaPortalError
		var forbidden *rezkaForbiddenError
		var expired *rezkaSessionError
		switch {
		case errors.As(err, &portal):
			portalErr = portal
			lastErr = err
		case errors.As(err, &forbidden):
			if forbidden.IPBlocked {
				ipErr = forbidden
			}
			lastErr = err
		case errors.As(err, &expired):
			sessionErr = expired
			lastErr = err
		default:
			lastErr = err
		}
	}
	switch {
	case ipErr != nil:
		return "", "", lastStatus, ipErr
	case sessionErr != nil:
		return "", "", lastStatus, sessionErr
	case portalErr != nil:
		return "", "", lastStatus, portalErr
	case lastErr != nil:
		return "", "", lastStatus, lastErr
	default:
		return "", "", lastStatus, fmt.Errorf("rezka: HTTP %d", lastStatus)
	}
}

func (r *Rezka) requestOnBase(ctx context.Context, base, method, path string, form url.Values, referer string, xhr bool) (rezkaBaseResult, error) {
	target := ajaxBasePath(base, path)
	var result rezkaBaseResult
	loginRetried := false
	for attempt := 0; attempt < 4; attempt++ {
		status, data, err := r.fetchWithAnubis(ctx, base, method, target, form, referer, xhr)
		if err != nil {
			var portal *rezkaPortalError
			if errors.As(err, &portal) {
				if r.hasLoginCreds() && !loginRetried {
					r.invalidateLogin(base)
					if loginErr := r.login(ctx, base); loginErr != nil {
						return result, loginErr
					}
					loginRetried = true
					continue
				}
				return result, portal
			}
			return result, err
		}
		result = rezkaBaseResult{body: data, status: status}

		// Login portal served as a regular page: never parse it as content.
		if isRezkaLoginPage(data) {
			if r.hasLoginCreds() && !loginRetried {
				r.invalidateLogin(base)
				if loginErr := r.login(ctx, base); loginErr != nil {
					return result, loginErr
				}
				loginRetried = true
				continue
			}
			return result, &rezkaPortalError{Base: base}
		}

		// AJAX/JSON "session expired" (may arrive as HTTP 200 or 403).
		if isRezkaSessionExpired(data) {
			if r.hasLoginCreds() && !loginRetried {
				r.invalidateLogin(base)
				if loginErr := r.login(ctx, base); loginErr != nil {
					return result, loginErr
				}
				loginRetried = true
				continue
			}
			return result, &rezkaSessionError{}
		}

		// HTTP 403: distinguish geo/IP block (105/403) from auth-required.
		if status == http.StatusForbidden {
			if isRezkaAccessBlocked(data) {
				return result, &rezkaForbiddenError{Base: base, IPBlocked: true}
			}
			if r.hasLoginCreds() && !loginRetried {
				r.invalidateLogin(base)
				if loginErr := r.login(ctx, base); loginErr != nil {
					return result, loginErr
				}
				loginRetried = true
				continue
			}
			return result, &rezkaForbiddenError{Base: base}
		}

		// 405 on the AJAX endpoint is the login portal answering the request.
		if status == http.StatusMethodNotAllowed && (xhr || strings.Contains(path, "/ajax/")) {
			if r.hasLoginCreds() && !loginRetried {
				r.invalidateLogin(base)
				if loginErr := r.login(ctx, base); loginErr != nil {
					return result, loginErr
				}
				loginRetried = true
				continue
			}
			return result, &rezkaPortalError{Base: base}
		}

		if status == http.StatusTooManyRequests || status >= 500 {
			return result, fmt.Errorf("rezka: %s HTTP %d", target, status)
		}
		if strings.Contains(data, "anubis_challenge") {
			return result, fmt.Errorf("rezka: Anubis-проверка не пройдена")
		}
		return result, nil
	}
	return result, fmt.Errorf("rezka: не удалось выполнить запрос (%s)", target)
}

func (r *Rezka) fetchWithAnubis(ctx context.Context, base, method, target string, form url.Values, referer string, xhr bool) (int, string, error) {
	status, data, err := r.doRequest(ctx, method, target, form, referer, xhr)
	if err != nil {
		return status, data, err
	}
	if !strings.Contains(data, "anubis_challenge") {
		return status, data, nil
	}
	if solveErr := r.solveAnubis(ctx, base, data); solveErr != nil {
		return status, data, solveErr
	}
	return r.doRequest(ctx, method, target, form, referer, xhr)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
