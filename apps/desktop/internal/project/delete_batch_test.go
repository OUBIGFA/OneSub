package project

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

func TestDeleteBatchRejectsInvalidSelectionAtomically(t *testing.T) {
	s, err := Create(filepath.Join(t.TempDir(), "batch.onesub"), "", "", subtitle.Document{Format: "srt", Cues: []subtitle.Cue{{ID: "a", Text: "one", EndMs: 1000}, {ID: "b", Text: "protected", ReadOnly: true, StartMs: 1000, EndMs: 2000}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	before, _ := s.Snapshot()
	for _, ids := range [][]string{{"a", "missing"}, {"a", "b"}, {}} {
		if _, err := s.DeleteCues("bad", 0, true, ids); err == nil {
			t.Fatal("invalid batch accepted", ids)
		}
		after, _ := s.Snapshot()
		if !reflect.DeepEqual(before, after) {
			t.Fatal("part of invalid batch was deleted")
		}
	}
	if _, err = s.DeleteCues("ok", 0, true, []string{"a", "a"}); err != nil {
		t.Fatal(err)
	}
	if revision, err := s.DeleteCues("ok", 0, true, []string{"a"}); err != nil || revision != 1 {
		t.Fatal("retry was not idempotent", revision, err)
	}
}
