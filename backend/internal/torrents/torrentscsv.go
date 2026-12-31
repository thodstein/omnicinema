package torrents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	torrentsCSVDefaultID = "torrents_csv_public"
	torrentsCSVTracker   = "Torrents-CSV"
	torrentsCSVPageSize  = 20
	torrentsCSVCap       = 50
	torrentsCSVTimeout   = 12 * time.Second
)

// TorrentsCSVClient queries the public key-free Torrents-CSV search API
// (https://torrents-csv.com/service/search). Responses are JSON objects with a
// "torrents" array.
type TorrentsCSVClient struct {
	baseURL string
	id      string
	http    *http.Client
}

// NewTorrentsCSV creates a Torrents-CSV aggregator client. id comes from the
// manifest and is exposed through ID(); nil httpClient falls back to default
// transport behaviour.
func NewTorrentsCSV(baseURL, id string, httpClient *http.Client) *TorrentsCSVClient {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = torrentsCSVDefaultID
	}
	return &TorrentsCSVClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:      id,
		http:    transport.NewRedirectGuardedClient(httpClient),
	}
}

// ID implements Searcher.
func (c *TorrentsCSVClient) ID() string { return c.id }

type torrentsCSVResponse struct {
	Torrents []torrentsCSVItem `json:"torrents"`
}

type torrentsCSVItem struct {
	ID          int64  `json:"id"`
	InfoHash    string `json:"infohash"`
	Name        string `json:"name"`
	SizeBytes   int64  `json:"size_bytes"`
	CreatedUnix int64  `json:"created_unix"`
	Seeders     int    `json:"seeders"`
	Leechers    int    `json:"leechers"`
	Completed   int    `json:"completed"`
	ScrapedDate int64  `json:"scraped_date"`
}

// Search queries /service/search with size=20. Invalid info hashes are
// skipped, results are deduplicated by hash and capped at 50 entries. An empty
// torrents array is a successful empty result, not an error.
func (c *TorrentsCSVClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("Torrents-CSV: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("Torrents-CSV: base_url не задан")
	}
	params := url.Values{}
	params.Set("q", query)
	params.Set("size", fmt.Sprintf("%d", torrentsCSVPageSize))
	reqCtx, cancel := context.WithTimeout(ctx, torrentsCSVTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.baseURL+"/service/search?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("Torrents-CSV: %w", transport.SafeNetworkError(err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Torrents-CSV: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Torrents-CSV: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp, "Torrents-CSV")
	if err != nil {
		return nil, err
	}
	var payload torrentsCSVResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("Torrents-CSV: %w", err)
	}
	out := make([]Result, 0, len(payload.Torrents))
	seen := make(map[string]bool, len(payload.Torrents))
	for _, item := range payload.Torrents {
		hash := strings.ToLower(strings.TrimSpace(item.InfoHash))
		if !validInfoHash(hash) {
			continue
		}
		title := strings.TrimSpace(item.Name)
		if title == "" {
			continue
		}
		if seen[hash] {
			continue
		}
		seen[hash] = true
		publishDate := ""
		if item.CreatedUnix > 0 {
			publishDate = time.Unix(item.CreatedUnix, 0).UTC().Format(time.RFC3339)
		}
		seeders := item.Seeders
		if seeders < 0 {
			seeders = 0
		}
		out = append(out, Result{
			Title:       title,
			MagnetURI:   "magnet:?xt=urn:btih:" + hash + "&dn=" + url.QueryEscape(title),
			InfoHash:    hash,
			SizeBytes:   item.SizeBytes,
			Seeders:     seeders,
			Tracker:     torrentsCSVTracker,
			Category:    "",
			PublishDate: publishDate,
		})
		if len(out) >= torrentsCSVCap {
			break
		}
	}
	return out, nil
}

// validInfoHash reports whether raw is a 40-character hexadecimal BitTorrent
// info hash.
func validInfoHash(raw string) bool {
	if len(raw) != 40 {
		return false
	}
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		isHex := (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}
