package localization

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/tts"
)

const testVoiceJobID = "0123456789abcdef"

func testVoiceManifest() *VoiceManifest {
	clip1Samples := int64(80)
	clip2Samples := int64(160)
	m := &VoiceManifest{
		Format:          VoiceManifestFormatV1,
		Version:         1,
		JobID:           testVoiceJobID,
		Voice:           "ru-test",
		Speed:           1.0,
		SampleRate:      8000,
		Channels:        1,
		BitsPerSample:   16,
		Container:       "wav",
		Encoding:        "pcm_s16le",
		TotalDurationMS: 1000,
		SpokenCues:      2,
		TotalCues:       4,
		TrimmedCues:     1,
		Cues: []VoiceManifestCue{
			{
				Index: 1, CueIndex: 0, StartMS: 100, EndMS: 250,
				StartSample: 800, Samples: clip1Samples, DurationMS: 10,
				Bytes: 44 + clip1Samples*2, Trimmed: true, Clip: "voice.cue.00001.wav",
			},
			{
				Index: 2, CueIndex: 2, StartMS: 500, EndMS: 700,
				StartSample: 4000, Samples: clip2Samples, DurationMS: 20,
				Bytes: 44 + clip2Samples*2, Trimmed: false, Clip: "voice.cue.00002.wav",
			},
		},
	}
	m.TotalBytes = m.Cues[0].Bytes + m.Cues[1].Bytes
	m.TotalSpeechMS = m.Cues[0].DurationMS + m.Cues[1].DurationMS
	return m
}

func repeatInt16(value int16, count int) []int16 {
	out := make([]int16, count)
	for i := range out {
		out[i] = value
	}
	return out
}

func writeTestVoiceClips(t *testing.T, dir string) (*VoiceManifest, []byte, []byte) {
	t.Helper()
	m := testVoiceManifest()
	clip1 := tts.EncodeWAV(repeatInt16(1111, 80), 8000)
	clip2 := tts.EncodeWAV(repeatInt16(-2222, 160), 8000)
	if err := os.WriteFile(filepath.Join(dir, m.Cues[0].Clip), clip1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, m.Cues[1].Clip), clip2, 0o644); err != nil {
		t.Fatal(err)
	}
	return m, clip1, clip2
}

func expectedVirtualWAV(m *VoiceManifest, clips ...[]byte) []byte {
	totalSamples := m.TotalSamples()
	out := make([]byte, int64(wavHeaderSize)+totalSamples*2)
	header := buildVirtualWAVHeader(m.SampleRate, totalSamples*2)
	copy(out[:wavHeaderSize], header[:])
	for i, cue := range m.Cues {
		if i >= len(clips) {
			break
		}
		start := int64(wavHeaderSize) + cue.StartSample*2
		copy(out[start:], clips[i][wavHeaderSize:])
	}
	return out
}

