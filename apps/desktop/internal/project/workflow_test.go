package project

import "testing"

func TestWorkflowRevision(t *testing.T) {
	s := newStore(t)
	before := snapshot(t, s)
	if rev, err := s.SaveWorkflow(0, []byte(`{"nodes":[]}`)); err != nil || rev != 1 {
		t.Fatal(rev, err)
	}
	if _, err := s.SaveWorkflow(0, []byte(`{}`)); err == nil {
		t.Fatal("stale graph overwrote the current revision")
	}
	s.Close()
	next, err := Open(before.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	rev, body, err := next.Workflow(0)
	if err != nil || rev != 1 || string(body) != `{"nodes":[]}` || snapshot(t, next).Revision != before.Revision {
		t.Fatal(rev, string(body), err)
	}
}
