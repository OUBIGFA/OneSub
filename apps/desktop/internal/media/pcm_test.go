package media

import (
	"context"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
)

func TestNativeAudioPCMSeekAndClose(t *testing.T) {
	ffmpeg := os.Getenv("ONESUB_FFMPEG")
	if ffmpeg == "" {
		t.Fatal("ONESUB_FFMPEG must identify the prepared media runtime")
	}
	path := filepath.Join(t.TempDir(), "tone.flac")
	cmd := jobs.CommandContext(context.Background(), ffmpeg, "-v", "error", "-f", "lavfi", "-i", "aevalsrc=0.25|0.5:s=48000:d=1", "-c:a", "flac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	d := NewPCMDecoder(ffmpeg, path, time.Second)
	defer d.Close()
	buf := make([]float32, 960)
	n, err := d.Read(buf)
	if err != nil || n != len(buf) || math.Abs(float64(buf[0])-.25) > .001 || math.Abs(float64(buf[1])-.5) > .001 {
		t.Fatal("stereo PCM", n, err, buf[:2])
	}
	if err = d.SetPosition(48000 - 480); err != nil {
		t.Fatal(err)
	}
	n, err = d.Read(buf)
	if err != nil || n != len(buf) {
		t.Fatal("seek lost final audio", n, err)
	}
	if n, err = d.Read(buf); n != 0 || err != io.EOF {
		t.Fatal("end", n, err)
	}
	if err = d.SetPosition(0); err != nil {
		t.Fatal(err)
	}
	if n, err = d.Read(buf); err != nil || n != len(buf) {
		t.Fatal("replay", n, err)
	}
	if err = d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Read(buf); err == nil {
		t.Fatal("read after close")
	}
}

func TestNativeAudioPCMReportsDecodeFailure(t *testing.T) {
	d := NewPCMDecoder(os.Getenv("ONESUB_FFMPEG"), filepath.Join(t.TempDir(), "missing.flac"), time.Second)
	defer d.Close()
	if _, err := d.Read(make([]float32, 128)); err == nil || err == io.EOF {
		t.Fatal("decode failure treated as successful EOF", err)
	}
	if d.Err() == nil {
		t.Fatal("playback owner cannot observe decode error")
	}
}

func TestNativeAudioPCMStatusDoesNotWaitForDecoder(t *testing.T) {
	d := NewPCMDecoder("unused", "unused", time.Second)
	defer d.Close()
	// The decode goroutine owns this lock while reading the child pipe. A
	// stalled read must not make the view wait just to inspect its last error.
	d.mu.Lock()
	done := make(chan struct{})
	go func() { d.Err(); close(done) }()
	select {
	case <-done:
		d.mu.Unlock()
	case <-time.After(100 * time.Millisecond):
		d.mu.Unlock()
		<-done
		t.Fatal("status waits for the decoder pipe")
	}
}
