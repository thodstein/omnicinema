package balancers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// Kodik is a balancer adapter backed by the Kodik search API and player
// (https://kodik-api.com, current endpoints verified against lampac-nextgen).
// API token comes from the env variable named in the manifest (KODIK_TOKEN).
type Kodik struct {
	id         string
	baseURL    string
	playerHost string
	token      string
	http       *http.Client
	categories []string
}

// NewKodik creates a Kodik balancer adapter. baseURL and playerHost are
// declarative endpoints from sources.manifest.json; token is KODIK_TOKEN.
func NewKodik(baseURL, playerHost, token, id string, httpClient *http.Client) *Kodik {
	if strings.TrimSpace(id) == "" {
		id = "kodik"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Kodik{
		id:         id,
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		playerHost: strings.TrimRight(strings.TrimSpace(playerHost), "/"),
		token:      strings.TrimSpace(token),
		http:       httpClient,
	}
}

// ID implements streams.Balancer.
func (k *Kodik) ID() string { return k.id }

// SetCategories applies the declarative categories from the manifest.
func (k *Kodik) SetCategories(categories []string) {
	k.categories = normalizeCategories(categories)
}

// AppliesTo restricts Kodik to its manifest video categories.
func (k *Kodik) AppliesTo(req streams.ResolveRequest) bool {
	if len(k.categories) > 0 {
		return categoryAllows(req, k.categories...)
	}
	return categoryAllows(req, "movies", "series", "doramas", "kids")
}

type kodikTranslation struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

type kodikResult struct {
	ID          string                 `json:"id"`
	Type        string                 `json:"type"`
	Link        string                 `json:"link"`
	Title       string                 `json:"title"`
	TitleOrig   string                 `json:"title_orig"`
	Year        int                    `json:"year"`
	Quality     string                 `json:"quality"`
	Translation kodikTranslation       `json:"translation"`
	LastSeason  int                    `json:"last_season"`
	Seasons     map[string]kodikSeason `json:"seasons"`
}

type kodikSeason struct {
	Episodes map[string]string `json:"episodes"`
}

type kodikSearchResponse struct {
	Results []kodikResult `json:"results"`
}

// Search implements streams.Balancer.
func (k *Kodik) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return k.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer.
func (k *Kodik) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if k.token == "" {
		return nil, fmt.Errorf("KODIK_TOKEN не задан")
	}
	if k.baseURL == "" {
		return nil, fmt.Errorf("kodik: base_url не задан в манифесте")
	}
	if k.playerHost == "" {
		return nil, fmt.Errorf("kodik: player_host не задан в манифесте")
	}
	results, err := k.searchAPI(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("kodik: %w", streams.ErrNoMatch)
	}
	// Prefer exact title matches; fall back to all API hits for id-based lookups.
	var matched []kodikResult
	for _, result := range results {
		if titlesMatch(result.Title, req.Title, req.OriginalTitle) || titlesMatch(result.TitleOrig, req.Title, req.OriginalTitle) {
			matched = append(matched, result)
		}
	}
	if len(matched) > 0 {
		results = matched
	}

	type candidate struct {
		result    kodikResult
		link      string
		season    int
		episode   int
		episodeID string
	}
	var candidates []candidate
	for _, result := range results {
		link, season, episode, episodeID, ok := pickKodikLink(result, req)
		if !ok {
			continue
		}
		candidates = append(candidates, candidate{result: result, link: link, season: season, episode: episode, episodeID: episodeID})
		if len(candidates) >= 3 {
			break
		}
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("kodik: нет подходящих серий или фильмов по запросу")
	}

	perCandidate := make([][]streams.StreamOption, len(candidates))
	candidateErrs := make([]error, len(candidates))
	var group errgroup.Group
	for i := range candidates {
		i := i
		group.Go(func() error {
			cand := candidates[i]
			streamsFound, err := k.resolveLink(ctx, cand.link)
			if err != nil {
				candidateErrs[i] = err
				return nil
			}
			out := make([]streams.StreamOption, 0, len(streamsFound))
			for _, found := range streamsFound {
				suffix := cand.result.ID
				if cand.episodeID != "" {
					suffix += fmt.Sprintf(":s%d:e%d", cand.season, cand.episode)
				}
				sourceID := fmt.Sprintf("%s:%s:%s", k.id, suffix, found.qualityRaw)
				title := firstNonEmpty(cand.result.Title, cand.result.TitleOrig, req.Title)
				if cand.episode > 0 {
					title += fmt.Sprintf(" — сезон %d, серия %d", cand.season, cand.episode)
				}
				voice := firstNonEmpty(cand.result.Translation.Title, cand.result.Translation.Type)
				hasSubs := strings.Contains(strings.ToLower(cand.result.Translation.Type), "subtitle") ||
					strings.Contains(strings.ToLower(cand.result.Translation.Title), "субтитр")
				if opt, ok := option(k.id, sourceID, title, found.quality, found.url, voice, hasSubs); ok {
					out = append(out, opt)
				}
			}
			perCandidate[i] = out
			return nil
		})
	}
	_ = group.Wait()
	var options []streams.StreamOption
	seen := map[string]bool{}
	for _, list := range perCandidate {
		for _, opt := range list {
			if seen[opt.PlayURL] {
				continue
			}
			seen[opt.PlayURL] = true
			options = append(options, opt)
		}
	}
	if len(options) == 0 {
		for _, err := range candidateErrs {
			if err != nil {
				return nil, fmt.Errorf("kodik: не удалось получить потоки из плеера: %w", err)
			}
		}
		return nil, fmt.Errorf("kodik: не удалось получить потоки из плеера")
	}
	return options, nil
}

