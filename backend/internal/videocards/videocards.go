// Package videocards contains shared helpers for key-free video metadata
// providers (YouTube, VK Video, OK.ru, PeerTube, RuTube): URL template
// expansion, title/overview cleaning, duration classification and the
// "Все источники" shared gallery shelf contract.
package videocards

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

const (
	// AllSourcesShelfID is the shared gallery shelf. Every video provider
	// contributes its home cards to this shelf; the catalog merges shelves with
	// the same id into one gallery.
	AllSourcesShelfID    = "all_sources"
	AllSourcesShelfTitle = "Все источники"
	// MaxOverviewRunes caps long user-uploaded descriptions.
	MaxOverviewRunes = 900
	// DefaultLimit / MaxLimit bound provider search requests.
	DefaultLimit = 20
	MaxLimit     = 50
	// HomeLimit is the number of cards placed on home shelves.
	HomeLimit = 24
	// MinVideoSeconds drops shorts/clips shorter than one minute.
	MinVideoSeconds = 60
	// ClipMaxSeconds classifies short videos (under five minutes) as clips.
	ClipMaxSeconds = 300
)

var (
	reHTMLTags   = regexp.MustCompile(`<[^>]+>`)
	reWhitespace = regexp.MustCompile(`\s+`)
	reYear       = regexp.MustCompile(`(?:19|20)\d{2}`)
	reSeries     = regexp.MustCompile(`(?i)(?:^|[\s(\[._-])(?:сезон\s*\d+|\d+\s*й?\s*сезон|серия\s*\d+|\d+\s*я?\s*серия|s\d{1,2}\s*e\d{1,2}|s\d{1,2}e\d{1,2})(?:$|[\s)\]!.,_-])`)
	reConcert    = regexp.MustCompile(`(?i)(?:^|[\s(\[._-])(?:концерт\w*|concert|выступлени\w*|фестивал\w*|festival|dj\s*set)(?:$|[\s)\]!.,_-])`)
	reSeriesWord = regexp.MustCompile(`(?i)(?:^|[\s(\[._-])сериал\w*(?:$|[\s)\]!.,_-])`)
)

// Bad title markers identify trailers, reviews and other non-movie uploads.
var badTitleMarkers = []string{
	"трейлер", "trailer", "тизер", "teaser", "обзор", "реакц", "reaction",
	"разбор", "прохожд", "летсплей", "letsplay", "сборник", "нарезк",
	"лучшие моменты", "прикол", "смешн", "анонс", "промо", "promo", "реклама",
	"интервью", "подкаст", "podcast", "викторин", "квиз", "quiz",
}

// RenderTemplate expands {name} placeholders from vars. Unknown placeholders
// are left untouched (manifest validation rejects them before the provider is
// constructed).
func RenderTemplate(tmpl string, vars map[string]string) string {
	out := strings.TrimSpace(tmpl)
	for key, value := range vars {
		out = strings.ReplaceAll(out, "{"+key+"}", value)
	}
	return out
}

// Shelves builds the two home shelves every video source contributes: its own
// shelf and the shared "Все источники" gallery shelf.
func Shelves(ownID, ownTitle string, cards []catalog.MediaCard) []catalog.Shelf {
	if len(cards) == 0 {
		return []catalog.Shelf{}
	}
	ownID = strings.TrimSpace(ownID)
	if ownID == "" {
		ownID = "videos"
	}
	ownTitle = strings.TrimSpace(ownTitle)
	if ownTitle == "" {
		ownTitle = ownID
	}
	ownItems := make([]catalog.MediaCard, len(cards))
	copy(ownItems, cards)
	galleryItems := make([]catalog.MediaCard, len(cards))
	copy(galleryItems, cards)
	return []catalog.Shelf{
		{ID: ownID, Title: ownTitle, Items: ownItems},
		{ID: AllSourcesShelfID, Title: AllSourcesShelfTitle, Items: galleryItems},
	}
}

// CleanTitle unescapes HTML entities and collapses whitespace.
func CleanTitle(raw string) string {
	cleaned := html.UnescapeString(strings.TrimSpace(raw))
	return strings.Join(strings.Fields(cleaned), " ")
}

// CleanOverview strips HTML tags/entities, collapses whitespace and truncates
// the description to MaxOverviewRunes.
func CleanOverview(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	stripped := reHTMLTags.ReplaceAllString(raw, " ")
	text := CleanTitle(stripped)
	if text == "" {
		return ""
	}
	if utf8.RuneCountInString(text) <= MaxOverviewRunes {
		return text
	}
	runes := []rune(text)
	cut := string(runes[:MaxOverviewRunes-1])
	if lastSpace := strings.LastIndex(cut, " "); lastSpace > MaxOverviewRunes/2 {
		cut = cut[:lastSpace]
	}
	return strings.TrimSpace(cut) + "…"
}

// ExtractYear returns the first plausible release year found in raw.
func ExtractYear(raw string) int {
	for _, loc := range reYear.FindAllStringIndex(raw, -1) {
		if loc[0] > 0 && raw[loc[0]-1] >= '0' && raw[loc[0]-1] <= '9' {
			continue
		}
		if loc[1] < len(raw) && raw[loc[1]] >= '0' && raw[loc[1]] <= '9' {
			continue
		}
		year := 0
		for _, ch := range raw[loc[0]:loc[1]] {
			year = year*10 + int(ch-'0')
		}
		if year >= 1900 && year <= time.Now().Year()+2 {
			return year
		}
	}
	return 0
}

// IsNoiseTitle reports whether the title identifies a trailer, review or other
// non-feature upload.
func IsNoiseTitle(title string) bool {
	lower := strings.ToLower(strings.TrimSpace(title))
	if lower == "" {
		return true
	}
	for _, marker := range badTitleMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// IsSeriesTitle reports whether the title carries season/episode/series
// markers.
func IsSeriesTitle(title string) bool {
	if reSeries.MatchString(title) {
		return true
	}
	return reSeriesWord.MatchString(title)
}

// IsConcertTitle reports whether the title identifies a concert/live session.
func IsConcertTitle(title string) bool {
	return reConcert.MatchString(title)
}

// Classify maps a user-uploaded video to catalog media_type/category.
func Classify(title string, duration int) (mediaType, category string) {
	if IsSeriesTitle(title) {
		return "series", "series"
	}
	if duration > 0 && duration < ClipMaxSeconds {
		return "clip", "clips"
	}
	if IsConcertTitle(title) {
		return "concert", "concerts"
	}
	return "movie", "movies"
}

// CategoriesSupported lists the catalog categories served by video sources.
func CategoriesSupported() []string {
	return []string{"movies", "series", "concerts", "clips"}
}

// FilterByCategory keeps only cards whose category matches the requested
// category (case-insensitive). An empty category returns the input unchanged.
func FilterByCategory(cards []catalog.MediaCard, category string) []catalog.MediaCard {
	category = strings.ToLower(strings.TrimSpace(category))
	if category == "" {
		return cards
	}
	out := make([]catalog.MediaCard, 0, len(cards))
	for _, card := range cards {
		if strings.ToLower(strings.TrimSpace(card.Category)) == category {
			out = append(out, card)
		}
	}
	return out
}

// IsHTTPURL validates an absolute http(s) URL.
func IsHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// NormalizeLimit clamps a provider search limit.
func NormalizeLimit(limit int) int {
	if limit <= 0 {
		return DefaultLimit
	}
	if limit > MaxLimit {
		return MaxLimit
	}
	return limit
}
