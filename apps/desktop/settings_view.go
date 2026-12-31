package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

// Settings group a level-2 heading cleanly above an elevated panel surface.
// A group is its heading and its rows; groups stack with groupGap between
// them, so the room between groups is over twice the room inside one.
func settingsGroup(title string, content func()) {
	ui.Column().Style(s.MinWidth(0), s.Gap(em(6))).Role(ui.RoleGroup).Label(title).Children(func() {
		designHeading(title, headingSize, 2).Style(s.Padding(0, 0, em(2), 0))
		content()
	})
}

// settingsSoleGroup is a page's only group: the sidebar already names it,
// so it shows no heading of its own.
func settingsSoleGroup(title string, content func()) {
	ui.Column().Style(s.MinWidth(0), s.Gap(em(16))).Role(ui.RoleGroup).Label(title).Children(content)
}

// settingsPage stacks a page's groups. The settings shell gives every page
// the same centred column, so pages do not set their own width.
func settingsPage(groups func()) {
	ui.Column().Style(s.MinWidth(0), s.Gap(em(groupGap))).Children(groups)
}

// settingsColumn is the widest every settings page's column grows: a short
// line keeps each label within reach of its control, and the room beyond it
// is shared equally on both sides.
const settingsColumn = 680

// settingsSwitchRow is a boolean preference as the last row of a group: its
// label on the label edge, a switch on the control edge.
func settingsSwitchRow(checked *bool, label string) ui.Element {
	var control ui.Element
	ui.Row().Style(s.MinHeight(em(44)), s.Padding(em(6), 0), s.Gap(em(14)), s.Align(s.Center)).Children(func() {
		caption := ui.Text(label).Style(s.Grow(1), s.MinWidth(0))
		control = switchControl(checked).LabelledBy(caption).Style(s.NoShrink(true))
	})
	return control
}

// Settings are read as rows: a stable label edge and a stable control edge.
// Field retains the native label/control relationship and keyboard behavior.
func settingsRow(label string, control func() ui.Element) {
	settingsRowItem(label, true, control)
}

func settingsRowLast(label string, control func() ui.Element) {
	settingsRowItem(label, false, control)
}

func settingsRowItem(label string, divided bool, control func() ui.Element) {
	// The caption ignores input so a click on the row's name reaches the
	// control, which carries the same accessible name.
	ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(em(14)), s.Padding(em(6), 0), s.MinHeight(em(44))).Children(func() {
		ui.Text(label).Style(s.Grow(1), s.MinWidth(0)).IgnoreInput(true)
		control().Style(s.Width(em(260))).Style(s.Shrink(0))
	})
	if divided {
		ui.Divider().Style(s.Background(studioColors().hairline.Alpha(0.72)))
	}
}

// Settings use one unified surface split cleanly by a single vertical hairline
// into sidebar navigation and active content, with a lightweight top-right ×
// close trigger instead of multi-block card stacks.
func (a *NativeApp) settingsView() {
	c := ui.Current()
	if !a.settingsOpen {
		return
	}
	closeSettings := func() {
		a.settingsOpen = false
		if a.comfy.cancel != nil {
			a.comfy.cancel()
		}
		a.providerKey, a.providerKeyVisible = "", false
		a.commitProviderModelInput()
		a.saveSettings()
		a.refreshDownloadedAsrModels()
	}
	vw := c.Size().Get().Width
	vh := c.Size().Get().Height

	// Pages keep their numbers; models by language (5) follows recognition.
	labels := []string{locales.SettingsGeneral(), locales.SettingsRecognition(), locales.SettingsTranslation(), locales.SettingsTranslationRules(), locales.SettingsMcp(), locales.SettingsLanguageRoutes(), locales.SettingsAbout(), locales.SettingsStorage()}
	// One distinct icon per category, so the sidebar can be scanned by shape.
	pageIcons := []string{"sliders-horizontal", "audio-lines", "languages", "scroll-text", "server", "route", "info", "folder-open"}
	labels = append(labels, "ComfyUI", locales.OneBotTitle())
	pageIcons = append(pageIcons, "settings", "")
	order := []int{0, 1, 5, 2, 3, oneBotTab, comfyTab, 4, 7, 6}
	// The window follows the screen: about three quarters of the app
	// window, within a readable minimum and a maximum that keeps rows short.
	dialogWidth := min(max(vw*0.74, em(860)), em(1320), vw-em(48))
	dialogHeight := min(max(vh*0.8, em(560)), em(960), vh-em(48))
	showModal(&a.settingsOpen, func(panel ui.Element) {
		shell := panel.Style(s.Direction(s.Horizontal), s.Width(dialogWidth), s.MaxWidth(dialogWidth), s.Height(dialogHeight), s.Align(s.Stretch)).Label(locales.SettingsTitle())
		shell.Children(func() {
			selected := 0
			tabs := make([]settingsTab, len(order))
			for i, tab := range order {
				tabs[i] = settingsTab{Label: labels[tab], Icon: icons[pageIcons[tab]]}
				if tab == oneBotTab {
					tabs[i].Icon = lucide.Sparkles()
				}
				if tab == a.settingsTab {
					selected = i
				}
			}
			navigationWidth := float32(0)
			for _, label := range labels {
				w, _ := textExtent(0, ui.Span{Text: label})
				navigationWidth = max(navigationWidth, w)
			}
			sidebarW := max(em(196), navigationWidth+em(72))
			ui.Column().Style(s.Width(sidebarW), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Height(em(40)), s.Padding(em(10), em(18), 0, em(18)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					dialogTitle(locales.SettingsTitle())
				})
				settingsTabs(&selected, tabs).
					Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(em(2), em(10), em(16), em(10))).
					Label(locales.A11ySettingsTabs()).OnChange(viewAction(func() {
					a.settingsTab = order[selected]
					if a.settingsTab == 7 {
						a.refreshStorage()
					}
				}))
			})
			separator()
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				// The sidebar's chosen item names the page. The content does not
				// repeat it as a title; only the close button shares the top row.
				ui.Row().Style(s.Height(em(40)), s.Padding(em(14), em(14), 0, em(28)), s.Justify(s.End), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					dialogCloseButton(closeSettings)
				})
				ui.ScrollView().Key(a.settingsTab).Style(s.Grow(1), s.MinHeight(0)).Label(locales.A11ySettingsContent()).Children(func() {
					ui.Column().Style(s.MinWidth(0), s.Padding(em(4), em(28), em(24), em(28)), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Width(s.Percent(100)), s.MaxWidth(em(settingsColumn)), s.MinWidth(0), s.Gap(em(sectionGap))).Children(func() {
							a.settingsContent(a.settingsTab)
						})
					})
				})
			})
		})
	}, viewAction(closeSettings))
}

