package main

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/nodegraph"
	"github.com/xingkaixin/mygo-native-ui/ui/waveform"
)

func TestStudioPanelResize(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration = "interview.mp4", 12
	a.production.peaks = make([]waveform.Peak, 64)
	tt := settled(t, a.view, 1600, 960)
	for page := 1; page <= 4; page++ {
		a.studioPage = page
		publishTestEdit(tt)
		tt.Frame()
		center := func() ui.Rect {
			r, ok := tt.Find(locales.StudioMonitor())
			if page == 3 {
				r, ok = tt.Find("Node graph")
			}
			if !ok {
				t.Fatal("missing center pane", page)
			}
			return r
		}
		drag := func(x, y, dx, dy float32) {
			tt.Press(ui.Point{X: x, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x + dx, Y: y + dy})
			tt.Release(ui.Point{X: x + dx, Y: y + dy})
			tt.Advance(time.Second)
		}
		// Panes meet at a groove; press the centre of that divider, inside
		// MyGo's native resize handle.
		r := center()
		if page == 2 {
			// The dubbing page's monitor is its left pane, with the voice
			// settings under it; the script fills the right.
			drag(r.X+r.W+panelGap/2, r.Y+r.H/2, 48, 0)
			if center().W < r.W+40 {
				t.Fatal("left divider", page, r, center())
			}
			r = center()
			drag(r.X+r.W/2, r.Y+r.H+panelGap/2, 0, -46)
			if center().H > r.H-40 {
				t.Fatal("monitor and voice divider", page, r, center())
			}
		} else {
			drag(r.X-panelGap/2, r.Y+r.H/2, 48, 0)
			if center().X < r.X+40 {
				t.Fatal("left divider", page, r, center())
			}
			r = center()
			drag(r.X+r.W+panelGap/2, r.Y+r.H/2, -48, 0)
			if center().W > r.W-40 {
				t.Fatal("right divider", page, r, center())
			}
		}
		if page == 1 {
			r = center()
			drag(r.X+r.W/2, r.Y+r.H+panelGap/2, 0, -46)
			if center().H > r.H-40 {
				t.Fatal("bottom divider", page, r, center())
			}
		}
		r = center()
		tt.Resize(1360, 640)
		captureRedesign(t, tt, fmt.Sprintf("compact%d", page))
		tt.Resize(1600, 960)
		if center() != r {
			t.Fatal("resize lost proportions", page)
		}
		captureRedesign(t, tt, fmt.Sprintf("studio%d", page))
	}
	saved, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
	if err != nil || saved.StudioPanes != a.settings.StudioPanes {
		t.Fatal("workspace sizes did not survive save", err)
	}
}

func TestStudioTimelineZoom(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 120, 1
	tt := newViewTester(t, a.view, 1400, 880)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	ruler := func() ui.Rect {
		r, ok := tt.Find("Playhead")
		if !ok {
			t.Fatal("missing ruler")
		}
		return r
	}
	r := ruler()
	x, y := r.X+420, r.Y+5
	tt.ClickAt(ui.Point{X: x, Y: y})
	at := a.production.playhead
	span := func() int64 {
		tt.ClickAt(ui.Point{X: x + 100, Y: y})
		end := a.production.playhead
		tt.ClickAt(ui.Point{X: x, Y: y})
		return (end - a.production.playhead).Milliseconds()
	}
	initial := span()
	for _, mod := range []ui.Modifiers{ui.Cmd, ui.Alt} {
		tt.HoldModifiers(mod)
		tt.Scroll(ui.Point{X: x, Y: y + 100}, 0, -300)
		tt.HoldModifiers(0)
		if d := span(); d <= 0 || d >= initial {
			t.Fatalf("wheel did not zoom: %d -> %d, %v", initial, d, a.production.edit)
		}
		tt.ClickAt(ui.Point{X: x, Y: y})
		if d := (a.production.playhead - at).Milliseconds(); d < -1 || d > 1 {
			t.Fatalf("pointer moved by %d ms", d)
		}
		tt.Key(ui.Cmd, ui.Key0)
		if span() != initial || a.production.playhead != at {
			t.Fatal("fit did not restore view", r, ruler())
		}
	}
	tt.Key(ui.Cmd, ui.KeyEqual)
	if span() >= initial || len(a.production.undo) != 0 {
		t.Fatal("keyboard zoom failed or edited the sequence")
	}
	tt.Key(ui.Cmd, ui.KeyMinus)
	if span() != initial {
		t.Fatal("zoom out did not restore scale")
	}
	// Zooming far out must keep the ruler filling the full viewport width.
	for range 6 {
		tt.Key(ui.Cmd, ui.KeyMinus)
	}
	wantW := min(r.W, 1400-r.X)
	if zoomedOut := ruler(); zoomedOut.W < wantW-1 {
		t.Fatalf("zoomed-out ruler left blank space on the right: got %.1f, want >= %.1f", zoomedOut.W, wantW)
	}
	tt.Key(ui.Cmd, ui.Key0)
	captureRedesign(t, tt, "timeline")
}

