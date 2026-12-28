package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestOutputArtifactsUseSelectedContentAndSmartSubLayers(t *testing.T) {
	a := withStyleCatalog(t)
	a.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	a.styleClient = styles.Client{Executable: os.Getenv("ONESUB_STYLE_WORKER"), Scratch: t.TempDir()}
	secondary := a.styleCatalog.DefaultStyle
	secondary.FontSize = 16
	secondary.Italic = true
	doc := subtitle.Document{Format: "srt", Cues: []subtitle.Cue{{ID: "c1", Text: "译文", TranslationSource: "Edited source", OriginalText: "raw source", Translated: true, StartMs: 1000, EndMs: 3000}}}
	// Each content mode is written and read back once; SRT and VTT alternate
	// because the libse round trip is format-specific, not mode-specific.
	for i, mode := range []string{"source", "translation", "bilingual"} {
		format := []string{"srt", "vtt"}[i%2]
		selected, err := subtitle.SelectOutput(doc, subtitle.OutputOptions{Mode: mode, SourceFirst: true})
		if err != nil {
			t.Fatal(err)
		}
		selected.TargetFormat = format
		raw, err := a.worker.Write(context.Background(), selected)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "output."+format)
		os.WriteFile(path, raw, 0600)
		read, err := a.worker.Read(context.Background(), path)
		if err != nil || read.Cues[0].Text != selected.Cues[0].Text {
			t.Fatal(read, err)
		}
		if strings.Contains(string(raw), "raw source") {
			t.Fatal("immutable original replaced current source")
		}
	}
	// Three style-worker builds cover both primaries, both orders and both
	// resulting layer orders; the fourth combination repeats one of them.
	for _, c := range []struct {
		primary     string
		sourceFirst bool
	}{{"source", true}, {"source", false}, {"translation", true}} {
		primary, sourceFirst := c.primary, c.sourceFirst
		opts := subtitle.OutputOptions{Mode: "bilingual", Primary: primary, SourceFirst: sourceFirst}
		styled, err := a.styledDocument(context.Background(), project.Snapshot{Document: doc}, a.currentStyle, secondary, opts, 16.0/9)
		if err != nil || len(styled.Report.MissingGlyphs) > 0 || len(styled.Fonts) == 0 {
			t.Fatal(styled.Report, err)
		}
		main, second := "译文", "Edited source"
		if primary == "source" {
			main, second = second, main
		}
		want := "{\\rDefault}" + main + "\\N{\\rSecondary}" + second
		if sourceFirst != (primary == "source") {
			want = "{\\rSecondary}" + second + "\\N{\\rDefault}" + main
		}
		if !strings.Contains(styled.ASS, want) || !strings.Contains(styled.ASS, ",16,") {
			t.Fatal(styled.ASS, want)
		}
	}
}

func TestTranslationExportDefaultsToSingleLanguage(t *testing.T) {
	a, _, candidate := translationApp(t)
	a.applyTranslation(candidate, "", nil)
	a.settings.SubtitleOutput.Mode = "bilingual"
	a.exportLines = "upper"
	a.requestExport()
	if !a.exportOpen || a.settings.SubtitleOutput.Mode != "translation" || a.settings.SubtitleOutput.SourceTrack != "" || a.exportLines != "all" {
		t.Fatal("export inherited bilingual or extracted-line preferences", a.settings.SubtitleOutput, a.exportLines)
	}
	// A source-only optimized segment can receive its first translation.
	// A raw source track no longer masquerades as an optimized result.
	manual := storeApp(t, subtitle.Cue{ID: "rebuilt", Text: "Rebuilt source", OriginalText: "Rebuilt source", SourceCueIDs: []string{"source"}, EndMs: 2000})
	manual.subtitleTab = 1
	manual.loadDraft()
	manual.draft = "First manually edited translation"
	manual.changed(time.Now())
	manual.requestExport()
	if manual.settings.SubtitleOutput.Mode != "translation" || !manual.snapshot.Document.Cues[0].Translated {
		t.Fatal("export chose source before committing the first translation")
	}
}

func TestExportLineChoicesKeepDialogSize(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := draftApp(t)
			a.exportFormat = "srt"
			a.requestExport()
			tt := settled(t, a.exportView, 900, 640)
			button, ok := tt.Find(locales.ExportConfirm())
			if !ok {
				t.Fatal("missing export action", tt.Texts())
			}
			for _, choice := range []struct{ label, id string }{{locales.ExportUpperLine(), "upper"}, {locales.ExportLowerLine(), "lower"}, {locales.ExportAllLines(), "all"}} {
				if err := tt.Click(locales.ExportLines()); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click(choice.label); err != nil {
					t.Fatal(err, tt.Texts())
				}
				action, ok := tt.Find(locales.ExportConfirm())
				if !ok || action != button || a.exportLines != choice.id || action.Y < 0 || action.Y+action.H > 640 {
					t.Fatal("line choice resized/clipped the dialog or selected wrong data", choice, action, button, a.exportLines)
				}
				name := exportFilename("lesson", "srt", a.settings.SubtitleOutput, choice.id)
				if choice.id != "all" && !strings.HasSuffix(name, "-"+choice.id+".srt") {
					t.Fatal("line export filename is ambiguous", name)
				}
			}
		})
	}
}

