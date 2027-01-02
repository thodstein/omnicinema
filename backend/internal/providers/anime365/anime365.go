// Package anime365 implements the Smotret-Anime (anime365) metadata provider
// (rich Russian anime catalog with cross-ids). Card ids are "anime365:<id>".
// The public API is metadata-only: stream data-sources are empty for most
// titles, so streams are not resolved here.
package anime365

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/videocards"
)

const (
	defaultID         = "anime365"
	defaultShelfTitle = "Anime365"
	category          = "doramas"
	mediaType         = "dorama"
	userAgent         = "OmniCinema/0.4 (https://github.com/thodstein/omnicinema)"
	maxBodyBytes      = 8 << 20
	homeLimit         = videocards.HomeLimit
)

// Options configures the anime365 metadata provider. base_url comes from the
// manifest entry and may include the /api suffix (https://smotret-anime.online/api)
// or be the site root.
type Options struct {
	ID         string
	BaseURL    string
	ShelfTitle string
	HTTPClient *http.Client
}

// Provider is a catalog.Provider backed by the Smotret-Anime API.
type Provider struct {
	id         string
	apiBase    string
	siteBase   string
	shelfTitle string
	http       *http.Client
}

var (
	_ catalog.Provider     = (*Provider)(nil)
	_ catalog.HomeProvider = (*Provider)(nil)
)

// New creates the anime365 metadata provider.
func New(opts Options) *Provider {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	shelfTitle := strings.TrimSpace(opts.ShelfTitle)
	if shelfTitle == "" {
		shelfTitle = defaultShelfTitle
	}
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	apiBase, siteBase := resolveAPIBase(base)
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	return &Provider{
		id:         id,
		apiBase:    apiBase,
		siteBase:   siteBase,
		shelfTitle: shelfTitle,
		http:       httpClient,
	}
}

// resolveAPIBase splits the configured base_url into the API root (ending in
// /api) and the public site root used for catalog page URLs.
func resolveAPIBase(base string) (apiBase, siteBase string) {
	if base == "" {
		return "", ""
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return base, base
	}
	origin := parsed.Scheme + "://" + parsed.Host
	path := strings.TrimRight(parsed.Path, "/")
	apiPath := path + "/api"
	sitePath := path
	if strings.HasSuffix(strings.ToLower(path), "/api") {
		apiPath = path
		sitePath = path[:len(path)-len("/api")]
	}
	return origin + apiPath, origin + sitePath
}

// ID implements catalog.Provider.
func (p *Provider) ID() string { return p.id }

// Categories implements catalog.Provider. Anime365 is an anime/dorama source,
// never a kids provider.
func (p *Provider) Categories() []string { return []string{category} }

// flexFloat tolerates JSON numbers, numeric strings, null and -1 defaults.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(data []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if raw == "" || raw == "null" {
		*f = 0
		return nil
	}
	if value, err := strconv.ParseFloat(raw, 64); err == nil {
		*f = flexFloat(value)
		return nil
	}
	*f = 0
	return nil
}

// flexFlag tolerates JSON booleans, 0/1 numbers and their string forms.
type flexFlag bool

func (f *flexFlag) UnmarshalJSON(data []byte) error {
	raw := strings.ToLower(strings.Trim(strings.TrimSpace(string(data)), `"`))
	switch raw {
	case "1", "true", "yes":
		*f = true
	default:
		*f = false
	}
	return nil
}

type apiDescription struct {
	Source string `json:"source"`
	Value  string `json:"value"`
}

type apiGenre struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type apiSeries struct {
	ID     int      `json:"id"`
	Year   int      `json:"year"`
	Type   string   `json:"type"`
	Title  string   `json:"title"`
	URL    string   `json:"url"`
	Hentai flexFlag `json:"isHentai"`
	Titles struct {
		RU     string `json:"ru"`
		EN     string `json:"en"`
		Romaji string `json:"romaji"`
		JA     string `json:"ja"`
	} `json:"titles"`
	PosterURL      string           `json:"posterUrl"`
	PosterURLSmall string           `json:"posterUrlSmall"`
	Score          flexFloat        `json:"myAnimeListScore"`
	Descriptions   []apiDescription `json:"descriptions"`
	Genres         []apiGenre       `json:"genres"`
}

