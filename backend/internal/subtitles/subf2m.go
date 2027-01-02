// Адаптировано из LavX/bazarr-provider-catalog (providers/subf2m/provider.py,
// MIT): поиск по названию → страница тайтла → языковая страница /russian →
// detail-страница с #downloadButton → GET /download (302 на CDN) → ZIP.
package subtitles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	subf2mDefaultID        = "subf2m"
	subf2mDefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	subf2mMaxResults       = 30
	subf2mMaxTitlePaths    = 3
	subf2mMaxSearchQueries = 4
	subf2mDefaultMaxBody   = 8 << 20
)

// Subf2mOptions configures the subf2m.co HTML provider.
type Subf2mOptions struct {
	ID              string
	BaseURL         string
	HTTPClient      *http.Client
	AllowPrivate    bool
	MaxBodyBytes    int64
	MaxExtractBytes int64
	UserAgent       string
}

// Subf2mProvider scrapes subf2m.co search/language pages and downloads subtitle
// ZIP archives through a Referer-gated download button.
type Subf2mProvider struct {
	id              string
	baseURL         string
	httpClient      *http.Client
	allowPrivate    bool
	maxBodyBytes    int64
	maxExtractBytes int64
	userAgent       string
}

var _ Provider = (*Subf2mProvider)(nil)
var _ CandidateDownloader = (*Subf2mProvider)(nil)

type subf2mLanguage struct {
	path  string
	label string
}

var subf2mLanguages = map[string]subf2mLanguage{
	"ru": {path: "russian", label: "Russian"},
	"en": {path: "english", label: "English"},
	"uk": {path: "ukranian", label: "Ukrainian"},
	"de": {path: "german", label: "German"},
	"fr": {path: "french", label: "French"},
	"es": {path: "spanish", label: "Spanish"},
	"it": {path: "italian", label: "Italian"},
	"pl": {path: "polish", label: "Polish"},
	"pt": {path: "portuguese", label: "Portuguese"},
	"tr": {path: "turkish", label: "Turkish"},
	"ja": {path: "japanese", label: "Japanese"},
	"ko": {path: "korean", label: "Korean"},
	"zh": {path: "chinese-bg-code", label: "Chinese"},
}

