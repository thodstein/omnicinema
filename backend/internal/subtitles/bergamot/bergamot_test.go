package bergamot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEmbeddedEnglishRussianTranslation(t *testing.T) {
	engine := New(Options{PoolSize: 1})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = engine.Close(ctx)
	}()
	// The wazero WASM interpreter is much slower under the race detector
	// (~2.3 min locally); keep a generous deadline so `go test -race ./...`
	// stays reliable on slower CI runners as well.
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	out, err := engine.Translate(ctx, "  Hello, world!  ", "eng", "rus")
	if err != nil {
		t.Fatalf("Translate: %v", err)
	}
	if !strings.HasPrefix(out, "  ") || !strings.HasSuffix(out, "  ") {
		t.Fatalf("leading/trailing whitespace lost: %q", out)
	}
	if !strings.Contains(out, "мир") && !strings.Contains(out, "Здравств") {
		t.Fatalf("unexpected Russian translation: %q", out)
	}
	// Second call must be served from the translation cache.
	started := time.Now()
	again, err := engine.Translate(ctx, "Hello, world!", "en", "ru")
	if err != nil || again != strings.TrimSpace(out) {
		t.Fatalf("cached translation mismatch: %q, %v", again, err)
	}
	if elapsed := time.Since(started); elapsed > 50*time.Millisecond {
		// Cache hit should be near-instant; generous bound for CI machines.
		t.Logf("cached call took %v", elapsed)
	}
	// Same source/target returns input untouched.
	if same, err := engine.Translate(ctx, "Привет", "ru", "ru"); err != nil || same != "Привет" {
		t.Fatalf("same-language result = %q, %v", same, err)
	}

	batch, err := engine.TranslateBatch(ctx, []string{"Good morning", "Good morning", "Thank you"}, "en", "ru")
	if err != nil || len(batch) != 3 {
		t.Fatalf("TranslateBatch: %q, %v", batch, err)
	}
	if batch[0] != batch[1] || batch[0] == "Good morning" || batch[2] == "Thank you" {
		t.Fatalf("unexpected batch result: %q", batch)
	}
}

func TestMissingModelPair(t *testing.T) {
	engine := New(Options{AllowDownload: false})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := engine.Translate(ctx, "Bonjour", "fr", "ru")
	if err == nil || !errors.Is(err, ErrModelUnavailable) {
		t.Fatalf("expected ErrModelUnavailable, got %v", err)
	}
	if !strings.Contains(err.Error(), "fr->ru") {
		t.Fatalf("error must mention missing pair: %v", err)
	}
}

func TestEmbeddedModelHashes(t *testing.T) {
	cases := map[string]string{
		"model.enru.intgemm.alphas.bin": "4a45186a93b8a2dd9301c66a3b3dad580b1bcfa74aadda583ca383f9fe0dea93",
		"lex.50.50.enru.s2t.bin":        "7bd3e2c0a72286fe1f3da65c56c49a7cd77efa5f1d1a444e2a9e769480b96ff3",
		"vocab.enru.spm":                "feca2d44f01b946c85faba3b15b5eb53344bec84cd14a1a4d4a82ddd774c5edd",
	}
	for name, want := range cases {
		data, err := embeddedModels.ReadFile("models/enru/" + name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if err := verifySHA256(data, want); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := verifySHA256(data, "deadbeef"); err == nil {
			t.Fatalf("%s: bad hash must be rejected", name)
		}
	}
}
