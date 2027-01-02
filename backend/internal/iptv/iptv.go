// Package iptv merges M3U/M3U Plus playlists into a single deduplicated channel
// list with a multi-mirror failover pool (TZ §1 «ТВ (IPTV)», M3.1).
package iptv

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/cache"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

// Catchup describes archive/timeshift metadata advertised by a playlist
// (catchup="append|shift|flussonic-hls", catchup-days, catchup-source,
// timeshift). The Hub stores and exposes it; playback uses the template later.
type Catchup struct {
	Enabled        bool   `json:"enabled"`
	Type           string `json:"type,omitempty"`
	Days           int    `json:"days,omitempty"`
	Source         string `json:"source,omitempty"`
	TimeshiftHours int    `json:"timeshift_hours,omitempty"`
}

// Stream is one mirror URL of a channel.
type Stream struct {
	URL      string `json:"url"`
	Source   string `json:"source"`
	Priority int    `json:"priority"`
}

// Channel is a deduplicated IPTV channel with its failover mirrors and EPG.
type Channel struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Group          string    `json:"group"`
	Logo           string    `json:"logo,omitempty"`
	EPGID          string    `json:"epg_id,omitempty"`
	Catchup        *Catchup  `json:"catchup,omitempty"`
	Streams        []Stream  `json:"streams"`
	Programs       []Program `json:"programs,omitempty"`
	CurrentProgram *Program  `json:"current_program,omitempty"`
	NextProgram    *Program  `json:"next_program,omitempty"`
	Source         string    `json:"source,omitempty"`
	AceStreamID    string    `json:"ace_stream_id,omitempty"`
	HasAceStream   bool      `json:"has_acestream,omitempty"`
}

// Service fetches, merges and caches IPTV channels.
type Service struct {
	playlists      []manifest.IPTVPlaylist
	xtreamSources  []xtreamSource
	stalkerSources []stalkerSource
	aceStream      *AceStream
	epgURLs        []string
	clientFor      func(rawURL string) *http.Client
	ttl            time.Duration
	now            func() time.Time
	persistent     *cache.Store
	mu             sync.Mutex
	cached         []Channel
	channelEPG     map[string][]Program
	fetchedAt      time.Time
}

// invalidateLocked drops the cached channel list and matched EPG. The caller
// must hold s.mu.
func (s *Service) invalidateLocked() {
	s.cached = nil
	s.channelEPG = nil
	s.fetchedAt = time.Time{}
}

// WithCacheStore enables persistent SQLite caching for XMLTV EPG data.
func (s *Service) WithCacheStore(store *cache.Store) *Service {
	s.persistent = store
	return s
}

func filterPlaylists(playlists []manifest.IPTVPlaylist) []manifest.IPTVPlaylist {
	active := make([]manifest.IPTVPlaylist, 0, len(playlists))
	for _, pl := range playlists {
		if !pl.Enabled || manifest.IsPlaceholder(pl.URL) {
			continue
		}
		if !strings.HasPrefix(pl.URL, "http://") && !strings.HasPrefix(pl.URL, "https://") {
			continue
		}
		active = append(active, pl)
	}
	return active
}

// WithEPGURLs configures XMLTV (gzip) EPG sources used to enrich channels.
func (s *Service) WithEPGURLs(urls []string) *Service {
	s.mu.Lock()
	s.epgURLs = append([]string(nil), urls...)
	s.mu.Unlock()
	return s
}

// SetSources atomically replaces IPTV playlists, EPG URLs and TTL after a
// manifest hot reload and invalidates the cached channel list. Separately
// configured Xtream/Stalker sources and the AceStream engine are preserved.
func (s *Service) SetSources(playlists []manifest.IPTVPlaylist, epgURLs []string, ttl time.Duration) {
	active := filterPlaylists(playlists)
	s.mu.Lock()
	s.playlists = active
	s.epgURLs = append([]string(nil), epgURLs...)
	if ttl > 0 {
		s.ttl = ttl
	}
	s.invalidateLocked()
	s.mu.Unlock()
}

// NewService creates an IPTV service. Placeholder and disabled playlists are ignored.
func NewService(playlists []manifest.IPTVPlaylist, clientFor func(string) *http.Client, ttl time.Duration) *Service {
	active := filterPlaylists(playlists)
	if clientFor == nil {
		clientFor = func(string) *http.Client { return &http.Client{Timeout: 15 * time.Second} }
	}
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	return &Service{playlists: active, clientFor: clientFor, ttl: ttl, now: time.Now}
}

// ActivePlaylists returns the number of playlists that will be fetched.
func (s *Service) ActivePlaylists() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.playlists)
}

// ActiveSources returns the total number of active sources across M3U
// playlists, Xtream Codes and Stalker Portal providers.
func (s *Service) ActiveSources() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.playlists) + len(s.xtreamSources) + len(s.stalkerSources)
}

