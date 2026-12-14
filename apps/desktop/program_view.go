package main

import (
	"context"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
	"github.com/xingkaixin/mygo-native-ui/ui/waveform"
)

// programInput resolves the placed clips to their files, and the size the
// monitor composes at: the export's frame at the chosen preview resolution.
func (p *productionState) programInput(preview string) ([]programClip, int, int) {
	clips, w, h := p.programSources()
	if n := p.node(p.sequence); n != nil {
		w, h = sequenceFrame(n.Aspect, w, h)
	}
	w, h = previewFrame(preview, w, h)
	return clips, w, h
}

// Preview resolutions, as editors' playback resolution: the full frame, a
// half or a quarter of it; auto is the full frame up to 1080p, as sharp as
// the translation player on an HD screen without decoding 4K for it.
const (
	previewAuto    = ""
	previewFull    = "full"
	previewHalf    = "half"
	previewQuarter = "quarter"
)

func previewResolutions() []option {
	return []option{{previewAuto, locales.StudioPreviewAuto()}, {previewFull, locales.StudioPreviewFull()}, {previewHalf, locales.StudioPreviewHalf()}, {previewQuarter, locales.StudioPreviewQuarter()}}
}

// previewFrame is the even-sized frame the monitor composes a w×h frame at.
func previewFrame(preview string, w, h int) (int, int) {
	scale := 1.0
	switch preview {
	case previewFull:
	case previewHalf:
		scale = .5
	case previewQuarter:
		scale = .25
	default:
		scale = min(1, 1920/float64(max(w, h)), 1080/float64(min(w, h)))
	}
	return max(2, int(float64(w)*scale)/2*2), max(2, int(float64(h)*scale)/2*2)
}

// programSources resolves the placed media clips to their files, and V1's
// frame size.
func (p *productionState) programSources() ([]programClip, int, int) {
	var clips []programClip
	var w, h int
	for _, c := range p.clips {
		track := c.Track - laneMedia
		m := p.source(c.Input)
		if c.Input < 0 || m == nil || m.path == "" || m.length <= 0 || !m.canPlace(track) {
			continue
		}
		clips = append(clips, programClip{path: m.path, track: track, start: c.Start, in: c.In, length: c.Length, gain: c.Gain})
		if track < 2 && (w == 0 || track == 1) {
			for _, s := range m.info.Streams {
				if s.CodecType == "video" && s.Disposition.AttachedPic == 0 && s.Width > 0 && s.Height > 0 {
					w, h = s.Width, s.Height
					break
				}
			}
		}
	}
	if w == 0 {
		w, h = 1280, 720
	}
	return clips, w, h
}

// syncProgram rebuilds the monitor whenever the edit changes, keeping the
// playhead and whether it played. A drag in progress is not an edit yet.
func (a *NativeApp) syncProgram() {
	p := &a.production
	if p.edit.Dragging() || a.ffmpeg == "" {
		return
	}
	clips, w, h := p.programInput(a.settings.ProgramPreview)
	if len(clips) == 0 {
		p.closeProgram()
		return
	}
	look := ""
	fps := frameRate(sequenceFPS(0))
	if n := p.node(p.sequence); n != nil {
		look = n.Look
		fps = frameRate(sequenceFPS(n.FPS))
	}
	if p.program != nil && p.program.same(clips, w, h, look, fps) {
		p.program.SetVolume(a.audibleVolume()/100, a.settings.Muted)
		return
	}
	wake := func() {}
	if a.win != nil {
		wake = a.win.Invalidate
	}
	old, playing := p.program, false
	p.program = newProgramMonitor(a.ffmpeg, clips, w, h, fps, wake)
	p.program.look = look
	_, p.program.sourceW, p.program.sourceH = p.programSources()
	if old != nil {
		playing = old.Playing()
		p.program.adopt(old)
		old.Close()
	}
	p.programRev++
	p.program.SetVolume(a.audibleVolume()/100, a.settings.Muted)
	p.program.Seek(p.playhead)
	if playing {
		p.program.Play()
	}
	wake()
}

func (p *productionState) closeProgram() {
	if p.program != nil {
		p.program.Close()
		p.program = nil
	}
}