// Search implements catalog.Provider via GET {api}/series?query=&limit=.
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("anime365: пустой поисковый запрос")
	}
	if p.apiBase == "" {
		return nil, errors.New("anime365: base_url не задан в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	values := url.Values{}
	values.Set("query", query)
	values.Set("limit", strconv.Itoa(limit))
	series, err := p.fetchSeries(ctx, p.apiBase+"/series?"+values.Encode())
	if err != nil {
		return nil, err
	}
	return p.cardsFromSeries(series, limit), nil
}

// Home implements catalog.HomeProvider via GET {api}/series?limit=24&offset=0.
func (p *Provider) Home(ctx context.Context, categoryFilter string) ([]catalog.Shelf, error) {
	if categoryFilter != "" && categoryFilter != category {
		return nil, nil
	}
	if p.apiBase == "" {
		return nil, errors.New("anime365: base_url не задан в манифесте")
	}
	values := url.Values{}
	values.Set("limit", strconv.Itoa(homeLimit))
	values.Set("offset", "0")
	series, err := p.fetchSeries(ctx, p.apiBase+"/series?"+values.Encode())
	if err != nil {
		return nil, err
	}
	cards := p.cardsFromSeries(series, homeLimit)
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: p.id, Title: p.shelfTitle, Items: cards}}, nil
}

func (p *Provider) fetchSeries(ctx context.Context, endpoint string) ([]apiSeries, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("anime365: некорректный запрос")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("anime365: запрос: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("anime365: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("anime365: чтение ответа: %w", err)
	}
	if len(body) > maxBodyBytes {
		return nil, errors.New("anime365: ответ слишком большой")
	}
	var payload struct {
		Data []apiSeries `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("anime365: некорректный JSON: %w", err)
	}
	return payload.Data, nil
}

func (p *Provider) cardsFromSeries(series []apiSeries, limit int) []catalog.MediaCard {
	cards := make([]catalog.MediaCard, 0, limit)
	seen := make(map[int]bool, limit)
	for _, item := range series {
		if len(cards) >= limit {
			break
		}
		if item.ID <= 0 || bool(item.Hentai) || seen[item.ID] {
			continue
		}
		title := videocards.CleanTitle(firstNonEmpty(
			item.Titles.RU, item.Titles.EN, item.Titles.Romaji, item.Titles.JA, item.Title,
		))
		if title == "" {
			continue
		}
		original := videocards.CleanTitle(firstNonEmpty(item.Titles.EN, item.Titles.Romaji))
		if original == title {
			original = ""
		}
		poster := strings.TrimSpace(item.PosterURL)
		if !videocards.IsHTTPURL(poster) {
			poster = strings.TrimSpace(item.PosterURLSmall)
		}
		if !videocards.IsHTTPURL(poster) {
			poster = ""
		}
		seen[item.ID] = true
		card := catalog.MediaCard{
			ID:            "anime365:" + strconv.Itoa(item.ID),
			MediaType:     mediaType,
			Category:      category,
			Title:         title,
			OriginalTitle: original,
			Year:          item.Year,
			PosterURL:     poster,
			Overview:      firstOverview(item.Descriptions),
			Genres:        genreTitles(item.Genres),
			SourceURL:     p.catalogURL(item),
		}
		if score := float64(item.Score); score > 0 && score <= 10 {
			card.Rating = score
			card.RatingSource = "myanimelist"
		}
		cards = append(cards, card)
	}
	return cards
}

func (p *Provider) catalogURL(item apiSeries) string {
	if p.siteBase != "" {
		return p.siteBase + "/catalog/" + strconv.Itoa(item.ID)
	}
	if candidate := strings.TrimSpace(item.URL); videocards.IsHTTPURL(candidate) {
		return candidate
	}
	return ""
}

func firstOverview(descriptions []apiDescription) string {
	for _, description := range descriptions {
		if cleaned := videocards.CleanOverview(description.Value); cleaned != "" {
			return cleaned
		}
	}
	return ""
}

func genreTitles(genres []apiGenre) []string {
	out := make([]string, 0, len(genres))
	seen := make(map[string]bool, len(genres))
	for _, genre := range genres {
		title := videocards.CleanTitle(genre.Title)
		if title == "" {
			continue
		}
		key := strings.ToLower(title)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, title)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
