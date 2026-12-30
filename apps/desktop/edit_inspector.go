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
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

func adjustSliderRow(label string, value *float64, lo, hi float64, disabled bool, changed func()) {
	ui.Column().Style(s.Gap(em(4))).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(em(8))).Children(func() {
			muted(label).Style(s.FontSize(em(captionSize)), s.Grow(1), s.MinWidth(0))
			pct := int(math.Round(*value * 100))
			txt := fmt.Sprintf("%+d%%", pct)
			if lo >= 0 {
				txt = fmt.Sprintf("%d%%", pct)
			} else if pct == 0 {
				txt = "0%"
			}
			ui.Text(txt).Style(s.Font(monoFont), s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
		lobeSlider(value, lo, hi).Style(s.Width(s.Fill)).Label(label).Disabled(disabled).OnChange(viewAction(func() {
			changed()
		}))
	})
}

func labeledSliderRow(label, valueText string, value *float64, lo, hi float64, disabled bool, changed func()) {
	ui.Column().Style(s.Gap(em(4))).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(em(8))).Children(func() {
			muted(label).Style(s.FontSize(em(captionSize)), s.Grow(1), s.MinWidth(0))
			ui.Text(valueText).Style(s.Font(monoFont), s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
		lobeSlider(value, lo, hi).Style(s.Width(s.Fill)).Label(label).Disabled(disabled).OnChange(viewAction(func() {
			changed()
		}))
	})
}

func (a *NativeApp) clipInspectorTabs() {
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
	if clipExtra(&p.clips[i]).Adjustment && len(tabs) >= 5 {
		tabs = []string{tabs[0], tabs[1], tabs[3], tabs[4]}
	}
	if p.inspectorTab < 0 || p.inspectorTab >= len(tabs) {
		p.inspectorTab = 0
	}
	panelTabs(&p.inspectorTab, tabs...).Style(s.Height(em(32))).Label(locales.StudioClip())
}

func (a *NativeApp) clipInspector() {
	p := &a.production
	if mk, ok := p.edit.ChosenMarker(); ok {
		a.markerInspector(mk)
		return
	}
	i, ok := p.edit.Chosen()
	ok = ok && i < len(p.clips)
	if !ok {
		a.projectInspector()
		return
	}
	if p.isLaneLocked(p.clips[i].Track) {
		look := studioColors()
		ui.Row().Style(s.Padding(em(8), em(12)), s.Gap(em(6)), s.Align(s.Center), s.Background(look.warningSoft), s.Shadow(s.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
			ui.Text(locales.StudioTrackLockedHint()).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.Warning), s.Grow(1), s.MinWidth(0))
		})
		return
	}
	if isTitle(p.clips[i]) {
		a.titleInspector(i)
		return
	}
	vCount, _ := p.trackCounts()
	if isAudioLane(p.clips[i].Track, vCount) {
		a.audioClipInspector(i)
		return
	}
	a.videoClipInspector(i)
}

func (a *NativeApp) videoClipInspector(i int) {
	p := &a.production
	cl := &p.clips[i]
	ex := clipExtra(cl)
	if ex.Adjustment {
		if p.inspectorTab < 0 || p.inspectorTab >= 4 {
			p.inspectorTab = 0
		}
		switch p.inspectorTab {
		case 1:
			a.clipTransformTab(i, ex)
		case 2:
			a.clipColorTab(i)
		case 3:
			a.clipKeyframeTab(i, false)
		default:
			a.clipEditTab(i, ex)
		}
		return
	}
	tabs := strings.Split(locales.StudioInspectorTabs(), "|")
	if p.inspectorTab < 0 || p.inspectorTab >= len(tabs) {
		p.inspectorTab = 0
	}
	switch p.inspectorTab {
	case 1:
		a.clipTransformTab(i, ex)
	case 2:
		a.clipSpeedTab(i)
	case 3:
		a.clipColorTab(i)
	case 4:
		a.clipKeyframeTab(i, false)
	default:
		a.clipEditTab(i, ex)
	}
}

func (a *NativeApp) clipEditTab(i int, ex *sequenceClip) {
	p := &a.production
	cl := &p.clips[i]
	locked := p.isLaneLocked(cl.Track)
	a.clipTimingAndActions(i, true)
	inspectorBlock(locales.StudioFades(), nil, func() {
		maxFade := min(5.0, cl.Length.Seconds())
		fi := cl.FadeIn.Seconds()
		labeledSliderRow(locales.StudioFadeIn(), fmt.Sprintf("%.2fs", fi), &fi, 0, max(0.1, maxFade), locked, func() {
			cl.FadeIn = time.Duration(math.Round(clampF(fi, 0, maxFade)*1000)) * time.Millisecond
			p.noteEdit(locales.StudioFades())
			p.commitSequence()
		})
		fo := cl.FadeOut.Seconds()
		labeledSliderRow(locales.StudioFadeOut(), fmt.Sprintf("%.2fs", fo), &fo, 0, max(0.1, maxFade), locked, func() {
			cl.FadeOut = time.Duration(math.Round(clampF(fo, 0, maxFade)*1000)) * time.Millisecond
			p.noteEdit(locales.StudioFades())
			p.commitSequence()
		})
		curveNames := strings.Split(locales.StudioFadeCurves(), "|")
		var curveOpts []option
		for idx, id := range fadeCurves {
			curveOpts = append(curveOpts, option{id, curveNames[idx]})
		}
		designField(locales.StudioFadeCurve(), func() ui.Element {
			return idSelect(&ex.FadeCurve, curveOpts).Label(locales.StudioFadeCurve()).Disabled(locked).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioFadeCurve())
				p.commitSequence()
			}))
		})
		if !ex.Adjustment {
			transNames := strings.Split(locales.StudioTransitions(), "|")
			var transOpts []option
			for idx, id := range clipTransitions {
				transOpts = append(transOpts, option{id, transNames[idx]})
			}
			designField(locales.StudioTransition(), func() ui.Element {
				return idSelect(&cl.Transition, transOpts).Label(locales.StudioTransition()).Disabled(locked).OnChange(viewAction(func() {
					if cl.Transition != "" && ex.TransDur <= 0 {
						ex.TransDur = 500
					}
					p.noteEdit(locales.StudioTransition())
					p.commitSequence()
				}))
			})
			if cl.Transition != "" {
				td := float64(effectiveTransDur(ex.TransDur, cl.Length.Milliseconds())) / 1000
				maxTD := min(3.0, cl.Length.Seconds())
				labeledSliderRow(locales.StudioTransitionDur(), fmt.Sprintf("%.2fs", td), &td, 0.1, max(0.2, maxTD), locked, func() {
					ex.TransDur = int64(math.Round(clampF(td, 0.1, maxTD) * 1000))
					p.noteEdit(locales.StudioTransition())
					p.commitSequence()
				})
			}
		}
	})
}

