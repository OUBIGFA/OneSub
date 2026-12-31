package main

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

// editCommitDelay is the typing pause after which a draft becomes one undo
// step in the project. Selecting, saving or any task commits it at once.
const editCommitDelay = 600 * time.Millisecond

// Reuse MyGo's native easing; no timers or row transforms in the workbench.
var subtitleFollowAnimation = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}

// browseGrace protects transient clicks and search input. Manual scrolling
// has a separate persistent hold and never resumes on this timeout.
const browseGrace = 4 * time.Second

// noteBrowse protects transient pointer/search interaction and live translation
// progress. Playback-list scrolling instead uses the persistent browseHeld flag.
func (a *NativeApp) noteBrowse(now time.Time) {
	a.browseUntil = now.Add(browseGrace)
}

// browsing says the user's own browsing still holds the viewport.
func (a *NativeApp) browsing(now time.Time) bool {
	return a.browseHeld || (!a.browseUntil.IsZero() && now.Before(a.browseUntil))
}

// resumeFollow releases selection and transient input holds. It deliberately
// preserves manual scrolling across playback, seeks and track changes.
func (a *NativeApp) resumeFollow() {
	a.browseUntil = time.Time{}
	a.followHeld = false
	a.followRow, a.followPending = -1, true
}

func subtitleSearchLabel(cues []subtitle.Cue) string {
	if len(cues) == 0 {
		return locales.ListSearchRange(0, 0)
	}
	return locales.ListSearchRange(cues[0].Position+1, cues[len(cues)-1].Position+1)
}

func matchesSubtitleQuery(cue subtitle.Cue, track int, lowerQuery string) bool {
	return lowerQuery == "" || strings.Contains(strings.ToLower(cueDisplayText(cue, track)+"\n"+cueDisplayText(cue, 0)), lowerQuery)
}

func (a *NativeApp) subtitlesView() {
	c := ui.Current()
	a.subtitlesViewAtWidth(c.Size().Get().Width, a.syncSubtitlePlayback(c.Now()))
}

// A delayed click can start or pause playback. Resolve it and select the
// current cue before the transport, table and editor snapshot their state.
func (a *NativeApp) syncSubtitlePlayback(now time.Time) int {
	a.finishSubtitleClick(now)
	a.syncPlayer()
	if !a.settings.FollowPlayback || a.paused || a.savePromptOpen || a.followHeld || a.pendingClick != nil || a.showsTranslationProgress() {
		return -1
	}
	active := cueAt(a.activeDocument().Cues, a.position)
	if active < 0 || active == a.activeCue && !a.followPending {
		return -1
	}
	if active != a.activeCue {
		a.activeCue = active
		if !a.editing && !a.composing && a.commitEdit(true) {
			a.selected = active
			a.loadDraft()
		}
	}
	return active
}

