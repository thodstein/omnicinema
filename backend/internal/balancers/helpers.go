package balancers

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

var qualityDigitsRe = regexp.MustCompile(`(?i)(2160|1440|1080|720|480|360)`)

// normalizeQuality maps arbitrary provider labels (1080, 1080p, BDRip, 4K)
// into the StreamOption.quality enum from openapi.yaml.
func normalizeQuality(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if match := qualityDigitsRe.FindStringSubmatch(value); len(match) == 2 {
		digits, _ := strconv.Atoi(match[1])
		switch {
		case digits >= 2160:
			return "4K"
		case digits >= 1440:
			return "1080p"
		case digits >= 1080:
			return "1080p"
		case digits >= 720:
			return "720p"
		default:
			return "SD"
		}
	}
	if strings.Contains(value, "4k") || strings.Contains(value, "uhd") || strings.Contains(value, "2160") {
		return "4K"
	}
	if strings.Contains(value, "1080") || strings.Contains(value, "fhd") || strings.Contains(value, "fullhd") {
		return "1080p"
	}
	if strings.Contains(value, "720") || strings.Contains(value, "hd") {
		return "720p"
	}
	if value == "" {
		return "Auto"
	}
	if strings.Contains(value, "bdrip") || strings.Contains(value, "web") || strings.Contains(value, "hdtv") {
		return "1080p"
	}
	return "SD"
}

func qualityFromURL(raw string) string {
	return normalizeQuality(raw)
}

func isPlayableURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	return strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")
}

func sourceTypeForURL(raw string) string {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, ".m3u8") || strings.Contains(lower, ":hls:"):
		return "hls"
	case strings.Contains(lower, ".mpd"):
		return "dash"
	default:
		return "mp4"
	}
}

func option(provider, sourceID, title, quality, playURL string, voice string, hasRUSubs bool) (streams.StreamOption, bool) {
	playURL = strings.TrimSpace(playURL)
	if !isPlayableURL(playURL) {
		return streams.StreamOption{}, false
	}
	opt := streams.StreamOption{
		SourceID:     sourceID,
		ProviderName: provider,
		SourceType:   sourceTypeForURL(playURL),
		Title:        strings.TrimSpace(title),
		Quality:      normalizeQuality(quality),
		PlayURL:      playURL,
		HasRUSubs:    hasRUSubs,
	}
	if opt.Title == "" {
		opt.Title = provider
	}
	if strings.TrimSpace(voice) != "" {
		studio := strings.TrimSpace(voice)
		opt.VoiceStudio = &studio
	}
	return opt, true
}

// normalizeTitle lowercases and collapses whitespace/punctuation for matching.
func normalizeTitle(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	space := false
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r >= 'а' && r <= 'я', r == 'ё':
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			if r == ' ' || r == '-' || r == '_' || r == ':' || r == '.' || r == ',' {
				space = true
			}
		}
	}
	return b.String()
}

func titlesMatch(candidate string, wanted ...string) bool {
	norm := normalizeTitle(candidate)
	if norm == "" {
		return false
	}
	candidates := []string{norm}
	for _, part := range strings.FieldsFunc(candidate, func(r rune) bool { return r == '/' || r == '|' }) {
		if normalized := normalizeTitle(part); normalized != "" && normalized != norm {
			candidates = append(candidates, normalized)
		}
	}
	for _, want := range wanted {
		w := normalizeTitle(want)
		if w == "" {
			continue
		}
		for _, actual := range candidates {
			if actual == w {
				return true
			}
		}
	}
	return false
}

// categoryAllows reports whether a resolve request category is one of the
// adapter's supported video categories (empty/all matches everything).
func categoryAllows(req streams.ResolveRequest, allowed ...string) bool {
	category := strings.ToLower(strings.TrimSpace(req.Category))
	if category == "" || category == "all" {
		return true
	}
	for _, candidate := range allowed {
		if category == candidate {
			return true
		}
	}
	return false
}

func normalizeCategories(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		category := strings.ToLower(strings.TrimSpace(value))
		if category == "" || seen[category] {
			continue
		}
		seen[category] = true
		out = append(out, category)
	}
	return out
}

