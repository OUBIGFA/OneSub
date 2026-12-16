package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

// The command line validates a project, exports its captions and renders its
// saved edit timeline with the window's pipeline, never over existing files.
func TestCommandLineValidatesExportsCaptionsAndRendersProjects(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires media tools")
	}
	ctx := context.Background()
	dir := t.TempDir()
	clip := filepath.Join(dir, "clip.mp4")
	if b, err := jobs.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "color=red:s=320x180:r=30:d=2", "-f", "lavfi", "-i", "sine=duration=2", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", clip).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	store, err := project.Create(filepath.Join(dir, "lesson.onesub"), clip, "", subtitle.Document{Format: "srt", Cues: []subtitle.Cue{{ID: "a", Text: "Hello", OriginalText: "Hello", StartMs: 200, EndMs: 1500}}})
	if err != nil {
		t.Fatal(err)
	}
	graph := workflowInput{Nodes: []flowNode{{ID: "video", Kind: "media"}, {ID: "seq", Kind: "sequence", Inputs: []string{"video"}, Captions: &sequenceCaptions{},
		Clips: []sequenceClip{{Source: 0, Track: 1, Length: 1500}, {Source: 0, Track: 2, Length: 1500}}}}, Targets: []string{"seq"}, OutputDir: dir}
	raw, _ := json.Marshal(graph)
	if _, err = store.SaveWorkflow(0, raw); err != nil {
		t.Fatal(err)
	}
	state, err := store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	projectPath := state.Path
	store.Close()
	s, err := newHeadless(t.TempDir(), t.TempDir(), ff)
	if err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := s.cliValidate(ctx, []string{projectPath, "--json"}, &out, &errs); code != 0 {
		t.Fatal("validate failed", out.String(), errs.String())
	}
	var reports []cliProject
	if err = json.Unmarshal(out.Bytes(), &reports); err != nil || len(reports) != 1 || reports[0].Clips != 2 || reports[0].Captions != 1 || reports[0].DurationMs != 1500 {
		t.Fatal("validate report", out.String(), err)
	}
	captions := filepath.Join(dir, "lesson.vtt")
	if code := s.cliCaptions(ctx, []string{projectPath, "-o", captions, "--mode", "source"}, &out, &errs); code != 0 {
		t.Fatal("captions failed", errs.String())
	}
	if data, err := os.ReadFile(captions); err != nil || !strings.Contains(string(data), "WEBVTT") || !strings.Contains(string(data), "Hello") {
		t.Fatal("captions file", err, string(data))
	}
	target := filepath.Join(dir, "lesson-cli.mp4")
	out.Reset()
	if code := s.cliExport(ctx, []string{projectPath, "--output", target, "--fps", "25", "--json"}, &out, &errs); code != 0 {
		t.Fatal("export failed", out.String(), errs.String())
	}
	info, err := media.Probe(ctx, s.probePath(), target)
	if err != nil || !info.HasVideo() || info.DurationMs() < 1400 || info.DurationMs() > 1700 {
		t.Fatal("exported timeline", err, info.DurationMs())
	}
	if code := s.cliExport(ctx, []string{projectPath, "--output", target}, &out, &errs); code == 0 {
		t.Fatal("an existing output was overwritten")
	}
	folder := filepath.Join(dir, "batch")
	out.Reset()
	if code := s.cliExport(ctx, []string{projectPath, projectPath, "--output", folder, "--format", "gif"}, &out, &errs); code != 0 {
		t.Fatal("batch export failed", out.String(), errs.String())
	}
	if files, _ := filepath.Glob(filepath.Join(folder, "*.gif")); len(files) != 2 {
		t.Fatal("the batch did not write one GIF for each project", files)
	}
}
