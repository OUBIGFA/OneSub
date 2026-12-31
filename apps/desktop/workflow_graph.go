package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// OpenTV-grade creative node workflow extensions:
// - Structured ScriptShot storyboards & StoryEntity consistency cards
// - Multi-version NodeTake history (v1 / v2 / ...) with one-click take switching
// - 50-step Undo/Redo for graph edits, copy/paste, duplicate, A/B branching
// - Compact topological barycenter Auto-Layout & alignment (left/top/center-y/distribute-x)
// - Stale downstream propagation & selective execution (single node, from node, stale, selected, all)
// - Port compatibility validation & context-aware Quick-Spawn catalog
// - Curated one-click Workflow Templates (Video Translation, Dubbing, Short Drama, Storyboard)

type scriptShot struct {
	ID           string `json:"id,omitempty"`
	Title        string `json:"title"`
	Scene        string `json:"scene,omitempty"`
	Camera       string `json:"camera,omitempty"`
	VisualPrompt string `json:"visual_prompt,omitempty"`
	Dialogue     string `json:"dialogue,omitempty"`
	DurationSec  int    `json:"duration_sec,omitempty"`
	ImageNodeID  string `json:"image_node_id,omitempty"`
	AudioNodeID  string `json:"audio_node_id,omitempty"`
}

type nodeTake struct {
	ID         string       `json:"id"`
	CreatedAt  string       `json:"created_at"`
	Model      string       `json:"model,omitempty"`
	Prompt     string       `json:"prompt,omitempty"`
	OutputFile string       `json:"output_file,omitempty"`
	OutputText string       `json:"output_text,omitempty"`
	Shots      []scriptShot `json:"shots,omitempty"`
	DurationMs int64        `json:"duration_ms,omitempty"`
}

type storyEntity struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"` // "character", "scene", "prop"
	Description  string `json:"description,omitempty"`
	VisualPrompt string `json:"visual_prompt,omitempty"`
	Voice        string `json:"voice,omitempty"`
}

type graphSnapshot struct {
	label    string
	graph    workflowInput
	selected string
}

type nodeClipboard struct {
	nodes []flowNode
}

type quickConnectPopup struct {
	open      bool
	seq       uint64
	nodeID    string
	portIndex int
	output    bool
	graphX    float32
	graphY    float32
	screenX   float32
	screenY   float32
}

type canvasContextPopup struct {
	open    bool
	seq     uint64
	kind    string // "pane", "node", "link"
	nodeID  string
	linkIdx int
	graphX  float32
	graphY  float32
	screenX float32
	screenY float32
}

type nodePreflightRow struct {
	NodeID   string
	Label    string
	Kind     string
	State    string // "run", "reuse", "blocked"
	Reason   string
	External bool
}

type runReviewState struct {
	open      bool
	title     string
	targets   []string
	rows      []nodePreflightRow
	needsPaid bool
	execute   bool
}

// nodePortType returns the semantic channel of a node's output ("M","E","S","A","T").
func nodeOutputChannel(kind string) string {
	switch kind {
	case "subtitles", "transcribe", "translate", "project":
		return "S"
	case "speak", "dub", "mix":
		return "A"
	case "sequence", "edit", "autocut":
		return "E"
	case "text", "script", "director":
		return "T"
	default:
		return "M"
	}
}

// nodeInputChannel returns the accepted semantic channels for input slot k of kind.
func nodeInputChannels(kind string, slot int) string {
	switch kind {
	case "media", "subtitles":
		return ""
	case "text", "script", "director":
		return "TS"
	case "image":
		return "TME"
	case "transcribe":
		return "MEA"
	case "translate":
		return "S"
	case "project":
		if slot == 0 {
			return "S"
		}
		return "E"
	case "autocut":
		if slot == 0 {
			return "ME"
		}
		return "S"
	case "edit":
		return "ME"
	case "sequence":
		return "MEA"
	case "speak":
		return "T"
	case "dub":
		if slot == 0 {
			return "S"
		}
		return "E"
	case "mix":
		return "AME"
	case "soundtrack":
		if slot == 0 {
			return "ME"
		}
		return "A"
	case "story":
		if slot == 0 {
			return "A"
		}
		return "ME"
	case "overlay":
		return "ME"
	case "compose":
		if slot == 0 {
			return "ME"
		}
		return "S"
	}
	return ""
}

// canConnectNodes reports whether upstream node from can connect to input slot in of node to.
func canConnectNodes(from, to flowNode, inSlot int) bool {
	if from.ID == to.ID {
		return false
	}
	out := nodeOutputChannel(from.Kind)
	accepted := nodeInputChannels(to.Kind, inSlot)
	return strings.Contains(accepted, out)
}

type quickSpawnOption struct {
	Kind       string
	TargetSlot int
	Label      string
	Detail     string
}

