package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// Unavailable ASR choices are visible for discovery, but cannot become the
// active recognition model. The manager has a separate downloadable catalog.
func TestSettingsAsrDisablesMissingModelsAndKeepsManagementCatalog(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.settings.AsrModel = models.FallbackModel
			a.downloadedAsr = []option{{models.FallbackModel, "SenseVoiceSmall INT8"}}
			a.settingsOpen, a.settingsTab = true, 1
			tt := settled(t, a.view, 1400, 800)
			if err := tt.Click(locales.A11yModelOf(locales.ModelKindAsr())); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText("Qwen3-ASR 1.7B") || !tt.HasText(locales.ModelNotDownloaded()) {
				t.Fatal("settings lost unavailable models or their state", tt.Texts())
			}
			if err := tt.Click("Qwen3-ASR 1.7B"); err != nil || a.settings.AsrModel != models.FallbackModel {
				t.Fatal("missing model became the active ASR choice", a.settings.AsrModel, err)
			}
			tt.Key(0, ui.KeyEscape)
			if err := tt.Click(locales.ModelManageTitle()); err != nil {
				t.Fatal(err)
			}
			for _, series := range []string{locales.ModelSeriesQwenAsr(), locales.ModelSeriesParakeet(), locales.ModelSeriesSherpaAsr(), locales.ModelSeriesAligner(), locales.ModelSeriesAux()} {
				if !tt.HasText(series) {
					t.Fatal("model manager lost series header", series, tt.Texts())
				}
			}
			if err := tt.ScrollIntoView("Qwen3-ASR 1.7B"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("Qwen3-ASR 1.7B"); err != nil {
				t.Fatal("manager could not select a download target", err)
			}
			if a.modelSelection != "Qwen3-ASR-1.7B-hf" || a.settings.AsrModel != models.FallbackModel {
				t.Fatal("management target changed the active ASR model", a.modelSelection, a.settings.AsrModel)
			}
		})
	}
}

// Use the actual installed model directory for download/delete UI states.
// The disabled download button stays gray and says Downloaded; cancelling a
// recycle confirmation leaves the real assets untouched.
func TestDownloadedModelManagerStatesAndFixedLayout(t *testing.T) {
	root := os.Getenv("ONESUB_SHERPA_TEST_MODELS")
	if root == "" {
		t.Skip("set ONESUB_SHERPA_TEST_MODELS for installed model UI states")
	}
	for _, language := range []string{"zh-Hans", "en"} {
		for _, scale := range []float32{1, 1.5, 2} {
			t.Run(fmt.Sprintf("%s/%g", language, scale), func(t *testing.T) {
				inLocale(t, language, func() {
					a := nativeForTest(t)
					a.settings.ModelPaths[models.FallbackModel] = filepath.Join(root, models.FallbackModel)
					a.openRecognitionModels(models.FallbackModel)
					tt := settled(t, a.view, int(900*scale), int(640*scale))
					tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
					insideRedesign(t, tt, locales.SettingsTitle(), "SenseVoiceSmall INT8", locales.ModelCatalog(), locales.A11yModelChooseFolder(), locales.ModelVerify(), locales.ModelDelete(), locales.ModelDownload(), locales.ActionClose())
					if !tt.HasText(locales.ModelDownloaded()) {
						t.Fatal("completed model has no downloaded button state", tt.Texts())
					}
					if err := tt.Click(locales.ModelDownload()); err != nil || tt.Focused(locales.ModelDownload()) || a.busy {
						t.Fatal("downloaded model started another download", err)
					}
					if err := tt.Click(locales.ModelDelete()); err != nil || a.modelRecycle != models.FallbackModel {
						t.Fatal("delete did not show a native recycle confirmation", err)
					}
					if !tt.HasText(locales.ModelRecycleNote()) {
						t.Fatal("recycle confirmation is missing")
					}
					if err := tt.Click(locales.ActionCancel()); err != nil || a.modelRecycle != "" || a.busy {
						t.Fatal("cancelled model deletion continued", err)
					}
					model, _ := models.ByID(models.FallbackModel)
					if !model.FilesPresent(a.modelPath(model.ID)) {
						t.Fatal("cancel changed real model files")
					}
				})
			})
		}
	}
}

