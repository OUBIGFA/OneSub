package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	mmd "github.com/egoist/mygo/ui/markdown"
	mmdparser "github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/native/action"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

// The docked panel's width in DIP: the default, and the limits that keep
// both the panel and the workspace usable.
const (
	oneBotDefaultWidth     = 380
	oneBotDefaultHeight    = 330
	oneBotMinHeight        = 244
	workspaceMinHeight     = 340
	oneBotMinWidth         = 300
	oneBotMaxWidth         = 640
	workspaceMinWidth      = 860
	oneBotInputMinHeight   = 44
	oneBotInputMaxHeight   = 340
	oneBotInputAutoMinRows = 2
	oneBotInputAutoMaxRows = 9
)

type oneBotPromptPreset struct {
	icon *ui.SVG
	text string
}

// oneBotPanelWidth is the panel's width in this frame, in pixels, within
// the limits for the window's width.
func (a *NativeApp) oneBotPanelWidth() float32 {
	c := ui.Current()
	w := c.Size().Get().Width
	if a.oneBot.width <= 0 {
		saved := float32(a.settings.OneBotWidth)
		if saved <= 0 {
			saved = oneBotDefaultWidth
		}
		a.oneBot.width = em(saved)
	}
	return min(max(a.oneBot.width, em(oneBotMinWidth)), em(oneBotMaxWidth), max(em(oneBotMinWidth), w-em(workspaceMinWidth)-panelGap))
}

// FreeFolio's four positions share a preference between the header and
// settings. Keep the two dimensions separate when changing axes.
func oneBotPositions() []option {
	return []option{{"left", locales.OneBotDockLeft()}, {"right", locales.OneBotDockRight()}, {"top", locales.OneBotDockTop()}, {"bottom", locales.OneBotDockBottom()}}
}
func (a *NativeApp) oneBotPosition() string {
	switch a.settings.OneBotPosition {
	case "left", "top", "bottom":
		return a.settings.OneBotPosition
	}
	return "right"
}
func (a *NativeApp) setOneBotPosition(position string) {
	if position == a.oneBotPosition() || !slices.ContainsFunc(oneBotPositions(), func(o option) bool { return o.ID == position }) {
		return
	}
	a.settings.OneBotPosition = position
	a.saveSettings()
}
func (a *NativeApp) oneBotHorizontal() bool {
	pos := a.oneBotPosition()
	return pos == "top" || pos == "bottom"
}
func (a *NativeApp) oneBotPanelHeight() float32 {
	height := float32(a.settings.OneBotHeight)
	if height <= 0 {
		height = oneBotDefaultHeight
	}
	available := ui.Current().Size().Get().Height - em(toolbarSize+statusBarSize+workspaceMinHeight) - 3*panelGap
	return min(max(em(oneBotMinHeight), em(height)), max(em(oneBotMinHeight), available))
}
func (a *NativeApp) oneBotCloseIcon() *ui.SVG {
	switch a.oneBotPosition() {
	case "left":
		return lucide.PanelLeftClose()
	case "top":
		return lucide.PanelTopClose()
	case "bottom":
		return lucide.PanelBottomClose()
	}
	return lucide.PanelRightClose()
}

func (a *NativeApp) workspaceSize() (float32, float32) {
	size := ui.Current().Size().Get()
	w, h := size.Width, size.Height
	if a.settings.OneBotOpen && !a.playerFullscreen {
		if a.oneBotHorizontal() {
			h -= a.oneBotPanelHeight() + panelGap
		} else {
			w -= a.oneBotPanelWidth() + panelGap
		}
	}
	return w, h
}
func (a *NativeApp) withOneBot(look studio, workspace func()) {
	c := ui.Current()
	if !a.settings.OneBotOpen {
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(workspace)
		return
	}
	pos := a.oneBotPosition()
	vertical := a.oneBotHorizontal()
	second := pos == "right" || pos == "bottom"
	size, reset := a.oneBotPanelWidth(), em(oneBotDefaultWidth)
	minPanel, maxPanel, minWork := em(oneBotMinWidth), em(oneBotMaxWidth), em(workspaceMinWidth)
	if vertical {
		size, reset = a.oneBotPanelHeight(), em(oneBotDefaultHeight)
		minPanel, maxPanel, minWork = em(oneBotMinHeight), 0, em(workspaceMinHeight)
	}
	firstPane := func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.MinWidth(0)).Children(workspace)
	}
	secondPane := func() { a.oneBotPanel(look) }
	limits := ui.SplitLimits{FirstMin: minWork, SecondMin: minPanel, SecondMax: maxPanel}
	if !second {
		firstPane, secondPane = secondPane, firstPane
		limits = ui.SplitLimits{FirstMin: minPanel, FirstMax: maxPanel, SecondMin: minWork}
	}
	studioSplit(vertical, second, &size, panelGap, reset, limits, firstPane, secondPane, func() {
		if vertical {
			a.settings.OneBotHeight = float64(size / em(1))
		} else {
			a.oneBot.width = size
			a.settings.OneBotWidth = float64(size / em(1))
		}
		a.schedulePrefsSave(c)
	}).Style(style.Grow(1))
}

func oneBotSizes() []option {
	return []option{{"", "13"}, {"14", "14"}, {"16", "16"}, {"18", "18"}, {"20", "20"}}
}

func (a *NativeApp) oneBotWorkspaceLabel() string {
	labels := []string{locales.StudioTranslate(), locales.StudioCut(), locales.StudioVoice(), locales.StudioNodes(), locales.StudioDeliver()}
	return labels[min(max(a.studioPage, 0), len(labels)-1)]
}

func (a *NativeApp) oneBotModelLabel() string {
	if phase, _, err := a.settings.OneBotPhase(); err == nil {
		return phase.Model
	}
	return ""
}

// oneBotExamples are workspace-tailored quick prompts shown in the empty state
// and quick-prompt menu. Never uses lucide.Sparkles (reserved for topbar anchor).
func (a *NativeApp) oneBotExamples() []oneBotPromptPreset {
	switch a.studioPage {
	case 1:
		return []oneBotPromptPreset{
			{lucide.Scissors(), locales.OneBotExampleCutFillers()},
			{lucide.Bookmark(), locales.OneBotExampleMarkers()},
			{lucide.Zap(), locales.OneBotExampleCutPauses()},
			{lucide.FileText(), locales.OneBotExampleSummary()},
		}
	case 2:
		return []oneBotPromptPreset{
			{lucide.Edit3(), locales.OneBotExampleShorten()},
			{lucide.Search(), locales.OneBotExampleName()},
			{lucide.Eraser(), locales.OneBotExampleFillers()},
		}
	case 3:
		return []oneBotPromptPreset{
			{lucide.Workflow(), locales.OneBotExampleBuildDrama()},
			{lucide.Users(), locales.OneBotExampleAddEntities()},
			{lucide.LayoutGrid(), locales.OneBotExampleTidyCanvas()},
			{lucide.GitBranch(), locales.OneBotExampleReviewCanvas()},
		}
	}
	return []oneBotPromptPreset{
		{lucide.Eraser(), locales.OneBotExampleFillers()},
		{lucide.Search(), locales.OneBotExampleName()},
		{lucide.ListChecks(), locales.OneBotExampleCheck()},
		{lucide.Edit3(), locales.OneBotExamplePolish()},
	}
}

func (a *NativeApp) oneBotCheckedCount() int {
	if a.snapshot == nil {
		return 0
	}
	count := 0
	for _, cue := range a.activeDocument().Cues {
		if a.subtitleChecked[a.subtitleTab][cue.ID] {
			count++
		}
	}
	return count
}

// estimateOneBotInputHeight gives a smooth starting height in pixels when the
// user begins dragging from auto-grow mode without reading previous Bounds.
func (a *NativeApp) estimateOneBotInputHeight(minH, maxH float32) float32 {
	lines := max(strings.Count(a.oneBot.input, "\n")+1, oneBotInputAutoMinRows)
	width := a.oneBotPanelWidth() - em(2*panelPad+28)
	if width > em(80) && a.oneBot.input != "" {
		approxCharsPerLine := max(int(width/em(10)), 14)
		wrapped := 0
		for _, para := range strings.Split(a.oneBot.input, "\n") {
			n := utf8.RuneCountInString(para)
			wrapped += max((n+approxCharsPerLine-1)/approxCharsPerLine, 1)
		}
		lines = max(lines, wrapped)
	}
	lines = min(lines, oneBotInputAutoMaxRows)
	estimated := float32(lines)*em(20) + em(12)
	return min(max(estimated, minH), maxH)
}

func formatDurationShort(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", max(int64(1), ms))
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
}

func (a *NativeApp) oneBotPanel(look studio) {
	b := &a.oneBot

	if !b.inputHeightLoaded {
		if a.settings.OneBotInputHeight > 0 {
			b.inputHeight = em(float32(a.settings.OneBotInputHeight))
		}
		b.inputHeightLoaded = true
	}
	workbenchPanel(look, func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Label(locales.OneBotTitle()).Children(func() {
			panelHeader(func() {
				if len(a.settings.OneBotAssistants) > 0 {
					idSelectWithProps(&a.settings.OneBotRole, a.oneBotRoleOptions(), pickerOptions{Borderless: true, Size: lobeTheme.Small}).Label(locales.OneBotAssistants()).Style(style.Grow(1), style.MinWidth(0)).OnChange(viewAction(a.saveSettings))
				} else {
					panelTitle(locales.OneBotTitle())
					if a.oneBotHorizontal() || a.oneBotPanelWidth() >= em(348) {
						metaPill(a.oneBotWorkspaceLabel(), pillViolet)
					}
				}
			}, nil, func() {
				drawerBtn := svgToolIcon(locales.OneBotHistoryMenu(), lucide.History(), em(26)).
					Disabled(b.running && !b.drawerOpen).
					OnClick(viewAction(func() { a.loadOneBotHistory(); b.confirmDelete = ""; b.drawerOpen = !b.drawerOpen }))
				if b.drawerOpen {
					drawerBtn.Style(style.Background(look.selected)).Style(style.TextColor(style.Palette.Accent))
				}
				svgToolIcon(locales.OneBotNew(), lucide.SquarePen(), em(26)).Tooltip(tooltipWithShortcut(locales.OneBotNew(), "/new")).Disabled(b.running || (len(b.entries) == 0 && b.input == "" && len(b.mentions) == 0)).OnClick(viewAction(a.newOneBotConversation))
				a.oneBotSessionMoreMenu()
				svgToolIcon(locales.OneBotSettings(), lucide.Settings2(), em(26)).OnClick(viewAction(func() {
					a.reloadTranslationProfiles()
					a.settingsTab, a.settingsOpen = oneBotTab, true
				}))
				svgToolIcon(locales.OneBotClose(), a.oneBotCloseIcon(), em(26)).OnClick(viewAction(a.toggleOneBot))
			})
			body := ui.Column().Style(style.Grow(1), style.MinHeight(0))
			if a.oneBotHorizontal() {
				body.Style(style.Direction(style.Horizontal))
			}
			body.Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
					a.oneBotContextBar(look)
					if b.drawerOpen {
						a.oneBotSessionDrawer(look)
						return
					}
					ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).TrackScroll(b.scroll.raw()).Children(func() {
						ui.Column().Style(style.Padding(em(10), em(panelPad)+scrollbarLane(), em(14), em(panelPad)), style.Gap(em(10))).Children(func() {
							if len(b.livePlan) > 0 {
								a.oneBotLivePlanCard(look)
							}
							if len(b.entries) == 0 && b.question == nil && !(a.oneBotHorizontal() && (b.mentionOpen || b.err != "" || b.resumable || len(b.queued) > 0)) {
								a.oneBotEmptyView(look)
							}
							lastAssistant := -1
							for i := len(b.entries) - 1; i >= 0; i-- {
								if !b.entries[i].user && !b.entries[i].tool {
									lastAssistant = i
									break
								}
							}
							for i := 0; i < len(b.entries); {
								// Group 2+ consecutive completed read-only tool checks into a
								// compact expandable OpenTV-style inspection summary row.
								if b.entries[i].tool && b.entries[i].done && b.entries[i].readOnly && !b.entries[i].failed && !b.entries[i].expanded {
									j := i + 1
									for j < len(b.entries) && b.entries[j].tool && b.entries[j].done && b.entries[j].readOnly && !b.entries[j].failed && !b.entries[j].expanded {
										j++
									}
									if j-i >= 2 {
										a.oneBotPrepGroupView(i, j, look)
										i = j
										continue
									}
								}
								streaming := b.running && i == len(b.entries)-1 && !b.entries[i].user && !b.entries[i].tool
								a.oneBotEntryView(&b.entries[i], look, i == lastAssistant, streaming)
								i++
							}
							if a.oneBotHorizontal() {
								a.oneBotRunControls(look)
							}
							if p := b.question; p != nil {
								a.oneBotChoiceCardView(p.card, look)
							} else if b.running && (len(b.entries) == 0 || b.entries[len(b.entries)-1].user || b.entries[len(b.entries)-1].tool) {
								ui.Row().Style(style.Gap(em(6)), style.Align(style.Center), style.Padding(em(4), em(2))).Children(func() {
									ui.Icon(lucide.Loader2()).Style(style.Width(em(iconSize)), style.Height(em(iconSize)), style.TextColor(style.Palette.Accent), style.NoShrink(true))
									muted(locales.OneBotWorking() + "…").Style(style.FontSize(em(captionSize)))
								})
							}
						})
					})
				})
				controls := ui.Column().Style(style.NoShrink(true), style.MinHeight(0))
				if a.oneBotHorizontal() {
					controls.Style(style.Width(min(em(520), ui.Current().Size().Get().Width*0.43)), style.Justify(style.End))
				}
				controls.Children(func() {
					if !a.oneBotHorizontal() {
						a.oneBotRunControls(look)
					}
					a.oneBotComposerView(look)
				})
			})
		})
	})
}

