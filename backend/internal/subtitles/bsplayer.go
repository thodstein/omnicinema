// Адаптировано из LavX/bazarr-provider-catalog (providers/bsplayer/provider.py,
// MIT): SOAP API BSPlayer (logIn → searchSubtitles → logOut), поиск по
// movieHash+movieSize, gzip-загрузка субтитров с UA Synapse.
package subtitles

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

const (
	bsplayerDefaultID        = "bsplayer"
	bsplayerDefaultUserAgent = "BSPlayer/2.x (1022.12360)"
	bsplayerDownloadUA       = "Mozilla/4.0 (compatible; Synapse)"
	bsplayerSOAPNamespace    = "http://api.bsplayer-subtitles.com/v1.php"
	bsplayerDefaultRetryWait = 500 * time.Millisecond
	bsplayerRetryAttempts    = 3
	bsplayerMaxResults       = 80
)

// BSPlayerOptions configures the BSPlayer SOAP subtitle provider.
type BSPlayerOptions struct {
	ID           string
	BaseURL      string
	HTTPClient   *http.Client
	AllowPrivate bool
	MaxBodyBytes int64
	RetryDelay   time.Duration
	UserAgent    string
}

// BSPlayerProvider queries the BSPlayer subtitles SOAP service. BSPlayer only
// answers when the query carries a video hash and file size; without them
// Search returns an empty list (and performs no network calls).
type BSPlayerProvider struct {
	id           string
	baseURL      string
	httpClient   *http.Client
	allowPrivate bool
	maxBodyBytes int64
	retryDelay   time.Duration
	userAgent    string
	downloadUA   string
}

var _ Provider = (*BSPlayerProvider)(nil)
var _ CandidateDownloader = (*BSPlayerProvider)(nil)

var bsplayerRequestLangCodes = map[string]string{
	"ar": "ara", "bg": "bul", "cs": "cze", "da": "dan", "de": "ger", "el": "gre",
	"en": "eng", "fi": "fin", "fr": "fre", "hu": "hun", "it": "ita", "ja": "jpn",
	"ko": "kor", "nl": "dut", "pl": "pol", "pt": "por", "ro": "rum", "ru": "rus",
	"es": "spa", "sv": "swe", "tr": "tur", "uk": "ukr", "zh": "chi",
}

var bsplayerSubtitleFormats = map[string]bool{
	"srt": true, "ass": true, "ssa": true, "sub": true, "vtt": true, "txt": true,
}

// NewBSPlayerProvider validates options and builds the provider.
func NewBSPlayerProvider(opts BSPlayerOptions) (*BSPlayerProvider, error) {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = bsplayerDefaultID
	}
	baseURL := strings.TrimSpace(opts.BaseURL)
	if baseURL == "" {
		return nil, errors.New("провайдер субтитров: base_url не задан")
	}
	if parsed, err := url.Parse(baseURL); err == nil &&
		(parsed.Path == "" || parsed.Path == "/") {
		baseURL = strings.TrimRight(baseURL, "/") + "/v1.php"
	}
	if err := validateRemoteURL(baseURL, opts.AllowPrivate); err != nil {
		return nil, fmt.Errorf("провайдер субтитров %s: %w", id, err)
	}
	maxBody := opts.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = 4 << 20
	}
	retryDelay := opts.RetryDelay
	if retryDelay <= 0 {
		retryDelay = bsplayerDefaultRetryWait
	} else if retryDelay > 5*time.Second {
		retryDelay = 5 * time.Second
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = bsplayerDefaultUserAgent
	}
	return &BSPlayerProvider{
		id:           id,
		baseURL:      baseURL,
		httpClient:   newProviderClient(opts.HTTPClient, opts.AllowPrivate),
		allowPrivate: opts.AllowPrivate,
		maxBodyBytes: maxBody,
		retryDelay:   retryDelay,
		userAgent:    userAgent,
		downloadUA:   bsplayerDownloadUA,
	}, nil
}

// ID implements Provider.
func (p *BSPlayerProvider) ID() string { return p.id }

