package main

import (
	"context"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitlerender"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

// The timeline's lanes, top to bottom: the workbench's subtitles as they
// follow the cut, titles, then the media tracks of the sequence (V2, V1,
// A1, A2). A media clip's lane is its sequence track plus laneMedia.
const (
	laneCaption = 0
	laneTitle   = 1
	laneMedia   = 2
	laneCount   = 6

	inputCaption = -1
	inputTitle   = -2 // a title clip's Input is inputTitle minus its index
)

func isTitle(cl timeline.Clip) bool { return cl.Input <= inputTitle }

// Adjustment layers and compound clips also have no source (Input == -1).
// Only the CC lane is a temporary projection rebuilt on each refresh.
func isCaption(cl timeline.Clip) bool { return cl.Track == laneCaption && cl.Input == inputCaption }
func titleIndex(cl timeline.Clip) int { return inputTitle - cl.Input }

// sequenceEdit is one undo step of a timeline: its clips, titles and metadata.
type sequenceEdit struct {
	label      string
	clips      []sequenceClip
	titles     []sequenceTitle
	markers    []sequenceMarker
	rangeIn    int64
	rangeOut   int64
	look       string
	adjust     *sequenceAdjust
	tracks     []sequenceTrackState
	vTracks    int
	aTracks    int
	inputs     []string
	mediaNodes []flowNode
}

func (p *productionState) snapshotMediaNodes() []flowNode {
	var out []flowNode
	for _, n := range p.graph.Nodes {
		if n.Kind == "media" {
			out = append(out, n)
		}
	}
	return out
}

func (p *productionState) restoreMediaNodes(saved []flowNode) {
	if saved == nil {
		return
	}
	var mediaIdx []int
	for i, n := range p.graph.Nodes {
		if n.Kind == "media" {
			mediaIdx = append(mediaIdx, i)
		}
	}
	sameIDs := len(mediaIdx) == len(saved)
	if sameIDs {
		for i, idx := range mediaIdx {
			if p.graph.Nodes[idx].ID != saved[i].ID {
				sameIDs = false
				break
			}
		}
	}
	if sameIDs {
		for i, idx := range mediaIdx {
			p.graph.Nodes[idx] = saved[i]
		}
		return
	}
	var rebuilt []flowNode
	inserted := false
	for _, n := range p.graph.Nodes {
		if n.Kind == "media" {
			if !inserted {
				rebuilt = append(rebuilt, saved...)
				inserted = true
			}
			continue
		}
		rebuilt = append(rebuilt, n)
	}
	if !inserted {
		rebuilt = append(slices.Clone(saved), rebuilt...)
	}
	p.graph.Nodes = rebuilt
}

func (p *productionState) noteEdit(label string) {
	if label != "" {
		p.pendingEditLabel = label
	}
}

func (p *productionState) undoTooltip() string {
	label := locales.EditorUndo()
	if k := len(p.undo); k > 0 && p.undo[k-1].label != "" {
		label = locales.StudioUndoAction(p.undo[k-1].label)
	}
	return tooltipWithShortcut(label, "Ctrl+Z")
}

func (p *productionState) redoTooltip() string {
	label := locales.EditorRedo()
	if k := len(p.redo); k > 0 && p.redo[k-1].label != "" {
		label = locales.StudioRedoAction(p.redo[k-1].label)
	}
	return tooltipWithShortcut(label, "Ctrl+Y")
}

// Extract the same half-open interval from every track. A crossing clip
// needs two different source offsets; a title can simply stay on screen.
func (p *productionState) ripple(start, end time.Duration) {
	p.rippleRanges([][2]time.Duration{{start, end}})
}

// rippleRanges extracts several intervals, latest first so earlier ones
// keep their place, as one undo step.
func (p *productionState) rippleRanges(ranges [][2]time.Duration) {
	ranges = mergeRippleRanges(slices.Clone(ranges))
	if len(ranges) == 0 {
		return
	}
	slices.Reverse(ranges)
	if p.pendingEditLabel == "" {
		p.noteEdit(locales.StudioRipple())
	}
	for _, r := range ranges {
		p.cutClips(r[0], r[1])
	}
	first := ranges[len(ranges)-1][0]
	p.edit.Select(-1)
	p.edit.SelectMarker(-1)
	p.playhead = min(first, p.end())
	p.edit.Reveal(p.playhead)
	if p.program != nil {
		p.program.Pause()
	}
	p.commitSequence()
	if n := p.node(p.sequence); n != nil {
		for _, r := range ranges {
			cutMarkers(n, r[0], r[1])
		}
	}
}

func (p *productionState) cutClips(start, end time.Duration) {
	out := make([]timeline.Clip, 0, len(p.clips))
	for _, cl := range p.clips {
		switch {
		case isCaption(cl):
			continue // projected again from V1
		case p.isLaneLocked(cl.Track), cl.End() <= start:
			out = append(out, cl)
		case cl.Start >= end:
			cl.Start -= end - start
			out = append(out, cl)
		case isTitle(cl):
			cl.Length -= min(end, cl.End()) - max(start, cl.Start)
			cl.Start = min(start, cl.Start)
			if cl.Length > 0 {
				out = append(out, cl)
			}
		default:
			if cl.Start < start {
				left := cl
				left.Length = start - cl.Start
				if cl.Reverse && !cl.Freeze {
					left.In += time.Duration(math.Round(float64(cl.End()-start) * cl.Rate()))
				}
				out = append(out, left)
			}
			if cl.End() > end {
				right := cl
				if ex, ok := cl.Extra.(*sequenceClip); ok && ex != nil {
					cp := cloneSequenceClip(*ex)
					if cl.Start < start {
						cp.ID = newSequenceClipID()
					}
					right.Extra = &cp
				}
				if !right.Freeze && !right.Reverse {
					right.In += time.Duration(math.Round(float64(end-cl.Start) * cl.Rate()))
				}
				right.Length = cl.End() - end
				right.Start = start
				out = append(out, right)
			}
		}
	}
	p.clips = out
}

func cutMarkers(n *flowNode, start, end time.Duration) {
	if len(n.Markers) == 0 {
		return
	}
	sMs, eMs := start.Milliseconds(), end.Milliseconds()
	var kept []sequenceMarker
	for _, m := range n.Markers {
		switch {
		case m.At <= sMs:
			kept = append(kept, m)
		case m.At >= eMs:
			m.At -= eMs - sMs
			kept = append(kept, m)
		}
	}
	n.Markers = kept
}

func (p *productionState) joinTarget(i int) int {
	left := p.clips[i]
	if left.Freeze || left.Reverse || left.SpeedCurve != "" {
		return -1
	}
	span := time.Duration(sourceSpanMs(left.Length.Milliseconds(), left.Speed, false)) * time.Millisecond
	for j, right := range p.clips {
		if right.Track == left.Track && right.Input == left.Input && right.Start == left.End() &&
			!right.Freeze && !right.Reverse && right.SpeedCurve == "" &&
			math.Abs(right.Rate()-left.Rate()) < 1e-4 &&
			(right.In-(left.In+span)).Abs() <= 2*time.Millisecond && right.Gain == left.Gain && right.Muted == left.Muted {
			return j
		}
	}
	return -1
}

func (p *productionState) join(i, next int) {
	p.noteEdit(locales.StudioJoin())
	p.clips[i].Length += p.clips[next].Length
	p.clips = slices.Delete(p.clips, next, next+1)
	if next < i {
		i--
	}
	p.edit.Select(i)
	p.commitSequence()
}

func (p *productionState) isLaneLocked(lane int) bool {
	if lane == laneCaption {
		return true
	}
	if n := p.node(p.sequence); n != nil {
		return trackLocked(n.Tracks, lane)
	}
	return false
}

// splitAtPlayhead splits the chosen clip when the playhead sits inside it,
// or every unlocked clip under the playhead when nothing applicable is chosen.
func (p *productionState) splitAtPlayhead() bool {
	if i, ok := p.edit.Chosen(); ok && i < len(p.clips) && !isCaption(p.clips[i]) && !p.isLaneLocked(p.clips[i].Track) {
		if p.playhead > p.clips[i].Start+50*time.Millisecond && p.playhead < p.clips[i].End()-50*time.Millisecond {
			return p.splitClipAt(i, p.playhead)
		}
	}
	did := false
	for i := len(p.clips) - 1; i >= 0; i-- {
		cl := p.clips[i]
		if isCaption(cl) || p.isLaneLocked(cl.Track) {
			continue
		}
		if p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond {
			if timeline.Split(&p.clips, i, p.playhead) {
				did = true
			}
		}
	}
	if did {
		p.noteEdit(locales.StudioSplitShort())
		p.splitTitles()
		p.syncClipExtras()
		p.commitSequence()
	}
	return did
}

func (p *productionState) canSplitAny() bool {
	for _, cl := range p.clips {
		if !isCaption(cl) && !p.isLaneLocked(cl.Track) &&
			p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond {
			return true
		}
	}
	return false
}

// duplicateClip inserts a copy of clip i right after it, shifting later clips
// on the same track forward so nothing overlaps.
func (p *productionState) duplicateClip(i int) bool {
	if i < 0 || i >= len(p.clips) || isCaption(p.clips[i]) || p.isLaneLocked(p.clips[i].Track) {
		return false
	}
	orig := p.clips[i]
	dup := orig
	dup.Start = orig.End()
	dup.Transition = ""
	if isTitle(orig) {
		k := titleIndex(orig)
		if k < 0 || k >= len(p.titles) {
			return false
		}
		p.titles = append(p.titles, p.titles[k])
		dup.Input = inputTitle - (len(p.titles) - 1)
	} else if ex, ok := orig.Extra.(*sequenceClip); ok && ex != nil {
		cp := cloneSequenceClip(*ex)
		cp.ID = newSequenceClipID()
		cp.Transition = ""
		dup.Extra = &cp
	}
	// Make room on the same track after orig.
	for j := range p.clips {
		if p.clips[j].Track == orig.Track && p.clips[j].Start >= orig.End() {
			p.clips[j].Start += dup.Length
		}
	}
	p.noteEdit(locales.StudioDuplicateClip())
	p.clips = append(p.clips, dup)
	p.edit.Select(len(p.clips) - 1)
	p.commitSequence()
	return true
}

// freezeAtPlayhead inserts a 3-second freeze frame of the top video clip at
// the playhead, splitting it if needed and shifting later clips on its lane.
func (p *productionState) freezeAtPlayhead() bool {
	target := -1
	vCount, _ := p.trackCounts()
	if i, ok := p.edit.Chosen(); ok && i < len(p.clips) {
		cl := p.clips[i]
		if cl.Input >= 0 && isVideoLane(cl.Track, vCount) && !p.isLaneLocked(cl.Track) &&
			p.playhead >= cl.Start && p.playhead <= cl.End() {
			target = i
		}
	}
	if target < 0 {
		for lane := laneMedia; lane < laneMedia+vCount; lane++ {
			if p.isLaneLocked(lane) {
				continue
			}
			for i, cl := range p.clips {
				if cl.Input >= 0 && cl.Track == lane && p.playhead >= cl.Start && p.playhead <= cl.End() {
					target = i
					break
				}
			}
			if target >= 0 {
				break
			}
		}
	}
	if target < 0 {
		return false
	}
	const hold = 3 * time.Second
	cl := p.clips[target]
	at := max(cl.Start, min(p.playhead, cl.End()))
	srcAt := clipSourceTime(cl, at)
	// Keep the requested frame, but snap the insertion to an edge if
	// the remainder would be too short to split.
	if at <= cl.Start+50*time.Millisecond {
		at = cl.Start
	} else if at >= cl.End()-50*time.Millisecond {
		at = cl.End()
	} else {
		if !timeline.Split(&p.clips, target, at) {
			return false
		}
		p.syncClipExtras()
	}
	// Shift clips on the same lane that start at or after the insertion point.
	for j := range p.clips {
		if p.clips[j].Track == cl.Track && p.clips[j].Start >= at {
			p.clips[j].Start += hold
		}
	}
	extra := cloneSequenceClip(*clipExtra(&cl))
	extra.ID = newSequenceClipID()
	extra.Freeze = true
	extra.Speed = 1
	extra.SpeedCurve = ""
	extra.Reverse = false
	extra.Transition = ""
	extra.Keyframes = nil
	frozen := timeline.Clip{
		Input:   cl.Input,
		Name:    cl.Name,
		Track:   cl.Track,
		Start:   at,
		In:      srcAt,
		Length:  hold,
		Source:  cl.Source,
		Gain:    1,
		Speed:   1,
		Freeze:  true,
		Fill:    cl.Fill,
		Opacity: cl.Opacity,
		Extra:   &extra,
	}
	p.noteEdit(locales.StudioFreeze())
	p.clips = append(p.clips, frozen)
	p.edit.Select(len(p.clips) - 1)
	p.commitSequence()
	return true
}

// rippleTrimEdge trims the start (Q) or end (W) of the chosen clip—or the top
// unlocked clip under the playhead—and closes the gap across all tracks.
func (p *productionState) rippleTrimEdge(toStart bool) bool {
	target := -1
	vCount, aCount := p.trackCounts()
	if i, ok := p.edit.Chosen(); ok && i < len(p.clips) && !isCaption(p.clips[i]) && !p.isLaneLocked(p.clips[i].Track) {
		cl := p.clips[i]
		if p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond {
			target = i
		}
	}
	if target < 0 {
		order := make([]int, 0, vCount+aCount)
		order = append(order, laneMedia+vCount-1) // V1 first
		for lane := laneMedia; lane < laneMedia+vCount-1; lane++ {
			order = append(order, lane)
		}
		for lane := laneMedia + vCount; lane < laneMedia+vCount+aCount; lane++ {
			order = append(order, lane)
		}
		for _, lane := range order {
			if p.isLaneLocked(lane) {
				continue
			}
			for i, cl := range p.clips {
				if cl.Input >= 0 && cl.Track == lane && p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond {
					target = i
					break
				}
			}
			if target >= 0 {
				break
			}
		}
	}
	if target < 0 {
		return false
	}
	cl := p.clips[target]
	if toStart {
		p.noteEdit(locales.StudioRippleIn())
		p.ripple(cl.Start, p.playhead)
	} else {
		p.noteEdit(locales.StudioRippleOut())
		p.ripple(p.playhead, cl.End())
	}
	return true
}

// setClipSpeed changes clip i's speed and rescales its timeline duration while
// preserving the source span and preventing overlaps on its track.
func (p *productionState) setClipSpeed(i int, speed float64) {
	if i < 0 || i >= len(p.clips) || p.clips[i].Input < 0 || p.clips[i].Freeze || p.isLaneLocked(p.clips[i].Track) {
		return
	}
	cl := &p.clips[i]
	next := effectiveSpeed(speed)
	cur := cl.Rate()
	if math.Abs(next-cur) < 1e-4 {
		return
	}
	srcSpan := float64(cl.Length) * cur
	// The drag handle minimum must not lengthen a short, sped-up shot
	// beyond the source's out point.
	newLen := max(time.Millisecond, time.Duration(math.Round(srcSpan/next)).Round(time.Millisecond))
	delta := newLen - cl.Length
	if delta > 0 {
		oldEnd := cl.End()
		for j := range p.clips {
			if j != i && p.clips[j].Track == cl.Track && p.clips[j].Start >= oldEnd {
				p.clips[j].Start += delta
			}
		}
	}
	cl.Speed = next
	cl.Length = newLen
	if cl.FadeIn > newLen {
		cl.FadeIn = newLen
	}
	if cl.FadeOut > newLen {
		cl.FadeOut = newLen
	}
	p.noteEdit(locales.StudioSpeed())
	p.commitSequence()
}

func (p *productionState) addMarker(at time.Duration) {
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	ms := max(int64(0), at.Milliseconds())
	p.pushNodeEdit(locales.StudioAddMarker())
	n.Markers = append(n.Markers, sequenceMarker{At: ms, Label: fmt.Sprintf("%s %d", locales.StudioMarker(), len(n.Markers)+1), Color: "amber"})
	p.edit.SelectMarker(len(n.Markers) - 1)
	p.invalidateSequence()
}

func (p *productionState) deleteMarker(idx int) {
	n := p.node(p.sequence)
	if n == nil || idx < 0 || idx >= len(n.Markers) {
		return
	}
	p.pushNodeEdit(locales.StudioRemove())
	n.Markers = slices.Delete(n.Markers, idx, idx+1)
	p.edit.SelectMarker(-1)
	p.invalidateSequence()
}

func (p *productionState) setRangeIn(at time.Duration) {
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	ms := max(int64(0), at.Milliseconds())
	p.pushNodeEdit(locales.StudioSetIn())
	n.RangeIn = ms
	if n.RangeOut > 0 && n.RangeOut < n.RangeIn {
		n.RangeOut = n.RangeIn
	}
	p.invalidateSequence()
}

func (p *productionState) setRangeOut(at time.Duration) {
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	ms := max(int64(0), at.Milliseconds())
	p.pushNodeEdit(locales.StudioSetOut())
	n.RangeOut = ms
	if n.RangeOut < n.RangeIn {
		n.RangeIn = n.RangeOut
	}
	p.invalidateSequence()
}

func (p *productionState) clearRange() {
	n := p.node(p.sequence)
	if n == nil || (n.RangeIn == 0 && n.RangeOut == 0) {
		return
	}
	p.pushNodeEdit(locales.StudioClearRange())
	n.RangeIn, n.RangeOut = 0, 0
	p.invalidateSequence()
}

func (p *productionState) rippleRange() {
	n := p.node(p.sequence)
	if n == nil || n.RangeOut <= n.RangeIn {
		return
	}
	start, end := time.Duration(n.RangeIn)*time.Millisecond, time.Duration(n.RangeOut)*time.Millisecond
	p.noteEdit(locales.StudioRippleRange())
	p.ripple(start, end)
	n.RangeIn, n.RangeOut = 0, 0
}

// jumpBoundary finds the nearest clip start/end, marker or range boundary in
// direction dir (-1 previous, +1 next).
func (p *productionState) jumpBoundary(pos time.Duration, dir int) time.Duration {
	pts := []time.Duration{0, p.end()}
	for _, cl := range p.clips {
		pts = append(pts, cl.Start, cl.End())
	}
	if n := p.node(p.sequence); n != nil {
		for _, m := range n.Markers {
			pts = append(pts, time.Duration(m.At)*time.Millisecond)
		}
		if n.RangeOut > n.RangeIn {
			pts = append(pts, time.Duration(n.RangeIn)*time.Millisecond, time.Duration(n.RangeOut)*time.Millisecond)
		}
	}
	slices.Sort(pts)
	const eps = 15 * time.Millisecond
	if dir < 0 {
		for i := len(pts) - 1; i >= 0; i-- {
			if pts[i] < pos-eps {
				return pts[i]
			}
		}
		return 0
	}
	for _, t := range pts {
		if t > pos+eps {
			return t
		}
	}
	return p.end()
}

func (p *productionState) toggleTrackHide(lane int) {
	n := p.node(p.sequence)
	total := p.laneCount()
	if n == nil || lane < 0 || lane >= total {
		return
	}
	p.pushNodeEdit(locales.StudioTrackStates())
	ensureTrackStatesN(&n.Tracks, total)
	n.Tracks[lane].Hidden = !n.Tracks[lane].Hidden
	p.invalidateSequence()
}

func (p *productionState) toggleTrackMute(lane int) {
	n := p.node(p.sequence)
	total := p.laneCount()
	if n == nil || lane < 0 || lane >= total {
		return
	}
	p.pushNodeEdit(locales.StudioTrackStates())
	ensureTrackStatesN(&n.Tracks, total)
	n.Tracks[lane].Muted = !n.Tracks[lane].Muted
	p.invalidateSequence()
}

func (p *productionState) toggleTrackSolo(lane int) {
	n := p.node(p.sequence)
	total := p.laneCount()
	if n == nil || lane < 0 || lane >= total {
		return
	}
	p.pushNodeEdit(locales.StudioTrackStates())
	ensureTrackStatesN(&n.Tracks, total)
	n.Tracks[lane].Solo = !n.Tracks[lane].Solo
	p.invalidateSequence()
}

func (p *productionState) toggleTrackLock(lane int) {
	n := p.node(p.sequence)
	total := p.laneCount()
	if n == nil || lane <= laneCaption || lane >= total {
		return
	}
	p.pushNodeEdit(locales.StudioTrackStates())
	ensureTrackStatesN(&n.Tracks, total)
	n.Tracks[lane].Locked = !n.Tracks[lane].Locked
	p.invalidateSequence()
}

func (p *productionState) toggleDissolve(i int) {
	vCount, _ := p.trackCounts()
	if i < 0 || i >= len(p.clips) || p.clips[i].Input < 0 || !isVideoLane(p.clips[i].Track, vCount) || p.isLaneLocked(p.clips[i].Track) {
		return
	}
	p.noteEdit(locales.StudioToggleDissolve())
	if p.clips[i].Transition == "dissolve" {
		p.clips[i].Transition = ""
	} else {
		p.clips[i].Transition = "dissolve"
		ex := clipExtra(&p.clips[i])
		if ex.TransDur <= 0 {
			ex.TransDur = 500
		}
	}
	p.commitSequence()
}

func (p *productionState) copyGrade(i int) {
	vCount, _ := p.trackCounts()
	if i < 0 || i >= len(p.clips) || !isVideoLane(p.clips[i].Track, vCount) {
		return
	}
	ex := clipExtra(&p.clips[i])
	p.copiedGrade = &gradeClipboard{
		look:         ex.Look,
		adjust:       cloneAdjust(ex.Adjust),
		effect:       ex.Effect,
		effectAmt:    ex.EffectAmt,
		lutPath:      ex.LUTPath,
		lutIntensity: ex.LUTIntensity,
	}
}

func (p *productionState) pasteGrade(i int) {
	vCount, _ := p.trackCounts()
	if p.copiedGrade == nil || i < 0 || i >= len(p.clips) || !isVideoLane(p.clips[i].Track, vCount) || p.isLaneLocked(p.clips[i].Track) {
		return
	}
	ex := clipExtra(&p.clips[i])
	ex.Look = p.copiedGrade.look
	ex.Adjust = cloneAdjust(p.copiedGrade.adjust)
	ex.Effect = p.copiedGrade.effect
	ex.EffectAmt = p.copiedGrade.effectAmt
	ex.LUTPath, ex.LUTIntensity = p.copiedGrade.lutPath, p.copiedGrade.lutIntensity
	p.noteEdit(locales.StudioPasteGrade())
	p.commitSequence()
}

func (p *productionState) pushNodeEdit(label string) {
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	p.undo = append(p.undo[max(0, len(p.undo)-99):], sequenceEdit{
		label:      label,
		clips:      cloneSequenceClips(n.Clips),
		titles:     slices.Clone(n.Titles),
		markers:    slices.Clone(n.Markers),
		rangeIn:    n.RangeIn,
		rangeOut:   n.RangeOut,
		look:       n.Look,
		adjust:     cloneAdjust(n.Adjust),
		tracks:     slices.Clone(n.Tracks),
		vTracks:    n.VideoTracks,
		aTracks:    n.AudioTracks,
		inputs:     slices.Clone(n.Inputs),
		mediaNodes: p.snapshotMediaNodes(),
	})
	p.redo = nil
}

// timelineCaptions are the workbench's output subtitles moved with the V1
// clips of the workbench's media: what the caption lane shows, the monitor
// draws and the export burns.
func (a *NativeApp) timelineCaptions() []subtitle.Cue {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || n.Captions == nil || a.snapshot == nil {
		return nil
	}
	source := a.captionSource(n)
	if source < 0 {
		return nil
	}
	return captionCues(a.captionDocument().Cues, n.Clips, source)
}

// timelineCaptionLayers are timelineCaptions with bilingual layer marks, for
// the ASS script only.
func (a *NativeApp) timelineCaptionLayers() []subtitle.Cue {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || n.Captions == nil || a.snapshot == nil {
		return nil
	}
	source := a.captionSource(n)
	if source < 0 {
		return nil
	}
	return captionCues(a.captionLayerDocument().Cues, n.Clips, source)
}

// captionSource is the input of the sequence that plays the workbench's
// media, whose clock the subtitles follow, or -1.
func (a *NativeApp) captionSource(n *flowNode) int {
	for i, id := range n.Inputs {
		if m := a.production.node(id); m != nil && m.Kind == "media" && (m.Path == a.mediaPath && a.mediaPath != "" || m.ID == "video" && m.Path == "") {
			return i
		}
	}
	return -1
}

// captionDocument is the subtitle content the workbench outputs: original,
// translation or both, as chosen in its subtitle style.
func (a *NativeApp) captionDocument() subtitle.Document {
	if doc, ok := captionOutput(*a.snapshot, a.settings.SubtitleOutput, false); ok {
		return doc
	}
	return a.activeDocument()
}

// captionOutput is the workbench's output subtitles; with layers, bilingual
// lines mark where each language layer starts.
func captionOutput(state project.Snapshot, options subtitle.OutputOptions, layers bool) (subtitle.Document, bool) {
	options.SkipMissing = true
	doc := state.OutputDocument(options)
	if layers && options.Normalized().Mode == "bilingual" {
		doc.Cues = slices.Clone(doc.Cues)
		for i := range doc.Cues {
			cue := &doc.Cues[i]
			if cue.ReadOnly || cue.MissingTranslation() {
				continue
			}
			source, translation := captionSecondaryMark, captionPrimaryMark
			if options.Normalized().Primary == "source" {
				source, translation = translation, source
			}
			cue.TranslationSource = source + subtitle.SourceText(*cue)
			cue.Text = translation + cue.Text
		}
	}
	selected, err := subtitle.SelectOutput(doc, options)
	return selected, err == nil
}

// Bilingual captions mark where each language layer starts, so the timeline
// script draws the primary layer in the workbench style and the other layer
// in its own style. Other outputs are unchanged.
const (
	captionPrimaryMark   = "\uE001"
	captionSecondaryMark = "\uE000"
)

func (a *NativeApp) captionLayerDocument() subtitle.Document {
	if doc, ok := captionOutput(*a.snapshot, a.settings.SubtitleOutput, true); ok {
		return doc
	}
	return a.captionDocument()
}

// captionSecondaryStyle is the bilingual second layer's style, or nil.
func (a *NativeApp) captionSecondaryStyle() *styles.Style {
	if a.settings.SubtitleOutput.Normalized().Mode != "bilingual" {
		return nil
	}
	style := a.secondaryStyle
	return &style
}

func (a *NativeApp) captionClips(cues []subtitle.Cue) []timeline.Clip {
	clips := make([]timeline.Clip, 0, len(cues))
	for _, c := range cues {
		clips = append(clips, timeline.Clip{Input: inputCaption, Track: laneCaption, Name: strings.Join(strings.Fields(c.Text), " "), Start: time.Duration(c.StartMs) * time.Millisecond, Length: time.Duration(c.EndMs-c.StartMs) * time.Millisecond})
	}
	return clips
}

// addTitle puts a title of the chosen preset at the playhead, three
// seconds long, and chooses it so its text can be typed at once.
func (a *NativeApp) addTitle(preset int) {
	p := &a.production
	if p.node(p.sequence) == nil || p.isLaneLocked(laneTitle) {
		return
	}
	start := p.playhead
	length := 3 * time.Second
	for _, cl := range p.clips {
		if isTitle(cl) && cl.Start < start+length && start < cl.End() {
			start = cl.End()
		}
	}
	p.titles = append(p.titles, sequenceTitle{Text: locales.StudioTitleSample(), Preset: titlePresets[preset].id})
	p.clips = append(p.clips, timeline.Clip{Input: inputTitle - (len(p.titles) - 1), Track: laneTitle, Name: locales.StudioTitleSample(), Start: start, Length: length})
	p.edit.Select(len(p.clips) - 1)
	p.commitSequence()
}

// splitTitles gives each half of a split title its own text entry.
func (p *productionState) splitTitles() {
	seen := map[int]bool{}
	for i := range p.clips {
		cl := &p.clips[i]
		if !isTitle(*cl) {
			continue
		}
		if k := titleIndex(*cl); seen[k] && k < len(p.titles) {
			p.titles = append(p.titles, p.titles[k])
			cl.Input = inputTitle - (len(p.titles) - 1)
		}
		seen[titleIndex(*cl)] = true
	}
}

// removeSilence keeps only where the timeline's source speaks, as one
// undo step. Works on both untouched single-clip timelines and already-edited
// multi-clip timelines using cached local silence detection.
func (a *NativeApp) removeSilence() {
	p := &a.production
	if m := p.cutSource(); m != nil {
		ff, path, length := a.ffmpeg, m.path, time.Duration(m.length)*time.Millisecond
		a.runEdit(locales.StudioRemoveSilence(), func(ctx context.Context) (func(), error) {
			spans, err := speechRanges(ctx, ff, path, length)
			if err != nil {
				return nil, err
			}
			return func() {
				if cut := p.cutTo(spans); len(cut) > 0 {
					p.applyCut(cut)
				}
			}, nil
		})
		return
	}
	n := p.node(p.sequence)
	if n == nil || len(n.Clips) == 0 {
		return
	}
	clips := cloneSequenceClips(n.Clips)
	inputPaths := make([]string, len(n.Inputs))
	for idx := range n.Inputs {
		if src := p.source(idx); src != nil {
			inputPaths[idx] = src.path
		}
	}
	ff, probe := a.ffmpeg, a.probe
	cacheDir := filepath.Join(a.dataRoot, "cache", "analysis")
	opts := p.silenceOpts.Normalized()
	a.runEdit(locales.StudioRemoveSilence(), func(ctx context.Context) (func(), error) {
		ranges, err := computeTimelineSilenceRanges(ctx, ff, probe, cacheDir, clips, inputPaths, opts)
		if err != nil {
			return nil, err
		}
		return func() {
			if len(ranges) > 0 {
				p.noteEdit(locales.StudioRemoveSilence())
				p.rippleRanges(ranges)
			}
		}, nil
	})
}

func (p *productionState) hasEditableMediaClips() bool {
	for _, c := range p.clips {
		if c.Input >= 0 && !c.Disabled && !p.isLaneLocked(c.Track) && p.source(c.Input) != nil {
			return true
		}
	}
	return false
}

// cutSource is the source of a timeline that holds one continuous
// original pair (and titles), the only shape a rough cut rewrites.
func (p *productionState) cutSource() *studioAsset {
	if !p.cutShape() {
		return nil
	}
	for _, c := range p.clips {
		if c.Input >= 0 {
			return p.source(c.Input)
		}
	}
	return nil
}

func (p *productionState) cutShape() bool {
	var media []timeline.Clip
	for _, c := range p.clips {
		if c.Input >= 0 {
			media = append(media, c)
		}
	}
	if len(media) == 0 || len(media) > 2 {
		return false
	}
	videoCount, audioCount := p.trackCounts()
	first := media[0]
	for index, clip := range media {
		if clip.Input != first.Input || clip.Start != 0 || clip.In != 0 || clip.Length != first.Length ||
			laneToTrackID(clip.Track, videoCount, audioCount) != 1+index || p.isLaneLocked(clip.Track) {
			return false
		}
	}
	return true
}

// cutTo lays the kept source ranges end to end on the original pair's
// tracks. Titles keep their place.
func (p *productionState) cutTo(spans []flowSpan) []timeline.Clip {
	if !p.cutShape() || len(spans) == 0 {
		return nil
	}
	var pair, rest []timeline.Clip
	for _, c := range p.clips {
		if c.Input >= 0 {
			pair = append(pair, c)
		} else {
			rest = append(rest, c)
		}
	}
	var cut []timeline.Clip
	var offset time.Duration
	for _, span := range spans {
		if span.Start < 0 || span.End > pair[0].Length.Milliseconds() || span.End <= span.Start {
			return nil
		}
		d := time.Duration(span.End-span.Start) * time.Millisecond
		for _, c := range pair {
			c.Start, c.In, c.Length = offset, time.Duration(span.Start)*time.Millisecond, d
			cut = append(cut, c)
		}
		offset += d
	}
	if len(cut) > 4096 {
		return nil
	}
	return append(cut, rest...)
}

func (p *productionState) applyCut(cut []timeline.Clip) {
	p.clips = cut
	p.edit.Select(-1)
	p.playhead = 0
	p.commitSequence()
	p.edit.Fit(p.edit.Viewport, p.end())
}

// addMusic imports an audio file and places it on A2 from the playhead.
func (a *NativeApp) addMusic() {
	probe := a.probe
	a.runEdit(locales.StudioMusic(), func(ctx context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.StudioMusic(), Filters: []mygo.FileFilter{{Name: locales.StudioAudio(), Extensions: []string{"mp3", "wav", "m4a", "aac", "flac", "ogg", "opus"}}}})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		info, err := media.Probe(ctx, probe, paths[0])
		if err != nil {
			return nil, err
		}
		return func() {
			id := a.studioAsset(paths[0], info)
			a.production.place(id, 2, a.production.playhead)
		}, nil
	})
}

