package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
)

// sequenceKeyframe animates a clip parameter at an offset from the clip start.
type sequenceKeyframe struct {
	At    int64   `json:"at_ms" jsonschema:"offset from clip start in milliseconds"`
	Param string  `json:"param" jsonschema:"scale, x, y, rotation, opacity or volume"`
	Value float64 `json:"value"`
	Ease  string  `json:"ease,omitempty" jsonschema:"linear (default), ease-in, ease-out or ease-in-out"`
}

// sequenceAdjust holds colour and vignette adjustments shared by preview and export.
type sequenceAdjust struct {
	Brightness float64 `json:"brightness,omitempty" jsonschema:"-1..1, default 0"`
	Contrast   float64 `json:"contrast,omitempty" jsonschema:"-1..1, default 0"`
	Saturation float64 `json:"saturation,omitempty" jsonschema:"-1..1, default 0"`
	Warmth     float64 `json:"warmth,omitempty" jsonschema:"-1..1, default 0"`
	Vignette   float64 `json:"vignette,omitempty" jsonschema:"0..1, default 0"`
}

// sequenceMarker is a named coloured bookmark on the timeline ruler.
type sequenceMarker struct {
	At    int64  `json:"at_ms"`
	Label string `json:"label,omitempty"`
	Color string `json:"color,omitempty" jsonschema:"accent, amber, green, red or violet"`
}

// sequenceTrackState records per-lane visibility, mute, lock and custom height.
type sequenceTrackState struct {
	Hidden bool    `json:"hidden,omitempty"`
	Muted  bool    `json:"muted,omitempty"`
	Solo   bool    `json:"solo,omitempty"`
	Locked bool    `json:"locked,omitempty"`
	Height float64 `json:"height,omitempty"`
}

var (
	fadeCurves      = []string{"", "ease-in", "ease-out", "ease-in-out"}
	speedCurves     = []string{"", "ease-in", "ease-out", "hero", "montage", "bullet", "jumpcut", "flashin", "flashout"}
	clipEffects     = []string{"", "blur", "grain", "sharpen", "vignette", "bw", "rgbsplit", "vhs", "glow", "letterbox"}
	clipTransitions = []string{"", "dissolve", "dip", "flash", "wipe-left", "wipe-right", "wipe-up", "wipe-down", "slide-left", "slide-right", "zoom-in", "zoom-out", "blur", "glitch"}
	blendModes      = []string{"", "multiply", "screen", "overlay", "darken", "lighten", "add"}
	maskKinds       = []string{"", "linear", "mirror", "circle", "rect"}
	eqPresets       = []string{"", "voice", "podcast", "music", "bass"}
	titleAnimsIn    = []string{"", "fade", "pop", "slide-up", "slide-down", "zoom", "typewriter"}
	titleAnimsHold  = []string{"", "breathe", "wobble", "blink"}
	titleAnimsOut   = []string{"", "fade", "slide-down", "pop", "slide-up", "zoom"}
	markerColors    = []string{"accent", "amber", "green", "red", "violet"}
	keyframeParams  = []string{"scale", "x", "y", "rotation", "opacity", "volume"}
)

const (
	maxVideoTracks = 12
	maxAudioTracks = 12
)

// Track ID layout keeps legacy IDs intact (0=V2, 1=V1, 2=A1, 3=A2) while
// supporting dynamically added tracks: V3+=100+k, A3+=200+k.
func videoTrackID(order int) int {
	switch order {
	case 1:
		return 1
	case 2:
		return 0
	default:
		return 100 + (order - 3)
	}
}

func audioTrackID(order int) int {
	switch order {
	case 1:
		return 2
	case 2:
		return 3
	default:
		return 200 + (order - 3)
	}
}

func isVideoTrackID(trackID int) bool {
	return trackID == 0 || trackID == 1 || (trackID >= 100 && trackID < 100+maxVideoTracks)
}

func isAudioTrackID(trackID int) bool {
	return trackID == 2 || trackID == 3 || (trackID >= 200 && trackID < 200+maxAudioTracks)
}

func videoTrackOrder(trackID int) int {
	switch {
	case trackID == 1:
		return 1
	case trackID == 0:
		return 2
	case trackID >= 100 && trackID < 100+maxVideoTracks:
		return 3 + (trackID - 100)
	default:
		return 0
	}
}

func audioTrackOrder(trackID int) int {
	switch {
	case trackID == 2:
		return 1
	case trackID == 3:
		return 2
	case trackID >= 200 && trackID < 200+maxAudioTracks:
		return 3 + (trackID - 200)
	default:
		return 0
	}
}

func sequenceTrackCounts(n *flowNode) (vCount, aCount int) {
	vCount, aCount = 2, 2
	if n == nil {
		return vCount, aCount
	}
	if n.VideoTracks > vCount {
		vCount = min(maxVideoTracks, n.VideoTracks)
	}
	if n.AudioTracks > aCount {
		aCount = min(maxAudioTracks, n.AudioTracks)
	}
	for _, cl := range n.Clips {
		if o := videoTrackOrder(cl.Track); o > vCount {
			vCount = min(maxVideoTracks, o)
		}
		if o := audioTrackOrder(cl.Track); o > aCount {
			aCount = min(maxAudioTracks, o)
		}
	}
	return vCount, aCount
}

// laneToTrackID maps a visual timeline lane index (after CC=0 and T=1) to its
// persistent sequenceClip.Track ID. Lanes are ordered top-down: Vn..V2, V1, A1..An.
func laneToTrackID(lane, vCount, aCount int) int {
	if lane < laneMedia {
		return -1
	}
	idx := lane - laneMedia
	if idx < vCount {
		order := vCount - idx
		return videoTrackID(order)
	}
	aIdx := idx - vCount
	if aIdx >= 0 && aIdx < aCount {
		return audioTrackID(aIdx + 1)
	}
	return -1
}

func trackIDToLane(trackID, vCount, aCount int) int {
	if o := videoTrackOrder(trackID); o > 0 && o <= vCount {
		return laneMedia + (vCount - o)
	}
	if o := audioTrackOrder(trackID); o > 0 && o <= aCount {
		return laneMedia + vCount + (o - 1)
	}
	return -1
}

func isAudioLane(lane, vCount int) bool {
	return lane >= laneMedia+vCount
}

func isVideoLane(lane, vCount int) bool {
	return lane >= laneMedia && lane < laneMedia+vCount
}

