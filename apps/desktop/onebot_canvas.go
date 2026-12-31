package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/onebot"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/google/uuid"
	"github.com/weftbase/weft"
)

// OpenTV-grade OneBot Agent structures:
// - Execution modes ("full", "plan", "canvas") & follow-up modes ("queue", "steer")
// - Live Plan checklist (update_plan tool + ExecutionTimeline LivePlanCard)
// - Interactive ChoiceCard parser & multi-step wizard submission
// - Context @mentions (canvas nodes, consistency entities, subtitle tracks)
// - Queued follow-up messages while a turn is running (edit / send-now / delete)
// - Session Drawer (search, pin, rename, compact context, export Markdown, delete)
// - Full Node Canvas & Storyboard tools for OneBot (get_canvas, add_node, update_node,
//   delete_node, connect_nodes, disconnect_nodes, batch_build_workflow, auto_layout_canvas,
//   manage_entities, apply_template, focus_node, run_nodes)

type oneBotPlanStep struct {
	Content string `json:"content"`
	Status  string `json:"status"` // "pending", "in_progress", "completed"
}

type oneBotMention struct {
	Kind  string // "node", "entity", "track", "template"
	ID    string
	Label string
}

type oneBotQueuedMessage struct {
	ID        string
	Text      string
	Mentions  []oneBotMention
	Created   time.Time
	Mode      string
	AutoApply bool
	Restored  bool `json:"-"`
}

type oneBotChoiceOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type oneBotChoiceGroup struct {
	ID               string               `json:"id"`
	Label            string               `json:"label"`
	SelectionMode    string               `json:"selectionMode,omitempty"` // "single" or "multi"
	Options          []oneBotChoiceOption `json:"options"`
	DefaultOptionIDs []string             `json:"defaultOptionIds,omitempty"`
}

// FreeFolio's pending question uses a buffered reply so neither the UI
// nor cancellation waits for a provider round trip.
type oneBotPendingQuestion struct {
	card    *oneBotChoiceCard
	custom  string
	replyCh chan string
	replied bool
}

func (p *oneBotPendingQuestion) respond(answer string) {
	if p == nil || p.replied {
		return
	}
	p.replied = true
	if text := strings.TrimSpace(p.custom); text != "" {
		answer += "\n" + text
	}
	p.replyCh <- answer
}

type oneBotQuestion struct {
	Title    string              `json:"title"`
	Subtitle string              `json:"subtitle,omitempty"`
	Groups   []oneBotChoiceGroup `json:"groups"`
}

