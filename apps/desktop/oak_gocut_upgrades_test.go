package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"image"
	"image/color"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

func TestAudioEnhanceDuckRampAndCompoundFlatten(t *testing.T) {
	stages := audioEnhanceFilters("voice", true, 0.75, true)
	if len(stages) != 3 {
		t.Fatalf("expected 3 audio enhance stages, got %d (%v)", len(stages), stages)
	}
	if !strings.HasPrefix(stages[0], "afftdn=") || !strings.Contains(stages[2], "acompressor=") {
		t.Fatalf("unexpected audio stages: %v", stages)
	}

	spans := [][2]int64{{1000, 3000}}
	if g := duckGainAt(500, spans, 0.3, 200); math.Abs(g-1.0) > 1e-6 {
		t.Fatalf("outside span expected 1.0, got %f", g)
	}
	if g := duckGainAt(1100, spans, 0.3, 200); g <= 0.31 || g >= 0.99 {
		t.Fatalf("mid-attack ramp expected intermediate gain, got %f", g)
	}
	if g := duckGainAt(2000, spans, 0.3, 200); math.Abs(g-0.3) > 1e-6 {
		t.Fatalf("plateau expected 0.3, got %f", g)
	}
	expr := duckVolumeExpr(spans, 0, 5000, 0.3, 200)
	if !strings.Contains(expr, "between(t,") || !strings.Contains(expr, "min(1,") {
		t.Fatalf("unexpected duckVolumeExpr: %s", expr)
	}

	comp := sequenceClip{
		ID:     "cmp1",
		Source: -1,
		Track:  1,
		Start:  2000,
		In:     500,
		Length: 2000,
		Muted:  true,
		Compound: encodeCompoundChildren([]sequenceClip{
			{ID: "ch1", Source: 0, Track: 1, Start: 0, In: 0, Length: 1500},
			{ID: "ch2", Source: 0, Track: 2, Start: 1500, In: 100, Length: 2000},
		}),
	}
	flat := flattenCompoundClips([]sequenceClip{comp})
	if len(flat) != 2 {
		t.Fatalf("expected 2 flattened children, got %d", len(flat))
	}
	if flat[0].Start != 2000 || flat[0].Length != 1000 || flat[0].In != 500 {
		t.Fatalf("unexpected first flattened child: %+v", flat[0])
	}
	if flat[1].Start != 3000 || flat[1].Length != 1000 || !flat[1].Muted {
		t.Fatalf("unexpected second flattened child: %+v", flat[1])
	}
	nested := sequenceClip{
		Source: -1, Track: 1, Start: 1000, Length: 3000,
		Compound: encodeCompoundChildren([]sequenceClip{{
			Source: -1, Track: 1, Start: 500, In: 250, Length: 2000,
			Compound: encodeCompoundChildren([]sequenceClip{{Source: 0, Track: 1, Start: 0, In: 40, Length: 1000}}),
		}}),
	}
	flat = flattenCompoundClips([]sequenceClip{nested})
	if len(flat) != 1 || flat[0].Source != 0 || flat[0].Start != 1500 || flat[0].Length != 750 || flat[0].In != 290 {
		t.Fatalf("nested compound was not recursively flattened: %+v", flat)
	}
}

func TestValidateSequenceSupportsAdjustmentAndCompound(t *testing.T) {
	clips := []sequenceClip{
		{ID: "c1", Source: 0, Track: 1, Start: 0, Length: 4000, LUTIntensity: 0.8},
		{ID: "a1", Source: 0, Track: 2, Start: 0, Length: 4000, Denoise: true, DenoiseAmt: 0.5, VoiceEnhance: true},
		{ID: "adj1", Source: -1, Track: videoTrackID(2), Start: 500, Length: 2000, Adjustment: true, Look: "coast"},
	}
	if err := validateSequence(clips, "V"); err != nil {
		t.Fatalf("valid sequence with adjustment layer failed: %v", err)
	}
	bad := cloneSequenceClips(clips)
	bad[0].LUTIntensity = 1.5
	if err := validateSequence(bad, "V"); err == nil {
		t.Fatalf("expected error for LUTIntensity > 1")
	}

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 120, G: 80, B: 40, A: 255})
		}
	}
	applyAdjustmentLayerRGBA(img, programClip{adjustment: true, effect: "bw"})
	px := img.RGBAAt(0, 0)
	if px.R != px.G || px.G != px.B {
		t.Fatalf("bw adjustment layer should desaturate pixel, got %+v", px)
	}
}

