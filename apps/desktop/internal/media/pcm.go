package media

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
)

// PCMDecoder supplies MyGo audio.Decoder with bounded, streamed PCM from the
// existing FFmpeg runtime. MyGo owns playback, resampling and the audio clock;
// this adapter owns decoding and exact source-time seeks, with no WAV cache.
type PCMDecoder struct {
	mu               sync.Mutex
	ctx              context.Context
	cancel           context.CancelFunc
	executable, path string
	frames, position int64
	cmd              *exec.Cmd
	stop             context.CancelFunc
	pipe             io.ReadCloser
	buffer           []byte
	ended            bool
	errMu            sync.Mutex // status reads must not wait for a child pipe
	err              error
}

func NewPCMDecoder(executable, path string, duration time.Duration) *PCMDecoder {
	ctx, cancel := context.WithCancel(context.Background())
	return &PCMDecoder{ctx: ctx, cancel: cancel, executable: executable, path: path, frames: int64(math.Round(duration.Seconds() * 48000))}
}
func (d *PCMDecoder) SampleRate() int { return 48000 }
func (d *PCMDecoder) Channels() int   { return 2 }
func (d *PCMDecoder) Len() int64      { return d.frames }
func (d *PCMDecoder) Err() error      { d.errMu.Lock(); defer d.errMu.Unlock(); return d.err }

func (d *PCMDecoder) setError(err error) error {
	d.errMu.Lock()
	d.err = err
	d.errMu.Unlock()
	return err
}

func (d *PCMDecoder) Read(samples []float32) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.ctx.Err(); err != nil {
		return 0, err
	}
	if err := d.Err(); err != nil {
		return 0, err
	}
	if d.ended {
		return 0, io.EOF
	}
	count := len(samples) / 2 * 2
	if count == 0 {
		return 0, nil
	}
	if d.cmd == nil {
		ctx, stop := context.WithCancel(d.ctx)
		position := strconv.FormatFloat(float64(d.position)/48000, 'f', 9, 64)
		cmd := jobs.CommandContext(ctx, d.executable, "-v", "error", "-nostdin", "-ss", position, "-i", d.path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "2", "-ar", "48000", "-c:a", "pcm_f32le", "-f", "f32le", "pipe:1")
		pipe, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			stop()
			if pipe != nil {
				pipe.Close()
			}
			return 0, d.setError(err)
		}
		d.cmd, d.stop, d.pipe = cmd, stop, pipe
	}
	if cap(d.buffer) < count*4 {
		d.buffer = make([]byte, count*4)
	}
	buffer := d.buffer[:count*4]
	n, err := io.ReadFull(d.pipe, buffer)
	if err != nil {
		waitErr := d.cmd.Wait()
		d.pipe.Close()
		d.stop()
		d.cmd, d.pipe, d.stop = nil, nil, nil
		d.ended = true
		if waitErr != nil {
			return 0, d.setError(fmt.Errorf("audio decode: %w", waitErr))
		}
		if n%8 != 0 {
			return 0, d.setError(errors.New("incomplete PCM audio frame"))
		}
		if err == io.ErrUnexpectedEOF {
			err = io.EOF
		}
	}
	for i := 0; i < n/4; i++ {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(buffer[i*4:]))
	}
	d.position += int64(n / 8)
	return n / 4, err
}

func (d *PCMDecoder) SetPosition(frame int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.ctx.Err(); err != nil {
		return err
	}
	d.stopLocked()
	d.position = max(0, frame)
	d.ended = false
	d.setError(nil)
	return nil
}

func (d *PCMDecoder) stopLocked() {
	if d.cmd == nil {
		return
	}
	d.stop()
	d.pipe.Close()
	d.cmd.Wait() // cancellation is expected when seeking or closing
	d.cmd, d.pipe, d.stop = nil, nil, nil
}

func (d *PCMDecoder) Close() error {
	// Cancel before taking the lock, so an in-flight pipe read can finish.
	d.cancel()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopLocked()
	return nil
}
