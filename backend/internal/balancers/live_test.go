package balancers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/streams"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

// loadLiveManifestBalancer reads the declarative http_balancers entry from the
// repository manifest so live tests never hardcode external hosts.
func loadLiveManifestBalancer(id string) (manifest.HTTPBalancer, bool) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "sources.manifest.json"))
	if err != nil {
		return manifest.HTTPBalancer{}, false
	}
	parsed, _, err := manifest.Parse(raw)
	if err != nil {
		return manifest.HTTPBalancer{}, false
	}
	for _, balancer := range parsed.HTTPBalancers {
		if balancer.ID == id {
			return balancer, true
		}
	}
	return manifest.HTTPBalancer{}, false
}

func splitLiveList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func TestLiveRezka(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_REZKA_BASE")
	proxyURL := os.Getenv("OMNICINEMA_LIVE_PROXY_URL")
	if proxyURL == "" {
		proxyURL = os.Getenv("PARSER_PROXY_URL")
	}
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_REZKA_BASE не задан")
	}
	client := &http.Client{Timeout: 30 * time.Second}
	if proxyURL != "" {
		split, err := transport.New(proxyURL, 30*time.Second)
		if err != nil {
			t.Fatalf("transport.New: %v", err)
		}
		client = split.Proxied()
	} else if sni := os.Getenv("REZKA_SNI_FRONTING"); sni != "" {
		fronted, err := transport.NewSNIFrontedClient(sni, 30*time.Second)
		if err != nil {
			t.Fatalf("NewSNIFrontedClient: %v", err)
		}
		client = fronted
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	adapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:  baseURL,
		Cookie:   os.Getenv("REZKA_COOKIE"),
		Login:    os.Getenv("REZKA_LOGIN"),
		Password: os.Getenv("REZKA_PASSWORD"),
		ID:       "rezka_adapter",
		HTTP:     client,
	})
	checks := []struct {
		name string
		req  streams.ResolveRequest
	}{
		{"movie", streams.ResolveRequest{Title: "Матрица", Year: 1999}},
		{"series", streams.ResolveRequest{Title: "Игра престолов", Year: 2011, Season: 1, Episode: 1}},
	}
	resolved := 0
	for _, check := range checks {
		options, err := adapter.SearchRequest(ctx, check.req)
		if err != nil {
			// The live site now locks premium-only titles: a registered account
			// without a subscription gets the Premium overlay or the premium
			// catalog page (/premium/), which the adapter reports as ErrNoMatch
			// with the reason.
			if errors.Is(err, streams.ErrNoMatch) && strings.Contains(err.Error(), "HDrezka Premium") {
				t.Logf("Rezka live %s: account works, title is Premium-locked: %v", check.name, err)
				continue
			}
			t.Fatalf("Rezka live %s: %v", check.name, err)
		}
		if len(options) == 0 {
			t.Fatalf("Rezka live %s: no options", check.name)
		}
		qualities := make([]string, 0, len(options))
		for _, opt := range options {
			qualities = append(qualities, opt.Quality)
		}
		t.Logf("Rezka live %s OK: %d options (%s), first=%s %s fallbacks=%d", check.name, len(options), strings.Join(qualities, ", "), options[0].Quality, options[0].SourceType, len(options[0].FallbackURLs))
		probeLiveStream(ctx, t, options[0])
		resolved++
	}
	if resolved == 0 {
		t.Log("Rezka live: every checked title is locked behind HDrezka Premium for this account")
	}
}

// liveClient mirrors the Hub split-tunnel: when PARSER_PROXY_URL is set the
// live adapters go through the parser proxy, otherwise they connect directly.
func liveClient(timeout time.Duration) *http.Client {
	if proxyURL := strings.TrimSpace(os.Getenv("PARSER_PROXY_URL")); proxyURL != "" {
		if split, err := transport.New(proxyURL, timeout); err == nil {
			return split.Proxied()
		}
	}
	return &http.Client{Timeout: timeout}
}

