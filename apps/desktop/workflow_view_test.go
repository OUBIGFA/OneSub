package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// Workbench preferences use real switches so labels, keyboard activation and
// saved settings keep the same meaning after replacing the checkboxes.
func TestWorkflowSwitchesKeepSettingsAndAlignedActions(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			tt := settled(t, func() { applyStudioTheme(); a.workflowPanel() }, 400, 1600)
			for _, item := range []struct {
				tab   int
				label string
				value *bool
			}{
				{0, locales.SpeakerShow(), &a.settings.ShowSpeakers},
				{0, locales.SpeakerAnnotate(), &a.settings.Diarize},
				{1, locales.WorkflowStripPunctuation(), &a.settings.StripPunctuation},
				{1, locales.WorkflowReplacePeriods(), &a.settings.ReplacePeriods},
				{1, locales.TextAutoSpace(), &a.settings.AutoSpacing},
			} {
				a.workflowTab = item.tab
				publishTestEdit(tt)
				tt.Frame()
				control, found := tt.AccessByRole(ui.RoleSwitch, item.label)
				if !found || !control.Focusable || control.Checked != *item.value {
					t.Fatal("preference is not an accessible native switch", item.label, control)
				}
				before := *item.value
				if err := tt.Click(item.label); err != nil || *item.value == before {
					t.Fatal("switch label did not toggle the preference", item.label, err)
				}
				tt.Key(0, ui.KeySpace)
				if *item.value != before {
					t.Fatal("switch keyboard activation did not toggle the preference", item.label)
				}
			}
			prefs, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
			if err != nil || prefs.ShowSpeakers != a.settings.ShowSpeakers || prefs.Diarize != a.settings.Diarize || prefs.StripPunctuation != a.settings.StripPunctuation || prefs.ReplacePeriods != a.settings.ReplacePeriods || prefs.AutoSpacing != a.settings.AutoSpacing {
				t.Fatal("switch preferences were not saved", err)
			}
			var right float32
			for _, label := range []string{locales.WorkflowStripPunctuation(), locales.WorkflowReplacePeriods(), locales.TextAutoSpace()} {
				control, _ := tt.AccessByRole(ui.RoleSwitch, label)
				if right != 0 && math.Abs(float64(control.Bounds.X+control.Bounds.W-right)) > 1 {
					t.Fatal("translation switch actions are not aligned", label, control.Bounds)
				}
				right = control.Bounds.X + control.Bounds.W
			}
			captureRedesign(t, tt, "workflow-switches-"+language)
		})
	}
}

func TestWorkflowFieldsHaveTaskHierarchy(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.settings.RecognitionMode = recognitionManual
			tt := settled(t, a.workflowPanel, 1200, 1000)
			for range 4 {
				tt.Frame()
			}
			model, _ := tt.Find(locales.WorkflowRecognitionModel())
			spoken, _ := tt.Find(locales.SettingsSourceLanguage())
			format, _ := tt.Find(locales.ExportFormat())
			folder, _ := tt.Find(locales.RecognitionDirectory())
			if model.H <= 0 || math.Abs(float64(model.Y-spoken.Y)) > 1 || format.Y <= model.Y+model.H || folder.Y <= format.Y+format.H {
				t.Fatal("recognition, output format and destination lack hierarchy", model, spoken, format, folder)
			}
			location, _ := tt.Find(locales.RecognitionBesideMedia())
			choose, _ := tt.Find(locales.RecognitionChooseFolder())
			if math.Abs(float64(location.Y+location.H/2-choose.Y-choose.H/2)) > 1 || choose.X <= location.X {
				t.Fatal("destination and action are not aligned", location, choose)
			}
			decoding, _ := tt.Find(locales.WorkflowRecognitionAdvanced())
			if !tt.HasText(locales.SettingsMaxTokens()) || decoding.Y <= folder.Y+folder.H {
				t.Fatal("expanded decoding does not remain below recognition output")
			}
		})
	}
}

