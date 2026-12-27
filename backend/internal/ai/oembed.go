package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

const (
	// maxOEmbedResponseBytes bounds every oEmbed/discovery HTTP response body.
	maxOEmbedResponseBytes = 1 << 20 // 1 MiB
	// oEmbedConcurrency limits parallel oEmbed lookups per feed.
	oEmbedConcurrency = 8
	// defaultOEmbedTimeout is used only when the caller did not pass ClientFor.
	defaultOEmbedTimeout = 10 * time.Second
	oEmbedUserAgent      = "OmniCinema-Hub/1.0"
)

// OEmbedResolver controls how feed entries are enriched with oEmbed metadata.
//   - TemplateURL is a declarative oEmbed endpoint template containing "{url}"
//     (the url.QueryEscape'd entry URL replaces the placeholder).
//   - FallbackDiscovery enables generic oEmbed discovery via the entry page HTML
//     (<link rel="alternate" type="application/json+oembed" href="..."> or
//     text/xml+oembed) when no template is set or the template lookup fails.
//   - ClientFor picks the split-tunnel HTTP client for every URL (proxy for
//     external parsers/metadata, direct for local services). Nil falls back to
//     a bounded default client.
type OEmbedResolver struct {
	ClientFor         func(rawURL string) *http.Client
	TemplateURL       string
	FallbackDiscovery bool
	// AllowPrivateHosts disables SSRF protection for tests using httptest on
	// loopback. It must stay false in production.
	AllowPrivateHosts bool
}

type oEmbedMeta struct {
	Title        string `json:"title" xml:"title"`
	AuthorName   string `json:"author_name" xml:"author_name"`
	AuthorURL    string `json:"author_url" xml:"author_url"`
	ProviderName string `json:"provider_name" xml:"provider_name"`
	ThumbnailURL string `json:"thumbnail_url" xml:"thumbnail_url"`
}

// ValidateOEmbedTarget checks that rawURL is an http(s) URL pointing to a
// public host (rejects loopback, private, link-local, local service names and
// DNS names resolving to non-public IPs). It is used before every oEmbed and
// discovery request and for every redirect hop.
func ValidateOEmbedTarget(ctx context.Context, rawURL string) error {
	return validateOEmbedTarget(ctx, rawURL, false)
}

func validateOEmbedTarget(ctx context.Context, rawURL string, allowPrivate bool) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return errors.New("oEmbed: пустой URL")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return errors.New("oEmbed: некорректный URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.Host == "" {
		return errors.New("oEmbed: допустимы только http(s) URL")
	}
	if parsed.User != nil {
		return errors.New("oEmbed: URL с учётными данными запрещён")
	}
	if allowPrivate {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" || isLocalOEmbedHost(host) {
		return errors.New("oEmbed: локальный или внутренний хост запрещён")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !isPublicIP(ip) {
			return errors.New("oEmbed: приватный IP запрещён")
		}
		return nil
	}
	if !strings.Contains(host, ".") {
		return errors.New("oEmbed: односоставное имя хоста запрещено")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return errors.New("oEmbed: не удалось разрешить хост")
	}
	for _, entry := range ips {
		if !isPublicIP(entry.IP) {
			return errors.New("oEmbed: хост разрешается в приватный IP")
		}
	}
	return nil
}

func isLocalOEmbedHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	switch host {
	case "torrserver", "prowlarr", "jacred", "pocketbase", "flaresolverr", "host.docker.internal":
		return true
	}
	return false
}

func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		// CGNAT 100.64.0.0/10 and 0.0.0.0/8 are not public destinations.
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return false
		}
		if ip4[0] == 0 {
			return false
		}
	}
	return true
}

// EnrichEntries returns a copy of entries enriched with oEmbed metadata.
// Lookups run concurrently (bounded), respect ctx and never fail the feed:
// entries whose lookup fails or times out are returned unchanged. Existing
// Title/ThumbnailURL/author fields are never overwritten; only empty fields
// are filled.
func EnrichEntries(ctx context.Context, entries []Entry, resolver OEmbedResolver) []Entry {
	if len(entries) == 0 {
		return entries
	}
	out := make([]Entry, len(entries))
	copy(out, entries)

	template := strings.TrimSpace(resolver.TemplateURL)
	useTemplate := validOEmbedTemplate(template)
	if !useTemplate && !resolver.FallbackDiscovery {
		return out
	}
	clientFor := resolver.ClientFor
	if clientFor == nil {
		defaultClient := &http.Client{Timeout: defaultOEmbedTimeout}
		clientFor = func(string) *http.Client { return defaultClient }
	}

	sem := make(chan struct{}, oEmbedConcurrency)
	var wg sync.WaitGroup
	for i := range out {
		entryURL := strings.TrimSpace(out[i].URL)
		if !isHTTPURL(entryURL) {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		i, entryURL := i, entryURL
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			meta, endpoint, err := lookupOEmbed(ctx, clientFor, entryURL, template, useTemplate, resolver.FallbackDiscovery, resolver.AllowPrivateHosts)
			if err != nil || meta == nil {
				return
			}
			applyOEmbed(&out[i], meta, endpoint)
		}()
	}
	wg.Wait()
	return out
}

