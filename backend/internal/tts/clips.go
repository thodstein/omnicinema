package tts

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
)

const (
	// DefaultMaxClipDuration bounds one synthesized cue clip when no explicit
	// limit is configured.
	DefaultMaxClipDuration = 30 * time.Second
	// MaxClipDurationLimit is the hard upper bound for a cue clip.
	MaxClipDurationLimit = 120 * time.Second
)

// ErrAudioLimitExceeded is returned when the total voice-clip size exceeds the
// configured max_audio_bytes limit.
var ErrAudioLimitExceeded = errors.New("превышен лимит общего размера аудио")

// ClipOptions controls per-cue voice synthesis. Unlike BuildVoiceTimeline it
// does not assemble a full WAV in memory: every spoken cue is emitted as a
// small WAV clip via WriteClip so the Hub can stream/assemble a virtual track
// on demand and clients can play cues individually.
type ClipOptions struct {
	Voice           string
	Speed           float64 // 1.0 = normal; >1 faster
	TotalDuration   time.Duration
	MaxDuration     time.Duration
	MaxClipDuration time.Duration
	MaxTotalBytes   int64
	Workers         int // parallel cue synthesis workers, 1..4 (0 = 1)
	Progress        func(done, total int)
	WriteClip       func(info ClipInfo, wav []byte) error
}

// ClipInfo describes one written cue clip.
type ClipInfo struct {
	Index      int           // 1-based clip sequence number in timeline order
	CueIndex   int           // 0-based index of the source cue
	Start      time.Duration // absolute timeline start
	End        time.Duration // cue end clamped to clip trim limit / timeline duration
	Duration   time.Duration // actual clip duration after trim/fade
	SampleRate int
	Samples    int // PCM sample count (16-bit mono)
	Bytes      int // len(wav)
	Trimmed    bool
}

// ClipTimeline summarizes a cue-based synthesis run without holding the full
// timeline audio in memory.
type ClipTimeline struct {
	SampleRate      int
	TotalSamples    int
	DurationSeconds float64
	SpokenCues      int
	TotalCues       int
	TrimmedCues     int
	Clips           []ClipInfo
	TotalBytes      int64
}

type clipJob struct {
	index     int // 1-based timeline sequence for file naming
	cueIndex  int // 0-based source cue index
	text      string
	start     time.Duration
	end       time.Duration
	targetDur time.Duration
	trimLimit time.Duration
}

type clipResult struct {
	job *clipJob
	pcm PCM
	err error
}

