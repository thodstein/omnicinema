package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	hdvbProviderName              = "hdvb"
	hdvbBrowserUA                 = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	hdvbDefaultIframeReferer      = "https://movielab.one/"
	hdvbDefaultPlaylistHostPrefix = "vid11"
	hdvbMaxRecords                = 8
	hdvbMaxResponseBytes          = 16 << 20
)

var (
	reHDVBHref           = regexp.MustCompile(`"href"\s*:\s*"([^"]+)"`)
	reHDVBKey            = regexp.MustCompile(`"key"\s*:\s*"([^"]+)"`)
	reHDVBFile           = regexp.MustCompile(`"file"\s*:\s*"([^"]+)"`)
	reHDVBHost           = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{1,253}$`)
	reHDVBURL            = regexp.MustCompile(`https?://[^\s"'<>]+`)
	reHDVBPlaylistURL    = regexp.MustCompile(`(?i)https?://[^\s"']+\.m3u8[^\s"']*`)
	reHDVBKinopoiskTag   = regexp.MustCompile(`(?i)(?:kp|kinopoisk)[:_-](\d{1,12})`)
	reHDVBKinopoiskURL   = regexp.MustCompile(`(?i)kinopoisk\.ru/(?:film|series|tv)/[^/]*?(\d{1,12})`)
	reHDVBPlaylistFile   = regexp.MustCompile(`^[A-Za-z0-9._~+$!=-]+$`)
	reHDVBHLSResolution  = regexp.MustCompile(`(?i)RESOLUTION=(\d+)x(\d+)`)
	reHDVBSeasonNumber   = regexp.MustCompile(`\d+`)
	reHDVBNumericMediaID = regexp.MustCompile(`^\d{1,12}$`)
)

// HDVB is a balancer adapter for the HDVB catalog API (https://apivb.com)
// and the HDVB iframe playlist API. The API token comes from the env variable
// declared by token_env in the manifest (HDVB_TOKEN); without it the adapter
// is not registered by the Hub. Endpoints and request formats follow the
// current HdvbProvider implementation and were verified live (2026-12).
type HDVB struct {
	id                 string
	baseURL            string
	iframeReferer      string
	playlistHostPrefix string
	token              string
	http               *http.Client
	categories         []string
}

// NewHDVB creates an HDVB balancer adapter. baseURL, iframeReferer and
// playlistHostPrefix are declarative endpoints from sources.manifest.json;
// token is HDVB_TOKEN.
func NewHDVB(baseURL, iframeReferer, playlistHostPrefix, token, id string, httpClient *http.Client) *HDVB {
	if strings.TrimSpace(id) == "" {
		id = "hdvb_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	referer := strings.TrimSpace(iframeReferer)
	if referer == "" {
		referer = hdvbDefaultIframeReferer
	}
	prefix := strings.TrimSpace(playlistHostPrefix)
	if prefix == "" {
		prefix = hdvbDefaultPlaylistHostPrefix
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &HDVB{
		id:                 id,
		baseURL:            base,
		iframeReferer:      referer,
		playlistHostPrefix: prefix,
		token:              strings.TrimSpace(token),
		http:               newRedirectValidatingClient(httpClient, base),
	}
}

// ID implements streams.Balancer.
func (h *HDVB) ID() string { return h.id }

// SetCategories applies the declarative categories from the manifest.
func (h *HDVB) SetCategories(categories []string) {
	h.categories = normalizeCategories(categories)
}

// AppliesTo restricts HDVB to movie/series requests. Kids profile requests are
// always rejected (fail-closed): HDVB content is not age-verified.
func (h *HDVB) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if len(h.categories) > 0 {
		return categoryAllows(req, h.categories...)
	}
	return categoryAllows(req, "movies", "series")
}

// Search implements streams.Balancer.
func (h *HDVB) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return h.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type hdvbVideo struct {
	TitleRu     string  `json:"title_ru"`
	TitleEn     string  `json:"title_en"`
	Year        hdvbInt `json:"year"`
	KinopoiskID hdvbInt `json:"kinopoisk_id"`
	Translator  string  `json:"translator"`
	Token       string  `json:"token"`
	Type        string  `json:"type"`
	IframeURL   string  `json:"iframe_url"`
	Quality     string  `json:"quality"`
}

type hdvbFolder struct {
	ID      hdvbFlexString `json:"id"`
	Episode hdvbFlexString `json:"episode"`
	Title   string         `json:"title"`
	File    string         `json:"file"`
	Folder  []hdvbFolder   `json:"folder"`
}

type hdvbInt int

func (v *hdvbInt) UnmarshalJSON(data []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if raw == "" || raw == "null" {
		*v = 0
		return nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fmt.Errorf("hdvb: некорректное число %q", raw)
	}
	*v = hdvbInt(n)
	return nil
}

type hdvbFlexString string

func (v *hdvbFlexString) UnmarshalJSON(data []byte) error {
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
		*v = hdvbFlexString(s)
		return nil
	}
	*v = hdvbFlexString(strings.Trim(trimmed, `"`))
	return nil
}

