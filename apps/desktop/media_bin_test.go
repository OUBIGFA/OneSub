package main

import (
	"context"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestStudioTabsFillWidthAndShareSingleBaseline(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			for _, width := range []int{900, 1440} {
				a := nativeForTest(t)
				a.mediaPath, a.duration, a.studioPage = "interview.mp4", 12, 1
				a.initProduction()
				p := &a.production
				p.recordAsset("video", "interview.mp4", media.Info{
					Format: struct {
						Duration   string            `json:"duration"`
						StartTime  string            `json:"start_time"`
						FormatName string            `json:"format_name"`
						Tags       map[string]string `json:"tags"`
					}{Duration: "12.0"},
					Streams: []media.Stream{
						{CodecType: "video", CodecName: "h264", Width: 1920, Height: 1080},
						{CodecType: "audio", CodecName: "aac", Channels: 2},
					},
				})
				tt := settled(t, a.view, width, 860)
				p.edit.Select(0)
				publishTestEdit(tt)
				tt.Frame()

				checkTabList := func(listName string, labels []string) {
					var listRect ui.Rect
					var foundList bool
					for _, node := range tt.AccessAll() {
						if node.Role == ui.RoleTabList && node.Name == listName {
							listRect, foundList = node.Bounds, true
							break
						}
					}
					if !foundList || listRect.W < 200 {
						t.Fatalf("%s/%d missing tab list %q: %v", lang, width, listName, listRect)
					}
					tabsByName := map[string]ui.Rect{}
					for _, node := range tt.AccessAll() {
						if node.Role != ui.RoleTab {
							continue
						}
						r := node.Bounds
						if r.X >= listRect.X-1 && r.X+r.W <= listRect.X+listRect.W+1 && r.Y >= listRect.Y-1 && r.Y+r.H <= listRect.Y+listRect.H+1 {
							tabsByName[node.Name] = r
						}
					}
					var first, last ui.Rect
					prevRight := float32(-1)
					for idx, label := range labels {
						r, found := tabsByName[label]
						if !found {
							t.Fatalf("%s/%d missing tab %q in %q", lang, width, label, listName)
						}
						if idx == 0 {
							first = r
						}
						last = r
						if prevRight >= 0 && r.X < prevRight-1 {
							t.Fatalf("%s/%d overlapping tab %q: prevRight=%.1f next=%.1f", lang, width, label, prevRight, r.X)
						}
						if r.Y < listRect.Y-1 || r.Y+r.H > listRect.Y+listRect.H+1 {
							t.Fatalf("%s/%d tab %q exceeds list height: tab=%v list=%v", lang, width, label, r, listRect)
						}
						prevRight = r.X + r.W
					}
					span := (last.X + last.W) - first.X
					if span < listRect.W-16 {
						t.Fatalf("%s/%d tab strip %q does not fill pane width: span=%.1f listW=%.1f", lang, width, listName, span, listRect.W)
					}
				}

				checkTabList(locales.StudioLibrary(), strings.Split(locales.StudioLibraryTabs(), "|"))
				checkTabList(locales.StudioClip(), strings.Split(locales.StudioInspectorTabs(), "|"))
			}
		})
	}
}

func TestStudioMonitorTabsCentered(t *testing.T) {
	ff, red, _ := programSources(t)
	probe := os.Getenv("ONESUB_FFPROBE")
	if probe == "" {
		t.Skip("requires media tools")
	}
	info, err := media.Probe(context.Background(), probe, red)
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			a := nativeForTest(t)
			a.ffmpeg, a.probe, a.mediaPath, a.duration, a.studioPage = ff, probe, red, 3, 1
			a.initProduction()
			a.production.recordAsset("video", red, info)
			tt := settled(t, a.view, 1440, 900)
			defer a.production.closeProgram()
			monitorRect, okM := tt.Find(locales.StudioMonitor())
			progRect, okP := tt.Find(locales.StudioProgram())
			srcRect, okS := tt.Find(locales.StudioSourceView())
			if !okM || !okP || !okS {
				t.Fatalf("%s missing monitor tabs: monitor=%v prog=%v src=%v", lang, okM, okP, okS)
			}
			tabCenter := (progRect.X + srcRect.X + srcRect.W) / 2
			monitorCenter := monitorRect.X + monitorRect.W/2
			if math.Abs(float64(tabCenter-monitorCenter)) > 2.5 {
				t.Fatalf("%s monitor tabs not centered: tabCenter=%.1f monitorCenter=%.1f (prog=%v src=%v mon=%v)",
					lang, tabCenter, monitorCenter, progRect, srcRect, monitorRect)
			}
		})
	}
}

