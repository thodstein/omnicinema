package iptv

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

// Xtream Codes / Stalker Portal IPTV sources (D10, ideas from 4gray/iptvnator,
// MIT). Playlists stay the primary source; Xtream and Stalker channels are
// fetched concurrently, mapped to the same Channel shape and merged through
// the existing dedupe/mirror pipeline. Credentials (username/password for
// Xtream, MAC for Stalker) are resolved from env by the env var names declared
// in the manifest and are never logged or embedded in returned errors.
//
// Only live IPTV channels are mapped (get_live_categories + get_live_streams);
// Xtream VOD/series endpoints (get_vod_streams, get_series) are intentionally
// out of scope for the IPTV channel list.

// EnvLookup resolves an environment variable name to its value.
type EnvLookup func(string) string

const (
	maxIPTVAPIResponseBytes = 16 << 20
	iptvAPIRequestTimeout   = 20 * time.Second
	iptvAPIUserAgent        = "OmniCinema-Hub/1.0"
)

// flexString accepts JSON strings, numbers and booleans and stores them as
// text. Xtream and Stalker panels are inconsistent about quoting ids/flags.
type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = ""
		return nil
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(trimmed, &b); err != nil {
			return err
		}
		if b {
			*f = "1"
		} else {
			*f = "0"
		}
		return nil
	default:
		var num json.Number
		if err := json.Unmarshal(trimmed, &num); err != nil {
			return err
		}
		*f = flexString(num.String())
		return nil
	}
}

func flexBool(v flexString) bool {
	switch strings.ToLower(strings.TrimSpace(string(v))) {
	case "1", "true", "yes", "active":
		return true
	}
	return false
}

func flexInt(v flexString) int {
	n, err := strconv.Atoi(strings.TrimSpace(string(v)))
	if err != nil || n < 0 {
		return 0
	}
	if n > 100000 {
		return 100000
	}
	return n
}

func readIPTVBody(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("ответ превышает лимит %d байт", maxBytes)
	}
	return data, nil
}

func (s *Service) httpClientFor(rawURL string) *http.Client {
	if s != nil && s.clientFor != nil {
		return s.clientFor(rawURL)
	}
	return http.DefaultClient
}

// doIPTVRequest performs a bounded-time GET/POST against an IPTV provider API.
// Errors contain only a label and HTTP status/sanitized network cause — never
// URLs with credentials or secret values.
func (s *Service) doIPTVRequest(ctx context.Context, method, rawURL string, headers map[string]string, maxBytes int64, label string, secrets ...string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, iptvAPIRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: некорректный запрос: %w", label, transport.SafeNetworkError(err, secrets...))
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", iptvAPIUserAgent)
	}
	resp, err := s.httpClientFor(rawURL).Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, transport.SafeNetworkError(err, secrets...))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("%s: HTTP %d", label, resp.StatusCode)
	}
	body, err := readIPTVBody(resp.Body, maxBytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	return body, nil
}

type xtreamSource struct {
	source   manifest.IPTVXtreamSource
	username string
	password string
}

// SetXtreamSources configures enabled Xtream Codes sources. Sources with
// missing env credentials, placeholder/invalid base URL or without an id are
// skipped silently. The playlist configuration and cache TTL are preserved.
func (s *Service) SetXtreamSources(sources []manifest.IPTVXtreamSource, env EnvLookup) {
	active := make([]xtreamSource, 0, len(sources))
	for _, src := range sources {
		if !src.Enabled {
			continue
		}
		id := strings.TrimSpace(src.ID)
		base := strings.TrimRight(strings.TrimSpace(src.BaseURL), "/")
		if id == "" || base == "" || manifest.IsPlaceholder(base) {
			continue
		}
		if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
			continue
		}
		if env == nil {
			continue
		}
		userEnv := strings.TrimSpace(src.UsernameEnv)
		passEnv := strings.TrimSpace(src.PasswordEnv)
		if userEnv == "" || passEnv == "" {
			continue
		}
		username := env(userEnv)
		password := env(passEnv)
		if strings.TrimSpace(username) == "" || strings.TrimSpace(password) == "" {
			continue
		}
		src.ID = id
		src.BaseURL = base
		active = append(active, xtreamSource{source: src, username: username, password: password})
	}
	s.mu.Lock()
	s.xtreamSources = active
	s.invalidateLocked()
	s.mu.Unlock()
}

