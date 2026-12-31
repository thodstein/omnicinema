package balancers

import (
	"bytes"
	"context"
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

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	okruProviderName     = "okru"
	okruBrowserUA        = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	okruMaxResponseBytes = 8 << 20
	okruMaxCandidates    = 3
	okruMaxOptions       = 10
	okruMinMovieSeconds  = 240
)

var (
	reOKRuVideoID     = regexp.MustCompile(`^\d{1,20}$`)
	reOKRuCardStart   = regexp.MustCompile(`class="video-card js-movie-card[^"]*"`)
	reOKRuCardID      = regexp.MustCompile(`\bdata-id="(\d+)"`)
	reOKRuCardName    = regexp.MustCompile(`(?s)class="video_search_result_name"\s+title="([^"]*)"`)
	reOKRuCardDur     = regexp.MustCompile(`class="video-card_duration">([0-9:]+)<`)
	reOKRuDataOptions = regexp.MustCompile(`(?s)data-options="([^"]+)"`)
	reOKRuTitleTags   = regexp.MustCompile(`(?i)\b(?:смотреть\s+онлайн|онлайн|бесплатно|в\s+хорошем\s+качестве|full\s*hd|hd|1080p|720p|480p|360p|4k|uhd|hdr)\b`)
	reOKRuFormAction  = regexp.MustCompile(`(?s)<form[^>]*action="([^"]+)"`)
	reOKRuSearchProps = regexp.MustCompile(`(?s)<video-search-result[^>]*\bdata-props="([^"]*)"`)
	reOKRuLinkID      = regexp.MustCompile(`/video/(\d+)`)
	reOKRuSourcePath  = regexp.MustCompile(`^/video(?:embed)?/(\d+)/?$`)
	reOKRuExternalTag = regexp.MustCompile(`(?i)youtube|vk|rutube|dailymotion|vimeo|external|embed|live`)
)

const okruVKIDMarker = "anonymVKIDAutologin"

// okruBadTitleMarkers identifies clips/trailers/reviews rather than a full
// movie or series episode; OK.ru search also matches music bands and albums
// for ambiguous titles, so only exact title/year matches are accepted.
var okruBadTitleMarkers = []string{
	"трейлер", "trailer", "обзор", "реакц", "разбор", "прохожд", "летсплей",
	"сборник", "нарезк", "лучшие моменты", "аудиокниг", "аудиокнига", "караоке",
}

// OKRu is a key-free balancer adapter for OK.ru video search and playback.
// Search results are parsed from the anonymous video search page; playable
// HLS/MP4 URLs are extracted from the video page player metadata
// (flashvars.metadata, with metadataUrl fallback), verified live (2026-12).
type OKRu struct {
	id         string
	baseURL    string
	http       *http.Client
	categories []string
}

// NewOKRu creates an OK.ru balancer adapter. baseURL comes from the manifest
// (https://ok.ru in production).
func NewOKRu(baseURL, id string, httpClient *http.Client) *OKRu {
	if strings.TrimSpace(id) == "" {
		id = "okru_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	client := newRedirectValidatingClient(httpClient, base)
	if client.Jar == nil {
		if jar, err := cookiejar.New(nil); err == nil {
			client.Jar = jar
		}
	}
	return &OKRu{
		id:      id,
		baseURL: base,
		http:    client,
	}
}

// ID implements streams.Balancer.
func (o *OKRu) ID() string { return o.id }

// SetCategories applies the declarative categories from the manifest.
func (o *OKRu) SetCategories(categories []string) {
	o.categories = normalizeCategories(categories)
}

// AppliesTo restricts OK.ru to its manifest categories and rejects Kids
// profile requests entirely (user-uploaded content is not age-verified).
func (o *OKRu) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if len(o.categories) > 0 {
		return categoryAllows(req, o.categories...)
	}
	return categoryAllows(req, "movies", "series", "concerts", "clips")
}

