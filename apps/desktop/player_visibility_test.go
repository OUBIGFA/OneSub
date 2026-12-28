package main

import (
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// Video pixels belong to the native scene and survive removal of task overlays.
func TestPlayerKeepsNativeViewport(t *testing.T) {
	a := nativeForTest(t)
	a.player = testNativePlayer(t)
	a.mediaPath, a.frameAspect = "test-media", 16.0/9
	tt := settled(t, a.playerView, 900, 600)
	for _, task := range []string{"initial", "recognize", "done", "compose", "done"} {
		a.recognitionRunning, a.composeRunning = task == "recognize", task == "compose"
		tt.Frame()
		r, ok := tt.Find(locales.A11yPlayerViewport())
		if !ok {
			t.Fatal("missing viewport")
		}
		p := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2))
		if task == "initial" || task == "done" {
			if p.A != 255 || p.R != 180 {
				t.Fatalf("%s: native scene lost video: %v", task, p)
			}
		} else if p.A != 255 {
			t.Fatalf("%s: missing task overlay: %v", task, p)
		}
	}
}
