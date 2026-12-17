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
	items     *[]batchItem
	skips     *queueSkips
	list      *ui.ListState
	sources   *[]string
	results   *map[string]settings.QueueResult
	accepts   func(path string) bool
	running   string // the status label of a running item
	emptyIcon string
	empty     string
	dropArea  string
	label     string
	addLabel  string
	add       func()
	start     func()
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

func (a *NativeApp) fileQueueView(c *ui.Context, q fileQueue) {
	ui.Column(c).Grow(1).MinHeight(0).Padding(em(c, 12), em(c, panelPad), em(c, 24), em(c, panelPad)).Gap(em(c, 12)).Children(func() {
		ui.Row(c).Gap(em(c, 8)).Wrap().AlignItems(ui.Center).Shrink(0).Children(func() {
			iconButton(c, q.addLabel, "folder-open").Disabled(q.busy()).OnClick(q.add)
			done, failed := queueCounts(*q.items)
			// After a partly failed run, finished files can leave together;
			// the start button above then continues the rest.
			if done > 0 && done < len(*q.items) {
				lobeButton(c, locales.QueueClearDone(done)).Tooltip(locales.QueueClearDoneHint()).Disabled(q.busy()).OnClick(func() { a.clearFinished(q) })
			}
			lobeButton(c, locales.BatchRemove()).Disabled(q.busy() || len(*q.items) == 0).OnClick(func() { a.clearQueue(q) })
			ui.Spacer(c)
			metaPill(c, locales.BatchProgress(strconv.Itoa(done+failed), strconv.Itoa(len(*q.items))), pillNeutral)
		})
		area := ui.Column(c).Grow(1).MinHeight(0).Background(studioColors(c).well).Radius(em(c, 10)).Padding(em(c, 4)).Clip().Label(q.dropArea)
		if area.FileDragOver() && !q.busy() {
			area.Border(1, c.Theme().Accent).Background(c.Theme().SurfaceHover)
		}
		area.Children(func() {
			items := *q.items
			if len(items) == 0 {
				ui.Column(c).Fill().Center().Gap(em(c, 12)).Padding(em(c, 16)).Children(func() {
					ui.Icon(c, icons[q.emptyIcon]).Size(em(c, 28), em(c, 28)).TextColor(c.Theme().TextMuted)
					muted(c, q.empty).TextAlign(ui.Center)
				})
				return
			}
			q.list.Key = func(i int) any { return items[i].Source }
			q.list.Label = func(i int) string {
				return filepath.Base(items[i].Source) + " " + queueStateLabel(items[i], q.running)
			}
			ui.List(c, q.list, len(items), func(i int) {
				item := items[i]
				ui.Column(c).Gap(em(c, 4)).Padding(em(c, 6), em(c, 10)).Children(func() {
					ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
						ui.Text(c, filepath.Base(item.Source)).SingleLine().Tooltip(item.Source).Grow(1).MinWidth(0)
						if item.Status == batchFailed || item.Status == batchCancelled {
							toolIcon(c, locales.QueueContinueFile(filepath.Base(item.Source)), "rotate-cw").Tooltip(locales.QueueContinueHint()).Disabled(q.busy()).OnClick(q.start)
						} else if q.continueSecondary != nil {
							if _, tone, _ := q.secondaryStatus(item); tone == pillDanger || tone == pillWarning {
								toolIcon(c, locales.QueueContinueTranslation(filepath.Base(item.Source)), "rotate-cw").Tooltip(locales.QueueContinueHint()).Disabled(q.secondaryBusy()).OnClick(q.continueSecondary)
							}
						}
						// A file the run has not reached yet can leave the queue.
						toolIcon(c, locales.BatchRemoveFile(filepath.Base(item.Source)), "eraser").Disabled(q.busy() && item.Status != batchWaiting).OnClick(func() { a.removeQueueFile(q, item.Source) })
					})
					ui.Row(c).Gap(em(c, 8)).Wrap().AlignItems(ui.Center).Children(func() {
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
						metaPill(c, queueStateLabel(item, q.running), tone).Tooltip(tip)
						if item.Status == batchFailed && item.Error != "" {
							// The reason stays in sight on one line; the tooltip holds all of it.
							reason, _, _ := strings.Cut(item.Error, "\n")
							ui.Text(c, reason).FontSize(em(c, captionSize)).TextColor(c.Theme().Danger).SingleLine().Grow(1).MinWidth(0).Tooltip(item.Error)
						}
						if item.Stage != "" {
							muted(c, item.Stage).FontSize(em(c, captionSize)).Tooltip(item.Stage)
						}
						if q.secondaryStatus != nil {
							if secLabel, secTone, secDetail := q.secondaryStatus(item); secLabel != "" {
								metaPill(c, secLabel, secTone).Tooltip(secDetail)
								if secTone == pillDanger && secDetail != "" {
									reason, _, _ := strings.Cut(secDetail, "\n")
									ui.Text(c, reason).FontSize(em(c, captionSize)).TextColor(c.Theme().Danger).SingleLine().Grow(1).MinWidth(0).Tooltip(secDetail)
								} else if secTone == pillAccent && secDetail != "" {
									muted(c, secDetail).FontSize(em(c, captionSize)).Tooltip(secDetail)
								}
							}
						}
					})
				})
			}).Fill().Padding(0, scrollbarLane(c), 0, 0).Dividers(1, c.Theme().Border).Label(q.label)
		})
		if paths := area.DroppedFiles(); len(paths) > 0 && !q.busy() {
			a.queueFiles(q, paths)
		}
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

func (a *NativeApp) queueFiles(q fileQueue, paths []string) {
	if q.busy() {
		return
	}
	added, rejected := 0, 0
	for _, path := range paths {
		absolute, err := filepath.Abs(path)
		if err != nil || !q.accepts(absolute) {
			rejected++
			continue
		}
		if info, err := os.Stat(absolute); err != nil || !info.Mode().IsRegular() {
			rejected++
			continue
		}
		if slices.ContainsFunc(*q.items, func(item batchItem) bool { return strings.EqualFold(item.Source, absolute) }) {
			continue
		}
		*q.items = append(*q.items, batchItem{Source: absolute, Status: batchWaiting})
		added++
	}
	a.saveQueue(q)
	a.status = locales.BatchAdded(added, len(*q.items))
	if rejected > 0 {
		a.showError("batch-input", locales.BatchFilesRejected(rejected))
	} else {
		a.clearError("batch-input")
	}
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
	if q.busy() || len(*q.items) == 0 {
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

// removeQueueFile takes a file out of the queue. While a run goes on, only
// a waiting file leaves, and the run skips it; undo puts it back to wait.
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
	a.saveQueue(q)
	a.notifyUndo(locales.ToastQueueDoneCleared(removed), func() {
		if q.busy() {
			return
		}
		*q.items = previous
		a.saveQueue(q)
	})
}

func (a *NativeApp) removeQueueFile(q fileQueue, source string) {
	index := slices.IndexFunc(*q.items, func(item batchItem) bool { return item.Source == source })
	if index < 0 || q.busy() && (*q.items)[index].Status != batchWaiting {
		return
	}
	removed := (*q.items)[index]
	*q.items = slices.Delete(*q.items, index, index+1)
	q.skips.set(source, true)
	a.saveQueue(q)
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
