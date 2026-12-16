package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/onebot"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// oneBotTab is the settings page of OneBot.
const oneBotTab = 9

// oneBotSettings chooses OneBot's model service and model from the shared
// model services, and how it works.
func (a *NativeApp) oneBotSettings(c *ui.Context) {
	settingsPage(c, func() {
		settingsGroup(c, locales.OneBotSettingsModel(), func() {
			settingsListSurface(c, func() {
				settingsRow(c, locales.OneBotProvider(), func() ui.Element {
					options := append([]option{{"", locales.OneBotFollowTranslation()}}, a.providerOptions()...)
					return idSelect(c, &a.settings.OneBotProvider, options).Label(locales.OneBotProvider()).OnChange(func() {
						a.settings.OneBotModel = ""
						a.saveSettings()
					})
				})
				settingsRowLast(c, locales.OneBotModel(), func() ui.Element {
					if a.settings.OneBotProvider == "" {
						// The translation model is chosen in the translation
						// workspace; this row only names it.
						model := a.settings.ProviderModel
						return idSelect(c, &model, a.keptModelOptions(a.settings.ActiveProvider, model), locales.TranslationModelPlaceholder()).Label(locales.OneBotModel()).Disabled(true)
					}
					return idSelect(c, &a.settings.OneBotModel, a.keptModelOptions(a.settings.OneBotProvider, a.settings.OneBotModel), locales.TranslationModelPlaceholder()).Label(locales.OneBotModel()).OnChange(a.saveSettings)
				})
			})
			muted(c, locales.OneBotModelHint()).FontSize(em(c, captionSize)).Wrap()
		})
		settingsGroup(c, locales.OneBotSettingsBehavior(), func() {
			settingsListSurface(c, func() {
				settingsSwitchRow(c, &a.settings.OneBotAutoApply, locales.OneBotAutoApply()).Tooltip(locales.OneBotAutoApplyHint()).OnChange(a.saveSettings)
				ui.Divider(c).Background(studioColors(c).hairline.Alpha(0.72))
				settingsRow(c, locales.OneBotMaxSteps(), func() ui.Element {
					value := float64(a.settings.OneBotMaxSteps)
					if value <= 0 {
						value = onebot.DefaultMaxSteps
					}
					return lobeNumberInput(c, &value, 2, 50, 1, false, func() { a.settings.OneBotMaxSteps = int(value); a.saveSettings() }).Label(locales.OneBotMaxSteps()).Tooltip(locales.OneBotMaxStepsHint())
				})
				settingsRow(c, locales.OneBotHistory(), func() ui.Element {
					value := float64(a.settings.OneBotHistory)
					if value <= 0 {
						value = onebot.DefaultHistory
					}
					return lobeNumberInput(c, &value, 1, 30, 1, false, func() { a.settings.OneBotHistory = int(value); a.saveSettings() }).Label(locales.OneBotHistory()).Tooltip(locales.OneBotHistoryHint())
				})
				settingsRowLast(c, locales.OneBotThinking(), func() ui.Element {
					options := []option{{"", locales.OneBotThinkingDefault()}, {"low", locales.OneBotThinkingLow()}, {"medium", locales.OneBotThinkingMedium()}, {"high", locales.OneBotThinkingHigh()}}
					return idSelect(c, &a.settings.OneBotThinking, options).Label(locales.OneBotThinking()).Tooltip(locales.OneBotThinkingHint()).OnChange(a.saveSettings)
				})
			})
		})
		settingsGroup(c, locales.OneBotInstructions(), func() {
			settingsSurface(c, func() {
				lobeTextArea(c, &a.settings.OneBotInstructions).Height(em(c, 112)).Label(locales.OneBotInstructions()).Placeholder(locales.OneBotInstructionsPlaceholder()).OnChange(a.saveSettings)
			})
		})
	})
}