// BuildCueClips synthesizes every speakable cue with a bounded parallel worker
// pool, fits long lines with Piper's length_scale, trims overlaps to the next
// spoken cue (with a short fade-out) and hands each finished clip to
// WriteClip. Samples are scaled by 0.8 to match the original mixed voice-over
// track.
func BuildCueClips(ctx context.Context, synth Synthesizer, cues []subtitles.Cue, opts ClipOptions) (*ClipTimeline, error) {
	if synth == nil {
		return nil, errors.New("TTS-синтезатор не настроен")
	}
	if opts.WriteClip == nil {
		return nil, errors.New("не задан приёмник cue-клипов")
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
	hardEnd := opts.TotalDuration
	if hardEnd <= 0 {
		hardEnd = cues[len(cues)-1].End + 500*time.Millisecond
	}
	if hardEnd > maxDuration {
		hardEnd = maxDuration
	}
	maxClip := opts.MaxClipDuration
	if maxClip <= 0 {
		maxClip = DefaultMaxClipDuration
	}
	if maxClip > MaxClipDurationLimit {
		maxClip = MaxClipDurationLimit
	}
	total := len(cues)
	done := 0
	reportProgress := func(n int) {
		done += n
		if done > total {
			done = total
		}
		if opts.Progress != nil {
			opts.Progress(done, total)
		}
	}

	type planned struct {
		cueIndex  int
		text      string
		start     time.Duration
		end       time.Duration
		targetDur time.Duration
	}
	spoken := make([]planned, 0, total)
	for i, cue := range cues {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		text := subtitles.StripMarkup(cue.Text)
		if skipCueText(text) {
			reportProgress(1)
			continue
		}
		start := cue.Start
		if start < 0 {
			start = 0
		}
		if start >= hardEnd {
			reportProgress(1)
			continue
		}
		spoken = append(spoken, planned{
			cueIndex:  i,
			text:      text,
			start:     start,
			end:       cue.End,
			targetDur: cue.End - cue.Start,
		})
	}
	if len(spoken) == 0 {
		return nil, errors.New("нет озвучиваемых реплик (только музыка/титры)")
	}
	sort.SliceStable(spoken, func(i, j int) bool {
		if spoken[i].start == spoken[j].start {
			return spoken[i].cueIndex < spoken[j].cueIndex
		}
		return spoken[i].start < spoken[j].start
	})
	// Skip cues sharing the exact same start: one clip per timeline position
	// keeps the manifest strictly non-overlapping.
	filtered := make([]planned, 0, len(spoken))
	for i, item := range spoken {
		if i > 0 && item.start <= filtered[len(filtered)-1].start {
			reportProgress(1)
			continue
		}
		filtered = append(filtered, item)
	}
	jobs := make([]clipJob, 0, len(filtered))
	for i, item := range filtered {
		trimLimit := maxClip
		if remaining := hardEnd - item.start; remaining > 0 && remaining < trimLimit {
			trimLimit = remaining
		}
		if i+1 < len(filtered) {
			if gap := filtered[i+1].start - item.start; gap > 0 && gap < trimLimit {
				trimLimit = gap
			}
		}
		if trimLimit <= 0 {
			reportProgress(1)
			continue
		}
		end := item.end
		if limitEnd := item.start + trimLimit; end > limitEnd {
			end = limitEnd
		}
		jobs = append(jobs, clipJob{
			index:     len(jobs) + 1,
			cueIndex:  item.cueIndex,
			text:      item.text,
			start:     item.start,
			end:       end,
			targetDur: item.targetDur,
			trimLimit: trimLimit,
		})
	}
	if len(jobs) == 0 {
		return nil, errors.New("нет озвучиваемых реплик (только музыка/титры)")
	}

	workers := opts.Workers
	if workers <= 0 {
		workers = 1
	}
	if workers > 4 {
		workers = 4
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobCh := make(chan *clipJob)
	resCh := make(chan clipResult, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobCh {
				res := synthesizeCue(runCtx, synth, *job, opts.Voice, baseScale)
				select {
				case resCh <- res:
				case <-runCtx.Done():
					return
				}
				if res.err != nil {
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobCh)
		for i := range jobs {
			select {
			case jobCh <- &jobs[i]:
			case <-runCtx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(resCh)
	}()

	result := &ClipTimeline{TotalCues: total}
	var (
		firstErr   error
		sampleRate int
		clips      = make([]ClipInfo, 0, len(jobs))
		trimmed    int
		totalBytes int64
	)
	for res := range resCh {
		if firstErr != nil {
			continue
		}
		if res.err != nil {
			firstErr = res.err
			cancel()
			continue
		}
		pcm := res.pcm
		if pcm.SampleRate <= 0 || len(pcm.Samples) == 0 {
			firstErr = fmt.Errorf("озвучка реплики %d: пустой WAV", res.job.cueIndex+1)
			cancel()
			continue
		}
		if sampleRate == 0 {
			sampleRate = pcm.SampleRate
		} else if pcm.SampleRate != sampleRate {
			pcm.Samples = ResampleMono(pcm.Samples, pcm.SampleRate, sampleRate)
			pcm.SampleRate = sampleRate
		}
		maxSamples := int(math.Round(res.job.trimLimit.Seconds() * float64(sampleRate)))
		if maxSamples <= 0 {
			reportProgress(1)
			continue
		}
		wasTrimmed := false
		if len(pcm.Samples) > maxSamples {
			pcm.Samples = pcm.Samples[:maxSamples]
			wasTrimmed = true
			applyFadeOut(pcm.Samples, sampleRate, 10*time.Millisecond)
		}
		if wasTrimmed {
			trimmed++
		}
		// Match BuildVoiceTimeline mixing gain (each cue at 80 %).
		scaled := make([]int16, len(pcm.Samples))
		for i, s := range pcm.Samples {
			scaled[i] = int16(int32(s) * 8 / 10)
		}
		wav := EncodeWAV(scaled, sampleRate)
		if opts.MaxTotalBytes > 0 && totalBytes+int64(len(wav)) > opts.MaxTotalBytes {
			firstErr = fmt.Errorf("%w: %d байт (лимит %d)", ErrAudioLimitExceeded, totalBytes+int64(len(wav)), opts.MaxTotalBytes)
			cancel()
			continue
		}
		duration := time.Duration(float64(len(scaled)) / float64(sampleRate) * float64(time.Second))
		info := ClipInfo{
			Index:      res.job.index,
			CueIndex:   res.job.cueIndex,
			Start:      res.job.start,
			End:        res.job.end,
			Duration:   duration,
			SampleRate: sampleRate,
			Samples:    len(scaled),
			Bytes:      len(wav),
			Trimmed:    wasTrimmed,
		}
		if err := opts.WriteClip(info, wav); err != nil {
			firstErr = fmt.Errorf("сохранение озвучки реплики %d: %w", res.job.cueIndex+1, err)
			cancel()
			continue
		}
		totalBytes += int64(len(wav))
		clips = append(clips, info)
		reportProgress(1)
	}
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(clips) == 0 || sampleRate <= 0 {
		return nil, errors.New("нет озвучиваемых реплик (только музыка/титры)")
	}
	totalSamples := int(math.Round(hardEnd.Seconds() * float64(sampleRate)))
	if totalSamples < 1 {
		totalSamples = 1
	}
	sort.Slice(clips, func(i, j int) bool {
		if clips[i].Start == clips[j].Start {
			return clips[i].CueIndex < clips[j].CueIndex
		}
		return clips[i].Start < clips[j].Start
	})
	result.SampleRate = sampleRate
	result.TotalSamples = totalSamples
	result.DurationSeconds = float64(totalSamples) / float64(sampleRate)
	result.SpokenCues = len(clips)
	result.TrimmedCues = trimmed
	result.Clips = clips
	result.TotalBytes = totalBytes
	return result, nil
}

func applyFadeOut(samples []int16, sampleRate int, fade time.Duration) {
	if len(samples) == 0 || sampleRate <= 0 || fade <= 0 {
		return
	}
	n := int(math.Round(fade.Seconds() * float64(sampleRate)))
	if n > len(samples) {
		n = len(samples)
	}
	if n < 2 {
		samples[len(samples)-1] = 0
		return
	}
	start := len(samples) - n
	for i := 0; i < n; i++ {
		gain := 1.0 - float64(i+1)/float64(n)
		samples[start+i] = int16(float64(samples[start+i]) * gain)
	}
}

func synthesizeCue(ctx context.Context, synth Synthesizer, job clipJob, voice string, baseScale float64) clipResult {
	wav, err := synth.Synthesize(ctx, job.text, SynthOptions{Voice: voice, LengthScale: baseScale})
	if err != nil {
		return clipResult{job: &job, err: fmt.Errorf("озвучка реплики %d: %w", job.cueIndex+1, err)}
	}
	pcm, err := ParseWAV(wav)
	if err != nil {
		return clipResult{job: &job, err: fmt.Errorf("озвучка реплики %d: %w", job.cueIndex+1, err)}
	}
	if job.targetDur > 0 && pcm.Duration() > job.targetDur.Seconds()*1.08 {
		factor := job.targetDur.Seconds() / pcm.Duration()
		adjusted := baseScale * factor * 0.97
		if adjusted < 0.45 {
			adjusted = 0.45
		}
		if adjusted < baseScale*0.98 {
			wav2, err2 := synth.Synthesize(ctx, job.text, SynthOptions{Voice: voice, LengthScale: adjusted})
			if err2 == nil {
				if pcm2, err3 := ParseWAV(wav2); err3 == nil && pcm2.Duration() < pcm.Duration() {
					pcm = pcm2
				}
			}
		}
	}
	return clipResult{job: &job, pcm: pcm}
}
