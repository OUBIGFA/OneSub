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
	"github.com/egoist/mygo/ui"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/action"
	lobeField "github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	lobeOverlay "github.com/lobehub/lobe-mygo/pkg/overlay"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

func clampF32(v, lo, hi float32) float32 {
	return min(hi, max(lo, v))
}

func svgToolIcon(c *ui.Context, label string, svg *ui.SVG, size float32) ui.Element {
	return lobeAction.ActionIcon(c, svg, lobeAction.ActionIconProps{
		Size:      lobeTheme.Middle,
		IconLabel: locales.A11yIconOf(label),
	}).Label(label).Tooltip(label).Size(size, size)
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
	used := 0
	for _, cl := range p.clips {
		if cl.Input == idx {
			used++
		}
	}
	// Count a linked V1+A1 pair placed together at identical Start/Length as 1 logical use,
	// or count distinct start positions so V1+A1 linked edits read naturally as "1x" rather than "2x".
	if used <= 1 {
		return used
	}
	type spanKey struct{ start, length time.Duration }
	seen := map[spanKey]bool{}
	distinct := 0
	for _, cl := range p.clips {
		if cl.Input == idx {
			k := spanKey{cl.Start, cl.Length}
			if !seen[k] {
				seen[k] = true
				distinct++
			}
		}
	}
	return max(1, distinct)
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
func binCardWidth(c *ui.Context, viewMode int, zoom float64, availW float32) float32 {
	z := float32(min(1.0, max(0.0, zoom)))
	if viewMode == 1 {
		// Small thumbnails: compact 62..126 DIP range, fitting 3-5 per row.
		hi := min(em(c, 126), max(em(c, 74), (availW-em(c, 12))/2))
		lo := min(hi, em(c, 62))
		return lo + z*(hi-lo)
	}
	// Large thumbnails: spacious 136..max(availW, 136) DIP range with rich metadata.
	hi := max(em(c, 160), min(availW, em(c, 320)))
	lo := min(hi, em(c, 136))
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

func (a *NativeApp) sourceSubclipTools(c *ui.Context, m *studioAsset, pos time.Duration, disabled bool) {
	p := &a.production
	id := a.activeSourceID()
	inBtn := svgToolIcon(c, locales.StudioMarkSourceIn(), lucide.ArrowLeftToLine(), em(c, 28)).
		Tooltip(tooltipWithShortcut(locales.StudioMarkSourceIn(), "I")).Disabled(disabled).
		OnClick(func() { a.setSourceMark(true, pos) })
	outBtn := svgToolIcon(c, locales.StudioMarkSourceOut(), lucide.ArrowRightToLine(), em(c, 28)).
		Tooltip(tooltipWithShortcut(locales.StudioMarkSourceOut(), "O")).Disabled(disabled).
		OnClick(func() { a.setSourceMark(false, pos) })
	if m.markIn > 0 {
		inBtn.Background(studioColors(c).selected).TextColor(navigationInk(c.Theme()))
	}
	if m.markOut > 0 && m.markOut < m.length {
		outBtn.Background(studioColors(c).selected).TextColor(navigationInk(c.Theme()))
	}
	if m.hasSubclip() {
		svgToolIcon(c, locales.StudioClearSourceRange(), lucide.X(), em(c, 28)).
			Tooltip(tooltipWithShortcut(locales.StudioClearSourceRange(), "Alt+X")).
			OnClick(func() { m.markIn, m.markOut = 0, 0 })
	}
	if id != "" {
		target := p.activeTargetFor(m, p.libraryTab == 1)
		svgToolIcon(c, locales.StudioPlace(), lucide.Plus(), em(c, 28)).
			Tooltip(tooltipWithShortcut(locales.StudioQuickPlace(targetShortName(target, m)), "E")).
			Disabled(a.busy || len(placeTracks(m, target)) == 0).
			OnClick(func() {
				p.assetID = id
				p.place(id, target, p.playhead)
			})
	}
}

func (a *NativeApp) sourceKeys(c *ui.Context) {
	p := &a.production
	if a.studioPage != 1 || a.busy || c.FocusTakesText() || c.ShortcutRepeated() || p.timelineHovered || p.monitorMode != 1 || p.splitMonitor {
		return
	}
	m := a.activeSourceAsset()
	if m == nil || m.length <= 0 {
		return
	}
	_, pos, ok := a.sourceFrame()
	if !ok {
		return
	}
	switch {
	case c.Shortcut(0, ui.KeyI):
		a.setSourceMark(true, pos)
	case c.Shortcut(0, ui.KeyO):
		a.setSourceMark(false, pos)
	case c.Shortcut(ui.Alt, ui.KeyX):
		m.markIn, m.markOut = 0, 0
	}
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
	if a.busy {
		return
	}
	probe := a.probe
	a.run(locales.StudioImportFolder(), func(ctx context.Context) (func(), error) {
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
	if a.busy || len(dropped) == 0 {
		return
	}
	probe := a.probe
	a.run(locales.StudioImportMedia(), func(ctx context.Context) (func(), error) {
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
	if a.busy || id == "" {
		return
	}
	probe := a.probe
	a.run(locales.StudioReplaceMedia(), func(ctx context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.StudioReplaceMedia()})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		info, err := media.Probe(ctx, probe, paths[0])
		if err != nil {
			return nil, err
		}
		return func() {
			p := &a.production
			n := p.node(id)
			if n == nil {
				return
			}
			p.pushNodeEdit(locales.StudioReplaceMedia())
			n.Path = paths[0]
			p.recordAsset(id, paths[0], info)
			m := p.assets[id]
			a.loadStrip(id, m)
			if seq := p.node(p.sequence); seq != nil {
				if inputIdx := slices.Index(seq.Inputs, id); inputIdx >= 0 && m.length > 0 {
					srcDur := time.Duration(m.length) * time.Millisecond
					for i := range p.clips {
						cl := &p.clips[i]
						if cl.Input != inputIdx {
							continue
						}
						cl.Source = srcDur
						if cl.In >= srcDur {
							cl.In = 0
						}
						if !cl.Freeze && cl.In+cl.Length > srcDur {
							cl.Length = max(100*time.Millisecond, srcDur-cl.In)
						}
					}
					p.noteEdit("")
					p.commitSequence()
				}
			}
			p.updateClipSources()
			p.invalidateSequence()
			if p.monitorID == id {
				a.showStudioMedia(id, m.path, m.info)
			}
			a.syncProgram()
		}, nil
	})
}

func (a *NativeApp) removeStudioAsset(id string) {
	p := &a.production
	if a.busy || id == "" {
		return
	}
	seq := p.node(p.sequence)
	if seq == nil {
		return
	}
	if p.renamingAsset == id {
		a.cancelRenameAsset()
	}
	p.pushNodeEdit(locales.StudioRemoveFromBin())
	if inputIdx := slices.Index(seq.Inputs, id); inputIdx >= 0 {
		p.clips = slices.DeleteFunc(p.clips, func(cl timeline.Clip) bool { return cl.Input == inputIdx })
		for i := range p.clips {
			if p.clips[i].Input > inputIdx {
				p.clips[i].Input--
			}
		}
		seq.Inputs = slices.Delete(seq.Inputs, inputIdx, inputIdx+1)
		var updatedClips []sequenceClip
		for _, cl := range seq.Clips {
			if cl.Source == inputIdx {
				continue
			}
			if cl.Source > inputIdx {
				cl.Source--
			}
			updatedClips = append(updatedClips, cl)
		}
		seq.Clips = updatedClips
	}
	p.graph.Nodes = slices.DeleteFunc(p.graph.Nodes, func(n flowNode) bool { return n.Kind == "media" && n.ID == id })
	delete(p.assets, id)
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

func (a *NativeApp) attachAssetContextMenu(c *ui.Context, target ui.Element, id string, m *studioAsset, sounds bool) {
	p := &a.production
	chosen := lobeOverlay.ContextMenu(c, target, lobeOverlay.DropdownMenuProps{
		ItemsFunc: func() []lobeOverlay.MenuItem {
			var items []lobeOverlay.MenuItem
			items = append(items, lobeOverlay.MenuItem{
				Key:      "preview",
				Label:    locales.StudioOpenInSource(),
				Icon:     lucide.Play(),
				Disabled: m == nil || m.length <= 0,
			})
			if m != nil && m.video {
				vNames := strings.Split(locales.StudioVideoTargets(), "|")
				items = append(items,
					lobeOverlay.MenuItem{Key: "place-0", Label: locales.StudioQuickPlace(vNames[0]), Icon: lucide.Plus(), Extra: "E", Disabled: a.busy || len(placeTracks(m, 0)) == 0},
					lobeOverlay.MenuItem{Key: "place-1", Label: locales.StudioQuickPlace(vNames[1]), Icon: lucide.Plus(), Disabled: a.busy || len(placeTracks(m, 1)) == 0},
				)
				if m.audio && len(vNames) > 2 {
					items = append(items, lobeOverlay.MenuItem{Key: "place-2", Label: locales.StudioQuickPlace(vNames[2]), Icon: lucide.Plus(), Disabled: a.busy || len(placeTracks(m, 2)) == 0})
				}
			} else if m != nil && m.audio {
				aNames := strings.Split(locales.StudioAudioTargets(), "|")
				items = append(items,
					lobeOverlay.MenuItem{Key: "place-2", Label: locales.StudioQuickPlace(aNames[0]), Icon: lucide.Plus(), Extra: "E", Disabled: a.busy || len(placeTracks(m, 2)) == 0},
					lobeOverlay.MenuItem{Key: "place-3", Label: locales.StudioQuickPlace(aNames[1]), Icon: lucide.Plus(), Disabled: a.busy || len(placeTracks(m, 3)) == 0},
				)
			}
			items = append(items,
				lobeOverlay.MenuItem{Key: "append", Label: locales.StudioAppendEnd(), Icon: lucide.ListEnd(), Extra: "Shift+E", Disabled: a.busy || m == nil || m.length <= 0},
				lobeOverlay.MenuItem{Divider: true},
				lobeOverlay.MenuItem{Key: "rename", Label: locales.StudioRenameAsset(), Icon: lucide.Pencil(), Extra: "F2", Disabled: a.busy},
				lobeOverlay.MenuItem{Key: "replace", Label: locales.StudioReplaceMedia(), Icon: lucide.RefreshCw(), Disabled: a.busy},
				lobeOverlay.MenuItem{Key: "reveal", Label: locales.StudioRevealInExplorer(), Icon: lucide.ExternalLink(), Disabled: m == nil || m.path == ""},
				lobeOverlay.MenuItem{Divider: true},
				lobeOverlay.MenuItem{Key: "remove", Label: locales.StudioRemoveFromBin(), Icon: lucide.Trash2(), Danger: true, Disabled: a.busy},
			)
			return items
		},
	})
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
}

// mediaBin is the Edit workspace's media/audio pool, supporting free preview
// scaling, Large/Small/List views, hover scrubbing, search/sort/filter, inline
// rename, context actions and a self-explanatory track placement dock.
func (a *NativeApp) mediaBin(c *ui.Context, look studio, sounds bool, panelW float32) {
	p := &a.production
	t := c.Theme()
	var allIDs []string
	for _, n := range p.graph.Nodes {
		if m := p.assets[n.ID]; m != nil && (m.length == 0 || sounds == (m.audio && !m.video)) {
			allIDs = append(allIDs, n.ID)
		}
	}
	if p.assetID == "" || !slices.Contains(allIDs, p.assetID) {
		if len(allIDs) > 0 {
			p.assetID = allIDs[0]
		}
	}
	if !a.busy && !c.FocusTakesText() && !c.ShortcutRepeated() && p.assetID != "" && slices.Contains(allIDs, p.assetID) {
		if c.Shortcut(0, ui.KeyF2) {
			a.beginRenameAsset(p.assetID)
		}
	}
	importLabel, importAction := locales.StudioImportMedia(), a.importAssets
	if sounds {
		importLabel, importAction = locales.StudioImportMusic(), a.addMusic
	}
	filteredIDs := a.filterAndSortBinIDs(allIDs)
	viewMode := min(2, max(0, a.settings.StudioBinView))
	zoom := a.binZoom()

	root := ui.Column(c).Grow(1).MinHeight(0).MinWidth(0)
	if root.FileDragOver() && !a.busy {
		root.Border(2, t.Accent)
	}
	if dropped := root.DroppedFiles(); len(dropped) > 0 && !a.busy {
		a.importDroppedStudioMedia(dropped, sounds)
	}

	root.Children(func() {
		// Row 1: Search + Sort/Filter menu + Import folder + Import files.
		ui.Row(c).Shrink(0).Padding(em(c, 10), em(c, 12), 0, em(c, 12)).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
			searchPlaceholder := locales.StudioSearchMedia()
			if panelW < em(c, 296) {
				searchPlaceholder = locales.ListSearch()
			}
			lobeField.SearchBar(c, &p.binQuery, lobeField.SearchBarProps{
				Variant:     lobeField.InputOutlined,
				Placeholder: searchPlaceholder,
				ClearLabel:  locales.StudioClearSearch(),
				Frame:       func(r ui.Element) { r.Grow(1).MinWidth(0) },
			})
			sortKey := a.settings.StudioBinSort
			if sortKey == "" {
				sortKey = "order"
			}
			sortChosen := lobeOverlay.DropdownMenu(c, &p.binSortOpen, lobeOverlay.DropdownMenuProps{
				ItemsFunc: func() []lobeOverlay.MenuItem {
					return []lobeOverlay.MenuItem{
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
				btn := lobeAction.StyleActionIcon(c, tr, lucide.ArrowUpDown(), lobeAction.ActionIconProps{
					Size:      lobeTheme.Middle,
					IconLabel: locales.A11yIconOf(locales.StudioSortAndFilter()),
				}).Label(locales.StudioSortAndFilter()).Tooltip(locales.StudioSortAndFilter()).Size(em(c, 32), em(c, 32)).Shrink(0)
				if p.binFilter != 0 || sortKey != "order" || a.settings.StudioBinDesc {
					btn.Background(look.selected).TextColor(navigationInk(t))
				}
			})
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
			svgToolIcon(c, locales.StudioImportFolder(), lucide.FolderInput(), em(c, 32)).Shrink(0).Disabled(a.busy).OnClick(func() { a.importMediaFolder(sounds) })
			if panelW >= em(c, 350) {
				iconButton(c, importLabel, "folder-open").Shrink(0).Disabled(a.busy).OnClick(importAction)
			} else {
				toolIcon(c, importLabel, "folder-open").Size(em(c, 32), em(c, 32)).Shrink(0).Disabled(a.busy).OnClick(importAction)
			}
		})

		// Row 2: View modes (Large / Small / Details List) + Free Zoom Slider + Count.
		ui.Row(c).Shrink(0).Padding(em(c, 6), em(c, 12), em(c, 8), em(c, 12)).Gap(em(c, 8)).AlignItems(ui.Center).InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
			toolGroup(c, func() {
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
					b := svgToolIcon(c.Key(v.mode), v.label, v.svg, em(c, 24)).OnClick(func() {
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
					})
					if viewMode == v.mode {
						b.Background(look.selected).TextColor(navigationInk(t))
					}
				}
			})
			z := zoom
			if lobeSlider(c, &z, 0.02, 1.0).Grow(1).MinWidth(em(c, 44)).Label(locales.StudioBinZoom()).Tooltip(locales.StudioBinZoomHint()).Changed() {
				a.setBinZoom(z, c.Now())
				zoom = z
			}
			countLabel := locales.StudioItems(len(allIDs))
			if len(filteredIDs) != len(allIDs) {
				countLabel = locales.StudioFilteredItems(len(filteredIDs), len(allIDs))
			}
			muted(c, countLabel).FontSize(em(c, captionSize)).FontFeatures("tnum").SingleLine().Shrink(0)
		})

		if len(allIDs) == 0 {
			ui.Column(c).Grow(1).Center().Gap(em(c, 12)).Padding(em(c, 16)).Children(func() {
				glyph, text := "file-video", locales.StudioEmpty()
				if sounds {
					glyph, text = "music", locales.StudioNoAudio()
				}
				icon(c, glyph).Size(em(c, 28), em(c, 28)).TextColor(t.TextMuted)
				muted(c, text).TextAlign(ui.Center).Wrap()
				iconButton(c, importLabel, "folder-open").Disabled(a.busy).OnClick(importAction)
			})
			return
		}

		if len(filteredIDs) == 0 {
			ui.Column(c).Grow(1).Center().Gap(em(c, 10)).Padding(em(c, 16)).Children(func() {
				icon(c, "text-search").Size(em(c, 26), em(c, 26)).TextColor(t.TextMuted)
				muted(c, locales.StudioNoMatchingMedia()).TextAlign(ui.Center).Wrap()
				lobeButton(c, locales.StudioResetFilter()).OnClick(func() {
					p.binQuery = ""
					p.binFilter = 0
				})
			})
		} else {
			sc := ui.Scroll(c).Grow(1).MinHeight(0)
			sc.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputScroll && ev.Mods&(ui.Cmd|ui.Alt) != 0 {
					a.setBinZoom(zoom-float64(ev.DY)/600, c.Now())
					return true
				}
				return false
			})
			availW := max(em(c, 120), panelW-em(c, 24)-scrollbarLane(c))
			sc.Children(func() {
				if viewMode == 2 {
					thumbW := em(c, 42+float32(zoom)*40)
					ui.Column(c).Padding(em(c, 8), em(c, 8)+scrollbarLane(c), em(c, 10), em(c, 8)).Gap(em(c, 3)).Children(func() {
						for _, id := range filteredIDs {
							a.binListRow(c.Key(id), look, id, p.assets[id], sounds, thumbW)
						}
					})
					return
				}
				gap := em(c, 8)
				if viewMode == 1 {
					gap = em(c, 6)
				}
				cardW := min(availW, binCardWidth(c, viewMode, zoom, availW))
				ui.Row(c).Wrap().Gap(gap).AlignItems(ui.Start).Padding(em(c, 8), em(c, 10)+scrollbarLane(c), em(c, 10), em(c, 10)).Children(func() {
					for _, id := range filteredIDs {
						a.binGridCard(c.Key(id), look, id, p.assets[id], sounds, viewMode == 0, cardW)
					}
				})
			})
		}

		a.binPlacementDock(c, look, sounds)
	})
}

