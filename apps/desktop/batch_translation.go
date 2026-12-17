package main

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/importing"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

// translationQueueFeed coordinates FIFO subtitle handoff into the running
// translation queue so recognized files can start translating immediately
// while later files queue behind them without races.
type translationQueueFeed struct {
	mu                   sync.Mutex
	pending              []batchItem
	autoTranslateStopped bool
}

func (f *translationQueueFeed) push(items ...batchItem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending = append(f.pending, items...)
}

func (f *translationQueueFeed) pop() (batchItem, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.pending) == 0 {
		return batchItem{}, false
	}
	item := f.pending[0]
	f.pending = f.pending[1:]
	return item, true
}

func (f *translationQueueFeed) hasPending() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.pending) > 0
}

func (f *translationQueueFeed) clear() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending = nil
}

func (f *translationQueueFeed) resetAutoStop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.autoTranslateStopped = false
}

func (f *translationQueueFeed) stopAuto() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.autoTranslateStopped = true
}

func (f *translationQueueFeed) isAutoStopped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.autoTranslateStopped
}

var subtitleExtensions = []string{"srt", "vtt", "ass", "ssa"}

func isSubtitleFile(path string) bool {
	return importing.Kind(path) == "subtitle"
}

func (a *NativeApp) translationQueue() fileQueue {
	return fileQueue{
		items: &a.translationItems, skips: &a.translationSkips, list: &a.translationList, sources: &a.settings.TranslationBatchSources, results: &a.settings.TranslationBatchResults,
		accepts: isSubtitleFile, running: locales.TranslationQueueRunning(), emptyIcon: "subtitles", empty: locales.TranslationQueueEmpty(),
		dropArea: locales.TranslationQueueDropArea(), label: locales.A11yTranslationQueue(), addLabel: locales.TranslationQueueAdd(), add: a.addTranslationFiles, start: a.startBatchTranslation,
		busy: func() bool { return a.translationRunning },
	}
}

func (a *NativeApp) translationQueueView(c *ui.Context) {
	a.fileQueueView(c, a.translationQueue())
}

func (a *NativeApp) addTranslationFiles() {
	if a.busy {
		return
	}
	a.run(locales.TranslationQueueAdd(), func(ctx context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.TranslationQueueAdd(), Multiple: true, Filters: []mygo.FileFilter{{Name: locales.TranslationQueueFilter(), Extensions: subtitleExtensions}}})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return func() { a.queueFiles(a.translationQueue(), paths) }, nil
	})
}

func (a *NativeApp) restoreTranslationQueue() {
	if a.restoreQueue(a.translationQueue()) {
		a.translationMode = 1
	}
}

func (a *NativeApp) pendingTranslationCount() int {
	done, _ := queueCounts(a.translationItems)
	return len(a.translationItems) - done
}

// startBatchTranslation translates every unfinished subtitle file of the
// queue, one file after another, with the settings frozen once. It spends
// nothing it does not need to:
//   - the service, key and rebuild phase are checked before any request;
//   - finished files are skipped;
//   - each file keeps its own cache scope, so a stopped or failed file
//     resumes and finished batches are not sent, nor paid for, again;
//   - the requests of a file are its own run under the request limit.
func (a *NativeApp) startBatchTranslation() {
	if a.translationRunning || a.pendingTranslationCount() == 0 {
		return
	}
	a.commitProviderModelInput()
	a.reloadTranslationProfiles()
	if strings.TrimSpace(a.settings.ProviderURL) == "" || strings.TrimSpace(a.settings.ProviderModel) == "" {
		a.settingsOpen, a.settingsTab = true, 2
		return
	}
	prefs := a.recognitionPreferences()
	if err := translationReady(prefs); err != nil {
		a.showError(locales.TranslationQueueTitle(), err.Error())
		return
	}
	q := a.translationQueue()
	continuing := resetUnfinished(a.translationItems)
	a.translationSkips.reset()
	var pending []batchItem
	for i := range a.translationItems {
		if a.translationItems[i].Status != batchDone {
			if a.translationItems[i].Scope == "" {
				a.translationItems[i].Scope = uuid.NewString()
			}
			pending = append(pending, a.translationItems[i])
		}
	}
	a.saveQueue(q)
	a.translationFeed.resetAutoStop()
	a.translationFeed.clear()
	a.translationFeed.push(pending...)
	a.startTranslationFeed(prefs, continuing)
}

