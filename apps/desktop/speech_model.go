package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
)

const (
	mossModel = "moss-tts-nano"
	qwenLarge = "qwen3-tts-1.7b"
	qwenSmall = "qwen3-tts-0.6b"
)

var qwenLanguages = map[string]string{"": "Auto", "zh": "Chinese", "en": "English", "ja": "Japanese", "ko": "Korean", "fr": "French", "de": "German", "es": "Spanish", "pt": "Portuguese", "ru": "Russian", "it": "Italian"}
var qwenVoices = []string{"Vivian", "Aiden", "Dylan", "Eric", "Ono_Anna", "Ryan", "Serena", "Sohee", "Uncle_Fu"}

func (n flowNode) neuralSpeech() bool { return n.Model != "" && n.Model != "windows" }

// clones says the model can speak with a reference recording: the audio.cpp
// models, and ComfyUI templates with a {{reference_audio}} input.
func (n flowNode) clones() bool { return n.audiocpp() || strings.HasPrefix(n.Model, "comfy:") }

func (n flowNode) allVoices() []string {
	voices := []string{n.Voice}
	for _, v := range n.Voices {
		voices = append(voices, v)
	}
	for _, v := range n.Roles {
		voices = append(voices, v)
	}
	return voices
}

type speechCatalog struct {
	preferred       string
	moss, templates []string
	// audiocpp are the local audio.cpp model descriptions; cloning names
	// the ComfyUI templates with a {{reference_audio}} input.
	audiocpp []string
	cloning  map[string]bool
	files    map[string]bool
	private  bool
}

func mossPaths(data string) (string, string) {
	exe := os.Getenv("ONESUB_FREEFOLIO_EXE")
	if exe == "" {
		exe = filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "FreeFolio", "FreeFolio.exe")
	}
	root := os.Getenv("ONESUB_MOSS_ROOT")
	if root == "" {
		root = filepath.Join(data, "models", mossModel)
	}
	return exe, root
}

func mossManifest(root string) string {
	return filepath.Join(root, "moss", "MOSS-TTS-Nano-100M-ONNX", "browser_poc_manifest.json")
}

// No process or network probe at startup. Missing optional models remain
// selectable so imported workflows retain their original model selection.
func localSpeechModels(data string) speechCatalog {
	catalog := speechCatalog{files: map[string]bool{mossModel: false, dotsModel: len(dotsDownloads(data)) == 0}, cloning: map[string]bool{}}
	entries, _ := os.ReadDir(audiocppDir(data))
	for _, f := range entries {
		if id, ok := strings.CutSuffix(f.Name(), ".json"); ok && flowID.MatchString(id) && f.Type().IsRegular() {
			catalog.audiocpp = append(catalog.audiocpp, id)
		}
	}
	exe, root := mossPaths(data)
	var manifest struct {
		Voices []struct{ Voice string } `json:"builtin_voices"`
	}
	if b, err := os.ReadFile(mossManifest(root)); err == nil && json.Unmarshal(b, &manifest) == nil {
		for _, v := range manifest.Voices {
			catalog.moss = append(catalog.moss, v.Voice)
		}
		if info, err := os.Stat(exe); err == nil && info.Mode().IsRegular() && len(catalog.moss) > 0 {
			catalog.files[mossModel] = true
			catalog.preferred = mossModel
		}
	}
	install, configErr := readComfy(data)
	entries, _ = os.ReadDir(install.templateDir(data))
	for _, f := range entries {
		if id, ok := strings.CutSuffix(f.Name(), ".json"); ok && flowID.MatchString(id) && f.Type().IsRegular() {
			catalog.templates = append(catalog.templates, id)
			raw, _ := os.ReadFile(filepath.Join(install.templateDir(data), f.Name()))
			catalog.cloning[id] = bytes.Contains(raw, []byte(`"{{reference_audio}}"`))
		}
	}
	root = filepath.Join(data, "models", "comfyui")
	// A shared server can use its own model search paths. Only report file
	// presence for the private engine; inference remains the runtime check.
	if configErr == nil && install.Mode == "local" && strings.TrimSpace(os.Getenv("ONESUB_COMFY_URL")) == "" {
		catalog.private = true
		for _, q := range []struct {
			id, size string
			bytes    int64
		}{
			{qwenSmall, "0.6B", 1811626576}, {qwenLarge, "1.7B", 3833402552},
		} {
			base := filepath.Join(root, "models", "TTS", "Qwen3-TTS", "Qwen3-TTS-12Hz-"+q.size+"-CustomVoice")
			if _, err := os.Stat(base); os.IsNotExist(err) && install.Models != "" {
				base = filepath.Join(install.Models, "TTS", "Qwen3-TTS", filepath.Base(base))
			}
			model, e1 := os.Stat(filepath.Join(base, "model.safetensors"))
			tokenizer, e2 := os.Stat(filepath.Join(base, "speech_tokenizer", "model.safetensors"))
			catalog.files[q.id] = e1 == nil && e2 == nil && model.Size() == q.bytes && tokenizer.Size() == 682293092
			if catalog.files[q.id] {
				catalog.preferred = q.id
			}
		}
	}
	return catalog
}

