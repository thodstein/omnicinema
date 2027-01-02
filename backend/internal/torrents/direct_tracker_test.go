package torrents

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

const directTestCloudflareBody = `<!DOCTYPE html><html lang="en-US"><head><title>Just a moment...</title></head><body><script>window._cf_chl_opt={}</script></body></html>`

func directTestEncodeCP1251(t *testing.T, text string) []byte {
	t.Helper()
	encoded, err := charmap.Windows1251.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatalf("windows-1251 encode: %v", err)
	}
	return encoded
}

func directTestBencodeString(value string) string {
	return strconv.Itoa(len(value)) + ":" + value
}

// directTestTorrent строит валидный bencode .torrent с announce/announce-list
// и возвращает байты и ожидаемый SHA-1 info-hash.
func directTestTorrent(t *testing.T, name string, length int64) (data []byte, hash string) {
	t.Helper()
	announce := "https://tracker.example/announce"
	second := "udp://tracker.example:6969/announce"
	info := "d6:lengthi" + strconv.FormatInt(length, 10) + "e4:name" + directTestBencodeString(name) +
		"12:piece lengthi16384e6:pieces20:01234567890123456789e"
	root := "d8:announce" + directTestBencodeString(announce) +
		"13:announce-listll" + directTestBencodeString(announce) + "el" + directTestBencodeString(second) + "ee" +
		"4:info" + info + "e"
	sum := sha1.Sum([]byte(info))
	return []byte(root), hex.EncodeToString(sum[:])
}

func TestDirectSupportedTrackers(t *testing.T) {
	got := SupportedDirectTrackers()
	want := []string{"anidub", "anifilm", "aniliberty", "anistar", "megapeer", "rutor", "selezen"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("SupportedDirectTrackers() = %v, want %v", got, want)
	}
	for _, name := range want {
		searcher, ok := NewDirectTracker(name, "https://example.test", "", nil)
		if !ok || searcher == nil {
			t.Fatalf("NewDirectTracker(%q) must be supported", name)
		}
		if wantID := "direct_" + name; searcher.ID() != wantID {
			t.Fatalf("default id for %q = %q, want %q", name, searcher.ID(), wantID)
		}
		custom, ok := NewDirectTracker(name, "https://example.test/", "my_"+name, nil)
		if !ok || custom == nil || custom.ID() != "my_"+name {
			t.Fatalf("custom id for %q not preserved: %v", name, custom)
		}
		prefixed, ok := NewDirectTracker("direct_"+name, "https://example.test", "", nil)
		if !ok || prefixed == nil || prefixed.ID() != "direct_"+name {
			t.Fatalf("direct_ prefix for %q must be accepted", name)
		}
	}
	if searcher, ok := NewDirectTracker("unknown_tracker", "https://example.test", "", nil); ok || searcher != nil {
		t.Fatalf("unknown tracker must return (nil,false), got %v, %v", searcher, ok)
	}
	if searcher, ok := NewDirectTracker("", "https://example.test", "", nil); ok || searcher != nil {
		t.Fatalf("empty tracker must return (nil,false), got %v, %v", searcher, ok)
	}
}

func TestDirectTrackerValidation(t *testing.T) {
	for _, name := range SupportedDirectTrackers() {
		searcher, ok := NewDirectTracker(name, "", "", nil)
		if !ok {
			t.Fatalf("NewDirectTracker(%q) failed", name)
		}
		if _, err := searcher.Search(context.Background(), "   "); err == nil || !strings.Contains(err.Error(), "пустой") {
			t.Fatalf("%s empty query error = %v", name, err)
		}
		if _, err := searcher.Search(context.Background(), "matrix"); err == nil || !strings.Contains(err.Error(), "base_url") {
			t.Fatalf("%s missing base_url error = %v", name, err)
		}
	}
}

