package main

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

type studioAsset struct {
	info         media.Info
	path         string
	length       int64
	video, audio bool
	loading      bool
	frames       []*ui.Bitmap
	wave         *ui.Bitmap
	err          string
}

func (m *studioAsset) canPlace(track int) bool {
	return m != nil && (track < 2 && m.video || track >= 2 && m.audio)
}

func (p *productionState) recordAsset(id, path string, info media.Info) {
	m := &studioAsset{path: path, length: info.DurationMs(), video: info.HasVideo(), info: info}
	m.audio = slices.ContainsFunc(info.Streams, func(s media.Stream) bool { return s.CodecType == "audio" })
	p.assets[id] = m
}

func (a *NativeApp) loadStrip(id string, m *studioAsset) {
	if m.loading || m.path == "" || a.win == nil || a.ffmpeg == "" {
		return
	}
	m.loading = true
	win, ff, probe := a.win, a.ffmpeg, a.probe
	value := *m
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		err := value.load(ctx, ff, probe)
		win.Update(func() {
			p := &a.production
			if p.assets[id] != m {
				return
			}
			if err != nil {
				value.err = err.Error()
			}
			*m = value
			if p.sequence != "" && !p.edit.Dragging() {
				p.updateClipSources()
			}
		})
	}()
}

// Decode a bounded contact sheet and a downsampled envelope, not the
// original frames or a copy of the entire PCM stream in the UI process.
func (m *studioAsset) load(ctx context.Context, ff, probe string) error {
	if m.length == 0 {
		info, err := media.Probe(ctx, probe, m.path)
		if err != nil {
			return err
		}
		m.info = info
		m.video, m.length = info.HasVideo(), info.DurationMs()
		m.audio = slices.ContainsFunc(info.Streams, func(s media.Stream) bool { return s.CodecType == "audio" })
	}
	read := func(filter, expr string) (image.Image, error) {
		b, err := jobs.CommandContext(ctx, ff, "-nostdin", "-v", "error", "-i", m.path, filter, expr, "-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-").Output()
		if err != nil {
			return nil, err
		}
		return png.Decode(bytes.NewReader(b))
	}
	if m.video {
		count := min(20, max(1, int(m.length/500)))
		sheet, err := read("-vf", fmt.Sprintf("fps=%d/%d:round=up,scale=160:90:force_original_aspect_ratio=increase,crop=160:90,tile=%dx1", count*1000, max(m.length, 1), count))
		if err != nil {
			return err
		}
		for i := range count {
			frame := sheet.(interface {
				SubImage(image.Rectangle) image.Image
			}).SubImage(image.Rect(i*160, 0, (i+1)*160, 90))
			m.frames = append(m.frames, ui.NewBitmap(frame))
		}
	}
	if m.audio {
		wave, err := read("-filter_complex", "[0:a:0]aresample=4000,showwavespic=s=2048x96:colors=0xaff0db:scale=sqrt")
		if err != nil {
			return err
		}
		m.wave = ui.NewBitmap(wave)
	}
	return nil
}

func (p *productionState) source(i int) *studioAsset {
	n := p.node(p.sequence)
	if n == nil || i < 0 || i >= len(n.Inputs) {
		return nil
	}
	return p.assets[n.Inputs[i]]
}

func (p *productionState) updateClipSources() {
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	for i := range p.clips {
		c := &p.clips[i]
		c.Source = 0
		if c.Input >= len(n.Inputs) {
			continue
		}
		c.Name = n.Inputs[c.Input]
		if m := p.source(c.Input); m != nil {
			c.Name = filepath.Base(m.path)
			c.Source = time.Duration(m.length) * time.Millisecond
		}
	}
}

func (p *productionState) restoreTimeline(n *flowNode) {
	p.clips = nil
	for _, cl := range n.Clips {
		gain := 1.0
		if cl.Gain != nil {
			gain = *cl.Gain
		}
		p.clips = append(p.clips, timeline.Clip{Input: cl.Source, Track: cl.Track, Start: time.Duration(cl.Start) * time.Millisecond, In: time.Duration(cl.In) * time.Millisecond, Length: time.Duration(cl.Length) * time.Millisecond, Gain: gain})
	}
	p.updateClipSources()
	p.edit.Select(-1)
}

