// Package balancers contains HTTP/HLS/MP4 balancer adapters that plug into the
// streams.Resolver fallback matrix (TZ §1 «HTTP-балансеры», M2.4).
package balancers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// ITunesPreview is a key-free direct-MP4 balancer backed by the public iTunes
// Search API: it returns official preview/trailer MP4 streams for movies, so the
// fallback matrix works end-to-end even without Kodik/Rezka/Collaps/Alloha keys
// or when torrents have too few seeders. The endpoint is declared in the
// manifest as `itunes_fallback` (no hardcoded third-party domains beyond it).
type ITunesPreview struct {
	id      string
	baseURL string
	http    *http.Client
}

// NewITunesPreview creates the preview balancer using the manifest base_url.
func NewITunesPreview(baseURL string, httpClient *http.Client) *ITunesPreview {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://itunes.apple.com"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &ITunesPreview{id: "itunes_preview", baseURL: strings.TrimRight(baseURL, "/"), http: httpClient}
}

// ID implements streams.Balancer.
func (b *ITunesPreview) ID() string { return b.id }

type previewResponse struct {
	Results []struct {
		TrackID     int64  `json:"trackId"`
		TrackName   string `json:"trackName"`
		ReleaseDate string `json:"releaseDate"`
		PreviewURL  string `json:"previewUrl"`
	} `json:"results"`
}

// Search implements streams.Balancer: returns playable MP4 preview streams.
func (b *ITunesPreview) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("itunes_preview: пустой запрос")
	}
	params := url.Values{}
	params.Set("term", query)
	params.Set("media", "movie")
	params.Set("entity", "movie")
	params.Set("country", "RU")
	params.Set("limit", "6")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+"/search?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := b.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("itunes_preview: HTTP %d", resp.StatusCode)
	}
	var payload previewResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("itunes_preview: %w", err)
	}
	options := make([]streams.StreamOption, 0, len(payload.Results))
	for _, item := range payload.Results {
		preview := strings.TrimSpace(item.PreviewURL)
		title := strings.TrimSpace(item.TrackName)
		if title == "" || !(strings.HasPrefix(preview, "https://") || strings.HasPrefix(preview, "http://")) {
			continue
		}
		options = append(options, streams.StreamOption{
			SourceID:     "itunes_preview:" + strconv.FormatInt(item.TrackID, 10),
			ProviderName: "itunes_preview",
			SourceType:   "mp4",
			Title:        title + " — трейлер",
			Quality:      "SD",
			PlayURL:      preview,
		})
	}
	return options, nil
}
