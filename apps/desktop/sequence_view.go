package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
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
	images       []image.Image // the frames' pictures, for recoloured style cards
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
	// The worker cache is listed and cleaned with the other caches.
	cache := filepath.Join(a.dataRoot, "cache", "worker", "previews")
	src := *m
	publish := func(apply func(*studioAsset)) {
		win.Update(func() {
			p := &a.production
			if p.assets[id] != m {
				return
			}
			apply(m)
			if p.sequence != "" && !p.edit.Dragging() {
				p.updateClipSources()
			}
		})
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := src.stream(ctx, ff, probe, cache, publish); err != nil {
			publish(func(m *studioAsset) { m.err = err.Error() })
		}
	}()
}

// load fills m in at once, for callers that wait for it.
func (m *studioAsset) load(ctx context.Context, ff, probe string) error {
	var mu sync.Mutex
	src := *m
	return src.stream(ctx, ff, probe, "", func(apply func(*studioAsset)) {
		mu.Lock()
		defer mu.Unlock()
		apply(m)
	})
}

// previewWidth and previewHeight are one contact frame of a source.
const previewWidth, previewHeight = 160, 90

// stream finds a source's facts, then its pictures and its sound, each
// published as soon as it is ready: a poster frame first, then the contact
// strip, with the waveform alongside. Pictures are key frames reached by
// seeking, as editors' thumbnails are, never a decode of the whole file;
// a bounded strip and a downsampled envelope stay out of the UI process's
// memory. A cache folder keeps both for the next time the file is opened.
// m is a copy that stream may change; publish applies to the shown asset.
func (m *studioAsset) stream(ctx context.Context, ff, probe, cache string, publish func(func(*studioAsset))) error {
	if m.length == 0 {
		info, err := media.Probe(ctx, probe, m.path)
		if err != nil {
			return err
		}
		video, audio, length := info.HasVideo(), slices.ContainsFunc(info.Streams, func(s media.Stream) bool { return s.CodecType == "audio" }), info.DurationMs()
		m.info, m.video, m.audio, m.length = info, video, audio, length
		publish(func(t *studioAsset) { t.info, t.video, t.audio, t.length = info, video, audio, length })
	}
	key := ""
	if cache != "" {
		if st, err := os.Stat(m.path); err == nil {
			abs, _ := filepath.Abs(m.path)
			sum := sha256.Sum256(fmt.Appendf(nil, "preview-v1\x00%s\x00%d\x00%d\x00%d", abs, st.Size(), st.ModTime().UnixNano(), m.length))
			key = filepath.Join(cache, hex.EncodeToString(sum[:16]))
		}
	}
	var wg sync.WaitGroup
	var picturesErr, soundErr error
	if m.video {
		wg.Go(func() {
			var frames []image.Image
			frames, picturesErr = contactFrames(ctx, ff, m.path, m.length, key, func(poster image.Image) {
				bitmap := ui.NewBitmap(poster)
				publish(func(t *studioAsset) {
					if len(t.frames) == 0 {
						t.frames, t.images = []*ui.Bitmap{bitmap}, []image.Image{poster}
					}
				})
			})
			if picturesErr == nil {
				bitmaps := make([]*ui.Bitmap, len(frames))
				for i, frame := range frames {
					bitmaps[i] = ui.NewBitmap(frame)
				}
				publish(func(t *studioAsset) { t.frames, t.images = bitmaps, frames })
			}
		})
	}
	if m.audio {
		wg.Go(func() {
			var wave image.Image
			if wave, soundErr = waveformPicture(ctx, ff, m.path, key); soundErr == nil {
				bitmap := ui.NewBitmap(wave)
				publish(func(t *studioAsset) { t.wave = bitmap })
			}
		})
	}
	wg.Wait()
	return errors.Join(picturesErr, soundErr)
}