func (p *productionState) end() time.Duration {
	var end time.Duration
	for _, c := range p.clips {
		end = max(end, c.End())
	}
	return end
}

func (a *NativeApp) prepareTimeline(w float32) {
	p := &a.production
	if p.assets == nil {
		p.assets = map[string]*studioAsset{}
	}
	for _, n := range p.graph.Nodes {
		if n.Kind != "media" {
			continue
		}
		if n.Path == "" {
			delete(p.assets, n.ID)
			continue
		}
		m := p.assets[n.ID]
		if m == nil || m.path != n.Path {
			m = &studioAsset{path: n.Path}
			p.assets[n.ID] = m
		}
		if p.assets[p.assetID] == nil {
			p.assetID = n.ID
		}
		a.loadStrip(n.ID, m)
	}
	n := p.node(p.sequence)
	if n == nil {
		for i := range p.graph.Nodes {
			if p.graph.Nodes[i].Kind == "sequence" {
				n = &p.graph.Nodes[i]
				break
			}
		}
		if n == nil {
			p.add("sequence")
			n = p.node(p.selected)
		}
		p.sequence = n.ID
		p.restoreTimeline(n)
		p.undo, p.redo = nil, nil
		p.edit.Fit(w, p.end())
	}
}

func (p *productionState) commitSequence() {
	if p.edit.Dragging() {
		return
	}
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	var clips []sequenceClip
	for _, c := range p.clips {
		if m := p.source(c.Input); m != nil && m.length > 0 && !m.canPlace(c.Track) {
			p.restoreTimeline(n)
			return
		}
		cl := sequenceClip{Source: c.Input, Track: c.Track, Start: c.Start.Milliseconds(), Length: c.Length.Milliseconds(), In: c.In.Milliseconds()}
		if c.Track >= 2 && c.Gain != 1 {
			gain := c.Gain
			cl.Gain = &gain
		}
		clips = append(clips, cl)
	}
	if slices.EqualFunc(n.Clips, clips, func(a, b sequenceClip) bool {
		if a.Gain != nil && b.Gain != nil && *a.Gain == *b.Gain {
			a.Gain, b.Gain = nil, nil
		}
		return a == b
	}) {
		return
	}
	p.undo = append(p.undo[max(0, len(p.undo)-99):], n.Clips)
	p.redo = nil
	n.Clips = clips
	p.invalidateSequence()
}

func (p *productionState) invalidateSequence() {
	delete(p.files, p.sequence)
	delete(p.resultInfo, p.sequence)
	p.linesNode = ""
	if p.monitorID == p.sequence || p.proxyCancel != nil {
		p.closeMonitor()
	}
	p.proxyPending = true
}

