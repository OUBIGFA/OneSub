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
	"github.com/egoist/mygo/ui"
	lobeField "github.com/lobehub/lobe-mygo/pkg/field"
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
			var adj sequenceAdjust
			if extra.Adjust != nil {
				adj = *extra.Adjust
			}
			clips = append(clips, programClip{
				track:        track,
				start:        c.Start,
				length:       c.Length,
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
				em := p.source(ec.Source)
				if ec.Source < 0 || em == nil || em.path == "" || em.length <= 0 || !em.canPlace(ec.Track) {
					continue
				}
				eLane := trackIDToLane(ec.Track, vCount, aCount)
				if isVideoTrackID(ec.Track) && trackHidden(tracks, eLane) {
					continue
				}
				eMuted := ec.Muted || c.Muted || (isAudioTrackID(ec.Track) && audioTrackEffectiveMuted(tracks, eLane, vCount, aCount))
				var eAdj sequenceAdjust
				if ec.Adjust != nil {
					eAdj = *ec.Adjust
				}
				srcPath := em.path
				if p.proxies != nil && p.proxies.Enabled() && isVideoTrackID(ec.Track) {
					srcPath = p.proxies.EffectivePreviewPath(p.proxies.cacheRoot, srcPath)
				}
				clips = append(clips, programClip{
					path:         srcPath,
					track:        ec.Track,
					start:        time.Duration(ec.Start) * time.Millisecond,
					in:           time.Duration(ec.In) * time.Millisecond,
					length:       time.Duration(ec.Length) * time.Millisecond,
					gain:         effectiveGain(ec.Gain),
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
		srcPath := m.path
		if p.proxies != nil && p.proxies.Enabled() && isVideoTrackID(track) {
			srcPath = p.proxies.EffectivePreviewPath(p.proxies.cacheRoot, srcPath)
		}
		clips = append(clips, programClip{
			path:       srcPath,
			track:      track,
			start:      c.Start,
			in:         c.In,
			length:     c.Length,
			gain:       c.Gain,
			muted:      muted,
			speed:      effectiveSpeed(c.Speed),
			speedCurve: c.SpeedCurve,
			reverse:    c.Reverse,
			freeze:     c.Freeze,
			fadeIn:     c.FadeIn,
			fadeOut:    c.FadeOut,
			fadeCurve:  extra.FadeCurve,
			fill:       c.Fill,
			opacity:    op,
			opacitySet: true,
			scale:      effectiveScale(extra.Scale),
			posX:       extra.PosX,
			posY:       extra.PosY,
			rotation:   extra.Rotation,
			flipH:      extra.FlipH,
			flipV:      extra.FlipV,
			look:       extra.Look,
			adjust:     adj,
			effect:     extra.Effect,
			effectAmt:  extra.EffectAmt,
			transition: c.Transition,
			transDur:   time.Duration(effectiveTransDur(extra.TransDur, c.Length.Milliseconds())) * time.Millisecond,
			blendMode:  extra.BlendMode,
			maskKind:   extra.MaskKind,
			maskSize:   extra.MaskSize,
			maskFeather: extra.MaskFeather,
			maskInvert: extra.MaskInvert,
			eq:         extra.EQ,
			duck:       extra.Duck,
			denoise:    extra.Denoise,
			denoiseAmt: extra.DenoiseAmt,
			voiceEnhance: extra.VoiceEnhance,
			lutPath:    extra.LUTPath,
			lutIntensity: extra.LUTIntensity,
			keyframes:  slices.Clone(extra.Keyframes),
			alpha:      hasAlpha(m.info),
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

// showTimelineProgram switches a single monitor from Source view back to
// Timeline view whenever the user directly scrubs or edits the timeline.
func (a *NativeApp) showTimelineProgram() {
	p := &a.production
	if p.program == nil || p.splitMonitor || p.monitorMode == 0 {
		return
	}
	p.monitorMode = 0
	p.closeMonitor()
	a.pausePlayback()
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

// playTimelineFromSpace switches the monitor to the timeline view and starts
// playback when invoked while hovering the timeline, or toggles play/pause if
// the timeline view is already active.
func (a *NativeApp) playTimelineFromSpace() {
	p := &a.production
	if p.program == nil {
		return
	}
	switchingView := false
	if p.monitorMode != 0 && !p.splitMonitor {
		p.monitorMode = 0
		p.closeMonitor()
		switchingView = true
	} else if p.splitMonitor && p.monitorPlayer != nil && p.monitorPlayer.Playing() {
		p.monitorPlayer.Pause()
		switchingView = true
	}
	a.pausePlayback()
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
		panelHeaderRule(c, func() {
			if !split && mode == 1 {
				sourceName, sourceTip := a.activeSourceLabel()
				if sourceName != "" && width >= em(c, 460) {
					elidedText(c, sourceName).FontSize(em(c, captionSize)).TextColor(c.Theme().TextMuted).MinWidth(0).Shrink(1).Tooltip(sourceTip)
				}
				if subRange := a.activeSourceRangeBadge(); subRange != "" && width >= em(c, 540) {
					metaPill(c, subRange, pillAccent)
				}
			}
		}, func() {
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
		}, func() {
			if program != nil && (split || mode == 0) {
				// Compact GoCut-style mini pill selector that stays visually quiet beside the canvas.
				opts := previewResolutions()
				curLabel := opts[0].Label
				for _, o := range opts {
					if o.ID == a.settings.ProgramPreview {
						curLabel = o.Label
						break
					}
				}
				lblW, _ := c.MeasureText(0, ui.Span{Text: curLabel, Size: em(c, 11.5)})
				selectW := max(em(c, 64), float32(math.Ceil(float64(lblW)))+em(c, 42))
				idSelectWithProps(c, &a.settings.ProgramPreview, opts, lobeField.SelectProps{
					Size:    lobeTheme.Small,
					Variant: lobeField.InputFilled,
				}).Width(selectW).Height(em(c, 22)).Shrink(0).
					Label(locales.StudioPreviewQuality()).Tooltip(locales.StudioPreviewQuality() + "\n" + locales.StudioPreviewHint()).OnChange(func() {
					a.saveSettings()
					a.syncProgram()
				})
				safe := toolIcon(c, locales.StudioSafeZones(), "ruler").Size(em(c, 24), em(c, 24)).Tooltip(locales.StudioSafeZonesHint()).OnClick(func() {
					p.showSafeZones = !p.showSafeZones
				})
				if p.showSafeZones {
					safe.Background(look.selected).TextColor(navigationInk(c.Theme()))
				}
				proxyBtn := toolIcon(c, locales.StudioProxyMedia(), "zap").Size(em(c, 24), em(c, 24)).Tooltip(locales.StudioProxyHint()).OnClick(a.toggleUseProxies)
				if p.proxies != nil && p.proxies.Enabled() {
					proxyBtn.Background(look.selected).TextColor(navigationInk(c.Theme()))
				}
			}
			if program != nil && width >= em(c, 640) {
				label := locales.StudioSplitView()
				if p.splitMonitor {
					label = locales.StudioSingleView()
				}
				b := toolIcon(c, label, "columns-2").Size(em(c, 24), em(c, 24)).OnClick(func() {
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
		if a.composeRunning && !a.composeInBackground && a.composeShowsInWorkspace() {
			a.composeProgressView(c)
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
			quiet := splitTheme(c, normal)
			viewer := func(body func()) func() {
				return func() { ui.Themed(c, normal).Fill().Background(ui.Transparent).Children(body) }
			}
			ui.Themed(c, &quiet).Grow(1).MinHeight(0).MinWidth(0).Background(ui.Transparent).Children(func() {
				ui.SplitPercent(c, &share, viewer(func() {
					source, _ := a.activeSourceLabel()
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
	p := &a.production
	bitmap := program.Present(c)
	if program.Playing() || p.programPlaying {
		p.playhead = program.Position()
		p.programPlaying = program.Playing()
	}
	pos := max(0, min(p.playhead, program.Duration()))
	overlay := a.overlayFrame(program.w, program.h, pos)
	aspect := ""
	if n := p.node(p.sequence); n != nil {
		aspect = n.Aspect
	}
	surface := ui.Box(c).Grow(1).MinHeight(0).Background(ui.RGB(0, 0, 0)).Clip().Role(ui.RoleImage).Label(locales.StudioProgram()).Children(func() {
		ui.Image(c, bitmap).Absolute().Left(0).Top(0).Right(0).Bottom(0).Fit(ui.Contain)
		if overlay != nil {
			ui.Image(c, overlay).Absolute().Left(0).Top(0).Right(0).Bottom(0).Fit(ui.Contain).IgnoreInput(true)
		}
	})
	if p.showSafeZones {
		fw, fh := program.w, program.h
		surface.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			drawSafeZones(pt, r, fw, fh, aspect)
		})
	}
	if surface.Clicked() {
		a.toggleProgram()
	}
	a.monitorTransport(c, width, program.Playing(), pos, program.Duration(), program.fps, false, true, a.toggleProgram, a.seekProgram)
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
	guide := ui.Hex("#FFFFFF").Alpha(0.45)
	danger := ui.Hex("#FFB84D").Alpha(0.55)
	center := ui.Hex("#FFFFFF").Alpha(0.22)
	// Center crosshair
	pt.Line(frame.X+frame.W/2, frame.Y+frame.H*0.44, frame.X+frame.W/2, frame.Y+frame.H*0.56, 1, center)
	pt.Line(frame.X+frame.W*0.44, frame.Y+frame.H/2, frame.X+frame.W*0.56, frame.Y+frame.H/2, 1, center)
	if aspect == "9:16" || fh > fw {
		// Social vertical safe zone (Reels / Shorts / TikTok UI chrome).
		topH := frame.H * 0.13
		botH := frame.H * 0.22
		rightW := frame.W * 0.16
		leftW := frame.W * 0.06
		pt.Fill(ui.Rect{X: frame.X, Y: frame.Y, W: frame.W, H: topH}, ui.RGB(0, 0, 0).Alpha(0.22), 0)
		pt.Fill(ui.Rect{X: frame.X, Y: frame.Y + frame.H - botH, W: frame.W, H: botH}, ui.RGB(0, 0, 0).Alpha(0.28), 0)
		pt.Fill(ui.Rect{X: frame.X + frame.W - rightW, Y: frame.Y + topH, W: rightW, H: frame.H - topH - botH}, ui.RGB(0, 0, 0).Alpha(0.22), 0)
		sx, sy := frame.X+leftW, frame.Y+topH
		sw, sh := frame.W-leftW-rightW, frame.H-topH-botH
		pt.Stroke(ui.Rect{X: sx, Y: sy, W: sw, H: sh}, danger, 1, 0)
		return
	}
	// Broadcast 90% action-safe and 80% title-safe boxes.
	ax, ay := frame.X+frame.W*0.05, frame.Y+frame.H*0.05
	pt.Stroke(ui.Rect{X: ax, Y: ay, W: frame.W * 0.9, H: frame.H * 0.9}, guide, 1, 0)
	tx, ty := frame.X+frame.W*0.10, frame.Y+frame.H*0.10
	pt.Stroke(ui.Rect{X: tx, Y: ty, W: frame.W * 0.8, H: frame.H * 0.8}, danger, 1, 0)
}

// sourceSurface is the source viewer: it always shares the exact same monitor
// surface + monitorTransport chrome as the Timeline viewer (programSurface) so
// switching between Timeline and Source, or displaying them side-by-side in
// split mode, keeps identical control height and layout with zero height drift.
func (a *NativeApp) sourceSurface(c *ui.Context, width float32) {
	p := &a.production
	m := p.monitorPlayer
	if m == nil {
		// Workbench media fallback: render the same black video canvas + unified
		// monitorTransport (never the taller workbench playerView/transportBar).
		surface := ui.Column(c).Grow(1).MinHeight(0).Background(ui.RGB(0, 0, 0)).Center().Clip().Role(ui.RoleImage).Label(locales.StudioSourceView())
		surface.Children(func() {
			switch {
			case a.mediaPath == "":
				monitorInk := ui.Hex("#8C8C96")
				if c.Preferences().HighContrast {
					monitorInk = c.Theme().TextMuted
				}
				icon(c, "file-video").Size(em(c, 28), em(c, 28)).TextColor(monitorInk)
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
				ui.Video(c, a.player.video).WidthPercent(float32(100/correction)).HeightPercent(100).MinWidth(0).MinHeight(0).Shrink(0).Fit(ui.Contain).Scale(float32(correction), 1)
			default:
				icon(c, "audio-lines").Size(em(c, 36), em(c, 36)).TextColor(ui.RGB(230, 230, 230))
			}
		})
		if surface.Clicked() && a.playbackAvailable() {
			a.togglePlayback()
		}
		a.syncPlayer(c)
		pos := time.Duration(math.Round(a.position * float64(time.Second)))
		length := time.Duration(math.Round(a.duration * float64(time.Second)))
		playing := a.player != nil && a.player.Playing()
		disabled := !a.playbackAvailable()
		a.monitorTransport(c, width, playing, pos, length, 30, disabled, false, a.togglePlayback, func(d time.Duration) {
			a.seekPlayback(d.Seconds())
		})
		return
	}
	surface := ui.Column(c).Grow(1).MinHeight(0).Background(ui.RGB(0, 0, 0)).Center().Clip().Role(ui.RoleImage).Label(locales.StudioSourceView())
	surface.Children(func() {
		if m.video != nil {
			ui.Video(c, m.video).Fill().Fit(ui.Contain)
		} else {
			icon(c, "audio-lines").Size(em(c, 36), em(c, 36)).TextColor(ui.RGB(230, 230, 230))
		}
		if err := m.Err(); err != nil {
			ui.Text(c, err.Error()).FontSize(em(c, captionSize)).TextColor(c.Theme().Danger).
				Background(ui.RGB(0, 0, 0).Alpha(0.75)).Padding(em(c, 4), em(c, 10)).Radius(em(c, 6)).
				Absolute().Bottom(em(c, 8)).Left(em(c, 12)).Right(em(c, 12)).Wrap()
		}
	})
	if surface.Clicked() && m.Ready() {
		p.toggleMonitor()
	}
	a.monitorTransport(c, width, m.Playing(), m.Position(), m.Duration(), 30, !m.Ready(), false, p.toggleMonitor, m.Seek)
	if !m.Ready() || m.Playing() {
		c.After(33 * time.Millisecond)
	}
}

// monitorTransport is the one unified transport shared by both the Timeline
// (program) viewer and the Source viewer: fixed scrub row height + fixed 32 DIP
// control row so Source and Timeline always match to the pixel and never jitter
// when toggling play/pause, subclip tools, or resize thresholds.
func (a *NativeApp) monitorTransport(c *ui.Context, width float32, playing bool, pos, length time.Duration, fps frameRate, disabled bool, isProgram bool, toggle func(), seek func(time.Duration)) {
	p := &a.production
	look := studioColors(c)
	t := c.Theme()
	srcAsset := a.activeSourceAsset()
	ui.Column(c).Shrink(0).Height(em(c, 76)).Padding(em(c, 8), em(c, 14), em(c, 10), em(c, 14)).Gap(em(c, 6)).Background(look.panel).Label(locales.A11yPlayerControls()).Children(func() {
		at := pos.Seconds()
		scrubRow := ui.Box(c).FillWidth().Height(em(c, 20)).AlignItems(ui.Center)
		scrubRow.Children(func() {
			lobeSlider(c, &at, 0, max(.001, length.Seconds())).FillWidth().Label(locales.PlayerPosition()).Disabled(disabled).OnChange(func() { seek(time.Duration(at * float64(time.Second))) })
		})
		if !isProgram && srcAsset != nil && srcAsset.hasSubclip() && length > 0 {
			inFrac := float32(srcAsset.markIn) / float32(max(int64(1), length.Milliseconds()))
			outMs := srcAsset.effectiveOut()
			outFrac := float32(outMs) / float32(max(int64(1), length.Milliseconds()))
			accent := t.Accent
			scrubRow.DrawOver(func(pt *ui.Painter, r ui.Rect) {
				x0 := r.X + clampF32(inFrac, 0, 1)*r.W
				x1 := r.X + clampF32(outFrac, 0, 1)*r.W
				if x1 > x0 {
					pt.Fill(ui.Rect{X: x0, Y: r.Y + r.H/2 - 3, W: max(2, x1-x0), H: 6}, accent.Alpha(0.32), 2)
				}
			})
		}
		ui.Grid(c).Height(em(c, 32)).ColumnTracks(ui.Fr(1), ui.FitContent(), ui.Fr(1)).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			seekKey := "mon-src-pos"
			if isProgram {
				seekKey = "mon-prog-pos"
			}
			onSeekSec := func(sec float64) { seek(time.Duration(math.Round(sec * float64(time.Second)))) }
			if width >= em(c, 700) {
				ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).MinWidth(0).JustifySelf(ui.Start).Children(func() {
					editableTimecode(c, seekKey, pos.Seconds(), length.Seconds(), em(c, 17), 700, t.Text, disabled, onSeekSec)
					ui.Text(c, "/").Font(monoFont).FontSize(em(c, captionSize)).TextColor(t.TextMuted.Alpha(0.75)).NoWrap()
					ui.Text(c, stamp(length.Seconds())).Font(monoFont).FontSize(em(c, captionSize)).FontFeatures("tnum").TextColor(t.TextMuted.Alpha(0.85)).NoWrap()
				})
			} else {
				editableTimecode(c, seekKey, pos.Seconds(), length.Seconds(), em(c, 14), 600, t.Text, disabled, onSeekSec).JustifySelf(ui.Start)
			}
			ui.Toolbar(c, func() {
				// A narrow viewer keeps the frame steps and play; the ends move
				// with Home and End.
				narrow := width < em(c, 420)
				if !narrow {
					toolIcon(c, locales.PlayerStart(), "skip-back").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.PlayerStart(), "Home")).Disabled(disabled).OnClick(func() { seek(0) })
				}
				toolIcon(c, locales.StudioPreviousFrame(), "chevron-left").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.StudioPreviousFrame(), "←")).Disabled(disabled).OnClick(func() {
					if playing {
						toggle()
					}
					seek(fps.step(pos, -1))
				})
				label, glyph := locales.PlayerPlay(), "play"
				if playing {
					label, glyph = locales.PlayerPause(), "pause"
				}
				playBtn := toolIcon(c, label, glyph).Size(em(c, 30), em(c, 30)).Radius(em(c, 6)).Tooltip(tooltipWithShortcut(label, "Space")).Disabled(disabled).OnClick(toggle)
				if !c.Preferences().HighContrast {
					ink := t.Text
					if disabled {
						ink = t.TextMuted
					}
					playBtn.Border(0, ui.Transparent).TextColor(ink)
					if !playBtn.Hovered() && !playBtn.Pressed() {
						playBtn.Background(ui.Transparent)
					}
				}
				toolIcon(c, locales.StudioNextFrame(), "chevron-right").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.StudioNextFrame(), "→")).Disabled(disabled).OnClick(func() {
					if playing {
						toggle()
					}
					seek(min(length, fps.step(pos, 1)))
				})
				if !narrow {
					toolIcon(c, locales.PlayerEnd(), "skip-forward").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.PlayerEnd(), "End")).Disabled(disabled).OnClick(func() { seek(length) })
				}
			}).Gap(em(c, 2)).Padding(0).AlignItems(ui.Center).JustifySelf(ui.Center)
			ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).JustifySelf(ui.End).Children(func() {
				if !isProgram && a.studioPage == 1 && srcAsset != nil && width >= em(c, 500) {
					a.sourceSubclipTools(c, srcAsset, pos, disabled)
				}
				if isProgram {
					if p.program != nil && width >= em(c, 640) {
						outputMeterBar(c, p.program.Meter(), look, func() {
							if p.program.audioSrc != nil && p.program.audioSrc.meter != nil {
								p.program.audioSrc.meter.Reset()
							}
						})
					}
					loopLabel := locales.PlayerLoop()
					if n := p.node(p.sequence); n != nil && n.RangeOut > n.RangeIn {
						loopLabel = locales.StudioLoopRange()
					}
					lb := toolIcon(c, loopLabel, "repeat").Size(em(c, 26), em(c, 26)).OnClick(func() {
						p.programLoop = !p.programLoop
						if p.program != nil {
							var ri, ro time.Duration
							if n := p.node(p.sequence); n != nil {
								ri, ro = time.Duration(n.RangeIn)*time.Millisecond, time.Duration(n.RangeOut)*time.Millisecond
							}
							p.program.SetLoop(p.programLoop, ri, ro)
						}
					})
					if p.programLoop {
						lb.Background(look.selected).TextColor(navigationInk(t))
					}
				}
				label, glyph := locales.PlayerMute(), "volume-2"
				if a.settings.Muted || a.settings.Volume == 0 {
					label, glyph = locales.PlayerUnmute(), "volume-x"
				}
				toolIcon(c, label, glyph).Size(em(c, 26), em(c, 26)).OnClick(func() { a.toggleMute(c.Now()) })
				if width >= em(c, 480) {
					volume := a.audibleVolume()
					lobeSlider(c, &volume, 0, 100).Width(em(c, 72)).Label(locales.PlayerVolume()).Tooltip(locales.PlayerVolumeValue(int(math.Round(volume)))).OnChange(func() { a.setVolume(volume, false, c.Now()) })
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
	case c.Shortcut(ui.Shift, ui.KeyLeft):
		p.program.Pause()
		a.seekProgram(fps.step(pos, -10))
	case c.Shortcut(ui.Shift, ui.KeyRight):
		p.program.Pause()
		a.seekProgram(fps.step(pos, 10))
	case c.Shortcut(0, ui.KeyLeft):
		p.program.Pause()
		a.seekProgram(fps.step(pos, -1))
	case c.Shortcut(0, ui.KeyRight):
		p.program.Pause()
		a.seekProgram(fps.step(pos, 1))
	case c.Shortcut(0, ui.KeyUp):
		p.program.Pause()
		a.seekProgram(p.jumpBoundary(pos, -1))
		p.edit.Reveal(p.playhead)
	case c.Shortcut(0, ui.KeyDown):
		p.program.Pause()
		a.seekProgram(p.jumpBoundary(pos, 1))
		p.edit.Reveal(p.playhead)
	case c.Shortcut(0, ui.KeyJ):
		p.program.Pause()
		a.seekProgram(max(0, pos-time.Second))
		p.edit.Reveal(p.playhead)
	case c.Shortcut(0, ui.KeyK):
		p.program.Pause()
	case c.Shortcut(0, ui.KeyL):
		if !p.program.Playing() {
			a.toggleProgram()
		} else {
			a.seekProgram(min(p.program.Duration(), pos+time.Second))
		}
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