// studioAsset finds or adds the media node of a file and records it.
func (a *NativeApp) studioAsset(path string, info media.Info) string {
	p := &a.production
	for _, n := range p.graph.Nodes {
		if n.Kind == "media" && n.Path == path {
			p.recordAsset(n.ID, path, info)
			return n.ID
		}
	}
	selected, targets := p.selected, p.graph.Targets
	p.add("media")
	id := p.selected
	p.node(id).Path = path
	p.selectNode(selected)
	p.graph.Targets = targets
	p.recordAsset(id, path, info)
	return id
}

// autoCaptions shows the workbench's subtitles on the timeline, or makes
// them first when the media has none yet.
func (a *NativeApp) autoCaptions() {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	if n.Captions == nil {
		n.Captions = &sequenceCaptions{}
	}
	if a.snapshot == nil || len(a.snapshot.Document.Cues) == 0 {
		a.recognize()
		return
	}
	// The subtitles exist: show where they are and how they are used.
	p.libraryTab = 3
}

// overlayFrame renders the titles and captions over the monitor's frame
// at t, with the same script the export burns.
func (a *NativeApp) overlayFrame(w, h int, t time.Duration) *ui.Bitmap {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || a.ffmpeg == "" {
		return nil
	}
	var captions []subtitle.Cue
	if !trackHidden(n.Tracks, laneCaption) {
		captions = a.timelineCaptionLayers()
	}
	var titles []sequenceTitle
	if !trackHidden(n.Tracks, laneTitle) {
		titles = n.Titles
	}
	if len(titles) == 0 && len(captions) == 0 {
		p.closeOverlay()
		a.clearError("timeline-preview")
		return nil
	}
	style := a.currentStyle
	script := timelineASS(titles, captions, style, a.captionSecondaryStyle(), w, h)
	if script != p.overlayScript {
		p.closeOverlay()
		r, err := subtitlerender.Open(context.Background(), filepath.Dir(a.ffmpeg), styles.Document{ASS: script, Style: style})
		if err != nil {
			a.showError("timeline-preview", err.Error())
			return nil
		}
		p.overlay, p.overlayScript, p.overlayAt = r, script, -1
	}
	ms := t.Milliseconds()
	if ms != p.overlayAt || p.overlayBitmap == nil {
		img, changed, err := p.overlay.Render(ms, w, h)
		if err != nil {
			a.showError("timeline-preview", err.Error())
			return nil
		}
		a.clearError("timeline-preview")
		if changed || p.overlayBitmap == nil {
			p.overlayBitmap = ui.NewBitmap(img)
		}
		p.overlayAt = ms
	}
	return p.overlayBitmap
}

