package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// The program monitor plays the edited sequence itself, not a rendered
// copy: each placed clip streams from its source through FFmpeg, V2 covers
// V1 as in the export filter graph, and A1/A2 mix at their gains. MyGo's
// audio clock drives the picture, so an edit reaches the monitor at once.
type frameRate int64

type programClip struct {
	trackGainDB       float64
	path              string
	track             int
	start, in, length time.Duration
	gain              float64
	muted             bool
	speed             float64
	speedCurve        string
	reverse           bool
	freeze            bool
	fadeIn, fadeOut   time.Duration
	fadeCurve         string
	fill              bool
	opacity           float64
	opacitySet        bool
	scale             float64
	posX, posY        float64
	rotation          float64
	flipH, flipV      bool
	look              string
	adjust            sequenceAdjust
	effect            string
	effectAmt         float64
	transition        string
	transDur          time.Duration
	blendMode         string
	maskKind          string
	maskSize          float64
	maskFeather       float64
	maskInvert        bool
	eq                string
	duck              bool
	denoise           bool
	denoiseAmt        float64
	voiceEnhance      bool
	lutPath           string
	lutIntensity      float64
	adjustment        bool
	keyframes         []sequenceKeyframe
	alpha             bool // the source is transparent: a still or a sticker
}

func programClipEqual(a, b programClip) bool {
	return a.path == b.path &&
		a.track == b.track &&
		a.start == b.start &&
		a.in == b.in &&
		a.length == b.length &&
		a.gain == b.gain && a.trackGainDB == b.trackGainDB &&
		a.muted == b.muted &&
		a.speed == b.speed &&
		a.speedCurve == b.speedCurve &&
		a.reverse == b.reverse &&
		a.freeze == b.freeze &&
		a.fadeIn == b.fadeIn &&
		a.fadeOut == b.fadeOut &&
		a.fadeCurve == b.fadeCurve &&
		a.fill == b.fill &&
		a.opacity == b.opacity &&
		a.opacitySet == b.opacitySet &&
		a.scale == b.scale &&
		a.posX == b.posX &&
		a.posY == b.posY &&
		a.rotation == b.rotation &&
		a.flipH == b.flipH &&
		a.flipV == b.flipV &&
		a.look == b.look &&
		a.adjust == b.adjust &&
		a.effect == b.effect &&
		a.effectAmt == b.effectAmt &&
		a.transition == b.transition &&
		a.transDur == b.transDur &&
		a.blendMode == b.blendMode &&
		a.maskKind == b.maskKind &&
		a.maskSize == b.maskSize &&
		a.maskFeather == b.maskFeather &&
		a.maskInvert == b.maskInvert &&
		a.eq == b.eq &&
		a.duck == b.duck &&
		a.denoise == b.denoise &&
		math.Abs(a.denoiseAmt-b.denoiseAmt) < 1e-6 &&
		a.voiceEnhance == b.voiceEnhance &&
		a.lutPath == b.lutPath &&
		math.Abs(a.lutIntensity-b.lutIntensity) < 1e-6 &&
		a.adjustment == b.adjustment &&
		a.alpha == b.alpha &&
		slices.Equal(a.keyframes, b.keyframes)
}

func (c programClip) end() time.Duration { return c.start + c.length }

func (fps frameRate) at(k int64) time.Duration {
	return time.Duration(k) * time.Second / time.Duration(fps)
}
func (fps frameRate) index(d time.Duration) int64 {
	// at() rounds down by less than a nanosecond; keep index(at(k)) == k.
	return ((int64(d)+1)*int64(fps) - 1) / int64(time.Second)
}
func (fps frameRate) ceil(d time.Duration) int64 {
	return (int64(d)*int64(fps) + int64(time.Second) - 1) / int64(time.Second)
}
func ffSeconds(d time.Duration) string { return strconv.FormatFloat(max(d, 0).Seconds(), 'f', 6, 64) }

// activeClip returns the clip on track that shows at t, or -1.
func activeClip(clips []programClip, track int, t time.Duration) int {
	for i, c := range clips {
		if c.track == track && c.start <= t && t < c.end() {
			return i
		}
	}
	return -1
}

