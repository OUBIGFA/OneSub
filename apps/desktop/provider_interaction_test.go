package main

import (
	"fmt"
	"math"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestProviderStatusWidthsAndScrollbarGutter(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.addProvider()
			a.useProviderModel("a-current")
			a.keepProviderModel("b-kept")
			p := a.settings.Provider()
			p.Catalog = []translator.ModelInfo{{ID: "c-unused"}}
			for i := 0; i < 80; i++ {
				p.Catalog = append(p.Catalog, translator.ModelInfo{ID: fmt.Sprintf("z-model-%03d", i)})
			}
			tt := settled(t, func() { a.providerModelsView() }, 650, 300)
			used, ok := tt.Find(locales.TranslationUseModelNamed("b-kept"))
			unused, found := tt.Find(locales.TranslationUseModelNamed("c-unused"))
			current, currentFound := tt.Find(locales.TranslationUseModelNamed("a-current"))
			if !ok || !found || !currentFound || math.Abs(float64(current.W-used.W)) > 1 || math.Abs(float64(used.W-unused.W)) > 1 || used.X+used.W > 630 || unused.X+unused.W > 630 {
				t.Fatal("status sizes differ or overlap the scrollbar gutter", language, used, unused)
			}
		})
	}
}

// Recognition and AI translation show one shared set of text options; a
// change on either tab applies to both.
func TestPunctuationControlsAreSharedByRecognitionAndTranslation(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			cleanup := []string{locales.WorkflowStripPunctuation(), locales.WorkflowKeepPunctuation(), locales.WorkflowReplacePeriods(), locales.WorkflowUnifyWidth(), locales.TextAutoSpace()}
			a := nativeForTest(t)
			tt := settled(t, a.workflowPanel, 600, 3000)
			for _, label := range append([]string{locales.WorkflowTextCleanup()}, cleanup...) {
				if _, ok := tt.Find(label); !ok {
					t.Fatal("recognition lacks the shared text option", label)
				}
			}
			if !a.settings.UnifyPunctuationWidth || a.settings.PunctuationWidth != subtitle.WidthFull {
				t.Fatal("punctuation width is not full width by default")
			}
			frozen := a.translationConfig()
			if !a.settings.AutoSpacing || !frozen.AutoSpacing || frozen.Punctuation.Width != subtitle.WidthFull {
				t.Fatal("new translation tasks do not use the shared options")
			}
			if err := tt.Click(locales.TextAutoSpace()); err != nil {
				t.Fatal(err)
			}
			updated := a.translationConfig()
			if a.settings.AutoSpacing || updated.AutoSpacing || !frozen.AutoSpacing {
				t.Fatal("the recognition tab switch did not change translation spacing")
			}
			if text, err := a.settings.CleanupText("你好, 世界."); err != nil || text != "你好，世界" {
				t.Fatal("recognized text does not follow the shared options", text, err)
			}
			a.workflowTab = 1
			publishTestEdit(tt)
			tt.Frame()
			for _, label := range append([]string{locales.WorkflowTranslationAdvanced(), locales.TranslationBatchSize()}, cleanup...) {
				if _, ok := tt.Find(label); !ok {
					t.Fatal("translation cleanup control missing", label)
				}
			}
			for _, width := range []int{320, 500, 900} {
				for _, scale := range []float32{1, 1.5, 2} {
					tt := settled(t, func() {
						applyStudioTheme()
						a.workflowPanel()
					}, int(float32(width)*scale), int(850*scale))
					tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
					tt.Scroll(ui.Point{X: float32(width) * scale / 2, Y: 500 * scale}, 0, 3000)
					visibleRedesign(t, tt, cleanup...)
					if scale == 1 {
						captureRedesign(t, tt, fmt.Sprintf("translation-advanced-%s-%d", language, width))
						tt.SetDark(true)
						captureRedesign(t, tt, fmt.Sprintf("translation-advanced-%s-%d-dark", language, width))
					}
				}
			}
		})
	}
}
