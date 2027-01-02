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

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// Vimeo resolves playable HLS/MP4 streams for public Vimeo videos through the
// embed player config endpoint (GET {base}/video/{id}/config with the public
// Referer/Origin headers). Media ids are vimeo:<numeric id>; a Vimeo URL in
// SourceURL (vimeo.com/<id>[/<hash>], player.vimeo.com/video/<id>) is accepted
// too. The config exposes request.files.hls.cdns.<cdn>.url (master m3u8) and
// request.files.progressive[]; verified live 2027-01-02. The CDN may require
// Referer/Origin, so every option carries them in Headers.
type Vimeo struct {
	id         string
	baseURL    string
	http       *http.Client
	categories []string
}

var (
	_ streams.Balancer           = (*Vimeo)(nil)
	_ streams.RequestBalancer    = (*Vimeo)(nil)
	_ streams.ApplicableBalancer = (*Vimeo)(nil)
)

const (
	vimeoProviderName     = "vimeo"
	vimeoBrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	vimeoReferer          = "https://vimeo.com/"
	vimeoOrigin           = "https://vimeo.com"
	vimeoMaxResponseBytes = 4 << 20
)

var (
	reVimeoID   = regexp.MustCompile(`^\d{1,15}$`)
	reVimeoHash = regexp.MustCompile(`^[A-Za-z0-9]{4,64}$`)
)

type vimeoCDN struct {
	URL         string `json:"url"`
	AvcURL      string `json:"avc_url"`
	FallbackURL string `json:"fallback_url"`
}

type vimeoConfig struct {
	Video struct {
		ID       int64  `json:"id"`
		Title    string `json:"title"`
		Width    int    `json:"width"`
		Height   int    `json:"height"`
		Duration int    `json:"duration"`
	} `json:"video"`
	Request struct {
		Files struct {
			HLS struct {
				DefaultCDN string              `json:"default_cdn"`
				CDNs       map[string]vimeoCDN `json:"cdns"`
				Streams    []struct {
					Quality string `json:"quality"`
					ID      string `json:"id"`
					FPS     int    `json:"fps"`
				} `json:"streams"`
			} `json:"hls"`
			Progressive []struct {
				URL     string `json:"url"`
				Quality string `json:"quality"`
				Width   int    `json:"width"`
				Height  int    `json:"height"`
				Mime    string `json:"mime"`
			} `json:"progressive"`
		} `json:"files"`
	} `json:"request"`
}

// NewVimeo creates a Vimeo balancer adapter. baseURL comes from the manifest
// (https://player.vimeo.com in production).
func NewVimeo(baseURL, id string, httpClient *http.Client) *Vimeo {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "vimeo"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &Vimeo{
		id:      id,
		baseURL: base,
		http:    newRedirectValidatingClient(httpClient, base),
	}
}

// ID implements streams.Balancer.
func (v *Vimeo) ID() string { return v.id }

// SetCategories applies the declarative categories from the manifest.
func (v *Vimeo) SetCategories(categories []string) {
	v.categories = normalizeCategories(categories)
}

// AppliesTo restricts Vimeo to requests carrying a Vimeo video id/URL and
// rejects Kids profiles (public uploads are not age-verified per title).
func (v *Vimeo) AppliesTo(req streams.ResolveRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.ProfileType), "kids") {
		return false
	}
	id, _ := vimeoRequestID(req)
	if id == "" {
		return false
	}
	if len(v.categories) > 0 {
		return categoryAllows(req, v.categories...)
	}
	return true
}

// Search implements streams.Balancer: a numeric query, a vimeo: id or a Vimeo
// URL is accepted.
func (v *Vimeo) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("vimeo: пустой запрос")
	}
	if strings.HasPrefix(strings.ToLower(query), "vimeo:") {
		return v.SearchRequest(ctx, streams.ResolveRequest{MediaID: query})
	}
	if strings.HasPrefix(query, "http://") || strings.HasPrefix(query, "https://") {
		return v.SearchRequest(ctx, streams.ResolveRequest{SourceURL: query})
	}
	if reVimeoID.MatchString(query) {
		return v.SearchRequest(ctx, streams.ResolveRequest{MediaID: "vimeo:" + query})
	}
	return v.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer.
