package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/imagegen"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/onebot"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/weftbase/weft"
)

// A span references an input by index, so the same source can appear repeatedly.
type flowSpan struct {
	Source int   `json:"source,omitempty"`
	Start  int64 `json:"start_ms"`
	End    int64 `json:"end_ms"`
	timing *sequenceClip
}

type flowNode struct {
	Midi        *midiTake              `json:"midi,omitempty"`
	SoundID     string                 `json:"sound_id,omitempty"`
	ID          string                 `json:"id"`
	Kind        string                 `json:"kind" jsonschema:"media, subtitles, text, script, image, director, transcribe, translate, edit, sequence, autocut, project, speak, dub, mix, soundtrack, compose, story(audio then videos), overlay(background then foreground)"`
	Name        string                 `json:"name,omitempty" jsonschema:"optional custom display name for nodes and media clips"`
	Clips       []sequenceClip         `json:"clips,omitempty" jsonschema:"sequence: placed video and audio clips"`
	Position    *canvasPoint           `json:"position,omitempty" jsonschema:"workspace position, independent of overlay coordinates"`
	Inputs      []string               `json:"inputs,omitempty" jsonschema:"ordered upstream node IDs"`
	Path        string                 `json:"path,omitempty" jsonschema:"absolute input file for media or subtitles"`
	Language    string                 `json:"language,omitempty" jsonschema:"source language for transcribe, target for translate, or speech language code"`
	Text        string                 `json:"text,omitempty" jsonschema:"plain text for speak, or prompt/content for text, script, image and director"`
	Provider    string                 `json:"provider,omitempty" jsonschema:"optional model service provider ID for text, script, image or director nodes"`
	System      string                 `json:"system,omitempty" jsonschema:"optional system/style instruction for text, script or director nodes"`
	OutputText  string                 `json:"output_text,omitempty" jsonschema:"latest generated text/script output"`
	Shots       []scriptShot           `json:"shots,omitempty" jsonschema:"script/director: structured storyboard shots"`
	Takes       []nodeTake             `json:"takes,omitempty" jsonschema:"multi-version execution takes (v1/v2...)"`
	ActiveTake  int                    `json:"active_take,omitempty" jsonschema:"selected take index inside Takes"`
	Stale       bool                   `json:"stale,omitempty" jsonschema:"true when an upstream dependency changed after last execution"`
	StaleReason string                 `json:"stale_reason,omitempty" jsonschema:"human-readable reason why this node needs rerun"`
	DurationMs  int64                  `json:"duration_ms,omitempty" jsonschema:"image: still video duration in ms (default 4000)"`
	Model       string                 `json:"model,omitempty" jsonschema:"speech or AI model ID"`
	Style       string                 `json:"style,omitempty" jsonschema:"speech delivery instructions for 1.7B CustomVoice or a local ComfyUI template, or visual style for image/director"`
	Voice       string                 `json:"voice,omitempty" jsonschema:"voice name for the selected speech model, or clone:<id> from cloned_voices for a cloning model"`
	Rate        int                    `json:"rate,omitempty" jsonschema:"speech rate from -10 to 10"`
	Pitch       int                    `json:"pitch,omitempty" jsonschema:"speech pitch in semitones from -12 to 12"`
	LevelDB     int                    `json:"level_db,omitempty" jsonschema:"speech gain in dB from -36 to 12"`
	Tuning      map[string]voiceTuning `json:"tuning,omitempty" jsonschema:"dub: custom rate, pitch and gain by one-based source line"`
	Spans       []flowSpan             `json:"spans,omitempty" jsonschema:"edit: ordered half-open source ranges in milliseconds"`
	Gains       []float64              `json:"gains,omitempty" jsonschema:"mix: linear volume per input, default 1"`
	Mode        string                 `json:"mode,omitempty" jsonschema:"compose: soft or hard; image: text-to-image or image-to-image"`
	Width       int                    `json:"width,omitempty" jsonschema:"overlay width in pixels, default 320"`
	X           int                    `json:"x,omitempty"`
	Y           int                    `json:"y,omitempty"`
	Voices      map[string]string      `json:"voices,omitempty" jsonschema:"dub: voice overrides keyed by one-based subtitle number"`
	Roles       map[string]string      `json:"roles,omitempty" jsonschema:"dub: voice per speaker ID"`
	Speakers    map[string]string      `json:"speakers,omitempty" jsonschema:"dub: speaker ID per one-based source line"`
	Titles      []sequenceTitle        `json:"titles,omitempty" jsonschema:"sequence: text titles drawn over the picture"`
	Captions    *sequenceCaptions      `json:"captions,omitempty" jsonschema:"sequence: subtitles that follow the V1 cut and are drawn over the picture"`
	Aspect      string                 `json:"aspect,omitempty" jsonschema:"sequence or image: frame 16:9, 9:16, 1:1 or 4:3; empty follows V1"`
	FPS         int                    `json:"fps,omitempty" jsonschema:"sequence: frame rate 24, 25, 30 or 60; default 30"`
	Look        string                 `json:"look,omitempty" jsonschema:"sequence: color style film, golden, coast, faded or mono; empty keeps the source"`
	Adjust      *sequenceAdjust        `json:"adjust,omitempty" jsonschema:"sequence: global brightness, contrast, saturation, warmth and vignette"`
	Markers     []sequenceMarker       `json:"markers,omitempty" jsonschema:"sequence: named timeline markers"`
	RangeIn     int64                  `json:"range_in_ms,omitempty" jsonschema:"sequence: active range start in milliseconds"`
	RangeOut    int64                  `json:"range_out_ms,omitempty" jsonschema:"sequence: active range end in milliseconds"`
	Tracks      []sequenceTrackState   `json:"tracks,omitempty" jsonschema:"sequence: per-lane hidden, muted and locked flags"`
	VideoTracks int                    `json:"video_tracks,omitempty" jsonschema:"sequence: number of video tracks (>=2, default 2)"`
	AudioTracks int                    `json:"audio_tracks,omitempty" jsonschema:"sequence: number of audio tracks (>=2, default 2)"`
}