// quickSpawnOptionsFor returns compatible downstream or upstream node kinds for
// OpenTV-style port click or blank-drop quick-connect menus.
func quickSpawnOptionsFor(anchor flowNode, output bool, portIndex int) []quickSpawnOption {
	var out []quickSpawnOption
	if output {
		ch := nodeOutputChannel(anchor.Kind)
		candidates := []struct {
			kind string
			slot int
		}{
			{"script", 0}, {"director", 0}, {"text", 0}, {"image", 0}, {"speak", 0},
			{"transcribe", 0}, {"translate", 0}, {"autocut", 0}, {"project", 0},
			{"dub", 0}, {"sequence", 0}, {"edit", 0}, {"overlay", 0},
			{"soundtrack", 0}, {"compose", 0}, {"mix", 0}, {"story", 0},
		}
		for _, cand := range candidates {
			if cand.kind == anchor.Kind && (cand.kind == "media" || cand.kind == "subtitles") {
				continue
			}
			// Check first matching slot
			slot := -1
			for s := 0; s < 2; s++ {
				if strings.Contains(nodeInputChannels(cand.kind, s), ch) {
					slot = s
					break
				}
			}
			if slot >= 0 {
				out = append(out, quickSpawnOption{
					Kind:       cand.kind,
					TargetSlot: slot,
					Label:      kindLabel(cand.kind),
				})
			}
		}
		return out
	}
	accepted := nodeInputChannels(anchor.Kind, portIndex)
	for _, kind := range nodeKinds {
		if strings.Contains(accepted, nodeOutputChannel(kind)) {
			out = append(out, quickSpawnOption{
				Kind:       kind,
				TargetSlot: portIndex,
				Label:      kindLabel(kind),
			})
		}
	}
	return out
}

// Graph Undo/Redo (50-step stack, mirroring OpenTV's 50-step canvas history).
func (p *productionState) pushGraphUndo(label string) {
	snap := graphSnapshot{
		label:    label,
		graph:    p.snapshotGraph(),
		selected: p.selected,
	}
	p.graphUndo = append(p.graphUndo[max(0, len(p.graphUndo)-49):], snap)
	p.graphRedo = nil
}

func (p *productionState) undoGraph(redo bool) bool {
	if redo {
		if len(p.graphRedo) == 0 {
			return false
		}
		cur := graphSnapshot{label: p.graphRedo[len(p.graphRedo)-1].label, graph: p.snapshotGraph(), selected: p.selected}
		next := p.graphRedo[len(p.graphRedo)-1]
		p.graphRedo = p.graphRedo[:len(p.graphRedo)-1]
		p.graphUndo = append(p.graphUndo, cur)
		next.graph.Sound = p.graph.Sound
		p.graph = next.graph
		p.selectNode(next.selected)
		p.syncSequenceFromGraph()
		return true
	}
	if len(p.graphUndo) == 0 {
		return false
	}
	cur := graphSnapshot{label: p.graphUndo[len(p.graphUndo)-1].label, graph: p.snapshotGraph(), selected: p.selected}
	prev := p.graphUndo[len(p.graphUndo)-1]
	p.graphUndo = p.graphUndo[:len(p.graphUndo)-1]
	p.graphRedo = append(p.graphRedo, cur)
	prev.graph.Sound = p.graph.Sound
	p.graph = prev.graph
	p.selectNode(prev.selected)
	p.syncSequenceFromGraph()
	return true
}

func (p *productionState) syncSequenceFromGraph() {
	if seq := p.node(p.sequence); seq != nil && seq.Kind == "sequence" {
		p.restoreTimeline(seq)
		p.invalidateSequence()
	}
}

func cloneFlowNode(n flowNode) flowNode {
	cp := n
	if n.Midi != nil {
		m := *n.Midi
		m.Notes = slices.Clone(m.Notes)
		cp.Midi = &m
	}
	if n.Position != nil {
		pt := *n.Position
		cp.Position = &pt
	}
	cp.Spans = slices.Clone(n.Spans)
	cp.Clips = cloneSequenceClips(n.Clips)
	cp.Inputs = slices.Clone(n.Inputs)
	cp.Gains = slices.Clone(n.Gains)
	cp.Voices = maps.Clone(n.Voices)
	cp.Tuning = maps.Clone(n.Tuning)
	cp.Roles = maps.Clone(n.Roles)
	cp.Speakers = maps.Clone(n.Speakers)
	cp.Titles = slices.Clone(n.Titles)
	cp.Adjust = cloneAdjust(n.Adjust)
	cp.Markers = slices.Clone(n.Markers)
	cp.Tracks = slices.Clone(n.Tracks)
	cp.Shots = slices.Clone(n.Shots)
	cp.Takes = slices.Clone(n.Takes)
	if n.Captions != nil {
		capCopy := *n.Captions
		cp.Captions = &capCopy
	}
	return cp
}

func (p *productionState) nextNodeID(kind string) string {
	for i := 1; ; i++ {
		id := fmt.Sprintf("%s%d", kind, i)
		if !slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool { return n.ID == id }) {
			return id
		}
	}
}

// findDownstreamIDs performs a BFS from startIDs along outgoing edges.
func (g workflowInput) findDownstreamIDs(startIDs []string) []string {
	outgoing := map[string][]string{}
	for _, n := range g.Nodes {
		for _, inID := range n.Inputs {
			if inID != "" {
				outgoing[inID] = append(outgoing[inID], n.ID)
			}
		}
	}
	visited := map[string]bool{}
	queue := make([]string, 0, len(startIDs))
	for _, id := range startIDs {
		if !visited[id] {
			visited[id] = true
			queue = append(queue, id)
		}
	}
	var downstream []string
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		for _, next := range outgoing[cur] {
			if !visited[next] {
				visited[next] = true
				downstream = append(downstream, next)
				queue = append(queue, next)
			}
		}
	}
	return downstream
}