func (p *productionState) closeOverlay() {
	if p.overlay != nil {
		go p.overlay.Close()
	}
	p.overlay, p.overlayScript, p.overlayBitmap = nil, "", nil
}

// sequenceMeta is the timeline's format in one line, as an editor's
// title bar shows it: 16:9 · 1920×1080 · 30 fps · 1:02.
func (a *NativeApp) sequenceMeta() string {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil {
		return ""
	}
	w, h := 0, 0
	if m := p.program; m != nil {
		w, h = m.sourceW, m.sourceH
	}
	w, h = sequenceFrame(n.Aspect, w, h)
	parts := []string{}
	if n.Aspect != "" {
		parts = append(parts, n.Aspect)
	}
	if w > 0 && h > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d", w, h))
	}
	parts = append(parts, fmt.Sprintf("%d fps", sequenceFPS(n.FPS)), stamp(p.activeSequenceDuration().Seconds()))
	return strings.Join(parts, " · ")
}

// inspectorChoice is a labelled segmented choice on one inspector row.
func inspectorChoice(label string, value *int, options []string, disabled bool, changed func()) {
	ui.Column().Style(s.Gap(em(6))).Children(func() {
		muted(label).Style(s.FontSize(em(captionSize)))
		segmentedFill(value, options...).Label(label).Disabled(disabled).OnChange(viewAction(func() {
			changed()
		}))
	})
}