// interfaceLanguages lists "follow the system" and each catalog language
// named in itself, as language menus do ("English", "简体中文").
func interfaceLanguages() []option {
	options := []option{{"", locales.LanguageSystem()}}
	for _, tag := range mygo.App.Languages() {
		options = append(options, option{tag, i18n.Autonym(tag)})
	}
	return options
}

func (a *NativeApp) settingsContent(tab int) {
	switch tab {
	case 0:
		settingsPage(func() {
			settingsGroup(locales.SettingsInterface(), func() {
				behavior := "exit"
				if a.settings.CloseToTray {
					behavior = "tray"
				}
				settingsListSurface(func() {
					settingsRow(locales.SettingsLanguage(), func() ui.Element {
						return idSelect(&a.settings.UILanguage, interfaceLanguages()).Label(locales.SettingsLanguage()).OnChange(viewAction(func() {
							mygo.App.SetLocale(a.settings.UILanguage)
							a.saveSettings()
						}))
					})
					settingsRow(locales.SettingsAppearance(), func() ui.Element {
						return idSelect(&a.settings.Appearance, appearances()).Label(locales.SettingsAppearance()).OnChange(viewAction(func() {
							mygo.Theme.SetSource(mygo.ThemeSource(a.settings.Appearance))
							a.saveSettings()
						}))
					})
					settingsRowLast(locales.SettingsCloseWindow(), func() ui.Element {
						return idSelect(&behavior, []option{{"tray", locales.SettingsCloseTray()}, {"exit", locales.SettingsCloseExit()}}).Label(locales.SettingsCloseWindow()).OnChange(viewAction(func() {
							a.settings.CloseToTray = behavior == "tray"
							a.saveSettings()
						}))
					})
				})
			})
			settingsGroup(locales.SettingsPlayback(), func() {
				settingsListSurface(func() {
					settingsRow(locales.SettingsSingleClick(), func() ui.Element {
						return idSelect(&a.settings.SingleClickAction, subtitleActions()).Label(locales.SettingsSingleClick()).OnChange(viewAction(a.saveSettings))
					})
					settingsRow(locales.SettingsDoubleClick(), func() ui.Element {
						return idSelect(&a.settings.DoubleClickAction, subtitleActions()).Label(locales.SettingsDoubleClick()).OnChange(viewAction(a.saveSettings))
					})
					settingsSwitchRow(&a.settings.FollowPlayback, locales.SettingsFollowPlayback()).OnChange(viewAction(func() { a.activeCue = -1; a.saveSettings() }))
				})
			})
			a.networkProxySettingsView()
		})
	case 1:
		settingsPage(func() {
			settingsGroup(locales.SettingsModels(), func() {
				settingsSurface(func() {
					a.recognitionModelField(locales.ModelKindAsr(), "asr", &a.settings.AsrModel)
					a.recognitionModelField(locales.ModelKindAligner(), "aligner", &a.settings.Aligner)
				}).Style(s.Padding(em(10), em(14)), s.Gap(em(8)))
			})
			settingsGroup(locales.SettingsAuxModels(), func() {
				hotword := "SenseVoiceSmall"
				settingsSurface(func() {
					a.recognitionModelField(locales.ModelKindHotword(), "hotword", &hotword)
					designField(locales.SettingsHotwords(), func() ui.Element {
						return lobeTextInput(&a.settings.Hotwords).Placeholder(locales.SettingsHotwordsPlaceholder()).Label(locales.SettingsHotwords()).OnChange(viewAction(a.saveSettings))
					})
					separator()
					a.stemRecognitionControls()
				}).Style(s.Padding(em(10), em(14)), s.Gap(em(8)))
			})
			a.cohereSettingsView()
		})
	case 2:
		a.translationSettingsView()
	case 3:
		a.translationRulesView()
	case 4:
		a.mcpSettingsView()
	case 6:
		a.aboutSettingsView()
	case 7:
		a.storageSettingsView()
	case comfyTab:
		a.comfySettings()
	case oneBotTab:
		a.oneBotSettings()
	case 5:
		// The detector and the model of each language group used by smart
		// routing. One full-width group keeps model names usable at the
		// smallest window.
		settingsSoleGroup(locales.SettingsLanguageRoutes(), func() {
			ui.Column().Style(s.MinWidth(0), s.Gap(em(groupGap))).Children(func() {
				lid := models.LanguageDetector
				settingsSurface(func() {
					a.recognitionModelField(locales.ModelKindLid(), "lid", &lid)
				})
				settingsSurface(func() {
					cells := []func(){}
					for _, group := range models.RouteGroups {
						cells = append(cells, func() { a.routeField(group) })
					}
					parameterGrid(220, 3, cells...)
				})
			})
		})
	}
}

