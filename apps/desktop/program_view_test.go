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