func trackSolo(tracks []sequenceTrackState, lane int) bool {
	return lane >= 0 && lane < len(tracks) && tracks[lane].Solo
}

func hasAnyAudioSolo(tracks []sequenceTrackState, vCount, aCount int) bool {
	for k := range aCount {
		if trackSolo(tracks, laneMedia+vCount+k) {
			return true
		}
	}
	return false
}

func audioTrackEffectiveMuted(tracks []sequenceTrackState, lane, vCount, aCount int) bool {
	if trackMuted(tracks, lane) {
		return true
	}
	if hasAnyAudioSolo(tracks, vCount, aCount) && !trackSolo(tracks, lane) {
		return true
	}
	return false
}

func ensureTrackStatesN(tracks *[]sequenceTrackState, count int) {
	for len(*tracks) < count {
		*tracks = append(*tracks, sequenceTrackState{})
	}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func effectiveSpeed(s float64) float64 {
	if s <= 0 {
		return 1
	}
	return clampF(s, 0.1, 100)
}

// CapCut-style piecewise logarithmic speed slider mapping over [0.1x, 100x]:
//   0.00 -> 0.1x, 0.35 -> 1.0x, 0.65 -> 4.0x, 0.85 -> 10.0x, 1.00 -> 100.0x
func speedToSlider(speed float64) float64 {
	s := effectiveSpeed(speed)
	switch {
	case s <= 1:
		return 0.35 * (math.Log(s/0.1) / math.Log(10))
	case s <= 4:
		return 0.35 + 0.30*(math.Log(s)/math.Log(4))
	case s <= 10:
		return 0.65 + 0.20*(math.Log(s/4)/math.Log(2.5))
	default:
		return 0.85 + 0.15*(math.Log(s/10)/math.Log(10))
	}
}

func sliderToSpeed(u float64) float64 {
	u = clampF(u, 0, 1)
	var s float64
	switch {
	case u <= 0.35:
		s = 0.1 * math.Pow(10, u/0.35)
	case u <= 0.65:
		s = math.Pow(4, (u-0.35)/0.30)
	case u <= 0.85:
		s = 4 * math.Pow(2.5, (u-0.65)/0.20)
	default:
		s = 10 * math.Pow(10, (u-0.85)/0.15)
	}
	switch {
	case s < 2:
		return math.Round(s*20) / 20
	case s < 10:
		return math.Round(s*10) / 10
	default:
		return math.Round(s)
	}
}

func formatSpeedLabel(s float64) string {
	s = effectiveSpeed(s)
	switch {
	case s >= 10:
		return fmt.Sprintf("%.0f×", s)
	case math.Abs(s-math.Round(s)) < 0.01:
		return fmt.Sprintf("%.0f×", s)
	default:
		return strconv.FormatFloat(math.Round(s*100)/100, 'f', -1, 64) + "×"
	}
}

func effectiveOpacity(op *float64) float64 {
	if op == nil {
		return 1
	}
	return clampF(*op, 0, 1)
}

func effectiveScale(s float64) float64 {
	if s <= 0 {
		return 1
	}
	return clampF(s, 0.1, 4)
}

func effectiveGain(g *float64) float64 {
	if g == nil {
		return 1
	}
	return clampF(*g, 0, 16)
}

func effectiveTransDur(ms int64, clipLen int64) int64 {
	if ms <= 0 {
		ms = 500
	}
	return min(ms, max(100, clipLen))
}

func gainToDB(gain float64) float64 {
	if gain <= 0.01585 {
		return -36
	}
	return clampF(20*math.Log10(gain), -36, 12)
}

func dbToGain(db float64) float64 {
	if db <= -36 {
		return 0
	}
	return math.Pow(10, clampF(db, -36, 12)/20)
}

func sourceSpanMs(lengthMs int64, speed float64, freeze bool) int64 {
	if freeze {
		return 0
	}
	return max(1, int64(math.Round(float64(lengthMs)*effectiveSpeed(speed))))
}

func easeCurve(kind string, u float64) float64 {
	u = clampF(u, 0, 1)
	switch kind {
	case "ease-in":
		return u * u
	case "ease-out":
		return 1 - (1-u)*(1-u)
	case "ease-in-out":
		return u * u * (3 - 2*u)
	default:
		return u
	}
}

func ffmpegFadeCurve(kind string) string {
	switch kind {
	case "ease-in":
		return "qua"
	case "ease-out":
		return "squ"
	case "ease-in-out":
		return "hsin"
	default:
		return "tri"
	}
}

// atempoChain decomposes any speed in [0.1, 100] into chained FFmpeg atempo
// filters, each within FFmpeg's [0.5, 2.0] safe range.
func atempoChain(speed float64) string {
	speed = effectiveSpeed(speed)
	if math.Abs(speed-1) < 1e-4 {
		return ""
	}
	var parts []string
	rem := speed
	for rem > 2.0001 {
		parts = append(parts, "atempo=2.0")
		rem /= 2
	}
	for rem < 0.4999 {
		parts = append(parts, "atempo=0.5")
		rem /= 0.5
	}
	parts = append(parts, "atempo="+strconv.FormatFloat(rem, 'f', 4, 64))
	return strings.Join(parts, ",")
}

func speedCurveShape(curve string) (amount, frequency float64) {
	switch curve {
	case "ease-in":
		return 0.5, 0
	case "ease-out":
		return -0.5, 0
	case "hero":
		return -0.13, 2
	case "montage":
		return 0.13, 2
	case "bullet":
		return -0.08, 2
	case "jumpcut":
		return 0.075, 4
	case "flashin":
		return -0.65, 0
	case "flashout":
		return 0.65, 0
	}
	return 0, 0
}

func timelineFraction(curve string, source float64) float64 {
	amount, frequency := speedCurveShape(curve)
	if frequency != 0 {
		return source + amount*math.Sin(frequency*math.Pi*source)
	}
	return source + amount*source*(1-source)
}

func sourceFraction(curve string, position float64) float64 {
	if curve == "" || position <= 0 || position >= 1 {
		return clampF(position, 0, 1)
	}
	low, high := 0.0, 1.0
	for range 40 {
		mid := (low + high) / 2
		if timelineFraction(curve, mid) < position {
			low = mid
		} else {
			high = mid
		}
	}
	return (low + high) / 2
}

func videoPTSExpr(speed float64, curve string, srcSec, outSec float64) string {
	speed = effectiveSpeed(speed)
	if curve != "" && srcSec > 0.01 && outSec > 0.01 {
		p := fmt.Sprintf("clip((PTS-STARTPTS)*TB/%.6f,0,1)", srcSec)
		amount, frequency := speedCurveShape(curve)
		if amount != 0 {
			mapped := fmt.Sprintf("(%s%+g*%s*(1-%s))", p, amount, p, p)
			if frequency != 0 {
				mapped = fmt.Sprintf("(%s%+g*sin(%g*PI*%s))", p, amount, frequency, p)
			}
			return fmt.Sprintf("setpts='(%s*%.6f)/TB'", mapped, outSec)
		}
	}
	if math.Abs(speed-1) < 1e-4 {
		return "setpts=PTS-STARTPTS"
	}
	return fmt.Sprintf("setpts=(PTS-STARTPTS)/%.6f", speed)
}

func eqFilter(id string) string {
	switch id {
	case "voice":
		return "highpass=f=100,equalizer=f=3000:t=q:w=1.2:g=3.5,lowpass=f=12000"
	case "podcast":
		return "highpass=f=80,equalizer=f=180:t=q:w=1.0:g=2.5,equalizer=f=3500:t=q:w=1.2:g=3.0,acompressor=threshold=-18dB:ratio=3"
	case "music":
		return "equalizer=f=1500:t=q:w=0.8:g=-4,lowpass=f=10000"
	case "bass":
		return "equalizer=f=90:t=q:w=0.9:g=5.5"
	}
	return ""
}

// audioEnhanceFilters returns the ordered audio filter stages (EQ, FFT denoise,
// and voice clarity enhancement) shared by preview and export.
func audioEnhanceFilters(eq string, denoise bool, denoiseAmt float64, voiceEnhance bool) []string {
	var out []string
	if denoise {
		amt := denoiseAmt
		if amt <= 0 {
			amt = 0.5
		}
		nr := 6.0 + clampF(amt, 0.05, 1.0)*18.0 // 6..24 dB noise reduction
		out = append(out, fmt.Sprintf("afftdn=nr=%.1f:nf=-25", nr))
	}
	if f := eqFilter(eq); f != "" {
		out = append(out, f)
	}
	if voiceEnhance {
		out = append(out, "highpass=f=85,equalizer=f=220:t=q:w=1.1:g=2.0,equalizer=f=3200:t=q:w=1.2:g=3.0,acompressor=threshold=-18dB:ratio=2.8:attack=10:release=120,alimiter=limit=0.95")
	}
	return out
}

const duckRampMs = int64(180)

// duckGainAt computes a smooth linear ramp ducking multiplier at timeline
// position timelineMs against A1 speech intervals, eliminating hard volume clicks.
func duckGainAt(timelineMs int64, a1Spans [][2]int64, duckLevel float64, rampMs int64) float64 {
	if len(a1Spans) == 0 {
		return 1.0
	}
	if rampMs <= 0 {
		rampMs = duckRampMs
	}
	gain := 1.0
	for _, sp := range a1Spans {
		lo, hi := sp[0], sp[1]
		if hi <= lo {
			continue
		}
		if timelineMs >= lo && timelineMs < hi {
			// Smooth attack into ducked level and smooth release back toward 1.0.
			r := min(rampMs, (hi-lo)/2)
			var g float64
			switch {
			case r > 0 && timelineMs < lo+r:
				frac := float64(timelineMs-lo) / float64(r)
				g = 1.0 - (1.0-duckLevel)*frac
			case r > 0 && timelineMs > hi-r:
				frac := float64(hi-timelineMs) / float64(r)
				g = 1.0 - (1.0-duckLevel)*frac
			default:
				g = duckLevel
			}
			if g < gain {
				gain = g
			}
		}
	}
	return clampF(gain, duckLevel, 1.0)
}

// duckVolumeExpr generates a smooth FFmpeg volume expression for ducking
// background audio during A1 speech spans with linear attack/release ramps.
func duckVolumeExpr(a1Spans [][2]int64, clipStartMs, clipLenMs int64, duckLevel float64, rampMs int64) string {
	if len(a1Spans) == 0 || clipLenMs <= 0 {
		return ""
	}
	if rampMs <= 0 {
		rampMs = duckRampMs
	}
	drop := 1.0 - duckLevel
	var terms []string
	for _, sp := range a1Spans {
		lo := max(int64(0), sp[0]-clipStartMs)
		hi := min(clipLenMs, sp[1]-clipStartMs)
		if hi <= lo {
			continue
		}
		r := min(rampMs, (hi-lo)/2)
		loS := seconds(lo)
		hiS := seconds(hi)
		if r < 10 {
			terms = append(terms, fmt.Sprintf("between(t,%s,%s)", loS, hiS))
			continue
		}
		rS := seconds(r)
		terms = append(terms, fmt.Sprintf("(between(t,%s,%s)*min(1,min((t-%s)/%s,(%s-t)/%s)))", loS, hiS, loS, rS, hiS, rS))
	}
	if len(terms) == 0 {
		return ""
	}
	return fmt.Sprintf("1-%.4f*min(1,%s)", drop, strings.Join(terms, "+"))
}

// flattenCompoundClips expands any compound clips into their child clips in
// timeline coordinates while preserving outer clip bounds and disabled state.
func flattenCompoundClips(clips []sequenceClip) []sequenceClip {
	hasCompound := false
	for _, c := range clips {
		if c.hasCompound() {
			hasCompound = true
			break
		}
	}
	if !hasCompound {
		return clips
	}
	out := make([]sequenceClip, 0, len(clips))
	for _, c := range clips {
		if !c.hasCompound() {
			out = append(out, c)
			continue
		}
		if c.Disabled {
			continue
		}
		out = append(out, flattenCompoundInstance(c, 0)...)
	}
	return out
}

// flattenCompoundInstance expands one compound and recursively expands nested
// compounds. Child coordinates are relative to the compound's visible window.
func flattenCompoundInstance(c sequenceClip, depth int) []sequenceClip {
	if depth >= 8 {
		return nil
	}
	var out []sequenceClip
	for _, child := range c.compoundChildren() {
		if child.Disabled {
			continue
		}
		// Child coordinates are relative to compound origin (0). Offset by c.Start
		// and clip to the compound's visible [c.In, c.In+c.Length] window.
		relStart := child.Start - c.In
		relEnd := relStart + child.Length
		visStart := max(int64(0), relStart)
		visEnd := min(c.Length, relEnd)
		if visEnd <= visStart {
			continue
		}
		trimLeft := visStart - relStart
		exp := cloneSequenceClip(child)
		exp.Start = c.Start + visStart
		exp.Length = visEnd - visStart
		if child.hasCompound() {
			exp.In = child.In + trimLeft
		} else {
			exp.In = child.In + sourceSpanMs(trimLeft, child.Speed, child.Freeze)
		}
		if c.Muted {
			exp.Muted = true
		}
		if exp.hasCompound() {
			out = append(out, flattenCompoundInstance(exp, depth+1)...)
		} else {
			out = append(out, exp)
		}
	}
	return out
}

func fadeEnvelope(relMs, lengthMs, fadeInMs, fadeOutMs int64, curve string) float64 {
	if lengthMs <= 0 {
		return 1
	}
	v := 1.0
	if fadeInMs > 0 && relMs < fadeInMs {
		v *= easeCurve(curve, float64(max(0, relMs))/float64(fadeInMs))
	}
	if fadeOutMs > 0 && relMs > lengthMs-fadeOutMs {
		rem := lengthMs - relMs
		v *= easeCurve(curve, float64(max(0, rem))/float64(fadeOutMs))
	}
	return clampF(v, 0, 1)
}

func evalKeyframes(kfs []sequenceKeyframe, param string, fallback float64, atMs int64) float64 {
	var pts []sequenceKeyframe
	for _, k := range kfs {
		if k.Param == param {
			pts = append(pts, k)
		}
	}
	if len(pts) == 0 {
		return fallback
	}
	slices.SortFunc(pts, func(a, b sequenceKeyframe) int {
		if a.At < b.At {
			return -1
		}
		if a.At > b.At {
			return 1
		}
		return 0
	})
	if atMs <= pts[0].At {
		return pts[0].Value
	}
	last := pts[len(pts)-1]
	if atMs >= last.At {
		return last.Value
	}
	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		if atMs >= a.At && atMs <= b.At {
			span := b.At - a.At
			if span <= 0 {
				return b.Value
			}
			u := easeCurve(b.Ease, float64(atMs-a.At)/float64(span))
			return a.Value + (b.Value-a.Value)*u
		}
	}
	return fallback
}

