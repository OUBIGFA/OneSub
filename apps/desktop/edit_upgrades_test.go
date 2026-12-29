package main

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestTimelineScrubAndDeselect(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 20, 1
	tt := settled(t, a.view, 1440, 900)
	p := &a.production
	r, ok := tt.Find("Playhead")
	if !ok {
		t.Fatal("missing Playhead ruler")
	}
	// Press ruler, then drag sideways AND downward outside the ruler strip.
	tt.Press(ui.Point{X: r.X + 120, Y: r.Y + 10}, 0)
	first := p.playhead
	tt.MoveTo(ui.Point{X: r.X + 320, Y: r.Y + 120})
	tt.Frame()
	scrubbed := p.playhead
	tt.Release(ui.Point{X: r.X + 320, Y: r.Y + 120})
	if scrubbed <= first+500*time.Millisecond {
		t.Fatalf("ruler drag did not scrub continuously off-strip: first=%v scrubbed=%v", first, scrubbed)
	}
	// Select a clip, then click empty track space to deselect back to project inspector.
	p.edit.Select(0)
	publishTestEdit(tt)
	tt.Frame()
	if _, chosen := p.edit.Chosen(); !chosen {
		t.Fatal("expected clip 0 selected")
	}
	// Click far right empty space on V2 lane (laneMedia).
	tt.ClickAt(ui.Point{X: min(r.X+r.W, 1440) - 40, Y: laneMiddle(r, p, laneMedia)})
	if _, chosen := p.edit.Chosen(); chosen {
		t.Fatal("clicking empty timeline area did not deselect clip")
	}
}

