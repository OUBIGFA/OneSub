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
	"github.com/egoist/mygo/ui"
	mmd "github.com/egoist/mygo/ui/markdown"
	mmdparser "github.com/egoist/mygo/ui/markdown/parser"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/action"
	lobeField "github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	lobeOverlay "github.com/lobehub/lobe-mygo/pkg/overlay"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

// The docked panel's width in DIP: the default, and the limits that keep
// both the panel and the workspace usable.
const (
	oneBotDefaultWidth     = 380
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
func (a *NativeApp) oneBotPanelWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	if a.oneBot.width <= 0 {
		saved := float32(a.settings.OneBotWidth)
		if saved <= 0 {
			saved = oneBotDefaultWidth
		}
		a.oneBot.width = em(c, saved)
	}
	return min(max(a.oneBot.width, em(c, oneBotMinWidth)), em(c, oneBotMaxWidth), max(em(c, oneBotMinWidth), w-em(c, workspaceMinWidth)-panelGap))
}

// workspaceSize is the room of the workspace panes: the window less the
// docked OneBot panel and its gutter. Workspaces size their splits from it
// in the same frame.
func (a *NativeApp) workspaceSize(c *ui.Context) (float32, float32) {
	w, h := c.Size()
	if a.settings.OneBotOpen && !a.playerFullscreen {
		w -= a.oneBotPanelWidth(c) + panelGap
	}
	return w, h
}

// withOneBot docks the panel to the right of the workspace when it is open.
func (a *NativeApp) withOneBot(c *ui.Context, look studio, workspace func()) {
	if !a.settings.OneBotOpen {
		ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).Children(workspace)
		return
	}
	width := a.oneBotPanelWidth(c)
	studioSplit(c, false, true, &width, panelGap, em(c, oneBotDefaultWidth), ui.SplitLimits{FirstMin: em(c, workspaceMinWidth), SecondMin: em(c, oneBotMinWidth)}, func() {
		ui.Column(c).Fill().MinHeight(0).MinWidth(0).Children(workspace)
	}, func() {
		a.oneBotPanel(c, look)
	}, func() {
		a.oneBot.width = width
		a.settings.OneBotWidth = float64(width / em(c, 1))
		a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
	}).Grow(1)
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
func (a *NativeApp) estimateOneBotInputHeight(c *ui.Context, minH, maxH float32) float32 {
	lines := max(strings.Count(a.oneBot.input, "\n")+1, oneBotInputAutoMinRows)
	width := a.oneBotPanelWidth(c) - em(c, 2*panelPad+28)
	if width > em(c, 80) && a.oneBot.input != "" {
		approxCharsPerLine := max(int(width/em(c, 10)), 14)
		wrapped := 0
		for _, para := range strings.Split(a.oneBot.input, "\n") {
			n := utf8.RuneCountInString(para)
			wrapped += max((n+approxCharsPerLine-1)/approxCharsPerLine, 1)
		}
		lines = max(lines, wrapped)
	}
	lines = min(lines, oneBotInputAutoMaxRows)
	estimated := float32(lines)*em(c, 20) + em(c, 12)
	return min(max(estimated, minH), maxH)
}

func formatDurationShort(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", max(int64(1), ms))
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
}

func (a *NativeApp) oneBotPanel(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	if !b.inputHeightLoaded {
		if a.settings.OneBotInputHeight > 0 {
			b.inputHeight = em(c, float32(a.settings.OneBotInputHeight))
		}
		b.inputHeightLoaded = true
	}
	workbenchPanel(c, look, func() {
		ui.Column(c).Fill().MinHeight(0).Label(locales.OneBotTitle()).Children(func() {
			panelHeader(c, func() {
				panelTitle(c, locales.OneBotTitle())
				metaPill(c, a.oneBotWorkspaceLabel(), pillViolet)
			}, nil, func() {
				drawerBtn := svgToolIcon(c, locales.OneBotHistoryMenu(), lucide.History(), em(c, 26)).
					Disabled(b.running && !b.drawerOpen).
					OnClick(func() { b.drawerOpen = !b.drawerOpen })
				if b.drawerOpen {
					drawerBtn.Background(look.selected).TextColor(t.Accent)
				}
				svgToolIcon(c, locales.OneBotNew(), lucide.SquarePen(), em(c, 26)).Disabled(b.running || len(b.entries) == 0).OnClick(a.newOneBotConversation)
				if len(b.entries) > 0 {
					a.oneBotSessionMoreMenu(c)
				}
				svgToolIcon(c, locales.OneBotSettings(), lucide.Settings2(), em(c, 26)).OnClick(func() {
					a.reloadTranslationProfiles()
					a.settingsTab, a.settingsOpen = oneBotTab, true
				})
				svgToolIcon(c, locales.OneBotClose(), lucide.PanelRightClose(), em(c, 26)).OnClick(a.toggleOneBot)
			})
			a.oneBotContextBar(c, look)
			if b.drawerOpen {
				a.oneBotSessionDrawer(c, look)
			}
			ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&b.scroll).Children(func() {
				ui.Column(c).Padding(em(c, 10), em(c, panelPad)+scrollbarLane(c), em(c, 14), em(c, panelPad)).Gap(em(c, 10)).Children(func() {
					if len(b.livePlan) > 0 {
						a.oneBotLivePlanCard(c, look)
					}
					if len(b.entries) == 0 {
						a.oneBotEmptyView(c, look)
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
								a.oneBotPrepGroupView(c.Key(fmt.Sprintf("prep-%d-%d", i, j)), i, j, look)
								i = j
								continue
							}
						}
						streaming := b.running && i == len(b.entries)-1 && !b.entries[i].user && !b.entries[i].tool
						a.oneBotEntryView(c.Key(i), &b.entries[i], look, i == lastAssistant, streaming)
						i++
					}
					if b.running && (len(b.entries) == 0 || b.entries[len(b.entries)-1].user || b.entries[len(b.entries)-1].tool) {
						ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Padding(em(c, 4), em(c, 2)).Children(func() {
							ui.Icon(c, lucide.Loader2()).Size(em(c, iconSize), em(c, iconSize)).TextColor(t.Accent).Shrink(0)
							muted(c, locales.OneBotWorking()+"…").FontSize(em(c, captionSize))
						})
					}
				})
			})
			if b.changes.count() > 0 || len(b.changes.commands) > 0 {
				a.oneBotChangesView(c, look)
			}
			if len(b.queued) > 0 {
				a.oneBotQueuedTray(c, look)
			}
			a.oneBotComposerView(c, look)
		})
	})
}

func (a *NativeApp) oneBotSessionMoreMenu(c *ui.Context) {
	b := &a.oneBot
	open := ui.Local(ui.Box(c).Absolute().Size(0, 0), "onebot-more-open", func() bool { return false })
	props := lobeOverlay.DropdownMenuProps{
		ItemsFunc: func() []lobeOverlay.MenuItem {
			return []lobeOverlay.MenuItem{
				{Key: "compact", Label: locales.OneBotCompactContext(), Icon: lucide.Minimize2(), Disabled: b.running || len(b.history) <= 6},
				{Key: "export", Label: locales.OneBotExportMarkdown(), Icon: lucide.Download(), Disabled: len(b.entries) == 0},
			}
		},
	}
	chosen := lobeOverlay.DropdownMenu(c, open, props, func(tr ui.Element) {
		lobeAction.StyleActionIcon(c, tr, lucide.MoreHorizontal(), lobeAction.ActionIconProps{
			Size:      lobeTheme.Middle,
			Title:     locales.OneBotSessionTools(),
			IconLabel: locales.A11yIconOf(locales.OneBotSessionTools()),
		}).Size(em(c, 26), em(c, 26)).Tooltip(locales.OneBotSessionTools())
	})
	switch chosen {
	case "compact":
		a.compactOneBotContext()
	case "export":
		a.exportOneBotMarkdown()
	}
}

