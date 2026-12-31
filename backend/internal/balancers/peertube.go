package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	peerTubeProviderName       = "peertube"
	peerTubeUserAgent          = "OmniCinema-Hub/1.0"
	peerTubeMaxResponseBytes   = 8 << 20
	peerTubeSearchCount        = 20
	peerTubeMaxCandidates      = 3
	peerTubeMaxOptions         = 10
	peerTubeMinDurationSeconds = 180
)

var rePeerTubeUUID = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// PeerTube is a key-free balancer adapter backed by the public SepiaSearch
// index (PeerTube's federated search) and each video's origin instance API.
// Search results yield public HLS playlists and MP4 files without tokens;
// endpoints and formats verified live (2026-12).
type PeerTube struct {
	id         string
	baseURL    string
	http       *http.Client
	categories []string
}

// NewPeerTube creates a PeerTube/SepiaSearch balancer adapter. baseURL comes
// from the manifest (https://sepiasearch.org in production).
func NewPeerTube(baseURL, id string, httpClient *http.Client) *PeerTube {
	if strings.TrimSpace(id) == "" {
		id = "peertube_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &PeerTube{
		id:      id,
		baseURL: base,
		http:    newRedirectValidatingClient(httpClient, base),
	}
}

// ID implements streams.Balancer.
func (p *PeerTube) ID() string { return p.id }

// SetCategories applies the declarative categories from the manifest.
func (p *PeerTube) SetCategories(categories []string) {
	p.categories = normalizeCategories(categories)
}

// AppliesTo restricts PeerTube to its manifest categories and rejects Kids
// profile requests entirely (public uploads are not age-verified per title).
func (p *PeerTube) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	if len(p.categories) > 0 {
		return categoryAllows(req, p.categories...)
	}
	return categoryAllows(req, "movies", "concerts", "clips")
}