func (a *NativeApp) askOneBotQuestion(ctx context.Context, in oneBotQuestion) (string, error) {
	card := prepareOneBotCard(oneBotChoiceCard{Title: in.Title, Subtitle: in.Subtitle, Groups: in.Groups})
	if card == nil || strings.TrimSpace(in.Title) == "" || len(card.Groups) != len(in.Groups) {
		return "", weft.ModelRetry("give each question a label and at least two choices")
	}
	p := &oneBotPendingQuestion{card: card, replyCh: make(chan string, 1)}
	a.oneBotPost(func() {
		if ctx.Err() != nil {
			return
		}
		a.oneBot.question = p
		a.oneBot.scroll.ScrollTo(0, 1e9)
	})
	defer a.oneBotPost(func() {
		if a.oneBot.question == p {
			a.oneBot.question = nil
		}
	})
	select {
	case answer := <-p.replyCh:
		return answer, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

type oneBotChoiceCard struct {
	ID                 string              `json:"id"`
	Title              string              `json:"title"`
	Subtitle           string              `json:"subtitle,omitempty"`
	Groups             []oneBotChoiceGroup `json:"groups"`
	DefaultActionLabel string              `json:"defaultActionLabel,omitempty"`
	ConfirmActionLabel string              `json:"confirmActionLabel,omitempty"`
	Selections         map[string][]string `json:"-"`
	StepIndex          int                 `json:"-"`
	ShowAll            bool                `json:"-"`
	Submitted          bool                `json:"-"`
	UsedDefaults       bool                `json:"-"`
}

// oneBotGraphOp is one staged mutation against the node graph so OneBot's
// canvas actions follow the same transparent review / apply / auto-apply flow.
type oneBotGraphOp struct {
	ID         string
	Kind       string // "add_node", "update_node", "delete_node", "connect", "disconnect", "batch_build", "layout", "template", "entity"
	Summary    string
	NodeID     string
	Node       *flowNode
	Patch      *oneBotUpdateNodeInput
	SourceID   string
	TargetID   string
	TargetSlot int
	Batch      *oneBotBatchBuildInput
	TemplateID string
	Entity     *storyEntity
}

var choiceCardFenceRe = regexp.MustCompile("(?is)```(?:opentv-choice-card|opentv-choices|choice-card)[ \\t]*\\r?\\n([\\s\\S]*?)```")

func parseOneBotChoiceCard(markdown string) (clean string, card *oneBotChoiceCard) {
	loc := choiceCardFenceRe.FindStringSubmatchIndex(markdown)
	if loc == nil {
		return markdown, nil
	}
	rawJSON := strings.TrimSpace(markdown[loc[2]:loc[3]])
	var parsed oneBotChoiceCard
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil || strings.TrimSpace(parsed.Title) == "" || len(parsed.Groups) == 0 {
		return markdown, nil
	}
	card = prepareOneBotCard(parsed)
	if card == nil {
		return markdown, nil
	}
	return strings.TrimSpace(markdown[:loc[0]] + "\n" + markdown[loc[1]:]), card
}

func prepareOneBotCard(parsed oneBotChoiceCard) *oneBotChoiceCard {
	if parsed.ID == "" {
		parsed.ID = uuid.NewString()
	}
	parsed.Selections = map[string][]string{}
	validGroups := make([]oneBotChoiceGroup, 0, len(parsed.Groups))
	for gi, grp := range parsed.Groups {
		if strings.TrimSpace(grp.Label) == "" || len(grp.Options) < 2 {
			continue
		}
		if grp.ID == "" {
			grp.ID = fmt.Sprintf("g-%d", gi+1)
		}
		if grp.SelectionMode != "multi" {
			grp.SelectionMode = "single"
		}
		for oi := range grp.Options {
			if grp.Options[oi].ID == "" {
				grp.Options[oi].ID = fmt.Sprintf("opt-%d", oi+1)
			}
		}
		if len(grp.DefaultOptionIDs) == 0 {
			grp.DefaultOptionIDs = []string{grp.Options[0].ID}
		}
		parsed.Selections[grp.ID] = slices.Clone(grp.DefaultOptionIDs)
		validGroups = append(validGroups, grp)
	}
	if len(validGroups) == 0 {
		return nil
	}
	parsed.Groups = validGroups
	return &parsed
}

func (c *oneBotChoiceCard) summaryText(useDefaults bool) string {
	var lines []string
	if useDefaults {
		lines = append(lines, locales.OneBotChoiceDefaultsPrefix())
	} else {
		lines = append(lines, locales.OneBotChoiceConfirmedPrefix())
	}
	for _, g := range c.Groups {
		picked := g.DefaultOptionIDs
		if !useDefaults && len(c.Selections[g.ID]) > 0 {
			picked = c.Selections[g.ID]
		}
		var labels []string
		for _, opt := range g.Options {
			if slices.Contains(picked, opt.ID) {
				labels = append(labels, opt.Label)
			}
		}
		if len(labels) > 0 {
			lines = append(lines, fmt.Sprintf("- %s: %s", g.Label, strings.Join(labels, ", ")))
		}
	}
	return strings.Join(lines, "\n")
}

func (c *oneBotChoiceCard) isDirty() bool {
	for _, g := range c.Groups {
		cur := c.Selections[g.ID]
		if len(cur) != len(g.DefaultOptionIDs) {
			return true
		}
		for _, id := range cur {
			if !slices.Contains(g.DefaultOptionIDs, id) {
				return true
			}
		}
	}
	return false
}

// Tool input schemas for OpenTV-grade planning and node canvas orchestration.
type (
	oneBotPlanInput struct {
		Steps []oneBotPlanStep `json:"steps" jsonschema:"ordered execution plan steps with content and status (pending, in_progress, completed)"`
	}
	oneBotAddNodeInput struct {
		ID       string   `json:"id,omitempty" jsonschema:"optional short node ID (alphanumeric/dash/underscore)"`
		Kind     string   `json:"kind" jsonschema:"node kind: text, script, director, image, media, subtitles, transcribe, translate, edit, autocut, project, sequence, speak, dub, mix, soundtrack, compose, story, overlay"`
		Name     string   `json:"name,omitempty" jsonschema:"display title for the node"`
		Text     string   `json:"text,omitempty" jsonschema:"prompt, script, or narration text"`
		Style    string   `json:"style,omitempty" jsonschema:"visual or delivery style"`
		Aspect   string   `json:"aspect,omitempty" jsonschema:"16:9, 9:16, 1:1 or 4:3"`
		Language string   `json:"language,omitempty" jsonschema:"language ID for transcribe/translate"`
		Inputs   []string `json:"inputs,omitempty" jsonschema:"ordered upstream node IDs"`
		X        float32  `json:"x,omitempty" jsonschema:"optional canvas X"`
		Y        float32  `json:"y,omitempty" jsonschema:"optional canvas Y"`
	}
	oneBotUpdateNodeInput struct {
		NodeID   string       `json:"node_id" jsonschema:"existing node ID"`
		Name     *string      `json:"name,omitempty"`
		Text     *string      `json:"text,omitempty"`
		Style    *string      `json:"style,omitempty"`
		Aspect   *string      `json:"aspect,omitempty"`
		Language *string      `json:"language,omitempty"`
		Mode     *string      `json:"mode,omitempty"`
		Model    *string      `json:"model,omitempty"`
		Voice    *string      `json:"voice,omitempty"`
		Shots    []scriptShot `json:"shots,omitempty"`
	}
	oneBotNodeIDInput struct {
		NodeID string `json:"node_id" jsonschema:"target node ID"`
	}
	oneBotConnectInput struct {
		SourceID   string `json:"source_id" jsonschema:"upstream node ID"`
		TargetID   string `json:"target_id" jsonschema:"downstream node ID"`
		TargetSlot int    `json:"target_slot,omitempty" jsonschema:"zero-based input port slot"`
	}
	oneBotBatchBuildInput struct {
		Nodes    []oneBotAddNodeInput `json:"nodes" jsonschema:"nodes to create and connect atomically"`
		Targets  []string             `json:"targets,omitempty" jsonschema:"output node IDs"`
		Entities []storyEntity        `json:"entities,omitempty" jsonschema:"optional character/scene consistency cards"`
		Replace  bool                 `json:"replace,omitempty" jsonschema:"when true, replace existing graph instead of appending"`
	}
	oneBotTemplateInput struct {
		TemplateID string `json:"template_id" jsonschema:"template ID from bilingual-film, autocut-dub, ai-short-drama, narrated-montage"`
	}
	oneBotEntityInput struct {
		Name         string `json:"name" jsonschema:"character, scene or prop name"`
		Kind         string `json:"kind" jsonschema:"character, scene or prop"`
		Description  string `json:"description,omitempty"`
		VisualPrompt string `json:"visual_prompt,omitempty"`
		Voice        string `json:"voice,omitempty"`
	}
)

func (a *NativeApp) oneBotPlanAndCanvasTools(uiFn func(context.Context, func() (string, error)) (string, error), mode string) []weft.Option {
	readOnlyMode := mode == "plan"
	p := &a.production
	stageGraph := func(op oneBotGraphOp) string {
		if op.ID == "" {
			op.ID = uuid.NewString()
		}
		a.oneBot.changes.graphOps = append(a.oneBot.changes.graphOps, op)
		return "staged: " + op.Summary
	}

	tools := []weft.Option{
		oneBotTool("update_plan", "Update the visible step-by-step execution checklist shown in the agent timeline.",
			func(ctx context.Context, in oneBotPlanInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					steps := make([]oneBotPlanStep, 0, len(in.Steps))
					for _, s := range in.Steps {
						if strings.TrimSpace(s.Content) == "" {
							continue
						}
						st := s.Status
						if st != "in_progress" && st != "completed" {
							st = "pending"
						}
						steps = append(steps, oneBotPlanStep{Content: strings.TrimSpace(s.Content), Status: st})
					}
					a.oneBot.livePlan = steps
					return fmt.Sprintf("plan updated (%d steps)", len(steps)), nil
				})
			}),
		oneBotTool("get_canvas", "Read the node workflow graph: all nodes, their kinds, titles, inputs, prompts, shots, takes, stale status, output targets, and consistency entities.",
			func(ctx context.Context, _ oneBotNoInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					a.initProduction()
					var b strings.Builder
					fmt.Fprintf(&b, "nodes: %d, targets: %v, selected: %s\n", len(p.graph.Nodes), p.graph.Targets, p.selected)
					for _, n := range p.graph.Nodes {
						fmt.Fprintf(&b, "- %s [%s] name=%q inputs=%v", n.ID, n.Kind, a.nodeSummary(n), n.Inputs)
						if n.Model != "" {
							fmt.Fprintf(&b, " model=%q", n.Model)
						}
						if n.Style != "" {
							fmt.Fprintf(&b, " style=%q", n.Style)
						}
						if len(n.Shots) > 0 {
							fmt.Fprintf(&b, " shots=%d", len(n.Shots))
						}
						if len(n.Takes) > 0 {
							fmt.Fprintf(&b, " takes=v%d/%d", n.ActiveTake+1, len(n.Takes))
						}
						if n.Stale {
							b.WriteString(" [STALE]")
						}
						if n.Text != "" {
							fmt.Fprintf(&b, " text=%q", clipOneBotPreview(n.Text, 120))
						}
						b.WriteString("\n")
					}
					if len(p.graph.Entities) > 0 {
						b.WriteString("entities:\n")
						for _, e := range p.graph.Entities {
							fmt.Fprintf(&b, "- %s [%s] %s (%s)\n", e.Name, e.Kind, e.Description, e.VisualPrompt)
						}
					}
					return b.String(), nil
				})
			}),
		oneBotTool("focus_node", "Switch to the Nodes workspace, select a node, and center the canvas on it.",
			func(ctx context.Context, in oneBotNodeIDInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					a.initProduction()
					idx := slices.IndexFunc(p.graph.Nodes, func(n flowNode) bool { return n.ID == in.NodeID })
					if idx < 0 {
						return "", weft.ModelRetry("unknown node_id: " + in.NodeID)
					}
					a.studioPage = 3
					p.nodeViewMode = 0
					p.selectNode(in.NodeID)
					if pos := p.graph.Nodes[idx].Position; pos != nil {
						w, h := p.canvas.NodeSize(idx)
						p.canvas.CenterOn(pos.X+w/2, pos.Y+h/2)
					}
					return "focused " + in.NodeID, nil
				})
			}),
	}
	if readOnlyMode {
		return tools
	}

	tools = append(tools,
		oneBotTool("add_node", "Stage adding a new node to the workflow canvas.",
			func(ctx context.Context, in oneBotAddNodeInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					if !slices.Contains(nodeKinds, in.Kind) {
						return "", weft.ModelRetry("unknown node kind: " + in.Kind)
					}
					a.initProduction()
					id := in.ID
					if id == "" || !flowID.MatchString(id) || p.node(id) != nil {
						id = p.nextNodeID(in.Kind)
					}
					var pos *canvasPoint
					if in.X != 0 || in.Y != 0 {
						pos = &canvasPoint{X: in.X, Y: in.Y}
					}
					node := &flowNode{
						ID: id, Kind: in.Kind, Name: in.Name, Text: in.Text, Style: in.Style,
						Aspect: in.Aspect, Language: in.Language, Inputs: slices.Clone(in.Inputs), Position: pos,
					}
					title := kindLabel(in.Kind)
					if in.Name != "" {
						title += " · " + in.Name
					}
					return stageGraph(oneBotGraphOp{
						Kind: "add_node", NodeID: id, Node: node,
						Summary: locales.OneBotGraphAddNode(title),
					}), nil
				})
			}),
		oneBotTool("update_node", "Stage updating a node's name, prompt text, style, aspect, model, voice, or storyboard shots.",
			func(ctx context.Context, in oneBotUpdateNodeInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					a.initProduction()
					n := p.node(in.NodeID)
					if n == nil {
						return "", weft.ModelRetry("unknown node_id: " + in.NodeID)
					}
					cp := in
					return stageGraph(oneBotGraphOp{
						Kind: "update_node", NodeID: in.NodeID, Patch: &cp,
						Summary: locales.OneBotGraphUpdateNode(kindLabel(n.Kind) + " · " + a.nodeSummary(*n)),
					}), nil
				})
			}),
		oneBotTool("delete_node", "Stage removing a node from the workflow canvas.",
			func(ctx context.Context, in oneBotNodeIDInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					a.initProduction()
					n := p.node(in.NodeID)
					if n == nil {
						return "", weft.ModelRetry("unknown node_id: " + in.NodeID)
					}
					return stageGraph(oneBotGraphOp{
						Kind: "delete_node", NodeID: in.NodeID,
						Summary: locales.OneBotGraphDeleteNode(kindLabel(n.Kind) + " · " + a.nodeSummary(*n)),
					}), nil
				})
			}),
		oneBotTool("connect_nodes", "Stage connecting an upstream node output to a downstream node input port.",
			func(ctx context.Context, in oneBotConnectInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					a.initProduction()
					src, dst := p.node(in.SourceID), p.node(in.TargetID)
					if src == nil || dst == nil {
						return "", weft.ModelRetry("source_id and target_id must exist on canvas")
					}
					if !canConnectNodes(*src, *dst, max(0, in.TargetSlot)) {
						return "", weft.ModelRetry(fmt.Sprintf("incompatible port types: %s -> %s", src.Kind, dst.Kind))
					}
					return stageGraph(oneBotGraphOp{
						Kind: "connect", SourceID: in.SourceID, TargetID: in.TargetID, TargetSlot: max(0, in.TargetSlot),
						Summary: fmt.Sprintf("%s → %s", in.SourceID, in.TargetID),
					}), nil
				})
			}),
		oneBotTool("disconnect_nodes", "Stage disconnecting an upstream link from a downstream node.",
			func(ctx context.Context, in oneBotConnectInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					a.initProduction()
					if p.node(in.TargetID) == nil {
						return "", weft.ModelRetry("unknown target_id")
					}
					return stageGraph(oneBotGraphOp{
						Kind: "disconnect", SourceID: in.SourceID, TargetID: in.TargetID,
						Summary: fmt.Sprintf("%s ✕ %s", in.SourceID, in.TargetID),
					}), nil
				})
			}),
		oneBotTool("batch_build_workflow", "Stage building a complete multi-node DAG workflow (with optional character/scene consistency entities) atomically, then auto-layout.",
			func(ctx context.Context, in oneBotBatchBuildInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					if len(in.Nodes) == 0 {
						return "", weft.ModelRetry("provide at least one node")
					}
					for _, n := range in.Nodes {
						if !slices.Contains(nodeKinds, n.Kind) {
							return "", weft.ModelRetry("unknown node kind: " + n.Kind)
						}
					}
					cp := in
					return stageGraph(oneBotGraphOp{
						Kind: "batch_build", Batch: &cp,
						Summary: locales.OneBotGraphBatchBuild(len(in.Nodes)),
					}), nil
				})
			}),
		oneBotTool("auto_layout_canvas", "Stage tidying all canvas nodes into a clean left-to-right topological layout.",
			func(ctx context.Context, _ oneBotNoInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					return stageGraph(oneBotGraphOp{Kind: "layout", Summary: locales.NodeAutoLayout()}), nil
				})
			}),
		oneBotTool("add_story_entity", "Stage adding a reusable character, scene, or prop consistency card to the project graph.",
			func(ctx context.Context, in oneBotEntityInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					if strings.TrimSpace(in.Name) == "" {
						return "", weft.ModelRetry("name is required")
					}
					kind := in.Kind
					if kind != "character" && kind != "scene" && kind != "prop" {
						kind = "character"
					}
					ent := &storyEntity{
						ID: uuid.NewString()[:8], Name: strings.TrimSpace(in.Name), Kind: kind,
						Description: strings.TrimSpace(in.Description), VisualPrompt: strings.TrimSpace(in.VisualPrompt), Voice: strings.TrimSpace(in.Voice),
					}
					return stageGraph(oneBotGraphOp{
						Kind: "entity", Entity: ent,
						Summary: locales.OneBotGraphAddEntity(ent.Name),
					}), nil
				})
			}),
		oneBotTool("apply_workflow_template", "Stage instantiating one of the built-in workflow templates (bilingual-film, autocut-dub, ai-short-drama, narrated-montage).",
			func(ctx context.Context, in oneBotTemplateInput) (string, error) {
				return uiFn(ctx, func() (string, error) {
					for _, tpl := range builtinWorkflowTemplates {
						if tpl.ID == in.TemplateID {
							return stageGraph(oneBotGraphOp{
								Kind: "template", TemplateID: tpl.ID,
								Summary: locales.OneBotGraphTemplate(tpl.Name()),
							}), nil
						}
					}
					return "", weft.ModelRetry("unknown template_id; use bilingual-film, autocut-dub, ai-short-drama, or narrated-montage")
				})
			}),
	)
	return tools
}

