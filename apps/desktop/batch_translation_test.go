package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// The translation queue takes subtitle files only, keeps them with their
// outcomes, and its files translate through the same engine, checks and
// publication as MCP. A stopped file that keeps its cache scope is not paid
// for again; a fresh scope asks the service again.
func TestTranslationQueueTranslatesFilesAndResumesFromCache(t *testing.T) {
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 2 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var payload struct{ Units []struct{ ID, Text string } }
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &payload); err != nil || len(payload.Units) != 1 {
			http.Error(w, "bad units", http.StatusBadRequest)
			return
		}
		answer, _ := json.Marshal(map[string]string{payload.Units[0].ID: "你好"})
		chunk, _ := json.Marshal(string(answer))
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", chunk)
	}))
	defer provider.Close()
	a := nativeForTest(t)
	a.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	folder := t.TempDir()
	lesson := filepath.Join(folder, "lesson.srt")
	if err := os.WriteFile(lesson, []byte("1\n00:00:00,100 --> 00:00:02,900\nHello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	media := filepath.Join(folder, "clip.mp4")
	if err := os.WriteFile(media, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	q := a.translationQueue()
	a.queueFiles(q, []string{lesson, media, lesson})
	if len(a.translationItems) != 1 || len(a.settings.TranslationBatchSources) != 1 {
		t.Fatal("the queue took a media file or the same subtitle twice", a.translationItems)
	}
	if !a.filesTargetTranslationQueue([]string{"a.srt", "b.vtt"}) || a.filesTargetTranslationQueue([]string{"a.srt"}) || a.filesTargetTranslationQueue([]string{"a.srt", "b.mp4"}) {
		t.Fatal("subtitle drops are routed wrongly")
	}
	prefs := settings.Default()
	prefs.ProviderURL, prefs.ProviderModel, prefs.OptimizeTimeline = provider.URL+"/v1", "protocol-test", false
	if err := translationReady(prefs); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tools := a.toolset()
	first, err := tools.translateFile(ctx, prefs, fileTranslation{Source: lesson, CacheScope: "item-1"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Path != filepath.Join(folder, "lesson-zh.srt") {
		t.Fatal("the translation was not published beside the source", first.Path)
	}
	if data, err := os.ReadFile(first.Path); err != nil || !strings.Contains(string(data), "你好") {
		t.Fatal("the translation did not reach the file", err, string(data))
	}
	again, err := tools.translateFile(ctx, prefs, fileTranslation{Source: lesson, CacheScope: "item-1"})
	if err != nil || requests.Load() != 1 || again.Resumed != 1 {
		t.Fatal("a resumed file paid again for finished batches", requests.Load(), again.Resumed, err)
	}
	if _, err = tools.translateFile(ctx, prefs, fileTranslation{Source: lesson, CacheScope: "item-2"}); err != nil || requests.Load() != 2 {
		t.Fatal("a new queue item reused another item's answers", requests.Load(), err)
	}
	a.updateQueueItem(q, lesson, func(item *batchItem) { item.Status, item.Output, item.Scope = batchDone, first.Path, "item-1" })
	loaded, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	restored := nativeForTest(t)
	restored.settings = loaded
	restored.restoreTranslationQueue()
	if len(restored.translationItems) != 1 || restored.translationItems[0].Status != batchDone || restored.translationMode != 1 || restored.pendingTranslationCount() != 0 {
		t.Fatal("the finished translation queue came back wrong", restored.translationItems)
	}
	prefs.ProviderURL = ""
	if err := translationReady(prefs); err == nil || err.Error() != locales.TranslationServiceUnconfigured() {
		t.Fatal("a queue without a service was not refused before any request", err)
	}
}

// The AI translation tab offers the same target switch as recognition. The
// queue shows each file's real outcome and its labels stay complete.
func TestTranslationQueuePanelShowsOutcomes(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			a := nativeForTest(t)
			a.workflowTab = 1
			dir := t.TempDir()
			var files []string
			for _, name := range []string{"one.srt", "two.vtt", "three.ass"} {
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte("1"), 0600); err != nil {
					t.Fatal(err)
				}
				files = append(files, path)
			}
			tt := settled(t, a.workflowPanel, 420, 760)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			if err := tt.Click(locales.RecognitionFileQueue()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.translationMode != 1 || !tt.HasText(locales.TranslationQueueEmpty()) || !tt.HasText(locales.TranslationQueueStart()) {
				t.Fatal("the translation queue is not shown", tt.Texts())
			}
			area, _ := tt.Find(locales.TranslationQueueDropArea())
			if !tt.DropFiles(ui.Point{X: area.X + area.W/2, Y: area.Y + 40}, files...) {
				t.Fatal("the queue did not accept dropped subtitles")
			}
			if len(a.translationItems) != 3 {
				t.Fatal("dropped subtitles did not enter the queue", a.translationItems)
			}
			a.translationItems[0].Status, a.translationItems[0].Output = batchDone, files[0]
			a.translationItems[1].Status = batchRunning
			a.translationItems[1].Stage = locales.TranslationProgress(3, 20)
			publishTestEdit(tt)
			tt.Frame()
			for _, text := range []string{locales.BatchDone(), locales.TranslationQueueRunning(), locales.BatchWaiting(), locales.TranslationProgress(3, 20)} {
				if !tt.HasText(text) {
					t.Fatalf("%s: %q is missing: %v", lang, text, tt.Texts())
				}
			}
			tt.Frame()
			tt.Frame()
			captureRedesign(t, tt, "translation-queue-"+lang)
		})
	}
}

// While a queue runs, a file it has not reached can leave the queue and the
// run skips it; the running and finished files stay.
func TestQueueRemovesWaitingFilesDuringARun(t *testing.T) {
	a := nativeForTest(t)
	q := a.translationQueue()
	a.translationItems = []batchItem{{Source: "done.srt", Status: batchDone}, {Source: "running.srt", Status: batchRunning}, {Source: "next.srt", Status: batchWaiting}}
	// The translation queue runs in the translation slot, beside other work.
	a.translationRunning = true
	a.removeQueueFile(q, "running.srt")
	a.removeQueueFile(q, "done.srt")
	if len(a.translationItems) != 3 {
		t.Fatal("a running queue lost a file it is working on or finished", a.translationItems)
	}
	a.removeQueueFile(q, "next.srt")
	if len(a.translationItems) != 2 || !a.translationSkips.has("NEXT.srt") {
		t.Fatal("a waiting file did not leave the running queue", a.translationItems)
	}
	a.updateQueueItem(q, "running.srt", func(item *batchItem) { item.Status = batchFailed })
	if a.translationItems[1].Status != batchFailed || !queueContinues(a.translationItems) {
		t.Fatal("an update found the wrong file after a removal", a.translationItems)
	}
}

// After a partly failed run, the finished files leave in one step and the
// start button continues the rest.
func TestQueueClearsFinishedFilesAndOffersToContinue(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			a := nativeForTest(t)
			a.workflowTab, a.translationMode = 1, 1
			a.translationItems = []batchItem{{Source: "a.srt", Status: batchDone, Output: "a-zh.srt"}, {Source: "b.srt", Status: batchFailed, Error: "limit"}, {Source: "c.srt", Status: batchDone, Output: "c-zh.srt"}}
			tt := settled(t, a.workflowPanel, 420, 760)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Advance(time.Second)
			for _, text := range []string{locales.TranslationQueueContinue(), locales.QueueClearDone(2)} {
				if !tt.HasText(text) {
					t.Fatalf("%q is missing: %v", text, tt.Texts())
				}
			}
			if _, ok := tt.Find(locales.QueueContinueFile("b.srt")); !ok {
				t.Fatal("the failed file has no continue action")
			}
			captureRedesign(t, tt, "queue-partly-failed-"+lang)
			if err := tt.Click(locales.QueueClearDone(2)); err != nil {
				t.Fatal(err)
			}
			if len(a.translationItems) != 1 || a.translationItems[0].Source != "b.srt" || len(a.settings.TranslationBatchSources) != 1 {
				t.Fatal("finished files did not leave", a.translationItems)
			}
		})
	}
}