func (a *NativeApp) subtitlesViewAtWidth(width float32, follow int) {
	c := ui.Current()
	compact := width < em(680)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(studioColors().panel)).Children(func() {
		hasCues := len(a.activeDocument().Cues) > 0
		// Keep the track switch centered, separate from editing and navigation.
		panelHeaderRule(nil, func() {
			if a.proofreading {
				tab := 0
				lobeTabs(&tab, locales.TabProofreading()).Label(locales.A11ySubtitleTabs())
				return
			}
			tab := a.subtitleTab
			lobeTabs(&tab, locales.TabOriginal(), a.translationTrackLabel()).Label(locales.A11ySubtitleTabs()).OnChange(viewAction(func() {
				a.changeSubtitleTab(tab)
			}))
		}, nil)
		// An empty track has one useful next action. Avoid presenting a wall
		// of disabled editing commands before there is anything to edit.
		if !hasCues && !a.showsTranslationProgress() && !a.proofreading {
			label := locales.ListEmpty()
			if a.subtitleTab == 1 {
				label = locales.ListRebuiltEmpty()
				if a.translationTrackLabel() == locales.TabTranslation() {
					label = locales.ListTranslationEmpty()
				}
			}
			empty := ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(em(12)), s.Padding(em(16)))
			if !a.workbenchBusy() {
				over := ui.NewSignal(false)
				empty.OnFileDragOver(over.Set)
				empty.Style(s.When(over, s.BorderWidth(2), s.BorderColor(s.Palette.Accent), s.Background(s.Palette.SurfaceHover)))
			}
			empty.Children(func() {
				ui.Icon(icons["scroll-text"]).Style(s.Width(em(28)), s.Height(em(28)), s.TextColor(s.Palette.TextMuted))
				muted(label)
				ui.Row().Style(s.Gap(em(8)), s.Wrap(true), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
					if a.subtitleTab == 1 && a.snapshot != nil && len(a.snapshot.SourceDocument.Cues) > 0 {
						stylePrimaryDisabled(primaryIconButton(a.translationActionLabel(), "languages"), a.workbenchBusy()).OnClick(viewAction(a.translate))
					}
					iconButton(locales.ListImport(), "folder-open").Disabled(a.workbenchBusy()).OnClick(viewAction(a.pickSubtitle))
					a.proofreadingButton(false, false)
					if a.trackUnsaved(a.subtitleTab) || a.subtitleTab == 1 && a.trackUnsaved(2) {
						a.subtitleSaveActions(true, false)
					}
				})
			})
			a.subtitleContextMenu(empty, -1, -1, nil)
			empty.OnFileDrop(func(paths []string) {
				defer refreshView()
				if len(paths) > 0 && !a.workbenchBusy() {
					a.acceptFiles(paths)
				}
			})
			return
		}
		// Progress has its own actions. A second, inactive editing toolbar
		// would push resume and cancellation outside a compact split.
		if a.showsTranslationProgress() {
			a.translationProgressViewAtWidth(width)
			return
		}
		if a.pendingClick != nil {
			restartViewAfter(a.pendingClick.due.Sub(c.Now()))
		}
		a.subtitleToolbar(width, hasCues)
		separator()
		a.subtitleProblemSummary()
		cues := a.activeDocument().Cues
		problems := a.subtitleProblems()
		rows := []int{}
		query := strings.ToLower(a.query)
		for i, cue := range cues {
			if a.problems.filter && len(problems[i]) == 0 && !(i == a.selected && a.editPending) {
				continue
			}
			if matchesSubtitleQuery(cue, a.subtitleTab, query) {
				rows = append(rows, i)
			}
		}
		rowOf := func(index int) int {
			for row, i := range rows {
				if i == index {
					return row
				}
			}
			return -1
		}
		selected := rowOf(a.selected)
		a.list.Selected = &selected

		a.list.OnRowClick = func(row int, double bool) {
			index := rows[row]
			if a.subtitleSelectionMode() {
				// Selection mode treats the whole row as the hit target. Keep
				// batch checks independent from the editing row and playback.
				if !cues[index].ReadOnly {
					a.setSubtitleChecked(cues[index].ID, !a.subtitleChecked[a.subtitleTab][cues[index].ID])
					refreshView()
				}
				return
			}
			a.clickSubtitle(index, double, c.Now())
			refreshView()
		}
		maximum := 1
		maximumTime := int64(math.Max(a.start, a.end) * 1000)
		for _, cue := range cues {
			maximum = max(maximum, cue.Position+1)
			maximumTime = max(maximumTime, cue.StartMs, cue.EndMs)
		}
		showChecks := a.subtitleSelectionMode()
		numbers := numberColumn(maximum)
		// The left gutter always mirrors the fixed right navigation rail. Only
		// its row controls are conditional, so enabling selection never shifts
		// the subtitle columns under the reader.
		cols := []ui.TableColumn{subtitleSelectionColumn(), numbers, timeColumn(locales.ListColumnStart(), maximumTime), timeColumn(locales.ListColumnEnd(), maximumTime), {Title: locales.ListColumnText(), Fixed: true}}
		numberIndex, startIndex, endIndex := 1, 2, 3
		if compact {
			// Start and end remain explicit, but share a column so subtitle
			// text can be read without scrolling horizontally in a small pane.
			timing := timeColumn(locales.ListColumnStart()+" / "+locales.ListColumnEnd(), maximumTime)
			timing.ID = "timing-pair"
			cols = []ui.TableColumn{subtitleSelectionColumn(), numbers, timing, {Title: locales.ListColumnText(), Fixed: true}}
			endIndex = -1
		}
		loads := a.readingLoads()
		outerTheme := c.Theme()
		var emptyState func()
		if len(rows) == 0 && len(cues) > 0 {
			emptyState = func() {
				glyph, message := "text-search", locales.ListNoMatches()
				if a.query == "" && a.problems.filter {
					glyph, message = "list-checks", locales.ListNoProblems()
				}
				ui.Icon(icons[glyph]).Style(s.Width(em(28)), s.Height(em(28)), s.TextColor(s.Palette.TextMuted))
				muted(message).Style(s.TextAlign(s.Center))
				ui.Row().Style(s.Gap(em(8)), s.Wrap(true), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
					if a.query != "" {
						lobeButton(locales.ActionClearSearch()).OnClick(viewAction(func() { a.query = "" }))
					}
					if a.problems.filter {
						lobeButton(locales.ActionShowAllSubtitles()).OnClick(viewAction(func() { a.problems.filter = false }))
					}
				})
			}
		}
		// Only the previous list has measured rows. A scrollbar drag can
		// move the followed row away without delivering a wheel event.
		if a.followRow >= 0 && !a.followHeld && a.pendingClick == nil && a.locateCue < 0 {
			if first, last := a.list.Visible(); last >= first && (a.followRow < first || a.followRow > last) {
				a.browseHeld = true
				a.followPending = true
			}
		}
		table := subtitleTableWithEmpty(&a.list, cols, len(rows), func(row, col int) {
			chosen := row == selected
			index := rows[row]
			cue := cues[index]
			// The row being edited shows the draft, so typing updates the
			// list before the edit reaches the project.
			text, start, end := cueDisplayText(cue, a.subtitleTab), float64(cue.StartMs)/1000, float64(cue.EndMs)/1000
			if index == a.selected && a.editPending {
				if a.editorTextTrack() == a.subtitleTab {
					text = a.draft
				}
				start, end = a.start, a.end
			}
			cell := func(value string) ui.Element {
				return subtitleMetadata(value, chosen).Style(s.Font(monoFont), s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
			}
			timestamp := func(seconds float64) {
				cell(stamp(seconds)).Style(s.FontWeight(subtitleTimeWeight))
			}
			switch {
			case col == 0:
				if showChecks {
					ui.Themed(outerTheme).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Transparent), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						checked := a.subtitleChecked[a.subtitleTab][cue.ID]
						eligible := !cue.ReadOnly
						hint := locales.RetranslateCheckCue(cue.Position + 1)
						if !eligible {
							hint = locales.ErrEditProtected()
						}
						lobeCheckbox(&checked, "").Label(locales.RetranslateCheckCue(cue.Position + 1)).Tooltip(hint).Disabled(a.workbenchBusy() || a.translationLive != nil || !eligible).OnChange(viewAction(func() { a.setSubtitleChecked(cue.ID, checked) }))
					})
				}
			case col == numberIndex:
				number := cell(fmt.Sprint(cue.Position + 1))
				if !chosen && (len(problems[index]) > 0 || a.draftReading(cue, index, loads[index]).Problem()) {
					number.Style(s.TextColor(s.Palette.Danger))
				}
			case col == startIndex:
				if compact {
					ui.Column().Style(s.Gap(em(4))).Children(func() {
						timestamp(start)
						timestamp(end)
					})
				} else {
					timestamp(start)
				}
			case col == endIndex:
				timestamp(end)
			default:
				ui.Column().Style(s.Gap(em(4)), s.Padding(em(12), em(4))).Children(func() {
					if label := speakerText(cue, a.activeDocument().Speakers); label != "" {
						subtitleSecondary(label, chosen).Style(s.FontSize(em(captionSize)), s.SingleLine(true)).Tooltip(label)
					}
					if a.subtitleTab == 1 {
						source := cueDisplayText(cue, 0)
						if index == a.selected && a.editPending && a.editRebuiltSource {
							source = a.draft
						}
						subtitleSecondary(source, chosen).Style(s.FontSize(em(captionSize)), s.LineHeight(1.5))
					}
					ui.Text(text).Style(s.FontSize(em(subtitleSize)), s.LineHeight(1.5))
					a.subtitleProblemDetail(index, chosen)
				})
			}
		}, func(bool) {
			// Navigation changes only the viewport. The playback still
			// chooses the cue at the playhead; the list stays where the
			// reader put it until the locate button is pressed.
			a.pendingClick = nil
			a.browseHeld = true
			a.locateCue = -1
		}, func() {
			a.subtitleLocateButton(hasCues)
		}, a.subtitleActionsMenu, &a.subtitleGuide, width, emptyState, func(row int, target ui.Element) {
			a.subtitleContextMenu(target, rows[row], row, &selected)
		}).Label(locales.A11ySubtitleList())
		if a.list.rows != nil {
			a.list.rows.Label(locales.A11ySubtitleList())
		}
		// Blank space keeps the current selection; a cell prepares its own cue.
		a.subtitleContextMenu(table, a.selected, rowOf(a.selected), &selected)
		// The wheel and the touchpad scroll the list by the user's own hand.
		// Only the locate button may return the viewport to playback.
		table.OnScroll(func(ev ui.ScrollEvent) bool { a.pendingClick = nil; a.browseHeld = true; return false })
		table.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown {
				a.noteBrowse(c.Now())
			}
		})
		table.OnChange(viewAction(func() {
			if !showChecks && selected >= 0 && selected < len(rows) {
				a.pendingClick = nil
				a.selectSubtitle(rows[selected], "none")
			}
		}))
		a.list.rows.OnActivate(func(i int) {
			if !showChecks && i >= 0 && i < len(rows) {
				a.pendingClick = nil
				a.selectSubtitle(rows[i], a.settings.DoubleClickAction)
				refreshView()
			}
		})
		if a.locateCue >= 0 {
			if row := rowOf(a.locateCue); row >= 0 {
				a.list.ScrollTo(row, s.Center, subtitleFollowAnimation)
				a.followRow = row
			}
			a.locateCue = -1
		}
		if follow >= 0 {
			if row := rowOf(follow); row >= 0 {
				if a.browsing(c.Now()) {
					a.followPending = true
					a.followRow = -1
				} else {
					a.list.ScrollTo(row, s.Center, subtitleFollowAnimation)
					a.followPending = false
					a.followRow = row
				}
			}
		}
		// Only transient input holds need a timer. A manual scroll has no
		// scheduled return and must not queue a past-due frame repeatedly.
		if !a.browseHeld && a.browsing(c.Now()) {
			restartViewAfter(a.browseUntil.Sub(c.Now()))
		}
	})
}

