package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Eporner is an isolated adult tube adapter backed by the public Eporner API
// v2 (/api/v2/video/search/). It returns metadata + embed URL; it is used only
// inside the Vault API and never participates in the general catalog.
type Eporner struct {
	id      string
	baseURL string
	origin  string
	http    *http.Client
}

var reEpornerID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// NewEporner creates the Eporner vault adapter; baseURL comes from manifest
// adult_vault_sources.tube_adapters[].base_url and is required.
func NewEporner(baseURL, id string, httpClient *http.Client) *Eporner {
	if strings.TrimSpace(id) == "" {
		id = "eporner_tube"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	origin := ""
	if parsed, err := url.Parse(baseURL); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		origin = parsed.Scheme + "://" + parsed.Host
	}
	return &Eporner{id: id, baseURL: baseURL, origin: origin, http: httpClient}
}

// ID implements Adapter.
func (e *Eporner) ID() string { return e.id }

type epornerThumb struct {
	Src string `json:"src"`
}

type epornerVideo struct {
	ID           string         `json:"id"`
	Title        string         `json:"title"`
	URL          string         `json:"url"`
	LengthSec    int            `json:"length_sec"`
	LengthMin    string         `json:"length_min"`
	Embed        string         `json:"embed"`
	DefaultThumb epornerThumb   `json:"default_thumb"`
	Thumbs       []epornerThumb `json:"thumbs"`
}

type epornerSearchResponse struct {
	Videos []epornerVideo `json:"videos"`
}

// Search implements Adapter via GET {base_url}/video/search/.
func (e *Eporner) Search(ctx context.Context, query string) ([]Item, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("Eporner: пустой поисковый запрос")
	}
	if e.baseURL == "" {
		return nil, fmt.Errorf("Eporner: base_url не задан в манифесте")
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("page", "1")
	params.Set("per_page", "30")
	params.Set("thumbsize", "medium")
	params.Set("order", "top")
	params.Set("format", "json")
	endpoint := e.baseURL + "/video/search/?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := e.http.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("Eporner: источник не ответил вовремя")
		}
		return nil, fmt.Errorf("Eporner: сетевая ошибка")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Eporner: HTTP %d", resp.StatusCode)
	}
	var payload epornerSearchResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("Eporner: некорректный JSON: %w", err)
	}
	items := make([]Item, 0, len(payload.Videos))
	for _, video := range payload.Videos {
		title := strings.TrimSpace(video.Title)
		id := strings.TrimSpace(video.ID)
		if title == "" || !reEpornerID.MatchString(id) {
			continue
		}
		thumb := strings.TrimSpace(video.DefaultThumb.Src)
		if thumb == "" && len(video.Thumbs) > 0 {
			thumb = strings.TrimSpace(video.Thumbs[0].Src)
		}
		if !isHTTPURL(thumb) {
			thumb = ""
		}
		embed := strings.TrimSpace(video.Embed)
		if !isHTTPURL(embed) {
			embed = ""
		}
		if embed == "" && e.origin != "" {
			embed = e.origin + "/embed/" + id + "/"
		}
		duration := video.LengthSec
		if duration == 0 && video.LengthMin != "" {
			parts := strings.SplitN(video.LengthMin, ":", 2)
			if len(parts) == 2 {
				m, _ := strconv.Atoi(parts[0])
				s, _ := strconv.Atoi(parts[1])
				duration = m*60 + s
			}
		}
		items = append(items, Item{
			ID:        "eporner:" + id,
			MediaType: "adult",
			Category:  "adult",
			Title:     title,
			Provider:  e.id,
			PosterURL: thumb,
			EmbedURL:  embed,
			Duration:  duration,
		})
	}
	return items, nil
}
