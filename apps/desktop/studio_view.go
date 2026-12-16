package main

import (
	"context"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/nodegraph"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

func (p *productionState) node(id string) *flowNode {
	for i := range p.graph.Nodes {
		if p.graph.Nodes[i].ID == id {
			return &p.graph.Nodes[i]
		}
	}
	return nil
}

// Rendering and serialization run off the UI thread, while the canvas can
// still be panned, rewired and edited.
func (p *productionState) snapshotGraph() workflowInput {
	g := p.graph
	g.Targets = slices.Clone(g.Targets)
	g.Nodes = slices.Clone(g.Nodes)
	for i := range g.Nodes {
		n := &g.Nodes[i]
		n.Spans = slices.Clone(n.Spans)
		n.Clips = cloneSequenceClips(n.Clips)
		n.Inputs = slices.Clone(n.Inputs)
		n.Gains = slices.Clone(n.Gains)
		n.Voices = maps.Clone(n.Voices)
		n.Tuning = maps.Clone(n.Tuning)
		n.Roles = maps.Clone(n.Roles)
		n.Speakers = maps.Clone(n.Speakers)
		n.Titles = slices.Clone(n.Titles)
		n.Adjust = cloneAdjust(n.Adjust)
		n.Markers = slices.Clone(n.Markers)
		n.Tracks = slices.Clone(n.Tracks)
	}
	return g
}

func studioHeading(c *ui.Context, title, image string) {
	ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
		icon(c, image).TextColor(c.Theme().TextMuted)
		ui.Text(c, title).FontWeight(600).SingleLine()
	})
}

func studioPane(c *ui.Context, look studio, body func()) ui.Element {
	return ui.Column(c).Fill().Background(look.panel).MinWidth(0).MinHeight(0).Clip().Children(body)
}

func studioScroll(c *ui.Context, body func()) {
	pad, gap := em(c, 16), em(c, 12)
	if _, h := c.Size(); h < em(c, 760) {
		pad, gap = em(c, 12), em(c, 8)
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(pad, max(pad, em(c, 16)), pad, pad).Gap(gap).Children(body)
	})
}

func (a *NativeApp) productionAction(c *ui.Context) {
	p := &a.production
	ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Shrink(0).Children(func() {
		if a.studioPage >= 3 {
			var check ui.Element
			if w, _ := a.workspaceSize(c); w < em(c, 1500) {
				check = toolIcon(c, locales.StudioCheck(), "list-checks").Size(em(c, 26), em(c, 26))
			} else {
				check = iconButton(c, locales.StudioCheck(), "list-checks").MinHeight(em(c, 26)).Height(em(c, 26)).Padding(0, em(c, 10))
			}
			check.Disabled(a.busy).OnClick(func() { a.executeProduction(false) })
		}
		run, glyph := locales.StudioRun(), "play"
		action := func() { a.executeProduction(true) }
		switch a.studioPage {
		case 1:
			run, glyph = locales.StudioGenerate(), "clapperboard"
			action = a.openEditExport
		case 2:
			run, glyph = kindLabel(p.node(p.voiceNode).Kind), "audio-lines"
		case 4:
			run, glyph = locales.StudioExportTargets(), "file-down"
			action = a.openDeliverExport
		}
		disabled := a.busy
		if (a.studioPage == 1 || a.studioPage == 4) && a.composeRunning && a.composeInBackground && !a.compressRunning && !a.audioExtractRunning {
			run, disabled, action = locales.ComposeShowProgress(), false, a.showComposeProgress
		}
		stylePrimaryDisabled(c, primaryPillButton(c, run, glyph), disabled).OnClick(action)
	})
}

