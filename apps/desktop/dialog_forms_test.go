package main

import (
	"fmt"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// Check the bottom-most controls against the action row, not merely against
// the modal's rectangle: an overflowing form can otherwise hide behind its
// footer and still pass a coarse containment assertion.
func TestAllFormDialogsExposeCompleteContents(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, size := range [][2]int{{900, 640}, {1440, 1000}} {
				for _, scale := range []float32{1, 1.5, 2} {
					for _, dark := range []bool{false, true} {
						for _, name := range []string{"export", "compose", "compress", "audio", "stems", "find", "insert", "preset", "model"} {
							t.Run(fmt.Sprintf("%s/%s/%d/%g/dark%t", language, name, size[0], scale, dark), func(t *testing.T) {
								a := nativeForTest(t)
								var view func()
								var title, action string
								var fields []string
								switch name {
								case "export":
									a.exportOpen = true
									view, title, action = a.exportView, locales.MenuExportSubtitles(), locales.ExportConfirm()
									fields = []string{locales.OutputContent(), locales.OutputOrder(), locales.OutputPrimary(), locales.ExportFormat(), locales.ExportLines()}
								case "compose":
									a.composeOpen = true
									view, title, action = a.composeView, locales.ActionCompose(), locales.ComposeStart()
									fields = []string{locales.OutputContent(), locales.OutputOrder(), locales.OutputPrimary(), locales.ComposeMode(), locales.ComposeEncoder(), locales.ComposeQuality(), locales.ComposeCrfNote() + "\n" + locales.ComposeCrfRecommendation(), locales.ComposeAskPath()}
								case "stems":
									a.compressOpen, a.settings.MediaProcessMode = true, "stems"
									view, title, action = a.compressView, locales.ActionCompress(), locales.StemExport()
									fields = []string{locales.MediaProcessMode(), locales.StemTracks(), locales.StemModel(), locales.StemQuality(), locales.StemDevice(), locales.StemDereverb(), locales.ComposeAskPath()}
								case "compress", "audio":
									a.compressOpen = true
									view, title, action = a.compressView, locales.ActionCompress(), locales.CompressStart()
									fields = []string{locales.CompressFormat(), locales.ComposeEncoder(), locales.ComposeQuality(), locales.CompressAv1Note(), locales.ComposeAskPath()}
									if name == "audio" {
										a.settings.MediaProcessMode = "audio"
										action = locales.AudioExtractStart()
										fields = []string{locales.MediaProcessMode(), locales.CompressFormat(), locales.AudioExtractNote(), locales.ComposeAskPath()}
									}
								case "find":
									a.findReplace.open = true
									view, title, action = a.findReplaceView, locales.FindReplace(), locales.ReplaceAll()
									fields = []string{locales.FindText(), locales.ReplaceWith(), locales.FindMatchCase(), locales.FindLiteralHint()}
								case "insert":
									a.insertOpen, a.subtitleTab, a.insertEnd = true, 1, 2
									view, title, action = a.insertSubtitleView, locales.SubtitleInsertTitle(), locales.SubtitleInsertConfirm()
									fields = []string{locales.EditorStart(), locales.EditorEnd(), locales.TabSource(), locales.SubtitleTranslationOptional()}
								case "preset":
									a.presetDialog = "new"
									view, title, action = a.presetDialogView, locales.PresetSaveNew(), locales.PresetSaveConfirm()
									fields = []string{locales.PresetNameLabel()}
								case "model":
									a.modelOpen, a.modelSelection = true, a.settings.AsrModel
									view, action = a.modelManagerView, locales.ModelDownload()
									fields = []string{locales.A11yModelFolder(), locales.ModelCatalog(), locales.A11yModelState()}
								}
								show := false
								tt := newViewTester(t, func() {
									applyStudioTheme()
									if show {
										view()
									}
								}, float32(float32(size[0])*scale), float32(float32(size[1])*scale))
								tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
								tt.SetDark(dark)
								firstFrameSettled(t, tt, name, func() { show = true })
								checkDialogCorners(t, tt)
								button, found := tt.Find(action)
								if !found || button.Y+button.H > float32(size[1])*scale || button.X+button.W > float32(size[0])*scale {
									t.Fatal("dialog action is clipped", action, button)
								}
								for _, label := range fields {
									field, ok := tt.Find(label)
									if !ok || field.W <= 0 || field.H <= 0 || field.Y < 0 || field.Y+field.H > button.Y-8*scale {
										t.Errorf("form field is missing or behind footer: %s %v, action %v", label, field, button)
									}
								}
								if title != "" {
									insideRedesign(t, tt, title, append(fields, action)...)
								}
								if name == "compose" || name == "compress" || name == "audio" {
									previous := a.settings.ComposeAskPath
									if err := tt.Click(locales.ComposeAskPath()); err != nil || a.settings.ComposeAskPath == previous {
										t.Fatal("save prompt option is not operable", err)
									}
									loaded, err := settings.Load(a.dataRoot + "/settings.json")
									if err != nil || loaded.ComposeAskPath != a.settings.ComposeAskPath {
										t.Fatal("save prompt preference was not retained", err)
									}
								}
								if scale == 1 {
									captureRedesign(t, tt, fmt.Sprintf("form-%s-%s-%d-dark%t", name, language, size[0], dark))
								}
							})
						}
					}
				}
			}
		})
	}
}

func TestConfirmationCancelNeverChoosesDestructiveAction(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			open, chosen := true, -1
			tt := settled(t, func() {
				confirmationDialog(func(choice int) { chosen = choice }, &open, locales.ClearTitle(), locales.ClearBody(), locales.ActionCancel(), locales.ClearConfirm())
			}, 900, 640)
			visibleRedesign(t, tt, locales.ClearTitle(), locales.ActionCancel(), locales.ClearConfirm())
			checkDialogCorners(t, tt)
			captureRedesign(t, tt, "confirmation-"+language)
			tt.Key(0, ui.KeyEscape)
			if open || chosen != dialogDismissed {
				t.Fatal("Escape changed the document instead of cancelling", open, chosen)
			}
			open = true
			tt = settled(t, func() {
				confirmationDialog(func(choice int) { chosen = choice }, &open, locales.ClearTitle(), locales.ClearBody(), locales.ActionCancel(), locales.ClearConfirm())
			}, 900, 640)
			if err := tt.Click(locales.ActionCancel()); err != nil || open || chosen != 0 {
				t.Fatal("Cancel did not preserve the document", err, open, chosen)
			}
		})
	}
}
