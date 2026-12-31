package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/importing"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// Every state participates in the initial size, not only the state first
// opened. Select gestures keep the shell and primary action still; the visible
// footer buttons pack to the right instead of reserving hidden preview space.
func TestMediaToolsKeepGeometryAcrossModes(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, scale := range []float32{1, 1.5, 2} {
				for _, first := range []string{"compress", "audio", "stems"} {
					t.Run(fmt.Sprintf("%s/%g/%s", language, scale, first), func(t *testing.T) {
						a := nativeForTest(t)
						a.compressOpen, a.settings.MediaProcessMode = true, first
						tt := newViewTester(t, func() { applyStudioTheme(); a.compressView() }, float32(900*scale), float32(720*scale))
						tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
						tt.Frame()
						labels := []string{locales.ActionCompress(), locales.MediaProcessMode(), locales.CompressFormat(), locales.ComposeAskPath()}
						if first == "stems" {
							labels[2] = locales.StemTracks()
						}
						before := make([]ui.Rect, len(labels))
						for i, label := range labels {
							var ok bool
							if before[i], ok = tt.Find(label); !ok {
								t.Fatal("missing dialog control", label)
							}
						}
						actions := map[string]string{"audio": locales.AudioExtractStart(), "compress": locales.CompressStart(), "stems": locales.StemExport()}
						action, _ := tt.Find(actions[first])
						for _, mode := range []string{locales.MediaExtractAudio(), locales.StemTitle(), locales.MediaCompressVideo(), locales.StemTitle(), locales.MediaExtractAudio(), locales.MediaCompressVideo()} {
							if err := tt.Click(locales.MediaProcessMode()); err != nil {
								t.Fatal(err)
							}
							if err := tt.Click(mode); err != nil {
								t.Fatal(err)
							}
							labels[2] = locales.CompressFormat()
							if a.settings.MediaProcessMode == "stems" {
								labels[2] = locales.StemTracks()
							}
							for i, label := range labels {
								after, ok := tt.Find(label)
								if !ok || after != before[i] {
									t.Errorf("%s moved after choosing %s: %v -> %v", label, mode, before[i], after)
								}
							}
							label := actions[a.settings.MediaProcessMode]
							if after, _ := tt.Find(label); after != action {
								t.Errorf("primary action moved: %v -> %v", action, after)
							}
							cancel, _ := tt.Find(locales.ActionCancel())
							neighbor := action
							if a.settings.MediaProcessMode != "compress" {
								if tt.HasText(locales.ComposeSample()) {
									t.Fatal("audio mode exposes the video sample action")
								}
							} else {
								neighbor, _ = tt.Find(locales.ComposeSample())
							}
							if gap := neighbor.X - cancel.X - cancel.W; math.Abs(float64(gap-8*scale)) > 1 {
								t.Errorf("footer leaves a hidden-action gap: mode=%s gap=%g", a.settings.MediaProcessMode, gap)
							}
							if scale == 1 {
								captureRedesign(t, tt, "stable-media-"+language+"-"+a.settings.MediaProcessMode)
							}
						}
						for _, enc := range []struct {
							label string
							id    string
							tip   string
						}{
							{locales.ComposeEncoderGpu(), "gpu", locales.CompressGpuNote()},
							{locales.ComposeEncoderH264(), "cpu-h264", locales.CompressH264Note()},
							{locales.ComposeEncoderCpu(), "cpu", locales.CompressAv1Note()},
						} {
							if err := tt.Click(locales.ComposeEncoder()); err != nil {
								t.Fatal(err)
							}
							if err := tt.Click(enc.label); err != nil {
								t.Fatal(err)
							}
							for i, label := range labels {
								after, ok := tt.Find(label)
								if !ok || after != before[i] {
									t.Errorf("%s moved after encoder %s: %v -> %v", label, enc.id, before[i], after)
								}
							}
							if after, _ := tt.Find(locales.CompressStart()); after != action {
								t.Errorf("compress action moved after encoder %s: %v -> %v", enc.id, action, after)
							}
							if !tt.HasText(enc.tip) {
								t.Errorf("missing encoder info hint after choosing %s: %s", enc.id, enc.tip)
							}
							prefs, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
							if err != nil || prefs.CompressionEncoder != enc.id {
								t.Fatalf("compression encoder %s not persisted: %v (%q)", enc.id, err, prefs.CompressionEncoder)
							}
							if enc.id == "cpu-h264" && (!tt.HasText("QP 23") || prefs.CompressionH264Quality != "crf23") {
								t.Fatal("compression did not restore its H.264 default")
							}
						}
					})
				}
			}
		})
	}
}