func (a *NativeApp) productionView(c *ui.Context, look studio) {
	a.syncProgramPlayhead()
	p := &a.production
	w, h := a.workspaceSize(c)
	outer := float32(0)
	gap := float32(panelGap)
	page := a.studioPage
	prefs := &a.settings.StudioPanes[page-1]
	side := max(em(c, 256), min(em(c, 352), w*.22))
	leftDefault := [...]float32{0, min(w*.24, em(c, 392)), max(em(c, 420), min(w*.42, em(c, 640))), min(w*.17, em(c, 232)), max(side, min(w*.26, em(c, 400)))}[page]
	leftMin := em(c, [...]float32{0, 268, 320, 180, 260}[page])
	middleMin, rightMin := em(c, 320), em(c, 256)
	hideLibrary := page == 3 && w < em(c, 1200)
	if hideLibrary {
		leftMin, leftDefault, middleMin = -gap, -gap, em(c, 448)
	}
	inner := w - 2*outer - 2*gap
	height := h - em(c, toolbarSize+statusBarSize) - 2*panelGap - 2*outer
	// Only write on a divider gesture. Temporary viewport limits never
	// replace the preferred sizes, and the two sidebars stay independent.
	size := func(saved, fallback, room, floor, ceiling float32) float32 {
		if saved > 0 {
			fallback = saved * room
		}
		return min(max(floor, fallback), max(floor, ceiling))
	}
	left := size(prefs.Left, leftDefault, w, leftMin, inner-middleMin-rightMin)
	if page == 2 {
		// The dubbing page has two columns: the monitor with the voice
		// settings under it, and the script, typed into, on the right.
		left = size(prefs.Left, leftDefault, w, leftMin, inner-em(c, 360))
	}
	if hideLibrary {
		left = -gap
	}
	right := size(prefs.Right, side, w, rightMin, inner-left-middleMin)
	save := func(dst *float32, value, room, reset float32) {
		*dst = value / max(1, room)
		if value == reset {
			*dst = 0
		}
		a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
	}
	bottomMin, bottomDefault := em(c, 224), em(c, 336)
	if h < em(c, 760) {
		bottomDefault = em(c, 260)
	}
	if page == 2 {
		bottomMin, bottomDefault = em(c, 104), em(c, 140)
		if h < em(c, 760) {
			bottomDefault = em(c, 112)
		}
		if a.settings.WaveExpanded {
			a.prepareWave()
		} else if p.waveCancel != nil {
			p.waveCancel()
			p.waveCancel, p.wavePath = nil, ""
		}
	}
	bottom := size(prefs.Bottom, bottomDefault, height, bottomMin, height-gap-em(c, 208))
	leftPane := func() {
		if page == 2 {
			monitorDefault := min(left*9/16+em(c, headerSize+96), height*.58)
			if p.voiceMonitor <= 0 {
				p.voiceMonitor = monitorDefault
			}
			studioSplit(c, true, false, &p.voiceMonitor, gap, monitorDefault, ui.SplitLimits{FirstMin: em(c, 200), SecondMin: em(c, 180)}, func() { a.monitor(c, look, left) }, func() {
				studioPane(c, look, func() { inspectorScroll(c, func() { a.voiceInspector(c) }) })
			}, nil)
			return
		}
		studioPane(c, look, func() {
			switch page {
			case 1:
				a.editLibrary(c, look, left)
			case 3:
				a.nodeLibrary(c)
			case 4:
				a.deliveryTargets(c, look)
			}
		})
	}
	center := func() {
		width := inner - left - right
		if page == 2 {
			width = inner - left
		}
		switch page {
		case 2:
			studioPane(c, look, func() { a.dialogueView(c, look) })
		case 3:
			studioPane(c, look, func() { a.graphView(c, width, height-em(c, headerSize)) })
		default:
			a.monitor(c, look, width)
		}
	}
	inspector := func() {
		studioPane(c, look, func() {
			switch a.studioPage {
			case 1:
				ui.Row(c).Height(em(c, headerSize)).Shrink(0).PaddingX(em(c, 14)).AlignItems(ui.Center).Gap(em(c, 8)).InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
					if i, ok := p.edit.Chosen(); ok && i < len(p.clips) {
						cl := p.clips[i]
						vCount, aCount := p.trackCounts()
						elidedText(c, cl.Name).FontWeight(600).Grow(1).MinWidth(0).Tooltip(cl.Name)
						metaPill(c, trackLabelDynamic(cl.Track, vCount, aCount), pillAccent)
					} else if mk, ok := p.edit.ChosenMarker(); ok {
						if seq := p.node(p.sequence); seq != nil && mk < len(seq.Markers) {
							label := seq.Markers[mk].Label
							if label == "" {
								label = locales.StudioMarker()
							}
							elidedText(c, label).FontWeight(600).Grow(1).MinWidth(0).Tooltip(label)
							metaPill(c, locales.StudioMarker(), pillViolet)
						}
					} else {
						// The format is in the title bar; the header names the project.
						name := a.projectName()
						elidedText(c, name).FontWeight(600).Grow(1).MinWidth(0).Tooltip(name)
					}
				})
				a.clipInspectorTabs(c)
				inspectorScroll(c.Key(p.inspectorTab), func() { a.clipInspector(c) })
			case 2:
				inspectorScroll(c, func() { a.voiceInspector(c) })
			case 3:
				opts := make([]option, 0, len(p.graph.Nodes))
				for _, n := range p.graph.Nodes {
					opts = append(opts, option{n.ID, kindLabel(n.Kind) + " · " + a.nodeSummary(n)})
				}
				selectedNode := p.node(p.selected)
				ui.Row(c).Height(em(c, headerSize)).Shrink(0).PaddingX(em(c, 14)).AlignItems(ui.Center).Gap(em(c, 8)).InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
					if selectedNode != nil {
						ui.Text(c, kindLabel(selectedNode.Kind)).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
						lobeQuietButton(c, locales.StudioRemove()).MinHeight(em(c, 26)).Height(em(c, 26)).Padding(0, em(c, 8)).
							Disabled(a.busy || len(opts) < 2 || slices.ContainsFunc(p.graph.Nodes, func(other flowNode) bool { return slices.Contains(other.Inputs, selectedNode.ID) })).
							OnClick(func() {
								id := selectedNode.ID
								p.graph.Nodes = slices.DeleteFunc(p.graph.Nodes, func(x flowNode) bool { return x.ID == id })
								p.selectNode(p.graph.Nodes[0].ID)
								p.graph.Targets = []string{p.selected}
							})
					} else {
						studioHeading(c, locales.StudioNodes(), "route")
					}
				})
				inspectorScroll(c.Key(p.selected), func() {
					if selectedNode != nil {
						inspectorBlock(c, "", nil, func() { a.nodeInspector(c, selectedNode, opts) })
					}
					inspectorBlock(c, locales.StudioOutput(), nil, func() { a.outputControls(c, opts) })
				})
			case 4:
				ui.Row(c).Height(em(c, headerSize)).Shrink(0).PaddingX(em(c, 14)).AlignItems(ui.Center).InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
					studioHeading(c, locales.StudioOutput(), "file-down")
				})
				inspectorScroll(c, func() { a.deliveryInspector(c) })
			}
		})
	}
	main := func() {
		if page == 2 {
			center()
			return
		}
		studioSplit(c, false, true, &right, gap, side, ui.SplitLimits{FirstMin: middleMin, SecondMin: rightMin}, center, inspector, func() {
			save(&prefs.Right, right, w, side)
		})
	}
	top := func() {
		if hideLibrary {
			main()
			return
		}
		secondMin := middleMin + right + gap
		if page == 2 {
			secondMin = em(c, 360)
		}
		studioSplit(c, false, false, &left, gap, leftDefault, ui.SplitLimits{FirstMin: leftMin, SecondMin: secondMin}, leftPane, main, func() {
			save(&prefs.Left, left, w, leftDefault)
		})
	}
	ui.Column(c.Key(page)).Grow(1).MinHeight(0).Padding(outer).Children(func() {
		if page == 2 && !a.settings.WaveExpanded {
			ui.Column(c).Grow(1).MinHeight(0).Children(top)
			ui.Box(c).Height(gap).Shrink(0)
			ui.Column(c).Height(em(c, headerSize)).Shrink(0).Children(func() { a.voiceStrip(c, look) })
			return
		}
		if page != 1 && page != 2 {
			top()
			return
		}
		studioSplit(c, true, true, &bottom, gap, bottomDefault, ui.SplitLimits{FirstMin: em(c, 208), SecondMin: bottomMin}, top, func() {
			if page == 1 {
				a.sequenceView(c, look, w, h, bottom)
			} else {
				a.voiceStrip(c, look)
			}
		}, func() { save(&prefs.Bottom, bottom, height, bottomDefault) })
	})
}

func (p *productionState) closeMonitor() {
	if p.waveCancel != nil {
		p.waveCancel()
		p.waveCancel = nil
		p.wavePath = ""
	}
	if p.audition != nil {
		p.audition.Close()
		p.audition = nil
	}
	if p.monitorPlayer != nil {
		p.monitorPlayer.Close()
	}
	p.monitorPlayer = nil
	p.monitorID, p.monitorPath = "", ""
}

// In a multi-output delivery the last selected result is the user's
// most recent choice, not necessarily the first intermediate timeline.
func (a *NativeApp) previewTargets(ids []string) {
	p := &a.production
	for _, id := range slices.Backward(ids) {
		if info, ok := p.resultInfo[id]; ok && p.files[id] != "" {
			a.showSource(id, p.files[id], info)
			return
		}
	}
}

func singleRole(line subtitle.Cue) string {
	if s := line.Speaker; s != nil && s.Status == "single" && len(s.IDs) == 1 && !s.Review {
		return s.IDs[0]
	}
	return ""
}

func (a *NativeApp) prepareDialogue() {
	p := &a.production
	a.ensureVoice()
	if p.linesNode == p.voiceNode {
		return
	}
	p.linesNode = p.voiceNode
	p.lines = nil
	n := p.node(p.voiceNode)
	if n.Kind != "dub" || len(n.Inputs) == 0 {
		return
	}
	src := p.node(n.Inputs[0])
	if src == nil || src.Kind != "subtitles" || src.Path != "" {
		return
	}
	lines := a.activeDocument().Cues
	if len(n.Inputs) == 2 {
		seq := p.node(n.Inputs[1])
		if seq == nil || seq.Kind != "sequence" {
			return
		}
		p.lines = projectedLines(lines, sequenceSpans(seq.Clips))
	} else {
		p.lines = slices.Clone(lines)
		for i := range p.lines {
			p.lines[i].Position = i + 1
		}
	}
	p.line = max(0, min(p.line, len(p.lines)-1))
}

func (a *NativeApp) showStudioMedia(id, path string, info media.Info) {
	p := &a.production
	p.closeMonitor()
	if path == a.mediaPath {
		return
	}
	a.pausePlayback()
	player, err := openNativePlayer(path, a.ffmpeg, info)
	if err != nil {
		a.showError("monitor", locales.ErrPlayer(err.Error()))
		return
	}
	a.clearError("monitor")
	player.SetVolume(a.audibleVolume()/100, a.settings.Muted)
	p.monitorPlayer, p.monitorID, p.monitorPath = player, id, path
}

