package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const timelineEditingGuide = `# OneSub timeline editing

Use read_timeline with an absolute .onesub project path before editing. The project must be closed. The response contains the current workflow revision, source input IDs, stable clip IDs, titles, markers, and track settings.

Call edit_timeline with that revision as expected_revision. Every edit is checked as one transaction. A stale revision, an unknown clip ID, an invalid source or track, or overlapping clips rejects the whole request and leaves the project unchanged.

Operations are add_clip, update_clip, remove_clip, add_title, update_title, remove_title, add_marker, update_marker, remove_marker, and set_settings. Clip updates replace the full clip object returned by read_timeline and keep its id. Set execute or paid-service authorization nowhere in this tool. Timeline edits only save a workflow revision and never render, transcribe, translate, or call a provider.

After a successful edit, use the returned revision for the next call. Use run_workflow with an explicit output directory when you want to render the edited graph.`

type readTimelineIn struct {
	Path       string `json:"project_path" jsonschema:"absolute path of a closed .onesub project"`
	Revision   int64  `json:"revision,omitempty" jsonschema:"workflow revision to read; zero means the latest revision"`
	SequenceID string `json:"sequence_id,omitempty" jsonschema:"sequence node ID; omitted uses the first sequence node"`
}

type timelineInputOut struct {
	Index  int    `json:"index"`
	NodeID string `json:"node_id"`
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Path   string `json:"path,omitempty"`
}

type timelineClipOut struct {
	sequenceClip
	SourceNodeID string `json:"source_node_id"`
	SourcePath   string `json:"source_path,omitempty"`
}

type timelineOut struct {
	Revision     int64                `json:"revision"`
	SequenceID   string               `json:"sequence_id"`
	SequenceName string               `json:"sequence_name,omitempty"`
	Inputs       []timelineInputOut   `json:"inputs"`
	Clips        []timelineClipOut    `json:"clips"`
	Titles       []sequenceTitle      `json:"titles"`
	Markers      []sequenceMarker     `json:"markers"`
	Captions     *sequenceCaptions    `json:"captions,omitempty"`
	Aspect       string               `json:"aspect,omitempty"`
	FPS          int                  `json:"fps,omitempty"`
	Look         string               `json:"look,omitempty"`
	Adjust       *sequenceAdjust      `json:"adjust,omitempty"`
	RangeInMs    int64                `json:"range_in_ms,omitempty"`
	RangeOutMs   int64                `json:"range_out_ms,omitempty"`
	Tracks       []sequenceTrackState `json:"tracks,omitempty"`
	VideoTracks  int                  `json:"video_tracks"`
	AudioTracks  int                  `json:"audio_tracks"`
	DurationMs   int64                `json:"duration_ms"`
	Operations   []string             `json:"operations"`
}

type timelineSettingsPatch struct {
	Aspect        *string               `json:"aspect,omitempty" jsonschema:"16:9, 9:16, 1:1, 4:3 or empty to follow V1"`
	FPS           *int                  `json:"fps,omitempty" jsonschema:"24, 25, 30 or 60"`
	Look          *string               `json:"look,omitempty"`
	Adjust        *sequenceAdjust       `json:"adjust,omitempty"`
	ClearAdjust   bool                  `json:"clear_adjust,omitempty"`
	Captions      *sequenceCaptions     `json:"captions,omitempty"`
	ClearCaptions bool                  `json:"clear_captions,omitempty"`
	RangeInMs     *int64                `json:"range_in_ms,omitempty"`
	RangeOutMs    *int64                `json:"range_out_ms,omitempty"`
	Tracks        *[]sequenceTrackState `json:"tracks,omitempty"`
	VideoTracks   *int                  `json:"video_tracks,omitempty"`
	AudioTracks   *int                  `json:"audio_tracks,omitempty"`
}

type timelineEditOperation struct {
	Action      string                 `json:"action" jsonschema:"add_clip, update_clip, remove_clip, add_title, update_title, remove_title, add_marker, update_marker, remove_marker or set_settings"`
	ClipID      string                 `json:"clip_id,omitempty"`
	Clip        *sequenceClip          `json:"clip,omitempty"`
	TitleIndex  int                    `json:"title_index,omitempty"`
	Title       *sequenceTitle         `json:"title,omitempty"`
	MarkerIndex int                    `json:"marker_index,omitempty"`
	Marker      *sequenceMarker        `json:"marker,omitempty"`
	Settings    *timelineSettingsPatch `json:"settings,omitempty"`
}

