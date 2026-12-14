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
	fileSize     int64
	modTime      int64
	markIn       int64
	markOut      int64
	video, audio bool
	loading      bool
	frames       []*ui.Bitmap
	images       []image.Image // the frames' pictures, for recoloured style cards
	wave         *ui.Bitmap
	err          string
}

func (m *studioAsset) effectiveOut() int64 {
	if m == nil {
		return 0
	}
	if m.markOut > m.markIn && m.markOut <= m.length {
		return m.markOut
	}
	return m.length
}

func (m *studioAsset) hasSubclip() bool {
	return m != nil && m.length > 0 && (m.markIn > 0 || (m.markOut > 0 && m.markOut < m.length)) && m.effectiveOut() > m.markIn
}

func (m *studioAsset) canPlace(track int) bool {
	return m != nil && (track < 2 && m.video || track >= 2 && m.audio)
}

func (p *productionState) recordAsset(id, path string, info media.Info) {
	m := &studioAsset{path: path, length: info.DurationMs(), video: info.HasVideo(), info: info}
	m.audio = slices.ContainsFunc(info.Streams, func(s media.Stream) bool { return s.CodecType == "audio" })
	if st, err := os.Stat(path); err == nil {
		m.fileSize = st.Size()
		m.modTime = st.ModTime().UnixNano()
	}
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
		c.Name = p.assetName(n.Inputs[c.Input])
		if m := p.source(c.Input); m != nil {
			c.Source = time.Duration(m.length) * time.Millisecond
		}
	}
}

func clipExtra(c *timeline.Clip) *sequenceClip {
	if ex, ok := c.Extra.(*sequenceClip); ok && ex != nil {
		return ex
	}
	ex := &sequenceClip{}
	c.Extra = ex
	return ex
}

// syncClipExtras ensures split clips own independent metadata copies, shifts
// right-half keyframes and rebuilds clip keyframe markers for timeline drawing.
func (p *productionState) syncClipExtras() {
	seen := map[*sequenceClip]int{}
	for i := range p.clips {
		cl := &p.clips[i]
		if cl.Input < 0 {
			continue
		}
		ex := clipExtra(cl)
		if prevIdx, dup := seen[ex]; dup {
			left := p.clips[prevIdx]
			shift := (cl.Start - left.Start).Milliseconds()
			cp := cloneSequenceClip(*ex)
			cp.Transition = ""
			var rightKFs []sequenceKeyframe
			for _, k := range cp.Keyframes {
				if k.At >= shift && k.At-shift <= cl.Length.Milliseconds() {
					k.At -= shift
					rightKFs = append(rightKFs, k)
				}
			}
			cp.Keyframes = rightKFs
			cl.Extra = &cp
			ex = &cp
			// Trim left half's keyframes beyond its new length.
			leftEx := clipExtra(&p.clips[prevIdx])
			var leftKFs []sequenceKeyframe
			for _, k := range leftEx.Keyframes {
				if k.At <= left.Length.Milliseconds() {
					leftKFs = append(leftKFs, k)
				}
			}
			leftEx.Keyframes = leftKFs
			p.clips[prevIdx].Keyframes = keyframeTimes(leftKFs)
		}
		seen[ex] = i
		cl.Keyframes = keyframeTimes(ex.Keyframes)
	}
}