// visibleProgram is the program monitor this page offers, if any: the
// edit and delivery pages, and dubbing a line list cut by the timeline.
func (a *NativeApp) visibleProgram() *programMonitor {
	p := &a.production
	switch a.studioPage {
	case 1, 4:
		return p.program
	case 2:
		if n := p.node(p.voiceNode); n != nil && n.Kind == "dub" && len(n.Inputs) == 2 && n.Inputs[1] == p.sequence {
			return p.program
		}
	}
	return nil
}

func (a *NativeApp) showsProgram() bool {
	return a.visibleProgram() != nil && a.production.monitorMode == 0
}

func (a *NativeApp) toggleProgram() {
	p := &a.production
	if p.program == nil {
		return
	}
	if p.monitorMode != 0 {
		p.monitorMode = 0
		p.closeMonitor()
	}
	a.pausePlayback()
	p.program.Toggle()
}

func (a *NativeApp) seekProgram(d time.Duration) {
	p := &a.production
	if p.program == nil {
		return
	}
	d = max(0, min(d, p.program.Duration()))
	p.program.Seek(d)
	p.playhead = d
}

// showSource opens a source or a rendered file in the monitor's source view.
func (a *NativeApp) showSource(id, path string, info media.Info) {
	p := &a.production
	if p.program != nil {
		p.program.Pause()
	}
	a.showStudioMedia(id, path, info)
	p.monitorMode = 1
}

func (a *NativeApp) monitor(c *ui.Context, look studio, width float32) {
	p := &a.production
	program := a.visibleProgram()
	mode := p.monitorMode
	if program == nil {
		mode = 1
	}
	split := program != nil && p.splitMonitor && width >= em(c, 640)
	studioPane(c, look, func() {
		ui.Row(c).Height(em(c, headerSize)).Shrink(0).PaddingX(em(c, 14)).AlignItems(ui.Center).Gap(em(c, 12)).InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
			switch {
			case split:
				studioHeading(c, locales.StudioMonitor(), "eye")
			case program != nil:
				before := p.monitorMode
				lobeTabs(c, &p.monitorMode, locales.StudioProgram(), locales.StudioSourceView()).Label(locales.StudioMonitor())
				if p.monitorMode != before {
					if p.monitorMode == 0 {
						p.closeMonitor()
						a.pausePlayback()
					} else {
						program.Pause()
						a.openSourceMonitor()
					}
				}
			default:
				studioHeading(c, locales.StudioSourceView(), "eye")
			}
			ui.Box(c).Grow(1)
			if !split && mode == 1 && p.monitorPlayer != nil {
				elidedText(c, filepath.Base(p.monitorPath)).MinWidth(0).Shrink(1).Tooltip(p.monitorPath)
			}
			if program != nil && (split || mode == 0) {
				// The choice names itself: "Auto" alone does not say what it sets.
				if width >= em(c, 560) {
					muted(c, locales.StudioPreviewQuality()).FontSize(em(c, captionSize)).SingleLine().Shrink(0).IgnoreInput(true)
				}
				idSelect(c, &a.settings.ProgramPreview, previewResolutions()).Width(em(c, 92)).Shrink(0).
					Label(locales.StudioPreviewQuality()).Tooltip(locales.StudioPreviewQuality() + "\n" + locales.StudioPreviewHint()).OnChange(func() {
					a.saveSettings()
					a.syncProgram()
				})
			}
			if program != nil && width >= em(c, 640) {
				label := locales.StudioSplitView()
				if p.splitMonitor {
					label = locales.StudioSingleView()
				}
				b := toolIcon(c, label, "columns-2").OnClick(func() {
					p.splitMonitor = !p.splitMonitor
					if p.splitMonitor {
						a.openSourceMonitor()
					}
				})
				if p.splitMonitor {
					b.Background(look.selected).TextColor(navigationInk(c.Theme()))
				}
			}
		})
		switch {
		case split:
			// Source and timeline side by side, as an editor's two viewers:
			// each with its own name, picture, transport and match frame.
			// The line between them moves, and the share is remembered.
			share := float32(a.settings.MonitorSplit * 100)
			if share <= 0 || share >= 100 {
				share = 50
			}
			sourceW := (width - 1) * share / 100
			normal := c.Theme()
			quiet := splitTheme(c, normal)
			viewer := func(body func()) func() {
				return func() { ui.Themed(c, normal).Fill().Background(ui.Transparent).Children(body) }
			}
			ui.Themed(c, &quiet).Grow(1).MinHeight(0).MinWidth(0).Background(ui.Transparent).Children(func() {
				ui.SplitPercent(c, &share, viewer(func() {
					source := ""
					if p.monitorPath != "" {
						source = filepath.Base(p.monitorPath)
					} else if a.mediaPath != "" {
						source = filepath.Base(a.mediaPath)
					}
					monitorCaption(c, locales.StudioSourceView(), source, func() {
						_, reason := p.playheadClip()
						syncButton(c, locales.StudioSyncSource(), reason).OnClick(a.syncSourceToTimeline)
					})
					a.sourceSurface(c, sourceW)
				}), viewer(func() {
					monitorCaption(c, locales.StudioProgram(), a.sequenceMeta(), func() {
						_, reason := a.sourcePlacement()
						syncButton(c, locales.StudioSyncTimeline(), reason).OnClick(a.syncTimelineToSource)
					})
					a.programSurface(c, width-1-sourceW, program)
				})).SplitReset(50).SplitLimits(ui.SplitLimits{FirstMin: em(c, 240), SecondMin: em(c, 240)}).Fill().OnChange(func() {
					a.settings.MonitorSplit = float64(share) / 100
					if share == 50 {
						a.settings.MonitorSplit = 0
					}
					a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
				})
			})
		case mode == 0:
			a.programSurface(c, width, program)
		default:
			a.sourceSurface(c, width)
		}
	}).Role(ui.RoleGroup).Label(locales.StudioMonitor())
}