func TestAudioMeterPeakHoldLUFSAndDecay(t *testing.T) {
	m := newAudioMeterState()
	buf := make([]float32, 2400*2)
	for i := range buf {
		buf[i] = 0.5
	}
	m.Ingest(buf)
	snap := m.Snapshot(true)
	if !snap.Active || snap.Clipped {
		t.Fatalf("expected active non-clipping meter, got %+v", snap)
	}
	if math.Abs(snap.LeftPeakDBFS-(-6.02)) > 0.2 {
		t.Fatalf("expected ~ -6 dBFS, got %f", snap.LeftPeakDBFS)
	}
	if snap.MomentaryLUFS <= -70 {
		t.Fatalf("expected valid momentary LUFS, got %f", snap.MomentaryLUFS)
	}

	m.Ingest([]float32{1.0, 0.2, 0.999, 0.2})
	if !m.Snapshot(true).Clipped {
		t.Fatalf("expected clipped indicator on full-scale sample")
	}
	m.Reset()
	if m.Snapshot(false).LeftPeakDBFS > -90 {
		t.Fatalf("reset should return meter to floor")
	}
}

func TestAudioMeterConsumesWholeVariableAudioBuffer(t *testing.T) {
	m := newAudioMeterState()
	buf := make([]float32, 3600*2)
	for i := range buf {
		buf[i] = 0.25
	}
	m.Ingest(buf)
	m.mu.Lock()
	filled, frames := m.ringFilled, m.windowFrames
	m.mu.Unlock()
	if filled != 1 || frames != 1200 {
		t.Fatalf("variable audio buffer lost bucket remainder: filled=%d frames=%d", filled, frames)
	}
}