func TestModelProgressKeepsFileList(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.openRecognitionModels("Qwen3-ASR-0.6B-hf")
			tt := settled(t, func() { applyStudioTheme(); a.settingsView() }, 900, 640)
			before, visible := tt.Find(locales.ModelFiles())
			next, found := tt.AccessByRole(ui.RoleButton, "Qwen3-ASR 1.7B")
			dl := &modelDownloadState{modelID: a.modelSelection, label: "Qwen3-ASR 0.6B", file: "model.safetensors", stage: models.StageDownload, total: 1580000000, done: 830000000, speedBPS: 10240000}
			a.modelDownloads = map[string]*modelDownloadState{a.modelSelection: dl}
			for _, phase := range []modelDownloadPhase{modelDownloadRunning, modelDownloadVerifying, modelDownloadFailed, modelDownloadCancelled, modelDownloadIdle} {
				dl.phase = phase
				if phase == modelDownloadVerifying {
					dl.stage = models.StageVerify
				}
				if phase == modelDownloadFailed {
					dl.err = "The download was interrupted"
				}
				publishTestEdit(tt)
				tt.Frame()
				captureRedesign(t, tt, fmt.Sprintf("model-progress-%s-%d", language, phase))
				if r, ok := tt.Find(locales.ModelFiles()); !visible || !ok || r != before {
					t.Errorf("%s phase %d moved file list %v to %v", language, phase, before, r)
				}
				if row, ok := tt.AccessByRole(ui.RoleButton, "Qwen3-ASR 1.7B"); !found || !ok || row.Bounds != next.Bounds {
					t.Errorf("%s phase %d moved next model %v to %v", language, phase, next.Bounds, row.Bounds)
				}
				if _, ok := tt.Find(locales.A11yModelDownloadProgress()); ok != dl.active() || tt.HasText(dl.err) && dl.err != "" && phase != modelDownloadFailed {
					t.Errorf("wrong model status in phase %d", phase)
				}
			}
		})
	}
}

func TestModelManagerShowsStructuredDetailsAndInlineFolder(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, size := range [][2]int{{900, 640}, {1440, 1000}} {
				for _, dark := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%d/dark%t", language, size[0], dark), func(t *testing.T) {
						a := nativeForTest(t)
						a.openRecognitionModels("Qwen3-ASR-0.6B-hf")
						tt := settled(t, func() {
							applyStudioTheme()
							a.settingsView()
						}, size[0], size[1])
						tt.SetDark(dark)
						tt.Frame()
						insideRedesign(t, tt, locales.SettingsTitle(), locales.ModelCatalog(), locales.ModelFiles(), "1.58 GB", locales.ModelLangShortQwen(), locales.A11yModelFolder(), locales.A11yModelChooseFolder(), locales.ModelDownload(), locales.ActionClose())
						var folder ui.Rect
						var okFolder bool
						// The folder is the path row of that name, taller than
						// its field caption.
						for _, node := range tt.AccessAll() {
							if node.Name == locales.A11yModelFolder() && node.Bounds.H > folder.H {
								folder, okFolder = node.Bounds, true
							}
						}
						choose, okChoose := tt.Find(locales.A11yModelChooseFolder())
						// The choose action ends the path row, on its line.
						if !okFolder || !okChoose || choose.X < folder.X+folder.W/2 || choose.X+choose.W > folder.X+folder.W+1 || choose.Y+choose.H < folder.Y || folder.Y+folder.H < choose.Y {
							t.Fatalf("choose folder is not inline beside path: folder=%v choose=%v", folder, choose)
						}
						if !tt.HasText("model.safetensors") || !tt.HasText(locales.ModelLangShortQwen()) {
							t.Fatalf("model details missing file readiness or languages: %v", tt.Texts())
						}
						if err := tt.ScrollIntoView("Qwen3-ASR 1.7B"); err != nil {
							t.Fatal(err)
						}
						if err := tt.Click("Qwen3-ASR 1.7B"); err != nil {
							t.Fatal(err)
						}
						if a.modelSelection != "Qwen3-ASR-1.7B-hf" || !tt.HasText("4.08 GB") || !tt.HasText(modelSummary("Qwen3-ASR-1.7B-hf")) {
							t.Fatalf("catalog click did not switch model details: sel=%q texts=%v", a.modelSelection, tt.Texts())
						}
						a.modelSelection = "htdemucs_ft"
						publishTestEdit(tt)
						tt.Frame()
						if tt.HasText(locales.ModelLangShortQwen()) || !tt.HasText("htdemucs_ft_vocals.safetensors") {
							t.Fatalf("aux model switch did not update details cleanly: sel=%q texts=%v", a.modelSelection, tt.Texts())
						}
					})
				}
			}
		})
	}
}
