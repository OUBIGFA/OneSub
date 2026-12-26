package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

func TestMCPTimelineReadEditAndContracts(t *testing.T) {
	dir := t.TempDir()
	projectPath := filepath.Join(dir, "edit.onesub")
	store, err := project.Create(projectPath, "", "", subtitle.Document{})
	if err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(dir, "source.mp4")
	initial := workflowInput{
		Nodes: []flowNode{
			{ID: "media-1", Kind: "media", Name: "Source", Path: videoPath},
			{
				ID:     "seq-main",
				Kind:   "sequence",
				Name:   "Main Cut",
				Inputs: []string{"media-1"},
				Clips: []sequenceClip{
					{Source: 0, Track: 1, Start: 0, Length: 2000, In: 0},
					{Source: 0, Track: 2, Start: 0, Length: 2000, In: 0},
				},
			},
		},
		Targets:          []string{"seq-main"},
		OutputDir:        dir,
		Execute:          true,
		AllowTranslation: true,
	}
	rawInitial, err := json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveWorkflow(0, rawInitial); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	server, err := newMCPServer(t.TempDir(), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "timeline-test", Version: "1"}, nil).Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	resources, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	foundGuide := false
	for _, res := range resources.Resources {
		if res.URI == "onesub://mcp/timeline-editing" {
			foundGuide = true
			break
		}
	}
	if !foundGuide {
		t.Fatalf("timeline editing guide resource missing: %+v", resources.Resources)
	}
	guide, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "onesub://mcp/timeline-editing"})
	if err != nil || len(guide.Contents) != 1 || !strings.Contains(guide.Contents[0].Text, "edit_timeline") {
		t.Fatalf("unexpected guide resource: %+v %v", guide, err)
	}

	call := func(name string, args map[string]any, wantErr bool) map[string]any {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s transport error: %v", name, err)
		}
		if res.IsError != wantErr {
			var msg string
			if len(res.Content) > 0 {
				if tc, ok := res.Content[0].(*mcp.TextContent); ok {
					msg = tc.Text
				}
			}
			t.Fatalf("%s isError=%v want=%v text=%q", name, res.IsError, wantErr, msg)
		}
		out := map[string]any{}
		b, _ := json.Marshal(res.StructuredContent)
		_ = json.Unmarshal(b, &out)
		return out
	}

	first := call("read_timeline", map[string]any{"project_path": projectPath}, false)
	second := call("read_timeline", map[string]any{"project_path": projectPath}, false)
	if first["revision"] != float64(1) || first["sequence_id"] != "seq-main" {
		t.Fatalf("unexpected initial timeline metadata: %+v", first)
	}
	clips1 := first["clips"].([]any)
	clips2 := second["clips"].([]any)
	if len(clips1) != 2 || len(clips2) != 2 {
		t.Fatalf("unexpected clip counts: %d %d", len(clips1), len(clips2))
	}
	videoClipID := clips1[0].(map[string]any)["id"].(string)
	audioClipID := clips1[1].(map[string]any)["id"].(string)
	if !strings.HasPrefix(videoClipID, "legacy-") || videoClipID != clips2[0].(map[string]any)["id"].(string) {
		t.Fatalf("legacy clip ID not deterministic: %q vs %q", videoClipID, clips2[0].(map[string]any)["id"])
	}
	if len(first["titles"].([]any)) != 0 || len(first["markers"].([]any)) != 0 {
		t.Fatalf("empty titles/markers should serialize as arrays: %+v", first)
	}

	edited := call("edit_timeline", map[string]any{
		"project_path":      projectPath,
		"expected_revision": 1,
		"sequence_id":       "seq-main",
		"operations": []any{
			map[string]any{
				"action":  "update_clip",
				"clip_id": videoClipID,
				"clip": map[string]any{
					"id":        videoClipID,
					"source":    0,
					"track":     1,
					"start_ms":  200,
					"length_ms": 1800,
					"in_ms":     100,
				},
			},
			map[string]any{
				"action": "add_clip",
				"clip": map[string]any{
					"source":    0,
					"track":     1,
					"start_ms":  2000,
					"length_ms": 1500,
					"in_ms":     0,
				},
			},
			map[string]any{
				"action": "add_clip",
				"clip": map[string]any{
					"id":        "clip-custom-1",
					"source":    0,
					"track":     0,
					"start_ms":  500,
					"length_ms": 1000,
					"in_ms":     0,
				},
			},
			map[string]any{
				"action": "add_title",
				"title":  map[string]any{"text": "Intro", "preset": "headline", "start_ms": 0, "length_ms": 1200},
			},
			map[string]any{
				"action":      "update_title",
				"title_index": 0,
				"title":       map[string]any{"text": "Opening", "preset": "headline", "start_ms": 100, "length_ms": 1400},
			},
			map[string]any{
				"action": "add_marker",
				"marker": map[string]any{"at_ms": 500, "label": "Beat 1"},
			},
			map[string]any{
				"action":       "update_marker",
				"marker_index": 0,
				"marker":       map[string]any{"at_ms": 750, "label": "Beat 2"},
			},
			map[string]any{
				"action": "set_settings",
				"settings": map[string]any{
					"aspect":       "9:16",
					"fps":          24,
					"look":         "film",
					"video_tracks": 3,
					"audio_tracks": 3,
				},
			},
		},
	}, false)
	if edited["revision"] != float64(2) {
		t.Fatalf("expected revision 2, got %+v", edited)
	}
	addedIDs := edited["added_clip_ids"].([]any)
	if len(addedIDs) != 2 || !strings.HasPrefix(addedIDs[0].(string), "clip-") || addedIDs[1].(string) != "clip-custom-1" {
		t.Fatalf("unexpected added clip IDs: %+v", addedIDs)
	}

	after := call("read_timeline", map[string]any{"project_path": projectPath}, false)
	if after["revision"] != float64(2) || after["aspect"] != "9:16" || after["fps"] != float64(24) || after["look"] != "film" || after["video_tracks"] != float64(3) || after["audio_tracks"] != float64(3) {
		t.Fatalf("settings did not persist: %+v", after)
	}
	if len(after["clips"].([]any)) != 4 || len(after["titles"].([]any)) != 1 || len(after["markers"].([]any)) != 1 {
		t.Fatalf("edits did not persist: %+v", after)
	}
	if after["titles"].([]any)[0].(map[string]any)["text"] != "Opening" || after["markers"].([]any)[0].(map[string]any)["label"] != "Beat 2" {
		t.Fatalf("title/marker updates did not persist: %+v", after)
	}

	hist := call("read_timeline", map[string]any{"project_path": projectPath, "revision": 1}, false)
	if hist["revision"] != float64(1) || len(hist["clips"].([]any)) != 2 {
		t.Fatalf("historical revision 1 changed: %+v", hist)
	}

	// Verify saved workflow never preserves execute or allow_translation flags.
	checkStore, err := project.Open(projectPath)
	if err != nil {
		t.Fatal(err)
	}
	rev, rawSaved, err := checkStore.Workflow(0)
	if err != nil || rev != 2 {
		checkStore.Close()
		t.Fatalf("unexpected saved workflow head: %d %v", rev, err)
	}
	var savedGraph workflowInput
	if err := json.Unmarshal(rawSaved, &savedGraph); err != nil {
		checkStore.Close()
		t.Fatal(err)
	}
	if savedGraph.Execute || savedGraph.AllowTranslation {
		checkStore.Close()
		t.Fatalf("edit_timeline persisted execution/payment flags: %+v", savedGraph)
	}
	// While the project is open, MCP read/edit must be refused by the writer lock.
	call("read_timeline", map[string]any{"project_path": projectPath}, true)
	call("edit_timeline", map[string]any{
		"project_path":      projectPath,
		"expected_revision": 2,
		"sequence_id":       "seq-main",
		"operations":        []any{map[string]any{"action": "remove_title", "title_index": 0}},
	}, true)
	checkStore.Close()

	removed := call("edit_timeline", map[string]any{
		"project_path":      projectPath,
		"expected_revision": 2,
		"sequence_id":       "seq-main",
		"operations": []any{
			map[string]any{"action": "remove_clip", "clip_id": "clip-custom-1"},
			map[string]any{"action": "remove_title", "title_index": 0},
			map[string]any{"action": "remove_marker", "marker_index": 0},
		},
	}, false)
	if removed["revision"] != float64(3) || len(removed["removed_clip_ids"].([]any)) != 1 {
		t.Fatalf("unexpected remove outcome: %+v", removed)
	}

	// Error cases must reject the whole transaction and leave revision at 3.
	errorCases := []map[string]any{
		// Stale revision.
		{"project_path": projectPath, "expected_revision": 2, "sequence_id": "seq-main", "operations": []any{map[string]any{"action": "add_marker", "marker": map[string]any{"at_ms": 100, "label": "Stale"}}}},
		// Missing sequence_id.
		{"project_path": projectPath, "expected_revision": 3, "sequence_id": "", "operations": []any{map[string]any{"action": "add_marker", "marker": map[string]any{"at_ms": 100, "label": "MissingSeq"}}}},
		// Relative path.
		{"project_path": "edit.onesub", "expected_revision": 3, "sequence_id": "seq-main", "operations": []any{map[string]any{"action": "add_marker", "marker": map[string]any{"at_ms": 100, "label": "Rel"}}}},
		// Unknown clip ID.
		{"project_path": projectPath, "expected_revision": 3, "sequence_id": "seq-main", "operations": []any{map[string]any{"action": "remove_clip", "clip_id": "clip-missing"}}},
		// Mismatched clip.id vs clip_id.
		{"project_path": projectPath, "expected_revision": 3, "sequence_id": "seq-main", "operations": []any{map[string]any{"action": "update_clip", "clip_id": audioClipID, "clip": map[string]any{"id": "other-id", "source": 0, "track": 2, "start_ms": 0, "length_ms": 1000}}}},
		// Duplicate explicit clip ID on add_clip.
		{"project_path": projectPath, "expected_revision": 3, "sequence_id": "seq-main", "operations": []any{map[string]any{"action": "add_clip", "clip": map[string]any{"id": videoClipID, "source": 0, "track": 0, "start_ms": 0, "length_ms": 1000}}}},
		// Invalid clip ID characters.
		{"project_path": projectPath, "expected_revision": 3, "sequence_id": "seq-main", "operations": []any{map[string]any{"action": "add_clip", "clip": map[string]any{"id": "bad id!", "source": 0, "track": 0, "start_ms": 0, "length_ms": 1000}}}},
		// Atomic rollback: valid title add followed by overlapping clip on track 1.
		{"project_path": projectPath, "expected_revision": 3, "sequence_id": "seq-main", "operations": []any{
			map[string]any{"action": "add_title", "title": map[string]any{"text": "MustNotCommit", "start_ms": 0, "length_ms": 500}},
			map[string]any{"action": "add_clip", "clip": map[string]any{"source": 0, "track": 1, "start_ms": 500, "length_ms": 1000}},
		}},
		// Invalid track count.
		{"project_path": projectPath, "expected_revision": 3, "sequence_id": "seq-main", "operations": []any{map[string]any{"action": "set_settings", "settings": map[string]any{"video_tracks": 99}}}},
		// Invalid source index.
		{"project_path": projectPath, "expected_revision": 3, "sequence_id": "seq-main", "operations": []any{map[string]any{"action": "add_clip", "clip": map[string]any{"source": 5, "track": 0, "start_ms": 0, "length_ms": 500}}}},
		// Empty operations.
		{"project_path": projectPath, "expected_revision": 3, "sequence_id": "seq-main", "operations": []any{}},
	}
	for _, args := range errorCases {
		call("edit_timeline", args, true)
	}

	final := call("read_timeline", map[string]any{"project_path": projectPath}, false)
	if final["revision"] != float64(3) || len(final["clips"].([]any)) != 3 || len(final["titles"].([]any)) != 0 || len(final["markers"].([]any)) != 0 {
		t.Fatalf("failed batch modified project state: %+v", final)
	}
}

