package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/transcribe"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCohereNeedsOnlyNativeModelByDefault(t *testing.T) {
	prefs := settings.Default()
	prefs.AsrModel = "cohere-transcribe-2.0-nano-q8_0"
	prefs.Language = "auto"
	prefs.ModelPaths[prefs.AsrModel] = stageDummyModel(t, prefs.AsrModel)
	tools := toolset{dataRoot: t.TempDir()}
	model, aligner, err := tools.recognitionModels(prefs)
	if err != nil || !model.Cohere() || aligner.ID != "" {
		t.Fatal(model, aligner, err)
	}
	prefs.CohereRealign = true
	if _, _, err = tools.recognitionModels(prefs); err == nil {
		t.Fatal("missing optional aligner accepted")
	}
	prefs.ModelPaths["omniASR-CTC-300M-v2-hf"] = stageDummyModel(t, "omniASR-CTC-300M-v2-hf")
	_, aligner, err = tools.recognitionModels(prefs)
	if err != nil || aligner.ID != "omniASR-CTC-300M-v2-hf" {
		t.Fatal(aligner, err)
	}
	prefs.CohereRealign = false
	prefs.Hotwords = "OneSub"
	if _, _, err = tools.recognitionModels(prefs); err == nil {
		t.Fatal("unsupported hotwords accepted")
	}
}

func TestCohereRouteKeepsNativeTiming(t *testing.T) {
	prefs := settings.Default()
	prefs.LanguageModels["other"] = "cohere-transcribe-2.0-nano-q8_0"
	available := func(m models.Model) bool { return m.Cohere() }
	out, route, err := resolveRoute(prefs, "ar", true, available)
	if err != nil || out.AsrModel != prefs.LanguageModels["other"] || route.Aligner != "" {
		t.Fatal(out.AsrModel, route, err)
	}
	prefs.CohereRealign = true
	if _, _, err = resolveRoute(prefs, "ar", true, available); err == nil {
		t.Fatal("optional CTC model missing")
	}
	for _, id := range []string{"cohere-transcribe-2.0-nano-q8_0", "cohere-transcribe-2.0-2b-q8_0"} {
		if langs := modelLanguages(id); len(langs) != 15 {
			t.Fatal(id, langs)
		}
	}
}

func TestCohereFinalPartialMillisecond(t *testing.T) {
	for _, test := range []struct {
		region speechRegion
		length int64
		valid  bool
	}{
		{speechRegion{0, 1001}, 32030, true},
		{speechRegion{0, 1002}, 32030, false},
		{speechRegion{-1, 1000}, 32030, false},
		{speechRegion{1001, 1002}, 32030, false},
	} {
		start, end, err := coherePCMRange(test.region, test.length)
		if (err == nil) != test.valid {
			t.Fatal(test, err)
		}
		if err == nil && (start < 0 || end > test.length || end <= start) {
			t.Fatal(start, end)
		}
	}
}

func TestRecognitionOptionsOnlyInSettings(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			expanded := true
			a.settings.CohereSettingsExpanded = &expanded
			a.settings.CohereBackend = "cuda"
			a.settings.VocalSeparation = true
			a.settings.AsrModel = "cohere-transcribe-2.0-nano-q8_0"
			for _, mode := range []string{recognitionRouted, recognitionManual} {
				a.settings.RecognitionMode = mode
				view := settled(t, func() { applyStudioTheme(); a.recognizeTab() }, 400, 1800)
				// The selected model name includes the Cohere heading as a substring.
				texts := view.Texts()
				for _, name := range []string{
					locales.ModelKindDemucs(), locales.SettingsVocalSeparation(), locales.StemModel(),
					locales.StemDevice(), locales.StemQuality(), locales.StemDereverb(),
					locales.CohereTitle(), locales.CohereMode(), locales.CohereRealign(), locales.CohereCudaScanning(),
				} {
					if slices.Contains(texts, name) {
						t.Fatalf("%s still shows %q in recognition", mode, name)
					}
				}
				if !view.HasText(locales.WorkflowOutput()) || !view.HasText(locales.SpeakerTitle()) || (mode == recognitionManual && !view.HasText(locales.WorkflowRecognitionModel())) {
					t.Fatal("missing recognition controls", view.Texts())
				}
				captureRedesign(t, view, "recognition-"+mode+"-"+language)
			}
			// Both settings remain available even before selecting a Cohere model.
			a.settings.AsrModel = models.FallbackModel
			for _, query := range []string{locales.ModelKindDemucs(), locales.CohereTitle()} {
				commands := filterPaletteCommands(a.paletteCommands(), query)
				if len(commands) == 0 || commands[0].ID != "settings-recognition" {
					t.Fatalf("cannot find recognition settings for %q", query)
				}
				a.runPaletteCommand(commands[0])
				if !a.settingsOpen || a.settingsTab != 1 {
					t.Fatalf("wrong settings page for %q", query)
				}
			}
			view := settled(t, a.view, 900, 640)
			area, _ := view.Find(locales.A11ySettingsContent())
			view.Scroll(ui.Point{X: area.X + area.W/2, Y: area.Y + area.H/2}, 0, 2000)
			insideRedesign(t, view, locales.A11ySettingsContent(), locales.StemDevice(), locales.StemQuality(), locales.StemDereverb(), locales.CohereTitle(), locales.CohereMode(), locales.CohereCudaScanning(), locales.CohereRealign())
			captureRedesign(t, view, "recognition-settings-"+language)
		})
	}
}

