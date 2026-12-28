package tts

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	defaultMaxBinaryArchiveBytes   = 150 << 20
	defaultMaxBinaryExtractedBytes = 300 << 20
	maxBinaryArchiveFiles          = 5000
	maxBinaryRedirects             = 10
	binaryMarkerFile               = ".piper-binary.sha256"
)

// ErrBinaryUnavailable is returned when an external Piper binary is not
// configured/installed for the current OS and cannot be downloaded.
var ErrBinaryUnavailable = errors.New("бинарник Piper недоступен")

type binaryExtractLimits struct {
	MaxExtractedBytes int64
	MaxFiles          int
}

func normalizeBinaryKind(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "embedded":
		return "embedded", nil
	case "external":
		return "external", nil
	default:
		return "", fmt.Errorf("неизвестный тип бинарника Piper %q", raw)
	}
}

func selectBinarySpec(binaries []BinarySpec, goos string) (BinarySpec, bool) {
	target := strings.ToLower(strings.TrimSpace(goos))
	if target == "" {
		return BinarySpec{}, false
	}
	for _, spec := range binaries {
		if strings.ToLower(strings.TrimSpace(spec.OS)) == target {
			return spec, true
		}
	}
	return BinarySpec{}, false
}

func sanitizePathComponent(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		default:
			return '-'
		}
	}, raw)
	return strings.Trim(out, ".")
}

func externalBinaryKey(spec BinarySpec) string {
	osName := sanitizePathComponent(strings.ToLower(strings.TrimSpace(spec.OS)))
	if osName == "" {
		osName = runtime.GOOS
	}
	suffix := sanitizePathComponent(spec.Version)
	if suffix == "" {
		sum := strings.ToLower(strings.TrimSpace(spec.SHA256))
		if len(sum) > 12 {
			sum = sum[:12]
		}
		suffix = sanitizePathComponent(sum)
	}
	if suffix == "" {
		suffix = "unversioned"
	}
	return osName + "-" + suffix
}

func validateSHA256Hex(raw string) error {
	value := strings.TrimSpace(raw)
	if value == "" {
		return errors.New("не задан SHA-256")
	}
	if len(value) != 64 {
		return fmt.Errorf("некорректная длина SHA-256 (%d, ожидается 64 hex-символа)", len(value))
	}
	if _, err := hex.DecodeString(value); err != nil {
		return errors.New("SHA-256 должен быть hex-строкой")
	}
	return nil
}

func validateBinaryURL(raw string, allowPrivate bool) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("не задан URL бинарника Piper")
	}
	if strings.Contains(strings.ToUpper(raw), "REPLACE_WITH_") {
		return errors.New("URL бинарника Piper содержит заглушку REPLACE_WITH_")
	}
	parsed, err := url.Parse(raw)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return errors.New("некорректный URL бинарника Piper")
	}
	if parsed.Scheme != "https" && !(allowPrivate && parsed.Scheme == "http") {
		return errors.New("URL бинарника Piper должен использовать https")
	}
	if parsed.User != nil {
		return errors.New("URL бинарника Piper не должен содержать userinfo")
	}
	if allowPrivate {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return errors.New("некорректный хост в URL бинарника Piper")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return errors.New("приватный IP для бинарника Piper запрещён")
		}
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".") {
		return errors.New("локальный хост для бинарника Piper запрещён")
	}
	return nil
}

// binaryHTTPClient clones base so redirect validation never mutates the shared
// split-tunnel HTTP client used by the rest of the Hub.
func binaryHTTPClient(base *http.Client, allowPrivate bool) *http.Client {
	if base == nil {
		base = &http.Client{Timeout: 5 * time.Minute}
	}
	clone := *base
	prev := base.CheckRedirect
	clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxBinaryRedirects {
			return fmt.Errorf("бинарник Piper: слишком много редиректов (лимит %d)", maxBinaryRedirects)
		}
		if req == nil || req.URL == nil {
			return errors.New("бинарник Piper: некорректный редирект")
		}
		if err := validateBinaryURL(req.URL.String(), allowPrivate); err != nil {
			return fmt.Errorf("бинарник Piper: редирект отклонён: %w", err)
		}
		if prev != nil {
			return prev(req, via)
		}
		return nil
	}
	return &clone
}

