package subtitles

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type stubTranslator struct {
	out     string
	err     error
	calls   int
	batch   bool
	batchIn []string
}

func (s *stubTranslator) Translate(_ context.Context, text, _, _ string) (string, error) {
	s.calls++
	if s.err != nil {
		return "", s.err
	}
	return s.out + text, nil
}

func (s *stubTranslator) TranslateBatch(ctx context.Context, texts []string, src, dst string) ([]string, error) {
	s.calls++
	s.batch = true
	s.batchIn = append([]string(nil), texts...)
	if s.err != nil {
		return nil, s.err
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		out[i] = s.out + text
	}
	return out, nil
}

func TestFallbackTranslatorPrimaryAndBatch(t *testing.T) {
	primary := &stubTranslator{out: "P:"}
	fallback := &stubTranslator{out: "B:"}
	var fallbackCalls int
	tr := NewFallbackTranslator(primary, fallback, func(error) { fallbackCalls++ })

	if got, err := tr.Translate(context.Background(), "Hi", "en", "ru"); err != nil || got != "P:Hi" {
		t.Fatalf("primary Translate = %q, %v", got, err)
	}
	if batch, err := tr.TranslateBatch(context.Background(), []string{"A", "B"}, "en", "ru"); err != nil || batch[0] != "P:A" || batch[1] != "P:B" {
		t.Fatalf("primary batch = %v, %v", batch, err)
	}
	if fallback.calls != 0 || fallbackCalls != 0 {
		t.Fatalf("fallback must not run on success: calls=%d notify=%d", fallback.calls, fallbackCalls)
	}

	primary.err = errors.New("llm offline")
	if got, err := tr.Translate(context.Background(), "Hi", "en", "ru"); err != nil || got != "B:Hi" {
		t.Fatalf("fallback Translate = %q, %v", got, err)
	}
	if fallbackCalls != 1 {
		t.Fatalf("onFallback calls = %d, want 1", fallbackCalls)
	}
	if batch, err := tr.TranslateBatch(context.Background(), []string{"A"}, "en", "ru"); err != nil || batch[0] != "B:A" {
		t.Fatalf("fallback batch = %v, %v", batch, err)
	}
	if !fallback.batch {
		t.Fatal("fallback should use BatchTranslator when available")
	}

	fallback.err = errors.New("bergamot offline")
	if _, err := tr.Translate(context.Background(), "Hi", "en", "ru"); err == nil ||
		!strings.Contains(err.Error(), "основной переводчик") || !strings.Contains(err.Error(), "резервный") {
		t.Fatalf("combined error = %v", err)
	}
}

func TestFallbackTranslatorEdgeCases(t *testing.T) {
	if _, err := (*FallbackTranslator)(nil).Translate(context.Background(), "x", "en", "ru"); err == nil {
		t.Fatal("nil translator must fail")
	}
	// No primary -> fallback only; no fallback -> primary error is returned.
	fallbackOnly := NewFallbackTranslator(nil, &stubTranslator{out: "B:"}, nil)
	if got, err := fallbackOnly.Translate(context.Background(), "x", "en", "ru"); err != nil || got != "B:x" {
		t.Fatalf("fallback-only = %q, %v", got, err)
	}
	primaryErr := errors.New("boom")
	primaryOnly := NewFallbackTranslator(&stubTranslator{err: primaryErr}, nil, nil)
	if _, err := primaryOnly.Translate(context.Background(), "x", "en", "ru"); !errors.Is(err, primaryErr) {
		t.Fatalf("primary-only error = %v", err)
	}
	// A primary without BatchTranslator falls back to per-segment calls.
	nonBatch := &nonBatchTranslator{}
	tr := NewFallbackTranslator(nonBatch, nil, nil)
	out, err := tr.TranslateBatch(context.Background(), []string{"A", "B"}, "en", "ru")
	if err != nil || len(out) != 2 || out[0] != "N:A" || out[1] != "N:B" {
		t.Fatalf("non-batch batch = %v, %v", out, err)
	}
}

type nonBatchTranslator struct{}

func (nonBatchTranslator) Translate(_ context.Context, text, _, _ string) (string, error) {
	return "N:" + text, nil
}
