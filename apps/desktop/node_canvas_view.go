package main

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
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

func (a *NativeApp) nodeLibraryRail(c *ui.Context) {
	p := &a.production
	look := studioColors(c)
	panelTabs(c, &p.nodeRailTab, locales.StudioAdd(), locales.NodeRailList(), locales.NodeRailTemplates(), locales.NodeRailEntities()).Label(locales.StudioNodes())
	switch p.nodeRailTab {
	case 1:
		a.nodeListDrawer(c, look)
	case 2:
		a.nodeTemplatesDrawer(c, look)
	case 3:
		a.nodeEntitiesDrawer(c, look)
	default:
		a.nodeAddDrawer(c, look)
	}
}

func (a *NativeApp) nodeAddDrawer(c *ui.Context, look studio) {
	p := &a.production
	t := c.Theme()
	ui.Box(c).Shrink(0).Padding(em(c, 8), em(c, 10), em(c, 4), em(c, 10)).Children(func() {
		lobeSearchField(c, &p.nodeSearch, func() {}).Placeholder(locales.NodeSearchPlaceholder()).Label(locales.NodeSearchPlaceholder())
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
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(em(c, 4), scrollbarLane(c), em(c, 14), em(c, 8)).Gap(em(c, 14)).Children(func() {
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
				ui.Column(c.Key(g.title)).Gap(em(c, 3)).Children(func() {
					ui.Text(c, g.title).FontSize(em(c, 11)).FontWeight(600).TextColor(t.TextMuted).Padding(0, em(c, 8), em(c, 2), em(c, 8)).SingleLine()
					for _, kind := range matched {
						glyph, tint := kindGlyph(kind, look)
						disabled := a.nodeActionBusy() || len(p.graph.Nodes) >= 512
						item := ui.ButtonBase(c.Key(kind)).FillWidth().Gap(em(c, 10)).Padding(em(c, 6), em(c, 8)).Radius(em(c, 8)).
							AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).Label(kindLabel(kind)).Disabled(disabled).OnClick(func() { a.addStudioNode(kind) })
						if item.Hovered() && !disabled {
							item.Background(t.SurfaceHover)
						}
						item.Children(func() {
							ui.Box(c).Size(em(c, 26), em(c, 26)).Radius(em(c, 7)).Center().Background(tint.Alpha(0.22)).Shrink(0).Children(func() {
								icon(c, glyph).Size(em(c, 15), em(c, 15)).TextColor(kindInk(tint, t))
							})
							ui.Text(c, kindLabel(kind)).SingleLine().Grow(1).MinWidth(0)
						})
					}
				})
			}
		})
	})
}

func (a *NativeApp) nodeListDrawer(c *ui.Context, look studio) {
	p := &a.production
	t := c.Theme()
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(em(c, 8), scrollbarLane(c), em(c, 12), em(c, 8)).Gap(em(c, 4)).Children(func() {
			for i, n := range p.graph.Nodes {
				nodeID := n.ID
				selected := p.selected == nodeID
				glyph, tint := kindGlyph(n.Kind, look)
				row := ui.ButtonBase(c.Key(nodeID)).FillWidth().Row().Gap(em(c, 8)).Padding(em(c, 6), em(c, 8)).Radius(em(c, 7)).
					AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).Label(kindLabel(n.Kind) + " " + a.nodeSummary(n))
				if selected {
					row.Background(look.rowSelected)
				} else if row.Hovered() {
					row.Background(t.SurfaceHover)
				}
				row.OnClick(func() {
					p.selectNode(nodeID)
					if n.Position != nil {
						w, h := p.canvas.NodeSize(i)
						p.canvas.CenterOn(n.Position.X+w/2, n.Position.Y+h/2)
					}
				})
				row.Children(func() {
					ui.Box(c).Size(em(c, 24), em(c, 24)).Radius(em(c, 6)).Center().Background(tint.Alpha(0.20)).Shrink(0).Children(func() {
						icon(c, glyph).Size(em(c, 14), em(c, 14)).TextColor(kindInk(tint, t))
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 1)).Children(func() {
						ui.Text(c, kindLabel(n.Kind)).FontSize(em(c, captionSize)).FontWeight(600).SingleLine()
						elidedText(c, a.nodeSummary(n)).FontSize(em(c, 11)).TextColor(t.TextMuted).MinWidth(0)
					})
					switch {
					case a.nodeRunningIDs[nodeID]:
						metaPill(c, locales.NodeStatusRunning(), pillAccent)
					case a.nodeErrors[nodeID] != "":
						metaPill(c, locales.NodeStatusError(), pillDanger)
					case n.Stale:
						metaPill(c, locales.NodeStatusStale(), pillWarning)
					case p.files[nodeID] != "" || len(n.Takes) > 0:
						metaPill(c, fmt.Sprintf("v%d", max(1, n.ActiveTake+1)), pillSuccess)
					}
				})
			}
		})
	})
}

