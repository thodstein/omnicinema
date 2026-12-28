package localization

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/tts"
)

const (
	// VoiceManifestFormatV1 is the format identifier of the cue voice manifest
	// (voice.cues.json) used to stream synthesized voice tracks.
	VoiceManifestFormatV1 = "oc-voice-cues-v1"
	// VoiceManifestVersion is the current cue manifest version.
	VoiceManifestVersion = 1

	voiceManifestFileName = "voice.cues.json"
	voiceWAVFileName      = "voice.ru.wav"
	voiceClipNamePattern  = `^voice\.cue\.\d{5}\.wav$`

	maxVoiceManifestBytes    = 2 << 20
	maxVoiceManifestCues     = 20000
	maxVoiceManifestDuration = 4 * 60 * 60 * 1000 // 4 hours in ms
	minVoiceSampleRate       = 8000
	maxVoiceSampleRate       = 96000
	wavHeaderSize            = 44
)

var voiceClipNameRe = regexp.MustCompile(voiceClipNamePattern)

// VoiceManifestCue describes one synthesized cue clip in the timeline.
type VoiceManifestCue struct {
	Index       int    `json:"index"`
	CueIndex    int    `json:"cue_index"`
	StartMS     int64  `json:"start_ms"`
	EndMS       int64  `json:"end_ms"`
	StartSample int64  `json:"start_sample"`
	Samples     int64  `json:"samples"`
	DurationMS  int64  `json:"duration_ms"`
	Bytes       int64  `json:"bytes"`
	Trimmed     bool   `json:"trimmed"`
	Clip        string `json:"clip"`
}

// VoiceManifest is the persisted voice.cues.json document. It lets Hub serve a
// virtual full WAV track (assembled from non-overlapping cue clips on demand)
// without keeping the whole voice track on disk.
type VoiceManifest struct {
	Format          string             `json:"format"`
	Version         int                `json:"version"`
	JobID           string             `json:"job_id"`
	Voice           string             `json:"voice"`
	Speed           float64            `json:"speed"`
	SampleRate      int                `json:"sample_rate"`
	Channels        int                `json:"channels"`
	BitsPerSample   int                `json:"bits_per_sample"`
	Container       string             `json:"container"`
	Encoding        string             `json:"encoding"`
	TotalDurationMS int64              `json:"total_duration_ms"`
	TotalSpeechMS   int64              `json:"total_speech_ms"`
	SpokenCues      int                `json:"spoken_cues"`
	TotalCues       int                `json:"total_cues"`
	TrimmedCues     int                `json:"trimmed_cues"`
	TotalBytes      int64              `json:"total_bytes"`
	Cues            []VoiceManifestCue `json:"cues"`
}

// TotalSamples returns the number of mono 16-bit PCM samples in the virtual
// track (derived from the duration and never shorter than the last clip).
func (m *VoiceManifest) TotalSamples() int64 {
	if m == nil || m.SampleRate <= 0 {
		return 0
	}
	total := int64(math.Round(float64(m.TotalDurationMS) * float64(m.SampleRate) / 1000.0))
	if total < 0 {
		total = 0
	}
	var lastEnd int64
	for _, cue := range m.Cues {
		if end := cue.StartSample + cue.Samples; end > lastEnd {
			lastEnd = end
		}
	}
	if lastEnd > total {
		total = lastEnd
	}
	return total
}