func TestStudioPlayheadCenter(t *testing.T) {
	app := nativeForTest(t)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 3600, 1
	view := settled(t, app.view, 1400, 880)
	ruler, found := view.Find("Playhead")
	if !found {
		t.Fatal("missing ruler")
	}
	check := func(name string) {
		t.Helper()
		captureRedesign(t, view, "playhead-"+name)
		frame := view.Image()
		center := func(row int, minWidth, maxWidth int) int {
			t.Helper()
			left, right := frame.Rect.Max.X, -1
			for column := range frame.Rect.Max.X {
				pixel := frame.RGBAAt(column, row)
				if int(pixel.B)-int(pixel.R) > 110 && pixel.B > 170 {
					left, right = min(left, column), column
				}
			}
			if width := right - left + 1; width < minWidth || width > maxWidth {
				t.Fatalf("%s: unexpected playhead span %d..%d at row %d", name, left, right, row)
			}
			return (left + right + 1) / 2
		}
		block := center(int(ruler.Y+ruler.H/2), 80, 120)
		line := center(int(ruler.Y+ruler.H+8), 1, 3)
		if block < line-1 || block > line+1 {
			t.Errorf("%s: timecode at %d, playhead at %d", name, block, line)
		}
	}
	check("zero")
	row := ruler.Y + ruler.H/2
	view.Press(ui.Point{X: ruler.X + 320, Y: row}, 0)
	check("middle")
	view.MoveTo(ui.Point{X: ruler.X + 15, Y: row})
	check("near-start")
	view.MoveTo(ui.Point{X: ruler.X - 10, Y: row})
	view.Release(ui.Point{X: ruler.X - 10, Y: row})
	check("back-at-zero")
	app.production.edit.Fit(app.production.edit.Viewport*1.1, time.Hour)
	publishTestEdit(view)
	view.Frame()
	view.Press(ui.Point{X: 1394, Y: row}, 0)
	at := app.production.playhead
	view.Frame()
	view.Frame()
	check("right")
	if app.production.playhead != at {
		t.Fatalf("holding the pointer moved the playhead from %v to %v", at, app.production.playhead)
	}
	view.MoveTo(ui.Point{X: ruler.X, Y: row})
	view.Release(ui.Point{X: ruler.X, Y: row})
	check("right-to-zero")
	if app.production.playhead != 0 {
		t.Fatalf("dragging back to the origin stopped at %v", app.production.playhead)
	}
}