func keyframeTimes(kfs []sequenceKeyframe) []time.Duration {
	if len(kfs) == 0 {
		return nil
	}
	var out []time.Duration
	for _, k := range kfs {
		d := time.Duration(k.At) * time.Millisecond
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	return out
}

func (p *productionState) restoreTimeline(n *flowNode) {
	p.clips, p.titles = nil, slices.Clone(n.Titles)
	for _, cl := range n.Clips {
		gain := 1.0
		if cl.Gain != nil {
			gain = *cl.Gain
		}
		cp := cloneSequenceClip(cl)
		p.clips = append(p.clips, timeline.Clip{
			Input:      cl.Source,
			Track:      cl.Track + laneMedia,
			Start:      time.Duration(cl.Start) * time.Millisecond,
			In:         time.Duration(cl.In) * time.Millisecond,
			Length:     time.Duration(cl.Length) * time.Millisecond,
			Gain:       gain,
			Speed:      effectiveSpeed(cl.Speed),
			SpeedCurve: cl.SpeedCurve,
			Reverse:    cl.Reverse,
			Freeze:     cl.Freeze,
			Muted:      cl.Muted,
			Fill:       cl.Fill,
			Opacity:    effectiveOpacity(cl.Opacity),
			FadeIn:     time.Duration(cl.FadeIn) * time.Millisecond,
			FadeOut:    time.Duration(cl.FadeOut) * time.Millisecond,
			Transition: cl.Transition,
			Keyframes:  keyframeTimes(cl.Keyframes),
			Extra:      &cp,
		})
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

func trackHeaderWidth(c *ui.Context) float32 {
	t := *c.Theme()
	t.Spacing = em(c, 4)
	if _, h := c.Size(); h < em(c, 760) {
		t.Spacing = em(c, 3)
	}
	return max(t.Space(32), t.FontSize*8.8)
}

func timelineViewport(c *ui.Context, w float32) float32 {
	return max(1, w-trackHeaderWidth(c)-2)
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
			if st, err := os.Stat(n.Path); err == nil {
				m.fileSize = st.Size()
				m.modTime = st.ModTime().UnixNano()
			}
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
				t := p.titles[k]
				t.Start, t.Length = c.Start.Milliseconds(), c.Length.Milliseconds()
				titles = append(titles, t)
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
		cl := cloneSequenceClip(*clipExtra(&c))
		cl.Source = c.Input
		cl.Track = track
		cl.Start = c.Start.Milliseconds()
		cl.Length = c.Length.Milliseconds()
		cl.In = c.In.Milliseconds()
		cl.Gain = nil
		if track >= 2 && c.Gain != 1 {
			gain := c.Gain
			cl.Gain = &gain
		}
		cl.Muted = track >= 2 && c.Muted
		if spd := effectiveSpeed(c.Speed); math.Abs(spd-1) >= 1e-4 {
			cl.Speed = spd
		} else {
			cl.Speed = 0
		}
		cl.SpeedCurve = ""
		if track < 2 {
			cl.SpeedCurve = c.SpeedCurve
		}
		cl.Reverse = c.Reverse
		cl.Freeze = track < 2 && c.Freeze
		cl.FadeIn = min(max(int64(0), c.FadeIn.Milliseconds()), cl.Length)
		cl.FadeOut = min(max(int64(0), c.FadeOut.Milliseconds()), cl.Length)
		cl.Fill = track < 2 && c.Fill
		if track >= 2 {
			cl.Opacity = nil
			cl.Scale, cl.PosX, cl.PosY, cl.Rotation = 0, 0, 0, 0
			cl.FlipH, cl.FlipV = false, false
			cl.Look, cl.Adjust, cl.Effect, cl.EffectAmt = "", nil, "", 0
			cl.Transition, cl.TransDur = "", 0
		} else {
			cl.Transition = c.Transition
			if cl.Transition == "" {
				cl.TransDur = 0
			}
			cl.EQ, cl.Duck = "", false
		}
		clips = append(clips, cl)
	}
	if slices.EqualFunc(n.Clips, clips, clipEqual) && slices.Equal(n.Titles, titles) {
		p.pendingEditLabel = ""
		return
	}
	label := p.pendingEditLabel
	p.pendingEditLabel = ""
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
		inputs:     slices.Clone(n.Inputs),
		mediaNodes: p.snapshotMediaNodes(),
	})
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
	last := (*from)[len(*from)-1]
	*to = append(*to, sequenceEdit{
		label:      last.label,
		clips:      cloneSequenceClips(n.Clips),
		titles:     slices.Clone(n.Titles),
		markers:    slices.Clone(n.Markers),
		rangeIn:    n.RangeIn,
		rangeOut:   n.RangeOut,
		look:       n.Look,
		adjust:     cloneAdjust(n.Adjust),
		tracks:     slices.Clone(n.Tracks),
		inputs:     slices.Clone(n.Inputs),
		mediaNodes: p.snapshotMediaNodes(),
	})
	n.Clips = cloneSequenceClips(last.clips)
	n.Titles = slices.Clone(last.titles)
	n.Markers = slices.Clone(last.markers)
	n.RangeIn, n.RangeOut = last.rangeIn, last.rangeOut
	n.Look = last.look
	n.Adjust = cloneAdjust(last.adjust)
	n.Tracks = slices.Clone(last.tracks)
	if last.inputs != nil {
		n.Inputs = slices.Clone(last.inputs)
	}
	p.restoreMediaNodes(last.mediaNodes)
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
	case target == 3 && m.audio:
		return []int{2}
	}
	return nil
}