func (n flowNode) validateSpeechModel() error {
	if !n.voiceDefaults().valid() {
		return errors.New("invalid speech rate, pitch or volume")
	}
	for key, tuning := range n.Tuning {
		if !tuning.valid() {
			return fmt.Errorf("invalid speech rate, pitch or volume on line %s", key)
		}
	}
	for _, voice := range n.allVoices() {
		if strings.HasPrefix(voice, clonePrefix) && !n.clones() {
			return fmt.Errorf("speech model %q cannot use a cloned voice", n.Model)
		}
	}
	switch n.Model {
	case "", "windows", mossModel, dotsModel:
	case qwenLarge, qwenSmall:
		if qwenLanguages[n.Language] == "" {
			return fmt.Errorf("unsupported Qwen3-TTS language %q", n.Language)
		}
	default:
		if id, ok := strings.CutPrefix(n.Model, "mirli:"); ok {
			if !flowID.MatchString(id) {
				return fmt.Errorf("unknown Soundbox speech model %q", n.Model)
			}
			break
		}
		if id, ok := strings.CutPrefix(n.Model, "audiocpp:"); ok {
			if !flowID.MatchString(id) {
				return fmt.Errorf("unknown speech model %q", n.Model)
			}
			break
		}
		id, ok := strings.CutPrefix(n.Model, "comfy:")
		if !ok || !flowID.MatchString(id) || !filepath.IsLocal(id+".json") {
			return fmt.Errorf("unknown speech model %q", n.Model)
		}
		return nil
	}
	if n.Style != "" && n.Model != qwenLarge {
		return errors.New("speech instructions require Qwen3-TTS 1.7B or a ComfyUI template")
	}
	return nil
}

// Only machine-local configuration selects a worker, service or executable
// graph. An imported project carries a model ID, never a command or URL.
func (s mcpServer) speechTemplate(model string) ([]byte, error) {
	id, ok := strings.CutPrefix(model, "comfy:")
	if !ok {
		return nil, nil
	}
	install, err := readComfy(s.tools.dataRoot)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(install.templateDir(s.tools.dataRoot), id+".json")
	return os.ReadFile(path)
}

func (v comfyInstallation) templateDir(data string) string {
	if v.Templates != "" {
		return v.Templates
	}
	return filepath.Join(data, "models", "comfy-tts")
}

func (s mcpServer) modelSpeech(ctx context.Context, n flowNode, item speechRequest, template []byte, comfy *comfySpeech) error {
	var audio []byte
	var err error
	if n.Model == mossModel {
		audio, err = s.mossSpeech(ctx, item)
	} else {
		audio, err = comfy.synthesize(ctx, n, item, template)
	}
	if err != nil {
		return err
	}
	return s.storeSpeech(ctx, n, item, audio)
}

func (s mcpServer) storeSpeech(ctx context.Context, n flowNode, item speechRequest, audio []byte) error {
	// All workers return encoded audio. Feed the existing dubbing mixer
	// exactly the same mono, 24 kHz PCM as the Windows synthesizer.
	cmd := jobs.CommandContext(ctx, s.tools.ffmpeg, "-nostdin", "-n", "-v", "error", "-xerror", "-protocol_whitelist", "pipe", "-i", "pipe:0", "-map", "0:a:0", "-af", fmt.Sprintf("atempo=%.8f", math.Exp2(float64(item.Rate)/10)), "-ar", "24000", "-ac", "1", "-f", "s16le", item.File)
	cmd.Stdin = bytes.NewReader(audio)
	if b, e := cmd.CombinedOutput(); e != nil {
		return fmt.Errorf("decode speech: %w: %.400s", e, b)
	}
	if n.Model == qwenLarge || n.Model == qwenSmall {
		info, e := os.Stat(item.File)
		if e != nil {
			return e
		}
		// Qwen's codec generates 12.5 frames/s. Reject a capped or
		// runaway line before it becomes a reusable cache entry.
		seconds := float64(info.Size()) / 48000 * math.Exp2(float64(item.Rate)/10)
		if seconds >= min(float64(qwenFrames(item.Text)-1)/12.5, 4+float64(len([]rune(item.Text)))*0.85) {
			return fmt.Errorf("unexpected Qwen3-TTS duration %.1fs; shorten the line or change delivery instructions", seconds)
		}
	}
	return nil
}

// FreeFolio's headless worker verifies its ONNX runtime and all model
// digests before inference. Do not launch the interactive app.
func (s mcpServer) mossSpeech(ctx context.Context, item speechRequest) ([]byte, error) {
	exe, root := mossPaths(s.tools.dataRoot)
	if !filepath.IsAbs(exe) {
		return nil, errors.New("FreeFolio worker requires an absolute executable path")
	}
	if _, err := os.Stat(mossManifest(root)); err != nil {
		return nil, fmt.Errorf("MOSS model not installed: %w", err)
	}
	scratch, err := os.MkdirTemp(filepath.Dir(item.File), "moss-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	raw, err := json.Marshal(map[string]any{"text": item.Text, "voice": item.Voice, "seed": 42})
	if err != nil {
		return nil, err
	}
	cmd := jobs.CommandContext(ctx, exe, "moss-worker", root, scratch)
	cmd.Stdin = bytes.NewReader(raw)
	var log bytes.Buffer
	cmd.Stderr = &log
	b, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("FreeFolio moss-worker: %w: %.512s", err, log.String())
	}
	if len(b) <= 44 || !bytes.HasPrefix(b, []byte("RIFF")) || string(b[8:12]) != "WAVE" {
		return nil, errors.New("invalid MOSS WAV")
	}
	return b, nil
}