// A pipe is one FFmpeg decode of a source span, opened on a goroutine so
// that the next cut is ready before the playhead reaches it.
type pipe struct {
	cancel context.CancelFunc
	ready  chan struct{}
	cmd    *exec.Cmd
	r      *bufio.Reader
	err    error
}

func openPipe(ctx context.Context, ff string, size int, args []string) *pipe {
	ctx, cancel := context.WithCancel(ctx)
	p := &pipe{cancel: cancel, ready: make(chan struct{})}
	go func() {
		defer close(p.ready)
		cmd := jobs.CommandContext(ctx, ff, args...)
		out, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			p.err = err
			return
		}
		p.cmd, p.r = cmd, bufio.NewReaderSize(out, size)
		p.r.Peek(1)
	}()
	return p
}

// read fills dst, reporting false once the source ran out or failed.
func (p *pipe) read(dst []byte) bool {
	<-p.ready
	if p.err != nil {
		return false
	}
	if _, err := io.ReadFull(p.r, dst); err != nil {
		p.err = err
		return false
	}
	return true
}

func (p *pipe) close() {
	p.cancel()
	go func() {
		<-p.ready
		if p.cmd != nil {
			p.cmd.Wait()
		}
	}()
}

type videoLane struct {
	*pipe
	k, end int64 // the timeline frame read next, and the first past the clip
}

