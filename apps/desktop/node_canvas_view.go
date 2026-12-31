package main

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/xingkaixin/mygo-native-ui/ui/nodegraph"
)

// OpenTV-grade Node Workspace UI:
// - Left multi-tab tool rail: Add Nodes (categorized + search), Node List (jump/status),
//   Workflow Templates (one-click instantiate), and Consistency Cards (StoryEntity).
// - Central infinite canvas OR Storyboard shot list view switcher:
//   * Typed port coloring + compatibility dimming + live status borders (running / error / stale)
//   * Versioned Take pills (v1 / v2) & stale regenerate badge right inside node headers
//   * Quick-connect menu on port click or blank wire drop
//   * Right-click context menu on pane / node / edge
//   * Multi-select floating action bar (Align Left/Top/Center-Y/Distribute-X, Run Selected, Duplicate, Delete)
//   * OpenTV-style bottom bar (Select/Pan, Canvas/Storyboard toggle, Auto-Layout, Minimap, Zoom presets, Fit, Run All / Run Stale)
//   * Keyboard shortcuts: Ctrl+Z / Ctrl+Y undo/redo, Ctrl+C / Ctrl+V copy/paste, Ctrl+D duplicate, Shift+L auto-layout, V select, H pan
//   * Preflight RunReviewDialog showing every step's run/reuse/blocked status before execution

func entityKindLabel(kind string) string {
	switch kind {
	case "scene":
		return locales.NodeEntityScene()
	case "prop":
		return locales.NodeEntityProp()
	default:
		return locales.NodeEntityCharacter()
	}
}

func (a *NativeApp) nodeLibraryRail() {
	p := &a.production
	look := studioColors()
	panelTabs(&p.nodeRailTab, locales.StudioAdd(), locales.NodeRailList(), locales.NodeRailTemplates(), locales.NodeRailEntities()).Label(locales.StudioNodes())
	switch p.nodeRailTab {
	case 1:
		a.nodeListDrawer(look)
	case 2:
		a.nodeTemplatesDrawer(look)
	case 3:
		a.nodeEntitiesDrawer(look)
	default:
		a.nodeAddDrawer(look)
	}
}

func (a *NativeApp) nodeAddDrawer(look studio) {
	c := ui.Current()
	p := &a.production
	t := c.Theme()
	ui.Box().Style(s.NoShrink(true), s.Padding(em(8), em(10), em(4), em(10))).Children(func() {
		lobeSearchField(&p.nodeSearch, func() {}).Placeholder(locales.NodeSearchPlaceholder()).Label(locales.NodeSearchPlaceholder())
	})
	q := strings.ToLower(strings.TrimSpace(p.nodeSearch))
	groups := []struct {
		title string
		kinds []string
	}{
		{locales.NodeGroupCreative(), []string{"text", "script", "director", "image"}},
		{locales.NodeGroupSources(), []string{"media", "subtitles"}},
		{locales.NodeGroupSubtitles(), []string{"transcribe", "translate", "project"}},
		{locales.NodeGroupVideo(), []string{"sequence", "autocut", "edit", "story", "overlay"}},
		{locales.NodeGroupAudio(), []string{"speak", "dub", "mix", "soundtrack"}},
		{locales.NodeGroupOutput(), []string{"compose"}},
	}
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(em(4), scrollbarLane(), em(14), em(8)), s.Gap(em(14))).Children(func() {
			for _, g := range groups {
				var matched []string
				for _, kind := range g.kinds {
					lbl := kindLabel(kind)
					if q == "" || strings.Contains(strings.ToLower(lbl+" "+kind), q) {
						matched = append(matched, kind)
					}
				}
				if len(matched) == 0 {
					continue
				}
				ui.Column().Key(g.title).Style(s.Gap(em(3))).Children(func() {
					ui.Text(g.title).Style(s.FontSize(em(11)), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Padding(0, em(8), em(2), em(8)), s.SingleLine(true))
					for _, kind := range matched {
						glyph, tint := kindGlyph(kind, look)
						disabled := a.nodeActionBusy() || len(p.graph.Nodes) >= 512
						item := ui.ButtonBase().Key(kind).Style(s.Width(s.Fill), s.Gap(em(10)), s.Padding(em(6), em(8)), s.Radius(em(8)), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer)).Label(kindLabel(kind)).Disabled(disabled).OnClick(viewAction(func() { a.addStudioNode(kind) }))
						if !disabled {
							item.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
						}
						item.Children(func() {
							ui.Box().Style(s.Width(em(26)), s.Height(em(26)), s.Radius(em(7)), s.Align(s.Center), s.Justify(s.Center), s.Background(tint.Alpha(0.22)), s.NoShrink(true)).Children(func() {
								icon(glyph).Style(s.Width(em(15)), s.Height(em(15)), s.TextColor(kindInk(tint, t)))
							})
							ui.Text(kindLabel(kind)).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						})
					}
				})
			}
		})
	})
}

func (a *NativeApp) nodeListDrawer(look studio) {
	c := ui.Current()
	p := &a.production
	t := c.Theme()
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(em(8), scrollbarLane(), em(12), em(8)), s.Gap(em(4))).Children(func() {
			for i, n := range p.graph.Nodes {
				nodeID := n.ID
				selected := p.selected == nodeID
				glyph, tint := kindGlyph(n.Kind, look)
				row := ui.ButtonBase().Key(nodeID).Style(s.Width(s.Fill), s.Direction(s.Horizontal), s.Gap(em(8)), s.Padding(em(6), em(8)), s.Radius(em(7)), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer)).Label(kindLabel(n.Kind) + " " + a.nodeSummary(n))
				if selected {
					row.Style(s.Background(look.rowSelected))
				} else {
					row.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
				}
				row.OnClick(viewAction(func() {
					p.selectNode(nodeID)
					if n.Position != nil {
						w, h := p.canvas.NodeSize(i)
						p.canvas.CenterOn(n.Position.X+w/2, n.Position.Y+h/2)
					}
				}))
				row.Children(func() {
					ui.Box().Style(s.Width(em(24)), s.Height(em(24)), s.Radius(em(6)), s.Align(s.Center), s.Justify(s.Center), s.Background(tint.Alpha(0.20)), s.NoShrink(true)).Children(func() {
						icon(glyph).Style(s.Width(em(14)), s.Height(em(14)), s.TextColor(kindInk(tint, t)))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(1))).Children(func() {
						ui.Text(kindLabel(n.Kind)).Style(s.FontSize(em(captionSize)), s.FontWeight(600), s.SingleLine(true))
						elidedText(a.nodeSummary(n)).Style(s.FontSize(em(11)), s.TextColor(s.Palette.TextMuted), s.MinWidth(0))
					})
					switch {
					case a.nodeRunningIDs[nodeID]:
						metaPill(locales.NodeStatusRunning(), pillAccent)
					case a.nodeErrors[nodeID] != "":
						metaPill(locales.NodeStatusError(), pillDanger)
					case n.Stale:
						metaPill(locales.NodeStatusStale(), pillWarning)
					case p.files[nodeID] != "" || len(n.Takes) > 0:
						metaPill(fmt.Sprintf("v%d", max(1, n.ActiveTake+1)), pillSuccess)
					}
				})
			}
		})
	})
}

