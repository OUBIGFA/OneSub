package main

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/onebot"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/weftbase/weft"
	"github.com/weftbase/weft/wefttest"
)

// OneBot runs a weft agent loop with the tools of the workspace. Read tools
// see the live subtitles; edit tools only stage changes, which the panel
// lists and applies as one undo step. Locked lines keep their text.
func TestOneBotToolsStageChangesAndApplyAsOneUndoStep(t *testing.T) {
	a := storeApp(t,
		subtitle.Cue{ID: "a", Text: "Um, Zhang Wey is here", OriginalText: "Um, Zhang Wey is here", StartMs: 0, EndMs: 1000},
		subtitle.Cue{ID: "b", Text: "Ask Zhang Wey", OriginalText: "Ask Zhang Wey", StartMs: 1000, EndMs: 2000},
		subtitle.Cue{ID: "c", Text: "Locked line", OriginalText: "Locked line", StartMs: 2000, EndMs: 3000, TextLocked: true},
	)
	command := a.oneBotCommands()[0].ID
	model := wefttest.Script(
		wefttest.ToolCalls(wefttest.Call{Name: "read_subtitles", Args: `{"track":"original"}`}),
		wefttest.ToolCalls(
			wefttest.Call{Name: "replace_text", Args: `{"track":"original","find":"Zhang Wey","replace":"Zhang Wei","match_case":true}`},
			wefttest.Call{Name: "edit_subtitles", Args: `{"track":"original","edits":[{"line":1,"text":"Zhang Wei is here"},{"line":3,"text":"Changed"}]}`},
			wefttest.Call{Name: "suggest_command", Args: `{"id":"` + command + `"}`},
		),
		wefttest.Say("Fixed the name in 2 lines"),
	)
	situation := a.oneBotContext()
	if !strings.Contains(situation, "translate") || !strings.Contains(situation, `"original": 3 lines`) {
		t.Fatal("the request does not describe the workspace", situation)
	}
	var reads []string
	result, err := a.runOneBot(context.Background(), model, onebot.Config{}, situation, a.oneBotTools(), nil, "Fix the name")
	a.finishOneBot(nil, "Fix the name", result, err)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range result.Messages {
		for _, p := range m.Content {
			if r, ok := p.(weft.ToolResultPart); ok {
				reads = append(reads, r.Content)
			}
		}
	}
	if len(reads) == 0 || !strings.Contains(reads[0], "1\t0.000-1.000\tUm, Zhang Wey is here") || !strings.Contains(reads[0], "[locked]") {
		t.Fatal("read_subtitles did not return the live lines", reads)
	}
	if !strings.Contains(strings.Join(reads, "\n"), "the user locked the line") {
		t.Fatal("a locked line was not refused", reads)
	}
	ch := a.oneBot.changes
	edits := ch.text["original"]
	if ch.textCount() != 2 || edits["a"].after != "Zhang Wei is here" || edits["b"].after != "Ask Zhang Wei" || len(ch.commands) != 1 {
		t.Fatalf("staged changes %+v", ch)
	}
	if got := a.activeDocument().Cues[0].Text; got != "Um, Zhang Wey is here" {
		t.Fatal("a tool changed the subtitles before the user applied them", got)
	}
	last := a.oneBot.entries[len(a.oneBot.entries)-1]
	if last.text != "Fixed the name in 2 lines" || !a.oneBot.entries[0].tool || !a.oneBot.entries[0].done {
		t.Fatalf("the conversation is wrong: %+v", a.oneBot.entries)
	}
	a.settings.OneBotOpen = true
	tt := settled(t, func() { applyStudioTheme(); a.oneBotPanel(studioColors()) }, 420, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(time.Second)
	for _, text := range []string{locales.OneBotChanges(2), "Ask Zhang Wei", locales.OneBotApply(), locales.OneBotToolEdit()} {
		if !tt.HasText(text) {
			t.Fatalf("%q is missing: %v", text, tt.Texts())
		}
	}
	captureRedesign(t, tt, "onebot-panel")
	apply, err := a.oneBotTextWork(ch, ch.textCount())(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	apply()
	if got := a.activeDocument().Cues; got[0].Text != "Zhang Wei is here" || got[1].Text != "Ask Zhang Wei" || got[2].Text != "Locked line" {
		t.Fatal("the changes were not applied", got)
	}
	a.undo(false)
	if got := a.activeDocument().Cues; got[0].Text != "Um, Zhang Wey is here" || got[1].Text != "Ask Zhang Wey" {
		t.Fatal("one undo did not restore the changes", got)
	}
}

// OneBot runs without an artificial step limit (past weft's default 10 steps)
// and preserves staged changes when stopped or when starting a new conversation.
func TestOneBotUnboundedAgentLoopAndCancelKeepsStagedChanges(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Text: "One", OriginalText: "One", StartMs: 0, EndMs: 1000})
	readCall := wefttest.ToolCalls(wefttest.Call{Name: "read_subtitles", Args: `{"track":"original"}`})
	editCall := wefttest.ToolCalls(wefttest.Call{Name: "edit_subtitles", Args: `{"track":"original","edits":[{"line":1,"text":"Two"}]}`})
	steps := make([]wefttest.Step, 0, 15)
	for range 13 {
		steps = append(steps, readCall)
	}
	steps = append(steps, editCall, wefttest.Say("Finished 15 steps"))
	model := wefttest.Script(steps...)
	result, err := a.runOneBot(context.Background(), model, onebot.Config{}, a.oneBotContext(), a.oneBotTools(), nil, "Long task")
	a.finishOneBot(nil, "Long task", result, err)
	if err != nil || a.oneBot.err != "" || a.oneBot.changes.textCount() != 1 || result.Steps != 15 || len(a.oneBot.history) == 0 {
		t.Fatalf("unbounded loop did not finish cleanly: err=%v panelErr=%q steps=%d changes=%d", err, a.oneBot.err, result.Steps, a.oneBot.changes.textCount())
	}
	// Starting a new conversation archives the transcript and keeps staged changes.
	a.newOneBotConversation()
	if len(a.oneBot.history) != 0 || len(a.oneBot.entries) != 0 || a.oneBot.changes.textCount() != 1 {
		t.Fatal("a new conversation dropped staged changes or kept the transcript")
	}
	// Cancelling a run records stopped status while keeping staged changes.
	a.finishOneBot(nil, "Stop", onebot.Result{}, context.Canceled)
	if a.oneBot.err != locales.OneBotStopped() || a.oneBot.changes.textCount() != 1 {
		t.Fatalf("cancel did not preserve staged changes: err=%q count=%d", a.oneBot.err, a.oneBot.changes.textCount())
	}
}

