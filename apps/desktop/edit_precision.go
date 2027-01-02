package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

const minClipLength = 100 * time.Millisecond

// clipSourceLimit returns the maximum available source duration for clip i.
func (p *productionState) clipSourceLimit(i int) time.Duration {
	if i < 0 || i >= len(p.clips) {
		return 0
	}
	c := p.clips[i]
	if m := p.source(c.Input); m != nil && m.length > 0 {
		return time.Duration(m.length) * time.Millisecond
	}
	return c.In + time.Duration(sourceSpanMs(c.Length.Milliseconds(), c.Rate(), c.Freeze))*time.Millisecond + time.Hour
}

// adjacentClipOnTrack finds the clip on the same track whose edge touches
// clip i's right edge (dir > 0) or left edge (dir < 0) within 25ms.
func (p *productionState) adjacentClipOnTrack(i int, dir int) int {
	if i < 0 || i >= len(p.clips) {
		return -1
	}
	c := p.clips[i]
	best := -1
	bestGap := 26 * time.Millisecond
	for j, other := range p.clips {
		if j == i || other.Track != c.Track || isCaption(other) {
			continue
		}
		var gap time.Duration
		if dir > 0 {
			gap = other.Start - c.End()
		} else {
			gap = c.Start - other.End()
		}
		if gap < 0 {
			gap = -gap
		}
		if gap < bestGap {
			bestGap = gap
			best = j
		}
	}
	return best
}

// rollEdit moves the shared cut boundary between clip i (left) and its
// touching right neighbor by delta without changing total timeline duration.
func (p *productionState) rollEdit(i int, delta time.Duration) bool {
	if i < 0 || i >= len(p.clips) || delta == 0 || p.isLaneLocked(p.clips[i].Track) {
		return false
	}
	right := p.adjacentClipOnTrack(i, 1)
	if right < 0 || p.isLaneLocked(p.clips[right].Track) {
		return false
	}
	left := p.clips[i]
	next := p.clips[right]
	d := clampRollDelta(left, p.clipSourceLimit(i), next, p.clipSourceLimit(right), delta)
	if d == 0 {
		return false
	}
	applyRoll := func(li, ri int) {
		l := &p.clips[li]
		r := &p.clips[ri]
		l.Length += d
		r.Start += d
		r.Length -= d
		if !r.Freeze && !clipExtra(r).Adjustment {
			r.In += time.Duration(math.Round(float64(d) * r.Rate()))
			if r.In < 0 {
				r.In = 0
			}
		}
	}
	applyRoll(i, right)
	// Keep linked A/V partner synchronized if also touching a partner on its track.
	if partner := p.linkedPartner(i); partner >= 0 && !p.isLaneLocked(p.clips[partner].Track) {
		if partnerRight := p.adjacentClipOnTrack(partner, 1); partnerRight >= 0 && !p.isLaneLocked(p.clips[partnerRight].Track) {
			if p.clips[partner].End() == left.End() && p.clips[partnerRight].Start == next.Start {
				applyRoll(partner, partnerRight)
			}
		}
	}
	p.noteEdit("Roll edit")
	p.commitSequence()
	return true
}

func clampRollDelta(left timeline.Clip, leftLimit time.Duration, right timeline.Clip, rightLimit time.Duration, delta time.Duration) time.Duration {
	// Left clip bounds: length >= minClipLength and In + length*rate <= leftLimit.
	leftFree := left.Freeze || clipExtra(&left).Adjustment
	rightFree := right.Freeze || clipExtra(&right).Adjustment
	maxGrowLeft := time.Duration(math.Floor(float64(max(0, leftLimit-left.In))/left.Rate())) - left.Length
	if leftFree {
		maxGrowLeft = time.Hour
	}
	minShrinkLeft := -(left.Length - minClipLength)

	// Right clip bounds: moving Start right by d shrinks length by d and increases In by d*rate.
	maxMoveRight := right.Length - minClipLength
	maxMoveLeft := -time.Duration(math.Floor(float64(right.In) / right.Rate()))
	if rightFree {
		maxMoveLeft = -time.Hour
	}
	// Also ensure expanding right clip leftward does not exceed rightLimit.
	if !rightFree {
		maxRightSpan := time.Duration(math.Floor(float64(max(0, rightLimit)) / right.Rate()))
		if right.Length-maxMoveLeft > maxRightSpan {
			maxMoveLeft = right.Length - maxRightSpan
		}
	}
	lo := max(minShrinkLeft, maxMoveLeft)
	hi := min(maxGrowLeft, maxMoveRight)
	if lo > hi {
		return 0
	}
	return max(lo, min(hi, delta))
}

