package manifest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultRefreshInterval is used when auto_update_interval_hours is absent.
	DefaultRefreshInterval = 12 * time.Hour
	maxManifestBytes       = 4 << 20
)

// Snapshot is an immutable view of an active manifest together with metadata
// about where and when it was loaded.
type Snapshot struct {
	Manifest  *Manifest
	Raw       []byte
	LoadedAt  time.Time
	Source    string
	Warnings  []string
	Providers []string
}

// Loader keeps the active manifest and refreshes it from a remote URL when
// configured. It is safe for concurrent use.
type Loader struct {
	path          string
	remoteURL     string
	client        *http.Client
	interval      time.Duration
	now           func() time.Time
	mu            sync.Mutex
	lastRemote    time.Time
	lastRemoteErr string
	current       atomic.Pointer[Snapshot]
	subscribers   map[uint64]func(*Snapshot)
	nextSubID     uint64
}

// NewLoader creates a manifest loader. interval <= 0 falls back to 12 hours.
func NewLoader(path, remoteURL string, client *http.Client, interval time.Duration) *Loader {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	if interval <= 0 {
		interval = DefaultRefreshInterval
	}
	return &Loader{
		path:        path,
		remoteURL:   remoteURL,
		client:      client,
		interval:    interval,
		now:         time.Now,
		subscribers: make(map[uint64]func(*Snapshot)),
	}
}

// Subscribe registers a callback invoked after every successful manifest
// refresh (remote or local). It returns an unsubscribe function. Callbacks run
// outside the loader lock and must not block indefinitely.
func (l *Loader) Subscribe(fn func(*Snapshot)) func() {
	if fn == nil {
		return func() {}
	}
	l.mu.Lock()
	l.nextSubID++
	id := l.nextSubID
	l.subscribers[id] = fn
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		delete(l.subscribers, id)
		l.mu.Unlock()
	}
}

func (l *Loader) notify(snap *Snapshot) {
	l.mu.Lock()
	callbacks := make([]func(*Snapshot), 0, len(l.subscribers))
	for _, fn := range l.subscribers {
		callbacks = append(callbacks, fn)
	}
	l.mu.Unlock()
	for _, fn := range callbacks {
		fn(snap)
	}
}

// WithClock overrides the time source for tests.
func (l *Loader) WithClock(now func() time.Time) *Loader {
	l.now = now
	return l
}

// Active returns the current snapshot or nil if nothing was loaded yet.
func (l *Loader) Active() *Snapshot {
	return l.current.Load()
}

// Load reads the local file. When a remote URL is configured the first remote
// refresh is attempted too; on remote failure the local manifest stays active.
func (l *Loader) Load(ctx context.Context) (*Snapshot, error) {
	local, err := l.readLocal()
	if err != nil {
		return nil, err
	}
	l.current.Store(local)
	if l.remoteURL != "" {
		_ = l.RefreshRemote(ctx)
	}
	return l.current.Load(), nil
}

// Refresh reloads from the configured source: the remote URL when present and
// due, otherwise the local file. A failed refresh keeps the previous snapshot.
func (l *Loader) Refresh(ctx context.Context) error {
	if l.remoteURL != "" {
		return l.RefreshRemote(ctx)
	}
	local, err := l.readLocal()
	if err != nil {
		return err
	}
	if current := l.current.Load(); current != nil && bytes.Equal(current.Raw, local.Raw) {
		return nil
	}
	l.current.Store(local)
	l.notify(local)
	return nil
}

// RefreshRemote fetches the manifest from MANIFEST_REMOTE_URL and swaps it in
// atomically if it parses and validates.
func (l *Loader) RefreshRemote(ctx context.Context) error {
	if l.remoteURL == "" {
		return fmt.Errorf("MANIFEST_REMOTE_URL не задан")
	}
	l.mu.Lock()
	l.lastRemote = l.now()
	l.mu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, l.remoteURL, nil)
	if err != nil {
		return fmt.Errorf("удалённый манифест: %w", err)
	}
	resp, err := l.client.Do(req)
	if err != nil {
		l.setRemoteError(err)
		return fmt.Errorf("удалённый манифест: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("удалённый манифест: HTTP %d", resp.StatusCode)
		l.setRemoteError(err)
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		return fmt.Errorf("удалённый манифест: чтение: %w", err)
	}
	if len(raw) > maxManifestBytes {
		return fmt.Errorf("удалённый манифест: размер больше %d байт", maxManifestBytes)
	}
	parsed, warnings, err := Parse(raw)
	if err != nil {
		l.setRemoteError(err)
		return err
	}
	l.setRemoteError(nil)
	if current := l.current.Load(); current != nil && bytes.Equal(current.Raw, raw) {
		// Identical manifest: keep the active snapshot and do not notify
		// subscribers (avoids pointless cache invalidation every refresh).
		return nil
	}
	snap := &Snapshot{
		Manifest:  parsed,
		Raw:       raw,
		LoadedAt:  l.now(),
		Source:    "remote",
		Warnings:  warnings,
		Providers: providerNames(parsed),
	}
	l.current.Store(snap)
	l.notify(snap)
	return nil
}

// MaybeRefresh refreshes the remote manifest when the configured interval has
// elapsed since the last attempt. It returns nil when nothing was due.
func (l *Loader) MaybeRefresh(ctx context.Context) error {
	if l.remoteURL == "" {
		return nil
	}
	l.mu.Lock()
	last := l.lastRemote
	l.mu.Unlock()
	if !last.IsZero() && l.now().Sub(last) < l.interval {
		return nil
	}
	return l.RefreshRemote(ctx)
}

// RefreshError returns the last remote refresh error, if any.
func (l *Loader) RefreshError() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastRemoteErr
}

func (l *Loader) setRemoteError(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		l.lastRemoteErr = ""
		return
	}
	l.lastRemoteErr = err.Error()
}

func (l *Loader) readLocal() (*Snapshot, error) {
	raw, err := os.ReadFile(l.path)
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать манифест %q: %w", l.path, err)
	}
	parsed, warnings, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	return &Snapshot{
		Manifest:  parsed,
		Raw:       raw,
		LoadedAt:  l.now(),
		Source:    "local",
		Warnings:  warnings,
		Providers: providerNames(parsed),
	}, nil
}

func providerNames(m *Manifest) []string {
	var names []string
	for _, entry := range m.MetadataProviders.All() {
		if entry.Provider.Enabled {
			names = append(names, entry.Section+":"+entry.Provider.ID)
		}
	}
	for _, agg := range m.TorrentProviders.Aggregators {
		if agg.Enabled {
			names = append(names, "torrent:"+agg.ID)
		}
	}
	for _, bal := range m.HTTPBalancers {
		if bal.Enabled {
			names = append(names, "balancer:"+bal.ID)
		}
	}
	return names
}

// MarshalJSON returns the raw manifest bytes for API responses.
func (s *Snapshot) MarshalJSON() ([]byte, error) {
	type view struct {
		Manifest  json.RawMessage `json:"manifest"`
		LoadedAt  time.Time       `json:"loaded_at"`
		Source    string          `json:"source"`
		Warnings  []string        `json:"warnings"`
		Providers []string        `json:"providers"`
	}
	warnings := s.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return json.Marshal(view{
		Manifest:  json.RawMessage(s.Raw),
		LoadedAt:  s.LoadedAt,
		Source:    s.Source,
		Warnings:  warnings,
		Providers: s.Providers,
	})
}
