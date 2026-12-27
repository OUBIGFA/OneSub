package main

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

func adjustSliderRow(c *ui.Context, label string, value *float64, lo, hi float64, disabled bool, changed func()) {
	ui.Column(c).Gap(em(c, 4)).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
			muted(c, label).FontSize(em(c, captionSize)).Grow(1).MinWidth(0)
			pct := int(math.Round(*value * 100))
			txt := fmt.Sprintf("%+d%%", pct)
			if lo >= 0 {
				txt = fmt.Sprintf("%d%%", pct)
			} else if pct == 0 {
				txt = "0%"
			}
			ui.Text(c, txt).Font(monoFont).FontSize(em(c, captionSize)).FontFeatures("tnum").TextColor(c.Theme().TextMuted).Shrink(0)
		})
		if lobeSlider(c, value, lo, hi).FillWidth().Label(label).Disabled(disabled).Changed() {
			changed()
		}
	})
}

func labeledSliderRow(c *ui.Context, label, valueText string, value *float64, lo, hi float64, disabled bool, changed func()) {
	ui.Column(c).Gap(em(c, 4)).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
			muted(c, label).FontSize(em(c, captionSize)).Grow(1).MinWidth(0)
			ui.Text(c, valueText).Font(monoFont).FontSize(em(c, captionSize)).FontFeatures("tnum").TextColor(c.Theme().TextMuted).Shrink(0)
		})
		if lobeSlider(c, value, lo, hi).FillWidth().Label(label).Disabled(disabled).Changed() {
			changed()
		}
	})
}

func (a *NativeApp) clipInspectorTabs(c *ui.Context) {
	p := &a.production
	if _, ok := p.edit.ChosenMarker(); ok {
		return
	}
	i, ok := p.edit.Chosen()
	vCount, _ := p.trackCounts()
	if !ok || i >= len(p.clips) || isTitle(p.clips[i]) || isAudioLane(p.clips[i].Track, vCount) {
		return
	}
	tabs := strings.Split(locales.StudioInspectorTabs(), "|")
	if p.inspectorTab < 0 || p.inspectorTab >= len(tabs) {
		p.inspectorTab = 0
	}
	panelTabs(c, &p.inspectorTab, tabs...).Height(em(c, 32)).Label(locales.StudioClip())
}

func (a *NativeApp) clipInspector(c *ui.Context) {
	p := &a.production
	if mk, ok := p.edit.ChosenMarker(); ok {
		a.markerInspector(c, mk)
		return
	}
	i, ok := p.edit.Chosen()
	ok = ok && i < len(p.clips)
	if !ok {
		a.projectInspector(c)
		return
	}
	if p.isLaneLocked(p.clips[i].Track) {
		look := studioColors(c)
		ui.Row(c).Padding(em(c, 8), em(c, 12)).Gap(em(c, 6)).AlignItems(ui.Center).Background(look.warningSoft).InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
			ui.Text(c, locales.StudioTrackLockedHint()).FontSize(em(c, captionSize)).TextColor(c.Theme().Warning).Grow(1).MinWidth(0)
		})
		return
	}
	if isTitle(p.clips[i]) {
		a.titleInspector(c, i)
		return
	}
	vCount, _ := p.trackCounts()
	if isAudioLane(p.clips[i].Track, vCount) {
		a.audioClipInspector(c, i)
		return
	}
	a.videoClipInspector(c, i)
}

func (a *NativeApp) videoClipInspector(c *ui.Context, i int) {
	p := &a.production
	cl := &p.clips[i]
	ex := clipExtra(cl)
	tabs := strings.Split(locales.StudioInspectorTabs(), "|")
	if p.inspectorTab < 0 || p.inspectorTab >= len(tabs) {
		p.inspectorTab = 0
	}
	switch p.inspectorTab {
	case 1:
		a.clipTransformTab(c, i, ex)
	case 2:
		a.clipSpeedTab(c, i)
	case 3:
		a.clipColorTab(c, i)
	case 4:
		a.clipKeyframeTab(c, i, false)
	default:
		a.clipEditTab(c, i, ex)
	}
}

func (a *NativeApp) clipEditTab(c *ui.Context, i int, ex *sequenceClip) {
	p := &a.production
	cl := &p.clips[i]
	locked := p.isLaneLocked(cl.Track)
	a.clipTimingAndActions(c, i, true)
	inspectorBlock(c, locales.StudioFades(), nil, func() {
		maxFade := min(5.0, cl.Length.Seconds())
		fi := cl.FadeIn.Seconds()
		labeledSliderRow(c, locales.StudioFadeIn(), fmt.Sprintf("%.2fs", fi), &fi, 0, max(0.1, maxFade), locked, func() {
			cl.FadeIn = time.Duration(math.Round(clampF(fi, 0, maxFade)*1000)) * time.Millisecond
			p.noteEdit(locales.StudioFades())
			p.commitSequence()
		})
		fo := cl.FadeOut.Seconds()
		labeledSliderRow(c, locales.StudioFadeOut(), fmt.Sprintf("%.2fs", fo), &fo, 0, max(0.1, maxFade), locked, func() {
			cl.FadeOut = time.Duration(math.Round(clampF(fo, 0, maxFade)*1000)) * time.Millisecond
			p.noteEdit(locales.StudioFades())
			p.commitSequence()
		})
		curveNames := strings.Split(locales.StudioFadeCurves(), "|")
		var curveOpts []option
		for idx, id := range fadeCurves {
			curveOpts = append(curveOpts, option{id, curveNames[idx]})
		}
		designField(c, locales.StudioFadeCurve(), func() ui.Element {
			return idSelect(c, &ex.FadeCurve, curveOpts).Label(locales.StudioFadeCurve()).Disabled(locked).OnChange(func() {
				p.noteEdit(locales.StudioFadeCurve())
				p.commitSequence()
			})
		})
		transNames := strings.Split(locales.StudioTransitions(), "|")
		var transOpts []option
		for idx, id := range clipTransitions {
			transOpts = append(transOpts, option{id, transNames[idx]})
		}
		designField(c, locales.StudioTransition(), func() ui.Element {
			return idSelect(c, &cl.Transition, transOpts).Label(locales.StudioTransition()).Disabled(locked).OnChange(func() {
				if cl.Transition != "" && ex.TransDur <= 0 {
					ex.TransDur = 500
				}
				p.noteEdit(locales.StudioTransition())
				p.commitSequence()
			})
		})
		if cl.Transition != "" {
			td := float64(effectiveTransDur(ex.TransDur, cl.Length.Milliseconds())) / 1000
			maxTD := min(3.0, cl.Length.Seconds())
			labeledSliderRow(c, locales.StudioTransitionDur(), fmt.Sprintf("%.2fs", td), &td, 0.1, max(0.2, maxTD), locked, func() {
				ex.TransDur = int64(math.Round(clampF(td, 0.1, maxTD) * 1000))
				p.noteEdit(locales.StudioTransition())
				p.commitSequence()
			})
		}
	})
}

