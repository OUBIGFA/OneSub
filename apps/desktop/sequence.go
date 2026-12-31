package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/google/uuid"
)

type canvasPoint struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

type sequenceClip struct {
	ID           string             `json:"id,omitempty" jsonschema:"stable clip handle for MCP edits; generated when omitted"`
	Source       int                `json:"source" jsonschema:"zero-based input index"`
	Track        int                `json:"track" jsonschema:"0 V2 foreground, 1 V1 background, 2 A1, 3 A2"`
	Start        int64              `json:"start_ms"`
	Length       int64              `json:"length_ms"`
	In           int64              `json:"in_ms,omitempty"`
	Gain         *float64           `json:"gain,omitempty" jsonschema:"audio only, linear gain 0..16"`
	Muted        bool               `json:"muted,omitempty" jsonschema:"audio only, mute clip"`
	Detached     bool               `json:"detached,omitempty" jsonschema:"audio edited independently from its video"`
	Disabled     bool               `json:"disabled,omitempty" jsonschema:"skip clip in preview and export without deleting"`
	Speed        float64            `json:"speed,omitempty" jsonschema:"playback speed 0.1..100, default 1"`
	SpeedCurve   string             `json:"speed_curve,omitempty" jsonschema:"video speed curve"`
	Reverse      bool               `json:"reverse,omitempty" jsonschema:"reverse playback"`
	Freeze       bool               `json:"freeze,omitempty" jsonschema:"video only, hold single frame at in_ms"`
	FadeIn       int64              `json:"fade_in_ms,omitempty" jsonschema:"fade in duration in ms"`
	FadeOut      int64              `json:"fade_out_ms,omitempty" jsonschema:"fade out duration in ms"`
	FadeCurve    string             `json:"fade_curve,omitempty" jsonschema:"fade easing: linear, ease-in, ease-out or ease-in-out"`
	Fill         bool               `json:"fill,omitempty" jsonschema:"video only, crop to fill frame instead of letterboxing"`
	Opacity      *float64           `json:"opacity,omitempty" jsonschema:"video only, opacity 0..1, default 1"`
	Scale        float64            `json:"scale,omitempty" jsonschema:"video only, scale 0.1..4, default 1"`
	PosX         float64            `json:"pos_x,omitempty" jsonschema:"video only, horizontal offset fraction -1..1"`
	PosY         float64            `json:"pos_y,omitempty" jsonschema:"video only, vertical offset fraction -1..1"`
	Rotation     float64            `json:"rotation,omitempty" jsonschema:"video only, rotation degrees -180..180"`
	FlipH        bool               `json:"flip_h,omitempty" jsonschema:"video only, mirror horizontally"`
	FlipV        bool               `json:"flip_v,omitempty" jsonschema:"video only, mirror vertically"`
	Look         string             `json:"look,omitempty" jsonschema:"video only, colour look override"`
	Adjust       *sequenceAdjust    `json:"adjust,omitempty" jsonschema:"video only, colour adjustments"`
	Effect       string             `json:"effect,omitempty" jsonschema:"video only, blur, grain, sharpen, vignette or bw"`
	EffectAmt    float64            `json:"effect_amount,omitempty" jsonschema:"video only, effect intensity 0..1"`
	Transition   string             `json:"transition,omitempty" jsonschema:"video only, entry transition"`
	TransDur     int64              `json:"transition_ms,omitempty" jsonschema:"video only, transition duration in ms"`
	BlendMode    string             `json:"blend_mode,omitempty" jsonschema:"video only, blend mode"`
	MaskKind     string             `json:"mask_kind,omitempty" jsonschema:"video only, mask shape"`
	MaskSize     float64            `json:"mask_size,omitempty" jsonschema:"video only, mask size 0.05..1"`
	MaskFeather  float64            `json:"mask_feather,omitempty" jsonschema:"video only, mask feather 0..0.5"`
	MaskInvert   bool               `json:"mask_invert,omitempty" jsonschema:"video only, invert mask"`
	EQ           string             `json:"eq,omitempty" jsonschema:"audio only, voice, podcast, music or bass"`
	Duck         bool               `json:"duck,omitempty" jsonschema:"audio only, duck background audio during A1 speech"`
	Denoise      bool               `json:"denoise,omitempty" jsonschema:"audio only, enable FFT noise reduction"`
	DenoiseAmt   float64            `json:"denoise_amount,omitempty" jsonschema:"audio only, denoise strength 0..1"`
	VoiceEnhance bool               `json:"voice_enhance,omitempty" jsonschema:"audio only, dialogue clarity enhancement"`
	LUTPath      string             `json:"lut_path,omitempty" jsonschema:"video only, path to .cube 3D LUT file"`
	LUTIntensity float64            `json:"lut_intensity,omitempty" jsonschema:"video only, LUT intensity 0..1, default 1"`
	Adjustment   bool               `json:"adjustment,omitempty" jsonschema:"video only, source-less adjustment layer clip"`
	Compound     json.RawMessage    `json:"compound,omitempty" jsonschema:"nested child clips JSON array in a compound clip"`
	Keyframes    []sequenceKeyframe `json:"keyframes,omitempty" jsonschema:"animated parameter keyframes"`
}

func (c sequenceClip) hasCompound() bool {
	return len(c.Compound) > 2 && strings.TrimSpace(string(c.Compound)) != "null" && strings.TrimSpace(string(c.Compound)) != "[]"
}

func (c sequenceClip) compoundChildren() []sequenceClip {
	if !c.hasCompound() {
		return nil
	}
	var children []sequenceClip
	if err := json.Unmarshal(c.Compound, &children); err != nil {
		return nil
	}
	return children
}

func encodeCompoundChildren(children []sequenceClip) json.RawMessage {
	if len(children) == 0 {
		return nil
	}
	raw, err := json.Marshal(children)
	if err != nil {
		return nil
	}
	return json.RawMessage(raw)
}