// markDownstreamStale flags rendered downstream nodes as stale whenever an
// upstream node's content, parameters, or wiring changes (OpenTV stale propagation).
func (p *productionState) markDownstreamStale(changedIDs []string, reason string) []string {
	downstream := p.graph.findDownstreamIDs(changedIDs)
	if len(downstream) == 0 {
		return nil
	}
	set := map[string]bool{}
	for _, id := range downstream {
		set[id] = true
	}
	var marked []string
	for i := range p.graph.Nodes {
		n := &p.graph.Nodes[i]
		if !set[n.ID] {
			continue
		}
		hasOutput := (p.files != nil && p.files[n.ID] != "") || strings.TrimSpace(n.OutputText) != "" || len(n.Takes) > 0
		if !hasOutput {
			continue
		}
		n.Stale = true
		n.StaleReason = reason
		marked = append(marked, n.ID)
	}
	return marked
}

func (p *productionState) staleNodeIDs() []string {
	var out []string
	for _, n := range p.graph.Nodes {
		if n.Stale {
			out = append(out, n.ID)
		}
	}
	return out
}

// selectedNodeIDs returns all currently selected node IDs on the canvas.
func (p *productionState) selectedNodeIDs() []string {
	idxs := p.canvas.Selected()
	var ids []string
	for _, i := range idxs {
		if i >= 0 && i < len(p.graph.Nodes) {
			ids = append(ids, p.graph.Nodes[i].ID)
		}
	}
	if len(ids) == 0 && p.selected != "" && p.node(p.selected) != nil {
		ids = []string{p.selected}
	}
	return ids
}

// addNodeAt adds a node at a specific graph coordinate, avoiding collisions.
func (p *productionState) addNodeAt(kind string, x, y float32, preferredModel string) string {
	p.pushGraphUndo(locales.StudioAdd())
	id := p.nextNodeID(kind)
	for taken := true; taken; {
		taken = slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool {
			return n.Position != nil && n.Position.X > x-230 && n.Position.X < x+230 && n.Position.Y > y-130 && n.Position.Y < y+130
		})
		if taken {
			y += 140
		}
	}
	node := flowNode{ID: id, Kind: kind, Position: &canvasPoint{X: x, Y: y}}
	if kind == "dub" || kind == "speak" {
		node.Model = preferredModel
	}
	if kind == "image" {
		node.Aspect = "16:9"
		node.DurationMs = 4000
	}
	p.graph.Nodes = append(p.graph.Nodes, node)
	p.selectNode(id)
	return id
}

// quickSpawnNode spawns a compatible node from a port click/drop and wires it atomically.
func (p *productionState) quickSpawnNode(anchorID string, output bool, portIndex int, opt quickSpawnOption, dropX, dropY float32, preferredModel string) string {
	anchor := p.node(anchorID)
	if anchor == nil {
		return ""
	}
	p.pushGraphUndo(locales.StudioAdd())
	x, y := dropX, dropY
	if anchor.Position != nil {
		if output && x == anchor.Position.X {
			x = anchor.Position.X + 310
		} else if !output && x == anchor.Position.X {
			x = anchor.Position.X - 310
		}
	}
	for taken := true; taken; {
		taken = slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool {
			return n.Position != nil && n.Position.X > x-220 && n.Position.X < x+220 && n.Position.Y > y-120 && n.Position.Y < y+120
		})
		if taken {
			y += 140
		}
	}
	id := p.nextNodeID(opt.Kind)
	created := flowNode{ID: id, Kind: opt.Kind, Position: &canvasPoint{X: x, Y: y}}
	if opt.Kind == "dub" || opt.Kind == "speak" {
		created.Model = preferredModel
	}
	if opt.Kind == "image" {
		created.Aspect = "16:9"
		created.DurationMs = 4000
	}
	if output {
		for len(created.Inputs) <= opt.TargetSlot {
			created.Inputs = append(created.Inputs, "")
		}
		created.Inputs[opt.TargetSlot] = anchorID
		if created.Kind == "mix" {
			created.Gains = make([]float64, len(created.Inputs))
			for i := range created.Gains {
				created.Gains[i] = 1
			}
		}
	} else {
		for len(anchor.Inputs) <= portIndex {
			anchor.Inputs = append(anchor.Inputs, "")
		}
		anchor.Inputs[portIndex] = id
		if anchor.Kind == "mix" {
			for len(anchor.Gains) < len(anchor.Inputs) {
				anchor.Gains = append(anchor.Gains, 1)
			}
		}
	}
	p.graph.Nodes = append(p.graph.Nodes, created)
	p.selectNode(id)
	p.markDownstreamStale([]string{id}, locales.NodeStaleUpstreamChanged())
	return id
}

// duplicateNodes duplicates the given node IDs, remapping internal links and offsetting cleanly.
func (p *productionState) duplicateNodes(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	p.pushGraphUndo(locales.NodeDuplicate())
	idSet := map[string]bool{}
	for _, id := range ids {
		idSet[id] = true
	}
	remap := map[string]string{}
	var created []flowNode
	for _, n := range p.graph.Nodes {
		if !idSet[n.ID] {
			continue
		}
		cp := cloneFlowNode(n)
		newID := p.nextNodeID(n.Kind)
		for slices.ContainsFunc(created, func(x flowNode) bool { return x.ID == newID }) {
			newID += "x"
		}
		remap[n.ID] = newID
		cp.ID = newID
		if cp.Name != "" {
			cp.Name += " · 2"
		}
		if cp.Position != nil {
			cp.Position.X += 48
			cp.Position.Y += 48
		}
		cp.Takes = nil
		cp.ActiveTake = 0
		cp.Stale = false
		cp.StaleReason = ""
		created = append(created, cp)
	}
	for i := range created {
		for j, inID := range created[i].Inputs {
			if mapped, ok := remap[inID]; ok {
				created[i].Inputs[j] = mapped
			}
		}
	}
	startIdx := len(p.graph.Nodes)
	p.graph.Nodes = append(p.graph.Nodes, created...)
	var newIDs []string
	var newIdxs []int
	for i := range created {
		newIDs = append(newIDs, created[i].ID)
		newIdxs = append(newIdxs, startIdx+i)
	}
	if len(newIDs) > 0 {
		p.selected = newIDs[len(newIDs)-1]
		p.canvas.SelectMany(newIdxs)
	}
	return newIDs
}