func TestStudioBinDragToTimeline(t *testing.T) {
	for mode, name := range []string{"large", "small", "details"} {
		t.Run(name, func(t *testing.T) {
			app := nativeForTest(t)
			app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
			app.settings.StudioBinView = mode
			view := settled(t, app.view, 1400, 880)
			studio := &app.production
			asset := studio.source(0)
			asset.video, asset.audio, asset.length = true, true, 12000
			preview := image.NewGray(image.Rect(0, 0, 16, 9))
			asset.frames = []*ui.Bitmap{ui.NewBitmap(preview)}
			for index := range preview.Pix {
				preview.Pix[index] = 255
			}
			asset.frames = append(asset.frames, ui.NewBitmap(preview))
			asset.markIn, asset.markOut = 1000, 2500
			studio.updateClipSources()
			publishTestEdit(view)
			view.Frame()
			card, found := view.Find("interview.mp4")
			ruler, visible := view.Find("Playhead")
			if !found || !visible {
				t.Fatal("missing bin or timeline")
			}
			startX, startY := card.X+24, card.Y+24
			dropX, dropY := ruler.X+240, laneMiddle(ruler, studio, laneMedia)
			before := len(studio.clips)
			view.MoveTo(ui.Point{X: card.X + card.W*0.70, Y: startY})
			if mode == 0 && view.Image().RGBAAt(int(card.X+60), int(startY)).R < 240 {
				t.Fatal("moving over the thumbnail did not preview the second frame")
			}
			view.MoveTo(ui.Point{X: startX, Y: startY})
			if mode == 0 && view.Image().RGBAAt(int(card.X+60), int(startY)).R > 15 {
				t.Fatal("moving back did not restore the first frame")
			}
			view.Press(ui.Point{X: startX, Y: startY}, 0)
			view.MoveTo(ui.Point{X: startX + 12, Y: startY})
			view.MoveTo(ui.Point{X: dropX, Y: dropY})
			captureRedesign(t, view, "bin-drag-"+name)
			if during, _ := view.Find("Playhead"); during != ruler {
				t.Fatalf("drag moved the timeline: %v -> %v", ruler, during)
			}
			view.Release(ui.Point{X: dropX, Y: dropY})
			view.Frame()
			if len(studio.clips) != before+1 {
				t.Fatalf("drag from %v to V2 (%v, %v): %d clips, want %d", card, dropX, dropY, len(studio.clips), before+1)
			}
			added := studio.clips[before]
			if added.Track != laneMedia || added.Start <= 0 || added.In != time.Second || added.Length != 1500*time.Millisecond {
				t.Fatalf("incorrect dropped subclip: %+v", added)
			}
			view.Key(ui.Cmd, ui.KeyZ)
			if len(studio.clips) != before {
				t.Fatal("one undo must remove the dropped clip")
			}
		})
	}
}

func TestStudioLinkControls(t *testing.T) {
	for _, linked := range []bool{true, false} {
		for _, lead := range []int{0, 1} {
			t.Run(fmt.Sprintf("linked=%t/lead=%d", linked, lead), func(t *testing.T) {
				app := nativeForTest(t)
				app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
				view := settled(t, app.view, 1440, 920)
				studio := &app.production
				sequence := studio.node(studio.sequence)
				click := func(label string) {
					t.Helper()
					if err := view.Click(label); err != nil {
						t.Fatal(err)
					}
				}
				click(locales.StudioLinkMode())
				if linked {
					click(locales.StudioLinkMode())
				}
				if studio.unlinkMode == linked {
					t.Fatal("link button did not switch modes")
				}
				ruler, _ := view.Find("Playhead")
				start := ruler.X + 180
				row := laneMiddle(ruler, studio, laneMedia+1+lead)
				view.Press(ui.Point{X: start, Y: row}, 0)
				for _, offset := range []float32{32, 68, 97} {
					view.MoveTo(ui.Point{X: start + offset, Y: row})
					if studio.clips[lead].Start <= 0 || (studio.clips[lead].Start == studio.clips[1-lead].Start) != linked {
						t.Errorf("during move: video %v, audio %v", studio.clips[0].Start, studio.clips[1].Start)
					}
				}
				view.Release(ui.Point{X: start + 97, Y: row})
				view.Frame()
				moved := sequence.Clips[lead].Start
				if moved <= 0 || (sequence.Clips[1-lead].Start == moved) != linked || len(studio.undo) != 1 {
					t.Fatalf("move: video %d, audio %d, undo %d", sequence.Clips[0].Start, sequence.Clips[1].Start, len(studio.undo))
				}
				view.Key(ui.Cmd, ui.KeyZ)
				if sequence.Clips[0].Start != 0 || sequence.Clips[1].Start != 0 {
					t.Fatal("undo left a moved clip")
				}
				view.Key(ui.Cmd, ui.KeyY)
				if sequence.Clips[lead].Start != moved || (sequence.Clips[1-lead].Start == moved) != linked {
					t.Fatal("redo lost linkage")
				}
				view.ClickAt(ui.Point{X: ruler.X + 470, Y: ruler.Y + 6})
				view.ClickAt(ui.Point{X: start + 97, Y: row})
				if lead == 0 {
					click(locales.StudioSplit())
				} else {
					view.Key(0, ui.KeyS)
				}
				want := 3
				if linked {
					want = 4
				}
				if len(sequence.Clips) != want {
					t.Fatalf("split: got %d clips, want %d", len(sequence.Clips), want)
				}
				chosen, selected := studio.edit.Chosen()
				if !selected || studio.clips[chosen].Track != laneMedia+1+lead || studio.clips[chosen].In != 0 {
					t.Fatal("split switched the selected track or half")
				}
				if lead == 0 {
					view.Key(0, ui.KeyDelete)
				} else {
					view.Key(0, ui.KeyBackspace)
				}
				if len(sequence.Clips) != 2 {
					t.Fatalf("delete: got %d clips", len(sequence.Clips))
				}
				if sequence.Clips[lead].In == 0 || (sequence.Clips[1-lead].In != 0) != linked {
					t.Fatal("delete removed the wrong half")
				}
				view.Key(ui.Cmd, ui.KeyZ)
				if len(sequence.Clips) != want {
					t.Fatal("delete was not a single edit")
				}
			})
		}
	}
}