func (a *NativeApp) oneBotSessionMoreMenu() {
	b := &a.oneBot
	props := menuContent{
		ItemsFunc: func() []commandItem {
			items := []commandItem{}
			for _, o := range oneBotPositions() {
				items = append(items, commandItem{Key: "dock:" + o.ID, Label: o.Label, Checkable: true, Checked: o.ID == a.oneBotPosition()})
			}
			items = append(items, commandItem{Divider: true}, commandItem{Key: "follow", Label: locales.OneBotFollow(), Checkable: true, Checked: !a.settings.OneBotNoFollow}, commandItem{Key: "enter", Label: locales.OneBotEnterSend(), Checkable: true, Checked: a.settings.OneBotEnterSend})
			return append(items, []commandItem{
				{Divider: true},
				{Key: "clear", Hotkey: "/clear", Label: locales.OneBotClearContext(), Icon: lucide.Eraser(), Disabled: b.running || len(b.history) == 0},
				{Key: "compact", Hotkey: "/compact", Label: locales.OneBotCompactContext(), Icon: lucide.Minimize2(), Disabled: b.running || len(b.history) < 2},
				{Key: "export", Hotkey: "/export", Label: locales.OneBotExportMarkdown(), Icon: lucide.Download(), Disabled: len(b.entries) == 0},
			}...)
		},
	}
	popupCommands(props, func(tr ui.Element) {
		lobeAction.StyleActionIcon(tr, lucide.MoreHorizontal(), lobeAction.ActionIconProps{
			Size:      lobeTheme.Middle,
			Title:     locales.OneBotSessionTools(),
			IconLabel: locales.A11yIconOf(locales.OneBotSessionTools()),
		}).Style(style.Width(em(26)), style.Height(em(26))).Tooltip(locales.OneBotSessionTools())
	}, func(chosen string) {
		if strings.HasPrefix(chosen, "dock:") {
			a.setOneBotPosition(strings.TrimPrefix(chosen, "dock:"))
			return
		}
		switch chosen {
		case "follow":
			a.settings.OneBotNoFollow = !a.settings.OneBotNoFollow
			a.saveSettings()
		case "enter":
			a.settings.OneBotEnterSend = !a.settings.OneBotEnterSend
			a.saveSettings()
		case "clear":
			a.clearOneBotContext()
		case "compact":
			a.compactOneBotContext()
		case "export":
			a.exportOneBotMarkdown()
		}
	})
}

func (a *NativeApp) oneBotSessionDrawer(look studio) {
	b := &a.oneBot

	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(em(8), em(panelPad)), style.Gap(em(6)), style.Background(look.well), style.Shadow(style.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Label(locales.OneBotHistoryMenu()).Children(func() {
		ui.Row().Style(style.Gap(em(6)), style.Align(style.Center)).Children(func() {
			textField(&b.drawerQuery).Placeholder(locales.OneBotSessionSearch()).Style(style.Grow(1)).Style(style.MinWidth(0))
			if len(b.sessions) > 0 {
				lobeAction.ActionIcon(lucide.Trash(), lobeAction.ActionIconProps{
					Variant:   lobeAction.ActionIconBorderless,
					Size:      lobeTheme.Small,
					Title:     locales.OneBotHistoryClear(),
					IconLabel: locales.A11yIconOf(locales.OneBotHistoryClear()),
				}).Style(style.Width(em(24)), style.Height(em(24))).Disabled(b.running).OnClick(viewAction(func() { b.confirmDelete = "all" }))
			}
		})
		if b.confirmDelete != "" {
			ui.Column().Style(style.Gap(em(6))).Children(func() {
				target := locales.OneBotHistoryClear()
				for _, s := range b.sessions {
					if s.id == b.confirmDelete {
						target = s.title
						break
					}
				}
				elidedText(target).Tooltip(target).Style(style.MinWidth(0), style.FontSize(em(captionSize)))
				ui.Row().Style(style.Align(style.Center), style.Gap(em(6))).Children(func() {
					lobeQuietButton(locales.ActionCancel()).OnClick(viewAction(func() { b.confirmDelete = "" }))
					lobeButton(locales.OneBotConfirmRecycle()).OnClick(viewAction(func() {
						if b.confirmDelete == "all" {
							a.clearOneBotHistory(mygo.Shell.TrashItem)
						} else {
							a.deleteOneBotSession(b.confirmDelete, mygo.Shell.TrashItem)
						}
						b.confirmDelete = ""
					}))
				})
			})
		} else {
			muted(locales.OneBotHistoryNotice()).Style(style.FontSize(em(captionSize)))
		}
		q := strings.ToLower(strings.TrimSpace(b.drawerQuery))
		shown := 0
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Gap(em(4)), style.Padding(0, scrollbarLane(), 0, 0)).Children(func() {
				for _, sess := range b.sessions {
					if !matchAllQueryTerms(sess.searchText, q) {
						continue
					}
					shown++
					sessID := sess.id
					active := sessID == b.activeSession
					bg := look.panel
					if active {
						bg = look.selected
					}
					ui.Row().Key("sess-"+sessID).Style(style.Gap(em(4)), style.Align(style.Center), style.Padding(em(5), em(8)), style.Radius(em(6)), style.Background(bg), style.BorderWidth(1), style.BorderColor(look.hairline)).Children(func() {
						if b.renamingSession == sessID {
							textField(&b.renameDraft).Style(style.Grow(1)).Style(style.MinWidth(0))
							lobeAction.ActionIcon(lucide.Check(), lobeAction.ActionIconProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small, Title: locales.ActionConfirm()}).Style(style.Width(em(20)), style.Height(em(20))).OnClick(viewAction(func() {
								a.renameOneBotSession(sessID, b.renameDraft)
								b.renamingSession = ""
							}))
							lobeAction.ActionIcon(lucide.X(), lobeAction.ActionIconProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small, Title: locales.ActionCancel()}).Style(style.Width(em(20)), style.Height(em(20))).OnClick(viewAction(func() {
								b.renamingSession = ""
							}))
							return
						}
						btn := ui.ButtonBase().Style(style.Grow(1), style.MinWidth(0), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer)).Label(sess.title).Disabled(b.running).OnClick(viewAction(func() {
							a.switchOneBotSession(sessID)
						}))
						btn.Children(func() {
							if sess.pinned {
								ui.Icon(lucide.Pin()).Style(style.Width(em(11)), style.Height(em(11)), style.TextColor(style.Palette.Accent), style.NoShrink(true))
							}
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(em(3))).Children(func() {
								elidedText(sess.title).Style(style.FontSize(em(captionSize)), style.FontWeight(500), style.TextColor(style.Palette.Text)).Tooltip(sess.title)
								if snippet := extractHistoryMatchSnippet(sess.searchText, q); snippet != "" {
									elidedText(snippet).Style(style.FontSize(em(11)), style.TextColor(style.Palette.TextMuted)).Tooltip(snippet)
								}
							})
						})
						pinBtn := lobeAction.ActionIcon(lucide.Pin(), lobeAction.ActionIconProps{
							Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small, Active: sess.pinned,
							Title: locales.OneBotPinSession(), IconLabel: locales.A11yIconOf(locales.OneBotPinSession()),
						}).Style(style.Width(em(20)), style.Height(em(20))).OnClick(viewAction(func() { a.togglePinOneBotSession(sessID) }))
						if sess.pinned {
							pinBtn.Style(style.TextColor(style.Palette.Accent))
						}
						lobeAction.ActionIcon(lucide.Pencil(), lobeAction.ActionIconProps{
							Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
							Title: locales.OneBotRenameSession(), IconLabel: locales.A11yIconOf(locales.OneBotRenameSession()),
						}).Style(style.Width(em(20)), style.Height(em(20))).OnClick(viewAction(func() {
							b.renamingSession = sessID
							b.renameDraft = sess.title
						}))
						lobeAction.ActionIcon(lucide.Trash2(), lobeAction.ActionIconProps{
							Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
							Title: locales.OneBotDeleteSession(), IconLabel: locales.A11yIconOf(locales.OneBotDeleteSession()),
						}).Style(style.Width(em(20)), style.Height(em(20))).Disabled(b.running).OnClick(viewAction(func() { b.confirmDelete = sessID }))
					})
				}
				if shown == 0 {
					muted(locales.OneBotHistoryEmpty()).Style(style.FontSize(em(captionSize)))
				}
			})
		})
	})
}

