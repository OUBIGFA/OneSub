package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A queue item owns only its source and result. Task options belong to the
// shared settings, never to a second batch-only configuration.
type batchStatus string

const (
	batchWaiting   batchStatus = "waiting"
	batchRunning   batchStatus = "running"
	batchDone      batchStatus = "done"
	batchFailed    batchStatus = "failed"
	batchCancelled batchStatus = "cancelled"
)

type batchItem struct {
	Source string
	Status batchStatus
	Stage  string
	Output string
	Error  string
	// Scope is the translation cache identity of a started item.
	Scope string
}

// fileQueue binds one list of input files to its persisted sources and
// results. Speech recognition and AI translation each own one.
type fileQueue struct {
	inputScope string
	items      *[]batchItem
	skips      *queueSkips
	list       *rowNavigation
	sources    *[]string
	results    *map[string]settings.QueueResult
	accepts    func(path string) bool
	running    string // the status label of a running item
	emptyIcon  string
	empty      string
	dropArea   string
	label      string
	addLabel   string
	add        func()
	start      func()
	// busy reports the queue's task slot in use.
	busy func() bool
	// secondaryStatus optionally reports a companion stage for a finished item
	// (such as the linked translation queue status for a recognized media file).
	secondaryStatus func(item batchItem) (label string, tone pillTone, detail string)
	// continueSecondary continues a failed or stopped companion stage in its
	// own task slot, which secondaryBusy reports in use.
	continueSecondary func()
	secondaryBusy     func() bool
}

// The same "added" text can belong to either queue. A later status from
// another operation must survive removal of these items.
type queueNotice struct {
	scope, text string
}

func (a *NativeApp) setQueueStatus(q fileQueue, message string) {
	a.status = message
	a.queueNotice = queueNotice{q.inputScope, message}
}

func (a *NativeApp) queueHasError(q fileQueue) bool {
	switch a.errorScope {
	case q.inputScope, q.addLabel:
		return true
	case locales.BatchRecognition(), locales.BatchRecognizeTranslate():
		return q.items == &a.batchItems
	case locales.TranslationQueueTitle():
		return q.items == &a.translationItems
	}
	return false
}

func (a *NativeApp) resetQueueMessages(q fileQueue) {
	if a.queueHasError(q) {
		a.clearError(a.errorScope)
	}
	a.clearQueueStatus(q)
}

func (a *NativeApp) clearQueueStatus(q fileQueue) {
	if a.queueNotice.scope == q.inputScope {
		if a.status == a.queueNotice.text {
			a.status = ""
		}
		a.queueNotice = queueNotice{}
	}
}

// queueSkips are the waiting files removed while their queue runs. The run
// reads them from its own goroutine before each file.
type queueSkips struct {
	mu      sync.Mutex
	sources map[string]bool
}

func (s *queueSkips) set(source string, skip bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sources == nil {
		s.sources = map[string]bool{}
	}
	if skip {
		s.sources[strings.ToLower(source)] = true
	} else {
		delete(s.sources, strings.ToLower(source))
	}
}

func (s *queueSkips) has(source string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sources[strings.ToLower(source)]
}

func (s *queueSkips) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sources = nil
}