type editTimelineIn struct {
	Path             string                  `json:"project_path" jsonschema:"absolute path of a closed .onesub project"`
	ExpectedRevision int64                   `json:"expected_revision" jsonschema:"revision returned by read_timeline; use zero only for a project with no workflow revisions"`
	SequenceID       string                  `json:"sequence_id" jsonschema:"sequence node ID from read_timeline"`
	Operations       []timelineEditOperation `json:"operations" jsonschema:"1 to 500 ordered all-or-nothing timeline operations"`
}

type editTimelineOut struct {
	Revision       int64    `json:"revision"`
	SequenceID     string   `json:"sequence_id"`
	ChangedClipIDs []string `json:"changed_clip_ids,omitempty"`
	RemovedClipIDs []string `json:"removed_clip_ids,omitempty"`
	AddedClipIDs   []string `json:"added_clip_ids,omitempty"`
}

func (s mcpServer) addTimelineMCP(server *mcp.Server) {
	no := false
	mcp.AddTool(server, &mcp.Tool{Name: "read_timeline", Description: "Read a closed .onesub project's editable multi-track timeline with stable clip IDs, source inputs, titles, markers, and the current workflow revision; use that revision with edit_timeline", Annotations: &mcp.ToolAnnotations{Title: "Read timeline", ReadOnlyHint: true, OpenWorldHint: &no}}, s.readTimeline)
	mcp.AddTool(server, &mcp.Tool{Name: "edit_timeline", Description: "Apply all-or-nothing clip, title, marker, and timeline-setting edits to a closed .onesub project at an expected workflow revision; never renders, calls a provider, or grants paid-service permission", Annotations: &mcp.ToolAnnotations{Title: "Edit timeline", DestructiveHint: &no, OpenWorldHint: &no}}, s.editTimeline)
	server.AddResource(&mcp.Resource{Name: "timeline-editing-guide", Title: "Timeline editing guide", Description: "Agent-readable contract for reading and editing OneSub timelines", URI: "onesub://mcp/timeline-editing", MIMEType: "text/markdown"}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/markdown", Text: timelineEditingGuide}}}, nil
	})
}

func workflowProjectPath(path string) error {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".onesub") {
		return errors.New("absolute .onesub project path required")
	}
	return nil
}

func loadWorkflowGraph(path string, revision int64) (*project.Store, int64, workflowInput, error) {
	if err := workflowProjectPath(path); err != nil {
		return nil, 0, workflowInput{}, err
	}
	store, err := project.Open(path)
	if err != nil {
		return nil, 0, workflowInput{}, err
	}
	actual, raw, err := store.Workflow(revision)
	if err != nil {
		store.Close()
		return nil, 0, workflowInput{}, err
	}
	if len(raw) == 0 {
		store.Close()
		return nil, 0, workflowInput{}, errors.New("project has no workflow timeline")
	}
	var graph workflowInput
	if err = json.Unmarshal(raw, &graph); err != nil {
		store.Close()
		return nil, 0, workflowInput{}, fmt.Errorf("invalid workflow revision: %w", err)
	}
	return store, actual, graph, nil
}

func findTimelineNode(graph *workflowInput, sequenceID string) (*flowNode, error) {
	for i := range graph.Nodes {
		if graph.Nodes[i].Kind == "sequence" && (sequenceID == "" || graph.Nodes[i].ID == sequenceID) {
			return &graph.Nodes[i], nil
		}
	}
	if sequenceID == "" {
		return nil, errors.New("project has no sequence timeline")
	}
	return nil, fmt.Errorf("unknown sequence node %q", sequenceID)
}

