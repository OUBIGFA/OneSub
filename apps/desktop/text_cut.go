package main

import (
	"fmt"
	"strings"
	"time"
	"unicode"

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

// fillerWords are interjections that carry no content. A line is a filler
// line only when nothing else is in it, so a real sentence is never chosen.
var fillerWords = map[string]bool{
	"嗯": true, "呃": true, "额": true, "啊": true, "哦": true, "噢": true, "唔": true, "哎": true, "诶": true, "欸": true, "嗯哼": true,
	"um": true, "umm": true, "uh": true, "uhh": true, "er": true, "erm": true, "ah": true, "hmm": true, "hm": true, "mm": true, "mhm": true,
	"えー": true, "えっと": true, "あの": true, "あのー": true, "うーん": true, "えーと": true,
	"음": true, "어": true,
}

func fillerLine(text string) bool {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	if len(words) == 0 {
		return false
	}
	for _, word := range words {
		// 嗯嗯, 啊啊啊 and ummm stretch one filler.
		if !fillerWords[word] && !fillerWords[collapseRepeats(word)] {
			return false
		}
	}
	return true
}

func collapseRepeats(word string) string {
	var out []rune
	for _, r := range word {
		if len(out) == 0 || out[len(out)-1] != r {
			out = append(out, r)
		}
	}
	return string(out)
}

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