func (a *NativeApp) subtitleLocateButton(hasCues bool) {
	disabled := !hasCues || a.subtitleSelectionMode()
	subtitleNavButton(toolIcon(locales.ListLocate(), "locate-fixed")).
		Tooltip(actionTooltip(tooltipWithShortcut(locales.ListLocate(), "Ctrl+L"), locales.HintNeedsSubtitles(), !hasCues)).
		Disabled(disabled).OnClick(viewAction(a.locateCurrent))
}

// locateCurrent chooses the cue at the playhead, shows it in the middle of
// the list and follows playback again. A search hiding it is cleared.
func (a *NativeApp) locateCurrent() {
	if a.subtitleSelectionMode() {
		return
	}
	if a.snapshot == nil {
		return
	}
	a.pendingClick = nil
	cues := a.activeDocument().Cues
	index := cueNear(cues, a.position)
	if index < 0 {
		return
	}
	if !strings.Contains(strings.ToLower(cueDisplayText(cues[index], a.subtitleTab)), strings.ToLower(a.query)) {
		a.query = ""
	}
	a.list.StopScroll()
	a.browseHeld = false
	a.resumeFollow()
	a.activeCue = index
	if !a.editing && !a.composing && index != a.selected {
		if !a.commitEdit(true) {
			return
		}
		a.selected = index
		a.loadDraft()
	}
	a.locateCue = index
}