func hasKeyframeParam(kfs []sequenceKeyframe, param string) bool {
	for _, k := range kfs {
		if k.Param == param {
			return true
		}
	}
	return false
}

// keyframeFFExpr builds a piecewise FFmpeg expression over local clip time t
// (seconds) for an animated parameter.
func keyframeFFExpr(kfs []sequenceKeyframe, param string, fallback float64) string {
	return keyframeExprAt(kfs, param, fallback, "t")
}

func keyframeExprAt(kfs []sequenceKeyframe, param string, fallback float64, clock string) string {
	var pts []sequenceKeyframe
	for _, k := range kfs {
		if k.Param == param {
			pts = append(pts, k)
		}
	}
	if len(pts) == 0 {
		return strconv.FormatFloat(fallback, 'f', 4, 64)
	}
	slices.SortFunc(pts, func(a, b sequenceKeyframe) int {
		if a.At < b.At {
			return -1
		}
		if a.At > b.At {
			return 1
		}
		return 0
	})
	if len(pts) == 1 {
		return strconv.FormatFloat(pts[0].Value, 'f', 4, 64)
	}
	expr := strconv.FormatFloat(pts[len(pts)-1].Value, 'f', 4, 64)
	for i := len(pts) - 2; i >= 0; i-- {
		a, b := pts[i], pts[i+1]
		t0 := float64(a.At) / 1000
		t1 := float64(b.At) / 1000
		if t1 <= t0 {
			continue
		}
		u := fmt.Sprintf("((%s-%.4f)/%.4f)", clock, t0, t1-t0)
		var eased string
		switch b.Ease {
		case "ease-in":
			eased = fmt.Sprintf("(%s*%s)", u, u)
		case "ease-out":
			eased = fmt.Sprintf("(1-(1-%s)*(1-%s))", u, u)
		case "ease-in-out":
			eased = fmt.Sprintf("(%s*%s*(3-2*%s))", u, u, u)
		default:
			eased = u
		}
		seg := fmt.Sprintf("(%.4f+(%.4f)*%s)", a.Value, b.Value-a.Value, eased)
		expr = fmt.Sprintf("if(lt(%s,%.4f),%s,%s)", clock, t1, seg, expr)
	}
	tStart := float64(pts[0].At) / 1000
	return fmt.Sprintf("if(lt(%s,%.4f),%.4f,%s)", clock, tStart, pts[0].Value, expr)
}

