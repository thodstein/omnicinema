// Package internetarchive implements the Internet Archive metadata provider
// (huge public-domain / classic film library) and exposes low-level search and
// file metadata helpers used by the direct MP4 stream balancer.
package internetarchive

import (
	"bytes"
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
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

var htmlTagPattern = regexp.MustCompile(`(?s)<[^>]*>`)

// cleanOverview strips HTML markup/entities from archive.org descriptions.
func cleanOverview(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	stripped := htmlTagPattern.ReplaceAllString(raw, " ")
	return strings.Join(strings.Fields(html.UnescapeString(stripped)), " ")
}

func cleanGenres(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

const (
	defaultLimit = 20
	maxLimit     = 50
	homeLimit    = 24
	maxBodyBytes = 8 << 20
	userAgent    = "OmniCinema-Hub/1.0"
)

// DefaultCollections are large movie collections on archive.org.
var DefaultCollections = []string{"feature_films", "moviesandfilms", "animationandcartoons"}

// Options configures an Internet Archive provider.
type Options struct {
	ID          string
	Category    string
	MediaType   string
	ShelfTitle  string
	Collections []string
	Query       string
}

// Client is an Internet Archive metadata client.
type Client struct {
	baseURL     string
	id          string
	category    string
	mediaType   string
	shelfTitle  string
	collections []string
	http        *http.Client
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

var identifierPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// New creates an Internet Archive client. baseURL comes from the manifest.
func New(baseURL string, opts Options, httpClient *http.Client) *Client {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = "internetarchive"
	}
	category := strings.TrimSpace(opts.Category)
	if category == "" {
		category = "movies"
	}
	mediaType := strings.TrimSpace(opts.MediaType)
	if mediaType == "" {
		mediaType = "movie"
	}
	shelfTitle := strings.TrimSpace(opts.ShelfTitle)
	if shelfTitle == "" {
		shelfTitle = "Классика и архив"
	}
	collections := opts.Collections
	if len(collections) == 0 {
		collections = DefaultCollections
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{
		baseURL:     strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:          id,
		category:    category,
		mediaType:   mediaType,
		shelfTitle:  shelfTitle,
		collections: append([]string(nil), collections...),
		http:        httpClient,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{c.category} }

// Item is one search result from archive.org advancedsearch.
type Item struct {
	Identifier  string
	Title       string
	Year        int
	Description string
	Genres      []string
	Language    string
	Downloads   int
}

// File describes one file inside an archive.org item.
type File struct {
	Name   string
	Format string
	Size   int64
	Height int
	Width  int
	Length float64
}

// Metadata is the subset of /metadata/{identifier} used by the provider.
type Metadata struct {
	Identifier  string
	Title       string
	Language    string
	Description string
	Files       []File
}

// VideoFile is a playable direct video file selected from metadata.
type VideoFile struct {
	Name     string
	Quality  string
	Size     int64
	Height   int
	Duration float64
}

// SearchItems performs an advancedsearch query and returns normalized items.
func (c *Client) SearchItems(ctx context.Context, text string, rows int) ([]Item, error) {
	if c.baseURL == "" {
		return nil, errors.New("Internet Archive: base_url не задан")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("Internet Archive: пустой поисковый запрос")
	}
	if rows <= 0 {
		rows = defaultLimit
	}
	if rows > maxLimit {
		rows = maxLimit
	}
	escaped := escapeLucenePhrase(text)
	collectionQuery := c.collectionQuery()
	q := fmt.Sprintf(`mediatype:movies AND collection:(%s) AND (title:"%s" OR description:"%s")`, collectionQuery, escaped, escaped)
	return c.query(ctx, q, rows, "downloads desc")
}

func (c *Client) homeItems(ctx context.Context) ([]Item, error) {
	if c.baseURL == "" {
		return nil, errors.New("Internet Archive: base_url не задан")
	}
	q := fmt.Sprintf(`mediatype:movies AND collection:(%s)`, c.collectionQuery())
	return c.query(ctx, q, homeLimit, "downloads desc")
}

func (c *Client) collectionQuery() string {
	parts := make([]string, 0, len(c.collections))
	for _, col := range c.collections {
		col = strings.TrimSpace(col)
		if col == "" {
			continue
		}
		if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(col) {
			continue
		}
		parts = append(parts, col)
	}
	if len(parts) == 0 {
		parts = DefaultCollections
	}
	return strings.Join(parts, " OR ")
}

func (c *Client) query(ctx context.Context, q string, rows int, sortClause string) ([]Item, error) {
	params := url.Values{}
	params.Set("q", q)
	for _, field := range []string{"identifier", "title", "year", "description", "subject", "language", "downloads"} {
		params.Add("fl[]", field)
	}
	params.Set("rows", strconv.Itoa(rows))
	params.Set("page", "1")
	params.Set("output", "json")
	if sortClause != "" {
		params.Add("sort[]", sortClause)
	}
	endpoint := c.baseURL + "/advancedsearch.php?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("Internet Archive: запрос: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Internet Archive: сеть: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Internet Archive: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("Internet Archive: чтение: %w", err)
	}
	if len(body) > maxBodyBytes {
		return nil, errors.New("Internet Archive: ответ слишком большой")
	}
	var payload struct {
		Response struct {
			Docs []struct {
				Identifier  flexString  `json:"identifier"`
				Title       flexString  `json:"title"`
				Year        flexInt     `json:"year"`
				Description flexString  `json:"description"`
				Subject     flexSubject `json:"subject"`
				Language    flexString  `json:"language"`
				Downloads   flexInt     `json:"downloads"`
			} `json:"docs"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("Internet Archive: некорректный JSON: %w", err)
	}
	items := make([]Item, 0, len(payload.Response.Docs))
	for _, doc := range payload.Response.Docs {
		identifier := strings.TrimSpace(string(doc.Identifier))
		title := strings.TrimSpace(string(doc.Title))
		if identifier == "" || title == "" || !identifierPattern.MatchString(identifier) {
			continue
		}
		items = append(items, Item{
			Identifier:  identifier,
			Title:       title,
			Year:        int(doc.Year),
			Description: strings.TrimSpace(string(doc.Description)),
			Genres:      cleanGenres([]string(doc.Subject)),
			Language:    strings.TrimSpace(string(doc.Language)),
			Downloads:   int(doc.Downloads),
		})
	}
	return items, nil
}

// FetchMetadata reads /metadata/{identifier}.
func (c *Client) FetchMetadata(ctx context.Context, identifier string) (*Metadata, error) {
	if c.baseURL == "" {
		return nil, errors.New("Internet Archive: base_url не задан")
	}
	identifier = strings.TrimSpace(identifier)
	if !identifierPattern.MatchString(identifier) {
		return nil, errors.New("Internet Archive: некорректный идентификатор")
	}
	endpoint := c.baseURL + "/metadata/" + url.PathEscape(identifier)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("Internet Archive: запрос: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Internet Archive: сеть: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Internet Archive: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("Internet Archive: чтение: %w", err)
	}
	if len(body) > maxBodyBytes {
		return nil, errors.New("Internet Archive: ответ слишком большой")
	}
	var payload struct {
		Metadata struct {
			Identifier  flexString `json:"identifier"`
			Title       flexString `json:"title"`
			Language    flexString `json:"language"`
			Description flexString `json:"description"`
		} `json:"metadata"`
		Files []struct {
			Name   flexString `json:"name"`
			Format flexString `json:"format"`
			Size   flexInt64  `json:"size"`
			Height flexInt    `json:"height"`
			Width  flexInt    `json:"width"`
			Length flexFloat  `json:"length"`
		} `json:"files"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("Internet Archive: некорректный JSON: %w", err)
	}
	meta := &Metadata{
		Identifier:  strings.TrimSpace(string(payload.Metadata.Identifier)),
		Title:       strings.TrimSpace(string(payload.Metadata.Title)),
		Language:    strings.TrimSpace(string(payload.Metadata.Language)),
		Description: strings.TrimSpace(string(payload.Metadata.Description)),
	}
	if meta.Identifier == "" {
		meta.Identifier = identifier
	}
	for _, f := range payload.Files {
		name := strings.TrimSpace(string(f.Name))
		if name == "" {
			continue
		}
		meta.Files = append(meta.Files, File{
			Name:   name,
			Format: strings.TrimSpace(string(f.Format)),
			Size:   int64(f.Size),
			Height: int(f.Height),
			Width:  int(f.Width),
			Length: float64(f.Length),
		})
	}
	return meta, nil
}

// VideoFiles selects playable direct video files (mp4/m4v/webm, mp4 first) and
// orders them from highest to lowest quality.
func VideoFiles(meta *Metadata) []VideoFile {
	if meta == nil {
		return nil
	}
	var out []VideoFile
	seen := make(map[string]bool)
	for _, f := range meta.Files {
		name := strings.TrimSpace(f.Name)
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".mp4") && !strings.HasSuffix(lower, ".m4v") && !strings.HasSuffix(lower, ".webm") {
			continue
		}
		if strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") || strings.Contains(f.Name, "\\") {
			continue
		}
		// Skip tiny derivative fragments/trailers that are not feature files.
		if f.Size > 0 && f.Size < 1<<20 {
			continue
		}
		height := f.Height
		quality := qualityFromHeight(height)
		if quality == "" {
			quality = qualityFromName(name)
		}
		if quality == "" {
			quality = "SD"
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, VideoFile{
			Name:     name,
			Quality:  quality,
			Size:     f.Size,
			Height:   height,
			Duration: f.Length,
		})
	}
	rank := map[string]int{"4K": 5, "1080p": 4, "720p": 3, "SD": 2, "Auto": 1}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Quality] != rank[out[j].Quality] {
			return rank[out[i].Quality] > rank[out[j].Quality]
		}
		// Prefer .mp4 over .webm at the same quality and larger files.
		iMP4 := strings.HasSuffix(strings.ToLower(out[i].Name), ".mp4")
		jMP4 := strings.HasSuffix(strings.ToLower(out[j].Name), ".mp4")
		if iMP4 != jMP4 {
			return iMP4
		}
		return out[i].Size > out[j].Size
	})
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

