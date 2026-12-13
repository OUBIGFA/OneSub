package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/importing"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

// Audit the production pages, not a gallery reproducing their widgets. Light
// establishes the geometry; dark must keep it and contain no white controls.
func TestLobeVisualAudit(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			pages := []string{
				"workbench", "translate", "queue", "style-appearance", "style-layout",
				"studio-cut", "studio-cut-zoomout", "studio-voice", "studio-nodes", "studio-deliver",
				"command-palette", "size-export",
				"settings-0", "settings-1", "settings-2", "settings-3", "settings-4", "settings-5", "settings-6", "settings-7", "settings-8",
				"provider-connection", "compress", "audio", "compose", "export", "insert", "candidates", "model", "speakers", "find-replace", "review", "retranslation",
			}
			for _, page := range pages {
				t.Run(language+"/"+page, func(t *testing.T) {
					a := withStyleCatalog(t)
					switch page {
					case "workbench", "studio-voice":
						// A subtitle-only document exercises the filename, both text
						// tracks, the selection and an empty monitor in the same frame.
						a.snapshot.Manifest.SubtitlePath = "Morning walk.srt"
						a.snapshot.SourceDocument = subtitle.Document{Format: "srt"}
						a.snapshot.Document = subtitle.Document{Format: "srt"}
						for i, line := range [][2]string{
							{"We left just before sunrise.", "我们在日出前出发。"},
							{"The street was still quiet.", "街道还很安静。"},
							{"At the corner, a bakery had opened.", "转角的面包店已经开门了。"},
							{"We stopped for coffee.", "我们停下来喝了杯咖啡。"},
							{"Then we walked to the river.", "然后步行去了河边。"},
						} {
							cue := subtitle.Cue{ID: fmt.Sprint(i + 1), Position: i, StartMs: int64(i) * 3200, EndMs: int64(i+1) * 3200, Text: line[0]}
							a.snapshot.SourceDocument.Cues = append(a.snapshot.SourceDocument.Cues, cue)
							cue.OriginalText, cue.TranslationSource, cue.Text, cue.Translated = line[0], line[0], line[1], true
							a.snapshot.Document.Cues = append(a.snapshot.Document.Cues, cue)
						}
						a.subtitleTab, a.selected = 1, 2
						a.loadDraft()
						if page == "studio-voice" {
							// The voice desk edits the selected line in place.
							a.studioPage = 2
							a.initProduction()
							a.production.line = 1
						}
					case "translate":
						a.workflowTab = 1
					case "queue":
						a.recognitionMode = 1
					case "studio-cut", "studio-cut-zoomout":
						a.studioPage = 1
						a.initProduction()
						a.production.sequence = "seq-1"
						a.production.graph.Nodes = append(a.production.graph.Nodes, flowNode{ID: "seq-1", Kind: "sequence"})
						a.production.clips = []timeline.Clip{
							{Input: 0, Name: "opening.mp4", Track: 1, Start: 0, Length: 6 * time.Second, Source: 6 * time.Second, Gain: 1},
							{Input: 0, Name: "opening.mp4", Track: 2, Start: 0, Length: 6 * time.Second, Source: 6 * time.Second, Gain: 1},
							{Input: 1, Name: "cafe.mp4", Track: 1, Start: 6 * time.Second, Length: 5 * time.Second, Source: 5 * time.Second, Gain: 1},
							{Input: 2, Name: "title-overlay.mov", Track: 0, Start: 2 * time.Second, Length: 4 * time.Second, Source: 4 * time.Second, Gain: 1},
							{Input: 3, Name: "voiceover.wav", Track: 3, Start: 1 * time.Second, Length: 7 * time.Second, Source: 7 * time.Second, Gain: 1},
						}
						a.production.playhead = 4200 * time.Millisecond
						a.production.edit.Select(0)
						if page == "studio-cut-zoomout" {
							a.production.edit.Fit(1200, 11*time.Second)
							a.production.edit.ZoomBy(0.15, a.production.playhead)
						}
					case "studio-nodes":
						a.studioPage = 3
						a.initProduction()
					case "studio-deliver":
						a.studioPage = 4
						a.initProduction()
					case "command-palette":
						a.openCommandPalette()
					case "size-export":
						a.sizeExportOpen = true
					case "speakers":
						a.speakers.open = true
					case "find-replace":
						a.findReplace.open = true
					case "style-appearance":
						a.styleTab = 1
					case "style-layout":
						a.styleTab = 2
					case "provider-connection":
						a.settingsOpen, a.settingsTab, a.providerSettingsTab = true, 2, 1
					case "compress":
						a.compressOpen = true
					case "audio":
						a.compressOpen, a.settings.MediaProcessMode = true, "audio"
					case "compose":
						a.composeOpen = true
					case "export":
						a.exportOpen = true
					case "insert":
						a.insertOpen, a.insertStart, a.insertEnd = true, 360000.123, 360003.789
					case "candidates":
						a.candidatesOpen = true
						a.pending = &importing.Loaded{Selection: importing.Selection{Candidates: []importing.Candidate{{Path: "Example lesson.en.srt", Score: 96, Reason: "language"}, {Path: "Example lessons.vtt", Score: 88, Reason: "similar"}}}}
					case "model":
						a.modelOpen, a.modelSelection = true, a.settings.AsrModel
					case "review":
						a = bulkTranslationReviewApp(t)
					case "retranslation":
						a = checkedReviewApp(t)
					default:
						if strings.HasPrefix(page, "settings-") {
							a.settingsOpen = true
							fmt.Sscanf(page, "settings-%d", &a.settingsTab)
						}
					}
					tt := ui.NewTester(a.view, 1440, 1000)
					tt.SetPreferences(ui.Preferences{ReduceMotion: true})
					var light []ui.AccessInfo
					for _, dark := range []bool{false, true} {
						tt.SetDark(dark)
						tt.Frame()
						controls := auditControls(tt)
						if !dark {
							light = controls
						} else {
							if len(light) != len(controls) {
								t.Errorf("appearance changes control count: %d -> %d", len(light), len(controls))
							}
							for i := range min(len(light), len(controls)) {
								if light[i].Role != controls[i].Role || light[i].Name != controls[i].Name || light[i].Bounds != controls[i].Bounds {
									t.Errorf("dark differs from light layout: %s %v -> %s %v", light[i].Name, light[i].Bounds, controls[i].Name, controls[i].Bounds)
								}
							}
							checkDarkControls(t, tt, controls)
						}
						if a.settingsOpen {
							checkSettingsLabelsLeftAligned(t, tt)
						}
						captureRedesign(t, tt, fmt.Sprintf("audit-%s-%s-dark%t", language, page, dark))
					}
				})
			}
		})
	}
}