func TestExportTxtFormatKeepsDialogSizeAndFirstFrame(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		for _, sourceFormat := range []string{"srt", "ssa"} {
			for _, scale := range []float32{1, 1.5, 2} {
				t.Run(fmt.Sprintf("%s/%s/%g", language, sourceFormat, scale), func(t *testing.T) {
					inLocale(t, language, func() {
						a := storeApp(t, subtitle.Cue{ID: "c1", Text: "First", OriginalText: "First", EndMs: 2000})
						a.snapshot.Document.Format = sourceFormat
						tt := newViewTester(t, a.exportView, float32(800*scale), float32(640*scale))
						tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
						for _, dark := range []bool{false, true} {
							a.exportOpen = false
							tt.SetDark(dark)
							tt.Frame()
							firstFrameSettled(t, tt, fmt.Sprintf("txt-dark%t", dark), func() {
								a.exportOpen, a.exportFormat = true, "txt"
							})
							button, _ := tt.Find(locales.ExportConfirm())
							area, _ := tt.Find(locales.MenuExportSubtitles())
							formats := []string{"srt", "vtt", "ass"}
							if sourceFormat == "ssa" {
								formats = append(formats, "ssa")
							}
							formats = append(formats, "txt")
							for _, format := range formats {
								if err := tt.Click(strings.ToUpper(format)); err != nil {
									t.Fatal(err, tt.Texts())
								}
								action, _ := tt.Find(locales.ExportConfirm())
								dialog, _ := tt.Find(locales.MenuExportSubtitles())
								if a.exportFormat != format || action != button || dialog != area {
									t.Fatal("format choice changed dialog geometry or selected wrong data", format, action, button, dialog, area)
								}
								insideRedesign(t, tt, locales.MenuExportSubtitles(), "TXT", locales.ExportLines(), locales.ExportConfirm())
							}
							insideRedesign(t, tt, locales.MenuExportSubtitles(), locales.ExportTextNote())
							if scale == 1 {
								captureRedesign(t, tt, fmt.Sprintf("export-txt-%s-%s-dark%t", language, sourceFormat, dark))
							}
						}
					})
				})
			}
		}
	}
}