// monitorCaption names one of two viewers, with what it shows and the
// action that brings it to the other viewer's frame.
func monitorCaption(c *ui.Context, name, detail string, action func()) {
	ui.Row(c).Height(em(c, 34)).Shrink(0).Padding(0, em(c, 6), 0, em(c, 14)).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
		ui.Text(c, name).FontSize(em(c, captionSize)).FontWeight(600).SingleLine().Shrink(0)
		elidedText(c, detail).FontSize(em(c, captionSize)).TextColor(c.Theme().TextMuted).MinWidth(0).Grow(1).Tooltip(detail)
		action()
	})
}

// syncButton is a viewer's match-frame action, unavailable with its reason.
func syncButton(c *ui.Context, label, reason string) ui.Element {
	b := toolIcon(c, label, "locate-fixed").Size(em(c, 28), em(c, 28)).Shrink(0).Disabled(reason != "")
	if reason != "" {
		b.Tooltip(label + "\n" + reason)
	}
	return b
}

// playheadClip is the placed clip the timeline shows at the playhead: the
// top picture, else a sound, as an editor's match frame takes it. reason
// says why there is none.
func (p *productionState) playheadClip() (timeline.Clip, string) {
	best := -1
	for i, cl := range p.clips {
		if cl.Input < 0 || cl.Track < laneMedia || p.source(cl.Input) == nil || p.playhead < cl.Start || p.playhead >= cl.End() {
			continue
		}
		if best < 0 || cl.Track < p.clips[best].Track {
			best = i
		}
	}
	if best < 0 {
		return timeline.Clip{}, locales.StudioSyncNoClip()
	}
	return p.clips[best], ""
}

// sourceFrame is the file and the time the source viewer shows: the chosen
// asset, or the workbench's own player.
func (a *NativeApp) sourceFrame() (string, time.Duration, bool) {
	if m := a.production.monitorPlayer; m != nil {
		return a.production.monitorPath, m.Position(), true
	}
	if a.mediaPath != "" && a.player != nil {
		return a.mediaPath, a.player.Position(), true
	}
	return "", 0, false
}

