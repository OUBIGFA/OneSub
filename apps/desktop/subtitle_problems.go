package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Snapshot, streamed updates, glyph reports and the editor draft invalidate
// diagnostics. Ordinary paint frames reuse the complete result, as readingLoads
// does, rather than inspecting every subtitle from every toolbar/cell call.
type subtitleProblemState struct {
	filter                       bool
	showWorking                  bool                    // keep the located row editable until the user changes tabs
	compose                      *subtitle.OutputOptions // set only by the composition dialog
	snapshot                     *project.Snapshot
	tab                          int
	live                         *translationLive
	liveRevision                 uint64
	stopped                      string
	glyphs                       []string
	glyphRevision, checkedGlyphs uint64
	draft                        subtitleProblemDraft
	rows                         [][]subtitle.CueProblem
}

type subtitleProblemDraft struct {
	active, source bool
	index          int
	text           string
	start, end     float64
}

func (p *subtitleProblemState) inspectingOutput() bool {
	return p.filter && p.compose != nil
}

func (p *subtitleProblemState) leaveOutput() {
	if p.compose != nil {
		p.compose, p.rows, p.filter = nil, nil, false
	}
}

func (a *NativeApp) subtitleProblems() [][]subtitle.CueProblem {
	p := &a.problems
	if p.compose != nil && (!p.filter || a.showsTranslationProgress() || a.snapshot == nil || a.snapshot.OutputTrack(*p.compose) != a.subtitleTab) {
		p.leaveOutput()
	}
	var live *translationLive
	var serial uint64
	var stopped string
	if a.showsTranslationProgress() {
		live = a.translationLive
		serial, stopped = live.revision, live.stopped
	}
	draft := subtitleProblemDraft{}
	if live == nil && a.editPending {
		draft = subtitleProblemDraft{true, a.editorTextTrack() == 0, a.selected, a.draft, a.start, a.end}
	}
	if p.rows != nil && p.snapshot == a.snapshot && p.tab == a.subtitleTab && p.live == live && p.liveRevision == serial && p.stopped == stopped && p.checkedGlyphs == p.glyphRevision && p.draft == draft {
		return p.rows
	}
	doc := a.activeDocument()
	expectTranslation := false
	if live != nil {
		doc = subtitle.Document{Format: "srt", Cues: slices.Clone(live.units)}
		for i := range doc.Cues {
			cue := &doc.Cues[i]
			if live.final[i] {
				cue.TranslationSource = subtitle.SourceText(*cue)
				cue.Text, cue.Translated = live.texts[i], true
			}
		}
		expectTranslation = stopped != ""
	} else {
		if a.subtitleTab == 1 && !p.inspectingOutput() {
			expectTranslation = slices.ContainsFunc(doc.Cues, func(cue subtitle.Cue) bool { return cue.Translated })
		}
		if draft.active && draft.index >= 0 && draft.index < len(doc.Cues) {
			doc.Cues = slices.Clone(doc.Cues)
			cue := &doc.Cues[draft.index]
			if !draft.source && !cue.Translated {
				cue.TranslationSource, cue.Text, cue.Translated = cue.Text, draft.text, true
			} else if draft.source && cue.Translated {
				cue.TranslationSource = draft.text
			} else {
				cue.Text = draft.text
			}
			cue.StartMs, cue.EndMs = int64(draft.start*1000), int64(draft.end*1000)
		}
	}
	if p.inspectingOutput() {
		p.rows = subtitle.InspectComposeProblems(doc, *p.compose, p.glyphs)
	} else {
		p.rows = subtitle.InspectProblems(doc, expectTranslation, p.glyphs)
	}
	p.snapshot, p.tab, p.live, p.liveRevision = a.snapshot, a.subtitleTab, live, serial
	p.stopped, p.checkedGlyphs, p.draft = stopped, p.glyphRevision, draft
	return p.rows
}

// A working row has two editors. Open the field named by the blocking
// issue, even if the user was previously editing the other language.
func (a *NativeApp) selectProblemRow(index int, problems []subtitle.CueProblem) {
	if a.subtitleTab == 1 {
		// An empty translation tab normally hides the store's copy of the
		// source. Closing the filter must not hide a draft on the first row.
		if !a.problems.showWorking {
			a.problems.showWorking, a.problems.rows = true, nil
		}
		for _, problem := range problems {
			if problem.BlocksCompose() && problem.Track != "" {
				a.editRebuiltSource = problem.Track == "source"
				break
			}
		}
	}
	a.selected, a.locateCue = index, index
	a.list.StopScroll()
	a.loadDraft()
}

func subtitleProblemReason(problem subtitle.CueProblem) string {
	var reason string
	switch problem.Kind {
	case "characters", "glyphs":
		codes := make([]string, 0, len(problem.Characters))
		for _, r := range problem.Characters {
			codes = append(codes, fmt.Sprintf("U+%04X", r))
		}
		reason = locales.SubtitleIssueCharacters(strings.Join(codes, ", "))
		if problem.Kind == "glyphs" {
			reason = locales.ErrMissingGlyphs(strings.Join(codes, ", "))
		}
	case "empty":
		reason = locales.SubtitleIssueEmpty()
	case "speaker":
		return locales.SpeakerReview()
	case "missing":
		reason = locales.SubtitleIssueMissing()
	case "time":
		reason = locales.SubtitleIssueTime()
	case "overlap":
		reason = locales.SubtitleIssueOverlap(problem.Other)
	case "long":
		reason = locales.ReadingLong()
	case "fast":
		reason = locales.ReadingFast()
	case "brief":
		reason = locales.ReadingBrief()
	}
	if problem.Track == "source" {
		return locales.TabSource() + " · " + reason
	}
	if problem.Track == "translation" {
		return locales.TabTranslation() + " · " + reason
	}
	return reason
}

