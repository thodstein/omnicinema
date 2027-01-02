package subtitles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	defaultProviderTimeout = 25 * time.Second
	// maxArchiveDownloadBytes bounds the compressed archive / raw download body
	// fetched from a subtitle provider before extraction checks its own limit.
	maxArchiveDownloadBytes = 8 << 20
	// maxExtractedSubtitleBytes is the hard ceiling for decompressed subtitle
	// payloads even when callers pass a larger budget.
	maxExtractedSubtitleBytes = 4 << 20
	providerUserAgent         = "OmniCinema-Hub/1.0"
)

// providerResponse is the bounded outcome of a provider HTTP request.
type providerResponse struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// providerRequest describes one bounded HTTP call to an upstream provider.
type providerRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte
	// MaxBytes bounds the response body when the status is 2xx.
	MaxBytes  int64
	Timeout   time.Duration
	UserAgent string
}

// newProviderClient clones base and adds redirect validation when the provider
// runs against public hosts. In tests AllowPrivate=true keeps httptest hosts
// usable, while production clients stay guarded by transport rules.
func newProviderClient(base *http.Client, allowPrivate bool) *http.Client {
	if base == nil {
		base = &http.Client{Timeout: defaultProviderTimeout}
	}
	clone := *base
	if allowPrivate {
		return &clone
	}
	previous := base.CheckRedirect
	clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("слишком много редиректов")
		}
		if req == nil || req.URL == nil {
			return errors.New("некорректный редирект")
		}
		if err := transport.ValidateRedirectURL(req.URL); err != nil {
			return err
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &clone
}

// doProviderRequest performs a bounded provider HTTP request. Transport errors
// are sanitized with transport.SafeNetworkError so query strings or upstream
// credentials cannot leak into logs. Non-2xx statuses are returned without an
// error so callers can handle 403/404/423/500 explicitly.
func doProviderRequest(ctx context.Context, client *http.Client, req providerRequest) (*providerResponse, error) {
	if client == nil {
		client = &http.Client{Timeout: defaultProviderTimeout}
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultProviderTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var bodyReader io.Reader
	if req.Body != nil {
		bodyReader = bytes.NewReader(req.Body)
	}
	httpReq, err := http.NewRequestWithContext(reqCtx, method, req.URL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("запрос: %w", transport.SafeNetworkError(err))
	}
	userAgent := req.UserAgent
	if userAgent == "" {
		userAgent = providerUserAgent
	}
	httpReq.Header.Set("User-Agent", userAgent)
	for key, value := range req.Headers {
		if strings.TrimSpace(value) != "" {
			httpReq.Header.Set(key, value)
		}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("сеть: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	out := &providerResponse{StatusCode: resp.StatusCode, Header: resp.Header.Clone()}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return out, nil
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 4 << 20
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("чтение ответа: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("ответ больше лимита %d байт", maxBytes)
	}
	out.Body = body
	return out, nil
}

// subtitleDownloadLimit applies the localization max_subtitle_bytes budget
// (when set) while keeping the 4 MiB hard ceiling.
func subtitleDownloadLimit(maxBytes int64) int64 {
	if maxBytes <= 0 || maxBytes > maxExtractedSubtitleBytes {
		return maxExtractedSubtitleBytes
	}
	return maxBytes
}

// resolveProviderURL resolves a possibly relative link against baseURL and
// rejects schemes other than http/https.
func resolveProviderURL(baseURL, raw string) (string, error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", fmt.Errorf("некорректный base_url: %w", err)
	}
	ref, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("некорректная ссылка: %w", err)
	}
	resolved := base.ResolveReference(ref)
	if resolved.Scheme != "http" && resolved.Scheme != "https" {
		return "", errors.New("ссылка должна быть http(s)")
	}
	return resolved.String(), nil
}

// sameHostOrSubdomain reports whether rawURL targets baseURL's hostname or a
// subdomain of it.
func sameHostOrSubdomain(rawURL, baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	b, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	baseHost := strings.ToLower(strings.TrimSuffix(b.Hostname(), "."))
	if host == "" || baseHost == "" {
		return false
	}
	return host == baseHost || strings.HasSuffix(host, "."+baseHost)
}

// sameHost reports whether rawURL targets exactly baseURL's hostname.
func sameHost(rawURL, baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	b, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	baseHost := strings.ToLower(strings.TrimSuffix(b.Hostname(), "."))
	return host != "" && host == baseHost
}

// decodeProviderText converts subtitle page/file bytes to UTF-8 text using the
// declared encoding, falling back to Windows-1251 for invalid UTF-8 (common
// for Russian subtitle archives).
func decodeProviderText(data []byte, encoding string) string {
	return DecodeCharset(data, encoding)
}

var (
	htmlTagsRe      = regexp.MustCompile(`(?s)<[^>]*>`)
	whitespaceRunRe = regexp.MustCompile(`\s+`)
)

var (
	anchorOpenRe = regexp.MustCompile(`(?is)<a\b([^>]*)>`)
	htmlAttrRe   = regexp.MustCompile("(?i)([a-zA-Z_:][a-zA-Z0-9_:.-]*)\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|([^\\s\"'<>`]+))")
)

// htmlUnescapeString unescapes HTML entities in provider links/titles.
func htmlUnescapeString(value string) string {
	return html.UnescapeString(value)
}

// htmlAttrValue extracts an attribute value from a tag attribute fragment
// (case-insensitive, double/single/unquoted values).
func htmlAttrValue(attrs, name string) string {
	target := strings.ToLower(strings.TrimSpace(name))
	for _, match := range htmlAttrRe.FindAllStringSubmatch(attrs, -1) {
		if len(match) < 5 || strings.ToLower(match[1]) != target {
			continue
		}
		for _, value := range match[2:5] {
			if value != "" {
				return value
			}
		}
		return ""
	}
	return ""
}

// stripHTMLText removes HTML tags, unescapes entities and collapses whitespace.
func stripHTMLText(fragment string) string {
	text := htmlTagsRe.ReplaceAllString(fragment, " ")
	text = html.UnescapeString(text)
	return strings.TrimSpace(whitespaceRunRe.ReplaceAllString(text, " "))
}

// collapseSpaces collapses runs of whitespace into single spaces and trims.
func collapseSpaces(value string) string {
	return strings.TrimSpace(whitespaceRunRe.ReplaceAllString(value, " "))
}

// normalizeWordTokens returns lowercase alphanumeric tokens (unicode-aware).
func normalizeWordTokens(value string) []string {
	var b strings.Builder
	lastToken := false
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastToken = true
			continue
		}
		if lastToken {
			b.WriteByte(' ')
			lastToken = false
		}
	}
	return strings.Fields(b.String())
}

// firstNonEmpty returns the first non-blank string value.
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// normalizeQualityLabel maps subf2m's rate span class to a stable label.
func normalizeQualityLabel(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "good", "positive", "excellent":
		return "good"
	case "bad", "negative", "poor":
		return "bad"
	case "", "not rated", "neutral":
		return ""
	}
	return value
}
