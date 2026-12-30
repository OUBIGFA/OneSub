package main

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/weftbase/weft"
)

func TestStoryboardRunReviewDialogAndShotStalePropagation(t *testing.T) {
	a := storeApp(t)
	a.studioPage = 3
	a.initProduction()
	p := &a.production
	p.graph = workflowInput{
		Nodes: []flowNode{
			{
				ID:   "dir1",
				Kind: "director",
				Name: "Director",
				Shots: []scriptShot{
					{Title: "Opening", VisualPrompt: "Rainy neon alley", Dialogue: "Begin", DurationSec: 4},
				},
			},
			{
				ID:     "img1",
				Kind:   "image",
				Name:   "Shot 1",
				Inputs: []string{"dir1"},
				Stale:  false,
			},
		},
		Targets: []string{"img1"},
	}
	p.files = map[string]string{"img1": filepath.Join(t.TempDir(), "img1.png")}
	p.nodeViewMode = 1
	a.openRunReview(p.graph.Targets, locales.NodeRunAll())
	if !a.anyModalOpen() {
		t.Fatal("expected runReview to mark modal open")
	}

	tt := newViewTester(t, a.view, 1440, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText(locales.NodeRunReviewTitle()) {
		t.Fatal("runReviewDialog was not rendered while in Storyboard view")
	}
	if err := tt.Click(locales.ActionCancel()); err != nil {
		t.Fatalf("failed to close runReviewDialog via Cancel: %v", err)
	}
	for range 2 {
		tt.Frame()
	}

	// Editing a shot title in Storyboard view must mark downstream nodes stale.
	if err := tt.Click(locales.NodeShotTitle()); err != nil {
		t.Fatalf("failed to focus shot title input: %v", err)
	}
	tt.Type(" Revised")
	tt.Frame()
	img := p.node("img1")
	if img == nil || !img.Stale {
		t.Fatalf("expected editing shot in storyboard view to mark downstream img1 stale, got %+v", img)
	}
}

func TestWorkflowPreflightReuseAndDeliverCreativeNodes(t *testing.T) {
	ff, probe := os.Getenv("ONESUB_FFMPEG"), os.Getenv("ONESUB_FFPROBE")
	if ff == "" || probe == "" {
		t.Skip("ONESUB_FFMPEG / ONESUB_FFPROBE not set")
	}
	dir := t.TempDir()
	a := storeApp(t)
	a.ffmpeg, a.probe = ff, probe
	a.initProduction()
	p := &a.production

	// Create a real local PNG and a 2.4s WAV narration so image/story run end-to-end.
	pngPath := filepath.Join(dir, "frame.png")
	pic := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			pic.SetRGBA(x, y, color.RGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	if err := savePNG(pngPath, pic); err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(dir, "narration.wav")
	s := mcpServer{tools: a.toolset(), settings: filepath.Join(a.dataRoot, "settings.json")}
	if err := s.ff(context.Background(), "-f", "lavfi", "-i", "sine=frequency=440:duration=2.4", "-ar", "48000", "-ac", "2", audioPath); err != nil {
		t.Fatal(err)
	}

	// 1. Preflight must verify on-disk existence before marking a node as reusable.
	cachedText := filepath.Join(dir, "cached-brief.txt")
	p.graph = workflowInput{
		OutputDir: dir,
		Nodes: []flowNode{
			{ID: "txt1", Kind: "text", Text: "Hero brief", Model: "gpt-4.1"},
			{ID: "txt2", Kind: "text", Inputs: []string{"txt1"}, Text: "Suffix"},
		},
		Targets: []string{"txt2"},
	}
	p.files = map[string]string{"txt1": cachedText}
	rows, needsPaid := a.buildPreflightRows(p.graph.Targets)
	if len(rows) != 2 || rows[0].State == "reuse" || !needsPaid {
		t.Fatalf("missing cached file must not be marked reuse: rows=%+v needsPaid=%v", rows, needsPaid)
	}

	// Once the cached file exists on disk, txt1 is reusable and no longer triggers paid execution.
	if err := os.WriteFile(cachedText, []byte("Cached upstream brief"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, needsPaid = a.buildPreflightRows(p.graph.Targets)
	if rows[0].State != "reuse" || needsPaid {
		t.Fatalf("existing cached upstream file should be reused without paid charge: rows=%+v needsPaid=%v", rows, needsPaid)
	}

	// 2. runWorkflowObserved actually reuses txt1 (skipping paid model call) and forwards its text to txt2.
	in := p.snapshotGraph()
	in.Execute = true
	in.AllowTranslation = false
	p.populateReusableInputs(&in)
	_, res, err := s.runWorkflowObserved(context.Background(), nil, in, nil)
	if err != nil {
		t.Fatalf("runWorkflowObserved failed when upstream paid node was reusable: %v", err)
	}
	if !slices.Contains(res.Reused, "txt1") {
		t.Fatalf("expected txt1 in Reused, got %+v", res.Reused)
	}
	if res.Files["txt1"] != cachedText {
		t.Fatalf("expected txt1 file %q, got %q", cachedText, res.Files["txt1"])
	}
	if !strings.Contains(res.Texts["txt2"], "Cached upstream brief") {
		t.Fatalf("downstream txt2 did not receive reused upstream text: %q", res.Texts["txt2"])
	}

	// 3. selectNodeTake clears stale resultInfo when switching to a different take output file.
	p.recordNodeTake("txt1", "m1", "p1", cachedText, "v1", nil, 10)
	otherFile := filepath.Join(dir, "other.txt")
	_ = os.WriteFile(otherFile, []byte("v2"), 0600)
	p.recordNodeTake("txt1", "m2", "p2", otherFile, "v2", nil, 10)
	var cachedInfo media.Info
	cachedInfo.Format.Duration = "10.0"
	p.resultInfo = map[string]media.Info{"txt1": cachedInfo}
	if !p.selectNodeTake("txt1", 0) {
		t.Fatal("selectNodeTake(0) failed")
	}
	if _, stillCached := p.resultInfo["txt1"]; stillCached {
		t.Fatal("selectNodeTake left stale resultInfo for previous take")
	}

	// 4. executeWorkflowStep (Deliver path) supports creative text & image nodes with explicit DurationMs,
	// and story pads a shorter still clip (1.0s) to match a longer narration (2.4s).
	files := map[string]string{"aud1": audioPath}
	texts := map[string]string{}
	maps := map[string][]flowSpan{}
	txtOut, genTxt, _, _, err := s.executeWorkflowStep(context.Background(), dir, flowNode{ID: "brief1", Kind: "text", Text: "Short prompt"}, nil, files, texts, maps)
	if err != nil || txtOut == "" || genTxt != "Short prompt" {
		t.Fatalf("Deliver executeWorkflowStep failed for text node: out=%q txt=%q err=%v", txtOut, genTxt, err)
	}
	imgNode := flowNode{ID: "img1", Kind: "image", Path: pngPath, DurationMs: 1000}
	imgOut, _, _, _, err := s.executeWorkflowStep(context.Background(), dir, imgNode, nil, files, texts, maps)
	if err != nil || imgOut == "" {
		t.Fatalf("Deliver executeWorkflowStep failed for image node: %v", err)
	}
	imgInfo, err := media.Probe(context.Background(), probe, imgOut)
	if err != nil || imgInfo.DurationMs() < 850 || imgInfo.DurationMs() > 1150 {
		t.Fatalf("image node with DurationMs=1000 produced unexpected duration: %dms err=%v", imgInfo.DurationMs(), err)
	}
	files["img1"] = imgOut
	storyOut, _, _, _, err := s.executeWorkflowStep(context.Background(), dir, flowNode{ID: "story1", Kind: "story", Inputs: []string{"aud1", "img1"}}, nil, files, texts, maps)
	if err != nil || storyOut == "" {
		t.Fatalf("story node failed to pad shorter still clip to narration length: %v", err)
	}
	storyInfo, err := media.Probe(context.Background(), probe, storyOut)
	if err != nil || storyInfo.DurationMs() < 2200 || storyInfo.DurationMs() > 2600 {
		t.Fatalf("story output duration mismatch: %dms err=%v", storyInfo.DurationMs(), err)
	}
}

func TestAdjustmentLayerOpacityFadePreviewExportAndInspector(t *testing.T) {
	ff, probe := os.Getenv("ONESUB_FFMPEG"), os.Getenv("ONESUB_FFPROBE")
	if ff == "" || probe == "" {
		t.Skip("ONESUB_FFMPEG / ONESUB_FFPROBE not set")
	}
	dir := t.TempDir()

	// 1. Preview blending respects opacity, fadeIn, and opacity keyframes.
	makeRedFrame := func() *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 220, G: 40, B: 40, A: 255})
			}
		}
		return img
	}
	scratch := image.NewRGBA(image.Rect(0, 0, 8, 8))
	cl := programClip{
		adjustment: true,
		start:      0,
		length:     2 * time.Second,
		effect:     "bw",
		effectAmt:  1.0,
		opacity:    0.5,
		opacitySet: true,
		fadeIn:     500 * time.Millisecond,
	}
	// At t=0 during fadeIn, weight is 0 -> frame unchanged (still red).
	f0 := makeRedFrame()
	applyAdjustmentLayerAtRGBA(f0, scratch, cl, 0)
	if c := f0.RGBAAt(4, 4); c.R != 220 || c.G != 40 {
		t.Fatalf("expected 0%% adjustment at fadeIn start, got %+v", c)
	}
	// At t=1s (after fadeIn, at 50% opacity), pixel is halfway between red (220,40,40) and grayscale (~94,94,94).
	fHalf := makeRedFrame()
	applyAdjustmentLayerAtRGBA(fHalf, scratch, cl, time.Second)
	cHalf := fHalf.RGBAAt(4, 4)
	if cHalf.R <= 110 || cHalf.R >= 205 || cHalf.G <= 50 || cHalf.G >= 85 {
		t.Fatalf("expected ~50%% blended adjustment pixel, got %+v", cHalf)
	}
	// Keyframe opacity 0 at 0ms -> 1 at 1000ms.
	clKF := programClip{
		adjustment: true,
		start:      0,
		length:     2 * time.Second,
		effect:     "bw",
		effectAmt:  1.0,
		keyframes: []sequenceKeyframe{
			{At: 0, Param: "opacity", Value: 0},
			{At: 1000, Param: "opacity", Value: 1},
		},
	}
	fKF := makeRedFrame()
	applyAdjustmentLayerAtRGBA(fKF, scratch, clKF, time.Second)
	cKF := fKF.RGBAAt(4, 4)
	if cKF.R != cKF.G || cKF.G != cKF.B {
		t.Fatalf("expected 100%% grayscale at opacity keyframe=1, got %+v", cKF)
	}

	// 2. Export sequenceFilter generates valid alpha-blended adjustment layer filters and FFmpeg renders it.
	srcVid := filepath.Join(dir, "red.mp4")
	a := storeApp(t)
	a.ffmpeg, a.probe = ff, probe
	s := mcpServer{tools: a.toolset(), settings: filepath.Join(a.dataRoot, "settings.json")}
	if err := s.ff(context.Background(), "-f", "lavfi", "-i", "color=c=0xdc2828:s=160x90:r=24:d=2", "-c:v", "libopenh264", "-pix_fmt", "yuv420p", srcVid); err != nil {
		t.Fatal(err)
	}
	half := 0.5
	seq := flowNode{
		ID:          "seq1",
		Kind:        "sequence",
		Inputs:      []string{"m1"},
		FPS:         24,
		VideoTracks: 2,
		AudioTracks: 2,
		Clips: []sequenceClip{
			{ID: "c1", Source: 0, Track: 1, Start: 0, Length: 2000},
			{ID: "adj1", Source: -1, Track: 0, Start: 0, Length: 2000, Adjustment: true, Effect: "bw", EffectAmt: 1.0, Opacity: &half, FadeIn: 500},
		},
	}
	filt, err := s.sequenceFilter(context.Background(), dir, []string{srcVid}, seq, false, 0)
	if err != nil {
		t.Fatalf("sequenceFilter failed for adjustment layer with opacity+fade: %v", err)
	}
	scriptBytes, err := os.ReadFile(filt.ScriptPath)
	if err != nil {
		t.Fatal(err)
	}
	script := string(scriptBytes)
	if !strings.Contains(script, "colorchannelmixer=aa=0.5000") || !strings.Contains(script, "fade=t=in:st=0.000:d=0.500:alpha=1") {
		t.Fatalf("expected adjustment layer filter graph to apply opacity and fade, got:\n%s", script)
	}
	outVid := filepath.Join(dir, "out.mp4")
	args := append([]string{}, filt.Inputs...)
	args = append(args, "-/filter_complex", filt.ScriptPath, "-map", filt.VideoMap, "-map", filt.AudioMap, "-r", "24", "-c:v", "libopenh264", "-pix_fmt", "yuv420p", "-c:a", "aac", outVid)
	if err := s.ff(context.Background(), args...); err != nil {
		t.Fatalf("ffmpeg failed rendering adjustment layer opacity/fade filter graph: %v", err)
	}

	// 3. Adjustment layer inspector hides inapplicable Transform/Mask/Speed/Transition controls.
	a.mediaPath, a.duration, a.studioPage = srcVid, 2, 1
	a.initProduction()
	p := &a.production
	p.sequence = "cut"
	p.restoreTimeline(p.node(p.sequence))
	adjIdx := p.addAdjustmentLayer(0, 2*time.Second)
	if adjIdx < 0 {
		t.Fatal("addAdjustmentLayer failed")
	}
	p.edit.Select(adjIdx)
	p.inspectorTab = 1 // Opacity-only tab for adjustment layer
	tt := newViewTester(t, func() {
		applyStudioTheme()
		a.clipInspectorTabs()
		a.clipInspector()
	}, 360, 720)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for range 2 {
		tt.Frame()
	}
	if !tt.HasText(locales.StudioOpacity()) {
		t.Fatal("adjustment layer inspector missing Opacity control")
	}
	if tt.HasText(locales.StudioScale()) || tt.HasText(locales.StudioMask()) || tt.HasText(locales.StudioSpeed()) {
		t.Fatal("adjustment layer inspector must not render inapplicable Scale/Mask/Speed controls")
	}
}