func adjustIsZero(a sequenceAdjust) bool {
	return math.Abs(a.Brightness) < 1e-4 && math.Abs(a.Contrast) < 1e-4 &&
		math.Abs(a.Saturation) < 1e-4 && math.Abs(a.Warmth) < 1e-4 && math.Abs(a.Vignette) < 1e-4
}

func mergeAdjust(base, over *sequenceAdjust) sequenceAdjust {
	var out sequenceAdjust
	if base != nil {
		out = *base
	}
	if over != nil {
		out.Brightness = clampF(out.Brightness+over.Brightness, -1, 1)
		out.Contrast = clampF(out.Contrast+over.Contrast, -1, 1)
		out.Saturation = clampF(out.Saturation+over.Saturation, -1, 1)
		out.Warmth = clampF(out.Warmth+over.Warmth, -1, 1)
		out.Vignette = clampF(out.Vignette+over.Vignette, 0, 1)
	}
	return out
}

func entryBlurFilter(duration, elapsed int64) string {
	return fmt.Sprintf("gblur=sigma=6:enable='lt(t,%s)',gblur=sigma=2:enable='between(t,%s,%s)'", seconds(duration/2-elapsed), seconds(duration/2-elapsed), seconds(duration-elapsed))
}

func videoColorFilters(lookID string, adj sequenceAdjust, effect string, effectAmt float64) string {
	return videoColorFiltersWithLUT(lookID, adj, effect, effectAmt, "", 0)
}

func videoColorFiltersWithLUT(lookID string, adj sequenceAdjust, effect string, effectAmt float64, lutPath string, lutIntensity float64) string {
	return videoColorFiltersWithLUTTagged(lookID, adj, effect, effectAmt, lutPath, lutIntensity, "lut")
}

