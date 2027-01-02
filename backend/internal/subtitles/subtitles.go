// Package subtitles parses, translates and renders subtitle documents (SRT,
// WebVTT, ASS/SSA). It preserves timings and inline markup while translating.
package subtitles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Format identifies a subtitle container format.
type Format string

const (
	FormatSRT Format = "srt"
	FormatVTT Format = "vtt"
	FormatASS Format = "ass"
)

// Cue is a single timed subtitle entry.
type Cue struct {
	Start    time.Duration
	End      time.Duration
	Text     string
	Settings string // optional cue settings (VTT positioning etc.)
}

// Document is a parsed subtitle file.
type Document struct {
	Format Format
	Cues   []Cue

	// ASS round-trip state: original lines and cue line indices.
	assLines    []string
	assCueLines []int
	assPrefixes []string
	assNewlines []string
}

// Translator translates plain text between normalized language codes.
type Translator interface {
	Translate(ctx context.Context, text, sourceLang, targetLang string) (string, error)
}

// BatchTranslator is optionally implemented by translators that can process
// many independent segments efficiently.
type BatchTranslator interface {
	TranslateBatch(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error)
}

// ErrNoCues is returned when a subtitle file contains no timed cues.
var ErrNoCues = errors.New("в субтитрах не найдено ни одной реплики")

var (
	srtTimingRe = regexp.MustCompile(`^\s*(\d{1,2}:\d{2}:\d{2}[,.]\d{1,3}|\d{2}:\d{2}[,.]\d{1,3})\s*-->\s*(\d{1,2}:\d{2}:\d{2}[,.]\d{1,3}|\d{2}:\d{2}[,.]\d{1,3})(.*)$`)
	htmlTagRe   = regexp.MustCompile(`<[^>]*>`)
	assTagRe    = regexp.MustCompile(`\{[^}]*\}`)
	bomUTF8     = []byte{0xEF, 0xBB, 0xBF}
)

// DecodeCharset converts raw subtitle bytes to UTF-8 using an optional
// encoding label (CP1251, windows-1251, UTF-8...). Invalid UTF-8 without a
// label falls back to Windows-1251 (common for Russian subtitle databases).
func DecodeCharset(data []byte, encoding string) string {
	if len(data) == 0 {
		return ""
	}
	enc := strings.ToLower(strings.TrimSpace(encoding))
	enc = strings.NewReplacer("_", "-", " ", "").Replace(enc)
	switch enc {
	case "cp1251", "windows-1251", "win-1251", "cp-1251", "1251":
		if out, err := charmap.Windows1251.NewDecoder().Bytes(data); err == nil {
			return stripBOM(string(out))
		}
	case "cp1252", "windows-1252", "win-1252", "cp-1252", "1252":
		if out, err := charmap.Windows1252.NewDecoder().Bytes(data); err == nil {
			return stripBOM(string(out))
		}
	case "iso-8859-1", "latin1", "latin-1":
		if out, err := charmap.ISO8859_1.NewDecoder().Bytes(data); err == nil {
			return stripBOM(string(out))
		}
	case "utf-16", "utf-16le", "utf-16-be":
		if out, err := charmap.Windows1251.NewDecoder().Bytes(stripUTF16(data)); err == nil {
			return stripBOM(string(out))
		}
	}
	if utf8.Valid(data) || !looksLikeSingleByteMojibake(data) {
		return stripBOM(string(data))
	}
	if out, err := charmap.Windows1251.NewDecoder().Bytes(data); err == nil {
		return stripBOM(string(out))
	}
	return stripBOM(string(data))
}

func stripUTF16(data []byte) []byte {
	if len(data) >= 2 && ((data[0] == 0xFF && data[1] == 0xFE) || (data[0] == 0xFE && data[1] == 0xFF)) {
		data = data[2:]
	}
	return data
}

