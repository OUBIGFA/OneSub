package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const timelineEditingGuide = `# OneSub timeline editing

Use read_timeline before editing. When a matching OneSub desktop window is open, read_timeline, edit_timeline, and timeline_checkpoint route live to that window with full Ctrl+Z undo; otherwise provide an absolute path to a closed .onesub project. The response contains the current workflow revision, source input IDs, stable clip IDs, titles, markers, and track settings.

Call edit_timeline with that revision as expected_revision (use dry_run: true to preview diff and duration without saving). Every edit is checked as one transaction. A stale revision, an unknown clip ID, an invalid source or track, or overlapping clips rejects the whole request and leaves the project unchanged.

Operations are add_clip, update_clip, remove_clip, split_clip, roll_edit, slip_clip, slide_clip, replace_clip_source, ripple_delete_ranges, set_clip_audio, set_clip_color, add_adjustment_layer, compound_clips, break_apart_compound, add_title, update_title, remove_title, add_marker, update_marker, remove_marker, and set_settings. Time fields accept milliseconds, durations ("12.5s", "1m4.2s"), timecodes ("00:01:04.200"), frames ("375f"), or semantic anchors ("playhead", "cut:c2.end+500ms", "caption:3.start", "marker:Intro", "beat:8"). Clip updates replace the full clip object returned by read_timeline and keep its id. Timeline edits only save a workflow revision and never render, transcribe, translate, or call a provider.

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
	Action       string                 `json:"action" jsonschema:"timeline operation: add_clip, update_clip, remove_clip, split_clip, roll_edit, slip_clip, slide_clip, replace_clip_source, ripple_delete_ranges, set_clip_audio, set_clip_color, add_adjustment_layer, compound_clips, break_apart_compound, add_title, update_title, remove_title, add_marker, update_marker, remove_marker, or set_settings"`
	ClipID       string                 `json:"clip_id,omitempty"`
	ClipIDs      []string               `json:"clip_ids,omitempty"`
	Clip         *sequenceClip          `json:"clip,omitempty"`
	At           string                 `json:"at,omitempty" jsonschema:"semantic time anchor or duration (e.g. 'playhead', 'cut:c2.end+500ms', '12.5s', '00:01:04.200', '375f')"`
	AtMs         *int64                 `json:"at_ms,omitempty"`
	DeltaMs      int64                  `json:"delta_ms,omitempty"`
	NewSource    *int                   `json:"new_source,omitempty"`
	Ranges       []unifiedTimelineRange `json:"ranges,omitempty"`
	Gain         *float64               `json:"gain,omitempty"`
	Muted        *bool                  `json:"muted,omitempty"`
	EQ           *string                `json:"eq,omitempty"`
	Duck         *bool                  `json:"duck,omitempty"`
	Denoise      *bool                  `json:"denoise,omitempty"`
	DenoiseAmt   *float64               `json:"denoise_amount,omitempty"`
	VoiceEnhance *bool                  `json:"voice_enhance,omitempty"`
	Look         *string                `json:"look,omitempty"`
	Adjust       *sequenceAdjust        `json:"adjust,omitempty"`
	LUTPath      *string                `json:"lut_path,omitempty"`
	LUTIntensity *float64               `json:"lut_intensity,omitempty"`
	TitleIndex   int                    `json:"title_index,omitempty"`
	Title        *sequenceTitle         `json:"title,omitempty"`
	MarkerIndex  int                    `json:"marker_index,omitempty"`
	Marker       *sequenceMarker        `json:"marker,omitempty"`
	Settings     *timelineSettingsPatch `json:"settings,omitempty"`
}

type editTimelineIn struct {
	Path             string                  `json:"project_path,omitempty" jsonschema:"absolute path of a .onesub project; omitted or matching an open desktop window routes live"`
	ExpectedRevision int64                   `json:"expected_revision" jsonschema:"revision returned by read_timeline; use zero only for a project with no workflow revisions"`
	SequenceID       string                  `json:"sequence_id" jsonschema:"sequence node ID from read_timeline"`
	DryRun           bool                    `json:"dry_run,omitempty" jsonschema:"validate and return preview diff without modifying the project"`
	Operations       []timelineEditOperation `json:"operations" jsonschema:"1 to 500 ordered all-or-nothing timeline operations"`
}

type editTimelineOut struct {
	Revision         int64    `json:"revision"`
	SequenceID       string   `json:"sequence_id"`
	DryRun           bool     `json:"dry_run,omitempty"`
	LiveWindow       bool     `json:"live_window,omitempty"`
	DurationBeforeMs int64    `json:"duration_before_ms,omitempty"`
	DurationAfterMs  int64    `json:"duration_after_ms,omitempty"`
	ChangedClipIDs   []string `json:"changed_clip_ids,omitempty"`
	RemovedClipIDs   []string `json:"removed_clip_ids,omitempty"`
	AddedClipIDs     []string `json:"added_clip_ids,omitempty"`
}

func (s mcpServer) addTimelineMCP(server *mcp.Server) {
	no := false
	mcp.AddTool(server, &mcp.Tool{Name: "read_timeline", Description: "Read the editable multi-track timeline (routes automatically to an open OneSub window when active, or reads a closed .onesub file) with stable clip IDs, source inputs, titles, markers, and workflow revision", Annotations: &mcp.ToolAnnotations{Title: "Read timeline", ReadOnlyHint: true, OpenWorldHint: &no}}, s.readTimeline)
	mcp.AddTool(server, &mcp.Tool{Name: "edit_timeline", Description: "Apply all-or-nothing timeline edits (supports dry_run, semantic time anchors, precision Roll/Slip/Slide, audio/color/LUT/adjustment/compound ops, and live window Ctrl+Z undo when open)", Annotations: &mcp.ToolAnnotations{Title: "Edit timeline", DestructiveHint: &no, OpenWorldHint: &no}}, s.editTimeline)
	mcp.AddTool(server, &mcp.Tool{Name: "peek_frame", Description: "Extract a single PNG frame from a media file at a timestamp, optionally overlaying broadcast/TikTok/Reels/Shorts safe-zone guides for visual verification", Annotations: &mcp.ToolAnnotations{Title: "Peek video frame", ReadOnlyHint: true, OpenWorldHint: &no}}, s.peekFrame)
	mcp.AddTool(server, &mcp.Tool{Name: "peek_media_grid", Description: "Generate a tiled thumbnail contact sheet PNG across a media clip or time range for visual inspection", Annotations: &mcp.ToolAnnotations{Title: "Peek media grid", ReadOnlyHint: true, OpenWorldHint: &no}}, s.peekMediaGrid)
	mcp.AddTool(server, &mcp.Tool{Name: "analyze_media", Description: "Run cached local media forensics (silences, speech ranges, scene cuts, beat onsets, EBU R128 loudness, and per-second audio levels)", Annotations: &mcp.ToolAnnotations{Title: "Analyze media", ReadOnlyHint: true, OpenWorldHint: &no}}, s.analyzeMedia)
	mcp.AddTool(server, &mcp.Tool{Name: "timeline_checkpoint", Description: "Save, list, restore, or delete named timeline checkpoints on the open OneSub window or a closed .onesub project", Annotations: &mcp.ToolAnnotations{Title: "Timeline checkpoint", DestructiveHint: &no, OpenWorldHint: &no}}, s.timelineCheckpoint)
	mcp.AddTool(server, &mcp.Tool{Name: "measure_loudness", Description: "Measure EBU R128 integrated loudness (LUFS), loudness range, and true peak (dBTP) for a media file or slice, with suggested normalization gain", Annotations: &mcp.ToolAnnotations{Title: "Measure loudness", ReadOnlyHint: true, OpenWorldHint: &no}}, s.measureLoudness)
	mcp.AddTool(server, &mcp.Tool{Name: "sync_audio_clips", Description: "Compute verified alignment offset between a reference clip and target clip via waveform cross-correlation or BWF/SMPTE source timecode", Annotations: &mcp.ToolAnnotations{Title: "Sync audio clips", ReadOnlyHint: true, OpenWorldHint: &no}}, s.syncAudioClips)
	mcp.AddTool(server, &mcp.Tool{Name: "export_timeline_exchange", Description: "Export a sequence timeline to Final Cut Pro XML 1.10 (.fcpxml) or OpenTimelineIO (.otio) for NLE handoff", Annotations: &mcp.ToolAnnotations{Title: "Export FCPXML or OTIO", DestructiveHint: &no, OpenWorldHint: &no}}, s.exportTimelineExchange)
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
	return timelineOut{Revision: revision, SequenceID: sequence.ID, SequenceName: sequence.Name, Inputs: inputs, Clips: clips, Titles: titles, Markers: markers, Captions: sequence.Captions, Aspect: sequence.Aspect, FPS: sequence.FPS, Look: sequence.Look, Adjust: sequence.Adjust, RangeInMs: sequence.RangeIn, RangeOutMs: sequence.RangeOut, Tracks: sequence.Tracks, VideoTracks: vTracks, AudioTracks: aTracks, DurationMs: duration, Operations: supportedTimelineOps}
}

func (s mcpServer) readTimeline(ctx context.Context, req *mcp.CallToolRequest, in readTimelineIn) (*mcp.CallToolResult, timelineOut, error) {
	if in.Revision == 0 {
		if live, ok := discoverLiveWindow(ctx, s.tools.dataRoot, in.Path); ok {
			if st, err := live.State(ctx); err == nil {
				if in.SequenceID == "" || st.Timeline.SequenceID == in.SequenceID {
					return nil, st.Timeline, nil
				}
			}
		}
	}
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
	if live, ok := discoverLiveWindow(ctx, s.tools.dataRoot, in.Path); ok {
		out, err := live.EditTimeline(ctx, in)
		if err != nil {
			return nil, editTimelineOut{}, err
		}
		return nil, out, nil
	}
	store, head, graph, err := loadWorkflowGraph(in.Path, 0)
	if err != nil {
		return nil, editTimelineOut{}, err
	}
	defer store.Close()
	if !in.DryRun && head != in.ExpectedRevision {
		return nil, editTimelineOut{}, errors.New("workflow revision conflict; read_timeline again")
	}
	sequence, err := findTimelineNode(&graph, in.SequenceID)
	if err != nil {
		return nil, editTimelineOut{}, err
	}
	var captions []subtitle.Cue
	if snap, snapErr := store.Snapshot(); snapErr == nil {
		captions = snap.Document.Cues
	}
	anchorCtx := timelineAnchorContext{
		FPS:        sequenceFPS(sequence.FPS),
		DurationMs: sequenceDurationMs(sequence),
		RangeInMs:  sequence.RangeIn,
		RangeOutMs: sequence.RangeOut,
		Clips:      sequence.Clips,
		Markers:    sequence.Markers,
		Captions:   captions,
	}
	out, err := applyTimelineOps(sequence, &graph, in.Operations, anchorCtx, in.DryRun)
	if err != nil {
		return nil, editTimelineOut{}, err
	}
	if in.DryRun {
		out.Revision = head
		return nil, out, nil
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

type peekFrameIn struct {
	MediaPath  string `json:"media_path" jsonschema:"absolute path to a video file"`
	AtMs       int64  `json:"at_ms" jsonschema:"timestamp in milliseconds"`
	OutputPath string `json:"output_path,omitempty" jsonschema:"destination PNG path; defaults inside OneSub cache"`
	MaxWidth   int    `json:"max_width,omitempty" jsonschema:"optional max width in pixels (default 960)"`
	SafeZone   string `json:"safe_zone,omitempty" jsonschema:"optional overlay: broadcast, tiktok, reels, or shorts"`
}

type peekFrameOut struct {
	OutputPath string `json:"output_path"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	SafeZone   string `json:"safe_zone,omitempty"`
}

