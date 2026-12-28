package main

import (
	"math"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func toolbarGroupDivider() ui.Element {
	return ui.Box().Style(s.Width(1), s.Height(em(16)), s.Background(studioColors().hairline), s.NoShrink(true))
}

// File actions have a stable first row; the second groups text editing,
// dropdown menus, batch selection, smart split/review, and right-aligned diagnostics.
// Narrow panes keep the same order through native compact controls.
func (a *NativeApp) subtitleToolbar(width float32, hasCues bool) {
	compact := width < em(680)
	// Leave one physical DIP for fractional native text and gap rounding.
	layout := a.subtitleToolbarDensity(width-em(32)-1, compact)
	row1Gap := em(8)
	if width < em(520) {
		row1Gap = em(4)
	}
	proofIconOnly := width < em(420)
	// Tight panes spend the gap between rows too, preserving list space when
	// large text makes the always-labelled smart split entry occupy a new row.
	ui.Column().Style(s.NoShrink(true)).Label(locales.A11ySubtitleActions()).Children(func() {
		ui.Row().Style(s.Padding(em(8), em(12), em(3), em(12)), s.Gap(row1Gap), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Toolbar(func() {
				a.proofreadingButton(compact, proofIconOnly)
				if compact {
					toolIcon(locales.ListImport(), "folder-open").Disabled(a.workbenchBusy()).OnClick(viewAction(a.pickSubtitle))
				} else {
					iconButton(locales.ListImport(), "folder-open").Disabled(a.workbenchBusy()).OnClick(viewAction(a.pickSubtitle))
				}
			}).Style(s.Padding(0), s.Gap(row1Gap), s.NoShrink(true))
			a.subtitleSearch(compact)
			a.subtitleSaveActions(compact, hasCues)
		})
		ui.Row().Style(s.Padding(em(3), em(12), em(8), em(12)), s.Gap(layout.spacing()), s.Wrap(true), s.Align(s.Center)).Children(func() {
			selectionMode := a.subtitleSelectionMode()
			// Group 1: Text search and formatting tools.
			ui.Toolbar(func() {
				subtitleTool(locales.FindReplace(), "text-search", layout).Disabled(!hasCues || a.workbenchBusy() || a.showsTranslationProgress() || selectionMode).Tooltip(tooltipWithShortcut(locales.FindReplace(), "Ctrl+H")).OnClick(viewAction(a.openFindReplace))
				if !compact {
					a.listPunctuationTools(layout)
				}
				a.subtitleSpacingButton(layout)
			}).Style(s.Padding(0), s.Gap(layout.spacing()), s.NoShrink(true))
			if !layout.wrapped {
				toolbarGroupDivider()
			}
			// Group 2: Dropdown menus grouped together.
			ui.Toolbar(func() {
				a.chineseConversionMenu(layout)
				// Narrow panes keep punctuation tools in the actions menu.
				if !compact {
					a.punctuationWidthMenu(layout)
				}
				a.shortSubtitleMenu(layout)
			}).Style(s.Padding(0), s.Gap(layout.spacing()), s.NoShrink(true))
			if !layout.wrapped {
				toolbarGroupDivider()
			}
			// Group 3: Batch selection and actions.
			ui.Toolbar(func() {
				a.subtitleSelectionActions(layout)
			}).Style(s.Padding(0), s.Gap(layout.spacing()), s.NoShrink(true))
			if !layout.wrapped {
				toolbarGroupDivider()
			}
			// Group 4: Smart split and review.
			ui.Toolbar(func() {
				a.readingToolbar(layout)
				a.retranslationActions(layout)
				if a.translationCandidate != nil {
					subtitleTool(locales.TranslationResults(), "file-warning", layout).Disabled(selectionMode).OnClick(viewAction(func() { a.translationReview = true }))
				}
			}).Style(s.Padding(0), s.Gap(layout.spacing()), s.NoShrink(true))
			// Group 5: Right-aligned diagnostics and length guide.
			ui.Row().Style(s.Gap(layout.spacing()), s.Align(s.Center), s.Justify(s.End), s.Grow(1), s.NoShrink(true)).Children(func() {
				a.subtitleProblemToggle()
				guide := toolIcon(locales.SubtitleLengthGuideToggle(), "ruler").Style(s.NoShrink(true)).OnClick(viewAction(func() { a.subtitleGuide.visible = !a.subtitleGuide.visible }))
				if a.subtitleGuide.visible {
					// Keep the active fill legible while the pointer is still over the toggle.
					active := s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
					guide.Style(active, s.Hover(active))
				}
			})
		})
	})
}

