package main

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/native/action"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

func clampF32(v, lo, hi float32) float32 {
	return min(hi, max(lo, v))
}

func svgToolIcon(label string, svg *ui.SVG, size float32) ui.Element {
	return lobeAction.ActionIcon(svg, lobeAction.ActionIconProps{
		Size:      lobeTheme.Middle,
		IconLabel: locales.A11yIconOf(label),
	}).Label(label).Tooltip(label).Style(style.Width(size), style.Height(size))
}

// assetName returns a media node's user-chosen display name when set, falling
// back to its file base name.
func (p *productionState) assetName(id string) string {
	if n := p.node(id); n != nil {
		if strings.TrimSpace(n.Name) != "" {
			return strings.TrimSpace(n.Name)
		}
		if n.Path != "" {
			return filepath.Base(n.Path)
		}
	}
	if m := p.assets[id]; m != nil && m.path != "" {
		return filepath.Base(m.path)
	}
	return id
}

// assetUsageCount counts how many timeline clips reference asset id.
func (p *productionState) assetUsageCount(id string) int {
	n := p.node(p.sequence)
	if n == nil {
		return 0
	}
	idx := slices.Index(n.Inputs, id)
	if idx < 0 {
		return 0
	}
	// Count each placement once, including a linked V1+A1 pair or a
	// compound that references the same source on several tracks.
	type spanKey struct{ start, length time.Duration }
	seen := map[spanKey]bool{}
	for _, cl := range p.clips {
		ex, _ := cl.Extra.(*sequenceClip)
		if cl.Input == idx || ex != nil && containsInput(ex.compoundChildren(), idx) {
			seen[spanKey{cl.Start, cl.Length}] = true
		}
	}
	return len(seen)
}

func containsInput(clips []sequenceClip, input int) bool {
	for _, cl := range clips {
		if cl.Source == input || containsInput(cl.compoundChildren(), input) {
			return true
		}
	}
	return false
}

func (p *productionState) assetOnLockedTrack(id string) bool {
	n := p.node(p.sequence)
	if n == nil {
		return false
	}
	input := slices.Index(n.Inputs, id)
	if input < 0 {
		return false
	}
	vCount, aCount := p.trackCounts()
	for _, cl := range n.Clips {
		if trackLocked(n.Tracks, trackIDToLane(cl.Track, vCount, aCount)) && (cl.Source == input || containsInput(cl.compoundChildren(), input)) {
			return true
		}
	}
	return false
}

// Compound children share the sequence's input table. Removing an input
// shifts the indices in every group, including groups on other lanes.
func removeSequenceInput(clips []sequenceClip, input int) []sequenceClip {
	out := clips[:0]
	for _, cl := range clips {
		if cl.Source == input {
			continue
		}
		if cl.Source > input {
			cl.Source--
		}
		if children := cl.compoundChildren(); len(children) > 0 {
			children = removeSequenceInput(children, input)
			if len(children) == 0 {
				continue
			}
			cl.Compound = encodeCompoundChildren(children)
		}
		out = append(out, cl)
	}
	return out
}

func assetResolutionPixels(m *studioAsset) (int, int) {
	if m == nil {
		return 0, 0
	}
	for _, s := range m.info.Streams {
		if s.CodecType == "video" && s.Disposition.AttachedPic == 0 && s.Width > 0 && s.Height > 0 {
			return s.Width, s.Height
		}
	}
	return 0, 0
}

func assetSummaryMeta(m *studioAsset) string {
	if m == nil {
		return ""
	}
	var parts []string
	if m.length > 0 {
		parts = append(parts, timeline.Clock(time.Duration(m.length)*time.Millisecond))
	}
	if w, h := assetResolutionPixels(m); w > 0 && h > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d", w, h))
	} else if m.audio {
		for _, s := range m.info.Streams {
			if s.CodecType == "audio" && s.CodecName != "" {
				parts = append(parts, strings.ToUpper(s.CodecName))
				break
			}
		}
	}
	return strings.Join(parts, " · ")
}

