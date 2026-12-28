package main

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestChineseConversionUsesActiveLayerSelectionAndOneUndo(t *testing.T) {
	for _, track := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(track), func(t *testing.T) {
			a := storeApp(t, subtitle.Cue{ID: "a", Text: "這是简體", EndMs: 2000}, subtitle.Cue{ID: "b", Text: "保留繁體", StartMs: 2000, EndMs: 4000})
			_, err := a.store.ApplyTranslation("translated", 0, []project.Edit{{ID: "a", Text: "譯文與原文", EndMs: 2000}, {ID: "b", Text: "保留譯文", StartMs: 2000, EndMs: 4000}})
			if err != nil {
				t.Fatal(err)
			}
			state, _ := a.store.Snapshot()
			a.setSnapshot(state)
			a.changeSubtitleTab(min(track, 1))
			a.editRebuiltSource = track == 2
			a.markSaved(min(track, 1), "captions.srt")
			a.styleClient = styles.Client{Executable: os.Getenv("ONESUB_STYLE_WORKER"), Scratch: t.TempDir()}
			a.setSubtitleChecked("a", true)
			before := *a.snapshot
			work := a.chineseConversionWork("simplified")
			// A later UI change cannot redirect the frozen command.
			a.changeSubtitleTab(1 - a.subtitleTab)
			apply, err := work(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			apply()
			doc := a.snapshot.TrackDocument(min(track, 1))
			text := subtitle.SourceText(doc.Cues[0])
			want := "这是简体"
			if track == 1 {
				text = doc.Cues[0].Text
				want = "译文与原文"
			}
			if text != want || doc.Cues[0].EndMs != 2000 || !reflect.DeepEqual(doc.Cues[1], before.TrackDocument(min(track, 1)).Cues[1]) {
				t.Fatal("conversion changed selection or timing", doc.Cues)
			}
			if !reflect.DeepEqual(a.snapshot.TrackDocument(1-min(track, 1)), before.TrackDocument(1-min(track, 1))) {
				t.Fatal("conversion changed the other track")
			}
			if track == 2 && doc.Cues[0].Text != "譯文與原文" {
				t.Fatal("source conversion changed translation")
			}
			a.undo(false)
			if !reflect.DeepEqual(a.snapshot.Document, before.Document) || !reflect.DeepEqual(a.snapshot.SourceDocument, before.SourceDocument) {
				t.Fatal("conversion was not one undo step")
			}
		})
	}
}

func TestChineseConversionToolbarFitsAndShowsDirections(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, width := range []int{320, 680, 1800} {
				a := storeApp(t, subtitle.Cue{ID: "a", Text: "繁體", EndMs: 2000})
				tt := settled(t, a.subtitlesView, width, 900)
				if width == 680 {
					captureRedesign(t, tt, "subtitle-batch-"+language)
				}
				for _, scale := range []float32{1, 2} {
					tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
					for _, label := range []string{locales.ChineseConvert(), locales.SubtitleSelectShort()} {
						box, ok := tt.Find(label)
						if !ok || box.X < 0 || box.X+box.W > float32(width)+1 {
							t.Fatal("conversion or selection clipped", language, width, scale, label, box)
						}
					}
				}
				if err := tt.Click(locales.ChineseConvert()); err != nil {
					t.Fatal(err)
				}
				// Inspect native menu availability without starting a desktop task.
				if _, ok := tt.Find(locales.ChineseToSimplified()); !ok {
					t.Fatal("simplified command missing")
				}
				if _, ok := tt.Find(locales.ChineseToTraditional()); !ok {
					t.Fatal("traditional command missing")
				}
			}
		})
	}
}