type hdvbIframeInit struct {
	Href string
	Key  string
	File string
}

// SearchRequest implements streams.RequestBalancer.
func (h *HDVB) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if h.token == "" {
		return nil, errors.New("HDVB_TOKEN не задан")
	}
	if h.baseURL == "" {
		return nil, errors.New("hdvb: base_url не задан в манифесте")
	}
	records, err := h.findRecords(ctx, req)
	if err != nil {
		return nil, err
	}
	records = orderHDVBRecords(records, req)
	if len(records) == 0 {
		return nil, fmt.Errorf("hdvb: %w", streams.ErrNoMatch)
	}

	results := make([][]streams.StreamOption, len(records))
	errs := make([]error, len(records))
	var wg sync.WaitGroup
	for i := range records {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			options, err := h.resolveRecord(ctx, records[i], req, i)
			if err != nil {
				errs[i] = err
				return
			}
			results[i] = options
		}()
	}
	wg.Wait()

	seen := map[string]bool{}
	var options []streams.StreamOption
	for _, list := range results {
		for _, opt := range list {
			key := strings.ToLower(strings.TrimSpace(opt.PlayURL))
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			options = append(options, opt)
		}
	}
	if len(options) > 0 {
		return options, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(errs) > 0 {
		allNoMatch := true
		var messages []string
		for _, err := range errs {
			if err == nil {
				continue
			}
			if !errors.Is(err, streams.ErrNoMatch) {
				allNoMatch = false
			}
			if len(messages) < 3 {
				messages = append(messages, err.Error())
			}
		}
		if allNoMatch {
			return nil, fmt.Errorf("hdvb: %w", streams.ErrNoMatch)
		}
		if len(messages) > 0 {
			return nil, fmt.Errorf("hdvb: %s", strings.Join(messages, "; "))
		}
	}
	return nil, fmt.Errorf("hdvb: %w", streams.ErrNoMatch)
}

// findRecords locates the HDVB card(s) for the request: by explicit Kinopoisk
// id (MediaID "kp:301" / kinopoisk.ru link) or through the title search API.
func (h *HDVB) findRecords(ctx context.Context, req streams.ResolveRequest) ([]hdvbVideo, error) {
	if kp := hdvbKinopoiskID(req); kp != "" {
		records, err := h.fetchByKinopoisk(ctx, kp)
		if err != nil {
			return nil, err
		}
		matched := filterHDVBRecords(records, req, kp)
		if len(matched) == 0 {
			return nil, fmt.Errorf("hdvb: %w", streams.ErrNoMatch)
		}
		return matched, nil
	}
	var lastErr error
	anySuccess := false
	for _, query := range uniqueNonEmpty(req.Title, req.OriginalTitle) {
		records, err := h.searchByTitle(ctx, query)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		anySuccess = true
		matched := filterHDVBRecords(records, req, "")
		if len(matched) == 0 {
			continue
		}
		kp := firstHDVBKinopoiskID(matched)
		if kp == "" {
			return matched, nil
		}
		full, fetchErr := h.fetchByKinopoisk(ctx, kp)
		if fetchErr != nil || len(full) == 0 {
			if fetchErr != nil && ctx.Err() != nil {
				return nil, fetchErr
			}
			return matched, nil
		}
		if filtered := filterHDVBRecords(full, req, kp); len(filtered) > 0 {
			return filtered, nil
		}
		return matched, nil
	}
	if lastErr != nil && !anySuccess {
		return nil, lastErr
	}
	return nil, fmt.Errorf("hdvb: %w", streams.ErrNoMatch)
}

