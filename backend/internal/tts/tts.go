// Package tts provides embedded neural text-to-speech (Piper) and timeline
// assembly for Russian voice-over tracks built from translated subtitles.
package tts

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// SynthOptions controls one synthesis request.
type SynthOptions struct {
	Voice       string
	LengthScale float64 // Piper length_scale: <1 faster, >1 slower; 0 = default 1.0
}

// Synthesizer converts text to WAV audio.
type Synthesizer interface {
	Synthesize(ctx context.Context, text string, opts SynthOptions) ([]byte, error)
}

// VoiceConfig describes a locally extracted Piper voice (fields mirror
// github.com/amitybell/piper VoiceConfig for the copied installer helpers).
type VoiceConfig struct {
	VoiceName string
	ModelCard string
	ModelFn   string
	ConfigFn  string
}

// ErrVoiceUnavailable is returned when a voice is not installed and cannot be
// downloaded.
var ErrVoiceUnavailable = errors.New("голос TTS недоступен")

// BinarySpec declares an external Piper 1.9+ binary archive for one OS.
type BinarySpec struct {
	OS                string `json:"os"`
	Version           string `json:"version"`
	URL               string `json:"url"`
	SHA256            string `json:"sha256"`
	Archive           string `json:"archive"`
	Exe               string `json:"exe"`
	EspeakData        string `json:"espeak_data"`
	MaxArchiveBytes   int64  `json:"max_archive_bytes,omitempty"`
	MaxExtractedBytes int64  `json:"max_extracted_bytes,omitempty"`
}

// VoiceSpec declares a Piper voice: either an archive (tar.gz with *.onnx +
// *.onnx.json) or separate model_url/config_url files (voice.onnx +
// voice.onnx.json). Binary is "embedded" (default) or "external".
type VoiceSpec struct {
	ID              string `json:"id"`
	Language        string `json:"language"`
	ArchiveURL      string `json:"archive_url"`
	SHA256          string `json:"sha256"`
	MaxArchiveBytes int64  `json:"max_archive_bytes,omitempty"`
	ModelURL        string `json:"model_url,omitempty"`
	ConfigURL       string `json:"config_url,omitempty"`
	ModelSHA256     string `json:"model_sha256,omitempty"`
	ConfigSHA256    string `json:"config_sha256,omitempty"`
	Binary          string `json:"binary,omitempty"`
}

// PiperOptions configures the Piper TTS engine.
type PiperOptions struct {
	DataDir           string
	Voices            []VoiceSpec
	DefaultVoice      string
	HTTPClient        *http.Client
	AllowDownload     bool
	AllowPrivateHosts bool
	Timeout           time.Duration
	Binaries          []BinarySpec
	MaxConcurrent     int // global limit of parallel Piper processes; default 2, clamp 1..8
}

// Piper is a Piper TTS engine. Embedded binaries for Windows/Linux are bundled
// via Go modules; external Piper 1.9+ binaries and voice files (archives or
// model_url+config_url) are downloaded once into DataDir when AllowDownload is
// true.
type Piper struct {
	dataDir       string
	client        *http.Client
	allowDownload bool
	allowPrivate  bool
	timeout       time.Duration
	defaultVoice  string
	binarySpecs   []BinarySpec
	maxConcurrent int

	mu       sync.Mutex
	voices   map[string]VoiceSpec
	loaded   map[string]*loadedVoice
	binaries map[string]*piperBinary
	closed   bool

	voiceGroup  singleflight.Group
	binaryGroup singleflight.Group
	sem         chan struct{}

	runSynth func(ctx context.Context, bin *piperBinary, voice *loadedVoice, text string, lengthScale float64, timeout time.Duration) ([]byte, error)
}

type piperBinary struct {
	exe       string
	dir       string
	espeakDir string
}

type loadedVoice struct {
	config VoiceConfig
	dir    string
}

// NewPiper creates the TTS engine. Binary extraction is lazy (first synthesis)
// so Hub starts quickly even if TTS is never used.
func NewPiper(opts PiperOptions) (*Piper, error) {
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		return nil, errors.New("Piper: не задан каталог данных (LOCALIZATION_DIR)")
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("Piper: каталог данных: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("Piper: каталог данных: %w", err)
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	voices := make(map[string]VoiceSpec, len(opts.Voices))
	for _, spec := range opts.Voices {
		id := strings.TrimSpace(spec.ID)
		if id == "" {
			continue
		}
		spec.ID = id
		voices[id] = spec
	}
	defaultVoice := strings.TrimSpace(opts.DefaultVoice)
	if defaultVoice == "" {
		defaultVoice = "ru-irinia-medium"
	}
	binaries := make([]BinarySpec, len(opts.Binaries))
	copy(binaries, opts.Binaries)
	maxConcurrent := opts.MaxConcurrent
	switch {
	case maxConcurrent == 0:
		maxConcurrent = 2
	case maxConcurrent < 1:
		maxConcurrent = 1
	case maxConcurrent > 8:
		maxConcurrent = 8
	}
	return &Piper{
		dataDir:       abs,
		client:        client,
		allowDownload: opts.AllowDownload,
		allowPrivate:  opts.AllowPrivateHosts,
		timeout:       timeout,
		defaultVoice:  defaultVoice,
		binarySpecs:   binaries,
		maxConcurrent: maxConcurrent,
		voices:        voices,
		loaded:        make(map[string]*loadedVoice),
		binaries:      make(map[string]*piperBinary),
		sem:           make(chan struct{}, maxConcurrent),
		runSynth:      synthesizePiper,
	}, nil
}

// AvailableVoices returns configured voice IDs (plus DefaultVoice when no list
// was provided).
func (p *Piper) AvailableVoices() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.voices))
	for id := range p.voices {
		out = append(out, id)
	}
	if len(out) == 0 && p.defaultVoice != "" {
		out = append(out, p.defaultVoice)
	}
	return out
}