func TestEditWorkspaceActionsAndShortcuts(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 12, 1
	tt := settled(t, a.view, 1440, 900)
	p := &a.production
	p.playhead = 4 * time.Second

	// Split all clips under playhead when nothing is selected (Ctrl+B).
	tt.Key(ui.Cmd, ui.KeyB)
	if len(p.clips) != 4 {
		t.Fatalf("Ctrl+B should split V1 and A1 under playhead, got %d clips", len(p.clips))
	}
	if !strings.Contains(p.undoTooltip(), locales.StudioSplitShort()) {
		t.Fatalf("undo tooltip missing action name: %q", p.undoTooltip())
	}

	// Escape belongs to the timeline while the player is not fullscreen.
	p.edit.Select(0)
	publishTestEdit(tt)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if _, selected := p.edit.Chosen(); selected {
		t.Fatal("Escape did not clear the timeline selection")
	}

	// Select first V1 clip and duplicate it (Ctrl+D).
	p.edit.Select(0)
	publishTestEdit(tt)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyD)
	if len(p.clips) != 5 {
		t.Fatalf("Ctrl+D did not duplicate clip, got %d clips", len(p.clips))
	}

	// Change speed of clip 0 to 2x -> timeline length halves from 4s to 2s.
	p.setClipSpeed(0, 2.0)
	if p.clips[0].Length != 2*time.Second || math.Abs(p.clips[0].Rate()-2.0) > 1e-4 {
		t.Fatalf("2x speed did not update clip length: %+v", p.clips[0])
	}

	// Toggle dissolve transition with D key.
	p.edit.Select(0)
	publishTestEdit(tt)
	tt.Frame()
	tt.Key(0, ui.KeyD)
	if p.clips[0].Transition != "dissolve" {
		t.Fatalf("D key did not enable dissolve: %q", p.clips[0].Transition)
	}

	// Copy and paste color grade between video clips.
	ex0 := clipExtra(&p.clips[0])
	ex0.Look = "film"
	ex0.Effect = "grain"
	ex0.EffectAmt = 0.5
	p.copyGrade(0)
	p.pasteGrade(1)
	ex1 := clipExtra(&p.clips[1])
	if ex1.Look != "film" || ex1.Effect != "grain" {
		t.Fatalf("grade paste failed: %+v", ex1)
	}

	// Toggle snap with N.
	if p.edit.SnapDisabled {
		t.Fatal("snap should start enabled")
	}
	tt.Key(0, ui.KeyN)
	if !p.edit.SnapDisabled {
		t.Fatal("N did not toggle snap off")
	}
	tt.Key(0, ui.KeyN)

	// Freeze frame with F at 1s inside clip 0.
	p.playhead = time.Second
	p.edit.Select(0)
	publishTestEdit(tt)
	tt.Frame()
	beforeFreeze := len(p.clips)
	tt.Key(0, ui.KeyF)
	if len(p.clips) <= beforeFreeze {
		t.Fatalf("F did not insert freeze frame: %d -> %d", beforeFreeze, len(p.clips))
	}
	hasFreeze := false
	for _, cl := range p.clips {
		if cl.Freeze && cl.Length == 3*time.Second {
			hasFreeze = true
		}
	}
	if !hasFreeze {
		t.Fatal("missing 3s freeze frame clip")
	}

	// Markers (M) and In/Out range (I, O, Alt+X).
	p.playhead = 5 * time.Second
	tt.Key(0, ui.KeyM)
	n := p.node(p.sequence)
	if len(n.Markers) != 1 || n.Markers[0].At != 5000 {
		t.Fatalf("M did not add marker at 5s: %+v", n.Markers)
	}
	p.playhead = 2 * time.Second
	tt.Key(0, ui.KeyI)
	p.playhead = 6 * time.Second
	tt.Key(0, ui.KeyO)
	if n.RangeIn != 2000 || n.RangeOut != 6000 {
		t.Fatalf("I/O range mismatch: %d..%d", n.RangeIn, n.RangeOut)
	}
	if next := p.jumpBoundary(2*time.Second, 1); next <= 2*time.Second {
		t.Fatalf("jumpBoundary forward failed: %v", next)
	}
	tt.Key(ui.Alt, ui.KeyX)
	if n.RangeIn != 0 || n.RangeOut != 0 {
		t.Fatalf("Alt+X did not clear range: %d..%d", n.RangeIn, n.RangeOut)
	}

	// Track lock prevents deleting clips on that lane.
	p.toggleTrackLock(laneMedia + 1)
	if !p.isLaneLocked(laneMedia + 1) {
		t.Fatal("track lock did not activate")
	}
	// Undo restores previous state cleanly.
	p.history(false)
	if p.isLaneLocked(laneMedia + 1) {
		t.Fatal("undo did not revert track lock")
	}
}

func TestStudioDetachAndRelink(t *testing.T) {
	app := nativeForTest(t)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
	view := settled(t, app.view, 1440, 960)
	studio := &app.production
	asset := studio.source(0)
	asset.video, asset.audio, asset.length = true, true, 12000
	studio.place(studio.assetID, 0, 12*time.Second)
	studio.place(studio.assetID, 1, 0)
	if studio.linkedPartner(4) != -1 || studio.linkedPartner(1) != 0 {
		t.Fatal("a repeated overlay stole the main video's audio")
	}
	studio.edit.Select(0)
	publishTestEdit(view)
	view.Frame()
	if err := view.Click(locales.StudioDetachAudio()); err != nil {
		t.Fatal(err)
	}
	if studio.unlinkMode || studio.linkedPartner(0) != -1 || studio.linkedPartner(2) != 3 || studio.detachAudio(0) {
		t.Fatal("detaching one pair changed other links or duplicated its audio")
	}
	view.Key(ui.Cmd, ui.KeyZ)
	if studio.linkedPartner(0) != 1 {
		t.Fatal("undo did not restore the link")
	}
	view.Key(ui.Cmd, ui.KeyY)
	data, err := json.Marshal(studio.node(studio.sequence))
	if err != nil {
		t.Fatal(err)
	}
	var saved flowNode
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	studio.restoreTimeline(&saved)
	if studio.linkedPartner(0) != -1 || studio.linkedPartner(2) != 3 || len(studio.clips) != 5 {
		t.Fatal("saved edit lost local audio separation")
	}
}

