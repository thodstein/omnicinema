package balancers

// Адаптировано из n0madic/go-filmix (MIT License).
// Оригинал: https://github.com/n0madic/go-filmix
// Copyright (c) 2026 nomadic.
//
// Разрешение MIT: копии или существенные части этого кода могут
// распространяться только с сохранением уведомления об авторских правах и
// текста лицензии; код предоставляется «как есть», без гарантий.

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	"unicode"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	filmixProviderName    = "filmix"
	filmixDefaultID       = "filmix_adapter"
	filmixBrowserUA       = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/121.0.0.0 Safari/537.36"
	filmixAPISuffix       = "/api/v2"
	filmixSessionTTL      = 30 * time.Minute
	filmixBaseTTL         = 30 * time.Minute
	filmixMaxResponse     = 16 << 20
	filmixMaxOptions      = 12
	filmixGuestQualityCap = 480
)

// filmixDevice emulates the Android app device fingerprint the mobile API
// expects in query parameters (n0madic/go-filmix defaults).
type filmixDevice struct {
	Name   string
	Vendor string
	OS     string
	APK    string
}

var filmixDefaultDevice = filmixDevice{
	Name:   "go-filmix",
	Vendor: "Xiaomi",
	OS:     "11",
	APK:    "2.0.9",
}

// FilmixOptions declares the manifest-driven Filmix configuration. Entries of
// BaseURL/Mirrors are split by shape: URLs whose path ends with "/api/v2" are
// mobile API hosts (search/post), the rest are website mirrors (login,
// player-data). Site mirrors live in Mirrors when BaseURL is the API host.
type FilmixOptions struct {
	BaseURL  string
	Mirrors  []string
	Login    string
	Password string
	ID       string
	HTTP     *http.Client
}

type filmixSession struct {
	client     *http.Client
	expiresAt  time.Time
	authorized bool
}

type filmixLoginCall struct {
	done chan struct{}
	err  error
}

// Filmix is a balancer adapter for Filmix. It searches the mobile API
// (/api/v2/search, device parameters as in n0madic/go-filmix), authenticates
// the website session with login/password (POST /engine/ajax/user_auth.php),
// warm-ups /play/{id} and decodes the #2-obfuscated /api/movies/player-data
// payloads (5 fixed base64 garbage chunks, split or contiguous) to obtain
// direct CDN quality links. When the site path is unavailable it falls back to
// the mobile API post links capped at 480p (guest CDN previews above 480p).
type Filmix struct {
	id         string
	apiBases   []string
	siteBases  []string
	login      string
	password   string
	http       *http.Client
	categories []string
	deviceID   string

	baseMu      sync.Mutex
	aliveAPI    string
	aliveAPIAt  time.Time
	aliveSite   string
	aliveSiteAt time.Time

	authMu     sync.Mutex
	sessions   map[string]*filmixSession
	loginCalls map[string]*filmixLoginCall
}

// NewFilmix creates a Filmix balancer adapter. Credentials are optional at
// construction time: an adapter without login/password answers SearchRequest
// with an auth-required ErrNoMatch without any network call.
func NewFilmix(opts FilmixOptions) *Filmix {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = filmixDefaultID
	}
	httpClient := opts.HTTP
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	apiBases, siteBases := filmixSplitBases(opts.BaseURL, opts.Mirrors)
	validationBase := strings.TrimSpace(opts.BaseURL)
	if validationBase == "" {
		if len(siteBases) > 0 {
			validationBase = siteBases[0]
		} else if len(apiBases) > 0 {
			validationBase = apiBases[0]
		}
	}
	return &Filmix{
		id:         id,
		apiBases:   apiBases,
		siteBases:  siteBases,
		login:      strings.TrimSpace(opts.Login),
		password:   strings.TrimSpace(opts.Password),
		http:       newRedirectValidatingClient(httpClient, validationBase),
		deviceID:   filmixGenerateDeviceID(),
		sessions:   map[string]*filmixSession{},
		loginCalls: map[string]*filmixLoginCall{},
	}
}

// filmixSplitBases separates ordered BaseURL + Mirrors entries into mobile API
// hosts (path suffix /api/v2) and website mirrors, keeping their relative
// order and de-duplicating case-insensitively. When only website mirrors are
// configured, "site + /api/v2" is added as a last-resort API candidate.
func filmixSplitBases(primary string, mirrors []string) (apiBases, siteBases []string) {
	seenAPI := map[string]bool{}
	seenSite := map[string]bool{}
	for _, raw := range append([]string{primary}, mirrors...) {
		trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
		if trimmed == "" {
			continue
		}
		parsed, err := url.Parse(trimmed)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			continue
		}
		normalized := parsed.String()
		key := strings.ToLower(normalized)
		if strings.HasSuffix(strings.ToLower(parsed.Path), filmixAPISuffix) {
			if !seenAPI[key] {
				seenAPI[key] = true
				apiBases = append(apiBases, normalized)
			}
			continue
		}
		if !seenSite[key] {
			seenSite[key] = true
			siteBases = append(siteBases, normalized)
		}
	}
	if len(apiBases) == 0 && len(siteBases) > 0 {
		for _, site := range siteBases {
			candidate := strings.TrimRight(site, "/") + filmixAPISuffix
			key := strings.ToLower(candidate)
			if seenAPI[key] {
				continue
			}
			seenAPI[key] = true
			apiBases = append(apiBases, candidate)
		}
	}
	return apiBases, siteBases
}

func filmixGenerateDeviceID() string {
	var b [8]byte
	if _, err := crand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%016x", uint64(time.Now().UnixNano()))
}

// ID implements streams.Balancer.
func (f *Filmix) ID() string { return f.id }

// SetCategories applies the declarative categories from the manifest.
func (f *Filmix) SetCategories(categories []string) {
	f.categories = normalizeCategories(categories)
}

// AppliesTo restricts Filmix to its manifest categories (movies/series by
// default) and rejects Kids profile requests entirely (no age metadata).
func (f *Filmix) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if len(f.categories) > 0 {
		return categoryAllows(req, f.categories...)
	}
	return categoryAllows(req, "movies", "series", "doramas")
}