// validateEmbedURL validates an upstream-controlled embed URL. It must be
// http(s) without userinfo and (unless the adapter base URL itself is local,
// e.g. a test/local deployment) must not target loopback/private/link-local
// addresses or local service names, preventing SSRF into the user's network.
func validateEmbedURL(rawURL, baseURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return "", errors.New("некорректная embed-ссылка")
	}
	host := normalizeTargetHost(parsed.Hostname())
	if host == "" {
		return "", errors.New("некорректная embed-ссылка")
	}
	if isPrivateTargetHost(host) && !isLocalBaseURL(baseURL) {
		return "", fmt.Errorf("embed-ссылка указывает на локальный или приватный адрес %q", host)
	}
	return parsed.String(), nil
}

// newRedirectValidatingClient returns a shallow copy of base whose redirect
// policy validates every hop with validateEmbedURL. This prevents upstream
// URLs from redirecting requests (including credentialed POSTs) into private
// or loopback networks.
func newRedirectValidatingClient(base *http.Client, baseURL string) *http.Client {
	if base == nil {
		base = &http.Client{}
	}
	clone := *base
	previous := base.CheckRedirect
	clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("слишком много редиректов")
		}
		if req.URL == nil {
			return errors.New("некорректный редирект")
		}
		if _, err := validateEmbedURL(req.URL.String(), baseURL); err != nil {
			return err
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &clone
}

func isLocalBaseURL(baseURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	host := normalizeTargetHost(parsed.Hostname())
	if ip := net.ParseIP(host); ip != nil {
		return !isPublicIP(ip)
	}
	return isPrivateTargetHost(host)
}

// normalizeTargetHost lowercases a hostname and strips a trailing DNS root dot
// (e.g. "localhost." / "host.docker.internal."), so SSRF checks cannot be
// bypassed with a fully-qualified trailing dot.
func normalizeTargetHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.Trim(host, "[]")
	return strings.TrimSuffix(host, ".")
}

func isPrivateTargetHost(host string) bool {
	host = normalizeTargetHost(host)
	if ip := net.ParseIP(host); ip != nil {
		return !isPublicIP(ip)
	}
	if host == "localhost" || host == "host.docker.internal" {
		return true
	}
	for _, suffix := range []string{
		".localhost", ".local", ".lan", ".internal", ".home.arpa", ".localdomain",
	} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	// Single-label names are local service/Docker names.
	return !strings.Contains(host, ".")
}

func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		a, b := v4[0], v4[1]
		switch {
		case a == 0, a == 10, a == 127, a >= 224:
			return false
		case a == 100 && b >= 64 && b <= 127:
			return false
		case a == 169 && b == 254:
			return false
		case a == 172 && b >= 16 && b <= 31:
			return false
		case a == 192 && b == 168:
			return false
		case a == 192 && (b == 0 || b == 0x88):
			return false
		case a == 198 && (b == 18 || b == 19):
			return false
		case a == 198 && b == 51:
			return false
		case a == 203 && b == 0:
			return false
		}
		return true
	}
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
}

func uniqueNonEmpty(values ...string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		key := strings.ToLower(trimmed)
		if trimmed == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

func joinURL(base, ref string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	if strings.HasPrefix(ref, "//") {
		scheme := "https"
		if strings.HasPrefix(base, "http://") {
			scheme = "http"
		}
		return scheme + ":" + ref
	}
	if strings.HasPrefix(ref, "/") {
		return base + ref
	}
	baseURL, err := url.Parse(base + "/")
	if err != nil {
		return base + "/" + ref
	}
	rel, err := url.Parse(ref)
	if err != nil {
		return base + "/" + ref
	}
	return baseURL.ResolveReference(rel).String()
}

func withQueryParam(rawURL, key, value string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	query := parsed.Query()
	query.Set(key, value)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func decodeVariants(raw string) []string {
	raw = strings.TrimSpace(raw)
	out := []string{raw}
	replacer := strings.NewReplacer(`\u0026`, "&", `\u003d`, "=", `\/`, "/", `\"`, `"`)
	if decoded := replacer.Replace(raw); decoded != raw {
		out = append(out, decoded)
	}
	return out
}