// EnrichWithOEmbed enriches entries using a single declarative oEmbed template
// URL containing "{url}". It is a convenience wrapper around EnrichEntries
// without HTML discovery fallback.
func EnrichWithOEmbed(ctx context.Context, entries []Entry, clientFor func(rawURL string) *http.Client, templateURL string) []Entry {
	return EnrichEntries(ctx, entries, OEmbedResolver{
		ClientFor:   clientFor,
		TemplateURL: templateURL,
	})
}

func lookupOEmbed(ctx context.Context, clientFor func(string) *http.Client, entryURL, template string, useTemplate, allowDiscovery, allowPrivate bool) (*oEmbedMeta, string, error) {
	if useTemplate {
		endpoint := strings.ReplaceAll(template, "{url}", url.QueryEscape(entryURL))
		if isHTTPURL(endpoint) {
			if meta, err := fetchOEmbed(ctx, clientFor, endpoint, allowPrivate); err == nil {
				return meta, endpoint, nil
			}
		}
	}
	if allowDiscovery {
		endpoint, err := discoverOEmbedEndpoint(ctx, clientFor, entryURL, allowPrivate)
		if err != nil {
			return nil, "", err
		}
		meta, err := fetchOEmbed(ctx, clientFor, endpoint, allowPrivate)
		if err != nil {
			return nil, "", err
		}
		return meta, endpoint, nil
	}
	return nil, "", errors.New("oEmbed: шаблон не задан или недоступен")
}

// safeOEmbedClient clones the caller-provided split-tunnel client and validates
// every redirect hop with the same SSRF policy as the initial URL.
func safeOEmbedClient(base *http.Client, allowPrivate bool) *http.Client {
	if base == nil {
		base = &http.Client{Timeout: defaultOEmbedTimeout}
	}
	return &http.Client{
		Transport: base.Transport,
		Jar:       base.Jar,
		Timeout:   base.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("oEmbed: слишком много редиректов")
			}
			return validateOEmbedTarget(req.Context(), req.URL.String(), allowPrivate)
		},
	}
}

