package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

func hasSubpixelText(t *testing.T, view *ui.Tester, label string, scale float32) bool {
	t.Helper()
	bounds, ok := view.Find(label)
	if !ok {
		t.Fatalf("missing %s", label)
	}
	rendered := view.Image()
	for row := int(bounds.Y * scale); row < int((bounds.Y+bounds.H)*scale); row++ {
		for col := int(bounds.X * scale); col < int((bounds.X+bounds.W)*scale); col++ {
			pixel := rendered.RGBAAt(col, row)
			if pixel.R != pixel.G {
				return true
			}
		}
	}
	return false
}

func TestStudioOpaqueTextRendering(t *testing.T) {
	nativeForTest(t)
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 1.25, 1.5} {
			t.Run(fmt.Sprintf("dark=%t/scale=%g", dark, scale), func(t *testing.T) {
				var background s.Color
				view := newViewTester(t, func() {
					background = applyStudioTheme().chrome
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Start), s.Padding(8), s.Gap(8)).Children(func() {
						ui.Text("Reference III").Style(s.FontWeight(500))
						quietIconButton("Command III", "languages")
						subtitleMenuTool("Subtitle III", "languages", subtitleToolbarLayout{}, func() []menuCommand { return nil })
					})
				}, 200, 132)
				view.SetDark(dark)
				view.SetScale(scale)
				view.Frame()
				rendered := view.Image()
				saveZoomedFontSample(t, os.Getenv("ONESUB_FONT_REVIEW_DIR"), fmt.Sprintf("studio-%t-%g.png", dark, scale), rendered, 4)
				if got := rendered.RGBAAt(0, 0); got.A != 255 || got.R != background.R || got.G != background.G || got.B != background.B {
					t.Errorf("window root = %v, want solid studio background %v", got, background)
				}
				if !hasSubpixelText(t, view, "Reference III", scale) {
					t.Skip("system text rendering does not provide ClearType")
				}
				for _, label := range []string{"Command III", "Subtitle III"} {
					if !hasSubpixelText(t, view, label, scale) {
						t.Errorf("%s fell back to grayscale on a solid background", label)
					}
				}
			})
		}
	}
}

func TestExpandedToastTextRendering(t *testing.T) {
	app := nativeForTest(t)
	app.notifyInfo("First toast")
	app.notifyInfo("Second toast")
	view := settled(t, func() {
		applyStudioTheme()
		ui.Text("Reference")
		app.toastHostView()
	}, 420, 240)
	view.Advance(time.Second)
	front, ok := view.Find("Second toast")
	if !ok {
		t.Fatal("missing front toast")
	}
	view.MoveTo(ui.Point{X: front.X + 5, Y: front.Y + 5})
	view.Advance(time.Second)
	saveZoomedFontSample(t, os.Getenv("ONESUB_FONT_REVIEW_DIR"), "toasts.png", view.Image(), 2)
	older, ok := view.Find("First toast")
	if !ok || older.Y+older.H >= front.Y {
		t.Fatalf("toasts did not expand: %v / %v", older, front)
	}
	if hasSubpixelText(t, view, "Reference", 1) {
		for _, label := range []string{"First toast", "Second toast"} {
			if !hasSubpixelText(t, view, label, 1) {
				t.Errorf("%s fell back to grayscale after expansion", label)
			}
		}
	}
}

func TestDisabledMenuUsesSingleDisabledColor(t *testing.T) {
	var disabled s.Color
	view := settled(t, func() {
		applyStudioTheme()
		disabled = lobeTheme.TokensOf().TextDisabled
		lobeMenuButton("Open", "", false, func() []menuCommand {
			return []menuCommand{{Label: "Unavailable MMM", Disabled: true}, {Label: "Available"}}
		})
	}, 320, 200)
	if err := view.Click("Open"); err != nil {
		t.Fatal(err)
	}
	view.Advance(time.Second)
	bounds, ok := view.Find("Unavailable MMM")
	if !ok {
		t.Fatal("missing disabled menu item")
	}
	rendered := view.Image()
	saveZoomedFontSample(t, os.Getenv("ONESUB_FONT_REVIEW_DIR"), "disabled-menu.png", rendered, 3)
	darkest := uint8(255)
	for row := int(bounds.Y) + 3; row < int(bounds.Y+bounds.H)-3; row++ {
		for col := int(bounds.X) + 5; col < int(bounds.X+bounds.W)-5; col++ {
			darkest = min(darkest, rendered.RGBAAt(col, row).G)
		}
	}
	if darkest > disabled.G+12 {
		t.Errorf("disabled text faded beyond its theme color: darkest green = %d, theme = %d", darkest, disabled.G)
	}
}