// branchNodeAB creates an OpenTV-style parallel A/B comparison sibling that keeps
// the exact same upstream inputs so the user can compare different models/prompts side by side.
func (p *productionState) branchNodeAB(id string) string {
	orig := p.node(id)
	if orig == nil {
		return ""
	}
	p.pushGraphUndo(locales.NodeBranchAB())
	cp := cloneFlowNode(*orig)
	cp.ID = p.nextNodeID(orig.Kind)
	baseName := orig.Name
	if baseName == "" {
		baseName = kindLabel(orig.Kind)
	}
	cp.Name = baseName + " · B"
	if cp.Position != nil {
		cp.Position.Y += 164
	} else {
		cp.Position = &canvasPoint{X: 120, Y: 180}
	}
	cp.Takes = nil
	cp.ActiveTake = 0
	cp.Stale = false
	cp.StaleReason = ""
	p.graph.Nodes = append(p.graph.Nodes, cp)
	p.selectNode(cp.ID)
	return cp.ID
}

// copySelectedNodes copies selected nodes to the in-memory clipboard.
func (p *productionState) copySelectedNodes() int {
	ids := p.selectedNodeIDs()
	if len(ids) == 0 {
		return 0
	}
	idSet := map[string]bool{}
	for _, id := range ids {
		idSet[id] = true
	}
	var copied []flowNode
	for _, n := range p.graph.Nodes {
		if idSet[n.ID] {
			copied = append(copied, cloneFlowNode(n))
		}
	}
	p.nodeClip = &nodeClipboard{nodes: copied}
	return len(copied)
}

// pasteClipboardNodes pastes clipboard nodes near (gx, gy), preserving internal links.
func (p *productionState) pasteClipboardNodes(gx, gy float32) []string {
	if p.nodeClip == nil || len(p.nodeClip.nodes) == 0 {
		return nil
	}
	p.pushGraphUndo(locales.NodePaste())
	minX, minY := float32(math.MaxFloat32), float32(math.MaxFloat32)
	for _, n := range p.nodeClip.nodes {
		if n.Position != nil {
			minX = min(minX, n.Position.X)
			minY = min(minY, n.Position.Y)
		}
	}
	if minX == math.MaxFloat32 {
		minX, minY = 0, 0
	}
	remap := map[string]string{}
	var pasted []flowNode
	for _, n := range p.nodeClip.nodes {
		cp := cloneFlowNode(n)
		newID := p.nextNodeID(n.Kind)
		for slices.ContainsFunc(pasted, func(x flowNode) bool { return x.ID == newID }) {
			newID += "p"
		}
		remap[n.ID] = newID
		cp.ID = newID
		if cp.Position != nil {
			cp.Position.X = gx + (cp.Position.X - minX)
			cp.Position.Y = gy + (cp.Position.Y - minY)
		} else {
			cp.Position = &canvasPoint{X: gx, Y: gy}
		}
		cp.Takes = nil
		cp.ActiveTake = 0
		pasted = append(pasted, cp)
	}
	for i := range pasted {
		for j, inID := range pasted[i].Inputs {
			if mapped, ok := remap[inID]; ok {
				pasted[i].Inputs[j] = mapped
			} else if p.node(inID) == nil {
				pasted[i].Inputs[j] = ""
			}
		}
	}
	startIdx := len(p.graph.Nodes)
	p.graph.Nodes = append(p.graph.Nodes, pasted...)
	var newIDs []string
	var newIdxs []int
	for i := range pasted {
		newIDs = append(newIDs, pasted[i].ID)
		newIdxs = append(newIdxs, startIdx+i)
	}
	if len(newIDs) > 0 {
		p.selected = newIDs[len(newIDs)-1]
		p.canvas.SelectMany(newIdxs)
	}
	return newIDs
}

// deleteNodes removes the given node IDs (always preserving at least 1 node) and cleans references.
func (p *productionState) deleteNodes(ids []string) int {
	if len(ids) == 0 || len(p.graph.Nodes) <= 1 {
		return 0
	}
	del := map[string]bool{}
	for _, id := range ids {
		del[id] = true
	}
	// Never empty the entire graph; keep at least one node.
	remaining := 0
	for _, n := range p.graph.Nodes {
		if !del[n.ID] {
			remaining++
		}
	}
	if remaining == 0 {
		delete(del, p.graph.Nodes[0].ID)
	}
	p.pushGraphUndo(locales.StudioRemove())
	removed := 0
	kept := make([]flowNode, 0, len(p.graph.Nodes))
	for _, n := range p.graph.Nodes {
		if del[n.ID] {
			removed++
			continue
		}
		for i, inID := range n.Inputs {
			if del[inID] {
				n.Inputs[i] = ""
			}
		}
		kept = append(kept, n)
	}
	if removed == 0 {
		return 0
	}
	p.graph.Nodes = kept
	p.graph.Targets = slices.DeleteFunc(p.graph.Targets, func(id string) bool { return p.node(id) == nil })
	if len(p.graph.Targets) == 0 && len(kept) > 0 {
		p.graph.Targets = []string{kept[0].ID}
	}
	if p.node(p.selected) == nil && len(kept) > 0 {
		p.selectNode(kept[0].ID)
	} else {
		p.canvas.Select(slices.IndexFunc(p.graph.Nodes, func(n flowNode) bool { return n.ID == p.selected }))
	}
	p.updateClipSources()
	return removed
}