func TestDirectHelpersCP1251AndSize(t *testing.T) {
	encoded, err := directEncodeWindows1251Query("матрица")
	if err != nil {
		t.Fatalf("encode query: %v", err)
	}
	if encoded != "%EC%E0%F2%F0%E8%F6%E0" {
		t.Fatalf("cp1251 query = %q", encoded)
	}
	if plain, err := directEncodeWindows1251Query("Matrix 2"); err != nil || plain != "Matrix%202" {
		t.Fatalf("ascii query = %q, %v", plain, err)
	}
	decoded := directDecodeWindows1251([]byte{0xCC, 0xE0, 0xF2, 0xF0, 0xE8, 0xF6, 0xE0})
	if decoded != "Матрица" {
		t.Fatalf("cp1251 decode = %q", decoded)
	}
	caseTests := []struct {
		raw  string
		want int64
	}{
		{"265.94 GB", 285550900674},
		{"8.28 GB", 8890582302},
		{"694.43 MB", 728162631},
		{"426.6 Mb", 447322521},
		{"323.94 МБ", 339675709},
		{"no size", 0},
		{"", 0},
	}
	for _, tc := range caseTests {
		if got := directParseSizeBytes(tc.raw); got != tc.want {
			t.Fatalf("directParseSizeBytes(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
	if got := directMagnetXLLength("magnet:?xt=urn:btih:abc&xl=16982871429&dn=x"); got != 16982871429 {
		t.Fatalf("magnet xl = %d", got)
	}
	if got := directMagnetXLLength("magnet:?xt=urn:btih:abc"); got != 0 {
		t.Fatalf("magnet without xl = %d", got)
	}
}

func TestDirectHelpersDates(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"09 Июл 26", "2026-07-09T00:00:00Z"},
		{"16 Май 26", "2026-05-16T00:00:00Z"},
		{"26 Сен 26", "2026-09-26T00:00:00Z"},
		{"26-03-2023", "2023-03-26T00:00:00Z"},
		{"20.02.2022 00:02", "2022-02-20T00:02:00Z"},
		{"5 апреля 2022 г., 0:18", "2022-04-05T00:18:00Z"},
		{"10 декабря 2026 11:00", "2026-12-10T11:00:00Z"},
		{"2022-02-19 20:41:51", "2022-02-19T20:41:51Z"},
		{"2022-02-20T00:14:43+03:00", "2022-02-19T21:14:43Z"},
		{"2019-05-01T17:53:00+00:00", "2019-05-01T17:53:00Z"},
		{"недавно", "недавно"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := directParseTrackerDate(tc.raw); got != tc.want {
			t.Fatalf("directParseTrackerDate(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestDirectResolveSameHostURL(t *testing.T) {
	base := "https://use.selezen.club"
	cases := map[string]string{
		"/relizy-ot-selezen/1-test.html":                         "https://use.selezen.club/relizy-ot-selezen/1-test.html",
		"https://use.selezen.club/relizy-ot-selezen/2-test.html": "https://use.selezen.club/relizy-ot-selezen/2-test.html",
		"https://www.use.selezen.club/x.html":                    "https://www.use.selezen.club/x.html",
		"https://evil.example/x.html":                            "",
		"http://127.0.0.1/admin":                                 "",
		"javascript:alert(1)":                                    "",
		"//use.selezen.club/proto-relative":                      "https://use.selezen.club/proto-relative",
	}
	for raw, want := range cases {
		if got := directResolveSameHostURL(base, raw); got != want {
			t.Fatalf("directResolveSameHostURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestDirectBencodeTorrent(t *testing.T) {
	data, wantHash := directTestTorrent(t, "test1", 123456)
	magnet, hash, length, err := directMagnetFromTorrentData(data, "fallback")
	if err != nil {
		t.Fatalf("directMagnetFromTorrentData: %v", err)
	}
	if hash != wantHash {
		t.Fatalf("hash = %q, want %q", hash, wantHash)
	}
	if length != 123456 {
		t.Fatalf("length = %d, want 123456", length)
	}
	if !strings.HasPrefix(magnet, "magnet:?xt=urn:btih:"+wantHash+"&dn=test1&tr=") {
		t.Fatalf("unexpected magnet: %q", magnet)
	}
	if strings.Count(magnet, "tr=") != 2 || strings.Contains(magnet, "fallback") {
		t.Fatalf("announce trackers/dn mismatch: %q", magnet)
	}
	fallbackMagnet, _, _, err := directMagnetFromTorrentData(data, "fallback")
	if err != nil || !strings.Contains(fallbackMagnet, "dn=test1") {
		t.Fatalf("torrent name must win over fallback: %q, %v", fallbackMagnet, err)
	}

	if _, _, _, err := directMagnetFromTorrentData(nil, ""); err == nil {
		t.Fatal("empty torrent must fail")
	}
	if _, _, _, err := directMagnetFromTorrentData([]byte("i123e"), ""); err == nil {
		t.Fatal("non-dict torrent must fail")
	}
	if _, _, _, err := directMagnetFromTorrentData([]byte("d8:announce3:abc"), ""); err == nil {
		t.Fatal("truncated torrent must fail")
	}
	if _, _, _, err := directMagnetFromTorrentData([]byte("d8:announce3:abce"), ""); err == nil {
		t.Fatal("torrent without info must fail")
	}
	if _, _, _, err := directMagnetFromTorrentData([]byte("d4:infod6:lengthi5e4:name99:xee"), ""); err == nil {
		t.Fatal("out-of-bounds bencode string must fail")
	}

	// AniFilm кладёт в announce-list пустую строку вместо списка.
	weird := "d8:announce" + directTestBencodeString("http://anifilm.one/announce") +
		"13:announce-list0:" +
		"4:infod6:lengthi100e4:name4:testee"
	weirdMagnet, weirdHash, weirdLength, err := directMagnetFromTorrentData([]byte(weird), "")
	if err != nil {
		t.Fatalf("torrent with string announce-list must parse: %v", err)
	}
	wantInfo := "d6:lengthi100e4:name4:teste"
	wantSum := sha1.Sum([]byte(wantInfo))
	if weirdHash != hex.EncodeToString(wantSum[:]) || weirdLength != 100 ||
		weirdMagnet != "magnet:?xt=urn:btih:"+hex.EncodeToString(wantSum[:])+"&dn=test&tr="+
			url.QueryEscape("http://anifilm.one/announce") {
		t.Fatalf("unexpected weird torrent parse: magnet=%q hash=%q length=%d", weirdMagnet, weirdHash, weirdLength)
	}
}

func TestDirectCloudflareDetection(t *testing.T) {
	if !directLooksLikeCloudflare([]byte(directTestCloudflareBody)) {
		t.Fatal("cloudflare fixture must be detected")
	}
	if !directLooksLikeCloudflare([]byte(`<title>Attention Required! | Cloudflare</title>`)) {
		t.Fatal("attention required page must be detected")
	}
	if directLooksLikeCloudflare([]byte(`<html><body>Обычная страница трекера</body></html>`)) {
		t.Fatal("normal page must not look like cloudflare")
	}
}

func TestDirectParallelHonorsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := make([]bool, 4)
	directParallel(ctx, len(called), 2, func(_ context.Context, i int) { called[i] = true })
	for i, ok := range called {
		if ok {
			t.Fatalf("fn(%d) must not be called with canceled context", i)
		}
	}
	start := time.Now()
	var seen [3]int
	directParallel(context.Background(), 3, 1, func(_ context.Context, i int) { seen[i] = i + 1 })
	if time.Since(start) > 2*time.Second {
		t.Fatal("directParallel took too long")
	}
	if seen[0] != 1 || seen[1] != 2 || seen[2] != 3 {
		t.Fatalf("directParallel did not run all indexes: %v", seen)
	}
}
