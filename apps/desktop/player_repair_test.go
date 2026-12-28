package main

import (
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

func TestPlayerViewportSurvivesTasksAndResizing(t *testing.T) {
	a := nativeForTest(t)
	a.player = testNativePlayer(t)
	a.frameAspect = 16.0 / 9
	tt := settled(t, a.playerView, 900, 600)
	for _, state := range []string{"empty", "import", "video", "translate", "compose", "recognize", "done"} {
		a.busy = state == "import" || state == "translate" || state == "compose" || state == "recognize"
		a.composeRunning = state == "compose"
		a.recognitionRunning = state == "recognize"
		if state != "empty" {
			a.mediaPath = "test-media"
		}
		for _, size := range [][2]int{{900, 600}, {550, 900}, {1200, 500}, {700, 650}} {
			tt.Resize(float32(size[0]), float32(size[1]))
			tt.Frame()
			tt.Frame()
			viewport, ok := tt.Find(locales.A11yPlayerViewport())
			area, _ := tt.Find(locales.A11yPlayerSurface())
			if !ok || viewport.W <= 0 || viewport.H <= 0 {
				t.Fatal("viewport missing", state, viewport)
			}
			if viewport.X < area.X-1 || viewport.Y < area.Y-1 || viewport.X+viewport.W > area.X+area.W+1 || viewport.Y+viewport.H > area.Y+area.H+1 {
				t.Fatal("viewport out of area", state, viewport, area)
			}
			if tt.WebViewAt(ui.Point{X: area.X + area.W*.2, Y: area.Y + area.H*.2}) != nil {
				t.Fatal("browser, not native import, receives the first drop", state)
			}
		}
	}
}

func TestParameterContentCannotBlockDividerDrag(t *testing.T) {
	a := withStyleCatalog(t)
	tt := settled(t, a.view, 1800, 1000)
	before, _ := tt.Find(locales.A11yStylePanel())
	x, y := float32(600), before.Y-workbenchInset-.5
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y + 180})
	tt.Release(ui.Point{X: x, Y: y + 180})
	tt.Frame()
	tt.Advance(time.Second)
	after, _ := tt.Find(locales.A11yStylePanel())
	if after.H > max(before.H-180, 180)+2 {
		t.Fatal("natural content height blocked drag", before, after)
	}
	prefs, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
	if err != nil || prefs.TopHeight != float64(a.splitY) {
		t.Fatal("manual size not saved", prefs.TopHeight, a.splitY, err)
	}
}

func TestMuteShowsZeroAndRestoresVolume(t *testing.T) {
	a := nativeForTest(t)
	a.settings.Volume = 37
	tt := settled(t, a.playerView, 900, 600)
	if err := tt.Click(locales.PlayerMute()); err != nil {
		t.Fatal(err)
	}
	if a.audibleVolume() != 0 || !a.settings.Muted {
		t.Fatal("mute did not zero actual volume", a.audibleVolume())
	}
	a.saveSettings()
	prefs, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.settings = prefs
	if err := tt.Click(locales.PlayerUnmute()); err != nil {
		t.Fatal(err)
	}
	if a.audibleVolume() != 37 || a.settings.Muted {
		t.Fatal("unmute lost previous volume")
	}
}

func TestSuccessfulRetryClearsOnlyItsError(t *testing.T) {
	a := nativeForTest(t)
	root := a.dataRoot
	a.dataRoot = filepath.Join(root, "blocked")
	if err := os.WriteFile(a.dataRoot, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	a.saveSettings()
	if a.errorText == "" {
		t.Fatal("failure not reported")
	}
	if err := os.Remove(a.dataRoot); err != nil {
		t.Fatal(err)
	}
	a.saveSettings()
	if a.errorText != "" {
		t.Fatal("successful save left failure", a.errorText)
	}
	a.showError("preview", "preview failed")
	a.saveSettings()
	if a.errorText == "" {
		t.Fatal("unrelated autosave hid preview failure")
	}
	a.clearError("preview")
	if a.errorText != "" {
		t.Fatal("successful retry not cleared")
	}
}

func TestTranslationProgressShowsRealFractionAndStopsOnFailure(t *testing.T) {
	a := nativeForTest(t)
	a.translationLive = newTranslationLive()
	l := a.translationLive
	l.stage = "translate"
	l.done = 3
	l.total = 10
	if l.progress() != .3 {
		t.Fatal(l.progress())
	}
	tt := settled(t, a.translationProgressView, 700, 500)
	if !tt.HasText(locales.Percent(30)) {
		t.Fatal("real percentage missing", tt.Texts())
	}
	l.stage = "analyze"
	l.stopped = "network error"
	publishTestEdit(tt)
	tt.Frame()
	if l.progress() != 0 {
		t.Fatal("interrupted task still animates indefinite progress")
	}
	l.stopped = ""
	if l.progress() != -1 {
		t.Fatal("unknown duration reported a made-up percentage")
	}
}
