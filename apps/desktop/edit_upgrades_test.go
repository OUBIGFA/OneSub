package main

import (
	"context"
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
	tt := settled(a.view, 1440, 900)
	p := &a.production
	r, ok := tt.Find("Playhead")
	if !ok {
		t.Fatal("missing Playhead ruler")
	}
	// Press ruler, then drag sideways AND downward outside the ruler strip.
	tt.Press(r.X+120, r.Y+10)
	first := p.playhead
	tt.Move(r.X+320, r.Y+120)
	tt.Frame()
	scrubbed := p.playhead
	tt.Release(r.X+320, r.Y+120)
	if scrubbed <= first+500*time.Millisecond {
		t.Fatalf("ruler drag did not scrub continuously off-strip: first=%v scrubbed=%v", first, scrubbed)
	}
	// Select a clip, then click empty track space to deselect back to project inspector.
	p.edit.Select(0)
	tt.Frame()
	if _, chosen := p.edit.Chosen(); !chosen {
		t.Fatal("expected clip 0 selected")
	}
	// Click far right empty space on V2 lane (laneMedia).
	tt.ClickAt(r.X+r.W-40, laneMiddle(r, p, laneMedia))
	if _, chosen := p.edit.Chosen(); chosen {
		t.Fatal("clicking empty timeline area did not deselect clip")
	}
}

func TestEditWorkspaceActionsAndShortcuts(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 12, 1
	tt := settled(a.view, 1440, 900)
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

	// Select first V1 clip and duplicate it (Ctrl+D).
	p.edit.Select(0)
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

func TestSequenceAdvancedFeaturesExportAndPreview(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" || os.Getenv("ONESUB_SUBTITLE_WORKER") == "" {
		t.Skip("requires media tools")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "clip.mp4")
	ctx := context.Background()
	if b, err := jobs.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=30:duration=4", "-f", "lavfi", "-i", "sine=frequency=440:duration=4", "-shortest", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", src).CombinedOutput(); err != nil {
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
		if b, err := jobs.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "color="+item.c+":s=64x36:r=30:d=1", "-c:v", "libx264", "-pix_fmt", "yuv420p", item.p).CombinedOutput(); err != nil {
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
