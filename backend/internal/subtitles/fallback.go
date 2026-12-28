package subtitles

import (
	"context"
	"errors"
	"fmt"
)

// FallbackTranslator tries Primary first and degrades to Fallback when Primary
// fails (for example an optional LLM provider falls back to the offline
// Bergamot engine). Both translators stay optional, but at least one must be
// configured.
type FallbackTranslator struct {
	Primary    Translator
	Fallback   Translator
	OnFallback func(error)
}

// NewFallbackTranslator builds a failover translator.
func NewFallbackTranslator(primary, fallback Translator, onFallback func(error)) *FallbackTranslator {
	return &FallbackTranslator{Primary: primary, Fallback: fallback, OnFallback: onFallback}
}

// Translate implements Translator.
func (f *FallbackTranslator) Translate(ctx context.Context, text, sourceLang, targetLang string) (string, error) {
	if f == nil || (f.Primary == nil && f.Fallback == nil) {
		return "", errors.New("переводчик не настроен")
	}
	if f.Primary == nil {
		return f.Fallback.Translate(ctx, text, sourceLang, targetLang)
	}
	out, err := f.Primary.Translate(ctx, text, sourceLang, targetLang)
	if err == nil {
		return out, nil
	}
	if f.Fallback == nil {
		return "", err
	}
	f.notify(err)
	out, fallbackErr := f.Fallback.Translate(ctx, text, sourceLang, targetLang)
	if fallbackErr != nil {
		return "", fmt.Errorf("основной переводчик: %v; резервный: %w", err, fallbackErr)
	}
	return out, nil
}

// TranslateBatch implements BatchTranslator.
func (f *FallbackTranslator) TranslateBatch(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	if f == nil || (f.Primary == nil && f.Fallback == nil) {
		return nil, errors.New("переводчик не настроен")
	}
	if f.Primary == nil {
		return translateBatchWith(ctx, f.Fallback, texts, sourceLang, targetLang)
	}
	out, err := translateBatchWith(ctx, f.Primary, texts, sourceLang, targetLang)
	if err == nil {
		return out, nil
	}
	if f.Fallback == nil {
		return nil, err
	}
	f.notify(err)
	out, fallbackErr := translateBatchWith(ctx, f.Fallback, texts, sourceLang, targetLang)
	if fallbackErr != nil {
		return nil, fmt.Errorf("основной переводчик: %v; резервный: %w", err, fallbackErr)
	}
	return out, nil
}

func (f *FallbackTranslator) notify(err error) {
	if f.OnFallback != nil && err != nil {
		f.OnFallback(err)
	}
}

// Close releases both underlying translators when they implement a closer.
func (f *FallbackTranslator) Close(ctx context.Context) error {
	if f == nil {
		return nil
	}
	var firstErr error
	for _, candidate := range []Translator{f.Primary, f.Fallback} {
		if closer, ok := candidate.(interface{ Close(context.Context) error }); ok && closer != nil {
			if err := closer.Close(ctx); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func translateBatchWith(ctx context.Context, translator Translator, texts []string, sourceLang, targetLang string) ([]string, error) {
	if bt, ok := translator.(BatchTranslator); ok {
		return bt.TranslateBatch(ctx, texts, sourceLang, targetLang)
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		value, err := translator.Translate(ctx, text, sourceLang, targetLang)
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}
