package subtitles

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

type fakeTranslator struct {
	calls int
	batch int
	err   error
}

func (f *fakeTranslator) Translate(_ context.Context, text, src, dst string) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	return "RU(" + src + ">" + dst + ")" + text, nil
}

func (f *fakeTranslator) TranslateBatch(ctx context.Context, texts []string, src, dst string) ([]string, error) {
	f.batch++
	out := make([]string, len(texts))
	for i, text := range texts {
		var err error
		out[i], err = f.Translate(ctx, text, src, dst)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func TestParseRenderSRTAndTranslatePreservesMarkup(t *testing.T) {
	input := "1\r\n00:00:01,500 --> 00:00:03,250\r\n<i>Hello</i> world!\r\n- Second line\r\n\r\n2\r\n00:00:04,000 --> 00:00:05,000\r\n{\\an8}Music note\r\n\r\n"
	doc, err := Parse(FormatSRT, []byte(input), "movie.srt")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(doc.Cues) != 2 || doc.Cues[0].Start != 1500*time.Millisecond || doc.Cues[0].End != 3250*time.Millisecond {
		t.Fatalf("unexpected cues: %+v", doc.Cues)
	}
	tr := &fakeTranslator{}
	out, err := TranslateDocument(context.Background(), doc, tr, "eng", "rus", nil)
	if err != nil {
		t.Fatalf("TranslateDocument: %v", err)
	}
	if tr.batch != 1 {
		t.Fatalf("batch calls = %d, want 1", tr.batch)
	}
	if len(out.Cues) != 2 {
		t.Fatalf("cues lost: %+v", out.Cues)
	}
	text := out.Cues[0].Text
	if !strings.Contains(text, "<i>RU(en>ru)Hello</i> RU(en>ru)world!") || !strings.Contains(text, "\nRU(en>ru)- Second line") {
		t.Fatalf("markup/newline not preserved: %q", text)
	}
	if out.Cues[0].Start != doc.Cues[0].Start || out.Cues[0].End != doc.Cues[0].End {
		t.Fatalf("timings changed: %+v", out.Cues[0])
	}
	rendered := string(out.Render())
	if !strings.Contains(rendered, "1\n00:00:01,500 --> 00:00:03,250\n") || !strings.Contains(rendered, "00:00:04,000 --> 00:00:05,000") {
		t.Fatalf("rendered SRT invalid: %s", rendered)
	}
	// Same language must return unchanged document without calling translator.
	same, err := TranslateDocument(context.Background(), doc, tr, "ru", "ru", nil)
	if err != nil || same.Cues[0].Text != doc.Cues[0].Text {
		t.Fatalf("same-language translation changed text: %+v, %v", same, err)
	}
	if tr.batch != 1 {
		t.Fatal("same-language call must not invoke translator")
	}
}

func TestParseRenderVTTWithSettings(t *testing.T) {
	input := "WEBVTT\n\nNOTE comment\n\ncue-1\n00:00:01.000 --> 00:00:02.500 align:start position:10%\nHello <b>there</b>\n\n00:00:03.000 --> 00:00:04.000\nBye\n"
	doc, err := Parse(FormatVTT, []byte(input), "sub.vtt")
	if err != nil {
		t.Fatalf("Parse VTT: %v", err)
	}
	if len(doc.Cues) != 2 || doc.Cues[0].Settings != "align:start position:10%" {
		t.Fatalf("unexpected VTT cues: %+v", doc.Cues)
	}
	rendered := string(doc.Render())
	if !strings.HasPrefix(rendered, "WEBVTT\n\n") {
		t.Fatalf("missing WEBVTT header: %q", rendered)
	}
	if strings.Contains(rendered, ",") || !strings.Contains(rendered, "00:00:01.000 --> 00:00:02.500 align:start position:10%") {
		t.Fatalf("VTT timestamps/settings invalid: %q", rendered)
	}
	reparsed, err := Parse(FormatVTT, []byte(rendered), "")
	if err != nil || len(reparsed.Cues) != 2 {
		t.Fatalf("VTT round-trip failed: %+v, %v", reparsed, err)
	}
}

func TestParseRenderASSKeepsStylesAndEvents(t *testing.T) {
	input := "[Script Info]\nTitle: Test\n\n[V4+ Styles]\nFormat: Name, Fontname\nStyle: Default,Arial\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:03.50,Default,,0,0,0,,{\\i1}Hello, world{\\i0}\nComment: 0,0:00:04.00,0:00:05.00,Default,,0,0,0,,Do not touch\n"
	doc, err := Parse(FormatASS, []byte(input), "sub.ass")
	if err != nil {
		t.Fatalf("Parse ASS: %v", err)
	}
	if len(doc.Cues) != 1 || doc.Cues[0].Start != time.Second || doc.Cues[0].End != 3500*time.Millisecond {
		t.Fatalf("unexpected ASS cues: %+v", doc.Cues)
	}
	tr := &fakeTranslator{}
	out, err := TranslateDocument(context.Background(), doc, tr, "en", "ru", nil)
	if err != nil {
		t.Fatalf("translate ASS: %v", err)
	}
	if !strings.Contains(out.Cues[0].Text, `{\i1}RU(en>ru)Hello, world{\i0}`) {
		t.Fatalf("ASS tags must be preserved: %q", out.Cues[0].Text)
	}
	rendered := string(out.Render())
	if !strings.Contains(rendered, "Style: Default,Arial") ||
		!strings.Contains(rendered, "Comment: 0,0:00:04.00,0:00:05.00,Default,,0,0,0,,Do not touch") ||
		!strings.Contains(rendered, `Dialogue: 0,0:00:01.00,0:00:03.50,Default,,0,0,0,,{\i1}RU(en>ru)Hello, world{\i0}`) {
		t.Fatalf("ASS render mismatch:\n%s", rendered)
	}
	// ASS \N line breaks are translated per line and restored as \N.
	doc2, err := Parse(FormatASS, []byte("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,First line\\NSecond line\n"), "x.ass")
	if err != nil {
		t.Fatalf("Parse ASS2: %v", err)
	}
	out2, err := TranslateDocument(context.Background(), doc2, &fakeTranslator{}, "en", "ru", nil)
	if err != nil {
		t.Fatalf("translate ASS2: %v", err)
	}
	if got := string(out2.Render()); !strings.Contains(got, `RU(en>ru)First line\NRU(en>ru)Second line`) {
		t.Fatalf("ASS newline handling mismatch: %s", got)
	}
}

func TestDecodeCharsetAndDetect(t *testing.T) {
	raw, err := charmap.Windows1251.NewEncoder().Bytes([]byte("Привет, мир!"))
	if err != nil {
		t.Fatal(err)
	}
	decoded := DecodeCharset(raw, "CP1251")
	if decoded != "Привет, мир!" {
		t.Fatalf("CP1251 decode = %q", decoded)
	}
	// Invalid UTF-8 without label falls back to CP1251.
	if got := DecodeCharset(raw, ""); got != "Привет, мир!" {
		t.Fatalf("fallback decode = %q", got)
	}
	if err := DetectFormat(nil, "movie.SRT"); err != FormatSRT {
		t.Fatalf("ext SRT detect = %v", err)
	}
	if f := DetectFormat([]byte("WEBVTT\n\n00:01.000 --> 00:02.000\nHi\n"), ""); f != FormatVTT {
		t.Fatalf("content VTT detect = %v", f)
	}
	if f := DetectFormat([]byte("[Script Info]\n[Events]\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,x\n"), ""); f != FormatASS {
		t.Fatalf("content ASS detect = %v", f)
	}
}

func TestNormalizeLanguageAndErrors(t *testing.T) {
	cases := map[string]string{
		"eng": "en", "rus": "ru", "ru-RU": "ru", "en_US": "en", "deu": "de", "fra": "fr", "pob": "pt", "und": "und",
	}
	for in, want := range cases {
		if got := NormalizeLanguage(in); got != want {
			t.Errorf("NormalizeLanguage(%q) = %q, want %q", in, got, want)
		}
	}
	if LanguageLabel("rus") != "Русский" {
		t.Fatalf("LanguageLabel = %q", LanguageLabel("rus"))
	}
	if _, err := Parse(FormatSRT, []byte("not subtitles"), ""); !errors.Is(err, ErrNoCues) {
		t.Fatalf("empty cues error = %v", err)
	}
	doc := &Document{Format: FormatSRT, Cues: []Cue{{Start: 0, End: time.Second, Text: "Hello"}}}
	failing := &fakeTranslator{err: errors.New("boom")}
	if _, err := TranslateDocument(context.Background(), doc, failing, "en", "ru", nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("translator failure not propagated: %v", err)
	}
	if _, err := TranslateDocument(context.Background(), doc, nil, "en", "ru", nil); err == nil {
		t.Fatal("nil translator must fail")
	}
	if _, err := TranslateDocument(context.Background(), nil, &fakeTranslator{}, "en", "ru", nil); err == nil {
		t.Fatal("nil document must fail")
	}
}

func TestStripMarkup(t *testing.T) {
	got := StripMarkup(`{\i1}- Hello\N{\i0}<b>world</b>`)
	if got != "Hello world" {
		t.Fatalf("StripMarkup = %q", got)
	}
}
