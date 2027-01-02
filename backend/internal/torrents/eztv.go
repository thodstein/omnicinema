package torrents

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
	"unicode"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

// EZTV queries the public EZTV JSON API (https://eztvx.to/api/get-torrents).
// The API has no server-side text search: the client scans up to two pages
// (100 entries each) and filters locally by query tokens (AND, case-insensitive,
// punctuation tolerated). The response wraps entries in a "torrents" array.

const (
	eztvDefaultID  = "eztv_public"
	eztvTracker    = "EZTV"
	eztvPageLimit  = 100
	eztvMaxPages   = 2
	eztvCategoryTV = "TV"
)

// EZTV is a client of the EZTV torrent API.
type EZTV struct {
	baseURL string
	id      string
	http    *http.Client
}

// NewEZTV creates an EZTV aggregator client. id comes from the manifest and is
// exposed through ID(); nil httpClient falls back to default transport
// behaviour. The client is wrapped with a redirect guard.
func NewEZTV(baseURL, id string, httpClient *http.Client) *EZTV {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = eztvDefaultID
	}
	return &EZTV{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:      id,
		http:    transport.NewRedirectGuardedClient(httpClient),
	}
}

// ID implements Searcher.
func (c *EZTV) ID() string { return c.id }

type eztvItem struct {
	ID               int64           `json:"id"`
	Hash             string          `json:"hash"`
	Filename         string          `json:"filename"`
	MagnetURL        string          `json:"magnet_url"`
	Title            string          `json:"title"`
	Seeds            json.RawMessage `json:"seeds"`
	Peers            json.RawMessage `json:"peers"`
	SizeBytes        json.RawMessage `json:"size_bytes"`
	DateReleasedUnix json.RawMessage `json:"date_released_unix"`
}

// Search fetches up to 2 pages of /api/get-torrents (limit=100) and returns
// locally matching entries. Empty matches are a successful empty result.
func (c *EZTV) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("EZTV: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("EZTV: base_url не задан")
	}
	tokens := eztvQueryTokens(query)
	if len(tokens) == 0 {
		return nil, fmt.Errorf("EZTV: пустой поисковый запрос")
	}
	out := make([]Result, 0)
	seen := make(map[string]bool)
	fetchedPages := 0
	for page := 1; page <= eztvMaxPages; page++ {
		items, err := c.fetchPage(ctx, page)
		if err != nil {
			if fetchedPages == 0 {
				return nil, err
			}
			// A failure on a later page keeps the already fetched results.
			break
		}
		fetchedPages++
		for _, item := range items {
			res, ok := eztvBuildResult(item)
			if !ok {
				continue
			}
			if !eztvMatchesQuery(res, item, tokens) {
				continue
			}
			if seen[res.InfoHash] {
				continue
			}
			seen[res.InfoHash] = true
			out = append(out, res)
		}
		if len(items) == 0 {
			break
		}
	}
	return out, nil
}

func (c *EZTV) fetchPage(ctx context.Context, page int) ([]eztvItem, error) {
	params := url.Values{}
	params.Set("limit", strconv.Itoa(eztvPageLimit))
	params.Set("page", strconv.Itoa(page))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/get-torrents?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("EZTV: %w", transport.SafeNetworkError(err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("EZTV: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("EZTV: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp, "EZTV")
	if err != nil {
		return nil, err
	}
	items, err := eztvDecodeBody(body)
	if err != nil {
		return nil, fmt.Errorf("EZTV: %w", err)
	}
	return items, nil
}

func eztvDecodeBody(body []byte) ([]eztvItem, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("пустой ответ")
	}
	if trimmed[0] == '[' {
		var items []eztvItem
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, err
		}
		return items, nil
	}
	var payload struct {
		Torrents *[]eztvItem `json:"torrents"`
	}
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil, err
	}
	if payload.Torrents == nil {
		return nil, fmt.Errorf("отсутствует массив torrents")
	}
	return *payload.Torrents, nil
}

func eztvBuildResult(item eztvItem) (Result, bool) {
	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = strings.TrimSpace(item.Filename)
	}
	if title == "" {
		return Result{}, false
	}
	magnet := strings.TrimSpace(item.MagnetURL)
	if !strings.HasPrefix(strings.ToLower(magnet), "magnet:?") {
		magnet = ""
	}
	hash := strings.ToLower(strings.TrimSpace(item.Hash))
	magnetHash := infoHashFromMagnet(magnet)
	if validInfoHash(magnetHash) && !isZeroInfoHash(magnetHash) {
		hash = magnetHash
	} else {
		magnet = ""
		if !validInfoHash(hash) || isZeroInfoHash(hash) {
			return Result{}, false
		}
		magnet = magnetFromHash(hash)
	}
	seeders := int(eztvRawInt64(item.Seeds))
	if seeders < 0 {
		seeders = 0
	}
	size := eztvRawInt64(item.SizeBytes)
	if size < 0 {
		size = 0
	}
	publishDate := ""
	if released := eztvRawInt64(item.DateReleasedUnix); released > 0 {
		publishDate = time.Unix(released, 0).UTC().Format(time.RFC3339)
	}
	return Result{
		Title:       title,
		MagnetURI:   magnet,
		InfoHash:    hash,
		SizeBytes:   size,
		Seeders:     seeders,
		Tracker:     eztvTracker,
		Category:    eztvCategoryTV,
		PublishDate: publishDate,
	}, true
}

func eztvMatchesQuery(res Result, item eztvItem, tokens []string) bool {
	haystack := strings.ToLower(res.Title + " " + item.Filename)
	for _, token := range tokens {
		if !strings.Contains(haystack, token) {
			return false
		}
	}
	return true
}

// eztvQueryTokens lowercases the query and splits it on non-letter/digit runes
// so punctuation differences between query and release names are tolerated.
func eztvQueryTokens(query string) []string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(query)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Fields(b.String())
}

// eztvRawInt64 parses a JSON value that may be a number, a numeric string or
// null (EZTV serialises size_bytes as a string). Invalid values yield 0.
func eztvRawInt64(raw json.RawMessage) int64 {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0
	}
	s = strings.TrimSpace(strings.Trim(s, `"`))
	if s == "" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f)
	}
	return 0
}
