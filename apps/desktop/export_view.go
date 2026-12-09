package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Provenance comes from persisted cue metadata, never the next task's switch.
// SourceCueIDs survives source edits and retranslating an already optimized
// timeline even when that pass replaces SourceRange with an unchanged range.
func optimizedTimeline(doc subtitle.Document) bool {
	for _, cue := range doc.Cues {
		if len(cue.SourceCueIDs) > 0 || cue.SourceRange != nil && cue.SourceRange.Reason != "" {
			return true
		}
	}
	return false
}

func translationOutputLabel(doc subtitle.Document) string {
	if optimizedTimeline(doc) {
		return locales.OutputTranslation(locales.OutputOptimized())
	}
	return locales.OutputTranslation(locales.OutputOriginal())
}

func (a *NativeApp) outputModes() []option {
	doc := subtitle.Document{}
	if a.snapshot != nil {
		doc = a.snapshot.Document
	}
	sourceLabel := locales.OutputWorkingSource()
	if optimizedTimeline(doc) {
		sourceLabel = locales.OutputRebuiltSource()
	}
	return []option{
		{"original", locales.TabOriginal()},
		{"source", sourceLabel},
		{"translation", translationOutputLabel(doc)},
		{"bilingual", locales.OutputBilingual()},
	}
}

// In dialogs, content spans the two-column grid; language order and priority
// occupy the second row. In the inspector each field keeps its natural width.
func (a *NativeApp) outputFields(c *ui.Context, keepRoom bool) []func() {
	o := a.settings.SubtitleOutput.Normalized()
	mode := o.Mode
	if mode == "source" && o.SourceTrack == "original" {
		mode = "original"
	}
	cells := []func(){func() {
		designField(c, locales.OutputContent(), func() ui.Element {
			return idSelect(c, &mode, a.outputModes()).Label(locales.OutputContent()).OnChange(func() {
				o.Mode, o.SourceTrack = mode, ""
				if mode == "original" {
					o.Mode, o.SourceTrack = "source", "original"
				}
				a.settings.SubtitleOutput = o
				a.exportSkipMissing = false
				a.saveSettings()
			})
		})
	}}
	bilingual := o.Mode == "bilingual"
	if !bilingual && !keepRoom {
		return cells
	}
	order := "translation-first"
	if o.SourceFirst {
		order = "source-first"
	}
	// Bilingual options remain in the dialog when disabled; the style
	// inspector omits them for single-language output.
	fit := func(e ui.Element) ui.Element {
		if !keepRoom {
			e.AlignSelf(ui.Start)
		}
		return e
	}
	return append(cells, func() {
		designField(c, locales.OutputOrder(), func() ui.Element {
			return fit(idSelect(c, &order, []option{{"translation-first", locales.OutputTranslationFirst()}, {"source-first", locales.OutputSourceFirst()}}).Label(locales.OutputOrder()).Disabled(!bilingual).OnChange(func() {
				o.SourceFirst = order == "source-first"
				a.settings.SubtitleOutput = o
				a.saveSettings()
			}))
		})
	}, func() {
		designField(c, locales.OutputPrimary(), func() ui.Element {
			return fit(idSelect(c, &o.Primary, []option{{"translation", locales.TabTranslation()}, {"source", locales.TabSource()}}).Label(locales.OutputPrimary()).Disabled(!bilingual).OnChange(func() {
				a.settings.SubtitleOutput = o
				a.saveSettings()
			}))
		})
	})
}

func (a *NativeApp) outputTrackFields(c *ui.Context) {
	fields := a.outputFields(c, true)
	fields[0]()
	ui.Grid(c).Columns(2).GapX(em(c, 20)).GapY(em(c, fieldGap)).Children(func() {
		fields[1]()
		fields[2]()
	})
}