func (a *NativeApp) oneBotLivePlanCard(look studio) {
	b := &a.oneBot

	done := 0
	for _, s := range b.livePlan {
		if s.Status == "completed" {
			done++
		}
	}
	collapsed := &b.planCollapsed
	ui.Column().Style(style.Radius(em(8)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(look.hairline), style.Overflow(style.Clip)).Label(locales.OneBotLivePlan()).Children(func() {
		head := ui.ButtonBase().Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Padding(em(7), em(10)), style.Cursor(style.CursorPointer)).Label(locales.OneBotLivePlan())
		{
			head.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.55))))
		}
		head.OnClick(viewAction(func() { *collapsed = !*collapsed }))
		head.Children(func() {
			ui.Icon(lucide.ListTodo()).Style(style.Width(em(13)), style.Height(em(13)), style.TextColor(style.Palette.Accent), style.NoShrink(true))
			ui.Text(locales.OneBotLivePlan()).Style(style.FontSize(em(captionSize)), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			metaPill(fmt.Sprintf("%d/%d", done, len(b.livePlan)), pillNeutral)
			chev := lucide.ChevronDown()
			if *collapsed {
				chev = lucide.ChevronRight()
			}
			ui.Icon(chev).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		})
		if !*collapsed {
			ui.Divider().Style(style.Background(look.hairline))
			ui.Column().Style(style.Padding(em(6), em(10), em(8), em(10)), style.Gap(em(4))).Children(func() {
				for i, step := range b.livePlan {
					ui.Row().Key(i).Style(style.Gap(em(6)), style.Align(style.Start)).Children(func() {
						ic, col, txtCol := lucide.Circle(), style.Palette.TextMuted, style.Palette.TextMuted
						switch step.Status {
						case "completed":
							ic, col, txtCol = lucide.CheckCircle2(), style.Palette.Success, style.Palette.TextMuted
						case "in_progress":
							ic, col, txtCol = lucide.Loader2(), style.Palette.Accent, style.Palette.Text
						}
						ui.Icon(ic).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(col), style.Margin(em(2), 0, 0, 0), style.NoShrink(true))
						tx := ui.Text(step.Content).Style(style.FontSize(em(captionSize)), style.TextColor(txtCol), style.Grow(1), style.MinWidth(0))
						if step.Status == "completed" {
							tx.Style(style.Strikethrough(true))
						}
					})
				}
			})
		}
	})
}

func (a *NativeApp) oneBotPrepGroupView(start, end int, look studio) {
	b := &a.oneBot

	open := &b.entries[start].expanded
	var totalMs int64
	for i := start; i < end; i++ {
		totalMs += b.entries[i].durationMs
	}
	count := end - start
	title := locales.OneBotPrepGroup(count)
	ui.Column().Style(style.Radius(em(8)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(look.hairline), style.Overflow(style.Clip)).Children(func() {
		head := ui.ButtonBase().Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Padding(em(6), em(8)), style.Cursor(style.CursorPointer)).Label(title)
		{
			head.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.6))))
		}
		head.OnClick(viewAction(func() { *open = !*open }))
		head.Children(func() {
			ui.Icon(lucide.Check()).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(style.Palette.Success), style.NoShrink(true))
			ui.Text(title).Style(style.FontSize(em(captionSize)), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			if totalMs > 0 {
				ui.Text(formatDurationShort(totalMs)).Style(style.Font(monoFont), style.FontSize(em(10.5)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			}
			chev := lucide.ChevronRight()
			if *open {
				chev = lucide.ChevronDown()
			}
			ui.Icon(chev).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		})
		if *open {
			ui.Divider().Style(style.Background(look.hairline))
			ui.Column().Style(style.Padding(em(6), em(6)), style.Gap(em(4))).Children(func() {
				for i := start; i < end; i++ {
					a.oneBotToolStepView(&b.entries[i], look)
				}
			})
		}
	})
}

func (a *NativeApp) oneBotContextBar(look studio) {
	ui.Row().Style(style.Padding(em(6), em(panelPad)), style.Gap(em(6)), style.Align(style.Center), style.NoShrink(true), style.Shadow(style.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
		shown := false
		if a.studioPage == 1 {
			p := &a.production
			if p.node(p.sequence) != nil {
				metaPill(locales.OneBotContextTimeline(durationSeconds(p.end()), len(p.clips)), pillNeutral)
				shown = true
			}
		}
		if a.studioPage == 3 {
			p := &a.production
			if len(p.graph.Nodes) > 0 {
				metaPill(locales.OneBotContextNodes(len(p.graph.Nodes)), pillNeutral)
				shown = true
			}
			if sel := p.node(p.selected); sel != nil {
				selLabel := kindLabel(sel.Kind)
				if strings.TrimSpace(sel.Name) != "" {
					selLabel = strings.TrimSpace(sel.Name)
				}
				pill := metaPill("@"+selLabel, pillAccent).Style(style.Cursor(style.CursorPointer)).Tooltip(locales.OneBotMentionAdd())
				pill.OnClick(viewAction(func() {
					a.addOneBotMention(oneBotMention{Kind: "node", ID: sel.ID, Label: selLabel})
				}))
				shown = true
			}
		}
		if a.snapshot != nil && a.studioPage != 3 {
			if orig := len(a.oneBotTrackDoc("original").Cues); orig > 0 {
				metaPill(locales.OneBotContextLines(locales.OneBotTrackOriginal(), orig), pillNeutral)
				shown = true
			}
			if trans := len(a.oneBotTrackDoc("translation").Cues); trans > 0 {
				metaPill(locales.OneBotContextLines(locales.OneBotTrackTranslation(), trans), pillNeutral)
				shown = true
			}
			if checked := a.oneBotCheckedCount(); checked > 0 {
				pill := metaPill(locales.OneBotContextChecked(checked), pillAccent).Style(style.Cursor(style.CursorPointer)).Tooltip(locales.OneBotMentionChecked())
				pill.OnClick(viewAction(func() {
					a.oneBot.input = locales.OneBotMentionChecked() + " "
					a.oneBot.focus = true
				}))
				shown = true
			}
		}
		if !shown {
			muted(locales.OneBotContextEmpty()).Style(style.FontSize(em(captionSize)), style.SingleLine(true), style.MinWidth(0))
		}
	})
}

func oneBotCardFill(look studio) style.Color {
	c := ui.Current()
	t := c.Theme()
	if c.Preferences().HighContrast {
		return style.Palette.Background
	}
	if t.Dark {
		return style.Palette.Surface
	}
	return look.well
}

func oneBotComposerSurface(look studio) (bg, border style.Color) {
	c := ui.Current()
	t := c.Theme()
	if c.Preferences().HighContrast {
		return style.Palette.Background, style.Palette.Border
	}
	if t.Dark {
		return t.Surface.Mix(t.SurfaceHover, 0.55), t.Border.Mix(t.Text, 0.12)
	}
	return look.panel, style.Palette.Border
}

func (a *NativeApp) oneBotEmptyView(look studio) {
	c := ui.Current()
	b := &a.oneBot

	cardBg := oneBotCardFill(look)
	ui.Column().Style(style.Padding(em(8), 0, 0, 0), style.Gap(em(12))).Children(func() {
		ui.Text(locales.OneBotEmpty()).Style(style.FontSize(em(bodySize)), style.TextColor(style.Palette.TextMuted), style.LineHeight(1.5))
		ui.Column().Style(style.Gap(em(6))).Children(func() {
			for i, example := range a.oneBotExamples() {
				card := ui.ButtonBase().Key(i).Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(em(8)), style.Align(style.Center), style.Justify(style.Start), style.Padding(em(8), em(10)), style.Radius(em(8)), style.Background(cardBg), style.Cursor(style.CursorPointer)).Label(example.text)
				iconInk := style.Palette.TextMuted
				{
					card.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
				}
				if c.Preferences().HighContrast {
					card.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
				}
				card.OnClick(viewAction(func() { b.input, b.focus = example.text, true }))
				card.Children(func() {
					ui.Icon(example.icon).Style(style.Width(em(iconSize)), style.Height(em(iconSize)), style.TextColor(iconInk), style.NoShrink(true))
					ui.Text(example.text).Style(style.FontSize(em(bodySize)), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
					ui.Icon(lucide.CornerDownLeft()).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				})
			}
		})
	})
}

func (a *NativeApp) oneBotEntryView(e *oneBotEntry, look studio, isLastAssistant, streaming bool) {
	c := ui.Current()
	switch {
	case e.user:
		ui.Column().Style(style.Margin(0, 0, 0, em(16)), style.Gap(em(4))).Children(func() {
			card := ui.Column().Style(style.Padding(em(8), em(11)), style.Radius(em(10)), style.Background(oneBotCardFill(look)))
			if c.Preferences().HighContrast {
				card.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
			}
			card.Children(func() {
				ui.Text(e.text).Style(style.FontSize(em(bodySize)), style.LineHeight(1.45))
			})
			ui.Row().Style(style.Gap(em(2)), style.Justify(style.End), style.Align(style.Center)).Children(func() {
				lobeAction.CopyButton(e.text, lobeAction.CopyButtonProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small})
				lobeAction.ActionIcon(lucide.Pencil(), lobeAction.ActionIconProps{
					Variant:   lobeAction.ActionIconBorderless,
					Size:      lobeTheme.Small,
					Title:     locales.OneBotReusePrompt(),
					IconLabel: locales.A11yIconOf(locales.OneBotReusePrompt()),
				}).Disabled(a.oneBot.running).OnClick(viewAction(func() { a.reuseOneBotPrompt(e.text) }))
			})
		})
	case e.tool:
		a.oneBotToolStepView(e, look)
	default:
		ui.Column().Style(style.Gap(em(6))).Children(func() {
			if strings.TrimSpace(e.reasoning) != "" {
				a.oneBotReasoningView(e, look, streaming && strings.TrimSpace(e.text) == "")
			}
			if body := strings.TrimSpace(e.text); body != "" {
				a.oneBotMarkdownView(body, look, streaming)
			}
			if e.choiceCard != nil {
				a.oneBotChoiceCardView(e.choiceCard, look)
			}
			if !streaming && (strings.TrimSpace(e.text) != "" || e.choiceCard != nil) {
				ui.Row().Style(style.Gap(em(6)), style.Align(style.Center)).Children(func() {
					usageText := e.usage
					if e.inputTokens+e.outputTokens > 0 {
						usageText = locales.OneBotUsage(e.steps, e.inputTokens, e.outputTokens)
					}
					if e.model != "" {
						elidedText(e.model).Style(style.FontSize(em(11)), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.Shrink(1), style.MinWidth(0))
						if usageText != "" || e.durationMs > 0 {
							ui.Text("·").Style(style.FontSize(em(11)), style.TextColor(style.Palette.TextMuted.Alpha(0.6)), style.NoShrink(true))
						}
					}
					if usageText != "" {
						muted(usageText).Style(style.FontSize(em(11)), style.SingleLine(true), style.MinWidth(0)).Tooltip(usageText)
					}
					if e.durationMs > 0 {
						ui.Text(formatDurationShort(e.durationMs)).Style(style.Font(monoFont), style.FontSize(em(10.5)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					}
					ui.Spacer()
					if strings.TrimSpace(e.text) != "" {
						lobeAction.CopyButton(strings.TrimSpace(e.text), lobeAction.CopyButtonProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small})
					}
					if isLastAssistant {
						lobeAction.ActionIcon(lucide.RotateCcw(), lobeAction.ActionIconProps{
							Variant:   lobeAction.ActionIconBorderless,
							Size:      lobeTheme.Small,
							Title:     locales.OneBotRegenerate(),
							IconLabel: locales.A11yIconOf(locales.OneBotRegenerate()),
						}).Disabled(a.oneBot.running).OnClick(viewAction(func() {
							a.regenerateOneBot()
							a.oneBot.scroll.ScrollTo(0, 1e9)
						}))
					}
				})
			}
		})
	}
}