func (s mcpServer) peekFrame(ctx context.Context, req *mcp.CallToolRequest, in peekFrameIn) (*mcp.CallToolResult, peekFrameOut, error) {
	dest := strings.TrimSpace(in.OutputPath)
	if dest == "" {
		dest = filepath.Join(s.tools.dataRoot, "cache", "peek", fmt.Sprintf("frame-%d.png", in.AtMs))
	}
	maxW := in.MaxWidth
	if maxW <= 0 {
		maxW = 960
	}
	w, h, err := media.ExtractFrame(ctx, s.tools.ffmpeg, media.FrameExtractOptions{
		InputPath:  in.MediaPath,
		OutputPath: dest,
		AtMs:       in.AtMs,
		MaxWidth:   maxW,
		SafeZone:   in.SafeZone,
	})
	if err != nil {
		return nil, peekFrameOut{}, err
	}
	return nil, peekFrameOut{OutputPath: dest, Width: w, Height: h, SafeZone: in.SafeZone}, nil
}

type peekMediaGridIn struct {
	MediaPath  string `json:"media_path" jsonschema:"absolute path to a video file"`
	OutputPath string `json:"output_path,omitempty" jsonschema:"destination PNG path; defaults inside OneSub cache"`
	StartMs    int64  `json:"start_ms,omitempty"`
	EndMs      int64  `json:"end_ms,omitempty"`
	Cols       int    `json:"cols,omitempty"`
	Rows       int    `json:"rows,omitempty"`
	TileWidth  int    `json:"tile_width,omitempty"`
}