type workflowInput struct {
	Sound            *soundDraft   `json:"soundbox,omitempty"`
	Nodes            []flowNode    `json:"nodes"`
	Targets          []string      `json:"targets" jsonschema:"run only these IDs and their dependencies"`
	OutputDir        string        `json:"output_dir" jsonschema:"existing absolute directory for new results"`
	Entities         []storyEntity `json:"entities,omitempty" jsonschema:"reusable character, scene and prop consistency cards"`
	Execute          bool          `json:"execute,omitempty" jsonschema:"default false previews dependencies without generating files"`
	AllowTranslation bool          `json:"allow_translation,omitempty" jsonschema:"authorize sending text to configured paid translation or AI generation services"`
	reuseFiles       map[string]string
	reuseTexts       map[string]string
	reuseShots       map[string][]scriptShot
}

type workflowResult struct {
	Order    []string                `json:"order"`
	Files    map[string]string       `json:"files"`
	Texts    map[string]string       `json:"texts,omitempty"`
	Shots    map[string][]scriptShot `json:"shots,omitempty"`
	External []string                `json:"external,omitempty"`
	Reused   []string                `json:"reused,omitempty"`
}

func canReuseNode(n flowNode, files map[string]string, targets []string) bool {
	if n.Stale || n.Kind == "media" || n.Kind == "subtitles" || slices.Contains(targets, n.ID) {
		return false
	}
	path := strings.TrimSpace(files[n.ID])
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && !st.IsDir() && st.Size() > 0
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

// Port types: M media, E edited media with a source map, S subtitles, A audio, T text.
func (n flowNode) validate(ports string) (string, error) {
	mediaPorts := strings.ReplaceAll(ports, "E", "M")
	switch n.Kind {
	case "text":
		if strings.Trim(ports, "TS") == "" && (strings.TrimSpace(n.Text) != "" || len(ports) > 0) {
			return "T", nil
		}
	case "script", "director":
		if strings.Trim(ports, "TS") == "" && (strings.TrimSpace(n.Text) != "" || len(ports) > 0 || len(n.Shots) > 0) {
			return "T", nil
		}
	case "image":
		if strings.Trim(mediaPorts, "TM") == "" && (strings.TrimSpace(n.Text) != "" || strings.Contains(ports, "T") || n.Path != "") {
			return "M", nil
		}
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
		if n.Kind == "speak" && (ports == "" && strings.TrimSpace(n.Text) != "" || ports == "T") || n.Kind == "dub" && (ports == "S" || ports == "SE") {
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
	return s.runWorkflowObserved(ctx, req, in, nil)
}

func (s mcpServer) runWorkflowObserved(ctx context.Context, req *mcp.CallToolRequest, in workflowInput, onNode func(id, stage string)) (*mcp.CallToolResult, workflowResult, error) {
	out := workflowResult{Files: map[string]string{}, Texts: map[string]string{}, Shots: map[string][]scriptShot{}}
	nodes, err := in.plan()
	if err != nil {
		return nil, out, err
	}
	for _, n := range nodes {
		out.Order = append(out.Order, n.ID)
		if nodeUsesExternalService(n) && in.reuseFiles[n.ID] == "" {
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
		return nil, out, errors.New("paid AI generation or translation requires allow_translation")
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
		if onNode != nil {
			onNode(n.ID, "running")
		}
		if n.Kind == "sequence" && !needFile[n.ID] {
			maps[n.ID] = sequenceSpans(n.Clips)
			if onNode != nil {
				onNode(n.ID, "done")
			}
			continue
		}
		if reused := in.reuseFiles[n.ID]; reused != "" {
			if st, statErr := os.Stat(reused); statErr == nil && !st.IsDir() && st.Size() > 0 {
				out.Files[n.ID] = reused
				out.Reused = append(out.Reused, n.ID)
				if txt := in.reuseTexts[n.ID]; txt != "" {
					out.Texts[n.ID] = txt
				} else if n.Kind == "text" || n.Kind == "script" || n.Kind == "director" {
					if raw, readErr := os.ReadFile(reused); readErr == nil {
						out.Texts[n.ID] = strings.TrimSpace(string(raw))
					}
				}
				if sh := in.reuseShots[n.ID]; len(sh) > 0 {
					out.Shots[n.ID] = slices.Clone(sh)
				}
				switch n.Kind {
				case "sequence":
					maps[n.ID] = sequenceSpans(n.Clips)
				case "edit":
					maps[n.ID] = n.Spans
				case "autocut":
					if len(n.Inputs) >= 2 && out.Files[n.Inputs[1]] != "" {
						if doc, _, docErr := s.readDocument(ctx, out.Files[n.Inputs[1]]); docErr == nil {
							maps[n.ID] = speechSpans(doc.Cues)
						}
					}
				}
				if onNode != nil {
					onNode(n.ID, "done")
				}
				continue
			}
		}
		if n.Kind == "dub" && len(n.Inputs) == 2 {
			n.Spans = maps[n.Inputs[1]]
		}
		if n.Kind == "speak" && len(n.Inputs) == 1 && strings.TrimSpace(n.Text) == "" {
			if upstream := strings.TrimSpace(out.Texts[n.Inputs[0]]); upstream != "" {
				n.Text = upstream
			}
		}
		var paths []string
		for _, id := range n.Inputs {
			paths = append(paths, out.Files[id])
		}
		base := filepath.Join(dir, "node-"+n.ID)
		path := n.Path
		switch n.Kind {
		case "media", "subtitles":
		case "text", "script", "director":
			var generated string
			var shots []scriptShot
			generated, shots, path, err = s.runCreativeTextNode(ctx, n, in.Entities, out.Texts, paths, base)
			if err == nil {
				out.Texts[n.ID] = generated
				if len(shots) > 0 {
					out.Shots[n.ID] = shots
				}
			}
		case "image":
			path, err = s.runImageNode(ctx, n, in.Entities, out.Texts, base)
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
			if onNode != nil {
				onNode(n.ID, "error:"+err.Error())
			}
			return nil, out, fmt.Errorf("%s (%s): %w", n.ID, n.Kind, err)
		}
		out.Files[n.ID] = path
		if onNode != nil {
			onNode(n.ID, "done")
		}
	}
	return nil, out, nil
}

func nodeUsesExternalService(n flowNode) bool {
	switch n.Kind {
	case "translate":
		return true
	case "text":
		return strings.TrimSpace(n.Model) != "" || strings.TrimSpace(n.Provider) != "" || strings.TrimSpace(n.System) != ""
	case "script", "director":
		return len(n.Shots) == 0 || strings.TrimSpace(n.Text) != ""
	case "image":
		return n.Path == ""
	}
	return false
}

func (s mcpServer) runCreativeTextNode(ctx context.Context, n flowNode, entities []storyEntity, upstreamTexts map[string]string, upstreamFiles []string, base string) (string, []scriptShot, string, error) {
	var parts []string
	for idx, id := range n.Inputs {
		if t := strings.TrimSpace(upstreamTexts[id]); t != "" {
			parts = append(parts, t)
		} else if idx < len(upstreamFiles) && upstreamFiles[idx] != "" {
			if doc, _, err := s.readDocument(ctx, upstreamFiles[idx]); err == nil && len(doc.Cues) > 0 {
				var lines []string
				for _, c := range doc.Cues {
					lines = append(lines, c.Text)
				}
				parts = append(parts, strings.Join(lines, "\n"))
			}
		}
	}
	if own := strings.TrimSpace(n.Text); own != "" {
		parts = append(parts, own)
	}
	prompt := strings.TrimSpace(strings.Join(parts, "\n\n"))
	if n.Kind == "text" && strings.TrimSpace(n.Provider) == "" && strings.TrimSpace(n.Model) == "" && strings.TrimSpace(n.System) == "" {
		outPath := base + ".txt"
		if err := subtitle.Publish(outPath, []byte(prompt)); err != nil {
			return "", nil, "", err
		}
		return prompt, nil, outPath, nil
	}
	if (n.Kind == "script" || n.Kind == "director") && len(n.Shots) > 0 && strings.TrimSpace(n.Text) == "" {
		rendered := formatShotsMarkdown(n.Shots)
		outPath := base + ".txt"
		if err := subtitle.Publish(outPath, []byte(rendered)); err != nil {
			return "", nil, "", err
		}
		return rendered, n.Shots, outPath, nil
	}
	prefs, err := s.prefs()
	if err != nil {
		return "", nil, "", err
	}
	if strings.TrimSpace(n.Provider) != "" {
		prefs.OneBotProvider = n.Provider
	}
	if strings.TrimSpace(n.Model) != "" {
		prefs.OneBotModel = n.Model
	}
	phase, scope, err := prefs.OneBotPhase()
	if err != nil {
		return "", nil, "", err
	}
	key, err := security.ReadKey(scope)
	if err != nil {
		return "", nil, "", err
	}
	client, err := prefs.NetworkProxy.HTTPClient(0)
	if err != nil {
		return "", nil, "", err
	}
	sys := strings.TrimSpace(n.System)
	if sys == "" {
		switch n.Kind {
		case "script":
			sys = "You are a storyboard scriptwriter. Break the input into numbered shots. Reply ONLY with a JSON array of objects: [{\"title\":\"...\",\"scene\":\"...\",\"camera\":\"...\",\"visual_prompt\":\"...\",\"dialogue\":\"...\",\"duration_sec\":4}]."
		case "director":
			sys = "You are an AI film director. Plan a cohesive shot list matching the visual style and character consistency. Reply ONLY with a JSON array of objects: [{\"title\":\"...\",\"scene\":\"...\",\"camera\":\"...\",\"visual_prompt\":\"...\",\"dialogue\":\"...\",\"duration_sec\":4}]."
		default:
			sys = "Refine and produce concise, clear production copy or visual prompts matching the user's request."
		}
	}
	if entityContext := formatEntitiesPrompt(entities); entityContext != "" {
		sys += "\n\nCharacter & Scene Consistency Cards:\n" + entityContext
	}
	if st := strings.TrimSpace(n.Style); st != "" {
		sys += "\nVisual style: " + st
	}
	if aspect := strings.TrimSpace(n.Aspect); aspect != "" {
		sys += "\nTarget aspect ratio: " + aspect
	}
	cfg := onebot.Config{Endpoint: phase.Endpoint, Model: phase.Model, Key: key, Client: client, MaxOutputTokens: phase.MaxOutputTokens}
	model, err := onebot.Model(cfg)
	if err != nil {
		return "", nil, "", err
	}
	agent := weft.New(model, weft.Name("onesub-node-"+n.Kind), weft.Instructions(sys), weft.MaxSteps(1))
	var reply strings.Builder
	for ev, streamErr := range agent.Stream(ctx, weft.Prompt(prompt)).Events() {
		if streamErr != nil {
			return "", nil, "", streamErr
		}
		if delta, ok := ev.(weft.TextDelta); ok {
			reply.WriteString(delta.Text)
		}
	}
	answer := strings.TrimSpace(reply.String())
	var shots []scriptShot
	if n.Kind == "script" || n.Kind == "director" {
		shots = parseScriptShots(answer)
	}
	outPath := base + ".txt"
	if err := subtitle.Publish(outPath, []byte(answer)); err != nil {
		return "", nil, "", err
	}
	return answer, shots, outPath, nil
}

func (s mcpServer) runImageNode(ctx context.Context, n flowNode, entities []storyEntity, upstreamTexts map[string]string, base string) (string, error) {
	if n.Path != "" {
		return stillClipForDuration(ctx, s.tools.ffmpeg, filepath.Join(s.tools.dataRoot, "cache", "worker", "stills"), n.Path, n.DurationMs)
	}
	var parts []string
	for _, id := range n.Inputs {
		if t := strings.TrimSpace(upstreamTexts[id]); t != "" {
			parts = append(parts, t)
		}
	}
	if own := strings.TrimSpace(n.Text); own != "" {
		parts = append(parts, own)
	}
	if st := strings.TrimSpace(n.Style); st != "" {
		parts = append(parts, "Style: "+st)
	}
	if ent := formatEntitiesPrompt(entities); ent != "" {
		parts = append(parts, ent)
	}
	prompt := strings.TrimSpace(strings.Join(parts, "\n"))
	if prompt == "" {
		return "", errors.New("image node requires a prompt or upstream text")
	}
	prefs, err := s.prefs()
	if err != nil {
		return "", err
	}
	if n.Provider != "" {
		prefs.ImageProvider = n.Provider
	}
	if n.Model != "" {
		prefs.ImageModel = n.Model
	}
	phase, protocol, scope, err := prefs.ImagePhase()
	if err != nil {
		return "", err
	}
	key, err := security.ReadKey(scope)
	if err != nil {
		return "", err
	}
	client, err := prefs.NetworkProxy.HTTPClient(0)
	if err != nil {
		return "", err
	}
	w, h := sequenceFrame(n.Aspect, 1280, 720)
	if w <= 0 || h <= 0 {
		w, h = 1280, 720
	}
	raw, err := imagegen.Generate(ctx, imagegen.Request{
		Protocol: protocol, Endpoint: phase.Endpoint, Model: phase.Model, Key: key,
		Prompt: prompt, Width: w, Height: h, Client: client,
	})
	if err != nil {
		return "", err
	}
	imgPath := base + ".png"
	if err := subtitle.Publish(imgPath, raw); err != nil {
		return "", err
	}
	return stillClipForDuration(ctx, s.tools.ffmpeg, filepath.Join(s.tools.dataRoot, "cache", "worker", "stills"), imgPath, n.DurationMs)
}