// looksLikeSingleByteMojibake reports whether data is likely CP1251 text that
// is not valid UTF-8.
func looksLikeSingleByteMojibake(data []byte) bool {
	if utf8.Valid(data) {
		return false
	}
	nonASCII := 0
	for _, b := range data {
		if b >= 0x80 {
			nonASCII++
		}
	}
	return nonASCII > 0
}

func stripBOM(s string) string {
	s = strings.TrimPrefix(s, "\uFEFF")
	return s
}

// DetectFormat sniffs the subtitle format from filename and content.
func DetectFormat(data []byte, filename string) Format {
	lower := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.HasSuffix(lower, ".vtt"):
		return FormatVTT
	case strings.HasSuffix(lower, ".ass"), strings.HasSuffix(lower, ".ssa"):
		return FormatASS
	case strings.HasSuffix(lower, ".srt"):
		return FormatSRT
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, bomUTF8))
	head := string(trimmed[:min(len(trimmed), 512)])
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(head)), "WEBVTT") {
		return FormatVTT
	}
	if strings.Contains(head, "[Script Info]") || strings.Contains(head, "[Events]") || strings.Contains(head, "Dialogue:") {
		return FormatASS
	}
	if strings.Contains(head, "-->") {
		if strings.Contains(head, ",") {
			return FormatSRT
		}
		return FormatVTT
	}
	return FormatSRT
}

// Parse decodes and parses subtitle bytes in the given format. When format is
// empty it is auto-detected using filename and content.
func Parse(format Format, data []byte, filename string) (*Document, error) {
	if len(data) == 0 {
		return nil, errors.New("пустой файл субтитров")
	}
	if format == "" {
		format = DetectFormat(data, filename)
	}
	text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	text = stripBOM(text)
	var (
		doc *Document
		err error
	)
	switch format {
	case FormatSRT:
		doc, err = parseSRT(text)
	case FormatVTT:
		doc, err = parseVTT(text)
	case FormatASS:
		doc, err = parseASS(text)
	default:
		return nil, fmt.Errorf("неизвестный формат субтитров: %q", format)
	}
	if err != nil {
		return nil, err
	}
	if len(doc.Cues) == 0 {
		return nil, ErrNoCues
	}
	return doc, nil
}

func parseSRT(text string) (*Document, error) {
	doc := &Document{Format: FormatSRT}
	for _, block := range splitBlocks(text) {
		lines := strings.Split(block, "\n")
		timingIdx := -1
		var match []string
		for i, line := range lines {
			if m := srtTimingRe.FindStringSubmatch(line); m != nil {
				timingIdx = i
				match = m
				break
			}
		}
		if timingIdx < 0 {
			continue
		}
		start, ok1 := parseTimestamp(match[1])
		end, ok2 := parseTimestamp(match[2])
		if !ok1 || !ok2 {
			continue
		}
		textLines := lines[timingIdx+1:]
		for len(textLines) > 0 && strings.TrimSpace(textLines[len(textLines)-1]) == "" {
			textLines = textLines[:len(textLines)-1]
		}
		doc.Cues = append(doc.Cues, Cue{
			Start:    start,
			End:      end,
			Text:     strings.Join(textLines, "\n"),
			Settings: strings.TrimSpace(match[3]),
		})
	}
	return doc, nil
}

func parseVTT(text string) (*Document, error) {
	doc := &Document{Format: FormatVTT}
	for _, block := range splitBlocks(text) {
		trimmed := strings.TrimSpace(block)
		upper := strings.ToUpper(trimmed)
		if upper == "" || strings.HasPrefix(upper, "WEBVTT") || strings.HasPrefix(upper, "NOTE") ||
			strings.HasPrefix(upper, "STYLE") || strings.HasPrefix(upper, "REGION") {
			continue
		}
		lines := strings.Split(block, "\n")
		timingIdx := -1
		var match []string
		for i, line := range lines {
			if m := srtTimingRe.FindStringSubmatch(line); m != nil {
				timingIdx = i
				match = m
				break
			}
		}
		if timingIdx < 0 {
			continue
		}
		start, ok1 := parseTimestamp(match[1])
		end, ok2 := parseTimestamp(match[2])
		if !ok1 || !ok2 {
			continue
		}
		textLines := lines[timingIdx+1:]
		for len(textLines) > 0 && strings.TrimSpace(textLines[len(textLines)-1]) == "" {
			textLines = textLines[:len(textLines)-1]
		}
		doc.Cues = append(doc.Cues, Cue{
			Start:    start,
			End:      end,
			Text:     strings.Join(textLines, "\n"),
			Settings: strings.TrimSpace(match[3]),
		})
	}
	return doc, nil
}

