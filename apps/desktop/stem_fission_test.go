package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestStemPreferencesAndEngines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"vocalSeparation":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	old, err := settings.Load(path)
	if err != nil || old.VocalModel != models.Demucs || !old.VocalSeparation {
		t.Fatal(old.VocalModel, err)
	}
	prefs := settings.Default()
	if prefs.VocalSeparation || prefs.VocalModel != models.StemSmall || prefs.StemDereverb {
		t.Fatal("separation must be opt in")
	}
	prefs.VocalSeparation, prefs.VocalModel, prefs.StemDevice, prefs.StemQuality, prefs.StemDereverb = true, models.StemLarge, "cuda", "high", true
	if err = settings.Save(path, prefs); err != nil {
		t.Fatal(err)
	}
	prefs, err = settings.Load(path)
	if err != nil || prefs.VocalModel != models.StemLarge || !prefs.StemDereverb || prefs.StemQuality != "high" || prefs.StemDevice != "cuda" {
		t.Fatal(err)
	}
	tools := toolset{dataRoot: t.TempDir()}
	prefs.ModelPaths[prefs.Aligner] = stageDummyModel(t, prefs.Aligner)
	for _, id := range []string{"sherpa-sense-voice-small-int8", "cohere-transcribe-2.0-nano-q8_0", "Qwen3-ASR-0.6B-hf"} {
		prefs.AsrModel, prefs.Language = id, "en"
		prefs.ModelPaths[id] = stageDummyModel(t, id)
		if _, _, err = tools.recognitionModels(prefs); err != nil {
			t.Fatal(id, err)
		}
	}
}

func TestStemControls(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		inLocale(t, lang, func() {
			for _, dark := range []bool{false, true} {
				a := nativeForTest(t)
				a.settingsOpen, a.settingsTab = true, 1
				view := newViewTester(t, a.view, 1152, 960)
				view.SetDark(dark)
				view.SetPreferences(ui.Preferences{TextScale: 1, ReduceMotion: true})
				view.Frame()
				insideRedesign(t, view, locales.A11ySettingsContent(), locales.A11yModelOf(locales.ModelKindDemucs()), locales.StemQuality(), locales.StemDevice(), locales.SettingsVocalSeparation(), locales.StemDereverb())
				for _, item := range []string{locales.StemQuality(), locales.StemHigh(), locales.StemDevice(), "CUDA 12.8 · 2.79 GB"} {
					if err := view.Click(item); err != nil {
						t.Fatal(item, err)
					}
				}
				if err := view.Click(locales.SettingsVocalSeparation()); err != nil || !a.settings.VocalSeparation {
					t.Fatal("separation", err)
				}
				if err := view.Click(locales.A11yModelOf(locales.ModelKindDemucs())); err != nil {
					t.Fatal(err)
				}
				if err := view.Click("Stem Fission Large"); err != nil || a.settings.VocalModel != models.StemLarge {
					t.Fatal("model", err)
				}
				if err := view.Click(locales.StemDereverb()); err != nil || !a.settings.StemDereverb {
					t.Fatal("dereverb", err)
				}
				saved, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
				if err != nil || !saved.VocalSeparation || !saved.StemDereverb || saved.VocalModel != models.StemLarge || saved.StemQuality != "high" || saved.StemDevice != "cuda" {
					t.Fatal("separation settings not saved", err)
				}
				if _, err := os.Stat(filepath.Join(a.dataRoot, "models")); !os.IsNotExist(err) {
					t.Fatal("selection fetched files")
				}
				view.Frame()
				captureRedesign(t, view, fmt.Sprintf("separation-%s-%t", lang, dark))
			}
		})
	}
}

