package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/onebot"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
	"github.com/weftbase/weft"
)

// OneBot is the docked assistant panel. Each request runs a weft agent loop
// on the model chosen in its settings, with the tools of the current
// workspace. Read tools see the live workbench; change tools stage edits
// that the panel lists until the user applies or discards them, or until
// the run ends when the user chose to apply changes at once.
type oneBotState struct {
	input   string
	entries []oneBotEntry
	// history is the model transcript, trimmed before each request.
	history []weft.Message
	running bool
	cancel  context.CancelFunc
	err     string
	usage   string
	changes oneBotChanges
	width   float32
	focus   bool
	scroll  ui.ScrollState
}

type oneBotEntry struct {
	user, tool   bool
	text, detail string
	done, failed bool
}

// oneBotChanges are the staged changes of the conversation. Text edits are
// read at one project revision; timeline cuts and markers at one timeline.
type oneBotChanges struct {
	revision int64
	text     map[string]map[string]oneBotTextEdit // track, cue ID
	sequence string
	ranges   [][2]time.Duration
	markers  []sequenceMarker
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

func (c *oneBotChanges) count() int { return c.textCount() + len(c.ranges) + len(c.markers) }

// oneBotTracks are the text layers a tool may name.
var oneBotTracks = []string{"original", "translation"}

// The workspace names in the context of a request.
var oneBotWorkspaces = []string{"translate (subtitle workbench)", "cut (timeline editor)", "voice (dubbing)", "nodes (workflow graph)", "deliver (export)"}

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
	a.win.Update(fn)
}

// oneBotOnUI runs fn on the UI thread and waits for it.
func (a *NativeApp) oneBotOnUI(ctx context.Context, fn func()) error {
	if a.win == nil {
		fn()
		return nil
	}
	done := make(chan struct{})
	a.win.Update(func() { defer close(done); fn() })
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
	if a.studioPage == 1 {
		p := &a.production
		if p.node(p.sequence) != nil {
			fmt.Fprintf(&b, "Timeline: %s seconds long, %d clips, playhead at %s seconds, %d caption lines.\n", durationSeconds(p.end()), len(p.clips), durationSeconds(p.playhead), len(a.timelineCaptions()))
		} else {
			b.WriteString("The timeline is empty.\n")
		}
	}
	if n := a.oneBot.changes.count(); n > 0 {
		fmt.Fprintf(&b, "%d changes are staged and not applied yet.\n", n)
	}
	b.WriteString("Times are in seconds. Line numbers start at 1.")
	return b.String()
}

func baseName(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		return path[i+1:]
	}
	return path
}

func (a *NativeApp) sendOneBot() {
	b := &a.oneBot
	prompt := strings.TrimSpace(b.input)
	if b.running || prompt == "" {
		return
	}
	a.commitProviderModelInput()
	if !a.commitEdit(true) {
		return
	}
	phase, scope, err := a.settings.OneBotPhase()
	if err != nil {
		b.err = err.Error()
		return
	}
	prefs := a.settings
	cfg := onebot.Config{Endpoint: phase.Endpoint, Model: phase.Model, MaxOutputTokens: phase.MaxOutputTokens,
		MaxSteps: prefs.OneBotMaxSteps, Thinking: prefs.OneBotThinking, Instructions: prefs.OneBotInstructions}
	situation := a.oneBotContext()
	tools := a.oneBotTools()
	history := onebot.Trim(b.history, prefs.OneBotHistory)
	ctx, cancel := context.WithCancel(context.Background())
	b.input, b.err, b.usage, b.running, b.cancel = "", "", "", true, cancel
	b.entries = append(b.entries, oneBotEntry{user: true, text: prompt})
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
	switch {
	case ev.Tool == "":
		if last >= 0 && !b.entries[last].user && !b.entries[last].tool {
			b.entries[last].text += ev.Text
		} else {
			b.entries = append(b.entries, oneBotEntry{text: ev.Text})
		}
	case !ev.Done:
		// Words before a tool call are the model thinking aloud; the
		// final answer follows the tools.
		if last >= 0 && !b.entries[last].user && !b.entries[last].tool {
			b.entries = b.entries[:last]
		}
		b.entries = append(b.entries, oneBotEntry{tool: true, text: oneBotToolLabel(ev.Tool), detail: ev.Tool})
	default:
		for i := len(b.entries) - 1; i >= 0; i-- {
			if e := &b.entries[i]; e.tool && e.detail == ev.Tool && !e.done {
				e.done, e.failed = true, ev.Failed
				if ev.Failed {
					e.detail = ev.Result
				}
				break
			}
		}
	}
}

func (a *NativeApp) finishOneBot(history []weft.Message, prompt string, result onebot.Result, err error) {
	b := &a.oneBot
	b.running, b.cancel = false, nil
	if result.Messages != nil {
		b.history = result.Messages
	} else if err == nil {
		b.history = append(history, weft.User(prompt))
	}
	if total := result.Usage.InputTokens + result.Usage.OutputTokens; total > 0 {
		b.usage = locales.OneBotUsage(result.Steps, int(result.Usage.InputTokens), int(result.Usage.OutputTokens))
	}
	switch {
	case errors.Is(err, context.Canceled):
		b.err = locales.OneBotStopped()
	case errors.Is(err, weft.ErrMaxSteps):
		b.err = locales.OneBotStepLimit()
	case err != nil:
		b.err = err.Error()
	case a.settings.OneBotAutoApply && b.changes.count() > 0:
		a.applyOneBot()
	}
}

