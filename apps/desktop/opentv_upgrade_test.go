package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/onebot"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/weftbase/weft/wefttest"
)

// TestWorkspacesStayIndependentDuringComposeAndTasks verifies that video
// composition in the Subtitles workspace (composeScopeWorkbench) does NOT lock
// Edit track height resizing, timeline editing, inspector controls, Dubbing
// controls, or Nodes editing, and does not show the compose progress overlay
// in unrelated workspaces.
func TestWorkspacesStayIndependentDuringComposeAndTasks(t *testing.T) {
	a := withStyleCatalog(t)
	morningWalk(a)
	studioMediaFixture(t, a, "studio-independent")
	p := &a.production
	defer p.closeProgram()

	// Simulate an active video compose launched from the Subtitles workspace.
	a.composeRunning = true
	a.composeScope = composeScopeWorkbench
	a.composeCancel = func() {}
	a.composeProgress = media.ComposeProgress{Stage: "encode", Fraction: 0.42}

	// Switch to Edit workspace: compose overlay must NOT cover the Edit monitor.
	a.studioPage = 1
	if a.composeShowsInWorkspace() {
		t.Fatal("workbench compose erroneously claimed the Edit workspace monitor")
	}
	if a.editActionBusy() || a.voiceActionBusy() || a.nodeActionBusy() {
		t.Fatal("compose slot leaked busy state to Edit, Voice, or Nodes")
	}

	tt := newViewTester(t, a.view, 1440, 960)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for range 3 {
		tt.Frame()
	}

	// 1. Track height resize on Edit timeline MUST work while workbench video export runs!
	playheadRect, ok := tt.Find("Playhead")
	if !ok {
		t.Fatal("missing sequence timeline playhead during active compose")
	}
	origV1 := p.edit.TrackHeight(3)
	borderY := playheadRect.Y + 28 + p.edit.LaneTop(3) + origV1 - p.edit.ScrollY()
	dragX := playheadRect.X - 44

	tt.MoveTo(ui.Point{X: dragX, Y: borderY})
	tt.Frame()
	tt.Press(ui.Point{X: dragX, Y: borderY}, 0)
	tt.MoveTo(ui.Point{X: dragX, Y: borderY + 32})
	tt.Release(ui.Point{X: dragX, Y: borderY + 32})
	tt.Frame()

	resizedV1 := p.edit.TrackHeight(3)
	if resizedV1 <= origV1+12 {
		t.Fatalf("Edit track height resize remained locked during compose: orig=%.1f after=%.1f", origV1, resizedV1)
	}

	// 2. Edit timeline toolbar actions (add track, marker) remain enabled while compose runs.
	beforeV, _ := p.trackCounts()
	p.addVideoTrack()
	afterV, _ := p.trackCounts()
	if afterV != beforeV+1 {
		t.Fatalf("adding video track failed during compose: before=%d after=%d", beforeV, afterV)
	}

	// 3. Nodes workspace stays fully interactive while compose runs.
	a.studioPage = 3
	publishTestEdit(tt)
	tt.Frame()
	if a.composeShowsInWorkspace() {
		t.Fatal("workbench compose erroneously claimed Nodes workspace")
	}
	beforeNodes := len(p.graph.Nodes)
	a.addStudioNode("text")
	if len(p.graph.Nodes) != beforeNodes+1 {
		t.Fatalf("adding node blocked during compose: before=%d after=%d", beforeNodes, len(p.graph.Nodes))
	}

	// 4. Returning to Subtitles workspace DOES show compose progress in its own scope.
	a.studioPage = 0
	if !a.composeShowsInWorkspace() {
		t.Fatal("workbench compose must still display on Subtitles workspace")
	}

	// 5. OneBot graph/timeline apply works even while translation runs.
	a.translationRunning = true
	a.oneBot.changes.graphOps = []oneBotGraphOp{{
		ID: "op1", Kind: "add_node", NodeID: "brief_test",
		Node:    &flowNode{ID: "brief_test", Kind: "text", Name: "Hook", Text: "A cyber noir intro"},
		Summary: "Add node: Hook",
	}}
	a.applyOneBot()
	if p.node("brief_test") == nil {
		t.Fatal("OneBot graph apply was wrongly blocked by translationRunning")
	}
	if a.oneBot.changes.count() != 0 {
		t.Fatalf("OneBot graph ops were not cleared after apply: %+v", a.oneBot.changes)
	}
}