func (a *NativeApp) clipTransformTab(c *ui.Context, i int, ex *sequenceClip) {
	p := &a.production
	cl := &p.clips[i]
	locked := p.isLaneLocked(cl.Track)
	inspectorBlock(c, locales.StudioTransform(), nil, func() {
		if inlineSwitch(c, &cl.Fill, locales.StudioFillFrame()).Disabled(locked).Changed() {
			p.noteEdit(locales.StudioFillFrame())
			p.commitSequence()
		}
		op := effectiveOpacity(ex.Opacity) * 100
		labeledSliderRow(c, locales.StudioOpacity(), fmt.Sprintf("%.0f%%", op), &op, 0, 100, locked, func() {
			v := clampF(op/100, 0, 1)
			if math.Abs(v-1) < 0.005 {
				ex.Opacity = nil
				cl.Opacity = 1
			} else {
				ex.Opacity = &v
				cl.Opacity = v
			}
			p.noteEdit(locales.StudioOpacity())
			p.commitSequence()
		})
		sc := effectiveScale(ex.Scale) * 100
		labeledSliderRow(c, locales.StudioScale(), fmt.Sprintf("%.0f%%", sc), &sc, 10, 300, locked, func() {
			v := clampF(sc/100, 0.1, 4)
			if math.Abs(v-1) < 0.005 {
				ex.Scale = 0
			} else {
				ex.Scale = v
			}
			p.noteEdit(locales.StudioScale())
			p.commitSequence()
		})
		px := ex.PosX * 100
		labeledSliderRow(c, locales.StudioPosX(), fmt.Sprintf("%+.0f%%", px), &px, -100, 100, locked, func() {
			ex.PosX = clampF(px/100, -1, 1)
			p.noteEdit(locales.StudioPosX())
			p.commitSequence()
		})
		py := ex.PosY * 100
		labeledSliderRow(c, locales.StudioPosY(), fmt.Sprintf("%+.0f%%", py), &py, -100, 100, locked, func() {
			ex.PosY = clampF(py/100, -1, 1)
			p.noteEdit(locales.StudioPosY())
			p.commitSequence()
		})
		rot := ex.Rotation
		labeledSliderRow(c, locales.StudioRotation(), fmt.Sprintf("%.0f°", rot), &rot, -180, 180, locked, func() {
			ex.Rotation = clampF(math.Round(rot), -180, 180)
			p.noteEdit(locales.StudioRotation())
			p.commitSequence()
		})
		ui.Row(c).Gap(em(c, 8)).Children(func() {
			iconButton(c, locales.StudioRotate90(), "rotate-cw").Grow(1).Disabled(locked).OnClick(func() {
				next := ex.Rotation + 90
				if next > 180 {
					next -= 360
				}
				ex.Rotation = next
				p.noteEdit(locales.StudioRotation())
				p.commitSequence()
			})
			hasXform := cl.Fill || ex.Opacity != nil || ex.Scale != 0 || ex.PosX != 0 || ex.PosY != 0 || ex.Rotation != 0 || ex.FlipH || ex.FlipV || ex.BlendMode != "" || ex.MaskKind != ""
			lobeButton(c, locales.StudioReset()).Disabled(locked || !hasXform).OnClick(func() {
				cl.Fill, cl.Opacity = false, 1
				ex.Opacity, ex.Scale, ex.PosX, ex.PosY, ex.Rotation, ex.FlipH, ex.FlipV = nil, 0, 0, 0, 0, false, false
				ex.BlendMode, ex.MaskKind, ex.MaskSize, ex.MaskFeather, ex.MaskInvert = "", "", 0, 0, false
				p.noteEdit(locales.StudioReset())
				p.commitSequence()
			})
		})
		if inlineSwitch(c, &ex.FlipH, locales.StudioFlipH()).Disabled(locked).Changed() {
			p.noteEdit(locales.StudioFlipH())
			p.commitSequence()
		}
		if inlineSwitch(c, &ex.FlipV, locales.StudioFlipV()).Disabled(locked).Changed() {
			p.noteEdit(locales.StudioFlipV())
			p.commitSequence()
		}
		blendNames := strings.Split(locales.StudioBlendModes(), "|")
		var blendOpts []option
		for idx, id := range blendModes {
			blendOpts = append(blendOpts, option{id, blendNames[idx]})
		}
		designField(c, locales.StudioBlendMode(), func() ui.Element {
			return idSelect(c, &ex.BlendMode, blendOpts).Label(locales.StudioBlendMode()).Disabled(locked).OnChange(func() {
				p.noteEdit(locales.StudioBlendMode())
				p.commitSequence()
			})
		})
	})
	inspectorBlock(c, locales.StudioMask(), nil, func() {
		maskNames := strings.Split(locales.StudioMaskKinds(), "|")
		var maskOpts []option
		for idx, id := range maskKinds {
			maskOpts = append(maskOpts, option{id, maskNames[idx]})
		}
		designField(c, locales.StudioMask(), func() ui.Element {
			return idSelect(c, &ex.MaskKind, maskOpts).Label(locales.StudioMask()).Disabled(locked).OnChange(func() {
				if ex.MaskKind != "" && ex.MaskSize <= 0 {
					ex.MaskSize = 0.5
				}
				p.noteEdit(locales.StudioMask())
				p.commitSequence()
			})
		})
		if ex.MaskKind != "" {
			ms := effectiveMaskSize(ex.MaskSize) * 100
			labeledSliderRow(c, locales.StudioMaskSize(), fmt.Sprintf("%.0f%%", ms), &ms, 5, 100, locked, func() {
				ex.MaskSize = clampF(ms/100, 0.05, 1)
				p.noteEdit(locales.StudioMask())
				p.commitSequence()
			})
			mf := clampF(ex.MaskFeather, 0, 0.5) * 200
			labeledSliderRow(c, locales.StudioMaskFeather(), fmt.Sprintf("%.0f%%", mf), &mf, 0, 100, locked, func() {
				ex.MaskFeather = clampF(mf/200, 0, 0.5)
				p.noteEdit(locales.StudioMask())
				p.commitSequence()
			})
			if inlineSwitch(c, &ex.MaskInvert, locales.StudioMaskInvert()).Disabled(locked).Changed() {
				p.noteEdit(locales.StudioMask())
				p.commitSequence()
			}
		}
	})
}