func (a *NativeApp) nodeTemplatesDrawer(c *ui.Context, look studio) {
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(em(c, 10), scrollbarLane(c), em(c, 14), em(c, 10)).Gap(em(c, 8)).Children(func() {
			for _, tpl := range builtinWorkflowTemplates {
				template := tpl
				card := ui.Column(c.Key(template.ID)).Padding(em(c, 10), em(c, 12)).Gap(em(c, 6)).Radius(em(c, 8)).Background(look.well)
				card.Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(em(c, 6)).Children(func() {
						ui.Text(c, template.Name()).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
						metaPill(c, locales.NodeTemplateNodes(len(template.Build("", "").Nodes)), pillViolet)
					})
					muted(c, template.Description()).FontSize(em(c, captionSize)).LineHeight(1.4).Wrap()
					lobeButton(c, locales.NodeTemplateApply()).FillWidth().MinHeight(em(c, 28)).Height(em(c, 28)).Disabled(a.nodeActionBusy()).OnClick(func() {
						a.applyWorkflowTemplate(template)
					})
				})
			}
		})
	})
}

func (a *NativeApp) applyWorkflowTemplate(tpl workflowTemplate) {
	p := &a.production
	p.pushGraphUndo(tpl.Name())
	built := tpl.Build(a.mediaPath, a.speechModels.preferred)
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

func (a *NativeApp) nodeEntitiesDrawer(c *ui.Context, look studio) {
	p := &a.production
	if p.entityDraftKind == "" {
		p.entityDraftKind = "character"
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(em(c, 10), scrollbarLane(c), em(c, 14), em(c, 10)).Gap(em(c, 12)).Children(func() {
			muted(c, locales.NodeEntitiesHint()).FontSize(em(c, captionSize)).LineHeight(1.4).Wrap()
			// Add new character / scene / prop card
			ui.Column(c).Padding(em(c, 10)).Gap(em(c, 8)).Radius(em(c, 8)).Background(look.well).Children(func() {
				lobeTextInput(c, &p.entityDraftName).Placeholder(locales.NodeEntityNamePlaceholder()).Label(locales.NodeEntityName())
				kindOpts := []option{
					{"character", locales.NodeEntityCharacter()},
					{"scene", locales.NodeEntityScene()},
					{"prop", locales.NodeEntityProp()},
				}
				idSelect(c, &p.entityDraftKind, kindOpts).Label(locales.NodeEntityKind())
				lobeTextArea(c, &p.entityDraftPrompt).Height(em(c, 58)).Placeholder(locales.NodeEntityPromptPlaceholder()).Label(locales.NodeEntityPrompt())
				lobeButton(c, locales.NodeEntityAdd()).FillWidth().MinHeight(em(c, 28)).Height(em(c, 28)).
					Disabled(strings.TrimSpace(p.entityDraftName) == "").
					OnClick(func() {
						p.pushGraphUndo(locales.NodeEntityAdd())
						p.graph.Entities = append(p.graph.Entities, storyEntity{
							ID:           fmt.Sprintf("ent-%d", len(p.graph.Entities)+1),
							Name:         strings.TrimSpace(p.entityDraftName),
							Kind:         p.entityDraftKind,
							VisualPrompt: strings.TrimSpace(p.entityDraftPrompt),
						})
						p.entityDraftName, p.entityDraftPrompt = "", ""
					})
			})
			for idx, ent := range p.graph.Entities {
				entIdx := idx
				ui.Column(c.Key(ent.ID)).Padding(em(c, 8), em(c, 10)).Gap(em(c, 4)).Radius(em(c, 8)).Background(look.well).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(em(c, 6)).Children(func() {
						ui.Text(c, ent.Name).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
						metaPill(c, entityKindLabel(ent.Kind), pillViolet)
						toolIcon(c, locales.StudioRemove(), "trash-2").Size(em(c, 22), em(c, 22)).OnClick(func() {
							p.pushGraphUndo(locales.StudioRemove())
							p.graph.Entities = slices.Delete(p.graph.Entities, entIdx, entIdx+1)
						})
					})
					if ent.VisualPrompt != "" {
						muted(c, ent.VisualPrompt).FontSize(em(c, captionSize)).Wrap()
					}
				})
			}
		})
	})
}

