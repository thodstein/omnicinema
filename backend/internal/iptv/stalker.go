package iptv

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

// Stalker Portal (MAC-auth) adapter (D10, ideas from 4gray/iptvnator, MIT).
// Protocol: handshake returns a bearer token, get_all_channels returns channel
// entries whose `cmd` is `ffmpeg http://...`. The MAC address comes from env
// (mac_env) and is sent only as a Cookie header; it never appears in errors.
const (
	stalkerUserAgent = "Mozilla/5.0 (QtEmbedded; U; Linux; C) AppleWebKit/533.3 (KHTML, like Gecko) MAG200 stbapp ver: 2 rev: 250 Safari/533.3"
	stalkerCookieFmt = "mac=%s; stb_lang=en; timezone=Europe/Moscow"
)

var stalkerStreamURLPattern = regexp.MustCompile(`(?i)https?://[^\s"'<>|]+`)

type stalkerSource struct {
	source manifest.IPTVStalkerSource
	mac    string
}

// SetStalkerSources configures enabled Stalker Portal sources. Sources with a
// missing env MAC address, placeholder/invalid base URL or without an id are
// skipped silently. Playlist configuration and cache TTL are preserved.
func (s *Service) SetStalkerSources(sources []manifest.IPTVStalkerSource, env EnvLookup) {
	active := make([]stalkerSource, 0, len(sources))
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
		macEnv := strings.TrimSpace(src.MACEnv)
		if macEnv == "" {
			continue
		}
		mac := strings.TrimSpace(env(macEnv))
		if mac == "" {
			continue
		}
		src.ID = id
		src.BaseURL = base
		active = append(active, stalkerSource{source: src, mac: mac})
	}
	s.mu.Lock()
	s.stalkerSources = active
	s.invalidateLocked()
	s.mu.Unlock()
}

type stalkerChannel struct {
	ID                flexString `json:"id"`
	Name              string     `json:"name"`
	Cmd               string     `json:"cmd"`
	Logo              string     `json:"logo"`
	Number            flexString `json:"number"`
	XMLTVID           flexString `json:"xmltv_id"`
	TVArchive         flexString `json:"tv_archive"`
	TVArchiveDuration flexString `json:"tv_archive_duration"`
}

// extractStalkerStreamURL pulls the first http(s) URL out of a Stalker `cmd`
// value such as `ffmpeg http://host/live/user/pass/123.m3u8`.
func extractStalkerStreamURL(cmd string) string {
	match := stalkerStreamURLPattern.FindString(strings.TrimSpace(cmd))
	return strings.TrimSpace(match)
}

func stalkerHeaders(mac, token string) map[string]string {
	headers := map[string]string{
		"Accept":     "*/*",
		"User-Agent": stalkerUserAgent,
		"Cookie":     fmt.Sprintf(stalkerCookieFmt, mac),
	}
	if token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	return headers
}

// fetchStalker performs the Stalker handshake and fetches all ITV channels.
// Invalid tokens/payloads are skipped silently (nil channels, nil error);
// transport/HTTP failures are returned as errors for partial-failure handling.
func (s *Service) fetchStalker(ctx context.Context, src stalkerSource) ([]Channel, error) {
	label := "stalker " + src.source.ID
	base := strings.TrimRight(src.source.BaseURL, "/")

	handshakeURL := base + "/portal.php?type=stb&action=handshake&token=&JsHttpRequest=1-xml"
	handshakeBody, err := s.doIPTVRequest(ctx, http.MethodGet, handshakeURL, stalkerHeaders(src.mac, ""), maxIPTVAPIResponseBytes, label, src.mac)
	if err != nil {
		return nil, err
	}
	var handshake struct {
		JS struct {
			Token flexString `json:"token"`
		} `json:"js"`
	}
	if err := json.Unmarshal(handshakeBody, &handshake); err != nil {
		return nil, nil
	}
	token := strings.TrimSpace(string(handshake.JS.Token))
	if token == "" {
		return nil, nil
	}

	channelsURL := base + "/portal.php?type=itv&action=get_all_channels&JsHttpRequest=1-xml"
	channelsBody, err := s.doIPTVRequest(ctx, http.MethodGet, channelsURL, stalkerHeaders(src.mac, token), maxIPTVAPIResponseBytes, label, src.mac, token)
	if err != nil {
		return nil, err
	}
	var payload struct {
		JS struct {
			Data []stalkerChannel `json:"data"`
		} `json:"js"`
	}
	if err := json.Unmarshal(channelsBody, &payload); err != nil {
		return nil, nil
	}

	sourceTag := "stalker:" + src.source.ID
	channels := make([]Channel, 0, len(payload.JS.Data))
	for _, entry := range payload.JS.Data {
		id := strings.TrimSpace(string(entry.ID))
		if id == "" {
			continue
		}
		streamURL := extractStalkerStreamURL(entry.Cmd)
		if streamURL == "" {
			continue
		}
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			name = id
		}
		ch := Channel{
			ID:     fmt.Sprintf("stalker:%s:%s", src.source.ID, id),
			Name:   name,
			Logo:   strings.TrimSpace(entry.Logo),
			EPGID:  strings.TrimSpace(string(entry.XMLTVID)),
			Source: sourceTag,
			Streams: []Stream{{
				URL:      streamURL,
				Source:   sourceTag,
				Priority: src.source.Priority,
			}},
		}
		if flexBool(entry.TVArchive) {
			ch.Catchup = &Catchup{
				Enabled: true,
				Type:    "stalker",
				Days:    flexInt(entry.TVArchiveDuration),
			}
		}
		channels = append(channels, ch)
	}
	return channels, nil
}
