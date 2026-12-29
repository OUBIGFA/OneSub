package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/videoencoding"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestStudioMonitorGuidesAndIcons(t *testing.T) {
	ff, red, _ := programSources(t)
	a := nativeForTest(t)
	a.ffmpeg, a.probe, a.mediaPath, a.duration, a.studioPage = ff, os.Getenv("ONESUB_FFPROBE"), red, 3, 1
	info, err := media.Probe(context.Background(), a.probe, red)
	if err != nil {
		t.Fatal(err)
	}
	a.initProduction()
	p := &a.production
	defer p.closeProgram()
	p.recordAsset("video", red, info)
	tt := settled(t, a.view, 1440, 960)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, aspect := range []string{"16:9", "9:16"} {
		p.node("cut").Aspect = aspect
		publishTestEdit(tt)
		tt.Frame()
		for deadline := time.Now().Add(5 * time.Second); p.program.Waiting() && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
			tt.Advance(20 * time.Millisecond)
		}
		if p.program.Waiting() {
			t.Fatal("no decoded picture")
		}
		var r ui.Rect
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleImage && node.Name == locales.StudioProgram() {
				r = node.Bounds
			}
		}
		if r.W < 100 || r.H < 100 {
			t.Fatal("missing program surface", r)
		}
		before := tt.Image()
		for _, name := range []string{locales.StudioProxyMedia(), locales.StudioSafeZones()} {
			b, ok := tt.Find(name)
			if !ok || b.W < 20 {
				t.Fatal("missing button", name, b)
			}
			bg := before.RGBAAt(int(b.X)+3, int(b.Y)+3)
			ink := 0
			for x := int(b.X) + 4; x < int(b.X+b.W)-4; x++ {
				for y := int(b.Y) + 4; y < int(b.Y+b.H)-4; y++ {
					if v := before.RGBAAt(x, y); math.Abs(float64(v.G)-float64(bg.G)) > 30 {
						ink++
					}
				}
			}
			if ink < 8 {
				t.Errorf("empty %s button, ink %d", name, ink)
			}
		}
		if err := tt.Click(locales.StudioSafeZones()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !p.showSafeZones {
			t.Fatal("safe zones not enabled")
		}
		after := tt.Image()
		w, h := float32(p.program.w), float32(p.program.h)
		scale := min(r.W/w, r.H/h)
		w, h = w*scale, h*scale
		left, top := r.X+(r.W-w)/2, r.Y+(r.H-h)/2
		guides := []float32{0.05, 0.1, 0.9, 0.95}
		if aspect == "9:16" {
			guides = []float32{0.06, 0.84}
		}
		for _, edge := range guides {
			hits := 0
			for y := int(top + h*0.25); y < int(top+h*0.7); y++ {
				for x := int(left+w*edge) - 2; x <= int(left+w*edge)+2; x++ {
					if int(after.RGBAAt(x, y).G)-int(before.RGBAAt(x, y).G) > 20 {
						hits++
						break
					}
				}
			}
			if hits < int(h*.35) {
				t.Errorf("%s edge %.2f has %d visible pixels for %.0fx%.0f", aspect, edge, hits, w, h)
			}
		}
		captureRedesign(t, tt, "guides-"+aspect[:1])
		if err := tt.Click(locales.StudioSafeZones()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if p.showSafeZones {
			t.Fatal("safe zones not disabled")
		}
	}
}