func titlePresetName(id string) string {
	names := strings.Split(locales.StudioTitlePresets(), "|")
	return names[max(0, titlePresetIndex(id))]
}

func lookName(id string) string {
	names := strings.Split(locales.StudioLooks(), "|")
	return names[max(0, lookIndex(id))]
}

// editLibrary is the edit page's left panel, by what it adds: media,
// audio, titles, subtitles and the colour style, as an editor's library.
func (a *NativeApp) editLibrary(look studio, panelW float32) {
	p := &a.production
	tabs := strings.Split(locales.StudioLibraryTabs(), "|")
	panelTabs(&p.libraryTab, tabs...).Label(locales.StudioLibrary())
	switch p.libraryTab {
	case 0, 1:
		a.mediaBin(look, p.libraryTab == 1, panelW)
	case 2:
		a.titleLibrary(look, panelW)
	case 3:
		a.captionLibrary(look)
	default:
		a.lookLibrary(look, panelW)
	}
}

// libraryGrid lays cards across the actual panel width in the same frame.
func libraryGrid(panelW float32, body func()) {
	columns := []s.Track{s.Fr(1)}
	if panelW >= em(260) {
		columns = append(columns, s.Fr(1))
	}
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Box().Style(s.Columns(s.Tracks(columns...))).Style(s.Gap(em(10)), s.Padding(em(12), em(12)+scrollbarLane(), em(12), em(12))).Children(body)
	})
}