func (p *productionState) toggleMonitor() {
	m := p.monitorPlayer
	if m.Playing() {
		m.Pause()
		return
	}
	if m.Position() >= m.Duration() {
		m.Seek(0)
	}
	m.Play()
}

func (a *NativeApp) outputControls(c *ui.Context, opts []option) {
	p := &a.production
	if len(opts) > 0 {
		designField(c, locales.StudioTarget(), func() ui.Element {
			target := p.graph.Targets[0]
			return idSelect(c, &target, opts).Label(locales.StudioTarget()).Disabled(a.busy).OnChange(func() {
				p.graph.Targets = []string{target}
			})
		})
	}
	a.outputFolder(c)
	if slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool { return n.Kind == "translate" }) {
		preferenceSwitch(c, &p.paid, locales.StudioPaid()).Disabled(a.busy)
	}
}

// stepBadge numbers a step of a workspace's flow, so the order of the work
// reads from the screen: choose, place, check, export.
func stepBadge(c *ui.Context, n int) ui.Element {
	look := studioColors(c)
	return ui.Box(c).Size(em(c, 20), em(c, 20)).Radius(em(c, 10)).Center().Background(look.selected).Shrink(0).Children(func() {
		ui.Text(c, strconv.Itoa(n)).Font(monoFont).FontSize(em(c, 11)).FontWeight(700).TextColor(navigationInk(c.Theme()))
	})
}

// stepHeading is a panel heading led by its step number.
func stepHeading(c *ui.Context, n int, title string) {
	ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).MinWidth(0).Children(func() {
		stepBadge(c, n)
		designHeading(c, title, headingSize, 3).SingleLine().MinWidth(0)
	})
}

// deliveryTargets is the first step of a delivery: which outputs to make.
// Each is a row with its switch, what it is made from and whether it has
// been rendered; a click on a rendered one shows it in the monitor.
func (a *NativeApp) deliveryTargets(c *ui.Context, look studio) {
	p := &a.production
	t := c.Theme()
	var outputs []flowNode
	for _, n := range p.graph.Nodes {
		if n.Kind != "media" && n.Kind != "subtitles" {
			outputs = append(outputs, n)
		}
	}
	chosen := 0
	for _, n := range outputs {
		if slices.Contains(p.graph.Targets, n.ID) {
			chosen++
		}
	}
	ui.Row(c).Height(em(c, headerSize)).Shrink(0).PaddingX(em(c, 14)).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
		stepHeading(c, 1, locales.StudioProducts())
		ui.Box(c).Grow(1)
		metaPill(c, fmt.Sprintf("%d / %d", chosen, len(outputs)), pillAccent)
	})
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(em(c, 4), scrollbarLane(c), em(c, 8), em(c, 8)).Gap(em(c, 4)).Children(func() {
			for _, n := range outputs {
				checked := slices.Contains(p.graph.Targets, n.ID)
				path := p.files[n.ID]
				info, rendered := p.resultInfo[n.ID]
				rendered = rendered && path != ""
				row := ui.Row(c.Key(n.ID)).Gap(em(c, 12)).Padding(em(c, 10), em(c, 12)).Radius(em(c, 8)).AlignItems(ui.Center).MinWidth(0)
				if checked {
					row.Background(look.rowSelected)
				} else if row.Hovered() {
					row.Background(t.SurfaceHover)
				}
				if rendered {
					row.Cursor(ui.CursorPointer).OnClick(func() { a.showSource(n.ID, path, info) })
				}
				row.Children(func() {
					glyph, tint := kindGlyph(n.Kind, look)
					ui.Box(c).Size(em(c, 30), em(c, 30)).Radius(em(c, 8)).Center().Background(tint.Alpha(0.18)).Shrink(0).Children(func() {
						icon(c, glyph).Size(em(c, 16), em(c, 16)).TextColor(kindInk(tint, t))
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 2)).Children(func() {
						ui.Text(c, kindLabel(n.Kind)).FontWeight(600).SingleLine().MinWidth(0)
						elidedText(c, a.nodeSummary(n)).FontSize(em(c, captionSize)).TextColor(t.TextMuted).MinWidth(0)
					})
					if rendered {
						metaPill(c, locales.StudioRendered(), pillSuccess).Tooltip(path)
					}
					soleTarget := checked && chosen == 1
					if ui.Switch(c, &checked).Label(kindLabel(n.Kind)).Disabled(a.busy || soleTarget).Shrink(0).Changed() {
						p.graph.Targets = slices.DeleteFunc(p.graph.Targets, func(id string) bool {
							source := p.node(id)
							return id == n.ID || source == nil || source.Kind == "media" || source.Kind == "subtitles"
						})
						if checked {
							p.graph.Targets = append(p.graph.Targets, n.ID)
						}
					}
				})
			}
		})
	})
}

// deliveryInspector is the rest of the flow, in order: where the files go,
// what will run for them, and what has been made.
func (a *NativeApp) deliveryInspector(c *ui.Context) {
	p := &a.production
	inspectorStep(c, 2, locales.StudioDestination(), func() {
		a.outputFolder(c)
		if slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool { return n.Kind == "translate" }) {
			preferenceSwitch(c, &p.paid, locales.StudioPaid()).Disabled(a.busy)
		}
	})
	inspectorStep(c, 3, locales.StudioPlan(), func() { a.planView(c) })
	inspectorStep(c, 4, locales.StudioStepExport(), func() {
		if a.composeRunning && a.composeInBackground && !a.compressRunning && !a.audioExtractRunning {
			primaryIconButton(c, locales.ComposeShowProgress(), "file-down").FillWidth().MinHeight(em(c, 36)).OnClick(a.showComposeProgress)
			return
		}
		stylePrimaryDisabled(c, primaryIconButton(c, locales.StudioExportTargets(), "file-down").FillWidth().MinHeight(em(c, 36)), a.busy).OnClick(a.openDeliverExport)
	})
	if len(p.files) > 0 {
		inspectorBlock(c, locales.StudioResults(), nil, func() {
			for _, n := range p.graph.Nodes {
				if path := p.files[n.ID]; path != "" && n.Kind != "media" && n.Kind != "subtitles" {
					if info, ok := p.resultInfo[n.ID]; ok {
						iconButton(c, filepath.Base(path), "play").Justify(ui.Start).Tooltip(path).OnClick(func() { a.showSource(n.ID, path, info) })
					} else {
						elidedText(c, filepath.Base(path)).Tooltip(path)
					}
				}
			}
		})
	}
}

// inspectorStep is an inspectorBlock headed by its step number.
func inspectorStep(c *ui.Context, n int, title string, body func()) {
	look := studioColors(c)
	ui.Column(c).MinWidth(0).Role(ui.RoleGroup).Label(title).Padding(em(c, 18), em(c, panelPad)).Gap(em(c, 12)).
		InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
		stepHeading(c, n, title)
		body()
	})
}