func (a *NativeApp) clipTransformTab(i int, ex *sequenceClip) {
	p := &a.production
	cl := &p.clips[i]
	locked := p.isLaneLocked(cl.Track)
	if ex.Adjustment {
		inspectorBlock(locales.StudioOpacity(), nil, func() {
			op := effectiveOpacity(ex.Opacity) * 100
			labeledSliderRow(locales.StudioOpacity(), fmt.Sprintf("%.0f%%", op), &op, 0, 100, locked, func() {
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
			lobeButton(locales.StudioReset()).Style(s.Width(s.Fill)).Disabled(locked || ex.Opacity == nil).OnClick(viewAction(func() {
				cl.Opacity = 1
				ex.Opacity = nil
				p.noteEdit(locales.StudioReset())
				p.commitSequence()
			}))
		})
		return
	}
	inspectorBlock(locales.StudioTransform(), nil, func() {
		inlineSwitch(&cl.Fill, locales.StudioFillFrame()).Disabled(locked).OnChange(viewAction(func() {
			p.noteEdit(locales.StudioFillFrame())
			p.commitSequence()
		}))
		op := effectiveOpacity(ex.Opacity) * 100
		labeledSliderRow(locales.StudioOpacity(), fmt.Sprintf("%.0f%%", op), &op, 0, 100, locked, func() {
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
		labeledSliderRow(locales.StudioScale(), fmt.Sprintf("%.0f%%", sc), &sc, 10, 300, locked, func() {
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
		labeledSliderRow(locales.StudioPosX(), fmt.Sprintf("%+.0f%%", px), &px, -100, 100, locked, func() {
			ex.PosX = clampF(px/100, -1, 1)
			p.noteEdit(locales.StudioPosX())
			p.commitSequence()
		})
		py := ex.PosY * 100
		labeledSliderRow(locales.StudioPosY(), fmt.Sprintf("%+.0f%%", py), &py, -100, 100, locked, func() {
			ex.PosY = clampF(py/100, -1, 1)
			p.noteEdit(locales.StudioPosY())
			p.commitSequence()
		})
		rot := ex.Rotation
		labeledSliderRow(locales.StudioRotation(), fmt.Sprintf("%.0f°", rot), &rot, -180, 180, locked, func() {
			ex.Rotation = clampF(math.Round(rot), -180, 180)
			p.noteEdit(locales.StudioRotation())
			p.commitSequence()
		})
		ui.Row().Style(s.Gap(em(8))).Children(func() {
			iconButton(locales.StudioRotate90(), "rotate-cw").Style(s.Grow(1)).Disabled(locked).OnClick(viewAction(func() {
				next := ex.Rotation + 90
				if next > 180 {
					next -= 360
				}
				ex.Rotation = next
				p.noteEdit(locales.StudioRotation())
				p.commitSequence()
			}))
			hasXform := cl.Fill || ex.Opacity != nil || ex.Scale != 0 || ex.PosX != 0 || ex.PosY != 0 || ex.Rotation != 0 || ex.FlipH || ex.FlipV || ex.BlendMode != "" || ex.MaskKind != ""
			lobeButton(locales.StudioReset()).Disabled(locked || !hasXform).OnClick(viewAction(func() {
				cl.Fill, cl.Opacity = false, 1
				ex.Opacity, ex.Scale, ex.PosX, ex.PosY, ex.Rotation, ex.FlipH, ex.FlipV = nil, 0, 0, 0, 0, false, false
				ex.BlendMode, ex.MaskKind, ex.MaskSize, ex.MaskFeather, ex.MaskInvert = "", "", 0, 0, false
				p.noteEdit(locales.StudioReset())
				p.commitSequence()
			}))
		})
		inlineSwitch(&ex.FlipH, locales.StudioFlipH()).Disabled(locked).OnChange(viewAction(func() {
			p.noteEdit(locales.StudioFlipH())
			p.commitSequence()
		}))
		inlineSwitch(&ex.FlipV, locales.StudioFlipV()).Disabled(locked).OnChange(viewAction(func() {
			p.noteEdit(locales.StudioFlipV())
			p.commitSequence()
		}))
		blendNames := strings.Split(locales.StudioBlendModes(), "|")
		var blendOpts []option
		for idx, id := range blendModes {
			blendOpts = append(blendOpts, option{id, blendNames[idx]})
		}
		designField(locales.StudioBlendMode(), func() ui.Element {
			return idSelect(&ex.BlendMode, blendOpts).Label(locales.StudioBlendMode()).Disabled(locked).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioBlendMode())
				p.commitSequence()
			}))
		})
	})
	inspectorBlock(locales.StudioMask(), nil, func() {
		maskNames := strings.Split(locales.StudioMaskKinds(), "|")
		var maskOpts []option
		for idx, id := range maskKinds {
			maskOpts = append(maskOpts, option{id, maskNames[idx]})
		}
		designField(locales.StudioMask(), func() ui.Element {
			return idSelect(&ex.MaskKind, maskOpts).Label(locales.StudioMask()).Disabled(locked).OnChange(viewAction(func() {
				if ex.MaskKind != "" && ex.MaskSize <= 0 {
					ex.MaskSize = 0.5
				}
				p.noteEdit(locales.StudioMask())
				p.commitSequence()
			}))
		})
		if ex.MaskKind != "" {
			ms := effectiveMaskSize(ex.MaskSize) * 100
			labeledSliderRow(locales.StudioMaskSize(), fmt.Sprintf("%.0f%%", ms), &ms, 5, 100, locked, func() {
				ex.MaskSize = clampF(ms/100, 0.05, 1)
				p.noteEdit(locales.StudioMask())
				p.commitSequence()
			})
			mf := clampF(ex.MaskFeather, 0, 0.5) * 200
			labeledSliderRow(locales.StudioMaskFeather(), fmt.Sprintf("%.0f%%", mf), &mf, 0, 100, locked, func() {
				ex.MaskFeather = clampF(mf/200, 0, 0.5)
				p.noteEdit(locales.StudioMask())
				p.commitSequence()
			})
			inlineSwitch(&ex.MaskInvert, locales.StudioMaskInvert()).Disabled(locked).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioMask())
				p.commitSequence()
			}))
		}
	})
}