func (a *NativeApp) clipSpeedTab(c *ui.Context, i int) {
	p := &a.production
	cl := &p.clips[i]
	locked := p.isLaneLocked(cl.Track)
	disabled := locked || cl.Freeze
	inspectorBlock(c, locales.StudioSpeed(), nil, func() {
		rate := cl.Rate()
		sliderPos := speedToSlider(rate)
		// CapCut-style logarithmic speed slider spanning 0.1x to 100x.
		labeledSliderRow(c, locales.StudioSpeedRate(), formatSpeedLabel(rate), &sliderPos, 0, 1, disabled, func() {
			p.setClipSpeed(i, sliderToSpeed(sliderPos))
		})
		ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).Children(func() {
			for _, mark := range []string{"0.1×", "1×", "4×", "10×", "100×"} {
				ui.Text(c, mark).Font(monoFont).FontSize(em(c, 10)).FontFeatures("tnum").TextColor(c.Theme().TextMuted.Alpha(0.75)).Grow(1).TextAlign(ui.Center)
			}
		})
		ui.Row(c).Gap(em(c, 4)).PaddingTop(em(c, 2)).Children(func() {
			for _, preset := range []float64{0.2, 0.5, 1, 2, 5, 10} {
				lbl := formatSpeedLabel(preset)
				b := lobeQuietButton(c.Key(lbl), lbl).Grow(1).MinHeight(em(c, 22)).Height(em(c, 22)).Padding(0, em(c, 2)).
					Font(monoFont).FontSize(em(c, 11)).FontFeatures("tnum").Disabled(disabled).
					OnClick(func() { p.setClipSpeed(i, preset) })
				if math.Abs(rate-preset) < 0.02 {
					b.Background(studioColors(c).selected).TextColor(navigationInk(c.Theme()))
				}
			}
		})
		spd := cl.Rate()
		designField(c, locales.StudioSpeedRate(), func() ui.Element {
			return lobeNumberInput(c, &spd, 0.1, 100, 0.1, disabled).Label(locales.StudioSpeedRate()).OnChange(func() {
				p.setClipSpeed(i, spd)
			})
		})
		curveNames := strings.Split(locales.StudioSpeedCurves(), "|")
		var opts []option
		for idx, id := range speedCurves {
			opts = append(opts, option{id, curveNames[idx]})
		}
		designField(c, locales.StudioSpeedCurve(), func() ui.Element {
			return idSelect(c, &cl.SpeedCurve, opts).Label(locales.StudioSpeedCurve()).Disabled(disabled).OnChange(func() {
				p.noteEdit(locales.StudioSpeedCurve())
				p.commitSequence()
			})
		})
		if inlineSwitch(c, &cl.Reverse, locales.StudioReverse()).Disabled(disabled).Changed() {
			p.noteEdit(locales.StudioReverse())
			p.commitSequence()
		}
		muted(c, locales.StudioSpeedSliderHint()).FontSize(em(c, 11)).Wrap()
	})
	a.clipTimingAndActions(c, i, true)
}

func (a *NativeApp) clipColorTab(c *ui.Context, i int) {
	p := &a.production
	cl := &p.clips[i]
	ex := clipExtra(cl)
	inspectorBlock(c, locales.StudioColor(), nil, func() {
		lookOpts := []option{{"", locales.StudioFollowSequence()}}
		for _, l := range looks {
			if l.id != "" {
				lookOpts = append(lookOpts, option{l.id, lookName(l.id)})
			}
		}
		designField(c, locales.StudioClipLook(), func() ui.Element {
			return idSelect(c, &ex.Look, lookOpts).Label(locales.StudioClipLook()).OnChange(func() {
				p.noteEdit(locales.StudioClipLook())
				p.commitSequence()
			})
		})
		var adj sequenceAdjust
		if ex.Adjust != nil {
			adj = *ex.Adjust
		}
		applyAdj := func() {
			if adjustIsZero(adj) {
				ex.Adjust = nil
			} else {
				cp := adj
				ex.Adjust = &cp
			}
			p.noteEdit(locales.StudioAdjustments())
			p.commitSequence()
		}
		adjustSliderRow(c, locales.StudioBrightness(), &adj.Brightness, -1, 1, false, applyAdj)
		adjustSliderRow(c, locales.StudioContrast(), &adj.Contrast, -1, 1, false, applyAdj)
		adjustSliderRow(c, locales.StudioSaturation(), &adj.Saturation, -1, 1, false, applyAdj)
		adjustSliderRow(c, locales.StudioWarmth(), &adj.Warmth, -1, 1, false, applyAdj)
		adjustSliderRow(c, locales.StudioVignette(), &adj.Vignette, 0, 1, false, applyAdj)
		effNames := strings.Split(locales.StudioEffects(), "|")
		var effOpts []option
		for idx, id := range clipEffects {
			effOpts = append(effOpts, option{id, effNames[idx]})
		}
		designField(c, locales.StudioEffect(), func() ui.Element {
			return idSelect(c, &ex.Effect, effOpts).Label(locales.StudioEffect()).OnChange(func() {
				if ex.Effect != "" && ex.EffectAmt == 0 {
					ex.EffectAmt = 0.6
				}
				p.noteEdit(locales.StudioEffect())
				p.commitSequence()
			})
		})
		if ex.Effect != "" {
			amt := ex.EffectAmt * 100
			labeledSliderRow(c, locales.StudioEffectAmount(), fmt.Sprintf("%.0f%%", amt), &amt, 5, 100, false, func() {
				ex.EffectAmt = clampF(amt/100, 0.05, 1)
				p.noteEdit(locales.StudioEffect())
				p.commitSequence()
			})
		}
		designField(c, locales.StudioCubeLUT(), func() ui.Element {
			return ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
				lutLabel := locales.StudioChooseLUT()
				if ex.LUTPath != "" {
					lutLabel = filepath.Base(ex.LUTPath)
				}
				lobeButton(c, lutLabel).Grow(1).MinWidth(0).OnClick(func() { a.chooseClipLUT(i) })
				if ex.LUTPath != "" {
					toolIcon(c, locales.StudioClearLUT(), "x").Size(em(c, 26), em(c, 26)).OnClick(func() {
						ex.LUTPath, ex.LUTIntensity = "", 0
						p.noteEdit(locales.StudioCubeLUT())
						p.commitSequence()
					})
				}
			})
		})
		if ex.LUTPath != "" {
			li := ex.LUTIntensity
			if li <= 0 {
				li = 1.0
			}
			pct := li * 100
			labeledSliderRow(c, locales.StudioLUTIntensity(), fmt.Sprintf("%.0f%%", pct), &pct, 5, 100, false, func() {
				ex.LUTIntensity = clampF(pct/100, 0.05, 1.0)
				p.noteEdit(locales.StudioCubeLUT())
				p.commitSequence()
			})
		}
		ui.Row(c).Gap(em(c, 8)).PaddingTop(em(c, 4)).Children(func() {
			lobeButton(c, locales.StudioCopyGrade()).Grow(1).OnClick(func() { p.copyGrade(i) })
			lobeButton(c, locales.StudioPasteGrade()).Grow(1).Disabled(p.copiedGrade == nil).OnClick(func() { p.pasteGrade(i) })
		})
		hasGrade := ex.Look != "" || ex.Adjust != nil || ex.Effect != "" || ex.LUTPath != ""
		lobeButton(c, locales.StudioReset()).FillWidth().Disabled(!hasGrade).OnClick(func() {
			ex.Look, ex.Adjust, ex.Effect, ex.EffectAmt, ex.LUTPath, ex.LUTIntensity = "", nil, "", 0, "", 0
			p.noteEdit(locales.StudioReset())
			p.commitSequence()
		})
	})
}