// The panel docks beside the workspace in the same frame, and the
// workspace sizes its panes from the room that is left.
func TestOneBotPanelDocksBesideTheWorkspace(t *testing.T) {
	a := nativeForTest(t)
	tt := settled(t, a.view, 1600, 900)
	if tt.HasText(locales.OneBotNew()) {
		t.Fatal("the panel shows while closed")
	}
	a.toggleOneBot()
	publishTestEdit(tt)
	tt.Frame()
	if !tt.HasText(locales.OneBotEmpty()) || !a.settings.OneBotOpen {
		t.Fatal("the panel did not open", tt.Texts())
	}
	captureRedesign(t, tt, "onebot-docked")
	var w float32
	settled(t, func() { w, _ = a.workspaceSize() }, 1600, 900)
	if want := float32(1600 - oneBotDefaultWidth - panelGap); w < want-1 || w > want+1 {
		t.Fatal("the workspace did not give room to the panel", w, want)
	}
	a.settingsOpen, a.settingsTab = true, oneBotTab
	publishTestEdit(tt)
	tt.Frame()
	for _, text := range []string{locales.OneBotProvider(), locales.OneBotAutoApply(), locales.OneBotThinking(), locales.OneBotInstructions()} {
		if !tt.HasText(text) {
			t.Fatalf("the OneBot settings miss %q", text)
		}
	}
	captureRedesign(t, tt, "onebot-settings")
}