// A queue file whose timeline another model rebuilt, and whose translation
// then failed, continues from the frozen subtitles: the rebuild model is not
// asked again, even after the user picks another translation model, and the
// checkpoint goes once the file is published.
func TestTranslationQueueContinuesWithoutRebuildingAgain(t *testing.T) {
	stream := func(w http.ResponseWriter, content string) {
		chunk, _ := json.Marshal(content)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", chunk)
	}
	var rebuilds, translations atomic.Int32
	rebuild := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rebuilds.Add(1)
		stream(w, "Hello there")
	}))
	defer rebuild.Close()
	var failing atomic.Bool
	failing.Store(true)
	translate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		translations.Add(1)
		if failing.Load() {
			http.Error(w, `{"error":{"message":"translation model is down"}}`, http.StatusBadRequest)
			return
		}
		var body struct {
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(r.Body).Decode(&body)
		var payload struct{ Units []struct{ ID, Text string } }
		if len(body.Messages) < 2 || json.Unmarshal([]byte(body.Messages[1].Content), &payload) != nil || len(payload.Units) != 1 {
			http.Error(w, `{"error":{"message":"bad units"}}`, http.StatusBadRequest)
			return
		}
		answer, _ := json.Marshal(map[string]string{payload.Units[0].ID: "你好"})
		stream(w, string(answer))
	}))
	defer translate.Close()
	a := nativeForTest(t)
	a.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	lesson := filepath.Join(t.TempDir(), "lesson.srt")
	if err := os.WriteFile(lesson, []byte("1\n00:00:00,100 --> 00:00:02,900\nHello there\n"), 0600); err != nil {
		t.Fatal(err)
	}
	prefs := settings.Default()
	prefs.Providers = []settings.Provider{{ID: "timing", URL: rebuild.URL + "/v1", API: "chat-completions"}, {ID: "words", URL: translate.URL + "/v1", API: "chat-completions"}}
	prefs.ActiveProvider, prefs.ProviderURL, prefs.ProviderAPI, prefs.ProviderModel = "words", translate.URL+"/v1", "chat-completions", "first-model"
	prefs.OptimizeTimeline, prefs.SplitRebuild, prefs.RebuildProvider, prefs.RebuildModel = true, true, "timing", "timing-model"
	tools := a.toolset()
	job := fileTranslation{Source: lesson, CacheScope: "item-rebuilt"}
	if _, err := tools.translateFile(context.Background(), prefs, job); err == nil || !strings.Contains(err.Error(), "translation model is down") {
		t.Fatal("the failing translation model did not fail the file", err)
	}
	asked := rebuilds.Load()
	if asked == 0 || translations.Load() == 0 {
		t.Fatal("the first run did not rebuild and then translate", asked, translations.Load())
	}
	failing.Store(false)
	prefs.ProviderModel = "second-model"
	done, err := tools.translateFile(context.Background(), prefs, job)
	if err != nil || rebuilds.Load() != asked {
		t.Fatal("continuing rebuilt the timeline again", err, rebuilds.Load(), asked)
	}
	if data, readErr := os.ReadFile(done.Path); readErr != nil || !strings.Contains(string(data), "你好") {
		t.Fatal("the continued file was not published", readErr)
	}
	if _, statErr := os.Stat(filepath.Join(a.dataRoot, "cache", "translation-resume", "item-rebuilt.json")); !os.IsNotExist(statErr) {
		t.Fatal("the checkpoint outlived the published file", statErr)
	}
}
