// Package nasa implements the NASA Image and Video Library metadata provider
// (images-api.nasa.gov, public-domain educational/documentary videos). Card
// ids are "nasa:<nasa_id>". Streams are resolved separately by the nasa
// balancer via /asset/{nasa_id}.
package nasa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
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
	defaultID         = "nasa"
	defaultShelfTitle = "NASA"
	defaultQuery      = "space"
	category          = "movies"
	mediaType         = "movie"
	userAgent         = "OmniCinema/0.4 (https://github.com/thodstein/omnicinema)"
	maxBodyBytes      = 8 << 20
	homeLimit         = videocards.HomeLimit
	maxKeywords       = 8
	maxNASAIDLength   = 200
)

// Options configures the NASA metadata provider. base_url, query,
// shelf_title and source_url_template come from the manifest entry.
type Options struct {
	ID                string
	BaseURL           string
	Query             string
	ShelfTitle        string
	SourceURLTemplate string
	HTTPClient        *http.Client
}

// Provider is a catalog.Provider backed by images-api.nasa.gov.
type Provider struct {
	id         string
	baseURL    string
	query      string
	shelfTitle string
	sourceTmpl string
	http       *http.Client
}

var (
	_ catalog.Provider     = (*Provider)(nil)
	_ catalog.HomeProvider = (*Provider)(nil)
)

// New creates the NASA metadata provider.
func New(opts Options) *Provider {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	shelfTitle := strings.TrimSpace(opts.ShelfTitle)
	if shelfTitle == "" {
		shelfTitle = defaultShelfTitle
	}
	query := strings.TrimSpace(opts.Query)
	if query == "" {
		query = defaultQuery
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	return &Provider{
		id:         id,
		baseURL:    strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		query:      query,
		shelfTitle: shelfTitle,
		sourceTmpl: strings.TrimSpace(opts.SourceURLTemplate),
		http:       httpClient,
	}
}

// ID implements catalog.Provider.
func (p *Provider) ID() string { return p.id }

// Categories implements catalog.Provider. NASA content is English-language
// educational media and never registered for the kids profile.
func (p *Provider) Categories() []string { return []string{category} }

type searchResponse struct {
	Collection struct {
		Items []struct {
			Href string `json:"href"`
			Data []struct {
				NASAID      string   `json:"nasa_id"`
				Title       string   `json:"title"`
				Description string   `json:"description"`
				DateCreated string   `json:"date_created"`
				MediaType   string   `json:"media_type"`
				Keywords    []string `json:"keywords"`
			} `json:"data"`
			Links []struct {
				Href   string `json:"href"`
				Rel    string `json:"rel"`
				Render string `json:"render"`
			} `json:"links"`
		} `json:"items"`
	} `json:"collection"`
}

// Search implements catalog.Provider via GET {base}/search?media_type=video&q=.
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("nasa: пустой поисковый запрос")
	}
	if p.baseURL == "" {
		return nil, errors.New("nasa: base_url не задан в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	values := url.Values{
		"media_type": {"video"},
		"q":          {query},
		"page_size":  {strconv.Itoa(limit)},
	}
	endpoint := p.baseURL + "/search?" + values.Encode()
	body, err := p.fetch(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var payload searchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("nasa: некорректный JSON: %w", err)
	}
	cards := make([]catalog.MediaCard, 0, limit)
	seen := make(map[string]bool, limit)
	for _, item := range payload.Collection.Items {
		if len(cards) >= limit {
			break
		}
		if len(item.Data) == 0 {
			continue
		}
		data := item.Data[0]
		id := strings.TrimSpace(data.NASAID)
		if id == "" || len(id) > maxNASAIDLength || strings.ContainsAny(id, "\r\n\x00") {
			continue
		}
		if strings.TrimSpace(data.MediaType) != "" && !strings.EqualFold(strings.TrimSpace(data.MediaType), "video") {
			continue
		}
		title := videocards.CleanTitle(data.Title)
		if title == "" {
			continue
		}
		key := "nasa:" + id
		if seen[key] {
			continue
		}
		seen[key] = true
		poster := ""
		for _, link := range item.Links {
			if candidate := encodeAssetURL(link.Href); candidate != "" {
				poster = candidate
				break
			}
		}
		cards = append(cards, catalog.MediaCard{
			ID:        key,
			MediaType: mediaType,
			Category:  category,
			Title:     title,
			Year:      videocards.ExtractYear(data.DateCreated),
			PosterURL: poster,
			Overview:  videocards.CleanOverview(data.Description),
			Genres:    cleanKeywords(data.Keywords),
			SourceURL: p.sourceURL(id),
		})
	}
	return cards, nil
}

// Home implements catalog.HomeProvider using the manifest query.
func (p *Provider) Home(ctx context.Context, categoryFilter string) ([]catalog.Shelf, error) {
	if categoryFilter != "" && categoryFilter != category {
		return nil, nil
	}
	if p.baseURL == "" {
		return nil, errors.New("nasa: base_url не задан в манифесте")
	}
	cards, err := p.Search(ctx, p.query, homeLimit)
	if err != nil {
		return nil, err
	}
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: p.id, Title: p.shelfTitle, Items: cards}}, nil
}

func (p *Provider) sourceURL(id string) string {
	escaped := url.PathEscape(id)
	if p.sourceTmpl != "" {
		candidate := videocards.RenderTemplate(p.sourceTmpl, map[string]string{"video_id": escaped})
		if videocards.IsHTTPURL(candidate) {
			return candidate
		}
	}
	if p.baseURL != "" {
		return p.baseURL + "/asset/" + escaped
	}
	return ""
}

func (p *Provider) fetch(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("nasa: некорректный запрос")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("nasa: запрос: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("nasa: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("nasa: чтение ответа: %w", err)
	}
	if len(body) > maxBodyBytes {
		return nil, errors.New("nasa: ответ слишком большой")
	}
	return body, nil
}

// encodeAssetURL percent-encodes the spaces NASA leaves in asset hrefs and
// validates the result.
func encodeAssetURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	encoded := strings.ReplaceAll(raw, " ", "%20")
	if !videocards.IsHTTPURL(encoded) {
		return ""
	}
	return encoded
}

func cleanKeywords(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		cleaned := strings.Join(strings.Fields(html.UnescapeString(strings.TrimSpace(value))), " ")
		if cleaned == "" {
			continue
		}
		key := strings.ToLower(cleaned)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cleaned)
		if len(out) >= maxKeywords {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