// sourcePlacement is where the timeline shows the source viewer's frame:
// in the clip of that file nearest the playhead. reason says why it does
// not show it.
func (a *NativeApp) sourcePlacement() (time.Duration, string) {
	p := &a.production
	path, at, ok := a.sourceFrame()
	found, best := false, time.Duration(0)
	for _, cl := range p.clips {
		m := p.source(cl.Input)
		if !ok || cl.Input < 0 || cl.Track < laneMedia || m == nil || !samePath(m.path, path) || at < cl.In || at >= cl.In+cl.Length {
			continue
		}
		t := cl.Start + at - cl.In
		if !found || (t-p.playhead).Abs() < (best-p.playhead).Abs() {
			found, best = true, t
		}
	}
	if !found {
		return 0, locales.StudioSyncNotPlaced()
	}
	return best, ""
}

func samePath(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

// syncSourceToTimeline opens the source of the clip at the playhead in the
// source viewer, at the same frame, paused (match frame).
func (a *NativeApp) syncSourceToTimeline() {
	p := &a.production
	cl, reason := p.playheadClip()
	if reason != "" {
		return
	}
	id := p.node(p.sequence).Inputs[cl.Input]
	m := p.assets[id]
	at := cl.In + p.playhead - cl.Start
	if p.program != nil {
		p.program.Pause()
	}
	if p.monitorPlayer == nil || !samePath(p.monitorPath, m.path) {
		a.showStudioMedia(id, m.path, m.info)
	}
	p.assetID = id
	if v := p.monitorPlayer; v != nil {
		v.Pause()
		v.Seek(at)
	} else {
		a.pausePlayback()
		a.seekPlayback(at.Seconds())
	}
}

// syncTimelineToSource moves the playhead to where the timeline shows the
// source viewer's frame, paused (reverse match frame).
func (a *NativeApp) syncTimelineToSource() {
	p := &a.production
	t, reason := a.sourcePlacement()
	if reason != "" || p.program == nil {
		return
	}
	if v := p.monitorPlayer; v != nil {
		v.Pause()
	} else {
		a.pausePlayback()
	}
	p.program.Pause()
	a.seekProgram(t)
	p.edit.Reveal(t)
}

// openSourceMonitor shows the chosen asset in the source viewer.
func (a *NativeApp) openSourceMonitor() {
	p := &a.production
	if m := p.assets[p.assetID]; p.monitorPlayer == nil && m != nil && m.length > 0 {
		a.showStudioMedia(p.assetID, m.path, m.info)
	}
}

// programSurface is the timeline viewer: the composed frame, with its
// titles and captions drawn over it by the export's own script.
func (a *NativeApp) programSurface(c *ui.Context, width float32, program *programMonitor) {
	bitmap := program.Present(c)
	overlay := a.overlayFrame(program.w, program.h, program.Position())
	surface := ui.Box(c).Grow(1).MinHeight(0).Background(ui.RGB(0, 0, 0)).Clip().Role(ui.RoleImage).Label(locales.StudioProgram()).Children(func() {
		ui.Image(c, bitmap).Absolute().Left(0).Top(0).Right(0).Bottom(0).Fit(ui.Contain)
		if overlay != nil {
			ui.Image(c, overlay).Absolute().Left(0).Top(0).Right(0).Bottom(0).Fit(ui.Contain).IgnoreInput(true)
		}
	})
	if surface.Clicked() {
		a.toggleProgram()
	}
	a.monitorTransport(c, width, program.Playing(), program.Position(), program.Duration(), program.fps, false, a.toggleProgram, a.seekProgram)
}

// sourceSurface is the source viewer: the chosen asset, or the workbench's
// own player until one is chosen.
func (a *NativeApp) sourceSurface(c *ui.Context, width float32) {
	p := &a.production
	m := p.monitorPlayer
	if m == nil {
		ui.Column(c).Grow(1).MinHeight(0).Children(func() { a.playerViewAtWidth(c, width) })
		return
	}
	ui.Column(c).Grow(1).MinHeight(0).Background(ui.RGB(0, 0, 0)).Center().Children(func() {
		if m.video != nil {
			ui.Video(c, m.video).Fill().Fit(ui.Contain)
		} else {
			icon(c, "audio-lines").Size(em(c, 36), em(c, 36)).TextColor(ui.RGB(230, 230, 230))
		}
	})
	if err := m.Err(); err != nil {
		ui.Text(c, err.Error()).TextColor(c.Theme().Danger).PaddingX(em(c, 16))
	}
	a.monitorTransport(c, width, m.Playing(), m.Position(), m.Duration(), 30, !m.Ready(), p.toggleMonitor, m.Seek)
	if !m.Ready() || m.Playing() {
		c.After(33 * time.Millisecond)
	}
}

// monitorTransport is an editor's transport: the scrub bar, then frame
// steps around play, with the timecode at the side.
func (a *NativeApp) monitorTransport(c *ui.Context, width float32, playing bool, pos, length time.Duration, fps frameRate, disabled bool, toggle func(), seek func(time.Duration)) {
	look := studioColors(c)
	t := c.Theme()
	ui.Column(c).Shrink(0).Padding(em(c, 10), em(c, 16), em(c, 12), em(c, 16)).Gap(em(c, 8)).Background(look.panel).Label(locales.A11yPlayerControls()).Children(func() {
		at := pos.Seconds()
		lobeSlider(c, &at, 0, max(.001, length.Seconds())).FillWidth().Label(locales.PlayerPosition()).Disabled(disabled).OnChange(func() { seek(time.Duration(at * float64(time.Second))) })
		ui.Grid(c).ColumnTracks(ui.Fr(1), ui.FitContent(), ui.Fr(1)).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			clock := stamp(pos.Seconds())
			if width >= em(c, 700) {
				ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).MinWidth(0).JustifySelf(ui.Start).Children(func() {
					ui.Text(c, clock).Font("monospace").FontSize(em(c, 20)).FontFeatures("tnum").FontWeight(700).TextColor(t.Text).NoWrap()
					ui.Text(c, "/").Font("monospace").FontSize(em(c, captionSize)).TextColor(t.TextMuted.Alpha(0.75)).NoWrap()
					ui.Text(c, stamp(length.Seconds())).Font("monospace").FontSize(em(c, captionSize)).FontFeatures("tnum").TextColor(t.TextMuted.Alpha(0.85)).NoWrap()
				})
			} else {
				ui.Text(c, clock).Font("monospace").FontSize(em(c, 15)).FontFeatures("tnum").FontWeight(600).TextColor(t.Text).NoWrap().MinWidth(0).JustifySelf(ui.Start)
			}
			ui.Toolbar(c, func() {
				// A narrow viewer keeps the frame steps and play; the ends move
				// with Home and End.
				narrow := width < em(c, 420)
				if !narrow {
					toolIcon(c, locales.PlayerStart(), "skip-back").Tooltip(tooltipWithShortcut(locales.PlayerStart(), "Home")).Disabled(disabled).OnClick(func() { seek(0) })
				}
				toolIcon(c, locales.StudioPreviousFrame(), "chevron-left").Tooltip(tooltipWithShortcut(locales.StudioPreviousFrame(), "←")).Disabled(disabled).OnClick(func() {
					if playing {
						toggle()
					}
					seek(fps.step(pos, -1))
				})
				label, glyph := locales.PlayerPlay(), "play"
				if playing {
					label, glyph = locales.PlayerPause(), "pause"
				}
				playBtn := toolIcon(c, label, glyph).Size(em(c, 40), em(c, 40)).Radius(em(c, 20)).Tooltip(tooltipWithShortcut(label, "Space")).Disabled(disabled).OnClick(toggle)
				if !c.Preferences().HighContrast {
					bg := t.SurfaceHover
					ink := t.Text
					if disabled {
						bg = t.Surface
						ink = t.TextMuted
					} else if playBtn.Hovered() {
						bg = t.SurfacePressed
					}
					playBtn.Background(bg).Border(0, ui.Transparent).TextColor(ink)
				}
				toolIcon(c, locales.StudioNextFrame(), "chevron-right").Tooltip(tooltipWithShortcut(locales.StudioNextFrame(), "→")).Disabled(disabled).OnClick(func() {
					if playing {
						toggle()
					}
					seek(min(length, fps.step(pos, 1)))
				})
				if !narrow {
					toolIcon(c, locales.PlayerEnd(), "skip-forward").Tooltip(tooltipWithShortcut(locales.PlayerEnd(), "End")).Disabled(disabled).OnClick(func() { seek(length) })
				}
			}).Gap(em(c, 2)).Padding(0).AlignItems(ui.Center).JustifySelf(ui.Center)
			ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).JustifySelf(ui.End).Children(func() {
				label, glyph := locales.PlayerMute(), "volume-2"
				if a.settings.Muted || a.settings.Volume == 0 {
					label, glyph = locales.PlayerUnmute(), "volume-x"
				}
				toolIcon(c, label, glyph).OnClick(func() { a.toggleMute(c.Now()) })
				if width >= em(c, 480) {
					volume := a.audibleVolume()
					lobeSlider(c, &volume, 0, 100).Width(em(c, 80)).Label(locales.PlayerVolume()).Tooltip(locales.PlayerVolumeValue(int(math.Round(volume)))).OnChange(func() { a.setVolume(volume, false, c.Now()) })
				}
			})
		})
	})
}