// Expanding OneBot highlights the topbar toggle button with a tinted active
// surface and contrasting icon rather than filling it as a solid blue block.
func TestOneBotTopbarToggleRendersDistinctIconWhenOpen(t *testing.T) {
	for _, dark := range []bool{true, false} {
		a := nativeForTest(t)
		a.settings.OneBotOpen = true
		tt := newViewTester(t, a.view, 1600, 900)
		tt.SetDark(dark)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		for range 3 {
			tt.Frame()
		}
		var toggle ui.Rect
		for _, node := range tt.AccessAll() {
			if node.Name == locales.OneBotTitle() && node.Role == ui.RoleButton && node.Bounds.Y < toolbarSize {
				toggle = node.Bounds
				break
			}
		}
		if toggle.W < 20 || toggle.H < 20 {
			t.Fatalf("dark=%v: topbar OneBot toggle not found: %v", dark, toggle)
		}
		img := tt.Image()
		// Compare interior edge background pixels against interior center pixels
		// where the Sparkles glyph is drawn. A solid blue block has ~0 delta.
		inset := 3
		x0, y0 := int(toggle.X)+inset, int(toggle.Y)+inset
		x1, y1 := int(toggle.X+toggle.W)-inset, int(toggle.Y+toggle.H)-inset
		bg := img.RGBAAt(x0, y0)
		maxDelta := 0.0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				px := img.RGBAAt(x, y)
				d := math.Abs(float64(px.R)-float64(bg.R)) + math.Abs(float64(px.G)-float64(bg.G)) + math.Abs(float64(px.B)-float64(bg.B))
				if d > maxDelta {
					maxDelta = d
				}
			}
		}
		if maxDelta < 60 {
			t.Fatalf("dark=%v: OneBot topbar icon rendered as a flat block (bg=%v maxDelta=%.1f)", dark, bg, maxDelta)
		}
		mode := "light"
		if dark {
			mode = "dark"
		}
		captureRedesign(t, tt, "onebot-docked-"+mode)
	}
}

// Users can switch provider and model directly in the OneBot panel without
// leaving the conversation or altering the translation workspace's model.
func TestOneBotProviderAndModelSwitchingInPanel(t *testing.T) {
	a := nativeForTest(t)
	a.settings.Providers = []settings.Provider{
		{
			ID: "openai", Name: "OpenAI", URL: "https://api.openai.com/v1", API: translator.APIChatCompletions,
			Models: []translator.ModelInfo{{ID: "gpt-4.1"}, {ID: "o3-mini"}},
		},
		{
			ID: "deepseek", Name: "DeepSeek", URL: "https://api.deepseek.com/v1", API: translator.APIChatCompletions,
			Models: []translator.ModelInfo{{ID: "deepseek-chat"}, {ID: "deepseek-reasoner"}},
		},
	}
	a.settings.ActiveProvider = "openai"
	a.settings.ProviderURL = "https://api.openai.com/v1"
	a.settings.ProviderModel = "gpt-4.1"
	a.settings.OneBotProvider = ""
	a.settings.OneBotModel = ""
	a.settings.OneBotOpen = true

	tt := settled(t, func() { applyStudioTheme(); a.oneBotPanel(studioColors()) }, 380, 800)
	if !tt.HasText(locales.OneBotFollowTranslation()) || !tt.HasText("gpt-4.1") {
		t.Fatalf("panel did not show active follow-translation provider and model: %v", tt.Texts())
	}

	// Switching model directly while following translation pins OneBot without
	// touching the translation workspace's chosen model.
	a.setOneBotModel("o3-mini")
	if a.settings.OneBotProvider != "openai" || a.settings.OneBotModel != "o3-mini" || a.settings.ProviderModel != "gpt-4.1" {
		t.Fatalf("unexpected model pin state: onebot=(%q,%q) translation=%q", a.settings.OneBotProvider, a.settings.OneBotModel, a.settings.ProviderModel)
	}
	phase, _, err := a.settings.OneBotPhase()
	if err != nil || phase.Model != "o3-mini" {
		t.Fatalf("OneBotPhase after model switch = (%+v, %v)", phase, err)
	}

	// Switching provider auto-selects a valid model for the new provider.
	a.setOneBotProvider("deepseek")
	if a.settings.OneBotProvider != "deepseek" || a.settings.OneBotModel != "deepseek-chat" {
		t.Fatalf("provider switch did not auto-pick a valid model: (%q, %q)", a.settings.OneBotProvider, a.settings.OneBotModel)
	}
	publishTestEdit(tt)
	tt.Frame()
	if !tt.HasText("DeepSeek") || !tt.HasText("deepseek-chat") {
		t.Fatalf("panel did not reflect switched provider/model: %v", tt.Texts())
	}

	// Switching back to follow translation restores the translation model.
	a.setOneBotProvider("")
	phase, _, err = a.settings.OneBotPhase()
	if err != nil || phase.Model != "gpt-4.1" || a.settings.OneBotModel != "" {
		t.Fatalf("follow translation did not restore translation model: (%+v, %v)", phase, err)
	}
}

