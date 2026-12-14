package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"image"
	"io"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// The program monitor plays the edited sequence itself, not a rendered
// copy: each placed clip streams from its source through FFmpeg, V2 covers
// V1 as in the export filter graph, and A1/A2 mix at their gains. MyGo's
// audio clock drives the picture, so an edit reaches the monitor at once.
type frameRate int64

type programClip struct {
	path              string
	track             int
	start, in, length time.Duration
	gain              float64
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
func openVideoLane(ctx context.Context, ff string, cl programClip, k int64, w, h int, look string, fps frameRate) *videoLane {
	at := fps.at(k)
	vf := "fps=" + strconv.Itoa(int(fps)) + ",scale=" + strconv.Itoa(w) + ":" + strconv.Itoa(h) + ":force_original_aspect_ratio=decrease,pad=" +
		strconv.Itoa(w) + ":" + strconv.Itoa(h) + ":(ow-iw)/2:(oh-ih)/2,setsar=1,format=rgba"
	if f := lookFilter(look); f != "" {
		vf += "," + f
	}
	args := []string{"-v", "error", "-nostdin", "-ss", ffSeconds(cl.in + at - cl.start), "-i", cl.path, "-t", ffSeconds(cl.end() - at + fps.at(1)),
		"-map", "0:V:0", "-an", "-sn", "-dn", "-vf", vf, "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1"}
	return &videoLane{pipe: openPipe(ctx, ff, w*h*4, args), k: k, end: fps.ceil(cl.end())}
}

type programPicture struct {
	at  time.Duration
	img *image.RGBA
}

// renderProgram composes frames from k until the sequence ends or ctx
// stops. A source that ends early shows black, never the last frame.
func renderProgram(ctx context.Context, ff string, clips []programClip, w, h int, look string, fps frameRate, k, last int64, free <-chan *image.RGBA, frames chan<- programPicture, first func()) {
	lanes := map[int]*videoLane{}
	defer func() {
		for _, l := range lanes {
			l.close()
		}
	}()
	scratch := make([]byte, w*h*4)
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
		shown := false
		for _, track := range []int{0, 1} {
			i := activeClip(clips, track, t)
			if i < 0 {
				continue
			}
			l := lanes[i]
			if l == nil || l.k != k {
				if l != nil {
					l.close()
				}
				l = openVideoLane(ctx, ff, clips[i], k, w, h, look, fps)
				lanes[i] = l
			}
			dst := scratch
			if !shown {
				dst = img.Pix
			}
			if l.read(dst) && !shown {
				shown = true
			}
			l.k++
		}
		if !shown {
			copy(img.Pix, black.Pix)
		}
		for i, l := range lanes {
			if l.k >= l.end {
				l.close()
				delete(lanes, i)
			}
		}
		for i, cl := range clips {
			if ks := fps.ceil(cl.start); cl.track < 2 && ks > k && ks <= k+int64(fps) && lanes[i] == nil {
				lanes[i] = openVideoLane(ctx, ff, cl, ks, w, h, look, fps)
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
	frames  int64
	pos     int64
	lanes   map[int]*audioLane
	scratch []byte
}

type audioLane struct {
	*pipe
	next int64 // the timeline sample frame read next
}

func newProgramAudio(ff string, clips []programClip, length time.Duration) *programAudio {
	ctx, cancel := context.WithCancel(context.Background())
	var sound []programClip
	for _, c := range clips {
		if c.track >= 2 {
			sound = append(sound, c)
		}
	}
	return &programAudio{ctx: ctx, cancel: cancel, ff: ff, clips: sound, frames: audioFrame(length), lanes: map[int]*audioLane{}}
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
			offset := c.in + time.Duration(lo-cs)*time.Second/48000
			args := []string{"-v", "error", "-nostdin", "-ss", ffSeconds(offset), "-i", c.path, "-t", ffSeconds(c.length - (offset - c.in) + 50*time.Millisecond),
				"-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "2", "-ar", "48000", "-f", "f32le", "pipe:1"}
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
		for k := range count * 2 {
			out[base+k] += float32(c.gain) * math.Float32frombits(binary.LittleEndian.Uint32(raw[k*4:]))
		}
	}
	for k, v := range out {
		out[k] = min(1, max(-1, v))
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
	fps   frameRate
	clips []programClip
	w, h  int
	look  string
	// sourceW and sourceH are V1's frame, before the timeline's aspect.
	sourceW, sourceH int
	length           time.Duration
	audio            *audio.Player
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
}

func newProgramMonitor(ff string, clips []programClip, w, h int, fps frameRate, wake func()) *programMonitor {
	m := &programMonitor{fps: fps, clips: clips, w: w, h: h, ff: ff, wake: wake, free: make(chan *image.RGBA, 8), volume: 1}
	for _, c := range clips {
		m.length = max(m.length, c.end())
	}
	black := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 3; i < len(black.Pix); i += 4 {
		black.Pix[i] = 255
	}
	m.bitmap = ui.NewBitmap(black)
	m.audio = audio.NewPlayer(newProgramAudio(ff, clips, m.length))
	return m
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
	if m.Position() >= m.length-m.fps.at(1) {
		m.Seek(0)
	}
	m.audio.Play()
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
	go renderProgram(ctx, m.ff, m.clips, m.w, m.h, m.look, m.fps, start, last, m.free, frames, m.wake)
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

// Present advances the picture to the sound and returns what to show.
func (m *programMonitor) Present(c *ui.Context) *ui.Bitmap {
	now := c.Now()
	if m.pending >= 0 {
		if wait := 40*time.Millisecond - now.Sub(m.started); wait > 0 && m.frames != nil {
			c.After(wait)
		} else {
			m.startPicture(m.pending, now)
			m.pending = -1
		}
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
	if m.Playing() {
		if m.pending < 0 && !m.waiting && m.next == nil && m.shownAt < pos-600*time.Millisecond && now.Sub(m.started) > time.Second {
			m.pending = pos // the decoder fell behind; resume at the sound
		}
		wait := 15 * time.Millisecond
		if m.next != nil {
			wait = min(max(m.next.at-pos, 4*time.Millisecond), wait)
		}
		c.After(wait)
	}
	return m.bitmap
}

// Waiting reports whether the frame of the last seek has not arrived.
func (m *programMonitor) Waiting() bool { return m.waiting || m.pending >= 0 }

func (m *programMonitor) Close() {
	m.stopPicture()
	m.audio.Close()
}

func (m *programMonitor) same(clips []programClip, w, h int, look string, fps frameRate) bool {
	return m.fps == fps && m.w == w && m.h == h && m.look == look && slices.Equal(m.clips, clips)
}