func TestStudioTrackToolsAfterAddingLanes(t *testing.T) {
	app := nativeForTest(t)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
	view := settled(t, app.view, 1440, 960)
	studio := &app.production
	asset := studio.source(0)
	asset.video, asset.audio, asset.length = true, true, 12000
	for _, label := range []string{locales.StudioAddVideoTrack(), locales.StudioAddAudioTrack()} {
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	if videos, audios := studio.trackCounts(); videos != 3 || audios != 3 || studio.cutSource() != asset {
		t.Fatalf("unexpected tracks or unavailable silence cut: %d video, %d audio", videos, audios)
	}
	studio.edit.Select(1)
	publishTestEdit(view)
	view.Frame()
	if _, found := view.Find(locales.StudioDuck()); found {
		t.Fatal("A1 must not duck itself")
	}
	studio.place(studio.assetID, 2, 0)
	publishTestEdit(view)
	view.Frame()
	if err := view.Click(locales.StudioDuck()); err != nil {
		t.Fatal(err)
	}
	sequence := studio.node(studio.sequence)
	if !sequence.Clips[2].Duck || sequence.Clips[2].Track != audioTrackID(2) {
		t.Fatal("ducking was not committed to A2")
	}
	studio.toggleTrackLock(studio.clips[2].Track)
	publishTestEdit(view)
	view.Frame()
	view.Key(0, ui.KeyDelete)
	if !view.HasText(locales.StudioTrackLockedHint()) || len(sequence.Clips) != 3 {
		t.Fatal("locked track allowed editing")
	}
}

func TestStudioTimelineBoxSelection(t *testing.T) {
	app := nativeForTest(t)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
	view := settled(t, app.view, 1440, 960)
	studio := &app.production
	view.Key(0, ui.KeyV)
	if err := view.Click(locales.StudioLinkMode()); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		view.SetDark(dark)
		view.Frame()
		ruler, _ := view.Find("Playhead")
		top := laneMiddle(ruler, studio, laneMedia)
		bottom := laneMiddle(ruler, studio, laneMedia+2)
		view.Press(ui.Point{X: ruler.X + 100, Y: top}, 0)
		view.MoveTo(ui.Point{X: ruler.X + 330, Y: bottom})
		captureRedesign(t, view, map[bool]string{false: "box-light", true: "box-dark"}[dark])
		view.Release(ui.Point{X: ruler.X + 330, Y: bottom})
		view.Frame()
		if !studio.edit.IsSelected(0) || !studio.edit.IsSelected(1) {
			t.Fatal("box did not select both tracks")
		}
		view.Key(0, ui.KeyDelete)
		if len(studio.clips) != 0 {
			t.Fatal("delete ignored the boxed clips")
		}
		view.Key(ui.Cmd, ui.KeyZ)
		if len(studio.clips) != 2 {
			t.Fatal("undo did not recover both clips")
		}
	}
}

