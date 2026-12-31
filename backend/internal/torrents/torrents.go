// Package torrents contains clients of the torrent aggregators configured in
// the manifest: Prowlarr (multi-indexer) and JacRed (RU/CIS pre-indexed cache).
package torrents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Result is a normalized torrent search hit.
type Result struct {
	Title       string
	MagnetURI   string
	InfoHash    string
	SizeBytes   int64
	Seeders     int
	Tracker     string
	Category    string
	PublishDate string
}

// Searcher is implemented by torrent aggregators.
type Searcher interface {
	ID() string
	Search(ctx context.Context, query string) ([]Result, error)
}

func magnetFromHash(hash string) string {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return ""
	}
	return "magnet:?xt=urn:btih:" + hash
}

// infoHashFromMagnet extracts the btih info hash from a magnet URI (lowercase).
func infoHashFromMagnet(magnet string) string {
	lower := strings.ToLower(magnet)
	idx := strings.Index(lower, "urn:btih:")
	if idx < 0 {
		return ""
	}
	rest := magnet[idx+len("urn:btih:"):]
	if end := strings.IndexAny(rest, "&"); end >= 0 {
		rest = rest[:end]
	}
	return strings.ToLower(strings.TrimSpace(rest))
}

// isZeroInfoHash reports whether an info hash is empty or all zeros (the
// "no results" sentinel used by Apibay).
func isZeroInfoHash(hash string) bool {
	hash = strings.TrimSpace(hash)
	return hash == "" || strings.Trim(hash, "0") == ""
}

// maxTorrentResponseBytes caps upstream torrent aggregator responses (16 MiB).
const maxTorrentResponseBytes = 16 << 20

// readLimitedBody reads the response body enforcing maxTorrentResponseBytes.
func readLimitedBody(resp *http.Response, label string) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTorrentResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: чтение ответа: %w", label, err)
	}
	if int64(len(body)) > maxTorrentResponseBytes {
		return nil, fmt.Errorf("%s: ответ превышает лимит %d МБ", label, maxTorrentResponseBytes>>20)
	}
	return body, nil
}

/* ------------------------------------------------------------------ Prowlarr */

// ProwlarrClient talks to the Prowlarr API v1 (X-Api-Key auth).
type ProwlarrClient struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// NewProwlarr creates a Prowlarr client.
func NewProwlarr(baseURL, apiKey string, httpClient *http.Client) *ProwlarrClient {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &ProwlarrClient{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"), apiKey: strings.TrimSpace(apiKey), http: httpClient}
}

// ID implements Searcher.
func (c *ProwlarrClient) ID() string { return "prowlarr_local" }

type prowlarrItem struct {
	Title       string `json:"title"`
	GUID        string `json:"guid"`
	Size        int64  `json:"size"`
	Seeders     int    `json:"seeders"`
	MagnetURL   string `json:"magnetUrl"`
	InfoHash    string `json:"infoHash"`
	Indexer     string `json:"indexer"`
	PublishDate string `json:"publishDate"`
	Categories  []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"categories"`
}

// Search queries /api/v1/search.
func (c *ProwlarrClient) Search(ctx context.Context, query string) ([]Result, error) {
	if c.baseURL == "" {
		return nil, fmt.Errorf("PROWLARR_URL не задан")
	}
	if c.apiKey == "" {
		return nil, fmt.Errorf("PROWLARR_API_KEY не задан")
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("limit", "50")
	params.Set("type", "search")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/search?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Prowlarr: HTTP %d", resp.StatusCode)
	}
	var items []prowlarrItem
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&items); err != nil {
		return nil, fmt.Errorf("Prowlarr: %w", err)
	}
	out := make([]Result, 0, len(items))
	for _, item := range items {
		magnet := strings.TrimSpace(item.MagnetURL)
		if magnet == "" {
			magnet = magnetFromHash(item.InfoHash)
		}
		if magnet == "" || strings.TrimSpace(item.Title) == "" {
			continue
		}
		category := ""
		if len(item.Categories) > 0 {
			category = item.Categories[0].Name
		}
		out = append(out, Result{
			Title:       item.Title,
			MagnetURI:   magnet,
			InfoHash:    strings.ToLower(strings.TrimSpace(item.InfoHash)),
			SizeBytes:   item.Size,
			Seeders:     item.Seeders,
			Tracker:     item.Indexer,
			Category:    category,
			PublishDate: item.PublishDate,
		})
	}
	return out, nil
}

/* ------------------------------------------------------------------ JacRed */

// JacRedClient talks to the local JacRed instance.
type JacRedClient struct {
	baseURL string
	http    *http.Client
}

// NewJacRed creates a JacRed client.
func NewJacRed(baseURL string, httpClient *http.Client) *JacRedClient {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &JacRedClient{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"), http: httpClient}
}

// ID implements Searcher.
func (c *JacRedClient) ID() string { return "jacred_local" }

type jacredItem struct {
	Name       string `json:"name"`
	Title      string `json:"title"`
	Magnet     string `json:"magnet"`
	Link       string `json:"link"`
	Size       int64  `json:"size"`
	SizeName   string `json:"sizeName"`
	Sid        int    `json:"sid"`
	Pir        int    `json:"pir"`
	Tracker    string `json:"tracker"`
	CreateTime string `json:"createTime"`
}

// Search queries /api/v1.0/torrents?search=….
func (c *JacRedClient) Search(ctx context.Context, query string) ([]Result, error) {
	if c.baseURL == "" {
		return nil, fmt.Errorf("JACRED_URL не задан")
	}
	params := url.Values{}
	params.Set("search", query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1.0/torrents?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("JacRed: HTTP %d", resp.StatusCode)
	}
	var items []jacredItem
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&items); err != nil {
		return nil, fmt.Errorf("JacRed: %w", err)
	}
	out := make([]Result, 0, len(items))
	for _, item := range items {
		title := strings.TrimSpace(item.Name)
		if title == "" {
			title = strings.TrimSpace(item.Title)
		}
		magnet := strings.TrimSpace(item.Magnet)
		if magnet == "" && strings.HasPrefix(item.Link, "magnet:") {
			magnet = item.Link
		}
		if title == "" || magnet == "" {
			continue
		}
		out = append(out, Result{
			Title:       title,
			MagnetURI:   magnet,
			SizeBytes:   item.Size,
			Seeders:     item.Sid,
			Tracker:     item.Tracker,
			PublishDate: item.CreateTime,
		})
	}
	return out, nil
}