// Close marks the synthesizer as closed; running piper processes exit on
// context cancellation and already started syntheses are allowed to finish.
func (p *Piper) Close() error {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	return nil
}

// Synthesize implements Synthesizer.
func (p *Piper) Synthesize(ctx context.Context, text string, opts SynthOptions) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("Piper: пустой текст")
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errors.New("Piper: синтезатор остановлен")
	}
	p.mu.Unlock()
	voiceID := strings.TrimSpace(opts.Voice)
	if voiceID == "" {
		voiceID = p.defaultVoice
	}
	voice, err := p.ensureVoice(ctx, voiceID)
	if err != nil {
		return nil, err
	}
	bin, err := p.ensureBinaryContext(ctx, voiceID)
	if err != nil {
		return nil, err
	}
	lengthScale := opts.LengthScale
	if lengthScale <= 0 {
		lengthScale = 1.0
	}
	if lengthScale < 0.4 {
		lengthScale = 0.4
	}
	if lengthScale > 3.0 {
		lengthScale = 3.0
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p.mu.Lock()
	run := p.runSynth
	timeout := p.timeout
	p.mu.Unlock()
	if run == nil {
		run = synthesizePiper
	}
	return run(ctx, bin, voice, text, lengthScale, timeout)
}

func (p *Piper) ensureBinary(voiceID string) (*piperBinary, error) {
	return p.ensureBinaryContext(context.Background(), voiceID)
}