func TestTimelineRulerCommands(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 120, 1
	tt := settled(t, a.view, 1440, 960)
	p := &a.production
	n := p.node(p.sequence)
	r, ok := tt.Find("Playhead")
	if !ok {
		t.Fatal("missing ruler")
	}
	menu := func(dx float32, label string) time.Duration {
		t.Helper()
		point := ui.Point{X: r.X + dx, Y: r.Y + 5}
		want := p.edit.TimeAt(point.X)
		tt.RightClickAt(point)
		if err := choosePopup(tt, label); err != nil {
			t.Fatal(label, err, popupLabels(tt))
		}
		return want
	}
	in := menu(125, locales.StudioSetIn())
	out := menu(535, locales.StudioSetOut())
	if n.RangeIn != in.Milliseconds() || n.RangeOut != out.Milliseconds() {
		t.Errorf("ruler range %d..%d, want %v..%v", n.RangeIn, n.RangeOut, in, out)
	}
	at := menu(325, locales.StudioAddMarker())
	if len(n.Markers) != 1 || n.Markers[0].At != at.Milliseconds() {
		t.Errorf("marker at %v, want %v", n.Markers, at)
	}
	p.edit.SelectMarker(-1)
	publishTestEdit(tt)
	tt.Frame()
	tt.ClickAt(ui.Point{X: r.X + 325, Y: r.Y + r.H - 7})
	if p.playhead != at {
		t.Fatalf("marker click went to %v, want %v", p.playhead, at)
	}
	tt.Key(0, ui.KeyDelete)
	if len(n.Markers) != 0 {
		t.Fatal("clicking a marker did not enable its Delete shortcut")
	}
	tt.HoldModifiers(ui.Cmd)
	tt.Scroll(ui.Point{X: r.X + 530, Y: r.Y + 5}, 0, -300)
	tt.HoldModifiers(0)
	zoomed := menu(125, locales.StudioSetIn())
	if zoomed == in || n.RangeIn != zoomed.Milliseconds() {
		t.Errorf("zoomed ruler set %d, want %v", n.RangeIn, zoomed)
	}
	start := ui.Point{X: r.X + 160, Y: r.Y + r.H/2}
	finish := ui.Point{X: r.X + 520, Y: r.Y + r.H/2}
	a.refresh()
	tt.Press(start, 0)
	tt.MoveTo(finish)
	wantScrub := p.edit.TimeAt(finish.X)
	if (p.playhead - wantScrub).Abs() > time.Millisecond {
		t.Fatalf("zoomed ruler drag moved to %v, want %v", p.playhead, wantScrub)
	}
	tt.Release(finish)
}

func TestStudioTimelineTools(t *testing.T) {
	app := nativeForTest(t)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
	view := settled(t, app.view, 1440, 960)
	studio := &app.production
	sequence := studio.node(studio.sequence)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	ruler, _ := view.Find("Playhead")
	videoRow := laneMiddle(ruler, studio, laneMedia+1)
	view.ClickAt(ui.Point{X: ruler.X + 300, Y: ruler.Y + 5})
	at := studio.playhead.Milliseconds()
	click(locales.StudioToolRazor())
	view.ClickAt(ui.Point{X: ruler.X + 304, Y: videoRow})
	if len(sequence.Clips) != 4 || sequence.Clips[0].Length != at || sequence.Clips[2].Length != at {
		t.Fatal("razor did not split the linked tracks at the snapped time")
	}
	view.Key(ui.Cmd, ui.KeyZ)
	click(locales.StudioSnap())
	view.ClickAt(ui.Point{X: ruler.X + 304, Y: videoRow})
	if len(sequence.Clips) != 4 || sequence.Clips[0].Length <= at || sequence.Clips[0].Length != sequence.Clips[2].Length {
		t.Fatal("razor ignored the snap toggle or lost the paired split")
	}
	cut := sequence.Clips[0].Length
	click(locales.StudioToolSelect())
	click(locales.StudioRippleMode())
	view.ClickAt(ui.Point{X: ruler.X + 140, Y: videoRow})
	view.Key(0, ui.KeyDelete)
	if len(sequence.Clips) != 2 || studio.end().Milliseconds() != 12000-cut || sequence.Clips[0].Start != 0 || sequence.Clips[1].Start != 0 {
		t.Fatal("ripple mode failed to close the gap")
	}
	view.Key(ui.Cmd, ui.KeyZ)
	view.Key(ui.Cmd, ui.KeyZ)
	click(locales.StudioLinkMode())
	view.Press(ui.Point{X: ruler.X + 150, Y: videoRow}, 0)
	view.MoveTo(ui.Point{X: ruler.X + 250, Y: videoRow})
	view.Release(ui.Point{X: ruler.X + 250, Y: videoRow})
	view.Frame()
	offset := sequence.Clips[0].Start
	if offset <= 0 || sequence.Clips[1].Start != 0 {
		t.Fatal("unlinked move changed audio")
	}
	click(locales.StudioLinkMode())
	view.Press(ui.Point{X: ruler.X + 250, Y: videoRow}, 0)
	view.MoveTo(ui.Point{X: ruler.X + 350, Y: videoRow})
	view.Release(ui.Point{X: ruler.X + 350, Y: videoRow})
	view.Frame()
	if sequence.Clips[1].Start <= 0 || sequence.Clips[0].Start-sequence.Clips[1].Start != offset {
		t.Fatal("relink did not preserve the adjusted offset")
	}
}