func recognitionSettingsForTest(t *testing.T, a *NativeApp) *ui.Tester {
	t.Helper()
	return settled(t, func() { applyStudioTheme(); a.settingsContent(1) }, 580, 1160)
}

func TestCohereNativeControlsPersist(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.settings.RecognitionMode = recognitionManual
			a.settings.AsrModel = "cohere-transcribe-2.0-nano-q8_0"
			view := recognitionSettingsForTest(t, a)
			if view.HasText(locales.CohereVerbatim()) {
				t.Fatal("Cohere settings should start collapsed when ready with default backend")
			}
			if err := view.Click(locales.CohereTitle()); err != nil {
				t.Fatal(err)
			}
			control, found := view.AccessByRole(ui.RoleSwitch, locales.CohereRealign())
			if !found || control.Checked || !view.HasText(locales.CohereVerbatim()) {
				t.Fatal("native defaults", control, view.Texts())
			}
			for _, item := range []string{locales.CohereMode(), locales.CohereClean(), locales.SettingsBackend(), "Vulkan", locales.CohereRealign()} {
				if err := view.Click(item); err != nil {
					t.Fatal(item, err)
				}
			}
			saved, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
			if err != nil || saved.CohereMode != "clean" || saved.CohereBackend != "vulkan" || !saved.CohereRealign || saved.CohereSettingsExpanded == nil || !*saved.CohereSettingsExpanded {
				t.Fatal(saved.CohereMode, saved.CohereBackend, saved.CohereRealign, saved.CohereSettingsExpanded, err)
			}
		})
	}
}

func TestCohereSettingsDisclosureAndPersistence(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			// 1. Default collapsed in smart routing and when selecting Cohere with ready CPU/Vulkan defaults.
			a := nativeForTest(t)
			view := recognitionSettingsForTest(t, a)
			if !view.HasText(locales.CohereTitle()) || view.HasText(locales.CohereMode()) {
				t.Fatal("expected Cohere group header collapsed by default", view.Texts())
			}
			captureRedesign(t, view, "cohere-collapsed-"+language)
			a.settings.RecognitionMode = recognitionManual
			a.settings.AsrModel = "cohere-transcribe-2.0-nano-q8_0"
			a.asrModelChanged()
			publishTestEdit(view)
			view.Frame()
			if view.HasText(locales.CohereMode()) {
				t.Fatal("Cohere settings expanded when no extra configuration is required", view.Texts())
			}

			// 2. First time Cohere is in use and requires settings (e.g. CTC aligner missing or CUDA unready), auto-expand once.
			a.settings.CohereRealign = true
			a.maybeAutoExpandCohereSettings()
			publishTestEdit(view)
			view.Frame()
			if !view.HasText(locales.CohereMode()) || !a.settings.CohereSettingsAutoExpanded {
				t.Fatal("Cohere settings did not auto-expand when setup is needed", view.Texts())
			}
			captureRedesign(t, view, "cohere-expanded-"+language)

			// 3. Explicit user collapse is remembered and prevents later auto-expansion even when setup is needed.
			if err := view.Click(locales.CohereTitle()); err != nil {
				t.Fatal(err)
			}
			if view.HasText(locales.CohereMode()) {
				t.Fatal("clicking Cohere header did not collapse settings", view.Texts())
			}
			saved, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
			if err != nil || saved.CohereSettingsExpanded == nil || *saved.CohereSettingsExpanded {
				t.Fatal("collapsed state not persisted", saved.CohereSettingsExpanded, err)
			}
			reopened := nativeForTest(t)
			reopened.dataRoot = a.dataRoot
			reopened.settings = saved
			reopened.settings.CohereBackend = "cuda"
			reopened.maybeAutoExpandCohereSettings()
			view2 := recognitionSettingsForTest(t, reopened)
			if view2.HasText(locales.CohereMode()) {
				t.Fatal("user-collapsed state was overridden by auto-expand", view2.Texts())
			}

			// 4. Explicit user expand is remembered across reloads even when no setup is needed.
			if err := view2.Click(locales.CohereTitle()); err != nil {
				t.Fatal(err)
			}
			saved, err = settings.Load(filepath.Join(a.dataRoot, "settings.json"))
			if err != nil || saved.CohereSettingsExpanded == nil || !*saved.CohereSettingsExpanded {
				t.Fatal("expanded state not persisted", saved.CohereSettingsExpanded, err)
			}
			reopened.settings = saved
			reopened.settings.CohereBackend = "auto"
			reopened.settings.CohereRealign = false
			view3 := recognitionSettingsForTest(t, reopened)
			if !view3.HasText(locales.CohereMode()) {
				t.Fatal("user-expanded state was not restored", view3.Texts())
			}
		})
	}
}

