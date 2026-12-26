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
	"github.com/egoist/mygo/ui"
	lobeFeedback "github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	lobeNav "github.com/lobehub/lobe-mygo/pkg/nav"
)

// Settings group a level-2 heading cleanly above an elevated panel surface.
// A group is its heading and its rows; groups stack with groupGap between
// them, so the room between groups is over twice the room inside one.
func settingsGroup(c *ui.Context, title string, content func()) {
	ui.Column(c).MinWidth(0).Role(ui.RoleGroup).Label(title).Gap(em(c, 6)).Children(func() {
		designHeading(c, title, headingSize, 2).PaddingBottom(em(c, 2))
		content()
	})
}

// settingsSoleGroup is a page's only group: the sidebar already names it,
// so it shows no heading of its own.
func settingsSoleGroup(c *ui.Context, title string, content func()) {
	ui.Column(c).MinWidth(0).Role(ui.RoleGroup).Label(title).Gap(em(c, 16)).Children(content)
}

// settingsPage stacks a page's groups. The settings shell gives every page
// the same centred column, so pages do not set their own width.
func settingsPage(c *ui.Context, groups func()) {
	ui.Column(c).MinWidth(0).Gap(em(c, groupGap)).Children(groups)
}

// settingsColumn is the widest every settings page's column grows: a short
// line keeps each label within reach of its control, and the room beyond it
// is shared equally on both sides.
const settingsColumn = 680

// settingsSwitchRow is a boolean preference as the last row of a group: its
// label on the label edge, a switch on the control edge.
func settingsSwitchRow(c *ui.Context, checked *bool, label string) ui.Element {
	var control ui.Element
	ui.Row(c).MinHeight(em(c, 44)).Padding(em(c, 6), 0).Gap(em(c, 14)).AlignItems(ui.Center).Children(func() {
		caption := ui.Text(c, label).Grow(1).MinWidth(0)
		control = ui.Switch(c, checked).LabelledBy(caption).Shrink(0)
	})
	return control
}

// Settings are read as rows: a stable label edge and a stable control edge.
// Field retains the native label/control relationship and keyboard behavior.
func settingsRow(c *ui.Context, label string, control func() ui.Element) {
	settingsRowItem(c, label, true, control)
}

func settingsRowLast(c *ui.Context, label string, control func() ui.Element) {
	settingsRowItem(c, label, false, control)
}

func settingsRowItem(c *ui.Context, label string, divided bool, control func() ui.Element) {
	// The caption ignores input so a click on the row's name reaches the
	// control, which carries the same accessible name.
	ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(em(c, 14)).Padding(em(c, 6), 0).MinHeight(em(c, 44)).Children(func() {
		ui.Text(c, label).Grow(1).MinWidth(0).IgnoreInput(true)
		control().Width(em(c, 260)).Shrink(0)
	})
	if divided {
		ui.Divider(c).Background(studioColors(c).hairline.Alpha(0.72))
	}
}