// Search implements streams.Balancer.
func (o *OKRu) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return o.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type okruSearchCard struct {
	ID       string
	Title    string
	Duration int
}

// SearchRequest implements streams.RequestBalancer.
func (o *OKRu) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if o.baseURL == "" {
		return nil, errors.New("okru: base_url не задан в манифесте")
	}
	queries := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if id := okruExactID(req); id != "" {
		options, err := o.resolveCandidate(ctx, okruSearchCard{ID: id, Title: firstNonEmpty(req.Title, req.OriginalTitle)}, req)
		if len(options) > 0 {
			return options, nil
		}
		if len(queries) == 0 {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("okru: %w", streams.ErrNoMatch)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if len(queries) == 0 {
		return nil, errors.New("okru: пустой запрос")
	}
	var (
		lastErr    error
		anySuccess bool
		candidates []okruSearchCard
	)
	for _, query := range queries {
		cards, err := o.search(ctx, query)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		anySuccess = true
		filtered := filterOKRuCards(cards, req)
		if len(filtered) > 0 {
			candidates = filtered
			break
		}
	}
	if len(candidates) == 0 {
		if lastErr != nil && !anySuccess {
			return nil, lastErr
		}
		return nil, fmt.Errorf("okru: %w", streams.ErrNoMatch)
	}
	if len(candidates) > okruMaxCandidates {
		candidates = candidates[:okruMaxCandidates]
	}
	options, err := o.resolveCandidates(ctx, candidates, req)
	if len(options) > 0 {
		return options, nil
	}
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("okru: %w", streams.ErrNoMatch)
}

func okruExactID(req streams.ResolveRequest) string {
	mediaID := strings.TrimSpace(req.MediaID)
	if strings.HasPrefix(strings.ToLower(mediaID), "okru:") {
		id := strings.TrimSpace(mediaID[len("okru:"):])
		if reOKRuVideoID.MatchString(id) {
			return id
		}
		return ""
	}
	sourceURL := strings.TrimSpace(req.SourceURL)
	if sourceURL == "" {
		return ""
	}
	parsed, err := url.Parse(sourceURL)
	if err != nil || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")
	if host != "ok.ru" {
		return ""
	}
	if match := reOKRuSourcePath.FindStringSubmatch(parsed.Path); len(match) == 2 && reOKRuVideoID.MatchString(match[1]) {
		return match[1]
	}
	return ""
}

func (o *OKRu) search(ctx context.Context, query string) ([]okruSearchCard, error) {
	endpoint := o.baseURL + "/video/search?" + url.Values{"st.v.sq": {query}}.Encode()
	page, err := o.getPage(ctx, endpoint, o.baseURL+"/")
	if err != nil {
		return nil, fmt.Errorf("okru: поиск: %w", err)
	}
	return parseOKRuSearchCards(page), nil
}

// getPage fetches an OK.ru HTML page through the redirect-validating client.
// OK.ru intermittently answers anonymous requests with a small VK ID
// auto-login stub (JS auto-submits a form to establish the anonymous session);
// the adapter submits that form and retries so parsing never sees the stub.
func (o *OKRu) getPage(ctx context.Context, pageURL, referer string) (string, error) {
	for attempt := 0; attempt < 3; attempt++ {
		page, err := o.getPageOnce(ctx, pageURL, referer)
		if err != nil {
			return "", err
		}
		if !isOKRuVKIDInterstitial(page) {
			return page, nil
		}
		if attempt == 2 {
			return "", errors.New("VK ID-заглушка страницы")
		}
		_ = o.submitOKRuVKIDAutologin(ctx, page, pageURL)
	}
	return "", errors.New("VK ID-заглушка страницы")
}

func (o *OKRu) getPageOnce(ctx context.Context, pageURL, referer string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", errors.New("некорректный запрос страницы")
	}
	req.Header.Set("User-Agent", okruBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")
	if strings.TrimSpace(referer) != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := o.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("страница недоступна: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, okruMaxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("чтение страницы: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("страница HTTP %d", resp.StatusCode)
	}
	return string(body), nil
}

func isOKRuVKIDInterstitial(page string) bool {
	return strings.Contains(page, okruVKIDMarker) || strings.Contains(page, "AnonymVKIDAutologin")
}

func (o *OKRu) submitOKRuVKIDAutologin(ctx context.Context, page, pageURL string) error {
	action := ""
	if match := reOKRuFormAction.FindStringSubmatch(page); len(match) == 2 {
		action = strings.TrimSpace(html.UnescapeString(match[1]))
	}
	if action == "" {
		return errors.New("не найдена форма VK ID")
	}
	actionURL, err := validateEmbedURL(joinURL(o.baseURL, action), o.baseURL)
	if err != nil {
		return err
	}
	params := map[string]any{}
	const marker = "let params ="
	if idx := strings.Index(page, marker); idx >= 0 {
		rest := page[idx+len(marker):]
		decoder := json.NewDecoder(strings.NewReader(rest))
		if err := decoder.Decode(&params); err != nil {
			// A malformed params object is not fatal: retry the GET anyway.
			params = nil
		}
	}
	form := url.Values{}
	for key, value := range params {
		switch typed := value.(type) {
		case string:
			form.Set(key, typed)
		case nil:
		default:
			encoded, marshalErr := json.Marshal(typed)
			if marshalErr == nil {
				form.Set(key, strings.Trim(string(encoded), `"`))
			}
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, actionURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", okruBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", pageURL)
	req.Header.Set("Origin", o.baseURL)
	resp, err := o.http.Do(req)
	if err != nil {
		return fmt.Errorf("VK ID autologin: %w", safeNetworkError(err))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("VK ID autologin HTTP %d", resp.StatusCode)
	}
	return nil
}

type okruFlexString string

func (v *okruFlexString) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*v = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*v = okruFlexString(s)
		return nil
	}
	*v = okruFlexString(strings.Trim(trimmed, `"`))
	return nil
}

