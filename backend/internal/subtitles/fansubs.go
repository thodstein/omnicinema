// Адаптировано из LavX/bazarr-provider-catalog (providers/fansubs/provider.py,
// MIT): HTML-поиск fansubs.ru (CP1251, POST /search.php), карточка base.php?id=
// с формами сдачи субтитров, POST /base.php srt=<id> и выбор серии из пака.
package subtitles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/charmap"
)

const (
	fansubsDefaultID        = "fansubs"
	fansubsDefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	fansubsMaxMediaPerQuery = 6
	fansubsMaxResults       = 40
	fansubsDefaultMaxBody   = 8 << 20
)

// FansubsOptions configures the fansubs.ru provider (Russian anime subtitles,
// reachable from RU IPs; base_url is provided by the manifest).
type FansubsOptions struct {
	ID              string
	BaseURL         string
	HTTPClient      *http.Client
	AllowPrivate    bool
	MaxBodyBytes    int64
	MaxExtractBytes int64
	UserAgent       string
	RetryDelay      time.Duration
}

// FansubsProvider scrapes fansubs.ru search/detail pages and downloads subtitle
// archives through the site's POST form.
type FansubsProvider struct {
	id              string
	baseURL         string
	httpClient      *http.Client
	allowPrivate    bool
	maxBodyBytes    int64
	maxExtractBytes int64
	userAgent       string
	retryDelay      time.Duration
}

var _ Provider = (*FansubsProvider)(nil)
var _ CandidateDownloader = (*FansubsProvider)(nil)

type fansubsSubtitle struct {
	ID      string
	Title   string
	Format  string
	Date    string
	Author  string
	MediaID string
}

var (
	fansubsAnchorRe     = regexp.MustCompile(`(?is)<a\b([^>]*)>(.*?)</a>`)
	fansubsIDHrefRe     = regexp.MustCompile(`(?i)^(?:(?:https?://[^/]+)?/)?base\.php\?id=(\d+)$`)
	fansubsSmallRe      = regexp.MustCompile(`(?is)<small\b[^>]*>.*?</small>`)
	fansubsTitleRe      = regexp.MustCompile(`(?is)<title>(.*?)</title>`)
	fansubsFormRe       = regexp.MustCompile(`(?is)<form\b([^>]*)>(.*?)</form>`)
	fansubsInputRe      = regexp.MustCompile(`(?is)<input\b([^>]*)>`)
	fansubsTDRe         = regexp.MustCompile(`(?is)<td\b[^>]*>(.*?)</td>`)
	fansubsAuthorLinkRe = regexp.MustCompile(`(?is)<a\b[^>]*href=['"]?base\.php\?au=\d+['"]?[^>]*>\s*<b>(.*?)</b>`)
	fansubsBoldRe       = regexp.MustCompile(`(?is)<b>(.*?)</b>`)
	fansubsYearRe       = regexp.MustCompile(`\((\d{4})\)`)
	fansubsSeasonRe     = regexp.MustCompile(`(?i)(?:season|сезон|сез\.?|s)\s*0*(\d{1,2})\b`)
	fansubsFormatRe     = regexp.MustCompile(`[^a-z]`)
)

// NewFansubsProvider validates options and builds the provider.
func NewFansubsProvider(opts FansubsOptions) (*FansubsProvider, error) {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = fansubsDefaultID
	}
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("провайдер субтитров: base_url не задан")
	}
	if err := validateRemoteURL(baseURL, opts.AllowPrivate); err != nil {
		return nil, fmt.Errorf("провайдер субтитров %s: %w", id, err)
	}
	maxBody := opts.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = fansubsDefaultMaxBody
	}
	maxExtract := opts.MaxExtractBytes
	if maxExtract <= 0 || maxExtract > maxExtractedSubtitleBytes {
		maxExtract = maxExtractedSubtitleBytes
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = fansubsDefaultUserAgent
	}
	retryDelay := opts.RetryDelay
	if retryDelay <= 0 {
		retryDelay = 2 * time.Second
	} else if retryDelay > 5*time.Second {
		retryDelay = 5 * time.Second
	}
	return &FansubsProvider{
		id:              id,
		baseURL:         baseURL,
		httpClient:      newProviderClient(opts.HTTPClient, opts.AllowPrivate),
		allowPrivate:    opts.AllowPrivate,
		maxBodyBytes:    maxBody,
		maxExtractBytes: maxExtract,
		userAgent:       userAgent,
		retryDelay:      retryDelay,
	}, nil
}