func (a *NativeApp) oneBotChoiceCardView(card *oneBotChoiceCard, look studio) {
	if card.Submitted {
		ui.Row().Style(style.Gap(em(6)), style.Align(style.Center), style.Padding(em(7), em(10)), style.Radius(em(8)), style.Background(style.Palette.Success.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(style.Palette.Success.Alpha(0.35))).Children(func() {
			ui.Icon(lucide.CheckCircle2()).Style(style.Width(em(13)), style.Height(em(13)), style.TextColor(style.Palette.Success), style.NoShrink(true))
			elidedText(card.Title+" · "+locales.OneBotChoiceSubmitted()).Style(style.FontSize(em(captionSize)), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
		})
		return
	}
	ui.Column().Style(style.Padding(em(10), em(11)), style.Gap(em(8)), style.Radius(em(10)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.35))).Label(card.Title).Children(func() {
		ui.Row().Style(style.Gap(em(6)), style.Align(style.Center)).Children(func() {
			ui.Text(card.Title).Style(style.FontSize(em(bodySize)), style.FontWeight(600), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
			if len(card.Groups) > 1 {
				modeText := locales.OneBotChoiceShowAll()
				if card.ShowAll {
					modeText = locales.OneBotChoiceStepMode()
				}
				lobeAction.Button(modeText, lobeAction.ButtonProps{Variant: lobeAction.Text, Size: lobeTheme.Small}).OnClick(viewAction(func() {
					card.ShowAll = !card.ShowAll
				}))
			}
		})
		if card.Subtitle != "" {
			muted(card.Subtitle).Style(style.FontSize(em(captionSize)), style.Wrap(true))
		}
		startIdx, endIdx := 0, len(card.Groups)
		if !card.ShowAll && len(card.Groups) > 1 {
			if card.StepIndex < 0 || card.StepIndex >= len(card.Groups) {
				card.StepIndex = 0
			}
			startIdx, endIdx = card.StepIndex, card.StepIndex+1
		}
		for gi := startIdx; gi < endIdx; gi++ {
			grp := card.Groups[gi]
			ui.Column().Key(grp.ID).Style(style.Gap(em(4))).Children(func() {
				ui.Row().Style(style.Gap(em(6)), style.Align(style.Center)).Children(func() {
					ui.Text(grp.Label).Style(style.FontSize(em(captionSize)), style.FontWeight(600), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
					if !card.ShowAll && len(card.Groups) > 1 {
						muted(fmt.Sprintf("%d/%d", gi+1, len(card.Groups))).Style(style.FontSize(em(11)))
					}
				})
				for _, opt := range grp.Options {
					optID := opt.ID
					selected := slices.Contains(card.Selections[grp.ID], optID)
					isDefault := slices.Contains(grp.DefaultOptionIDs, optID)
					bg, border := look.panel, look.hairline
					if selected {
						bg, border = look.selected, style.Palette.Accent
					}
					btn := ui.ButtonBase().Key(optID).Style(style.Width(style.Fill), style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start), style.Gap(em(3)), style.Padding(em(7), em(9)), style.Radius(em(7)), style.Background(bg), style.BorderWidth(1), style.BorderColor(border), style.Cursor(style.CursorPointer)).Label(opt.Label)
					if !selected {
						btn.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
					}
					btn.OnClick(viewAction(func() {
						if grp.SelectionMode == "multi" {
							cur := slices.Clone(card.Selections[grp.ID])
							if idx := slices.Index(cur, optID); idx >= 0 {
								if len(cur) > 1 {
									cur = slices.Delete(cur, idx, idx+1)
								}
							} else {
								cur = append(cur, optID)
							}
							card.Selections[grp.ID] = cur
						} else {
							card.Selections[grp.ID] = []string{optID}
						}
					}))
					btn.Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Gap(em(6)), style.Align(style.Center)).Children(func() {
							ic := lucide.Circle()
							icCol := style.Palette.TextMuted
							if selected {
								ic, icCol = lucide.CheckCircle2(), style.Palette.Accent
							}
							ui.Icon(ic).Style(style.Width(em(13)), style.Height(em(13)), style.TextColor(icCol), style.NoShrink(true))
							ui.Text(opt.Label).Style(style.FontSize(em(captionSize)), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
							if isDefault {
								metaPill(locales.OneBotChoiceRecommended(), pillAccent)
							}
						})
						if opt.Description != "" {
							muted(opt.Description).Style(style.Width(style.Fill), style.FontSize(em(11)), style.Padding(0, 0, 0, em(19)), style.Wrap(true))
						}
					})
				}
			})
		}
		if p := a.oneBot.question; p != nil && p.card == card {
			textField(&p.custom).Label(locales.OneBotCustomAnswer()).Placeholder(locales.OneBotCustomAnswer())
		}
		ui.Row().Style(style.Gap(em(6)), style.Align(style.Center)).Children(func() {
			if !card.ShowAll && len(card.Groups) > 1 {
				if card.StepIndex > 0 {
					lobeQuietButton(locales.OneBotChoicePrev()).OnClick(viewAction(func() { card.StepIndex-- }))
				}
				if card.StepIndex < len(card.Groups)-1 {
					lobeButton(locales.OneBotChoiceNext()).OnClick(viewAction(func() { card.StepIndex++ }))
				}
			}
			ui.Spacer()
			defLabel := card.DefaultActionLabel
			if defLabel == "" {
				defLabel = locales.OneBotChoiceUseDefaults()
			}
			confirmLabel := card.ConfirmActionLabel
			if confirmLabel == "" {
				confirmLabel = locales.OneBotChoiceConfirm()
			}
			if p := a.oneBot.question; p != nil && p.card == card {
				lobeQuietButton(locales.OneBotSkipQuestion()).OnClick(viewAction(func() {
					p.custom = ""
					p.respond("Skipped by the user. Do not infer permission for additional changes.")
				}))
				lobePrimaryButton(confirmLabel).OnClick(viewAction(func() { a.submitOneBotChoiceCard(card, false) }))
			} else if card.isDirty() {
				lobeQuietButton(locales.OneBotChoiceReset()).OnClick(viewAction(func() {
					for _, g := range card.Groups {
						card.Selections[g.ID] = slices.Clone(g.DefaultOptionIDs)
					}
				}))
				lobePrimaryButton(confirmLabel).OnClick(viewAction(func() { a.submitOneBotChoiceCard(card, false) }))
			} else {
				lobePrimaryButton(defLabel).OnClick(viewAction(func() { a.submitOneBotChoiceCard(card, true) }))
			}
		})
	})
}

func (a *NativeApp) oneBotMarkdownView(src string, look studio, streaming bool) {
	c := ui.Current()
	size := em(bodySize)
	if n, err := strconv.Atoi(a.settings.OneBotReplySize); err == nil && n >= 13 && n <= 20 {
		size = em(float32(n))
	}
	opts := &mmd.Options{
		Theme: &mmd.Theme{
			FontSize:            size,
			CodeFont:            monoFont,
			LineHeight:          1.55,
			Text:                style.Palette.Text,
			Muted:               style.Palette.TextMuted,
			Link:                style.Palette.Accent,
			Strong:              style.Palette.Text,
			StrongWeight:        600,
			Code:                style.Palette.Text,
			CodeBackground:      style.Palette.Surface,
			CodeSize:            0.88,
			BlockSpacing:        0.55,
			ItemSpacing:         0.25,
			QuoteBar:            style.Palette.Border,
			QuoteText:           style.Palette.TextMuted,
			QuoteBarWidth:       3,
			Rule:                look.hairline,
			CodeBlockBackground: look.stage,
			CodeBlockBorder:     look.hairline,
			CodeBlockRadius:     em(8),
			TableBorder:         look.hairline,
			TableHeader:         look.well,
			Checkbox:            style.Palette.Accent,
			Headings: [6]mmd.HeadingStyle{
				{Size: 1.22, Weight: 600, Color: style.Palette.Text, Top: 0.6, Bottom: 0.3},
				{Size: 1.14, Weight: 600, Color: style.Palette.Text, Top: 0.5, Bottom: 0.25},
				{Size: 1.07, Weight: 600, Color: style.Palette.Text, Top: 0.4, Bottom: 0.2},
				{Size: 1.02, Weight: 600, Color: style.Palette.Text, Top: 0.3, Bottom: 0.15},
				{Size: 1.0, Weight: 600, Color: style.Palette.Text, Top: 0.25, Bottom: 0.15},
				{Size: 1.0, Weight: 500, Color: style.Palette.TextMuted, Top: 0.25, Bottom: 0.15},
			},
		},
		Reveal: &mmd.Reveal{Unit: mmd.ByCharacter, CatchUp: 90 * time.Millisecond, Fade: 200 * time.Millisecond},
		Resolve: func(in mmdparser.Inline) (string, bool) {
			if in.Kind == mmdparser.Reference && strings.HasPrefix(in.Text, "#") {
				num := strings.TrimPrefix(in.Text, "#")
				if n, err := strconv.Atoi(num); err == nil && n >= 1 {
					return "onesub-line:" + num, true
				}
			}
			return "", false
		},
		OnLink: func(url string) bool {
			if strings.HasPrefix(url, "onesub-line:") {
				if n, err := strconv.Atoi(strings.TrimPrefix(url, "onesub-line:")); err == nil && n >= 1 {
					track := "original"
					if a.subtitleTab == 1 {
						track = "translation"
					}
					a.jumpToOneBotLine(track, n)
					return true
				}
			}
			return false
		},
	}
	if streaming && !c.Preferences().ReduceMotion {
		mmd.Stream(src, false, opts)
		return
	}
	mmd.View(src, opts)
}

func (a *NativeApp) oneBotReasoningView(e *oneBotEntry, look studio, live bool) {
	ui.Column().Style(style.Radius(em(8)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(look.hairline), style.Overflow(style.Clip)).Children(func() {
		label := locales.OneBotReasoning()
		ink := style.Palette.TextMuted
		if live {
			label = locales.OneBotReasoningLive() + "…"
			ink = style.Palette.Accent
		}
		head := ui.ButtonBase().Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Padding(em(6), em(9)), style.Cursor(style.CursorPointer)).Label(label)
		{
			head.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.6))))
		}
		head.OnClick(viewAction(func() { e.reasoningOpen = !e.reasoningOpen }))
		head.Children(func() {
			ui.Icon(lucide.Brain()).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(ink), style.NoShrink(true))
			ui.Text(label).Style(style.FontSize(em(captionSize)), style.FontWeight(500), style.TextColor(ink), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			chev := lucide.ChevronRight()
			if e.reasoningOpen {
				chev = lucide.ChevronDown()
			}
			ui.Icon(chev).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		})
		if e.reasoningOpen {
			ui.Divider().Style(style.Background(look.hairline))
			ui.ScrollView().Style(style.MaxHeight(em(160))).Children(func() {
				ui.Column().Style(style.Background(look.stage), style.Padding(em(7), em(9)+scrollbarLane(), em(8), em(9))).Children(func() {
					ui.Text(strings.TrimSpace(e.reasoning)).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted), style.LineHeight(1.45))
				})
			})
		}
	})
}

