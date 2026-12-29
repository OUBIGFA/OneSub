package media

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDetectBeatsLevelsAndSafeZone(t *testing.T) {
	// Synthesize 4 seconds of 8kHz mono PCM with percussive impulses every 0.5s.
	const sr = 8000
	samples := make([]float32, sr*4)
	for beat := 0; beat < 7; beat++ {
		start := beat*sr/2 + 400
		for i := 0; i < 400 && start+i < len(samples); i++ {
			env := math.Exp(-float64(i) / 120.0)
			samples[start+i] = float32(0.8 * env * math.Sin(2*math.Pi*220*float64(i)/sr))
		}
	}
	beats := DetectBeatsFromPCM(samples, sr)
	if len(beats) < 4 {
		t.Fatalf("expected >=4 detected beats, got %v", beats)
	}
	levels := ComputeAudioLevelsFromPCM(samples, sr)
	if len(levels) != 4 || levels[0].PeakDBFS <= -20 {
		t.Fatalf("unexpected audio levels: %+v", levels)
	}

	// Verify safe-zone overlay draws onto a real PNG without error.
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "frame.png")
	img := image.NewRGBA(image.Rect(0, 0, 160, 280))
	for y := 0; y < 280; y++ {
		for x := 0; x < 160; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 20, G: 20, B: 20, A: 255})
		}
	}
	f, _ := os.Create(imgPath)
	_ = png.Encode(f, img)
	_ = f.Close()
	w, h, err := DrawSafeZoneOverlayOnPNG(imgPath, "tiktok")
	if err != nil || w != 160 || h != 280 {
		t.Fatalf("safe-zone overlay failed: w=%d h=%d err=%v", w, h, err)
	}
}

func TestAnalyzeMediaAndExtractFrameWithFFmpeg(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	fp := os.Getenv("ONESUB_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("ONESUB_FFMPEG / ONESUB_FFPROBE not set")
	}
	dir := t.TempDir()
	clip := filepath.Join(dir, "sample.mp4")
	// 3s video + tone/silence/tone audio.
	fixArgs := []string{"-nostdin", "-hide_banner", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25:duration=3",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1[a0];anullsrc=r=48000:cl=stereo:d=1[a1];sine=frequency=660:duration=1[a2];[a0][a1][a2]concat=n=3:v=0:a=1",
	}
	fixArgs = append(fixArgs, H264EncodeArgs(context.Background(), ff, 23, true)...)
	fixArgs = append(fixArgs, "-c:a", "aac", "-y", clip)
	cmd := exec.Command(ff, fixArgs...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create fixture failed: %v %s", err, string(out))
	}
	ctx := context.Background()
	cacheDir := filepath.Join(dir, "cache")
	first, err := AnalyzeMedia(ctx, ff, fp, cacheDir, clip, MediaAnalysisOptions{
		SilenceNoiseDB:  -35,
		SilenceMinSec:   0.5,
		IncludeLoudness: true,
		IncludeLevels:   true,
		IncludeBeats:    true,
		IncludeScenes:   true,
	})
	if err != nil {
		t.Fatalf("AnalyzeMedia failed: %v", err)
	}
	if first.Cached || len(first.Silences) == 0 || first.Loudness == nil || !first.Loudness.IsFinite() {
		t.Fatalf("unexpected first analysis: %+v", first)
	}
	second, err := AnalyzeMedia(ctx, ff, fp, cacheDir, clip, MediaAnalysisOptions{
		SilenceNoiseDB:  -35,
		SilenceMinSec:   0.5,
		IncludeLoudness: true,
		IncludeLevels:   true,
		IncludeBeats:    true,
		IncludeScenes:   true,
	})
	if err != nil || !second.Cached {
		t.Fatalf("expected cached analysis on second call, got cached=%v err=%v", second.Cached, err)
	}
	framePath := filepath.Join(dir, "peek.png")
	w, h, err := ExtractFrame(ctx, ff, FrameExtractOptions{InputPath: clip, OutputPath: framePath, AtMs: 1200, SafeZone: "broadcast"})
	if err != nil || w != 320 || h != 180 {
		t.Fatalf("ExtractFrame failed: w=%d h=%d err=%v", w, h, err)
	}
	gridPath := filepath.Join(dir, "grid.png")
	gw, gh, n, err := ExtractContactSheet(ctx, ff, fp, ContactSheetOptions{InputPath: clip, OutputPath: gridPath, Cols: 2, Rows: 2, TileWidth: 160})
	if err != nil || gw <= 160 || gh <= 90 || n != 4 {
		t.Fatalf("ExtractContactSheet failed: %dx%d n=%d err=%v", gw, gh, n, err)
	}
}
