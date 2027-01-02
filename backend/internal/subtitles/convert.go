// Идеи конвертации ASS/SSA→SRT/WebVTT и разбора override-тегов:
// asticode/go-astisub (MIT, ssa.go/ssa_tags.go/webvtt.go/srt.go):
// секция [Events], Format-строка с произвольным порядком полей, очистка
// {\...}-тегов, экранирование \N/\n/\h, центсекундные метки H:MM:SS.cc.
package subtitles

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const defaultASSEventFormat = "Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text"

var (
	assDrawingTagRe = regexp.MustCompile(`(?i)\\p(\d+)`)
	assOverrideRe   = regexp.MustCompile(`\{[^}]*\}`)
)

type convertedCue struct {
	Start time.Duration
	End   time.Duration
	Text  string
}

// ConvertASSToSRT converts ASS/SSA subtitle bytes to SubRip (SRT). It handles
// Script Info/Events sections, arbitrary Events Format field ordering,
// Dialogue events (Comment events are ignored), override tag stripping
// (including drawing mode), \N/\n line breaks and \h hard spaces, UTF-8 BOM
// and CP1251 input (decoded to UTF-8). Returns an error wrapping ErrNoCues
// when no timed dialogue cues are present.
func ConvertASSToSRT(data []byte) ([]byte, error) {
	cues, err := parseASSCues(data)
	if err != nil {
		return nil, err
	}
	return renderSRT(cues), nil
}

// ConvertASSToVTT converts ASS/SSA subtitle bytes to WebVTT.
func ConvertASSToVTT(data []byte) ([]byte, error) {
	cues, err := parseASSCues(data)
	if err != nil {
		return nil, err
	}
	return renderVTT(cues), nil
}

// ConvertSRTToVTT converts SubRip subtitle bytes to WebVTT, normalizing
// timestamps (comma to dot) and stripping ASS override blocks that sometimes
// leak into SRT files ({...}). HTML-style tags supported by WebVTT are kept.
func ConvertSRTToVTT(data []byte) ([]byte, error) {
	text := normalizeSubtitleInput(data)
	doc, err := Parse(FormatSRT, []byte(text), "")
	if err != nil {
		return nil, err
	}
	cues := make([]convertedCue, 0, len(doc.Cues))
	for _, cue := range doc.Cues {
		cleaned := cleanSRTText(cue.Text)
		if cleaned == "" {
			continue
		}
		cues = append(cues, convertedCue{Start: cue.Start, End: cue.End, Text: cleaned})
	}
	if len(cues) == 0 {
		return nil, ErrNoCues
	}
	return renderVTT(cues), nil
}

// ConvertToVTT converts ASS/SSA or SRT subtitle bytes to WebVTT. format is
// case-insensitive ("ass", "ssa", "srt", "vtt"); when empty it is auto-detected.
// Already-WebVTT input is normalized (BOM/CRLF removed, WEBVTT header ensured).
func ConvertToVTT(data []byte, format string) ([]byte, error) {
	f := strings.ToLower(strings.TrimSpace(format))
	if f == "" {
		f = string(DetectFormat(data, ""))
	}
	switch f {
	case "ass", "ssa":
		return ConvertASSToVTT(data)
	case "srt":
		return ConvertSRTToVTT(data)
	case "vtt":
		return normalizeVTT(data)
	default:
		return nil, fmt.Errorf("неизвестный формат субтитров %q", format)
	}
}

// normalizeVTT trims BOM/CRLF and ensures a WebVTT header while preserving
// existing cue blocks and settings.
func normalizeVTT(data []byte) ([]byte, error) {
	text := normalizeSubtitleInput(data)
	trimmed := strings.TrimLeft(text, " \t\r\n")
	if len(trimmed) == 0 {
		return nil, errors.New("пустой файл субтитров")
	}
	if !strings.HasPrefix(strings.ToUpper(trimmed), "WEBVTT") {
		return nil, errors.New("файл не начинается с заголовка WEBVTT")
	}
	trimmed = strings.TrimRight(trimmed, "\n")
	trimmed += "\n"
	return []byte(trimmed), nil
}

func normalizeSubtitleInput(data []byte) string {
	text := DecodeCharset(data, "")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return text
}

