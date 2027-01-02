package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// The recognition queue takes media files, keeps one copy of each, and
// leaves what it was given when the app restarts.
func TestBatchQueueKeepsFilesOnceAndSurvivesRestart(t *testing.T) {
	a := nativeForTest(t)
	folder := t.TempDir()
	first := filepath.Join(folder, "a.mp4")
	second := filepath.Join(folder, "b.mkv")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a.queueBatchFiles([]string{first, second, first})
	if len(a.batchItems) != 2 {
		t.Fatal("the queue took the same file twice", a.batchItems)
	}
	if a.batchItems[0].Status != batchWaiting {
		t.Fatal("a queued file is not waiting", a.batchItems[0])
	}
	// The queue is kept in the settings, so it is there after a restart.
	if len(a.settings.BatchSources) != 2 {
		t.Fatal("the queue was not kept", a.settings.BatchSources)
	}
	loaded, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.BatchSources) != 2 {
		t.Fatal("the queue was not saved", loaded.BatchSources)
	}
	// A file that is gone is not offered again.
	if err = os.Remove(second); err != nil {
		t.Fatal(err)
	}
	restored := nativeForTest(t)
	restored.settings = loaded
	restored.restoreBatchSources()
	if len(restored.batchItems) != 1 || restored.batchItems[0].Source != first {
		t.Fatal("the queue came back wrong", restored.batchItems)
	}
}

// A queue that finished part of its files before the app closed shows each
// file's real outcome after a restart, not "Waiting" for all of them.
func TestBatchQueueRestoresOutcomesAfterRestart(t *testing.T) {
	a := nativeForTest(t)
	folder := t.TempDir()
	var sources []string
	for _, name := range []string{"a.mp4", "b.mp4", "c.mp4", "d.mp4", "e.mp4", "f.mp4"} {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		sources = append(sources, path)
	}
	output := filepath.Join(folder, "a.srt")
	if err := os.WriteFile(output, []byte("1"), 0600); err != nil {
		t.Fatal(err)
	}
	a.queueBatchFiles(sources)
	a.updateBatchItem(sources[0], func(item *batchItem) { item.Status, item.Output = batchDone, output })
	a.updateBatchItem(sources[1], func(item *batchItem) { item.Status, item.Error = batchFailed, "no speech" })
	a.updateBatchItem(sources[2], func(item *batchItem) { item.Status = batchRunning })
	a.updateBatchItem(sources[3], func(item *batchItem) { item.Status, item.Output = batchDone, filepath.Join(folder, "gone.srt") })
	a.updateBatchItem(sources[4], func(item *batchItem) { item.Status = batchCancelled })
	loaded, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	restored := nativeForTest(t)
	restored.settings = loaded
	restored.restoreBatchSources()
	want := []batchStatus{batchDone, batchFailed, batchCancelled, batchWaiting, batchCancelled, batchWaiting}
	if len(restored.batchItems) != len(want) {
		t.Fatal("the queue came back wrong", restored.batchItems)
	}
	for i, status := range want {
		if restored.batchItems[i].Status != status {
			t.Fatalf("item %d is %s, want %s", i, restored.batchItems[i].Status, status)
		}
	}
	if restored.batchItems[0].Output != output || restored.batchItems[1].Error != "no speech" {
		t.Fatal("the outcome details were lost", restored.batchItems)
	}
	if done, failed := restored.batchCounts(); done != 1 || failed != 1 || restored.pendingBatchCount() != 5 {
		t.Fatal("the counts do not match the outcomes", done, failed)
	}
}

