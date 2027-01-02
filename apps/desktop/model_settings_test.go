package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestModelSettingsWorkspaces(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, size := range [][2]int{{900, 640}, {1440, 1000}} {
				a := nativeForTest(t)
				p := &a.sound
				p.health.Version = soundbox.Version
				p.message = "Soundbox " + soundbox.Version + " · CPU"
				p.models = []soundbox.Model{
					{ID: "voice", Name: "Kokoro", Category: "voice", Verified: true},
					{ID: "foley", Name: "Foley", Category: "sfx", Status: "not_installed", Enabled: true, Provider: "local", Description: "Generate audio from a text description"},
					{ID: "vc", Name: "Voice conversion", Task: "vc", Status: "installed", Enabled: true, Provider: "local"},
				}
				a.settingsOpen = true
				tt := settled(t, func() { applyStudioTheme(); a.settingsView() }, size[0], size[1])
				area, _ := tt.Find(locales.A11ySettingsContent())
				closeButton, _ := tt.Find(locales.ActionClose())
				click := func(label string) {
					t.Helper()
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
				}
				for _, dark := range []bool{false, true} {
					tt.SetDark(dark)
					insideRedesign(t, tt, locales.A11ySettingsTabs(), locales.ModelManageTitle(), locales.SettingsTranslation())
					click(locales.SettingsTranslation())
					if a.settingsTab != 2 || isModelSettings(a.settingsTab) || tt.HasText(locales.ModelWorkspace()) {
						t.Fatal("provider settings must open directly from the sidebar")
					}
					insideRedesign(t, tt, locales.A11ySettingsContent(), locales.TranslationAddProvider(), locales.TranslationModels(), locales.TranslationService())
					captureRedesign(t, tt, fmt.Sprintf("providers-%s-%d-%t", language, size[0], dark))
					click(locales.ModelManageTitle())
					if a.settingsTab != recognitionModelsTab || tt.HasText(locales.TranslationAddProvider()) {
						t.Fatal("model management opened provider settings")
					}
					for i, label := range []string{locales.StudioTranslate(), locales.StudioSound(), locales.ModelVoiceNodes(), "ComfyUI"} {
						click(label)
						if a.settingsTab != modelSettingsTabs[i] {
							t.Fatalf("wrong group for %s: %d", label, a.settingsTab)
						}
						insideRedesign(t, tt, locales.A11ySettingsContent(), locales.ModelWorkspace(), locales.StudioTranslate(), locales.StudioSound(), locales.ModelVoiceNodes(), "ComfyUI")
						if r, _ := tt.Find(locales.ActionClose()); r != closeButton {
							t.Fatal("close button moved", r, closeButton)
						}
						if r, _ := tt.Find(locales.A11ySettingsContent()); r != area {
							t.Fatal("settings moved", r, area)
						}
						captureRedesign(t, tt, fmt.Sprintf("models-%s-%d-%d-%t", language, size[0], i, dark))
						switch a.settingsTab {
						case recognitionModelsTab:
							insideRedesign(t, tt, locales.A11ySettingsContent(), locales.ModelDownload(), locales.ModelVerify(), locales.ModelFiles())
						case voiceModelsTab:
							insideRedesign(t, tt, locales.A11ySettingsContent(), locales.StudioDownloadModel(), locales.SfxEnable())
							if p.manage != "voice" || tt.HasText(locales.SfxAssistant()) || tt.HasText("Foley") {
								t.Fatal("voice catalog leaked audio tools", p.manage)
							}
						case soundModelsTab:
							insideRedesign(t, tt, locales.A11ySettingsContent(), locales.SfxDownload(), locales.SfxAssistantCheck())
							if p.manage != "foley" || tt.HasText(locales.StudioVoiceClone()) {
								t.Fatal("wrong sound catalog", p.manage)
							}
						case comfyTab:
							insideRedesign(t, tt, locales.A11ySettingsContent(), locales.ComfyRunMode())
						}
					}
				}
			}
		})
	}
}