func TestPrecisionRollSlipSlideReplaceAndCompound(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "camA.mp4", 20, 1
	a.initProduction()
	p := &a.production
	for i := range p.graph.Nodes {
		if p.graph.Nodes[i].Kind == "sequence" {
			p.sequence = p.graph.Nodes[i].ID
			break
		}
	}
	p.recordAsset("video", "camA.mp4", media.Info{
		Format: struct {
			Duration   string            `json:"duration"`
			StartTime  string            `json:"start_time"`
			FormatName string            `json:"format_name"`
			Tags       map[string]string `json:"tags"`
		}{Duration: "20.0"},
		Streams: []media.Stream{
			{CodecType: "video", CodecName: "h264", Width: 1920, Height: 1080},
			{CodecType: "audio", CodecName: "aac", Channels: 2},
		},
	})
	p.add("media")
	bID := p.selected
	p.node(bID).Path = "camB.mp4"
	p.recordAsset(bID, "camB.mp4", media.Info{
		Format: struct {
			Duration   string            `json:"duration"`
			StartTime  string            `json:"start_time"`
			FormatName string            `json:"format_name"`
			Tags       map[string]string `json:"tags"`
		}{Duration: "15.0"},
		Streams: []media.Stream{
			{CodecType: "video", CodecName: "h264", Width: 1920, Height: 1080},
			{CodecType: "audio", CodecName: "aac", Channels: 2},
		},
	})
	seq := p.node(p.sequence)
	seq.Inputs = []string{"video", bID}
	vLane := trackIDToLane(1, 2, 2)
	p.clips = []timeline.Clip{
		{Input: 0, Track: vLane, Name: "c1", Start: 0, In: 0, Length: 4 * time.Second, Speed: 1, Opacity: 1, Extra: &sequenceClip{ID: "c1"}},
		{Input: 0, Track: vLane, Name: "c2", Start: 4 * time.Second, In: 4 * time.Second, Length: 4 * time.Second, Speed: 1, Opacity: 1, Extra: &sequenceClip{ID: "c2"}},
		{Input: 0, Track: vLane, Name: "c3", Start: 8 * time.Second, In: 8 * time.Second, Length: 4 * time.Second, Speed: 1, Opacity: 1, Extra: &sequenceClip{ID: "c3"}},
	}
	p.commitSequence()

	if !p.rollEdit(0, time.Second) {
		t.Fatalf("rollEdit failed")
	}
	if p.clips[0].Length != 5*time.Second || p.clips[1].Start != 5*time.Second || p.clips[1].Length != 3*time.Second || p.clips[1].In != 5*time.Second {
		t.Fatalf("unexpected roll result: c0=%+v c1=%+v", p.clips[0], p.clips[1])
	}

	if !p.slipClip(1, 500*time.Millisecond) {
		t.Fatalf("slipClip failed")
	}
	if p.clips[1].Start != 5*time.Second || p.clips[1].Length != 3*time.Second || p.clips[1].In != 5500*time.Millisecond {
		t.Fatalf("unexpected slip result: %+v", p.clips[1])
	}

	if !p.slideClip(1, -500*time.Millisecond) {
		t.Fatalf("slideClip failed")
	}
	if p.clips[0].Length != 4500*time.Millisecond || p.clips[1].Start != 4500*time.Millisecond || p.clips[2].Start != 7500*time.Millisecond {
		t.Fatalf("unexpected slide result: c0=%v c1=%v c2=%v", p.clips[0].Length, p.clips[1].Start, p.clips[2].Start)
	}

	clipExtra(&p.clips[1]).Look = "cinema"
	if !p.replaceClipSource(1, 1) {
		t.Fatalf("replaceClipSource failed")
	}
	if p.clips[1].Input != 1 || clipExtra(&p.clips[1]).Look != "cinema" {
		t.Fatalf("replaceClipSource did not preserve grade or switch input")
	}

	adjIdx := p.addAdjustmentLayer(time.Second, 3*time.Second)
	if adjIdx < 0 {
		t.Fatalf("addAdjustmentLayer failed")
	}
	foundAdj := false
	for _, sc := range p.node(p.sequence).Clips {
		if sc.Adjustment && sc.Start == 1000 && sc.Length == 3000 {
			foundAdj = true
		}
	}
	if !foundAdj {
		t.Fatalf("adjustment layer was dropped by commitSequence")
	}
}

func TestUnifiedTimelineOpsAnchorsAndDryRun(t *testing.T) {
	ctx := timelineAnchorContext{
		FPS:        30,
		PlayheadMs: 2500,
		DurationMs: 10000,
		RangeInMs:  1000,
		RangeOutMs: 8000,
		Clips:      []sequenceClip{{ID: "c1", Source: 0, Track: 1, Start: 0, Length: 4000}},
		Markers:    []sequenceMarker{{At: 6000, Label: "Intro"}},
		Captions:   []subtitle.Cue{{StartMs: 1200, EndMs: 3200, Text: "Hello"}},
		BeatsMs:    []int64{500, 1500, 2500},
	}
	cases := map[string]int64{
		"playhead":           2500,
		"cut:c1.end+500ms":   4500,
		"caption:1.start":    1200,
		"marker:Intro-200ms": 5800,
		"beat:2":             1500,
		"30f":                1000,
		"00:01:02.500":       62500,
		"1m5.5s":             65500,
	}
	for expr, want := range cases {
		got, err := resolveTimelineTime(expr, ctx)
		if err != nil || got != want {
			t.Fatalf("resolveTimelineTime(%q) = %d, %v; want %d", expr, got, err, want)
		}
	}

	seq := &flowNode{
		ID:     "seq1",
		Kind:   "sequence",
		Inputs: []string{"m0", "m1"},
		FPS:    30,
		Clips: []sequenceClip{
			{ID: "c1", Source: 0, Track: 1, Start: 0, Length: 4000},
			{ID: "c2", Source: 0, Track: 1, Start: 4000, Length: 4000},
		},
	}

	dryOut, err := applyTimelineOps(seq, nil, []timelineEditOperation{
		{Action: "split_clip", ClipID: "c1", At: "2s"},
		{Action: "add_adjustment_layer", At: "1s", DeltaMs: 2000},
	}, ctx, true)
	if err != nil {
		t.Fatalf("dry_run failed: %v", err)
	}
	if !dryOut.DryRun || len(seq.Clips) != 2 || len(dryOut.AddedClipIDs) != 2 {
		t.Fatalf("dry_run mutated seq or returned wrong diff: len=%d out=%+v", len(seq.Clips), dryOut)
	}

	denoise := true
	enhance := true
	out, err := applyTimelineOps(seq, nil, []timelineEditOperation{
		{Action: "split_clip", ClipID: "c1", At: "2s"},
		{Action: "set_clip_audio", ClipID: "c2", Denoise: &denoise, VoiceEnhance: &enhance},
		{Action: "ripple_delete_ranges", Ranges: []unifiedTimelineRange{{Start: "1s", End: "2s"}}},
	}, ctx, false)
	if err != nil {
		t.Fatalf("applyTimelineOps failed: %v", err)
	}
	if out.DurationBeforeMs != 8000 || out.DurationAfterMs != 7000 {
		t.Fatalf("unexpected duration transition: %+v", out)
	}
}

