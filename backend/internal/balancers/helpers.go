package balancers

import (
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