func videoColorFiltersWithLUTTagged(lookID string, adj sequenceAdjust, effect string, effectAmt float64, lutPath string, lutIntensity float64, lutTag string) string {
	var parts []string
	if f := lookFilter(lookID); f != "" {
		parts = append(parts, f)
	}
	if strings.TrimSpace(lutPath) != "" {
		intensity := lutIntensity
		if intensity == 0 {
			intensity = 1.0
		}
		if _, err := os.Stat(lutPath); err == nil {
			if lf := media.CubeLUTFilterTagged(lutPath, intensity, lutTag); lf != "" {
				parts = append(parts, lf)
			}
		}
	}
	if math.Abs(adj.Brightness) >= 1e-4 || math.Abs(adj.Contrast) >= 1e-4 || math.Abs(adj.Saturation) >= 1e-4 {
		br := clampF(adj.Brightness*0.4, -1, 1)
		ct := clampF(1+adj.Contrast*0.8, 0.2, 2.5)
		st := clampF(1+adj.Saturation, 0, 3)
		parts = append(parts, lgplBCSSFilter(br, ct, st))
	}
	if math.Abs(adj.Warmth) >= 1e-4 {
		rr := clampF(1+adj.Warmth*0.18, 0.5, 1.5)
		bb := clampF(1-adj.Warmth*0.18, 0.5, 1.5)
		parts = append(parts, fmt.Sprintf("colorchannelmixer=rr=%.4f:gg=1:bb=%.4f", rr, bb))
	}
	vig := adj.Vignette
	amt := clampF(effectAmt, 0, 1)
	if effect != "" && amt == 0 {
		amt = 0.6
	}
	switch effect {
	case "blur":
		sigma := 1 + amt*12
		parts = append(parts, fmt.Sprintf("gblur=sigma=%.2f", sigma))
	case "grain":
		strength := int(math.Round(6 + amt*36))
		parts = append(parts, fmt.Sprintf("noise=alls=%d:allf=t+u", strength))
	case "sharpen":
		la := 0.4 + amt*1.8
		parts = append(parts, fmt.Sprintf("unsharp=5:5:%.2f:5:5:0", la))
	case "vignette":
		vig = max(vig, amt)
	case "bw":
		parts = append(parts, fmt.Sprintf("hue=s=%.4f", clampF(1-amt, 0, 1)))
	case "rgbsplit":
		shift := max(2, int(math.Round(2+amt*10)))
		parts = append(parts, fmt.Sprintf("rgbashift=rh=%d:bh=%d", shift, -shift))
	case "vhs":
		strength := int(math.Round(8 + amt*24))
		parts = append(parts, fmt.Sprintf("%s,noise=alls=%d:allf=t", lgplBCSSFilter(0, 1.08+0.12*amt, 0.72+0.12*(1-amt)), strength))
	case "glow":
		parts = append(parts, fmt.Sprintf("%s,gblur=sigma=%.2f", lgplBCSSFilter(0.05*amt, 1+0.1*amt, 1), 0.8+amt*3.5))
	case "letterbox":
		bar := clampF(0.06+amt*0.12, 0.04, 0.22)
		parts = append(parts, fmt.Sprintf("drawbox=x=0:y=0:w=iw:h=ih*%.4f:color=black@1:t=fill,drawbox=x=0:y=ih*(1-%.4f):w=iw:h=ih*%.4f:color=black@1:t=fill", bar, bar, bar))
	}
	if vig >= 0.01 {
		angle := 0.25 + vig*1.05
		parts = append(parts, fmt.Sprintf("vignette=angle=%.4f", angle))
	}
	return strings.Join(parts, ",")
}

// applyColorAndEffectRGBA applies the same look, colour adjustments and
// effects to an RGBA preview frame in place.
func applyColorAndEffectRGBA(img *image.RGBA, lookID string, adj sequenceAdjust, effect string, effectAmt float64) {
	if lookID != "" {
		applyLook(img, lookID)
	}
	amt := clampF(effectAmt, 0, 1)
	if effect != "" && amt == 0 {
		amt = 0.6
	}
	vig := adj.Vignette
	if effect == "vignette" {
		vig = max(vig, amt)
	}
	hasAdj := !adjustIsZero(adj) || effect == "bw" || effect == "grain" || effect == "vhs" || effect == "glow" || vig >= 0.01
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if effect == "blur" && amt > 0.01 && w > 2 && h > 2 {
		radius := max(1, int(math.Round(1+amt*6)))
		boxBlurRGBA(img, radius)
	} else if effect == "sharpen" && amt > 0.01 && w > 2 && h > 2 {
		sharpenRGBA(img, amt)
	} else if effect == "rgbsplit" && amt > 0.01 && w > 4 && h > 2 {
		rgbSplitRGBA(img, max(1, int(math.Round(1+amt*8))))
	} else if effect == "glow" && amt > 0.01 && w > 2 && h > 2 {
		boxBlurRGBA(img, max(1, int(math.Round(1+amt*2))))
	} else if effect == "letterbox" && w > 2 && h > 4 {
		barH := max(1, int(math.Round(float64(h)*clampF(0.06+amt*0.12, 0.04, 0.22))))
		for y := 0; y < barH && y < h; y++ {
			for x := range w {
				p := y*img.Stride + x*4
				img.Pix[p], img.Pix[p+1], img.Pix[p+2] = 0, 0, 0
				q := (h-1-y)*img.Stride + x*4
				img.Pix[q], img.Pix[q+1], img.Pix[q+2] = 0, 0, 0
			}
		}
	}
	if !hasAdj {
		return
	}
	br := adj.Brightness * 0.4 * 255
	ct := 1 + adj.Contrast*0.8
	st := clampF(1+adj.Saturation, 0, 3)
	if effect == "bw" {
		st *= clampF(1-amt, 0, 1)
	}
	if effect == "vhs" {
		st *= 0.72 + 0.12*(1-amt)
		ct *= 1.08 + 0.12*amt
	}
	if effect == "glow" {
		br += amt * 14
	}
	rr := clampF(1+adj.Warmth*0.18, 0.5, 1.5)
	bb := clampF(1-adj.Warmth*0.18, 0.5, 1.5)
	grainAmp := 0.0
	if effect == "grain" {
		grainAmp = 8 + amt*42
	} else if effect == "vhs" {
		grainAmp = 10 + amt*28
	}
	cx, cy := float64(w)/2, float64(h)/2
	invR2 := 1.0 / max(1, cx*cx+cy*cy)
	pix := img.Pix
	clampByte := func(v float64) uint8 {
		if v <= 0 {
			return 0
		}
		if v >= 255 {
			return 255
		}
		return uint8(v)
	}
	for y := range h {
		dy := float64(y) - cy
		row := y * img.Stride
		for x := range w {
			p := row + x*4
			r := (float64(pix[p])-128)*ct + 128 + br
			g := (float64(pix[p+1])-128)*ct + 128 + br
			b := (float64(pix[p+2])-128)*ct + 128 + br
			if math.Abs(st-1) >= 1e-4 {
				luma := 0.2126*r + 0.7152*g + 0.0722*b
				r = luma + (r-luma)*st
				g = luma + (g-luma)*st
				b = luma + (b-luma)*st
			}
			r *= rr
			b *= bb
			if grainAmp > 0 {
				hash := uint32(x*374761393 + y*668265263)
				hash = (hash ^ (hash >> 13)) * 1274126177
				noise := (float64(hash&255)/127.5 - 1) * grainAmp
				r += noise
				g += noise
				b += noise
			}
			if vig >= 0.01 {
				dx := float64(x) - cx
				d2 := (dx*dx + dy*dy) * invR2
				falloff := max(0, 1-d2*vig*0.85)
				r *= falloff
				g *= falloff
				b *= falloff
			}
			pix[p], pix[p+1], pix[p+2] = clampByte(r), clampByte(g), clampByte(b)
		}
	}
}

