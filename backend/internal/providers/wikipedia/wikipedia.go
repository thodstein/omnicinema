// Package wikipedia implements a key-free metadata provider that searches
// Wikipedia (configured language) for film/series articles and enriches the
// results with Wikidata SPARQL claims: cross-reference IDs (IMDb, TMDB,
// Kinopoisk), release year, genres and descriptions.
package wikipedia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	defaultID         = "wikipedia_wikidata"
	defaultLimit      = 20
	maxWikiPages      = 10
	maxResponseBytes  = 8 << 20
	maxOverviewRunes  = 900
	maxGenres         = 8
	providerUserAgent = "OmniCinema-Hub/1.0 (+https://github.com/thodstein/omnicinema)"
	wikipediaAPIPath  = "/w/api.php"
	posterThumbWidth  = 400
)

var (
	reWikidataQID = regexp.MustCompile(`^Q\d+$`)
	reIMDBID      = regexp.MustCompile(`^tt\d{5,12}$`)
	reLanguage    = regexp.MustCompile(`^[a-z]{2,3}$`)
	reWikiTitle   = regexp.MustCompile(`(?i)\s*\((?:фильм|телесериал|мультфильм|сериал|аниме|мультсериал|кинофильм|film|television series|tv series|miniseries)[^)]*\)\s*$`)
)

var wikiSeriesInstances = map[string]bool{
	"Q5398426":   true, // television series
	"Q1259759":   true, // miniseries
	"Q63952888":  true, // anime television series
	"Q117467246": true, // animated television series
	"Q21191019":  true, // Japanese television series
}

var wikiMovieInstances = map[string]bool{
	"Q11424":  true, // film
	"Q24869":  true, // feature film
	"Q93204":  true, // documentary film
	"Q202866": true, // animated film
	"Q24862":  true, // short film
	"Q506240": true, // television film
	"Q842256": true, // musical film
}

// Options configures the Wikipedia/Wikidata metadata provider.
type Options struct {
	ID               string
	WikipediaBaseURL string
	WikidataURL      string
	Language         string
	HTTPClient       *http.Client
}

// Client is a catalog.Provider backed by Wikipedia search and Wikidata SPARQL.
type Client struct {
	id               string
	wikipediaBaseURL string
	wikidataURL      string
	language         string
	http             *http.Client
}

var _ catalog.Provider = (*Client)(nil)