func (a *NativeApp) oneBotToolStepView(e *oneBotEntry, look studio) {
	hasDetail := e.args != "" || e.result != ""
	border := look.hairline
	if e.failed {
		border = style.Palette.Danger.Alpha(0.45)
	}
	ui.Column().Style(style.Radius(em(8)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(border), style.Overflow(style.Clip)).Children(func() {
		label := e.text
		if e.toolName != "" {
			label = oneBotToolLabel(e.toolName)
		}
		if !e.done {
			label += "…"
		}
		summary := e.summary
		if e.toolName != "" {
			if e.done {
				summary = a.oneBotToolResultSummary(e.toolName, e.args, e.result, e.failed)
			} else {
				summary = a.oneBotToolArgsSummary(e.toolName, e.args)
			}
		}
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			row := ui.ButtonBase().Style(style.Grow(1), style.MinWidth(0), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Padding(em(6), em(8))).Label(label)
			if hasDetail {
				row.Style(style.Cursor(style.CursorPointer)).OnClick(viewAction(func() { e.expanded = !e.expanded }))
				{
					row.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.65))))
				}
			}
			if e.failed && e.detail != "" {
				row.Tooltip(e.detail)
			}
			row.Children(func() {
				statusIcon := lucide.Check()
				iconInk := style.Palette.Success
				textInk := style.Palette.Text
				switch {
				case !e.done:
					statusIcon, iconInk, textInk = lucide.Clock(), style.Palette.Accent, style.Palette.Text
				case e.failed:
					statusIcon, iconInk, textInk = lucide.AlertCircle(), style.Palette.Danger, style.Palette.Danger
				}
				ui.Icon(statusIcon).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(iconInk), style.NoShrink(true))
				ui.Text(label).Style(style.FontSize(em(groupHeadingSize)), style.FontWeight(500), style.TextColor(textInk), style.SingleLine(true), style.NoShrink(true))
				if summary != "" {
					elidedText(summary).Style(style.FontSize(em(11)), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
				} else {
					ui.Spacer()
				}
				if e.done && e.durationMs > 0 {
					ui.Text(formatDurationShort(e.durationMs)).Style(style.Font(monoFont), style.FontSize(em(10.5)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				}
				if hasDetail {
					chev := lucide.ChevronRight()
					if e.expanded {
						chev = lucide.ChevronDown()
					}
					ui.Icon(chev).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				}
			})
			if e.nodeID != "" && a.production.node(e.nodeID) != nil {
				nid := e.nodeID
				lobeAction.ActionIcon(lucide.Crosshair(), lobeAction.ActionIconProps{
					Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
					Title: locales.OneBotLocateNode(), IconLabel: locales.A11yIconOf(locales.OneBotLocateNode()),
				}).Style(style.Width(em(22)), style.Height(em(22))).Style(style.MarginRight(em(4))).OnClick(viewAction(func() { a.focusOneBotNode(nid) }))
			}
		})
		if e.expanded && hasDetail {
			ui.Divider().Style(style.Background(look.hairline))
			ui.ScrollView().Style(style.MaxHeight(em(140))).Children(func() {
				ui.Column().Style(style.Background(look.stage), style.Padding(em(7), em(9)+scrollbarLane(), em(8), em(9)), style.Gap(em(6))).Children(func() {
					if e.args != "" {
						ui.Column().Style(style.Gap(em(2))).Children(func() {
							ui.Text(locales.OneBotToolArgs()).Style(style.FontSize(em(10.5)), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
							ui.Text(clipOneBotPreview(e.args, 1200)).Style(style.Font(monoFont), style.FontSize(em(11)), style.TextColor(style.Palette.Text))
						})
					}
					if e.result != "" {
						ui.Column().Style(style.Gap(em(2))).Children(func() {
							ui.Text(locales.OneBotToolOutput()).Style(style.FontSize(em(10.5)), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
							ink := style.Palette.TextMuted
							if e.failed {
								ink = style.Palette.Danger
							}
							ui.Text(clipOneBotPreview(e.result, 1600)).Style(style.Font(monoFont), style.FontSize(em(11)), style.TextColor(ink))
						})
					}
				})
			})
		}
	})
}

func clipOneBotPreview(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	return string([]rune(s)[:maxRunes]) + "…"
}

func oneBotGraphOpLabel(op oneBotGraphOp) string {
	switch op.Kind {
	case "entity":
		if op.Entity != nil {
			return locales.OneBotGraphAddEntity(op.Entity.Name)
		}
	case "batch_build":
		if op.Batch != nil {
			return locales.OneBotGraphBatchBuild(len(op.Batch.Nodes))
		}
	case "layout":
		return locales.NodeAutoLayout()
	}
	return op.Summary
}