func formatAssetBytes(size int64) string {
	if size <= 0 {
		return ""
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case size >= gb:
		return fmt.Sprintf("%.1f GB", float64(size)/float64(gb))
	case size >= mb:
		return fmt.Sprintf("%.1f MB", float64(size)/float64(mb))
	case size >= kb:
		return fmt.Sprintf("%.0f KB", float64(size)/float64(kb))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func assetDetailMeta(m *studioAsset) string {
	if m == nil {
		return ""
	}
	var parts []string
	if base := assetSummaryMeta(m); base != "" {
		parts = append(parts, base)
	}
	if m.video {
		for _, s := range m.info.Streams {
			if s.CodecType == "video" && s.Disposition.AttachedPic == 0 && s.CodecName != "" {
				parts = append(parts, strings.ToUpper(s.CodecName))
				break
			}
		}
	}
	if sz := formatAssetBytes(m.fileSize); sz != "" {
		parts = append(parts, sz)
	}
	return strings.Join(parts, " · ")
}

func trackRoleTip(lane int) string {
	tips := strings.Split(locales.StudioTrackTips(), "|")
	if lane >= 0 && lane < len(tips) {
		return tips[lane]
	}
	return ""
}

func (p *productionState) activeTargetFor(m *studioAsset, sounds bool) int {
	if sounds || (m != nil && m.audio && !m.video) {
		if p.audioTrack == 1 {
			return 3
		}
		return 2
	}
	if len(placeTracks(m, p.track)) > 0 {
		return p.track
	}
	return 0
}

func (p *productionState) dropTargetForLane(m *studioAsset, py, topY, laneH float32, sounds bool) int {
	if m != nil && laneH > 0 && py >= topY {
		lane := int(math.Floor(float64((py - topY) / laneH)))
		return p.dropTargetForDynamicLane(m, lane, sounds)
	}
	return p.activeTargetFor(m, sounds)
}

func (p *productionState) dropTargetForDynamicLane(m *studioAsset, lane int, sounds bool) int {
	if m != nil && lane >= laneMedia {
		vCount, aCount := p.trackCounts()
		tid := laneToTrackID(lane, vCount, aCount)
		if tid >= 0 && m.canPlace(tid) {
			switch tid {
			case 1:
				return 0
			case 0:
				return 1
			case 2:
				if m.video && m.audio {
					return 0
				}
				return 3
			case 3:
				return 2
			default:
				return tid
			}
		}
	}
	return p.activeTargetFor(m, sounds)
}

func (a *NativeApp) binZoom() float64 {
	z := a.settings.StudioBinZoom
	if z <= 0 {
		if a.settings.StudioBinView == 1 {
			return 0.25
		}
		return 0.72
	}
	return min(1.0, max(0.02, z))
}

func (a *NativeApp) setBinZoom(z float64, now time.Time) {
	clamped := min(1.0, max(0.02, z))
	if math.Abs(clamped-a.binZoom()) < 1e-4 {
		return
	}
	a.settings.StudioBinZoom = clamped
	a.prefsSaveDue = now.Add(400 * time.Millisecond)
}

// binCardWidth computes a continuously interpolated card width in DIPs so
// dragging the zoom slider smoothly resizes thumbnails at 1 DIP granularity
// without snapping to column count plateaus, while Large and Small views keep
// clearly distinct scale ranges and metadata density.
func binCardWidth(viewMode int, zoom float64, availW float32) float32 {
	z := float32(min(1.0, max(0.0, zoom)))
	if viewMode == 1 {
		// Small thumbnails: compact 62..126 DIP range, fitting 3-5 per row.
		hi := min(em(126), max(em(74), (availW-em(12))/2))
		lo := min(hi, em(62))
		return lo + z*(hi-lo)
	}
	// Large thumbnails: spacious 136..max(availW, 136) DIP range with rich metadata.
	hi := max(em(160), min(availW, em(320)))
	lo := min(hi, em(136))
	return lo + z*(hi-lo)
}

func (a *NativeApp) activeSourceID() string {
	p := &a.production
	if p.monitorID != "" && p.assets[p.monitorID] != nil {
		return p.monitorID
	}
	if p.assetID != "" && p.assets[p.assetID] != nil {
		return p.assetID
	}
	if a.mediaPath != "" {
		for _, n := range p.graph.Nodes {
			if n.Kind == "media" && n.Path == a.mediaPath {
				return n.ID
			}
		}
	}
	return ""
}

func (a *NativeApp) activeSourceAsset() *studioAsset {
	if id := a.activeSourceID(); id != "" {
		return a.production.assets[id]
	}
	return nil
}

func (a *NativeApp) activeSourceLabel() (name, tip string) {
	p := &a.production
	if id := a.activeSourceID(); id != "" {
		name = p.assetName(id)
		if m := p.assets[id]; m != nil && m.path != "" && m.path != name {
			tip = m.path
		}
		return name, tip
	}
	if p.monitorPath != "" {
		base := filepath.Base(p.monitorPath)
		if p.monitorPath != base {
			return base, p.monitorPath
		}
		return base, ""
	}
	if a.mediaPath != "" {
		base := filepath.Base(a.mediaPath)
		if a.mediaPath != base {
			return base, a.mediaPath
		}
		return base, ""
	}
	return "", ""
}

func (a *NativeApp) activeSourceRangeBadge() string {
	m := a.activeSourceAsset()
	if m == nil || !m.hasSubclip() {
		return ""
	}
	span := timeline.Clock(time.Duration(m.markIn)*time.Millisecond) + "–" + timeline.Clock(time.Duration(m.effectiveOut())*time.Millisecond)
	return locales.StudioSubclipRange(span)
}

func (a *NativeApp) setSourceMark(in bool, pos time.Duration) {
	m := a.activeSourceAsset()
	if m == nil || m.length <= 0 {
		return
	}
	ms := min(m.length, max(int64(0), pos.Milliseconds()))
	if in {
		m.markIn = min(ms, max(int64(0), m.length-100))
		if m.markOut > 0 && m.markOut <= m.markIn {
			m.markOut = min(m.length, m.markIn+100)
		}
	} else {
		m.markOut = max(int64(100), ms)
		if m.markIn >= m.markOut {
			m.markIn = max(int64(0), m.markOut-100)
		}
	}
}

func (a *NativeApp) sourceSubclipTools(m *studioAsset, pos time.Duration, disabled bool) {
	c := ui.Current()
	p := &a.production
	id := a.activeSourceID()
	inBtn := svgToolIcon(locales.StudioMarkSourceIn(), lucide.ArrowLeftToLine(), em(26)).
		Tooltip(tooltipWithShortcut(locales.StudioMarkSourceIn(), "I")).Disabled(disabled).
		OnClick(viewAction(func() { a.setSourceMark(true, pos) }))
	outBtn := svgToolIcon(locales.StudioMarkSourceOut(), lucide.ArrowRightToLine(), em(26)).
		Tooltip(tooltipWithShortcut(locales.StudioMarkSourceOut(), "O")).Disabled(disabled).
		OnClick(viewAction(func() { a.setSourceMark(false, pos) }))
	if m.markIn > 0 {
		inBtn.Style(style.Background(studioColors().selected)).Style(style.TextColor(navigationInk(c.Theme())))
	}
	if m.markOut > 0 && m.markOut < m.length {
		outBtn.Style(style.Background(studioColors().selected)).Style(style.TextColor(navigationInk(c.Theme())))
	}
	if m.hasSubclip() {
		svgToolIcon(locales.StudioClearSourceRange(), lucide.X(), em(26)).
			Tooltip(tooltipWithShortcut(locales.StudioClearSourceRange(), "Alt+X")).
			OnClick(viewAction(func() { m.markIn, m.markOut = 0, 0 }))
	}
	if id != "" {
		target := p.activeTargetFor(m, p.libraryTab == 1)
		svgToolIcon(locales.StudioPlace(), lucide.Plus(), em(26)).
			Tooltip(tooltipWithShortcut(locales.StudioQuickPlace(targetShortName(target, m)), "E")).
			Disabled(len(p.placementTracks(m, target)) == 0).
			OnClick(viewAction(func() {
				p.assetID = id
				p.place(id, target, p.playhead)
			}))
	}
}

func (a *NativeApp) monitorRangeKeys() {
	c := ui.Current()
	p := &a.production
	if !a.timelineWorkspace() {
		return
	}
	// Hover and the source clock can change without rebuilding the view.
	bind := func(mods ui.Modifiers, key ui.Key, timeline func(), source func(time.Duration)) {
		ui.Shortcut(mods, key, viewAction(func() {
			if c.FocusTakesText() || c.ShortcutRepeated() || p.edit.Dragging() {
				return
			}
			if p.timelineHovered || p.monitorMode == 0 {
				timeline()
			} else if _, pos, ok := a.sourceFrame(); ok {
				source(pos)
			}
		}))
	}
	bind(0, ui.KeyI, func() { p.setRangeIn(p.playhead) }, func(pos time.Duration) { a.setSourceMark(true, pos) })
	bind(0, ui.KeyO, func() { p.setRangeOut(p.playhead) }, func(pos time.Duration) { a.setSourceMark(false, pos) })
	bind(ui.Alt, ui.KeyX, p.clearRange, func(time.Duration) {
		if m := a.activeSourceAsset(); m != nil {
			m.markIn, m.markOut = 0, 0
		}
	})
}

func targetShortName(target int, m *studioAsset) string {
	if m != nil && m.audio && !m.video {
		names := strings.Split(locales.StudioAudioTargets(), "|")
		if target == 3 && len(names) > 1 {
			return names[1]
		}
		return names[0]
	}
	names := strings.Split(locales.StudioVideoTargets(), "|")
	if target >= 0 && target < len(names) {
		return names[target]
	}
	if target == 3 {
		aNames := strings.Split(locales.StudioAudioTargets(), "|")
		if len(aNames) > 1 {
			return aNames[1]
		}
	}
	return names[0]
}

func (a *NativeApp) beginRenameAsset(id string) {
	p := &a.production
	if id == "" || p.assets[id] == nil {
		return
	}
	p.renamingAsset = id
	p.renameDraft = p.assetName(id)
	p.renameFocus = true
}

func (a *NativeApp) commitRenameAsset() {
	p := &a.production
	id := p.renamingAsset
	p.renamingAsset, p.renameFocus = "", false
	if id == "" {
		return
	}
	n := p.node(id)
	if n == nil {
		return
	}
	next := strings.TrimSpace(p.renameDraft)
	base := ""
	if m := p.assets[id]; m != nil && m.path != "" {
		base = filepath.Base(m.path)
	} else if n.Path != "" {
		base = filepath.Base(n.Path)
	}
	normalized := next
	if normalized == "" || normalized == base {
		normalized = ""
	}
	if n.Name == normalized {
		return
	}
	p.pushNodeEdit(locales.StudioRenameAsset())
	n.Name = normalized
	p.updateClipSources()
	p.invalidateSequence()
}

func (a *NativeApp) cancelRenameAsset() {
	p := &a.production
	p.renamingAsset, p.renameDraft, p.renameFocus = "", "", false
}

func studioMediaExtAllowed(path string, soundsOnly bool) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	switch ext {
	case "mp3", "wav", "m4a", "aac", "flac", "ogg", "opus", "wma":
		return true
	case "mp4", "mov", "mkv", "webm", "avi", "m4v", "ts", "mts", "m2ts", "mpg", "mpeg", "flv", "wmv":
		return !soundsOnly
	}
	return false
}

func collectMediaPaths(inputs []string, soundsOnly bool) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		clean := filepath.Clean(p)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	for _, raw := range inputs {
		st, err := os.Stat(raw)
		if err != nil {
			continue
		}
		if !st.IsDir() {
			if studioMediaExtAllowed(raw, false) {
				add(raw)
			}
			continue
		}
		_ = filepath.WalkDir(raw, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if studioMediaExtAllowed(p, soundsOnly) {
				add(p)
			}
			return nil
		})
	}
	return out
}