func TestTxtAssBilingualOutputUsesSelectedOrderAndLines(t *testing.T) {
	worker := subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	original := "[Script Info]\nScriptType: v4.00+\n[Events]\n" +
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Dialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,{\\i1}Source text{\\i0}\n"
	path := filepath.Join(t.TempDir(), "source.ass")
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := worker.Read(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	doc.Cues[0].TranslationSource = doc.Cues[0].Text
	doc.Cues[0].Text, doc.Cues[0].Translated = "{\\i1}译文{\\i0}", true
	doc.TargetFormat = "txt"
	for _, sourceFirst := range []bool{false, true} {
		upper, lower := "译文", "Source text"
		if sourceFirst {
			upper, lower = lower, upper
		}
		for _, line := range []string{"all", "upper", "lower"} {
			selected, err := subtitle.SelectOutput(doc, subtitle.OutputOptions{Mode: "bilingual", SourceFirst: sourceFirst})
			if err == nil {
				selected, err = worker.SelectLines(context.Background(), selected, line)
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := worker.Write(context.Background(), selected)
			want := upper + "\n" + lower + "\n"
			if line == "upper" {
				want = upper + "\n"
			} else if line == "lower" {
				want = lower + "\n"
			}
			if err != nil || string(data) != want {
				t.Fatal("TXT used wrong bilingual order/line or kept ASS syntax", sourceFirst, line, string(data), err)
			}
		}
	}
	before, err := os.ReadFile(path)
	if err != nil || string(before) != original || doc.Cues[0].Text != "{\\i1}译文{\\i0}" {
		t.Fatal("plain text export changed the source or working subtitle", err)
	}
	doc.TargetFormat = "ass"
	if _, err := subtitle.SelectOutput(doc, subtitle.OutputOptions{Mode: "bilingual"}); err == nil {
		t.Fatal("TXT weakened strict ASS bilingual protection")
	}
	doc.TargetFormat, doc.Cues[0].Translated = "txt", false
	if _, err := subtitle.SelectOutput(doc, subtitle.OutputOptions{Mode: "bilingual"}); err == nil {
		t.Fatal("TXT filled an incomplete translation with source text")
	}
}

func TestImportedBilingualLineSelectionRoundTripsAndUsesSmartSub(t *testing.T) {
	a := withStyleCatalog(t)
	a.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	a.styleClient = styles.Client{Executable: os.Getenv("ONESUB_STYLE_WORKER"), Scratch: t.TempDir()}
	doc := subtitle.Document{Format: "srt", Cues: []subtitle.Cue{{ID: "1", Text: "Upper text\n下行字幕", OriginalText: "Upper text\n下行字幕", StartMs: 1250, EndMs: 3000}}}
	for _, line := range []string{"upper", "lower"} {
		selected, err := a.worker.SelectLines(context.Background(), doc, line)
		if err != nil {
			t.Fatal(err)
		}
		want := "Upper text"
		if line == "lower" {
			want = "下行字幕"
		}
		if len(selected.Cues) != 1 || selected.Cues[0].Text != want || selected.Cues[0].StartMs != 1250 || selected.Cues[0].EndMs != 3000 || doc.Cues[0].Text != "Upper text\n下行字幕" {
			t.Fatal("line selection changed time or source", selected)
		}
		styled, err := a.styledDocument(context.Background(), project.Snapshot{Document: selected}, a.currentStyle, a.secondaryStyle, subtitle.OutputOptions{Mode: "source"}, 16.0/9)
		if err != nil || !strings.Contains(styled.ASS, want) || strings.Contains(styled.ASS, "Upper text\\N") || strings.Contains(styled.ASS, "Secondary}") {
			t.Fatal("single-language ASS used wrong content or a second layer", styled.ASS, err)
		}
	}
}

func TestExportSeparatesOriginalRebuiltAndTranslation(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Position: 0, Text: "Hello", OriginalText: "Hello", StartMs: 0, EndMs: 1000}, subtitle.Cue{ID: "b", Position: 1, Text: "world", OriginalText: "world", StartMs: 1000, EndMs: 2000})
	a.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	rebuilt, _, err := subtitle.Resegment(a.snapshot.Document, []subtitle.SourceRange{{FirstAtom: "a", LastAtom: "b", Reason: "complete thought"}})
	if err != nil {
		t.Fatal(err)
	}
	rebuilt.Cues[0].TranslationSource = rebuilt.Cues[0].Text
	rebuilt.Cues[0].Text, rebuilt.Cues[0].Translated = "你好世界", true
	if _, err = a.store.ApplyTranslationDocument("rebuild", 0, rebuilt); err != nil {
		t.Fatal(err)
	}
	state, err := a.store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a.setSnapshot(state)
	for _, test := range []struct {
		options             subtitle.OutputOptions
		count               int
		text, plain, suffix string
	}{
		{subtitle.OutputOptions{Mode: "source", SourceTrack: "original"}, 2, "Hello", "Hello\nworld\n", "original"},
		{subtitle.OutputOptions{Mode: "source"}, 1, "Hello world", "Hello world\n", "rebuilt-source"},
		{subtitle.OutputOptions{Mode: "translation"}, 1, "你好世界", "你好世界\n", "translated"},
		{subtitle.OutputOptions{Mode: "bilingual"}, 1, "你好世界\nHello world", "你好世界\nHello world\n", "bilingual"},
	} {
		for _, format := range []string{"srt", "vtt", "txt"} {
			selected, err := subtitle.SelectOutput(state.OutputDocument(test.options), test.options)
			if err != nil {
				t.Fatal(err)
			}
			selected.TargetFormat = format
			data, err := a.worker.Write(context.Background(), selected)
			if err != nil {
				t.Fatal(err)
			}
			name := exportFilename("lesson", format, test.options, "all")
			if name != "lesson-"+test.suffix+"."+format {
				t.Fatal("ambiguous export filename", name)
			}
			path := filepath.Join(t.TempDir(), name)
			if err = subtitle.Replace(path, data); err != nil {
				t.Fatal(err)
			}
			if format == "txt" {
				written, err := os.ReadFile(path)
				if err != nil || string(written) != test.plain {
					t.Fatal("wrong TXT export content", test.options, string(written), err)
				}
				files, err := os.ReadDir(filepath.Dir(path))
				if err != nil || len(files) != 1 {
					t.Fatal("TXT export left unrelated files", files, err)
				}
				continue
			}
			read, err := a.worker.Read(context.Background(), path)
			if err != nil || len(read.Cues) != test.count || read.Cues[0].Text != test.text {
				t.Fatal("wrong export content", test.options, err, read)
			}
		}
	}
	a.exportOpen = true
	a.settings.SubtitleOutput = subtitle.OutputOptions{Mode: "source"}
	tt := settled(t, a.exportView, 800, 700)
	if err = tt.Click(locales.OutputRebuiltSource()); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{locales.TabOriginal(), locales.OutputRebuiltSource(), locales.OutputTranslation(locales.OutputOptimized()), locales.OutputBilingual()} {
		if !tt.HasText(label) {
			t.Fatal("export choice missing", label, tt.Texts())
		}
	}
	if err = tt.Click(locales.TabOriginal()); err != nil {
		t.Fatal(err)
	}
	if a.settings.SubtitleOutput.SourceTrack != "original" || a.settings.SubtitleOutput.Mode != "source" {
		t.Fatal("export selected a label but not its data")
	}
}