// New creates the provider. Endpoints and language come from the manifest.
func New(opts Options) *Client {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	language := strings.ToLower(strings.TrimSpace(opts.Language))
	if !reLanguage.MatchString(language) {
		language = "ru"
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		id:               id,
		wikipediaBaseURL: strings.TrimRight(strings.TrimSpace(opts.WikipediaBaseURL), "/"),
		wikidataURL:      strings.TrimSpace(opts.WikidataURL),
		language:         language,
		http:             httpClient,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider. Wikipedia/Wikidata covers movies
// and TV series; cards carry no age rating, so the provider is not advertised
// for the Kids segment (fail-closed).
func (c *Client) Categories() []string { return []string{"movies", "series"} }

type wikiPage struct {
	PageID       int
	Title        string
	Index        int
	FullURL      string
	WikidataItem string
	PageImage    string
	ThumbnailURL string
	Extract      string
}

type wikiAPIResponse struct {
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
	Query struct {
		Pages map[string]struct {
			PageID    int    `json:"pageid"`
			Title     string `json:"title"`
			Index     int    `json:"index"`
			FullURL   string `json:"fullurl"`
			PageProps struct {
				WikidataItem string `json:"wikibase_item"`
				PageImage    string `json:"page_image"`
			} `json:"pageprops"`
			Thumbnail *struct {
				Source string `json:"source"`
			} `json:"thumbnail"`
			Extract string `json:"extract"`
		} `json:"pages"`
	} `json:"query"`
}

// Search implements catalog.Provider.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("wikipedia: пустой поисковый запрос")
	}
	if c.wikipediaBaseURL == "" || c.wikidataURL == "" {
		return nil, errors.New("wikipedia: не заданы wikipedia_base_url/wikidata_sparql_url")
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	searchLimit := limit
	if searchLimit < 5 {
		searchLimit = 5
	}
	if searchLimit > maxWikiPages {
		searchLimit = maxWikiPages
	}
	pages, err := c.searchWikipedia(ctx, query, searchLimit)
	if err != nil {
		return nil, err
	}
	pages = filterWikiPages(pages)
	if len(pages) == 0 {
		return nil, nil
	}
	items, err := c.fetchWikidata(ctx, pages)
	if err != nil {
		return nil, err
	}
	cards := make([]catalog.MediaCard, 0, len(pages))
	for _, page := range pages {
		item, ok := items[page.WikidataItem]
		if !ok {
			continue
		}
		card, ok := buildCard(page, item, c.wikipediaBaseURL)
		if !ok {
			continue
		}
		cards = append(cards, card)
		if len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

func (c *Client) searchWikipedia(ctx context.Context, query string, limit int) ([]wikiPage, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		pages, retryable, err := c.searchWikipediaOnce(ctx, query, limit)
		if err == nil {
			return pages, nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			return nil, err
		}
		// Wikimedia CirrusSearch occasionally answers "too busy"; brief
		// backoff keeps the metadata provider usable during search backend
		// overload without exceeding the caller deadline too aggressively.
		timer := time.NewTimer(time.Duration(150*(attempt+1)) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return nil, lastErr
}

func (c *Client) searchWikipediaOnce(ctx context.Context, query string, limit int) ([]wikiPage, bool, error) {
	values := url.Values{
		"action":       {"query"},
		"generator":    {"search"},
		"gsrsearch":    {query},
		"gsrlimit":     {strconv.Itoa(limit)},
		"gsrnamespace": {"0"},
		"prop":         {"pageprops|extracts|pageimages|info"},
		"exintro":      {"1"},
		"explaintext":  {"1"},
		"exsentences":  {"3"},
		"piprop":       {"thumbnail"},
		"pithumbsize":  {strconv.Itoa(posterThumbWidth)},
		"inprop":       {"url"},
		"ppprop":       {"wikibase_item|page_image"},
		"format":       {"json"},
		"redirects":    {"1"},
	}
	endpoint := c.wikipediaBaseURL + wikipediaAPIPath + "?" + values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, errors.New("wikipedia: некорректный запрос поиска")
	}
	req.Header.Set("User-Agent", providerUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("wikipedia: запрос не выполнен: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, true, fmt.Errorf("wikipedia: HTTP %d: превышен лимит запросов", resp.StatusCode)
		}
		return nil, resp.StatusCode >= 500, fmt.Errorf("wikipedia: ошибка HTTP %d", resp.StatusCode)
	}
	var payload wikiAPIResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&payload); err != nil {
		return nil, false, fmt.Errorf("wikipedia: некорректный JSON в ответе: %w", err)
	}
	if payload.Error != nil {
		code := strings.ToLower(payload.Error.Code)
		retryable := strings.Contains(code, "too-busy") || strings.Contains(code, "busy") || strings.Contains(code, "timeout")
		return nil, retryable, fmt.Errorf("wikipedia: ошибка API %s: %s", payload.Error.Code, payload.Error.Info)
	}
	pages := make([]wikiPage, 0, len(payload.Query.Pages))
	for _, page := range payload.Query.Pages {
		thumbnail := ""
		if page.Thumbnail != nil {
			thumbnail = strings.TrimSpace(page.Thumbnail.Source)
		}
		pages = append(pages, wikiPage{
			PageID:       page.PageID,
			Title:        strings.TrimSpace(page.Title),
			Index:        page.Index,
			FullURL:      strings.TrimSpace(page.FullURL),
			WikidataItem: strings.TrimSpace(page.PageProps.WikidataItem),
			PageImage:    strings.TrimSpace(page.PageProps.PageImage),
			ThumbnailURL: thumbnail,
			Extract:      page.Extract,
		})
	}
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })
	return pages, false, nil
}

func filterWikiPages(pages []wikiPage) []wikiPage {
	seen := map[string]bool{}
	out := make([]wikiPage, 0, len(pages))
	for _, page := range pages {
		if !reWikidataQID.MatchString(page.WikidataItem) || seen[page.WikidataItem] {
			continue
		}
		seen[page.WikidataItem] = true
		out = append(out, page)
	}
	return out
}

type sparqlValue struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type sparqlResponse struct {
	Results struct {
		Bindings []map[string]sparqlValue `json:"bindings"`
	} `json:"results"`
}

type wikidataItem struct {
	ID           string
	Label        string
	Description  string
	EnglishLabel string
	Instances    map[string]bool
	IMDB         string
	TMDBMovie    int
	TMDBTV       int
	KP           int
	Year         int
	Genres       []string
	genreSeen    map[string]bool
}