func (a *NativeApp) clipKeyframeTab(c *ui.Context, i int, audioOnly bool) {
	p := &a.production
	cl := &p.clips[i]
	ex := clipExtra(cl)
	inspectorBlock(c, locales.StudioKeyframes(), nil, func() {
		if len(ex.Keyframes) > 0 {
			relNow := (p.playhead - cl.Start).Milliseconds()
			ui.Row(c).Gap(em(c, 6)).Children(func() {
				lobeButton(c, locales.StudioPrevKeyframe()).Grow(1).OnClick(func() {
					best := int64(-1)
					for _, kf := range ex.Keyframes {
						if kf.At < relNow-10 && kf.At > best {
							best = kf.At
						}
					}
					if best >= 0 {
						a.seekProgram(cl.Start + time.Duration(best)*time.Millisecond)
					}
				})
				lobeButton(c, locales.StudioNextKeyframe()).Grow(1).OnClick(func() {
					best := int64(1 << 60)
					for _, kf := range ex.Keyframes {
						if kf.At > relNow+10 && kf.At < best {
							best = kf.At
						}
					}
					if best < int64(1<<60) {
						a.seekProgram(cl.Start + time.Duration(best)*time.Millisecond)
					}
				})
			})
		}
		inside := p.playhead >= cl.Start && p.playhead <= cl.End()
		relMs := max(int64(0), min(cl.Length.Milliseconds(), (p.playhead-cl.Start).Milliseconds()))
		if inside {
			inspectorRow(c, locales.StudioSourceTime(), timeline.Clock(time.Duration(relMs)*time.Millisecond))
			muted(c, locales.StudioKeyframeHint()).FontSize(em(c, captionSize)).Wrap()
		} else {
			muted(c, locales.StudioKeyframeOutside()).FontSize(em(c, captionSize)).Wrap()
		}
		curveNames := strings.Split(locales.StudioFadeCurves(), "|")
		easeID := fadeCurves[max(0, min(p.kfEase, len(fadeCurves)-1))]
		var easeOpts []option
		for idx, id := range fadeCurves {
			easeOpts = append(easeOpts, option{id, curveNames[idx]})
		}
		designField(c, locales.StudioFadeCurve(), func() ui.Element {
			return idSelect(c, &easeID, easeOpts).Label(locales.StudioFadeCurve()).OnChange(func() {
				if k := slices.Index(fadeCurves, easeID); k >= 0 {
					p.kfEase = k
				}
			})
		})
		paramNames := strings.Split(locales.StudioKeyframeParams(), "|")
		addKF := func(param string, val float64) {
			if !inside {
				return
			}
			updated := false
			for idx := range ex.Keyframes {
				if ex.Keyframes[idx].Param == param && (ex.Keyframes[idx].At-relMs) >= -25 && (ex.Keyframes[idx].At-relMs) <= 25 {
					ex.Keyframes[idx].Value = val
					ex.Keyframes[idx].Ease = easeID
					updated = true
					break
				}
			}
			if !updated {
				ex.Keyframes = append(ex.Keyframes, sequenceKeyframe{At: relMs, Param: param, Value: val, Ease: easeID})
			}
			p.noteEdit(locales.StudioKeyframes())
			p.syncClipExtras()
			p.commitSequence()
		}
		if audioOnly {
			lobeButton(c, locales.StudioAddKeyframe()+" · "+paramNames[5]).FillWidth().Disabled(!inside).OnClick(func() {
				addKF("volume", cl.Gain)
			})
		} else {
			ui.Column(c).Gap(em(c, 6)).Children(func() {
				ui.Row(c).Gap(em(c, 6)).Children(func() {
					lobeButton(c, paramNames[0]).Grow(1).Disabled(!inside).OnClick(func() { addKF("scale", effectiveScale(ex.Scale)) })
					lobeButton(c, paramNames[4]).Grow(1).Disabled(!inside).OnClick(func() { addKF("opacity", effectiveOpacity(ex.Opacity)) })
				})
				ui.Row(c).Gap(em(c, 6)).Children(func() {
					lobeButton(c, paramNames[1]).Grow(1).Disabled(!inside).OnClick(func() { addKF("x", ex.PosX) })
					lobeButton(c, paramNames[2]).Grow(1).Disabled(!inside).OnClick(func() { addKF("y", ex.PosY) })
					lobeButton(c, paramNames[3]).Grow(1).Disabled(!inside).OnClick(func() { addKF("rotation", ex.Rotation) })
				})
			})
		}
		if len(ex.Keyframes) > 0 {
			ui.Column(c).Gap(em(c, 4)).PaddingTop(em(c, 6)).Children(func() {
				for idx, kf := range ex.Keyframes {
					pIdx := max(0, slices.Index(keyframeParams, kf.Param))
					pLabel := paramNames[pIdx]
					ui.Row(c.Key(fmt.Sprintf("kf-%d", idx))).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
						lobeQuietButton(c, fmt.Sprintf("%s  %s · %.2f", timeline.Clock(time.Duration(kf.At)*time.Millisecond), pLabel, kf.Value)).
							Justify(ui.Start).Grow(1).MinWidth(0).OnClick(func() {
							a.seekProgram(cl.Start + time.Duration(kf.At)*time.Millisecond)
						})
						toolIcon(c, locales.StudioRemove(), "trash-2").Size(em(c, 26), em(c, 26)).OnClick(func() {
							ex.Keyframes = slices.Delete(ex.Keyframes, idx, idx+1)
							p.noteEdit(locales.StudioKeyframes())
							p.syncClipExtras()
							p.commitSequence()
						})
					})
				}
				lobeButton(c, locales.StudioClearKeyframes()).FillWidth().OnClick(func() {
					ex.Keyframes = nil
					p.noteEdit(locales.StudioClearKeyframes())
					p.syncClipExtras()
					p.commitSequence()
				})
			})
		}
	})
}