func timelineSnapshot(revision int64, graph *workflowInput, sequence *flowNode) timelineOut {
	nodes := map[string]flowNode{}
	for _, n := range graph.Nodes {
		nodes[n.ID] = n
	}
	normalizeTimelineClipIDs(sequence.ID, sequence.Clips)
	inputs := make([]timelineInputOut, 0, len(sequence.Inputs))
	for i, id := range sequence.Inputs {
		n := nodes[id]
		inputs = append(inputs, timelineInputOut{Index: i, NodeID: id, Kind: n.Kind, Name: n.Name, Path: n.Path})
	}
	clips := make([]timelineClipOut, 0, len(sequence.Clips))
	var duration int64
	for _, clip := range sequence.Clips {
		var sourceID, sourcePath string
		if clip.Source >= 0 && clip.Source < len(sequence.Inputs) {
			sourceID = sequence.Inputs[clip.Source]
			sourcePath = nodes[sourceID].Path
		}
		clips = append(clips, timelineClipOut{sequenceClip: clip, SourceNodeID: sourceID, SourcePath: sourcePath})
		duration = max(duration, clip.Start+clip.Length)
	}
	for _, title := range sequence.Titles {
		duration = max(duration, title.Start+title.Length)
	}
	titles := sequence.Titles
	if titles == nil {
		titles = []sequenceTitle{}
	}
	markers := sequence.Markers
	if markers == nil {
		markers = []sequenceMarker{}
	}
	vTracks, aTracks := sequenceTrackCounts(sequence)
	return timelineOut{Revision: revision, SequenceID: sequence.ID, SequenceName: sequence.Name, Inputs: inputs, Clips: clips, Titles: titles, Markers: markers, Captions: sequence.Captions, Aspect: sequence.Aspect, FPS: sequence.FPS, Look: sequence.Look, Adjust: sequence.Adjust, RangeInMs: sequence.RangeIn, RangeOutMs: sequence.RangeOut, Tracks: sequence.Tracks, VideoTracks: vTracks, AudioTracks: aTracks, DurationMs: duration, Operations: []string{"add_clip", "update_clip", "remove_clip", "add_title", "update_title", "remove_title", "add_marker", "update_marker", "remove_marker", "set_settings"}}
}

func (s mcpServer) readTimeline(ctx context.Context, req *mcp.CallToolRequest, in readTimelineIn) (*mcp.CallToolResult, timelineOut, error) {
	store, revision, graph, err := loadWorkflowGraph(in.Path, in.Revision)
	if err != nil {
		return nil, timelineOut{}, err
	}
	defer store.Close()
	sequence, err := findTimelineNode(&graph, in.SequenceID)
	if err != nil {
		return nil, timelineOut{}, err
	}
	return nil, timelineSnapshot(revision, &graph, sequence), nil
}