func TestVoiceManifestValidation(t *testing.T) {
	good := testVoiceManifest()
	if err := good.validate(testVoiceJobID); err != nil {
		t.Fatalf("good manifest rejected: %v", err)
	}
	if err := good.validate(); err != nil {
		t.Fatalf("good manifest rejected without expected job id: %v", err)
	}
	if err := good.validate("ffffffffffffffff"); err == nil {
		t.Fatal("job_id mismatch must be rejected")
	}
	clone := func() *VoiceManifest {
		copied := *good
		copied.Cues = append([]VoiceManifestCue(nil), good.Cues...)
		return &copied
	}
	cases := []struct {
		name   string
		mutate func(m *VoiceManifest)
	}{
		{"format", func(m *VoiceManifest) { m.Format = "other" }},
		{"version", func(m *VoiceManifest) { m.Version = 2 }},
		{"job_id", func(m *VoiceManifest) { m.JobID = "not-a-job" }},
		{"sample_rate_low", func(m *VoiceManifest) { m.SampleRate = 4000 }},
		{"sample_rate_high", func(m *VoiceManifest) { m.SampleRate = 192000 }},
		{"channels", func(m *VoiceManifest) { m.Channels = 2 }},
		{"bits", func(m *VoiceManifest) { m.BitsPerSample = 8 }},
		{"container", func(m *VoiceManifest) { m.Container = "mp3" }},
		{"encoding", func(m *VoiceManifest) { m.Encoding = "float" }},
		{"empty_cues", func(m *VoiceManifest) { m.Cues = nil; m.TotalBytes = 0 }},
		{"clip_name_short", func(m *VoiceManifest) { m.Cues[0].Clip = "voice.cue.1.wav" }},
		{"clip_name_traversal", func(m *VoiceManifest) { m.Cues[0].Clip = "../voice.cue.00001.wav" }},
		{"clip_name_duplicate", func(m *VoiceManifest) { m.Cues[1].Clip = m.Cues[0].Clip }},
		{"zero_samples", func(m *VoiceManifest) { m.Cues[0].Samples = 0 }},
		{"bytes_mismatch", func(m *VoiceManifest) { m.Cues[0].Bytes++ }},
		{"overlap", func(m *VoiceManifest) {
			m.Cues[1].StartSample = m.Cues[0].StartSample + m.Cues[0].Samples - 1
		}},
		{"start_ms_decreasing", func(m *VoiceManifest) { m.Cues[1].StartMS = m.Cues[0].StartMS - 1 }},
		{"end_beyond_duration", func(m *VoiceManifest) { m.Cues[1].EndMS = m.TotalDurationMS + 1 }},
		{"total_bytes_mismatch", func(m *VoiceManifest) { m.TotalBytes++ }},
		{"virtual_too_large", func(m *VoiceManifest) {
			m.SampleRate = 96000
			m.TotalDurationMS = 30_000_000
		}},
		{"index_zero", func(m *VoiceManifest) { m.Cues[0].Index = 0 }},
	}
	for _, tc := range cases {
		m := clone()
		tc.mutate(m)
		if err := m.validate(testVoiceJobID); err == nil {
			t.Errorf("%s: invalid manifest accepted", tc.name)
		}
	}

	// 20001 cues exceed the manifest cue limit.
	many := clone()
	many.Cues = make([]VoiceManifestCue, 20001)
	var totalBytes int64
	for i := range many.Cues {
		cue := VoiceManifestCue{
			Index: i + 1, CueIndex: i,
			StartMS: int64(i), EndMS: int64(i),
			StartSample: int64(i), Samples: 1,
			DurationMS: 0, Bytes: 46, Clip: "voice.cue." + pad5(i+1) + ".wav",
		}
		totalBytes += cue.Bytes
		many.Cues[i] = cue
	}
	many.TotalBytes = totalBytes
	many.TotalDurationMS = 20001
	if err := many.validate(testVoiceJobID); err == nil || !strings.Contains(err.Error(), "20000") {
		t.Fatalf("cue limit error = %v", err)
	}
}

func pad5(n int) string {
	s := strconv.Itoa(n)
	for len(s) < 5 {
		s = "0" + s
	}
	return s
}

func TestLoadVoiceManifest(t *testing.T) {
	good := testVoiceManifest()
	raw, err := json.Marshal(good)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, voiceManifestFileName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, loadedRaw, err := loadVoiceManifest(dir, testVoiceJobID)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.JobID != testVoiceJobID || len(loaded.Cues) != 2 || !bytes.Equal(loadedRaw, raw) {
		t.Fatalf("loaded manifest mismatch: %+v", loaded)
	}
	if _, _, err := loadVoiceManifest(dir, "ffffffffffffffff"); err == nil {
		t.Fatal("load must validate job_id")
	}

	// Oversized manifest file (> 2 MiB) is rejected.
	bigDir := t.TempDir()
	big := append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), maxVoiceManifestBytes)...)
	if err := os.WriteFile(filepath.Join(bigDir, voiceManifestFileName), big, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadVoiceManifest(bigDir, testVoiceJobID); err == nil || !strings.Contains(err.Error(), "лимита") {
		t.Fatalf("oversized manifest error = %v", err)
	}

	// Corrupt JSON is rejected.
	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, voiceManifestFileName), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadVoiceManifest(badDir, testVoiceJobID); err == nil {
		t.Fatal("corrupt manifest must be rejected")
	}

	// Missing file returns an error.
	if _, _, err := loadVoiceManifest(t.TempDir(), testVoiceJobID); err == nil {
		t.Fatal("missing manifest must error")
	}
}