// planView lists what runs, in order, as a vertical stepper: a dot per
// step on one line, the step's kind, then what it works on.
func (a *NativeApp) planView(c *ui.Context) {
	p := &a.production
	t := c.Theme()
	look := studioColors(c)
	// Display structural dependencies even before a subtitle snapshot exists.
	seen := map[string]bool{}
	var order []string
	missing := false
	var visit func(string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		n := p.node(id)
		if n == nil {
			missing = true
			return
		}
		for _, input := range n.Inputs {
			visit(input)
		}
		order = append(order, id)
	}
	for _, target := range p.graph.Targets {
		visit(target)
	}
	if missing {
		ui.Text(c, locales.StudioConnect()).TextColor(t.Danger)
	}
	ui.Column(c).Gap(0).Children(func() {
		for k, id := range order {
			n := p.node(id)
			last := k == len(order)-1
			ui.Row(c.Key(id)).Gap(em(c, 10)).AlignItems(ui.Stretch).MinWidth(0).Children(func() {
				ui.Column(c).Width(em(c, 12)).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Box(c).Height(em(c, 11))
					dot := ui.Box(c).Size(em(c, 10), em(c, 10)).Radius(em(c, 5)).Shrink(0)
					if slices.Contains(p.graph.Targets, id) {
						dot.Background(t.Accent)
					} else {
						dot.Border(1.5, t.TextMuted)
					}
					if !last {
						ui.Box(c).Width(1).Grow(1).Background(look.hairline)
					}
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 2)).PaddingBottom(em(c, 10)).Children(func() {
					lobeQuietButton(c, kindLabel(n.Kind)).Justify(ui.Start).MinHeight(em(c, 30)).Padding(0, em(c, 6)).Margin(0, em(c, -6)).
						OnClick(func() { p.closeMonitor(); p.selectNode(id); a.studioPage = 3 })
					elidedText(c, a.nodeSummary(*n)).FontSize(em(c, captionSize)).TextColor(t.TextMuted).MinWidth(0)
				})
			})
		}
	})
}

func (a *NativeApp) ensureVoice() {
	p := &a.production
	if p.node(p.voiceNode) != nil {
		return
	}
	for _, n := range p.graph.Nodes {
		if n.Kind == "dub" || n.Kind == "speak" {
			p.voiceNode = n.ID
			return
		}
	}
	// Opening a desk is not a request to replace an imported graph's outputs.
	targets, selected := p.graph.Targets, p.selected
	a.addStudioNode("speak")
	p.voiceNode = p.selected
	p.graph.Targets = targets
	p.selectNode(selected)
}

// dialogueView is the voice desk's work area, laid out in the order of the
// work: choose the script first, then go down its lines, each edited where
// it is read, with its own voice and audition beside its text.
func (a *NativeApp) dialogueView(c *ui.Context, look studio) {
	p := &a.production
	n := p.node(p.voiceNode)
	t := c.Theme()
	lines := p.lines
	var choices []option
	for _, other := range p.graph.Nodes {
		if other.Kind == "dub" || other.Kind == "speak" {
			choices = append(choices, option{other.ID, kindLabel(other.Kind) + " · " + a.nodeSummary(other)})
		}
	}
	ui.Row(c).Height(em(c, headerSize)).Shrink(0).PaddingX(em(c, 14)).AlignItems(ui.Center).Gap(em(c, 10)).Children(func() {
		studioHeading(c, locales.StudioScript(), "scroll-text")
		if n.Kind == "dub" {
			metaPill(c, strconv.Itoa(len(lines)), pillNeutral).Label(locales.StudioLines())
		}
		ui.Box(c).Grow(1)
		if idSelect(c, &p.voiceNode, choices).Label(locales.StudioScript()).Width(em(c, 260)).Disabled(a.busy).Changed() {
			p.closeMonitor()
		}
	})
	if n.Kind == "speak" {
		ui.Column(c).Grow(1).MinHeight(0).Padding(em(c, 4), em(c, 14), em(c, 14), em(c, 14)).Gap(em(c, 12)).Children(func() {
			lobeTextArea(c, &n.Text).Grow(1).Padding(em(c, 12), em(c, 14)).Radius(em(c, 8)).FontSize(em(c, editSize)).LineHeight(1.5).
				Background(look.well).Label(locales.StudioText()).Placeholder(locales.StudioText()).Disabled(a.busy)
			ui.Row(c).Justify(ui.End).Children(func() {
				iconButton(c, locales.StudioVoicePreview(), "play").Disabled(a.busy || strings.TrimSpace(n.Text) == "").OnClick(func() { a.previewVoice(*n, n.Text, n.Voice, n.voiceDefaults(), 0) })
			})
		})
		return
	}
	if len(lines) == 0 {
		ui.Column(c).Grow(1).Center().Gap(em(c, 8)).Padding(em(c, 16)).Children(func() {
			icon(c, "scroll-text").Size(em(c, 24), em(c, 24)).TextColor(t.TextMuted)
			muted(c, locales.StudioNoLines()).TextAlign(ui.Center)
		})
		return
	}
	cues := a.activeDocument().Cues
	// The line being edited is the workbench's selected cue: one draft, one
	// commit path and one undo history for both workspaces.
	cueOf := func(line subtitle.Cue) int {
		if i := line.Position - 1; i >= 0 && i < len(cues) {
			return i
		}
		return -1
	}
	if k := cueOf(lines[p.line]); k >= 0 && k != a.selected && a.commitEdit(true) {
		a.selected = k
		a.loadDraft()
	}
	textOf := func(line subtitle.Cue) string {
		if k := cueOf(line); k == a.selected && k >= 0 {
			return a.draft
		} else if k >= 0 {
			return cueDisplayText(cues[k], a.editorTextTrack())
		}
		return line.Text
	}
	ui.Column(c).Grow(1).MinHeight(0).Padding(em(c, 4), 0, em(c, 8), em(c, 8)).Children(func() {
		ui.List(c, &p.dialogue, len(lines), func(i int) {
			line := lines[i]
			chosen := p.line == i
			key := strconv.Itoa(line.Position)
			role := singleRole(line)
			speaker := subtitle.SpeakerLabel(line, a.activeDocument().Speakers)
			row := ui.Column(c.Key(i)).Padding(em(c, 12), em(c, 14)).Gap(em(c, 8)).Radius(em(c, 8)).MarginBottom(em(c, 2))
			if chosen {
				row.Background(look.rowSelected).Role(ui.RoleGroup).Label(textOf(line))
			} else {
				row.Role(ui.RoleButton).Focusable().Label(textOf(line)).Cursor(ui.CursorPointer)
				if row.Hovered() {
					row.Background(t.SurfaceHover)
				}
				row.OnClick(func() {
					p.line = i
					if a.showsProgram() {
						a.seekProgram(time.Duration(line.StartMs) * time.Millisecond)
					} else if p.monitorPlayer != nil {
						p.monitorPlayer.Seek(time.Duration(line.StartMs) * time.Millisecond)
					} else if a.playbackAvailable() && cueOf(line) >= 0 {
						a.seekPlayback(float64(cues[cueOf(line)].StartMs) / 1000)
					}
				})
			}
			row.Children(func() {
				ui.Row(c).Wrap().Gap(em(c, 8)).AlignItems(ui.Center).MinHeight(em(c, 22)).Children(func() {
					ui.Text(c, fmt.Sprintf("%02d", i+1)).Font(monoFont).FontFeatures("tnum").FontSize(em(c, captionSize)).FontWeight(600).TextColor(t.TextMuted)
					rowFaint(c, timeline.Clock(time.Duration(line.StartMs)*time.Millisecond)+"  –  "+timeline.Clock(time.Duration(line.EndMs)*time.Millisecond), chosen).Font(monoFont).FontFeatures("tnum").FontSize(em(c, captionSize))
					if speaker != "" {
						metaPill(c, speaker, pillViolet)
					}
					if v := n.Voices[key]; v != "" {
						metaPill(c, a.voiceLabel(v), pillAccent).Tooltip(locales.StudioOverride())
					}
					ui.Box(c).Grow(1)
					if chosen {
						iconButton(c, locales.StudioAudition(), "play").MinHeight(em(c, 28)).Height(em(c, 28)).Padding(0, em(c, 10)).Disabled(a.busy).OnClick(func() {
							a.previewVoice(*n, textOf(line), n.voiceForRole(key, role), n.lineTuning(key), line.EndMs-line.StartMs)
						})
					}
				})
				if !chosen {
					ui.Text(c, textOf(line)).Wrap().LineHeight(1.5)
					return
				}
				k := cueOf(line)
				readonly := a.busy || k < 0 || cues[k].ReadOnly
				area := lobeTextArea(c.Key(line.Position), &a.draft).MinHeight(em(c, 64)).Padding(em(c, 10), em(c, 12)).Radius(em(c, 8)).
					FontSize(em(c, bodySize+2)).LineHeight(1.5).Background(look.panel).ReadOnly(readonly).Label(locales.A11yCueText())
				a.composing = area.Composing()
				a.editing = area.Focused()
				if area.Changed() {
					a.changed(c.Now())
				}
				ui.Row(c).Wrap().GapX(em(c, 16)).GapY(em(c, 8)).AlignItems(ui.Center).Children(func() {
					if role != "" {
						name := speaker
						if name == "" {
							name = role
						}
						ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Grow(1).Basis(em(c, 220)).MinWidth(0).Children(func() {
							muted(c, locales.StudioRoleVoice()).FontSize(em(c, captionSize)).Shrink(0)
							voice := n.Roles[role]
							if a.voiceField(c.Key("role"+role), n.Model, &voice, name).Grow(1).MinWidth(0).Changed() {
								if n.Roles == nil {
									n.Roles = map[string]string{}
								}
								if voice == "" {
									delete(n.Roles, role)
								} else {
									n.Roles[role] = voice
								}
							}
						})
					}
					ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Grow(1).Basis(em(c, 220)).MinWidth(0).Children(func() {
						muted(c, locales.StudioOverride()).FontSize(em(c, captionSize)).Shrink(0)
						voice := n.Voices[key]
						if a.voiceField(c.Key("line"+key), n.Model, &voice, locales.StudioOverride()).Grow(1).MinWidth(0).Changed() {
							if n.Voices == nil {
								n.Voices = map[string]string{}
							}
							if voice == "" {
								delete(n.Voices, key)
							} else {
								n.Voices[key] = voice
							}
						}
					})
				})
				tuning, custom := n.Tuning[key]
				if inlineSwitch(c, &custom, locales.StudioLineTuning()).Disabled(a.busy).Changed() {
					if custom {
						if n.Tuning == nil {
							n.Tuning = map[string]voiceTuning{}
						}
						tuning = n.voiceDefaults()
						n.Tuning[key] = tuning
					} else {
						delete(n.Tuning, key)
					}
				}
				if custom {
					a.voiceTuningFields(c.Key(key), tuning, func(v voiceTuning) { n.Tuning[key] = v })
				}
			})
		}).Grow(1).MinHeight(0).Padding(0, scrollbarLane(c), 0, 0)
	})
}

