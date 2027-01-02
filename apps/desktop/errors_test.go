package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

func TestQueueErrorRecovery(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			for _, ext := range []string{".mp4", ".srt"} {
				t.Run(lang+ext, func(t *testing.T) {
					a := nativeForTest(t)
					q := a.recognitionQueue()
					if ext == ".srt" {
						q = a.translationQueue()
					}
					file := filepath.Join(a.dataRoot, "valid"+ext)
					missing := filepath.Join(a.dataRoot, "gone"+ext)
					if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
						t.Fatal(err)
					}
					*q.sources = []string{missing, file}
					if !a.restoreQueue(q) || len(*q.items) != 1 || a.errorText == "" {
						t.Fatal("expected one restored file and one rejection")
					}
					rejected := a.errorText
					a.clearQueue(q)
					if a.errorText != "" || a.status != "" || len(*q.sources) != 0 {
						t.Fatalf("cleared queue still reported %q / %q", a.errorText, a.status)
					}
					if !strings.Contains(rejected, q.label) || !strings.Contains(rejected, filepath.Base(missing)) {
						t.Fatal("rejection did not identify the queue and file", rejected)
					}
					a.queueFiles(q, []string{file, missing})
					a.removeQueueFile(q, file)
					if a.errorText != "" {
						t.Fatal("removing the last item kept the warning", a.errorText)
					}
					a.queueFiles(q, []string{missing})
					if a.errorText == "" {
						t.Fatal("an explicitly rejected file needs a reason")
					}
					tt := settled(t, func() { a.fileQueueView(q) }, 480, 420)
					if err := tt.Click(locales.BatchRemove()); err != nil || a.errorText != "" {
						t.Fatal("cannot dismiss an all-rejected selection", err, a.errorText)
					}
					a.queueFiles(q, []string{missing})
					a.queueFiles(q, []string{file})
					if a.errorText != "" {
						t.Fatal("successful input retry kept a warning", a.errorText)
					}
					a.settingsError = true
					a.clearQueue(q)
					if a.errorScope != "settings" {
						t.Fatal("clearing a queue hid a persistence failure")
					}
				})
			}
		})
	}
}