func (a *NativeApp) fileQueueView(q fileQueue) {
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(em(12), em(panelPad), em(24), em(panelPad)), style.Gap(em(12))).Children(func() {
		ui.Row().Style(style.Gap(em(8)), style.Wrap(true), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			iconButton(q.addLabel, "folder-open").Disabled(q.busy()).OnClick(viewAction(q.add))
			done, failed := queueCounts(*q.items)
			// After a partly failed run, finished files can leave together;
			// the start button above then continues the rest.
			if done > 0 && done < len(*q.items) {
				lobeButton(locales.QueueClearDone(done)).Tooltip(locales.QueueClearDoneHint()).Disabled(q.busy()).OnClick(viewAction(func() { a.clearFinished(q) }))
			}
			lobeButton(locales.BatchRemove()).Disabled(q.busy() || len(*q.items) == 0 && !a.queueHasError(q)).OnClick(viewAction(func() { a.clearQueue(q) }))
			ui.Spacer()
			metaPill(locales.BatchProgress(strconv.Itoa(done+failed), strconv.Itoa(len(*q.items))), pillNeutral)
		})
		area := ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Background(studioColors().well), style.Radius(em(10)), style.Padding(em(4)), style.Overflow(style.Clip)).Label(q.dropArea)
		if !q.busy() {
			over := ui.NewSignal(false)
			area.OnFileDragOver(over.Set)
			area.Style(style.When(over, style.BorderWidth(1), style.BorderColor(style.Palette.Accent), style.Background(style.Palette.SurfaceHover)))
		}
		area.Children(func() {
			items := *q.items
			if len(items) == 0 {
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(em(12)), style.Padding(em(16))).Children(func() {
					ui.Icon(icons[q.emptyIcon]).Style(style.Width(em(28)), style.Height(em(28)), style.TextColor(style.Palette.TextMuted))
					muted(q.empty).Style(style.TextAlign(style.Center))
				})
				return
			}

			q.list.Label = func(i int) string {
				return filepath.Base(items[i].Source) + " " + queueStateLabel(items[i], q.running)
			}
			q.list.list(len(items), func(i int) {
				item := items[i]
				ui.Column().Style(style.Gap(em(4)), style.Padding(em(6), em(10))).Children(func() {
					ui.Row().Style(style.Gap(em(8)), style.Align(style.Center)).Children(func() {
						ui.Text(filepath.Base(item.Source)).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(item.Source)
						if item.Status == batchFailed || item.Status == batchCancelled {
							toolIcon(locales.QueueContinueFile(filepath.Base(item.Source)), "rotate-cw").Tooltip(locales.QueueContinueHint()).Disabled(q.busy()).OnClick(viewAction(q.start))
						} else if q.continueSecondary != nil {
							if _, tone, _ := q.secondaryStatus(item); tone == pillDanger || tone == pillWarning {
								toolIcon(locales.QueueContinueTranslation(filepath.Base(item.Source)), "rotate-cw").Tooltip(locales.QueueContinueHint()).Disabled(q.secondaryBusy()).OnClick(viewAction(q.continueSecondary))
							}
						}
						// A file the run has not reached yet can leave the queue.
						toolIcon(locales.BatchRemoveFile(filepath.Base(item.Source)), "eraser").Disabled(q.busy() && item.Status != batchWaiting).OnClick(viewAction(func() { a.removeQueueFile(q, item.Source) }))
					})
					ui.Row().Style(style.Gap(em(8)), style.Wrap(true), style.Align(style.Center)).Children(func() {
						tone := pillNeutral
						tip := item.Error
						switch item.Status {
						case batchFailed:
							tone = pillDanger
						case batchDone:
							tone = pillSuccess
							tip = item.Output
						case batchRunning:
							tone = pillAccent
						case batchCancelled:
							tone = pillWarning
						}
						metaPill(queueStateLabel(item, q.running), tone).Tooltip(tip)
						if item.Status == batchFailed && item.Error != "" {
							// The reason stays in sight on one line; the tooltip holds all of it.
							reason, _, _ := strings.Cut(item.Error, "\n")
							ui.Text(reason).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Danger), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(item.Error)
						}
						if item.Stage != "" {
							muted(item.Stage).Style(style.FontSize(em(captionSize))).Tooltip(item.Stage)
						}
						if q.secondaryStatus != nil {
							if secLabel, secTone, secDetail := q.secondaryStatus(item); secLabel != "" {
								metaPill(secLabel, secTone).Tooltip(secDetail)
								if secTone == pillDanger && secDetail != "" {
									reason, _, _ := strings.Cut(secDetail, "\n")
									ui.Text(reason).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Danger), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(secDetail)
								} else if secTone == pillAccent && secDetail != "" {
									muted(secDetail).Style(style.FontSize(em(captionSize))).Tooltip(secDetail)
								}
							}
						}
					})
				})
			}).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, scrollbarLane(), 0, 0)).Dividers(style.Rule{Width: 1, Color: style.Palette.Border}).Label(q.label)
		})
		area.OnFileDrop(func(paths []string) {
			defer refreshView()
			if len(paths) > 0 && !q.busy() {
				a.queueFiles(q, paths)
			}
		})
	})
}

