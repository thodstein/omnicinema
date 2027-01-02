// Адаптировано из trinity-aml/jacred-go (GPL-3.0):
//
//	core/torrent_bencode.go — извлечение info-hash, имени и announce-списка из .torrent;
//	core/cp1251.go — декодирование Windows-1251 страниц и кодирование поисковых запросов;
//	cron/* — HTML/JSON-разбор карточек трекеров (rutor, megapeer, selezen, aniliberty,
//	anidub, anistar, anifilm).
//
// Оригинал: https://github.com/trinity-aml/jacred-go (GPL-3.0).
//
// Файл содержит реестр прямых торрент-поисковиков (`direct_<name>`), общие
// HTTP/кодировочные/парсинговые помощники и разбор .torrent (bencode → magnet).
package torrents

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	// directUserAgent — браузерный User-Agent: трекеры (в т.ч. за Cloudflare)
	// отдают гостевые страницы браузеру, а не техническому клиенту.
	directUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	// directMaxResults — предел результатов одного прямого трекера.
	directMaxResults = 50
	// directDetailLimit — сколько верхних результатов обогащается magnet-ссылкой
	// (второй запрос на карточку) у многошаговых трекеров.
	directDetailLimit = 10
	// directDetailConcurrency — параллелизм запросов карточек.
	directDetailConcurrency = 6
)

// directTrackerSpec описывает один прямой торрент-поисковик в реестре.
type directTrackerSpec struct {
	name      string
	defaultID string
	build     func(baseURL, id string, httpClient *http.Client) Searcher
}

// directTrackerRegistry — поддерживаемые типы `direct_<name>`.
//
// Пустая выдача каждого поисковика — успешный пустой срез с nil-ошибкой, как у
// KnabenClient/TorrentsCSVClient (пакет streams импортирует torrents, поэтому
// ссылаться на streams.ErrNoMatch из этого пакета невозможно — импортный цикл).
var directTrackerRegistry = []directTrackerSpec{
	{name: "anidub", defaultID: "direct_anidub", build: newDirectAnidubClient},
	{name: "anifilm", defaultID: "direct_anifilm", build: newDirectAnifilmClient},
	{name: "aniliberty", defaultID: "direct_aniliberty", build: newDirectAnilibertyClient},
	{name: "anistar", defaultID: "direct_anistar", build: newDirectAnistarClient},
	{name: "megapeer", defaultID: "direct_megapeer", build: newDirectMegapeerClient},
	{name: "rutor", defaultID: "direct_rutor", build: newDirectRutorClient},
	{name: "selezen", defaultID: "direct_selezen", build: newDirectSelezenClient},
}

// SupportedDirectTrackers returns the tracker names accepted by
// NewDirectTracker (without the "direct_" prefix), sorted alphabetically.
func SupportedDirectTrackers() []string {
	names := make([]string, 0, len(directTrackerRegistry))
	for _, spec := range directTrackerRegistry {
		names = append(names, spec.name)
	}
	sort.Strings(names)
	return names
}

// NewDirectTracker builds a direct torrent searcher by tracker name (e.g.
// "rutor"; an optional "direct_" prefix is tolerated). id becomes the
// aggregator ID returned by ID() and defaults to "direct_<name>" when empty.
// Unknown tracker names return (nil, false).
func NewDirectTracker(name, baseURL, id string, httpClient *http.Client) (Searcher, bool) {
	normalized := strings.ToLower(strings.TrimSpace(name))
	normalized = strings.TrimPrefix(normalized, "direct_")
	normalized = strings.TrimSpace(normalized)
	for _, spec := range directTrackerRegistry {
		if spec.name != normalized {
			continue
		}
		id = strings.TrimSpace(id)
		if id == "" {
			id = spec.defaultID
		}
		return spec.build(strings.TrimSpace(baseURL), id, httpClient), true
	}
	return nil, false
}

// directBase — общая часть клиентов: адрес, ID агрегатора, имя трекера и
// HTTP-клиент с redirect-guard и cookie jar (сессии/301 трекеров).
type directBase struct {
	baseURL string
	id      string
	tracker string
	http    *http.Client
}

func newDirectBase(baseURL, id, tracker string, httpClient *http.Client) directBase {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	clone := *httpClient
	if clone.Jar == nil {
		if jar, err := cookiejar.New(nil); err == nil {
			clone.Jar = jar
		}
	}
	return directBase{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:      strings.TrimSpace(id),
		tracker: strings.TrimSpace(tracker),
		http:    transport.NewRedirectGuardedClient(&clone),
	}
}

