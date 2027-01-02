package iptv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

// AceStream engine adapter (FR-IPTV-04). The Hub talks to an external
// AceStream HTTP engine (aceproxy / acestream-proxy style API):
//
//	POST {endpoint}/ace/start  {"id": "<content_id>", "format": "hls"}
//	POST {endpoint}/ace/stop   {"id": "<content_id>"} | {"session_id": "..."}
//
// The engine answers with a playable HLS/HTTP URL (play_url, url or hls).
// The Hub never proxies video: the returned URL goes straight to the client.
var (
	// ErrAceStreamUnavailable is returned when the AceStream engine is
	// disabled, unreachable, times out, answers with a non-2xx status or an
	// unusable payload, or returns a play URL rejected by SSRF validation.
	ErrAceStreamUnavailable = errors.New("AceStream-движок недоступен")
	// ErrAceStreamInvalidID is returned for a malformed content_id.
	ErrAceStreamInvalidID = errors.New("некорректный AceStream content_id")
)

var aceContentIDPattern = regexp.MustCompile(`^[A-Za-z0-9]{16,64}$`)

const (
	defaultAceStreamTimeout = 15 * time.Second
	maxAceStreamTimeout     = 60 * time.Second
	maxAceStreamStopTimeout = 5 * time.Second
	maxAceStreamResponse    = 64 << 10
	aceStreamPrefix         = "acestream://"
)

// AceStreamConfig configures the optional AceStream engine adapter.
type AceStreamConfig struct {
	Enabled   bool
	Endpoint  string
	HLSPrefix string
	Timeout   time.Duration
}

// AceStreamConfigFromManifest converts the manifest section into the adapter
// configuration (timeout_ms -> time.Duration).
func AceStreamConfigFromManifest(src manifest.AceStreamEngine) AceStreamConfig {
	return AceStreamConfig{
		Enabled:   src.Enabled,
		Endpoint:  src.Endpoint,
		HLSPrefix: src.HLSPrefix,
		Timeout:   time.Duration(src.TimeoutMS) * time.Millisecond,
	}
}

// AceStream is an HTTP client for an external AceStream engine.
type AceStream struct {
	cfg      AceStreamConfig
	endpoint *url.URL
	prefix   *url.URL
	client   *http.Client
}

// NewAceStream builds an AceStream adapter. The endpoint and optional
// HLSPrefix are validated lazily: an invalid endpoint yields a disabled
// adapter whose Start returns ErrAceStreamUnavailable.
func NewAceStream(cfg AceStreamConfig) *AceStream {
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	cfg.HLSPrefix = strings.TrimSpace(cfg.HLSPrefix)
	a := &AceStream{cfg: cfg}
	if parsed, ok := parseAceHTTPURL(cfg.Endpoint); ok {
		a.endpoint = parsed
	}
	if cfg.HLSPrefix != "" {
		if parsed, ok := parseAceHTTPURL(cfg.HLSPrefix); ok {
			a.prefix = parsed
		} else if a.endpoint != nil {
			if rel, err := url.Parse(cfg.HLSPrefix); err == nil {
				if resolved, ok := parseAceHTTPURL(a.endpoint.ResolveReference(rel).String()); ok {
					a.prefix = resolved
				}
			}
		}
	}
	transportClone := http.DefaultTransport.(*http.Transport).Clone()
	// The engine is a local/configured sidecar: never route it through a
	// system/env HTTP proxy and do not follow redirects automatically.
	transportClone.Proxy = nil
	a.client = &http.Client{
		Transport: transportClone,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return a
}

func parseAceHTTPURL(raw string) (*url.URL, bool) {
	if raw == "" {
		return nil, false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return nil, false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, false
	}
	if parsed.User != nil {
		return nil, false
	}
	return parsed, true
}

// Enabled reports whether the adapter is enabled and has a valid endpoint.
func (a *AceStream) Enabled() bool {
	return a != nil && a.cfg.Enabled && a.endpoint != nil
}

func (a *AceStream) timeout() time.Duration {
	timeout := a.cfg.Timeout
	if timeout <= 0 {
		timeout = defaultAceStreamTimeout
	}
	if timeout > maxAceStreamTimeout {
		timeout = maxAceStreamTimeout
	}
	return timeout
}

func (a *AceStream) stopTimeout() time.Duration {
	timeout := a.cfg.Timeout
	if timeout <= 0 || timeout > maxAceStreamStopTimeout {
		timeout = maxAceStreamStopTimeout
	}
	return timeout
}

type aceStartResponse struct {
	PlayURL   string          `json:"play_url"`
	URL       string          `json:"url"`
	HLS       string          `json:"hls"`
	SessionID json.RawMessage `json:"session_id"`
}

func aceUnavailable(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrAceStreamUnavailable, fmt.Sprintf(format, args...))
}