func queueStateLabel(item batchItem, running string) string {
	switch item.Status {
	case batchRunning:
		return running
	case batchDone:
		return locales.BatchDone()
	case batchFailed:
		return locales.BatchFailed()
	case batchCancelled:
		return locales.StatusCancelled()
	default:
		return locales.BatchWaiting()
	}
}

func (q fileQueue) checkInput(path string) (string, string) {
	name := filepath.Base(path)
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", locales.ErrImportRead(name, err.Error())
	}
	info, err := os.Stat(absolute)
	if err != nil {
		if pathErr, ok := err.(*os.PathError); ok {
			err = pathErr.Err
		}
		return "", locales.ErrImportRead(name, err.Error())
	}
	if !info.Mode().IsRegular() {
		return "", name + " · " + locales.ErrImportFolder()
	}
	if !q.accepts(absolute) {
		return "", locales.ErrImportType(name)
	}
	return absolute, ""
}

func (a *NativeApp) queueFiles(q fileQueue, paths []string) {
	if q.busy() || len(paths) == 0 {
		return
	}
	added, rejected := 0, 0
	var firstProblem string
	for _, path := range paths {
		absolute, problem := q.checkInput(path)
		if problem != "" {
			if rejected == 0 {
				firstProblem = problem
			}
			rejected++
			continue
		}
		if slices.ContainsFunc(*q.items, func(item batchItem) bool { return strings.EqualFold(item.Source, absolute) }) {
			continue
		}
		*q.items = append(*q.items, batchItem{Source: absolute, Status: batchWaiting})
		added++
	}
	a.setQueueStatus(q, locales.BatchAdded(added, len(*q.items)))
	if rejected > 0 {
		if rejected > 1 {
			firstProblem = locales.BatchFilesRejected(rejected) + " · " + firstProblem
		}
		a.showError(q.inputScope, q.label+" · "+firstProblem)
	} else {
		a.clearError(q.inputScope, q.addLabel)
	}
	a.saveQueue(q)
}

// saveQueue keeps the sources and the outcome of every started item. A
// waiting item has no result to keep.
func (a *NativeApp) saveQueue(q fileQueue) {
	sources := make([]string, 0, len(*q.items))
	var results map[string]settings.QueueResult
	for _, item := range *q.items {
		sources = append(sources, item.Source)
		if item.Status == batchWaiting {
			continue
		}
		if results == nil {
			results = map[string]settings.QueueResult{}
		}
		results[item.Source] = settings.QueueResult{Status: string(item.Status), Output: item.Output, Error: item.Error, Scope: item.Scope}
	}
	*q.sources, *q.results = sources, results
	a.saveSettings()
}

// restoreQueue takes back the regular files with the same rules as a drop,
// then their outcomes. A finished item stays finished only while its output
// file exists; an item that was running when the app closed was stopped.
// Restoring a queue never starts a task.
func (a *NativeApp) restoreQueue(q fileQueue) bool {
	if len(*q.sources) == 0 {
		return false
	}
	results := *q.results
	a.queueFiles(q, *q.sources)
	for i := range *q.items {
		item := &(*q.items)[i]
		result, ok := results[item.Source]
		if !ok {
			continue
		}
		switch batchStatus(result.Status) {
		case batchDone:
			if info, err := os.Stat(result.Output); err == nil && info.Mode().IsRegular() {
				item.Status, item.Output = batchDone, result.Output
			}
		case batchFailed:
			item.Status, item.Error, item.Scope = batchFailed, result.Error, result.Scope
		case batchCancelled, batchRunning:
			item.Status, item.Scope = batchCancelled, result.Scope
		}
	}
	a.saveQueue(q)
	return len(*q.items) > 0
}

func (a *NativeApp) clearQueue(q fileQueue) {
	if q.busy() {
		return
	}
	a.resetQueueMessages(q)
	if len(*q.items) == 0 {
		return
	}
	previous := append([]batchItem(nil), *q.items...)
	*q.items = nil
	a.saveQueue(q)
	a.notifyUndo(locales.ToastBatchCleared(len(previous)), func() {
		if q.busy() {
			return
		}
		*q.items = previous
		a.saveQueue(q)
	})
}

