package main

import (
	"fmt"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// Target-size export is merged into the unified video composition/export dialog
// without shifting the dialog shell or footer actions when toggled.
func TestSizeExportForm(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, dark := range []bool{false, true} {
				a := nativeForTest(t)
				tt := newViewTester(t, func() { applyStudioTheme(); a.composeView() }, 900, 640)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.SetDark(dark)
				firstFrameSettled(t, tt, "size-export", func() { a.composeOpen = true })
				action, found := tt.Find(locales.ComposeStart())
				if !found {
					t.Fatal("missing primary compose action")
				}
				if err := tt.Click(locales.SizeExportTitle()); err != nil || !a.settings.ComposeBySize {
					t.Fatal("failed to toggle merged size export switch", err)
				}
				if after, _ := tt.Find(locales.ComposeStart()); after != action {
					t.Fatal("toggling size export moved primary action", action, after)
				}
				labels := []string{locales.SizeExportLimit(), locales.SizeExportCodec(), locales.SizeExportResolution(), locales.SizeExportAudio(), locales.SizeExportSubtitles(), locales.SizeExportQuality(), locales.ComposeStart()}
				visibleRedesign(t, tt, labels...)
				insideRedesign(t, tt, locales.ActionCompose(), labels...)
				if err := tt.Click(locales.SizeExportAudio()); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click(locales.SizeExportAudioAAC()); err != nil {
					t.Fatal(err)
				}
				if a.settings.SizeExport.Audio != "aac" {
					t.Fatal("audio choice not applied")
				}
				if after, _ := tt.Find(locales.ComposeStart()); after != action {
					t.Fatal("action moved", action, after)
				}
				if _, err := a.sizeExportOptions(); err != nil {
					t.Fatal(err)
				}
				a.settings.SizeExport.Value = "bad"
				if _, err := a.sizeExportOptions(); err == nil {
					t.Fatal("invalid size accepted")
				}
				publishTestEdit(tt)
				tt.Frame()
				if !tt.HasText(locales.ErrSizeValue()) {
					t.Fatal("invalid size lacks an in-place explanation")
				}
				if after, _ := tt.Find(locales.ComposeStart()); after != action {
					t.Fatal("validation resized the form", action, after)
				}
				a.settings.SizeExport.Value = "20"
				publishTestEdit(tt)
				tt.Frame()
				captureRedesign(t, tt, fmt.Sprintf("size-export-%s-dark%t", language, dark))
			}
		})
	}
}

func TestSizeExportEntryAndTextScaling(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, width := range []int{900, 1440} {
				a := nativeForTest(t)
				a.snapshot = &project.Snapshot{Manifest: project.Manifest{MediaPath: "source.mp4"}}
				tt := settled(t, func() { applyStudioTheme(); a.topBar(studioColors()) }, width, 80)
				if tt.HasText(locales.SizeExportTitle()) {
					t.Fatal("standalone size export toolbar button should be removed")
				}
				visibleRedesign(t, tt, locales.ActionCompress(), locales.ActionCompose())
				if err := tt.Click(locales.ActionCompose()); err != nil || !a.composeOpen || a.composeScope != composeScopeWorkbench || a.compressOpen {
					t.Fatal("unified compose entry failed on subtitle-free video", err, a.composeOpen, a.composeScope)
				}
				a.composeOpen = false
				a.studioPage = 1
				publishTestEdit(tt)
				tt.Frame()
				if err := tt.Click(locales.StudioGenerate()); err != nil || !a.composeOpen || a.composeScope != composeScopeEdit {
					t.Fatal("edit export entry did not open unified compose dialog", err, a.composeOpen, a.composeScope)
				}
				a.composeOpen = false
				a.studioPage = 4
				publishTestEdit(tt)
				tt.Frame()
				if err := tt.Click(locales.StudioExportTargets()); err != nil || !a.composeOpen || a.composeScope != composeScopeDeliver {
					t.Fatal("deliver export entry did not open unified compose dialog", err, a.composeOpen, a.composeScope)
				}
			}
			for _, scale := range []float32{1.5, 2} {
				for _, scope := range []int{composeScopeWorkbench, composeScopeEdit, composeScopeDeliver} {
					a := nativeForTest(t)
					a.initProduction()
					a.composeScope = scope
					a.composeOpen = true
					a.settings.ComposeBySize = true
					tt := newViewTester(t, func() { applyStudioTheme(); a.composeView() }, float32(900*scale), float32(640*scale))
					tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: scale})
					tt.Frame()
					insideRedesign(t, tt, a.composeDialogTitle(), a.composePrimaryLabel(), locales.SizeExportLimit(), locales.SizeExportAudio())
				}
			}
		})
	}
}