// Frame steps and the ends of the sequence, as an editor's keys move.
func (fps frameRate) step(pos time.Duration, delta int64) time.Duration {
	// The audio clock reports whole samples. Round to the nearest frame
	// before stepping so sample truncation never stalls repeated presses.
	frame := (int64(pos)*int64(fps) + int64(time.Second)/2) / int64(time.Second)
	return fps.at(max(0, frame+delta))
}

func (a *NativeApp) programKeys(c *ui.Context) {
	p := &a.production
	if !a.showsProgram() || c.FocusTakesText() {
		return
	}
	pos, fps := p.program.Position(), p.program.fps
	switch {
	case c.Shortcut(0, ui.KeyLeft):
		p.program.Pause()
		a.seekProgram(fps.step(pos, -1))
	case c.Shortcut(0, ui.KeyRight):
		p.program.Pause()
		a.seekProgram(fps.step(pos, 1))
	case c.Shortcut(0, ui.KeyHome):
		a.seekProgram(0)
	case c.Shortcut(0, ui.KeyEnd):
		a.seekProgram(p.program.Duration())
	}
}

// programPeaks reduces the edited mix itself, so the dubbing waveform
// shares the program's clock rather than one source's.
func programPeaks(ctx context.Context, ff string, clips []programClip, length time.Duration) ([]waveform.Peak, error) {
	d := newProgramAudio(ff, clips, length)
	defer d.Close()
	per := max(1, int(d.frames/16384))
	buf, mono := make([]float32, 2*per), make([]float32, per)
	var peaks []waveform.Peak
	for ctx.Err() == nil {
		n, err := d.Read(buf)
		for i := range n / 2 {
			mono[i] = (buf[2*i] + buf[2*i+1]) / 2
		}
		if n > 0 {
			peaks = append(peaks, waveform.Peaks(mono[:n/2], 1)...)
		}
		if err != nil {
			break
		}
	}
	return peaks, ctx.Err()
}

func (p *productionState) programKey() string { return "program#" + strconv.Itoa(p.programRev) }

// dubResult is the rendered dub of a line list cut by the timeline, which
// already follows the timeline's clock from zero.
func (p *productionState) dubResult(n *flowNode) (string, media.Info, bool) {
	info, ok := p.resultInfo[n.ID]
	if n.Kind != "dub" || !ok || p.files[n.ID] == "" || len(n.Inputs) != 2 || n.Inputs[1] != p.sequence {
		return "", media.Info{}, false
	}
	return p.files[n.ID], info, true
}

// placeDub puts a rendered dub on A2 from zero, as one undo step, and
// shows the program with it.
func (a *NativeApp) placeDub(path string, info media.Info) {
	p := &a.production
	id := ""
	for _, n := range p.graph.Nodes {
		if n.Kind == "media" && n.Path == path {
			id = n.ID
		}
	}
	if id == "" {
		selected, targets := p.selected, p.graph.Targets
		p.add("media")
		id = p.selected
		p.node(id).Path = path
		p.selectNode(selected)
		p.graph.Targets = targets
	}
	p.recordAsset(id, path, info)
	p.place(id, 2, 0)
	p.monitorMode = 0
	p.closeMonitor()
}