func (v *Vimeo) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if v.baseURL == "" {
		return nil, errors.New("vimeo: base_url не задан в манифесте")
	}
	videoID, hash := vimeoRequestID(req)
	if videoID == "" {
		return nil, fmt.Errorf("vimeo: %w", streams.ErrNoMatch)
	}
	cfg, err := v.fetchConfig(ctx, videoID, hash)
	if err != nil {
		return nil, err
	}
	return v.buildOptions(cfg, videoID, req)
}

func parseVimeoMediaID(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	const prefix = "vimeo:"
	if len(raw) <= len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return "", ""
	}
	rest := strings.TrimSpace(raw[len(prefix):])
	if reVimeoID.MatchString(rest) {
		return rest, ""
	}
	parts := strings.Split(rest, ":")
	if len(parts) == 2 {
		id := strings.TrimSpace(parts[0])
		hash := strings.TrimSpace(parts[1])
		if reVimeoID.MatchString(id) && reVimeoHash.MatchString(hash) {
			return id, hash
		}
	}
	return "", ""
}

func parseVimeoSourceURL(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", ""
	}
	host := strings.TrimPrefix(normalizeTargetHost(parsed.Hostname()), "www.")
	parts := strings.Split(strings.Trim(parsed.EscapedPath(), "/"), "/")
	switch host {
	case "vimeo.com":
		if len(parts) == 0 || !reVimeoID.MatchString(parts[0]) {
			return "", ""
		}
		hash := ""
		if len(parts) >= 2 && reVimeoHash.MatchString(parts[1]) {
			hash = parts[1]
		}
		if hash == "" {
			if queryHash := strings.TrimSpace(parsed.Query().Get("h")); reVimeoHash.MatchString(queryHash) {
				hash = queryHash
			}
		}
		return parts[0], hash
	case "player.vimeo.com":
		if len(parts) >= 2 && parts[0] == "video" && reVimeoID.MatchString(parts[1]) {
			hash := strings.TrimSpace(parsed.Query().Get("h"))
			if reVimeoHash.MatchString(hash) {
				return parts[1], hash
			}
			return parts[1], ""
		}
	}
	return "", ""
}

func vimeoRequestID(req streams.ResolveRequest) (string, string) {
	if id, hash := parseVimeoMediaID(req.MediaID); id != "" {
		return id, hash
	}
	return parseVimeoSourceURL(req.SourceURL)
}

