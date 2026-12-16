package main

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// OneBot is the in-app assistant. It sends the user's instruction with the
// visible subtitle text layer to the translation service, then shows the
// returned plan: changed lines, local replacements and at most one app
// command. Nothing changes until the user applies the plan, as one undo step.
//
// The plan is one structured request on the translation client the app
// already uses (schema output with fallbacks, retries, proxy and request
// limit), not an agent loop with model-side tool calls: many compatible
// services do not support tool calls, and a reviewed plan keeps every change
// visible before it is made.
type oneBotState struct {
	open     bool
	input    string
	turns    []translator.AssistTurn
	plan     *oneBotPlan
	err      string
	thinking bool
	scroll   ui.ScrollState
}

type oneBotChange struct {
	Line          int
	Before, After string
}

type oneBotPlan struct {
	reply    string
	track    string
	doc      subtitle.Document
	revision int64
	edits    []project.Edit
	changes  []oneBotChange
	command  *paletteCommand
	usage    string
}

// oneBotUnitLimit bounds the lines sent with one instruction. Checked lines
// go first; without checks, the lines around the current one. Replacements
// still reach every line of the track locally.
const oneBotUnitLimit = 200

func (a *NativeApp) openOneBot() {
	if a.playerFullscreen || a.composing {
		return
	}
	a.oneBot.open, a.oneBot.err = true, ""
}

// oneBotUnits selects the lines of the visible text layer for a request.
func (a *NativeApp) oneBotUnits() (units []translator.AssistUnit, scope string) {
	doc := a.activeDocument()
	track := a.textTarget(a.editRebuiltSource)
	checked := map[string]bool{}
	for _, id := range a.checkedSubtitleIDs() {
		checked[id] = true
	}
	first, last := 0, len(doc.Cues)
	if len(checked) == 0 && len(doc.Cues) > oneBotUnitLimit {
		first = min(max(0, a.selected-oneBotUnitLimit/2), len(doc.Cues)-oneBotUnitLimit)
		last = first + oneBotUnitLimit
	}
	for i := first; i < last; i++ {
		cue := doc.Cues[i]
		text, ok := listTargetText(cue, track)
		if !ok || len(checked) > 0 && !checked[cue.ID] || len(units) == oneBotUnitLimit {
			continue
		}
		unit := translator.AssistUnit{ID: strconv.Itoa(i + 1), Text: text}
		if track == "translation" {
			unit.Source = subtitle.SourceText(cue)
		}
		units = append(units, unit)
	}
	switch {
	case len(checked) > 0:
		scope = "only the subtitles that the user selected"
	case first > 0 || last < len(doc.Cues):
		scope = "subtitles " + strconv.Itoa(first+1) + " to " + strconv.Itoa(last) + " of " + strconv.Itoa(len(doc.Cues))
	default:
		scope = "all"
	}
	return units, scope
}

func (a *NativeApp) oneBotScopeLabel() string {
	doc := a.activeDocument()
	if n := len(a.checkedSubtitleIDs()); n > 0 {
		return locales.OneBotScopeChecked(n)
	}
	if len(doc.Cues) > oneBotUnitLimit {
		return locales.OneBotScopeWindow(oneBotUnitLimit, len(doc.Cues))
	}
	return locales.OneBotScopeAll(len(doc.Cues))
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

func (a *NativeApp) sendOneBot() {
	b := &a.oneBot
	instruction := strings.TrimSpace(b.input)
	if a.busy || b.thinking || instruction == "" {
		return
	}
	if a.snapshot == nil || len(a.activeDocument().Cues) == 0 || a.showsTranslationProgress() {
		b.err = locales.HintNeedsSubtitles()
		return
	}
	if !a.commitEdit(true) {
		return
	}
	a.commitProviderModelInput()
	prefs := a.settings
	if strings.TrimSpace(prefs.ProviderURL) == "" || strings.TrimSpace(prefs.ProviderModel) == "" {
		b.err = locales.TranslationServiceUnconfigured()
		return
	}
	units, scope := a.oneBotUnits()
	commands := a.oneBotCommands()
	request := translator.AssistRequest{Instruction: instruction, Track: a.textTarget(a.editRebuiltSource), Scope: scope, Units: units, History: b.turns}
	for _, cmd := range commands {
		request.Commands = append(request.Commands, translator.AssistCommand{ID: cmd.ID, Label: cmd.Label})
	}
	if len(request.History) > 4 {
		request.History = request.History[len(request.History)-4:]
	}
	doc, revision := a.activeDocument(), a.snapshot.Revision
	assist := translator.Assist{Phase: translator.Phase{Endpoint: prefs.ProviderURL, API: prefs.ProviderAPI, Model: prefs.ProviderModel}, MaxRequests: int(prefs.MaxRequests)}
	if info := prefs.ModelInfo(); info != nil {
		assist.Phase.MaxOutputTokens = info.MaxOutputTokens
	}
	scopeKey := prefs.CredentialScope()
	b.thinking, b.err, b.plan = true, "", nil
	a.run(locales.OneBotTitle(), func(ctx context.Context) (func(), error) {
		key, err := security.ReadKey(scopeKey)
		if err == nil {
			assist.Phase.Key = key
			assist.Client, err = prefs.NetworkProxy.HTTPClient(0)
		}
		var plan translator.AssistPlan
		if err == nil {
			plan, err = assist.Plan(ctx, request)
		}
		return func() {
			b.thinking = false
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					b.err = err.Error()
				}
				return
			}
			b.input = ""
			b.turns = append(b.turns, translator.AssistTurn{Instruction: instruction, Reply: plan.Reply})
			b.plan = oneBotPlanFrom(plan, request.Track, doc, revision, commands)
			b.scroll.Y = 1e9
		}, nil
	})
}

