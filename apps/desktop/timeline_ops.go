package main

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

// timelineOpError carries a structured code (such as UNSUPPORTED or
// REVISION_CONFLICT) so MCP, OneBot, and CLI clients get deterministic feedback.
type timelineOpError struct {
	Code    string
	Message string
}

func (e *timelineOpError) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return e.Code + ": " + e.Message
}

// timelineAnchorContext supplies timeline facts for resolving semantic time
// expressions like "playhead", "cut:c2.end+500ms", "caption:3.start", or "beat:8".
type timelineAnchorContext struct {
	FPS        int
	PlayheadMs int64
	DurationMs int64
	RangeInMs  int64
	RangeOutMs int64
	Clips      []sequenceClip
	Markers    []sequenceMarker
	Captions   []subtitle.Cue
	BeatsMs    []int64
}

var (
	reAnchorOffset = regexp.MustCompile(`^(.+?)([+-])([0-9]+(?:\.[0-9]+)?(?:ms|s|m|f)?)$`)
	reDurCompound  = regexp.MustCompile(`^(?:([0-9]+)m)?([0-9]+(?:\.[0-9]+)?)s$`)
)

// resolveTimelineTime parses a numeric millisecond value, duration string
// ("12.5s", "1m4.2s", "500ms"), timecode ("00:01:04.200"), frame index ("375f"),
// or semantic anchor with optional offset ("cut:c2.end+500ms", "playhead-1s").
func resolveTimelineTime(raw string, ctx timelineAnchorContext) (int64, error) {
	expr := strings.TrimSpace(raw)
	if expr == "" {
		return 0, errors.New("empty time expression")
	}
	fps := ctx.FPS
	if fps <= 0 {
		fps = 30
	}
	// Check trailing +offset / -offset on semantic anchors (avoid splitting pure negative numbers).
	if !isPlainSignedNumber(expr) {
		if m := reAnchorOffset.FindStringSubmatch(expr); m != nil {
			baseExpr, sign, deltaExpr := strings.TrimSpace(m[1]), m[2], strings.TrimSpace(m[3])
			if baseExpr != "" {
				baseMs, err := resolveTimelineTimeAtom(baseExpr, ctx, fps)
				if err == nil {
					deltaMs, derr := parseTimeScalarMs(deltaExpr, fps)
					if derr == nil {
						if sign == "-" {
							return max(int64(0), baseMs-deltaMs), nil
						}
						return max(int64(0), baseMs+deltaMs), nil
					}
				}
			}
		}
	}
	return resolveTimelineTimeAtom(expr, ctx, fps)
}