func TestVoiceWAVReaderFullReadAndSeek(t *testing.T) {
	dir := t.TempDir()
	m, clip1, clip2 := writeTestVoiceClips(t, dir)
	expected := expectedVirtualWAV(m, clip1, clip2)
	total := int64(len(expected))
	if total != 44+8000*2 {
		t.Fatalf("expected virtual size = %d, want %d", total, 44+8000*2)
	}

	reader, err := newVoiceWAVReader(dir, m)
	if err != nil {
		t.Fatalf("newVoiceWAVReader: %v", err)
	}
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("close reader: %v", err)
	}
	if !bytes.Equal(got, expected) {
		t.Fatalf("virtual WAV mismatch: got %d bytes, want %d", len(got), len(expected))
	}
	if string(got[0:4]) != "RIFF" || string(got[8:12]) != "WAVE" || string(got[36:40]) != "data" {
		t.Fatalf("invalid virtual WAV header: %q", got[:44])
	}
	if dataSize := binary.LittleEndian.Uint32(got[40:44]); dataSize != 8000*2 {
		t.Fatalf("data size in header = %d, want %d", dataSize, 8000*2)
	}
	if riffSize := binary.LittleEndian.Uint32(got[4:8]); riffSize != uint32(36+8000*2) {
		t.Fatalf("RIFF size in header = %d", riffSize)
	}
	// Silence before clip 1, clip 1 samples, silence between clips, clip 2 samples, trailing silence.
	if binary.LittleEndian.Uint16(got[44:46]) != 0 {
		t.Fatal("expected silence at start")
	}
	clip1Start := 44 + 800*2
	if sample := int16(binary.LittleEndian.Uint16(got[clip1Start : clip1Start+2])); sample != 1111 {
		t.Fatalf("clip1 first sample = %d, want 1111", sample)
	}
	clip1End := 44 + (800+80)*2
	if binary.LittleEndian.Uint16(got[clip1End-2:clip1End]) != 1111 {
		t.Fatal("clip1 last sample missing")
	}
	if binary.LittleEndian.Uint16(got[clip1End:clip1End+2]) != 0 {
		t.Fatal("expected silence after clip 1")
	}
	clip2Start := 44 + 4000*2
	if sample := int16(binary.LittleEndian.Uint16(got[clip2Start : clip2Start+2])); sample != -2222 {
		t.Fatalf("clip2 first sample = %d, want -2222", sample)
	}
	clip2End := 44 + (4000+160)*2
	if binary.LittleEndian.Uint16(got[clip2End:clip2End+2]) != 0 {
		t.Fatal("expected trailing silence")
	}

	// Odd-sized chunk reads reproduce exactly the same bytes.
	chunkReader, err := newVoiceWAVReader(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	var chunked []byte
	buf := make([]byte, 7)
	for {
		n, err := chunkReader.Read(buf)
		chunked = append(chunked, buf[:n]...)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("chunked read: %v", err)
		}
		if n == 0 {
			t.Fatal("chunked read made no progress")
		}
	}
	if err := chunkReader.Close(); err != nil {
		t.Fatalf("close chunk reader: %v", err)
	}
	if !bytes.Equal(chunked, expected) {
		t.Fatal("chunked read mismatch")
	}

	r2, err := newVoiceWAVReader(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	if off, err := r2.Seek(0, io.SeekStart); err != nil || off != 0 {
		t.Fatalf("SeekStart = %d, %v", off, err)
	}
	header := make([]byte, wavHeaderSize)
	if _, err := io.ReadFull(r2, header); err != nil || !bytes.Equal(header, expected[:wavHeaderSize]) {
		t.Fatalf("header read: %v", err)
	}
	if off, err := r2.Seek(-1, io.SeekEnd); err != nil || off != total-1 {
		t.Fatalf("SeekEnd(-1) = %d, %v", off, err)
	}
	one := make([]byte, 1)
	if n, err := r2.Read(one); err != nil || n != 1 || one[0] != expected[total-1] {
		t.Fatalf("read at end-1: n=%d err=%v", n, err)
	}
	if n, err := r2.Read(one); !errors.Is(err, io.EOF) || n != 0 {
		t.Fatalf("read past end: n=%d err=%v", n, err)
	}
	if off, err := r2.Seek(0, io.SeekEnd); err != nil || off != total {
		t.Fatalf("SeekEnd(0) = %d, %v", off, err)
	}
	if n, err := r2.Read(one); !errors.Is(err, io.EOF) || n != 0 {
		t.Fatalf("read at EOF: n=%d err=%v", n, err)
	}
	// Arbitrary Seek: start of clip 2 data.
	clip2Pos := int64(44 + 4000*2)
	if off, err := r2.Seek(clip2Pos, io.SeekStart); err != nil || off != clip2Pos {
		t.Fatalf("SeekStart clip2 = %d, %v", off, err)
	}
	part := make([]byte, 20)
	if _, err := io.ReadFull(r2, part); err != nil || !bytes.Equal(part, expected[clip2Pos:clip2Pos+20]) {
		t.Fatalf("clip2 read mismatch: %v", err)
	}
	// SeekCurrent relative.
	if off, err := r2.Seek(-20, io.SeekCurrent); err != nil || off != clip2Pos {
		t.Fatalf("SeekCurrent(-20) = %d, %v", off, err)
	}
	// Seek beyond end is allowed; Read returns EOF.
	if off, err := r2.Seek(total+10, io.SeekStart); err != nil || off != total+10 {
		t.Fatalf("Seek beyond end = %d, %v", off, err)
	}
	if n, err := r2.Read(one); !errors.Is(err, io.EOF) || n != 0 {
		t.Fatalf("read beyond end: n=%d err=%v", n, err)
	}
	if _, err := r2.Seek(-1, io.SeekStart); err == nil {
		t.Fatal("negative seek must fail")
	}
	if _, err := r2.Seek(0, 12345); err == nil {
		t.Fatal("unknown whence must fail")
	}
	if err := r2.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := r2.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, err := r2.Read(one); err == nil {
		t.Fatal("read after Close must fail")
	}
	if _, err := r2.Seek(0, io.SeekStart); err == nil {
		t.Fatal("seek after Close must fail")
	}
}

