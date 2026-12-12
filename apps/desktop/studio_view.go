package main

import (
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
		n.Clips = slices.Clone(n.Clips)
		n.Inputs = slices.Clone(n.Inputs)
		n.Gains = slices.Clone(n.Gains)
		n.Voices = maps.Clone(n.Voices)
		n.Roles = maps.Clone(n.Roles)
		n.Speakers = maps.Clone(n.Speakers)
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
	return ui.Column(c).Fill().Background(look.panel).Radius(em(c, 10)).MinWidth(0).MinHeight(0).Clip().Children(body)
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

func (a *NativeApp) productionCommands(c *ui.Context) {
	ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).Shrink(0).Children(func() {
		for _, b := range []struct {
			action, label, img string
			project            bool
		}{
			{"load", locales.StudioLoad(), "folder-open", true}, {"save", locales.StudioSave(), "save", true}, {"import", locales.StudioImport(), "arrow-down-to-line", false}, {"export", locales.StudioExport(), "arrow-up-to-line", false},
		} {
			toolIcon(c, b.label, b.img).Size(em(c, 36), em(c, 36)).Disabled(a.busy || b.project && a.store == nil).OnClick(func() { a.workflowFile(b.action) })
		}
	})
}

func (a *NativeApp) productionAction(c *ui.Context) {
	p := &a.production
	ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Shrink(0).Children(func() {
		if a.studioPage >= 3 {
			iconButton(c, locales.StudioCheck(), "list-checks").Disabled(a.busy).OnClick(func() { a.executeProduction(false) })
		}
		run, glyph := locales.StudioRun(), "play"
		switch a.studioPage {
		case 1:
			run, glyph = locales.StudioGenerate(), "clapperboard"
		case 2:
			run, glyph = kindLabel(p.node(p.voiceNode).Kind), "audio-lines"
		case 4:
			run, glyph = locales.StudioExportTargets(), "file-down"
		}
		primaryIconButton(c, run, glyph).MinHeight(em(c, 36)).Disabled(a.busy).OnClick(func() { a.executeProduction(true) })
	})
}