const subtitleTimeWeight = 300

// timeColumn fits a timestamp in the active font, digits of one width.
func timeColumn(title string, maximum ...int64) ui.TableColumn {
	c := ui.Current()
	var longest int64
	for _, value := range maximum {
		longest = max(longest, value)
	}
	width, _ := textExtent(0, ui.Span{
		Text: stamp(float64(longest) / 1000), Style: s.Of(s.Font(monoFont), s.FontSize(em(captionSize)), s.FontWeight(s.Weight(subtitleTimeWeight)), s.FontFeatures("tnum")),
	})
	width += 2*c.Theme().Space(2.5) + 4
	return ui.TableColumn{Title: title, Width: width, MinWidth: width}
}

func (a *NativeApp) editorView() {
	c := ui.Current()
	height := c.Size().Get().Height
	a.editorViewAtHeight(height)
}

func (a *NativeApp) editorViewAtHeight(height float32) {
	c := ui.Current()
	folded := a.settings.EditorPanelCollapsed || height <= em(headerSize)+1.01
	cues := a.activeDocument().Cues
	valid := !a.showsTranslationProgress() && a.snapshot != nil && a.selected >= 0 && a.selected < len(cues)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Label(locales.A11yEditorPanel()).Children(func() {
		panelHeader(nil, func() { panelTitle(locales.EditorTitle()) }, func() {
			// Keep the disclosure button at a stable child index so folding by
			// keyboard retains focus on it across view rebuilds.
			canUndo := !a.workbenchBusy() && a.snapshot != nil && (a.snapshot.CanUndo || a.editPending)
			canRedo := !a.workbenchBusy() && a.snapshot != nil && a.snapshot.CanRedo
			ui.Toolbar(func() {
				if folded {
					return
				}
				toolIcon(locales.EditorUndo(), "undo-2").
					Tooltip(actionTooltip(tooltipWithShortcut(locales.EditorUndo(), "Ctrl+Z"), locales.HintNothingToUndo(), !canUndo)).
					Disabled(!canUndo).OnClick(viewAction(func() { a.undo(false) }))
				toolIcon(locales.EditorRedo(), "redo-2").
					Tooltip(actionTooltip(tooltipWithShortcut(locales.EditorRedo(), "Ctrl+Y"), locales.HintNothingToRedo(), !canRedo)).
					Disabled(!canRedo).OnClick(viewAction(func() { a.undo(true) }))
			}).Hidden(folded).Style(s.Padding(0), s.Gap(em(4)))
			a.panelDisclosure(&a.settings.EditorPanelCollapsed, height, locales.EditorCollapse(), locales.EditorExpand(), func() {
				a.subtitleSplit = float32(settings.Default().SubtitleHeight)
			})
		})
		separator()
		if folded {
			a.editing, a.composing = false, false
			return
		}
		if !valid {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(em(8)), s.Padding(em(16))).Children(func() {
				ui.Icon(icons["scroll-text"]).Style(s.Width(em(24)), s.Height(em(24)), s.TextColor(s.Palette.TextMuted))
				muted(locales.EditorNone()).Style(s.TextAlign(s.Center))
			})
			return
		}
		cue := cues[a.selected]
		readonly := cue.ReadOnly || a.workbenchBusy()
		fixedTiming := readonly || a.snapshot.Document.Format == "ass" || a.snapshot.Document.Format == "ssa"
		// On short screens the cue text must be reachable even if the time
		// fields wrap. Keep timing controls in an inner scroll, not offscreen.
		short := height < em(190)
		var body ui.Element
		if short {
			body = ui.ScrollView()
		} else {
			body = ui.Column()
		}
		body.Style(s.Grow(1)).Style(s.MinHeight(0)).Style(s.Padding(em(6), em(14), em(10), em(14))).Style(s.Gap(em(6))).Children(func() {
			textField := func() *ui.TextAreaElement {
				field := multilineField(&a.draft)
				field.ReadOnly(readonly).Style(s.Grow(1), s.MinHeight(em(editSize*1.5+16)), s.Padding(em(10), em(12)), s.Radius(em(8)), s.FontSize(em(editSize)), s.LineHeight(1.5), s.Background(studioColors().well)).Label(locales.A11yCueText())
				return field
			}
			var area *ui.TextAreaElement
			if short {
				area = textField()
				area.Style(s.Height(em(editSize*3 + 16)))
			}
			// Cue number and duration sit at opposite corners as compact
			// capsules; speaker sits centered between them above timing.
			ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.Justify(s.SpaceBetween), s.NoShrink(true)).Children(func() {
				metaPill(locales.EditorCueNumber(cue.Position+1), pillNeutral).Label(locales.EditorCueNumber(cue.Position + 1))
				if !cue.ReadOnly {
					assigned := speakerText(cue, a.activeDocument().Speakers)
					speaker := lobeQuietButton(locales.SpeakerTitle()).Style(s.Height(em(22)), s.Padding(0, em(8)), s.Radius(em(6)), s.FontSize(em(captionSize))).Disabled(a.workbenchBusy()).OnClick(viewAction(a.openSpeakers)).Tooltip(assigned)
					if assigned != "" {
						speaker.Style(s.Background(studioColors().selected)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.28))).Style(s.TextColor(downloadedInk(c.Theme())))
					} else {
						speaker.Style(s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
					}
				}
				metaPill(locales.EditorSeconds(math.Max(0, a.end-a.start)), pillNeutral).Label(locales.EditorDuration())
			})
			var times [2]*ui.TextInputElement
			// Start and end are peer fields. No connector sits between them: it
			// pushed the pair past the pane width and stayed behind after a wrap.
			ui.Row().Style(s.GapX(em(8)), s.GapY(em(4)), s.Wrap(true), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Label(locales.EditorTiming()).Children(func() {
				for i, field := range []struct {
					label string
					value *float64
				}{{locales.EditorStart(), &a.start}, {locales.EditorEnd(), &a.end}} {
					ui.Row().Style(s.Gap(em(4)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						input := timecodeField(field.label, field.value, .001, fixedTiming, func() { a.changed(c.Now()) })
						times[i] = input
						// Compare the live draft with real document neighbors, never
						// the search-filtered rows. Touching boundaries are not overlap.
						millis := int64(math.Round(*field.value * 1000))
						overlap := ""
						if i == 0 && a.selected > 0 && millis < cues[a.selected-1].EndMs {
							overlap = locales.EditorStartOverlap(cues[a.selected-1].Position + 1)
						} else if i == 1 && a.selected+1 < len(cues) && millis > cues[a.selected+1].StartMs {
							overlap = locales.EditorEndOverlap(cues[a.selected+1].Position + 1)
						}
						if overlap != "" {
							input.Style(s.TextColor(s.Palette.Danger)).Tooltip(stamp(*field.value) + "\n" + overlap)
							icon("triangle-alert").Style(s.TextColor(s.Palette.Danger), s.NoShrink(true)).Label(locales.A11yWarningIcon()).Tooltip(overlap)
						}
					})
				}
			})
			// The text speaks for itself; the name is for assistive technology.
			if a.subtitleTab == 1 {
				textTrack := a.editorTextTrack()
				segmentedFill(&textTrack, locales.TabSource(), locales.TabTranslation()).Style(s.NoShrink(true)).OnChange(viewAction(func() {
					if !(a.commitEdit(true)) {
						return
					}
					a.editRebuiltSource = textTrack == 0
					a.loadDraft()
				}))
			}
			// One full line of reading text always shows: line box plus the
			// field's own padding. Extra lines scroll inside the native field.
			if !short {
				area = textField()
			}
			a.watchCueEditor(area, times[:]...)
			area.OnChange(viewAction(func() {
				a.changed(c.Now())
			}))
		})
	})
}

