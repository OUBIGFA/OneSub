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

func TestVideoPlaybackDrivesSubtitleList(t *testing.T) {
	for _, track := range []string{"original", "translated", "streaming"} {
		t.Run(track, func(t *testing.T) {
			cues := navigationCues(32)
			for i := range cues {
				cues[i].StartMs, cues[i].EndMs = int64(i*80), int64((i+1)*80)
				if track == "translated" {
					cues[i].Translated, cues[i].TranslationSource = true, cues[i].Text
				}
			}
			a := storeApp(t, cues...)
			a.mediaPath, a.player = "fixture.gif", testNativePlayer(t)
			a.workflowTab = 1
			if track != "original" {
				a.changeSubtitleTab(1)
			}
			if track == "streaming" {
				a.translationRunning, a.translationLive = true, newTranslationLive()
				a.translationLive.stage, a.translationLive.units = "translate", cues
			}
			tt := settled(t, a.view, 1400, 900)
			if err := tt.Click(locales.PlayerPlay()); err != nil {
				t.Fatal(err)
			}
			// Advance only the native clock. No input, edited fields or manual refresh.
			tt.Advance(1350 * time.Millisecond)
			at := a.player.Position()
			current := cueAt(cues, a.position)
			if at < time.Second || (at-time.Duration(a.position*float64(time.Second))).Abs() > 70*time.Millisecond || current < 0 {
				t.Fatalf("video=%v clock=%.3f cue=%d", at, a.position, current)
			}
			if track == "streaming" {
				l := a.translationLive
				first, last := l.list.Visible()
				if l.shown != current || current < first || current > last {
					t.Fatal("streaming table did not follow", current, l.shown, first, last)
				}
			} else if first, last := a.list.Visible(); a.selected != current || a.list.selection.Peek() != current || current < first || current > last {
				t.Fatalf("video=%v clock=%.3f cue=%d selected=%d highlight=%d visible=%d..%d", at, a.position, current, a.selected, a.list.selection.Peek(), first, last)
			}
			tt.Advance(time.Second)
			if !a.paused || a.player.Playing() || a.position < 1.99 {
				t.Fatal("transport did not stop at the end", a.position, a.paused, a.player.Position())
			}
		})
	}
}

func TestVideoPlaybackWithoutListFollow(t *testing.T) {
	for _, mode := range []string{"disabled", "fullscreen"} {
		t.Run(mode, func(t *testing.T) {
			a := storeApp(t, navigationCues(2)...)
			a.mediaPath, a.player = "fixture.gif", testNativePlayer(t)
			a.playerFullscreen = mode == "fullscreen"
			a.settings.FollowPlayback = false
			tt := settled(t, a.view, 1400, 900)
			if err := tt.Click(locales.PlayerPlay()); err != nil {
				t.Fatal(err)
			}
			tt.Advance(1200 * time.Millisecond)
			if a.position < 1 || a.selected != 0 || !tt.HasText(stamp(a.position)) {
				t.Fatal("clock and selection should be independent", a.position, a.selected)
			}
			if a.playerFullscreen {
				if err := tt.Click(locales.PlayerPreviousCue()); err != nil || a.position >= .2 {
					t.Fatal("fullscreen previous cue did not follow the playhead", err, a.position)
				}
			}
		})
	}
}

