package main

import (
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestFillerLinesHoldOnlyInterjections(t *testing.T) {
	for text, want := range map[string]bool{
		"嗯嗯": true, "um, uh": true, "Hmm...": true, "呃，啊。": true, "えー": true, "ummm": true,
		"啊，好的": false, "Um, let us start": false, "": false, "...": false, "uh-huh": false,
	} {
		if fillerLine(text) != want {
			t.Errorf("fillerLine(%q) = %v", text, !want)
		}
	}
}

// Edit by text checks lines on the timeline and cuts their video and audio
// on every track as one undo step; the remaining lines follow the cut.
func TestStudioEditByTextCutsCheckedLinesInOneStep(t *testing.T) {
	app := storeApp(t,
		subtitle.Cue{ID: "a", Text: "Hello there", OriginalText: "Hello there", StartMs: 1000, EndMs: 2000},
		subtitle.Cue{ID: "b", Text: "嗯嗯", OriginalText: "嗯嗯", StartMs: 3000, EndMs: 4000},
		subtitle.Cue{ID: "c", Text: "um, uh", OriginalText: "um, uh", StartMs: 5000, EndMs: 6000},
		subtitle.Cue{ID: "d", Text: "Next", OriginalText: "Next", StartMs: 7000, EndMs: 8000},
	)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
	view := settled(app.view, 1440, 960)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	studio := &app.production
	studio.node(studio.sequence).Captions = &sequenceCaptions{}
	studio.libraryTab = 3
	view.Frame()
	if err := view.Click(locales.StudioTextCut()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if len(app.timelineCaptions()) != 4 || !view.HasText("Hello there") {
		t.Fatal("the timeline lines are not listed", app.timelineCaptions())
	}
	if err := view.Click(locales.StudioSelectFillers()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if len(studio.textCut.checked) != 2 || !view.HasText(locales.StudioTextCutCount(2)) {
		t.Fatal("filler lines were not checked", studio.textCut.checked)
	}
	view.Advance(time.Second)
	captureRedesign(t, view, "studio-edit-by-text")
	undoDepth := len(studio.undo)
	if err := view.Click(locales.StudioCutChecked()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	lines := app.timelineCaptions()
	if studio.end() != 10*time.Second || len(lines) != 2 || lines[1].Text != "Next" || lines[1].StartMs != 5000 || len(studio.undo) != undoDepth+1 || len(studio.textCut.checked) != 0 {
		t.Fatal("the checked lines were not cut in one step", studio.end(), lines, len(studio.undo)-undoDepth)
	}
	studio.history(false)
	if studio.end() != 12*time.Second || len(app.timelineCaptions()) != 4 {
		t.Fatal("undo did not restore the cut", studio.end())
	}
}