func TestLiveIPCRoundTripAuthAndStaleCleanup(t *testing.T) {
	root := t.TempDir()
	projPath := filepath.Join(root, "demo.onesub")
	srv, err := startLiveIPCServer(root,
		func(ctx context.Context, fn func() (any, error)) (any, error) { return fn() },
		func() (liveWindowState, error) {
			return liveWindowState{PID: os.Getpid(), ProjectPath: projPath, PlayheadMs: 1234, Timeline: timelineOut{SequenceID: "seq1", Revision: 7}}, nil
		},
		func(in editTimelineIn) (editTimelineOut, error) {
			return editTimelineOut{SequenceID: in.SequenceID, Revision: 8, LiveWindow: true, DryRun: in.DryRun}, nil
		},
		func(atMs int64) error { return nil },
		func(in checkpointRequest) (checkpointResponse, error) {
			return checkpointResponse{Action: in.Action, Revision: 7}, nil
		},
	)
	if err != nil {
		t.Fatalf("startLiveIPCServer: %v", err)
	}
	srv.UpdateProject(projPath, "seq1")

	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(srv.info.Port)+"/v1/health", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("health request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad token, got %d", resp.StatusCode)
	}

	cli, ok := discoverLiveWindow(context.Background(), root, projPath)
	if !ok {
		t.Fatalf("discoverLiveWindow did not find active server")
	}
	st, err := cli.State(context.Background())
	if err != nil || st.PlayheadMs != 1234 || st.Timeline.Revision != 7 {
		t.Fatalf("unexpected live state: %+v err=%v", st, err)
	}
	ed, err := cli.EditTimeline(context.Background(), editTimelineIn{SequenceID: "seq1", DryRun: true})
	if err != nil || !ed.LiveWindow || !ed.DryRun {
		t.Fatalf("unexpected live edit: %+v err=%v", ed, err)
	}

	metaPath := liveWindowMetaPath(root)
	srv.Close()
	_ = os.WriteFile(metaPath, []byte(`{"pid":999999,"port":1,"token":"stale"}`), 0600)
	if _, ok := discoverLiveWindow(context.Background(), root, ""); ok {
		t.Fatalf("stale server should not be discovered")
	}
	if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
		t.Fatalf("stale live-window.json should be removed")
	}
}

