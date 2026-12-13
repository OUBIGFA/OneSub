package main

import (
	"context"
	"image"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
)

// Contact frames come from seeks to key frames, in the source's order, with
// a poster, when it comes first, of the first span; a second opening reads them and the waveform from the
// cache without starting FFmpeg.
func TestStudioPreviewsSeekAndCache(t *testing.T) {
	ff, _, _ := programSources(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "halves.mp4")
	if b, err := jobs.CommandContext(context.Background(), ff, "-v", "error", "-f", "lavfi", "-i", "color=red:s=320x180:r=30:d=1.5", "-f", "lavfi", "-i", "color=blue:s=320x180:r=30:d=1.5",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]", "-map", "[v]", "-map", "2:a",
		"-c:v", "libx264", "-g", "5", "-pix_fmt", "yuv420p", "-c:a", "aac", path).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	key := filepath.Join(dir, "cache", "entry")
	frames, err := contactFrames(context.Background(), ff, path, 3000, key, func(img image.Image) {
		if r, _, b, _ := img.At(previewWidth/2, previewHeight/2).RGBA(); r>>8 < 180 || b>>8 > 80 {
			t.Error("poster is not the first frame")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 6 {
		t.Fatal("frames", len(frames))
	}
	for i, frame := range frames {
		b := frame.Bounds()
		r, _, bl, _ := frame.At(b.Min.X+previewWidth/2, b.Min.Y+previewHeight/2).RGBA()
		red := r>>8 > 180 && bl>>8 < 80
		if red != (i < 3) {
			t.Errorf("frame %d out of order: r=%d b=%d", i, r>>8, bl>>8)
		}
	}
	if _, err := waveformPicture(context.Background(), ff, path, key); err != nil {
		t.Fatal(err)
	}
	// FFmpeg is gone: only the cache can answer.
	cached, err := contactFrames(context.Background(), filepath.Join(dir, "missing.exe"), path, 3000, key, func(image.Image) { t.Error("cache hit started a poster") })
	if err != nil || len(cached) != 6 {
		t.Fatal("cache not used", err, len(cached))
	}
	if _, err := waveformPicture(context.Background(), filepath.Join(dir, "missing.exe"), path, key); err != nil {
		t.Fatal("waveform cache not used", err)
	}
}