func TestStudioPackedTrackDrag(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 12, 1
	tt := settled(t, a.view, 1400, 880)
	p := &a.production
	p.clips = p.cutTo(speechSpans([]subtitle.Cue{{StartMs: 0, EndMs: 3000}, {StartMs: 5000, EndMs: 8000}}))
	p.commitSequence()
	publishTestEdit(tt)
	tt.Frame()
	r, _ := tt.Find("Playhead")
	start, row := r.X+100, laneMiddle(r, p, laneMedia+1)
	tt.Press(ui.Point{X: start, Y: row}, 0)
	tt.MoveTo(ui.Point{X: start + 250, Y: row})
	tt.Release(ui.Point{X: start + 250, Y: row})
	tt.Frame()
	for index, clip := range p.node("cut").Clips {
		if (index < 2 && clip.Start != 3000) || (index >= 2 && clip.Start != 0) {
			t.Fatalf("linked pair did not exchange places: index %d at %d", index, clip.Start)
		}
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if err := tt.Click(locales.StudioLinkMode()); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		x, y := r.X+100, laneMiddle(r, p, laneMedia+1+i)
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.MoveTo(ui.Point{X: x + 250, Y: y})
		tt.Release(ui.Point{X: x + 250, Y: y})
		tt.Frame()
		cl := p.node("cut").Clips
		if cl[i].Start != 3000 || cl[i+2].Start != 0 || cl[i+2].In != 5000 {
			t.Fatalf("packed track silently reverted: %+v", cl)
		}
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if p.clips[0].Start != 3*time.Second || p.clips[1].Start != 0 {
		t.Fatal("one drag must be one independent undo")
	}
}

func TestStudioMediaDrag(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 12, 1
	tt := settled(t, a.view, 1400, 880)
	p := &a.production
	m := p.source(0)
	m.video, m.audio, m.length = true, true, 12000
	m.wave = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 256, 64)))
	m.frames = []*ui.Bitmap{m.wave}
	p.updateClipSources()
	publishTestEdit(tt)
	tt.Frame()
	r, _ := tt.Find("Playhead")
	lane := p.edit.LaneHeight
	for i, dy := range []float32{-lane, lane} {
		x, y := r.X+150, laneMiddle(r, p, laneMedia+1+i)
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.MoveTo(ui.Point{X: x + 40, Y: y + dy/2})
		tt.MoveTo(ui.Point{X: x + 90, Y: y + dy})
		tt.Release(ui.Point{X: x + 90, Y: y + dy})
		tt.Frame()
		cl := p.node("cut").Clips[i]
		if cl.Start <= 0 || cl.Track != i*3 {
			t.Errorf("media drag %d not committed: %+v", i, cl)
		}
	}
}