func binaryExeRel(spec BinarySpec) string {
	if s := strings.TrimSpace(spec.Exe); s != "" {
		return s
	}
	return piperExe
}

func validateBinarySpec(spec BinarySpec) error {
	if strings.TrimSpace(spec.OS) == "" {
		return errors.New("не указана ОС бинарника Piper")
	}
	sum := strings.ToLower(strings.TrimSpace(spec.SHA256))
	if err := validateSHA256Hex(sum); err != nil {
		return fmt.Errorf("SHA-256 бинарника Piper: %w", err)
	}
	if _, err := safeRelativePath(binaryExeRel(spec)); err != nil {
		return fmt.Errorf("путь exe бинарника Piper: %w", err)
	}
	if raw := strings.TrimSpace(spec.EspeakData); raw != "" && !filepath.IsAbs(raw) {
		if _, err := safeRelativePath(raw); err != nil {
			return fmt.Errorf("путь espeak_data бинарника Piper: %w", err)
		}
	}
	switch strings.ToLower(strings.TrimSpace(spec.Archive)) {
	case "", "zip", "tar.gz", "tgz":
	default:
		return fmt.Errorf("неподдерживаемый формат архива бинарника Piper %q", spec.Archive)
	}
	return nil
}

// safeRelativePath accepts only clean relative archive paths without "..",
// drive letters, colons or leading slashes.
func safeRelativePath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("пустой путь")
	}
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("путь содержит NUL")
	}
	normalized := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", errors.New("абсолютный путь запрещён")
	}
	if len(normalized) >= 2 && normalized[1] == ':' {
		return "", errors.New("буква диска запрещена")
	}
	if strings.Contains(normalized, ":") {
		return "", errors.New("двоеточие в пути запрещено")
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", errors.New("переход по .. запрещён")
		}
	}
	cleaned := path.Clean(normalized)
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", errors.New("некорректный относительный путь")
	}
	return cleaned, nil
}

func pathInside(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "" || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	if strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func binaryPathsForDir(dir string, spec BinarySpec) (exe, espeak string, err error) {
	exeRel, err := safeRelativePath(binaryExeRel(spec))
	if err != nil {
		return "", "", fmt.Errorf("путь exe бинарника Piper: %w", err)
	}
	exe = filepath.Join(dir, filepath.FromSlash(exeRel))
	if !pathInside(dir, exe) {
		return "", "", errors.New("exe бинарника Piper выходит за каталог установки")
	}
	if raw := strings.TrimSpace(spec.EspeakData); raw != "" {
		if filepath.IsAbs(raw) {
			espeak = filepath.Clean(raw)
		} else {
			rel, relErr := safeRelativePath(raw)
			if relErr != nil {
				return "", "", fmt.Errorf("путь espeak_data бинарника Piper: %w", relErr)
			}
			espeak = filepath.Join(dir, filepath.FromSlash(rel))
			if !pathInside(dir, espeak) {
				return "", "", errors.New("espeak_data бинарника Piper выходит за каталог установки")
			}
		}
	}
	return exe, espeak, nil
}

func cachedExternalBinary(dir string, spec BinarySpec) (*piperBinary, bool) {
	marker, err := os.ReadFile(filepath.Join(dir, binaryMarkerFile))
	if err != nil {
		return nil, false
	}
	want := strings.ToLower(strings.TrimSpace(spec.SHA256))
	if !strings.EqualFold(strings.TrimSpace(string(marker)), want) {
		return nil, false
	}
	exe, espeak, err := binaryPathsForDir(dir, spec)
	if err != nil {
		return nil, false
	}
	st, err := os.Stat(exe)
	if err != nil || st.IsDir() {
		return nil, false
	}
	return &piperBinary{exe: exe, dir: dir, espeakDir: espeak}, true
}

// prepareExternalBinary returns a cached external binary or downloads and
// installs it into DataDir/piper-bin/external/<os>-<version|sha12>/.
// Concurrent callers across Piper instances sharing DataDir are serialized by
// a package-level per-directory lock.
func prepareExternalBinary(ctx context.Context, client *http.Client, dataDir string, spec BinarySpec, allowDownload, allowPrivate bool) (*piperBinary, error) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		return nil, fmt.Errorf("%w: Piper TTS поддерживается только на Windows и Linux", ErrBinaryUnavailable)
	}
	absDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("%w: каталог данных: %v", ErrBinaryUnavailable, err)
	}
	if err := validateBinarySpec(spec); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBinaryUnavailable, err)
	}
	cacheDir := filepath.Join(absDir, "piper-bin", "external", externalBinaryKey(spec))
	unlock := lockDir(cacheDir)
	defer unlock()
	if bin, ok := cachedExternalBinary(cacheDir, spec); ok {
		return bin, nil
	}
	if !allowDownload {
		return nil, fmt.Errorf("%w: бинарник Piper для %s (%s) не установлен, автозагрузка отключена", ErrBinaryUnavailable, runtime.GOOS, spec.Version)
	}
	bin, err := installBinaryArchive(ctx, client, spec, cacheDir, allowPrivate)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBinaryUnavailable, err)
	}
	return bin, nil
}

