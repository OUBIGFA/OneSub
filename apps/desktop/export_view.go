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
	s "github.com/egoist/mygo/style"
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
func (a *NativeApp) outputFields(keepRoom bool) []func() {
	o := a.settings.SubtitleOutput.Normalized()
	mode := o.Mode
	if mode == "source" && o.SourceTrack == "original" {
		mode = "original"
	}
	cells := []func(){func() {
		designField(locales.OutputContent(), func() ui.Element {
			return idSelect(&mode, a.outputModes()).Label(locales.OutputContent()).OnChange(viewAction(func() {
				o.Mode, o.SourceTrack = mode, ""
				if mode == "original" {
					o.Mode, o.SourceTrack = "source", "original"
				}
				a.settings.SubtitleOutput = o
				a.exportSkipMissing = false
				a.saveSettings()
			}))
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
	return append(cells, func() {
		designField(locales.OutputOrder(), func() ui.Element {
			return idSelect(&order, []option{{"translation-first", locales.OutputTranslationFirst()}, {"source-first", locales.OutputSourceFirst()}}).Label(locales.OutputOrder()).Disabled(!bilingual).OnChange(viewAction(func() {
				o.SourceFirst = order == "source-first"
				a.settings.SubtitleOutput = o
				a.saveSettings()
			}))
		})
	}, func() {
		designField(locales.OutputPrimary(), func() ui.Element {
			return idSelect(&o.Primary, []option{{"translation", locales.TabTranslation()}, {"source", locales.TabSource()}}).Label(locales.OutputPrimary()).Disabled(!bilingual).OnChange(viewAction(func() {
				a.settings.SubtitleOutput = o
				a.saveSettings()
			}))
		})
	})
}

func (a *NativeApp) outputTrackFields() {
	fields := a.outputFields(true)
	fields[0]()
	ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(em(20)), s.GapY(em(fieldGap))).Children(func() {
		fields[1]()
		fields[2]()
	})
}

// exportView separates content, format and line selection, with an anchored
// action row shared with video export. Disabled bilingual fields keep their room.
func (a *NativeApp) exportView() {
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
	fixedDialog(&a.exportOpen, locales.MenuExportSubtitles(), 620, 0, func() {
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
		dialogSection(locales.OutputTrackGroup(), nil, func() {
			a.outputTrackFields()
			inlineSwitch(&a.settings.SubtitleOutput.ShowSpeakers, locales.SpeakerShow()).OnChange(viewAction(func() { a.saveSettings(); a.previewPending = true }))
		})
		var formatAction func()
		if formatTip != "" {
			formatAction = func() { infoHint(formatTip) }
		}
		dialogSection(locales.ExportFileOptions(), formatAction, func() {
			// A segmented track and a select differ in height and shape, so
			// they stack instead of sharing a row that cannot align.
			ui.Column().Style(s.Gap(em(fieldGap))).Children(func() {
				designField(locales.ExportFormat(), func() ui.Element {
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
					seg := segmentedFill(&format, labels...).Label(locales.ExportFormat())
					seg.OnChange(viewAction(func() {
						a.exportFormat = formats[format]
					}))
					return seg
				})
				designField(locales.ExportLines(), func() ui.Element {
					return idSelect(&a.exportLines, []option{{"all", locales.ExportAllLines()}, {"upper", locales.ExportUpperLine()}, {"lower", locales.ExportLowerLine()}}).Label(locales.ExportLines())
				})
			})
		})
		stableDialogNote(note, warning, a.outputNoteVariants("")...)
		a.outputMissingActions(&a.exportSkipMissing, func() { a.exportOpen = false })
	}, func() {
		lobeButton(locales.ActionCancel()).OnClick(viewAction(func() { a.exportOpen = false }))
		stylePrimaryDisabled(lobePrimaryButton(locales.ExportConfirm()), outputErr != nil || a.snapshot == nil || a.busy).OnClick(viewAction(func() { a.exportOpen = false; a.exportSubtitle() }))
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