func TestWorkflowFolderActionsStayInsideNarrowPanels(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		for _, width := range []int{320, 450, 800} {
			for _, state := range [][2]int{{0, 0}, {0, 1}, {1, 0}} {
				t.Run(fmt.Sprintf("%s/%d/%v", language, width, state), func(t *testing.T) {
					inLocale(t, language, func() {
						a := nativeForTest(t)
						a.workflowTab, a.recognitionMode = state[0], state[1]
						a.settings.RecognitionDir = strings.Repeat("folder/", 50)
						a.settings.TranslationDir = a.settings.RecognitionDir
						tt := settled(t, a.workflowPanel, width, 700)
						for range 4 {
							tt.Frame()
						}
						if a.recognitionMode == 1 {
							for _, label := range []string{locales.BatchAddFiles(), locales.BatchStart(), locales.BatchStartTranslate(), locales.BatchRemove()} {
								box, ok := tt.Find(label)
								if !ok || box.X < 0 || box.X+box.W > float32(width) || box.Y+box.H > 700 {
									t.Fatal("clipped queue control", label, box)
								}
							}
							area, ok := tt.Find(locales.BatchDropArea())
							if !ok || area.H < 300 || area.X < 0 || area.X+area.W > float32(width) || area.Y+area.H > 700 {
								t.Fatal("queue does not use the available panel", area)
							}
							return
						}
						// Scroll until the folder row is in view; the groups below it vary.
						for step := 0; step < 40; step++ {
							if box, ok := tt.Find(locales.RecognitionChooseFolder()); ok && box.W > 0 && box.Y >= 0 && box.Y+box.H <= 700 {
								break
							}
							tt.Scroll(ui.Point{X: float32(width) / 2, Y: 400}, 0, 120)
						}
						for _, label := range []string{locales.RecognitionChooseFolder(), locales.RecognitionResetFolder(), locales.RecognitionDirectory()} {
							box, ok := tt.Find(label)
							if !ok || box.W <= 0 || box.X < 0 || box.X+box.W > float32(width) || box.Y+box.H > 700 {
								t.Fatal("clipped folder control", label, box)
							}
						}
					})
				})
			}
		}
	}
}

// Scheduling remains expanded. Its peer fields remain aligned,
// reachable, and persistent, including edits intended for the next task.
func TestTranslationSchedulingOnWorkbench(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.workflowTab = 1
			tt := settled(t, a.workflowPanel, 800, 1100)
			for range 4 {
				tt.Frame()
			}
			if !tt.HasText(locales.TranslationConcurrency()) {
				t.Fatal("scheduling is not expanded")
			}
			for range 4 {
				tt.Frame()
			}
			concurrency, _ := tt.Find(locales.TranslationConcurrency())
			batch, _ := tt.Find(locales.TranslationBatchSize())
			model, _ := tt.Find(locales.TranslationModel())
			if concurrency.H <= 0 || math.Abs(float64(concurrency.Y-batch.Y)) > 1 || concurrency.Y <= model.Y+model.H {
				t.Fatal("scheduling is not a separate aligned group", concurrency, batch, model)
			}
			a.busy = true
			publishTestEdit(tt)
			tt.Frame()
			for _, field := range []struct{ label, value string }{{locales.TranslationConcurrency(), "4"}, {locales.TranslationBatchSize(), "35"}} {
				if err := tt.Click(field.label); err != nil {
					t.Fatal(err)
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type(field.value)
				tt.Key(0, ui.KeyEnter)
			}
			prefs, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
			if err != nil || prefs.TranslationConcurrency != 4 || prefs.TranslationBatchSize != 35 {
				t.Fatal("scheduling changes not saved", err, prefs.TranslationConcurrency, prefs.TranslationBatchSize)
			}
		})
	}
}