func (a *NativeApp) voiceField(c *ui.Context, model string, value *string, label string) ui.Element {
	p := &a.production
	template, comfy := strings.CutPrefix(model, "comfy:")
	if probe := (flowNode{Model: model}); probe.audiocpp() || comfy && a.speechModels.cloning[template] {
		if p.cloned == nil {
			p.cloned = a.toolset().voiceLibrary()
		}
		options := []option{}
		placeholder := locales.VoiceReference()
		if label != locales.StudioSpeaker() {
			options = append(options, option{"", locales.StudioVoiceInherit()})
			placeholder = locales.StudioVoiceInherit()
		}
		for _, v := range p.cloned {
			options = append(options, option{clonePrefix + v.ID, v.Name})
		}
		return idSelect(c, value, options, placeholder).Label(label).Disabled(a.busy)
	}
	if model == qwenLarge || model == qwenSmall || model == mossModel {
		voices := qwenVoices
		if model == mossModel {
			voices = a.speechModels.moss
		}
		if len(voices) > 0 {
			defaultLabel := locales.StudioVoiceInherit()
			if label == locales.StudioSpeaker() {
				defaultLabel = locales.StudioVoiceInherit() + " · " + voices[0]
			}
			options := []option{{"", defaultLabel}}
			for _, v := range voices {
				options = append(options, option{v, v})
			}
			return idSelect(c, value, options, *value).Label(label).Disabled(a.busy)
		}
	}
	if model != "" && model != "windows" {
		return lobeTextInput(c, value).Label(label).Placeholder(locales.StudioVoiceInherit()).Disabled(a.busy)
	}
	if a.win != nil && !p.voiceScan {
		p.voiceScan = true
		win := a.win
		go func() {
			voices := installedDesktopVoices()
			win.Update(func() { a.production.voices = voices })
		}()
	}
	return lobeCombobox(c, value, p.voices).Label(label).Placeholder(locales.StudioVoiceInherit()).Disabled(a.busy)
}

// The node inspector and voice desk edit the same persisted model.
func (a *NativeApp) speechControls(c *ui.Context, n *flowNode) {
	models := []option{{dotsModel, "dots.tts SOAR · " + locales.StudioVoiceClone()}, {qwenLarge, "Qwen3-TTS 1.7B · ComfyUI"}, {qwenSmall, "Qwen3-TTS 0.6B · ComfyUI"}, {mossModel, "MOSS-TTS-Nano · CPU"}, {"windows", locales.StudioSystemVoice()}}
	for _, id := range a.speechModels.audiocpp {
		models = append(models, option{"audiocpp:" + id, "audio.cpp · " + id})
	}
	for _, id := range a.speechModels.templates {
		models = append(models, option{"comfy:" + id, "ComfyUI · " + id})
	}
	model := n.Model
	if model == "" {
		model = "windows"
	}
	ui.Row(c).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
		muted(c, locales.StudioSpeechModel())
		ui.Box(c).Grow(1)
		if strings.HasPrefix(model, "comfy:") || model == qwenLarge || model == qwenSmall {
			toolIcon(c, "ComfyUI", "settings").OnClick(func() {
				a.settingsTab, a.settingsOpen = comfyTab, true
			})
		}
		if present, known := a.speechModels.files[model]; known {
			if present {
				muted(c, locales.StudioFilesFound())
			} else {
				muted(c, locales.StudioFilesMissing()).TextColor(c.Theme().Danger)
			}
		}
	})
	if idSelect(c, &model, models, model).Label(locales.StudioSpeechModel()).Disabled(a.busy).Changed() && model != n.Model {
		n.Model = model
		n.Voice, n.Style, n.Language = "", "", ""
	}
	if model == dotsModel && !a.speechModels.files[dotsModel] {
		missing := dotsDownloads(a.dataRoot)
		var size int64
		downloading := false
		for _, m := range missing {
			size += m.Size()
			downloading = downloading || a.modelDownloadActive(m.ID)
		}
		lobeButton(c, locales.StudioDownloadModel()).Tooltip(locales.StudioDownloadModelHint(formatModelSize(size))).Disabled(downloading || len(missing) == 0).OnClick(func() {
			for _, m := range missing {
				a.downloadModel(m)
			}
		})
	}
	designField(c, locales.StudioSpeaker(), func() ui.Element {
		return a.voiceField(c.Key(model), model, &n.Voice, locales.StudioSpeaker())
	})
	if (flowNode{Model: model}).clones() {
		a.referenceVoiceActions(c, n)
	}
	if model == qwenLarge || model == qwenSmall {
		langs := []option{{"", locales.StudioVoiceAuto()}}
		for _, code := range []string{"zh", "en", "ja", "ko", "de", "fr", "es", "pt", "ru", "it"} {
			langs = append(langs, option{code, qwenLanguages[code]})
		}
		idSelect(c, &n.Language, langs).Label(locales.StudioLanguage()).Disabled(a.busy)
	}
	if model == qwenLarge || strings.HasPrefix(model, "comfy:") {
		lobeTextInput(c, &n.Style).Label(locales.StudioVoiceStyle()).Placeholder(locales.StudioVoiceStyle()).Disabled(a.busy)
	}
	a.voiceTuningFields(c, n.voiceDefaults(), func(v voiceTuning) {
		n.Rate, n.Pitch, n.LevelDB = v.Rate, v.Pitch, v.LevelDB
	})
	if n.Kind == "speak" && a.studioPage != 2 {
		iconButton(c, locales.StudioVoicePreview(), "play").Disabled(a.busy || strings.TrimSpace(n.Text) == "").OnClick(func() { a.previewVoice(*n, n.Text, n.Voice, n.voiceDefaults(), 0) })
	}
}