type xtreamStream struct {
	StreamID          flexString `json:"stream_id"`
	Name              string     `json:"name"`
	StreamIcon        string     `json:"stream_icon"`
	CategoryID        flexString `json:"category_id"`
	EPGChannelID      flexString `json:"epg_channel_id"`
	TVArchive         flexString `json:"tv_archive"`
	TVArchiveDuration flexString `json:"tv_archive_duration"`
}

type xtreamCategory struct {
	CategoryID   flexString `json:"category_id"`
	CategoryName string     `json:"category_name"`
}

// fetchXtream fetches live channels from one Xtream Codes panel. Invalid
// authentication or unparsable/empty payloads are treated as an empty source
// (nil error, "skip silently"); transport/HTTP failures are returned as errors
// so the caller can apply partial-failure semantics.
func (s *Service) fetchXtream(ctx context.Context, src xtreamSource) ([]Channel, error) {
	label := "xtream " + src.source.ID
	base := strings.TrimRight(src.source.BaseURL, "/")
	apiURL := func(action string) string {
		query := url.Values{}
		query.Set("username", src.username)
		query.Set("password", src.password)
		if action != "" {
			query.Set("action", action)
		}
		return base + "/player_api.php?" + query.Encode()
	}
	secrets := []string{src.username, src.password}
	headers := map[string]string{"Accept": "application/json"}

	authBody, err := s.doIPTVRequest(ctx, http.MethodGet, apiURL(""), headers, maxIPTVAPIResponseBytes, label, secrets...)
	if err != nil {
		return nil, err
	}
	var auth struct {
		UserInfo struct {
			Auth   flexString `json:"auth"`
			Status string     `json:"status"`
		} `json:"user_info"`
	}
	if err := json.Unmarshal(authBody, &auth); err != nil {
		return nil, nil
	}
	if !flexBool(auth.UserInfo.Auth) {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(auth.UserInfo.Status)) {
	case "expired", "disabled", "banned":
		return nil, nil
	}

	categories := map[string]string{}
	catBody, err := s.doIPTVRequest(ctx, http.MethodGet, apiURL("get_live_categories"), headers, maxIPTVAPIResponseBytes, label, secrets...)
	if err != nil {
		return nil, err
	}
	var rawCategories []xtreamCategory
	if json.Unmarshal(catBody, &rawCategories) == nil {
		for _, cat := range rawCategories {
			if id := strings.TrimSpace(string(cat.CategoryID)); id != "" {
				categories[id] = strings.TrimSpace(cat.CategoryName)
			}
		}
	}

	streamsBody, err := s.doIPTVRequest(ctx, http.MethodGet, apiURL("get_live_streams"), headers, maxIPTVAPIResponseBytes, label, secrets...)
	if err != nil {
		return nil, err
	}
	var rawStreams []xtreamStream
	if err := json.Unmarshal(streamsBody, &rawStreams); err != nil {
		return nil, nil
	}

	sourceTag := "xtream:" + src.source.ID
	channels := make([]Channel, 0, len(rawStreams))
	for _, stream := range rawStreams {
		streamID := strings.TrimSpace(string(stream.StreamID))
		if streamID == "" {
			continue
		}
		name := strings.TrimSpace(stream.Name)
		if name == "" {
			name = streamID
		}
		liveURL := fmt.Sprintf("%s/live/%s/%s/%s.m3u8",
			base,
			url.PathEscape(src.username),
			url.PathEscape(src.password),
			url.PathEscape(streamID),
		)
		ch := Channel{
			ID:     fmt.Sprintf("xtream:%s:%s", src.source.ID, streamID),
			Name:   name,
			Group:  categories[strings.TrimSpace(string(stream.CategoryID))],
			Logo:   strings.TrimSpace(stream.StreamIcon),
			EPGID:  strings.TrimSpace(string(stream.EPGChannelID)),
			Source: sourceTag,
			Streams: []Stream{{
				URL:      liveURL,
				Source:   sourceTag,
				Priority: src.source.Priority,
			}},
		}
		if flexBool(stream.TVArchive) {
			ch.Catchup = &Catchup{
				Enabled: true,
				Type:    "xtream",
				Days:    flexInt(stream.TVArchiveDuration),
			}
		}
		channels = append(channels, ch)
	}
	return channels, nil
}