// Search implements streams.Balancer.
func (f *Filmix) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return f.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer. Without configured
// credentials it returns an auth-required ErrNoMatch immediately (no network
// calls). Otherwise it finds the Filmix post (direct MediaID/SourceURL id or
// mobile API search), resolves the website player-data when a site mirror is
// configured and falls back to mobile API post links capped at 480p.
func (f *Filmix) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if f.login == "" || f.password == "" {
		return nil, fmt.Errorf("filmix: требуется вход в аккаунт (FILMIX_USER/FILMIX_PASS): %w", streams.ErrNoMatch)
	}
	if id := filmixDirectID(req); id > 0 {
		post := &filmixPost{ID: id, Title: firstNonEmpty(req.Title, req.OriginalTitle), Year: req.Year}
		if len(f.apiBases) > 0 {
			meta, err := f.fetchPost(ctx, id)
			if err == nil && meta != nil {
				post = meta
			} else if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		options, err := f.resolvePost(ctx, post, req)
		if len(options) > 0 {
			return options, nil
		}
		if err == nil {
			return nil, fmt.Errorf("filmix: %w", streams.ErrNoMatch)
		}
		return nil, err
	}
	title := firstNonEmpty(req.Title, req.OriginalTitle)
	if title == "" {
		return nil, errors.New("filmix: пустой запрос")
	}
	if len(f.apiBases) == 0 {
		return nil, errors.New("filmix: в манифесте не задан API-хост (…/api/v2)")
	}
	var (
		candidates  []filmixSearchItem
		searchErr   error
		anySearchOK bool
	)
	for _, query := range uniqueNonEmpty(req.Title, req.OriginalTitle) {
		items, err := f.apiSearch(ctx, query)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			searchErr = err
			continue
		}
		anySearchOK = true
		filtered := filmixFilterSearchItems(items, req)
		if len(filtered) > 0 {
			candidates = filtered
			break
		}
	}
	if len(candidates) == 0 {
		if !anySearchOK && searchErr != nil {
			return nil, searchErr
		}
		return nil, fmt.Errorf("filmix: %w", streams.ErrNoMatch)
	}
	var errs []error
	for _, item := range candidates {
		post := &filmixPost{
			ID:            item.ID,
			Title:         item.Title,
			OriginalTitle: item.OriginalTitle,
			Year:          item.Year,
			Section:       item.Section,
		}
		options, err := f.resolvePost(ctx, post, req)
		if len(options) > 0 {
			return options, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			var authErr *filmixAuthError
			if errors.As(err, &authErr) {
				return nil, err
			}
			errs = append(errs, err)
		}
	}
	if len(errs) == 0 {
		return nil, fmt.Errorf("filmix: %w", streams.ErrNoMatch)
	}
	allNoMatch := true
	for _, err := range errs {
		if !errors.Is(err, streams.ErrNoMatch) {
			allNoMatch = false
			break
		}
	}
	if allNoMatch {
		return nil, errs[0]
	}
	return nil, errors.Join(errs...)
}

