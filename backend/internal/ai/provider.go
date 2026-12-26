package ai

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

// Provider exposes active AI-series feeds as a catalog provider.
type Provider struct {
	feeds     []manifest.AIFeed
	clientFor func(rawURL string) *http.Client
	logger    *zap.Logger
}

// NewProvider builds the AI feeds provider. Only enabled feeds with real
// (non-placeholder) http(s) URLs are fetched; REPLACE_WITH_* entries are
// skipped entirely.
func NewProvider(feeds []manifest.AIFeed, clientFor func(rawURL string) *http.Client, logger *zap.Logger) *Provider {
	if clientFor == nil {
		clientFor = func(string) *http.Client { return &http.Client{Timeout: 10 * time.Second} }
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	active := make([]manifest.AIFeed, 0, len(feeds))
	for _, feed := range feeds {
		if !feed.Enabled || manifest.IsPlaceholder(feed.URL) {
			continue
		}
		if !strings.HasPrefix(feed.URL, "http://") && !strings.HasPrefix(feed.URL, "https://") {
			continue
		}
		active = append(active, feed)
	}
	return &Provider{feeds: active, clientFor: clientFor, logger: logger}
}

// ActiveFeeds returns the number of feeds that will actually be fetched.
func (p *Provider) ActiveFeeds() int { return len(p.feeds) }

// ID implements catalog.Provider.
func (p *Provider) ID() string { return "curated_ai_catalog" }

// Categories implements catalog.Provider.
func (p *Provider) Categories() []string { return []string{"ai_series"} }

type feedItem struct {
	feed  manifest.AIFeed
	entry Entry
}

func (p *Provider) fetchFeed(ctx context.Context, feed manifest.AIFeed) ([]Entry, error) {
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
		return nil, fmt.Errorf("фид %s: HTTP %d", feed.ID, resp.StatusCode)
	}
	body, err := LimitReaderBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("фид %s: %w", feed.ID, err)
	}
	entries, err := ParseFeed(body, feed.Tags...)
	if err != nil {
		return nil, fmt.Errorf("фид %s: %w", feed.ID, err)
	}
	return entries, nil
}

// fetchAll fetches every active feed concurrently. Partial failures are
// reported in the error string only when nothing succeeded.
func (p *Provider) fetchAll(ctx context.Context) ([]feedItem, error) {
	if len(p.feeds) == 0 {
		return nil, fmt.Errorf("нет активных ИИ-фидов (все выключены или содержат заглушки REPLACE_WITH_*)")
	}
	type result struct {
		feed    manifest.AIFeed
		entries []Entry
		err     error
	}
	results := make([]result, len(p.feeds))
	var wg sync.WaitGroup
	for i, feed := range p.feeds {
		i, feed := i, feed
		wg.Add(1)
		go func() {
			defer wg.Done()
			entries, err := p.fetchFeed(ctx, feed)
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
			p.logger.Warn("AI feed failed", zap.String("feed", res.feed.ID), zap.Error(res.err))
			continue
		}
		successes++
		for _, entry := range res.entries {
			items = append(items, feedItem{feed: res.feed, entry: entry})
		}
	}
	if successes == 0 {
		return nil, fmt.Errorf("ни один ИИ-фид не ответил: %v", firstErr)
	}
	return items, nil
}

func toCard(item feedItem) catalog.MediaCard {
	entry := item.entry
	card := catalog.MediaCard{
		ID:            "ai:" + item.feed.ID + ":" + entry.ID,
		MediaType:     "ai_series",
		Category:      "ai_series",
		Title:         entry.Title,
		OriginalTitle: entry.Title,
		PosterURL:     entry.ThumbnailURL,
		AIEngineTags:  entry.EngineTags,
	}
	if len(entry.Published) >= 4 {
		year := 0
		for _, r := range entry.Published[:4] {
			if r < '0' || r > '9' {
				year = 0
				break
			}
			year = year*10 + int(r-'0')
		}
		card.Year = year
	}
	return card
}

// Search implements catalog.Provider.
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	items, err := p.fetchAll(ctx)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	cards := make([]catalog.MediaCard, 0)
	for _, item := range items {
		haystack := strings.ToLower(item.entry.Title + " " + item.entry.Description + " " + strings.Join(item.entry.EngineTags, " "))
		if needle != "" && !strings.Contains(haystack, needle) {
			continue
		}
		cards = append(cards, toCard(item))
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

// Home implements catalog.HomeProvider.
func (p *Provider) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	if category != "" && category != "ai_series" {
		return nil, nil
	}
	items, err := p.fetchAll(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	cards := make([]catalog.MediaCard, 0, len(items))
	for _, item := range items {
		card := toCard(item)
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
	return []catalog.Shelf{{ID: "ai_series", Title: "ИИ-сериалы", Items: cards}}, nil
}