func parseASS(text string) (*Document, error) {
	doc := &Document{Format: FormatASS}
	lines := strings.Split(text, "\n")
	doc.assLines = append([]string(nil), lines...)
	inEvents := false
	formatFields := []string{"Layer", "Start", "End", "Style", "Name", "MarginL", "MarginR", "MarginV", "Effect", "Text"}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inEvents = strings.EqualFold(trimmed, "[Events]")
			continue
		}
		if !inEvents {
			continue
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "format:") {
			parts := strings.Split(strings.TrimSpace(trimmed[len("format:"):]), ",")
			for j := range parts {
				parts[j] = strings.TrimSpace(parts[j])
			}
			if len(parts) > 0 {
				formatFields = parts
			}
			continue
		}
		if !strings.HasPrefix(strings.ToLower(trimmed), "dialogue:") {
			continue
		}
		payload := line[strings.Index(line, ":")+1:]
		fields := splitASSFields(payload, len(formatFields))
		if len(fields) < len(formatFields) {
			continue
		}
		startIdx, endIdx, textIdx := -1, -1, -1
		for j, name := range formatFields {
			switch strings.ToLower(name) {
			case "start":
				startIdx = j
			case "end":
				endIdx = j
			case "text":
				textIdx = j
			}
		}
		if startIdx < 0 || endIdx < 0 || textIdx < 0 || textIdx >= len(fields) {
			continue
		}
		start, ok1 := parseASSTime(strings.TrimSpace(fields[startIdx]))
		end, ok2 := parseASSTime(strings.TrimSpace(fields[endIdx]))
		if !ok1 || !ok2 {
			continue
		}
		// Everything before Text (including the separating comma) is preserved.
		prefix := payload[:len(payload)-len(fields[textIdx])-1]
		// Split \N and \n into real newlines for translation, remembering the
		// original separator per newline group.
		rawText := fields[textIdx]
		normalized := strings.ReplaceAll(strings.ReplaceAll(rawText, `\N`, "\n"), `\n`, "\n")
		doc.Cues = append(doc.Cues, Cue{Start: start, End: end, Text: normalized})
		doc.assCueLines = append(doc.assCueLines, i)
		doc.assPrefixes = append(doc.assPrefixes, prefix)
		doc.assNewlines = append(doc.assNewlines, rawText)
	}
	return doc, nil
}

// splitASSFields splits payload into n fields on commas (last field keeps the
// rest, including commas).
func splitASSFields(payload string, n int) []string {
	if n <= 0 {
		return nil
	}
	fields := make([]string, 0, n)
	rest := payload
	// Dialogue payload usually starts with a leading space after ':'; keep it
	// in the first field so prefix reconstruction is exact.
	for len(fields) < n-1 {
		idx := strings.IndexByte(rest, ',')
		if idx < 0 {
			fields = append(fields, rest)
			return fields
		}
		fields = append(fields, rest[:idx])
		rest = rest[idx+1:]
	}
	fields = append(fields, rest)
	return fields
}

func splitBlocks(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	raw := strings.Split(text, "\n")
	var (
		blocks []string
		cur    []string
	)
	for _, line := range raw {
		if strings.TrimSpace(line) == "" {
			if len(cur) > 0 {
				blocks = append(blocks, strings.Join(cur, "\n"))
				cur = nil
			}
			continue
		}
		cur = append(cur, line)
	}
	if len(cur) > 0 {
		blocks = append(blocks, strings.Join(cur, "\n"))
	}
	return blocks
}