func (a *NativeApp) clipSpeedTab(i int) {
	c := ui.Current()
	p := &a.production
	cl := &p.clips[i]
	locked := p.isLaneLocked(cl.Track)
	disabled := locked || cl.Freeze
	inspectorBlock(locales.StudioSpeed(), nil, func() {
		rate := cl.Rate()
		sliderPos := speedToSlider(rate)
		// CapCut-style logarithmic speed slider spanning 0.1x to 100x.
		labeledSliderRow(locales.StudioSpeedRate(), formatSpeedLabel(rate), &sliderPos, 0, 1, disabled, func() {
			p.setClipSpeed(i, sliderToSpeed(sliderPos))
		})
		ui.Row().Style(s.Gap(em(4)), s.Align(s.Center)).Children(func() {
			for _, mark := range []string{"0.1×", "1×", "4×", "10×", "100×"} {
				ui.Text(mark).Style(s.Font(monoFont), s.FontSize(em(10)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted.Alpha(0.75)), s.Grow(1), s.TextAlign(s.Center))
			}
		})
		ui.Row().Style(s.Gap(em(4)), s.Padding(em(2), 0, 0, 0)).Children(func() {
			for _, preset := range []float64{0.2, 0.5, 1, 2, 5, 10} {
				lbl := formatSpeedLabel(preset)
				b := lobeQuietButton(lbl).Style(s.Grow(1), s.MinHeight(em(22)), s.Height(em(22)), s.Padding(0, em(2)), s.Font(monoFont), s.FontSize(em(11)), s.FontFeatures("tnum")).Disabled(disabled).
					OnClick(viewAction(func() { p.setClipSpeed(i, preset) }))
				if math.Abs(rate-preset) < 0.02 {
					b.Style(s.Background(studioColors().selected)).Style(s.TextColor(navigationInk(c.Theme())))
				}
			}
		})
		spd := cl.Rate()
		designField(locales.StudioSpeedRate(), func() ui.Element {
			return lobeNumberInput(&spd, 0.1, 100, 0.1, disabled, func() {
				p.setClipSpeed(i, spd)
			}).Label(locales.StudioSpeedRate())
		})
		curveNames := strings.Split(locales.StudioSpeedCurves(), "|")
		var opts []option
		for idx, id := range speedCurves {
			opts = append(opts, option{id, curveNames[idx]})
		}
		designField(locales.StudioSpeedCurve(), func() ui.Element {
			return idSelect(&cl.SpeedCurve, opts).Label(locales.StudioSpeedCurve()).Disabled(disabled).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioSpeedCurve())
				p.commitSequence()
			}))
		})
		inlineSwitch(&cl.Reverse, locales.StudioReverse()).Disabled(disabled).OnChange(viewAction(func() {
			p.noteEdit(locales.StudioReverse())
			p.commitSequence()
		}))
		muted(locales.StudioSpeedSliderHint()).Style(s.FontSize(em(11)), s.Wrap(true))
	})
	a.clipTimingAndActions(i, true)
}

func (a *NativeApp) clipColorTab(i int) {
	p := &a.production
	cl := &p.clips[i]
	ex := clipExtra(cl)
	inspectorBlock(locales.StudioColor(), nil, func() {
		lookOpts := []option{{"", locales.StudioFollowSequence()}}
		for _, l := range looks {
			if l.id != "" {
				lookOpts = append(lookOpts, option{l.id, lookName(l.id)})
			}
		}
		designField(locales.StudioClipLook(), func() ui.Element {
			return idSelect(&ex.Look, lookOpts).Label(locales.StudioClipLook()).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioClipLook())
				p.commitSequence()
			}))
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
		adjustSliderRow(locales.StudioBrightness(), &adj.Brightness, -1, 1, false, applyAdj)
		adjustSliderRow(locales.StudioContrast(), &adj.Contrast, -1, 1, false, applyAdj)
		adjustSliderRow(locales.StudioSaturation(), &adj.Saturation, -1, 1, false, applyAdj)
		adjustSliderRow(locales.StudioWarmth(), &adj.Warmth, -1, 1, false, applyAdj)
		adjustSliderRow(locales.StudioVignette(), &adj.Vignette, 0, 1, false, applyAdj)
		effNames := strings.Split(locales.StudioEffects(), "|")
		var effOpts []option
		for idx, id := range clipEffects {
			effOpts = append(effOpts, option{id, effNames[idx]})
		}
		designField(locales.StudioEffect(), func() ui.Element {
			return idSelect(&ex.Effect, effOpts).Label(locales.StudioEffect()).OnChange(viewAction(func() {
				if ex.Effect != "" && ex.EffectAmt == 0 {
					ex.EffectAmt = 0.6
				}
				p.noteEdit(locales.StudioEffect())
				p.commitSequence()
			}))
		})
		if ex.Effect != "" {
			amt := ex.EffectAmt * 100
			labeledSliderRow(locales.StudioEffectAmount(), fmt.Sprintf("%.0f%%", amt), &amt, 5, 100, false, func() {
				ex.EffectAmt = clampF(amt/100, 0.05, 1)
				p.noteEdit(locales.StudioEffect())
				p.commitSequence()
			})
		}
		designField(locales.StudioCubeLUT(), func() ui.Element {
			return ui.Row().Style(s.Gap(em(6)), s.Align(s.Center)).Children(func() {
				lutLabel := locales.StudioChooseLUT()
				if ex.LUTPath != "" {
					lutLabel = filepath.Base(ex.LUTPath)
				}
				lobeButton(lutLabel).Style(s.Grow(1), s.MinWidth(0)).OnClick(viewAction(func() { a.chooseClipLUT(i) }))
				if ex.LUTPath != "" {
					svgToolIcon(locales.StudioClearLUT(), lucide.X(), em(26)).OnClick(viewAction(func() {
						ex.LUTPath, ex.LUTIntensity = "", 0
						p.noteEdit(locales.StudioCubeLUT())
						p.commitSequence()
					}))
				}
			})
		})
		if ex.LUTPath != "" {
			li := ex.LUTIntensity
			if li <= 0 {
				li = 1.0
			}
			pct := li * 100
			labeledSliderRow(locales.StudioLUTIntensity(), fmt.Sprintf("%.0f%%", pct), &pct, 5, 100, false, func() {
				ex.LUTIntensity = clampF(pct/100, 0.05, 1.0)
				p.noteEdit(locales.StudioCubeLUT())
				p.commitSequence()
			})
		}
		ui.Row().Style(s.Gap(em(8)), s.Padding(em(4), 0, 0, 0)).Children(func() {
			lobeButton(locales.StudioCopyGrade()).Style(s.Grow(1)).OnClick(viewAction(func() { p.copyGrade(i) }))
			lobeButton(locales.StudioPasteGrade()).Style(s.Grow(1)).Disabled(p.copiedGrade == nil).OnClick(viewAction(func() { p.pasteGrade(i) }))
		})
		hasGrade := ex.Look != "" || ex.Adjust != nil || ex.Effect != "" || ex.LUTPath != ""
		lobeButton(locales.StudioReset()).Style(s.Width(s.Fill)).Disabled(!hasGrade).OnClick(viewAction(func() {
			ex.Look, ex.Adjust, ex.Effect, ex.EffectAmt, ex.LUTPath, ex.LUTIntensity = "", nil, "", 0, "", 0
			p.noteEdit(locales.StudioReset())
			p.commitSequence()
		}))
	})
}