type peekMediaGridOut struct {
	OutputPath string `json:"output_path"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Frames     int    `json:"frames"`
}

func (s mcpServer) peekMediaGrid(ctx context.Context, req *mcp.CallToolRequest, in peekMediaGridIn) (*mcp.CallToolResult, peekMediaGridOut, error) {
	dest := strings.TrimSpace(in.OutputPath)
	if dest == "" {
		dest = filepath.Join(s.tools.dataRoot, "cache", "peek", "grid-"+filepath.Base(in.MediaPath)+".png")
	}
	w, h, n, err := media.ExtractContactSheet(ctx, s.tools.ffmpeg, s.tools.ffprobePath(), media.ContactSheetOptions{
		InputPath:  in.MediaPath,
		OutputPath: dest,
		StartMs:    in.StartMs,
		EndMs:      in.EndMs,
		Cols:       in.Cols,
		Rows:       in.Rows,
		TileWidth:  in.TileWidth,
	})
	if err != nil {
		return nil, peekMediaGridOut{}, err
	}
	return nil, peekMediaGridOut{OutputPath: dest, Width: w, Height: h, Frames: n}, nil
}

type analyzeMediaIn struct {
	MediaPath       string  `json:"media_path" jsonschema:"absolute path to a media file"`
	SilenceNoiseDB  float64 `json:"silence_noise_db,omitempty" jsonschema:"silence threshold in dB (default -35)"`
	SilenceMinSec   float64 `json:"silence_min_sec,omitempty" jsonschema:"minimum silence duration in seconds (default 0.6)"`
	IncludeScenes   bool    `json:"include_scenes,omitempty"`
	IncludeBeats    bool    `json:"include_beats,omitempty"`
	IncludeLoudness bool    `json:"include_loudness,omitempty"`
	IncludeLevels   bool    `json:"include_levels,omitempty"`
}

func (s mcpServer) analyzeMedia(ctx context.Context, req *mcp.CallToolRequest, in analyzeMediaIn) (*mcp.CallToolResult, media.MediaAnalysis, error) {
	cacheDir := filepath.Join(s.tools.dataRoot, "cache", "analysis")
	res, err := media.AnalyzeMedia(ctx, s.tools.ffmpeg, s.tools.ffprobePath(), cacheDir, in.MediaPath, media.MediaAnalysisOptions{
		SilenceNoiseDB:  in.SilenceNoiseDB,
		SilenceMinSec:   in.SilenceMinSec,
		IncludeScenes:   in.IncludeScenes,
		IncludeBeats:    in.IncludeBeats,
		IncludeLoudness: in.IncludeLoudness,
		IncludeLevels:   in.IncludeLevels,
	})
	return nil, res, err
}

type timelineCheckpointIn struct {
	Path   string `json:"project_path,omitempty" jsonschema:"absolute path of a .onesub project; omitted or matching open window routes live"`
	Action string `json:"action" jsonschema:"save, list, restore, or delete"`
	Name   string `json:"name,omitempty"`
	Note   string `json:"note,omitempty"`
}

func (s mcpServer) timelineCheckpoint(ctx context.Context, req *mcp.CallToolRequest, in timelineCheckpointIn) (*mcp.CallToolResult, checkpointResponse, error) {
	cpReq := checkpointRequest{Action: in.Action, Name: in.Name, Note: in.Note}
	if live, ok := discoverLiveWindow(ctx, s.tools.dataRoot, in.Path); ok {
		res, err := live.Checkpoint(ctx, cpReq)
		return nil, res, err
	}
	if err := workflowProjectPath(in.Path); err != nil {
		return nil, checkpointResponse{}, err
	}
	store, err := project.Open(in.Path)
	if err != nil {
		return nil, checkpointResponse{}, err
	}
	defer store.Close()
	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "save":
		rev, raw, err := store.Workflow(0)
		if err != nil || len(raw) == 0 {
			return nil, checkpointResponse{}, errors.New("project has no workflow timeline")
		}
		cp, err := store.SaveCheckpoint(in.Name, in.Note, rev, raw)
		if err != nil {
			return nil, checkpointResponse{}, err
		}
		return nil, checkpointResponse{Action: "save", Checkpoint: &cp, Revision: rev}, nil
	case "list":
		list, err := store.ListCheckpoints()
		return nil, checkpointResponse{Action: "list", Checkpoints: list}, err
	case "restore":
		cp, err := store.GetCheckpoint(in.Name)
		if err != nil {
			return nil, checkpointResponse{}, err
		}
		head, _, err := store.Workflow(0)
		if err != nil {
			return nil, checkpointResponse{}, err
		}
		newRev, err := store.SaveWorkflow(head, cp.Body)
		if err != nil {
			return nil, checkpointResponse{}, err
		}
		return nil, checkpointResponse{Action: "restore", Checkpoint: &cp, Revision: newRev}, nil
	case "delete":
		err := store.DeleteCheckpoint(in.Name)
		return nil, checkpointResponse{Action: "delete"}, err
	default:
		return nil, checkpointResponse{}, fmt.Errorf("unsupported checkpoint action %q", in.Action)
	}
}

type measureLoudnessIn struct {
	MediaPath       string  `json:"media_path"`
	InMs            int64   `json:"in_ms,omitempty"`
	DurationMs      int64   `json:"duration_ms,omitempty"`
	Preset          string  `json:"preset,omitempty" jsonschema:"streaming (-14), podcast (-16), broadcast_ebu (-23), broadcast_atsc (-24), or custom"`
	TargetLUFS      float64 `json:"target_lufs,omitempty"`
	MaxTruePeakDBTP float64 `json:"max_true_peak_dbtp,omitempty"`
}

type measureLoudnessOut struct {
	Measurement   media.LoudnessMeasurement   `json:"measurement"`
	Normalization media.LoudnessNormalization `json:"normalization"`
}

func (s mcpServer) measureLoudness(ctx context.Context, req *mcp.CallToolRequest, in measureLoudnessIn) (*mcp.CallToolResult, measureLoudnessOut, error) {
	m, err := media.MeasureLoudness(ctx, s.tools.ffmpeg, in.MediaPath, in.InMs, in.DurationMs)
	if err != nil {
		return nil, measureLoudnessOut{}, err
	}
	opts := media.LoudnessOptions{
		Enabled:         true,
		Preset:          in.Preset,
		TargetLUFS:      in.TargetLUFS,
		TruePeakEnabled: true,
		MaxTruePeakDBTP: in.MaxTruePeakDBTP,
	}
	return nil, measureLoudnessOut{Measurement: m, Normalization: media.ComputeNormalizationGain(m, opts)}, nil
}

type syncAudioClipsIn struct {
	RefPath    string `json:"ref_path" jsonschema:"reference clip path (e.g. camera video/audio)"`
	TargetPath string `json:"target_path" jsonschema:"target audio clip path to align"`
	Method     string `json:"method,omitempty" jsonschema:"waveform (default) or timecode"`
}

func (s mcpServer) syncAudioClips(ctx context.Context, req *mcp.CallToolRequest, in syncAudioClipsIn) (*mcp.CallToolResult, media.SyncResult, error) {
	if strings.EqualFold(strings.TrimSpace(in.Method), media.SyncMethodTimecode) {
		res, err := media.SyncByTimecode(ctx, s.tools.ffprobePath(), in.RefPath, in.TargetPath)
		return nil, res, err
	}
	res, err := media.SyncByWaveform(ctx, s.tools.ffmpeg, in.RefPath, in.TargetPath, media.WaveformSyncOptions{})
	return nil, res, err
}

type exportTimelineExchangeIn struct {
	Path       string `json:"project_path" jsonschema:"absolute path of a .onesub project"`
	SequenceID string `json:"sequence_id,omitempty"`
	Format     string `json:"format" jsonschema:"fcpxml or otio"`
	OutputPath string `json:"output_path" jsonschema:"destination .fcpxml or .otio file path"`
}

type exportTimelineExchangeOut struct {
	Format     string `json:"format"`
	OutputPath string `json:"output_path"`
	SizeBytes  int64  `json:"size_bytes"`
}

func (s mcpServer) exportTimelineExchange(ctx context.Context, req *mcp.CallToolRequest, in exportTimelineExchangeIn) (*mcp.CallToolResult, exportTimelineExchangeOut, error) {
	store, _, graph, err := loadWorkflowGraph(in.Path, 0)
	if err != nil {
		return nil, exportTimelineExchangeOut{}, err
	}
	defer store.Close()
	seq, err := findTimelineNode(&graph, in.SequenceID)
	if err != nil {
		return nil, exportTimelineExchangeOut{}, err
	}
	snap, _ := store.Snapshot()
	nodes := map[string]flowNode{}
	for _, n := range graph.Nodes {
		nodes[n.ID] = n
	}
	inputs := make([]string, len(seq.Inputs))
	for i, id := range seq.Inputs {
		p := nodes[id].Path
		if p == "" && id == "video" {
			p = snap.Manifest.MediaPath
		}
		inputs[i] = p
	}
	w, h := sequenceFrame(seq.Aspect, 1920, 1080)
	nBytes, err := writeTimelineExchange(in.Format, in.OutputPath, *seq, inputs, snap.Document.Cues, w, h, sequenceFPS(seq.FPS))
	if err != nil {
		return nil, exportTimelineExchangeOut{}, err
	}
	return nil, exportTimelineExchangeOut{Format: strings.ToLower(in.Format), OutputPath: in.OutputPath, SizeBytes: nBytes}, nil
}

func (t toolset) ffprobePath() string {
	if v := os.Getenv("ONESUB_FFPROBE"); v != "" {
		return v
	}
	return filepath.Join(filepath.Dir(t.ffmpeg), "ffprobe.exe")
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