// Keep Cohere configurable before a model is selected, including for smart routing.
func (a *NativeApp) cohereSettingsView() {
	a.maybeAutoExpandCohereSettings()
	collapsibleSettingsGroup("cohere-settings", locales.CohereTitle(), a.cohereSettingsOpen(), func(open bool) {
		a.settings.CohereSettingsExpanded = &open
		a.saveSettings()
	}, func() {
		settingsRow(locales.CohereMode(), func() ui.Element {
			return idSelect(&a.settings.CohereMode, []option{{"verbatim", locales.CohereVerbatim()}, {"clean", locales.CohereClean()}}).Label(locales.CohereMode()).Tooltip(locales.CohereModeHint()).Disabled(a.busy).OnChange(viewAction(a.saveSettings))
		})
		settingsRow(locales.SettingsBackend(), func() ui.Element {
			return idSelect(&a.settings.CohereBackend, []option{{"auto", locales.BackendAuto()}, {"cpu", "CPU"}, {"vulkan", "Vulkan"}, {"cuda", "CUDA"}}).Label(locales.SettingsBackend()).Disabled(a.busy).OnChange(viewAction(func() {
				a.saveSettings()
				if a.settings.CohereBackend == "cuda" {
					a.refreshCohereCUDA()
				}
			}))
		})
		if a.settings.CohereBackend == "cuda" {
			ui.Column().Style(s.Gap(em(8)), s.Padding(em(8), 0), s.MinWidth(0)).Children(a.cohereCUDAView)
			separator()
		}
		ui.Row().Style(s.MinHeight(em(44)), s.Gap(em(fieldGap)), s.Align(s.Center)).Children(func() {
			var caption ui.Element
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(4)), s.Align(s.Center)).Children(func() {
				caption = ui.Text(locales.CohereRealign()).Style(s.MinWidth(0))
				infoHint(locales.CohereRealignHint())
			})
			switchControl(&a.settings.CohereRealign).LabelledBy(caption).Tooltip(locales.CohereRealignHint()).Disabled(a.busy).OnChange(viewAction(a.saveSettings)).Style(s.NoShrink(true))
		})
	})
}

// networkProxySettingsView renders outbound network proxy preferences in General.
func (a *NativeApp) networkProxySettingsView() {
	mode := a.settings.NetworkProxy.NormalizedMode()
	manual := mode == settings.ProxyModeHTTP || mode == settings.ProxyModeSOCKS5
	proxyErr := ""
	if manual {
		if err := a.settings.NetworkProxy.Validate(); err != nil {
			proxyErr = err.Error()
		}
	}
	placeholder := locales.SettingsProxySystemHint()
	switch mode {
	case settings.ProxyModeDirect:
		placeholder = locales.SettingsProxyDirectHint()
	case settings.ProxyModeHTTP:
		placeholder = "127.0.0.1:7890"
	case settings.ProxyModeSOCKS5:
		placeholder = "127.0.0.1:1080"
	}
	settingsGroup(locales.SettingsNetwork(), func() {
		settingsListSurface(func() {
			settingsRow(locales.SettingsProxyMode(), func() ui.Element {
				return idSelect(&mode, []option{
					{settings.ProxyModeDirect, locales.SettingsProxyDirect()},
					{settings.ProxyModeSystem, locales.SettingsProxySystem()},
					{settings.ProxyModeHTTP, locales.SettingsProxyHttp()},
					{settings.ProxyModeSOCKS5, locales.SettingsProxySocks5()},
				}).Label(locales.SettingsProxyMode()).OnChange(viewAction(func() {
					a.settings.NetworkProxy.Mode = mode
					a.applyNetworkProxy()
					a.saveSettings()
				}))
			})
			settingsRowLast(locales.SettingsProxyAddress(), func() ui.Element {
				return lobeTextInput(&a.settings.NetworkProxy.Address).
					Placeholder(placeholder).Label(locales.SettingsProxyAddress()).
					Tooltip(a.settings.NetworkProxy.Address).OnChange(viewAction(func() {
					a.applyNetworkProxy()
					a.saveSettings()
				}))
			})
			// The reason stays beside the field it belongs to.
			if proxyErr != "" {
				ui.Row().Style(s.Gap(em(6)), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					icon("triangle-alert").Style(s.TextColor(s.Palette.Danger), s.NoShrink(true))
					elidedText(proxyErr).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.Danger), s.MinWidth(0))
				})
			}
		})
	})
}