func (h *HDVB) searchByTitle(ctx context.Context, title string) ([]hdvbVideo, error) {
	endpoint := h.baseURL + "/api/videos.json?" + url.Values{
		"token": {h.token},
		"title": {title},
	}.Encode()
	return h.fetchVideos(ctx, endpoint)
}

func (h *HDVB) fetchByKinopoisk(ctx context.Context, kp string) ([]hdvbVideo, error) {
	endpoint := h.baseURL + "/api/videos.json?" + url.Values{
		"token": {h.token},
		"id_kp": {kp},
	}.Encode()
	return h.fetchVideos(ctx, endpoint)
}

func (h *HDVB) fetchVideos(ctx context.Context, endpoint string) ([]hdvbVideo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("hdvb: некорректный запрос к API")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := h.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hdvb: API-запрос не выполнен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, hdvbMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("hdvb: чтение ответа API: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hdvb: API HTTP %d", resp.StatusCode)
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	if !strings.HasPrefix(trimmed, "[") {
		return nil, errors.New("hdvb: неожиданный формат ответа API")
	}
	var records []hdvbVideo
	if err := json.Unmarshal([]byte(trimmed), &records); err != nil {
		return nil, fmt.Errorf("hdvb: разбор ответа API: %w", err)
	}
	return records, nil
}

func hdvbKinopoiskID(req streams.ResolveRequest) string {
	for _, raw := range []string{strings.TrimSpace(req.MediaID), strings.TrimSpace(req.SourceURL)} {
		if raw == "" {
			continue
		}
		if m := reHDVBKinopoiskTag.FindStringSubmatch(raw); len(m) == 2 {
			return m[1]
		}
		if strings.HasPrefix(strings.ToLower(raw), "http") {
			if m := reHDVBKinopoiskURL.FindStringSubmatch(raw); len(m) == 2 {
				return m[1]
			}
			continue
		}
		if reHDVBNumericMediaID.MatchString(raw) && strings.EqualFold(strings.TrimSpace(req.MediaID), raw) && strings.TrimSpace(req.SourceURL) == "" {
			return raw
		}
	}
	return ""
}

func filterHDVBRecords(records []hdvbVideo, req streams.ResolveRequest, kpFilter string) []hdvbVideo {
	out := make([]hdvbVideo, 0, len(records))
	for _, rec := range records {
		if kpFilter != "" && rec.KinopoiskID != 0 && strconv.Itoa(int(rec.KinopoiskID)) != kpFilter {
			continue
		}
		if strings.TrimSpace(rec.IframeURL) == "" || strings.TrimSpace(rec.Token) == "" {
			continue
		}
		if req.Title != "" || req.OriginalTitle != "" {
			if !titlesMatch(rec.TitleRu, req.Title, req.OriginalTitle) &&
				!titlesMatch(rec.TitleEn, req.Title, req.OriginalTitle) {
				continue
			}
		}
		if req.Year > 0 && rec.Year > 0 && absInt(int(rec.Year)-req.Year) > 1 {
			continue
		}
		recType := strings.ToLower(strings.TrimSpace(rec.Type))
		if (req.Season > 0 || req.Episode > 0) && recType != "" && recType != "serial" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(req.Category), "series") && recType == "movie" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(req.Category), "movies") && recType == "serial" {
			continue
		}
		out = append(out, rec)
	}
	return out
}

func firstHDVBKinopoiskID(records []hdvbVideo) string {
	for _, rec := range records {
		if rec.KinopoiskID > 0 {
			return strconv.Itoa(int(rec.KinopoiskID))
		}
	}
	return ""
}