func (a *NativeApp) nodeTemplatesDrawer(look studio) {
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(em(10), scrollbarLane(), em(14), em(10)), s.Gap(em(8))).Children(func() {
			for _, tpl := range builtinWorkflowTemplates {
				template := tpl
				card := ui.Column().Key(template.ID).Style(s.Padding(em(10), em(12)), s.Gap(em(6)), s.Radius(em(8)), s.Background(look.well))
				card.Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(em(6))).Children(func() {
						ui.Text(template.Name()).Style(s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						metaPill(locales.NodeTemplateNodes(len(template.Build("", "").Nodes)), pillViolet)
					})
					muted(template.Description()).Style(s.FontSize(em(captionSize)), s.LineHeight(1.4), s.Wrap(true))
					lobeButton(locales.NodeTemplateApply()).Style(s.Width(s.Fill), s.MinHeight(em(28)), s.Height(em(28))).Disabled(a.nodeActionBusy()).OnClick(viewAction(func() {
						a.applyWorkflowTemplate(template)
					}))
				})
			}
		})
	})
}

func (a *NativeApp) applyWorkflowTemplate(tpl workflowTemplate) {
	p := &a.production
	p.pushGraphUndo(tpl.Name())
	built := tpl.Build(a.mediaPath, a.speechModels.preferred)
	built.Sound = p.graph.Sound
	built.OutputDir = p.graph.OutputDir
	if built.OutputDir == "" {
		built.OutputDir = a.settings.OutputDir
	}
	if built.OutputDir == "" && a.mediaPath != "" {
		built.OutputDir = filepath.Dir(a.mediaPath)
	}
	p.graph = built
	p.fitted = false
	if len(built.Targets) > 0 {
		p.selectNode(built.Targets[0])
	} else if len(built.Nodes) > 0 {
		p.selectNode(built.Nodes[0].ID)
	}
	a.status = tpl.Name()
}

func (a *NativeApp) nodeEntitiesDrawer(look studio) {
	p := &a.production
	if p.entityDraftKind == "" {
		p.entityDraftKind = "character"
	}
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(em(10), scrollbarLane(), em(14), em(10)), s.Gap(em(12))).Children(func() {
			muted(locales.NodeEntitiesHint()).Style(s.FontSize(em(captionSize)), s.LineHeight(1.4), s.Wrap(true))
			// Add new character / scene / prop card
			ui.Column().Style(s.Padding(em(10)), s.Gap(em(8)), s.Radius(em(8)), s.Background(look.well)).Children(func() {
				lobeTextInput(&p.entityDraftName).Placeholder(locales.NodeEntityNamePlaceholder()).Label(locales.NodeEntityName())
				kindOpts := []option{
					{"character", locales.NodeEntityCharacter()},
					{"scene", locales.NodeEntityScene()},
					{"prop", locales.NodeEntityProp()},
				}
				idSelect(&p.entityDraftKind, kindOpts).Label(locales.NodeEntityKind())
				lobeTextArea(&p.entityDraftPrompt).Style(s.Height(em(58))).Placeholder(locales.NodeEntityPromptPlaceholder()).Label(locales.NodeEntityPrompt())
				lobeButton(locales.NodeEntityAdd()).Style(s.Width(s.Fill), s.MinHeight(em(28)), s.Height(em(28))).
					Disabled(strings.TrimSpace(p.entityDraftName) == "").
					OnClick(viewAction(func() {
						p.pushGraphUndo(locales.NodeEntityAdd())
						p.graph.Entities = append(p.graph.Entities, storyEntity{
							ID:           fmt.Sprintf("ent-%d", len(p.graph.Entities)+1),
							Name:         strings.TrimSpace(p.entityDraftName),
							Kind:         p.entityDraftKind,
							VisualPrompt: strings.TrimSpace(p.entityDraftPrompt),
						})
						p.entityDraftName, p.entityDraftPrompt = "", ""
					}))
			})
			for idx, ent := range p.graph.Entities {
				entIdx := idx
				ui.Column().Key(ent.ID).Style(s.Padding(em(8), em(10)), s.Gap(em(4)), s.Radius(em(8)), s.Background(look.well)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(em(6))).Children(func() {
						ui.Text(ent.Name).Style(s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						metaPill(entityKindLabel(ent.Kind), pillViolet)
						toolIcon(locales.StudioRemove(), "trash-2").Style(s.Width(em(22)), s.Height(em(22))).OnClick(viewAction(func() {
							p.pushGraphUndo(locales.StudioRemove())
							p.graph.Entities = slices.Delete(p.graph.Entities, entIdx, entIdx+1)
						}))
					})
					if ent.VisualPrompt != "" {
						muted(ent.VisualPrompt).Style(s.FontSize(em(captionSize)), s.Wrap(true))
					}
				})
			}
		})
	})
}

