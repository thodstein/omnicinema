package localization

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSearchProvidersRankingHashReleaseLanguageAndDedupe(t *testing.T) {
	providerA := &fakeProvider{id: "provider_a", list: []subtitles.Candidate{
		{ID: "provider_a:ru1", Source: "provider_a", Language: "ru", LanguageName: "Русский", ReleaseName: "Other.RU", DownloadURL: "https://example.com/ru1.srt"},
		{ID: "provider_a:hash", Source: "provider_a", Language: "en", LanguageName: "Английский", Hash: "HASH123", ReleaseName: "Hash.Match", DownloadURL: "https://example.com/en-hash.srt"},
		{ID: "provider_a:hash-dup", Source: "provider_a", Language: "ru", LanguageName: "Русский", Hash: "hash123", DownloadURL: "https://example.com/hash-dup.srt"},
	}}
	providerB := &fakeProvider{id: "provider_b", list: []subtitles.Candidate{
		{ID: "provider_b:rel", Source: "provider_b", Language: "ru", LanguageName: "Русский", ReleaseName: "Movie.2020.1080p.BluRay.x264-GRP", DownloadURL: "https://example.com/rel.srt"},
	}}
	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Providers: []subtitles.Provider{providerA, providerB}, Translator: &fakeTranslator{},
	}})
	cands, err := svc.SearchSubtitles(context.Background(), subtitles.Query{
		IMDBID:      "tt0133093",
		VideoHash:   "hash123",
		ReleaseName: "Movie.2020.1080p.BluRay.x264-GRP",
	})
	if err != nil {
		t.Fatalf("SearchSubtitles: %v", err)
	}
	if len(cands) != 3 {
		t.Fatalf("candidates = %d, want 3 (duplicate hash dropped): %+v", len(cands), cands)
	}
	if cands[0].ID != "provider_a:hash" {
		t.Fatalf("candidate[0] = %+v, want hash match first", cands[0])
	}
	if cands[1].ID != "provider_b:rel" {
		t.Fatalf("candidate[1] = %+v, want release-name match second", cands[1])
	}
	if cands[2].ID != "provider_a:ru1" || cands[2].Language != "ru" {
		t.Fatalf("candidate[2] = %+v, want Russian candidate last", cands[2])
	}
	// Query hints reach providers unchanged.
	if providerA.last.VideoHash != "hash123" || providerA.last.ReleaseName != "Movie.2020.1080p.BluRay.x264-GRP" {
		t.Fatalf("query hints not propagated: %+v", providerA.last)
	}
}

type fakeDownloadProvider struct {
	id         string
	candidates []subtitles.Candidate
	raw        []byte
	mu         sync.Mutex
	downloads  int
}

func (f *fakeDownloadProvider) ID() string { return f.id }

func (f *fakeDownloadProvider) Search(_ context.Context, _ subtitles.Query) ([]subtitles.Candidate, error) {
	return append([]subtitles.Candidate(nil), f.candidates...), nil
}

func (f *fakeDownloadProvider) DownloadCandidate(_ context.Context, _ subtitles.Candidate, _ bool, _ int64) ([]byte, error) {
	f.mu.Lock()
	f.downloads++
	f.mu.Unlock()
	return append([]byte(nil), f.raw...), nil
}

func TestLocalizationJobUsesProviderCandidateDownloader(t *testing.T) {
	provider := &fakeDownloadProvider{
		id: "dl_provider",
		candidates: []subtitles.Candidate{{
			ID: "dl_provider:1", Source: "dl_provider", Language: "ru", LanguageName: "Русский",
			FileName: "movie.ru.srt", DownloadURL: "https://example.com/never-called.srt",
		}},
		raw: []byte("1\r\n00:00:01,000 --> 00:00:02,000\r\nПривет с сервера\r\n"),
	}
	blockedClient := func(string) *http.Client {
		return &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("network must not be used")
		})}
	}
	svc := newTestService(t, Options{
		ClientFor: blockedClient,
		Components: Components{
			Enabled: true, Providers: []subtitles.Provider{provider}, Translator: &fakeTranslator{},
		},
	})
	job, err := svc.CreateJob(JobRequest{IMDBID: "tt0133093", Mode: ModeSubtitles})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	done := waitJob(t, svc, job.ID)
	if done.Status != StatusDone || done.Result == nil {
		t.Fatalf("job failed: %+v", done)
	}
	provider.mu.Lock()
	downloads := provider.downloads
	provider.mu.Unlock()
	if downloads != 1 {
		t.Fatalf("provider DownloadCandidate calls = %d, want 1", downloads)
	}
	content, _ := readArtifact(t, svc, job.ID, "subs.ru.srt")
	if !strings.Contains(string(content), "Привет с сервера") {
		t.Fatalf("artifact content = %q", content)
	}
}
