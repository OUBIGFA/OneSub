package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/importing"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// Audit the production pages, not a gallery reproducing their widgets. Light
// establishes the geometry; dark must keep it and contain no white controls.
func TestLobeVisualAudit(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			pages := []string{
				"workbench", "translate", "translate-split", "queue", "style-appearance", "style-layout",
				"studio-cut", "studio-cut-track-heights", "studio-cut-clip", "studio-cut-list", "studio-cut-zoomout", "studio-cut-split", "studio-cut-titles", "studio-cut-styles", "studio-cut-captions", "studio-cut-audio", "studio-voice", "studio-voice-media", "studio-nodes", "studio-deliver",
				"command-palette", "size-export", "edit-export", "deliver-export",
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
						morningWalk(a)
						if page == "studio-voice" {
							// The voice desk edits the selected line in place.
							a.studioPage = 2
							a.initProduction()
							a.production.line = 1
						}
					case "translate":
						a.workflowTab = 1
					case "translate-split":
						a.workflowTab = 1
						a.settings.SplitRebuild, a.settings.RebuildProvider = true, a.settings.ActiveProvider
					case "queue":
						a.recognitionMode = 1
					case "studio-cut", "studio-cut-clip", "studio-cut-list", "studio-cut-zoomout", "studio-cut-split", "studio-cut-titles", "studio-cut-styles", "studio-cut-captions", "studio-cut-audio", "studio-voice-media":
						morningWalk(a)
						studioMediaFixture(t, a, page)
					case "studio-cut-track-heights":
						morningWalk(a)
						studioMediaFixture(t, a, "studio-cut")
						if seq := a.production.node(a.production.sequence); seq != nil {
							for len(seq.Tracks) < 6 {
								seq.Tracks = append(seq.Tracks, sequenceTrackState{})
							}
							seq.Tracks[2].Height = 64
							seq.Tracks[3].Height = 92
							seq.Tracks[5].Height = 28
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
						a.composeOpen = true
						a.settings.ComposeBySize = true
					case "edit-export":
						morningWalk(a)
						studioMediaFixture(t, a, "studio-cut")
						a.composeScope = composeScopeEdit
						a.composeOpen = true
					case "deliver-export":
						morningWalk(a)
						studioMediaFixture(t, a, "studio-cut")
						a.studioPage = 4
						a.composeScope = composeScopeDeliver
						a.composeOpen = true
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
						a.openRecognitionModels(a.settings.AsrModel)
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
					tt := newViewTester(t, a.view, 1440, 1000)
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
	for i, label := range []string{locales.SettingsGeneral(), locales.SettingsRecognition(), locales.SettingsLanguageRoutes(), locales.ModelManageTitle(), locales.SettingsTranslation(), locales.SettingsTranslationRules(), locales.SettingsMcp(), locales.SettingsStorage(), locales.SettingsAbout()} {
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

// morningWalk is a five-line bilingual document with its second line
// selected, the subtitles the studio pages and the workbench share.
func morningWalk(a *NativeApp) {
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
		cue := subtitle.Cue{ID: fmt.Sprint(i + 1), Position: i, StartMs: int64(i) * 2600, EndMs: int64(i+1)*2600 - 100, Text: line[0]}
		a.snapshot.SourceDocument.Cues = append(a.snapshot.SourceDocument.Cues, cue)
		cue.OriginalText, cue.TranslationSource, cue.Text, cue.Translated = line[0], line[0], line[1], true
		a.snapshot.Document.Cues = append(a.snapshot.Document.Cues, cue)
	}
	a.subtitleTab, a.selected = 1, 2
	a.loadDraft()
}

// studioMediaFixture opens the studio on real media made by FFmpeg: the
// workbench's video with its subtitles, a second shot, an overlay and
// music, decoded to real contact frames and waveforms.
func studioMediaFixture(t *testing.T, a *NativeApp, page string) {
	t.Helper()
	ff, probe := os.Getenv("ONESUB_FFMPEG"), os.Getenv("ONESUB_FFPROBE")
	if ff == "" || probe == "" {
		t.Skip("requires media tools")
	}
	ctx := context.Background()
	studioMedia.once.Do(func() { studioMedia.paths, studioMedia.err = makeStudioMedia(ctx, ff) })
	if studioMedia.err != nil {
		t.Fatal(studioMedia.err)
	}
	opening, cafe, broll, music := studioMedia.paths[0], studioMedia.paths[1], studioMedia.paths[2], studioMedia.paths[3]
	// Decoders still read the files while a page is open; stop them with it.
	t.Cleanup(func() {
		a.production.closeProgram()
		a.production.closeMonitor()
		a.production.closeOverlay()
	})
	a.ffmpeg, a.probe = ff, probe
	a.mediaPath, a.duration = opening, 14
	a.studioPage = 1
	if strings.HasPrefix(page, "studio-voice") {
		a.studioPage = 2
	}
	a.initProduction()
	p := &a.production
	n := p.node("cut")
	p.sequence = n.ID
	p.restoreTimeline(n)
	info := func(path string) media.Info {
		i, err := media.Probe(ctx, probe, path)
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	p.recordAsset("video", opening, info(opening))
	p.playhead = 14 * time.Second
	p.place(a.studioAsset(cafe, info(cafe)), 0, p.playhead)
	p.playhead = 2 * time.Second
	p.place(a.studioAsset(broll, info(broll)), 1, p.playhead)
	p.place(a.studioAsset(music, info(music)), 2, 0)
	for _, m := range p.assets {
		if err := m.load(ctx, ff, probe); err != nil {
			t.Fatal(err)
		}
	}
	p.updateClipSources()
	n = p.node("cut")
	p.playhead = 3200 * time.Millisecond
	a.addTitle(1)
	p.titles[0].Text = "Morning walk"
	p.commitSequence()
	p.edit.Select(-1)
	switch page {
	case "studio-cut-clip":
		p.edit.Select(0)
	case "studio-cut-list":
		a.settings.StudioBinView = 2
		p.monitorMode = 1
		p.assetID = p.graph.Nodes[len(p.graph.Nodes)-3].ID
		a.openSourceMonitor()
	case "studio-cut-split":
		p.splitMonitor = true
		p.edit.Select(1)
		p.assetID = p.graph.Nodes[len(p.graph.Nodes)-3].ID
		a.openSourceMonitor()
	case "studio-cut-titles":
		p.libraryTab = 2
		p.edit.Select(len(p.clips) - 1)
	case "studio-cut-captions":
		p.libraryTab = 3
	case "studio-cut-audio":
		p.libraryTab = 1
	case "studio-cut-styles":
		p.libraryTab = 4
		n.Look = "film"
	case "studio-cut-zoomout":
		p.edit.Fit(1200, 19*time.Second)
		p.edit.ZoomBy(0.15, p.playhead)
	}
}

// studioMedia is made once per test process and removed after the run,
// as the timeline's decoders may still hold a file when a page closes.
var studioMedia struct {
	once  sync.Once
	dir   string
	paths []string
	err   error
}

func makeStudioMedia(ctx context.Context, ff string) ([]string, error) {
	dir, err := os.MkdirTemp("", "onesub-studio-media-")
	if err != nil {
		return nil, err
	}
	studioMedia.dir = dir
	var paths []string
	for _, m := range []struct {
		name string
		args []string
	}{
		{"Morning walk.mp4", append(append([]string{"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=30:duration=14", "-f", "lavfi", "-i", "sine=frequency=330:duration=14"}, testH264Args(ctx, ff, 640, 360)...), "-c:a", "aac", "-shortest")},
		{"cafe.mp4", append(append([]string{"-f", "lavfi", "-i", "smptehdbars=size=640x360:rate=30:duration=5", "-f", "lavfi", "-i", "sine=frequency=550:duration=5"}, testH264Args(ctx, ff, 640, 360)...), "-c:a", "aac", "-shortest")},
		{"river.mp4", append([]string{"-f", "lavfi", "-i", "mandelbrot=size=640x360:rate=30,trim=duration=4"}, testH264Args(ctx, ff, 640, 360)...)},
		{"theme.wav", []string{"-f", "lavfi", "-i", "sine=frequency=220:duration=10,volume=0.6"}},
	} {
		path := filepath.Join(dir, m.name)
		args := append(append([]string{"-v", "error", "-y"}, m.args...), path)
		if b, err := jobs.CommandContext(ctx, ff, args...).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("%v: %s", err, b)
		}
		paths = append(paths, path)
	}
	return paths, nil
}