// validate enforces the cue manifest invariants. expectedJobID may be omitted
// or empty to only check the document shape.
func (m *VoiceManifest) validate(expectedJobID ...string) error {
	if m == nil {
		return errors.New("манифест озвучки отсутствует")
	}
	expectedID := ""
	if len(expectedJobID) > 0 {
		expectedID = expectedJobID[0]
	}
	if m.Format != VoiceManifestFormatV1 {
		return fmt.Errorf("неизвестный формат манифеста озвучки %q", m.Format)
	}
	if m.Version != VoiceManifestVersion {
		return fmt.Errorf("неподдерживаемая версия манифеста озвучки %d", m.Version)
	}
	if !jobIDRe.MatchString(m.JobID) {
		return fmt.Errorf("некорректный job_id в манифесте озвучки %q", m.JobID)
	}
	if expectedID != "" && m.JobID != expectedID {
		return fmt.Errorf("job_id манифеста озвучки %q не совпадает с заданием %q", m.JobID, expectedID)
	}
	if m.SampleRate < minVoiceSampleRate || m.SampleRate > maxVoiceSampleRate {
		return fmt.Errorf("sample_rate %d вне диапазона %d..%d", m.SampleRate, minVoiceSampleRate, maxVoiceSampleRate)
	}
	if m.Channels != 1 {
		return fmt.Errorf("поддерживается только моно (channels=1), получено %d", m.Channels)
	}
	if m.BitsPerSample != 16 {
		return fmt.Errorf("поддерживается только 16-битный PCM, получено %d", m.BitsPerSample)
	}
	if m.Container != "wav" {
		return fmt.Errorf("контейнер манифеста озвучки %q не поддерживается", m.Container)
	}
	if m.Encoding != "pcm_s16le" {
		return fmt.Errorf("кодировка манифеста озвучки %q не поддерживается", m.Encoding)
	}
	if len(m.Cues) == 0 {
		return errors.New("манифест озвучки не содержит озвученных реплик")
	}
	if len(m.Cues) > maxVoiceManifestCues {
		return fmt.Errorf("слишком много реплик в манифесте озвучки: %d (лимит %d)", len(m.Cues), maxVoiceManifestCues)
	}
	seenClip := make(map[string]bool, len(m.Cues))
	var (
		sumBytes int64
		maxEndMS int64
	)
	for i := range m.Cues {
		cue := &m.Cues[i]
		if cue.Index < 1 {
			return fmt.Errorf("реестр cue[%d]: index должен быть >= 1", i)
		}
		if cue.CueIndex < 0 {
			return fmt.Errorf("реестр cue[%d]: cue_index не может быть отрицательным", i)
		}
		if cue.Clip == "" || !voiceClipNameRe.MatchString(cue.Clip) {
			return fmt.Errorf("реестр cue[%d]: некорректное имя клипа %q", i, cue.Clip)
		}
		if seenClip[cue.Clip] {
			return fmt.Errorf("реестр cue[%d]: дублирующийся клип %q", i, cue.Clip)
		}
		seenClip[cue.Clip] = true
		if cue.Samples <= 0 {
			return fmt.Errorf("реестр cue[%d]: samples должен быть > 0", i)
		}
		if cue.StartSample < 0 {
			return fmt.Errorf("реестр cue[%d]: start_sample не может быть отрицательным", i)
		}
		if cue.Samples > (math.MaxInt64-wavHeaderSize)/2 {
			return fmt.Errorf("реестр cue[%d]: samples=%d слишком велико", i, cue.Samples)
		}
		if cue.StartSample > math.MaxInt64-cue.Samples {
			return fmt.Errorf("реестр cue[%d]: start_sample+samples переполняет int64", i)
		}
		expectedBytes := int64(wavHeaderSize) + cue.Samples*2
		if cue.Bytes != expectedBytes {
			return fmt.Errorf("реестр cue[%d]: bytes=%d не соответствует samples=%d (ожидалось %d)",
				i, cue.Bytes, cue.Samples, expectedBytes)
		}
		if cue.StartMS < 0 || cue.DurationMS < 0 {
			return fmt.Errorf("реестр cue[%d]: отрицательные тайминги", i)
		}
		if cue.EndMS > maxEndMS {
			maxEndMS = cue.EndMS
		}
		if i > 0 {
			prev := &m.Cues[i-1]
			if cue.StartSample < prev.StartSample+prev.Samples {
				return fmt.Errorf("реестр cue[%d]: клипы перекрываются (%d < %d)",
					i, cue.StartSample, prev.StartSample+prev.Samples)
			}
			if cue.StartMS < prev.StartMS {
				return fmt.Errorf("реестр cue[%d]: start_ms убывает (%d < %d)", i, cue.StartMS, prev.StartMS)
			}
		}
		if cue.Bytes > math.MaxInt64-sumBytes {
			return fmt.Errorf("реестр cue[%d]: сумма bytes переполняет int64", i)
		}
		sumBytes += cue.Bytes
	}
	if m.TotalBytes != sumBytes {
		return fmt.Errorf("total_bytes=%d не совпадает с суммой клипов %d", m.TotalBytes, sumBytes)
	}
	if m.TotalDurationMS < 0 {
		return errors.New("total_duration_ms не может быть отрицательным")
	}
	if m.TotalDurationMS > maxVoiceManifestDuration {
		return fmt.Errorf("total_duration_ms=%d превышает предел %d мс", m.TotalDurationMS, maxVoiceManifestDuration)
	}
	if m.TotalDurationMS < maxEndMS {
		return fmt.Errorf("total_duration_ms=%d меньше последнего end_ms=%d", m.TotalDurationMS, maxEndMS)
	}
	totalSamples := m.TotalSamples()
	if totalSamples <= 0 {
		return errors.New("нулевая длительность виртуальной дорожки")
	}
	if totalSamples > (math.MaxInt64-wavHeaderSize)/2 {
		return errors.New("переполнение размера виртуальной WAV-дорожки")
	}
	virtualSize := int64(wavHeaderSize) + totalSamples*2
	if virtualSize >= int64(1)<<32 {
		return fmt.Errorf("виртуальная WAV-дорожка превышает предел 4 ГиБ (%d байт)", virtualSize)
	}
	return nil
}