// A shortened inspector may scroll, but neither primary actions nor user-owned
// divider ratios move with its content. No horizontal parameter overflow.
// Both languages run at the shortest desktop height; the ultrawide case uses
// English, whose longer labels are the first to overflow.
func TestDesktopInspectorScrollKeepsCommandsAndDivider(t *testing.T) {
	for _, c := range []struct {
		language string
		size     [2]int
	}{{"zh-Hans", [2]int{1920, 1040}}, {"en", [2]int{1920, 1040}}, {"en", [2]int{3440, 1392}}} {
		language, size := c.language, c.size
		t.Run(fmt.Sprintf("%s/%dx%d", language, size[0], size[1]), func(t *testing.T) {
			inLocale(t, language, func() {
				a := withStyleCatalog(t)
				a.snapshot.Manifest.MediaPath = "test.mp4"
				a.splitY = 35
				tt := settled(t, a.view, size[0], size[1])
				for tab := 0; tab < 2; tab++ {
					a.workflowTab = tab
					for range 6 {
						tt.Frame()
					}
					label := locales.WorkflowStartRecognize()
					if tab == 1 {
						label = locales.WorkflowStartTranslate()
					}
					command, _ := tt.Find(label)
					panel, _ := tt.Find(locales.WorkflowTitle())
					// Scroll the inspector until the destination row is in view.
					for step := 0; step < 40; step++ {
						if r, ok := tt.Find(locales.RecognitionResetFolder()); ok && r.W > 0 && r.Y >= 0 && r.Y+r.H <= float32(size[1])-32 {
							break
						}
						tt.Scroll(ui.Point{X: panel.X + panel.W/2, Y: float32(size[1]) - 100}, 0, 120)
					}
					if after, _ := tt.Find(label); after != command {
						t.Fatal("primary action scrolled away", command, after)
					}
					if a.workflowScroll.MaxX() > 1 || a.styleScroll.MaxX() > 1 {
						t.Fatal("horizontal parameter overflow")
					}
					r, ok := tt.Find(locales.RecognitionResetFolder())
					if !ok || r.W <= 0 || r.Y+r.H > float32(size[1])-32 || r.X+r.W > float32(size[0]) {
						t.Fatal("destination action unreachable", r)
					}
				}
				if a.splitY != 35 {
					t.Fatal("content changed the user's divider")
				}
			})
		})
	}
}