func (p *productionState) clipPlacementSpan(m *studioAsset) (inDur, clipLen, srcTotal time.Duration) {
	if m == nil || m.length <= 0 {
		return 0, 0, 0
	}
	srcTotal = time.Duration(m.length) * time.Millisecond
	outMs := m.effectiveOut()
	inMs := max(int64(0), min(m.markIn, outMs))
	if outMs > inMs {
		inDur = time.Duration(inMs) * time.Millisecond
		clipLen = time.Duration(outMs-inMs) * time.Millisecond
		return inDur, clipLen, srcTotal
	}
	return 0, srcTotal, srcTotal
}

func (p *productionState) placementPreview(m *studioAsset, target int, at time.Duration) (dest time.Duration, appended, ok bool) {
	tracks := placeTracks(m, target)
	_, d, _ := p.clipPlacementSpan(m)
	if len(tracks) == 0 || d <= 0 || p.node(p.sequence) == nil {
		return 0, false, false
	}
	end := time.Duration(0)
	free := at >= 0
	for _, c := range p.clips {
		if c.Input >= 0 && slices.Contains(tracks, c.Track-laneMedia) {
			end = max(end, c.End())
			if free && c.Start < at+d && at < c.End() {
				free = false
			}
		}
	}
	if free {
		return at, false, true
	}
	return end, end > 0 || at < 0, true
}

// place puts a source (or its marked subclip) at the playhead when its tracks
// are free there, otherwise after the last clip on them. It is one undo step.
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
	inDur, d, srcTotal := p.clipPlacementSpan(m)
	dest, _, ok := p.placementPreview(m, target, at)
	if !ok {
		return
	}
	name := p.assetName(id)
	for _, track := range tracks {
		p.clips = append(p.clips, timeline.Clip{Input: input, Name: name, Track: track + laneMedia, Start: dest, In: inDur, Length: d, Source: srcTotal, Gain: 1, Speed: 1, Opacity: 1, Extra: &sequenceClip{}})
	}
	p.noteEdit(locales.StudioPlace())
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

func inspectorRow(c *ui.Context, label, value string) {
	ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).MinHeight(em(c, 26)).Children(func() {
		muted(c, label).Grow(1).MinWidth(0)
		ui.Text(c, value).Font(monoFont).FontFeatures("tnum").Shrink(0)
	})
}