type okruFlexNumber float64

func (v *okruFlexNumber) UnmarshalJSON(data []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if raw == "" || raw == "null" {
		*v = 0
		return nil
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		*v = 0
		return nil
	}
	*v = okruFlexNumber(n)
	return nil
}

type okruSearchProps struct {
	Videos struct {
		List []struct {
			Name          string `json:"name"`
			OpenMovieLink string `json:"openMovieLink"`
			Movie         struct {
				ID       okruFlexString `json:"id"`
				Provider okruFlexString `json:"provider"`
				Title    string         `json:"title"`
				Duration okruFlexNumber `json:"duration"`
			} `json:"movie"`
		} `json:"list"`
	} `json:"videos"`
}

// parseOKRuSearchProps reads the server-rendered <video-search-result>
// data-props JSON. OK.ru alternates between two anonymous layouts: one embeds
// hydrated HTML cards, the other only this JSON payload; parsing the JSON
// first makes both variants yield the full result list.
func parseOKRuSearchProps(page string) []okruSearchCard {
	match := reOKRuSearchProps.FindStringSubmatch(page)
	if len(match) < 2 {
		return nil
	}
	decoded := html.UnescapeString(match[1])
	var props okruSearchProps
	if err := json.Unmarshal([]byte(decoded), &props); err != nil {
		return nil
	}
	cards := make([]okruSearchCard, 0, len(props.Videos.List))
	seen := map[string]bool{}
	for _, item := range props.Videos.List {
		id := strings.TrimSpace(string(item.Movie.ID))
		if id == "" {
			if linkMatch := reOKRuLinkID.FindStringSubmatch(item.OpenMovieLink); len(linkMatch) == 2 {
				id = linkMatch[1]
			}
		}
		if !reOKRuVideoID.MatchString(id) || seen[id] {
			continue
		}
		provider := strings.TrimSpace(string(item.Movie.Provider))
		if provider != "" && reOKRuExternalTag.MatchString(provider) {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(firstNonEmpty(item.Movie.Title, item.Name)))
		if title == "" {
			continue
		}
		duration := int(float64(item.Movie.Duration) / 1000)
		seen[id] = true
		cards = append(cards, okruSearchCard{ID: id, Title: title, Duration: duration})
	}
	return cards
}