// deleteLinkIndex removes a single edge by its canvasGraph link index.
func (p *productionState) deleteLinkIndex(linkIdx int) bool {
	g := p.canvasGraph()
	if linkIdx < 0 || linkIdx >= len(g.Links) {
		return false
	}
	l := g.Links[linkIdx]
	if l.To < 0 || l.To >= len(p.graph.Nodes) {
		return false
	}
	p.pushGraphUndo(locales.NodeDisconnect())
	target := &p.graph.Nodes[l.To]
	if l.In >= 0 && l.In < len(target.Inputs) {
		target.Inputs[l.In] = ""
	}
	p.markDownstreamStale([]string{target.ID}, locales.NodeStaleUpstreamChanged())
	p.updateClipSources()
	return true
}

// alignSelectedNodes mirrors OpenTV's MultiSelectBar alignment modes:
// "left", "top", "center-y", "distribute-x".
func (p *productionState) alignSelectedNodes(mode string) bool {
	ids := p.selectedNodeIDs()
	if len(ids) < 2 {
		return false
	}
	var idxs []int
	for i, n := range p.graph.Nodes {
		if slices.Contains(ids, n.ID) {
			idxs = append(idxs, i)
		}
	}
	if len(idxs) < 2 {
		return false
	}
	p.pushGraphUndo(locales.NodeAlign())
	posOf := func(i int) *canvasPoint {
		if p.graph.Nodes[i].Position == nil {
			p.graph.Nodes[i].Position = &canvasPoint{X: float32(i%3) * 300, Y: float32(i/3) * 200}
		}
		return p.graph.Nodes[i].Position
	}
	switch mode {
	case "left":
		minX := posOf(idxs[0]).X
		for _, i := range idxs[1:] {
			minX = min(minX, posOf(i).X)
		}
		for _, i := range idxs {
			posOf(i).X = minX
		}
	case "top":
		minY := posOf(idxs[0]).Y
		for _, i := range idxs[1:] {
			minY = min(minY, posOf(i).Y)
		}
		for _, i := range idxs {
			posOf(i).Y = minY
		}
	case "center-y":
		var sum float32
		for _, i := range idxs {
			_, h := p.canvas.NodeSize(i)
			sum += posOf(i).Y + h/2
		}
		avg := sum / float32(len(idxs))
		for _, i := range idxs {
			_, h := p.canvas.NodeSize(i)
			posOf(i).Y = float32(math.Round(float64(avg - h/2)))
		}
	case "distribute-x":
		slices.SortFunc(idxs, func(a, b int) int {
			pa, pb := posOf(a), posOf(b)
			if pa.X != pb.X {
				return cmp.Compare(pa.X, pb.X)
			}
			return cmp.Compare(pa.Y, pb.Y)
		})
		const minGap = float32(48)
		var totalW float32
		widths := make([]float32, len(idxs))
		for k, i := range idxs {
			w, _ := p.canvas.NodeSize(i)
			widths[k] = w
			totalW += w
		}
		firstX := posOf(idxs[0]).X
		lastX := posOf(idxs[len(idxs)-1]).X
		totalSpan := lastX + widths[len(widths)-1] - firstX
		gap := max(minGap, (totalSpan-totalW)/float32(len(idxs)-1))
		cursor := firstX
		for k, i := range idxs {
			posOf(i).X = float32(math.Round(float64(cursor)))
			cursor += widths[k] + gap
		}
	default:
		return false
	}
	return true
}

// autoLayoutGraph implements OpenTV's computeCompactAutoLayout algorithm:
// topological longest-path layering + parent barycenter vertical ordering to minimize wire crossings.
func (p *productionState) autoLayoutGraph() {
	if len(p.graph.Nodes) == 0 {
		return
	}
	p.pushGraphUndo(locales.NodeAutoLayout())
	p.autoLayoutGraphNoUndo()
}

