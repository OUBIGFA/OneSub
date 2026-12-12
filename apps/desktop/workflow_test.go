package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
)

func TestStudioRender(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("run with build/test.ps1 -CoreOnly")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "source.mp4")
	ctx := context.Background()
	if b, err := jobs.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=25:d=4", "-f", "lavfi", "-i", "sine=duration=4", "-c:v", "libx264", "-c:a", "aac", src).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	s := mcpServer{tools: toolset{ffmpeg: ff, dataRoot: dir}}
	s.tools.worker.Scratch = dir
	s.tools.worker.Executable = os.Getenv("ONESUB_SUBTITLE_WORKER")
	captions := filepath.Join(dir, "input.srt")
	if err := os.WriteFile(captions, []byte("1\n00:00:00,200 --> 00:00:01,200\nHello\n\n2\n00:00:02,000 --> 00:00:03,500\nWorld\n"), 0600); err != nil {
		t.Fatal(err)
	}
	in := workflowInput{Execute: true, OutputDir: dir, Targets: []string{"film"}, Nodes: []flowNode{
		{ID: "src", Kind: "media", Path: src}, {ID: "sub", Kind: "subtitles", Path: captions},
		{ID: "edit", Kind: "autocut", Inputs: []string{"src", "sub"}},
		{ID: "lines", Kind: "project", Inputs: []string{"sub", "edit"}},
		{ID: "voice", Kind: "dub", Inputs: []string{"lines"}},
		{ID: "film", Kind: "soundtrack", Inputs: []string{"edit", "voice"}},
		{ID: "unused", Kind: "speak", Text: "Not requested"},
	}}
	_, out, err := s.runWorkflow(ctx, nil, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Order) != 6 {
		t.Fatal(out)
	}
	info, err := media.Probe(ctx, s.probePath(), out.Files["film"])
	if err != nil || !info.HasVideo() || len(info.Streams) != 2 || info.DurationMs() < 2450 || info.DurationMs() > 2600 {
		t.Fatal(info, err)
	}
	doc, _, err := s.readDocument(ctx, out.Files["lines"])
	if err != nil || len(doc.Cues) != 2 || doc.Cues[1].StartMs != 1000 || doc.Cues[1].EndMs != 2500 {
		t.Fatal(doc, err)
	}
	in.Nodes = []flowNode{
		{ID: "src", Kind: "media", Path: src},
		{ID: "voice", Kind: "speak", Text: "Hello"},
		{ID: "story", Kind: "story", Inputs: []string{"voice", "src"}},
		{ID: "pip", Kind: "overlay", Inputs: []string{"story", "src"}, Width: 100, X: 10, Y: 10},
		{ID: "mix", Kind: "mix", Inputs: []string{"voice", "voice"}, Gains: []float64{.5, .5}},
	}
	in.Targets = []string{"pip", "mix"}
	_, out, err = s.runWorkflow(ctx, nil, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range in.Targets {
		info, err = media.Probe(ctx, s.probePath(), out.Files[id])
		if err != nil || info.DurationMs() <= 0 || info.DurationMs() >= 4000 || info.HasVideo() != (id == "pip") {
			t.Fatal(id, info, err)
		}
	}
}
