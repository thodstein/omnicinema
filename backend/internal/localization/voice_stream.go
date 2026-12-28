package localization

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// voiceSegment is a cue clip placed on the virtual timeline.
type voiceSegment struct {
	startSample int64
	samples     int64
	clip        string
}

// voiceWAVReader streams a virtual full WAV voice track assembled from
// per-cue WAV clips listed in voice.cues.json. Gaps are filled with silence;
// clip bytes are read on demand from disk at offset 44 (header already
// verified on first open).
type voiceWAVReader struct {
	mu         sync.Mutex
	dir        string
	sampleRate int
	totalSize  int64
	dataSize   int64
	header     [wavHeaderSize]byte
	segments   []voiceSegment
	pos        int64
	closed     bool
}

func newVoiceWAVReader(dir string, manifest *VoiceManifest) (*voiceWAVReader, error) {
	if manifest == nil {
		return nil, errors.New("манифест озвучки отсутствует")
	}
	if err := manifest.validate(manifest.JobID); err != nil {
		return nil, err
	}
	totalSamples := manifest.TotalSamples()
	if totalSamples <= 0 {
		return nil, errors.New("нулевая длительность виртуальной дорожки")
	}
	dataSize := totalSamples * 2
	totalSize := int64(wavHeaderSize) + dataSize
	if totalSize >= int64(1)<<32 {
		return nil, fmt.Errorf("виртуальная WAV-дорожка превышает предел 4 ГиБ (%d байт)", totalSize)
	}
	segments := make([]voiceSegment, 0, len(manifest.Cues))
	for _, cue := range manifest.Cues {
		segments = append(segments, voiceSegment{
			startSample: cue.StartSample,
			samples:     cue.Samples,
			clip:        cue.Clip,
		})
	}
	sort.Slice(segments, func(i, j int) bool {
		return segments[i].startSample < segments[j].startSample
	})
	reader := &voiceWAVReader{
		dir:        dir,
		sampleRate: manifest.SampleRate,
		totalSize:  totalSize,
		dataSize:   dataSize,
		segments:   segments,
	}
	reader.header = buildVirtualWAVHeader(manifest.SampleRate, dataSize)
	return reader, nil
}