func parseOKRuSearchCards(page string) []okruSearchCard {
	if cards := parseOKRuSearchProps(page); len(cards) > 0 {
		return cards
	}
	return parseOKRuRenderedCards(page)
}

func parseOKRuRenderedCards(page string) []okruSearchCard {
	starts := reOKRuCardStart.FindAllStringIndex(page, -1)
	if len(starts) == 0 {
		return nil
	}
	cards := make([]okruSearchCard, 0, len(starts))
	for i, pos := range starts {
		end := len(page)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		block := page[pos[0]:end]
		idMatch := reOKRuCardID.FindStringSubmatch(block)
		nameMatch := reOKRuCardName.FindStringSubmatch(block)
		if len(idMatch) < 2 || len(nameMatch) < 2 {
			continue
		}
		id := strings.TrimSpace(idMatch[1])
		if !reOKRuVideoID.MatchString(id) {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(nameMatch[1]))
		if title == "" {
			continue
		}
		duration := 0
		if durMatch := reOKRuCardDur.FindStringSubmatch(block); len(durMatch) == 2 {
			duration = parseOKRuDuration(durMatch[1])
		}
		cards = append(cards, okruSearchCard{ID: id, Title: title, Duration: duration})
	}
	return cards
}

func parseOKRuDuration(raw string) int {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) == 0 {
		return 0
	}
	total := 0
	for _, part := range parts {
		value, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || value < 0 {
			return 0
		}
		total = total*60 + value
	}
	return total
}

func extractOKRuYears(raw string) []int {
	return extractTitleYears(raw)
}

func okruCleanTitle(raw string) string {
	clean := reOKRuTitleTags.ReplaceAllString(stripTitleDecorations(raw), " ")
	return strings.Join(strings.Fields(clean), " ")
}

func okruMovieTitleMatches(rawTitle string, req streams.ResolveRequest) bool {
	return titleMatchesRequest(rawTitle, req)
}

func okruSeriesTitleMatches(rawTitle string, req streams.ResolveRequest, season, episode int) bool {
	return seriesTitleMatches(rawTitle, req, season, episode)
}

func filterOKRuCards(cards []okruSearchCard, req streams.ResolveRequest) []okruSearchCard {
	category := strings.ToLower(strings.TrimSpace(req.Category))
	isSeries := category == "series" || req.Season > 0 || req.Episode > 0
	minDuration := 0
	if category == "movies" || category == "series" {
		minDuration = okruMinMovieSeconds
	}
	seen := map[string]bool{}
	var out []okruSearchCard
	for _, card := range cards {
		if !reOKRuVideoID.MatchString(card.ID) || seen[card.ID] {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(card.Title))
		if title == "" {
			continue
		}
		lowerTitle := strings.ToLower(title)
		bad := false
		for _, marker := range okruBadTitleMarkers {
			if strings.Contains(lowerTitle, marker) {
				bad = true
				break
			}
		}
		if bad {
			continue
		}
		if req.Year > 0 {
			years := extractOKRuYears(title)
			if len(years) > 0 {
				near := false
				for _, year := range years {
					if absInt(year-req.Year) <= 1 {
						near = true
						break
					}
				}
				if !near {
					continue
				}
			}
		}
		if isSeries {
			season := req.Season
			if season <= 0 {
				season = 1
			}
			episode := req.Episode
			if episode <= 0 {
				episode = 1
			}
			if !okruSeriesTitleMatches(title, req, season, episode) {
				continue
			}
		} else if !okruMovieTitleMatches(title, req) {
			continue
		}
		if minDuration > 0 && card.Duration > 0 && card.Duration < minDuration {
			continue
		}
		seen[card.ID] = true
		card.Title = title
		out = append(out, card)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return okruCandidateScore(out[i], req) > okruCandidateScore(out[j], req)
	})
	return out
}