// The composer auto-grows with multi-line content, lets the user drag-resize
// freely to any height within bounds, and double-clicking resets to auto height.
func TestOneBotInputAutoGrowAndManualResize(t *testing.T) {
	a := nativeForTest(t)
	a.settings.OneBotOpen = true
	tt := newViewTester(t, func() { applyStudioTheme(); a.oneBotPanel(studioColors()) }, 380, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	emptyBox, ok := tt.Find(locales.OneBotInput())
	if !ok {
		t.Fatal("input box not found")
	}
	a.oneBot.input = "Line 1\nLine 2\nLine 3\nLine 4\nLine 5\nLine 6"
	publishTestEdit(tt)
	tt.Frame()
	grownBox, ok := tt.Find(locales.OneBotInput())
	if !ok || grownBox.H <= emptyBox.H+20 {
		t.Fatalf("input did not auto-grow with content: empty=%.1f grown=%.1f", emptyBox.H, grownBox.H)
	}

	// Drag resize handle upward to increase height manually.
	a.oneBot.input = "Short"
	publishTestEdit(tt)
	tt.Frame()
	beforeDrag, _ := tt.Find(locales.OneBotInput())
	grip, ok := tt.Find(locales.OneBotResizeInput())
	if !ok {
		t.Fatal("resize handle not found")
	}
	cx, cy := grip.X+grip.W/2, grip.Y+grip.H/2
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	for _, dy := range []float32{1, 4, 30, 70, 45, 400, -20, 90} {
		tt.MoveTo(ui.Point{X: cx, Y: cy - dy})
		box, _ := tt.Find(locales.OneBotInput())
		handle, _ := tt.Find(locales.OneBotResizeInput())
		want := min(max(beforeDrag.H+dy, oneBotInputMinHeight), oneBotInputMaxHeight)
		if math.Abs(float64(box.H-want)) > 1 || math.Abs(float64(handle.Y-grip.Y+want-beforeDrag.H)) > 1 {
			t.Fatalf("while pressed, drag up %.1f: height %.1f -> %.1f, handle Y %.1f -> %.1f", dy, beforeDrag.H, box.H, grip.Y, handle.Y)
		}
	}
	captureRedesign(t, tt, "onebot-input-drag")
	tt.Release(ui.Point{X: cx, Y: cy - 90})
	tt.Frame()
	afterGrow, _ := tt.Find(locales.OneBotInput())
	if math.Abs(float64(afterGrow.H-beforeDrag.H-90)) > 1 || a.settings.OneBotInputHeight <= 0 {
		t.Fatalf("dragging up did not enlarge input: before=%.1f after=%.1f saved=%.1f", beforeDrag.H, afterGrow.H, a.settings.OneBotInputHeight)
	}

	// Drag resize handle downward to shrink height manually.
	grip, _ = tt.Find(locales.OneBotResizeInput())
	cx, cy = grip.X+grip.W/2, grip.Y+grip.H/2
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.MoveTo(ui.Point{X: cx, Y: cy + 50})
	duringShrink, _ := tt.Find(locales.OneBotInput())
	if math.Abs(float64(duringShrink.H-afterGrow.H+50)) > 1 {
		t.Fatalf("input did not shrink while pressed: %.1f -> %.1f", afterGrow.H, duringShrink.H)
	}
	tt.Release(ui.Point{X: cx, Y: cy + 50})
	tt.Frame()
	afterShrink, _ := tt.Find(locales.OneBotInput())
	if afterShrink.H != duringShrink.H {
		t.Fatalf("input jumped on release: %.1f -> %.1f", duringShrink.H, afterShrink.H)
	}

	// Clicking the reset button returns to auto-grow mode.
	if err := tt.Click(locales.OneBotAutoHeightReset()); err != nil {
		t.Fatal("reset height button click failed:", err)
	}
	tt.Frame()
	if a.oneBot.inputHeight != 0 || a.settings.OneBotInputHeight != 0 {
		t.Fatalf("auto-height reset did not clear manual height: runtime=%.1f saved=%.1f", a.oneBot.inputHeight, a.settings.OneBotInputHeight)
	}
	if err := tt.Focus(locales.OneBotResizeInput()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyUp)
	keyboard, _ := tt.Find(locales.OneBotInput())
	if math.Abs(float64(keyboard.H-beforeDrag.H-24)) > 1 {
		t.Fatalf("up arrow resized input from %.1f to %.1f", beforeDrag.H, keyboard.H)
	}
}

// Rich chat features: reasoning stream, Markdown replies, expandable tool steps,
// checked_only reads, granular diff discard & jump-to-line, and session history.
func TestOneBotRichFeaturesReasoningMarkdownSessionsAndGranularDiff(t *testing.T) {
	a := storeApp(t,
		subtitle.Cue{ID: "a", Text: "Um, first line", OriginalText: "Um, first line", StartMs: 0, EndMs: 1200},
		subtitle.Cue{ID: "b", Text: "Second line with Zhang Wey", OriginalText: "Second line with Zhang Wey", StartMs: 1200, EndMs: 2500},
		subtitle.Cue{ID: "c", Text: "Third line", OriginalText: "Third line", StartMs: 2500, EndMs: 4000},
	)
	a.settings.Providers = []settings.Provider{{
		ID: "openai", Name: "OpenAI", URL: "https://api.openai.com/v1", API: translator.APIChatCompletions,
		Models: []translator.ModelInfo{{ID: "gpt-4.1"}, {ID: "o3-mini"}},
	}}
	a.settings.ActiveProvider, a.settings.ProviderURL, a.settings.ProviderModel = "openai", "https://api.openai.com/v1", "gpt-4.1"
	a.setSubtitleChecked("b", true)

	// Verify read_subtitles with checked_only=true reads only checked cues.
	model := wefttest.Script(
		wefttest.ToolCalls(wefttest.Call{Name: "read_subtitles", Args: `{"track":"original","checked_only":true}`}),
		wefttest.ToolCalls(wefttest.Call{Name: "edit_subtitles", Args: `{"track":"original","edits":[{"line":1,"text":"First line"},{"line":2,"text":"Second line with Zhang Wei"}]}`}),
		wefttest.Say("Updated **2 lines**:\n- Removed filler in #1\n- Fixed name in #2"),
	)
	a.oneBot.lastModel = "gpt-4.1"
	a.oneBot.entries = append(a.oneBot.entries, oneBotEntry{user: true, text: "Clean up checked lines and fix the name"})
	a.showOneBotEvent(onebot.Event{Reasoning: "Checking the selected subtitle lines first, then fixing the name spelling consistently"})
	res, err := a.runOneBot(context.Background(), model, onebot.Config{}, a.oneBotContext(), a.oneBotTools(), nil, "Clean up checked lines and fix the name")
	a.finishOneBot(nil, "Clean up checked lines and fix the name", res, err)
	if err != nil {
		t.Fatal(err)
	}
	// Confirm checked_only returned only line 2.
	var readOutput string
	for _, e := range a.oneBot.entries {
		if e.tool && e.toolName == "read_subtitles" {
			readOutput = e.result
		}
	}
	if !strings.Contains(readOutput, "1 checked lines") || !strings.Contains(readOutput, "Zhang Wey") || strings.Contains(readOutput, "Third line") {
		t.Fatalf("checked_only read_subtitles returned unexpected result: %q", readOutput)
	}

	// Visual audit renders across dark/light, zh-Hans/en, and narrow/standard widths.
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			for _, dark := range []bool{true, false} {
				for _, width := range []int{300, 420} {
					tt := newViewTester(t, func() { applyStudioTheme(); a.oneBotPanel(studioColors()) }, float32(width), 820)
					tt.SetDark(dark)
					tt.SetPreferences(ui.Preferences{ReduceMotion: true})
					for range 3 {
						tt.Frame()
					}
					if width == 420 {
						mode := "light"
						if dark {
							mode = "dark"
						}
						captureRedesign(t, tt, "onebot-rich-"+lang+"-"+mode)
					} else if lang == "zh-Hans" && dark {
						captureRedesign(t, tt, "onebot-narrow-300-dark")
					}
				}
			}
		})
	}

	// Expand reasoning trace + tool call details and manually enlarge composer
	// to verify expanded states visually in dark mode.
	for i := range a.oneBot.entries {
		if a.oneBot.entries[i].reasoning != "" {
			a.oneBot.entries[i].reasoningOpen = true
		}
		if a.oneBot.entries[i].tool && a.oneBot.entries[i].toolName == "read_subtitles" {
			a.oneBot.entries[i].expanded = true
		}
	}
	a.oneBot.input = "请再检查第 2 句的语速\n如果需要就缩短几个字"
	a.oneBot.inputHeight = 120
	a.oneBot.inputHeightLoaded = true
	ttExp := newViewTester(t, func() { applyStudioTheme(); a.oneBotPanel(studioColors()) }, 420, 820)
	ttExp.SetDark(true)
	ttExp.SetPreferences(ui.Preferences{ReduceMotion: true})
	for range 3 {
		ttExp.Frame()
	}
	captureRedesign(t, ttExp, "onebot-expanded-dark")

	// Jump to line #2 from staged diff card.
	a.jumpToOneBotLine("original", 2)
	if a.selected != 1 {
		t.Fatalf("jumpToOneBotLine selected %d, want 1", a.selected)
	}
	// Discard only line #1, leaving line #2 staged.
	a.discardOneBotText("original", "a")
	if a.oneBot.changes.textCount() != 1 || a.oneBot.changes.text["original"]["b"].after != "Second line with Zhang Wei" {
		t.Fatalf("granular discard failed: %+v", a.oneBot.changes.text)
	}
	// Archive current session on new conversation, then restore it.
	a.newOneBotConversation()
	if len(a.oneBot.entries) != 0 || len(a.oneBot.sessions) != 1 {
		t.Fatalf("new conversation did not archive session: entries=%d sessions=%d", len(a.oneBot.entries), len(a.oneBot.sessions))
	}
	a.switchOneBotSession(a.oneBot.sessions[0].id)
	if len(a.oneBot.entries) == 0 || !strings.Contains(a.oneBot.entries[len(a.oneBot.entries)-1].text, "Updated **2 lines**") {
		t.Fatalf("restoring session lost entries: %+v", a.oneBot.entries)
	}
}