// Fit this frame's visible controls, not the full set hidden by narrow-pane
// menus. Once whitespace is exhausted, review/cleanup labels yield one at a
// time; Find and replace retains icon + text for longest.
func (a *NativeApp) subtitleToolbarDensity(width float32, narrow bool) subtitleToolbarLayout {

	labels := []string{locales.SubtitleSelectShort(), locales.ChineseConvert(), locales.TextAutoSpace()}
	if count := len(a.checkedSubtitleIDs()); count > 0 {
		labels = append(labels, locales.SubtitleDeleteSelected(count))
	}
	if a.retranslation != nil {
		labels = append(labels, locales.RetranslateReopen())
	}
	var issueWidth float32
	navigation := float32(0)
	if !narrow {
		labels = append(labels, locales.TextStripTrailing(), locales.TextReplacePeriods(), locales.PunctuationWidth())
	}
	if a.translationCandidate != nil {
		labels = append(labels, locales.TranslationResults())
	}
	if a.readingExpanded {
		issues := a.readingIssues()
		labels = append(labels, locales.ReadingSplitCount(issues[0].count), locales.ReadingIssueType())
		for _, issue := range issues {
			w, _ := textExtent(0, ui.Span{Text: issue.label, Style: s.FontWeight(500)})
			issueWidth = max(issueWidth, float32(math.Ceil(float64(w))))
		}
		navigation = 3 // the two cue arrows and the collapse control
	} else {
		labels = append(labels, locales.ReadingTools())
	}
	if count := len(a.checkedSubtitleIDs()); count > 0 {
		labels = append(labels, locales.RetranslateClear(), locales.RetranslateCheckAll(), locales.RetranslateSelected(len(a.checkedRetranslationIDs())))
	} else {
		labels = append(labels, locales.RetranslateCheckAll(), locales.RetranslateSelect())
	}
	labels = append(labels, locales.FindReplace())
	widths := make([]float32, len(labels))
	// Include both fixed right-side icons, vertical group dividers, and gaps.
	dividers := float32(3)
	gaps := float32(len(labels)) + navigation + 1 + dividers
	minimum := em(64 + navigation*32 + gaps*4 + dividers*6)
	for i, label := range labels {
		w, _ := textExtent(0, ui.Span{Text: label, Style: s.FontWeight(500)})
		if label == locales.ReadingIssueType() {
			w = issueWidth
		}
		extra := float32(iconSize + 16)
		if label == locales.ChineseConvert() || label == locales.PunctuationWidth() || label == locales.SubtitleSelectShort() {
			extra = float32(iconSize + 34)
		}
		widths[i] = float32(math.Ceil(float64(w))) + em(extra)
		minimum += widths[i]
	}
	comfortable := minimum + em(float32(len(labels))*24+gaps*4)
	layout := subtitleToolbarLayout{tightness: min(1, max(0, (comfortable-width)/(comfortable-minimum)))}
	if width < minimum {
		layout.icons = make(map[string]bool)
		for i, label := range labels {
			if minimum <= width {
				break
			}
			if label == locales.ReadingTools() {
				continue // The folded entry always keeps its name and icon.
			}
			compactWidth := em(32)
			if label == locales.ChineseConvert() || label == locales.PunctuationWidth() || label == locales.SubtitleSelectShort() {
				compactWidth = em(40)
			}
			layout.icons[label] = true
			minimum -= widths[i] - compactWidth
		}
	}
	// At the smallest supported pane, compact the second-row editing actions
	// to preserve the list viewport.
	if width < em(400) {
		if layout.icons == nil {
			layout.icons = make(map[string]bool)
		}
		for _, label := range []string{locales.ChineseConvert(), locales.PunctuationWidth(), locales.TextAutoSpace(), locales.SubtitleSelectShort(), locales.FindReplace(), locales.TranslationResults(), locales.RetranslateSelect(), locales.RetranslateCheckAll(), locales.RetranslateClear()} {
			layout.icons[label] = true
		}
		if count := len(a.checkedRetranslationIDs()); count > 0 {
			layout.icons[locales.RetranslateSelected(count)] = true
		}
		if count := len(a.checkedSubtitleIDs()); count > 0 {
			layout.icons[locales.SubtitleDeleteSelected(count)] = true
		}
	}
	layout.wrapped = minimum > width
	return layout
}