func firstNonEmptyAceURL(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func rawJSONScalar(raw json.RawMessage) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return strings.TrimSpace(str)
	}
	var num json.Number
	if err := json.Unmarshal(raw, &num); err == nil {
		return strings.TrimSpace(num.String())
	}
	return ""
}

func (a *AceStream) postJSON(ctx context.Context, path string, payload any, timeout time.Duration) ([]byte, error) {
	if a == nil || !a.cfg.Enabled || a.endpoint == nil {
		return nil, aceUnavailable("движок выключен или endpoint не задан")
	}
	target := *a.endpoint
	target.Path = strings.TrimRight(target.Path, "/") + path
	target.RawQuery = ""
	target.Fragment = ""
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, aceUnavailable("не удалось сформировать запрос: %v", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, aceUnavailable("некорректный HTTP-запрос к движку: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAceStreamUnavailable, transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, aceUnavailable("движок вернул HTTP %d", resp.StatusCode)
	}
	data, err := readIPTVBody(resp.Body, maxAceStreamResponse)
	if err != nil {
		return nil, aceUnavailable("некорректный ответ движка: %v", err)
	}
	return data, nil
}

// Start asks the engine to open a session for contentID and returns the
// validated playable HTTP(S) URL. On any post-start failure the session is
// stopped best-effort so the engine does not leak it.
func (a *AceStream) Start(ctx context.Context, contentID string) (string, error) {
	contentID = strings.TrimSpace(contentID)
	if !aceContentIDPattern.MatchString(contentID) {
		return "", fmt.Errorf("%w: content_id должен содержать 16..64 символа [A-Za-z0-9]", ErrAceStreamInvalidID)
	}
	if !a.Enabled() {
		return "", aceUnavailable("движок выключен или endpoint не задан")
	}
	data, err := a.postJSON(ctx, "/ace/start", map[string]string{"id": contentID, "format": "hls"}, a.timeout())
	if err != nil {
		return "", err
	}
	var parsed aceStartResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", aceUnavailable("некорректный JSON ответа движка: %v", err)
	}
	sessionID := rawJSONScalar(parsed.SessionID)
	candidate := firstNonEmptyAceURL(parsed.PlayURL, parsed.URL, parsed.HLS)
	if candidate == "" {
		a.stopBestEffort(contentID, sessionID)
		return "", aceUnavailable("движок не вернул play_url")
	}
	resolved, err := a.resolvePlayURL(candidate)
	if err != nil {
		a.stopBestEffort(contentID, sessionID)
		return "", err
	}
	return resolved.String(), nil
}

// Stop closes the engine session best-effort. It prefers session_id when the
// engine provided one; otherwise it falls back to contentID.
func (a *AceStream) Stop(ctx context.Context, contentID, sessionID string) error {
	if !a.Enabled() {
		return aceUnavailable("движок выключен или endpoint не задан")
	}
	payload := map[string]string{}
	if trimmed := strings.TrimSpace(sessionID); trimmed != "" {
		payload["session_id"] = trimmed
	} else {
		payload["id"] = strings.TrimSpace(contentID)
	}
	_, err := a.postJSON(ctx, "/ace/stop", payload, a.stopTimeout())
	return err
}

func (a *AceStream) stopBestEffort(contentID, sessionID string) {
	if a == nil || a.endpoint == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.stopTimeout())
	defer cancel()
	_ = a.Stop(ctx, contentID, sessionID)
}

// resolvePlayURL turns the engine-provided value into an absolute HTTP(S) URL:
// relative paths are joined with HLSPrefix when configured, otherwise resolved
// against Endpoint. The final URL is validated (see validateAcePlayURL).
func (a *AceStream) resolvePlayURL(candidate string) (*url.URL, error) {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return nil, aceUnavailable("пустой play_url")
	}
	var resolved *url.URL
	if strings.Contains(trimmed, "://") {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return nil, aceUnavailable("некорректный play_url")
		}
		resolved = parsed
	} else if a.prefix != nil {
		prefix := strings.TrimRight(a.prefix.String(), "/")
		joined := prefix + "/" + strings.TrimLeft(trimmed, "/")
		parsed, err := url.Parse(joined)
		if err != nil {
			return nil, aceUnavailable("некорректный play_url после подстановки hls_prefix")
		}
		resolved = parsed
	} else {
		rel, err := url.Parse(trimmed)
		if err != nil {
			return nil, aceUnavailable("некорректный относительный play_url")
		}
		resolved = a.endpoint.ResolveReference(rel)
	}
	if err := a.validatePlayURL(resolved); err != nil {
		return nil, err
	}
	return resolved, nil
}

