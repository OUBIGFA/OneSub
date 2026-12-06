package subtitlerender

import (
	"bytes"
	"context"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

// Vector ASS isolates timing, layering and alpha from installed font choices.
const vectorASS = `[Script Info]
ScriptType: v4.00+
PlayResX: 320
PlayResY: 180
[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,Arial,20,&H000000FF,&H000000FF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,0,0,7,0,0,0,1
[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,{\an7\pos(20,20)\p1}m 0 0 l 40 0 40 20 0 20
`

func TestNativeASSFrameTimingAndResize(t *testing.T) {
	ffmpeg := os.Getenv("ONESUB_FFMPEG")
	if ffmpeg == "" {
		t.Fatal("ONESUB_FFMPEG must identify the prepared media runtime")
	}
	r, err := Open(context.Background(), filepath.Dir(ffmpeg), styles.Document{ASS: vectorASS})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	before, _, err := r.Render(0, 320, 180)
	if err != nil || before == nil || before.RGBAAt(30, 30).A != 0 {
		t.Fatal("subtitle before its event", err)
	}
	frame, changed, err := r.Render(1250, 320, 180)
	if err != nil || !changed {
		t.Fatal("active subtitle missing", changed, err)
	}
	if got := frame.RGBAAt(30, 30); got != (color.RGBA{R: 255, A: 255}) {
		t.Fatal("ASS color/placement", got)
	}
	if _, changed, err = r.Render(1250, 320, 180); err != nil || changed {
		t.Fatal("unchanged frame rebuilt", changed, err)
	}
	large, changed, err := r.Render(1250, 640, 360)
	if err != nil || !changed || large.RGBAAt(60, 60).R != 255 {
		t.Fatal("resize lost subtitle", err)
	}
	after, _, err := r.Render(2100, 640, 360)
	if err != nil || after.RGBAAt(60, 60).A != 0 {
		t.Fatal("expired subtitle remains", err)
	}
	r.Close()
	if _, _, err := r.Render(1250, 320, 180); err == nil {
		t.Fatal("closed renderer accepted a frame")
	}
}

func TestNativeASSRejectsChangedFont(t *testing.T) {
	doc := styles.Document{ASS: vectorASS}
	doc.Fonts = append(doc.Fonts, struct {
		Name   string `json:"name"`
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	}{Name: "test", Path: filepath.Join(t.TempDir(), "font.ttf"), SHA256: "wrong"})
	if err := os.WriteFile(doc.Fonts[0].Path, []byte("changed font"), 0600); err != nil {
		t.Fatal(err)
	}
	if r, err := Open(context.Background(), filepath.Dir(os.Getenv("ONESUB_FFMPEG")), doc); err == nil {
		r.Close()
		t.Fatal("changed font accepted")
	}
}

func TestNativeASSMatchesFFmpegAlphaComposition(t *testing.T) {
	ffmpeg := os.Getenv("ONESUB_FFMPEG")
	doc := styles.Document{ASS: strings.Replace(vectorASS, "ScriptType: v4.00+", "ScriptType: v4.00+\nYCbCr Matrix: PC.709", 1) + "Dialogue: 1,0:00:01.00,0:00:02.00,Default,,0,0,0,,{\\an7\\pos(30,25)\\1c&HFF0000&\\1a&H80&\\p1}m 0 0 l 40 0 40 20 0 20\n"}
	r, err := Open(context.Background(), filepath.Dir(ffmpeg), doc)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	frame, _, err := r.Render(1250, 320, 180)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "subtitle.ass"), []byte(doc.ASS), 0600); err != nil {
		t.Fatal(err)
	}
	// Keep both sides in RGBA: video color-space/range conversion belongs to
	// the encoder and is separate from libass's ordered alpha composition.
	cmd := jobs.CommandContext(context.Background(), ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=black:s=320x180:r=4:d=2,format=rgba", "-vf", "ass=subtitle.ass,select='eq(n,5)'", "-frames:v", "1", "-pix_fmt", "rgba", "-f", "rawvideo", "pipe:1")
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pixels, err := cmd.Output()
	if err != nil {
		t.Fatalf("compose: %v %s", err, stderr.String())
	}
	if len(pixels) != 320*180*4 {
		t.Fatal("short composed frame", len(pixels))
	}
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			p := frame.RGBAAt(x, y)
			i := (y*320 + x) * 4
			for channel, got := range []byte{p.R, p.G, p.B} {
				delta := int(got) - int(pixels[i+channel])
				if delta < -1 || delta > 1 {
					t.Fatal("native preview differs from FFmpeg", x, y, channel, got, pixels[i+channel])
				}
			}
		}
	}
	// A document replacement creates its own libass track; clearing must not
	// reuse any event or glyph cache from the previous render.
	empty := doc
	empty.ASS = strings.Split(doc.ASS, "Dialogue:")[0]
	blank, err := Open(context.Background(), filepath.Dir(ffmpeg), empty)
	if err != nil {
		t.Fatal(err)
	}
	defer blank.Close()
	image, _, err := blank.Render(1250, 320, 180)
	if err != nil || image.RGBAAt(35, 30).A != 0 {
		t.Fatal("replaced document kept old subtitle", err)
	}
}

func TestNativeASSSmartSubFontAndEditedText(t *testing.T) {
	client := styles.Client{Executable: os.Getenv("ONESUB_STYLE_WORKER"), Scratch: t.TempDir()}
	if client.Executable == "" {
		t.Fatal("use the prepared SmartSub worker")
	}
	catalog, err := client.Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var previous []byte
	for _, text := range []string{"字幕预览", "修改后的字幕"} {
		doc, err := client.Build(context.Background(), []subtitle.Cue{{ID: "cue", Text: text, StartMs: 0, EndMs: 2000}}, catalog.DefaultStyle, 16.0/9)
		if err != nil {
			t.Fatal(err)
		}
		if len(doc.Fonts) == 0 {
			t.Fatal("SmartSub returned no resolved font")
		}
		r, err := Open(context.Background(), filepath.Dir(os.Getenv("ONESUB_FFMPEG")), doc)
		if err != nil {
			t.Fatal(err)
		}
		frame, _, err := r.Render(500, 640, 360)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		visible := false
		for i := 3; i < len(frame.Pix); i += 4 {
			if frame.Pix[i] != 0 {
				visible = true
				break
			}
		}
		if !visible {
			t.Fatal("resolved Chinese font did not render")
		}
		if bytes.Equal(previous, frame.Pix) {
			t.Fatal("edited text retained the previous preview")
		}
		previous = frame.Pix
	}
}