func TestOneBotCanvasModeToolIsolationCompactionAndStatusCancel(t *testing.T) {
	a := storeApp(t,
		subtitle.Cue{ID: "c1", Text: "Hello", OriginalText: "Hello", StartMs: 0, EndMs: 1000},
	)
	a.studioPage = 1
	a.initProduction()

	// 1. Canvas-only mode strips subtitle & timeline mutation tools while preserving canvas tools.
	a.oneBot.mode = "full"
	fullCount := len(a.oneBotTools())
	a.oneBot.mode = "canvas"
	canvasTools := a.oneBotTools()
	a.oneBot.mode = "plan"
	planTools := a.oneBotTools()
	if !(len(planTools) < len(canvasTools) && len(canvasTools) < fullCount) {
		t.Fatalf("expected plan < canvas < full tool count on Edit page, got plan=%d canvas=%d full=%d", len(planTools), len(canvasTools), fullCount)
	}

	// 2. Context compaction never orphans a RoleTool message at index 1 after the summary user message.
	a.oneBot.entries = []oneBotEntry{
		{user: true, text: "First turn"},
		{text: "First reply"},
		{user: true, text: "Second turn"},
		{text: "Second reply"},
	}
	toolCallMsg := weft.Message{
		Role: weft.RoleAssistant,
		Content: []weft.Part{
			weft.ToolCallPart{ID: "call-1", Name: "get_canvas", Args: []byte(`{}`)},
		},
	}
	toolResultMsg := weft.Message{
		Role: weft.RoleTool,
		Content: []weft.Part{
			weft.ToolResultPart{CallID: "call-1", Name: "get_canvas", Content: "nodes: 2"},
		},
	}
	a.oneBot.history = []weft.Message{
		weft.User("turn 1"),
		weft.Assistant("ok 1"),
		weft.User("turn 2"),
		toolCallMsg,
		toolResultMsg,
		weft.Assistant("done 2"),
		weft.User("turn 3"),
		weft.Assistant("done 3"),
	}
	a.compactOneBotContext()
	for i, msg := range a.oneBot.history {
		if msg.Role == weft.RoleTool {
			if i == 0 || a.oneBot.history[i-1].Role != weft.RoleAssistant {
				t.Fatalf("compacted history orphaned RoleTool at index %d: %+v", i, a.oneBot.history)
			}
		}
	}

	// Also verify single-turn long tool loop doesn't orphan RoleTool.
	a.oneBot.history = []weft.Message{
		weft.User("big task"),
		toolCallMsg, toolResultMsg,
		toolCallMsg, toolResultMsg,
		toolCallMsg, toolResultMsg,
		weft.Assistant("all done"),
	}
	a.compactOneBotContext()
	for i, msg := range a.oneBot.history {
		if msg.Role == weft.RoleTool {
			if i == 0 || a.oneBot.history[i-1].Role != weft.RoleAssistant {
				t.Fatalf("single-turn compacted history orphaned RoleTool at index %d", i)
			}
		}
	}

	// 3. Status bar exposes cancel action for active voice and edit tasks.
	voiceCanceled := false
	a.voiceTaskRunning = true
	a.voiceTaskCancel = func() { voiceCanceled = true }
	tt := newViewTester(t, func() {
		applyStudioTheme()
		a.statusActions(false, 1400)
	}, 640, 48)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for range 2 {
		tt.Frame()
	}
	if err := tt.Click(locales.StatusOwnerTask() + locales.ActionCancelTask()); err != nil {
		t.Fatalf("status bar missing cancel button for active voice task: %v", err)
	}
	if !voiceCanceled {
		t.Fatal("clicking status bar cancel button did not cancel voice task")
	}
	a.voiceTaskRunning, a.voiceTaskCancel = false, nil

	editCanceled := false
	a.editTaskRunning = true
	a.editTaskCancel = func() { editCanceled = true }
	publishTestEdit(tt)
	for range 2 {
		tt.Frame()
	}
	if err := tt.Click(locales.StatusOwnerTask() + locales.ActionCancelTask()); err != nil {
		t.Fatalf("status bar missing cancel button for active edit task: %v", err)
	}
	if !editCanceled {
		t.Fatal("clicking status bar cancel button did not cancel edit task")
	}
}