func boxBlurRGBA(img *image.RGBA, radius int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	tmp := make([]byte, len(img.Pix))
	copy(tmp, img.Pix)
	stride := img.Stride
	for y := range h {
		row := y * stride
		for x := range w {
			var sr, sg, sb, cnt int
			x0, x1 := max(0, x-radius), min(w-1, x+radius)
			for xx := x0; xx <= x1; xx++ {
				p := row + xx*4
				sr += int(img.Pix[p])
				sg += int(img.Pix[p+1])
				sb += int(img.Pix[p+2])
				cnt++
			}
			p := row + x*4
			tmp[p], tmp[p+1], tmp[p+2] = uint8(sr/cnt), uint8(sg/cnt), uint8(sb/cnt)
		}
	}
	for y := range h {
		y0, y1 := max(0, y-radius), min(h-1, y+radius)
		for x := range w {
			var sr, sg, sb, cnt int
			for yy := y0; yy <= y1; yy++ {
				p := yy*stride + x*4
				sr += int(tmp[p])
				sg += int(tmp[p+1])
				sb += int(tmp[p+2])
				cnt++
			}
			p := y*stride + x*4
			img.Pix[p], img.Pix[p+1], img.Pix[p+2] = uint8(sr/cnt), uint8(sg/cnt), uint8(sb/cnt)
		}
	}
}

func sharpenRGBA(img *image.RGBA, amt float64) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	orig := make([]byte, len(img.Pix))
	copy(orig, img.Pix)
	k := 0.35 + amt*1.15
	stride := img.Stride
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			p := y*stride + x*4
			for ch := range 3 {
				center := float64(orig[p+ch])
				avg := (float64(orig[p-4+ch]) + float64(orig[p+4+ch]) + float64(orig[p-stride+ch]) + float64(orig[p+stride+ch])) * 0.25
				v := center + (center-avg)*k
				if v < 0 {
					v = 0
				} else if v > 255 {
					v = 255
				}
				img.Pix[p+ch] = uint8(v)
			}
		}
	}
}

func rgbSplitRGBA(img *image.RGBA, shift int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	orig := make([]byte, len(img.Pix))
	copy(orig, img.Pix)
	stride := img.Stride
	for y := range h {
		row := y * stride
		for x := range w {
			xr := min(w-1, max(0, x-shift))
			xb := min(w-1, max(0, x+shift))
			img.Pix[row+x*4] = orig[row+xr*4]
			img.Pix[row+x*4+2] = orig[row+xb*4+2]
		}
	}
}

func blendChannel(mode string, d, s uint8) uint8 {
	df, sf := float64(d)/255, float64(s)/255
	var out float64
	switch mode {
	case "multiply":
		out = df * sf
	case "screen":
		out = 1 - (1-df)*(1-sf)
	case "overlay":
		if df < 0.5 {
			out = 2 * df * sf
		} else {
			out = 1 - 2*(1-df)*(1-sf)
		}
	case "darken":
		out = min(df, sf)
	case "lighten":
		out = max(df, sf)
	case "add":
		out = min(1, df+sf)
	default:
		return s
	}
	return uint8(clampF(math.Round(out*255), 0, 255))
}

func effectiveMaskSize(s float64) float64 {
	if s <= 0 {
		return 0.5
	}
	return clampF(s, 0.05, 1)
}

func maskAlphaAt(kind string, size, feather float64, invert bool, u, v float64) float64 {
	if kind == "" {
		return 1
	}
	sz := effectiveMaskSize(size)
	f := clampF(feather, 0, 0.5)
	var dist float64
	switch kind {
	case "linear":
		dist = v - sz
	case "mirror":
		dist = math.Abs(v-0.5) - sz*0.5
	case "circle":
		dx, dy := u-0.5, v-0.5
		dist = math.Hypot(dx, dy) - sz*0.5
	case "rect":
		dist = max(math.Abs(u-0.5), math.Abs(v-0.5)) - sz*0.5
	default:
		return 1
	}
	var a float64
	if f <= 0.002 {
		if dist <= 0 {
			a = 1
		}
	} else {
		a = clampF(0.5-dist/(2*f), 0, 1)
	}
	if invert {
		a = 1 - a
	}
	return a
}

func maskAlphaFilter(kind string, size, feather float64, invert bool) string {
	if kind == "" {
		return ""
	}
	sz := effectiveMaskSize(size)
	f := clampF(feather, 0.004, 0.5)
	var distExpr string
	switch kind {
	case "linear":
		distExpr = fmt.Sprintf("(Y/H-%.4f)", sz)
	case "mirror":
		distExpr = fmt.Sprintf("(abs(Y/H-0.5)-%.4f)", sz*0.5)
	case "circle":
		distExpr = fmt.Sprintf("(hypot(X/W-0.5,Y/H-0.5)-%.4f)", sz*0.5)
	case "rect":
		distExpr = fmt.Sprintf("(max(abs(X/W-0.5),abs(Y/H-0.5))-%.4f)", sz*0.5)
	default:
		return ""
	}
	aExpr := fmt.Sprintf("clip(0.5-%s/%.4f,0,1)", distExpr, 2*f)
	if invert {
		aExpr = fmt.Sprintf("(1-%s)", aExpr)
	}
	return fmt.Sprintf("geq=r='r(X,Y)':g='g(X,Y)':b='b(X,Y)':a='alpha(X,Y)*(%s)'", aExpr)
}