func (a *NativeApp) importMediaFolder(sounds bool) {
	if a.editActionBusy() {
		return
	}
	probe := a.probe
	a.runEdit(locales.StudioImportFolder(), func(ctx context.Context) (func(), error) {
		dirs, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.StudioImportFolder(), Directory: true})
		if err != nil || len(dirs) == 0 {
			return nil, err
		}
		paths := collectMediaPaths(dirs, sounds)
		if len(paths) == 0 {
			return nil, nil
		}
		return a.probeAndApplyStudioMedia(ctx, probe, paths)
	})
}

func (a *NativeApp) importDroppedStudioMedia(dropped []string, sounds bool) {
	if a.editActionBusy() || len(dropped) == 0 {
		return
	}
	probe := a.probe
	a.runEdit(locales.StudioImportMedia(), func(ctx context.Context) (func(), error) {
		paths := collectMediaPaths(dropped, sounds)
		if len(paths) == 0 {
			return nil, nil
		}
		return a.probeAndApplyStudioMedia(ctx, probe, paths)
	})
}

func (a *NativeApp) probeAndApplyStudioMedia(ctx context.Context, probe string, paths []string) (func(), error) {
	var validPaths []string
	var infos []media.Info
	var firstErr error
	for _, p := range paths {
		info, err := media.Probe(ctx, probe, p)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		validPaths = append(validPaths, p)
		infos = append(infos, info)
	}
	if len(validPaths) == 0 {
		return nil, firstErr
	}
	return func() {
		a.initProduction()
		p := &a.production
		for i, path := range validPaths {
			id := ""
			for _, n := range p.graph.Nodes {
				if n.Kind == "media" && (n.Path == path || n.Path == "") {
					id = n.ID
					break
				}
			}
			if id == "" {
				p.add("media")
				id = p.selected
			}
			p.node(id).Path = path
			p.recordAsset(id, path, infos[i])
			a.loadStrip(id, p.assets[id])
			p.assetID = id
			if infos[i].HasVideo() {
				p.track = 0
			} else {
				p.audioTrack = 0
			}
			if p.graph.OutputDir == "" {
				p.graph.OutputDir = filepath.Dir(path)
			}
		}
		if p.sequence != "" {
			p.graph.Targets = []string{p.sequence}
		}
		if m := p.assets[p.assetID]; m != nil {
			a.showStudioMedia(p.assetID, m.path, m.info)
		}
	}, nil
}

func (a *NativeApp) replaceStudioAsset(id string) {
	if a.editActionBusy() || id == "" {
		return
	}
	probe := a.probe
	a.runEdit(locales.StudioReplaceMedia(), func(ctx context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.StudioReplaceMedia()})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		info, err := media.Probe(ctx, probe, paths[0])
		if err != nil {
			return nil, err
		}
		return func() {
			a.applyStudioReplacement(id, newStudioAsset(paths[0], info))
		}, nil
	})
}

// Check all placements before changing the file. A replacement and any
// shortening it requires must share a single undo snapshot.
func (a *NativeApp) applyStudioReplacement(id string, m *studioAsset) {
	p := &a.production
	n, seq := p.node(id), p.node(p.sequence)
	if n == nil || seq == nil {
		return
	}
	if p.assetOnLockedTrack(id) {
		a.showError("replace-media", locales.StudioTrackLockedHint())
		return
	}
	clips := slices.Clone(seq.Clips)
	if input := slices.Index(seq.Inputs, id); input >= 0 && !fitReplacement(clips, input, m) {
		a.showError("replace-media", locales.StudioReplacementMismatch())
		return
	}
	a.clearError("replace-media", "proxy:"+id)
	p.pushNodeEdit(locales.StudioReplaceMedia())
	n.setSourcePath(m.path)
	p.assets[id] = m
	seq.Clips = clips
	p.restoreTimeline(seq)
	a.loadStrip(id, m)
	p.invalidateSequence()
	if p.monitorID == id {
		a.showStudioMedia(id, m.path, m.info)
	}
	a.syncProgram()
}

func (n *flowNode) setSourcePath(path string) {
	if !samePath(n.Path, path) {
		n.SoundID, n.Midi = "", nil
	}
	n.Path = path
}

func fitReplacement(clips []sequenceClip, input int, m *studioAsset) bool {
	for i := range clips {
		cl := &clips[i]
		if children := cl.compoundChildren(); len(children) > 0 {
			if !fitReplacement(children, input, m) {
				return false
			}
			cl.Compound = encodeCompoundChildren(children)
			continue
		}
		if cl.Source != input {
			continue
		}
		if m.length <= 0 || !m.canPlace(cl.Track) {
			return false
		}
		if cl.In >= m.length {
			cl.In = 0
		}
		if !cl.Freeze && sourceSpanMs(cl.Length, cl.Speed, false) > m.length-cl.In {
			cl.Length = max(1, int64(float64(m.length-cl.In)/effectiveSpeed(cl.Speed)))
			cl.FadeIn = min(cl.FadeIn, cl.Length)
			cl.FadeOut = min(cl.FadeOut, cl.Length)
		}
	}
	return true
}

