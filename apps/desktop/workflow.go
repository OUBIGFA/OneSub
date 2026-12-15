package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A span references an input by index, so the same source can appear repeatedly.
type flowSpan struct {
	Source int   `json:"source,omitempty"`
	Start  int64 `json:"start_ms"`
	End    int64 `json:"end_ms"`
	timing *sequenceClip
}

type flowNode struct {
	ID       string                 `json:"id"`
	Kind     string                 `json:"kind" jsonschema:"media, subtitles, transcribe, translate, edit, sequence, autocut, project, speak, dub, mix, soundtrack, compose, story(audio then videos), overlay(background then foreground)"`
	Name     string                 `json:"name,omitempty" jsonschema:"optional custom display name for media clips"`
	Clips    []sequenceClip         `json:"clips,omitempty" jsonschema:"sequence: placed video and audio clips"`
	Position *canvasPoint           `json:"position,omitempty" jsonschema:"workspace position, independent of overlay coordinates"`
	Inputs   []string               `json:"inputs,omitempty" jsonschema:"ordered upstream node IDs"`
	Path     string                 `json:"path,omitempty" jsonschema:"absolute input file for media or subtitles"`
	Language string                 `json:"language,omitempty" jsonschema:"source language for transcribe, target for translate, or speech language code"`
	Text     string                 `json:"text,omitempty" jsonschema:"plain text for speak"`
	Model    string                 `json:"model,omitempty" jsonschema:"speech: windows (default), moss-tts-nano, qwen3-tts-1.7b, qwen3-tts-0.6b, dots-tts-soar (voice cloning), audiocpp:local_model or comfy:local_template"`
	Style    string                 `json:"style,omitempty" jsonschema:"speech delivery instructions for 1.7B CustomVoice or a local ComfyUI template"`
	Voice    string                 `json:"voice,omitempty" jsonschema:"voice name for the selected speech model, or clone:<id> from cloned_voices for a cloning model"`
	Rate     int                    `json:"rate,omitempty" jsonschema:"speech rate from -10 to 10"`
	Pitch    int                    `json:"pitch,omitempty" jsonschema:"speech pitch in semitones from -12 to 12"`
	LevelDB  int                    `json:"level_db,omitempty" jsonschema:"speech gain in dB from -36 to 12"`
	Tuning   map[string]voiceTuning `json:"tuning,omitempty" jsonschema:"dub: custom rate, pitch and gain by one-based source line"`
	Spans    []flowSpan             `json:"spans,omitempty" jsonschema:"edit: ordered half-open source ranges in milliseconds"`
	Gains    []float64              `json:"gains,omitempty" jsonschema:"mix: linear volume per input, default 1"`
	Mode     string                 `json:"mode,omitempty" jsonschema:"compose: soft or hard"`
	Width    int                    `json:"width,omitempty" jsonschema:"overlay width in pixels, default 320"`
	X        int                    `json:"x,omitempty"`
	Y        int                    `json:"y,omitempty"`
	Voices   map[string]string      `json:"voices,omitempty" jsonschema:"dub: voice overrides keyed by one-based subtitle number"`
	Roles    map[string]string      `json:"roles,omitempty" jsonschema:"dub: voice per speaker ID"`
	Speakers map[string]string      `json:"speakers,omitempty" jsonschema:"dub: speaker ID per one-based source line"`
	Titles   []sequenceTitle        `json:"titles,omitempty" jsonschema:"sequence: text titles drawn over the picture"`
	Captions *sequenceCaptions      `json:"captions,omitempty" jsonschema:"sequence: subtitles that follow the V1 cut and are drawn over the picture"`
	Aspect   string                 `json:"aspect,omitempty" jsonschema:"sequence: frame 16:9, 9:16, 1:1 or 4:3; empty follows V1"`
	FPS      int                    `json:"fps,omitempty" jsonschema:"sequence: frame rate 24, 25, 30 or 60; default 30"`
	Look     string                 `json:"look,omitempty" jsonschema:"sequence: color style film, golden, coast, faded or mono; empty keeps the source"`
	Adjust   *sequenceAdjust        `json:"adjust,omitempty" jsonschema:"sequence: global brightness, contrast, saturation, warmth and vignette"`
	Markers  []sequenceMarker       `json:"markers,omitempty" jsonschema:"sequence: named timeline markers"`
	RangeIn  int64                  `json:"range_in_ms,omitempty" jsonschema:"sequence: active range start in milliseconds"`
	RangeOut int64                  `json:"range_out_ms,omitempty" jsonschema:"sequence: active range end in milliseconds"`
	Tracks   []sequenceTrackState   `json:"tracks,omitempty" jsonschema:"sequence: per-lane hidden, muted and locked flags"`
	VideoTracks int                 `json:"video_tracks,omitempty" jsonschema:"sequence: number of video tracks (>=2, default 2)"`
	AudioTracks int                 `json:"audio_tracks,omitempty" jsonschema:"sequence: number of audio tracks (>=2, default 2)"`
}

