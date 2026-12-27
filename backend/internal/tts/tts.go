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
	"strings"
	"sync"
	"time"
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

// VoiceSpec declares a Piper voice archive (tar.gz with *.onnx + *.onnx.json).
type VoiceSpec struct {
	ID              string `json:"id"`
	Language        string `json:"language"`
	ArchiveURL      string `json:"archive_url"`
	SHA256          string `json:"sha256"`
	MaxArchiveBytes int64  `json:"max_archive_bytes,omitempty"`
}

// PiperOptions configures the embedded Piper synthesizer.
type PiperOptions struct {
	DataDir           string
	Voices            []VoiceSpec
	DefaultVoice      string
	HTTPClient        *http.Client
	AllowDownload     bool
	AllowPrivateHosts bool
	Timeout           time.Duration
}

// Piper is an embedded distribution of Piper TTS. Binaries for Windows/Linux
// are bundled via Go modules; Russian voice archives are downloaded once into
// DataDir/voices/<id> when AllowDownload is true.
type Piper struct {
	dataDir       string
	client        *http.Client
	allowDownload bool
	allowPrivate  bool
	timeout       time.Duration
	defaultVoice  string

	mu     sync.Mutex
	voices map[string]VoiceSpec
	loaded map[string]*loadedVoice
	binary *piperBinary
	closed bool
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

// NewPiper creates the embedded TTS engine. Binary extraction is lazy (first
// synthesis) so Hub starts quickly even if TTS is never used.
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
	return &Piper{
		dataDir:       abs,
		client:        client,
		allowDownload: opts.AllowDownload,
		allowPrivate:  opts.AllowPrivateHosts,
		timeout:       timeout,
		defaultVoice:  defaultVoice,
		voices:        voices,
		loaded:        make(map[string]*loadedVoice),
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
// context cancellation.
func (p *Piper) Close() error {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	return nil
}

// Synthesize implements Synthesizer.
func (p *Piper) Synthesize(ctx context.Context, text string, opts SynthOptions) ([]byte, error) {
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
	bin, err := p.ensureBinary()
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
	return synthesizePiper(ctx, bin, voice, text, lengthScale, p.timeout)
}

func (p *Piper) ensureBinary() (*piperBinary, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.binary != nil {
		return p.binary, nil
	}
	if errPlatform != nil {
		return nil, errPlatform
	}
	pkgDir := filepath.Join(p.dataDir, "piper-bin-"+piperAsset.Name)
	exeFn := filepath.Join(pkgDir, piperExe)
	if err := installArc(pkgDir, piperAsset.FS); err != nil {
		return nil, fmt.Errorf("Piper: установка бинарника: %w", err)
	}
	_ = os.Chmod(exeFn, 0o755)
	if _, err := os.Stat(exeFn); err != nil {
		return nil, fmt.Errorf("Piper: бинарник не найден после установки: %w", err)
	}
	p.binary = &piperBinary{
		exe:       exeFn,
		dir:       pkgDir,
		espeakDir: filepath.Join(pkgDir, "espeak-ng-data"),
	}
	return p.binary, nil
}

func (p *Piper) ensureVoice(ctx context.Context, voiceID string) (*loadedVoice, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errors.New("Piper: синтезатор остановлен")
	}
	if v, ok := p.loaded[voiceID]; ok {
		p.mu.Unlock()
		return v, nil
	}
	spec, specOK := p.voices[voiceID]
	if !specOK && voiceID != p.defaultVoice {
		p.mu.Unlock()
		return nil, fmt.Errorf("%w: голос %q не настроен", ErrVoiceUnavailable, voiceID)
	}
	allowDownload := p.allowDownload
	allowPrivate := p.allowPrivate
	client := p.client
	baseDir := p.dataDir
	p.mu.Unlock()

	voiceDir := voiceDirPath(baseDir, voiceID)
	if !voiceDirReady(voiceDir) {
		if !specOK || strings.TrimSpace(spec.ArchiveURL) == "" {
			return nil, fmt.Errorf("%w: голос %q не установлен в %s", ErrVoiceUnavailable, voiceID, voiceDir)
		}
		if !allowDownload {
			return nil, fmt.Errorf("%w: голос %q не установлен, автозагрузка отключена", ErrVoiceUnavailable, voiceID)
		}
		if err := downloadAndExtractVoice(ctx, client, spec, voiceDir, allowPrivate); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrVoiceUnavailable, err)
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
}