// oneBotPlanFrom turns a validated plan into edits of one text layer.
// Replacements run first on every line; an explicit edit of a line wins.
func oneBotPlanFrom(plan translator.AssistPlan, track string, doc subtitle.Document, revision int64, commands []paletteCommand) *oneBotPlan {
	out := &oneBotPlan{reply: plan.Reply, track: track, doc: doc, revision: revision}
	out.usage = locales.OneBotUsage(plan.Requests, plan.InputTokens, plan.OutputTokens)
	edited := map[int]string{}
	for _, e := range plan.Edits {
		if n, err := strconv.Atoi(e.ID); err == nil {
			edited[n-1] = e.Text
		}
	}
	for i, cue := range doc.Cues {
		text, ok := listTargetText(cue, track)
		if !ok {
			continue
		}
		value := text
		for _, r := range plan.Replacements {
			value, _ = subtitle.NewLiteralFinder(r.Find, r.MatchCase).ReplaceAll(value, r.Replace)
		}
		if e, ok := edited[i]; ok {
			value = e
		}
		if value == text || strings.TrimSpace(value) == "" {
			continue
		}
		out.edits = append(out.edits, project.Edit{ID: cue.ID, Text: value, Track: track, StartMs: cue.StartMs, EndMs: cue.EndMs})
		out.changes = append(out.changes, oneBotChange{Line: i + 1, Before: text, After: value})
	}
	for _, cmd := range commands {
		if cmd.ID == plan.Command {
			out.command = &cmd
			break
		}
	}
	return out
}

func (a *NativeApp) applyOneBot() {
	b := &a.oneBot
	plan := b.plan
	if a.busy || plan == nil || len(plan.edits) == 0 || a.snapshot == nil || !a.commitEdit(true) {
		return
	}
	work := a.listTextEditWorkFor(plan.doc, plan.revision, plan.edits)
	count := len(plan.edits)
	a.runTimed(timingSubtitle, false, locales.OneBotTitle(), func(ctx context.Context) (func(), error) {
		apply, err := work(ctx)
		return func() {
			if err != nil {
				b.err = err.Error()
				return
			}
			if apply != nil {
				apply()
			}
			b.plan.edits, b.plan.changes = nil, nil
			a.status = locales.OneBotApplied(count)
			a.notifyProjectUndo(a.status)
		}, nil
	})
}

func (a *NativeApp) runOneBotCommand() {
	b := &a.oneBot
	if a.busy || b.plan == nil || b.plan.command == nil {
		return
	}
	run := b.plan.command.Run
	b.plan.command = nil
	b.open = false
	run()
}