func (a *NativeApp) renderAssetThumbnail(c *ui.Context, owner ui.Element, id string, m *studioAsset, sounds, showOverlayBadges, showDetailBadges, showQuickAdd bool, thumbW float32) {
	p := &a.production
	t := c.Theme()
	face := ui.Box(c).Fill().Clip()
	scrubIdx := 0
	scrubFrac := float32(-1)
	if len(m.frames) > 1 && thumbW > 4 && face.Hovered() && !owner.Dragging() {
		pointerX, pointerY, _ := owner.PointerPosition()
		if localX, _, ok := face.WindowToLocal(owner.LocalToWindow(pointerX, pointerY)); ok {
			scrubFrac = clampF32(localX/thumbW, 0, 1)
			scrubIdx = min(len(m.frames)-1, int(scrubFrac*float32(len(m.frames))))
		}
	}
	used := p.assetUsageCount(id)
	face.Children(func() {
		switch {
		case len(m.frames) > 0:
			ui.Image(c, m.frames[scrubIdx]).Fill().Fit(ui.Cover)
		case m.wave != nil:
			ui.Image(c, m.wave).Fill().Fit(ui.FillBox)
		default:
			glyph := "file-video"
			if sounds {
				glyph = "music"
			}
			ui.Column(c).Fill().Center().Children(func() { icon(c, glyph).TextColor(ui.RGB(160, 164, 176)) })
		}
		if showOverlayBadges && used > 0 && thumbW >= em(c, 64) {
			badge := locales.StudioUsedBadge()
			if used > 1 && showDetailBadges {
				badge = locales.StudioUsedCount(used)
			}
			ui.Text(c, badge).FontSize(em(c, 10)).FontWeight(600).FontFeatures("tnum").TextColor(ui.Hex("#2FD1B0")).
				Background(ui.Hex("#0B0D12").Alpha(0.84)).Padding(em(c, 1.5), em(c, 5)).Radius(em(c, 4)).
				Absolute().Left(em(c, 5)).Top(em(c, 5)).SingleLine().IgnoreInput(true)
		}
		if showOverlayBadges && showDetailBadges && thumbW >= em(c, 124) {
			if w, h := assetResolutionPixels(m); w > 0 && h > 0 {
				resTag := fmt.Sprintf("%dp", min(w, h))
				if max(w, h) >= 3840 {
					resTag = "4K"
				}
				ui.Text(c, resTag).Font(monoFont).FontSize(em(c, 10)).FontFeatures("tnum").TextColor(ui.Hex("#D8DCE6")).
					Background(ui.Hex("#0B0D12").Alpha(0.76)).Padding(em(c, 1.5), em(c, 5)).Radius(em(c, 4)).
					Absolute().Left(em(c, 5)).Bottom(em(c, 5)).SingleLine().IgnoreInput(true)
			}
		}
		if showOverlayBadges && m.length > 0 && thumbW >= em(c, 56) {
			dur := m.length
			if m.hasSubclip() {
				dur = m.effectiveOut() - m.markIn
			}
			ui.Text(c, timeline.Clock(time.Duration(dur)*time.Millisecond)).Font(monoFont).FontSize(em(c, 10.5)).FontFeatures("tnum").TextColor(ui.Hex("#F0F2F5")).
				Background(ui.Hex("#0B0D12").Alpha(0.82)).Padding(em(c, 1.5), em(c, 5)).Radius(em(c, 4)).
				Absolute().Right(em(c, 5)).Bottom(em(c, 5)).SingleLine().IgnoreInput(true)
		}
		if showQuickAdd && !a.busy && m.length > 0 && thumbW >= em(c, 72) {
			target := p.activeTargetFor(m, sounds)
			if len(placeTracks(m, target)) > 0 {
				tip := locales.StudioQuickPlace(targetShortName(target, m))
				addBtn := ui.ButtonBase(c.Key("qa-"+id)).Absolute().Right(em(c, 5)).Top(em(c, 5)).Size(em(c, 24), em(c, 24)).
					Radius(em(c, 6)).Center().Cursor(ui.CursorPointer).Label(tip).Tooltip(tip).
					Background(ui.Hex("#0B0D12").Alpha(0.84)).Border(1, ui.Hex("#FFFFFF").Alpha(0.22)).
					OnClick(func() {
						p.assetID = id
						p.place(id, target, p.playhead)
					})
				ink := ui.Hex("#FFFFFF")
				if addBtn.Hovered() {
					addBtn.Background(t.Accent).Border(1, t.Accent)
					ink = t.AccentText
				}
				addBtn.Children(func() {
					ui.Icon(c, lucide.Plus()).Size(em(c, 14), em(c, 14)).TextColor(ink).Label(locales.A11yIconOf(tip))
				})
			}
		}
	})
	if scrubFrac >= 0 || m.hasSubclip() {
		hasSub := m.hasSubclip() && m.length > 0
		inF, outF := float32(0), float32(0)
		if hasSub {
			inF = float32(m.markIn) / float32(m.length)
			outF = float32(m.effectiveOut()) / float32(m.length)
		}
		accent := t.Accent
		face.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			if hasSub && outF > inF {
				pt.Fill(ui.Rect{X: r.X + inF*r.W, Y: r.Y, W: max(3, (outF-inF)*r.W), H: 3}, accent, 0)
			}
			if scrubFrac >= 0 {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2.5, W: r.W, H: 2.5}, ui.RGB(0, 0, 0).Alpha(0.55), 0)
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2.5, W: scrubFrac * r.W, H: 2.5}, accent, 0)
			}
		})
	}
}

