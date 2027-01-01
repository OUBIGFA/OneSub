package main

import (
	"bytes"
	"fmt"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestWorkspaceTabsAndWindowTitle(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			a := draftApp(t)
			labels := []string{locales.StudioTranslate(), locales.StudioCut(), locales.StudioSound(), locales.StudioVoice(), locales.StudioNodes(), locales.StudioDeliver()}
			tt := newViewTester(t, a.view, 1360, 820)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			a.snapshot.Manifest.MediaPath, a.snapshot.Manifest.SubtitlePath = "", ""
			publishTestEdit(tt)
			tt.Frame()
			if tt.HasText("OneSub") {
				t.Fatal("application name in an empty title slot")
			}
			filename := strings.Repeat("Interview-访谈-", 20) + ".srt"
			a.snapshot.Manifest.SubtitlePath = filename
			for _, width := range []int{900, 1360, 1700, 1920} {
				tt.Resize(float32(width), 820)
				tt.SetDark(width == 1700)
				for page, name := range labels {
					a.status = strings.Repeat("Rendering ", page*8)
					if page > 0 {
						a.lastOutput = "film.mp4"
					}
					tt.Frame()
					bar, ok := tt.Find(locales.StudioWorkspace())
					footer, _ := tt.Find(locales.A11yStatusBar())
					if !ok || bar.Y < footer.Y || bar.Y+bar.H > footer.Y+footer.H+1 || bar.X*2+bar.W < float32(width)-1 || bar.X*2+bar.W > float32(width)+1 {
						t.Fatalf("workspace switcher is not centered in the footer: width=%d bar=%v footer=%v", width, bar, footer)
					}
					title, found := tt.Find(filename)
					clear, _ := tt.Find(locales.ActionClearWorkbench())
					right, _ := tt.Find(locales.CommandPaletteTitle())
					if a.studioPage == 0 {
						right, _ = tt.Find(locales.MenuExportSubtitles())
					}
					for _, node := range tt.AccessAll() {
						r := node.Bounds
						if r.Y >= 0 && r.Y < toolbarSize && node.Role == ui.RoleButton && r.X+r.W > float32(width)-3 {
							t.Fatalf("%s width=%d page=%d: %q outside toolbar %v", lang, width, a.studioPage, node.Name, r)
						}
					}
					if !found || title.W < 32 || title.X*2+title.W < float32(width)-1 || title.X*2+title.W > float32(width)+1 || clear.X+clear.W > title.X || title.X+title.W > right.X {
						t.Fatalf("%s width=%d page=%d: title %v between %v and %v", lang, width, a.studioPage, title, clear, right)
					}
					var tabs []ui.Rect
					for _, node := range tt.AccessAll() {
						if node.Role == ui.RoleRadio && node.Bounds.Y >= bar.Y && node.Bounds.Y < bar.Y+bar.H {
							if !tt.HasText(node.Name) || node.Bounds.X < bar.X || node.Bounds.X+node.Bounds.W > bar.X+bar.W {
								t.Fatalf("missing or clipped workspace label %q: %v", node.Name, node.Bounds)
							}
							tabs = append(tabs, node.Bounds)
						}
					}
					if len(tabs) != len(labels) || tabs[2].H < 26 || tabs[2].H >= 32 {
						t.Fatalf("expected six workspace segments: %v", tabs)
					}
					if width == 1360 || width == 1700 && a.studioPage <= 1 {
						captureRedesign(t, tt, fmt.Sprintf("bar-%s-%d-%d", lang, width, a.studioPage))
					}
					r := tabs[page]
					tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					if a.studioPage != [...]int{0, 1, 5, 2, 3, 4}[page] {
						t.Fatalf("clicking %s selected page %d", name, a.studioPage)
					}
				}
			}
		})
	}
}

// layoutFeedback matches view code that sizes or places elements from
// what an earlier frame measured, then asks for another frame to apply it.
// That layout is wrong for the first frame of every page and jumps on the
// next. Layout comes from MyGo's native grid, flex and wrap, or from
// values known in the frame, such as c.Size().
var layoutFeedback = regexp.MustCompile(`\.(Layout)?Bounds\(\)|c\.After\(0\)`)

// layoutFeedbackAllowed are the matches that do not lay out a view: image
// resampling and recolouring, a cached contact sheet's size, and the repeat
// of a held time step.
var layoutFeedbackAllowed = map[string]int{"branding.go": 2, "timecode.go": 1, "player_view.go": 1, "edit_render.go": 1, "sequence_view.go": 1, "cover.go": 1}

func TestViewsDoNotLayOutFromEarlierFrames(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(layoutFeedback.FindAll(data, -1)); n > layoutFeedbackAllowed[file] {
			t.Errorf("%s lays out from an earlier frame (%d uses of Bounds or After(0)); use native layout", file, n)
		}
	}
}