func auditControls(tt *ui.Tester) []ui.AccessInfo {
	var controls []ui.AccessInfo
	for _, control := range tt.AccessAll() {
		switch control.Role {
		case ui.RoleButton, ui.RoleMenuButton, ui.RoleTextField, ui.RoleComboBox, ui.RoleCheckBox, ui.RoleSwitch, ui.RoleTab, ui.RoleRadio, ui.RoleToggleButton:
			if !control.Offscreen && control.Bounds.W > 0 && control.Bounds.H > 0 {
				controls = append(controls, control)
			}
		}
	}
	return controls
}

func checkDarkControls(t *testing.T, tt *ui.Tester, controls []ui.AccessInfo) {
	t.Helper()
	image := tt.Image()
	for _, control := range controls {
		// Color samples are content, not theme backgrounds.
		if control.Name == locales.StyleTextColor() || control.Name == locales.StyleOutlineColor() || control.Name == locales.StyleShadowColor() || control.Name == locales.StyleBoxColor() {
			continue
		}
		r := control.Bounds
		bright, sampled := 0, 0
		for y := int(r.Y + 3); y < int(r.Y+r.H-3); y += 3 {
			for x := int(r.X + 3); x < int(r.X+r.W-3); x += 3 {
				if x < 0 || y < 0 || x >= image.Bounds().Dx() || y >= image.Bounds().Dy() {
					continue
				}
				p := image.RGBAAt(x, y)
				if p.R > 200 && p.G > 200 && p.B > 200 {
					bright++
				}
				sampled++
			}
		}
		if sampled > 30 && bright*2 > sampled {
			t.Errorf("white control in dark appearance: %s %v (%d/%d pixels)", control.Name, r, bright, sampled)
		}
	}
}

func checkSettingsLabelsLeftAligned(t *testing.T, tt *ui.Tester) {
	t.Helper()
	var left float32
	for i, label := range []string{locales.SettingsGeneral(), locales.SettingsRecognition(), locales.SettingsLanguageRoutes(), locales.SettingsTranslation(), locales.SettingsTranslationRules(), locales.SettingsMcp(), locales.SettingsStorage(), locales.SettingsAbout()} {
		r, ok := tt.Find(label)
		if !ok {
			t.Errorf("missing settings destination %s", label)
			continue
		}
		if i == 0 {
			left = r.X
		} else if math.Abs(float64(left-r.X)) > .5 {
			t.Errorf("settings labels not left aligned: %s at %g, want %g", label, r.X, left)
		}
	}
}
