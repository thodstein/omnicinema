package balancers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const anilibriaBodyLimit = 4 << 20

var (
	anilibriaReleaseIDPattern    = regexp.MustCompile(`/releases/(\d+)(?:[/?#]|$)`)
	anilibriaReleaseAliasPattern = regexp.MustCompile(`/release/([^/?#]+)`)
	anilibriaDigitsPattern       = regexp.MustCompile(`^\d+$`)
)

// AniLibria is a balancer adapter backed by the public AniLibria.TOP API
// (episode/film HLS playlists). Base URL comes from sources.manifest.json.
type AniLibria struct {
	id      string
	baseURL string
	http    *http.Client
}

var (
	_ streams.Balancer           = (*AniLibria)(nil)
	_ streams.RequestBalancer    = (*AniLibria)(nil)
	_ streams.ApplicableBalancer = (*AniLibria)(nil)
)

// NewAnilibria creates an AniLibria balancer adapter.
func NewAnilibria(baseURL, id string, httpClient *http.Client) *AniLibria {
	if strings.TrimSpace(id) == "" {
		id = "anilibria"
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &AniLibria{
		id:      strings.TrimSpace(id),
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http:    httpClient,
	}
}

// ID implements streams.Balancer.
func (a *AniLibria) ID() string { return a.id }

// AppliesTo reports whether the request carries an AniLibria release id/URL.
func (a *AniLibria) AppliesTo(req streams.ResolveRequest) bool {
	return anilibriaReleaseRef(req) != ""
}

// Search implements streams.Balancer. AniLibria needs a release id or source
// URL, so a plain query without them is rejected by SearchRequest.
func (a *AniLibria) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return a.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type anilibriaEpisode struct {
	Ordinal int    `json:"ordinal"`
	HLS480  string `json:"hls_480"`
	HLS720  string `json:"hls_720"`
	HLS1080 string `json:"hls_1080"`
}

type anilibriaReleaseDetail struct {
	ID             int    `json:"id"`
	Alias          string `json:"alias"`
	IsBlockedByGeo bool   `json:"is_blocked_by_geo"`
	Name           struct {
		Main        string `json:"main"`
		English     string `json:"english"`
		Alternative string `json:"alternative"`
	} `json:"name"`
	Episodes    []anilibriaEpisode `json:"episodes"`
	HLS480      string             `json:"hls_480"`
	HLS720      string             `json:"hls_720"`
	HLS1080     string             `json:"hls_1080"`
	VoiceStudio string             `json:"voice_studio"`
	Voice       string             `json:"voice"`
}

// SearchRequest implements streams.RequestBalancer.
func (a *AniLibria) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if a.baseURL == "" {
		return nil, fmt.Errorf("AniLibria: base_url не задан")
	}
	ref := anilibriaReleaseRef(req)
	if ref == "" {
		// Inapplicable request: not a service failure.
		return nil, nil
	}
	detail, err := a.fetchDetail(ctx, ref)
	if err != nil {
		return nil, err
	}
	if detail.IsBlockedByGeo {
		return nil, nil
	}

	releaseID := detail.ID
	if releaseID <= 0 {
		if parsed, err := strconv.Atoi(ref); err == nil {
			releaseID = parsed
		}
	}

	var (
		selected *anilibriaEpisode
		ordinal  int
		hls480   string
		hls720   string
		hls1080  string
	)
	if len(detail.Episodes) > 0 {
		if req.Episode > 0 {
			for i := range detail.Episodes {
				if detail.Episodes[i].Ordinal == req.Episode {
					selected = &detail.Episodes[i]
					break
				}
			}
			if selected == nil {
				return nil, nil
			}
		} else {
			selected = &detail.Episodes[0]
			for i := range detail.Episodes {
				if detail.Episodes[i].Ordinal > 0 && (selected.Ordinal <= 0 || detail.Episodes[i].Ordinal < selected.Ordinal) {
					selected = &detail.Episodes[i]
				}
			}
		}
		ordinal = selected.Ordinal
		hls480, hls720, hls1080 = selected.HLS480, selected.HLS720, selected.HLS1080
	} else {
		// Film without episodes: AniLibria exposes HLS streams on the release.
		hls480, hls720, hls1080 = detail.HLS480, detail.HLS720, detail.HLS1080
	}

	title := firstNonEmpty(detail.Name.Main, detail.Name.English, detail.Name.Alternative, detail.Alias, req.Title)
	if title == "" {
		title = "AniLibria"
	}
	voice := firstNonEmpty(detail.VoiceStudio, detail.Voice, "AniLibria")
	if ordinal > 0 {
		title = fmt.Sprintf("%s — серия %d", title, ordinal)
	}

	entries := []struct {
		label string
		url   string
	}{
		{label: "480p", url: hls480},
		{label: "720p", url: hls720},
		{label: "1080p", url: hls1080},
	}
	seen := make(map[string]bool, len(entries))
	options := make([]streams.StreamOption, 0, len(entries))
	for _, entry := range entries {
		rawURL := strings.TrimSpace(entry.url)
		if rawURL == "" || !isPlayableURL(rawURL) {
			continue
		}
		key := strings.ToLower(rawURL)
		if seen[key] {
			continue
		}
		seen[key] = true
		quality := normalizeQuality(entry.label)
		sourceID := fmt.Sprintf("anilibria:%d:e%d:%s", releaseID, ordinal, quality)
		opt, ok := option(a.id, sourceID, title, quality, rawURL, voice, false)
		if !ok {
			continue
		}
		opt.SourceType = "hls"
		options = append(options, opt)
	}
	if len(options) == 0 {
		return nil, nil
	}
	return options, nil
}