func TestStudioRippleHistory(t *testing.T) {
	app := nativeForTest(t)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
	view := settled(t, app.view, 1440, 960)
	studio := &app.production
	sequence := studio.node(studio.sequence)
	studio.addMarker(3 * time.Second)
	studio.addMarker(7 * time.Second)
	studio.edit.SelectMarker(-1)
	studio.setRangeIn(2 * time.Second)
	studio.setRangeOut(4 * time.Second)
	publishTestEdit(view)
	view.Frame()
	if err := view.Click(locales.StudioRippleRange()); err != nil {
		t.Fatal(err)
	}
	if studio.end() != 10*time.Second || len(sequence.Markers) != 1 || sequence.Markers[0].At != 5000 || sequence.RangeOut != 0 {
		t.Fatal("ripple did not shift clips and markers together")
	}
	view.Key(ui.Cmd, ui.KeyZ)
	if studio.end() != 12*time.Second || len(sequence.Markers) != 2 || sequence.Markers[1].At != 7000 || sequence.RangeIn != 2000 || sequence.RangeOut != 4000 {
		t.Fatal("undo lost the original clips, range or markers")
	}
	view.Key(ui.Cmd, ui.KeyY)
	if studio.end() != 10*time.Second || len(sequence.Markers) != 1 || sequence.RangeOut != 0 {
		t.Fatal("redo lost the ripple edit")
	}
	view.Key(ui.Cmd, ui.KeyZ)
	studio.toggleTrackLock(studio.clips[1].Track)
	studio.rippleRange()
	if len(sequence.Clips) != 3 || sequence.Clips[2].Length != 12000 || sequence.Clips[2].Start != 0 {
		t.Fatal("ripple altered locked audio")
	}
}

func TestEditEffectsMathAndComposite(t *testing.T) {
	for _, curve := range fadeCurves {
		if math.Abs(easeCurve(curve, 0)) > 1e-6 || math.Abs(easeCurve(curve, 1)-1) > 1e-6 {
			t.Fatalf("curve %q endpoints invalid", curve)
		}
	}
	if easeCurve("ease-in", 0.5) >= 0.5 || easeCurve("ease-out", 0.5) <= 0.5 {
		t.Fatal("ease-in/ease-out curvature wrong")
	}
	if got := atempoChain(0.25); got != "atempo=0.5,atempo=0.5000" {
		t.Fatalf("atempoChain(0.25) = %q", got)
	}
	if got := atempoChain(4.0); got != "atempo=2.0,atempo=2.0000" {
		t.Fatalf("atempoChain(4.0) = %q", got)
	}
	kfs := []sequenceKeyframe{
		{At: 0, Param: "scale", Value: 1.0},
		{At: 1000, Param: "scale", Value: 2.0, Ease: "ease-in"},
	}
	if v := evalKeyframes(kfs, "scale", 1, 500); math.Abs(v-1.25) > 1e-4 {
		t.Fatalf("ease-in keyframe at 500ms = %v, want 1.25", v)
	}
	// Semi-transparent red V2 over blue V1 must blend to purple.
	dst := image.NewRGBA(image.Rect(0, 0, 16, 16))
	src := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			dst.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 200, A: 255})
			src.SetRGBA(x, y, color.RGBA{R: 200, G: 0, B: 0, A: 255})
		}
	}
	compositeClipRGBA(dst, src, 1, 0, 0, 0, false, false, 0.5, "", 1)
	px := dst.RGBAAt(8, 8)
	if px.R < 90 || px.R > 110 || px.B < 90 || px.B > 110 {
		t.Fatalf("50%% blend pixel = %+v, want ~{100,0,100}", px)
	}
}

