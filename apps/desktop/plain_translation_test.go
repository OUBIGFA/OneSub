package main

import (
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestPlainTranslationTrackIsNotLabeledOptimized(t *testing.T) {
	doc := subtitle.Document{Cues: []subtitle.Cue{{ID: "a", StartMs: 0, EndMs: 1000, Text: "译文", TranslationSource: "Source", Translated: true}}}
	a := &NativeApp{snapshot: &project.Snapshot{Document: doc}}
	a.settings.OptimizeTimeline = true // a future task's switch cannot rename this result
	if a.translationTrackLabel() != locales.TabTranslation() {
		t.Fatal("direct translation is presented as optimized subtitles")
	}
	a.snapshot.Document.Cues[0].SourceRange = &subtitle.SourceRange{FirstAtom: "a", LastAtom: "b", Reason: "joined"}
	a.settings.OptimizeTimeline = false
	if a.translationTrackLabel() != locales.TabRebuilt() {
		t.Fatal("existing rebuilt timeline lost its label")
	}
}

func TestPlainTranslationCountUsesActualTimeline(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			doc := subtitle.Document{Cues: []subtitle.Cue{{ID: "a", StartMs: 0, EndMs: 1000, Text: "译文", TranslationSource: "Source", Translated: true}}}
			a.snapshot = &project.Snapshot{Document: doc, SourceDocument: doc}
			tt := settled(func(c *ui.Context) { a.statusBar(c, studioColors(c)) }, 900, 32)
			if !tt.HasText(locales.StatusTranslationCount(1)) || tt.HasText(locales.StatusOptimizedCount(1)) {
				t.Fatal("ordinary translation counted as optimized", tt.Texts())
			}
		})
	}
}