func subtitleProblemDetails(problems []subtitle.CueProblem) string {
	var lines []string
	for _, problem := range problems {
		if problem.BlocksCompose() {
			lines = append(lines, subtitleProblemReason(problem))
		}
	}
	return strings.Join(lines, "\n")
}

func (a *NativeApp) subtitleProblemToggle() {
	toggle := lobeToggle(&a.problems.filter, "").Style(s.Width(em(32)), s.Height(em(32)), s.Padding(0)).
		Label(locales.SubtitleIssuesToggle()).Tooltip(locales.SubtitleIssuesToggle()).
		Disabled(a.subtitleSelectionMode())
	if a.problems.filter {
		toggle.Style(s.Background(studioColors().warningSoft)).Style(s.TextColor(s.Palette.Warning)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Warning.Alpha(0.45)))
	} else {
		toggle.Style(s.Background(s.Transparent)).Style(s.BorderWidth(1), s.BorderColor(s.Transparent))
		if !a.subtitleSelectionMode() {
			toggle.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
		}
	}
	toggle.Children(func() { icon("triangle-alert") }).OnChange(viewAction(func() {
		a.query = ""
		if a.problems.filter {
			a.locateSubtitleProblem(1, true)
		}
	}))
}

func (a *NativeApp) subtitleProblemSummary() {
	rows := a.subtitleProblems()
	cues, count := 0, 0
	for _, problems := range rows {
		if len(problems) > 0 {
			cues++
			count += len(problems)
		}
	}
	if count == 0 && !a.problems.filter {
		return
	}
	ui.Row().Style(s.Padding(em(6), em(12)), s.Gap(em(8)), s.Wrap(true), s.Align(s.Center), s.NoShrink(true), s.Background(studioColors().warningSoft)).Children(func() {
		if a.showsTranslationProgress() {
			a.subtitleProblemToggle()
		}
		label := locales.SubtitleIssuesNone()
		if count > 0 {
			label = locales.SubtitleIssuesSummary(cues, count)
		}
		ui.Text(label).Style(s.TextColor(s.Palette.Warning), s.FontSize(em(captionSize)), s.Grow(1))
		if a.problems.filter {
			toolIcon(locales.SubtitleIssuesPrevious(), "chevron-left").Disabled(cues == 0).OnClick(viewAction(func() { a.locateSubtitleProblem(-1, false) }))
			toolIcon(locales.SubtitleIssuesNext(), "chevron-right").Disabled(cues == 0).OnClick(viewAction(func() { a.locateSubtitleProblem(1, false) }))
		}
	})
	separator()
}

func (a *NativeApp) subtitleProblemDetail(index int, chosen bool) {
	rows := a.subtitleProblems()
	if index < 0 || index >= len(rows) || len(rows[index]) == 0 || (!a.problems.filter && !chosen) {
		return
	}
	// Do not create a text element for advice-only rows: even empty text would
	// reserve a line and its parent's gap below the actual subtitle.
	detail := subtitleProblemDetails(rows[index])
	if detail == "" {
		return
	}
	label := ui.Text(detail).Style(s.FontSize(em(captionSize)), s.LineHeight(1.4))
	if !chosen {
		label.Style(s.TextColor(s.Palette.Warning))
	}
}

func (a *NativeApp) locateSubtitleProblem(direction int, includeCurrent bool) {
	if a.subtitleSelectionMode() {
		return
	}
	live := a.showsTranslationProgress()
	current := a.selected
	if live {
		current = a.translationLive.selected
	}
	rows := a.subtitleProblems()
	if includeCurrent && current >= 0 && current < len(rows) && len(rows[current]) > 0 {
		// Keep the current draft, but also hold selection against playback and
		// locate its row in the newly filtered viewport.
		a.followHeld = true
		a.pendingClick, a.rowClick = nil, nil
		if live {
			a.translationLive.locate = current
		} else {
			a.locateCue = current
			a.list.StopScroll()
		}
		return
	}
	if !live && !a.commitEdit(true) {
		return
	}
	rows = a.subtitleProblems()
	if current < 0 || current >= len(rows) {
		current = -1
		if direction < 0 {
			current = 0
		}
	}
	for offset := 1; offset <= len(rows); offset++ {
		index := (current + direction*offset + len(rows)) % len(rows)
		if len(rows[index]) == 0 {
			continue
		}
		a.query, a.followHeld = "", true
		a.pendingClick, a.rowClick = nil, nil
		if live {
			a.translationLive.selected, a.translationLive.locate = index, index
		} else {
			a.selectProblemRow(index, rows[index])
		}
		return
	}
}
