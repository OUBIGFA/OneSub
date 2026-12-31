package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/onebot"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/google/uuid"
	"github.com/weftbase/weft"
)

// OneBot is the docked assistant panel. Each request runs a weft agent loop
// on the model chosen in its settings, with the tools of the current
// workspace. Read tools see the live workbench; change tools stage edits
// that the panel lists until the user applies or discards them, or until
// the run ends when the user chose to apply changes at once.
type oneBotState struct {
	historyLoaded        bool
	historyError         string
	question             *oneBotPendingQuestion
	resumable, autoApply bool
	runMode              string
	contextTokens        int
	confirmDelete        string
	queueEdit, queueText string
	roleDelete           string
	planCollapsed        bool
	input                string
	entries              []oneBotEntry
	// history is the full model transcript for the active conversation.
	history           []weft.Message
	sessions          []oneBotSession
	activeSession     string
	running           bool
	cancel            context.CancelFunc
	steerID           string
	err               string
	usage             string
	lastModel         string
	mode              string // "", "full", "plan", "canvas"
	followUpMode      string // "", "queue", "steer"
	livePlan          []oneBotPlanStep
	mentions          []oneBotMention
	mentionOpen       bool
	mentionTab        int
	queued            []oneBotQueuedMessage
	queueOpen         bool
	drawerOpen        bool
	drawerQuery       string
	renamingSession   string
	renameDraft       string
	turnStartedAt     time.Time
	changes           oneBotChanges
	changesCollapsed  bool
	width             float32
	inputHeight       float32
	inputHeightLoaded bool
	focus             bool
	scroll            lazyScroll
	onSendForTest     func(prompt string, mentions []oneBotMention)
}

type oneBotEntry struct {
	user, tool    bool
	text, detail  string
	reasoning     string
	reasoningOpen bool
	toolName      string
	args, result  string
	summary       string
	expanded      bool
	done, failed  bool
	readOnly      bool
	nodeID        string
	startedAt     time.Time
	durationMs    int64
	choiceCard    *oneBotChoiceCard
	model, usage  string
	steps         int
	inputTokens   int
	outputTokens  int
	historyLen    int
	mentions      []oneBotMention
}

type oneBotSession struct {
	id                          string
	title                       string
	customTitle                 bool
	pinned                      bool
	updatedAt                   time.Time
	draft, searchText           string
	mentions                    []oneBotMention
	queued                      []oneBotQueuedMessage
	resumable                   bool
	mode, followUpMode, runMode string
	entries                     []oneBotEntry
	history                     []weft.Message
	livePlan                    []oneBotPlanStep
	usage                       string
}

// oneBotChanges are the staged changes of the conversation. Text edits are
// read at one project revision; timeline cuts and markers at one timeline;
// graphOps mutate the visual workflow canvas as one undoable batch.
type oneBotChanges struct {
	revision int64
	text     map[string]map[string]oneBotTextEdit // track, cue ID
	sequence string
	ranges   [][2]time.Duration
	markers  []sequenceMarker
	graphOps []oneBotGraphOp
	commands []string
}

type oneBotTextEdit struct {
	line          int
	before, after string
	start, end    int64
}

func (c *oneBotChanges) textCount() int {
	n := 0
	for _, edits := range c.text {
		n += len(edits)
	}
	return n
}

func (c *oneBotChanges) count() int {
	return c.textCount() + len(c.ranges) + len(c.markers) + len(c.graphOps)
}

// oneBotTracks are the text layers a tool may name.
var oneBotTracks = []string{"original", "translation"}

// The workspace names in the context of a request.
var oneBotWorkspaces = []string{"translate (subtitle workbench)", "cut (timeline editor)", "voice (dubbing)", "nodes (workflow graph)", "deliver (export)", "sound (Soundbox audio studio)"}

func (a *NativeApp) toggleOneBot() {
	if a.playerFullscreen {
		return
	}
	a.settings.OneBotOpen = !a.settings.OneBotOpen
	a.oneBot.focus = a.settings.OneBotOpen
	a.saveSettings()
}

// oneBotPost runs fn on the UI thread. Without a window (tests) the caller
// owns the state and fn runs at once.
func (a *NativeApp) oneBotPost(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	a.update(fn)
}