func TestRenderQueueDedupeCancelAndProgression(t *testing.T) {
	q := newRenderQueue(nil)
	started := make(chan struct{})
	release := make(chan struct{})
	var secondRan atomic.Bool
	dir := t.TempDir()
	out1 := filepath.Join(dir, "movie.mp4")
	out1Dup := filepath.Join(dir, "MOVIE.MP4")
	out2 := filepath.Join(dir, "movie2.mp4")

	job1, err := q.Enqueue("first", out1, func(ctx context.Context, onProgress func(media.ComposeProgress)) (media.ComposeReport, error) {
		close(started)
		select {
		case <-ctx.Done():
			return media.ComposeReport{}, ctx.Err()
		case <-release:
			return media.ComposeReport{}, nil
		}
	})
	if err != nil {
		t.Fatalf("enqueue job1: %v", err)
	}
	<-started

	if _, err := q.Enqueue("dup", out1Dup, func(ctx context.Context, _ func(media.ComposeProgress)) (media.ComposeReport, error) {
		return media.ComposeReport{}, nil
	}); err == nil {
		t.Fatalf("expected duplicate active output path rejection")
	}

	done2 := make(chan struct{})
	if _, err := q.Enqueue("second", out2, func(ctx context.Context, _ func(media.ComposeProgress)) (media.ComposeReport, error) {
		secondRan.Store(true)
		close(done2)
		return media.ComposeReport{SizeBytes: 42}, nil
	}); err != nil {
		t.Fatalf("enqueue job2: %v", err)
	}

	if !q.Cancel(job1.ID) {
		t.Fatalf("cancel job1 returned false")
	}
	select {
	case <-done2:
	case <-time.After(3 * time.Second):
		t.Fatalf("job2 did not run after canceling job1")
	}
	if !secondRan.Load() {
		t.Fatalf("second job never ran")
	}
	deadline := time.Now().Add(2 * time.Second)
	for q.ActiveCount() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if removed := q.ClearFinished(); removed != 2 {
		t.Fatalf("expected 2 finished jobs cleared, got %d", removed)
	}
}

func TestTimelineExchangeFCPXMLAndOTIO(t *testing.T) {
	seq := flowNode{
		ID:   "seq1",
		Name: "Demo Edit",
		FPS:  30,
		Clips: []sequenceClip{
			{ID: "c1", Source: 0, Track: 1, Start: 0, In: 500, Length: 3000},
			{ID: "a1", Source: 0, Track: 2, Start: 0, In: 500, Length: 3000},
		},
		Markers: []sequenceMarker{{At: 1000, Label: "Hook"}},
	}
	cues := []subtitle.Cue{{StartMs: 200, EndMs: 1800, Text: "Welcome"}}
	inputs := []string{filepath.Join(t.TempDir(), "clip.mp4")}

	fcpxmlBytes, err := ExportFCPXML(seq, inputs, cues, 1920, 1080, 30)
	if err != nil {
		t.Fatalf("ExportFCPXML: %v", err)
	}
	var parsedXML any
	if err := xml.Unmarshal(fcpxmlBytes, &parsedXML); err != nil {
		t.Fatalf("invalid FCPXML: %v\n%s", err, string(fcpxmlBytes))
	}
	if !strings.Contains(string(fcpxmlBytes), "version=\"1.10\"") || !strings.Contains(string(fcpxmlBytes), "Hook") {
		t.Fatalf("unexpected FCPXML content: %s", string(fcpxmlBytes))
	}

	otioBytes, err := ExportOTIO(seq, inputs, cues, 1920, 1080, 30)
	if err != nil {
		t.Fatalf("ExportOTIO: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(otioBytes, &obj); err != nil {
		t.Fatalf("invalid OTIO JSON: %v", err)
	}
	if obj["OTIO_SCHEMA"] != "Timeline.1" {
		t.Fatalf("unexpected OTIO schema: %v", obj["OTIO_SCHEMA"])
	}
}

func TestProxyFallbackStartupGuardAndOneBotModelSwitch(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "footage.mp4")
	_ = os.WriteFile(src, []byte("fake-video-bytes"), 0644)

	pm := newProxyManager()
	pm.SetEnabled(true)
	if got := pm.EffectivePreviewPath(root, src); got != src {
		t.Fatalf("missing proxy must fall back to original, got %s", got)
	}
	p1, err := proxyFilePath(root, src)
	if err != nil {
		t.Fatalf("proxyFilePath: %v", err)
	}
	p2, _ := proxyFilePath(root, src)
	if p1 != p2 {
		t.Fatalf("proxyFilePath not deterministic: %s vs %s", p1, p2)
	}
	if _, err := proxyFilePath(root, "   "); err == nil {
		t.Fatal("proxyFilePath must reject empty/whitespace source path")
	}
	if isOneBotReadOnlyTool("timeline_checkpoint") {
		t.Fatal("timeline_checkpoint mutates project state and must not be marked read-only")
	}

	sentinelPath := startupSentinelPath(root)
	_ = os.MkdirAll(filepath.Dir(sentinelPath), 0700)
	_ = os.WriteFile(sentinelPath, []byte(`{"pid":1,"startedAt":100}`), 0600)
	st := initStartupGuard(root, false)
	if !st.previousCrash || !st.dialogOpen {
		t.Fatalf("expected previousCrash=true when stale sentinel exists, got %+v", st)
	}
	st.markHealthy()
	if _, err := os.Stat(sentinelPath); !os.IsNotExist(err) {
		t.Fatalf("markHealthy must remove startup sentinel")
	}

	a := nativeForTest(t)
	canceled := false
	a.oneBot.running = true
	a.oneBot.cancel = func() { canceled = true }
	a.oneBot.err = "stale rate limit error"
	a.setOneBotModel("gpt-5")
	if !canceled || a.oneBot.err != "" {
		t.Fatalf("setOneBotModel must cancel in-flight run and clear stale error (canceled=%v err=%q)", canceled, a.oneBot.err)
	}
}