// buildVoiceManifest converts a cue synthesis timeline into the persisted
// voice.cues.json document and validates it.
func buildVoiceManifest(jobID string, req JobRequest, timeline *tts.ClipTimeline) (*VoiceManifest, error) {
	if timeline == nil {
		return nil, errors.New("нет данных озвучки")
	}
	if timeline.SampleRate < minVoiceSampleRate || timeline.SampleRate > maxVoiceSampleRate {
		return nil, fmt.Errorf("некорректная частота дискретизации озвучки: %d", timeline.SampleRate)
	}
	if len(timeline.Clips) == 0 {
		return nil, errors.New("нет озвученных реплик")
	}
	if len(timeline.Clips) > maxVoiceManifestCues {
		return nil, fmt.Errorf("слишком много реплик озвучки: %d (лимит %d)", len(timeline.Clips), maxVoiceManifestCues)
	}
	manifest := &VoiceManifest{
		Format:          VoiceManifestFormatV1,
		Version:         VoiceManifestVersion,
		JobID:           jobID,
		Voice:           req.Voice,
		Speed:           req.Speed,
		SampleRate:      timeline.SampleRate,
		Channels:        1,
		BitsPerSample:   16,
		Container:       "wav",
		Encoding:        "pcm_s16le",
		TotalDurationMS: int64(math.Round(timeline.DurationSeconds * 1000)),
		SpokenCues:      timeline.SpokenCues,
		TotalCues:       timeline.TotalCues,
		TrimmedCues:     timeline.TrimmedCues,
		Cues:            make([]VoiceManifestCue, 0, len(timeline.Clips)),
	}
	var totalBytes, totalSpeech int64
	for _, clip := range timeline.Clips {
		startSample := int64(math.Round(float64(clip.Start) / float64(time.Second) * float64(timeline.SampleRate)))
		durationMS := clip.Duration.Milliseconds()
		cue := VoiceManifestCue{
			Index:       clip.Index,
			CueIndex:    clip.CueIndex,
			StartMS:     clip.Start.Milliseconds(),
			EndMS:       clip.End.Milliseconds(),
			StartSample: startSample,
			Samples:     int64(clip.Samples),
			DurationMS:  durationMS,
			Bytes:       int64(clip.Bytes),
			Trimmed:     clip.Trimmed,
			Clip:        fmt.Sprintf("voice.cue.%05d.wav", clip.Index),
		}
		totalBytes += cue.Bytes
		totalSpeech += durationMS
		manifest.Cues = append(manifest.Cues, cue)
	}
	manifest.TotalBytes = totalBytes
	manifest.TotalSpeechMS = totalSpeech
	if err := manifest.validate(jobID); err != nil {
		return nil, err
	}
	return manifest, nil
}

// loadVoiceManifest reads, parses and validates voice.cues.json from jobDir.
func loadVoiceManifest(dir, jobID string) (*VoiceManifest, []byte, error) {
	path := filepath.Join(dir, voiceManifestFileName)
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if info.IsDir() {
		return nil, nil, fmt.Errorf("%s является каталогом", voiceManifestFileName)
	}
	if info.Size() > maxVoiceManifestBytes {
		return nil, nil, fmt.Errorf("манифест озвучки больше лимита %d байт", maxVoiceManifestBytes)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	if len(raw) > maxVoiceManifestBytes {
		return nil, nil, fmt.Errorf("манифест озвучки больше лимита %d байт", maxVoiceManifestBytes)
	}
	var manifest VoiceManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, nil, fmt.Errorf("манифест озвучки повреждён: %w", err)
	}
	if err := manifest.validate(jobID); err != nil {
		return nil, nil, err
	}
	return &manifest, raw, nil
}