// Channels returns the merged channel list, refreshing from playlists,
// Xtream/Stalker sources and EPG when the TTL expires.
func (s *Service) Channels(ctx context.Context) ([]Channel, error) {
	s.mu.Lock()
	playlists := append([]manifest.IPTVPlaylist(nil), s.playlists...)
	xtream := append([]xtreamSource(nil), s.xtreamSources...)
	stalker := append([]stalkerSource(nil), s.stalkerSources...)
	epgURLs := append([]string(nil), s.epgURLs...)
	ttl := s.ttl
	engine := s.aceStream
	if len(s.cached) > 0 && s.now().Before(s.fetchedAt.Add(ttl)) {
		out := append([]Channel(nil), s.cached...)
		s.mu.Unlock()
		applyAceAvailability(out, engine)
		return out, nil
	}
	s.mu.Unlock()
	// EPG sources are large; start downloading them in parallel with the
	// playlist refresh so the overall request stays within the HTTP timeout.
	type epgFetch struct {
		data *epgDataset
		err  error
	}
	epgCh := make(chan epgFetch, 1)
	go func() {
		data, epgErr := s.fetchEPG(ctx, epgURLs, ttl)
		epgCh <- epgFetch{data: data, err: epgErr}
	}()
	channels, err := s.fetchAll(ctx, playlists, xtream, stalker)
	if err != nil {
		return nil, err
	}
	epgResult := <-epgCh
	resolvedEPG := map[string][]Program{}
	if epgResult.err == nil && epgResult.data != nil && len(epgResult.data.Programs) > 0 {
		resolvedEPG = applyEPGData(channels, *epgResult.data, s.now())
	}
	applyAceAvailability(channels, engine)
	s.mu.Lock()
	s.cached = channels
	s.channelEPG = resolvedEPG
	s.fetchedAt = s.now()
	s.mu.Unlock()
	out := append([]Channel(nil), channels...)
	return out, nil
}

type fetchResult struct {
	channels []Channel
	err      error
}