// resolvePost resolves one post: website player-data path first, then the
// mobile API post links fallback (480p guest cap).
func (f *Filmix) resolvePost(ctx context.Context, post *filmixPost, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	var siteErr, mobileErr error
	if len(f.siteBases) > 0 {
		options, err := f.resolveSite(ctx, post, req)
		if len(options) > 0 {
			return options, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil {
			err = fmt.Errorf("filmix: %w", streams.ErrNoMatch)
		}
		var authErr *filmixAuthError
		if errors.As(err, &authErr) {
			return nil, err
		}
		siteErr = err
	}
	if len(f.apiBases) > 0 {
		options, err := f.resolveMobile(ctx, post, req)
		if len(options) > 0 {
			return options, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil {
			err = fmt.Errorf("filmix: %w", streams.ErrNoMatch)
		}
		mobileErr = err
	}
	if siteErr != nil && errors.Is(siteErr, streams.ErrNoMatch) {
		return nil, siteErr
	}
	switch {
	case siteErr != nil && mobileErr != nil:
		if errors.Is(mobileErr, streams.ErrNoMatch) {
			return nil, siteErr
		}
		return nil, errors.Join(siteErr, mobileErr)
	case siteErr != nil:
		return nil, siteErr
	case mobileErr != nil:
		return nil, mobileErr
	default:
		return nil, fmt.Errorf("filmix: %w", streams.ErrNoMatch)
	}
}

// filmixNetError marks transport-level failures so base/mirror failover only
// advances on network errors and stops on any HTTP response.
type filmixNetError struct{ err error }

func (e *filmixNetError) Error() string { return e.err.Error() }
func (e *filmixNetError) Unwrap() error { return e.err }

func filmixIsNetError(err error) bool {
	var netErr *filmixNetError
	return errors.As(err, &netErr)
}

// filmixAuthError is returned when the site rejects the configured account.
// It intentionally never includes the password.
type filmixAuthError struct{}

func (e *filmixAuthError) Error() string {
	return "filmix: вход не выполнен: неверный логин или пароль"
}

var errFilmixSessionExpired = errors.New("filmix: сессия сайта истекла")

func (f *Filmix) orderedAPIBases() []string {
	f.baseMu.Lock()
	alive := f.aliveAPI
	fresh := alive != "" && time.Now().Before(f.aliveAPIAt)
	f.baseMu.Unlock()
	out := make([]string, 0, len(f.apiBases))
	if fresh {
		out = append(out, alive)
	}
	for _, base := range f.apiBases {
		if fresh && base == alive {
			continue
		}
		out = append(out, base)
	}
	return out
}

func (f *Filmix) orderedSiteBases() []string {
	f.baseMu.Lock()
	alive := f.aliveSite
	fresh := alive != "" && time.Now().Before(f.aliveSiteAt)
	f.baseMu.Unlock()
	out := make([]string, 0, len(f.siteBases))
	if fresh {
		out = append(out, alive)
	}
	for _, base := range f.siteBases {
		if fresh && base == alive {
			continue
		}
		out = append(out, base)
	}
	return out
}

func (f *Filmix) markAliveAPI(base string) {
	f.baseMu.Lock()
	f.aliveAPI = base
	f.aliveAPIAt = time.Now().Add(filmixBaseTTL)
	f.baseMu.Unlock()
}

func (f *Filmix) markAliveSite(base string) {
	f.baseMu.Lock()
	f.aliveSite = base
	f.aliveSiteAt = time.Now().Add(filmixBaseTTL)
	f.baseMu.Unlock()
}

// ssrfBase returns the reference base URL used by validateEmbedURL: public
// manifests validate strictly, local test bases keep local URLs allowed.
func (f *Filmix) ssrfBase() string {
	if len(f.siteBases) > 0 {
		return f.siteBases[0]
	}
	if len(f.apiBases) > 0 {
		return f.apiBases[0]
	}
	return ""
}

// apiURL composes an API URL with the device query parameters the Filmix
// mobile API requires (user_dev_id/name/vendor/os/apk, token when present).
func (f *Filmix) apiURL(base, path string, extra url.Values) string {
	q := url.Values{}
	for key, values := range extra {
		for _, value := range values {
			q.Add(key, value)
		}
	}
	q.Set("user_dev_id", f.deviceID)
	q.Set("user_dev_name", filmixDefaultDevice.Name)
	q.Set("user_dev_vendor", filmixDefaultDevice.Vendor)
	q.Set("user_dev_os", filmixDefaultDevice.OS)
	q.Set("user_dev_apk", filmixDefaultDevice.APK)
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/") + "?" + q.Encode()
}

type filmixAPIError struct {
	Code    int
	Message string
}

func (e *filmixAPIError) Error() string {
	if e.Code == 0 {
		return fmt.Sprintf("filmix api: %s", e.Message)
	}
	return fmt.Sprintf("filmix api: %s (code=%d)", e.Message, e.Code)
}

func filmixDecodeAPIError(body []byte) error {
	var env struct {
		Error struct {
			UserMessage string          `json:"user_message"`
			Message     string          `json:"message"`
			Code        json.RawMessage `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil
	}
	msg := strings.TrimSpace(env.Error.UserMessage)
	if msg == "" {
		msg = strings.TrimSpace(env.Error.Message)
	}
	if msg == "" {
		return nil
	}
	code := 0
	rawCode := strings.Trim(strings.TrimSpace(string(env.Error.Code)), `"`)
	if rawCode != "" && rawCode != "null" {
		code, _ = strconv.Atoi(rawCode)
	}
	return &filmixAPIError{Code: code, Message: msg}
}

func (f *Filmix) apiGet(ctx context.Context, base, path string, extra url.Values, out any) error {
	target := f.apiURL(base, path, extra)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return errors.New("filmix: некорректный API-запрос")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", filmixBrowserUA)
	resp, err := f.http.Do(req)
	if err != nil {
		return &filmixNetError{err: fmt.Errorf("filmix: API-запрос не выполнен: %w", safeNetworkError(err))}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, filmixMaxResponse))
	if err != nil {
		return fmt.Errorf("filmix: чтение ответа API: %w", err)
	}
	if apiErr := filmixDecodeAPIError(body); apiErr != nil {
		return apiErr
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("filmix: API HTTP %d", resp.StatusCode)
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return errors.New("filmix: пустой ответ API")
	}
	if err := json.Unmarshal([]byte(trimmed), out); err != nil {
		return fmt.Errorf("filmix: разбор ответа API: %w", err)
	}
	return nil
}

func (f *Filmix) apiSearch(ctx context.Context, query string) ([]filmixSearchItem, error) {
	bases := f.orderedAPIBases()
	if len(bases) == 0 {
		return nil, errors.New("filmix: в манифесте не задан API-хост (…/api/v2)")
	}
	var lastErr error
	for _, base := range bases {
		var items []filmixSearchItem
		err := f.apiGet(ctx, base, "search", url.Values{"story": {query}}, &items)
		if err == nil {
			f.markAliveAPI(base)
			return items, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !filmixIsNetError(err) {
			return nil, err
		}
		lastErr = err
	}
	return nil, lastErr
}

func (f *Filmix) fetchPost(ctx context.Context, id int) (*filmixPost, error) {
	if id <= 0 {
		return nil, errors.New("filmix: некорректный id поста")
	}
	bases := f.orderedAPIBases()
	if len(bases) == 0 {
		return nil, errors.New("filmix: в манифесте не задан API-хост (…/api/v2)")
	}
	var lastErr error
	for _, base := range bases {
		var post filmixPost
		err := f.apiGet(ctx, base, "post/"+strconv.Itoa(id), nil, &post)
		if err == nil {
			f.markAliveAPI(base)
			if post.ID == 0 {
				post.ID = id
			}
			return &post, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !filmixIsNetError(err) {
			return nil, err
		}
		lastErr = err
	}
	return nil, lastErr
}

// --- Website session (password auth + player-data) ---

func (f *Filmix) sessionKey(base string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(base), "/"))
}

func (f *Filmix) newSiteClient(base string) (*http.Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("filmix: cookie jar: %w", err)
	}
	clone := *f.http
	clone.Jar = jar
	return newRedirectValidatingClient(&clone, base), nil
}

func (f *Filmix) applyBrowserHeaders(req *http.Request, siteBase string) {
	siteBase = strings.TrimRight(strings.TrimSpace(siteBase), "/")
	req.Header.Set("User-Agent", filmixBrowserUA)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Origin", siteBase)
	req.Header.Set("Referer", siteBase+"/")
}

// siteDo performs one website HTTP request through the session client and
// wraps transport failures as filmixNetError (mirror failover).
func (f *Filmix) siteDo(ctx context.Context, client *http.Client, method, target, siteBase, referer string, form url.Values, limit int64, extraHeaders map[string]string) (int, string, []byte, error) {
	var bodyReader io.Reader
	if method == http.MethodPost && form != nil {
		bodyReader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bodyReader)
	if err != nil {
		return 0, "", nil, errors.New("filmix: некорректный запрос")
	}
	f.applyBrowserHeaders(req, siteBase)
	if strings.TrimSpace(referer) != "" {
		req.Header.Set("Referer", referer)
	}
	if method == http.MethodPost && form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	}
	for key, value := range extraHeaders {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", nil, &filmixNetError{err: fmt.Errorf("filmix: запрос не выполнен: %w", safeNetworkError(err))}
	}
	defer resp.Body.Close()
	finalURL := target
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, limit))
	if readErr != nil {
		return resp.StatusCode, finalURL, nil, fmt.Errorf("filmix: чтение ответа: %w", readErr)
	}
	return resp.StatusCode, finalURL, data, nil
}

