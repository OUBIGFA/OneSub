package translator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

func TestCorrectSendsOnlyTextAndKeepsPlausibleFixes(t *testing.T) {
	f, config := serve(t, func(s seen, _ int) (string, string, int) {
		var payload correctionPayload
		json.Unmarshal([]byte(s.Messages[0].Content), &payload)
		answer := map[string]string{}
		for _, u := range payload.Units {
			switch {
			case strings.Contains(u.Text, "再这里"):
				answer[u.ID] = strings.Replace(u.Text, "再这里", "在这里", 1)
			case strings.Contains(u.Text, "<i>"):
				answer[u.ID] = "Lost its tags"
			case strings.Contains(u.Text, "short"):
				answer[u.ID] = "A completely different and much longer subtitle written by the model"
			default:
				answer[u.ID] = u.Text
			}
		}
		raw, _ := json.Marshal(answer)
		return string(raw), "stop", 0
	})
	doc := subtitle.Document{Cues: []subtitle.Cue{
		{ID: "a", StartMs: 0, EndMs: 900, Text: "我们再这里见面"},
		{ID: "b", StartMs: 1000, EndMs: 2000, Text: "<i>Keep tags</i>"},
		{ID: "c", StartMs: 2000, EndMs: 3000, Text: "short"},
		{ID: "d", StartMs: 3000, EndMs: 4000, Text: "Locked 再这里", TextLocked: true},
		{ID: "e", StartMs: 4000, EndMs: 5000, Text: "Unchanged"},
	}}
	got, err := Correct(context.Background(), Correction{Phase: Phase{Endpoint: config.Endpoint, Model: config.Model, Key: config.Key}, Language: "zh", Client: config.Client, MaxRequests: 10}, doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "我们在这里见面" {
		t.Fatalf("corrections = %v", got)
	}
	requests := f.seen()
	// Round 0 sends all editable units; round 1 retries the two rejected units
	// with explicit problem feedback and still discards persistently invalid replies.
	if len(requests) != 2 || requests[0].System != CorrectionPrompt || requests[0].Format == "" {
		t.Fatalf("unexpected requests %+v", requests)
	}
	// A retried file corrects the same text again from the cache.
	cached := Correction{Phase: Phase{Endpoint: config.Endpoint, Model: config.Model, Key: config.Key}, Language: "zh", Client: config.Client, MaxRequests: 10, CacheDir: t.TempDir()}
	for range 2 {
		if again, err := Correct(context.Background(), cached, doc); err != nil || again[0] != "我们在这里见面" {
			t.Fatal("a cached correction changed", again, err)
		}
	}
	if len(f.seen()) != 4 {
		t.Fatal("the same correction was paid for twice", len(f.seen()))
	}
	body := requests[0].Messages[0].Content
	if strings.Contains(body, "900") || strings.Contains(body, "Locked") || strings.Contains(body, "StartMs") {
		t.Fatal("the request carried timing or a locked cue", body)
	}
}

func TestCorrectCustomPromptContextRecoveryAndCacheSeparation(t *testing.T) {
	custom := "张四之类的读音或者名词正确的应该都是「章事」"
	var seenPayloads []correctionPayload
	f, config := serve(t, func(s seen, attempt int) (string, string, int) {
		var payload correctionPayload
		if err := json.Unmarshal([]byte(s.Messages[0].Content), &payload); err != nil {
			t.Fatalf("bad payload: %v", err)
		}
		seenPayloads = append(seenPayloads, payload)
		// First request drops markup on unit 2 and omits unit 3 (truncated) to
		// exercise feedback-guided retry and split recovery.
		if attempt == 1 {
			answer := map[string]string{
				"1": "今天聊一聊章事的最新进展",
				"2": "这是Claude Code", // dropped <i> tag on first try
			}
			raw, _ := json.Marshal(answer)
			return string(raw), "length", 0
		}
		// Retry fixes unit 2 with tags intact and returns unit 3 as wrapped object.
		answer := map[string]any{}
		for _, u := range payload.Units {
			switch u.ID {
			case "1":
				answer[u.ID] = "今天聊一聊章事的最新进展"
			case "2":
				answer[u.ID] = "<i>这是Claude Code</i>"
			case "3":
				answer["#3"] = map[string]string{"corrected": "章事也提到了Kubernetes"}
			case "4":
				answer[u.ID] = "这就是章事的结论。"
			}
		}
		raw, _ := json.Marshal(answer)
		return string(raw), "stop", 0
	})
	doc := subtitle.Document{Cues: []subtitle.Cue{
		{ID: "a", Text: "今天聊一聊张四的最新进展", Speaker: &subtitle.SpeakerAssignment{IDs: []string{"spk-1"}, Status: "confirmed"}},
		{ID: "b", Text: "<i>这是开老的</i>"},
		{ID: "c", Text: "张司也提到了酷伯内提斯"},
		{ID: "d", Text: "这就是张思的结论。"},
	}}
	cacheDir := t.TempDir()
	got, err := Correct(context.Background(), Correction{
		Phase:        Phase{Endpoint: config.Endpoint, Model: config.Model, Key: config.Key},
		Language:     "zh",
		CustomPrompt: custom,
		BatchSize:    3,
		Concurrency:  1,
		Client:       config.Client,
		MaxRequests:  10,
		CacheDir:     cacheDir,
	}, doc)
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != "今天聊一聊章事的最新进展" || got[1] != "<i>这是Claude Code</i>" || got[2] != "章事也提到了Kubernetes" || got[3] != "这就是章事的结论。" {
		t.Fatalf("unexpected corrections = %#v", got)
	}
	reqs := f.seen()
	if len(reqs) < 3 {
		t.Fatalf("expected retry + second batch requests, got %d", len(reqs))
	}
	if !strings.Contains(reqs[0].System, CorrectionPrompt) || !strings.Contains(reqs[0].System, custom) {
		t.Fatalf("system prompt did not combine built-in and custom rules: %q", reqs[0].System)
	}
	if len(seenPayloads[0].ContextAfter) != 1 || seenPayloads[0].ContextAfter[0].ID != "4" {
		t.Fatalf("first batch missing contextAfter: %+v", seenPayloads[0].ContextAfter)
	}
	if len(seenPayloads[1].PreviousProblems) == 0 {
		t.Fatalf("retry payload did not carry previousProblems: %+v", seenPayloads[1])
	}
	lastPayload := seenPayloads[len(seenPayloads)-1]
	if len(lastPayload.ContextBefore) == 0 {
		t.Fatalf("second batch missing contextBefore: %+v", lastPayload)
	}
	// Changing CustomPrompt must miss the previous cache and issue new requests.
	beforeCount := len(f.seen())
	_, err = Correct(context.Background(), Correction{
		Phase:        Phase{Endpoint: config.Endpoint, Model: config.Model, Key: config.Key},
		Language:     "zh",
		CustomPrompt: "张四应写作「章氏」",
		BatchSize:    3,
		Concurrency:  1,
		Client:       config.Client,
		MaxRequests:  10,
		CacheDir:     cacheDir,
	}, doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.seen()) == beforeCount {
		t.Fatal("changing custom prompt reused stale correction cache")
	}
}

func TestCorrectRejectsUnparseableReplyWithoutCachingFailure(t *testing.T) {
	f, config := serve(t, func(_ seen, attempt int) (string, string, int) {
		if attempt <= 2 {
			return "Sorry, I cannot output JSON right now.", "stop", 0
		}
		return `{"corrections":{"1":"我们在这里见面"}}`, "stop", 0
	})
	doc := subtitle.Document{Cues: []subtitle.Cue{{ID: "a", Text: "我们再这里见面"}}}
	cacheDir := t.TempDir()
	cfg := Correction{Phase: Phase{Endpoint: config.Endpoint, Model: config.Model, Key: config.Key}, Language: "zh", Client: config.Client, MaxRequests: 10, CacheDir: cacheDir}
	if _, err := Correct(context.Background(), cfg, doc); err == nil {
		t.Fatal("expected unparseable reply to return an error instead of silently caching empty result")
	}
	// A subsequent run must not hit a poisoned cache and should parse the wrapped JSON.
	got, err := Correct(context.Background(), cfg, doc)
	if err != nil || got[0] != "我们在这里见面" {
		t.Fatalf("expected recovery on next run, got=%v err=%v calls=%d", got, err, len(f.seen()))
	}
}
