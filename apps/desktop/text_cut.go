package main

import (
	"context"

	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

// textCutState is the edit-by-text view of the caption library: lines are
// checked by their place on the timeline, which a cut changes, so a cut
// clears the checks.
type textCutState struct {
	view    int // 0 caption settings, 1 edit by text
	checked map[[2]int64]bool
	list    rowNavigation
}

func fillerLine(text string) bool { return subtitle.IsFiller(text) }

func textCutKey(cue subtitle.Cue) [2]int64 { return [2]int64{cue.StartMs, cue.EndMs} }

// cutTextLines removes the timeline time of the checked lines on every
// track as one undo step. Overlapping lines share one range.
func (a *NativeApp) cutTextLines() {
	p := &a.production
	var ranges [][2]time.Duration
	count := 0
	for _, cue := range a.timelineCaptions() {
		if !p.textCut.checked[textCutKey(cue)] {
			continue
		}
		count++
		start, end := time.Duration(cue.StartMs)*time.Millisecond, time.Duration(cue.EndMs)*time.Millisecond
		if k := len(ranges) - 1; k >= 0 && start <= ranges[k][1] {
			ranges[k][1] = max(ranges[k][1], end)
			continue
		}
		ranges = append(ranges, [2]time.Duration{start, end})
	}
	if len(ranges) == 0 {
		return
	}
	p.noteEdit(locales.StudioCutChecked())
	p.rippleRanges(ranges)
	p.textCut.checked = nil
	depth := len(p.undo)
	a.notifyUndo(locales.StudioTextCutDone(count), func() {
		if len(p.undo) == depth && p.undo[depth-1].label == locales.StudioCutChecked() {
			p.history(false)
		}
	})
}

// fillerWordRanges are the timeline times of interjection words that
// recognition timed. Words follow the V1 cut as their lines do.
func (a *NativeApp) fillerWordRanges() [][2]time.Duration {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || n.Captions == nil || a.snapshot == nil {
		return nil
	}
	source := a.captionSource(n)
	if source < 0 {
		return nil
	}
	var words []subtitle.Cue
	for _, cue := range a.captionDocument().Cues {
		for _, w := range cue.Words {
			if w.EndMs > w.StartMs && subtitle.IsFiller(w.Text) {
				words = append(words, subtitle.Cue{StartMs: w.StartMs, EndMs: w.EndMs, Text: w.Text, Position: len(words)})
			}
		}
	}
	var ranges [][2]time.Duration
	for _, w := range captionCues(words, n.Clips, source) {
		start, end := time.Duration(w.StartMs)*time.Millisecond, time.Duration(w.EndMs)*time.Millisecond
		if k := len(ranges) - 1; k >= 0 && start <= ranges[k][1] {
			ranges[k][1] = max(ranges[k][1], end)
			continue
		}
		ranges = append(ranges, [2]time.Duration{start, end})
	}
	return ranges
}

// cutFillerWords removes the video and audio of timed interjections on
// every track as one undo step. The subtitle text is not changed.
func (a *NativeApp) cutFillerWords() {
	p := &a.production
	ranges := a.fillerWordRanges()
	if len(ranges) == 0 {
		return
	}
	p.noteEdit(locales.StudioCutFillerWords())
	p.rippleRanges(ranges)
	depth := len(p.undo)
	a.notifyUndo(locales.StudioFillerWordsCut(len(ranges)), func() {
		if len(p.undo) == depth && p.undo[depth-1].label == locales.StudioCutFillerWords() {
			p.history(false)
		}
	})
}

// hideFillers deletes interjections from the text of the checked lines, or
// all lines, of the visible text layer, as one undo step. Audio and video
// stay as they are.
func (a *NativeApp) hideFillers() {
	if a.workbenchBusy() || a.snapshot == nil || a.showsTranslationProgress() || !a.commitEdit(true) {
		return
	}
	edits := a.fillerEdits()
	if len(edits) == 0 {
		a.status = locales.StudioNoFillers()
		return
	}
	work := a.listTextEditWork(edits)
	a.runTimed(timingSubtitle, false, locales.SubtitleHideFillers(), func(ctx context.Context) (func(), error) {
		apply, err := work(ctx)
		if err != nil {
			return nil, err
		}
		return func() {
			apply()
			a.status = locales.TextProcessResult(len(edits))
			a.notifyProjectUndo(a.status)
		}, nil
	})
}

func (a *NativeApp) fillerEdits() []project.Edit {
	checked := map[string]bool{}
	for _, id := range a.checkedSubtitleIDs() {
		checked[id] = true
	}
	track := a.textTarget(a.editRebuiltSource)
	var edits []project.Edit
	for _, cue := range a.activeDocument().Cues {
		text, ok := listTargetText(cue, track)
		if !ok || len(checked) > 0 && !checked[cue.ID] {
			continue
		}
		if value := subtitle.RemoveFillers(text); value != text {
			edits = append(edits, project.Edit{ID: cue.ID, Text: value, Track: track, StartMs: cue.StartMs, EndMs: cue.EndMs})
		}
	}
	return edits
}

func (a *NativeApp) checkFillerLines() {
	p := &a.production
	checked := map[[2]int64]bool{}
	for _, cue := range a.timelineCaptions() {
		if fillerLine(cue.Text) {
			checked[textCutKey(cue)] = true
		}
	}
	p.textCut.checked = checked
	if len(checked) == 0 {
		a.status = locales.StudioNoFillers()
	}
}

// textCutView lists the timeline's lines. Checking a line marks its video
// and audio for removal; clicking it moves the program to its start.
func (a *NativeApp) textCutView(look studio) {
	p := &a.production

	lines := a.timelineCaptions()
	checked := 0
	for _, cue := range lines {
		if p.textCut.checked[textCutKey(cue)] {
			checked++
		}
	}
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(em(12), em(14), em(14), em(14)), s.Gap(em(12))).Children(func() {
		ui.Row().Style(s.Gap(em(8)), s.Wrap(true), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			lobeButton(locales.StudioSelectFillers()).Disabled(len(lines) == 0).OnClick(viewAction(a.checkFillerLines))
			lobeButton(locales.StudioCutChecked()).Disabled(checked == 0).OnClick(viewAction(a.cutTextLines))
			words := a.fillerWordRanges()
			lobeButton(locales.StudioCutFillerWordsCount(len(words))).Tooltip(actionTooltip(locales.StudioCutFillerWordsHint(), locales.StudioNoFillerWords(), len(words) == 0)).Disabled(len(words) == 0).OnClick(viewAction(a.cutFillerWords))
			lobeButton(locales.SubtitleHideFillers()).Tooltip(locales.SubtitleHideFillersHint()).Disabled(a.workbenchBusy() || len(lines) == 0).OnClick(viewAction(a.hideFillers))
			ui.Spacer()
			if checked > 0 {
				toolIcon(locales.StudioClearChecks(), "eraser").OnClick(viewAction(func() { p.textCut.checked = nil }))
			}
			metaPill(locales.StudioTextCutCount(checked), pillNeutral)
			infoHint(locales.StudioTextCutHint())
		})
		if len(lines) == 0 {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				muted(locales.StudioTextCutEmpty()).Style(s.TextAlign(s.Center))
			})
			return
		}

		p.textCut.list.list(len(lines), func(i int) {
			cue := lines[i]
			key := textCutKey(cue)
			on := p.textCut.checked[key]
			row := ui.Row().Key(key).Style(s.Gap(em(8)), s.Padding(em(6), em(8)), s.Radius(em(6)), s.Margin(0, 0, em(2), 0), s.Align(s.Start), s.Cursor(s.CursorPointer))
			if on {
				row.Style(s.Background(look.rowSelected))
			} else {
				row.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
			}
			row.OnClick(viewAction(func() {
				a.showTimelineProgram()
				a.seekProgram(time.Duration(cue.StartMs) * time.Millisecond)
			}))
			row.Children(func() {
				lobeCheckbox(&on, "").Label(locales.StudioTextCutLine(i + 1)).OnChange(viewAction(func() {
					if p.textCut.checked == nil {
						p.textCut.checked = map[[2]int64]bool{}
					}
					if on {
						p.textCut.checked[key] = true
					} else {
						delete(p.textCut.checked, key)
					}
				}))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(2))).Children(func() {
					ui.Textf("%s – %s", timeline.Clock(time.Duration(cue.StartMs)*time.Millisecond), timeline.Clock(time.Duration(cue.EndMs)*time.Millisecond)).
						Style(s.Font(monoFont), s.FontFeatures("tnum"), s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted))
					ui.Text(strings.Join(strings.Fields(cue.Text), " "))
				})
			})
		}).Style(s.Grow(1), s.MinHeight(0), s.Padding(0, scrollbarLane(), 0, 0)).Label(locales.StudioTextCut())
	})
}
