package main

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

// A picture becomes a transparent still clip. Over V1, its transparent half
// shows the picture below and its opaque half covers it, in the export and
// in the live program monitor alike.
func TestStillPicturesKeepTransparencyInExportAndPreview(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires media tools")
	}
	ctx := context.Background()
	dir := t.TempDir()
	picture := image.NewRGBA(image.Rect(0, 0, 64, 36))
	for y := range 36 {
		for x := 32; x < 64; x++ {
			picture.SetRGBA(x, y, color.RGBA{0, 0, 255, 255})
		}
	}
	png := filepath.Join(dir, "half.png")
	if err := savePNG(png, picture); err != nil {
		t.Fatal(err)
	}
	clip, err := stillClip(ctx, ff, filepath.Join(dir, "stills"), png)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := stillClip(ctx, ff, filepath.Join(dir, "stills"), png); again != clip {
		t.Fatal("an unchanged picture was converted again")
	}
	s := mcpServer{tools: toolset{ffmpeg: ff, dataRoot: dir}}
	info, err := media.Probe(ctx, s.probePath(), clip)
	if err != nil || !hasAlpha(info) || info.DurationMs() < stillSeconds*1000-1000 {
		t.Fatal("the still clip lost its alpha or length", err, info.Streams)
	}
	red := filepath.Join(dir, "red.mp4")
	if b, err := jobs.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "color=red:s=64x36:r=30:d=1", "-c:v", "libx264", "-pix_fmt", "yuv420p", red).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	n := flowNode{ID: "seq", Kind: "sequence", Inputs: []string{"red", "still"}, Clips: []sequenceClip{
		{Source: 0, Track: 1, Length: 1000},
		{Source: 1, Track: 0, Length: 1000},
	}}
	in := workflowInput{Nodes: []flowNode{{ID: "red", Kind: "media", Path: red}, {ID: "still", Kind: "media", Path: clip}, n}, Targets: []string{"seq"}, OutputDir: dir, Execute: true}
	_, out, err := s.runWorkflow(ctx, nil, in)
	if err != nil {
		t.Fatal(err)
	}
	pixel := func(x string) []byte {
		b, err := jobs.CommandContext(ctx, ff, "-v", "error", "-ss", "0.5", "-i", out.Files["seq"], "-frames:v", "1", "-vf", "crop=4:4:"+x+":16,scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
		if err != nil || len(b) != 3 {
			t.Fatal(err, b)
		}
		return b
	}
	if left, right := pixel("8"), pixel("52"); left[0] < 180 || left[2] > 80 || right[2] < 180 || right[0] > 80 {
		t.Fatalf("export: transparent half %v, opaque half %v", left, right)
	}
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	frames := make(chan programPicture, 1)
	clips := []programClip{
		{path: red, track: 1, length: time.Second, opacity: 1, opacitySet: true},
		{path: clip, track: 0, length: time.Second, opacity: 1, opacitySet: true, alpha: true},
	}
	go renderProgram(pctx, ff, clips, 64, 36, "", sequenceAdjust{}, frameRate(30), 2, 4, make(chan *image.RGBA), frames, func() {})
	select {
	case pic := <-frames:
		if l, r := pic.img.RGBAAt(8, 18), pic.img.RGBAAt(52, 18); l.R < 180 || l.B > 80 || r.B < 180 || r.R > 80 {
			t.Fatalf("preview: transparent half %+v, opaque half %+v", l, r)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("timeout waiting for the preview frame")
	}
}

// Emoji and line icons become transparent pictures: the corners stay clear
// and the middle holds the sticker in colour.
func TestStickerPicturesAreTransparent(t *testing.T) {
	emoji := emojiImage("🔥", 128)
	if emoji.RGBAAt(2, 2).A != 0 {
		t.Fatal("the emoji corner is not transparent", emoji.RGBAAt(2, 2))
	}
	coloured := false
	for y := 32; y < 96 && !coloured; y++ {
		for x := 32; x < 96; x++ {
			if c := emoji.RGBAAt(x, y); c.A == 255 && c.R > 200 && c.B < 120 {
				coloured = true
				break
			}
		}
	}
	if !coloured {
		t.Fatal("the emoji lost its colour")
	}
	icon := iconImage(lucide.Star(), 128, color.NRGBA{255, 214, 10, 255})
	drawn := false
	for y := range 128 {
		drawn = drawn || icon.RGBAAt(64, y).A == 255
	}
	if icon.RGBAAt(2, 2).A != 0 || !drawn {
		t.Fatal("the icon is not drawn on a transparent square")
	}
}

// The title library switches to a searchable sticker grid of emoji and
// line icons with an icon colour.
func TestStickerLibrarySearchesEmojiAndIcons(t *testing.T) {
	app := nativeForTest(t)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
	view := settled(t, app.view, 1440, 960)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	app.production.libraryTab = 2
	publishTestEdit(view)
	view.Frame()
	if err := view.Click(locales.StudioStickers()); err != nil {
		t.Fatal(err)
	}
	view.Advance(time.Second)
	if _, ok := view.Find(locales.StudioAddStickerNamed("🔥")); !ok {
		t.Fatal("the emoji stickers are missing")
	}
	if _, ok := view.Find(locales.StudioAddStickerNamed("rocket")); !ok {
		t.Fatal("the icon stickers are missing")
	}
	captureRedesign(t, view, "studio-stickers")
	app.production.stickers.query = "fire"
	publishTestEdit(view)
	view.Frame()
	if _, ok := view.Find(locales.StudioAddStickerNamed("🔥")); !ok {
		t.Fatal("search lost a matching sticker")
	}
	if _, ok := view.Find(locales.StudioAddStickerNamed("rocket")); ok {
		t.Fatal("search kept a sticker that does not match")
	}
}