// ID implements Provider.
func (p *FansubsProvider) ID() string { return p.id }

// Search implements Provider. fansubs.ru only ships Russian subtitles.
func (p *FansubsProvider) Search(ctx context.Context, q Query) ([]Candidate, error) {
	langCode := NormalizeLanguage(q.Language)
	if langCode != "" && langCode != "ru" {
		return []Candidate{}, nil
	}
	title := firstNonEmpty(q.Title, q.OriginalTitle)
	if title == "" {
		return nil, fmt.Errorf("субтитры %s: требуется название (title)", p.id)
	}
	isEpisode := q.Season > 0 || q.Episode > 0
	queries := fansubsSearchQueries(title, q.Year, isEpisode)
	if len(queries) == 0 {
		return []Candidate{}, nil
	}
	var results []Candidate
	seen := map[string]bool{}
	for _, query := range queries {
		media, err := p.postSearch(ctx, query)
		if err != nil {
			return nil, err
		}
		ranked := rankFansubsSearchResults(media, title, q.Year)
		if len(ranked) > fansubsMaxMediaPerQuery {
			ranked = ranked[:fansubsMaxMediaPerQuery]
		}
		for _, item := range ranked {
			beforeDetail := len(results)
			detailBody, detailErr := p.fetchDetail(ctx, item.id)
			if detailErr != nil {
				var statusErr *fansubsStatusError
				if errors.As(detailErr, &statusErr) && (statusErr.status == http.StatusNotFound || statusErr.status == http.StatusForbidden) {
					continue
				}
				return nil, detailErr
			}
			pageTitle, subtitles := parseFansubsDetailPage(detailBody, item.id)
			if pageTitle == "" {
				pageTitle = item.title
			}
			for _, sub := range subtitles {
				if isEpisode && !fansubsSubtitleMatchesEpisode(sub, pageTitle, q.Season, q.Episode) {
					continue
				}
				key := sub.ID
				if seen[key] {
					continue
				}
				seen[key] = true
				releaseParts := make([]string, 0, 3)
				for _, part := range []string{pageTitle, sub.Title, sub.Author} {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						releaseParts = append(releaseParts, trimmed)
					}
				}
				candidate := Candidate{
					ID:            p.id + ":" + sub.ID,
					Source:        p.id,
					Language:      "ru",
					LanguageRaw:   "Russian",
					LanguageName:  LanguageLabel("ru"),
					ReleaseName:   strings.Join(releaseParts, " / "),
					FileName:      fmt.Sprintf("fansubs.%s.%s", sub.ID, sub.Format),
					ReleaseFormat: sub.Format,
					DownloadURL:   p.baseURL + "/base.php?srt=" + url.QueryEscape(sub.ID),
				}
				if isEpisode {
					candidate.Season = q.Season
					candidate.Episode = q.Episode
				}
				candidate.score = candidateScore(candidate)
				results = append(results, candidate)
			}
			if len(results) > beforeDetail {
				// The best-ranked title matched: do not dilute results with
				// namesake entries.
				break
			}
		}
		if len(results) > 0 {
			break
		}
	}
	SortCandidates(results)
	if len(results) > fansubsMaxResults {
		results = results[:fansubsMaxResults]
	}
	if results == nil {
		results = []Candidate{}
	}
	return results, nil
}

type fansubsStatusError struct {
	status int
}

func (e *fansubsStatusError) Error() string {
	return fmt.Sprintf("HTTP %d", e.status)
}

type fansubsSearchMedia struct {
	id    string
	title string
}