func (a *NativeApp) audioClipInspector(c *ui.Context, i int) {
	p := &a.production
	cl := &p.clips[i]
	ex := clipExtra(cl)
	inspectorBlock(c, locales.StudioAudio(), nil, func() {
		if inlineSwitch(c, &cl.Muted, locales.StudioMuteClip()).Changed() {
			p.noteEdit(locales.StudioMuteClip())
			p.commitSequence()
		}
		db := gainToDB(cl.Gain)
		dbLabel := fmt.Sprintf("%+.1f dB", db)
		if db <= -35.9 {
			dbLabel = "-∞ dB"
		}
		labeledSliderRow(c, locales.StudioVolumeDB(), dbLabel, &db, -36, 12, cl.Muted, func() {
			cl.Gain = dbToGain(db)
			p.noteEdit(locales.StudioVolumeDB())
			p.commitSequence()
		})
		maxFade := min(5.0, cl.Length.Seconds())
		fi := cl.FadeIn.Seconds()
		labeledSliderRow(c, locales.StudioFadeIn(), fmt.Sprintf("%.2fs", fi), &fi, 0, max(0.1, maxFade), false, func() {
			cl.FadeIn = time.Duration(math.Round(clampF(fi, 0, maxFade)*1000)) * time.Millisecond
			p.noteEdit(locales.StudioFades())
			p.commitSequence()
		})
		fo := cl.FadeOut.Seconds()
		labeledSliderRow(c, locales.StudioFadeOut(), fmt.Sprintf("%.2fs", fo), &fo, 0, max(0.1, maxFade), false, func() {
			cl.FadeOut = time.Duration(math.Round(clampF(fo, 0, maxFade)*1000)) * time.Millisecond
			p.noteEdit(locales.StudioFades())
			p.commitSequence()
		})
		curveNames := strings.Split(locales.StudioFadeCurves(), "|")
		var curveOpts []option
		for idx, id := range fadeCurves {
			curveOpts = append(curveOpts, option{id, curveNames[idx]})
		}
		designField(c, locales.StudioFadeCurve(), func() ui.Element {
			return idSelect(c, &ex.FadeCurve, curveOpts).Label(locales.StudioFadeCurve()).OnChange(func() {
				p.noteEdit(locales.StudioFadeCurve())
				p.commitSequence()
			})
		})
		eqNames := strings.Split(locales.StudioEQPresets(), "|")
		var eqOpts []option
		for idx, id := range eqPresets {
			eqOpts = append(eqOpts, option{id, eqNames[idx]})
		}
		designField(c, locales.StudioEQ(), func() ui.Element {
			return idSelect(c, &ex.EQ, eqOpts).Label(locales.StudioEQ()).OnChange(func() {
				p.noteEdit(locales.StudioEQ())
				p.commitSequence()
			})
		})
		videoCount, audioCount := p.trackCounts()
		if laneToTrackID(cl.Track, videoCount, audioCount) == audioTrackID(2) {
			if inlineSwitch(c, &ex.Duck, locales.StudioDuck()).Changed() {
				p.noteEdit(locales.StudioDuck())
				p.commitSequence()
			}
		}
		if inlineSwitch(c, &ex.Denoise, locales.StudioDenoise()).Changed() {
			if ex.Denoise && ex.DenoiseAmt <= 0 {
				ex.DenoiseAmt = 0.5
			}
			p.noteEdit(locales.StudioDenoise())
			p.commitSequence()
		}
		if ex.Denoise {
			dn := ex.DenoiseAmt * 100
			if dn <= 0 {
				dn = 50
			}
			labeledSliderRow(c, locales.StudioDenoiseAmount(), fmt.Sprintf("%.0f%%", dn), &dn, 10, 100, false, func() {
				ex.DenoiseAmt = clampF(dn/100, 0.1, 1.0)
				p.noteEdit(locales.StudioDenoise())
				p.commitSequence()
			})
		}
		if inlineSwitch(c, &ex.VoiceEnhance, locales.StudioVoiceEnhance()).Changed() {
			p.noteEdit(locales.StudioVoiceEnhance())
			p.commitSequence()
		}
		lobeButton(c, locales.StudioAutoLoudness()).FillWidth().Disabled(a.editActionBusy() || cl.Muted || p.source(cl.Input) == nil).OnClick(func() {
			a.autoBalanceClipLoudness(i)
		})
	})
	inspectorBlock(c, locales.StudioSpeed(), nil, func() {
		presets := []float64{0.5, 1, 1.5, 2}
		presetIdx := -1
		rate := cl.Rate()
		for k, v := range presets {
			if math.Abs(rate-v) < 0.02 {
				presetIdx = k
				break
			}
		}
		if segmentedFill(c, &presetIdx, "0.5×", "1×", "1.5×", "2×").Label(locales.StudioSpeedRate()).Changed() && presetIdx >= 0 {
			p.setClipSpeed(i, presets[presetIdx])
		}
		spd := cl.Rate()
		designField(c, locales.StudioSpeedRate(), func() ui.Element {
			return lobeNumberInput(c, &spd, 0.25, 4, 0.05, false).Label(locales.StudioSpeedRate()).OnChange(func() {
				p.setClipSpeed(i, spd)
			})
		})
		if inlineSwitch(c, &cl.Reverse, locales.StudioReverse()).Changed() {
			p.noteEdit(locales.StudioReverse())
			p.commitSequence()
		}
	})
	a.clipKeyframeTab(c, i, true)
	a.clipTimingAndActions(c, i, false)
}

func (a *NativeApp) clipTimingAndActions(c *ui.Context, i int, isVideo bool) {
	p := &a.production
	cl := &p.clips[i]
	locked := p.isLaneLocked(cl.Track)
	title := locales.StudioClip()
	if isVideo {
		// The active tab already names this section.
		title = ""
	}
	inspectorBlock(c, title, nil, func() {
		ui.Column(c).Gap(em(c, 2)).Children(func() {
			inspectorRow(c, locales.StudioSequence(), timeline.Clock(cl.Start)+" – "+timeline.Clock(cl.End()))
			srcOut := cl.In + time.Duration(sourceSpanMs(cl.Length.Milliseconds(), cl.Speed, cl.Freeze))*time.Millisecond
			inspectorRow(c, locales.StudioSourceClip(), timeline.Clock(cl.In)+" – "+timeline.Clock(srcOut))
			inspectorRow(c, locales.StudioLength(), timeline.Clock(cl.Length))
		})
		if inlineSwitch(c, &cl.Disabled, locales.StudioDisableClip()).Disabled(locked).Changed() {
			clipExtra(cl).Disabled = cl.Disabled
			p.noteEdit(locales.StudioDisableClip())
			p.commitSequence()
		}
		canSplit := p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond
		ui.Row(c).Gap(em(c, 8)).PaddingTop(em(c, 4)).Children(func() {
			iconButton(c, locales.StudioSplitShort(), "scissors").Tooltip(tooltipWithShortcut(locales.StudioSplit(), "S / Ctrl+B")).Grow(1).Disabled(locked || !canSplit).OnClick(func() { p.splitAtPlayhead() })
			iconButton(c, locales.StudioDuplicate(), "copy-check").Tooltip(tooltipWithShortcut(locales.StudioDuplicateClip(), "Ctrl+D")).Grow(1).Disabled(locked).OnClick(func() { p.duplicateClip(i) })
		})
		ui.Row(c).Gap(em(c, 8)).Children(func() {
			if isVideo {
				iconButton(c, locales.StudioFreeze(), "pause").Tooltip(tooltipWithShortcut(locales.StudioFreezeHint(), "F")).Grow(1).Disabled(locked || p.playhead < cl.Start || p.playhead > cl.End()).OnClick(func() { p.freezeAtPlayhead() })
			}
			iconButton(c, locales.StudioRemove(), "trash-2").Tooltip(tooltipWithShortcut(locales.StudioRemove(), "Delete")).Grow(1).Disabled(locked).OnClick(func() { p.deleteSelected(false) })
		})
		if isVideo && p.source(cl.Input) != nil && p.source(cl.Input).audio {
			lobeButton(c, locales.StudioDetachAudio()).FillWidth().Disabled(locked || !p.canDetachAudio(i)).OnClick(func() { p.detachAudio(i) })
		}
		if clipExtra(cl).hasCompound() {
			lobeButton(c, locales.StudioBreakCompound()).FillWidth().Disabled(locked).OnClick(func() {
				if n := p.node(p.sequence); n != nil {
					cid := clipExtra(cl).ID
					if idx := findClipID(n.Clips, cid); idx >= 0 {
						if next, err := breakApartCompoundInSlice(n.Clips, idx); err == nil {
							p.pushNodeEdit(locales.StudioBreakCompound())
							n.Clips = next
							p.invalidateSequence()
							p.restoreTimeline(n)
						}
					}
				}
			})
		}
		next := p.joinTarget(i)
		lobeButton(c, locales.StudioJoin()).FillWidth().Tooltip(locales.StudioJoinHint()).Disabled(locked || next < 0).OnClick(func() { p.join(i, next) })
	})
	inspectorBlock(c, locales.StudioRipple(), nil, func() {
		muted(c, locales.StudioRippleHint()).FontSize(em(c, captionSize)).Wrap()
		canTrim := p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond
		lobeButton(c, locales.StudioRippleIn()).FillWidth().Tooltip(tooltipWithShortcut(locales.StudioRippleIn(), "Q")).Disabled(locked || !canTrim).OnClick(func() { p.rippleTrimEdge(true) })
		lobeButton(c, locales.StudioRippleOut()).FillWidth().Tooltip(tooltipWithShortcut(locales.StudioRippleOut(), "W")).Disabled(locked || !canTrim).OnClick(func() { p.rippleTrimEdge(false) })
		iconButton(c, locales.StudioRipple(), "trash-2").FillWidth().Tooltip(tooltipWithShortcut(locales.StudioRippleHint(), "Shift+Delete")).Disabled(locked).OnClick(func() {
			p.noteEdit(locales.StudioRipple())
			p.ripple(cl.Start, cl.End())
		})
	})
}