// ensureSession returns the cached authorized site session for base or logs
// in once (single-flight per mirror, TTL filmixSessionTTL).
func (f *Filmix) ensureSession(ctx context.Context, base string) (*filmixSession, error) {
	key := f.sessionKey(base)
	f.authMu.Lock()
	if s := f.sessions[key]; s != nil && s.authorized && time.Now().Before(s.expiresAt) {
		f.authMu.Unlock()
		return s, nil
	}
	if call := f.loginCalls[key]; call != nil {
		f.authMu.Unlock()
		select {
		case <-call.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if call.err != nil {
			return nil, call.err
		}
		f.authMu.Lock()
		s := f.sessions[key]
		f.authMu.Unlock()
		if s != nil && s.authorized {
			return s, nil
		}
		return nil, errors.New("filmix: вход не выполнен")
	}
	call := &filmixLoginCall{done: make(chan struct{})}
	f.loginCalls[key] = call
	f.authMu.Unlock()

	session, err := f.loginAt(ctx, base)
	f.authMu.Lock()
	call.err = err
	if err == nil && session != nil {
		f.sessions[key] = session
	}
	delete(f.loginCalls, key)
	close(call.done)
	f.authMu.Unlock()
	if err != nil {
		return nil, err
	}
	return session, nil
}

func (f *Filmix) invalidateSession(base string) {
	key := f.sessionKey(base)
	f.authMu.Lock()
	delete(f.sessions, key)
	f.authMu.Unlock()
}

// loginAt primes the mirror cookie jar (GET /) and posts the DLE user_auth form
// (login_name/login_password/login_not_save/login). The response must contain
// the literal "AUTHORIZED".
func (f *Filmix) loginAt(ctx context.Context, base string) (*filmixSession, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil, errors.New("filmix: не задан адрес сайта")
	}
	if _, err := validateEmbedURL(base, base); err != nil {
		return nil, fmt.Errorf("filmix: некорректный адрес сайта: %w", err)
	}
	client, err := f.newSiteClient(base)
	if err != nil {
		return nil, err
	}
	if _, _, _, err := f.siteDo(ctx, client, http.MethodGet, base+"/", base, base+"/", nil, 64*1024, nil); err != nil {
		return nil, err
	}
	form := url.Values{}
	form.Set("login_name", f.login)
	form.Set("login_password", f.password)
	form.Set("login_not_save", "1")
	form.Set("login", "submit")
	status, _, body, err := f.siteDo(ctx, client, http.MethodPost, base+"/engine/ajax/user_auth.php", base, base+"/", form, 16*1024, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("filmix: вход не выполнен: HTTP %d", status)
	}
	if !bytes.Contains(body, []byte("AUTHORIZED")) {
		return nil, &filmixAuthError{}
	}
	return &filmixSession{
		client:     client,
		authorized: true,
		expiresAt:  time.Now().Add(filmixSessionTTL),
	}, nil
}