func validateSequence(clips []sequenceClip, ports string) error {
	if len(clips) == 0 || len(clips) > 4096 {
		return errors.New("sequence needs 1..4096 clips")
	}
	ends := map[int]int64{}
	ids := map[string]bool{}
	sorted := slices.Clone(clips)
	const maxMS = 1 << 40
	for i, c := range clips {
		if c.ID != "" {
			if !flowID.MatchString(c.ID) || ids[c.ID] {
				return fmt.Errorf("invalid or duplicate clip ID on clip %d", i+1)
			}
			ids[c.ID] = true
		}
		isV, isA := isVideoTrackID(c.Track), isAudioTrackID(c.Track)
		validSource := c.Source >= 0 && c.Source < len(ports)
		if c.Adjustment && isV && c.Source == -1 {
			validSource = true
		}
		if c.hasCompound() && c.Source == -1 {
			validSource = true
		}
		if !validSource || (!isV && !isA) || (isV && c.Source >= 0 && ports[c.Source] == 'A') ||
			c.Start < 0 || c.In < 0 || c.Length <= 0 || max(c.Start, c.In, c.Length) > maxMS ||
			c.Gain != nil && (!isA || *c.Gain < 0 || *c.Gain > 16) ||
			c.DenoiseAmt < 0 || c.DenoiseAmt > 1 ||
			c.LUTIntensity < 0 || c.LUTIntensity > 1 ||
			c.Speed != 0 && (c.Speed < 0.1 || c.Speed > 100) ||
			c.SpeedCurve != "" && !slices.Contains(speedCurves, c.SpeedCurve) ||
			c.FadeIn < 0 || c.FadeOut < 0 || c.FadeIn > maxMS || c.FadeOut > maxMS ||
			c.FadeCurve != "" && !slices.Contains(fadeCurves, c.FadeCurve) ||
			c.Opacity != nil && (*c.Opacity < 0 || *c.Opacity > 1) ||
			c.Scale != 0 && (c.Scale < 0.1 || c.Scale > 4) ||
			c.PosX < -2 || c.PosX > 2 || c.PosY < -2 || c.PosY > 2 ||
			c.Rotation < -360 || c.Rotation > 360 ||
			c.Look != "" && lookIndex(c.Look) < 0 ||
			c.Effect != "" && !slices.Contains(clipEffects, c.Effect) ||
			c.Transition != "" && !slices.Contains(clipTransitions, c.Transition) ||
			c.BlendMode != "" && !slices.Contains(blendModes, c.BlendMode) ||
			c.MaskKind != "" && !slices.Contains(maskKinds, c.MaskKind) ||
			c.EQ != "" && !slices.Contains(eqPresets, c.EQ) {
			return fmt.Errorf("invalid sequence clip %d", i+1)
		}
		for _, k := range c.Keyframes {
			if k.At < 0 || !slices.Contains(keyframeParams, k.Param) || (k.Ease != "" && !slices.Contains(fadeCurves, k.Ease)) {
				return fmt.Errorf("invalid keyframe on clip %d", i+1)
			}
		}
	}
	slices.SortFunc(sorted, func(a, b sequenceClip) int { return int(a.Start - b.Start) })
	hasVideo := false
	for _, c := range sorted {
		if ends[c.Track] > c.Start {
			return fmt.Errorf("overlap on track %d", c.Track)
		}
		ends[c.Track] = c.Start + c.Length
		if isVideoTrackID(c.Track) {
			hasVideo = true
		}
	}
	if !hasVideo {
		return errors.New("sequence requires a video clip")
	}
	return nil
}

// normalizeSequenceClipIDs gives every clip a stable handle while preserving
// existing handles. Legacy projects may omit IDs, and duplicated IDs can be
// created by copy/paste, so only the missing or repeated entries are renamed.
func normalizeSequenceClipIDs(clips []sequenceClip) {
	used := map[string]bool{}
	for i := range clips {
		id := clips[i].ID
		if id == "" || used[id] {
			for {
				id = newSequenceClipID()
				if !used[id] {
					break
				}
			}
			clips[i].ID = id
		}
		used[id] = true
	}
}

func newSequenceClipID() string { return "clip-" + uuid.NewString() }

// normalizeTimelineClipIDs is deterministic for legacy graphs. The first
// read and the following edit must resolve the same handle before IDs are
// persisted into the workflow revision.
func normalizeTimelineClipIDs(sequenceID string, clips []sequenceClip) {
	used := map[string]bool{}
	for i := range clips {
		id := clips[i].ID
		if id == "" || used[id] {
			id = "legacy-" + uuid.NewMD5(uuid.NameSpaceURL, []byte(fmt.Sprintf("%s/%d/%d/%d/%d/%d", sequenceID, i, clips[i].Source, clips[i].Track, clips[i].Start, clips[i].Length))).String()
			for used[id] {
				id += "-x"
			}
			clips[i].ID = id
		}
		used[id] = true
	}
}

// V1 carries the dialogue clock. An overlay must not duplicate a line.
// Adjacent halves of a split with continuous source time are one utterance.
func sequenceSpans(clips []sequenceClip) []flowSpan {
	sorted := slices.Clone(flattenCompoundClips(clips))
	slices.SortFunc(sorted, func(a, b sequenceClip) int { return int(a.Start - b.Start) })
	var spans []flowSpan
	var cursor int64
	for _, c := range sorted {
		if c.Track != 1 || c.Disabled || c.Adjustment {
			continue
		}
		if c.Start > cursor {
			spans = append(spans, flowSpan{Source: -1, End: c.Start - cursor})
		}
		if c.Freeze || c.Reverse || c.SpeedCurve != "" || effectiveSpeed(c.Speed) != 1 {
			span := max(1, sourceSpanMs(c.Length, c.Speed, c.Freeze))
			spans = append(spans, flowSpan{Source: c.Source, Start: c.In, End: c.In + span, timing: &c})
		} else if i := len(spans) - 1; i >= 0 && spans[i].timing == nil && spans[i].Source == c.Source && spans[i].End == c.In {
			spans[i].End += c.Length
		} else {
			spans = append(spans, flowSpan{Source: c.Source, Start: c.In, End: c.In + c.Length})
		}
		cursor = c.Start + c.Length
	}
	return spans
}