func (a *NativeApp) titleInspector(c *ui.Context, i int) {
	p := &a.production
	cl := &p.clips[i]
	k := titleIndex(*cl)
	if k < 0 || k >= len(p.titles) {
		return
	}
	t := &p.titles[k]
	presetObj := titlePresets[max(0, titlePresetIndex(t.Preset))]
	inspectorBlock(c, "", nil, func() {
		lobeTextArea(c, &t.Text).Height(em(c, 88)).Label(locales.StudioTitleText()).Placeholder(locales.StudioTitleText()).OnChange(func() {
			cl.Name = t.Text
			if strings.TrimSpace(t.Text) != "" {
				p.noteEdit(locales.StudioTitleText())
				p.commitSequence()
			}
		})
		var names []option
		for _, preset := range titlePresets {
			names = append(names, option{preset.id, titlePresetName(preset.id)})
		}
		preset := presetObj.id
		designField(c, locales.StudioTitlePreset(), func() ui.Element {
			return idSelect(c, &preset, names).Label(locales.StudioTitlePreset()).OnChange(func() {
				t.Preset = preset
				t.Size, t.Color, t.Alignment = 0, "", 0
				p.noteEdit(locales.StudioTitlePreset())
				p.commitSequence()
			})
		})
		// Alignment: Top (8), Center (5), Bottom (2)
		alignVals := []int{8, 5, 2}
		curAlign := presetObj.alignment
		if t.Alignment >= 1 && t.Alignment <= 9 {
			curAlign = t.Alignment
		}
		alignIdx := 1
		switch (curAlign - 1) / 3 {
		case 2:
			alignIdx = 0
		case 0:
			alignIdx = 2
		}
		inspectorChoice(c, locales.StudioTitleAlign(), &alignIdx, strings.Split(locales.StudioTitleAligns(), "|"), false, func() {
			t.Alignment = alignVals[alignIdx]
			p.noteEdit(locales.StudioTitleAlign())
			p.commitSequence()
		})
		size := presetObj.size
		if t.Size > 0 {
			size = t.Size
		}
		labeledSliderRow(c, locales.StudioTitleSize(), fmt.Sprintf("%.0f", size), &size, 12, 72, false, func() {
			t.Size = math.Round(size)
			p.noteEdit(locales.StudioTitleSize())
			p.commitSequence()
		})
		swatches := []string{"#FFFFFF", "#FFD60A", "#38BDF8", "#FB7185", "#4ADE80", "#111827"}
		curColor := presetObj.color
		if t.Color != "" {
			curColor = t.Color
		}
		ui.Column(c).Gap(em(c, 6)).Children(func() {
			muted(c, locales.StudioTitleColor()).FontSize(em(c, captionSize))
			ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
				for _, hex := range swatches {
					chosen := strings.EqualFold(curColor, hex)
					sw := ui.ButtonBase(c.Key("tc-"+hex)).Size(em(c, 26), em(c, 26)).Radius(em(c, 7)).Center().Background(c.Theme().Surface).Cursor(ui.CursorPointer).Label(hex).OnClick(func() {
						t.Color = hex
						p.noteEdit(locales.StudioTitleColor())
						p.commitSequence()
					})
					if chosen {
						sw.Border(2, c.Theme().Accent)
					} else {
						sw.Border(1, c.Theme().Border)
					}
					sw.Children(func() {
						ui.Box(c).Size(em(c, 14), em(c, 14)).Radius(em(c, 7)).Background(ui.Hex(hex)).Border(1, c.Theme().Border.Alpha(0.6))
					})
				}
			})
		})
		animInNames := strings.Split(locales.StudioTitleAnimsIn(), "|")
		var inOpts []option
		for idx, id := range titleAnimsIn {
			inOpts = append(inOpts, option{id, animInNames[idx]})
		}
		designField(c, locales.StudioTitleAnimIn(), func() ui.Element {
			return idSelect(c, &t.AnimIn, inOpts).Label(locales.StudioTitleAnimIn()).OnChange(func() {
				p.noteEdit(locales.StudioTitleAnimIn())
				p.commitSequence()
			})
		})
		animHoldNames := strings.Split(locales.StudioTitleAnimsHold(), "|")
		var holdOpts []option
		for idx, id := range titleAnimsHold {
			holdOpts = append(holdOpts, option{id, animHoldNames[idx]})
		}
		designField(c, locales.StudioTitleAnimHold(), func() ui.Element {
			return idSelect(c, &t.AnimHold, holdOpts).Label(locales.StudioTitleAnimHold()).OnChange(func() {
				p.noteEdit(locales.StudioTitleAnimHold())
				p.commitSequence()
			})
		})
		animOutNames := strings.Split(locales.StudioTitleAnimsOut(), "|")
		var outOpts []option
		for idx, id := range titleAnimsOut {
			outOpts = append(outOpts, option{id, animOutNames[idx]})
		}
		designField(c, locales.StudioTitleAnimOut(), func() ui.Element {
			return idSelect(c, &t.AnimOut, outOpts).Label(locales.StudioTitleAnimOut()).OnChange(func() {
				p.noteEdit(locales.StudioTitleAnimOut())
				p.commitSequence()
			})
		})
		ui.Column(c).Gap(em(c, 2)).Children(func() {
			inspectorRow(c, locales.StudioSourceTime(), timeline.Clock(cl.Start))
			inspectorRow(c, locales.StudioLength(), timeline.Clock(cl.Length))
		})
		ui.Row(c).Gap(em(c, 8)).Children(func() {
			iconButton(c, locales.StudioDuplicate(), "copy-check").Grow(1).OnClick(func() { p.duplicateClip(i) })
			iconButton(c, locales.StudioRemove(), "trash-2").Grow(1).OnClick(func() { p.deleteSelected(false) })
		})
	})
}

