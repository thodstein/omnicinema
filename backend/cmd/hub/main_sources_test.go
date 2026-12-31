package main

import (
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/config"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

func TestBuildProvidersRegistersVideoSources(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	m := &manifest.Manifest{
		MetadataProviders: manifest.MetadataProviders{
			MoviesAndSeries: []manifest.MetadataProvider{
				{
					ID: "vkvideo", Type: "vkvideo", BaseURL: "https://web.api.vk.ru",
					AuthURL: "https://login.vk.ru/?act=get_anonym_token", ClientID: "6287487",
					Query: "фильм", ShelfTitle: "VK Видео",
					SourceURLTemplate: "https://vk.com/video{owner_id}_{video_id}", Enabled: true,
				},
				{
					ID: "okru", Type: "okru", BaseURL: "https://ok.ru",
					Query: "фильм", ShelfTitle: "OK.ru",
					SourceURLTemplate: "https://ok.ru/video/{video_id}", Enabled: true,
				},
				{
					ID: "peertube", Type: "peertube", BaseURL: "https://sepiasearch.org",
					Query: "documentary", ShelfTitle: "PeerTube",
					SourceURLTemplate: "https://{host}/w/{uuid}", Enabled: true,
				},
				{
					ID: "rutube", Type: "rutube", BaseURL: "https://rutube.ru",
					Query: "фильм", ShelfTitle: "RuTube",
					SourceURLTemplate: "https://rutube.ru/video/{video_id}/", Enabled: true,
				},
				{
					ID: "youtube", Type: "youtube", BaseURL: "https://www.youtube.com",
					Instances: []string{"https://api.piped.private.coffee", "https://pipedapi.ducks.party"},
					Query:     "документальный фильм", ShelfTitle: "YouTube",
					SourceURLTemplate:    "https://www.youtube.com/watch?v={video_id}",
					ThumbnailURLTemplate: "https://i.ytimg.com/vi/{video_id}/hqdefault.jpg",
					Enabled:              true,
				},
			},
		},
	}
	providers := buildProviders(config.Config{}, m, split, zap.NewNop())
	byID := map[string]catalog.Provider{}
	for _, p := range providers {
		byID[p.ID()] = p
	}
	for _, want := range []string{"vkvideo", "okru", "peertube", "rutube", "youtube"} {
		provider, ok := byID[want]
		if !ok {
			t.Fatalf("provider %q missing: %v", want, byID)
		}
		if _, ok := provider.(catalog.HomeProvider); !ok {
			t.Fatalf("provider %q must implement HomeProvider", want)
		}
	}

	// Missing required manifest fields skip registration instead of creating
	// broken providers; remaining valid sources stay registered.
	m.MetadataProviders.MoviesAndSeries[0].AuthURL = ""
	m.MetadataProviders.MoviesAndSeries[1].BaseURL = ""
	m.MetadataProviders.MoviesAndSeries[2].BaseURL = ""
	m.MetadataProviders.MoviesAndSeries[4].Instances = nil
	providers = buildProviders(config.Config{}, m, split, zap.NewNop())
	byID = map[string]catalog.Provider{}
	for _, p := range providers {
		byID[p.ID()] = p
	}
	if byID["rutube"] == nil {
		t.Fatalf("rutube must remain registered: %v", byID)
	}
	for _, skipped := range []string{"vkvideo", "okru", "peertube", "youtube"} {
		if byID[skipped] != nil {
			t.Fatalf("provider %q without required fields must be skipped", skipped)
		}
	}
}

func TestBuildYouTubeBalancer(t *testing.T) {
	split, err := transport.New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer split.CloseIdleConnections()
	cfg := manifest.HTTPBalancer{
		ID:         "youtube_adapter",
		Priority:   11,
		Categories: []string{"movies", "series", "concerts", "clips"},
		BaseURL:    "https://www.youtube.com",
		Instances:  []string{"https://api.piped.private.coffee"},
		FrontSNI:   "www.google.com",
		Enabled:    true,
	}
	adapter := buildYouTubeBalancer(cfg, split, 2*time.Second, zap.NewNop())
	if adapter == nil || adapter.ID() != "youtube_adapter" {
		t.Fatalf("youtube_adapter not registered: %v", adapter)
	}

	noSNI := cfg
	noSNI.FrontSNI = ""
	if adapter := buildYouTubeBalancer(noSNI, split, 2*time.Second, zap.NewNop()); adapter == nil {
		t.Fatal("youtube_adapter without front_sni must fall back to the proxied client")
	}
	noInstances := cfg
	noInstances.Instances = nil
	if adapter := buildYouTubeBalancer(noInstances, split, 2*time.Second, zap.NewNop()); adapter != nil {
		t.Fatal("youtube_adapter without instances must be skipped")
	}
	noBase := cfg
	noBase.BaseURL = ""
	if adapter := buildYouTubeBalancer(noBase, split, 2*time.Second, zap.NewNop()); adapter != nil {
		t.Fatal("youtube_adapter without base_url must be skipped")
	}
}