// libraryCard is a picked card: a 16:9 face and its name below. The ring
// of a chosen card is inset from its neighbours by the grid's gap.
func libraryCard(look studio, name string, chosen bool, face func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	card := ui.Column().Style(s.Gap(em(6)), s.Padding(em(4)), s.Radius(em(8)), s.MinWidth(0), s.Align(s.Center), s.Cursor(s.CursorPointer)).Role(ui.RoleButton).Label(name).Focusable()
	switch {
	case chosen:
		ring := s.Hex("#FFFFFF")
		if !t.Dark {
			ring = s.Palette.Accent
		}
		card.Style(s.Background(look.rowSelected)).Style(s.BorderWidth(2), s.BorderColor(ring))
	default:
		card.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
		card.Style(s.BorderWidth(2), s.BorderColor(s.Transparent))
	}
	card.Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.AspectRatio(16.0/9), s.Radius(em(6)), s.Overflow(s.Clip), s.Background(s.RGB(0, 0, 0)), s.Align(s.Center), s.Justify(s.Center)).Children(face)
		elidedText(name).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(em(captionSize)), s.MinWidth(0))
	})
	return card
}

func (a *NativeApp) titleLibrary(look studio, panelW float32) {
	p := &a.production
	ui.Box().Style(s.Padding(em(12), em(12), em(4), em(12)), s.NoShrink(true)).Children(func() {
		segmentedFill(&p.stickers.view, locales.StudioTitlesView(), locales.StudioStickers()).Label(locales.StudioLibrary())
	})
	if p.stickers.view == 1 {
		a.stickerLibrary(look, panelW)
		return
	}
	libraryGrid(panelW, func() {
		for i, preset := range titlePresets {
			card := libraryCard(look, titlePresetName(preset.id), false, func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(em(8))).Children(func() {
					align := []s.Alignment{s.Start, s.Center, s.End}[(preset.alignment-1)%3]
					vertical := []s.Alignment{s.End, s.Center, s.Start}[(preset.alignment-1)/3]
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(align), s.Justify(vertical)).Children(func() {
						sample := ui.Text(locales.StudioTitleSample()).Style(s.FontSize(em(6+float32(preset.size)/3)), s.TextColor(s.Hex(preset.color)), s.SingleLine(true))
						if preset.bold {
							sample.Style(s.FontWeight(700))
						}
						if preset.box {
							sample.Style(s.Background(s.RGB(0, 0, 0).Alpha(0.62))).Style(s.Padding(em(2), em(6))).Style(s.Radius(em(3)))
						}
					})
				})
			}).Tooltip(locales.StudioAddTitle()).Disabled(p.isLaneLocked(laneTitle))
			card.OnClick(viewAction(func() {
				if !(!p.isLaneLocked(laneTitle)) {
					return
				}
				a.addTitle(i)
			}))
		}
	})
}

