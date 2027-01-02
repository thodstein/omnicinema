package balancers

import (
	"context"
	"errors"
	"fmt"
	"html"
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
	if strings.Contains(value, "1080") || strings.Contains(value, "fhd") || strings.Contains(value, "fullhd") ||
		strings.HasPrefix(value, "2k") {
		// "2K" (1440p) quality labels (Rezka premium tiers) map to the closest
		// explicit bucket until 4K.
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

// qualityRank orders the quality enum from best to worst for stream sorting.
func qualityRank(quality string) int {
	switch quality {
	case "4K":
		return 4
	case "1080p":
		return 3
	case "720p":
		return 2
	case "SD":
		return 1
	default:
		return 0
	}
}

var (
	reTitleBrackets = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]`)
	reTitleExt      = regexp.MustCompile(`(?i)\.(?:mp4|mkv|webm|avi|mov|m4v)\s*$`)
	reTitleYear     = regexp.MustCompile(`(?:19|20)\d{2}`)
)

// stripTitleDecorations removes parenthetical/bracketed year, quality and
// edition markers plus trailing video extensions, collapsing whitespace.
func stripTitleDecorations(raw string) string {
	clean := html.UnescapeString(strings.TrimSpace(raw))
	clean = reTitleBrackets.ReplaceAllString(clean, " ")
	clean = reTitleExt.ReplaceAllString(clean, " ")
	return strings.Join(strings.Fields(clean), " ")
}

// extractTitleYears collects plausible four-digit years from a title,
// ignoring digits embedded in longer numbers.
func extractTitleYears(raw string) []int {
	locs := reTitleYear.FindAllStringIndex(raw, -1)
	var years []int
	seen := map[int]bool{}
	for _, loc := range locs {
		if loc[0] > 0 && raw[loc[0]-1] >= '0' && raw[loc[0]-1] <= '9' {
			continue
		}
		if loc[1] < len(raw) && raw[loc[1]] >= '0' && raw[loc[1]] <= '9' {
			continue
		}
		year, err := strconv.Atoi(raw[loc[0]:loc[1]])
		if err != nil || year < 1900 || year > 2100 || seen[year] {
			continue
		}
		seen[year] = true
		years = append(years, year)
	}
	return years
}

// titleMatchesRequest accepts exact normalized title matches (including
// "Title | Original" / "Title / Original" variants). A prefix match such as
// "Дюна 1984 фантастика" is accepted only when the request carries a matching
// year, so unrelated bands/albums with the same short name never match.
func titleMatchesRequest(rawTitle string, req streams.ResolveRequest) bool {
	wanted := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if len(wanted) == 0 {
		return false
	}
	cleaned := stripTitleDecorations(rawTitle)
	parts := strings.FieldsFunc(cleaned, func(r rune) bool { return r == '|' || r == '/' })
	years := extractTitleYears(rawTitle)
	for _, part := range parts {
		norm := normalizeTitle(part)
		if norm == "" {
			continue
		}
		for _, want := range wanted {
			normalizedWant := normalizeTitle(want)
			if normalizedWant == "" {
				continue
			}
			if norm == normalizedWant {
				return true
			}
			if strings.HasPrefix(norm, normalizedWant+" ") && req.Year > 0 && len(years) > 0 {
				for _, year := range years {
					if absInt(year-req.Year) <= 1 {
						return true
					}
				}
			}
		}
	}
	return false
}

// seriesTitleMatches requires the requested title prefix plus explicit season
// and episode markers (e.g. "1 сезон 1 серия", "сезон 1", "s01e01").
func seriesTitleMatches(rawTitle string, req streams.ResolveRequest, season, episode int) bool {
	wanted := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if len(wanted) == 0 || season <= 0 || episode <= 0 {
		return false
	}
	normalized := normalizeTitle(rawTitle)
	if normalized == "" {
		return false
	}
	prefix := false
	for _, want := range wanted {
		normalizedWant := normalizeTitle(want)
		if normalizedWant != "" && (normalized == normalizedWant || strings.HasPrefix(normalized, normalizedWant+" ")) {
			prefix = true
			break
		}
	}
	if !prefix {
		return false
	}
	// Compact SxxExx / NxN markers: "s01e01", "s1e1", "1x01" (leading zeros allowed).
	if match := reSeriesSExE.FindStringSubmatch(normalized); len(match) == 3 {
		if atoiSafe(match[1]) == season && atoiSafe(match[2]) == episode {
			return true
		}
	}
	if match := reSeriesNxN.FindStringSubmatch(normalized); len(match) == 3 {
		if atoiSafe(match[1]) == season && atoiSafe(match[2]) == episode {
			return true
		}
	}
	return matchSeriesWord(reSeriesSeasonWord, normalized, season) &&
		matchSeriesWord(reSeriesEpisodeWord, normalized, episode)
}

var (
	// normalizeTitle turns punctuation into spaces, so S01E01 stays "s01e01"
	// while "Show - S01E02" becomes "show s01e02".
	reSeriesSExE        = regexp.MustCompile(`(?:^|\s)s0*(\d+)\s*e0*(\d+)(?:\s|$)`)
	reSeriesNxN         = regexp.MustCompile(`(?:^|\s)0*(\d+)\s*x\s*0*(\d+)(?:\s|$)`)
	reSeriesSeasonWord  = regexp.MustCompile(`(?:^|\s)(?:сезон\s*0*(\d+)|0*(\d+)\s*й?\s*сезон)(?:\s|$)`)
	reSeriesEpisodeWord = regexp.MustCompile(`(?:^|\s)(?:серия\s*0*(\d+)|0*(\d+)\s*я?\s*серия)(?:\s|$)`)
)

func matchSeriesWord(re *regexp.Regexp, normalized string, want int) bool {
	match := re.FindStringSubmatch(normalized)
	if len(match) != 3 {
		return false
	}
	value := match[1]
	if value == "" {
		value = match[2]
	}
	return atoiSafe(value) == want
}

func atoiSafe(raw string) int {
	value, err := strconv.Atoi(raw)
	if err != nil {
		return -1
	}
	return value
}

type candidateResolveResult struct {
	options []streams.StreamOption
	err     error
}

// resolveCandidatesConcurrently resolves candidate items in parallel and
// returns as soon as the first candidate yields a non-empty option list,
// cancelling the remaining work (instead of waiting for every candidate until
// the global resolve timeout). When no candidate yields options, all errors
// are returned in candidate order.
func resolveCandidatesConcurrently[T any](
	ctx context.Context,
	candidates []T,
	resolve func(context.Context, T) ([]streams.StreamOption, error),
) ([]streams.StreamOption, []error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	childCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make([]candidateResolveResult, len(candidates))
	done := make(chan int, len(candidates))
	for i := range candidates {
		i := i
		go func() {
			options, err := resolve(childCtx, candidates[i])
			results[i] = candidateResolveResult{options: options, err: err}
			done <- i
		}()
	}
	for finished := 0; finished < len(candidates); finished++ {
		i := <-done
		if len(results[i].options) > 0 {
			cancel()
			return results[i].options, nil
		}
	}
	var errs []error
	for i := range results {
		if results[i].err != nil {
			errs = append(errs, results[i].err)
		}
	}
	return nil, errs
}

// dedupeCandidateOptions keeps the first option per PlayURL, up to limit
// entries when limit > 0.
func dedupeCandidateOptions(options []streams.StreamOption, limit int) []streams.StreamOption {
	seen := make(map[string]bool, len(options))
	out := make([]streams.StreamOption, 0, len(options))
	for _, opt := range options {
		key := strings.ToLower(strings.TrimSpace(opt.PlayURL))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, opt)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}
