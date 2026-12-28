package iptv

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

// Program is one XMLTV EPG entry.
type Program struct {
	ChannelID string    `json:"-"`
	Title     string    `json:"title"`
	Desc      string    `json:"description,omitempty"`
	Start     time.Time `json:"start"`
	Stop      time.Time `json:"stop"`
}

type xmltvDoc struct {
	ChannelIDs []string         `xml:"channel"`
	Programmes []xmltvProgramme `xml:"programme"`
}

type xmltvProgramme struct {
	Start   string `xml:"start,attr"`
	Stop    string `xml:"stop,attr"`
	Channel string `xml:"channel,attr"`
	Title   string `xml:"title"`
	Desc    string `xml:"desc"`
}

var xmltvLayouts = []string{"20060102150405 -0700", "20060102150405-0700", "20060102150405 -0700", "20060102150405"}

// ParseXMLTV parses XMLTV text (optionally gzip-compressed) into programmes
// grouped by channel id and sorted by start time.
func ParseXMLTV(r io.Reader) (map[string][]Program, error) {
	buffered := bufio.NewReader(r)
	header, _ := buffered.Peek(2)
	var reader io.Reader = buffered
	if len(header) == 2 && header[0] == 0x1f && header[1] == 0x8b {
		gz, err := gzip.NewReader(buffered)
		if err != nil {
			return nil, fmt.Errorf("EPG gzip: %w", err)
		}
		defer gz.Close()
		reader = gz
	}
	decoder := xml.NewDecoder(io.LimitReader(reader, 64<<20))
	var doc xmltvDoc
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("EPG XMLTV: %w", err)
	}
	out := map[string][]Program{}
	for _, raw := range doc.Programmes {
		channelID := strings.TrimSpace(raw.Channel)
		title := strings.TrimSpace(raw.Title)
		start, okStart := parseXMLTVTime(raw.Start)
		stop, okStop := parseXMLTVTime(raw.Stop)
		if channelID == "" || title == "" || !okStart || !okStop || !stop.After(start) {
			continue
		}
		out[channelID] = append(out[channelID], Program{
			ChannelID: channelID,
			Title:     title,
			Desc:      strings.TrimSpace(raw.Desc),
			Start:     start,
			Stop:      stop,
		})
	}
	for id := range out {
		programs := out[id]
		sort.SliceStable(programs, func(i, j int) bool { return programs[i].Start.Before(programs[j].Start) })
		out[id] = programs
	}
	return out, nil
}

func parseXMLTVTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	for _, layout := range xmltvLayouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func epgCacheKey(rawURL string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawURL)))
	return "iptv:epg:v1:" + hex.EncodeToString(sum[:12])
}

func (s *Service) fetchEPG(ctx context.Context, epgURLs []string, ttl time.Duration) (map[string][]Program, error) {
	if len(epgURLs) == 0 {
		return nil, nil
	}
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	merged := map[string][]Program{}
	successes := 0
	var firstErr error
	for _, rawURL := range epgURLs {
		if manifest.IsPlaceholder(rawURL) {
			continue
		}
		if s.persistent != nil {
			if data, found, err := s.persistent.Get(ctx, epgCacheKey(rawURL)); err == nil && found {
				var cached map[string][]Program
				if json.Unmarshal(data, &cached) == nil && len(cached) > 0 {
					successes++
					for id, programs := range cached {
						merged[id] = append(merged[id], programs...)
					}
					continue
				}
			}
		}
		reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
		resp, err := s.clientFor(rawURL).Do(req)
		if err != nil {
			cancel()
			if firstErr == nil {
				firstErr = fmt.Errorf("EPG %s: %w", rawURL, err)
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			cancel()
			if firstErr == nil {
				firstErr = fmt.Errorf("EPG %s: HTTP %d", rawURL, resp.StatusCode)
			}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 48<<20))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			if firstErr == nil {
				firstErr = readErr
			}
			continue
		}
		parsed, parseErr := ParseXMLTV(bytes.NewReader(body))
		if parseErr != nil {
			if firstErr == nil {
				firstErr = parseErr
			}
			continue
		}
		successes++
		for id, programs := range parsed {
			merged[id] = append(merged[id], programs...)
		}
		if s.persistent != nil {
			if data, err := json.Marshal(parsed); err == nil {
				_ = s.persistent.Set(ctx, epgCacheKey(rawURL), data, ttl)
			}
		}
	}
	if successes == 0 && len(merged) == 0 {
		if firstErr == nil {
			return nil, nil
		}
		return nil, firstErr
	}
	for id, programs := range merged {
		sort.SliceStable(programs, func(i, j int) bool { return programs[i].Start.Before(programs[j].Start) })
		merged[id] = programs
	}
	return merged, nil
}

// EPG grid window returned with each channel: a couple of hours of history for
// catch-up and a forward schedule for the programme grid.
const (
	epgGridPast    = 2 * time.Hour
	epgGridFuture  = 12 * time.Hour
	maxEPGPrograms = 64
)

// applyEPG fills the schedule window plus CurrentProgram/NextProgram for
// channels that match by tvg-id.
func applyEPG(channels []Channel, epg map[string][]Program, now time.Time) {
	if len(epg) == 0 {
		return
	}
	windowStart := now.Add(-epgGridPast)
	windowEnd := now.Add(epgGridFuture)
	for i := range channels {
		programs := epg[channels[i].EPGID]
		if len(programs) == 0 {
			continue
		}
		channels[i].Programs = nil
		for j := range programs {
			p := programs[j]
			if !now.Before(p.Start) && now.Before(p.Stop) {
				copyP := p
				channels[i].CurrentProgram = &copyP
			} else if p.Start.After(now) && channels[i].NextProgram == nil {
				copyP := p
				channels[i].NextProgram = &copyP
			}
			if p.Stop.After(windowStart) && p.Start.Before(windowEnd) && len(channels[i].Programs) < maxEPGPrograms {
				channels[i].Programs = append(channels[i].Programs, p)
			}
		}
	}
}