func (a *NativeApp) graphViewEnhanced(c *ui.Context, w, h float32) {
	p := &a.production
	look := studioColors(c)
	t := c.Theme()

	// Keyboard shortcuts scoped to the Nodes canvas when not typing in a text input.
	if !a.anyModalOpen() && !c.FocusTakesText() && !c.ShortcutRepeated() {
		switch {
		case c.Shortcut(ui.Cmd, ui.KeyZ):
			p.undoGraph(false)
		case c.Shortcut(ui.Cmd, ui.KeyY), c.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ):
			p.undoGraph(true)
		case c.Shortcut(ui.Cmd, ui.KeyC):
			p.copySelectedNodes()
		case c.Shortcut(ui.Cmd, ui.KeyV):
			cx, cy := p.canvas.Center()
			p.pasteClipboardNodes(cx, cy)
		case c.Shortcut(ui.Cmd, ui.KeyD):
			p.duplicateNodes(p.selectedNodeIDs())
		case c.Shortcut(ui.Shift, ui.KeyL):
			p.autoLayoutGraph()
		case c.Shortcut(0, ui.KeyV):
			p.canvas.Tool = nodegraph.Select
		case c.Shortcut(0, ui.KeyH):
			p.canvas.Tool = nodegraph.Pan
		case c.Shortcut(0, ui.KeyDelete), c.Shortcut(0, ui.KeyBackspace):
			if len(p.selectedNodeIDs()) > 0 {
				p.deleteNodes(p.selectedNodeIDs())
			}
		case c.Shortcut(0, ui.KeyEscape):
			p.quickConnect.open = false
			p.canvasCtx.open = false
		}
	}

	// Header strip: Undo/Redo, Node count, Canvas/Storyboard switcher, Stale badge
	ui.Row(c).AlignItems(ui.Center).Height(em(c, headerSize)).PaddingX(em(c, 12)).Gap(em(c, 8)).InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
		if width, _ := a.workspaceSize(c); width < em(c, 1200) {
			var kinds []option
			for _, k := range nodeKinds {
				kinds = append(kinds, option{k, kindLabel(k)})
			}
			idSelect(c, &p.kind, kinds).Label(locales.StudioAdd()).Width(em(c, 168))
			lobeButton(c, locales.StudioAdd()).Disabled(a.nodeActionBusy() || len(p.graph.Nodes) >= 512).OnClick(func() { a.addStudioNode(p.kind) })
		} else {
			studioHeading(c, locales.StudioNodes(), "route")
			metaPill(c, strconv.Itoa(len(p.graph.Nodes)), pillNeutral)
		}
		toolGroup(c, func() {
			toolIcon(c, locales.EditorUndo(), "undo-2").Size(em(c, 24), em(c, 24)).Tooltip(tooltipWithShortcut(locales.EditorUndo(), "Ctrl+Z")).Disabled(len(p.graphUndo) == 0).OnClick(func() { p.undoGraph(false) })
			toolIcon(c, locales.EditorRedo(), "redo-2").Size(em(c, 24), em(c, 24)).Tooltip(tooltipWithShortcut(locales.EditorRedo(), "Ctrl+Y")).Disabled(len(p.graphRedo) == 0).OnClick(func() { p.undoGraph(true) })
		})
		if stale := p.staleNodeIDs(); len(stale) > 0 {
			btn := lobeQuietButton(c, locales.NodeRunStaleCount(len(stale))).MinHeight(em(c, 24)).Height(em(c, 24)).Padding(0, em(c, 8)).
				Background(look.warningSoft).TextColor(t.Warning).Disabled(a.nodeActionBusy()).
				OnClick(func() { a.openRunReview(stale, locales.NodeRunStaleCount(len(stale))) })
			_ = btn
		}
		ui.Spacer(c)
		// OpenTV Canvas <-> Storyboard view switcher
		segmentedFill(c, &p.nodeViewMode, locales.NodeViewCanvas(), locales.NodeViewStoryboard()).Width(em(c, 188)).Label(locales.StudioNodes())
	})

	if p.nodeViewMode == 1 {
		a.storyboardView(c, look)
		return
	}

	p.canvas.Width = em(c, 232)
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
	p.canvas.Card, p.canvas.Line, p.canvas.Grid = look.panel, t.Border, t.Text.Alpha(0.07)
	p.canvas.Minimap = p.nodeMinimap
	p.canvas.ExternalDelete = true
	p.canvas.PortColor = func(name string) ui.Color {
		if strings.HasPrefix(name, textLabel) {
			return look.trackRose.Mix(t.Text, 0.25)
		}
		for k, color := range []ui.Color{look.trackSteel, look.trackTeal, look.trackAmber, look.trackViolet} {
			if k < len(types) && strings.HasPrefix(name, types[k]) {
				return color.Mix(t.Text, 0.2)
			}
		}
		return t.TextMuted
	}
	p.canvas.CanConnect = func(from, out, to, in int) bool {
		if from < 0 || from >= len(p.graph.Nodes) || to < 0 || to >= len(p.graph.Nodes) {
			return false
		}
		return canConnectNodes(p.graph.Nodes[from], p.graph.Nodes[to], in)
	}
	p.canvas.NodeBorder = func(i int) ui.Color {
		if i < 0 || i >= len(p.graph.Nodes) {
			return ui.Color{}
		}
		n := p.graph.Nodes[i]
		switch {
		case a.nodeRunningIDs[n.ID]:
			return t.Accent
		case a.nodeErrors[n.ID] != "":
			return t.Danger
		case n.Stale:
			return t.Warning
		}
		return ui.Color{}
	}
	p.canvas.NodeMinimapColor = func(i int) ui.Color {
		if i < 0 || i >= len(p.graph.Nodes) {
			return ui.Color{}
		}
		_, tint := kindGlyph(p.graph.Nodes[i].Kind, look)
		return tint
	}
	p.canvas.TitleLead = func(c *ui.Context, i int) {
		if i >= len(p.graph.Nodes) {
			return
		}
		glyph, tint := kindGlyph(p.graph.Nodes[i].Kind, look)
		ui.Box(c).Size(24, 24).Radius(6).Center().Background(tint.Alpha(0.22)).Shrink(0).Children(func() {
			ui.Icon(c, icons[glyph]).Size(15, 15).TextColor(kindInk(tint, t))
		})
	}
	p.canvas.TitleTrail = func(c *ui.Context, i int) {
		if i >= len(p.graph.Nodes) {
			return
		}
		n := p.graph.Nodes[i]
		switch {
		case a.nodeRunningIDs[n.ID]:
			metaPill(c, locales.NodeStatusRunning(), pillAccent)
		case a.nodeErrors[n.ID] != "":
			metaPill(c, locales.NodeStatusError(), pillDanger).Tooltip(a.nodeErrors[n.ID])
		case n.Stale:
			metaPill(c, locales.NodeStatusStale(), pillWarning).Tooltip(n.StaleReason)
		case len(n.Takes) > 0:
			metaPill(c, fmt.Sprintf("v%d", n.ActiveTake+1), pillSuccess)
		case slices.Contains(p.graph.Targets, n.ID):
			metaPill(c, locales.StudioOutput(), pillViolet)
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
	ui.Box(c).Grow(1).MinHeight(0).Clip().Children(func() {
		canvas = nodegraph.View(c, &p.canvas, &g, func(v *nodegraph.Node[string]) {
			node := p.node(v.Data)
			if node == nil {
				return
			}
			label := a.nodeSummary(*node)
			elidedText(c, label).FontSize(em(c, captionSize)).TextColor(t.TextMuted).Tooltip(label)
			if node.Kind == "director" || node.Kind == "script" {
				if len(node.Shots) > 0 {
					muted(c, locales.NodeStoryboardShots(len(node.Shots))).FontSize(em(c, 11))
				}
			}
			if errMsg := a.nodeErrors[node.ID]; errMsg != "" {
				elidedText(c, errMsg).FontSize(em(c, 11)).TextColor(t.Danger).Tooltip(errMsg)
			}
		}).Fill()

		// OpenTV-style MultiSelectBar floating near top center when 2+ nodes are selected.
		selIDs := p.selectedNodeIDs()
		if len(selIDs) > 1 {
			floatingBar(c).Absolute().LeftPercent(50).TranslatePercent(-50, 0).Top(em(c, 12)).Children(func() {
				metaPill(c, locales.NodeSelectedCount(len(selIDs)), pillAccent)
				ui.Box(c).Width(1).Height(em(c, 16)).Background(look.hairline).Margin(0, em(c, 2))
				svgToolIcon(c, locales.NodeAlignLeft(), lucide.AlignStartVertical(), em(c, 26)).OnClick(func() { p.alignSelectedNodes("left") })
				svgToolIcon(c, locales.NodeAlignTop(), lucide.AlignStartHorizontal(), em(c, 26)).OnClick(func() { p.alignSelectedNodes("top") })
				svgToolIcon(c, locales.NodeAlignCenterY(), lucide.AlignCenterHorizontal(), em(c, 26)).OnClick(func() { p.alignSelectedNodes("center-y") })
				svgToolIcon(c, locales.NodeDistributeX(), lucide.AlignHorizontalSpaceAround(), em(c, 26)).OnClick(func() { p.alignSelectedNodes("distribute-x") })
				ui.Box(c).Width(1).Height(em(c, 16)).Background(look.hairline).Margin(0, em(c, 2))
				primaryIconButton(c, locales.NodeRunSelected(), "play").MinHeight(em(c, 26)).Height(em(c, 26)).Padding(0, em(c, 10)).Disabled(a.nodeActionBusy()).OnClick(func() {
					a.openRunReview(selIDs, locales.NodeRunSelected())
				})
				svgToolIcon(c, locales.NodeDuplicate(), lucide.Copy(), em(c, 26)).Tooltip(tooltipWithShortcut(locales.NodeDuplicate(), "Ctrl+D")).OnClick(func() { p.duplicateNodes(selIDs) })
				svgToolIcon(c, locales.StudioRemove(), lucide.Trash2(), em(c, 26)).Tooltip(tooltipWithShortcut(locales.StudioRemove(), "Del")).OnClick(func() { p.deleteNodes(selIDs) })
				svgToolIcon(c, locales.ActionClose(), lucide.X(), em(c, 26)).OnClick(func() { p.canvas.Select(-1) })
			})
		}

		// OpenTV-style unified floating bottom bar: Select/Pan | Auto-Layout | Minimap | Zoom | Fit | Run All
		floatingBar(c).Absolute().LeftPercent(50).TranslatePercent(-50, 0).Bottom(em(c, 14)).Children(func() {
			for _, tool := range []struct {
				tool         nodegraph.Tool
				label, glyph string
				key          string
			}{{nodegraph.Select, locales.StudioToolSelect(), "cursor", "V"}, {nodegraph.Pan, locales.StudioToolPan(), "hand", "H"}} {
				b := toolIcon(c.Key(tool.glyph), tool.label, tool.glyph).Size(em(c, 28), em(c, 28)).
					Tooltip(tooltipWithShortcut(tool.label, tool.key)).OnClick(func() { p.canvas.Tool = tool.tool })
				if p.canvas.Tool == tool.tool {
					b.Background(look.selected).TextColor(navigationInk(t))
				}
			}
			ui.Box(c).Width(1).Height(em(c, 16)).Background(look.hairline).Margin(0, em(c, 2))
			svgToolIcon(c, locales.NodeAutoLayout(), lucide.LayoutGrid(), em(c, 28)).
				Tooltip(tooltipWithShortcut(locales.NodeAutoLayout(), "Shift+L")).
				OnClick(p.autoLayoutGraph)
			mapBtn := svgToolIcon(c, locales.NodeMinimap(), lucide.Map(), em(c, 28)).OnClick(func() { p.nodeMinimap = !p.nodeMinimap })
			if p.nodeMinimap {
				mapBtn.Background(look.selected).TextColor(navigationInk(t))
			}
			ui.Box(c).Width(1).Height(em(c, 16)).Background(look.hairline).Margin(0, em(c, 2))
			toolIcon(c, locales.StudioZoomOut(), "zoom-out").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.StudioZoomOut(), "Ctrl+−")).OnClick(func() { p.canvas.ZoomBy(1 / 1.25) })
			ui.Text(c, fmt.Sprintf("%.0f%%", 100*p.canvas.Zoom())).Font(monoFont).FontFeatures("tnum").FontSize(em(c, captionSize)).TextColor(t.TextMuted).Width(em(c, 42)).TextAlign(ui.Center)
			toolIcon(c, locales.StudioZoomIn(), "zoom-in").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.StudioZoomIn(), "Ctrl+=")).OnClick(func() { p.canvas.ZoomBy(1.25) })
			toolIcon(c, locales.StudioFit(), "maximize").Size(em(c, 26), em(c, 26)).OnClick(func() { p.fitted = false })
			ui.Box(c).Width(1).Height(em(c, 16)).Background(look.hairline).Margin(0, em(c, 2))
			if a.nodeActionBusy() && a.nodeTaskCancel != nil {
				lobeButton(c, locales.ActionCancelTask()).MinHeight(em(c, 26)).Height(em(c, 26)).Padding(0, em(c, 10)).OnClick(func() { a.nodeTaskCancel() })
			} else {
				primaryIconButton(c, locales.NodeRunAll(), "play").MinHeight(em(c, 26)).Height(em(c, 26)).Padding(0, em(c, 10)).
					Disabled(len(p.graph.Targets) == 0).OnClick(func() { a.openRunReview(p.graph.Targets, locales.NodeRunAll()) })
			}
		})

		// Quick-connect floating menu (port click or blank drop)
		if p.quickConnect.open {
			a.quickConnectOverlay(c, look, w, h)
		}
		// Canvas / Node / Link context menu
		if p.canvasCtx.open {
			a.canvasContextOverlay(c, look, w, h)
		}
	}).Grow(1).MinHeight(0)

	rewired := canvas.Changed() || !slices.Equal(prev, g.Links)
	if rewired {
		// Mark downstream stale when wiring changes.
		p.applyCanvas(g, true)
		if p.selected != "" {
			p.markDownstreamStale([]string{p.selected}, locales.NodeStaleUpstreamChanged())
		}
	} else {
		p.applyCanvas(g, false)
	}
	a.runReviewDialog(c)
}