func (a *NativeApp) clipKeyframeTab(i int, audioOnly bool) {
	p := &a.production
	cl := &p.clips[i]
	ex := clipExtra(cl)
	inspectorBlock(locales.StudioKeyframes(), nil, func() {
		if len(ex.Keyframes) > 0 {
			relNow := (p.playhead - cl.Start).Milliseconds()
			ui.Row().Style(s.Gap(em(6))).Children(func() {
				lobeButton(locales.StudioPrevKeyframe()).Style(s.Grow(1)).OnClick(viewAction(func() {
					best := int64(-1)
					for _, kf := range ex.Keyframes {
						if kf.At < relNow-10 && kf.At > best {
							best = kf.At
						}
					}
					if best >= 0 {
						a.seekProgram(cl.Start + time.Duration(best)*time.Millisecond)
					}
				}))
				lobeButton(locales.StudioNextKeyframe()).Style(s.Grow(1)).OnClick(viewAction(func() {
					best := int64(1 << 60)
					for _, kf := range ex.Keyframes {
						if kf.At > relNow+10 && kf.At < best {
							best = kf.At
						}
					}
					if best < int64(1<<60) {
						a.seekProgram(cl.Start + time.Duration(best)*time.Millisecond)
					}
				}))
			})
		}
		inside := p.playhead >= cl.Start && p.playhead <= cl.End()
		relMs := max(int64(0), min(cl.Length.Milliseconds(), (p.playhead-cl.Start).Milliseconds()))
		if inside {
			inspectorRow(locales.StudioSourceTime(), timeline.Clock(time.Duration(relMs)*time.Millisecond))
			muted(locales.StudioKeyframeHint()).Style(s.FontSize(em(captionSize)), s.Wrap(true))
		} else {
			muted(locales.StudioKeyframeOutside()).Style(s.FontSize(em(captionSize)), s.Wrap(true))
		}
		curveNames := strings.Split(locales.StudioFadeCurves(), "|")
		easeID := fadeCurves[max(0, min(p.kfEase, len(fadeCurves)-1))]
		var easeOpts []option
		for idx, id := range fadeCurves {
			easeOpts = append(easeOpts, option{id, curveNames[idx]})
		}
		designField(locales.StudioFadeCurve(), func() ui.Element {
			return idSelect(&easeID, easeOpts).Label(locales.StudioFadeCurve()).OnChange(viewAction(func() {
				if k := slices.Index(fadeCurves, easeID); k >= 0 {
					p.kfEase = k
				}
			}))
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
			lobeButton(locales.StudioAddKeyframe() + " · " + paramNames[5]).Style(s.Width(s.Fill)).Disabled(!inside).OnClick(viewAction(func() {
				addKF("volume", cl.Gain)
			}))
		} else if ex.Adjustment {
			lobeButton(locales.StudioAddKeyframe() + " · " + paramNames[4]).Style(s.Width(s.Fill)).Disabled(!inside).OnClick(viewAction(func() {
				addKF("opacity", effectiveOpacity(ex.Opacity))
			}))
		} else {
			ui.Column().Style(s.Gap(em(6))).Children(func() {
				ui.Row().Style(s.Gap(em(6))).Children(func() {
					lobeButton(paramNames[0]).Style(s.Grow(1)).Disabled(!inside).OnClick(viewAction(func() { addKF("scale", effectiveScale(ex.Scale)) }))
					lobeButton(paramNames[4]).Style(s.Grow(1)).Disabled(!inside).OnClick(viewAction(func() { addKF("opacity", effectiveOpacity(ex.Opacity)) }))
				})
				ui.Row().Style(s.Gap(em(6))).Children(func() {
					lobeButton(paramNames[1]).Style(s.Grow(1)).Disabled(!inside).OnClick(viewAction(func() { addKF("x", ex.PosX) }))
					lobeButton(paramNames[2]).Style(s.Grow(1)).Disabled(!inside).OnClick(viewAction(func() { addKF("y", ex.PosY) }))
					lobeButton(paramNames[3]).Style(s.Grow(1)).Disabled(!inside).OnClick(viewAction(func() { addKF("rotation", ex.Rotation) }))
				})
			})
		}
		if len(ex.Keyframes) > 0 {
			ui.Column().Style(s.Gap(em(4)), s.Padding(em(6), 0, 0, 0)).Children(func() {
				for idx, kf := range ex.Keyframes {
					pIdx := max(0, slices.Index(keyframeParams, kf.Param))
					pLabel := paramNames[pIdx]
					ui.Row().Key(fmt.Sprintf("kf-%d", idx)).Style(s.Gap(em(6)), s.Align(s.Center)).Children(func() {
						lobeQuietButton(fmt.Sprintf("%s  %s · %.2f", timeline.Clock(time.Duration(kf.At)*time.Millisecond), pLabel, kf.Value)).
							Style(s.Justify(s.Start), s.Grow(1), s.MinWidth(0)).OnClick(viewAction(func() {
							a.seekProgram(cl.Start + time.Duration(kf.At)*time.Millisecond)
						}))
						toolIcon(locales.StudioRemove(), "trash-2").Style(s.Width(em(26)), s.Height(em(26))).OnClick(viewAction(func() {
							ex.Keyframes = slices.Delete(ex.Keyframes, idx, idx+1)
							p.noteEdit(locales.StudioKeyframes())
							p.syncClipExtras()
							p.commitSequence()
						}))
					})
				}
				lobeButton(locales.StudioClearKeyframes()).Style(s.Width(s.Fill)).OnClick(viewAction(func() {
					ex.Keyframes = nil
					p.noteEdit(locales.StudioClearKeyframes())
					p.syncClipExtras()
					p.commitSequence()
				}))
			})
		}
	})
}

func (a *NativeApp) audioClipInspector(i int) {
	p := &a.production
	cl := &p.clips[i]
	ex := clipExtra(cl)
	inspectorBlock(locales.StudioAudio(), nil, func() {
		inlineSwitch(&cl.Muted, locales.StudioMuteClip()).OnChange(viewAction(func() {
			p.noteEdit(locales.StudioMuteClip())
			p.commitSequence()
		}))
		db := gainToDB(cl.Gain)
		dbLabel := fmt.Sprintf("%+.1f dB", db)
		if db <= -35.9 {
			dbLabel = "-∞ dB"
		}
		labeledSliderRow(locales.StudioVolumeDB(), dbLabel, &db, -36, 12, cl.Muted, func() {
			cl.Gain = dbToGain(db)
			p.noteEdit(locales.StudioVolumeDB())
			p.commitSequence()
		})
		maxFade := min(5.0, cl.Length.Seconds())
		fi := cl.FadeIn.Seconds()
		labeledSliderRow(locales.StudioFadeIn(), fmt.Sprintf("%.2fs", fi), &fi, 0, max(0.1, maxFade), false, func() {
			cl.FadeIn = time.Duration(math.Round(clampF(fi, 0, maxFade)*1000)) * time.Millisecond
			p.noteEdit(locales.StudioFades())
			p.commitSequence()
		})
		fo := cl.FadeOut.Seconds()
		labeledSliderRow(locales.StudioFadeOut(), fmt.Sprintf("%.2fs", fo), &fo, 0, max(0.1, maxFade), false, func() {
			cl.FadeOut = time.Duration(math.Round(clampF(fo, 0, maxFade)*1000)) * time.Millisecond
			p.noteEdit(locales.StudioFades())
			p.commitSequence()
		})
		curveNames := strings.Split(locales.StudioFadeCurves(), "|")
		var curveOpts []option
		for idx, id := range fadeCurves {
			curveOpts = append(curveOpts, option{id, curveNames[idx]})
		}
		designField(locales.StudioFadeCurve(), func() ui.Element {
			return idSelect(&ex.FadeCurve, curveOpts).Label(locales.StudioFadeCurve()).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioFadeCurve())
				p.commitSequence()
			}))
		})
		eqNames := strings.Split(locales.StudioEQPresets(), "|")
		var eqOpts []option
		for idx, id := range eqPresets {
			eqOpts = append(eqOpts, option{id, eqNames[idx]})
		}
		designField(locales.StudioEQ(), func() ui.Element {
			return idSelect(&ex.EQ, eqOpts).Label(locales.StudioEQ()).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioEQ())
				p.commitSequence()
			}))
		})
		videoCount, audioCount := p.trackCounts()
		if laneToTrackID(cl.Track, videoCount, audioCount) == audioTrackID(2) {
			inlineSwitch(&ex.Duck, locales.StudioDuck()).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioDuck())
				p.commitSequence()
			}))
		}
		inlineSwitch(&ex.Denoise, locales.StudioDenoise()).OnChange(viewAction(func() {
			if ex.Denoise && ex.DenoiseAmt <= 0 {
				ex.DenoiseAmt = 0.5
			}
			p.noteEdit(locales.StudioDenoise())
			p.commitSequence()
		}))
		if ex.Denoise {
			dn := ex.DenoiseAmt * 100
			if dn <= 0 {
				dn = 50
			}
			labeledSliderRow(locales.StudioDenoiseAmount(), fmt.Sprintf("%.0f%%", dn), &dn, 10, 100, false, func() {
				ex.DenoiseAmt = clampF(dn/100, 0.1, 1.0)
				p.noteEdit(locales.StudioDenoise())
				p.commitSequence()
			})
		}
		inlineSwitch(&ex.VoiceEnhance, locales.StudioVoiceEnhance()).OnChange(viewAction(func() {
			p.noteEdit(locales.StudioVoiceEnhance())
			p.commitSequence()
		}))
		lobeButton(locales.StudioAutoLoudness()).Style(s.Width(s.Fill)).Disabled(a.editActionBusy() || cl.Muted || p.source(cl.Input) == nil).OnClick(viewAction(func() {
			a.autoBalanceClipLoudness(i)
		}))
	})
	inspectorBlock(locales.StudioSpeed(), nil, func() {
		presets := []float64{0.5, 1, 1.5, 2}
		presetIdx := -1
		rate := cl.Rate()
		for k, v := range presets {
			if math.Abs(rate-v) < 0.02 {
				presetIdx = k
				break
			}
		}
		segmentedFill(&presetIdx, "0.5×", "1×", "1.5×", "2×").Label(locales.StudioSpeedRate()).OnChange(viewAction(func() {
			if !(presetIdx >= 0) {
				return
			}
			p.setClipSpeed(i, presets[presetIdx])
		}))
		spd := cl.Rate()
		designField(locales.StudioSpeedRate(), func() ui.Element {
			return lobeNumberInput(&spd, 0.25, 4, 0.05, false, func() {
				p.setClipSpeed(i, spd)
			}).Label(locales.StudioSpeedRate())
		})
		inlineSwitch(&cl.Reverse, locales.StudioReverse()).OnChange(viewAction(func() {
			p.noteEdit(locales.StudioReverse())
			p.commitSequence()
		}))
	})
	a.clipKeyframeTab(i, true)
	a.clipTimingAndActions(i, false)
}

