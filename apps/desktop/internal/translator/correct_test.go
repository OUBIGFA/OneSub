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
	if len(requests) != 1 || requests[0].System != CorrectionPrompt || requests[0].Format == "" {
		t.Fatalf("unexpected requests %+v", requests)
	}
	// A retried file corrects the same text again from the cache.
	cached := Correction{Phase: Phase{Endpoint: config.Endpoint, Model: config.Model, Key: config.Key}, Language: "zh", Client: config.Client, MaxRequests: 10, CacheDir: t.TempDir()}
	for range 2 {
		if again, err := Correct(context.Background(), cached, doc); err != nil || again[0] != "我们在这里见面" {
			t.Fatal("a cached correction changed", again, err)
		}
	}
	if len(f.seen()) != 2 {
		t.Fatal("the same correction was paid for twice", len(f.seen()))
	}
	body := requests[0].Messages[0].Content
	if strings.Contains(body, "900") || strings.Contains(body, "Locked") || strings.Contains(body, "StartMs") {
		t.Fatal("the request carried timing or a locked cue", body)
	}
}