// MCP is a dedicated settings destination, not a disclosure nested under
// General. Its copyable client configuration is immediately visible.
func (a *NativeApp) mcpSettingsView() {
	settingsSoleGroup(locales.SettingsMcp(), func() {
		config := mcpConfig()
		settingsSurface(func() {
			ui.Row().Style(s.Gap(em(8)), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Text(locales.SettingsMcpClientConfig()).Style(s.FontWeight(500))
				metaPill("stdio · JSON", pillNeutral)
				infoHint(locales.SettingsMcpNote())
				ui.Spacer()
				lobeButton(locales.SettingsMcpCopy()).Style(s.NoShrink(true)).OnClick(viewAction(func() {
					mygo.Clipboard.WriteText(config)
					a.status = locales.SettingsMcpCopied()
					a.notifyInfo(locales.ToastCopied())
				}))
			})
			ui.Column().Style(s.Padding(em(14), em(18)), s.Background(studioColors().stage), s.Radius(em(6))).Children(func() {
				ui.Text(config).Style(s.Font(monoFont)).Selectable().Label(locales.A11yMcpConfig())
			})
		})
	})
}

// routeField chooses among downloaded models that recognize the language
// group. Missing saved choices stay in preferences, not in the usable menu.
func (a *NativeApp) routeField(group string) {
	var title string
	switch group {
	case "ja-ko":
		title = locales.RouteGroupJaKo()
	case "eu":
		title = locales.RouteGroupEu()
	case "other":
		title = locales.RouteGroupOther()
	default:
		for _, o := range sourceLanguages() {
			if o.ID == group {
				title = o.Label
				break
			}
		}
	}
	designField(title, func() ui.Element {
		options := []option{}
		for _, m := range models.Catalog() {
			if m.GroupSupported(group) && a.asrDownloaded(m.ID) {
				options = append(options, option{m.ID, m.Label})
			}
		}
		chosen := routeModel(a.settings, group)
		placeholder := locales.RecognitionChooseDownloadedModel()
		if len(options) == 0 {
			placeholder = locales.RecognitionNoDownloadedModel()
		}
		return idSelect(&chosen, options, placeholder).Label(title).Disabled(a.busy || len(options) == 0).OnChange(viewAction(func() {
			if a.settings.LanguageModels == nil {
				a.settings.LanguageModels = map[string]string{}
			}
			a.settings.LanguageModels[group] = chosen
			a.maybeAutoExpandCohereSettings()
			a.saveSettings()
		}))
	})
}

// modelSummary explains the selected asset, not an unverified quality claim.
// Keep each catalog choice explicit so similarly named ASR and hotword models
// cannot inherit one another's capabilities.
func modelSummary(id string) string {
	if id == "speaker-segmentation" || id == "speaker-embedding" {
		return locales.SpeakerModelSummary()
	}
	if strings.HasPrefix(id, "cohere-transcribe-2.0-nano-") {
		return locales.CohereSummaryNano()
	}
	if strings.HasPrefix(id, "cohere-transcribe-2.0-2b-") {
		return locales.CohereSummaryLarge()
	}
	switch id {
	case "Qwen3-ASR-0.6B-hf":
		return locales.ModelSummaryQwenSmall()
	case "Qwen3-ASR-1.7B-hf":
		return locales.ModelSummaryQwenLarge()
	case "Qwen3-ASR-0.6B-int8":
		return locales.ModelSummaryQwenSmallInt8()
	case "Qwen3-ASR-1.7B-int8":
		return locales.ModelSummaryQwenLargeInt8()
	case "sherpa-sense-voice-small-int8":
		return locales.ModelSummarySenseVoice()
	case "sherpa-paraformer-zh-int8":
		return locales.ModelSummaryParaformer()
	case "sherpa-parakeet-tdt-0.6b-v3-int8":
		return locales.ModelSummaryParakeetInt8()
	case "sherpa-parakeet-tdt-0.6b-v3-fp32":
		return locales.ModelSummaryParakeetFp32()
	case "omniASR-CTC-300M-v2-hf":
		return locales.ModelSummaryCtc()
	case "Qwen3-ForcedAligner-Ultra":
		return locales.ModelSummaryQwenAligner()
	case models.StemSmall:
		return locales.StemSummarySmall()
	case models.StemLarge:
		return locales.StemSummaryLarge()
	case models.StemDereverb:
		return locales.StemSummaryDereverb()
	case models.Demucs:
		return locales.ModelSummaryDemucs()
	case "SenseVoiceSmall":
		return locales.ModelSummaryHotword()
	case models.LanguageDetector:
		return locales.ModelSummaryLid()
	}
	return ""
}

// Kind and IDs are consumed from OneSub's catalog; auxiliary models cannot be
// selected as the ASR engine or forced aligner. Management stays beside the use.
func (a *NativeApp) recognitionModelField(title, kind string, id *string) {
	path := a.modelPath(*id)
	ready := false
	if m, err := models.ByID(*id); err == nil {
		if m.ID == models.StemLarge {
			m, _ = models.StemWeights(m.ID, false)
		}
		ready = m.FilesPresent(path)
	}
	summary := modelSummary(*id)
	tip := summary
	if tip != "" {
		tip += "\n" + path
	} else {
		tip = path
	}
	stateText, tone := locales.ModelNotDownloaded(), pillNeutral
	if dl := a.modelDownload(*id); dl.active() {
		stateText, tone = locales.ModelProgress(modelStageLabel(dl.stage), dl.percent()), pillAccent
	} else if ready {
		stateText, tone = locales.ModelDownloaded(), pillAccent
	}
	ui.Column().Style(s.MinWidth(0), s.Gap(em(4))).Children(func() {
		ui.Row().Style(s.MinWidth(0), s.Gap(em(8)), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(em(4)), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(title).Style(s.FontSize(em(bodySize)), s.FontWeight(600), s.SingleLine(true), s.MinWidth(0))
				if summary != "" {
					infoHint(tip)
				}
			})
			lobeButton(locales.ModelManage()).Label(locales.A11yManageModel(title)).Style(s.NoShrink(true)).OnClick(viewAction(func() { a.modelSelection = *id; a.modelOpen = true }))
		})
		ui.Row().Style(s.Gap(em(8)), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			if kind == "asr" {
				a.settingsAsrSelect().Label(locales.A11yModelOf(title)).Style(s.Grow(1), s.MinWidth(0))
			} else {
				options := []option{}
				for _, m := range models.Catalog() {
					if m.Kind == kind && (kind != "lid" || m.FilesPresent(a.modelPath(m.ID))) {
						options = append(options, option{m.ID, m.Label})
					}
				}
				idSelect(id, options, locales.ModelNotDownloaded()).Label(locales.A11yModelOf(title)).
					Style(s.Grow(1), s.MinWidth(0)).Disabled(a.busy || len(options) == 0).OnChange(viewAction(a.saveSettings))
			}
			metaPill(stateText, tone).Tooltip(path)
		})
	})
}