// captionLibrary is where the workbench's subtitles meet the timeline:
// whether they show and burn in, which content, and making them.
func (a *NativeApp) captionLibrary(look studio) {
	p := &a.production
	n := p.node(p.sequence)

	ui.Box().Style(s.Padding(em(12), em(14), 0, em(14)), s.NoShrink(true)).Children(func() {
		segmentedFill(&p.textCut.view, locales.StudioCaptionSettings(), locales.StudioTextCut()).Label(locales.StudioCaptionLines())
	})
	if p.textCut.view == 1 {
		a.textCutView(look)
		return
	}
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(em(14), em(14)+scrollbarLane(), em(14), em(14)), s.Gap(em(20))).Children(func() {
			if n == nil {
				return
			}
			count := 0
			if a.snapshot != nil {
				count = len(a.snapshot.Document.Cues)
			}
			ui.Column().Style(s.Gap(em(10))).Children(func() {
				ui.Row().Style(s.Gap(em(10)), s.Align(s.Center)).Children(func() {
					icon("subtitles").Style(s.TextColor(s.Palette.TextMuted))
					ui.Text(locales.StudioWorkbenchSubtitles()).Style(s.FontWeight(600), s.Grow(1), s.MinWidth(0))
					if count > 0 {
						metaPill(locales.StudioLinesCount(count), pillNeutral)
					}
				})
				if count == 0 {
					muted(locales.StudioNoSubtitles()).Style(s.FontSize(em(captionSize)), s.Wrap(true))
				}
				show := n.Captions != nil
				inlineSwitch(&show, locales.StudioShowCaptions()).OnChange(viewAction(func() {
					n.Captions = nil
					if show {
						n.Captions = &sequenceCaptions{}
					}
					p.invalidateSequence()
				}))
			})
			if count > 0 && n.Captions != nil {
				a.outputFields(false)[0]()
			}
			ui.Column().Style(s.Gap(em(8))).Children(func() {
				label, glyph := locales.StudioAutoCaptions(), "subtitles"
				if count > 0 {
					label = locales.StudioEditSubtitles()
				}
				autoDisabled := count == 0 && (a.workbenchBusy() || a.mediaPath == "")
				iconButton(label, glyph).Style(s.Width(s.Fill)).Disabled(autoDisabled).OnClick(viewAction(func() {
					if count > 0 {
						a.studioPage = 0
						return
					}
					a.autoCaptions()
				}))
			})
		})
	})
}

// lookLibrary shows each colour style on a frame of the timeline's main
// source, followed by global colour adjustment sliders.
func (a *NativeApp) lookLibrary(look studio, panelW float32) {
	p := &a.production
	n := p.node(p.sequence)
	var frame image.Image
	var frameKey string
	if m := p.cutPreview(); m != nil && len(m.images) > 0 {
		frame, frameKey = m.images[len(m.images)/3], m.path
	}
	columns := []s.Track{s.Fr(1)}
	if panelW >= em(260) {
		columns = append(columns, s.Fr(1))
	}
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(em(12), em(12)+scrollbarLane(), em(16), em(12)), s.Gap(em(18))).Children(func() {
			ui.Box().Style(s.Columns(s.Tracks(columns...))).Style(s.Gap(em(10))).Children(func() {
				for _, l := range looks {
					chosen := n != nil && n.Look == l.id
					card := libraryCard(look, lookName(l.id), chosen, func() {
						if frame == nil {
							ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { icon("palette").Style(s.TextColor(s.RGB(160, 164, 176))) })
							return
						}
						ui.Image(p.lookThumb(frameKey, frame, l.id)).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
					})
					card.OnClick(viewAction(func() {
						if !(n != nil) {
							return
						}
						p.pushNodeEdit(locales.StudioClipLook())
						n.Look = l.id
						p.invalidateSequence()
					}))
				}
			})
			if n != nil {
				var adj sequenceAdjust
				if n.Adjust != nil {
					adj = *n.Adjust
				}
				ui.Column().Style(s.Gap(em(10)), s.Padding(em(8), 0, 0, 0), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(em(8))).Children(func() {
						ui.Text(locales.StudioAdjustments()).Style(s.FontWeight(600), s.Grow(1), s.MinWidth(0))
						quietIconButton(locales.StudioReset(), "rotate-cw").Disabled(adjustIsZero(adj)).OnClick(viewAction(func() {
							p.pushNodeEdit(locales.StudioReset())
							n.Adjust = nil
							p.invalidateSequence()
						}))
					})
					applyAdj := func(next sequenceAdjust) {
						if adjustIsZero(next) {
							n.Adjust = nil
						} else {
							cp := next
							n.Adjust = &cp
						}
						p.invalidateSequence()
					}
					adjustSliderRow(locales.StudioBrightness(), &adj.Brightness, -1, 1, false, func() { applyAdj(adj) })
					adjustSliderRow(locales.StudioContrast(), &adj.Contrast, -1, 1, false, func() { applyAdj(adj) })
					adjustSliderRow(locales.StudioSaturation(), &adj.Saturation, -1, 1, false, func() { applyAdj(adj) })
					adjustSliderRow(locales.StudioWarmth(), &adj.Warmth, -1, 1, false, func() { applyAdj(adj) })
					adjustSliderRow(locales.StudioVignette(), &adj.Vignette, 0, 1, false, func() { applyAdj(adj) })
				})
			}
		})
	})
}

// cutPreview is the asset of the first V1 clip, for the style cards.
func (p *productionState) cutPreview() *studioAsset {
	vCount, _ := p.trackCounts()
	v1Lane := laneMedia + vCount - 1
	for _, cl := range p.clips {
		if cl.Input >= 0 && cl.Track == v1Lane {
			return p.source(cl.Input)
		}
	}
	for _, m := range p.assets {
		if len(m.images) > 0 {
			return m
		}
	}
	return nil
}

