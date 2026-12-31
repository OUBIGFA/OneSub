package main

import (
	"context"
	"os"
	"reflect"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// Count visible characters, including supplementary Han and combining accents,
// while ignoring punctuation, whitespace and subtitle formatting.
func TestShortSubtitleSelectionAndBatchDelete(t *testing.T) {
	inLocale(t, "zh-Hans", func() {
		a := storeApp(t,
			subtitle.Cue{ID: "one", Text: "嗯！", StartMs: 0, EndMs: 1000},
			subtitle.Cue{ID: "two", Text: `<i>你，好</i>`, StartMs: 1000, EndMs: 2000},
			subtitle.Cue{ID: "long", Text: "三个字", StartMs: 2000, EndMs: 3000},
			subtitle.Cue{ID: "marks", Text: "……！？", StartMs: 3000, EndMs: 4000},
			subtitle.Cue{ID: "accent", Text: "e\u0301", StartMs: 4000, EndMs: 5000},
			subtitle.Cue{ID: "han", Text: `{\b1}𠮷\N好`, StartMs: 5000, EndMs: 6000})
		a.markSaved(0, "source.srt")
		before := a.snapshot.SourceDocument
		a.query = "嗯" // Batch selection includes rows hidden by search.
		tt := settled(t, a.subtitlesView, 900, 800)
		if err := tt.Click("选择短字幕"); err != nil {
			t.Fatal(err)
		}
		if err := choosePopup(tt, "选择 1–2 个字的字幕"); err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{"one": true, "two": true, "accent": true, "han": true}
		if !reflect.DeepEqual(a.subtitleChecked[0], want) {
			t.Fatal("wrong short subtitle selection", a.subtitleChecked[0])
		}
		if err := tt.Click("删除所选 4 条"); err != nil {
			t.Fatal(err)
		}
		cues := a.snapshot.SourceDocument.Cues
		if len(cues) != 2 || cues[0].ID != "long" || cues[1].ID != "marks" || cues[1].Position != 1 || cues[0].StartMs != 2000 || !a.trackUnsaved(0) {
			t.Fatal("batch deletion lost timing, order or unsaved state", cues)
		}
		a.undo(false)
		if !reflect.DeepEqual(a.snapshot.SourceDocument, before) || a.trackUnsaved(0) {
			t.Fatal("one undo did not restore the whole batch")
		}
	})
}

func TestShortSubtitleSelectionReplacesChecksAndUsesActiveLayer(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Text: "嗯", EndMs: 1000}, subtitle.Cue{ID: "b", Text: "好吧", StartMs: 1000, EndMs: 2000})
	a.checkAllSubtitles()
	a.checkShortSubtitles(1, 1)
	if !reflect.DeepEqual(a.checkedSubtitleIDs(), []string{"a"}) {
		t.Fatal(a.checkedSubtitleIDs())
	}
	a.checkShortSubtitles(2, 2)
	if !reflect.DeepEqual(a.checkedSubtitleIDs(), []string{"b"}) {
		t.Fatal(a.checkedSubtitleIDs())
	}
	_, err := a.store.ApplyTranslation("translate", a.snapshot.Revision, []project.Edit{{ID: "a", Text: "Translation", EndMs: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	translated, _ := a.store.Snapshot()
	a.setSnapshot(translated)
	_, err = a.store.Apply("edit", a.snapshot.Revision, []project.Edit{{ID: "a", Track: "original", Text: "已经改长", EndMs: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	state, _ := a.store.Snapshot()
	a.setSnapshot(state)
	a.checkShortSubtitles(1, 1)
	if a.subtitleSelectionMode() {
		t.Fatal("unmatched filter retained old selection")
	}
	a.checkAllSubtitles()
	if len(a.checkedSubtitleIDs()) != 2 || len(a.checkedRetranslationIDs()) != 1 {
		t.Fatal("selection incorrectly depends on retranslation eligibility")
	}
	before := a.snapshot.Document
	a.deleteCheckedSubtitles()
	if len(a.snapshot.SourceDocument.Cues) != 0 || !reflect.DeepEqual(a.snapshot.Document, before) {
		t.Fatal("delete changed independent working track")
	}
}

func TestBatchDeleteLastTranslationKeepsSaveAndUndo(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Text: "原文", EndMs: 1000})
	_, err := a.store.ApplyTranslation("translated", 0, []project.Edit{{ID: "a", Text: "譯文", EndMs: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	state, _ := a.store.Snapshot()
	a.setSnapshot(state)
	a.changeSubtitleTab(1)
	a.markSaved(1, "translated.srt")
	a.settings.SubtitleOutput.Mode = "translation"
	a.checkAllSubtitles()
	a.deleteCheckedSubtitles()
	if !a.trackUnsaved(1) {
		t.Fatal("deleting the final translation lost unsaved state")
	}
	tt := settled(t, a.subtitlesView, 900, 800)
	if _, ok := tt.Find(locales.ListSave()); !ok {
		t.Fatal("empty changed track has no save action")
	}
	a.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	if data, err := a.encodeTrackWithSkipping(context.Background(), a.activeDocument(), 1, "srt", false); err != nil || len(data) != 0 {
		t.Fatal("empty translation cannot be saved", string(data), err)
	}
	a.undo(false)
	if a.trackUnsaved(1) || len(a.activeDocument().Cues) != 1 {
		t.Fatal("undo did not restore saved translation")
	}
	a.undo(true)
	if a.subtitleTab != 1 || a.settings.SubtitleOutput.Mode != "translation" || !a.hasSubtitleTracks() || len(a.snapshot.OutputDocument(a.settings.SubtitleOutput).Cues) != 0 {
		t.Fatal("redo silently switched output to original subtitles")
	}
	a.composeOpen = true
	dialog := settled(t, a.composeView, 1200, 900)
	if !dialog.HasText(locales.ComposeVideoOnly()) || !dialog.HasText(locales.OutputContent()) {
		t.Fatal("empty output must still offer the original timeline", dialog.Texts())
	}
	a.settings.SubtitleOutput = subtitle.OutputOptions{Mode: "source", SourceTrack: "original"}
	publishTestEdit(dialog)
	dialog.Frame()
	if dialog.HasText(locales.ComposeVideoOnly()) || !dialog.HasText(locales.ComposeMode()) {
		t.Fatal("explicit original selection did not restore subtitle composition", dialog.Texts())
	}
}