func orderHDVBRecords(records []hdvbVideo, req streams.ResolveRequest) []hdvbVideo {
	seen := map[string]bool{}
	deduped := make([]hdvbVideo, 0, len(records))
	for _, rec := range records {
		key := strings.ToLower(strings.TrimSpace(rec.Translator)) + "|" +
			strings.ToLower(strings.TrimSpace(rec.Quality)) + "|" +
			strings.ToLower(strings.TrimSpace(rec.Type))
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, rec)
	}
	preferred := strings.ToLower(strings.TrimSpace(req.PreferredStudio))
	rank := func(rec hdvbVideo) int {
		score := 0
		translator := strings.ToLower(strings.TrimSpace(rec.Translator))
		if preferred != "" && translator != "" {
			if titlesMatch(rec.Translator, req.PreferredStudio) || strings.Contains(translator, preferred) {
				score += 1000
			}
		}
		score += hdvbTranslatorRank(translator)
		score += hdvbQualityRank(rec.Quality)
		return score
	}
	sort.SliceStable(deduped, func(i, j int) bool { return rank(deduped[i]) > rank(deduped[j]) })
	if len(deduped) > hdvbMaxRecords {
		deduped = deduped[:hdvbMaxRecords]
	}
	return deduped
}

func hdvbTranslatorRank(translator string) int {
	switch {
	case strings.Contains(translator, "лиценз"):
		return 100
	case strings.Contains(translator, "дубл"):
		return 90
	case strings.Contains(translator, "многоголос"):
		return 70
	case strings.Contains(translator, "проф"):
		return 60
	case strings.Contains(translator, "субтитр"):
		return 10
	case translator != "":
		return 40
	default:
		return 30
	}
}

func hdvbQualityRank(quality string) int {
	q := strings.ToLower(strings.TrimSpace(quality))
	switch {
	case strings.Contains(q, "web-dl") || strings.Contains(q, "webdl"):
		return 60
	case strings.Contains(q, "bluray") || strings.Contains(q, "bdrip"):
		return 50
	case strings.Contains(q, "webrip") || strings.Contains(q, "web"):
		return 40
	case strings.Contains(q, "hdrip"):
		return 30
	case strings.Contains(q, "ts") || strings.Contains(q, "tc") || strings.Contains(q, "cam"):
		return 10
	case q != "":
		return 20
	default:
		return 25
	}
}

func (h *HDVB) resolveRecord(ctx context.Context, rec hdvbVideo, req streams.ResolveRequest, index int) ([]streams.StreamOption, error) {
	iframeURL, err := validateEmbedURL(rec.IframeURL, h.baseURL)
	if err != nil {
		return nil, fmt.Errorf("hdvb: %w", err)
	}
	parsedIframe, err := url.Parse(iframeURL)
	if err != nil || parsedIframe.Host == "" {
		return nil, errors.New("hdvb: некорректная iframe-ссылка")
	}
	origin := parsedIframe.Scheme + "://" + parsedIframe.Host
	html, err := h.getText(ctx, http.MethodGet, iframeURL, map[string]string{
		"User-Agent":      hdvbBrowserUA,
		"Referer":         h.iframeReferer,
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "ru-RU,ru;q=0.9,en;q=0.8",
	})
	if err != nil {
		return nil, err
	}
	init, err := extractHDVBInit(html)
	if err != nil {
		return nil, err
	}
	playlistHeaders := map[string]string{
		"User-Agent":    hdvbBrowserUA,
		"Accept":        "*/*",
		"Origin":        origin,
		"Referer":       origin + "/",
		"x-csrf-token":  init.Key,
		"Cache-Control": "no-cache",
	}
	playlistURL, err := h.buildPlaylistURL(init.Href, init.File)
	if err != nil {
		return nil, err
	}
	payload, err := h.getText(ctx, http.MethodPost, playlistURL, playlistHeaders)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(rec.Type), "serial") || strings.HasPrefix(strings.TrimSpace(payload), "[") {
		return h.resolveSerialRecord(ctx, rec, payload, init, origin, playlistHeaders, req, index)
	}
	playURL, err := h.resolvePlaylistPlayURL(ctx, payload, init, playlistHeaders)
	if err != nil {
		return nil, err
	}
	return h.buildOption(ctx, rec, playURL, origin, req, index, 0, 0)
}