// Enabling AI correction reveals the custom prompt box directly below the
// model selector; it auto-grows with content length, can be dragged freely to
// a custom height, and resets to auto-grow via double-click or the reset button.
func TestCorrectionPromptAutoGrowAndManualResize(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			inLocale(t, lang, func() {
				a := draftApp(t)
				a.workflowTab = 0
				a.settings.CorrectRecognition = false
				tt := newViewTester(t, a.view, 1360, 900)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.Frame()

				if _, ok := tt.Find(locales.CorrectionPrompt()); ok {
					t.Fatal("custom correction prompt should be hidden while AI correction is off")
				}

				a.settings.CorrectRecognition = true
				publishTestEdit(tt)
				tt.Frame()
				panel, _ := tt.Find(locales.WorkflowTitle())
				scrollTo := func(label string) ui.Rect {
					for step := 0; step < 50; step++ {
						if r, ok := tt.Find(label); ok && r.W > 0 && r.Y >= 0 && r.Y+r.H <= 840 {
							return r
						}
						tt.Scroll(ui.Point{X: panel.X + panel.W/2, Y: 760}, 0, 120)
					}
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("control %q not found after scrolling", label)
					}
					return r
				}
				scrollToField := func(label string) ui.Rect {
					for step := 0; step < 50; step++ {
						if node, ok := tt.AccessByRole(ui.RoleTextField, label); ok && node.Bounds.W > 0 && node.Bounds.Y >= 0 && node.Bounds.Y+node.Bounds.H <= 840 {
							return node.Bounds
						}
						tt.Scroll(ui.Point{X: panel.X + panel.W/2, Y: 760}, 0, 120)
					}
					node, ok := tt.AccessByRole(ui.RoleTextField, label)
					if !ok {
						t.Fatalf("text field %q not found after scrolling", label)
					}
					return node.Bounds
				}

				emptyBox := scrollToField(locales.CorrectionPrompt())
				captureRedesign(t, tt, "correction-prompt-empty-"+lang)
				a.settings.CorrectionPrompt = "张四之类的读音或者名词正确的应该都是「章事」\n第2行规则\n第3行规则\n第4行规则\n第5行规则\n第6行规则"
				publishTestEdit(tt)
				tt.Frame()
				grownBox := scrollToField(locales.CorrectionPrompt())
				if grownBox.H <= emptyBox.H+20 {
					t.Fatalf("correction prompt did not auto-grow with content: empty=%.1f grown=%.1f", emptyBox.H, grownBox.H)
				}
				captureRedesign(t, tt, "correction-prompt-autogrow-"+lang)

				// Drag bottom resize handle downward to enlarge height manually.
				a.settings.CorrectionPrompt = "短规则"
				publishTestEdit(tt)
				tt.Frame()
				beforeDrag := scrollToField(locales.CorrectionPrompt())
				grip := scrollTo(locales.CorrectionPromptResize())
				cx, cy := grip.X+grip.W/2, grip.Y+grip.H/2
				tt.Press(ui.Point{X: cx, Y: cy}, 0)
				tt.MoveTo(ui.Point{X: cx, Y: cy + 32})
				during, ok := tt.AccessByRole(ui.RoleTextField, locales.CorrectionPrompt())
				if !ok || math.Abs(float64(during.Bounds.H-beforeDrag.H-32)) > 1 {
					t.Fatalf("prompt while pressed: %+v -> %+v, height %.1f", beforeDrag, during.Bounds, a.correctionPromptHeight)
				}
				tt.MoveTo(ui.Point{X: cx, Y: cy + 90})
				tt.Release(ui.Point{X: cx, Y: cy + 90})
				tt.Frame()
				afterGrow := scrollToField(locales.CorrectionPrompt())
				if afterGrow.H <= beforeDrag.H+40 || a.settings.CorrectionPromptHeight <= 0 {
					t.Fatalf("dragging handle down did not enlarge prompt input: before=%.1f after=%.1f saved=%.1f", beforeDrag.H, afterGrow.H, a.settings.CorrectionPromptHeight)
				}
				captureRedesign(t, tt, "correction-prompt-resized-"+lang)

				// Drag bottom resize handle upward to shrink height manually.
				grip = scrollTo(locales.CorrectionPromptResize())
				cx, cy = grip.X+grip.W/2, grip.Y+grip.H/2
				tt.Press(ui.Point{X: cx, Y: cy}, 0)
				tt.MoveTo(ui.Point{X: cx, Y: cy - 50})
				tt.Release(ui.Point{X: cx, Y: cy - 50})
				tt.Frame()
				afterShrink := scrollToField(locales.CorrectionPrompt())
				if afterShrink.H >= afterGrow.H-20 {
					t.Fatalf("dragging handle up did not shrink prompt input: grown=%.1f shrunk=%.1f", afterGrow.H, afterShrink.H)
				}

				// Clicking the auto-height reset button restores auto-grow mode and persists 0.
				resetBtn := scrollTo(locales.CorrectionPromptAutoHeight())
				tt.ClickAt(ui.Point{X: resetBtn.X + resetBtn.W/2, Y: resetBtn.Y + resetBtn.H/2})
				tt.Frame()
				if a.correctionPromptHeight != 0 || a.settings.CorrectionPromptHeight != 0 {
					t.Fatalf("auto-height reset did not clear manual height: runtime=%.1f saved=%.1f", a.correctionPromptHeight, a.settings.CorrectionPromptHeight)
				}
				prefs, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
				if err != nil || prefs.CorrectionPrompt != "短规则" || prefs.CorrectionPromptHeight != 0 {
					t.Fatalf("correction prompt settings did not persist: err=%v prompt=%q height=%.1f", err, prefs.CorrectionPrompt, prefs.CorrectionPromptHeight)
				}
			})
		})
	}
}