type workflowInput struct {
	Nodes            []flowNode `json:"nodes"`
	Targets          []string   `json:"targets" jsonschema:"run only these IDs and their dependencies"`
	OutputDir        string     `json:"output_dir" jsonschema:"existing absolute directory for new results"`
	Execute          bool       `json:"execute,omitempty" jsonschema:"default false previews dependencies without generating files"`
	AllowTranslation bool       `json:"allow_translation,omitempty" jsonschema:"authorize sending text to configured paid translation service"`
}

type workflowResult struct {
	Order    []string          `json:"order"`
	Files    map[string]string `json:"files"`
	External []string          `json:"external,omitempty"`
}

var flowID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// Drafts can have open sockets, but every target must be selectable and
// every placed clip must address a real socket, including after a reload.
func (in workflowInput) validateDraft() error {
	if len(in.Targets) == 0 || len(in.Nodes) == 0 || len(in.Nodes) > 512 {
		return errors.New("invalid graph size or targets")
	}
	ids := map[string]bool{}
	for _, n := range in.Nodes {
		if !flowID.MatchString(n.ID) || ids[n.ID] || len(n.Inputs) > 512 {
			return errors.New("invalid workflow node")
		}
		ids[n.ID] = true
		if n.Kind == "speak" || n.Kind == "dub" {
			if err := n.validateSpeechModel(); err != nil {
				return err
			}
		}
		if n.Kind == "sequence" && len(n.Clips) > 0 {
			if err := validateSequence(n.Clips, strings.Repeat("M", len(n.Inputs))); err != nil {
				return err
			}
		}
		if n.Kind == "sequence" {
			if err := n.validateSequenceSettings(); err != nil {
				return err
			}
		}
	}
	for _, id := range in.Targets {
		if !ids[id] {
			return fmt.Errorf("unknown output %q", id)
		}
	}
	return nil
}

