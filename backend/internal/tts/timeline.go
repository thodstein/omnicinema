package tts

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
)

// TimelineOptions controls voice-over track assembly.
type TimelineOptions struct {
	Voice         string
	Speed         float64 // 1.0 = normal; >1 faster
	TotalDuration time.Duration
	MaxDuration   time.Duration
	Progress      func(done, total int)
}

// TimelineResult is a finished WAV voice-over track.
type TimelineResult struct {
	WAV             []byte
	SampleRate      int
	DurationSeconds float64
	SpokenCues      int
	TotalCues       int
	TrimmedCues     int
}

// BuildVoiceTimeline synthesizes every cue with the given synthesizer, fits
// speech into cue windows by adjusting Piper's length_scale (no pitch change),
// and mixes clips onto a silent timeline at their cue start offsets.
func BuildVoiceTimeline(ctx context.Context, synth Synthesizer, cues []subtitles.Cue, opts TimelineOptions) (*TimelineResult, error) {
	if synth == nil {
		return nil, errors.New("TTS-синтезатор не настроен")
	}
	if len(cues) == 0 {
		return nil, errors.New("нет реплик для озвучки")
	}
	speed := opts.Speed
	if speed <= 0 {
		speed = 1.0
	}
	if speed < 0.5 {
		speed = 0.5
	}
	if speed > 2.0 {
		speed = 2.0
	}
	baseScale := 1.0 / speed
	maxDuration := opts.MaxDuration
	if maxDuration <= 0 {
		maxDuration = 4 * time.Hour
	}
	var (
		buffer     []int16
		sampleRate int
		spoken     int
		trimmed    int
		total      = len(cues)
	)
	ensureLen := func(n int) {
		if n > len(buffer) {
			grown := make([]int16, n)
			copy(grown, buffer)
			buffer = grown
		}
	}
	for i, cue := range cues {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		text := subtitles.StripMarkup(cue.Text)
		if skipCueText(text) {
			if opts.Progress != nil {
				opts.Progress(i+1, total)
			}
			continue
		}
		start := cue.Start
		if start < 0 {
			start = 0
		}
		if start > maxDuration {
			continue
		}
		targetDur := cue.End - cue.Start
		wav, err := synth.Synthesize(ctx, text, SynthOptions{Voice: opts.Voice, LengthScale: baseScale})
		if err != nil {
			return nil, fmt.Errorf("озвучка реплики %d: %w", i+1, err)
		}
		pcm, err := ParseWAV(wav)
		if err != nil {
			return nil, fmt.Errorf("озвучка реплики %d: %w", i+1, err)
		}
		if sampleRate == 0 {
			sampleRate = pcm.SampleRate
		} else if pcm.SampleRate != sampleRate {
			pcm.Samples = ResampleMono(pcm.Samples, pcm.SampleRate, sampleRate)
			pcm.SampleRate = sampleRate
		}
		// Fit long cues into their window by asking Piper for faster speech
		// (length_scale changes duration without shifting voice pitch).
		if targetDur > 0 && pcm.Duration() > targetDur.Seconds()*1.08 {
			factor := targetDur.Seconds() / pcm.Duration()
			adjusted := baseScale * factor * 0.97
			if adjusted < 0.45 {
				adjusted = 0.45
			}
			if adjusted < baseScale*0.98 {
				wav2, err := synth.Synthesize(ctx, text, SynthOptions{Voice: opts.Voice, LengthScale: adjusted})
				if err == nil {
					if pcm2, err2 := ParseWAV(wav2); err2 == nil {
						if pcm2.SampleRate != sampleRate {
							pcm2.Samples = ResampleMono(pcm2.Samples, pcm2.SampleRate, sampleRate)
						}
						if pcm2.Duration() < pcm.Duration() {
							pcm.Samples = pcm2.Samples
						}
					}
				}
			}
		}
		// If a clip still massively overruns its cue (and the next cue starts
		// later), allow natural overlap; only trim absurdly long outliers so
		// the track stays bounded.
		if limit := opts.MaxDuration; limit > 0 {
			remaining := limit - start
			if remaining <= 0 {
				continue
			}
			maxSamples := int(remaining.Seconds() * float64(sampleRate))
			if len(pcm.Samples) > maxSamples {
				pcm.Samples = pcm.Samples[:maxSamples]
				trimmed++
			}
		}
		startSample := int(math.Round(start.Seconds() * float64(sampleRate)))
		ensureLen(startSample + len(pcm.Samples))
		for j, sample := range pcm.Samples {
			idx := startSample + j
			sum := int32(buffer[idx]) + int32(sample)*8/10
			if sum > math.MaxInt16 {
				sum = math.MaxInt16
			} else if sum < math.MinInt16 {
				sum = math.MinInt16
			}
			buffer[idx] = int16(sum)
		}
		spoken++
		if opts.Progress != nil {
			opts.Progress(i+1, total)
		}
	}
	if spoken == 0 {
		return nil, errors.New("нет озвучиваемых реплик (только музыка/титры)")
	}
	if sampleRate <= 0 {
		return nil, errors.New("не удалось определить частоту дискретизации голоса")
	}
	targetDuration := opts.TotalDuration
	if targetDuration <= 0 {
		targetDuration = cues[len(cues)-1].End + 500*time.Millisecond
	}
	if targetDuration > maxDuration {
		targetDuration = maxDuration
	}
	targetSamples := int(math.Round(targetDuration.Seconds() * float64(sampleRate)))
	if targetSamples > len(buffer) {
		ensureLen(targetSamples)
	} else if targetSamples > 0 && targetSamples < len(buffer) {
		buffer = buffer[:targetSamples]
	}
	return &TimelineResult{
		WAV:             EncodeWAV(buffer, sampleRate),
		SampleRate:      sampleRate,
		DurationSeconds: float64(len(buffer)) / float64(sampleRate),
		SpokenCues:      spoken,
		TotalCues:       total,
		TrimmedCues:     trimmed,
	}, nil
}

func skipCueText(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return true
	}
	for _, r := range trimmed {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') ||
			(r >= 'А' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'Ё' || r == 'ё' || (r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