func (c *Client) fetchWikidata(ctx context.Context, pages []wikiPage) (map[string]wikidataItem, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		items, err := c.fetchWikidataOnce(ctx, pages)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		if len(items) > 0 {
			return items, nil
		}
		lastErr = errors.New("wikipedia: Wikidata вернула пустой ответ")
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, lastErr
}

func (c *Client) fetchWikidataOnce(ctx context.Context, pages []wikiPage) (map[string]wikidataItem, error) {
	values := make([]string, 0, len(pages))
	for _, page := range pages {
		values = append(values, "wd:"+page.WikidataItem)
	}
	language := c.language
	query := fmt.Sprintf(`SELECT ?item ?itemLabel ?itemDescription ?enLabel ?instance ?imdb ?tmdbMovie ?tmdbTv ?kp ?pub ?genreLabel WHERE {
  VALUES ?item { %s }
  OPTIONAL { ?item wdt:P31 ?instance }
  OPTIONAL { ?item wdt:P345 ?imdb }
  OPTIONAL { ?item wdt:P4947 ?tmdbMovie }
  OPTIONAL { ?item wdt:P4983 ?tmdbTv }
  OPTIONAL { ?item wdt:P2603 ?kp }
  OPTIONAL { ?item wdt:P577 ?pub }
  OPTIONAL { ?item wdt:P136 ?genre }
  OPTIONAL { ?item rdfs:label ?enLabel . FILTER(LANG(?enLabel) = "en") }
  SERVICE wikibase:label { bd:serviceParam wikibase:language "%s,en". }
}`, strings.Join(values, " "), language)
	params := url.Values{"query": {query}, "format": {"json"}}
	endpoint := appendURLQuery(c.wikidataURL, params)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("wikipedia: некорректный запрос Wikidata")
	}
	req.Header.Set("User-Agent", providerUserAgent)
	req.Header.Set("Accept", "application/sparql-results+json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("wikipedia: Wikidata недоступна: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("wikipedia: Wikidata HTTP %d", resp.StatusCode)
	}
	var payload sparqlResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("wikipedia: некорректный JSON Wikidata: %w", err)
	}
	items := make(map[string]wikidataItem)
	for _, binding := range payload.Results.Bindings {
		qid := entityID(binding["item"])
		if !reWikidataQID.MatchString(qid) {
			continue
		}
		item := items[qid]
		if item.ID == "" {
			item.ID = qid
			item.Instances = make(map[string]bool)
			item.genreSeen = make(map[string]bool)
		}
		if label := strings.TrimSpace(binding["itemLabel"].Value); label != "" && label != qid {
			item.Label = label
		}
		if description := strings.TrimSpace(binding["itemDescription"].Value); description != "" {
			item.Description = description
		}
		if enLabel := strings.TrimSpace(binding["enLabel"].Value); enLabel != "" {
			item.EnglishLabel = enLabel
		}
		if instance := entityID(binding["instance"]); reWikidataQID.MatchString(instance) {
			item.Instances[instance] = true
		}
		if imdb := strings.TrimSpace(binding["imdb"].Value); reIMDBID.MatchString(imdb) && item.IMDB == "" {
			item.IMDB = imdb
		}
		if value, err := strconv.Atoi(strings.TrimSpace(binding["tmdbMovie"].Value)); err == nil && value > 0 && item.TMDBMovie == 0 {
			item.TMDBMovie = value
		}
		if value, err := strconv.Atoi(strings.TrimSpace(binding["tmdbTv"].Value)); err == nil && value > 0 && item.TMDBTV == 0 {
			item.TMDBTV = value
		}
		if value, err := strconv.Atoi(strings.TrimSpace(binding["kp"].Value)); err == nil && value > 0 && item.KP == 0 {
			item.KP = value
		}
		if year := parseWikidataYear(binding["pub"].Value); year > 0 {
			if item.Year == 0 || year < item.Year {
				item.Year = year
			}
		}
		if genre := strings.TrimSpace(binding["genreLabel"].Value); genre != "" && !reWikidataQID.MatchString(genre) && !item.genreSeen[genre] {
			item.genreSeen[genre] = true
			item.Genres = append(item.Genres, genre)
		}
		items[qid] = item
	}
	return items, nil
}