func (a *NativeApp) graphViewEnhanced(w, h float32) {
	c := ui.Current()
	p := &a.production
	look := studioColors()
	t := c.Theme()

	// Keyboard shortcuts scoped to the Nodes canvas when not typing in a text input.
	if !a.anyModalOpen() && !c.FocusTakesText() && !c.ShortcutRepeated() {
		ui.Shortcut(ui.Cmd, ui.KeyZ, viewAction(func() {
			p.undoGraph(false)
		}))
		ui.Shortcut(ui.Cmd, ui.KeyY, viewAction(func() {
			p.undoGraph(true)
		}))
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ, viewAction(func() {
			p.undoGraph(true)
		}))
		ui.Shortcut(ui.Cmd, ui.KeyC, viewAction(func() {
			p.copySelectedNodes()
		}))
		ui.Shortcut(ui.Cmd, ui.KeyV, viewAction(func() {
			cx, cy := p.canvas.Center()
			p.pasteClipboardNodes(cx, cy)
		}))
		ui.Shortcut(ui.Cmd, ui.KeyD, viewAction(func() {
			p.duplicateNodes(p.selectedNodeIDs())
		}))
		ui.Shortcut(ui.Shift, ui.KeyL, viewAction(func() {
			p.autoLayoutGraph()
		}))
		ui.Shortcut(0, ui.KeyV, viewAction(func() {
			p.canvas.Tool = nodegraph.Select
		}))
		ui.Shortcut(0, ui.KeyH, viewAction(func() {
			p.canvas.Tool = nodegraph.Pan
		}))
		ui.Shortcut(0, ui.KeyDelete, viewAction(func() {
			if len(p.selectedNodeIDs()) > 0 {
				p.deleteNodes(p.selectedNodeIDs())
			}
		}))
		ui.Shortcut(0, ui.KeyBackspace, viewAction(func() {
			if len(p.selectedNodeIDs()) > 0 {
				p.deleteNodes(p.selectedNodeIDs())
			}
		}))
		ui.Shortcut(0, ui.KeyEscape, viewAction(func() {
			p.quickConnect.open = false
			p.canvasCtx.open = false
		}))

	}

	// Header strip: Undo/Redo, Node count, Canvas/Storyboard switcher, Stale badge
	ui.Row().Style(s.Align(s.Center), s.Height(em(headerSize)), s.Padding(0, em(12), 0, em(12)), s.Gap(em(8)), s.Shadow(s.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
		if width, _ := a.workspaceSize(); width < em(1200) {
			var kinds []option
			for _, k := range nodeKinds {
				kinds = append(kinds, option{k, kindLabel(k)})
			}
			idSelect(&p.kind, kinds).Label(locales.StudioAdd()).Style(s.Width(em(168)))
			lobeButton(locales.StudioAdd()).Disabled(a.nodeActionBusy() || len(p.graph.Nodes) >= 512).OnClick(viewAction(func() { a.addStudioNode(p.kind) }))
		} else {
			studioHeading(locales.StudioNodes(), "route")
			metaPill(strconv.Itoa(len(p.graph.Nodes)), pillNeutral)
		}
		toolGroup(func() {
			toolIcon(locales.EditorUndo(), "undo-2").Style(s.Width(em(24)), s.Height(em(24))).Tooltip(tooltipWithShortcut(locales.EditorUndo(), "Ctrl+Z")).Disabled(len(p.graphUndo) == 0).OnClick(viewAction(func() { p.undoGraph(false) }))
			toolIcon(locales.EditorRedo(), "redo-2").Style(s.Width(em(24)), s.Height(em(24))).Tooltip(tooltipWithShortcut(locales.EditorRedo(), "Ctrl+Y")).Disabled(len(p.graphRedo) == 0).OnClick(viewAction(func() { p.undoGraph(true) }))
		})
		if stale := p.staleNodeIDs(); len(stale) > 0 {
			btn := lobeQuietButton(locales.NodeRunStaleCount(len(stale))).Style(s.MinHeight(em(24)), s.Height(em(24)), s.Padding(0, em(8)), s.Background(look.warningSoft), s.TextColor(s.Palette.
				Warning)).Disabled(a.nodeActionBusy()).
				OnClick(viewAction(func() { a.openRunReview(stale, locales.NodeRunStaleCount(len(stale))) }))
			_ = btn
		}
		ui.Spacer()
		// OpenTV Canvas <-> Storyboard view switcher
		segmentedFill(&p.nodeViewMode, locales.NodeViewCanvas(), locales.NodeViewStoryboard()).Style(s.Width(em(188))).Label(locales.StudioNodes())
	})

	if p.nodeViewMode == 1 {
		a.storyboardView(look)
		a.runReviewDialog()
		return
	}

	p.canvas.Width = em(232)
	g := p.canvasGraph()
	if !p.fitted && len(g.Nodes) > 0 {
		x, y, x2, y2 := g.Nodes[0].X, g.Nodes[0].Y, g.Nodes[0].X, g.Nodes[0].Y
		for _, n := range g.Nodes {
			x = min(x, n.X)
			y = min(y, n.Y)
			x2 = max(x2, n.X+p.canvas.Width)
			y2 = max(y2, n.Y+104+24*float32(len(n.Inputs)))
		}
		fit := max(.25, min(1, (w-64)/max(1, x2-x), (h-96)/max(1, y2-y)))
		z := float32(math.Floor(float64(fit)*16) / 16)
		if fit >= .7 {
			z = 1
		}
		panX, panY := (w-(x+x2)*z)/2, (h-48-(y+y2)*z)/2
		if (x2-x)*z > w-64 {
			panX = 32 - x*z
		}
		if (y2-y)*z > h-96 {
			panY = 32 - y*z
		}
		p.canvas.SetView(float32(int(panX)), float32(int(panY)), z)
		p.fitted = true
	}

	types := strings.Split(locales.StudioFrames(), "|")
	textLabel := locales.NodePortText()
	p.canvas.Card, p.canvas.Line, p.canvas.Grid = look.panel, s.Palette.Border, s.Palette.Text.Alpha(0.07)
	p.canvas.Minimap = p.nodeMinimap
	p.canvas.ExternalDelete = true
	p.canvas.PortColor = func(name string) s.Color {
		if strings.HasPrefix(name, textLabel) {
			return look.trackRose.Mix(t.Text, 0.25)
		}
		for k, color := range []s.Color{look.trackSteel, look.trackTeal, look.trackAmber, look.trackViolet} {
			if k < len(types) && strings.HasPrefix(name, types[k]) {
				return color.Mix(t.Text, 0.2)
			}
		}
		return s.Palette.TextMuted
	}
	p.canvas.CanConnect = func(from, out, to, in int) bool {
		if from < 0 || from >= len(p.graph.Nodes) || to < 0 || to >= len(p.graph.Nodes) {
			return false
		}
		return canConnectNodes(p.graph.Nodes[from], p.graph.Nodes[to], in)
	}
	p.canvas.NodeBorder = func(i int) s.Color {
		if i < 0 || i >= len(p.graph.Nodes) {
			return s.Color{}
		}
		n := p.graph.Nodes[i]
		switch {
		case a.nodeRunningIDs[n.ID]:
			return s.Palette.Accent
		case a.nodeErrors[n.ID] != "":
			return s.Palette.Danger
		case n.Stale:
			return s.Palette.Warning
		}
		return s.Color{}
	}
	p.canvas.NodeMinimapColor = func(i int) s.Color {
		if i < 0 || i >= len(p.graph.Nodes) {
			return s.Color{}
		}
		_, tint := kindGlyph(p.graph.Nodes[i].Kind, look)
		return tint
	}
	p.canvas.TitleLead = func(i int) {
		if i >= len(p.graph.Nodes) {
			return
		}
		glyph, tint := kindGlyph(p.graph.Nodes[i].Kind, look)
		ui.Box().Style(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Background(tint.Alpha(0.22)), s.NoShrink(true)).Children(func() {
			ui.Icon(icons[glyph]).Style(s.Width(15), s.Height(15), s.TextColor(kindInk(tint, t)))
		})
	}
	p.canvas.TitleTrail = func(i int) {
		if i >= len(p.graph.Nodes) {
			return
		}
		n := p.graph.Nodes[i]
		switch {
		case a.nodeRunningIDs[n.ID]:
			metaPill(locales.NodeStatusRunning(), pillAccent)
		case a.nodeErrors[n.ID] != "":
			metaPill(locales.NodeStatusError(), pillDanger).Tooltip(a.nodeErrors[n.ID])
		case n.Stale:
			metaPill(locales.NodeStatusStale(), pillWarning).Tooltip(n.StaleReason)
		case len(n.Takes) > 0:
			metaPill(fmt.Sprintf("v%d", n.ActiveTake+1), pillSuccess)
		case slices.Contains(p.graph.Targets, n.ID):
			metaPill(locales.StudioOutput(), pillViolet)
		}
	}
	p.canvas.OnNodeDragStart = func() { p.pushGraphUndo(locales.NodeMove()) }
	p.canvas.OnPortDrop = func(ev nodegraph.PortDrop) {
		if ev.NodeIndex < 0 || ev.NodeIndex >= len(p.graph.Nodes) {
			return
		}
		p.canvasCtx.open = false
		seq := p.quickConnect.seq + 1
		p.quickConnect = quickConnectPopup{
			open:      true,
			seq:       seq,
			nodeID:    p.graph.Nodes[ev.NodeIndex].ID,
			portIndex: ev.PortIndex,
			output:    ev.Output,
			graphX:    ev.GraphX,
			graphY:    ev.GraphY,
			screenX:   ev.ScreenX,
			screenY:   ev.ScreenY,
		}
	}
	p.canvas.OnContext = func(hit nodegraph.ContextHit) {
		p.quickConnect.open = false
		nodeID := ""
		if hit.Kind == "node" && hit.Index >= 0 && hit.Index < len(p.graph.Nodes) {
			nodeID = p.graph.Nodes[hit.Index].ID
			p.selected = nodeID
		}
		seq := p.canvasCtx.seq + 1
		p.canvasCtx = canvasContextPopup{
			open:    true,
			seq:     seq,
			kind:    hit.Kind,
			nodeID:  nodeID,
			linkIdx: hit.Index,
			graphX:  hit.GraphX,
			graphY:  hit.GraphY,
			screenX: hit.ScreenX,
			screenY: hit.ScreenY,
		}
	}
	p.canvas.OnDoubleClickPane = func(gx, gy, sx, sy float32) {
		p.quickConnect.open = false
		seq := p.canvasCtx.seq + 1
		p.canvasCtx = canvasContextPopup{
			open:    true,
			seq:     seq,
			kind:    "pane",
			graphX:  gx,
			graphY:  gy,
			screenX: sx,
			screenY: sy,
		}
	}

	prev := slices.Clone(g.Links)
	var canvas ui.Element
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
		canvas = nodegraph.View(&p.canvas, &g, func(v *nodegraph.Node[string]) {
			node := p.node(v.Data)
			if node == nil {
				return
			}
			label := a.nodeSummary(*node)
			elidedText(label).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted)).Tooltip(label)
			if node.Kind == "director" || node.Kind == "script" {
				if len(node.Shots) > 0 {
					muted(locales.NodeStoryboardShots(len(node.Shots))).Style(s.FontSize(em(11)))
				}
			}
			if errMsg := a.nodeErrors[node.ID]; errMsg != "" {
				elidedText(errMsg).Style(s.FontSize(em(11)), s.TextColor(s.Palette.Danger)).Tooltip(errMsg)
			}
		}).Style(s.Width(s.Fill), s.Height(s.Fill))

		selIDs := p.selectedNodeIDs()
		if len(selIDs) > 1 {
			floatingBar().Style(s.Position(s.Absolute), s.Left(s.Percent(50)), s.Top(em(12))).Style(s.TranslatePercent(-50, 0)).Children(func() {
				metaPill(locales.NodeSelectedCount(len(selIDs)), pillAccent)
				ui.Box().Style(s.Width(1), s.Height(em(16)), s.Background(look.hairline), s.Margin(0, em(2)))
				svgToolIcon(locales.NodeAlignLeft(), lucide.AlignStartVertical(), em(26)).OnClick(viewAction(func() { p.alignSelectedNodes("left") }))
				svgToolIcon(locales.NodeAlignTop(), lucide.AlignStartHorizontal(), em(26)).OnClick(viewAction(func() { p.alignSelectedNodes("top") }))
				svgToolIcon(locales.NodeAlignCenterY(), lucide.AlignCenterHorizontal(), em(26)).OnClick(viewAction(func() { p.alignSelectedNodes("center-y") }))
				svgToolIcon(locales.NodeDistributeX(), lucide.AlignHorizontalSpaceAround(), em(26)).OnClick(viewAction(func() { p.alignSelectedNodes("distribute-x") }))
				ui.Box().Style(s.Width(1), s.Height(em(16)), s.Background(look.hairline), s.Margin(0, em(2)))
				primaryIconButton(locales.NodeRunSelected(), "play").Style(s.MinHeight(em(26)), s.Height(em(26)), s.Padding(0, em(10))).Disabled(a.nodeActionBusy()).OnClick(viewAction(func() {
					a.openRunReview(selIDs, locales.NodeRunSelected())
				}))
				svgToolIcon(locales.NodeDuplicate(), lucide.Copy(), em(26)).Tooltip(tooltipWithShortcut(locales.NodeDuplicate(), "Ctrl+D")).OnClick(viewAction(func() { p.duplicateNodes(selIDs) }))
				svgToolIcon(locales.StudioRemove(), lucide.Trash2(), em(26)).Tooltip(tooltipWithShortcut(locales.StudioRemove(), "Del")).OnClick(viewAction(func() { p.deleteNodes(selIDs) }))
				svgToolIcon(locales.ActionClose(), lucide.X(), em(26)).OnClick(viewAction(func() { p.canvas.Select(-1) }))
			})
		}

		floatingBar().Style(s.Position(s.Absolute), s.Left(s.Percent(50)), s.Bottom(em(14))).Style(s.TranslatePercent(-50, 0)).Children(func() {
			for _, tool := range []struct {
				tool         nodegraph.Tool
				label, glyph string
				key          string
			}{{nodegraph.Select, locales.StudioToolSelect(), "cursor", "V"}, {nodegraph.Pan, locales.StudioToolPan(), "hand", "H"}} {
				b := toolIcon(tool.label, tool.glyph).Style(s.Width(em(28)), s.Height(em(28))).
					Tooltip(tooltipWithShortcut(tool.label, tool.key)).OnClick(viewAction(func() { p.canvas.Tool = tool.tool }))
				if p.canvas.Tool == tool.tool {
					b.Style(s.Background(look.selected)).Style(s.TextColor(navigationInk(t)))
				}
			}
			ui.Box().Style(s.Width(1), s.Height(em(16)), s.Background(look.hairline), s.Margin(0, em(2)))
			svgToolIcon(locales.NodeAutoLayout(), lucide.LayoutGrid(), em(28)).
				Tooltip(tooltipWithShortcut(locales.NodeAutoLayout(), "Shift+L")).
				OnClick(viewAction(p.autoLayoutGraph))
			mapBtn := svgToolIcon(locales.NodeMinimap(), lucide.Map(), em(28)).OnClick(viewAction(func() { p.nodeMinimap = !p.nodeMinimap }))
			if p.nodeMinimap {
				mapBtn.Style(s.Background(look.selected)).Style(s.TextColor(navigationInk(t)))
			}
			ui.Box().Style(s.Width(1), s.Height(em(16)), s.Background(look.hairline), s.Margin(0, em(2)))
			toolIcon(locales.StudioZoomOut(), "zoom-out").Style(s.Width(em(26)), s.Height(em(26))).Tooltip(tooltipWithShortcut(locales.StudioZoomOut(), "Ctrl+−")).OnClick(viewAction(func() { p.canvas.ZoomBy(1 / 1.25) }))
			ui.Textf("%.0f%%", 100*p.canvas.Zoom()).Style(s.Font(monoFont), s.FontFeatures("tnum"), s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted), s.Width(em(42)), s.TextAlign(s.Center))
			toolIcon(locales.StudioZoomIn(), "zoom-in").Style(s.Width(em(26)), s.Height(em(26))).Tooltip(tooltipWithShortcut(locales.StudioZoomIn(), "Ctrl+=")).OnClick(viewAction(func() { p.canvas.ZoomBy(1.25) }))
			toolIcon(locales.StudioFit(), "maximize").Style(s.Width(em(26)), s.Height(em(26))).OnClick(viewAction(func() { p.fitted = false }))
			ui.Box().Style(s.Width(1), s.Height(em(16)), s.Background(look.hairline), s.Margin(0, em(2)))
			if a.nodeActionBusy() && a.nodeTaskCancel != nil {
				lobeButton(locales.ActionCancelTask()).Style(s.MinHeight(em(26)), s.Height(em(26)), s.Padding(0, em(10))).OnClick(viewAction(func() { a.nodeTaskCancel() }))
			} else {
				primaryIconButton(locales.NodeRunAll(), "play").Style(s.MinHeight(em(26)), s.Height(em(26)), s.Padding(0, em(10))).
					Disabled(len(p.graph.Targets) == 0).OnClick(viewAction(func() { a.openRunReview(p.graph.Targets, locales.NodeRunAll()) }))
			}
		})

		if p.quickConnect.open {
			a.quickConnectOverlay(look, w, h)
		}

		if p.canvasCtx.open {
			a.canvasContextOverlay(look, w, h)
		}
	})

	canvas.OnChange(viewAction(func() {
		rewired := !slices.Equal(prev, g.Links)
		if rewired {
			// Mark downstream stale when wiring changes.
			p.applyCanvas(g, true)
			if p.selected != "" {
				p.markDownstreamStale([]string{p.selected}, locales.NodeStaleUpstreamChanged())
			}
		} else {
			p.applyCanvas(g, false)
		}
	}))
	a.runReviewDialog()
}