func (h *HDVB) resolveSerialRecord(
	ctx context.Context,
	rec hdvbVideo,
	payload string,
	init hdvbIframeInit,
	origin string,
	playlistHeaders map[string]string,
	req streams.ResolveRequest,
	index int,
) ([]streams.StreamOption, error) {
	var seasons []hdvbFolder
	trimmed := strings.TrimSpace(payload)
	if err := json.Unmarshal([]byte(trimmed), &seasons); err != nil {
		// Some serial records resolve straight to an HLS URL.
		if playURL, playErr := h.resolvePlaylistPlayURL(ctx, payload, init, playlistHeaders); playErr == nil {
			return h.buildOption(ctx, rec, playURL, origin, req, index, 0, 0)
		}
		return nil, errors.New("hdvb: некорректный список серий")
	}
	season, episode, episodeFolder, err := pickHDVBSeasonEpisode(seasons, req)
	if err != nil {
		return nil, err
	}
	voice, ok := pickHDVBVoice(episodeFolder.Folder, rec.Translator)
	if !ok {
		return nil, errors.New("hdvb: не найдена озвучка серии")
	}
	file := normalizeHDVDFile(voice.File)
	if file == "" {
		return nil, errors.New("hdvb: пустой файл серии")
	}
	episodePlaylistURL, err := h.buildPlaylistURL(init.Href, file)
	if err != nil {
		return nil, err
	}
	episodePayload, err := h.getText(ctx, http.MethodPost, episodePlaylistURL, playlistHeaders)
	if err != nil {
		return nil, err
	}
	playURL, err := h.resolvePlaylistPlayURL(ctx, episodePayload, init, playlistHeaders)
	if err != nil {
		return nil, err
	}
	return h.buildOption(ctx, rec, playURL, origin, req, index, season, episode)
}

func pickHDVBSeasonEpisode(seasons []hdvbFolder, req streams.ResolveRequest) (int, int, hdvbFolder, error) {
	if len(seasons) == 0 {
		return 0, 0, hdvbFolder{}, fmt.Errorf("hdvb: у сериала нет сезонов: %w", streams.ErrNoMatch)
	}
	type seasonEntry struct {
		number int
		folder hdvbFolder
	}
	entries := make([]seasonEntry, 0, len(seasons))
	for _, season := range seasons {
		number := hdvbFolderNumber(season.ID, season.Title)
		if number <= 0 {
			continue
		}
		entries = append(entries, seasonEntry{number: number, folder: season})
	}
	if len(entries) == 0 {
		return 0, 0, hdvbFolder{}, fmt.Errorf("hdvb: у сериала нет сезонов: %w", streams.ErrNoMatch)
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].number < entries[j].number })
	chosenSeason := entries[0]
	if req.Season > 0 {
		found := false
		for _, entry := range entries {
			if entry.number == req.Season {
				chosenSeason = entry
				found = true
				break
			}
		}
		if !found {
			return 0, 0, hdvbFolder{}, fmt.Errorf("hdvb: сезон %d не найден: %w", req.Season, streams.ErrNoMatch)
		}
	}
	type episodeEntry struct {
		number int
		folder hdvbFolder
	}
	episodes := make([]episodeEntry, 0, len(chosenSeason.folder.Folder))
	for _, episode := range chosenSeason.folder.Folder {
		number := hdvbEpisodeNumber(episode)
		if number <= 0 {
			continue
		}
		episodes = append(episodes, episodeEntry{number: number, folder: episode})
	}
	if len(episodes) == 0 {
		return 0, 0, hdvbFolder{}, fmt.Errorf("hdvb: в сезоне %d нет серий: %w", chosenSeason.number, streams.ErrNoMatch)
	}
	sort.SliceStable(episodes, func(i, j int) bool { return episodes[i].number < episodes[j].number })
	chosenEpisode := episodes[0]
	if req.Episode > 0 {
		found := false
		for _, entry := range episodes {
			if entry.number == req.Episode {
				chosenEpisode = entry
				found = true
				break
			}
		}
		if !found {
			return 0, 0, hdvbFolder{}, fmt.Errorf("hdvb: серия %d не найдена: %w", req.Episode, streams.ErrNoMatch)
		}
	}
	return chosenSeason.number, chosenEpisode.number, chosenEpisode.folder, nil
}