// modelStageLabel says the download stages of package models.
func modelStageLabel(stage string) string {
	switch stage {
	case models.StageDownload:
		return locales.ModelStageDownload()
	case models.StageVerify:
		return locales.ModelStageVerify()
	case models.StageDone:
		return locales.ModelStateVerified()
	}
	return stage
}

type modelSeriesGroup struct {
	Title  string
	Models []models.Model
}

func modelSeriesGroups() []modelSeriesGroup {
	byID := map[string]models.Model{}
	for _, m := range models.Catalog() {
		byID[m.ID] = m
	}
	pick := func(ids ...string) []models.Model {
		out := make([]models.Model, 0, len(ids))
		for _, id := range ids {
			if m, ok := byID[id]; ok {
				out = append(out, m)
			}
		}
		return out
	}
	return []modelSeriesGroup{
		{Title: locales.CohereTitle(), Models: pick("cohere-transcribe-2.0-nano-q8_0", "cohere-transcribe-2.0-2b-q8_0", "cohere-transcribe-2.0-nano-f16", "cohere-transcribe-2.0-2b-f16", "cohere-transcribe-2.0-nano-q4_k_m", "cohere-transcribe-2.0-2b-q4_k_m")},
		{Title: locales.ModelSeriesQwenAsr(), Models: pick("Qwen3-ASR-0.6B-hf", "Qwen3-ASR-1.7B-hf", "Qwen3-ASR-0.6B-int8", "Qwen3-ASR-1.7B-int8")},
		{Title: locales.ModelSeriesParakeet(), Models: pick("sherpa-parakeet-tdt-0.6b-v3-int8", "sherpa-parakeet-tdt-0.6b-v3-fp32")},
		{Title: locales.ModelSeriesSherpaAsr(), Models: pick("sherpa-sense-voice-small-int8", "sherpa-paraformer-zh-int8")},
		{Title: locales.ModelSeriesAligner(), Models: pick("Qwen3-ForcedAligner-Ultra", "omniASR-CTC-300M-v2-hf")},
		{Title: "Stem Fission", Models: pick(models.StemSmall, models.StemLarge, models.StemDereverb)},
		{Title: locales.ModelSeriesAux(), Models: pick("sherpa-whisper-tiny-int8", "htdemucs_ft", "SenseVoiceSmall", "speaker-segmentation", "speaker-embedding")},
	}
}

func modelRoleTag(m models.Model) string {
	switch m.Kind {
	case "lid":
		return locales.ModelKindLid()
	case "dereverb":
		return locales.StemDereverb()
	case "separation":
		return locales.ModelKindDemucs()
	case "hotword":
		return locales.ModelKindHotword()
	case "diarization":
		return locales.SpeakerTitle()
	}
	return ""
}

func modelSeriesAndRole(m models.Model) string {
	for _, g := range modelSeriesGroups() {
		for _, candidate := range g.Models {
			if candidate.ID == m.ID {
				if role := modelRoleTag(m); role != "" {
					return g.Title + " · " + role
				}
				return g.Title
			}
		}
	}
	switch m.Kind {
	case "asr":
		return locales.ModelKindAsr()
	case "aligner":
		return locales.ModelKindAligner()
	default:
		return modelRoleTag(m)
	}
}

