package tts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestLivePiperSynthesis is opt-in: set OMNICINEMA_LIVE_TTS=1 and
// OMNICINEMA_LIVE_TTS_VOICE_DIR to an extracted Piper voice directory
// (onnx + onnx.json). It verifies the embedded Piper binary end-to-end.
func TestLivePiperSynthesis(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_TTS") != "1" {
		t.Skip("live Piper test disabled (set OMNICINEMA_LIVE_TTS=1)")
	}
	voiceSrc := os.Getenv("OMNICINEMA_LIVE_TTS_VOICE_DIR")
	if voiceSrc == "" {
		t.Skip("OMNICINEMA_LIVE_TTS_VOICE_DIR not set")
	}
	dataDir := t.TempDir()
	voiceDir, err := voiceDirPath(dataDir, "ru-live")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(voiceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(voiceSrc)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if filepath.Ext(name) == ".onnx" || filepath.Ext(name) == ".json" || filepath.Ext(name) == ".onnx" {
			src, err := os.ReadFile(filepath.Join(voiceSrc, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(voiceDir, name), src, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	piper, err := NewPiper(PiperOptions{
		DataDir:      dataDir,
		Voices:       []VoiceSpec{{ID: "ru-live"}},
		DefaultVoice: "ru-live",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	wav, err := piper.Synthesize(ctx, "Привет! Это проверка русского голоса для OmniCinema.", SynthOptions{Voice: "ru-live"})
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	pcm, err := ParseWAV(wav)
	if err != nil {
		t.Fatalf("ParseWAV: %v", err)
	}
	if pcm.SampleRate < 8000 || pcm.Duration() < 0.5 {
		t.Fatalf("suspicious audio: rate=%d duration=%.2f", pcm.SampleRate, pcm.Duration())
	}
	// Faster length_scale must produce shorter audio.
	fast, err := piper.Synthesize(ctx, "Привет! Это проверка русского голоса для OmniCinema.", SynthOptions{Voice: "ru-live", LengthScale: 0.7})
	if err != nil {
		t.Fatalf("fast Synthesize: %v", err)
	}
	fastPCM, err := ParseWAV(fast)
	if err != nil {
		t.Fatal(err)
	}
	if fastPCM.Duration() >= pcm.Duration() {
		t.Fatalf("length_scale should shorten audio: normal=%.2f fast=%.2f", pcm.Duration(), fastPCM.Duration())
	}
	t.Logf("normal=%.2fs fast=%.2fs rate=%d", pcm.Duration(), fastPCM.Duration(), pcm.SampleRate)
}

// TestLivePiperExternalSynthesis is opt-in: set OMNICINEMA_LIVE_TTS=1,
// OMNICINEMA_LIVE_TTS_EXTERNAL_BINARY_DIR to a directory with external Piper
// 1.9+ exe (+ espeak-ng-data/libs) and OMNICINEMA_LIVE_TTS_EXTERNAL_VOICE_DIR
// to an extracted voice directory. It copies both into a temp DataDir cache
// and verifies Synthesize + length_scale shortening without network.
func TestLivePiperExternalSynthesis(t *testing.T) {
	if os.Getenv("OMNICINEMA_LIVE_TTS") != "1" {
		t.Skip("live Piper test disabled (set OMNICINEMA_LIVE_TTS=1)")
	}
	binSrc := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_TTS_EXTERNAL_BINARY_DIR"))
	voiceSrc := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_TTS_EXTERNAL_VOICE_DIR"))
	if binSrc == "" || voiceSrc == "" {
		t.Skip("OMNICINEMA_LIVE_TTS_EXTERNAL_BINARY_DIR/OMNICINEMA_LIVE_TTS_EXTERNAL_VOICE_DIR not set")
	}
	exeRel, err := findLivePiperExe(binSrc)
	if err != nil {
		t.Fatalf("external binary dir: %v", err)
	}
	exeData, err := os.ReadFile(filepath.Join(binSrc, filepath.FromSlash(exeRel)))
	if err != nil {
		t.Fatalf("read external exe: %v", err)
	}
	sum := sha256.Sum256(exeData)
	hash := hex.EncodeToString(sum[:])
	espeakRel, _ := findLiveDir(binSrc, "espeak-ng-data")
	spec := BinarySpec{
		OS:         runtime.GOOS,
		Version:    "live",
		SHA256:     hash,
		Exe:        exeRel,
		EspeakData: espeakRel,
	}
	dataDir := t.TempDir()
	cacheDir := filepath.Join(dataDir, "piper-bin", "external", externalBinaryKey(spec))
	if err := copyLiveDir(binSrc, cacheDir); err != nil {
		t.Fatalf("copy external binary dir: %v", err)
	}
	copiedExe := filepath.Join(cacheDir, filepath.FromSlash(exeRel))
	_ = os.Chmod(copiedExe, 0o755)
	if err := os.WriteFile(filepath.Join(cacheDir, binaryMarkerFile), []byte(hash+"\n"), 0o644); err != nil {
		t.Fatalf("write binary marker: %v", err)
	}
	voiceID := "ru-live-ext"
	voiceDir, err := voiceDirPath(dataDir, voiceID)
	if err != nil {
		t.Fatal(err)
	}
	if err := copyLiveVoice(voiceSrc, voiceDir); err != nil {
		t.Fatalf("copy external voice dir: %v", err)
	}
	piper, err := NewPiper(PiperOptions{
		DataDir:       dataDir,
		Voices:        []VoiceSpec{{ID: voiceID, Binary: "external"}},
		DefaultVoice:  voiceID,
		Binaries:      []BinarySpec{spec},
		AllowDownload: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	text := "Привет! Это проверка внешнего голоса Piper для OmniCinema."
	wav, err := piper.Synthesize(ctx, text, SynthOptions{Voice: voiceID})
	if err != nil {
		t.Fatalf("Synthesize external: %v", err)
	}
	pcm, err := ParseWAV(wav)
	if err != nil {
		t.Fatalf("ParseWAV: %v", err)
	}
	if pcm.SampleRate < 8000 || pcm.Duration() < 0.5 {
		t.Fatalf("suspicious audio: rate=%d duration=%.2f", pcm.SampleRate, pcm.Duration())
	}
	fast, err := piper.Synthesize(ctx, text, SynthOptions{Voice: voiceID, LengthScale: 0.7})
	if err != nil {
		t.Fatalf("fast Synthesize external: %v", err)
	}
	fastPCM, err := ParseWAV(fast)
	if err != nil {
		t.Fatal(err)
	}
	if fastPCM.Duration() >= pcm.Duration() {
		t.Fatalf("length_scale should shorten audio: normal=%.2f fast=%.2f", pcm.Duration(), fastPCM.Duration())
	}
	t.Logf("external normal=%.2fs fast=%.2fs rate=%d exe=%s", pcm.Duration(), fastPCM.Duration(), pcm.SampleRate, exeRel)
}

func findLivePiperExe(root string) (string, error) {
	preferred := []string{"piper.exe", "piper_exe.exe", "piper", "piper_exe"}
	found := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		name := strings.ToLower(d.Name())
		if _, exists := found[name]; exists {
			return nil
		}
		for _, want := range preferred {
			if name == want {
				rel, relErr := filepath.Rel(root, p)
				if relErr == nil {
					found[name] = filepath.ToSlash(rel)
				}
				break
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	for _, want := range preferred {
		if rel, ok := found[want]; ok {
			return rel, nil
		}
	}
	return "", fmt.Errorf("exe piper не найден в %s (ожидались %v)", root, preferred)
}

func findLiveDir(root, name string) (string, bool) {
	if st, err := os.Stat(filepath.Join(root, name)); err == nil && st.IsDir() {
		return name, true
	}
	relPath := ""
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() || p == root {
			return nil
		}
		if strings.EqualFold(d.Name(), name) {
			rel, relErr := filepath.Rel(root, p)
			if relErr == nil {
				relPath = filepath.ToSlash(rel)
				return fs.SkipAll
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return "", false
	}
	if relPath == "" {
		return "", false
	}
	return relPath, true
}

func copyLiveDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, mode); err != nil {
			return err
		}
		return os.Chmod(target, mode)
	})
}

func copyLiveVoice(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			continue
		}
		if strings.EqualFold(entry.Name(), binaryMarkerFile) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(src, entry.Name()))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dst, entry.Name()), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
