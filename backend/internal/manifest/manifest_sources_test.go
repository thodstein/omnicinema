package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func appendMoviesProvider(raw map[string]any, provider map[string]any) {
	providers := raw["metadata_providers"].(map[string]any)
	providers["movies_and_series"] = append(providers["movies_and_series"].([]any), provider)
}

func appendHTTPBalancer(raw map[string]any, balancer map[string]any) {
	raw["http_balancers"] = append(raw["http_balancers"].([]any), balancer)
}

func parseRawManifest(t *testing.T, raw map[string]any) (*Manifest, []string, error) {
	t.Helper()
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return Parse(encoded)
}

func TestRepositoryManifestVideoSourcesAndDailymotionHost(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "sources.manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, warnings, err := Parse(raw)
	if err != nil {
		t.Fatalf("repository manifest must be valid: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected manifest warnings: %v", warnings)
	}
	expected := map[string]struct {
		baseURL string
		query   string
		shelf   string
		tmpl    string
	}{
		"vkvideo":  {"https://web.api.vk.ru", "фильм", "VK Видео", "https://vk.com/video{owner_id}_{video_id}"},
		"okru":     {"https://ok.ru", "фильм", "OK.ru", "https://ok.ru/video/{video_id}"},
		"peertube": {"https://sepiasearch.org", "documentary", "PeerTube", "https://{host}/w/{uuid}"},
		"rutube":   {"https://rutube.ru", "фильм", "RuTube", "https://rutube.ru/video/{video_id}/"},
		"youtube":  {"https://www.youtube.com", "документальный фильм", "YouTube", "https://www.youtube.com/watch?v={video_id}"},
	}
	for id, want := range expected {
		provider, ok := m.MetadataProviderByID(id)
		if !ok || !provider.Enabled || provider.Type != id {
			t.Fatalf("provider %s not configured: %+v", id, provider)
		}
		if provider.BaseURL != want.baseURL || provider.Query != want.query || provider.ShelfTitle != want.shelf ||
			provider.SourceURLTemplate != want.tmpl {
			t.Fatalf("provider %s unexpected fields: %+v", id, provider)
		}
	}
	vk, _ := m.MetadataProviderByID("vkvideo")
	if vk.AuthURL != "https://login.vk.ru/?act=get_anonym_token" || vk.ClientID != "6287487" {
		t.Fatalf("vkvideo anonymous auth not configured: %+v", vk)
	}
	youtube, _ := m.MetadataProviderByID("youtube")
	if len(youtube.Instances) != 2 || youtube.ThumbnailURLTemplate != "https://i.ytimg.com/vi/{video_id}/hqdefault.jpg" {
		t.Fatalf("youtube instances/template not configured: %+v", youtube)
	}
	var youtubeBalancer *HTTPBalancer
	for i := range m.HTTPBalancers {
		if m.HTTPBalancers[i].ID == "youtube_adapter" {
			youtubeBalancer = &m.HTTPBalancers[i]
		}
	}
	if youtubeBalancer == nil || !youtubeBalancer.Enabled || youtubeBalancer.BaseURL != "https://www.youtube.com" ||
		len(youtubeBalancer.Instances) != 2 || youtubeBalancer.FrontSNI != "www.google.com" || !youtubeBalancer.SupportsHLS {
		t.Fatalf("youtube_adapter not configured: %+v", youtubeBalancer)
	}
	for _, section := range []struct {
		name  string
		items []MetadataProvider
	}{
		{"concerts", m.MetadataProviders.Concerts},
		{"clips", m.MetadataProviders.Clips},
	} {
		for _, provider := range section.items {
			if provider.Type == "dailymotion" && provider.PlayerBaseURL != "https://cdndirector.dailymotion.com" {
				t.Fatalf("dailymotion %s player_base_url = %q, want cdndirector host", section.name, provider.PlayerBaseURL)
			}
		}
	}
}