func TestVoiceWAVReaderCorruptionAndMissingClip(t *testing.T) {
	t.Run("missing clip", func(t *testing.T) {
		dir := t.TempDir()
		m, _, _ := writeTestVoiceClips(t, dir)
		if err := os.Remove(filepath.Join(dir, m.Cues[0].Clip)); err != nil {
			t.Fatal(err)
		}
		reader, err := newVoiceWAVReader(dir, m)
		if err != nil {
			t.Fatal(err)
		}
		_, readErr := io.ReadAll(reader)
		_ = reader.Close()
		if readErr == nil {
			t.Fatal("missing clip must return an error")
		}
	})
	t.Run("corrupt clip header", func(t *testing.T) {
		dir := t.TempDir()
		m, _, _ := writeTestVoiceClips(t, dir)
		path := filepath.Join(dir, m.Cues[1].Clip)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// Break the data chunk size while keeping the file length.
		binary.LittleEndian.PutUint32(data[40:44], 12345)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		reader, err := newVoiceWAVReader(dir, m)
		if err != nil {
			t.Fatal(err)
		}
		_, readErr := io.ReadAll(reader)
		_ = reader.Close()
		if readErr == nil {
			t.Fatal("corrupt clip must return an error")
		}
	})
	t.Run("truncated clip", func(t *testing.T) {
		dir := t.TempDir()
		m, _, _ := writeTestVoiceClips(t, dir)
		path := filepath.Join(dir, m.Cues[0].Clip)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data[:60], 0o644); err != nil {
			t.Fatal(err)
		}
		reader, err := newVoiceWAVReader(dir, m)
		if err != nil {
			t.Fatal(err)
		}
		_, readErr := io.ReadAll(reader)
		_ = reader.Close()
		if readErr == nil {
			t.Fatal("truncated clip must return an error")
		}
	})
}