// Settings use one unified surface split cleanly by a single vertical hairline
// into sidebar navigation and active content, with a lightweight top-right ×
// close trigger instead of multi-block card stacks.
func (a *NativeApp) settingsView(c *ui.Context) {
	wasOpen := a.settingsOpen
	vw, vh := c.Size()
	look := studioColors(c)
	t := c.Theme()
	// Pages keep their numbers; models by language (5) follows recognition.
	labels := []string{locales.SettingsGeneral(), locales.SettingsRecognition(), locales.SettingsTranslation(), locales.SettingsTranslationRules(), locales.SettingsMcp(), locales.SettingsLanguageRoutes(), locales.SettingsAbout(), locales.SettingsStorage()}
	// One distinct icon per category, so the sidebar can be scanned by shape.
	pageIcons := []string{"sliders-horizontal", "audio-lines", "languages", "scroll-text", "server", "route", "info", "folder-open"}
	labels = append(labels, "ComfyUI", locales.OneBotTitle())
	pageIcons = append(pageIcons, "settings", "")
	order := []int{0, 1, 5, 2, 3, oneBotTab, comfyTab, 4, 7, 6}
	// The window follows the screen: about three quarters of the app
	// window, within a readable minimum and a maximum that keeps rows short.
	dialogWidth := min(max(vw*0.74, em(c, 860)), em(c, 1320), vw-em(c, 48))
	dialogHeight := min(max(vh*0.8, em(c, 560)), em(c, 960), vh-em(c, 48))
	lobeFeedback.Modal(c, &a.settingsOpen, lobeFeedback.ModalProps{Width: dialogWidth, NoFooter: true, Instant: true, Panel: func(panel ui.Element) {
		shell := panel.Row().Width(dialogWidth).MaxWidth(dialogWidth).Height(dialogHeight).Radius(em(c, 12)).
			Background(look.panel).Border(1, t.Border).AlignItems(ui.Stretch).Label(locales.SettingsTitle())
		shell.NoShadow()
		if !c.Preferences().HighContrast {
			alpha := float32(0.16)
			if t.Dark {
				alpha = 0.56
			}
			shell.Shadow(0, em(c, 18), em(c, 48), 0, ui.RGB(0, 0, 0).Alpha(alpha))
		}
		shell.Children(func() {
			selected := 0
			tabs := make([]lobeNav.TabItem, len(order))
			for i, tab := range order {
				tabs[i] = lobeNav.TabItem{Label: labels[tab], Icon: icons[pageIcons[tab]]}
				if tab == oneBotTab {
					tabs[i].Icon = lucide.Sparkles()
				}
				if tab == a.settingsTab {
					selected = i
				}
			}
			navigationWidth := float32(0)
			for _, label := range labels {
				w, _ := c.MeasureText(0, ui.Span{Text: label})
				navigationWidth = max(navigationWidth, w)
			}
			sidebarW := max(em(c, 196), navigationWidth+em(c, 72))
			ui.Column(c).Width(sidebarW).Shrink(0).Background(look.panel).Children(func() {
				ui.Row(c).Padding(em(c, 18), em(c, 18), em(c, 12), em(c, 18)).AlignItems(ui.Center).Shrink(0).Children(func() {
					dialogTitle(c, locales.SettingsTitle())
				})
				lobeNav.Tabs(c, &selected, lobeNav.TabsProps{Items: tabs, Vertical: true, Variant: lobeNav.TabsRounded}, nil).
					FillWidth().Padding(em(c, 2), em(c, 10), em(c, 16), em(c, 10)).Radius(0).Background(ui.Transparent).
					Label(locales.A11ySettingsTabs()).OnChange(func() {
					a.settingsTab = order[selected]
					if a.settingsTab == 7 {
						a.refreshStorage()
					}
				})
			})
			separator(c)
			ui.Column(c).Grow(1).MinWidth(0).Background(look.panel).Children(func() {
				// The sidebar's chosen item names the page. The content does not
				// repeat it as a title; only the close button shares the top row.
				ui.Row(c).Padding(em(c, 14), em(c, 14), 0, em(c, 28)).Justify(ui.End).AlignItems(ui.Center).Shrink(0).Children(func() {
					dialogCloseButton(c, func() { a.settingsOpen = false })
				})
				ui.Scroll(c.Key(a.settingsTab)).Grow(1).MinHeight(0).Children(func() {
					ui.Column(c).MinWidth(0).Padding(em(c, 4), em(c, 28), em(c, 24), em(c, 28)).AlignItems(ui.Center).Label(locales.A11ySettingsContent()).Children(func() {
						ui.Column(c).WidthPercent(100).MaxWidth(em(c, settingsColumn)).MinWidth(0).Gap(em(c, sectionGap)).Children(func() {
							a.settingsContent(c, a.settingsTab)
						})
					})
				})
			})
		})
	}}, nil)
	if wasOpen && !a.settingsOpen {
		if a.comfy.cancel != nil {
			a.comfy.cancel()
		}
		a.providerKey, a.providerKeyVisible = "", false
		a.saveSettings()
		a.commitProviderModelInput()
		a.refreshDownloadedAsrModels()
	}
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

func (a *NativeApp) settingsContent(c *ui.Context, tab int) {
	switch tab {
	case 0:
		settingsPage(c, func() {
			settingsGroup(c, locales.SettingsInterface(), func() {
				behavior := "exit"
				if a.settings.CloseToTray {
					behavior = "tray"
				}
				settingsListSurface(c, func() {
					settingsRow(c, locales.SettingsLanguage(), func() ui.Element {
						return idSelect(c, &a.settings.UILanguage, interfaceLanguages()).Label(locales.SettingsLanguage()).OnChange(func() {
							mygo.App.SetLocale(a.settings.UILanguage)
							a.saveSettings()
						})
					})
					settingsRow(c, locales.SettingsAppearance(), func() ui.Element {
						return idSelect(c, &a.settings.Appearance, appearances()).Label(locales.SettingsAppearance()).OnChange(func() {
							mygo.Theme.SetSource(mygo.ThemeSource(a.settings.Appearance))
							a.saveSettings()
						})
					})
					settingsRowLast(c, locales.SettingsCloseWindow(), func() ui.Element {
						return idSelect(c, &behavior, []option{{"tray", locales.SettingsCloseTray()}, {"exit", locales.SettingsCloseExit()}}).Label(locales.SettingsCloseWindow()).OnChange(func() {
							a.settings.CloseToTray = behavior == "tray"
							a.saveSettings()
						})
					})
				})
			})
			settingsGroup(c, locales.SettingsPlayback(), func() {
				settingsListSurface(c, func() {
					settingsRow(c, locales.SettingsSingleClick(), func() ui.Element {
						return idSelect(c, &a.settings.SingleClickAction, subtitleActions()).Label(locales.SettingsSingleClick()).OnChange(a.saveSettings)
					})
					settingsRow(c, locales.SettingsDoubleClick(), func() ui.Element {
						return idSelect(c, &a.settings.DoubleClickAction, subtitleActions()).Label(locales.SettingsDoubleClick()).OnChange(a.saveSettings)
					})
					settingsSwitchRow(c, &a.settings.FollowPlayback, locales.SettingsFollowPlayback()).OnChange(func() { a.activeCue = -1; a.saveSettings() })
				})
			})
			a.networkProxySettingsView(c)
		})
	case 1:
		// The models and their folders. The options of a recognition and its
		// output are beside the subtitles, in recognition and translation.
		settingsPage(c, func() {
			settingsGroup(c, locales.SettingsModels(), func() {
				settingsSurface(c, func() {
					a.recognitionModelField(c, locales.ModelKindAsr(), "asr", &a.settings.AsrModel)
					a.recognitionModelField(c, locales.ModelKindAligner(), "aligner", &a.settings.Aligner)
				})
			})
			settingsGroup(c, locales.SettingsAuxModels(), func() {
				hotword, demucs := "SenseVoiceSmall", "htdemucs_ft"
				settingsSurface(c, func() {
					a.recognitionModelField(c, locales.ModelKindDemucs(), "separation", &demucs)
					settingsSwitchRow(c, &a.settings.VocalSeparation, locales.SettingsVocalSeparation()).OnChange(a.saveSettings)
					a.recognitionModelField(c, locales.ModelKindHotword(), "hotword", &hotword)
					designField(c, locales.SettingsHotwords(), func() ui.Element {
						return lobeTextInput(c, &a.settings.Hotwords).Placeholder(locales.SettingsHotwordsPlaceholder()).Label(locales.SettingsHotwords()).OnChange(a.saveSettings)
					})
				})
			})
		})
	case 2:
		a.translationSettingsView(c)
	case 3:
		a.translationRulesView(c)
	case 4:
		a.mcpSettingsView(c)
	case 6:
		a.aboutSettingsView(c)
	case 7:
		a.storageSettingsView(c)
	case comfyTab:
		a.comfySettings(c)
	case oneBotTab:
		a.oneBotSettings(c)
	case 5:
		// The detector and the model of each language group used by smart
		// routing. One full-width group keeps model names usable at the
		// smallest window.
		settingsSoleGroup(c, locales.SettingsLanguageRoutes(), func() {
			ui.Column(c).MinWidth(0).Gap(em(c, groupGap)).Children(func() {
				lid := models.LanguageDetector
				settingsSurface(c, func() {
					a.recognitionModelField(c, locales.ModelKindLid(), "lid", &lid)
				})
				settingsSurface(c, func() {
					cells := []func(){}
					for _, group := range models.RouteGroups {
						cells = append(cells, func() { a.routeField(c, group) })
					}
					parameterGrid(c, 220, 3, cells...)
				})
			})
		})
	}
}

// networkProxySettingsView renders outbound network proxy preferences in General.
func (a *NativeApp) networkProxySettingsView(c *ui.Context) {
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
	settingsGroup(c, locales.SettingsNetwork(), func() {
		settingsListSurface(c, func() {
			settingsRow(c, locales.SettingsProxyMode(), func() ui.Element {
				return idSelect(c, &mode, []option{
					{settings.ProxyModeDirect, locales.SettingsProxyDirect()},
					{settings.ProxyModeSystem, locales.SettingsProxySystem()},
					{settings.ProxyModeHTTP, locales.SettingsProxyHttp()},
					{settings.ProxyModeSOCKS5, locales.SettingsProxySocks5()},
				}).Label(locales.SettingsProxyMode()).OnChange(func() {
					a.settings.NetworkProxy.Mode = mode
					a.applyNetworkProxy()
					a.saveSettings()
				})
			})
			settingsRowLast(c, locales.SettingsProxyAddress(), func() ui.Element {
				return lobeTextInput(c, &a.settings.NetworkProxy.Address).
					Placeholder(placeholder).Label(locales.SettingsProxyAddress()).
					Tooltip(a.settings.NetworkProxy.Address).OnChange(func() {
					a.applyNetworkProxy()
					a.saveSettings()
				})
			})
			// The reason stays beside the field it belongs to.
			if proxyErr != "" {
				ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).MinWidth(0).Children(func() {
					icon(c, "triangle-alert").TextColor(c.Theme().Danger).Shrink(0)
					elidedText(c, proxyErr).FontSize(em(c, captionSize)).TextColor(c.Theme().Danger).MinWidth(0)
				})
			}
		})
	})
}

