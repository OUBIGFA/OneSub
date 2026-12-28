package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type retranslationResult struct {
	text, problems string
	valid          bool
}
type retranslationRow struct {
	cue     subtitle.Cue
	result  *retranslationResult
	applied bool
	ignored bool
}

type retranslationState struct {
	open, running       bool
	projectID           string
	revision            int64
	source              subtitle.Document
	rows                []retranslationRow
	selected            int
	query               string
	list                rowNavigation
	config              translator.Config
	provider, scope     string
	errorText, progress string
}

// Original and optimized tracks can diverge after a split, merge or source
// edit. Only an exact one-to-one identity may be offered on the original tab.
func (a *NativeApp) retranslationTargets() map[string]subtitle.Cue {
	out := map[string]subtitle.Cue{}
	if a.snapshot == nil {
		return out
	}
	working := make(map[string]subtitle.Cue, len(a.snapshot.Document.Cues))
	for _, cue := range a.snapshot.Document.Cues {
		working[cue.ID] = cue
	}
	for _, cue := range a.activeDocument().Cues {
		target, ok := working[cue.ID]
		if !ok || cue.ReadOnly || target.ReadOnly {
			continue
		}
		if a.subtitleTab == 0 && (cue.StartMs != target.StartMs || cue.EndMs != target.EndMs || subtitle.SourceText(cue) != subtitle.SourceText(target)) {
			continue
		}
		out[cue.ID] = target
	}
	return out
}

func (a *NativeApp) checkedRetranslationIDs() []string {
	ids := []string{}
	if len(a.subtitleChecked[a.subtitleTab]) == 0 {
		return ids
	}
	targets := a.retranslationTargets()
	for _, cue := range a.activeDocument().Cues {
		if _, ok := targets[cue.ID]; ok && a.subtitleChecked[a.subtitleTab][cue.ID] {
			ids = append(ids, cue.ID)
		}
	}
	return ids
}

func (a *NativeApp) subtitleSelectionMode() bool {
	return len(a.checkedSubtitleIDs()) > 0
}

func (a *NativeApp) setSubtitleChecked(id string, checked bool) {
	if a.subtitleChecked[a.subtitleTab] == nil {
		a.subtitleChecked[a.subtitleTab] = map[string]bool{}
	}
	if checked {
		a.subtitleChecked[a.subtitleTab][id] = true
	} else {
		delete(a.subtitleChecked[a.subtitleTab], id)
	}
	// Checking does not select, seek or start the single-click playback timer.
	a.pendingClick, a.rowClick = nil, nil
}

func (a *NativeApp) checkAllSubtitles() {
	// All means the entire active track, including rows hidden by search.
	for _, cue := range a.activeDocument().Cues {
		if !cue.ReadOnly {
			a.setSubtitleChecked(cue.ID, true)
		}
	}
}

func (a *NativeApp) subtitleSelectionTools() {
	width, _ := a.workspaceSize()
	a.subtitleSelectionActions(subtitleToolbarLayout{compact: width < em(1100)})
}

func (a *NativeApp) subtitleSelectionActions(layout subtitleToolbarLayout) {
	count := len(a.checkedSubtitleIDs())
	retranslateCount := len(a.checkedRetranslationIDs())
	disabled := a.workbenchBusy() || a.translationLive != nil
	if count > 0 {
		del := subtitleTool(locales.SubtitleDeleteSelected(count), "trash-2", layout).Disabled(disabled).OnClick(viewAction(a.deleteCheckedSubtitles))
		if !disabled {
			del.Style(s.TextColor(s.Palette.Danger))
		}
		// Keep every selection action together before Locate. Wide and narrow
		// toolbars use the same actions; only their presentation changes.
		subtitleTool(locales.RetranslateSelected(retranslateCount), "rotate-cw", layout).Disabled(disabled || retranslateCount == 0).OnClick(viewAction(a.openRetranslation))
		subtitleTool(locales.RetranslateCheckAll(), "copy-check", layout).Tooltip(locales.RetranslateAllHint()).Disabled(disabled).OnClick(viewAction(a.checkAllSubtitles))
		subtitleTool(locales.RetranslateClear(), "list-x", layout).Disabled(disabled).OnClick(viewAction(func() { a.subtitleChecked[a.subtitleTab] = nil }))
		return
	}
	cues := a.activeDocument().Cues
	id := ""
	if a.selected >= 0 && a.selected < len(cues) {
		id = cues[a.selected].ID
	}
	eligible := id != "" && !cues[a.selected].ReadOnly
	// Start by checking the current cue, so there is never an empty checkbox
	// mode. These actions sit before Locate, beside the editing tools.
	subtitleTool(locales.RetranslateSelect(), "list-checks", layout).Disabled(disabled || !eligible).OnClick(viewAction(func() { a.setSubtitleChecked(id, true) }))
	subtitleTool(locales.RetranslateCheckAll(), "copy-check", layout).Tooltip(locales.RetranslateAllHint()).Disabled(disabled || len(cues) == 0).OnClick(viewAction(a.checkAllSubtitles))
}

