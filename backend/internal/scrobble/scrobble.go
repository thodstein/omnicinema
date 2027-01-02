// Package scrobble forwards watch progress to external scrobbling services
// (Trakt, Shikimori) whose endpoints are declared in sources.manifest.json.
// Tokens are supplied through environment-backed options and never logged.
package scrobble

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	providerTrakt     = "trakt"
	providerShikimori = "shikimori"

	actionStart = "start"
	actionPause = "pause"
	actionStop  = "stop"

	mediaMovie   = "movie"
	mediaEpisode = "episode"

	defaultTimeout = 4500 * time.Millisecond
	maxTimeout     = 30 * time.Second

	maxTitleRunes = 300
	maxBodyBytes  = 64 << 10

	userAgent = "OmniCinema-Hub/1.0"

	// shikimoriStatusWatching is the numeric status enum value of the
	// Shikimori API v2 user_rates endpoint (planned=0, watching=1, ...).
	shikimoriStatusWatching = 1
)

// ErrInvalidRequest marks malformed scrobble requests (unknown provider,
// unsupported action/media type, missing title or out-of-range fields).
var ErrInvalidRequest = errors.New("некорректный запрос скробблинга")

var imdbIDPattern = regexp.MustCompile(`^tt\d{5,12}$`)

// Options configures the scrobbling service. Every field is optional except
// the credentials for providers that should actually send scrobbles.
type Options struct {
	Enabled          bool
	TraktBaseURL     string
	ShikimoriBaseURL string
	TraktClientID    string
	TraktAccessToken string
	ShikimoriToken   string
	// ShikimoriRefreshToken, ShikimoriClientID and ShikimoriClientSecret enable
	// OAuth access-token refresh (Shikimori access tokens expire via expires_in).
	ShikimoriRefreshToken string
	ShikimoriClientID     string
	ShikimoriClientSecret string
	// ShikimoriTokenFile is the JSON file where the rotated access/refresh
	// pair is persisted so restarts continue with the freshest token.
	ShikimoriTokenFile string
	Timeout            time.Duration
	HTTPClient         *http.Client
	Logger             *zap.Logger
	Now                func() time.Time
}

// Request is a single scrobble event produced by the player.
type Request struct {
	Provider        string  `json:"provider"`
	Action          string  `json:"action"`
	MediaType       string  `json:"media_type"`
	Title           string  `json:"title"`
	Year            int     `json:"year,omitempty"`
	IMDBID          string  `json:"imdb_id,omitempty"`
	TMDBID          int     `json:"tmdb_id,omitempty"`
	Season          int     `json:"season,omitempty"`
	Episode         int     `json:"episode,omitempty"`
	Progress        float64 `json:"progress"`
	Duration        int     `json:"duration,omitempty"`
	ShikimoriID     int     `json:"shikimori_id,omitempty"`
	ShikimoriUserID int     `json:"shikimori_user_id,omitempty"`
}

// Result describes the outcome of a scrobble attempt.
type Result struct {
	Provider string `json:"provider"`
	Sent     bool   `json:"sent"`
	Skipped  bool   `json:"skipped"`
	Reason   string `json:"reason,omitempty"`
}

// ProviderStatus reports whether a provider is configured.
type ProviderStatus struct {
	ID         string `json:"id"`
	Configured bool   `json:"configured"`
}

// Service sends scrobbles using immutable configuration captured at New.
type Service struct {
	enabled          bool
	traktBaseURL     string
	shikimoriBaseURL string
	traktClientID    string
	traktAccessToken string
	timeout          time.Duration
	client           *http.Client
	logger           *zap.Logger
	now              func() time.Time
	shikimori        *shikimoriAuth
}