func fetchOEmbed(ctx context.Context, clientFor func(string) *http.Client, endpoint string, allowPrivate bool) (*oEmbedMeta, error) {
	if err := validateOEmbedTarget(ctx, endpoint, allowPrivate); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, application/xml;q=0.9, text/xml;q=0.8, */*;q=0.5")
	req.Header.Set("User-Agent", oEmbedUserAgent)
	resp, err := safeOEmbedClient(clientFor(endpoint), allowPrivate).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oEmbed: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp.Body, maxOEmbedResponseBytes)
	if err != nil {
		return nil, err
	}
	return parseOEmbed(body)
}

func parseOEmbed(body []byte) (*oEmbedMeta, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return nil, errors.New("oEmbed: пустой ответ")
	}
	var meta oEmbedMeta
	switch trimmed[0] {
	case '{':
		if err := json.Unmarshal(trimmed, &meta); err != nil {
			return nil, fmt.Errorf("oEmbed JSON: %w", err)
		}
	case '<':
		if err := xml.Unmarshal(trimmed, &meta); err != nil {
			return nil, fmt.Errorf("oEmbed XML: %w", err)
		}
	default:
		return nil, errors.New("oEmbed: неизвестный формат ответа")
	}
	meta.Title = strings.TrimSpace(meta.Title)
	meta.AuthorName = strings.TrimSpace(meta.AuthorName)
	meta.AuthorURL = strings.TrimSpace(meta.AuthorURL)
	meta.ProviderName = strings.TrimSpace(meta.ProviderName)
	meta.ThumbnailURL = strings.TrimSpace(meta.ThumbnailURL)
	return &meta, nil
}

func discoverOEmbedEndpoint(ctx context.Context, clientFor func(string) *http.Client, pageURL string, allowPrivate bool) (string, error) {
	if err := validateOEmbedTarget(ctx, pageURL, allowPrivate); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/html, application/xhtml+xml;q=0.9, */*;q=0.5")
	req.Header.Set("User-Agent", oEmbedUserAgent)
	resp, err := safeOEmbedClient(clientFor(pageURL), allowPrivate).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("oEmbed discovery: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp.Body, maxOEmbedResponseBytes)
	if err != nil {
		return "", err
	}
	base := pageURL
	if resp.Request != nil && resp.Request.URL != nil {
		base = resp.Request.URL.String()
	}
	endpoint, err := findOEmbedLink(body, base)
	if err != nil {
		return "", err
	}
	if err := validateOEmbedTarget(ctx, endpoint, allowPrivate); err != nil {
		return "", err
	}
	return endpoint, nil
}

// findOEmbedLink scans HTML for a generic oEmbed discovery <link> element and
// resolves its href against baseURL. JSON oEmbed links take precedence over XML.
func findOEmbedLink(body []byte, baseURL string) (string, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	var jsonHref, xmlHref string
	tokenizer := html.NewTokenizer(bytes.NewReader(body))
	for {
		tokenType := tokenizer.Next()
		if tokenType == html.ErrorToken {
			break
		}
		if tokenType != html.StartTagToken && tokenType != html.SelfClosingTagToken {
			continue
		}
		token := tokenizer.Token()
		if !strings.EqualFold(token.Data, "link") {
			continue
		}
		var rel, mediaType, href string
		for _, attr := range token.Attr {
			switch strings.ToLower(attr.Key) {
			case "rel":
				rel = attr.Val
			case "type":
				mediaType = attr.Val
			case "href":
				href = attr.Val
			}
		}
		href = strings.TrimSpace(href)
		if href == "" || !hasRelToken(rel, "alternate") {
			continue
		}
		mediaType = strings.ToLower(strings.TrimSpace(strings.SplitN(mediaType, ";", 2)[0]))
		switch mediaType {
		case "application/json+oembed":
			if jsonHref == "" {
				jsonHref = href
			}
		case "text/xml+oembed":
			if xmlHref == "" {
				xmlHref = href
			}
		}
	}
	href := jsonHref
	if href == "" {
		href = xmlHref
	}
	if href == "" {
		return "", errors.New("oEmbed discovery: ссылка не найдена")
	}
	resolved, err := base.Parse(href)
	if err != nil {
		return "", err
	}
	if resolved.Scheme != "http" && resolved.Scheme != "https" || resolved.Host == "" {
		return "", errors.New("oEmbed discovery: некорректная ссылка")
	}
	return resolved.String(), nil
}

func applyOEmbed(entry *Entry, meta *oEmbedMeta, endpoint string) {
	if meta == nil {
		return
	}
	if entry.Title == "" && meta.Title != "" {
		entry.Title = meta.Title
	}
	if entry.ThumbnailURL == "" && isHTTPURL(meta.ThumbnailURL) {
		entry.ThumbnailURL = meta.ThumbnailURL
	}
	if entry.AuthorName == "" && meta.AuthorName != "" {
		entry.AuthorName = meta.AuthorName
	}
	if entry.AuthorURL == "" && isHTTPURL(meta.AuthorURL) {
		entry.AuthorURL = meta.AuthorURL
	}
	if entry.ProviderName == "" && meta.ProviderName != "" {
		entry.ProviderName = meta.ProviderName
	}
	if entry.OEmbedURL == "" && isHTTPURL(endpoint) {
		entry.OEmbedURL = endpoint
	}
}

func readLimitedBody(r io.Reader, maxBytes int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("ответ больше %d байт", maxBytes)
	}
	return body, nil
}

func isHTTPURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	return (scheme == "http" || scheme == "https") && parsed.Host != ""
}

func hasRelToken(rel, want string) bool {
	for _, token := range strings.Fields(rel) {
		if strings.EqualFold(token, want) {
			return true
		}
	}
	return false
}

func validOEmbedTemplate(template string) bool {
	template = strings.TrimSpace(template)
	if template == "" || manifest.IsPlaceholder(template) || !strings.Contains(template, "{url}") {
		return false
	}
	return isHTTPURL(strings.ReplaceAll(template, "{url}", "x"))
}