func (a *NativeApp) markerInspector(c *ui.Context, idx int) {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || idx < 0 || idx >= len(n.Markers) {
		a.projectInspector(c)
		return
	}
	m := &n.Markers[idx]
	look := studioColors(c)
	inspectorBlock(c, "", nil, func() {
		inspectorRow(c, locales.StudioSourceTime(), timeline.Clock(time.Duration(m.At)*time.Millisecond))
		designField(c, locales.StudioMarkerName(), func() ui.Element {
			return lobeTextInput(c, &m.Label).Label(locales.StudioMarkerName()).Placeholder(locales.StudioMarkerName()).OnChange(func() {
				p.invalidateSequence()
			})
		})
		ui.Column(c).Gap(em(c, 6)).Children(func() {
			muted(c, locales.StudioMarkerColor()).FontSize(em(c, captionSize))
			ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
				for _, id := range markerColors {
					col := markerUIColor(c, look, id)
					sw := ui.ButtonBase(c.Key("mc-"+id)).Size(em(c, 22), em(c, 22)).Radius(em(c, 11)).Background(col).Cursor(ui.CursorPointer).Label(id).OnClick(func() {
						p.pushNodeEdit(locales.StudioMarkerColor())
						m.Color = id
						p.invalidateSequence()
					})
					if m.Color == id || (m.Color == "" && id == "amber") {
						sw.Border(2, c.Theme().Text)
					}
				}
			})
		})
		ui.Row(c).Gap(em(c, 8)).PaddingTop(em(c, 4)).Children(func() {
			lobeButton(c, locales.StudioJumpMarker()).Grow(1).OnClick(func() {
				t := time.Duration(m.At) * time.Millisecond
				a.seekProgram(t)
				p.edit.Reveal(t)
			})
			iconButton(c, locales.StudioRemove(), "trash-2").Grow(1).OnClick(func() { p.deleteMarker(idx) })
		})
	})
}

func (a *NativeApp) projectInspector(c *ui.Context) {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	inspectorBlock(c, locales.StudioFormat(), nil, func() {
		names := strings.Split(locales.StudioAspects(), "|")
		aspects := []option{{"", names[0]}}
		for i, id := range sequenceAspects {
			w, h := sequenceFrame(id, 0, 0)
			aspects = append(aspects, option{id, fmt.Sprintf("%s  %s · %d×%d", id, names[i+1], w, h)})
		}
		designField(c, locales.StudioAspect(), func() ui.Element {
			return idSelect(c, &n.Aspect, aspects).Label(locales.StudioAspect()).OnChange(p.invalidateSequence)
		})
		rates := make([]string, len(sequenceRates))
		for i, r := range sequenceRates {
			rates[i] = strconv.Itoa(r)
		}
		rate := slices.Index(sequenceRates, sequenceFPS(n.FPS))
		inspectorChoice(c, locales.StudioFrameRate(), &rate, rates, false, func() {
			n.FPS = sequenceRates[rate]
			p.invalidateSequence()
		})
	})
	inspectorBlock(c, locales.StudioCreateTools(), nil, func() {
		ui.Row(c).Gap(em(c, 8)).Children(func() {
			iconButton(c, locales.StudioCoverMake(), "palette").Grow(1).Disabled(a.editActionBusy()).OnClick(a.openCover)
			iconButton(c, locales.PrompterTitle(), "scroll-text").Grow(1).OnClick(a.openPrompter)
		})
	})
	inspectorBlock(c, locales.StudioEditRange(), nil, func() {
		hasRange := n.RangeOut > n.RangeIn
		if hasRange {
			ui.Column(c).Gap(em(c, 2)).Children(func() {
				inspectorRow(c, locales.StudioSourceTime(), timeline.Clock(time.Duration(n.RangeIn)*time.Millisecond))
				inspectorRow(c, locales.StudioTimelineOut(), timeline.Clock(time.Duration(n.RangeOut)*time.Millisecond))
				inspectorRow(c, locales.StudioLength(), timeline.Clock(time.Duration(n.RangeOut-n.RangeIn)*time.Millisecond))
			})
		}
		ui.Row(c).Gap(em(c, 8)).Children(func() {
			lobeButton(c, locales.StudioSetIn()).Tooltip(tooltipWithShortcut(locales.StudioSetIn(), "I")).Grow(1).OnClick(func() { p.setRangeIn(p.playhead) })
			lobeButton(c, locales.StudioSetOut()).Tooltip(tooltipWithShortcut(locales.StudioSetOut(), "O")).Grow(1).OnClick(func() { p.setRangeOut(p.playhead) })
		})
		if hasRange {
			ui.Row(c).Gap(em(c, 8)).Children(func() {
				lobeButton(c, locales.StudioRippleRange()).Grow(1).OnClick(p.rippleRange)
				lobeButton(c, locales.StudioClearRange()).Tooltip(tooltipWithShortcut(locales.StudioClearRange(), "Alt+X")).Grow(1).OnClick(p.clearRange)
			})
		}
	})
	if len(n.Markers) > 0 {
		inspectorBlock(c, locales.StudioMarkers(), nil, func() {
			ui.Column(c).Gap(em(c, 4)).Children(func() {
				for idx, m := range n.Markers {
					label := m.Label
					if label == "" {
						label = locales.StudioMarker()
					}
					ui.Row(c.Key(fmt.Sprintf("pmk-%d", idx))).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
						lobeQuietButton(c, timeline.Clock(time.Duration(m.At)*time.Millisecond)+"  "+label).Justify(ui.Start).Grow(1).MinWidth(0).OnClick(func() {
							t := time.Duration(m.At) * time.Millisecond
							a.seekProgram(t)
							p.edit.SelectMarker(idx)
							p.edit.Reveal(t)
						})
						toolIcon(c, locales.StudioRemove(), "trash-2").Size(em(c, 26), em(c, 26)).OnClick(func() { p.deleteMarker(idx) })
					})
				}
			})
		})
	}
	inspectorBlock(c, locales.StudioContents(), nil, func() {
		vCount, aCount := sequenceTrackCounts(n)
		media, titles := 0, 0
		for _, cl := range p.clips {
			switch {
			case cl.Input >= 0:
				media++
			case isTitle(cl):
				titles++
			}
		}
		ui.Column(c).Gap(em(c, 2)).Children(func() {
			inspectorRow(c, locales.StudioClip(), strconv.Itoa(media))
			inspectorRow(c, locales.StudioTitles(), strconv.Itoa(titles))
			inspectorRow(c, locales.StudioCaptionLines(), strconv.Itoa(len(a.timelineCaptions())))
			inspectorRow(c, "V / A", fmt.Sprintf("%dV · %dA", vCount, aCount))
			if len(n.Markers) > 0 {
				inspectorRow(c, locales.StudioMarkers(), strconv.Itoa(len(n.Markers)))
			}
			inspectorRow(c, locales.StudioLength(), timeline.Clock(p.end()))
		})
		ui.Row(c).Gap(em(c, 6)).PaddingTop(em(c, 4)).Children(func() {
			lobeButton(c, "+V").Tooltip(locales.StudioAddVideoTrack()).Label(locales.StudioAddVideoTrack()).Grow(1).MinHeight(em(c, 26)).Height(em(c, 26)).Disabled(vCount >= maxVideoTracks).OnClick(func() { p.addVideoTrack() })
			lobeButton(c, "+A").Tooltip(locales.StudioAddAudioTrack()).Label(locales.StudioAddAudioTrack()).Grow(1).MinHeight(em(c, 26)).Height(em(c, 26)).Disabled(aCount >= maxAudioTracks).OnClick(func() { p.addAudioTrack() })
		})
		lobeButton(c, locales.StudioAddAdjustmentLayer()).FillWidth().OnClick(func() {
			p.addAdjustmentLayer(p.playhead, 5*time.Second)
		})
	})
	inspectorBlock(c, locales.StudioLoudnessNorm(), nil, func() {
		if inlineSwitch(c, &p.loudness.Enabled, locales.StudioLoudnessNorm()).Changed() {
			if p.loudness.Enabled && p.loudness.Preset == "" {
				p.loudness = p.loudness.Normalized()
			}
		}
		if p.loudness.Enabled {
			presetIDs := []string{media.LoudnessPresetStreaming, media.LoudnessPresetPodcast, media.LoudnessPresetBroadcastEBU, media.LoudnessPresetBroadcastATSC}
			presetLabels := strings.Split(locales.StudioLoudnessPresets(), "|")
			opts := make([]option, 0, len(presetIDs))
			for idx, id := range presetIDs {
				lbl := id
				if idx < len(presetLabels) {
					lbl = presetLabels[idx]
				}
				opts = append(opts, option{id, lbl})
			}
			designField(c, locales.StudioLoudnessPreset(), func() ui.Element {
				return idSelect(c, &p.loudness.Preset, opts).Label(locales.StudioLoudnessPreset()).OnChange(func() {
					p.loudness = p.loudness.Normalized()
				})
			})
		}
	})
	inspectorBlock(c, locales.StudioCheckpoints(), nil, func() {
		lobeButton(c, locales.StudioSaveCheckpoint()).FillWidth().Disabled(a.store == nil).OnClick(func() {
			name := fmt.Sprintf("cp-%s", time.Now().Format("150405"))
			if _, err := a.handleNativeCheckpoint(checkpointRequest{Action: "save", Name: name}); err != nil {
				a.showError("checkpoint", err.Error())
			} else {
				a.status = locales.StudioSaveCheckpoint() + " " + name
			}
		})
		for idx, cp := range p.checkpoints {
			cpName := cp.Name
			ui.Row(c.Key(fmt.Sprintf("cp-%d", idx))).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
				lobeQuietButton(c, cpName).Justify(ui.Start).Grow(1).MinWidth(0).OnClick(func() {
					if _, err := a.handleNativeCheckpoint(checkpointRequest{Action: "restore", Name: cpName}); err != nil {
						a.showError("checkpoint", err.Error())
					}
				})
				toolIcon(c, locales.StudioRemove(), "trash-2").Size(em(c, 24), em(c, 24)).OnClick(func() {
					_, _ = a.handleNativeCheckpoint(checkpointRequest{Action: "delete", Name: cpName})
				})
			})
		}
		ui.Row(c).Gap(em(c, 8)).PaddingTop(em(c, 4)).Children(func() {
			lobeButton(c, locales.StudioExportFCPXML()).Grow(1).Disabled(a.editActionBusy()).OnClick(func() { a.exportSequenceExchange("fcpxml") })
			lobeButton(c, locales.StudioExportOTIO()).Grow(1).Disabled(a.editActionBusy()).OnClick(func() { a.exportSequenceExchange("otio") })
		})
	})
}