func (a *NativeApp) productionView(c *ui.Context, look studio) {
	p := &a.production
	w, h := c.Size()
	gap := em(c, 8)
	page := a.studioPage
	prefs := &a.settings.StudioPanes[page-1]
	side := max(em(c, 256), min(em(c, 352), w*.22))
	leftDefault := [...]float32{0, min(w*.24, em(c, 392)), min(w*.30, em(c, 480)), min(w*.17, em(c, 232)), side}[page]
	leftMin := em(c, [...]float32{0, 224, 288, 180, 196}[page])
	middleMin, rightMin := em(c, 320), em(c, 256)
	hideLibrary := page == 3 && w < em(c, 1200)
	if hideLibrary {
		leftMin, leftDefault, middleMin = -gap, -gap, em(c, 448)
	}
	inner := w - 4*gap
	height := h - em(c, toolbarSize+32) - workspaceBarHeight(c) - 2 - gap
	// Only write on a divider gesture. Temporary viewport limits never
	// replace the preferred sizes, and the two sidebars stay independent.
	size := func(saved, fallback, room, floor, ceiling float32) float32 {
		if saved > 0 {
			fallback = saved * room
		}
		return min(max(floor, fallback), max(floor, ceiling))
	}
	left := size(prefs.Left, leftDefault, w, leftMin, inner-middleMin-rightMin)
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
		bottomMin, bottomDefault = em(c, 92), em(c, 140)
		if h < em(c, 760) {
			bottomDefault = em(c, 100)
		}
		a.prepareWave()
	}
	bottom := size(prefs.Bottom, bottomDefault, height, bottomMin, height-gap-em(c, 208))
	leftPane := func() {
		studioPane(c, look, func() {
			switch page {
			case 1:
				a.assetPool(c, look)
			case 2:
				a.dialogueView(c, look)
			case 3:
				a.nodeLibrary(c)
			case 4:
				a.deliveryTargets(c, look)
			}
		})
	}
	center := func() {
		width := inner - left - right
		if page == 3 {
			studioPane(c, look, func() { a.graphView(c, width, height-em(c, 52)) })
		} else {
			a.monitor(c, look, width, page < 3 && height-bottom-gap < em(c, 360))
		}
	}
	inspector := func() {
		studioPane(c, look, func() {
			switch a.studioPage {
			case 1:
				studioScroll(c, func() { a.clipInspector(c) })
			case 2:
				studioScroll(c, func() { a.voiceInspector(c) })
			case 3:
				opts := make([]option, 0, len(p.graph.Nodes))
				for _, n := range p.graph.Nodes {
					opts = append(opts, option{n.ID, kindLabel(n.Kind) + "  " + n.ID})
				}
				studioScroll(c.Key(p.selected), func() {
					if n := p.node(p.selected); n != nil {
						a.nodeInspector(c, n, opts)
					}
					separator(c).Height(1)
					a.outputControls(c, opts)
				})
			case 4:
				studioScroll(c, func() {
					studioHeading(c, locales.StudioDestination(), "file-down")
					a.outputControls(c, nil)
					separator(c).Height(1)
					a.planView(c)
					if len(p.files) > 0 {
						studioHeading(c, locales.StudioResults(), "folder-open")
						for _, n := range p.graph.Nodes {
							if path := p.files[n.ID]; path != "" && n.Kind != "media" && n.Kind != "subtitles" {
								if info, ok := p.resultInfo[n.ID]; ok {
									iconButton(c, filepath.Base(path), "play").OnClick(func() { a.showStudioMedia(n.ID, path, info) })
								} else {
									elidedText(c, filepath.Base(path)).Tooltip(path)
								}
							}
						}
					}
				})
			}
		})
	}
	main := func() {
		ui.Split(c, &right, center, inspector).SplitSecond().SplitGap(gap).SplitReset(side).
			SplitLimits(ui.SplitLimits{FirstMin: middleMin, SecondMin: rightMin}).Fill().
			OnChange(func() { save(&prefs.Right, right, w, side) })
	}
	top := func() {
		if hideLibrary {
			main()
			return
		}
		ui.Split(c, &left, leftPane, main).SplitGap(gap).SplitReset(leftDefault).
			SplitLimits(ui.SplitLimits{FirstMin: leftMin, SecondMin: middleMin + right + gap}).Fill().
			OnChange(func() { save(&prefs.Left, left, w, leftDefault) })
	}
	ui.Column(c.Key(page)).Grow(1).MinHeight(0).Padding(gap, gap, 0, gap).Children(func() {
		if page != 1 && (page != 2 || len(p.peaks) == 0) {
			top()
			return
		}
		ui.SplitVertical(c, &bottom, top, func() {
			if page == 1 {
				a.sequenceView(c, look, w, h, bottom)
			} else {
				a.voiceStrip(c, look)
			}
		}).SplitSecond().SplitGap(gap).SplitReset(bottomDefault).
			SplitLimits(ui.SplitLimits{FirstMin: em(c, 208), SecondMin: bottomMin}).Fill().
			OnChange(func() { save(&prefs.Bottom, bottom, height, bottomDefault) })
	})
}

func (p *productionState) closeMonitor() {
	if p.proxyCancel != nil {
		p.proxyCancel()
		p.proxyCancel = nil
	}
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
	p.releaseProxy()
}

// In a multi-output delivery the last selected result is the user's
// most recent choice, not necessarily the first intermediate timeline.
func (a *NativeApp) previewTargets(ids []string) {
	p := &a.production
	for _, id := range slices.Backward(ids) {
		if info, ok := p.resultInfo[id]; ok && p.files[id] != "" {
			a.showStudioMedia(id, p.files[id], info)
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
		if info, ok := p.resultInfo[seq.ID]; ok {
			a.showStudioMedia(seq.ID, p.files[seq.ID], info)
		}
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

func (a *NativeApp) monitor(c *ui.Context, look studio, width float32, short bool) {
	p := &a.production
	studioPane(c, look, func() {
		if _, h := c.Size(); (short || h < em(c, 760)) && p.monitorPlayer == nil && p.proxyCancel == nil {
			a.playerSurface(c)
			if a.playerCodec == nil {
				a.compactTransport(c, width)
			}
			return
		}
		ui.Row(c).Height(em(c, 40)).Shrink(0).PaddingX(em(c, 16)).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
			if p.proxyCancel != nil {
				studioHeading(c, locales.StudioPreviewBuilding(), "clapperboard")
			} else if p.monitorPlayer != nil {
				toolIcon(c, locales.StudioMonitor(), "skip-back").OnClick(p.closeMonitor)
				if p.proxyDir != "" {
					muted(c, locales.StudioPreview())
				} else {
					elidedText(c, filepath.Base(p.monitorPath)).Grow(1).MinWidth(0).Tooltip(p.monitorPath)
				}
			} else {
				studioHeading(c, locales.StudioMonitor(), "eye")
			}
		})
		if m := p.monitorPlayer; m != nil {
			ui.Column(c).Grow(1).MinHeight(0).Background(ui.RGB(0, 0, 0)).Center().Children(func() {
				if m.video != nil {
					ui.Video(c, m.video).Fill().Fit(ui.Contain)
				} else {
					icon(c, "audio-lines").Size(em(c, 36), em(c, 36)).TextColor(ui.RGB(230, 230, 230))
				}
			})
			if err := m.Err(); err != nil {
				ui.Text(c, err.Error()).TextColor(c.Theme().Danger)
			}
			ui.Row(c).Height(em(c, 52)).Shrink(0).PaddingX(em(c, 12)).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
				label, img := locales.PlayerPlay(), "play"
				if m.Playing() {
					label, img = locales.PlayerPause(), "pause"
				}
				toolIcon(c, label, img).OnClick(p.toggleMonitor)
				pos := m.Position().Seconds()
				muted(c, stamp(pos)).FontFeatures("tnum")
				lobeSlider(c, &pos, 0, max(.001, m.Duration().Seconds())).Label(locales.PlayerPosition()).Grow(1).MinWidth(0).OnChange(func() { m.Seek(time.Duration(pos * float64(time.Second))) })
			})
			if !m.Ready() || m.Playing() {
				c.After(33 * time.Millisecond)
			}
			return
		}
		ui.Column(c).Grow(1).MinHeight(0).Children(func() { a.playerViewAtWidth(c, width) })
	}).Role(ui.RoleGroup).Label(locales.StudioMonitor())
}

