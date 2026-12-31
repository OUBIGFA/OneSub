package main

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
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
	if g.Sound != nil {
		draft := *g.Sound
		draft.Loops = maps.Clone(g.Sound.Loops)
		draft.MIDI.Notes = slices.Clone(g.Sound.MIDI.Notes)
		g.Sound = &draft
	}
	g.Targets = slices.Clone(g.Targets)
	g.Entities = slices.Clone(g.Entities)
	g.Nodes = slices.Clone(g.Nodes)
	for i := range g.Nodes {
		g.Nodes[i] = cloneFlowNode(g.Nodes[i])
	}
	return g
}

func studioHeading(title, image string) {
	ui.Row().Style(style.Gap(em(8)), style.Align(style.Center)).Children(func() {
		icon(image).Style(style.TextColor(style.Palette.TextMuted))
		ui.Text(title).Style(style.FontWeight(600), style.SingleLine(true))
	})
}

func studioPane(look studio, body func()) ui.Element {
	return ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(look.panel), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip)).Children(body)
}

func studioScroll(body func()) {
	c := ui.Current()
	pad, gap := em(16), em(12)
	if h := c.Size().Get().Height; h < em(760) {
		pad, gap = em(12), em(8)
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Padding(pad, max(pad, em(16)), pad, pad), style.Gap(gap)).Children(body)
	})
}

func (a *NativeApp) productionAction() {
	p := &a.production
	ui.Row().Style(style.Gap(em(8)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		if a.studioPage >= 3 && a.studioPage != soundPage {
			var check ui.Element
			if w, _ := a.workspaceSize(); w < em(1640) {
				check = toolIcon(locales.StudioCheck(), "list-checks").Style(style.Width(em(28)), style.Height(em(28)))
			} else {
				check = iconButton(locales.StudioCheck(), "list-checks").Style(style.MinHeight(em(28)), style.Height(em(28)), style.Padding(0, em(10)))
			}
			check.Disabled(a.nodeActionBusy()).OnClick(viewAction(func() { a.executeProduction(false) }))
		}
		run, glyph := locales.StudioRun(), "play"
		action := func() { a.executeProduction(true) }
		disabled := a.nodeActionBusy()
		switch a.studioPage {
		case 1, soundPage:
			run, glyph = locales.StudioGenerate(), "clapperboard"
			action = a.openEditExport
			disabled = a.composeSlotBusy()
		case 2:
			run, glyph = kindLabel(p.node(p.voiceNode).Kind), "audio-lines"
			disabled = a.voiceActionBusy()
		case 4:
			run, glyph = locales.StudioExportTargets(), "file-down"
			action = a.openDeliverExport
			disabled = a.composeSlotBusy() || a.nodeActionBusy()
		}
		if (a.timelineWorkspace() || a.studioPage == 4) && a.composeRunning && a.composeInBackground && !a.compressRunning && !a.audioExtractRunning {
			run, disabled, action = locales.ComposeShowProgress(), false, a.showComposeProgress
		}
		stylePrimaryDisabled(primaryPillButton(run, glyph), disabled).OnClick(viewAction(action))
	})
}