func TestInspectorNewControlsRenderInZHAndEN(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			a := nativeForTest(t)
			a.mediaPath, a.duration, a.studioPage = "demo.mp4", 10, 1
			a.initProduction()
			p := &a.production
			p.recordAsset("video", "demo.mp4", media.Info{
				Format: struct {
					Duration   string            `json:"duration"`
					StartTime  string            `json:"start_time"`
					FormatName string            `json:"format_name"`
					Tags       map[string]string `json:"tags"`
				}{Duration: "10.0"},
				Streams: []media.Stream{
					{CodecType: "video", CodecName: "h264", Width: 1920, Height: 1080},
					{CodecType: "audio", CodecName: "aac", Channels: 2},
				},
			})
			p.loudness = media.LoudnessOptions{Enabled: true, Preset: media.LoudnessPresetStreaming}
			p.checkpoints = []project.WorkflowCheckpoint{{Name: "rough-cut", Revision: 1}}

			tt := settled(a.view, 1280, 800)
			p.edit.Select(-1)
			tt.Frame()
			p.edit.Select(0)
			p.inspectorTab = 3
			tt.Frame()
			if len(p.clips) > 1 {
				p.edit.Select(1)
				tt.Frame()
			}
		})
	}
}

func TestLiveTimelineEditPushesUndoAndIsolatesOtherSequence(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "demo.mp4", 10, 1
	a.initProduction()
	p := &a.production
	for i := range p.graph.Nodes {
		if p.graph.Nodes[i].Kind == "sequence" {
			p.sequence = p.graph.Nodes[i].ID
			break
		}
	}
	mainSeq := p.node(p.sequence)
	if mainSeq == nil || len(mainSeq.Clips) == 0 {
		t.Fatal("expected initialized main sequence")
	}
	normalizeTimelineClipIDs(mainSeq.ID, mainSeq.Clips)
	p.restoreTimeline(mainSeq)
	beforeCount := len(mainSeq.Clips)
	otherSeq := flowNode{
		ID: "seq_other", Kind: "sequence", Name: "Other",
		Inputs: slices.Clone(mainSeq.Inputs),
		Clips:  []sequenceClip{{ID: "other_c1", Source: 0, Track: 1, Start: 0, Length: 2000}},
	}
	p.graph.Nodes = append(p.graph.Nodes, otherSeq)
	p.files = map[string]string{p.sequence: "cached-preview.mp4"}

	splitAt := int64(2000)
	if _, err := a.applyLiveTimelineEdit(editTimelineIn{
		SequenceID: p.sequence,
		Operations: []timelineEditOperation{{Action: "split_clip", ClipID: mainSeq.Clips[0].ID, AtMs: &splitAt}},
	}); err != nil {
		t.Fatalf("live edit on active sequence failed: %v", err)
	}
	if len(p.undo) == 0 {
		t.Fatal("live timeline edit must push an undo entry")
	}
	if _, stale := p.files[p.sequence]; stale {
		t.Fatal("live timeline edit must invalidate cached sequence files")
	}
	p.history(false)
	if len(p.node(p.sequence).Clips) != beforeCount {
		t.Fatalf("Ctrl+Z undo did not restore pre-edit clip count: got %d want %d", len(p.node(p.sequence).Clips), beforeCount)
	}

	otherSplitAt := int64(1000)
	if _, err := a.applyLiveTimelineEdit(editTimelineIn{
		SequenceID: "seq_other",
		Operations: []timelineEditOperation{{Action: "split_clip", ClipID: "other_c1", AtMs: &otherSplitAt}},
	}); err != nil {
		t.Fatalf("live edit on secondary sequence failed: %v", err)
	}
	if len(p.node(p.sequence).Clips) != beforeCount {
		t.Fatalf("editing non-active sequence overwrote active sequence clips")
	}
	if len(p.node("seq_other").Clips) != 2 {
		t.Fatalf("secondary sequence was not updated: %+v", p.node("seq_other").Clips)
	}
}