func TestQueueErrorsStayWithTheirOperation(t *testing.T) {
	a := nativeForTest(t)
	file := filepath.Join(a.dataRoot, "ok.srt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	a.queueBatchFiles([]string{file})
	warning := a.errorText
	if !strings.Contains(warning, locales.ErrImportType(filepath.Base(file))) {
		t.Fatal("unsupported queue input did not explain the file type", warning)
	}
	a.queueFiles(a.translationQueue(), []string{file})
	a.clearQueue(a.translationQueue())
	if warning == "" || a.errorText != warning {
		t.Fatal("the other queue dismissed the rejection", warning, a.errorText)
	}
	a.clearBatchFiles()
	if a.errorText != "" {
		t.Fatal("an empty queue kept its input error")
	}
	a.queueBatchFiles([]string{a.dataRoot, file})
	if !strings.Contains(a.errorText, locales.ErrImportFolder()) || !strings.Contains(a.errorText, locales.BatchFilesRejected(2)) {
		t.Fatal("mixed rejection lost the count or the first cause", a.errorText)
	}
	a.status = "another task"
	a.clearBatchFiles()
	if a.status != "another task" {
		t.Fatal("clearing the queue hid a newer status")
	}
	a.batchItems = []batchItem{{Source: "a.mp4", Status: batchWaiting}}
	a.showError(locales.BatchRecognizeTranslate(), "invalid service")
	a.clearBatchFiles()
	if a.errorText != "" {
		t.Fatal("a queue validation error survived clearing its inputs")
	}
	a.finishTranslation(locales.TranslationQueueTitle(), nil, errors.New("network"))
	a.clearQueue(a.translationQueue())
	if a.errorText != "" || a.status != "" || a.errorFromTask {
		t.Fatal("failed task status survived clearing the queue", a.errorText, a.status)
	}
	q := a.recognitionQueue()
	a.batchItems = []batchItem{{Source: "a.mp4", Status: batchFailed}, {Source: "b.mp4", Status: batchDone}}
	a.setQueueStatus(q, locales.BatchDoneWithFailures("1", "1", "2"))
	a.removeBatchFile("a.mp4")
	if a.status != "" {
		t.Fatal("failure summary survived removal of the failed item", a.status)
	}
	a.queueBatchFiles([]string{file})
	a.busy = true
	a.clearQueue(q)
	if a.errorText == "" || len(a.batchItems) != 1 {
		t.Fatal("a blocked clear changed the queue or its error")
	}
	a.busy = false
	a.clearFinished(q)
	if a.errorText != "" || len(a.batchItems) != 0 {
		t.Fatal("clearing all completed items kept the warning")
	}
}

func TestValidationErrorRechecksAfterCorrections(t *testing.T) {
	a := nativeForTest(t)
	a.settings.RecognitionMode, a.settings.AsrModel, a.settings.Language = recognitionManual, models.FallbackModel, languageAuto
	a.settings.ModelPaths = map[string]string{models.FallbackModel: stageDummyModel(t, models.FallbackModel)}
	a.settings.VocalModel = "htdemucs_ft"
	a.settings.VocalSeparation, a.settings.CorrectRecognition = true, true
	a.batchItems = []batchItem{{Source: "test.mp4", Status: batchWaiting}}
	a.startBatchRecognition()
	if a.errorText != locales.ErrVocalSeparationEngine() || a.busy {
		t.Fatal("invalid recognition options must block the run", a.errorText)
	}
	a.settings.VocalSeparation = false
	a.saveSettings()
	if a.errorText != locales.CorrectionUnset() {
		t.Fatal("fixing one option should show the remaining problem", a.errorText)
	}
	a.settings.CorrectRecognition = false
	a.saveSettings()
	if a.errorText != "" || a.busy || a.batchItems[0].Status != batchWaiting {
		t.Fatal("fixing the settings should clear the error without starting work", a.errorText)
	}
	a.settings.ProviderURL, a.settings.ProviderModel = "http://127.0.0.1:1/v1", "test"
	a.settings.OptimizeTimeline, a.settings.SplitRebuild = true, true
	if _, ok := a.translationQueuePrefs(locales.TranslationQueueTitle()); ok || a.errorText == "" {
		t.Fatal("missing rebuild model did not stop queue validation")
	}
	a.settings.SplitRebuild = false
	a.saveSettings()
	if a.errorText != "" || a.translationRunning {
		t.Fatal("fixing the translation setup did not clear the error", a.errorText)
	}
}

func TestCorrectingSubtitleClearsComposeAndSaveErrors(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "bad", Text: "Text\U0004e7fd", EndMs: 5000})
	a.snapshot.Manifest.MediaPath = "sample.mp4"
	a.startCompose(false)
	if a.errorText == "" {
		t.Fatal("expected a blocking subtitle error")
	}
	a.draft = "Corrected"
	a.changed(time.Now())
	if !a.commitEdit(true) || a.errorText != "" || a.composeRunning {
		t.Fatal("correcting the subtitle should clear its export error", a.errorText)
	}
	a.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	a.savedPath[0] = filepath.Join(t.TempDir(), "original.srt")
	a.showError("recognition-save", "write failed")
	apply, err := a.saveTracksWork([]int{0}, false, nil)(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a.finishTask(locales.TaskSaveSubtitles(), apply, nil)
	if a.errorText != "" || a.unsaved[0] {
		t.Fatal("saving the original track left a recognition write error", a.errorText)
	}
}

func TestWorkbenchErrorRecovery(t *testing.T) {
	a := nativeForTest(t)
	for _, scope := range []string{"project-save", "structure", "correction", "translation-recovery", "monitor", locales.ActionRecognize(), locales.ActionTranslate()} {
		a.showError(scope, "old project")
		a.clearWorkbench()
		if a.errorText != "" {
			t.Fatal("clearing workbench retained", scope)
		}
	}
	a.showError("provider-key", "cannot read key")
	a.clearWorkbench()
	if a.errorText == "" {
		t.Fatal("clearing workbench hid a provider error")
	}
	a.settings.ComposeBySize = true
	a.settings.SizeExport.Value = "invalid"
	a.startCompose(false)
	if a.errorText == "" {
		t.Fatal("invalid size was accepted")
	}
	a.saveSettings()
	if a.errorText == "" {
		t.Fatal("saving unchanged options dismissed invalid size")
	}
	a.settings.SizeExport.Value = "50"
	a.saveSettings()
	if a.errorText != "" {
		t.Fatal("fixed export size kept its error", a.errorText)
	}
}

