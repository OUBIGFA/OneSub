package main

import (
	"context"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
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
	var tracks []sequenceTrackState
	n := p.node(p.sequence)
	vCount, aCount := sequenceTrackCounts(n)
	if n != nil {
		tracks = n.Tracks
	}
	trackGain := func(track, lane int) float64 {
		if isAudioTrackID(track) && lane >= 0 && lane < len(tracks) {
			return tracks[lane].GainDB
		}
		return 0
	}
	addAdjustment := func(extra *sequenceClip, track int, start, length time.Duration) {
		var adj sequenceAdjust
		if extra.Adjust != nil {
			adj = *extra.Adjust
		}
		clips = append(clips, programClip{
			track:        track,
			start:        start,
			length:       length,
			opacity:      effectiveOpacity(extra.Opacity),
			opacitySet:   true,
			look:         extra.Look,
			adjust:       adj,
			effect:       extra.Effect,
			effectAmt:    extra.EffectAmt,
			lutPath:      extra.LUTPath,
			lutIntensity: extra.LUTIntensity,
			adjustment:   true,
		})
	}
	for _, c := range p.clips {
		if c.Disabled {
			continue
		}
		track := laneToTrackID(c.Track, vCount, aCount)
		if track < 0 {
			continue
		}
		extra := clipExtra(&c)
		if extra.Adjustment && isVideoTrackID(track) {
			if trackHidden(tracks, c.Track) {
				continue
			}
			addAdjustment(extra, track, c.Start, c.Length)
			continue
		}
		if extra.hasCompound() {
			comp := cloneSequenceClip(*extra)
			comp.Start = c.Start.Milliseconds()
			comp.In = c.In.Milliseconds()
			comp.Length = c.Length.Milliseconds()
			comp.Muted = c.Muted
			comp.Disabled = c.Disabled
			expanded := flattenCompoundClips([]sequenceClip{comp})
			for _, ec := range expanded {
				eLane := trackIDToLane(ec.Track, vCount, aCount)
				if isVideoTrackID(ec.Track) && trackHidden(tracks, eLane) {
					continue
				}
				if ec.Adjustment {
					addAdjustment(&ec, ec.Track, time.Duration(ec.Start)*time.Millisecond, time.Duration(ec.Length)*time.Millisecond)
					continue
				}
				em := p.source(ec.Source)
				if em == nil || em.path == "" || em.length <= 0 || !em.canPlace(ec.Track) {
					continue
				}
				eMuted := ec.Muted || c.Muted || (isAudioTrackID(ec.Track) && audioTrackEffectiveMuted(tracks, eLane, vCount, aCount))
				var eAdj sequenceAdjust
				if ec.Adjust != nil {
					eAdj = *ec.Adjust
				}
				clips = append(clips, programClip{
					path:         em.path,
					track:        ec.Track,
					start:        time.Duration(ec.Start) * time.Millisecond,
					in:           time.Duration(ec.In) * time.Millisecond,
					length:       time.Duration(ec.Length) * time.Millisecond,
					gain:         effectiveGain(ec.Gain),
					trackGainDB:  trackGain(ec.Track, eLane),
					muted:        eMuted,
					speed:        effectiveSpeed(ec.Speed),
					speedCurve:   ec.SpeedCurve,
					reverse:      ec.Reverse,
					freeze:       ec.Freeze,
					fadeIn:       time.Duration(ec.FadeIn) * time.Millisecond,
					fadeOut:      time.Duration(ec.FadeOut) * time.Millisecond,
					fadeCurve:    ec.FadeCurve,
					fill:         ec.Fill,
					opacity:      effectiveOpacity(ec.Opacity),
					opacitySet:   true,
					scale:        effectiveScale(ec.Scale),
					posX:         ec.PosX,
					posY:         ec.PosY,
					rotation:     ec.Rotation,
					flipH:        ec.FlipH,
					flipV:        ec.FlipV,
					look:         ec.Look,
					adjust:       eAdj,
					effect:       ec.Effect,
					effectAmt:    ec.EffectAmt,
					transition:   ec.Transition,
					transDur:     time.Duration(effectiveTransDur(ec.TransDur, ec.Length)) * time.Millisecond,
					blendMode:    ec.BlendMode,
					maskKind:     ec.MaskKind,
					maskSize:     ec.MaskSize,
					maskFeather:  ec.MaskFeather,
					maskInvert:   ec.MaskInvert,
					eq:           ec.EQ,
					duck:         ec.Duck,
					denoise:      ec.Denoise,
					denoiseAmt:   ec.DenoiseAmt,
					voiceEnhance: ec.VoiceEnhance,
					lutPath:      ec.LUTPath,
					lutIntensity: ec.LUTIntensity,
					keyframes:    slices.Clone(ec.Keyframes),
					alpha:        hasAlpha(em.info),
				})
				if isVideoTrackID(ec.Track) && (w == 0 || ec.Track == 1) {
					for _, s := range em.info.Streams {
						if s.CodecType == "video" && s.Disposition.AttachedPic == 0 && s.Width > 0 && s.Height > 0 {
							w, h = s.Width, s.Height
							break
						}
					}
				}
			}
			continue
		}
		m := p.source(c.Input)
		if c.Input < 0 || m == nil || m.path == "" || m.length <= 0 || !m.canPlace(track) {
			continue
		}
		if isVideoTrackID(track) && trackHidden(tracks, c.Track) {
			continue
		}
		muted := c.Muted || (isAudioTrackID(track) && audioTrackEffectiveMuted(tracks, c.Track, vCount, aCount))
		var adj sequenceAdjust
		if extra.Adjust != nil {
			adj = *extra.Adjust
		}
		op := effectiveOpacity(extra.Opacity)
		if c.Opacity > 0 && c.Opacity <= 1 && extra.Opacity == nil {
			op = c.Opacity
		}
		clips = append(clips, programClip{
			path:         m.path,
			track:        track,
			start:        c.Start,
			in:           c.In,
			length:       c.Length,
			gain:         c.Gain,
			trackGainDB:  trackGain(track, c.Track),
			muted:        muted,
			speed:        effectiveSpeed(c.Speed),
			speedCurve:   c.SpeedCurve,
			reverse:      c.Reverse,
			freeze:       c.Freeze,
			fadeIn:       c.FadeIn,
			fadeOut:      c.FadeOut,
			fadeCurve:    extra.FadeCurve,
			fill:         c.Fill,
			opacity:      op,
			opacitySet:   true,
			scale:        effectiveScale(extra.Scale),
			posX:         extra.PosX,
			posY:         extra.PosY,
			rotation:     extra.Rotation,
			flipH:        extra.FlipH,
			flipV:        extra.FlipV,
			look:         extra.Look,
			adjust:       adj,
			effect:       extra.Effect,
			effectAmt:    extra.EffectAmt,
			transition:   c.Transition,
			transDur:     time.Duration(effectiveTransDur(extra.TransDur, c.Length.Milliseconds())) * time.Millisecond,
			blendMode:    extra.BlendMode,
			maskKind:     extra.MaskKind,
			maskSize:     extra.MaskSize,
			maskFeather:  extra.MaskFeather,
			maskInvert:   extra.MaskInvert,
			eq:           extra.EQ,
			duck:         extra.Duck,
			denoise:      extra.Denoise,
			denoiseAmt:   extra.DenoiseAmt,
			voiceEnhance: extra.VoiceEnhance,
			lutPath:      extra.LUTPath,
			lutIntensity: extra.LUTIntensity,
			keyframes:    slices.Clone(extra.Keyframes),
			alpha:        hasAlpha(m.info),
		})
		if isVideoTrackID(track) && (w == 0 || track == 1) {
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

// activeSequenceDuration returns the active timeline end across enabled media
// clips and visible titles so monitor duration, ruler clamp and export match.
func (p *productionState) activeSequenceDuration() time.Duration {
	var end time.Duration
	n := p.node(p.sequence)
	var tracks []sequenceTrackState
	if n != nil {
		tracks = n.Tracks
	}
	hideTitles := trackHidden(tracks, laneTitle)
	for _, c := range p.clips {
		if c.Disabled || isCaption(c) {
			continue
		}
		if isTitle(c) && hideTitles {
			continue
		}
		end = max(end, c.End())
	}
	if end == 0 && n != nil {
		for _, c := range n.Clips {
			if !c.Disabled {
				end = max(end, time.Duration(c.Start+c.Length)*time.Millisecond)
			}
		}
		if !hideTitles {
			for _, t := range n.Titles {
				end = max(end, time.Duration(t.Start+t.Length)*time.Millisecond)
			}
		}
	}
	return end
}

// syncProgramPlayhead samples the program monitor clock once per UI frame
// (including the frame where playback stops or hits rangeOut) so monitor
// timecode and timeline playhead always display the exact same timestamp.
func (a *NativeApp) syncProgramPlayhead() {
	p := &a.production
	program := p.program
	if program == nil {
		p.programPlaying = false
		return
	}
	playing := program.Playing()
	if playing || p.programPlaying {
		p.playhead = program.Position()
		if playing {
			p.edit.Reveal(p.playhead)
		}
	}
	if dur := program.Duration(); p.playhead > dur {
		p.playhead = dur
	}
	if p.playhead < 0 {
		p.playhead = 0
	}
	p.programPlaying = playing
}

// In split view the other player stays open at its paused frame.
func (a *NativeApp) showTimelineProgram() {
	p := &a.production
	if p.program == nil {
		return
	}
	if p.splitMonitor {
		if m := p.monitorPlayer; m != nil && m.Playing() {
			m.Pause()
		}
	} else if p.monitorMode != 0 {
		p.closeMonitor()
	}
	p.monitorMode = 0
	a.pausePlayback()
}

// syncProgram rebuilds the monitor whenever the edit changes, keeping the
// playhead and whether it played. A drag in progress is not an edit yet.
func (a *NativeApp) syncProgram() {
	p := &a.production
	if a.errorCheck != nil && a.errorScope == locales.StudioGenerate() && !p.edit.Dragging() {
		a.recheckError()
	}
	if p.edit.Dragging() || a.ffmpeg == "" {
		return
	}
	clips, w, h := p.programInput(a.settings.ProgramPreview)
	// Substitute only in the monitor's private copy. Cover frames, audio
	// and transparent overlays must keep the originals.
	if p.proxies.Enabled() {
		for i := range clips {
			cl := &clips[i]
			if isVideoTrackID(cl.track) && !cl.alpha && !cl.adjustment {
				cl.path = p.proxies.EffectivePreviewPath(a.proxyCacheRoot(), cl.path)
			}
		}
	}
	if len(clips) == 0 {
		p.closeProgram()
		p.programPlaying = false
		if p.activeSequenceDuration() == 0 {
			p.playhead = 0
		}
		return
	}
	look := ""
	var seqAdj sequenceAdjust
	var rangeIn, rangeOut time.Duration
	fps := frameRate(sequenceFPS(0))
	if n := p.node(p.sequence); n != nil {
		look = n.Look
		if n.Adjust != nil {
			seqAdj = *n.Adjust
		}
		rangeIn = time.Duration(n.RangeIn) * time.Millisecond
		rangeOut = time.Duration(n.RangeOut) * time.Millisecond
		fps = frameRate(sequenceFPS(n.FPS))
	}
	minLen := p.activeSequenceDuration()
	if p.program != nil && p.program.same(clips, w, h, look, seqAdj, fps, minLen) {
		p.program.SetVolume(a.audibleVolume()/100, a.settings.Muted)
		p.program.SetLoop(p.programLoop, rangeIn, rangeOut)
		if dur := p.program.Duration(); p.playhead > dur {
			p.playhead = dur
		}
		return
	}
	wake := func() {}
	if a.win != nil {
		wake = a.win.Invalidate
	}
	old, playing := p.program, false
	p.program = newProgramMonitor(a.ffmpeg, clips, w, h, fps, minLen, wake)
	p.program.look = look
	p.program.adjust = seqAdj
	p.program.SetLoop(p.programLoop, rangeIn, rangeOut)
	_, p.program.sourceW, p.program.sourceH = p.programSources()
	if old != nil {
		playing = old.Playing()
		p.program.adopt(old)
		old.Close()
	}
	p.programRev++
	p.program.SetVolume(a.audibleVolume()/100, a.settings.Muted)
	p.playhead = max(0, min(p.playhead, p.program.Duration()))
	p.program.Seek(p.playhead)
	if playing {
		p.program.Play()
	}
	p.programPlaying = p.program.Playing()
	wake()
}

func (p *productionState) closeProgram() {
	if p.program != nil {
		p.program.Close()
		p.program = nil
	}
}

// A project owns its decoders, subtitle renderer and pending proxy jobs.
// Switching views alone must keep the timeline and its proxy cache alive.
func (p *productionState) closeProjectPreview() {
	p.proxies.CancelAll()
	p.closeMonitor()
	p.closeProgram()
	p.closeOverlay()
}

// visibleProgram is the program monitor this page offers, if any: the
// edit and delivery pages, and dubbing a line list cut by the timeline.
func (a *NativeApp) visibleProgram() *programMonitor {
	p := &a.production
	switch a.studioPage {
	case 1, 4, soundPage:
		return p.program
	case 2:
		if a.voiceTools() {
			return nil
		}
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
	a.showTimelineProgram()
	p.program.Toggle()
}

// playTimelineFromSpace switches the monitor to the timeline view and starts
// playback when invoked while hovering the timeline, or toggles play/pause if
// the timeline view is already active.
func (a *NativeApp) playTimelineFromSpace() {
	p := &a.production
	if p.program == nil {
		return
	}
	switchingView := p.monitorMode != 0
	a.showTimelineProgram()
	if switchingView || !p.program.Playing() {
		if p.program.Position() >= p.program.Duration() {
			p.program.Seek(0)
			p.playhead = 0
		}
		p.program.Play()
		return
	}
	p.program.Pause()
}

func (a *NativeApp) seekProgram(d time.Duration) {
	p := &a.production
	if p.program == nil {
		return
	}
	d = max(0, min(d, p.program.Duration()))
	p.program.Seek(d)
	p.playhead = d
	if frame := p.program.scrubFrame; frame != nil {
		frame.Start()
	}
}

// showSource opens a source or a rendered file in the monitor's source view.
func (a *NativeApp) showSource(id, path string, info media.Info) {
	p := &a.production
	p.activateSource()
	a.showStudioMedia(id, path, info)
}

func (a *NativeApp) monitor(look studio, width float32) {
	c := ui.Current()
	p := &a.production
	program := a.visibleProgram()
	mode := p.monitorMode
	if program == nil {
		mode = 1
	}
	split := program != nil && p.splitMonitor && width >= em(640)
	studioPane(look, func() {
		panelHeaderRule(func() {
			if !split && mode == 1 {
				sourceName, sourceTip := a.activeSourceLabel()
				if sourceName != "" && width >= em(460) {
					elidedText(sourceName).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted), style.MinWidth(0), style.Shrink(1)).Tooltip(sourceTip)
				}
				if subRange := a.activeSourceRangeBadge(); subRange != "" && width >= em(540) {
					metaPill(subRange, pillAccent)
				}
			}
		}, func() {
			switch {
			case split:
				studioHeading(locales.StudioMonitor(), "eye")
			case program != nil:
				tabs := lobeTabs(&p.monitorMode, locales.StudioProgram(), locales.StudioSourceView()).Label(locales.StudioMonitor())
				tabs.OnChange(func() {
					if p.monitorMode == 0 {
						p.closeMonitor()
						a.pausePlayback()
					} else {
						program.Pause()
						a.openSourceMonitor()
					}
				})
			default:
				studioHeading(locales.StudioSourceView(), "eye")
			}
		}, func() {
			if program != nil && (split || mode == 0) {
				// Compact GoCut-style mini pill selector that stays visually quiet beside the canvas.
				opts := previewResolutions()
				var lblW float32
				for _, o := range opts {
					w, _ := textExtent(0, ui.Span{Text: o.Label, Style: style.FontSize(em(11.5))})
					lblW = max(lblW, w)
				}
				selectW := max(em(64), float32(math.Ceil(float64(lblW)))+em(42))
				idSelectWithProps(&a.settings.ProgramPreview, opts, pickerOptions{
					Size:   lobeTheme.Small,
					Filled: true,
				}).Style(style.Width(selectW), style.Height(em(22)), style.NoShrink(true)).
					Label(locales.StudioPreviewQuality()).Tooltip(locales.StudioPreviewQuality() + "\n" + locales.StudioPreviewHint()).OnChange(viewAction(func() {
					a.saveSettings()
					a.syncProgram()
				}))
				safe := toolIcon(locales.StudioSafeZones(), "ruler").Style(style.Width(em(24)), style.Height(em(24))).Tooltip(locales.StudioSafeZonesHint()).OnClick(viewAction(func() {
					p.showSafeZones = !p.showSafeZones
				}))
				if p.showSafeZones {
					safe.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(c.Theme())))
				}
				proxyBtn := svgToolIcon(locales.StudioProxyMedia(), lucide.Zap(), em(24)).Tooltip(p.proxies.previewHint()).OnClick(viewAction(a.toggleUseProxies))
				if p.proxies.Enabled() {
					proxyBtn.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(c.Theme())))
				}
			}
			if program != nil && width >= em(640) {
				label := locales.StudioSplitView()
				if p.splitMonitor {
					label = locales.StudioSingleView()
				}
				b := toolIcon(label, "columns-2").Style(style.Width(em(24)), style.Height(em(24))).OnClick(viewAction(func() {
					p.splitMonitor = !p.splitMonitor
					if p.splitMonitor {
						a.openSourceMonitor()
					}
				}))
				if p.splitMonitor {
					b.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(c.Theme())))
				}
			}
		})
		if a.composeRunning && !a.composeInBackground && a.composeShowsInWorkspace() {
			a.composeProgressView()
			return
		}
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
			quiet := splitTheme(normal)
			viewer := func(body func()) func() {
				return func() {
					ui.Themed(normal).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Transparent)).Children(body)
				}
			}
			ui.Themed(&quiet).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Background(style.Transparent)).Children(func() {
				ratio := ui.NewSignal(share)
				ui.SplitPercent(ratio, viewer(func() {
					source, _ := a.activeSourceLabel()
					monitorCaption(locales.StudioSourceView(), source, func() {
						_, reason := p.playheadClip()
						syncButton(locales.StudioSyncSource(), reason).OnClick(viewAction(a.syncSourceToTimeline))
					})
					a.sourceSurface(sourceW)
				}), viewer(func() {
					monitorCaption(locales.StudioProgram(), a.sequenceMeta(), func() {
						_, reason := a.sourcePlacement()
						syncButton(locales.StudioSyncTimeline(), reason).OnClick(viewAction(a.syncTimelineToSource))
					})
					a.programSurface(width-1-sourceW, program)
				})).Reset(50).Limits(ui.SplitLimits{FirstMin: em(240), SecondMin: em(240)}).Style(style.Width(style.Fill), style.Height(style.Fill)).OnChange(viewAction(func() {
					share = ratio.Peek()
					a.settings.MonitorSplit = float64(share) / 100
					if share == 50 {
						a.settings.MonitorSplit = 0
					}
					a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
				}))
			})
		case mode == 0:
			a.programSurface(width, program)
		default:
			a.sourceSurface(width)
		}
	}).Role(ui.RoleGroup).Label(locales.StudioMonitor())
}