func appendURLQuery(rawURL string, values url.Values) string {
	if strings.Contains(rawURL, "?") {
		return rawURL + "&" + values.Encode()
	}
	return rawURL + "?" + values.Encode()
}

func entityID(value sparqlValue) string {
	raw := strings.TrimSpace(value.Value)
	if idx := strings.LastIndex(raw, "/"); idx >= 0 {
		raw = raw[idx+1:]
	}
	return raw
}

func parseWikidataYear(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	raw = strings.TrimPrefix(raw, "+")
	for i := 0; i+4 <= len(raw); i++ {
		chunk := raw[i : i+4]
		if chunk[0] < '0' || chunk[0] > '9' {
			continue
		}
		allDigits := true
		for j := 0; j < 4; j++ {
			if raw[i+j] < '0' || raw[i+j] > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			continue
		}
		year, err := strconv.Atoi(chunk)
		if err == nil && year >= 1880 && year <= 2100 {
			return year
		}
		break
	}
	return 0
}

func classifyItem(item wikidataItem) (string, string, bool) {
	for instance := range item.Instances {
		if wikiSeriesInstances[instance] {
			return "series", "series", true
		}
	}
	for instance := range item.Instances {
		if wikiMovieInstances[instance] {
			return "movie", "movies", true
		}
	}
	return "", "", false
}

func buildCard(page wikiPage, item wikidataItem, wikipediaBaseURL string) (catalog.MediaCard, bool) {
	mediaType, category, ok := classifyItem(item)
	if !ok {
		return catalog.MediaCard{}, false
	}
	title := strings.TrimSpace(item.Label)
	if title == "" {
		title = cleanWikipediaTitle(page.Title)
	}
	if title == "" {
		return catalog.MediaCard{}, false
	}
	originalTitle := strings.TrimSpace(item.EnglishLabel)
	if strings.EqualFold(originalTitle, title) {
		originalTitle = ""
	}
	overview := cleanExtract(page.Extract)
	if overview == "" {
		overview = strings.TrimSpace(item.Description)
	}
	poster := strings.TrimSpace(page.ThumbnailURL)
	if poster == "" && page.PageImage != "" {
		poster = strings.TrimRight(wikipediaBaseURL, "/") + "/wiki/Special:FilePath/" + url.PathEscape(page.PageImage) + "?width=" + strconv.Itoa(posterThumbWidth)
	}
	if !isHTTPURL(poster) {
		poster = ""
	}
	card := catalog.MediaCard{
		ID:            "wikidata:" + item.ID,
		MediaType:     mediaType,
		Category:      category,
		Title:         title,
		OriginalTitle: originalTitle,
		Year:          item.Year,
		PosterURL:     poster,
		Overview:      overview,
		Genres:        limitGenres(item.Genres, maxGenres),
		SourceURL:     page.FullURL,
	}
	if item.IMDB != "" {
		imdb := item.IMDB
		card.IMDBID = &imdb
	}
	tmdb := item.TMDBMovie
	if mediaType == "series" {
		tmdb = item.TMDBTV
	}
	if tmdb > 0 {
		value := tmdb
		card.TMDBID = &value
	}
	if item.KP > 0 {
		value := item.KP
		card.KPID = &value
	}
	return card, true
}

func cleanWikipediaTitle(title string) string {
	cleaned := strings.TrimSpace(title)
	if idx := strings.LastIndex(cleaned, " ("); idx > 0 && strings.HasSuffix(cleaned, ")") {
		if reWikiTitle.MatchString(cleaned) {
			cleaned = strings.TrimSpace(cleaned[:idx])
		}
	}
	return cleaned
}

func cleanExtract(raw string) string {
	text := strings.Join(strings.Fields(raw), " ")
	if utf8.RuneCountInString(text) <= maxOverviewRunes {
		return text
	}
	runes := []rune(text)
	cut := string(runes[:maxOverviewRunes-1])
	if lastSpace := strings.LastIndex(cut, " "); lastSpace > maxOverviewRunes/2 {
		cut = cut[:lastSpace]
	}
	return strings.TrimSpace(cut) + "…"
}

func limitGenres(genres []string, max int) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(genres))
	for _, raw := range genres {
		genre := strings.TrimSpace(raw)
		if genre == "" || seen[strings.ToLower(genre)] {
			continue
		}
		seen[strings.ToLower(genre)] = true
		out = append(out, genre)
		if len(out) >= max {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}