// compositeClipRGBA draws src onto dst with transform, opacity, fades and
// entry transition. Identity full-opacity frames copy directly.
func compositeClipRGBA(dst, src *image.RGBA, scale, posX, posY, rotDeg float64, flipH, flipV bool, alpha float64, trans string, transProgress float64) {
	compositeClipRGBAStyled(dst, src, scale, posX, posY, rotDeg, flipH, flipV, alpha, trans, transProgress, "", "", 0.5, 0, false)
}

func compositeClipRGBAStyled(dst, src *image.RGBA, scale, posX, posY, rotDeg float64, flipH, flipV bool, alpha float64, trans string, transProgress float64, blendMode, maskKind string, maskSize, maskFeather float64, maskInvert bool) {
	compositeClip(dst, src, scale, posX, posY, rotDeg, flipH, flipV, alpha, trans, transProgress, blendMode, maskKind, maskSize, maskFeather, maskInvert, false)
}

// compositeClip draws src over dst. With srcAlpha, each source pixel's own
// alpha (premultiplied, as image.RGBA) also weighs it, so a transparent
// still or sticker shows the picture below it.
func compositeClip(dst, src *image.RGBA, scale, posX, posY, rotDeg float64, flipH, flipV bool, alpha float64, trans string, transProgress float64, blendMode, maskKind string, maskSize, maskFeather float64, maskInvert, srcAlpha bool) {
	alpha = clampF(alpha, 0, 1)
	if alpha <= 0.001 {
		return
	}
	p := clampF(transProgress, 0, 1)
	if trans == "" {
		p = 1
	}
	switch trans {
	case "dissolve":
		alpha *= p
	case "dip":
		if p < 0.5 {
			darkenRGBA(dst, 1-p*2)
			return
		}
		darkenRGBA(dst, 0)
		alpha *= (p - 0.5) * 2
	case "flash":
		if p < 0.5 {
			lightenRGBA(dst, p*2)
			return
		}
		alpha *= (p - 0.5) * 2
	case "slide-left":
		posX += 1 - p
	case "slide-right":
		posX -= 1 - p
	case "zoom-in":
		scale *= 0.65 + 0.35*p
		alpha *= p
	case "zoom-out":
		scale *= 1.35 - 0.35*p
		alpha *= p
	case "blur":
		if p < 0.99 {
			alpha *= p
		}
	case "glitch":
		if p < 0.99 {
			posX += math.Sin(p*38) * (1 - p) * 0.08
			alpha *= 0.4 + 0.6*p
		}
	}
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	identity := math.Abs(scale-1) < 1e-4 && math.Abs(posX) < 1e-4 && math.Abs(posY) < 1e-4 &&
		math.Abs(rotDeg) < 1e-4 && !flipH && !flipV && !strings.HasPrefix(trans, "wipe-") &&
		blendMode == "" && maskKind == "" && !srcAlpha
	if identity {
		if alpha >= 0.999 {
			copy(dst.Pix, src.Pix)
			return
		}
		a := uint32(math.Round(alpha * 256))
		ia := 256 - a
		dp, sp := dst.Pix, src.Pix
		for i := 0; i+3 < len(dp); i += 4 {
			dp[i] = uint8((uint32(dp[i])*ia + uint32(sp[i])*a) >> 8)
			dp[i+1] = uint8((uint32(dp[i+1])*ia + uint32(sp[i+1])*a) >> 8)
			dp[i+2] = uint8((uint32(dp[i+2])*ia + uint32(sp[i+2])*a) >> 8)
			dp[i+3] = 255
		}
		return
	}
	cx, cy := float64(w)/2, float64(h)/2
	tx, ty := posX*float64(w), posY*float64(h)
	invScale := 1.0 / max(0.05, scale)
	rad := -rotDeg * math.Pi / 180
	cosR, sinR := math.Cos(rad), math.Sin(rad)
	dp, sp := dst.Pix, src.Pix
	dStride, sStride := dst.Stride, src.Stride
	wipeX := int(math.Round(p * float64(w)))
	wipeY := int(math.Round(p * float64(h)))
	for y := range h {
		switch trans {
		case "wipe-down":
			if y > wipeY {
				continue
			}
		case "wipe-up":
			if y < h-wipeY {
				continue
			}
		}
		vNorm := float64(y) / float64(max(1, h-1))
		dy := float64(y) - cy - ty
		dRow := y * dStride
		for x := range w {
			switch trans {
			case "wipe-right":
				if x > wipeX {
					continue
				}
			case "wipe-left":
				if x < w-wipeX {
					continue
				}
			}
			pixAlpha := alpha
			if maskKind != "" {
				uNorm := float64(x) / float64(max(1, w-1))
				pixAlpha *= maskAlphaAt(maskKind, maskSize, maskFeather, maskInvert, uNorm, vNorm)
				if pixAlpha <= 0.001 {
					continue
				}
			}
			dx := float64(x) - cx - tx
			rx := (dx*cosR - dy*sinR) * invScale
			ry := (dx*sinR + dy*cosR) * invScale
			if flipH {
				rx = -rx
			}
			if flipV {
				ry = -ry
			}
			sx := int(math.Round(rx + cx))
			sy := int(math.Round(ry + cy))
			if sx < 0 || sx >= w || sy < 0 || sy >= h {
				continue
			}
			di := dRow + x*4
			si := sy*sStride + sx*4
			sr, sg, sb := sp[si], sp[si+1], sp[si+2]
			if srcAlpha {
				sa := float64(sp[si+3]) / 255
				if sa <= 0.001 {
					continue
				}
				// Unpremultiply, then let the pixel's alpha weigh the mix.
				sr, sg, sb = uint8(min(255, float64(sr)/sa)), uint8(min(255, float64(sg)/sa)), uint8(min(255, float64(sb)/sa))
				pixAlpha *= sa
			}
			if blendMode != "" {
				sr = blendChannel(blendMode, dp[di], sr)
				sg = blendChannel(blendMode, dp[di+1], sg)
				sb = blendChannel(blendMode, dp[di+2], sb)
			}
			a := uint32(math.Round(pixAlpha * 256))
			ia := 256 - a
			if a >= 256 {
				dp[di], dp[di+1], dp[di+2], dp[di+3] = sr, sg, sb, 255
			} else {
				dp[di] = uint8((uint32(dp[di])*ia + uint32(sr)*a) >> 8)
				dp[di+1] = uint8((uint32(dp[di+1])*ia + uint32(sg)*a) >> 8)
				dp[di+2] = uint8((uint32(dp[di+2])*ia + uint32(sb)*a) >> 8)
				dp[di+3] = 255
			}
		}
	}
}