func (a *NativeApp) oneBotView(c *ui.Context) {
	b := &a.oneBot
	if !b.open {
		return
	}
	look := studioColors(c)
	t := c.Theme()
	submitted := false
	fixedDialog(c, &b.open, locales.OneBotTitle(), 680, 560, func() {
		ui.Column(c).Fill().Gap(em(c, 12)).Children(func() {
			ui.Row(c).Gap(em(c, 8)).Wrap().AlignItems(ui.Center).Shrink(0).Children(func() {
				metaPill(c, a.textTargetLabel(a.editRebuiltSource), pillViolet)
				metaPill(c, a.oneBotScopeLabel(), pillNeutral)
				if model := strings.TrimSpace(a.settings.ProviderModel); model != "" {
					metaPill(c, model, pillNeutral).Tooltip(model)
				}
				ui.Spacer(c)
				infoHint(c, locales.OneBotHint())
			})
			ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&b.scroll).Background(look.well).Radius(em(c, 8)).Children(func() {
				ui.Column(c).Padding(em(c, 12), em(c, 12)+scrollbarLane(c), em(c, 12), em(c, 12)).Gap(em(c, 16)).Children(func() {
					if len(b.turns) == 0 && !b.thinking {
						ui.Column(c).Gap(em(c, 8)).Children(func() {
							muted(c, locales.OneBotEmpty())
							for _, example := range []string{locales.OneBotExampleFillers(), locales.OneBotExampleName(), locales.OneBotExampleShorten()} {
								lobeQuietButton(c, example).AlignSelf(ui.Start).Disabled(a.busy).OnClick(func() { b.input = example })
							}
						})
					}
					for i, turn := range b.turns {
						ui.Column(c.Key(i)).Gap(em(c, 6)).Children(func() {
							ui.Text(c, turn.Instruction).FontWeight(600).Wrap()
							if turn.Reply != "" {
								ui.Text(c, turn.Reply).TextColor(t.TextMuted).Wrap()
							}
						})
					}
					if b.thinking {
						muted(c, locales.OneBotThinking())
					}
					if p := b.plan; p != nil {
						a.oneBotPlanView(c, p)
					}
				})
			})
			if b.err != "" {
				ui.Text(c, b.err).TextColor(t.Danger).Wrap().Shrink(0)
			}
			lobeTextArea(c, &b.input).Height(em(c, 72)).Shrink(0).Label(locales.OneBotInput()).Placeholder(locales.OneBotInput()).AutoFocus().Disabled(a.busy)
			submitted = c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyEnter)
		})
	}, func() {
		if p := b.plan; p != nil && p.usage != "" {
			muted(c, p.usage).FontSize(em(c, captionSize)).Shrink(0)
		}
		ui.Spacer(c)
		hasPlan := b.plan != nil && len(b.plan.edits) > 0
		lobeButton(c, locales.OneBotDiscard()).Disabled(a.busy || !hasPlan).OnClick(func() { b.plan = nil })
		lobeButton(c, locales.OneBotSend()).Tooltip(tooltipWithShortcut(locales.OneBotSend(), "Ctrl+Enter")).Disabled(a.busy || strings.TrimSpace(b.input) == "").OnClick(a.sendOneBot)
		stylePrimaryDisabled(c, lobePrimaryButton(c, locales.OneBotApply()), a.busy || !hasPlan).OnClick(a.applyOneBot)
	})
	if submitted {
		a.sendOneBot()
	}
}

func (a *NativeApp) oneBotPlanView(c *ui.Context, p *oneBotPlan) {
	t := c.Theme()
	ui.Column(c).Gap(em(c, 8)).Children(func() {
		if len(p.changes) > 0 {
			ui.Text(c, locales.OneBotChanges(len(p.changes))).FontWeight(600)
		}
		for i, change := range p.changes {
			if i == 100 {
				muted(c, locales.OneBotMoreChanges(len(p.changes)-100))
				break
			}
			ui.Row(c.Key(change.Line)).Gap(em(c, 10)).AlignItems(ui.Start).Children(func() {
				ui.Text(c, strconv.Itoa(change.Line)).Font(monoFont).FontFeatures("tnum").FontSize(em(c, captionSize)).TextColor(t.TextMuted).Width(em(c, 36)).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 2)).Children(func() {
					ui.Text(c, change.Before).TextColor(t.TextMuted).Strikethrough().Wrap()
					ui.Text(c, change.After).Wrap()
				})
			})
		}
		if p.command != nil {
			lobeButton(c, locales.OneBotRunCommand(p.command.Label)).AlignSelf(ui.Start).Disabled(a.busy || p.command.Disabled).OnClick(a.runOneBotCommand)
		}
	})
}