// voiceLabel names a voice value; a cloned voice by its library name.
func (a *NativeApp) voiceLabel(voice string) string {
	if !strings.HasPrefix(voice, clonePrefix) {
		return voice
	}
	p := &a.production
	if p.cloned == nil {
		p.cloned = a.toolset().voiceLibrary()
	}
	if name := voiceNames(p.cloned)[voice]; name != "" {
		return name
	}
	return voice
}

// Reference voices come from a recording file or from the original audio
// of the chosen dubbing line. Each addition asks for the speaker's consent.
func (a *NativeApp) referenceVoiceActions(c *ui.Context, n *flowNode) {
	p := &a.production
	id := n.ID
	ui.Row(c).Gap(em(c, 8)).Wrap().AlignItems(ui.Center).Children(func() {
		muted(c, locales.VoiceReference()).FontSize(em(c, captionSize))
		infoHint(c, locales.VoiceCloneHint())
		ui.Box(c).Grow(1)
		quietIconButton(c, locales.VoiceAddFile(), "folder-open").Disabled(a.busy).OnClick(func() {
			a.run(locales.VoiceAddFile(), func(ctx context.Context) (func(), error) {
				paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.VoiceAddFile()})
				if err != nil || len(paths) == 0 {
					return nil, err
				}
				name := strings.TrimSuffix(filepath.Base(paths[0]), filepath.Ext(paths[0]))
				return a.addReferenceVoice(ctx, id, paths[0], 0, 0, name, "")
			})
		})
		cues := a.activeDocument().Cues
		k := -1
		if n.Kind == "dub" && p.line < len(p.lines) {
			k = p.lines[p.line].Position - 1
		}
		if k < 0 || k >= len(cues) || a.mediaPath == "" {
			return
		}
		cue, source, number := cues[k], a.mediaPath, p.line+1
		quietIconButton(c, locales.VoiceAddLine(), "scissors").Disabled(a.busy).OnClick(func() {
			a.run(locales.VoiceAddLine(), func(ctx context.Context) (func(), error) {
				start, end := time.Duration(cue.StartMs)*time.Millisecond, time.Duration(cue.EndMs)*time.Millisecond
				return a.addReferenceVoice(ctx, id, source, start, end, locales.VoiceLineName(number), subtitle.SourceText(cue))
			})
		})
	})
}

// addReferenceVoice runs on the task goroutine. The new voice becomes the
// node's voice when it has none yet.
func (a *NativeApp) addReferenceVoice(ctx context.Context, node, source string, start, end time.Duration, name, text string) (func(), error) {
	result, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageWarning, Title: locales.VoiceConsentTitle(), Message: locales.VoiceConsentMessage(), Detail: locales.VoiceConsentDetail(), Buttons: []string{locales.VoiceConsentConfirm(), locales.ActionCancel()}, CancelButton: 1})
	if err != nil || result.Button != 0 {
		return nil, err
	}
	v, err := a.toolset().addClonedVoice(ctx, source, start, end, name, text)
	if err != nil {
		return nil, err
	}
	return func() {
		a.production.cloned = nil
		if n := a.production.node(node); n != nil && n.Voice == "" {
			n.Voice = clonePrefix + v.ID
		}
		a.status = locales.VoiceAdded(v.Name)
	}, nil
}

// nodeSummary names a node by what it holds, never by its internal ID.
func (a *NativeApp) nodeSummary(n flowNode) string {
	p := &a.production
	switch {
	case strings.TrimSpace(n.Name) != "":
		return n.Name
	case n.Path != "":
		return filepath.Base(n.Path)
	case n.Kind == "sequence":
		var end int64
		for _, clip := range n.Clips {
			end = max(end, clip.Start+clip.Length)
		}
		return fmt.Sprintf("%s %d  ·  %s", locales.StudioClip(), len(n.Clips), timeline.Clock(time.Duration(end)*time.Millisecond))
	case n.Kind == "subtitles":
		return fmt.Sprintf("%s %d", locales.StudioLines(), len(a.activeDocument().Cues))
	case n.neuralSpeech() && n.Voice != "":
		return n.Model + "  ·  " + a.voiceLabel(n.Voice)
	case n.neuralSpeech():
		return n.Model
	case n.Voice != "":
		return n.Voice
	case n.Kind == "speak" && strings.TrimSpace(n.Text) != "":
		return strings.Join(strings.Fields(n.Text), " ")
	case n.Kind == "speak":
		return locales.StudioText()
	case n.Kind == "media":
		return locales.StudioConnect()
	}
	var from []string
	for _, id := range n.Inputs {
		if in := p.node(id); in != nil {
			from = append(from, kindLabel(in.Kind))
		}
	}
	if len(from) == 0 {
		return locales.StudioConnect()
	}
	return strings.Join(from, " + ")
}

// voiceInspector holds what applies to the whole script: the model and its
// voice, then where the dub goes and what was made. What applies to one
// line stays on that line.
func (a *NativeApp) voiceInspector(c *ui.Context) {
	p := &a.production
	n := p.node(p.voiceNode)
	inspectorBlock(c, locales.StudioVoiceSettings(), nil, func() {
		a.speechControls(c, n)
	})
	inspectorBlock(c, locales.StudioOutput(), nil, func() {
		a.outputFolder(c)
		if path, info, ok := p.dubResult(n); ok {
			ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).MinWidth(0).Children(func() {
				icon(c, "audio-lines").TextColor(c.Theme().TextMuted).Shrink(0)
				elidedText(c, filepath.Base(path)).Grow(1).MinWidth(0).Tooltip(path)
				metaPill(c, locales.StudioRendered(), pillSuccess)
			})
			ui.Row(c).Gap(em(c, 8)).Children(func() {
				iconButton(c, locales.StudioPlayResult(), "play").Grow(1).OnClick(func() { a.showSource(n.ID, path, info) })
				iconButton(c, locales.StudioDubToTimeline(), "arrow-down-to-line").Grow(1).Disabled(a.busy).OnClick(func() { a.placeDub(path, info) })
			})
		}
		quietIconButton(c, locales.StudioNodes(), "route").Justify(ui.Start).OnClick(func() { p.closeMonitor(); p.selectNode(n.ID); a.studioPage = 3 })
	})
}