func fansubsSearchQueries(title string, year int, isEpisode bool) []string {
	title = collapseSpaces(title)
	if title == "" {
		return nil
	}
	if isEpisode {
		return []string{title}
	}
	if year > 0 {
		return []string{fmt.Sprintf("%s %d", title, year), title}
	}
	return []string{title}
}

func (p *FansubsProvider) postSearch(ctx context.Context, query string) ([]fansubsSearchMedia, error) {
	body := []byte("query=" + encodeFormValueCP1251(query))
	doPost := func() (*providerResponse, error) {
		return doProviderRequest(ctx, p.httpClient, providerRequest{
			Method: http.MethodPost,
			URL:    p.baseURL + "/search.php",
			Headers: map[string]string{
				"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
				"Accept-Language": "ru,en;q=0.8",
				"Content-Type":    "application/x-www-form-urlencoded",
			},
			Body:      body,
			MaxBytes:  p.maxBodyBytes,
			UserAgent: p.userAgent,
		})
	}
	resp, err := doPost()
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: поиск: %w", p.id, err)
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("субтитры %s: HTTP 403 (fansubs.ru доступен только с RU-IP)", p.id)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("субтитры %s: HTTP %d", p.id, resp.StatusCode)
	}
	if fansubsIsRateLimited(resp.Body) {
		if err := waitForRetry(ctx, p.retryDelay); err != nil {
			return nil, fmt.Errorf("субтитры %s: %w", p.id, err)
		}
		resp, err = doPost()
		if err != nil {
			return nil, fmt.Errorf("субтитры %s: поиск: %w", p.id, err)
		}
		if resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("субтитры %s: HTTP 403 (fansubs.ru доступен только с RU-IP)", p.id)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("субтитры %s: HTTP %d", p.id, resp.StatusCode)
		}
		if fansubsIsRateLimited(resp.Body) {
			return nil, fmt.Errorf("субтитры %s: сайт ограничил частоту запросов", p.id)
		}
	}
	return parseFansubsSearchPage(decodeProviderText(resp.Body, "CP1251")), nil
}

func (p *FansubsProvider) fetchDetail(ctx context.Context, mediaID string) ([]byte, error) {
	detailURL := p.baseURL + "/base.php?id=" + url.QueryEscape(mediaID)
	resp, err := doProviderRequest(ctx, p.httpClient, providerRequest{
		URL: detailURL,
		Headers: map[string]string{
			"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
			"Accept-Language": "ru,en;q=0.8",
			"Referer":         p.baseURL + "/",
		},
		MaxBytes:  p.maxBodyBytes,
		UserAgent: p.userAgent,
	})
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: карточка %s: %w", p.id, mediaID, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &fansubsStatusError{status: resp.StatusCode}
	}
	return resp.Body, nil
}

func decodeFansubsPage(body []byte) string {
	return decodeProviderText(body, "CP1251")
}

