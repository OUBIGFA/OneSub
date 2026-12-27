package project

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

func TestWorkflowCheckpointsAndHistoryRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cp.onesub")
	s, err := Create(path, "", "", subtitle.Document{Format: "srt"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var rev int64
	for i := 1; i <= 115; i++ {
		body := []byte(fmt.Sprintf(`{"nodes":[{"id":"seq","kind":"sequence","name":"v%d"}]}`, i))
		rev, err = s.SaveWorkflow(rev, body)
		if err != nil {
			t.Fatalf("SaveWorkflow %d failed: %v", i, err)
		}
		if i == 5 {
			if _, err := s.SaveCheckpoint("rough-cut", "first pass", rev, body); err != nil {
				t.Fatalf("SaveCheckpoint failed: %v", err)
			}
		}
	}

	// Unlabeled workflow history is bounded by DefaultWorkflowHistoryRetention.
	recent, err := s.RecentWorkflowRevisions(200)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != DefaultWorkflowHistoryRetention {
		t.Fatalf("expected %d retained revisions, got %d", DefaultWorkflowHistoryRetention, len(recent))
	}
	if recent[len(recent)-1].Revision != 115 {
		t.Fatalf("expected latest revision 115, got %d", recent[len(recent)-1].Revision)
	}

	// Named checkpoint survives history pruning and reopen.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	cps, err := reopened.ListCheckpoints()
	if err != nil || len(cps) != 1 || cps[0].Name != "rough-cut" {
		t.Fatalf("unexpected checkpoints after reopen: %+v err=%v", cps, err)
	}
	got, err := reopened.GetCheckpoint("rough-cut")
	if err != nil || got.Revision != 5 || len(got.Body) == 0 {
		t.Fatalf("GetCheckpoint failed: %+v err=%v", got, err)
	}
	if err := reopened.DeleteCheckpoint("rough-cut"); err != nil {
		t.Fatalf("DeleteCheckpoint failed: %v", err)
	}
	if cps, err := reopened.ListCheckpoints(); err != nil || len(cps) != 0 {
		t.Fatalf("checkpoint not deleted: %+v err=%v", cps, err)
	}
}