// The batch transcribes a file and publishes only its subtitle beside it:
// the media folder keeps nothing but the requested subtitle file.
func TestBatchPublishesOnlyTheSubtitle(t *testing.T) {
	folder := t.TempDir()
	source := filepath.Join(folder, "clip.mp4")
	if err := os.WriteFile(source, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	path, err := publishRecognition(source, "", "srt", []byte("1\n00:00:00,000 --> 00:00:01,000\nhi\n"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != folder {
		t.Fatal("the subtitle was not published beside the media", path)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatal("the media folder holds more than the subtitle", entries)
	}
	for _, entry := range entries {
		if entry.Name() != "clip.mp4" && entry.Name() != "clip.srt" {
			t.Fatal("the media folder holds an unrelated file", entry.Name())
		}
	}
}

// Opt-in real recognition: the batch transcribes several files one after
// another and writes each one's subtitle beside it. It uses the user's own
// downloaded models; no network service is involved.
func TestBatchRecognitionPublishesEachFileIntegration(t *testing.T) {
	modelsRoot := os.Getenv("ONESUB_ASR_TEST_MODELS")
	if modelsRoot == "" {
		t.Skip("Set ONESUB_ASR_TEST_MODELS to test real batch recognition")
	}
	ffmpeg := os.Getenv("ONESUB_FFMPEG")
	if ffmpeg == "" {
		t.Skip("Run build/test.ps1 for FFmpeg")
	}
	ctx := context.Background()
	root := t.TempDir()
	tools := toolset{dataRoot: root, ffmpeg: ffmpeg, worker: subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: root}}
	prefs := settings.Default()
	// Pin manual mode as well as the models: routing's current default would
	// require a language detector and would not exercise this Qwen fixture.
	prefs.RecognitionMode, prefs.AsrModel, prefs.Aligner, prefs.Language = recognitionManual, "Qwen3-ASR-1.7B-hf", "Qwen3-ForcedAligner-Ultra", "en"
	prefs.ModelPaths = map[string]string{prefs.AsrModel: filepath.Join(modelsRoot, prefs.AsrModel), prefs.Aligner: filepath.Join(modelsRoot, prefs.Aligner)}
	media := filepath.Join(root, "media")
	if err := os.MkdirAll(media, 0700); err != nil {
		t.Fatal(err)
	}
	sources := []string{filepath.Join(media, "one.wav"), filepath.Join(media, "two.wav")}
	for _, source := range sources {
		args := []string{"-v", "error", "-f", "lavfi", "-i", "flite=text='Hello world. This is a subtitle test.':voice=slt", "-t", "5", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", source}
		if err := jobs.Run(ctx, jobs.CommandContext(ctx, ffmpeg, args...), nil); err != nil {
			t.Fatal(err)
		}
	}
	a := nativeForTest(t)
	a.worker, a.ffmpeg = tools.worker, tools.ffmpeg
	a.settings = prefs
	a.queueBatchFiles(sources)
	if len(a.batchItems) != 2 {
		t.Fatal("the queue did not take both files", a.batchItems)
	}
	for _, item := range a.batchItems {
		path, _, err := a.transcribeBatchFile(ctx, tools, item.Source, prefs, a.currentStyle, 16.0/9)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(path) != media {
			t.Fatal("the subtitle was not written beside the media", path)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(media)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 {
		t.Fatal("the media folder holds more than the subtitles", entries)
	}
}

func TestBatchQueueCountsFailures(t *testing.T) {
	a := nativeForTest(t)
	a.batchItems = []batchItem{
		{Source: "a.mp4", Status: batchDone},
		{Source: "b.mp4", Status: batchFailed, Error: "no model"},
		{Source: "c.mp4", Status: batchWaiting},
	}
	if _, failed := a.batchCounts(); failed != 1 {
		t.Fatal("the failures were not counted", failed)
	}
}

// The queue inherits current-file settings and gives its list the remaining
// viewport. Switching targets must not copy, reset or duplicate the settings.
func TestBatchQueueSharesTheRecognitionPage(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.recognitionMode = 1
			a.settings.Language, a.settings.Backend, a.settings.RecognitionFormat = "ja", "cpu", "vtt"
			tt := settled(t, a.workflowPanel, 900, 900)
			for _, label := range []string{locales.RecognitionFileQueue(), locales.BatchAddFiles(), locales.BatchStart(), locales.BatchStartTranslate(), locales.BatchRemove()} {
				if !tt.HasText(label) {
					t.Fatal("queue control is missing", language, label)
				}
			}
			settingsLabels := []string{locales.WorkflowRecognitionSettings(), locales.RecognitionMode(), locales.ExportFormat(), locales.WorkflowRecognitionAdvanced()}
			for _, label := range settingsLabels {
				if tt.HasText(label) {
					t.Fatal("queue duplicates current-file settings", language, label)
				}
			}
			if !tt.HasText(locales.BatchEmpty()) || tt.HasText(locales.BatchRecognition()) {
				t.Fatal("queue is empty without a drop hint, or is still a third tab", language)
			}
			before, _ := tt.Find(locales.BatchDropArea())
			tt.Resize(900, 1100)
			tt.Frame()
			after, _ := tt.Find(locales.BatchDropArea())
			if delta := after.H - before.H; delta < 199 || delta > 201 || after.Y+after.H > 1100 {
				t.Fatal("queue does not fill the resized viewport", before, after)
			}
			if err := tt.Click(locales.RecognitionCurrentFile()); err != nil {
				t.Fatal(err)
			}
			for _, label := range settingsLabels {
				if !tt.HasText(label) {
					t.Fatal("current-file settings are not reachable", language, label)
				}
			}
			if !tt.HasText(locales.WorkflowStartRecognize()) || tt.HasText(locales.BatchAddFiles()) || a.settings.Language != "ja" || a.settings.Backend != "cpu" || a.settings.RecognitionFormat != "vtt" {
				t.Fatal("switching recognition target changed settings", language)
			}
		})
	}
}

func stageDummyModel(t *testing.T, id string) string {
	t.Helper()
	model, err := models.ByID(id)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range model.Files {
		full := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		out, err := os.Create(full)
		if err != nil {
			t.Fatal(err)
		}
		if err := out.Truncate(f.Size); err != nil {
			out.Close()
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func stageDummyDetector(t *testing.T, a *NativeApp) {
	t.Helper()
	a.settings.RecognitionMode = recognitionRouted
	if a.settings.ModelPaths == nil {
		a.settings.ModelPaths = map[string]string{}
	}
	a.settings.ModelPaths[models.LanguageDetector] = stageDummyModel(t, models.LanguageDetector)
}

// One-click batch recognition + translation checks translation setup upfront,
// starts translating the first finished file immediately while recognition
// continues on the next file, queues subsequent finished files in FIFO order,
// wakes up again if translation finishes before the next ASR completes, skips
// failed ASR files, and respects manual translation cancellation.
func TestBatchRecognizeTranslatePipelinesImmediatelyAndQueuesRest(t *testing.T) {
	// 1. Missing translation setup refuses before starting recognition.
	{
		a := nativeForTest(t)
		stageDummyDetector(t, a)
		dir := t.TempDir()
		v1 := filepath.Join(dir, "v1.mp4")
		if err := os.WriteFile(v1, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		a.queueBatchFiles([]string{v1})
		a.settings.ProviderURL, a.settings.ProviderModel = "", ""
		a.startBatchRecognitionWithTranslation()
		if !a.settingsOpen || a.settingsTab != 2 || a.busy || a.translationRunning {
			t.Fatalf("missing translation setup did not stop before ASR: open=%v tab=%d busy=%v trans=%v", a.settingsOpen, a.settingsTab, a.busy, a.translationRunning)
		}
	}

	// 2. Real concurrent overlap + FIFO queueing + wake-up + ASR failure skip.
	var (
		transMu      sync.Mutex
		transOrder   []string
		connections  []string
		v1TransStart = make(chan struct{}, 1)
		v1TransGate  = make(chan struct{})
		v4TransStart = make(chan struct{}, 1)
	)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) < 2 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var payload struct{ Units []struct{ ID, Text string } }
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &payload); err != nil || len(payload.Units) != 1 {
			http.Error(w, "bad units", http.StatusBadRequest)
			return
		}
		text := payload.Units[0].Text
		transMu.Lock()
		transOrder = append(transOrder, text)
		connections = append(connections, r.RemoteAddr)
		transMu.Unlock()
		if text == "Clip-1" {
			select {
			case v1TransStart <- struct{}{}:
			default:
			}
			select {
			case <-v1TransGate:
			case <-r.Context().Done():
				return
			}
		}
		if text == "Clip-4" {
			select {
			case v4TransStart <- struct{}{}:
			default:
			}
		}
		answer, _ := json.Marshal(map[string]string{payload.Units[0].ID: "译-" + text})
		chunk, _ := json.Marshal(string(answer))
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", chunk)
	}))
	defer provider.Close()

	a := nativeForTest(t)
	a.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	stageDummyDetector(t, a)
	a.settings.Providers = []settings.Provider{{ID: "test", Name: "Test", URL: provider.URL + "/v1", API: "chat-completions"}}
	a.settings.ActiveProvider = "test"
	a.settings.ProviderURL = provider.URL + "/v1"
	a.settings.ProviderAPI = "chat-completions"
	a.settings.ProviderModel = "pipeline-test"
	a.settings.OptimizeTimeline = false

	uiQueue := make(chan func(), 256)
	a.uiDispatch = func(fn func()) { uiQueue <- fn }
	pumpUntil := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.After(15 * time.Second)
		for !cond() {
			select {
			case fn := <-uiQueue:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for %s (busy=%v trans=%v batch=%+v transItems=%+v)", desc, a.busy, a.translationRunning, a.batchItems, a.translationItems)
			}
		}
	}

	dir := t.TempDir()
	var sources []string
	for _, name := range []string{"v1.mp4", "v2.mp4", "v3.mp4", "bad.mp4", "v4.mp4"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		sources = append(sources, p)
	}
	a.queueBatchFiles(sources)

	asrV2Started := make(chan struct{}, 1)
	asrV2Gate := make(chan struct{})
	asrV4Gate := make(chan struct{})
	var closeV1Once, closeV2Once, closeV4Once sync.Once
	releaseV1 := func() { closeV1Once.Do(func() { close(v1TransGate) }) }
	releaseV2 := func() { closeV2Once.Do(func() { close(asrV2Gate) }) }
	releaseV4 := func() { closeV4Once.Do(func() { close(asrV4Gate) }) }
	defer func() {
		releaseV1()
		releaseV2()
		releaseV4()
		if a.cancel != nil {
			a.cancel()
		}
		if a.translationCancel != nil {
			a.translationCancel()
		}
	}()
	a.batchTranscribe = func(ctx context.Context, _ toolset, source string, _ settings.Settings, _ styles.Style, _ float64) (string, string, error) {
		base := filepath.Base(source)
		switch base {
		case "v1.mp4":
			p, err := publishRecognition(source, "", "srt", []byte("1\n00:00:00,100 --> 00:00:02,000\nClip-1\n"))
			return p, "", err
		case "v2.mp4":
			select {
			case asrV2Started <- struct{}{}:
			default:
			}
			select {
			case <-asrV2Gate:
			case <-ctx.Done():
				return "", "", ctx.Err()
			}
			p, err := publishRecognition(source, "", "srt", []byte("1\n00:00:00,100 --> 00:00:02,000\nClip-2\n"))
			return p, "", err
		case "v3.mp4":
			p, err := publishRecognition(source, "", "srt", []byte("1\n00:00:00,100 --> 00:00:02,000\nClip-3\n"))
			return p, "", err
		case "bad.mp4":
			return "", "", errors.New("corrupt audio")
		case "v4.mp4":
			select {
			case <-asrV4Gate:
			case <-ctx.Done():
				return "", "", ctx.Err()
			}
			p, err := publishRecognition(source, "", "srt", []byte("1\n00:00:00,100 --> 00:00:02,000\nClip-4\n"))
			return p, "", err
		default:
			return "", "", fmt.Errorf("unexpected file %s", base)
		}
	}

	a.startBatchRecognitionWithTranslation()
	if !a.busy {
		t.Fatalf("recognition did not start: err=%q settingsOpen=%v tab=%d url=%q model=%q", a.errorText, a.settingsOpen, a.settingsTab, a.settings.ProviderURL, a.settings.ProviderModel)
	}

	// Prove v1 starts translating IMMEDIATELY while v2 is still blocked in ASR.
	select {
	case <-asrV2Started:
	case <-time.After(5 * time.Second):
		t.Fatal("v2 did not start ASR")
	}
	v1Wait := time.After(15 * time.Second)
waitV1:
	for {
		select {
		case fn := <-uiQueue:
			fn()
		case <-v1TransStart:
			break waitV1
		case <-v1Wait:
			t.Fatalf("timed out waiting for v1 to start translating while v2 runs ASR (busy=%v trans=%v batch=%+v transItems=%+v)", a.busy, a.translationRunning, a.batchItems, a.translationItems)
		}
	}
	if !a.busy || !a.translationRunning {
		t.Fatalf("expected ASR and translation concurrent: busy=%v trans=%v", a.busy, a.translationRunning)
	}

	// Release v2 (and v3 + bad.mp4) while v1 is STILL translating -> v2 & v3 must queue up!
	releaseV2()
	pumpUntil("v2 and v3 queued for translation while v1 translates", func() bool {
		return len(a.translationItems) == 3 &&
			a.translationItems[0].Status == batchRunning &&
			a.translationItems[1].Status == batchWaiting &&
			a.translationItems[2].Status == batchWaiting &&
			a.batchItems[3].Status == batchFailed
	})
	transMu.Lock()
	if len(transOrder) != 1 || transOrder[0] != "Clip-1" {
		transMu.Unlock()
		t.Fatalf("queued files jumped ahead of v1: %v", transOrder)
	}
	transMu.Unlock()

	// Release v1 translation -> v1, v2, v3 all finish translating and translation goes idle BEFORE v4 ASR finishes!
	releaseV1()
	pumpUntil("v1, v2, v3 finish translating and translation becomes idle", func() bool {
		return !a.translationRunning && len(a.translationItems) == 3 &&
			a.translationItems[0].Status == batchDone &&
			a.translationItems[1].Status == batchDone &&
			a.translationItems[2].Status == batchDone
	})

	// Now release v4 ASR -> translation slot wakes up automatically for v4!
	releaseV4()
	pumpUntil("all ASR and translation finish including late v4 wake-up", func() bool {
		return !a.busy && !a.translationRunning && len(a.translationItems) == 4 && a.translationItems[3].Status == batchDone
	})

	transMu.Lock()
	gotOrder := append([]string(nil), transOrder...)
	peers := append([]string(nil), connections...)
	transMu.Unlock()
	if strings.Join(gotOrder, ",") != "Clip-1,Clip-2,Clip-3,Clip-4" {
		t.Fatalf("translation FIFO order = %v, want Clip-1..Clip-4", gotOrder)
	}
	if peers[0] != peers[1] || peers[1] != peers[2] {
		t.Fatalf("queued translations did not reuse the open connection: %v", peers)
	}
	for _, stem := range []string{"v1", "v2", "v3", "v4"} {
		out := filepath.Join(dir, stem+"-zh.srt")
		data, err := os.ReadFile(out)
		if err != nil || !strings.Contains(string(data), "译") || !strings.Contains(string(data), "Clip-") {
			t.Fatalf("missing translated output %s: err=%v data=%q", out, err, string(data))
		}
	}

	// 3. Stopping translation mid-pipeline keeps queued files waiting and does not auto-restart on later ASR.
	cancelStarted := make(chan struct{}, 1)
	cancelRelease := make(chan struct{})
	cancelProvider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case cancelStarted <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-cancelRelease:
		}
	}))
	defer cancelProvider.Close()
	defer close(cancelRelease)

	b := nativeForTest(t)
	b.worker = a.worker
	stageDummyDetector(t, b)
	b.settings.Providers = []settings.Provider{{ID: "cancel", Name: "Cancel", URL: cancelProvider.URL + "/v1", API: "chat-completions"}}
	b.settings.ActiveProvider = "cancel"
	b.settings.ProviderURL = cancelProvider.URL + "/v1"
	b.settings.ProviderAPI = "chat-completions"
	b.settings.ProviderModel = "cancel-test"
	b.settings.OptimizeTimeline = false
	bQueue := make(chan func(), 256)
	b.uiDispatch = func(fn func()) { bQueue <- fn }
	pumpB := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for !cond() {
			select {
			case fn := <-bQueue:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for %s (busy=%v trans=%v transItems=%+v)", desc, b.busy, b.translationRunning, b.translationItems)
			}
		}
	}
	cdir := t.TempDir()
	c1, c2 := filepath.Join(cdir, "c1.mp4"), filepath.Join(cdir, "c2.mp4")
	_ = os.WriteFile(c1, []byte("x"), 0600)
	_ = os.WriteFile(c2, []byte("x"), 0600)
	b.queueBatchFiles([]string{c1, c2})
	c2Gate := make(chan struct{})
	var closeC2Once sync.Once
	releaseC2 := func() { closeC2Once.Do(func() { close(c2Gate) }) }
	defer func() {
		releaseC2()
		if b.cancel != nil {
			b.cancel()
		}
		if b.translationCancel != nil {
			b.translationCancel()
		}
	}()
	b.batchTranscribe = func(ctx context.Context, _ toolset, source string, _ settings.Settings, _ styles.Style, _ float64) (string, string, error) {
		if filepath.Base(source) == "c2.mp4" {
			select {
			case <-c2Gate:
			case <-ctx.Done():
				return "", "", ctx.Err()
			}
		}
		p, err := publishRecognition(source, "", "srt", []byte("1\n00:00:00,100 --> 00:00:02,000\nHello\n"))
		return p, "", err
	}
	b.startBatchRecognitionWithTranslation()
	cancelWait := time.After(10 * time.Second)
