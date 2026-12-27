package balancers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/providers/dailymotion"
	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// Dailymotion resolves playable HLS/MP4 streams for Dailymotion clips/concerts
// using the public player metadata endpoint declaratively configured via
// manifest provider `player_base_url`.
type Dailymotion struct {
	id         string
	playerBase string
	http       *http.Client
}

// Factory helpers.
func NewDailymotion(playerBase, id string, httpClient *http.Client) *Dailymotion {
	if strings.TrimSpace(id) == "" {
		id = "dailymotion"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Dailymotion{id: id, playerBase: strings.TrimRight(strings.TrimSpace(playerBase), "/"), http: httpClient}
}

var (
	_ streams.Balancer           = (*Dailymotion)(nil)
	_ streams.RequestBalancer    = (*Dailymotion)(nil)
	_ streams.ApplicableBalancer = (*Dailymotion)(nil)
)

// ID implements streams.Balancer.
func (d *Dailymotion) ID() string { return d.id }

// AppliesTo reports whether the request carries a Dailymotion video id/URL.
func (d *Dailymotion) AppliesTo(req streams.ResolveRequest) bool {
	return dailymotion.DailymotionID(req.MediaID, req.SourceURL) != ""
}

// Search implements streams.Balancer (Dailymotion requires media id/source URL).
func (d *Dailymotion) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return d.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer.
func (d *Dailymotion) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if d.playerBase == "" {
		return nil, fmt.Errorf("dailymotion: player_base_url не задан в манифесте")
	}
	videoID := dailymotion.DailymotionID(req.MediaID, req.SourceURL)
	if videoID == "" {
		// Inapplicable request: not a service failure (no circuit-breaker hit).
		return nil, nil
	}
	endpoint := d.playerBase + "/player/metadata/video/" + url.PathEscape(videoID)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	httpReq.Header.Set("Referer", d.playerBase+"/")
	resp, err := d.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("dailymotion: метаданные плеера: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("dailymotion: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Title     string `json:"title"`
		Qualities map[string][]struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"qualities"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("dailymotion: разбор метаданных: %w", err)
	}
	title := strings.TrimSpace(payload.Title)
	if title == "" {
		title = strings.TrimSpace(req.Title)
	}
	keys := make([]string, 0, len(payload.Qualities))
	for key := range payload.Qualities {
		keys = append(keys, key)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		if keys[i] == "auto" || keys[j] == "auto" {
			return keys[i] == "auto" && keys[j] != "auto"
		}
		return keys[i] > keys[j]
	})
	var options []streams.StreamOption
	seen := map[string]bool{}
	for _, key := range keys {
		for i, entry := range payload.Qualities[key] {
			playURL := strings.TrimSpace(entry.URL)
			if playURL == "" || !isPlayableURL(playURL) || seen[playURL] {
				continue
			}
			seen[playURL] = true
			quality := key
			if quality == "auto" || quality == "" {
				quality = qualityFromURL(playURL)
			}
			sourceID := fmt.Sprintf("%s:%s:%s:%d", d.id, videoID, key, i)
			if opt, ok := option(d.id, sourceID, title, quality, playURL, "", false); ok {
				options = append(options, opt)
			}
		}
	}
	if len(options) == 0 {
		return nil, nil
	}
	return options, nil
}
