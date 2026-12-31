// Package catalog aggregates metadata providers into the unified OmniCinema
// catalog: cached shelves, merged search, kids filtering and deduplication.
package catalog

import (
	"context"
	"time"
)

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

// Season is a TV/anime season summary with an optional episode list.
// Episodes is always serialized as an array (never null).
type Season struct {
	SeasonNumber int       `json:"season_number"`
	Name         string    `json:"name"`
	EpisodeCount int       `json:"episode_count"`
	AirDate      string    `json:"air_date"`
	PosterURL    string    `json:"poster_url"`
	Episodes     []Episode `json:"episodes"`
}

// Episode is a single episode inside a Season.
type Episode struct {
	SeasonNumber  int     `json:"season_number"`
	EpisodeNumber int     `json:"episode_number"`
	Name          string  `json:"name"`
	Overview      string  `json:"overview"`
	AirDate       string  `json:"air_date"`
	StillURL      string  `json:"still_url"`
	Runtime       int     `json:"runtime"`
	Rating        float64 `json:"rating"`
}

// Video is a YouTube trailer/teaser/clip entry.
type Video struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Site        string `json:"site"`
	Type        string `json:"type"`
	Official    bool   `json:"official"`
	Language    string `json:"language"`
	PublishedAt string `json:"published_at"`
}

// VideoRequest describes a videos lookup by media id or by title+year+type.
type VideoRequest struct {
	MediaID   string `json:"media_id"`
	Title     string `json:"title,omitempty"`
	Year      int    `json:"year,omitempty"`
	MediaType string `json:"media_type,omitempty"`
}

// Person is a compact people-search entry (TMDB person).
type Person struct {
	ID                 int      `json:"id"`
	Name               string   `json:"name"`
	ProfileURL         string   `json:"profile_url"`
	KnownForDepartment string   `json:"known_for_department"`
	KnownFor           []string `json:"known_for"`
}

// ScheduleShow is a show requested for the TV schedule endpoint.
type ScheduleShow struct {
	Title   string `json:"title"`
	Year    int    `json:"year,omitempty"`
	MediaID string `json:"media_id,omitempty"`
}

// ScheduleEpisode is one episode entry of the TV schedule response.
type ScheduleEpisode struct {
	ShowTitle string `json:"show_title"`
	MediaID   string `json:"media_id"`
	Season    int    `json:"season"`
	Episode   int    `json:"episode"`
	Name      string `json:"name"`
	Airdate   string `json:"airdate"`
	Airtime   string `json:"airtime"`
	Network   string `json:"network"`
	ImageURL  string `json:"image_url"`
	Overview  string `json:"overview"`
}

// ScheduleResult is the aggregated schedule response (episodes + popular shows).
type ScheduleResult struct {
	From     string            `json:"from"`
	Days     int               `json:"days"`
	Episodes []ScheduleEpisode `json:"episodes"`
	Popular  []MediaCard       `json:"popular"`
}

// SeasonsProvider is an optional provider capability returning season and
// episode metadata for a media id. Providers must return (nil, nil) when the
// media id prefix belongs to another provider and a non-nil empty slice when
// they handle the id but have no data.
type SeasonsProvider interface {
	Seasons(ctx context.Context, mediaID string, season int) ([]Season, error)
}

// VideosProvider is an optional provider capability returning YouTube videos.
type VideosProvider interface {
	Videos(ctx context.Context, req VideoRequest) ([]Video, error)
}

// PeopleProvider is an optional provider capability for person search and
// works. SearchPeople returns (nil, nil) when the provider does not handle
// people; PersonWorks returns a zero Person with nil items when not handled.
type PeopleProvider interface {
	SearchPeople(ctx context.Context, query string, limit int) ([]Person, error)
	PersonWorks(ctx context.Context, personID, limit int) (Person, []MediaCard, error)
}

// ScheduleProvider is an optional provider capability returning TV episodes
// airing within the inclusive calendar-date window [from, to].
type ScheduleProvider interface {
	ScheduleEpisodes(ctx context.Context, shows []ScheduleShow, from, to time.Time) ([]ScheduleEpisode, error)
}

// AiringProvider is an optional provider capability returning currently airing
// TV shows as media cards.
type AiringProvider interface {
	AiringToday(ctx context.Context) ([]MediaCard, error)
}