// exportView separates content, format and line selection, with an anchored
// action row shared with video export. Disabled bilingual fields keep their room.
func (a *NativeApp) exportView(c *ui.Context) {
	if a.exportLines == "" {
		a.exportLines = "all"
	}
	var outputErr error
	if a.exportOpen && a.snapshot != nil {
		options := a.settings.SubtitleOutput
		options.SkipMissing = a.exportSkipMissing
		document := a.snapshot.OutputDocument(options)
		document.TargetFormat = a.exportFormat
		_, outputErr = subtitle.SelectOutput(document, options)
	}
	fixedDialog(c, &a.exportOpen, locales.MenuExportSubtitles(), 620, 0, func() {
		formatTip := ""
		if a.exportFormat == "txt" {
			formatTip = locales.ExportTextNote()
		} else if a.exportFormat == "srt" || a.exportFormat == "vtt" {
			formatTip = locales.ExportPlainNote()
		}
		note, warning := "", false
		switch {
		case outputErr != nil:
			note, warning = outputErr.Error(), true
		case a.exportSkipMissing && a.snapshot != nil && a.settings.SubtitleOutput.Normalized().Mode != "source":
			note, warning = locales.TranslationSkipped(subtitle.MissingTranslations(a.snapshot.Document))+"\n"+locales.TranslationSkipNote(), true
		}
		dialogSection(c, locales.OutputTrackGroup(), nil, func() {
			a.outputTrackFields(c)
			lobeCheckbox(c, &a.settings.SubtitleOutput.ShowSpeakers, locales.SpeakerShow()).OnChange(func() { a.saveSettings(); a.previewPending = true })
		})
		separator(c)
		var formatAction func()
		if formatTip != "" {
			formatAction = func() { infoHint(c, formatTip) }
		}
		dialogSection(c, locales.ExportFileOptions(), formatAction, func() {
			ui.Grid(c).ColumnTracks(ui.Fr(3), ui.Fr(2)).GapX(em(c, 20)).Children(func() {
				designField(c, locales.ExportFormat(), func() ui.Element {
					formats := []string{"srt", "vtt", "ass"}
					if a.snapshot != nil && a.snapshot.Document.Format == "ssa" {
						formats = append(formats, "ssa")
					}
					formats = append(formats, "txt")
					format, labels := 0, []string{}
					for i, f := range formats {
						labels = append(labels, strings.ToUpper(f))
						if f == a.exportFormat {
							format = i
						}
					}
					seg := segmentedFill(c, &format, labels...).Label(locales.ExportFormat())
					if seg.Changed() {
						a.exportFormat = formats[format]
					}
					return seg
				})
				designField(c, locales.ExportLines(), func() ui.Element {
					return idSelect(c, &a.exportLines, []option{{"all", locales.ExportAllLines()}, {"upper", locales.ExportUpperLine()}, {"lower", locales.ExportLowerLine()}}).Label(locales.ExportLines())
				})
			})
		})
		stableDialogNote(c, note, warning, a.outputNoteVariants("")...)
		a.outputMissingActions(c, &a.exportSkipMissing, func() { a.exportOpen = false })
	}, func() {
		lobeButton(c, locales.ActionCancel()).OnClick(func() { a.exportOpen = false })
		lobePrimaryButton(c, locales.ExportConfirm()).Disabled(outputErr != nil || a.snapshot == nil || a.busy).OnClick(func() { a.exportOpen = false; a.exportSubtitle() })
	})
}

func exportFilename(name, format string, options subtitle.OutputOptions, line string) string {
	suffix := map[string]string{"source": "rebuilt-source", "translation": "translated", "bilingual": "bilingual"}[options.Normalized().Mode]
	if options.Normalized().Mode == "source" && options.SourceTrack == "original" {
		suffix = "original"
	}
	if line == "upper" || line == "lower" {
		suffix += "-" + line
	}
	return name + "-" + suffix + "." + format
}

func (a *NativeApp) exportSubtitle() {
	if a.snapshot == nil {
		return
	}
	if !a.commitEdit(true) {
		return
	}
	state, format, line := *a.snapshot, a.exportFormat, a.exportLines
	options, style, secondary, aspect := a.settings.SubtitleOutput, a.currentStyle, a.secondaryStyle, a.frameAspect
	options.SkipMissing = a.exportSkipMissing
	a.run(locales.MenuExportSubtitles(), func(ctx context.Context) (func(), error) {
		document := state.OutputDocument(options)
		document.TargetFormat = format
		document, err := subtitle.SelectOutput(document, options)
		if err != nil {
			return nil, err
		}
		document, err = a.worker.SelectLines(ctx, document, line)
		if err != nil {
			return nil, err
		}
		path, err := a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: locales.MenuExportSubtitles(), DefaultPath: exportFilename(state.Manifest.Name, format, options, line), Filters: []mygo.FileFilter{{Name: strings.ToUpper(format), Extensions: []string{format}}}})
		if err != nil || path == "" {
			return nil, err
		}
		if !strings.EqualFold(filepath.Ext(path), "."+format) {
			path += "." + format
		}
		var data []byte
		if format == "ass" && document.Format != "ass" && document.Format != "ssa" {
			// A line projection is already single-language text. Render that
			// exact result rather than rebuilding a second bilingual layer.
			renderState, renderOptions := state, options
			if line == "upper" || line == "lower" {
				renderState = project.Snapshot{Document: document}
				renderOptions = subtitle.OutputOptions{Mode: "source"}
			}
			styled, buildErr := a.styledDocument(ctx, renderState, style, secondary, renderOptions, aspect)
			if buildErr != nil {
				return nil, buildErr
			}
			if len(styled.Report.MissingGlyphs) > 0 {
				return nil, errors.New(locales.ErrMissingGlyphs(strings.Join(styled.Report.MissingGlyphs, " ")))
			}
			data = []byte(styled.ASS)
		} else {
			document.TargetFormat = format
			data, err = a.worker.Write(ctx, document)
			if err != nil {
				return nil, err
			}
		}
		// The native dialog confirmed any overwrite of an existing file.
		if err = subtitle.Replace(path, data); err != nil {
			return nil, err
		}
		return func() { a.lastOutput = path; a.status = locales.StatusExported(filepath.Base(path)) }, nil
	})
}
