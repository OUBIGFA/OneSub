package translator

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

// Ordinary translation keeps configured batches but sends only their cues,
// without a full-file analysis, neighboring subtitles or reading constraints.
func TestPlainTranslationSendsOnlyConfiguredBatch(t *testing.T) {
	for _, long := range []bool{false, true} {
		t.Run(map[bool]string{false: "short", true: "long"}[long], func(t *testing.T) {
			f, config := serve(t, ok)
			config.OptimizeTimeline, config.Concurrency, config.BatchSize = false, 1, 2
			doc := testDocument(9)
			if long {
				for i := range doc.Cues {
					doc.Cues[i].Text += strings.Repeat(" word", 360)
				}
			}
			before := marshal(doc)
			result, err := Translate(context.Background(), config, doc)
			if err != nil {
				t.Fatal(err)
			}
			requests := f.seen()
			if len(requests) != 5 {
				t.Fatalf("configured batches were ignored: got %d requests", len(requests))
			}
			for i, request := range requests {
				wantCount := 2
				if i == 4 {
					wantCount = 1
				}
				if len(request.Payload.Units) != wantCount || request.Operation != "translate" || request.Payload.Context != nil || len(request.Payload.Neighbors) != 0 {
					t.Fatalf("batch %d contains other subtitles or invokes analysis", i)
				}
				for j, unit := range request.Payload.Units {
					if unit.Text != doc.Cues[2*i+j].Text || unit.ID != unitID(2*i+j) || unit.DurationMs != 0 || unit.ReadingBudget != nil || unit.Speaker != nil {
						t.Fatal("batch changed source order or sent optimization metadata")
					}
				}
				for _, forbidden := range []string{"readingBudget", "durationMs", "max_cps", "## SKILL.md", "neighbors", "summary", "domain_style"} {
					if strings.Contains(request.System, forbidden) {
						t.Fatalf("ordinary prompt contains %s", forbidden)
					}
				}
			}
			for i, cue := range doc.Cues {
				want := cue
				want.Text = strings.Replace(want.Text, "Source", "译文", 1)
				want.Translated, want.TranslationSource = true, cue.Text
				if !reflect.DeepEqual(result.Document.Cues[i], want) {
					t.Fatalf("cue %d changed outside its translation", i)
				}
			}
			if before != marshal(doc) || result.Report.Rebuilt || result.Resume.BudgetVersion != 0 || string(result.Resume.Context) != "null" {
				t.Fatal("ordinary translation changed source or retained optimization state")
			}
			if !long {
				if err := subtitle.ValidateTranslation(doc, result.Document); err != nil {
					t.Fatal("ordinary result cannot be applied", err)
				}
			}
		})
	}
}

func TestPlainTranslationRetriesOnlyTheSameCueAndResumes(t *testing.T) {
	f, config := serve(t, func(s seen, n int) (string, string, int) {
		if n == 1 {
			return `{ "1": "半句`, "length", 0
		}
		return `<think>reason</think>{"1":"译文 0"}`, "stop", 0
	})
	config.OptimizeTimeline = false
	doc := testDocument(1)
	result, err := Translate(context.Background(), config, doc)
	if err != nil || result.Document.Cues[0].Text != "译文 0" || len(f.seen()) != 2 {
		t.Fatal(err, result.Report)
	}
	for _, r := range f.seen() {
		if len(r.Payload.Units) != 1 || r.Payload.Units[0].Text != "Source 0" || r.Payload.Context != nil || len(r.Payload.Neighbors) != 0 || r.Payload.Units[0].ReadingBudget != nil {
			t.Fatal("retry added context or a reading budget")
		}
	}
	config.Resume, config.CacheDir = result.Resume, ""
	resumed, err := Translate(context.Background(), config, doc)
	if err != nil || len(f.seen()) != 2 || resumed.Report.Resumed != 1 {
		t.Fatal("completed plain cue was requested again", err, resumed.Report)
	}
}

func TestPlainTranslationPreservesLocksAndPersistsWithoutRebuilding(t *testing.T) {
	f, config := serve(t, ok)
	config.OnlyMissing = true
	doc := testDocument(4)
	doc.Cues[0].Translated, doc.Cues[0].TranslationSource, doc.Cues[0].Text = true, "Source 0", "已有译文"
	doc.Cues[1].TextLocked = true
	doc.Cues[2].ReadOnly = true
	doc.Cues[3].TimeLocked = true
	result, err := Translate(context.Background(), config, doc)
	if err != nil || len(f.seen()) != 1 || len(f.seen()[0].Payload.Units) != 1 || f.seen()[0].Payload.Units[0].ID != "4" {
		t.Fatal(err, result.Report)
	}
	for i := 0; i < 3; i++ {
		if !reflect.DeepEqual(doc.Cues[i], result.Document.Cues[i]) {
			t.Fatal("completed or protected cue changed", i)
		}
	}
	path := filepath.Join(t.TempDir(), "plain.onesub")
	store, err := project.Create(path, "", "", doc)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	if _, err = store.ApplyTranslationDocument("translate", 0, result.Document); err != nil {
		t.Fatal(err)
	}
	store.Close()
	store, err = project.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Snapshot()
	if err != nil || !reflect.DeepEqual(snapshot.Document.Cues, result.Document.Cues) || !reflect.DeepEqual(snapshot.SourceDocument.Cues, doc.Cues) {
		t.Fatal("saved translation changed its source or timeline", err)
	}
}

func TestPlainTranslationResumeDropsLegacyContextAndBudget(t *testing.T) {
	f, config := serve(t, ok)
	doc := testDocument(2)
	first, err := Translate(context.Background(), config, doc)
	if err != nil {
		t.Fatal(err)
	}
	old := *first.Resume
	old.Completed = map[int]string{0: "译文 0"}
	old.BudgetVersion, old.BudgetRules = 1, "obsolete"
	old.Context = []byte(`{"summary":"OLD_FULL_SOURCE"}`)
	config.Resume, config.CacheDir = &old, ""
	result, err := Translate(context.Background(), config, doc)
	if err != nil || result.Report.Resumed != 1 || result.Resume.BudgetVersion != 0 || result.Resume.BudgetRules != "" {
		t.Fatal(err, result.Report)
	}
	last := f.seen()[len(f.seen())-1]
	if len(last.Payload.Units) != 1 || last.Payload.Units[0].ID != "2" || strings.Contains(last.Messages[0].Content, "OLD_FULL_SOURCE") || last.Payload.Units[0].ReadingBudget != nil {
		t.Fatal("resume leaked old context/budget or repeated a completed cue")
	}
	old.Units.Cues = append([]subtitle.Cue{}, old.Units.Cues...)
	old.Units.Cues[0].EndMs++
	if _, err = Translate(context.Background(), config, doc); err == nil {
		t.Fatal("resume accepted a different timeline")
	}
}
