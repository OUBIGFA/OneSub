package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// OneBot sends the checked lines, or all lines of a short track, and turns
// a plan into edits of the visible layer: replacements reach every line, an
// explicit edit wins, and applying is one undo step.
func TestOneBotPlanAppliesAsOneUndoStep(t *testing.T) {
	a := storeApp(t,
		subtitle.Cue{ID: "a", Text: "Um, Zhang Wey is here", OriginalText: "Um, Zhang Wey is here", StartMs: 0, EndMs: 1000},
		subtitle.Cue{ID: "b", Text: "Ask Zhang Wey", OriginalText: "Ask Zhang Wey", StartMs: 1000, EndMs: 2000},
		subtitle.Cue{ID: "c", Text: "Unchanged", OriginalText: "Unchanged", StartMs: 2000, EndMs: 3000},
	)
	units, scope := a.oneBotUnits()
	if len(units) != 3 || scope != "all" || units[0].ID != "1" || units[0].Text != "Um, Zhang Wey is here" {
		t.Fatal("a short track was not sent whole", units, scope)
	}
	a.setSubtitleChecked("b", true)
	if units, scope = a.oneBotUnits(); len(units) != 1 || units[0].ID != "2" || !strings.Contains(scope, "selected") || a.oneBotScopeLabel() != locales.OneBotScopeChecked(1) {
		t.Fatal("checked lines did not limit the request", units, scope)
	}
	commands := []paletteCommand{{ID: "save", Label: "Save", Run: func() {}}}
	plan := translator.AssistPlan{Reply: "ok", Edits: []translator.AssistEdit{{ID: "1", Text: "Zhang Wei is here"}},
		Replacements: []translator.AssistReplacement{{Find: "Zhang Wey", Replace: "Zhang Wei", MatchCase: true}}, Command: "save"}
	p := oneBotPlanFrom(plan, a.textTarget(false), a.activeDocument(), a.snapshot.Revision, commands)
	if len(p.edits) != 2 || p.edits[0].Text != "Zhang Wei is here" || p.edits[1].Text != "Ask Zhang Wei" || p.command == nil || p.command.ID != "save" {
		t.Fatalf("plan edits %+v", p.edits)
	}
	a.oneBot.open, a.oneBot.plan = true, p
	a.oneBot.turns = []translator.AssistTurn{{Instruction: "Fix the name and remove um", Reply: "ok"}}
	tt := settled(func(c *ui.Context) { applyStudioTheme(c); a.oneBotView(c) }, 1280, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(time.Second)
	for _, text := range []string{locales.OneBotChanges(2), "Ask Zhang Wei", locales.OneBotRunCommand("Save"), locales.OneBotApply()} {
		if !tt.HasText(text) {
			t.Fatalf("%q is missing: %v", text, tt.Texts())
		}
	}
	captureRedesign(t, tt, "onebot-plan")
	apply, err := a.listTextEditWorkFor(p.doc, p.revision, p.edits)(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	apply()
	if got := a.activeDocument().Cues; got[0].Text != "Zhang Wei is here" || got[1].Text != "Ask Zhang Wei" || got[2].Text != "Unchanged" {
		t.Fatal("the plan was not applied", got)
	}
	a.undo(false)
	if got := a.activeDocument().Cues; got[0].Text != "Um, Zhang Wey is here" || got[1].Text != "Ask Zhang Wey" {
		t.Fatal("one undo did not restore the plan", got)
	}
}