func TestFCPXMLAssetDurationCoversSourceInPointAndCompoundPreviewUsesLiveBounds(t *testing.T) {
	seq := flowNode{
		ID:   "seq1",
		Kind: "sequence",
		Name: "Offset Cut",
		FPS:  30,
		Clips: []sequenceClip{
			{ID: "c1", Source: 0, Track: 1, Start: 0, In: 60000, Length: 3000},
		},
	}
	raw, err := ExportFCPXML(seq, []string{filepath.Join(t.TempDir(), "long.mp4")}, nil, 1920, 1080, 30)
	if err != nil {
		t.Fatalf("ExportFCPXML: %v", err)
	}
	if !strings.Contains(string(raw), `duration="1890/30s"`) {
		t.Fatalf("FCPXML asset duration did not cover clip source range (60s+3s=1890/30s):\n%s", string(raw))
	}

	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "demo.mp4", 10, 1
	a.initProduction()
	p := &a.production
	for i := range p.graph.Nodes {
		if p.graph.Nodes[i].Kind == "sequence" {
			p.sequence = p.graph.Nodes[i].ID
			break
		}
	}
	p.recordAsset("video", "demo.mp4", media.Info{
		Format: struct {
			Duration   string            `json:"duration"`
			StartTime  string            `json:"start_time"`
			FormatName string            `json:"format_name"`
			Tags       map[string]string `json:"tags"`
		}{Duration: "10.0"},
		Streams: []media.Stream{
			{CodecType: "video", CodecName: "h264", Width: 1920, Height: 1080},
		},
	})
	n := p.node(p.sequence)
	n.Clips = []sequenceClip{{
		ID: "comp1", Source: -1, Track: 1, Start: 0, Length: 2000,
		Compound: encodeCompoundChildren([]sequenceClip{{ID: "leaf1", Source: 0, Track: 1, Start: 0, Length: 2000}}),
	}}
	p.restoreTimeline(n)
	p.clips[0].Start = 1500 * time.Millisecond
	p.clips[0].Length = 1000 * time.Millisecond
	sources, _, _ := p.programSources()
	if len(sources) != 1 || sources[0].start != 1500*time.Millisecond || sources[0].length != 1000*time.Millisecond {
		t.Fatalf("compound preview ignored live timeline bounds: %+v", sources)
	}
}