// trackLabel names a lane: its code, then what it holds.
func trackLabel(lane int) string {
	return [...]string{"CC", "T", "V2", "V1", "A1", "A2"}[lane] + "  " + strings.Split(locales.StudioTracks(), "|")[lane]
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
					at := cl.In
					if !cl.Freeze {
						span := time.Duration(sourceSpanMs(cl.Length.Milliseconds(), cl.Speed, false)) * time.Millisecond
						at += span * time.Duration(2*k+1) / time.Duration(2*num)
					}
					idx := min(len(m.frames)-1, int(float64(at)/float64(cl.Source)*float64(len(m.frames))))
					ui.Image(c.Key(k), m.frames[idx]).Width(w / float32(num)).HeightPercent(100).Fit(ui.Cover)
				}
			})
		} else if hasWave {
			ui.Box(c).Fill().Clip().Children(func() {
				span := max(time.Millisecond, time.Duration(sourceSpanMs(cl.Length.Milliseconds(), cl.Speed, false))*time.Millisecond)
				img := ui.Image(c, m.wave).Absolute().Left(-w * float32(cl.In) / float32(span)).Width(w * float32(cl.Source) / float32(span)).HeightPercent(100).Fit(ui.FillBox)
				if cl.Muted {
					img.Opacity(0.28)
				}
			})
		}
		// Draw fades, transition accent, and keyframe diamonds over the strip.
		if cl.FadeIn > 0 || cl.FadeOut > 0 || cl.Transition != "" || len(cl.Keyframes) > 0 {
			ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().Draw(func(pt *ui.Painter, r ui.Rect) {
				if cl.Length > 0 {
					if cl.FadeIn > 0 {
						fw := min(r.W, r.W*float32(cl.FadeIn)/float32(cl.Length))
						pt.Line(r.X, r.Y+r.H-1, r.X+fw, r.Y+1, 1.5, ui.Hex("#FFFFFF").Alpha(0.75))
					}
					if cl.FadeOut > 0 {
						fw := min(r.W, r.W*float32(cl.FadeOut)/float32(cl.Length))
						pt.Line(r.X+r.W-fw, r.Y+1, r.X+r.W, r.Y+r.H-1, 1.5, ui.Hex("#FFFFFF").Alpha(0.75))
					}
					for _, kf := range cl.Keyframes {
						kx := r.X + r.W*float32(kf)/float32(cl.Length)
						pt.Fill(ui.Rect{X: kx - 3, Y: r.Y + r.H - 8, W: 6, H: 6}, ui.Hex("#FFB84D"), 1.5)
					}
				}
				if cl.Transition != "" {
					pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: 4, H: r.H}, ui.Hex("#60A5FA").Alpha(0.9), 0)
				}
			})
		}
		if w > 40 {
			labelBar := ui.Row(c).Absolute().Top(0).Left(0).Right(0).Padding(em(c, 2), em(c, 6)).Gap(em(c, 5)).AlignItems(ui.Center)
			if hasFrames {
				// Scrim keeps white text readable over bright video thumbnails.
				labelBar.Background(ui.Hex("#0B0D12").Alpha(0.70))
			}
			labelBar.Children(func() {
				if cl.Muted {
					icon(c, "volume-x").Size(em(c, 11), em(c, 11)).TextColor(ui.Hex("#FFB84D")).Shrink(0)
				}
				ui.Text(c, cl.Name).FontSize(em(c, 11)).FontWeight(600).TextColor(ui.Hex("#FFFFFF")).SingleLine().MinWidth(0).Grow(1)
				if cl.Freeze && w >= em(c, 84) {
					ui.Text(c, locales.StudioFreezeBadge()).FontSize(em(c, 9.5)).FontWeight(700).TextColor(ui.Hex("#0B0D12")).
						Background(ui.Hex("#60A5FA")).Padding(0, em(c, 4)).Radius(em(c, 3)).SingleLine().Shrink(0)
				} else if rate := cl.Rate(); (math.Abs(rate-1) >= 0.02 || cl.SpeedCurve != "") && w >= em(c, 84) {
					tag := fmt.Sprintf("%.2g×", rate)
					if cl.SpeedCurve != "" && math.Abs(rate-1) < 0.02 {
						tag = "∿"
					}
					ui.Text(c, tag).Font(monoFont).FontSize(em(c, 9.5)).FontWeight(700).TextColor(ui.Hex("#0B0D12")).
						Background(ui.Hex("#FFB84D")).Padding(0, em(c, 4)).Radius(em(c, 3)).SingleLine().Shrink(0)
				}
				if cl.Reverse && w >= em(c, 96) {
					ui.Text(c, "⇄").FontSize(em(c, 10)).FontWeight(700).TextColor(ui.Hex("#FFFFFF")).Shrink(0)
				}
				if w >= em(c, 120) {
					ui.Text(c, timeline.Clock(cl.Length)).Font(monoFont).FontSize(em(c, 10)).FontFeatures("tnum").
						TextColor(ui.RGB(255, 255, 255).Alpha(0.85)).SingleLine().Shrink(0)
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
	p.edit.TrackHeaderWidth = trackHeaderWidth(c)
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
	n := p.node(p.sequence)
	p.edit.TrackLocked = func(lane int) bool {
		return n != nil && trackLocked(n.Tracks, lane)
	}
	p.edit.TrackDim = func(lane int) bool {
		if n == nil {
			return false
		}
		if lane >= laneMedia+2 {
			return trackMuted(n.Tracks, lane)
		}
		return trackHidden(n.Tracks, lane)
	}
	p.edit.TrackControls = func(c *ui.Context, lane int) {
		if n == nil {
			return
		}
		roleTip := trackRoleTip(lane)
		if lane >= laneMedia+2 {
			muted := trackMuted(n.Tracks, lane)
			glyph, tip := "volume-2", locales.StudioTrackMute()
			if muted {
				glyph, tip = "volume-x", locales.StudioTrackUnmute()
			}
			if roleTip != "" {
				tip += " · " + roleTip
			}
			b := toolIcon(c.Key(fmt.Sprintf("tm-%d", lane)), tip, glyph).Size(em(c, 22), em(c, 22)).Disabled(a.busy).OnClick(func() { p.toggleTrackMute(lane) })
			if muted {
				b.TextColor(c.Theme().Danger)
			}
		} else {
			hidden := trackHidden(n.Tracks, lane)
			glyph, tip := "eye", locales.StudioTrackHide()
			if hidden {
				glyph, tip = "eye-off", locales.StudioTrackShow()
			}
			if roleTip != "" {
				tip += " · " + roleTip
			}
			b := toolIcon(c.Key(fmt.Sprintf("th-%d", lane)), tip, glyph).Size(em(c, 22), em(c, 22)).Disabled(a.busy).OnClick(func() { p.toggleTrackHide(lane) })
			if hidden {
				b.TextColor(c.Theme().TextMuted.Alpha(0.55))
			}
		}
	}
	if n != nil {
		p.edit.RangeIn = time.Duration(n.RangeIn) * time.Millisecond
		p.edit.RangeOut = time.Duration(n.RangeOut) * time.Millisecond
		markers := make([]timeline.Marker, len(n.Markers))
		for k, m := range n.Markers {
			markers[k] = timeline.Marker{At: time.Duration(m.At) * time.Millisecond, Label: m.Label, Color: markerUIColor(c, look, m.Color)}
		}
		p.edit.Markers = markers
		p.edit.OnMarkerClick = func(k int) {
			if k >= 0 && k < len(n.Markers) && p.program != nil {
				a.seekProgram(time.Duration(n.Markers[k].At) * time.Millisecond)
			}
		}
	} else {
		p.edit.RangeIn, p.edit.RangeOut = 0, 0
		p.edit.Markers = nil
	}
	p.edit.ZoomHint = locales.StudioZoomHint()
	p.edit.Viewport = timelineViewport(c, w)
	if !a.anyModalOpen() && !p.edit.Dragging() {
		if !a.busy && !c.FocusTakesText() && !c.ShortcutRepeated() {
			chosenIdx, hasChosen := p.edit.Chosen()
			hasChosen = hasChosen && chosenIdx < len(p.clips) && !isCaption(p.clips[chosenIdx]) && !p.isLaneLocked(p.clips[chosenIdx].Track)
			mkIdx, hasMk := p.edit.ChosenMarker()
			switch {
			case c.Shortcut(ui.Cmd, ui.KeyB), c.Shortcut(0, ui.KeyS):
				p.splitAtPlayhead()
			case hasChosen && c.Shortcut(ui.Cmd, ui.KeyD):
				p.duplicateClip(chosenIdx)
			case c.Shortcut(0, ui.KeyF):
				p.freezeAtPlayhead()
			case c.Shortcut(0, ui.KeyQ):
				p.rippleTrimEdge(true)
			case c.Shortcut(0, ui.KeyW):
				p.rippleTrimEdge(false)
			case hasChosen && c.Shortcut(ui.Shift, ui.KeyDelete), hasChosen && c.Shortcut(ui.Shift, ui.KeyBackspace):
				cl := p.clips[chosenIdx]
				p.noteEdit(locales.StudioRipple())
				p.ripple(cl.Start, cl.End())
			case hasChosen && (c.Shortcut(0, ui.KeyDelete) || c.Shortcut(0, ui.KeyBackspace)):
				p.noteEdit(locales.StudioRemove())
				p.clips = slices.Delete(p.clips, chosenIdx, chosenIdx+1)
				p.edit.Select(-1)
				p.commitSequence()
			case hasMk && (c.Shortcut(0, ui.KeyDelete) || c.Shortcut(0, ui.KeyBackspace)):
				p.deleteMarker(mkIdx)
			case hasChosen && c.Shortcut(0, ui.KeyD):
				p.toggleDissolve(chosenIdx)
			case c.Shortcut(0, ui.KeyN):
				p.edit.SnapDisabled = !p.edit.SnapDisabled
			case c.Shortcut(0, ui.KeyM):
				p.addMarker(p.playhead)
			case (p.timelineHovered || p.monitorMode == 0 || p.splitMonitor) && c.Shortcut(0, ui.KeyI):
				p.setRangeIn(p.playhead)
			case (p.timelineHovered || p.monitorMode == 0 || p.splitMonitor) && c.Shortcut(0, ui.KeyO):
				p.setRangeOut(p.playhead)
			case (p.timelineHovered || p.monitorMode == 0 || p.splitMonitor) && c.Shortcut(ui.Alt, ui.KeyX):
				p.clearRange()
			case p.assetID != "" && c.Shortcut(ui.Shift, ui.KeyE):
				p.place(p.assetID, p.activeTargetFor(p.assets[p.assetID], p.libraryTab == 1), -1)
			case p.assetID != "" && c.Shortcut(0, ui.KeyE):
				p.place(p.assetID, p.activeTargetFor(p.assets[p.assetID], p.libraryTab == 1), p.playhead)
			case c.Shortcut(0, ui.KeyEscape):
				p.edit.Select(-1)
				p.edit.SelectMarker(-1)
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
		ok = ok && i < len(p.clips) && !isCaption(p.clips[i]) && !p.isLaneLocked(p.clips[i].Track)
		canSplit := p.canSplitAny()
		label, glyph := locales.PlayerPlay(), "play"
		if program != nil && program.Playing() {
			label, glyph = locales.PlayerPause(), "pause"
		}
		compact := w < em(c, 1220)
		// One recessed group holds the transport and history, as GoCut's
		// tool group; the edit commands follow, then what adds to the cut.
		toolGroup(c, func() {
			toolIcon(c, label, glyph).Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(label, "Space")).Disabled(program == nil).OnClick(a.toggleProgram)
			toolIcon(c, locales.EditorUndo(), "undo-2").Size(em(c, 28), em(c, 28)).Tooltip(p.undoTooltip()).Disabled(len(p.undo) == 0).OnClick(func() { p.history(false) })
			toolIcon(c, locales.EditorRedo(), "redo-2").Size(em(c, 28), em(c, 28)).Tooltip(p.redoTooltip()).Disabled(len(p.redo) == 0).OnClick(func() { p.history(true) })
		})
		ui.Box(c).Width(em(c, 4))
		if compact {
			toolIcon(c, locales.StudioSplit(), "scissors").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioSplit(), "S / Ctrl+B")).Disabled(a.busy || !canSplit).OnClick(func() { p.splitAtPlayhead() })
			toolIcon(c, locales.StudioDuplicateClip(), "copy-check").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioDuplicateClip(), "Ctrl+D")).Disabled(a.busy || !ok).OnClick(func() { p.duplicateClip(i) })
			toolIcon(c, locales.StudioFreeze(), "pause").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioFreezeHint(), "F")).Disabled(a.busy || len(p.clips) == 0).OnClick(func() { p.freezeAtPlayhead() })
			toolIcon(c, locales.StudioRemove(), "trash-2").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioRemove(), "Delete")).Disabled(a.busy || !ok).OnClick(func() {
				p.noteEdit(locales.StudioRemove())
				p.clips = slices.Delete(p.clips, i, i+1)
				p.edit.Select(-1)
				p.commitSequence()
			})
		} else {
			toolCommand(c, locales.StudioSplitShort(), "scissors", "S", a.busy || !canSplit).Label(locales.StudioSplit()).Tooltip(tooltipWithShortcut(locales.StudioSplit(), "S / Ctrl+B")).OnClick(func() { p.splitAtPlayhead() })
			toolIcon(c, locales.StudioDuplicateClip(), "copy-check").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioDuplicateClip(), "Ctrl+D")).Disabled(a.busy || !ok).OnClick(func() { p.duplicateClip(i) })
			toolIcon(c, locales.StudioFreeze(), "pause").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioFreezeHint(), "F")).Disabled(a.busy || len(p.clips) == 0).OnClick(func() { p.freezeAtPlayhead() })
			toolCommand(c, locales.StudioRemove(), "trash-2", "Delete", a.busy || !ok).OnClick(func() {
				p.noteEdit(locales.StudioRemove())
				p.clips = slices.Delete(p.clips, i, i+1)
				p.edit.Select(-1)
				p.commitSequence()
			})
		}
		ui.Box(c).Width(1).Height(em(c, 18)).Background(look.hairline).Margin(0, em(c, 4))
		if compact {
			toolIcon(c, locales.StudioAddTitle(), "type").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioAddTitle(), "T")).Disabled(a.busy || p.node(p.sequence) == nil).OnClick(func() { a.addTitle(0) })
			toolIcon(c, locales.StudioAddMarker(), "info").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioAddMarker(), "M")).Disabled(a.busy || p.node(p.sequence) == nil).OnClick(func() { p.addMarker(p.playhead) })
			toolIcon(c, locales.StudioAutoCaptions(), "subtitles").Size(em(c, 28), em(c, 28)).Disabled(a.busy || a.mediaPath == "").OnClick(a.autoCaptions)
			toolIcon(c, locales.StudioRemoveSilence(), "soundwave").Size(em(c, 28), em(c, 28)).Tooltip(actionTooltip(locales.StudioRemoveSilenceHint(), locales.StudioRemoveSilenceUnavailable(), !canCut)).Disabled(a.busy || !canCut).OnClick(a.removeSilence)
			toolIcon(c, locales.StudioMusic(), "music").Size(em(c, 28), em(c, 28)).Disabled(a.busy).OnClick(a.addMusic)
		} else {
			toolCommand(c, locales.StudioAddTitle(), "type", "T", a.busy || p.node(p.sequence) == nil).OnClick(func() { a.addTitle(0) })
			toolIcon(c, locales.StudioAddMarker(), "info").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioAddMarker(), "M")).Disabled(a.busy || p.node(p.sequence) == nil).OnClick(func() { p.addMarker(p.playhead) })
			toolCommand(c, locales.StudioAutoCaptions(), "subtitles", "", a.busy || a.mediaPath == "").OnClick(a.autoCaptions)
			toolCommand(c, locales.StudioRemoveSilence(), "soundwave", "", a.busy || !canCut).Tooltip(actionTooltip(locales.StudioRemoveSilenceHint(), locales.StudioRemoveSilenceUnavailable(), !canCut)).OnClick(a.removeSilence)
			toolCommand(c, locales.StudioMusic(), "music", "", a.busy).OnClick(a.addMusic)
		}
		ui.Box(c).Width(1).Height(em(c, 18)).Background(look.hairline).Margin(0, em(c, 4))
		snapBtn := toolIcon(c, locales.StudioSnap(), "locate-fixed").Size(em(c, 28), em(c, 28)).
			Tooltip(tooltipWithShortcut(locales.StudioSnap()+" · "+locales.StudioSnapHint(), "N")).
			OnClick(func() { p.edit.SnapDisabled = !p.edit.SnapDisabled })
		if !p.edit.SnapDisabled {
			snapBtn.Background(look.selected).TextColor(navigationInk(c.Theme()))
		}
		if w >= em(c, 1360) {
			toolCommand(c, locales.StudioFit(), "maximize", "Ctrl+0", false).OnClick(func() { p.edit.Fit(p.edit.Viewport, p.end()) })
		} else {
			toolIcon(c, locales.StudioFit(), "maximize").Size(em(c, 28), em(c, 28)).Tooltip(tooltipWithShortcut(locales.StudioFit(), "Ctrl+0")).OnClick(func() { p.edit.Fit(p.edit.Viewport, p.end()) })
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
	px, py, over := pane.PointerPosition()
	p.timelineHovered = over || pane.Hovered()
	p.clips = slices.DeleteFunc(p.clips, isCaption)
	p.splitTitles()
	p.syncClipExtras()
	if len(p.clips) == 0 {
		headerW := trackHeaderWidth(c)
		topY := t.Space(11) + t.Space(7)
		hintText := locales.StudioEmptyTimelineHint()
		hintColor := c.Theme().TextMuted.Alpha(0.75)
		hintSize := em(c, captionSize)
		pane.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			availW := r.W - headerW - 24
			availH := r.H - topY
			if availW < 180 || availH < 48 {
				return
			}
			shaped := ui.ShapeText(hintText, ui.Font{Size: hintSize, Weight: 500}, availW)
			tw, th := shaped.Size()
			pt.TextLayout(shaped, r.X+headerW+(r.W-headerW-tw)/2, r.Y+topY+(availH-th)/2, hintColor)
		})
	}
	if v, ok := ui.Drop[binItem](pane); ok && !a.busy {
		p.assetID = v.id
		m := p.assets[v.id]
		target := p.dropTargetForLane(m, py, t.Space(11)+t.Space(7), p.edit.LaneHeight, p.libraryTab == 1)
		_ = px
		p.place(v.id, target, p.playhead)
	}
	if item, ok := ui.DragOver[binItem](pane); ok {
		pane.Border(2, c.Theme().Accent)
		if m := p.assets[item.id]; m != nil {
			target := p.dropTargetForLane(m, py, t.Space(11)+t.Space(7), p.edit.LaneHeight, p.libraryTab == 1)
			tracks := placeTracks(m, target)
			topY := t.Space(11) + t.Space(7)
			laneH := p.edit.LaneHeight
			accent := c.Theme().Accent.Alpha(0.16)
			pane.DrawOver(func(pt *ui.Painter, r ui.Rect) {
				for _, tr := range tracks {
					ly := r.Y + topY + float32(tr+laneMedia)*laneH
					pt.Fill(ui.Rect{X: r.X, Y: ly, W: r.W, H: laneH}, accent, 0)
				}
			})
		}
	}
	p.edit.Tools = nil
	p.commitSequence()
	if before != p.playhead && program != nil {
		program.Seek(p.playhead)
	}
	a.syncProgram()
}