func (p *productionState) history(redo bool) {
	from, to := &p.undo, &p.redo
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	n := p.node(p.sequence)
	*to = append(*to, n.Clips)
	n.Clips = (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	p.invalidateSequence()
	p.restoreTimeline(n)
}

func (p *productionState) appendClip(id string, track int) {
	m, n := p.assets[id], p.node(p.sequence)
	if !m.canPlace(track) || m.length <= 0 || n == nil {
		return
	}
	input := slices.Index(n.Inputs, id)
	if input < 0 {
		input = len(n.Inputs)
		n.Inputs = append(n.Inputs, id)
	}
	var at time.Duration
	for _, c := range p.clips {
		if c.Track == track {
			at = max(at, c.End())
		}
	}
	d := time.Duration(m.length) * time.Millisecond
	p.clips = append(p.clips, timeline.Clip{Input: input, Name: filepath.Base(m.path), Track: track, Start: at, Length: d, Source: d, Gain: 1})
	p.edit.Select(len(p.clips) - 1)
	p.commitSequence()
}

func (a *NativeApp) importAssets() {
	if a.store == nil {
		a.pickFiles()
		return
	}
	a.addStudioMedia(nil)
}

func (a *NativeApp) addStudioMedia(paths []string) {
	probe := a.probe
	a.run(locales.StudioImportMedia(), func(ctx context.Context) (func(), error) {
		var err error
		if len(paths) == 0 {
			paths, err = a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.StudioImportMedia(), Multiple: true})
			if err != nil || len(paths) == 0 {
				return nil, err
			}
		}
		infos := make([]media.Info, len(paths))
		for i, path := range paths {
			infos[i], err = media.Probe(ctx, probe, path)
			if err != nil {
				return nil, err
			}
		}
		return func() {
			p := &a.production
			for i, path := range paths {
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
				p.assetID = id
				p.track = 1
				if !infos[i].HasVideo() {
					p.track = 2
				}
				if p.graph.OutputDir == "" {
					p.graph.OutputDir = filepath.Dir(path)
				}
			}
			p.graph.Targets = []string{p.sequence}
			if m := p.assets[p.assetID]; m != nil {
				a.showStudioMedia(p.assetID, m.path, m.info)
			}
		}, nil
	})
}

func (a *NativeApp) assetPool(c *ui.Context, look studio) {
	p := &a.production
	_, height := c.Size()
	short := height < em(c, 760)
	header := em(c, 48)
	if short {
		header = em(c, 36)
	}
	ui.Row(c).Height(header).PaddingX(em(c, 12)).AlignItems(ui.Center).Children(func() {
		studioHeading(c, locales.StudioMedia(), "file-video")
		ui.Box(c).Grow(1)
		muted(c, strconv.Itoa(len(p.assets)))
	})
	studioScroll(c, func() {
		for _, n := range p.graph.Nodes {
			m := p.assets[n.ID]
			if m == nil {
				continue
			}
			item := ui.Column(c.Key(n.ID)).Gap(em(c, 6)).Padding(em(c, 8)).Radius(em(c, 8)).Role(ui.RoleButton).Label(filepath.Base(m.path)).Focusable().Cursor(ui.CursorPointer)
			if n.ID == p.assetID {
				item.Background(look.selected)
			} else if item.Hovered() {
				item.Background(c.Theme().SurfaceHover)
			}
			item.OnClick(func() {
				p.assetID = n.ID
				if m.length > 0 {
					a.showStudioMedia(n.ID, m.path, m.info)
				}
				if !m.canPlace(p.track) {
					p.track = 1
					if !m.video {
						p.track = 2
					}
				}
			})
			item.Children(func() {
				if short {
					ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
						if len(m.frames) > 0 {
							ui.Image(c, m.frames[len(m.frames)/3]).Size(em(c, 80), em(c, 46)).Fit(ui.Cover).Radius(em(c, 4))
						}
						ui.Column(c).MinWidth(0).Grow(1).Gap(em(c, 4)).Children(func() {
							elidedText(c, filepath.Base(m.path)).Tooltip(m.path)
							muted(c, timeline.Clock(time.Duration(m.length)*time.Millisecond)).FontFeatures("tnum")
							if m.err != "" {
								elidedText(c, m.err).TextColor(c.Theme().Danger).Tooltip(m.err)
							}
						})
					})
					return
				}
				if len(m.frames) > 0 {
					ui.Image(c, m.frames[len(m.frames)/3]).Height(em(c, 96)).WidthPercent(100).Fit(ui.Cover).Radius(em(c, 5))
				} else if m.wave != nil {
					ui.Image(c, m.wave).Height(em(c, 56)).WidthPercent(100).Fit(ui.FillBox)
				}
				elidedText(c, filepath.Base(m.path)).Tooltip(m.path)
				muted(c, timeline.Clock(time.Duration(m.length)*time.Millisecond)).FontFeatures("tnum")
				if m.err != "" {
					elidedText(c, m.err).TextColor(c.Theme().Danger).Tooltip(m.err)
				}
			})
		}
		if len(p.assets) == 0 {
			muted(c, locales.StudioEmpty()).Wrap()
		}
	})
	actions := ui.Column(c).Padding(em(c, 12)).Gap(em(c, 8))
	if short {
		actions.Row().AlignItems(ui.Center)
	}
	actions.Children(func() {
		lobeTabs(c, &p.track, "V2", "V1", "A1", "A2").Label(locales.StudioTracks())
		place := func() { p.appendClip(p.assetID, p.track) }
		disabled := a.busy || !p.assets[p.assetID].canPlace(p.track)
		if short {
			ui.Box(c).Grow(1)
			toolIcon(c, locales.StudioPlace(), "arrow-down-to-line").Disabled(disabled).OnClick(place)
		} else {
			lobeButton(c, locales.StudioPlace()).Disabled(disabled).OnClick(place)
		}
	})
}

