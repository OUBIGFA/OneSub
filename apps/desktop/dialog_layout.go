package main

import (
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// All variants share a grid cell in the current layout pass. Invisible pages
// contribute their full intrinsic size but cannot draw, focus or take input.
// This keeps a dialog stable even when its shorter mode is opened first.
func stableVariants(selected int, pages ...func()) ui.Element {
	return ui.Box().Style(s.Columns(s.Repeat(1, s.Fr(1)))).Children(func() {
		for i, build := range pages {
			page := ui.Column().Key(i).Style(s.ColumnStart(1), s.RowStart(1), s.MinWidth(0))
			if i != selected {
				page.Style(s.Invisible(true))
			}
			page.Children(build)
		}
	})
}

// Notes are laid out with every message their options can select. An empty
// note retains the same room; errors remain real text, never clipped to a box.
func stableDialogNote(current string, warning bool, variants ...string) ui.Element {
	if !slices.Contains(variants, current) {
		variants = append(variants, current)
	}
	pages := make([]func(), len(variants))
	for i, text := range variants {
		pages[i] = func() {
			if strings.TrimSpace(text) == "" {
				ui.Column()
				return
			}
			activeWarning := text == current && warning
			iconName, iconColor := "info", s.Palette.TextMuted
			if activeWarning {
				iconName, iconColor = "triangle-alert", s.Palette.Warning
			}
			ui.Row().Style(s.Gap(em(8)), s.Align(s.Start)).Children(func() {
				icon(iconName).Style(s.TextColor(iconColor), s.NoShrink(true))
				ui.Column().Style(s.Gap(em(4)), s.Grow(1), s.MinWidth(0)).Children(func() {
					for _, line := range strings.Split(text, "\n") {
						note := muted(line).Style(s.FontSize(em(captionSize)), s.LineHeight(1.45))
						if activeWarning {
							note.Style(s.TextColor(s.Palette.Warning))
						}
					}
				})
			})
		}
	}
	return stableVariants(slices.Index(variants, current), pages...)
}

// These are the validation messages SelectOutput can show when the user
// switches tracks or file formats. Reserve the complete messages up front;
// formatting the maximum missing-cue count also covers its smaller counts.
func (a *NativeApp) outputNoteVariants(notes ...string) []string {
	count := 0
	if a.snapshot != nil {
		count = len(a.snapshot.Document.Cues)
	}
	return append(notes, locales.ErrOutputMode(), locales.ErrOutputPrimary(), locales.ErrOutputAssBilingual(), locales.ErrOutputMissing(count), locales.TranslationSkipped(count)+"\n"+locales.TranslationSkipNote())
}
