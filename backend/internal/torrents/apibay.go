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
	"time"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	apibayDefaultID = "apibay_public"
	apibayTracker   = "The Pirate Bay"
)

// ApibayClient queries The Pirate Bay's public JSON API (apibay.org).
// Responses are large gzip-compressed JSON; Go's transparent gzip handling
// (default http.Transport) must stay enabled, otherwise the download stalls.
type ApibayClient struct {
	baseURL string
	id      string
	http    *http.Client
}

// NewApibay creates an Apibay aggregator client. id comes from the manifest
// and is exposed through ID(); nil httpClient falls back to default transport.
func NewApibay(baseURL, id string, httpClient *http.Client) *ApibayClient {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = apibayDefaultID
	}
	return &ApibayClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:      id,
		http:    transport.NewRedirectGuardedClient(httpClient),
	}
}

// ID implements Searcher.
func (c *ApibayClient) ID() string { return c.id }

type apibayItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	InfoHash string `json:"info_hash"`
	Seeders  string `json:"seeders"`
	Size     string `json:"size"`
	Category string `json:"category"`
	Added    string `json:"added"`
}

// Search queries /q.php?q=<query>&cat=200 (all video categories). The API
// signals "no results" with a single sentinel row (id "0", all-zero hash);
// such rows are dropped and an empty slice is returned as a successful result.
func (c *ApibayClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("Apibay: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("Apibay: base_url не задан")
	}
	params := url.Values{}
	params.Set("q", query)
	params.Set("cat", "200")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/q.php?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("Apibay: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Apibay: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Apibay: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp, "Apibay")
	if err != nil {
		return nil, err
	}
	var items []apibayItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("Apibay: %w", err)
	}
	out := make([]Result, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		title := strings.TrimSpace(item.Name)
		hash := strings.ToLower(strings.TrimSpace(item.InfoHash))
		if title == "" || strings.TrimSpace(item.ID) == "0" || hash == "" || isZeroInfoHash(hash) {
			continue
		}
		if seen[hash] {
			continue
		}
		seen[hash] = true
		out = append(out, Result{
			Title:       title,
			MagnetURI:   "magnet:?xt=urn:btih:" + hash + "&dn=" + url.QueryEscape(title),
			InfoHash:    hash,
			SizeBytes:   parseInt64(item.Size),
			Seeders:     int(parseInt64(item.Seeders)),
			Tracker:     apibayTracker,
			Category:    apibayCategory(item.Category),
			PublishDate: apibayPublishDate(item.Added),
		})
	}
	return out, nil
}

// apibayCategory maps The Pirate Bay numeric categories to the normalized
// content classes (201/207/211 Movies HD/4K, 205 TV, plus 208 TV HD / 209 3D).
func apibayCategory(raw string) string {
	switch strings.TrimSpace(raw) {
	case "201", "202", "207", "209", "211":
		return "Movies"
	case "205", "208":
		return "TV"
	default:
		return ""
	}
}

// apibayPublishDate converts the unix timestamp string to RFC3339 (UTC) and
// keeps the raw value when it cannot be parsed.
func apibayPublishDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || seconds <= 0 {
		return raw
	}
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}

func parseInt64(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return value
}