func markerUIColor(c *ui.Context, look studio, id string) ui.Color {
	t := c.Theme()
	switch id {
	case "accent":
		return t.Accent
	case "green":
		return t.Success
	case "red":
		return t.Danger
	case "violet":
		return look.violet
	default:
		return t.Warning
	}
}

func (a *NativeApp) chooseClipLUT(i int) {
	p := &a.production
	if i < 0 || i >= len(p.clips) {
		return
	}
	clipID := clipExtra(&p.clips[i]).ID
	a.runEdit(locales.StudioCubeLUT(), func(ctx context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Parent:  a.win,
			Title:   locales.StudioChooseLUT(),
			Filters: []mygo.FileFilter{{Name: "3D LUT (.cube)", Extensions: []string{"cube"}}},
		})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		if _, err := media.ValidateCubeLUT(paths[0]); err != nil {
			return nil, err
		}
		chosen := paths[0]
		return func() {
			idx := i
			if clipID != "" {
				idx = p.clipIndexByID(clipID)
			}
			if idx >= 0 && idx < len(p.clips) {
				ex := clipExtra(&p.clips[idx])
				ex.LUTPath = chosen
				if ex.LUTIntensity <= 0 {
					ex.LUTIntensity = 1.0
				}
				p.noteEdit(locales.StudioCubeLUT())
				p.commitSequence()
			}
		}, nil
	})
}

func (a *NativeApp) autoBalanceClipLoudness(i int) {
	p := &a.production
	if i < 0 || i >= len(p.clips) {
		return
	}
	cl := p.clips[i]
	clipID := clipExtra(&p.clips[i]).ID
	m := p.source(cl.Input)
	if m == nil || m.path == "" {
		return
	}
	ff := a.ffmpeg
	path := m.path
	inMs := cl.In.Milliseconds()
	durMs := sourceSpanMs(cl.Length.Milliseconds(), cl.Rate(), cl.Freeze)
	opts := p.loudness
	opts.Enabled = true
	opts = opts.Normalized()
	a.runEdit(locales.StudioAutoLoudness(), func(ctx context.Context) (func(), error) {
		meas, err := media.MeasureLoudness(ctx, ff, path, inMs, durMs)
		if err != nil {
			return nil, err
		}
		norm := media.ComputeNormalizationGain(meas, opts)
		return func() {
			idx := i
			if clipID != "" {
				idx = p.clipIndexByID(clipID)
			}
			if idx >= 0 && idx < len(p.clips) && meas.IsFinite() {
				targetGain := clampF(norm.LinearGain, 0.01, 16)
				if norm.Applied || math.Abs(p.clips[idx].Gain-targetGain) >= 0.005 {
					p.clips[idx].Gain = targetGain
					p.noteEdit(locales.StudioAutoLoudness())
					p.commitSequence()
				}
				a.status = fmt.Sprintf("%s %.1f LUFS (%+.1f dB)", locales.StudioAutoLoudness(), meas.IntegratedLUFS, norm.GainDB)
			}
		}, nil
	})
}

func (a *NativeApp) exportSequenceExchange(format string) {
	p := &a.production
	seq := p.node(p.sequence)
	if seq == nil {
		return
	}
	seqCopy := *seq
	seqCopy.Clips = cloneSequenceClips(seq.Clips)
	seqCopy.Titles = slices.Clone(seq.Titles)
	seqCopy.Markers = slices.Clone(seq.Markers)
	inputs := make([]string, len(seqCopy.Inputs))
	for idx := range seqCopy.Inputs {
		if src := p.source(idx); src != nil {
			inputs[idx] = src.path
		}
	}
	cues := a.timelineCaptions()
	w, h := sequenceFrame(seqCopy.Aspect, 1920, 1080)
	fps := sequenceFPS(seqCopy.FPS)
	ext := strings.ToLower(format)
	title := locales.StudioExportFCPXML()
	if ext == "otio" {
		title = locales.StudioExportOTIO()
	}
	a.runEdit(title, func(ctx context.Context) (func(), error) {
		dest, err := a.saveDialog(mygo.SaveDialogOptions{
			Parent:      a.win,
			Title:       title,
			DefaultPath: "sequence." + ext,
			Filters:     []mygo.FileFilter{{Name: strings.ToUpper(ext), Extensions: []string{ext}}},
		})
		if err != nil || dest == "" {
			return nil, err
		}
		if !strings.EqualFold(filepath.Ext(dest), "."+ext) {
			dest += "." + ext
		}
		if _, err := writeTimelineExchange(ext, dest, seqCopy, inputs, cues, w, h, fps); err != nil {
			return nil, err
		}
		return func() {
			a.status = title + " " + filepath.Base(dest)
		}, nil
	})
}