func (a *NativeApp) quickConnectOverlay(look studio, w, h float32) {
	c := ui.Current()
	p := &a.production
	qc := p.quickConnect
	anchor := p.node(qc.nodeID)
	if anchor == nil {
		p.quickConnect.open = false
		return
	}
	opts := quickSpawnOptionsFor(*anchor, qc.output, qc.portIndex)
	header := locales.NodeQuickConnectDownstream()
	if !qc.output {
		header = locales.NodeQuickConnectUpstream()
	}
	headerW, _ := textExtent(0, ui.Span{Text: header, Style: s.Of(s.FontSize(em(11)), s.FontWeight(600))})
	menuW := headerW + em(52)
	for _, opt := range opts {
		lw, _ := textExtent(0, ui.Span{Text: opt.Label, Style: s.FontSize(em(captionSize))})
		menuW = max(menuW, lw+em(64)+scrollbarLane())
	}
	menuW = clampF32(menuW, em(160), min(em(260), max(em(160), w-em(16))))
	menuH := min(em(340), max(em(120), h-em(16)), em(float32(len(opts)*32+48)))
	left := clampF32(qc.screenX+10, em(8), max(em(8), w-menuW-em(8)))
	top := clampF32(qc.screenY-16, em(8), max(em(8), h-menuH-em(8)))
	t := c.Theme()
	menu := ui.Column().Key(fmt.Sprintf("qc-menu-%d", qc.seq)).Style(s.Position(s.Absolute), s.Left(left), s.Top(top), s.Width(menuW), s.MaxHeight(min(em(340), max(em(120), h-em(16)))), s.Radius(em(10)), s.Background(look.panel), s.BorderWidth(1), s.BorderColor(s.Palette.
		Border), s.Padding(em(6)), s.Gap(em(4))).
		Role(ui.RoleMenu).Label(locales.NodeQuickConnectTitle()).OnClick(viewAction(func() {}))
	menu.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Padding(em(2), em(8))).Children(func() {
			ui.Text(header).Style(s.FontSize(em(11)), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
			svgToolIcon(locales.ActionClose(), lucide.X(), em(20)).OnClick(viewAction(func() { p.quickConnect.open = false }))
		})
		ui.ScrollView().Style(s.MaxHeight(em(280))).Children(func() {
			ui.Column().Style(s.Gap(em(2)), s.Padding(0, scrollbarLane(), 0, 0)).Children(func() {
				for _, opt := range opts {
					o := opt
					glyph, tint := kindGlyph(o.Kind, look)
					btn := ui.ButtonBase().Key("qc-"+o.Kind).Style(s.Width(s.Fill), s.Direction(s.Horizontal), s.Gap(em(8)), s.Padding(em(5), em(8)), s.Radius(em(6)), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer)).Role(ui.RoleMenuItem).Label(o.Label)
					{
						btn.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
					}
					btn.OnClick(viewAction(func() {
						p.quickSpawnNode(qc.nodeID, qc.output, qc.portIndex, o, qc.graphX, qc.graphY, a.speechModels.preferred)
						p.quickConnect.open = false
					}))
					btn.Children(func() {
						ui.Box().Style(s.Width(em(20)), s.Height(em(20)), s.Radius(em(5)), s.Align(s.Center), s.Justify(s.Center), s.Background(tint.Alpha(0.22)), s.NoShrink(true)).Children(func() {
							icon(glyph).Style(s.Width(em(12)), s.Height(em(12)), s.TextColor(kindInk(tint, t)))
						})
						ui.Text(o.Label).Style(s.FontSize(em(captionSize)), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					})
				}
			})
		})
	})
	dismiss := func() { p.quickConnect.open = false; refreshView() }
	menuSize := menu.Size()
	dismissOutside := func() {
		if menuSize.Peek().Width <= 0 {
			return
		}
		dismiss()
	}
	menu.OnPressOutside(dismissOutside).OverlayShortcut(0, ui.KeyEscape, dismiss)
}

