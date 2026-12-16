package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/onebot"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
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
	tt := settled(func(c *ui.Context) { applyStudioTheme(c); a.oneBotPanel(c, studioColors(c)) }, 420, 800)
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

// A run that reaches the step limit keeps its staged changes for review
// and says so; a new conversation starts with an empty transcript.
func TestOneBotStepLimitKeepsStagedChanges(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Text: "One", OriginalText: "One", StartMs: 0, EndMs: 1000})
	call := wefttest.ToolCalls(wefttest.Call{Name: "edit_subtitles", Args: `{"track":"original","edits":[{"line":1,"text":"Two"}]}`})
	model := wefttest.Script(call, call, call)
	result, err := a.runOneBot(context.Background(), model, onebot.Config{MaxSteps: 2}, a.oneBotContext(), a.oneBotTools(), nil, "Loop")
	a.finishOneBot(nil, "Loop", result, err)
	if a.oneBot.err != locales.OneBotStepLimit() || a.oneBot.changes.textCount() != 1 || len(a.oneBot.history) == 0 {
		t.Fatal("the step limit lost the staged change", a.oneBot.err, a.oneBot.changes)
	}
	a.newOneBotConversation()
	if len(a.oneBot.history) != 0 || len(a.oneBot.entries) != 0 || a.oneBot.changes.textCount() != 1 {
		t.Fatal("a new conversation dropped staged changes or kept the transcript")
	}
}

// The panel docks beside the workspace in the same frame, and the
// workspace sizes its panes from the room that is left.
func TestOneBotPanelDocksBesideTheWorkspace(t *testing.T) {
	a := nativeForTest(t)
	tt := settled(a.view, 1600, 900)
	if tt.HasText(locales.OneBotNew()) {
		t.Fatal("the panel shows while closed")
	}
	a.toggleOneBot()
	tt.Frame()
	if !tt.HasText(locales.OneBotEmpty()) || !a.settings.OneBotOpen {
		t.Fatal("the panel did not open", tt.Texts())
	}
	captureRedesign(t, tt, "onebot-docked")
	var w float32
	settled(func(c *ui.Context) { w, _ = a.workspaceSize(c) }, 1600, 900)
	if want := float32(1600 - oneBotDefaultWidth - panelGap); w < want-1 || w > want+1 {
		t.Fatal("the workspace did not give room to the panel", w, want)
	}
	a.settingsOpen, a.settingsTab = true, oneBotTab
	tt.Frame()
	for _, text := range []string{locales.OneBotProvider(), locales.OneBotAutoApply(), locales.OneBotMaxSteps(), locales.OneBotInstructions()} {
		if !tt.HasText(text) {
			t.Fatalf("the OneBot settings miss %q", text)
		}
	}
	captureRedesign(t, tt, "onebot-settings")
}
