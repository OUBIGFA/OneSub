package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func writeTestReviewPNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
}

func TestParseSeekInput(t *testing.T) {
	cases := []struct {
		in   string
		dur  float64
		want float64
		ok   bool
	}{
		{"45", 120, 45, true},
		{"12.5", 120, 12.5, true},
		{"01:30", 120, 90, true},
		{"1:05.25", 120, 65.25, true},
		{"00:01:23,500", 120, 83.5, true},
		{"999", 120, 120, true},
		{"-5", 120, 0, false},
		{"abc", 120, 0, false},
		{"", 120, 0, false},
	}
	for _, tc := range cases {
		got, ok := parseSeekInput(tc.in, tc.dur)
		if ok != tc.ok {
			t.Fatalf("parseSeekInput(%q) ok=%v want %v", tc.in, ok, tc.ok)
		}
		if ok && math.Abs(got-tc.want) > 1e-4 {
			t.Fatalf("parseSeekInput(%q)=%v want %v", tc.in, got, tc.want)
		}
	}
}

func TestCapCutSpeedSliderRangeAndAtempo(t *testing.T) {
	for _, spd := range []float64{0.1, 0.25, 0.5, 1, 1.5, 2, 4, 10, 50, 100} {
		u := speedToSlider(spd)
		if u < -1e-6 || u > 1+1e-6 {
			t.Fatalf("speedToSlider(%v) out of [0,1]: %v", spd, u)
		}
		back := sliderToSpeed(u)
		tol := max(0.06, spd*0.06)
		if math.Abs(back-spd) > tol {
			t.Fatalf("speed roundtrip %v -> %v -> %v", spd, u, back)
		}
		chain := atempoChain(spd)
		if spd == 1 && chain != "" {
			t.Fatalf("1x atempo should be empty, got %q", chain)
		}
		if spd != 1 && !strings.Contains(chain, "atempo=") {
			t.Fatalf("atempoChain(%v) missing atempo: %q", spd, chain)
		}
	}
	if sliderToSpeed(0) != 0.1 || sliderToSpeed(1) != 100 {
		t.Fatalf("slider endpoints want 0.1..100, got %v..%v", sliderToSpeed(0), sliderToSpeed(1))
	}
}

func TestDropdownMenuAdaptsWidthToContent(t *testing.T) {
	a := withStyleCatalog(t)
	morningWalk(a)
	a.studioPage = 0
	tt := settled(t, a.view, 1800, 960)
	var trig ui.Rect
	foundTrig := false
	for _, item := range tt.AccessAll() {
		if item.Name == locales.PunctuationWidth() && item.Bounds.W > 0 && item.Bounds.Y < 260 {
			trig = item.Bounds
			foundTrig = true
			break
		}
	}
	if !foundTrig {
		t.Fatalf("missing toolbar punctuation width trigger %q", locales.PunctuationWidth())
	}
	tt.ClickAt(ui.Point{X: trig.X + trig.W/2, Y: trig.Y + trig.H/2})
	tt.Frame()
	var menuRect ui.Rect
	found := false
	for _, item := range tt.AccessAll() {
		if (item.Role == ui.RoleMenu || item.Role == ui.RoleMenuItem || item.Role == ui.RoleMenuItemCheckBox || item.Role == ui.RoleMenuItemRadio) && item.Bounds.W > 0 {
			if !found || item.Bounds.W > menuRect.W {
				menuRect = item.Bounds
			}
			found = true
		}
	}
	if !found {
		t.Fatal("punctuation width dropdown menu did not open")
	}
	// Previously hardcoded MinWidth(220) left large empty space on short labels.
	if menuRect.W >= 200 {
		t.Fatalf("dropdown menu width %.1f still has excessive whitespace (expected < 200)", menuRect.W)
	}
	if dir := os.Getenv("ONESUB_UI_REVIEW_DIR"); dir != "" {
		writeTestReviewPNG(t, filepath.Join(dir, "dropdown-punctuation-width-dark.png"), tt.Image())
	}
}

func TestMediaBinLargeSmallDifferenceAndSmoothZoom(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 20, 1
	tt := settled(t, a.view, 1440, 900)

	measureCard := func(viewMode int, zoom float64) float32 {
		a.settings.StudioBinView = viewMode
		a.settings.StudioBinZoom = zoom
		publishTestEdit(tt)
		tt.Frame()
		tt.Frame()
		r, ok := tt.Find("interview.mp4")
		if !ok {
			t.Fatalf("missing media bin card interview.mp4 in mode %d zoom %.2f", viewMode, zoom)
		}
		return r.W
	}

	largeW := measureCard(0, 0.72)
	smallW := measureCard(1, 0.28)
	if largeW-smallW < 50 {
		t.Fatalf("large thumbnail (%.1f) and small thumbnail (%.1f) do not clearly differ", largeW, smallW)
	}
	if dir := os.Getenv("ONESUB_UI_REVIEW_DIR"); dir != "" {
		a.settings.StudioBinView, a.settings.StudioBinZoom = 0, 0.72
		publishTestEdit(tt)
		tt.Frame()
		writeTestReviewPNG(t, filepath.Join(dir, "bin-large-thumbnails.png"), tt.Image())
		a.settings.StudioBinView, a.settings.StudioBinZoom = 1, 0.28
		publishTestEdit(tt)
		tt.Frame()
		writeTestReviewPNG(t, filepath.Join(dir, "bin-small-thumbnails.png"), tt.Image())
	}

	// Verify continuous smooth resizing across slider values in both Large and Small modes.
	for _, mode := range []int{0, 1} {
		prev := float32(0)
		for _, z := range []float64{0.1, 0.3, 0.5, 0.7, 0.9} {
			w := measureCard(mode, z)
			if prev > 0 && w <= prev+1 {
				t.Fatalf("mode %d zoom %.2f width %.1f did not smoothly increase over %.1f", mode, z, w, prev)
			}
			prev = w
		}
		measureCard(mode, 0.25)
		tt.HoldModifiers(ui.Cmd)
		for range 2 {
			card, _ := tt.Find("interview.mp4")
			tt.Scroll(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2}, 0, -90)
			zoomed, _ := tt.Find("interview.mp4")
			if zoomed.W <= card.W {
				t.Fatal("wheel zoom did not update the thumbnail", mode, a.binZoom(), card, zoomed)
			}
		}
		tt.HoldModifiers(0)
	}
}