// Only offer destructive-looking rough cuts on a continuous original pair.
// The actual change is a single undo step and never writes the source.
func (p *productionState) speechCut(lines []subtitle.Cue) []timeline.Clip {
	if len(p.clips) == 0 || len(p.clips) > 2 || p.clips[0].Track != 1 {
		return nil
	}
	first := p.clips[0]
	for i, c := range p.clips {
		if c.Input != first.Input || c.Start != 0 || c.In != 0 || c.Length != first.Length || c.Track != i+1 {
			return nil
		}
	}
	var cut []timeline.Clip
	var offset time.Duration
	for _, span := range speechSpans(lines) {
		if span.Start < 0 || span.End > first.Length.Milliseconds() || span.End <= span.Start {
			return nil
		}
		d := time.Duration(span.End-span.Start) * time.Millisecond
		for _, c := range p.clips {
			c.Start, c.In, c.Length = offset, time.Duration(span.Start)*time.Millisecond, d
			cut = append(cut, c)
		}
		offset += d
	}
	if len(cut) > 4096 {
		return nil
	}
	return cut
}

func (a *NativeApp) clipInspector(c *ui.Context) {
	p := &a.production
	studioHeading(c, locales.StudioClip(), "sliders-horizontal")
	i, ok := p.edit.Chosen()
	if !ok || i >= len(p.clips) {
		if _, h := c.Size(); len(p.clips) > 0 && h < em(c, 760) {
			elidedText(c, p.clips[0].Name).Tooltip(locales.StudioClipHint())
		} else if len(p.clips) > 0 {
			muted(c, locales.StudioClipHint()).Wrap()
		} else {
			iconButton(c, locales.StudioImportMedia(), "folder-open").Disabled(a.busy).OnClick(a.importAssets)
		}
	} else {
		cl := &p.clips[i]
		elidedText(c, cl.Name).FontWeight(600)
		for _, v := range []struct {
			name string
			d    time.Duration
		}{{locales.StudioSourceTime(), cl.Start}, {locales.StudioTrim(), cl.In}, {locales.StudioLength(), cl.Length}} {
			ui.Row(c).Children(func() { muted(c, v.name).Grow(1); ui.Text(c, timeline.Clock(v.d)).FontFeatures("tnum") })
		}
		if cl.Track >= 2 {
			muted(c, locales.StudioGain())
			lobeNumberInput(c, &cl.Gain, 0, 16, .1, a.busy).Label(locales.StudioGain())
		}
	}
	separator(c).Height(1)
	studioHeading(c, locales.StudioSequence(), "clapperboard")
	ui.Row(c).Children(func() {
		muted(c, locales.StudioLength()).Grow(1)
		ui.Text(c, timeline.Clock(p.end())).FontFeatures("tnum")
	})
	if len(p.clips) > 0 && len(p.clips) <= 2 && len(a.activeDocument().Cues) > 0 {
		if m := p.source(p.clips[0].Input); m != nil && m.path == a.mediaPath {
			cut := p.speechCut(a.activeDocument().Cues)
			if len(cut) > 0 {
				iconButton(c, kindLabel("autocut"), "scissors").Disabled(a.busy).OnClick(func() {
					p.clips = cut
					p.edit.Select(0)
					p.playhead = 0
					p.commitSequence()
					w, _ := c.Size()
					p.edit.Fit(w-em(c, 160), p.end())
				})
			}
		}
	}
	muted(c, locales.StudioFolder())
	a.studioPath(c, &p.graph.OutputDir, true)
}

