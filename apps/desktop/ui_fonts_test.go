package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func renderFontSample(family string, sample string, size float32, weight int) *image.RGBA {
	tester := ui.NewTester(func(ctx *ui.Context) {
		ui.Column(ctx).Width(360).Height(56).Background(ui.Hex("#FFFFFF")).Padding(12).Children(func() {
			ui.Text(ctx, sample).Font(family).FontSize(size).FontWeight(weight).TextColor(ui.Hex("#18181B"))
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