func (a *NativeApp) canvasContextOverlay(look studio, w, h float32) {

	p := &a.production
	ctx := p.canvasCtx

	type ctxEntry struct {
		key, label string
		svg        *ui.SVG
		danger     bool
		disabled   bool
		divider    bool
		click      func()
	}
	title := locales.NodeContextPane()
	if ctx.kind == "node" {
		if n := p.node(ctx.nodeID); n != nil {
			title = kindLabel(n.Kind)
		}
	} else if ctx.kind == "link" {
		title = locales.NodeContextLink()
	}
	var entries []ctxEntry
	addItem := func(key, label string, svg *ui.SVG, danger, disabled bool, click func()) {
		entries = append(entries, ctxEntry{key: key, label: label, svg: svg, danger: danger, disabled: disabled, click: click})
	}
	addDivider := func() {
		entries = append(entries, ctxEntry{divider: true})
	}
	switch ctx.kind {
	case "node":
		nodeID := ctx.nodeID
		addItem("run", locales.NodeRunSingle(), lucide.Play(), false, a.nodeActionBusy(), func() {
			a.openRunReview([]string{nodeID}, locales.NodeRunSingle())
		})
		addItem("run-from", locales.NodeRunFromHere(), lucide.FastForward(), false, a.nodeActionBusy(), func() {
			targets := append([]string{nodeID}, p.graph.findDownstreamIDs([]string{nodeID})...)
			a.openRunReview(targets, locales.NodeRunFromHere())
		})
		addItem("branch", locales.NodeBranchAB(), lucide.GitBranch(), false, false, func() { p.branchNodeAB(nodeID) })
		addDivider()
		addItem("copy", locales.NodeCopy(), lucide.Copy(), false, false, func() {
			p.selectNode(nodeID)
			p.copySelectedNodes()
		})
		addItem("dup", locales.NodeDuplicate(), lucide.CopyPlus(), false, false, func() { p.duplicateNodes([]string{nodeID}) })
		addItem("target", locales.NodeSetOutput(), lucide.Target(), false, false, func() { p.graph.Targets = []string{nodeID} })
		addDivider()
		addItem("del", locales.StudioRemove(), lucide.Trash2(), true, len(p.graph.Nodes) < 2, func() { p.deleteNodes([]string{nodeID}) })
	case "link":
		linkIdx := ctx.linkIdx
		addItem("del-link", locales.NodeDisconnect(), lucide.Unlink(), true, false, func() { p.deleteLinkIndex(linkIdx) })
	default:
		for _, k := range []string{"text", "script", "director", "image", "media", "speak", "sequence", "compose"} {
			kind := k
			addItem("add-"+kind, locales.StudioAdd()+" · "+kindLabel(kind), lucide.Plus(), false, len(p.graph.Nodes) >= 512, func() {
				p.addNodeAt(kind, ctx.graphX, ctx.graphY, a.speechModels.preferred)
			})
		}
		addDivider()
		if p.nodeClip != nil && len(p.nodeClip.nodes) > 0 {
			addItem("paste", locales.NodePaste(), lucide.Clipboard(), false, false, func() { p.pasteClipboardNodes(ctx.graphX, ctx.graphY) })
		}
		addItem("layout", locales.NodeAutoLayout(), lucide.LayoutGrid(), false, false, p.autoLayoutGraph)
		addItem("fit", locales.StudioFit(), lucide.Maximize2(), false, false, func() { p.fitted = false })
		if stale := p.staleNodeIDs(); len(stale) > 0 {
			addItem("stale", locales.NodeRunStaleCount(len(stale)), lucide.RefreshCw(), false, a.nodeActionBusy(), func() {
				a.openRunReview(stale, locales.NodeRunStaleCount(len(stale)))
			})
		}
	}

	titleW, _ := textExtent(0, ui.Span{Text: title, Style: s.Of(s.FontSize(em(11)), s.FontWeight(600))})
	menuW := titleW + em(52)
	estH := em(42)
	for _, entry := range entries {
		if entry.divider {
			estH += em(9)
			continue
		}
		lw, _ := textExtent(0, ui.Span{Text: entry.label, Style: s.FontSize(em(captionSize))})
		menuW = max(menuW, lw+em(54))
		estH += em(30)
	}
	maxMenuH := max(em(120), h-em(16))
	scrollable := estH > maxMenuH
	if scrollable {
		menuW += scrollbarLane()
	}
	menuW = clampF32(menuW, em(152), min(em(260), max(em(152), w-em(16))))
	menuH := min(estH, maxMenuH)
	left := clampF32(ctx.screenX, em(8), max(em(8), w-menuW-em(8)))
	top := clampF32(ctx.screenY, em(8), max(em(8), h-menuH-em(8)))

	renderItems := func() {
		for idx, entry := range entries {
			if entry.divider {
				ui.Divider().Key(fmt.Sprintf("div-%d", idx)).Style(s.Background(look.hairline))
				continue
			}
			e := entry
			btn := ui.ButtonBase().Key(e.key).Style(s.Width(s.Fill), s.Direction(s.Horizontal), s.Gap(em(8)), s.Padding(em(6), em(8)), s.Radius(em(6)), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer)).Role(ui.RoleMenuItem).Label(e.label).Disabled(e.disabled)
			if !e.disabled {
				btn.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
			}
			btn.OnClick(viewAction(func() {
				p.canvasCtx.open = false
				e.click()
			}))
			btn.Children(func() {
				ink := s.Palette.TextMuted
				if e.danger {
					ink = s.Palette.Danger
				}
				ui.Icon(e.svg).Style(s.Width(em(13)), s.Height(em(13)), s.TextColor(ink), s.NoShrink(true))
				txtInk := s.Palette.Text
				if e.danger {
					txtInk = s.Palette.Danger
				} else if e.disabled {
					txtInk = s.Palette.TextMuted
				}
				ui.Text(e.label).Style(s.FontSize(em(captionSize)), s.TextColor(txtInk), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			})
		}
	}

	menu := ui.Column().Key(fmt.Sprintf("ctx-menu-%d", ctx.seq)).Style(s.Position(s.Absolute), s.Left(left), s.Top(top), s.Width(menuW), s.MaxHeight(maxMenuH), s.Radius(em(10)), s.Background(look.panel), s.BorderWidth(1), s.BorderColor(s.Palette.
		Border), s.Padding(em(6)), s.Gap(em(2))).
		Role(ui.RoleMenu).Label(locales.NodeContextMenu()).OnClick(viewAction(func() {}))
	menu.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Padding(em(2), em(8)), s.NoShrink(true)).Children(func() {
			ui.Text(title).Style(s.FontSize(em(11)), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
			svgToolIcon(locales.ActionClose(), lucide.X(), em(20)).OnClick(viewAction(func() { p.canvasCtx.open = false }))
		})
		if scrollable {
			ui.ScrollView().Style(s.MaxHeight(max(em(80), maxMenuH-em(38)))).Children(func() {
				ui.Column().Style(s.Gap(em(2)), s.Padding(0, scrollbarLane(), 0, 0)).Children(renderItems)
			})
		} else {
			renderItems()
		}
	})
	dismiss := func() {
		if p.canvasCtx.seq == ctx.seq {
			p.canvasCtx.open = false
			refreshView()
		}
	}
	menuSize := menu.Size()
	dismissOutside := func() {
		if menuSize.Peek().Width <= 0 {
			return
		}
		dismiss()
	}
	menu.OnPressOutside(dismissOutside).OverlayShortcut(0, ui.KeyEscape, dismiss)
}

