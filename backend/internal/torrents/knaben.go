package torrents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	knabenDefaultID = "knaben_public"
	// Knaben API v2 stalls on some ISP routes when s > 20, so the page size
	// is fixed at the documented maximum.
	knabenPageSize = 20
	// Knaben category ids: 2000000 TV, 3000000 Movies, 6000000 Anime. The
	// explicit filter keeps adult/audio/software categories out of the
	// general resolve pipeline.
	knabenCategories = "2000000,3000000,6000000"
)

// KnabenClient queries the public key-free Knaben torrent meta-search API v2
// (https://api.knaben.org/v2/search). Responses are JSON, usually gzip
// compressed; the client must keep Go's transparent gzip handling enabled.
type KnabenClient struct {
	baseURL string
	id      string
	http    *http.Client
}

// NewKnaben creates a Knaben aggregator client. id comes from the manifest
// and is exposed through ID(); nil httpClient falls back to http.DefaultClient
// transport behaviour.
func NewKnaben(baseURL, id string, httpClient *http.Client) *KnabenClient {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = knabenDefaultID
	}
	return &KnabenClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:      id,
		http:    transport.NewRedirectGuardedClient(httpClient),
	}
}

// ID implements Searcher.
func (c *KnabenClient) ID() string { return c.id }

type knabenResponse struct {
	Hits []knabenHit `json:"hits"`
}

type knabenHit struct {
	Title       string `json:"title"`
	Hash        string `json:"hash"`
	MagnetURL   string `json:"magnetUrl"`
	Seeders     int    `json:"seeders"`
	LiveSeeders *int   `json:"liveSeeders"`
	Bytes       int64  `json:"bytes"`
	Category    string `json:"category"`
	Date        string `json:"date"`
	Tracker     string `json:"tracker"`
}

// Search queries /v2/search with title matching and seeders ordering. An
// empty hit list (e.g. Cyrillic queries are not indexed) is a successful
// empty result, not an error.
func (c *KnabenClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("Knaben: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("Knaben: base_url не задан")
	}
	params := url.Values{}
	params.Set("q", query)
	params.Set("sf", "title")
	params.Set("c", knabenCategories)
	params.Set("o", "seeders")
	params.Set("d", "desc")
	params.Set("s", strconv.Itoa(knabenPageSize))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v2/search?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("Knaben: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Knaben: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Knaben: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp, "Knaben")
	if err != nil {
		return nil, err
	}
	var payload knabenResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("Knaben: %w", err)
	}
	out := make([]Result, 0, len(payload.Hits))
	seen := make(map[string]bool, len(payload.Hits))
	for _, hit := range payload.Hits {
		title := strings.TrimSpace(hit.Title)
		if title == "" {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(hit.Hash))
		magnet := strings.TrimSpace(hit.MagnetURL)
		if !strings.HasPrefix(strings.ToLower(magnet), "magnet:?") {
			magnet = magnetFromHash(hash)
		}
		if magnet == "" {
			continue
		}
		if hash == "" {
			hash = infoHashFromMagnet(magnet)
		}
		if hash == "" {
			continue
		}
		dedupKey := "h:" + hash
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		seeders := hit.Seeders
		if hit.LiveSeeders != nil && *hit.LiveSeeders > seeders {
			seeders = *hit.LiveSeeders
		}
		if seeders < 0 {
			seeders = 0
		}
		tracker := strings.TrimSpace(hit.Tracker)
		if tracker == "" {
			tracker = "Knaben"
		}
		out = append(out, Result{
			Title:       title,
			MagnetURI:   magnet,
			InfoHash:    hash,
			SizeBytes:   hit.Bytes,
			Seeders:     seeders,
			Tracker:     tracker,
			Category:    strings.TrimSpace(hit.Category),
			PublishDate: strings.TrimSpace(hit.Date),
		})
	}
	return out, nil
}
