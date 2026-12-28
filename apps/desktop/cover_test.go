package main

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// A cover fills the platform size with the background and draws the title
// with the shared text engine; the preview shades what the platform hides.
func TestCoverRendersTitleOverBackgroundAtPlatformSize(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires the media runtime with libass")
	}
	bg := image.NewRGBA(image.Rect(0, 0, 320, 180))
	draw.Draw(bg, bg.Bounds(), image.NewUniform(color.RGBA{200, 0, 0, 255}), image.Point{}, draw.Src)
	for _, plat := range coverPlatforms {
		img, err := renderCover(context.Background(), filepath.Dir(ff), bg, plat.w, plat.h, coverText{title: "OneSub 教程", position: 1, color: "#FFFFFF", size: 0.12})
		if err != nil {
			t.Fatal(err)
		}
		if img.Rect.Dx() != plat.w || img.Rect.Dy() != plat.h {
			t.Fatal("wrong cover size", plat.id, img.Rect)
		}
		if c := img.RGBAAt(2, 2); c.R < 180 || c.G > 40 {
			t.Fatal("the background does not fill the cover", plat.id, c)
		}
		white := 0
		for y := plat.h / 3; y < plat.h*2/3; y++ {
			for x := 0; x < plat.w; x++ {
				if c := img.RGBAAt(x, y); c.R > 240 && c.G > 240 && c.B > 240 {
					white++
				}
			}
		}
		if white < 200 {
			t.Fatal("the title was not drawn", plat.id, white)
		}
		before := img.RGBAAt(plat.w-2, plat.h-2)
		shadeZones(img, plat.zones)
		if plat.id == "youtube" && img.RGBAAt(plat.w-2, plat.h-2) == before {
			t.Fatal("the hidden zone was not shaded")
		}
	}
}

// Using the cover as an intro puts a one-second still before everything and
// moves every track one second later, as one undo step.
func TestCoverIntroMovesTheTimelineAsOneStep(t *testing.T) {
	app := nativeForTest(t)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
	view := settled(t, app.view, 1440, 960)
	studio := &app.production
	studio.addMarker(3 * time.Second)
	depth := len(studio.undo)
	info := media.Info{Streams: []media.Stream{{CodecType: "video", Width: 1280, Height: 720, PixFmt: "argb"}}}
	info.Format.Duration = "600"
	studio.insertIntro(filepath.Join(t.TempDir(), "cover.mov"), locales.StudioCover(), info, time.Second)
	publishTestEdit(view)
	view.Frame()
	n := studio.node(studio.sequence)
	if studio.end() != 13*time.Second || len(studio.undo) != depth+1 || n.Markers[0].At != 4000 {
		t.Fatal("the intro did not move the timeline", studio.end(), len(studio.undo)-depth, n.Markers)
	}
	studio.history(false)
	if studio.end() != 12*time.Second {
		t.Fatal("one undo did not remove the intro")
	}
}

// The cover dialog offers the platforms, text, background and AI options.
func TestCoverDialogLaysOutItsControls(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			app := nativeForTest(t)
			app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
			view := settled(t, app.view, 1440, 960)
			view.SetPreferences(ui.Preferences{ReduceMotion: true})
			app.ffmpeg = os.Getenv("ONESUB_FFMPEG")
			app.production.cover = coverState{open: true, title: "OneSub 教程", subtitle: "三分钟上手", size: 0.11, position: 1, color: "#FFFFFF"}
			view.Advance(time.Second)
			for _, label := range []string{locales.StudioCoverPlatform(), locales.StudioCoverExport(), locales.StudioCoverIntro(), locales.StudioCoverGenerate()} {
				if _, ok := view.Find(label); !ok {
					t.Fatalf("%s: %q is missing", lang, label)
				}
			}
			captureRedesign(t, view, "studio-cover-"+lang)
		})
	}
}
