package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
)

// The edit timeline can export a looping GIF; the workbench keeps its video
// containers even after the timeline chose GIF.
func TestTimelineExportsGIF(t *testing.T) {
	a := nativeForTest(t)
	a.settings.ComposeMode = "hard-gif"
	a.composeScope = composeScopeEdit
	if a.composeContainerExt() != "gif" || len(a.composeContainerOptions()) != 3 {
		t.Fatal("the timeline does not offer GIF")
	}
	a.composeScope = composeScopeWorkbench
	if a.composeContainerExt() != "mp4" || len(a.composeContainerOptions()) != 2 {
		t.Fatal("the workbench export took the timeline's GIF")
	}
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires media tools")
	}
	ctx := context.Background()
	dir := t.TempDir()
	video := filepath.Join(dir, "clip.mp4")
	if b, err := jobs.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=s=1280x720:r=30:d=1", "-c:v", "libx264", "-pix_fmt", "yuv420p", video).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	gif := filepath.Join(dir, "clip.gif")
	if err := videoToGIF(ctx, ff, video, gif, 0); err != nil {
		t.Fatal(err)
	}
	info, err := media.Probe(ctx, os.Getenv("ONESUB_FFPROBE"), gif)
	if err != nil || len(info.Streams) != 1 || info.Streams[0].CodecName != "gif" || info.Streams[0].Height != gifHeight {
		t.Fatal("the GIF is wrong", err, info.Streams)
	}
	if err := videoToGIF(ctx, ff, video, gif, 0); err == nil {
		t.Fatal("an existing GIF was overwritten")
	}
}