func (a *NativeApp) outputControls(c *ui.Context, opts []option) {
	p := &a.production
	if len(opts) > 0 {
		muted(c, locales.StudioTarget())
		target := p.graph.Targets[0]
		if idSelect(c, &target, opts).Label(locales.StudioTarget()).Disabled(a.busy).Changed() {
			p.graph.Targets = []string{target}
		}
	}
	a.studioPath(c, &p.graph.OutputDir, true)
	if slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool { return n.Kind == "translate" }) {
		lobeCheckbox(c, &p.paid, locales.StudioPaid()).Disabled(a.busy)
	}
}

func (a *NativeApp) deliveryTargets(c *ui.Context, look studio) {
	p := &a.production
	studioScroll(c, func() {
		studioHeading(c, locales.StudioTarget(), "list-checks")
		for _, n := range p.graph.Nodes {
			if n.Kind == "media" || n.Kind == "subtitles" {
				continue
			}
			checked := slices.Contains(p.graph.Targets, n.ID)
			row := ui.Column(c.Key(n.ID)).Gap(em(c, 6)).Radius(em(c, 6)).Padding(em(c, 12))
			if checked {
				row.Background(look.selected)
			}
			row.Children(func() {
				if lobeCheckbox(c, &checked, kindLabel(n.Kind)).Disabled(a.busy || checked && len(p.graph.Targets) == 1).Changed() {
					p.graph.Targets = slices.DeleteFunc(p.graph.Targets, func(id string) bool {
						source := p.node(id)
						return id == n.ID || source == nil || source.Kind == "media" || source.Kind == "subtitles"
					})
					if checked {
						p.graph.Targets = append(p.graph.Targets, n.ID)
					}
				}
				elidedText(c, n.ID).TextColor(c.Theme().TextMuted).FontSize(em(c, captionSize))
			})
		}
	})
}

func (a *NativeApp) planView(c *ui.Context) {
	p := &a.production
	studioHeading(c, locales.StudioPlan(), "route")
	// Display structural dependencies even before a subtitle snapshot exists.
	seen := map[string]bool{}
	var visit func(string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		n := p.node(id)
		if n == nil {
			ui.Text(c, locales.StudioConnect()).TextColor(c.Theme().Danger)
			return
		}
		for _, input := range n.Inputs {
			visit(input)
		}
		ui.Row(c.Key(id)).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
			lobeQuietButton(c, kindLabel(n.Kind)).OnClick(func() { p.closeMonitor(); p.selectNode(id); a.studioPage = 3 })
			elidedText(c, id).TextColor(c.Theme().TextMuted).MinWidth(0)
		})
	}
	for _, target := range p.graph.Targets {
		visit(target)
	}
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

