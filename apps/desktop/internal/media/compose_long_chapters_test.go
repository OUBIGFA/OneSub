package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/videoencoding"
)

// A 1 fps video, 44.1 kHz audio and a 90 kHz cover give FFmpeg 9.1 a
// movie timescale large enough to overflow a 600-second chapter packet.
// Keep the fixture small and synthetic; the last chapter deliberately ends
// before the audio/video so a lost chapter track cannot pass via chpl fallback.
func TestCompositionPreservesLongMP4Chapters(t *testing.T) {
	worker, ffmpeg, probe := compositionTestTools(t)
	root := t.TempDir()
	ctx := context.Background()
	cover := filepath.Join(root, "cover.jpg")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=c=blue:size=64x48", "-frames:v", "1", "-update", "1", cover).CombinedOutput(); err != nil {
		t.Fatalf("cover: %v %s", err, out)
	}
	meta := filepath.Join(root, "chapters.ffmetadata")
	if err := os.WriteFile(meta, []byte(";FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=600003\ntitle=Opening\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=600003\nEND=1199991\ntitle=Ending\n"), 0600); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source.mp4")
	args := append([]string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=64x48:rate=1:duration=1200.25", "-f", "lavfi", "-i", "anullsrc=sample_rate=44100:channel_layout=mono:d=1200.25", "-i", cover, "-f", "ffmetadata", "-i", meta, "-map", "0:v", "-map", "2:v", "-map", "1:a", "-map_chapters", "3"}, H264EncodeArgsForSize(context.Background(), ffmpeg, 64, 48, 23, true, "0")...)
	args = append(args, "-c:v:1", "copy", "-disposition:v:1", "attached_pic", "-c:a", "aac", "-aac_coder", "fast", "-movie_timescale", "1000", source)
	if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	input, err := Probe(ctx, probe, source)
	if err != nil || len(input.Chapters) != 2 || input.Chapters[1].EndTime != "1199.991000" {
		t.Fatal("invalid chapter fixture", input.Chapters, err)
	}
	document := compositionTestDocument(t, worker, root, input.FrameAspect())
	for _, mode := range []string{"soft", "hard", "compress", "size"} {
		t.Run(mode, func(t *testing.T) {
			opts := ComposeOptions{Source: source, Destination: filepath.Join(root, mode+".mp4"), Mode: mode, Encoder: videoencoding.EncoderCPUH264, Quality: "crf20", Language: "en"}
			if mode == "size" {
				opts.Size = &SizeExportOptions{TargetBytes: 8000000, Codec: "h264", Audio: "copy", Subtitles: "copy", Quality: "compact"}
			}
			if _, err := Compose(ctx, ffmpeg, probe, root, opts, document, func(ComposeProgress) {}); err != nil {
				t.Fatal(err)
			}
			output, err := Probe(ctx, probe, opts.Destination)
			if err != nil || len(output.Chapters) != 2 {
				t.Fatal(output.Chapters, err)
			}
			for i, want := range input.Chapters {
				got := output.Chapters[i]
				if got.StartTime != want.StartTime || got.EndTime != want.EndTime || got.Tags["title"] != want.Tags["title"] {
					t.Fatalf("chapter %d changed: %+v -> %+v", i+1, want, got)
				}
			}
		})
	}
}
