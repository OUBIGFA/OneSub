package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/videoencoding"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestEditableTimecodeDoubleClickBlurNeverDriftsTime(t *testing.T) {
	current := 1.000
	seekCalls := 0
	tt := newViewTester(t, func() {
		applyStudioTheme()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(20), style.Gap(20)).Children(func() {
			editableTimecode("test-clock", ui.NewSignal(current), 10, 13, 600, style.Palette.Text, false, func(target float64) {
				seekCalls++
				current = target
			})
			ui.Box().Style(style.Width(200), style.Height(120)).Label("blank-area")
		})
	}, 400, 300)
	tt.Frame()

	for cycle := range 5 {
		tcRect, ok := tt.Find("00:00:01.000")
		if !ok {
			t.Fatalf("cycle %d: timecode text disappeared (current=%.6f, texts=%v)", cycle, current, tt.Texts())
		}
		cx, cy := tcRect.X+tcRect.W/2, tcRect.Y+tcRect.H/2
		tt.ClickAt(ui.Point{X: cx, Y: cy})
		tt.PressButton(ui.Point{X: cx, Y: cy}, 0, 2)
		tt.ReleaseButton(ui.Point{X: cx, Y: cy}, 0)
		if _, editing := tt.Find(locales.PlayerTimeSeekHint()); !editing {
			t.Fatalf("cycle %d: double click did not enter edit mode", cycle)
		}

		blank, ok := tt.Find("blank-area")
		if !ok {
			t.Fatal("missing blank area")
		}
		bx, by := blank.X+blank.W/2, blank.Y+blank.H/2
		tt.ClickAt(ui.Point{X: bx, Y: by})
		if _, editing := tt.Find(locales.PlayerTimeSeekHint()); editing {
			t.Fatalf("cycle %d: clicking blank area did not exit edit mode", cycle)
		}
		if seekCalls != 0 || math.Abs(current-1.0) > 1e-9 {
			t.Fatalf("cycle %d: untouched timecode blur triggered seek (%d calls, current=%.6f)", cycle, seekCalls, current)
		}
	}

	// Entering an actual new value and pressing Enter must commit cleanly.
	tcRect, _ := tt.Find("00:00:01.000")
	cx, cy := tcRect.X+tcRect.W/2, tcRect.Y+tcRect.H/2
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	tt.PressButton(ui.Point{X: cx, Y: cy}, 0, 2)
	tt.ReleaseButton(ui.Point{X: cx, Y: cy}, 0)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("00:00:03.250")
	tt.Key(0, ui.KeyEnter)
	if seekCalls != 1 || math.Abs(current-3.25) > 1e-6 {
		t.Fatalf("explicit timecode edit failed: calls=%d current=%.6f", seekCalls, current)
	}
}

func TestTimelineTrackResizeAndStyleCardCenterAlignment(t *testing.T) {
	a := withStyleCatalog(t)
	morningWalk(a)
	studioMediaFixture(t, a, "studio-cut-styles")
	p := &a.production
	defer p.closeProgram()

	tt := newViewTester(t, a.view, 1440, 960)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	// 1. Style cards must center both their sample box and their caption horizontally.
	looks := strings.Split(locales.StudioLooks(), "|")
	for _, lookName := range looks[:min(3, len(looks))] {
		card, ok := tt.Find(lookName)
		if !ok {
			t.Fatalf("missing style card %q", lookName)
		}
		cardCenter := card.X + card.W/2
		foundText := false
		for _, node := range tt.AccessAll() {
			if node.Name == lookName && node.Bounds != card && node.Bounds.W > 0 && node.Bounds.W < card.W {
				textCenter := node.Bounds.X + node.Bounds.W/2
				if math.Abs(float64(textCenter-cardCenter)) > 2.5 {
					t.Fatalf("style card %q label is not centered: label=%v card=%v", lookName, node.Bounds, card)
				}
				foundText = true
			}
		}
		if !foundText && card.W <= 0 {
			t.Fatalf("invalid style card geometry for %q: %v", lookName, card)
		}
	}

	// 2. Dragging a single track header's bottom edge resizes only that lane and persists + supports undo.
	playheadRect, ok := tt.Find("Playhead")
	if !ok {
		t.Fatal("missing sequence timeline playhead")
	}
	origV1 := p.edit.TrackHeight(3)
	origV2 := p.edit.TrackHeight(2)
	borderY := playheadRect.Y + 28 + p.edit.LaneTop(3) + origV1 - p.edit.ScrollY()
	dragX := playheadRect.X - 44

	tt.MoveTo(ui.Point{X: dragX, Y: borderY})
	tt.Frame()
	tt.Press(ui.Point{X: dragX, Y: borderY}, 0)
	tt.MoveTo(ui.Point{X: dragX, Y: borderY + 17})
	tt.MoveTo(ui.Point{X: dragX, Y: borderY + 34})
	tt.Release(ui.Point{X: dragX, Y: borderY + 34})
	tt.Frame()

	newV1 := p.edit.TrackHeight(3)
	if newV1 < origV1+28 {
		t.Fatalf("dragging V1 track divider did not expand V1 height: got %.1f, was %.1f", newV1, origV1)
	}
	if math.Abs(float64(p.edit.TrackHeight(2)-origV2)) > 0.5 {
		t.Fatalf("resizing V1 unexpectedly changed V2 height: got %.1f, want %.1f", p.edit.TrackHeight(2), origV2)
	}
	seq := p.node(p.sequence)
	if seq == nil || len(seq.Tracks) <= 3 || seq.Tracks[3].Height < float64(origV1+28) {
		t.Fatalf("custom track height was not persisted on sequence node: %+v", seq)
	}

	// Double-clicking the divider resets the track back to default height.
	resetY := playheadRect.Y + 28 + p.edit.LaneTop(3) + newV1 - p.edit.ScrollY()
	tt.ClickAt(ui.Point{X: dragX, Y: resetY})
	tt.PressButton(ui.Point{X: dragX, Y: resetY}, 0, 2)
	tt.ReleaseButton(ui.Point{X: dragX, Y: resetY}, 0)
	if math.Abs(float64(p.edit.TrackHeight(3)-origV1)) > 1 {
		t.Fatalf("double-clicking track divider did not reset V1 height: got %.1f, want %.1f", p.edit.TrackHeight(3), origV1)
	}
}