func TestProviderSettingsIndependentFromModelManagement(t *testing.T) {
	a := modelApp(t)
	a.studioPage = 1 // Edit has no dedicated local model group.
	a.settingsOpen, a.settingsTab = true, 2
	tt := settled(t, func() { applyStudioTheme(); a.settingsView() }, 900, 640)
	if err := tt.Click(locales.TranslationModel()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("studio/manual")
	if err := tt.Click(locales.ModelManageTitle()); err != nil {
		t.Fatal(err)
	}
	if !isModelSettings(a.settingsTab) || !tt.HasExactText(locales.ModelWorkspace()) || tt.HasExactText(locales.TranslationModels()) {
		t.Fatal("Edit routed model management to the provider page", a.settingsTab)
	}
	if err := tt.Click(locales.SettingsTranslation()); err != nil {
		t.Fatal(err)
	}
	if a.settingsTab != 2 || a.settings.ProviderModel != "studio/manual" || !a.settings.Provider().KeepsModel("studio/manual") || !tt.HasText("model-b") {
		t.Fatal("switching categories lost the provider draft or saved catalog")
	}
}

func TestModelSettingsEntryPoints(t *testing.T) {
	a := nativeForTest(t)
	d := a.soundDraft()
	d.Mode, d.VoiceMode = "models", "models"
	a.studioPage = 2
	if a.voiceTools() || a.soundDraft().Mode != "sfx" || d.VoiceMode != "" {
		t.Fatal("old project opened the removed tool")
	}
	for _, options := range [][]option{soundModes(), dubModes()} {
		if slices.ContainsFunc(options, func(o option) bool { return o.ID == "models" }) {
			t.Fatal("model manager still in workspace tools")
		}
	}
	for page, tab := range map[int]int{0: recognitionModelsTab, 1: recognitionModelsTab, 2: voiceModelsTab, 3: voiceModelsTab, soundPage: soundModelsTab} {
		a.studioPage = page
		a.openWorkspaceModels()
		if !a.settingsOpen || a.settingsTab != tab || a.studioPage != page {
			t.Fatal("wrong workspace shortcut", page, a.settingsTab)
		}
	}
	a.settingsOpen = false
	a.studioPage = soundPage
	a.sound.health.Version = soundbox.Version
	a.sound.models = []soundbox.Model{{ID: "fx", Name: "Foley", Category: "sfx", Enabled: true, Status: "needs_runtime"}}
	tt := settled(t, a.view, 1100, 760)
	if tt.HasText(locales.SfxInstallEngine()) || !tt.HasText(locales.ModelManageTitle()) {
		t.Fatal("workspace has a runtime installer or no route to settings")
	}
	if err := tt.Click(locales.ModelManageTitle()); err != nil || a.settingsTab != soundModelsTab || a.sound.manage != "fx" || !tt.HasText(locales.SfxInstallEngine()) || d.Mode != "sfx" {
		t.Fatal("missing sound model did not open settings", err)
	}
	if err := tt.Click(locales.ActionClose()); err != nil || a.settingsOpen || d.Mode != "sfx" {
		t.Fatal("failed to restore work", err)
	}
	a.modelSelection = models.FallbackModel
	for _, m := range dotsDownloads(a.dataRoot) {
		a.modelDownloads = map[string]*modelDownloadState{m.ID: {modelID: m.ID, phase: modelDownloadRunning, stage: models.StageDownload, done: 20, total: 100}}
		a.openActiveModelDownload()
		if a.settingsTab != voiceModelsTab || a.modelSelection != models.FallbackModel {
			t.Fatal("speech download lost", m.ID)
		}
		panel := settled(t, func() { applyStudioTheme(); a.settingsView() }, 900, 640)
		insideRedesign(t, panel, locales.A11ySettingsContent(), locales.ModelCancelDownload(), locales.A11yModelDownloadProgress())
	}
}

func TestModelSettingsMissingRecognitionFiles(t *testing.T) {
	a := nativeForTest(t)
	p := &a.settings
	p.RecognitionMode, p.Language = recognitionManual, "zh"
	p.AsrModel, p.Aligner = "Qwen3-ASR-0.6B-hf", "Qwen3-ForcedAligner-Ultra"
	check := func(id string) {
		t.Helper()
		a.settingsOpen = false
		if a.validateRecognition(*p, locales.ActionRecognize()) || !a.settingsOpen || a.settingsTab != recognitionModelsTab || a.modelSelection != id {
			t.Fatalf("missing %s opened tab %d on %s", id, a.settingsTab, a.modelSelection)
		}
	}
	check(p.AsrModel)
	p.ModelPaths[p.AsrModel] = t.TempDir()
	check(p.AsrModel)
	p.ModelPaths[p.AsrModel] = stageDummyModel(t, p.AsrModel)
	check(p.Aligner)
	p.ModelPaths[p.Aligner] = stageDummyModel(t, p.Aligner)
	p.VocalSeparation, p.VocalModel = true, "htdemucs_ft"
	check(p.VocalModel)
	p.VocalSeparation = false
	p.Hotwords = "OneSub"
	check("SenseVoiceSmall")
	p.Hotwords, p.AsrModel, p.CohereRealign = "", "cohere-transcribe-2.0-nano-q8_0", true
	check(p.AsrModel)
	p.ModelPaths[p.AsrModel] = stageDummyModel(t, p.AsrModel)
	check("omniASR-CTC-300M-v2-hf")
}

func TestModelSettingsRevealSelection(t *testing.T) {
	a := nativeForTest(t)
	a.openRecognitionModels("speaker-embedding")
	tt := settled(t, func() { applyStudioTheme(); a.settingsView() }, 900, 640)
	m, _ := models.ByID("speaker-embedding")
	row, ok := tt.AccessByRole(ui.RoleButton, m.Label)
	if !ok || row.Bounds.H < row.UnclippedBounds.H-1 || row.Bounds.H == 0 {
		t.Fatal("selected item not revealed", row.Bounds, row.UnclippedBounds)
	}
	insideRedesign(t, tt, locales.A11ySettingsContent(), locales.SpeakerDownload(), locales.ModelDownload())
	earlier, ok := tt.AccessByRole(ui.RoleButton, "Qwen3-ASR 0.6B")
	if !ok || earlier.Bounds.H != 0 {
		t.Fatal("expected earlier model above viewport", earlier.Bounds)
	}
	tt.Scroll(row.Bounds.Center(), 0, earlier.UnclippedBounds.Y-row.Bounds.Y+row.Bounds.H)
	before, ok := tt.AccessByRole(ui.RoleButton, "Qwen3-ASR 0.6B")
	if !ok || before.Bounds.H == 0 {
		t.Fatal("scroll did not reveal the earlier model", before.Bounds, before.UnclippedBounds, a.modelCatalogScroll.Y())
	}
	a.modelDownloads = map[string]*modelDownloadState{m.ID: {modelID: m.ID, phase: modelDownloadRunning, stage: models.StageDownload, done: 20, total: 100, file: strings.Repeat("weights", 12)}}
	publishTestEdit(tt)
	tt.Frame()
	row, ok = tt.AccessByRole(ui.RoleButton, "Qwen3-ASR 0.6B")
	if !ok || row.Bounds != before.Bounds {
		t.Fatal("download update moved the catalog", before.Bounds, row.Bounds, a.modelCatalogScroll.Y())
	}
	a.openActiveModelDownload()
	publishTestEdit(tt)
	tt.Frame()
	row, ok = tt.AccessByRole(ui.RoleButton, m.Label)
	if !ok || row.Bounds.H < row.UnclippedBounds.H-1 || row.Bounds.H == 0 {
		t.Fatal("reopening the active download did not reveal it", row.Bounds, row.UnclippedBounds)
	}
	tt.Resize(1800, 1280)
	tt.SetPreferences(ui.Preferences{TextScale: 2, ReduceMotion: true})
	tt.Frame()
	row, ok = tt.AccessByRole(ui.RoleButton, m.Label)
	if !ok || row.Bounds.H < row.UnclippedBounds.H-1 || row.Bounds.H == 0 {
		t.Fatal("text scale change hid the selected model", row.Bounds, row.UnclippedBounds)
	}
}