// Search implements Provider.
func (p *BSPlayerProvider) Search(ctx context.Context, q Query) ([]Candidate, error) {
	hash := normalizeHashValue(q.VideoHash)
	if hash == "" || q.FileSize <= 0 {
		return []Candidate{}, nil
	}
	langCode := NormalizeLanguage(q.Language)
	if langCode == "" {
		langCode = "ru"
	}
	requestLang, ok := bsplayerRequestLangCodes[langCode]
	if !ok {
		return []Candidate{}, nil
	}
	imdb := strings.TrimSpace(strings.ToLower(q.IMDBID))
	if !imdbPattern.MatchString(imdb) {
		imdb = "*"
	}
	token, err := p.login(ctx)
	if err != nil {
		return nil, err
	}
	params := xmlEscape(token)
	var searchBody []byte
	var searchErr error
	{
		inner := "<handle>" + xmlEscape(token) + "</handle>" +
			"<movieHash>" + xmlEscape(q.VideoHash) + "</movieHash>" +
			"<movieSize>" + fmt.Sprintf("%d", q.FileSize) + "</movieSize>" +
			"<languageId>" + xmlEscape(requestLang) + "</languageId>" +
			"<imdbId>" + xmlEscape(imdb) + "</imdbId>"
		searchBody, searchErr = p.soapCall(ctx, "searchSubtitles", inner)
	}
	p.logout(ctx, params)
	if searchErr != nil {
		return nil, searchErr
	}
	items, err := parseBSPlayerSearchResponse(searchBody)
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: %w", p.id, err)
	}
	candidates := make([]Candidate, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		downloadURL := strings.TrimSpace(item.downloadURL)
		if item.subID == "" || downloadURL == "" || item.languageCode == "" {
			continue
		}
		if !strings.EqualFold(item.languageCode, requestLang) && NormalizeLanguage(item.languageCode) != langCode {
			continue
		}
		if !p.downloadHostAllowed(downloadURL) {
			continue
		}
		if err := validateRemoteURL(downloadURL, p.allowPrivate); err != nil {
			continue
		}
		if seen[item.subID] {
			continue
		}
		seen[item.subID] = true
		filename := strings.TrimSpace(item.filename)
		format := strings.ToLower(strings.TrimSpace(item.format))
		if filename == "" {
			if format == "" {
				format = "srt"
			}
			filename = fmt.Sprintf("bsplayer-%s.%s", item.subID, format)
		}
		if format == "" || !bsplayerSubtitleFormats[format] {
			format = bsplayerFormatFromFilename(filename)
		}
		candidate := Candidate{
			ID:            p.id + ":" + item.subID,
			Source:        p.id,
			Language:      langCode,
			LanguageRaw:   strings.TrimSpace(item.languageCode),
			LanguageName:  LanguageLabel(langCode),
			ReleaseName:   filename,
			FileName:      filename,
			ReleaseFormat: format,
			DownloadURL:   downloadURL,
			Hash:          hash,
		}
		if q.Season > 0 && q.Episode > 0 {
			candidate.Season = q.Season
			candidate.Episode = q.Episode
		}
		candidate.score = candidateScore(candidate)
		candidates = append(candidates, candidate)
	}
	SortCandidates(candidates)
	if len(candidates) > bsplayerMaxResults {
		candidates = candidates[:bsplayerMaxResults]
	}
	if candidates == nil {
		candidates = []Candidate{}
	}
	return candidates, nil
}