waitCancel:
	for {
		select {
		case fn := <-bQueue:
			fn()
		case <-cancelStarted:
			break waitCancel
		case <-cancelWait:
			t.Fatalf("timed out waiting for c1 to enter translation request (busy=%v trans=%v transItems=%+v)", b.busy, b.translationRunning, b.translationItems)
		}
	}
	b.cancelTranslation()
	pumpB("c1 translation cancelled", func() bool {
		return !b.translationRunning && len(b.translationItems) == 1 && b.translationItems[0].Status == batchCancelled
	})
	releaseC2()
	pumpB("c2 ASR finishes without auto-restarting stopped translation", func() bool {
		return !b.busy && len(b.translationItems) == 2
	})
	if b.translationRunning || b.translationItems[1].Status != batchWaiting {
		t.Fatalf("c2 should remain waiting after user stopped translation: running=%v item=%+v", b.translationRunning, b.translationItems[1])
	}
}

// Recognition file queue exposes the one-click transcribe & translate button
// and shows inline linked translation status pills for recognized items.
func TestBatchRecognizeTranslateQueueViewShowsLinkedStatus(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			a := nativeForTest(t)
			a.workflowTab, a.recognitionMode = 0, 1
			dir := t.TempDir()
			a.batchItems = []batchItem{
				{Source: filepath.Join(dir, "a.mp4"), Status: batchDone, Output: filepath.Join(dir, "a.srt")},
				{Source: filepath.Join(dir, "b.mp4"), Status: batchDone, Output: filepath.Join(dir, "b.srt")},
				{Source: filepath.Join(dir, "c.mp4"), Status: batchDone, Output: filepath.Join(dir, "c.srt")},
				{Source: filepath.Join(dir, "d.mp4"), Status: batchDone, Output: filepath.Join(dir, "d.srt")},
			}
			a.translationItems = []batchItem{
				{Source: filepath.Join(dir, "a.srt"), Status: batchDone, Output: filepath.Join(dir, "a-zh.srt")},
				{Source: filepath.Join(dir, "b.srt"), Status: batchRunning, Stage: "2 / 5"},
				{Source: filepath.Join(dir, "c.srt"), Status: batchWaiting},
				{Source: filepath.Join(dir, "d.srt"), Status: batchFailed, Error: "rate limit"},
			}
			for _, dark := range []bool{true, false} {
				tt := newViewTester(t, func() { applyStudioTheme(); a.workflowPanel() }, 340, 760)
				tt.SetDark(dark)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				for range 3 {
					tt.Frame()
				}
				for _, want := range []string{
					locales.BatchStart(),
					locales.BatchContinueTranslate(),
					locales.BatchTranslationDone(),
					locales.TranslationQueueRunning(),
					locales.BatchTranslationWaiting(),
					locales.BatchTranslationFailed(),
				} {
					if !tt.HasText(want) {
						t.Fatalf("lang=%s dark=%v missing %q in %v", lang, dark, want, tt.Texts())
					}
				}
				if _, ok := tt.Find(locales.QueueContinueTranslation("d.mp4")); !ok {
					t.Fatalf("lang=%s dark=%v failed translation has no continue action", lang, dark)
				}
				mode := "light"
				if dark {
					mode = "dark"
				}
				captureRedesign(t, tt, "batch-pipeline-queue-"+lang+"-"+mode)
			}
		})
	}
}

