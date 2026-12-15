package main

import (
	"context"
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

func TestClipFrameMatching(t *testing.T) {
	clip := timeline.Clip{Start: 4 * time.Second, In: 2 * time.Second, Length: 5 * time.Second, Speed: 2}
	if got := clipSourceTime(clip, 6*time.Second); got != 6*time.Second {
		t.Fatalf("2x source position: %v", got)
	}
	for _, curve := range speedCurves {
		clip.SpeedCurve = curve
		for _, reverse := range []bool{false, true} {
			clip.Reverse = reverse
			for step := 1; step < 100; step++ {
				position := clip.Start + time.Duration(step)*50*time.Millisecond
				source := clipSourceTime(clip, position)
				back, ok := clipTimelineTime(clip, source, position)
				if !ok || (back-position).Abs() > time.Millisecond {
					t.Fatalf("curve %q reverse=%t: %v -> %v -> %v", curve, reverse, position, source, back)
				}
			}
		}
	}
	clip.Freeze = true
	if clipSourceTime(clip, 6*time.Second) != clip.In {
		t.Fatal("freeze did not hold its source frame")
	}
	if back, ok := clipTimelineTime(clip, clip.In, 6*time.Second); !ok || back != 6*time.Second {
		t.Fatal("matching a frozen frame moved the playhead")
	}
	trimmed := trimSequenceToRange(flowNode{Clips: []sequenceClip{{In: 2000, Length: 5000, Speed: 2, Reverse: true}}}, 500, 2000)
	if trimmed.Clips[0].In != 8000 || trimmed.Clips[0].Length != 1500 {
		t.Fatalf("reverse export used the wrong source interval: %+v", trimmed.Clips[0])
	}
}

func programSources(t *testing.T) (string, string, string) {
	t.Helper()
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires media tools")
	}
	dir := t.TempDir()
	red, blue := filepath.Join(dir, "red.mp4"), filepath.Join(dir, "blue.mp4")
	for _, src := range []struct{ path, color, sound string }{{red, "red", "sine=frequency=440:duration=3"}, {blue, "blue", "anullsrc=r=48000:cl=stereo:d=3"}} {
		if b, err := jobs.CommandContext(context.Background(), ff, "-v", "error", "-f", "lavfi", "-i", "color="+src.color+":s=320x180:r=30:d=3", "-f", "lavfi", "-i", src.sound, "-shortest", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", src.path).CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
	}
	return ff, red, blue
}

// Frames come from the edited clips themselves: an overlay covers the main
// track, gaps are black, and a moved clip shows at its new time at once.
func TestProgramPicture(t *testing.T) {
	ff, red, blue := programSources(t)
	frameAt := func(clips []programClip, at time.Duration) [3]byte {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		frames := make(chan programPicture, 1)
		const fps = frameRate(30)
		go renderProgram(ctx, ff, clips, 64, 36, "", sequenceAdjust{}, fps, fps.index(at), fps.index(at)+2, make(chan *image.RGBA), frames, func() {})
		select {
		case pic := <-frames:
			c := pic.img.RGBAAt(32, 18)
			return [3]byte{c.R, c.G, c.B}
		case <-time.After(20 * time.Second):
			t.Fatal("no frame", at)
		}
		return [3]byte{}
	}
	kind := func(c [3]byte) string {
		switch {
		case c[0] > 180 && c[2] < 80:
			return "red"
		case c[2] > 180 && c[0] < 80:
			return "blue"
		case c[0] < 30 && c[1] < 30 && c[2] < 30:
			return "black"
		}
		return "other"
	}
	clips := []programClip{
		{path: blue, track: 1, start: 0, length: time.Second},
		{path: red, track: 1, start: time.Second, in: 500 * time.Millisecond, length: time.Second},
		{path: red, track: 0, start: 400 * time.Millisecond, length: 300 * time.Millisecond},
		{path: blue, track: 1, start: 2500 * time.Millisecond, length: 500 * time.Millisecond},
	}
	for _, x := range []struct {
		at   time.Duration
		want string
	}{{200 * time.Millisecond, "blue"}, {500 * time.Millisecond, "red"}, {900 * time.Millisecond, "blue"}, {1500 * time.Millisecond, "red"}, {2200 * time.Millisecond, "black"}, {2700 * time.Millisecond, "blue"}} {
		if got := kind(frameAt(clips, x.at)); got != x.want {
			t.Errorf("frame at %v: %s, want %s", x.at, got, x.want)
		}
	}
	colors := filepath.Join(t.TempDir(), "two-colors.mp4")
	if output, err := jobs.CommandContext(context.Background(), ff, "-v", "error", "-f", "lavfi", "-i", "color=red:s=64x36:r=30:d=1[red];color=blue:s=64x36:r=30:d=1[blue];[red][blue]concat=n=2:v=1:a=0", "-c:v", "libx264", colors).CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	}
	if got := kind(frameAt([]programClip{{path: colors, track: 1, length: time.Second, reverse: true}}, 100*time.Millisecond)); got != "red" {
		t.Fatalf("reverse preview read beyond the first second: %s", got)
	}
	clips[0].start, clips[1].start = 1500*time.Millisecond, 0
	if got := kind(frameAt(clips, 200*time.Millisecond)); got != "red" {
		t.Fatal("moved clip not shown at its new time:", got)
	}
}

