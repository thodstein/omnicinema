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
	"sync"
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

// ProgramHit is one EPG search match across the merged channel list.
type ProgramHit struct {
	ChannelID   string    `json:"channel_id"`
	ChannelName string    `json:"channel_name"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Start       time.Time `json:"start"`
	Stop        time.Time `json:"stop"`
	Source      string    `json:"source,omitempty"`
}

type xmltvChannel struct {
	ID           string   `xml:"id,attr"`
	DisplayNames []string `xml:"display-name"`
}

type xmltvDoc struct {
	Channels   []xmltvChannel   `xml:"channel"`
	Programmes []xmltvProgramme `xml:"programme"`
}

type xmltvProgramme struct {
	Start   string `xml:"start,attr"`
	Stop    string `xml:"stop,attr"`
	Channel string `xml:"channel,attr"`
	Title   string `xml:"title"`
	Desc    string `xml:"desc"`
}

var xmltvLayouts = []string{"20060102150405 -0700", "20060102150405-0700", "20060102150405"}

// ParseXMLTV parses XMLTV text (optionally gzip-compressed) into programmes
// grouped by channel id and sorted by start time.
func ParseXMLTV(r io.Reader) (map[string][]Program, error) {
	programs, _, err := parseXMLTVFull(r)
	return programs, err
}

// parseXMLTVFull additionally extracts channel display names used for EPG
// alias matching (`<channel id="..."><display-name>...</display-name>`).
func parseXMLTVFull(r io.Reader) (map[string][]Program, map[string][]string, error) {
	buffered := bufio.NewReader(r)
	header, _ := buffered.Peek(2)
	var reader io.Reader = buffered
	if len(header) == 2 && header[0] == 0x1f && header[1] == 0x8b {
		gz, err := gzip.NewReader(buffered)
		if err != nil {
			return nil, nil, fmt.Errorf("EPG gzip: %w", err)
		}
		defer gz.Close()
		reader = gz
	}
	decoder := xml.NewDecoder(io.LimitReader(reader, 64<<20))
	var doc xmltvDoc
	if err := decoder.Decode(&doc); err != nil {
		return nil, nil, fmt.Errorf("EPG XMLTV: %w", err)
	}
	names := map[string][]string{}
	for _, ch := range doc.Channels {
		id := strings.TrimSpace(ch.ID)
		if id == "" {
			continue
		}
		seen := map[string]bool{}
		for _, raw := range ch.DisplayNames {
			name := strings.TrimSpace(raw)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			names[id] = append(names[id], name)
		}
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
	return out, names, nil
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

// epgDataset is the merged XMLTV data: programmes by channel id plus channel
// display names used for normalized alias matching.
type epgDataset struct {
	Programs map[string][]Program
	Names    map[string][]string
}

// epgCacheEntry is the JSON envelope persisted in SQLite. Legacy entries (a
// bare map[id][]Program) are still decoded by decodeEPGCache.
type epgCacheEntry struct {
	Programs map[string][]Program `json:"programs"`
	Names    map[string][]string  `json:"names,omitempty"`
}

// encodeEPGCache serializes an EPG cache entry as gzip-compressed JSON: large
// XMLTV providers (300k+ programmes) shrink ~10x, which keeps SQLite writes
// fast and bounds the persistent cache size.
func encodeEPGCache(entry epgCacheEntry) ([]byte, error) {
	raw, err := json.Marshal(entry)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeEPGCache(data []byte) (map[string][]Program, map[string][]string, bool) {
	payload := data
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, nil, false
		}
		raw, readErr := io.ReadAll(io.LimitReader(gz, 256<<20))
		_ = gz.Close()
		if readErr != nil {
			return nil, nil, false
		}
		payload = raw
	}
	var entry epgCacheEntry
	if err := json.Unmarshal(payload, &entry); err == nil && (len(entry.Programs) > 0 || len(entry.Names) > 0) {
		return entry.Programs, entry.Names, true
	}
	var legacy map[string][]Program
	if err := json.Unmarshal(payload, &legacy); err == nil && len(legacy) > 0 {
		return legacy, nil, true
	}
	return nil, nil, false
}

func (s *Service) fetchEPG(ctx context.Context, epgURLs []string, ttl time.Duration) (*epgDataset, error) {
	if len(epgURLs) == 0 {
		return nil, nil
	}
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	type sourceResult struct {
		url    string
		parsed map[string][]Program
		names  map[string][]string
		err    error
		cached bool
	}
	results := make([]sourceResult, 0, len(epgURLs))
	pending := make([]string, 0, len(epgURLs))
	for _, rawURL := range epgURLs {
		if manifest.IsPlaceholder(rawURL) {
			continue
		}
		if s.persistent != nil {
			if data, found, err := s.persistent.Get(ctx, epgCacheKey(rawURL)); err == nil && found {
				if cached, names, ok := decodeEPGCache(data); ok {
					results = append(results, sourceResult{url: rawURL, parsed: cached, names: names, cached: true})
					continue
				}
			}
		}
		pending = append(pending, rawURL)
	}
	// Download and parse EPG sources concurrently: each source gets its own
	// 20s budget bounded by the caller context, so one slow or huge provider
	// cannot starve the rest (partial schedules are merged and cached per URL).
	fetched := make([]sourceResult, len(pending))
	var wg sync.WaitGroup
	for i, rawURL := range pending {
		i, rawURL := i, rawURL
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := sourceResult{url: rawURL}
			defer func() { fetched[i] = res }()
			reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
			if err != nil {
				res.err = err
				return
			}
			req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
			resp, err := s.httpClientFor(rawURL).Do(req)
			if err != nil {
				res.err = fmt.Errorf("EPG %s: %w", rawURL, err)
				return
			}
			if resp.StatusCode != http.StatusOK {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
				res.err = fmt.Errorf("EPG %s: HTTP %d", rawURL, resp.StatusCode)
				return
			}
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 48<<20))
			_ = resp.Body.Close()
			if readErr != nil {
				res.err = readErr
				return
			}
			parsed, names, parseErr := parseXMLTVFull(bytes.NewReader(body))
			if parseErr != nil {
				res.err = parseErr
				return
			}
			res.parsed = parsed
			res.names = names
		}()
	}
	wg.Wait()
	results = append(results, fetched...)

	merged := map[string][]Program{}
	mergedNames := map[string][]string{}
	successes := 0
	var firstErr error
	for _, res := range results {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		successes++
		for id, programs := range res.parsed {
			copied := make([]Program, len(programs))
			copy(copied, programs)
			for i := range copied {
				copied[i].ChannelID = id
			}
			merged[id] = append(merged[id], copied...)
		}
		for id, list := range res.names {
			existing := mergedNames[id]
			seen := make(map[string]bool, len(existing))
			for _, name := range existing {
				seen[name] = true
			}
			for _, name := range list {
				if name != "" && !seen[name] {
					existing = append(existing, name)
					seen[name] = true
				}
			}
			mergedNames[id] = existing
		}
		if !res.cached && s.persistent != nil && len(res.parsed) > 0 {
			if data, err := encodeEPGCache(epgCacheEntry{Programs: res.parsed, Names: res.names}); err == nil {
				_ = s.persistent.Set(ctx, epgCacheKey(res.url), data, ttl)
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
	return &epgDataset{Programs: merged, Names: mergedNames}, nil
}

// EPG grid window returned with each channel: a couple of hours of history for
// catch-up and a forward schedule for the programme grid.
const (
	epgGridPast    = 2 * time.Hour
	epgGridFuture  = 12 * time.Hour
	maxEPGPrograms = 64
)

// applyEPG fills the schedule window plus CurrentProgram/NextProgram for
// channels that match by tvg-id or normalized name/alias.
func applyEPG(channels []Channel, epg map[string][]Program, now time.Time) {
	_ = applyEPGData(channels, epgDataset{Programs: epg}, now)
}

// applyEPGData is applyEPG with display names for alias matching. It returns
// the full (unclipped) programme list per matched channel ID so EPG search can
// cover the whole schedule, not only the grid window.
func applyEPGData(channels []Channel, data epgDataset, now time.Time) map[string][]Program {
	resolved := make(map[string][]Program, len(channels))
	if len(data.Programs) == 0 {
		return resolved
	}
	index := newEPGIndex(&data)
	windowStart := now.Add(-epgGridPast)
	windowEnd := now.Add(epgGridFuture)
	for i := range channels {
		_, programs := index.lookup(channels[i])
		if len(programs) == 0 {
			continue
		}
		resolved[channels[i].ID] = programs
		channels[i].Programs = nil
		channels[i].CurrentProgram = nil
		channels[i].NextProgram = nil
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
	return resolved
}

func normalizeSearchText(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, "ё", "е")
	return strings.Join(strings.Fields(value), " ")
}

// SearchPrograms searches EPG programme titles and descriptions of the merged
// channel list for a case-insensitive substring (ё→е normalized). Results are
// sorted by Start ascending; limit is clamped to 1..100 (default 30).
func (s *Service) SearchPrograms(ctx context.Context, query string, limit int) ([]ProgramHit, error) {
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	needle := normalizeSearchText(query)
	hits := make([]ProgramHit, 0)
	if needle == "" {
		return hits, nil
	}
	if _, err := s.Channels(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	channels := append([]Channel(nil), s.cached...)
	channelEPG := make(map[string][]Program, len(s.channelEPG))
	for id, programs := range s.channelEPG {
		channelEPG[id] = append([]Program(nil), programs...)
	}
	s.mu.Unlock()
	for _, ch := range channels {
		programs := channelEPG[ch.ID]
		for _, p := range programs {
			if !strings.Contains(normalizeSearchText(p.Title), needle) &&
				!strings.Contains(normalizeSearchText(p.Desc), needle) {
				continue
			}
			hits = append(hits, ProgramHit{
				ChannelID:   ch.ID,
				ChannelName: ch.Name,
				Title:       p.Title,
				Description: p.Desc,
				Start:       p.Start,
				Stop:        p.Stop,
				Source:      ch.Source,
			})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if !hits[i].Start.Equal(hits[j].Start) {
			return hits[i].Start.Before(hits[j].Start)
		}
		if hits[i].ChannelID != hits[j].ChannelID {
			return hits[i].ChannelID < hits[j].ChannelID
		}
		return hits[i].Title < hits[j].Title
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}