func (a *NativeApp) removeStudioAsset(id string) {
	p := &a.production
	if id == "" {
		return
	}
	seq := p.node(p.sequence)
	if seq == nil || p.assetOnLockedTrack(id) {
		return
	}
	if p.renamingAsset == id {
		a.cancelRenameAsset()
	}
	p.pushNodeEdit(locales.StudioRemoveFromBin())
	if inputIdx := slices.Index(seq.Inputs, id); inputIdx >= 0 {
		seq.Inputs = slices.Delete(seq.Inputs, inputIdx, inputIdx+1)
		seq.Clips = removeSequenceInput(seq.Clips, inputIdx)
		p.restoreTimeline(seq)
	}
	p.graph.Nodes = slices.DeleteFunc(p.graph.Nodes, func(n flowNode) bool { return n.Kind == "media" && n.ID == id })
	delete(p.assets, id)
	a.clearError("proxy:" + id)
	p.edit.Select(-1)
	if p.selected == id {
		p.selected = p.sequence
	}
	if p.monitorID == id {
		p.closeMonitor()
	}
	if p.assetID == id {
		p.assetID = ""
		for _, n := range p.graph.Nodes {
			if n.Kind == "media" && p.assets[n.ID] != nil {
				p.assetID = n.ID
				break
			}
		}
	}
	p.invalidateSequence()
	a.syncProgram()
}