// monitorCaption names one of two viewers, with what it shows and the
// action that brings it to the other viewer's frame.
func monitorCaption(name, detail string, action func()) {
	ui.Row().Style(style.Height(em(34)), style.NoShrink(true), style.Padding(0, em(6), 0, em(14)), style.Gap(em(8)), style.Align(style.Center)).Children(func() {
		ui.Text(name).Style(style.FontSize(em(captionSize)), style.FontWeight(600), style.SingleLine(true), style.NoShrink(true))
		elidedText(detail).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted), style.MinWidth(0), style.Grow(1)).Tooltip(detail)
		action()
	})
}

// syncButton is a viewer's match-frame action, unavailable with its reason.
func syncButton(label, reason string) ui.Element {
	b := toolIcon(label, "locate-fixed").Style(style.Width(em(28)), style.Height(em(28)), style.NoShrink(true)).Disabled(reason != "")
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
	sequence := p.node(p.sequence)
	for i, cl := range p.clips {
		if cl.Input < 0 || cl.Track < laneMedia || cl.Disabled || sequence == nil || trackHidden(sequence.Tracks, cl.Track) || p.source(cl.Input) == nil || p.playhead < cl.Start || p.playhead >= cl.End() {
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

func clipSourceTime(clip timeline.Clip, position time.Duration) time.Duration {
	if clip.Freeze || clip.Length <= 0 {
		return clip.In
	}
	progress := float64(position-clip.Start) / float64(clip.Length)
	if clip.Reverse {
		progress = 1 - progress
	}
	span := time.Duration(math.Round(float64(clip.Length) * clip.Rate()))
	offset := time.Duration(math.Round(sourceFraction(clip.SpeedCurve, progress) * float64(span)))
	return clip.In + min(offset, max(0, span-time.Millisecond))
}

func clipTimelineTime(clip timeline.Clip, source, nearest time.Duration) (time.Duration, bool) {
	if clip.Length <= 0 || source < clip.In {
		return 0, false
	}
	if clip.Freeze {
		return max(clip.Start, min(nearest, clip.End()-time.Millisecond)), source == clip.In
	}
	progress := float64(source-clip.In) / (float64(clip.Length) * clip.Rate())
	if progress >= 1 {
		return 0, false
	}
	position := timelineFraction(clip.SpeedCurve, progress)
	if clip.Reverse {
		position = 1 - position
	}
	return min(clip.End()-time.Millisecond, clip.Start+time.Duration(math.Round(position*float64(clip.Length)))), true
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
	sequence := p.node(p.sequence)
	videoCount, _ := sequenceTrackCounts(sequence)
	found, best := false, time.Duration(0)
	for _, cl := range p.clips {
		m := p.source(cl.Input)
		if !ok || sequence == nil || cl.Input < 0 || cl.Track < laneMedia || cl.Disabled || trackHidden(sequence.Tracks, cl.Track) || m == nil || !samePath(m.path, path) || m.video && isAudioLane(cl.Track, videoCount) {
			continue
		}
		t, inside := clipTimelineTime(cl, at, p.playhead)
		if !inside {
			continue
		}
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
	at := clipSourceTime(cl, p.playhead)
	p.activateSource()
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
	a.showTimelineProgram()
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
func (a *NativeApp) programSurface(width float32, program *programMonitor) {
	p := &a.production
	bitmap := program.Present()
	if program.Playing() || p.programPlaying {
		p.playhead = program.Position()
		p.programPlaying = program.Playing()
	}
	pos := max(0, min(p.playhead, program.Duration()))
	overlay := a.overlayFrame(program.w, program.h, pos)
	var captions *ui.Signal[ui.ImageSource]
	if overlay != nil {
		captions = ui.NewSignal[ui.ImageSource](overlay)
	}
	aspect := ""
	if n := p.node(p.sequence); n != nil {
		aspect = n.Aspect
	}
	surface := ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Background(style.RGB(0, 0, 0)), style.Overflow(style.Clip)).Role(ui.RoleImage).Label(locales.StudioProgram()).Children(func() {
		ui.Image(bitmap).Fit(ui.Contain).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0))
		if captions != nil {
			ui.Image(captions).Fit(ui.Contain).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).IgnoreInput(true)
		}
	})
	if p.showSafeZones {
		fw, fh := program.w, program.h
		surface.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			drawSafeZones(pt, r, fw, fh, aspect)
		})
	}
	surface.OnClick(viewAction(func() {
		a.toggleProgram()
	}))
	clock := a.monitorTransport(width, program.Playing(), pos, program.Duration(), program.fps, false, true, a.toggleProgram, a.seekProgram)
	// While scrubbing, keep the pressed control mounted. Only the clock,
	// decoded picture and subtitle layer need to change before release.
	program.scrubFrame = ui.OnFrame(func(f ui.Frame) bool {
		if p.program != program {
			return false
		}
		clock.Set(p.playhead.Seconds())
		program.advancePicture(f.Now)
		if !program.Waiting() && captions != nil {
			if frame := a.overlayFrame(program.w, program.h, p.playhead); frame != nil {
				captions.Set(frame)
			} else {
				captions.Set(nil)
			}
		}
		return program.Waiting()
	})
	program.scrubFrame.Stop()
	ui.OnCleanup(func() { program.scrubFrame = nil })
}

