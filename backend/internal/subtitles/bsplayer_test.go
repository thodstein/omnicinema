package subtitles

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

const bsplayerLoginXML = `<?xml version="1.0" encoding="UTF-8"?>
<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/" xmlns:ns1="http://api.bsplayer-subtitles.com/v1.php" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <SOAP-ENV:Body>
    <ns1:logInResponse>
      <return xsi:type="ns1:SubtitlesResult">
        <result xsi:type="xsd:string">200</result>
        <status xsi:type="xsd:string">OK</status>
        <data xsi:type="xsd:string">token-value</data>
      </return>
    </ns1:logInResponse>
  </SOAP-ENV:Body>
</SOAP-ENV:Envelope>`

const bsplayerLogoutXML = `<?xml version="1.0" encoding="UTF-8"?>
<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/">
  <SOAP-ENV:Body><return><status>OK</status></return></SOAP-ENV:Body>
</SOAP-ENV:Envelope>`

func bsplayerSearchXML(srvURL string, includeEnglish, includeRussian bool) string {
	var items strings.Builder
	if includeEnglish {
		items.WriteString(fmt.Sprintf(`<item xsi:type="ns1:SubtitleData">
            <subID xsi:type="xsd:int">1056176</subID>
            <subDownloadLink xsi:type="xsd:string">%s/download/file/123</subDownloadLink>
            <subLang xsi:type="xsd:string">eng</subLang>
            <subName xsi:type="xsd:string">Example.Movie.2024.WEB-DL.srt</subName>
            <subFormat xsi:type="xsd:string">srt</subFormat>
          </item>`, srvURL))
	}
	if includeRussian {
		items.WriteString(fmt.Sprintf(`<item xsi:type="ns1:SubtitleData">
            <subID xsi:type="xsd:int">2077000</subID>
            <subDownloadLink xsi:type="xsd:string">%s/download/file/rus</subDownloadLink>
            <subLang xsi:type="xsd:string">rus</subLang>
            <subName xsi:type="xsd:string">Example.Movie.2024.WEB-DL.ru.srt</subName>
            <subFormat xsi:type="xsd:string">srt</subFormat>
          </item>`, srvURL))
	}
	items.WriteString(fmt.Sprintf(`<item xsi:type="ns1:SubtitleData">
            <subID xsi:type="xsd:int">999</subID>
            <subDownloadLink xsi:type="xsd:string">https://evil.example/x</subDownloadLink>
            <subLang xsi:type="xsd:string">eng</subLang>
            <subName xsi:type="xsd:string">evil.srt</subName>
            <subFormat xsi:type="xsd:string">srt</subFormat>
          </item>
          <item xsi:type="ns1:SubtitleData">
            <subID xsi:type="xsd:int">998</subID>
            <subDownloadLink xsi:type="xsd:string"></subDownloadLink>
            <subLang xsi:type="xsd:string">eng</subLang>
            <subName xsi:type="xsd:string">empty.srt</subName>
          </item>`))
	return `<?xml version="1.0" encoding="UTF-8"?>
<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/" xmlns:ns1="http://api.bsplayer-subtitles.com/v1.php" xmlns:SOAP-ENC="http://schemas.xmlsoap.org/soap/encoding/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <SOAP-ENV:Body>
    <ns1:searchSubtitlesResponse>
      <return xsi:type="ns1:SearchResult">
        <result xsi:type="ns1:SubtitlesResult">
          <result xsi:type="xsd:string">200</result>
          <status xsi:type="xsd:string">OK</status>
          <data xsi:type="xsd:string">1</data>
        </result>
        <data SOAP-ENC:arrayType="ns1:SubtitleData[4]" xsi:type="ns1:ArrayOfSubtitleData">` + items.String() + `</data>
      </return>
    </ns1:searchSubtitlesResponse>
  </SOAP-ENV:Body>
</SOAP-ENV:Envelope>`
}

const bsplayerEmptySearchXML = `<?xml version="1.0" encoding="UTF-8"?>
<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/" xmlns:ns1="http://api.bsplayer-subtitles.com/v1.php">
  <SOAP-ENV:Body>
    <ns1:searchSubtitlesResponse>
      <return xsi:type="ns1:SearchResult">
        <result xsi:type="ns1:SubtitlesResult">
          <status xsi:type="xsd:string">OK</status>
          <data xsi:type="xsd:string">0</data>
        </result>
        <data />
      </return>
    </ns1:searchSubtitlesResponse>
  </SOAP-ENV:Body>
</SOAP-ENV:Envelope>`

