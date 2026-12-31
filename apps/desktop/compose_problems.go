package main

import (
	"errors"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The track and current position are kept separately from the translated
// message, so correcting a problem never guesses a row number from error text.
type composeSubtitleIssue struct {
	track, index, number int
	optimized            bool
	problems             []subtitle.CueProblem
}

func (issue composeSubtitleIssue) label() string {
	track := locales.TabOriginal()
	if issue.optimized {
		track = locales.TabRebuilt()
	} else if issue.track == 1 {
		track = locales.TabTranslation()
	}
	return locales.ComposeSubtitleIssue(track, issue.number, subtitleProblemDetails(issue.problems))
}

func composeSubtitleIssues(state project.Snapshot, options subtitle.OutputOptions, glyphs []string) []composeSubtitleIssue {
	// Coverage is verified when accepting a translation. A later deletion,
	// split or merge is an edit to that result, not an untranslated original.
	track := state.OutputTrack(options)
	doc := state.TrackDocument(track)
	optimized := track == 1 && hasOptimizedTimeline(&state)
	var issues []composeSubtitleIssue
	for index, problems := range subtitle.InspectComposeProblems(doc, options, glyphs) {
		if len(problems) > 0 {
			issues = append(issues, composeSubtitleIssue{
				track: track, index: index, number: doc.Cues[index].Position + 1,
				optimized: optimized, problems: problems,
			})
		}
	}
	return issues
}

func composeSubtitleError(issues []composeSubtitleIssue) error {
	if len(issues) == 0 {
		return nil
	}
	lines := []string{locales.ComposeResolveSubtitles(len(issues))}
	for _, issue := range issues {
		lines = append(lines, issue.label())
	}
	return errors.New(strings.Join(lines, "\n"))
}

// Error details are the permitted internally scrolling list; the form and
// action row keep their natural size. The hidden empty variant reserves the
// same space without inspecting or listing errors from another timeline.
func (a *NativeApp) composeSubtitleActions(issues []composeSubtitleIssue) {
	locate := func() {
		if !a.commitEdit(true) || a.snapshot == nil {
			return
		}
		// A pending edit may have resolved the first issue.
		options := a.settings.SubtitleOutput.Normalized()
		current := composeSubtitleIssues(*a.snapshot, options, a.problems.glyphs)
		if len(current) == 0 {
			return
		}
		issue := current[0]
		a.composeOpen = false
		if issue.track == 0 && a.proofreading {
			a.toggleProofreading() // Original segmentation is outside the paired proofreading track.
		}
		a.changeSubtitleTab(issue.track)
		a.problems.filter, a.query, a.followHeld = true, "", true
		a.pendingClick, a.rowClick = nil, nil
		a.problems.compose, a.problems.rows = &options, nil
		a.selectProblemRow(issue.index, issue.problems)
	}
	ui.Column().Style(s.Gap(em(8))).Children(func() {
		ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
			ui.Text(locales.ComposeResolveSubtitles(len(issues))).Style(s.TextColor(s.Palette.Warning), s.FontSize(em(captionSize)), s.Grow(1))
			lobeButton(locales.SubtitleIssuesToggle()).Style(s.NoShrink(true)).OnClick(viewAction(locate))
		})
		ui.ScrollView().Style(s.Height(em(64)), s.AlignSelf(s.Stretch)).Children(func() {
			ui.Column().Style(s.Gap(em(8))).Children(func() {
				for _, issue := range issues {
					ui.Text(issue.label()).Style(s.FontSize(em(captionSize)), s.LineHeight(1.4))
				}
			})
		})
	})
}