func (a *NativeApp) clipTimingAndActions(i int, isVideo bool) {
	p := &a.production
	cl := &p.clips[i]
	locked := p.isLaneLocked(cl.Track)
	title := locales.StudioClip()
	if isVideo {
		// The active tab already names this section.
		title = ""
	}
	inspectorBlock(title, nil, func() {
		ui.Column().Style(s.Gap(em(2))).Children(func() {
			inspectorRow(locales.StudioSequence(), timeline.Clock(cl.Start)+" – "+timeline.Clock(cl.End()))
			srcOut := cl.In + time.Duration(sourceSpanMs(cl.Length.Milliseconds(), cl.Speed, cl.Freeze))*time.Millisecond
			inspectorRow(locales.StudioSourceClip(), timeline.Clock(cl.In)+" – "+timeline.Clock(srcOut))
			inspectorRow(locales.StudioLength(), timeline.Clock(cl.Length))
		})
		inlineSwitch(&cl.Disabled, locales.StudioDisableClip()).Disabled(locked).OnChange(viewAction(func() {
			clipExtra(cl).Disabled = cl.Disabled
			p.noteEdit(locales.StudioDisableClip())
			p.commitSequence()
		}))
		canSplit := p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond
		ui.Row().Style(s.Gap(em(8)), s.Padding(em(4), 0, 0, 0)).Children(func() {
			iconButton(locales.StudioSplitShort(), "scissors").Tooltip(tooltipWithShortcut(locales.StudioSplit(), "S / Ctrl+B")).Style(s.Grow(1)).Disabled(locked || !canSplit).OnClick(viewAction(func() { p.splitAtPlayhead() }))
			iconButton(locales.StudioDuplicate(), "copy-check").Tooltip(tooltipWithShortcut(locales.StudioDuplicateClip(), "Ctrl+D")).Style(s.Grow(1)).Disabled(locked).OnClick(viewAction(func() { p.duplicateClip(i) }))
		})
		ui.Row().Style(s.Gap(em(8))).Children(func() {
			if isVideo && cl.Input >= 0 {
				iconButton(locales.StudioFreeze(), "pause").Tooltip(tooltipWithShortcut(locales.StudioFreezeHint(), "F")).Style(s.Grow(1)).Disabled(locked || p.playhead < cl.Start || p.playhead > cl.End()).OnClick(viewAction(func() { p.freezeAtPlayhead() }))
			}
			iconButton(locales.StudioRemove(), "trash-2").Tooltip(tooltipWithShortcut(locales.StudioRemove(), "Delete")).Style(s.Grow(1)).Disabled(locked).OnClick(viewAction(func() { p.deleteSelected(false) }))
		})
		if isVideo && p.source(cl.Input) != nil && p.source(cl.Input).audio {
			lobeButton(locales.StudioDetachAudio()).Style(s.Width(s.Fill)).Disabled(locked || !p.canDetachAudio(i)).OnClick(viewAction(func() { p.detachAudio(i) }))
		}
		if clipExtra(cl).hasCompound() {
			lobeButton(locales.StudioBreakCompound()).Style(s.Width(s.Fill)).Disabled(locked).OnClick(viewAction(func() {
				if n := p.node(p.sequence); n != nil {
					cid := clipExtra(cl).ID
					if idx := findClipID(n.Clips, cid); idx >= 0 {
						if next, err := breakApartCompoundInSlice(n.Clips, idx); err == nil {
							a.clearError("compound")
							p.pushNodeEdit(locales.StudioBreakCompound())
							n.Clips = next
							p.invalidateSequence()
							p.restoreTimeline(n)
						} else {
							a.showError("compound", err.Error())
						}
					}
				}
			}))
		}
		next := p.joinTarget(i)
		lobeButton(locales.StudioJoin()).Style(s.Width(s.Fill)).Tooltip(locales.StudioJoinHint()).Disabled(locked || next < 0).OnClick(viewAction(func() { p.join(i, next) }))
	})
	inspectorBlock(locales.StudioRipple(), nil, func() {
		muted(locales.StudioRippleHint()).Style(s.FontSize(em(captionSize)), s.Wrap(true))
		canTrim := p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond
		lobeButton(locales.StudioRippleIn()).Style(s.Width(s.Fill)).Tooltip(tooltipWithShortcut(locales.StudioRippleIn(), "Q")).Disabled(locked || !canTrim).OnClick(viewAction(func() { p.rippleTrimEdge(true) }))
		lobeButton(locales.StudioRippleOut()).Style(s.Width(s.Fill)).Tooltip(tooltipWithShortcut(locales.StudioRippleOut(), "W")).Disabled(locked || !canTrim).OnClick(viewAction(func() { p.rippleTrimEdge(false) }))
		iconButton(locales.StudioRipple(), "trash-2").Style(s.Width(s.Fill)).Tooltip(tooltipWithShortcut(locales.StudioRippleHint(), "Shift+Delete")).Disabled(locked).OnClick(viewAction(func() {
			p.deleteSelected(true)
		}))
	})
}