func TestLiveKodik(t *testing.T) {
	token := os.Getenv("KODIK_TOKEN")
	baseURL := os.Getenv("OMNICINEMA_LIVE_KODIK_BASE")
	if token == "" || baseURL == "" {
		t.Skip("KODIK_TOKEN/OMNICINEMA_LIVE_KODIK_BASE не заданы")
	}
	title := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_KODIK_TITLE"))
	if title == "" {
		title = "Иван Васильевич меняет профессию"
	}
	year, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_KODIK_YEAR")))
	if year == 0 && title == "Иван Васильевич меняет профессию" {
		year = 1973
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := NewKodik(baseURL, os.Getenv("OMNICINEMA_LIVE_KODIK_PLAYER"), token, "kodik", liveClient(15*time.Second))
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: title, Year: year})
	if err != nil {
		t.Fatalf("Kodik live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("Kodik live: no options")
	}
	t.Logf("Kodik live OK: %d options, first=%s %s", len(options), options[0].Quality, options[0].SourceType)
	probeLiveStream(ctx, t, options[0])
}

func TestLiveCollaps(t *testing.T) {
	token := os.Getenv("COLLAPS_TOKEN")
	if token == "" {
		t.Skip("COLLAPS_TOKEN не задан")
	}
	baseURL := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_COLLAPS_BASE"))
	embedHost := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_COLLAPS_EMBED"))
	mirrors := splitLiveList(os.Getenv("OMNICINEMA_LIVE_COLLAPS_MIRRORS"))
	embedHosts := splitLiveList(os.Getenv("OMNICINEMA_LIVE_COLLAPS_EMBED_HOSTS"))
	origin := "https://kinokrad.my"
	if balancer, ok := loadLiveManifestBalancer("collaps_adapter"); ok {
		if baseURL == "" {
			baseURL = balancer.BaseURL
		}
		mirrors = append(mirrors, balancer.Mirrors...)
		embedHosts = append(embedHosts, balancer.EmbedHosts...)
		if embedHost == "" {
			embedHost = balancer.EmbedHost
		}
		if balancer.Origin != "" {
			origin = balancer.Origin
		}
	}
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_COLLAPS_BASE и collaps_adapter в манифесте не заданы")
	}
	title := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_COLLAPS_TITLE"))
	if title == "" {
		title = "Дюна"
	}
	year, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_COLLAPS_YEAR")))
	if year == 0 && title == "Дюна" {
		year = 2021
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := NewCollapsWithOptions(CollapsOptions{
		BaseURL:    baseURL,
		Mirrors:    mirrors,
		EmbedHost:  embedHost,
		EmbedHosts: embedHosts,
		Origin:     origin,
		Token:      token,
		ID:         "collaps_adapter",
		HTTP:       liveClient(15 * time.Second),
	})
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: title, Year: year})
	if err != nil {
		t.Fatalf("Collaps live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("Collaps live: no options")
	}
	t.Logf("Collaps live OK: %d options, first=%s %s source=%s base_pool=%d embed_pool=%d",
		len(options), options[0].Quality, options[0].SourceType, options[0].SourceID, len(adapter.baseURLs), len(adapter.embedHosts))
	probeLiveStream(ctx, t, options[0])
}