func (a *NativeApp) oneBotSessionDrawer(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	ui.Column(c).Shrink(0).Padding(em(c, 8), em(c, panelPad)).Gap(em(c, 6)).Background(look.well).InsetShadow(0, -1, 0, 0, look.hairline).Label(locales.OneBotHistoryMenu()).Children(func() {
		ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
			lobeField.Input(c, &b.drawerQuery, lobeField.InputProps{
				Placeholder: locales.OneBotSessionSearch(),
				Size:        lobeTheme.Small,
			}).Grow(1).MinWidth(0)
			if len(b.sessions) > 0 {
				lobeAction.ActionIcon(c, lucide.Trash(), lobeAction.ActionIconProps{
					Variant:   lobeAction.ActionIconBorderless,
					Size:      lobeTheme.Small,
					Title:     locales.OneBotHistoryClear(),
					IconLabel: locales.A11yIconOf(locales.OneBotHistoryClear()),
				}).Size(em(c, 24), em(c, 24)).Disabled(b.running).OnClick(a.clearOneBotHistory)
			}
		})
		q := strings.ToLower(strings.TrimSpace(b.drawerQuery))
		shown := 0
		ui.Scroll(c).MaxHeight(em(c, 180)).Children(func() {
			ui.Column(c).Gap(em(c, 4)).PaddingRight(scrollbarLane(c)).Children(func() {
				for _, sess := range b.sessions {
					if q != "" && !strings.Contains(strings.ToLower(sess.title), q) {
						continue
					}
					shown++
					sessID := sess.id
					active := sessID == b.activeSession
					bg := look.panel
					if active {
						bg = look.selected
					}
					ui.Row(c.Key("sess-"+sessID)).Gap(em(c, 4)).AlignItems(ui.Center).Padding(em(c, 5), em(c, 8)).Radius(em(c, 6)).Background(bg).Border(1, look.hairline).Children(func() {
						if b.renamingSession == sessID {
							lobeField.Input(c, &b.renameDraft, lobeField.InputProps{Size: lobeTheme.Small}).Grow(1).MinWidth(0)
							lobeAction.ActionIcon(c, lucide.Check(), lobeAction.ActionIconProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small, Title: locales.ActionConfirm()}).Size(em(c, 20), em(c, 20)).OnClick(func() {
								a.renameOneBotSession(sessID, b.renameDraft)
								b.renamingSession = ""
							})
							lobeAction.ActionIcon(c, lucide.X(), lobeAction.ActionIconProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small, Title: locales.ActionCancel()}).Size(em(c, 20), em(c, 20)).OnClick(func() {
								b.renamingSession = ""
							})
							return
						}
						btn := ui.ButtonBase(c).Grow(1).MinWidth(0).Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).Label(sess.title).Disabled(b.running).OnClick(func() {
							a.switchOneBotSession(sessID)
						})
						btn.Children(func() {
							if sess.pinned {
								ui.Icon(c, lucide.Pin()).Size(em(c, 11), em(c, 11)).TextColor(t.Accent).Shrink(0)
							}
							elidedText(c, sess.title).FontSize(em(c, captionSize)).FontWeight(500).TextColor(t.Text).Grow(1).MinWidth(0)
						})
						pinBtn := lobeAction.ActionIcon(c, lucide.Pin(), lobeAction.ActionIconProps{
							Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small, Active: sess.pinned,
							Title: locales.OneBotPinSession(), IconLabel: locales.A11yIconOf(locales.OneBotPinSession()),
						}).Size(em(c, 20), em(c, 20)).OnClick(func() { a.togglePinOneBotSession(sessID) })
						if sess.pinned {
							pinBtn.TextColor(t.Accent)
						}
						lobeAction.ActionIcon(c, lucide.Pencil(), lobeAction.ActionIconProps{
							Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
							Title: locales.OneBotRenameSession(), IconLabel: locales.A11yIconOf(locales.OneBotRenameSession()),
						}).Size(em(c, 20), em(c, 20)).OnClick(func() {
							b.renamingSession = sessID
							b.renameDraft = sess.title
						})
						lobeAction.ActionIcon(c, lucide.Trash2(), lobeAction.ActionIconProps{
							Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
							Title: locales.OneBotDeleteSession(), IconLabel: locales.A11yIconOf(locales.OneBotDeleteSession()),
						}).Size(em(c, 20), em(c, 20)).Disabled(b.running).OnClick(func() { a.deleteOneBotSession(sessID) })
					})
				}
				if shown == 0 {
					muted(c, locales.OneBotHistoryEmpty()).FontSize(em(c, captionSize))
				}
			})
		})
	})
}

func (a *NativeApp) oneBotLivePlanCard(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	done := 0
	for _, s := range b.livePlan {
		if s.Status == "completed" {
			done++
		}
	}
	collapsed := ui.Local(ui.Box(c).Absolute().Size(0, 0), "onebot-plan-collapsed", func() bool { return false })
	ui.Column(c).Radius(em(c, 8)).Background(look.well).Border(1, look.hairline).Clip().Label(locales.OneBotLivePlan()).Children(func() {
		head := ui.ButtonBase(c).FillWidth().Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).Padding(em(c, 7), em(c, 10)).Cursor(ui.CursorPointer).Label(locales.OneBotLivePlan())
		if head.Hovered() {
			head.Background(t.SurfaceHover.Alpha(0.55))
		}
		head.OnClick(func() { *collapsed = !*collapsed })
		head.Children(func() {
			ui.Icon(c, lucide.ListTodo()).Size(em(c, 13), em(c, 13)).TextColor(t.Accent).Shrink(0)
			ui.Text(c, locales.OneBotLivePlan()).FontSize(em(c, captionSize)).FontWeight(600).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
			metaPill(c, fmt.Sprintf("%d/%d", done, len(b.livePlan)), pillNeutral)
			chev := lucide.ChevronDown()
			if *collapsed {
				chev = lucide.ChevronRight()
			}
			ui.Icon(c, chev).Size(em(c, 12), em(c, 12)).TextColor(t.TextMuted).Shrink(0)
		})
		if !*collapsed {
			ui.Divider(c).Background(look.hairline)
			ui.Column(c).Padding(em(c, 6), em(c, 10), em(c, 8), em(c, 10)).Gap(em(c, 4)).Children(func() {
				for i, step := range b.livePlan {
					ui.Row(c.Key(i)).Gap(em(c, 6)).AlignItems(ui.Start).Children(func() {
						ic, col, txtCol := lucide.Circle(), t.TextMuted, t.TextMuted
						switch step.Status {
						case "completed":
							ic, col, txtCol = lucide.CheckCircle2(), t.Success, t.TextMuted
						case "in_progress":
							ic, col, txtCol = lucide.Loader2(), t.Accent, t.Text
						}
						ui.Icon(c, ic).Size(em(c, 12), em(c, 12)).TextColor(col).MarginTop(em(c, 2)).Shrink(0)
						tx := ui.Text(c, step.Content).FontSize(em(c, captionSize)).TextColor(txtCol).Grow(1).MinWidth(0).Wrap()
						if step.Status == "completed" {
							tx.Strikethrough()
						}
					})
				}
			})
		}
	})
}

func (a *NativeApp) oneBotPrepGroupView(c *ui.Context, start, end int, look studio) {
	b := &a.oneBot
	t := c.Theme()
	open := ui.Local(ui.Box(c).Absolute().Size(0, 0), fmt.Sprintf("prep-%d-%d", start, end), func() bool { return false })
	var totalMs int64
	for i := start; i < end; i++ {
		totalMs += b.entries[i].durationMs
	}
	count := end - start
	title := locales.OneBotPrepGroup(count)
	ui.Column(c).Radius(em(c, 8)).Background(look.well).Border(1, look.hairline).Clip().Children(func() {
		head := ui.ButtonBase(c).FillWidth().Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).Padding(em(c, 6), em(c, 8)).Cursor(ui.CursorPointer).Label(title)
		if head.Hovered() {
			head.Background(t.SurfaceHover.Alpha(0.6))
		}
		head.OnClick(func() { *open = !*open })
		head.Children(func() {
			ui.Icon(c, lucide.Check()).Size(em(c, 12), em(c, 12)).TextColor(t.Success).Shrink(0)
			ui.Text(c, title).FontSize(em(c, captionSize)).FontWeight(500).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
			if totalMs > 0 {
				ui.Text(c, formatDurationShort(totalMs)).Font(monoFont).FontSize(em(c, 10.5)).TextColor(t.TextMuted).Shrink(0)
			}
			chev := lucide.ChevronRight()
			if *open {
				chev = lucide.ChevronDown()
			}
			ui.Icon(c, chev).Size(em(c, 12), em(c, 12)).TextColor(t.TextMuted).Shrink(0)
		})
		if *open {
			ui.Divider(c).Background(look.hairline)
			ui.Column(c).Padding(em(c, 6), em(c, 6)).Gap(em(c, 4)).Children(func() {
				for i := start; i < end; i++ {
					a.oneBotToolStepView(c.Key(i), &b.entries[i], look)
				}
			})
		}
	})
}

func (a *NativeApp) oneBotContextBar(c *ui.Context, look studio) {
	ui.Row(c).Padding(em(c, 6), em(c, panelPad)).Gap(em(c, 6)).AlignItems(ui.Center).Shrink(0).InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
		shown := false
		if a.studioPage == 1 {
			p := &a.production
			if p.node(p.sequence) != nil {
				metaPill(c, locales.OneBotContextTimeline(durationSeconds(p.end()), len(p.clips)), pillNeutral)
				shown = true
			}
		}
		if a.studioPage == 3 {
			p := &a.production
			if len(p.graph.Nodes) > 0 {
				metaPill(c, locales.OneBotContextNodes(len(p.graph.Nodes)), pillNeutral)
				shown = true
			}
			if sel := p.node(p.selected); sel != nil {
				selLabel := kindLabel(sel.Kind)
				if strings.TrimSpace(sel.Name) != "" {
					selLabel = strings.TrimSpace(sel.Name)
				}
				pill := metaPill(c, "@"+selLabel, pillAccent).Cursor(ui.CursorPointer).Tooltip(locales.OneBotMentionAdd())
				if pill.Clicked() {
					a.addOneBotMention(oneBotMention{Kind: "node", ID: sel.ID, Label: selLabel})
				}
				shown = true
			}
		}
		if a.snapshot != nil && a.studioPage != 3 {
			if orig := len(a.oneBotTrackDoc("original").Cues); orig > 0 {
				metaPill(c, locales.OneBotContextLines(locales.OneBotTrackOriginal(), orig), pillNeutral)
				shown = true
			}
			if trans := len(a.oneBotTrackDoc("translation").Cues); trans > 0 {
				metaPill(c, locales.OneBotContextLines(locales.OneBotTrackTranslation(), trans), pillNeutral)
				shown = true
			}
			if checked := a.oneBotCheckedCount(); checked > 0 {
				pill := metaPill(c, locales.OneBotContextChecked(checked), pillAccent).Cursor(ui.CursorPointer).Tooltip(locales.OneBotMentionChecked())
				if pill.Clicked() {
					a.oneBot.input = locales.OneBotMentionChecked() + " "
					a.oneBot.focus = true
				}
				shown = true
			}
		}
		if !shown {
			muted(c, locales.OneBotContextEmpty()).FontSize(em(c, captionSize)).SingleLine().MinWidth(0)
		}
	})
}