// contactFrames returns up to 20 frames spread over the source, one in the
// middle of each span. A first process brings the poster frame in about
// the time FFmpeg takes to start; a second seeks once per frame and
// decodes key frames alone, so its time does not grow with the length.
func contactFrames(ctx context.Context, ff, path string, length int64, key string, poster func(image.Image)) ([]image.Image, error) {
	count := min(20, max(1, int(length/500)))
	cached := ""
	if key != "" {
		cached = key + "-frames.png"
		if sheet, err := readPNG(cached); err == nil {
			if size := sheet.Bounds().Size(); size.X == previewWidth && size.Y >= previewHeight {
				return sheetFrames(sheet, size.Y/previewHeight), nil
			}
		}
	}
	at := func(i int) []string {
		t := time.Duration(length) * time.Millisecond * time.Duration(2*i+1) / time.Duration(2*count)
		return []string{"-skip_frame", "nokey", "-noaccurate_seek", "-ss", ffSeconds(t), "-i", path}
	}
	frame := fmt.Sprintf("trim=end_frame=1,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1,format=rgba", previewWidth, previewHeight, previewWidth, previewHeight)
	size := previewWidth * previewHeight * 4
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		args := append(append([]string{"-nostdin", "-v", "error"}, at(0)...), "-map", "0:V:0", "-vf", frame, "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
		if raw, err := jobs.CommandContext(ctx, ff, args...).Output(); err == nil && len(raw) >= size && ctx.Err() == nil {
			poster(&image.RGBA{Pix: raw[:size], Stride: previewWidth * 4, Rect: image.Rect(0, 0, previewWidth, previewHeight)})
		}
	}()
	args := []string{"-nostdin", "-v", "error"}
	var graph, joined strings.Builder
	for i := range count {
		args = append(args, at(i)...)
		fmt.Fprintf(&graph, "[%d:V:0]%s[v%d];", i, frame, i)
		fmt.Fprintf(&joined, "[v%d]", i)
	}
	fmt.Fprintf(&graph, "%sconcat=n=%d:v=1:a=0[out]", joined.String(), count)
	args = append(args, "-filter_complex", graph.String(), "-map", "[out]", "-fps_mode", "passthrough", "-frames:v", strconv.Itoa(count), "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
	raw, err := jobs.CommandContext(ctx, ff, args...).Output()
	n := len(raw) / size
	if n == 0 {
		if err == nil {
			err = errors.New(locales.StudioNoPreview())
		}
		return nil, err
	}
	// Frames stack in the sheet as they come out of the pipe.
	sheet := &image.RGBA{Pix: raw[:n*size], Stride: previewWidth * 4, Rect: image.Rect(0, 0, previewWidth, n*previewHeight)}
	if cached != "" {
		writePNG(cached, sheet)
	}
	return sheetFrames(sheet, n), nil
}

// sheetFrames cuts a sheet of n stacked frames apart.
func sheetFrames(sheet image.Image, n int) []image.Image {
	cut := sheet.(interface {
		SubImage(image.Rectangle) image.Image
	})
	frames := make([]image.Image, n)
	for i := range n {
		frames[i] = cut.SubImage(image.Rect(0, i*previewHeight, previewWidth, (i+1)*previewHeight))
	}
	return frames
}

// waveformPicture draws the first sound stream's envelope, from the cache
// when it has it.
func waveformPicture(ctx context.Context, ff, path, key string) (image.Image, error) {
	cached := ""
	if key != "" {
		cached = key + "-wave.png"
		if wave, err := readPNG(cached); err == nil {
			return wave, nil
		}
	}
	b, err := jobs.CommandContext(ctx, ff, "-nostdin", "-v", "error", "-i", path, "-filter_complex", "[0:a:0]aresample=4000,showwavespic=s=2048x96:colors=0x2fd1b0:scale=sqrt", "-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-").Output()
	if err != nil {
		return nil, err
	}
	wave, err := png.Decode(bytes.NewReader(b))
	if err == nil && cached != "" {
		writeFile(cached, b)
	}
	return wave, err
}

func readPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// writePNG and writeFile keep a cache entry whole or absent. A preview only
// saves time, so a failure to keep one is not reported.
func writePNG(path string, img image.Image) {
	var b bytes.Buffer
	if png.Encode(&b, img) == nil {
		writeFile(path, b.Bytes())
	}
}

func writeFile(path string, data []byte) {
	if os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0600) != nil || os.Rename(tmp, path) != nil {
		os.Remove(tmp)
	}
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
		if c.Input < 0 {
			continue
		}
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
	p.clips, p.titles = nil, slices.Clone(n.Titles)
	for _, cl := range n.Clips {
		gain := 1.0
		if cl.Gain != nil {
			gain = *cl.Gain
		}
		p.clips = append(p.clips, timeline.Clip{Input: cl.Source, Track: cl.Track + laneMedia, Start: time.Duration(cl.Start) * time.Millisecond, In: time.Duration(cl.In) * time.Millisecond, Length: time.Duration(cl.Length) * time.Millisecond, Gain: gain})
	}
	for k, t := range n.Titles {
		p.clips = append(p.clips, timeline.Clip{Input: inputTitle - k, Track: laneTitle, Name: t.Text, Start: time.Duration(t.Start) * time.Millisecond, Length: time.Duration(t.Length) * time.Millisecond})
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

func timelineViewport(c *ui.Context, w float32) float32 {
	t := *c.Theme()
	t.Spacing = em(c, 4)
	if _, h := c.Size(); h < em(c, 760) {
		t.Spacing = em(c, 3)
	}
	nameW := max(t.Space(24), t.FontSize*6.5)
	return max(1, w-nameW-2)
}

// prepareTimeline loads the sources and the edited sequence. Only the edit
// page adds a sequence to a graph that has none.
func (a *NativeApp) prepareTimeline(w float32, create bool) {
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
		if n == nil && !create {
			return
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
	var titles []sequenceTitle
	for _, c := range p.clips {
		if isTitle(c) {
			if k := titleIndex(c); k < len(p.titles) && strings.TrimSpace(p.titles[k].Text) != "" {
				titles = append(titles, sequenceTitle{Text: p.titles[k].Text, Preset: p.titles[k].Preset, Start: c.Start.Milliseconds(), Length: c.Length.Milliseconds()})
			}
			continue
		}
		if c.Input < 0 {
			continue
		}
		track := c.Track - laneMedia
		if m := p.source(c.Input); track < 0 || m != nil && m.length > 0 && !m.canPlace(track) {
			p.restoreTimeline(n)
			return
		}
		cl := sequenceClip{Source: c.Input, Track: track, Start: c.Start.Milliseconds(), Length: c.Length.Milliseconds(), In: c.In.Milliseconds()}
		if track >= 2 && c.Gain != 1 {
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
	}) && slices.Equal(n.Titles, titles) {
		return
	}
	p.undo = append(p.undo[max(0, len(p.undo)-99):], sequenceEdit{n.Clips, n.Titles})
	p.redo = nil
	n.Clips, n.Titles = clips, titles
	p.invalidateSequence()
}

func (p *productionState) invalidateSequence() {
	delete(p.files, p.sequence)
	delete(p.resultInfo, p.sequence)
	p.linesNode = ""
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
	*to = append(*to, sequenceEdit{n.Clips, n.Titles})
	last := (*from)[len(*from)-1]
	n.Clips, n.Titles = last.clips, last.titles
	*from = (*from)[:len(*from)-1]
	p.invalidateSequence()
	p.restoreTimeline(n)
}

// placeTracks returns the tracks a placement uses: the main target puts the
// picture on V1 and its sound on A1, as one linked edit.
func placeTracks(m *studioAsset, target int) []int {
	if m == nil || m.length <= 0 {
		return nil
	}
	switch {
	case target == 0 && m.video && m.audio:
		return []int{1, 2}
	case target == 0 && m.video:
		return []int{1}
	case target == 0 && m.audio:
		return []int{2}
	case target == 1 && m.video:
		return []int{0}
	case target == 2 && m.audio:
		return []int{3}
	}
	return nil
}

// place puts a whole source at the playhead when its tracks are free there,
// otherwise after the last clip on them. It is one undo step.
func (p *productionState) place(id string, target int, at time.Duration) {
	m, n := p.assets[id], p.node(p.sequence)
	tracks := placeTracks(m, target)
	if len(tracks) == 0 || n == nil {
		return
	}
	input := slices.Index(n.Inputs, id)
	if input < 0 {
		input = len(n.Inputs)
		n.Inputs = append(n.Inputs, id)
	}
	d := time.Duration(m.length) * time.Millisecond
	end := time.Duration(0)
	for _, c := range p.clips {
		if c.Input >= 0 && slices.Contains(tracks, c.Track-laneMedia) {
			end = max(end, c.End())
			if at >= 0 && c.Start < at+d && at < c.End() {
				at = -1
			}
		}
	}
	if at < 0 {
		at = end
	}
	for _, track := range tracks {
		p.clips = append(p.clips, timeline.Clip{Input: input, Name: filepath.Base(m.path), Track: track + laneMedia, Start: at, Length: d, Source: d, Gain: 1})
	}
	p.edit.Select(len(p.clips) - len(tracks))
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
				p.track = 0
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

type binItem struct{ id string }

// mediaBin lists the sources as contact cards: pictures, or sounds on the
// audio tab. A click shows a source in the source monitor; a double click
// or a drag onto the timeline places it.
func (a *NativeApp) mediaBin(c *ui.Context, look studio, sounds bool) {
	p := &a.production
	var ids []string
	for _, n := range p.graph.Nodes {
		if m := p.assets[n.ID]; m != nil && (m.length == 0 || sounds == (m.audio && !m.video)) {
			ids = append(ids, n.ID)
		}
	}
	importLabel, importAction := locales.StudioImportMedia(), a.importAssets
	if sounds {
		importLabel, importAction = locales.StudioImportMusic(), a.addMusic
	}
	ui.Row(c).Shrink(0).Padding(em(c, 12), em(c, 12), 0, em(c, 12)).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
		muted(c, locales.StudioItems(len(ids))).FontSize(em(c, captionSize)).FontFeatures("tnum").Grow(1).MinWidth(0)
		iconButton(c, importLabel, "folder-open").Disabled(a.busy).OnClick(importAction)
	})
	if len(ids) == 0 {
		ui.Column(c).Grow(1).Center().Gap(em(c, 12)).Padding(em(c, 16)).Children(func() {
			glyph, text := "file-video", locales.StudioEmpty()
			if sounds {
				glyph, text = "music", locales.StudioNoAudio()
			}
			icon(c, glyph).Size(em(c, 28), em(c, 28)).TextColor(c.Theme().TextMuted)
			muted(c, text).TextAlign(ui.Center).Wrap()
		})
		return
	}
	libraryGrid(c, func() {
		for _, id := range ids {
			a.binCard(c.Key(id), look, id, p.assets[id], sounds)
		}
	})
	if sounds {
		return
	}
	m := p.assets[p.assetID]
	ui.Column(c).Shrink(0).Padding(em(c, 12), em(c, 12)).Gap(em(c, 8)).InsetShadow(0, 1, 0, 0, look.hairline).Children(func() {
		lobeTabs(c, &p.track, strings.Split(locales.StudioTargets(), "|")...).Label(locales.StudioPlaceOn())
		// The page's one primary action is the export; placing is ordinary.
		lobeButton(c, locales.StudioPlace()).FillWidth().Disabled(a.busy || len(placeTracks(m, p.track)) == 0).OnClick(func() { p.place(p.assetID, p.track, p.playhead) })
	})
}

func (a *NativeApp) binCard(c *ui.Context, look studio, id string, m *studioAsset, sounds bool) {
	p := &a.production
	name := filepath.Base(m.path)
	card := libraryCard(c, look, name, id == p.assetID, func() {
		switch {
		case len(m.frames) > 0:
			ui.Image(c, m.frames[0]).Fill().Fit(ui.Cover)
		case m.wave != nil:
			ui.Image(c, m.wave).Fill().Fit(ui.FillBox)
		default:
			glyph := "file-video"
			if sounds {
				glyph = "music"
			}
			ui.Column(c).Fill().Center().Children(func() { icon(c, glyph).TextColor(ui.RGB(160, 164, 176)) })
		}
		if m.length > 0 {
			ui.Text(c, timeline.Clock(time.Duration(m.length)*time.Millisecond)).Font("monospace").FontSize(em(c, 11)).FontFeatures("tnum").TextColor(ui.Hex("#F0F2F5")).
				Background(ui.Hex("#0B0D12").Alpha(.82)).Padding(em(c, 2), em(c, 6)).Radius(em(c, 4)).Absolute().Right(em(c, 6)).Bottom(em(c, 6))
		}
	}).Drag(binItem{id})
	target := p.track
	if sounds {
		target = 2
	}
	if card.DoubleClicked() {
		p.assetID = id
		p.place(id, target, p.playhead)
	} else if card.Clicked() {
		p.assetID = id
		if len(placeTracks(m, p.track)) == 0 {
			p.track = 0
		}
		if m.length > 0 {
			a.showSource(id, m.path, m.info)
		}
	}
	if m.err != "" {
		card.Tooltip(m.err)
	}
}

func inspectorRow(c *ui.Context, label, value string) {
	ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).MinHeight(em(c, 26)).Children(func() {
		muted(c, label).Grow(1).MinWidth(0)
		ui.Text(c, value).Font("monospace").FontFeatures("tnum").Shrink(0)
	})
}

// trackLabel names a lane: its code, then what it holds.
func trackLabel(lane int) string {
	return [...]string{"CC", "T", "V2", "V1", "A1", "A2"}[lane] + "  " + strings.Split(locales.StudioTracks(), "|")[lane]
}

func (a *NativeApp) clipInspector(c *ui.Context) {
	p := &a.production
	i, ok := p.edit.Chosen()
	ok = ok && i < len(p.clips)
	if ok && isTitle(p.clips[i]) {
		a.titleInspector(c, i)
		return
	}
	if !ok {
		a.projectInspector(c)
		return
	}
	cl := &p.clips[i]
	inspectorBlock(c, locales.StudioClip(), nil, func() {
		ui.Column(c).Gap(em(c, 2)).Children(func() {
			inspectorRow(c, locales.StudioSourceTime(), timeline.Clock(cl.Start))
			inspectorRow(c, locales.StudioTimelineOut(), timeline.Clock(cl.End()))
			inspectorRow(c, locales.StudioLength(), timeline.Clock(cl.Length))
		})
	})
	inspectorBlock(c, locales.StudioSourceClip(), nil, func() {
		ui.Column(c).Gap(em(c, 2)).Children(func() {
			inspectorRow(c, locales.StudioTrim(), timeline.Clock(cl.In))
			inspectorRow(c, locales.StudioSourceOut(), timeline.Clock(cl.In+cl.Length))
		})
		if cl.Track-laneMedia >= 2 {
			designField(c, locales.StudioGain(), func() ui.Element {
				return lobeNumberInput(c, &cl.Gain, 0, 16, .1, a.busy).Label(locales.StudioGain())
			})
		}
		canSplit := p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond
		ui.Row(c).Gap(em(c, 8)).PaddingTop(em(c, 4)).Children(func() {
			iconButton(c, locales.StudioSplitShort(), "scissors").Tooltip(tooltipWithShortcut(locales.StudioSplit(), "S")).Grow(1).Disabled(a.busy || !canSplit).OnClick(func() { timeline.Split(&p.clips, i, p.playhead) })
			iconButton(c, locales.StudioRemove(), "trash-2").Grow(1).Disabled(a.busy).OnClick(func() { p.clips = slices.Delete(p.clips, i, i+1); p.edit.Select(-1) })
		})
		next := p.joinTarget(i)
		lobeButton(c, locales.StudioJoin()).Tooltip(locales.StudioJoinHint()).Disabled(a.busy || next < 0).OnClick(func() { p.join(i, next) })
	})
	inspectorBlock(c, locales.StudioRipple(), nil, func() {
		muted(c, locales.StudioRippleHint()).FontSize(em(c, captionSize)).Wrap()
		canTrim := p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond
		lobeButton(c, locales.StudioRippleIn()).Tooltip(tooltipWithShortcut(locales.StudioRippleIn(), "Q")).Disabled(a.busy || !canTrim).OnClick(func() { p.ripple(cl.Start, p.playhead) })
		lobeButton(c, locales.StudioRippleOut()).Tooltip(tooltipWithShortcut(locales.StudioRippleOut(), "W")).Disabled(a.busy || !canTrim).OnClick(func() { p.ripple(p.playhead, cl.End()) })
		iconButton(c, locales.StudioRipple(), "trash-2").Tooltip(tooltipWithShortcut(locales.StudioRippleHint(), "Shift+Delete")).Disabled(a.busy).OnClick(func() { p.ripple(cl.Start, cl.End()) })
	})
}

func (p *productionState) strip(c *ui.Context, cl timeline.Clip, w, h float32) {
	if cl.Input < 0 {
		// Titles and captions show their words, as an editor's text clips.
		if w > 16 {
			ui.Row(c).Fill().PassThrough().Clip().Padding(0, em(c, 6)).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
				if isTitle(cl) && w > 40 {
					icon(c, "type").Size(em(c, 12), em(c, 12)).TextColor(ui.RGB(255, 255, 255).Alpha(0.85)).Shrink(0)
				}
				ui.Text(c, cl.Name).FontSize(em(c, 11)).FontWeight(600).TextColor(ui.Hex("#FFFFFF")).SingleLine().MinWidth(0)
			})
		}
		return
	}
	m := p.source(cl.Input)
	track := cl.Track - laneMedia
	box := ui.Box(c).Fill().PassThrough().Clip()
	hasFrames := m != nil && cl.Source > 0 && track < 2 && len(m.frames) > 0
	hasWave := m != nil && cl.Source > 0 && track >= 2 && m.wave != nil
	if !hasFrames && !hasWave {
		seed := float64(cl.Input*31 + int(cl.Start.Milliseconds()/200) + len(cl.Name)*7)
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			if track < 2 {
				step := max(float32(36), r.H*1.35)
				for fx := r.X + step; fx < r.X+r.W-4; fx += step {
					pt.Line(fx, r.Y+1, fx, r.Y+r.H-1, 1, ui.RGB(0, 0, 0).Alpha(0.24))
				}
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 6, W: r.W, H: 6}, ui.RGB(0, 0, 0).Alpha(0.18), 0)
			} else {
				barW := float32(3)
				gap := float32(2)
				baseY := r.Y + r.H - 3
				maxH := max(float32(6), r.H*0.52)
				for bx := r.X + 4; bx < r.X+r.W-4; bx += barW + gap {
					phase := seed + float64(bx-r.X)*0.11
					amp := 0.28 + 0.72*math.Abs(math.Sin(phase)*0.65+math.Cos(phase*2.3)*0.35)
					bh := max(float32(3), float32(amp)*maxH)
					pt.Fill(ui.Rect{X: bx, Y: baseY - bh, W: barW, H: bh}, ui.RGB(255, 255, 255).Alpha(0.32), 1)
				}
			}
		})
	}
	box.Children(func() {
		if hasFrames {
			num := max(1, min(128, int(math.Ceil(float64(w/(h*1.1))))))
			ui.Row(c).Fill().Children(func() {
				for k := range num {
					at := cl.In + cl.Length*time.Duration(2*k+1)/time.Duration(2*num)
					idx := min(len(m.frames)-1, int(float64(at)/float64(cl.Source)*float64(len(m.frames))))
					ui.Image(c.Key(k), m.frames[idx]).Width(w / float32(num)).HeightPercent(100).Fit(ui.Cover)
				}
			})
		} else if hasWave {
			ui.Box(c).Fill().Clip().Children(func() {
				ui.Image(c, m.wave).Absolute().Left(-w * float32(cl.In) / float32(cl.Length)).Width(w * float32(cl.Source) / float32(cl.Length)).HeightPercent(100).Fit(ui.FillBox)
			})
		}
		if w > 40 {
			ui.Row(c).Absolute().Top(em(c, 3)).Left(em(c, 7)).Right(em(c, 7)).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
				ui.Text(c, cl.Name).FontSize(em(c, 11)).FontWeight(600).TextColor(ui.Hex("#FFFFFF")).SingleLine().MinWidth(0).Grow(1)
				if w >= em(c, 120) {
					ui.Text(c, timeline.Clock(cl.Length)).Font("monospace").FontSize(em(c, 10)).FontFeatures("tnum").
						TextColor(ui.RGB(255, 255, 255).Alpha(0.75)).SingleLine().Shrink(0)
				}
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
	labels := make([]string, laneCount)
	for i := range labels {
		labels[i] = trackLabel(i)
	}
	p.edit.ZoomLabel = locales.StudioZoom()
	p.edit.LaneHeight = max(em(c, 28), (height-em(c, 58)-t.Space(11))/laneCount)
	p.edit.ResolveOverlap = insertTimelineClip
	// Pictures stay on the video lanes, sounds on the audio lanes and
	// titles on theirs; the caption lane only follows the cut.
	p.edit.TargetTrack = func(from, to int) int {
		switch {
		case from == laneTitle:
			return laneTitle
		case from < laneMedia+2:
			return min(laneMedia+1, max(laneMedia, to))
		}
		return max(laneMedia+2, to)
	}
	p.edit.Locked = isCaption
	p.edit.ZoomHint = locales.StudioZoomHint()
	p.edit.Viewport = timelineViewport(c, w)
	if !a.anyModalOpen() && !p.edit.Dragging() {
		if i, ok := p.edit.Chosen(); ok && i < len(p.clips) && p.clips[i].Input >= 0 && !a.busy && !c.FocusTakesText() && !c.ShortcutRepeated() {
			cl := p.clips[i]
			canTrim := p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond
			switch {
			case c.Shortcut(ui.Shift, ui.KeyDelete):
				p.ripple(cl.Start, cl.End())
			case canTrim && c.Shortcut(0, ui.KeyQ):
				p.ripple(cl.Start, p.playhead)
			case canTrim && c.Shortcut(0, ui.KeyW):
				p.ripple(p.playhead, cl.End())
			}
		}
		switch {
		case c.Shortcut(ui.Cmd, ui.KeyEqual), c.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual):
			p.edit.ZoomBy(1.4, p.playhead)
		case c.Shortcut(ui.Cmd, ui.KeyMinus):
			p.edit.ZoomBy(1/1.4, p.playhead)
		case c.Shortcut(ui.Cmd, ui.Key0), c.Shortcut(ui.Shift, ui.KeyZ):
			p.edit.Fit(p.edit.Viewport, p.end())
		case c.Shortcut(0, ui.KeyT) && !c.FocusTakesText():
			a.addTitle(0)
		}
	}
	p.edit.Content = p.strip
	p.edit.Palette = []ui.Color{look.trackSlate, look.trackRose, look.trackViolet, look.trackSteel, look.trackTeal, look.trackAmber}
	p.edit.Base, p.edit.Lane, p.edit.Line = look.lane, look.panel, look.hairline
	p.edit.ZoomOutIcon, p.edit.ZoomInIcon = icons["zoom-out"], icons["zoom-in"]
	program := p.program
	canCut := p.cutShape() && p.cutSource() != nil
	p.edit.Tools = func(c *ui.Context) {
		i, ok := p.edit.Chosen()
		ok = ok && i < len(p.clips) && !isCaption(p.clips[i])
		canSplit := ok && p.playhead > p.clips[i].Start+50*time.Millisecond && p.playhead < p.clips[i].End()-50*time.Millisecond
		label, glyph := locales.PlayerPlay(), "play"
		if program != nil && program.Playing() {
			label, glyph = locales.PlayerPause(), "pause"
		}
		// One recessed group holds the transport and history, as GoCut's
		// tool group; the edit commands follow, then what adds to the cut.
		toolGroup(c, func() {
			toolIcon(c, label, glyph).Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(label, "Space")).Disabled(program == nil).OnClick(a.toggleProgram)
			toolIcon(c, locales.EditorUndo(), "undo-2").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.EditorUndo(), "Ctrl+Z")).Disabled(len(p.undo) == 0).OnClick(func() { p.history(false) })
			toolIcon(c, locales.EditorRedo(), "redo-2").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.EditorRedo(), "Ctrl+Y")).Disabled(len(p.redo) == 0).OnClick(func() { p.history(true) })
		})
		ui.Box(c).Width(em(c, 4))
		toolCommand(c, locales.StudioSplitShort(), "scissors", "S", a.busy || !canSplit).Label(locales.StudioSplit()).Tooltip(tooltipWithShortcut(locales.StudioSplit(), "S")).OnClick(func() { timeline.Split(&p.clips, i, p.playhead) })
		toolCommand(c, locales.StudioRemove(), "trash-2", "Delete", a.busy || !ok).OnClick(func() { p.clips = slices.Delete(p.clips, i, i+1); p.edit.Select(-1) })
		ui.Box(c).Width(1).Height(em(c, 18)).Background(look.hairline).Margin(0, em(c, 4))
		toolCommand(c, locales.StudioAddTitle(), "type", "T", a.busy || p.node(p.sequence) == nil).OnClick(func() { a.addTitle(0) })
		toolCommand(c, locales.StudioAutoCaptions(), "subtitles", "", a.busy || a.mediaPath == "").OnClick(a.autoCaptions)
		toolCommand(c, locales.StudioRemoveSilence(), "soundwave", "", a.busy || !canCut).Tooltip(actionTooltip(locales.StudioRemoveSilenceHint(), locales.StudioRemoveSilenceUnavailable(), !canCut)).OnClick(a.removeSilence)
		toolCommand(c, locales.StudioMusic(), "music", "", a.busy).OnClick(a.addMusic)
		if w >= em(c, 1360) {
			ui.Box(c).Width(1).Height(em(c, 18)).Background(look.hairline).Margin(0, em(c, 4))
			toolCommand(c, locales.StudioFit(), "maximize", "Ctrl+0", false).OnClick(func() { p.edit.Fit(p.edit.Viewport, p.end()) })
		}
	}
	if program != nil && program.Playing() {
		p.playhead = program.Position()
		p.edit.Reveal(p.playhead)
	}
	for i := range p.clips {
		if cl := &p.clips[i]; isTitle(*cl) && titleIndex(*cl) < len(p.titles) {
			cl.Name = p.titles[titleIndex(*cl)].Text
		}
	}
	before := p.playhead
	// The caption lane is rebuilt from the workbench's subtitles each frame
	// and follows the edit; only media and titles belong to the timeline.
	// Tools and gestures must mutate the same slice, including when a split
	// reallocates it or undo replaces it during timeline.View.
	p.clips = append(p.clips, a.captionClips(a.timelineCaptions())...)
	pane := ui.Themed(c, &t).Fill().Background(look.panel).Children(func() {
		timeline.View(c, &p.edit, labels, &p.clips, &p.playhead).WidthPercent(100)
	})
	p.clips = slices.DeleteFunc(p.clips, isCaption)
	p.splitTitles()
	if v, ok := ui.Drop[binItem](pane); ok && !a.busy {
		p.assetID = v.id
		target := p.track
		if m := p.assets[v.id]; m != nil && m.audio && !m.video {
			target = 2
		}
		p.place(v.id, target, p.playhead)
	}
	if _, ok := ui.DragOver[binItem](pane); ok {
		pane.Border(2, c.Theme().Accent)
	}
	p.edit.Tools = nil
	p.commitSequence()
	if before != p.playhead && program != nil {
		program.Seek(p.playhead)
	}
	a.syncProgram()
}
