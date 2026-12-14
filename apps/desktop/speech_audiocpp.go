package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// dotsModel is the built-in voice-cloning model: dots.tts SOAR on the
// pinned audio.cpp runtime. Both download on request and are verified by
// size and SHA-256 before every use; no Python or GPU vendor runtime.
const dotsModel = "dots-tts-soar"

//go:embed speech_audiocpp.json
var audiocppJSON []byte

type audiocppRuntime struct {
	ID, Label, Backend string
	Archive            models.File
	Members            []models.File
}

type audiocppWeights struct {
	ID, Label, Family string
	Files             []models.File
}

var audiocppPins = func() (pins struct {
	Runtimes []audiocppRuntime
	Models   []audiocppWeights
}) {
	if err := json.Unmarshal(audiocppJSON, &pins); err != nil || len(pins.Runtimes) != 2 || len(pins.Models) != 1 {
		panic("invalid speech_audiocpp.json")
	}
	return
}()

// The Vulkan build needs the system Vulkan loader, which GPU drivers
// install. Without it the portable CPU build runs instead.
func audiocppRuntimePin() audiocppRuntime {
	if _, err := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", "vulkan-1.dll")); err == nil {
		return audiocppPins.Runtimes[0]
	}
	return audiocppPins.Runtimes[1]
}

func (r audiocppRuntime) download() models.Model {
	return models.Model{ID: r.ID, Label: r.Label, Kind: "tts-runtime", Files: []models.File{r.Archive}}
}

func (w audiocppWeights) download() models.Model {
	return models.Model{ID: w.ID, Label: w.Label, Kind: "tts", Files: w.Files}
}

// dotsDownloads are the files the built-in cloning model still needs.
func dotsDownloads(data string) []models.Model {
	var missing []models.Model
	r := audiocppRuntimePin()
	dir := filepath.Join(data, "models", r.ID)
	if !(models.Model{Files: r.Members}).FilesPresent(dir) && !r.download().FilesPresent(dir) {
		missing = append(missing, r.download())
	}
	if w := audiocppPins.Models[0]; !w.download().FilesPresent(filepath.Join(data, "models", w.ID)) {
		missing = append(missing, w.download())
	}
	return missing
}

// audiocppCLI returns the verified CLI, unpacking it from the verified
// archive the first time.
func (t toolset) audiocppCLI(ctx context.Context) (string, error) {
	r := audiocppRuntimePin()
	dir := filepath.Join(t.dataRoot, "models", r.ID)
	if models.Verify(ctx, models.Model{Files: r.Members}, dir) != nil {
		if err := models.Verify(ctx, r.download(), dir); err != nil {
			return "", errors.New(locales.SpeechFilesMissing())
		}
		wanted := map[string]models.File{}
		for _, f := range r.Members {
			wanted[f.Name] = f
		}
		if err := models.ExtractMembers(ctx, filepath.Join(dir, r.Archive.Name), wanted, dir); err != nil {
			return "", err
		}
		// The unpacked files are verified; the archive is no longer needed.
		if err := os.Remove(filepath.Join(dir, r.Archive.Name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return filepath.Join(dir, "audiocpp_cli.exe"), nil
}

// audiocppModel is one audio.cpp TTS model: the built-in dots.tts, or a
// machine-local description in models/audiocpp-tts/<id>.json that names an
// audio.cpp family and a local GGUF file. Projects carry only the ID.
type audiocppModel struct {
	Family  string            `json:"family"`
	Model   string            `json:"model"`
	Options map[string]string `json:"options,omitempty"`
}

func audiocppDir(data string) string { return filepath.Join(data, "models", "audiocpp-tts") }

func (n flowNode) audiocpp() bool {
	return n.Model == dotsModel || strings.HasPrefix(n.Model, "audiocpp:")
}

func (t toolset) audiocppModel(ctx context.Context, model string) (audiocppModel, error) {
	if model == dotsModel {
		w := audiocppPins.Models[0]
		dir := filepath.Join(t.dataRoot, "models", w.ID)
		if err := models.Verify(ctx, w.download(), dir); err != nil {
			return audiocppModel{}, errors.New(locales.SpeechFilesMissing())
		}
		return audiocppModel{Family: w.Family, Model: filepath.Join(dir, w.Files[0].Name)}, nil
	}
	id, _ := strings.CutPrefix(model, "audiocpp:")
	var m audiocppModel
	raw, err := os.ReadFile(filepath.Join(audiocppDir(t.dataRoot), id+".json"))
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("audio.cpp model %s: %w", id, err)
	}
	if !flowID.MatchString(m.Family) {
		return m, fmt.Errorf("audio.cpp model %s: invalid family", id)
	}
	if !filepath.IsAbs(m.Model) {
		m.Model = filepath.Join(audiocppDir(t.dataRoot), m.Model)
	}
	if _, err = os.Stat(m.Model); err != nil {
		return m, fmt.Errorf("audio.cpp model %s: %w", id, err)
	}
	return m, nil
}

// audiocppSpeech synthesizes every pending line in one audio.cpp session, so
// the model loads once. Each line keeps its own reference voice.
func (s mcpServer) audiocppSpeech(ctx context.Context, n flowNode, pending []speechRequest) error {
	exe, err := s.tools.audiocppCLI(ctx)
	if err != nil {
		return err
	}
	model, err := s.tools.audiocppModel(ctx, n.Model)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(pending[0].File), "audiocpp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	requests := []map[string]any{}
	for i, item := range pending {
		if n.Model == dotsModel && item.Reference == "" {
			return errors.New(locales.SpeechNeedsReference())
		}
		request := map[string]any{"id": fmt.Sprintf("line%04d", i), "text": item.Text, "seed": 42}
		if len(model.Options) > 0 {
			request["options"] = model.Options
		}
		if item.Reference != "" {
			request["voice_ref"] = item.Reference
			if item.ReferenceText != "" {
				request["reference_text"] = item.ReferenceText
			}
		}
		if n.Language != "" {
			request["language"] = n.Language
		}
		requests = append(requests, request)
	}
	raw, err := json.Marshal(map[string]any{"requests": requests})
	if err != nil {
		return err
	}
	sequence := filepath.Join(work, "requests.json")
	if err = os.WriteFile(sequence, raw, 0600); err != nil {
		return err
	}
	out := filepath.Join(work, "out")
	cmd := jobs.CommandContext(ctx, exe, "--task", "tts", "--family", model.Family, "--model", model.Model, "--backend", "best", "--request-sequence", sequence, "--out-dir", out)
	cmd.Dir = filepath.Dir(exe)
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("audio.cpp: %w: %s", err, tailText(log.String(), 600))
	}
	for i, item := range pending {
		audio, err := os.ReadFile(filepath.Join(out, fmt.Sprintf("line%04d.wav", i)))
		if err != nil {
			return fmt.Errorf("audio.cpp, utterance %d: %w", i+1, err)
		}
		if err = s.storeSpeech(ctx, n, item, audio); err != nil {
			return fmt.Errorf("audio.cpp, utterance %d: %w", i+1, err)
		}
	}
	return nil
}

func tailText(text string, n int) string {
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > n {
		return string(r[len(r)-n:])
	}
	return text
}
