package main

import (
	"fmt"
	"image"
	"math"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// Check the composited pixels. The dialog can have a radius while a full-width
// child paints a square over the corners, just inside the one-DIP border.
func checkDialogCorners(t *testing.T, view *ui.Tester) {
	t.Helper()
	for _, node := range view.AccessAll() {
		if node.Role != ui.RoleDialog {
			continue
		}
		r := node.Bounds
		left, top := int(math.Round(float64(r.X))), int(math.Round(float64(r.Y)))
		right, bottom := left+int(math.Round(float64(r.W)))-1, top+int(math.Round(float64(r.H)))-1
		img := view.Image()
		backdrop := img.RGBAAt(left-2, top-2)
		if img.RGBAAt((left+right)/2, top+2) == backdrop {
			t.Fatal("dialog surface missing", r)
		}
		for _, p := range []image.Point{
			{left + 1, top + 1}, {right - 1, top + 1},
			{left + 1, bottom - 1}, {right - 1, bottom - 1},
		} {
			if got := img.RGBAAt(p.X, p.Y); got != backdrop {
				t.Errorf("dialog %q paints over rounded corner at %v: got %v, want backdrop %v", node.Name, p, got, backdrop)
			}
		}
		return
	}
	t.Fatal("missing dialog")
}

func TestDesignAlignment(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, width := range []int{900, 1440} {
				t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
					app := nativeForTest(t)
					app.settingsOpen = true
					view := settled(t, func() {
						applyStudioTheme()
						app.settingsView()
					}, width, 840)
					for _, dark := range []bool{false, true} {
						view.SetDark(dark)
						view.Frame()
						checkDialogCorners(t, view)
						sections := map[string]ui.Rect{}
						for _, node := range view.AccessAll() {
							if node.Role == ui.RoleHeading {
								sections[node.Name] = node.Bounds
								level := 2
								if node.Name == locales.SettingsTitle() {
									level = 1
								}
								if node.Level != level {
									t.Errorf("heading %q has level %d, want %d", node.Name, node.Level, level)
								}
							}
						}
						for _, name := range []string{locales.SettingsTitle(), locales.SettingsInterface(), locales.SettingsPlayback()} {
							if _, found := sections[name]; !found {
								t.Errorf("missing settings heading: %s", name)
							}
						}
						first, second := sections[locales.SettingsInterface()], sections[locales.SettingsPlayback()]
						// Groups stack in one column at every width, so each
						// group reads as its heading and its own rows.
						if first.X != second.X || first.Y+first.H >= second.Y {
							t.Errorf("settings groups have the wrong reading order: %v / %v", first, second)
						}
						visibleRedesign(t, view, locales.SettingsLanguage(), locales.SettingsDoubleClick(), locales.ActionClose())
						captureRedesign(t, view, fmt.Sprintf("settings-%s-%d-dark%t", language, width, dark))
					}
				})
			}
			t.Run(language+"/media", func(t *testing.T) {
				app := nativeForTest(t)
				app.compressOpen = true
				view := settled(t, func() {
					applyStudioTheme()
					app.compressView()
				}, 1360, 768)
				for _, pair := range [][2]string{{locales.MediaProcessMode(), locales.CompressFormat()}, {locales.ComposeEncoder(), locales.ComposeQuality()}} {
					first, okFirst := view.Find(pair[0])
					second, okSecond := view.Find(pair[1])
					if !okFirst || !okSecond || first.Y != second.Y || first.X+first.W > second.X {
						t.Errorf("related controls %q do not share a row: %v / %v", pair, first, second)
					}
				}
				visibleRedesign(t, view, locales.MediaProcessMode(), locales.ComposeQuality(), locales.ActionCancel(), locales.CompressStart())
				checkDialogCorners(t, view)
				captureRedesign(t, view, "media-"+language)
			})
			t.Run(language+"/speakers", func(t *testing.T) {
				app := nativeForTest(t)
				app.settings.SpeakerCount = 3
				view := settled(t, app.recognizeTab, 720, 1200)
				for _, enabled := range []bool{false, true, false} {
					if app.settings.Diarize != enabled {
						if err := view.Click(locales.SpeakerAnnotate()); err != nil {
							t.Fatal(err)
						}
					}
					if app.settings.Diarize != enabled || view.HasText(locales.SpeakerCount()) != enabled || view.HasText(locales.SpeakerDownload()) || view.HasText(locales.ModelManageTitle()) != enabled || app.settings.SpeakerCount != 3 || !view.HasText(locales.SpeakerShow()) {
						t.Fatalf("unexpected analysis or output options, enabled=%t", enabled)
					}
				}
			})
		})
	}
}