func (p *productionState) strip(c *ui.Context, cl timeline.Clip, w, h float32) {
	m := p.source(cl.Input)
	ui.Column(c).Fill().PassThrough().Clip().Children(func() {
		if w > 40 {
			ui.Text(c, cl.Name+"   "+timeline.Clock(cl.Length)).FontSize(em(c, 13)).TextColor(ui.RGB(255, 255, 255)).SingleLine().PaddingX(em(c, 8)).Height(h * .43)
		}
		if m == nil || cl.Source <= 0 {
			return
		}
		if cl.Track < 2 && len(m.frames) > 0 {
			num := max(1, min(128, int(math.Ceil(float64(w/(h*1.1))))))
			ui.Row(c).Grow(1).Children(func() {
				for k := range num {
					at := cl.In + cl.Length*time.Duration(2*k+1)/time.Duration(2*num)
					idx := min(len(m.frames)-1, int(float64(at)/float64(cl.Source)*float64(len(m.frames))))
					ui.Image(c.Key(k), m.frames[idx]).Width(w / float32(num)).HeightPercent(100).Fit(ui.Cover)
				}
			})
		} else if cl.Track >= 2 && m.wave != nil {
			ui.Box(c).Grow(1).Clip().Children(func() {
				ui.Image(c, m.wave).Absolute().Left(-w * float32(cl.In) / float32(cl.Length)).Width(w * float32(cl.Source) / float32(cl.Length)).HeightPercent(100).Fit(ui.FillBox)
			})
		}
	})
}

// Keep slice indices stable for selection and undo. On a packed track, moving
// past a neighbour's centre exchanges order without discarding either source.
func insertTimelineClip(clips []timeline.Clip, i int, from timeline.Clip, moving bool) {
	cl := &clips[i]
	var order []int
	for j, other := range clips {
		if j != i && other.Track == cl.Track {
			order = append(order, j)
		}
	}
	slices.SortFunc(order, func(a, b int) int { return cmp.Compare(clips[a].Start, clips[b].Start) })
	if !moving {
		for _, j := range order {
			other := clips[j]
			if other.End() <= from.Start && other.End() > cl.Start {
				d := other.End() - cl.Start
				cl.Start, cl.In, cl.Length = other.End(), cl.In+d, cl.Length-d
			}
			if other.Start >= from.End() && other.Start < cl.End() {
				cl.Length = other.Start - cl.Start
			}
		}
		return
	}
	at := cl.Start
	for _, j := range order {
		other := &clips[j]
		if from.Track == cl.Track && from.Start < other.Start && cl.Start+cl.Length/2 >= other.Start {
			other.Start -= cl.Length
			at = other.End()
		} else if other.End() > at && other.Start < cl.End() {
			at = other.Start
			break
		}
	}
	cl.Start = at
	cursor := cl.End()
	for _, j := range order {
		other := &clips[j]
		if other.End() > at {
			other.Start = max(other.Start, cursor)
			cursor = other.End()
		}
	}
}