func (a *NativeApp) filterAndSortBinIDs(allIDs []string) []string {
	p := &a.production
	query := strings.ToLower(strings.TrimSpace(p.binQuery))
	var out []string
	for _, id := range allIDs {
		m := p.assets[id]
		if m == nil {
			continue
		}
		used := p.assetUsageCount(id)
		if p.binFilter == 1 && used > 0 {
			continue
		}
		if p.binFilter == 2 && used == 0 {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(p.assetName(id) + "\n" + filepath.Base(m.path) + "\n" + assetSummaryMeta(m))
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		out = append(out, id)
	}
	sortKey := a.settings.StudioBinSort
	if sortKey != "" && sortKey != "order" {
		slices.SortStableFunc(out, func(lhs, rhs string) int {
			ml, mr := p.assets[lhs], p.assets[rhs]
			var res int
			switch sortKey {
			case "name":
				res = cmp.Compare(strings.ToLower(p.assetName(lhs)), strings.ToLower(p.assetName(rhs)))
			case "duration":
				res = cmp.Compare(ml.length, mr.length)
			case "resolution":
				wl, hl := assetResolutionPixels(ml)
				wr, hr := assetResolutionPixels(mr)
				res = cmp.Compare(wl*hl, wr*hr)
			case "date":
				res = cmp.Compare(ml.modTime, mr.modTime)
			}
			if a.settings.StudioBinDesc {
				return -res
			}
			return res
		})
	} else if a.settings.StudioBinDesc {
		slices.Reverse(out)
	}
	return out
}

func (a *NativeApp) attachAssetContextMenu(target ui.Element, id string, m *studioAsset, sounds bool) {
	p := &a.production
	contextCommands(target, menuContent{
		ItemsFunc: func() []commandItem {
			var items []commandItem
			items = append(items, commandItem{
				Key:      "preview",
				Label:    locales.StudioOpenInSource(),
				Icon:     lucide.Play(),
				Disabled: m == nil || m.length <= 0,
			})
			if m != nil && m.video {
				vNames := strings.Split(locales.StudioVideoTargets(), "|")
				items = append(items,
					commandItem{Key: "place-0", Label: locales.StudioQuickPlace(vNames[0]), Icon: lucide.Plus(), Extra: "E", Disabled: len(p.placementTracks(m, 0)) == 0},
					commandItem{Key: "place-1", Label: locales.StudioQuickPlace(vNames[1]), Icon: lucide.Plus(), Disabled: len(p.placementTracks(m, 1)) == 0},
				)
				if m.audio && len(vNames) > 2 {
					items = append(items, commandItem{Key: "place-2", Label: locales.StudioQuickPlace(vNames[2]), Icon: lucide.Plus(), Disabled: len(p.placementTracks(m, 2)) == 0})
				}
			} else if m != nil && m.audio {
				aNames := strings.Split(locales.StudioAudioTargets(), "|")
				items = append(items,
					commandItem{Key: "place-2", Label: locales.StudioQuickPlace(aNames[0]), Icon: lucide.Plus(), Extra: "E", Disabled: len(p.placementTracks(m, 2)) == 0},
					commandItem{Key: "place-3", Label: locales.StudioQuickPlace(aNames[1]), Icon: lucide.Plus(), Disabled: len(p.placementTracks(m, 3)) == 0},
				)
			}
			locked := p.assetOnLockedTrack(id)
			items = append(items,
				commandItem{Key: "append", Label: locales.StudioAppendEnd(), Icon: lucide.ListEnd(), Extra: "Shift+E", Disabled: len(p.placementTracks(m, p.activeTargetFor(m, sounds))) == 0},
				commandItem{Divider: true},
				commandItem{Key: "rename", Label: locales.StudioRenameAsset(), Icon: lucide.Pencil(), Extra: "F2"},
				commandItem{Key: "replace", Label: locales.StudioReplaceMedia(), Icon: lucide.RefreshCw(), Disabled: a.editActionBusy() || locked},
				commandItem{Key: "reveal", Label: locales.StudioRevealInExplorer(), Icon: lucide.ExternalLink(), Disabled: m == nil || m.path == ""},
				commandItem{Divider: true},
				commandItem{Key: "remove", Label: locales.StudioRemoveFromBin(), Icon: lucide.Trash2(), Danger: true, Disabled: locked},
			)
			return items
		},
	}, func(chosen string) {
		switch chosen {
		case "preview":
			p.assetID = id
			if m != nil && m.length > 0 {
				a.showSource(id, m.path, m.info)
			}
		case "place-0":
			p.assetID, p.track = id, 0
			p.place(id, 0, p.playhead)
		case "place-1":
			p.assetID, p.track = id, 1
			p.place(id, 1, p.playhead)
		case "place-2":
			p.assetID = id
			if sounds || (m != nil && !m.video) {
				p.audioTrack = 0
			} else {
				p.track = 2
			}
			p.place(id, 2, p.playhead)
		case "place-3":
			p.assetID, p.audioTrack = id, 1
			p.place(id, 3, p.playhead)
		case "append":
			p.assetID = id
			p.place(id, p.activeTargetFor(m, sounds), -1)
		case "rename":
			p.assetID = id
			a.beginRenameAsset(id)
		case "replace":
			p.assetID = id
			a.replaceStudioAsset(id)
		case "reveal":
			if m != nil && m.path != "" {
				mygo.Shell.ShowItemInFolder(m.path)
			}
		case "remove":
			a.removeStudioAsset(id)
		}
	})
}

// mediaBin is the Edit workspace's media/audio pool, supporting free preview
// scaling, Large/Small/List views, hover scrubbing, search/sort/filter, inline
// rename, context actions and a self-explanatory track placement dock.
func (a *NativeApp) mediaBin(look studio, sounds bool, panelW float32) {
	c := ui.Current()
	p := &a.production
	t := c.Theme()
	var allIDs []string
	for _, n := range p.graph.Nodes {
		if m := p.assets[n.ID]; m != nil && (m.length == 0 || n.SoundID != "" || sounds == (m.audio && !m.video)) {
			allIDs = append(allIDs, n.ID)
		}
	}
	if p.assetID == "" || !slices.Contains(allIDs, p.assetID) {
		if len(allIDs) > 0 {
			p.assetID = allIDs[0]
		}
	}
	if !c.FocusTakesText() && !c.ShortcutRepeated() && p.assetID != "" && slices.Contains(allIDs, p.assetID) {
		ui.Shortcut(0, ui.KeyF2, viewAction(func() {
			a.beginRenameAsset(p.assetID)
		}))
	}
	importLabel, importAction := locales.StudioImportMedia(), a.importAssets
	if sounds {
		importLabel, importAction = locales.StudioImportMusic(), a.addMusic
	}
	filteredIDs := a.filterAndSortBinIDs(allIDs)
	viewMode := min(2, max(0, a.settings.StudioBinView))
	zoom := a.binZoom()

	root := ui.Column().Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0))
	if !a.editActionBusy() {
		over := ui.NewSignal(false)
		root.OnFileDragOver(over.Set)
		root.Style(style.When(over, style.BorderWidth(2), style.BorderColor(style.Palette.Accent)))
	}
	root.OnFileDrop(func(dropped []string) {
		defer refreshView()
		if len(dropped) > 0 && !a.editActionBusy() {
			a.importDroppedStudioMedia(dropped, sounds)
		}
	})

	root.Children(func() {
		// Row 1: Search + Sort/Filter menu + Import folder + Import files.
		ui.Row().Style(style.NoShrink(true), style.Padding(em(10), em(12), 0, em(12)), style.Gap(em(6)), style.Align(style.Center)).Children(func() {
			searchPlaceholder := locales.StudioSearchMedia()
			if panelW < em(296) {
				searchPlaceholder = locales.ListSearch()
			}
			lobeSearchField(&p.binQuery, nil).Placeholder(searchPlaceholder).Style(style.Grow(1), style.MinWidth(0))
			sortKey := a.settings.StudioBinSort
			if sortKey == "" {
				sortKey = "order"
			}
			popupCommands(menuContent{
				ItemsFunc: func() []commandItem {
					return []commandItem{
						{Key: "filter-0", Label: locales.StudioFilterAll(), Checkable: true, Checked: p.binFilter == 0},
						{Key: "filter-1", Label: locales.StudioFilterUnused(), Checkable: true, Checked: p.binFilter == 1},
						{Key: "filter-2", Label: locales.StudioFilterUsed(), Checkable: true, Checked: p.binFilter == 2},
						{Divider: true},
						{Key: "sort-order", Label: locales.StudioSortOrder(), Checkable: true, Checked: sortKey == "order"},
						{Key: "sort-name", Label: locales.StudioSortName(), Checkable: true, Checked: sortKey == "name"},
						{Key: "sort-duration", Label: locales.StudioSortDuration(), Checkable: true, Checked: sortKey == "duration"},
						{Key: "sort-resolution", Label: locales.StudioSortResolution(), Checkable: true, Checked: sortKey == "resolution"},
						{Key: "sort-date", Label: locales.StudioSortDate(), Checkable: true, Checked: sortKey == "date"},
						{Divider: true},
						{Key: "dir-asc", Label: locales.StudioSortAsc(), Checkable: true, Checked: !a.settings.StudioBinDesc},
						{Key: "dir-desc", Label: locales.StudioSortDesc(), Checkable: true, Checked: a.settings.StudioBinDesc},
					}
				},
			}, func(tr ui.Element) {
				btn := lobeAction.StyleActionIcon(tr, lucide.ArrowUpDown(), lobeAction.ActionIconProps{
					Size:      lobeTheme.Middle,
					IconLabel: locales.A11yIconOf(locales.StudioSortAndFilter()),
				}).Label(locales.StudioSortAndFilter()).Tooltip(locales.StudioSortAndFilter()).Style(style.Width(em(32)), style.Height(em(32))).Style(style.Shrink(0))
				if p.binFilter != 0 || sortKey != "order" || a.settings.StudioBinDesc {
					btn.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(t)))
				}
			}, func(sortChosen string) {
				switch sortChosen {
				case "filter-0":
					p.binFilter = 0
				case "filter-1":
					p.binFilter = 1
				case "filter-2":
					p.binFilter = 2
				case "sort-order", "sort-name", "sort-duration", "sort-resolution", "sort-date":
					a.settings.StudioBinSort = strings.TrimPrefix(sortChosen, "sort-")
					if a.settings.StudioBinSort == "order" {
						a.settings.StudioBinSort = ""
					}
					a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
				case "dir-asc":
					a.settings.StudioBinDesc = false
					a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
				case "dir-desc":
					a.settings.StudioBinDesc = true
					a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
				}
			})
			svgToolIcon(locales.StudioImportFolder(), lucide.FolderInput(), em(32)).Style(style.NoShrink(true)).Disabled(a.editActionBusy()).OnClick(viewAction(func() { a.importMediaFolder(sounds) }))
			if panelW >= em(350) {
				iconButton(importLabel, "folder-open").Style(style.NoShrink(true)).Disabled(a.editActionBusy()).OnClick(viewAction(importAction))
			} else {
				toolIcon(importLabel, "folder-open").Style(style.Width(em(32)), style.Height(em(32)), style.NoShrink(true)).Disabled(a.editActionBusy()).OnClick(viewAction(importAction))
			}
		})

		// Row 2: View modes (Large / Small / Details List) + Free Zoom Slider + Count.
		ui.Row().Style(style.NoShrink(true), style.Padding(em(6), em(12), em(8), em(12)), style.Gap(em(8)), style.Align(style.Center), style.Shadow(style.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
			toolGroup(func() {
				views := []struct {
					mode  int
					label string
					svg   *ui.SVG
				}{
					{0, locales.StudioViewLarge(), lucide.LayoutGrid()},
					{1, locales.StudioViewSmall(), lucide.Grid3x3()},
					{2, locales.StudioViewList(), lucide.List()},
				}
				for _, v := range views {
					b := svgToolIcon(v.label, v.svg, em(24)).OnClick(viewAction(func() {
						if a.settings.StudioBinView != v.mode {
							a.settings.StudioBinView = v.mode
							switch v.mode {
							case 0:
								a.settings.StudioBinZoom = 0.72
							case 1:
								a.settings.StudioBinZoom = 0.28
							}
							a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
						}
					}))
					if viewMode == v.mode {
						b.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(t)))
					}
				}
			})
			z := zoom
			lobeSlider(&z, 0.02, 1.0).Style(style.Grow(1), style.MinWidth(em(44))).Label(locales.StudioBinZoom()).Tooltip(locales.StudioBinZoomHint()).OnChange(viewAction(func() {
				a.setBinZoom(z, c.Now())
				zoom = z
			}))
			countLabel := locales.StudioItems(len(allIDs))
			if len(filteredIDs) != len(allIDs) {
				countLabel = locales.StudioFilteredItems(len(filteredIDs), len(allIDs))
			}
			muted(countLabel).Style(style.FontSize(em(captionSize)), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
		})

		if len(allIDs) == 0 {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(em(12)), style.Padding(em(16))).Children(func() {
				glyph, text := "file-video", locales.StudioEmpty()
				if sounds {
					glyph, text = "music", locales.StudioNoAudio()
				}
				icon(glyph).Style(style.Width(em(28)), style.Height(em(28)), style.TextColor(style.Palette.TextMuted))
				muted(text).Style(style.TextAlign(style.Center), style.Wrap(true))
				iconButton(importLabel, "folder-open").Disabled(a.editActionBusy()).OnClick(viewAction(importAction))
			})
			return
		}

		if len(filteredIDs) == 0 {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(em(10)), style.Padding(em(16))).Children(func() {
				icon("text-search").Style(style.Width(em(26)), style.Height(em(26)), style.TextColor(style.Palette.TextMuted))
				muted(locales.StudioNoMatchingMedia()).Style(style.TextAlign(style.Center), style.Wrap(true))
				lobeButton(locales.StudioResetFilter()).OnClick(viewAction(func() {
					p.binQuery = ""
					p.binFilter = 0
				}))
			})
		} else {
			sc := ui.ScrollView().Style(style.Grow(1), style.MinHeight(0))
			sc.OnScroll(func(ev ui.ScrollEvent) bool {
				if ev.Mods&(ui.Cmd|ui.Alt) != 0 {
					a.setBinZoom(a.binZoom()-float64(ev.DY)/600, c.Now())
					refreshView()
					return true
				}
				return false
			})
			availW := max(em(120), panelW-em(24)-scrollbarLane())
			sc.Children(func() {
				if viewMode == 2 {
					thumbW := em(42 + float32(zoom)*40)
					ui.Column().Style(style.Padding(em(8), em(8)+scrollbarLane(), em(10), em(8)), style.Gap(em(3))).Children(func() {
						for _, id := range filteredIDs {
							a.binListRow(look, id, p.assets[id], sounds, thumbW)
						}
					})
					return
				}
				gap := em(8)
				if viewMode == 1 {
					gap = em(6)
				}
				cardW := min(availW, binCardWidth(viewMode, zoom, availW))
				ui.Row().Style(style.Wrap(true), style.Gap(gap), style.Align(style.Start), style.Padding(em(8), em(10)+scrollbarLane(), em(10), em(10))).Children(func() {
					for _, id := range filteredIDs {
						a.binGridCard(look, id, p.assets[id], sounds, viewMode == 0, cardW)
					}
				})
			})
		}

		a.binPlacementDock(look, sounds)
	})
}