// lookThumb recolours a contact frame once per source and look.
func (p *productionState) lookThumb(key string, frame image.Image, id string) *ui.Bitmap {
	if p.lookThumbs == nil || p.lookThumbKey != key {
		p.lookThumbs, p.lookThumbKey = map[string]*ui.Bitmap{}, key
	}
	if b := p.lookThumbs[id]; b != nil {
		return b
	}
	b := ui.NewBitmap(lookedImage(frame, id))
	p.lookThumbs[id] = b
	return b
}

// projectName is what the open project is called: its name, else its
// media's file name.
func (a *NativeApp) projectName() string {
	if a.snapshot != nil && a.snapshot.Manifest.Name != "" {
		return a.snapshot.Manifest.Name
	}
	if a.mediaPath != "" {
		return strings.TrimSuffix(filepath.Base(a.mediaPath), filepath.Ext(a.mediaPath))
	}
	return locales.StudioUntitled()
}
func (p *productionState) trackCounts() (vCount, aCount int) {
	return sequenceTrackCounts(p.node(p.sequence))
}

func (p *productionState) laneCount() int {
	vCount, aCount := p.trackCounts()
	return laneMedia + vCount + aCount
}

func (p *productionState) addVideoTrack() bool {
	n := p.node(p.sequence)
	if n == nil {
		return false
	}
	vCount, aCount := sequenceTrackCounts(n)
	if vCount >= maxVideoTracks {
		return false
	}
	p.pushNodeEdit(locales.StudioAddVideoTrack())
	ensureTrackStatesN(&n.Tracks, laneMedia+vCount+aCount)
	n.Tracks = slices.Insert(n.Tracks, laneMedia, sequenceTrackState{})
	n.VideoTracks = vCount + 1
	n.AudioTracks = aCount
	for i := range p.clips {
		if p.clips[i].Track >= laneMedia {
			p.clips[i].Track++
		}
	}
	p.invalidateSequence()
	return true
}

func (p *productionState) addAudioTrack() bool {
	n := p.node(p.sequence)
	if n == nil {
		return false
	}
	vCount, aCount := sequenceTrackCounts(n)
	if aCount >= maxAudioTracks {
		return false
	}
	p.pushNodeEdit(locales.StudioAddAudioTrack())
	ensureTrackStatesN(&n.Tracks, laneMedia+vCount+aCount)
	n.Tracks = append(n.Tracks, sequenceTrackState{})
	n.VideoTracks = vCount
	n.AudioTracks = aCount + 1
	p.invalidateSequence()
	return true
}

// canRemoveTrack reports whether lane is a dynamically added video (V3+) or
// audio (A3+) track that can be deleted safely.
func (p *productionState) canRemoveTrack(lane int) bool {
	vCount, aCount := p.trackCounts()
	tid := laneToTrackID(lane, vCount, aCount)
	if tid < 0 {
		return false
	}
	return !p.isLaneLocked(lane) && (videoTrackOrder(tid) >= 3 || audioTrackOrder(tid) >= 3)
}

func (p *productionState) removeTrack(lane int) bool {
	n := p.node(p.sequence)
	if n == nil || !p.canRemoveTrack(lane) {
		return false
	}
	vCount, aCount := sequenceTrackCounts(n)
	tid := laneToTrackID(lane, vCount, aCount)
	isV := isVideoTrackID(tid)
	order := videoTrackOrder(tid)
	if !isV {
		order = audioTrackOrder(tid)
	}
	p.pushNodeEdit(locales.StudioRemoveTrack())
	// Remove clips on the deleted lane and compact higher track IDs down by 1.
	var nextClips []sequenceClip
	for _, cl := range n.Clips {
		if cl.Track == tid {
			continue
		}
		if isV && videoTrackOrder(cl.Track) > order {
			cl.Track = videoTrackID(videoTrackOrder(cl.Track) - 1)
		} else if !isV && audioTrackOrder(cl.Track) > order {
			cl.Track = audioTrackID(audioTrackOrder(cl.Track) - 1)
		}
		nextClips = append(nextClips, cl)
	}
	n.Clips = nextClips
	ensureTrackStatesN(&n.Tracks, laneMedia+vCount+aCount)
	if lane >= 0 && lane < len(n.Tracks) {
		n.Tracks = slices.Delete(n.Tracks, lane, lane+1)
	}
	if isV {
		n.VideoTracks = max(2, vCount-1)
	} else {
		n.AudioTracks = max(2, aCount-1)
	}
	p.invalidateSequence()
	p.restoreTimeline(n)
	return true
}

func (p *productionState) matchingClip(i int) int {
	if i < 0 || i >= len(p.clips) {
		return -1
	}
	cl := p.clips[i]
	if cl.Input < 0 || cl.Freeze {
		return -1
	}
	vCount, _ := p.trackCounts()
	wantAudio := isVideoLane(cl.Track, vCount)
	mainVideo, mainAudio := laneMedia+vCount-1, laneMedia+vCount
	best, bestScore := -1, 0
	for j, other := range p.clips {
		if j == i || other.Input != cl.Input || other.Freeze || other.In != cl.In || (other.Length-cl.Length).Abs() > 2*time.Millisecond {
			continue
		}
		if wantAudio != isAudioLane(other.Track, vCount) {
			continue
		}
		score := 0
		if (other.Start - cl.Start).Abs() <= 2*time.Millisecond {
			score += 2
		}
		if min(cl.Track, other.Track) == mainVideo && max(cl.Track, other.Track) == mainAudio {
			score++
		}
		if score > bestScore {
			best, bestScore = j, score
		} else if score == bestScore {
			best = -1
		}
	}
	return best
}

func (p *productionState) pairedClip(index int) int {
	peer := p.matchingClip(index)
	if peer < 0 || p.matchingClip(peer) != index {
		return -1
	}
	return peer
}

func (p *productionState) linkedPartner(index int) int {
	if p.unlinkMode {
		return -1
	}
	peer := p.pairedClip(index)
	if peer < 0 || clipExtra(&p.clips[index]).Detached || clipExtra(&p.clips[peer]).Detached {
		return -1
	}
	return peer
}

// splitClipAt splits clip i (and its linked partner when linkage is on) at at.
func (p *productionState) splitClipAt(i int, at time.Duration) bool {
	if i < 0 || i >= len(p.clips) || isCaption(p.clips[i]) || p.isLaneLocked(p.clips[i].Track) {
		return false
	}
	cl := p.clips[i]
	if at <= cl.Start+50*time.Millisecond || at >= cl.End()-50*time.Millisecond {
		return false
	}
	partner := p.linkedPartner(i)
	if partner >= 0 && !p.isLaneLocked(p.clips[partner].Track) {
		peer := p.clips[partner]
		peerAt := peer.Start + (at - cl.Start)
		if peerAt <= peer.Start+50*time.Millisecond || peerAt >= peer.End()-50*time.Millisecond {
			return false
		}
		if partner > i {
			timeline.Split(&p.clips, partner, peerAt)
			timeline.Split(&p.clips, i, at)
		} else {
			timeline.Split(&p.clips, i, at)
			timeline.Split(&p.clips, partner, peerAt)
			i++
		}
	} else if !timeline.Split(&p.clips, i, at) {
		return false
	}
	p.noteEdit(locales.StudioSplitShort())
	p.edit.Select(i)
	p.splitTitles()
	p.syncClipExtras()
	p.commitSequence()
	return true
}

// deleteSelected removes all selected unlocked clips (plus linked partners when
// linkage is on). If forceRipple or rippleMode is active, closes the deleted span.
func (p *productionState) deleteSelected(forceRipple bool) bool {
	indices := p.edit.SelectedIndices(len(p.clips))
	if len(indices) == 0 {
		return false
	}
	del := map[int]bool{}
	var ranges [][2]time.Duration
	for _, idx := range indices {
		if idx < 0 || idx >= len(p.clips) || isCaption(p.clips[idx]) || p.isLaneLocked(p.clips[idx].Track) {
			continue
		}
		del[idx] = true
		if partner := p.linkedPartner(idx); partner >= 0 && !p.isLaneLocked(p.clips[partner].Track) {
			del[partner] = true
		}
		cl := p.clips[idx]
		ranges = append(ranges, [2]time.Duration{cl.Start, cl.End()})
	}
	if len(del) == 0 {
		return false
	}
	if forceRipple || p.rippleMode {
		p.noteEdit(locales.StudioRippleDelete())
		p.rippleRanges(ranges)
		return true
	}
	p.noteEdit(locales.StudioRemove())
	var kept []timeline.Clip
	for i, cl := range p.clips {
		if !del[i] {
			kept = append(kept, cl)
		}
	}
	p.clips = kept
	p.edit.Select(-1)
	p.commitSequence()
	return true
}

