package subtitles

import (
	"math"
	"testing"
)

func TestNormalizeLanguageISO639AndNames(t *testing.T) {
	cases := map[string]string{
		"eng": "en", "rus": "ru", "ger": "de", "deu": "de", "fre": "fr", "fra": "fr",
		"cze": "cs", "ces": "cs", "dut": "nl", "nld": "nl", "chi": "zh", "zho": "zh",
		"pob": "pt", "por": "pt", "rum": "ro", "ron": "ro", "gre": "el", "ell": "el",
		"per": "fa", "fas": "fa", "ice": "is", "isl": "is", "alb": "sq", "sqi": "sq",
		"arm": "hy", "hye": "hy", "geo": "ka", "kat": "ka", "slo": "sk", "slk": "sk",
		"may": "ms", "msa": "ms", "UKR": "uk", "ru-RU": "ru", "en_US": "en",
		"Russian": "ru", "English": "en", "Chinese (Simplified)": "zh",
		"Portuguese (Brazilian)": "pt", "Serbian (Cyrillic)": "sr", "Català": "ca",
		"Euskera": "eu", "Galego": "gl", "Farsi/Persian": "fa", "und": "und", "": "",
	}
	for input, want := range cases {
		if got := NormalizeLanguage(input); got != want {
			t.Errorf("NormalizeLanguage(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestReleaseNameSimilarityDeterministic(t *testing.T) {
	if got := ReleaseNameSimilarity("The.Matrix.1999.1080p.BluRay.x264-FGT", "the matrix 1999 1080p bluray x264 fgt"); math.Abs(got-1) > 1e-9 {
		t.Fatalf("normalized identical releases similarity = %v, want 1", got)
	}
	high := ReleaseNameSimilarity("The.Matrix.1999.1080p.BluRay.x264-FGT", "The.Matrix.1999.1080p.BluRay.x264-FG")
	if high < ReleaseNameMatchThreshold {
		t.Fatalf("near-identical similarity = %v, want >= %v", high, ReleaseNameMatchThreshold)
	}
	low := ReleaseNameSimilarity("The.Matrix.1999.1080p.BluRay.x264-FGT", "Inception.2010.720p.WEB-DL.DD5.1")
	if low >= ReleaseNameMatchThreshold {
		t.Fatalf("unrelated similarity = %v, want < %v", low, ReleaseNameMatchThreshold)
	}
	if got := ReleaseNameSimilarity("", "anything"); got != 0 {
		t.Fatalf("empty similarity = %v, want 0", got)
	}
	cyr := ReleaseNameSimilarity("Матрица.1999.BDRip.1080p", "Матрица 1999 BDRip 1080p")
	if cyr != 1 {
		t.Fatalf("cyrillic normalized similarity = %v, want 1", cyr)
	}
	// Deterministic across repeated calls.
	first := ReleaseNameSimilarity("Show.S01E01.1080p.WEB-DL", "Show.S01E01.1080p.WEB")
	for i := 0; i < 5; i++ {
		if got := ReleaseNameSimilarity("Show.S01E01.1080p.WEB-DL", "Show.S01E01.1080p.WEB"); got != first {
			t.Fatalf("non-deterministic similarity %v vs %v", got, first)
		}
	}
}

func TestRankCandidatesOrderAndDedupe(t *testing.T) {
	candidates := []Candidate{
		{ID: "other:1", Source: "other", Language: "en", ReleaseName: "Unrelated.Release", DownloadURL: "https://example.com/a.srt"},
		{ID: "ru:1", Source: "ru", Language: "ru", ReleaseName: "Other.Russian", DownloadCount: 5, DownloadURL: "https://example.com/ru.srt"},
		{ID: "hash:1", Source: "hash", Language: "en", Hash: "ABCDEF0123456789", ReleaseName: "Hash.Match", DownloadURL: "https://example.com/hash.srt"},
		{ID: "rel:1", Source: "rel", Language: "en", ReleaseName: "Movie.2020.1080p.BluRay.x264-GROUP", DownloadURL: "https://example.com/rel.srt"},
		{ID: "dup-url", Source: "dup", Language: "ru", DownloadURL: "https://example.com/a.srt"},
		{ID: "dup-hash", Source: "duphash", Language: "ru", Hash: "abcdef0123456789", DownloadURL: "https://example.com/duphash.srt"},
		{ID: "ru:1", Source: "ru", Language: "ru", DownloadURL: "https://mirror.example.com/ru.srt"},
		{ID: "empty", Source: "empty", Language: "ru"},
	}
	query := RankingQuery{
		VideoHash:         "abcdef0123456789",
		ReleaseName:       "Movie.2020.1080p.BluRay.x264-GROUP",
		PreferredLanguage: "ru",
	}
	ranked := RankCandidates(candidates, query)
	if len(ranked) != 4 {
		t.Fatalf("ranked len = %d, want 4 (dedupe url/hash/id and drop empty url): %+v", len(ranked), ranked)
	}
	// 1) hash match wins even though it is English while preferred is Russian.
	if ranked[0].ID != "hash:1" {
		t.Fatalf("first = %+v, want hash match", ranked[0])
	}
	// 2) release-name match (>=85%) outranks language preference.
	if ranked[1].ID != "rel:1" {
		t.Fatalf("second = %+v, want release match", ranked[1])
	}
	// 3) requested language (ru) before en.
	if ranked[2].ID != "ru:1" || ranked[3].ID != "other:1" {
		t.Fatalf("language order mismatch: %+v", ranked)
	}

	// Download count and rating tie-break within same language.
	tie := []Candidate{
		{ID: "a", Language: "ru", DownloadCount: 10, DownloadURL: "https://example.com/1.srt"},
		{ID: "b", Language: "ru", DownloadCount: 50, DownloadURL: "https://example.com/2.srt"},
		{ID: "c", Language: "ru", DownloadCount: 50, Rating: "good", DownloadURL: "https://example.com/3.srt"},
		{ID: "d", Language: "ru", DownloadCount: 50, Rating: "bad", DownloadURL: "https://example.com/4.srt"},
	}
	got := RankCandidates(tie, RankingQuery{PreferredLanguage: "ru"})
	wantIDs := []string{"c", "b", "d", "a"}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("tie order[%d] = %q, want %q (%+v)", i, got[i].ID, want, got)
		}
	}

	// Preferred English ranks English first, Russian second.
	lang := []Candidate{
		{ID: "ru", Language: "ru", DownloadURL: "https://example.com/ru.srt"},
		{ID: "en", Language: "en", DownloadURL: "https://example.com/en.srt"},
		{ID: "de", Language: "de", DownloadURL: "https://example.com/de.srt"},
	}
	got = RankCandidates(lang, RankingQuery{PreferredLanguage: "en"})
	if got[0].ID != "en" || got[1].ID != "ru" || got[2].ID != "de" {
		t.Fatalf("preferred language order = %+v", got)
	}
	// Default preferred is Russian.
	got = RankCandidates(lang, RankingQuery{})
	if got[0].ID != "ru" {
		t.Fatalf("default preferred must be ru: %+v", got)
	}
	if RankCandidates(nil, query) != nil {
		t.Fatal("nil input must yield nil")
	}
}

func TestRankCandidatesReleaseSimilarityOnlyAboveThreshold(t *testing.T) {
	base := RankingQuery{ReleaseName: "Show.S01E01.1080p.WEB-DL.DDP5.1.H264-GROUP", PreferredLanguage: "ru"}
	candidates := []Candidate{
		{ID: "ru-unrelated", Language: "ru", ReleaseName: "Show.S01E01.720p.HDTV.XviD-OLD", DownloadURL: "https://example.com/1.srt"},
		{ID: "en-match", Language: "en", ReleaseName: "Show.S01E01.1080p.WEB-DL.DDP5.1.H264-GROUP", DownloadURL: "https://example.com/2.srt"},
	}
	got := RankCandidates(candidates, base)
	if got[0].ID != "en-match" {
		t.Fatalf("expected >=85%% release match first even for en vs ru: %+v", got)
	}
}