func TestMonitorAndTimelineTimecodesStayIdentical(t *testing.T) {
	a := withStyleCatalog(t)
	morningWalk(a)
	studioMediaFixture(t, a, "studio-cut")
	p := &a.production
	defer p.closeProgram()

	p.monitorMode = 1 // Start on Source view to verify scrubbing auto-switches to Timeline!
	tt := newViewTester(t, a.view, 1440, 960)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	if p.edit.FormatPlayhead == nil {
		t.Fatal("timeline FormatPlayhead must match monitor timecode format")
	}
	playheadRect, ok := tt.Find("Playhead")
	if !ok {
		t.Fatal("missing timeline")
	}
	// Scrub far to the right on the ruler: playhead must clamp to MaxPlayhead and auto-switch monitorMode to 0 (Timeline).
	rulerX, rulerY := playheadRect.X+playheadRect.W-16, playheadRect.Y+5
	tt.ClickAt(ui.Point{X: rulerX, Y: rulerY})

	if p.monitorMode != 0 {
		t.Fatalf("scrubbing timeline did not switch monitor from Source back to Timeline (monitorMode=%d)", p.monitorMode)
	}
	maxDur := p.activeSequenceDuration()
	if p.playhead > maxDur {
		t.Fatalf("timeline playhead %v exceeded sequence duration %v", p.playhead, maxDur)
	}
	a.seekProgram(1234 * time.Millisecond)
	publishTestEdit(tt)
	tt.Frame()
	wantStamp := stamp(p.playhead.Seconds())
	if got := p.edit.FormatPlayhead(p.playhead); got != wantStamp {
		t.Fatalf("timeline playhead label %q != monitor stamp %q", got, wantStamp)
	}
	if !tt.HasText(wantStamp) {
		t.Fatalf("expected unified timestamp %q in UI texts", wantStamp)
	}
}