// installBinaryArchive downloads spec.URL over validated HTTPS (redirects are
// re-validated), checks SHA-256 before extraction, safely unpacks zip/tar.gz
// into a temporary directory, verifies the exe and atomically swaps the cache
// directory. Callers sharing the cache directory must serialize via lockDir.
func installBinaryArchive(ctx context.Context, client *http.Client, spec BinarySpec, dir string, allowPrivate bool) (*piperBinary, error) {
	dir = filepath.Clean(dir)
	if !filepath.IsAbs(dir) {
		return nil, errors.New("бинарник Piper: каталог установки должен быть абсолютным")
	}
	if err := validateBinarySpec(spec); err != nil {
		return nil, err
	}
	if err := validateBinaryURL(spec.URL, allowPrivate); err != nil {
		return nil, err
	}
	limit := spec.MaxArchiveBytes
	if limit <= 0 {
		limit = defaultMaxBinaryArchiveBytes
	}
	maxExtracted := spec.MaxExtractedBytes
	if maxExtracted <= 0 {
		maxExtracted = defaultMaxBinaryExtractedBytes
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, strings.TrimSpace(spec.URL), nil)
	if err != nil {
		return nil, fmt.Errorf("запрос бинарника Piper: %w", err)
	}
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := binaryHTTPClient(client, allowPrivate).Do(req)
	if err != nil {
		return nil, fmt.Errorf("загрузка бинарника Piper: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("загрузка бинарника Piper: HTTP %d", resp.StatusCode)
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, fmt.Errorf("каталог бинарника Piper: %w", err)
	}
	tmpRoot, err := os.MkdirTemp(parent, ".piper-bin-tmp-")
	if err != nil {
		return nil, fmt.Errorf("каталог бинарника Piper: %w", err)
	}
	defer os.RemoveAll(tmpRoot)
	archivePath := filepath.Join(tmpRoot, "archive.bin")
	f, err := os.Create(archivePath)
	if err != nil {
		return nil, fmt.Errorf("файл бинарника Piper: %w", err)
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, limit+1))
	closeErr := f.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("загрузка бинарника Piper: %w", copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("загрузка бинарника Piper: %w", closeErr)
	}
	if written > limit {
		return nil, fmt.Errorf("архив бинарника Piper больше лимита %d байт", limit)
	}
	if written == 0 {
		return nil, errors.New("получен пустой архив бинарника Piper")
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	want := strings.ToLower(strings.TrimSpace(spec.SHA256))
	if got != want {
		return nil, fmt.Errorf("SHA-256 архива бинарника Piper не совпадает (ожидалось %s, получено %s)", want, got)
	}
	kind, err := normalizeArchiveKind(spec.Archive, spec.URL, archivePath)
	if err != nil {
		return nil, err
	}
	extractDir := filepath.Join(tmpRoot, "extract")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return nil, fmt.Errorf("распаковка бинарника Piper: %w", err)
	}
	if err := extractBinaryArchive(archivePath, kind, extractDir, binaryExtractLimits{
		MaxExtractedBytes: maxExtracted,
		MaxFiles:          maxBinaryArchiveFiles,
	}); err != nil {
		return nil, err
	}
	exeRel, err := safeRelativePath(binaryExeRel(spec))
	if err != nil {
		return nil, fmt.Errorf("путь exe бинарника Piper: %w", err)
	}
	exeFn := filepath.Join(extractDir, filepath.FromSlash(exeRel))
	if !pathInside(extractDir, exeFn) {
		return nil, errors.New("exe бинарника Piper выходит за каталог распаковки")
	}
	st, err := os.Stat(exeFn)
	if err != nil || st.IsDir() {
		return nil, fmt.Errorf("в архиве бинарника Piper нет exe %q", exeRel)
	}
	_ = os.Chmod(exeFn, 0o755)
	if _, _, err := binaryPathsForDir(extractDir, spec); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(extractDir, binaryMarkerFile), []byte(want+"\n"), 0o644); err != nil {
		return nil, fmt.Errorf("маркер бинарника Piper: %w", err)
	}
	if err := replaceDirAtomic(extractDir, dir); err != nil {
		return nil, fmt.Errorf("установка бинарника Piper: %w", err)
	}
	finalExe, finalEspeak, err := binaryPathsForDir(dir, spec)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(finalExe, 0o755)
	return &piperBinary{exe: finalExe, dir: dir, espeakDir: finalEspeak}, nil
}