// MCP is a dedicated settings destination, not a disclosure nested under
// General. Its copyable client configuration is immediately visible.
func (a *NativeApp) mcpSettingsView(c *ui.Context) {
	settingsSoleGroup(c, locales.SettingsMcp(), func() {
		config := mcpConfig()
		settingsSurface(c, func() {
			ui.Row(c).Gap(em(c, 8)).Wrap().AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.SettingsMcpClientConfig()).FontWeight(500)
				metaPill(c, "stdio · JSON", pillNeutral)
				infoHint(c, locales.SettingsMcpNote())
				ui.Spacer(c)
				lobeButton(c, locales.SettingsMcpCopy()).Shrink(0).OnClick(func() {
					mygo.Clipboard.WriteText(config)
					a.status = locales.SettingsMcpCopied()
					a.notifyInfo(locales.ToastCopied())
				})
			})
			ui.Column(c).Padding(em(c, 14), em(c, 18)).Background(studioColors(c).stage).Radius(em(c, 6)).Children(func() {
				ui.Text(c, config).Font(monoFont).Selectable().Label(locales.A11yMcpConfig())
			})
		})
	})
}

// routeField chooses among downloaded models that recognize the language
// group. Missing saved choices stay in preferences, not in the usable menu.
func (a *NativeApp) routeField(c *ui.Context, group string) {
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
	designField(c, title, func() ui.Element {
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
		return idSelect(c, &chosen, options, placeholder).Label(title).Disabled(a.busy || len(options) == 0).OnChange(func() {
			if a.settings.LanguageModels == nil {
				a.settings.LanguageModels = map[string]string{}
			}
			a.settings.LanguageModels[group] = chosen
			a.maybeAutoExpandCohereSettings()
			a.saveSettings()
		})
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
	case "htdemucs_ft":
		return locales.ModelSummaryDemucs()
	case "SenseVoiceSmall":
		return locales.ModelSummaryHotword()
	case models.LanguageDetector:
		return locales.ModelSummaryLid()
	}
	return ""
}

// Kind and IDs are consumed from OneAsr's catalog; auxiliary models cannot be
// selected as the ASR engine or forced aligner. Management stays beside the use.
func (a *NativeApp) recognitionModelField(c *ui.Context, title, kind string, id *string) {
	path := a.modelPath(*id)
	ready := false
	if m, err := models.ByID(*id); err == nil {
		ready = m.FilesPresent(path)
	}
	summary := modelSummary(*id)
	tip := summary
	if tip != "" {
		tip += "\n" + path
	} else {
		tip = path
	}
	ui.Column(c).MinWidth(0).Gap(em(c, 8)).Children(func() {
		ui.Row(c).MinWidth(0).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(em(c, bodySize)).FontWeight(600).SingleLine().MinWidth(0)
				if summary != "" {
					infoHint(c, tip)
				}
			})
			lobeButton(c, locales.ModelManage()).Label(locales.A11yManageModel(title)).Shrink(0).OnClick(func() { a.modelSelection = *id; a.modelOpen = true })
		})
		options := []option{}
		for _, m := range models.Catalog() {
			if m.Kind == kind && (kind != "lid" || m.FilesPresent(a.modelPath(m.ID))) {
				options = append(options, option{m.ID, m.Label})
			}
		}
		changed := a.saveSettings
		if kind == "asr" {
			changed = a.asrModelChanged
		}
		if kind == "asr" {
			a.settingsAsrSelect(c).Label(locales.A11yModelOf(title))
		} else {
			// The language detector shares the downloaded-only rule. Its
			// management action still opens the complete download catalog.
			idSelect(c, id, options, locales.ModelNotDownloaded()).Label(locales.A11yModelOf(title)).Disabled(a.busy || len(options) == 0).OnChange(changed)
		}
		// Keep only the scannable readiness capsule on the settings card;
		// optional model descriptions and paths live behind the info icon.
		stateText, tone := locales.ModelNotDownloaded(), pillNeutral
		if dl := a.modelDownload(*id); dl.active() {
			stateText, tone = locales.ModelProgress(modelStageLabel(dl.stage), dl.percent()), pillAccent
		} else if ready {
			stateText, tone = locales.ModelDownloaded(), pillAccent
		}
		ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			metaPill(c, stateText, tone).Tooltip(path)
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
		{Title: locales.ModelSeriesAux(), Models: pick("sherpa-whisper-tiny-int8", "htdemucs_ft", "SenseVoiceSmall", "speaker-segmentation", "speaker-embedding")},
	}
}