// This is an offscreen component test: no native window or desktop is opened.
func TestSpeakerDialogKeepsFirstFrameAndGeometry(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := storeApp(t, subtitle.Cue{ID: "one", Text: "source", StartMs: 0, EndMs: 2000})
			a.openSpeakers()
			tt := newViewTester(t, func() { applyStudioTheme(); a.speakersView() }, 1000, 900)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			labels := []string{locales.SpeakerName(), locales.SpeakerApply(), locales.ActionClose()}
			positions := map[string]ui.Rect{}
			for _, label := range labels {
				box, ok := tt.Find(label)
				if !ok || box.X < 0 || box.Y < 0 || box.X+box.W > 1000 || box.Y+box.H > 900 {
					t.Fatal("missing or clipped speaker control", label, box)
				}
				positions[label] = box
			}
			firstFrameSettled(t, tt, "speakers-ready", func() { a.speakers.candidate = &subtitle.SpeakerState{Names: map[string]string{"a": "A"}} })
			for _, label := range labels {
				box, _ := tt.Find(label)
				if box != positions[label] {
					t.Fatal("speaker dialog moved", label, positions[label], box)
				}
			}
		})
	}
}

// A deliberately deferred width change proves that FrameOnce observes the
// first frame, rather than silently running the Tester's normal settling loop.
func TestSingleFrameTesterDoesNotHideDeferredLayout(t *testing.T) {
	grow := false
	width := float32(100)
	tt := newViewTester(t, func() {

		ui.Button("Probe").Label("First-frame probe").Style(s.Width(width))
		if grow && width != 200 {
			ui.AfterFrame(func() { ui.Current().Post(func() { width = 200; refreshView() }) })
		}
	}, 320, 160)
	grow = true
	publishTestEdit(tt)
	tt.Frame()
	first, _ := tt.Find("First-frame probe")
	pixels := append([]byte(nil), tt.Image().Pix...)
	if first.W != 100 || !tt.FrameRequested() {
		t.Fatal("single frame drained the deferred layout", first, tt.FrameRequested())
	}
	tt.Frame()
	settled, _ := tt.Find("First-frame probe")
	if settled.W != 200 || bytes.Equal(pixels, tt.Image().Pix) {
		t.Fatal("the regression probe did not reveal its second-frame width", first, settled)
	}
}

// firstFrameSettled renders open in one frame and reports whether more
// frames change any pixel.
func firstFrameSettled(t *testing.T, tt *ui.Tester, page string, open func()) {
	t.Helper()
	open()
	publishTestEdit(tt)
	// Each Tester.Frame advances exactly one frame on MyGo 1.0.
	tt.Frame()
	firstImage := *tt.Image()
	firstImage.Pix = append([]byte(nil), firstImage.Pix...)
	for range 4 {
		tt.Frame()
	}
	if !bytes.Equal(firstImage.Pix, tt.Image().Pix) {
		name := strings.NewReplacer("/", "-", " ", "_").Replace(t.Name() + "-" + page)
		captureRedesign(t, tt, name+"-settled")
		if dir := os.Getenv("ONESUB_UI_REVIEW_DIR"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+"-first.png"))
			if err != nil {
				t.Fatal(err)
			}
			if err = png.Encode(f, &firstImage); err != nil {
				f.Close()
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
		}
		t.Fatal("the first frame differs from the settled page:", page)
	}
}

// Every settings page and workbench tab is laid out in its first frame.
func TestPagesAreSettledInTheirFirstFrame(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		for _, width := range []int{900, 1400} {
			for _, scale := range []float32{1, 1.5, 2} {
				t.Run(fmt.Sprintf("%s/%d/%g", language, width, scale), func(t *testing.T) {
					inLocale(t, language, func() {
						a := nativeForTest(t)
						tt := newViewTester(t, a.view, float32(float32(width)*scale), float32(640*scale))
						tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
						for range 4 {
							tt.Frame()
						}
						for _, dark := range []bool{false, true} {
							tt.SetDark(dark)
							a.settingsOpen = true
							for _, tab := range []int{0, recognitionModelsTab, soundModelsTab, voiceModelsTab, 2, comfyTab, 1, 5, 3, 4, 7, 6} {
								firstFrameSettled(t, tt, fmt.Sprintf("settings-%d-dark%t", tab, dark), func() { a.settingsTab = tab })
							}
							a.settingsOpen = false
							for page := 1; page <= 4; page++ {
								firstFrameSettled(t, tt, fmt.Sprintf("studio-%d-dark%t", page, dark), func() { a.studioPage = page })
								if scale == 1 && !dark {
									captureRedesign(t, tt, fmt.Sprintf("studio-%s-%d-%d", language, width, page))
								}
							}
							a.studioPage = 0
							for _, state := range []struct {
								workflow, queue int
								mode            string
							}{{0, 0, recognitionRouted}, {0, 0, recognitionManual}, {0, 1, recognitionManual}, {1, 0, recognitionManual}, {0, 0, recognitionRouted}} {
								firstFrameSettled(t, tt, fmt.Sprintf("workflow-%v-dark%t", state, dark), func() {
									a.workflowTab, a.recognitionMode, a.settings.RecognitionMode = state.workflow, state.queue, state.mode
								})
							}
							available := a.downloadedAsr
							a.downloadedAsr = nil
							firstFrameSettled(t, tt, fmt.Sprintf("workflow-no-models-dark%t", dark), func() {
								a.workflowTab, a.recognitionMode, a.settings.RecognitionMode = 0, 0, recognitionManual
							})
							a.downloadedAsr = available
							if !tt.HasText(locales.WorkflowRecognize()) {
								t.Fatal(tt.Texts())
							}
						}
					})
				})
			}
		}
	}
}