func okruCandidateScore(card okruSearchCard, req streams.ResolveRequest) int {
	score := 10
	cleaned := normalizeTitle(okruCleanTitle(card.Title))
	for _, want := range uniqueNonEmpty(req.Title, req.OriginalTitle) {
		if normalizedWant := normalizeTitle(want); normalizedWant != "" && cleaned == normalizedWant {
			score += 40
			break
		}
	}
	years := extractOKRuYears(card.Title)
	if len(years) > 0 {
		score += 20
	}
	if req.Year > 0 {
		for _, year := range years {
			if year == req.Year {
				score += 100
				break
			}
		}
	}
	if card.Duration >= 600 {
		score += 10
	}
	return score
}

func (o *OKRu) resolveCandidates(ctx context.Context, candidates []okruSearchCard, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	options, errs := resolveCandidatesConcurrently(ctx, candidates, func(candidateCtx context.Context, card okruSearchCard) ([]streams.StreamOption, error) {
		return o.resolveCandidate(candidateCtx, card, req)
	})
	if len(options) > 0 {
		return dedupeCandidateOptions(options, okruMaxOptions*2), nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var errMsgs []string
	for _, err := range errs {
		if err == nil {
			continue
		}
		if len(errMsgs) < 3 {
			errMsgs = append(errMsgs, err.Error())
		}
	}
	if len(errMsgs) > 0 {
		return nil, fmt.Errorf("okru: %s", strings.Join(errMsgs, "; "))
	}
	return nil, nil
}

func (o *OKRu) resolveCandidate(ctx context.Context, card okruSearchCard, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	pageURL, err := validateEmbedURL(o.baseURL+"/video/"+url.PathEscape(card.ID), o.baseURL)
	if err != nil {
		return nil, fmt.Errorf("okru: %w", err)
	}
	page, err := o.fetchVideoPage(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	if strings.Contains(page, "vp_video_stub_txt") || strings.Contains(page, "Access to this video is restricted") {
		return nil, nil
	}
	metadata, err := o.extractMetadata(ctx, page, pageURL)
	if err != nil {
		return nil, err
	}
	if metadata == nil {
		return nil, nil
	}
	return o.buildOptions(metadata, card, req)
}

func (o *OKRu) fetchVideoPage(ctx context.Context, pageURL string) (string, error) {
	page, err := o.getPage(ctx, pageURL, o.baseURL+"/")
	if err != nil {
		return "", fmt.Errorf("okru: страница видео: %w", err)
	}
	return page, nil
}

type okruFlexInt int

func (v *okruFlexInt) UnmarshalJSON(data []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if raw == "" || raw == "null" {
		*v = 0
		return nil
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return fmt.Errorf("okru: некорректное число %q", raw)
	}
	*v = okruFlexInt(int(n))
	return nil
}

type okruPlayerOptions struct {
	Provider         string `json:"provider"`
	IsExternalPlayer bool   `json:"isExternalPlayer"`
	Flashvars        struct {
		Metadata    json.RawMessage `json:"metadata"`
		MetadataURL string          `json:"metadataUrl"`
		Location    string          `json:"location"`
	} `json:"flashvars"`
}

type okruMetadata struct {
	Provider       string `json:"provider"`
	MetadataURL    string `json:"metadataUrl"`
	HLSManifestURL string `json:"hlsManifestUrl"`
	Movie          struct {
		ID     string      `json:"id"`
		Title  string      `json:"title"`
		Width  okruFlexInt `json:"width"`
		Height okruFlexInt `json:"height"`
		IsLive bool        `json:"isLive"`
		Status string      `json:"status"`
		Poster string      `json:"poster"`
	} `json:"movie"`
	Videos []struct {
		Name       string `json:"name"`
		URL        string `json:"url"`
		Disallowed bool   `json:"disallowed"`
	} `json:"videos"`
}

func decodeOKRuMetadata(raw []byte) (*okruMetadata, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, false
	}
	var metadata okruMetadata
	if err := json.Unmarshal(trimmed, &metadata); err != nil {
		var encoded string
		if stringErr := json.Unmarshal(trimmed, &encoded); stringErr != nil || strings.TrimSpace(encoded) == "" {
			return nil, false
		}
		if err := json.Unmarshal([]byte(encoded), &metadata); err != nil {
			return nil, false
		}
	}
	if metadata.Movie.ID == "" && metadata.Movie.Title == "" &&
		len(metadata.Videos) == 0 && metadata.HLSManifestURL == "" && metadata.MetadataURL == "" {
		return nil, false
	}
	return &metadata, true
}

func (o *OKRu) extractMetadata(ctx context.Context, page, pageURL string) (*okruMetadata, error) {
	matches := reOKRuDataOptions.FindAllStringSubmatch(page, -1)
	var lastErr error
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		decoded := html.UnescapeString(match[1])
		var options okruPlayerOptions
		if err := json.Unmarshal([]byte(decoded), &options); err != nil {
			lastErr = err
			continue
		}
		if options.IsExternalPlayer {
			return nil, nil
		}
		metadata, hasInline := decodeOKRuMetadata(options.Flashvars.Metadata)
		if hasInline && (metadata.HLSManifestURL != "" || len(metadata.Videos) > 0) {
			return metadata, nil
		}
		metadataURL := strings.TrimSpace(options.Flashvars.MetadataURL)
		if metadataURL == "" && metadata != nil {
			metadataURL = strings.TrimSpace(metadata.MetadataURL)
		}
		if metadataURL == "" {
			if hasInline {
				return metadata, nil
			}
			continue
		}
		fetched, err := o.fetchMetadataURL(ctx, metadataURL, options.Flashvars.Location, pageURL)
		if err != nil {
			lastErr = err
			continue
		}
		return fetched, nil
	}
	if lastErr != nil {
		return nil, fmt.Errorf("okru: разбор данных плеера: %w", lastErr)
	}
	return nil, nil
}