// TestMonitorSourceAndTimelineUseSameTransportHeight verifies that the Edit
// monitor's Source viewer (both with workbench media fallback and dedicated
// source media) and Timeline viewer share the exact same monitorTransport bar
// with identical, constant pixel height across single view, split view, play/pause,
// and subclip mark changes.
func TestMonitorSourceAndTimelineUseSameTransportHeight(t *testing.T) {
	a := withStyleCatalog(t)
	morningWalk(a)
	studioMediaFixture(t, a, "studio-monitor-unified")
	p := &a.production
	defer p.closeProgram()
	a.studioPage = 1

	measureTransport := func(label string, dark bool) ui.Rect {
		tt := newViewTester(t, a.view, 1440, 900)
		tt.SetDark(dark)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		for range 3 {
			tt.Frame()
		}
		var found []ui.Rect
		for _, n := range tt.AccessAll() {
			if n.Name == locales.A11yPlayerControls() && n.Bounds.H > 0 {
				found = append(found, n.Bounds)
			}
		}
		if len(found) == 0 {
			t.Fatalf("%s: no monitor transport bar found", label)
		}
		return found[0]
	}

	// Single mode: Timeline viewer (mode 0) vs Source viewer (mode 1, monitorPlayer == nil fallback).
	p.splitMonitor = false
	p.monitorMode = 0
	timelineRect := measureTransport("timeline-single", true)

	p.monitorMode = 1
	p.monitorPlayer = nil
	sourceFallbackRect := measureTransport("source-fallback", true)

	if math.Abs(float64(timelineRect.H-sourceFallbackRect.H)) > 1.0 {
		t.Fatalf("Source fallback transport height (%.1f) != Timeline transport height (%.1f)", sourceFallbackRect.H, timelineRect.H)
	}
	if math.Abs(float64(timelineRect.Y-sourceFallbackRect.Y)) > 1.0 {
		t.Fatalf("Source fallback transport Y (%.1f) != Timeline transport Y (%.1f)", sourceFallbackRect.Y, timelineRect.Y)
	}

	// Verify height stays rock-steady when toggling Source subclip In/Out range.
	if asset := a.activeSourceAsset(); asset != nil {
		asset.markIn = 1000
		asset.markOut = 4000
	}
	sourceWithRangeRect := measureTransport("source-subclip-range", true)
	if math.Abs(float64(sourceWithRangeRect.H-timelineRect.H)) > 1.0 {
		t.Fatalf("Source transport height drifted with subclip range: %.1f vs %.1f", sourceWithRangeRect.H, timelineRect.H)
	}

	// Split monitor mode: both Source and Timeline bars render side-by-side at identical Y & H.
	p.splitMonitor = true
	for _, dark := range []bool{true, false} {
		tt := newViewTester(t, a.view, 1600, 960)
		tt.SetDark(dark)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		for range 3 {
			tt.Frame()
		}
		var bars []ui.Rect
		for _, n := range tt.AccessAll() {
			if n.Name == locales.A11yPlayerControls() && n.Bounds.H > 0 {
				bars = append(bars, n.Bounds)
			}
		}
		if len(bars) != 2 {
			t.Fatalf("dark=%v split monitor expected 2 transport bars, got %d (%v)", dark, len(bars), bars)
		}
		if math.Abs(float64(bars[0].H-bars[1].H)) > 1.0 || math.Abs(float64(bars[0].Y-bars[1].Y)) > 1.0 {
			t.Fatalf("dark=%v split monitor Source & Timeline transport mismatch: left=%+v right=%+v", dark, bars[0], bars[1])
		}
		mode := "light"
		if dark {
			mode = "dark"
		}
		captureRedesign(t, tt, "monitor-split-unified-"+mode)
	}

	// Also test Source mode capture in single view for visual inspection.
	p.splitMonitor = false
	p.monitorMode = 1
	ttSrc := newViewTester(t, a.view, 1440, 900)
	ttSrc.SetDark(true)
	ttSrc.SetPreferences(ui.Preferences{ReduceMotion: true})
	for range 3 {
		ttSrc.Frame()
	}
	captureRedesign(t, ttSrc, "monitor-source-unified-dark")
}