// Horizontal density changes only whitespace. Text, icons and hit-target
// height keep their normal size, and every presentation retains its tooltip.
type subtitleToolbarLayout struct {
	compact   bool
	wrapped   bool
	tightness float32
	icons     map[string]bool
}

func (l subtitleToolbarLayout) iconOnly(label string) bool { return l.compact || l.icons[label] }

func (l subtitleToolbarLayout) spacing() float32 { return em(8 - 4*l.tightness) }

func (l subtitleToolbarLayout) button(label string, button ui.Element) ui.Element {
	if !l.iconOnly(label) {
		button.Style(s.PaddingX(em(14 - 10*l.tightness))).Style(s.Gap(em(6 - 2*l.tightness)))
	}
	return button.Style(s.Shrink(0))
}

func subtitleTool(label, name string, layout subtitleToolbarLayout) ui.Element {
	if layout.iconOnly(label) {
		return toolIcon(label, name)
	}
	btn := layout.button(label, quietIconButton(label, name)).Tooltip(label)
	{
		btn.Style(s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
	}
	return btn
}

func (a *NativeApp) subtitleSearch(compact bool) {
	c := ui.Current()
	cues := a.activeDocument().Cues
	if a.showsTranslationProgress() {
		cues = a.translationLive.units
	}
	hint := subtitleSearchLabel(cues)
	label := hint
	if compact {
		label = locales.ListSearch()
	}
	width, _ := textExtent(0, ui.Span{Text: label})
	minimum := max(em(140), width+em(64))
	if compact {
		minimum = max(em(84), width+em(48))
	}
	search := lobeSearchField(&a.query, func() {
		a.pendingClick = nil
		a.list.StopScroll()
		a.activeCue = -1
		a.noteBrowse(c.Now())
		if a.translationLive != nil {
			a.translationLive.list.StopScroll()
			a.translationLive.shown = -1
		}
	}, func(frame ui.Element) {
		frame.Style(s.MinWidth(minimum)).Style(s.Grow(1)).Disabled(len(cues) == 0)
	}).Placeholder(label).Label(locales.ListSearch()).Tooltip(tooltipWithShortcut(hint, "Ctrl+F"))
	if a.focusSearch && len(cues) > 0 {
		search.Focus()
		a.focusSearch = false
	}
}

func (a *NativeApp) subtitleSaveActions(compact, hasCues bool) {
	c := ui.Current()
	ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.NoShrink(true)).Label(locales.A11ySubtitleFileActions()).Children(func() {
		unsaved := a.trackUnsaved(a.subtitleTab) || a.subtitleTab == 1 && a.trackUnsaved(2)
		label := locales.ListSave()
		if unsaved {
			label = locales.ListUnsaved()
		}
		// Reserve both labels: the status can change without moving controls.
		savedWidth, _ := textExtent(0, ui.Span{Text: locales.ListSave()})
		dirtyWidth, _ := textExtent(0, ui.Span{Text: locales.ListUnsaved()})
		saveWidth := max(savedWidth, dirtyWidth) + em(iconSize) + c.Theme().Space(8.5) + 2
		save := iconButton(label, "save").Style(s.Width(saveWidth), s.NoShrink(true)).Label(locales.ListSave()).Description(locales.ListSave()).Tooltip(locales.ListSave() + " · Ctrl+S").Disabled(a.workbenchBusy() || a.showsTranslationProgress() || a.snapshot == nil || !unsaved).OnClick(viewAction(func() { a.saveTrack(a.subtitleTab, false) }))
		if unsaved {
			save.Style(s.TextColor(s.Palette.Danger))
		}
		var saveAs ui.Element
		if compact {
			saveAs = toolIcon(locales.ListSaveAs(), "file-down")
		} else {
			saveAs = iconButton(locales.ListSaveAs(), "file-down")
		}
		saveAs.Tooltip(tooltipWithShortcut(locales.ListSaveAs(), "Ctrl+Shift+S")).Disabled(a.workbenchBusy() || a.showsTranslationProgress() || !hasCues || !(a.trackHasContent(a.subtitleTab) || a.proofreading && a.trackHasContent(2))).OnClick(viewAction(func() { a.saveTrack(a.subtitleTab, true) }))
	})
}
