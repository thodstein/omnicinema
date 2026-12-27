// Package mediafeeds exposes declarative RSS/Atom/JSON feeds (concerts, clips,
// etc.) as catalog providers. It reuses the native feed parser and oEmbed
// enrichment from the AI package without hardcoding any external domains.
package mediafeeds

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/ai"
	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

// Options configures a media feed provider.
type Options struct {
	ID                 string
	Category           string
	MediaType          string
	ShelfID            string
	ShelfTitle         string
	Feeds              []manifest.AIFeed
	ClientFor          func(rawURL string) *http.Client
	Logger             *zap.Logger
	OEmbed             bool
	AllowPrivateOEmbed bool
}

// Provider converts feed entries into MediaCards of a single category.
type Provider struct {
	id, category, mediaType, shelfID, shelfTitle string
	feeds                                        []manifest.AIFeed
	clientFor                                    func(rawURL string) *http.Client
	logger                                       *zap.Logger
	oembed                                       bool
	allowPrivateOEmbed                           bool
}

// NewProvider builds a provider; disabled feeds and REPLACE_WITH_* URLs are
// skipped and never fetched.
func NewProvider(opts Options) *Provider {
	if strings.TrimSpace(opts.ID) == "" {
		opts.ID = "mediafeeds_" + opts.Category
	}
	if opts.ShelfID == "" {
		opts.ShelfID = opts.Category
	}
	if opts.ShelfTitle == "" {
		opts.ShelfTitle = opts.Category
	}
	if opts.ClientFor == nil {
		opts.ClientFor = func(string) *http.Client { return &http.Client{Timeout: 10 * time.Second} }
	}
	if opts.Logger == nil {
		opts.Logger = zap.NewNop()
	}
	active := make([]manifest.AIFeed, 0, len(opts.Feeds))
	for _, feed := range opts.Feeds {
		if !feed.Enabled || manifest.IsPlaceholder(feed.URL) {
			continue
		}
		if !isHTTPURL(feed.URL) {
			continue
		}
		active = append(active, feed)
	}
	return &Provider{
		id:                 opts.ID,
		category:           opts.Category,
		mediaType:          opts.MediaType,
		shelfID:            opts.ShelfID,
		shelfTitle:         opts.ShelfTitle,
		feeds:              active,
		clientFor:          opts.ClientFor,
		logger:             opts.Logger,
		oembed:             opts.OEmbed,
		allowPrivateOEmbed: opts.AllowPrivateOEmbed,
	}
}

// ID implements catalog.Provider.
func (p *Provider) ID() string { return p.id }

// Categories implements catalog.Provider.
func (p *Provider) Categories() []string {
	if p.category == "" {
		return nil
	}
	return []string{p.category}
}

// ActiveFeeds returns the number of fetchable feeds.
func (p *Provider) ActiveFeeds() int { return len(p.feeds) }

type feedItem struct {
	feed  manifest.AIFeed
	entry ai.Entry
}