// applyOneBotGraphOps applies all staged node-graph mutations in one undoable step.
func (a *NativeApp) applyOneBotGraphOps(ops []oneBotGraphOp) int {
	if len(ops) == 0 {
		return 0
	}
	a.initProduction()
	p := &a.production
	p.pushGraphUndo(locales.OneBotTitle())
	applied := 0
	for _, op := range ops {
		switch op.Kind {
		case "add_node":
			if op.Node == nil {
				continue
			}
			n := cloneFlowNode(*op.Node)
			if p.node(n.ID) != nil {
				n.ID = p.nextNodeID(n.Kind)
			}
			if n.Position == nil {
				x, y := p.canvas.Center()
				n.Position = &canvasPoint{X: x, Y: y}
			}
			if (n.Kind == "speak" || n.Kind == "dub") && n.Model == "" {
				n.Model = a.speechModels.preferred
			}
			p.graph.Nodes = append(p.graph.Nodes, n)
			p.selectNode(n.ID)
			applied++
		case "update_node":
			n := p.node(op.NodeID)
			if n == nil || op.Patch == nil {
				continue
			}
			if op.Patch.Name != nil {
				n.Name = *op.Patch.Name
			}
			if op.Patch.Text != nil {
				n.Text = *op.Patch.Text
			}
			if op.Patch.Style != nil {
				n.Style = *op.Patch.Style
			}
			if op.Patch.Aspect != nil {
				n.Aspect = *op.Patch.Aspect
			}
			if op.Patch.Language != nil {
				n.Language = *op.Patch.Language
			}
			if op.Patch.Mode != nil {
				n.Mode = *op.Patch.Mode
			}
			if op.Patch.Model != nil {
				n.Model = *op.Patch.Model
			}
			if op.Patch.Voice != nil {
				n.Voice = *op.Patch.Voice
			}
			if len(op.Patch.Shots) > 0 {
				n.Shots = slices.Clone(op.Patch.Shots)
			}
			p.markDownstreamStale([]string{n.ID}, locales.NodeStaleUpstreamChanged())
			applied++
		case "delete_node":
			if p.deleteNodes([]string{op.NodeID}) > 0 {
				applied++
			}
		case "connect":
			dst := p.node(op.TargetID)
			if dst == nil || p.node(op.SourceID) == nil {
				continue
			}
			for len(dst.Inputs) <= op.TargetSlot {
				dst.Inputs = append(dst.Inputs, "")
			}
			dst.Inputs[op.TargetSlot] = op.SourceID
			p.markDownstreamStale([]string{dst.ID}, locales.NodeStaleUpstreamChanged())
			applied++
		case "disconnect":
			dst := p.node(op.TargetID)
			if dst == nil {
				continue
			}
			for i, id := range dst.Inputs {
				if id == op.SourceID {
					dst.Inputs[i] = ""
				}
			}
			p.markDownstreamStale([]string{dst.ID}, locales.NodeStaleUpstreamChanged())
			applied++
		case "batch_build":
			if op.Batch == nil || len(op.Batch.Nodes) == 0 {
				continue
			}
			if op.Batch.Replace {
				p.graph.Nodes = nil
				p.graph.Targets = nil
			}
			for _, item := range op.Batch.Nodes {
				id := item.ID
				if id == "" || !flowID.MatchString(id) || p.node(id) != nil {
					id = p.nextNodeID(item.Kind)
				}
				n := flowNode{
					ID: id, Kind: item.Kind, Name: item.Name, Text: item.Text, Style: item.Style,
					Aspect: item.Aspect, Language: item.Language, Inputs: slices.Clone(item.Inputs),
				}
				if item.X != 0 || item.Y != 0 {
					n.Position = &canvasPoint{X: item.X, Y: item.Y}
				}
				if n.Kind == "speak" || n.Kind == "dub" {
					n.Model = a.speechModels.preferred
				}
				if n.Kind == "image" && n.Aspect == "" {
					n.Aspect = "16:9"
				}
				p.graph.Nodes = append(p.graph.Nodes, n)
			}
			if len(op.Batch.Entities) > 0 {
				p.graph.Entities = append(p.graph.Entities, op.Batch.Entities...)
			}
			if len(op.Batch.Targets) > 0 {
				var valid []string
				for _, tid := range op.Batch.Targets {
					if p.node(tid) != nil {
						valid = append(valid, tid)
					}
				}
				if len(valid) > 0 {
					p.graph.Targets = valid
				}
			} else if len(p.graph.Nodes) > 0 {
				p.graph.Targets = []string{p.graph.Nodes[len(p.graph.Nodes)-1].ID}
			}
			p.autoLayoutGraphNoUndo()
			if len(p.graph.Targets) > 0 {
				p.selectNode(p.graph.Targets[0])
			}
			applied++
		case "layout":
			p.autoLayoutGraphNoUndo()
			applied++
		case "entity":
			if op.Entity != nil {
				p.graph.Entities = append(p.graph.Entities, *op.Entity)
				applied++
			}
		case "template":
			for _, tpl := range builtinWorkflowTemplates {
				if tpl.ID == op.TemplateID {
					built := tpl.Build(a.mediaPath, a.speechModels.preferred)
					built.Sound = p.graph.Sound
					built.OutputDir = p.graph.OutputDir
					if built.OutputDir == "" {
						built.OutputDir = a.settings.OutputDir
					}
					p.graph = built
					p.fitted = false
					if len(built.Targets) > 0 {
						p.selectNode(built.Targets[0])
					}
					applied++
					break
				}
			}
		}
	}
	return applied
}