func fansubsIsRateLimited(body []byte) bool {
	lower := strings.ToLower(decodeFansubsPage(body))
	return strings.Contains(lower, "повторите запрос через 5 секунд") ||
		strings.Contains(lower, "repeat the search in 5 seconds")
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func parseFansubsSearchPage(text string) []fansubsSearchMedia {
	var results []fansubsSearchMedia
	seen := map[string]bool{}
	for _, match := range fansubsAnchorRe.FindAllStringSubmatch(text, -1) {
		if len(match) < 3 {
			continue
		}
		href := strings.TrimSpace(htmlAttrValue(match[1], "href"))
		idMatch := fansubsIDHrefRe.FindStringSubmatch(href)
		if len(idMatch) != 2 {
			continue
		}
		mediaID := idMatch[1]
		if seen[mediaID] {
			continue
		}
		titleHTML := fansubsSmallRe.ReplaceAllString(match[2], "")
		title := stripHTMLText(titleHTML)
		if title == "" {
			continue
		}
		seen[mediaID] = true
		results = append(results, fansubsSearchMedia{id: mediaID, title: title})
	}
	return results
}

func rankFansubsSearchResults(results []fansubsSearchMedia, wantedTitle string, year int) []fansubsSearchMedia {
	if len(results) == 0 {
		return nil
	}
	wantedNorm, wantedSeen := subf2mTitleTokens(wantedTitle)
	type scored struct {
		item  fansubsSearchMedia
		score int
		index int
	}
	ranked := make([]scored, 0, len(results))
	for idx, item := range results {
		itemYear := 0
		if m := fansubsYearRe.FindStringSubmatch(item.title); len(m) == 2 {
			itemYear, _ = strconv.Atoi(m[1])
		}
		if year > 0 && itemYear > 0 && itemYear != year {
			continue
		}
		titleWithoutYear := strings.TrimSpace(fansubsYearRe.ReplaceAllString(item.title, ""))
		candNorm, candSeen := subf2mTitleTokens(titleWithoutYear)
		if candNorm == "" {
			continue
		}
		score := 0
		switch {
		case candNorm == wantedNorm:
			score = 100
		default:
			shared := 0
			for token := range wantedSeen {
				if _, ok := candSeen[token]; ok {
					shared++
				}
			}
			if shared == 0 {
				continue
			}
			score = 60 + 25*shared/len(wantedSeen)
			if shared == len(wantedSeen) {
				score = 85
			}
		}
		if year > 0 && itemYear == year {
			score += 30
		}
		ranked = append(ranked, scored{item: item, score: score, index: idx})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].index < ranked[j].index
	})
	out := make([]fansubsSearchMedia, len(ranked))
	for i := range ranked {
		out[i] = ranked[i].item
	}
	return out
}

func parseFansubsDetailPage(body []byte, mediaID string) (string, []fansubsSubtitle) {
	text := decodeFansubsPage(body)
	pageTitle := ""
	if m := fansubsTitleRe.FindStringSubmatch(text); len(m) == 2 {
		pageTitle = stripHTMLText(m[1])
	}
	var subtitles []fansubsSubtitle
	formMatches := fansubsFormRe.FindAllStringSubmatchIndex(text, -1)
	for _, idx := range formMatches {
		if len(idx) < 6 {
			continue
		}
		attrs := text[idx[2]:idx[3]]
		if !strings.EqualFold(strings.TrimSpace(htmlAttrValue(attrs, "action")), "base.php") {
			continue
		}
		formHTML := text[idx[4]:idx[5]]
		subtitleID := ""
		for _, input := range fansubsInputRe.FindAllStringSubmatch(formHTML, -1) {
			if len(input) < 2 {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(htmlAttrValue(input[1], "name")), "srt") {
				continue
			}
			value := strings.TrimSpace(htmlAttrValue(input[1], "value"))
			if value != "" && isASCIIDigits(value) {
				subtitleID = value
				break
			}
		}
		if subtitleID == "" {
			continue
		}
		rawCells := make([]string, 0)
		for _, cell := range fansubsTDRe.FindAllStringSubmatch(formHTML, -1) {
			if len(cell) >= 2 {
				rawCells = append(rawCells, cell[1])
			}
		}
		dlIndex := -1
		for cellIdx, cell := range rawCells {
			if strings.Contains(strings.ToLower(cell), "<input") {
				dlIndex = cellIdx
				break
			}
		}
		if dlIndex < 0 {
			if len(rawCells) >= 6 {
				dlIndex = 1
			} else {
				dlIndex = 0
			}
		}
		if dlIndex+3 >= len(rawCells) {
			continue
		}
		columns := make([]string, len(rawCells))
		for i, cell := range rawCells {
			columns[i] = stripHTMLText(cell)
		}
		subTitle := columns[dlIndex+1]
		format := strings.ToLower(columns[dlIndex+2])
		format = fansubsFormatRe.ReplaceAllString(format, "")
		switch format {
		case "srt", "ass", "ssa", "vtt", "sub":
		case "":
			format = "srt"
		default:
			format = "srt"
		}
		author := parseFansubsAuthor(text[idx[1]:minInt(len(text), idx[1]+4096)])
		subtitles = append(subtitles, fansubsSubtitle{
			ID:      subtitleID,
			Title:   subTitle,
			Format:  format,
			Date:    columns[dlIndex+3],
			Author:  author,
			MediaID: mediaID,
		})
	}
	return pageTitle, subtitles
}