func isPlainSignedNumber(s string) bool {
	if s == "" {
		return false
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func resolveTimelineTimeAtom(expr string, ctx timelineAnchorContext, fps int) (int64, error) {
	low := strings.ToLower(strings.TrimSpace(expr))
	switch low {
	case "start":
		return 0, nil
	case "end":
		return max(int64(0), ctx.DurationMs), nil
	case "playhead":
		return max(int64(0), ctx.PlayheadMs), nil
	case "range:in", "in":
		return max(int64(0), ctx.RangeInMs), nil
	case "range:out", "out":
		if ctx.RangeOutMs > 0 {
			return ctx.RangeOutMs, nil
		}
		return max(int64(0), ctx.DurationMs), nil
	}
	if strings.HasPrefix(low, "cut:") {
		body := expr[4:]
		dot := strings.LastIndexByte(body, '.')
		clipID, edge := body, "start"
		if dot > 0 {
			clipID, edge = body[:dot], strings.ToLower(body[dot+1:])
		}
		for _, c := range ctx.Clips {
			if c.ID == clipID {
				switch edge {
				case "start":
					return c.Start, nil
				case "mid", "middle", "center":
					return c.Start + c.Length/2, nil
				case "end":
					return c.Start + c.Length, nil
				default:
					return 0, fmt.Errorf("unknown cut anchor edge %q", edge)
				}
			}
		}
		return 0, fmt.Errorf("unknown clip ID in anchor %q", expr)
	}
	if strings.HasPrefix(low, "caption:") {
		body := low[8:]
		dot := strings.LastIndexByte(body, '.')
		idxStr, edge := body, "start"
		if dot > 0 {
			idxStr, edge = body[:dot], body[dot+1:]
		}
		idx, err := strconv.Atoi(strings.TrimPrefix(idxStr, "t"))
		if err != nil || idx < 1 || idx > len(ctx.Captions) {
			return 0, fmt.Errorf("caption anchor %q out of range", expr)
		}
		cue := ctx.Captions[idx-1]
		switch edge {
		case "start":
			return cue.StartMs, nil
		case "mid":
			return (cue.StartMs + cue.EndMs) / 2, nil
		case "end":
			return cue.EndMs, nil
		default:
			return 0, fmt.Errorf("unknown caption anchor edge %q", edge)
		}
	}
	if strings.HasPrefix(low, "marker:") {
		want := strings.TrimSpace(expr[7:])
		for _, mk := range ctx.Markers {
			if strings.EqualFold(strings.TrimSpace(mk.Label), want) {
				return mk.At, nil
			}
		}
		return 0, fmt.Errorf("unknown marker %q", want)
	}
	if strings.HasPrefix(low, "beat:") {
		idx, err := strconv.Atoi(strings.TrimSpace(low[5:]))
		if err != nil || idx < 1 || idx > len(ctx.BeatsMs) {
			return 0, fmt.Errorf("beat anchor %q unavailable (detected %d beats)", expr, len(ctx.BeatsMs))
		}
		return ctx.BeatsMs[idx-1], nil
	}
	return parseTimeScalarMs(expr, fps)
}

func parseTimeScalarMs(expr string, fps int) (int64, error) {
	s := strings.TrimSpace(expr)
	low := strings.ToLower(s)
	if strings.HasSuffix(low, "ms") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(low, "ms"), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid time %q", expr)
		}
		return int64(math.Round(v)), nil
	}
	if strings.HasSuffix(low, "f") {
		frames, err := strconv.ParseFloat(strings.TrimSuffix(low, "f"), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid frame index %q", expr)
		}
		return int64(math.Round(frames * 1000.0 / float64(max(1, fps)))), nil
	}
	if m := reDurCompound.FindStringSubmatch(low); m != nil {
		mins := 0.0
		if m[1] != "" {
			mins, _ = strconv.ParseFloat(m[1], 64)
		}
		secs, _ := strconv.ParseFloat(m[2], 64)
		return int64(math.Round((mins*60.0 + secs) * 1000.0)), nil
	}
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		switch len(parts) {
		case 2:
			m, err1 := strconv.ParseFloat(parts[0], 64)
			sec, err2 := strconv.ParseFloat(parts[1], 64)
			if err1 == nil && err2 == nil {
				return int64(math.Round((m*60.0 + sec) * 1000.0)), nil
			}
		case 3:
			h, err1 := strconv.ParseFloat(parts[0], 64)
			m, err2 := strconv.ParseFloat(parts[1], 64)
			sec, err3 := strconv.ParseFloat(parts[2], 64)
			if err1 == nil && err2 == nil && err3 == nil {
				return int64(math.Round((h*3600.0 + m*60.0 + sec) * 1000.0)), nil
			}
		case 4:
			if ms, err := media.ParseSMPTETimecode(s, float64(fps)); err == nil {
				return ms, nil
			}
		}
		return 0, fmt.Errorf("invalid timecode %q", expr)
	}
	// Plain numeric value defaults to milliseconds for backward compatibility with existing MCP callers.
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid time value %q", expr)
	}
	return int64(math.Round(v)), nil
}

