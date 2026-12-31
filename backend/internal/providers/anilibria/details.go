package anilibria

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

var (
	_ catalog.SeasonsProvider = (*Client)(nil)

	anilibriaRefPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)
)

type episodeDetail struct {
	Name    flexText        `json:"name"`
	Ordinal int             `json:"ordinal"`
	Preview json.RawMessage `json:"preview"`
}

type releaseDetail struct {
	ID          int             `json:"id"`
	Alias       string          `json:"alias"`
	Year        int             `json:"year"`
	Name        apiName         `json:"name"`
	Description flexText        `json:"description"`
	Poster      json.RawMessage `json:"poster"`
	Posters     json.RawMessage `json:"posters"`
	Episodes    []episodeDetail `json:"episodes"`
}

func (c *Client) fetchReleaseDetail(ctx context.Context, ref string) (releaseDetail, error) {
	if c.baseURL == "" {
		return releaseDetail{}, fmt.Errorf("AniLibria: base_url не задан")
	}
	endpoint := c.baseURL + "/api/v1/anime/releases/" + url.PathEscape(ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return releaseDetail{}, fmt.Errorf("AniLibria: запрос: %w", transport.SafeNetworkError(err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return releaseDetail{}, fmt.Errorf("AniLibria: запрос: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return releaseDetail{}, anilibriaStatusError(resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, anilibriaBodyLimit))
	if err != nil {
		return releaseDetail{}, fmt.Errorf("AniLibria: чтение ответа: %w", err)
	}
	body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return releaseDetail{}, fmt.Errorf("AniLibria: пустой ответ")
	}
	var detail releaseDetail
	if err := json.Unmarshal(body, &detail); err != nil {
		return releaseDetail{}, fmt.Errorf("AniLibria: разбор ответа: %w", err)
	}
	return detail, nil
}

func (c *Client) episodeStillURL(raw json.RawMessage) string {
	candidates := make([]string, 0, 4)
	collectPosterCandidates(raw, &candidates)
	for _, candidate := range candidates {
		if resolved := c.absoluteHTTPURL(candidate); resolved != "" {
			return resolved
		}
	}
	return ""
}

// Seasons implements catalog.SeasonsProvider for AniLibria releases
// (`anilibria:<id|alias>`). A release maps to one season ("Сезон 1") with
// episode_number=ordinal and still_url from the episode preview.
func (c *Client) Seasons(ctx context.Context, mediaID string, season int) ([]catalog.Season, error) {
	if !strings.HasPrefix(mediaID, "anilibria:") {
		return nil, nil
	}
	ref := strings.TrimSpace(strings.TrimPrefix(mediaID, "anilibria:"))
	if ref == "" || !anilibriaRefPattern.MatchString(ref) {
		return []catalog.Season{}, nil
	}
	if season < 0 || season > 100 {
		return nil, fmt.Errorf("AniLibria: некорректный номер сезона")
	}
	detail, err := c.fetchReleaseDetail(ctx, ref)
	if err != nil {
		return nil, err
	}
	type mappedEpisode struct {
		ordinal int
		episode catalog.Episode
	}
	valid := make([]mappedEpisode, 0, len(detail.Episodes))
	for _, item := range detail.Episodes {
		if item.Ordinal <= 0 {
			continue
		}
		name := strings.TrimSpace(string(item.Name))
		if name == "" {
			name = "Серия " + strconv.Itoa(item.Ordinal)
		}
		valid = append(valid, mappedEpisode{
			ordinal: item.Ordinal,
			episode: catalog.Episode{
				SeasonNumber:  1,
				EpisodeNumber: item.Ordinal,
				Name:          name,
				StillURL:      c.episodeStillURL(item.Preview),
			},
		})
	}
	sort.SliceStable(valid, func(i, j int) bool { return valid[i].ordinal < valid[j].ordinal })
	release := apiRelease{
		ID:          detail.ID,
		Year:        detail.Year,
		Alias:       detail.Alias,
		Name:        detail.Name,
		Description: detail.Description,
		Poster:      detail.Poster,
		Posters:     detail.Posters,
	}
	entry := catalog.Season{
		SeasonNumber: 1,
		Name:         "Сезон 1",
		EpisodeCount: len(valid),
		PosterURL:    c.posterURL(release),
		Episodes:     []catalog.Episode{},
	}
	if season == 1 {
		episodes := make([]catalog.Episode, 0, len(valid))
		for _, item := range valid {
			episodes = append(episodes, item.episode)
		}
		entry.Episodes = episodes
	}
	return []catalog.Season{entry}, nil
}
