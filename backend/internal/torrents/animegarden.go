package torrents

// AnimeGarden API client. Endpoint and JSON shape follow the public AnimeGarden
// API of https://github.com/yjl9903/AnimeGarden (AGPL-3.0); no donor code is
// copied, only the documented HTTP contract is used.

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
	animegardenDefaultID = "animegarden_public"
	animegardenTracker   = "AnimeGarden"
	animegardenPageSize  = 50
	animegardenMaxPages  = 2
)

// AnimeGarden queries the public AnimeGarden resource feed
// (https://api.animes.garden/resources).
type AnimeGarden struct {
	baseURL string
	id      string
	http    *http.Client
}

// NewAnimeGarden creates an AnimeGarden aggregator client. id comes from the
// manifest and is exposed through ID(); nil httpClient falls back to default
// transport behaviour. The client is wrapped with a redirect guard.
func NewAnimeGarden(baseURL, id string, httpClient *http.Client) *AnimeGarden {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = animegardenDefaultID
	}
	return &AnimeGarden{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:      id,
		http:    transport.NewRedirectGuardedClient(httpClient),
	}
}

// ID implements Searcher.
func (c *AnimeGarden) ID() string { return c.id }

type animegardenResponse struct {
	Status    string                `json:"status"`
	Message   string                `json:"message"`
	Resources []animegardenResource `json:"resources"`
}

type animegardenResource struct {
	ID        int64  `json:"id"`
	Provider  string `json:"provider"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	Magnet    string `json:"magnet"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"createdAt"`
}

// Search queries /resources?page=N&pageSize=50&search=<query>, walking up to
// two pages while resource pages are non-empty. Seeders are unknown (0), and
// magnets may carry 40-hex or 32-char base32 info hashes.
func (c *AnimeGarden) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("AnimeGarden: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("AnimeGarden: base_url не задан")
	}
	out := make([]Result, 0)
	seen := make(map[string]bool)
	for page := 1; page <= animegardenMaxPages; page++ {
		resources, err := c.fetchPage(ctx, query, page)
		if err != nil {
			if page == 1 {
				return nil, err
			}
			// A failure on a later page keeps the already fetched results.
			break
		}
		if len(resources) == 0 {
			break
		}
		for _, res := range resources {
			title := strings.TrimSpace(res.Title)
			if title == "" {
				continue
			}
			magnet := strings.TrimSpace(res.Magnet)
			if !strings.HasPrefix(strings.ToLower(magnet), "magnet:?") {
				continue
			}
			hash := strings.ToLower(infoHashFromMagnet(magnet))
			if !animegardenValidHash(hash) || isZeroInfoHash(hash) {
				continue
			}
			if seen[hash] {
				continue
			}
			seen[hash] = true
			size := res.Size
			if size < 0 {
				size = 0
			}
			out = append(out, Result{
				Title:       title,
				MagnetURI:   magnet,
				InfoHash:    hash,
				SizeBytes:   size,
				Seeders:     0,
				Tracker:     animegardenTracker,
				Category:    strings.TrimSpace(res.Type),
				PublishDate: strings.TrimSpace(res.CreatedAt),
			})
		}
	}
	return out, nil
}

func (c *AnimeGarden) fetchPage(ctx context.Context, query string, page int) ([]animegardenResource, error) {
	params := url.Values{}
	params.Set("page", strconv.Itoa(page))
	params.Set("pageSize", strconv.Itoa(animegardenPageSize))
	params.Set("search", query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/resources?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("AnimeGarden: %w", transport.SafeNetworkError(err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("AnimeGarden: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("AnimeGarden: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp, "AnimeGarden")
	if err != nil {
		return nil, err
	}
	var payload animegardenResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("AnimeGarden: %w", err)
	}
	status := strings.TrimSpace(payload.Status)
	if status != "" && !strings.EqualFold(status, "OK") {
		msg := strings.TrimSpace(payload.Message)
		if msg != "" {
			return nil, fmt.Errorf("AnimeGarden: статус %q: %s", status, msg)
		}
		return nil, fmt.Errorf("AnimeGarden: статус %q", status)
	}
	if status == "" && payload.Resources == nil {
		return nil, fmt.Errorf("AnimeGarden: некорректный ответ")
	}
	return payload.Resources, nil
}

// animegardenValidHash accepts a 40-char hex info hash or a 32-char base32 one
// (dmhy/AnimeGarden magnets often use base32). All-zero hashes are rejected.
func animegardenValidHash(raw string) bool {
	if validInfoHash(strings.ToLower(raw)) {
		return true
	}
	if len(raw) != 32 {
		return false
	}
	upper := strings.ToUpper(raw)
	if strings.Trim(upper, "A") == "" {
		return false
	}
	for i := 0; i < len(upper); i++ {
		ch := upper[i]
		if !((ch >= 'A' && ch <= 'Z') || (ch >= '2' && ch <= '7')) {
			return false
		}
	}
	return true
}