func (p *productionState) autoLayoutGraphNoUndo() {
	nodes := p.graph.Nodes
	if len(nodes) == 0 {
		return
	}
	const (
		startX = float32(64)
		startY = float32(64)
		colGap = float32(96)
		rowGap = float32(44)
	)
	idxByID := map[string]int{}
	for i, n := range nodes {
		idxByID[n.ID] = i
	}
	inDeg := make([]int, len(nodes))
	outgoing := make([][]int, len(nodes))
	incoming := make([][]int, len(nodes))
	seen := map[[2]int]bool{}
	for to, n := range nodes {
		for _, srcID := range n.Inputs {
			from, ok := idxByID[srcID]
			if !ok || from == to {
				continue
			}
			key := [2]int{from, to}
			if seen[key] {
				continue
			}
			seen[key] = true
			outgoing[from] = append(outgoing[from], to)
			incoming[to] = append(incoming[to], from)
			inDeg[to]++
		}
	}
	levels := make([]int, len(nodes))
	var queue []int
	for i := range nodes {
		if inDeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	slices.SortFunc(queue, func(a, b int) int {
		ya, yb := float32(0), float32(0)
		if nodes[a].Position != nil {
			ya = nodes[a].Position.Y
		}
		if nodes[b].Position != nil {
			yb = nodes[b].Position.Y
		}
		return cmp.Compare(ya, yb)
	})
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		for _, nxt := range outgoing[cur] {
			if levels[cur]+1 > levels[nxt] {
				levels[nxt] = levels[cur] + 1
			}
			inDeg[nxt]--
			if inDeg[nxt] == 0 {
				queue = append(queue, nxt)
			}
		}
	}
	maxLevel := 0
	cols := map[int][]int{}
	for i, lv := range levels {
		maxLevel = max(maxLevel, lv)
		cols[lv] = append(cols[lv], i)
	}
	placedY := map[int]float32{}
	cursorX := startX
	for lv := 0; lv <= maxLevel; lv++ {
		col := cols[lv]
		if len(col) == 0 {
			continue
		}
		bary := map[int]float32{}
		for _, i := range col {
			var sum float32
			cnt := 0
			for _, par := range incoming[i] {
				if py, ok := placedY[par]; ok {
					sum += py
					cnt++
				}
			}
			if cnt > 0 {
				bary[i] = sum / float32(cnt)
			} else if nodes[i].Position != nil {
				bary[i] = nodes[i].Position.Y
			}
		}
		slices.SortFunc(col, func(a, b int) int {
			if bary[a] != bary[b] {
				return cmp.Compare(bary[a], bary[b])
			}
			return cmp.Compare(a, b)
		})
		cursorY := startY
		var maxW float32
		for _, i := range col {
			w, h := p.canvas.NodeSize(i)
			p.graph.Nodes[i].Position = &canvasPoint{X: cursorX, Y: cursorY}
			placedY[i] = cursorY + h/2
			cursorY += h + rowGap
			maxW = max(maxW, w)
		}
		cursorX += maxW + colGap
	}
	p.fitted = false
}

// recordNodeTake appends a versioned execution take (v1 / v2 / ...) on node id and selects it.
func (p *productionState) recordNodeTake(id, model, prompt, file, text string, shots []scriptShot, durationMs int64) {
	n := p.node(id)
	if n == nil {
		return
	}
	take := nodeTake{
		ID:         fmt.Sprintf("v%d", len(n.Takes)+1),
		CreatedAt:  time.Now().Format("15:04:05"),
		Model:      model,
		Prompt:     prompt,
		OutputFile: file,
		OutputText: text,
		Shots:      slices.Clone(shots),
		DurationMs: durationMs,
	}
	n.Takes = append(n.Takes, take)
	if len(n.Takes) > 20 {
		n.Takes = n.Takes[len(n.Takes)-20:]
	}
	n.ActiveTake = len(n.Takes) - 1
	n.Stale = false
	n.StaleReason = ""
	if file != "" {
		if p.files == nil {
			p.files = map[string]string{}
		}
		if p.files[id] != file {
			p.files[id] = file
			delete(p.resultInfo, id)
		}
	}
	if text != "" {
		n.OutputText = text
	}
	if len(shots) > 0 {
		n.Shots = slices.Clone(shots)
	}
}

// selectNodeTake activates take index k on node id and updates live preview files/text.
func (p *productionState) selectNodeTake(id string, index int) bool {
	n := p.node(id)
	if n == nil || index < 0 || index >= len(n.Takes) {
		return false
	}
	n.ActiveTake = index
	tk := n.Takes[index]
	if tk.OutputFile != "" {
		if p.files == nil {
			p.files = map[string]string{}
		}
		if p.files[id] != tk.OutputFile {
			p.files[id] = tk.OutputFile
			delete(p.resultInfo, id)
		}
	}
	if tk.OutputText != "" {
		n.OutputText = tk.OutputText
	}
	if len(tk.Shots) > 0 {
		n.Shots = slices.Clone(tk.Shots)
	}
	p.markDownstreamStale([]string{id}, locales.NodeStaleTakeSwitched())
	return true
}

// buildPreflightRows analyzes the execution plan for targets so RunReviewDialog
// can show every step that will run, be reused, or is blocked before launching.
func (a *NativeApp) buildPreflightRows(targets []string) ([]nodePreflightRow, bool) {
	p := &a.production
	in := p.snapshotGraph()
	in.Targets = slices.Clone(targets)
	seen := map[string]bool{}
	var order []string
	var visit func(string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		n := p.node(id)
		if n == nil {
			return
		}
		for _, inID := range n.Inputs {
			if inID != "" {
				visit(inID)
			}
		}
		order = append(order, id)
	}
	for _, t := range targets {
		visit(t)
	}
	// Resolve validation errors per node.
	var rows []nodePreflightRow
	needsPaid := false
	types := map[string]string{}
	for _, id := range order {
		n := p.node(id)
		if n == nil {
			continue
		}
		var ports strings.Builder
		missingUpstream := false
		for _, inID := range n.Inputs {
			if inID == "" || types[inID] == "" {
				missingUpstream = true
			} else {
				ports.WriteString(types[inID])
			}
		}
		row := nodePreflightRow{
			NodeID:   n.ID,
			Label:    kindLabel(n.Kind) + " · " + a.nodeSummary(*n),
			Kind:     n.Kind,
			State:    "run",
			External: nodeUsesExternalService(*n),
		}
		if missingUpstream {
			row.State = "blocked"
			row.Reason = locales.StudioConnect()
			types[n.ID] = nodeOutputChannel(n.Kind)
		} else {
			testNode := *n
			if testNode.Kind == "subtitles" && testNode.Path == "" && len(a.activeDocument().Cues) > 0 {
				testNode.Path = "workbench-active.srt"
			}
			outType, err := testNode.validate(ports.String())
			if err != nil && !(testNode.Kind == "subtitles" && testNode.Path == "workbench-active.srt") {
				row.State = "blocked"
				row.Reason = err.Error()
				types[n.ID] = nodeOutputChannel(n.Kind)
			} else {
				if outType == "" {
					outType = nodeOutputChannel(n.Kind)
				}
				types[n.ID] = outType
				if canReuseNode(*n, p.files, targets) {
					row.State = "reuse"
				}
			}
		}
		if row.External && row.State != "reuse" {
			needsPaid = true
		}
		rows = append(rows, row)
	}
	return rows, needsPaid
}