func (a *NativeApp) dialogueView(c *ui.Context, look studio) {
	p := &a.production
	n := p.node(p.voiceNode)
	if n.Kind == "speak" {
		ui.Column(c).Fill().Padding(em(c, 16)).Gap(em(c, 16)).Children(func() {
			studioHeading(c, locales.StudioText(), "scroll-text")
			lobeTextArea(c, &n.Text).Grow(1).Label(locales.StudioText()).Placeholder(locales.StudioText()).Disabled(a.busy)
		})
		return
	}
	lines := p.lines
	ui.Row(c).Padding(em(c, 16)).AlignItems(ui.Center).Gap(em(c, 12)).Children(func() {
		studioHeading(c, locales.StudioLines(), "scroll-text")
		muted(c, strconv.Itoa(len(lines)))
		if len(lines) > 0 {
			ui.Box(c).Grow(1)
			iconButton(c, locales.StudioAudition(), "play").Disabled(a.busy).OnClick(func() {
				line := lines[p.line]
				a.previewVoice(*n, line.Text, n.voiceForRole(strconv.Itoa(line.Position), singleRole(line)))
			})
		}
	})
	if len(lines) == 0 {
		muted(c, locales.StudioNoLines()).Padding(em(c, 16))
		return
	}
	ui.Column(c).Grow(1).MinHeight(0).PaddingX(em(c, 8)).Children(func() {
		ui.List(c, &p.dialogue, len(lines), func(i int) {
			line := lines[i]
			row := ui.Column(c.Key(i)).Padding(em(c, 12)).Gap(em(c, 6)).Radius(em(c, 6)).Role(ui.RoleButton).Focusable().Label(line.Text).Cursor(ui.CursorPointer)
			if p.line == i {
				row.Background(look.selected)
			} else if row.Hovered() {
				row.Background(c.Theme().SurfaceHover)
			}
			row.OnClick(func() {
				p.line = i
				if p.monitorPlayer != nil {
					p.monitorPlayer.Seek(time.Duration(line.StartMs) * time.Millisecond)
				} else if a.playbackAvailable() {
					a.seekPlayback(float64(a.activeDocument().Cues[line.Position-1].StartMs) / 1000)
				}
			})
			row.Children(func() {
				muted(c, fmt.Sprintf("%02d    %s   –   %s", i+1, timeline.Clock(time.Duration(line.StartMs)*time.Millisecond), timeline.Clock(time.Duration(line.EndMs)*time.Millisecond))).FontFeatures("tnum")
				if name := subtitle.SpeakerLabel(line, a.activeDocument().Speakers); name != "" {
					elidedText(c, name).FontWeight(600)
				}
				ui.Text(c, line.Text).Wrap()
			})
		}).Grow(1).MinHeight(0)
	})
}

func (a *NativeApp) voiceField(c *ui.Context, model string, value *string, label string) ui.Element {
	p := &a.production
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
	models := []option{{qwenLarge, "Qwen3-TTS 1.7B · ComfyUI"}, {qwenSmall, "Qwen3-TTS 0.6B · ComfyUI"}, {mossModel, "MOSS-TTS-Nano · CPU"}, {"windows", locales.StudioSystemVoice()}}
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
	ui.Row(c).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
		muted(c, locales.StudioSpeaker())
		a.voiceField(c.Key(model), model, &n.Voice, locales.StudioSpeaker()).MinWidth(0).Grow(1)
	})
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
	ui.Row(c).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
		muted(c, locales.StudioRate()).Shrink(0)
		rate := float64(n.Rate)
		lobeNumberInput(c, &rate, -10, 10, 1, a.busy, func() { n.Rate = int(rate) }).Label(locales.StudioRate()).Grow(1).MinWidth(0)
	})
	if n.Kind == "speak" {
		iconButton(c, locales.StudioVoicePreview(), "play").Disabled(a.busy || strings.TrimSpace(n.Text) == "").OnClick(func() { a.previewVoice(*n, n.Text, n.Voice) })
	}
}