func anilibriaReleaseRef(req streams.ResolveRequest) string {
	mediaID := strings.TrimSpace(req.MediaID)
	if mediaID != "" {
		if len(mediaID) >= len("anilibria:") && strings.EqualFold(mediaID[:len("anilibria:")], "anilibria:") {
			rest := strings.TrimSpace(mediaID[len("anilibria:"):])
			if idx := strings.IndexAny(rest, ":?#"); idx >= 0 {
				rest = rest[:idx]
			}
			if rest = strings.TrimSpace(rest); rest != "" {
				return rest
			}
		} else if anilibriaDigitsPattern.MatchString(mediaID) {
			return mediaID
		}
	}
	sourceURL := strings.TrimSpace(req.SourceURL)
	if sourceURL != "" {
		if match := anilibriaReleaseIDPattern.FindStringSubmatch(sourceURL); len(match) == 2 {
			return match[1]
		}
		if match := anilibriaReleaseAliasPattern.FindStringSubmatch(sourceURL); len(match) == 2 {
			alias := match[1]
			if unescaped, err := url.PathUnescape(alias); err == nil {
				alias = unescaped
			}
			if alias = strings.TrimSpace(alias); alias != "" {
				return alias
			}
		}
	}
	return ""
}

func (a *AniLibria) fetchDetail(ctx context.Context, ref string) (anilibriaReleaseDetail, error) {
	var detail anilibriaReleaseDetail
	endpoint := a.baseURL + "/api/v1/anime/releases/" + url.PathEscape(ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return detail, fmt.Errorf("AniLibria: запрос: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := a.http.Do(req)
	if err != nil {
		return detail, fmt.Errorf("AniLibria: запрос: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return detail, anilibriaHTTPError(resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, anilibriaBodyLimit))
	if err != nil {
		return detail, fmt.Errorf("AniLibria: чтение ответа: %w", err)
	}
	body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return detail, fmt.Errorf("AniLibria: пустой ответ")
	}
	if err := json.Unmarshal(body, &detail); err != nil {
		return detail, fmt.Errorf("AniLibria: разбор ответа: %w", err)
	}
	return detail, nil
}

func anilibriaHTTPError(status int) error {
	switch {
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("AniLibria: превышен лимит запросов (HTTP 429)")
	case status == http.StatusNotFound:
		return fmt.Errorf("AniLibria: релиз не найден (HTTP 404)")
	case status >= 500:
		return fmt.Errorf("AniLibria: сервер недоступен (HTTP %d)", status)
	default:
		return fmt.Errorf("AniLibria: HTTP %d", status)
	}
}