// outputFolder is the workspaces' one destination row: the folder in use,
// or the media's folder it falls back to.
func (a *NativeApp) outputFolder(c *ui.Context) {
	p := &a.production
	pathRow(c, p.graph.OutputDir, locales.RecognitionBesideMedia(), a.busy, true, func() {
		a.run(locales.RecognitionChooseFolder(), func(context.Context) (func(), error) {
			paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.RecognitionChooseFolder(), Directory: true})
			if err != nil || len(paths) == 0 {
				return nil, err
			}
			return func() { p.graph.OutputDir = paths[0] }, nil
		})
	}, func() { p.graph.OutputDir = "" })
}

func portLabels(n flowNode) ([]string, string) {
	types := strings.Split(locales.StudioFrames(), "|")
	v, a, s, e := types[0], types[1], types[2], types[3]
	out := v
	var in []string
	switch n.Kind {
	case "subtitles":
		out = s
	case "speak":
		out = a
	case "transcribe":
		in, out = []string{v}, s
	case "translate":
		in, out = []string{s}, s
	case "dub":
		in, out = []string{s, e}, a
	case "project":
		in, out = []string{s, e}, s
	case "soundtrack":
		in = []string{v, a}
	case "overlay":
		in = []string{v, v}
	case "compose":
		in = []string{v, s}
	case "autocut":
		in, out = []string{v, s}, e
	case "story", "edit", "mix", "sequence":
		if n.Kind == "story" {
			in = []string{a}
		}
		if n.Kind == "edit" || n.Kind == "sequence" {
			out = e
		}
		if n.Kind == "mix" {
			v, out = a, a
		}
		for len(in) <= len(n.Inputs) {
			in = append(in, v+" "+strconv.Itoa(len(in)+1))
		}
	}
	for len(in) < len(n.Inputs) {
		in = append(in, strconv.Itoa(len(in)+1))
	}
	return in, out
}

func (p *productionState) canvasGraph() nodegraph.Graph[string] {
	var g nodegraph.Graph[string]
	index := map[string]int{}
	for i, n := range p.graph.Nodes {
		index[n.ID] = i
		pos := canvasPoint{float32(i%3) * 300, float32(i/3) * 200}
		if n.Position != nil {
			pos = *n.Position
		}
		in, out := portLabels(n)
		g.Nodes = append(g.Nodes, nodegraph.Node[string]{Title: kindLabel(n.Kind), X: pos.X, Y: pos.Y, Data: n.ID, Inputs: in, Outputs: []string{out}})
	}
	for i, n := range p.graph.Nodes {
		for k, id := range n.Inputs {
			if j, ok := index[id]; ok {
				g.Links = append(g.Links, nodegraph.Link{From: j, To: i, In: k})
			}
		}
	}
	return g
}

func (p *productionState) applyCanvas(g nodegraph.Graph[string], rewire bool) {
	if len(g.Nodes) == 0 {
		return
	}
	nodes := p.graph.Nodes[:0]
	if rewire {
		nodes = make([]flowNode, 0, len(g.Nodes))
	}
	for i, v := range g.Nodes {
		n := *p.node(v.Data)
		if n.Position == nil || n.Position.X != v.X || n.Position.Y != v.Y {
			n.Position = &canvasPoint{v.X, v.Y}
		}
		if rewire {
			inputs := make([]string, len(v.Inputs))
			for _, l := range g.Links {
				if l.To == i {
					inputs[l.In] = g.Nodes[l.From].Data
				}
			}
			// Empty sockets retain their ordinal. Never shift a clip to a
			// different source when the preceding cable is disconnected.
			minLen := 0
			for _, c := range n.Clips {
				minLen = max(minLen, c.Source+1)
			}
			for _, s := range n.Spans {
				minLen = max(minLen, s.Source+1)
			}
			for len(inputs) > minLen && inputs[len(inputs)-1] == "" {
				inputs = inputs[:len(inputs)-1]
			}
			n.Inputs = inputs
			if n.Kind == "mix" {
				for len(n.Gains) < len(inputs) {
					n.Gains = append(n.Gains, 1)
				}
				n.Gains = n.Gains[:len(inputs)]
			}
		}
		nodes = append(nodes, n)
	}
	p.graph.Nodes = nodes
	if rewire {
		p.updateClipSources()
	}
	if i, ok := p.canvas.Chosen(); ok && i < len(nodes) {
		if p.selected != nodes[i].ID {
			p.selectNode(nodes[i].ID)
		}
	}
	if p.node(p.selected) == nil {
		p.selectNode(nodes[0].ID)
	}
	p.graph.Targets = slices.DeleteFunc(p.graph.Targets, func(id string) bool { return p.node(id) == nil })
	if len(p.graph.Targets) == 0 {
		p.graph.Targets = []string{p.selected}
	}
}

func (a *NativeApp) nodeLibrary(c *ui.Context) {
	p := &a.production
	look := studioColors(c)
	t := c.Theme()
	ui.Row(c).Height(em(c, headerSize)).Shrink(0).PaddingX(em(c, 14)).AlignItems(ui.Center).Children(func() {
		studioHeading(c, locales.StudioAdd(), "widget-add")
	})
	// The library uses the canvas's kind tints, so a node reads the same in
	// both places; groups are separated by room, not rules.
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(em(c, 4), scrollbarLane(c), em(c, 12), em(c, 8)).Gap(em(c, 14)).Children(func() {
			for _, group := range [][]string{
				{"media", "subtitles"},
				{"transcribe", "translate", "project"},
				{"sequence", "autocut", "edit", "story", "overlay"},
				{"speak", "dub", "mix", "soundtrack"},
				{"compose"},
			} {
				ui.Column(c.Key(group[0])).Gap(em(c, 2)).Children(func() {
					for _, kind := range group {
						glyph, tint := kindGlyph(kind, look)
						disabled := a.busy || len(p.graph.Nodes) >= 512
						item := ui.ButtonBase(c.Key(kind)).FillWidth().Gap(em(c, 10)).Padding(em(c, 6), em(c, 8)).Radius(em(c, 8)).
							AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).Label(kindLabel(kind)).Disabled(disabled).OnClick(func() { a.addStudioNode(kind) })
						if item.Hovered() && !disabled {
							item.Background(t.SurfaceHover)
						}
						item.Children(func() {
							ui.Box(c).Size(em(c, 28), em(c, 28)).Radius(em(c, 7)).Center().Background(tint.Alpha(0.22)).Shrink(0).Children(func() {
								icon(c, glyph).Size(em(c, 16), em(c, 16)).TextColor(kindInk(tint, t))
							})
							ui.Text(c, kindLabel(kind)).SingleLine().MinWidth(0)
						})
					}
				})
			}
		})
	})
}

func (a *NativeApp) addStudioNode(kind string) {
	p := &a.production
	p.add(kind)
	if kind == "dub" || kind == "speak" {
		p.node(p.selected).Model = a.speechModels.preferred
	}
}