type workflowTemplate struct {
	ID          string
	Name        func() string
	Description func() string
	Category    string
	Build       func(mediaPath, speechModel string) workflowInput
}

var builtinWorkflowTemplates = []workflowTemplate{
	{
		ID:          "bilingual-film",
		Name:        locales.NodeTemplateBilingualName,
		Description: locales.NodeTemplateBilingualDesc,
		Category:    "subtitle",
		Build: func(mediaPath, speechModel string) workflowInput {
			return workflowInput{
				Nodes: []flowNode{
					{ID: "media1", Kind: "media", Name: "Source Video", Path: mediaPath, Position: &canvasPoint{60, 80}},
					{ID: "asr1", Kind: "transcribe", Inputs: []string{"media1"}, Position: &canvasPoint{360, 80}},
					{ID: "trans1", Kind: "translate", Inputs: []string{"asr1"}, Language: "zh-CN", Position: &canvasPoint{660, 80}},
					{ID: "comp1", Kind: "compose", Mode: "hard", Inputs: []string{"media1", "trans1"}, Position: &canvasPoint{960, 80}},
				},
				Targets: []string{"comp1"},
			}
		},
	},
	{
		ID:          "autocut-dub",
		Name:        locales.NodeTemplateDubbingName,
		Description: locales.NodeTemplateDubbingDesc,
		Category:    "dub",
		Build: func(mediaPath, speechModel string) workflowInput {
			return workflowInput{
				Nodes: []flowNode{
					{ID: "media1", Kind: "media", Path: mediaPath, Position: &canvasPoint{60, 60}},
					{ID: "sub1", Kind: "subtitles", Position: &canvasPoint{60, 220}},
					{ID: "cut1", Kind: "autocut", Inputs: []string{"media1", "sub1"}, Position: &canvasPoint{360, 60}},
					{ID: "proj1", Kind: "project", Inputs: []string{"sub1", "cut1"}, Position: &canvasPoint{360, 220}},
					{ID: "dub1", Kind: "dub", Model: speechModel, Inputs: []string{"proj1"}, Position: &canvasPoint{660, 220}},
					{ID: "film1", Kind: "soundtrack", Inputs: []string{"cut1", "dub1"}, Position: &canvasPoint{960, 120}},
				},
				Targets: []string{"film1"},
			}
		},
	},
	{
		ID:          "ai-short-drama",
		Name:        locales.NodeTemplateShortDramaName,
		Description: locales.NodeTemplateShortDramaDesc,
		Category:    "creative",
		Build: func(mediaPath, speechModel string) workflowInput {
			return workflowInput{
				Entities: []storyEntity{
					{ID: "char1", Name: "Lead", Kind: "character", Description: "Main protagonist", VisualPrompt: "cinematic portrait, consistent outfit, dramatic lighting"},
					{ID: "scene1", Name: "Neon Street", Kind: "scene", Description: "Rainy night alley", VisualPrompt: "wet reflections, moody neon cyan and amber lights, 35mm lens"},
				},
				Nodes: []flowNode{
					{ID: "idea1", Kind: "text", Name: "Story Idea", Text: "A 30-second suspense short in a rainy neon city", Position: &canvasPoint{60, 140}},
					{ID: "dir1", Kind: "director", Name: "AI Director", Inputs: []string{"idea1"}, Style: "cinematic 9:16 thriller", Position: &canvasPoint{360, 140}},
					{ID: "img1", Kind: "image", Name: "Shot 1 Keyframe", Aspect: "9:16", Inputs: []string{"dir1"}, Text: "Opening wide establishing shot in rain", Position: &canvasPoint{660, 40}},
					{ID: "img2", Kind: "image", Name: "Shot 2 Close-up", Aspect: "9:16", Inputs: []string{"dir1"}, Text: "Dramatic close-up reaction shot", Position: &canvasPoint{660, 200}},
					{ID: "vo1", Kind: "speak", Name: "Narration", Model: speechModel, Inputs: []string{"dir1"}, Position: &canvasPoint{660, 360}},
					{ID: "montage1", Kind: "story", Name: "Final Cut", Inputs: []string{"vo1", "img1", "img2"}, Position: &canvasPoint{980, 180}},
				},
				Targets: []string{"montage1"},
			}
		},
	},
	{
		ID:          "narrated-montage",
		Name:        locales.NodeTemplateMontageName,
		Description: locales.NodeTemplateMontageDesc,
		Category:    "creative",
		Build: func(mediaPath, speechModel string) workflowInput {
			return workflowInput{
				Nodes: []flowNode{
					{ID: "script1", Kind: "script", Name: "Narration Script", Text: "3-part product showcase voiceover and visual brief", Position: &canvasPoint{60, 140}},
					{ID: "voice1", Kind: "speak", Name: "Voiceover", Model: speechModel, Inputs: []string{"script1"}, Position: &canvasPoint{360, 60}},
					{ID: "img1", Kind: "image", Name: "Hero Visual", Aspect: "16:9", Inputs: []string{"script1"}, Text: "Studio product hero shot on dark obsidian table", Position: &canvasPoint{360, 220}},
					{ID: "story1", Kind: "story", Name: "Montage Video", Inputs: []string{"voice1", "img1"}, Position: &canvasPoint{680, 140}},
					{ID: "asr1", Kind: "transcribe", Inputs: []string{"voice1"}, Position: &canvasPoint{680, 300}},
					{ID: "out1", Kind: "compose", Mode: "hard", Inputs: []string{"story1", "asr1"}, Position: &canvasPoint{980, 200}},
				},
				Targets: []string{"out1"},
			}
		},
	},
}