func TestDynamicTracksSoloLinkageDetachAndBlendMask(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath, a.duration, a.studioPage = "interview.mp4", 12, 1
	tt := settled(t, a.view, 1440, 900)
	p := &a.production

	// Add V3 and A3 tracks and verify undo restores counts cleanly.
	if !p.addVideoTrack() || !p.addAudioTrack() {
		t.Fatal("failed to add dynamic video/audio tracks")
	}
	vCount, aCount := p.trackCounts()
	if vCount != 3 || aCount != 3 {
		t.Fatalf("expected 3V 3A tracks, got %dV %dA", vCount, aCount)
	}
	// Place clip on V3 (trackID 100) and verify validation accepts dynamic tracks.
	p.place(p.assetID, videoTrackID(3), 0)
	n := p.node(p.sequence)
	if err := validateSequence(n.Clips, "V"); err != nil {
		t.Fatalf("validateSequence rejected dynamic V3 clip: %v", err)
	}
	// Remove V3 track and verify clip on V3 is removed cleanly.
	v3Lane := trackIDToLane(videoTrackID(3), 3, 3)
	if !p.removeTrack(v3Lane) {
		t.Fatal("failed to remove V3 track")
	}
	vCount, aCount = p.trackCounts()
	if vCount != 2 || aCount != 3 {
		t.Fatalf("expected 2V 3A after removing V3, got %dV %dA", vCount, aCount)
	}
	// Undo track removal restores V3.
	p.history(false)
	vCount, _ = p.trackCounts()
	if vCount != 3 {
		t.Fatalf("undo did not restore V3 track, got %dV", vCount)
	}

	// Solo A1 mutes A2/A3 automatically.
	a1Lane := trackIDToLane(audioTrackID(1), 3, 3)
	a2Lane := trackIDToLane(audioTrackID(2), 3, 3)
	p.toggleTrackSolo(a1Lane)
	if audioTrackEffectiveMuted(n.Tracks, a1Lane, 3, 3) {
		t.Fatal("soloed A1 should not be effectively muted")
	}
	if !audioTrackEffectiveMuted(n.Tracks, a2Lane, 3, 3) {
		t.Fatal("non-soloed A2 should be effectively muted when A1 is soloed")
	}

	// Copy / paste clips and toggle disabled state.
	beforeCount := len(p.clips)
	p.edit.Select(0)
	if !p.copySelectedClips() {
		t.Fatal("copySelectedClips failed")
	}
	p.playhead = 15 * time.Second
	if !p.pasteClipsAtPlayhead() || len(p.clips) <= beforeCount {
		t.Fatalf("pasteClipsAtPlayhead did not add clips: before=%d after=%d", beforeCount, len(p.clips))
	}
	if !p.toggleClipDisabled(0) || !p.clips[0].Disabled {
		t.Fatal("toggleClipDisabled did not disable clip 0")
	}

	// Verify blend mode and mask compositing.
	dst := image.NewRGBA(image.Rect(0, 0, 16, 16))
	src := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			dst.SetRGBA(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
			src.SetRGBA(x, y, color.RGBA{R: 128, G: 128, B: 128, A: 255})
		}
	}
	compositeClipRGBAStyled(dst, src, 1, 0, 0, 0, false, false, 1, "", 1, "multiply", "circle", 0.5, 0, false)
	center := dst.RGBAAt(8, 8)
	corner := dst.RGBAAt(0, 0)
	if center.R >= 150 {
		t.Fatalf("multiply blend inside circle mask expected darkened R, got %d", center.R)
	}
	if corner.R != 200 {
		t.Fatalf("outside circle mask should preserve dst R=200, got %d", corner.R)
	}

	// Capture speed slider tab screenshot in review mode.
	if dir := os.Getenv("ONESUB_UI_REVIEW_DIR"); dir != "" {
		p.inspectorTab = 2
		p.edit.Select(0)
		publishTestEdit(tt)
		tt.Frame()
		writeTestReviewPNG(t, filepath.Join(dir, "inspector-capcut-speed-slider.png"), tt.Image())
	}
}