// Resolve dependencies before doing any costly work. A disconnected draft may
// still be incomplete when the user runs a different output.
func (in workflowInput) plan() ([]flowNode, error) {
	if len(in.Targets) == 0 || len(in.Nodes) > 512 {
		return nil, errors.New("select an output and use at most 512 nodes")
	}
	nodes := map[string]flowNode{}
	for _, n := range in.Nodes {
		if !flowID.MatchString(n.ID) || nodes[n.ID].ID != "" {
			return nil, fmt.Errorf("invalid or duplicate node ID %q", n.ID)
		}
		nodes[n.ID] = n
	}
	types := map[string]string{}
	var order []flowNode
	var visit func(string) error
	visit = func(id string) error {
		if types[id] == "pending" {
			return fmt.Errorf("cycle at %s", id)
		}
		if types[id] != "" {
			return nil
		}
		n, ok := nodes[id]
		if !ok {
			return fmt.Errorf("unknown input %q", id)
		}
		types[id] = "pending"
		var ports string
		for _, p := range n.Inputs {
			if err := visit(p); err != nil {
				return err
			}
			ports += types[p]
		}
		out, err := n.validate(ports)
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		types[id] = out
		order = append(order, n)
		return nil
	}
	for _, t := range in.Targets {
		if err := visit(t); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// Port types: M media, E edited media with a source map, S subtitles, A audio.
func (n flowNode) validate(ports string) (string, error) {
	mediaPorts := strings.ReplaceAll(ports, "E", "M")
	switch n.Kind {
	case "sequence":
		if strings.Trim(mediaPorts, "MA") == "" {
			if err := n.validateSequenceSettings(); err != nil {
				return "", err
			}
			return "E", validateSequence(n.Clips, mediaPorts)
		}
	case "media", "subtitles":
		if ports == "" {
			if err := mcpInputFile(n.Path); err != nil {
				return "", err
			}
			if n.Kind == "media" {
				return "M", nil
			}
			return "S", nil
		}
	case "transcribe":
		if mediaPorts == "M" || ports == "A" {
			return "S", nil
		}
	case "translate":
		if ports == "S" {
			return "S", nil
		}
	case "project":
		if ports == "SE" {
			return "S", nil
		}
	case "autocut":
		if mediaPorts == "MS" {
			return "E", nil
		}
	case "edit":
		if len(n.Spans) == 0 {
			return "", errors.New("empty edit")
		}
		for _, r := range n.Spans {
			if r.Source < 0 || r.Source >= len(ports) || r.Start < 0 || r.End <= r.Start {
				return "", errors.New("invalid source range")
			}
		}
		if strings.Trim(mediaPorts, "M") == "" {
			return "E", nil
		}
	case "speak", "dub":
		if err := n.validateSpeechModel(); err != nil {
			return "", err
		}
		if n.Kind == "speak" && ports == "" && strings.TrimSpace(n.Text) != "" || n.Kind == "dub" && (ports == "S" || ports == "SE") {
			return "A", nil
		}
	case "mix":
		if len(n.Gains) != 0 && len(n.Gains) != len(ports) {
			return "", errors.New("one gain per track required")
		}
		for _, g := range n.Gains {
			if g < 0 || g > 16 {
				return "", errors.New("gain outside 0..16")
			}
		}
		if ports != "" && strings.Trim(mediaPorts, "AM") == "" {
			return "A", nil
		}
	case "soundtrack":
		if mediaPorts == "MA" {
			return "M", nil
		}
	case "story":
		if len(ports) >= 2 && ports[0] == 'A' && strings.Trim(mediaPorts[1:], "M") == "" {
			return "M", nil
		}
	case "overlay":
		if mediaPorts == "MM" && n.Width >= 0 && n.Width <= 16384 {
			return "M", nil
		}
	case "compose":
		if mediaPorts == "MS" && (n.Mode == "" || n.Mode == "soft" || n.Mode == "hard") {
			return "M", nil
		}
	}
	return "", fmt.Errorf("invalid %s node or input types %q", n.Kind, ports)
}

type workflowProjectInput struct {
	Path     string         `json:"project_path" jsonschema:"absolute path of a closed .onesub project"`
	Revision int64          `json:"revision,omitempty" jsonschema:"read this revision or zero for latest; required current revision when saving"`
	Graph    *workflowInput `json:"graph,omitempty" jsonschema:"omit to read; supply to append a revision without executing"`
}

type workflowProjectResult struct {
	Revision int64          `json:"revision"`
	Graph    *workflowInput `json:"graph,omitempty"`
}

// Use the same writer lock as the desktop. Loading an older revision and
// saving it at the current head restores a graph without erasing later work.
func (s mcpServer) projectWorkflow(ctx context.Context, req *mcp.CallToolRequest, in workflowProjectInput) (*mcp.CallToolResult, workflowProjectResult, error) {
	var out workflowProjectResult
	if !filepath.IsAbs(in.Path) || !strings.EqualFold(filepath.Ext(in.Path), ".onesub") {
		return nil, out, errors.New("absolute .onesub project path required")
	}
	store, err := project.Open(in.Path)
	if err != nil {
		return nil, out, err
	}
	defer store.Close()
	if in.Graph == nil {
		var raw []byte
		out.Revision, raw, err = store.Workflow(in.Revision)
		if err == nil && len(raw) > 0 {
			err = json.Unmarshal(raw, &out.Graph)
		}
	} else {
		if err := in.Graph.validateDraft(); err != nil {
			return nil, out, err
		}
		in.Graph.Execute, in.Graph.AllowTranslation = false, false
		raw, e := json.MarshalIndent(in.Graph, "", "  ")
		if e != nil {
			return nil, out, e
		}
		out.Revision, err = store.SaveWorkflow(in.Revision, raw)
		out.Graph = in.Graph
	}
	return nil, out, err
}

func (s mcpServer) runWorkflow(ctx context.Context, req *mcp.CallToolRequest, in workflowInput) (*mcp.CallToolResult, workflowResult, error) {
	out := workflowResult{Files: map[string]string{}}
	nodes, err := in.plan()
	if err != nil {
		return nil, out, err
	}
	for _, n := range nodes {
		out.Order = append(out.Order, n.ID)
		if n.Kind == "translate" {
			out.External = append(out.External, n.ID)
		}
	}
	if !filepath.IsAbs(in.OutputDir) {
		return nil, out, errors.New("absolute output directory required")
	}
	if stat, e := os.Stat(in.OutputDir); e != nil || !stat.IsDir() {
		return nil, out, errors.New("output directory not found")
	}
	if !in.Execute {
		return nil, out, nil
	}
	if len(out.External) > 0 && !in.AllowTranslation {
		return nil, out, errors.New("translation requires allow_translation")
	}
	dir, err := os.MkdirTemp(in.OutputDir, "OneSub-")
	if err != nil {
		return nil, out, err
	}
	maps := map[string][]flowSpan{}
	// A timing-only dependency must not trigger a full video encode for
	// each voice change. A shared video target still renders exactly once.
	needFile := map[string]bool{}
	for _, id := range in.Targets {
		needFile[id] = true
	}
	for _, n := range nodes {
		for j, id := range n.Inputs {
			if j != 1 || n.Kind != "dub" && n.Kind != "project" {
				needFile[id] = true
			}
		}
	}
	for i, n := range nodes {
		if err = ctx.Err(); err != nil {
			return nil, out, err
		}
		progress(ctx, req, float64(i), float64(len(nodes)), n.ID)
		if n.Kind == "sequence" && !needFile[n.ID] {
			maps[n.ID] = sequenceSpans(n.Clips)
			continue
		}
		if n.Kind == "dub" && len(n.Inputs) == 2 {
			n.Spans = maps[n.Inputs[1]]
		}
		var paths []string
		for _, id := range n.Inputs {
			paths = append(paths, out.Files[id])
		}
		base := filepath.Join(dir, "node-"+n.ID)
		path := n.Path
		switch n.Kind {
		case "media", "subtitles":
		case "transcribe", "translate":
			var sub subtitleOut
			if n.Kind == "transcribe" {
				_, sub, err = s.transcribe(ctx, req, transcribeIn{MediaPath: paths[0], Language: n.Language, Format: "srt", OutputDir: dir})
			} else {
				_, sub, err = s.translate(ctx, req, translateIn{SubtitlePath: paths[0], TargetLanguage: n.Language, OutputPath: base + filepath.Ext(paths[0])})
			}
			path = sub.SubtitlePath
		case "compose":
			if n.Mode == "" {
				n.Mode = "soft"
			}
			path = base + ".mp4"
			_, _, err = s.composeVideo(ctx, req, composeVideoIn{MediaPath: paths[0], SubtitlePath: paths[1], OutputPath: path, Mode: n.Mode})
		case "project":
			path = base + ".srt"
			var doc subtitle.Document
			doc, _, err = s.readDocument(ctx, paths[0])
			if err == nil {
				err = projectLines(path, doc.Cues, maps[n.Inputs[1]])
			}
		default:
			path, maps[n.ID], err = s.renderNode(ctx, n, paths, base)
		}
		if err != nil {
			return nil, out, fmt.Errorf("%s (%s): %w", n.ID, n.Kind, err)
		}
		out.Files[n.ID] = path
	}
	return nil, out, nil
}