func (a *NativeApp) retranslationTools() {
	width, _ := a.workspaceSize()
	a.retranslationActions(subtitleToolbarLayout{compact: width < em(1100)})
}

func (a *NativeApp) retranslationActions(layout subtitleToolbarLayout) {
	if a.retranslation != nil {
		if layout.compact {
			toolIcon(locales.RetranslateReopen(), "eye").OnClick(viewAction(a.reopenRetranslation))
		} else {
			subtitleTool(locales.RetranslateReopen(), "eye", layout).OnClick(viewAction(a.reopenRetranslation))
		}
	}
}

func (a *NativeApp) reopenRetranslation() {
	// Viewing is safe during a task and after edits; applying remains guarded
	// by the frozen revision. Closing the modal never discards its results.
	if a.retranslation != nil {
		a.retranslation.open = true
		a.pendingClick, a.rowClick = nil, nil
	}
}

func (a *NativeApp) openRetranslation() {
	if a.workbenchBusy() || a.snapshot == nil || a.translationLive != nil || !a.commitEdit(true) {
		return
	}
	ids := a.checkedRetranslationIDs()
	if len(ids) == 0 {
		return
	}
	if r := a.retranslation; r != nil && !a.retranslationStale(r) && slices.Equal(ids, r.ids(false)) {
		a.reopenRetranslation()
		return
	}
	r := &retranslationState{open: true, projectID: a.snapshot.Manifest.ID, revision: a.snapshot.Revision, source: a.snapshot.Document, config: a.translationConfig(), scope: a.settings.CredentialScope()}
	if provider := a.settings.Provider(); provider != nil {
		r.provider = provider.Name
	}
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	for _, cue := range r.source.Cues {
		if selected[cue.ID] {
			r.rows = append(r.rows, retranslationRow{cue: cue})
		}
	}
	if a.retranslation != nil && a.retranslation.hasResults() {
		// A different batch must not silently erase the last review.
		a.retranslationNext = r
	} else {
		a.retranslation = r
	}
	a.pendingClick, a.rowClick = nil, nil
}

func (r *retranslationState) ids(current bool) []string {
	ids := []string{}
	for i, row := range r.rows {
		if !current || i == r.selected {
			ids = append(ids, row.cue.ID)
		}
	}
	return ids
}

func (r *retranslationState) hasResults() bool {
	for _, row := range r.rows {
		if row.result != nil {
			return true
		}
	}
	return false
}

func (a *NativeApp) retranslationStale(r *retranslationState) bool {
	return a.editPending || a.snapshot == nil || a.snapshot.Manifest.ID != r.projectID || a.snapshot.Revision != r.revision
}

