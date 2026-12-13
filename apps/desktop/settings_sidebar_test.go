package main

import (
	"fmt"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// A content-area click or a window focus change must not turn the selected
// settings item gray. Test the real dialog and its native sidebar in every
// category; the keyboard focus ring remains independent of the chosen item.
func TestSettingsSidebarKeepsAccentAcrossBlankClicks(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		for _, width := range []int{900, 1400} {
			for _, scale := range []float32{1, 1.5, 2} {
				t.Run(fmt.Sprintf("%s/%d/%g", language, width, scale), func(t *testing.T) {
					inLocale(t, language, func() {
						a := nativeForTest(t)
						a.settingsOpen = true
						tt := settled(a.view, int(float32(width)*scale), int(640*scale))
						tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
						labels := []string{locales.SettingsGeneral(), locales.SettingsRecognition(), locales.SettingsTranslation(), locales.SettingsTranslationRules(), locales.SettingsMcp(), locales.SettingsLanguageRoutes(), locales.SettingsAbout(), locales.SettingsStorage()}
						for _, dark := range []bool{false, true} {
							tt.SetDark(dark)
							for _, tab := range []int{0, 1, 5, 2, 3, 4, 7, 6} {
								if err := tt.Click(labels[tab]); err != nil {
									t.Fatal(err)
								}
								check := func() {
									t.Helper()
									if a.settingsTab != tab || !a.settingsOpen {
										t.Fatal("a blank click changed the settings category", tab, a.settingsTab)
									}
									var chosen ui.Rect
									found := false
									for _, node := range tt.AccessAll() {
										if node.Role == ui.RoleTab && node.Name == labels[tab] {
											chosen, found = node.Bounds, true
											break
										}
									}
									if !found {
										t.Fatal("missing settings tab role", labels[tab])
									}
									// Selected settings item uses a clean soft blue pill fill with no
									// left accent vertical stripe.
									pill := tt.Image().RGBAAt(int(chosen.X+chosen.W-8*scale), int(chosen.Y+chosen.H/2))
									edge := tt.Image().RGBAAt(int(chosen.X+1), int(chosen.Y+chosen.H/2))
									accent := ui.LightTheme().Accent
									panel := ui.Hex("#FFFFFF")
									if dark {
										panel = ui.Hex("#121215")
									}
									if pill.R == panel.R && pill.G == panel.G && pill.B == panel.B || pill.B <= pill.R {
										t.Fatal("selected settings item lost its blue pill tint", tab, dark, pill, chosen)
									}
									if edge.R == accent.R && edge.G == accent.G && edge.B == accent.B {
										t.Fatal("selected settings item must not draw a left accent stripe", tab, dark, edge, chosen)
									}
								}
								check()
								area, _ := tt.Find(locales.A11ySettingsContent())
								// The right end of the page heading is native blank
								// content, not another button or a sidebar item.
								tt.ClickAt(area.X+area.W-8*scale, area.Y+8*scale)
								check()
								for range 4 {
									tt.FrameOnce()
									check()
								}
								tt.SetFocused(false)
								check()
								tt.SetFocused(true)
								check()
							}
						}
					})
				})
			}
		}
	}
}