func (k *Kodik) searchAPI(ctx context.Context, req streams.ResolveRequest) ([]kodikResult, error) {
	var queries []url.Values
	common := func() url.Values {
		q := url.Values{}
		q.Set("token", k.token)
		q.Set("limit", "10")
		q.Set("with_episodes", "true")
		q.Set("with_material_data", "true")
		return q
	}
	if imdb := strings.TrimSpace(req.IMDBID); imdb != "" {
		q := common()
		q.Set("imdb_id", imdb)
		queries = append(queries, q)
	}
	for _, title := range uniqueNonEmpty(req.OriginalTitle, req.Title) {
		q := common()
		q.Set("title", title)
		queries = append(queries, q)
	}
	if len(queries) == 0 {
		return nil, fmt.Errorf("kodik: пустой запрос")
	}
	var mu sync.Mutex
	seen := map[string]bool{}
	var out []kodikResult
	for _, params := range queries {
		endpoint := k.baseURL + "/search?" + params.Encode()
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Accept", "application/json")
		httpReq.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
		resp, err := k.http.Do(httpReq)
		if err != nil {
			return nil, fmt.Errorf("kodik: запрос поиска: %w", err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("kodik: чтение ответа: %w", readErr)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("kodik: HTTP %d", resp.StatusCode)
		}
		var payload kodikSearchResponse
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, fmt.Errorf("kodik: разбор JSON: %w", err)
		}
		mu.Lock()
		for _, item := range payload.Results {
			key := item.ID
			if key == "" {
				key = item.Link
			}
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, item)
		}
		mu.Unlock()
		if len(out) > 0 && strings.TrimSpace(req.IMDBID) != "" {
			break
		}
	}
	// Keep only titles that really match the requested title/original title:
	// Kodik's search is token-based and returns unrelated anime/films for
	// multi-word queries, which must never be played as the requested media.
	out = filterKodikResults(out, req)
	if len(out) == 0 {
		return nil, fmt.Errorf("kodik: %w по названию/году", streams.ErrNoMatch)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if req.Year > 0 && (out[i].Year == req.Year) != (out[j].Year == req.Year) {
			return out[i].Year == req.Year
		}
		return false
	})
	return out, nil
}

// filterKodikResults keeps only results whose title/original title matches the
// request and whose year matches within ±1 (when both years are known).
func filterKodikResults(items []kodikResult, req streams.ResolveRequest) []kodikResult {
	matched := make([]kodikResult, 0, len(items))
	for _, item := range items {
		if !titlesMatch(item.Title, req.Title, req.OriginalTitle) &&
			!titlesMatch(item.TitleOrig, req.Title, req.OriginalTitle) {
			continue
		}
		if req.Year > 0 && item.Year != 0 && absInt(item.Year-req.Year) > 1 {
			continue
		}
		matched = append(matched, item)
	}
	return matched
}