// Video and sound are independent tracks. Gaps are black or silent, never
// filled by extending the preceding clip or reviving the source soundtrack.
func (s mcpServer) sequenceArgs(ctx context.Context, dir string, paths []string, n flowNode) ([]string, int64, error) {
	return s.sequenceOutput(ctx, dir, paths, n, false)
}

func capSequenceDimensions(width, height, maxHeight int) (int, int) {
	if maxHeight <= 0 || width <= 0 || height <= 0 {
		return width, height
	}
	short := min(width, height)
	long := max(width, height)
	maxLong := maxHeight * 16 / 9
	scale := min(1.0, float64(maxHeight)/float64(short), float64(maxLong)/float64(long))
	if scale >= 0.999 {
		return width, height
	}
	return max(2, int(math.Round(float64(width)*scale))/2*2), max(2, int(math.Round(float64(height)*scale))/2*2)
}

func canConcatBaseV1(c sequenceClip) bool {
	if c.Track != 1 {
		return false
	}
	if math.Abs(c.PosX) >= 1e-4 || math.Abs(c.PosY) >= 1e-4 || math.Abs(c.Rotation) >= 1e-4 {
		return false
	}
	if c.Scale != 0 && math.Abs(c.Scale-1) >= 1e-4 {
		return false
	}
	if c.Opacity != nil && *c.Opacity < 0.999 {
		return false
	}
	if c.FadeIn > 0 || c.FadeOut > 0 || c.Transition != "" || c.BlendMode != "" || c.MaskKind != "" {
		return false
	}
	for _, kf := range c.Keyframes {
		if kf.Param != "volume" {
			return false
		}
	}
	return true
}

func trimSequenceToRange(n flowNode, inMs, outMs int64) flowNode {
	if outMs <= inMs {
		return n
	}
	out := n
	out.RangeIn, out.RangeOut = 0, 0
	out.Clips = nil
	for _, c := range n.Clips {
		lo := max(c.Start, inMs)
		hi := min(c.Start+c.Length, outMs)
		if hi <= lo {
			continue
		}
		cutLead := lo - c.Start
		cp := cloneSequenceClip(c)
		trimSource := cutLead
		if cp.Reverse {
			trimSource = c.Start + c.Length - hi
		}
		if trimSource > 0 && !cp.Freeze {
			cp.In += sourceSpanMs(trimSource, cp.Speed, false)
		}
		if cutLead > 0 {
			if len(cp.Keyframes) > 0 {
				shifted := cp.Keyframes[:0]
				for _, kf := range cp.Keyframes {
					kf.At = max(0, kf.At-cutLead)
					shifted = append(shifted, kf)
				}
				cp.Keyframes = shifted
			}
		}
		cp.Start = lo - inMs
		cp.Length = hi - lo
		out.Clips = append(out.Clips, cp)
	}
	out.Titles = nil
	for _, t := range n.Titles {
		lo := max(t.Start, inMs)
		hi := min(t.Start+t.Length, outMs)
		if hi <= lo {
			continue
		}
		t.Start = lo - inMs
		t.Length = hi - lo
		out.Titles = append(out.Titles, t)
	}
	return out
}

func (s mcpServer) sequenceOutput(ctx context.Context, dir string, paths []string, n flowNode, preview bool) ([]string, int64, error) {
	filter, err := s.sequenceFilter(ctx, dir, paths, n, preview, 0)
	if err != nil {
		return nil, 0, err
	}
	args := append([]string{}, filter.Inputs...)
	args = append(args, "-/filter_complex", filter.ScriptPath, "-map", filter.VideoMap, "-map", filter.AudioMap, "-r", fmt.Sprint(filter.FPS))
	args = append(args, media.H264EncodeArgsForSize(ctx, s.tools.ffmpeg, filter.Width, filter.Height, 18, false, "")...)
	args = append(args, "-c:a", "aac")
	return args, filter.DurationMs, nil
}

// With -noaccurate_seek, keep frames before the requested instant. Rounding
// timestamps up to the output grid selects the last frame at or before zero.
// One extra copy lets a hold exactly at the source end use its last frame.
func freezeFrameFilter(fps int) string {
	return fmt.Sprintf("tpad=stop_mode=clone:stop=1,fps=%d:start_time=0:round=up,trim=end_frame=1,setpts=PTS-STARTPTS", fps)
}

