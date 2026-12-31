package balancers

import (
	"context"
	"crypto/tls"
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

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	peerTubeProviderName       = "peertube"
	peerTubeUserAgent          = "OmniCinema-Hub/1.0"
	peerTubeMaxResponseBytes   = 8 << 20
	peerTubeSearchPageSize     = 3
	peerTubeMaxSearchPages     = 4
	peerTubeMaxCandidates      = 3
	peerTubeMaxOptions         = 10
	peerTubeMinDurationSeconds = 180
)

var (
	rePeerTubeUUID = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	rePeerTubeHost = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?(?::\d{1,5})?$`)
)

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
		http:    newRedirectValidatingClient(sepiasearchHTTPClient(httpClient), base),
	}
}

// sepiasearchHTTPClient derives a private client for SepiaSearch: TLS 1.2
// max and no keep-alive. Verified live (2026-12-31, RU network): TLS 1.3
// responses larger than ~16 KB stall after the first TLS record and reused
// connections stall on the next request. Custom test transports are kept
// untouched; the shared base client is never mutated.
func sepiasearchHTTPClient(base *http.Client) *http.Client {
	if base == nil {
		base = &http.Client{}
	}
	source, ok := base.Transport.(*http.Transport)
	if base.Transport == nil {
		source, ok = http.DefaultTransport.(*http.Transport), true
	}
	if !ok || source == nil {
		return base
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12}
	if source.TLSClientConfig != nil {
		tlsConfig = source.TLSClientConfig.Clone()
		tlsConfig.MinVersion = tls.VersionTLS12
		tlsConfig.MaxVersion = tls.VersionTLS12
	}
	clone := *base
	clone.Transport = &http.Transport{
		Proxy:                 source.Proxy,
		DialContext:           source.DialContext,
		Dial:                  source.Dial,
		DialTLS:               source.DialTLS,
		DialTLSContext:        source.DialTLSContext,
		TLSClientConfig:       tlsConfig,
		TLSHandshakeTimeout:   source.TLSHandshakeTimeout,
		ResponseHeaderTimeout: source.ResponseHeaderTimeout,
		ExpectContinueTimeout: source.ExpectContinueTimeout,
		MaxIdleConns:          source.MaxIdleConns,
		MaxIdleConnsPerHost:   source.MaxIdleConnsPerHost,
		IdleConnTimeout:       source.IdleConnTimeout,
		DisableKeepAlives:     true,
		DisableCompression:    source.DisableCompression,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
	}
	return &clone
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
	return categoryAllows(req, "movies", "series", "concerts", "clips")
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
	if origin, uuid, ok := p.peerTubeExactRef(req); ok {
		options, err := p.resolveExact(ctx, origin, uuid, req)
		if len(options) > 0 {
			return options, nil
		}
		if len(queries) == 0 {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("peertube: %w", streams.ErrNoMatch)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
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

func (p *PeerTube) peerTubeExactRef(req streams.ResolveRequest) (string, string, bool) {
	mediaID := strings.TrimSpace(req.MediaID)
	if strings.HasPrefix(strings.ToLower(mediaID), "peertube:") {
		rest := mediaID[len("peertube:"):]
		idx := strings.LastIndex(rest, ":")
		if idx > 0 {
			host := strings.ToLower(strings.TrimSpace(rest[:idx]))
			uuid := strings.TrimSpace(rest[idx+1:])
			if host != "" && rePeerTubeHost.MatchString(host) && !strings.Contains(host, "..") && rePeerTubeUUID.MatchString(uuid) {
				scheme := "https"
				if base, err := url.Parse(p.baseURL); err == nil && strings.EqualFold(base.Host, host) && base.Scheme != "" {
					scheme = base.Scheme
				}
				return scheme + "://" + host, uuid, true
			}
		}
	}
	sourceURL := strings.TrimSpace(req.SourceURL)
	if sourceURL == "" {
		return "", "", false
	}
	validated, err := validateEmbedURL(sourceURL, p.baseURL)
	if err != nil {
		return "", "", false
	}
	parsed, err := url.Parse(validated)
	if err != nil || parsed.Host == "" {
		return "", "", false
	}
	for _, marker := range []string{"/w/", "/videos/watch/", "/videos/embed/"} {
		idx := strings.Index(parsed.Path, marker)
		if idx < 0 {
			continue
		}
		candidate := strings.Trim(strings.TrimPrefix(parsed.Path[idx:], marker), "/")
		if slash := strings.Index(candidate, "/"); slash >= 0 {
			candidate = candidate[:slash]
		}
		if !rePeerTubeUUID.MatchString(candidate) {
			continue
		}
		origin := parsed.Scheme + "://" + parsed.Host + strings.TrimSuffix(parsed.Path[:idx], "/")
		return origin, candidate, true
	}
	return "", "", false
}

func (p *PeerTube) resolveExact(ctx context.Context, origin, uuid string, req streams.ResolveRequest) ([]streams.StreamOption, error) {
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
	video := peerTubeSearchVideo{
		UUID: uuid,
		Name: firstNonEmpty(req.Title, req.OriginalTitle),
		URL:  origin + "/w/" + uuid,
	}
	return p.buildOptions(detail, video, req)
}

func (p *PeerTube) search(ctx context.Context, query string) ([]peerTubeSearchVideo, error) {
	var (
		all       []peerTubeSearchVideo
		lastErr   error
		anyResult bool
	)
	// SepiaSearch responses larger than ~16 KB can stall on some networks;
	// small pages with fresh connections (sepiasearchHTTPClient) stay fast.
	for page := 0; page < peerTubeMaxSearchPages; page++ {
		data, err := p.searchPage(ctx, query, peerTubeSearchPageSize, page*peerTubeSearchPageSize)
		if err != nil {
			lastErr = err
			break
		}
		anyResult = true
		all = append(all, data...)
		if len(data) < peerTubeSearchPageSize {
			break
		}
	}
	if !anyResult && lastErr != nil {
		return nil, lastErr
	}
	return all, nil
}

func (p *PeerTube) searchPage(ctx context.Context, query string, count, start int) ([]peerTubeSearchVideo, error) {
	values := url.Values{
		"search": {query},
		"count":  {strconv.Itoa(count)},
		"start":  {strconv.Itoa(start)},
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
	options, errs := resolveCandidatesConcurrently(ctx, candidates, func(candidateCtx context.Context, candidate peerTubeSearchVideo) ([]streams.StreamOption, error) {
		return p.resolveCandidate(candidateCtx, candidate, req)
	})
	if len(options) > 0 {
		return dedupeCandidateOptions(options, peerTubeMaxOptions*2), nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var errMsgs []string
	for _, err := range errs {
		if err == nil {
			continue
		}
		if len(errMsgs) < 3 {
			errMsgs = append(errMsgs, err.Error())
		}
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
	prefix := ""
	for _, marker := range []string{"/videos/watch/", "/videos/embed/", "/w/"} {
		if idx := strings.Index(parsed.Path, marker); idx >= 0 {
			prefix = strings.TrimSuffix(parsed.Path[:idx], "/")
			break
		}
	}
	return parsed.Scheme + "://" + parsed.Host + prefix, nil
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