// slipClip shifts a clip's source In point by delta while keeping its timeline
// Start and Length unchanged.
func (p *productionState) slipClip(i int, delta time.Duration) bool {
	if i < 0 || i >= len(p.clips) || delta == 0 || p.isLaneLocked(p.clips[i].Track) {
		return false
	}
	c := &p.clips[i]
	if c.Freeze || clipExtra(c).Adjustment {
		return false
	}
	limit := p.clipSourceLimit(i)
	span := time.Duration(sourceSpanMs(c.Length.Milliseconds(), c.Rate(), false)) * time.Millisecond
	maxIn := max(time.Duration(0), limit-span)
	nextIn := max(time.Duration(0), min(maxIn, c.In+delta))
	actual := nextIn - c.In
	if actual == 0 {
		return false
	}
	c.In = nextIn
	if partner := p.linkedPartner(i); partner >= 0 && !p.isLaneLocked(p.clips[partner].Track) {
		pc := &p.clips[partner]
		pLimit := p.clipSourceLimit(partner)
		pSpan := time.Duration(sourceSpanMs(pc.Length.Milliseconds(), pc.Rate(), false)) * time.Millisecond
		pMaxIn := max(time.Duration(0), pLimit-pSpan)
		pc.In = max(time.Duration(0), min(pMaxIn, pc.In+actual))
	}
	p.noteEdit("Slip edit")
	p.commitSequence()
	return true
}

// slideClip moves clip i earlier/later between its touching left and right
// neighbors while keeping total timeline duration constant by trimming one
// neighbor and extending the other.
func (p *productionState) slideClip(i int, delta time.Duration) bool {
	if i < 0 || i >= len(p.clips) || delta == 0 || p.isLaneLocked(p.clips[i].Track) {
		return false
	}
	leftIdx := p.adjacentClipOnTrack(i, -1)
	rightIdx := p.adjacentClipOnTrack(i, 1)
	if leftIdx < 0 && rightIdx < 0 {
		return false
	}
	lo := -p.clips[i].Start
	hi := time.Hour
	if leftIdx >= 0 {
		if p.isLaneLocked(p.clips[leftIdx].Track) {
			return false
		}
		l := p.clips[leftIdx]
		lo = max(lo, -(l.Length - minClipLength))
		if !l.Freeze && !clipExtra(&l).Adjustment {
			maxGrow := time.Duration(math.Floor(float64(max(0, p.clipSourceLimit(leftIdx)-l.In))/l.Rate())) - l.Length
			hi = min(hi, maxGrow)
		}
	}
	if rightIdx >= 0 {
		if p.isLaneLocked(p.clips[rightIdx].Track) {
			return false
		}
		r := p.clips[rightIdx]
		hi = min(hi, r.Length-minClipLength)
		if !r.Freeze && !clipExtra(&r).Adjustment {
			maxExtendLeft := -time.Duration(math.Floor(float64(r.In) / r.Rate()))
			lo = max(lo, maxExtendLeft)
		}
	}
	if lo > hi {
		return false
	}
	d := max(lo, min(hi, delta))
	if d == 0 {
		return false
	}
	p.clips[i].Start += d
	if leftIdx >= 0 {
		p.clips[leftIdx].Length += d
	}
	if rightIdx >= 0 {
		r := &p.clips[rightIdx]
		r.Start += d
		r.Length -= d
		if !r.Freeze && !clipExtra(r).Adjustment {
			r.In += time.Duration(math.Round(float64(d) * r.Rate()))
			if r.In < 0 {
				r.In = 0
			}
		}
	}
	p.noteEdit("Slide edit")
	p.commitSequence()
	return true
}

