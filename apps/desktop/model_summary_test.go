package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// Each selectable asset gets its own short explanation. In particular,
// similarly named SenseVoice ASR/hotword assets describe different workflows.
func TestModelSummariesCoverCatalogWithShortSentences(t *testing.T) {
	ends := regexp.MustCompile(`[.!?](?:\s+|$)`)
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, model := range models.Catalog() {
				hint := modelSummary(model.ID)
				if hint == "" {
					t.Fatal("model has no explanation", model.ID)
				}
				if language == "en" {
					for _, sentence := range ends.Split(hint, -1) {
						if len(strings.Fields(sentence)) > 25 {
							t.Fatal("model explanation exceeds 25 words", model.ID, hint)
						}
					}
				}
			}
			if modelSummary(models.FallbackModel) == modelSummary("SenseVoiceSmall") {
				t.Fatal("ASR and the unconnected hotword model share a capability claim")
			}
		})
	}
}

// A long model name may elide in the selector, but native hover must reveal
// the full choice, including its precision, rather than only its field label.
func TestModelChoiceHasFullNativeTooltip(t *testing.T) {
	for _, width := range []int{160, 650} {
		a := nativeForTest(t)
		a.settings.AsrModel = "sherpa-parakeet-tdt-0.6b-v3-fp32"
		tt := settled(t, func() {
			applyStudioTheme()
			a.recognitionModelField(locales.ModelKindAsr(), "asr", &a.settings.AsrModel)
		}, width, 400)
		selectBox, found := tt.Find("Parakeet-TDT 0.6B v3 FP32")
		if !found {
			t.Fatal("model selector is missing")
		}
		tt.MoveTo(ui.Point{X: selectBox.X + selectBox.W/2, Y: selectBox.Y + selectBox.H/2})
		tt.Advance(time.Second)
		count := 0
		for _, text := range tt.Texts() {
			if text == "Parakeet-TDT 0.6B v3 FP32" {
				count++
			}
		}
		want := 1
		if width == 160 {
			want = 2
		}
		if count != want {
			t.Fatalf("width=%d: full model tooltip count=%d, want %d", width, count, want)
		}
	}
}

// The info button stays beside the title. Model changes must keep the
// entire hotword input inside the dialog without moving the close action.
func TestModelSummariesFitFixedSettings(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		for _, width := range []int{900, 1400} {
			for _, scale := range []float32{1, 1.5, 2} {
				t.Run(fmt.Sprintf("%s/%d/%g", language, width, scale), func(t *testing.T) {
					inLocale(t, language, func() {
						a := nativeForTest(t)
						a.settingsOpen, a.settingsTab = true, 1
						tt := settled(t, a.view, int(float32(width)*scale), int(640*scale))
						tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
						area, _ := tt.Find(locales.A11ySettingsContent())
						closeButton, _ := tt.Find(locales.ActionClose())
						for _, dark := range []bool{false, true} {
							tt.SetDark(dark)
							for _, model := range models.Catalog() {
								// Speaker assets live in the model manager, not these
								// ASR/aligner selector fields (covered by manager tests).
								if model.Kind == "diarization" || model.Kind == "dereverb" {
									continue
								}
								a.settingsTab = 1
								title := ""
								switch model.Kind {
								case "asr":
									a.settings.AsrModel, title = model.ID, locales.ModelKindAsr()
								case "aligner":
									a.settings.Aligner, title = model.ID, locales.ModelKindAligner()
								case "separation":
									a.settings.VocalModel, title = model.ID, locales.ModelKindDemucs()
								case "hotword":
									title = locales.ModelKindHotword()
								case "lid":
									a.settingsTab, title = 5, locales.ModelKindLid()
								}
								publishTestEdit(tt)
								tt.Frame()
								hint := modelSummary(model.ID)
								tip := hint + "\n" + a.modelPath(model.ID)
								insideRedesign(t, tt, locales.A11ySettingsContent(), tip, locales.A11yModelOf(title))
								if a.settingsTab == 1 {
									insideRedesign(t, tt, locales.A11ySettingsContent(), locales.SettingsHotwords(), locales.SettingsVocalSeparation(), locales.A11yModelOf(locales.ModelKindAligner()))
									field, ok := tt.AccessByRole(ui.RoleTextField, locales.SettingsHotwords())
									last := field.UnclippedBounds
									if !ok || last.H <= 0 || field.Bounds.H < last.H-1 || last.Y+last.H+17*scale > area.Y+area.H+1 {
										t.Fatal("auxiliary model input crosses the settings footer", last, area)
									}
								}
								hintBox, _ := tt.Find(tip)
								selectBox, _ := tt.Find(locales.A11yModelOf(title))
								if hintBox.Y >= selectBox.Y+selectBox.H {
									t.Fatal("model info icon is not beside its section title", model.ID, hintBox, selectBox)
								}
								if after, _ := tt.Find(locales.A11ySettingsContent()); after != area {
									t.Fatal("model description resized the settings content", model.ID, area, after)
								}
								if button, _ := tt.Find(locales.ActionClose()); button != closeButton {
									t.Fatal("model description moved the close action", model.ID)
								}
								if scale == 1 && model.ID == "sherpa-parakeet-tdt-0.6b-v3-fp32" {
									captureRedesign(t, tt, fmt.Sprintf("model-hints-%s-%d-dark%t", language, width, dark))
								}
							}
						}
					})
				})
			}
		}
	}
}