func (f *Filmix) resolveSite(ctx context.Context, post *filmixPost, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	var lastErr error
	for _, base := range f.orderedSiteBases() {
		session, err := f.ensureSession(ctx, base)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if filmixIsNetError(err) {
				lastErr = err
				continue
			}
			return nil, err
		}
		options, err := f.resolveSiteAt(ctx, base, session, post, req)
		if len(options) > 0 {
			f.markAliveSite(base)
			return options, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil {
			return nil, fmt.Errorf("filmix: %w", streams.ErrNoMatch)
		}
		if filmixIsNetError(err) {
			lastErr = err
			continue
		}
		return nil, err
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("filmix: %w", streams.ErrNoMatch)
}

type filmixPlayerData struct {
	Locked bool
	Video  map[string]string
}

func filmixParsePlayerData(body []byte) (*filmixPlayerData, error) {
	var env struct {
		Type    string `json:"type"`
		Message struct {
			Translations struct {
				LV    json.RawMessage `json:"lv"`
				Video json.RawMessage `json:"video"`
			} `json:"translations"`
		} `json:"message"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("filmix: разбор player-data: %w", err)
	}
	if env.Type != "success" {
		return nil, fmt.Errorf("filmix: player-data type=%q", env.Type)
	}
	pd := &filmixPlayerData{}
	var lv bool
	if len(env.Message.Translations.LV) > 0 && json.Unmarshal(env.Message.Translations.LV, &lv) == nil {
		pd.Locked = lv
	}
	if len(env.Message.Translations.Video) > 0 {
		var videos map[string]string
		if err := json.Unmarshal(env.Message.Translations.Video, &videos); err == nil {
			pd.Video = videos
		}
	}
	return pd, nil
}

func (f *Filmix) fetchPlayerData(ctx context.Context, siteBase string, session *filmixSession, postID int) (*filmixPlayerData, error) {
	if session == nil || session.client == nil || !session.authorized {
		return nil, errFilmixSessionExpired
	}
	siteBase = strings.TrimRight(strings.TrimSpace(siteBase), "/")
	warmTarget := siteBase + "/play/" + strconv.Itoa(postID)
	status, canonical, _, err := f.siteDo(ctx, session.client, http.MethodGet, warmTarget, siteBase, siteBase+"/", nil, 256*1024, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, errFilmixSessionExpired
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("filmix: прогрев страницы: HTTP %d", status)
	}
	if strings.TrimSpace(canonical) == "" {
		canonical = warmTarget
	}
	form := url.Values{}
	form.Set("post_id", strconv.Itoa(postID))
	form.Set("showfull", "true")
	target := siteBase + "/api/movies/player-data?t=" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	status, _, body, err := f.siteDo(ctx, session.client, http.MethodPost, target, siteBase, canonical, form, 4*1024*1024, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, errFilmixSessionExpired
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("filmix: player-data HTTP %d", status)
	}
	return filmixParsePlayerData(body)
}

func (f *Filmix) resolveSiteAt(ctx context.Context, siteBase string, session *filmixSession, post *filmixPost, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	reauthed := false
	pd, err := f.fetchPlayerData(ctx, siteBase, session, post.ID)
	if err != nil && errors.Is(err, errFilmixSessionExpired) && !reauthed {
		reauthed = true
		f.invalidateSession(siteBase)
		fresh, loginErr := f.ensureSession(ctx, siteBase)
		if loginErr != nil {
			return nil, loginErr
		}
		session = fresh
		pd, err = f.fetchPlayerData(ctx, siteBase, session, post.ID)
	}
	if err != nil {
		return nil, err
	}
	if pd.Locked {
		return nil, fmt.Errorf("filmix: контент заблокирован правообладателем: %w", streams.ErrNoMatch)
	}
	if len(pd.Video) == 0 && !reauthed {
		reauthed = true
		f.invalidateSession(siteBase)
		fresh, loginErr := f.ensureSession(ctx, siteBase)
		if loginErr != nil {
			return nil, loginErr
		}
		session = fresh
		pd, err = f.fetchPlayerData(ctx, siteBase, session, post.ID)
		if err != nil {
			return nil, err
		}
		if pd.Locked {
			return nil, fmt.Errorf("filmix: контент заблокирован правообладателем: %w", streams.ErrNoMatch)
		}
	}
	if len(pd.Video) == 0 {
		return nil, fmt.Errorf("filmix: player-data не вернул переводов: %w", streams.ErrNoMatch)
	}

	baseTitle := strings.TrimSpace(post.Title)
	if baseTitle == "" {
		baseTitle = firstNonEmpty(req.Title, req.OriginalTitle)
	}
	names := filmixOrderNames(pd.Video, req.PreferredStudio)
	seenURL := map[string]bool{}
	var (
		options    []streams.StreamOption
		lastErr    error
		hardErr    error
		episodeErr bool
	)
	for _, name := range names {
		encoded := strings.TrimSpace(pd.Video[name])
		if encoded == "" {
			continue
		}
		playlist, err := f.fetchSitePlaylist(ctx, siteBase, session, encoded)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			wrapped := fmt.Errorf("filmix: перевод %q: %w", name, err)
			lastErr = wrapped
			if !errors.Is(err, streams.ErrNoMatch) && hardErr == nil {
				hardErr = wrapped
			}
			continue
		}
		file, season, episode, missing, err := filmixPickPlaylistFile(playlist, req)
		if err != nil {
			if missing {
				episodeErr = true
			}
			wrapped := fmt.Errorf("filmix: перевод %q: %w", name, err)
			lastErr = wrapped
			if !errors.Is(err, streams.ErrNoMatch) && hardErr == nil {
				hardErr = wrapped
			}
			continue
		}
		opts := filmixFileOptions(f, post, baseTitle, name, file, season, episode, siteBase, seenURL)
		if len(opts) == 0 {
			lastErr = fmt.Errorf("filmix: перевод %q не дал валидных публичных ссылок: %w", name, streams.ErrNoMatch)
			continue
		}
		options = append(options, opts...)
		if len(options) >= filmixMaxOptions {
			break
		}
	}
	if len(options) > 0 {
		if len(options) > filmixMaxOptions {
			options = options[:filmixMaxOptions]
		}
		return options, nil
	}
	if hardErr != nil {
		return nil, hardErr
	}
	if episodeErr && lastErr != nil {
		return nil, lastErr
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("filmix: %w", streams.ErrNoMatch)
}

// fetchSitePlaylist decodes a #2 player-data video link (direct file field
// shortcut or manifest URL), downloads the manifest with the site session and
// decodes/parses its JSON playlist.
func (f *Filmix) fetchSitePlaylist(ctx context.Context, siteBase string, session *filmixSession, encoded string) (*filmixPlaylist, error) {
	decoded, err := filmixDecode(encoded)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(decoded)
	if strings.HasPrefix(trimmed, "[") {
		qualities := filmixParseFileField(trimmed)
		if len(qualities) == 0 {
			return nil, fmt.Errorf("filmix: прямое поле file без распознанных качеств: %w", streams.ErrNoMatch)
		}
		return &filmixPlaylist{Movie: &filmixPlaylistFile{Qualities: qualities}}, nil
	}
	manifestURL, err := validateEmbedURL(trimmed, siteBase)
	if err != nil {
		return nil, fmt.Errorf("filmix: ссылка манифеста отклонена: %w: %w", streams.ErrNoMatch, err)
	}
	status, _, body, err := f.siteDo(ctx, session.client, http.MethodGet, manifestURL, siteBase, siteBase+"/", nil, 8*1024*1024, map[string]string{"Accept": "*/*"})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("filmix: манифест HTTP %d", status)
	}
	rawJSON, err := filmixDecode(string(body))
	if err != nil {
		return nil, fmt.Errorf("filmix: декодирование манифеста: %w", err)
	}
	return filmixParsePlaylist([]byte(rawJSON))
}

type filmixPlaylist struct {
	Movie   *filmixPlaylistFile
	Seasons map[int][]filmixPlaylistFile
}

type filmixPlaylistFile struct {
	ID        string
	Title     string
	Qualities map[int]string
}

type filmixManifestEntry struct {
	Title  string                `json:"title"`
	ID     string                `json:"id"`
	File   string                `json:"file"`
	Folder []filmixManifestEntry `json:"folder"`
}

var (
	filmixQualityFileRe = regexp.MustCompile(`\[([^\]]+)\]([^,\[]+)`)
	filmixDigitsRe      = regexp.MustCompile(`\d+`)
)

func filmixLabelQuality(label string) (int, bool) {
	norm := strings.ToUpper(strings.TrimSpace(label))
	if strings.Contains(norm, "4K") || strings.Contains(norm, "UHD") {
		return 2160, true
	}
	if digits := filmixDigitsRe.FindString(norm); digits != "" {
		if n, err := strconv.Atoi(digits); err == nil && n > 0 {
			return n, true
		}
	}
	return 0, false
}

func filmixParseFileField(raw string) map[int]string {
	out := map[int]string{}
	for _, m := range filmixQualityFileRe.FindAllStringSubmatch(raw, -1) {
		q, ok := filmixLabelQuality(m[1])
		if !ok {
			continue
		}
		out[q] = strings.TrimSpace(m[2])
	}
	return out
}

func filmixGuessSeasonNumber(title string, fallback int) int {
	if digits := filmixDigitsRe.FindString(title); digits != "" {
		if n, err := strconv.Atoi(digits); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func filmixParsePlaylist(data []byte) (*filmixPlaylist, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, errors.New("filmix: пустой манифест")
	}
	var raw []filmixManifestEntry
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		var single filmixManifestEntry
		if err2 := json.Unmarshal([]byte(trimmed), &single); err2 != nil {
			return nil, fmt.Errorf("filmix: разбор манифеста: %w", err)
		}
		raw = []filmixManifestEntry{single}
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("filmix: манифест пуст: %w", streams.ErrNoMatch)
	}
	hasFolder := false
	for _, entry := range raw {
		if len(entry.Folder) > 0 {
			hasFolder = true
			break
		}
	}
	pl := &filmixPlaylist{}
	if !hasFolder {
		entry := raw[0]
		pl.Movie = &filmixPlaylistFile{
			ID:        entry.ID,
			Title:     entry.Title,
			Qualities: filmixParseFileField(entry.File),
		}
		return pl, nil
	}
	pl.Seasons = make(map[int][]filmixPlaylistFile, len(raw))
	for i, season := range raw {
		num := filmixGuessSeasonNumber(season.Title, i+1)
		episodes := make([]filmixPlaylistFile, 0, len(season.Folder))
		for _, ep := range season.Folder {
			episodes = append(episodes, filmixPlaylistFile{
				ID:        ep.ID,
				Title:     ep.Title,
				Qualities: filmixParseFileField(ep.File),
			})
		}
		pl.Seasons[num] = episodes
	}
	return pl, nil
}

func filmixPickPlaylistFile(pl *filmixPlaylist, req streams.ResolveRequest) (file *filmixPlaylistFile, season, episode int, missing bool, err error) {
	if pl == nil {
		return nil, 0, 0, false, fmt.Errorf("filmix: пустой плейлист: %w", streams.ErrNoMatch)
	}
	if pl.Movie != nil && len(pl.Movie.Qualities) > 0 {
		return pl.Movie, 0, 0, false, nil
	}
	if len(pl.Seasons) > 0 {
		season = req.Season
		if season <= 0 {
			season = 1
		}
		episodes, ok := pl.Seasons[season]
		if !ok || len(episodes) == 0 {
			return nil, 0, 0, true, fmt.Errorf("filmix: сезон %d не найден: %w", season, streams.ErrNoMatch)
		}
		episode = req.Episode
		if episode <= 0 {
			episode = 1
		}
		idx := episode - 1
		if idx < 0 || idx >= len(episodes) {
			return nil, 0, 0, true, fmt.Errorf("filmix: серия %d не найдена: %w", episode, streams.ErrNoMatch)
		}
		chosen := episodes[idx]
		return &chosen, season, episode, false, nil
	}
	return nil, 0, 0, false, fmt.Errorf("filmix: манифест не содержит файлов: %w", streams.ErrNoMatch)
}

func filmixSlug(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	dash := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			continue
		}
		dash = true
	}
	return b.String()
}

func filmixQualityLabel(q int) string {
	if q <= 0 {
		return "Auto"
	}
	return fmt.Sprintf("%dp", q)
}

func filmixFileOptions(f *Filmix, post *filmixPost, baseTitle, translation string, file *filmixPlaylistFile, season, episode int, siteBase string, seenURL map[string]bool) []streams.StreamOption {
	if file == nil || len(file.Qualities) == 0 {
		return nil
	}
	qualities := make([]int, 0, len(file.Qualities))
	for q := range file.Qualities {
		if q > 0 {
			qualities = append(qualities, q)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(qualities)))
	title := baseTitle
	if season > 0 && episode > 0 {
		title = fmt.Sprintf("%s — сезон %d, серия %d", title, season, episode)
	}
	hasSubs := strings.Contains(strings.ToLower(translation), "субтитр")
	out := make([]streams.StreamOption, 0, len(qualities))
	for _, q := range qualities {
		rawURL := strings.TrimSpace(file.Qualities[q])
		if rawURL == "" {
			continue
		}
		validated, err := validateEmbedURL(rawURL, siteBase)
		if err != nil {
			continue
		}
		key := strings.ToLower(validated)
		if seenURL[key] {
			continue
		}
		sourceID := fmt.Sprintf("%s:%d:%s", f.id, post.ID, filmixSlug(translation))
		if season > 0 && episode > 0 {
			sourceID += fmt.Sprintf(":s%d:e%d", season, episode)
		}
		sourceID += fmt.Sprintf(":q%d", q)
		opt, ok := option(filmixProviderName, sourceID, title, filmixQualityLabel(q), validated, translation, hasSubs)
		if !ok {
			continue
		}
		seenURL[key] = true
		out = append(out, opt)
	}
	return out
}

// filmixOrderNames returns map keys sorted alphabetically with a normalized
// preferred-studio match moved to the front.
func filmixOrderNames[T any](m map[string]T, preferred string) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	pref := normalizeTitle(preferred)
	if pref == "" {
		return names
	}
	for i, name := range names {
		nn := normalizeTitle(name)
		if nn == "" {
			continue
		}
		if nn == pref || strings.Contains(nn, pref) || (len(nn) >= 4 && strings.Contains(pref, nn)) {
			if i > 0 {
				reordered := make([]string, 0, len(names))
				reordered = append(reordered, name)
				reordered = append(reordered, names[:i]...)
				reordered = append(reordered, names[i+1:]...)
				return reordered
			}
			return names
		}
	}
	return names
}

// --- Mobile API post model and fallback resolution ---

type filmixSearchItem struct {
	ID            int    `json:"id"`
	Title         string `json:"title"`
	OriginalTitle string `json:"original_title"`
	Year          int    `json:"year"`
	Section       int    `json:"section"`
}

type filmixLink struct {
	Translation string `json:"translation"`
	Link        string `json:"link"`
}

type filmixEpisodeJSON struct {
	Link      string `json:"link"`
	Qualities []int  `json:"qualities"`
}

type filmixPost struct {
	ID            int               `json:"id"`
	Title         string            `json:"title"`
	OriginalTitle string            `json:"original_title"`
	Year          int               `json:"year"`
	Section       int               `json:"section"`
	PlayerLinks   filmixPlayerLinks `json:"player_links"`
}

type filmixEpisode struct {
	Number    int
	Link      string
	Qualities []int
}

type filmixPlayerLinks struct {
	Movie    []filmixLink
	Playlist map[int]map[string][]filmixEpisode
}

func (p *filmixPlayerLinks) UnmarshalJSON(data []byte) error {
	var asMovie struct {
		Movie []filmixLink `json:"movie"`
	}
	if err := json.Unmarshal(data, &asMovie); err == nil && len(asMovie.Movie) > 0 {
		p.Movie = asMovie.Movie
		return nil
	}
	var raw struct {
		Playlist map[string]map[string]json.RawMessage `json:"playlist"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		var probe struct {
			Playlist json.RawMessage `json:"playlist"`
		}
		if probeErr := json.Unmarshal(data, &probe); probeErr == nil {
			trimmed := strings.TrimSpace(string(probe.Playlist))
			if trimmed == "" || trimmed == "[]" || trimmed == "null" {
				return nil
			}
		}
		return err
	}
	if len(raw.Playlist) == 0 {
		return nil
	}
	p.Playlist = make(map[int]map[string][]filmixEpisode, len(raw.Playlist))
	for seasonKey, translations := range raw.Playlist {
		seasonNum, err := strconv.Atoi(seasonKey)
		if err != nil {
			continue
		}
		season := make(map[string][]filmixEpisode, len(translations))
		for name, blob := range translations {
			episodes, err := filmixDecodeEpisodes(blob)
			if err != nil {
				return fmt.Errorf("filmix: сезон %d / %q: %w", seasonNum, name, err)
			}
			season[name] = episodes
		}
		p.Playlist[seasonNum] = season
	}
	return nil
}

func filmixDecodeEpisodes(data json.RawMessage) ([]filmixEpisode, error) {
	var arr []filmixEpisodeJSON
	if err := json.Unmarshal(data, &arr); err == nil {
		out := make([]filmixEpisode, len(arr))
		for i, ep := range arr {
			qualities := ep.Qualities
			if len(qualities) == 0 {
				qualities = filmixParseQualities(ep.Link)
			}
			out[i] = filmixEpisode{Number: i + 1, Link: ep.Link, Qualities: qualities}
		}
		return out, nil
	}
	var byNumber map[string]filmixEpisodeJSON
	if err := json.Unmarshal(data, &byNumber); err != nil {
		return nil, fmt.Errorf("filmix: episodes: не массив и не объект: %w", err)
	}
	out := make([]filmixEpisode, 0, len(byNumber))
	for key, ep := range byNumber {
		number, err := strconv.Atoi(key)
		if err != nil || number <= 0 {
			continue
		}
		qualities := ep.Qualities
		if len(qualities) == 0 {
			qualities = filmixParseQualities(ep.Link)
		}
		out = append(out, filmixEpisode{Number: number, Link: ep.Link, Qualities: qualities})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

var filmixLinkQualitiesRe = regexp.MustCompile(`_\[([0-9,]*)\]\.mp4`)

func filmixParseQualities(link string) []int {
	m := filmixLinkQualitiesRe.FindStringSubmatch(link)
	if len(m) != 2 {
		return nil
	}
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(m[1], ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil || n <= 0 || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(out)))
	return out
}

func filmixApplyQuality(link string, quality int) string {
	if filmixLinkQualitiesRe.MatchString(link) {
		return filmixLinkQualitiesRe.ReplaceAllString(link, fmt.Sprintf("_%d.mp4", quality))
	}
	return strings.Replace(link, "_%s.mp4", fmt.Sprintf("_%d.mp4", quality), 1)
}

func filmixSelectQuality(link string, available []int, qualityCap int) (string, int, bool) {
	link = strings.TrimSpace(link)
	if link == "" {
		return "", 0, false
	}
	hasPlaceholder := filmixLinkQualitiesRe.MatchString(link) || strings.Contains(link, "_%s.mp4")
	if !hasPlaceholder {
		return link, 0, true
	}
	qualities := available
	if len(qualities) == 0 {
		qualities = filmixParseQualities(link)
	}
	best := 0
	for _, q := range qualities {
		if q <= 0 {
			continue
		}
		if qualityCap > 0 && q > qualityCap {
			continue
		}
		if q > best {
			best = q
		}
	}
	if best <= 0 {
		return "", 0, false
	}
	return filmixApplyQuality(link, best), best, true
}

func (f *Filmix) resolveMobile(ctx context.Context, post *filmixPost, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if post == nil {
		return nil, fmt.Errorf("filmix: %w", streams.ErrNoMatch)
	}
	if len(post.PlayerLinks.Movie) == 0 && len(post.PlayerLinks.Playlist) == 0 {
		if len(f.apiBases) == 0 {
			return nil, fmt.Errorf("filmix: API-хост не задан: %w", streams.ErrNoMatch)
		}
		full, err := f.fetchPost(ctx, post.ID)
		if err != nil {
			return nil, err
		}
		if full != nil {
			if strings.TrimSpace(post.Title) == "" {
				post.Title = full.Title
			}
			post.PlayerLinks = full.PlayerLinks
		}
	}
	title := firstNonEmpty(post.Title, req.Title, req.OriginalTitle)
	if len(post.PlayerLinks.Playlist) > 0 {
		season := req.Season
		if season <= 0 {
			season = 1
		}
		translations, ok := post.PlayerLinks.Playlist[season]
		if !ok || len(translations) == 0 {
			return nil, fmt.Errorf("filmix: сезон %d не найден: %w", season, streams.ErrNoMatch)
		}
		episode := req.Episode
		if episode <= 0 {
			episode = 1
		}
		names := filmixOrderNames(translations, req.PreferredStudio)
		for _, name := range names {
			episodes := translations[name]
			var chosen *filmixEpisode
			for i := range episodes {
				if episodes[i].Number == episode {
					chosen = &episodes[i]
					break
				}
			}
			if chosen == nil {
				continue
			}
			playURL, quality, ok := filmixSelectQuality(chosen.Link, chosen.Qualities, filmixGuestQualityCap)
			if !ok {
				continue
			}
			validated, err := validateEmbedURL(playURL, f.ssrfBase())
			if err != nil {
				continue
			}
			optionTitle := fmt.Sprintf("%s — сезон %d, серия %d", title, season, episode)
			sourceID := fmt.Sprintf("%s:%d:%s:s%d:e%d:q%d", f.id, post.ID, filmixSlug(name), season, episode, quality)
			if opt, ok := option(filmixProviderName, sourceID, optionTitle, filmixQualityLabel(quality), validated, name, false); ok {
				return []streams.StreamOption{opt}, nil
			}
		}
		return nil, fmt.Errorf("filmix: серия %d не найдена: %w", episode, streams.ErrNoMatch)
	}

	ordered := make([]filmixLink, len(post.PlayerLinks.Movie))
	copy(ordered, post.PlayerLinks.Movie)
	pref := filmixStudioKey(req.PreferredStudio)
	sort.SliceStable(ordered, func(i, j int) bool {
		mi := pref != "" && filmixStudioKey(ordered[i].Translation) == pref
		mj := pref != "" && filmixStudioKey(ordered[j].Translation) == pref
		if mi != mj {
			return mi
		}
		return ordered[i].Translation < ordered[j].Translation
	})
	for _, link := range ordered {
		playURL, quality, ok := filmixSelectQuality(link.Link, nil, filmixGuestQualityCap)
		if !ok {
			continue
		}
		validated, err := validateEmbedURL(playURL, f.ssrfBase())
		if err != nil {
			continue
		}
		sourceID := fmt.Sprintf("%s:%d:%s:q%d", f.id, post.ID, filmixSlug(link.Translation), quality)
		if opt, ok := option(filmixProviderName, sourceID, title, filmixQualityLabel(quality), validated, link.Translation, false); ok {
			return []streams.StreamOption{opt}, nil
		}
	}
	return nil, fmt.Errorf("filmix: нет доступных ссылок потоков: %w", streams.ErrNoMatch)
}

func filmixStudioKey(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

// --- Search filtering ---

func filmixWantsSeries(req streams.ResolveRequest) bool {
	if req.Season > 0 || req.Episode > 0 {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(req.Category)) {
	case "series", "doramas":
		return true
	}
	return false
}

func filmixTitleScore(item filmixSearchItem, req streams.ResolveRequest) (int, bool) {
	if !titlesMatch(item.Title, req.Title, req.OriginalTitle) &&
		!titlesMatch(item.OriginalTitle, req.Title, req.OriginalTitle) &&
		!titleMatchesRequest(item.Title, req) &&
		!titleMatchesRequest(item.OriginalTitle, req) {
		return 0, false
	}
	if req.Year > 0 && item.Year > 0 && absInt(item.Year-req.Year) > 1 {
		return 0, false
	}
	seriesFlag := item.Section == 7
	wantSeries := filmixWantsSeries(req)
	if wantSeries && !seriesFlag {
		return 0, false
	}
	if strings.EqualFold(strings.TrimSpace(req.Category), "movies") && seriesFlag {
		return 0, false
	}
	score := 10
	for _, want := range uniqueNonEmpty(req.Title, req.OriginalTitle) {
		nw := normalizeTitle(want)
		if nw != "" && (normalizeTitle(item.Title) == nw || normalizeTitle(item.OriginalTitle) == nw) {
			score += 100
			break
		}
	}
	if req.Year > 0 && item.Year == req.Year {
		score += 50
	}
	if seriesFlag == wantSeries {
		score += 5
	}
	return score, true
}

func filmixFilterSearchItems(items []filmixSearchItem, req streams.ResolveRequest) []filmixSearchItem {
	type scoredItem struct {
		item  filmixSearchItem
		score int
	}
	seen := map[int]bool{}
	var list []scoredItem
	for _, item := range items {
		if item.ID <= 0 || seen[item.ID] {
			continue
		}
		score, ok := filmixTitleScore(item, req)
		if !ok {
			continue
		}
		seen[item.ID] = true
		list = append(list, scoredItem{item: item, score: score})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	out := make([]filmixSearchItem, 0, len(list))
	for _, entry := range list {
		out = append(out, entry.item)
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

var reFilmixPageID = regexp.MustCompile(`/(\d{1,12})-[^/?#]+\.html`)

// filmixDirectID extracts an explicit post id from MediaID ("filmix:81482") or
// a Filmix page URL (…/81482-slug.html).
func filmixDirectID(req streams.ResolveRequest) int {
	mediaID := strings.TrimSpace(req.MediaID)
	if strings.HasPrefix(strings.ToLower(mediaID), "filmix:") {
		rest := strings.TrimSpace(mediaID[len("filmix:"):])
		if idx := strings.IndexAny(rest, ":?#/"); idx >= 0 {
			rest = rest[:idx]
		}
		if n, err := strconv.Atoi(rest); err == nil && n > 0 {
			return n
		}
	}
	sourceURL := strings.TrimSpace(req.SourceURL)
	if sourceURL != "" {
		parsed, err := url.Parse(sourceURL)
		if err == nil && parsed.User == nil && parsed.Host != "" &&
			(parsed.Scheme == "http" || parsed.Scheme == "https") {
			if m := reFilmixPageID.FindStringSubmatch(parsed.Path); len(m) == 2 {
				if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
					return n
				}
			}
		}
	}
	return 0
}

// --- #2 obfuscation decoder (ported from n0madic/go-filmix site/decoder.go) ---

var errFilmixCannotDecode = errors.New("filmix: cannot decode #2 string (garbage patterns may have changed)")

// filmixGarbageChunks are the five fixed 24-character base64 strings that the
// Filmix backend interleaves into the real base64 payload. Each chunk may be
// split at an arbitrary position in the encoded string.
var filmixGarbageChunks = []string{
	"MTluMWlLQnI4OXVic2tTNXpU",
	"Mm93S0RVb0d6c3VMTkV5aE54",
	"SURhQnQwOEM5V2Y3bFlyMGVI",
	"bE5qSTlWNVUxZ01uc3h0NFFy",
	"bzl3UHQwaWk0MkdXZVM3TDdB",
}

// filmixDecode strips the "#2" prefix and ":[:" separators, removes the five
// garbage chunks (contiguous or split in two), base64-decodes the remainder
// and rejects binary garbage produced by a false split-chunk match.
func filmixDecode(encoded string) (string, error) {
	if !strings.HasPrefix(encoded, "#2") {
		return "", fmt.Errorf("filmix: not a #2-encoded string (got %.20q)", encoded)
	}
	s := strings.TrimPrefix(encoded, "#2")
	s = strings.ReplaceAll(s, ":<:", "")
	s = strings.ReplaceAll(s, ": <:", "")
	for _, garbage := range filmixGarbageChunks {
		next, ok := filmixRemoveChunk(s, garbage)
		if !ok {
			return "", fmt.Errorf("%w: garbage %q not found in payload", errFilmixCannotDecode, garbage)
		}
		s = next
	}
	if pad := 4 - len(s)%4; pad != 4 {
		s += strings.Repeat("=", pad)
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", fmt.Errorf("filmix: base64 decode: %w", err)
	}
	if !filmixLooksLikeText(raw) {
		return "", fmt.Errorf("%w: decoded payload has non-text bytes", errFilmixCannotDecode)
	}
	return string(raw), nil
}

func filmixLooksLikeText(b []byte) bool {
	for _, c := range b {
		if c == '\t' || c == '\n' || c == '\r' {
			continue
		}
		if c < 0x20 || c == 0x7F {
			return false
		}
	}
	return true
}

const filmixMinSplitPrefixLen = 4

// filmixRemoveChunk deletes garbage g from s: a contiguous match is removed
// directly; otherwise the longest split prefix+suffix pair (prefix floor 4 or
// len(g)/4) is removed together with the real payload in between preserved.
func filmixRemoveChunk(s, garbage string) (string, bool) {
	if before, after, ok := strings.Cut(s, garbage); ok {
		return before + after, true
	}
	floor := filmixMinSplitPrefixLen
	if q := len(garbage) / 4; q > floor {
		floor = q
	}
	for k := len(garbage) - 1; k >= floor; k-- {
		prefix, suffix := garbage[:k], garbage[k:]
		pi := strings.Index(s, prefix)
		if pi < 0 {
			continue
		}
		si := strings.Index(s[pi+len(prefix):], suffix)
		if si < 0 {
			continue
		}
		si += pi + len(prefix)
		return s[:pi] + s[pi+len(prefix):si] + s[si+len(suffix):], true
	}
	return s, false
}