func TestStudioSyntheticClipsSurviveView(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 12, 1
	tt := settled(t, a.view, 1440, 1800)
	p := &a.production
	n := p.node(p.sequence)
	redraw := func() { publishTestEdit(tt); tt.Frame(); tt.Frame() }
	if err := tt.Click(locales.StudioAddAdjustmentLayer()); err != nil {
		t.Fatal(err)
	}
	redraw()
	if len(n.Clips) != 3 || len(p.clips) != 3 || !n.Clips[2].Adjustment {
		t.Fatal("adjustment layer disappeared after refresh", len(n.Clips), len(p.clips))
	}
	ex := clipExtra(&p.clips[2])
	ex.LUTPath, ex.LUTIntensity = "test.cube", 0.4
	p.commitSequence()
	p.copyGrade(2)
	p.pasteGrade(0)
	if n.Clips[0].LUTPath != "test.cube" || n.Clips[0].LUTIntensity != 0.4 {
		t.Error("copy grade lost LUT")
	}
	if !p.splitClipAt(2, time.Second) || len(n.Clips) != 4 || n.Clips[2].ID == n.Clips[3].ID {
		t.Fatal("split did not give each layer its own identity")
	}
	p.history(false)
	redraw()
	if len(n.Clips) != 3 || !n.Clips[2].Adjustment {
		t.Fatal("undo lost layer")
	}
	comp, id, err := compoundClipsInSlice(n.Clips, []int{0, 1})
	if err != nil {
		t.Fatal(err)
	}
	n.Clips = comp
	p.restoreTimeline(n)
	redraw()
	idx := findClipID(n.Clips, id)
	if idx < 0 || len(p.clips) != 2 {
		t.Fatal("compound clip disappeared")
	}
	p.edit.Select(idx)
	redraw()
	if err := tt.Click(locales.StudioBreakCompound()); err != nil {
		t.Fatal(err)
	}
	redraw()
	if len(n.Clips) != 3 || findClipID(n.Clips, id) >= 0 {
		t.Fatal("could not break apart compound")
	}
}

func TestStudioDisjointRippleSelection(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "clip.mp4", 12, 1
	tt := settled(t, a.view, 1440, 960)
	p := &a.production
	n := p.node(p.sequence)
	n.Clips = []sequenceClip{{Source: 0, Track: 1, Length: 2000}, {Source: 0, Track: 1, Start: 2000, In: 2000, Length: 4000}, {Source: 0, Track: 1, Start: 6000, In: 6000, Length: 2000}, {Source: 0, Track: 2, Length: 12000}}
	n.Markers = []sequenceMarker{{At: 4000}}
	p.restoreTimeline(n)
	p.edit.Select(0)
	p.edit.ToggleSelect(2)
	publishTestEdit(tt)
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyDelete)
	if len(n.Clips) < 2 || n.Clips[0].Track != 1 || n.Clips[0].In != 2000 || n.Clips[0].Start != 0 || n.Clips[0].Length != 4000 || p.end() != 8*time.Second || len(n.Markers) != 1 || n.Markers[0].At != 2000 {
		t.Fatalf("ripple removed unselected time: %+v, markers %+v", n.Clips, n.Markers)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(n.Clips) != 4 || p.end() != 12*time.Second || n.Markers[0].At != 4000 {
		t.Fatal("ripple was not one undo")
	}
	// A longer clip on a second lane covers two disjoint selections.
	p.rippleRanges([][2]time.Duration{{time.Second, 9 * time.Second}, {2 * time.Second, 3 * time.Second}, {6 * time.Second, 8 * time.Second}})
	if p.end() != 4*time.Second || p.playhead != time.Second {
		t.Errorf("overlapping selections removed time twice: end %v, playhead %v", p.end(), p.playhead)
	}
}

func TestStudioCompoundTimingAndBreakApart(t *testing.T) {
	children := []sequenceClip{
		{ID: "v1", Source: 0, Track: 1, In: 300, Length: 3000},
		{ID: "a1", Source: 0, Track: 2, Length: 3000, Disabled: true},
		{ID: "v2", Source: 1, Track: 0, In: 100, Length: 3000, Reverse: true},
	}
	group := sequenceClip{ID: "group", Source: -1, Track: 1, Start: 2000, Length: 2000, Compound: encodeCompoundChildren(children)}
	flat := flattenCompoundClips([]sequenceClip{group})
	if len(flat) != 2 || flat[0].In != 300 || flat[1].In != 1100 {
		t.Errorf("wrong source window on forward or reverse clip: %+v", flat)
	}
	cues := captionCues([]subtitle.Cue{{StartMs: 400, EndMs: 900, Text: "Hello"}}, []sequenceClip{group}, 0)
	if len(cues) != 1 || cues[0].StartMs != 2100 || cues[0].EndMs != 2600 {
		t.Errorf("compound lost V1 subtitles: %+v", cues)
	}
	for _, disabled := range []bool{false, true} {
		group.Disabled = disabled
		clips, err := breakApartCompoundInSlice([]sequenceClip{group}, 0)
		if err != nil || len(clips) != 3 || !clips[1].Disabled || clips[0].Disabled != disabled || clips[2].Disabled != disabled {
			t.Errorf("break apart lost disabled clips: disabled=%v, children=%d, err=%v", disabled, len(clips), err)
		}
	}
}

