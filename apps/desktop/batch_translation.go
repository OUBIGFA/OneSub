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
		inputScope: "translation-input",
		items:      &a.translationItems, skips: &a.translationSkips, list: &a.translationList, sources: &a.settings.TranslationBatchSources, results: &a.settings.TranslationBatchResults,
		accepts: isSubtitleFile, running: locales.TranslationQueueRunning(), emptyIcon: "subtitles", empty: locales.TranslationQueueEmpty(),
		dropArea: locales.TranslationQueueDropArea(), label: locales.A11yTranslationQueue(), addLabel: locales.TranslationQueueAdd(), add: a.addTranslationFiles, start: a.startBatchTranslation,
		busy: func() bool { return a.translationRunning },
	}
}

func (a *NativeApp) translationQueueView() {
	a.fileQueueView(a.translationQueue())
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
	prefs, ok := a.translationQueuePrefs(locales.TranslationQueueTitle())
	if !ok {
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

// translationQueuePrefs freezes the settings of a queued translation after
// checking the service, model, key and rebuild phase once.
func (a *NativeApp) translationQueuePrefs(scope string) (settings.Settings, bool) {
	a.commitProviderModelInput()
	a.reloadTranslationProfiles()
	if strings.TrimSpace(a.settings.ProviderURL) == "" || strings.TrimSpace(a.settings.ProviderModel) == "" {
		a.settingsOpen, a.settingsTab = true, 2
		return settings.Settings{}, false
	}
	prefs := a.recognitionPreferences()
	if err := translationReady(prefs); err != nil {
		a.showTranslationSetupError(scope, err)
		return settings.Settings{}, false
	}
	a.clearError(scope)
	return prefs, true
}

// linkedTranslation is the translation queue index of a recognized file's
// subtitle, or -1.
func (a *NativeApp) linkedTranslation(item batchItem) int {
	if item.Status != batchDone || item.Output == "" {
		return -1
	}
	return slices.IndexFunc(a.translationItems, func(ti batchItem) bool {
		return strings.EqualFold(ti.Source, item.Output)
	})
}

// linkedTranslationsContinue reports a recognized file whose translation
// failed or stopped.
func (a *NativeApp) linkedTranslationsContinue() bool {
	return slices.ContainsFunc(a.batchItems, func(item batchItem) bool {
		i := a.linkedTranslation(item)
		return i >= 0 && (a.translationItems[i].Status == batchFailed || a.translationItems[i].Status == batchCancelled)
	})
}

// continueLinkedTranslations continues, from the recognition queue, the
// translations that failed or stopped there.
func (a *NativeApp) continueLinkedTranslations() {
	if a.translationRunning || !a.linkedTranslationsContinue() {
		return
	}
	if prefs, ok := a.translationQueuePrefs(locales.BatchRecognizeTranslate()); ok {
		a.resumeLinkedTranslations(prefs)
	}
}

// resumeLinkedTranslations sends the failed or stopped translations of
// recognized files back to the translation slot. Each keeps its cache scope,
// so it resumes from its checkpoint and finished batches are not paid for
// again.
func (a *NativeApp) resumeLinkedTranslations(prefs settings.Settings) {
	var resumed []batchItem
	for _, item := range a.batchItems {
		i := a.linkedTranslation(item)
		if i < 0 || (a.translationItems[i].Status != batchFailed && a.translationItems[i].Status != batchCancelled) {
			continue
		}
		ti := &a.translationItems[i]
		ti.Status, ti.Stage, ti.Error, ti.Output = batchWaiting, "", "", ""
		if ti.Scope == "" {
			ti.Scope = uuid.NewString()
		}
		a.translationSkips.set(ti.Source, false)
		resumed = append(resumed, batchItem{Source: ti.Source, Scope: ti.Scope})
	}
	if len(resumed) == 0 {
		return
	}
	a.clearError(locales.BatchRecognizeTranslate())
	a.saveQueue(a.translationQueue())
	a.translationFeed.resetAutoStop()
	a.translationFeed.push(resumed...)
	if !a.translationRunning {
		a.startTranslationFeed(prefs, true)
	}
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
	a.resetQueueMessages(q)
	t := a.toolset()
	a.runTranslation(continuing, locales.TranslationQueueTitle(), func(ctx context.Context) (func(), error) {
		client, err := prefs.NetworkProxy.HTTPClient(0)
		if err != nil {
			return nil, err
		}
		defer client.CloseIdleConnections()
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
			done, err := t.translateFile(ctx, prefs, fileTranslation{Source: item.Source, CacheScope: item.Scope, Client: client, Observe: func(ev translator.Event) {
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
				a.setQueueStatus(q, locales.TranslationQueueDoneWithFailures(strconv.Itoa(done), strconv.Itoa(failed), strconv.Itoa(len(a.translationItems))))
			} else {
				a.setQueueStatus(q, locales.TranslationQueueDoneAll(strconv.Itoa(done)))
			}
		}, ctx.Err()
	})
}

// linkedTranslationStatus reports the companion translation queue state for a
// recognized media file whose output subtitle entered the translation queue.
func (a *NativeApp) linkedTranslationStatus(item batchItem) (string, pillTone, string) {
	idx := a.linkedTranslation(item)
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
