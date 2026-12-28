package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Exercise the real MyGo player and image renderer without opening a window,
// creating a browser or relying on the machine's optional video codecs.
func testNativePlayer(t *testing.T) *nativePlayer {
	t.Helper()
	palette := color.Palette{color.RGBA{R: 180, A: 255}, color.RGBA{B: 180, A: 255}}
	first, second := image.NewPaletted(image.Rect(0, 0, 160, 90), palette), image.NewPaletted(image.Rect(0, 0, 160, 90), palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	var data bytes.Buffer
	if err := gif.EncodeAll(&data, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{100, 100}}); err != nil {
		t.Fatal(err)
	}
	decoder, err := ui.NewGIFDecoder(data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	video, err := ui.NewVideoPlayer(decoder)
	if err != nil {
		t.Fatal(err)
	}
	video.Pause()
	p := &nativePlayer{video: video}
	t.Cleanup(p.Close)
	return p
}

func TestNativePlayerControlsAndSubtitleSeek(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "cue", StartMs: 1250, EndMs: 1800, Text: "text"})
	a.player = testNativePlayer(t)
	a.mediaPath = "fixture.gif"
	a.duration = 2
	a.setPlaybackRate(1.5)
	a.setVolume(37, false, time.Now())
	if a.player.video.Rate() != 1.5 || a.player.video.Volume() != .37 {
		t.Fatal("native controls were not applied")
	}
	a.seekSubtitle("seek-play")
	if !a.player.Playing() || a.player.Position() != 1250*time.Millisecond {
		t.Fatal("subtitle seek did not start native playback", a.player.Position())
	}
	a.seekSubtitle("seek-pause")
	if a.player.Playing() {
		t.Fatal("subtitle seek did not pause")
	}
	a.seekEnd()
	if a.player.Playing() || a.position != 2 {
		t.Fatal("end did not pause")
	}
	a.seekStart()
	if a.player.Position() != 0 || a.player.Playing() || a.player.video.Rate() != 1.5 {
		t.Fatal("start changed playback preferences")
	}
	a.toggleMute(time.Now())
	if a.player.video.Volume() != 0 || a.audibleVolume() != 0 {
		t.Fatal("mute not applied")
	}
	a.toggleMute(time.Now())
	if a.player.video.Volume() != .37 {
		t.Fatal("unmute lost volume")
	}
}

func TestNativePlayerRendersOpaqueVideoAndSubtitleLayer(t *testing.T) {
	a := nativeForTest(t)
	a.player = testNativePlayer(t)
	a.mediaPath, a.frameAspect = "fixture.gif", 16.0/9
	overlay := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 35; y < 55; y++ {
		for x := 70; x < 90; x++ {
			overlay.SetRGBA(x, y, color.RGBA{G: 255, A: 255})
		}
	}
	a.subtitleBitmap = ui.NewBitmap(overlay)
	tt := settled(t, a.playerView, 900, 600)
	r, ok := tt.Find(locales.A11yPlayerViewport())
	if !ok {
		t.Fatal("missing native viewport")
	}
	center := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2))
	if center.G != 255 || center.A != 255 {
		t.Fatal("subtitle layer is missing", center)
	}
	a.subtitleBitmap = nil
	publishTestEdit(tt)
	tt.Frame()
	center = tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2))
	if center.R != 180 || center.A != 255 {
		t.Fatal("video did not reach the native scene", center)
	}
	if tt.WebViewAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}) != nil {
		t.Fatal("native player retained a WebView")
	}
}

func TestNativePlayerOpensAndSeeksH264File(t *testing.T) {
	ffmpeg, probe := os.Getenv("ONESUB_FFMPEG"), os.Getenv("ONESUB_FFPROBE")
	if ffmpeg == "" || probe == "" {
		t.Fatal("use the prepared media runtime")
	}
	path := filepath.Join(t.TempDir(), "原生播放.mp4")
	cmd := jobs.CommandContext(context.Background(), ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=red:s=160x90:r=24:d=1", "-f", "lavfi", "-i", "color=blue:s=160x90:r=24:d=1", "-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]", "-map", "[v]", "-c:v", "libx264", "-pix_fmt", "yuv420p", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("video fixture: %v %s", err, out)
	}
	info, err := media.Probe(context.Background(), probe, path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := openNativePlayer(path, ffmpeg, info)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	tt := newViewTester(t, func() { ui.Video(p.video).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)) }, 320, 180)
	waitColor := func(blue bool) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if err := p.Err(); err != nil {
				t.Fatal(err)
			}
			pixel := tt.Image().RGBAAt(160, 90)
			if p.Ready() && (blue && pixel.B > 200 && pixel.R < 40 || !blue && pixel.R > 200 && pixel.B < 40) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("native decoded frame not shown", blue, p.Ready(), tt.Image().RGBAAt(160, 90))
	}
	waitColor(false)
	p.Seek(1250 * time.Millisecond)
	waitColor(true)
	if p.Playing() {
		t.Fatal("seek resumed a paused native video")
	}
	// This is user-requested media, even when silent. MyGo's background-video
	// reduce-motion policy must not stop the user's explicit Play command.
	p.SetVolume(0, true)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	p.Play()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && p.Position() <= 1400*time.Millisecond {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if p.Position() <= 1400*time.Millisecond {
		t.Fatal("muting stopped explicit playback with reduced motion")
	}
}

func TestNativePlayerUsesDisplayAspect(t *testing.T) {
	a := nativeForTest(t)
	a.player = testNativePlayer(t)
	a.mediaPath = "fixture.gif"
	for _, aspect := range []float64{16.0 / 9, 4.0 / 3, 9.0 / 16} {
		a.frameAspect = aspect
		for _, size := range [][2]int{{900, 600}, {550, 900}, {1200, 500}} {
			tt := settled(t, a.playerView, size[0], size[1])
			area, _ := tt.Find(locales.A11yPlayerSurface())
			pixels := tt.Image()
			box := image.Rectangle{}
			for y := int(area.Y); y < int(area.Y+area.H); y++ {
				for x := int(area.X); x < int(area.X+area.W); x++ {
					p := pixels.RGBAAt(x, y)
					if p.R == 180 && p.G == 0 && p.B == 0 {
						box = box.Union(image.Rect(x, y, x+1, y+1))
					}
				}
			}
			if box.Empty() || math.Abs(float64(box.Dx())/float64(box.Dy())-aspect) > .03 {
				t.Fatal("display aspect lost", aspect, size, box)
			}
		}
	}
}