func (a *NativeApp) renderAssetThumbnail(owner ui.Element, id string, m *studioAsset, sounds, showOverlayBadges, showDetailBadges bool, showQuickAdd func() bool, thumbW float32) {
	p := &a.production

	face := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip))
	scrub := ui.NewSignal(float32(-1))
	if len(m.frames) > 1 && thumbW > 4 {
		owner.OnPointerMove(func(x, y float32) {
			if localX, _, ok := face.WindowToLocal(owner.LocalToWindow(x, y)); ok {
				scrub.Set(clampF32(localX/thumbW, 0, 1))
				face.Repaint()
			}
		})
		owner.OnHover(func(over bool) {
			if !over {
				scrub.Set(-1)
				face.Repaint()
			}
		})
		owner.OnDragging(func(active bool) {
			if active {
				scrub.Set(-1)
				face.Repaint()
			}
		})
	}
	used := p.assetUsageCount(id)
	face.Children(func() {
		switch {
		case len(m.frames) > 0:
			ui.DynamicOn(func() int { return min(len(m.frames)-1, max(0, int(scrub.Get()*float32(len(m.frames))))) }, func(i int) {
				ui.Image(m.frames[i]).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
			})
		case m.wave != nil:
			ui.Image(m.wave).Fit(ui.FillBox).Style(style.Width(style.Fill), style.Height(style.Fill))
		default:
			glyph := "file-video"
			if sounds {
				glyph = "music"
			}
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() { icon(glyph).Style(style.TextColor(style.RGB(160, 164, 176))) })
		}
		if showOverlayBadges && used > 0 && thumbW >= em(64) {
			badge := locales.StudioUsedBadge()
			if used > 1 && showDetailBadges {
				badge = locales.StudioUsedCount(used)
			}
			ui.Text(badge).Style(style.FontSize(em(10)), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(style.Hex("#2FD1B0")), style.Background(style.Hex("#0B0D12").Alpha(0.84)), style.Padding(em(1.5), em(5)), style.Radius(em(4)), style.Position(style.Absolute), style.Left(em(5)), style.Top(em(5)), style.SingleLine(true)).IgnoreInput(true)
		}
		if showOverlayBadges && showDetailBadges && thumbW >= em(124) {
			if w, h := assetResolutionPixels(m); w > 0 && h > 0 {
				resTag := fmt.Sprintf("%dp", min(w, h))
				if max(w, h) >= 3840 {
					resTag = "4K"
				}
				ui.Text(resTag).Style(style.Font(monoFont), style.FontSize(em(10)), style.FontFeatures("tnum"), style.TextColor(style.Hex("#D8DCE6")), style.Background(style.Hex("#0B0D12").Alpha(0.76)), style.Padding(em(1.5), em(5)), style.Radius(em(4)), style.Position(style.Absolute), style.Left(em(5)), style.Bottom(em(5)), style.SingleLine(true)).IgnoreInput(true)
			}
		}
		if showOverlayBadges && m.length > 0 && thumbW >= em(56) {
			dur := m.length
			if m.hasSubclip() {
				dur = m.effectiveOut() - m.markIn
			}
			ui.Text(timeline.Clock(time.Duration(dur)*time.Millisecond)).Style(style.Font(monoFont), style.FontSize(em(10.5)), style.FontFeatures("tnum"), style.TextColor(style.Hex("#F0F2F5")), style.Background(style.Hex("#0B0D12").Alpha(0.82)), style.Padding(em(1.5), em(5)), style.Radius(em(4)), style.Position(style.Absolute), style.Right(em(5)), style.Bottom(em(5)), style.SingleLine(true)).IgnoreInput(true)
		}
		if showQuickAdd != nil && m.length > 0 && thumbW >= em(72) {
			target := p.activeTargetFor(m, sounds)
			if len(p.placementTracks(m, target)) > 0 {
				tip := locales.StudioQuickPlace(targetShortName(target, m))
				addBtn := ui.ButtonBase().Key("qa-"+id).Style(style.Position(style.Absolute), style.Right(em(5)), style.Top(em(5)), style.Width(em(24)), style.Height(em(24)), style.Radius(em(6)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Background(style.Hex("#0B0D12").Alpha(0.84)), style.BorderWidth(1), style.BorderColor(style.Hex("#FFFFFF").Alpha(0.22))).Label(tip).Tooltip(tip).
					OnClick(viewAction(func() {
						p.assetID = id
						p.place(id, target, p.playhead)
					}))
				addBtn.Hidden(func() bool { return !showQuickAdd() }).Style(style.TextColor(style.Hex("#FFFFFF")), style.Hover(style.Background(style.Palette.Accent), style.BorderColor(style.Palette.Accent), style.TextColor(style.Palette.AccentText)))
				addBtn.Children(func() {
					ui.Icon(lucide.Plus()).Style(style.Width(em(14)), style.Height(em(14))).Label(locales.A11yIconOf(tip))
				})
			}
		}
	})
	if len(m.frames) > 1 || m.hasSubclip() {
		hasSub := m.hasSubclip() && m.length > 0
		inF, outF := float32(0), float32(0)
		if hasSub {
			inF = float32(m.markIn) / float32(m.length)
			outF = float32(m.effectiveOut()) / float32(m.length)
		}
		accent := style.Palette.Accent
		face.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			if hasSub && outF > inF {
				pt.Fill(ui.Rect{X: r.X + inF*r.W, Y: r.Y, W: max(3, (outF-inF)*r.W), H: 3}, accent, 0)
			}
			if scrub.Peek() >= 0 {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2.5, W: r.W, H: 2.5}, style.RGB(0, 0, 0).Alpha(0.55), 0)
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2.5, W: scrub.Peek() * r.W, H: 2.5}, accent, 0)
			}
		})
	}
}

