package scrobble

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	shikimoriTokenPath  = "/oauth/token"
	shikimoriWhoamiPath = "/api/users/whoami"

	// shikimoriExpirySkew refreshes the access token slightly before its
	// documented expires_in so an in-flight request never races expiry.
	shikimoriExpirySkew = time.Minute

	shikimoriTokenFileLimit = 64 << 10
)

// errShikimoriUnauthorized marks a 401/403 from Shikimori so the caller can
// refresh the access token once and retry the request.
var errShikimoriUnauthorized = errors.New("shikimori token rejected")

// shikimoriRejectedError carries the upstream HTTP status of a rejected
// access token; its message never contains the token itself.
type shikimoriRejectedError struct {
	status int
}

func (e *shikimoriRejectedError) Error() string {
	return fmt.Sprintf("Shikimori отклонил токен (HTTP %d)", e.status)
}

func (e *shikimoriRejectedError) Unwrap() error { return errShikimoriUnauthorized }

func shikimoriRejectedStatus(err error) int {
	var rejected *shikimoriRejectedError
	if errors.As(err, &rejected) {
		return rejected.status
	}
	return http.StatusUnauthorized
}

// shikimoriTokenFile is the rotated OAuth token pair persisted next to the Hub
// cache database so restarts (including embedded sidecars) keep using the
// freshest Shikimori token instead of the build-time SHIKIMORI_TOKEN.
type shikimoriTokenFile struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
}

// shikimoriAuth owns the Shikimori OAuth token lifecycle: it holds the current
// access/refresh pair, refreshes the access token via POST /oauth/token when it
// is missing or expired, persists the rotated pair to disk and resolves the
// token owner's numeric user id via GET /api/users/whoami. Tokens are never
// logged or included in returned errors.
type shikimoriAuth struct {
	mu       sync.Mutex
	baseURL  string
	client   *http.Client
	timeout  time.Duration
	now      func() time.Time
	logger   *zap.Logger
	clientID string
	secret   string
	file     string

	accessToken  string
	refreshToken string
	expiresAt    time.Time
	userID       int
}

func newShikimoriAuth(opts Options, client *http.Client, timeout time.Duration, logger *zap.Logger, now func() time.Time) *shikimoriAuth {
	auth := &shikimoriAuth{
		baseURL:      strings.TrimRight(strings.TrimSpace(opts.ShikimoriBaseURL), "/"),
		client:       client,
		timeout:      timeout,
		now:          now,
		logger:       logger,
		clientID:     strings.TrimSpace(opts.ShikimoriClientID),
		secret:       strings.TrimSpace(opts.ShikimoriClientSecret),
		file:         strings.TrimSpace(opts.ShikimoriTokenFile),
		accessToken:  strings.TrimSpace(opts.ShikimoriToken),
		refreshToken: strings.TrimSpace(opts.ShikimoriRefreshToken),
	}
	auth.loadTokenFile()
	return auth
}

// configured reports whether scrobbling to Shikimori can be attempted: the
// API base URL and either an access token or a refresh token must be present.
func (a *shikimoriAuth) configured() bool {
	if a.baseURL == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.accessToken != "" || a.refreshToken != ""
}

