package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// oneBotTab is the settings page of OneBot.
const oneBotTab = 9

// oneBotSettings chooses OneBot's model service and model from the shared
// model services, and how it works.
func (a *NativeApp) oneBotSettings() {
	settingsPage(func() {
		settingsGroup(locales.OneBotSettingsModel(), func() {
			settingsListSurface(func() {
				settingsRow(locales.OneBotProvider(), func() ui.Element {
					options := append([]option{{"", locales.OneBotFollowTranslation()}}, a.providerOptions()...)
					selected := a.settings.OneBotProvider
					return idSelect(&selected, options).Label(locales.OneBotProvider()).OnChange(viewAction(func() {
						a.setOneBotProvider(selected)
					}))
				})
				settingsRowLast(locales.OneBotModel(), func() ui.Element {
					if a.settings.OneBotProvider == "" {
						// The translation model is chosen in the translation
						// workspace; this row only names it.
						model := a.settings.ProviderModel
						return idSelect(&model, a.keptModelOptions(a.settings.ActiveProvider, model), locales.TranslationModelPlaceholder()).Label(locales.OneBotModel()).Disabled(true)
					}
					return idSelect(&a.settings.OneBotModel, a.keptModelOptions(a.settings.OneBotProvider, a.settings.OneBotModel), locales.TranslationModelPlaceholder()).Label(locales.OneBotModel()).OnChange(viewAction(a.saveSettings))
				})
			})
			muted(locales.OneBotModelHint()).Style(s.FontSize(em(captionSize)), s.Wrap(true))
		})
		settingsGroup(locales.OneBotSettingsBehavior(), func() {
			settingsListSurface(func() {
				settingsSwitchRow(&a.settings.OneBotAutoApply, locales.OneBotAutoApply()).Tooltip(locales.OneBotAutoApplyHint()).OnChange(viewAction(a.saveSettings))
				ui.Divider().Style(s.Background(studioColors().hairline.Alpha(0.72)))
				settingsRowLast(locales.OneBotThinking(), func() ui.Element {
					options := []option{{"", locales.OneBotThinkingDefault()}, {"low", locales.OneBotThinkingLow()}, {"medium", locales.OneBotThinkingMedium()}, {"high", locales.OneBotThinkingHigh()}}
					return idSelect(&a.settings.OneBotThinking, options).Label(locales.OneBotThinking()).Tooltip(locales.OneBotThinkingHint()).OnChange(viewAction(a.saveSettings))
				})
			})
		})
		settingsGroup(locales.OneBotInstructions(), func() {
			settingsSurface(func() {
				lobeTextArea(&a.settings.OneBotInstructions).Style(s.Height(em(112))).Label(locales.OneBotInstructions()).Placeholder(locales.OneBotInstructionsPlaceholder()).OnChange(viewAction(a.saveSettings))
			})
		})
	})
}