// DownloadCandidate implements CandidateDownloader: BSPlayer download links
// require the legacy Synapse UA and usually serve gzip-compressed SRT.
func (p *BSPlayerProvider) DownloadCandidate(ctx context.Context, candidate Candidate, allowPrivate bool, maxBytes int64) ([]byte, error) {
	_ = allowPrivate
	rawURL := strings.TrimSpace(candidate.DownloadURL)
	if err := validateRemoteURL(rawURL, p.allowPrivate); err != nil {
		return nil, fmt.Errorf("субтитры %s: %w", p.id, err)
	}
	if !p.downloadHostAllowed(rawURL) && !p.allowPrivate {
		return nil, fmt.Errorf("субтитры %s: ссылка скачивания вне домена BSPlayer", p.id)
	}
	resp, err := doProviderRequest(ctx, p.httpClient, providerRequest{
		URL: rawURL,
		Headers: map[string]string{
			"Accept": "*/*",
		},
		MaxBytes:  maxArchiveDownloadBytes,
		UserAgent: p.downloadUA,
		Timeout:   30 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: загрузка: %w", p.id, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("субтитры %s: загрузка HTTP 404", p.id)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("субтитры %s: загрузка HTTP %d", p.id, resp.StatusCode)
	}
	body := resp.Body
	if len(body) == 0 {
		return nil, fmt.Errorf("субтитры %s: пустой ответ загрузки", p.id)
	}
	limit := subtitleDownloadLimit(maxBytes)
	if len(body) >= 2 && body[0] == 0x1f && body[1] == 0x8b {
		unpacked, gunzipErr := gunzipLimited(body, limit)
		if gunzipErr != nil {
			return nil, fmt.Errorf("субтитры %s: %w", p.id, gunzipErr)
		}
		body = unpacked
	}
	if isZipArchive(body) {
		extracted, _, zipErr := ExtractSubtitleFromZip(body, ZipSelectOptions{
			MaxBytes: limit,
			Season:   candidate.Season,
			Episode:  candidate.Episode,
		})
		if zipErr != nil {
			return nil, fmt.Errorf("субтитры %s: %w", p.id, zipErr)
		}
		body = extracted
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("субтитры %s: файл больше лимита %d байт", p.id, limit)
	}
	decoded := []byte(decodeProviderText(body, candidate.Encoding))
	if len(decoded) == 0 {
		return nil, fmt.Errorf("субтитры %s: пустой файл субтитров", p.id)
	}
	if int64(len(decoded)) > limit {
		return nil, fmt.Errorf("субтитры %s: файл больше лимита %d байт", p.id, limit)
	}
	return decoded, nil
}

func (p *BSPlayerProvider) downloadHostAllowed(rawURL string) bool {
	if sameHost(rawURL, p.baseURL) {
		return true
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "bsplayer-subtitles.com" || strings.HasSuffix(host, ".bsplayer-subtitles.com")
}

func (p *BSPlayerProvider) login(ctx context.Context) (string, error) {
	body, err := p.soapCall(ctx, "logIn", "<username></username><password></password><AppID>BSPlayer v2.67</AppID>")
	if err != nil {
		return "", err
	}
	token, err := parseBSPlayerLoginToken(body)
	if err != nil {
		return "", fmt.Errorf("субтитры %s: %w", p.id, err)
	}
	return token, nil
}

func (p *BSPlayerProvider) logout(ctx context.Context, handleXML string) {
	_, _ = p.soapCall(ctx, "logOut", "<handle>"+handleXML+"</handle>")
}

func (p *BSPlayerProvider) soapCall(ctx context.Context, funcName, paramsXML string) ([]byte, error) {
	envelope := soapEnvelope(funcName, paramsXML)
	var lastErr error
	for attempt := 1; attempt <= bsplayerRetryAttempts; attempt++ {
		resp, err := doProviderRequest(ctx, p.httpClient, providerRequest{
			Method: http.MethodPost,
			URL:    p.baseURL,
			Headers: map[string]string{
				"Accept":       "text/xml",
				"Content-Type": "text/xml; charset=utf-8",
				"SOAPAction":   `"` + bsplayerSOAPNamespace + "#" + funcName + `"`,
			},
			Body:      []byte(envelope),
			MaxBytes:  p.maxBodyBytes,
			UserAgent: p.userAgent,
		})
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				if len(resp.Body) == 0 {
					return nil, fmt.Errorf("субтитры %s: пустой SOAP-ответ", p.id)
				}
				return resp.Body, nil
			}
			if !bsplayerRetryableStatus(resp.StatusCode) {
				return nil, fmt.Errorf("субтитры %s: HTTP %d", p.id, resp.StatusCode)
			}
			lastErr = fmt.Errorf("субтитры %s: HTTP %d", p.id, resp.StatusCode)
		} else {
			lastErr = fmt.Errorf("субтитры %s: %w", p.id, err)
		}
		if attempt == bsplayerRetryAttempts {
			break
		}
		delay := p.retryDelay * time.Duration(1<<(attempt-1))
		if delay > 8*time.Second {
			delay = 8 * time.Second
		}
		if waitErr := waitForRetry(ctx, delay); waitErr != nil {
			return nil, fmt.Errorf("субтитры %s: %w", p.id, waitErr)
		}
	}
	return nil, lastErr
}

func bsplayerRetryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func soapEnvelope(funcName, paramsXML string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/" `)
	b.WriteString(`xmlns:SOAP-ENC="http://schemas.xmlsoap.org/soap/encoding/" `)
	b.WriteString(`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" `)
	b.WriteString(`xmlns:xsd="http://www.w3.org/2001/XMLSchema" `)
	b.WriteString(`xmlns:ns1="` + bsplayerSOAPNamespace + `">`)
	b.WriteString(`<SOAP-ENV:Body SOAP-ENV:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">`)
	b.WriteString(`<ns1:` + funcName + `>` + paramsXML + `</ns1:` + funcName + `>`)
	b.WriteString(`</SOAP-ENV:Body></SOAP-ENV:Envelope>`)
	return b.String()
}

