package cache

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreSetGetPersistAndExpire(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "cache.db")
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	store.WithClock(func() time.Time { return now })

	if err := store.Set(ctx, "resolve:дюна", []byte(`{"ok":true}`), 5*time.Minute); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, ok, err := store.Get(ctx, "resolve:дюна")
	if err != nil || !ok || !bytes.Equal(got, []byte(`{"ok":true}`)) {
		t.Fatalf("Get: %q ok=%v err=%v", got, ok, err)
	}
	// Overwrite works (upsert).
	if err := store.Set(ctx, "resolve:дюна", []byte(`{"ok":2}`), 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	got, _, _ = store.Get(ctx, "resolve:дюна")
	if string(got) != `{"ok":2}` {
		t.Fatalf("upsert failed: %q", got)
	}

	// Expired entries are not returned and are deleted lazily.
	now = now.Add(6 * time.Minute)
	if _, ok, err := store.Get(ctx, "resolve:дюна"); err != nil || ok {
		t.Fatalf("expired entry must be a miss: ok=%v err=%v", ok, err)
	}
	now = now.Add(time.Minute)
	if _, ok, _ := store.Get(ctx, "resolve:дюна"); ok {
		t.Fatal("lazy-deleted entry must stay removed")
	}

	// Persistence across reopen (new process / restart).
	if err := store.Set(ctx, "home:standard", []byte("shelves"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	reopened.WithClock(func() time.Time { return now })
	got, ok, err = reopened.Get(ctx, "home:standard")
	if err != nil || !ok || string(got) != "shelves" {
		t.Fatalf("persistent value lost after reopen: %q ok=%v err=%v", got, ok, err)
	}
	if _, ok, _ := reopened.Get(ctx, "missing"); ok {
		t.Fatal("missing key must be a miss")
	}
}

func TestStoreDeleteExpiredAndValidation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	store, err := Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.WithClock(func() time.Time { return now })
	_ = store.Set(ctx, "short", []byte("a"), time.Minute)
	_ = store.Set(ctx, "long", []byte("b"), time.Hour)
	now = now.Add(2 * time.Minute)
	removed, err := store.DeleteExpired(ctx)
	if err != nil || removed != 1 {
		t.Fatalf("DeleteExpired: removed=%d err=%v", removed, err)
	}
	if _, ok, _ := store.Get(ctx, "long"); !ok {
		t.Fatal("fresh entry must survive cleanup")
	}
	// ttl <= 0 removes the key.
	if err := store.Set(ctx, "long", nil, 0); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get(ctx, "long"); ok {
		t.Fatal("ttl<=0 must delete the key")
	}
	if _, err := Open("   "); !errors.Is(err, ErrEmptyPath) {
		t.Fatalf("empty path error = %v", err)
	}
}