// drawSafeZones draws non-exported composition guides fitted to the actual
// video frame inside the black monitor viewport.
func drawSafeZones(pt *ui.Painter, r ui.Rect, fw, fh int, aspect string) {
	if r.W < 40 || r.H < 40 || fw <= 0 || fh <= 0 {
		return
	}
	scale := min(r.W/float32(fw), r.H/float32(fh))
	vw, vh := float32(fw)*scale, float32(fh)*scale
	vx, vy := r.X+(r.W-vw)/2, r.Y+(r.H-vh)/2
	frame := ui.Rect{X: vx, Y: vy, W: vw, H: vh}
	guide := style.Hex("#FFFFFF").Alpha(0.45)
	danger := style.Hex("#FFB84D").Alpha(0.55)
	center := style.Hex("#FFFFFF").Alpha(0.22)
	// Center crosshair
	pt.Line(frame.X+frame.W/2, frame.Y+frame.H*0.44, frame.X+frame.W/2, frame.Y+frame.H*0.56, 1, center)
	pt.Line(frame.X+frame.W*0.44, frame.Y+frame.H/2, frame.X+frame.W*0.56, frame.Y+frame.H/2, 1, center)
	if aspect == "9:16" || fh > fw {
		// Social vertical safe zone (Reels / Shorts / TikTok UI chrome).
		topH := frame.H * 0.13
		botH := frame.H * 0.22
		rightW := frame.W * 0.16
		leftW := frame.W * 0.06
		pt.Fill(ui.Rect{X: frame.X, Y: frame.Y, W: frame.W, H: topH}, style.RGB(0, 0, 0).Alpha(0.22), 0)
		pt.Fill(ui.Rect{X: frame.X, Y: frame.Y + frame.H - botH, W: frame.W, H: botH}, style.RGB(0, 0, 0).Alpha(0.28), 0)
		pt.Fill(ui.Rect{X: frame.X + frame.W - rightW, Y: frame.Y + topH, W: rightW, H: frame.H - topH - botH}, style.RGB(0, 0, 0).Alpha(0.22), 0)
		sx, sy := frame.X+leftW, frame.Y+topH
		sw, sh := frame.W-leftW-rightW, frame.H-topH-botH
		pt.Border(ui.Rect{X: sx, Y: sy, W: sw, H: sh}, danger, 1, 0)
		return
	}
	// Broadcast 90% action-safe and 80% title-safe boxes.
	ax, ay := frame.X+frame.W*0.05, frame.Y+frame.H*0.05
	pt.Border(ui.Rect{X: ax, Y: ay, W: frame.W * 0.9, H: frame.H * 0.9}, guide, 1, 0)
	tx, ty := frame.X+frame.W*0.10, frame.Y+frame.H*0.10
	pt.Border(ui.Rect{X: tx, Y: ty, W: frame.W * 0.8, H: frame.H * 0.8}, danger, 1, 0)
}