// oneBotChangesView lists the staged changes above the input, with collapsible
// diff review, jump-to-line/node navigation, per-item discard, and one primary action.
func (a *NativeApp) oneBotChangesView(look studio) {
	b := &a.oneBot
	ch := b.changes

	applyDisabled := b.running || (ch.textCount() > 0 && a.workbenchBusy() && len(ch.graphOps) == 0 && len(ch.ranges) == 0 && len(ch.markers) == 0)
	ui.Column().Style(style.Padding(em(8), em(panelPad)), style.Gap(em(8)), style.NoShrink(true), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Label(locales.OneBotChanges(ch.count())).Children(func() {
		if ch.count() > 0 {
			toggleLabel := locales.OneBotCollapseChanges()
			chev := lucide.ChevronDown()
			if b.changesCollapsed {
				toggleLabel = locales.OneBotExpandChanges()
				chev = lucide.ChevronRight()
			}
			header := ui.ButtonBase().Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Start), style.Gap(em(6)), style.Cursor(style.CursorPointer)).Label(toggleLabel)
			header.OnClick(viewAction(func() { b.changesCollapsed = !b.changesCollapsed }))
			header.Children(func() {
				ui.Icon(lucide.ListChecks()).Style(style.Width(em(13)), style.Height(em(13)), style.TextColor(style.Palette.Accent), style.NoShrink(true))
				designHeading(locales.OneBotChanges(ch.count()), groupHeadingSize, 3).Style(style.Grow(1), style.MinWidth(0))
				ui.Icon(chev).Style(style.Width(em(13)), style.Height(em(13)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			})
			if !b.changesCollapsed {
				bothTracks := len(ch.text["original"]) > 0 && len(ch.text["translation"]) > 0
				ui.ScrollView().Style(style.MaxHeight(em(220))).Children(func() {
					ui.Column().Style(style.Gap(em(6)), style.Padding(0, scrollbarLane(), 0, 0)).Children(func() {
						if len(ch.graphOps) > 0 {
							ui.Column().Style(style.Gap(em(4))).Children(func() {
								ui.Text(locales.OneBotGraphChanges(len(ch.graphOps))).Style(style.FontSize(em(captionSize)), style.FontWeight(500))
								for idx, op := range ch.graphOps {
									opIdx, nid := idx, op.NodeID
									ui.Row().Key("gop-"+op.ID).Style(style.Gap(em(6)), style.Align(style.Center), style.Padding(em(5), em(8)), style.Radius(em(6)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(look.hairline)).Children(func() {
										ui.Icon(lucide.Workflow()).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(look.violet), style.NoShrink(true))
										elidedText(oneBotGraphOpLabel(op)).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
										if nid != "" && a.production.node(nid) != nil {
											lobeAction.ActionIcon(lucide.Crosshair(), lobeAction.ActionIconProps{
												Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
												Title: locales.OneBotLocateNode(), IconLabel: locales.A11yIconOf(locales.OneBotLocateNode()),
											}).Style(style.Width(em(20)), style.Height(em(20))).OnClick(viewAction(func() { a.focusOneBotNode(nid) }))
										}
										lobeAction.ActionIcon(lucide.X(), lobeAction.ActionIconProps{
											Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
											Title: locales.OneBotRemoveChange(), IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
										}).Style(style.Width(em(20)), style.Height(em(20))).Disabled(b.running).OnClick(viewAction(func() { a.discardOneBotGraphOp(opIdx) }))
									})
								}
							})
						}
						shown := 0
						for _, track := range oneBotTracks {
							edits := ch.text[track]
							ids := slices.SortedFunc(maps.Keys(edits), func(x, y string) int { return edits[x].line - edits[y].line })
							for _, id := range ids {
								if shown++; shown > 100 {
									continue
								}
								e := edits[id]
								trackName, cueID, lineNum := track, id, e.line
								ui.Row().Key(track+id).Style(style.Gap(em(6)), style.Align(style.Start), style.Padding(em(6), em(8)), style.Radius(em(6)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(look.hairline)).Children(func() {
									jump := ui.ButtonBase().Style(style.Padding(em(2), em(5)), style.Radius(em(4)), style.Background(style.Palette.Surface), style.Cursor(style.CursorPointer)).
										Label(locales.OneBotJumpToLine(lineNum)).Tooltip(locales.OneBotJumpToLine(lineNum))
									{
										jump.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
									}
									jump.OnClick(viewAction(func() { a.jumpToOneBotLine(trackName, lineNum) }))
									jump.Children(func() {
										ui.Text("#"+strconv.Itoa(lineNum)).Style(style.Font(monoFont), style.FontFeatures("tnum"), style.FontSize(em(11)), style.TextColor(style.Palette.TextMuted))
									})
									ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(em(2))).Children(func() {
										if bothTracks || trackName == "translation" {
											layer := locales.OneBotTrackOriginal()
											if trackName == "translation" {
												layer = locales.OneBotTrackTranslation()
											}
											ui.Text(layer).Style(style.FontSize(em(10.5)), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
										}
										ui.Text(e.before).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Danger.Alpha(0.85)), style.Strikethrough(true))
										ui.Text(e.after).Style(style.FontSize(em(bodySize)), style.TextColor(style.Palette.Text))
									})
									lobeAction.ActionIcon(lucide.X(), lobeAction.ActionIconProps{
										Variant:   lobeAction.ActionIconBorderless,
										Size:      lobeTheme.Small,
										Title:     locales.OneBotRemoveChange(),
										IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
									}).Style(style.Width(em(20)), style.Height(em(20))).Disabled(b.running).OnClick(viewAction(func() { a.discardOneBotText(trackName, cueID) }))
								})
							}
						}
						if shown > 100 {
							muted(locales.OneBotMoreChanges(shown - 100)).Style(style.FontSize(em(captionSize)))
						}
						if len(ch.ranges) > 0 {
							var total time.Duration
							for _, r := range ch.ranges {
								total += r[1] - r[0]
							}
							ui.Column().Style(style.Gap(em(4))).Children(func() {
								ui.Text(locales.OneBotCutRanges(len(ch.ranges), durationSeconds(total))).Style(style.FontSize(em(captionSize)), style.FontWeight(500))
								for idx, r := range ch.ranges {
									if idx >= 20 {
										break
									}
									rangeIdx := idx
									ui.Row().Key(fmt.Sprintf("range-%d", idx)).Style(style.Gap(em(6)), style.Align(style.Center), style.Padding(em(4), em(8)), style.Radius(em(6)), style.Background(look.well)).Children(func() {
										ui.Icon(lucide.Scissors()).Style(style.Width(em(11)), style.Height(em(11)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
										ui.Text(durationSeconds(r[0])+"s - "+durationSeconds(r[1])+"s").Style(style.Font(monoFont), style.FontFeatures("tnum"), style.FontSize(em(11)), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
										lobeAction.ActionIcon(lucide.X(), lobeAction.ActionIconProps{
											Variant:   lobeAction.ActionIconBorderless,
											Size:      lobeTheme.Small,
											Title:     locales.OneBotRemoveChange(),
											IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
										}).Style(style.Width(em(20)), style.Height(em(20))).Disabled(b.running).OnClick(viewAction(func() { a.discardOneBotRange(rangeIdx) }))
									})
								}
							})
						}
						if len(ch.markers) > 0 {
							ui.Column().Style(style.Gap(em(4))).Children(func() {
								ui.Text(locales.OneBotAddMarkers(len(ch.markers))).Style(style.FontSize(em(captionSize)), style.FontWeight(500))
								for idx, m := range ch.markers {
									if idx >= 20 {
										break
									}
									markerIdx := idx
									ui.Row().Key(fmt.Sprintf("marker-%d", idx)).Style(style.Gap(em(6)), style.Align(style.Center), style.Padding(em(4), em(8)), style.Radius(em(6)), style.Background(look.well)).Children(func() {
										ui.Icon(lucide.Bookmark()).Style(style.Width(em(11)), style.Height(em(11)), style.TextColor(look.violet), style.NoShrink(true))
										ui.Text(seconds(m.At)+"s").Style(style.Font(monoFont), style.FontFeatures("tnum"), style.FontSize(em(11)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
										ui.Text(m.Label).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
										lobeAction.ActionIcon(lucide.X(), lobeAction.ActionIconProps{
											Variant:   lobeAction.ActionIconBorderless,
											Size:      lobeTheme.Small,
											Title:     locales.OneBotRemoveChange(),
											IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
										}).Style(style.Width(em(20)), style.Height(em(20))).Disabled(b.running).OnClick(viewAction(func() { a.discardOneBotMarker(markerIdx) }))
									})
								}
							})
						}
					})
				})
			}
		}
		for _, id := range ch.commands {
			cmdID := id
			ui.Row().Key("cmd-"+cmdID).Style(style.Gap(em(4)), style.Align(style.Center)).Children(func() {
				lobeButton(locales.OneBotRunCommand(a.oneBotCommandLabel(cmdID))).OnClick(viewAction(func() { a.runOneBotCommand(cmdID) }))
				lobeAction.ActionIcon(lucide.X(), lobeAction.ActionIconProps{
					Variant:   lobeAction.ActionIconBorderless,
					Size:      lobeTheme.Small,
					Title:     locales.OneBotRemoveChange(),
					IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
				}).Style(style.Width(em(22)), style.Height(em(22))).OnClick(viewAction(func() { a.dismissOneBotCommand(cmdID) }))
			})
		}
		if ch.count() > 0 {
			ui.Row().Style(style.Gap(em(8)), style.Justify(style.End)).Children(func() {
				lobeQuietButton(locales.OneBotDiscard()).Disabled(b.running).OnClick(viewAction(a.discardOneBot))
				stylePrimaryDisabled(lobePrimaryButton(locales.OneBotApply()), applyDisabled).OnClick(viewAction(a.applyOneBot))
			})
		}
	})
}

func (a *NativeApp) oneBotQueuedTray(look studio) {
	b := &a.oneBot

	ui.Column().Style(style.NoShrink(true), style.Padding(em(6), em(panelPad)), style.Gap(em(4)), style.Background(look.well), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
		head := ui.ButtonBase().Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer)).Label(locales.OneBotQueuedCount(len(b.queued)))
		head.OnClick(viewAction(func() { b.queueOpen = !b.queueOpen }))
		head.Children(func() {
			ui.Icon(lucide.Clock()).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(style.Palette.Accent), style.NoShrink(true))
			ui.Text(locales.OneBotQueuedCount(len(b.queued))).Style(style.FontSize(em(captionSize)), style.FontWeight(600), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
			chev := lucide.ChevronUp()
			if b.queueOpen {
				chev = lucide.ChevronDown()
			}
			ui.Icon(chev).Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		})
		if b.queueOpen || len(b.queued) <= 2 {
			ui.ScrollView().Style(style.MaxHeight(em(100))).Children(func() {
				ui.Column().Style(style.Padding(0, scrollbarLane(), 0, 0), style.Gap(em(4))).Children(func() {
					for _, q := range b.queued {
						qid := q.ID
						ui.Row().Key("q-"+qid).Style(style.Gap(em(6)), style.Align(style.Center), style.Padding(em(4), em(8)), style.Radius(em(6)), style.Background(look.panel), style.BorderWidth(1), style.BorderColor(look.hairline)).Children(func() {
							if b.queueEdit == qid {
								textField(&b.queueText).Label(locales.OneBotEditQueue()).Style(style.Grow(1), style.MinWidth(0))
								svgToolIcon(locales.ActionConfirm(), lucide.Check(), em(20)).Disabled(strings.TrimSpace(b.queueText) == "").OnClick(viewAction(func() {
									for i := range b.queued {
										if b.queued[i].ID == qid {
											b.queued[i].Text = strings.TrimSpace(b.queueText)
										}
									}
									b.queueEdit = ""
								}))
								svgToolIcon(locales.ActionCancel(), lucide.X(), em(20)).OnClick(viewAction(func() { b.queueEdit = "" }))
								return
							}
							elidedText(q.Text).Tooltip(q.Text).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
							svgToolIcon(locales.OneBotEditQueue(), lucide.Pencil(), em(20)).OnClick(viewAction(func() { b.queueEdit, b.queueText = qid, q.Text }))
							lobeAction.ActionIcon(lucide.Send(), lobeAction.ActionIconProps{
								Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
								Title: locales.OneBotSendNow(), IconLabel: locales.A11yIconOf(locales.OneBotSendNow()),
							}).Style(style.Width(em(20)), style.Height(em(20))).OnClick(viewAction(func() { a.sendQueuedOneBotNow(qid) }))
							lobeAction.ActionIcon(lucide.X(), lobeAction.ActionIconProps{
								Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
								Title: locales.OneBotRemoveChange(), IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
							}).Style(style.Width(em(20)), style.Height(em(20))).OnClick(viewAction(func() { a.removeQueuedOneBot(qid) }))
						})
					}
				})
			})
		}
	})
}

func (a *NativeApp) oneBotMentionPicker(look studio) {
	b := &a.oneBot

	a.initProduction()
	p := &a.production
	ui.Column().Style(style.Padding(em(8), em(8)), style.Gap(em(6)), style.Radius(em(8)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(look.hairline)).Label(locales.OneBotMentionTitle()).Children(func() {
		ui.Row().Style(style.Gap(em(4)), style.Align(style.Center)).Children(func() {
			tabs := []string{locales.StudioNodes(), locales.NodeTabEntities(), locales.StudioTranslate(), locales.NodeTabTemplates()}
			for i, label := range tabs {
				idx := i
				active := b.mentionTab == idx
				btn := ui.ButtonBase().Key(idx).Style(style.Padding(em(3), em(7)), style.Radius(em(5)), style.Cursor(style.CursorPointer)).Label(label).OnClick(viewAction(func() { b.mentionTab = idx }))
				if active {
					btn.Style(style.Background(look.selected))
				}
				btn.Children(func() {
					col := style.Palette.TextMuted
					if active {
						col = style.Palette.Accent
					}
					ui.Text(label).Style(style.FontSize(em(11)), style.FontWeight(500), style.TextColor(col), style.SingleLine(true))
				})
			}
			ui.Spacer()
			lobeAction.ActionIcon(lucide.X(), lobeAction.ActionIconProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small, Title: locales.ActionClose()}).Style(style.Width(em(20)), style.Height(em(20))).OnClick(viewAction(func() { b.mentionOpen = false }))
		})
		ui.ScrollView().Style(style.MaxHeight(em(130))).Children(func() {
			ui.Column().Style(style.Gap(em(3)), style.Padding(0, scrollbarLane(), 0, 0)).Children(func() {
				count := 0
				switch b.mentionTab {
				case 0:
					for _, n := range p.graph.Nodes {
						node := n
						count++
						row := ui.ButtonBase().Key("mn-"+node.ID).Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Padding(em(4), em(7)), style.Radius(em(5)), style.Cursor(style.CursorPointer)).Label(a.nodeSummary(node))
						{
							row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
						}
						row.OnClick(viewAction(func() {
							a.addOneBotMention(oneBotMention{Kind: "node", ID: node.ID, Label: a.nodeSummary(node)})
						}))
						row.Children(func() {
							ui.Text(kindLabel(node.Kind)).Style(style.FontSize(em(10.5)), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
							elidedText(a.nodeSummary(node)).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
						})
					}
				case 1:
					for _, ent := range p.graph.Entities {
						e := ent
						count++
						row := ui.ButtonBase().Key("me-"+e.ID).Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Padding(em(4), em(7)), style.Radius(em(5)), style.Cursor(style.CursorPointer)).Label(e.Name)
						{
							row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
						}
						row.OnClick(viewAction(func() {
							a.addOneBotMention(oneBotMention{Kind: "entity", ID: e.ID, Label: e.Name})
						}))
						row.Children(func() {
							metaPill(entityKindLabel(e.Kind), pillViolet)
							elidedText(e.Name).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
						})
					}
				case 2:
					for _, tr := range oneBotTracks {
						if n := len(a.oneBotTrackDoc(tr).Cues); n > 0 {
							trackID := tr
							label := locales.OneBotTrackOriginal()
							if tr == "translation" {
								label = locales.OneBotTrackTranslation()
							}
							count++
							row := ui.ButtonBase().Key("mt-"+trackID).Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Padding(em(4), em(7)), style.Radius(em(5)), style.Cursor(style.CursorPointer)).Label(label)
							{
								row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
							}
							row.OnClick(viewAction(func() {
								a.addOneBotMention(oneBotMention{Kind: "track", ID: trackID, Label: label})
							}))
							row.Children(func() {
								ui.Text(label).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
								muted(strconv.Itoa(n)).Style(style.FontSize(em(11)))
							})
						}
					}
				case 3:
					for _, tpl := range builtinWorkflowTemplates {
						template := tpl
						count++
						row := ui.ButtonBase().Key("mp-"+template.ID).Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(em(6)), style.Align(style.Center), style.Justify(style.Start), style.Padding(em(4), em(7)), style.Radius(em(5)), style.Cursor(style.CursorPointer)).Label(template.Name())
						{
							row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
						}
						row.OnClick(viewAction(func() {
							a.addOneBotMention(oneBotMention{Kind: "template", ID: template.ID, Label: template.Name()})
						}))
						row.Children(func() {
							elidedText(template.Name()).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
						})
					}
				}
				if count == 0 {
					muted(locales.OneBotMentionEmpty()).Style(style.FontSize(em(captionSize)))
				}
			})
		})
	})
}