func (p *Piper) ensureBinaryContext(ctx context.Context, voiceID string) (*piperBinary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	p.mu.Lock()
	spec, specOK := p.voices[voiceID]
	kind := "embedded"
	if specOK {
		var err error
		kind, err = normalizeBinaryKind(spec.Binary)
		if err != nil {
			p.mu.Unlock()
			return nil, fmt.Errorf("%w: голос %q: %v", ErrVoiceUnavailable, voiceID, err)
		}
	}
	if b, ok := p.binaries[kind]; ok {
		p.mu.Unlock()
		return b, nil
	}
	binaries := p.binarySpecs
	p.mu.Unlock()

	ch := p.binaryGroup.DoChan(kind, func() (any, error) {
		p.mu.Lock()
		if b, ok := p.binaries[kind]; ok {
			p.mu.Unlock()
			return b, nil
		}
		allowDownload := p.allowDownload
		allowPrivate := p.allowPrivate
		client := p.client
		dataDir := p.dataDir
		p.mu.Unlock()

		// Shared installation must survive cancellation of the first caller:
		// other waiting jobs keep their own contexts and still need the result.
		installCtx, cancelInstall := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
		defer cancelInstall()
		var (
			bin *piperBinary
			err error
		)
		switch kind {
		case "external":
			bSpec, ok := selectBinarySpec(binaries, runtime.GOOS)
			if !ok {
				return nil, fmt.Errorf("%w: %w: голос %q требует внешний бинарник Piper для %s, но он не настроен", ErrVoiceUnavailable, ErrBinaryUnavailable, voiceID, runtime.GOOS)
			}
			bin, err = prepareExternalBinary(installCtx, client, dataDir, bSpec, allowDownload, allowPrivate)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrVoiceUnavailable, err)
			}
		default:
			bin, err = installEmbeddedBinary(dataDir)
			if err != nil {
				return nil, err
			}
		}
		p.mu.Lock()
		if existing, ok := p.binaries[kind]; ok {
			p.mu.Unlock()
			return existing, nil
		}
		p.binaries[kind] = bin
		p.mu.Unlock()
		return bin, nil
	})
	select {
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		bin, _ := res.Val.(*piperBinary)
		if bin == nil {
			return nil, fmt.Errorf("%w: бинарник Piper не установлен", ErrBinaryUnavailable)
		}
		return bin, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func installEmbeddedBinary(dataDir string) (*piperBinary, error) {
	if errPlatform != nil {
		return nil, fmt.Errorf("%w: %v", ErrBinaryUnavailable, errPlatform)
	}
	pkgDir := filepath.Join(dataDir, "piper-bin-"+piperAsset.Name)
	unlock := lockDir(pkgDir)
	defer unlock()
	exeFn := filepath.Join(pkgDir, piperExe)
	if err := installArc(pkgDir, piperAsset.FS); err != nil {
		return nil, fmt.Errorf("Piper: установка бинарника: %w", err)
	}
	_ = os.Chmod(exeFn, 0o755)
	if _, err := os.Stat(exeFn); err != nil {
		return nil, fmt.Errorf("Piper: бинарник не найден после установки: %w", err)
	}
	return &piperBinary{
		exe:       exeFn,
		dir:       pkgDir,
		espeakDir: filepath.Join(pkgDir, "espeak-ng-data"),
	}, nil
}

func (p *Piper) ensureVoice(ctx context.Context, voiceID string) (*loadedVoice, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	p.mu.Lock()
	if v, ok := p.loaded[voiceID]; ok {
		p.mu.Unlock()
		return v, nil
	}
	spec, specOK := p.voices[voiceID]
	if !specOK && voiceID != p.defaultVoice {
		p.mu.Unlock()
		return nil, fmt.Errorf("%w: голос %q не настроен", ErrVoiceUnavailable, voiceID)
	}
	if specOK {
		kind, err := normalizeBinaryKind(spec.Binary)
		if err != nil {
			p.mu.Unlock()
			return nil, fmt.Errorf("%w: голос %q: %v", ErrVoiceUnavailable, voiceID, err)
		}
		if kind == "external" {
			if _, ok := selectBinarySpec(p.binarySpecs, runtime.GOOS); !ok {
				p.mu.Unlock()
				return nil, fmt.Errorf("%w: %w: голос %q требует внешний бинарник Piper для %s, но он не настроен", ErrVoiceUnavailable, ErrBinaryUnavailable, voiceID, runtime.GOOS)
			}
		}
	}
	p.mu.Unlock()

	ch := p.voiceGroup.DoChan(voiceID, func() (any, error) {
		p.mu.Lock()
		if v, ok := p.loaded[voiceID]; ok {
			p.mu.Unlock()
			return v, nil
		}
		spec, specOK := p.voices[voiceID]
		allowDownload := p.allowDownload
		allowPrivate := p.allowPrivate
		client := p.client
		baseDir := p.dataDir
		p.mu.Unlock()

		voiceDir, dirErr := voiceDirPath(baseDir, voiceID)
		if dirErr != nil {
			return nil, fmt.Errorf("%w: %v", ErrVoiceUnavailable, dirErr)
		}
		unlock := lockDir(voiceDir)
		defer unlock()

		if !voiceDirReady(voiceDir) {
			if !specOK {
				return nil, fmt.Errorf("%w: голос %q не установлен в %s", ErrVoiceUnavailable, voiceID, voiceDir)
			}
			hasArchive := strings.TrimSpace(spec.ArchiveURL) != ""
			hasModel := strings.TrimSpace(spec.ModelURL) != "" || strings.TrimSpace(spec.ConfigURL) != ""
			// Shared download must survive cancellation of the first caller.
			installCtx, cancelInstall := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
			defer cancelInstall()
			switch {
			case !hasArchive && !hasModel:
				return nil, fmt.Errorf("%w: голос %q не установлен в %s", ErrVoiceUnavailable, voiceID, voiceDir)
			case !allowDownload:
				return nil, fmt.Errorf("%w: голос %q не установлен, автозагрузка отключена", ErrVoiceUnavailable, voiceID)
			case hasArchive:
				if err := downloadAndExtractVoice(installCtx, client, spec, voiceDir, allowPrivate); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrVoiceUnavailable, err)
				}
			default:
				if err := downloadVoiceModelFiles(installCtx, client, spec, voiceDir, allowPrivate); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrVoiceUnavailable, err)
				}
			}
		}
		cfg, err := configureExtractedVoice(voiceDir)
		if err != nil {
			return nil, fmt.Errorf("Piper: голос %q: %w", voiceID, err)
		}
		loaded := &loadedVoice{config: cfg, dir: voiceDir}

		p.mu.Lock()
		if existing, ok := p.loaded[voiceID]; ok {
			p.mu.Unlock()
			return existing, nil
		}
		p.loaded[voiceID] = loaded
		p.mu.Unlock()
		return loaded, nil
	})
	select {
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		lv, _ := res.Val.(*loadedVoice)
		if lv == nil {
			return nil, fmt.Errorf("%w: голос %q не загружен", ErrVoiceUnavailable, voiceID)
		}
		return lv, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

var (
	dirLocksMu sync.Mutex
	dirLocks   = map[string]*sync.Mutex{}
)

// lockDir serializes installs/extractions targeting the same directory across
// all Piper instances sharing DataDir.
func lockDir(key string) func() {
	if abs, err := filepath.Abs(key); err == nil {
		key = abs
	}
	key = filepath.Clean(key)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	dirLocksMu.Lock()
	mu, ok := dirLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		dirLocks[key] = mu
	}
	dirLocksMu.Unlock()
	mu.Lock()
	return mu.Unlock
}