func modelRoleTag(m models.Model) string {
	switch m.Kind {
	case "lid":
		return locales.ModelKindLid()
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

func (a *NativeApp) modelManagerView(c *ui.Context) {
	if !a.modelOpen {
		return
	}
	model, err := models.ByID(a.modelSelection)
	if err != nil {
		confirmationDialog(c, &a.modelOpen, locales.ModelFiles(), err.Error(), locales.ActionClose())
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
	look := studioColors(c)
	t := c.Theme()
	fixedDialog(c, &a.modelOpen, locales.ModelManageTitle(), 960, 600, func() {
		ui.Row(c).Grow(1).MinHeight(0).Gap(em(c, 20)).AlignItems(ui.Stretch).Children(func() {
			// Left pane: recessed grouped series catalog with readiness indicators and sizes.
			ui.Column(c).Grow(40).Basis(0).MinWidth(0).MinHeight(0).Background(look.well).Radius(em(c, 10)).Clip().Role(ui.RoleGroup).Label(locales.ModelCatalog()).Children(func() {
				ui.Row(c).Padding(em(c, 12), em(c, 16)).Gap(em(c, 8)).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Text(c, locales.ModelCatalog()).FontSize(em(c, bodySize)).FontWeight(600).Grow(1).MinWidth(0)
					if activeCount := a.activeModelDownloadCount(); activeCount > 0 {
						metaPill(c, locales.ModelDownloadingCount(activeCount), pillAccent)
					}
					headerTone := pillNeutral
					if downloadedTotal > 0 {
						headerTone = pillSuccess
					}
					metaPill(c, locales.ModelDownloadedCount(downloadedTotal, totalCount), headerTone)
				})
				ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
					ui.Column(c).Padding(0, scrollbarLane(c), em(c, 8), em(c, 8)).Gap(em(c, 16)).Children(func() {
						for _, g := range groups {
							groupDownloaded := 0
							for _, candidate := range g.Models {
								if present[candidate.ID] {
									groupDownloaded++
								}
							}
							ui.Column(c).Gap(em(c, 4)).Children(func() {
								ui.Row(c).Padding(em(c, 4), em(c, 8)).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
									muted(c, g.Title).FontSize(em(c, captionSize)).FontWeight(600).Grow(1).MinWidth(0)
									muted(c, fmt.Sprintf("%d / %d", groupDownloaded, len(g.Models))).FontSize(em(c, captionSize)).FontFeatures("tnum").NoWrap().Shrink(0)
								})
								for _, candidate := range g.Models {
									candidate := candidate
									selected := candidate.ID == model.ID
									hasFiles := present[candidate.ID]
									candDL := a.modelDownload(candidate.ID)
									downloading := candDL.active()
									row := ui.ButtonBase(c.Key(candidate.ID)).Label(candidate.Label).
										FillWidth().AlignItems(ui.Center).Justify(ui.Start).Gap(em(c, 8)).Padding(em(c, 8), em(c, 12)).
										Radius(em(c, 6)).Cursor(ui.CursorPointer)
									if selected {
										row.Background(look.rowSelected)
									} else if row.Hovered() {
										row.Background(t.SurfaceHover)
									}
									row.Children(func() {
										// Keep a clear left-edge indicator plus foreground contrast so
										// users immediately distinguish downloaded vs missing models.
										dot := ui.Box(c).Size(em(c, 8), em(c, 8)).Radius(em(c, 4)).Shrink(0)
										switch {
										case downloading:
											dot.Background(t.Accent)
										case hasFiles:
											dot.Background(t.Success)
										default:
											dot.Border(1.5, t.Border)
										}
										ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
											name := elidedText(c, candidate.Label).FontSize(em(c, bodySize))
											if hasFiles || selected || downloading {
												name.FontWeight(600)
											} else {
												name.TextColor(t.TextMuted)
											}
											if role := modelRoleTag(candidate); role != "" {
												muted(c, role).FontSize(em(c, captionSize)).SingleLine()
											}
										})
										switch {
										case downloading:
											rightText := locales.Percent(candDL.percent())
											if candDL.stage == models.StageVerify {
												rightText = locales.ModelStageVerify()
											}
											metaPill(c, rightText, pillAccent)
										case candDL != nil && candDL.phase == modelDownloadFailed:
											metaPill(c, locales.ModelDownloadFailed(), pillDanger).Tooltip(candDL.err)
										case hasFiles:
											metaPill(c, locales.ModelDownloaded(), pillSuccess)
										default:
											muted(c, formatModelSize(candidate.Size())).FontSize(em(c, captionSize)).FontFeatures("tnum").NoWrap().Shrink(0)
										}
									})
									if row.Clicked() {
										a.modelSelection = candidate.ID
									}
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
			ui.Column(c).Grow(60).Basis(0).MinWidth(0).MinHeight(0).Gap(em(c, 20)).Padding(em(c, 4), 0).Children(func() {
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
				case downloaded && state == "":
					state = locales.ModelDownloaded()
					stateTone = pillSuccess
				case downloaded || state == locales.ModelStateVerified():
					stateTone = pillSuccess
				}
				ui.Column(c).Gap(em(c, 10)).Shrink(0).Children(func() {
					designHeading(c, model.Label, 22, 2).Wrap().MinWidth(0)
					ui.Row(c).Wrap().GapX(em(c, 8)).GapY(em(c, 6)).AlignItems(ui.Center).Children(func() {
						pill := metaPill(c, state, stateTone).Label(locales.A11yModelState())
						if stateTooltip != "" {
							pill.Tooltip(stateTooltip)
						}
						metaPill(c, modelKindLabel(model), pillViolet).Tooltip(locales.ModelDetailKind() + " · " + modelSeriesAndRole(model))
						if lang := modelLanguageSummary(model); lang != "" {
							metaPill(c, modelLanguageShort(model), pillAccent).Tooltip(locales.ModelDetailLanguages() + " · " + lang)
						}
						metaPill(c, formatModelSize(model.Size()), pillNeutral).Tooltip(locales.ModelDetailSize())
					})
					if summary := modelSummary(model.ID); summary != "" {
						muted(c, summary).Wrap().LineHeight(1.5)
					}
				})
				designField(c, locales.A11yModelFolder(), func() ui.Element {
					return ui.Row(c).MinWidth(0).MinHeight(em(c, 40)).Gap(em(c, 8)).Padding(em(c, 4), em(c, 4), em(c, 4), em(c, 12)).
						Radius(em(c, 8)).Background(look.well).AlignItems(ui.Center).Role(ui.RoleGroup).Label(locales.A11yModelFolder()).Children(func() {
						icon(c, "folder").TextColor(t.TextMuted).Shrink(0)
						elidedText(c, path).Font(monoFont).FontSize(em(c, captionSize)).Grow(1).MinWidth(0)
						lobeButton(c, locales.ModelChooseFolder()).MinHeight(em(c, 30)).Height(em(c, 30)).Padding(0, em(c, 12)).Label(locales.A11yModelChooseFolder()).Shrink(0).Disabled(a.busy || modelActive).OnClick(func() { a.pickModelDir(model) })
					})
				})
				if dl != nil && (modelActive || dl.phase == modelDownloadFailed || dl.phase == modelDownloadCancelled) {
					ui.Column(c).Background(look.well).Radius(em(c, 8)).Padding(em(c, 10), em(c, 12)).Gap(em(c, 8)).Shrink(0).Children(func() {
						switch {
						case modelActive:
							ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
								ui.Text(c, modelStageLabel(dl.stage)).FontSize(em(c, captionSize)).FontWeight(500).Shrink(0)
								if dl.file != "" {
									elidedText(c, dl.file).Font(monoFont).FontSize(em(c, captionSize)).TextColor(t.TextMuted).Grow(1).MinWidth(0)
								} else {
									ui.Spacer(c)
								}
								if dl.total > 0 {
									muted(c, formatModelSize(dl.done)+" / "+formatModelSize(dl.total)).FontSize(em(c, captionSize)).FontFeatures("tnum").NoWrap().Shrink(0)
								}
								if dl.stage == models.StageDownload {
									if speed := formatModelSpeed(dl.speedBPS); speed != "" {
										muted(c, speed).FontSize(em(c, captionSize)).FontFeatures("tnum").NoWrap().Shrink(0)
									}
								}
								muted(c, locales.Percent(dl.percent())).FontSize(em(c, captionSize)).FontFeatures("tnum").NoWrap().Shrink(0)
							})
							lobeProgress(c, dl.fraction()).Label(locales.A11yModelDownloadProgress())
						case dl.phase == modelDownloadFailed:
							ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
								icon(c, "triangle-alert").TextColor(t.Danger).Shrink(0)
								elidedText(c, dl.err).FontSize(em(c, captionSize)).TextColor(t.Danger).Tooltip(dl.err).Grow(1).MinWidth(0)
							})
						case dl.phase == modelDownloadCancelled:
							ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
								icon(c, "info").TextColor(t.TextMuted).Shrink(0)
								muted(c, locales.ModelDownloadCancelled()).FontSize(em(c, captionSize)).Grow(1).MinWidth(0)
								if dl.done > 0 && dl.total > 0 {
									muted(c, formatModelSize(dl.done)+" / "+formatModelSize(dl.total)).FontSize(em(c, captionSize)).FontFeatures("tnum").NoWrap().Shrink(0)
								}
							})
						}
					})
				}
				ui.Column(c).Shrink(1).MinHeight(0).Gap(em(c, 8)).Children(func() {
					ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Shrink(0).Children(func() {
						ui.Text(c, locales.ModelFiles()).FontSize(em(c, captionSize)).FontWeight(500).TextColor(t.TextMuted).IgnoreInput(true).Grow(1)
						countTone := pillNeutral
						if readyFiles == len(model.Files) && len(model.Files) > 0 {
							countTone = pillSuccess
						}
						metaPill(c, fmt.Sprintf("%d / %d", readyFiles, len(model.Files)), countTone)
					})
					ui.Column(c).Shrink(1).MinHeight(0).Background(look.well).Radius(em(c, 8)).Clip().Children(func() {
						ui.Scroll(c).Shrink(1).MinHeight(0).Children(func() {
							ui.Column(c).Padding(em(c, 2), scrollbarLane(c), em(c, 2), em(c, 12)).Children(func() {
								for i, file := range model.Files {
									if i > 0 {
										ui.Divider(c).Background(look.hairline)
									}
									ui.Row(c.Key(i)).Gap(em(c, 10)).AlignItems(ui.Center).MinHeight(em(c, 38)).Children(func() {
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
										elidedText(c, file.Name).Font(monoFont).FontSize(em(c, captionSize)).Grow(1).MinWidth(0)
										muted(c, formatModelSize(file.Size)).FontSize(em(c, captionSize)).FontFeatures("tnum").NoWrap().Shrink(0)
										metaPill(c, statusText, statusTone)
									})
								}
							})
						})
					})
				})
			})
		})
	}, func() {
		lobeButton(c, locales.ModelDelete()).TextColor(t.Danger).Disabled(a.busy || modelActive || assetErr != nil || len(assets) == 0).OnClick(func() { a.modelRecycle = model.ID })
		lobeButton(c, locales.ModelVerify()).Disabled(a.busy || modelActive).OnClick(func() { a.verifyModel(model) })
		ui.Spacer(c)
		downloadWidth, _ := c.MeasureText(0, ui.Span{Text: locales.ModelDownload()})
		readyWidth, _ := c.MeasureText(0, ui.Span{Text: locales.ModelDownloaded()})
		cancelWidth, _ := c.MeasureText(0, ui.Span{Text: locales.ModelCancelDownload()})
		width := max(downloadWidth, readyWidth, cancelWidth) + em(c, iconSize) + c.Theme().Space(8.5) + 2
		switch {
		case modelActive:
			lobeButton(c, locales.ModelCancelDownload()).Width(width).OnClick(func() { a.cancelModelDownload(model.ID) })
		case downloaded:
			iconButton(c, locales.ModelDownloaded(), "download").Width(width).Label(locales.ModelDownload()).Description(locales.ModelDownloaded()).Disabled(true)
		default:
			primaryIconButton(c, locales.ModelDownload(), "download").Width(width).OnClick(func() { a.downloadModel(model) })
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
	}
}
