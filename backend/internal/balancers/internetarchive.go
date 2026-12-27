package balancers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/providers/internetarchive"
	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// InternetArchive resolves direct MP4 files from archive.org metadata for
// classic/public-domain films that usually lack Russian localization.
type InternetArchive struct {
	id      string
	baseURL string
	client  *internetarchive.Client
}

var (
	_ streams.Balancer           = (*InternetArchive)(nil)
	_ streams.RequestBalancer    = (*InternetArchive)(nil)
	_ streams.ApplicableBalancer = (*InternetArchive)(nil)
)

// NewInternetArchive creates an archive.org direct-file balancer.
func NewInternetArchive(baseURL, id string, collections []string, httpClient *http.Client) *InternetArchive {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "internetarchive"
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	client := internetarchive.New(baseURL, internetarchive.Options{ID: id, Collections: collections}, httpClient)
	return &InternetArchive{id: id, baseURL: baseURL, client: client}
}

// ID implements streams.Balancer.
func (a *InternetArchive) ID() string { return a.id }

// AppliesTo restricts archive.org to movie requests without season/episode.
func (a *InternetArchive) AppliesTo(req streams.ResolveRequest) bool {
	category := strings.ToLower(strings.TrimSpace(req.Category))
	if category != "" && category != "all" && category != "movies" && category != "kids" {
		return false
	}
	if req.Season > 0 || req.Episode > 0 {
		return false
	}
	mediaID := strings.ToLower(strings.TrimSpace(req.MediaID))
	for _, prefix := range []string{
		"series:", "tvmaze:", "anilibria:", "anilist:", "kitsu:", "mdl:",
		"jikan:", "shikimori:", "dailymotion:", "feeds:", "ai:", "yts:",
	} {
		if strings.HasPrefix(mediaID, prefix) {
			return false
		}
	}
	return true
}

// Search implements streams.Balancer.
func (a *InternetArchive) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return a.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer.
func (a *InternetArchive) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if a.baseURL == "" {
		return nil, errors.New("Internet Archive: base_url не задан")
	}
	id := archiveIdentifier(req)
	if id == "" {
		query := firstNonEmpty(req.OriginalTitle, req.Title)
		if query == "" {
			return nil, errors.New("Internet Archive: пустой запрос")
		}
		items, err := a.client.SearchItems(ctx, query, 5)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if req.Year > 0 && item.Year > 0 && item.Year != req.Year {
				continue
			}
			id = item.Identifier
			break
		}
		if id == "" {
			return nil, nil
		}
	}
	meta, err := a.client.FetchMetadata(ctx, id)
	if err != nil {
		// A missing/invalid archive item is a normal empty result.
		if strings.Contains(err.Error(), "HTTP 404") || strings.Contains(err.Error(), "HTTP 400") {
			return nil, nil
		}
		return nil, err
	}
	title := strings.TrimSpace(meta.Title)
	if title == "" {
		title = firstNonEmpty(req.Title, req.OriginalTitle)
	}
	videos := internetarchive.VideoFiles(meta)
	seen := map[string]bool{}
	options := make([]streams.StreamOption, 0, 4)
	for _, video := range videos {
		lower := strings.ToLower(video.Name)
		if !strings.HasSuffix(lower, ".mp4") && !strings.HasSuffix(lower, ".m4v") {
			continue
		}
		playURL := a.client.DownloadURL(meta.Identifier, video.Name)
		if !isPlayableURL(playURL) || seen[playURL] {
			continue
		}
		seen[playURL] = true
		sourceID := fmt.Sprintf("%s:%s:%s", a.id, meta.Identifier, video.Name)
		opt, ok := option(a.id, sourceID, title+" ["+video.Quality+"]", video.Quality, playURL, "", false)
		if !ok {
			continue
		}
		if video.Size > 0 {
			opt.SizeBytes = video.Size
		}
		options = append(options, opt)
		if len(options) >= 4 {
			break
		}
	}
	if len(options) == 0 {
		return nil, nil
	}
	return options, nil
}

func archiveIdentifier(req streams.ResolveRequest) string {
	mediaID := strings.TrimSpace(req.MediaID)
	if len(mediaID) >= 3 && strings.EqualFold(mediaID[:3], "ia:") {
		return strings.TrimSpace(mediaID[3:])
	}
	rawURL := strings.TrimSpace(req.SourceURL)
	if rawURL == "" {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		if strings.EqualFold(parts[i], "details") {
			return strings.TrimSpace(parts[i+1])
		}
	}
	return ""
}