// Session Drawer actions: pin, rename, delete, compact context, export Markdown.
func (a *NativeApp) togglePinOneBotSession(id string) {
	b := &a.oneBot
	for i := range b.sessions {
		if b.sessions[i].id == id {
			b.sessions[i].pinned = !b.sessions[i].pinned
			a.saveOneBotSession(b.sessions[i])
			break
		}
	}
	a.sortOneBotSessions()
}

func (a *NativeApp) renameOneBotSession(id, title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	b := &a.oneBot
	for i := range b.sessions {
		if b.sessions[i].id == id {
			b.sessions[i].title = title
			b.sessions[i].customTitle = true
			b.sessions[i].indexText()
			a.saveOneBotSession(b.sessions[i])
			break
		}
	}
}

func (a *NativeApp) deleteOneBotSession(id string, recycle func(string) error) {
	b := &a.oneBot
	if b.running {
		return
	}
	if !a.removeOneBotHistoryFile(id, recycle) {
		return
	}
	b.sessions = slices.DeleteFunc(b.sessions, func(s oneBotSession) bool { return s.id == id })
	if b.activeSession == id {
		b.queued, b.input, b.mentions, b.resumable, b.contextTokens, b.queueEdit = nil, "", nil, false, 0, ""
		b.entries, b.history, b.err, b.usage, b.activeSession, b.livePlan = nil, nil, "", "", "", nil
	}
}