func (s mcpServer) editTimeline(ctx context.Context, req *mcp.CallToolRequest, in editTimelineIn) (*mcp.CallToolResult, editTimelineOut, error) {
	if strings.TrimSpace(in.SequenceID) == "" {
		return nil, editTimelineOut{}, errors.New("sequence_id is required")
	}
	if len(in.Operations) == 0 || len(in.Operations) > 500 {
		return nil, editTimelineOut{}, errors.New("provide 1 to 500 timeline operations")
	}
	store, head, graph, err := loadWorkflowGraph(in.Path, 0)
	if err != nil {
		return nil, editTimelineOut{}, err
	}
	defer store.Close()
	if head != in.ExpectedRevision {
		return nil, editTimelineOut{}, errors.New("workflow revision conflict; read_timeline again")
	}
	sequence, err := findTimelineNode(&graph, in.SequenceID)
	if err != nil {
		return nil, editTimelineOut{}, err
	}
	normalizeTimelineClipIDs(sequence.ID, sequence.Clips)
	out := editTimelineOut{SequenceID: sequence.ID}
	for _, op := range in.Operations {
		switch op.Action {
		case "add_clip":
			if op.Clip == nil {
				return nil, editTimelineOut{}, errors.New("add_clip requires clip")
			}
			added := cloneSequenceClip(*op.Clip)
			if added.ID == "" {
				for {
					added.ID = newSequenceClipID()
					if findClipID(sequence.Clips, added.ID) < 0 {
						break
					}
				}
			} else {
				if !flowID.MatchString(added.ID) {
					return nil, editTimelineOut{}, fmt.Errorf("invalid clip ID %q", added.ID)
				}
				if findClipID(sequence.Clips, added.ID) >= 0 {
					return nil, editTimelineOut{}, fmt.Errorf("duplicate clip ID %q", added.ID)
				}
			}
			sequence.Clips = append(sequence.Clips, added)
			out.AddedClipIDs = append(out.AddedClipIDs, added.ID)
		case "update_clip":
			if op.ClipID == "" || op.Clip == nil {
				return nil, editTimelineOut{}, errors.New("update_clip requires clip_id and clip")
			}
			idx := findClipID(sequence.Clips, op.ClipID)
			if idx < 0 {
				return nil, editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			if op.Clip.ID != "" && op.Clip.ID != op.ClipID {
				return nil, editTimelineOut{}, errors.New("updated clip ID must match clip_id")
			}
			updated := cloneSequenceClip(*op.Clip)
			updated.ID = op.ClipID
			sequence.Clips[idx] = updated
			out.ChangedClipIDs = append(out.ChangedClipIDs, op.ClipID)
		case "remove_clip":
			if op.ClipID == "" {
				return nil, editTimelineOut{}, errors.New("remove_clip requires clip_id")
			}
			idx := findClipID(sequence.Clips, op.ClipID)
			if idx < 0 {
				return nil, editTimelineOut{}, fmt.Errorf("unknown clip ID %q", op.ClipID)
			}
			sequence.Clips = append(sequence.Clips[:idx], sequence.Clips[idx+1:]...)
			out.RemovedClipIDs = append(out.RemovedClipIDs, op.ClipID)
		case "add_title":
			if op.Title == nil {
				return nil, editTimelineOut{}, errors.New("add_title requires title")
			}
			sequence.Titles = append(sequence.Titles, *op.Title)
		case "update_title":
			if op.Title == nil || op.TitleIndex < 0 || op.TitleIndex >= len(sequence.Titles) {
				return nil, editTimelineOut{}, errors.New("update_title requires a valid title_index and title")
			}
			sequence.Titles[op.TitleIndex] = *op.Title
		case "remove_title":
			if op.TitleIndex < 0 || op.TitleIndex >= len(sequence.Titles) {
				return nil, editTimelineOut{}, errors.New("remove_title requires a valid title_index")
			}
			sequence.Titles = append(sequence.Titles[:op.TitleIndex], sequence.Titles[op.TitleIndex+1:]...)
		case "add_marker":
			if op.Marker == nil {
				return nil, editTimelineOut{}, errors.New("add_marker requires marker")
			}
			sequence.Markers = append(sequence.Markers, *op.Marker)
		case "update_marker":
			if op.Marker == nil || op.MarkerIndex < 0 || op.MarkerIndex >= len(sequence.Markers) {
				return nil, editTimelineOut{}, errors.New("update_marker requires a valid marker_index and marker")
			}
			sequence.Markers[op.MarkerIndex] = *op.Marker
		case "remove_marker":
			if op.MarkerIndex < 0 || op.MarkerIndex >= len(sequence.Markers) {
				return nil, editTimelineOut{}, errors.New("remove_marker requires a valid marker_index")
			}
			sequence.Markers = append(sequence.Markers[:op.MarkerIndex], sequence.Markers[op.MarkerIndex+1:]...)
		case "set_settings":
			if op.Settings == nil {
				return nil, editTimelineOut{}, errors.New("set_settings requires settings")
			}
			applyTimelineSettings(sequence, *op.Settings)
		default:
			return nil, editTimelineOut{}, fmt.Errorf("unknown timeline action %q", op.Action)
		}
	}
	if err := graph.validateDraft(); err != nil {
		return nil, editTimelineOut{}, err
	}
	graph.Execute, graph.AllowTranslation = false, false
	raw, err := json.MarshalIndent(graph, "", "  ")
	if err != nil {
		return nil, editTimelineOut{}, err
	}
	newRevision, err := store.SaveWorkflow(in.ExpectedRevision, raw)
	if err != nil {
		return nil, editTimelineOut{}, err
	}
	out.Revision = newRevision
	return nil, out, nil
}

func findClipID(clips []sequenceClip, id string) int {
	for i := range clips {
		if clips[i].ID == id {
			return i
		}
	}
	return -1
}

func applyTimelineSettings(n *flowNode, patch timelineSettingsPatch) {
	if patch.Aspect != nil {
		n.Aspect = *patch.Aspect
	}
	if patch.FPS != nil {
		n.FPS = *patch.FPS
	}
	if patch.Look != nil {
		n.Look = *patch.Look
	}
	if patch.Adjust != nil {
		n.Adjust = patch.Adjust
	}
	if patch.ClearAdjust {
		n.Adjust = nil
	}
	if patch.Captions != nil {
		n.Captions = patch.Captions
	}
	if patch.ClearCaptions {
		n.Captions = nil
	}
	if patch.RangeInMs != nil {
		n.RangeIn = *patch.RangeInMs
	}
	if patch.RangeOutMs != nil {
		n.RangeOut = *patch.RangeOutMs
	}
	if patch.Tracks != nil {
		n.Tracks = append([]sequenceTrackState(nil), (*patch.Tracks)...)
	}
	if patch.VideoTracks != nil {
		n.VideoTracks = *patch.VideoTracks
	}
	if patch.AudioTracks != nil {
		n.AudioTracks = *patch.AudioTracks
	}
}