func TestToolbarKeepsFilenameAndOutputActionsInOrder(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, width := range []int{900, 1800} {
				for _, scale := range []float32{1, 1.5, 2} {
					a := draftApp(t)
					filename := strings.Repeat("subtitle-", 40) + ".srt"
					a.snapshot.Manifest.SubtitlePath = filepath.Join("captions", filename)
					tt := newViewTester(t, func() { a.topBar(applyStudioTheme()) }, float32(float32(width)*scale), float32(100*scale))
					tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
					tt.Frame()
					var previous ui.Rect
					for _, label := range []string{locales.ActionAddFiles(), locales.ActionClearWorkbench(), filename, locales.MenuExportSubtitles(), locales.ActionCompress(), locales.OneBotTitle(), locales.ActionSettings(), locales.ActionCompose()} {
						r, ok := tt.Find(label)
						if !ok || r.X < previous.X+previous.W {
							t.Fatalf("toolbar order incorrect: %s %v after %v", label, r, previous)
						}
						previous = r
					}
					insideRedesign(t, tt, locales.A11yToolbar(), filename, locales.ActionSettings(), locales.MenuExportSubtitles())
					a.snapshot.Manifest.MediaPath = filepath.Join("media", "lesson.mp4")
					publishTestEdit(tt)
					tt.Frame()
					insideRedesign(t, tt, locales.A11yToolbar(), "lesson.mp4")
				}
			}
		})
	}
}

// Candidate rows contain two lines, not a single-line button. Their natural
// height must contain the complete reason and keep scores away from filenames.
func TestCandidateRowsContainDetails(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, scale := range []float32{1, 1.5, 2} {
				a := nativeForTest(t)
				name := strings.Repeat("Long subtitle filename ", 6) + ".srt"
				a.candidatesOpen = true
				a.pending = &importing.Loaded{Selection: importing.Selection{Candidates: []importing.Candidate{{Path: filepath.Join("fixtures", name), Score: 100, Reason: "exact"}}}}
				tt := newViewTester(t, func() { applyStudioTheme(); a.candidatesView() }, float32(900*scale), float32(640*scale))
				tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
				tt.Frame()
				insideRedesign(t, tt, name, locales.CandidatesExact())
				visibleRedesign(t, tt, locales.CandidatesTitle(), locales.CandidatesScore(100), locales.CandidatesLater())
				if scale == 1 {
					captureRedesign(t, tt, "candidate-details-"+language)
				}
			}
		})
	}
}