func (a *NativeApp) renderInlineRenameRow() {
	p := &a.production
	ui.Row().Style(style.Gap(em(4)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		inp := lobeTextInput(&p.renameDraft).Style(style.Grow(1), style.MinWidth(0)).Label(locales.StudioRenameAsset())
		if p.renameFocus {
			inp.Focus()
			p.renameFocus = false
		}
		inp.OnShortcut(0, ui.KeyEnter, viewAction(func() {
			a.commitRenameAsset()
			return
		}))
		inp.OnShortcut(0, ui.KeyEscape, viewAction(func() {
			a.cancelRenameAsset()
			return
		}))
		svgToolIcon(locales.StudioConfirmRename(), lucide.Check(), em(26)).Style(style.NoShrink(true)).OnClick(viewAction(a.commitRenameAsset))
		svgToolIcon(locales.StudioCancelRename(), lucide.X(), em(26)).Style(style.NoShrink(true)).OnClick(viewAction(a.cancelRenameAsset))
	})
}

func (a *NativeApp) selectAndPreviewAsset(id string, m *studioAsset, sounds bool) {
	p := &a.production
	p.assetID = id
	if !sounds && len(placeTracks(m, p.track)) == 0 {
		p.track = 0
	}
	if m != nil && m.length > 0 {
		a.showSource(id, m.path, m.info)
	}
}

func (a *NativeApp) assetHoverDetail(id string, m *studioAsset) string {
	if m == nil {
		return ""
	}
	if m.err != "" {
		return m.err
	}
	name := a.production.assetName(id)
	var lines []string
	if m.path != "" && filepath.Base(m.path) != name {
		lines = append(lines, filepath.Base(m.path))
	}
	if meta := assetSummaryMeta(m); meta != "" {
		lines = append(lines, meta)
	}
	return strings.Join(lines, " · ")
}

func (a *NativeApp) binGridCard(look studio, id string, m *studioAsset, sounds, large bool, cardW float32) {
	p := &a.production

	name := p.assetName(id)
	chosen := id == p.assetID
	renaming := p.renamingAsset == id
	pad := em(4)
	gap := em(4)
	if !large {
		pad = em(2.5)
		gap = em(3)
	}
	card := ui.Column().Style(style.Width(cardW), style.NoShrink(true), style.Gap(gap), style.Padding(pad), style.Radius(em(7)), style.MinWidth(0))
	if !renaming {
		card.Role(ui.RoleButton).Label(name).Focusable().Style(style.Cursor(style.CursorPointer)).Drag(binItem{id: id})
	}
	hovered := ui.NewSignal(false)
	card.OnHover(hovered.Set)
	if chosen {
		card.Style(style.Background(look.rowSelected), style.BorderWidth(1.5), style.BorderColor(style.Palette.Accent))
	} else {
		card.Style(style.BorderWidth(1.5), style.BorderColor(style.Transparent), style.Hover(style.Background(style.Palette.SurfaceHover)))
	}
	thumbW := max(em(48), cardW-2*pad)
	thumbH := max(em(28), thumbW*9/16)
	card.Children(func() {
		ui.Box().Style(style.Width(thumbW), style.Height(thumbH), style.Radius(em(5)), style.Overflow(style.Clip), style.Background(style.RGB(0, 0, 0))).Children(func() {
			a.renderAssetThumbnail(card, id, m, sounds, true, large, func() bool { return hovered.Get() || chosen }, thumbW)
		})
		if renaming {
			a.renderInlineRenameRow()
		} else {
			titleSize := em(captionSize)
			if !large {
				titleSize = em(11)
			}
			elidedText(name).Style(style.FontSize(titleSize), style.FontWeight(500), style.MinWidth(0))
			if large {
				if meta := assetSummaryMeta(m); meta != "" {
					elidedText(meta).Style(style.Font(monoFont), style.FontSize(em(10.5)), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.MinWidth(0))
				}
			}
		}
	})
	if !renaming {
		target := p.activeTargetFor(m, sounds)
		card.OnPointer(func(e ui.PointerEvent) {
			if e.Kind != ui.PointerPress || e.Clicks != 2 {
				return
			}
			p.assetID = id
			p.place(id, target, p.playhead)
		})
		card.OnClick(viewAction(func() {
			a.selectAndPreviewAsset(id, m, sounds)
		}))
		if tip := a.assetHoverDetail(id, m); tip != "" {
			card.Tooltip(tip)
		}
		a.attachAssetContextMenu(card, id, m, sounds)
	}
}