// sourceSurface is the source viewer: it always shares the exact same monitor
// surface + monitorTransport chrome as the Timeline viewer (programSurface) so
// switching between Timeline and Source, or displaying them side-by-side in
// split mode, keeps identical control height and layout with zero height drift.
func (a *NativeApp) sourceSurface(width float32) {
	c := ui.Current()
	p := &a.production
	m := p.monitorPlayer
	if m == nil {
		// Workbench media fallback: render the same black video canvas + unified
		// monitorTransport (never the taller workbench playerView/transportBar).
		surface := ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Background(style.RGB(0, 0, 0)), style.Align(style.Center), style.Justify(style.Center), style.Overflow(style.Clip)).Role(ui.RoleImage).Label(locales.StudioSourceView())
		surface.Children(func() {
			switch {
			case a.mediaPath == "":
				monitorInk := style.Hex("#8C8C96")
				if c.Preferences().HighContrast {
					monitorInk = style.Palette.TextMuted
				}
				icon("file-video").Style(style.Width(em(28)), style.Height(em(28)), style.TextColor(monitorInk))
			case a.player != nil && a.player.video != nil:
				aspect := a.frameAspect
				if !(aspect > 0) || math.IsInf(aspect, 0) {
					aspect = 16.0 / 9
				}
				correction := 1.0
				if a.player.codedAspect > 0 {
					correction = aspect / a.player.codedAspect
				}
				if w, h := a.player.video.Size(); w > 0 && h > 0 {
					correction = aspect / (float64(w) / float64(h))
				}
				ui.Video(a.player.video).Fit(ui.Contain).Style(style.Width(style.Percent(float32(100/correction))), style.Height(style.Percent(100)), style.MinWidth(0), style.MinHeight(0), style.NoShrink(true)).Style(style.ScaleX(float32(correction)), style.ScaleY(1))
			default:
				icon("audio-lines").Style(style.Width(em(36)), style.Height(em(36)), style.TextColor(style.RGB(230, 230, 230)))
			}
		})
		toggle := func() {
			if !a.playbackAvailable() {
				return
			}
			p.activateSource()
			a.togglePlayback()
		}
		surface.OnClick(viewAction(toggle))
		a.syncPlayer()
		if a.player != nil && a.player.Playing() && a.playerError == "" {
			restartViewAfter(33 * time.Millisecond)
		}
		pos := time.Duration(math.Round(a.position * float64(time.Second)))
		length := time.Duration(math.Round(a.duration * float64(time.Second)))
		playing := a.player != nil && a.player.Playing()
		disabled := !a.playbackAvailable()
		a.monitorTransport(width, playing, pos, length, 30, disabled, false, toggle, func(d time.Duration) {
			a.seekPlayback(d.Seconds())
		})
		return
	}
	surface := ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Background(style.RGB(0, 0, 0)), style.Align(style.Center), style.Justify(style.Center), style.Overflow(style.Clip)).Role(ui.RoleImage).Label(locales.StudioSourceView())
	surface.Children(func() {
		if m.video != nil {
			ui.Video(m.video).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill))
		} else {
			icon("audio-lines").Style(style.Width(em(36)), style.Height(em(36)), style.TextColor(style.RGB(230, 230, 230)))
		}
		if err := m.Err(); err != nil {
			ui.Text(err.Error()).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Danger), style.Background(style.RGB(0, 0, 0).Alpha(0.75)), style.Padding(em(4), em(10)), style.Radius(em(6)), style.Position(style.Absolute), style.Bottom(em(8)), style.Left(em(12)), style.Right(em(12)))
		}
	})
	surface.OnClick(viewAction(func() {
		if !(m.Ready()) {
			return
		}
		p.toggleMonitor()
	}))
	a.monitorTransport(width, m.Playing(), m.Position(), m.Duration(), 30, !m.Ready(), false, p.toggleMonitor, m.Seek)
	if !m.Ready() || m.Playing() {
		restartViewAfter(33 * time.Millisecond)
	}
}

