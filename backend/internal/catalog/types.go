// Package catalog aggregates metadata providers into the unified OmniCinema
// catalog: cached shelves, merged search, kids filtering and deduplication.
package catalog

import "context"

// MediaCard is the catalog item contract (mirrors MediaCard in openapi.yaml).
type MediaCard struct {
	ID            string   `json:"id"`
	TMDBID        *int     `json:"tmdb_id,omitempty"`
	KPID          *int     `json:"kp_id,omitempty"`
	IMDBID        *string  `json:"imdb_id,omitempty"`
	MediaType     string   `json:"media_type"`
	Category      string   `json:"category"`
	Title         string   `json:"title"`
	OriginalTitle string   `json:"original_title,omitempty"`
	Year          int      `json:"year,omitempty"`
	RatingTMDB    float64  `json:"rating_tmdb,omitempty"`
	RatingKP      float64  `json:"rating_kp,omitempty"`
	Rating        float64  `json:"rating,omitempty"`
	RatingSource  string   `json:"rating_source,omitempty"`
	PosterURL     string   `json:"poster_url,omitempty"`
	BackdropURL   string   `json:"backdrop_url,omitempty"`
	Overview      string   `json:"overview,omitempty"`
	Genres        []string `json:"genres,omitempty"`
	AgeRating     string   `json:"age_rating,omitempty"`
	SourceURL     string   `json:"source_url,omitempty"`
	AIEngineTags  []string `json:"ai_engine_tags,omitempty"`
}

// Shelf is a named home-screen row of media cards.
type Shelf struct {
	ID    string      `json:"id"`
	Title string      `json:"title"`
	Items []MediaCard `json:"items"`
}

// Provider is implemented by every metadata source.
type Provider interface {
	ID() string
	// Categories lists content categories this provider serves:
	// movies, series, doramas, ai_series, kids.
	Categories() []string
	Search(ctx context.Context, query string, limit int) ([]MediaCard, error)
}

// HomeProvider is implemented by providers that can build home shelves.
type HomeProvider interface {
	Home(ctx context.Context, category string) ([]Shelf, error)
}

// ProfileStandard and ProfileKids are the API profile_type values.
const (
	ProfileStandard = "standard"
	ProfileKids     = "kids"
)

// KnownCategories lists valid catalog categories.
var KnownCategories = []string{"movies", "series", "doramas", "ai_series", "kids", "concerts", "clips"}