// A translation that failed or stopped after one-click recognition and
// translation continues from the recognition queue: its row and the
// transcribe & translate button both resume it with the same cache scope.
func TestBatchRecognizeTranslateContinuesFailedTranslationInPlace(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) < 2 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var payload struct{ Units []struct{ ID, Text string } }
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &payload); err != nil || len(payload.Units) != 1 {
			http.Error(w, "bad units", http.StatusBadRequest)
			return
		}
		mu.Lock()
		sent = append(sent, payload.Units[0].Text)
		mu.Unlock()
		answer, _ := json.Marshal(map[string]string{payload.Units[0].ID: "译-" + payload.Units[0].Text})
		chunk, _ := json.Marshal(string(answer))
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", chunk)
	}))
	defer provider.Close()

	for _, viaRow := range []bool{true, false} {
		a := nativeForTest(t)
		a.worker = subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
		a.settings.Providers = []settings.Provider{{ID: "test", Name: "Test", URL: provider.URL + "/v1", API: "chat-completions"}}
		a.settings.ActiveProvider = "test"
		a.settings.ProviderURL, a.settings.ProviderAPI, a.settings.ProviderModel = provider.URL+"/v1", "chat-completions", "continue-test"
		a.settings.OptimizeTimeline = false
		uiQueue := make(chan func(), 64)
		a.uiDispatch = func(fn func()) { uiQueue <- fn }
		dir := t.TempDir()
		var outputs []string
		for _, name := range []string{"a", "b"} {
			srt := filepath.Join(dir, name+".srt")
			if err := os.WriteFile(srt, []byte("1\n00:00:00,100 --> 00:00:02,000\nClip-"+name+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			outputs = append(outputs, srt)
			a.batchItems = append(a.batchItems, batchItem{Source: filepath.Join(dir, name+".mp4"), Status: batchDone, Output: srt})
		}
		a.translationItems = []batchItem{
			{Source: outputs[0], Status: batchFailed, Error: "translation response exceeds 8 MiB", Scope: "scope-a"},
			{Source: outputs[1], Status: batchCancelled, Scope: "scope-b"},
		}
		a.workflowTab, a.recognitionMode = 0, 1
		tt := newViewTester(t, func() { applyStudioTheme(); a.workflowPanel() }, 340, 760)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		for range 3 {
			tt.Frame()
		}
		if !tt.HasText(locales.BatchContinueTranslate()) {
			t.Fatalf("transcribe & translate does not offer to continue: %v", tt.Texts())
		}
		for _, name := range []string{"a.mp4", "b.mp4"} {
			if _, ok := tt.Find(locales.QueueContinueTranslation(name)); !ok {
				t.Fatalf("row %s has no continue action", name)
			}
		}
		target := locales.BatchContinueTranslate()
		if viaRow {
			target = locales.QueueContinueTranslation("a.mp4")
		}
		if err := tt.Click(target); err != nil {
			t.Fatal(err)
		}
		deadline := time.After(15 * time.Second)
		for a.translationRunning || a.translationItems[0].Status != batchDone || a.translationItems[1].Status != batchDone {
			select {
			case fn := <-uiQueue:
				fn()
			case <-deadline:
				t.Fatalf("translations did not continue: running=%v items=%+v err=%q", a.translationRunning, a.translationItems, a.errorText)
			}
		}
		if a.busy || a.translationItems[0].Scope != "scope-a" || a.translationItems[1].Scope != "scope-b" {
			t.Fatalf("continue changed recognition or cache scopes: busy=%v items=%+v", a.busy, a.translationItems)
		}
		if label, _, _ := a.linkedTranslationStatus(a.batchItems[0]); label != locales.BatchTranslationDone() {
			t.Fatalf("linked status not refreshed: %q", label)
		}
	}
	if len(sent) != 4 {
		t.Fatalf("each continued file is sent once per run: %v", sent)
	}
}