// monitorTransport is the one unified transport shared by both the Timeline
// (program) viewer and the Source viewer: fixed scrub row height + fixed 32 DIP
// control row so Source and Timeline always match to the pixel and never jitter
// when toggling play/pause, subclip tools, or resize thresholds.
func (a *NativeApp) monitorTransport(width float32, playing bool, pos, length time.Duration, fps frameRate, disabled bool, isProgram bool, toggle func(), seek func(time.Duration)) *ui.Signal[float64] {
	c := ui.Current()
	p := &a.production
	look := studioColors()
	t := c.Theme()
	srcAsset := a.activeSourceAsset()
	if p.splitMonitor && p.program != nil {
		move := seek
		seek = func(at time.Duration) {
			if isProgram {
				a.showTimelineProgram()
			} else {
				p.activateSource()
			}
			move(at)
		}
	}
	clock := ui.NewSignal(pos.Seconds())
	ui.Column().Style(style.NoShrink(true), style.Height(em(76)), style.Padding(em(8), em(14), em(10), em(14)), style.Gap(em(6)), style.Background(look.panel)).Label(locales.A11yPlayerControls()).Children(func() {
		scrubRow := ui.Box().Style(style.Width(style.Fill), style.Height(em(20)), style.Align(style.Center))
		scrubRow.Children(func() {
			holdViewDrag(ui.Slider(clock, 0, max(.001, length.Seconds()))).Style(style.Width(style.Fill)).Label(locales.PlayerPosition()).Disabled(disabled).OnChange(viewAction(func() { seek(time.Duration(clock.Peek() * float64(time.Second))) }))
		})
		if !isProgram && srcAsset != nil && srcAsset.hasSubclip() && length > 0 {
			inFrac := float32(srcAsset.markIn) / float32(max(int64(1), length.Milliseconds()))
			outMs := srcAsset.effectiveOut()
			outFrac := float32(outMs) / float32(max(int64(1), length.Milliseconds()))
			accent := style.Palette.Accent
			scrubRow.DrawOver(func(pt *ui.Painter, r ui.Rect) {
				x0 := r.X + clampF32(inFrac, 0, 1)*r.W
				x1 := r.X + clampF32(outFrac, 0, 1)*r.W
				if x1 > x0 {
					pt.Fill(ui.Rect{X: x0, Y: r.Y + r.H/2 - 3, W: max(2, x1-x0), H: 6}, accent.Alpha(0.32), 2)
				}
			})
		}
		ui.Box().Style(style.Height(em(32)), style.Columns(style.Tracks(style.Fr(1), style.FitContent(), style.Fr(1))), style.Gap(em(8)), style.Align(style.Center)).Children(func() {
			seekKey := "mon-src-pos"
			if isProgram {
				seekKey = "mon-prog-pos"
			}
			onSeekSec := func(sec float64) { seek(time.Duration(math.Round(sec * float64(time.Second)))) }
			if width >= em(700) {
				ui.Row().Style(style.Gap(em(4)), style.Align(style.Center), style.MinWidth(0), style.JustifySelf(style.Start)).Children(func() {
					editableTimecode(seekKey, clock, length.Seconds(), em(17), 700, style.Palette.Text, disabled, onSeekSec)
					ui.Text("/").Style(style.Font(monoFont), style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted.Alpha(0.75)), style.NoWrap(true))
					ui.Text(stamp(length.Seconds())).Style(style.Font(monoFont), style.FontSize(em(captionSize)), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted.Alpha(0.85)), style.NoWrap(true))
				})
			} else {
				editableTimecode(seekKey, clock, length.Seconds(), em(14), 600, style.Palette.Text, disabled, onSeekSec).Style(style.JustifySelf(style.Start))
			}
			ui.Toolbar(func() {
				// A narrow viewer keeps the frame steps and play; the ends move
				// with Home and End.
				narrow := width < em(420)
				if !narrow {
					toolIcon(locales.PlayerStart(), "skip-back").Style(style.Width(em(26)), style.Height(em(26))).Tooltip(tooltipWithShortcut(locales.PlayerStart(), "Home")).Disabled(disabled).OnClick(viewAction(func() { seek(0) }))
				}
				toolIcon(locales.StudioPreviousFrame(), "chevron-left").Style(style.Width(em(26)), style.Height(em(26))).Tooltip(tooltipWithShortcut(locales.StudioPreviousFrame(), "←")).Disabled(disabled).OnClick(viewAction(func() {
					if playing {
						toggle()
					}
					seek(fps.step(pos, -1))
				}))
				label, glyph := locales.PlayerPlay(), "play"
				if playing {
					label, glyph = locales.PlayerPause(), "pause"
				}
				playBtn := toolIcon(label, glyph).Style(style.Width(em(30)), style.Height(em(30)), style.Radius(em(6))).Tooltip(tooltipWithShortcut(label, "Space")).Disabled(disabled).OnClick(viewAction(toggle))
				if !c.Preferences().HighContrast {
					ink := style.Palette.Text
					if disabled {
						ink = style.Palette.TextMuted
					}
					playBtn.Style(style.BorderWidth(0), style.BorderColor(style.Transparent)).Style(style.TextColor(ink))
					{
						playBtn.Style(style.Background(style.Transparent), style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
					}
				}
				toolIcon(locales.StudioNextFrame(), "chevron-right").Style(style.Width(em(26)), style.Height(em(26))).Tooltip(tooltipWithShortcut(locales.StudioNextFrame(), "→")).Disabled(disabled).OnClick(viewAction(func() {
					if playing {
						toggle()
					}
					seek(min(length, fps.step(pos, 1)))
				}))
				if !narrow {
					toolIcon(locales.PlayerEnd(), "skip-forward").Style(style.Width(em(26)), style.Height(em(26))).Tooltip(tooltipWithShortcut(locales.PlayerEnd(), "End")).Disabled(disabled).OnClick(viewAction(func() { seek(length) }))
				}
			}).Style(style.Gap(em(2)), style.Padding(0), style.Align(style.Center), style.JustifySelf(style.Center))
			ui.Row().Style(style.Gap(em(6)), style.Align(style.Center), style.JustifySelf(style.End)).Children(func() {
				if !isProgram && a.timelineWorkspace() && srcAsset != nil && width >= em(500) {
					a.sourceSubclipTools(srcAsset, pos, disabled)
				}
				if isProgram {
					if p.program != nil && width >= em(640) {
						outputMeterBar(p.program.Meter(), look, func() {
							if p.program.audioSrc != nil && p.program.audioSrc.meter != nil {
								p.program.audioSrc.meter.Reset()
							}
						})
					}
					loopLabel := locales.PlayerLoop()
					if n := p.node(p.sequence); n != nil && n.RangeOut > n.RangeIn {
						loopLabel = locales.StudioLoopRange()
					}
					lb := toolIcon(loopLabel, "repeat").Style(style.Width(em(26)), style.Height(em(26))).OnClick(viewAction(func() {
						p.programLoop = !p.programLoop
						if p.program != nil {
							var ri, ro time.Duration
							if n := p.node(p.sequence); n != nil {
								ri, ro = time.Duration(n.RangeIn)*time.Millisecond, time.Duration(n.RangeOut)*time.Millisecond
							}
							p.program.SetLoop(p.programLoop, ri, ro)
						}
					}))
					if p.programLoop {
						lb.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(t)))
					}
				}
				label, glyph := locales.PlayerMute(), "volume-2"
				if a.settings.Muted || a.settings.Volume == 0 {
					label, glyph = locales.PlayerUnmute(), "volume-x"
				}
				toolIcon(label, glyph).Style(style.Width(em(26)), style.Height(em(26))).OnClick(viewAction(func() { a.toggleMute(c.Now()) }))
				if width >= em(480) {
					volume := a.audibleVolume()
					lobeSlider(&volume, 0, 100).Style(style.Width(em(72))).Label(locales.PlayerVolume()).Tooltip(locales.PlayerVolumeValue(int(math.Round(volume)))).OnChange(viewAction(func() { a.setVolume(volume, false, c.Now()) }))
				}
			})
		})
	})
	return clock
}