func parseTimestamp(raw string) (time.Duration, bool) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, ",", "."))
	parts := strings.Split(raw, ":")
	if len(parts) == 2 {
		parts = append([]string{"0"}, parts...)
	}
	if len(parts) != 3 {
		return 0, false
	}
	hours, err1 := strconv.Atoi(parts[0])
	mins, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || mins < 0 || mins >= 60 {
		return 0, false
	}
	secParts := strings.SplitN(parts[2], ".", 2)
	secs, err3 := strconv.Atoi(secParts[0])
	if err3 != nil || secs < 0 || secs >= 60 {
		return 0, false
	}
	millis := 0
	if len(secParts) == 2 {
		frac := secParts[1]
		for len(frac) < 3 {
			frac += "0"
		}
		if len(frac) > 3 {
			frac = frac[:3]
		}
		parsed, err := strconv.Atoi(frac)
		if err != nil {
			return 0, false
		}
		millis = parsed
	}
	return time.Duration(hours)*time.Hour + time.Duration(mins)*time.Minute +
		time.Duration(secs)*time.Second + time.Duration(millis)*time.Millisecond, true
}

func parseASSTime(raw string) (time.Duration, bool) {
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, ":")
	if len(parts) != 3 {
		return 0, false
	}
	hours, err1 := strconv.Atoi(parts[0])
	mins, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || mins < 0 || mins >= 60 {
		return 0, false
	}
	secParts := strings.SplitN(parts[2], ".", 2)
	secs, err3 := strconv.Atoi(secParts[0])
	if err3 != nil || secs < 0 || secs >= 60 {
		return 0, false
	}
	millis := 0
	if len(secParts) == 2 {
		frac := secParts[1]
		for len(frac) < 2 {
			frac += "0"
		}
		if len(frac) > 2 {
			frac = frac[:2]
		}
		centis, err := strconv.Atoi(frac)
		if err != nil {
			return 0, false
		}
		millis = centis * 10
	}
	return time.Duration(hours)*time.Hour + time.Duration(mins)*time.Minute +
		time.Duration(secs)*time.Second + time.Duration(millis)*time.Millisecond, true
}

func formatTimestampSRT(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, (ms/60000)%60, (ms/1000)%60, ms%1000)
}

func formatTimestampVTT(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, (ms/60000)%60, (ms/1000)%60, ms%1000)
}

func formatTimestampASS(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	cs := d.Milliseconds() / 10
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, (cs/6000)%60, (cs/100)%60, cs%100)
}

// Render serializes the document back to its subtitle format.
func (d *Document) Render() []byte {
	if d == nil {
		return nil
	}
	switch d.Format {
	case FormatVTT:
		var b strings.Builder
		b.WriteString("WEBVTT\n\n")
		for i, cue := range d.Cues {
			b.WriteString(strconv.Itoa(i + 1))
			b.WriteByte('\n')
			b.WriteString(formatTimestampVTT(cue.Start))
			b.WriteString(" --> ")
			b.WriteString(formatTimestampVTT(cue.End))
			if strings.Contains(cue.Settings, "align:") || strings.Contains(cue.Settings, "position:") ||
				strings.Contains(cue.Settings, "line:") || strings.Contains(cue.Settings, "size:") {
				b.WriteByte(' ')
				b.WriteString(cue.Settings)
			}
			b.WriteByte('\n')
			b.WriteString(cue.Text)
			b.WriteString("\n\n")
		}
		return []byte(b.String())
	case FormatASS:
		lines := append([]string(nil), d.assLines...)
		for i, cue := range d.Cues {
			if i >= len(d.assCueLines) || i >= len(d.assPrefixes) {
				break
			}
			lineIdx := d.assCueLines[i]
			if lineIdx < 0 || lineIdx >= len(lines) {
				continue
			}
			text := strings.ReplaceAll(cue.Text, "\n", `\N`)
			lines[lineIdx] = "Dialogue:" + d.assPrefixes[i] + "," + text
		}
		return []byte(strings.Join(lines, "\n"))
	default:
		var b strings.Builder
		for i, cue := range d.Cues {
			b.WriteString(strconv.Itoa(i + 1))
			b.WriteByte('\n')
			b.WriteString(formatTimestampSRT(cue.Start))
			b.WriteString(" --> ")
			b.WriteString(formatTimestampSRT(cue.End))
			b.WriteByte('\n')
			b.WriteString(cue.Text)
			b.WriteString("\n\n")
		}
		return []byte(b.String())
	}
}