func (a *NativeApp) quickConnectOverlay(c *ui.Context, look studio, w, h float32) {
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
	headerW, _ := c.MeasureText(0, ui.Span{Text: header, Size: em(c, 11), Weight: 600})
	menuW := headerW + em(c, 52)
	for _, opt := range opts {
		lw, _ := c.MeasureText(0, ui.Span{Text: opt.Label, Size: em(c, captionSize)})
		menuW = max(menuW, lw+em(c, 64)+scrollbarLane(c))
	}
	menuW = clampF32(menuW, em(c, 160), min(em(c, 260), max(em(c, 160), w-em(c, 16))))
	menuH := min(em(c, 340), max(em(c, 120), h-em(c, 16)), em(c, float32(len(opts)*32+48)))
	left := clampF32(qc.screenX+10, em(c, 8), max(em(c, 8), w-menuW-em(c, 8)))
	top := clampF32(qc.screenY-16, em(c, 8), max(em(c, 8), h-menuH-em(c, 8)))
	t := c.Theme()
	menu := ui.Column(c.Key(fmt.Sprintf("qc-menu-%d", qc.seq))).Absolute().Left(left).Top(top).Width(menuW).MaxHeight(min(em(c, 340), max(em(c, 120), h-em(c, 16)))).
		Radius(em(c, 10)).Background(look.panel).Border(1, t.Border).Padding(em(c, 6)).Gap(em(c, 4)).
		Role(ui.RoleMenu).Label(locales.NodeQuickConnectTitle()).OnClick(func() {})
	menu.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Padding(em(c, 2), em(c, 8)).Children(func() {
			ui.Text(c, header).FontSize(em(c, 11)).FontWeight(600).TextColor(t.TextMuted).Grow(1).SingleLine()
			svgToolIcon(c, locales.ActionClose(), lucide.X(), em(c, 20)).OnClick(func() { p.quickConnect.open = false })
		})
		ui.Scroll(c).MaxHeight(em(c, 280)).Children(func() {
			ui.Column(c).Gap(em(c, 2)).PaddingRight(scrollbarLane(c)).Children(func() {
				for _, opt := range opts {
					o := opt
					glyph, tint := kindGlyph(o.Kind, look)
					btn := ui.ButtonBase(c.Key("qc-"+o.Kind)).FillWidth().Row().Gap(em(c, 8)).Padding(em(c, 5), em(c, 8)).Radius(em(c, 6)).
						AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).Role(ui.RoleMenuItem).Label(o.Label)
					if btn.Hovered() {
						btn.Background(t.SurfaceHover)
					}
					btn.OnClick(func() {
						p.quickSpawnNode(qc.nodeID, qc.output, qc.portIndex, o, qc.graphX, qc.graphY, a.speechModels.preferred)
						p.quickConnect.open = false
					})
					btn.Children(func() {
						ui.Box(c).Size(em(c, 20), em(c, 20)).Radius(em(c, 5)).Center().Background(tint.Alpha(0.22)).Shrink(0).Children(func() {
							icon(c, glyph).Size(em(c, 12), em(c, 12)).TextColor(kindInk(tint, t))
						})
						ui.Text(c, o.Label).FontSize(em(c, captionSize)).SingleLine().Grow(1).MinWidth(0)
					})
				}
			})
		})
	})
	if menu.PressedOutside() || menu.OverlayShortcut(0, ui.KeyEscape) {
		p.quickConnect.open = false
	}
}