// storyboardView mirrors OpenTV's Storyboard mode: linear shot cards & node
// outputs with inline prompt/dialogue editing, take switching, and one-click run.
func (a *NativeApp) storyboardView(look studio) {
	c := ui.Current()
	p := &a.production
	t := c.Theme()
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(em(16), em(18)+scrollbarLane(), em(24), em(18)), s.Gap(em(14))).Children(func() {
			if len(p.graph.Entities) > 0 {
				ui.Row().Style(s.Wrap(true), s.Gap(em(6)), s.Align(s.Center)).Children(func() {
					muted(locales.NodeRailEntities() + ":").Style(s.FontSize(em(captionSize)))
					for _, ent := range p.graph.Entities {
						metaPill(ent.Name+" · "+entityKindLabel(ent.Kind), pillViolet).Tooltip(ent.VisualPrompt)
					}
				})
			}
			// Show structured shots from director/script nodes first, then pipeline cards.
			hasShots := false
			for i := range p.graph.Nodes {
				n := &p.graph.Nodes[i]
				if len(n.Shots) == 0 {
					continue
				}
				hasShots = true
				ui.Column().Key("sb-dir-" + n.ID).Style(s.Gap(em(8))).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(em(8))).Children(func() {
						designHeading(kindLabel(n.Kind)+" · "+a.nodeSummary(*n), headingSize, 3).Style(s.Grow(1), s.MinWidth(0))
						lobeButton(locales.NodeExpandShots()).Style(s.MinHeight(em(26)), s.Height(em(26))).Disabled(a.nodeActionBusy()).OnClick(viewAction(func() {
							p.expandDirectorShots(n.ID, a.speechModels.preferred)
						}))
					})
					dirID := n.ID
					markShotStale := viewAction(func() {
						p.markDownstreamStale([]string{dirID}, locales.NodeStaleUpstreamChanged())
					})
					for si := range n.Shots {
						sh := &n.Shots[si]
						ui.Column().Key(fmt.Sprintf("shot-%s-%d", n.ID, si)).Style(s.Padding(em(12)), s.Gap(em(8)), s.Radius(em(8)), s.Background(look.well)).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(em(8))).Children(func() {
								metaPill(fmt.Sprintf("#%02d", si+1), pillAccent)
								lobeTextInput(&sh.Title).Style(s.Grow(1), s.MinWidth(0)).Label(locales.NodeShotTitle()).OnChange(markShotStale)
								metaPill(fmt.Sprintf("%ds", max(1, sh.DurationSec)), pillNeutral)
							})
							designField(locales.NodeShotVisual(), func() ui.Element {
								return lobeTextArea(&sh.VisualPrompt).Style(s.Height(em(52))).Label(locales.NodeShotVisual()).OnChange(markShotStale)
							})
							designField(locales.NodeShotDialogue(), func() ui.Element {
								return lobeTextInput(&sh.Dialogue).Label(locales.NodeShotDialogue()).OnChange(markShotStale)
							})
						})
					}
				})
			}
			if !hasShots {
				muted(locales.NodeStoryboardEmptyHint()).Style(s.FontSize(em(captionSize)), s.Wrap(true))
			}
			// Pipeline cards list
			for i := range p.graph.Nodes {
				n := &p.graph.Nodes[i]
				nodeID := n.ID
				glyph, tint := kindGlyph(n.Kind, look)
				ui.Row().Key("sb-node-"+nodeID).Style(s.Padding(em(10), em(12)), s.Gap(em(10)), s.Radius(em(8)), s.Background(look.well), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(em(28)), s.Height(em(28)), s.Radius(em(7)), s.Align(s.Center), s.Justify(s.Center), s.Background(tint.Alpha(0.22)), s.NoShrink(true)).Children(func() {
						icon(glyph).Style(s.Width(em(15)), s.Height(em(15)), s.TextColor(kindInk(tint, t)))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(2))).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(em(6))).Children(func() {
							ui.Text(kindLabel(n.Kind)).Style(s.FontWeight(600), s.SingleLine(true))
							if len(n.Takes) > 0 {
								metaPill(fmt.Sprintf("v%d", n.ActiveTake+1), pillSuccess)
							}
							if n.Stale {
								metaPill(locales.NodeStatusStale(), pillWarning)
							}
						})
						elidedText(a.nodeSummary(*n)).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted), s.MinWidth(0))
					})
					lobeQuietButton(locales.NodeLocate()).Style(s.MinHeight(em(26)), s.Height(em(26))).OnClick(viewAction(func() {
						p.nodeViewMode = 0
						p.selectNode(nodeID)
					}))
					if n.Kind != "media" && n.Kind != "subtitles" {
						iconButton(locales.NodeRunSingle(), "play").Style(s.MinHeight(em(26)), s.Height(em(26))).Disabled(a.nodeActionBusy()).OnClick(viewAction(func() {
							a.openRunReview([]string{nodeID}, locales.NodeRunSingle())
						}))
					}
				})
			}
		})
	})
}