// In a top or bottom dock, auxiliary panels belong in the scrollable
// transcript column so they never displace the composer.
func (a *NativeApp) oneBotRunControls(look studio) {
	b := &a.oneBot
	if b.changes.count() == 0 && len(b.changes.commands) == 0 && len(b.queued) == 0 && b.historyError == "" && b.err == "" && !b.resumable && !b.mentionOpen && len(b.mentions) == 0 {
		return
	}
	render := func() {
		if b.changes.count() > 0 || len(b.changes.commands) > 0 {
			a.oneBotChangesView(look)
		}
		if len(b.queued) > 0 {
			a.oneBotQueuedTray(look)
		}

		ui.Column().Style(style.Padding(em(4), em(panelPad)), style.Gap(em(6))).Children(func() {
			if b.historyError != "" {
				ui.Text(b.historyError).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Danger), style.Wrap(true))
			}
			if b.resumable && !b.running {
				lobeButton(locales.OneBotResume()).OnClick(viewAction(a.continueOneBot))
			}
			if b.err != "" {
				ui.Row().Style(style.Gap(em(6)), style.Align(style.Center), style.Padding(em(6), em(8)), style.Radius(em(6)), style.Background(look.dangerSoft), style.BorderWidth(1), style.BorderColor(style.Palette.Danger.Alpha(0.35))).Children(func() {
					ui.Icon(lucide.AlertCircle()).Style(style.Width(em(13)), style.Height(em(13)), style.TextColor(style.Palette.Danger), style.NoShrink(true))
					elidedText(b.err).Style(style.TextColor(style.Palette.Danger), style.FontSize(em(captionSize)), style.Grow(1), style.MinWidth(0)).Tooltip(b.err)
					if b.err == locales.OneBotModelUnset() {
						lobeAction.Button(locales.OneBotOpenModelSettings(), lobeAction.ButtonProps{Variant: lobeAction.Link, Size: lobeTheme.Small}).Style(style.Shrink(0)).OnClick(viewAction(func() {
							a.reloadTranslationProfiles()
							a.settingsTab, a.settingsOpen = 2, true
						}))
					}
					lobeAction.ActionIcon(lucide.X(), lobeAction.ActionIconProps{
						Variant:   lobeAction.ActionIconBorderless,
						Size:      lobeTheme.Small,
						Title:     locales.OneBotDismissError(),
						IconLabel: locales.A11yIconOf(locales.OneBotDismissError()),
					}).Style(style.Width(em(20)), style.Height(em(20))).OnClick(viewAction(func() { b.err = "" }))
				})
			}

			if b.mentionOpen {
				a.oneBotMentionPicker(look)
			}

			if len(b.mentions) > 0 {
				ui.ScrollView().Style(style.MaxHeight(em(66))).Children(func() {
					ui.Column().Style(style.Gap(em(4)), style.Padding(0, scrollbarLane(), 0, 0)).Children(func() {
						for _, m := range b.mentions {
							mk, mid := m.Kind, m.ID
							ui.Row().Key(mk+"-"+mid).Style(style.Gap(em(4)), style.Align(style.Center), style.Padding(em(2), em(6)), style.Radius(em(5)), style.Background(look.selected)).Children(func() {
								elidedText("@"+m.Label).Tooltip("@"+m.Label).Style(style.Grow(1), style.MinWidth(0), style.FontSize(em(11)), style.TextColor(style.Palette.Accent), style.SingleLine(true))
								rm := ui.ButtonBase().Style(style.Cursor(style.CursorPointer)).Label(locales.OneBotRemoveChange()).OnClick(viewAction(func() { a.removeOneBotMention(mk, mid) }))
								rm.Children(func() {
									ui.Icon(lucide.X()).Style(style.Width(em(10)), style.Height(em(10)), style.TextColor(style.Palette.Accent))
								})
							})
						}
					})
				})
			}

		})
	}
	if a.oneBotHorizontal() {
		render()
		return
	}
	ui.ScrollView().Style(style.MaxHeight(ui.Current().Size().Get().Height * 0.32)).Children(func() {
		ui.Column().Style(style.Padding(0, scrollbarLane(), 0, 0)).Children(render)
	})
}

