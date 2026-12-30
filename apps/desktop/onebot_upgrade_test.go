package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/onebot"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/weftbase/weft"
	"github.com/weftbase/weft/wefttest"
)

func TestOneBotHistoryRestartSearchAndResume(t *testing.T) {
	a := nativeForTest(t)
	b := &a.oneBot
	b.entries = []oneBotEntry{{user: true, text: "Check the intro"}}
	b.input = "草稿"
	b.mode = "plan"
	b.runMode = "plan"
	b.mentions = []oneBotMention{{Kind: "track", ID: "original", Label: "原文"}}
	a.enqueueOneBotMessage("later", b.mentions, false)
	b.mode = "full"
	if mode, auto := b.queued[0].permissions(b.mode, true); mode != "plan" || auto {
		t.Fatal("queued task gained permissions")
	}
	b.mode = "plan"
	b.changes.commands = []string{"translate"}
	m := wefttest.Script(wefttest.SayThenFail("请核对 Marseille 的译名", errors.New("stream cut")))
	res, err := a.runOneBot(t.Context(), m, onebot.Config{}, "", nil, nil, "Check the intro")
	a.finishOneBot(nil, "Check the intro", res, err)
	if err == nil || !b.resumable || b.historyError != "" {
		t.Fatalf("result %v history %s", err, b.historyError)
	}
	id := b.activeSession
	a.loadOneBotHistory()
	if len(b.sessions) != 1 {
		t.Fatal("loading the history duplicated the current session")
	}
	a.togglePinOneBotSession(id)
	a.renameOneBotSession(id, "术语")
	other := nativeForTest(t)
	other.dataRoot = a.dataRoot
	other.loadOneBotHistory()
	if len(other.oneBot.sessions) != 1 {
		t.Fatalf("saved sessions: %v %v", other.oneBot.sessions, other.oneBot.err)
	}
	s := other.oneBot.sessions[0]
	if !s.pinned || !s.customTitle || !matchAllQueryTerms(s.searchText, "术语 译名 marseille") || matchAllQueryTerms(s.searchText, "Paris 译名") || !strings.Contains(extractHistoryMatchSnippet(s.searchText, "marseille"), "Marseille") {
		t.Fatalf("search %q", s.searchText)
	}
	other.switchOneBotSession(id)
	b = &other.oneBot
	if len(b.entries) != 2 || !b.resumable || b.input != "草稿" || len(b.mentions) != 1 || len(b.queued) != 1 || !b.queued[0].Restored || b.queued[0].Mode != "plan" || b.queued[0].AutoApply || len(b.changes.commands) > 0 || len(b.history) != 2 || b.history[1].Text() != b.entries[1].text {
		t.Fatalf("reopen %+v", b)
	}
	b.mode = "full"
	b.onSendForTest = func(prompt string, mentions []oneBotMention) {
		if !strings.Contains(prompt, "Continue") {
			t.Errorf("unexpected retry: %s", prompt)
		}
	}
	other.continueOneBot()
	b.onSendForTest = nil
	b.running = true
	other.showOneBotEvent(onebot.Event{Text: "，已完成"})
	other.finishOneBot(b.history, "continue", onebot.Result{Messages: append(b.history, weft.User("continue"), weft.Assistant("，已完成"))}, nil)
	if len(b.entries) != 2 || !strings.HasSuffix(b.entries[1].text, "译名，已完成") || b.resumable || len(b.queued) != 1 || b.input != "草稿" {
		t.Fatalf("continuation or failed queue dispatch lost work: %+v", b)
	}
	var sent []string
	restoredID := b.queued[0].ID
	b.onSendForTest = func(prompt string, _ []oneBotMention) { sent = append(sent, prompt) }
	b.running = true
	other.enqueueOneBotMessage("new follow-up", nil, false)
	other.finishOneBot(b.history, "current", onebot.Result{}, nil)
	if len(sent) != 1 || sent[0] != "new follow-up" || len(b.queued) != 1 || !b.queued[0].Restored {
		t.Errorf("restored messages blocked a new follow-up: sent=%v queue=%+v", sent, b.queued)
	}
	sent = nil
	b.running = true
	other.sendQueuedOneBotNow(restoredID)
	other.finishOneBot(b.history, "current", onebot.Result{}, context.Canceled)
	if len(sent) != 1 || sent[0] != "later" || len(b.queued) != 0 {
		t.Errorf("explicit send did not dispatch the selected message: %v", sent)
	}
	b.onSendForTest = nil
	other.settings.OneBotAutoApply = true
	other.enqueueOneBotMessage("held", nil, false)
	other.newOneBotConversation()
	other.switchOneBotSession(id)
	if len(b.queued) != 1 || !b.queued[0].Restored || b.queued[0].AutoApply {
		t.Fatalf("reopening without restarting must also hold old messages: %+v", b.queued)
	}
	b.input = "/clear"
	other.sendOneBot()
	if b.input != "" {
		t.Fatal("local command not consumed")
	}
	if len(b.entries) != 2 || len(b.history) != 0 {
		t.Fatal("clearing context changed the transcript")
	}
	b.input = "/new"
	other.sendOneBot()
	if b.input != "" || len(b.queued) != 0 || len(b.mentions) != 0 {
		t.Fatal("new session inherited a draft")
	}
	other.deleteOneBotSession(id, func(string) error { return errors.New("cannot recycle") })
	if len(b.sessions) != 1 || !strings.Contains(b.err, "cannot recycle") {
		t.Fatal("failed file move removed history")
	}
	dir := t.TempDir()
	other.clearOneBotHistory(func(path string) error { return os.Rename(path, filepath.Join(dir, filepath.Base(path))) })
	reopened := &NativeApp{dataRoot: other.dataRoot}
	reopened.loadOneBotHistory()
	if len(reopened.oneBot.sessions) != 0 {
		t.Fatal("history returned after clearing")
	}
}

