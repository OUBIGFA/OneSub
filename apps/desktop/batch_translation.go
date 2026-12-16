package main

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/importing"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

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
	for i := range a.translationItems {
		if a.translationItems[i].Status != batchDone && a.translationItems[i].Scope == "" {
			a.translationItems[i].Scope = uuid.NewString()
		}
	}
	a.saveQueue(q)
	items := slices.Clone(a.translationItems)
	t := a.toolset()
	a.runTranslation(continuing, locales.TranslationQueueTitle(), func(ctx context.Context) (func(), error) {
		for _, item := range items {
			if ctx.Err() != nil {
				break
			}
			if item.Status == batchDone || a.translationSkips.has(item.Source) {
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
		return func() {
			done, failed := queueCounts(a.translationItems)
			if failed > 0 {
				a.status = locales.TranslationQueueDoneWithFailures(strconv.Itoa(done), strconv.Itoa(failed), strconv.Itoa(len(a.translationItems)))
			} else {
				a.status = locales.TranslationQueueDoneAll(strconv.Itoa(done))
			}
		}, ctx.Err()
	})
}