func (p *productionState) copySelectedClips() bool {
	indices := p.edit.SelectedIndices(len(p.clips))
	n := p.node(p.sequence)
	if len(indices) == 0 || n == nil {
		return false
	}
	var copied []timeline.Clip
	seen := map[int]bool{}
	for _, idx := range indices {
		if idx < 0 || idx >= len(p.clips) || isCaption(p.clips[idx]) || seen[idx] {
			continue
		}
		addOne := func(k int) {
			if seen[k] {
				return
			}
			seen[k] = true
			cl := p.clips[k]
			if isTitle(cl) {
				if titleIndex(cl) >= len(p.titles) {
					return
				}
				cl.Extra = p.titles[titleIndex(cl)]
			} else if ex, ok := cl.Extra.(*sequenceClip); ok && ex != nil {
				cp := cloneSequenceClip(*ex)
				cl.Extra = &cp
			}
			copied = append(copied, cl)
		}
		addOne(idx)
		if partner := p.linkedPartner(idx); partner >= 0 {
			addOne(partner)
		}
	}
	if len(copied) == 0 {
		return false
	}
	p.copiedClips = copied
	p.copiedInputs = slices.Clone(n.Inputs)
	p.copiedVideoTracks, p.copiedAudioTracks = p.trackCounts()
	return true
}

func (p *productionState) pasteClipsAtPlayhead() bool {
	if len(p.copiedClips) == 0 || p.node(p.sequence) == nil {
		return false
	}
	minStart := p.copiedClips[0].Start
	for _, cl := range p.copiedClips[1:] {
		minStart = min(minStart, cl.Start)
	}
	// Keep the whole selection together. A collision on one lane moves
	// the group to the end, and a locked destination blocks the paste.
	vCount, aCount := p.trackCounts()
	inputs := p.node(p.sequence).Inputs
	paste := slices.Clone(p.copiedClips)
	at, tail, busy := max(0, p.playhead), time.Duration(0), false
	for i := range paste {
		dup := &paste[i]
		if !isTitle(*dup) {
			track := laneToTrackID(dup.Track, p.copiedVideoTracks, p.copiedAudioTracks)
			dup.Track = trackIDToLane(track, vCount, aCount)
			if dup.Track < laneMedia {
				return false
			}
			if dup.Input >= 0 {
				if dup.Input >= len(p.copiedInputs) {
					return false
				}
				dup.Input = slices.Index(inputs, p.copiedInputs[dup.Input])
				if dup.Input < 0 {
					return false
				}
			} else if clipExtra(dup).hasCompound() && !slices.Equal(p.copiedInputs, inputs[:min(len(inputs), len(p.copiedInputs))]) {
				return false
			}
		}
		if p.isLaneLocked(dup.Track) {
			return false
		}
		dup.Start -= minStart
		for _, existing := range p.clips {
			if existing.Track == dup.Track {
				tail = max(tail, existing.End())
				busy = busy || existing.Start < at+dup.End() && at+dup.Start < existing.End()
			}
		}
	}
	if busy {
		at = tail
	}
	firstNew := len(p.clips)
	for _, dup := range paste {
		dup.Start += at
		dup.Transition = ""
		if isTitle(dup) {
			p.titles = append(p.titles, dup.Extra.(sequenceTitle))
			dup.Extra = nil
			dup.Input = inputTitle - (len(p.titles) - 1)
		} else if ex, ok := dup.Extra.(*sequenceClip); ok && ex != nil {
			cp := cloneSequenceClip(*ex)
			cp.ID = newSequenceClipID()
			cp.Transition = ""
			dup.Extra = &cp
		}
		p.clips = append(p.clips, dup)
	}
	p.noteEdit(locales.StudioPasteClip())
	p.edit.Select(firstNew)
	p.commitSequence()
	return true
}

func (p *productionState) toggleClipDisabled(i int) bool {
	if i < 0 || i >= len(p.clips) || isCaption(p.clips[i]) || isTitle(p.clips[i]) || p.isLaneLocked(p.clips[i].Track) {
		return false
	}
	cl := &p.clips[i]
	cl.Disabled = !cl.Disabled
	clipExtra(cl).Disabled = cl.Disabled
	if cl.Disabled {
		p.noteEdit(locales.StudioDisableClip())
	} else {
		p.noteEdit(locales.StudioEnableClip())
	}
	p.commitSequence()
	return true
}

func (p *productionState) canDetachAudio(i int) bool {
	if i < 0 || i >= len(p.clips) || p.clips[i].Input < 0 || p.isLaneLocked(p.clips[i].Track) {
		return false
	}
	vCount, _ := p.trackCounts()
	cl := p.clips[i]
	if !isVideoLane(cl.Track, vCount) || cl.Freeze {
		return false
	}
	m := p.source(cl.Input)
	if m == nil || !m.audio {
		return false
	}
	partner := p.pairedClip(i)
	return partner < 0 || (!p.isLaneLocked(p.clips[partner].Track) && !clipExtra(&p.clips[partner]).Detached)
}

func (p *productionState) detachAudio(i int) bool {
	if !p.canDetachAudio(i) {
		return false
	}
	if partner := p.pairedClip(i); partner >= 0 {
		clipExtra(&p.clips[partner]).Detached = true
		p.noteEdit(locales.StudioDetachAudio())
		p.edit.Select(partner)
		p.commitSequence()
		return true
	}
	vCount, aCount := p.trackCounts()
	cl := p.clips[i]
	// Find an audio lane free at [cl.Start, cl.End()).
	destLane := -1
	for k := range aCount {
		lane := laneMedia + vCount + k
		if p.isLaneLocked(lane) {
			continue
		}
		free := true
		for _, o := range p.clips {
			if o.Track == lane && o.Start < cl.End() && cl.Start < o.End() {
				free = false
				break
			}
		}
		if free {
			destLane = lane
			break
		}
	}
	if destLane < 0 {
		if !p.addAudioTrack() {
			return false
		}
		vCount, aCount = p.trackCounts()
		destLane = laneMedia + vCount + aCount - 1
	}
	extra := sequenceClip{Speed: cl.Speed, Reverse: cl.Reverse, Detached: true}
	audioClip := timeline.Clip{
		Input:   cl.Input,
		Name:    cl.Name,
		Track:   destLane,
		Start:   cl.Start,
		In:      cl.In,
		Length:  cl.Length,
		Source:  cl.Source,
		Gain:    1,
		Speed:   cl.Speed,
		Reverse: cl.Reverse,
		Opacity: 1,
		Extra:   &extra,
	}
	p.noteEdit(locales.StudioDetachAudio())
	p.clips = append(p.clips, audioClip)
	p.edit.Select(len(p.clips) - 1)
	p.commitSequence()
	return true
}

func (p *productionState) jumpMarker(pos time.Duration, dir int) (time.Duration, bool) {
	n := p.node(p.sequence)
	if n == nil || len(n.Markers) == 0 {
		return 0, false
	}
	pts := make([]time.Duration, len(n.Markers))
	for i, m := range n.Markers {
		pts[i] = time.Duration(m.At) * time.Millisecond
	}
	slices.Sort(pts)
	const eps = 15 * time.Millisecond
	if dir < 0 {
		for i := len(pts) - 1; i >= 0; i-- {
			if pts[i] < pos-eps {
				return pts[i], true
			}
		}
		return pts[0], true
	}
	for _, t := range pts {
		if t > pos+eps {
			return t, true
		}
	}
	return pts[len(pts)-1], true
}