// The node canvas selects as React Flow and ComfyUI do: a box dragged over
// empty canvas chooses every node it touches, dragging one chosen node
// moves them all, and the hand tool pans without choosing.
func TestNodeCanvasBoxSelectionMovesTogether(t *testing.T) {
	inLocale(t, "en", func() {
		a := nativeForTest(t)
		a.studioPage = 3
		tt := newViewTester(t, a.view, 1600, 960)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		p := &a.production
		drag := func(x, y, dx, dy float32) {
			tt.Press(ui.Point{X: x, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x + dx/2, Y: y + dy/2})
			tt.MoveTo(ui.Point{X: x + dx, Y: y + dy})
			tt.Release(ui.Point{X: x + dx, Y: y + dy})
			tt.Frame()
		}
		cards := map[string]ui.Rect{}
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleGroup && (node.Name == "Media" || node.Name == "Timeline") {
				cards[node.Name] = node.Bounds
			}
		}
		media, cut := cards["Media"], cards["Timeline"]
		if media.W == 0 || cut.W == 0 {
			t.Fatal("missing canvas nodes", cards)
		}
		// From empty canvas above and left of both, to below the second.
		x0, y0 := min(media.X, cut.X)-20, min(media.Y, cut.Y)-20
		drag(x0, y0, max(media.X+media.W, cut.X+cut.W)-x0-10, max(media.Y, cut.Y)+20-y0)
		if got := p.canvas.Selected(); len(got) != 2 {
			t.Fatalf("box chose %v, want the two nodes it touches", got)
		}
		before, other := *p.node("video").Position, *p.node("cut").Position
		drag(media.X+media.W/2, media.Y+12, 30, 40)
		after, moved := *p.node("video").Position, *p.node("cut").Position
		near := func(a, b float32) bool { return a-b < .01 && b-a < .01 }
		if after == before || !near(moved.X-other.X, after.X-before.X) || !near(moved.Y-other.Y, after.Y-before.Y) {
			t.Fatal("chosen nodes did not move together", before, after, other, moved)
		}
		p.canvas.Tool = nodegraph.Pan
		p.canvas.Select(-1)
		zoom := p.canvas.Zoom()
		drag(x0, y0, 60, 30)
		if len(p.canvas.Selected()) != 0 || p.canvas.Zoom() != zoom || *p.node("video").Position != after {
			t.Fatal("the hand tool chose nodes or moved them", p.canvas.Selected())
		}
		captureRedesign(t, tt, "node-canvas-selection")
	})
}

func TestStudioEditingGestures(t *testing.T) {
	inLocale(t, "en", func() {
		a := nativeForTest(t)
		a.mediaPath, a.duration, a.studioPage = "interview.mp4", 12, 1
		tt := newViewTester(t, a.view, 1400, 880)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		p := &a.production
		rough := p.cutTo(speechSpans([]subtitle.Cue{{StartMs: 1000, EndMs: 3000}, {StartMs: 2000, EndMs: 4000}, {StartMs: 6000, EndMs: 9000}}))
		if len(rough) != 4 || rough[2].Start.Milliseconds() != 3000 || rough[3].In.Milliseconds() != 6000 {
			t.Fatalf("cut lost A/V sync: %+v", rough)
		}
		find := func(text string) ui.Rect {
			r, ok := tt.Find(text)
			if !ok {
				t.Fatalf("missing %s: %v", text, tt.Texts())
			}
			return r
		}
		drag := func(x, y, dx, dy float32) {
			tt.Press(ui.Point{X: x, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x + dx/2, Y: y + dy/2})
			tt.MoveTo(ui.Point{X: x + dx, Y: y + dy})
			tt.Release(ui.Point{X: x + dx, Y: y + dy})
			tt.Frame()
		}
		r := find("Playhead")
		tt.ClickAt(ui.Point{X: r.X + 320, Y: r.Y + 5})
		tt.ClickAt(ui.Point{X: r.X + 140, Y: laneMiddle(r, p, laneMedia+1)})
		if err := tt.Click(locales.StudioSplit()); err != nil {
			t.Fatal(err)
		}
		n := p.node("cut")
		if len(n.Clips) != 4 || n.Clips[1].In == 0 || n.Clips[1].In != n.Clips[0].Length {
			t.Fatalf("split lost source offsets: %+v", n.Clips)
		}
		drag(r.X+150, laneMiddle(r, p, laneMedia+1), 0, -p.edit.LaneHeight)
		if n.Clips[0].Track != 0 {
			t.Fatalf("cross-track move: %+v", n.Clips)
		}
		drag(r.X+4, laneMiddle(r, p, laneMedia), 55, 0)
		if n.Clips[0].In <= 0 {
			t.Fatal("trim did not advance in point")
		}
		tt.Key(ui.Cmd, ui.KeyZ)
		if n.Clips[0].In != 0 || n.Clips[0].Track != 0 {
			t.Fatal("undo did not restore the whole drag")
		}
		a.studioPage = 3
		publishTestEdit(tt)
		tt.Frame()
		r = find("Node graph")
		pos := *p.node("cut").Position
		drag(r.X+16, r.Y+25, 40, 52)
		if *p.node("cut").Position != pos {
			t.Fatal("pan changed project coordinates")
		}
		// The library also contains "Timeline"; only the canvas node is a group.
		r = ui.Rect{}
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleGroup && node.Name == "Timeline" {
				r = node.Bounds
				break
			}
		}
		if r.W == 0 {
			t.Fatal("missing timeline node on canvas")
		}
		drag(r.X+30, r.Y+12, 42, 18)
		if *p.node("cut").Position == pos {
			t.Fatal("node did not move")
		}
		r = find("Output Video")
		to := find("Input Video 2")
		drag(r.X+r.W/2, r.Y+r.H/2, to.X-r.X, to.Y-r.Y)
		if len(p.node("cut").Inputs) != 2 {
			t.Fatal("wire was not persisted", p.node("cut").Inputs, r, to)
		}
		to = find("Input Video 1")
		drag(to.X+to.W/2, to.Y+to.H/2, -20, -60)
		inputs := p.node("cut").Inputs
		if len(inputs) != 2 || inputs[0] != "" || inputs[1] != "video" {
			t.Fatalf("disconnect shifted sockets: %v", inputs)
		}
	})
}