// ID implements Searcher.
func (b directBase) ID() string { return b.id }

// directGet выполняет GET с браузерными заголовками, ограничивает тело
// ответа и превращает не-200/Cloudflare-челлендж в явную ошибку без повторов.
func directGet(ctx context.Context, client *http.Client, label, rawURL string, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, transport.SafeNetworkError(err))
	}
	req.Header.Set("User-Agent", directUserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := readLimitedBody(resp, label)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		if directLooksLikeCloudflare(body) {
			return nil, fmt.Errorf("%s: HTTP %d (Cloudflare challenge)", label, resp.StatusCode)
		}
		return nil, fmt.Errorf("%s: HTTP %d", label, resp.StatusCode)
	}
	if directLooksLikeCloudflare(body) {
		return nil, fmt.Errorf("%s: Cloudflare challenge", label)
	}
	return body, nil
}

// directLooksLikeCloudflare распознаёт страницу-челлендж Cloudflare (без
// ложных срабатываний на обычные страницы, где подключён CF-скрипт).
func directLooksLikeCloudflare(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	probe := body
	if len(probe) > 64<<10 {
		probe = probe[:64<<10]
	}
	lower := strings.ToLower(string(probe))
	return strings.Contains(lower, "cf_chl_opt") ||
		strings.Contains(lower, "just a moment...") ||
		strings.Contains(lower, "attention required! | cloudflare") ||
		strings.Contains(lower, "cf-browser-verification") ||
		strings.Contains(lower, "/cdn-cgi/challenge-platform/h/")
}

// directDecodeWindows1251 декодирует Windows-1251 в UTF-8 (golang.org/x/text).
func directDecodeWindows1251(data []byte) string {
	decoded, err := charmap.Windows1251.NewDecoder().Bytes(data)
	if err != nil {
		return string(data)
	}
	return string(decoded)
}

// directDecodePage возвращает UTF-8 текст страницы: валидный UTF-8 как есть,
// иначе Windows-1251 (основной charset трекеров без явного UTF-8).
func directDecodePage(body []byte) string {
	if utf8.Valid(body) {
		return string(body)
	}
	return directDecodeWindows1251(body)
}

// directEncodeWindows1251Query кодирует поисковый запрос в Windows-1251 и
// percent-encoding для query-параметра CP1251-трекера (например, MegaPeer).
func directEncodeWindows1251Query(query string) (string, error) {
	encoded, err := charmap.Windows1251.NewEncoder().Bytes([]byte(query))
	if err != nil {
		return "", err
	}
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(encoded) * 3)
	for _, c := range encoded {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0f])
	}
	return b.String(), nil
}

var (
	directTagRE   = regexp.MustCompile(`(?s)<[^>]+>`)
	directSpaceRE = regexp.MustCompile(`[\s\x{00A0}]+`)
)

// directCleanText убирает HTML-теги, раскрывает сущности и нормализует пробелы.
func directCleanText(raw string) string {
	text := html.UnescapeString(raw)
	text = directTagRE.ReplaceAllString(text, " ")
	text = directSpaceRE.ReplaceAllString(text, " ")
	return strings.TrimSpace(text)
}

// directFirstGroup возвращает указанную группу первого совпадения regexp
// (без HTML-очистки), обрезая пробелы; пустая строка при отсутствии совпадения.
func directFirstGroup(re *regexp.Regexp, s string, group int) string {
	m := re.FindStringSubmatch(s)
	if len(m) <= group {
		return ""
	}
	return strings.TrimSpace(m[group])
}

