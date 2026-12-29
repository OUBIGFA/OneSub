package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestStudioPlaybackPointerInput(t *testing.T) {
	a := withStyleCatalog(t)
	morningWalk(a)
	studioMediaFixture(t, a, "studio-cut")
	p := &a.production
	tt := settled(t, a.view, 1440, 960)
	if p.program == nil {
		t.Fatal("missing program monitor")
	}
	var surface ui.Point
	var targets []ui.Point
	for _, item := range tt.AccessAll() {
		if item.Name == locales.StudioProgram() && item.Role == ui.RoleImage {
			surface = item.Bounds.Center()
			targets = append(targets, surface)
		} else if item.Name == locales.PlayerPlay() && item.Role == ui.RoleButton {
			targets = append(targets, item.Bounds.Center())
		}
	}
	if len(targets) != 3 {
		t.Fatal("expected monitor surface and both play buttons", targets)
	}
	for _, pt := range targets {
		for i := range 4 {
			before := p.program.Playing()
			// A desktop timer may run before input, without an intervening
			// layout. Tester.Advance alone always includes a layout.
			if before {
				a.refresh()
			}
			tt.PressButton(pt, 0, 1+i%2)
			tt.Advance(65 * time.Millisecond)
			tt.Release(pt)
			if p.program.Playing() == before {
				t.Errorf("click %d at %v did not toggle playing=%t", i, pt, before)
			}
		}
	}
	tt.Key(0, ui.KeySpace)
	for _, dx := range []float32{120, 350, 90, 240} {
		r, ok := tt.Find("Playhead")
		if !ok {
			t.Fatal("missing ruler")
		}
		pt := ui.Point{X: r.X + dx, Y: r.Y + r.H/2}
		want := p.edit.TimeAt(pt.X)
		a.refresh()
		tt.Press(pt, 0)
		if (p.playhead - want).Abs() > time.Millisecond {
			t.Errorf("press at %v got %v want %v, ruler %v", pt, p.playhead, want, r)
		}
		tt.Advance(65 * time.Millisecond)
		tt.Release(pt)
		if !p.program.Playing() || (p.program.Position()-want).Abs() > 250*time.Millisecond {
			t.Errorf("seek to %v got %v playing=%v", want, p.program.Position(), p.program.Playing())
		}
	}
	p.assetID = "video"
	a.player = testNativePlayer(t)
	if err := tt.Click(locales.StudioSourceView()); err != nil || p.monitorMode != 1 || p.program.Playing() {
		t.Errorf("source tab did not pause timeline: %v, mode=%d playing=%v", err, p.monitorMode, p.program.Playing())
	}
	ruler, _ := tt.Find("Playhead")
	tt.MoveTo(ui.Point{X: ruler.X + 80, Y: ruler.Y + 5})
	tt.Key(0, ui.KeyI)
	tt.Key(0, ui.KeyO)
	n := p.node(p.sequence)
	if n.RangeIn != p.playhead.Milliseconds() || n.RangeOut != n.RangeIn {
		t.Errorf("I over timeline marked %d, want %v", n.RangeIn, p.playhead)
	}
	tt.Key(ui.Alt, ui.KeyX)
	if n.RangeIn != 0 || n.RangeOut != 0 {
		t.Fatal("Alt+X did not clear timeline range")
	}
	tt.MoveTo(surface)
	a.player.Seek(500 * time.Millisecond)
	tt.Key(0, ui.KeyI)
	a.player.Seek(time.Second)
	tt.Key(0, ui.KeyO)
	m := a.activeSourceAsset()
	if m.markIn != 500 || m.markOut != 1000 || n.RangeIn != 0 || n.RangeOut != 0 {
		t.Errorf("source range %d..%d, timeline range %d..%d", m.markIn, m.markOut, n.RangeIn, n.RangeOut)
	}
	tt.Key(ui.Alt, ui.KeyX)
	if m.markIn != 0 || m.markOut != 0 {
		t.Fatal("Alt+X did not clear source range")
	}
	a.player.Play()
	if err := tt.Click(locales.StudioProgram()); err != nil || p.monitorMode != 0 || a.player.Playing() {
		t.Errorf("timeline tab did not pause source: %v, mode=%d playing=%v", err, p.monitorMode, a.player.Playing())
	}
	tt.Press(ui.Point{X: ruler.X + 125, Y: ruler.Y + 5}, 0)
	tt.MoveTo(ui.Point{X: ruler.X + 310, Y: ruler.Y + 60})
	want := p.program.fps.at(p.program.fps.index(p.playhead))
	for deadline := time.Now().Add(3 * time.Second); p.program.Waiting() && time.Now().Before(deadline); {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if p.program.shownAt != want || !tt.HasText(stamp(p.playhead.Seconds())) || p.overlayAt != p.playhead.Milliseconds() {
		t.Errorf("drag preview at %v, want %v before release", p.program.shownAt, want)
	}
	tt.Release(ui.Point{X: -10, Y: ruler.Y + 5})
	tt.Frame()
	if !tt.HasText(stamp(0)) || p.playhead != 0 {
		t.Errorf("release outside window did not update clock at %v", p.playhead)
	}
	bar, ok := tt.Find(locales.PlayerPosition())
	if !ok {
		t.Fatal("missing monitor scrubber")
	}
	for _, fraction := range []float32{.75, .25, .5} {
		a.refresh()
		tt.ClickAt(ui.Point{X: bar.X + bar.W*fraction, Y: bar.Center().Y})
		want := time.Duration(float64(p.program.Duration()) * float64(fraction))
		if (p.program.Position()-want).Abs() > p.program.Duration()/50 || p.program.Playing() {
			t.Fatalf("scrubber at %.2f: position %v, want near %v while paused", fraction, p.program.Position(), want)
		}
	}
	start := ui.Point{X: bar.X + bar.W*.15, Y: bar.Center().Y}
	finish := ui.Point{X: bar.X + bar.W*.82, Y: bar.Center().Y}
	a.refresh()
	tt.Press(start, 0)
	tt.MoveTo(finish)
	scrubWant := time.Duration(float64(p.program.Duration()) * .82)
	if (p.playhead-scrubWant).Abs() > p.program.Duration()/50 || p.program.Playing() {
		t.Fatalf("dragged scrubber to %v, want near %v while paused", p.playhead, scrubWant)
	}
	tt.Release(ui.Point{X: -12, Y: finish.Y})
	if p.program.Playing() || p.program.Position() != 0 || p.playhead != 0 {
		t.Fatalf("outside scrubber release did not clamp to the start while paused: %v playhead=%v playing=%v", p.program.Position(), p.playhead, p.program.Playing())
	}
	tt.Key(0, ui.KeySpace)
	if !p.program.Playing() || !tt.HasText(locales.PlayerPause()) {
		t.Fatal("outside release left playback controls frozen")
	}
}

// The user's case: move a clip on the timeline, then play. The monitor
// shows the edited program at the playhead, with no render in between.
func TestStudioProgramFollowsEdits(t *testing.T) {
	ff, red, blue := programSources(t)
	probe := os.Getenv("ONESUB_FFPROBE")
	if probe == "" {
		t.Skip("requires media tools")
	}
	a := nativeForTest(t)
	a.ffmpeg, a.probe, a.mediaPath, a.duration, a.studioPage = ff, probe, red, 3, 1
	a.initProduction()
	p := &a.production
	info := func(path string) media.Info {
		v, err := media.Probe(context.Background(), probe, path)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	p.assets["video"] = nil
	p.recordAsset("video", red, info(red))
	targets := p.graph.Targets
	p.add("media")
	p.graph.Targets = targets
	blueID := p.selected
	p.node(blueID).Path = blue
	p.recordAsset(blueID, blue, info(blue))
	p.selectNode("cut")
	tt := settled(t, a.view, 1600, 960)
	defer p.closeProgram()
	if p.program == nil || len(p.program.clips) != 2 {
		t.Fatal("edit page has no program monitor", p.program)
	}
	if _, ok := tt.Find(locales.StudioProgram()); !ok {
		t.Fatal("monitor does not offer the program")
	}
	pixel := func(at time.Duration) (r, b uint8) {
		a.seekProgram(at)
		publishTestEdit(tt)
		for range 400 {
			tt.Advance(10 * time.Millisecond)
			tt.Frame()
			if !p.program.Waiting() && p.program.shownAt == p.program.fps.at(p.program.fps.index(at)) {
				c := p.program.current.RGBAAt(p.program.w/2, p.program.h/2)
				return c.R, c.B
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("no frame at", at)
		return
	}
	if r, _ := pixel(500 * time.Millisecond); r < 180 {
		t.Fatal("program does not show the original clip")
	}
	p.place(blueID, 0, p.end())
	publishTestEdit(tt)
	tt.Frame()
	if len(p.program.clips) != 4 {
		t.Fatal("placing a source did not reach the program", p.program.clips)
	}
	// Move the blue shot to the start and the red one after it, as a drag
	// on the timeline commits.
	for i := range p.clips {
		if p.clips[i].Input == 0 {
			p.clips[i].Start = 3 * time.Second
		} else {
			p.clips[i].Start = 0
		}
	}
	p.commitSequence()
	publishTestEdit(tt)
	tt.Frame()
	if _, b := pixel(500 * time.Millisecond); b < 180 {
		t.Fatal("moved clip not shown at its new time")
	}
	if r, _ := pixel(3500 * time.Millisecond); r < 180 {
		t.Fatal("the original clip did not move after the new one")
	}
	captureRedesign(t, tt, "program-edit")
	a.seekProgram(0)
	tt.Key(0, ui.KeySpace)
	if !p.program.Playing() {
		t.Fatal("Space does not play the program")
	}
	// The picture follows the sound clock across the cut at 3 s.
	for range 400 {
		time.Sleep(10 * time.Millisecond)
		tt.Advance(10 * time.Millisecond)
		tt.Frame()
		if p.program.Position() > 3300*time.Millisecond {
			break
		}
	}
	if pos := p.program.Position(); pos < 3300*time.Millisecond || p.program.shownAt < 3*time.Second || p.playhead < 3*time.Second {
		t.Fatal("playback did not advance the picture and playhead", pos, p.program.shownAt, p.playhead)
	}
	tt.Key(0, ui.KeySpace)
	if p.program.Playing() {
		t.Fatal("Space does not pause the program")
	}
	// A button the pointer pressed keeps the focus. Space still plays and
	// pauses, as in an editor, rather than pressing that button again.
	p.node(p.sequence).FPS = 60
	a.seekProgram(2 * time.Second)
	publishTestEdit(tt)
	tt.Frame()
	if err := tt.Click(locales.StudioNextFrame()); err != nil {
		t.Fatal(err)
	}
	stepped := p.program.Position()
	if stepped < 2016*time.Millisecond || stepped > 2017*time.Millisecond {
		t.Fatal("frame step ignored the project's 60 fps", stepped)
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !p.program.Playing() {
		t.Fatal("Space went to the focused button, not to playback", stepped, p.program.Position())
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if p.program.Playing() {
		t.Fatal("Space does not pause the program from a focused button")
	}
	a.studioPage = 4
	publishTestEdit(tt)
	tt.Frame()
	captureRedesign(t, tt, "program-deliver")
	a.studioPage = 3
	publishTestEdit(tt)
	tt.Frame()
	captureRedesign(t, tt, "program-nodes")
	a.studioPage = 2
	publishTestEdit(tt)
	tt.Frame()
	captureRedesign(t, tt, "program-dub")
}

// Split viewers share the monitor at a remembered, draggable ratio, and each
// brings itself to the other's frame: the source to the clip under the
// playhead, and the playhead to where the timeline shows the source frame.
func TestStudioSplitMonitorSyncsAndResizes(t *testing.T) {
	ff, red, blue := programSources(t)
	probe := os.Getenv("ONESUB_FFPROBE")
	if probe == "" {
		t.Skip("requires media tools")
	}
	a := nativeForTest(t)
	a.ffmpeg, a.probe, a.mediaPath, a.duration, a.studioPage = ff, probe, red, 3, 1
	a.initProduction()
	p := &a.production
	info := func(path string) media.Info {
		v, err := media.Probe(context.Background(), probe, path)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	p.assets["video"] = nil
	p.recordAsset("video", red, info(red))
	targets := p.graph.Targets
	p.add("media")
	p.graph.Targets = targets
	blueID := p.selected
	p.node(blueID).Path = blue
	p.recordAsset(blueID, blue, info(blue))
	p.selectNode("cut")
	tt := settled(t, a.view, 1600, 960)
	defer p.closeProgram()
	defer p.closeMonitor()
	p.place(blueID, 0, 3*time.Second)
	p.splitMonitor = true
	publishTestEdit(tt)
	tt.Frame()
	a.seekProgram(3500 * time.Millisecond)
	publishTestEdit(tt)
	tt.Frame()
	if err := tt.Click(locales.StudioSyncSource()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.monitorPlayer == nil || !samePath(p.monitorPath, blue) || p.assetID != blueID {
		t.Fatal("the source viewer did not open the clip under the playhead", p.monitorPath)
	}
	for range 300 {
		if p.monitorPlayer.Ready() && (p.monitorPlayer.Position()-500*time.Millisecond).Abs() < 60*time.Millisecond {
			break
		}
		time.Sleep(10 * time.Millisecond)
		tt.Advance(10 * time.Millisecond)
		tt.Frame()
	}
	if at := p.monitorPlayer.Position(); (at - 500*time.Millisecond).Abs() >= 60*time.Millisecond {
		t.Fatal("the source viewer is not at the playhead's frame", at)
	}
	// Seeking either viewer should direct subsequent shortcuts there.
	publishTestEdit(tt)
	tt.Frame()
	var bars []ui.Rect
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleSlider && node.Name == locales.PlayerPosition() {
			bars = append(bars, node.Bounds)
		}
	}
	if len(bars) != 2 {
		t.Fatalf("split transport bars: %+v", bars)
	}
	if bars[0].X > bars[1].X {
		bars[0], bars[1] = bars[1], bars[0]
	}
	tt.ClickAt(bars[0].Center())
	tt.Frame()
	if at := p.monitorPlayer.Position(); (at - 1500*time.Millisecond).Abs() > 60*time.Millisecond {
		t.Fatalf("source slider seek: got %v of %v, sliders %+v", at, p.monitorPlayer.Duration(), bars)
	}
	tt.Key(0, ui.KeyI)
	if p.monitorMode != 1 || p.assets[blueID].markIn < 1200 || p.node(p.sequence).RangeIn != 0 {
		t.Errorf("source seek marked wrong viewer: mode=%d, source=%d, timeline=%d", p.monitorMode, p.assets[blueID].markIn, p.node(p.sequence).RangeIn)
	}
	tt.Key(ui.Alt, ui.KeyX)
	tt.ClickAt(bars[1].Center())
	tt.Frame()
	tt.Key(0, ui.KeyO)
	if p.monitorMode != 0 || p.node(p.sequence).RangeOut < 2500 || p.assets[blueID].markOut != 0 {
		t.Errorf("program seek marked wrong viewer: mode=%d, source=%d, timeline=%d", p.monitorMode, p.assets[blueID].markOut, p.node(p.sequence).RangeOut)
	}
	tt.Key(ui.Alt, ui.KeyX)
	p.monitorPlayer.Seek(500 * time.Millisecond)
	a.seekProgram(0)
	publishTestEdit(tt)
	tt.Frame()
	if err := tt.Click(locales.StudioSyncTimeline()); err != nil {
		t.Fatal(err)
	}
	if (p.playhead - 3500*time.Millisecond).Abs() >= 60*time.Millisecond {
		t.Fatal("the playhead did not move to the source frame", p.playhead)
	}
	// The source viewer's caption ends 6 DIPs after its sync button, at the
	// line between the viewers.
	button, _ := tt.Find(locales.StudioSyncSource())
	divider := button.X + button.W + 6.5
	y := button.Y + 200
	tt.Press(ui.Point{X: divider, Y: y}, 0)
	tt.MoveTo(ui.Point{X: divider - 60, Y: y})
	tt.MoveTo(ui.Point{X: divider - 120, Y: y})
	tt.Release(ui.Point{X: divider - 120, Y: y})
	tt.Frame()
	if s := a.settings.MonitorSplit; s <= 0.3 || s >= 0.5 {
		t.Fatal("dragging the divider did not keep a narrower source viewer", s)
	}
}

func TestPreviewFrame(t *testing.T) {
	for _, x := range []struct {
		preview      string
		w, h, ww, wh int
	}{
		{previewAuto, 3840, 2160, 1920, 1080},
		{previewAuto, 1280, 720, 1280, 720},
		{previewAuto, 2160, 3840, 1080, 1920},
		{previewFull, 3840, 2160, 3840, 2160},
		{previewHalf, 1920, 1080, 960, 540},
		{previewQuarter, 1920, 1080, 480, 270},
	} {
		if w, h := previewFrame(x.preview, x.w, x.h); w != x.ww || h != x.wh {
			t.Errorf("%q %dx%d: %dx%d", x.preview, x.w, x.h, w, h)
		}
	}
}