// Search implements streams.Balancer.
func (p *PeerTube) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return p.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type peerTubeSearchVideo struct {
	UUID      string `json:"uuid"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	EmbedURL  string `json:"embedUrl"`
	Duration  int    `json:"duration"`
	IsLive    bool   `json:"isLive"`
	NSFW      bool   `json:"nsfw"`
	Published string `json:"publishedAt"`
}

type peerTubeSearchResponse struct {
	Total int                   `json:"total"`
	Data  []peerTubeSearchVideo `json:"data"`
}

type peerTubeResolution struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

type peerTubeFile struct {
	FileURL    string             `json:"fileUrl"`
	Resolution peerTubeResolution `json:"resolution"`
	Size       int64              `json:"size"`
}

type peerTubePlaylist struct {
	PlaylistURL string         `json:"playlistUrl"`
	Files       []peerTubeFile `json:"files"`
}

type peerTubeDetail struct {
	UUID               string             `json:"uuid"`
	Name               string             `json:"name"`
	URL                string             `json:"url"`
	Duration           int                `json:"duration"`
	IsLive             bool               `json:"isLive"`
	NSFW               bool               `json:"nsfw"`
	Files              []peerTubeFile     `json:"files"`
	StreamingPlaylists []peerTubePlaylist `json:"streamingPlaylists"`
}

// SearchRequest implements streams.RequestBalancer.
func (p *PeerTube) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if p.baseURL == "" {
		return nil, errors.New("peertube: base_url не задан в манифесте")
	}
	queries := uniqueNonEmpty(req.Title, req.OriginalTitle)
	if len(queries) == 0 {
		return nil, errors.New("peertube: пустой запрос")
	}
	var (
		lastErr    error
		anySuccess bool
		candidates []peerTubeSearchVideo
	)
	for _, query := range queries {
		videos, err := p.search(ctx, query)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		anySuccess = true
		filtered := filterPeerTubeVideos(videos, req)
		if len(filtered) > 0 {
			candidates = filtered
			break
		}
	}
	if len(candidates) == 0 {
		if lastErr != nil && !anySuccess {
			return nil, lastErr
		}
		return nil, fmt.Errorf("peertube: %w", streams.ErrNoMatch)
	}
	if len(candidates) > peerTubeMaxCandidates {
		candidates = candidates[:peerTubeMaxCandidates]
	}
	options, err := p.resolveCandidates(ctx, candidates, req)
	if len(options) > 0 {
		return options, nil
	}
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("peertube: %w", streams.ErrNoMatch)
}

func (p *PeerTube) search(ctx context.Context, query string) ([]peerTubeSearchVideo, error) {
	values := url.Values{
		"search": {query},
		"count":  {strconv.Itoa(peerTubeSearchCount)},
		"nsfw":   {"false"},
	}
	endpoint := p.baseURL + "/api/v1/search/videos?" + values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("peertube: некорректный запрос поиска")
	}
	req.Header.Set("User-Agent", peerTubeUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("peertube: поиск недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, peerTubeMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("peertube: чтение ответа поиска: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("peertube: поиск HTTP %d", resp.StatusCode)
	}
	var payload peerTubeSearchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("peertube: разбор ответа поиска: %w", err)
	}
	return payload.Data, nil
}

func filterPeerTubeVideos(videos []peerTubeSearchVideo, req streams.ResolveRequest) []peerTubeSearchVideo {
	category := strings.ToLower(strings.TrimSpace(req.Category))
	isSeries := category == "series" || req.Season > 0 || req.Episode > 0
	minDuration := 0
	if category == "movies" || category == "series" {
		minDuration = peerTubeMinDurationSeconds
	}
	seen := map[string]bool{}
	var out []peerTubeSearchVideo
	for _, video := range videos {
		uuid := strings.TrimSpace(video.UUID)
		if !rePeerTubeUUID.MatchString(uuid) || seen[uuid] {
			continue
		}
		if video.NSFW || video.IsLive {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(video.Name))
		if title == "" {
			continue
		}
		if minDuration > 0 && video.Duration > 0 && video.Duration < minDuration {
			continue
		}
		if req.Year > 0 {
			years := extractTitleYears(title)
			if len(years) > 0 {
				near := false
				for _, year := range years {
					if absInt(year-req.Year) <= 1 {
						near = true
						break
					}
				}
				if !near {
					continue
				}
			}
		}
		if isSeries {
			season := req.Season
			if season <= 0 {
				season = 1
			}
			episode := req.Episode
			if episode <= 0 {
				episode = 1
			}
			if !seriesTitleMatches(title, req, season, episode) {
				continue
			}
		} else if !titleMatchesRequest(title, req) {
			continue
		}
		seen[uuid] = true
		video.UUID = uuid
		video.Name = title
		out = append(out, video)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return peerTubeCandidateScore(out[i], req) > peerTubeCandidateScore(out[j], req)
	})
	return out
}

func peerTubeCandidateScore(video peerTubeSearchVideo, req streams.ResolveRequest) int {
	score := 10
	cleaned := normalizeTitle(stripTitleDecorations(video.Name))
	for _, want := range uniqueNonEmpty(req.Title, req.OriginalTitle) {
		if normalizedWant := normalizeTitle(want); normalizedWant != "" && cleaned == normalizedWant {
			score += 40
			break
		}
	}
	years := extractTitleYears(video.Name)
	if len(years) > 0 {
		score += 20
	}
	if req.Year > 0 {
		for _, year := range years {
			if year == req.Year {
				score += 100
				break
			}
		}
	}
	if video.Duration >= 600 {
		score += 10
	}
	return score
}

func (p *PeerTube) resolveCandidates(ctx context.Context, candidates []peerTubeSearchVideo, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	results := make([][]streams.StreamOption, len(candidates))
	errs := make([]error, len(candidates))
	var wg sync.WaitGroup
	for i := range candidates {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			options, err := p.resolveCandidate(ctx, candidates[i], req)
			results[i], errs[i] = options, err
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	var options []streams.StreamOption
	var errMsgs []string
	for i := range results {
		if errs[i] != nil && len(errMsgs) < 3 {
			errMsgs = append(errMsgs, errs[i].Error())
		}
		for _, opt := range results[i] {
			key := strings.ToLower(strings.TrimSpace(opt.PlayURL))
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			options = append(options, opt)
			if len(options) >= peerTubeMaxOptions*2 {
				break
			}
		}
	}
	if len(options) > 0 {
		return options, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(errMsgs) > 0 {
		return nil, fmt.Errorf("peertube: %s", strings.Join(errMsgs, "; "))
	}
	return nil, nil
}

func (p *PeerTube) resolveCandidate(ctx context.Context, video peerTubeSearchVideo, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	origin, err := p.originFor(video)
	if err != nil {
		return nil, err
	}
	uuid := strings.TrimSpace(video.UUID)
	if !rePeerTubeUUID.MatchString(uuid) {
		return nil, nil
	}
	detailURL, err := validateEmbedURL(origin+"/api/v1/videos/"+url.PathEscape(uuid), p.baseURL)
	if err != nil {
		return nil, fmt.Errorf("peertube: %w", err)
	}
	detail, err := p.fetchDetail(ctx, detailURL)
	if err != nil {
		return nil, err
	}
	if detail == nil || detail.NSFW || detail.IsLive {
		return nil, nil
	}
	return p.buildOptions(detail, video, req)
}

func (p *PeerTube) originFor(video peerTubeSearchVideo) (string, error) {
	raw := strings.TrimSpace(video.URL)
	if raw == "" {
		raw = strings.TrimSpace(video.EmbedURL)
	}
	if raw == "" {
		return "", errors.New("peertube: у результата поиска нет URL")
	}
	validated, err := validateEmbedURL(raw, p.baseURL)
	if err != nil {
		return "", fmt.Errorf("peertube: %w", err)
	}
	parsed, err := url.Parse(validated)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("peertube: некорректный URL видео")
	}
	return parsed.Scheme + "://" + parsed.Host, nil
}

func (p *PeerTube) fetchDetail(ctx context.Context, detailURL string) (*peerTubeDetail, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, detailURL, nil)
	if err != nil {
		return nil, errors.New("peertube: некорректный запрос видео")
	}
	req.Header.Set("User-Agent", peerTubeUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("peertube: данные видео недоступны: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, peerTubeMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("peertube: чтение данных видео: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("peertube: данные видео HTTP %d", resp.StatusCode)
	}
	var detail peerTubeDetail
	if err := json.Unmarshal(body, &detail); err != nil {
		return nil, fmt.Errorf("peertube: разбор данных видео: %w", err)
	}
	return &detail, nil
}

func (p *PeerTube) buildOptions(detail *peerTubeDetail, video peerTubeSearchVideo, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	uuid := firstNonEmpty(detail.UUID, video.UUID)
	if !rePeerTubeUUID.MatchString(uuid) {
		return nil, nil
	}
	title := strings.TrimSpace(html.UnescapeString(firstNonEmpty(detail.Name, video.Name, req.Title, req.OriginalTitle)))
	if title == "" {
		title = req.Title
	}
	if req.Season > 0 && req.Episode > 0 {
		title = fmt.Sprintf("%s — сезон %d, серия %d", title, req.Season, req.Episode)
	}
	type peerTubeMP4Entry struct {
		url     string
		quality string
		rank    int
		size    int64
	}
	bestQuality := "Auto"
	bestRank := -1
	var entries []peerTubeMP4Entry
	for _, file := range detail.Files {
		raw := strings.TrimSpace(file.FileURL)
		if raw == "" || file.Resolution.ID <= 0 {
			continue
		}
		validated, err := validateEmbedURL(raw, p.baseURL)
		if err != nil {
			continue
		}
		quality := normalizeQuality(strconv.Itoa(file.Resolution.ID) + "p")
		rank := qualityRank(quality)
		if rank > bestRank {
			bestRank = rank
			bestQuality = quality
		}
		entries = append(entries, peerTubeMP4Entry{url: validated, quality: quality, rank: rank, size: file.Size})
	}
	seen := map[string]bool{}
	var options []streams.StreamOption
	for index, playlist := range detail.StreamingPlaylists {
		raw := strings.TrimSpace(playlist.PlaylistURL)
		if raw == "" {
			continue
		}
		validated, err := validateEmbedURL(raw, p.baseURL)
		if err != nil {
			continue
		}
		playlistQuality := bestQuality
		playlistRank := bestRank
		for _, file := range playlist.Files {
			if file.Resolution.ID <= 0 {
				continue
			}
			quality := normalizeQuality(strconv.Itoa(file.Resolution.ID) + "p")
			if rank := qualityRank(quality); rank > playlistRank {
				playlistRank = rank
				playlistQuality = quality
			}
		}
		if playlistQuality == "" {
			playlistQuality = "Auto"
		}
		if seen[validated] {
			continue
		}
		sourceID := fmt.Sprintf("%s:%s:hls:%d", p.id, uuid, index)
		opt, ok := option(peerTubeProviderName, sourceID, title, playlistQuality, validated, "", false)
		if !ok {
			continue
		}
		opt.SourceType = "hls"
		seen[validated] = true
		options = append(options, opt)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].rank != entries[j].rank {
			return entries[i].rank > entries[j].rank
		}
		if entries[i].size != entries[j].size {
			return entries[i].size > entries[j].size
		}
		return entries[i].url < entries[j].url
	})
	for index, entry := range entries {
		if seen[entry.url] {
			continue
		}
		sourceID := fmt.Sprintf("%s:%s:mp4:%s:%d", p.id, uuid, entry.quality, index)
		opt, ok := option(peerTubeProviderName, sourceID, title, entry.quality, entry.url, "", false)
		if !ok {
			continue
		}
		if entry.size > 0 {
			opt.SizeBytes = entry.size
		}
		seen[entry.url] = true
		options = append(options, opt)
		if len(options) >= peerTubeMaxOptions {
			break
		}
	}
	if len(options) == 0 {
		return nil, nil
	}
	return options, nil
}