// DownloadURL builds a direct archive.org download URL for a file.
func (c *Client) DownloadURL(identifier, fileName string) string {
	parts := strings.Split(fileName, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return c.baseURL + "/download/" + url.PathEscape(identifier) + "/" + strings.Join(parts, "/")
}

func qualityFromHeight(height int) string {
	switch {
	case height >= 2160:
		return "4K"
	case height >= 1440, height >= 1080:
		return "1080p"
	case height >= 720:
		return "720p"
	case height > 0:
		return "SD"
	default:
		return ""
	}
}

var (
	hdNameRe  = regexp.MustCompile(`(?i)(2160p|1080p|720p|480p|360p)`)
	yearRe    = regexp.MustCompile(`\((\d{4})\)`)
	nonSlugRe = regexp.MustCompile(`[^A-Za-z0-9 ]+`)
)

func qualityFromName(name string) string {
	if m := hdNameRe.FindStringSubmatch(name); len(m) == 2 {
		switch strings.ToLower(m[1]) {
		case "2160p":
			return "4K"
		case "1080p":
			return "1080p"
		case "720p":
			return "720p"
		default:
			return "SD"
		}
	}
	return ""
}

func (c *Client) toCard(item Item) catalog.MediaCard {
	return catalog.MediaCard{
		ID:            "ia:" + item.Identifier,
		MediaType:     c.mediaType,
		Category:      c.category,
		Title:         item.Title,
		OriginalTitle: item.Title,
		Year:          item.Year,
		PosterURL:     c.baseURL + "/services/img/" + url.PathEscape(item.Identifier),
		SourceURL:     c.baseURL + "/details/" + url.PathEscape(item.Identifier),
		Overview:      cleanOverview(item.Description),
		Genres:        cleanGenres(item.Genres),
	}
}

// Search implements catalog.Provider.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	items, err := c.SearchItems(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	cards := make([]catalog.MediaCard, 0, len(items))
	for _, item := range items {
		cards = append(cards, c.toCard(item))
		if len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

// Home implements catalog.HomeProvider.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	if category != "" && category != c.category {
		return nil, nil
	}
	items, err := c.homeItems(ctx)
	if err != nil {
		return nil, err
	}
	cards := make([]catalog.MediaCard, 0, len(items))
	for _, item := range items {
		cards = append(cards, c.toCard(item))
	}
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: c.category, Title: c.shelfTitle, Items: cards}}, nil
}

