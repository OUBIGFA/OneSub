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
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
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
	return m != nil && (isVideoTrackID(track) && m.video || isAudioTrackID(track) && m.audio)
}

func newStudioAsset(path string, info media.Info) *studioAsset {
	m := &studioAsset{path: path, length: info.DurationMs(), video: info.HasVideo(), info: info}
	m.audio = slices.ContainsFunc(info.Streams, func(s media.Stream) bool { return s.CodecType == "audio" })
	if st, err := os.Stat(path); err == nil {
		m.fileSize = st.Size()
		m.modTime = st.ModTime().UnixNano()
	}
	return m
}

func (p *productionState) recordAsset(id, path string, info media.Info) {
	p.assets[id] = newStudioAsset(path, info)
}

func (a *NativeApp) loadStrip(id string, m *studioAsset) {
	if m.loading || m.path == "" || a.ffmpeg == "" {
		return
	}
	a.generateAssetProxy(id)
	if a.win == nil {
		return
	}
	m.loading = true
	ff, probe := a.ffmpeg, a.probe
	// The worker cache is listed and cleaned with the other caches.
	cache := filepath.Join(a.dataRoot, "cache", "worker", "previews")
	src := *m
	publish := func(apply func(*studioAsset)) {
		a.update(func() {
			p := &a.production
			if p.assets[id] != m {
				return
			}
			wasVideo := m.video
			apply(m)
			// Reopened projects learn the stream type asynchronously.
			if !wasVideo && m.video {
				a.generateAssetProxy(id)
			}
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
		if isCaption(*cl) || isTitle(*cl) {
			continue
		}
		ex := clipExtra(cl)
		if prevIdx, dup := seen[ex]; dup {
			left := p.clips[prevIdx]
			shift := (cl.Start - left.Start).Milliseconds()
			cp := cloneSequenceClip(*ex)
			cp.ID = newSequenceClipID()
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

func (p *productionState) normalizeClipExtraIDs() {
	var clips []sequenceClip
	var extras []*sequenceClip
	for i := range p.clips {
		if isCaption(p.clips[i]) || isTitle(p.clips[i]) {
			continue
		}
		ex := clipExtra(&p.clips[i])
		clips = append(clips, *ex)
		extras = append(extras, ex)
	}
	normalizeSequenceClipIDs(clips)
	for i, ex := range extras {
		ex.ID = clips[i].ID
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
	vCount, aCount := sequenceTrackCounts(n)
	for _, cl := range n.Clips {
		gain := 1.0
		if cl.Gain != nil {
			gain = *cl.Gain
		}
		lane := trackIDToLane(cl.Track, vCount, aCount)
		if lane < laneMedia {
			continue
		}
		cp := cloneSequenceClip(cl)
		name := ""
		if cp.Adjustment {
			name = locales.StudioAdjustmentLayer()
		} else if cp.hasCompound() {
			name = locales.StudioCompoundClip()
		}
		p.clips = append(p.clips, timeline.Clip{
			Input:      cl.Source,
			Track:      lane,
			Name:       name,
			Start:      time.Duration(cl.Start) * time.Millisecond,
			In:         time.Duration(cl.In) * time.Millisecond,
			Length:     time.Duration(cl.Length) * time.Millisecond,
			Gain:       gain,
			Speed:      effectiveSpeed(cl.Speed),
			SpeedCurve: cl.SpeedCurve,
			Reverse:    cl.Reverse,
			Freeze:     cl.Freeze,
			Muted:      cl.Muted,
			Disabled:   cl.Disabled,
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

func trackHeaderWidth() float32 {
	c := ui.Current()
	t := *c.Theme()
	t.Spacing = em(4)
	if h := c.Size().Get().Height; h < em(760) {
		t.Spacing = em(3)
	}
	return max(em(146), t.FontSize*11.2)
}

func timelineViewport(w float32) float32 {
	return max(1, w-trackHeaderWidth()-2)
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
	p.normalizeClipExtraIDs()
	vCount, aCount := sequenceTrackCounts(n)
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
		ex := clipExtra(&c)
		isSynthetic := c.Input < 0 && (ex.Adjustment || ex.hasCompound())
		if c.Input < 0 && !isSynthetic {
			continue
		}
		track := laneToTrackID(c.Track, vCount, aCount)
		if !isSynthetic {
			if m := p.source(c.Input); track < 0 || m != nil && m.length > 0 && !m.canPlace(track) {
				p.restoreTimeline(n)
				return
			}
		} else if track < 0 {
			p.restoreTimeline(n)
			return
		}
		isAudio := isAudioTrackID(track)
		cl := cloneSequenceClip(*ex)
		cl.Source = c.Input
		cl.Track = track
		cl.Start = c.Start.Milliseconds()
		cl.Length = c.Length.Milliseconds()
		cl.In = c.In.Milliseconds()
		cl.Gain = nil
		if isAudio && c.Gain != 1 {
			gain := c.Gain
			cl.Gain = &gain
		}
		cl.Muted = isAudio && c.Muted
		cl.Disabled = c.Disabled
		if spd := effectiveSpeed(c.Speed); math.Abs(spd-1) >= 1e-4 {
			cl.Speed = spd
		} else {
			cl.Speed = 0
		}
		cl.SpeedCurve = ""
		if !isAudio {
			cl.SpeedCurve = c.SpeedCurve
		}
		cl.Reverse = c.Reverse
		cl.Freeze = !isAudio && c.Freeze
		cl.FadeIn = min(max(int64(0), c.FadeIn.Milliseconds()), cl.Length)
		cl.FadeOut = min(max(int64(0), c.FadeOut.Milliseconds()), cl.Length)
		cl.Fill = !isAudio && c.Fill
		if isAudio {
			cl.Opacity = nil
			cl.Scale, cl.PosX, cl.PosY, cl.Rotation = 0, 0, 0, 0
			cl.FlipH, cl.FlipV = false, false
			cl.Look, cl.Adjust, cl.Effect, cl.EffectAmt = "", nil, "", 0
			cl.LUTPath, cl.LUTIntensity, cl.Adjustment = "", 0, false
			cl.Transition, cl.TransDur = "", 0
			cl.BlendMode, cl.MaskKind, cl.MaskSize, cl.MaskFeather, cl.MaskInvert = "", "", 0, 0, false
		} else {
			cl.Transition = c.Transition
			if cl.Transition == "" {
				cl.TransDur = 0
			}
			cl.EQ, cl.Duck, cl.Denoise, cl.DenoiseAmt, cl.VoiceEnhance = "", false, false, 0, false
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
		vTracks:    n.VideoTracks,
		aTracks:    n.AudioTracks,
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
		vTracks:    n.VideoTracks,
		aTracks:    n.AudioTracks,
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
	n.VideoTracks, n.AudioTracks = last.vTracks, last.aTracks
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
	if target >= 100 {
		if m.canPlace(target) {
			return []int{target}
		}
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

// A linked placement is atomic: a locked destination blocks both clips.
func (p *productionState) placementTracks(m *studioAsset, target int) []int {
	tracks := placeTracks(m, target)
	vCount, aCount := p.trackCounts()
	for _, track := range tracks {
		lane := trackIDToLane(track, vCount, aCount)
		if lane < laneMedia || p.isLaneLocked(lane) {
			return nil
		}
	}
	return tracks
}

func (p *productionState) placementPreview(m *studioAsset, target int, at time.Duration) (dest time.Duration, appended, ok bool) {
	tracks := p.placementTracks(m, target)
	_, d, _ := p.clipPlacementSpan(m)
	n := p.node(p.sequence)
	if len(tracks) == 0 || d <= 0 || n == nil {
		return 0, false, false
	}
	vCount, aCount := sequenceTrackCounts(n)
	end := time.Duration(0)
	free := at >= 0
	for _, c := range p.clips {
		if c.Track >= laneMedia && slices.Contains(tracks, laneToTrackID(c.Track, vCount, aCount)) {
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
	inDur, d, srcTotal := p.clipPlacementSpan(m)
	dest, _, ok := p.placementPreview(m, target, at)
	if !ok {
		return
	}
	input := slices.Index(n.Inputs, id)
	if input < 0 {
		input = len(n.Inputs)
		n.Inputs = append(n.Inputs, id)
	}
	name := p.assetName(id)
	vCount, aCount := sequenceTrackCounts(n)
	for _, track := range tracks {
		lane := trackIDToLane(track, vCount, aCount)
		if lane < laneMedia {
			continue
		}
		p.clips = append(p.clips, timeline.Clip{Input: input, Name: name, Track: lane, Start: dest, In: inDur, Length: d, Source: srcTotal, Gain: 1, Speed: 1, Opacity: 1, Extra: &sequenceClip{}})
	}
	p.noteEdit(locales.StudioPlace())
	p.edit.Select(len(p.clips) - len(tracks))
	p.commitSequence()
}

func (a *NativeApp) importAssets() {
	a.addStudioMedia(nil)
}

func (a *NativeApp) addStudioMedia(paths []string) {
	probe, ff, stills := a.probe, a.ffmpeg, filepath.Join(a.dataRoot, "cache", "worker", "stills")
	a.runEdit(locales.StudioImportMedia(), func(ctx context.Context) (func(), error) {
		var err error
		if len(paths) == 0 {
			paths, err = a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.StudioImportMedia(), Multiple: true})
			if err != nil || len(paths) == 0 {
				return nil, err
			}
		}
		// Pictures become still clips; the library shows their own names.
		names := map[string]string{}
		paths = slices.Clone(paths)
		for i, path := range paths {
			if isStillFile(path) {
				if paths[i], err = stillClip(ctx, ff, stills, path); err != nil {
					return nil, err
				}
				names[paths[i]] = filepath.Base(path)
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
			a.initProduction()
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
				if name := names[path]; name != "" {
					p.node(id).Name = name
				}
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
	})
}

type binItem struct{ id, soundID string }

func (item binItem) asset(p *productionState) *studioAsset {
	if item.soundID != "" {
		return &studioAsset{audio: true}
	}
	return p.assets[item.id]
}

func inspectorRow(label, value string) {
	ui.Row().Style(style.Gap(em(10)), style.Align(style.Center), style.MinHeight(em(22))).Children(func() {
		muted(label).Style(style.Grow(1), style.MinWidth(0))
		ui.Text(value).Style(style.Font(monoFont), style.FontFeatures("tnum"), style.NoShrink(true))
	})
}

// trackLabelDynamic names any lane across dynamically added video and audio tracks.
func trackLabelDynamic(lane, vCount, aCount int) string {
	base := strings.Split(locales.StudioTracks(), "|")
	if lane == laneCaption {
		return "CC  " + base[0]
	}
	if lane == laneTitle {
		return "T  " + base[1]
	}
	tid := laneToTrackID(lane, vCount, aCount)
	if o := videoTrackOrder(tid); o > 0 {
		if o == 1 && len(base) > 3 {
			return "V1  " + base[3]
		}
		if o == 2 && len(base) > 2 {
			return "V2  " + base[2]
		}
		return fmt.Sprintf("V%d", o)
	}
	if o := audioTrackOrder(tid); o > 0 {
		if o == 1 && len(base) > 4 {
			return "A1  " + base[4]
		}
		if o == 2 && len(base) > 5 {
			return "A2  " + base[5]
		}
		return fmt.Sprintf("A%d", o)
	}
	return ""
}

func trackLabel(lane int) string {
	return trackLabelDynamic(lane, 2, 2)
}

func trackControlBadge(key, code, tip string, active bool, activeColor style.Color, disabled bool, click func()) ui.Element {
	look := studioColors()
	b := ui.ButtonBase().Key(key).Style(style.Width(em(18)), style.Height(em(18)), style.Radius(em(4)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(tip).Tooltip(tip).Disabled(disabled).OnClick(viewAction(click))
	bg := look.well
	fg := style.Palette.TextMuted
	if active {
		bg = activeColor.Alpha(0.22)
		fg = activeColor
	} else if !disabled {
		b.Style(style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)))
	}
	b.Style(style.Background(bg)).Style(style.TextColor(fg)).Children(func() {
		ui.Text(code).Style(style.Font(monoFont), style.FontSize(em(10)), style.FontWeight(700), style.SingleLine(true))
	})
	return b
}

func (p *productionState) strip(cl timeline.Clip, w, h float32) {
	if cl.Input < 0 {
		// Titles and captions show their words, as an editor's text clips.
		if w > 16 {
			ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip), style.Padding(0, em(6)), style.Gap(em(6)), style.Align(style.Center)).PassThrough(true).Children(func() {
				if isTitle(cl) && w > 40 {
					icon("type").Style(style.Width(em(12)), style.Height(em(12)), style.TextColor(style.RGB(255, 255, 255).Alpha(0.85)), style.NoShrink(true))
				}
				ui.Text(cl.Name).Style(style.FontSize(em(11)), style.FontWeight(600), style.TextColor(style.Hex("#FFFFFF")), style.SingleLine(true), style.MinWidth(0))
			})
		}
		return
	}
	m := p.source(cl.Input)
	vCount, aCount := p.trackCounts()
	track := laneToTrackID(cl.Track, vCount, aCount)
	isV := isVideoTrackID(track)
	isA := isAudioTrackID(track)
	box := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip)).PassThrough(true)
	hasFrames := m != nil && cl.Source > 0 && isV && len(m.frames) > 0
	hasWave := m != nil && cl.Source > 0 && isA && m.wave != nil
	if !hasFrames && !hasWave {
		seed := float64(cl.Input*31 + int(cl.Start.Milliseconds()/200) + len(cl.Name)*7)
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			if isV {
				step := max(float32(36), r.H*1.35)
				for fx := r.X + step; fx < r.X+r.W-4; fx += step {
					pt.Line(fx, r.Y+1, fx, r.Y+r.H-1, 1, style.RGB(0, 0, 0).Alpha(0.24))
				}
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 6, W: r.W, H: 6}, style.RGB(0, 0, 0).Alpha(0.18), 0)
			} else {
				barW := float32(3)
				gap := float32(2)
				baseY := r.Y + r.H - 3
				maxH := max(float32(6), r.H*0.52)
				for bx := r.X + 4; bx < r.X+r.W-4; bx += barW + gap {
					phase := seed + float64(bx-r.X)*0.11
					amp := 0.28 + 0.72*math.Abs(math.Sin(phase)*0.65+math.Cos(phase*2.3)*0.35)
					bh := max(float32(3), float32(amp)*maxH)
					pt.Fill(ui.Rect{X: bx, Y: baseY - bh, W: barW, H: bh}, style.RGB(255, 255, 255).Alpha(0.32), 1)
				}
			}
		})
	}
	box.Children(func() {
		if hasFrames {
			num := max(1, min(128, int(math.Ceil(float64(w/max(16, h*1.1))))))
			ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				for k := range num {
					at := cl.In
					if !cl.Freeze {
						span := time.Duration(sourceSpanMs(cl.Length.Milliseconds(), cl.Speed, false)) * time.Millisecond
						at += span * time.Duration(2*k+1) / time.Duration(2*num)
					}
					idx := min(len(m.frames)-1, int(float64(at)/float64(cl.Source)*float64(len(m.frames))))
					ui.Image(m.frames[idx]).Fit(ui.Cover).Key(k).Style(style.Width(w/float32(num)), style.Height(style.Percent(100)))
				}
			})
		} else if hasWave {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip)).Children(func() {
				span := max(time.Millisecond, time.Duration(sourceSpanMs(cl.Length.Milliseconds(), cl.Speed, false))*time.Millisecond)
				img := ui.Image(m.wave).Fit(ui.FillBox).Style(style.Position(style.Absolute), style.Left(-w*float32(cl.In)/float32(span)), style.Width(w*float32(cl.Source)/float32(span)), style.Height(style.Percent(100)))
				if cl.Muted {
					img.Style(ui.LiveOpacity(0.28))
				}
			})
		}
		// Draw fades, transition accent, and keyframe diamonds over the strip.
		if cl.FadeIn > 0 || cl.FadeOut > 0 || cl.Transition != "" || len(cl.Keyframes) > 0 {
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).PassThrough(true).Draw(func(pt *ui.Painter, r ui.Rect) {
				if cl.Length > 0 {
					if cl.FadeIn > 0 {
						fw := min(r.W, r.W*float32(cl.FadeIn)/float32(cl.Length))
						pt.Line(r.X, r.Y+r.H-1, r.X+fw, r.Y+1, 1.5, style.Hex("#FFFFFF").Alpha(0.75))
					}
					if cl.FadeOut > 0 {
						fw := min(r.W, r.W*float32(cl.FadeOut)/float32(cl.Length))
						pt.Line(r.X+r.W-fw, r.Y+1, r.X+r.W, r.Y+r.H-1, 1.5, style.Hex("#FFFFFF").Alpha(0.75))
					}
					for _, kf := range cl.Keyframes {
						kx := r.X + r.W*float32(kf)/float32(cl.Length)
						pt.Fill(ui.Rect{X: kx - 3, Y: r.Y + r.H - 8, W: 6, H: 6}, style.Hex("#FFB84D"), 1.5)
					}
				}
				if cl.Transition != "" {
					pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: 4, H: r.H}, style.Hex("#60A5FA").Alpha(0.9), 0)
				}
			})
		}
		if w > 40 {
			labelBar := ui.Row().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Padding(em(2), em(6)), style.Gap(em(5)), style.Align(style.Center))
			if hasFrames {
				// Scrim keeps white text readable over bright video thumbnails.
				labelBar.Style(style.Background(style.Hex("#0B0D12").Alpha(0.70)))
			}
			labelBar.Children(func() {
				if cl.Muted {
					icon("volume-x").Style(style.Width(em(11)), style.Height(em(11)), style.TextColor(style.Hex("#FFB84D")), style.NoShrink(true))
				}
				ui.Text(cl.Name).Style(style.FontSize(em(11)), style.FontWeight(600), style.TextColor(style.Hex("#FFFFFF")), style.SingleLine(true), style.MinWidth(0), style.Grow(1))
				if cl.Freeze && w >= em(84) {
					ui.Text(locales.StudioFreezeBadge()).Style(style.FontSize(em(9.5)), style.FontWeight(700), style.TextColor(style.Hex("#0B0D12")), style.Background(style.Hex("#60A5FA")), style.Padding(0, em(4)), style.Radius(em(3)), style.SingleLine(true), style.NoShrink(true))
				} else if rate := cl.Rate(); (math.Abs(rate-1) >= 0.02 || cl.SpeedCurve != "") && w >= em(84) {
					tag := fmt.Sprintf("%.2g×", rate)
					if cl.SpeedCurve != "" && math.Abs(rate-1) < 0.02 {
						tag = "∿"
					}
					ui.Text(tag).Style(style.Font(monoFont), style.FontSize(em(9.5)), style.FontWeight(700), style.TextColor(style.Hex("#0B0D12")), style.Background(style.Hex("#FFB84D")), style.Padding(0, em(4)), style.Radius(em(3)), style.SingleLine(true), style.NoShrink(true))
				}
				if cl.Reverse && w >= em(96) {
					ui.Text("⇄").Style(style.FontSize(em(10)), style.FontWeight(700), style.TextColor(style.Hex("#FFFFFF")), style.NoShrink(true))
				}
				if w >= em(120) {
					ui.Text(timeline.Clock(cl.Length)).Style(style.Font(monoFont), style.FontSize(em(10)), style.FontFeatures("tnum"), style.TextColor(style.RGB(255, 255, 255).Alpha(0.85)), style.SingleLine(true), style.NoShrink(true))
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

func (a *NativeApp) sequenceView(look studio, w, h, height float32) {
	c := ui.Current()
	p := &a.production
	t := *c.Theme()
	t.Spacing = em(3.5)
	if h < em(760) {
		t.Spacing = em(3)
	}
	n := p.node(p.sequence)
	vCount, aCount := sequenceTrackCounts(n)
	totalLanes := laneMedia + vCount + aCount
	labels := make([]string, totalLanes)
	palette := make([]style.Color, totalLanes)
	palette[laneCaption] = look.trackSlate
	palette[laneTitle] = look.trackRose
	for i := range labels {
		labels[i] = trackLabelDynamic(i, vCount, aCount)
		if n != nil && i < len(n.Tracks) && n.Tracks[i].Name != "" {
			labels[i] += " · " + n.Tracks[i].Name
		}
		if i >= laneMedia {
			tid := laneToTrackID(i, vCount, aCount)
			if o := videoTrackOrder(tid); o > 0 {
				if o == 1 {
					palette[i] = look.trackSteel
				} else if o%2 == 0 {
					palette[i] = look.trackViolet
				} else {
					palette[i] = look.trackViolet.Mix(look.trackSteel, 0.45)
				}
			} else if o := audioTrackOrder(tid); o > 0 {
				if o == 1 {
					palette[i] = look.trackTeal
				} else if o%2 == 0 {
					palette[i] = look.trackAmber
				} else {
					palette[i] = look.trackTeal.Mix(look.trackAmber, 0.45)
				}
			}
		}
	}
	p.edit.ZoomLabel = locales.StudioZoom()
	fitRows := min(totalLanes, 6)
	p.edit.LaneHeight = max(em(30), (height-em(54)-t.Space(9))/float32(fitRows))
	p.edit.MinLaneHeight = em(28)
	p.edit.MaxLaneHeight = em(220)
	scaleUnit := em(1)
	if scaleUnit <= 0 {
		scaleUnit = 1
	}
	if n != nil {
		if cap(p.edit.LaneHeights) < totalLanes {
			p.edit.LaneHeights = make([]float32, totalLanes)
		} else {
			p.edit.LaneHeights = p.edit.LaneHeights[:totalLanes]
		}
		for i := range totalLanes {
			ch := trackCustomHeight(n.Tracks, i)
			if ch > 0 {
				p.edit.LaneHeights[i] = float32(ch) * scaleUnit
			} else {
				p.edit.LaneHeights[i] = 0
			}
		}
	} else {
		p.edit.LaneHeights = nil
	}
	applyTrackHeight := func(lane int, baseH float64, pushUndo bool) {
		if n == nil || lane < 0 || lane >= totalLanes {
			return
		}
		if pushUndo {
			p.pushNodeEdit(locales.StudioResetTrackHeight())
		}
		ensureTrackStatesN(&n.Tracks, totalLanes)
		if baseH <= 0 {
			n.Tracks[lane].Height = 0
		} else {
			n.Tracks[lane].Height = math.Round(clampF(baseH, 28, 220))
		}
	}
	p.edit.OnLaneResize = func(lane int, heightDIP float32, done bool) {
		if n == nil || lane < 0 || lane >= totalLanes {
			return
		}
		if !p.trackResizePushed {
			p.pushNodeEdit(locales.StudioResetTrackHeight())
			p.trackResizePushed = true
		}
		baseH := float64(0)
		if heightDIP > 0 {
			baseH = float64(heightDIP / scaleUnit)
		}
		applyTrackHeight(lane, baseH, false)
		if done {
			p.trackResizePushed = false
		}
	}
	p.edit.OnTrackHeader = func(lane int, el ui.Element) {
		if n == nil || lane < 0 || lane >= totalLanes {
			return
		}
		contextCommands(el, menuContent{
			ItemsFunc: func() []commandItem {
				hasCustom := trackCustomHeight(n.Tracks, lane) > 0
				anyCustom := false
				for k := range totalLanes {
					if trackCustomHeight(n.Tracks, k) > 0 {
						anyCustom = true
						break
					}
				}
				return []commandItem{
					{Key: "compact", Label: locales.StudioTrackHeightCompact()},
					{Key: "standard", Label: locales.StudioTrackHeightStandard()},
					{Key: "tall", Label: locales.StudioTrackHeightTall()},
					{Divider: true},
					{Key: "reset", Label: locales.StudioResetTrackHeight(), Disabled: !hasCustom},
					{Key: "reset-all", Label: locales.StudioResetAllTrackHeights(), Disabled: !anyCustom},
				}
			},
		}, func(chosen string) {
			switch chosen {
			case "compact":
				applyTrackHeight(lane, 32, true)
			case "standard", "reset":
				applyTrackHeight(lane, 0, true)
			case "tall":
				applyTrackHeight(lane, 96, true)
			case "reset-all":
				p.pushNodeEdit(locales.StudioResetAllTrackHeights())
				ensureTrackStatesN(&n.Tracks, totalLanes)
				for k := range totalLanes {
					n.Tracks[k].Height = 0
				}
			}
		})
	}
	p.edit.TrackHeaderWidth = trackHeaderWidth()
	p.edit.FormatPlayhead = func(d time.Duration) string { return stamp(d.Seconds()) }
	p.edit.ResolveOverlap = insertTimelineClip
	p.edit.LinkedClip = p.linkedPartner
	p.edit.ExternalShortcuts = true
	p.edit.TargetTrack = func(from, to int) int {
		switch {
		case from == laneTitle:
			return laneTitle
		case isVideoLane(from, vCount):
			return min(laneMedia+vCount-1, max(laneMedia, to))
		}
		return min(totalLanes-1, max(laneMedia+vCount, to))
	}
	p.edit.Locked = isCaption
	p.edit.TrackLocked = func(lane int) bool {
		return n != nil && trackLocked(n.Tracks, lane)
	}
	p.edit.TrackDim = func(lane int) bool {
		if n == nil {
			return false
		}
		if isAudioLane(lane, vCount) {
			return audioTrackEffectiveMuted(n.Tracks, lane, vCount, aCount)
		}
		return trackHidden(n.Tracks, lane)
	}
	p.edit.TrackControls = func(lane int) {
		if n == nil {
			return
		}
		ui.Row().Style(style.Gap(em(3)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			if isAudioLane(lane, vCount) {
				muted := trackMuted(n.Tracks, lane)
				solo := trackSolo(n.Tracks, lane)
				locked := trackLocked(n.Tracks, lane)
				mTip := locales.StudioTrackMute()
				if muted {
					mTip = locales.StudioTrackUnmute()
				}
				sTip := locales.StudioTrackSolo()
				if solo {
					sTip = locales.StudioTrackUnsolo()
				}
				lTip := locales.StudioTrackLock()
				if locked {
					lTip = locales.StudioTrackUnlock()
				}
				trackControlBadge(fmt.Sprintf("tm-%d", lane), "M", mTip, muted, style.Palette.Danger, false, func() { p.toggleTrackMute(lane) })
				trackControlBadge(fmt.Sprintf("ts-%d", lane), "S", sTip, solo, style.Palette.Warning, false, func() { p.toggleTrackSolo(lane) })
				trackControlBadge(fmt.Sprintf("tl-%d", lane), "L", lTip, locked, style.Palette.Accent, false, func() { p.toggleTrackLock(lane) })
				if p.canRemoveTrack(lane) {
					trackControlBadge(fmt.Sprintf("tr-%d", lane), "×", locales.StudioRemoveTrack(), false, style.Palette.Danger, false, func() { p.removeTrack(lane) })
				}
				return
			}
			hidden := trackHidden(n.Tracks, lane)
			hTip := locales.StudioTrackHide()
			if hidden {
				hTip = locales.StudioTrackShow()
			}
			trackControlBadge(fmt.Sprintf("th-%d", lane), "H", hTip, hidden, style.Palette.TextMuted, false, func() { p.toggleTrackHide(lane) })
			if lane > laneCaption {
				locked := trackLocked(n.Tracks, lane)
				lTip := locales.StudioTrackLock()
				if locked {
					lTip = locales.StudioTrackUnlock()
				}
				trackControlBadge(fmt.Sprintf("tl-%d", lane), "L", lTip, locked, style.Palette.Accent, false, func() { p.toggleTrackLock(lane) })
			}
			if p.canRemoveTrack(lane) {
				trackControlBadge(fmt.Sprintf("tr-%d", lane), "×", locales.StudioRemoveTrack(), false, style.Palette.Danger, false, func() { p.removeTrack(lane) })
			}
		})
	}
	if n != nil {
		p.edit.RangeIn = time.Duration(n.RangeIn) * time.Millisecond
		p.edit.RangeOut = time.Duration(n.RangeOut) * time.Millisecond
		markers := make([]timeline.Marker, len(n.Markers))
		for k, m := range n.Markers {
			markers[k] = timeline.Marker{At: time.Duration(m.At) * time.Millisecond, Label: m.Label, Color: markerUIColor(look, m.Color)}
		}
		p.edit.Markers = markers
	} else {
		p.edit.RangeIn, p.edit.RangeOut = 0, 0
		p.edit.Markers = nil
	}
	p.edit.ZoomHint = locales.StudioZoomHint()
	p.edit.Viewport = timelineViewport(w)
	if !a.anyModalOpen() && !p.edit.Dragging() {
		if !c.FocusTakesText() && !c.ShortcutRepeated() {
			chosenIdx, hasChosen := p.edit.Chosen()
			hasChosen = hasChosen && chosenIdx < len(p.clips) && !isCaption(p.clips[chosenIdx]) && !p.isLaneLocked(p.clips[chosenIdx].Track)
			mkIdx, hasMk := p.edit.ChosenMarker()
			ui.Shortcut(0, ui.KeyV, viewAction(func() {
				p.edit.Tool = timeline.ToolSelect
			}))
			ui.Shortcut(0, ui.KeyB, viewAction(func() {
				if p.edit.Tool == timeline.ToolRazor {
					p.edit.Tool = timeline.ToolSelect
				} else {
					p.edit.Tool = timeline.ToolRazor
				}
			}))
			ui.Shortcut(0, ui.KeyH, viewAction(func() {
				if p.edit.Tool == timeline.ToolHand {
					p.edit.Tool = timeline.ToolSelect
				} else {
					p.edit.Tool = timeline.ToolHand
				}
			}))
			ui.Shortcut(ui.Cmd, ui.KeyA, viewAction(func() {
				p.edit.SelectAll(p.clips, func(cl timeline.Clip) bool { return p.isLaneLocked(cl.Track) })
			}))
			ui.Shortcut(ui.Cmd, ui.KeyC, viewAction(func() {
				p.copySelectedClips()
			}))
			ui.Shortcut(ui.Cmd, ui.KeyV, viewAction(func() {
				p.pasteClipsAtPlayhead()
			}))
			ui.Shortcut(ui.Cmd, ui.KeyB, viewAction(func() {
				p.splitAtPlayhead()
			}))
			ui.Shortcut(0, ui.KeyS, viewAction(func() {
				p.splitAtPlayhead()
			}))
			if hasChosen {
				ui.Shortcut(ui.Cmd, ui.KeyD, viewAction(func() {
					p.duplicateClip(chosenIdx)
				}))
			}
			ui.Shortcut(0, ui.KeyF, viewAction(func() {
				p.freezeAtPlayhead()
			}))
			ui.Shortcut(0, ui.KeyQ, viewAction(func() {
				p.rippleTrimEdge(true)
			}))
			ui.Shortcut(0, ui.KeyW, viewAction(func() {
				p.rippleTrimEdge(false)
			}))
			if hasChosen {
				ui.Shortcut(ui.Shift, ui.KeyDelete, viewAction(func() {
					p.deleteSelected(true)
				}))
			}
			if hasChosen {
				ui.Shortcut(ui.Shift, ui.KeyBackspace, viewAction(func() {
					p.deleteSelected(true)
				}))
			}
			if hasChosen {
				ui.Shortcut(0, ui.KeyDelete, viewAction(func() {
					p.deleteSelected(false)
				}))
			}
			if hasChosen {
				ui.Shortcut(0, ui.KeyBackspace, viewAction(func() {
					p.deleteSelected(false)
				}))
			}
			if hasMk {
				ui.Shortcut(0, ui.KeyDelete, viewAction(func() {
					p.deleteMarker(mkIdx)
				}))
			}
			if hasMk {
				ui.Shortcut(0, ui.KeyBackspace, viewAction(func() {
					p.deleteMarker(mkIdx)
				}))
			}
			if hasChosen {
				ui.Shortcut(0, ui.KeyD, viewAction(func() {
					p.toggleDissolve(chosenIdx)
				}))
			}
			ui.Shortcut(0, ui.KeyN, viewAction(func() {
				p.edit.SnapDisabled = !p.edit.SnapDisabled
			}))
			ui.Shortcut(0, ui.KeyM, viewAction(func() {
				p.addMarker(p.playhead)
			}))
			ui.Shortcut(0, ui.KeyBracketLeft, viewAction(func() {
				if target, ok := p.jumpMarker(p.playhead, -1); ok {
					a.seekProgram(target)
					p.edit.Reveal(target)
				}
			}))
			ui.Shortcut(0, ui.KeyBracketRight, viewAction(func() {
				if target, ok := p.jumpMarker(p.playhead, 1); ok {
					a.seekProgram(target)
					p.edit.Reveal(target)
				}
			}))
			if p.assetID != "" {
				ui.Shortcut(ui.Shift, ui.KeyE, viewAction(func() {
					p.place(p.assetID, p.activeTargetFor(p.assets[p.assetID], p.libraryTab == 1), -1)
				}))
			}
			if p.assetID != "" {
				ui.Shortcut(0, ui.KeyE, viewAction(func() {
					p.place(p.assetID, p.activeTargetFor(p.assets[p.assetID], p.libraryTab == 1), p.playhead)
				}))
			}
			ui.Shortcut(0, ui.KeyEscape, viewAction(func() {
				p.edit.Select(-1)
				p.edit.SelectMarker(-1)
			}))

		}
		ui.Shortcut(ui.Cmd, ui.KeyEqual, viewAction(func() {
			p.edit.ZoomBy(1.4, p.playhead)
		}))
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual, viewAction(func() {
			p.edit.ZoomBy(1.4, p.playhead)
		}))
		ui.Shortcut(ui.Cmd, ui.KeyMinus, viewAction(func() {
			p.edit.ZoomBy(1/1.4, p.playhead)
		}))
		ui.Shortcut(ui.Cmd, ui.Key0, viewAction(func() {
			p.edit.Fit(p.edit.Viewport, p.end())
		}))
		ui.Shortcut(ui.Shift, ui.KeyZ, viewAction(func() {
			p.edit.Fit(p.edit.Viewport, p.end())
		}))
		if true && !c.FocusTakesText() {
			ui.Shortcut(0, ui.KeyT, viewAction(func() {
				a.addTitle(0)
			}))
		}

	}
	p.edit.Content = p.strip
	p.edit.Palette = palette
	p.edit.Base, p.edit.Lane, p.edit.Line = look.lane, look.panel, look.hairline
	p.edit.ZoomOutIcon, p.edit.ZoomInIcon = icons["zoom-out"], icons["zoom-in"]
	p.edit.OnRazorSplit = func(clipIdx int, at time.Duration) bool {
		return p.splitClipAt(clipIdx, at)
	}
	p.edit.OnClipContext = func(el ui.Element, idx int) {
		if idx < 0 || idx >= len(p.clips) || isCaption(p.clips[idx]) {
			return
		}
		cl := p.clips[idx]
		locked := p.isLaneLocked(cl.Track)
		isV := cl.Input >= 0 && isVideoLane(cl.Track, vCount)
		canSplitHere := !locked && p.playhead > cl.Start+50*time.Millisecond && p.playhead < cl.End()-50*time.Millisecond
		contextCommands(el, menuContent{
			ItemsFunc: func() []commandItem {
				canDetach := p.canDetachAudio(idx)
				disableLbl := locales.StudioDisableClip()
				if cl.Disabled {
					disableLbl = locales.StudioEnableClip()
				}
				items := []commandItem{
					{Key: "split", Label: locales.StudioSplit(), Icon: lucide.Scissors(), Extra: "S", Disabled: !canSplitHere},
					{Key: "trim-l", Label: locales.StudioRippleIn(), Extra: "Q", Disabled: !canSplitHere},
					{Key: "trim-r", Label: locales.StudioRippleOut(), Extra: "W", Disabled: !canSplitHere},
					{Divider: true},
					{Key: "copy", Label: locales.StudioCopyClip(), Icon: lucide.Copy(), Extra: "Ctrl+C"},
					{Key: "paste", Label: locales.StudioPasteClip(), Icon: lucide.Clipboard(), Extra: "Ctrl+V", Disabled: len(p.copiedClips) == 0},
					{Key: "dup", Label: locales.StudioDuplicateClip(), Extra: "Ctrl+D", Disabled: locked},
				}
				if !isV && cl.Input >= 0 && n != nil && cl.Input < len(n.Inputs) {
					if src := p.node(n.Inputs[cl.Input]); src != nil && src.Kind == "media" {
						items = append(items, commandItem{Divider: true}, commandItem{Key: "audio-mixer", Label: locales.SfxMixer()})
						if src.Midi != nil {
							items = append(items, commandItem{Key: "midi", Label: locales.SfxMidiEdit(), Disabled: locked})
						}
						if src.SoundID != "" {
							items = append(items, commandItem{Key: "edit-sound", Label: locales.SfxEdit(), Disabled: a.sound.busy()}, commandItem{Key: "stems", Label: locales.SfxSep(), Disabled: a.sound.busy()})
						}
					}
				}
				if isV {
					items = append(items,
						commandItem{Divider: true},
						commandItem{Key: "detach", Label: locales.StudioDetachAudio(), Icon: lucide.Unlink(), Disabled: !canDetach},
						commandItem{Key: "freeze", Label: locales.StudioFreeze(), Extra: "F", Disabled: locked || p.playhead < cl.Start || p.playhead > cl.End()},
						commandItem{Key: "dissolve", Label: locales.StudioToggleDissolve(), Extra: "D", Disabled: locked},
					)
				}
				if !isTitle(cl) {
					items = append(items, commandItem{Key: "disable", Label: disableLbl, Disabled: locked})
				}
				items = append(items,
					commandItem{Divider: true},
					commandItem{Key: "del", Label: locales.StudioRemove(), Icon: lucide.Trash2(), Extra: "Del", Danger: true, Disabled: locked},
					commandItem{Key: "rdel", Label: locales.StudioRippleDelete(), Icon: lucide.Trash2(), Extra: "Shift+Del", Danger: true, Disabled: locked},
				)
				return items
			},
		}, func(chosen string) {
			switch chosen {
			case "audio-mixer", "midi", "edit-sound", "stems":
				p.edit.Select(idx)
				a.openClipAudio(chosen, idx)
			case "split":
				p.edit.Select(idx)
				p.splitClipAt(idx, p.playhead)
			case "trim-l":
				p.edit.Select(idx)
				p.rippleTrimEdge(true)
			case "trim-r":
				p.edit.Select(idx)
				p.rippleTrimEdge(false)
			case "copy":
				p.edit.Select(idx)
				p.copySelectedClips()
			case "paste":
				p.pasteClipsAtPlayhead()
			case "dup":
				p.duplicateClip(idx)
			case "detach":
				p.detachAudio(idx)
			case "freeze":
				p.edit.Select(idx)
				p.freezeAtPlayhead()
			case "dissolve":
				p.toggleDissolve(idx)
			case "disable":
				p.toggleClipDisabled(idx)
			case "del":
				p.edit.Select(idx)
				p.deleteSelected(false)
			case "rdel":
				p.edit.Select(idx)
				p.deleteSelected(true)
			}
		})
	}
	p.edit.OnRulerContext = func(el ui.Element, position func() time.Duration) {
		contextCommands(el, menuContent{
			ItemsFunc: func() []commandItem {
				hasRange := n != nil && n.RangeOut > n.RangeIn
				return []commandItem{
					{Key: "marker", Label: locales.StudioAddMarker(), Icon: lucide.Bookmark(), Extra: "M", Disabled: n == nil},
					{Divider: true},
					{Key: "in", Label: locales.StudioSetIn(), Extra: "I", Disabled: n == nil},
					{Key: "out", Label: locales.StudioSetOut(), Extra: "O", Disabled: n == nil},
					{Key: "clear", Label: locales.StudioClearRange(), Extra: "Alt+X", Disabled: !hasRange},
				}
			},
		}, func(chosen string) {
			at := position()
			switch chosen {
			case "marker":
				p.addMarker(at)
			case "in":
				p.setRangeIn(at)
			case "out":
				p.setRangeOut(at)
			case "clear":
				p.clearRange()
			}
		})
	}
	program := p.program
	maxPlayhead := p.activeSequenceDuration()
	if program != nil {
		maxPlayhead = program.Duration()
	}
	if p.edit.RangeOut > p.edit.RangeIn {
		maxPlayhead = max(maxPlayhead, p.edit.RangeOut)
	}
	for _, mk := range p.edit.Markers {
		maxPlayhead = max(maxPlayhead, mk.At)
	}
	p.edit.MaxPlayhead = maxPlayhead
	p.edit.ClampPlayhead = true
	p.edit.OnScrub = func(at time.Duration) {
		a.showTimelineProgram()
		a.seekProgram(at)
	}
	canCut := (p.cutShape() && p.cutSource() != nil) || p.hasEditableMediaClips()
	p.edit.Tools = func() {
		c := ui.Current()
		i, ok := p.edit.Chosen()
		ok = ok && i < len(p.clips) && !isCaption(p.clips[i]) && !p.isLaneLocked(p.clips[i].Track)
		canSplit := p.canSplitAny()
		label, glyph := locales.PlayerPlay(), "play"
		if program != nil && program.Playing() {
			label, glyph = locales.PlayerPause(), "pause"
		}
		compact := w < em(1340)
		// GoCut-style recessed tool mode selector: Select (V) / Razor (B) / Hand (H).
		toolGroup(func() {
			selBtn := svgToolIcon(locales.StudioToolSelect(), lucide.MousePointer(), em(24)).
				Tooltip(tooltipWithShortcut(locales.StudioToolSelect(), "V")).
				OnClick(viewAction(func() { p.edit.Tool = timeline.ToolSelect }))
			if p.edit.Tool == timeline.ToolSelect {
				selBtn.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(c.Theme())))
			}
			razBtn := svgToolIcon(locales.StudioToolRazor(), lucide.Scissors(), em(24)).
				Tooltip(tooltipWithShortcut(locales.StudioToolRazor()+" · "+locales.StudioToolRazorHint(), "B")).
				OnClick(viewAction(func() { p.edit.Tool = timeline.ToolRazor }))
			if p.edit.Tool == timeline.ToolRazor {
				razBtn.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(c.Theme())))
			}
			handBtn := svgToolIcon(locales.StudioToolPan(), lucide.Hand(), em(24)).
				Tooltip(tooltipWithShortcut(locales.StudioToolPan(), "H")).
				OnClick(viewAction(func() { p.edit.Tool = timeline.ToolHand }))
			if p.edit.Tool == timeline.ToolHand {
				handBtn.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(c.Theme())))
			}
		})
		// GoCut-style +V / +A track add buttons + M marker right beside tool group.
		addTrackBtn := func(key, code, tip string, tint style.Color, disabled bool, click func()) {
			b := ui.ButtonBase().Key(key).Style(style.Height(em(24)), style.Padding(0, em(6)), style.Radius(em(5)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(tip).Tooltip(tip).Disabled(disabled).OnClick(viewAction(click))
			if !disabled {
				b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			}
			b.Children(func() {
				ink := tint
				if disabled {
					ink = style.Palette.TextMuted.Alpha(0.5)
				}
				ui.Text(code).Style(style.Font(monoFont), style.FontSize(em(11.5)), style.FontWeight(700), style.TextColor(ink), style.SingleLine(true))
			})
		}
		addTrackBtn("add-v", "+V", locales.StudioAddVideoTrack(), look.trackSteel.Mix(c.Theme().Text, 0.35), n == nil || vCount >= maxVideoTracks, func() { p.addVideoTrack() })
		addTrackBtn("add-a", "+A", locales.StudioAddAudioTrack(), look.trackTeal.Mix(c.Theme().Text, 0.35), n == nil || aCount >= maxAudioTracks, func() { p.addAudioTrack() })
		svgToolIcon(locales.StudioAddMarker(), lucide.Bookmark(), em(24)).Tooltip(tooltipWithShortcut(locales.StudioAddMarker(), "M")).Disabled(n == nil).OnClick(viewAction(func() { p.addMarker(p.playhead) }))
		ui.Box().Style(style.Width(1), style.Height(em(14)), style.Background(look.hairline), style.Margin(0, em(2)))
		toolIcon(label, glyph).Style(style.Width(em(24)), style.Height(em(24))).Tooltip(tooltipWithShortcut(label, "Space")).Disabled(program == nil).OnClick(viewAction(a.toggleProgram))
		toolIcon(locales.EditorUndo(), "undo-2").Style(style.Width(em(24)), style.Height(em(24))).Tooltip(p.undoTooltip()).Disabled(len(p.undo) == 0).OnClick(viewAction(func() { p.history(false) }))
		toolIcon(locales.EditorRedo(), "redo-2").Style(style.Width(em(24)), style.Height(em(24))).Tooltip(p.redoTooltip()).Disabled(len(p.redo) == 0).OnClick(viewAction(func() { p.history(true) }))
		ui.Box().Style(style.Width(1), style.Height(em(14)), style.Background(look.hairline), style.Margin(0, em(2)))
		toolIcon(locales.StudioSplit(), "scissors").Style(style.Width(em(24)), style.Height(em(24))).Tooltip(tooltipWithShortcut(locales.StudioSplit(), "S / Ctrl+B")).Disabled(!canSplit).OnClick(viewAction(func() { p.splitAtPlayhead() }))
		toolIcon(locales.StudioDuplicateClip(), "copy-check").Style(style.Width(em(24)), style.Height(em(24))).Tooltip(tooltipWithShortcut(locales.StudioDuplicateClip(), "Ctrl+D")).Disabled(!ok).OnClick(viewAction(func() { p.duplicateClip(i) }))
		toolIcon(locales.StudioFreeze(), "pause").Style(style.Width(em(24)), style.Height(em(24))).Tooltip(tooltipWithShortcut(locales.StudioFreezeHint(), "F")).Disabled(len(p.clips) == 0).OnClick(viewAction(func() { p.freezeAtPlayhead() }))
		toolIcon(locales.StudioRemove(), "trash-2").Style(style.Width(em(24)), style.Height(em(24))).Tooltip(tooltipWithShortcut(locales.StudioRemove(), "Delete")).Disabled(!ok).OnClick(viewAction(func() { p.deleteSelected(false) }))
		ui.Box().Style(style.Width(1), style.Height(em(14)), style.Background(look.hairline), style.Margin(0, em(2)))
		if compact {
			toolIcon(locales.StudioAddTitle(), "type").Style(style.Width(em(24)), style.Height(em(24))).Tooltip(tooltipWithShortcut(locales.StudioAddTitle(), "T")).Disabled(n == nil || p.isLaneLocked(laneTitle)).OnClick(viewAction(func() { a.addTitle(0) }))
			toolIcon(locales.StudioAutoCaptions(), "subtitles").Style(style.Width(em(24)), style.Height(em(24))).Disabled(a.workbenchBusy() || a.mediaPath == "").OnClick(viewAction(a.autoCaptions))
			toolIcon(locales.StudioRemoveSilence(), "soundwave").Style(style.Width(em(24)), style.Height(em(24))).Tooltip(actionTooltip(locales.StudioRemoveSilenceHint(), locales.StudioRemoveSilenceUnavailable(), !canCut)).Disabled(a.editActionBusy() || !canCut).OnClick(viewAction(a.removeSilence))
			toolIcon(locales.StudioMusic(), "music").Style(style.Width(em(24)), style.Height(em(24))).Disabled(a.editActionBusy()).OnClick(viewAction(a.addMusic))
		} else {
			toolCommand(locales.StudioAddTitle(), "type", "T", n == nil || p.isLaneLocked(laneTitle)).OnClick(viewAction(func() { a.addTitle(0) }))
			toolCommand(locales.StudioAutoCaptions(), "subtitles", "", a.workbenchBusy() || a.mediaPath == "").OnClick(viewAction(a.autoCaptions))
			toolCommand(locales.StudioRemoveSilence(), "soundwave", "", a.editActionBusy() || !canCut).Tooltip(actionTooltip(locales.StudioRemoveSilenceHint(), locales.StudioRemoveSilenceUnavailable(), !canCut)).OnClick(viewAction(a.removeSilence))
			toolCommand(locales.StudioMusic(), "music", "", a.editActionBusy()).OnClick(viewAction(a.addMusic))
		}
	}
	// GoCut-style right toolbar group right before the zoom slider: Linkage, Ripple, Magnet Snap, Fit.
	p.edit.RightTools = func() {
		c := ui.Current()
		linkGlyph := lucide.Link2()
		if p.unlinkMode {
			linkGlyph = lucide.Unlink()
		}
		linkBtn := svgToolIcon(locales.StudioLinkMode(), linkGlyph, em(24)).
			Tooltip(locales.StudioLinkMode() + " · " + locales.StudioLinkModeHint()).
			OnClick(viewAction(func() { p.unlinkMode = !p.unlinkMode }))
		if !p.unlinkMode {
			linkBtn.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(c.Theme())))
		}
		rippleBtn := toolIcon(locales.StudioRippleMode(), "fold-horizontal").Style(style.Width(em(24)), style.Height(em(24))).
			Tooltip(locales.StudioRippleMode() + " · " + locales.StudioRippleModeHint()).
			OnClick(viewAction(func() { p.rippleMode = !p.rippleMode }))
		if p.rippleMode {
			rippleBtn.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(c.Theme())))
		}
		// Magnet snap button positioned directly left of the zoom controls, matching GoCut.
		snapBtn := svgToolIcon(locales.StudioSnap(), lucide.Magnet(), em(24)).
			Tooltip(tooltipWithShortcut(locales.StudioSnap()+" · "+locales.StudioSnapHint(), "N")).
			OnClick(viewAction(func() { p.edit.SnapDisabled = !p.edit.SnapDisabled }))
		if !p.edit.SnapDisabled {
			snapBtn.Style(style.Background(look.selected)).Style(style.TextColor(navigationInk(c.Theme())))
		}
		toolIcon(locales.StudioFit(), "maximize").Style(style.Width(em(24)), style.Height(em(24))).
			Tooltip(tooltipWithShortcut(locales.StudioFit(), "Ctrl+0")).
			OnClick(viewAction(func() { p.edit.Fit(p.edit.Viewport, p.end()) }))
		ui.Box().Style(style.Width(1), style.Height(em(14)), style.Background(look.hairline), style.Margin(0, em(2)))
	}
	for i := range p.clips {
		if cl := &p.clips[i]; isTitle(*cl) && titleIndex(*cl) < len(p.titles) {
			cl.Name = p.titles[titleIndex(*cl)].Text
		}
	}
	// The caption lane is rebuilt from the workbench's subtitles each frame
	// and follows the edit; only media and titles belong to the timeline.
	// Tools and gestures must mutate the same slice, including when a split
	// reallocates it or undo replaces it during timeline.View.
	p.clips = append(p.clips, a.captionClips(a.timelineCaptions())...)
	var tlEl ui.Element
	pane := ui.Themed(&t).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(look.panel)).Children(func() {
		tlEl = timeline.View(&p.edit, labels, &p.clips, &p.playhead).Style(style.Width(style.Fill))
	})
	tlEl.OnChange(viewAction(func() {
		a.showTimelineProgram()
		p.splitTitles()
		p.syncClipExtras()
		p.commitSequence()
		a.syncProgram()
	}))
	pane.OnHover(func(over bool) { p.timelineHovered = over })
	p.clips = slices.DeleteFunc(p.clips, isCaption)
	p.splitTitles()
	p.syncClipExtras()
	var drawEmpty func(*ui.Painter, ui.Rect)
	if len(p.clips) == 0 {
		headerW := trackHeaderWidth()
		hintText := locales.StudioEmptyTimelineHint()
		hintColor := style.Palette.TextMuted.Alpha(0.75)
		hintSize := em(captionSize)
		drawEmpty = func(pt *ui.Painter, r ui.Rect) {
			topY := p.edit.TopOffset()
			availW := r.W - headerW - 24
			availH := r.H - topY
			if availW < 180 || availH < 48 {
				return
			}
			shaped := ui.ShapeText(hintText, style.Of(style.FontSize(hintSize), style.FontWeight(500)), availW)
			tw, th := shaped.Width, shaped.Height
			pt.Text(shaped, r.X+headerW+(r.W-headerW-tw)/2, r.Y+topY+(availH-th)/2, hintColor)
		}
	}
	pane.OnDrop(func(v binItem, at ui.Point) {
		px, py, _ := pane.WindowToLocal(at.X, at.Y)
		m := v.asset(p)
		dropLane := p.edit.LaneAt(py)
		target := p.dropTargetForDynamicLane(m, dropLane, p.libraryTab == 1)
		dropAt := p.edit.TimeAt(px)
		if !p.edit.SnapDisabled {
			if (dropAt - p.playhead).Abs() <= 200*time.Millisecond {
				dropAt = p.playhead
			}
		}
		if v.soundID != "" {
			a.dropLibrarySound(v.soundID, target, dropAt)
		} else {
			p.assetID = v.id
			p.place(v.id, target, dropAt)
		}
		refreshView()
	})
	var tracks []int
	pane.OnDragOver(func(_ binItem, over bool) {
		if !over {
			tracks = nil
			pane.Repaint()
		}
	})
	pane.OnDragMove(func(item binItem, at ui.Point) {
		_, py, _ := pane.WindowToLocal(at.X, at.Y)
		if m := item.asset(p); m != nil {
			dropLane := p.edit.LaneAt(py)
			target := p.dropTargetForDynamicLane(m, dropLane, p.libraryTab == 1)
			tracks = p.placementTracks(m, target)
			pane.Repaint()
		}
	})
	accent := style.Palette.Accent.Alpha(0.16)
	pane.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if len(tracks) == 0 && drawEmpty != nil {
			drawEmpty(pt, r)
		}
		topY, scrollY := p.edit.TopOffset(), p.edit.ScrollY()
		for _, tr := range tracks {
			lane := trackIDToLane(tr, vCount, aCount)
			if lane < laneMedia {
				continue
			}
			lh := p.edit.TrackHeight(lane)
			ly := r.Y + topY + p.edit.LaneTop(lane) - scrollY
			if ly+lh < r.Y+topY || ly > r.Y+r.H {
				continue
			}
			pt.Fill(ui.Rect{X: r.X, Y: ly, W: r.W, H: lh}, accent, 0)
		}
	})
	p.commitSequence()
	a.syncProgram()
}