var (
	subf2mSearchRowRe   = regexp.MustCompile(`(?is)<div\b[^>]*class=['"][^'"]*\btitle\b[^'"]*['"][^>]*>\s*<a\b[^>]*href=['"]([^'"]+)['"][^>]*>(.*?)</a>`)
	subf2mItemStartRe   = regexp.MustCompile(`(?is)<li\b[^>]*class=['"][^'"]*\bitem\b[^'"]*['"][^>]*>`)
	subf2mScrollList    = regexp.MustCompile(`(?is)<ul\b[^>]*class=['"][^'"]*\bscrolllist\b[^'"]*['"][^>]*>(.*?)</ul>`)
	subf2mLinesRe       = regexp.MustCompile(`(?is)<li\b[^>]*>(.*?)</li>`)
	subf2mCommentCol    = regexp.MustCompile(`(?is)<div\b[^>]*class=['"][^'"]*\bcomment-col\b[^'"]*['"][^>]*>.*?<p\b[^>]*>(.*?)</p>`)
	subf2mRateRe        = regexp.MustCompile(`(?is)<span\b[^>]*class=['"]([^'"]*\brate\b[^'"]*)['"][^>]*>`)
	subf2mYearRe        = regexp.MustCompile(`\((\d{4})\)`)
	subf2mSeasonTail    = regexp.MustCompile(`(?i)\s*[-–—]?\s*(?:the\s+)?(?:complete\s+)?(?:season|series)\s*0*(\d{1,2})\s*$`)
	subf2mSeasonInTitle = regexp.MustCompile(`(?i)\b(?:season|series|s)\s*0*(\d{1,2})\b`)
	subf2mSxxExxRe      = regexp.MustCompile(`(?i)\bs0*(\d{1,2})[\s._-]*e0*(\d{1,3})\b`)
	subf2mNxNNRe        = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])0*(\d{1,2})x0*(\d{1,3})(?:[^0-9a-z]|$)`)
	subf2mSeasonPackRe  = regexp.MustCompile(`(?i)\b(?:complete|full)?[\W_]*(?:season|series|s)\s*0*(\d{1,2})\b`)
	subf2mForcedRe      = regexp.MustCompile(`(?i)\bforced\b|\bforeign[\W_]+(?:parts[\W_]+)?only\b|\b(?:signs?|songs?)(?:[\W_]+(?:and[\W_]+)?songs?)?[\W_]+only\b`)
	subf2mHearingRe     = regexp.MustCompile(`(?i)\b(?:hearing[\W_]+impaired|sdh)\b`)
)

// NewSubf2mProvider validates options and builds the provider.
func NewSubf2mProvider(opts Subf2mOptions) (*Subf2mProvider, error) {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = subf2mDefaultID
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
		maxBody = subf2mDefaultMaxBody
	}
	maxExtract := opts.MaxExtractBytes
	if maxExtract <= 0 || maxExtract > maxExtractedSubtitleBytes {
		maxExtract = maxExtractedSubtitleBytes
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = subf2mDefaultUserAgent
	}
	return &Subf2mProvider{
		id:              id,
		baseURL:         baseURL,
		httpClient:      newProviderClient(opts.HTTPClient, opts.AllowPrivate),
		allowPrivate:    opts.AllowPrivate,
		maxBodyBytes:    maxBody,
		maxExtractBytes: maxExtract,
		userAgent:       userAgent,
	}, nil
}

// ID implements Provider.
func (p *Subf2mProvider) ID() string { return p.id }

type subf2mSearchRow struct {
	path   string
	title  string
	year   int
	season int
	index  int
}

// Search implements Provider.
func (p *Subf2mProvider) Search(ctx context.Context, q Query) ([]Candidate, error) {
	title := firstNonEmpty(q.Title, q.OriginalTitle)
	if title == "" {
		return nil, fmt.Errorf("субтитры %s: требуется название (title)", p.id)
	}
	langCode := NormalizeLanguage(q.Language)
	if langCode == "" {
		langCode = "ru"
	}
	langMeta, ok := subf2mLanguages[langCode]
	if !ok {
		return []Candidate{}, nil
	}
	queries := subf2mSearchQueries(title)
	if len(queries) == 0 {
		return []Candidate{}, nil
	}
	for _, query := range queries {
		searchURL := p.baseURL + "/subtitles/searchbytitle?query=" + url.QueryEscape(query) + "&l="
		resp, err := doProviderRequest(ctx, p.httpClient, providerRequest{
			URL: searchURL,
			Headers: map[string]string{
				"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
				"Accept-Language": "en-US,en;q=0.9",
				"Referer":         p.baseURL + "/",
			},
			MaxBytes:  p.maxBodyBytes,
			UserAgent: p.userAgent,
		})
		if err != nil {
			return nil, fmt.Errorf("субтитры %s: поиск: %w", p.id, err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("субтитры %s: HTTP %d", p.id, resp.StatusCode)
		}
		rows := parseSubf2mSearchRows(resp.Body)
		paths := rankSubf2mPaths(rows, title, q.Year, q.Season, q.Episode)
		if len(paths) == 0 {
			continue
		}
		var found []Candidate
		for _, row := range paths {
			langURL := p.baseURL + row.path + "/" + langMeta.path
			pageResp, pageErr := doProviderRequest(ctx, p.httpClient, providerRequest{
				URL: langURL,
				Headers: map[string]string{
					"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
					"Accept-Language": "en-US,en;q=0.9",
					"Referer":         p.baseURL,
				},
				MaxBytes:  p.maxBodyBytes,
				UserAgent: p.userAgent,
			})
			if pageErr != nil {
				return nil, fmt.Errorf("субтитры %s: страница языка: %w", p.id, pageErr)
			}
			if pageResp.StatusCode == http.StatusForbidden || pageResp.StatusCode == http.StatusNotFound {
				continue
			}
			if pageResp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("субтитры %s: HTTP %d", p.id, pageResp.StatusCode)
			}
			found = parseSubf2mSubtitlePage(pageResp.Body, p.baseURL, p.allowPrivate, p.id, langCode, langMeta.label, q, row.path)
			if len(found) > 0 {
				break
			}
		}
		if len(found) > 0 {
			SortCandidates(found)
			if len(found) > subf2mMaxResults {
				found = found[:subf2mMaxResults]
			}
			return found, nil
		}
	}
	return []Candidate{}, nil
}

// DownloadCandidate implements CandidateDownloader: resolves the download gate
// page and downloads the subtitle archive (or raw subtitle) with the required
// Referer header, then unpacks one bounded subtitle member and decodes it to
// UTF-8.
func (p *Subf2mProvider) DownloadCandidate(ctx context.Context, candidate Candidate, allowPrivate bool, maxBytes int64) ([]byte, error) {
	_ = allowPrivate // provider validates against its own isolation setting
	pageURL := strings.TrimSpace(candidate.DownloadURL)
	if err := validateRemoteURL(pageURL, p.allowPrivate); err != nil {
		return nil, fmt.Errorf("субтитры %s: %w", p.id, err)
	}
	if !sameHostOrSubdomain(pageURL, p.baseURL) {
		return nil, fmt.Errorf("субтитры %s: ссылка вне домена провайдера", p.id)
	}
	detailResp, err := doProviderRequest(ctx, p.httpClient, providerRequest{
		URL: pageURL,
		Headers: map[string]string{
			"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
			"Accept-Language": "en-US,en;q=0.9",
			"Referer":         p.baseURL,
		},
		MaxBytes:  p.maxBodyBytes,
		UserAgent: p.userAgent,
		Timeout:   35 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: страница скачивания: %w", p.id, err)
	}
	if detailResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("субтитры %s: страница скачивания HTTP %d", p.id, detailResp.StatusCode)
	}
	href := findSubf2mDownloadHref(string(detailResp.Body))
	if href == "" {
		return nil, fmt.Errorf("субтитры %s: не найдена кнопка скачивания", p.id)
	}
	downloadURL, err := resolveProviderURL(pageURL, htmlUnescapeString(href))
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: %w", p.id, err)
	}
	if err := validateRemoteURL(downloadURL, p.allowPrivate); err != nil {
		return nil, fmt.Errorf("субтитры %s: ссылка скачивания: %w", p.id, err)
	}
	if !sameHostOrSubdomain(downloadURL, p.baseURL) {
		return nil, fmt.Errorf("субтитры %s: ссылка скачивания вне домена провайдера", p.id)
	}
	dlResp, err := doProviderRequest(ctx, p.httpClient, providerRequest{
		URL: downloadURL,
		Headers: map[string]string{
			"Accept":          "*/*",
			"Accept-Language": "en-US,en;q=0.9",
			"Referer":         pageURL,
		},
		MaxBytes:  maxArchiveDownloadBytes,
		UserAgent: p.userAgent,
		Timeout:   35 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: загрузка: %w", p.id, err)
	}
	if dlResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("субтитры %s: загрузка HTTP %d", p.id, dlResp.StatusCode)
	}
	limit := p.maxExtractBytes
	if maxBytes > 0 && maxBytes < limit {
		limit = maxBytes
	}
	if limit > maxExtractedSubtitleBytes {
		limit = maxExtractedSubtitleBytes
	}
	body := dlResp.Body
	if len(body) == 0 {
		return nil, fmt.Errorf("субтитры %s: пустой ответ загрузки", p.id)
	}
	var content []byte
	if isZipArchive(body) {
		extracted, _, extractErr := ExtractSubtitleFromZip(body, ZipSelectOptions{
			MaxBytes: limit,
			Season:   candidate.Season,
			Episode:  candidate.Episode,
		})
		if extractErr != nil {
			return nil, fmt.Errorf("субтитры %s: %w", p.id, extractErr)
		}
		content = extracted
	} else {
		if looksLikeHTMLBody(body) {
			return nil, fmt.Errorf("субтитры %s: получена HTML-страница вместо файла субтитров", p.id)
		}
		content = body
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

func subf2mSearchQueries(title string) []string {
	var queries []string
	seen := map[string]bool{}
	add := func(value string) {
		value = collapseSpaces(value)
		if value == "" || seen[strings.ToLower(value)] {
			return
		}
		seen[strings.ToLower(value)] = true
		queries = append(queries, value)
	}
	add(title)
	if idx := strings.IndexByte(title, ':'); idx > 0 {
		add(title[:idx])
	}
	if len(queries) > subf2mMaxSearchQueries {
		queries = queries[:subf2mMaxSearchQueries]
	}
	return queries
}

func parseSubf2mSearchRows(body []byte) []subf2mSearchRow {
	matches := subf2mSearchRowRe.FindAllStringSubmatch(string(body), -1)
	rows := make([]subf2mSearchRow, 0, len(matches))
	seen := map[string]bool{}
	for _, match := range matches {
		if len(match) < 3 {
			continue
		}
		rawPath := strings.TrimSpace(htmlUnescapeString(match[1]))
		if !strings.HasPrefix(rawPath, "/subtitles/") || strings.Contains(rawPath, "searchbytitle") {
			continue
		}
		if idx := strings.IndexAny(rawPath, "?#"); idx >= 0 {
			rawPath = rawPath[:idx]
		}
		rawPath = urlPathClean(rawPath)
		if rawPath == "" || seen[rawPath] {
			continue
		}
		seen[rawPath] = true
		title := stripHTMLText(match[2])
		year := 0
		if m := subf2mYearRe.FindStringSubmatch(title); len(m) == 2 {
			year, _ = strconv.Atoi(m[1])
		}
		season := 0
		if m := subf2mSeasonInTitle.FindStringSubmatch(title); len(m) == 2 {
			season, _ = strconv.Atoi(m[1])
		}
		rows = append(rows, subf2mSearchRow{
			path:   rawPath,
			title:  title,
			year:   year,
			season: season,
			index:  len(rows),
		})
	}
	return rows
}

func urlPathClean(raw string) string {
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == "/" || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	return cleaned
}

func rankSubf2mPaths(rows []subf2mSearchRow, wantedTitle string, year, season, episode int) []subf2mSearchRow {
	if len(rows) == 0 {
		return nil
	}
	wantedNorm, wantedSeen := subf2mTitleTokens(wantedTitle)
	type scored struct {
		row   subf2mSearchRow
		score int
	}
	ranked := make([]scored, 0, len(rows))
	for _, row := range rows {
		if year > 0 && row.year > 0 && row.year != year {
			continue
		}
		candidateTitle := strings.TrimSpace(subf2mYearRe.ReplaceAllString(row.title, ""))
		candidateSeason := row.season
		if m := subf2mSeasonTail.FindStringSubmatch(candidateTitle); len(m) == 2 {
			if parsed, err := strconv.Atoi(m[1]); err == nil {
				candidateSeason = parsed
			}
			candidateTitle = strings.TrimSpace(candidateTitle[:len(candidateTitle)-len(m[0])])
		}
		candidateNorm, candidateSeen := subf2mTitleTokens(candidateTitle)
		if candidateNorm == "" {
			continue
		}
		score := 0
		switch {
		case candidateNorm == wantedNorm:
			score = 100
		default:
			shared := 0
			for token := range wantedSeen {
				if _, ok := candidateSeen[token]; ok {
					shared++
				}
			}
			if shared == 0 || len(wantedSeen) == 0 {
				continue
			}
			score = 60 + 25*shared/len(wantedSeen)
			if shared == len(wantedSeen) {
				score = 85
			}
		}
		if year > 0 && row.year == year {
			score += 30
		}
		if season > 0 && candidateSeason == season {
			score += 20
		}
		_ = episode
		ranked = append(ranked, scored{row: row, score: score})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].row.index < ranked[j].row.index
	})
	if len(ranked) > subf2mMaxTitlePaths {
		ranked = ranked[:subf2mMaxTitlePaths]
	}
	out := make([]subf2mSearchRow, len(ranked))
	for i := range ranked {
		out[i] = ranked[i].row
	}
	return out
}

func subf2mTitleTokens(value string) (string, map[string]struct{}) {
	tokens := normalizeWordTokens(value)
	seen := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		seen[token] = struct{}{}
	}
	return strings.Join(tokens, " "), seen
}

func parseSubf2mSubtitlePage(body []byte, baseURL string, allowPrivate bool, providerID, langCode, langLabel string, q Query, pagePath string) []Candidate {
	text := string(body)
	starts := subf2mItemStartRe.FindAllStringIndex(text, -1)
	candidates := make([]Candidate, 0)
	seen := make(map[string]bool)
	for idx, loc := range starts {
		end := len(text)
		if idx+1 < len(starts) {
			end = starts[idx+1][0]
		}
		chunk := text[loc[1]:end]
		candidate, ok := parseSubf2mItem(chunk, baseURL, allowPrivate, providerID, langCode, langLabel, q, pagePath)
		if !ok {
			continue
		}
		if seen[candidate.ID] {
			continue
		}
		seen[candidate.ID] = true
		candidates = append(candidates, candidate)
	}
	return candidates
}

func parseSubf2mItem(chunk, baseURL string, allowPrivate bool, providerID, langCode, langLabel string, q Query, pagePath string) (Candidate, bool) {
	releaseLines := make([]string, 0, 2)
	for _, listMatch := range subf2mScrollList.FindAllStringSubmatch(chunk, -1) {
		if len(listMatch) < 2 {
			continue
		}
		for _, lineMatch := range subf2mLinesRe.FindAllStringSubmatch(listMatch[1], -1) {
			if len(lineMatch) < 2 {
				continue
			}
			if line := stripHTMLText(lineMatch[1]); line != "" {
				releaseLines = append(releaseLines, line)
			}
		}
	}
	comment := ""
	if m := subf2mCommentCol.FindStringSubmatch(chunk); len(m) == 2 {
		comment = stripHTMLText(m[1])
	}
	releaseText := strings.Join(releaseLines, " / ")
	if releaseText == "" {
		releaseText = comment
	}
	if releaseText == "" {
		return Candidate{}, false
	}
	href := findSubf2mDownloadHref(chunk)
	if href == "" {
		return Candidate{}, false
	}
	pageURL, err := resolveProviderURL(baseURL+pagePath+"/"+langCode, htmlUnescapeString(href))
	if err != nil {
		return Candidate{}, false
	}
	if err := validateRemoteURL(pageURL, allowPrivate); err != nil {
		return Candidate{}, false
	}
	if !sameHostOrSubdomain(pageURL, baseURL) {
		return Candidate{}, false
	}
	parsed, err := url.Parse(pageURL)
	if err != nil {
		return Candidate{}, false
	}
	subtitleID := path.Base(parsed.Path)
	if subtitleID == "" || subtitleID == "." || subtitleID == "/" {
		return Candidate{}, false
	}
	combined := releaseText + " " + comment
	if subf2mForcedRe.MatchString(combined) {
		return Candidate{}, false
	}
	isEpisode := q.Season > 0 || q.Episode > 0
	if isEpisode && !subf2mReleaseMatchesEpisode(combined, q.Season, q.Episode) {
		return Candidate{}, false
	}
	rating := ""
	if m := subf2mRateRe.FindStringSubmatch(chunk); len(m) == 2 {
		classes := strings.Fields(strings.ToLower(m[1]))
		for _, class := range classes {
			if class == "rate" {
				continue
			}
			rating = normalizeQualityLabel(class)
			if rating != "" {
				break
			}
		}
	}
	candidate := Candidate{
		ID:            providerID + ":" + subtitleID + ":" + langCode,
		Source:        providerID,
		Language:      langCode,
		LanguageRaw:   langLabel,
		LanguageName:  LanguageLabel(langCode),
		ReleaseName:   releaseText,
		FileName:      fmt.Sprintf("subf2m.%s.%s.srt", subtitleID, langCode),
		ReleaseFormat: "srt",
		DownloadURL:   pageURL,
		Rating:        rating,
	}
	if isEpisode {
		candidate.Season = q.Season
		candidate.Episode = q.Episode
	}
	candidate.score = candidateScore(candidate)
	return candidate, true
}

func subf2mReleaseMatchesEpisode(releaseText string, season, episode int) bool {
	if season <= 0 && episode <= 0 {
		return true
	}
	foundPair := false
	for _, m := range subf2mSxxExxRe.FindAllStringSubmatch(releaseText, -1) {
		foundPair = true
		s, _ := strconv.Atoi(m[1])
		e, _ := strconv.Atoi(m[2])
		if (season <= 0 || s == season) && (episode <= 0 || e == episode) {
			return true
		}
	}
	for _, m := range subf2mNxNNRe.FindAllStringSubmatch(releaseText, -1) {
		foundPair = true
		s, _ := strconv.Atoi(m[1])
		e, _ := strconv.Atoi(m[2])
		if (season <= 0 || s == season) && (episode <= 0 || e == episode) {
			return true
		}
	}
	if foundPair {
		return false
	}
	// No explicit SxxExx: accept a season pack naming the requested season.
	if season > 0 {
		for _, m := range subf2mSeasonPackRe.FindAllStringSubmatch(releaseText, -1) {
			if parsed, err := strconv.Atoi(m[1]); err == nil && parsed == season {
				return true
			}
		}
	}
	return false
}

// findSubf2mDownloadHref locates href of an anchor carrying id="downloadButton"
// or a "download" class token, independently of attribute order.
func findSubf2mDownloadHref(htmlText string) string {
	for _, match := range anchorOpenRe.FindAllStringSubmatch(htmlText, -1) {
		if len(match) < 2 {
			continue
		}
		attrs := match[1]
		id := strings.ToLower(htmlAttrValue(attrs, "id"))
		class := strings.ToLower(htmlAttrValue(attrs, "class"))
		if id != "downloadbutton" && !hasClassToken(class, "download") {
			continue
		}
		href := strings.TrimSpace(htmlAttrValue(attrs, "href"))
		if href != "" {
			return href
		}
	}
	return ""
}

func hasClassToken(classes, token string) bool {
	for _, item := range strings.Fields(classes) {
		if item == token {
			return true
		}
	}
	return false
}

func looksLikeHTMLBody(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	head := strings.ToLower(strings.TrimSpace(string(body[:minInt(len(body), 1024)])))
	return strings.HasPrefix(head, "<!doctype html") || strings.HasPrefix(head, "<html") ||
		strings.HasPrefix(head, "<?xml") || strings.Contains(head, "<body") || strings.Contains(head, "<head")
}
