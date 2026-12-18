package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/importing"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *NativeApp) recognitionQueue() fileQueue {
	return fileQueue{
		items: &a.batchItems, skips: &a.batchSkips, list: &a.batchList, sources: &a.settings.BatchSources, results: &a.settings.BatchResults,
		accepts: func(path string) bool { kind := importing.Kind(path); return kind == "video" || kind == "audio" },
		running: locales.BatchRunning(), emptyIcon: "file-video", empty: locales.BatchEmpty(), dropArea: locales.BatchDropArea(),
		label: locales.A11yBatchList(), addLabel: locales.BatchAddFiles(), add: a.addBatchFiles, start: a.startBatchRecognition,
		busy: func() bool { return a.busy }, secondaryStatus: a.linkedTranslationStatus,
		continueSecondary: a.continueLinkedTranslations, secondaryBusy: func() bool { return a.translationRunning },
	}
}

// The queue is an input target inside speech recognition. Its list is also a
// native drop target, so one or many files can be added without opening a
// separate page or replacing the current workbench's media and subtitles.
func (a *NativeApp) batchRecognitionView(c *ui.Context) {
	a.fileQueueView(c, a.recognitionQueue())
}

func batchStateLabel(item batchItem) string {
	return queueStateLabel(item, locales.BatchRunning())
}

// acceptFiles is shared by native drops, file selection and launches. An
// explicit media/subtitle pair retains the normal import/association flow.
// Multiple media files instead become one queue, never successive overwrites.
func (a *NativeApp) acceptFiles(paths []string) {
	if a.busy || len(paths) == 0 {
		return
	}
	if a.filesTargetQueue(paths) {
		a.workflowTab, a.recognitionMode = 0, 1
		a.workflowScroll.Y = 0
		a.queueBatchFiles(paths)
		return
	}
	if a.filesTargetTranslationQueue(paths) {
		a.workflowTab, a.translationMode = 1, 1
		a.workflowScroll.Y = 0
		a.queueFiles(a.translationQueue(), paths)
		return
	}
	a.importPaths(paths)
}

func (a *NativeApp) filesTargetQueue(paths []string) bool {
	media := map[string]bool{}
	for _, path := range paths {
		kind := importing.Kind(path)
		if kind != "video" && kind != "audio" {
			return false
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return false
		}
		media[strings.ToLower(absolute)] = true
	}
	return len(media) > 1 || (len(media) > 0 && a.workflowTab == 0 && a.recognitionMode == 1)
}

// Subtitle files go to the translation queue while it is shown, or when
// several arrive with no media: one subtitle alone stays a normal import, and
// proofreading keeps its own import that assigns each file a language role.
func (a *NativeApp) filesTargetTranslationQueue(paths []string) bool {
	if a.proofreading {
		return false
	}
	for _, path := range paths {
		if !isSubtitleFile(path) {
			return false
		}
	}
	return len(paths) > 1 || (len(paths) > 0 && a.workflowTab == 1 && a.translationMode == 1)
}

func (a *NativeApp) addBatchFiles() {
	if a.busy {
		return
	}
	a.run(locales.BatchAddFiles(), func(ctx context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.BatchAddFiles(), Multiple: true, Filters: []mygo.FileFilter{{Name: locales.BatchMediaFilter(), Extensions: mediaExtensions()}}})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return func() { a.queueBatchFiles(paths) }, nil
	})
}

// The same extension registry serves imports, drops and the media picker.
func mediaExtensions() []string {
	extensions := []string{}
	for _, kind := range importing.Extensions {
		if kind != "srt" && kind != "vtt" && kind != "ass" && kind != "ssa" {
			extensions = append(extensions, kind)
		}
	}
	return extensions
}

func (a *NativeApp) queueBatchFiles(paths []string) {
	a.queueFiles(a.recognitionQueue(), paths)
}

func (a *NativeApp) saveBatchSources() {
	a.saveQueue(a.recognitionQueue())
}

// Restore only regular media files with their outcomes. Restoring a queue
// never starts recognition.
func (a *NativeApp) restoreBatchSources() {
	if a.restoreQueue(a.recognitionQueue()) {
		a.recognitionMode = 1
	}
}

func (a *NativeApp) clearBatchFiles() {
	a.clearQueue(a.recognitionQueue())
}

func (a *NativeApp) removeBatchFile(source string) {
	a.removeQueueFile(a.recognitionQueue(), source)
}

func (a *NativeApp) pendingBatchCount() int {
	done, _ := a.batchCounts()
	return len(a.batchItems) - done
}

func (a *NativeApp) batchCounts() (done, failed int) {
	return queueCounts(a.batchItems)
}

func (a *NativeApp) validateBatchRecognition(prefs settings.Settings, t toolset, scope string) bool {
	if prefs.RecognitionMode == recognitionRouted {
		if detector, err := models.ByID(models.LanguageDetector); err != nil {
			a.showError(scope, err.Error())
			return false
		} else if !detector.FilesPresent(t.modelPath(prefs, detector.ID)) {
			missing := &missingRouteModelError{Detector: true, Message: locales.ErrLanguageDetectorNeeded()}
			a.routePrompt = missing
			a.showError(scope, missing.Message)
			return false
		}
	} else if _, _, err := t.recognitionModels(prefs); err != nil {
		if err.Error() == locales.ErrModelsNeeded() {
			a.settingsOpen, a.settingsTab = true, 1
		}
		if isCohereConfigError(err) {
			a.maybeAutoExpandCohereSettings()
		}
		a.showError(scope, err.Error())
		return false
	}
	if _, _, err := prefs.CorrectionPhase(); err != nil {
		a.showError(scope, err.Error())
		return false
	}
	return true
}