func (a *NativeApp) renderInlineRenameRow(c *ui.Context) {
	p := &a.production
	ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).MinWidth(0).Children(func() {
		inp := lobeTextInput(c, &p.renameDraft).Grow(1).MinWidth(0).Label(locales.StudioRenameAsset())
		if p.renameFocus {
			inp.Focus()
			p.renameFocus = false
		}
		if inp.Shortcut(0, ui.KeyEnter) {
			a.commitRenameAsset()
			return
		}
		if inp.Shortcut(0, ui.KeyEscape) {
			a.cancelRenameAsset()
			return
		}
		svgToolIcon(c, locales.StudioConfirmRename(), lucide.Check(), em(c, 26)).Shrink(0).OnClick(a.commitRenameAsset)
		svgToolIcon(c, locales.StudioCancelRename(), lucide.X(), em(c, 26)).Shrink(0).OnClick(a.cancelRenameAsset)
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

func (a *NativeApp) binGridCard(c *ui.Context, look studio, id string, m *studioAsset, sounds, large bool, cardW float32) {
	p := &a.production
	t := c.Theme()
	name := p.assetName(id)
	chosen := id == p.assetID
	renaming := p.renamingAsset == id
	pad := em(c, 4)
	gap := em(c, 4)
	if !large {
		pad = em(c, 2.5)
		gap = em(c, 3)
	}
	card := ui.Column(c).Width(cardW).Shrink(0).Gap(gap).Padding(pad).Radius(em(c, 7)).MinWidth(0)
	if !renaming {
		card.Role(ui.RoleButton).Label(name).Focusable().Cursor(ui.CursorPointer).Drag(binItem{id})
	}
	hovered := card.Hovered()
	switch {
	case chosen:
		card.Background(look.rowSelected).Border(1.5, t.Accent)
	case hovered:
		card.Background(t.SurfaceHover).Border(1.5, ui.Transparent)
	default:
		card.Border(1.5, ui.Transparent)
	}
	thumbW := max(em(c, 48), cardW-2*pad)
	thumbH := max(em(c, 28), thumbW*9/16)
	card.Children(func() {
		ui.Box(c).Width(thumbW).Height(thumbH).Radius(em(c, 5)).Clip().Background(ui.RGB(0, 0, 0)).Children(func() {
			a.renderAssetThumbnail(c, card, id, m, sounds, true, large, hovered || chosen, thumbW)
		})
		if renaming {
			a.renderInlineRenameRow(c)
		} else {
			titleSize := em(c, captionSize)
			if !large {
				titleSize = em(c, 11)
			}
			elidedText(c, name).FontSize(titleSize).FontWeight(500).MinWidth(0)
			if large {
				if meta := assetSummaryMeta(m); meta != "" {
					elidedText(c, meta).Font(monoFont).FontSize(em(c, 10.5)).FontFeatures("tnum").TextColor(t.TextMuted).MinWidth(0)
				}
			}
		}
	})
	if !renaming {
		target := p.activeTargetFor(m, sounds)
		if card.DoubleClicked() && !a.busy {
			p.assetID = id
			p.place(id, target, p.playhead)
		} else if card.Clicked() {
			a.selectAndPreviewAsset(id, m, sounds)
		}
		if tip := a.assetHoverDetail(id, m); tip != "" {
			card.Tooltip(tip)
		}
		a.attachAssetContextMenu(c, card, id, m, sounds)
	}
}

func (a *NativeApp) binListRow(c *ui.Context, look studio, id string, m *studioAsset, sounds bool, thumbW float32) {
	p := &a.production
	t := c.Theme()
	name := p.assetName(id)
	chosen := id == p.assetID
	renaming := p.renamingAsset == id
	row := ui.Row(c).Gap(em(c, 10)).Padding(em(c, 6), em(c, 8)).Radius(em(c, 8)).AlignItems(ui.Center).MinWidth(0)
	if !renaming {
		row.Role(ui.RoleButton).Label(name).Focusable().Cursor(ui.CursorPointer).Drag(binItem{id})
	}
	hovered := row.Hovered()
	switch {
	case chosen:
		row.Background(look.rowSelected)
	case hovered:
		row.Background(t.SurfaceHover)
	}
	thumbH := max(em(c, 28), thumbW*9/16)
	used := p.assetUsageCount(id)
	row.Children(func() {
		ui.Box(c).Size(thumbW, thumbH).Radius(em(c, 6)).Clip().Background(ui.RGB(0, 0, 0)).Shrink(0).Children(func() {
			a.renderAssetThumbnail(c, row, id, m, sounds, false, false, false, thumbW)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 2)).Children(func() {
			if renaming {
				a.renderInlineRenameRow(c)
			} else {
				ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).MinWidth(0).Children(func() {
					elidedText(c, name).FontWeight(500).Grow(1).MinWidth(0)
					if used > 0 {
						badge := locales.StudioUsedBadge()
						if used > 1 {
							badge = locales.StudioUsedCount(used)
						}
						metaPill(c, badge, pillSuccess)
					}
				})
				if meta := assetDetailMeta(m); meta != "" {
					elidedText(c, meta).FontSize(em(c, captionSize)).FontFeatures("tnum").TextColor(t.TextMuted).MinWidth(0)
				}
			}
		})
		if !renaming && (hovered || chosen) && !a.busy {
			target := p.activeTargetFor(m, sounds)
			if len(placeTracks(m, target)) > 0 {
				tip := locales.StudioQuickPlace(targetShortName(target, m))
				svgToolIcon(c.Key("add-"+id), tip, lucide.Plus(), em(c, 24)).Shrink(0).
					OnClick(func() {
						p.assetID = id
						p.place(id, target, p.playhead)
					})
			}
		}
	})
	if !renaming {
		target := p.activeTargetFor(m, sounds)
		if row.DoubleClicked() && !a.busy {
			p.assetID = id
			p.place(id, target, p.playhead)
		} else if row.Clicked() {
			a.selectAndPreviewAsset(id, m, sounds)
		}
		if m != nil && m.err != "" {
			row.Tooltip(m.err)
		}
		a.attachAssetContextMenu(c, row, id, m, sounds)
	}
}

func (a *NativeApp) binPlacementDock(c *ui.Context, look studio, sounds bool) {
	p := &a.production
	t := c.Theme()
	m := p.assets[p.assetID]
	if m == nil {
		return
	}
	isAudioOnly := sounds || (m.audio && !m.video)
	ui.Column(c).Shrink(0).Padding(em(c, 10), em(c, 12)).Gap(em(c, 6)).InsetShadow(0, 1, 0, 0, look.hairline).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(em(c, 6)).MinWidth(0).Children(func() {
			elidedText(c, p.assetName(p.assetID)).FontSize(em(c, captionSize)).FontWeight(600).Grow(1).MinWidth(0)
			if m.hasSubclip() {
				span := timeline.Clock(time.Duration(m.markIn)*time.Millisecond) + "–" + timeline.Clock(time.Duration(m.effectiveOut())*time.Millisecond)
				metaPill(c, locales.StudioSubclipRange(span), pillAccent)
			}
			if p.renamingAsset != p.assetID && !a.busy {
				svgToolIcon(c, locales.StudioRenameAsset(), lucide.Pencil(), em(c, 22)).Shrink(0).
					Tooltip(tooltipWithShortcut(locales.StudioRenameAsset(), "F2")).
					OnClick(func() { a.beginRenameAsset(p.assetID) })
			}
			infoHint(c, locales.StudioPlaceGuide())
		})

		var activeTarget int
		var roleText string
		var roleColor ui.Color
		if isAudioOnly {
			labels := strings.Split(locales.StudioAudioTargets(), "|")
			dots := []ui.Color{look.trackAmber, look.trackTeal}
			if p.audioTrack < 0 || p.audioTrack >= len(labels) {
				p.audioTrack = 0
			}
			trackTargetPicker(c, &p.audioTrack, dots, labels...).Label(locales.StudioPlaceOn())
			if p.audioTrack == 1 {
				activeTarget, roleText, roleColor = 3, locales.StudioRoleVoiceTrack(), look.trackTeal
			} else {
				activeTarget, roleText, roleColor = 2, locales.StudioRoleMusic(), look.trackAmber
			}
		} else {
			allLabels := strings.Split(locales.StudioVideoTargets(), "|")
			labels := allLabels
			dots := []ui.Color{look.trackSteel, look.trackViolet, look.trackAmber}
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
			trackTargetPicker(c, &p.track, dots, labels...).Label(locales.StudioPlaceOn())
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

		ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).MinHeight(em(c, 18)).MinWidth(0).Children(func() {
			ui.Box(c).Size(em(c, 6), em(c, 6)).Radius(em(c, 3)).Background(roleColor).Shrink(0)
			elidedText(c, roleText).FontSize(em(c, captionSize)).TextColor(t.TextMuted).Grow(1).MinWidth(0)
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
		ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).MinWidth(0).Children(func() {
			lobeAction.Button(c, "", lobeAction.ButtonProps{Variant: lobeAction.Default}).
				Label(locales.StudioPlace()).Tooltip(tooltipWithShortcut(btnLabel, "E")).
				Grow(1).MinWidth(0).Disabled(a.busy || !canPlace).
				OnClick(func() { p.place(p.assetID, activeTarget, p.playhead) }).
				Children(func() {
					ui.Icon(c, lucide.Plus()).Size(em(c, 15), em(c, 15)).Shrink(0).Label(locales.A11yIconOf(locales.StudioPlace()))
					elidedText(c, btnLabel).FontWeight(500).MinWidth(0)
				})
			svgToolIcon(c, locales.StudioAppendEnd(), lucide.ListEnd(), em(c, 28)).Shrink(0).
				Tooltip(tooltipWithShortcut(locales.StudioAppendEnd(), "Shift+E")).
				Disabled(a.busy || !canPlace).
				OnClick(func() { p.place(p.assetID, activeTarget, -1) })
		})
	})
}