func pickKodikLink(result kodikResult, req streams.ResolveRequest) (link string, season, episode int, episodeID string, ok bool) {
	isSeries := len(result.Seasons) > 0 || result.LastSeason > 0
	if !isSeries {
		if strings.TrimSpace(result.Link) == "" {
			return "", 0, 0, "", false
		}
		return result.Link, 0, 0, "", true
	}
	if len(result.Seasons) == 0 {
		return "", 0, 0, "", false
	}
	seasonKeys := make([]int, 0, len(result.Seasons))
	for raw := range result.Seasons {
		if n, err := strconv.Atoi(raw); err == nil {
			seasonKeys = append(seasonKeys, n)
		}
	}
	sort.Ints(seasonKeys)
	if len(seasonKeys) == 0 {
		return "", 0, 0, "", false
	}
	chosenSeason := seasonKeys[0]
	if req.Season > 0 {
		if _, exists := result.Seasons[strconv.Itoa(req.Season)]; !exists {
			return "", 0, 0, "", false
		}
		chosenSeason = req.Season
	}
	seasonInfo := result.Seasons[strconv.Itoa(chosenSeason)]
	episodeKeys := make([]int, 0, len(seasonInfo.Episodes))
	for raw := range seasonInfo.Episodes {
		if n, err := strconv.Atoi(raw); err == nil {
			episodeKeys = append(episodeKeys, n)
		}
	}
	sort.Ints(episodeKeys)
	if len(episodeKeys) == 0 {
		return "", 0, 0, "", false
	}
	chosenEpisode := episodeKeys[0]
	if req.Episode > 0 {
		if _, exists := seasonInfo.Episodes[strconv.Itoa(req.Episode)]; !exists {
			return "", 0, 0, "", false
		}
		chosenEpisode = req.Episode
	}
	link = seasonInfo.Episodes[strconv.Itoa(chosenEpisode)]
	if strings.TrimSpace(link) == "" {
		return "", 0, 0, "", false
	}
	return link, chosenSeason, chosenEpisode, result.ID, true
}

type kodikStream struct {
	quality    string
	qualityRaw string
	url        string
}

type kodikPlayerConfig struct {
	domain, dSign, pd, pdSign, ref, refSign, infoType, hash, id string
}

var (
	// The reference player page regexes are whitespace-tolerant because the
	// embedded JS is reformatted periodically.
	reKodikSingleScript = regexp.MustCompile(`src="([^"]*app\.player_single[^"]+\.js)"`)
	reKodikPlayerScript = regexp.MustCompile(`src="([^"]*app\.player[^"]+\.js)"`)
	reKodikPlayerLink   = regexp.MustCompile(`playerLink\s*=\s*\[\s*"([^"]*app\.player[^"]+\.js)"`)
	reKodikField        = func(name string) *regexp.Regexp {
		return regexp.MustCompile(regexp.QuoteMeta(name) + `\s*=\s*["']([^"']+)["']`)
	}
	reKodikVInfoType = regexp.MustCompile(`vInfo\.type\s*=\s*'([^']+)'`)
	reKodikVInfoHash = regexp.MustCompile(`vInfo\.hash\s*=\s*'([^']+)'`)
	reKodikVInfoID   = regexp.MustCompile(`vInfo\.id\s*=\s*'([^']+)'`)
	reKodikPosURI    = regexp.MustCompile(`type\s*:\s*"POST"\s*,\s*url\s*:\s*atob\(\s*"([^"]+)"\s*\)`)
	reKodikQuality   = regexp.MustCompile(`^([0-9]+)p?$`)
)