func TestVideoPlaybackKeepsControlsUsable(t *testing.T) {
	for _, control := range []string{"speed", "provider", "model", "seek", "editor", "timing", "previous"} {
		t.Run(control, func(t *testing.T) {
			a := storeApp(t, navigationCues(3)...)
			a.mediaPath, a.player = "fixture.gif", testNativePlayer(t)
			a.workflowTab = 1
			if control == "model" || control == "provider" {
				a.addProvider()
				a.settings.Provider().Name = "Other provider"
				a.addProvider()
				a.useProviderModel("model-a")
				a.keepProviderModel("model-b")
			}
			tt := settled(t, a.view, 1400, 900)
			if err := tt.Click(locales.PlayerPlay()); err != nil {
				t.Fatal(err)
			}
			tt.Advance(500 * time.Millisecond)
			switch control {
			case "speed":
				if err := tt.Click(locales.PlayerSpeed()); err != nil {
					t.Fatal(err)
				}
				tt.Advance(650 * time.Millisecond)
				if err := choosePopup(tt, "1.5×"); err != nil || a.player.video.Rate() != 1.5 {
					t.Fatal("speed selection during playback", err)
				}
			case "provider", "model":
				button, option := locales.TranslationProvider(), "Other provider"
				if control == "model" {
					button, option = locales.TranslationSwitchModel(), "model-b"
				}
				if err := tt.Click(button); err != nil {
					t.Fatal(err)
				}
				tt.Advance(650 * time.Millisecond)
				if err := tt.Click(option); err != nil {
					t.Fatal(err)
				}
				if control == "model" && a.settings.ProviderModel != option || control == "provider" && a.settings.Provider().Name != option {
					t.Fatal("selection did not reach translation settings", option)
				}
			case "seek":
				r, ok := tt.Find(stamp(a.position))
				if !ok {
					t.Fatal("missing clock", a.position)
				}
				point := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
				tt.ClickAt(point)
				tt.PressButton(point, 0, 2)
				tt.ReleaseButton(point, 0)
				if !tt.Focused(locales.PlayerTimeSeekHint()) {
					t.Fatal("timecode did not enter edit mode", r)
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("1.7")
				tt.Advance(650 * time.Millisecond)
				if !tt.Focused(locales.PlayerTimeSeekHint()) {
					t.Fatal("playback interrupted timecode input")
				}
				tt.Key(0, ui.KeyEnter)
				if a.position < 1.69 || a.position > 1.8 {
					t.Fatal("playback discarded the seek draft", a.position, a.player.Position(), a.duration)
				}
			case "editor":
				if err := tt.Click(locales.A11yCueText()); err != nil {
					t.Fatal(err)
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("prefix")
				tt.Advance(650 * time.Millisecond)
				tt.Type(" suffix")
				if a.selected != 0 || a.draft != "prefix suffix" {
					t.Fatal("playback interrupted subtitle editing", a.selected, a.draft)
				}
			case "timing":
				if err := tt.Click(locales.EditorStart()); err != nil {
					t.Fatal(err)
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("00:00:00.")
				tt.Advance(650 * time.Millisecond)
				tt.Type("123")
				if a.selected != 0 || a.start != .123 || !tt.Focused(locales.EditorStart()) {
					t.Fatal("playback interrupted cue timing", a.selected, a.start)
				}
			case "previous":
				tt.Advance(650 * time.Millisecond)
				if a.selected != 1 {
					t.Fatal("second cue not selected", a.selected)
				}
				if err := tt.Click(locales.PlayerPreviousCue()); err != nil || a.selected != 0 || a.position >= .2 || !a.player.Playing() {
					t.Fatal("previous cue unavailable after crossing a boundary", err, a.selected, a.position)
				}
			}
			if control == "speed" || control == "provider" || control == "model" {
				tt.Frame()
				if a.selected != 1 || a.list.selection.Peek() != 1 {
					t.Fatal("list did not catch up after closing the menu", a.selected)
				}
			}
		})
	}
}

func TestSingleClickStartsContinuousVideoFollow(t *testing.T) {
	cues := navigationCues(4)
	a := storeApp(t, cues...)
	a.mediaPath, a.player = "fixture.gif", testNativePlayer(t)
	a.settings.SingleClickAction = "seek-play"
	tt := settled(t, a.view, 1400, 900)
	tt.Advance(time.Second)
	row, ok := tt.Find(cues[0].Text)
	if !ok {
		t.Fatal("missing cue")
	}
	tt.ClickAt(visibleSubtitlePoint(tt, row))
	tt.Advance(subtitleDoubleClickInterval() + 1250*time.Millisecond)
	if a.player.Position() < time.Second || a.position < 1 || a.selected != 1 || a.list.selection.Peek() != 1 {
		t.Fatal("single-click play did not follow the next cue", a.player.Position(), a.position, a.selected)
	}
}

func TestSourceMonitorFollowsWorkbenchVideo(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.player = "fixture.gif", testNativePlayer(t)
	tt := settled(t, func() {
		applyStudioTheme()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.sourceSurface(900) })
	}, 900, 600)
	if err := tt.Click(locales.PlayerPlay()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(1250 * time.Millisecond)
	if a.position < 1 || !tt.HasText(stamp(a.position)) || !tt.HasText(locales.PlayerPause()) {
		t.Fatal("source clock did not follow the shared player", a.position, a.player.Position())
	}
	tt.Advance(time.Second)
	if !a.paused || !tt.HasText(locales.PlayerPlay()) {
		t.Fatal("source monitor did not stop at the end", a.position, a.paused)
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
	a.subtitleBitmap = ui.NewSignal[ui.ImageSource](ui.NewBitmap(overlay))
	tt := settled(t, a.playerView, 900, 600)
	r, ok := tt.Find(locales.A11yPlayerViewport())
	if !ok {
		t.Fatal("missing native viewport")
	}
	center := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2))
	if center.G != 255 || center.A != 255 {
		t.Fatal("subtitle layer is missing", center)
	}
	a.clearNativeSubtitles()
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