// StripMarkup removes HTML/ASS formatting tags for clean speech synthesis.
func StripMarkup(text string) string {
	text = strings.ReplaceAll(text, `\N`, "\n")
	text = strings.ReplaceAll(text, `\n`, "\n")
	text = assTagRe.ReplaceAllString(text, "")
	text = htmlTagRe.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "\u200b", "")
	lines := strings.Split(text, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-–— "))
		if line == "" {
			continue
		}
		cleaned = append(cleaned, line)
	}
	return strings.Join(cleaned, " ")
}

// --- Language helpers ---

var languageMap = map[string]string{
	"eng": "en", "rus": "ru", "ukr": "uk", "deu": "de", "ger": "de", "fra": "fr", "fre": "fr",
	"spa": "es", "ita": "it", "por": "pt", "pob": "pt", "pol": "pl", "ces": "cs", "cze": "cs",
	"slk": "sk", "slo": "sk", "slv": "sl", "nld": "nl", "dut": "nl", "swe": "sv", "nor": "no",
	"dan": "da", "fin": "fi", "ell": "el", "gre": "el", "tur": "tr", "ara": "ar", "heb": "he",
	"hin": "hi", "jpn": "ja", "kor": "ko", "zho": "zh", "chi": "zh", "und": "und",
	"ron": "ro", "rum": "ro", "bul": "bg", "srp": "sr", "hrv": "hr", "bos": "bs", "hun": "hu",
	"lit": "lt", "lav": "lv", "est": "et", "fas": "fa", "per": "fa", "ind": "id", "vie": "vi",
	"tha": "th", "cat": "ca", "glg": "gl", "eus": "eu", "sqi": "sq", "alb": "sq", "mkd": "mk",
	"isl": "is", "ice": "is", "lat": "la", "kat": "ka", "geo": "ka", "hye": "hy", "arm": "hy",
	"aze": "az", "ben": "bn", "msa": "ms", "may": "ms", "afr": "af", "bel": "be", "kaz": "kk",
	"uzb": "uz", "tam": "ta", "tel": "te", "mar": "mr", "urd": "ur", "swa": "sw", "amh": "am",
	"tgl": "tl", "fil": "tl", "cnr": "sr", "mya": "my", "bur": "my", "khm": "km", "lao": "lo",
	"nep": "ne", "sin": "si", "pus": "ps", "kur": "ku", "tuk": "tk", "tat": "tt", "bak": "ba",
}