func TestManifestVideoProviderValidation(t *testing.T) {
	cases := []struct {
		name      string
		append    map[string]any
		wantError string
	}{
		{
			name: "vkvideo without auth_url",
			append: map[string]any{
				"id": "vkvideo", "type": "vkvideo", "base_url": "https://web.api.vk.ru",
				"client_id": "6287487", "enabled": true,
			},
			wantError: "auth_url",
		},
		{
			name: "vkvideo with non numeric client_id",
			append: map[string]any{
				"id": "vkvideo", "type": "vkvideo", "base_url": "https://web.api.vk.ru",
				"auth_url": "https://login.vk.ru/?act=get_anonym_token", "client_id": "abc", "enabled": true,
			},
			wantError: "client_id",
		},
		{
			name: "youtube without instances",
			append: map[string]any{
				"id": "youtube", "type": "youtube", "base_url": "https://www.youtube.com",
				"source_url_template":    "https://www.youtube.com/watch?v={video_id}",
				"thumbnail_url_template": "https://i.ytimg.com/vi/{video_id}/hqdefault.jpg",
				"enabled":                true,
			},
			wantError: "instances",
		},
		{
			name: "youtube with bad instance URL",
			append: map[string]any{
				"id": "youtube", "type": "youtube", "base_url": "https://www.youtube.com",
				"instances":              []string{"api.piped.example"},
				"source_url_template":    "https://www.youtube.com/watch?v={video_id}",
				"thumbnail_url_template": "https://i.ytimg.com/vi/{video_id}/hqdefault.jpg",
				"enabled":                true,
			},
			wantError: "instances[0]",
		},
		{
			name: "youtube without thumbnail template",
			append: map[string]any{
				"id": "youtube", "type": "youtube", "base_url": "https://www.youtube.com",
				"instances":           []string{"https://api.piped.example"},
				"source_url_template": "https://www.youtube.com/watch?v={video_id}",
				"enabled":             true,
			},
			wantError: "thumbnail_url_template",
		},
		{
			name: "youtube unknown placeholder",
			append: map[string]any{
				"id": "youtube", "type": "youtube", "base_url": "https://www.youtube.com",
				"instances":              []string{"https://api.piped.example"},
				"source_url_template":    "https://www.youtube.com/watch?v={unknown}",
				"thumbnail_url_template": "https://i.ytimg.com/vi/{video_id}/hqdefault.jpg",
				"enabled":                true,
			},
			wantError: "неизвестный плейсхолдер",
		},
		{
			name: "peertube unknown placeholder",
			append: map[string]any{
				"id": "peertube", "type": "peertube", "base_url": "https://sepiasearch.org",
				"source_url_template": "https://{host}/w/{other}", "enabled": true,
			},
			wantError: "неизвестный плейсхолдер",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := syntheticManifest()
			appendMoviesProvider(raw, tc.append)
			if _, _, err := parseRawManifest(t, raw); err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("err = %v, want contains %q", err, tc.wantError)
			}
		})
	}

	valid := syntheticManifest()
	appendMoviesProvider(valid, map[string]any{
		"id": "peertube", "type": "peertube", "base_url": "https://sepiasearch.org",
		"source_url_template": "https://{host}/w/{uuid}", "enabled": true,
	})
	appendMoviesProvider(valid, map[string]any{
		"id": "youtube", "type": "youtube", "base_url": "https://www.youtube.com",
		"instances":              []string{"https://api.piped.private.coffee", "https://pipedapi.ducks.party"},
		"source_url_template":    "https://www.youtube.com/watch?v={video_id}",
		"thumbnail_url_template": "https://i.ytimg.com/vi/{video_id}/hqdefault.jpg",
		"enabled":                true,
	})
	if _, warnings, err := parseRawManifest(t, valid); err != nil {
		t.Fatalf("valid video providers rejected: %v", err)
	} else {
		for _, warning := range warnings {
			if strings.Contains(warning, "неизвестный type") {
				t.Fatalf("unexpected warning: %s", warning)
			}
		}
	}
}

func TestManifestYouTubeBalancerValidation(t *testing.T) {
	validate := func(balancer map[string]any) error {
		raw := syntheticManifest()
		appendHTTPBalancer(raw, balancer)
		_, _, err := parseRawManifest(t, raw)
		return err
	}
	valid := map[string]any{
		"id": "youtube_adapter", "priority": 11, "categories": []string{"movies", "series", "concerts", "clips"},
		"base_url": "https://www.youtube.com", "instances": []string{"https://api.piped.private.coffee"},
		"front_sni": "www.google.com", "supports_hls": true, "enabled": true,
	}
	if err := validate(valid); err != nil {
		t.Fatalf("valid youtube_adapter rejected: %v", err)
	}

	missingInstances := map[string]any{
		"id": "youtube_adapter", "priority": 11, "categories": []string{"movies"},
		"base_url": "https://www.youtube.com", "front_sni": "www.google.com", "enabled": true,
	}
	if err := validate(missingInstances); err == nil || !strings.Contains(err.Error(), "instances") {
		t.Fatalf("missing instances err = %v", err)
	}
	badInstance := map[string]any{
		"id": "youtube_adapter", "priority": 11, "categories": []string{"movies"},
		"base_url": "https://www.youtube.com", "instances": []string{"ftp://piped.example"},
		"front_sni": "www.google.com", "enabled": true,
	}
	if err := validate(badInstance); err == nil || !strings.Contains(err.Error(), "endpoint") {
		t.Fatalf("bad instance err = %v", err)
	}
	missingFrontSNI := map[string]any{
		"id": "youtube_adapter", "priority": 11, "categories": []string{"movies"},
		"base_url": "https://www.youtube.com", "instances": []string{"https://api.piped.private.coffee"},
		"enabled": true,
	}
	if err := validate(missingFrontSNI); err == nil || !strings.Contains(err.Error(), "front_sni") {
		t.Fatalf("missing front_sni err = %v", err)
	}
	badFrontSNI := map[string]any{
		"id": "youtube_adapter", "priority": 11, "categories": []string{"movies"},
		"base_url": "https://www.youtube.com", "instances": []string{"https://api.piped.private.coffee"},
		"front_sni": "https://www.google.com", "enabled": true,
	}
	if err := validate(badFrontSNI); err == nil || !strings.Contains(err.Error(), "front_sni") {
		t.Fatalf("bad front_sni err = %v", err)
	}
	missingBase := map[string]any{
		"id": "youtube_adapter", "priority": 11, "categories": []string{"movies"},
		"instances": []string{"https://api.piped.private.coffee"}, "front_sni": "www.google.com", "enabled": true,
	}
	if err := validate(missingBase); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing base_url err = %v", err)
	}
}