func TestTimelineHoverSpaceSwitchesToTimelineAndPlays(t *testing.T) {
	ff, red, blue := programSources(t)
	probe := os.Getenv("ONESUB_FFPROBE")
	if probe == "" {
		t.Skip("requires media tools")
	}
	info, err := media.Probe(context.Background(), probe, red)
	if err != nil {
		t.Fatal(err)
	}
	a := nativeForTest(t)
	a.ffmpeg, a.probe, a.mediaPath, a.duration, a.studioPage = ff, probe, red, 3, 1
	a.initProduction()
	a.production.recordAsset("video", red, info)
	tt := settled(t, a.view, 1440, 900)
	defer a.production.closeProgram()
	defer a.production.closeMonitor()

	// Switch to Source monitor mode first.
	a.showSource("video", red, info)
	publishTestEdit(tt)
	tt.Frame()
	if a.production.monitorMode != 1 {
		t.Fatalf("expected source monitor mode 1, got %d", a.production.monitorMode)
	}
	// Hover over the timeline ruler / lanes area.
	ruler, ok := tt.Find("Playhead")
	if !ok {
		t.Fatal("missing timeline ruler")
	}
	tt.MoveTo(ui.Point{X: ruler.X + 120, Y: ruler.Y + 60})
	tt.Frame()
	if !a.production.timelineHovered {
		t.Fatal("expected timelineHovered to be true when pointer is over timeline")
	}
	// Pressing Space while hovering timeline switches monitor back to Timeline and starts playing.
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.production.monitorMode != 0 {
		t.Fatalf("Space on timeline did not switch monitor to Timeline view: mode=%d", a.production.monitorMode)
	}
	if a.production.program == nil || !a.production.program.Playing() {
		t.Fatal("Space on timeline did not start timeline playback")
	}
	// Pressing Space again pauses timeline playback.
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.production.program.Playing() {
		t.Fatal("second Space on timeline did not pause playback")
	}

	// Soundbox keeps its library shortcut even when the edit has a program.
	a.studioPage = soundPage
	a.sound.health.Version = "0.11.1"
	a.sound.selected.ID = "rain"
	a.soundDraft().Selected = "rain"
	a.showStudioMedia("mirli:rain", blue, info)
	publishTestEdit(tt)
	tt.Frame()
	tt.MoveTo(ui.Point{X: 80, Y: 140})
	tt.Frame()
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.production.monitorPlayer == nil || !a.production.monitorPlayer.Playing() || a.production.program.Playing() {
		t.Fatal("Space in the sound library should audition the selected take")
	}
	ruler, ok = tt.Find("Playhead")
	if !ok {
		t.Fatal("missing shared timeline in sound workspace")
	}
	tt.MoveTo(ui.Point{X: ruler.X + 120, Y: ruler.Y + 60})
	tt.Frame()
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !a.production.program.Playing() || a.production.monitorMode != 0 {
		t.Fatal("Space over the shared timeline should play the edit")
	}
}