func gzipData(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBSPlayerProviderSearchFlowAndDownload(t *testing.T) {
	cp1251, err := charmap.Windows1251.NewEncoder().Bytes([]byte("1\n00:00:01,000 --> 00:00:02,000\nПривет от BSPlayer\n"))
	if err != nil {
		t.Fatal(err)
	}
	gzipSRT := gzipData(t, cp1251)
	var mu sync.Mutex
	var calls []string
	var searchBody, searchAction, loginBody, downloadUA string
	var srvURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		action := r.Header.Get("SOAPAction")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1.php" && strings.Contains(action, "#logIn"):
			calls = append(calls, "logIn")
			loginBody = string(raw)
			_, _ = io.WriteString(w, bsplayerLoginXML)
		case r.Method == http.MethodPost && r.URL.Path == "/v1.php" && strings.Contains(action, "#searchSubtitles"):
			calls = append(calls, "searchSubtitles")
			searchBody = string(raw)
			searchAction = action
			_, _ = io.WriteString(w, bsplayerSearchXML(srvURL, true, true))
		case r.Method == http.MethodPost && r.URL.Path == "/v1.php" && strings.Contains(action, "#logOut"):
			calls = append(calls, "logOut")
			_, _ = io.WriteString(w, bsplayerLogoutXML)
		case r.Method == http.MethodGet && r.URL.Path == "/download/file/123":
			downloadUA = r.Header.Get("User-Agent")
			_, _ = w.Write(gzipSRT)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	srvURL = server.URL

	// Base URL without path gets normalized to /v1.php.
	provider, err := NewBSPlayerProvider(BSPlayerOptions{ID: "bsplayer", BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if provider.ID() != "bsplayer" {
		t.Fatalf("ID = %q", provider.ID())
	}
	cands, err := provider.Search(context.Background(), Query{
		Title: "Example Movie", Year: 2024, IMDBID: "tt1234567",
		VideoHash: "0000000000000000", FileSize: 123456789, Language: "en",
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if strings.Join(calls, ",") != "logIn,searchSubtitles,logOut" {
		t.Fatalf("SOAP call order = %v", calls)
	}
	if !strings.Contains(loginBody, "<AppID>BSPlayer v2.67</AppID>") {
		t.Fatalf("login body missing AppID: %s", loginBody)
	}
	for _, want := range []string{
		"<handle>token-value</handle>", "<movieHash>0000000000000000</movieHash>",
		"<movieSize>123456789</movieSize>", "<languageId>eng</languageId>", "<imdbId>tt1234567</imdbId>",
	} {
		if !strings.Contains(searchBody, want) {
			t.Fatalf("search body missing %q: %s", want, searchBody)
		}
	}
	if !strings.Contains(searchAction, "#searchSubtitles") {
		t.Fatalf("SOAPAction = %q", searchAction)
	}
	if len(cands) != 1 {
		t.Fatalf("candidates = %d, want 1 (evil + empty skipped, rus filtered): %+v", len(cands), cands)
	}
	c := cands[0]
	if c.ID != "bsplayer:1056176" || c.Source != "bsplayer" || c.Language != "en" || c.LanguageName != "Английский" ||
		c.ReleaseName != "Example.Movie.2024.WEB-DL.srt" || c.FileName != "Example.Movie.2024.WEB-DL.srt" ||
		c.ReleaseFormat != "srt" || c.DownloadURL != server.URL+"/download/file/123" || c.Hash != "0000000000000000" {
		t.Fatalf("unexpected candidate: %+v", c)
	}
	raw, err := provider.DownloadCandidate(context.Background(), c, false, 1<<20)
	if err != nil {
		t.Fatalf("DownloadCandidate: %v", err)
	}
	if !strings.Contains(string(raw), "Привет от BSPlayer") {
		t.Fatalf("gzip/CP1251 download not decoded: %q", raw)
	}
	if downloadUA != "Mozilla/4.0 (compatible; Synapse)" {
		t.Fatalf("download UA = %q", downloadUA)
	}

	// Russian request maps to rus and filters results by language.
	calls = nil
	ruCands, err := provider.Search(context.Background(), Query{
		VideoHash: "0000000000000000", FileSize: 123456789, Language: "ru",
	})
	if err != nil || len(ruCands) != 1 || ruCands[0].Language != "ru" || ruCands[0].ID != "bsplayer:2077000" {
		t.Fatalf("ru search = %+v, %v", ruCands, err)
	}
	if !strings.Contains(searchBody, "<languageId>rus</languageId>") || !strings.Contains(searchBody, "<imdbId>*</imdbId>") {
		t.Fatalf("ru request body = %s", searchBody)
	}
}

func TestBSPlayerProviderValidationErrorsAndRetries(t *testing.T) {
	var mu sync.Mutex
	postCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		postCalls++
		action := r.Header.Get("SOAPAction")
		switch {
		case strings.Contains(action, "#logIn"):
			_, _ = io.WriteString(w, bsplayerLoginXML)
		case strings.Contains(action, "#searchSubtitles"):
			_, _ = io.WriteString(w, bsplayerEmptySearchXML)
		default:
			_, _ = io.WriteString(w, bsplayerLogoutXML)
		}
	}))
	defer server.Close()
	provider, err := NewBSPlayerProvider(BSPlayerOptions{BaseURL: server.URL + "/v1.php", HTTPClient: server.Client(), AllowPrivate: true, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	// Missing hash/size returns empty without network calls.
	if cands, err := provider.Search(context.Background(), Query{Language: "en"}); err != nil || len(cands) != 0 {
		t.Fatalf("missing hash = %+v, %v", cands, err)
	}
	if cands, err := provider.Search(context.Background(), Query{VideoHash: "abcd"}); err != nil || len(cands) != 0 {
		t.Fatalf("missing size = %+v, %v", cands, err)
	}
	if postCalls != 0 {
		t.Fatalf("no network calls expected without hash/size, got %d", postCalls)
	}
	if cands, err := provider.Search(context.Background(), Query{VideoHash: "abcd", FileSize: 10, Language: "xx"}); err != nil || len(cands) != 0 {
		t.Fatalf("unsupported language = %+v, %v", cands, err)
	}
	if postCalls != 0 {
		t.Fatalf("unsupported language must not call network, got %d", postCalls)
	}
	// Empty search result.
	if cands, err := provider.Search(context.Background(), Query{VideoHash: "abcd", FileSize: 10, Language: "en"}); err != nil || len(cands) != 0 {
		t.Fatalf("empty search = %+v, %v", cands, err)
	}

	// Malformed XML.
	malformed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := r.Header.Get("SOAPAction")
		if strings.Contains(action, "#logIn") {
			_, _ = io.WriteString(w, bsplayerLoginXML)
			return
		}
		_, _ = io.WriteString(w, `<broken`)
	}))
	defer malformed.Close()
	malformedProvider, err := NewBSPlayerProvider(BSPlayerOptions{BaseURL: malformed.URL, HTTPClient: malformed.Client(), AllowPrivate: true, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := malformedProvider.Search(context.Background(), Query{VideoHash: "abcd", FileSize: 10, Language: "en"}); err == nil || !strings.Contains(err.Error(), "XML") {
		t.Fatalf("malformed XML error = %v", err)
	}

	// Login failure status.
	loginFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<SOAP-ENV:Envelope><SOAP-ENV:Body><ns1:logInResponse><return><status>ERROR</status><data></data></return></ns1:logInResponse></SOAP-ENV:Body></SOAP-ENV:Envelope>`)
	}))
	defer loginFail.Close()
	loginFailProvider, err := NewBSPlayerProvider(BSPlayerOptions{BaseURL: loginFail.URL, HTTPClient: loginFail.Client(), AllowPrivate: true, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loginFailProvider.Search(context.Background(), Query{VideoHash: "abcd", FileSize: 10, Language: "en"}); err == nil || !strings.Contains(err.Error(), "вход") {
		t.Fatalf("login failure error = %v", err)
	}

	// HTTP 500 retries 3 times then fails.
	var attempts int
	retryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		attempts++
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer retryServer.Close()
	retryProvider, err := NewBSPlayerProvider(BSPlayerOptions{BaseURL: retryServer.URL, HTTPClient: retryServer.Client(), AllowPrivate: true, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := retryProvider.Search(context.Background(), Query{VideoHash: "abcd", FileSize: 10, Language: "en"}); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("retry error = %v", err)
	}
	mu.Lock()
	gotAttempts := attempts
	mu.Unlock()
	if gotAttempts != bsplayerRetryAttempts {
		t.Fatalf("retry attempts = %d, want %d", gotAttempts, bsplayerRetryAttempts)
	}

	// HTTP 403 does not retry.
	var forbiddenAttempts int
	forbiddenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		forbiddenAttempts++
		mu.Unlock()
		w.WriteHeader(http.StatusForbidden)
	}))
	defer forbiddenServer.Close()
	forbiddenProvider, err := NewBSPlayerProvider(BSPlayerOptions{BaseURL: forbiddenServer.URL, HTTPClient: forbiddenServer.Client(), AllowPrivate: true, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := forbiddenProvider.Search(context.Background(), Query{VideoHash: "abcd", FileSize: 10, Language: "en"}); err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("403 error = %v", err)
	}
	mu.Lock()
	gotForbidden := forbiddenAttempts
	mu.Unlock()
	if gotForbidden != 1 {
		t.Fatalf("403 attempts = %d, want 1", gotForbidden)
	}

	// Constructor and host validation.
	if _, err := NewBSPlayerProvider(BSPlayerOptions{BaseURL: "http://127.0.0.1:1234"}); err == nil {
		t.Fatal("private base URL must be rejected")
	}
	publicProvider, err := NewBSPlayerProvider(BSPlayerOptions{BaseURL: "http://s1.api.bsplayer-subtitles.com/v1.php"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := publicProvider.DownloadCandidate(context.Background(), Candidate{DownloadURL: "https://evil.example/file"}, false, 1<<20); err == nil || !strings.Contains(err.Error(), "вне домена") {
		t.Fatalf("external download host error = %v", err)
	}
}
