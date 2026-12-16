package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

// textCutState is the edit-by-text view of the caption library: lines are
// checked by their place on the timeline, which a cut changes, so a cut
// clears the checks.
type textCutState struct {
	view    int // 0 caption settings, 1 edit by text
	checked map[[2]int64]bool
	list    ui.ListState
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
	if a.busy || len(ranges) == 0 {
		return
	}
	p.noteEdit(locales.StudioCutChecked())
	p.rippleRanges(ranges)
	p.textCut.checked = nil
	depth := len(p.undo)
	a.notifyUndo(locales.StudioTextCutDone(count), func() {
		if !a.busy && len(p.undo) == depth && p.undo[depth-1].label == locales.StudioCutChecked() {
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
	if a.busy || len(ranges) == 0 {
		return
	}
	p.noteEdit(locales.StudioCutFillerWords())
	p.rippleRanges(ranges)
	depth := len(p.undo)
	a.notifyUndo(locales.StudioFillerWordsCut(len(ranges)), func() {
		if !a.busy && len(p.undo) == depth && p.undo[depth-1].label == locales.StudioCutFillerWords() {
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
func (a *NativeApp) textCutView(c *ui.Context, look studio) {
	p := &a.production
	t := c.Theme()
	lines := a.timelineCaptions()
	checked := 0
	for _, cue := range lines {
		if p.textCut.checked[textCutKey(cue)] {
			checked++
		}
	}
	ui.Column(c).Grow(1).MinHeight(0).Padding(em(c, 12), em(c, 14), em(c, 14), em(c, 14)).Gap(em(c, 12)).Children(func() {
		ui.Row(c).Gap(em(c, 8)).Wrap().AlignItems(ui.Center).Shrink(0).Children(func() {
			lobeButton(c, locales.StudioSelectFillers()).Disabled(a.busy || len(lines) == 0).OnClick(a.checkFillerLines)
			lobeButton(c, locales.StudioCutChecked()).Disabled(a.busy || checked == 0).OnClick(a.cutTextLines)
			words := a.fillerWordRanges()
			lobeButton(c, locales.StudioCutFillerWordsCount(len(words))).Tooltip(actionTooltip(locales.StudioCutFillerWordsHint(), locales.StudioNoFillerWords(), len(words) == 0)).Disabled(a.busy || len(words) == 0).OnClick(a.cutFillerWords)
			lobeButton(c, locales.SubtitleHideFillers()).Tooltip(locales.SubtitleHideFillersHint()).Disabled(a.workbenchBusy() || len(lines) == 0).OnClick(a.hideFillers)
			ui.Spacer(c)
			if checked > 0 {
				toolIcon(c, locales.StudioClearChecks(), "eraser").Disabled(a.busy).OnClick(func() { p.textCut.checked = nil })
			}
			metaPill(c, locales.StudioTextCutCount(checked), pillNeutral)
			infoHint(c, locales.StudioTextCutHint())
		})
		if len(lines) == 0 {
			ui.Column(c).Grow(1).Center().Children(func() {
				muted(c, locales.StudioTextCutEmpty()).TextAlign(ui.Center)
			})
			return
		}
		p.textCut.list.Key = func(i int) any { return textCutKey(lines[i]) }
		ui.List(c, &p.textCut.list, len(lines), func(i int) {
			cue := lines[i]
			key := textCutKey(cue)
			on := p.textCut.checked[key]
			row := ui.Row(c.Key(key)).Gap(em(c, 8)).Padding(em(c, 6), em(c, 8)).Radius(em(c, 6)).MarginBottom(em(c, 2)).AlignItems(ui.Start).Cursor(ui.CursorPointer)
			if on {
				row.Background(look.rowSelected)
			} else if row.Hovered() {
				row.Background(t.SurfaceHover)
			}
			row.OnClick(func() {
				a.showTimelineProgram()
				a.seekProgram(time.Duration(cue.StartMs) * time.Millisecond)
			})
			row.Children(func() {
				lobeCheckbox(c, &on, "").Label(locales.StudioTextCutLine(i + 1)).Disabled(a.busy).OnChange(func() {
					if p.textCut.checked == nil {
						p.textCut.checked = map[[2]int64]bool{}
					}
					if on {
						p.textCut.checked[key] = true
					} else {
						delete(p.textCut.checked, key)
					}
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 2)).Children(func() {
					ui.Text(c, fmt.Sprintf("%s – %s", timeline.Clock(time.Duration(cue.StartMs)*time.Millisecond), timeline.Clock(time.Duration(cue.EndMs)*time.Millisecond))).
						Font(monoFont).FontFeatures("tnum").FontSize(em(c, captionSize)).TextColor(t.TextMuted)
					ui.Text(c, strings.Join(strings.Fields(cue.Text), " ")).Wrap()
				})
			})
		}).Grow(1).MinHeight(0).Padding(0, scrollbarLane(c), 0, 0).Label(locales.StudioTextCut())
	})
}