// parseFansubsAuthor looks at the markup right after a subtitle form for the
// author table (base.php?au=<id> → <b>author</b>).
func parseFansubsAuthor(tail string) string {
	if nextForm := strings.Index(strings.ToLower(tail), "<form"); nextForm > 0 {
		tail = tail[:nextForm]
	}
	if m := fansubsAuthorLinkRe.FindStringSubmatch(tail); len(m) == 2 {
		return stripHTMLText(m[1])
	}
	if m := fansubsBoldRe.FindStringSubmatch(tail); len(m) == 2 {
		return stripHTMLText(m[1])
	}
	return ""
}

func fansubsSubtitleMatchesEpisode(sub fansubsSubtitle, mediaTitle string, season, episode int) bool {
	if episode > 0 {
		kind := fansubsEpisodeMatchKind(sub.Title, episode)
		if kind == "missed" {
			return false
		}
	}
	if season > 0 {
		for _, source := range []string{sub.Title, mediaTitle} {
			if found, matches := fansubsSeasonInText(source, season); found && !matches {
				return false
			}
		}
	}
	return true
}

// fansubsEpisodeMatchKind classifies a subtitle title against an episode
// number using range ("1-16") and integer tokens: "matched", "missed" or
// "absent" when the title carries no episode markers at all.
func fansubsEpisodeMatchKind(title string, episode int) string {
	type numberToken struct {
		value      int
		start, end int
	}
	var numbers []numberToken
	for i := 0; i < len(title); {
		if title[i] >= '0' && title[i] <= '9' {
			j := i
			for j < len(title) && title[j] >= '0' && title[j] <= '9' {
				j++
			}
			raw := title[i:j]
			if len(raw) <= 3 {
				if value, err := strconv.Atoi(raw); err == nil {
					numbers = append(numbers, numberToken{value: value, start: i, end: j})
				}
			}
			i = j
			continue
		}
		i++
	}
	sawMarker := false
	for i := 0; i+1 < len(numbers); i++ {
		between := strings.TrimSpace(title[numbers[i].end:numbers[i+1].start])
		if between == "-" || between == "–" || between == "—" {
			sawMarker = true
			if numbers[i].value <= episode && episode <= numbers[i+1].value {
				return "matched"
			}
		}
	}
	for _, number := range numbers {
		sawMarker = true
		if number.value == episode {
			return "matched"
		}
	}
	if sawMarker {
		return "missed"
	}
	return "absent"
}

func fansubsSeasonInText(text string, season int) (bool, bool) {
	matches := fansubsSeasonRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return false, false
	}
	for _, match := range matches {
		if len(match) == 2 {
			if parsed, err := strconv.Atoi(match[1]); err == nil && parsed == season {
				return true, true
			}
		}
	}
	return true, false
}