func (a *NativeApp) sortOneBotSessions() {
	slices.SortStableFunc(a.oneBot.sessions, func(x, y oneBotSession) int {
		if x.pinned != y.pinned {
			if x.pinned {
				return -1
			}
			return 1
		}
		if y.updatedAt.After(x.updatedAt) {
			return 1
		}
		if x.updatedAt.After(y.updatedAt) {
			return -1
		}
		return 0
	})
}

// Only change the messages sent next. The visible transcript remains searchable.
func (a *NativeApp) compactOneBotContext() {
	b := &a.oneBot
	if b.running || len(b.history) < 2 {
		return
	}
	before := onebot.EstimateTokens(b.history)
	compact := onebot.Compact(b.history, before/2)
	if onebot.EstimateTokens(compact) >= before {
		return
	}
	b.history = compact
	a.oneBotContextChanged()
	a.status = locales.OneBotCompacted()
}
func (a *NativeApp) clearOneBotContext() {
	if a.oneBot.running {
		return
	}
	a.oneBot.history = nil
	a.oneBot.resumable = false
	a.oneBotContextChanged()
}
func (a *NativeApp) oneBotContextChanged() {
	b := &a.oneBot
	b.contextTokens = onebot.EstimateTokens(b.history)
	for i := range b.entries {
		if b.entries[i].user {
			b.entries[i].historyLen = -1
		}
	}
	a.syncActiveOneBotSession()
}