func TestStemRejectsInvalidRequests(t *testing.T) {
	server, err := newHeadless(t.TempDir(), t.TempDir(), "missing")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "input.wav")
	if err = os.WriteFile(source, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	_, _, err = server.transcribe(t.Context(), nil, transcribeIn{MediaPath: source, Model: models.FallbackModel, Language: "en", VocalModel: models.StemSmall})
	if err == nil || err.Error() != locales.ErrAsrModelNeeded() {
		t.Fatal("missing recognizer was not reported before separation", err)
	}
	dir := filepath.Join(server.tools.dataRoot, "models", models.FallbackModel)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "model.int8.onnx"), []byte("incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, err = server.transcribe(t.Context(), nil, transcribeIn{MediaPath: source, Model: models.FallbackModel, Language: "en", VocalModel: models.StemSmall})
	if err == nil || err.Error() != locales.ErrAsrModelNeeded() {
		t.Fatal("incomplete recognizer was not reported before separation", err)
	}
	for _, in := range []separateAudioIn{{Output: "unknown"}, {Model: models.Demucs}, {Device: "vulkan"}, {Quality: "low"}} {
		in.MediaPath, in.OutputDir = source, parent
		if _, _, err = server.separateAudio(t.Context(), nil, in); err == nil || !strings.Contains(err.Error(), "invalid") {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err = server.separateAudio(ctx, nil, separateAudioIn{MediaPath: source, OutputDir: parent}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if _, err = os.Stat(filepath.Join(server.tools.dataRoot, "runtimes")); !os.IsNotExist(err) {
		t.Fatal("downloaded before validation")
	}
}

// Opt-in local regression. Use test media and an isolated settings file. An
// unreachable proxy makes any unexpected attempt to fetch assets fail.
func TestStemLocalMedia(t *testing.T) {
	root, input := os.Getenv("ONESUB_TEST_STEM_ROOT"), os.Getenv("ONESUB_TEST_STEM_MEDIA")
	if root == "" || input == "" {
		t.Skip("requires local Stem Fission weights, runtime and speech sample")
	}
	ff := os.Getenv("ONESUB_FFMPEG")
	dir := t.TempDir()
	server, err := newHeadless(filepath.Dir(filepath.Dir(ff)), dir, ff)
	if err != nil {
		t.Fatal(err)
	}
	server.tools.dataRoot = root
	prefs := settings.Default()
	prefs.NetworkProxy = settings.ProxySettings{Mode: settings.ProxyModeHTTP, Address: "127.0.0.1:1"}
	prefs.StemDevice = os.Getenv("ONESUB_TEST_STEM_DEVICE")
	if err = settings.Save(server.settings, prefs); err != nil {
		t.Fatal(err)
	}
	name := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input)) + "-stems"
	if err = os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
		t.Fatal(err)
	}
	_, result, err := server.separateAudio(t.Context(), nil, separateAudioIn{MediaPath: input, OutputDir: dir, Output: "four"})
	if err != nil || len(result.Tracks) != 4 {
		t.Fatal(result, err)
	}
	var size int64
	for _, path := range result.Tracks {
		info, err := os.Stat(path)
		if err != nil || info.Size() <= 128 || size > 0 && info.Size() != size || filepath.Base(filepath.Dir(path)) != name+" (2)" {
			t.Fatal(path, err)
		}
		size = info.Size()
	}
	for _, id := range []string{"sherpa-parakeet-tdt-0.6b-v3-int8", "cohere-transcribe-2.0-nano-f16", "Qwen3-ASR-1.7B-hf", models.LanguageDetector} {
		t.Run(id, func(t *testing.T) {
			m, err := models.ByID(id)
			if err != nil {
				t.Fatal(err)
			}
			if !m.FilesPresent(server.tools.modelPath(prefs, id)) {
				t.Skip("optional local recognizer unavailable")
			}
			in := transcribeIn{MediaPath: input, OutputDir: dir, Model: id, Language: "en", VocalModel: models.StemSmall}
			if id == models.LanguageDetector {
				in.Model, in.Language = "", languageAuto
			}
			_, sub, err := server.transcribe(t.Context(), nil, in)
			if err != nil || sub.Cues == 0 {
				t.Fatal(sub, err)
			}
			if !strings.HasPrefix(filepath.Base(sub.SubtitlePath), strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))) {
				t.Fatal("recognition lost the original name", sub.SubtitlePath)
			}
		})
	}
	// Cancel only once the worker has loaded the weights and opened the mix.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	parent := t.TempDir()
	opts := stemOptions{Model: models.StemSmall, Output: "pair", Quality: "default", Device: prefs.StemDevice}
	_, err = server.tools.exportStems(ctx, prefs, input, parent, opts, func(p recognitionStep) {
		if p.Stage == "separate" && p.Done == 0 && p.Total > 0 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("worker did not cancel", err)
	}
	for _, folder := range []string{parent, server.tools.worker.Scratch} {
		entries, err := os.ReadDir(folder)
		if err != nil || len(entries) != 0 {
			t.Fatal("incomplete output or scratch files", entries, err)
		}
	}
}

// Explicit opt-in only. This uses the app downloader and keeps verified
// assets in the requested data root for later offline use.
func TestStemLargeOnDemand(t *testing.T) {
	root, input := os.Getenv("ONESUB_TEST_STEM_ROOT"), os.Getenv("ONESUB_TEST_STEM_MEDIA")
	if os.Getenv("ONESUB_TEST_STEM_DOWNLOAD") != "1" || root == "" || input == "" {
		t.Skip("requires opt-in for the large model and dereverb downloads")
	}
	dir := t.TempDir()
	tools := toolset{dataRoot: root, ffmpeg: os.Getenv("ONESUB_FFMPEG")}
	tools.worker.Scratch = dir
	prefs := settings.Default()
	opts := stemOptions{Model: models.StemLarge, Output: "pair", Quality: "medium", Device: os.Getenv("ONESUB_TEST_STEM_DEVICE")}
	full, _ := models.StemWeights(opts.Model, true)
	modelDir := tools.modelPath(prefs, opts.Model)
	alreadyFull := full.FilesPresent(modelDir)
	tracks, err := tools.exportStems(t.Context(), prefs, input, dir, opts, func(recognitionStep) {})
	if err != nil || len(tracks) != 2 || tracks["accompaniment"] == "" || full.FilesPresent(modelDir) != alreadyFull {
		t.Fatal("vocals and accompaniment", tracks, err)
	}
	opts.Output, opts.Dereverb = "four", true
	tracks, err = tools.exportStems(t.Context(), prefs, input, dir, opts, func(recognitionStep) {})
	if err != nil || len(tracks) != 5 || tracks["reverb"] == "" || !full.FilesPresent(modelDir) {
		t.Fatal("four stems plus reverb", tracks, err)
	}
}