func formatEntitiesPrompt(entities []storyEntity) string {
	if len(entities) == 0 {
		return ""
	}
	var b strings.Builder
	for _, e := range entities {
		fmt.Fprintf(&b, "- [%s] %s: %s", e.Kind, e.Name, e.Description)
		if e.VisualPrompt != "" {
			fmt.Fprintf(&b, " (Visual: %s)", e.VisualPrompt)
		}
		if e.Voice != "" {
			fmt.Fprintf(&b, " (Voice: %s)", e.Voice)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func formatShotsMarkdown(shots []scriptShot) string {
	var b strings.Builder
	for i, sh := range shots {
		fmt.Fprintf(&b, "### Shot %d · %s", i+1, sh.Title)
		if sh.DurationSec > 0 {
			fmt.Fprintf(&b, " (%ds)", sh.DurationSec)
		}
		b.WriteString("\n")
		if sh.Scene != "" {
			fmt.Fprintf(&b, "- Scene: %s\n", sh.Scene)
		}
		if sh.Camera != "" {
			fmt.Fprintf(&b, "- Camera: %s\n", sh.Camera)
		}
		if sh.VisualPrompt != "" {
			fmt.Fprintf(&b, "- Visual: %s\n", sh.VisualPrompt)
		}
		if sh.Dialogue != "" {
			fmt.Fprintf(&b, "- Dialogue: %s\n", sh.Dialogue)
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

func parseScriptShots(raw string) []scriptShot {
	s := strings.TrimSpace(raw)
	if start := strings.Index(s, "["); start >= 0 {
		if end := strings.LastIndex(s, "]"); end > start {
			s = s[start : end+1]
		}
	}
	var shots []scriptShot
	if err := json.Unmarshal([]byte(s), &shots); err != nil {
		return nil
	}
	for i := range shots {
		if shots[i].ID == "" {
			shots[i].ID = fmt.Sprintf("shot-%d", i+1)
		}
		if shots[i].Title == "" {
			shots[i].Title = fmt.Sprintf("Shot %d", i+1)
		}
		if shots[i].DurationSec <= 0 {
			shots[i].DurationSec = 4
		}
	}
	return shots
}

// expandDirectorShots turns structured shots on a script/director node into
// wired image + speak + story downstream nodes automatically (OpenTV auto-wire).
func (p *productionState) expandDirectorShots(directorID, speechModel string) int {
	dir := p.node(directorID)
	if dir == nil || len(dir.Shots) == 0 {
		return 0
	}
	p.pushGraphUndo(locales.NodeExpandShots())
	baseX, baseY := float32(360), float32(60)
	if dir.Position != nil {
		baseX, baseY = dir.Position.X+310, dir.Position.Y
	}
	var imageIDs []string
	var dialogueLines []string
	added := 0
	for i, sh := range dir.Shots {
		imgID := p.nextNodeID("image")
		imgNode := flowNode{
			ID:         imgID,
			Kind:       "image",
			Name:       sh.Title,
			Inputs:     []string{directorID},
			Text:       strings.TrimSpace(sh.VisualPrompt),
			Style:      dir.Style,
			Aspect:     dir.Aspect,
			DurationMs: int64(max(2, sh.DurationSec)) * 1000,
			Position:   &canvasPoint{X: baseX, Y: baseY + float32(i)*156},
		}
		if imgNode.Aspect == "" {
			imgNode.Aspect = "16:9"
		}
		p.graph.Nodes = append(p.graph.Nodes, imgNode)
		dir = p.node(directorID)
		dir.Shots[i].ImageNodeID = imgID
		imageIDs = append(imageIDs, imgID)
		if d := strings.TrimSpace(sh.Dialogue); d != "" {
			dialogueLines = append(dialogueLines, d)
		}
		added++
	}
	if len(imageIDs) > 0 {
		voID := p.nextNodeID("speak")
		voText := strings.Join(dialogueLines, "\n")
		if voText == "" {
			voText = dir.Text
		}
		p.graph.Nodes = append(p.graph.Nodes, flowNode{
			ID:       voID,
			Kind:     "speak",
			Name:     locales.NodeShotNarration(),
			Model:    speechModel,
			Text:     voText,
			Inputs:   []string{directorID},
			Position: &canvasPoint{X: baseX, Y: baseY + float32(len(imageIDs))*156},
		})
		storyID := p.nextNodeID("story")
		storyInputs := append([]string{voID}, imageIDs...)
		p.graph.Nodes = append(p.graph.Nodes, flowNode{
			ID:       storyID,
			Kind:     "story",
			Name:     locales.NodeShotFinalCut(),
			Inputs:   storyInputs,
			Position: &canvasPoint{X: baseX + 320, Y: baseY + float32(len(imageIDs)-1)*78},
		})
		p.graph.Targets = []string{storyID}
		p.selectNode(storyID)
		added += 2
	}
	return added
}
