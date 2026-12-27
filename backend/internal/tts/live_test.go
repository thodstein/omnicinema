package tts

import (
	"context"
	"os"
	"path/filepath"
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
	voiceDir := voiceDirPath(dataDir, "ru-live")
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