// unifiedTimelineOp extends timelineOp with semantic time anchors and
// high-level precision/audio/color/layer operations shared by MCP, OneBot, IPC, and CLI.
type unifiedTimelineRange struct {
	Start   string `json:"start" jsonschema:"start time (ms number, '12.5s', timecode, or semantic anchor)"`
	End     string `json:"end" jsonschema:"end time (ms number, '15.0s', timecode, or semantic anchor)"`
	StartMs *int64 `json:"start_ms,omitempty"`
	EndMs   *int64 `json:"end_ms,omitempty"`
}

// supportedTimelineOps enumerates all actions accepted by applyTimelineOps.
var supportedTimelineOps = []string{
	"add_clip", "update_clip", "remove_clip",
	"add_title", "update_title", "remove_title",
	"add_marker", "update_marker", "remove_marker",
	"set_settings",
	"split_clip", "roll_edit", "slip_clip", "slide_clip", "replace_clip_source",
	"ripple_delete_ranges",
	"set_clip_audio", "set_clip_color",
	"add_adjustment_layer", "compound_clips", "break_apart_compound",
}

// applyTimelineOps executes operations against a cloned flowNode and validates
// the resulting sequence. When dryRun is true, seq is untouched and only the
// preview result is returned.
func applyTimelineOps(seq *flowNode, graph *workflowInput, ops []timelineEditOperation, anchorCtx timelineAnchorContext, dryRun bool) (editTimelineOut, error) {
	if seq == nil {
		return editTimelineOut{}, &timelineOpError{Code: "NO_TIMELINE", Message: "sequence node is missing"}
	}
	working := *seq
	working.Clips = cloneSequenceClips(seq.Clips)
	working.Titles = slices.Clone(seq.Titles)
	working.Markers = slices.Clone(seq.Markers)
	working.Tracks = slices.Clone(seq.Tracks)
	working.Adjust = cloneAdjust(seq.Adjust)
	normalizeTimelineClipIDs(working.ID, working.Clips)

	durBefore := sequenceDurationMs(&working)
	out := editTimelineOut{
		SequenceID:       working.ID,
		DryRun:           dryRun,
		DurationBeforeMs: durBefore,
	}

	resolveTime := func(expr string, msPtr *int64) (int64, error) {
		if strings.TrimSpace(expr) != "" {
			ctx := anchorCtx
			ctx.FPS = sequenceFPS(working.FPS)
			ctx.DurationMs = sequenceDurationMs(&working)
			ctx.RangeInMs = working.RangeIn
			ctx.RangeOutMs = working.RangeOut
			ctx.Clips = working.Clips
			ctx.Markers = working.Markers
			return resolveTimelineTime(expr, ctx)
		}
		if msPtr != nil {
			return *msPtr, nil
		}
		return 0, errors.New("time expression or millisecond value is required")
	}

	for _, op := range ops {
		switch op.Action {
		case "add_clip":
			if op.Clip == nil {
				return editTimelineOut{}, errors.New("add_clip requires clip")
			}
			added := cloneSequenceClip(*op.Clip)
			if op.At != "" {
				ms, err := resolveTime(op.At, nil)
				if err != nil {
					return editTimelineOut{}, err
				}
				added.Start = ms
			}
			if added.ID == "" {
				for {
					added.ID = newSequenceClipID()
					if findClipID(working.Clips, added.ID) < 0 {
						break
					}
				}
			} else {
				if !flowID.MatchString(added.ID) {
					return editTimelineOut{}, fmt.Errorf("invalid clip ID %q", added.ID)
				}
				if findClipID(working.Clips, added.ID) >= 0 {
					return editTimelineOut{}, fmt.Errorf("duplicate clip ID %q", added.ID)
				}
			}
			working.Clips = append(working.Clips, added)
			out.AddedClipIDs = append(out.AddedClipIDs, added.ID)

		case "update_clip":
			if op.ClipID == "" || op.Clip == nil {
				return editTimelineOut{}, errors.New("update_clip requires clip_id and clip")
			}
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			if op.Clip.ID != "" && op.Clip.ID != op.ClipID {
				return editTimelineOut{}, errors.New("updated clip ID must match clip_id")
			}
			updated := cloneSequenceClip(*op.Clip)
			updated.ID = op.ClipID
			working.Clips[idx] = updated
			out.ChangedClipIDs = append(out.ChangedClipIDs, op.ClipID)

		case "remove_clip":
			if op.ClipID == "" {
				return editTimelineOut{}, errors.New("remove_clip requires clip_id")
			}
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			working.Clips = slices.Delete(working.Clips, idx, idx+1)
			out.RemovedClipIDs = append(out.RemovedClipIDs, op.ClipID)

		case "split_clip":
			if op.ClipID == "" {
				return editTimelineOut{}, errors.New("split_clip requires clip_id")
			}
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			atMs, err := resolveTime(op.At, op.AtMs)
			if err != nil {
				return editTimelineOut{}, err
			}
			c := working.Clips[idx]
			if atMs <= c.Start+100 || atMs >= c.Start+c.Length-100 {
				return editTimelineOut{}, fmt.Errorf("split point %dms is outside clip %q (%d..%dms)", atMs, op.ClipID, c.Start, c.Start+c.Length)
			}
			leftLen := atMs - c.Start
			rightLen := c.Length - leftLen
			right := cloneSequenceClip(c)
			right.ID = newSequenceClipID()
			right.Start = atMs
			right.Length = rightLen
			if !c.Freeze {
				right.In = c.In + sourceSpanMs(leftLen, effectiveSpeed(c.Speed), false)
			}
			working.Clips[idx].Length = leftLen
			working.Clips = append(working.Clips, right)
			out.ChangedClipIDs = append(out.ChangedClipIDs, c.ID)
			out.AddedClipIDs = append(out.AddedClipIDs, right.ID)

		case "roll_edit":
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			delta := op.DeltaMs
			if delta == 0 {
				return editTimelineOut{}, errors.New("roll_edit requires non-zero delta_ms")
			}
			left := &working.Clips[idx]
			rightIdx := -1
			for j, cand := range working.Clips {
				if j != idx && cand.Track == left.Track && absInt64(cand.Start-(left.Start+left.Length)) <= 25 {
					rightIdx = j
					break
				}
			}
			if rightIdx < 0 {
				return editTimelineOut{}, fmt.Errorf("clip %q has no touching right neighbor on track %d", op.ClipID, left.Track)
			}
			right := &working.Clips[rightIdx]
			if left.Length+delta < 100 || right.Length-delta < 100 {
				return editTimelineOut{}, errors.New("roll_edit delta would make a clip shorter than 100ms")
			}
			newIn := right.In
			if !right.Freeze && !right.Adjustment {
				newIn = right.In + int64(math.Round(float64(delta)*effectiveSpeed(right.Speed)))
				if newIn < 0 {
					return editTimelineOut{}, errors.New("roll_edit exceeds right clip source start")
				}
			}
			left.Length += delta
			right.Start += delta
			right.Length -= delta
			right.In = newIn
			out.ChangedClipIDs = append(out.ChangedClipIDs, left.ID, right.ID)

		case "slip_clip":
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			c := &working.Clips[idx]
			if c.Freeze || c.Adjustment {
				return editTimelineOut{}, fmt.Errorf("clip %q cannot be slipped", op.ClipID)
			}
			nextIn := c.In + op.DeltaMs
			if nextIn < 0 {
				nextIn = 0
			}
			c.In = nextIn
			out.ChangedClipIDs = append(out.ChangedClipIDs, c.ID)

		case "slide_clip":
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			delta := op.DeltaMs
			if delta == 0 {
				return editTimelineOut{}, errors.New("slide_clip requires non-zero delta_ms")
			}
			cur := &working.Clips[idx]
			leftIdx, rightIdx := -1, -1
			for j, cand := range working.Clips {
				if j == idx || cand.Track != cur.Track {
					continue
				}
				if absInt64(cur.Start-(cand.Start+cand.Length)) <= 25 {
					leftIdx = j
				}
				if absInt64(cand.Start-(cur.Start+cur.Length)) <= 25 {
					rightIdx = j
				}
			}
			if leftIdx < 0 && rightIdx < 0 {
				return editTimelineOut{}, fmt.Errorf("clip %q has no touching neighbors on track %d", op.ClipID, cur.Track)
			}
			if cur.Start+delta < 0 {
				return editTimelineOut{}, errors.New("slide_clip moves before timeline start")
			}
			if leftIdx >= 0 && working.Clips[leftIdx].Length+delta < 100 {
				return editTimelineOut{}, errors.New("slide_clip trims left neighbor below 100ms")
			}
			if rightIdx >= 0 && working.Clips[rightIdx].Length-delta < 100 {
				return editTimelineOut{}, errors.New("slide_clip trims right neighbor below 100ms")
			}
			var nextRightIn int64
			if rightIdx >= 0 {
				r := &working.Clips[rightIdx]
				nextRightIn = r.In
				if !r.Freeze && !r.Adjustment {
					nextRightIn = r.In + int64(math.Round(float64(delta)*effectiveSpeed(r.Speed)))
					if nextRightIn < 0 {
						return editTimelineOut{}, errors.New("slide_clip exceeds right neighbor source start")
					}
				}
			}
			cur.Start += delta
			out.ChangedClipIDs = append(out.ChangedClipIDs, cur.ID)
			if leftIdx >= 0 {
				working.Clips[leftIdx].Length += delta
				out.ChangedClipIDs = append(out.ChangedClipIDs, working.Clips[leftIdx].ID)
			}
			if rightIdx >= 0 {
				r := &working.Clips[rightIdx]
				r.Start += delta
				r.Length -= delta
				r.In = nextRightIn
				out.ChangedClipIDs = append(out.ChangedClipIDs, r.ID)
			}

		case "replace_clip_source":
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			if op.NewSource == nil || *op.NewSource < 0 || *op.NewSource >= len(working.Inputs) {
				return editTimelineOut{}, errors.New("replace_clip_source requires valid new_source index")
			}
			working.Clips[idx].Source = *op.NewSource
			out.ChangedClipIDs = append(out.ChangedClipIDs, working.Clips[idx].ID)

		case "ripple_delete_ranges":
			if len(op.Ranges) == 0 {
				return editTimelineOut{}, errors.New("ripple_delete_ranges requires ranges")
			}
			var parsed [][2]int64
			for _, r := range op.Ranges {
				sMs, err := resolveTime(r.Start, r.StartMs)
				if err != nil {
					return editTimelineOut{}, err
				}
				eMs, err := resolveTime(r.End, r.EndMs)
				if err != nil {
					return editTimelineOut{}, err
				}
				if eMs > sMs {
					parsed = append(parsed, [2]int64{sMs, eMs})
				}
			}
			if len(parsed) == 0 {
				return editTimelineOut{}, errors.New("no valid positive ranges to delete")
			}
			rippleDeleteSequenceRanges(&working, parsed)

		case "set_clip_audio":
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			c := &working.Clips[idx]
			if op.Gain != nil {
				g := clampF(*op.Gain, 0, 16)
				c.Gain = &g
			}
			if op.Muted != nil {
				c.Muted = *op.Muted
			}
			if op.EQ != nil {
				c.EQ = *op.EQ
			}
			if op.Duck != nil {
				c.Duck = *op.Duck
			}
			if op.Denoise != nil {
				c.Denoise = *op.Denoise
			}
			if op.DenoiseAmt != nil {
				c.DenoiseAmt = clampF(*op.DenoiseAmt, 0, 1)
			}
			if op.VoiceEnhance != nil {
				c.VoiceEnhance = *op.VoiceEnhance
			}
			out.ChangedClipIDs = append(out.ChangedClipIDs, c.ID)

		case "set_clip_color":
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			c := &working.Clips[idx]
			if op.Look != nil {
				c.Look = *op.Look
			}
			if op.Adjust != nil {
				c.Adjust = cloneAdjust(op.Adjust)
			}
			if op.LUTPath != nil {
				if strings.TrimSpace(*op.LUTPath) != "" {
					if _, err := media.ValidateCubeLUT(*op.LUTPath); err != nil {
						return editTimelineOut{}, err
					}
				}
				c.LUTPath = strings.TrimSpace(*op.LUTPath)
			}
			if op.LUTIntensity != nil {
				c.LUTIntensity = clampF(*op.LUTIntensity, 0, 1)
			}
			out.ChangedClipIDs = append(out.ChangedClipIDs, c.ID)

		case "add_adjustment_layer":
			startMs, err := resolveTime(op.At, op.AtMs)
			if err != nil {
				return editTimelineOut{}, err
			}
			durMs := op.DeltaMs
			if durMs <= 0 {
				durMs = 5000
			}
			vCount, aCount := sequenceTrackCounts(&working)
			targetTrack := videoTrackID(vCount)
			if trackRangeOverlaps(working.Clips, targetTrack, startMs, startMs+durMs) {
				if vCount >= maxVideoTracks {
					return editTimelineOut{}, errors.New("no free upper video track for adjustment layer")
				}
				ensureTrackStatesN(&working.Tracks, laneMedia+vCount+aCount)
				working.Tracks = slices.Insert(working.Tracks, laneMedia, sequenceTrackState{})
				vCount++
				working.VideoTracks = vCount
				working.AudioTracks = aCount
				targetTrack = videoTrackID(vCount)
			}
			adjClip := sequenceClip{
				ID:         newSequenceClipID(),
				Source:     -1,
				Track:      targetTrack,
				Start:      startMs,
				Length:     durMs,
				Adjustment: true,
			}
			if op.Look != nil {
				adjClip.Look = *op.Look
			}
			if op.Adjust != nil {
				adjClip.Adjust = cloneAdjust(op.Adjust)
			}
			if op.LUTPath != nil && strings.TrimSpace(*op.LUTPath) != "" {
				if _, err := media.ValidateCubeLUT(*op.LUTPath); err != nil {
					return editTimelineOut{}, err
				}
				adjClip.LUTPath = strings.TrimSpace(*op.LUTPath)
				if op.LUTIntensity != nil {
					adjClip.LUTIntensity = clampF(*op.LUTIntensity, 0, 1)
				} else {
					adjClip.LUTIntensity = 1.0
				}
			} else if op.LUTIntensity != nil {
				adjClip.LUTIntensity = clampF(*op.LUTIntensity, 0, 1)
			}
			working.Clips = append(working.Clips, adjClip)
			out.AddedClipIDs = append(out.AddedClipIDs, adjClip.ID)

		case "compound_clips":
			if len(op.ClipIDs) < 2 {
				return editTimelineOut{}, errors.New("compound_clips requires at least 2 clip_ids")
			}
			var idxs []int
			for _, cid := range op.ClipIDs {
				idx := findClipID(working.Clips, cid)
				if idx < 0 {
					return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", cid)
				}
				idxs = append(idxs, idx)
			}
			next, compID, err := compoundClipsInSlice(working.Clips, idxs)
			if err != nil {
				return editTimelineOut{}, err
			}
			working.Clips = next
			out.AddedClipIDs = append(out.AddedClipIDs, compID)
			out.RemovedClipIDs = append(out.RemovedClipIDs, op.ClipIDs...)

		case "break_apart_compound":
			idx := findClipID(working.Clips, op.ClipID)
			if idx < 0 {
				return editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			next, err := breakApartCompoundInSlice(working.Clips, idx)
			if err != nil {
				return editTimelineOut{}, err
			}
			working.Clips = next
			out.RemovedClipIDs = append(out.RemovedClipIDs, op.ClipID)

		case "add_title":
			if op.Title == nil {
				return editTimelineOut{}, errors.New("add_title requires title")
			}
			t := *op.Title
			if op.At != "" {
				ms, err := resolveTime(op.At, nil)
				if err != nil {
					return editTimelineOut{}, err
				}
				t.Start = ms
			}
			working.Titles = append(working.Titles, t)

		case "update_title":
			if op.Title == nil || op.TitleIndex < 0 || op.TitleIndex >= len(working.Titles) {
				return editTimelineOut{}, errors.New("update_title requires a valid title_index and title")
			}
			working.Titles[op.TitleIndex] = *op.Title

		case "remove_title":
			if op.TitleIndex < 0 || op.TitleIndex >= len(working.Titles) {
				return editTimelineOut{}, errors.New("remove_title requires a valid title_index")
			}
			working.Titles = slices.Delete(working.Titles, op.TitleIndex, op.TitleIndex+1)

		case "add_marker":
			if op.Marker == nil {
				return editTimelineOut{}, errors.New("add_marker requires marker")
			}
			mk := *op.Marker
			if op.At != "" {
				ms, err := resolveTime(op.At, nil)
				if err != nil {
					return editTimelineOut{}, err
				}
				mk.At = ms
			}
			working.Markers = append(working.Markers, mk)

		case "update_marker":
			if op.Marker == nil || op.MarkerIndex < 0 || op.MarkerIndex >= len(working.Markers) {
				return editTimelineOut{}, errors.New("update_marker requires a valid marker_index and marker")
			}
			working.Markers[op.MarkerIndex] = *op.Marker

		case "remove_marker":
			if op.MarkerIndex < 0 || op.MarkerIndex >= len(working.Markers) {
				return editTimelineOut{}, errors.New("remove_marker requires a valid marker_index")
			}
			working.Markers = slices.Delete(working.Markers, op.MarkerIndex, op.MarkerIndex+1)

		case "set_settings":
			if op.Settings == nil {
				return editTimelineOut{}, errors.New("set_settings requires settings")
			}
			applyTimelineSettings(&working, *op.Settings)

		default:
			return editTimelineOut{}, &timelineOpError{
				Code:    "UNSUPPORTED",
				Message: fmt.Sprintf("unsupported timeline operation %q (supported: %s)", op.Action, strings.Join(supportedTimelineOps, ", ")),
			}
		}
	}

	// Validate sequence & workflow graph on the working copy before committing.
	if graph != nil {
		testGraph := *graph
		testGraph.Nodes = slices.Clone(graph.Nodes)
		for i := range testGraph.Nodes {
			if testGraph.Nodes[i].ID == working.ID {
				testGraph.Nodes[i] = working
				break
			}
		}
		if err := testGraph.validateDraft(); err != nil {
			return editTimelineOut{}, err
		}
	} else if err := validateSequence(working.Clips, strings.Repeat("M", len(working.Inputs))); err != nil {
		return editTimelineOut{}, err
	}

	out.DurationAfterMs = sequenceDurationMs(&working)
	if !dryRun {
		*seq = working
	}
	return out, nil
}

func sequenceDurationMs(seq *flowNode) int64 {
	var d int64
	for _, c := range seq.Clips {
		d = max(d, c.Start+c.Length)
	}
	for _, t := range seq.Titles {
		d = max(d, t.Start+t.Length)
	}
	return d
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func trackRangeOverlaps(clips []sequenceClip, trackID int, startMs, endMs int64) bool {
	for _, c := range clips {
		if c.Track != trackID {
			continue
		}
		if c.Start < endMs && c.Start+c.Length > startMs {
			return true
		}
	}
	return false
}

// Merge in ascending order before cutting right to left. One long clip
// can cover several shorter, disjoint clips selected on another track.
func mergeRippleRanges[T ~int64](ranges [][2]T) [][2]T {
	slices.SortFunc(ranges, func(a, b [2]T) int { return cmp.Compare(a[0], b[0]) })
	merged := ranges[:0]
	for _, r := range ranges {
		if r[1] <= r[0] {
			continue
		}
		if k := len(merged) - 1; k >= 0 && r[0] <= merged[k][1] {
			merged[k][1] = max(merged[k][1], r[1])
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

// rippleDeleteSequenceRanges removes intervals from clips, titles and markers.
func rippleDeleteSequenceRanges(seq *flowNode, ranges [][2]int64) {
	merged := mergeRippleRanges(ranges)
	for i := len(merged) - 1; i >= 0; i-- {
		s0, s1 := merged[i][0], merged[i][1]
		gap := s1 - s0
		nextClips := make([]sequenceClip, 0, len(seq.Clips))
		for _, c := range seq.Clips {
			cEnd := c.Start + c.Length
			switch {
			case cEnd <= s0:
				nextClips = append(nextClips, c)
			case c.Start >= s1:
				c.Start -= gap
				nextClips = append(nextClips, c)
			case c.Start < s0 && cEnd > s1:
				left := cloneSequenceClip(c)
				left.Length = s0 - c.Start
				if c.Reverse && !c.Freeze && !c.Adjustment {
					left.In = c.In + sourceSpanMs(cEnd-s0, effectiveSpeed(c.Speed), false)
				}
				right := cloneSequenceClip(c)
				right.ID = newSequenceClipID()
				right.Start = s0
				right.Length = cEnd - s1
				if !c.Freeze && !c.Reverse && !c.Adjustment {
					right.In = c.In + sourceSpanMs(s1-c.Start, effectiveSpeed(c.Speed), false)
				}
				if left.Length >= 50 {
					nextClips = append(nextClips, left)
				}
				if right.Length >= 50 {
					nextClips = append(nextClips, right)
				}
			case c.Start < s0:
				c.Length = s0 - c.Start
				if c.Reverse && !c.Freeze && !c.Adjustment {
					c.In += sourceSpanMs(cEnd-s0, effectiveSpeed(c.Speed), false)
				}
				if c.Length >= 50 {
					nextClips = append(nextClips, c)
				}
			case cEnd > s1:
				trim := s1 - c.Start
				c.Start = s0
				c.Length = cEnd - s1
				if !c.Freeze && !c.Reverse && !c.Adjustment {
					c.In += sourceSpanMs(trim, effectiveSpeed(c.Speed), false)
				}
				if c.Length >= 50 {
					nextClips = append(nextClips, c)
				}
			}
		}
		seq.Clips = nextClips

		nextTitles := make([]sequenceTitle, 0, len(seq.Titles))
		for _, t := range seq.Titles {
			tEnd := t.Start + t.Length
			if tEnd <= s0 {
				nextTitles = append(nextTitles, t)
			} else if t.Start >= s1 {
				t.Start -= gap
				nextTitles = append(nextTitles, t)
			} else {
				t.Length -= min(s1, tEnd) - max(s0, t.Start)
				t.Start = min(s0, t.Start)
				if t.Length > 0 {
					nextTitles = append(nextTitles, t)
				}
			}
		}
		seq.Titles = nextTitles

		nextMarkers := make([]sequenceMarker, 0, len(seq.Markers))
		for _, mk := range seq.Markers {
			if mk.At < s0 {
				nextMarkers = append(nextMarkers, mk)
			} else if mk.At >= s1 {
				mk.At -= gap
				nextMarkers = append(nextMarkers, mk)
			}
		}
		seq.Markers = nextMarkers
	}
}
