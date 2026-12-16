package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

// The docked panel's width in DIP: the default, and the limits that keep
// both the panel and the workspace usable.
const (
	oneBotDefaultWidth = 380
	oneBotMinWidth     = 300
	oneBotMaxWidth     = 640
	workspaceMinWidth  = 860
)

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

// oneBotExamples are short requests that fit the workspace.
func (a *NativeApp) oneBotExamples() []string {
	switch a.studioPage {
	case 1:
		return []string{locales.OneBotExampleCutFillers(), locales.OneBotExampleMarkers()}
	case 2:
		return []string{locales.OneBotExampleShorten(), locales.OneBotExampleName()}
	}
	return []string{locales.OneBotExampleFillers(), locales.OneBotExampleName(), locales.OneBotExampleCheck()}
}

func (a *NativeApp) oneBotPanel(c *ui.Context, look studio) {
	b := &a.oneBot
	t := c.Theme()
	workbenchPanel(c, look, func() {
		ui.Column(c).Fill().MinHeight(0).Label(locales.OneBotTitle()).Children(func() {
			panelHeader(c, func() {
				ui.Icon(c, lucide.Sparkles()).Size(em(c, iconSize), em(c, iconSize)).TextColor(t.Accent).Shrink(0)
				panelTitle(c, locales.OneBotTitle())
				metaPill(c, a.oneBotWorkspaceLabel(), pillViolet)
			}, nil, func() {
				svgToolIcon(c, locales.OneBotNew(), lucide.SquarePen(), em(c, 26)).Disabled(b.running || len(b.entries) == 0).OnClick(a.newOneBotConversation)
				svgToolIcon(c, locales.OneBotSettings(), lucide.Settings2(), em(c, 26)).OnClick(func() {
					a.reloadTranslationProfiles()
					a.settingsTab, a.settingsOpen = oneBotTab, true
				})
				svgToolIcon(c, locales.OneBotClose(), lucide.PanelRightClose(), em(c, 26)).OnClick(a.toggleOneBot)
			})
			ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&b.scroll).Children(func() {
				ui.Column(c).Padding(em(c, 8), em(c, panelPad)+scrollbarLane(c), em(c, 12), em(c, panelPad)).Gap(em(c, 12)).Children(func() {
					if len(b.entries) == 0 {
						a.oneBotEmptyView(c)
					}
					for i, e := range b.entries {
						a.oneBotEntryView(c.Key(i), e)
					}
					if b.running && (len(b.entries) == 0 || b.entries[len(b.entries)-1].user || b.entries[len(b.entries)-1].tool) {
						muted(c, locales.OneBotWorking()).FontSize(em(c, captionSize))
					}
				})
			})
			if b.changes.count() > 0 || len(b.changes.commands) > 0 {
				a.oneBotChangesView(c, look)
			}
			ui.Column(c).Padding(em(c, 10), em(c, panelPad), em(c, 12), em(c, panelPad)).Gap(em(c, 8)).Shrink(0).InsetShadow(0, 1, 0, 0, look.hairline).Children(func() {
				if b.err != "" {
					ui.Text(c, b.err).TextColor(t.Danger).FontSize(em(c, captionSize)).Wrap()
				}
				area := lobeTextArea(c, &b.input).Height(em(c, 76)).Label(locales.OneBotInput()).Placeholder(locales.OneBotInput())
				if b.focus {
					area.AutoFocus()
					b.focus = false
				}
				submitted := area.Shortcut(ui.Cmd, ui.KeyEnter)
				ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
					if model := a.oneBotModelLabel(); model != "" {
						metaPill(c, model, pillNeutral).Tooltip(model)
					}
					if b.usage != "" {
						muted(c, b.usage).FontSize(em(c, captionSize)).SingleLine().MinWidth(0).Tooltip(b.usage)
					}
					ui.Spacer(c)
					if b.running {
						lobeButton(c, locales.OneBotStop()).OnClick(a.stopOneBot)
					} else {
						lobeButton(c, locales.OneBotSend()).Tooltip(tooltipWithShortcut(locales.OneBotSend(), "Ctrl+Enter")).Disabled(strings.TrimSpace(b.input) == "").OnClick(func() {
							a.sendOneBot()
							b.scroll.Y = 1e9
						})
					}
				})
				if submitted {
					a.sendOneBot()
					b.scroll.Y = 1e9
				}
			})
		})
	})
}