func (a *NativeApp) titleInspector(i int) {
	p := &a.production
	cl := &p.clips[i]
	k := titleIndex(*cl)
	if k < 0 || k >= len(p.titles) {
		return
	}
	t := &p.titles[k]
	presetObj := titlePresets[max(0, titlePresetIndex(t.Preset))]
	inspectorBlock("", nil, func() {
		lobeTextArea(&t.Text).Style(s.Height(em(88))).Label(locales.StudioTitleText()).Placeholder(locales.StudioTitleText()).OnChange(viewAction(func() {
			cl.Name = t.Text
			if strings.TrimSpace(t.Text) != "" {
				p.noteEdit(locales.StudioTitleText())
				p.commitSequence()
			}
		}))
		var names []option
		for _, preset := range titlePresets {
			names = append(names, option{preset.id, titlePresetName(preset.id)})
		}
		preset := presetObj.id
		designField(locales.StudioTitlePreset(), func() ui.Element {
			return idSelect(&preset, names).Label(locales.StudioTitlePreset()).OnChange(viewAction(func() {
				t.Preset = preset
				t.Size, t.Color, t.Alignment = 0, "", 0
				p.noteEdit(locales.StudioTitlePreset())
				p.commitSequence()
			}))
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
		inspectorChoice(locales.StudioTitleAlign(), &alignIdx, strings.Split(locales.StudioTitleAligns(), "|"), false, func() {
			t.Alignment = alignVals[alignIdx]
			p.noteEdit(locales.StudioTitleAlign())
			p.commitSequence()
		})
		size := presetObj.size
		if t.Size > 0 {
			size = t.Size
		}
		labeledSliderRow(locales.StudioTitleSize(), fmt.Sprintf("%.0f", size), &size, 12, 72, false, func() {
			t.Size = math.Round(size)
			p.noteEdit(locales.StudioTitleSize())
			p.commitSequence()
		})
		swatches := []string{"#FFFFFF", "#FFD60A", "#38BDF8", "#FB7185", "#4ADE80", "#111827"}
		curColor := presetObj.color
		if t.Color != "" {
			curColor = t.Color
		}
		ui.Column().Style(s.Gap(em(6))).Children(func() {
			muted(locales.StudioTitleColor()).Style(s.FontSize(em(captionSize)))
			ui.Row().Style(s.Gap(em(6)), s.Align(s.Center)).Children(func() {
				for _, hex := range swatches {
					chosen := strings.EqualFold(curColor, hex)
					sw := ui.ButtonBase().Key("tc-"+hex).Style(s.Width(em(26)), s.Height(em(26)), s.Radius(em(7)), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Surface), s.Cursor(s.CursorPointer)).Label(hex).OnClick(viewAction(func() {
						t.Color = hex
						p.noteEdit(locales.StudioTitleColor())
						p.commitSequence()
					}))
					if chosen {
						sw.Style(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
					} else {
						sw.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					}
					sw.Children(func() {
						ui.Box().Style(s.Width(em(14)), s.Height(em(14)), s.Radius(em(7)), s.Background(s.Hex(hex)), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6)))
					})
				}
			})
		})
		animInNames := strings.Split(locales.StudioTitleAnimsIn(), "|")
		var inOpts []option
		for idx, id := range titleAnimsIn {
			inOpts = append(inOpts, option{id, animInNames[idx]})
		}
		designField(locales.StudioTitleAnimIn(), func() ui.Element {
			return idSelect(&t.AnimIn, inOpts).Label(locales.StudioTitleAnimIn()).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioTitleAnimIn())
				p.commitSequence()
			}))
		})
		animHoldNames := strings.Split(locales.StudioTitleAnimsHold(), "|")
		var holdOpts []option
		for idx, id := range titleAnimsHold {
			holdOpts = append(holdOpts, option{id, animHoldNames[idx]})
		}
		designField(locales.StudioTitleAnimHold(), func() ui.Element {
			return idSelect(&t.AnimHold, holdOpts).Label(locales.StudioTitleAnimHold()).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioTitleAnimHold())
				p.commitSequence()
			}))
		})
		animOutNames := strings.Split(locales.StudioTitleAnimsOut(), "|")
		var outOpts []option
		for idx, id := range titleAnimsOut {
			outOpts = append(outOpts, option{id, animOutNames[idx]})
		}
		designField(locales.StudioTitleAnimOut(), func() ui.Element {
			return idSelect(&t.AnimOut, outOpts).Label(locales.StudioTitleAnimOut()).OnChange(viewAction(func() {
				p.noteEdit(locales.StudioTitleAnimOut())
				p.commitSequence()
			}))
		})
		ui.Column().Style(s.Gap(em(2))).Children(func() {
			inspectorRow(locales.StudioSourceTime(), timeline.Clock(cl.Start))
			inspectorRow(locales.StudioLength(), timeline.Clock(cl.Length))
		})
		ui.Row().Style(s.Gap(em(8))).Children(func() {
			iconButton(locales.StudioDuplicate(), "copy-check").Style(s.Grow(1)).OnClick(viewAction(func() { p.duplicateClip(i) }))
			iconButton(locales.StudioRemove(), "trash-2").Style(s.Grow(1)).OnClick(viewAction(func() { p.deleteSelected(false) }))
		})
	})
}