// New builds a scrobbling service. Base URLs are trimmed of trailing slashes
// and validated (http/https) lazily on the first request to the provider.
func New(opts Options) *Service {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if timeout > maxTimeout {
		timeout = maxTimeout
	}
	base := opts.HTTPClient
	if base == nil {
		base = &http.Client{Timeout: timeout}
	}
	logger := opts.Logger
	if logger == nil {
		logger = zap.NewNop()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	client := transport.NewRedirectGuardedClient(base)
	shikimori := newShikimoriAuth(opts, client, timeout, logger, now)
	return &Service{
		enabled:          opts.Enabled,
		traktBaseURL:     strings.TrimRight(strings.TrimSpace(opts.TraktBaseURL), "/"),
		shikimoriBaseURL: strings.TrimRight(strings.TrimSpace(opts.ShikimoriBaseURL), "/"),
		traktClientID:    strings.TrimSpace(opts.TraktClientID),
		traktAccessToken: strings.TrimSpace(opts.TraktAccessToken),
		timeout:          timeout,
		client:           client,
		logger:           logger,
		now:              now,
		shikimori:        shikimori,
	}
}

func (s *Service) traktConfigured() bool {
	return s.traktBaseURL != "" && s.traktClientID != "" && s.traktAccessToken != ""
}

func (s *Service) shikimoriConfigured() bool {
	return s.shikimori.configured()
}

// Status reports whether scrobbling is enabled and which providers are
// configured. It performs no network calls.
func (s *Service) Status() (bool, []ProviderStatus) {
	return s.enabled, []ProviderStatus{
		{ID: providerTrakt, Configured: s.traktConfigured()},
		{ID: providerShikimori, Configured: s.shikimoriConfigured()},
	}
}

// Enable reports whether the manifest enabled scrobbling.
func (s *Service) Enabled() bool {
	return s.enabled
}

// Scrobble validates req and forwards it to the selected provider. Disabled or
// unconfigured providers yield a skipped Result without any network activity.
func (s *Service) Scrobble(ctx context.Context, req Request) (Result, error) {
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	action := strings.ToLower(strings.TrimSpace(req.Action))
	mediaType := strings.ToLower(strings.TrimSpace(req.MediaType))
	title := strings.TrimSpace(req.Title)

	if provider != providerTrakt && provider != providerShikimori {
		return Result{}, fmt.Errorf("%w: провайдер должен быть trakt или shikimori", ErrInvalidRequest)
	}
	if action != actionStart && action != actionPause && action != actionStop {
		return Result{}, fmt.Errorf("%w: действие должно быть start, pause или stop", ErrInvalidRequest)
	}
	if mediaType != mediaMovie && mediaType != mediaEpisode {
		return Result{}, fmt.Errorf("%w: тип медиа должен быть movie или episode", ErrInvalidRequest)
	}
	if title == "" {
		return Result{}, fmt.Errorf("%w: не указано название", ErrInvalidRequest)
	}
	if utf8.RuneCountInString(title) > maxTitleRunes {
		return Result{}, fmt.Errorf("%w: слишком длинное название", ErrInvalidRequest)
	}
	if math.IsNaN(req.Progress) || math.IsInf(req.Progress, 0) {
		return Result{}, fmt.Errorf("%w: некорректный прогресс", ErrInvalidRequest)
	}
	if req.Year < 0 || req.TMDBID < 0 || req.Season < 0 || req.Episode < 0 ||
		req.Duration < 0 || req.ShikimoriID < 0 || req.ShikimoriUserID < 0 {
		return Result{}, fmt.Errorf("%w: отрицательное значение в запросе", ErrInvalidRequest)
	}
	if req.Year != 0 && (req.Year < 1800 || req.Year > 2200) {
		return Result{}, fmt.Errorf("%w: некорректный год", ErrInvalidRequest)
	}
	if req.Duration > 24*3600 {
		return Result{}, fmt.Errorf("%w: некорректная продолжительность", ErrInvalidRequest)
	}
	if req.TMDBID > 1_000_000_000 || req.ShikimoriID > 1_000_000_000 || req.ShikimoriUserID > 1_000_000_000 {
		return Result{}, fmt.Errorf("%w: некорректный идентификатор", ErrInvalidRequest)
	}
	if imdb := strings.TrimSpace(req.IMDBID); imdb != "" && !imdbIDPattern.MatchString(imdb) {
		return Result{}, fmt.Errorf("%w: некорректный imdb_id", ErrInvalidRequest)
	}
	if mediaType == mediaEpisode && req.Episode < 1 {
		return Result{}, fmt.Errorf("%w: для эпизода нужен номер серии", ErrInvalidRequest)
	}
	if provider == providerTrakt && mediaType == mediaEpisode && req.Season < 1 {
		return Result{}, fmt.Errorf("%w: для эпизода Trakt нужен номер сезона", ErrInvalidRequest)
	}

	progress := req.Progress
	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}
	normalized := Request{
		Provider:        provider,
		Action:          action,
		MediaType:       mediaType,
		Title:           title,
		Year:            req.Year,
		IMDBID:          strings.TrimSpace(req.IMDBID),
		TMDBID:          req.TMDBID,
		Season:          req.Season,
		Episode:         req.Episode,
		Progress:        progress,
		Duration:        req.Duration,
		ShikimoriID:     req.ShikimoriID,
		ShikimoriUserID: req.ShikimoriUserID,
	}

	if !s.enabled {
		return s.skipped(normalized, "not_configured"), nil
	}
	switch provider {
	case providerTrakt:
		if !s.traktConfigured() {
			return s.skipped(normalized, "not_configured"), nil
		}
		return s.scrobbleTrakt(ctx, normalized)
	case providerShikimori:
		if !s.shikimoriConfigured() {
			return s.skipped(normalized, "not_configured"), nil
		}
		return s.scrobbleShikimori(ctx, normalized)
	}
	return Result{}, fmt.Errorf("%w: провайдер должен быть trakt или shikimori", ErrInvalidRequest)
}