func (p *Provider) fetchFeed(ctx context.Context, feed manifest.AIFeed) ([]ai.Entry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feed.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/json, */*;q=0.5")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := p.clientFor(feed.URL).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("фид %s: HTTP %d", feed.ID, resp.StatusCode)
	}
	body, err := ai.LimitReaderBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("фид %s: %w", feed.ID, err)
	}
	entries, err := ai.ParseFeed(body, feed.Tags...)
	if err != nil {
		return nil, fmt.Errorf("фид %s: %w", feed.ID, err)
	}
	if p.oembed || strings.TrimSpace(feed.OEmbedURL) != "" {
		// Only enrich entries that actually miss title/thumbnail; Atom/RSS
		// feeds already carry both, so oEmbed calls are avoided for them.
		needIdx := make([]int, 0, len(entries))
		subset := make([]ai.Entry, 0, len(entries))
		for i, entry := range entries {
			if strings.TrimSpace(entry.Title) == "" || strings.TrimSpace(entry.ThumbnailURL) == "" {
				needIdx = append(needIdx, i)
				subset = append(subset, entry)
			}
		}
		if len(subset) > 0 {
			resolver := ai.OEmbedResolver{
				ClientFor:         p.clientFor,
				TemplateURL:       feed.OEmbedURL,
				FallbackDiscovery: p.oembed,
				AllowPrivateHosts: p.allowPrivateOEmbed,
			}
			enriched := ai.EnrichEntries(ctx, subset, resolver)
			for j, idx := range needIdx {
				entries[idx] = enriched[j]
			}
		}
	}
	return entries, nil
}

func (p *Provider) fetchAll(ctx context.Context) ([]feedItem, error) {
	if len(p.feeds) == 0 {
		return nil, fmt.Errorf("нет активных фидов категории %s", p.category)
	}
	type result struct {
		feed    manifest.AIFeed
		entries []ai.Entry
		err     error
	}
	results := make([]result, len(p.feeds))
	var wg sync.WaitGroup
	for i, feed := range p.feeds {
		i, feed := i, feed
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Bound each feed independently so one unreachable host cannot hold
			// the whole catalog/streams request until the global 4.5s deadline.
			feedCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			entries, err := p.fetchFeed(feedCtx, feed)
			results[i] = result{feed: feed, entries: entries, err: err}
		}()
	}
	wg.Wait()
	var items []feedItem
	successes := 0
	var firstErr error
	for _, res := range results {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			p.logger.Warn("media feed failed", zap.String("feed", res.feed.ID), zap.Error(res.err))
			continue
		}
		successes++
		for _, entry := range res.entries {
			items = append(items, feedItem{feed: res.feed, entry: entry})
		}
	}
	if successes == 0 {
		return nil, fmt.Errorf("ни один фид категории %s не ответил: %v", p.category, firstErr)
	}
	return items, nil
}

func (p *Provider) toCard(item feedItem) catalog.MediaCard {
	entry := item.entry
	poster := ""
	if isHTTPURL(entry.ThumbnailURL) {
		poster = entry.ThumbnailURL
	}
	source := ""
	if isHTTPURL(entry.URL) {
		source = entry.URL
	}
	card := catalog.MediaCard{
		ID:            "feeds:" + p.category + ":" + item.feed.ID + ":" + entry.ID,
		MediaType:     p.mediaType,
		Category:      p.category,
		Title:         entry.Title,
		OriginalTitle: entry.Title,
		PosterURL:     poster,
		SourceURL:     source,
		AIEngineTags:  entry.EngineTags,
	}
	if year := publishedYear(entry.Published); year > 0 {
		card.Year = year
	}
	return card
}

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func publishedYear(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	for _, layout := range []string{
		time.RFC3339, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822,
		"Mon, 2 Jan 2006 15:04:05 -0700", "2006-01-02",
	} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.Year()
		}
	}
	if len(raw) >= 4 {
		year := 0
		for _, r := range raw[:4] {
			if r < '0' || r > '9' {
				return 0
			}
			year = year*10 + int(r-'0')
		}
		return year
	}
	return 0
}

// Search implements catalog.Provider.
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	items, err := p.fetchAll(ctx)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	cards := make([]catalog.MediaCard, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		haystack := strings.ToLower(item.entry.Title + " " + item.entry.Description + " " + strings.Join(item.entry.EngineTags, " "))
		if needle != "" && !strings.Contains(haystack, needle) {
			continue
		}
		card := p.toCard(item)
		if seen[card.ID] {
			continue
		}
		seen[card.ID] = true
		cards = append(cards, card)
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

// Home implements catalog.HomeProvider.
func (p *Provider) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	if category != "" && category != p.category {
		return nil, nil
	}
	items, err := p.fetchAll(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	cards := make([]catalog.MediaCard, 0, len(items))
	for _, item := range items {
		card := p.toCard(item)
		if seen[card.ID] {
			continue
		}
		seen[card.ID] = true
		cards = append(cards, card)
		if len(cards) >= 40 {
			break
		}
	}
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: p.shelfID, Title: p.shelfTitle, Items: cards}}, nil
}