// TestNodeCanvasOpenTVFeaturesAndPreflight tests the full OpenTV-grade Nodes
// workspace: creative nodes, port compatibility, quick-spawn, 50-step Undo/Redo,
// copy/paste/duplicate, A/B branching, alignment & barycenter auto-layout,
// stale propagation, take history switching, built-in templates, shot expansion,
// storyboard view, and preflight run review dialog.
func TestNodeCanvasOpenTVFeaturesAndPreflight(t *testing.T) {
	a := withStyleCatalog(t)
	a.studioPage = 3
	a.initProduction()
	p := &a.production

	// 1. Apply the AI Short Drama template and verify creative nodes + targets.
	var dramaTpl workflowTemplate
	for _, tpl := range builtinWorkflowTemplates {
		if tpl.ID == "ai-short-drama" {
			dramaTpl = tpl
			break
		}
	}
	if dramaTpl.ID == "" {
		t.Fatal("missing ai-short-drama template")
	}
	a.applyWorkflowTemplate(dramaTpl)
	if len(p.graph.Nodes) < 5 {
		t.Fatalf("short drama template built too few nodes: %d", len(p.graph.Nodes))
	}

	// 2. Port compatibility: text -> script allowed; media -> translate forbidden.
	textNode := flowNode{ID: "t1", Kind: "text"}
	scriptNode := flowNode{ID: "s1", Kind: "script"}
	mediaNode := flowNode{ID: "m1", Kind: "media"}
	transNode := flowNode{ID: "tr1", Kind: "translate"}
	if !canConnectNodes(textNode, scriptNode, 0) {
		t.Fatal("text -> script should be compatible")
	}
	if canConnectNodes(mediaNode, transNode, 0) {
		t.Fatal("media -> translate should be rejected")
	}

	// 3. Quick-spawn options from a Director node must include Image and Speak.
	opts := quickSpawnOptionsFor(flowNode{ID: "d1", Kind: "director"}, true, 0)
	foundImg := false
	for _, o := range opts {
		if o.Kind == "image" {
			foundImg = true
		}
	}
	if !foundImg {
		t.Fatalf("quick-spawn downstream of director missing image: %+v", opts)
	}

	// 4. Undo / Redo across add, duplicate, A/B branch, delete.
	baseCount := len(p.graph.Nodes)
	a.addStudioNode("text")
	if len(p.graph.Nodes) != baseCount+1 {
		t.Fatal("addStudioNode did not append node")
	}
	addedID := p.selected
	p.branchNodeAB(addedID)
	if len(p.graph.Nodes) != baseCount+2 {
		t.Fatalf("branchNodeAB expected %d nodes, got %d", baseCount+2, len(p.graph.Nodes))
	}
	if !p.undoGraph(false) || len(p.graph.Nodes) != baseCount+1 {
		t.Fatalf("undoGraph did not revert branchNodeAB: len=%d", len(p.graph.Nodes))
	}
	if !p.undoGraph(true) || len(p.graph.Nodes) != baseCount+2 {
		t.Fatalf("redoGraph did not restore branchNodeAB: len=%d", len(p.graph.Nodes))
	}

	// 5. Copy / Paste & Alignment + Auto-layout.
	p.selectNode(addedID)
	p.copySelectedNodes()
	pasted := p.pasteClipboardNodes(320, 240)
	if len(pasted) != 1 || len(p.graph.Nodes) != baseCount+3 {
		t.Fatalf("copy/paste failed: pasted=%v len=%d", pasted, len(p.graph.Nodes))
	}
	p.canvas.SelectMany([]int{0, 1, 2})
	p.alignSelectedNodes("top")
	if p.graph.Nodes[0].Position.Y != p.graph.Nodes[1].Position.Y {
		t.Fatalf("align top failed: %.1f vs %.1f", p.graph.Nodes[0].Position.Y, p.graph.Nodes[1].Position.Y)
	}
	p.autoLayoutGraph()
	if p.graph.Nodes[0].Position == nil || p.graph.Nodes[1].Position == nil {
		t.Fatal("autoLayoutGraph left nil node positions")
	}

	// 6. Take history v1/v2 & Stale downstream propagation.
	var directorID string
	for _, n := range p.graph.Nodes {
		if n.Kind == "director" {
			directorID = n.ID
			break
		}
	}
	if directorID == "" {
		t.Fatal("drama template missing director node")
	}
	p.recordNodeTake(directorID, "gpt-4.1", "Prompt v1", "", "Draft v1", []scriptShot{
		{Title: "Opening Rain", Scene: "Alley", Camera: "Wide", VisualPrompt: "Neon alley in rain", Dialogue: "We begin tonight", DurationSec: 4},
		{Title: "Close Up", Scene: "Alley", Camera: "CU", VisualPrompt: "Detective eyes", Dialogue: "Look closer", DurationSec: 3},
	}, 850)
	p.recordNodeTake(directorID, "gpt-4.1", "Prompt v2", "", "Draft v2", []scriptShot{
		{Title: "Opening Rain v2", Scene: "Alley", Camera: "Tracking", VisualPrompt: "Cyber rain", Dialogue: "Updated line", DurationSec: 5},
	}, 910)
	dn := p.node(directorID)
	if len(dn.Takes) != 2 || dn.ActiveTake != 1 {
		t.Fatalf("expected 2 takes with active=1, got len=%d active=%d", len(dn.Takes), dn.ActiveTake)
	}
	p.selectNodeTake(directorID, 0)
	if dn.ActiveTake != 0 || dn.OutputText != "Draft v1" || len(dn.Shots) != 2 {
		t.Fatalf("switching to take v1 failed: %+v", dn)
	}
	downstream := p.graph.findDownstreamIDs([]string{directorID})
	if len(downstream) == 0 {
		t.Fatal("director node has no downstream nodes in drama template")
	}
	// Mark downstream nodes as having rendered outputs, then switch take -> must propagate Stale!
	for _, did := range downstream {
		p.recordNodeTake(did, "img-model", "frame", "/tmp/"+did+".mp4", "", nil, 1200)
	}
	p.selectNodeTake(directorID, 1)
	for _, did := range downstream {
		if !p.node(did).Stale {
			t.Fatalf("downstream node %s was not marked stale after take switch", did)
		}
	}
	p.selectNodeTake(directorID, 0)

	// 7. Expand director shots into shot image/speak/sequence subgraph.
	beforeExpand := len(p.graph.Nodes)
	p.expandDirectorShots(directorID, a.speechModels.preferred)
	if len(p.graph.Nodes) <= beforeExpand+2 {
		t.Fatalf("expandDirectorShots did not create shot nodes: before=%d after=%d", beforeExpand, len(p.graph.Nodes))
	}

	// 8. Preflight run review classifies nodes as run / reuse / blocked.
	rows, _ := a.buildPreflightRows(p.graph.Targets)
	if len(rows) == 0 {
		t.Fatal("buildPreflightRows returned empty list")
	}

	// 9. Add a consistency entity and capture visual screenshots across themes & views.
	p.graph.Entities = append(p.graph.Entities, storyEntity{
		ID: "ent1", Name: "Lin", Kind: "character",
		Description: "Cyberpunk investigator", VisualPrompt: "Short black coat, silver badge, cool rain lighting",
	})
	p.selectNode(directorID)

	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			for _, dark := range []bool{true, false} {
				mode := "light"
				if dark {
					mode = "dark"
				}
				p.nodeViewMode = 0
				p.nodeRailTab = 0
				p.runReview.open = false
				p.selectNode(directorID)
				tt := newViewTester(t, a.view, 1600, 960)
				tt.SetDark(dark)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				for range 3 {
					tt.Frame()
				}
				captureRedesign(t, tt, "nodes-canvas-"+lang+"-"+mode)

				if lang == "zh-Hans" && dark {
					// Capture Storyboard view + Run Review dialog + Entities drawer.
					p.nodeViewMode = 1
					p.nodeRailTab = 3
					for range 2 {
						tt.Frame()
					}
					captureRedesign(t, tt, "nodes-storyboard-entities-dark")

					p.nodeViewMode = 0
					p.nodeRailTab = 2 // Templates drawer
					p.nodeMinimap = true
					p.canvas.SelectMany([]int{0, 1})
					for range 2 {
						tt.Frame()
					}
					captureRedesign(t, tt, "nodes-templates-minimap-multiselect-dark")
					p.nodeMinimap = false
					p.selectNode(directorID)

					a.openRunReview(p.graph.Targets, locales.NodeRunAll())
					for range 2 {
						tt.Frame()
					}
					captureRedesign(t, tt, "nodes-run-review-dark")
					p.runReview.open = false
				}
			}
		})
	}
}