func lightenRGBA(img *image.RGBA, factor float64) {
	f := clampF(factor, 0, 1)
	p := img.Pix
	for i := 0; i+3 < len(p); i += 4 {
		p[i] = uint8(float64(p[i]) + (255-float64(p[i]))*f)
		p[i+1] = uint8(float64(p[i+1]) + (255-float64(p[i+1]))*f)
		p[i+2] = uint8(float64(p[i+2]) + (255-float64(p[i+2]))*f)
		p[i+3] = 255
	}
}

func darkenRGBA(img *image.RGBA, factor float64) {
	f := uint32(math.Round(clampF(factor, 0, 1) * 256))
	p := img.Pix
	for i := 0; i+3 < len(p); i += 4 {
		p[i] = uint8((uint32(p[i]) * f) >> 8)
		p[i+1] = uint8((uint32(p[i+1]) * f) >> 8)
		p[i+2] = uint8((uint32(p[i+2]) * f) >> 8)
		p[i+3] = 255
	}
}

func floatPtrEqual(a, b *float64, def float64) bool {
	va, vb := def, def
	if a != nil {
		va = *a
	}
	if b != nil {
		vb = *b
	}
	return math.Abs(va-vb) < 1e-6
}

func adjustPtrEqual(a, b *sequenceAdjust) bool {
	var va, vb sequenceAdjust
	if a != nil {
		va = *a
	}
	if b != nil {
		vb = *b
	}
	return va == vb
}

func clipEqual(a, b sequenceClip) bool {
	return a.Source == b.Source &&
		a.Track == b.Track &&
		a.Start == b.Start &&
		a.Length == b.Length &&
		a.In == b.In &&
		floatPtrEqual(a.Gain, b.Gain, 1) &&
		a.Muted == b.Muted &&
		a.Detached == b.Detached &&
		a.Disabled == b.Disabled &&
		math.Abs(effectiveSpeed(a.Speed)-effectiveSpeed(b.Speed)) < 1e-6 &&
		a.SpeedCurve == b.SpeedCurve &&
		a.Reverse == b.Reverse &&
		a.Freeze == b.Freeze &&
		a.FadeIn == b.FadeIn &&
		a.FadeOut == b.FadeOut &&
		a.FadeCurve == b.FadeCurve &&
		a.Fill == b.Fill &&
		floatPtrEqual(a.Opacity, b.Opacity, 1) &&
		math.Abs(effectiveScale(a.Scale)-effectiveScale(b.Scale)) < 1e-6 &&
		math.Abs(a.PosX-b.PosX) < 1e-6 &&
		math.Abs(a.PosY-b.PosY) < 1e-6 &&
		math.Abs(a.Rotation-b.Rotation) < 1e-6 &&
		a.FlipH == b.FlipH &&
		a.FlipV == b.FlipV &&
		a.Look == b.Look &&
		adjustPtrEqual(a.Adjust, b.Adjust) &&
		a.Effect == b.Effect &&
		math.Abs(a.EffectAmt-b.EffectAmt) < 1e-6 &&
		a.Transition == b.Transition &&
		a.TransDur == b.TransDur &&
		a.BlendMode == b.BlendMode &&
		a.MaskKind == b.MaskKind &&
		math.Abs(a.MaskSize-b.MaskSize) < 1e-6 &&
		math.Abs(a.MaskFeather-b.MaskFeather) < 1e-6 &&
		a.MaskInvert == b.MaskInvert &&
		a.EQ == b.EQ &&
		a.Duck == b.Duck &&
		a.Denoise == b.Denoise &&
		math.Abs(a.DenoiseAmt-b.DenoiseAmt) < 1e-6 &&
		a.VoiceEnhance == b.VoiceEnhance &&
		a.LUTPath == b.LUTPath &&
		math.Abs(a.LUTIntensity-b.LUTIntensity) < 1e-6 &&
		a.Adjustment == b.Adjustment &&
		string(a.Compound) == string(b.Compound) &&
		slices.Equal(a.Keyframes, b.Keyframes)
}

func cloneSequenceClip(c sequenceClip) sequenceClip {
	if c.Gain != nil {
		v := *c.Gain
		c.Gain = &v
	}
	if c.Opacity != nil {
		v := *c.Opacity
		c.Opacity = &v
	}
	if c.Adjust != nil {
		v := *c.Adjust
		c.Adjust = &v
	}
	c.Keyframes = slices.Clone(c.Keyframes)
	if len(c.Compound) > 0 {
		c.Compound = slices.Clone(c.Compound)
	}
	return c
}

func cloneSequenceClips(in []sequenceClip) []sequenceClip {
	if in == nil {
		return nil
	}
	out := make([]sequenceClip, len(in))
	for i, c := range in {
		out[i] = cloneSequenceClip(c)
	}
	return out
}

func cloneAdjust(a *sequenceAdjust) *sequenceAdjust {
	if a == nil {
		return nil
	}
	v := *a
	return &v
}

func trackHidden(tracks []sequenceTrackState, lane int) bool {
	return lane >= 0 && lane < len(tracks) && tracks[lane].Hidden
}

func trackMuted(tracks []sequenceTrackState, lane int) bool {
	return lane >= 0 && lane < len(tracks) && tracks[lane].Muted
}

func trackLocked(tracks []sequenceTrackState, lane int) bool {
	return lane >= 0 && lane < len(tracks) && tracks[lane].Locked
}

func trackCustomHeight(tracks []sequenceTrackState, lane int) float64 {
	if lane >= 0 && lane < len(tracks) && tracks[lane].Height > 0 {
		return tracks[lane].Height
	}
	return 0
}

func ensureTrackStates(tracks *[]sequenceTrackState) {
	for len(*tracks) < laneCount {
		*tracks = append(*tracks, sequenceTrackState{})
	}
}

func lgplBCSSFilter(brightness, contrast, saturation float64) string {
	// LGPL equivalent of FFmpeg's GPL-only eq filter using lutyuv.
	return fmt.Sprintf("lutyuv=y='clip((val-128)*%.4f+128+%.4f,0,255)':u='clip((val-128)*%.4f+128,0,255)':v='clip((val-128)*%.4f+128,0,255)'",
		contrast, brightness*255.0, saturation, saturation)
}