func (o *OKRu) fetchMetadataURL(ctx context.Context, rawURL, location, referer string) (*okruMetadata, error) {
	candidates := []string{strings.TrimSpace(rawURL)}
	if unescaped, err := url.QueryUnescape(strings.TrimSpace(rawURL)); err == nil && unescaped != strings.TrimSpace(rawURL) {
		candidates = append(candidates, unescaped)
	}
	var validated string
	var lastErr error
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if strings.HasPrefix(candidate, "//") {
			if parsed, err := url.Parse(o.baseURL); err == nil && parsed.Scheme != "" {
				candidate = parsed.Scheme + ":" + candidate
			}
		} else if strings.HasPrefix(candidate, "/") {
			candidate = o.baseURL + candidate
		}
		checked, err := validateEmbedURL(candidate, o.baseURL)
		if err != nil {
			lastErr = err
			continue
		}
		validated = checked
		break
	}
	if validated == "" {
		if lastErr != nil {
			return nil, fmt.Errorf("okru: %w", lastErr)
		}
		return nil, errors.New("okru: некорректный metadataUrl")
	}
	var body io.Reader
	form := ""
	if trimmedLocation := strings.TrimSpace(location); trimmedLocation != "" {
		form = url.Values{"st.location": {trimmedLocation}}.Encode()
		body = strings.NewReader(form)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, validated, body)
	if err != nil {
		return nil, errors.New("okru: некорректный запрос metadataUrl")
	}
	if form != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	}
	req.Header.Set("User-Agent", okruBrowserUA)
	req.Header.Set("Referer", referer)
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := o.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("okru: metadataUrl недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, okruMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("okru: чтение metadataUrl: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("okru: metadataUrl HTTP %d", resp.StatusCode)
	}
	if metadata, ok := decodeOKRuMetadata(payload); ok {
		return metadata, nil
	}
	var wrapper struct {
		Metadata json.RawMessage `json:"metadata"`
	}
	if json.Unmarshal(payload, &wrapper) == nil {
		if metadata, ok := decodeOKRuMetadata(wrapper.Metadata); ok {
			return metadata, nil
		}
	}
	return nil, errors.New("okru: некорректный ответ metadataUrl")
}