func TestCohereCUDAIsOptional(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.settings.RecognitionMode = recognitionManual
			a.settings.AsrModel = "cohere-transcribe-2.0-nano-q8_0"
			view := recognitionSettingsForTest(t, a)
			if view.HasText(locales.CohereCudaDownload()) {
				t.Fatal("default backend requested CUDA")
			}
			a.settings.CohereBackend = "cuda"
			view = recognitionSettingsForTest(t, a)
			if !view.HasText(locales.CohereCudaScanning()) || view.HasText(locales.CohereCudaDownload()) {
				t.Fatal("download offered before discovery", view.Texts())
			}
			before, visible := view.Find(locales.CohereRealign())
			rescan, canRescan := view.Find(locales.CohereCudaRescan())
			checkLayout := func(name string) {
				t.Helper()
				publishTestEdit(view)
				view.Frame()
				after, ok := view.Find(locales.CohereRealign())
				button, found := view.Find(locales.CohereCudaRescan())
				if !visible || !ok || before != after || !canRescan || !found || rescan != button {
					t.Errorf("%s: CUDA controls moved after %s: %v → %v, %v → %v", language, name, before, after, rescan, button)
				}
			}
			a.cudaScan.status = &cohereCUDAStatus{Download: 12345}
			checkLayout("missing")
			if _, found := view.AccessByRole(ui.RoleButton, locales.CohereCudaDownload()); !found {
				t.Fatal(view.Texts())
			}
			captureRedesign(t, view, "cohere-cuda-missing-"+language)
			a.cudaScan.status = &cohereCUDAStatus{Ready: true, Files: transcribe.CUDAFiles{Source: "LM Studio"}}
			checkLayout("ready")
			if !view.HasText(locales.CohereCudaReuse("LM Studio")) || view.HasText(locales.CohereCudaDownload()) || !view.HasText(locales.CohereCudaFolder()) || view.HasText("CUDA 13") {
				t.Fatal(view.Texts())
			}
			captureRedesign(t, view, "cohere-cuda-local-"+language)
			a.cudaScan.status = &cohereCUDAStatus{Problem: "Unavailable"}
			checkLayout("failure")
			a.cudaScan.status = &cohereCUDAStatus{SelectedKey: "local", Ready: true, Candidates: []cohereCUDACandidate{{Key: "local", Label: "LM Studio"}, {Key: "toolkit", Label: "CUDA Toolkit"}}}
			checkLayout("multiple libraries")
			if view.HasText(locales.CohereCudaFailed()) || !view.HasText(locales.CohereCudaLibrary()) {
				t.Fatal("CUDA selection did not recover", view.Texts())
			}
		})
	}
}

