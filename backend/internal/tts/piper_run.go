package tts

import (
	"archive/tar"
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
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultMaxVoiceArchive = 160 << 20
	maxExtractedVoiceBytes = 180 << 20
	maxVoiceModelBytes     = 150 << 20
	maxVoiceConfigBytes    = 2 << 20
)

func validVoiceID(voiceID string) bool {
	if voiceID == "" || len(voiceID) > 64 {
		return false
	}
	for i := 0; i < len(voiceID); i++ {
		c := voiceID[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !alnum {
				return false
			}
			continue
		}
		if !alnum && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

func voiceDirPath(baseDir, voiceID string) (string, error) {
	if !validVoiceID(voiceID) {
		return "", fmt.Errorf("некорректный id голоса %q", voiceID)
	}
	root := filepath.Join(baseDir, "voices")
	dir := filepath.Join(root, voiceID)
	if !pathInside(root, dir) {
		return "", fmt.Errorf("некорректный путь голоса %q", voiceID)
	}
	return dir, nil
}

func voiceDirReady(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	_, errOnnx := findFn(dir, "voice.onnx", "*.onnx")
	_, errJSON := findFn(dir, "voice.json", "*.onnx.json")
	return errOnnx == nil && errJSON == nil
}

func downloadAndExtractVoice(ctx context.Context, client *http.Client, spec VoiceSpec, voiceDir string, allowPrivate bool) error {
	if err := validateVoiceURL(spec.ArchiveURL, allowPrivate); err != nil {
		return err
	}
	wantSHA := strings.ToLower(strings.TrimSpace(spec.SHA256))
	if err := validateSHA256Hex(wantSHA); err != nil {
		return fmt.Errorf("SHA-256 архива голоса: %w", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, spec.ArchiveURL, nil)
	if err != nil {
		return fmt.Errorf("запрос голоса: %w", err)
	}
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := voiceHTTPClient(client, allowPrivate).Do(req)
	if err != nil {
		return fmt.Errorf("загрузка голоса: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("загрузка голоса: HTTP %d", resp.StatusCode)
	}
	limit := spec.MaxArchiveBytes
	if limit <= 0 {
		limit = defaultMaxVoiceArchive
	}
	tmpDir := filepath.Join(filepath.Dir(voiceDir), ".voice-tmp-"+fmt.Sprintf("%d", time.Now().UnixNano()))
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return fmt.Errorf("каталог голоса: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	archivePath := filepath.Join(tmpDir, "voice.tar.gz")
	f, err := os.Create(archivePath)
	if err != nil {
		return fmt.Errorf("файл голоса: %w", err)
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, limit+1))
	closeErr := f.Close()
	if copyErr != nil {
		return fmt.Errorf("загрузка голоса: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("загрузка голоса: %w", closeErr)
	}
	if written > limit {
		return fmt.Errorf("архив голоса больше лимита %d байт", limit)
	}
	if got := hex.EncodeToString(hasher.Sum(nil)); got != wantSHA {
		return fmt.Errorf("SHA-256 архива голоса не совпадает (ожидалось %s, получено %s)", wantSHA, got)
	}
	extractDir := filepath.Join(tmpDir, "voice")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return fmt.Errorf("каталог голоса: %w", err)
	}
	if err := extractVoiceArchive(archivePath, extractDir); err != nil {
		return err
	}
	if !voiceDirReady(extractDir) {
		return errors.New("в архиве голоса нет файлов *.onnx и *.onnx.json")
	}
	if err := os.MkdirAll(filepath.Dir(voiceDir), 0o755); err != nil {
		return fmt.Errorf("каталог голоса: %w", err)
	}
	_ = os.RemoveAll(voiceDir)
	if err := os.Rename(extractDir, voiceDir); err != nil {
		return fmt.Errorf("установка голоса: %w", err)
	}
	return nil
}

// downloadVoiceModelFiles downloads voice.onnx + voice.onnx.json from
// model_url/config_url, verifies SHA-256 (model required, config when set) and
// atomically installs them into voiceDir.
func downloadVoiceModelFiles(ctx context.Context, client *http.Client, spec VoiceSpec, voiceDir string, allowPrivate bool) error {
	modelURL := strings.TrimSpace(spec.ModelURL)
	configURL := strings.TrimSpace(spec.ConfigURL)
	if modelURL == "" || configURL == "" {
		return errors.New("для голоса не заданы model_url и config_url")
	}
	if err := validateVoiceURL(modelURL, allowPrivate); err != nil {
		return fmt.Errorf("URL модели голоса: %w", err)
	}
	if err := validateVoiceURL(configURL, allowPrivate); err != nil {
		return fmt.Errorf("URL конфигурации голоса: %w", err)
	}
	modelSum := strings.ToLower(strings.TrimSpace(spec.ModelSHA256))
	if modelSum == "" {
		return errors.New("не задан SHA-256 модели голоса (model_sha256)")
	}
	if err := validateSHA256Hex(modelSum); err != nil {
		return fmt.Errorf("SHA-256 модели голоса: %w", err)
	}
	configSum := strings.ToLower(strings.TrimSpace(spec.ConfigSHA256))
	if err := validateSHA256Hex(configSum); err != nil {
		return fmt.Errorf("SHA-256 конфигурации голоса: %w", err)
	}
	parent := filepath.Dir(voiceDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("каталог голоса: %w", err)
	}
	tmpDir := filepath.Join(parent, fmt.Sprintf(".voice-tmp-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return fmt.Errorf("каталог голоса: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	if err := downloadVoiceFile(ctx, client, modelURL, filepath.Join(tmpDir, "voice.onnx"), maxVoiceModelBytes, modelSum, allowPrivate); err != nil {
		return fmt.Errorf("загрузка модели голоса: %w", err)
	}
	if err := downloadVoiceFile(ctx, client, configURL, filepath.Join(tmpDir, "voice.onnx.json"), maxVoiceConfigBytes, configSum, allowPrivate); err != nil {
		return fmt.Errorf("загрузка конфигурации голоса: %w", err)
	}
	if err := replaceDirAtomic(tmpDir, voiceDir); err != nil {
		return fmt.Errorf("установка голоса: %w", err)
	}
	return nil
}

func downloadVoiceFile(ctx context.Context, client *http.Client, rawURL, dstPath string, maxBytes int64, wantSHA string, allowPrivate bool) error {
	if err := validateVoiceURL(rawURL, allowPrivate); err != nil {
		return err
	}
	want := strings.ToLower(strings.TrimSpace(wantSHA))
	if err := validateSHA256Hex(want); err != nil {
		return fmt.Errorf("SHA-256 файла голоса: %w", err)
	}
	if maxBytes <= 0 {
		return errors.New("не задан лимит размера файла голоса")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("запрос файла голоса: %w", err)
	}
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := voiceHTTPClient(client, allowPrivate).Do(req)
	if err != nil {
		return fmt.Errorf("загрузка файла голоса: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("загрузка файла голоса: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dstPath)
	if err != nil {
		return fmt.Errorf("файл голоса: %w", err)
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, maxBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		return fmt.Errorf("загрузка файла голоса: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("загрузка файла голоса: %w", closeErr)
	}
	if written == 0 {
		return errors.New("получен пустой файл голоса")
	}
	if written > maxBytes {
		return fmt.Errorf("файл голоса больше лимита %d байт", maxBytes)
	}
	if got := hex.EncodeToString(hasher.Sum(nil)); got != want {
		return fmt.Errorf("SHA-256 файла голоса не совпадает (ожидалось %s, получено %s)", want, got)
	}
	return nil
}

func extractVoiceArchive(archivePath, dstDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("архив голоса: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("архив голоса не gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	written := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("архив голоса: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := filepath.Base(hdr.Name)
		allowed := name == "MODEL_CARD" || strings.HasSuffix(name, ".onnx") || strings.HasSuffix(name, ".onnx.json")
		if !allowed {
			continue
		}
		if strings.Contains(name, "..") {
			continue
		}
		target := filepath.Join(dstDir, name)
		out, err := os.Create(target)
		if err != nil {
			return fmt.Errorf("распаковка голоса: %w", err)
		}
		n, copyErr := io.Copy(out, io.LimitReader(tr, maxExtractedVoiceBytes-total+1))
		closeErr := out.Close()
		if copyErr != nil {
			return fmt.Errorf("распаковка голоса: %w", copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("распаковка голоса: %w", closeErr)
		}
		total += n
		if total > maxExtractedVoiceBytes {
			return errors.New("распакованный голос превышает лимит")
		}
		written++
	}
	if written == 0 {
		return errors.New("архив голоса пуст")
	}
	return nil
}

func validateVoiceURL(raw string, allowPrivate bool) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("не задан URL голоса")
	}
	parsed, err := url.Parse(raw)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return errors.New("некорректный URL архива голоса")
	}
	if parsed.Scheme != "https" && !(allowPrivate && parsed.Scheme == "http") {
		return errors.New("URL голоса должен использовать https")
	}
	if parsed.User != nil {
		return errors.New("URL голоса не должен содержать userinfo")
	}
	if allowPrivate {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return errors.New("некорректный хост в URL голоса")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return errors.New("приватный IP для голоса запрещён")
		}
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".") {
		return errors.New("локальный хост для голоса запрещён")
	}
	return nil
}

// voiceHTTPClient validates every redirect target against the same URL policy
// as the initial voice download.
func voiceHTTPClient(base *http.Client, allowPrivate bool) *http.Client {
	if base == nil {
		base = &http.Client{Timeout: 5 * time.Minute}
	}
	clone := *base
	prev := base.CheckRedirect
	clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxBinaryRedirects {
			return fmt.Errorf("голос: слишком много редиректов (предел %d)", maxBinaryRedirects)
		}
		if req == nil || req.URL == nil {
			return errors.New("голос: некорректный редирект")
		}
		if err := validateVoiceURL(req.URL.String(), allowPrivate); err != nil {
			return fmt.Errorf("голос: редирект отклонён: %w", err)
		}
		if prev != nil {
			return prev(req, via)
		}
		return nil
	}
	return &clone
}

func synthesizePiper(ctx context.Context, bin *piperBinary, voice *loadedVoice, text string, lengthScale float64, timeout time.Duration) ([]byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tmpDir, err := os.MkdirTemp("", "omni-piper-")
	if err != nil {
		return nil, fmt.Errorf("Piper: временный каталог: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	outPath := filepath.Join(tmpDir, "tts.wav")
	args := []string{
		"--model", relPath(bin.dir, voice.config.ModelFn),
		"--config", relPath(bin.dir, voice.config.ConfigFn),
	}
	if espeak := strings.TrimSpace(bin.espeakDir); espeak != "" {
		espeakArg := relPath(bin.dir, espeak)
		if filepath.IsAbs(espeak) {
			if rel, err := filepath.Rel(bin.dir, espeak); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				espeakArg = rel
			} else {
				espeakArg = espeak
			}
		}
		args = append(args, "--espeak_data", espeakArg)
	}
	args = append(args,
		"--output_file", outPath,
		"--length_scale", fmt.Sprintf("%.3f", lengthScale),
	)
	cmd := exec.CommandContext(runCtx, bin.exe, args...)
	cmd.Dir = bin.dir
	cmd.SysProcAttr = sysProcAttr
	applyPiperPlatformEnv(cmd, bin.dir)
	cmd.Stdin = strings.NewReader(text + "\n")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return nil, errors.New("Piper: синтез превысил таймаут")
		}
		if errors.Is(runCtx.Err(), context.Canceled) {
			return nil, fmt.Errorf("Piper: синтез отменён: %w", runCtx.Err())
		}
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 400 {
			msg = msg[:400]
		}
		return nil, fmt.Errorf("Piper: ошибка синтеза: %v: %s", err, msg)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("Piper: чтение WAV: %w", err)
	}
	if len(data) < 12 || string(data[:4]) != "RIFF" {
		return nil, errors.New("Piper: получен некорректный WAV")
	}
	return data, nil
}

// relPath is copied/adapted from github.com/amitybell/piper (MIT).
func relPath(rootDir, fn string) string {
	rel, err := filepath.Rel(rootDir, fn)
	if err != nil {
		return fn
	}
	return rel
}