func (a *NativeApp) markerInspector(idx int) {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || idx < 0 || idx >= len(n.Markers) {
		a.projectInspector()
		return
	}
	m := &n.Markers[idx]
	look := studioColors()
	inspectorBlock("", nil, func() {
		inspectorRow(locales.StudioSourceTime(), timeline.Clock(time.Duration(m.At)*time.Millisecond))
		designField(locales.StudioMarkerName(), func() ui.Element {
			return lobeTextInput(&m.Label).Label(locales.StudioMarkerName()).Placeholder(locales.StudioMarkerName()).OnChange(viewAction(func() {
				p.invalidateSequence()
			}))
		})
		ui.Column().Style(s.Gap(em(6))).Children(func() {
			muted(locales.StudioMarkerColor()).Style(s.FontSize(em(captionSize)))
			ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
				for _, id := range markerColors {
					col := markerUIColor(look, id)
					sw := ui.ButtonBase().Key("mc-"+id).Style(s.Width(em(22)), s.Height(em(22)), s.Radius(em(11)), s.Background(col), s.Cursor(s.CursorPointer)).Label(id).OnClick(viewAction(func() {
						p.pushNodeEdit(locales.StudioMarkerColor())
						m.Color = id
						p.invalidateSequence()
					}))
					if m.Color == id || (m.Color == "" && id == "amber") {
						sw.Style(s.BorderWidth(2), s.BorderColor(s.Palette.Text))
					}
				}
			})
		})
		ui.Row().Style(s.Gap(em(8)), s.Padding(em(4), 0, 0, 0)).Children(func() {
			lobeButton(locales.StudioJumpMarker()).Style(s.Grow(1)).OnClick(viewAction(func() {
				t := time.Duration(m.At) * time.Millisecond
				a.seekProgram(t)
				p.edit.Reveal(t)
			}))
			iconButton(locales.StudioRemove(), "trash-2").Style(s.Grow(1)).OnClick(viewAction(func() { p.deleteMarker(idx) }))
		})
	})
}