// Work returns a UI callback only after the full response and scoped checker
// finish. A failed/cancelled attempt cannot erase the last complete result.
func (a *NativeApp) retranslationWork(r *retranslationState, ids []string, config translator.Config) func(context.Context) (func(), error) {
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	source, worker := r.source, a.worker
	root, executable := a.skillTools()
	checker := translator.Checker{Executable: executable, SkillRoot: root, Scratch: worker.Scratch, Subtitle: worker}
	return func(ctx context.Context) (func(), error) {
		result, err := translator.TranslateSelected(ctx, config, source, ids)
		if err != nil {
			return nil, err
		}
		checks, err := checker.CheckSelected(ctx, source, result.Document, ids, config.TargetLanguage)
		if err != nil {
			return nil, err
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		problems := append(append(append([]string{}, checks.Errors...), checks.Warnings...), result.Report.Warnings...)
		details := strings.Join(problems, "\n")
		answers := make(map[string]string, len(ids))
		baselines := make(map[string]subtitle.Cue, len(source.Cues))
		for _, cue := range source.Cues {
			baselines[cue.ID] = cue
		}
		for _, cue := range result.Document.Cues {
			if selected[cue.ID] {
				answers[cue.ID] = cue.Text
			}
		}
		return func() {
			r.running = false
			r.progress = locales.RetranslateReady(len(ids))
			for i := range r.rows {
				row := &r.rows[i]
				if text, ok := answers[row.cue.ID]; ok {
					row.cue = baselines[row.cue.ID]
					row.result = &retranslationResult{text, details, len(checks.Errors) == 0}
					row.applied = false
					row.ignored = false
				}
			}
		}, nil
	}
}

func (a *NativeApp) startRetranslation(current bool) {
	r := a.retranslation
	if r == nil || a.workbenchBusy() || len(r.ids(current)) == 0 {
		return
	}
	if a.retranslationStale(r) {
		r.errorText = locales.RetranslateStale()
		return
	}
	key, err := security.ReadKey(r.scope)
	if err != nil {
		r.errorText = err.Error()
		return
	}
	client, err := a.settings.NetworkProxy.HTTPClient(0)
	if err != nil {
		r.errorText = err.Error()
		return
	}
	config := r.config
	config.Key, config.Client = key, client
	config.Observe = func(ev translator.Event) {
		a.update(func() {
			r.progress = locales.RetranslateProgress(ev.Done, ev.Total)
		})
	}
	r.running, r.errorText = true, ""
	r.progress = locales.RetranslateProgress(0, len(r.ids(current)))
	a.translationRunning = true
	work := a.retranslationWork(r, r.ids(current), config)
	a.runTranslation(false, locales.RetranslateTitle(), func(ctx context.Context) (func(), error) {
		apply, err := work(ctx)
		if err != nil {
			a.update(func() {
				r.running = false
				r.errorText = err.Error()
				if errors.Is(err, context.Canceled) {
					r.errorText = locales.StatusCancelled()
				}
				r.progress = ""
			})
		}
		return apply, err
	})
}

func (r *retranslationState) replacementEdits(current bool) []project.Edit {
	if current {
		return r.replacementEditsFor(r.selected)
	}
	edits := []project.Edit{}
	for i := range r.rows {
		edits = append(edits, r.replacementEditsFor(i)...)
	}
	return edits
}

func (r *retranslationState) replacementEditsFor(index int) []project.Edit {
	if index < 0 || index >= len(r.rows) {
		return nil
	}
	row := r.rows[index]
	if row.applied || row.ignored || row.result == nil {
		return nil
	}
	result := row.result
	if !result.valid || row.cue.Translated && result.text == row.cue.Text {
		return nil
	}
	return []project.Edit{{ID: row.cue.ID, Text: result.text, StartMs: row.cue.StartMs, EndMs: row.cue.EndMs, Track: "translation"}}
}

func (a *NativeApp) toggleRetranslationIgnore(index int) {
	r := a.retranslation
	if r == nil || index < 0 || index >= len(r.rows) || r.rows[index].result == nil || r.rows[index].applied || a.workbenchBusy() || a.retranslationStale(r) {
		return
	}
	r.rows[index].ignored = !r.rows[index].ignored
	r.errorText = ""
}

func (a *NativeApp) acceptRetranslation(current bool) {
	r := a.retranslation
	if r == nil || a.workbenchBusy() {
		return
	}
	if a.retranslationStale(r) {
		r.errorText = locales.RetranslateStale()
		return
	}
	edits := r.replacementEdits(current)
	if len(edits) == 0 {
		return
	}
	work := a.retranslationAcceptWork(r, edits)
	a.runTimed(timingSubtitle, false, locales.RetranslateApply(), func(ctx context.Context) (func(), error) {
		apply, err := work(ctx)
		if err != nil {
			a.update(func() { r.errorText = err.Error() })
		}
		return apply, err
	})
}

func (a *NativeApp) retranslationAcceptWork(r *retranslationState, edits []project.Edit) func(context.Context) (func(), error) {
	// Reuse strict preflight and the manual translation transaction. Acceptance
	// adds a human lock; one undo restores the entire batch and previous locks.
	work := a.listTextEditWorkFor(r.source, r.revision, edits)
	return func(ctx context.Context) (func(), error) {
		apply, err := work(ctx)
		if err != nil {
			return nil, err
		}
		return func() {
			apply()
			r.errorText = ""
			r.source, r.revision = a.snapshot.Document, a.snapshot.Revision
			applied := make(map[string]bool, len(edits))
			for _, edit := range edits {
				applied[edit.ID] = true
			}
			for i := range r.rows {
				if applied[r.rows[i].cue.ID] {
					// Keep the before/after text visible after acceptance.
					r.rows[i].applied = true
				}
			}
			a.changeSubtitleTab(1)
			a.status = locales.TextProcessResult(len(edits))
			r.progress = a.status
		}, nil
	}
}

func (row *retranslationRow) status() string {
	if row.applied {
		return locales.RetranslateApplied()
	}
	if row.ignored {
		return locales.RetranslateIgnored()
	}
	if row.result == nil {
		return ""
	}
	if !row.result.valid {
		return locales.RetranslateInvalid()
	}
	if row.cue.Translated && row.result.text == row.cue.Text {
		return locales.RetranslateUnchanged()
	}
	return locales.RetranslateAvailable()
}

// Filtering changes only what is visible, never the frozen batch sent by
// Translate all / Replace all. Selection remains a canonical row index.
func (r *retranslationState) filteredRows() []int {
	query := strings.ToLower(strings.TrimSpace(r.query))
	rows := make([]int, 0, len(r.rows))
	for i, row := range r.rows {
		text := fmt.Sprint(row.cue.Position+1) + "\n" + subtitle.SourceText(row.cue) + "\n" + cueDisplayText(row.cue, 1)
		if row.result != nil {
			text += "\n" + row.result.text
		}
		if strings.Contains(strings.ToLower(text), query) {
			rows = append(rows, i)
		}
	}
	return rows
}

func (a *NativeApp) retranslationView() {
	c := ui.Current()
	if a.retranslationNext != nil {
		open := true
		confirmationDialog(func(choice int) {
			switch choice {
			case 0:
				a.retranslationNext = nil
			case 1:
				a.retranslation, a.retranslationNext = a.retranslationNext, nil
			default:
				if !open {
					a.retranslationNext = nil
				}
			}
		}, &open, locales.RetranslateNewTitle(), locales.RetranslateNewBody(), locales.ActionCancel(), locales.RetranslateNewConfirm())
		return
	}
	r := a.retranslation
	if r == nil {
		return
	}
	stale := a.retranslationStale(r)
	// The dialog reads as its two steps: generate new translations for the
	// checked cues, then compare each with the current one and use it or
	// keep the current. One row shows the source, the current and the new
	// text side by side, with only the action that fits the row's state.
	fixedDialog(&r.open, locales.RetranslateTitle(), 1600, 1000, func() {
		t := c.Theme()
		look := studioColors()
		noService := r.config.Model == "" || r.config.Endpoint == ""
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Gap(em(16))).Children(func() {
			ui.Row().Style(s.Gap(em(12)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				step := 1
				if r.hasResults() {
					step = 2
				}
				for i, title := range []string{locales.RetranslateStepGenerate(), locales.RetranslateStepReview()} {
					if i > 0 {
						icon("chevron-right").Style(s.Width(em(14)), s.Height(em(14)), s.TextColor(s.Palette.TextMuted))
					}
					ui.Row().Key(i).Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
						stepBadge(i + 1)
						label := ui.Text(title).Style(s.SingleLine(true))
						if i+1 == step {
							label.Style(s.FontWeight(600))
						} else {
							label.Style(s.TextColor(s.Palette.TextMuted))
						}
					})
				}
				ui.Spacer()
				if r.progress != "" {
					metaPill(r.progress, pillAccent)
				}
				if noService {
					// Nothing can run without a service: say so where the
					// work starts, with the way to fix it beside it.
					ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
						icon("triangle-alert").Style(s.Width(em(16)), s.Height(em(16)), s.TextColor(s.Palette.Warning))
						ui.Text(locales.WorkflowNoService()).Style(s.TextColor(s.Palette.Warning), s.SingleLine(true))
						lobeButton(locales.RetranslateOpenSettings()).OnClick(viewAction(func() {
							r.open = false
							a.settingsTab, a.settingsOpen = 2, true
						}))
					})
				} else {
					serviceTip := r.config.Endpoint + "\n" + locales.RetranslateScope()
					metaPillStrip(
						specPill{Text: r.provider, Tooltip: serviceTip, Tone: pillNeutral},
						specPill{Text: r.config.Model, Tooltip: serviceTip, Tone: pillNeutral},
						specPill{Text: r.config.TargetLanguage, Tooltip: serviceTip, Tone: pillAccent},
					)
				}
			})
			var rows []int
			ui.Row().Style(s.Gap(em(fieldGap)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				lobeSearchField(&r.query, func() { r.list.ScrollTo(0, s.Start) }, func(frame ui.Element) {
					frame.Style(s.Grow(1)).Style(s.MinWidth(0))
				}).Label(locales.RetranslateSearch()).Placeholder(locales.RetranslateSearch())
				rows = r.filteredRows()
				muted(locales.RetranslateVisible(len(rows), len(r.rows))).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoShrink(true)).Tooltip(locales.RetranslateFilterScope())
				ui.Toolbar(func() {
					toolIcon(locales.ListTop(), "arrow-up-to-line").Disabled(len(rows) == 0).OnClick(viewAction(func() { r.list.ScrollTo(0, s.Start) }))
					toolIcon(locales.ListBottom(), "arrow-down-to-line").Disabled(len(rows) == 0).OnClick(viewAction(r.list.ScrollToEnd))
				}).Style(s.Padding(0))
			})
			selected := slices.Index(rows, r.selected)
			r.list.Selected = &selected

			r.list.OnRowClick = func(i int, _ bool) {
				if i >= 0 && i < len(rows) {
					r.selected, selected = rows[i], i
				}
			}
			// The same tracks size the header and every row, so each text
			// column lines up from top to bottom. The rows end before the
			// scroll bar's lane.
			lane := scrollbarLane()
			tracks := []s.Track{s.Fixed(em(92)), s.Fr(1), s.Fr(1), s.Fr(1), s.Fixed(em(188))}
			ui.Box().Style(s.Columns(s.Tracks(tracks...))).Style(s.GapX(em(20)), s.Padding(0, em(14)+lane, 0, em(14)), s.NoShrink(true)).Children(func() {
				for _, title := range []string{"#", locales.TabSource(), locales.RetranslateExisting(), locales.RetranslateCandidate(), ""} {
					ui.Text(title).Style(s.FontSize(em(captionSize)), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinHeight(0)).Label(locales.RetranslateCompare()).Children(func() {
				listTheme := *t
				if !c.Preferences().HighContrast {
					listTheme.Accent = look.rowSelected
					listTheme.AccentText = s.Palette.Text
				}
				var list ui.Element
				ui.Themed(&listTheme).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Background(s.Transparent)).Children(func() {
					list = r.list.list(len(rows), func(i int) {
						chosen := i == selected
						index := rows[i]
						row := &r.rows[index]
						ui.Themed(t).Style(s.Background(s.Transparent)).Children(func() {
							ui.Box().Style(s.Columns(s.Tracks(tracks...))).Style(s.GapX(em(20)), s.Padding(em(12), em(14)), s.Align(s.Start)).Children(func() {
								ui.Column().Style(s.Gap(em(2))).Children(func() {
									ui.Text(fmt.Sprint(row.cue.Position+1)).Style(s.Font(monoFont), s.FontFeatures("tnum"), s.FontSize(em(captionSize)), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
									rowFaint(stamp(float64(row.cue.StartMs)/1000), chosen).Style(s.Font(monoFont), s.FontWeight(s.Weight(subtitleTimeWeight)), s.FontFeatures("tnum"), s.FontSize(em(captionSize)), s.NoWrap(true))
								})
								ui.Text(subtitle.SourceText(row.cue)).Style(s.FontSize(em(bodySize)), s.LineHeight(1.5), s.MinWidth(0))
								if existing := cueDisplayText(row.cue, 1); existing != "" {
									muted(existing).Selectable().Style(s.FontSize(em(bodySize)), s.LineHeight(1.5), s.MinWidth(0))
								} else {
									rowFaint(locales.RetranslateNoExisting(), chosen).Style(s.FontSize(em(captionSize)))
								}
								ui.Column().Style(s.Gap(em(6)), s.MinWidth(0)).Children(func() {
									if row.result != nil && row.result.text != "" {
										text := ui.Text(row.result.text).Selectable().Style(s.FontSize(em(bodySize)), s.LineHeight(1.5), s.MinWidth(0))
										if row.ignored {
											text.Style(s.TextColor(s.Palette.TextMuted))
										}
									} else {
										rowFaint(locales.RetranslatePending(), chosen).Style(s.FontSize(em(captionSize)))
									}
									if st := row.status(); st != "" {
										tone := pillNeutral
										switch {
										case row.applied:
											tone = pillSuccess
										case row.result != nil && !row.result.valid:
											tone = pillDanger
										case row.result != nil && !row.ignored && (!row.cue.Translated || row.result.text != row.cue.Text):
											tone = pillAccent
										}
										metaPill(st, tone)
									}
								})
								ui.Row().Style(s.Gap(em(8)), s.Justify(s.End), s.Align(s.Center)).Children(func() {
									switch {
									case row.applied:
									case row.ignored:
										lobeQuietButton(locales.RetranslateUnignore()).Disabled(a.workbenchBusy() || stale).OnClick(viewAction(func() { a.toggleRetranslationIgnore(index) }))
									case len(r.replacementEditsFor(index)) > 0:
										lobeQuietButton(locales.RetranslateIgnore()).Disabled(a.workbenchBusy() || stale).OnClick(viewAction(func() { a.toggleRetranslationIgnore(index) }))
										lobeButton(locales.RetranslateApplyOne()).Disabled(a.workbenchBusy() || stale).OnClick(viewAction(func() {
											r.selected = index
											a.acceptRetranslation(true)
										}))
									default:
										lobeButton(locales.RetranslateOne()).Disabled(a.workbenchBusy() || stale || noService).OnClick(viewAction(func() {
											r.selected = index
											a.startRetranslation(true)
										}))
									}
								})
							})
						})
					}).Style(s.Grow(1), s.MinHeight(0), s.Gap(em(2)), s.Padding(0, lane, 0, 0)).Label(locales.RetranslateList())
				})
				list.OnChange(viewAction(func() {
					if !(selected >= 0 && selected < len(rows)) {
						return
					}
					r.selected = rows[selected]
				}))
			})
			note := ""
			if r.selected >= 0 && r.selected < len(r.rows) {
				if result := r.rows[r.selected].result; result != nil && result.problems != "" {
					note = result.problems
				}
			}
			if r.errorText != "" {
				note = r.errorText
			}
			if stale {
				note = locales.RetranslateStale()
			}
			if note != "" {
				ui.Column().Style(s.Height(em(64)), s.NoShrink(true), s.Padding(em(12)), s.Background(modalInsetSurface()), s.Radius(em(8))).Children(func() {
					status := reviewReadOnlyText(locales.RetranslateChecks(), note).Style(s.Padding(0), s.FontSize(em(captionSize)), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted))
					if stale || r.errorText != "" {
						status.Style(s.TextColor(s.Palette.Danger))
					}
				})
			}
		})
	}, func() {
		if r.running {
			lobeButton(locales.ActionCancel()).OnClick(viewAction(a.cancelTranslation))
		} else {
			label := locales.RetranslateAgain()
			if r.hasResults() {
				label = locales.RetranslateRetry()
			}
			lobeButton(label).Tooltip(locales.RetranslateScope()).Disabled(a.workbenchBusy() || stale || r.config.Model == "" || r.config.Endpoint == "").OnClick(viewAction(func() { a.startRetranslation(false) }))
		}
		ui.Spacer()
		stylePrimaryDisabled(lobePrimaryButton(locales.RetranslateApply()), a.workbenchBusy() || len(r.replacementEdits(false)) == 0 || stale).OnClick(viewAction(func() { a.acceptRetranslation(false) }))
	})
}