// replaceClipSource swaps clip i's source media to newInput while preserving
// all visual/audio effects, color grade, LUT, fades, speed, gain, and keyframes.
func (p *productionState) replaceClipSource(i int, newInput int) bool {
	if i < 0 || i >= len(p.clips) || p.isLaneLocked(p.clips[i].Track) {
		return false
	}
	m := p.source(newInput)
	if m == nil || m.length <= 0 {
		return false
	}
	vCount, aCount := p.trackCounts()
	trackID := laneToTrackID(p.clips[i].Track, vCount, aCount)
	if !m.canPlace(trackID) {
		return false
	}
	c := &p.clips[i]
	c.Input = newInput
	srcDur := time.Duration(m.length) * time.Millisecond
	c.Source = srcDur
	c.Name = p.assetName(p.node(p.sequence).Inputs[newInput])
	if !c.Freeze {
		span := time.Duration(sourceSpanMs(c.Length.Milliseconds(), c.Rate(), false)) * time.Millisecond
		if c.In >= srcDur {
			c.In = 0
		}
		if c.In+span > srcDur {
			if span <= srcDur {
				c.In = srcDur - span
			} else {
				c.In = 0
				c.Length = max(time.Millisecond, time.Duration(math.Floor(float64(srcDur)/c.Rate())))
				c.FadeIn = min(c.FadeIn, c.Length)
				c.FadeOut = min(c.FadeOut, c.Length)
			}
		}
	}
	p.noteEdit("Replace clip source")
	p.commitSequence()
	return true
}

// addAdjustmentLayer inserts a source-less adjustment layer clip onto the
// foreground video track at playhead (or at) for duration length.
func (p *productionState) addAdjustmentLayer(at, length time.Duration) int {
	n := p.node(p.sequence)
	if n == nil {
		return -1
	}
	if length < minClipLength {
		length = 5 * time.Second
	}
	vCount, aCount := p.trackCounts()
	targetTrack := videoTrackID(vCount)
	lane := trackIDToLane(targetTrack, vCount, aCount)
	startMs, durMs := at.Milliseconds(), length.Milliseconds()
	needNewTrack := p.isLaneLocked(lane) || trackRangeOverlaps(n.Clips, targetTrack, startMs, startMs+durMs)
	if needNewTrack {
		if vCount >= maxVideoTracks {
			return -1
		}
		p.pushNodeEdit(locales.StudioAddAdjustmentLayer())
		ensureTrackStatesN(&n.Tracks, laneMedia+vCount+aCount)
		n.Tracks = slices.Insert(n.Tracks, laneMedia, sequenceTrackState{})
		vCount++
		n.VideoTracks = vCount
		n.AudioTracks = aCount
		targetTrack = videoTrackID(vCount)
		adj := sequenceClip{
			ID:         newSequenceClipID(),
			Source:     -1,
			Track:      targetTrack,
			Start:      startMs,
			Length:     durMs,
			Adjustment: true,
		}
		n.Clips = append(n.Clips, adj)
		p.invalidateSequence()
		p.restoreTimeline(n)
		idx := p.clipIndexByID(adj.ID)
		if idx >= 0 {
			p.edit.Select(idx)
		}
		return idx
	}
	extra := &sequenceClip{
		ID:         newSequenceClipID(),
		Source:     -1,
		Track:      targetTrack,
		Start:      startMs,
		Length:     durMs,
		Adjustment: true,
	}
	cl := timeline.Clip{
		Input:   -1,
		Track:   lane,
		Name:    locales.StudioAdjustmentLayer(),
		Start:   at,
		Length:  length,
		Gain:    1,
		Opacity: 1,
		Speed:   1,
		Extra:   extra,
	}
	p.clips = append(p.clips, cl)
	idx := len(p.clips) - 1
	p.edit.Select(idx)
	p.noteEdit(locales.StudioAddAdjustmentLayer())
	p.commitSequence()
	return idx
}