func oneBotCardFill(c *ui.Context, look studio) ui.Color {
	t := c.Theme()
	if c.Preferences().HighContrast {
		return t.Background
	}
	if t.Dark {
		return t.Surface
	}
	return look.well
}

func oneBotComposerSurface(c *ui.Context, look studio) (bg, border ui.Color) {
	t := c.Theme()
	if c.Preferences().HighContrast {
		return t.Background, t.Border
	}
	if t.Dark {
		return t.Surface.Mix(t.SurfaceHover, 0.55), t.Border.Mix(t.Text, 0.12)
	}
	return look.panel, t.Border
}

func (a *NativeApp) oneBotEmptyView(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	cardBg := oneBotCardFill(c, look)
	ui.Column(c).PaddingTop(em(c, 8)).Gap(em(c, 12)).Children(func() {
		ui.Text(c, locales.OneBotEmpty()).FontSize(em(c, bodySize)).TextColor(t.TextMuted).LineHeight(1.5).Wrap()
		ui.Column(c).Gap(em(c, 6)).Children(func() {
			for i, example := range a.oneBotExamples() {
				card := ui.ButtonBase(c.Key(i)).FillWidth().Row().Gap(em(c, 8)).AlignItems(ui.Center).Justify(ui.Start).
					Padding(em(c, 8), em(c, 10)).Radius(em(c, 8)).
					Background(cardBg).Cursor(ui.CursorPointer).Label(example.text)
				iconInk := t.TextMuted
				if card.Hovered() {
					card.Background(t.SurfaceHover)
					iconInk = t.Accent
				}
				if c.Preferences().HighContrast {
					card.Border(1, t.Border)
				}
				card.OnClick(func() { b.input, b.focus = example.text, true })
				card.Children(func() {
					ui.Icon(c, example.icon).Size(em(c, iconSize), em(c, iconSize)).TextColor(iconInk).Shrink(0)
					ui.Text(c, example.text).FontSize(em(c, bodySize)).TextColor(t.Text).Grow(1).MinWidth(0).Wrap()
					ui.Icon(c, lucide.CornerDownLeft()).Size(em(c, 12), em(c, 12)).TextColor(t.TextMuted).Shrink(0)
				})
			}
		})
	})
}

func (a *NativeApp) oneBotEntryView(c *ui.Context, e *oneBotEntry, look studio, isLastAssistant, streaming bool) {
	t := c.Theme()
	switch {
	case e.user:
		ui.Column(c).MarginLeft(em(c, 16)).Gap(em(c, 4)).Children(func() {
			card := ui.Column(c).Padding(em(c, 8), em(c, 11)).Radius(em(c, 10)).Background(oneBotCardFill(c, look))
			if c.Preferences().HighContrast {
				card.Border(1, t.Border)
			}
			card.Children(func() {
				ui.Text(c, e.text).FontSize(em(c, bodySize)).LineHeight(1.45).Wrap()
			})
			ui.Row(c).Gap(em(c, 2)).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				lobeAction.CopyButton(c, e.text, lobeAction.CopyButtonProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small})
				lobeAction.ActionIcon(c, lucide.Pencil(), lobeAction.ActionIconProps{
					Variant:   lobeAction.ActionIconBorderless,
					Size:      lobeTheme.Small,
					Title:     locales.OneBotReusePrompt(),
					IconLabel: locales.A11yIconOf(locales.OneBotReusePrompt()),
				}).Disabled(a.oneBot.running).OnClick(func() { a.reuseOneBotPrompt(e.text) })
			})
		})
	case e.tool:
		a.oneBotToolStepView(c, e, look)
	default:
		ui.Column(c).Gap(em(c, 6)).Children(func() {
			if strings.TrimSpace(e.reasoning) != "" {
				a.oneBotReasoningView(c, e, look, streaming && strings.TrimSpace(e.text) == "")
			}
			if body := strings.TrimSpace(e.text); body != "" {
				a.oneBotMarkdownView(c, body, look, streaming)
			}
			if e.choiceCard != nil {
				a.oneBotChoiceCardView(c, e.choiceCard, look)
			}
			if !streaming && (strings.TrimSpace(e.text) != "" || e.choiceCard != nil) {
				ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
					usageText := e.usage
					if e.inputTokens+e.outputTokens > 0 {
						usageText = locales.OneBotUsage(e.steps, e.inputTokens, e.outputTokens)
					}
					if e.model != "" {
						elidedText(c, e.model).FontSize(em(c, 11)).FontWeight(500).TextColor(t.TextMuted).Shrink(1).MinWidth(0)
						if usageText != "" || e.durationMs > 0 {
							ui.Text(c, "·").FontSize(em(c, 11)).TextColor(t.TextMuted.Alpha(0.6)).Shrink(0)
						}
					}
					if usageText != "" {
						muted(c, usageText).FontSize(em(c, 11)).SingleLine().MinWidth(0).Tooltip(usageText)
					}
					if e.durationMs > 0 {
						ui.Text(c, formatDurationShort(e.durationMs)).Font(monoFont).FontSize(em(c, 10.5)).TextColor(t.TextMuted).Shrink(0)
					}
					ui.Spacer(c)
					if strings.TrimSpace(e.text) != "" {
						lobeAction.CopyButton(c, strings.TrimSpace(e.text), lobeAction.CopyButtonProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small})
					}
					if isLastAssistant {
						lobeAction.ActionIcon(c, lucide.RotateCcw(), lobeAction.ActionIconProps{
							Variant:   lobeAction.ActionIconBorderless,
							Size:      lobeTheme.Small,
							Title:     locales.OneBotRegenerate(),
							IconLabel: locales.A11yIconOf(locales.OneBotRegenerate()),
						}).Disabled(a.oneBot.running).OnClick(func() {
							a.regenerateOneBot()
							a.oneBot.scroll.Y = 1e9
						})
					}
				})
			}
		})
	}
}

func (a *NativeApp) oneBotChoiceCardView(c *ui.Context, card *oneBotChoiceCard, look studio) {
	t := c.Theme()
	if card.Submitted {
		ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Padding(em(c, 7), em(c, 10)).Radius(em(c, 8)).Background(t.Success.Alpha(0.12)).Border(1, t.Success.Alpha(0.35)).Children(func() {
			ui.Icon(c, lucide.CheckCircle2()).Size(em(c, 13), em(c, 13)).TextColor(t.Success).Shrink(0)
			elidedText(c, card.Title+" · "+locales.OneBotChoiceSubmitted()).FontSize(em(c, captionSize)).FontWeight(500).TextColor(t.Text).Grow(1).MinWidth(0)
		})
		return
	}
	ui.Column(c).Padding(em(c, 10), em(c, 11)).Gap(em(c, 8)).Radius(em(c, 10)).Background(look.well).Border(1, t.Accent.Alpha(0.35)).Label(card.Title).Children(func() {
		ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, card.Title).FontSize(em(c, bodySize)).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0).Wrap()
			if len(card.Groups) > 1 {
				modeText := locales.OneBotChoiceShowAll()
				if card.ShowAll {
					modeText = locales.OneBotChoiceStepMode()
				}
				lobeAction.Button(c, modeText, lobeAction.ButtonProps{Variant: lobeAction.Text, Size: lobeTheme.Small}).OnClick(func() {
					card.ShowAll = !card.ShowAll
				})
			}
		})
		if card.Subtitle != "" {
			muted(c, card.Subtitle).FontSize(em(c, captionSize)).Wrap()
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
			ui.Column(c.Key(grp.ID)).Gap(em(c, 4)).Children(func() {
				ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, grp.Label).FontSize(em(c, captionSize)).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0)
					if !card.ShowAll && len(card.Groups) > 1 {
						muted(c, fmt.Sprintf("%d/%d", gi+1, len(card.Groups))).FontSize(em(c, 11))
					}
				})
				for _, opt := range grp.Options {
					optID := opt.ID
					selected := slices.Contains(card.Selections[grp.ID], optID)
					isDefault := slices.Contains(grp.DefaultOptionIDs, optID)
					bg, border := look.panel, look.hairline
					if selected {
						bg, border = look.selected, t.Accent
					}
					btn := ui.ButtonBase(c.Key(optID)).FillWidth().Column().AlignItems(ui.Stretch).Justify(ui.Start).Gap(em(c, 3)).Padding(em(c, 7), em(c, 9)).Radius(em(c, 7)).
						Background(bg).Border(1, border).Cursor(ui.CursorPointer).Label(opt.Label)
					if btn.Hovered() && !selected {
						btn.Background(t.SurfaceHover)
					}
					btn.OnClick(func() {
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
					})
					btn.Children(func() {
						ui.Row(c).FillWidth().Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
							ic := lucide.Circle()
							icCol := t.TextMuted
							if selected {
								ic, icCol = lucide.CheckCircle2(), t.Accent
							}
							ui.Icon(c, ic).Size(em(c, 13), em(c, 13)).TextColor(icCol).Shrink(0)
							ui.Text(c, opt.Label).FontSize(em(c, captionSize)).FontWeight(500).TextColor(t.Text).Grow(1).MinWidth(0).Wrap()
							if isDefault {
								metaPill(c, locales.OneBotChoiceRecommended(), pillAccent)
							}
						})
						if opt.Description != "" {
							muted(c, opt.Description).FillWidth().FontSize(em(c, 11)).PaddingLeft(em(c, 19)).Wrap()
						}
					})
				}
			})
		}
		ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
			if !card.ShowAll && len(card.Groups) > 1 {
				if card.StepIndex > 0 {
					lobeQuietButton(c, locales.OneBotChoicePrev()).OnClick(func() { card.StepIndex-- })
				}
				if card.StepIndex < len(card.Groups)-1 {
					lobeButton(c, locales.OneBotChoiceNext()).OnClick(func() { card.StepIndex++ })
				}
			}
			ui.Spacer(c)
			defLabel := card.DefaultActionLabel
			if defLabel == "" {
				defLabel = locales.OneBotChoiceUseDefaults()
			}
			confirmLabel := card.ConfirmActionLabel
			if confirmLabel == "" {
				confirmLabel = locales.OneBotChoiceConfirm()
			}
			if card.isDirty() {
				lobeQuietButton(c, locales.OneBotChoiceReset()).OnClick(func() {
					for _, g := range card.Groups {
						card.Selections[g.ID] = slices.Clone(g.DefaultOptionIDs)
					}
				})
				lobePrimaryButton(c, confirmLabel).OnClick(func() { a.submitOneBotChoiceCard(card, false) })
			} else {
				lobePrimaryButton(c, defLabel).OnClick(func() { a.submitOneBotChoiceCard(card, true) })
			}
		})
	})
}