func (a *NativeApp) graphView(c *ui.Context, w, h float32) {
	p := &a.production
	p.canvas.Width = em(c, 216)
	g := p.canvasGraph()
	if !p.fitted {
		x, y, x2, y2 := g.Nodes[0].X, g.Nodes[0].Y, g.Nodes[0].X, g.Nodes[0].Y
		for _, n := range g.Nodes {
			x = min(x, n.X)
			y = min(y, n.Y)
			x2 = max(x2, n.X+p.canvas.Width)
			y2 = max(y2, n.Y+92+24*float32(len(n.Inputs)))
		}
		fit := max(.25, min(1, (w-48)/(x2-x), (h-48)/(y2-y)))
		// Nodes are drawn at 100% and scaled, so any other zoom resamples
		// their text and icons. Open at 100% whenever most of the graph
		// fits; a larger graph opens fitted and stays legible when zoomed in.
		z := float32(math.Floor(float64(fit)*16) / 16)
		if fit >= .7 {
			z = 1
		}
		// Centre the graph; one larger than the canvas starts at its top left.
		panX, panY := (w-(x+x2)*z)/2, (h-(y+y2)*z)/2
		if (x2-x)*z > w-48 {
			panX = 24 - x*z
		}
		if (y2-y)*z > h-48 {
			panY = 24 - y*z
		}
		p.canvas.SetView(float32(int(panX)), float32(int(panY)), z)
		p.fitted = true
	}
	look := studioColors(c)
	t := c.Theme()
	ui.Row(c).AlignItems(ui.Center).Height(em(c, headerSize)).PaddingX(em(c, 14)).Gap(em(c, 8)).Children(func() {
		if width, _ := a.workspaceSize(c); width < em(c, 1200) {
			var kinds []option
			for _, k := range nodeKinds {
				kinds = append(kinds, option{k, kindLabel(k)})
			}
			idSelect(c, &p.kind, kinds).Label(locales.StudioAdd()).Width(em(c, 188))
			lobeButton(c, locales.StudioAdd()).Disabled(a.busy || len(p.graph.Nodes) >= 512).OnClick(func() { a.addStudioNode(p.kind) })
		} else {
			studioHeading(c, locales.StudioNodes(), "route")
			muted(c, strconv.Itoa(len(g.Nodes)))
		}
		ui.Box(c).Grow(1)
		if w > em(c, 640) {
			muted(c, locales.StudioGraphHint()).FontSize(em(c, captionSize))
		}
	})
	if len(g.Nodes) != len(p.graph.Nodes) {
		g = p.canvasGraph()
	}
	types := strings.Split(locales.StudioFrames(), "|")
	p.canvas.Card, p.canvas.Line, p.canvas.Grid = look.panel, t.Border, t.Text.Alpha(0.07)
	p.canvas.PortColor = func(name string) ui.Color {
		for k, color := range []ui.Color{look.trackSteel, look.trackTeal, look.trackAmber, look.trackViolet} {
			if strings.HasPrefix(name, types[k]) {
				return color.Mix(t.Text, 0.2)
			}
		}
		return t.TextMuted
	}
	p.canvas.TitleLead = func(c *ui.Context, i int) {
		if i >= len(p.graph.Nodes) {
			return
		}
		glyph, tint := kindGlyph(p.graph.Nodes[i].Kind, look)
		// 16 DIP keeps the 24-unit icons' 1.5 strokes on whole pixels.
		ui.Box(c).Size(24, 24).Radius(6).Center().Background(tint.Alpha(0.22)).Shrink(0).Children(func() {
			ui.Icon(c, icons[glyph]).Size(16, 16).TextColor(kindInk(tint, t))
		})
	}
	prev := slices.Clone(g.Links)
	var canvas ui.Element
	ui.Box(c).Grow(1).MinHeight(0).Clip().Children(func() {
		canvas = nodegraph.View(c, &p.canvas, &g, func(v *nodegraph.Node[string]) {
			label := a.nodeSummary(*p.node(v.Data))
			elidedText(c, label).FontSize(em(c, captionSize)).TextColor(t.TextMuted).Tooltip(label)
		}).Fill()
		// Floating canvas controls, as in tldraw or React Flow: the zoom at
		// the bottom left, the tools in the middle, never over the nodes'
		// own controls.
		floatingBar(c).Absolute().Left(em(c, 14)).Bottom(em(c, 14)).Children(func() {
			toolIcon(c, locales.StudioZoomOut(), "zoom-out").Size(em(c, 30), em(c, 30)).Tooltip(tooltipWithShortcut(locales.StudioZoomOut(), "Ctrl+−")).OnClick(func() { p.canvas.ZoomBy(1 / 1.25) })
			ui.Text(c, fmt.Sprintf("%.0f%%", 100*p.canvas.Zoom())).Font(monoFont).FontFeatures("tnum").FontSize(em(c, captionSize)).TextColor(t.TextMuted).Width(em(c, 44)).TextAlign(ui.Center)
			toolIcon(c, locales.StudioZoomIn(), "zoom-in").Size(em(c, 30), em(c, 30)).Tooltip(tooltipWithShortcut(locales.StudioZoomIn(), "Ctrl+=")).OnClick(func() { p.canvas.ZoomBy(1.25) })
			ui.Box(c).Width(1).Height(em(c, 18)).Background(look.hairline)
			toolIcon(c, locales.StudioFit(), "maximize").Size(em(c, 30), em(c, 30)).OnClick(func() { p.fitted = false })
		})
		floatingBar(c).Absolute().LeftPercent(50).TranslatePercent(-50, 0).Bottom(em(c, 14)).Children(func() {
			for _, tool := range []struct {
				tool         nodegraph.Tool
				label, glyph string
			}{{nodegraph.Select, locales.StudioToolSelect(), "cursor"}, {nodegraph.Pan, locales.StudioToolPan(), "hand"}} {
				b := toolIcon(c.Key(tool.glyph), tool.label, tool.glyph).Size(em(c, 30), em(c, 30)).OnClick(func() { p.canvas.Tool = tool.tool })
				if p.canvas.Tool == tool.tool {
					b.Background(look.selected).TextColor(navigationInk(t))
				}
			}
		})
	}).Grow(1).MinHeight(0)
	p.applyCanvas(g, canvas.Changed() || !slices.Equal(prev, g.Links))
}

// kindGlyph is the icon and tint of a node kind's group, the same groups
// as the node library.
func kindGlyph(kind string, look studio) (string, ui.Color) {
	switch kind {
	case "media", "subtitles":
		return "folder-open", look.trackSteel
	case "transcribe", "translate", "project":
		return "languages", look.trackAmber
	case "speak", "dub", "mix", "soundtrack":
		return "audio-lines", look.trackTeal
	case "compose":
		return "file-down", look.trackSteel
	}
	return "clapperboard", look.trackViolet
}

// kindInk is a node kind's icon colour: its tint lifted toward the text, so
// the icon reads at full contrast on its tinted plate in both appearances.
func kindInk(tint ui.Color, t *ui.Theme) ui.Color {
	if t.Dark {
		return tint.Mix(ui.Hex("#FFFFFF"), 0.5)
	}
	return tint.Mix(t.Text, 0.15)
}

// floatingBar is a small control bar floating over a canvas.
func floatingBar(c *ui.Context) ui.Element {
	look := studioColors(c)
	return ui.Row(c).Gap(em(c, 2)).Padding(em(c, 4)).Radius(em(c, 10)).Background(look.panel).Border(1, c.Theme().Border).AlignItems(ui.Center)
}