func (a *NativeApp) watchCueEditor(area *ui.TextAreaElement, times ...*ui.TextInputElement) {
	ui.Effect(func() {
		a.editing, a.composing = area.Focused(), area.Composing()
		for _, field := range times {
			a.editing = a.editing || field.Focused()
			a.composing = a.composing || field.Composing()
		}
	})
}

// changed records that the draft differs from the stored cue and schedules
// its commit after the typing pause.
func (a *NativeApp) changed(now time.Time) {
	if a.snapshot == nil || a.selected < 0 || a.selected >= len(a.activeDocument().Cues) {
		return
	}
	cue := a.activeDocument().Cues[a.selected]
	a.editPending = a.draft != cueDisplayText(cue, a.editorTextTrack()) || int64(math.Round(a.start*1000)) != cue.StartMs || int64(math.Round(a.end*1000)) != cue.EndMs
	a.editDue = now.Add(editCommitDelay)
}
func (a *NativeApp) loadDraft() {
	if a.snapshot != nil && a.selected >= 0 && a.selected < len(a.activeDocument().Cues) {
		cue := a.activeDocument().Cues[a.selected]
		a.draft = cueDisplayText(cue, a.editorTextTrack())
		a.start = float64(cue.StartMs) / 1000
		a.end = float64(cue.EndMs) / 1000
	} else {
		a.draft = ""
		a.start = 0
		a.end = 0
	}
	a.editPending = false
	a.editDue = time.Time{}
}