func (a *NativeApp) productionView(look studio) {
	c := ui.Current()
	a.syncProgramPlayhead()
	p := &a.production
	w, h := a.workspaceSize()
	outer := float32(0)
	gap := float32(panelGap)
	page := a.studioPage
	sound := page == soundPage
	if sound {
		page = 1
	}
	prefs := &a.settings.StudioPanes[page-1]
	side := max(em(256), min(em(352), w*.22))
	leftDefault := [...]float32{0, min(w*.24, em(392)), max(em(420), min(w*.42, em(640))), max(em(272), min(w*.21, em(296))), max(side, min(w*.26, em(400)))}[page]
	leftMin := em([...]float32{0, 268, 320, 260, 260}[page])
	middleMin, rightMin := em(320), em(256)
	hideLibrary := page == 3 && w < em(1200)
	if hideLibrary {
		leftMin, leftDefault, middleMin = -gap, -gap, em(448)
	}
	inner := w - 2*outer - 2*gap
	height := h - em(toolbarSize+statusBarSize) - 2*panelGap - 2*outer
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
		left = size(prefs.Left, leftDefault, w, leftMin, inner-em(360))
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
		a.schedulePrefsSave(c)
	}
	bottomMin, bottomDefault := em(224), em(336)
	if h < em(760) {
		bottomDefault = em(260)
	}
	if page == 2 {
		bottomMin, bottomDefault = em(104), em(140)
		if h < em(760) {
			bottomDefault = em(112)
		}
		if a.settings.WaveExpanded {
			a.prepareWave()
		} else if p.waveCancel != nil {
			p.waveCancel()
			p.waveCancel, p.wavePath = nil, ""
		}
	}
	bottom := size(prefs.Bottom, bottomDefault, height, bottomMin, height-gap-em(208))
	leftPane := func() {
		if page == 2 {
			monitorDefault := min(left*9/16+em(headerSize+96), height*.58)
			if p.voiceMonitor <= 0 {
				p.voiceMonitor = monitorDefault
			}
			studioSplit(true, false, &p.voiceMonitor, gap, monitorDefault, ui.SplitLimits{FirstMin: em(200), SecondMin: em(180)}, func() { a.monitor(look, left) }, func() {
				studioPane(look, func() { inspectorScroll(func() { a.voiceInspector() }) })
			}, nil)
			return
		}
		studioPane(look, func() {
			switch page {
			case 1:
				a.editLibrary(look, left)
			case 3:
				a.nodeLibraryRail()
			case 4:
				a.deliveryTargets(look)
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
			studioPane(look, func() { a.dialogueView(look) })
		case 3:
			studioPane(look, func() { a.graphViewEnhanced(width, height-em(headerSize)) })
		default:
			a.monitor(look, width)
		}
	}
	inspector := func() {
		studioPane(look, func() {
			switch a.studioPage {
			case 1:
				ui.Row().Style(style.Height(em(headerSize)), style.NoShrink(true), style.Padding(0, em(14), 0, em(14)), style.Align(style.Center), style.Gap(em(8)), style.Shadow(style.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
					if i, ok := p.edit.Chosen(); ok && i < len(p.clips) {
						cl := p.clips[i]
						vCount, aCount := p.trackCounts()
						elidedText(cl.Name).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0)).Tooltip(cl.Name)
						metaPill(trackLabelDynamic(cl.Track, vCount, aCount), pillAccent)
					} else if mk, ok := p.edit.ChosenMarker(); ok {
						if seq := p.node(p.sequence); seq != nil && mk < len(seq.Markers) {
							label := seq.Markers[mk].Label
							if label == "" {
								label = locales.StudioMarker()
							}
							elidedText(label).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0)).Tooltip(label)
							metaPill(locales.StudioMarker(), pillViolet)
						}
					} else {
						// The format is in the title bar; the header names the project.
						name := a.projectName()
						elidedText(name).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0)).Tooltip(name)
					}
				})
				a.clipInspectorTabs()
				inspectorScroll(func() { a.clipInspector() })
			case 2:
				inspectorScroll(func() { a.voiceInspector() })
			case 3:
				opts := make([]option, 0, len(p.graph.Nodes))
				for _, n := range p.graph.Nodes {
					opts = append(opts, option{n.ID, kindLabel(n.Kind) + " · " + a.nodeSummary(n)})
				}
				selectedNode := p.node(p.selected)
				ui.Row().Style(style.Height(em(headerSize)), style.NoShrink(true), style.Padding(0, em(14), 0, em(14)), style.Align(style.Center), style.Gap(em(8)), style.Shadow(style.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
					if selectedNode != nil {
						ui.Text(kindLabel(selectedNode.Kind)).Style(style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						lobeQuietButton(locales.StudioRemove()).Style(style.MinHeight(em(26)), style.Height(em(26)), style.Padding(0, em(8))).
							Disabled(a.nodeActionBusy() || len(opts) < 2).
							OnClick(viewAction(func() {
								p.deleteNodes([]string{selectedNode.ID})
							}))
					} else {
						studioHeading(locales.StudioNodes(), "route")
					}
				})
				inspectorScroll(func() {
					if selectedNode != nil {
						inspectorBlock("", nil, func() { a.nodeInspector(selectedNode, opts) })
					}
					inspectorBlock(locales.StudioOutput(), nil, func() { a.outputControls(opts) })
				})
			case 4:
				ui.Row().Style(style.Height(em(headerSize)), style.NoShrink(true), style.Padding(0, em(14), 0, em(14)), style.Align(style.Center), style.Shadow(style.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
					studioHeading(locales.StudioOutput(), "file-down")
				})
				inspectorScroll(func() { a.deliveryInspector() })
			}
		})
	}
	main := func() {
		if page == 2 {
			center()
			return
		}
		studioSplit(false, true, &right, gap, side, ui.SplitLimits{FirstMin: middleMin, SecondMin: rightMin}, center, inspector, func() {
			save(&prefs.Right, right, w, side)
		})
	}
	top := func() {
		if sound {
			a.soundWorkspace(look)
			return
		}
		if hideLibrary {
			main()
			return
		}
		secondMin := middleMin + right + gap
		if page == 2 {
			secondMin = em(360)
		}
		studioSplit(false, false, &left, gap, leftDefault, ui.SplitLimits{FirstMin: leftMin, SecondMin: secondMin}, leftPane, main, func() {
			save(&prefs.Left, left, w, leftDefault)
		})
	}
	ui.Column().Key(a.studioPage).Style(style.Grow(1), style.MinHeight(0), style.Padding(outer)).Children(func() {
		if page == 2 && !a.settings.WaveExpanded {
			ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(top)
			ui.Box().Style(style.Height(gap), style.NoShrink(true))
			ui.Column().Style(style.Height(em(headerSize)), style.NoShrink(true)).Children(func() { a.voiceStrip(look) })
			return
		}
		if page != 1 && page != 2 {
			top()
			return
		}
		studioSplit(true, true, &bottom, gap, bottomDefault, ui.SplitLimits{FirstMin: em(208), SecondMin: bottomMin}, top, func() {
			if page == 1 {
				a.sequenceView(look, w, h, bottom)
			} else {
				a.voiceStrip(look)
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

func (p *productionState) activateSource() {
	if p.program != nil {
		p.program.Pause()
	}
	p.monitorMode = 1
}

func (p *productionState) toggleMonitor() {
	p.activateSource()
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

func (a *NativeApp) outputControls(opts []option) {
	p := &a.production
	if len(opts) > 0 {
		designField(locales.StudioTarget(), func() ui.Element {
			target := p.graph.Targets[0]
			return idSelect(&target, opts).Label(locales.StudioTarget()).Disabled(a.nodeActionBusy()).OnChange(viewAction(func() {
				p.graph.Targets = []string{target}
			}))
		})
	}
	a.outputFolder()
	if slices.ContainsFunc(p.graph.Nodes, nodeUsesExternalService) {
		preferenceSwitch(&p.paid, locales.StudioPaid()).Disabled(a.nodeActionBusy())
	}
}

// stepBadge numbers a step of a workspace's flow, so the order of the work
// reads from the screen: choose, place, check, export.
func stepBadge(n int) ui.Element {
	c := ui.Current()
	look := studioColors()
	return ui.Box().Style(style.Width(em(20)), style.Height(em(20)), style.Radius(em(10)), style.Align(style.Center), style.Justify(style.Center), style.Background(look.selected), style.NoShrink(true)).Children(func() {
		ui.Text(strconv.Itoa(n)).Style(style.Font(monoFont), style.FontSize(em(11)), style.FontWeight(700), style.TextColor(navigationInk(c.Theme())))
	})
}

// stepHeading is a panel heading led by its step number.
func stepHeading(n int, title string) {
	ui.Row().Style(style.Gap(em(8)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		stepBadge(n)
		designHeading(title, headingSize, 3).Style(style.SingleLine(true), style.MinWidth(0))
	})
}

// deliveryTargets is the first step of a delivery: which outputs to make.
// Each is a row with its switch, what it is made from and whether it has
// been rendered; a click on a rendered one shows it in the monitor.
func (a *NativeApp) deliveryTargets(look studio) {
	c := ui.Current()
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
	ui.Row().Style(style.Height(em(headerSize)), style.NoShrink(true), style.Padding(0, em(14), 0, em(14)), style.Align(style.Center), style.Gap(em(8))).Children(func() {
		stepHeading(1, locales.StudioProducts())
		ui.Box().Style(style.Grow(1))
		metaPill(fmt.Sprintf("%d / %d", chosen, len(outputs)), pillAccent)
	})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Padding(em(4), scrollbarLane(), em(8), em(8)), style.Gap(em(4))).Children(func() {
			for _, n := range outputs {
				checked := slices.Contains(p.graph.Targets, n.ID)
				path := p.files[n.ID]
				info, rendered := p.resultInfo[n.ID]
				rendered = rendered && path != ""
				row := ui.Row().Key(n.ID).Style(style.Gap(em(12)), style.Padding(em(10), em(12)), style.Radius(em(8)), style.Align(style.Center), style.MinWidth(0))
				if checked {
					row.Style(style.Background(look.rowSelected))
				} else {
					row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
				}
				if rendered {
					row.Style(style.Cursor(style.CursorPointer)).OnClick(viewAction(func() { a.showSource(n.ID, path, info) }))
				}
				row.Children(func() {
					glyph, tint := kindGlyph(n.Kind, look)
					ui.Box().Style(style.Width(em(30)), style.Height(em(30)), style.Radius(em(8)), style.Align(style.Center), style.Justify(style.Center), style.Background(tint.Alpha(0.18)), style.NoShrink(true)).Children(func() {
						icon(glyph).Style(style.Width(em(16)), style.Height(em(16)), style.TextColor(kindInk(tint, t)))
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(em(2))).Children(func() {
						ui.Text(kindLabel(n.Kind)).Style(style.FontWeight(600), style.SingleLine(true), style.MinWidth(0))
						elidedText(a.nodeSummary(n)).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted), style.MinWidth(0))
					})
					if rendered {
						metaPill(locales.StudioRendered(), pillSuccess).Tooltip(path)
					}
					soleTarget := checked && chosen == 1
					switchControl(&checked).Label(kindLabel(n.Kind)).Disabled(a.composeSlotBusy() || a.nodeActionBusy() || soleTarget).Style(style.NoShrink(true)).OnChange(viewAction(func() {
						p.graph.Targets = slices.DeleteFunc(p.graph.Targets, func(id string) bool {
							source := p.node(id)
							return id == n.ID || source == nil || source.Kind == "media" || source.Kind == "subtitles"
						})
						if checked {
							p.graph.Targets = append(p.graph.Targets, n.ID)
						}
					}))
				})
			}
		})
	})
}

// deliveryInspector is the rest of the flow, in order: where the files go,
// what will run for them, and what has been made.
func (a *NativeApp) deliveryInspector() {
	p := &a.production
	inspectorStep(2, locales.StudioDestination(), func() {
		a.outputFolder()
		if slices.ContainsFunc(p.graph.Nodes, nodeUsesExternalService) {
			preferenceSwitch(&p.paid, locales.StudioPaid()).Disabled(a.composeSlotBusy() || a.nodeActionBusy())
		}
	})
	inspectorStep(3, locales.StudioPlan(), func() { a.planView() })
	inspectorStep(4, locales.StudioStepExport(), func() {
		if a.composeRunning && a.composeInBackground && !a.compressRunning && !a.audioExtractRunning {
			primaryIconButton(locales.ComposeShowProgress(), "file-down").Style(style.Width(style.Fill), style.MinHeight(em(36))).OnClick(viewAction(a.showComposeProgress))
			return
		}
		stylePrimaryDisabled(primaryIconButton(locales.StudioExportTargets(), "file-down").Style(style.Width(style.Fill), style.MinHeight(em(36))), a.composeSlotBusy() || a.nodeActionBusy()).OnClick(viewAction(a.openDeliverExport))
	})
	if len(p.files) > 0 {
		inspectorBlock(locales.StudioResults(), nil, func() {
			for _, n := range p.graph.Nodes {
				if path := p.files[n.ID]; path != "" && n.Kind != "media" && n.Kind != "subtitles" {
					if info, ok := p.resultInfo[n.ID]; ok {
						iconButton(filepath.Base(path), "play").Style(style.Justify(style.Start)).Tooltip(path).OnClick(viewAction(func() { a.showSource(n.ID, path, info) }))
					} else {
						elidedText(filepath.Base(path)).Tooltip(path)
					}
				}
			}
		})
	}
}

// inspectorStep is an inspectorBlock headed by its step number.
func inspectorStep(n int, title string, body func()) {
	look := studioColors()
	ui.Column().Style(style.MinWidth(0), style.Padding(em(18), em(panelPad)), style.Gap(em(12)), style.Shadow(style.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Role(ui.RoleGroup).Label(title).
		Children(func() {
			stepHeading(n, title)
			body()
		})
}

// planView lists what runs, in order, as a vertical stepper: a dot per
// step on one line, the step's kind, then what it works on.
func (a *NativeApp) planView() {
	p := &a.production

	look := studioColors()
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
		ui.Text(locales.StudioConnect()).Style(style.TextColor(style.Palette.Danger))
	}
	ui.Column().Style(style.Gap(0)).Children(func() {
		for k, id := range order {
			n := p.node(id)
			last := k == len(order)-1
			ui.Row().Key(id).Style(style.Gap(em(10)), style.Align(style.Stretch), style.MinWidth(0)).Children(func() {
				ui.Column().Style(style.Width(em(12)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					ui.Box().Style(style.Height(em(11)))
					dot := ui.Box().Style(style.Width(em(10)), style.Height(em(10)), style.Radius(em(5)), style.NoShrink(true))
					if slices.Contains(p.graph.Targets, id) {
						dot.Style(style.Background(style.Palette.Accent))
					} else {
						dot.Style(style.BorderWidth(1.5), style.BorderColor(style.Palette.TextMuted))
					}
					if !last {
						ui.Box().Style(style.Width(1), style.Grow(1), style.Background(look.hairline))
					}
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(em(2)), style.Padding(0, 0, em(10), 0)).Children(func() {
					lobeQuietButton(kindLabel(n.Kind)).Style(style.Justify(style.Start), style.MinHeight(em(30)), style.Padding(0, em(6)), style.Margin(0, em(-6))).
						OnClick(viewAction(func() { p.closeMonitor(); p.selectNode(id); a.studioPage = 3 }))
					elidedText(a.nodeSummary(*n)).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted), style.MinWidth(0))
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
func (a *NativeApp) dialogueView(look studio) {
	c := ui.Current()
	p := &a.production
	n := p.node(p.voiceNode)

	lines := p.lines
	var choices []option
	for _, other := range p.graph.Nodes {
		if other.Kind == "dub" || other.Kind == "speak" {
			choices = append(choices, option{other.ID, kindLabel(other.Kind) + " · " + a.nodeSummary(other)})
		}
	}
	ui.Row().Style(style.Height(em(headerSize)), style.NoShrink(true), style.Padding(0, em(14), 0, em(14)), style.Align(style.Center), style.Gap(em(10))).Children(func() {
		studioHeading(locales.StudioScript(), "scroll-text")
		if n.Kind == "dub" {
			metaPill(strconv.Itoa(len(lines)), pillNeutral).Label(locales.StudioLines())
		}
		ui.Box().Style(style.Grow(1))
		idSelect(&p.voiceNode, choices).Label(locales.StudioScript()).Style(style.Width(em(260))).Disabled(a.voiceActionBusy()).OnChange(viewAction(func() {
			p.closeMonitor()
		}))
	})
	if n.Kind == "speak" {
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(em(4), em(14), em(14), em(14)), style.Gap(em(12))).Children(func() {
			lobeTextArea(&n.Text).Style(style.Grow(1), style.Padding(em(12), em(14)), style.Radius(em(8)), style.FontSize(em(editSize)), style.LineHeight(1.5), style.Background(look.well)).Label(locales.StudioText()).Placeholder(locales.StudioText()).Disabled(a.voiceActionBusy())
			ui.Row().Style(style.Justify(style.End)).Children(func() {
				iconButton(locales.StudioVoicePreview(), "play").Disabled(a.voiceActionBusy() || strings.TrimSpace(n.Text) == "").OnClick(viewAction(func() { a.previewVoice(*n, n.Text, n.Voice, n.voiceDefaults(), 0) }))
			})
		})
		return
	}
	if len(lines) == 0 {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(em(8)), style.Padding(em(16))).Children(func() {
			icon("scroll-text").Style(style.Width(em(24)), style.Height(em(24)), style.TextColor(style.Palette.TextMuted))
			muted(locales.StudioNoLines()).Style(style.TextAlign(style.Center))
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
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(em(4), 0, em(8), em(8))).Children(func() {
		p.dialogue.list(len(lines), func(i int) {
			line := lines[i]
			chosen := p.line == i
			key := strconv.Itoa(line.Position)
			role := singleRole(line)
			speaker := subtitle.SpeakerLabel(line, a.activeDocument().Speakers)
			row := ui.Column().Key(i).Style(style.Padding(em(12), em(14)), style.Gap(em(8)), style.Radius(em(8)), style.Margin(0, 0, em(2), 0))
			if chosen {
				row.Style(style.Background(look.rowSelected)).Role(ui.RoleGroup).Label(textOf(line))
			} else {
				row.Role(ui.RoleButton).Focusable().Label(textOf(line)).Style(style.Cursor(style.CursorPointer))
				{
					row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
				}
				row.OnClick(viewAction(func() {
					p.line = i
					if a.showsProgram() {
						a.seekProgram(time.Duration(line.StartMs) * time.Millisecond)
					} else if p.monitorPlayer != nil {
						p.monitorPlayer.Seek(time.Duration(line.StartMs) * time.Millisecond)
					} else if a.playbackAvailable() && cueOf(line) >= 0 {
						a.seekPlayback(float64(cues[cueOf(line)].StartMs) / 1000)
					}
				}))
			}
			row.Children(func() {
				ui.Row().Style(style.Wrap(true), style.Gap(em(8)), style.Align(style.Center), style.MinHeight(em(22))).Children(func() {
					ui.Textf("%02d", i+1).Style(style.Font(monoFont), style.FontFeatures("tnum"), style.FontSize(em(captionSize)), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
					rowFaint(timeline.Clock(time.Duration(line.StartMs)*time.Millisecond)+"  –  "+timeline.Clock(time.Duration(line.EndMs)*time.Millisecond), chosen).Style(style.Font(monoFont), style.FontFeatures("tnum"), style.FontSize(em(captionSize)))
					if speaker != "" {
						metaPill(speaker, pillViolet)
					}
					if v := n.Voices[key]; v != "" {
						metaPill(a.voiceLabel(v), pillAccent).Tooltip(locales.StudioOverride())
					}
					ui.Box().Style(style.Grow(1))
					if chosen {
						iconButton(locales.StudioAudition(), "play").Style(style.MinHeight(em(28)), style.Height(em(28)), style.Padding(0, em(10))).Disabled(a.voiceActionBusy()).OnClick(viewAction(func() {
							a.previewVoice(*n, textOf(line), n.voiceForRole(key, role), n.lineTuning(key), line.EndMs-line.StartMs)
						}))
					}
				})
				if !chosen {
					ui.Text(textOf(line)).Style(style.LineHeight(1.5))
					return
				}
				k := cueOf(line)
				readonly := a.workbenchBusy() || k < 0 || cues[k].ReadOnly
				area := multilineField(&a.draft)
				area.ReadOnly(readonly).Style(style.MinHeight(em(64)), style.Padding(em(10), em(12)), style.Radius(em(8)), style.FontSize(em(bodySize+2)), style.LineHeight(1.5), style.Background(look.panel)).Label(locales.A11yCueText())
				a.watchCueEditor(area)
				area.OnChange(viewAction(func() {
					a.changed(c.Now())
				}))
				ui.Row().Style(style.Wrap(true), style.GapX(em(16)), style.GapY(em(8)), style.Align(style.Center)).Children(func() {
					if role != "" {
						name := speaker
						if name == "" {
							name = role
						}
						ui.Row().Style(style.Gap(em(8)), style.Align(style.Center), style.Grow(1), style.Basis(em(220)), style.MinWidth(0)).Children(func() {
							muted(locales.StudioRoleVoice()).Style(style.FontSize(em(captionSize)), style.NoShrink(true))
							voice := n.Roles[role]
							a.voiceField(n.Model, &voice, name).Style(style.Grow(1), style.MinWidth(0)).OnChange(viewAction(func() {
								if n.Roles == nil {
									n.Roles = map[string]string{}
								}
								if voice == "" {
									delete(n.Roles, role)
								} else {
									n.Roles[role] = voice
								}
							}))
						})
					}
					ui.Row().Style(style.Gap(em(8)), style.Align(style.Center), style.Grow(1), style.Basis(em(220)), style.MinWidth(0)).Children(func() {
						muted(locales.StudioOverride()).Style(style.FontSize(em(captionSize)), style.NoShrink(true))
						voice := n.Voices[key]
						a.voiceField(n.Model, &voice, locales.StudioOverride()).Style(style.Grow(1), style.MinWidth(0)).OnChange(viewAction(func() {
							if n.Voices == nil {
								n.Voices = map[string]string{}
							}
							if voice == "" {
								delete(n.Voices, key)
							} else {
								n.Voices[key] = voice
							}
						}))
					})
				})
				tuning, custom := n.Tuning[key]
				inlineSwitch(&custom, locales.StudioLineTuning()).Disabled(a.voiceActionBusy()).OnChange(viewAction(func() {
					if custom {
						if n.Tuning == nil {
							n.Tuning = map[string]voiceTuning{}
						}
						tuning = n.voiceDefaults()
						n.Tuning[key] = tuning
					} else {
						delete(n.Tuning, key)
					}
				}))
				if custom {
					a.voiceTuningFields(tuning, func(v voiceTuning) { n.Tuning[key] = v })
				}
			})
		}).Style(style.Grow(1), style.MinHeight(0), style.Padding(0, scrollbarLane(), 0, 0))
	})
}

func (a *NativeApp) voiceField(model string, value *string, label string) ui.Element {
	p := &a.production
	if id, ok := strings.CutPrefix(model, "mirli:"); ok {
		return idSelect(value, a.sound.voiceOptions(id, false), *value).Label(label).Disabled(a.voiceActionBusy())
	}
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
		return idSelect(value, options, placeholder).Label(label).Disabled(a.voiceActionBusy())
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
			return idSelect(value, options, *value).Label(label).Disabled(a.voiceActionBusy())
		}
	}
	if model != "" && model != "windows" {
		return lobeTextInput(value).Label(label).Placeholder(locales.StudioVoiceInherit()).Disabled(a.voiceActionBusy())
	}
	if a.win != nil && !p.voiceScan {
		p.voiceScan = true
		go func() {
			voices := installedDesktopVoices()
			a.update(func() { a.production.voices = voices })
		}()
	}
	return lobeCombobox(value, p.voices).Label(label).Placeholder(locales.StudioVoiceInherit()).Disabled(a.voiceActionBusy())
}

// The node inspector and voice desk edit the same persisted model.
func (a *NativeApp) speechControls(n *flowNode) {
	models := []option{{dotsModel, "dots.tts SOAR · " + locales.StudioVoiceClone()}, {qwenLarge, "Qwen3-TTS 1.7B · ComfyUI"}, {qwenSmall, "Qwen3-TTS 0.6B · ComfyUI"}, {mossModel, "MOSS-TTS-Nano · CPU"}, {"windows", locales.StudioSystemVoice()}}
	for _, m := range a.sound.models {
		if localMirliVoice(m) {
			models = append(models, option{"mirli:" + m.ID, "Soundbox · " + m.Name})
		}
	}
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
	ui.Row().Style(style.Align(style.Center), style.Gap(em(8))).Children(func() {
		muted(locales.StudioSpeechModel())
		toolIcon(locales.SfxModels()+" · Soundbox", "music").Disabled(a.sound.busy()).OnClick(viewAction(func() {
			a.soundDraft().VoiceMode = "models"
			a.studioPage = 2
			a.workspaceChanged()
		}))
		ui.Box().Style(style.Grow(1))
		if strings.HasPrefix(model, "comfy:") || model == qwenLarge || model == qwenSmall {
			toolIcon("ComfyUI", "settings").OnClick(viewAction(func() {
				a.settingsTab, a.settingsOpen = comfyTab, true
			}))
		}
		if present, known := a.speechModels.files[model]; known {
			if present {
				muted(locales.StudioFilesFound())
			} else {
				muted(locales.StudioFilesMissing()).Style(style.TextColor(style.Palette.Danger))
			}
		}
	})
	idSelect(&model, models, model).Label(locales.StudioSpeechModel()).Disabled(a.voiceActionBusy()).OnChange(viewAction(func() {
		if !(model != n.Model) {
			return
		}
		n.Model = model
		n.Voice, n.Style, n.Language = "", "", ""
	}))
	if model == dotsModel && !a.speechModels.files[dotsModel] {
		missing := dotsDownloads(a.dataRoot)
		var size int64
		downloading := false
		for _, m := range missing {
			size += m.Size()
			downloading = downloading || a.modelDownloadActive(m.ID)
		}
		lobeButton(locales.StudioDownloadModel()).Tooltip(locales.StudioDownloadModelHint(formatModelSize(size))).Disabled(downloading || len(missing) == 0).OnClick(viewAction(func() {
			for _, m := range missing {
				a.downloadModel(m)
			}
		}))
	}
	designField(locales.StudioSpeaker(), func() ui.Element {
		return a.voiceField(model, &n.Voice, locales.StudioSpeaker())
	})
	if (flowNode{Model: model}).clones() {
		a.referenceVoiceActions(n)
	}
	if model == qwenLarge || model == qwenSmall {
		langs := []option{{"", locales.StudioVoiceAuto()}}
		for _, code := range []string{"zh", "en", "ja", "ko", "de", "fr", "es", "pt", "ru", "it"} {
			langs = append(langs, option{code, qwenLanguages[code]})
		}
		idSelect(&n.Language, langs).Label(locales.StudioLanguage()).Disabled(a.voiceActionBusy())
	}
	if model == qwenLarge || strings.HasPrefix(model, "comfy:") {
		lobeTextInput(&n.Style).Label(locales.StudioVoiceStyle()).Placeholder(locales.StudioVoiceStyle()).Disabled(a.voiceActionBusy())
	}
	a.voiceTuningFields(n.voiceDefaults(), func(v voiceTuning) {
		n.Rate, n.Pitch, n.LevelDB = v.Rate, v.Pitch, v.LevelDB
	})
	if n.Kind == "speak" && a.studioPage != 2 {
		iconButton(locales.StudioVoicePreview(), "play").Disabled(a.voiceActionBusy() || strings.TrimSpace(n.Text) == "").OnClick(viewAction(func() { a.previewVoice(*n, n.Text, n.Voice, n.voiceDefaults(), 0) }))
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
func (a *NativeApp) referenceVoiceActions(n *flowNode) {
	p := &a.production
	id := n.ID
	ui.Row().Style(style.Gap(em(8)), style.Wrap(true), style.Align(style.Center)).Children(func() {
		muted(locales.VoiceReference()).Style(style.FontSize(em(captionSize)))
		infoHint(locales.VoiceCloneHint())
		ui.Box().Style(style.Grow(1))
		quietIconButton(locales.VoiceAddFile(), "folder-open").Disabled(a.voiceActionBusy()).OnClick(viewAction(func() {
			a.runVoice(locales.VoiceAddFile(), func(ctx context.Context) (func(), error) {
				paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.VoiceAddFile()})
				if err != nil || len(paths) == 0 {
					return nil, err
				}
				name := strings.TrimSuffix(filepath.Base(paths[0]), filepath.Ext(paths[0]))
				return a.addReferenceVoice(ctx, id, paths[0], 0, 0, name, "")
			})
		}))
		cues := a.activeDocument().Cues
		k := -1
		if n.Kind == "dub" && p.line < len(p.lines) {
			k = p.lines[p.line].Position - 1
		}
		if k < 0 || k >= len(cues) || a.mediaPath == "" {
			return
		}
		cue, source, number := cues[k], a.mediaPath, p.line+1
		quietIconButton(locales.VoiceAddLine(), "scissors").Disabled(a.voiceActionBusy()).OnClick(viewAction(func() {
			a.runVoice(locales.VoiceAddLine(), func(ctx context.Context) (func(), error) {
				start, end := time.Duration(cue.StartMs)*time.Millisecond, time.Duration(cue.EndMs)*time.Millisecond
				return a.addReferenceVoice(ctx, id, source, start, end, locales.VoiceLineName(number), subtitle.SourceText(cue))
			})
		}))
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
func (a *NativeApp) voiceInspector() {
	p := &a.production
	n := p.node(p.voiceNode)
	inspectorBlock(locales.StudioVoiceSettings(), nil, func() {
		a.speechControls(n)
	})
	inspectorBlock(locales.StudioOutput(), nil, func() {
		a.outputFolder()
		if path, info, ok := p.dubResult(n); ok {
			ui.Row().Style(style.Gap(em(8)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				icon("audio-lines").Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				elidedText(filepath.Base(path)).Style(style.Grow(1), style.MinWidth(0)).Tooltip(path)
				metaPill(locales.StudioRendered(), pillSuccess)
			})
			ui.Row().Style(style.Gap(em(8))).Children(func() {
				iconButton(locales.StudioPlayResult(), "play").Style(style.Grow(1)).OnClick(viewAction(func() { a.showSource(n.ID, path, info) }))
				iconButton(locales.StudioDubToTimeline(), "arrow-down-to-line").Style(style.Grow(1)).OnClick(viewAction(func() { a.placeDub(path, info) }))
			})
		}
		quietIconButton(locales.StudioNodes(), "route").Style(style.Justify(style.Start)).OnClick(viewAction(func() { p.closeMonitor(); p.selectNode(n.ID); a.studioPage = 3 }))
	})
}

// outputFolder is the workspaces' one destination row: the folder in use,
// or the media's folder it falls back to.
func (a *NativeApp) outputFolder() {
	p := &a.production
	pathRow(p.graph.OutputDir, locales.RecognitionBesideMedia(), false, true, func() {
		a.runEdit(locales.RecognitionChooseFolder(), func(context.Context) (func(), error) {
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
	tx := locales.NodePortText()
	out := v
	var in []string
	switch n.Kind {
	case "text", "script", "director":
		in, out = []string{tx}, tx
	case "image":
		in, out = []string{tx, v}, v
	case "subtitles":
		out = s
	case "speak":
		in, out = []string{tx}, a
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

func (a *NativeApp) addStudioNode(kind string) {
	p := &a.production
	p.pushGraphUndo(locales.StudioAdd())
	p.add(kind)
	if kind == "dub" || kind == "speak" {
		p.node(p.selected).Model = a.speechModels.preferred
	}
	if kind == "image" {
		n := p.node(p.selected)
		n.Aspect = "16:9"
		n.DurationMs = 4000
	}
}

// kindGlyph is the icon and tint of a node kind's group, the same groups
// as the node library.
func kindGlyph(kind string, look studio) (string, style.Color) {
	switch kind {
	case "text", "script":
		return "scroll-text", look.trackRose
	case "director":
		return "route", look.violet
	case "image":
		return "palette", look.trackAmber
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
func kindInk(tint style.Color, t *ui.Theme) style.Color {
	if t.Dark {
		return tint.Mix(style.Hex("#FFFFFF"), 0.5)
	}
	return tint.Mix(t.Text, 0.15)
}

// floatingBar is a small control bar floating over a canvas.
func floatingBar() ui.Element {
	look := studioColors()
	return ui.Row().Style(style.Gap(em(2)), style.Padding(em(4)), style.Radius(em(10)), style.Background(look.panel), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center))
}