func xmlEscape(value string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(value))
	return buf.String()
}

type soapNode struct {
	XMLName  xml.Name
	Text     string     `xml:",chardata"`
	Children []soapNode `xml:",any"`
}

func parseSOAPTree(body []byte) (*soapNode, error) {
	var root soapNode
	if err := xml.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("некорректный XML: %w", err)
	}
	return &root, nil
}

func findFirstSOAPNode(node *soapNode, name string) *soapNode {
	if node == nil {
		return nil
	}
	if strings.EqualFold(node.XMLName.Local, name) {
		return node
	}
	for i := range node.Children {
		if found := findFirstSOAPNode(&node.Children[i], name); found != nil {
			return found
		}
	}
	return nil
}

func firstSOAPChild(node *soapNode, name string) *soapNode {
	if node == nil {
		return nil
	}
	for i := range node.Children {
		if strings.EqualFold(node.Children[i].XMLName.Local, name) {
			return &node.Children[i]
		}
	}
	return nil
}

func firstSOAPText(node *soapNode, name string) string {
	child := firstSOAPChild(node, name)
	if child == nil {
		return ""
	}
	return strings.TrimSpace(htmlUnescapeString(child.Text))
}

// parseBSPlayerLoginToken extracts the session token from the logIn SOAP
// response. The API wraps results in a <return> node with <status> and <data>.
func parseBSPlayerLoginToken(body []byte) (string, error) {
	root, err := parseSOAPTree(body)
	if err != nil {
		return "", err
	}
	for _, ret := range collectSOAPNodes(root, "return") {
		if !strings.EqualFold(firstSOAPText(ret, "status"), "OK") {
			continue
		}
		if token := firstSOAPText(ret, "data"); token != "" {
			return token, nil
		}
	}
	return "", errors.New("BSPlayer: ошибка входа (нет токена)")
}

func collectSOAPNodes(node *soapNode, name string) []*soapNode {
	if node == nil {
		return nil
	}
	var out []*soapNode
	var walk func(n *soapNode)
	walk = func(n *soapNode) {
		if strings.EqualFold(n.XMLName.Local, name) {
			out = append(out, n)
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(node)
	return out
}

type bsplayerSearchItem struct {
	subID        string
	downloadURL  string
	languageCode string
	filename     string
	format       string
}

// parseBSPlayerSearchResponse parses searchSubtitles SOAP XML. A non-OK
// result status returns an empty slice (not an error), matching the provider
// contract (no subtitles found).
func parseBSPlayerSearchResponse(body []byte) ([]bsplayerSearchItem, error) {
	root, err := parseSOAPTree(body)
	if err != nil {
		return nil, err
	}
	ret := findFirstSOAPNode(root, "return")
	if ret == nil {
		return []bsplayerSearchItem{}, nil
	}
	if resultNode := firstSOAPChild(ret, "result"); resultNode != nil {
		if status := firstSOAPText(resultNode, "status"); status != "" && !strings.EqualFold(status, "OK") {
			return []bsplayerSearchItem{}, nil
		}
	}
	dataNode := firstSOAPChild(ret, "data")
	if dataNode == nil {
		return []bsplayerSearchItem{}, nil
	}
	items := make([]bsplayerSearchItem, 0)
	for i := range dataNode.Children {
		itemNode := &dataNode.Children[i]
		if !strings.EqualFold(itemNode.XMLName.Local, "item") {
			continue
		}
		items = append(items, bsplayerSearchItem{
			subID:        firstSOAPText(itemNode, "subID"),
			downloadURL:  firstSOAPText(itemNode, "subDownloadLink"),
			languageCode: firstSOAPText(itemNode, "subLang"),
			filename:     firstSOAPText(itemNode, "subName"),
			format:       firstSOAPText(itemNode, "subFormat"),
		})
	}
	return items, nil
}

func bsplayerFormatFromFilename(filename string) string {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(strings.TrimSpace(filename))), ".")
	if bsplayerSubtitleFormats[ext] {
		return ext
	}
	return "srt"
}