// A count from the old list is stale after any removal. The queue's own
// errors stay until it is empty or the failed operation is retried.
func (a *NativeApp) afterQueueRemoval(q fileQueue) {
	if len(*q.items) == 0 {
		a.resetQueueMessages(q)
	} else {
		a.clearQueueStatus(q)
	}
	a.saveQueue(q)
}

// clearFinished keeps only the files that still need work, as one step
// that the toast can undo.
func (a *NativeApp) clearFinished(q fileQueue) {
	if q.busy() {
		return
	}
	previous := slices.Clone(*q.items)
	*q.items = slices.DeleteFunc(slices.Clone(previous), func(item batchItem) bool { return item.Status == batchDone })
	removed := len(previous) - len(*q.items)
	if removed == 0 {
		return
	}
	a.afterQueueRemoval(q)
	a.notifyUndo(locales.ToastQueueDoneCleared(removed), func() {
		if q.busy() {
			return
		}
		*q.items = previous
		a.saveQueue(q)
	})
}

// While a run goes on, only a waiting file can leave the queue.
func (a *NativeApp) removeQueueFile(q fileQueue, source string) {
	index := slices.IndexFunc(*q.items, func(item batchItem) bool { return item.Source == source })
	if index < 0 || q.busy() && (*q.items)[index].Status != batchWaiting {
		return
	}
	removed := (*q.items)[index]
	*q.items = slices.Delete(*q.items, index, index+1)
	q.skips.set(source, true)
	a.afterQueueRemoval(q)
	a.notifyUndo(locales.ToastBatchItemRemoved(filepath.Base(removed.Source)), func() {
		if q.busy() && removed.Status != batchWaiting || slices.ContainsFunc(*q.items, func(item batchItem) bool { return strings.EqualFold(item.Source, removed.Source) }) {
			return
		}
		q.skips.set(removed.Source, false)
		*q.items = slices.Insert(*q.items, min(index, len(*q.items)), removed)
		a.saveQueue(q)
	})
}

func queueCounts(items []batchItem) (done, failed int) {
	for _, item := range items {
		switch item.Status {
		case batchDone:
			done++
		case batchFailed:
			failed++
		}
	}
	return
}

// queueContinues reports stopped or failed files, which a run continues.
func queueContinues(items []batchItem) bool {
	return slices.ContainsFunc(items, func(item batchItem) bool { return item.Status == batchFailed || item.Status == batchCancelled })
}

// resetUnfinished prepares a run: finished items stay, the others wait
// again. It reports whether the run continues a stopped or failed one.
func resetUnfinished(items []batchItem) (continuing bool) {
	for i := range items {
		if items[i].Status != batchDone {
			continuing = continuing || items[i].Status == batchCancelled || items[i].Status == batchFailed
			items[i].Status = batchWaiting
			items[i].Stage, items[i].Error, items[i].Output = "", "", ""
		}
	}
	return continuing
}

// updateQueueItem changes an item on the UI thread and keeps a changed
// status, so a restart shows the outcome of every file that finished. Items
// are found by source: removing a waiting file moves the others.
func (a *NativeApp) updateQueueItem(q fileQueue, source string, change func(*batchItem)) {
	a.batchUpdate(func() {
		index := slices.IndexFunc(*q.items, func(item batchItem) bool { return strings.EqualFold(item.Source, source) })
		if index < 0 {
			return
		}
		before := (*q.items)[index].Status
		change(&(*q.items)[index])
		if (*q.items)[index].Status != before {
			a.saveQueue(q)
		}
	})
}

// setQueueStage shows the current step of the item with source.
func (a *NativeApp) setQueueStage(q fileQueue, source, label string) {
	a.batchUpdate(func() {
		for i := range *q.items {
			if strings.EqualFold((*q.items)[i].Source, source) {
				(*q.items)[i].Status = batchRunning
				(*q.items)[i].Stage = label
				break
			}
		}
	})
}

func (a *NativeApp) batchUpdate(change func()) {
	a.dispatchUI(change)
}