func (v *Vimeo) fetchConfig(ctx context.Context, videoID, hash string) (vimeoConfig, error) {
	endpoint := strings.TrimRight(v.baseURL, "/") + "/video/" + url.PathEscape(videoID) + "/config"
	if hash != "" {
		endpoint += "?h=" + url.QueryEscape(hash)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return vimeoConfig{}, errors.New("vimeo: некорректный запрос конфигурации")
	}
	httpReq.Header.Set("User-Agent", vimeoBrowserUserAgent)
	httpReq.Header.Set("Accept", "application/json, text/plain, */*")
	// Vimeo's player config/CDN requires the site Referer/Origin.
	httpReq.Header.Set("Referer", vimeoReferer)
	httpReq.Header.Set("Origin", vimeoOrigin)
	resp, err := v.http.Do(httpReq)
	if err != nil {
		return vimeoConfig{}, fmt.Errorf("vimeo: конфигурация плеера недоступна: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, vimeoMaxResponseBytes))
	if err != nil {
		return vimeoConfig{}, fmt.Errorf("vimeo: чтение конфигурации: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return vimeoConfig{}, fmt.Errorf("vimeo: конфигурация HTTP %d", resp.StatusCode)
	}
	var cfg vimeoConfig
	if err := json.Unmarshal(body, &cfg); err != nil {
		return vimeoConfig{}, fmt.Errorf("vimeo: разбор конфигурации: %w", err)
	}
	return cfg, nil
}

func vimeoStreamHeaders() map[string]string {
	return map[string]string{
		"Referer": vimeoReferer,
		"Origin":  vimeoOrigin,
	}
}

func vimeoHLSQuality(cfg vimeoConfig) string {
	best := ""
	bestRank := -1
	for _, stream := range cfg.Request.Files.HLS.Streams {
		quality := normalizeQuality(stream.Quality)
		if quality == "Auto" {
			continue
		}
		if rank := qualityRank(quality); rank > bestRank {
			bestRank = rank
			best = quality
		}
	}
	if best != "" {
		return best
	}
	if cfg.Video.Height > 0 {
		return normalizeQuality(strconv.Itoa(cfg.Video.Height) + "p")
	}
	return "Auto"
}

func vimeoContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func (v *Vimeo) buildOptions(cfg vimeoConfig, videoID string, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	title := html.UnescapeString(strings.TrimSpace(cfg.Video.Title))
	if title == "" {
		title = strings.TrimSpace(req.Title)
	}
	if title == "" {
		title = vimeoProviderName
	}
	headers := vimeoStreamHeaders()
	seen := map[string]bool{}
	var options []streams.StreamOption

	cdnNames := make([]string, 0, len(cfg.Request.Files.HLS.CDNs))
	for name := range cfg.Request.Files.HLS.CDNs {
		cdnNames = append(cdnNames, name)
	}
	sort.Strings(cdnNames)
	defaultCDN := strings.TrimSpace(cfg.Request.Files.HLS.DefaultCDN)
	if defaultCDN != "" {
		ordered := make([]string, 0, len(cdnNames))
		ordered = append(ordered, defaultCDN)
		for _, name := range cdnNames {
			if name != defaultCDN {
				ordered = append(ordered, name)
			}
		}
		cdnNames = ordered
	}
	hlsPrimary := ""
	var hlsFallbacks []string
	for _, name := range cdnNames {
		cdn := cfg.Request.Files.HLS.CDNs[name]
		for _, raw := range uniqueNonEmpty(cdn.URL, cdn.AvcURL, cdn.FallbackURL) {
			validated, err := validateEmbedURL(raw, v.baseURL)
			if err != nil {
				continue
			}
			if hlsPrimary == "" {
				hlsPrimary = validated
				continue
			}
			if validated == hlsPrimary || vimeoContains(hlsFallbacks, validated) {
				continue
			}
			hlsFallbacks = append(hlsFallbacks, validated)
		}
	}
	if hlsPrimary != "" && !seen[hlsPrimary] {
		cdnLabel := defaultCDN
		if cdnLabel == "" {
			cdnLabel = "default"
		}
		sourceID := fmt.Sprintf("%s:%s:hls:%s", v.id, videoID, cdnLabel)
		if opt, ok := option(vimeoProviderName, sourceID, title, vimeoHLSQuality(cfg), hlsPrimary, "", false); ok {
			opt.SourceType = "hls"
			opt.Headers = copyStreamHeaders(headers)
			if len(hlsFallbacks) > 0 {
				opt.FallbackURLs = append([]string(nil), hlsFallbacks...)
			}
			seen[hlsPrimary] = true
			options = append(options, opt)
		}
	}
	for index, progressive := range cfg.Request.Files.Progressive {
		raw := strings.TrimSpace(progressive.URL)
		if raw == "" {
			continue
		}
		validated, err := validateEmbedURL(raw, v.baseURL)
		if err != nil || seen[validated] {
			continue
		}
		quality := normalizeQuality(strings.TrimSpace(progressive.Quality))
		if quality == "Auto" && progressive.Height > 0 {
			quality = normalizeQuality(strconv.Itoa(progressive.Height) + "p")
		}
		if quality == "Auto" {
			quality = qualityFromURL(validated)
		}
		sourceID := fmt.Sprintf("%s:%s:progressive:%d:%s", v.id, videoID, index, quality)
		if opt, ok := option(vimeoProviderName, sourceID, title, quality, validated, "", false); ok {
			opt.Headers = copyStreamHeaders(headers)
			seen[validated] = true
			options = append(options, opt)
		}
	}
	if len(options) == 0 {
		return nil, fmt.Errorf("vimeo: нет доступных потоков: %w", streams.ErrNoMatch)
	}
	sort.SliceStable(options, func(i, j int) bool {
		ri, rj := qualityRank(options[i].Quality), qualityRank(options[j].Quality)
		if ri != rj {
			return ri > rj
		}
		hi := options[i].SourceType == "hls"
		hj := options[j].SourceType == "hls"
		return hi && !hj
	})
	return options, nil
}
