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
)

func voiceDirPath(baseDir, voiceID string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		default:
			return '-'
		}
	}, voiceID)
	return filepath.Join(baseDir, "voices", safe)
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
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, spec.ArchiveURL, nil)
	if err != nil {
		return fmt.Errorf("запрос голоса: %w", err)
	}
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := client.Do(req)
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
	if want := strings.ToLower(strings.TrimSpace(spec.SHA256)); want != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if got != want {
			return fmt.Errorf("SHA-256 архива голоса не совпадает (ожидалось %s, получено %s)", want, got)
		}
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
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return errors.New("некорректный URL архива голоса")
	}
	if allowPrivate {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".") {
		return errors.New("локальный хост для голоса запрещён")
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast()) {
		return errors.New("приватный IP для голоса запрещён")
	}
	return nil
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
		"--espeak_data", relPath(bin.dir, bin.espeakDir),
		"--output_file", outPath,
		"--length_scale", fmt.Sprintf("%.3f", lengthScale),
	}
	cmd := exec.CommandContext(runCtx, bin.exe, args...)
	cmd.Dir = bin.dir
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