func TestStudioRippleAndJoin(t *testing.T) {
	a := nativeForTest(t)
	a.studioPage, a.mediaPath, a.duration = 1, "interview.mp4", 6
	a.initProduction()
	p := &a.production
	n := p.node("cut")
	n.Clips = []sequenceClip{
		{Track: 1, Length: 2000}, {Track: 1, Start: 2000, In: 2000, Length: 2000},
		{Track: 1, Start: 4000, In: 4000, Length: 2000}, {Track: 2, Length: 6000},
		{Track: 0, Start: 3500, Length: 1000},
	}
	n.Titles = []sequenceTitle{{Text: "Interview", Start: 1500, Length: 3500}}
	tt := settled(t, a.view, 1360, 820)
	p.edit.Select(1)
	publishTestEdit(tt)
	tt.Frame()
	captureRedesign(t, tt, "edit-inspector")
	tt.Key(ui.Shift, ui.KeyDelete)
	if len(n.Clips) != 5 || n.Clips[1].Start != 2000 || n.Clips[1].In != 4000 || n.Clips[2].Length != 2000 ||
		n.Clips[3].In != 4000 || n.Clips[3].Start != 2000 || n.Clips[4].In != 500 || n.Clips[4].Length != 500 ||
		n.Titles[0].Length != 1500 || p.end() != 4*time.Second || p.joinTarget(0) != -1 {
		t.Fatalf("ripple lost sync: %+v %+v", n.Clips, n.Titles)
	}
	if err := validateSequence(n.Clips, "M"); err != nil {
		t.Fatal(err)
	}
	lines := projectedLines([]subtitle.Cue{{StartMs: 2500, EndMs: 3000}, {StartMs: 4500, EndMs: 5000}}, sequenceSpans(n.Clips))
	if len(lines) != 1 || lines[0].StartMs != 2500 || lines[0].Position != 2 {
		t.Fatal(lines)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if p.end() != 6*time.Second || n.Titles[0].Length != 3500 {
		t.Fatal("undo lost edit")
	}
	tt.Key(ui.Cmd, ui.KeyY)
	if p.end() != 4*time.Second {
		t.Fatal("redo lost edit")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	p.edit.Select(0)
	publishTestEdit(tt)
	tt.Frame()
	if err := tt.Click(locales.StudioJoin()); err != nil || n.Clips[0].Length != 4000 {
		t.Fatal("join", err, n.Clips)
	}
	p.playhead = time.Second
	tt.Key(0, ui.KeyQ)
	if n.Clips[0].In != 1000 || p.end() != 5*time.Second {
		t.Fatal("trim start", n.Clips)
	}
	p.edit.Select(0)
	p.playhead = time.Second
	tt.Key(0, ui.KeyW)
	if n.Clips[0].Length != 1000 || p.end() != 3*time.Second {
		t.Fatal("trim end", n.Clips)
	}
}

func TestStudioSequenceProjection(t *testing.T) {
	// Two adjacent cuts from the same shot, an overlay, then an earlier shot.
	clips := []sequenceClip{
		{Track: 1, Start: 3000, In: 1000, Length: 500},
		{Track: 0, Start: 800, Length: 1200},
		{Track: 1, Start: 500, In: 4000, Length: 500},
		{Track: 1, Start: 1000, In: 4500, Length: 500},
	}
	cues := []subtitle.Cue{{StartMs: 1000, EndMs: 1800, Text: "First"}, {StartMs: 2000, EndMs: 2500, Text: "Deleted"}, {StartMs: 4000, EndMs: 5000, Text: "Last"}}
	got := projectedLines(cues, sequenceSpans(clips))
	if len(got) != 2 || got[0].Text != "Last" || got[0].StartMs != 500 || got[0].EndMs != 1500 || got[1].Text != "First" || got[1].StartMs != 3000 || got[1].EndMs != 3500 {
		t.Fatalf("projection lost source order, split continuity or gaps: %+v", got)
	}
	voice := flowNode{Voice: "Default", Speakers: map[string]string{"3": "host", "1": "host"}, Roles: map[string]string{"host": "Host"}, Voices: map[string]string{"3": "Override"}}
	if got[0].Position != 3 || got[1].Position != 1 || voice.lineVoice("3") != "Override" || voice.lineVoice("1") != "Host" || voice.lineVoice("2") != "Default" {
		t.Fatal("source speaker and line overrides lost after cut", got)
	}
}

func TestEditedSubtitleTiming(t *testing.T) {
	clips := []sequenceClip{
		{Track: 1, Length: 1000, Speed: 2},
		{Track: 1, Start: 1000, Length: 2000, Reverse: true},
		{Track: 1, Start: 3000, In: 1500, Length: 3000, Freeze: true},
		{Track: 1, Start: 6000, Length: 1000, Disabled: true},
		{Track: 1, Start: 7000, Length: 2000, SpeedCurve: "ease-in"},
	}
	lines := []subtitle.Cue{{StartMs: 0, EndMs: 1000}, {StartMs: 1000, EndMs: 2000}}
	got := captionCues(lines, clips, 0)
	want := [][3]int64{{0, 500, 1}, {500, 1000, 2}, {1000, 2000, 2}, {2000, 3000, 1}, {3000, 6000, 2}, {7000, 8250, 1}, {8250, 9000, 2}}
	if len(got) != len(want) {
		t.Fatalf("projected %d lines, expected %d", len(got), len(want))
	}
	for index, line := range got {
		if [3]int64{line.StartMs, line.EndMs, int64(line.Position)} != want[index] {
			t.Fatalf("line %d: %+v, expected %v", index, line, want[index])
		}
	}
}

func TestStudioSequence(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires media tools")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "original.mp4")
	ctx := context.Background()
	if b, err := testFFmpegH264(ctx, ff, 320, 180, []string{"-v", "error", "-f", "lavfi", "-i", "color=red:s=320x180:d=2", "-f", "lavfi", "-i", "sine=duration=2"}, []string{"-c:a", "aac", src}).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	s := mcpServer{tools: toolset{ffmpeg: ff, dataRoot: dir}}
	n := flowNode{ID: "seq", Kind: "sequence", Inputs: []string{"src"}, Clips: []sequenceClip{
		{Track: 1, Start: 500, Length: 1000, In: 400},
		{Track: 0, Start: 1000, Length: 1000},
		{Track: 2, Start: 300, Length: 1800},
	}}
	in := workflowInput{Nodes: []flowNode{{ID: "src", Kind: "media", Path: src}, n}, Targets: []string{"seq"}, OutputDir: dir, Execute: true}
	_, out, err := s.runWorkflow(ctx, nil, in)
	if err != nil {
		t.Fatal(err)
	}
	info, err := media.Probe(ctx, s.probePath(), out.Files["seq"])
	if err != nil || len(info.Streams) != 2 || info.DurationMs() < 2090 || info.DurationMs() > 2160 {
		t.Fatal(info, err)
	}
	for _, x := range []struct {
		at  string
		red bool
	}{{"0.2", false}, {"0.7", true}, {"1.7", true}} {
		b, e := jobs.CommandContext(ctx, ff, "-v", "error", "-ss", x.at, "-i", out.Files["seq"], "-frames:v", "1", "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
		if e != nil || len(b) != 3 || (b[0] > 180) != x.red {
			t.Fatal(x, b, e)
		}
	}
	s.tools.worker.Scratch = dir
	s.tools.worker.Executable = os.Getenv("ONESUB_SUBTITLE_WORKER")
	sub := filepath.Join(dir, "input.srt")
	if err := os.WriteFile(sub, []byte("1\n00:00:00,400 --> 00:00:01,400\nHello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	in.Nodes = append(in.Nodes, flowNode{ID: "lines", Kind: "subtitles", Path: sub}, flowNode{ID: "voice", Kind: "dub", Inputs: []string{"lines", "seq"}})
	in.Targets = []string{"voice"}
	_, out, err = s.runWorkflow(ctx, nil, in)
	if err != nil || out.Files["seq"] != "" {
		t.Fatal("voice-only output should not encode the timeline", out, err)
	}
	info, err = media.Probe(ctx, s.probePath(), out.Files["voice"])
	if err != nil || info.DurationMs() != 1500 {
		t.Fatal("dub did not preserve the leading gap", info, err)
	}
	n.Clips[0].Track = 0
	if _, err := in.plan(); err == nil {
		t.Fatal("accepted overlapping clips")
	}
}

// The timeline's format, look, titles and captions reach the file: a 9:16
// frame at 24 fps, a red source turned grey, and the overlay script burned
// by FFmpeg's ass filter from a scratch path with a drive colon.
func TestStudioSequenceFormat(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" || os.Getenv("ONESUB_SUBTITLE_WORKER") == "" {
		t.Skip("requires media tools")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "original.mp4")
	ctx := context.Background()
	if b, err := testFFmpegH264(ctx, ff, 320, 180, []string{"-v", "error", "-f", "lavfi", "-i", "color=red:s=320x180:d=2", "-f", "lavfi", "-i", "sine=duration=2"}, []string{"-c:a", "aac", src}).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	sub := filepath.Join(dir, "captions.srt")
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:01,800\nHello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s := mcpServer{tools: toolset{ffmpeg: ff, dataRoot: dir}}
	s.tools.worker.Scratch = dir
	s.tools.worker.Executable = os.Getenv("ONESUB_SUBTITLE_WORKER")
	n := flowNode{ID: "seq", Kind: "sequence", Inputs: []string{"src"}, Aspect: "9:16", FPS: 24, Look: "mono",
		Clips:    []sequenceClip{{Track: 1, Length: 2000}, {Track: 2, Length: 2000}},
		Titles:   []sequenceTitle{{Text: "Opening", Preset: "headline", Start: 0, Length: 1500}},
		Captions: &sequenceCaptions{Path: sub}}
	in := workflowInput{Nodes: []flowNode{{ID: "src", Kind: "media", Path: src}, n}, Targets: []string{"seq"}, OutputDir: dir, Execute: true}
	_, out, err := s.runWorkflow(ctx, nil, in)
	if err != nil {
		t.Fatal(err)
	}
	info, err := media.Probe(ctx, s.probePath(), out.Files["seq"])
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range info.Streams {
		if st.CodecType == "video" && (st.Width != 1080 || st.Height != 1920) {
			t.Fatalf("frame %dx%d, want 1080x1920", st.Width, st.Height)
		}
	}
	b, err := jobs.CommandContext(ctx, ff, "-v", "error", "-ss", "1.0", "-i", out.Files["seq"], "-frames:v", "1", "-vf", "crop=8:8:536:956,scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(b) != 3 || b[0] < 40 || absDiff(b[0], b[1]) > 12 || absDiff(b[0], b[2]) > 12 {
		t.Fatalf("mono look missing at the centre: %v %v", b, err)
	}
	rate, err := jobs.CommandContext(ctx, s.probePath(), "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=r_frame_rate", "-of", "csv=p=0", out.Files["seq"]).Output()
	if err != nil || strings.TrimSpace(string(rate)) != "24/1" {
		t.Fatalf("frame rate %q %v", rate, err)
	}
	ass := timelineASS(n.Titles, []subtitle.Cue{{StartMs: 0, EndMs: 1800, Text: "Hello"}}, defaultCaptionStyle(), nil, 1080, 1920)
	if !strings.Contains(ass, "PlayResX: 162") || !strings.Contains(ass, "Title-headline,,0,0,0,,Opening") || !strings.Contains(ass, ",Caption,,0,0,0,,Hello") {
		t.Fatal(ass)
	}
}

func absDiff(a, b byte) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

// laneMiddle is the vertical middle of a timeline lane below the ruler.
func laneMiddle(ruler ui.Rect, p *productionState, lane int) float32 {
	return ruler.Y + ruler.H + p.edit.LaneHeight*float32(lane) + p.edit.LaneHeight/2
}