// validatePlayURL enforces SSRF rules for the playable URL:
//   - only http/https with a host and without embedded userinfo;
//   - public hosts are allowed (the engine may point to a remote CDN);
//   - local/private hosts (loopback, RFC1918, link-local, single-label
//     docker names, .local/.lan/.internal) are allowed ONLY when the URL
//     origin (host + effective port) equals the configured engine endpoint
//     origin or the configured HLSPrefix origin. This lets a local engine
//     return its own stream path while blocking redirects to other local
//     services. Hostname resolution is intentionally not performed here (no
//     network I/O during validation).
func (a *AceStream) validatePlayURL(u *url.URL) error {
	if u == nil || u.Host == "" {
		return aceUnavailable("play_url без хоста")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return aceUnavailable("play_url должен использовать http или https")
	}
	if u.User != nil {
		return aceUnavailable("play_url не должен содержать учётные данные")
	}
	host := u.Hostname()
	if host == "" {
		return aceUnavailable("play_url без хоста")
	}
	if !isLocalOrPrivateHost(host) {
		return nil
	}
	originHost, originPort := urlOrigin(u)
	allowed := [][2]string{}
	if a.endpoint != nil {
		allowed = append(allowed, originTuple(a.endpoint))
	}
	if a.prefix != nil {
		allowed = append(allowed, originTuple(a.prefix))
	}
	for _, candidate := range allowed {
		if candidate[0] == originHost && candidate[1] == originPort {
			return nil
		}
	}
	return aceUnavailable("play_url указывает на локальный или приватный хост вне настроенного движка")
}

func urlOrigin(u *url.URL) (string, string) {
	host := strings.ToLower(strings.Trim(u.Hostname(), "[]"))
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	return host, port
}

func originTuple(u *url.URL) [2]string {
	host, port := urlOrigin(u)
	return [2]string{host, port}
}

// isLocalOrPrivateHost classifies literal IPs and well-known local names.
func isLocalOrPrivateHost(host string) bool {
	host = strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if host == "" {
		return true
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
			ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()
	}
	// Single-label names (docker compose services, LAN hosts) are local.
	if !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".local", ".lan", ".internal", ".home.arpa", ".localdomain"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

// acestreamIDFromURL extracts a content_id from `acestream://<id>` or
// `acestream://?id=<id>`. Invalid ids are rejected.
func acestreamIDFromURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < len(aceStreamPrefix) || !strings.EqualFold(trimmed[:len(aceStreamPrefix)], aceStreamPrefix) {
		return "", false
	}
	rest := trimmed[len(aceStreamPrefix):]
	id := ""
	if strings.HasPrefix(rest, "?") {
		values, err := url.ParseQuery(rest[1:])
		if err != nil {
			return "", false
		}
		id = strings.TrimSpace(values.Get("id"))
	} else {
		if idx := strings.IndexAny(rest, "?#"); idx >= 0 {
			rest = rest[:idx]
		}
		id = strings.Trim(rest, "/")
		if slash := strings.IndexByte(id, '/'); slash >= 0 {
			id = id[:slash]
		}
	}
	if !aceContentIDPattern.MatchString(id) {
		return "", false
	}
	return id, true
}

// applyAceAvailability sets HasAceStream on channels according to the current
// engine state. It is applied on every Channels() return so hot-toggling the
// engine does not require refetching playlists.
func applyAceAvailability(channels []Channel, engine *AceStream) {
	enabled := engine != nil && engine.Enabled()
	for i := range channels {
		channels[i].HasAceStream = enabled && channels[i].AceStreamID != ""
	}
}

// SetAceStream configures the AceStream engine adapter used by Channels
// (has_acestream flag) and StartAceStream. Safe for concurrent use.
func (s *Service) SetAceStream(cfg AceStreamConfig) {
	engine := NewAceStream(cfg)
	s.mu.Lock()
	s.aceStream = engine
	s.mu.Unlock()
}

// StartAceStream opens an AceStream session through the configured engine and
// returns the direct HLS/HTTP play URL.
func (s *Service) StartAceStream(ctx context.Context, contentID string) (string, error) {
	s.mu.Lock()
	engine := s.aceStream
	s.mu.Unlock()
	if engine == nil {
		engine = NewAceStream(AceStreamConfig{})
	}
	return engine.Start(ctx, contentID)
}