// A failed task's message describes a finished attempt: starting the next
// task clears it, while an unrelated configuration error stays.
func TestTaskErrorClearsWhenTheNextTaskStarts(t *testing.T) {
	a := nativeForTest(t)
	a.finishTask(locales.ActionTranslate(), nil, errors.New("HTTP 503"))
	if a.errorText == "" || !a.errorFromTask {
		t.Fatalf("failure not shown: %q", a.errorText)
	}
	a.clearTaskError()
	if a.errorText != "" {
		t.Fatalf("stale task failure kept beside the next run: %q", a.errorText)
	}
	a.showError("settings", "settings unreadable")
	a.clearTaskError()
	if a.errorText != "settings unreadable" {
		t.Fatal("a configuration error must stay until its own success")
	}
}

// A retry note leaves as soon as the service answers again, with any sign
// of progress, not only with finished lines.
func TestTranslationRetryNoteClearsOnProgress(t *testing.T) {
	l := &translationLive{texts: map[int]string{}, final: map[int]bool{}}
	l.apply(translator.Event{Stage: "translate", Total: 4})
	l.apply(translator.Event{Stage: "translate", Total: 4, Retry: "HTTP 503"})
	if l.retry == "" {
		t.Fatal("retry note not shown")
	}
	l.apply(translator.Event{Stage: "translate", Total: 4, Thinking: "…"})
	if l.retry != "" {
		t.Fatalf("retry note kept after the service answered: %q", l.retry)
	}
	l.apply(translator.Event{Stage: "translate", Total: 4, Retry: "HTTP 503"})
	l.apply(translator.Event{Stage: "translate", Done: 1, Total: 4})
	if l.retry != "" {
		t.Fatal("retry note kept after progress")
	}
}

func TestWorkflowAutosavesAfterConsecutiveEdits(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "1", StartMs: 0, EndMs: 1000, Text: "Hello"})
	a.initProduction()
	p := &a.production
	tt := settled(t, a.autosaveWorkflow, 900, 640)
	before := p.revision
	for _, edit := range []func(){
		func() { p.node("cut").FPS = 24 },
		func() { p.node("script").Text = "New script" },
		func() { p.add("text") },
		func() { p.graph.Targets = []string{"cut", "dub"} },
	} {
		edit()
		publishTestEdit(tt)
		tt.Frame()
	}
	want := string(a.workflowJSON())
	tt.Advance(2 * time.Second)
	tt.Frame()
	rev, raw, err := a.store.Workflow(0)
	if err != nil || rev != before+1 || string(raw) != want {
		t.Fatalf("edits not saved together after idle: revision %d -> %d, error %v", before, rev, err)
	}
}

// The studio's graph reaches the project once it changes, and a copy saved
// as another project keeps it with a new identity.
func TestProjectKeepsTheStudioGraph(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "1", StartMs: 0, EndMs: 1000, Text: "Hello"})
	a.initProduction()
	p := &a.production
	p.node("cut").Look, p.node("cut").FPS = "film", 24
	if err := a.flushWorkflow(); err != nil {
		t.Fatal(err)
	}
	rev, raw, err := a.store.Workflow(0)
	if err != nil || rev != 1 || !strings.Contains(string(raw), `"look":"film"`) {
		t.Fatalf("graph not saved: %d %s %v", rev, raw, err)
	}
	if err = a.flushWorkflow(); err != nil || p.revision != 1 {
		t.Fatalf("unchanged graph written again: %d %v", p.revision, err)
	}
	copyPath := filepath.Join(t.TempDir(), "Copy.onesub")
	if err = a.store.SaveAs(copyPath, "Copy"); err != nil {
		t.Fatal(err)
	}
	m, err := project.ReadManifest(copyPath)
	if err != nil || m.Name != "Copy" || m.ID == a.snapshot.Manifest.ID {
		t.Fatalf("copy identity: %+v %v", m, err)
	}
	copied, err := project.Open(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()
	_, raw, err = copied.Workflow(0)
	if err != nil || !strings.Contains(string(raw), `"fps":24`) {
		t.Fatalf("copy lost the graph: %s %v", raw, err)
	}
	state, err := copied.Snapshot()
	if err != nil || len(state.Document.Cues) != 1 {
		t.Fatalf("copy lost the subtitles: %v", err)
	}
}