func renderFontSample(family string, sample string, size float32, weight int) *image.RGBA {
	tester := ui.NewTester(func() {
		ui.Column().Style(s.Width(360), s.Height(56), s.Background(s.Hex("#FFFFFF")), s.Padding(12)).Children(func() {
			ui.Text(sample).Style(s.Font(family), s.FontSize(size), s.FontWeight(s.Weight(weight)), s.TextColor(s.Hex("#18181B")))
		})
	}, 360, 56)
	tester.Frame()
	src := tester.Image()
	copyImg := image.NewRGBA(src.Bounds())
	copy(copyImg.Pix, src.Pix)
	return copyImg
}

func saveZoomedFontSample(t *testing.T, dir string, filename string, img *image.RGBA, zoom int) {
	t.Helper()
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	bounds := img.Bounds()
	zoomed := image.NewRGBA(image.Rect(0, 0, bounds.Dx()*zoom, bounds.Dy()*zoom))
	for row := 0; row < bounds.Dy(); row++ {
		for col := 0; col < bounds.Dx(); col++ {
			offset := img.PixOffset(bounds.Min.X+col, bounds.Min.Y+row)
			red, green, blue, alpha := img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2], img.Pix[offset+3]
			for dy := 0; dy < zoom; dy++ {
				for dx := 0; dx < zoom; dx++ {
					dst := zoomed.PixOffset(col*zoom+dx, row*zoom+dy)
					zoomed.Pix[dst] = red
					zoomed.Pix[dst+1] = green
					zoomed.Pix[dst+2] = blue
					zoomed.Pix[dst+3] = alpha
				}
			}
		}
	}
	file, err := os.Create(filepath.Join(dir, filename))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, zoomed); err != nil {
		t.Fatal(err)
	}
}

func TestBundledStaticFontsRenderTrueSemiBoldWithoutSyntheticBold(t *testing.T) {
	reviewDir := os.Getenv("ONESUB_FONT_REVIEW_DIR")
	families := []struct {
		prefix string
		sample string
	}{
		{prefix: "GoogleSans-Latin", sample: "OneSub FreeType ITLHEF"},
		{prefix: "GoogleSansCode-Digits", sample: "0123456789"},
		{prefix: "GoogleSansCode-Mono", sample: "01:23:45.678 ITLHEF"},
	}

	for _, entry := range families {
		t.Run(entry.prefix, func(t *testing.T) {
			fullFamily := "OneSubTest-" + entry.prefix + "-Full"
			soloFamily := "OneSubTest-" + entry.prefix + "-Solo"

			for _, weightName := range []string{"Regular", "Medium", "SemiBold", "Bold"} {
				data, err := fontFiles.ReadFile("fonts/" + entry.prefix + "-" + weightName + ".ttf")
				if err != nil {
					t.Fatal(err)
				}
				if err := ui.RegisterFont(data, fullFamily); err != nil {
					t.Fatal(err)
				}
				if weightName == "SemiBold" {
					if err := ui.RegisterFont(data, soloFamily); err != nil {
						t.Fatal(err)
					}
				}
			}

			for _, size := range []float32{16, 17, 24} {
				fullImg := renderFontSample(fullFamily, entry.sample, size, 600)
				soloImg := renderFontSample(soloFamily, entry.sample, size, 400)
				saveZoomedFontSample(t, reviewDir, fmt.Sprintf("%s-full-600-%gpx.png", entry.prefix, size), fullImg, 4)
				saveZoomedFontSample(t, reviewDir, fmt.Sprintf("%s-solo-400-%gpx.png", entry.prefix, size), soloImg, 4)
				if !bytes.Equal(fullImg.Pix, soloImg.Pix) {
					t.Errorf("%s at %gpx: full family weight=600 pixels differ from isolated SemiBold weight=400 (synthetic bold or wrong face)", entry.prefix, size)
				}
			}

			weights := []int{400, 500, 600, 700}
			renders := make([]*image.RGBA, len(weights))
			for idx, weight := range weights {
				renders[idx] = renderFontSample(fullFamily, entry.sample, 18, weight)
				saveZoomedFontSample(t, reviewDir, fmt.Sprintf("%s-full-%d-18px.png", entry.prefix, weight), renders[idx], 4)
			}
			for first := 0; first < len(weights); first++ {
				for second := first + 1; second < len(weights); second++ {
					if bytes.Equal(renders[first].Pix, renders[second].Pix) {
						t.Errorf("%s at 18px: weight %d and weight %d rendered identically", entry.prefix, weights[first], weights[second])
					}
				}
			}
		})
	}
}
