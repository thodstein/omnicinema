package main

import (
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestEnvValueAndEnvListAllowlistGuard(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	logger := zap.New(core)
	t.Setenv("KODIK_TOKEN", "kodik-secret")
	t.Setenv("HUB_API_TOKEN", "hub-super-secret")
	t.Setenv("ALLOHA_TOKEN_FALLBACKS", "tok-a,tok-b")

	if got := envValue(logger, "KODIK_TOKEN", "fallback"); got != "kodik-secret" {
		t.Fatalf("allowlisted envValue = %q", got)
	}
	if got := envValue(logger, "", "fallback"); got != "fallback" {
		t.Fatalf("empty env name must use fallback, got %q", got)
	}
	if got := envValue(logger, "COLLAPS_TOKEN", "fallback-token"); got != "fallback-token" {
		t.Fatalf("unset allowlisted env must use fallback, got %q", got)
	}
	if got := envValue(logger, "HUB_API_TOKEN", "fallback"); got != "" {
		t.Fatalf("reserved env name must be rejected with empty string, got %q", got)
	}
	if got := envValue(logger, "RANDOM_UNLISTED_VAR", ""); got != "" {
		t.Fatalf("unlisted env name must be rejected, got %q", got)
	}
	if got := envList(logger, "ALLOHA_TOKEN_FALLBACKS", nil); len(got) != 2 || got[0] != "tok-a" || got[1] != "tok-b" {
		t.Fatalf("allowlisted envList = %v", got)
	}
	if got := envList(logger, "HUB_API_TOKEN", []string{"fallback"}); got != nil {
		t.Fatalf("reserved envList must yield nil, got %v", got)
	}
	entries := logs.All()
	if len(entries) < 3 {
		t.Fatalf("expected rejection warnings, got %v", entries)
	}
	for _, entry := range entries {
		for _, field := range entry.Context {
			if field.Key == "env" && field.String == "HUB_API_TOKEN" {
				if field.String == "hub-super-secret" {
					t.Fatal("warning must not contain the env value")
				}
			}
		}
		if entry.Message == "hub-super-secret" {
			t.Fatal("warning must not contain the env value")
		}
	}
}