func replaceDirAtomic(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	bak := fmt.Sprintf("%s.%d.bak", dst, time.Now().UnixNano())
	renamedOld := false
	if err := os.Rename(dst, bak); err == nil {
		renamedOld = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		if renamedOld {
			_ = os.Rename(bak, dst)
		}
		return err
	}
	if renamedOld {
		_ = os.RemoveAll(bak)
	}
	return nil
}

func normalizeArchiveKind(raw, rawURL, archivePath string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "zip":
		return "zip", nil
	case "tar.gz", "tgz", "tar-gz":
		return "tar.gz", nil
	case "":
	default:
		return "", fmt.Errorf("неподдерживаемый формат архива бинарника Piper %q", raw)
	}
	if rawURL != "" {
		if parsed, err := url.Parse(rawURL); err == nil {
			p := strings.ToLower(parsed.Path)
			if strings.HasSuffix(p, ".zip") {
				return "zip", nil
			}
			if strings.HasSuffix(p, ".tar.gz") || strings.HasSuffix(p, ".tgz") {
				return "tar.gz", nil
			}
		}
	}
	if archivePath != "" {
		f, err := os.Open(archivePath)
		if err == nil {
			defer f.Close()
			buf := make([]byte, 4)
			n, _ := io.ReadFull(f, buf)
			if n >= 2 && buf[0] == 'P' && buf[1] == 'K' {
				return "zip", nil
			}
			if n >= 2 && buf[0] == 0x1f && buf[1] == 0x8b {
				return "tar.gz", nil
			}
		}
	}
	return "", errors.New("не удалось определить формат архива бинарника Piper")
}