func (a *NativeApp) stopOneBot() {
	if b := &a.oneBot; b.cancel != nil {
		b.cancel()
	}
}

// newOneBotConversation starts over. Staged changes stay until the user
// applies or discards them.
func (a *NativeApp) newOneBotConversation() {
	if a.oneBot.running {
		return
	}
	b := &a.oneBot
	b.entries, b.history, b.err, b.usage = nil, nil, "", ""
}

func (a *NativeApp) discardOneBot() {
	a.oneBot.changes = oneBotChanges{}
}

// applyOneBot applies the staged changes: text edits as one undo step for
// each text layer, markers and cuts as timeline undo steps.
func (a *NativeApp) applyOneBot() {
	b := &a.oneBot
	ch := b.changes
	if a.busy || b.running || ch.count() == 0 {
		return
	}
	p := &a.production
	if (len(ch.ranges) > 0 || len(ch.markers) > 0) && p.sequence != ch.sequence {
		b.err = locales.OneBotTimelineChanged()
		return
	}
	applied := len(ch.ranges) + len(ch.markers)
	if len(ch.markers) > 0 {
		if n := p.node(p.sequence); n != nil {
			p.pushNodeEdit(locales.OneBotTitle())
			n.Markers = append(n.Markers, ch.markers...)
			slices.SortFunc(n.Markers, func(x, y sequenceMarker) int { return int(x.At - y.At) })
			p.invalidateSequence()
		}
	}
	if len(ch.ranges) > 0 {
		p.noteEdit(locales.OneBotTitle())
		p.rippleRanges(ch.ranges)
	}
	b.changes = oneBotChanges{commands: ch.commands}
	if ch.textCount() == 0 {
		a.status = locales.OneBotApplied(applied)
		return
	}
	if a.translationRunning {
		b.changes.text, b.changes.revision = ch.text, ch.revision
		b.err = locales.OneBotWaitTranslation()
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
		Track string `json:"track" jsonschema:"the text layer: original or translation"`
		From  int    `json:"from,omitempty" jsonschema:"the first line, from 1; default 1"`
		Count int    `json:"count,omitempty" jsonschema:"how many lines, at most 200; default 100"`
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
	}
	return name
}

var errOneBotTrack = &weft.ToolError{Code: "NO_SUCH_TRACK", Message: "track must be original or translation, and the layer must have lines"}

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
	tools := []weft.Option{
		weft.Tool("read_subtitles", "Read lines of a subtitle text layer: number, start-end seconds and text. Translation lines also show their source.",
			func(ctx context.Context, in oneBotReadInput) (string, error) {
				return ui(ctx, func() (string, error) {
					d, err := doc(in.Track)
					if err != nil {
						return "", err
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
		weft.Tool("search_subtitles", "Find lines of a subtitle text layer that contain the query. Returns at most 100 lines.",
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
		weft.Tool("edit_subtitles", "Stage new text for lines of a subtitle text layer. The user reviews and applies the changes.",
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
		weft.Tool("replace_text", "Stage a literal find and replace on every line of a subtitle text layer.",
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
		weft.Tool("select_lines", "Check lines in the subtitle list that is on screen, so the user sees them.",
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
		weft.Tool("go_to_line", "Select a line in the subtitle list that is on screen and move the player to it.",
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
		weft.Tool("check_subtitles", "Check the subtitle list that is on screen for timing, reading speed, length and character problems. Returns at most 100 lines.",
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
		weft.Tool("list_commands", "List the app commands that the user can start now: id and label.",
			func(ctx context.Context, in oneBotNoInput) (string, error) {
				return ui(ctx, func() (string, error) {
					var b strings.Builder
					for _, cmd := range a.oneBotCommands() {
						fmt.Fprintf(&b, "%s\t%s\n", cmd.ID, cmd.Label)
					}
					return b.String(), nil
				})
			}),
		weft.Tool("suggest_command", "Show a button for an app command. The user starts it.",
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
	}
	if a.studioPage == 1 {
		tools = append(tools, a.oneBotTimelineTools(ui)...)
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
func (a *NativeApp) oneBotTimelineTools(ui func(context.Context, func() (string, error)) (string, error)) []weft.Option {
	p := &a.production
	timeline := func() error {
		if p.node(p.sequence) == nil {
			return &weft.ToolError{Code: "NO_TIMELINE", Message: "the timeline is empty"}
		}
		ch := &a.oneBot.changes
		if ch.count()-ch.textCount() > 0 && ch.sequence != p.sequence {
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
	return []weft.Option{
		weft.Tool("read_timeline", "Read the timeline: length, playhead, markers and the clips of each track with start and end seconds.",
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
		weft.Tool("read_timeline_captions", "Read the caption lines as they play on the timeline, with timeline seconds.",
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
		weft.Tool("cut_timeline", "Stage the removal of time ranges from every track; later clips move left to close the gaps. Give the ranges in current timeline seconds.",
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
		weft.Tool("cut_caption_lines", "Stage the removal of the video and audio of caption lines from read_timeline_captions.",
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
		weft.Tool("cut_filler_words", "Stage the removal of the video and audio of filler words, such as um and uh, that speech recognition timed. The caption text does not change.",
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
		weft.Tool("add_markers", "Stage markers on the timeline.",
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
		weft.Tool("seek_timeline", "Move the timeline playhead.",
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
}