func (k *Kodik) resolveLink(ctx context.Context, rawLink string) ([]kodikStream, error) {
	link := joinURL(k.playerHost, rawLink)
	if !isPlayableURL(link) {
		return nil, fmt.Errorf("kodik: некорректная ссылка плеера")
	}
	page, err := k.getText(ctx, link, "")
	if err != nil {
		return nil, err
	}
	scriptMatch := reKodikSingleScript.FindStringSubmatch(page)
	if len(scriptMatch) != 2 {
		scriptMatch = reKodikPlayerScript.FindStringSubmatch(page)
	}
	if len(scriptMatch) != 2 {
		scriptMatch = reKodikPlayerLink.FindStringSubmatch(page)
	}
	if len(scriptMatch) != 2 {
		return nil, fmt.Errorf("kodik: не найден скрипт плеера")
	}
	settings := page
	if start := strings.Index(page, "advertDebug"); start >= 0 {
		settingsStart := start + len("advertDebug")
		if end := strings.Index(page[settingsStart:], "preview-icons"); end > 0 {
			settings = page[settingsStart : settingsStart+end]
		}
	}
	flat := strings.NewReplacer("\n", "", "\r", "", "\t", "", " ", "").Replace(settings)
	cfg := kodikPlayerConfig{
		domain:  firstMatch(reKodikField("domain"), flat),
		dSign:   firstMatch(reKodikField("d_sign"), flat),
		pd:      firstMatch(reKodikField("pd"), flat),
		pdSign:  firstMatch(reKodikField("pd_sign"), flat),
		ref:     firstMatch(reKodikField("ref"), flat),
		refSign: firstMatch(reKodikField("ref_sign"), flat),
	}
	cfg.infoType = firstMatch(reKodikVInfoType, settings)
	cfg.hash = firstMatch(reKodikVInfoHash, settings)
	cfg.id = firstMatch(reKodikVInfoID, settings)
	if cfg.domain == "" {
		return nil, fmt.Errorf("kodik: не найдены параметры плеера")
	}
	scriptURL := k.playerHost + "/" + strings.TrimLeft(scriptMatch[1], "/")
	playerJS, err := k.getText(ctx, scriptURL, link)
	if err != nil {
		return nil, err
	}
	encodedURI := firstMatch(reKodikPosURI, playerJS)
	if encodedURI == "" {
		return nil, fmt.Errorf("kodik: не найден endpoint плеера")
	}
	decodedURI, err := decodeBase64Flexible(encodedURI)
	if err != nil || strings.TrimSpace(decodedURI) == "" {
		return nil, fmt.Errorf("kodik: некорректный endpoint плеера")
	}
	postURL := joinURL(k.playerHost, decodedURI)
	form := url.Values{}
	form.Set("d", cfg.domain)
	form.Set("d_sign", cfg.dSign)
	form.Set("pd", cfg.pd)
	form.Set("pd_sign", cfg.pdSign)
	form.Set("ref", cfg.ref)
	form.Set("ref_sign", cfg.refSign)
	form.Set("bad_user", "false")
	form.Set("cdn_is_working", "true")
	form.Set("type", cfg.infoType)
	form.Set("hash", cfg.hash)
	form.Set("id", cfg.id)
	form.Set("info", "{}")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	req.Header.Set("Referer", link)
	resp, err := k.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("kodik: POST плеера: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kodik: плеер HTTP %d", resp.StatusCode)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("kodik: ответ плеера: %w", err)
	}
	linksPayload := payload
	if rawLinks, ok := payload["links"]; ok && len(rawLinks) > 0 {
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(rawLinks, &nested); err == nil && len(nested) > 0 {
			linksPayload = nested
		}
	}
	var out []kodikStream
	for rawQuality, rawList := range linksPayload {
		match := reKodikQuality.FindStringSubmatch(strings.ToLower(strings.TrimSpace(rawQuality)))
		if len(match) != 2 {
			continue
		}
		var items []struct {
			Src string `json:"src"`
		}
		if err := json.Unmarshal(rawList, &items); err != nil {
			continue
		}
		for _, item := range items {
			src := decodeVariants(item.Src)[0]
			src = strings.TrimSpace(src)
			if src == "" {
				continue
			}
			if !strings.Contains(src, "manifest.m3u8") {
				shifted := rot18Letters(src)
				if decoded, err := decodeBase64Flexible(shifted); err == nil && decoded != "" {
					src = decoded
				}
			}
			src = joinURL(k.playerHost, src)
			if !isPlayableURL(src) {
				continue
			}
			out = append(out, kodikStream{
				quality:    normalizeQuality(match[1] + "p"),
				qualityRaw: match[1] + "p",
				url:        src,
			})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("kodik: плеер не вернул потоков")
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].qualityRaw > out[j].qualityRaw })
	return out, nil
}

func (k *Kodik) getText(ctx context.Context, rawURL, referer string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := k.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("kodik: запрос %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("kodik: %s HTTP %d", rawURL, resp.StatusCode)
	}
	return string(body), nil
}

func firstMatch(rx *regexp.Regexp, value string) string {
	match := rx.FindStringSubmatch(value)
	if len(match) >= 2 {
		return match[1]
	}
	return ""
}

func decodeBase64Flexible(raw string) (string, error) {
	clean := strings.NewReplacer("-", "+", "_", "/", " ", "", "\n", "", "\r", "").Replace(strings.TrimSpace(raw))
	if pad := (4 - len(clean)%4) % 4; pad > 0 {
		clean += strings.Repeat("=", pad)
	}
	data, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(clean, "="))
		if err != nil {
			return "", err
		}
	}
	return string(data), nil
}

func rot18Letters(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'A' && r <= 'Z':
			next := int(r) + 18
			if next > 'Z' {
				next -= 26
			}
			b.WriteRune(rune(next))
		case r >= 'a' && r <= 'z':
			next := int(r) + 18
			if next > 'z' {
				next -= 26
			}
			b.WriteRune(rune(next))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
