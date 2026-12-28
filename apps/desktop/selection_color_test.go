package main

import (
	"fmt"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Check both the blue backing and white glyphs, including secondary columns.
func assertSelectedText(t *testing.T, tt *ui.Tester, dark bool, labels ...string) {
	t.Helper()
	rowBg := ui.LightTheme().Accent
	for _, label := range labels {
		r, ok := tt.Find(label)
		if !ok {
			t.Errorf("selected text is missing: %q", label)
			continue
		}
		var ink, blue bool
		pixels := tt.Image()
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				p := pixels.RGBAAt(x, y)
				blue = blue || p.R == rowBg.R && p.G == rowBg.G && p.B == rowBg.B
				ink = ink || p.R >= 210 && p.G >= 220 && p.B >= 240
			}
		}
		if !ink || !blue {
			t.Errorf("selected row dark=%t %q: white ink=%t blue background=%t", dark, label, ink, blue)
		}
	}
}

func TestTranslationSelectionKeepsEveryColumnReadable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 1.5, 2} {
			t.Run(fmt.Sprintf("dark%t/%g", dark, scale), func(t *testing.T) {
				a := nativeForTest(t)
				a.translationLive = newTranslationLive()
				live := a.translationLive
				live.stage, live.total, live.thinking = "translate", 2, "Working"
				live.units = []subtitle.Cue{
					{ID: "first", Text: "First source", StartMs: 1250, EndMs: 3000},
					{ID: "second", Text: "Second source", StartMs: 4500, EndMs: 7000},
				}
				live.texts[0], live.final[0] = "已完成译文", true
				live.texts[1] = "正在生成的译文"
				tt := settled(t, func() {
					applyStudioTheme()
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.translationProgressView() })
				}, int(900*scale), int(400*scale))
				tt.SetDark(dark)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				for _, stopped := range []string{"", "Interrupted"} {
					live.stopped = stopped
					for _, index := range []int{0, 1} {
						a.query = ""
						publishTestEdit(tt)
						tt.Frame()
						if err := tt.Click(live.units[index].Text); err != nil {
							t.Fatal(err)
						}
						if live.selected != index {
							t.Fatal("row selection did not reach the live translation", live.selected)
						}
						assertSelectedText(t, tt, dark, fmt.Sprint(index+1), stamp(float64(live.units[index].StartMs)/1000), live.units[index].Text, live.texts[index])
					}
					// The selected canonical cue is now visible row zero. Selection
					// styling must follow the filtered native row, not its old index.
					a.query = "Second source"
					publishTestEdit(tt)
					tt.Frame()
					assertSelectedText(t, tt, dark, "2", "00:00:04.500", "Second source", live.texts[1])
				}
			})
		}
	}
}

func TestRetranslationSelectionKeepsSecondaryTextReadable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := checkedReviewApp(t)
			r := a.retranslation
			r.rows[0].result = &retranslationResult{text: "A translated candidate", valid: true}
			var mutedInk, accentInk s.Color
			tt := settled(t, func() {
				c := ui.Current()
				applyStudioTheme()
				mutedInk = ui.Current().Theme().TextMuted
				accentInk = downloadedInk(c.Theme())
				a.retranslationView()
			}, 1600, 1000)
			tt.SetDark(dark)
			if err := tt.Click("First source"); err != nil {
				t.Fatal(err)
			}
			// This comparison list uses a soft tint with muted secondary text,
			// neutral capsules and accent candidate capsules. Check actual glyph
			// ink against each element's expected high-contrast foreground.
			checks := []struct {
				label string
				color s.Color
			}{
				{"00:00:00.000", mutedInk},
				{r.rows[0].status(), accentInk},
				{locales.TabSource(), mutedInk},
				{locales.RetranslateCandidate(), mutedInk},
				{locales.RetranslateExisting(), mutedInk},
				{"原有人工译文", mutedInk},
			}
			for _, check := range checks {
				label, foreground := check.label, check.color
				box, ok := tt.Find(label)
				if !ok {
					t.Fatal("secondary text is missing", label)
				}
				ink := 0
				pixels := tt.Image()
				for y := int(box.Y); y < int(box.Y+box.H); y++ {
					for x := int(box.X); x < int(box.X+box.W); x++ {
						p := pixels.RGBAAt(x, y)
						dr, dg, db := int(p.R)-int(foreground.R), int(p.G)-int(foreground.G), int(p.B)-int(foreground.B)
						if dr*dr+dg*dg+db*db < 144 {
							ink++
						}
					}
				}
				if ink == 0 {
					t.Fatal("secondary text lost its readable foreground", label)
				}
			}
		})
	}
}