func (s *Service) skipped(req Request, reason string) Result {
	s.logger.Debug("scrobble skipped",
		zap.String("provider", req.Provider),
		zap.String("action", req.Action),
		zap.String("reason", reason),
	)
	return Result{Provider: req.Provider, Skipped: true, Reason: reason}
}

type traktIDs struct {
	IMDB string `json:"imdb,omitempty"`
	TMDB int    `json:"tmdb,omitempty"`
}

type traktMovie struct {
	Title string   `json:"title,omitempty"`
	Year  int      `json:"year,omitempty"`
	IDs   traktIDs `json:"ids"`
}

type traktEpisode struct {
	Season int `json:"season"`
	Number int `json:"number"`
}

type traktShow struct {
	Title string   `json:"title,omitempty"`
	Year  int      `json:"year,omitempty"`
	IDs   traktIDs `json:"ids"`
}

type traktScrobblePayload struct {
	Movie    *traktMovie   `json:"movie,omitempty"`
	Episode  *traktEpisode `json:"episode,omitempty"`
	Show     *traktShow    `json:"show,omitempty"`
	Progress float64       `json:"progress"`
}

func (s *Service) scrobbleTrakt(ctx context.Context, req Request) (Result, error) {
	res := Result{Provider: providerTrakt}
	base, err := validateBaseURL(s.traktBaseURL)
	if err != nil {
		return res, errors.New("Trakt: некорректный адрес API в манифесте")
	}
	ids := traktIDs{IMDB: req.IMDBID, TMDB: req.TMDBID}
	if ids.IMDB == "" && ids.TMDB == 0 {
		return s.skipped(req, "missing_ids"), nil
	}
	payload := traktScrobblePayload{Progress: req.Progress}
	switch req.MediaType {
	case mediaMovie:
		payload.Movie = &traktMovie{Title: req.Title, Year: req.Year, IDs: ids}
	case mediaEpisode:
		payload.Episode = &traktEpisode{Season: req.Season, Number: req.Episode}
		payload.Show = &traktShow{Title: req.Title, Year: req.Year, IDs: ids}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return res, fmt.Errorf("Trakt: не удалось сформировать запрос: %w", transport.SafeNetworkError(err, s.traktAccessToken, s.traktClientID))
	}
	endpoint := base + "/scrobble/" + req.Action
	reqCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return res, fmt.Errorf("Trakt: некорректный запрос: %w", transport.SafeNetworkError(err, s.traktAccessToken, s.traktClientID))
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("trakt-api-version", "2")
	httpReq.Header.Set("trakt-api-key", s.traktClientID)
	httpReq.Header.Set("Authorization", "Bearer "+s.traktAccessToken)
	httpReq.Header.Set("User-Agent", userAgent)

	resp, err := s.client.Do(httpReq)
	if err != nil {
		safe := transport.SafeNetworkError(err, s.traktAccessToken, s.traktClientID)
		s.logger.Warn("scrobble request failed",
			zap.String("provider", providerTrakt),
			zap.String("action", req.Action),
			zap.String("error", safe.Error()),
		)
		return res, fmt.Errorf("Trakt недоступен: %w", safe)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
	status := resp.StatusCode
	switch {
	case status >= 200 && status < 300:
		s.logger.Debug("scrobble sent",
			zap.String("provider", providerTrakt),
			zap.String("action", req.Action),
			zap.Int("status", status),
		)
		return Result{Provider: providerTrakt, Sent: true}, nil
	case status == http.StatusConflict:
		// Trakt reports a recently processed duplicate scrobble as 409.
		s.logger.Debug("scrobble duplicate",
			zap.String("provider", providerTrakt),
			zap.String("action", req.Action),
			zap.Int("status", status),
		)
		return Result{Provider: providerTrakt, Skipped: true, Reason: "duplicate"}, nil
	case status == http.StatusUnprocessableEntity:
		// Trakt rejects progress below 1% with 422; nothing to record.
		s.logger.Debug("scrobble ignored",
			zap.String("provider", providerTrakt),
			zap.String("action", req.Action),
			zap.Int("status", status),
		)
		return Result{Provider: providerTrakt, Skipped: true, Reason: "ignored_progress"}, nil
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		s.logger.Warn("scrobble token rejected",
			zap.String("provider", providerTrakt),
			zap.String("action", req.Action),
			zap.Int("status", status),
		)
		return res, fmt.Errorf("Trakt отклонил токен (HTTP %d)", status)
	case status == http.StatusTooManyRequests:
		s.logger.Warn("scrobble rate limited",
			zap.String("provider", providerTrakt),
			zap.String("action", req.Action),
			zap.Int("status", status),
		)
		return res, fmt.Errorf("Trakt: превышен лимит запросов (HTTP %d)", status)
	default:
		s.logger.Warn("scrobble upstream error",
			zap.String("provider", providerTrakt),
			zap.String("action", req.Action),
			zap.Int("status", status),
		)
		return res, fmt.Errorf("Trakt недоступен: HTTP %d", status)
	}
}

type shikimoriUserRate struct {
	TargetID   int    `json:"target_id"`
	TargetType string `json:"target_type"`
	Status     int    `json:"status"`
	Episodes   int    `json:"episodes"`
	UserID     int    `json:"user_id"`
}

type shikimoriPayload struct {
	UserRate shikimoriUserRate `json:"user_rate"`
}

func (s *Service) scrobbleShikimori(ctx context.Context, req Request) (Result, error) {
	res := Result{Provider: providerShikimori}
	if req.MediaType != mediaEpisode || req.Action != actionStop {
		return s.skipped(req, "unsupported"), nil
	}
	if req.ShikimoriID <= 0 {
		return s.skipped(req, "missing_ids"), nil
	}
	if _, err := validateBaseURL(s.shikimoriBaseURL); err != nil {
		return res, errors.New("Shikimori: некорректный адрес API в манифесте")
	}
	token, err := s.shikimori.token(ctx)
	if err != nil {
		return res, err
	}
	result, err := s.sendShikimoriUserRate(ctx, token, req)
	if !errors.Is(err, errShikimoriUnauthorized) {
		return result, err
	}
	// The API rejected the access token: refresh once and retry the whole
	// operation (whoami + user_rates) with the rotated token.
	fresh, refreshErr := s.shikimori.refreshAfter(ctx, token)
	if refreshErr != nil {
		s.logger.Warn("scrobble token rejected",
			zap.String("provider", providerShikimori),
			zap.String("action", req.Action),
			zap.Int("status", shikimoriRejectedStatus(err)),
		)
		return res, err
	}
	result, err = s.sendShikimoriUserRate(ctx, fresh, req)
	if errors.Is(err, errShikimoriUnauthorized) {
		s.logger.Warn("scrobble token rejected",
			zap.String("provider", providerShikimori),
			zap.String("action", req.Action),
			zap.Int("status", shikimoriRejectedStatus(err)),
		)
		return res, err
	}
	return result, err
}

// sendShikimoriUserRate posts the user_rate update with the given access token.
// Shikimori requires user_id in the payload; when the request does not carry
// one it is resolved once from GET /api/users/whoami and cached.
func (s *Service) sendShikimoriUserRate(ctx context.Context, token string, req Request) (Result, error) {
	res := Result{Provider: providerShikimori}
	userID := req.ShikimoriUserID
	if userID <= 0 {
		resolved, err := s.shikimori.userIDFor(ctx, token)
		if err != nil {
			return res, err
		}
		userID = resolved
	}
	payload := shikimoriPayload{UserRate: shikimoriUserRate{
		TargetID:   req.ShikimoriID,
		TargetType: "Anime",
		Status:     shikimoriStatusWatching,
		Episodes:   req.Episode,
		UserID:     userID,
	}}
	body, err := json.Marshal(payload)
	if err != nil {
		return res, fmt.Errorf("Shikimori: не удалось сформировать запрос: %w", transport.SafeNetworkError(err, token))
	}
	endpoint := strings.TrimRight(s.shikimoriBaseURL, "/") + "/api/v2/user_rates"
	reqCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return res, fmt.Errorf("Shikimori: некорректный запрос: %w", transport.SafeNetworkError(err, token))
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("User-Agent", userAgent)

	resp, err := s.client.Do(httpReq)
	if err != nil {
		safe := transport.SafeNetworkError(err, token)
		s.logger.Warn("scrobble request failed",
			zap.String("provider", providerShikimori),
			zap.String("action", req.Action),
			zap.String("error", safe.Error()),
		)
		return res, fmt.Errorf("Shikimori недоступен: %w", safe)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
	status := resp.StatusCode
	switch {
	case status >= 200 && status < 300:
		s.logger.Debug("scrobble sent",
			zap.String("provider", providerShikimori),
			zap.String("action", req.Action),
			zap.Int("status", status),
		)
		return Result{Provider: providerShikimori, Sent: true}, nil
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return res, &shikimoriRejectedError{status: status}
	default:
		s.logger.Warn("scrobble upstream error",
			zap.String("provider", providerShikimori),
			zap.String("action", req.Action),
			zap.Int("status", status),
		)
		return res, fmt.Errorf("Shikimori недоступен: HTTP %d", status)
	}
}

// validateBaseURL accepts only absolute http(s) URLs without userinfo, query
// or fragment so credentials and secrets can never leak through the base URL.
func validateBaseURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", errors.New("адрес не задан")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("поддерживаются только http(s) адреса")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("адрес содержит недопустимые элементы")
	}
	return raw, nil
}