func escapeLucenePhrase(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n', '\r', '\t':
			b.WriteByte(' ')
		default:
			if r < 32 {
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// flexString unmarshals JSON values that may be a string, number or array of
// strings (archive.org metadata is inconsistent).
type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	data = []byte(strings.TrimSpace(string(data)))
	if len(data) == 0 || string(data) == "null" {
		*f = ""
		return nil
	}
	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	if data[0] == '[' {
		var list []flexString
		if err := json.Unmarshal(data, &list); err != nil {
			return err
		}
		parts := make([]string, 0, len(list))
		for _, part := range list {
			if s := strings.TrimSpace(string(part)); s != "" {
				parts = append(parts, s)
			}
		}
		*f = flexString(strings.Join(parts, ", "))
		return nil
	}
	*f = flexString(string(data))
	return nil
}

// flexSubject accepts archive.org subjects given either as a delimited string
// or as an array of strings.
type flexSubject []string

func (s *flexSubject) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*s = nil
		return nil
	}
	switch trimmed[0] {
	case '"':
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return nil
		}
		*s = splitSubjects(value)
	case '[':
		var list []flexString
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil
		}
		out := make([]string, 0, len(list))
		for _, entry := range list {
			out = append(out, splitSubjects(string(entry))...)
		}
		*s = out
	}
	return nil
}

func splitSubjects(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ';' || r == ',' })
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	s := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	start := -1
	end := -1
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			if start < 0 {
				start = i
			}
			end = i + 1
		} else if start >= 0 {
			break
		} else if s[i] != ' ' {
			break
		}
	}
	if start < 0 {
		*f = 0
		return nil
	}
	v, err := strconv.Atoi(s[start:end])
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexInt(v)
	return nil
}

type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(data []byte) error {
	s := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	if strings.ContainsAny(s, ".eE") {
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			*f = flexInt64(v)
			return nil
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexInt64(v)
	return nil
}

type flexFloat float64

func (f *flexFloat) UnmarshalJSON(data []byte) error {
	s := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	if strings.Contains(s, ":") {
		// hh:mm:ss or mm:ss
		parts := strings.Split(s, ":")
		total := 0.0
		for _, part := range parts {
			v, err := strconv.ParseFloat(part, 64)
			if err != nil {
				*f = 0
				return nil
			}
			total = total*60 + v
		}
		*f = flexFloat(total)
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexFloat(v)
	return nil
}
