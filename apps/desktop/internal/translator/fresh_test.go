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

// A locked hand edit stays in the result, but it must not bias fresh analysis
// or neighboring requests with text from the previous translation.
func TestFreshTranslationContextUsesSourceWithoutOldTranslations(t *testing.T) {
	for _, long := range []bool{false, true} {
		f, config := serve(t, func(s seen, n int) (string, string, int) {
			if s.Operation == "analyze" {
				return `{"summary":"Source overview","terms":[]}`, "stop", 0
			}
			return ok(s, n)
		})
		config.OptimizeTimeline, config.Concurrency, config.BatchSize = true, 1, 2
		doc := testDocument(9)
		doc.Format = "vtt" // Exercise context without requesting SRT resegmentation.
		for i := range doc.Cues {
			cue := &doc.Cues[i]
			cue.TranslationSource = cue.Text
			if long {
				cue.TranslationSource += strings.Repeat(" source words", 150)
			}
			cue.Text, cue.Translated = "旧译文不应进入新请求", true
		}
		doc.Cues[0].TextLocked = true
		result, err := Translate(context.Background(), config, doc)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(result.Document.Cues[0], doc.Cues[0]) {
			t.Fatal("fresh translation overwrote a locked edit")
		}
		analyzed := false
		for _, request := range f.seen() {
			analyzed = analyzed || request.Operation == "analyze"
			for _, message := range request.Messages {
				if strings.Contains(message.Content, "旧译文不应进入新请求") {
					t.Fatalf("%s request contains previous translation", request.Operation)
				}
			}
		}
		if analyzed != long {
			t.Fatal("long source analysis was not exercised")
		}
		if err := subtitle.ValidateTranslation(doc, result.Document); err != nil {
			t.Fatal("fresh translation cannot be applied", err)
		}
	}
}

// A failed replacement has gaps from this run, not completed flags from the old
// one. Explicit skipping may save that partial result; ordinary apply may not.
func TestFreshTranslationFailureLeavesMissingCuesAndResumes(t *testing.T) {
	f, config := serve(t, ok)
	config.Concurrency, config.BatchSize, config.MaxRequests = 1, 1, 1
	doc := testDocument(2)
	for i := range doc.Cues {
		cue := &doc.Cues[i]
		cue.TranslationSource, cue.Translated, cue.Text = cue.Text, true, "旧译文"
	}
	before := marshal(doc)
	result, err := Translate(context.Background(), config, doc)
	if err == nil || result.Report.Translated != 1 || !result.Document.Cues[1].MissingTranslation() || result.Document.Cues[1].Text != "Source 1" {
		t.Fatal("failed retranslation retained an old completed flag", err, result.Document.Cues)
	}
	if before != marshal(doc) || result.Document.Cues[0].Text != "译文 0" || len(f.seen()) != 1 {
		t.Fatal("failed retranslation changed the input or lost accepted work")
	}
	if err := subtitle.ValidateTranslation(doc, result.Document); err == nil {
		t.Fatal("incomplete replacement passed ordinary apply validation")
	}
	if err := subtitle.ValidateTranslation(doc, result.Document, true); err != nil {
		t.Fatal("explicitly skipped replacement cannot be applied", err)
	}
	store, err := project.Create(filepath.Join(t.TempDir(), "retranslated.onesub"), "", "", doc)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.ApplyTranslationDocument("skip-new-gaps", 0, result.Document, true); err != nil {
		t.Fatal("partial retranslation could not replace the old track", err)
	}
	if _, err := store.Undo("undo-retranslation", 1, false); err != nil {
		t.Fatal(err)
	}
	restored, err := store.Snapshot()
	if err != nil || !reflect.DeepEqual(restored.Document.Cues, doc.Cues) {
		t.Fatal("undo did not restore the previous translations", err)
	}
	config.Resume, config.MaxRequests = result.Resume, 10
	resumed, err := Translate(context.Background(), config, doc)
	if err != nil || resumed.Report.Resumed != 1 || len(f.seen()) != 2 || resumed.Document.Cues[1].Text != "译文 1" || subtitle.MissingTranslations(resumed.Document) != 0 {
		t.Fatal("resuming retranslation did not fill only the new gap", err, resumed.Report)
	}
}