func TestCohereRealModel(t *testing.T) {
	modelDir, wav := os.Getenv("ONESUB_COHERE_TEST_MODEL"), os.Getenv("ONESUB_COHERE_TEST_WAV")
	if modelDir == "" || wav == "" {
		t.Skip("set Cohere model and public test WAV")
	}
	prefs := settings.Default()
	prefs.AsrModel = "cohere-transcribe-2.0-nano-q8_0"
	prefs.CohereBackend = "cpu"
	prefs.CohereCUDAFolder = os.Getenv("ONESUB_COHERE_TEST_CUDA_FOLDER")
	if id := os.Getenv("ONESUB_COHERE_TEST_MODEL_ID"); id != "" {
		prefs.AsrModel = id
	}
	prefs.ModelPaths[prefs.AsrModel] = modelDir
	prefs.Language = os.Getenv("ONESUB_COHERE_TEST_LANGUAGE")
	if prefs.Language == "" {
		prefs.Language = "en"
	}
	if backend := os.Getenv("ONESUB_COHERE_TEST_BACKEND"); backend != "" {
		prefs.CohereBackend = backend
	}
	if aligner := os.Getenv("ONESUB_COHERE_TEST_ALIGNER"); aligner != "" {
		prefs.CohereRealign = true
		prefs.ModelPaths["omniASR-CTC-300M-v2-hf"] = aligner
		prefs.Backend = "cpu"
	}
	model, err := models.ByID(prefs.AsrModel)
	if err != nil {
		t.Fatal(err)
	}
	if err = models.Verify(context.Background(), model, modelDir); err != nil {
		t.Fatal(err)
	}
	pcm, err := openPCM(wav)
	if err != nil {
		t.Fatal(err)
	}
	duration := pcm.length / pcmBytesPerMs
	pcm.Close()
	tools := toolset{resources: os.Getenv("ONESUB_COHERE_TEST_RESOURCES"), dataRoot: os.Getenv("ONESUB_COHERE_TEST_DATA")}
	if wanted := os.Getenv("ONESUB_COHERE_TEST_CUDA_RUNTIME"); wanted != "" {
		state, err := tools.findCohereCUDA(context.Background(), prefs.CohereCUDAFolder, prefs.CohereCUDASelection, false)
		if err != nil || !state.Ready || !strings.EqualFold(state.Files.Runtime, wanted) {
			t.Fatal("selected CUDA runtime", state, err)
		}
	}
	for _, mode := range []string{"verbatim", "clean"} {
		prefs.CohereMode = mode
		cues, err := tools.recognizeCohere(context.Background(), prefs, model, modelDir, wav, t.TempDir(), []speechRegion{{0, duration}}, func(recognitionStep) {})
		if err != nil {
			t.Fatal(err)
		}
		if len(cues) != 1 || len(cues[0].Words) == 0 || cues[0].Text == "" {
			t.Fatal(cues)
		}
		t.Log(mode, filepath.Base(wav), cues[0].Text, len(cues[0].Words))
		// Auto detection changes the decoder prompt. Where the transcript is
		// identical, the same CJK text must retain the same native split anchors.
		if mode == "clean" && !prefs.CohereRealign && (prefs.Language == "zh" || prefs.Language == "ja") && len(cues[0].Words) > 1 {
			if strings.ContainsFunc(cues[0].Text, func(r rune) bool {
				return unicode.IsLetter(r) && !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
			}) {
				continue // mixed scripts can legitimately use spaced word timing in auto mode
			}
			auto := prefs
			auto.Language = "auto"
			again, err := tools.recognizeCohere(context.Background(), auto, model, modelDir, wav, t.TempDir(), []speechRegion{{0, duration}}, func(recognitionStep) {})
			if err != nil || len(again) != 1 {
				t.Fatal("automatic language", again, err)
			}
			if again[0].Text == cues[0].Text && len(again[0].Words) != len(cues[0].Words) {
				t.Fatal("lost native CJK anchors in auto mode", len(again[0].Words), len(cues[0].Words))
			}
		}
	}
	if os.Getenv("ONESUB_COHERE_TEST_EXTENDED") != "1" {
		return
	}
	// The detector rounds duration to milliseconds, while PCM keeps all samples.
	odd := filepath.Join(t.TempDir(), "odd.wav")
	p, err := openPCM(wav)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.write(odd, speechRegion{0, duration}); err != nil {
		t.Fatal(err)
	}
	p.Close()
	raw, err := os.ReadFile(odd)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, make([]byte, 30)...)
	binary.LittleEndian.PutUint32(raw[4:], uint32(len(raw)-8))
	binary.LittleEndian.PutUint32(raw[40:], uint32(len(raw)-44))
	if err = os.WriteFile(odd, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = tools.recognizeCohere(context.Background(), prefs, model, modelDir, odd, t.TempDir(), []speechRegion{{0, duration + 1}}, func(recognitionStep) {}); err != nil {
		t.Fatal("partial millisecond", err)
	}
	prefs.CohereMode = "verbatim"
	prefs.CohereRealign = false
	prefs.Language = "auto"
	regions := []speechRegion{{0, duration / 2}, {duration / 2, duration}}
	cues, err := tools.recognizeCohere(context.Background(), prefs, model, modelDir, wav, t.TempDir(), regions, func(recognitionStep) {})
	if err != nil || len(cues) != 2 || cues[1].StartMs < duration/2 {
		t.Fatal("multiple regions", cues, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	if cues, err := tools.recognizeCohere(ctx, prefs, model, modelDir, wav, t.TempDir(), regions, func(recognitionStep) {}); err == nil || len(cues) > 0 {
		t.Fatal("cancellation published output", cues, err)
	}
	tools.ffmpeg = os.Getenv("ONESUB_FFMPEG")
	tools.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	tools.styles = styles.Client{Executable: os.Getenv("ONESUB_STYLE_WORKER"), Scratch: t.TempDir()}
	prefs.RecognitionMode = recognitionManual
	prefs.Language = "en"
	// Raw ASR can hallucinate on silence. The production VAD/AED boundary,
	// not a hardcoded model-output filter, must prevent that inference entirely.
	silence := filepath.Join(t.TempDir(), "silence.wav")
	if err := jobs.Run(context.Background(), jobs.CommandContext(context.Background(), tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono", "-t", "5", "-c:a", "pcm_s16le", silence), nil); err != nil {
		t.Fatal(err)
	}
	inferred := false
	if result, err := tools.recognizeDocument(context.Background(), prefs, silence, func(s recognitionStep) { inferred = inferred || s.Stage == "load-asr" }); err == nil || inferred || result.Cleanup != nil {
		t.Fatal("silence reached ASR", inferred, err)
	}
	full, err := tools.recognizeDocument(context.Background(), prefs, wav, func(recognitionStep) {})
	if err != nil {
		t.Fatal("full VAD/subtitle pipeline", err)
	}
	defer full.Cleanup()
	if len(full.Document.Cues) == 0 {
		t.Fatal("empty pipeline subtitles")
	}
	catalog, err := tools.styles.Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"srt", "vtt", "ass"} {
		prefs.RecognitionFormat = format
		data, err := tools.renderRecognition(context.Background(), full.Document, prefs, catalog.DefaultStyle, 16.0/9)
		if err != nil || len(data) == 0 {
			t.Fatal(format, err)
		}
	}
	// Real MCP arguments override saved routing and preserve native auto mode.
	dataRoot := t.TempDir()
	if err := settings.Save(filepath.Join(dataRoot, "settings.json"), prefs); err != nil {
		t.Fatal(err)
	}
	server, err := newMCPServer(tools.resources, dataRoot, tools.ffmpeg)
	if err != nil {
		t.Fatal(err)
	}
	serverSide, clientSide := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(context.Background(), serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "cohere-test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "transcribe_media", Arguments: map[string]any{"media_path": wav, "output_dir": t.TempDir(), "model": model.ID, "language": "auto", "cohere_mode": "clean", "cohere_backend": "cpu", "cohere_realign": false, "format": "srt"}})
	if err != nil || result.IsError {
		t.Fatal(result, err)
	}
	raw, err = json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var published subtitleOut
	if err = json.Unmarshal(raw, &published); err != nil || published.Cues == 0 {
		t.Fatal(string(raw), err)
	}
}

func testCUDAStubDLL(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 88)
	copy(data, "MZ")
	binary.LittleEndian.PutUint32(data[60:], 64)
	copy(data[64:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(data[68:], 0x8664)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCohereCUDAMultiLibrarySelection(t *testing.T) {
	originalProber := cohereCUDAProber
	t.Cleanup(func() { cohereCUDAProber = originalProber })

	root := t.TempDir()
	dirA := filepath.Join(root, "CUDA", "v12.6", "bin")
	dirB := filepath.Join(root, "CUDA", "v12.8", "bin")
	for _, dir := range []string{dirA, dirB} {
		for _, name := range []string{"cudart64_12.dll", "cublasLt64_12.dll", "cublas64_12.dll"} {
			testCUDAStubDLL(t, dir, name)
		}
	}
	failDir := ""
	cohereCUDAProber = func(_ context.Context, _ string, files transcribe.CUDAFiles) error {
		if failDir != "" && strings.Contains(files.Runtime, failDir) {
			return errors.New("stub driver mismatch")
		}
		return nil
	}

	tools := toolset{dataRoot: t.TempDir(), resources: t.TempDir()}
	status, err := tools.findCohereCUDA(context.Background(), root, "", true)
	if err != nil {
		t.Fatal(err)
	}
	// Restrict to the two test-root candidates in case the host also has CUDA installs.
	var localCands []cohereCUDACandidate
	for _, c := range status.Candidates {
		if strings.HasPrefix(strings.ToLower(c.Files.Runtime), strings.ToLower(root)) {
			localCands = append(localCands, c)
		}
	}
	if len(localCands) != 2 || localCands[0].Label == localCands[1].Label {
		t.Fatalf("expected 2 distinct local CUDA candidates, got %+v (all %+v)", localCands, status.Candidates)
	}

	// Selecting the second library prioritizes it in both fast inference lookup and UI.
	chosen := localCands[1]
	pinned, err := tools.findCohereCUDA(context.Background(), root, chosen.Key, false)
	if err != nil || !strings.EqualFold(pinned.Files.Key(), chosen.Key) {
		t.Fatalf("fast lookup did not honor saved selection: got %+v, want %+v (err=%v)", pinned.Files, chosen.Files, err)
	}

	// Failure on the pinned library is reported clearly while verified alternatives stay listed.
	failDir = filepath.Join("v12.8", "bin")
	failed, err := tools.findCohereCUDA(context.Background(), root, chosen.Key, true)
	if err != nil || failed.Ready || failed.Problem == "" || len(failed.Candidates) < 2 {
		t.Fatalf("failed pinned selection did not preserve alternatives cleanly: %+v err=%v", failed, err)
	}
	failDir = ""

	// Verify UI selector allows direct switching without folder picker and saves selection optimistically.
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.settings.RecognitionMode = recognitionManual
			a.settings.AsrModel = "cohere-transcribe-2.0-nano-q8_0"
			a.settings.CohereBackend = "cuda"
			a.cudaScan = cohereCUDAScan{
				pending: true,
				status: &cohereCUDAStatus{
					BackendReady: true,
					Ready:        true,
					SelectedKey:  localCands[0].Key,
					Files:        localCands[0].Files,
					Candidates: []cohereCUDACandidate{
						{Key: localCands[0].Key, Label: "LM Studio", Files: localCands[0].Files, Verified: true},
						{Key: localCands[1].Key, Label: "CUDA Toolkit · v12.8", Files: localCands[1].Files, Verified: true},
					},
				},
			}
			view := recognitionSettingsForTest(t, a)
			if !view.HasText(locales.CohereCudaLibrary()) {
				if err := view.Click(locales.CohereTitle()); err != nil {
					t.Fatal(err)
				}
			}
			// Optimistic rescan: previous selector and status stay mounted while pending.
			if !view.HasText(locales.CohereCudaLibrary()) || !view.HasText(locales.CohereCudaReuse("LM Studio")) || !view.HasText(locales.CohereCudaScanning()) {
				t.Fatal("pending rescan hid existing CUDA status/selector", view.Texts())
			}
			before, visible := view.Find(locales.CohereRealign())
			picker, hasPicker := view.Find(locales.CohereCudaLibrary())
			captureRedesign(t, view, "cuda-rescan-"+language)
			a.cudaScan.pending = false
			publishTestEdit(view)
			view.Frame()
			if after, ok := view.Find(locales.CohereRealign()); !visible || !ok || before != after || view.HasText(locales.CohereCudaScanning()) {
				t.Errorf("CUDA rescan changed alignment row: %v → %v", before, after)
			}
			if after, ok := view.Find(locales.CohereCudaLibrary()); !hasPicker || !ok || picker != after {
				t.Errorf("CUDA rescan moved the picker: %v → %v", picker, after)
			}
			captureRedesign(t, view, "cuda-ready-"+language)
			if err := view.Click(locales.CohereCudaLibrary()); err != nil {
				t.Fatal(err)
			}
			if err := view.Click("CUDA Toolkit · v12.8"); err != nil {
				t.Fatal(err)
			}
			if a.settings.CohereCUDASelection != localCands[1].Key || !strings.EqualFold(a.cudaScan.status.Files.Key(), localCands[1].Key) {
				t.Fatalf("direct CUDA selection did not update settings & status: sel=%q files=%+v", a.settings.CohereCUDASelection, a.cudaScan.status.Files)
			}
			prefs, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
			if err != nil || prefs.CohereCUDASelection != localCands[1].Key {
				t.Fatalf("CUDA selection not saved: %+v err=%v", prefs.CohereCUDASelection, err)
			}
			captureRedesign(t, view, "cohere-cuda-multi-"+language)
		})
	}
}