func (p *productionState) clipIndexByID(id string) int {
	if id == "" {
		return -1
	}
	for i := range p.clips {
		if ex := clipExtra(&p.clips[i]); ex != nil && ex.ID == id {
			return i
		}
	}
	return -1
}

// compoundClipsInSlice groups the clips at indices into a single compound
// sequenceClip whose child clips use coordinates relative to the compound start.
func compoundClipsInSlice(clips []sequenceClip, indices []int) ([]sequenceClip, string, error) {
	if len(indices) < 2 {
		return nil, "", errors.New("select at least 2 clips to create a compound clip")
	}
	selected := map[int]bool{}
	var children []sequenceClip
	minStart := int64(1 << 62)
	maxEnd := int64(0)
	targetTrack := -1
	for _, idx := range indices {
		if idx < 0 || idx >= len(clips) || selected[idx] {
			continue
		}
		selected[idx] = true
		c := cloneSequenceClip(clips[idx])
		if targetTrack < 0 || isVideoTrackID(c.Track) {
			targetTrack = c.Track
		}
		minStart = min(minStart, c.Start)
		maxEnd = max(maxEnd, c.Start+c.Length)
		children = append(children, c)
	}
	if len(children) < 2 {
		return nil, "", errors.New("select at least 2 valid clips to create a compound clip")
	}
	for i := range children {
		children[i].Start -= minStart
	}
	compID := newSequenceClipID()
	comp := sequenceClip{
		ID:       compID,
		Source:   -1,
		Track:    targetTrack,
		Start:    minStart,
		Length:   max(100, maxEnd-minStart),
		Compound: encodeCompoundChildren(children),
	}
	out := make([]sequenceClip, 0, len(clips)-len(children)+1)
	for i, c := range clips {
		if !selected[i] {
			out = append(out, c)
		}
	}
	out = append(out, comp)
	return out, compID, nil
}

// breakApartCompoundInSlice expands compound clip at idx back into its child clips.
func breakApartCompoundInSlice(clips []sequenceClip, idx int) ([]sequenceClip, error) {
	if idx < 0 || idx >= len(clips) || !clips[idx].hasCompound() {
		return nil, errors.New("selected clip is not a compound clip")
	}
	expanded := compoundWindow(clips[idx])
	if len(expanded) == 0 {
		return nil, errors.New("no clips in the selected compound range")
	}
	out := make([]sequenceClip, 0, len(clips)-1+len(expanded))
	out = append(out, clips[:idx]...)
	out = append(out, expanded...)
	out = append(out, clips[idx+1:]...)
	normalizeSequenceClipIDs(out)
	return out, nil
}

// syncAudioClip aligns targetIdx against refIdx on the active timeline using
// either waveform cross-correlation or BWF/SMPTE timecode metadata.
func (a *NativeApp) syncAudioClips(refIdx, targetIdx int, method string) {
	p := &a.production
	if refIdx < 0 || refIdx >= len(p.clips) || targetIdx < 0 || targetIdx >= len(p.clips) || refIdx == targetIdx {
		return
	}
	refM := p.source(p.clips[refIdx].Input)
	tgtM := p.source(p.clips[targetIdx].Input)
	if refM == nil || tgtM == nil || refM.path == "" || tgtM.path == "" {
		return
	}
	refStart := p.clips[refIdx].Start
	targetID := clipExtra(&p.clips[targetIdx]).ID
	refPath, tgtPath := refM.path, tgtM.path
	ff, fp := a.ffmpeg, a.probe
	title := "Sync by Waveform"
	if method == media.SyncMethodTimecode {
		title = "Sync by Timecode"
	}
	a.runEdit(title, func(ctx context.Context) (func(), error) {
		var res media.SyncResult
		var err error
		if method == media.SyncMethodTimecode {
			res, err = media.SyncByTimecode(ctx, fp, refPath, tgtPath)
		} else {
			res, err = media.SyncByWaveform(ctx, ff, refPath, tgtPath, media.WaveformSyncOptions{})
		}
		if err != nil {
			return nil, err
		}
		return func() {
			idx := targetIdx
			if targetID != "" {
				idx = p.clipIndexByID(targetID)
			}
			if idx < 0 || idx >= len(p.clips) {
				return
			}
			newStart := max(time.Duration(0), refStart+time.Duration(res.OffsetMs)*time.Millisecond)
			p.clips[idx].Start = newStart
			p.noteEdit(title)
			p.commitSequence()
			a.status = fmt.Sprintf("%s: offset %+dms (confidence %.0f%%)", title, res.OffsetMs, res.Confidence*100)
		}, nil
	})
}

