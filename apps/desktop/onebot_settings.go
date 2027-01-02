package main

import (
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

// oneBotTab is the settings page of OneBot.
const oneBotTab = 9

// oneBotSettings chooses OneBot's model service and model from the shared
// model services, and how it works.
func (a *NativeApp) oneBotSettings() {
	a.settingsPage(func() {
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
					options := a.oneBotThinkingOptions()
					selected := a.effectiveOneBotThinking()
					return idSelect(&selected, options).Label(locales.OneBotThinking()).Tooltip(locales.OneBotThinkingHint()).OnChange(viewAction(func() { a.setOneBotThinking(selected) }))
				})
			})
		})
		settingsGroup(locales.OneBotDisplay(), func() {
			settingsListSurface(func() {
				settingsRow(locales.OneBotPosition(), func() ui.Element {
					position := a.oneBotPosition()
					return idSelect(&position, oneBotPositions()).Label(locales.OneBotPosition()).OnChange(viewAction(func() { a.setOneBotPosition(position) }))
				})
				settingsRow(locales.OneBotReplySize(), func() ui.Element {
					return idSelect(&a.settings.OneBotReplySize, oneBotSizes()).Label(locales.OneBotReplySize()).OnChange(viewAction(a.saveSettings))
				})
				follow := !a.settings.OneBotNoFollow
				settingsSwitchRow(&follow, locales.OneBotFollow()).OnChange(viewAction(func() { a.settings.OneBotNoFollow = !follow; a.saveSettings() }))
				ui.Divider().Style(s.Background(studioColors().hairline.Alpha(0.72)))
				settingsSwitchRow(&a.settings.OneBotEnterSend, locales.OneBotEnterSend()).OnChange(viewAction(a.saveSettings))
			})
		})
		settingsGroup(locales.OneBotAssistants(), a.oneBotAssistantSettings)
		settingsGroup(locales.OneBotInstructions(), func() {
			settingsSurface(func() {
				lobeTextArea(&a.settings.OneBotInstructions).Style(s.Height(em(112))).Label(locales.OneBotInstructions()).Placeholder(locales.OneBotInstructionsPlaceholder()).OnChange(viewAction(a.saveSettings))
			})
		})
	})
}

func (a *NativeApp) oneBotModelInfo() translator.ModelInfo {
	for _, provider := range a.settings.Providers {
		if provider.ID != a.oneBotEffectiveProvider() {
			continue
		}
		for _, model := range provider.Models {
			if model.ID == a.oneBotEffectiveModel() {
				return model
			}
		}
	}
	return translator.ModelInfo{}
}

func (a *NativeApp) oneBotRole() *settings.OneBotAssistant {
	for i := range a.settings.OneBotAssistants {
		role := &a.settings.OneBotAssistants[i]
		if role.ID == a.settings.OneBotRole {
			return role
		}
	}
	return nil
}
func (a *NativeApp) oneBotRoleOptions() []option {
	options := []option{{"", locales.OneBotDefaultRole()}}
	for _, role := range a.settings.OneBotAssistants {
		name := strings.TrimSpace(role.Name)
		if name == "" {
			name = locales.OneBotNewRole()
		}
		options = append(options, option{role.ID, name})
	}
	return options
}
func (a *NativeApp) oneBotAssistantSettings() {
	settingsSurface(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(em(8))).Children(func() {
			idSelect(&a.settings.OneBotRole, a.oneBotRoleOptions()).Label(locales.OneBotAssistants()).Style(s.Grow(1), s.MinWidth(0)).OnChange(viewAction(a.saveSettings))
			svgToolIcon(locales.OneBotNewRole(), lucide.Plus(), em(26)).OnClick(viewAction(func() {
				role := settings.OneBotAssistant{ID: uuid.NewString(), Name: locales.OneBotNewRole()}
				a.settings.OneBotAssistants = append(a.settings.OneBotAssistants, role)
				a.settings.OneBotRole = role.ID
				a.saveSettings()
			}))
			if role := a.oneBotRole(); role != nil {
				svgToolIcon(locales.OneBotDeleteRole(), lucide.Trash2(), em(26)).OnClick(viewAction(func() { a.oneBot.roleDelete = role.ID }))
			}
		})
		if role := a.oneBotRole(); role != nil {
			if a.oneBot.roleDelete == role.ID {
				ui.Row().Style(s.Align(s.Center), s.Gap(em(8))).Children(func() {
					lobeQuietButton(locales.ActionCancel()).OnClick(viewAction(func() { a.oneBot.roleDelete = "" }))
					lobeButton(locales.OneBotDeleteRole()).OnClick(viewAction(func() {
						id := role.ID
						a.settings.OneBotAssistants = slices.DeleteFunc(a.settings.OneBotAssistants, func(r settings.OneBotAssistant) bool { return r.ID == id })
						a.settings.OneBotRole, a.oneBot.roleDelete = "", ""
						a.saveSettings()
					}))
				})
			}
			textField(&role.Name).Label(locales.OneBotRoleName()).Placeholder(locales.OneBotRoleName()).OnChange(viewAction(a.saveSettings))
			lobeTextArea(&role.Prompt).Style(s.Height(em(112))).Label(locales.OneBotRoleInstructions()).Placeholder(locales.OneBotRoleInstructions()).OnChange(viewAction(a.saveSettings))
		}
	})
}

func (a *NativeApp) effectiveOneBotThinking() string {
	if slices.Contains(a.oneBotModelInfo().ReasoningEfforts, a.settings.OneBotThinking) {
		return a.settings.OneBotThinking
	}
	return ""
}

func (a *NativeApp) oneBotThinkingOptions() []option {
	levels := []option{{"", locales.OneBotThinkingDefault()}}
	for _, level := range a.oneBotModelInfo().ReasoningEfforts {
		label := level
		switch level {
		case "low":
			label = locales.OneBotThinkingLow()
		case "medium":
			label = locales.OneBotThinkingMedium()
		case "high":
			label = locales.OneBotThinkingHigh()
		}
		levels = append(levels, option{level, label})
	}
	return levels
}
