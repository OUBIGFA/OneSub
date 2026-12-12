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
	tt := settled(a.view, 1600, 960)
	defer p.closeProgram()
	if p.program == nil || len(p.program.clips) != 2 {
		t.Fatal("edit page has no program monitor", p.program)
	}
	if _, ok := tt.Find(locales.StudioProgram()); !ok {
		t.Fatal("monitor does not offer the program")
	}
	pixel := func(at time.Duration) (r, b uint8) {
		a.seekProgram(at)
		for range 400 {
			tt.Advance(10 * time.Millisecond)
			tt.Frame()
			if !p.program.Waiting() && p.program.shownAt == programTime(programIndex(at)) {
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
	a.studioPage = 4
	tt.Frame()
	captureRedesign(t, tt, "program-deliver")
	a.studioPage = 3
	tt.Frame()
	captureRedesign(t, tt, "program-nodes")
	a.studioPage = 2
	tt.Frame()
	captureRedesign(t, tt, "program-dub")
}