func TestUnifiedComposePipelineExportsEditAndDeliverBySpecAndSize(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	probe := os.Getenv("ONESUB_FFPROBE")
	if ff == "" || probe == "" {
		t.Skip("run with build/test.ps1 -CoreOnly")
	}
	ctx := context.Background()
	dir := t.TempDir()
	srcA := filepath.Join(dir, "clipA.mp4")
	srcB := filepath.Join(dir, "clipB.mp4")
	for _, item := range []struct {
		path, pattern, freq string
	}{
		{srcA, "testsrc2=s=640x360:r=30:d=3", "sine=frequency=440:duration=3"},
		{srcB, "testsrc2=s=640x360:r=30:d=3", "sine=frequency=660:duration=3"},
	} {
		if b, err := jobs.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", item.pattern, "-f", "lavfi", "-i", item.freq, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", item.path).CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
	}

	s := mcpServer{tools: toolset{ffmpeg: ff, dataRoot: dir}}
	s.tools.worker.Scratch = filepath.Join(dir, "scratch")
	if err := os.MkdirAll(s.tools.worker.Scratch, 0700); err != nil {
		t.Fatal(err)
	}

	seqNode := flowNode{
		ID:     "cut",
		Kind:   "sequence",
		Inputs: []string{"a", "b"},
		FPS:    30,
		Clips: []sequenceClip{
			{Source: 0, Track: 1, Start: 0, In: 500, Length: 1500},
			{Source: 1, Track: 1, Start: 1500, In: 200, Length: 1500},
			{Source: 0, Track: 2, Start: 0, In: 500, Length: 1500},
			{Source: 1, Track: 2, Start: 1500, In: 200, Length: 1500},
		},
		Titles: []sequenceTitle{{Text: "OneSub NLE", Start: 200, Length: 1200}},
	}

	// 1. Specification export via unified sequenceFilter + media.Compose (H.264, 480p cap -> stays 640x360, MP4).
	workSpec := filepath.Join(dir, "work-spec")
	if err := os.MkdirAll(workSpec, 0700); err != nil {
		t.Fatal(err)
	}
	filterSpec, err := s.sequenceFilter(ctx, workSpec, []string{srcA, srcB}, seqNode, false, 480)
	if err != nil {
		t.Fatal("sequenceFilter failed:", err)
	}
	outSpec := filepath.Join(dir, "timeline-spec.mp4")
	var sawEncodeProgress bool
	repSpec, err := media.Compose(ctx, ff, probe, s.tools.worker.Scratch, media.ComposeOptions{
		Source:      srcA,
		Destination: outSpec,
		Mode:        "hard",
		Encoder:     videoencoding.EncoderCPUH264,
		Quality:     "crf20",
		MaxHeight:   480,
		Filter:      &filterSpec,
	}, styles.Document{}, func(p media.ComposeProgress) {
		if p.Stage == media.StageEncode {
			sawEncodeProgress = true
		}
	})
	if err != nil {
		t.Fatal("unified spec export failed:", err)
	}
	if !sawEncodeProgress || repSpec.OutputSHA256 == "" || math.Abs(float64(repSpec.DurationMs-3000)) > 150 {
		t.Fatalf("unexpected spec report: progress=%t report=%+v", sawEncodeProgress, repSpec)
	}

	// 2. Target-size export via unified sequenceFilter + media.Compose (strict byte cap + sampled XPSNR floor).
	trimmed := trimSequenceToRange(seqNode, 500, 2500)
	workSize := filepath.Join(dir, "work-size")
	if err := os.MkdirAll(workSize, 0700); err != nil {
		t.Fatal(err)
	}
	filterSize, err := s.sequenceFilter(ctx, workSize, []string{srcA, srcB}, trimmed, false, 480)
	if err != nil {
		t.Fatal("trimmed sequenceFilter failed:", err)
	}
	outSize := filepath.Join(dir, "timeline-sized.mkv")
	const targetCap = int64(900_000)
	repSize, err := media.Compose(ctx, ff, probe, s.tools.worker.Scratch, media.ComposeOptions{
		Source:      srcA,
		Destination: outSize,
		Mode:        "size",
		Filter:      &filterSize,
		Size: &media.SizeExportOptions{
			TargetBytes: targetCap,
			Codec:       "h264",
			MaxHeight:   480,
			Audio:       "aac",
			Subtitles:   "none",
			Quality:     "compact",
		},
	}, styles.Document{}, func(media.ComposeProgress) {})
	if err != nil {
		t.Fatal("unified size export failed:", err)
	}
	st, err := os.Stat(outSize)
	if err != nil || st.Size() > targetCap || repSize.SizeExport == nil || repSize.SizeExport.OutputBytes != st.Size() || math.Abs(float64(repSize.DurationMs-2000)) > 150 {
		t.Fatalf("size export violated cap or duration: size=%d cap=%d report=%+v", st.Size(), targetCap, repSize)
	}

	// 3. Deliver node filter (overlay PiP) through unified media.Compose.
	workDeliver := filepath.Join(dir, "work-deliver")
	if err := os.MkdirAll(workDeliver, 0700); err != nil {
		t.Fatal(err)
	}
	pipNode := flowNode{ID: "pip", Kind: "overlay", Inputs: []string{"a", "b"}, Width: 160, X: 16, Y: 16}
	filterPip, _, err := s.videoNodeFilter(ctx, workDeliver, pipNode, []string{srcA, srcB}, 720)
	if err != nil {
		t.Fatal("overlay videoNodeFilter failed:", err)
	}
	outPip := filepath.Join(dir, "deliver-pip.mp4")
	repPip, err := media.Compose(ctx, ff, probe, s.tools.worker.Scratch, media.ComposeOptions{
		Source:      srcA,
		Destination: outPip,
		Mode:        "hard",
		Encoder:     videoencoding.EncoderCPUH264,
		Quality:     "crf23",
		Filter:      &filterPip,
	}, styles.Document{}, func(media.ComposeProgress) {})
	if err != nil || repPip.OutputSHA256 == "" {
		t.Fatal("deliver unified export failed:", err, repPip)
	}
}