func extractBinaryArchive(archivePath, archiveKind, dstDir string, limits binaryExtractLimits) error {
	kind, err := normalizeArchiveKind(archiveKind, "", archivePath)
	if err != nil {
		return err
	}
	maxExtracted := limits.MaxExtractedBytes
	if maxExtracted <= 0 {
		maxExtracted = defaultMaxBinaryExtractedBytes
	}
	maxFiles := limits.MaxFiles
	if maxFiles <= 0 {
		maxFiles = maxBinaryArchiveFiles
	}
	switch kind {
	case "zip":
		return extractBinaryZip(archivePath, dstDir, maxExtracted, maxFiles)
	case "tar.gz":
		return extractBinaryTarGz(archivePath, dstDir, maxExtracted, maxFiles)
	default:
		return fmt.Errorf("неподдерживаемый формат архива бинарника Piper %q", kind)
	}
}

func extractBinaryZip(archivePath, dstDir string, maxExtracted int64, maxFiles int) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("архив бинарника Piper не zip: %w", err)
	}
	defer zr.Close()
	var (
		total int64
		files int
	)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 || mode&os.ModeDevice != 0 || mode&os.ModeNamedPipe != 0 || mode&os.ModeSocket != 0 {
			continue
		}
		rel, relErr := safeRelativePath(f.Name)
		if relErr != nil {
			continue
		}
		target := filepath.Join(dstDir, filepath.FromSlash(rel))
		if !pathInside(dstDir, target) {
			continue
		}
		files++
		if files > maxFiles {
			return fmt.Errorf("архив бинарника Piper содержит больше %d файлов", maxFiles)
		}
		rc, openErr := f.Open()
		if openErr != nil {
			return fmt.Errorf("распаковка бинарника Piper: %w", openErr)
		}
		n, copyErr := writeExtractedFile(target, rc, maxExtracted-total)
		closeErr := rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return fmt.Errorf("распаковка бинарника Piper: %w", closeErr)
		}
		total += n
		if total > maxExtracted {
			return fmt.Errorf("распакованный бинарник Piper превышает лимит %d байт", maxExtracted)
		}
	}
	return nil
}

func extractBinaryTarGz(archivePath, dstDir string, maxExtracted int64, maxFiles int) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("архив бинарника Piper: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("архив бинарника Piper не gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var (
		total int64
		files int
	)
	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return fmt.Errorf("архив бинарника Piper: %w", nextErr)
		}
		switch hdr.Typeflag {
		case tar.TypeReg, tar.TypeRegA:
		default:
			// Skip dirs, symlinks, hardlinks and device nodes.
			continue
		}
		rel, relErr := safeRelativePath(hdr.Name)
		if relErr != nil {
			continue
		}
		target := filepath.Join(dstDir, filepath.FromSlash(rel))
		if !pathInside(dstDir, target) {
			continue
		}
		files++
		if files > maxFiles {
			return fmt.Errorf("архив бинарника Piper содержит больше %d файлов", maxFiles)
		}
		n, copyErr := writeExtractedFile(target, tr, maxExtracted-total)
		if copyErr != nil {
			return copyErr
		}
		total += n
		if total > maxExtracted {
			return fmt.Errorf("распакованный бинарник Piper превышает лимит %d байт", maxExtracted)
		}
	}
	return nil
}

func writeExtractedFile(target string, src io.Reader, remaining int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return 0, fmt.Errorf("распаковка бинарника Piper: %w", err)
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, fmt.Errorf("распаковка бинарника Piper: %w", err)
	}
	limit := remaining
	if limit < 0 {
		limit = 0
	}
	written, copyErr := io.Copy(out, io.LimitReader(src, limit+1))
	closeErr := out.Close()
	if copyErr != nil {
		return written, fmt.Errorf("распаковка бинарника Piper: %w", copyErr)
	}
	if closeErr != nil {
		return written, fmt.Errorf("распаковка бинарника Piper: %w", closeErr)
	}
	if written > remaining {
		return written, errors.New("распакованный бинарник Piper превышает лимит")
	}
	return written, nil
}