func (a *NativeApp) canvasContextOverlay(c *ui.Context, look studio, w, h float32) {
	p := &a.production
	ctx := p.canvasCtx
	t := c.Theme()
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

	titleW, _ := c.MeasureText(0, ui.Span{Text: title, Size: em(c, 11), Weight: 600})
	menuW := titleW + em(c, 52)
	estH := em(c, 42)
	for _, entry := range entries {
		if entry.divider {
			estH += em(c, 9)
			continue
		}
		lw, _ := c.MeasureText(0, ui.Span{Text: entry.label, Size: em(c, captionSize)})
		menuW = max(menuW, lw+em(c, 54))
		estH += em(c, 30)
	}
	maxMenuH := max(em(c, 120), h-em(c, 16))
	scrollable := estH > maxMenuH
	if scrollable {
		menuW += scrollbarLane(c)
	}
	menuW = clampF32(menuW, em(c, 152), min(em(c, 260), max(em(c, 152), w-em(c, 16))))
	menuH := min(estH, maxMenuH)
	left := clampF32(ctx.screenX, em(c, 8), max(em(c, 8), w-menuW-em(c, 8)))
	top := clampF32(ctx.screenY, em(c, 8), max(em(c, 8), h-menuH-em(c, 8)))

	renderItems := func() {
		for idx, entry := range entries {
			if entry.divider {
				ui.Divider(c.Key(fmt.Sprintf("div-%d", idx))).Background(look.hairline)
				continue
			}
			e := entry
			btn := ui.ButtonBase(c.Key(e.key)).FillWidth().Row().Gap(em(c, 8)).Padding(em(c, 6), em(c, 8)).Radius(em(c, 6)).
				AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).Role(ui.RoleMenuItem).Label(e.label).Disabled(e.disabled)
			if btn.Hovered() && !e.disabled {
				btn.Background(t.SurfaceHover)
			}
			btn.OnClick(func() {
				p.canvasCtx.open = false
				e.click()
			})
			btn.Children(func() {
				ink := t.TextMuted
				if e.danger {
					ink = t.Danger
				}
				ui.Icon(c, e.svg).Size(em(c, 13), em(c, 13)).TextColor(ink).Shrink(0)
				txtInk := t.Text
				if e.danger {
					txtInk = t.Danger
				} else if e.disabled {
					txtInk = t.TextMuted
				}
				ui.Text(c, e.label).FontSize(em(c, captionSize)).TextColor(txtInk).SingleLine().Grow(1).MinWidth(0)
			})
		}
	}

	menu := ui.Column(c.Key(fmt.Sprintf("ctx-menu-%d", ctx.seq))).Absolute().Left(left).Top(top).Width(menuW).MaxHeight(maxMenuH).
		Radius(em(c, 10)).Background(look.panel).Border(1, t.Border).Padding(em(c, 6)).Gap(em(c, 2)).
		Role(ui.RoleMenu).Label(locales.NodeContextMenu()).OnClick(func() {})
	menu.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Padding(em(c, 2), em(c, 8)).Shrink(0).Children(func() {
			ui.Text(c, title).FontSize(em(c, 11)).FontWeight(600).TextColor(t.TextMuted).Grow(1).SingleLine()
			svgToolIcon(c, locales.ActionClose(), lucide.X(), em(c, 20)).OnClick(func() { p.canvasCtx.open = false })
		})
		if scrollable {
			ui.Scroll(c).MaxHeight(max(em(c, 80), maxMenuH-em(c, 38))).Children(func() {
				ui.Column(c).Gap(em(c, 2)).PaddingRight(scrollbarLane(c)).Children(renderItems)
			})
		} else {
			renderItems()
		}
	})
	if menu.PressedOutside() || menu.OverlayShortcut(0, ui.KeyEscape) {
		p.canvasCtx.open = false
	}
}