func (s *Service) fetchAll(ctx context.Context, playlists []manifest.IPTVPlaylist, xtream []xtreamSource, stalker []stalkerSource) ([]Channel, error) {
	type fetchTask struct {
		label string
		fetch func(context.Context) ([]Channel, error)
	}
	tasks := make([]fetchTask, 0, len(playlists)+len(xtream)+len(stalker))
	for _, pl := range playlists {
		pl := pl
		tasks = append(tasks, fetchTask{
			label: "playlist " + pl.ID,
			fetch: func(ctx context.Context) ([]Channel, error) { return s.fetchPlaylist(ctx, pl) },
		})
	}
	for _, src := range xtream {
		src := src
		tasks = append(tasks, fetchTask{
			label: "xtream " + src.source.ID,
			fetch: func(ctx context.Context) ([]Channel, error) { return s.fetchXtream(ctx, src) },
		})
	}
	for _, src := range stalker {
		src := src
		tasks = append(tasks, fetchTask{
			label: "stalker " + src.source.ID,
			fetch: func(ctx context.Context) ([]Channel, error) { return s.fetchStalker(ctx, src) },
		})
	}
	if len(tasks) == 0 {
		return nil, fmt.Errorf("нет активных IPTV-источников (плейлисты, Xtream и Stalker выключены или содержат заглушки)")
	}
	results := make([]fetchResult, len(tasks))
	var wg sync.WaitGroup
	for i, task := range tasks {
		i, task := i, task
		wg.Add(1)
		go func() {
			defer wg.Done()
			channels, err := task.fetch(ctx)
			results[i] = fetchResult{channels: channels, err: err}
		}()
	}
	wg.Wait()
	merged := map[string]*Channel{}
	order := make([]string, 0)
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
		for _, ch := range res.channels {
			key := channelKey(ch)
			existing, ok := merged[key]
			if !ok {
				copyCh := ch
				copyCh.Streams = append([]Stream(nil), ch.Streams...)
				merged[key] = &copyCh
				order = append(order, key)
				continue
			}
			mergeInto(existing, ch)
		}
	}
	if successes == 0 {
		return nil, fmt.Errorf("ни один IPTV-источник не загрузился: %w", firstErr)
	}
	out := make([]Channel, 0, len(order))
	for _, key := range order {
		ch := merged[key]
		sort.SliceStable(ch.Streams, func(i, j int) bool {
			if ch.Streams[i].Priority != ch.Streams[j].Priority {
				return ch.Streams[i].Priority < ch.Streams[j].Priority
			}
			return ch.Streams[i].URL < ch.Streams[j].URL
		})
		out = append(out, *ch)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func (s *Service) fetchPlaylist(ctx context.Context, pl manifest.IPTVPlaylist) ([]Channel, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, pl.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := s.httpClientFor(pl.URL).Do(req)
	if err != nil {
		return nil, fmt.Errorf("плейлист %s: %w", pl.ID, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("плейлист %s: HTTP %d", pl.ID, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("плейлист %s: %w", pl.ID, err)
	}
	channels, err := ParseM3U(strings.NewReader(string(body)), pl.ID, pl.Priority)
	if err != nil {
		return nil, fmt.Errorf("плейлист %s: %w", pl.ID, err)
	}
	return channels, nil
}

var attrPattern = regexp.MustCompile(`([A-Za-z0-9_-]+)="([^"]*)"`)

// ParseM3U parses M3U / M3U Plus text into channels. Stream URLs are the
// non-comment lines following #EXTINF entries; #EXTVLCOPT/#KODIPROP are skipped.
func ParseM3U(r io.Reader, source string, priority int) ([]Channel, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var channels []Channel
	var pending *Channel
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\uFEFF"))
		if line == "" {
			continue
		}
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "#EXTINF"):
			attrsRaw := line
			name := ""
			if comma := strings.LastIndex(line, ","); comma >= 0 {
				name = strings.TrimSpace(line[comma+1:])
				attrsRaw = line[:comma]
			}
			attrs := map[string]string{}
			for _, match := range attrPattern.FindAllStringSubmatch(attrsRaw, -1) {
				attrs[strings.ToLower(match[1])] = strings.TrimSpace(match[2])
			}
			if name == "" {
				name = strings.TrimSpace(attrs["tvg-name"])
			}
			if name == "" {
				pending = nil
				continue
			}
			pending = &Channel{
				Name:    name,
				Group:   attrs["group-title"],
				Logo:    attrs["tvg-logo"],
				EPGID:   attrs["tvg-id"],
				Catchup: parseCatchup(attrs),
			}
		case strings.HasPrefix(line, "#"):
			continue
		default:
			if pending == nil {
				continue
			}
			url := line
			lowerURL := strings.ToLower(url)
			isACE := strings.HasPrefix(lowerURL, aceStreamPrefix)
			if !isACE && !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") &&
				!strings.HasPrefix(url, "udp://") && !strings.HasPrefix(url, "rtp://") {
				pending = nil
				continue
			}
			var aceID string
			if isACE {
				parsedID, ok := acestreamIDFromURL(url)
				if !ok {
					pending = nil
					continue
				}
				aceID = parsedID
			}
			ch := *pending
			ch.ID = channelKey(ch)
			ch.AceStreamID = aceID
			ch.Streams = []Stream{{URL: url, Source: source, Priority: priority}}
			channels = append(channels, ch)
			pending = nil
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("чтение M3U: %w", err)
	}
	return channels, nil
}

// channelKey deduplicates channels by normalized EPG id, then by normalized name.
func parseCatchup(attrs map[string]string) *Catchup {
	catchupType := strings.TrimSpace(attrs["catchup"])
	source := strings.TrimSpace(attrs["catchup-source"])
	days := parseNonNegativeInt(attrs["catchup-days"])
	timeshift := parseNonNegativeInt(attrs["timeshift"])
	// Some playlists use catchup="default" or "true"; treat any non-disabled
	// value as enabled archive support.
	enabled := catchupType != "" && !strings.EqualFold(catchupType, "disabled") && !strings.EqualFold(catchupType, "false")
	if !enabled && (source != "" || days > 0 || timeshift > 0) {
		enabled = true
	}
	if !enabled {
		return nil
	}
	return &Catchup{
		Enabled:        true,
		Type:           catchupType,
		Days:           days,
		Source:         source,
		TimeshiftHours: timeshift,
	}
}

func parseNonNegativeInt(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0
	}
	if v > 100000 {
		return 100000
	}
	return v
}

func channelKey(ch Channel) string {
	if id := normalize(ch.EPGID); id != "" {
		return "epg:" + id
	}
	return "name:" + normalize(ch.Name)
}

func normalize(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	fields := strings.Fields(value)
	return strings.Join(fields, " ")
}

func mergeInto(existing *Channel, other Channel) {
	if existing.Group == "" {
		existing.Group = other.Group
	}
	if existing.Logo == "" {
		existing.Logo = other.Logo
	}
	if existing.EPGID == "" {
		existing.EPGID = other.EPGID
	}
	if existing.AceStreamID == "" {
		existing.AceStreamID = other.AceStreamID
	}
	if existing.Catchup == nil && other.Catchup != nil {
		copied := *other.Catchup
		existing.Catchup = &copied
	} else if existing.Catchup != nil && other.Catchup != nil {
		if existing.Catchup.Type == "" {
			existing.Catchup.Type = other.Catchup.Type
		}
		if existing.Catchup.Source == "" {
			existing.Catchup.Source = other.Catchup.Source
		}
		if existing.Catchup.Days == 0 {
			existing.Catchup.Days = other.Catchup.Days
		}
		if existing.Catchup.TimeshiftHours == 0 {
			existing.Catchup.TimeshiftHours = other.Catchup.TimeshiftHours
		}
	}
	seen := make(map[string]bool, len(existing.Streams))
	for _, stream := range existing.Streams {
		seen[stream.URL] = true
	}
	for _, stream := range other.Streams {
		if !seen[stream.URL] {
			existing.Streams = append(existing.Streams, stream)
			seen[stream.URL] = true
		}
	}
}