// exportOneBotMarkdown writes the active OneBot transcript to a Markdown file.
func (a *NativeApp) exportOneBotMarkdown() {
	b := &a.oneBot
	if len(b.entries) == 0 {
		return
	}
	var md strings.Builder
	title := oneBotSessionTitle(b.entries)
	for _, s := range b.sessions {
		if s.id == b.activeSession && s.customTitle {
			title = s.title
			break
		}
	}
	fmt.Fprintf(&md, "# %s\n\n", title)
	for _, e := range b.entries {
		switch {
		case e.user:
			fmt.Fprintf(&md, "## User\n\n%s\n\n", strings.TrimSpace(e.text))
		case e.tool:
			status := "done"
			if e.failed {
				status = "failed"
			}
			fmt.Fprintf(&md, "- Tool `%s` (%s): %s\n", e.toolName, status, e.summary)
		default:
			if strings.TrimSpace(e.reasoning) != "" {
				fmt.Fprintf(&md, "<details><summary>Reasoning</summary>\n\n%s\n\n</details>\n\n", strings.TrimSpace(e.reasoning))
			}
			if strings.TrimSpace(e.text) != "" {
				fmt.Fprintf(&md, "## OneBot\n\n%s\n\n", strings.TrimSpace(e.text))
			}
		}
	}
	content := md.String()
	a.runEdit(locales.OneBotExportMarkdown(), func(context.Context) (func(), error) {
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Parent:      a.win,
			Title:       locales.OneBotExportMarkdown(),
			DefaultPath: "onebot-session.md",
			Filters:     []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}},
		})
		if err != nil || path == "" {
			return nil, err
		}
		if err = os.WriteFile(path, []byte(content), 0600); err != nil {
			return nil, err
		}
		return func() {
			a.lastOutput = path
			a.status = locales.StatusExported(filepath.Base(path))
		}, nil
	})
}

