package subtitles

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
)

func buildZip(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractSubtitleFromZipSelectsEpisodeAndDecodesCP1251(t *testing.T) {
	cp1251, err := charmap.Windows1251.NewEncoder().Bytes([]byte("1\r\n00:00:01,000 --> 00:00:02,000\r\nПривет, мир!\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	archive := buildZip(t, map[string][]byte{
		"Subs/Show.S01E01.RUS.srt":       []byte("1\n00:00:01,000 --> 00:00:02,000\nWrong episode\n"),
		"Subs/Show.S01E02.RUS.srt":       cp1251,
		"__MACOSX/._Show.S01E02.RUS.srt": []byte("mac"),
		"readme.txt":                     []byte("not a subtitle"),
	})
	content, name, err := ExtractSubtitleFromZip(archive, ZipSelectOptions{MaxBytes: 4096, Season: 1, Episode: 2})
	if err != nil {
		t.Fatalf("ExtractSubtitleFromZip: %v", err)
	}
	if name != "Subs/Show.S01E02.RUS.srt" {
		t.Fatalf("selected member = %q", name)
	}
	if decoded := DecodeCharset(content, ""); !strings.Contains(decoded, "Привет, мир!") {
		t.Fatalf("CP1251 decode failed: %q", decoded)
	}
	utf8, err := decodeZipSubtitleToUTF8(archive, ZipSelectOptions{MaxBytes: 4096, Season: 1, Episode: 2}, "")
	if err != nil {
		t.Fatalf("decodeZipSubtitleToUTF8: %v", err)
	}
	if !strings.Contains(string(utf8), "Привет, мир!") {
		t.Fatalf("zip charset conversion failed: %q", utf8)
	}
	// Single-file archive without episode markers selects the only member.
	single := buildZip(t, map[string][]byte{
		"Movie.2020.srt": []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n"),
		"notes.txt":      []byte("ignore"),
	})
	content, name, err = ExtractSubtitleFromZip(single, ZipSelectOptions{MaxBytes: 4096, Season: 1, Episode: 5})
	if err != nil || name != "Movie.2020.srt" || !strings.Contains(string(content), "Hello") {
		t.Fatalf("single-member archive = %q, %q, %v", content, name, err)
	}
}

func TestExtractSubtitleFromZipRejectsTraversalBombsAndInvalidArchives(t *testing.T) {
	if _, _, err := ExtractSubtitleFromZip(nil, ZipSelectOptions{}); err == nil {
		t.Fatal("empty data must fail")
	}
	if _, _, err := ExtractSubtitleFromZip([]byte("not a zip"), ZipSelectOptions{}); err == nil {
		t.Fatal("non-zip data must fail")
	}
	traversal := buildZip(t, map[string][]byte{
		"../evil.srt": []byte("1\n00:00:01,000 --> 00:00:02,000\nEvil\n"),
	})
	if _, _, err := ExtractSubtitleFromZip(traversal, ZipSelectOptions{}); err == nil || !strings.Contains(err.Error(), "path traversal") {
		t.Fatalf("traversal error = %v", err)
	}
	absolute := buildZip(t, map[string][]byte{
		"/etc/passwd.srt": []byte("1\n00:00:01,000 --> 00:00:02,000\nEvil\n"),
	})
	if _, _, err := ExtractSubtitleFromZip(absolute, ZipSelectOptions{}); err == nil || !strings.Contains(err.Error(), "абсолютный") {
		t.Fatalf("absolute path error = %v", err)
	}
	drive := buildZip(t, map[string][]byte{
		"C:/subs/evil.srt": []byte("1\n00:00:01,000 --> 00:00:02,000\nEvil\n"),
	})
	if _, _, err := ExtractSubtitleFromZip(drive, ZipSelectOptions{}); err == nil || !strings.Contains(err.Error(), "диском") {
		t.Fatalf("drive path error = %v", err)
	}
	tooMany := map[string][]byte{}
	for i := 0; i < MaxZipEntries+1; i++ {
		tooMany["file"+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt"] = []byte("x")
	}
	if _, _, err := ExtractSubtitleFromZip(buildZip(t, tooMany), ZipSelectOptions{}); err == nil || !strings.Contains(err.Error(), "слишком много файлов") {
		t.Fatalf("entry count error = %v", err)
	}
	bomb := buildZip(t, map[string][]byte{
		"bomb.srt": bytes.Repeat([]byte("A"), 2<<20),
	})
	if _, _, err := ExtractSubtitleFromZip(bomb, ZipSelectOptions{MaxBytes: 1024}); err == nil || !strings.Contains(err.Error(), "больше лимита") {
		t.Fatalf("zip bomb error = %v", err)
	}
	noSubtitles := buildZip(t, map[string][]byte{"readme.txt": []byte("hello")})
	if _, _, err := ExtractSubtitleFromZip(noSubtitles, ZipSelectOptions{}); err == nil || !strings.Contains(err.Error(), "не содержит файлов субтитров") {
		t.Fatalf("no subtitles error = %v", err)
	}
	forcedOnly := buildZip(t, map[string][]byte{
		"Movie.2020.Forced.srt": []byte("1\n00:00:01,000 --> 00:00:02,000\nSigns\n"),
	})
	if _, _, err := ExtractSubtitleFromZip(forcedOnly, ZipSelectOptions{}); err == nil || !strings.Contains(err.Error(), "forced") {
		t.Fatalf("forced-only error = %v", err)
	}
}

func TestDownloadSubtitleExtractsZip(t *testing.T) {
	cp1251, err := charmap.Windows1251.NewEncoder().Bytes([]byte("1\n00:00:01,000 --> 00:00:02,000\nПривет из архива\n"))
	if err != nil {
		t.Fatal(err)
	}
	goodZip := buildZip(t, map[string][]byte{"movie.ru.srt": cp1251})
	evilZip := buildZip(t, map[string][]byte{"../../evil.srt": []byte("x")})
	bombZip := buildZip(t, map[string][]byte{"big.srt": bytes.Repeat([]byte("B"), 8192)})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good.zip":
			_, _ = w.Write(goodZip)
		case "/evil.zip":
			_, _ = w.Write(evilZip)
		case "/bomb.zip":
			_, _ = w.Write(bombZip)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	raw, err := DownloadSubtitle(context.Background(), server.Client(), server.URL+"/good.zip", true, 4096)
	if err != nil {
		t.Fatalf("zip download: %v", err)
	}
	if decoded := DecodeCharset(raw, ""); !strings.Contains(decoded, "Привет из архива") {
		t.Fatalf("downloaded zip content = %q", decoded)
	}
	if _, err := DownloadSubtitle(context.Background(), server.Client(), server.URL+"/evil.zip", true, 4096); err == nil || !strings.Contains(err.Error(), "ZIP") {
		t.Fatalf("evil zip error = %v", err)
	}
	if _, err := DownloadSubtitle(context.Background(), server.Client(), server.URL+"/bomb.zip", true, 1024); err == nil || !strings.Contains(err.Error(), "лимита") {
		t.Fatalf("bomb zip error = %v", err)
	}
	// Existing plain body path remains untouched.
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "1\n00:00:01,000 --> 00:00:02,000\nPlain\n")
	}))
	defer plain.Close()
	raw, err = DownloadSubtitle(context.Background(), plain.Client(), plain.URL, true, 0)
	if err != nil || !strings.Contains(string(raw), "Plain") {
		t.Fatalf("plain download = %q, %v", raw, err)
	}
}