// oneBotOnUI runs fn on the UI thread and waits for it.
func (a *NativeApp) oneBotOnUI(ctx context.Context, fn func()) error {
	if a.win == nil {
		fn()
		return nil
	}
	done := make(chan struct{})
	a.update(func() { defer close(done); fn() })
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// oneBotTrackDoc is the document of a text layer, empty when the layer has
// no content yet.
func (a *NativeApp) oneBotTrackDoc(track string) subtitle.Document {
	if a.snapshot == nil {
		return subtitle.Document{}
	}
	if track == "original" {
		return a.snapshot.TrackDocument(0)
	}
	doc := a.snapshot.TrackDocument(1)
	if !a.proofreading && !a.hasRebuiltSubtitles() {
		doc.Cues = nil
	}
	return doc
}

func durationSeconds(d time.Duration) string { return seconds(d.Milliseconds()) }

// lineList writes numbers as ranges: "1-3, 7".
func lineList(lines []int) string {
	var parts []string
	for i := 0; i < len(lines); {
		j := i
		for j+1 < len(lines) && lines[j+1] == lines[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, fmt.Sprintf("%d-%d", lines[i], lines[j]))
		} else {
			parts = append(parts, strconv.Itoa(lines[i]))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// oneBotContext describes the workspace and its state for one request, so
// the model needs no tool call to learn where it is.
func (a *NativeApp) oneBotContext() string {
	var b strings.Builder
	page := min(max(a.studioPage, 0), len(oneBotWorkspaces)-1)
	fmt.Fprintf(&b, "Current workspace: %s.\n", oneBotWorkspaces[page])
	mode := a.oneBot.mode
	if mode == "" {
		mode = "full"
	}
	fmt.Fprintf(&b, "Execution mode: %s.\n", mode)
	if a.snapshot != nil {
		if name := a.snapshot.Manifest.MediaPath; name != "" {
			fmt.Fprintf(&b, "Media file: %s.\n", baseName(name))
		}
		for _, track := range oneBotTracks {
			if n := len(a.oneBotTrackDoc(track).Cues); n > 0 {
				fmt.Fprintf(&b, "Subtitle text layer %q: %d lines.\n", track, n)
			}
		}
		visible := "original"
		if a.subtitleTab == 1 {
			visible = "translation"
		}
		fmt.Fprintf(&b, "The subtitle list shows the %q layer.", visible)
		if doc := a.activeDocument(); a.selected >= 0 && a.selected < len(doc.Cues) {
			fmt.Fprintf(&b, " The current line is %d.", a.selected+1)
		}
		var checked []int
		for i, cue := range a.activeDocument().Cues {
			if a.subtitleChecked[a.subtitleTab][cue.ID] {
				checked = append(checked, i+1)
			}
		}
		if len(checked) > 0 {
			fmt.Fprintf(&b, " The user checked lines %s; a request about \"these\" or \"selected\" lines means them.", lineList(checked))
		}
		b.WriteString("\n")
	} else {
		b.WriteString("No subtitles are open.\n")
	}
	if a.timelineWorkspace() {
		p := &a.production
		if p.node(p.sequence) != nil {
			fmt.Fprintf(&b, "Timeline: %s seconds long, %d clips, playhead at %s seconds, %d caption lines.\n", durationSeconds(p.end()), len(p.clips), durationSeconds(p.playhead), len(a.timelineCaptions()))
		} else {
			b.WriteString("The timeline is empty.\n")
		}
	}
	if a.studioPage == 3 || len(a.production.graph.Nodes) > 0 {
		p := &a.production
		stale := 0
		for _, n := range p.graph.Nodes {
			if n.Stale {
				stale++
			}
		}
		fmt.Fprintf(&b, "Node workflow canvas: %d nodes, %d targets, %d stale, %d consistency entities.", len(p.graph.Nodes), len(p.graph.Targets), stale, len(p.graph.Entities))
		if sel := p.selectedNodeIDs(); len(sel) > 0 {
			fmt.Fprintf(&b, " Selected nodes: %s.", strings.Join(sel, ", "))
		}
		b.WriteString("\n")
	}
	if mentionsCtx := a.oneBotMentionsContext(); mentionsCtx != "" {
		b.WriteString(mentionsCtx)
		b.WriteString("\n")
	}
	if n := a.oneBot.changes.count(); n > 0 {
		fmt.Fprintf(&b, "%d changes are staged and not applied yet.\n", n)
	}
	b.WriteString("Times are in seconds. Line numbers start at 1.")
	return b.String()
}

func (a *NativeApp) oneBotEffectiveProvider() string {
	if a.settings.OneBotProvider != "" {
		return a.settings.OneBotProvider
	}
	return a.settings.ActiveProvider
}

func (a *NativeApp) oneBotEffectiveModel() string {
	if a.settings.OneBotProvider != "" {
		return a.settings.OneBotModel
	}
	return a.settings.ProviderModel
}

func (a *NativeApp) oneBotProviderLabel() string {
	if a.settings.OneBotProvider == "" {
		return locales.OneBotFollowTranslation()
	}
	for _, opt := range a.providerOptions() {
		if opt.ID == a.settings.OneBotProvider {
			return opt.Label
		}
	}
	return a.settings.OneBotProvider
}

func (a *NativeApp) setOneBotProvider(providerID string) {
	if a.oneBot.running {
		a.stopOneBot()
	}
	a.settings.OneBotProvider = providerID
	if providerID == "" {
		a.settings.OneBotModel = ""
	} else {
		kept := a.keptModelOptions(providerID, "")
		valid := slices.ContainsFunc(kept, func(o option) bool { return o.ID == a.settings.OneBotModel })
		if !valid {
			switch {
			case providerID == a.settings.ActiveProvider && strings.TrimSpace(a.settings.ProviderModel) != "":
				a.settings.OneBotModel = a.settings.ProviderModel
			case len(kept) > 0:
				a.settings.OneBotModel = kept[0].ID
			default:
				a.settings.OneBotModel = ""
			}
		}
	}
	if a.oneBot.err == locales.OneBotModelUnset() {
		a.oneBot.err = ""
	}
	a.oneBot.err = ""
	a.saveSettings()
}

func (a *NativeApp) setOneBotModel(modelID string) {
	if a.oneBot.running {
		a.stopOneBot()
	}
	if a.settings.OneBotProvider == "" {
		a.settings.OneBotProvider = a.settings.ActiveProvider
	}
	a.settings.OneBotModel = modelID
	a.oneBot.err = ""
	a.saveSettings()
}

func (a *NativeApp) setOneBotThinking(level string) {
	a.settings.OneBotThinking = level
	a.saveSettings()
}

func (a *NativeApp) toggleOneBotAutoApply() {
	a.settings.OneBotAutoApply = !a.settings.OneBotAutoApply
	a.saveSettings()
}

func baseName(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		return path[i+1:]
	}
	return path
}

// FreeFolio's built-in commands are local actions. Only an exact match
// is consumed, so paths and free-form prompts still work normally.
func (a *NativeApp) runOneBotSlash(text string) bool {
	b := &a.oneBot
	switch text {
	case "/plan", "/board", "/full":
		b.mode = map[string]string{"/plan": "plan", "/board": "canvas", "/full": "full"}[text]
		b.input = ""
	case "/compact", "/clear", "/new", "/export":
		if b.running {
			return true
		}
		b.input = ""
		switch text {
		case "/compact":
			a.compactOneBotContext()
		case "/clear":
			a.clearOneBotContext()
		case "/new":
			a.newOneBotConversation()
		case "/export":
			a.exportOneBotMarkdown()
		}
	default:
		return false
	}
	b.focus = true
	return true
}

func (a *NativeApp) sendOneBot() {
	b := &a.oneBot
	prompt := strings.TrimSpace(b.input)
	if strings.HasPrefix(prompt, "/") && a.runOneBotSlash(prompt) {
		return
	}
	if prompt == "" && len(b.mentions) > 0 {
		prompt = locales.OneBotExplainReferences()
	}
	if prompt == "" {
		return
	}
	mentions := slices.Clone(b.mentions)
	if b.running {
		a.enqueueOneBotMessage(prompt, mentions, b.followUpMode == "steer")
		b.input, b.mentions, b.mentionOpen = "", nil, false
		return
	}
	if a.sendOneBotPrompt(prompt, mentions) {
		b.input, b.mentions, b.mentionOpen = "", nil, false
	}
}

func (a *NativeApp) enqueueOneBotMessage(text string, mentions []oneBotMention, steer bool) {
	b := &a.oneBot
	msg := oneBotQueuedMessage{ID: uuid.NewString()[:8], Text: strings.TrimSpace(text), Mentions: slices.Clone(mentions), Created: time.Now(), Mode: b.mode, AutoApply: a.settings.OneBotAutoApply}
	if msg.Text == "" {
		return
	}
	if steer {
		b.queued = append([]oneBotQueuedMessage{msg}, b.queued...)
		b.steerID = msg.ID
		a.stopOneBot()
		return
	}
	b.queued = append(b.queued, msg)
}

func (a *NativeApp) removeQueuedOneBot(id string) {
	a.oneBot.queued = slices.DeleteFunc(a.oneBot.queued, func(m oneBotQueuedMessage) bool { return m.ID == id })
}

func (a *NativeApp) sendQueuedOneBotNow(id string) {
	b := &a.oneBot
	idx := slices.IndexFunc(b.queued, func(m oneBotQueuedMessage) bool { return m.ID == id })
	if idx < 0 {
		return
	}
	msg := b.queued[idx]
	b.queued = slices.Delete(b.queued, idx, idx+1)
	if b.running {
		b.queued = append([]oneBotQueuedMessage{msg}, b.queued...)
		b.steerID = msg.ID
		a.stopOneBot()
		return
	}
	if !a.sendOneBotMessage(msg, false) {
		b.queued = slices.Insert(b.queued, idx, msg)
	}
}

func (a *NativeApp) submitOneBotChoiceCard(card *oneBotChoiceCard, useDefaults bool) {
	if card == nil || card.Submitted {
		return
	}
	if p := a.oneBot.question; p != nil && p.card == card {
		card.Submitted = true
		p.respond(card.summaryText(useDefaults))
		return
	}
	card.Submitted = true
	card.UsedDefaults = useDefaults
	summary := card.summaryText(useDefaults)
	if a.oneBot.running {
		a.enqueueOneBotMessage(summary, nil, false)
		return
	}
	if !a.sendOneBotPrompt(summary, nil) {
		card.Submitted = false
		return
	}
	a.oneBot.scroll.ScrollTo(0, 1e9)
}

func (a *NativeApp) sendOneBotPrompt(prompt string, mentions []oneBotMention) bool {
	return a.sendOneBotMessage(oneBotQueuedMessage{Text: prompt, Mentions: mentions, Mode: a.oneBot.mode, AutoApply: a.settings.OneBotAutoApply}, false)
}

func (a *NativeApp) continueOneBot() {
	b := &a.oneBot
	if !b.resumable || b.running {
		return
	}
	for i := len(b.entries) - 1; i >= 0; i-- {
		e := b.entries[i]
		if !e.user {
			continue
		}
		if len(b.history) == 0 || len(b.history) <= e.historyLen {
			a.regenerateOneBot()
			return
		}
		a.sendOneBotMessage(oneBotQueuedMessage{Text: "Continue the interrupted answer from where it ended. Do not repeat text or already completed actions.", Mentions: e.mentions, Mode: b.runMode}, true)
		return
	}
}

// Queue permissions can narrow after enqueue, never broaden.
func (msg oneBotQueuedMessage) permissions(current string, auto bool) (string, bool) {
	mode := msg.Mode
	if current == "plan" || current == "canvas" && mode != "plan" {
		mode = current
	}
	return mode, msg.AutoApply && auto && mode != "plan"
}

func (a *NativeApp) sendOneBotMessage(msg oneBotQueuedMessage, continuing bool) bool {
	prompt, mentions := msg.Text, msg.Mentions
	b := &a.oneBot
	prompt = strings.TrimSpace(prompt)
	if b.running || prompt == "" {
		return false
	}
	if b.onSendForTest != nil {
		b.onSendForTest(prompt, mentions)
		return true
	}
	a.commitProviderModelInput()
	if !a.commitEdit(true) {
		return false
	}
	phase, scope, err := a.settings.OneBotPhase()
	if err != nil {
		b.err = err.Error()
		return false
	}
	mode, auto := msg.permissions(b.mode, a.settings.OneBotAutoApply)
	b.runMode = mode
	b.autoApply = auto && b.changes.count() == 0
	draftMode, draftMentions := b.mode, b.mentions
	b.mode, b.mentions = mode, mentions
	prefs := a.settings
	cfg := onebot.Config{API: phase.API, Endpoint: phase.Endpoint, Model: phase.Model, MaxOutputTokens: phase.MaxOutputTokens,
		Thinking: a.effectiveOneBotThinking(), Mode: b.mode, Instructions: prefs.OneBotInstructions}
	info := a.oneBotModelInfo()
	cfg.ContextWindow, cfg.MaxInputTokens = info.ContextWindow, info.MaxInputTokens
	if role := a.oneBotRole(); role != nil {
		cfg.Assistant = role.Prompt
	}
	situation := a.oneBotContext()
	tools := a.oneBotTools()
	b.mode, b.mentions = draftMode, draftMentions
	history := slices.Clone(b.history)
	ctx, cancel := context.WithCancel(context.Background())
	historyBefore := len(b.history)
	b.resumable = false
	b.drawerOpen = false
	b.err, b.usage, b.lastModel, b.running, b.cancel, b.steerID = "", "", phase.Model, true, cancel, ""
	b.turnStartedAt = time.Now()
	if !continuing {
		b.entries = append(b.entries, oneBotEntry{user: true, text: prompt, historyLen: historyBefore, mentions: slices.Clone(mentions)})
	}
	if !prefs.OneBotNoFollow {
		b.scroll.ScrollTo(0, 1e9)
	}
	go func() {
		key, err := security.ReadKey(scope)
		var result onebot.Result
		if err == nil {
			cfg.Key = key
			cfg.Client, err = prefs.NetworkProxy.HTTPClient(0)
		}
		var model weft.Model
		if err == nil {
			model, err = onebot.Model(cfg)
		}
		if err == nil {
			result, err = a.runOneBot(ctx, model, cfg, situation, tools, history, prompt)
		}
		cancel()
		a.oneBotPost(func() { a.finishOneBot(history, prompt, result, err) })
	}()
	return true
}

// runOneBot runs one request and shows its events in the panel.
func (a *NativeApp) runOneBot(ctx context.Context, model weft.Model, cfg onebot.Config, situation string, tools []weft.Option, history []weft.Message, prompt string) (onebot.Result, error) {
	return onebot.Run(ctx, model, cfg, situation, tools, history, prompt, func(ev onebot.Event) {
		a.oneBotPost(func() { a.showOneBotEvent(ev) })
	})
}

func (a *NativeApp) showOneBotEvent(ev onebot.Event) {
	b := &a.oneBot
	last := len(b.entries) - 1
	if !a.settings.OneBotNoFollow {
		b.scroll.ScrollTo(0, 1e9)
	}
	switch {
	case ev.Reasoning != "":
		if last >= 0 && !b.entries[last].user && !b.entries[last].tool {
			b.entries[last].reasoning += ev.Reasoning
		} else {
			b.entries = append(b.entries, oneBotEntry{reasoning: ev.Reasoning, model: b.lastModel})
		}
	case ev.Tool == "":
		if last >= 0 && !b.entries[last].user && !b.entries[last].tool {
			b.entries[last].text += ev.Text
		} else {
			b.entries = append(b.entries, oneBotEntry{text: ev.Text, model: b.lastModel})
		}
	case !ev.Done:
		// Words before a tool call are the model thinking aloud; the
		// final answer follows the tools.
		if last >= 0 && !b.entries[last].user && !b.entries[last].tool && b.entries[last].reasoning == "" {
			b.entries = b.entries[:last]
		} else if last >= 0 && !b.entries[last].user && !b.entries[last].tool {
			b.entries[last].text = ""
		}
		args := strings.TrimSpace(ev.Args)
		b.entries = append(b.entries, oneBotEntry{
			tool:      true,
			text:      oneBotToolLabel(ev.Tool),
			detail:    ev.Tool,
			toolName:  ev.Tool,
			args:      args,
			summary:   a.oneBotToolArgsSummary(ev.Tool, args),
			readOnly:  isOneBotReadOnlyTool(ev.Tool),
			nodeID:    oneBotToolNodeID(ev.Tool, args),
			startedAt: time.Now(),
		})
	default:
		for i := len(b.entries) - 1; i >= 0; i-- {
			if e := &b.entries[i]; e.tool && e.detail == ev.Tool && !e.done {
				e.done, e.failed = true, ev.Failed
				if !e.startedAt.IsZero() {
					e.durationMs = max(int64(1), time.Since(e.startedAt).Milliseconds())
				}
				e.result = strings.TrimSpace(ev.Result)
				e.summary = a.oneBotToolResultSummary(ev.Tool, e.args, e.result, ev.Failed)
				if ev.Failed {
					e.detail = ev.Result
				}
				break
			}
		}
	}
}

func isOneBotReadOnlyTool(name string) bool {
	switch name {
	case "question", "read_subtitles", "search_subtitles", "check_subtitles", "list_commands",
		"read_timeline", "read_timeline_captions", "get_canvas", "update_plan",
		"analyze_media", "measure_loudness", "peek_frame":
		return true
	}
	return false
}

func oneBotToolNodeID(tool, rawArgs string) string {
	if rawArgs == "" {
		return ""
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(rawArgs), &data); err != nil {
		return ""
	}
	for _, key := range []string{"node_id", "target_id", "id"} {
		if v, ok := data[key].(string); ok && v != "" && tool != "suggest_command" {
			return v
		}
	}
	return ""
}

func (a *NativeApp) finishOneBot(history []weft.Message, prompt string, result onebot.Result, err error) {
	b := &a.oneBot
	steerID := b.steerID
	wasSteered := steerID != ""
	b.running, b.cancel, b.steerID = false, nil, ""
	b.question = nil
	b.resumable = (err != nil || result.Incomplete) && !wasSteered
	if len(result.Messages) > len(history) {
		b.history = result.Messages
	} else if err == nil || result.Reply != "" {
		b.history = append(slices.Clone(history), weft.User(prompt))
	}
	if err != nil && result.Reply != "" && (len(b.history) == 0 || b.history[len(b.history)-1].Role != weft.RoleAssistant || b.history[len(b.history)-1].Text() != result.Reply) {
		b.history = append(b.history, weft.Assistant(result.Reply))
	}
	if result.Compacted {
		a.status = locales.OneBotCompacted()
	}
	b.contextTokens = onebot.EstimateTokens(b.history)
	for i := len(b.entries) - 1; i >= 0 && !b.entries[i].user; i-- {
		if e := &b.entries[i]; e.tool && !e.done {
			e.failed, e.done = true, true
		}
	}
	if total := result.Usage.InputTokens + result.Usage.OutputTokens; total > 0 {
		b.usage = locales.OneBotUsage(result.Steps, int(result.Usage.InputTokens), int(result.Usage.OutputTokens))
	}
	if len(b.entries) > 0 {
		if last := &b.entries[len(b.entries)-1]; !last.user && !last.tool {
			if clean, card := parseOneBotChoiceCard(last.text); card != nil {
				last.text = clean
				last.choiceCard = card
			}
			if !b.turnStartedAt.IsZero() {
				last.durationMs = time.Since(b.turnStartedAt).Milliseconds()
			}
			if last.model == "" {
				last.model = b.lastModel
			}
			if b.usage != "" {
				last.usage = b.usage
				last.steps = result.Steps
				last.inputTokens = int(result.Usage.InputTokens)
				last.outputTokens = int(result.Usage.OutputTokens)
			}
		}
	}
	switch {
	case errors.Is(err, context.Canceled) && wasSteered:
		b.err = ""
	case errors.Is(err, context.Canceled):
		b.err = locales.OneBotStopped()
	case err != nil:
		b.err = err.Error()
	case result.Incomplete:
		b.err = locales.OneBotLengthLimit()
	case b.autoApply && a.settings.OneBotAutoApply && b.changes.count() > 0:
		a.applyOneBot()
	}
	if (b.resumable || b.changes.count() > 0) && a.oneBotHorizontal() {
		b.scroll.ScrollTo(0, 1e9)
	}
	if !b.resumable {
		for _, msg := range b.queued {
			if msg.Restored && msg.ID != steerID {
				continue
			}
			if msg.ID != b.queueEdit {
				a.sendQueuedOneBotNow(msg.ID)
			}
			break
		}
	}
	if len(b.entries) > 0 {
		a.syncActiveOneBotSession()
	}
}

func (a *NativeApp) stopOneBot() {
	if b := &a.oneBot; b.cancel != nil {
		b.cancel()
	}
}

func oneBotSessionTitle(entries []oneBotEntry) string {
	for _, e := range entries {
		if e.user && strings.TrimSpace(e.text) != "" {
			text := strings.Join(strings.Fields(e.text), " ")
			if utf8.RuneCountInString(text) > 28 {
				runes := []rune(text)
				return string(runes[:28]) + "…"
			}
			return text
		}
	}
	return locales.OneBotTitle()
}

func (a *NativeApp) syncActiveOneBotSession() {
	b := &a.oneBot
	if b.activeSession == "" && len(b.entries) == 0 && strings.TrimSpace(b.input) == "" && len(b.queued) == 0 && len(b.mentions) == 0 {
		return
	}
	if b.activeSession == "" {
		b.activeSession = uuid.NewString()
	}
	title := oneBotSessionTitle(b.entries)
	if len(b.entries) == 0 && b.input != "" {
		title = oneBotSessionTitle([]oneBotEntry{{user: true, text: b.input}})
	}
	var pinned, customTitle bool
	idx := slices.IndexFunc(b.sessions, func(s oneBotSession) bool { return s.id == b.activeSession })
	if idx >= 0 {
		pinned = b.sessions[idx].pinned
		customTitle = b.sessions[idx].customTitle
		if customTitle && b.sessions[idx].title != "" {
			title = b.sessions[idx].title
		}
		b.sessions = slices.Delete(b.sessions, idx, idx+1)
	}
	sess := oneBotSession{
		id:          b.activeSession,
		title:       title,
		customTitle: customTitle,
		pinned:      pinned,
		updatedAt:   time.Now(),
		entries:     slices.Clone(b.entries),
		history:     slices.Clone(b.history),
		livePlan:    slices.Clone(b.livePlan),
		usage:       b.usage,
		draft:       b.input, mentions: slices.Clone(b.mentions), queued: slices.Clone(b.queued),
		resumable: b.resumable || b.running, mode: b.mode, followUpMode: b.followUpMode, runMode: b.runMode,
	}
	sess.indexText()
	a.saveOneBotSession(sess)
	b.sessions = append([]oneBotSession{sess}, b.sessions...)
	a.sortOneBotSessions()
}

// newOneBotConversation starts over. Staged changes stay until the user
// applies or discards them.
func (a *NativeApp) newOneBotConversation() {
	if a.oneBot.running {
		return
	}
	b := &a.oneBot
	a.syncActiveOneBotSession()
	if b.historyError != "" {
		return
	}
	b.entries, b.history, b.livePlan, b.mentions = nil, nil, nil, nil
	b.input, b.queued, b.resumable, b.contextTokens, b.queueEdit = "", nil, false, 0, ""
	b.err, b.usage, b.activeSession = "", "", ""
	b.mentionOpen, b.drawerOpen, b.renamingSession = false, false, ""
}

func (a *NativeApp) switchOneBotSession(id string) {
	if a.oneBot.running {
		return
	}
	b := &a.oneBot
	if id == b.activeSession {
		b.drawerOpen = false
		return
	}
	a.syncActiveOneBotSession()
	if b.historyError != "" {
		return
	}
	idx := slices.IndexFunc(b.sessions, func(s oneBotSession) bool { return s.id == id })
	if idx < 0 {
		return
	}
	sess := b.sessions[idx]
	b.activeSession = sess.id
	b.entries = slices.Clone(sess.entries)
	b.history = slices.Clone(sess.history)
	b.livePlan = slices.Clone(sess.livePlan)
	b.usage = sess.usage
	b.input, b.mentions, b.queued = sess.draft, slices.Clone(sess.mentions), slices.Clone(sess.queued)
	// Reopened requests need an explicit send, even within the same app run.
	for i := range b.queued {
		b.queued[i].Restored = true
		b.queued[i].AutoApply = false
	}
	b.mode, b.followUpMode, b.resumable, b.runMode = sess.mode, sess.followUpMode, sess.resumable, sess.runMode
	b.contextTokens = onebot.EstimateTokens(b.history)
	b.mentionOpen, b.queueEdit = false, ""
	b.err = ""
	b.drawerOpen = false
	b.renamingSession = ""
	b.scroll.ScrollTo(0, 1e9)
}

func (a *NativeApp) clearOneBotHistory(recycle func(string) error) {
	if a.oneBot.running {
		return
	}
	for _, sess := range slices.Clone(a.oneBot.sessions) {
		a.deleteOneBotSession(sess.id, recycle)
	}
}

func (a *NativeApp) regenerateOneBot() {
	b := &a.oneBot
	if b.running || len(b.entries) == 0 {
		return
	}
	userIdx := -1
	for i := len(b.entries) - 1; i >= 0; i-- {
		if b.entries[i].user {
			userIdx = i
			break
		}
	}
	if userIdx < 0 {
		return
	}
	entry := b.entries[userIdx]
	history, entries := b.history, b.entries
	histLen := min(max(entry.historyLen, 0), len(b.history))
	if entry.historyLen < 0 {
		for i := len(b.history) - 1; i >= 0; i-- {
			if b.history[i].Role == weft.RoleUser && b.history[i].Text() == entry.text {
				histLen = i
				break
			}
		}
	}
	b.history = slices.Clone(history[:histLen])
	b.entries = slices.Clone(entries[:userIdx])
	if !a.sendOneBotMessage(oneBotQueuedMessage{Text: entry.text, Mentions: entry.mentions, Mode: b.runMode}, false) {
		b.entries, b.history = entries, history
	}
}

func (a *NativeApp) reuseOneBotPrompt(text string) {
	a.oneBot.input = text
	a.oneBot.focus = true
}

func (a *NativeApp) discardOneBot() {
	a.oneBot.changes = oneBotChanges{}
}

func (a *NativeApp) discardOneBotText(track, cueID string) {
	ch := &a.oneBot.changes
	if ch.text == nil || ch.text[track] == nil {
		return
	}
	delete(ch.text[track], cueID)
	if len(ch.text[track]) == 0 {
		delete(ch.text, track)
	}
}

func (a *NativeApp) discardOneBotRange(index int) {
	ch := &a.oneBot.changes
	if index >= 0 && index < len(ch.ranges) {
		ch.ranges = slices.Delete(ch.ranges, index, index+1)
	}
}

func (a *NativeApp) discardOneBotMarker(index int) {
	ch := &a.oneBot.changes
	if index >= 0 && index < len(ch.markers) {
		ch.markers = slices.Delete(ch.markers, index, index+1)
	}
}

func (a *NativeApp) discardOneBotGraphOp(index int) {
	ch := &a.oneBot.changes
	if index >= 0 && index < len(ch.graphOps) {
		ch.graphOps = slices.Delete(ch.graphOps, index, index+1)
	}
}

func (a *NativeApp) focusOneBotNode(id string) {
	if id == "" {
		return
	}
	a.initProduction()
	p := &a.production
	idx := slices.IndexFunc(p.graph.Nodes, func(n flowNode) bool { return n.ID == id })
	if idx < 0 {
		return
	}
	a.studioPage = 3
	p.nodeViewMode = 0
	p.selectNode(id)
	if pos := p.graph.Nodes[idx].Position; pos != nil {
		w, h := p.canvas.NodeSize(idx)
		p.canvas.CenterOn(pos.X+w/2, pos.Y+h/2)
	}
}

func (a *NativeApp) dismissOneBotCommand(id string) {
	ch := &a.oneBot.changes
	ch.commands = slices.DeleteFunc(slices.Clone(ch.commands), func(c string) bool { return c == id })
}

func (a *NativeApp) jumpToOneBotLine(track string, line int) {
	if a.snapshot == nil || line < 1 {
		return
	}
	if track == "translation" && (a.proofreading || a.hasRebuiltSubtitles()) {
		a.subtitleTab = 1
	} else if track == "original" {
		a.subtitleTab = 0
	}
	doc := a.activeDocument()
	if line > len(doc.Cues) {
		return
	}
	a.selectSubtitle(line-1, "seek-pause")
	a.locateCue = line - 1
}

func (a *NativeApp) oneBotToolArgsSummary(tool, rawArgs string) string {
	if rawArgs == "" {
		return ""
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(rawArgs), &data); err != nil {
		return ""
	}
	switch tool {
	case "read_subtitles":
		if checked, ok := data["checked_only"].(bool); ok && checked {
			return locales.OneBotMentionChecked()
		}
		from, _ := data["from"].(float64)
		count, _ := data["count"].(float64)
		if from > 0 && count > 0 {
			return fmt.Sprintf("#%d-%d", int(from), int(from+count-1))
		}
	case "search_subtitles":
		if q, ok := data["query"].(string); ok && q != "" {
			return q
		}
	case "replace_text":
		find, _ := data["find"].(string)
		rep, _ := data["replace"].(string)
		if find != "" {
			return find + " → " + rep
		}
	case "edit_subtitles":
		if edits, ok := data["edits"].([]any); ok && len(edits) > 0 {
			var lines []int
			for _, item := range edits {
				if m, ok := item.(map[string]any); ok {
					if n, ok := m["line"].(float64); ok && n > 0 {
						lines = append(lines, int(n))
					}
				}
			}
			if len(lines) > 0 && len(lines) <= 4 {
				return "#" + lineList(lines)
			}
			return fmt.Sprintf("%d", len(edits))
		}
	case "go_to_line":
		if line, ok := data["line"].(float64); ok && line > 0 {
			return fmt.Sprintf("#%d", int(line))
		}
	case "suggest_command":
		if id, ok := data["id"].(string); ok && id != "" {
			return a.oneBotCommandLabel(id)
		}
	case "seek_timeline":
		if s, ok := data["time"].(float64); ok {
			return fmt.Sprintf("%.1fs", s)
		}
	case "update_plan":
		if steps, ok := data["steps"].([]any); ok {
			return fmt.Sprintf("%d", len(steps))
		}
	case "add_node":
		kind, _ := data["kind"].(string)
		name, _ := data["name"].(string)
		if name != "" {
			return name
		}
		if kind != "" {
			return kindLabel(kind)
		}
	case "update_node", "delete_node", "focus_node":
		if id, ok := data["node_id"].(string); ok && id != "" {
			return id
		}
	case "connect_nodes", "disconnect_nodes":
		src, _ := data["source_id"].(string)
		dst, _ := data["target_id"].(string)
		if src != "" && dst != "" {
			return src + " → " + dst
		}
	case "batch_build_workflow":
		if nodes, ok := data["nodes"].([]any); ok {
			return fmt.Sprintf("%d", len(nodes))
		}
	case "add_story_entity":
		if name, ok := data["name"].(string); ok && name != "" {
			return name
		}
	case "apply_workflow_template":
		if id, ok := data["template_id"].(string); ok && id != "" {
			return id
		}
	}
	return ""
}

func (a *NativeApp) oneBotToolResultSummary(tool, rawArgs, result string, failed bool) string {
	if failed {
		line, _, _ := strings.Cut(strings.TrimSpace(result), "\n")
		if utf8.RuneCountInString(line) > 40 {
			return string([]rune(line)[:40]) + "…"
		}
		return line
	}
	if summary := a.oneBotToolArgsSummary(tool, rawArgs); summary != "" {
		return summary
	}
	firstLine, _, _ := strings.Cut(strings.TrimSpace(result), "\n")
	if strings.HasPrefix(firstLine, "lines ") {
		if rest, ok := strings.CutPrefix(firstLine, "lines "); ok {
			if span, _, ok := strings.Cut(rest, " of "); ok {
				return "#" + span
			}
		}
	}
	return ""
}

// applyOneBot applies the staged changes: graph mutations as one graph undo step,
// markers and cuts as timeline undo steps, and text edits as one undo step per
// text layer. Graph and timeline changes apply independently even while subtitle
// translation or video export runs.
func (a *NativeApp) applyOneBot() {
	b := &a.oneBot
	ch := b.changes
	if b.running || ch.count() == 0 {
		return
	}
	p := &a.production
	if (len(ch.ranges) > 0 || len(ch.markers) > 0) && p.sequence != ch.sequence {
		b.err = locales.OneBotTimelineChanged()
		return
	}
	applied := 0
	if len(ch.graphOps) > 0 {
		applied += a.applyOneBotGraphOps(ch.graphOps)
	}
	if len(ch.markers) > 0 {
		if n := p.node(p.sequence); n != nil {
			p.pushNodeEdit(locales.OneBotTitle())
			n.Markers = append(n.Markers, ch.markers...)
			slices.SortFunc(n.Markers, func(x, y sequenceMarker) int { return int(x.At - y.At) })
			p.invalidateSequence()
			applied += len(ch.markers)
		}
	}
	if len(ch.ranges) > 0 {
		p.noteEdit(locales.OneBotTitle())
		p.rippleRanges(ch.ranges)
		applied += len(ch.ranges)
	}
	b.changes = oneBotChanges{commands: ch.commands}
	if ch.textCount() == 0 {
		a.status = locales.OneBotApplied(applied)
		return
	}
	if a.workbenchBusy() {
		b.changes.text, b.changes.revision = ch.text, ch.revision
		if a.translationRunning {
			b.err = locales.OneBotWaitTranslation()
		} else {
			b.err = locales.HintBusy()
		}
		if applied > 0 {
			a.status = locales.OneBotApplied(applied)
		}
		return
	}
	if a.snapshot == nil || a.snapshot.Revision != ch.revision || !a.commitEdit(true) {
		b.err = locales.OneBotSubtitlesChanged()
		return
	}
	a.runTimed(timingSubtitle, false, locales.OneBotTitle(), a.oneBotTextWork(ch, applied+ch.textCount()))
}

// oneBotTextWork writes the staged text edits, one undo step for each text
// layer, each checked as the format's writer would save it.
func (a *NativeApp) oneBotTextWork(ch oneBotChanges, count int) func(context.Context) (func(), error) {
	var groups [][]project.Edit
	var docs []subtitle.Document
	for _, track := range oneBotTracks {
		edits := ch.text[track]
		if len(edits) == 0 {
			continue
		}
		var group []project.Edit
		for _, id := range slices.Sorted(maps.Keys(edits)) {
			e := edits[id]
			group = append(group, project.Edit{ID: id, Text: e.after, Track: track, StartMs: e.start, EndMs: e.end})
		}
		groups, docs = append(groups, group), append(docs, a.oneBotTrackDoc(track))
	}
	store, worker, revision := a.store, a.worker, ch.revision
	return func(ctx context.Context) (func(), error) {
		for i, group := range groups {
			if docs[i].Format != "srt" {
				projected := docs[i]
				projected.Cues = slices.Clone(docs[i].Cues)
				for j, cue := range projected.Cues {
					if e, ok := ch.text[group[0].Track][cue.ID]; ok {
						projected.Cues[j].Text = e.after
					}
				}
				if _, err := worker.Write(ctx, projected); err != nil {
					return nil, err
				}
			}
			next, err := store.Apply(uuid.NewString(), revision, group)
			if err != nil {
				return nil, err
			}
			revision = next
		}
		state, err := store.Snapshot()
		if err != nil {
			return nil, err
		}
		return func() {
			a.setSnapshot(state)
			a.loadDraft()
			a.status = locales.OneBotApplied(count)
			a.notifyProjectUndo(a.status)
		}, nil
	}
}

func (a *NativeApp) runOneBotCommand(id string) {
	b := &a.oneBot
	b.changes.commands = slices.DeleteFunc(slices.Clone(b.changes.commands), func(c string) bool { return c == id })
	for _, cmd := range a.oneBotCommands() {
		if cmd.ID == id {
			cmd.Run()
			return
		}
	}
}

func (a *NativeApp) oneBotCommands() []paletteCommand {
	var out []paletteCommand
	for _, cmd := range a.paletteCommands() {
		if !cmd.Disabled && cmd.Run != nil && cmd.ID != "onebot" {
			out = append(out, cmd)
		}
	}
	return out
}

func (a *NativeApp) oneBotCommandLabel(id string) string {
	for _, cmd := range a.paletteCommands() {
		if cmd.ID == id {
			return cmd.Label
		}
	}
	return id
}

// Tool inputs. The struct tags are the schema the model sees.
type (
	oneBotReadInput struct {
		Track       string `json:"track" jsonschema:"the text layer: original or translation"`
		From        int    `json:"from,omitempty" jsonschema:"the first line, from 1; default 1"`
		Count       int    `json:"count,omitempty" jsonschema:"how many lines, at most 200; default 100"`
		CheckedOnly bool   `json:"checked_only,omitempty" jsonschema:"when true, return only the lines the user checked in the subtitle list"`
	}
	oneBotSearchInput struct {
		Track string `json:"track" jsonschema:"the text layer: original or translation"`
		Query string `json:"query" jsonschema:"the words to find"`
		Regex bool   `json:"regex,omitempty" jsonschema:"read query as a regular expression"`
	}
	oneBotEdit struct {
		Line int    `json:"line" jsonschema:"the line number"`
		Text string `json:"text" jsonschema:"the full new text of the line"`
	}
	oneBotEditInput struct {
		Track string       `json:"track" jsonschema:"the text layer: original or translation"`
		Edits []oneBotEdit `json:"edits" jsonschema:"the changed lines"`
	}
	oneBotReplaceInput struct {
		Track     string `json:"track" jsonschema:"the text layer: original or translation"`
		Find      string `json:"find" jsonschema:"the literal text to find"`
		Replace   string `json:"replace" jsonschema:"the text to put in its place"`
		MatchCase bool   `json:"match_case,omitempty"`
	}
	oneBotLinesInput struct {
		Lines []int `json:"lines" jsonschema:"line numbers"`
	}
	oneBotLineInput struct {
		Line int `json:"line" jsonschema:"the line number"`
	}
	oneBotNoInput      struct{}
	oneBotCommandInput struct {
		ID string `json:"id" jsonschema:"the id of a command from list_commands"`
	}
	oneBotRange struct {
		Start float64 `json:"start" jsonschema:"seconds on the timeline"`
		End   float64 `json:"end" jsonschema:"seconds on the timeline"`
	}
	oneBotRangesInput struct {
		Ranges []oneBotRange `json:"ranges" jsonschema:"time ranges to remove"`
	}
	oneBotMarker struct {
		Time  float64 `json:"time" jsonschema:"seconds on the timeline"`
		Label string  `json:"label" jsonschema:"a short name"`
	}
	oneBotMarkersInput struct {
		Markers []oneBotMarker `json:"markers"`
	}
	oneBotSeekInput struct {
		Time float64 `json:"time" jsonschema:"seconds on the timeline"`
	}
)

func oneBotToolLabel(name string) string {
	switch name {
	case "question":
		return locales.OneBotClarify()
	case "read_subtitles", "read_timeline_captions":
		return locales.OneBotToolRead()
	case "search_subtitles":
		return locales.OneBotToolSearch()
	case "edit_subtitles", "replace_text":
		return locales.OneBotToolEdit()
	case "check_subtitles":
		return locales.OneBotToolCheck()
	case "select_lines", "go_to_line", "seek_timeline":
		return locales.OneBotToolNavigate()
	case "list_commands", "suggest_command":
		return locales.OneBotToolCommand()
	case "read_timeline":
		return locales.OneBotToolTimeline()
	case "cut_timeline", "cut_caption_lines", "cut_filler_words", "add_markers":
		return locales.OneBotToolCut()
	case "update_plan":
		return locales.OneBotToolPlan()
	case "get_canvas":
		return locales.OneBotToolReadCanvas()
	case "focus_node":
		return locales.OneBotToolNavigate()
	case "add_node", "update_node", "delete_node", "connect_nodes", "disconnect_nodes", "batch_build_workflow", "auto_layout_canvas", "add_story_entity", "apply_workflow_template":
		return locales.OneBotToolCanvas()
	}
	return name
}

var errOneBotTrack = &weft.ToolError{Code: "NO_SUCH_TRACK", Message: "track must be original or translation, and the layer must have lines"}

func oneBotTool[In, Out any](name, description string, fn func(context.Context, In) (Out, error)) *weft.ToolDef {
	return weft.Tool(name, description, fn, weft.NoApproval())
}

// oneBotTools are the tools of the current workspace. Handlers wait for the
// UI thread, read or stage there, and return compact text.
func (a *NativeApp) oneBotTools() []weft.Option {
	ui := func(ctx context.Context, fn func() (string, error)) (string, error) {
		var out string
		var err error
		if waitErr := a.oneBotOnUI(ctx, func() { out, err = fn() }); waitErr != nil {
			return "", waitErr
		}
		return out, err
	}
	doc := func(track string) (subtitle.Document, error) {
		if !slices.Contains(oneBotTracks, track) {
			return subtitle.Document{}, errOneBotTrack
		}
		d := a.oneBotTrackDoc(track)
		if len(d.Cues) == 0 {
			return d, errOneBotTrack
		}
		return d, nil
	}
	row := func(b *strings.Builder, i int, cue subtitle.Cue, track string) {
		text, _ := listTargetText(cue, track)
		fmt.Fprintf(b, "%d\t%s-%s\t%s", i+1, seconds(cue.StartMs), seconds(cue.EndMs), strings.ReplaceAll(text, "\n", `\n`))
		if track == "translation" {
			fmt.Fprintf(b, "\tsource: %s", strings.ReplaceAll(subtitle.SourceText(cue), "\n", `\n`))
		}
		if cue.TextLocked {
			b.WriteString("\t[locked]")
		}
		b.WriteString("\n")
	}
	noNonCanvasEdit := a.oneBot.mode == "plan" || a.oneBot.mode == "canvas"
	tools := []weft.Option{
		oneBotTool("question", "Pause to clarify a decision. Provide a title and one or more groups with labels and at least two labeled options. Use selectionMode single or multi.", a.askOneBotQuestion),
		oneBotTool("read_subtitles", "Read lines of a subtitle text layer: number, start-end seconds and text. Translation lines also show their source.",
			func(ctx context.Context, in oneBotReadInput) (string, error) {
				return ui(ctx, func() (string, error) {
					d, err := doc(in.Track)
					if err != nil {
						return "", err
					}
					if in.CheckedOnly {
						tab := 0
						if in.Track == "translation" {
							tab = 1
						}
						var b strings.Builder
						found := 0
						for i, cue := range d.Cues {
							if a.subtitleChecked[tab][cue.ID] {
								if found++; found <= 200 {
									row(&b, i, cue, in.Track)
								}
							}
						}
						return fmt.Sprintf("%d checked lines\n", found) + b.String(), nil
					}
					from, count := max(in.From, 1), in.Count
					if count <= 0 {
						count = 100
					}
					count = min(count, 200)
					var b strings.Builder
					last := min(len(d.Cues), from-1+count)
					fmt.Fprintf(&b, "lines %d-%d of %d\n", from, last, len(d.Cues))
					for i := from - 1; i < last; i++ {
						row(&b, i, d.Cues[i], in.Track)
					}
					return b.String(), nil
				})
			}),
		oneBotTool("search_subtitles", "Find lines of a subtitle text layer that contain the query. Returns at most 100 lines.",
			func(ctx context.Context, in oneBotSearchInput) (string, error) {
				return ui(ctx, func() (string, error) {
					d, err := doc(in.Track)
					if err != nil {
						return "", err
					}
					match := func(s string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(in.Query)) }
					if in.Regex {
						re, err := regexp.Compile(in.Query)
						if err != nil {
							return "", weft.ModelRetry("invalid regular expression: " + err.Error())
						}
						match = re.MatchString
					}
					var b strings.Builder
					found := 0
					for i, cue := range d.Cues {
						text, _ := listTargetText(cue, in.Track)
						if match(text) {
							if found++; found <= 100 {
								row(&b, i, cue, in.Track)
							}
						}
					}
					return fmt.Sprintf("%d lines found\n", found) + b.String(), nil
				})
			}),
		oneBotTool("select_lines", "Check lines in the subtitle list that is on screen, so the user sees them.",
			func(ctx context.Context, in oneBotLinesInput) (string, error) {
				return ui(ctx, func() (string, error) {
					d := a.activeDocument()
					a.subtitleChecked[a.subtitleTab] = nil
					n := 0
					for _, line := range in.Lines {
						if line >= 1 && line <= len(d.Cues) && !d.Cues[line-1].ReadOnly {
							a.setSubtitleChecked(d.Cues[line-1].ID, true)
							n++
						}
					}
					return fmt.Sprintf("%d lines checked", n), nil
				})
			}),
		oneBotTool("go_to_line", "Select a line in the subtitle list that is on screen and move the player to it.",
			func(ctx context.Context, in oneBotLineInput) (string, error) {
				return ui(ctx, func() (string, error) {
					if d := a.activeDocument(); in.Line < 1 || in.Line > len(d.Cues) {
						return "", weft.ModelRetry("no such line")
					}
					a.selectSubtitle(in.Line-1, "seek-pause")
					a.locateCue = in.Line - 1
					return "done", nil
				})
			}),
		oneBotTool("check_subtitles", "Check the subtitle list that is on screen for timing, reading speed, length and character problems. Returns at most 100 lines.",
			func(ctx context.Context, in oneBotNoInput) (string, error) {
				return ui(ctx, func() (string, error) {
					var b strings.Builder
					found := 0
					for i, problems := range a.subtitleProblems() {
						if len(problems) == 0 {
							continue
						}
						if found++; found > 100 {
							continue
						}
						kinds := make([]string, len(problems))
						for j, p := range problems {
							kinds[j] = p.Kind
							if p.Track != "" {
								kinds[j] = p.Track + " " + p.Kind
							}
						}
						fmt.Fprintf(&b, "%d\t%s\n", i+1, strings.Join(kinds, ", "))
					}
					return fmt.Sprintf("%d lines with problems (long: too many characters; fast: reading speed too high; brief: shown too short; overlap; time; empty; missing: no translation; characters or glyphs: unsupported characters)\n", found) + b.String(), nil
				})
			}),
		oneBotTool("list_commands", "List the app commands that the user can start now: id and label.",
			func(ctx context.Context, in oneBotNoInput) (string, error) {
				return ui(ctx, func() (string, error) {
					var b strings.Builder
					for _, cmd := range a.oneBotCommands() {
						fmt.Fprintf(&b, "%s\t%s\n", cmd.ID, cmd.Label)
					}
					return b.String(), nil
				})
			}),
	}
	if !noNonCanvasEdit {
		tools = append(tools,
			oneBotTool("edit_subtitles", "Stage new text for lines of a subtitle text layer. The user reviews and applies the changes.",
				func(ctx context.Context, in oneBotEditInput) (string, error) {
					return ui(ctx, func() (string, error) {
						d, err := doc(in.Track)
						if err != nil {
							return "", err
						}
						staged, refused := 0, []string{}
						for _, e := range in.Edits {
							if e.Line < 1 || e.Line > len(d.Cues) {
								refused = append(refused, fmt.Sprintf("%d: no such line", e.Line))
								continue
							}
							switch err := a.stageOneBotText(in.Track, e.Line-1, d.Cues[e.Line-1], e.Text); {
							case err != nil:
								refused = append(refused, fmt.Sprintf("%d: %v", e.Line, err))
							default:
								staged++
							}
						}
						out := fmt.Sprintf("%d lines staged", staged)
						if len(refused) > 0 {
							out += "; not staged: " + strings.Join(refused, "; ")
						}
						return out, nil
					})
				}),
			oneBotTool("replace_text", "Stage a literal find and replace on every line of a subtitle text layer.",
				func(ctx context.Context, in oneBotReplaceInput) (string, error) {
					return ui(ctx, func() (string, error) {
						d, err := doc(in.Track)
						if err != nil {
							return "", err
						}
						if in.Find == "" {
							return "", weft.ModelRetry("find must not be empty")
						}
						finder := subtitle.NewLiteralFinder(in.Find, in.MatchCase)
						staged := 0
						for i, cue := range d.Cues {
							text, ok := listTargetText(cue, in.Track)
							if staged := a.oneBot.changes.text[in.Track]; staged != nil {
								if e, ok := staged[cue.ID]; ok {
									text = e.after
								}
							}
							if value, n := finder.ReplaceAll(text, in.Replace); ok && n > 0 && a.stageOneBotText(in.Track, i, cue, value) == nil {
								staged++
							}
						}
						return fmt.Sprintf("%d lines staged", staged), nil
					})
				}),
			oneBotTool("suggest_command", "Show a button for an app command. The user starts it.",
				func(ctx context.Context, in oneBotCommandInput) (string, error) {
					return ui(ctx, func() (string, error) {
						if !slices.ContainsFunc(a.oneBotCommands(), func(c paletteCommand) bool { return c.ID == in.ID }) {
							return "", weft.ModelRetry("use an id from list_commands")
						}
						if !slices.Contains(a.oneBot.changes.commands, in.ID) {
							a.oneBot.changes.commands = append(a.oneBot.changes.commands, in.ID)
						}
						return "the button is shown", nil
					})
				}),
		)
	}
	tools = append(tools, a.oneBotPlanAndCanvasTools(ui, a.oneBot.mode)...)
	if a.timelineWorkspace() {
		tools = append(tools, a.oneBotTimelineTools(ui, noNonCanvasEdit)...)
	}
	return tools
}

// stageOneBotText stages one line. Read-only and locked lines keep their
// text; an edit back to the current text drops the staged change.
func (a *NativeApp) stageOneBotText(track string, index int, cue subtitle.Cue, text string) error {
	before, ok := listTargetText(cue, track)
	switch {
	case !ok && track == "translation":
		return errors.New("the line has no translation yet")
	case !ok:
		return errors.New("the line is read-only")
	case cue.TextLocked:
		return errors.New("the user locked the line")
	case strings.TrimSpace(text) == "":
		return errors.New("a line cannot be empty")
	}
	ch := &a.oneBot.changes
	if ch.textCount() == 0 {
		ch.revision = a.snapshot.Revision
	} else if ch.revision != a.snapshot.Revision {
		return errors.New("the subtitles changed after the staged changes; ask the user to apply or discard them first")
	}
	if ch.text == nil {
		ch.text = map[string]map[string]oneBotTextEdit{}
	}
	if ch.text[track] == nil {
		ch.text[track] = map[string]oneBotTextEdit{}
	}
	if text == before {
		delete(ch.text[track], cue.ID)
		return nil
	}
	ch.text[track][cue.ID] = oneBotTextEdit{line: index + 1, before: before, after: text, start: cue.StartMs, end: cue.EndMs}
	return nil
}

// oneBotTimelineTools work on the timeline of the cut workspace.
func (a *NativeApp) oneBotTimelineTools(ui func(context.Context, func() (string, error)) (string, error), readOnly bool) []weft.Option {
	p := &a.production
	timeline := func() error {
		if p.node(p.sequence) == nil {
			return &weft.ToolError{Code: "NO_TIMELINE", Message: "the timeline is empty"}
		}
		ch := &a.oneBot.changes
		if (len(ch.ranges) > 0 || len(ch.markers) > 0) && ch.sequence != p.sequence {
			return &weft.ToolError{Code: "TIMELINE_CHANGED", Message: "the staged changes belong to another timeline"}
		}
		ch.sequence = p.sequence
		return nil
	}
	stage := func(ranges [][2]time.Duration) string {
		ch := &a.oneBot.changes
		for _, r := range ranges {
			r[0], r[1] = max(0, r[0]), min(r[1], p.end())
			if r[0] < r[1] {
				ch.ranges = append(ch.ranges, r)
			}
		}
		slices.SortFunc(ch.ranges, func(x, y [2]time.Duration) int { return int(x[0] - y[0]) })
		merged := ch.ranges[:0]
		for _, r := range ch.ranges {
			if k := len(merged) - 1; k >= 0 && r[0] <= merged[k][1] {
				merged[k][1] = max(merged[k][1], r[1])
				continue
			}
			merged = append(merged, r)
		}
		ch.ranges = merged
		var total time.Duration
		for _, r := range merged {
			total += r[1] - r[0]
		}
		return fmt.Sprintf("%d ranges staged, %s seconds in total", len(merged), durationSeconds(total))
	}
	at := func(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }
	tools := []weft.Option{
		oneBotTool("read_timeline", "Read the timeline: length, playhead, markers and the clips of each track with start and end seconds.",
			func(ctx context.Context, in oneBotNoInput) (string, error) {
				return ui(ctx, func() (string, error) {
					if err := timeline(); err != nil {
						return "", err
					}
					var b strings.Builder
					fmt.Fprintf(&b, "length %s, playhead %s\n", durationSeconds(p.end()), durationSeconds(p.playhead))
					v, au := p.trackCounts()
					for i, cl := range p.clips {
						if i == 300 {
							b.WriteString("more clips are not listed\n")
							break
						}
						fmt.Fprintf(&b, "%s\t%s\t%s-%s\n", strings.TrimSpace(trackLabelDynamic(cl.Track, v, au)), cl.Name, durationSeconds(cl.Start), durationSeconds(cl.End()))
					}
					for _, m := range p.node(p.sequence).Markers {
						fmt.Fprintf(&b, "marker\t%s\t%s\n", m.Label, seconds(m.At))
					}
					return b.String(), nil
				})
			}),
		oneBotTool("read_timeline_captions", "Read the caption lines as they play on the timeline, with timeline seconds.",
			func(ctx context.Context, in oneBotReadInput) (string, error) {
				return ui(ctx, func() (string, error) {
					if err := timeline(); err != nil {
						return "", err
					}
					lines := a.timelineCaptions()
					from, count := max(in.From, 1), in.Count
					if count <= 0 {
						count = 100
					}
					last := min(len(lines), from-1+min(count, 200))
					var b strings.Builder
					fmt.Fprintf(&b, "lines %d-%d of %d\n", from, last, len(lines))
					for i := from - 1; i < last; i++ {
						fmt.Fprintf(&b, "%d\t%s-%s\t%s\n", i+1, seconds(lines[i].StartMs), seconds(lines[i].EndMs), strings.ReplaceAll(lines[i].Text, "\n", `\n`))
					}
					return b.String(), nil
				})
			}),
		oneBotTool("seek_timeline", "Move the timeline playhead.",
			func(ctx context.Context, in oneBotSeekInput) (string, error) {
				return ui(ctx, func() (string, error) {
					if err := timeline(); err != nil {
						return "", err
					}
					d := min(max(0, at(in.Time)), p.end())
					if p.program != nil {
						a.seekProgram(d)
					} else {
						p.playhead = d
					}
					p.edit.Reveal(p.playhead)
					return "done", nil
				})
			}),
	}
	if !readOnly {
		tools = append(tools,
			oneBotTool("cut_timeline", "Stage the removal of time ranges from every track; later clips move left to close the gaps. Give the ranges in current timeline seconds.",
				func(ctx context.Context, in oneBotRangesInput) (string, error) {
					return ui(ctx, func() (string, error) {
						if err := timeline(); err != nil {
							return "", err
						}
						var ranges [][2]time.Duration
						for _, r := range in.Ranges {
							ranges = append(ranges, [2]time.Duration{at(r.Start), at(r.End)})
						}
						return stage(ranges), nil
					})
				}),
			oneBotTool("cut_caption_lines", "Stage the removal of the video and audio of caption lines from read_timeline_captions.",
				func(ctx context.Context, in oneBotLinesInput) (string, error) {
					return ui(ctx, func() (string, error) {
						if err := timeline(); err != nil {
							return "", err
						}
						lines := a.timelineCaptions()
						var ranges [][2]time.Duration
						for _, n := range in.Lines {
							if n >= 1 && n <= len(lines) {
								ranges = append(ranges, [2]time.Duration{time.Duration(lines[n-1].StartMs) * time.Millisecond, time.Duration(lines[n-1].EndMs) * time.Millisecond})
							}
						}
						return stage(ranges), nil
					})
				}),
			oneBotTool("cut_filler_words", "Stage the removal of the video and audio of filler words, such as um and uh, that speech recognition timed. The caption text does not change.",
				func(ctx context.Context, in oneBotNoInput) (string, error) {
					return ui(ctx, func() (string, error) {
						if err := timeline(); err != nil {
							return "", err
						}
						ranges := a.fillerWordRanges()
						if len(ranges) == 0 {
							return "no timed filler words", nil
						}
						return stage(ranges), nil
					})
				}),
			oneBotTool("add_markers", "Stage markers on the timeline.",
				func(ctx context.Context, in oneBotMarkersInput) (string, error) {
					return ui(ctx, func() (string, error) {
						if err := timeline(); err != nil {
							return "", err
						}
						ch := &a.oneBot.changes
						for _, m := range in.Markers {
							ch.markers = append(ch.markers, sequenceMarker{At: max(0, at(m.Time).Milliseconds()), Label: strings.TrimSpace(m.Label), Color: "violet"})
						}
						return fmt.Sprintf("%d markers staged", len(ch.markers)), nil
					})
				}),
		)
	}
	tools = append(tools,
		oneBotTool("analyze_media", "Run cached local media forensics (silences, speech ranges, scene cuts, beat onsets, loudness) on the active media or a specified path.",
			func(ctx context.Context, in analyzeMediaIn) (string, error) {
				target := strings.TrimSpace(in.MediaPath)
				if target == "" {
					var err error
					target, err = ui(ctx, func() (string, error) { return a.mediaPath, nil })
					if err != nil || target == "" {
						return "", weft.ModelRetry("media_path is required when no active media is open")
					}
				}
				cacheDir := filepath.Join(a.dataRoot, "cache", "analysis")
				res, err := media.AnalyzeMedia(ctx, a.ffmpeg, a.probe, cacheDir, target, media.MediaAnalysisOptions{
					SilenceNoiseDB:  in.SilenceNoiseDB,
					SilenceMinSec:   in.SilenceMinSec,
					IncludeScenes:   in.IncludeScenes,
					IncludeBeats:    in.IncludeBeats,
					IncludeLoudness: in.IncludeLoudness,
					IncludeLevels:   in.IncludeLevels,
				})
				if err != nil {
					return "", err
				}
				raw, _ := json.Marshal(res)
				return string(raw), nil
			}),
		oneBotTool("measure_loudness", "Measure EBU R128 integrated loudness (LUFS) and true peak (dBTP) for a media file and compute normalization gain.",
			func(ctx context.Context, in measureLoudnessIn) (string, error) {
				target := strings.TrimSpace(in.MediaPath)
				if target == "" {
					target, _ = ui(ctx, func() (string, error) { return a.mediaPath, nil })
				}
				if target == "" {
					return "", weft.ModelRetry("media_path is required")
				}
				m, err := media.MeasureLoudness(ctx, a.ffmpeg, target, in.InMs, in.DurationMs)
				if err != nil {
					return "", err
				}
				opts := media.LoudnessOptions{Enabled: true, Preset: in.Preset, TargetLUFS: in.TargetLUFS, TruePeakEnabled: true, MaxTruePeakDBTP: in.MaxTruePeakDBTP}
				raw, _ := json.Marshal(measureLoudnessOut{Measurement: m, Normalization: media.ComputeNormalizationGain(m, opts)})
				return string(raw), nil
			}),
		oneBotTool("peek_frame", "Extract a PNG frame from a video at at_ms (optionally with broadcast/tiktok/reels/shorts safe-zone overlay) for visual verification.",
			func(ctx context.Context, in peekFrameIn) (string, error) {
				target := strings.TrimSpace(in.MediaPath)
				if target == "" {
					target, _ = ui(ctx, func() (string, error) { return a.mediaPath, nil })
				}
				if target == "" {
					return "", weft.ModelRetry("media_path is required")
				}
				dest := strings.TrimSpace(in.OutputPath)
				if dest == "" {
					dest = filepath.Join(a.dataRoot, "cache", "peek", fmt.Sprintf("frame-%d.png", in.AtMs))
				}
				w, h, err := media.ExtractFrame(ctx, a.ffmpeg, media.FrameExtractOptions{
					InputPath: target, OutputPath: dest, AtMs: in.AtMs, MaxWidth: in.MaxWidth, SafeZone: in.SafeZone,
				})
				if err != nil {
					return "", err
				}
				raw, _ := json.Marshal(peekFrameOut{OutputPath: dest, Width: w, Height: h, SafeZone: in.SafeZone})
				return string(raw), nil
			}),
		oneBotTool("timeline_checkpoint", "Save, list, restore, or delete a named workflow checkpoint on the active project.",
			func(ctx context.Context, in checkpointRequest) (string, error) {
				return ui(ctx, func() (string, error) {
					res, err := a.handleNativeCheckpoint(in)
					if err != nil {
						return "", err
					}
					raw, _ := json.Marshal(res)
					return string(raw), nil
				})
			}),
	)
	return tools
}