func TestOneBotFourDocksAndAssistant(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			for _, pos := range []string{"left", "top", "bottom", "right"} {
				a := nativeForTest(t)
				a.settings.OneBotOpen = true
				a.settings.OneBotWidth, a.settings.OneBotHeight = 360, 300
				a.settings.OneBotAssistants = []settings.OneBotAssistant{{ID: "editor", Name: "校对助手", Prompt: "Check terminology"}}
				a.settings.OneBotRole = "editor"
				a.oneBot.input = "未发送"
				a.oneBot.entries = []oneBotEntry{{user: true, text: "intro"}, {text: "检查译名"}}
				a.setOneBotPosition(pos)
				tt := newViewTester(t, a.view, 1360, 768)
				tt.SetDark(lang == "zh-Hans")
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				for range 3 {
					tt.Frame()
				}
				input, found := tt.Find(locales.OneBotInput())
				if !found || input.H <= 0 || input.W < 200 || input.X < 8 || input.X+input.W > 1352 || input.Y < 54 || input.Y+input.H > 724 {
					t.Errorf("%s %s input bounds %+v", lang, pos, input)
				}
				if pos == "left" && input.X > 360 || pos == "right" && input.X < 990 || pos == "top" && input.Y > 360 || pos == "bottom" && input.Y < 410 {
					t.Errorf("wrong dock %s: %+v", pos, input)
				}
				if a.oneBot.input != "未发送" || len(a.oneBot.entries) != 2 || a.oneBotRole() == nil || a.oneBotRole().Prompt != "Check terminology" {
					t.Fatal("dock moved state")
				}
				captureRedesign(t, tt, "dock-"+lang+"-"+pos)
				handle, ok := tt.Find(locales.OneBotResizeInput())
				if !ok {
					t.Fatalf("%s: missing input resize handle", pos)
				}
				// The handle shares the straight top border. Compare its middle
				// with the plain border to catch a visible grip even at rest.
				checkGrip := func(visible bool) {
					t.Helper()
					r, _ := tt.Find(locales.OneBotResizeInput())
					img := tt.Image()
					x, y := int(r.Center().X), int(r.Center().Y)
					if shown := img.RGBAAt(x, y) != img.RGBAAt(x+32, y); shown != visible {
						t.Fatalf("%s %s: grip visible=%v, want %v at %v", lang, pos, shown, visible, r)
					}
				}
				checkGrip(false)
				if gap := input.Y - handle.Center().Y; gap < 8 || gap > 10 || handle.X < input.X-1 || handle.X+handle.W > input.X+input.W+1 {
					t.Fatalf("%s: grip %v not aligned with input top border %v", pos, handle, input)
				}
				edge := ui.Point{X: input.X + 20, Y: input.Y - 9}
				tt.MoveTo(ui.Point{X: edge.X, Y: edge.Y - 8})
				checkGrip(false)
				tt.MoveTo(edge)
				checkGrip(true)
				if hovered, _ := tt.Find(locales.OneBotInput()); hovered != input {
					t.Fatalf("%s: hover moved input from %v to %v", pos, input, hovered)
				}
				captureRedesign(t, tt, "grip-hover-"+lang+"-"+pos)
				tt.MoveTo(input.Center())
				checkGrip(false)
				p := handle.Center()
				tt.Press(p, 0)
				leaveEdge := pos == "left" || pos == "right"
				if leaveEdge {
					p.X = handle.X - 12
				}
				p.Y -= 32
				tt.MoveTo(p)
				checkGrip(true)
				dragged, _ := tt.Find(locales.OneBotInput())
				if dragged.H < input.H+31 || dragged.H > input.H+33 {
					t.Fatalf("%s: height while dragging %.1f -> %.1f", pos, input.H, dragged.H)
				}
				tt.Release(p)
				tt.Advance(500 * time.Millisecond)
				tt.Frame()
				checkGrip(!leaveEdge)
				saved, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
				if err != nil || saved.OneBotInputHeight <= 0 || saved.OneBotInputHeight != a.settings.OneBotInputHeight {
					t.Fatalf("%s: drag height not saved: %v, %.1f", pos, err, saved.OneBotInputHeight)
				}
				afterGrip, _ := tt.Find(locales.OneBotResizeInput())
				p.X = handle.Center().X
				tt.ClickAt(p)
				tt.PressButton(p, 0, 2)
				tt.Release(p)
				tt.Frame()
				restored, _ := tt.Find(locales.OneBotInput())
				if restored.H != input.H || a.settings.OneBotInputHeight != 0 || a.oneBot.input != "未发送" {
					t.Fatalf("%s: double click at %v, grip %v: height %.2f -> %.2f, saved %.2f, draft %q", pos, p, afterGrip, input.H, restored.H, a.settings.OneBotInputHeight, a.oneBot.input)
				}
				if pos == "top" {
					if err := tt.Click(locales.OneBotSessionTools()); err != nil {
						t.Error(err)
						continue
					}
					for range 3 {
						tt.Frame()
					}
					if err := tt.Click(locales.OneBotDockLeft()); err != nil {
						t.Error(err)
						continue
					}
					tt.Frame()
					if a.oneBotPosition() != "left" || a.settings.OneBotWidth != 360 || a.settings.OneBotHeight != 300 {
						t.Fatal("header failed to change dock")
					}
					loaded, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
					if err != nil || loaded.OneBotPosition != "left" || len(loaded.OneBotAssistants) != 1 {
						t.Fatalf("preferences did not survive: %v %v", err, loaded.OneBotPosition)
					}
				}
			}
		})
	}
}