// token returns a usable access token. When the stored token is missing or
// about to expire and refresh credentials are available, it refreshes first.
func (a *shikimoriAuth) token(ctx context.Context) (string, error) {
	a.mu.Lock()
	access := a.accessToken
	expired := !a.expiresAt.IsZero() && !a.now().Add(shikimoriExpirySkew).Before(a.expiresAt)
	a.mu.Unlock()
	if access != "" && !expired {
		return access, nil
	}
	if err := a.refresh(ctx, access); err != nil {
		if access != "" {
			// Keep the last known token: the upstream decides whether it is
			// still valid, and a 401 triggers one refresh attempt anyway.
			return access, nil
		}
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.accessToken, nil
}

// refreshAfter updates the token after rejected got a 401/403 and returns the
// fresh access token. Concurrent callers that already rotated the token reuse
// the new value without a second HTTP request.
func (a *shikimoriAuth) refreshAfter(ctx context.Context, rejected string) (string, error) {
	if err := a.refresh(ctx, rejected); err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.accessToken, nil
}

// refresh exchanges the refresh token for a new access/refresh pair. stale is
// the access token the caller observed as invalid (empty when proactively
// refreshing before any request); when another goroutine already replaced it
// the call becomes a no-op.
func (a *shikimoriAuth) refresh(ctx context.Context, stale string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if stale != "" && a.accessToken != stale && a.accessToken != "" {
		return nil
	}
	if a.refreshToken == "" || a.clientID == "" {
		return errors.New("Shikimori: refresh_token или client_id не настроены")
	}
	base, err := validateBaseURL(a.baseURL)
	if err != nil {
		return errors.New("Shikimori: некорректный адрес API в манифесте")
	}
	secrets := []string{a.accessToken, a.refreshToken, a.secret}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("client_id", a.clientID)
	if a.secret != "" {
		form.Set("client_secret", a.secret)
	}
	form.Set("refresh_token", a.refreshToken)
	reqCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, base+shikimoriTokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("Shikimori: некорректный запрос обновления токена: %w", transport.SafeNetworkError(err, secrets...))
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", userAgent)

	resp, err := a.client.Do(httpReq)
	if err != nil {
		safe := transport.SafeNetworkError(err, secrets...)
		a.logger.Warn("shikimori token refresh failed", zap.String("error", safe.Error()))
		return fmt.Errorf("Shikimori недоступен: %w", safe)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		a.logger.Warn("shikimori token refresh rejected", zap.Int("status", resp.StatusCode))
		return fmt.Errorf("Shikimori: обновление токена отклонено (HTTP %d)", resp.StatusCode)
	}
	var payload struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || strings.TrimSpace(payload.AccessToken) == "" {
		a.logger.Warn("shikimori token refresh returned malformed payload")
		return errors.New("Shikimori: некорректный ответ обновления токена")
	}
	a.accessToken = strings.TrimSpace(payload.AccessToken)
	if rotated := strings.TrimSpace(payload.RefreshToken); rotated != "" {
		a.refreshToken = rotated
	}
	if payload.ExpiresIn > 0 {
		a.expiresAt = a.now().Add(time.Duration(payload.ExpiresIn) * time.Second)
	} else {
		a.expiresAt = time.Time{}
	}
	if err := a.saveTokenFileLocked(); err != nil {
		a.logger.Warn("shikimori token file write failed", zap.Error(err))
	}
	a.logger.Debug("shikimori token refreshed")
	return nil
}

// userID resolves and caches the numeric Shikimori user id of the token owner.
func (a *shikimoriAuth) userIDFor(ctx context.Context, token string) (int, error) {
	a.mu.Lock()
	if a.userID > 0 {
		defer a.mu.Unlock()
		return a.userID, nil
	}
	a.mu.Unlock()
	base, err := validateBaseURL(a.baseURL)
	if err != nil {
		return 0, errors.New("Shikimori: некорректный адрес API в манифесте")
	}
	reqCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base+shikimoriWhoamiPath, nil)
	if err != nil {
		return 0, fmt.Errorf("Shikimori: некорректный запрос: %w", transport.SafeNetworkError(err, token))
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("User-Agent", userAgent)

	resp, err := a.client.Do(httpReq)
	if err != nil {
		safe := transport.SafeNetworkError(err, token)
		a.logger.Warn("shikimori whoami failed", zap.String("error", safe.Error()))
		return 0, fmt.Errorf("Shikimori недоступен: %w", safe)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return 0, &shikimoriRejectedError{status: resp.StatusCode}
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		a.logger.Warn("shikimori whoami upstream error", zap.Int("status", resp.StatusCode))
		return 0, fmt.Errorf("Shikimori недоступен: HTTP %d", resp.StatusCode)
	}
	var who struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(body, &who); err != nil || who.ID <= 0 {
		return 0, errors.New("Shikimori: не удалось определить пользователя по токену")
	}
	a.mu.Lock()
	a.userID = who.ID
	a.mu.Unlock()
	return who.ID, nil
}

func (a *shikimoriAuth) loadTokenFile() {
	if a.file == "" {
		return
	}
	data, err := os.ReadFile(a.file)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			a.logger.Warn("shikimori token file unreadable", zap.Error(err))
		}
		return
	}
	if len(data) > shikimoriTokenFileLimit {
		a.logger.Warn("shikimori token file ignored: too large")
		return
	}
	var tf shikimoriTokenFile
	if err := json.Unmarshal(data, &tf); err != nil {
		a.logger.Warn("shikimori token file ignored: malformed JSON")
		return
	}
	access := strings.TrimSpace(tf.AccessToken)
	if access == "" {
		return
	}
	a.accessToken = access
	if rotated := strings.TrimSpace(tf.RefreshToken); rotated != "" {
		a.refreshToken = rotated
	}
	a.expiresAt = tf.ExpiresAt
}

// saveTokenFileLocked atomically writes the rotated token pair. The caller
// must hold a.mu.
func (a *shikimoriAuth) saveTokenFileLocked() error {
	if a.file == "" {
		return nil
	}
	data, err := json.MarshalIndent(shikimoriTokenFile{
		AccessToken:  a.accessToken,
		RefreshToken: a.refreshToken,
		ExpiresAt:    a.expiresAt,
	}, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(a.file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := a.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, a.file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
