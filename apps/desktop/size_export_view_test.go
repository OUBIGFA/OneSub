package main

import (
	"fmt"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// The production form is rendered in memory; no native window is created.
func TestSizeExportForm(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, dark := range []bool{false, true} {
				a := nativeForTest(t)
				tt := ui.NewTester(func(c *ui.Context) { applyStudioTheme(c); a.sizeExportView(c) }, 900, 640)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.SetDark(dark)
				firstFrameSettled(t, tt, "size-export", func() { a.sizeExportOpen = true })
				labels := []string{locales.SizeExportLimit(), locales.SizeExportCodec(), locales.SizeExportAudio(), locales.SizeExportSubtitles(), locales.SizeExportQuality(), locales.SizeExportStart()}
				visibleRedesign(t, tt, labels...)
				insideRedesign(t, tt, locales.SizeExportTitle(), labels...)
				action, _ := tt.Find(locales.SizeExportStart())
				if err := tt.Click(locales.SizeExportAudio()); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click(locales.SizeExportAudioAAC()); err != nil {
					t.Fatal(err)
				}
				if a.settings.SizeExport.Audio != "aac" {
					t.Fatal("audio choice not applied")
				}
				if after, _ := tt.Find(locales.SizeExportStart()); after != action {
					t.Fatal("action moved", action, after)
				}
				if _, err := a.sizeExportOptions(); err != nil {
					t.Fatal(err)
				}
				a.settings.SizeExport.Value = "bad"
				if _, err := a.sizeExportOptions(); err == nil {
					t.Fatal("invalid size accepted")
				}
				tt.Frame()
				if !tt.HasText(locales.ErrSizeValue()) {
					t.Fatal("invalid size lacks an in-place explanation")
				}
				if after, _ := tt.Find(locales.SizeExportStart()); after != action {
					t.Fatal("validation resized the form", action, after)
				}
				a.settings.SizeExport.Value = "20"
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
				tt := settled(func(c *ui.Context) { applyStudioTheme(c); a.topBar(c, studioColors(c)) }, width, 80)
				visibleRedesign(t, tt, locales.SizeExportTitle(), locales.ActionCompress(), locales.ActionCompose())
				if err := tt.Click(locales.SizeExportTitle()); err != nil || !a.sizeExportOpen || a.compressOpen {
					t.Fatal("independent entry failed", err)
				}
			}
			for _, scale := range []float32{1.5, 2} {
				a := nativeForTest(t)
				a.sizeExportOpen = true
				tt := ui.NewTester(func(c *ui.Context) { applyStudioTheme(c); a.sizeExportView(c) }, int(900*scale), int(640*scale))
				tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: scale})
				tt.Frame()
				insideRedesign(t, tt, locales.SizeExportTitle(), locales.SizeExportStart(), locales.SizeExportLimit(), locales.SizeExportAudio())
			}
		})
	}
}