func TestOneBotClarificationAndCompactLayout(t *testing.T) {
	q := oneBotQuestion{Title: "方向", Groups: []oneBotChoiceGroup{{Label: "Style", Options: []oneBotChoiceOption{{Label: "Formal"}, {Label: "Casual"}}}}}
	a := nativeForTest(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := a.askOneBotQuestion(ctx, q); !errors.Is(err, context.DeadlineExceeded) || a.oneBot.question != nil {
		t.Fatalf("question did not cancel: %v", err)
	}
	p := &oneBotPendingQuestion{card: prepareOneBotCard(oneBotChoiceCard{Title: q.Title, Groups: q.Groups}), replyCh: make(chan string, 1), custom: "Keep names"}
	a.oneBot.question = p
	a.oneBot.running = true
	a.oneBot.input = "second request"
	a.oneBot.mode = "plan"
	a.oneBot.inputHeight = 80
	a.settings.Providers = []settings.Provider{{ID: "local", Models: []translator.ModelInfo{{ID: "chat", ReasoningEfforts: []string{"high", "xhigh"}}}}}
	a.settings.OneBotProvider, a.settings.OneBotModel = "local", "chat"
	a.settings.OneBotThinking = "medium"
	if a.effectiveOneBotThinking() != "" || len(a.oneBotThinkingOptions()) != 3 {
		t.Fatal("guessed a reasoning level")
	}
	a.settings.OneBotThinking = "high"
	if a.effectiveOneBotThinking() != "high" {
		t.Fatal("advertised effort not selected")
	}
	a.settings.OneBotWidth = 300
	tt := settled(t, func() { applyStudioTheme(); a.oneBotPanel(studioColors()) }, 300, 760)
	captureRedesign(t, tt, "question-narrow")
	for _, label := range []string{locales.OneBotStop(), locales.OneBotInput(), locales.OneBotCustomAnswer()} {
		r, ok := tt.Find(label)
		if !ok || r.X < 4 || r.X+r.W > 296 || r.Y < 0 || r.Y+r.H > 760 || r.W < 12 {
			t.Errorf("%s bounds %+v", label, r)
		}
	}
	if err := tt.Click("Casual"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.OneBotChoiceConfirm()); err != nil {
		t.Fatal(err)
	}
	select {
	case answer := <-p.replyCh:
		if !strings.Contains(answer, "Casual") || !strings.Contains(answer, "Keep names") || len(a.oneBot.queued) != 0 {
			t.Fatalf("wrong reply: %s", answer)
		}
	default:
		t.Fatal("question not answered inline")
	}
	for _, pos := range []string{"top", "bottom"} {
		a := nativeForTest(t)
		a.settings.OneBotOpen = true
		a.settings.OneBotPosition = pos
		a.settings.OneBotHeight = 244
		a.oneBot.inputHeight = 300
		a.oneBot.err = locales.OneBotLengthLimit()
		a.oneBot.resumable = true
		a.oneBot.queued = []oneBotQueuedMessage{{ID: "q", Text: "test"}}
		a.oneBot.mentionOpen = true
		tt := settled(t, a.view, 1280, 720)
		captureRedesign(t, tt, fmt.Sprintf("short-%s", pos))
		r, ok := tt.Find(locales.OneBotInput())
		if !ok || r.W < 160 || r.Y < 54 || r.Y+r.H > 676 || pos == "bottom" && r.Y < 430 {
			t.Errorf("%s short input %+v", pos, r)
		}
	}
}