// languageNameMap maps English language names (as returned by providers like
// Subvault/Addic7ed or embedded in ZIP/file names) to short ISO 639-1 codes.
var languageNameMap = map[string]string{
	"russian": "ru", "english": "en", "ukrainian": "uk", "german": "de", "french": "fr",
	"spanish": "es", "italian": "it", "portuguese": "pt", "polish": "pl", "czech": "cs",
	"slovak": "sk", "slovenian": "sl", "dutch": "nl", "swedish": "sv", "norwegian": "no",
	"danish": "da", "finnish": "fi", "greek": "el", "turkish": "tr", "arabic": "ar",
	"hebrew": "he", "hindi": "hi", "japanese": "ja", "korean": "ko", "chinese": "zh",
	"chinese (simplified)": "zh", "chinese (traditional)": "zh", "romanian": "ro",
	"bulgarian": "bg", "serbian": "sr", "serbian (cyrillic)": "sr", "serbian (latin)": "sr",
	"croatian": "hr", "bosnian": "bs", "hungarian": "hu", "lithuanian": "lt", "latvian": "lv",
	"estonian": "et", "persian": "fa", "farsi": "fa", "farsi/persian": "fa", "indonesian": "id",
	"vietnamese": "vi", "thai": "th", "catalan": "ca", "català": "ca", "galician": "gl",
	"galego": "gl", "basque": "eu", "euskera": "eu", "albanian": "sq", "macedonian": "mk",
	"icelandic": "is", "latin": "la", "georgian": "ka", "armenian": "hy", "azerbaijani": "az",
	"bengali": "bn", "malay": "ms", "afrikaans": "af", "belarusian": "be", "kazakh": "kk",
	"uzbek": "uz", "tamil": "ta", "telugu": "te", "marathi": "mr", "urdu": "ur", "swahili": "sw",
	"amharic": "am", "tagalog": "tl", "filipino": "tl", "burmese": "my", "khmer": "km",
	"lao": "lo", "nepali": "ne", "sinhala": "si", "pashto": "ps", "kurdish": "ku",
	"portuguese (brazilian)": "pt", "brazilian": "pt", "brazillian portuguese": "pt",
}

// NormalizeLanguage canonicalizes ISO 639-1/2 codes, common English language
// names and locale tags to a short language code ("eng", "en-US", "English" ->
// "en", "rus" -> "ru", "pob" -> "pt").
func NormalizeLanguage(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return ""
	}
	if mapped, ok := languageNameMap[value]; ok {
		return mapped
	}
	value = strings.ReplaceAll(value, "_", "-")
	if idx := strings.IndexByte(value, '-'); idx > 0 {
		value = value[:idx]
	}
	if mapped, ok := languageMap[value]; ok {
		return mapped
	}
	return value
}

// LanguageLabel returns the Russian display name of a normalized language.
func LanguageLabel(code string) string {
	switch NormalizeLanguage(code) {
	case "ru":
		return "Русский"
	case "en":
		return "Английский"
	case "uk":
		return "Украинский"
	case "de":
		return "Немецкий"
	case "fr":
		return "Французский"
	case "es":
		return "Испанский"
	case "it":
		return "Итальянский"
	case "pt":
		return "Португальский"
	case "pl":
		return "Польский"
	case "tr":
		return "Турецкий"
	case "ja":
		return "Японский"
	case "ko":
		return "Корейский"
	case "zh":
		return "Китайский"
	case "ar":
		return "Арабский"
	case "he":
		return "Иврит"
	case "cs":
		return "Чешский"
	case "nl":
		return "Нидерландский"
	case "sv":
		return "Шведский"
	case "und":
		return "Неизвестный"
	}
	return strings.ToUpper(code)
}

// --- Translation of documents preserving markup/timings ---

type segment struct {
	text     string
	isTag    bool
	transIdx int // index in pending translations, -1 when not translated
}

const maxBatchItems = 24
const maxBatchRunes = 1800