// Dropdown selections must never resize their dialog, grid columns, or sibling
// controls when switching between short and long labels (including Settings ->
// Models by language -> English -EN).
func TestDropdownSelectionsKeepDialogAndLayoutGeometry(t *testing.T) {
	downloadedOptions := func(t *testing.T, ids ...string) []option {
		t.Helper()
		out := make([]option, 0, len(ids))
		for _, id := range ids {
			m, err := models.ByID(id)
			if err != nil {
				t.Fatal(id, err)
			}
			out = append(out, option{m.ID, m.Label})
		}
		return out
	}
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, viewport := range [][2]int{{1440, 900}, {1920, 1080}} {
				for _, scale := range []float32{1, 1.5} {
					t.Run(fmt.Sprintf("settings-routes/%s/%d/%g", language, viewport[0], scale), func(t *testing.T) {
						a := nativeForTest(t)
						a.downloadedAsr = downloadedOptions(t,
							"Qwen3-ASR-0.6B-hf",
							"sherpa-parakeet-tdt-0.6b-v3-fp32",
							"cohere-transcribe-2.0-2b-f16",
							"sherpa-sense-voice-small-int8",
						)
						a.settings.LanguageModels["en"] = "Qwen3-ASR-0.6B-hf"
						a.settingsOpen, a.settingsTab = true, 5
						tt := newViewTester(t, a.view, float32(float32(viewport[0])*scale), float32(float32(viewport[1])*scale))
						tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
						for range 4 {
							tt.Frame()
						}
						enLabel := locales.LanguageBritain() + "-EN"
						zhLabel := locales.LanguageChina() + "-ZH"
						checked := []string{
							locales.SettingsTitle(),
							locales.A11ySettingsTabs(),
							locales.A11ySettingsContent(),
							locales.ActionClose(),
							zhLabel,
							enLabel,
							locales.RouteGroupJaKo(),
							locales.RouteGroupEu(),
							locales.RouteGroupOther(),
						}
						before := make([]ui.Rect, len(checked))
						for i, label := range checked {
							var ok bool
							if before[i], ok = tt.Find(label); !ok {
								t.Fatalf("missing settings route element %q", label)
							}
						}
						if scale == 1 && viewport[0] == 1920 {
							captureRedesign(t, tt, "settings-routes-short-"+language)
						}
						longModel, err := models.ByID("cohere-transcribe-2.0-2b-f16")
						if err != nil {
							t.Fatal(err)
						}
						shortModel, err := models.ByID("Qwen3-ASR-0.6B-hf")
						if err != nil {
							t.Fatal(err)
						}
						for _, targetLabel := range []string{longModel.Label, shortModel.Label, longModel.Label} {
							if err := tt.Click(enLabel); err != nil {
								t.Fatal(err)
							}
							if err := tt.Click(targetLabel); err != nil {
								t.Fatal(err)
							}
							for i, label := range checked {
								after, ok := tt.Find(label)
								if !ok || after != before[i] {
									t.Fatalf("element %q changed geometry after picking %q: %v -> %v", label, targetLabel, before[i], after)
								}
							}
						}
						if scale == 1 && viewport[0] == 1920 {
							captureRedesign(t, tt, "settings-routes-long-"+language)
						}
					})
				}
			}

			// Inline scope dropdown in Find & Replace must keep dialog and control rects fixed.
			t.Run("find-replace/"+language, func(t *testing.T) {
				a := storeApp(t, subtitle.Cue{ID: "c1", Text: "hello", TranslationSource: "hi", Translated: true})
				a.subtitleTab = 1
				a.findReplace.open = true
				tt := settled(t, func() { applyStudioTheme(); a.findReplaceView() }, 1280, 720)
				titleBefore, _ := tt.Find(locales.FindReplace())
				scopeBefore, _ := tt.Find(locales.FindScope())
				replaceBefore, _ := tt.Find(locales.ReplaceAll())
				for _, choice := range []string{locales.TabSource(), locales.TabTranslation(), locales.TabSource()} {
					if err := tt.Click(locales.FindScope()); err != nil {
						t.Fatal(err)
					}
					if err := tt.Click(choice); err != nil {
						t.Fatal(err)
					}
					if r, _ := tt.Find(locales.FindReplace()); r != titleBefore {
						t.Fatalf("find/replace dialog moved on %q: %v -> %v", choice, titleBefore, r)
					}
					if r, _ := tt.Find(locales.FindScope()); r != scopeBefore {
						t.Fatalf("find/replace scope select resized on %q: %v -> %v", choice, scopeBefore, r)
					}
					if r, _ := tt.Find(locales.ReplaceAll()); r != replaceBefore {
						t.Fatalf("find/replace primary action moved on %q: %v -> %v", choice, replaceBefore, r)
					}
				}
			})

			// Workflow target language dropdown must keep single-line height across short and long names.
			t.Run("workflow-language/"+language, func(t *testing.T) {
				a := nativeForTest(t)
				a.workflowTab = 1
				a.settings.TargetLanguage = "en"
				tt := settled(t, func() { applyStudioTheme(); a.workflowPanel() }, 320, 900)
				targetBefore, ok := tt.Find(locales.TranslationTarget())
				styleBefore, ok2 := tt.Find(locales.TranslationStyle())
				if !ok || !ok2 {
					t.Fatalf("missing workflow controls: target=%v style=%v", ok, ok2)
				}
				a.settings.TargetLanguage = "zh-TW"
				publishTestEdit(tt)
				tt.Frame()
				if r, _ := tt.Find(locales.TranslationTarget()); r != targetBefore {
					t.Fatalf("language select resized across options: %v -> %v", targetBefore, r)
				}
				if r, _ := tt.Find(locales.TranslationStyle()); r != styleBefore {
					t.Fatalf("sibling control shifted on language change: %v -> %v", styleBefore, r)
				}
			})
		})
	}
}