// storyboardView mirrors OpenTV's Storyboard mode: linear shot cards & node
// outputs with inline prompt/dialogue editing, take switching, and one-click run.
func (a *NativeApp) storyboardView(c *ui.Context, look studio) {
	p := &a.production
	t := c.Theme()
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(em(c, 16), em(c, 18)+scrollbarLane(c), em(c, 24), em(c, 18)).Gap(em(c, 14)).Children(func() {
			if len(p.graph.Entities) > 0 {
				ui.Row(c).Wrap().Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
					muted(c, locales.NodeRailEntities()+":").FontSize(em(c, captionSize))
					for _, ent := range p.graph.Entities {
						metaPill(c, ent.Name+" · "+entityKindLabel(ent.Kind), pillViolet).Tooltip(ent.VisualPrompt)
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
				ui.Column(c.Key("sb-dir-"+n.ID)).Gap(em(c, 8)).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
						designHeading(c, kindLabel(n.Kind)+" · "+a.nodeSummary(*n), headingSize, 3).Grow(1).MinWidth(0)
						lobeButton(c, locales.NodeExpandShots()).MinHeight(em(c, 26)).Height(em(c, 26)).Disabled(a.nodeActionBusy()).OnClick(func() {
							p.expandDirectorShots(n.ID, a.speechModels.preferred)
						})
					})
					for si := range n.Shots {
						sh := &n.Shots[si]
						ui.Column(c.Key(fmt.Sprintf("shot-%s-%d", n.ID, si))).Padding(em(c, 12)).Gap(em(c, 8)).Radius(em(c, 8)).Background(look.well).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
								metaPill(c, fmt.Sprintf("#%02d", si+1), pillAccent)
								lobeTextInput(c, &sh.Title).Grow(1).MinWidth(0).Label(locales.NodeShotTitle())
								metaPill(c, fmt.Sprintf("%ds", max(1, sh.DurationSec)), pillNeutral)
							})
							designField(c, locales.NodeShotVisual(), func() ui.Element {
								return lobeTextArea(c, &sh.VisualPrompt).Height(em(c, 52)).Label(locales.NodeShotVisual())
							})
							designField(c, locales.NodeShotDialogue(), func() ui.Element {
								return lobeTextInput(c, &sh.Dialogue).Label(locales.NodeShotDialogue())
							})
						})
					}
				})
			}
			if !hasShots {
				muted(c, locales.NodeStoryboardEmptyHint()).FontSize(em(c, captionSize)).Wrap()
			}
			// Pipeline cards list
			for i := range p.graph.Nodes {
				n := &p.graph.Nodes[i]
				nodeID := n.ID
				glyph, tint := kindGlyph(n.Kind, look)
				ui.Row(c.Key("sb-node-"+nodeID)).Padding(em(c, 10), em(c, 12)).Gap(em(c, 10)).Radius(em(c, 8)).Background(look.well).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(em(c, 28), em(c, 28)).Radius(em(c, 7)).Center().Background(tint.Alpha(0.22)).Shrink(0).Children(func() {
						icon(c, glyph).Size(em(c, 15), em(c, 15)).TextColor(kindInk(tint, t))
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 2)).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(em(c, 6)).Children(func() {
							ui.Text(c, kindLabel(n.Kind)).FontWeight(600).SingleLine()
							if len(n.Takes) > 0 {
								metaPill(c, fmt.Sprintf("v%d", n.ActiveTake+1), pillSuccess)
							}
							if n.Stale {
								metaPill(c, locales.NodeStatusStale(), pillWarning)
							}
						})
						elidedText(c, a.nodeSummary(*n)).FontSize(em(c, captionSize)).TextColor(t.TextMuted).MinWidth(0)
					})
					lobeQuietButton(c, locales.NodeLocate()).MinHeight(em(c, 26)).Height(em(c, 26)).OnClick(func() {
						p.nodeViewMode = 0
						p.selectNode(nodeID)
					})
					if n.Kind != "media" && n.Kind != "subtitles" {
						iconButton(c, locales.NodeRunSingle(), "play").MinHeight(em(c, 26)).Height(em(c, 26)).Disabled(a.nodeActionBusy()).OnClick(func() {
							a.openRunReview([]string{nodeID}, locales.NodeRunSingle())
						})
					}
				})
			}
		})
	})
}