func (a *NativeApp) sequenceView(c *ui.Context, look studio, w, h, height float32) {
	p := &a.production
	t := *c.Theme()
	t.Spacing = em(c, 4)
	if h < em(c, 760) {
		t.Spacing = em(c, 3)
	}
	labels := strings.Split(locales.StudioTracks(), "|")
	for i, id := range []string{"V2", "V1", "A1", "A2"} {
		labels[i] = id + "  " + labels[i]
	}
	p.edit.ZoomLabel = locales.StudioZoom()
	p.edit.LaneHeight = max(em(c, 28), (height-em(c, 68)-t.Space(11))/4)
	p.edit.ResolveOverlap = insertTimelineClip
	p.edit.TargetTrack = func(from, to int) int {
		if from < 2 {
			return min(1, to)
		}
		return max(2, to)
	}
	p.edit.ZoomHint = locales.StudioZoomHint()
	p.edit.Viewport = max(1, w-em(c, 160))
	if !a.anyModalOpen() && !p.edit.Dragging() {
		switch {
		case c.Shortcut(ui.Cmd, ui.KeyEqual), c.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual):
			p.edit.ZoomBy(1.4, p.playhead)
		case c.Shortcut(ui.Cmd, ui.KeyMinus):
			p.edit.ZoomBy(1/1.4, p.playhead)
		case c.Shortcut(ui.Cmd, ui.Key0), c.Shortcut(ui.Shift, ui.KeyZ):
			p.edit.Fit(p.edit.Viewport, p.end())
		}
	}
	p.edit.Content = p.strip
	p.edit.Palette = []ui.Color{ui.RGB(108, 80, 178), ui.RGB(42, 89, 171), ui.RGB(25, 116, 96), ui.RGB(27, 100, 126)}
	p.edit.Tools = func(c *ui.Context) {
		i, ok := p.edit.Chosen()
		ok = ok && i < len(p.clips)
		canSplit := ok && p.playhead > p.clips[i].Start+50*time.Millisecond && p.playhead < p.clips[i].End()-50*time.Millisecond
		toolIcon(c, locales.EditorUndo(), "undo-2").Disabled(len(p.undo) == 0).OnClick(func() { p.history(false) })
		toolIcon(c, locales.EditorRedo(), "redo-2").Disabled(len(p.redo) == 0).OnClick(func() { p.history(true) })
		toolIcon(c, locales.StudioSplit(), "scissors").Disabled(!canSplit).OnClick(func() { timeline.Split(&p.clips, i, p.playhead) })
		toolIcon(c, locales.StudioRemove(), "trash-2").Disabled(!ok).OnClick(func() { p.clips = slices.Delete(p.clips, i, i+1); p.edit.Select(-1) })
		toolIcon(c, locales.StudioFit(), "maximize").Tooltip("Ctrl+0 / Shift+Z").OnClick(func() { p.edit.Fit(p.edit.Viewport, p.end()) })
		if w >= em(c, 1200) {
			muted(c, locales.StudioSequence()+"   "+timeline.Clock(p.end()))
		}
	}
	if m := p.monitorPlayer; m != nil && p.monitorID == p.sequence {
		p.playhead = m.Position()
	} else if !a.paused && a.playbackAvailable() {
		p.playhead = time.Duration(a.position * float64(time.Second))
	}
	before := p.playhead
	ui.Themed(c, &t).Fill().Background(look.panel).Padding(em(c, 8), em(c, 12)).Radius(em(c, 10)).Children(func() {
		timeline.View(c, &p.edit, labels, &p.clips, &p.playhead).WidthPercent(100)
	})
	p.edit.Tools = nil
	p.commitSequence()
	if p.proxyPending && a.win != nil && !p.edit.Dragging() {
		p.proxyPending = false
		a.prepareSequenceProxy()
	}
	if before != p.playhead && p.monitorPlayer != nil && p.monitorID == p.sequence {
		p.monitorPlayer.Seek(p.playhead)
	} else if before != p.playhead {
		for _, track := range []int{0, 1} {
			for _, cl := range p.clips {
				if cl.Track == track && cl.Start <= p.playhead && p.playhead < cl.End() {
					if m := p.source(cl.Input); m != nil && m.length > 0 {
						at := cl.In + p.playhead - cl.Start
						if m.path == a.mediaPath {
							if p.monitorPlayer != nil {
								p.closeMonitor()
							}
							a.seekPlayback(at.Seconds())
						} else {
							if p.monitorPath != m.path {
								a.showStudioMedia(p.assetID, m.path, m.info)
							}
							if p.monitorPlayer != nil {
								p.monitorPlayer.Seek(at)
							}
						}
					}
					return
				}
			}
		}
	}
}