func (a *NativeApp) binListRow(look studio, id string, m *studioAsset, sounds bool, thumbW float32) {
	p := &a.production

	name := p.assetName(id)
	chosen := id == p.assetID
	renaming := p.renamingAsset == id
	row := ui.Row().Style(style.Gap(em(10)), style.Padding(em(6), em(8)), style.Radius(em(8)), style.Align(style.Center), style.MinWidth(0))
	if !renaming {
		row.Role(ui.RoleButton).Label(name).Focusable().Style(style.Cursor(style.CursorPointer)).Drag(binItem{id: id})
	}
	hovered := ui.NewSignal(false)
	row.OnHover(hovered.Set)
	if chosen {
		row.Style(style.Background(look.rowSelected))
	} else {
		row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}
	thumbH := max(em(28), thumbW*9/16)
	used := p.assetUsageCount(id)
	row.Children(func() {
		ui.Box().Style(style.Width(thumbW), style.Height(thumbH), style.Radius(em(6)), style.Overflow(style.Clip), style.Background(style.RGB(0, 0, 0)), style.NoShrink(true)).Children(func() {
			a.renderAssetThumbnail(row, id, m, sounds, false, false, nil, thumbW)
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(em(2))).Children(func() {
			if renaming {
				a.renderInlineRenameRow()
			} else {
				ui.Row().Style(style.Gap(em(6)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					elidedText(name).Style(style.FontWeight(500), style.Grow(1), style.MinWidth(0))
					if used > 0 {
						badge := locales.StudioUsedBadge()
						if used > 1 {
							badge = locales.StudioUsedCount(used)
						}
						metaPill(badge, pillSuccess)
					}
				})
				if meta := assetDetailMeta(m); meta != "" {
					elidedText(meta).Style(style.FontSize(em(captionSize)), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.MinWidth(0))
				}
			}
		})
		if !renaming {
			target := p.activeTargetFor(m, sounds)
			if len(p.placementTracks(m, target)) > 0 {
				tip := locales.StudioQuickPlace(targetShortName(target, m))
				svgToolIcon(tip, lucide.Plus(), em(24)).Hidden(func() bool { return !hovered.Get() && !chosen }).Style(style.NoShrink(true)).
					OnClick(viewAction(func() {
						p.assetID = id
						p.place(id, target, p.playhead)
					}))
			}
		}
	})
	if !renaming {
		target := p.activeTargetFor(m, sounds)
		row.OnPointer(func(e ui.PointerEvent) {
			if e.Kind != ui.PointerPress || e.Clicks != 2 {
				return
			}
			p.assetID = id
			p.place(id, target, p.playhead)
		})
		row.OnClick(viewAction(func() {
			a.selectAndPreviewAsset(id, m, sounds)
		}))
		if m != nil && m.err != "" {
			row.Tooltip(m.err)
		}
		a.attachAssetContextMenu(row, id, m, sounds)
	}
}

func (a *NativeApp) binPlacementDock(look studio, sounds bool) {
	p := &a.production

	m := p.assets[p.assetID]
	if m == nil {
		return
	}
	isAudioOnly := sounds || (m.audio && !m.video)
	ui.Column().Style(style.NoShrink(true), style.Padding(em(10), em(12)), style.Gap(em(6)), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(em(6)), style.MinWidth(0)).Children(func() {
			elidedText(p.assetName(p.assetID)).Style(style.FontSize(em(captionSize)), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
			if m.hasSubclip() {
				span := timeline.Clock(time.Duration(m.markIn)*time.Millisecond) + "–" + timeline.Clock(time.Duration(m.effectiveOut())*time.Millisecond)
				metaPill(locales.StudioSubclipRange(span), pillAccent)
			}
			if p.renamingAsset != p.assetID {
				svgToolIcon(locales.StudioRenameAsset(), lucide.Pencil(), em(22)).Style(style.NoShrink(true)).
					Tooltip(tooltipWithShortcut(locales.StudioRenameAsset(), "F2")).
					OnClick(viewAction(func() { a.beginRenameAsset(p.assetID) }))
			}
			infoHint(locales.StudioPlaceGuide())
		})

		var activeTarget int
		var roleText string
		var roleColor style.Color
		if isAudioOnly {
			labels := strings.Split(locales.StudioAudioTargets(), "|")
			dots := []style.Color{look.trackAmber, look.trackTeal}
			if p.audioTrack < 0 || p.audioTrack >= len(labels) {
				p.audioTrack = 0
			}
			trackTargetPicker(&p.audioTrack, dots, labels...).Label(locales.StudioPlaceOn())
			if p.audioTrack == 1 {
				activeTarget, roleText, roleColor = 3, locales.StudioRoleVoiceTrack(), look.trackTeal
			} else {
				activeTarget, roleText, roleColor = 2, locales.StudioRoleMusic(), look.trackAmber
			}
		} else {
			allLabels := strings.Split(locales.StudioVideoTargets(), "|")
			labels := allLabels
			dots := []style.Color{look.trackSteel, look.trackViolet, look.trackAmber}
			if !m.audio && len(labels) > 2 {
				labels = labels[:2]
				dots = dots[:2]
				if p.track >= 2 {
					p.track = 0
				}
			}
			if p.track < 0 || p.track >= len(labels) {
				p.track = 0
			}
			trackTargetPicker(&p.track, dots, labels...).Label(locales.StudioPlaceOn())
			activeTarget = p.track
			switch p.track {
			case 1:
				roleText, roleColor = locales.StudioRoleOverlay(), look.trackViolet
			case 2:
				roleText, roleColor = locales.StudioRoleExtractAudio(), look.trackAmber
			default:
				roleText, roleColor = locales.StudioRoleMain(), look.trackSteel
			}
		}

		ui.Row().Style(style.Gap(em(6)), style.Align(style.Center), style.MinHeight(em(18)), style.MinWidth(0)).Children(func() {
			ui.Box().Style(style.Width(em(6)), style.Height(em(6)), style.Radius(em(3)), style.Background(roleColor), style.NoShrink(true))
			elidedText(roleText).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
		})

		dest, appended, canPlace := p.placementPreview(m, activeTarget, p.playhead)
		tName := targetShortName(activeTarget, m)
		btnLabel := locales.StudioQuickPlace(tName)
		if canPlace {
			stampText := timeline.Clock(dest)
			if appended {
				btnLabel = locales.StudioAppendAt(tName, stampText)
			} else {
				btnLabel = locales.StudioPlaceAt(tName, stampText)
			}
		}
		ui.Row().Style(style.Gap(em(6)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			lobeAction.Button("", lobeAction.ButtonProps{Variant: lobeAction.Default}).
				Label(locales.StudioPlace()).Tooltip(tooltipWithShortcut(btnLabel, "E")).
				Style(style.Grow(1)).Style(style.MinWidth(0)).Disabled(!canPlace).
				OnClick(viewAction(func() { p.place(p.assetID, activeTarget, p.playhead) })).
				Children(func() {
					ui.Icon(lucide.Plus()).Style(style.Width(em(15)), style.Height(em(15)), style.NoShrink(true)).Label(locales.A11yIconOf(locales.StudioPlace()))
					elidedText(btnLabel).Style(style.FontWeight(500), style.MinWidth(0))
				})
			svgToolIcon(locales.StudioAppendEnd(), lucide.ListEnd(), em(28)).Style(style.NoShrink(true)).
				Tooltip(tooltipWithShortcut(locales.StudioAppendEnd(), "Shift+E")).
				Disabled(!canPlace).
				OnClick(viewAction(func() { p.place(p.assetID, activeTarget, -1) }))
		})
	})
}