func parseASSCues(data []byte) ([]convertedCue, error) {
	if len(data) == 0 {
		return nil, errors.New("пустой файл субтитров")
	}
	text := normalizeSubtitleInput(data)
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("пустой файл субтитров")
	}
	lines := strings.Split(text, "\n")
	inEvents := false
	formatFields := splitASSFormat(defaultASSEventFormat)
	var cues []convertedCue
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inEvents = strings.EqualFold(trimmed, "[Events]")
			continue
		}
		if !inEvents {
			continue
		}
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "format:") {
			fields := splitASSFormat(trimmed[len("format:"):])
			if len(fields) > 0 {
				formatFields = fields
			}
			continue
		}
		if !strings.HasPrefix(lower, "dialogue:") {
			continue
		}
		payload := line[strings.IndexByte(line, ':')+1:]
		fields := splitASSFields(payload, len(formatFields))
		if len(fields) < len(formatFields) {
			continue
		}
		startIdx, endIdx, textIdx := -1, -1, -1
		for idx, name := range formatFields {
			switch strings.ToLower(name) {
			case "start":
				startIdx = idx
			case "end":
				endIdx = idx
			case "text":
				textIdx = idx
			}
		}
		if startIdx < 0 || endIdx < 0 || textIdx < 0 || textIdx >= len(fields) {
			continue
		}
		start, okStart := parseASSTime(strings.TrimSpace(fields[startIdx]))
		end, okEnd := parseASSTime(strings.TrimSpace(fields[endIdx]))
		if !okStart || !okEnd {
			continue
		}
		cleaned := cleanASSText(fields[textIdx])
		if cleaned == "" {
			continue
		}
		cues = append(cues, convertedCue{Start: start, End: end, Text: cleaned})
	}
	if len(cues) == 0 {
		return nil, fmt.Errorf("ASS→SRT: %w", ErrNoCues)
	}
	return cues, nil
}

func splitASSFormat(raw string) []string {
	parts := strings.Split(raw, ",")
	fields := make([]string, 0, len(parts))
	for _, part := range parts {
		if name := strings.TrimSpace(part); name != "" {
			fields = append(fields, name)
		}
	}
	if len(fields) == 0 {
		return splitASSFormat(defaultASSEventFormat)
	}
	return fields
}

// cleanASSText strips {...} override blocks, ignores vector drawing payloads
// (\p1..\p0), converts \N and \n to line breaks and \h to a regular space,
// trims each resulting line and drops empty lines.
func cleanASSText(raw string) string {
	var b strings.Builder
	drawing := 0
	for i := 0; i < len(raw); {
		switch raw[i] {
		case '{':
			if end := strings.IndexByte(raw[i+1:], '}'); end >= 0 {
				block := raw[i+1 : i+1+end]
				for _, match := range assDrawingTagRe.FindAllStringSubmatch(block, -1) {
					if value, err := strconv.Atoi(match[1]); err == nil {
						drawing = value
					}
				}
				i += end + 2
				continue
			}
		case '\\':
			if i+1 < len(raw) {
				switch raw[i+1] {
				case 'N', 'n':
					if drawing == 0 {
						b.WriteByte('\n')
					}
					i += 2
					continue
				case 'h':
					if drawing == 0 {
						b.WriteByte(' ')
					}
					i += 2
					continue
				}
			}
		}
		if drawing == 0 {
			b.WriteByte(raw[i])
		}
		i++
	}
	lines := strings.Split(b.String(), "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		cleaned = append(cleaned, line)
	}
	return strings.Join(cleaned, "\n")
}

func cleanSRTText(text string) string {
	text = assOverrideRe.ReplaceAllString(text, "")
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		cleaned = append(cleaned, line)
	}
	return strings.Join(cleaned, "\n")
}

func renderSRT(cues []convertedCue) []byte {
	var b bytes.Buffer
	index := 1
	for _, cue := range cues {
		if strings.TrimSpace(cue.Text) == "" {
			continue
		}
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", index, formatTimestampSRT(cue.Start), formatTimestampSRT(cue.End), cue.Text)
		index++
	}
	return b.Bytes()
}

func renderVTT(cues []convertedCue) []byte {
	var b bytes.Buffer
	b.WriteString("WEBVTT\n\n")
	for _, cue := range cues {
		if strings.TrimSpace(cue.Text) == "" {
			continue
		}
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", formatTimestampVTT(cue.Start), formatTimestampVTT(cue.End), cue.Text)
	}
	return b.Bytes()
}