// DownloadCandidate implements CandidateDownloader: POSTs the srt id form to
// base.php, extracts ZIP (or raw) payload with bounds and converts the text
// (CP1251/Windows-1251) to UTF-8. RAR/7z archives cannot be unpacked without
// external tools and yield an explicit error.
func (p *FansubsProvider) DownloadCandidate(ctx context.Context, candidate Candidate, allowPrivate bool, maxBytes int64) ([]byte, error) {
	_ = allowPrivate
	subtitleID := fansubsSubtitleIDFromCandidate(candidate)
	if subtitleID == "" {
		return nil, fmt.Errorf("субтитры %s: не указан идентификатор субтитра", p.id)
	}
	body := []byte("srt=" + url.QueryEscape(subtitleID) + "&x=0&y=0")
	resp, err := doProviderRequest(ctx, p.httpClient, providerRequest{
		Method: http.MethodPost,
		URL:    p.baseURL + "/base.php",
		Headers: map[string]string{
			"Accept":          "*/*",
			"Accept-Language": "ru,en;q=0.8",
			"Content-Type":    "application/x-www-form-urlencoded",
			"Referer":         p.baseURL + "/",
		},
		Body:      body,
		MaxBytes:  maxArchiveDownloadBytes,
		UserAgent: p.userAgent,
		Timeout:   35 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: загрузка: %w", p.id, err)
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("субтитры %s: HTTP 403 (fansubs.ru доступен только с RU-IP)", p.id)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("субтитры %s: загрузка HTTP %d", p.id, resp.StatusCode)
	}
	raw := resp.Body
	if len(raw) == 0 {
		return nil, fmt.Errorf("субтитры %s: пустой ответ загрузки", p.id)
	}
	if looksLikeHTMLBody(raw) {
		return nil, fmt.Errorf("субтитры %s: получена HTML-страница вместо субтитров", p.id)
	}
	if isRARArchive(raw) || is7zArchive(raw) {
		return nil, fmt.Errorf("субтитры %s: архив RAR/7z не поддерживается без внешнего распаковщика", p.id)
	}
	limit := p.maxExtractBytes
	if maxBytes > 0 && maxBytes < limit {
		limit = maxBytes
	}
	if limit > maxExtractedSubtitleBytes {
		limit = maxExtractedSubtitleBytes
	}
	content := raw
	if isZipArchive(raw) {
		extracted, _, extractErr := ExtractSubtitleFromZip(raw, ZipSelectOptions{
			MaxBytes: limit,
			Season:   candidate.Season,
			Episode:  candidate.Episode,
		})
		if extractErr != nil {
			return nil, fmt.Errorf("субтитры %s: %w", p.id, extractErr)
		}
		content = extracted
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("субтитры %s: файл больше лимита %d байт", p.id, limit)
	}
	decoded := []byte(decodeProviderText(content, candidate.Encoding))
	if len(decoded) == 0 {
		return nil, fmt.Errorf("субтитры %s: пустой файл субтитров", p.id)
	}
	if int64(len(decoded)) > limit {
		return nil, fmt.Errorf("субтитры %s: файл больше лимита %d байт", p.id, limit)
	}
	return decoded, nil
}

func fansubsSubtitleIDFromCandidate(candidate Candidate) string {
	if rawURL := strings.TrimSpace(candidate.DownloadURL); rawURL != "" {
		if parsed, err := url.Parse(rawURL); err == nil {
			if sid := strings.TrimSpace(parsed.Query().Get("srt")); sid != "" && isASCIIDigits(sid) {
				return sid
			}
		}
	}
	if idx := strings.LastIndex(candidate.ID, ":"); idx >= 0 && idx+1 < len(candidate.ID) {
		sid := strings.TrimSpace(candidate.ID[idx+1:])
		if isASCIIDigits(sid) {
			return sid
		}
	}
	return ""
}

func isASCIIDigits(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

func isRARArchive(data []byte) bool {
	if len(data) < 7 || string(data[:4]) != "Rar!" {
		return false
	}
	return (data[4] == 0x1a && data[5] == 0x07 && data[6] == 0x00) ||
		(len(data) >= 8 && data[4] == 0x1a && data[5] == 0x07 && data[6] == 0x01 && data[7] == 0x00)
}

func is7zArchive(data []byte) bool {
	return len(data) >= 6 && data[0] == '7' && data[1] == 'z' && data[2] == 0xbc && data[3] == 0xaf &&
		data[4] == 0x27 && data[5] == 0x1c
}

// encodeFormValueCP1251 percent-encodes a form value using the windows-1251
// charset expected by fansubs.ru (UTF-8 queries miss Cyrillic titles there).
func encodeFormValueCP1251(value string) string {
	encoded, err := charmap.Windows1251.NewEncoder().Bytes([]byte(value))
	if err != nil {
		encoded = []byte(value)
	}
	var b strings.Builder
	for _, c := range encoded {
		switch {
		case (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