func TestMediaBinViewsZoomRenameFilterAndPlacement(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "opening.mp4", 10, 1
	a.initProduction()
	p := &a.production
	vidInfo := func(dur string, w, h int) media.Info {
		return media.Info{
			Format: struct {
				Duration   string            `json:"duration"`
				StartTime  string            `json:"start_time"`
				FormatName string            `json:"format_name"`
				Tags       map[string]string `json:"tags"`
			}{Duration: dur},
			Streams: []media.Stream{
				{CodecType: "video", CodecName: "h264", Width: w, Height: h},
				{CodecType: "audio", CodecName: "aac", Channels: 2},
			},
		}
	}
	p.recordAsset("video", "opening.mp4", vidInfo("10.0", 1920, 1080))
	p.add("media")
	secondID := p.selected
	p.node(secondID).Path = "broll_clip.mp4"
	p.recordAsset(secondID, "broll_clip.mp4", vidInfo("4.0", 1280, 720))
	p.selectNode("cut")

	tt := settled(t, a.view, 1440, 900)

	// Switch through Large -> Small -> Details List views.
	if err := tt.Click(locales.StudioViewSmall()); err != nil {
		t.Fatal(err)
	}
	if a.settings.StudioBinView != 1 {
		t.Fatalf("expected small thumbnails mode 1, got %d", a.settings.StudioBinView)
	}
	if err := tt.Click(locales.StudioViewList()); err != nil {
		t.Fatal(err)
	}
	if a.settings.StudioBinView != 2 {
		t.Fatalf("expected details list mode 2, got %d", a.settings.StudioBinView)
	}
	if !tt.HasText("1920×1080") {
		t.Fatal("details list view did not display media resolution metadata")
	}

	// Free preview zoom updates settings.
	a.setBinZoom(0.85, time.Now())
	if math.Abs(a.binZoom()-0.85) > 1e-4 {
		t.Fatalf("bin zoom not updated: %v", a.binZoom())
	}

	// Rename asset and verify timeline clip name synchronizes and Undo restores it.
	p.assetID = "video"
	a.beginRenameAsset("video")
	p.renameDraft = "Intro Shot"
	a.commitRenameAsset()
	publishTestEdit(tt)
	tt.Frame()
	if p.assetName("video") != "Intro Shot" {
		t.Fatalf("asset rename failed: got %q", p.assetName("video"))
	}
	if len(p.clips) == 0 || p.clips[0].Name != "Intro Shot" {
		t.Fatalf("timeline clip did not reflect renamed asset: %+v", p.clips)
	}
	p.history(false)
	publishTestEdit(tt)
	tt.Frame()
	if p.assetName("video") != "opening.mp4" {
		t.Fatalf("undo did not restore original asset name: got %q", p.assetName("video"))
	}

	// Filter unused assets shows only broll_clip.mp4.
	p.binFilter = 1
	filtered := a.filterAndSortBinIDs([]string{"video", secondID})
	if len(filtered) != 1 || filtered[0] != secondID {
		t.Fatalf("unused filter failed: %v", filtered)
	}
	p.binFilter = 0

	// Mark source subclip In/Out on secondID and place onto Overlay V2.
	p.assets[secondID].markIn = 1000
	p.assets[secondID].markOut = 2500
	beforeClips := len(p.clips)
	p.place(secondID, 1, 2*time.Second)
	if len(p.clips) != beforeClips+1 {
		t.Fatalf("subclip placement failed: clips=%d", len(p.clips))
	}
	placed := p.clips[len(p.clips)-1]
	if placed.Track != laneMedia || placed.In != time.Second || placed.Length != 1500*time.Millisecond {
		t.Fatalf("subclip placed with wrong track/in/length: %+v", placed)
	}
}

func TestEditWorkspaceImportMediaWithoutStore(t *testing.T) {
	a := nativeForTest(t)
	a.studioPage = 1
	a.workflowTab, a.recognitionMode = 0, 1
	a.translationRunning = true

	tt := settled(t, a.view, 1600, 900)
	var importButtons int
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == locales.StudioImportMedia() {
			importButtons++
			if node.Disabled {
				t.Fatalf("edit workspace import button should stay enabled while only translation runs: %+v", node)
			}
		}
	}
	if importButtons < 2 {
		t.Fatalf("expected top bar and media bin import buttons on edit workspace without store, got %d", importButtons)
	}

	probe := os.Getenv("ONESUB_FFPROBE")
	if probe == "" {
		return
	}
	ff, red, _ := programSources(t)
	a.ffmpeg, a.probe = ff, probe
	uiQueue := make(chan func(), 16)
	a.uiDispatch = func(fn func()) { uiQueue <- fn }
	a.addStudioMedia([]string{red})
	select {
	case fn := <-uiQueue:
		fn()
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for addStudioMedia")
	}
	if len(a.batchItems) != 0 {
		t.Fatalf("edit workspace media import should not route into recognition queue: %+v", a.batchItems)
	}
	if a.production.assetID == "" || a.production.assets[a.production.assetID] == nil {
		t.Fatalf("expected asset to be added to edit media bin, got assetID=%q assets=%+v", a.production.assetID, a.production.assets)
	}
}