func (a *NativeApp) voiceInspector(c *ui.Context) {
	p := &a.production
	if _, h := c.Size(); h >= em(c, 760) {
		studioHeading(c, locales.StudioVoice(), "audio-lines")
	}
	var choices []option
	for _, n := range p.graph.Nodes {
		if n.Kind == "dub" || n.Kind == "speak" {
			choices = append(choices, option{n.ID, kindLabel(n.Kind) + "  " + n.ID})
		}
	}
	if idSelect(c, &p.voiceNode, choices).Label(locales.StudioVoice()).Disabled(a.busy).Changed() {
		p.closeMonitor()
		return
	}
	n := p.node(p.voiceNode)
	a.speechControls(c, n)
	if n.Kind == "dub" && p.line < len(p.lines) {
		line := p.lines[p.line]
		key := strconv.Itoa(line.Position)
		role := singleRole(line)
		if role != "" {
			name := subtitle.SpeakerLabel(line, a.activeDocument().Speakers)
			if name == "" {
				name = role
			}
			voice := n.Roles[role]
			elidedText(c, name)
			if a.voiceField(c.Key(role), n.Model, &voice, name).Changed() {
				if n.Roles == nil {
					n.Roles = map[string]string{}
				}
				if voice == "" {
					delete(n.Roles, role)
				} else {
					n.Roles[role] = voice
				}
			}
		}
		voice := n.Voices[key]
		muted(c, locales.StudioOverride()+"  "+strconv.Itoa(p.line+1))
		if a.voiceField(c.Key(key), n.Model, &voice, locales.StudioOverride()).Changed() {
			if n.Voices == nil {
				n.Voices = map[string]string{}
			}
			if voice == "" {
				delete(n.Voices, key)
			} else {
				n.Voices[key] = voice
			}
		}
	}
	separator(c).Height(1)
	muted(c, locales.StudioFolder())
	a.studioPath(c, &p.graph.OutputDir, true)
	quietIconButton(c, locales.StudioNodes(), "route").OnClick(func() { p.closeMonitor(); p.selectNode(n.ID); a.studioPage = 3 })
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
	studioScroll(c, func() {
		studioHeading(c, locales.StudioAdd(), "route")
		for _, group := range []struct {
			icon  string
			kinds []string
		}{
			{"folder-open", []string{"media", "subtitles"}},
			{"languages", []string{"transcribe", "translate", "project"}},
			{"clapperboard", []string{"sequence", "autocut", "edit", "story", "overlay"}},
			{"audio-lines", []string{"speak", "dub", "mix", "soundtrack"}},
			{"file-down", []string{"compose"}},
		} {
			ui.Column(c.Key(group.icon)).Gap(em(c, 4)).Children(func() {
				for _, kind := range group.kinds {
					quietIconButton(c.Key(kind), kindLabel(kind), group.icon).Justify(ui.Start).MinHeight(em(c, 36)).
						Disabled(a.busy || len(p.graph.Nodes) >= 512).OnClick(func() { a.addStudioNode(kind) })
				}
			})
		}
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
		fit := max(.25, min(1.5, (w-48)/(x2-x), (h-48)/(y2-y)))
		// Match the native rasterizer's pixel grid at the initial zoom.
		z := float32(math.Floor(float64(fit)*16) / 16)
		p.canvas.SetView(float32(int((w-(x+x2)*z)/2)), float32(int((h-(y+y2)*z)/2)), z)
		p.fitted = true
	}
	ui.Row(c).AlignItems(ui.Center).Height(em(c, 52)).PaddingX(em(c, 12)).Gap(em(c, 8)).Children(func() {
		if width, _ := c.Size(); width < em(c, 1200) {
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
		if w > em(c, 740) {
			muted(c, locales.StudioGraphHint())
		}
		muted(c, fmt.Sprintf("%.0f%%", 100*p.canvas.Zoom())).Width(em(c, 50))
		toolIcon(c, locales.StudioFit(), "maximize").OnClick(func() { p.fitted = false })
	})
	if len(g.Nodes) != len(p.graph.Nodes) {
		g = p.canvasGraph()
	}
	prev := slices.Clone(g.Links)
	canvas := nodegraph.View(c, &p.canvas, &g, func(v *nodegraph.Node[string]) {
		n := p.node(v.Data)
		label := n.ID
		if n.Path != "" {
			label = filepath.Base(n.Path)
		} else if n.Kind == "sequence" {
			var end int64
			for _, clip := range n.Clips {
				end = max(end, clip.Start+clip.Length)
			}
			label += fmt.Sprintf("   %s  %d   %s", locales.StudioClip(), len(n.Clips), timeline.Clock(time.Duration(end)*time.Millisecond))
		} else if n.Kind == "subtitles" {
			label += fmt.Sprintf("   %s  %d", locales.StudioLines(), len(a.activeDocument().Cues))
		} else if n.neuralSpeech() {
			label = n.Model
			if n.Voice != "" {
				label += "   " + n.Voice
			}
		} else if n.Voice != "" {
			label += "   " + n.Voice
		}
		elidedText(c, label).FontSize(em(c, 13)).TextColor(c.Theme().TextMuted).Tooltip(label)
	}).Grow(1).MinHeight(0)
	p.applyCanvas(g, canvas.Changed() || !slices.Equal(prev, g.Links))
}