func buildVirtualWAVHeader(sampleRate int, dataSize int64) [wavHeaderSize]byte {
	var header [wavHeaderSize]byte
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(36+dataSize))
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(header[22:24], 1) // mono
	binary.LittleEndian.PutUint32(header[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(header[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(header[32:34], 2)  // block align
	binary.LittleEndian.PutUint16(header[34:36], 16) // bits per sample
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(dataSize))
	return header
}

// Read implements io.Reader. Silence gaps are returned as zero bytes; segments
// inside a clip are read from the clip file at data offset 44.
func (r *voiceWAVReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, errors.New("поток озвучки закрыт")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if r.pos >= r.totalSize {
		return 0, io.EOF
	}
	// Never report more bytes than fit in the virtual file (io.Reader contract).
	if remaining := r.totalSize - r.pos; int64(len(p)) > remaining {
		p = p[:remaining]
	}
	totalRead := 0
	for len(p) > 0 && r.pos < r.totalSize {
		if r.pos < wavHeaderSize {
			n := copy(p, r.header[r.pos:wavHeaderSize])
			r.pos += int64(n)
			p = p[n:]
			totalRead += n
			continue
		}
		dataOffset := r.pos - wavHeaderSize // byte offset inside the PCM data chunk
		segIdx := sort.Search(len(r.segments), func(i int) bool {
			end := (r.segments[i].startSample + r.segments[i].samples) * 2
			return end > dataOffset
		})
		if segIdx >= len(r.segments) {
			// Trailing silence.
			n := r.dataSize - dataOffset
			if n > int64(len(p)) {
				n = int64(len(p))
			}
			zeroFill(p[:n])
			r.pos += n
			p = p[n:]
			totalRead += int(n)
			continue
		}
		seg := r.segments[segIdx]
		segStart := seg.startSample * 2
		segEnd := (seg.startSample + seg.samples) * 2
		if dataOffset < segStart {
			// Silence before the next clip.
			n := segStart - dataOffset
			if n > int64(len(p)) {
				n = int64(len(p))
			}
			zeroFill(p[:n])
			r.pos += n
			p = p[n:]
			totalRead += int(n)
			continue
		}
		within := dataOffset - segStart
		want := segEnd - dataOffset
		if want > int64(len(p)) {
			want = int64(len(p))
		}
		if maxData := r.dataSize - dataOffset; want > maxData {
			want = maxData
		}
		if want <= 0 {
			// Defensive guard: avoid spinning on malformed geometry.
			return totalRead, io.ErrUnexpectedEOF
		}
		n, err := r.readClip(segIdx, within, p[:want])
		r.pos += int64(n)
		p = p[n:]
		totalRead += n
		if err != nil {
			return totalRead, err
		}
		if n < int(want) {
			return totalRead, io.ErrUnexpectedEOF
		}
	}
	return totalRead, nil
}

func zeroFill(p []byte) {
	for i := range p {
		p[i] = 0
	}
}

func (r *voiceWAVReader) readClip(segIdx int, within int64, dst []byte) (int, error) {
	seg := r.segments[segIdx]
	path := filepath.Join(r.dir, seg.clip)
	file, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("клип озвучки %s: %w", seg.clip, err)
	}
	defer file.Close()
	if err := verifyClipWAV(file, r.sampleRate, seg.samples); err != nil {
		return 0, fmt.Errorf("клип озвучки %s: %w", seg.clip, err)
	}
	n, err := file.ReadAt(dst, int64(wavHeaderSize)+within)
	if err != nil {
		if errors.Is(err, io.EOF) {
			if n == len(dst) {
				return n, nil
			}
			return n, io.ErrUnexpectedEOF
		}
		return n, fmt.Errorf("чтение клипа озвучки %s: %w", seg.clip, err)
	}
	if n != len(dst) {
		return n, io.ErrUnexpectedEOF
	}
	return n, nil
}

// verifyClipWAV validates the RIFF/WAVE header and data size of one clip file.
func verifyClipWAV(file *os.File, sampleRate int, samples int64) error {
	if samples <= 0 {
		return errors.New("некорректное число сэмплов")
	}
	expectedData := samples * 2
	if expectedData <= 0 {
		return errors.New("переполнение размера данных")
	}
	var header [wavHeaderSize]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return fmt.Errorf("заголовок WAV: %w", err)
	}
	if string(header[0:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return errors.New("повреждён WAV: нет заголовка RIFF/WAVE")
	}
	if string(header[12:16]) != "fmt " || binary.LittleEndian.Uint32(header[16:20]) != 16 {
		return errors.New("повреждён WAV: некорректный fmt-чанк")
	}
	if binary.LittleEndian.Uint16(header[20:22]) != 1 {
		return errors.New("повреждён WAV: поддерживается только PCM")
	}
	if binary.LittleEndian.Uint16(header[22:24]) != 1 {
		return errors.New("повреждён WAV: ожидается моно")
	}
	if int(binary.LittleEndian.Uint32(header[24:28])) != sampleRate {
		return errors.New("повреждён WAV: частота дискретизации не совпадает с манифестом")
	}
	if binary.LittleEndian.Uint16(header[34:36]) != 16 {
		return errors.New("повреждён WAV: ожидается 16 бит")
	}
	if string(header[36:40]) != "data" {
		return errors.New("повреждён WAV: нет чанка data")
	}
	dataSize := int64(binary.LittleEndian.Uint32(header[40:44]))
	if dataSize != expectedData {
		return fmt.Errorf("повреждён WAV: размер данных %d, ожидалось %d", dataSize, expectedData)
	}
	riffSize := int64(binary.LittleEndian.Uint32(header[4:8]))
	if riffSize != 36+expectedData {
		return fmt.Errorf("повреждён WAV: размер RIFF %d, ожидалось %d", riffSize, 36+expectedData)
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() || info.Size() < int64(wavHeaderSize)+expectedData {
		return fmt.Errorf("повреждён WAV: файл короче данных (%d < %d)", info.Size(), int64(wavHeaderSize)+expectedData)
	}
	return nil
}

// Seek implements io.Seeker.
func (r *voiceWAVReader) Seek(offset int64, whence int) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, errors.New("поток озвучки закрыт")
	}
	var newPos int64
	switch whence {
	case io.SeekStart:
		newPos = offset
	case io.SeekCurrent:
		newPos = r.pos + offset
	case io.SeekEnd:
		newPos = r.totalSize + offset
	default:
		return 0, errors.New("некорректный режим позиционирования")
	}
	if newPos < 0 {
		return 0, errors.New("отрицательная позиция в потоке озвучки")
	}
	r.pos = newPos
	return newPos, nil
}

// Close marks the reader closed. Clip files are opened per Read call and
// closed immediately, so no file descriptors are retained between reads.
func (r *voiceWAVReader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	return nil
}
