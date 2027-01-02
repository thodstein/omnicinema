package torrents

// Bitmagnet GraphQL client. The query follows the schema of
// https://github.com/bitmagnet-io/bitmagnet (MIT), graphql/schema/*.graphqls:
// query.torrentContent.search(input: TorrentContentSearchQueryInput!).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	bitmagnetDefaultID   = "bitmagnet_local"
	bitmagnetTracker     = "Bitmagnet"
	bitmagnetSearchLimit = 25
)

const bitmagnetSearchQuery = `query TorrentContentSearch($input: TorrentContentSearchQueryInput!) {
  torrentContent {
    search(input: $input) {
      totalCount
      items {
        id
        infoHash
        title
        contentType
        seeders
        leechers
        publishedAt
        torrent {
          infoHash
          name
          size
          magnetUri
          seeders
          leechers
        }
      }
    }
  }
}`

// Bitmagnet queries a self-hosted bitmagnet instance over its GraphQL API.
type Bitmagnet struct {
	baseURL string
	id      string
	http    *http.Client
}

// NewBitmagnet creates a bitmagnet aggregator client. id comes from the
// manifest and is exposed through ID(); nil httpClient falls back to default
// transport behaviour. The client is wrapped with a redirect guard.
func NewBitmagnet(baseURL, id string, httpClient *http.Client) *Bitmagnet {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = bitmagnetDefaultID
	}
	return &Bitmagnet{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:      id,
		http:    transport.NewRedirectGuardedClient(httpClient),
	}
}

// ID implements Searcher.
func (b *Bitmagnet) ID() string { return b.id }

type bitmagnetRequest struct {
	Query     string             `json:"query"`
	Variables bitmagnetVariables `json:"variables"`
}

type bitmagnetVariables struct {
	Input bitmagnetSearchInput `json:"input"`
}

type bitmagnetSearchInput struct {
	QueryString string `json:"queryString"`
	Limit       int    `json:"limit"`
}

type bitmagnetGraphQLError struct {
	Message string `json:"message"`
}

type bitmagnetResponse struct {
	Data *struct {
		TorrentContent *struct {
			Search *struct {
				TotalCount int             `json:"totalCount"`
				Items      []bitmagnetItem `json:"items"`
			} `json:"search"`
		} `json:"torrentContent"`
	} `json:"data"`
	Errors []bitmagnetGraphQLError `json:"errors"`
}

type bitmagnetItem struct {
	ID          string            `json:"id"`
	InfoHash    string            `json:"infoHash"`
	Title       string            `json:"title"`
	ContentType *string           `json:"contentType"`
	Seeders     *int              `json:"seeders"`
	Leechers    *int              `json:"leechers"`
	PublishedAt string            `json:"publishedAt"`
	Torrent     *bitmagnetTorrent `json:"torrent"`
}

type bitmagnetTorrent struct {
	InfoHash  string `json:"infoHash"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	MagnetURI string `json:"magnetUri"`
	Seeders   *int   `json:"seeders"`
	Leechers  *int   `json:"leechers"`
}

// Search posts the TorrentContentSearch GraphQL query with
// variables.input.{queryString,limit}. Results are deduplicated by info hash
// and capped at bitmagnetSearchLimit; missing magnetUri values are built from
// the info hash. Adult (xxx) entries are skipped in the general pipeline.
func (b *Bitmagnet) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("Bitmagnet: пустой поисковый запрос")
	}
	if b.baseURL == "" {
		return nil, fmt.Errorf("Bitmagnet: base_url не задан")
	}
	payload, err := json.Marshal(bitmagnetRequest{
		Query: bitmagnetSearchQuery,
		Variables: bitmagnetVariables{
			Input: bitmagnetSearchInput{
				QueryString: query,
				Limit:       bitmagnetSearchLimit,
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("Bitmagnet: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+"/graphql", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("Bitmagnet: %w", transport.SafeNetworkError(err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := b.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Bitmagnet: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Bitmagnet: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp, "Bitmagnet")
	if err != nil {
		return nil, err
	}
	var result bitmagnetResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("Bitmagnet: %w", err)
	}
	if len(result.Errors) > 0 {
		messages := make([]string, 0, len(result.Errors))
		for _, gqlErr := range result.Errors {
			if msg := strings.TrimSpace(gqlErr.Message); msg != "" {
				messages = append(messages, msg)
			}
		}
		if len(messages) == 0 {
			messages = append(messages, "неизвестная ошибка GraphQL")
		}
		return nil, fmt.Errorf("Bitmagnet: GraphQL: %s", strings.Join(messages, "; "))
	}
	if result.Data == nil || result.Data.TorrentContent == nil || result.Data.TorrentContent.Search == nil {
		return nil, fmt.Errorf("Bitmagnet: некорректный ответ GraphQL")
	}
	items := result.Data.TorrentContent.Search.Items
	out := make([]Result, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if len(out) >= bitmagnetSearchLimit {
			break
		}
		contentType := ""
		if item.ContentType != nil {
			contentType = strings.ToLower(strings.TrimSpace(*item.ContentType))
		}
		if contentType == "xxx" {
			continue
		}
		var torrent bitmagnetTorrent
		if item.Torrent != nil {
			torrent = *item.Torrent
		}
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = strings.TrimSpace(torrent.Name)
		}
		if title == "" {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(item.InfoHash))
		if !validInfoHash(hash) {
			hash = strings.ToLower(strings.TrimSpace(torrent.InfoHash))
		}
		magnet := strings.TrimSpace(torrent.MagnetURI)
		if !strings.HasPrefix(strings.ToLower(magnet), "magnet:?") {
			magnet = ""
		}
		magnetHash := infoHashFromMagnet(magnet)
		switch {
		case validInfoHash(magnetHash) && !isZeroInfoHash(magnetHash):
			hash = magnetHash
		case validInfoHash(hash) && !isZeroInfoHash(hash):
			magnet = magnetFromHash(hash)
		default:
			continue
		}
		if seen[hash] {
			continue
		}
		seen[hash] = true
		seeders := 0
		if item.Seeders != nil {
			seeders = *item.Seeders
		} else if item.Torrent != nil && item.Torrent.Seeders != nil {
			seeders = *item.Torrent.Seeders
		}
		if seeders < 0 {
			seeders = 0
		}
		size := int64(0)
		if item.Torrent != nil && item.Torrent.Size > 0 {
			size = item.Torrent.Size
		}
		out = append(out, Result{
			Title:       title,
			MagnetURI:   magnet,
			InfoHash:    hash,
			SizeBytes:   size,
			Seeders:     seeders,
			Tracker:     bitmagnetTracker,
			Category:    bitmagnetCategory(contentType),
			PublishDate: strings.TrimSpace(item.PublishedAt),
		})
	}
	return out, nil
}

func bitmagnetCategory(contentType string) string {
	switch contentType {
	case "movie":
		return "Movies"
	case "tv_show":
		return "TV"
	case "music":
		return "Music"
	default:
		return contentType
	}
}