func TestStudioExportLayerEffects(t *testing.T) {
	ffmpeg := os.Getenv("ONESUB_FFMPEG")
	if ffmpeg == "" {
		t.Skip("requires media tools")
	}
	ctx := context.Background()
	dir := t.TempDir()
	server := mcpServer{tools: toolset{ffmpeg: ffmpeg, dataRoot: dir}}
	sequence := flowNode{ID: "seq", Kind: "sequence", Inputs: []string{"base", "layer"}, FPS: 30}
	input := workflowInput{Targets: []string{"seq"}, OutputDir: dir, Execute: true}
	for index, shade := range []string{"0x405080", "0xb0b0b0"} {
		id := sequence.Inputs[index]
		path := filepath.Join(dir, id+".mp4")
		if output, err := testFFmpegH264(ctx, ffmpeg, 96, 64, []string{"-v", "error", "-f", "lavfi", "-i", "color=" + shade + ":s=96x64:r=30:d=6"}, []string{path}).CombinedOutput(); err != nil {
			t.Fatal(err, string(output))
		}
		input.Nodes = append(input.Nodes, flowNode{ID: id, Kind: "media", Path: path})
	}
	sequence.Clips = []sequenceClip{{Track: 1, Length: 6000}}
	for index, mode := range blendModes[1:] {
		sequence.Clips = append(sequence.Clips, sequenceClip{Source: 1, Track: 0, Start: int64(index * 500), Length: 500, BlendMode: mode, MaskKind: "circle", MaskSize: 0.7})
	}
	sequence.Clips = append(sequence.Clips,
		sequenceClip{Source: 1, Track: 0, Start: 3000, Length: 1000, Keyframes: []sequenceKeyframe{{Param: "opacity", At: 0, Value: 0}, {Param: "opacity", At: 1000, Value: 1}}},
		sequenceClip{Source: 1, Track: 0, Start: 4000, Length: 1000, Keyframes: []sequenceKeyframe{{Param: "scale", At: 0, Value: 0.2}, {Param: "scale", At: 1000, Value: 1}}},
		sequenceClip{Source: 1, Track: 0, Start: 5000, Length: 1000, Transition: "wipe-right", TransDur: 1000})
	input.Nodes = append(input.Nodes, sequence)
	_, output, err := server.runWorkflow(ctx, nil, input)
	if err != nil {
		t.Fatal(err)
	}
	frames, err := jobs.CommandContext(ctx, ffmpeg, "-v", "error", "-i", output.Files["seq"], "-vf", "fps=10,scale=96:64", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(frames) < 60*96*64*3 {
		t.Fatalf("decode: %v, %d bytes", err, len(frames))
	}
	red := func(frame, column int) byte { return frames[((frame*64+32)*96+column)*3] }
	for index, mode := range blendModes[1:] {
		frame := index*5 + 2
		want := blendChannel(mode, 64, 176)
		if absDiff(red(frame, 48), want) > 14 || absDiff(red(frame, 4), 64) > 14 {
			t.Errorf("%s red: center=%d want %d, outside mask=%d want 64", mode, red(frame, 48), want, red(frame, 4))
		}
	}
	for index, feature := range []string{"opacity", "scale", "wipe"} {
		first := 31 + index*10
		if red(first, 19) > 110 || red(first+7, 19) < 135 {
			t.Errorf("%s did not animate: red=%d -> %d", feature, red(first, 19), red(first+7, 19))
		}
	}
}

func TestSequenceAdvancedFeaturesExportAndPreview(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" || os.Getenv("ONESUB_SUBTITLE_WORKER") == "" {
		t.Skip("requires media tools")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "clip.mp4")
	ctx := context.Background()
	if b, err := testFFmpegH264(ctx, ff, 320, 180, []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=30:duration=4", "-f", "lavfi", "-i", "sine=frequency=440:duration=4", "-shortest"}, []string{"-c:a", "aac", src}).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	half := 0.5
	gain := 0.8
	s := mcpServer{tools: toolset{ffmpeg: ff, dataRoot: dir}}
	s.tools.worker.Scratch = dir
	s.tools.worker.Executable = os.Getenv("ONESUB_SUBTITLE_WORKER")
	n := flowNode{
		ID:     "seq",
		Kind:   "sequence",
		Inputs: []string{"src"},
		Aspect: "16:9",
		FPS:    30,
		Look:   "film",
		Adjust: &sequenceAdjust{Brightness: 0.1, Contrast: 0.15, Saturation: 0.2, Warmth: 0.1, Vignette: 0.2},
		Clips: []sequenceClip{
			{
				Source: 0, Track: 1, Start: 0, In: 0, Length: 1500,
				Speed: 2.0, SpeedCurve: "ease-in", Fill: true,
				FadeIn: 300, FadeOut: 300, FadeCurve: "ease-in-out",
				Effect: "sharpen", EffectAmt: 0.5,
				Transition: "dissolve", TransDur: 400,
			},
			{
				Source: 0, Track: 1, Start: 1500, In: 500, Length: 1000,
				Freeze: true, FlipH: true, Rotation: 10, Scale: 0.9,
				Keyframes: []sequenceKeyframe{
					{At: 0, Param: "x", Value: -0.1},
					{At: 1000, Param: "x", Value: 0.1, Ease: "ease-out"},
				},
			},
			{
				Source: 0, Track: 0, Start: 200, In: 0, Length: 800,
				Opacity: &half, Reverse: true,
			},
			{
				Source: 0, Track: 2, Start: 0, In: 0, Length: 1500,
				Speed: 2.0, Gain: &gain, FadeIn: 200, FadeOut: 200, FadeCurve: "ease-in-out", EQ: "voice",
			},
			{
				Source: 0, Track: 3, Start: 0, In: 0, Length: 2000,
				Duck: true,
			},
		},
		Titles: []sequenceTitle{
			{Text: "Studio Pro", Preset: "headline", Start: 100, Length: 1200, Size: 38, Color: "#FFD60A", Alignment: 5, AnimIn: "pop", AnimOut: "fade"},
		},
	}
	in := workflowInput{Nodes: []flowNode{{ID: "src", Kind: "media", Path: src}, n}, Targets: []string{"seq"}, OutputDir: dir, Execute: true}
	_, out, err := s.runWorkflow(ctx, nil, in)
	if err != nil {
		t.Fatal("advanced sequence export failed:", err)
	}
	info, err := media.Probe(ctx, s.probePath(), out.Files["seq"])
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasVideo() || info.DurationMs() < 2200 || info.DurationMs() > 2800 {
		t.Fatalf("unexpected exported duration/streams: %dms", info.DurationMs())
	}
	// Verify live program monitor V2 semi-transparent compositing over V1.
	red, blue := filepath.Join(dir, "red.mp4"), filepath.Join(dir, "blue.mp4")
	for _, item := range []struct{ p, c string }{{red, "red"}, {blue, "blue"}} {
		if b, err := testFFmpegH264(ctx, ff, 64, 36, []string{"-v", "error", "-f", "lavfi", "-i", "color=" + item.c + ":s=64x36:r=30:d=1"}, []string{item.p}).CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
	}
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	frames := make(chan programPicture, 1)
	pclips := []programClip{
		{path: blue, track: 1, start: 0, length: time.Second, opacity: 1, opacitySet: true},
		{path: red, track: 0, start: 0, length: time.Second, opacity: 0.5, opacitySet: true},
	}
	go renderProgram(pctx, ff, pclips, 64, 36, "", sequenceAdjust{}, frameRate(30), 2, 4, make(chan *image.RGBA), frames, func() {})
	select {
	case pic := <-frames:
		px := pic.img.RGBAAt(32, 18)
		if px.R < 70 || px.B < 70 {
			t.Fatalf("live V2 50%% opacity over V1 did not blend: %+v", px)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("timeout waiting for blended preview frame")
	}
}