// runReviewDialog mirrors OpenTV's RunReviewDialog: preflight every node in
// topological order before starting execution, showing Run / Reuse / Blocked.
func (a *NativeApp) runReviewDialog() {
	r := &a.production.runReview
	if !r.open {
		return
	}
	look := studioColors()

	blockedCount := 0
	runCount := 0
	for _, row := range r.rows {
		switch row.State {
		case "blocked":
			blockedCount++
		case "run":
			runCount++
		}
	}
	fixedDialog(&r.open, locales.NodeRunReviewTitle(), 560, 0, func() {
		muted(locales.NodeRunReviewDesc()).Style(s.FontSize(em(captionSize)), s.Wrap(true))
		ui.ScrollView().Style(s.MaxHeight(em(280))).Children(func() {
			ui.Column().Style(s.Gap(em(6)), s.Padding(0, scrollbarLane(), 0, 0)).Children(func() {
				for _, row := range r.rows {
					ui.Row().Key("rr-"+row.NodeID).Style(s.Padding(em(8), em(10)), s.Gap(em(8)), s.Radius(em(8)), s.Background(look.well), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(2))).Children(func() {
							elidedText(row.Label).Style(s.FontWeight(500), s.MinWidth(0))
							if row.Reason != "" {
								ui.Text(row.Reason).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.Danger))
							}
						})
						switch row.State {
						case "blocked":
							metaPill(locales.NodeRunStateBlocked(), pillDanger)
						case "reuse":
							metaPill(locales.NodeRunStateReuse(), pillSuccess)
						default:
							metaPill(locales.NodeRunStateRun(), pillAccent)
						}
					})
				}
			})
		})
		if r.needsPaid {
			inlineSwitch(&a.production.paid, locales.StudioPaid())
		}
	}, func() {
		lobeButton(locales.ActionCancel()).OnClick(viewAction(func() { r.open = false }))
		disabled := blockedCount > 0 || (r.needsPaid && !a.production.paid)
		label := locales.NodeRunReviewStart(max(1, runCount))
		if blockedCount > 0 {
			label = locales.NodeRunReviewBlocked(blockedCount)
		}
		stylePrimaryDisabled(lobePrimaryButton(label), disabled).OnClick(viewAction(func() {
			targets := slices.Clone(r.targets)
			paid := a.production.paid
			a.production.paid = false
			r.open = false
			a.executeProductionTargets(targets, true, paid)
		}))
	})
}