// OneBot keeps a single Sparkles icon anchor in the top bar (none in the panel
// header, empty state, or prompt presets), and lifts the composer card surface
// clearly above the dark panel / well while staying crisp white in light mode.
func TestOneBotSingleIconAnchorAndLiftedComposerSurface(t *testing.T) {
	a := nativeForTest(t)
	sparkles := lucide.Sparkles()
	for page := range 5 {
		a.studioPage = page
		for _, preset := range a.oneBotExamples() {
			if preset.icon == sparkles {
				t.Fatalf("workspace %d example %q reuses OneBot Sparkles icon", page, preset.text)
			}
		}
	}
	a.studioPage = 0
	a.settings.OneBotOpen = true

	for _, dark := range []bool{true, false} {
		var bg, border s.Color
		var look studio
		var theme ui.Theme
		tt := newViewTester(t, func() {
			c := ui.Current()
			look = applyStudioTheme()
			theme = *c.Theme()
			bg, border = oneBotComposerSurface(look)
			a.oneBotPanel(look)
		}, 380, 800)
		tt.SetDark(dark)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		for range 3 {
			tt.Frame()
		}
		if dark {
			if bg.R <= look.well.R || bg.G <= look.well.G || bg.B <= look.well.B {
				t.Fatalf("dark composer bg %v is not lighter than well %v", bg, look.well)
			}
			if bg.R <= look.panel.R {
				t.Fatalf("dark composer bg %v is not lifted above panel %v", bg, look.panel)
			}
			if bg.R >= theme.SurfaceHover.R {
				t.Fatalf("dark composer bg %v leaves no room for hover %v", bg, theme.SurfaceHover)
			}
			if border.R <= theme.Border.R {
				t.Fatalf("dark composer border %v is not slightly clearer than base border %v", border, theme.Border)
			}
		} else if bg != look.panel {
			t.Fatalf("light composer bg %v, want crisp panel white %v", bg, look.panel)
		}
		// Panel title starts directly at the panel left padding (no leading icon).
		title, ok := tt.Find(locales.OneBotTitle())
		if !ok {
			t.Fatalf("dark=%v: OneBot panel title not found", dark)
		}
		if title.X > 20 {
			t.Fatalf("dark=%v: OneBot panel header title shifted right (x=%.1f), suggesting a redundant leading icon", dark, title.X)
		}
		// Empty-state intro starts near the top of the scroll viewport (no 34px decorative badge above it).
		emptyText, ok := tt.Find(locales.OneBotEmpty())
		if !ok {
			t.Fatalf("dark=%v: OneBot empty text not found", dark)
		}
		if emptyText.Y > 110 {
			t.Fatalf("dark=%v: OneBot empty text sits too low (y=%.1f), suggesting a decorative badge remains", dark, emptyText.Y)
		}
	}

	// Capture full docked workbench in both locales and themes for visual audit.
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			for _, dark := range []bool{true, false} {
				a := withStyleCatalog(t)
				morningWalk(a)
				a.settings.OneBotOpen = true
				tt := newViewTester(t, a.view, 1600, 900)
				tt.SetDark(dark)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				for range 3 {
					tt.Frame()
				}
				mode := "light"
				if dark {
					mode = "dark"
				}
				captureRedesign(t, tt, "onebot-docked-empty-"+lang+"-"+mode)
			}
		})
	}
}