func TestVoiceWAVReaderServeContent(t *testing.T) {
	dir := t.TempDir()
	m, clip1, clip2 := writeTestVoiceClips(t, dir)
	expected := expectedVirtualWAV(m, clip1, clip2)
	total := int64(len(expected))
	modTime := time.Unix(1_700_000_000, 0).UTC()

	serve := func(method, rangeHeader string) *httptest.ResponseRecorder {
		t.Helper()
		reader, err := newVoiceWAVReader(dir, m)
		if err != nil {
			t.Fatalf("newVoiceWAVReader: %v", err)
		}
		defer reader.Close()
		req := httptest.NewRequest(method, "/api/v1/localization/files/"+testVoiceJobID+"/voice.ru.wav", nil)
		if rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
		rec := httptest.NewRecorder()
		http.ServeContent(rec, req, "voice.ru.wav", modTime, reader)
		return rec
	}

	rec := serve(http.MethodGet, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("full GET status = %d", rec.Code)
	}
	if rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("Accept-Ranges = %q", rec.Header().Get("Accept-Ranges"))
	}
	if cl := rec.Header().Get("Content-Length"); cl != strconv.FormatInt(total, 10) {
		t.Fatalf("Content-Length = %q, want %d", cl, total)
	}
	if !bytes.Equal(rec.Body.Bytes(), expected) {
		t.Fatalf("full GET body mismatch: len=%d want=%d", rec.Body.Len(), len(expected))
	}

	// Range covering the 44-byte header.
	rec = serve(http.MethodGet, "bytes=0-43")
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("header range status = %d", rec.Code)
	}
	if rec.Body.Len() != 44 || string(rec.Body.Bytes()[:4]) != "RIFF" {
		t.Fatalf("header range body invalid: len=%d", rec.Body.Len())
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes 0-43/"+strconv.FormatInt(total, 10) {
		t.Fatalf("header range Content-Range = %q", cr)
	}
	if !bytes.Equal(rec.Body.Bytes(), expected[:44]) {
		t.Fatal("header range mismatch")
	}

	// Middle range spanning clip data and silence.
	start := int64(44 + 800*2 - 10)
	end := start + 99
	rec = serve(http.MethodGet, "bytes="+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10))
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("middle range status = %d", rec.Code)
	}
	wantRange := expected[start : end+1]
	if !bytes.Equal(rec.Body.Bytes(), wantRange) {
		t.Fatalf("middle range mismatch: got %d bytes, want %d", rec.Body.Len(), len(wantRange))
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10)+"/"+strconv.FormatInt(total, 10) {
		t.Fatalf("middle range Content-Range = %q", cr)
	}

	// HEAD returns headers without a body.
	rec = serve(http.MethodHead, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD status = %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("HEAD body len = %d, want 0", rec.Body.Len())
	}
	if cl := rec.Header().Get("Content-Length"); cl != strconv.FormatInt(total, 10) {
		t.Fatalf("HEAD Content-Length = %q", cl)
	}

	// Unsatisfiable range -> 416.
	rec = serve(http.MethodGet, "bytes=999999999-")
	if rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("unsatisfiable range status = %d, want 416", rec.Code)
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes */"+strconv.FormatInt(total, 10) {
		t.Fatalf("416 Content-Range = %q", cr)
	}
}
