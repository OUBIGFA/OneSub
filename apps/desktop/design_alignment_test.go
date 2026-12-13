package main

import (
	"fmt"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestDesignAlignment(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, width := range []int{900, 1440} {
				t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
					app := nativeForTest(t)
					app.settingsOpen = true
					view := settled(func(c *ui.Context) {
						applyStudioTheme(c)
						app.settingsView(c)
					}, width, 840)
					for _, dark := range []bool{false, true} {
						view.SetDark(dark)
						view.Frame()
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
				view := settled(func(c *ui.Context) {
					applyStudioTheme(c)
					app.compressView(c)
				}, 1360, 768)
				for _, pair := range [][2]string{{locales.MediaProcessMode(), locales.CompressFormat()}, {locales.ComposeEncoder(), locales.ComposeQuality()}} {
					first, okFirst := view.Find(pair[0])
					second, okSecond := view.Find(pair[1])
					if !okFirst || !okSecond || first.Y != second.Y || first.X+first.W > second.X {
						t.Errorf("related controls %q do not share a row: %v / %v", pair, first, second)
					}
				}
				visibleRedesign(t, view, locales.MediaProcessMode(), locales.ComposeQuality(), locales.ActionCancel(), locales.CompressStart())
				captureRedesign(t, view, "media-"+language)
			})
			t.Run(language+"/speakers", func(t *testing.T) {
				app := nativeForTest(t)
				app.settings.SpeakerCount = 3
				view := settled(app.recognizeTab, 720, 1200)
				for _, enabled := range []bool{false, true, false} {
					if app.settings.Diarize != enabled {
						if err := view.Click(locales.SpeakerAnnotate()); err != nil {
							t.Fatal(err)
						}
					}
					if app.settings.Diarize != enabled || view.HasText(locales.SpeakerCount()) != enabled || view.HasText(locales.SpeakerDownload()) != enabled || app.settings.SpeakerCount != 3 || !view.HasText(locales.SpeakerShow()) {
						t.Fatalf("unexpected analysis or output options, enabled=%t", enabled)
					}
				}
			})
		})
	}
}