// TranslateDocument returns a copy of doc with cue text translated from
// sourceLang to targetLang. Inline HTML/ASS tags, line breaks and timings are
// preserved; only text runs are translated. progress, if non-nil, receives
// (processedSegments, totalSegments).
func TranslateDocument(ctx context.Context, doc *Document, translator Translator, sourceLang, targetLang string, progress func(done, total int)) (*Document, error) {
	if doc == nil {
		return nil, errors.New("документ субтитров не задан")
	}
	if translator == nil {
		return nil, errors.New("переводчик не настроен")
	}
	src := NormalizeLanguage(sourceLang)
	dst := NormalizeLanguage(targetLang)
	if src == "" {
		src = "en"
	}
	if dst == "" {
		dst = "ru"
	}
	if src == dst {
		out := *doc
		out.Cues = append([]Cue(nil), doc.Cues...)
		if progress != nil {
			progress(len(out.Cues), len(out.Cues))
		}
		return &out, nil
	}

	// Tokenize each cue into tag/text segments and collect texts to translate.
	cueSegments := make([][]segment, len(doc.Cues))
	var texts []string
	for ci, cue := range doc.Cues {
		segs := splitMarkup(cue.Text)
		cueSegments[ci] = segs
		for si := range segs {
			if segs[si].isTag {
				segs[si].transIdx = -1
				continue
			}
			trimmed := strings.TrimSpace(segs[si].text)
			if trimmed == "" || !hasTranslatableLetters(trimmed) {
				segs[si].transIdx = -1
				continue
			}
			segs[si].transIdx = len(texts)
			texts = append(texts, trimmed)
		}
	}
	if len(texts) == 0 {
		out := *doc
		out.Cues = append([]Cue(nil), doc.Cues...)
		if progress != nil {
			progress(len(out.Cues), len(out.Cues))
		}
		return &out, nil
	}

	translated := make([]string, len(texts))
	done := 0
	for start := 0; start < len(texts); {
		end := start
		runes := 0
		for end < len(texts) && end-start < maxBatchItems {
			l := utf8.RuneCountInString(texts[end])
			if end > start && runes+l > maxBatchRunes {
				break
			}
			runes += l
			end++
		}
		batch := texts[start:end]
		var (
			out []string
			err error
		)
		if bt, ok := translator.(BatchTranslator); ok {
			out, err = bt.TranslateBatch(ctx, batch, src, dst)
		} else {
			out = make([]string, len(batch))
			for i, text := range batch {
				out[i], err = translator.Translate(ctx, text, src, dst)
				if err != nil {
					break
				}
			}
		}
		if err != nil {
			return nil, fmt.Errorf("перевод субтитров: %w", err)
		}
		if len(out) != len(batch) {
			return nil, fmt.Errorf("переводчик вернул %d строк вместо %d", len(out), len(batch))
		}
		copy(translated[start:end], out)
		done += len(batch)
		if progress != nil {
			progress(done, len(texts))
		}
		start = end
	}

	out := *doc
	out.Cues = make([]Cue, len(doc.Cues))
	for ci, cue := range doc.Cues {
		var b strings.Builder
		for _, seg := range cueSegments[ci] {
			if seg.isTag || seg.transIdx < 0 {
				b.WriteString(seg.text)
				continue
			}
			// Preserve surrounding whitespace from the original segment.
			leading := seg.text[:len(seg.text)-len(strings.TrimLeft(seg.text, " \t"))]
			trailing := seg.text[len(strings.TrimRight(seg.text, " \t")):]
			b.WriteString(leading)
			b.WriteString(translated[seg.transIdx])
			b.WriteString(trailing)
		}
		out.Cues[ci] = cue
		out.Cues[ci].Text = b.String()
	}
	return &out, nil
}

// splitMarkup tokenizes subtitle text into formatting tags and plain runs.
func splitMarkup(text string) []segment {
	var segs []segment
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			segs = append(segs, segment{text: buf.String(), transIdx: -1})
			buf.Reset()
		}
	}
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == '<':
			if end := strings.IndexByte(text[i:], '>'); end > 0 {
				flush()
				segs = append(segs, segment{text: text[i : i+end+1], isTag: true, transIdx: -1})
				i += end + 1
				continue
			}
		case c == '{':
			if end := strings.IndexByte(text[i:], '}'); end > 0 {
				flush()
				segs = append(segs, segment{text: text[i : i+end+1], isTag: true, transIdx: -1})
				i += end + 1
				continue
			}
		case c == '\\' && i+1 < len(text) && (text[i+1] == 'N' || text[i+1] == 'n'):
			flush()
			segs = append(segs, segment{text: text[i : i+2], isTag: true, transIdx: -1})
			i += 2
			continue
		case c == '\n':
			flush()
			segs = append(segs, segment{text: "\n", isTag: true, transIdx: -1})
			i++
			continue
		}
		buf.WriteByte(c)
		i++
	}
	flush()
	return segs
}

func hasTranslatableLetters(text string) bool {
	for _, r := range text {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') ||
			(r >= 'А' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'Ё' || r == 'ё' {
			return true
		}
	}
	return false
}