func (s mcpServer) sequenceFilter(ctx context.Context, dir string, paths []string, n flowNode, preview bool, maxHeight int) (media.FilterSource, error) {
	clips := flattenCompoundClips(n.Clips)
	var fInputs []string
	inputCount := 0
	addClipInput := func(sourceIdx int, inMs, spanMs int64, freeze bool) int {
		idx := inputCount
		inputCount++
		if inMs > 0 {
			if freeze {
				fInputs = append(fInputs, "-noaccurate_seek")
			}
			fInputs = append(fInputs, "-ss", seconds(inMs))
		}
		if !freeze && spanMs > 0 {
			fInputs = append(fInputs, "-t", seconds(spanMs+50))
		}
		fInputs = append(fInputs, "-i", paths[sourceIdx])
		return idx
	}
	var width, height int
	var duration int64
	infos := make([]media.Info, len(paths))
	for i, path := range paths {
		info, err := media.Probe(ctx, s.probePath(), path)
		if err != nil {
			return media.FilterSource{}, err
		}
		infos[i] = info
	}
	for i, c := range clips {
		if c.Disabled {
			continue
		}
		duration = max(duration, c.Start+c.Length)
		if c.Adjustment {
			if !isVideoTrackID(c.Track) {
				return media.FilterSource{}, fmt.Errorf("clip %d adjustment layer must be on a video track", i+1)
			}
			continue
		}
		if c.Source < 0 || c.Source >= len(infos) {
			return media.FilterSource{}, fmt.Errorf("clip %d has invalid source index %d", i+1, c.Source)
		}
		info := infos[c.Source]
		span := sourceSpanMs(c.Length, c.Speed, c.Freeze)
		if c.Freeze {
			if c.In > info.DurationMs() {
				return media.FilterSource{}, fmt.Errorf("clip %d exceeds source duration", i+1)
			}
		} else if c.In+span > info.DurationMs()+50 {
			return media.FilterSource{}, fmt.Errorf("clip %d exceeds source duration", i+1)
		}
		if isVideoTrackID(c.Track) {
			if !info.HasVideo() {
				return media.FilterSource{}, fmt.Errorf("clip %d has no video", i+1)
			}
			if width == 0 || c.Track == 1 {
				for _, v := range info.Streams {
					if v.CodecType == "video" && v.Disposition.AttachedPic == 0 {
						width, height = v.Width/2*2, v.Height/2*2
						break
					}
				}
			}
		} else if !slices.ContainsFunc(info.Streams, func(st media.Stream) bool { return st.CodecType == "audio" }) {
			return media.FilterSource{}, fmt.Errorf("clip %d has no audio", i+1)
		}
	}
	if !trackHidden(n.Tracks, laneTitle) {
		for _, t := range n.Titles {
			duration = max(duration, t.Start+t.Length)
		}
	}
	if duration <= 0 {
		return media.FilterSource{}, errors.New("sequence has zero active duration")
	}
	width, height = sequenceFrame(n.Aspect, width, height)
	if preview && max(width, height) > 960 {
		long := max(width, height)
		width, height = max(2, width*480/long*2), max(2, height*480/long*2)
	}
	width, height = capSequenceDimensions(width, height, maxHeight)
	fps := sequenceFPS(n.FPS)
	var f strings.Builder
	video := "base"
	vCount, aCount := sequenceTrackCounts(&n)
	buildVideoShotChain := func(c sequenceClip, srcDur int64, forConcat bool, lutTag string) []string {
		var chain []string
		// A still clip holds one frame a second; give it the project's rate
		// before trimming so it lasts the whole clip.
		alphaSource := hasAlpha(infos[c.Source])
		if alphaSource && !c.Freeze {
			chain = append(chain, fmt.Sprintf("fps=%d", fps))
		}
		if c.Freeze {
			chain = append(chain,
				freezeFrameFilter(fps),
				fmt.Sprintf("tpad=stop_mode=clone:stop_duration=%s,trim=duration=%s,setpts=PTS-STARTPTS", seconds(c.Length), seconds(c.Length)),
			)
		} else {
			chain = append(chain,
				fmt.Sprintf("trim=start=0:duration=%s", seconds(srcDur)),
				videoPTSExpr(c.Speed, c.SpeedCurve, float64(srcDur)/1000, float64(c.Length)/1000),
			)
			if c.Reverse {
				chain = append(chain, "reverse,setpts=PTS-STARTPTS")
			}
		}
		// A transparent source (a still or a sticker) keeps its alpha: it is
		// padded with transparency and not recoloured by the colour style.
		if alphaSource {
			chain = append(chain, "format=rgba")
		}
		if c.Fill {
			chain = append(chain, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1", width, height, width, height))
		} else if alphaSource {
			chain = append(chain, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black@0,setsar=1", width, height, width, height))
		} else {
			chain = append(chain, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1", width, height, width, height))
		}
		if c.FlipH {
			chain = append(chain, "hflip")
		}
		if c.FlipV {
			chain = append(chain, "vflip")
		}
		effLook := n.Look
		if c.Look != "" {
			effLook = c.Look
		}
		effAdj := mergeAdjust(n.Adjust, c.Adjust)
		if cf := videoColorFiltersWithLUTTagged(effLook, effAdj, c.Effect, c.EffectAmt, c.LUTPath, c.LUTIntensity, lutTag); cf != "" && !alphaSource {
			chain = append(chain, cf)
		}
		if forConcat {
			chain = append(chain, fmt.Sprintf("fps=%d,tpad=stop_mode=clone:stop_duration=0.100,trim=duration=%s,setpts=PTS-STARTPTS,format=yuv420p", fps, seconds(c.Length)))
			return chain
		}
		scale := effectiveScale(c.Scale)
		rot := evalKeyframes(c.Keyframes, "rotation", c.Rotation, c.Length/2)
		op := effectiveOpacity(c.Opacity)
		transMs := effectiveTransDur(c.TransDur, c.Length)
		if c.Transition == "blur" {
			chain = append(chain, entryBlurFilter(transMs, 0))
		}
		animatedAlpha := hasKeyframeParam(c.Keyframes, "opacity")
		needAlpha := alphaSource || animatedAlpha || op < 0.999 || c.FadeIn > 0 || c.FadeOut > 0 || c.Transition != "" || c.MaskKind != "" || math.Abs(rot) >= 1e-4 || hasKeyframeParam(c.Keyframes, "rotation")
		if needAlpha {
			chain = append(chain, "format=rgba")
		}
		if mf := maskAlphaFilter(c.MaskKind, c.MaskSize, c.MaskFeather, c.MaskInvert); mf != "" {
			chain = append(chain, mf)
		}
		if hasKeyframeParam(c.Keyframes, "scale") || c.Transition == "zoom-in" || c.Transition == "zoom-out" {
			factor := keyframeFFExpr(c.Keyframes, "scale", scale)
			if c.Transition == "zoom-in" || c.Transition == "zoom-out" {
				direction := 0.35
				if c.Transition == "zoom-in" {
					direction = -direction
				}
				factor = fmt.Sprintf("(%s)*(1%+.2f*max(0,1-t/%s))", factor, direction, seconds(transMs))
			}
			chain = append(chain, fmt.Sprintf("scale=w='max(2,2*round(iw*(%s)/2))':h='max(2,2*round(ih*(%s)/2))':eval=frame,setsar=1", factor, factor))
		} else if math.Abs(scale-1) >= 1e-4 {
			sw := max(2, int(math.Round(float64(width)*scale))/2*2)
			sh := max(2, int(math.Round(float64(height)*scale))/2*2)
			chain = append(chain, fmt.Sprintf("scale=%d:%d", sw, sh))
		}
		if hasKeyframeParam(c.Keyframes, "rotation") {
			chain = append(chain, fmt.Sprintf("rotate=a='(%s)*PI/180':fillcolor=none", keyframeFFExpr(c.Keyframes, "rotation", c.Rotation)))
		} else if math.Abs(rot) >= 1e-4 {
			chain = append(chain, fmt.Sprintf("rotate=a=%.6f:fillcolor=none", rot*math.Pi/180))
		}
		if animatedAlpha {
			alpha := keyframeExprAt(c.Keyframes, "opacity", op, "T")
			chain = append(chain, fmt.Sprintf("geq=r='r(X,Y)':g='g(X,Y)':b='b(X,Y)':a='alpha(X,Y)*clip(%s,0,1)'", alpha))
		} else if op < 0.999 {
			chain = append(chain, fmt.Sprintf("colorchannelmixer=aa=%.4f", op))
		}
		fadeInMs := min(c.FadeIn, c.Length)
		fadeOutMs := min(c.FadeOut, c.Length)
		if fadeInMs > 0 {
			chain = append(chain, fmt.Sprintf("fade=t=in:st=0:d=%s:alpha=1", seconds(fadeInMs)))
		}
		if fadeOutMs > 0 {
			chain = append(chain, fmt.Sprintf("fade=t=out:st=%s:d=%s:alpha=1", seconds(max(0, c.Length-fadeOutMs)), seconds(fadeOutMs)))
		}
		switch c.Transition {
		case "wipe-left", "wipe-right", "wipe-up", "wipe-down":
			position := map[string]string{"wipe-left": "1-X/W", "wipe-right": "X/W", "wipe-up": "1-Y/H", "wipe-down": "Y/H"}[c.Transition]
			chain = append(chain, fmt.Sprintf("geq=r='r(X,Y)':g='g(X,Y)':b='b(X,Y)':a='alpha(X,Y)*lte(%s,T/%s)'", position, seconds(transMs)))
		case "dissolve", "zoom-in", "zoom-out", "blur", "glitch":
			chain = append(chain, fmt.Sprintf("fade=t=in:st=0:d=%s:alpha=1", seconds(transMs)))
		case "dip":
			chain = append(chain, fmt.Sprintf("fade=t=in:st=0:d=%s:color=black", seconds(transMs)))
		case "flash":
			chain = append(chain, fmt.Sprintf("fade=t=in:st=0:d=%s:color=white", seconds(transMs)))
		}
		chain = append(chain, fmt.Sprintf("setpts=PTS-STARTPTS+%s/TB", seconds(c.Start)))
		return chain
	}

	v1Lane := trackIDToLane(1, vCount, aCount)
	var v1Indices []int
	v1Linear := !trackHidden(n.Tracks, v1Lane)
	if v1Linear {
		for i, c := range clips {
			if c.Disabled || c.Track != 1 {
				continue
			}
			if c.Adjustment {
				v1Linear = false
				continue
			}
			v1Indices = append(v1Indices, i)
			if !canConcatBaseV1(c) {
				v1Linear = false
			}
		}
	}
	startOrder := 1
	if v1Linear && len(v1Indices) > 0 {
		slices.SortFunc(v1Indices, func(a, b int) int { return int(clips[a].Start - clips[b].Start) })
		var parts []string
		var cursor int64
		gapCount := 0
		for _, idx := range v1Indices {
			c := clips[idx]
			if c.Start > cursor {
				gapLbl := fmt.Sprintf("gap%d", gapCount)
				gapCount++
				fmt.Fprintf(&f, "color=black:s=%dx%d:r=%d:d=%s,setsar=1,format=yuv420p[%s];\n", width, height, fps, seconds(c.Start-cursor), gapLbl)
				parts = append(parts, "["+gapLbl+"]")
			}
			info := infos[c.Source]
			srcDur := min(max(1, info.DurationMs()-c.In), sourceSpanMs(c.Length, c.Speed, c.Freeze))
			inIdx := addClipInput(c.Source, c.In, srcDur, c.Freeze)
			shotLbl := fmt.Sprintf("shot%d", idx)
			fmt.Fprintf(&f, "[%d:V:0]%s[%s];\n", inIdx, strings.Join(buildVideoShotChain(c, srcDur, true, fmt.Sprintf("v1_%d", idx)), ","), shotLbl)
			parts = append(parts, "["+shotLbl+"]")
			cursor = c.Start + c.Length
		}
		if duration > cursor {
			gapLbl := fmt.Sprintf("gap%d", gapCount)
			fmt.Fprintf(&f, "color=black:s=%dx%d:r=%d:d=%s,setsar=1,format=yuv420p[%s];\n", width, height, fps, seconds(duration-cursor), gapLbl)
			parts = append(parts, "["+gapLbl+"]")
		}
		if len(parts) == 1 {
			video = strings.Trim(parts[0], "[]")
		} else {
			fmt.Fprintf(&f, "%sconcat=n=%d:v=1:a=0[base];\n", strings.Join(parts, ""), len(parts))
			video = "base"
		}
		startOrder = 2
	} else {
		fmt.Fprintf(&f, "color=black:s=%dx%d:r=%d:d=%s[base];\n", width, height, fps, seconds(duration))
	}

	for order := startOrder; order <= vCount; order++ {
		track := videoTrackID(order)
		lane := trackIDToLane(track, vCount, aCount)
		if trackHidden(n.Tracks, lane) {
			continue
		}
		for i, c := range clips {
			if c.Disabled || c.Track != track {
				continue
			}
			if c.Adjustment {
				op := effectiveOpacity(c.Opacity)
				animatedAlpha := hasKeyframeParam(c.Keyframes, "opacity")
				if !animatedAlpha && op <= 0.001 {
					continue
				}
				var adj sequenceAdjust
				if c.Adjust != nil {
					adj = *c.Adjust
				}
				cf := videoColorFiltersWithLUTTagged(c.Look, adj, c.Effect, c.EffectAmt, c.LUTPath, c.LUTIntensity, fmt.Sprintf("adj_%d", i))
				if cf != "" {
					adjChain := []string{cf}
					fadeInMs := min(c.FadeIn, c.Length)
					fadeOutMs := min(c.FadeOut, c.Length)
					if animatedAlpha || op < 0.999 || fadeInMs > 0 || fadeOutMs > 0 {
						adjChain = append(adjChain, "format=rgba")
						if animatedAlpha {
							alpha := keyframeExprAt(c.Keyframes, "opacity", op, fmt.Sprintf("(T-%s)", seconds(c.Start)))
							adjChain = append(adjChain, fmt.Sprintf("geq=r='r(X,Y)':g='g(X,Y)':b='b(X,Y)':a='alpha(X,Y)*clip(%s,0,1)'", alpha))
						} else if op < 0.999 {
							adjChain = append(adjChain, fmt.Sprintf("colorchannelmixer=aa=%.4f", op))
						}
						if fadeInMs > 0 {
							adjChain = append(adjChain, fmt.Sprintf("fade=t=in:st=%s:d=%s:alpha=1", seconds(c.Start), seconds(fadeInMs)))
						}
						if fadeOutMs > 0 {
							adjChain = append(adjChain, fmt.Sprintf("fade=t=out:st=%s:d=%s:alpha=1", seconds(c.Start+max(0, c.Length-fadeOutMs)), seconds(fadeOutMs)))
						}
					}
					fmt.Fprintf(&f, "[%s]split[adjo%d][adjf%d];[adjf%d]%s[adjg%d];[adjo%d][adjg%d]overlay=eof_action=pass:enable='gte(t,%s)*lt(t,%s)'[v%d];\n",
						video, i, i, i, strings.Join(adjChain, ","), i, i, i, seconds(c.Start), seconds(c.Start+c.Length), i)
					video = fmt.Sprintf("v%d", i)
				}
				continue
			}
			info := infos[c.Source]
			srcDur := min(max(1, info.DurationMs()-c.In), sourceSpanMs(c.Length, c.Speed, c.Freeze))
			inIdx := addClipInput(c.Source, c.In, srcDur, c.Freeze)
			chain := buildVideoShotChain(c, srcDur, false, fmt.Sprintf("v_%d", i))
			transMs := effectiveTransDur(c.TransDur, c.Length)
			transSec := float64(transMs) / 1000
			fmt.Fprintf(&f, "[%d:V:0]%s[shot%d];\n", inIdx, strings.Join(chain, ","), i)
			ox := overlayCoordExpr("W", "w", c.Start, c.Keyframes, "x", c.PosX, c.Transition, transSec, true)
			oy := overlayCoordExpr("H", "h", c.Start, c.Keyframes, "y", c.PosY, c.Transition, transSec, false)
			overlay := fmt.Sprintf("overlay=x='%s':y='%s':eof_action=pass:repeatlast=0:enable='gte(t,%s)*lt(t,%s)'", ox, oy, seconds(c.Start), seconds(c.Start+c.Length))
			if c.BlendMode == "" {
				fmt.Fprintf(&f, "[%s][shot%d]%s[v%d];\n", video, i, overlay, i)
			} else {
				mode := c.BlendMode
				if mode == "add" {
					mode = "addition"
				}
				fmt.Fprintf(&f, "color=black@0:s=%dx%d:r=%d:d=%s,format=rgba[blank%d];\n", width, height, fps, seconds(duration), i)
				fmt.Fprintf(&f, "[blank%d][shot%d]%s:format=rgb,format=rgba,split[layer%d][alpha%d];\n", i, i, overlay, i, i)
				fmt.Fprintf(&f, "[alpha%d]alphaextract,format=gbrp[mask%d];[layer%d]format=gbrp[rgb%d];\n", i, i, i, i)
				fmt.Fprintf(&f, "[%s]format=gbrp,split[original%d][below%d];[below%d][rgb%d]blend=all_mode=%s[blend%d];\n", video, i, i, i, i, mode, i)
				fmt.Fprintf(&f, "[original%d][blend%d][mask%d]maskedmerge,format=yuv420p[v%d];\n", i, i, i, i)
			}
			video = fmt.Sprintf("v%d", i)
		}
	}
	captions, err := s.sequenceCaptionCues(ctx, n)
	if err != nil {
		return media.FilterSource{}, err
	}
	var activeTitles []sequenceTitle
	if !trackHidden(n.Tracks, laneTitle) {
		activeTitles = n.Titles
	}
	if trackHidden(n.Tracks, laneCaption) {
		captions = nil
	}
	if len(activeTitles) > 0 || len(captions) > 0 {
		style := defaultCaptionStyle()
		var secondary *styles.Style
		if n.Captions != nil && n.Captions.Style != nil {
			style = *n.Captions.Style
		}
		if n.Captions != nil {
			secondary = n.Captions.Secondary
		}
		ass := filepath.Join(dir, "overlay.ass")
		if err := os.WriteFile(ass, []byte(timelineASS(activeTitles, captions, style, secondary, width, height)), 0600); err != nil {
			return media.FilterSource{}, err
		}
		fmt.Fprintf(&f, "[%s]ass=filename=%s[text];\n", video, filterPath(ass))
		video = "text"
	}
	writeSequenceMix(&f, n, clips, infos, duration, 0, addClipInput)
	path := filepath.Join(dir, "sequence.txt")
	if err := os.WriteFile(path, []byte(f.String()), 0600); err != nil {
		return media.FilterSource{}, err
	}
	if inputCount == 0 {
		for _, p := range paths {
			fInputs = append(fInputs, "-i", p)
		}
	}
	return media.FilterSource{
		Inputs:     fInputs,
		ScriptPath: path,
		VideoMap:   "[" + video + "]",
		AudioMap:   "[sound]",
		Width:      width,
		Height:     height,
		FPS:        fps,
		DurationMs: duration,
	}, nil
}

// sequenceTitle is a text title on the title track, drawn over the picture
// with one of the title presets.
type sequenceTitle struct {
	Text      string  `json:"text"`
	Preset    string  `json:"preset,omitempty" jsonschema:"title preset: standard, headline, lower or accent"`
	Start     int64   `json:"start_ms"`
	Length    int64   `json:"length_ms"`
	Size      float64 `json:"size,omitempty" jsonschema:"custom font size in ASS 288p units"`
	Color     string  `json:"color,omitempty" jsonschema:"custom hex colour #RRGGBB"`
	Alignment int     `json:"alignment,omitempty" jsonschema:"ASS alignment 1..9"`
	AnimIn    string  `json:"anim_in,omitempty" jsonschema:"fade, pop, slide-up, slide-down, zoom or typewriter"`
	AnimHold  string  `json:"anim_hold,omitempty" jsonschema:"loop while shown: breathe, wobble or blink"`
	AnimOut   string  `json:"anim_out,omitempty" jsonschema:"fade, pop, slide-up, slide-down or zoom"`
	AnimMs    int64   `json:"anim_ms,omitempty" jsonschema:"animation duration in ms, default 300"`
}

// sequenceCaptions are subtitles on the source clock of one input, moved
// with that input's V1 clips, so a cut keeps every line on its words.
type sequenceCaptions struct {
	Path   string        `json:"path,omitempty" jsonschema:"absolute subtitle file; the desktop fills it from the workbench when generating"`
	Source int           `json:"source" jsonschema:"zero-based input index whose clock the subtitles follow"`
	Style  *styles.Style `json:"style,omitempty"`
	// Secondary is the style of the second language layer of bilingual
	// captions, whose lines carry layer marks; nil draws one style.
	Secondary *styles.Style `json:"secondary_style,omitempty"`
}

var sequenceAspects = []string{"16:9", "9:16", "1:1", "4:3"}
var sequenceRates = []int{24, 25, 30, 60}

func (n flowNode) validateSequenceSettings() error {
	if n.Aspect != "" && !slices.Contains(sequenceAspects, n.Aspect) {
		return errors.New("invalid sequence aspect")
	}
	if n.FPS != 0 && !slices.Contains(sequenceRates, n.FPS) {
		return errors.New("invalid sequence frame rate")
	}
	if n.Look != "" && lookFilter(n.Look) == "" {
		return errors.New("invalid sequence look")
	}
	if len(n.Titles) > 512 {
		return errors.New("too many titles")
	}
	for i, t := range n.Titles {
		if strings.TrimSpace(t.Text) == "" || len(t.Text) > 2000 || t.Start < 0 || t.Length <= 0 || max(t.Start, t.Length) > 1<<40 || t.Preset != "" && titlePresetIndex(t.Preset) < 0 {
			return fmt.Errorf("invalid title %d", i+1)
		}
	}
	for i, m := range n.Markers {
		if m.At < 0 || len(m.Label) > 200 {
			return fmt.Errorf("invalid marker %d", i+1)
		}
	}
	if n.RangeIn < 0 || n.RangeOut < 0 || (n.RangeOut > 0 && n.RangeOut < n.RangeIn) {
		return errors.New("invalid sequence range")
	}
	if n.VideoTracks != 0 && (n.VideoTracks < 2 || n.VideoTracks > maxVideoTracks) {
		return errors.New("invalid video track count")
	}
	if n.AudioTracks != 0 && (n.AudioTracks < 2 || n.AudioTracks > maxAudioTracks) {
		return errors.New("invalid audio track count")
	}
	if len(n.Tracks) > laneMedia+maxVideoTracks+maxAudioTracks {
		return errors.New("too many track states")
	}
	if c := n.Captions; c != nil && (c.Source < 0 || c.Source >= max(1, len(n.Inputs)) || c.Path != "" && !filepath.IsAbs(c.Path)) {
		return errors.New("invalid sequence captions")
	}
	return nil
}

func overlayCoordExpr(dimBig, dimSmall string, startMs int64, kfs []sequenceKeyframe, param string, base float64, trans string, transSec float64, horizontal bool) string {
	startSec := float64(startMs) / 1000
	offset := strconv.FormatFloat(base, 'f', 4, 64)
	if hasKeyframeParam(kfs, param) {
		offset = "(" + keyframeExprAt(kfs, param, base, fmt.Sprintf("(t-%.4f)", startSec)) + ")"
	}
	slide := ""
	if horizontal && transSec > 0 {
		if trans == "slide-left" {
			slide = fmt.Sprintf("+if(lt(t-%.4f,%.4f),%s*(1-(t-%.4f)/%.4f),0)", startSec, transSec, dimBig, startSec, transSec)
		} else if trans == "slide-right" {
			slide = fmt.Sprintf("-if(lt(t-%.4f,%.4f),%s*(1-(t-%.4f)/%.4f),0)", startSec, transSec, dimBig, startSec, transSec)
		} else if trans == "glitch" {
			progress := fmt.Sprintf("clip((t-%.4f)/%.4f,0,1)", startSec, transSec)
			slide = fmt.Sprintf("+%s*0.08*sin(38*%s)*(1-%s)", dimBig, progress, progress)
		}
	}
	if offset == "0.0000" && slide == "" {
		return fmt.Sprintf("(%s-%s)/2", dimBig, dimSmall)
	}
	return fmt.Sprintf("(%s-%s)/2+(%s)*%s%s", dimBig, dimSmall, offset, dimBig, slide)
}

// sequenceFrame is the output frame of an aspect: the standard HD frame of
// that shape, or the V1 source's own size when the aspect follows it.
func sequenceFrame(aspect string, w, h int) (int, int) {
	switch aspect {
	case "16:9":
		return 1920, 1080
	case "9:16":
		return 1080, 1920
	case "1:1":
		return 1080, 1080
	case "4:3":
		return 1440, 1080
	}
	return w, h
}

func sequenceFPS(fps int) int {
	if fps == 0 {
		return 30
	}
	return fps
}

// sequenceCaptionCues reads the captions and moves them with the V1 clips
// of their input: lines under removed footage go, the rest shift with it.
func (s mcpServer) sequenceCaptionCues(ctx context.Context, n flowNode) ([]subtitle.Cue, error) {
	c := n.Captions
	if c == nil || c.Path == "" {
		return nil, nil
	}
	doc, _, err := s.readDocument(ctx, c.Path)
	if err != nil {
		return nil, err
	}
	return captionCues(doc.Cues, n.Clips, c.Source), nil
}

// captionCues projects cues on input source's clock through the V1 cut.
func captionCues(cues []subtitle.Cue, clips []sequenceClip, source int) []subtitle.Cue {
	spans := sequenceSpans(clips)
	for i := range spans {
		switch spans[i].Source {
		case source:
			spans[i].Source = 0
		case -1:
		default:
			// Footage of another input keeps its room on the clock without
			// borrowing this input's lines.
			spans[i] = flowSpan{Source: -1, End: spans[i].duration()}
		}
	}
	return projectedLines(cues, spans)
}

// filterPath quotes a file for an FFmpeg filter option, whose colons and
// backslashes are separators.
func filterPath(path string) string {
	p := strings.NewReplacer(`\`, "/", ":", `\:`, "'", `\'`).Replace(path)
	return "'" + p + "'"
}

// A nonzero stem selects one audio track before its mixer gain. Ducking
// still follows audible A1 clips from the whole edit, as in the final mix.
func writeSequenceMix(f *strings.Builder, n flowNode, clips []sequenceClip, infos []media.Info, duration int64, stem int, addClipInput func(int, int64, int64, bool) int) {
	var mix strings.Builder
	vCount, aCount := sequenceTrackCounts(&n)
	fmt.Fprintf(f, "anullsrc=r=48000:cl=stereo:d=%s[bed];\n", seconds(duration))
	var a1Spans [][2]int64
	a1Lane := trackIDToLane(2, vCount, aCount)
	for _, c := range clips {
		if !c.Disabled && c.Track == 2 && !c.Muted && !audioTrackEffectiveMuted(n.Tracks, a1Lane, vCount, aCount) {
			a1Spans = append(a1Spans, [2]int64{c.Start, c.Start + c.Length})
		}
	}
	count := 1
	for i, c := range clips {
		if c.Disabled || !isAudioTrackID(c.Track) || c.Muted {
			continue
		}
		lane := trackIDToLane(c.Track, vCount, aCount)
		if stem != 0 {
			if c.Track != audioTrackID(stem) {
				continue
			}
		} else if audioTrackEffectiveMuted(n.Tracks, lane, vCount, aCount) {
			continue
		}
		info := infos[c.Source]
		srcDur := min(max(1, info.DurationMs()-c.In), sourceSpanMs(c.Length, c.Speed, false))
		aInIdx := addClipInput(c.Source, c.In, srcDur, false)
		gain := effectiveGain(c.Gain)
		var achain []string
		achain = append(achain, fmt.Sprintf("atrim=start=0:duration=%s,asetpts=PTS-STARTPTS", seconds(srcDur)))
		if c.Reverse {
			achain = append(achain, "areverse,asetpts=PTS-STARTPTS")
		}
		if at := atempoChain(c.Speed); at != "" {
			achain = append(achain, at)
		}
		achain = append(achain, audioEnhanceFilters(c.EQ, c.Denoise, c.DenoiseAmt, c.VoiceEnhance)...)
		curve := ffmpegFadeCurve(c.FadeCurve)
		fadeInMs := min(c.FadeIn, c.Length)
		fadeOutMs := min(c.FadeOut, c.Length)
		if fadeInMs > 0 {
			achain = append(achain, fmt.Sprintf("afade=t=in:st=0:d=%s:curve=%s", seconds(fadeInMs), curve))
		}
		if fadeOutMs > 0 {
			achain = append(achain, fmt.Sprintf("afade=t=out:st=%s:d=%s:curve=%s", seconds(max(0, c.Length-fadeOutMs)), seconds(fadeOutMs), curve))
		}
		achain = append(achain, "aresample=48000")
		if hasKeyframeParam(c.Keyframes, "volume") {
			achain = append(achain, fmt.Sprintf("volume='%s':eval=frame", keyframeFFExpr(c.Keyframes, "volume", gain)))
		} else {
			achain = append(achain, fmt.Sprintf("volume=%f", gain))
		}
		if c.Duck && len(a1Spans) > 0 {
			if expr := duckVolumeExpr(a1Spans, c.Start, c.Length, media.DefaultDuckLevel, duckRampMs); expr != "" {
				achain = append(achain, fmt.Sprintf("volume='%s':eval=frame", expr))
			}
		}
		if stem == 0 && lane < len(n.Tracks) && n.Tracks[lane].GainDB != 0 {
			achain = append(achain, fmt.Sprintf("volume=%fdB", clampF(n.Tracks[lane].GainDB, -40, 24)))
		}
		achain = append(achain, fmt.Sprintf("adelay=%d:all=1", c.Start))
		fmt.Fprintf(f, "[%d:a:0]%s[a%d];\n", aInIdx, strings.Join(achain, ","), i)
		fmt.Fprintf(&mix, "[a%d]", i)
		count++
	}
	fmt.Fprintf(f, "[bed]%samix=inputs=%d:duration=first:normalize=0,alimiter=level=false:latency=true[sound]", mix.String(), count)
}