// A batch uses the normal task owner, including cancellation and "quit when
// finished". The shared settings are frozen once for the entire queue. Copy
// ModelPaths too: a shallow settings copy would let a later folder edit change
// the models used by the remaining files.
func (a *NativeApp) startBatchRecognition() {
	if a.busy || a.pendingBatchCount() == 0 {
		return
	}
	a.runBatchRecognition(false)
}

// startBatchRecognitionWithTranslation validates both recognition and
// translation readiness upfront, then transcribes the queue and hands each
// finished subtitle immediately into the translation queue's independent slot.
// Translations of recognized files that failed or stopped continue too.
func (a *NativeApp) startBatchRecognitionWithTranslation() {
	if a.workbenchBusy() || (a.pendingBatchCount() == 0 && !a.linkedTranslationsContinue()) {
		return
	}
	prefs, ok := a.translationQueuePrefs(locales.BatchRecognizeTranslate())
	if !ok {
		return
	}
	if a.pendingBatchCount() == 0 {
		a.resumeLinkedTranslations(prefs)
		return
	}
	a.runBatchRecognition(true)
}

func (a *NativeApp) runBatchRecognition(translateAfter bool) {
	prefs, style, aspect := a.recognitionPreferences(), a.currentStyle, a.frameAspect
	t := a.toolset()
	scope := locales.BatchRecognition()
	if translateAfter {
		scope = locales.BatchRecognizeTranslate()
	}
	if !a.validateBatchRecognition(prefs, t, scope) {
		return
	}
	if translateAfter {
		a.translationFeed.resetAutoStop()
	}
	continuing := resetUnfinished(a.batchItems)
	a.batchSkips.reset()
	a.saveBatchSources()
	items := slices.Clone(a.batchItems)
	transcribe := a.transcribeBatchFile
	if a.batchTranscribe != nil {
		transcribe = a.batchTranscribe
	}
	a.runTimed(timingRecognition, continuing, scope, func(ctx context.Context) (func(), error) {
		t.verified = make(models.VerifiedFiles)
		defer t.verified.Close()
		var missingPrompt *missingRouteModelError
		cohereConfigFailed := false
		for _, item := range items {
			if ctx.Err() != nil {
				break
			}
			// A retry processes only unfinished files, not successful outputs.
			if item.Status == batchDone || a.batchSkips.has(item.Source) {
				continue
			}
			a.updateBatchItem(item.Source, func(item *batchItem) { item.Status = batchRunning })
			path, warning, err := transcribe(ctx, t, item.Source, prefs, style, aspect)
			// run releases its context before queued UI updates execute. Freeze
			// cancellation now so cleanup cannot relabel a published file.
			cancelled := ctx.Err() != nil
			if err != nil && !cancelled && isCohereConfigError(err) {
				cohereConfigFailed = true
			}
			if err != nil && !cancelled && missingPrompt == nil {
				var missing *missingRouteModelError
				if errors.As(err, &missing) {
					missingPrompt = missing
				}
			}
			a.updateBatchItem(item.Source, func(item *batchItem) {
				item.Stage = ""
				switch {
				case cancelled:
					item.Status = batchCancelled
				case err != nil:
					item.Status, item.Error = batchFailed, err.Error()
				default:
					// A correction that stopped early stays beside the result.
					item.Status, item.Output, item.Stage = batchDone, path, warning
					a.lastOutput = path
				}
			})
			if translateAfter && !cancelled && err == nil && path != "" {
				recognizedPath := path
				a.batchUpdate(func() { a.enqueueRecognizedForTranslation(recognizedPath, prefs) })
			}
		}
		return func() {
			if cohereConfigFailed {
				a.maybeAutoExpandCohereSettings()
			}
			if missingPrompt != nil {
				a.routePrompt = missingPrompt
			}
			done, failed := a.batchCounts()
			if failed > 0 {
				a.status = locales.BatchDoneWithFailures(strconv.Itoa(done), strconv.Itoa(failed), strconv.Itoa(len(a.batchItems)))
			} else {
				a.status = locales.BatchDoneAll(strconv.Itoa(done))
			}
		}, ctx.Err()
	})
	if translateAfter && a.busy {
		a.resumeLinkedTranslations(prefs)
	}
}

func (a *NativeApp) updateBatchItem(source string, change func(*batchItem)) {
	a.updateQueueItem(a.recognitionQueue(), source, change)
}

// The queue calls the same recognition and format/punctuation/style pipeline
// as the current file. The only published artifact is the requested subtitle;
// an empty RecognitionDir means beside each source, otherwise the chosen folder.
func (a *NativeApp) transcribeBatchFile(ctx context.Context, t toolset, source string, prefs settings.Settings, style styles.Style, aspect float64) (string, string, error) {
	step := func(s recognitionStep) {
		a.setQueueStage(a.recognitionQueue(), source, recognitionStepLabel(s))
	}
	recognized, err := t.recognizeDocument(ctx, prefs, source, step)
	if err != nil {
		return "", "", err
	}
	defer recognized.Cleanup()
	if _, err = t.keepSpeakerArtifact(recognized.Document); err != nil {
		return "", "", err
	}
	data, err := t.renderRecognition(ctx, recognized.Document, prefs, style, aspect)
	if err != nil {
		return "", "", err
	}
	if err = ctx.Err(); err != nil {
		return "", "", err
	}
	path, err := publishRecognition(source, prefs.RecognitionDir, prefs.RecognitionFormat, data)
	return path, recognized.Warning, err
}