// Frame steps and the ends of the sequence, as an editor's keys move.
func (fps frameRate) step(pos time.Duration, delta int64) time.Duration {
	// The audio clock reports whole samples. Round to the nearest frame
	// before stepping so sample truncation never stalls repeated presses.
	frame := (int64(pos)*int64(fps) + int64(time.Second)/2) / int64(time.Second)
	return fps.at(max(0, frame+delta))
}

func (a *NativeApp) programKeys() {
	c := ui.Current()
	p := &a.production
	if !a.showsProgram() || c.FocusTakesText() {
		return
	}
	pos, fps := p.program.Position(), p.program.fps
	ui.Shortcut(ui.Shift, ui.KeyLeft, viewAction(func() {
		p.program.Pause()
		a.seekProgram(fps.step(pos, -10))
	}))
	ui.Shortcut(ui.Shift, ui.KeyRight, viewAction(func() {
		p.program.Pause()
		a.seekProgram(fps.step(pos, 10))
	}))
	ui.Shortcut(0, ui.KeyLeft, viewAction(func() {
		p.program.Pause()
		a.seekProgram(fps.step(pos, -1))
	}))
	ui.Shortcut(0, ui.KeyRight, viewAction(func() {
		p.program.Pause()
		a.seekProgram(fps.step(pos, 1))
	}))
	ui.Shortcut(0, ui.KeyUp, viewAction(func() {
		p.program.Pause()
		a.seekProgram(p.jumpBoundary(pos, -1))
		p.edit.Reveal(p.playhead)
	}))
	ui.Shortcut(0, ui.KeyDown, viewAction(func() {
		p.program.Pause()
		a.seekProgram(p.jumpBoundary(pos, 1))
		p.edit.Reveal(p.playhead)
	}))
	ui.Shortcut(0, ui.KeyJ, viewAction(func() {
		p.program.Pause()
		a.seekProgram(max(0, pos-time.Second))
		p.edit.Reveal(p.playhead)
	}))
	ui.Shortcut(0, ui.KeyK, viewAction(func() {
		p.program.Pause()
	}))
	ui.Shortcut(0, ui.KeyL, viewAction(func() {
		if !p.program.Playing() {
			a.toggleProgram()
		} else {
			a.seekProgram(min(p.program.Duration(), pos+time.Second))
		}
	}))
	ui.Shortcut(0, ui.KeyHome, viewAction(func() {
		a.seekProgram(0)
	}))
	ui.Shortcut(0, ui.KeyEnd, viewAction(func() {
		a.seekProgram(p.program.Duration())
	}))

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