// TestLiveRezkaHdrzkSearch verifies the mirror/APK-header path without
// credentials: live search via the app_headers_hosts mirror must answer 200
// with items. Full resolve runs only when REZKA_LOGIN/REZKA_PASSWORD are set.
func TestLiveRezkaHdrzkSearch(t *testing.T) {
	if strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_REZKA")) != "1" {
		t.Skip("OMNICINEMA_LIVE_REZKA=1 не задан")
	}
	balancer, ok := loadLiveManifestBalancer("rezka_adapter")
	if !ok {
		t.Fatal("rezka_adapter не найден в backend/config/sources.manifest.json")
	}
	// This check is about the APK-header mirror path, so it targets the
	// app_headers_hosts entry by default instead of the manifest base_url.
	if len(balancer.AppHeadersHosts) == 0 {
		t.Fatal("rezka_adapter: app_headers_hosts не заданы в манифесте")
	}
	baseURL := "https://" + strings.TrimSpace(balancer.AppHeadersHosts[0])
	if envBase := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_REZKA_BASE")); envBase != "" {
		baseURL = envBase
	}
	adapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:         baseURL,
		Mirrors:         balancer.Mirrors,
		Cookie:          os.Getenv("REZKA_COOKIE"),
		Login:           os.Getenv("REZKA_LOGIN"),
		Password:        os.Getenv("REZKA_PASSWORD"),
		AppHeadersHosts: balancer.AppHeadersHosts,
		ID:              balancer.ID,
		HTTP:            liveClient(20 * time.Second),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	base, body, status, err := adapter.request(ctx, http.MethodGet, "/engine/ajax/search.php?q="+url.QueryEscape("Матрица"), nil, adapter.primaryBase()+"/", true)
	if err != nil {
		t.Fatalf("Rezka hdrzk live search: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("Rezka hdrzk live search HTTP %d (base=%s)", status, base)
	}
	usedHost := hostFromBase(base)
	wantHost := ""
	if len(balancer.AppHeadersHosts) > 0 {
		wantHost = normalizeTargetHost(balancer.AppHeadersHosts[0])
	}
	if wantHost != "" && usedHost != wantHost {
		t.Fatalf("live search used host %q, want app_headers_host %q", usedHost, wantHost)
	}
	items := parseRezkaLiveSearch(body)
	if len(items) == 0 {
		t.Fatalf("Rezka hdrzk live search returned no items: %s", body[:minInt(len(body), 300)])
	}
	t.Logf("Rezka hdrzk live search OK: base=%s items=%d first=%q (%s)", usedHost, len(items), items[0].Title, items[0].Href)
	if strings.TrimSpace(os.Getenv("REZKA_LOGIN")) != "" && strings.TrimSpace(os.Getenv("REZKA_PASSWORD")) != "" {
		options, resolveErr := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Матрица", Year: 1999})
		t.Logf("Rezka live resolve with credentials: %d options, err=%v", len(options), resolveErr)
	}
}