// autoBalanceLoudness measures A1 dialogue clips and normalizes clip gains to
// targetLUFS (respecting true-peak ceiling) while gently leveling A2+ music clips.
func (a *NativeApp) autoBalanceLoudness(opts media.LoudnessOptions) {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || len(p.clips) == 0 {
		return
	}
	normOpts := opts.Normalized()
	vCount, aCount := p.trackCounts()
	type job struct {
		idx    int
		id     string
		path   string
		inMs   int64
		durMs  int64
		isMain bool
	}
	var targets []job
	for i, c := range p.clips {
		if c.Disabled || c.Muted || c.Input < 0 {
			continue
		}
		tid := laneToTrackID(c.Track, vCount, aCount)
		if !isAudioTrackID(tid) {
			continue
		}
		m := p.source(c.Input)
		if m == nil || m.path == "" {
			continue
		}
		targets = append(targets, job{
			idx:    i,
			id:     clipExtra(&p.clips[i]).ID,
			path:   m.path,
			inMs:   c.In.Milliseconds(),
			durMs:  sourceSpanMs(c.Length.Milliseconds(), c.Rate(), false),
			isMain: tid == 2,
		})
	}
	if len(targets) == 0 {
		return
	}
	ff := a.ffmpeg
	a.runEdit(locales.StudioAudio(), func(ctx context.Context) (func(), error) {
		type gainUpdate struct {
			idx  int
			id   string
			gain float64
		}
		var updates []gainUpdate
		for _, j := range targets {
			m, err := media.MeasureLoudness(ctx, ff, j.path, j.inMs, j.durMs)
			if err != nil || !m.IsFinite() {
				continue
			}
			clipOpts := normOpts
			if !j.isMain {
				// Keep background music tracks ~10 LU below dialogue target.
				clipOpts.Preset = media.LoudnessPresetCustom
				clipOpts.TargetLUFS = max(media.MinTargetLUFS, normOpts.TargetLUFS-10.0)
				clipOpts.TruePeakEnabled = normOpts.TruePeakEnabled
				clipOpts.MaxTruePeakDBTP = normOpts.MaxTruePeakDBTP
			}
			adj := media.ComputeNormalizationGain(m, clipOpts)
			updates = append(updates, gainUpdate{idx: j.idx, id: j.id, gain: clampF(adj.LinearGain, 0.05, 16.0)})
		}
		return func() {
			applied := 0
			for _, u := range updates {
				idx := u.idx
				if u.id != "" {
					idx = p.clipIndexByID(u.id)
				}
				if idx >= 0 && idx < len(p.clips) && math.Abs(p.clips[idx].Gain-u.gain) >= 0.005 {
					p.clips[idx].Gain = u.gain
					applied++
				}
			}
			if applied > 0 {
				p.noteEdit(locales.StudioAutoLoudness())
				p.commitSequence()
				a.status = fmt.Sprintf("Balanced loudness on %d audio clips (target %.1f LUFS)", applied, normOpts.TargetLUFS)
			}
		}, nil
	})
}