func (o *OKRu) buildOptions(metadata *okruMetadata, card okruSearchCard, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if metadata == nil {
		return nil, nil
	}
	movie := metadata.Movie
	if movie.IsLive {
		return nil, nil
	}
	if status := strings.TrimSpace(movie.Status); status != "" && !strings.EqualFold(status, "OK") {
		return nil, nil
	}
	title := strings.TrimSpace(html.UnescapeString(firstNonEmpty(movie.Title, card.Title, req.Title, req.OriginalTitle)))
	if title == "" {
		title = req.Title
	}
	if req.Season > 0 && req.Episode > 0 {
		title = fmt.Sprintf("%s — сезон %d, серия %d", title, req.Season, req.Episode)
	}
	headers := map[string]string{
		"Referer":    o.baseURL + "/",
		"User-Agent": okruBrowserUA,
		"Accept":     "*/*",
	}
	hlsQuality := "Auto"
	if height := int(movie.Height); height > 0 {
		hlsQuality = normalizeQuality(strconv.Itoa(height) + "p")
	}
	seen := map[string]bool{}
	var options []streams.StreamOption
	if rawHLS := strings.TrimSpace(metadata.HLSManifestURL); rawHLS != "" {
		if validated, err := validateEmbedURL(rawHLS, o.baseURL); err == nil {
			sourceID := fmt.Sprintf("%s:%s:hls", o.id, card.ID)
			if opt, ok := option(okruProviderName, sourceID, title, hlsQuality, validated, "", false); ok {
				opt.SourceType = "hls"
				opt.Headers = copyStreamHeaders(headers)
				options = append(options, opt)
				seen[validated] = true
			}
		}
	}
	type okruMP4Entry struct {
		name    string
		url     string
		quality string
		rank    int
	}
	var entries []okruMP4Entry
	for _, video := range metadata.Videos {
		if video.Disallowed {
			continue
		}
		raw := strings.TrimSpace(video.URL)
		if raw == "" {
			continue
		}
		validated, err := validateEmbedURL(raw, o.baseURL)
		if err != nil {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(video.Name))
		if name == "" {
			name = "mp4"
		}
		quality := okruVideoQuality(name, int(movie.Height))
		entries = append(entries, okruMP4Entry{
			name:    name,
			url:     validated,
			quality: quality,
			rank:    qualityRank(quality),
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].rank != entries[j].rank {
			return entries[i].rank > entries[j].rank
		}
		return entries[i].name < entries[j].name
	})
	for _, entry := range entries {
		if seen[entry.url] {
			continue
		}
		sourceID := fmt.Sprintf("%s:%s:%s", o.id, card.ID, entry.name)
		opt, ok := option(okruProviderName, sourceID, title, entry.quality, entry.url, "", false)
		if !ok {
			continue
		}
		opt.Headers = copyStreamHeaders(headers)
		seen[entry.url] = true
		options = append(options, opt)
		if len(options) >= okruMaxOptions {
			break
		}
	}
	if len(options) == 0 {
		return nil, nil
	}
	return options, nil
}

func okruVideoQuality(name string, movieHeight int) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "mobile", "lowest", "low", "sd":
		return "SD"
	case "hd":
		return "720p"
	case "full":
		return "1080p"
	case "quad", "ultra", "4k":
		return "4K"
	default:
		if movieHeight > 0 {
			return normalizeQuality(strconv.Itoa(movieHeight) + "p")
		}
		return "Auto"
	}
}

func copyStreamHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	copied := make(map[string]string, len(headers))
	for key, value := range headers {
		copied[key] = value
	}
	return copied
}