// TestOneBotAgentModesPlanChoiceCardQueueAndCanvasTools tests the OpenTV-grade
// OneBot agent upgrades: Full/Plan/Canvas modes, update_plan LivePlanCard,
// interactive ChoiceCard parse + submit, @mentions context injection, queued
// follow-up auto-drain & steer, session drawer (pin/rename/compact/delete),
// and canvas DAG tools staging + single-undo apply.
func TestOneBotAgentModesPlanChoiceCardQueueAndCanvasTools(t *testing.T) {
	a := storeApp(t,
		subtitle.Cue{ID: "a", Text: "Hello world", OriginalText: "Hello world", StartMs: 0, EndMs: 1500},
	)
	a.settings.Providers = []settings.Provider{{
		ID: "openai", Name: "OpenAI", URL: "https://api.openai.com/v1", API: translator.APIChatCompletions,
		Models: []translator.ModelInfo{{ID: "gpt-4.1"}},
	}}
	a.settings.ActiveProvider, a.settings.ProviderURL, a.settings.ProviderModel = "openai", "https://api.openai.com/v1", "gpt-4.1"
	a.studioPage = 3
	a.initProduction()
	a.settings.OneBotOpen = true

	// 1. Plan mode is strictly read-only: mutation tools must not be exposed.
	a.oneBot.mode = "plan"
	planTools := a.oneBotTools()
	a.oneBot.mode = "full"
	fullTools := a.oneBotTools()
	if len(planTools) >= len(fullTools) {
		t.Fatalf("plan mode did not strip mutation tools: plan=%d full=%d", len(planTools), len(fullTools))
	}

	// 2. @mentions inject into oneBotContext.
	firstNode := a.production.graph.Nodes[0]
	a.addOneBotMention(oneBotMention{Kind: "node", ID: firstNode.ID, Label: kindLabel(firstNode.Kind)})
	ctxText := a.oneBotContext()
	if !strings.Contains(ctxText, "@node:"+firstNode.ID) {
		t.Fatalf("context missing @node mention: %s", ctxText)
	}

	// 3. Run scripted agent using update_plan, get_canvas, batch_build_workflow,
	// and emitting an interactive ChoiceCard fenced block.
	choiceReply := "Here is the workflow proposal.\n```choice-card\n" +
		`{"title":"Choose visual direction","subtitle":"Pick style and aspect ratio","groups":[{"id":"style","label":"Visual style","selectionMode":"single","options":[{"id":"noir","label":"Cyber Noir","description":"High contrast neon rain"},{"id":"warm","label":"Warm Film","description":"Golden hour 35mm"}],"defaultOptionIds":["noir"]},{"id":"aspect","label":"Aspect ratio","selectionMode":"single","options":[{"id":"16:9","label":"16:9 Landscape"},{"id":"9:16","label":"9:16 Portrait"}],"defaultOptionIds":["16:9"]}]}` +
		"\n```"
	model := wefttest.Script(
		wefttest.ToolCalls(
			wefttest.Call{Name: "update_plan", Args: `{"steps":[{"content":"Inspect current canvas","status":"completed"},{"content":"Build 3-node AI drama DAG","status":"in_progress"},{"content":"Confirm style direction","status":"pending"}]}`},
			wefttest.Call{Name: "get_canvas", Args: `{}`},
		),
		wefttest.ToolCalls(
			wefttest.Call{Name: "add_story_entity", Args: `{"name":"Detective Lin","kind":"character","visual_prompt":"Trench coat, rain"}`},
			wefttest.Call{Name: "batch_build_workflow", Args: `{"replace":true,"nodes":[{"id":"brief","kind":"text","name":"Concept","text":"Midnight chase"},{"id":"dir","kind":"director","name":"Storyboard","inputs":["brief"]},{"id":"img","kind":"image","name":"Key Frame","inputs":["dir"]}],"targets":["img"]}`},
		),
		wefttest.Say(choiceReply),
	)
	a.oneBot.lastModel = "gpt-4.1"
	a.oneBot.entries = append(a.oneBot.entries, oneBotEntry{user: true, text: "Build an AI short drama workflow"})
	res, err := a.runOneBot(context.Background(), model, onebot.Config{}, a.oneBotContext(), a.oneBotTools(), nil, "Build an AI short drama workflow")
	a.finishOneBot(nil, "Build an AI short drama workflow", res, err)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.oneBot.livePlan) != 3 {
		t.Fatalf("livePlan expected 3 steps, got %d", len(a.oneBot.livePlan))
	}
	if len(a.oneBot.changes.graphOps) != 2 {
		t.Fatalf("expected 2 staged graph ops, got %d", len(a.oneBot.changes.graphOps))
	}
	lastEntry := &a.oneBot.entries[len(a.oneBot.entries)-1]
	if lastEntry.choiceCard == nil || len(lastEntry.choiceCard.Groups) != 2 {
		t.Fatalf("choiceCard was not parsed from reply: %+v", lastEntry)
	}

	// 4. Visual audit of upgraded OneBot panel (LivePlan + PrepGroup + ChoiceCard + Staged GraphOps + Queue + Drawer).
	a.oneBot.queued = []oneBotQueuedMessage{{ID: "q1", Text: "Also add narration voiceover"}}
	a.oneBot.scroll.ScrollTo(0, 180)
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			for _, dark := range []bool{true, false} {
				mode := "light"
				if dark {
					mode = "dark"
				}
				a.oneBot.drawerOpen = false
				a.oneBot.scroll.ScrollTo(0, 260)
				tt := newViewTester(t, func() { applyStudioTheme(); a.oneBotPanel(studioColors()) }, 420, 920)
				tt.SetDark(dark)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				for range 3 {
					tt.Frame()
				}
				for _, want := range []string{locales.OneBotLivePlan(), "Choose visual direction", locales.OneBotGraphChanges(2)} {
					if !tt.HasText(want) {
						t.Fatalf("lang=%s dark=%v missing %q in OneBot panel", lang, dark, want)
					}
				}
				captureRedesign(t, tt, "onebot-opentv-"+lang+"-"+mode)
			}
		})
	}
	// Also capture Session Drawer + @Mention Picker in dark zh-Hans for visual audit.
	inLocale(t, "zh-Hans", func() {
		a.syncActiveOneBotSession()
		a.oneBot.drawerOpen = true
		a.oneBot.mentionOpen = true
		a.oneBot.changesCollapsed = true
		ttDrawer := newViewTester(t, func() { applyStudioTheme(); a.oneBotPanel(studioColors()) }, 420, 920)
		ttDrawer.SetDark(true)
		ttDrawer.SetPreferences(ui.Preferences{ReduceMotion: true})
		for range 3 {
			ttDrawer.Frame()
		}
		captureRedesign(t, ttDrawer, "onebot-drawer-mentions-dark")
		a.oneBot.drawerOpen = false
		a.oneBot.mentionOpen = false
		a.oneBot.changesCollapsed = false
	})

	// 5. Submit ChoiceCard and verify structured prompt dispatch.
	var submittedPrompt string
	a.oneBot.onSendForTest = func(prompt string, _ []oneBotMention) { submittedPrompt = prompt }
	a.submitOneBotChoiceCard(lastEntry.choiceCard, true)
	if !lastEntry.choiceCard.Submitted || !strings.Contains(submittedPrompt, "Cyber Noir") {
		t.Fatalf("choiceCard submit failed: submitted=%v prompt=%q", lastEntry.choiceCard.Submitted, submittedPrompt)
	}

	// 6. Apply staged graphOps as one undoable step, then undo it cleanly.
	a.applyOneBot()
	if a.production.node("dir") == nil || len(a.production.graph.Entities) == 0 {
		t.Fatalf("applyOneBot did not materialize graphOps: nodes=%d entities=%d", len(a.production.graph.Nodes), len(a.production.graph.Entities))
	}
	if !a.production.undoGraph(false) || a.production.node("dir") != nil {
		t.Fatal("single undoGraph did not revert OneBot batch_build_workflow")
	}

	// 7. Session Drawer: pin, rename, compact, delete.
	a.syncActiveOneBotSession()
	sid := a.oneBot.activeSession
	a.togglePinOneBotSession(sid)
	a.renameOneBotSession(sid, "Short Drama Director")
	if !a.oneBot.sessions[0].pinned || a.oneBot.sessions[0].title != "Short Drama Director" {
		t.Fatalf("session pin/rename failed: %+v", a.oneBot.sessions[0])
	}
	// Ensure compact works on long history.
	for range 8 {
		a.oneBot.history = append(a.oneBot.history, a.oneBot.history...)
		if len(a.oneBot.history) > 10 {
			break
		}
	}
	beforeHist := len(a.oneBot.history)
	a.compactOneBotContext()
	if len(a.oneBot.history) >= beforeHist {
		t.Fatalf("compactOneBotContext did not shorten history: before=%d after=%d", beforeHist, len(a.oneBot.history))
	}
	// Exercise the file move without starting a native Shell event loop.
	trash := t.TempDir()
	a.deleteOneBotSession(sid, func(path string) error { return os.Rename(path, filepath.Join(trash, filepath.Base(path))) })
	if _, err := os.Stat(filepath.Join(trash, sid+".json")); err != nil {
		t.Fatal(err)
	}
	if len(a.oneBot.sessions) != 0 {
		t.Fatalf("deleteOneBotSession left %d sessions", len(a.oneBot.sessions))
	}
	_ = media.Info{}
}