func (a *NativeApp) oneBotEmptyView(c *ui.Context) {
	b := &a.oneBot
	ui.Column(c).Gap(em(c, 8)).Children(func() {
		muted(c, locales.OneBotEmpty()).Wrap()
		for _, example := range a.oneBotExamples() {
			lobeQuietButton(c, example).AlignSelf(ui.Start).OnClick(func() { b.input, b.focus = example, true })
		}
	})
}

func (a *NativeApp) oneBotEntryView(c *ui.Context, e oneBotEntry) {
	t := c.Theme()
	look := studioColors(c)
	switch {
	case e.user:
		ui.Column(c).Padding(em(c, 8), em(c, 10)).Radius(em(c, 8)).Background(look.well).Children(func() {
			ui.Text(c, e.text).Wrap()
		})
	case e.tool:
		row := ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center)
		if e.failed {
			row.Tooltip(e.detail)
		}
		row.Children(func() {
			ink := t.TextMuted
			if e.failed {
				ink = t.Danger
			}
			ui.Icon(c, lucide.Wrench()).Size(em(c, 12), em(c, 12)).TextColor(ink).Shrink(0)
			label := e.text
			if !e.done {
				label += "…"
			}
			ui.Text(c, label).FontSize(em(c, captionSize)).TextColor(ink).SingleLine().MinWidth(0)
		})
	default:
		ui.Text(c, strings.TrimSpace(e.text)).Wrap()
	}
}

// oneBotChangesView lists the staged changes above the input, with the
// panel's one primary action.
func (a *NativeApp) oneBotChangesView(c *ui.Context, look studio) {
	b := &a.oneBot
	ch := b.changes
	t := c.Theme()
	ui.Column(c).Padding(em(c, 10), em(c, panelPad)).Gap(em(c, 8)).Shrink(0).InsetShadow(0, 1, 0, 0, look.hairline).Label(locales.OneBotChanges(ch.count())).Children(func() {
		if ch.count() > 0 {
			ui.Row(c).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
				designHeading(c, locales.OneBotChanges(ch.count()), groupHeadingSize, 3).Grow(1).MinWidth(0)
			})
			ui.Scroll(c).MaxHeight(em(c, 220)).Children(func() {
				ui.Column(c).Gap(em(c, 8)).PaddingRight(scrollbarLane(c)).Children(func() {
					shown := 0
					for _, track := range oneBotTracks {
						edits := ch.text[track]
						ids := slices.SortedFunc(maps.Keys(edits), func(x, y string) int { return edits[x].line - edits[y].line })
						for _, id := range ids {
							if shown++; shown > 100 {
								continue
							}
							e := edits[id]
							ui.Row(c.Key(track + id)).Gap(em(c, 8)).AlignItems(ui.Start).Children(func() {
								ui.Text(c, strconv.Itoa(e.line)).Font(monoFont).FontFeatures("tnum").FontSize(em(c, captionSize)).TextColor(t.TextMuted).Width(em(c, 30)).Shrink(0)
								ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 2)).Children(func() {
									ui.Text(c, e.before).TextColor(t.TextMuted).Strikethrough().Wrap()
									ui.Text(c, e.after).Wrap()
								})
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
						ui.Text(c, locales.OneBotCutRanges(len(ch.ranges), durationSeconds(total))).Wrap()
					}
					if len(ch.markers) > 0 {
						ui.Text(c, locales.OneBotAddMarkers(len(ch.markers))).Wrap()
					}
				})
			})
		}
		for _, id := range ch.commands {
			lobeButton(c, locales.OneBotRunCommand(a.oneBotCommandLabel(id))).AlignSelf(ui.Start).Disabled(a.busy).OnClick(func() { a.runOneBotCommand(id) })
		}
		if ch.count() > 0 {
			ui.Row(c).Gap(em(c, 8)).Justify(ui.End).Children(func() {
				lobeQuietButton(c, locales.OneBotDiscard()).Disabled(b.running).OnClick(a.discardOneBot)
				stylePrimaryDisabled(c, lobePrimaryButton(c, locales.OneBotApply()), a.busy || b.running).OnClick(a.applyOneBot)
			})
		}
	})
}
