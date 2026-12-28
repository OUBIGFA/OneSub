package main

import (
	"context"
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
	view := settled(t, app.view, 1440, 960)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	studio := &app.production
	studio.node(studio.sequence).Captions = &sequenceCaptions{}
	studio.libraryTab = 3
	publishTestEdit(view)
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

// Timed filler words are cut from every track as one step; hiding fillers
// changes only the subtitle text, as one project undo.
func TestStudioCutsTimedFillerWordsAndHidesThemInText(t *testing.T) {
	app := storeApp(t,
		subtitle.Cue{ID: "a", Text: "嗯，我们开始", OriginalText: "嗯，我们开始", StartMs: 1000, EndMs: 3000,
			Words: []subtitle.Word{{Text: "嗯", StartMs: 1000, EndMs: 1500}, {Text: "我们", StartMs: 1600, EndMs: 2200}, {Text: "开始", StartMs: 2200, EndMs: 3000}}},
		subtitle.Cue{ID: "b", Text: "Um, next", OriginalText: "Um, next", StartMs: 5000, EndMs: 6000,
			Words: []subtitle.Word{{Text: "Um,", StartMs: 5000, EndMs: 5400}, {Text: "next", StartMs: 5400, EndMs: 6000}}},
	)
	app.mediaPath, app.duration, app.studioPage = "interview.mp4", 12, 1
	view := settled(t, app.view, 1440, 960)
	studio := &app.production
	studio.node(studio.sequence).Captions = &sequenceCaptions{}
	publishTestEdit(view)
	view.Frame()
	ranges := app.fillerWordRanges()
	if len(ranges) != 2 || ranges[0] != [2]time.Duration{time.Second, 1500 * time.Millisecond} {
		t.Fatal("timed filler words were not found", ranges)
	}
	app.cutFillerWords()
	if studio.end() != 12*time.Second-900*time.Millisecond {
		t.Fatal("the filler words were not cut", studio.end())
	}
	lines := app.timelineCaptions()
	if len(lines) != 2 || lines[1].StartMs != 4500 {
		t.Fatal("the lines did not follow the cut", lines)
	}
	studio.history(false)
	if studio.end() != 12*time.Second {
		t.Fatal("one undo did not restore the cut")
	}
	apply, err := app.listTextEditWork(app.fillerEdits())(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	apply()
	if got := app.activeDocument().Cues; got[0].Text != "我们开始" || got[1].Text != "next" || studio.end() != 12*time.Second {
		t.Fatal("hiding fillers changed more than the text", got)
	}
	app.undo(false)
	if got := app.activeDocument().Cues; got[0].Text != "嗯，我们开始" {
		t.Fatal("one undo did not restore the text", got)
	}
}