func hdvbFolderNumber(id hdvbFlexString, title string) int {
	if n, err := strconv.Atoi(strings.TrimSpace(string(id))); err == nil && n > 0 {
		return n
	}
	if digits := reHDVBSeasonNumber.FindString(strings.TrimSpace(string(id))); digits != "" {
		if n, err := strconv.Atoi(digits); err == nil && n > 0 {
			return n
		}
	}
	if digits := reHDVBSeasonNumber.FindString(title); digits != "" {
		if n, err := strconv.Atoi(digits); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func hdvbEpisodeNumber(folder hdvbFolder) int {
	if n, err := strconv.Atoi(strings.TrimSpace(string(folder.Episode))); err == nil && n > 0 {
		return n
	}
	if id := strings.TrimSpace(string(folder.ID)); id != "" {
		parts := strings.Split(id, "-")
		if len(parts) > 1 {
			if n, err := strconv.Atoi(parts[len(parts)-1]); err == nil && n > 0 {
				return n
			}
		}
		if digits := reHDVBSeasonNumber.FindString(id); digits != "" {
			if n, err := strconv.Atoi(digits); err == nil && n > 0 {
				return n
			}
		}
	}
	if digits := reHDVBSeasonNumber.FindString(folder.Title); digits != "" {
		if n, err := strconv.Atoi(digits); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func pickHDVBVoice(voices []hdvbFolder, translator string) (hdvbFolder, bool) {
	wanted := strings.TrimSpace(translator)
	if wanted != "" {
		lowerWanted := strings.ToLower(wanted)
		for _, voice := range voices {
			if strings.TrimSpace(voice.File) == "" {
				continue
			}
			lowerTitle := strings.ToLower(strings.TrimSpace(voice.Title))
			if titlesMatch(voice.Title, wanted) ||
				strings.EqualFold(lowerTitle, lowerWanted) ||
				(lowerTitle != "" && strings.Contains(lowerWanted, lowerTitle)) ||
				strings.Contains(lowerTitle, lowerWanted) {
				return voice, true
			}
		}
	}
	for _, voice := range voices {
		if normalizeHDVDFile(voice.File) != "" {
			return voice, true
		}
	}
	return hdvbFolder{}, false
}

func (h *HDVB) resolvePlaylistPlayURL(ctx context.Context, payload string, init hdvbIframeInit, playlistHeaders map[string]string) (string, error) {
	current := payload
	for attempt := 0; attempt < 2; attempt++ {
		playURL, nestedFile := parseHDVBPlayResponse(current)
		if playURL != "" {
			validated, err := validateEmbedURL(playURL, h.baseURL)
			if err != nil {
				return "", fmt.Errorf("hdvb: %w", err)
			}
			return validated, nil
		}
		if nestedFile == "" {
			break
		}
		file := normalizeHDVDFile(nestedFile)
		if file == "" {
			break
		}
		playlistURL, err := h.buildPlaylistURL(init.Href, file)
		if err != nil {
			return "", err
		}
		next, err := h.getText(ctx, http.MethodPost, playlistURL, playlistHeaders)
		if err != nil {
			return "", err
		}
		current = next
	}
	return "", errors.New("hdvb: плеер не вернул m3u8-ссылку")
}

func parseHDVBPlayResponse(payload string) (playURL string, nestedFile string) {
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return "", ""
	}
	if strings.HasPrefix(trimmed, `"`) {
		var decoded string
		if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
			trimmed = strings.TrimSpace(decoded)
		}
	}
	if strings.Contains(trimmed, ".m3u8") {
		if match := reHDVBPlaylistURL.FindString(trimmed); match != "" {
			return match, ""
		}
		if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
			if match := reHDVBURL.FindString(trimmed); match != "" {
				return match, ""
			}
		}
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		if match := reHDVBURL.FindString(trimmed); match != "" {
			return strings.TrimSpace(match), ""
		}
	}
	if match := reHDVBFile.FindStringSubmatch(trimmed); len(match) == 2 {
		return "", strings.TrimSpace(match[1])
	}
	return "", ""
}

func (h *HDVB) buildOption(
	ctx context.Context,
	rec hdvbVideo,
	playURL string,
	origin string,
	req streams.ResolveRequest,
	index, season, episode int,
) ([]streams.StreamOption, error) {
	streamHeaders := map[string]string{
		"Origin":     origin,
		"Referer":    origin + "/",
		"User-Agent": hdvbBrowserUA,
		"Accept":     "*/*",
	}
	masterURL, probeQuality, err := h.probeMasterPlaylist(ctx, playURL, streamHeaders)
	if err != nil {
		return nil, err
	}
	quality := probeQuality
	if quality == "" || quality == "Auto" {
		quality = normalizeQuality(rec.Quality)
	}
	if quality == "" || quality == "Auto" {
		quality = "Auto"
	}
	baseTitle := firstNonEmpty(rec.TitleRu, rec.TitleEn, req.Title, req.OriginalTitle)
	if season > 0 && episode > 0 {
		baseTitle = fmt.Sprintf("%s — сезон %d, серия %d", baseTitle, season, episode)
	}
	sourceID := fmt.Sprintf("%s:%d:%d:%s", h.id, int(rec.KinopoiskID), index, quality)
	if season > 0 && episode > 0 {
		sourceID += fmt.Sprintf(":s%d:e%d", season, episode)
	}
	hasRUSubs := strings.Contains(strings.ToLower(rec.Translator), "субтитр")
	opt, ok := option(hdvbProviderName, sourceID, baseTitle, quality, masterURL, rec.Translator, hasRUSubs)
	if !ok {
		return nil, errors.New("hdvb: некорректная ссылка потока")
	}
	opt.SourceType = "hls"
	opt.Headers = streamHeaders
	return []streams.StreamOption{opt}, nil
}

func (h *HDVB) probeMasterPlaylist(ctx context.Context, playURL string, headers map[string]string) (string, string, error) {
	if _, err := validateEmbedURL(playURL, h.baseURL); err != nil {
		return "", "", fmt.Errorf("hdvb: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, playURL, nil)
	if err != nil {
		return "", "", errors.New("hdvb: некорректная ссылка на плейлист")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := h.http.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("hdvb: плейлист недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		if _, validateErr := validateEmbedURL(resp.Request.URL.String(), h.baseURL); validateErr != nil {
			return "", "", fmt.Errorf("hdvb: %w", validateErr)
		}
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return "", "", fmt.Errorf("hdvb: чтение плейлиста: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", "", fmt.Errorf("hdvb: плейлист HTTP %d", resp.StatusCode)
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(body), "\ufeff"))
	if !strings.HasPrefix(text, "#EXTM3U") {
		return "", "", errors.New("hdvb: плеер вернул не HLS-плейлист")
	}
	return playURL, hdvbQualityFromMaster(text), nil
}

// hdvbQualityFromMaster maps the master playlist resolutions to the API
// quality enum. HDVB encodes wide-aspect video (e.g. 1920x800 for 1080p), so
// the width is checked as well as the height.
func hdvbQualityFromMaster(playlist string) string {
	bestWidth, bestHeight := 0, 0
	for _, match := range reHDVBHLSResolution.FindAllStringSubmatch(playlist, -1) {
		if len(match) != 3 {
			continue
		}
		width, werr := strconv.Atoi(match[1])
		height, herr := strconv.Atoi(match[2])
		if werr != nil || herr != nil {
			continue
		}
		if width > bestWidth || (width == bestWidth && height > bestHeight) {
			bestWidth, bestHeight = width, height
		}
	}
	if bestWidth == 0 && bestHeight == 0 {
		return ""
	}
	switch {
	case bestWidth >= 3000 || bestHeight >= 2000:
		return "4K"
	case bestWidth >= 1900 || bestHeight >= 1000:
		return "1080p"
	case bestWidth >= 1200 || bestHeight >= 700:
		return "720p"
	default:
		return "SD"
	}
}

func (h *HDVB) getText(ctx context.Context, method, rawURL string, headers map[string]string) (string, error) {
	if _, err := validateEmbedURL(rawURL, h.baseURL); err != nil {
		return "", fmt.Errorf("hdvb: %w", err)
	}
	var bodyReader io.Reader
	if method == http.MethodPost {
		bodyReader = strings.NewReader("")
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return "", errors.New("hdvb: некорректный URL запроса")
	}
	for key, value := range headers {
		if strings.TrimSpace(value) != "" {
			req.Header.Set(key, value)
		}
	}
	resp, err := h.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("hdvb: запрос не выполнен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		if _, validateErr := validateEmbedURL(resp.Request.URL.String(), h.baseURL); validateErr != nil {
			return "", fmt.Errorf("hdvb: %w", validateErr)
		}
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, hdvbMaxResponseBytes))
	if readErr != nil {
		return "", fmt.Errorf("hdvb: чтение ответа: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("hdvb: запрос HTTP %d", resp.StatusCode)
	}
	return string(data), nil
}

func (h *HDVB) buildPlaylistURL(href, file string) (string, error) {
	href = strings.TrimSpace(href)
	file = normalizeHDVDFile(file)
	if href == "" || !reHDVBHost.MatchString(href) || strings.Contains(href, "..") ||
		!strings.Contains(href, ".") || net.ParseIP(href) != nil {
		return "", errors.New("hdvb: некорректный хост плейлиста")
	}
	if file == "" || len(file) > 4096 || !reHDVBPlaylistFile.MatchString(file) || strings.Contains(file, "..") {
		return "", errors.New("hdvb: некорректный файл плейлиста")
	}
	prefix := strings.TrimSpace(h.playlistHostPrefix)
	if prefix == "" {
		prefix = hdvbDefaultPlaylistHostPrefix
	}
	raw := "https://" + prefix + "." + href + "/playlist/" + file + ".txt"
	validated, err := validateEmbedURL(raw, h.baseURL)
	if err != nil {
		return "", fmt.Errorf("hdvb: %w", err)
	}
	return validated, nil
}

func extractHDVBInit(html string) (hdvbIframeInit, error) {
	if object := extractJSONObjectAfter(html, "p2aCon"); object != "" {
		var cfg struct {
			Href string `json:"href"`
			Key  string `json:"key"`
			File string `json:"file"`
		}
		if err := json.Unmarshal([]byte(object), &cfg); err == nil {
			init := hdvbIframeInit{
				Href: strings.TrimSpace(strings.ReplaceAll(cfg.Href, `\`, "")),
				Key:  strings.TrimSpace(strings.ReplaceAll(cfg.Key, `\`, "")),
				File: normalizeHDVDFile(cfg.File),
			}
			if init.Href != "" && init.Key != "" && init.File != "" {
				return init, nil
			}
		}
	}
	init := hdvbIframeInit{
		Href: strings.TrimSpace(strings.ReplaceAll(firstMatch(reHDVBHref, html), `\`, "")),
		Key:  strings.TrimSpace(strings.ReplaceAll(firstMatch(reHDVBKey, html), `\`, "")),
		File: normalizeHDVDFile(firstMatch(reHDVBFile, html)),
	}
	if init.Href == "" || init.Key == "" || init.File == "" {
		return hdvbIframeInit{}, errors.New("hdvb: embed-страница не содержит параметров плеера")
	}
	return init, nil
}

func extractJSONObjectAfter(text, marker string) string {
	idx := strings.Index(text, marker)
	if idx < 0 {
		return ""
	}
	rest := text[idx+len(marker):]
	openRel := strings.IndexByte(rest, '{')
	if openRel < 0 {
		return ""
	}
	start := idx + len(marker) + openRel
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(text); i++ {
		ch := text[i]
		if escaped {
			escaped = false
			continue
		}
		if inString && ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return text[start : i+1]
			}
		}
	}
	return ""
}

func normalizeHDVDFile(raw string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "")
	cleaned = strings.TrimSpace(cleaned)
	cleaned = strings.TrimPrefix(cleaned, "/playlist/")
	cleaned = strings.TrimSuffix(cleaned, ".txt")
	cleaned = strings.TrimLeft(cleaned, "/")
	return strings.TrimSpace(cleaned)
}

func safeNetworkError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		redacted := urlErr.URL
		if idx := strings.IndexByte(redacted, '?'); idx >= 0 {
			redacted = redacted[:idx]
		}
		return fmt.Errorf("%s %s: %v", urlErr.Op, redacted, urlErr.Err)
	}
	return err
}