func TestStudioMonitorVolume(t *testing.T) {
	a := nativeForTest(t)
	p := &a.production
	p.monitorPlayer = testNativePlayer(t)
	p.program = newProgramMonitor("", nil, 64, 36, 30, time.Second, func() {})
	defer p.closeProgram()
	a.setVolume(37, false, time.Now())
	for _, want := range []float64{.37, 0, .37} {
		if v := p.monitorPlayer.video.Volume(); v != want || p.program.audio.Volume() != want {
			t.Errorf("source=%v timeline=%v want=%v", v, p.program.audio.Volume(), want)
		}
		a.toggleMute(time.Now())
	}
}

func TestStudioProxyPreviewAndOriginalExport(t *testing.T) {
	ff, red, blue := programSources(t)
	a := nativeForTest(t)
	a.ffmpeg, a.probe, a.mediaPath, a.duration, a.studioPage = ff, os.Getenv("ONESUB_FFPROBE"), red, 3, 1
	ctx := context.Background()
	probe := func(path string) media.Info {
		info, err := media.Probe(ctx, a.probe, path)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	a.initProduction()
	p := &a.production
	defer p.closeProgram()
	p.recordAsset("video", red, probe(red))
	tt := settled(t, a.view, 1440, 960)
	root := a.proxyCacheRoot()
	// Give the red clip a visibly different proxy so that reading the wrong
	// file cannot pass a visual comparison by accident.
	target, err := proxyFilePath(root, red)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Link(blue, target); err != nil {
		t.Fatal(err)
	}
	if err = tt.Click(locales.StudioProxyMedia()); err != nil {
		t.Fatal(err)
	}
	defer p.proxies.CancelAll()
	waitFrame := func() {
		publishTestEdit(tt)
		tt.Frame()
		for deadline := time.Now().Add(5 * time.Second); p.program.Waiting() && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
			tt.Advance(25 * time.Millisecond)
		}
		if p.program.Waiting() || p.program.current == nil {
			t.Fatal("missing decoded picture")
		}
	}
	waitFrame()
	if !p.proxies.Enabled() || p.program.current.RGBAAt(160, 90).B < 180 || p.program.clips[1].path != red {
		t.Fatal("timeline did not use proxy video with original audio")
	}
	p.showSafeZones = true
	cover, err := a.timelineFrame(time.Second)(ctx)
	if err != nil || cover == nil || cover.RGBAAt(160, 90).R < 180 {
		t.Fatal("cover used preview media", err)
	}
	dir := t.TempDir()
	s := mcpServer{tools: toolset{ffmpeg: ff, dataRoot: dir}}
	s.tools.worker.Scratch = dir
	out := filepath.Join(dir, "out.mp4")
	in := p.snapshotGraph()
	in.Targets = []string{"cut"}
	captions, track := a.freezeProductionGraph(&in)
	_, err = s.renderSequence(ctx, sequenceRender{in: in, seqID: "cut", captionText: captions, trackText: track, sourceRef: red, output: out, encoder: videoencoding.EncoderCPUH264, quality: "crf20"}, func(media.ComposeProgress) {})
	if err != nil {
		t.Fatal(err)
	}
	rgb, err := jobs.CommandContext(ctx, ff, "-v", "error", "-i", out, "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1").Output()
	if err != nil || len(rgb) != 320*180*3 {
		t.Fatal("missing export frame", err, len(rgb))
	}
	for i := 0; i < len(rgb); i += 3 {
		if rgb[i] < 180 || rgb[i+1] > 45 || rgb[i+2] > 45 {
			t.Fatalf("export contains proxy or guide at pixel %d: %v", i/3, rgb[i:i+3])
		}
	}
	// A new asset arriving after the switch must be transcoded too.
	hd := filepath.Join(dir, "hd.mp4")
	if b, err := testFFmpegH264(ctx, ff, 1920, 1080, []string{"-v", "error", "-f", "lavfi", "-i", "color=green:s=1920x1080:r=30:d=1"}, []string{hd}).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	id := a.studioAsset(hd, probe(hd))
	a.loadStrip(id, p.assets[id])
	var status proxyStatus
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		status = p.proxies.Status(root, hd)
		if status.State != proxyGenerating {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status.State != proxyReady {
		t.Fatalf("proxy not ready: %+v", status)
	}
	if stream := probe(status.ProxyPath).Streams[0]; stream.Width != 1280 || stream.Height != 720 {
		t.Fatalf("wrong proxy size %dx%d", stream.Width, stream.Height)
	}
	if err = tt.Click(locales.StudioProxyMedia()); err != nil {
		t.Fatal(err)
	}
	waitFrame()
	if p.proxies.Enabled() || p.program.current.RGBAAt(160, 90).R < 180 {
		t.Fatal("disabling proxies did not restore original")
	}
}

func TestStudioNumericSpeedAndLockedPlacement(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "clip.mp4", 12, 1
	tt := settled(t, a.view, 1440, 1900)
	p := &a.production
	for i, want := range []float64{1.1, 1.05} {
		p.edit.Select(i)
		p.inspectorTab = 2
		publishTestEdit(tt)
		tt.Frame()
		field, ok := tt.AccessByRole(ui.RoleTextField, locales.StudioSpeedRate())
		if !ok {
			t.Fatal("missing speed input", i)
		}
		tt.ClickAt(field.Bounds.Center())
		tt.Key(0, ui.KeyUp)
		tt.Frame()
		if p.clips[i].Rate() != want || p.node(p.sequence).Clips[i].Speed != want {
			t.Errorf("speed input %d did not reach the timeline: got %v want %v", i, p.clips[i].Rate(), want)
		}
	}
	p.toggleTrackLock(p.clips[1].Track)
	p.assets["other"] = &studioAsset{path: "other.mp4", video: true, audio: true, length: 3000}
	p.place("other", 0, p.end())
	if len(p.clips) != 2 || len(p.node(p.sequence).Inputs) != 1 {
		t.Fatal("linked placement changed a locked lane")
	}
	p.place("other", 1, p.end())
	if len(p.clips) != 3 {
		t.Fatal("locked audio lane blocked an independent overlay")
	}
}

func TestStudioSplitPlaybackKeepsSource(t *testing.T) {
	a := nativeForTest(t)
	a.studioPage = 1
	p := &a.production
	p.splitMonitor, p.monitorMode = true, 1
	source := testNativePlayer(t)
	p.monitorPlayer = source
	p.program = newProgramMonitor("", nil, 64, 36, 30, 3*time.Second, func() {})
	defer p.closeProgram()
	source.Play()
	a.toggleProgram()
	if !p.program.Playing() || p.monitorPlayer != source || source.Playing() || p.monitorMode != 0 {
		t.Fatal("playing the timeline lost or did not pause the split source")
	}
	p.toggleMonitor()
	if p.program.Playing() || !source.Playing() || p.monitorMode != 1 {
		t.Fatal("source and timeline are playing together")
	}
	a.playTimelineFromSpace()
	if !p.program.Playing() || source.Playing() || p.monitorMode != 0 {
		t.Fatal("Space did not activate timeline")
	}
}

func TestStudioClearStopsPreviewWork(t *testing.T) {
	a := nativeForTest(t)
	pm := a.ensureProxyManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pm.running["in-progress"] = proxyRun{cancel: cancel}
	a.clearWorkbench()
	if ctx.Err() == nil || len(pm.running) != 0 {
		t.Fatal("old project still generating proxies")
	}
}

func TestStudioInspectorWritesClipSettings(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 12, 1
	tt := settled(t, a.view, 1440, 1650)
	p := &a.production
	n := p.node(p.sequence)
	show := func(i, tab int) {
		p.edit.Select(i)
		p.inspectorTab = tab
		publishTestEdit(tt)
		tt.Frame()
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	slide := func(label string) {
		t.Helper()
		field, ok := tt.AccessByRole(ui.RoleSlider, label)
		if !ok {
			t.Fatal("missing slider", label)
		}
		tt.ClickAt(field.Bounds.Center())
		tt.Frame()
	}
	show(0, 1)
	click(locales.StudioFillFrame())
	click(locales.StudioRotate90())
	slide(locales.StudioOpacity())
	if c := n.Clips[0]; !c.Fill || c.Rotation != 90 || c.Opacity == nil || math.Abs(*c.Opacity-.5) > .05 {
		t.Errorf("transform not applied: %+v", c)
	}
	show(0, 3)
	slide(locales.StudioVignette())
	if c := n.Clips[0]; c.Adjust == nil || c.Adjust.Vignette < .4 {
		t.Errorf("color not applied: %+v", c.Adjust)
	}
	show(1, 0)
	click(locales.StudioDenoise())
	click(locales.StudioVoiceEnhance())
	slide(locales.StudioFadeIn())
	if c := n.Clips[1]; !c.Denoise || c.DenoiseAmt <= 0 || !c.VoiceEnhance || c.FadeIn < 2000 {
		t.Errorf("audio settings not applied: %+v", c)
	}
}

func TestStudioPasteKeepsAlignmentAndTitle(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "clip.mp4", 12, 1
	settled(t, a.view, 1440, 960)
	p := &a.production
	n := p.node(p.sequence)
	p.edit.Select(0)
	if !p.copySelectedClips() {
		t.Fatal("copy failed")
	}
	p.clips[1].Length = 6 * time.Second
	p.commitSequence()
	p.playhead = 8 * time.Second
	if !p.pasteClipsAtPlayhead() || len(p.clips) != 4 || p.clips[2].Start != 12*time.Second || p.clips[3].Start != p.clips[2].Start {
		t.Errorf("video and audio were pasted at different times: %+v", n.Clips)
	}
	p.toggleTrackLock(p.clips[1].Track)
	if p.pasteClipsAtPlayhead() || len(p.clips) != 4 {
		t.Errorf("partial paste on locked pair")
	}
	a.addTitle(0)
	if !p.copySelectedClips() {
		t.Fatal("title copy failed")
	}
	p.history(false)
	if !p.pasteClipsAtPlayhead() || len(n.Titles) != 1 || n.Titles[0].Text != locales.StudioTitleSample() {
		t.Error("clipboard lost copied title after undo")
	}
}

func TestStudioBinCompoundSources(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "clip.mp4", 12, 1
	settled(t, a.view, 1440, 960)
	p := &a.production
	n := p.node(p.sequence)
	p.graph.Nodes = append(p.graph.Nodes, flowNode{Kind: "media", ID: "other", Path: "other.mp4"})
	n = p.node(p.sequence)
	n.Inputs = append(n.Inputs, "other")
	p.assets["other"] = &studioAsset{path: "other.mp4", video: true, length: 4000}
	n.Clips = []sequenceClip{{ID: "group", Track: 1, Source: -1, Length: 4000, Compound: encodeCompoundChildren([]sequenceClip{
		{ID: "v1", Track: 1, Source: 0, Length: 4000}, {ID: "v2", Track: 0, Source: 1, Length: 4000},
	})}}
	p.restoreTimeline(n)
	if p.assetUsageCount("other") != 1 {
		t.Error("used clip marked as unused inside compound")
	}
	p.toggleTrackLock(p.clips[0].Track)
	a.removeStudioAsset("video")
	if p.node("video") == nil {
		t.Fatal("removed source on locked track")
	}
	p.toggleTrackLock(p.clips[0].Track)
	a.removeStudioAsset("video")
	n = p.node(p.sequence)
	children := n.Clips[0].compoundChildren()
	if len(children) != 1 || children[0].Source != 0 || p.source(0) != p.assets["other"] {
		t.Errorf("wrong children after bin removal: %+v", children)
	}
	p.history(false)
	if p.node("video") == nil || p.assetUsageCount("video") != 1 || p.assetUsageCount("other") != 1 {
		t.Fatal("undo did not restore both references")
	}
}

func TestStudioClipEdgeEdits(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "short.mp4", 3, 1
	settled(t, a.view, 1440, 960)
	p := &a.production
	n := p.node(p.sequence)
	p.setClipSpeed(0, 100)
	if c := n.Clips[0]; c.Length != 30 || sourceSpanMs(c.Length, c.Speed, false) != 3000 {
		t.Errorf("100x requested more frames than the original contains: %d ms at %gx", c.Length, c.Speed)
	}
	p.history(false)
	for _, at := range []time.Duration{10 * time.Millisecond, 2990 * time.Millisecond} {
		p.edit.Select(0)
		p.playhead = at
		if !p.freezeAtPlayhead() {
			t.Fatal("freeze failed", at)
		}
		if err := validateSequence(n.Clips, "V"); err != nil {
			t.Errorf("freeze at %v: %v", at, err)
		}
		p.history(false)
	}
}

func TestStudioFreezeLastFrame(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires media tools")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	src, out := filepath.Join(dir, "tail.mp4"), filepath.Join(dir, "held.mp4")
	// Only the very last frame is blue. Seeking to 2.990 s with accurate
	// input seeking would discard it, leaving no frame for the hold.
	source := "color=red:s=320x180:r=30:d=3,drawbox=c=blue:t=fill:enable=eq(n\\,89)"
	if b, err := testFFmpegH264(ctx, ff, 320, 180, []string{"-v", "error", "-f", "lavfi", "-i", source}, []string{src}).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	cl := programClip{path: src, track: 1, length: 3 * time.Second, in: 2990 * time.Millisecond, freeze: true}
	lane := openVideoLane(ctx, ff, cl, 0, 64, 36, "", sequenceAdjust{}, 30)
	defer lane.close()
	frame := make([]byte, 64*36*4)
	if !lane.read(frame) || frame[2] < 180 {
		t.Error("preview did not hold the last blue frame")
	}
	s := mcpServer{tools: toolset{ffmpeg: ff, dataRoot: dir}}
	n := flowNode{FPS: 30, Clips: []sequenceClip{{Source: 0, Track: 1, In: 2990, Freeze: true, Length: 3000}}}
	args, _, err := s.sequenceArgs(ctx, dir, []string{src}, n)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := jobs.CommandContext(ctx, ff, append(args, out)...).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	rgb, err := jobs.CommandContext(ctx, ff, "-v", "error", "-i", out, "-vf", "scale=1:1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1").Output()
	if err != nil || len(rgb) != 90*3 {
		t.Fatalf("expected 90 exported frames, got %d: %v", len(rgb)/3, err)
	}
	for i := 0; i < len(rgb); i += 3 {
		if rgb[i+2] < 180 {
			t.Fatalf("frame %d is not the last blue frame: %v", i/3, rgb[i:i+3])
		}
	}
}

func TestStudioReplaceMediaSingleUndo(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "clip.mp4", 12, 1
	settled(t, a.view, 1440, 960)
	p := &a.production
	p.setClipSpeed(0, 2)
	n := p.node(p.sequence)
	before := len(p.undo)
	a.applyStudioReplacement("video", &studioAsset{path: "silent.mp4", video: true, length: 4000})
	if a.errorScope != "replace-media" || p.node("video").Path != "clip.mp4" || len(p.undo) != before || n.Clips[0].Length != 6000 {
		t.Fatal("missing audio should reject the replacement without changing the timeline")
	}
	a.applyStudioReplacement("video", &studioAsset{path: "short.mp4", video: true, audio: true, length: 4000})
	if a.errorScope == "replace-media" || n.Clips[0].Length != 2000 || n.Clips[1].Length != 4000 || len(p.undo) != before+1 {
		t.Fatal("replacement did not respect playback speed or undo boundary")
	}
	p.history(false)
	if p.node("video").Path != "clip.mp4" || n.Clips[0].Length != 6000 || n.Clips[1].Length != 12000 {
		t.Fatal("undo did not restore the file and both lengths")
	}
}
