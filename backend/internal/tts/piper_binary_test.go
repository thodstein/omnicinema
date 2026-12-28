package tts

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testArchiveEntry struct {
	Name    string
	Body    []byte
	Symlink string
	Mode    fs.FileMode
}

func buildZipBytes(t *testing.T, entries []testArchiveEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.Name, Method: zip.Deflate}
		if e.Symlink != "" {
			hdr.SetMode(os.ModeSymlink | 0o777)
		} else {
			mode := e.Mode
			if mode == 0 {
				mode = 0o644
			}
			hdr.SetMode(mode)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip create %s: %v", e.Name, err)
		}
		if e.Symlink != "" {
			if _, err := w.Write([]byte(e.Symlink)); err != nil {
				t.Fatalf("zip write symlink %s: %v", e.Name, err)
			}
			continue
		}
		if _, err := w.Write(e.Body); err != nil {
			t.Fatalf("zip write %s: %v", e.Name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func buildTarGzBytes(t *testing.T, entries []testArchiveEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.Name, Mode: 0o644}
		if e.Symlink != "" {
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = e.Symlink
			hdr.Mode = 0o777
			hdr.Size = 0
		} else {
			hdr.Typeflag = tar.TypeReg
			if e.Mode != 0 {
				hdr.Mode = int64(e.Mode.Perm())
			}
			hdr.Size = int64(len(e.Body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header %s: %v", e.Name, err)
		}
		if e.Symlink == "" {
			if _, err := tw.Write(e.Body); err != nil {
				t.Fatalf("tar write %s: %v", e.Name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeTempArchive(t *testing.T, name string, data []byte) string {
	t.Helper()
	fp := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(fp, data, 0o644); err != nil {
		t.Fatalf("write archive %s: %v", name, err)
	}
	return fp
}

func newMappedTLSClient(t *testing.T, srv *httptest.Server) *http.Client {
	t.Helper()
	baseTransport, ok := srv.Client().Transport.(*http.Transport)
	if !ok {
		t.Fatalf("unexpected httptest transport %T", srv.Client().Transport)
	}
	tr := baseTransport.Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // test-only TLS fixture
	addr := srv.Listener.Addr().String()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
	return &http.Client{Transport: tr}
}

func TestValidateBinaryURL(t *testing.T) {
	cases := []struct {
		name         string
		raw          string
		allowPrivate bool
		wantErr      bool
	}{
		{name: "https public", raw: "https://example.com/piper.zip", wantErr: false},
		{name: "http public production", raw: "http://example.com/piper.zip", wantErr: true},
		{name: "http private test", raw: "http://127.0.0.1:8080/piper.zip", allowPrivate: true, wantErr: false},
		{name: "https private test", raw: "https://127.0.0.1:8443/piper.zip", allowPrivate: true, wantErr: false},
		{name: "https public allow private", raw: "https://example.com/piper.zip", allowPrivate: true, wantErr: false},
		{name: "http public allow private", raw: "http://example.com/piper.zip", allowPrivate: true, wantErr: false},
		{name: "loopback production", raw: "https://127.0.0.1/piper.zip", wantErr: true},
		{name: "private ip production", raw: "https://10.0.0.5/piper.zip", wantErr: true},
		{name: "ipv6 loopback production", raw: "https://[::1]/piper.zip", wantErr: true},
		{name: "localhost production", raw: "https://localhost/piper.zip", wantErr: true},
		{name: "local suffix production", raw: "https://cdn.local/piper.zip", wantErr: true},
		{name: "userinfo rejected", raw: "https://user:pass@example.com/piper.zip", wantErr: true},
		{name: "userinfo rejected allow private", raw: "https://user:pass@127.0.0.1/piper.zip", allowPrivate: true, wantErr: true},
		{name: "placeholder rejected", raw: "https://example.com/REPLACE_WITH_PIPER_URL", wantErr: true},
		{name: "placeholder lowercase rejected", raw: "https://example.com/replace_with_piper_url", wantErr: true},
		{name: "no scheme", raw: "example.com/piper.zip", wantErr: true},
		{name: "empty", raw: "", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateBinaryURL(tc.raw, tc.allowPrivate)
			if tc.wantErr && err == nil {
				t.Fatalf("validateBinaryURL(%q, %v) = nil, want error", tc.raw, tc.allowPrivate)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("validateBinaryURL(%q, %v) = %v, want nil", tc.raw, tc.allowPrivate, err)
			}
		})
	}
}

func TestInstallExternalBinaryZipCache(t *testing.T) {
	archive := buildZipBytes(t, []testArchiveEntry{
		{Name: "piper.exe", Body: []byte("fake-piper-exe")},
		{Name: "espeak-ng-data/ru_dict", Body: []byte("dict")},
		{Name: "onnxruntime.dll", Body: []byte("dll")},
	})
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/piper.zip" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	sum := sha256HexBytes(archive)
	spec := BinarySpec{
		OS:                runtime.GOOS,
		Version:           "1.9.0-test",
		URL:               srv.URL + "/piper.zip",
		SHA256:            sum,
		Archive:           "zip",
		Exe:               "piper.exe",
		EspeakData:        "espeak-ng-data",
		MaxArchiveBytes:   1 << 20,
		MaxExtractedBytes: 1 << 20,
	}
	bin, err := prepareExternalBinary(context.Background(), srv.Client(), dataDir, spec, true, true)
	if err != nil {
		t.Fatalf("prepareExternalBinary: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP requests = %d, want 1", hits.Load())
	}
	if got, want := filepath.Base(bin.dir), runtime.GOOS+"-1.9.0-test"; got != want {
		t.Fatalf("cache dir = %q, want %q", got, want)
	}
	body, err := os.ReadFile(bin.exe)
	if err != nil || string(body) != "fake-piper-exe" {
		t.Fatalf("exe content = %q, err=%v", string(body), err)
	}
	if st, err := os.Stat(bin.espeakDir); err != nil || !st.IsDir() {
		t.Fatalf("espeak dir missing: %v", err)
	}
	marker, err := os.ReadFile(filepath.Join(bin.dir, binaryMarkerFile))
	if err != nil || strings.TrimSpace(string(marker)) != sum {
		t.Fatalf("marker = %q, err=%v", string(marker), err)
	}
	// Cache hit: no additional HTTP request, even with downloads disabled.
	bin2, err := prepareExternalBinary(context.Background(), srv.Client(), dataDir, spec, false, true)
	if err != nil {
		t.Fatalf("cached prepareExternalBinary: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP requests after cache hit = %d, want 1", hits.Load())
	}
	if bin2.dir != bin.dir || bin2.exe != bin.exe || bin2.espeakDir != bin.espeakDir {
		t.Fatalf("cached binary mismatch: %+v vs %+v", bin2, bin)
	}
}

func TestInstallExternalBinaryTarGzInferredKey(t *testing.T) {
	archive := buildTarGzBytes(t, []testArchiveEntry{
		{Name: "piper", Body: []byte("fake-piper-linux"), Mode: 0o755},
		{Name: "espeak-ng-data/en_dict", Body: []byte("dict")},
		{Name: "libpiper.so", Body: []byte("so")},
	})
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	sum := sha256HexBytes(archive)
	spec := BinarySpec{
		OS:                runtime.GOOS,
		URL:               srv.URL + "/piper.tar.gz",
		SHA256:            sum,
		Exe:               "piper",
		EspeakData:        "espeak-ng-data",
		MaxArchiveBytes:   1 << 20,
		MaxExtractedBytes: 1 << 20,
	}
	bin, err := prepareExternalBinary(context.Background(), srv.Client(), dataDir, spec, true, true)
	if err != nil {
		t.Fatalf("prepareExternalBinary: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP requests = %d, want 1", hits.Load())
	}
	if got, want := filepath.Base(bin.dir), runtime.GOOS+"-"+sum[:12]; got != want {
		t.Fatalf("cache dir = %q, want %q", got, want)
	}
	body, err := os.ReadFile(bin.exe)
	if err != nil || string(body) != "fake-piper-linux" {
		t.Fatalf("exe content = %q, err=%v", string(body), err)
	}
	if _, err := os.Stat(filepath.Join(bin.espeakDir, "en_dict")); err != nil {
		t.Fatalf("espeak data missing: %v", err)
	}
}

func TestInstallBinaryArchiveSHAMismatch(t *testing.T) {
	archive := buildZipBytes(t, []testArchiveEntry{
		{Name: "piper.exe", Body: []byte("fake-exe")},
		{Name: "espeak-ng-data/ru_dict", Body: []byte("dict")},
	})
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	spec := BinarySpec{
		OS:      runtime.GOOS,
		Version: "sha-mismatch",
		URL:     srv.URL + "/piper.zip",
		SHA256:  strings.Repeat("0", 64),
		Archive: "zip",
		Exe:     "piper.exe",
	}
	_, err := prepareExternalBinary(context.Background(), srv.Client(), dataDir, spec, true, true)
	if err == nil {
		t.Fatal("SHA mismatch must fail")
	}
	if !errors.Is(err, ErrBinaryUnavailable) {
		t.Fatalf("error must wrap ErrBinaryUnavailable: %v", err)
	}
	if !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("error should mention SHA-256: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP requests = %d, want 1", hits.Load())
	}
	cacheDir := filepath.Join(dataDir, "piper-bin", "external", externalBinaryKey(spec))
	if _, statErr := os.Stat(cacheDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cache dir must not be created on SHA mismatch: stat err=%v", statErr)
	}
	err = filepath.WalkDir(dataDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Name() == "piper.exe" {
			return errors.New("exe must not be extracted before SHA verification")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPrepareExternalBinaryNoDownload(t *testing.T) {
	dataDir := t.TempDir()
	spec := BinarySpec{
		OS:      runtime.GOOS,
		Version: "missing",
		URL:     "https://example.com/piper.zip",
		SHA256:  strings.Repeat("a", 64),
		Archive: "zip",
		Exe:     "piper.exe",
	}
	_, err := prepareExternalBinary(context.Background(), http.DefaultClient, dataDir, spec, false, false)
	if err == nil || !errors.Is(err, ErrBinaryUnavailable) {
		t.Fatalf("expected ErrBinaryUnavailable, got %v", err)
	}
	if !strings.Contains(err.Error(), "автозагрузка отключена") {
		t.Fatalf("unexpected error text: %v", err)
	}
}

func TestPrepareExternalBinaryConcurrentInstances(t *testing.T) {
	archive := buildZipBytes(t, []testArchiveEntry{
		{Name: "piper.exe", Body: []byte("fake-exe")},
		{Name: "espeak-ng-data/ru_dict", Body: []byte("dict")},
	})
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(60 * time.Millisecond)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	dataDir := t.TempDir()
	spec := BinarySpec{
		OS:         runtime.GOOS,
		Version:    "concurrent",
		URL:        srv.URL + "/piper.zip",
		SHA256:     sha256HexBytes(archive),
		Archive:    "zip",
		Exe:        "piper.exe",
		EspeakData: "espeak-ng-data",
	}
	bins := make([]*piperBinary, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			bins[i], errs[i] = prepareExternalBinary(context.Background(), srv.Client(), dataDir, spec, true, true)
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < 2; i++ {
		if errs[i] != nil || bins[i] == nil {
			t.Fatalf("instance %d: bin=%v err=%v", i, bins[i], errs[i])
		}
		if bins[i].dir != bins[0].dir || bins[i].exe != bins[0].exe {
			t.Fatalf("instances installed different paths: %+v vs %+v", bins[i], bins[0])
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP requests across two instances = %d, want 1", hits.Load())
	}
}

func TestBinaryRedirectsValidated(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/to-private":
			http.Redirect(w, r, "https://127.0.0.1:1/evil.zip", http.StatusFound)
		case "/to-http":
			http.Redirect(w, r, "http://cdn.example.test/piper.zip", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "https://cdn.example.test/loop", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := newMappedTLSClient(t, srv)

	baseSpec := func(version, path string) BinarySpec {
		return BinarySpec{
			OS:      runtime.GOOS,
			Version: version,
			URL:     "https://cdn.example.test" + path,
			SHA256:  strings.Repeat("b", 64),
			Archive: "zip",
			Exe:     "piper.exe",
		}
	}

	t.Run("redirect to private ip rejected", func(t *testing.T) {
		_, err := prepareExternalBinary(context.Background(), client, t.TempDir(), baseSpec("redir-private", "/to-private"), true, false)
		if err == nil {
			t.Fatal("redirect to private IP must be rejected")
		}
		if !errors.Is(err, ErrBinaryUnavailable) {
			t.Fatalf("error must wrap ErrBinaryUnavailable: %v", err)
		}
		if !strings.Contains(err.Error(), "редирект") && !strings.Contains(err.Error(), "приватный IP") {
			t.Fatalf("unexpected error text: %v", err)
		}
	})

	t.Run("redirect to http rejected in production", func(t *testing.T) {
		_, err := prepareExternalBinary(context.Background(), client, t.TempDir(), baseSpec("redir-http", "/to-http"), true, false)
		if err == nil {
			t.Fatal("redirect to http must be rejected in production")
		}
		if !strings.Contains(err.Error(), "редирект") && !strings.Contains(err.Error(), "https") {
			t.Fatalf("unexpected error text: %v", err)
		}
	})

	t.Run("redirect limit enforced", func(t *testing.T) {
		before := hits.Load()
		_, err := prepareExternalBinary(context.Background(), client, t.TempDir(), baseSpec("redir-loop", "/loop"), true, true)
		if err == nil {
			t.Fatal("redirect loop must be rejected")
		}
		if !strings.Contains(err.Error(), "редирект") {
			t.Fatalf("unexpected error text: %v", err)
		}
		if hits.Load()-before < 2 {
			t.Fatalf("expected multiple redirect requests, got %d", hits.Load()-before)
		}
	})
}

func TestExtractBinaryArchiveSkipsUnsafeEntries(t *testing.T) {
	for _, kind := range []string{"zip", "tar.gz"} {
		t.Run(kind, func(t *testing.T) {
			entries := []testArchiveEntry{
				{Name: "../evil.txt", Body: []byte("evil")},
				{Name: "sub/../../evil2.txt", Body: []byte("evil2")},
				{Name: "sub/../evil3.txt", Body: []byte("evil3")},
				{Name: "link", Symlink: "/etc/passwd"},
				{Name: "piper.exe", Body: []byte("exe-bytes")},
				{Name: "espeak-ng-data/ru", Body: []byte("dict")},
			}
			var data []byte
			if kind == "zip" {
				data = buildZipBytes(t, entries)
			} else {
				data = buildTarGzBytes(t, entries)
			}
			archivePath := writeTempArchive(t, "archive."+kind, data)
			parent := t.TempDir()
			dstDir := filepath.Join(parent, "extract")
			if err := os.MkdirAll(dstDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := extractBinaryArchive(archivePath, kind, dstDir, binaryExtractLimits{MaxExtractedBytes: 1 << 20, MaxFiles: 100}); err != nil {
				t.Fatalf("extractBinaryArchive: %v", err)
			}
			if _, err := os.Stat(filepath.Join(parent, "evil.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("path traversal escaped archive root: %v", err)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(parent), "evil2.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("path traversal escaped temp root: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dstDir, "evil3.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("dot-dot segment must be skipped: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(dstDir, "link")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("symlink must be skipped: %v", err)
			}
			body, err := os.ReadFile(filepath.Join(dstDir, "piper.exe"))
			if err != nil || string(body) != "exe-bytes" {
				t.Fatalf("regular exe missing: body=%q err=%v", string(body), err)
			}
			if _, err := os.Stat(filepath.Join(dstDir, "espeak-ng-data", "ru")); err != nil {
				t.Fatalf("espeak data missing: %v", err)
			}
		})
	}
}

func TestBinaryArchiveLimits(t *testing.T) {
	archive := buildZipBytes(t, []testArchiveEntry{
		{Name: "piper.exe", Body: bytes.Repeat([]byte("x"), 128)},
		{Name: "espeak-ng-data/ru", Body: []byte("dict")},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	t.Run("archive size limit", func(t *testing.T) {
		dataDir := t.TempDir()
		spec := BinarySpec{
			OS:              runtime.GOOS,
			Version:         "max-archive",
			URL:             srv.URL + "/piper.zip",
			SHA256:          sha256HexBytes(archive),
			Archive:         "zip",
			Exe:             "piper.exe",
			MaxArchiveBytes: 10,
		}
		_, err := prepareExternalBinary(context.Background(), srv.Client(), dataDir, spec, true, true)
		if err == nil || !strings.Contains(err.Error(), "лимит") {
			t.Fatalf("expected archive size limit error, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(dataDir, "piper-bin", "external", externalBinaryKey(spec))); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("cache dir must not exist: %v", statErr)
		}
	})

	t.Run("extracted size limit", func(t *testing.T) {
		dataDir := t.TempDir()
		spec := BinarySpec{
			OS:                runtime.GOOS,
			Version:           "max-extracted",
			URL:               srv.URL + "/piper.zip",
			SHA256:            sha256HexBytes(archive),
			Archive:           "zip",
			Exe:               "piper.exe",
			MaxExtractedBytes: 16,
		}
		_, err := prepareExternalBinary(context.Background(), srv.Client(), dataDir, spec, true, true)
		if err == nil || !strings.Contains(err.Error(), "лимит") {
			t.Fatalf("expected extracted size limit error, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(dataDir, "piper-bin", "external", externalBinaryKey(spec))); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("cache dir must not exist: %v", statErr)
		}
	})

	t.Run("file count limit", func(t *testing.T) {
		for _, kind := range []string{"zip", "tar.gz"} {
			entries := []testArchiveEntry{
				{Name: "piper.exe", Body: []byte("exe")},
				{Name: "f1", Body: []byte("1")},
				{Name: "f2", Body: []byte("2")},
			}
			var data []byte
			if kind == "zip" {
				data = buildZipBytes(t, entries)
			} else {
				data = buildTarGzBytes(t, entries)
			}
			archivePath := writeTempArchive(t, "count."+kind, data)
			dstDir := filepath.Join(t.TempDir(), "extract")
			if err := os.MkdirAll(dstDir, 0o755); err != nil {
				t.Fatal(err)
			}
			err := extractBinaryArchive(archivePath, kind, dstDir, binaryExtractLimits{MaxExtractedBytes: 1 << 20, MaxFiles: 2})
			if err == nil || !strings.Contains(err.Error(), "файлов") {
				t.Fatalf("%s file count limit not enforced: %v", kind, err)
			}
		}
	})
}

func TestExternalBinaryMissingForGOOS(t *testing.T) {
	otherOS := "linux"
	if runtime.GOOS == "linux" {
		otherOS = "windows"
	}
	p, err := NewPiper(PiperOptions{
		DataDir: t.TempDir(),
		Voices: []VoiceSpec{{
			ID:         "ru-ext",
			Binary:     "external",
			ArchiveURL: "https://example.com/voice.tar.gz",
		}},
		DefaultVoice:  "ru-ext",
		AllowDownload: true,
		Binaries: []BinarySpec{{
			OS:      otherOS,
			Version: "1.9.0",
			URL:     "https://example.com/piper.zip",
			SHA256:  strings.Repeat("a", 64),
			Archive: "zip",
			Exe:     "piper.exe",
		}},
	})
	if err != nil {
		t.Fatalf("NewPiper: %v", err)
	}
	_, err = p.ensureVoice(context.Background(), "ru-ext")
	if !errors.Is(err, ErrVoiceUnavailable) || !errors.Is(err, ErrBinaryUnavailable) {
		t.Fatalf("ensureVoice error = %v, want ErrVoiceUnavailable+ErrBinaryUnavailable", err)
	}
	_, err = p.ensureBinary("ru-ext")
	if !errors.Is(err, ErrVoiceUnavailable) || !errors.Is(err, ErrBinaryUnavailable) {
		t.Fatalf("ensureBinary error = %v, want ErrVoiceUnavailable+ErrBinaryUnavailable", err)
	}
}

func TestEmbeddedVoiceDoesNotTouchExternalBinary(t *testing.T) {
	archive := buildTarGzBytes(t, []testArchiveEntry{
		{Name: "voice.onnx", Body: []byte("onnx-model")},
		{Name: "voice.onnx.json", Body: []byte(`{"espeak":{"voice":"ru"}}`)},
		{Name: "MODEL_CARD", Body: []byte("card")},
	})
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	p, err := NewPiper(PiperOptions{
		DataDir: dataDir,
		Voices: []VoiceSpec{{
			ID:         "ru-emb",
			Binary:     "embedded",
			ArchiveURL: srv.URL + "/voice.tar.gz",
			SHA256:     sha256HexBytes(archive),
		}},
		DefaultVoice:      "ru-emb",
		AllowDownload:     true,
		AllowPrivateHosts: true,
		Binaries: []BinarySpec{{
			OS:      runtime.GOOS,
			Version: "bad",
			URL:     "https://example.com/REPLACE_WITH_BINARY",
			SHA256:  strings.Repeat("c", 64),
			Archive: "zip",
			Exe:     "piper.exe",
		}},
	})
	if err != nil {
		t.Fatalf("NewPiper: %v", err)
	}
	voice, err := p.ensureVoice(context.Background(), "ru-emb")
	if err != nil {
		t.Fatalf("ensureVoice embedded: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("voice archive requests = %d, want 1", hits.Load())
	}
	if voice.config.ModelFn == "" || voice.config.ConfigFn == "" {
		t.Fatalf("voice config not configured: %+v", voice.config)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "piper-bin", "external")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("embedded voice must not touch external binary cache: %v", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.binaries) != 0 {
		t.Fatalf("embedded voice must not load external binary: %+v", p.binaries)
	}
}

func TestVoiceModelURLDownloadInstall(t *testing.T) {
	modelBytes := []byte("fake-onnx-model-bytes")
	configBytes := []byte(`{"espeak":{"voice":"ru"},"audio":{"sample_rate":22050}}`)
	var modelHits, configHits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/model.onnx":
			modelHits.Add(1)
			_, _ = w.Write(modelBytes)
		case "/voice.onnx.json":
			configHits.Add(1)
			_, _ = w.Write(configBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	spec := VoiceSpec{
		ID:           "ru-model",
		Language:     "ru",
		ModelURL:     srv.URL + "/model.onnx",
		ConfigURL:    srv.URL + "/voice.onnx.json",
		ModelSHA256:  sha256HexBytes(modelBytes),
		ConfigSHA256: sha256HexBytes(configBytes),
	}
	p, err := NewPiper(PiperOptions{
		DataDir:           dataDir,
		Voices:            []VoiceSpec{spec},
		DefaultVoice:      "ru-model",
		AllowDownload:     true,
		AllowPrivateHosts: true,
	})
	if err != nil {
		t.Fatalf("NewPiper: %v", err)
	}
	voice, err := p.ensureVoice(context.Background(), "ru-model")
	if err != nil {
		t.Fatalf("ensureVoice model_url: %v", err)
	}
	if modelHits.Load() != 1 || configHits.Load() != 1 {
		t.Fatalf("download hits model=%d config=%d, want 1/1", modelHits.Load(), configHits.Load())
	}
	voiceDir, err := voiceDirPath(dataDir, "ru-model")
	if err != nil {
		t.Fatalf("voiceDirPath: %v", err)
	}
	if voice.config.ModelFn != filepath.Join(voiceDir, "voice.onnx") {
		t.Fatalf("model fn = %q", voice.config.ModelFn)
	}
	if voice.config.ConfigFn != filepath.Join(voiceDir, "voice.onnx.json") {
		t.Fatalf("config fn = %q", voice.config.ConfigFn)
	}
	if got, err := os.ReadFile(voice.config.ModelFn); err != nil || !bytes.Equal(got, modelBytes) {
		t.Fatalf("model content mismatch: err=%v", err)
	}
	if got, err := os.ReadFile(voice.config.ConfigFn); err != nil || !bytes.Equal(got, configBytes) {
		t.Fatalf("config content mismatch: err=%v", err)
	}
	// Second call is served from cache without network.
	voice2, err := p.ensureVoice(context.Background(), "ru-model")
	if err != nil || voice2 != voice {
		t.Fatalf("cached ensureVoice = %v, %v; want same pointer", voice2, err)
	}
	if modelHits.Load() != 1 || configHits.Load() != 1 {
		t.Fatalf("cache hit triggered downloads: model=%d config=%d", modelHits.Load(), configHits.Load())
	}

	t.Run("model sha required", func(t *testing.T) {
		specNoSHA := spec
		specNoSHA.ID = "ru-model-nosha"
		specNoSHA.ModelSHA256 = ""
		before := modelHits.Load()
		p2, err := NewPiper(PiperOptions{
			DataDir:           t.TempDir(),
			Voices:            []VoiceSpec{specNoSHA},
			DefaultVoice:      specNoSHA.ID,
			AllowDownload:     true,
			AllowPrivateHosts: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = p2.ensureVoice(context.Background(), specNoSHA.ID)
		if !errors.Is(err, ErrVoiceUnavailable) || !strings.Contains(err.Error(), "SHA-256") {
			t.Fatalf("missing model SHA error = %v", err)
		}
		if modelHits.Load() != before {
			t.Fatal("model must not be downloaded when SHA-256 is missing")
		}
	})

	t.Run("model sha mismatch", func(t *testing.T) {
		specBad := spec
		specBad.ID = "ru-model-badsha"
		specBad.ModelSHA256 = strings.Repeat("0", 64)
		d2 := t.TempDir()
		p2, err := NewPiper(PiperOptions{
			DataDir:           d2,
			Voices:            []VoiceSpec{specBad},
			DefaultVoice:      specBad.ID,
			AllowDownload:     true,
			AllowPrivateHosts: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = p2.ensureVoice(context.Background(), specBad.ID)
		if !errors.Is(err, ErrVoiceUnavailable) || !strings.Contains(err.Error(), "SHA-256") {
			t.Fatalf("model SHA mismatch error = %v", err)
		}
		badDir, pathErr := voiceDirPath(d2, specBad.ID)
		if pathErr != nil {
			t.Fatal(pathErr)
		}
		if voiceDirReady(badDir) {
			t.Fatal("voice must not be installed on model SHA mismatch")
		}
	})

	t.Run("config sha mismatch", func(t *testing.T) {
		specBad := spec
		specBad.ID = "ru-model-badconfigsha"
		specBad.ConfigSHA256 = strings.Repeat("f", 64)
		d2 := t.TempDir()
		p2, err := NewPiper(PiperOptions{
			DataDir:           d2,
			Voices:            []VoiceSpec{specBad},
			DefaultVoice:      specBad.ID,
			AllowDownload:     true,
			AllowPrivateHosts: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = p2.ensureVoice(context.Background(), specBad.ID)
		if !errors.Is(err, ErrVoiceUnavailable) || !strings.Contains(err.Error(), "SHA-256") {
			t.Fatalf("config SHA mismatch error = %v", err)
		}
		badDir, pathErr := voiceDirPath(d2, specBad.ID)
		if pathErr != nil {
			t.Fatal(pathErr)
		}
		if voiceDirReady(badDir) {
			t.Fatal("voice must not be installed on config SHA mismatch")
		}
	})
}

func TestVoiceArchiveTarGzInstall(t *testing.T) {
	archive := buildTarGzBytes(t, []testArchiveEntry{
		{Name: "voice.onnx", Body: []byte("archive-onnx")},
		{Name: "voice.onnx.json", Body: []byte(`{"espeak":{"voice":"ru"}}`)},
	})
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	p, err := NewPiper(PiperOptions{
		DataDir: dataDir,
		Voices: []VoiceSpec{{
			ID:         "ru-archive",
			ArchiveURL: srv.URL + "/voice.tar.gz",
			SHA256:     sha256HexBytes(archive),
		}},
		DefaultVoice:      "ru-archive",
		AllowDownload:     true,
		AllowPrivateHosts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	voice, err := p.ensureVoice(context.Background(), "ru-archive")
	if err != nil {
		t.Fatalf("ensureVoice archive: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("archive hits = %d, want 1", hits.Load())
	}
	if voice.config.ModelFn == "" || voice.config.ConfigFn == "" {
		t.Fatalf("voice config empty: %+v", voice.config)
	}
	if _, err := p.ensureVoice(context.Background(), "ru-archive"); err != nil {
		t.Fatalf("cached ensureVoice: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("cached ensureVoice hit network: %d", hits.Load())
	}
}