// enqueueRecognizedForTranslation hands a newly recognized subtitle file to
// the translation queue. If translation is idle it starts immediately; if
// another file is already translating it waits in FIFO order behind it.
func (a *NativeApp) enqueueRecognizedForTranslation(path string, prefs settings.Settings) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	scope := uuid.NewString()
	idx := slices.IndexFunc(a.translationItems, func(item batchItem) bool {
		return strings.EqualFold(item.Source, path)
	})
	if idx >= 0 {
		if a.translationItems[idx].Status == batchRunning {
			return
		}
		a.translationItems[idx] = batchItem{Source: path, Status: batchWaiting, Scope: scope}
	} else {
		a.translationItems = append(a.translationItems, batchItem{Source: path, Status: batchWaiting, Scope: scope})
	}
	a.translationSkips.set(path, false)
	a.saveQueue(a.translationQueue())
	if a.translationFeed.isAutoStopped() {
		return
	}
	a.translationFeed.push(batchItem{Source: path, Scope: scope})
	if !a.translationRunning {
		a.startTranslationFeed(prefs, false)
	}
}

func (a *NativeApp) startTranslationFeed(prefs settings.Settings, continuing bool) {
	q := a.translationQueue()
	t := a.toolset()
	a.runTranslation(continuing, locales.TranslationQueueTitle(), func(ctx context.Context) (func(), error) {
		for {
			if ctx.Err() != nil {
				break
			}
			item, ok := a.translationFeed.pop()
			if !ok {
				break
			}
			if a.translationSkips.has(item.Source) {
				continue
			}
			a.updateQueueItem(q, item.Source, func(item *batchItem) { item.Status = batchRunning })
			reported := ""
			done, err := t.translateFile(ctx, prefs, fileTranslation{Source: item.Source, CacheScope: item.Scope, Observe: func(ev translator.Event) {
				if label := translationEventLabel(ev); label != reported {
					reported = label
					a.setQueueStage(q, item.Source, label)
				}
			}})
			cancelled := ctx.Err() != nil
			a.updateQueueItem(q, item.Source, func(item *batchItem) {
				item.Stage = ""
				switch {
				case cancelled:
					item.Status = batchCancelled
				case err != nil:
					item.Status, item.Error = batchFailed, err.Error()
				default:
					item.Status, item.Output = batchDone, done.Path
					a.lastOutput = done.Path
				}
			})
		}
		cancelled := ctx.Err() != nil
		return func() {
			if cancelled {
				a.translationFeed.stopAuto()
				a.translationFeed.clear()
				return
			}
			if a.translationFeed.hasPending() {
				a.startTranslationFeed(prefs, true)
				return
			}
			done, failed := queueCounts(a.translationItems)
			if failed > 0 {
				a.status = locales.TranslationQueueDoneWithFailures(strconv.Itoa(done), strconv.Itoa(failed), strconv.Itoa(len(a.translationItems)))
			} else {
				a.status = locales.TranslationQueueDoneAll(strconv.Itoa(done))
			}
		}, ctx.Err()
	})
}

// linkedTranslationStatus reports the companion translation queue state for a
// recognized media file whose output subtitle entered the translation queue.
func (a *NativeApp) linkedTranslationStatus(item batchItem) (string, pillTone, string) {
	if item.Status != batchDone || item.Output == "" {
		return "", pillNeutral, ""
	}
	idx := slices.IndexFunc(a.translationItems, func(ti batchItem) bool {
		return strings.EqualFold(ti.Source, item.Output)
	})
	if idx < 0 {
		return "", pillNeutral, ""
	}
	ti := a.translationItems[idx]
	switch ti.Status {
	case batchWaiting:
		return locales.BatchTranslationWaiting(), pillNeutral, ""
	case batchRunning:
		return locales.TranslationQueueRunning(), pillAccent, ti.Stage
	case batchDone:
		return locales.BatchTranslationDone(), pillSuccess, ti.Output
	case batchFailed:
		return locales.BatchTranslationFailed(), pillDanger, ti.Error
	case batchCancelled:
		return locales.BatchTranslationCancelled(), pillWarning, ""
	default:
		return "", pillNeutral, ""
	}
}