// commitEdit writes the draft as one undo step. While typing, an invalid
// draft (empty text, end before start) waits for the next change. Leaving
// the cue restores invalid input and says why. Storage and revision failures
// retain the draft and block actions that would replace it.
func (a *NativeApp) commitEdit(leaving bool) bool {
	if !a.editPending {
		return true
	}
	if a.store == nil || a.snapshot == nil || a.selected < 0 || a.selected >= len(a.activeDocument().Cues) {
		a.loadDraft()
		return true
	}
	cue := a.activeDocument().Cues[a.selected]
	track := "original"
	if a.subtitleTab == 1 {
		track = "source"
		if !a.editRebuiltSource {
			track = "translation"
		}
	}
	_, err := a.store.Apply(uuid.NewString(), a.snapshot.Revision, []project.Edit{{ID: cue.ID, Text: a.draft, Track: track, StartMs: int64(math.Round(a.start * 1000)), EndMs: int64(math.Round(a.end * 1000))}})
	if err != nil {
		a.editDue = time.Time{}
		if !errors.Is(err, project.ErrInvalidEdit) {
			a.showError("edit", err.Error())
			return false
		}
		if !leaving {
			return false
		}
		a.showError("edit", locales.ErrEditRestored(err.Error()))
		a.loadDraft()
		return true
	}
	state, err := a.store.Snapshot()
	if err != nil {
		a.editDue = time.Time{}
		a.showError("edit", err.Error())
		return false
	}
	a.setSnapshot(state)
	a.editPending = false
	a.editDue = time.Time{}
	a.clearError("edit")
	return true
}
func (a *NativeApp) undo(redo bool) {
	if a.store == nil || a.snapshot == nil {
		return
	}
	// An uncommitted draft is the newest change: undo starts with it.
	if a.editPending && !redo {
		a.loadDraft()
		a.clearError("edit")
		return
	}
	if !a.commitEdit(true) {
		return
	}
	if _, err := a.store.Undo(uuid.NewString(), a.snapshot.Revision, redo); err != nil {
		a.showError("edit", err.Error())
		return
	}
	state, err := a.store.Snapshot()
	if err != nil {
		a.showError("edit", err.Error())
		return
	}
	a.clearError("edit")
	a.setSnapshot(state)
	if a.subtitleTab == 1 && !a.proofreading && !a.hasRebuiltSubtitles() {
		// Undoing translation restores the original. Redoing a deletion can
		// leave an independent working timeline empty or fully untranslated.
		a.problems.leaveOutput()
		a.problems.showWorking = false
		a.subtitleTab = 0
		a.settings.SubtitleOutput.Mode, a.settings.SubtitleOutput.SourceTrack = "source", "original"
	}
	a.loadDraft()
}
func (a *NativeApp) changeSubtitleTab(tab int) {
	if a.proofreading {
		tab = 1
	}
	a.pendingClick = nil
	if !a.commitEdit(true) {
		return
	}
	a.problems.leaveOutput()
	a.problems.showWorking, a.problems.rows = false, nil
	a.subtitleTab = tab
	a.selected = min(a.selected, len(a.activeDocument().Cues)-1)
	if a.selected < 0 && len(a.activeDocument().Cues) > 0 {
		a.selected = 0
	}
	a.list.StopScroll()
	a.activeCue = -1
	// The other track is a new list: the follow starts again from the cue at
	// the playhead, as it does for a new playback.
	if !a.followHeld {
		a.resumeFollow()
	}
	a.loadDraft()
}
func (a *NativeApp) selectSubtitle(index int, action string) {
	if !a.commitEdit(true) {
		return
	}
	a.selected = index
	a.loadDraft()
	if action == "none" || action == "" || !a.playbackAvailable() {
		a.followHeld = true
		a.list.StopScroll()
		return
	}
	a.resumeFollow()
	a.seekSubtitle(action)
}
