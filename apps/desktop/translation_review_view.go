package main

import (
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	reviewAllFindings = iota
	reviewErrorFindings
	reviewWarningFindings
)

type translationFinding struct {
	index   int // stable position in the frozen report, not a subtitle number
	warning bool
	message string
}

// Findings are batch messages without structured cue IDs. Keep both warning
// sources verbatim and errors first; never infer a subtitle link from text.
func (candidate *translationCandidate) reviewFindings(filter int, query string) []translationFinding {
	query = strings.ToLower(strings.TrimSpace(query))
	var findings []translationFinding
	index := 0
	for group, messages := range [][]string{candidate.Checks.Errors, candidate.Result.Report.Warnings, candidate.Checks.Warnings} {
		for _, message := range messages {
			warning := group != 0
			if (filter == reviewAllFindings || filter == reviewErrorFindings && !warning || filter == reviewWarningFindings && warning) && strings.Contains(strings.ToLower(message), query) {
				findings = append(findings, translationFinding{index: index, warning: warning, message: message})
			}
			index++
		}
	}
	return findings
}

// This window only reads batch diagnostics. Subtitle browsing and editing
// belong to the workbench, never to the check report.
func (a *NativeApp) translationView() {
	fixedDialog(&a.translationReview, locales.TranslationResults(), 1080, 720, func() {
		candidate := a.translationCandidate
		if candidate == nil {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				muted(locales.ReviewEmpty())
			})
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Gap(em(16))).Children(func() {
			a.translationFindingsView(candidate)
		})
	}, func() {
		ui.Spacer()
		if candidate := a.translationCandidate; candidate != nil {
			metaPill(locales.ReviewSummary(candidate.Result.Report.Translated, candidate.Result.Report.TimelineChanges), pillNeutral)
		}
	})
}

func (a *NativeApp) translationFindingsView(candidate *translationCandidate) {
	errors := len(candidate.Checks.Errors)
	warnings := len(candidate.Checks.Warnings) + len(candidate.Result.Report.Warnings)
	ui.Row().Style(s.Wrap(true), s.Gap(em(16)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		segmentedFill(&a.translationCheckTab, locales.ReviewAll(errors+warnings), locales.ReviewErrors(errors), locales.ReviewWarnings(warnings)).Style(s.MinWidth(em(320)), s.Grow(1)).OnChange(viewAction(func() {
			a.translationIssueList.ScrollTo(0, s.Start)
		}))
		lobeSearchField(&a.translationIssueQuery, func() {
			a.translationIssueList.ScrollTo(0, s.Start)
		}, func(frame ui.Element) {
			frame.Style(s.Grow(1), s.Basis(0)).Style(s.MinWidth(em(220)))
		}).Label(locales.ReviewSearchFindings()).Placeholder(locales.ReviewSearchFindings())
	})
	findings := candidate.reviewFindings(a.translationCheckTab, a.translationIssueQuery)
	selected := slices.IndexFunc(findings, func(f translationFinding) bool { return f.index == a.translationIssueSelected })
	if selected < 0 && len(findings) > 0 {
		selected = 0
		a.translationIssueSelected = findings[0].index
	}
	empty := locales.ReviewNoIssues()
	switch {
	case strings.TrimSpace(a.translationIssueQuery) != "":
		empty = locales.ReviewNoMatches()
	case a.translationCheckTab == reviewErrorFindings:
		empty = locales.ReviewNoErrors()
	case a.translationCheckTab == reviewWarningFindings:
		empty = locales.ReviewNoWarnings()
	}
	ui.Box().Style(s.Columns(s.Tracks(s.Fr(1), s.Fr(1.2))), s.Rows(s.Tracks(s.Fr(1))), s.Gap(em(24)), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Gap(em(12))).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Justify(s.End), s.NoShrink(true)).Children(func() {
				metaPill(locales.ReviewFindingsVisible(len(findings), errors+warnings), pillNeutral)
			})
			a.translationIssueList.Selected = &selected

			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Background(modalInsetSurface()), s.Radius(em(8)), s.Overflow(s.Clip)).Children(func() {
				table := subtitleTable(&a.translationIssueList, []ui.TableColumn{
					{Title: locales.ReviewSeverity(), Width: em(88), Fixed: true},
					{Title: locales.ReviewMessage(), Fixed: true},
				}, len(findings), func(row, col int) {
					finding := findings[row]
					if col == 0 {
						text, tone := locales.ReviewError(), pillDanger
						if finding.warning {
							text, tone = locales.ReviewWarning(), pillWarning
						}
						metaPill(text, tone).Style(s.AlignSelf(s.Start))
						return
					}
					// Keep the list scannable; the selected message remains
					// complete in the adjacent reader, not in a screen-tall row.
					ui.Text(finding.message).Style(s.MaxLines(3), s.LineHeight(1.4), s.AlignSelf(s.Start))
				}, func(bool) {}).Label(locales.ReviewFindingsList())
				table.OnChange(viewAction(func() {
					if !(selected >= 0 && selected < len(findings)) {
						return
					}
					a.translationIssueSelected = findings[selected].index
				}))
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Gap(em(fieldGap))).Label(locales.ReviewFindingDetail()).Children(func() {
			text := empty
			ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				designHeading(locales.ReviewFindingDetail(), headingSize, 2).Style(s.Grow(1), s.MinWidth(0))
				if selected >= 0 && selected < len(findings) {
					finding := findings[selected]
					text = finding.message
					label, tone := locales.ReviewError(), pillDanger
					if finding.warning {
						label, tone = locales.ReviewWarning(), pillWarning
					}
					metaPill(label, tone)
				}
				metaPill(locales.ReviewScopeBatchTag(), pillNeutral).Tooltip(locales.ReviewBatchScope() + "\n" + locales.ReviewChecksScope())
			})
			separator()
			// A real read-only input preserves the entire message and native
			// selection/copy shortcuts, even for long multiline diagnostics.
			reviewReadOnlyText(locales.ReviewChecks(), text)
		})
	})
}

// Native text areas initialize their caret at the end. Diagnostics are read
// from the beginning: reset only when the displayed message changes, leaving
// subsequent scrolling and text selection under the reader's control.
func reviewReadOnlyText(label, text string) *ui.TextAreaElement {
	c := ui.Current()
	sig := ui.NewSignal(text)
	area := ui.TextArea(sig).ReadOnly(true)
	area.Style(s.Grow(1), s.MinHeight(0), s.Padding(em(12)), s.FontSize(em(16)), s.LineHeight(1.5), s.Background(modalInsetSurface()), s.BorderWidth(0), s.BorderColor(s.Transparent)).Label(label)
	if state := workbenches[c]; state != nil {
		if state.reviewTexts == nil {
			state.reviewTexts = map[string]string{}
		}
		if state.reviewTexts[label] != text {
			area.SetTextSelection(0, 0)
			state.reviewTexts[label] = text
		}
	} else {
		area.SetTextSelection(0, 0)
	}
	return area
}