func TestLiveAllohaSearch(t *testing.T) {
	token := os.Getenv("ALLOHA_TOKEN")
	baseURL := os.Getenv("OMNICINEMA_LIVE_ALLOHA_BASE")
	if token == "" || baseURL == "" {
		t.Skip("ALLOHA_TOKEN/OMNICINEMA_LIVE_ALLOHA_BASE не заданы")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := NewAlloha(baseURL, "", token, "", "", "alloha_adapter", liveClient(15*time.Second))
	item, err := adapter.findItem(ctx, streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("Alloha live search: %v", err)
	}
	if item == nil || item.Token == "" || item.Name == "" {
		t.Fatalf("Alloha live search returned empty item: %+v", item)
	}
	t.Logf("Alloha live search OK: %s (%d), translations=%d", item.Name, item.Year, len(item.Translations))
}

func TestLiveAlloha(t *testing.T) {
	token := os.Getenv("ALLOHA_TOKEN")
	baseURL := os.Getenv("OMNICINEMA_LIVE_ALLOHA_BASE")
	if token == "" || baseURL == "" {
		t.Skip("ALLOHA_TOKEN/OMNICINEMA_LIVE_ALLOHA_BASE не заданы")
	}
	title := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_ALLOHA_TITLE"))
	if title == "" {
		title = "Дюна"
	}
	year, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_ALLOHA_YEAR")))
	if year == 0 && title == "Дюна" {
		year = 2021
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	adapter := NewAlloha(baseURL, os.Getenv("OMNICINEMA_LIVE_ALLOHA_LINK"), token, os.Getenv("ALLOHA_SECRET_TOKEN"), os.Getenv("ALLOHA_PUBLIC_IP"), "alloha_adapter", liveClient(15*time.Second))
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: title, Year: year})
	if err != nil {
		t.Fatalf("Alloha live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("Alloha live: no options")
	}
	t.Logf("Alloha live OK: %d options", len(options))
	probeLiveStream(ctx, t, options[0])
}

func TestLiveInternetArchive(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_ARCHIVE_BASE")
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_ARCHIVE_BASE не задан")
	}
	itemID := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_ARCHIVE_ITEM"))
	if itemID == "" {
		itemID = "ninja-connection"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adapter := NewInternetArchive(baseURL, "internetarchive", []string{"feature_films"}, liveClient(20*time.Second))
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{MediaID: "ia:" + itemID, Title: itemID})
	if err != nil {
		t.Fatalf("Internet Archive live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("Internet Archive live: no options")
	}
	t.Logf("Internet Archive live OK: %d options, first=%s %s", len(options), options[0].Quality, options[0].SourceType)
	probeLiveStream(ctx, t, options[0])
}

func TestLiveHDVB(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_HDVB_BASE")
	token := os.Getenv("HDVB_TOKEN")
	if baseURL == "" || token == "" {
		t.Skip("OMNICINEMA_LIVE_HDVB_BASE/HDVB_TOKEN не заданы")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	adapter := NewHDVB(
		baseURL,
		os.Getenv("OMNICINEMA_LIVE_HDVB_REFERER"),
		os.Getenv("OMNICINEMA_LIVE_HDVB_PLAYLIST_HOST"),
		token,
		"hdvb_adapter",
		liveClient(20*time.Second),
	)
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		Title: "Матрица", OriginalTitle: "The Matrix", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("HDVB live movie: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("HDVB live movie: no options")
	}
	voice := ""
	if options[0].VoiceStudio != nil {
		voice = *options[0].VoiceStudio
	}
	t.Logf("HDVB live movie OK: %d options, first=%s %s voice=%q", len(options), options[0].Quality, options[0].SourceType, voice)
	probeLiveStream(ctx, t, options[0])

	serialCtx, serialCancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer serialCancel()
	serialOptions, err := adapter.SearchRequest(serialCtx, streams.ResolveRequest{
		Title: "Игра престолов", Year: 2011, Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("HDVB live serial: %v", err)
	}
	if len(serialOptions) == 0 {
		t.Fatal("HDVB live serial: no options")
	}
	serialVoice := ""
	if serialOptions[0].VoiceStudio != nil {
		serialVoice = *serialOptions[0].VoiceStudio
	}
	t.Logf("HDVB live serial OK: %d options, first=%s %s voice=%q title=%q", len(serialOptions), serialOptions[0].Quality, serialOptions[0].SourceType, serialVoice, serialOptions[0].Title)
	probeLiveStream(serialCtx, t, serialOptions[0])
}

func TestLiveRutube(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_RUTUBE_BASE")
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_RUTUBE_BASE не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	adapter := NewRutube(baseURL, "rutube_adapter", liveClient(20*time.Second))
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		Title: "Дюна", OriginalTitle: "Dune", Year: 2021, Category: "movies",
	})
	if err != nil {
		t.Fatalf("Rutube live movie: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("Rutube live movie: no options")
	}
	t.Logf("Rutube live movie OK: %d options, first=%s %s", len(options), options[0].Quality, options[0].SourceType)
	probeLiveStream(ctx, t, options[0])

	seriesCtx, seriesCancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer seriesCancel()
	seriesOptions, err := adapter.SearchRequest(seriesCtx, streams.ResolveRequest{
		Title: "Древние", Year: 2013, Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("Rutube live series: %v", err)
	}
	if len(seriesOptions) == 0 {
		t.Fatal("Rutube live series: no options")
	}
	t.Logf("Rutube live series OK: %d options, first=%s %s title=%q", len(seriesOptions), seriesOptions[0].Quality, seriesOptions[0].SourceType, seriesOptions[0].Title)
	probeLiveStream(seriesCtx, t, seriesOptions[0])
}

func TestLiveOKRu(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_OKRU_BASE")
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_OKRU_BASE не задан")
	}
	title := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_OKRU_TITLE"))
	if title == "" {
		title = "Дюна"
	}
	year, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_OKRU_YEAR")))
	if year == 0 && title == "Дюна" {
		year = 1984
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	adapter := NewOKRu(baseURL, "okru_adapter", liveClient(20*time.Second))
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		Title: title, Year: year, Category: "movies",
	})
	if err != nil {
		t.Fatalf("OK.ru live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("OK.ru live: no options")
	}
	t.Logf("OK.ru live OK: %d options, first=%s %s", len(options), options[0].Quality, options[0].SourceType)
	probeLiveStream(ctx, t, options[0])
}

func TestLivePeerTube(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_PEERTUBE_BASE")
	if baseURL == "" {
		t.Skip("OMNICINEMA_LIVE_PEERTUBE_BASE не задан")
	}
	title := strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_PEERTUBE_TITLE"))
	if title == "" {
		title = "Tagged - Canadian Documentary"
	}
	year, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_PEERTUBE_YEAR")))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	adapter := NewPeerTube(baseURL, "peertube_adapter", liveClient(25*time.Second))
	options, err := adapter.SearchRequest(ctx, streams.ResolveRequest{
		Title: title, Year: year, Category: "movies",
	})
	if err != nil {
		t.Fatalf("PeerTube live: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("PeerTube live: no options")
	}
	t.Logf("PeerTube live OK: %d options, first=%s %s", len(options), options[0].Quality, options[0].SourceType)
	probeLiveStream(ctx, t, options[0])
}

func TestLiveAllohaFallbackToken(t *testing.T) {
	baseURL := os.Getenv("OMNICINEMA_LIVE_ALLOHA_BASE")
	fallbacks := strings.TrimSpace(os.Getenv("ALLOHA_TOKEN_FALLBACKS"))
	if baseURL == "" || fallbacks == "" {
		t.Skip("OMNICINEMA_LIVE_ALLOHA_BASE/ALLOHA_TOKEN_FALLBACKS не заданы")
	}
	tokens := []string{"invalid-token-for-rotation"}
	for _, part := range strings.Split(fallbacks, ",") {
		if token := strings.TrimSpace(part); token != "" {
			tokens = append(tokens, token)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	adapter := NewAllohaWithTokens(baseURL, "", tokens, "", "", "alloha_adapter", liveClient(15*time.Second))
	item, err := adapter.findItem(ctx, streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("Alloha live fallback rotation: %v", err)
	}
	if item == nil || item.Token == "" || item.Name == "" {
		t.Fatalf("Alloha live fallback rotation empty item: %+v", item)
	}
	t.Logf("Alloha live fallback rotation OK: %s (%d), translations=%d", item.Name, item.Year, len(item.Translations))
}

// probeLiveStream verifies that a resolved stream URL is actually playable by
// the client: a short ranged GET with the returned playback headers must
// answer 200/206 (HLS manifests and direct MP4 segments alike).
func probeLiveStream(ctx context.Context, t *testing.T, opt streams.StreamOption) {
	t.Helper()
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var lastErr error
	for _, rawURL := range append([]string{opt.PlayURL}, opt.FallbackURLs...) {
		if strings.TrimSpace(rawURL) == "" {
			continue
		}
		req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, rawURL, nil)
		if err != nil {
			lastErr = err
			continue
		}
		for key, value := range opt.Headers {
			req.Header.Set(key, value)
		}
		// HLS manifests are small text playlists; several CDNs (notably HDVB)
		// answer a ranged manifest request with an HTML stub, so Range is only
		// used for media files/segments.
		isManifest := strings.Contains(strings.ToLower(rawURL), ".m3u8")
		if !isManifest {
			req.Header.Set("Range", "bytes=0-2047")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		preview, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		host := ""
		if parsed, parseErr := url.Parse(rawURL); parseErr == nil {
			host = parsed.Host
		}
		contentType := resp.Header.Get("Content-Type")
		bodyOK := true
		if isManifest {
			trimmed := strings.TrimSpace(strings.TrimPrefix(string(preview), "\ufeff"))
			bodyOK = strings.HasPrefix(trimmed, "#EXTM3U")
		}
		t.Logf("stream probe %s: HTTP %d content-type=%q bytes=%d manifest=%t", host, resp.StatusCode, contentType, len(preview), isManifest)
		if (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent) && bodyOK {
			return
		}
		if resp.StatusCode == http.StatusOK && !bodyOK {
			lastErr = &liveHTTPError{status: http.StatusBadGateway, host: host}
			continue
		}
		lastErr = &liveHTTPError{status: resp.StatusCode, host: host}
	}
	if lastErr != nil {
		t.Fatalf("stream probe failed: %v", lastErr)
	}
	t.Fatal("stream probe failed: no playable URL")
}

type liveHTTPError struct {
	status int
	host   string
}

func (e *liveHTTPError) Error() string {
	return "HTTP " + strconv.Itoa(e.status) + " from " + e.host
}

// TestLiveRezkaWorker resolves titles through the community Rezka JSON proxy
// from the manifest (AhueRezka workers): no Rezka account, real 360p–1080p
// streams. Enabled by OMNICINEMA_LIVE_REZKA_WORKER=1. CDN links are bound to
// the requester's IP, so playback is not probed here.
//
// The upstream video balancer intermittently rejects single titles or voice
// tracks (HTTP 500 STREAM_FETCH_FAIL); the adapter falls through to the next
// prioritized track, and the fixtures below are titles seen serving regularly.
func TestLiveRezkaWorker(t *testing.T) {
	if strings.TrimSpace(os.Getenv("OMNICINEMA_LIVE_REZKA_WORKER")) != "1" {
		t.Skip("OMNICINEMA_LIVE_REZKA_WORKER не задан")
	}
	balancer, ok := loadLiveManifestBalancer("rezka_adapter")
	if !ok {
		t.Fatal("rezka_adapter не найден в backend/config/sources.manifest.json")
	}
	if strings.TrimSpace(balancer.WorkerBaseURL) == "" || strings.TrimSpace(balancer.WorkerKPBaseURL) == "" {
		t.Fatalf("rezka_adapter worker fields are empty: %+v", balancer)
	}
	adapter := NewRezkaWithOptions(RezkaOptions{
		BaseURL:         balancer.BaseURL,
		Mirrors:         balancer.Mirrors,
		WorkerBaseURL:   balancer.WorkerBaseURL,
		WorkerMirrors:   balancer.WorkerMirrors,
		WorkerKPBaseURL: balancer.WorkerKPBaseURL,
		WorkerKPMirrors: balancer.WorkerKPMirrors,
		WorkerReferer:   balancer.WorkerReferer,
		ID:              balancer.ID,
		HTTP:            liveClient(25 * time.Second),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	movie, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Начало", Year: 2010})
	if err != nil {
		t.Fatalf("Rezka worker movie: %v", err)
	}
	if len(movie) == 0 {
		t.Fatal("Rezka worker movie: no options")
	}
	found1080 := false
	for _, opt := range movie {
		if !strings.Contains(opt.SourceID, ":worker:") {
			t.Fatalf("Rezka worker movie fell back to the direct site: %+v", opt)
		}
		if opt.Quality == "4K" || strings.Contains(strings.ToLower(opt.SourceID), "ultra") {
			t.Fatalf("Rezka worker returned a premium tier: %+v", opt)
		}
		if opt.Quality == "1080p" && strings.Contains(opt.PlayURL, ".m3u8") {
			found1080 = true
		}
	}
	if !found1080 {
		t.Fatalf("Rezka worker movie: no 1080p HLS option: %+v", movie)
	}
	t.Logf("Rezka worker movie OK: %d options, first=%s %s title=%q play=%.70s", len(movie), movie[0].Quality, movie[0].SourceType, movie[0].Title, movie[0].PlayURL)

	series, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Игра престолов", Year: 2011, Season: 1, Episode: 1})
	if err != nil {
		t.Fatalf("Rezka worker series: %v", err)
	}
	if len(series) == 0 || !strings.Contains(series[0].Title, "сезон 1, серия 1") {
		t.Fatalf("Rezka worker series: unexpected options: %+v", series)
	}
	for _, opt := range series {
		if !strings.Contains(opt.SourceID, ":worker:") {
			t.Fatalf("Rezka worker series fell back to the direct site: %+v", opt)
		}
	}
	t.Logf("Rezka worker series OK: %d options, first=%s %s title=%q", len(series), series[0].Quality, series[0].SourceType, series[0].Title)
}
