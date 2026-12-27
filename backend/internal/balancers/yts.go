package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/scoring"
	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// YTS is a torrent-source adapter backed by the public YTS JSON API
// (GET {base}/list_movies.json). The base URL comes from the manifest; no
// domains are hardcoded. It implements both streams.Balancer and
// streams.RequestBalancer and returns magnet StreamOptions.
type YTS struct {
	id      string
	baseURL string
	http    *http.Client
}

var (
	_ streams.Balancer           = (*YTS)(nil)
	_ streams.RequestBalancer    = (*YTS)(nil)
	_ streams.ApplicableBalancer = (*YTS)(nil)
)

type ytsListResponse struct {
	Status        string `json:"status"`
	StatusMessage string `json:"status_message"`
	Data          struct {
		MovieCount int        `json:"movie_count"`
		Movies     []ytsMovie `json:"movies"`
	} `json:"data"`
}

type ytsMovie struct {
	ID       int          `json:"id"`
	IMDBCode string       `json:"imdb_code"`
	Title    string       `json:"title"`
	Year     int          `json:"year"`
	Torrents []ytsTorrent `json:"torrents"`
}

type ytsTorrent struct {
	Hash      string `json:"hash"`
	Quality   string `json:"quality"`
	Type      string `json:"type"`
	Seeds     int    `json:"seeds"`
	Peers     int    `json:"peers"`
	SizeBytes int64  `json:"size_bytes"`
}

// NewYTS creates a YTS torrent adapter. baseURL comes from the manifest and is
// required; id defaults to "yts".
func NewYTS(baseURL, id string, httpClient *http.Client) *YTS {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "yts"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &YTS{
		id:      id,
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http:    httpClient,
	}
}

// ID implements streams.Balancer.
func (y *YTS) ID() string { return y.id }

// AppliesTo restricts YTS to movie requests: it never serves series, doramas,
// anime, clips or concerts, and skips requests with a season/episode.
func (y *YTS) AppliesTo(req streams.ResolveRequest) bool {
	category := strings.ToLower(strings.TrimSpace(req.Category))
	if category != "" && category != "all" && category != "movies" && category != "kids" {
		return false
	}
	if req.Season > 0 || req.Episode > 0 {
		return false
	}
	mediaID := strings.ToLower(strings.TrimSpace(req.MediaID))
	for _, prefix := range []string{
		"series:", "tvmaze:", "anilibria:", "anilist:", "kitsu:", "mdl:",
		"jikan:", "shikimori:", "dailymotion:", "feeds:", "ai:",
	} {
		if strings.HasPrefix(mediaID, prefix) {
			return false
		}
	}
	return true
}

// Search implements streams.Balancer by delegating to SearchRequest.
func (y *YTS) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return y.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer: it looks up movies by
// title on YTS and converts every torrent variant into a StreamOption.
func (y *YTS) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if y.baseURL == "" {
		return nil, errors.New("YTS: base_url не задан")
	}
	query := firstNonEmpty(req.OriginalTitle, req.Title)
	if query == "" {
		return nil, errors.New("YTS: пустой запрос")
	}
	params := url.Values{}
	params.Set("query_term", query)
	params.Set("limit", "10")
	params.Set("page", "1")
	endpoint := y.baseURL + "/list_movies.json?" + params.Encode()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("YTS: не удалось создать запрос: %w", err)
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "OmniCinema-Hub/1.0")

	started := time.Now()
	resp, err := y.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("YTS: запрос: %w", err)
	}
	latencyMS := int(time.Since(started).Milliseconds())
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, errors.New("YTS: HTTP 429: превышен лимит запросов")
		}
		return nil, fmt.Errorf("YTS: ошибка HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("YTS: чтение ответа: %w", err)
	}
	var payload ytsListResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("YTS: некорректный JSON: %w", err)
	}
	if payload.Status != "" && !strings.EqualFold(payload.Status, "ok") {
		if message := strings.TrimSpace(payload.StatusMessage); message != "" {
			return nil, fmt.Errorf("YTS: статус ответа %q: %s", payload.Status, message)
		}
		return nil, fmt.Errorf("YTS: статус ответа %q", payload.Status)
	}

	options := make([]streams.StreamOption, 0)
	seen := make(map[string]bool)
	imdbFilter := strings.TrimSpace(req.IMDBID)
	for _, movie := range payload.Data.Movies {
		if req.Year > 0 && movie.Year != req.Year {
			continue
		}
		if imdbFilter != "" && !strings.EqualFold(strings.TrimSpace(movie.IMDBCode), imdbFilter) {
			continue
		}
		title := strings.TrimSpace(movie.Title)
		if title == "" {
			title = query
		}
		for _, torrent := range movie.Torrents {
			hash := strings.ToLower(strings.TrimSpace(torrent.Hash))
			if hash == "" {
				continue
			}
			magnet := "magnet:?xt=urn:btih:" + hash
			if seen[magnet] {
				continue
			}
			seen[magnet] = true

			quality := normalizeQuality(torrent.Quality)
			seeds := torrent.Seeds
			seeders := seeds
			magnetURI := magnet
			optionTitle := title
			if rawQuality := strings.TrimSpace(torrent.Quality); rawQuality != "" {
				optionTitle += " [" + rawQuality + "]"
			}
			options = append(options, streams.StreamOption{
				SourceID:     fmt.Sprintf("yts:%d:%s", movie.ID, hash),
				ProviderName: y.id,
				SourceType:   "torrent",
				Title:        optionTitle,
				Quality:      quality,
				SizeBytes:    torrent.SizeBytes,
				Seeders:      &seeders,
				HasRUSubs:    false,
				MagnetURI:    &magnetURI,
				PlayURL:      magnet,
				HealthScore:  scoring.Score(seeds, quality, false, latencyMS),
				LowSeeders:   scoring.IsLowSeed(seeds),
			})
		}
	}
	if len(options) == 0 {
		// No matching torrents is a normal empty result, not a source failure.
		return nil, nil
	}
	return options, nil
}