func (a *NativeApp) oneBotMarkdownView(c *ui.Context, src string, look studio, streaming bool) {
	t := c.Theme()
	size := em(c, bodySize)
	opts := &mmd.Options{
		Theme: &mmd.Theme{
			FontSize:            size,
			CodeFont:            monoFont,
			LineHeight:          1.55,
			Text:                t.Text,
			Muted:               t.TextMuted,
			Link:                t.Accent,
			Strong:              t.Text,
			StrongWeight:        600,
			Code:                t.Text,
			CodeBackground:      t.Surface,
			CodeSize:            0.88,
			BlockSpacing:        0.55,
			ItemSpacing:         0.25,
			QuoteBar:            t.Border,
			QuoteText:           t.TextMuted,
			QuoteBarWidth:       3,
			Rule:                look.hairline,
			CodeBlockBackground: look.stage,
			CodeBlockBorder:     look.hairline,
			CodeBlockRadius:     em(c, 8),
			TableBorder:         look.hairline,
			TableHeader:         look.well,
			Checkbox:            t.Accent,
			Headings: [6]mmd.HeadingStyle{
				{Size: 1.22, Weight: 600, Color: t.Text, Top: 0.6, Bottom: 0.3},
				{Size: 1.14, Weight: 600, Color: t.Text, Top: 0.5, Bottom: 0.25},
				{Size: 1.07, Weight: 600, Color: t.Text, Top: 0.4, Bottom: 0.2},
				{Size: 1.02, Weight: 600, Color: t.Text, Top: 0.3, Bottom: 0.15},
				{Size: 1.0, Weight: 600, Color: t.Text, Top: 0.25, Bottom: 0.15},
				{Size: 1.0, Weight: 500, Color: t.TextMuted, Top: 0.25, Bottom: 0.15},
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
		OnLink: func(url string) {
			if strings.HasPrefix(url, "onesub-line:") {
				if n, err := strconv.Atoi(strings.TrimPrefix(url, "onesub-line:")); err == nil && n >= 1 {
					track := "original"
					if a.subtitleTab == 1 {
						track = "translation"
					}
					a.jumpToOneBotLine(track, n)
				}
			}
		},
	}
	if streaming && !c.Preferences().ReduceMotion {
		mmd.Stream(c, src, opts)
		return
	}
	mmd.View(c, src, opts)
}

func (a *NativeApp) oneBotReasoningView(c *ui.Context, e *oneBotEntry, look studio, live bool) {
	t := c.Theme()
	ui.Column(c).Radius(em(c, 8)).Background(look.well).Border(1, look.hairline).Clip().Children(func() {
		label := locales.OneBotReasoning()
		ink := t.TextMuted
		if live {
			label = locales.OneBotReasoningLive() + "…"
			ink = t.Accent
		}
		head := ui.ButtonBase(c).FillWidth().Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).
			Padding(em(c, 6), em(c, 9)).Cursor(ui.CursorPointer).Label(label)
		if head.Hovered() {
			head.Background(t.SurfaceHover.Alpha(0.6))
		}
		head.OnClick(func() { e.reasoningOpen = !e.reasoningOpen })
		head.Children(func() {
			ui.Icon(c, lucide.Brain()).Size(em(c, 12), em(c, 12)).TextColor(ink).Shrink(0)
			ui.Text(c, label).FontSize(em(c, captionSize)).FontWeight(500).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
			chev := lucide.ChevronRight()
			if e.reasoningOpen {
				chev = lucide.ChevronDown()
			}
			ui.Icon(c, chev).Size(em(c, 12), em(c, 12)).TextColor(t.TextMuted).Shrink(0)
		})
		if e.reasoningOpen {
			ui.Divider(c).Background(look.hairline)
			ui.Scroll(c).MaxHeight(em(c, 160)).Children(func() {
				ui.Column(c).Background(look.stage).Padding(em(c, 7), em(c, 9)+scrollbarLane(c), em(c, 8), em(c, 9)).Children(func() {
					ui.Text(c, strings.TrimSpace(e.reasoning)).FontSize(em(c, captionSize)).TextColor(t.TextMuted).LineHeight(1.45).Wrap()
				})
			})
		}
	})
}

func (a *NativeApp) oneBotToolStepView(c *ui.Context, e *oneBotEntry, look studio) {
	t := c.Theme()
	hasDetail := e.args != "" || e.result != ""
	border := look.hairline
	if e.failed {
		border = t.Danger.Alpha(0.45)
	}
	ui.Column(c).Radius(em(c, 8)).Background(look.well).Border(1, border).Clip().Children(func() {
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
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			row := ui.ButtonBase(c).Grow(1).MinWidth(0).Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).
				Padding(em(c, 6), em(c, 8)).Label(label)
			if hasDetail {
				row.Cursor(ui.CursorPointer).OnClick(func() { e.expanded = !e.expanded })
				if row.Hovered() {
					row.Background(t.SurfaceHover.Alpha(0.65))
				}
			}
			if e.failed && e.detail != "" {
				row.Tooltip(e.detail)
			}
			row.Children(func() {
				statusIcon := lucide.Check()
				iconInk := t.Success
				textInk := t.Text
				switch {
				case !e.done:
					statusIcon, iconInk, textInk = lucide.Clock(), t.Accent, t.Text
				case e.failed:
					statusIcon, iconInk, textInk = lucide.AlertCircle(), t.Danger, t.Danger
				}
				ui.Icon(c, statusIcon).Size(em(c, 12), em(c, 12)).TextColor(iconInk).Shrink(0)
				ui.Text(c, label).FontSize(em(c, groupHeadingSize)).FontWeight(500).TextColor(textInk).SingleLine().Shrink(0)
				if summary != "" {
					elidedText(c, summary).FontSize(em(c, 11)).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
				if e.done && e.durationMs > 0 {
					ui.Text(c, formatDurationShort(e.durationMs)).Font(monoFont).FontSize(em(c, 10.5)).TextColor(t.TextMuted).Shrink(0)
				}
				if hasDetail {
					chev := lucide.ChevronRight()
					if e.expanded {
						chev = lucide.ChevronDown()
					}
					ui.Icon(c, chev).Size(em(c, 12), em(c, 12)).TextColor(t.TextMuted).Shrink(0)
				}
			})
			if e.nodeID != "" && a.production.node(e.nodeID) != nil {
				nid := e.nodeID
				lobeAction.ActionIcon(c, lucide.Crosshair(), lobeAction.ActionIconProps{
					Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
					Title: locales.OneBotLocateNode(), IconLabel: locales.A11yIconOf(locales.OneBotLocateNode()),
				}).Size(em(c, 22), em(c, 22)).MarginRight(em(c, 4)).OnClick(func() { a.focusOneBotNode(nid) })
			}
		})
		if e.expanded && hasDetail {
			ui.Divider(c).Background(look.hairline)
			ui.Scroll(c).MaxHeight(em(c, 140)).Children(func() {
				ui.Column(c).Background(look.stage).Padding(em(c, 7), em(c, 9)+scrollbarLane(c), em(c, 8), em(c, 9)).Gap(em(c, 6)).Children(func() {
					if e.args != "" {
						ui.Column(c).Gap(em(c, 2)).Children(func() {
							ui.Text(c, locales.OneBotToolArgs()).FontSize(em(c, 10.5)).FontWeight(600).TextColor(t.TextMuted)
							ui.Text(c, clipOneBotPreview(e.args, 1200)).Font(monoFont).FontSize(em(c, 11)).TextColor(t.Text).Wrap()
						})
					}
					if e.result != "" {
						ui.Column(c).Gap(em(c, 2)).Children(func() {
							ui.Text(c, locales.OneBotToolOutput()).FontSize(em(c, 10.5)).FontWeight(600).TextColor(t.TextMuted)
							ink := t.TextMuted
							if e.failed {
								ink = t.Danger
							}
							ui.Text(c, clipOneBotPreview(e.result, 1600)).Font(monoFont).FontSize(em(c, 11)).TextColor(ink).Wrap()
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
func (a *NativeApp) oneBotChangesView(c *ui.Context, look studio) {
	b := &a.oneBot
	ch := b.changes
	t := c.Theme()
	applyDisabled := b.running || (ch.textCount() > 0 && a.workbenchBusy() && len(ch.graphOps) == 0 && len(ch.ranges) == 0 && len(ch.markers) == 0)
	ui.Column(c).Padding(em(c, 8), em(c, panelPad)).Gap(em(c, 8)).Shrink(0).InsetShadow(0, 1, 0, 0, look.hairline).Label(locales.OneBotChanges(ch.count())).Children(func() {
		if ch.count() > 0 {
			toggleLabel := locales.OneBotCollapseChanges()
			chev := lucide.ChevronDown()
			if b.changesCollapsed {
				toggleLabel = locales.OneBotExpandChanges()
				chev = lucide.ChevronRight()
			}
			header := ui.ButtonBase(c).FillWidth().Row().AlignItems(ui.Center).Justify(ui.Start).Gap(em(c, 6)).Cursor(ui.CursorPointer).Label(toggleLabel)
			header.OnClick(func() { b.changesCollapsed = !b.changesCollapsed })
			header.Children(func() {
				ui.Icon(c, lucide.ListChecks()).Size(em(c, 13), em(c, 13)).TextColor(t.Accent).Shrink(0)
				designHeading(c, locales.OneBotChanges(ch.count()), groupHeadingSize, 3).Grow(1).MinWidth(0)
				ui.Icon(c, chev).Size(em(c, 13), em(c, 13)).TextColor(t.TextMuted).Shrink(0)
			})
			if !b.changesCollapsed {
				bothTracks := len(ch.text["original"]) > 0 && len(ch.text["translation"]) > 0
				ui.Scroll(c).MaxHeight(em(c, 220)).Children(func() {
					ui.Column(c).Gap(em(c, 6)).PaddingRight(scrollbarLane(c)).Children(func() {
						if len(ch.graphOps) > 0 {
							ui.Column(c).Gap(em(c, 4)).Children(func() {
								ui.Text(c, locales.OneBotGraphChanges(len(ch.graphOps))).FontSize(em(c, captionSize)).FontWeight(500).Wrap()
								for idx, op := range ch.graphOps {
									opIdx, nid := idx, op.NodeID
									ui.Row(c.Key("gop-"+op.ID)).Gap(em(c, 6)).AlignItems(ui.Center).Padding(em(c, 5), em(c, 8)).Radius(em(c, 6)).Background(look.well).Border(1, look.hairline).Children(func() {
										ui.Icon(c, lucide.Workflow()).Size(em(c, 12), em(c, 12)).TextColor(look.violet).Shrink(0)
										elidedText(c, oneBotGraphOpLabel(op)).FontSize(em(c, captionSize)).TextColor(t.Text).Grow(1).MinWidth(0)
										if nid != "" && a.production.node(nid) != nil {
											lobeAction.ActionIcon(c, lucide.Crosshair(), lobeAction.ActionIconProps{
												Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
												Title: locales.OneBotLocateNode(), IconLabel: locales.A11yIconOf(locales.OneBotLocateNode()),
											}).Size(em(c, 20), em(c, 20)).OnClick(func() { a.focusOneBotNode(nid) })
										}
										lobeAction.ActionIcon(c, lucide.X(), lobeAction.ActionIconProps{
											Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
											Title: locales.OneBotRemoveChange(), IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
										}).Size(em(c, 20), em(c, 20)).Disabled(b.running).OnClick(func() { a.discardOneBotGraphOp(opIdx) })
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
								ui.Row(c.Key(track+id)).Gap(em(c, 6)).AlignItems(ui.Start).Padding(em(c, 6), em(c, 8)).Radius(em(c, 6)).Background(look.well).Border(1, look.hairline).Children(func() {
									jump := ui.ButtonBase(c).Padding(em(c, 2), em(c, 5)).Radius(em(c, 4)).Background(t.Surface).Cursor(ui.CursorPointer).
										Label(locales.OneBotJumpToLine(lineNum)).Tooltip(locales.OneBotJumpToLine(lineNum))
									if jump.Hovered() {
										jump.Background(t.SurfaceHover)
									}
									jump.OnClick(func() { a.jumpToOneBotLine(trackName, lineNum) })
									jump.Children(func() {
										ui.Text(c, "#"+strconv.Itoa(lineNum)).Font(monoFont).FontFeatures("tnum").FontSize(em(c, 11)).TextColor(t.TextMuted)
									})
									ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 2)).Children(func() {
										if bothTracks || trackName == "translation" {
											layer := locales.OneBotTrackOriginal()
											if trackName == "translation" {
												layer = locales.OneBotTrackTranslation()
											}
											ui.Text(c, layer).FontSize(em(c, 10.5)).FontWeight(600).TextColor(t.TextMuted)
										}
										ui.Text(c, e.before).FontSize(em(c, captionSize)).TextColor(t.Danger.Alpha(0.85)).Strikethrough().Wrap()
										ui.Text(c, e.after).FontSize(em(c, bodySize)).TextColor(t.Text).Wrap()
									})
									lobeAction.ActionIcon(c, lucide.X(), lobeAction.ActionIconProps{
										Variant:   lobeAction.ActionIconBorderless,
										Size:      lobeTheme.Small,
										Title:     locales.OneBotRemoveChange(),
										IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
									}).Size(em(c, 20), em(c, 20)).Disabled(b.running).OnClick(func() { a.discardOneBotText(trackName, cueID) })
								})
							}
						}
						if shown > 100 {
							muted(c, locales.OneBotMoreChanges(shown-100)).FontSize(em(c, captionSize))
						}
						if len(ch.ranges) > 0 {
							var total time.Duration
							for _, r := range ch.ranges {
								total += r[1] - r[0]
							}
							ui.Column(c).Gap(em(c, 4)).Children(func() {
								ui.Text(c, locales.OneBotCutRanges(len(ch.ranges), durationSeconds(total))).FontSize(em(c, captionSize)).FontWeight(500).Wrap()
								for idx, r := range ch.ranges {
									if idx >= 20 {
										break
									}
									rangeIdx := idx
									ui.Row(c.Key(fmt.Sprintf("range-%d", idx))).Gap(em(c, 6)).AlignItems(ui.Center).Padding(em(c, 4), em(c, 8)).Radius(em(c, 6)).Background(look.well).Children(func() {
										ui.Icon(c, lucide.Scissors()).Size(em(c, 11), em(c, 11)).TextColor(t.TextMuted).Shrink(0)
										ui.Text(c, durationSeconds(r[0])+"s - "+durationSeconds(r[1])+"s").Font(monoFont).FontFeatures("tnum").FontSize(em(c, 11)).TextColor(t.Text).Grow(1).MinWidth(0)
										lobeAction.ActionIcon(c, lucide.X(), lobeAction.ActionIconProps{
											Variant:   lobeAction.ActionIconBorderless,
											Size:      lobeTheme.Small,
											Title:     locales.OneBotRemoveChange(),
											IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
										}).Size(em(c, 20), em(c, 20)).Disabled(b.running).OnClick(func() { a.discardOneBotRange(rangeIdx) })
									})
								}
							})
						}
						if len(ch.markers) > 0 {
							ui.Column(c).Gap(em(c, 4)).Children(func() {
								ui.Text(c, locales.OneBotAddMarkers(len(ch.markers))).FontSize(em(c, captionSize)).FontWeight(500).Wrap()
								for idx, m := range ch.markers {
									if idx >= 20 {
										break
									}
									markerIdx := idx
									ui.Row(c.Key(fmt.Sprintf("marker-%d", idx))).Gap(em(c, 6)).AlignItems(ui.Center).Padding(em(c, 4), em(c, 8)).Radius(em(c, 6)).Background(look.well).Children(func() {
										ui.Icon(c, lucide.Bookmark()).Size(em(c, 11), em(c, 11)).TextColor(look.violet).Shrink(0)
										ui.Text(c, seconds(m.At)+"s").Font(monoFont).FontFeatures("tnum").FontSize(em(c, 11)).TextColor(t.TextMuted).Shrink(0)
										ui.Text(c, m.Label).FontSize(em(c, captionSize)).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
										lobeAction.ActionIcon(c, lucide.X(), lobeAction.ActionIconProps{
											Variant:   lobeAction.ActionIconBorderless,
											Size:      lobeTheme.Small,
											Title:     locales.OneBotRemoveChange(),
											IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
										}).Size(em(c, 20), em(c, 20)).Disabled(b.running).OnClick(func() { a.discardOneBotMarker(markerIdx) })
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
			ui.Row(c.Key("cmd-"+cmdID)).Gap(em(c, 4)).AlignItems(ui.Center).Children(func() {
				lobeButton(c, locales.OneBotRunCommand(a.oneBotCommandLabel(cmdID))).OnClick(func() { a.runOneBotCommand(cmdID) })
				lobeAction.ActionIcon(c, lucide.X(), lobeAction.ActionIconProps{
					Variant:   lobeAction.ActionIconBorderless,
					Size:      lobeTheme.Small,
					Title:     locales.OneBotRemoveChange(),
					IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
				}).Size(em(c, 22), em(c, 22)).OnClick(func() { a.dismissOneBotCommand(cmdID) })
			})
		}
		if ch.count() > 0 {
			ui.Row(c).Gap(em(c, 8)).Justify(ui.End).Children(func() {
				lobeQuietButton(c, locales.OneBotDiscard()).Disabled(b.running).OnClick(a.discardOneBot)
				stylePrimaryDisabled(c, lobePrimaryButton(c, locales.OneBotApply()), applyDisabled).OnClick(a.applyOneBot)
			})
		}
	})
}

func (a *NativeApp) oneBotQueuedTray(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	ui.Column(c).Shrink(0).Padding(em(c, 6), em(c, panelPad)).Gap(em(c, 4)).Background(look.well).InsetShadow(0, 1, 0, 0, look.hairline).Children(func() {
		head := ui.ButtonBase(c).FillWidth().Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).Label(locales.OneBotQueuedCount(len(b.queued)))
		head.OnClick(func() { b.queueOpen = !b.queueOpen })
		head.Children(func() {
			ui.Icon(c, lucide.Clock()).Size(em(c, 12), em(c, 12)).TextColor(t.Accent).Shrink(0)
			ui.Text(c, locales.OneBotQueuedCount(len(b.queued))).FontSize(em(c, captionSize)).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0)
			chev := lucide.ChevronUp()
			if b.queueOpen {
				chev = lucide.ChevronDown()
			}
			ui.Icon(c, chev).Size(em(c, 12), em(c, 12)).TextColor(t.TextMuted).Shrink(0)
		})
		if b.queueOpen || len(b.queued) <= 2 {
			for _, q := range b.queued {
				qid := q.ID
				ui.Row(c.Key("q-"+qid)).Gap(em(c, 6)).AlignItems(ui.Center).Padding(em(c, 4), em(c, 8)).Radius(em(c, 6)).Background(look.panel).Border(1, look.hairline).Children(func() {
					elidedText(c, q.Text).FontSize(em(c, captionSize)).TextColor(t.Text).Grow(1).MinWidth(0)
					lobeAction.ActionIcon(c, lucide.Send(), lobeAction.ActionIconProps{
						Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
						Title: locales.OneBotSendNow(), IconLabel: locales.A11yIconOf(locales.OneBotSendNow()),
					}).Size(em(c, 20), em(c, 20)).OnClick(func() { a.sendQueuedOneBotNow(qid) })
					lobeAction.ActionIcon(c, lucide.X(), lobeAction.ActionIconProps{
						Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small,
						Title: locales.OneBotRemoveChange(), IconLabel: locales.A11yIconOf(locales.OneBotRemoveChange()),
					}).Size(em(c, 20), em(c, 20)).OnClick(func() { a.removeQueuedOneBot(qid) })
				})
			}
		}
	})
}

func (a *NativeApp) oneBotMentionPicker(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	a.initProduction()
	p := &a.production
	ui.Column(c).Padding(em(c, 8), em(c, 8)).Gap(em(c, 6)).Radius(em(c, 8)).Background(look.well).Border(1, look.hairline).Label(locales.OneBotMentionTitle()).Children(func() {
		ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).Children(func() {
			tabs := []string{locales.StudioNodes(), locales.NodeTabEntities(), locales.StudioTranslate(), locales.NodeTabTemplates()}
			for i, label := range tabs {
				idx := i
				active := b.mentionTab == idx
				btn := ui.ButtonBase(c.Key(idx)).Padding(em(c, 3), em(c, 7)).Radius(em(c, 5)).Cursor(ui.CursorPointer).Label(label).OnClick(func() { b.mentionTab = idx })
				if active {
					btn.Background(look.selected)
				}
				btn.Children(func() {
					col := t.TextMuted
					if active {
						col = t.Accent
					}
					ui.Text(c, label).FontSize(em(c, 11)).FontWeight(500).TextColor(col).SingleLine()
				})
			}
			ui.Spacer(c)
			lobeAction.ActionIcon(c, lucide.X(), lobeAction.ActionIconProps{Variant: lobeAction.ActionIconBorderless, Size: lobeTheme.Small, Title: locales.ActionClose()}).Size(em(c, 20), em(c, 20)).OnClick(func() { b.mentionOpen = false })
		})
		ui.Scroll(c).MaxHeight(em(c, 130)).Children(func() {
			ui.Column(c).Gap(em(c, 3)).PaddingRight(scrollbarLane(c)).Children(func() {
				count := 0
				switch b.mentionTab {
				case 0:
					for _, n := range p.graph.Nodes {
						node := n
						count++
						row := ui.ButtonBase(c.Key("mn-"+node.ID)).FillWidth().Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).Padding(em(c, 4), em(c, 7)).Radius(em(c, 5)).Cursor(ui.CursorPointer).Label(a.nodeSummary(node))
						if row.Hovered() {
							row.Background(t.SurfaceHover)
						}
						row.OnClick(func() {
							a.addOneBotMention(oneBotMention{Kind: "node", ID: node.ID, Label: a.nodeSummary(node)})
						})
						row.Children(func() {
							ui.Text(c, kindLabel(node.Kind)).FontSize(em(c, 10.5)).TextColor(t.TextMuted).Shrink(0)
							elidedText(c, a.nodeSummary(node)).FontSize(em(c, captionSize)).TextColor(t.Text).Grow(1).MinWidth(0)
						})
					}
				case 1:
					for _, ent := range p.graph.Entities {
						e := ent
						count++
						row := ui.ButtonBase(c.Key("me-"+e.ID)).FillWidth().Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).Padding(em(c, 4), em(c, 7)).Radius(em(c, 5)).Cursor(ui.CursorPointer).Label(e.Name)
						if row.Hovered() {
							row.Background(t.SurfaceHover)
						}
						row.OnClick(func() {
							a.addOneBotMention(oneBotMention{Kind: "entity", ID: e.ID, Label: e.Name})
						})
						row.Children(func() {
							metaPill(c, entityKindLabel(e.Kind), pillViolet)
							elidedText(c, e.Name).FontSize(em(c, captionSize)).TextColor(t.Text).Grow(1).MinWidth(0)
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
							row := ui.ButtonBase(c.Key("mt-"+trackID)).FillWidth().Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).Padding(em(c, 4), em(c, 7)).Radius(em(c, 5)).Cursor(ui.CursorPointer).Label(label)
							if row.Hovered() {
								row.Background(t.SurfaceHover)
							}
							row.OnClick(func() {
								a.addOneBotMention(oneBotMention{Kind: "track", ID: trackID, Label: label})
							})
							row.Children(func() {
								ui.Text(c, label).FontSize(em(c, captionSize)).TextColor(t.Text).Grow(1).MinWidth(0)
								muted(c, strconv.Itoa(n)).FontSize(em(c, 11))
							})
						}
					}
				case 3:
					for _, tpl := range builtinWorkflowTemplates {
						template := tpl
						count++
						row := ui.ButtonBase(c.Key("mp-"+template.ID)).FillWidth().Row().Gap(em(c, 6)).AlignItems(ui.Center).Justify(ui.Start).Padding(em(c, 4), em(c, 7)).Radius(em(c, 5)).Cursor(ui.CursorPointer).Label(template.Name())
						if row.Hovered() {
							row.Background(t.SurfaceHover)
						}
						row.OnClick(func() {
							a.addOneBotMention(oneBotMention{Kind: "template", ID: template.ID, Label: template.Name()})
						})
						row.Children(func() {
							elidedText(c, template.Name()).FontSize(em(c, captionSize)).TextColor(t.Text).Grow(1).MinWidth(0)
						})
					}
				}
				if count == 0 {
					muted(c, locales.OneBotMentionEmpty()).FontSize(em(c, captionSize))
				}
			})
		})
	})
}

func (a *NativeApp) oneBotComposerView(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	_, winH := c.Size()
	minH := em(c, oneBotInputMinHeight)
	maxH := min(em(c, oneBotInputMaxHeight), max(minH, winH*0.45))

	ui.Column(c).Shrink(0).Gap(0).Children(func() {
		// Drag handle on top of the composer: drag up/down to freely adjust height,
		// double-click to return to content-driven auto-grow.
		grip := ui.Box(c).FillWidth().Height(em(c, 10)).Center().Cursor(ui.CursorResizeNS).
			Label(locales.OneBotResizeInput()).Tooltip(locales.OneBotResizeInput()).Focusable()
		pillColor := t.TextMuted.Alpha(0.28)
		if grip.Hovered() || grip.Pressed() {
			pillColor = t.Accent.Alpha(0.85)
		}
		if grip.DoubleClicked() {
			b.inputHeight = 0
			a.settings.OneBotInputHeight = 0
			a.saveSettings()
		} else if _, dy, ok := grip.Dragged(); ok && dy != 0 {
			if b.inputHeight <= 0 {
				b.inputHeight = a.estimateOneBotInputHeight(c, minH, maxH)
			}
			b.inputHeight = min(max(b.inputHeight-dy, minH), maxH)
			a.settings.OneBotInputHeight = float64(b.inputHeight / em(c, 1))
			a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
		}
		switch {
		case grip.Shortcut(0, ui.KeyUp):
			if b.inputHeight <= 0 {
				b.inputHeight = a.estimateOneBotInputHeight(c, minH, maxH)
			}
			b.inputHeight = min(b.inputHeight+em(c, 24), maxH)
			a.settings.OneBotInputHeight = float64(b.inputHeight / em(c, 1))
			a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
		case grip.Shortcut(0, ui.KeyDown):
			if b.inputHeight <= 0 {
				b.inputHeight = a.estimateOneBotInputHeight(c, minH, maxH)
			}
			b.inputHeight = max(b.inputHeight-em(c, 24), minH)
			a.settings.OneBotInputHeight = float64(b.inputHeight / em(c, 1))
			a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
		}
		grip.Children(func() {
			ui.Box(c).Width(em(c, 36)).Height(em(c, 3)).Radius(em(c, 2)).Background(pillColor)
		})

		ui.Column(c).Padding(em(c, 2), em(c, panelPad), em(c, 10), em(c, panelPad)).Gap(em(c, 6)).Children(func() {
			if b.err != "" {
				ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Padding(em(c, 6), em(c, 8)).Radius(em(c, 6)).Background(look.dangerSoft).Border(1, t.Danger.Alpha(0.35)).Children(func() {
					ui.Icon(c, lucide.AlertCircle()).Size(em(c, 13), em(c, 13)).TextColor(t.Danger).Shrink(0)
					ui.Text(c, b.err).TextColor(t.Danger).FontSize(em(c, captionSize)).Grow(1).MinWidth(0).Wrap()
					if b.err == locales.OneBotModelUnset() {
						lobeAction.Button(c, locales.OneBotOpenModelSettings(), lobeAction.ButtonProps{Variant: lobeAction.Link, Size: lobeTheme.Small}).Shrink(0).OnClick(func() {
							a.reloadTranslationProfiles()
							a.settingsTab, a.settingsOpen = 2, true
						})
					}
					lobeAction.ActionIcon(c, lucide.X(), lobeAction.ActionIconProps{
						Variant:   lobeAction.ActionIconBorderless,
						Size:      lobeTheme.Small,
						Title:     locales.OneBotDismissError(),
						IconLabel: locales.A11yIconOf(locales.OneBotDismissError()),
					}).Size(em(c, 20), em(c, 20)).OnClick(func() { b.err = "" })
				})
			}

			if b.mentionOpen {
				a.oneBotMentionPicker(c, look)
			}

			// Unified composer card: lifted interactive surface, active @mention chips,
			// auto-growing / resizable borderless TextArea, borderless inline provider & model
			// switchers, mode selector, reasoning / quick prompt / @mention / send controls.
			var area ui.Element
			var submitted bool
			cardBg, cardBorder := oneBotComposerSurface(c, look)
			card := ui.Column(c).Padding(em(c, 8), em(c, 10)).Gap(em(c, 8)).Radius(em(c, 10)).Background(cardBg)
			card.Children(func() {
				if len(b.mentions) > 0 {
					ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).Children(func() {
						for _, m := range b.mentions {
							mk, mid := m.Kind, m.ID
							ui.Row(c.Key(mk+"-"+mid)).Gap(em(c, 4)).AlignItems(ui.Center).Padding(em(c, 2), em(c, 6)).Radius(em(c, 5)).Background(look.selected).Children(func() {
								ui.Text(c, "@"+m.Label).FontSize(em(c, 11)).TextColor(t.Accent).SingleLine()
								rm := ui.ButtonBase(c).Cursor(ui.CursorPointer).Label(locales.OneBotRemoveChange()).OnClick(func() { a.removeOneBotMention(mk, mid) })
								rm.Children(func() {
									ui.Icon(c, lucide.X()).Size(em(c, 10), em(c, 10)).TextColor(t.Accent)
								})
							})
						}
					})
				}

				area = ui.TextAreaBase(c, &b.input).Padding(em(c, 2), em(c, 4)).FontSize(em(c, bodySize)).
					TextColor(t.Text).Background(ui.Transparent).Cursor(ui.CursorText).FocusRing(false).
					Label(locales.OneBotInput()).Placeholder(locales.OneBotInput()).PlaceholderColor(t.TextMuted.Alpha(0.85))
				if b.inputHeight > 0 {
					area.Height(min(max(b.inputHeight, minH), maxH))
				} else {
					area.Lines(oneBotInputAutoMinRows, oneBotInputAutoMaxRows)
				}
				if b.focus {
					area.AutoFocus()
					b.focus = false
				}
				submitted = area.Shortcut(ui.Cmd, ui.KeyEnter)

				inlineHover := t.SurfaceHover
				if t.Dark {
					inlineHover = t.SurfacePressed
				}
				// Inline Provider & Model switcher row: borderless at rest to
				// avoid box-in-box nesting, with stable relative widths.
				ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
					providerValue := a.settings.OneBotProvider
					providerOpts := append([]option{{"", locales.OneBotFollowTranslation()}}, a.providerOptions()...)
					providerSel := idSelectWithProps(c, &providerValue, providerOpts, lobeField.SelectProps{
						Variant:  lobeField.InputBorderless,
						Size:     lobeTheme.Small,
						Disabled: b.running,
					}).Padding(0, em(c, 4)).Grow(2).Basis(0).MinWidth(0).Label(locales.OneBotProvider()).Tooltip(locales.OneBotProvider() + ": " + a.oneBotProviderLabel()).OnChange(func() {
						a.setOneBotProvider(providerValue)
					})
					if providerSel.Hovered() && !b.running {
						providerSel.Background(inlineHover)
					}

					effectiveProvider := a.oneBotEffectiveProvider()
					modelValue := a.oneBotEffectiveModel()
					modelOpts := a.keptModelOptions(effectiveProvider, modelValue)
					modelTooltip := locales.OneBotModel()
					if modelValue != "" {
						modelTooltip += ": " + modelValue
					}
					modelSel := idSelectWithProps(c, &modelValue, modelOpts, lobeField.SelectProps{
						Variant:     lobeField.InputBorderless,
						Size:        lobeTheme.Small,
						Placeholder: locales.OneBotNoModels(),
						Disabled:    b.running || len(modelOpts) == 0,
					}).Padding(0, em(c, 4)).Grow(3).Basis(0).MinWidth(0).Label(locales.OneBotModel()).Tooltip(modelTooltip).OnChange(func() {
						a.setOneBotModel(modelValue)
					})
					if modelSel.Hovered() && !b.running && len(modelOpts) > 0 {
						modelSel.Background(inlineHover)
					}
				})

				// Bottom composer controls: @mention, mode, quick prompts, reasoning level,
				// auto-apply, height reset, and Send / Queue / Stop.
				ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).Children(func() {
					mentionBtn := lobeAction.ActionIcon(c, lucide.AtSign(), lobeAction.ActionIconProps{
						Variant:   lobeAction.ActionIconBorderless,
						Size:      lobeTheme.Small,
						Active:    b.mentionOpen,
						Title:     locales.OneBotMentionAdd(),
						IconLabel: locales.A11yIconOf(locales.OneBotMentionAdd()),
					}).Size(em(c, 24), em(c, 24)).Tooltip(locales.OneBotMentionAdd()).OnClick(func() { b.mentionOpen = !b.mentionOpen })
					if b.mentionOpen {
						mentionBtn.Background(look.selected).TextColor(t.Accent)
					}
					a.oneBotModeMenu(c, look)
					a.oneBotQuickPromptMenu(c)
					a.oneBotThinkingMenu(c, look)
					autoBtn := lobeAction.ActionIcon(c, lucide.CheckCircle(), lobeAction.ActionIconProps{
						Variant:   lobeAction.ActionIconBorderless,
						Size:      lobeTheme.Small,
						Active:    a.settings.OneBotAutoApply,
						Title:     locales.OneBotAutoApply(),
						IconLabel: locales.A11yIconOf(locales.OneBotAutoApply()),
					}).Size(em(c, 24), em(c, 24)).Tooltip(locales.OneBotAutoApply() + " · " + locales.OneBotAutoApplyHint()).OnClick(a.toggleOneBotAutoApply)
					if a.settings.OneBotAutoApply {
						autoBtn.Background(look.selected).TextColor(t.Accent)
					}
					if b.inputHeight > 0 {
						lobeAction.ActionIcon(c, lucide.Minimize(), lobeAction.ActionIconProps{
							Variant:   lobeAction.ActionIconBorderless,
							Size:      lobeTheme.Small,
							Title:     locales.OneBotAutoHeightReset(),
							IconLabel: locales.A11yIconOf(locales.OneBotAutoHeightReset()),
						}).Size(em(c, 24), em(c, 24)).Tooltip(locales.OneBotAutoHeightReset()).OnClick(func() {
							b.inputHeight = 0
							a.settings.OneBotInputHeight = 0
							a.saveSettings()
						})
					}
					ui.Spacer(c)
					if b.running {
						if strings.TrimSpace(b.input) != "" {
							qLabel := locales.OneBotQueueSend()
							if b.followUpMode == "steer" {
								qLabel = locales.OneBotSteerSend()
							}
							lobeAction.Button(c, qLabel, lobeAction.ButtonProps{Variant: lobeAction.Primary, Size: lobeTheme.Small}).OnClick(func() {
								a.sendOneBot()
							})
						}
						lobeAction.Button(c, "", lobeAction.ButtonProps{Variant: lobeAction.Default, Size: lobeTheme.Small}).Label(locales.OneBotStop()).OnClick(a.stopOneBot).Children(func() {
							ui.Icon(c, lucide.Square()).Size(em(c, 11), em(c, 11)).TextColor(t.Danger).Shrink(0)
							ui.Text(c, locales.OneBotStop()).SingleLine()
						})
					} else {
						sendBtn := lobeAction.Button(c, "", lobeAction.ButtonProps{Variant: lobeAction.Primary, Size: lobeTheme.Small}).
							Label(locales.OneBotSend()).Tooltip(tooltipWithShortcut(locales.OneBotSend(), "Ctrl+Enter")).
							OnClick(func() {
								a.sendOneBot()
								b.scroll.Y = 1e9
							}).Children(func() {
								ui.Icon(c, lucide.ArrowUp()).Size(em(c, 13), em(c, 13)).Shrink(0)
								ui.Text(c, locales.OneBotSend()).SingleLine()
							})
						if strings.TrimSpace(b.input) == "" {
							switch {
							case c.Preferences().HighContrast:
								sendBtn.Disabled(true).Background(t.Background).Border(1, t.Border).TextColor(t.TextMuted)
							case t.Dark:
								sendBtn.Disabled(true).Background(t.SurfaceHover.Alpha(0.55)).Border(1, ui.Transparent).TextColor(t.TextMuted.Alpha(0.75))
							default:
								sendBtn.Disabled(true).Background(t.Surface).Border(1, ui.Transparent).TextColor(t.TextMuted)
							}
						}
					}
				})
			})
			if area.Focused() {
				cardBorder = t.Accent
			}
			card.Border(1, cardBorder)
			if submitted {
				a.sendOneBot()
				b.scroll.Y = 1e9
			}
		})
	})
}

func (a *NativeApp) oneBotModeMenu(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	open := ui.Local(ui.Box(c).Absolute().Size(0, 0), "onebot-mode-open", func() bool { return false })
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
	props := lobeOverlay.DropdownMenuProps{
		ItemsFunc: func() []lobeOverlay.MenuItem {
			items := make([]lobeOverlay.MenuItem, 0, len(modes)+3)
			for _, m := range modes {
				items = append(items, lobeOverlay.MenuItem{
					Key:       "mode:" + m.ID,
					Label:     m.Label,
					Checkable: true,
					Checked:   m.ID == modeVal,
				})
			}
			items = append(items,
				lobeOverlay.MenuItem{Divider: true},
				lobeOverlay.MenuItem{Key: "follow:queue", Label: locales.OneBotFollowQueue(), Checkable: true, Checked: b.followUpMode != "steer"},
				lobeOverlay.MenuItem{Key: "follow:steer", Label: locales.OneBotFollowSteer(), Checkable: true, Checked: b.followUpMode == "steer"},
			)
			return items
		},
	}
	chosen := lobeOverlay.DropdownMenu(c, open, props, func(tr ui.Element) {
		if modeVal == "full" {
			lobeAction.StyleActionIcon(c, tr, lucide.SlidersHorizontal(), lobeAction.ActionIconProps{
				Size:      lobeTheme.Small,
				Title:     locales.OneBotModeTitle(),
				IconLabel: locales.A11yIconOf(locales.OneBotModeTitle()),
			}).Size(em(c, 24), em(c, 24)).Tooltip(locales.OneBotModeTitle() + ": " + curLabel)
			return
		}
		btn := lobeAction.StyleButton(c, tr, "", lobeAction.ButtonProps{Variant: lobeAction.Text, Size: lobeTheme.Small}).
			Label(locales.OneBotModeTitle() + ": " + curLabel).Tooltip(locales.OneBotModeTitle() + ": " + curLabel).
			Background(look.selected).TextColor(t.Accent)
		btn.Children(func() {
			ui.Icon(c, lucide.SlidersHorizontal()).Size(em(c, 12), em(c, 12)).Shrink(0)
			ui.Text(c, curLabel).FontSize(em(c, 11)).SingleLine()
		})
	})
	switch {
	case strings.HasPrefix(chosen, "mode:"):
		b.mode = strings.TrimPrefix(chosen, "mode:")
	case strings.HasPrefix(chosen, "follow:"):
		b.followUpMode = strings.TrimPrefix(chosen, "follow:")
	}
}

func (a *NativeApp) oneBotQuickPromptMenu(c *ui.Context) {
	b := &a.oneBot
	open := ui.Local(ui.Box(c).Absolute().Size(0, 0), "onebot-prompts-open", func() bool { return false })
	var presets []oneBotPromptPreset
	props := lobeOverlay.DropdownMenuProps{
		ItemsFunc: func() []lobeOverlay.MenuItem {
			presets = a.oneBotExamples()
			items := make([]lobeOverlay.MenuItem, 0, len(presets)+2)
			for i, p := range presets {
				items = append(items, lobeOverlay.MenuItem{
					Key:   fmt.Sprintf("p:%d", i),
					Label: p.text,
					Icon:  p.icon,
				})
			}
			if a.oneBotCheckedCount() > 0 {
				items = append(items,
					lobeOverlay.MenuItem{Divider: true},
					lobeOverlay.MenuItem{Key: "checked", Label: locales.OneBotMentionChecked(), Icon: lucide.ListChecks()},
				)
			}
			return items
		},
	}
	chosen := lobeOverlay.DropdownMenu(c, open, props, func(tr ui.Element) {
		lobeAction.StyleActionIcon(c, tr, lucide.Zap(), lobeAction.ActionIconProps{
			Size:      lobeTheme.Small,
			Title:     locales.OneBotQuickPrompts(),
			IconLabel: locales.A11yIconOf(locales.OneBotQuickPrompts()),
		}).Size(em(c, 24), em(c, 24)).Tooltip(locales.OneBotQuickPrompts()).Disabled(b.running)
	})
	switch {
	case chosen == "checked":
		b.input = locales.OneBotMentionChecked() + " "
		b.focus = true
	case strings.HasPrefix(chosen, "p:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(chosen, "p:")); err == nil && idx >= 0 && idx < len(presets) {
			b.input = presets[idx].text
			b.focus = true
		}
	}
}

func (a *NativeApp) oneBotThinkingMenu(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	open := ui.Local(ui.Box(c).Absolute().Size(0, 0), "onebot-thinking-open", func() bool { return false })
	levels := []option{
		{"", locales.OneBotThinkingDefault()},
		{"low", locales.OneBotThinkingLow()},
		{"medium", locales.OneBotThinkingMedium()},
		{"high", locales.OneBotThinkingHigh()},
	}
	currentLabel := locales.OneBotThinkingDefault()
	for _, opt := range levels {
		if opt.ID == a.settings.OneBotThinking {
			currentLabel = opt.Label
		}
	}
	props := lobeOverlay.DropdownMenuProps{
		ItemsFunc: func() []lobeOverlay.MenuItem {
			items := make([]lobeOverlay.MenuItem, len(levels))
			for i, opt := range levels {
				items[i] = lobeOverlay.MenuItem{
					Key:       "think:" + opt.ID,
					Label:     opt.Label,
					Checkable: true,
					Checked:   opt.ID == a.settings.OneBotThinking,
				}
			}
			return items
		},
	}
	chosen := lobeOverlay.DropdownMenu(c, open, props, func(tr ui.Element) {
		active := a.settings.OneBotThinking != ""
		if !active {
			lobeAction.StyleActionIcon(c, tr, lucide.Brain(), lobeAction.ActionIconProps{
				Size:      lobeTheme.Small,
				Title:     locales.OneBotThinking(),
				IconLabel: locales.A11yIconOf(locales.OneBotThinking()),
			}).Size(em(c, 24), em(c, 24)).Tooltip(locales.OneBotThinking() + ": " + currentLabel).Disabled(b.running)
			return
		}
		btn := lobeAction.StyleButton(c, tr, "", lobeAction.ButtonProps{Variant: lobeAction.Text, Size: lobeTheme.Small}).
			Label(locales.OneBotThinking() + ": " + currentLabel).Tooltip(locales.OneBotThinking() + ": " + currentLabel).
			Background(look.selected).TextColor(t.Accent).Disabled(b.running)
		btn.Children(func() {
			ui.Icon(c, lucide.Brain()).Size(em(c, 12), em(c, 12)).Shrink(0)
			ui.Text(c, currentLabel).FontSize(em(c, 11)).SingleLine()
		})
	})
	if strings.HasPrefix(chosen, "think:") {
		a.setOneBotThinking(strings.TrimPrefix(chosen, "think:"))
	}
}