// openVideoLane decodes a clip from timeline frame k at w×h, in the look:
// the export's own colour matrix, which keeps the gaps' black black, so
// recolouring each lane is recolouring the composed frame.
func openVideoLane(ctx context.Context, ff string, cl programClip, k int64, w, h int, look string, seqAdj sequenceAdjust, fps frameRate) *videoLane {
	at := fps.at(k)
	rel := max(0, at-cl.start)
	rem := max(fps.at(1), cl.end()-at+fps.at(1))
	speed := effectiveSpeed(cl.speed)
	var filters []string
	var args []string
	if cl.freeze {
		filters = append(filters, freezeFrameFilter(int(fps)), "tpad=stop_mode=clone:stop_duration="+ffSeconds(rem))
		args = []string{"-v", "error", "-nostdin", "-noaccurate_seek", "-ss", ffSeconds(cl.in), "-i", cl.path, "-t", ffSeconds(rem)}
	} else if cl.reverse || cl.speedCurve != "" {
		srcLen := time.Duration(sourceSpanMs(cl.length.Milliseconds(), speed, false)) * time.Millisecond
		filters = append(filters, "trim=duration="+ffSeconds(srcLen), videoPTSExpr(speed, cl.speedCurve, srcLen.Seconds(), cl.length.Seconds()))
		if cl.reverse {
			filters = append(filters, "reverse,setpts=PTS-STARTPTS")
		}
		if rel > 0 {
			filters = append(filters, fmt.Sprintf("trim=start=%s,setpts=PTS-STARTPTS", ffSeconds(rel)))
		}
		filters = append(filters, "fps="+strconv.Itoa(int(fps)))
		args = []string{"-v", "error", "-nostdin", "-ss", ffSeconds(cl.in), "-t", ffSeconds(srcLen), "-i", cl.path, "-t", ffSeconds(rem)}
	} else {
		srcOffset := cl.in + time.Duration(math.Round(float64(rel)*speed))
		srcRem := time.Duration(math.Round(float64(rem)*speed)) + fps.at(2)
		if math.Abs(speed-1) >= 1e-4 {
			filters = append(filters, videoPTSExpr(speed, "", 0, 0))
		}
		filters = append(filters, "fps="+strconv.Itoa(int(fps)))
		args = []string{"-v", "error", "-nostdin", "-ss", ffSeconds(srcOffset), "-t", ffSeconds(srcRem), "-i", cl.path, "-t", ffSeconds(rem)}
	}
	if cl.alpha {
		filters = append(filters, "format=rgba")
	}
	if cl.fill {
		filters = append(filters, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1", w, h, w, h))
	} else if cl.alpha {
		filters = append(filters, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black@0,setsar=1", w, h, w, h))
	} else {
		filters = append(filters, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1", w, h, w, h))
	}
	effLook := look
	if cl.look != "" {
		effLook = cl.look
	}
	effAdj := mergeAdjust(&seqAdj, &cl.adjust)
	if cf := videoColorFiltersWithLUT(effLook, effAdj, cl.effect, cl.effectAmt, cl.lutPath, cl.lutIntensity); cf != "" && !cl.alpha {
		filters = append(filters, cf)
	}
	if cl.transition == "blur" {
		duration := effectiveTransDur(cl.transDur.Milliseconds(), cl.length.Milliseconds())
		if rel.Milliseconds() < duration {
			filters = append(filters, entryBlurFilter(duration, rel.Milliseconds()))
		}
	}
	filters = append(filters, "format=rgba")
	args = append(args, "-map", "0:V:0", "-an", "-sn", "-dn", "-vf", strings.Join(filters, ","), "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
	return &videoLane{pipe: openPipe(ctx, ff, w*h*4, args), k: k, end: fps.ceil(cl.end())}
}

type programPicture struct {
	at  time.Duration
	img *image.RGBA
}

// renderProgram composes frames from k until the sequence ends or ctx
// stops. A source that ends early shows black, never the last frame.
func renderProgram(ctx context.Context, ff string, clips []programClip, w, h int, look string, seqAdj sequenceAdjust, fps frameRate, k, last int64, free <-chan *image.RGBA, frames chan<- programPicture, first func()) {
	lanes := map[int]*videoLane{}
	defer func() {
		for _, l := range lanes {
			l.close()
		}
	}()
	scratch := image.NewRGBA(image.Rect(0, 0, w, h))
	black := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 3; i < len(black.Pix); i += 4 {
		black.Pix[i] = 255
	}
	for start := k; k < last; k++ {
		t := fps.at(k)
		var img *image.RGBA
		select {
		case img = <-free:
		default:
			img = image.NewRGBA(image.Rect(0, 0, w, h))
		}
		copy(img.Pix, black.Pix)
		// Draw video tracks bottom-up (V1, V2, V3...) so opacity, blend modes,
		// masks, transforms and transitions composite cleanly.
		maxOrder := 2
		for _, cl := range clips {
			if o := videoTrackOrder(cl.track); o > maxOrder {
				maxOrder = o
			}
		}
		for order := 1; order <= maxOrder; order++ {
			track := videoTrackID(order)
			i := activeClip(clips, track, t)
			if i < 0 {
				continue
			}
			cl := clips[i]
			if cl.adjustment {
				applyAdjustmentLayerAtRGBA(img, scratch, cl, t)
				continue
			}
			l := lanes[i]
			if l == nil || l.k != k {
				if l != nil {
					l.close()
				}
				l = openVideoLane(ctx, ff, cl, k, w, h, look, seqAdj, fps)
				lanes[i] = l
			}
			l.k++
			if !l.read(scratch.Pix) {
				continue
			}
			relMs := max(int64(0), (t - cl.start).Milliseconds())
			lenMs := cl.length.Milliseconds()
			sc := evalKeyframes(cl.keyframes, "scale", effectiveScale(cl.scale), relMs)
			px := evalKeyframes(cl.keyframes, "x", cl.posX, relMs)
			py := evalKeyframes(cl.keyframes, "y", cl.posY, relMs)
			rot := evalKeyframes(cl.keyframes, "rotation", cl.rotation, relMs)
			baseOp := 1.0
			if cl.opacitySet {
				baseOp = cl.opacity
			}
			op := evalKeyframes(cl.keyframes, "opacity", baseOp, relMs)
			env := fadeEnvelope(relMs, lenMs, cl.fadeIn.Milliseconds(), cl.fadeOut.Milliseconds(), cl.fadeCurve)
			transProg := 1.0
			if cl.transition != "" {
				td := effectiveTransDur(cl.transDur.Milliseconds(), lenMs)
				if relMs < td {
					transProg = easeCurve(cl.fadeCurve, float64(relMs)/float64(td))
				}
			}
			compositeClip(img, scratch, sc, px, py, rot, cl.flipH, cl.flipV, op*env, cl.transition, transProg, cl.blendMode, cl.maskKind, cl.maskSize, cl.maskFeather, cl.maskInvert, cl.alpha)
		}
		for i, l := range lanes {
			if l.k >= l.end {
				l.close()
				delete(lanes, i)
			}
		}
		for i, cl := range clips {
			if ks := fps.ceil(cl.start); isVideoTrackID(cl.track) && !cl.adjustment && ks > k && ks <= k+int64(fps) && lanes[i] == nil {
				lanes[i] = openVideoLane(ctx, ff, cl, ks, w, h, look, seqAdj, fps)
			}
		}
		select {
		case frames <- programPicture{t, img}:
		case <-ctx.Done():
			return
		}
		if k == start {
			first()
		}
	}
}

// programAudio is an audio.Decoder of the A1/A2 mix: silence in gaps, each
// clip at its gain, limited to full scale as the export limiter does.
type programAudio struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	ff      string
	clips   []programClip
	a1Spans [][2]int64
	frames  int64
	pos     int64
	lanes   map[int]*audioLane
	scratch []byte
	meter   *audioMeterState
}

type audioLane struct {
	*pipe
	next int64 // the timeline sample frame read next
}

func newProgramAudio(ff string, clips []programClip, length time.Duration) *programAudio {
	ctx, cancel := context.WithCancel(context.Background())
	var sound []programClip
	var a1Spans [][2]int64
	for _, c := range clips {
		if isAudioTrackID(c.track) && !c.muted {
			sound = append(sound, c)
			if c.track == 2 {
				a1Spans = append(a1Spans, [2]int64{audioFrame(c.start), audioFrame(c.end())})
			}
		}
	}
	return &programAudio{ctx: ctx, cancel: cancel, ff: ff, clips: sound, a1Spans: a1Spans, frames: audioFrame(length), lanes: map[int]*audioLane{}, meter: newAudioMeterState()}
}

func audioFrame(d time.Duration) int64 { return int64(math.Round(d.Seconds() * 48000)) }

func (d *programAudio) SampleRate() int { return 48000 }
func (d *programAudio) Channels() int   { return 2 }
func (d *programAudio) Len() int64      { return d.frames }

func (d *programAudio) Read(buf []float32) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pos >= d.frames {
		return 0, io.EOF
	}
	n := min(int64(len(buf)/2), d.frames-d.pos)
	out := buf[:2*n]
	clear(out)
	from, to := d.pos, d.pos+n
	for i, c := range d.clips {
		cs, ce := audioFrame(c.start), audioFrame(c.end())
		lo, hi := max(from, cs), min(to, ce)
		if lo >= hi {
			if ce <= from && d.lanes[i] != nil {
				d.lanes[i].close()
				delete(d.lanes, i)
			}
			continue
		}
		l := d.lanes[i]
		if l == nil || l.next != lo {
			if l != nil {
				l.close()
			}
			relOut := time.Duration(lo-cs) * time.Second / 48000
			remOut := max(50*time.Millisecond, c.length-relOut+50*time.Millisecond)
			speed := effectiveSpeed(c.speed)
			var af []string
			var args []string
			if c.reverse {
				srcLen := time.Duration(sourceSpanMs(c.length.Milliseconds(), speed, false)) * time.Millisecond
				af = append(af, "atrim=duration="+ffSeconds(srcLen)+",areverse,asetpts=PTS-STARTPTS")
				if at := atempoChain(speed); at != "" {
					af = append(af, at)
				}
				if relOut > 0 {
					af = append(af, fmt.Sprintf("atrim=start=%s,asetpts=PTS-STARTPTS", ffSeconds(relOut)))
				}
				args = []string{"-v", "error", "-nostdin", "-ss", ffSeconds(c.in), "-t", ffSeconds(srcLen), "-i", c.path, "-t", ffSeconds(remOut)}
			} else {
				srcOffset := c.in + time.Duration(math.Round(float64(relOut)*speed))
				srcRem := time.Duration(math.Round(float64(remOut)*speed)) + 50*time.Millisecond
				if at := atempoChain(speed); at != "" {
					af = append(af, at)
				}
				args = []string{"-v", "error", "-nostdin", "-ss", ffSeconds(srcOffset), "-t", ffSeconds(srcRem), "-i", c.path, "-t", ffSeconds(remOut)}
			}
			af = append(af, audioEnhanceFilters(c.eq, c.denoise, c.denoiseAmt, c.voiceEnhance)...)
			if c.trackGainDB != 0 {
				af = append(af, fmt.Sprintf("volume=%fdB", clampF(c.trackGainDB, -40, 24)))
			}
			args = append(args, "-map", "0:a:0", "-vn", "-sn", "-dn")
			if len(af) > 0 {
				args = append(args, "-af", strings.Join(af, ","))
			}
			args = append(args, "-ac", "2", "-ar", "48000", "-f", "f32le", "pipe:1")
			l = &audioLane{pipe: openPipe(d.ctx, d.ff, 1<<16, args), next: lo}
			d.lanes[i] = l
		}
		count := int(hi - lo)
		if cap(d.scratch) < count*8 {
			d.scratch = make([]byte, count*8)
		}
		raw := d.scratch[:count*8]
		if !l.read(raw) {
			clear(raw)
		}
		l.next = hi
		base := int(lo-from) * 2
		lenMs := c.length.Milliseconds()
		fadeInMs := c.fadeIn.Milliseconds()
		fadeOutMs := c.fadeOut.Milliseconds()
		hasVolKF := hasKeyframeParam(c.keyframes, "volume")
		hasEnv := fadeInMs > 0 || fadeOutMs > 0 || hasVolKF || (c.duck && len(d.a1Spans) > 0)
		if !hasEnv {
			g := float32(c.gain)
			for k := range count * 2 {
				out[base+k] += g * math.Float32frombits(binary.LittleEndian.Uint32(raw[k*4:]))
			}
		} else {
			for s := range count {
				frame := lo + int64(s)
				relMs := (frame - cs) * 1000 / 48000
				g := c.gain
				if hasVolKF {
					g = evalKeyframes(c.keyframes, "volume", g, relMs)
				}
				g *= fadeEnvelope(relMs, lenMs, fadeInMs, fadeOutMs, c.fadeCurve)
				if c.duck {
					// Smooth 180ms ducking ramp on 48kHz audio frames.
					const rampFrames = int64(48 * 180)
					dg := 1.0
					for _, sp := range d.a1Spans {
						if frame >= sp[0] && frame < sp[1] {
							r := min(rampFrames, (sp[1]-sp[0])/2)
							var cur float64
							switch {
							case r > 0 && frame < sp[0]+r:
								cur = 1.0 - 0.7*float64(frame-sp[0])/float64(r)
							case r > 0 && frame > sp[1]-r:
								cur = 1.0 - 0.7*float64(sp[1]-frame)/float64(r)
							default:
								cur = 0.3
							}
							if cur < dg {
								dg = cur
							}
						}
					}
					g *= dg
				}
				gf := float32(g)
				out[base+s*2] += gf * math.Float32frombits(binary.LittleEndian.Uint32(raw[s*8:]))
				out[base+s*2+1] += gf * math.Float32frombits(binary.LittleEndian.Uint32(raw[s*8+4:]))
			}
		}
	}
	for k, v := range out {
		out[k] = min(1, max(-1, v))
	}
	if d.meter != nil {
		d.meter.Ingest(out)
	}
	d.pos = to
	return len(out), nil
}

func (d *programAudio) SetPosition(frame int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, l := range d.lanes {
		l.close()
		delete(d.lanes, i)
	}
	d.pos = max(0, frame)
	return nil
}

func (d *programAudio) Close() error {
	d.cancel()
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, l := range d.lanes {
		l.close()
		delete(d.lanes, i)
	}
	return nil
}

// programMonitor is the UI side: call its methods on the main thread.
type programMonitor struct {
	fps      frameRate
	clips    []programClip
	w, h     int
	look     string
	adjust   sequenceAdjust
	loop     bool
	rangeIn  time.Duration
	rangeOut time.Duration
	// sourceW and sourceH are V1's frame, before the timeline's aspect.
	sourceW, sourceH int
	length           time.Duration
	audio            *audio.Player
	audioSrc         *programAudio
	bitmap           *ui.Bitmap
	ff               string
	wake             func()
	free             chan *image.RGBA
	frames           chan programPicture
	stop             context.CancelFunc
	next             *programPicture
	current          *image.RGBA
	shownAt          time.Duration
	waiting          bool          // the first frame after a seek is not shown yet
	pending          time.Duration // a picture seek not started yet, or -1
	volume           float64
	started          time.Time
	scrubFrame       *ui.FrameLoop
}

func newProgramMonitor(ff string, clips []programClip, w, h int, fps frameRate, minLength time.Duration, wake func()) *programMonitor {
	m := &programMonitor{fps: fps, clips: clips, w: w, h: h, length: max(0, minLength), ff: ff, wake: wake, free: make(chan *image.RGBA, 8), volume: 1}
	for _, c := range clips {
		m.length = max(m.length, c.end())
	}
	black := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 3; i < len(black.Pix); i += 4 {
		black.Pix[i] = 255
	}
	m.bitmap = ui.NewBitmap(black)
	m.audioSrc = newProgramAudio(ff, clips, m.length)
	m.audio = audio.NewPlayer(m.audioSrc)
	return m
}

// Meter returns the current live stereo output meter snapshot.
func (m *programMonitor) Meter() AudioMeterSnapshot {
	if m == nil || m.audioSrc == nil {
		return newAudioMeterState().Snapshot(false)
	}
	return m.audioSrc.meter.Snapshot(m.Playing())
}

// applyAdjustmentLayerRGBA grades an already-composited frame in-place for
// real-time preview of adjustment layer clips.
func applyAdjustmentLayerRGBA(img *image.RGBA, cl programClip) {
	if img == nil {
		return
	}
	if cl.look != "" {
		applyLook(img, cl.look)
	}
	if strings.TrimSpace(cl.lutPath) != "" {
		media.ApplyCubeLUTRGBA(img, cl.lutPath, cl.lutIntensity)
	}
	applyColorAndEffectRGBA(img, "", cl.adjust, cl.effect, cl.effectAmt)
}

// applyAdjustmentLayerAtRGBA grades img with cl's opacity, opacity keyframes,
// and fade envelope at timeline time t.
func applyAdjustmentLayerAtRGBA(img, scratch *image.RGBA, cl programClip, t time.Duration) {
	if img == nil {
		return
	}
	relMs := max(int64(0), (t - cl.start).Milliseconds())
	lenMs := cl.length.Milliseconds()
	baseOp := 1.0
	if cl.opacitySet {
		baseOp = cl.opacity
	}
	op := evalKeyframes(cl.keyframes, "opacity", baseOp, relMs)
	env := fadeEnvelope(relMs, lenMs, cl.fadeIn.Milliseconds(), cl.fadeOut.Milliseconds(), cl.fadeCurve)
	weight := clampF(op*env, 0, 1)
	if weight <= 0.001 {
		return
	}
	if weight >= 0.999 {
		applyAdjustmentLayerRGBA(img, cl)
		return
	}
	graded := scratch
	if graded == nil || !graded.Rect.Eq(img.Rect) {
		graded = image.NewRGBA(img.Rect)
	}
	copy(graded.Pix, img.Pix)
	applyAdjustmentLayerRGBA(graded, cl)
	inv := 1 - weight
	for p := 0; p+3 < len(img.Pix); p += 4 {
		img.Pix[p] = uint8(math.Round(float64(img.Pix[p])*inv + float64(graded.Pix[p])*weight))
		img.Pix[p+1] = uint8(math.Round(float64(img.Pix[p+1])*inv + float64(graded.Pix[p+1])*weight))
		img.Pix[p+2] = uint8(math.Round(float64(img.Pix[p+2])*inv + float64(graded.Pix[p+2])*weight))
	}
}

// adopt keeps showing the frame of the monitor this one replaces until its
// own first frame arrives, so an edit never flashes black.
func (m *programMonitor) adopt(old *programMonitor) {
	if old.w == m.w && old.h == m.h && old.current != nil {
		m.bitmap, m.shownAt = old.bitmap, old.shownAt
		old.current = nil
	}
}

func (m *programMonitor) Duration() time.Duration { return m.length }
func (m *programMonitor) Playing() bool           { return m.audio.Playing() }
func (m *programMonitor) Position() time.Duration { return min(m.audio.Position(), m.length) }

func (m *programMonitor) Play() {
	if m.rangeOut > m.rangeIn && (m.Position() < m.rangeIn || m.Position() >= m.rangeOut-m.fps.at(1)) {
		m.Seek(m.rangeIn)
	} else if m.Position() >= m.length-m.fps.at(1) {
		m.Seek(0)
	}
	m.audio.Play()
}

func (m *programMonitor) SetLoop(loop bool, rangeIn, rangeOut time.Duration) {
	m.loop = loop
	m.rangeIn = rangeIn
	m.rangeOut = rangeOut
}
func (m *programMonitor) Pause() { m.audio.Pause() }

func (m *programMonitor) Toggle() {
	if m.Playing() {
		m.Pause()
	} else {
		m.Play()
	}
}

// Seek moves the sound at once; the picture follows on the next frame,
// coalescing the many seeks of a scrub into a few decoder restarts.
func (m *programMonitor) Seek(d time.Duration) {
	d = max(0, min(d, m.length))
	m.audio.Seek(d)
	m.pending = d
}

func (m *programMonitor) SetVolume(v float64, muted bool) {
	if muted {
		v = 0
	}
	if v != m.volume {
		m.volume = v
		m.audio.SetVolume(v)
	}
}

func (m *programMonitor) startPicture(at time.Duration, now time.Time) {
	m.stopPicture()
	ctx, cancel := context.WithCancel(context.Background())
	frames := make(chan programPicture, 4)
	m.stop, m.frames, m.next, m.waiting, m.started = cancel, frames, nil, true, now
	last := m.fps.ceil(m.length)
	start := min(m.fps.index(at), last-1)
	go renderProgram(ctx, m.ff, m.clips, m.w, m.h, m.look, m.adjust, m.fps, start, last, m.free, frames, m.wake)
}

func (m *programMonitor) stopPicture() {
	if m.stop != nil {
		m.stop()
		m.stop, m.frames, m.next = nil, nil, nil
	}
}

func (m *programMonitor) show(pic programPicture) {
	m.bitmap.Update(pic.img)
	if m.current != nil {
		select {
		case m.free <- m.current:
		default:
		}
	}
	m.current, m.shownAt = pic.img, pic.at
}

// advancePicture can also run while the timeline has pointer capture.
// Return the remaining delay if another seek is still being coalesced.
func (m *programMonitor) advancePicture(now time.Time) time.Duration {
	if m.pending >= 0 {
		if wait := 40*time.Millisecond - now.Sub(m.started); wait > 0 && m.frames != nil {
			return wait
		}
		m.startPicture(m.pending, now)
		m.pending = -1
	}
	pos := m.Position()
	for m.frames != nil {
		if m.next == nil {
			select {
			case pic := <-m.frames:
				m.next = &pic
			default:
			}
			if m.next == nil {
				break
			}
		}
		if !m.waiting && m.next.at > pos {
			break
		}
		m.waiting = false
		m.show(*m.next)
		m.next = nil
	}
	return 0
}

// Present advances the picture to the sound and returns what to show.
func (m *programMonitor) Present() *ui.Bitmap {
	now := ui.Current().Now()
	if wait := m.advancePicture(now); wait > 0 {
		restartViewAfter(wait)
	}
	pos := m.Position()
	if m.waiting && !m.Playing() {
		restartViewAfter(15 * time.Millisecond)
	}
	if m.Playing() {
		if m.rangeOut > m.rangeIn && pos >= m.rangeOut-m.fps.at(1) {
			if m.loop {
				m.Seek(m.rangeIn)
			} else {
				m.Pause()
				m.Seek(m.rangeOut)
			}
		} else if m.loop && pos >= m.length-m.fps.at(1) {
			m.Seek(0)
		}
		if m.pending < 0 && !m.waiting && m.next == nil && m.shownAt < pos-600*time.Millisecond && now.Sub(m.started) > time.Second {
			m.pending = pos // the decoder fell behind; resume at the sound
		}
		wait := 15 * time.Millisecond
		if m.next != nil {
			wait = min(max(m.next.at-pos, 4*time.Millisecond), wait)
		}
		restartViewAfter(wait)
	}
	return m.bitmap
}

// Waiting reports whether the frame of the last seek has not arrived.
func (m *programMonitor) Waiting() bool { return m.waiting || m.pending >= 0 }

func (m *programMonitor) Close() {
	m.stopPicture()
	m.audio.Close()
}

func (m *programMonitor) same(clips []programClip, w, h int, look string, adj sequenceAdjust, fps frameRate, minLength time.Duration) bool {
	wantLen := max(0, minLength)
	for _, c := range clips {
		wantLen = max(wantLen, c.end())
	}
	return m.fps == fps && m.w == w && m.h == h && m.length == wantLen && m.look == look && m.adjust == adj && slices.EqualFunc(m.clips, clips, programClipEqual)
}
