package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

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