func (a *NativeApp) addOneBotMention(m oneBotMention) {
	b := &a.oneBot
	if !slices.ContainsFunc(b.mentions, func(x oneBotMention) bool { return x.Kind == m.Kind && x.ID == m.ID }) {
		b.mentions = append(b.mentions, m)
	}
	b.mentionOpen = false
	b.focus = true
}

func (a *NativeApp) removeOneBotMention(kind, id string) {
	a.oneBot.mentions = slices.DeleteFunc(a.oneBot.mentions, func(x oneBotMention) bool { return x.Kind == kind && x.ID == id })
}

func (a *NativeApp) oneBotMentionsContext() string {
	b := &a.oneBot
	if len(b.mentions) == 0 {
		return ""
	}
	p := &a.production
	var lines []string
	for _, m := range b.mentions {
		switch m.Kind {
		case "node":
			if n := p.node(m.ID); n != nil {
				lines = append(lines, fmt.Sprintf("@node:%s [%s] name=%q text=%q", n.ID, n.Kind, a.nodeSummary(*n), clipOneBotPreview(n.Text, 180)))
			}
		case "entity":
			for _, e := range p.graph.Entities {
				if e.ID == m.ID {
					lines = append(lines, fmt.Sprintf("@entity:%s [%s] %s", e.Name, e.Kind, e.VisualPrompt))
					break
				}
			}
		case "track":
			lines = append(lines, fmt.Sprintf("@track:%s (%d lines)", m.ID, len(a.oneBotTrackDoc(m.ID).Cues)))
		case "template":
			lines = append(lines, fmt.Sprintf("@template:%s (%s)", m.ID, m.Label))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "Explicit user @mentions for this turn:\n" + strings.Join(lines, "\n")
}