func formatModelSize(bytes int64) string {
	switch {
	case bytes >= 1_000_000_000:
		return fmt.Sprintf("%.2f GB", float64(bytes)/1e9)
	case bytes >= 1_000_000:
		return fmt.Sprintf("%.1f MB", float64(bytes)/1e6)
	case bytes >= 1_000:
		return fmt.Sprintf("%.0f KB", float64(bytes)/1e3)
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

func formatModelSpeed(bps float64) string {
	switch {
	case bps >= 1_000_000_000:
		return fmt.Sprintf("%.2f GB/s", bps/1e9)
	case bps >= 1_000_000:
		return fmt.Sprintf("%.1f MB/s", bps/1e6)
	case bps >= 1_000:
		return fmt.Sprintf("%.0f KB/s", bps/1e3)
	case bps > 0:
		return fmt.Sprintf("%.0f B/s", bps)
	default:
		return ""
	}
}

func modelKindLabel(m models.Model) string {
	switch m.Kind {
	case "asr":
		return locales.ModelKindAsr()
	case "aligner":
		return locales.ModelKindAligner()
	default:
		return modelRoleTag(m)
	}
}

func modelLanguageSummary(m models.Model) string {
	if m.Cohere() {
		return locales.CohereLanguages()
	}
	switch {
	case strings.HasPrefix(m.ID, "Qwen3-ASR-"):
		return locales.ModelLangQwen()
	case strings.HasPrefix(m.ID, "sherpa-parakeet-"):
		return locales.ModelLangParakeet()
	case m.ID == "sherpa-sense-voice-small-int8":
		return locales.ModelLangSenseVoice()
	case m.ID == "sherpa-paraformer-zh-int8":
		return locales.ModelLangParaformer()
	case m.ID == "Qwen3-ForcedAligner-Ultra":
		return locales.ModelLangQwenAligner()
	case m.ID == "omniASR-CTC-300M-v2-hf":
		return locales.ModelLangCtcAligner()
	default:
		return ""
	}
}

func modelLanguageShort(m models.Model) string {
	if m.Cohere() {
		return locales.ModelLangShortCohere()
	}
	switch {
	case strings.HasPrefix(m.ID, "Qwen3-ASR-"):
		return locales.ModelLangShortQwen()
	case strings.HasPrefix(m.ID, "sherpa-parakeet-"):
		return locales.ModelLangShortParakeet()
	case m.ID == "sherpa-sense-voice-small-int8":
		return locales.ModelLangShortSenseVoice()
	case m.ID == "sherpa-paraformer-zh-int8":
		return locales.ModelLangShortParaformer()
	case m.ID == "Qwen3-ForcedAligner-Ultra":
		return locales.ModelLangShortQwenAligner()
	case m.ID == "omniASR-CTC-300M-v2-hf":
		return locales.ModelLangShortCtcAligner()
	default:
		return ""
	}
}

func modelFileState(dir string, file models.File) string {
	if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file.Name))); err == nil && info.Mode().IsRegular() && info.Size() == file.Size {
		return "ready"
	}
	partials := []string{filepath.Join(dir, filepath.FromSlash(file.Name)+".partial")}
	if file.ArchiveMember != "" {
		partials = append(partials, filepath.Join(dir, filepath.FromSlash(file.Name)+".archive.partial"))
	}
	for _, partial := range partials {
		if _, err := os.Stat(partial); err == nil {
			return "partial"
		}
	}
	return "missing"
}

