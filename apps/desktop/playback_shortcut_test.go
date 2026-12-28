package main

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSpaceRoutesToPlaybackWithoutTakingTextOrDialogKeys(t *testing.T) {
	a := nativeForTest(t)
	a.mediaPath = "local-test-video"
	text := ui.NewSignal("subtitle")
	open := ui.NewSignal(false)
	presses := 0
	tt := settled(t, func() {
		ui.TextArea(text).Label("Editor").Style(s.Width(200), s.Height(80))
		ui.Dialog(open, func(panel ui.Element) { ui.Text("Dialog") })
		a.playbackShortcut(func() { presses++ })
	}, 500, 400)
	tt.Key(0, ui.KeySpace)
	if presses != 1 {
		t.Fatal("Space did not request playback", presses)
	}
	if err := tt.Click("Editor"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeySpace)
	tt.Type(" ")
	if text.Peek() != " " || presses != 1 {
		t.Fatal("Space interfered with text entry", text, presses)
	}
	tt.ClickAt(ui.Point{X: 400, Y: 350})
	open.Set(true)
	tt.Frame()
	tt.Key(0, ui.KeySpace)
	if presses != 1 {
		t.Fatal("playback changed behind a dialog")
	}
	open.Set(false)
	for _, state := range []string{"no-media", "recognizing", "composing"} {
		a.mediaPath = "local-test-video"
		a.recognitionRunning, a.composeRunning, a.translationRunning = false, false, false
		switch state {
		case "no-media":
			a.mediaPath = ""
		case "recognizing":
			a.recognitionRunning = true
		case "composing":
			a.composeRunning = true
		}
		tt.Frame()
		tt.Key(0, ui.KeySpace)
		if presses != 1 {
			t.Fatal("Space bypassed unavailable playback", state)
		}
	}
	// A translation runs beside the workbench and leaves the media playable.
	a.mediaPath, a.composeRunning, a.translationRunning = "local-test-video", false, true
	publishTestEdit(tt)
	tt.Frame()
	tt.Key(0, ui.KeySpace)
	if presses != 2 {
		t.Fatal("a translation blocked playback", presses)
	}
}