func (a *NativeApp) oneBotComposerView(look studio) {
	c := ui.Current()
	b := &a.oneBot
	t := c.Theme()
	winH := c.Size().Get().Height
	minH := em(oneBotInputMinHeight)
	maxH := min(em(oneBotInputMaxHeight), max(minH, winH*0.45))
	if b.changes.count() > 0 || len(b.queued) > 0 || b.mentionOpen || len(b.mentions) > 0 || b.err != "" {
		maxH = max(minH, min(maxH, winH*0.68-em(398)))
	}
	if a.oneBotHorizontal() {
		maxH = max(minH, min(maxH, a.oneBotPanelHeight()-em(196)))
	}

	ui.Column().Style(style.NoShrink(true), style.Gap(0)).Children(func() {
		// Drag handle on top of the composer: drag up/down to freely adjust height,
		// double-click to return to content-driven auto-grow.
		grip := ui.Box().Style(style.Width(style.Fill), style.Height(em(10)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorResizeNS)).
			Label(locales.OneBotResizeInput()).Tooltip(locales.OneBotResizeInput()).Focusable()
		pillColor := style.Palette.TextMuted.Alpha(0.28)
		over := ui.NewSignal(false)
		grip.OnHover(over.Set)
		pillColorActive := style.Palette.Accent.Alpha(0.85)
		resizeGrip(grip, func() {
			b.inputHeight = 0
			a.settings.OneBotInputHeight = 0
			a.saveSettings()
		}, func(dy float32) {
			if b.inputHeight <= 0 {
				b.inputHeight = a.estimateOneBotInputHeight(minH, maxH)
			}
			b.inputHeight = min(max(b.inputHeight-dy, minH), maxH)
			a.settings.OneBotInputHeight = float64(b.inputHeight / em(1))
			a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
		})
		grip.OnShortcut(0, ui.KeyUp, viewAction(func() {
			if b.inputHeight <= 0 {
				b.inputHeight = a.estimateOneBotInputHeight(minH, maxH)
			}
			b.inputHeight = min(b.inputHeight+em(24), maxH)
			a.settings.OneBotInputHeight = float64(b.inputHeight / em(1))
			a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
		}))
		grip.OnShortcut(0, ui.KeyDown, viewAction(func() {
			if b.inputHeight <= 0 {
				b.inputHeight = a.estimateOneBotInputHeight(minH, maxH)
			}
			b.inputHeight = max(b.inputHeight-em(24), minH)
			a.settings.OneBotInputHeight = float64(b.inputHeight / em(1))
			a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
		}))

		grip.Children(func() {
			ui.Box().Style(style.Width(em(36)), style.Height(em(3)), style.Radius(em(2)), style.Background(pillColor), style.When(over, style.Background(pillColorActive)))
		})

		ui.Column().Style(style.Padding(em(2), em(panelPad), em(10), em(panelPad)), style.Gap(em(6))).Children(func() {
			// Unified composer card: lifted interactive surface, active @mention chips,
			// auto-growing / resizable borderless TextArea, borderless inline provider & model
			// switchers, mode selector, reasoning / quick prompt / @mention / send controls.
			var area ui.Element

			cardBg, cardBorder := oneBotComposerSurface(look)
			card := ui.Column().Style(style.Padding(em(8), em(10)), style.Gap(em(8)), style.Radius(em(10)), style.Background(cardBg))
			card.Children(func() {
				msg := ui.NewSignal(b.input)
				edit := ui.TextAreaBase(msg).OnChange(viewAction(func() { b.input = msg.Peek() }))
				area = edit.
					Placeholder(locales.OneBotInput()).Style(style.Padding(em(2), em(4)), style.FontSize(em(bodySize)), style.TextColor(style.Palette.
					Text), style.Background(style.Transparent), style.Cursor(style.CursorText), style.PlaceholderColor(style.Palette.
					TextMuted.Alpha(0.85))).FocusRing(false).
					Label(locales.OneBotInput())
				if b.inputHeight > 0 {
					area.Style(style.Height(min(max(b.inputHeight, minH), maxH)))
				} else {
					edit.Lines(oneBotInputAutoMinRows, min(oneBotInputAutoMaxRows, max(oneBotInputAutoMinRows, int(maxH/em(20)))))
				}
				if b.focus {
					area.AutoFocus()
					b.focus = false
				}
				edit.OnSubmit(viewAction(a.sendOneBot)).OnTextKey(func(key ui.TextKey) bool {
					if a.settings.OneBotEnterSend && key.Key == ui.KeyEnter && key.Mods == 0 {
						viewAction(a.sendOneBot)()
						return true
					}
					return false
				})

				inlineHover := style.Palette.SurfaceHover
				if t.Dark {
					inlineHover = style.Palette.SurfacePressed
				}
				// Inline Provider & Model switcher row: borderless at rest to
				// avoid box-in-box nesting, with stable relative widths.
				ui.Row().Style(style.Gap(em(6)), style.Align(style.Center)).Children(func() {
					providerValue := a.settings.OneBotProvider
					providerOpts := append([]option{{"", locales.OneBotFollowTranslation()}}, a.providerOptions()...)
					providerSel := idSelectWithProps(&providerValue, providerOpts, pickerOptions{
						Borderless: true,
						Size:       lobeTheme.Small,
						Disabled:   b.running,
					}).Style(style.Padding(0, em(4)), style.Grow(2), style.Basis(0), style.MinWidth(0)).Label(locales.OneBotProvider()).Tooltip(locales.OneBotProvider() + ": " + a.oneBotProviderLabel()).OnChange(viewAction(func() {
						a.setOneBotProvider(providerValue)
					}))
					if !b.running {
						providerSel.Style(style.Hover(style.Background(inlineHover)))
					}

					effectiveProvider := a.oneBotEffectiveProvider()
					modelValue := a.oneBotEffectiveModel()
					modelOpts := a.keptModelOptions(effectiveProvider, modelValue)
					modelTooltip := locales.OneBotModel()
					if modelValue != "" {
						modelTooltip += ": " + modelValue
					}
					modelSel := idSelectWithProps(&modelValue, modelOpts, pickerOptions{
						Borderless:  true,
						Size:        lobeTheme.Small,
						Placeholder: locales.OneBotNoModels(),
						Disabled:    b.running || len(modelOpts) == 0,
					}).Style(style.Padding(0, em(4)), style.Grow(3), style.Basis(0), style.MinWidth(0)).Label(locales.OneBotModel()).Tooltip(modelTooltip).OnChange(viewAction(func() {
						a.setOneBotModel(modelValue)
					}))
					if b.contextTokens > 0 {
						n := b.contextTokens
						label := formatTokenCount(n)
						hint := locales.OneBotContextUsage() + " · " + label + " tokens"
						info := a.oneBotModelInfo()
						window, limit := info.ContextWindow, info.MaxInputTokens
						if window <= 0 {
							window = limit
						}
						if window > 0 {
							label = fmt.Sprintf("%d%%", max(1, n*100/window))
							hint += " / " + formatTokenCount(window)
						}
						muted(label).Style(style.FontSize(em(11)), style.NoShrink(true)).Tooltip(hint).Label(locales.OneBotContextUsage())
					}
					if !b.running && len(modelOpts) > 0 {
						modelSel.Style(style.Hover(style.Background(inlineHover)))
					}
				})

				// Bottom composer controls: @mention, mode, quick prompts, reasoning level,
				// auto-apply, height reset, and Send / Queue / Stop.
				ui.Row().Style(style.Gap(em(4)), style.Align(style.Center)).Children(func() {
					mentionBtn := lobeAction.ActionIcon(lucide.AtSign(), lobeAction.ActionIconProps{
						Variant:   lobeAction.ActionIconBorderless,
						Size:      lobeTheme.Small,
						Active:    b.mentionOpen,
						Title:     locales.OneBotMentionAdd(),
						IconLabel: locales.A11yIconOf(locales.OneBotMentionAdd()),
					}).Style(style.Width(em(24)), style.Height(em(24))).Tooltip(locales.OneBotMentionAdd()).OnClick(viewAction(func() {
						b.mentionOpen = !b.mentionOpen
						if b.mentionOpen && a.oneBotHorizontal() {
							b.drawerOpen = false
							b.scroll.ScrollTo(0, 1e9)
						}
					}))
					if b.mentionOpen {
						mentionBtn.Style(style.Background(look.selected)).Style(style.TextColor(style.Palette.Accent))
					}
					a.oneBotModeMenu(look)
					a.oneBotQuickPromptMenu()
					a.oneBotThinkingMenu(look)
					autoBtn := lobeAction.ActionIcon(lucide.CheckCircle(), lobeAction.ActionIconProps{
						Variant:   lobeAction.ActionIconBorderless,
						Size:      lobeTheme.Small,
						Active:    a.settings.OneBotAutoApply,
						Title:     locales.OneBotAutoApply(),
						IconLabel: locales.A11yIconOf(locales.OneBotAutoApply()),
					}).Style(style.Width(em(24)), style.Height(em(24))).Tooltip(locales.OneBotAutoApply() + " · " + locales.OneBotAutoApplyHint()).OnClick(viewAction(a.toggleOneBotAutoApply))
					if a.settings.OneBotAutoApply {
						autoBtn.Style(style.Background(look.selected)).Style(style.TextColor(style.Palette.Accent))
					}
					if b.inputHeight > 0 {
						lobeAction.ActionIcon(lucide.Minimize(), lobeAction.ActionIconProps{
							Variant:   lobeAction.ActionIconBorderless,
							Size:      lobeTheme.Small,
							Title:     locales.OneBotAutoHeightReset(),
							IconLabel: locales.A11yIconOf(locales.OneBotAutoHeightReset()),
						}).Style(style.Width(em(24)), style.Height(em(24))).Tooltip(locales.OneBotAutoHeightReset()).OnClick(viewAction(func() {
							b.inputHeight = 0
							a.settings.OneBotInputHeight = 0
							a.saveSettings()
						}))
					}
					ui.Spacer()
					if b.running {
						compact := a.oneBotPanelWidth() < em(360)
						if strings.TrimSpace(b.input) != "" || len(b.mentions) > 0 {
							qLabel := locales.OneBotQueueSend()
							if b.followUpMode == "steer" {
								qLabel = locales.OneBotSteerSend()
							}
							if compact {
								svgToolIcon(qLabel, lucide.Send(), em(24)).OnClick(viewAction(a.sendOneBot))
							} else {
								lobeAction.Button(qLabel, lobeAction.ButtonProps{Variant: lobeAction.Primary, Size: lobeTheme.Small}).OnClick(viewAction(a.sendOneBot))
							}
						}
						if compact {
							svgToolIcon(locales.OneBotStop(), lucide.Square(), em(24)).OnClick(viewAction(a.stopOneBot))
							return
						}
						lobeAction.Button("", lobeAction.ButtonProps{Variant: lobeAction.Default, Size: lobeTheme.Small}).Label(locales.OneBotStop()).OnClick(viewAction(a.stopOneBot)).Children(func() {
							ui.Icon(lucide.Square()).Style(style.Width(em(11)), style.Height(em(11)), style.TextColor(style.Palette.Danger), style.NoShrink(true))
							ui.Text(locales.OneBotStop()).Style(style.SingleLine(true))
						})
					} else {
						shortcut := "Ctrl+Enter"
						if a.settings.OneBotEnterSend {
							shortcut = "Enter"
						}
						sendBtn := lobeAction.Button("", lobeAction.ButtonProps{Variant: lobeAction.Primary, Size: lobeTheme.Small}).
							Label(locales.OneBotSend()).Tooltip(tooltipWithShortcut(locales.OneBotSend(), shortcut)).
							OnClick(viewAction(func() {
								a.sendOneBot()
								b.scroll.ScrollTo(0, 1e9)
							})).Children(func() {
							ui.Icon(lucide.ArrowUp()).Style(style.Width(em(13)), style.Height(em(13)), style.NoShrink(true))
							ui.Text(locales.OneBotSend()).Style(style.SingleLine(true))
						})
						if strings.TrimSpace(b.input) == "" && len(b.mentions) == 0 {
							switch {
							case c.Preferences().HighContrast:
								sendBtn.Disabled(true).Style(style.Background(style.Palette.Background)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Style(style.TextColor(style.Palette.TextMuted))
							case t.Dark:
								sendBtn.Disabled(true).Style(style.Background(style.Palette.SurfaceHover.Alpha(0.55))).Style(style.BorderWidth(1), style.BorderColor(style.Transparent)).Style(style.TextColor(style.Palette.TextMuted.Alpha(0.75)))
							default:
								sendBtn.Disabled(true).Style(style.Background(style.Palette.Surface)).Style(style.BorderWidth(1), style.BorderColor(style.Transparent)).Style(style.TextColor(style.Palette.TextMuted))
							}
						}
					}
				})
			})
			if area.Focused() {
				cardBorder = style.Palette.Accent
			}
			card.Style(style.BorderWidth(1), style.BorderColor(cardBorder))

		})
	})
}

func (a *NativeApp) oneBotModeMenu(look studio) {
	b := &a.oneBot

	modeVal := b.mode
	if modeVal == "" {
		modeVal = "full"
	}
	modes := []option{
		{"full", locales.OneBotModeFull()},
		{"plan", locales.OneBotModePlan()},
		{"canvas", locales.OneBotModeCanvas()},
	}
	curLabel := locales.OneBotModeFull()
	for _, m := range modes {
		if m.ID == modeVal {
			curLabel = m.Label
		}
	}
	props := menuContent{
		ItemsFunc: func() []commandItem {
			items := make([]commandItem, 0, len(modes)+3)
			for _, m := range modes {
				items = append(items, commandItem{
					Key:       "mode:" + m.ID,
					Hotkey:    map[string]string{"plan": "/plan", "canvas": "/board", "full": "/full"}[m.ID],
					Label:     m.Label,
					Checkable: true,
					Checked:   m.ID == modeVal,
				})
			}
			items = append(items,
				commandItem{Divider: true},
				commandItem{Key: "follow:queue", Label: locales.OneBotFollowQueue(), Checkable: true, Checked: b.followUpMode != "steer"},
				commandItem{Key: "follow:steer", Label: locales.OneBotFollowSteer(), Checkable: true, Checked: b.followUpMode == "steer"},
			)
			return items
		},
	}
	popupCommands(props, func(tr ui.Element) {
		if modeVal == "full" || a.oneBotPanelWidth() < em(460) || b.running {
			lobeAction.StyleActionIcon(tr, lucide.SlidersHorizontal(), lobeAction.ActionIconProps{
				Size:  lobeTheme.Small,
				Title: locales.OneBotModeTitle(), Active: modeVal != "full",
				IconLabel: locales.A11yIconOf(locales.OneBotModeTitle()),
			}).Style(style.Width(em(24)), style.Height(em(24))).Tooltip(locales.OneBotModeTitle() + ": " + curLabel)
			return
		}
		btn := lobeAction.StyleButton(tr, "", lobeAction.ButtonProps{Variant: lobeAction.Text, Size: lobeTheme.Small}).
			Label(locales.OneBotModeTitle() + ": " + curLabel).Tooltip(locales.OneBotModeTitle() + ": " + curLabel).
			Style(style.Background(look.selected)).Style(style.TextColor(style.Palette.Accent))
		btn.Children(func() {
			ui.Icon(lucide.SlidersHorizontal()).Style(style.Width(em(12)), style.Height(em(12)), style.NoShrink(true))
			ui.Text(curLabel).Style(style.FontSize(em(11)), style.SingleLine(true))
		})
	}, func(chosen string) {
		switch {
		case strings.HasPrefix(chosen, "mode:"):
			b.mode = strings.TrimPrefix(chosen, "mode:")
		case strings.HasPrefix(chosen, "follow:"):
			b.followUpMode = strings.TrimPrefix(chosen, "follow:")
		}
	})
}

func (a *NativeApp) oneBotQuickPromptMenu() {
	b := &a.oneBot
	var presets []oneBotPromptPreset
	props := menuContent{
		ItemsFunc: func() []commandItem {
			presets = a.oneBotExamples()
			items := make([]commandItem, 0, len(presets)+2)
			for i, p := range presets {
				items = append(items, commandItem{
					Key:   fmt.Sprintf("p:%d", i),
					Label: p.text,
					Icon:  p.icon,
				})
			}
			if a.oneBotCheckedCount() > 0 {
				items = append(items,
					commandItem{Divider: true},
					commandItem{Key: "checked", Label: locales.OneBotMentionChecked(), Icon: lucide.ListChecks()},
				)
			}
			return items
		},
	}
	popupCommands(props, func(tr ui.Element) {
		lobeAction.StyleActionIcon(tr, lucide.Zap(), lobeAction.ActionIconProps{
			Size:      lobeTheme.Small,
			Title:     locales.OneBotQuickPrompts(),
			IconLabel: locales.A11yIconOf(locales.OneBotQuickPrompts()),
		}).Style(style.Width(em(24)), style.Height(em(24))).Tooltip(locales.OneBotQuickPrompts()).Disabled(b.running)
	}, func(chosen string) {
		switch {
		case chosen == "checked":
			mention := locales.OneBotMentionChecked()
			if cur := strings.TrimSpace(b.input); cur == "" {
				b.input = mention + " "
			} else if !strings.Contains(cur, mention) {
				b.input = cur + " " + mention + " "
			}
			b.focus = true
		case strings.HasPrefix(chosen, "p:"):
			if idx, err := strconv.Atoi(strings.TrimPrefix(chosen, "p:")); err == nil && idx >= 0 && idx < len(presets) {
				b.input = presets[idx].text
				b.focus = true
			}
		}
	})
}

func (a *NativeApp) oneBotThinkingMenu(look studio) {
	b := &a.oneBot

	levels := a.oneBotThinkingOptions()
	if len(levels) == 1 {
		return
	}
	selected := a.effectiveOneBotThinking()
	currentLabel := locales.OneBotThinkingDefault()
	for _, opt := range levels {
		if opt.ID == selected {
			currentLabel = opt.Label
		}
	}
	props := menuContent{
		ItemsFunc: func() []commandItem {
			items := make([]commandItem, len(levels))
			for i, opt := range levels {
				items[i] = commandItem{
					Key:       "think:" + opt.ID,
					Label:     opt.Label,
					Checkable: true,
					Checked:   opt.ID == selected,
				}
			}
			return items
		},
	}
	popupCommands(props, func(tr ui.Element) {
		active := selected != ""
		if !active || a.oneBotPanelWidth() < em(460) || b.running {
			lobeAction.StyleActionIcon(tr, lucide.Brain(), lobeAction.ActionIconProps{
				Size:  lobeTheme.Small,
				Title: locales.OneBotThinking(), Active: active,
				IconLabel: locales.A11yIconOf(locales.OneBotThinking()),
			}).Style(style.Width(em(24)), style.Height(em(24))).Tooltip(locales.OneBotThinking() + ": " + currentLabel).Disabled(b.running)
			return
		}
		btn := lobeAction.StyleButton(tr, "", lobeAction.ButtonProps{Variant: lobeAction.Text, Size: lobeTheme.Small}).
			Label(locales.OneBotThinking() + ": " + currentLabel).Tooltip(locales.OneBotThinking() + ": " + currentLabel).
			Style(style.Background(look.selected)).Style(style.TextColor(style.Palette.Accent)).Disabled(b.running)
		btn.Children(func() {
			ui.Icon(lucide.Brain()).Style(style.Width(em(12)), style.Height(em(12)), style.NoShrink(true))
			ui.Text(currentLabel).Style(style.FontSize(em(11)), style.SingleLine(true))
		})
	}, func(chosen string) {
		if strings.HasPrefix(chosen, "think:") {
			a.setOneBotThinking(strings.TrimPrefix(chosen, "think:"))
		}
	})
}

func formatTokenCount(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