func (a *NativeApp) modelManagerView() {
	c := ui.Current()
	if !a.modelOpen {
		return
	}
	model, err := models.ByID(a.modelSelection)
	if err != nil {
		confirmationDialog(nil, &a.modelOpen, locales.ModelFiles(), err.Error(), locales.ActionClose())
		return
	}
	groups := modelSeriesGroups()
	present := map[string]bool{}
	downloadedTotal, totalCount := 0, 0
	for _, g := range groups {
		for _, candidate := range g.Models {
			totalCount++
			if candidate.FilesPresent(a.modelPath(candidate.ID)) {
				present[candidate.ID] = true
				downloadedTotal++
			}
		}
	}
	downloaded := present[model.ID]
	path := a.modelPath(model.ID)
	assets, assetErr := modelAssetPaths(model, path)
	fileStates := make([]string, len(model.Files))
	readyFiles := 0
	for i, file := range model.Files {
		fileStates[i] = modelFileState(path, file)
		if fileStates[i] == "ready" {
			readyFiles++
		}
	}
	dl := a.modelDownload(model.ID)
	modelActive := dl.active()
	look := studioColors()

	fixedDialog(&a.modelOpen, locales.ModelManageTitle(), 960, 600, func() {
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(em(20)), s.Align(s.Stretch)).Children(func() {
			// Left pane: recessed grouped series catalog with readiness indicators and sizes.
			ui.Column().Style(s.Grow(40), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.Background(look.well), s.Radius(em(10)), s.Overflow(s.Clip)).Role(ui.RoleGroup).Label(locales.ModelCatalog()).Children(func() {
				ui.Row().Style(s.Padding(em(12), em(16)), s.Gap(em(8)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(locales.ModelCatalog()).Style(s.FontSize(em(bodySize)), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
					if activeCount := a.activeModelDownloadCount(); activeCount > 0 {
						metaPill(locales.ModelDownloadingCount(activeCount), pillAccent)
					}
					headerTone := pillNeutral
					if downloadedTotal > 0 {
						headerTone = pillSuccess
					}
					metaPill(locales.ModelDownloadedCount(downloadedTotal, totalCount), headerTone)
				})
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Padding(0, scrollbarLane(), em(8), em(8)), s.Gap(em(16))).Children(func() {
						for _, g := range groups {
							groupDownloaded := 0
							for _, candidate := range g.Models {
								if present[candidate.ID] {
									groupDownloaded++
								}
							}
							ui.Column().Style(s.Gap(em(4))).Children(func() {
								ui.Row().Style(s.Padding(em(4), em(8)), s.Gap(em(8)), s.Align(s.Center)).Children(func() {
									muted(g.Title).Style(s.FontSize(em(captionSize)), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
									muted(fmt.Sprintf("%d / %d", groupDownloaded, len(g.Models))).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
								})
								for _, candidate := range g.Models {
									candidate := candidate
									selected := candidate.ID == model.ID
									hasFiles := present[candidate.ID]
									candDL := a.modelDownload(candidate.ID)
									downloading := candDL.active()
									row := ui.ButtonBase().Key(candidate.ID).Label(candidate.Label).
										Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Start), s.Gap(em(8)), s.Padding(em(8), em(12)), s.Radius(em(6)), s.Cursor(s.CursorPointer))
									if selected {
										row.Style(s.Background(look.rowSelected))
									} else {
										row.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
									}
									row.Children(func() {
										// Keep a clear left-edge indicator plus foreground contrast so
										// users immediately distinguish downloaded vs missing models.
										dot := ui.Box().Style(s.Width(em(8)), s.Height(em(8)), s.Radius(em(4)), s.NoShrink(true))
										switch {
										case downloading:
											dot.Style(s.Background(s.Palette.Accent))
										case hasFiles:
											dot.Style(s.Background(s.Palette.Success))
										default:
											dot.Style(s.BorderWidth(1.5), s.BorderColor(s.Palette.Border))
										}
										ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0)).Children(func() {
											name := elidedText(candidate.Label).Style(s.FontSize(em(bodySize)))
											if hasFiles || selected || downloading {
												name.Style(s.FontWeight(600))
											} else {
												name.Style(s.TextColor(s.Palette.TextMuted))
											}
											if role := modelRoleTag(candidate); role != "" {
												muted(role).Style(s.FontSize(em(captionSize)), s.SingleLine(true))
											}
										})
										switch {
										case downloading:
											rightText := locales.Percent(candDL.percent())
											if candDL.stage == models.StageVerify {
												rightText = locales.ModelStageVerify()
											}
											metaPill(rightText, pillAccent)
										case candDL != nil && candDL.phase == modelDownloadFailed:
											metaPill(locales.ModelDownloadFailed(), pillDanger).Tooltip(candDL.err)
										case hasFiles:
											metaPill(locales.ModelDownloaded(), pillSuccess)
										default:
											muted(formatModelSize(candidate.Size())).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
										}
									})
									row.OnClick(viewAction(func() {
										a.modelSelection = candidate.ID
									}))
								}
							})
						}
					})
				})
			})
			// Right pane, read top to bottom: the model's name first and largest,
			// then colored tags, where the state, the kind and the plain facts
			// each have their own color, then where it is kept, then its few
			// files at their natural height.
			ui.Column().Style(s.Grow(60), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.Gap(em(20)), s.Padding(em(4), 0)).Children(func() {
				state := a.modelStates[model.ID]
				stateTone := pillNeutral
				stateTooltip := ""
				switch {
				case modelActive:
					state = locales.ModelProgress(modelStageLabel(dl.stage), dl.percent())
					stateTone = pillAccent
				case dl != nil && dl.phase == modelDownloadFailed:
					state = locales.ModelDownloadFailed()
					stateTone = pillDanger
					stateTooltip = dl.err
				case dl != nil && dl.phase == modelDownloadCancelled:
					state = locales.ModelDownloadCancelled()
					stateTone = pillWarning
				case !downloaded && (state == "" || state == locales.ModelStateVerified()):
					state = locales.ModelNotDownloaded()
					stateTone = pillWarning
					if model.ID == models.StemLarge {
						if vocals, _ := models.StemWeights(model.ID, false); vocals.FilesPresent(path) {
							state, stateTone = locales.StemVocalsReady(), pillAccent
						}
					}
				case downloaded && state == "":
					state = locales.ModelDownloaded()
					stateTone = pillSuccess
				case downloaded || state == locales.ModelStateVerified():
					stateTone = pillSuccess
				}
				ui.Column().Style(s.Gap(em(10)), s.NoShrink(true)).Children(func() {
					designHeading(model.Label, 22, 2).Style(s.Wrap(true), s.MinWidth(0))
					ui.Row().Style(s.Wrap(true), s.GapX(em(8)), s.GapY(em(6)), s.Align(s.Center)).Children(func() {
						pill := metaPill(state, stateTone).Label(locales.A11yModelState())
						if stateTooltip != "" {
							pill.Tooltip(stateTooltip)
						}
						metaPill(modelKindLabel(model), pillViolet).Tooltip(locales.ModelDetailKind() + " · " + modelSeriesAndRole(model))
						if lang := modelLanguageSummary(model); lang != "" {
							metaPill(modelLanguageShort(model), pillAccent).Tooltip(locales.ModelDetailLanguages() + " · " + lang)
						}
						metaPill(formatModelSize(model.Size()), pillNeutral).Tooltip(locales.ModelDetailSize())
					})
					if summary := modelSummary(model.ID); summary != "" {
						muted(summary).Style(s.Wrap(true), s.LineHeight(1.5))
					}
				})
				designField(locales.A11yModelFolder(), func() ui.Element {
					return ui.Row().Style(s.MinWidth(0), s.MinHeight(em(40)), s.Gap(em(8)), s.Padding(em(4), em(4), em(4), em(12)), s.Radius(em(8)), s.Background(look.well), s.Align(s.Center)).Role(ui.RoleGroup).Label(locales.A11yModelFolder()).Children(func() {
						icon("folder").Style(s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						elidedText(path).Style(s.Font(monoFont), s.FontSize(em(captionSize)), s.Grow(1), s.MinWidth(0))
						lobeButton(locales.ModelChooseFolder()).Style(s.MinHeight(em(30)), s.Height(em(30)), s.Padding(0, em(12)), s.NoShrink(true)).Label(locales.A11yModelChooseFolder()).Disabled(a.busy || modelActive).OnClick(viewAction(func() { a.pickModelDir(model) }))
					})
				})
				if dl != nil && (modelActive || dl.phase == modelDownloadFailed || dl.phase == modelDownloadCancelled) {
					ui.Column().Style(s.Background(look.well), s.Radius(em(8)), s.Padding(em(10), em(12)), s.Gap(em(8)), s.NoShrink(true)).Children(func() {
						switch {
						case modelActive:
							ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
								ui.Text(modelStageLabel(dl.stage)).Style(s.FontSize(em(captionSize)), s.FontWeight(500), s.NoShrink(true))
								if dl.file != "" {
									elidedText(dl.file).Style(s.Font(monoFont), s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
								} else {
									ui.Spacer()
								}
								if dl.total > 0 {
									muted(formatModelSize(dl.done)+" / "+formatModelSize(dl.total)).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
								}
								if dl.stage == models.StageDownload {
									if speed := formatModelSpeed(dl.speedBPS); speed != "" {
										muted(speed).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
									}
								}
								muted(locales.Percent(dl.percent())).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
							})
							lobeProgress(dl.fraction()).Label(locales.A11yModelDownloadProgress())
						case dl.phase == modelDownloadFailed:
							ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
								icon("triangle-alert").Style(s.TextColor(s.Palette.Danger), s.NoShrink(true))
								elidedText(dl.err).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0)).Tooltip(dl.err)
							})
						case dl.phase == modelDownloadCancelled:
							ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
								icon("info").Style(s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								muted(locales.ModelDownloadCancelled()).Style(s.FontSize(em(captionSize)), s.Grow(1), s.MinWidth(0))
								if dl.done > 0 && dl.total > 0 {
									muted(formatModelSize(dl.done)+" / "+formatModelSize(dl.total)).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
								}
							})
						}
					})
				}
				ui.Column().Style(s.Shrink(1), s.MinHeight(0), s.Gap(em(8))).Children(func() {
					ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						ui.Text(locales.ModelFiles()).Style(s.FontSize(em(captionSize)), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.Grow(1)).IgnoreInput(true)
						countTone := pillNeutral
						if readyFiles == len(model.Files) && len(model.Files) > 0 {
							countTone = pillSuccess
						}
						metaPill(fmt.Sprintf("%d / %d", readyFiles, len(model.Files)), countTone)
					})
					ui.Column().Style(s.Shrink(1), s.MinHeight(0), s.Background(look.well), s.Radius(em(8)), s.Overflow(s.Clip)).Children(func() {
						ui.ScrollView().Style(s.Shrink(1), s.MinHeight(0)).Children(func() {
							ui.Column().Style(s.Padding(em(2), scrollbarLane(), em(2), em(12))).Children(func() {
								for i, file := range model.Files {
									if i > 0 {
										ui.Divider().Style(s.Background(look.hairline))
									}
									ui.Row().Key(i).Style(s.Gap(em(10)), s.Align(s.Center), s.MinHeight(em(38))).Children(func() {
										statusText := locales.ModelFileMissing()
										statusTone := pillNeutral
										if modelActive && dl.file == file.Name {
											statusText = modelStageLabel(dl.stage)
											statusTone = pillAccent
										} else {
											switch fileStates[i] {
											case "ready":
												statusText = locales.ModelFilePresent()
												statusTone = pillSuccess
											case "partial":
												statusText = locales.ModelFilePartial()
												statusTone = pillWarning
											}
										}
										elidedText(file.Name).Style(s.Font(monoFont), s.FontSize(em(captionSize)), s.Grow(1), s.MinWidth(0))
										muted(formatModelSize(file.Size)).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
										metaPill(statusText, statusTone)
									})
								}
							})
						})
					})
				})
			})
		})
	}, func() {
		lobeButton(locales.ModelDelete()).Style(s.TextColor(s.Palette.Danger)).Disabled(a.busy || modelActive || assetErr != nil || len(assets) == 0).OnClick(viewAction(func() { a.modelRecycle = model.ID }))
		lobeButton(locales.ModelVerify()).Disabled(a.busy || modelActive).OnClick(viewAction(func() { a.verifyModel(model) }))
		ui.Spacer()
		downloadWidth, _ := textExtent(0, ui.Span{Text: locales.ModelDownload()})
		readyWidth, _ := textExtent(0, ui.Span{Text: locales.ModelDownloaded()})
		cancelWidth, _ := textExtent(0, ui.Span{Text: locales.ModelCancelDownload()})
		width := max(downloadWidth, readyWidth, cancelWidth) + em(iconSize) + c.Theme().Space(8.5) + 2
		switch {
		case modelActive:
			lobeButton(locales.ModelCancelDownload()).Style(s.Width(width)).OnClick(viewAction(func() { a.cancelModelDownload(model.ID) }))
		case downloaded:
			iconButton(locales.ModelDownloaded(), "download").Style(s.Width(width)).Label(locales.ModelDownload()).Description(locales.ModelDownloaded()).Disabled(true)
		default:
			primaryIconButton(locales.ModelDownload(), "download").Style(s.Width(width)).OnClick(viewAction(func() { a.downloadModel(model) }))
		}
	})
}

func (a *NativeApp) saveSettings() {
	a.settings.SyncProvider()
	if a.settingsError {
		a.showError("settings", locales.ErrSettingsNeedRepair())
		return
	}
	if err := settings.Save(filepath.Join(a.dataRoot, "settings.json"), a.settings); err != nil {
		a.showError("settings", err.Error())
	} else {
		a.clearError("settings")
		a.recheckError()
	}
}