// A continuous run must keep pace across cuts, including into a clip the
// renderer opened ahead of the playhead.
func TestProgramPictureAcrossCuts(t *testing.T) {
	ff, red, blue := programSources(t)
	clips := []programClip{
		{path: red, track: 1, start: 0, length: time.Second},
		{path: blue, track: 1, start: time.Second, in: time.Second, length: time.Second},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	frames := make(chan programPicture, 4)
	const fps = frameRate(25)
	last := fps.ceil(2 * time.Second)
	start := time.Now()
	go renderProgram(ctx, ff, clips, 64, 36, "", sequenceAdjust{}, fps, 0, last, make(chan *image.RGBA), frames, func() {})
	for k := int64(0); k < last; k++ {
		pic := <-frames
		if pic.at != time.Duration(k)*40*time.Millisecond {
			t.Fatal("frame order", pic.at, k)
		}
		c := pic.img.RGBAAt(32, 18)
		if (k < 25) != (c.R > 180) {
			t.Fatalf("frame %d shows %v", k, c)
		}
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatal("decoding slower than real time", d)
	}
}

func TestProgramSound(t *testing.T) {
	ff, red, blue := programSources(t)
	half := .5
	d := newProgramAudio(ff, []programClip{
		{path: red, track: 2, start: time.Second, in: 500 * time.Millisecond, length: time.Second, gain: 1},
		{path: blue, track: 3, start: 0, length: 3 * time.Second, gain: 1},
		{path: red, track: 3, start: 2500 * time.Millisecond, length: 500 * time.Millisecond, gain: half},
		{path: red, track: 1, start: 0, length: 3 * time.Second, gain: 1},
	}, 3*time.Second)
	defer d.Close()
	level := func(at time.Duration) float64 {
		if err := d.SetPosition(audioFrame(at)); err != nil {
			t.Fatal(err)
		}
		buf := make([]float32, 4800)
		n, err := d.Read(buf)
		if err != nil || n != len(buf) {
			t.Fatal(n, err)
		}
		var peak float64
		for _, v := range buf {
			peak = max(peak, math.Abs(float64(v)))
		}
		return peak
	}
	if v := level(500 * time.Millisecond); v != 0 {
		t.Fatal("video track or gap is audible", v)
	}
	loud := level(1500 * time.Millisecond)
	if loud < .05 {
		t.Fatal("A1 clip silent", loud)
	}
	if v := level(2200 * time.Millisecond); v != 0 {
		t.Fatal("gap after A1 is audible", v)
	}
	if v := level(2700 * time.Millisecond); v < loud*.35 || v > loud*.65 {
		t.Fatal("A2 gain not applied", v, loud)
	}
	d.SetPosition(audioFrame(2900 * time.Millisecond))
	buf := make([]float32, 48000)
	n, _ := d.Read(buf)
	if n != 2*4800 {
		t.Fatal("sound must end with the sequence", n)
	}
}