func (a *NativeApp) projectInspector() {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	inspectorBlock(locales.StudioFormat(), nil, func() {
		names := strings.Split(locales.StudioAspects(), "|")
		aspects := []option{{"", names[0]}}
		for i, id := range sequenceAspects {
			w, h := sequenceFrame(id, 0, 0)
			aspects = append(aspects, option{id, fmt.Sprintf("%s  %s · %d×%d", id, names[i+1], w, h)})
		}
		designField(locales.StudioAspect(), func() ui.Element {
			return idSelect(&n.Aspect, aspects).Label(locales.StudioAspect()).OnChange(viewAction(p.invalidateSequence))
		})
		rates := make([]string, len(sequenceRates))
		for i, r := range sequenceRates {
			rates[i] = strconv.Itoa(r)
		}
		rate := slices.Index(sequenceRates, sequenceFPS(n.FPS))
		inspectorChoice(locales.StudioFrameRate(), &rate, rates, false, func() {
			n.FPS = sequenceRates[rate]
			p.invalidateSequence()
		})
	})
	inspectorBlock(locales.StudioCreateTools(), nil, func() {
		ui.Row().Style(s.Gap(em(8))).Children(func() {
			iconButton(locales.StudioCoverMake(), "palette").Style(s.Grow(1)).Disabled(a.editActionBusy()).OnClick(viewAction(a.openCover))
			iconButton(locales.PrompterTitle(), "scroll-text").Style(s.Grow(1)).OnClick(viewAction(a.openPrompter))
		})
	})
	inspectorBlock(locales.StudioEditRange(), nil, func() {
		hasRange := n.RangeOut > n.RangeIn
		if hasRange {
			ui.Column().Style(s.Gap(em(2))).Children(func() {
				inspectorRow(locales.StudioSourceTime(), timeline.Clock(time.Duration(n.RangeIn)*time.Millisecond))
				inspectorRow(locales.StudioTimelineOut(), timeline.Clock(time.Duration(n.RangeOut)*time.Millisecond))
				inspectorRow(locales.StudioLength(), timeline.Clock(time.Duration(n.RangeOut-n.RangeIn)*time.Millisecond))
			})
		}
		ui.Row().Style(s.Gap(em(8))).Children(func() {
			lobeButton(locales.StudioSetIn()).Tooltip(tooltipWithShortcut(locales.StudioSetIn(), "I")).Style(s.Grow(1)).OnClick(viewAction(func() { p.setRangeIn(p.playhead) }))
			lobeButton(locales.StudioSetOut()).Tooltip(tooltipWithShortcut(locales.StudioSetOut(), "O")).Style(s.Grow(1)).OnClick(viewAction(func() { p.setRangeOut(p.playhead) }))
		})
		if hasRange {
			ui.Row().Style(s.Gap(em(8))).Children(func() {
				lobeButton(locales.StudioRippleRange()).Style(s.Grow(1)).OnClick(viewAction(p.rippleRange))
				lobeButton(locales.StudioClearRange()).Tooltip(tooltipWithShortcut(locales.StudioClearRange(), "Alt+X")).Style(s.Grow(1)).OnClick(viewAction(p.clearRange))
			})
		}
	})
	if len(n.Markers) > 0 {
		inspectorBlock(locales.StudioMarkers(), nil, func() {
			ui.Column().Style(s.Gap(em(4))).Children(func() {
				for idx, m := range n.Markers {
					label := m.Label
					if label == "" {
						label = locales.StudioMarker()
					}
					ui.Row().Key(fmt.Sprintf("pmk-%d", idx)).Style(s.Gap(em(6)), s.Align(s.Center)).Children(func() {
						lobeQuietButton(timeline.Clock(time.Duration(m.At)*time.Millisecond)+"  "+label).Style(s.Justify(s.Start), s.Grow(1), s.MinWidth(0)).OnClick(viewAction(func() {
							t := time.Duration(m.At) * time.Millisecond
							a.seekProgram(t)
							p.edit.SelectMarker(idx)
							p.edit.Reveal(t)
						}))
						toolIcon(locales.StudioRemove(), "trash-2").Style(s.Width(em(26)), s.Height(em(26))).OnClick(viewAction(func() { p.deleteMarker(idx) }))
					})
				}
			})
		})
	}
	inspectorBlock(locales.StudioContents(), nil, func() {
		vCount, aCount := sequenceTrackCounts(n)
		media, titles := 0, 0
		for _, cl := range p.clips {
			switch {
			case cl.Track >= laneMedia:
				media++
			case isTitle(cl):
				titles++
			}
		}
		ui.Column().Style(s.Gap(em(2))).Children(func() {
			inspectorRow(locales.StudioClip(), strconv.Itoa(media))
			inspectorRow(locales.StudioTitles(), strconv.Itoa(titles))
			inspectorRow(locales.StudioCaptionLines(), strconv.Itoa(len(a.timelineCaptions())))
			inspectorRow("V / A", fmt.Sprintf("%dV · %dA", vCount, aCount))
			if len(n.Markers) > 0 {
				inspectorRow(locales.StudioMarkers(), strconv.Itoa(len(n.Markers)))
			}
			inspectorRow(locales.StudioLength(), timeline.Clock(p.end()))
		})
		ui.Row().Style(s.Gap(em(6)), s.Padding(em(4), 0, 0, 0)).Children(func() {
			lobeButton("+V").Tooltip(locales.StudioAddVideoTrack()).Label(locales.StudioAddVideoTrack()).Style(s.Grow(1), s.MinHeight(em(26)), s.Height(em(26))).Disabled(vCount >= maxVideoTracks).OnClick(viewAction(func() { p.addVideoTrack() }))
			lobeButton("+A").Tooltip(locales.StudioAddAudioTrack()).Label(locales.StudioAddAudioTrack()).Style(s.Grow(1), s.MinHeight(em(26)), s.Height(em(26))).Disabled(aCount >= maxAudioTracks).OnClick(viewAction(func() { p.addAudioTrack() }))
		})
		lobeButton(locales.StudioAddAdjustmentLayer()).Style(s.Width(s.Fill)).OnClick(viewAction(func() {
			p.addAdjustmentLayer(p.playhead, 5*time.Second)
		}))
	})
	inspectorBlock(locales.StudioLoudnessNorm(), nil, func() {
		inlineSwitch(&p.loudness.Enabled, locales.StudioLoudnessNorm()).OnChange(viewAction(func() {
			if p.loudness.Enabled && p.loudness.Preset == "" {
				p.loudness = p.loudness.Normalized()
			}
		}))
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
			designField(locales.StudioLoudnessPreset(), func() ui.Element {
				return idSelect(&p.loudness.Preset, opts).Label(locales.StudioLoudnessPreset()).OnChange(viewAction(func() {
					p.loudness = p.loudness.Normalized()
				}))
			})
		}
	})
	inspectorBlock(locales.StudioCheckpoints(), nil, func() {
		lobeButton(locales.StudioSaveCheckpoint()).Style(s.Width(s.Fill)).Disabled(a.store == nil).OnClick(viewAction(func() {
			name := fmt.Sprintf("cp-%s", time.Now().Format("150405"))
			if _, err := a.handleNativeCheckpoint(checkpointRequest{Action: "save", Name: name}); err != nil {
				a.showError("checkpoint", err.Error())
			} else {
				a.clearError("checkpoint")
				a.status = locales.StudioSaveCheckpoint() + " " + name
			}
		}))
		for idx, cp := range p.checkpoints {
			cpName := cp.Name
			ui.Row().Key(fmt.Sprintf("cp-%d", idx)).Style(s.Gap(em(6)), s.Align(s.Center)).Children(func() {
				lobeQuietButton(cpName).Style(s.Justify(s.Start), s.Grow(1), s.MinWidth(0)).OnClick(viewAction(func() {
					if _, err := a.handleNativeCheckpoint(checkpointRequest{Action: "restore", Name: cpName}); err != nil {
						a.showError("checkpoint", err.Error())
					} else {
						a.clearError("checkpoint")
					}
				}))
				toolIcon(locales.StudioRemove(), "trash-2").Style(s.Width(em(24)), s.Height(em(24))).OnClick(viewAction(func() {
					if _, err := a.handleNativeCheckpoint(checkpointRequest{Action: "delete", Name: cpName}); err != nil {
						a.showError("checkpoint", err.Error())
					} else {
						a.clearError("checkpoint")
					}
				}))
			})
		}
		ui.Row().Style(s.Gap(em(8)), s.Padding(em(4), 0, 0, 0)).Children(func() {
			lobeButton(locales.StudioExportFCPXML()).Style(s.Grow(1)).Disabled(a.editActionBusy()).OnClick(viewAction(func() { a.exportSequenceExchange("fcpxml") }))
			lobeButton(locales.StudioExportOTIO()).Style(s.Grow(1)).Disabled(a.editActionBusy()).OnClick(viewAction(func() { a.exportSequenceExchange("otio") }))
		})
	})
}

func markerUIColor(look studio, id string) s.Color {
	switch id {
	case "accent":
		return s.Palette.Accent
	case "green":
		return s.Palette.Success
	case "red":
		return s.Palette.Danger
	case "violet":
		return look.violet
	default:
		return s.Palette.Warning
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
