package main

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestSubtitleSpacingUsesActiveLayerSelectionAndOneUndo(t *testing.T) {
	for _, track := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(track), func(t *testing.T) {
			a := storeApp(t, subtitle.Cue{ID: "a", Text: "原文AI共2集", EndMs: 2000}, subtitle.Cue{ID: "b", Text: "保留3集", StartMs: 2000, EndMs: 4000})
			_, err := a.store.ApplyTranslation("translated", 0, []project.Edit{{ID: "a", Text: "译文AI共2集", EndMs: 2000}, {ID: "b", Text: "保留译文3集", StartMs: 2000, EndMs: 4000}})
			if err != nil {
				t.Fatal(err)
			}
			state, _ := a.store.Snapshot()
			a.setSnapshot(state)
			a.changeSubtitleTab(min(track, 1))
			a.editRebuiltSource = track == 2
			a.proofreadingSourceTracked = track == 2
			a.markSaved(track, "captions.srt")
			a.setSubtitleChecked("a", true)
			a.query = "保留" // A search filter does not redefine the explicit selection.
			before := *a.snapshot
			work := a.subtitleSpacingWork()
			a.changeSubtitleTab(1 - a.subtitleTab)
			apply, err := work(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			apply()
			doc := a.snapshot.TrackDocument(min(track, 1))
			text, want := subtitle.SourceText(doc.Cues[0]), "原文 AI 共 2 集"
			if track == 1 {
				text, want = doc.Cues[0].Text, "译文 AI 共 2 集"
			}
			if text != want || doc.Cues[0].EndMs != 2000 || !reflect.DeepEqual(doc.Cues[1], before.TrackDocument(min(track, 1)).Cues[1]) {
				t.Fatal("spacing changed selection or timing", doc.Cues)
			}
			if !reflect.DeepEqual(a.snapshot.TrackDocument(1-min(track, 1)), before.TrackDocument(1-min(track, 1))) {
				t.Fatal("spacing changed the other track")
			}
			if track == 2 && doc.Cues[0].Text != "译文AI共2集" {
				t.Fatal("source spacing changed translation")
			}
			if !a.trackUnsaved(track) || a.snapshot.Revision != before.Revision+1 {
				t.Fatal("spacing lost unsaved state or was not one transaction")
			}
			a.undo(false)
			if !reflect.DeepEqual(a.snapshot.Document, before.Document) || !reflect.DeepEqual(a.snapshot.SourceDocument, before.SourceDocument) || a.trackUnsaved(track) {
				t.Fatal("one undo did not restore saved subtitles")
			}
		})
	}
}

func TestSubtitleSpacingAllAndNoOp(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Text: "字幕1", EndMs: 2000}, subtitle.Cue{ID: "b", Text: "字幕2", StartMs: 2000, EndMs: 4000}, subtitle.Cue{ID: "readonly", Text: "图形3", ReadOnly: true, StartMs: 4000, EndMs: 5000})
	a.query = "字幕1"
	apply, err := a.subtitleSpacingWork()(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	apply()
	cues := a.activeDocument().Cues
	if cues[0].Text != "字幕 1" || cues[1].Text != "字幕 2" || cues[2].Text != "图形3" {
		t.Fatal("all scope missed hidden subtitles or edited read-only content", cues)
	}
	a.markSaved(0, "captions.srt")
	revision := a.snapshot.Revision
	apply, err = a.subtitleSpacingWork()(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	apply()
	if a.snapshot.Revision != revision || a.trackUnsaved(0) {
		t.Fatal("repeat spacing created a dirty edit")
	}
}

func TestSubtitleSpacingToolbarFits(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, width := range []int{320, 680, 1800} {
				a := storeApp(t, subtitle.Cue{ID: "a", Text: "使用OneSub处理1080p视频", EndMs: 2000})
				tt := settled(t, a.subtitlesView, width, 900)
				for _, scale := range []float32{1, 2} {
					tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
					for _, label := range []string{locales.TextAutoSpace(), locales.ChineseConvert(), locales.FindReplace()} {
						box, ok := tt.Find(label)
						if !ok || box.W <= 0 || box.X < 0 || box.X+box.W > float32(width)+1 {
							t.Fatal("spacing toolbar clipped", language, width, scale, label, box)
						}
					}
					captureRedesign(t, tt, fmt.Sprintf("subtitle-spacing-%s-%d-%g", language, width, scale))
				}
			}
		})
	}
}