// SilenceCutOptions configures silence detection and rough-cut padding.
type SilenceCutOptions struct {
	NoiseDB       float64 `json:"noiseDb"`
	MinSilenceSec float64 `json:"minSilenceSec"`
	PadMs         int64   `json:"padMs"`
}

func (o SilenceCutOptions) Normalized() SilenceCutOptions {
	if o.NoiseDB == 0 {
		o.NoiseDB = -35.0
	}
	o.NoiseDB = clampF(o.NoiseDB, -75, -10)
	if o.MinSilenceSec <= 0 {
		o.MinSilenceSec = 0.6
	}
	o.MinSilenceSec = clampF(o.MinSilenceSec, 0.1, 10.0)
	if o.PadMs <= 0 {
		o.PadMs = 150
	}
	o.PadMs = max(int64(0), min(int64(1000), o.PadMs))
	return o
}

// computeTimelineSilenceRanges maps cached per-source silence detections onto
// the current multi-clip timeline so removeSilence works on already-edited sequences.
func computeTimelineSilenceRanges(ctx context.Context, ffmpeg, ffprobe, cacheDir string, clips []sequenceClip, inputPaths []string, opts SilenceCutOptions) ([][2]time.Duration, error) {
	opts = opts.Normalized()
	clips = flattenCompoundClips(clips)
	// Collect primary audio/video clips carrying speech.
	var speechClips []sequenceClip
	for _, c := range clips {
		if c.Disabled || c.Muted || c.Source < 0 || c.Source >= len(inputPaths) {
			continue
		}
		if c.Track == 2 {
			speechClips = append(speechClips, c)
		}
	}
	if len(speechClips) == 0 {
		for _, c := range clips {
			if !c.Disabled && c.Track == 1 && c.Source >= 0 && c.Source < len(inputPaths) {
				speechClips = append(speechClips, c)
			}
		}
	}
	if len(speechClips) == 0 {
		return nil, errors.New("timeline has no audio/video clips to analyze")
	}
	analysisCache := map[string]media.MediaAnalysis{}
	var ranges [][2]time.Duration
	for _, c := range speechClips {
		path := inputPaths[c.Source]
		if path == "" {
			continue
		}
		an, ok := analysisCache[path]
		if !ok {
			var err error
			an, err = media.AnalyzeMedia(ctx, ffmpeg, ffprobe, cacheDir, path, media.MediaAnalysisOptions{
				SilenceNoiseDB: opts.NoiseDB,
				SilenceMinSec:  opts.MinSilenceSec,
			})
			if err != nil {
				return nil, err
			}
			analysisCache[path] = an
		}
		rate := effectiveSpeed(c.Speed)
		srcIn := c.In
		srcOut := c.In + sourceSpanMs(c.Length, rate, c.Freeze)
		for _, sil := range an.Silences {
			// Trim padding inward so speech keeps its breath at both edges.
			s0 := max(srcIn, sil.StartMs+opts.PadMs)
			s1 := min(srcOut, sil.EndMs-opts.PadMs)
			if s1-s0 < 100 {
				continue
			}
			tl0 := c.Start + int64(math.Round(float64(s0-srcIn)/rate))
			tl1 := c.Start + int64(math.Round(float64(s1-srcIn)/rate))
			if tl1 > tl0 {
				ranges = append(ranges, [2]time.Duration{
					time.Duration(tl0) * time.Millisecond,
					time.Duration(tl1) * time.Millisecond,
				})
			}
		}
	}
	if len(ranges) == 0 {
		return nil, nil
	}
	slices.SortFunc(ranges, func(a, b [2]time.Duration) int {
		if a[0] < b[0] {
			return -1
		}
		if a[0] > b[0] {
			return 1
		}
		return 0
	})
	merged := ranges[:0]
	for _, r := range ranges {
		if k := len(merged) - 1; k >= 0 && r[0] <= merged[k][1] {
			merged[k][1] = max(merged[k][1], r[1])
			continue
		}
		merged = append(merged, r)
	}
	return merged, nil
}