func TestStudioClipIDStability(t *testing.T) {
	a := storeApp(t)
	a.initProduction()
	p := &a.production
	p.sequence = "cut"
	seq := p.node(p.sequence)
	if seq == nil {
		t.Fatal("missing sequence node")
	}
	seq.Inputs = []string{"src-1"}
	seq.Clips = []sequenceClip{{ID: "clip-original-v1", Source: 0, Track: 1, Start: 0, Length: 4000}}
	p.restoreTimeline(seq)

	if !p.duplicateClip(0) {
		t.Fatal("duplicateClip failed")
	}
	p.playhead = 1000 * time.Millisecond
	if !p.freezeAtPlayhead() {
		t.Fatal("freezeAtPlayhead failed")
	}
	p.edit.Select(0)
	if !p.copySelectedClips() {
		t.Fatal("copySelectedClips failed")
	}
	p.playhead = 12000 * time.Millisecond
	if !p.pasteClipsAtPlayhead() {
		t.Fatal("pasteClipsAtPlayhead failed")
	}

	seen := map[string]bool{}
	keptOriginal := false
	for _, cl := range seq.Clips {
		if cl.ID == "" || !flowID.MatchString(cl.ID) {
			t.Fatalf("invalid clip ID after desktop edits: %q", cl.ID)
		}
		if seen[cl.ID] {
			t.Fatalf("duplicate clip ID after desktop edits: %q", cl.ID)
		}
		seen[cl.ID] = true
		if cl.ID == "clip-original-v1" {
			keptOriginal = true
		}
	}
	if !keptOriginal || len(seen) < 4 {
		t.Fatalf("expected original ID plus unique generated IDs, got %+v", seq.Clips)
	}

	// Ripple cut through the middle of a clip splits it into left (kept ID) and right (new ID).
	p.clips = []timeline.Clip{{
		Input:  0,
		Track:  trackIDToLane(1, 2, 2),
		Start:  0,
		Length: 4 * time.Second,
		Speed:  1,
		Extra:  &sequenceClip{ID: "clip-ripple-keep"},
	}}
	p.ripple(1*time.Second, 2*time.Second)
	if len(seq.Clips) != 2 {
		t.Fatalf("expected 2 clips after ripple cut, got %d", len(seq.Clips))
	}
	if seq.Clips[0].ID != "clip-ripple-keep" || seq.Clips[1].ID == "" || seq.Clips[1].ID == "clip-ripple-keep" {
		t.Fatalf("unexpected clip IDs after ripple cut: %q %q", seq.Clips[0].ID, seq.Clips[1].ID)
	}
}