// runReviewDialog mirrors OpenTV's RunReviewDialog: preflight every node in
// topological order before starting execution, showing Run / Reuse / Blocked.
func (a *NativeApp) runReviewDialog(c *ui.Context) {
	r := &a.production.runReview
	if !r.open {
		return
	}
	look := studioColors(c)
	t := c.Theme()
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
	fixedDialog(c, &r.open, locales.NodeRunReviewTitle(), 560, 0, func() {
		muted(c, locales.NodeRunReviewDesc()).FontSize(em(c, captionSize)).Wrap()
		ui.Scroll(c).MaxHeight(em(c, 280)).Children(func() {
			ui.Column(c).Gap(em(c, 6)).PaddingRight(scrollbarLane(c)).Children(func() {
				for _, row := range r.rows {
					ui.Row(c.Key("rr-"+row.NodeID)).Padding(em(c, 8), em(c, 10)).Gap(em(c, 8)).Radius(em(c, 8)).Background(look.well).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 2)).Children(func() {
							elidedText(c, row.Label).FontWeight(500).MinWidth(0)
							if row.Reason != "" {
								ui.Text(c, row.Reason).FontSize(em(c, captionSize)).TextColor(t.Danger).Wrap()
							}
						})
						switch row.State {
						case "blocked":
							metaPill(c, locales.NodeRunStateBlocked(), pillDanger)
						case "reuse":
							metaPill(c, locales.NodeRunStateReuse(), pillSuccess)
						default:
							metaPill(c, locales.NodeRunStateRun(), pillAccent)
						}
					})
				}
			})
		})
		if r.needsPaid {
			inlineSwitch(c, &a.production.paid, locales.StudioPaid())
		}
	}, func() {
		lobeButton(c, locales.ActionCancel()).OnClick(func() { r.open = false })
		disabled := blockedCount > 0 || (r.needsPaid && !a.production.paid)
		label := locales.NodeRunReviewStart(max(1, runCount))
		if blockedCount > 0 {
			label = locales.NodeRunReviewBlocked(blockedCount)
		}
		stylePrimaryDisabled(c, lobePrimaryButton(c, label), disabled).OnClick(func() {
			targets := slices.Clone(r.targets)
			paid := a.production.paid
			a.production.paid = false
			r.open = false
			a.executeProductionTargets(targets, true, paid)
		})
	})
}