// directResolveSameHostURL резолвит относительную/абсолютную ссылку из HTML
// трекера и допускает только http(s) на тот же хост (или без www.), чтобы
// страница не могла перенаправить Hub на посторонний/внутренний адрес.
func directResolveSameHostURL(baseURL, raw string) string {
	raw = html.UnescapeString(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if ref.Scheme != "" && ref.Scheme != "http" && ref.Scheme != "https" {
		return ""
	}
	base, err := url.Parse(strings.TrimRight(baseURL, "/") + "/")
	if err != nil || base.Host == "" {
		return ""
	}
	resolved := base.ResolveReference(ref)
	if resolved.Scheme != "http" && resolved.Scheme != "https" {
		return ""
	}
	if !directSameHost(base.Host, resolved.Host) {
		return ""
	}
	return resolved.String()
}

func directSameHost(a, b string) bool {
	na := strings.ToLower(strings.TrimSpace(a))
	nb := strings.ToLower(strings.TrimSpace(b))
	if na == nb {
		return true
	}
	return strings.TrimPrefix(na, "www.") == strings.TrimPrefix(nb, "www.")
}

// directParseSizeBytes разбирает размер вида "265.94 GB", "426.6 Mb", "15.82
// Gb", "323.94 МБ" в байты (двоичные множители, как у трекеров).
func directParseSizeBytes(raw string) int64 {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\u00a0", " "))
	if raw == "" {
		return 0
	}
	m := directSizeRE.FindStringSubmatch(raw)
	if len(m) < 3 {
		return 0
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
	if err != nil || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	var mult float64
	switch strings.ToUpper(m[2]) {
	case "TB", "ТБ":
		mult = 1 << 40
	case "GB", "ГБ":
		mult = 1 << 30
	case "MB", "МБ":
		mult = 1 << 20
	case "KB", "КБ":
		mult = 1 << 10
	default:
		return 0
	}
	bytes := value * mult
	if math.IsNaN(bytes) || math.IsInf(bytes, 0) || bytes <= 0 || bytes >= float64(math.MaxInt64) {
		return 0
	}
	return int64(bytes)
}

var directSizeRE = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(TB|GB|MB|KB|ТБ|ГБ|МБ|КБ)`)

// directMagnetXLLength достаёт точный размер из параметра xl magnet-ссылки.
func directMagnetXLLength(magnet string) int64 {
	idx := strings.Index(strings.ToLower(magnet), "xl=")
	if idx < 0 {
		return 0
	}
	rest := magnet[idx+3:]
	if end := strings.IndexAny(rest, "&"); end >= 0 {
		rest = rest[:end]
	}
	n, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

var (
	directDateTokenRE = regexp.MustCompile(`[0-9]+:[0-9]{1,2}(?::[0-9]{1,2})?`)
	directDayTokenRE  = regexp.MustCompile(`^[0-9]{1,2}$`)
	directYearTokenRE = regexp.MustCompile(`^[0-9]{2}$|^[0-9]{4}$`)
)

// directParseTrackerDate нормализует дату трекера в RFC3339 UTC. Поддержаны
// ISO/RFC3339, DD.MM.YYYY, DD-MM-YYYY, YYYY-MM-DD HH:MM:SS, «09 Июл 26»,
// «5 апреля 2022 г., 0:18» и «10 декабря 2026 11:00». Неразобранное значение
// возвращается как есть (требование «ISO/RFC3339 или как найдено»).
func directParseTrackerDate(raw string) string {
	raw = directSpaceRE.ReplaceAllString(html.UnescapeString(strings.TrimSpace(raw)), " ")
	if raw == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	normalized := strings.ReplaceAll(raw, ",", " ")
	normalized = strings.ReplaceAll(normalized, "\u00a0", " ")
	normalized = directSpaceRE.ReplaceAllString(normalized, " ")
	tokens := make([]string, 0, 8)
	for _, token := range strings.Fields(normalized) {
		cleaned := strings.Trim(token, ".")
		if cleaned == "" || strings.EqualFold(cleaned, "г") {
			continue
		}
		tokens = append(tokens, cleaned)
	}
	if len(tokens) == 0 {
		return raw
	}
	joined := strings.Join(tokens, " ")
	for _, layout := range []string{
		"02.01.2006 15:04:05",
		"02.01.2006 15:04",
		"02.01.2006",
		"02-01-2006 15:04",
		"02-01-2006",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
		"02.01.06",
	} {
		if parsed, err := time.ParseInLocation(layout, joined, time.UTC); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	// Токенный разбор: день <месяц> год [время].
	for i := 1; i+1 < len(tokens); i++ {
		month := directMonthNumber(tokens[i])
		if month == 0 {
			continue
		}
		if !directDayTokenRE.MatchString(tokens[i-1]) || !directYearTokenRE.MatchString(tokens[i+1]) {
			continue
		}
		day, _ := strconv.Atoi(tokens[i-1])
		year, _ := strconv.Atoi(tokens[i+1])
		if year < 100 {
			year += 2000
		}
		hour, minute, second := 0, 0, 0
		if match := directDateTokenRE.FindString(joined); match != "" {
			parts := strings.Split(match, ":")
			if len(parts) >= 2 {
				hour, _ = strconv.Atoi(parts[0])
				minute, _ = strconv.Atoi(parts[1])
			}
			if len(parts) >= 3 {
				second, _ = strconv.Atoi(parts[2])
			}
		}
		if day < 1 || day > 31 || month < 1 || month > 12 {
			continue
		}
		parsed := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
		if parsed.Day() != day || int(parsed.Month()) != month {
			continue
		}
		return parsed.Format(time.RFC3339)
	}
	return raw
}

// directMonthNumber определяет номер месяца по русскому (в т.ч. родительный
// падеж) или английскому названию/сокращению.
func directMonthNumber(token string) int {
	t := strings.ToLower(strings.Trim(strings.TrimSpace(token), ". "))
	if t == "" {
		return 0
	}
	prefixes := []struct {
		prefix string
		month  int
	}{
		{"янв", 1}, {"фев", 2}, {"мар", 3}, {"апр", 4}, {"ма", 5},
		{"июн", 6}, {"июл", 7}, {"авг", 8}, {"сен", 9}, {"окт", 10},
		{"ноя", 11}, {"дек", 12},
		{"jan", 1}, {"feb", 2}, {"mar", 3}, {"apr", 4}, {"may", 5},
		{"jun", 6}, {"jul", 7}, {"aug", 8}, {"sep", 9}, {"oct", 10},
		{"nov", 11}, {"dec", 12},
	}
	for _, item := range prefixes {
		if strings.HasPrefix(t, item.prefix) {
			return item.month
		}
	}
	return 0
}

// directAtoi разбирает целое из текста (0 при ошибке) и отбрасывает
// отрицательные значения счётчиков.
func directAtoi(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// directParallel запускает fn для всех индексов 0..n-1 с ограничением
// параллелизма и ждёт завершения либо отмены контекста.
func directParallel(ctx context.Context, n, limit int, fn func(ctx context.Context, i int)) {
	if n <= 0 {
		return
	}
	if limit <= 0 {
		limit = 1
	}
	sem := make(chan struct{}, limit)
	done := make(chan struct{}, n)
	launched := 0
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			break
		}
		acquired := false
		select {
		case sem <- struct{}{}:
			acquired = true
		case <-ctx.Done():
		}
		if !acquired {
			break
		}
		if ctx.Err() != nil {
			<-sem
			break
		}
		launched++
		go func(i int) {
			defer func() {
				<-sem
				done <- struct{}{}
			}()
			if ctx.Err() != nil {
				return
			}
			fn(ctx, i)
		}(i)
	}
	for j := 0; j < launched; j++ {
		<-done
	}
}

// directDownloadTorrent скачивает .torrent по ссылке трекера и возвращает
// magnet-ссылку, info-hash и суммарный размер файлов.
func directDownloadTorrent(ctx context.Context, client *http.Client, label, rawURL, referer, fallbackName string) (magnet, hash string, totalLength int64, err error) {
	body, err := directGet(ctx, client, label, rawURL, map[string]string{
		"Accept":  "application/x-bittorrent,application/octet-stream;q=0.9,*/*;q=0.8",
		"Referer": referer,
	})
	if err != nil {
		return "", "", 0, err
	}
	magnet, hash, totalLength, err = directMagnetFromTorrentData(body, fallbackName)
	if err != nil {
		return "", "", 0, fmt.Errorf("%s: %w", label, err)
	}
	return magnet, hash, totalLength, nil
}

/* ------------------------------------------------------------------ bencode */

const directMaxBencodeDepth = 64

type directBencodeParser struct {
	data []byte
	pos  int
}

// directParseTorrentMeta разбирает bencode .torrent: возвращает сырые байты
// словаря info (для SHA-1 info-hash), имя, суммарный размер и announce-URL.
func directParseTorrentMeta(data []byte) (infoRaw []byte, name string, totalLength int64, announces []string, err error) {
	if len(data) == 0 {
		return nil, "", 0, nil, fmt.Errorf("пустой torrent-файл")
	}
	p := &directBencodeParser{data: data}
	if p.peek() != 'd' {
		return nil, "", 0, nil, fmt.Errorf("корневой элемент не словарь")
	}
	p.pos++
	for p.pos < len(p.data) && p.peek() != 'e' {
		keyRaw, keyErr := p.parseBytes()
		if keyErr != nil {
			return nil, "", 0, nil, keyErr
		}
		switch string(keyRaw) {
		case "announce":
			value, valueErr := p.parseBytes()
			if valueErr != nil {
				return nil, "", 0, nil, valueErr
			}
			announces = append(announces, string(value))
		case "announce-list":
			list, listErr := p.parseAnnounceList(0)
			if listErr != nil {
				return nil, "", 0, nil, listErr
			}
			announces = append(announces, list...)
		case "info":
			start := p.pos
			if skipErr := p.skipValue(0); skipErr != nil {
				return nil, "", 0, nil, skipErr
			}
			infoRaw = p.data[start:p.pos]
		default:
			if skipErr := p.skipValue(0); skipErr != nil {
				return nil, "", 0, nil, skipErr
			}
		}
	}
	if p.pos >= len(p.data) || p.peek() != 'e' {
		return nil, "", 0, nil, fmt.Errorf("незавершённый словарь")
	}
	if len(infoRaw) == 0 {
		return nil, "", 0, nil, fmt.Errorf("в torrent нет словаря info")
	}
	name, totalLength, err = directParseTorrentInfo(infoRaw)
	if err != nil {
		return nil, "", 0, nil, err
	}
	return infoRaw, name, totalLength, announces, nil
}

func directParseTorrentInfo(infoRaw []byte) (name string, totalLength int64, err error) {
	p := &directBencodeParser{data: infoRaw}
	if len(infoRaw) == 0 || p.peek() != 'd' {
		return "", 0, fmt.Errorf("info не словарь")
	}
	p.pos++
	var filesLength int64
	for p.pos < len(p.data) && p.peek() != 'e' {
		keyRaw, keyErr := p.parseBytes()
		if keyErr != nil {
			return "", 0, keyErr
		}
		switch string(keyRaw) {
		case "name":
			value, valueErr := p.parseBytes()
			if valueErr != nil {
				return "", 0, valueErr
			}
			name = string(value)
		case "name.utf-8":
			value, valueErr := p.parseBytes()
			if valueErr != nil {
				return "", 0, valueErr
			}
			if name == "" {
				name = string(value)
			}
		case "length":
			value, valueErr := p.parseInt64()
			if valueErr != nil {
				return "", 0, valueErr
			}
			if value > 0 {
				totalLength = value
			}
		case "files":
			sum, filesErr := p.parseFilesLength(0)
			if filesErr != nil {
				return "", 0, filesErr
			}
			filesLength = sum
		default:
			if skipErr := p.skipValue(0); skipErr != nil {
				return "", 0, skipErr
			}
		}
	}
	if totalLength == 0 && filesLength > 0 {
		totalLength = filesLength
	}
	return name, totalLength, nil
}

func (p *directBencodeParser) parseFilesLength(depth int) (int64, error) {
	if depth > directMaxBencodeDepth {
		return 0, fmt.Errorf("слишком глубокая вложенность bencode")
	}
	if p.peek() != 'l' {
		return 0, fmt.Errorf("files не список")
	}
	p.pos++
	var total int64
	for p.pos < len(p.data) && p.peek() != 'e' {
		if p.peek() != 'd' {
			if err := p.skipValue(depth + 1); err != nil {
				return 0, err
			}
			continue
		}
		p.pos++
		for p.pos < len(p.data) && p.peek() != 'e' {
			keyRaw, err := p.parseBytes()
			if err != nil {
				return 0, err
			}
			if string(keyRaw) == "length" {
				length, err := p.parseInt64()
				if err != nil {
					return 0, err
				}
				if length > 0 {
					total += length
				}
				continue
			}
			if err := p.skipValue(depth + 1); err != nil {
				return 0, err
			}
		}
		if p.pos >= len(p.data) || p.peek() != 'e' {
			return 0, fmt.Errorf("незавершённый элемент files")
		}
		p.pos++
	}
	if p.pos >= len(p.data) || p.peek() != 'e' {
		return 0, fmt.Errorf("незавершённый список files")
	}
	p.pos++
	return total, nil
}

func (p *directBencodeParser) parseAnnounceList(depth int) ([]string, error) {
	if depth > directMaxBencodeDepth {
		return nil, fmt.Errorf("слишком глубокая вложенность bencode")
	}
	if p.peek() != 'l' {
		// Некоторые трекеры (например, AniFilm) кладут в announce-list пустую
		// строку "0:" вместо списка — это не ошибка, просто нет анонсов.
		if err := p.skipValue(depth); err != nil {
			return nil, err
		}
		return nil, nil
	}
	p.pos++
	var out []string
	for p.pos < len(p.data) && p.peek() != 'e' {
		switch p.peek() {
		case 'l':
			nested, err := p.parseAnnounceList(depth + 1)
			if err != nil {
				return nil, err
			}
			out = append(out, nested...)
		case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			value, err := p.parseBytes()
			if err != nil {
				return nil, err
			}
			out = append(out, string(value))
		default:
			if err := p.skipValue(depth + 1); err != nil {
				return nil, err
			}
		}
	}
	if p.pos >= len(p.data) || p.peek() != 'e' {
		return nil, fmt.Errorf("незавершённый announce-list")
	}
	p.pos++
	return out, nil
}

func (p *directBencodeParser) peek() byte {
	if p.pos >= len(p.data) {
		return 0
	}
	return p.data[p.pos]
}

func (p *directBencodeParser) parseBytes() ([]byte, error) {
	start := p.pos
	for p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
		p.pos++
	}
	if p.pos == start || p.pos >= len(p.data) || p.data[p.pos] != ':' {
		return nil, fmt.Errorf("некорректная строка bencode")
	}
	length, err := strconv.Atoi(string(p.data[start:p.pos]))
	if err != nil || length < 0 {
		return nil, fmt.Errorf("некорректная длина строки bencode")
	}
	p.pos++ // ':'
	if length > len(p.data)-p.pos {
		return nil, fmt.Errorf("строка bencode выходит за границы данных")
	}
	value := p.data[p.pos : p.pos+length]
	p.pos += length
	return value, nil
}

func (p *directBencodeParser) parseInt64() (int64, error) {
	if p.peek() != 'i' {
		return 0, fmt.Errorf("ожидалось целое bencode")
	}
	p.pos++
	start := p.pos
	for p.pos < len(p.data) && p.data[p.pos] != 'e' {
		p.pos++
	}
	if p.pos >= len(p.data) {
		return 0, fmt.Errorf("незавершённое целое bencode")
	}
	value, err := strconv.ParseInt(string(p.data[start:p.pos]), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("некорректное целое bencode")
	}
	p.pos++ // 'e'
	return value, nil
}

func (p *directBencodeParser) skipValue(depth int) error {
	if depth > directMaxBencodeDepth {
		return fmt.Errorf("слишком глубокая вложенность bencode")
	}
	if p.pos >= len(p.data) {
		return fmt.Errorf("неожиданный конец bencode")
	}
	switch p.peek() {
	case 'i':
		_, err := p.parseInt64()
		return err
	case 'l':
		p.pos++
		for p.pos < len(p.data) && p.peek() != 'e' {
			if err := p.skipValue(depth + 1); err != nil {
				return err
			}
		}
		if p.pos >= len(p.data) {
			return fmt.Errorf("незавершённый список bencode")
		}
		p.pos++
		return nil
	case 'd':
		p.pos++
		for p.pos < len(p.data) && p.peek() != 'e' {
			if _, err := p.parseBytes(); err != nil {
				return err
			}
			if err := p.skipValue(depth + 1); err != nil {
				return err
			}
		}
		if p.pos >= len(p.data) {
			return fmt.Errorf("незавершённый словарь bencode")
		}
		p.pos++
		return nil
	default:
		if p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			_, err := p.parseBytes()
			return err
		}
		return fmt.Errorf("неизвестный тип bencode")
	}
}

// directMagnetFromTorrentData вычисляет info-hash (SHA-1 словаря info),
// суммарный размер и собирает magnet-ссылку с dn и announce-трекерами.
func directMagnetFromTorrentData(data []byte, fallbackName string) (magnet, hash string, totalLength int64, err error) {
	infoRaw, name, total, announces, err := directParseTorrentMeta(data)
	if err != nil {
		return "", "", 0, err
	}
	sum := sha1.Sum(infoRaw)
	hash = hex.EncodeToString(sum[:])
	if strings.TrimSpace(name) == "" {
		name = strings.TrimSpace(fallbackName)
	}
	parts := []string{"magnet:?xt=urn:btih:" + hash}
	if name != "" {
		parts = append(parts, "dn="+url.QueryEscape(name))
	}
	seen := make(map[string]bool, len(announces))
	unique := make([]string, 0, len(announces))
	for _, announce := range announces {
		announce = strings.TrimSpace(announce)
		if announce == "" || seen[announce] {
			continue
		}
		seen[announce] = true
		unique = append(unique, announce)
	}
	sort.Strings(unique)
	for _, announce := range unique {
		parts = append(parts, "tr="+url.QueryEscape(announce))
	}
	return strings.Join(parts, "&"), hash, total, nil
}
