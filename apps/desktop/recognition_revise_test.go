package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

// Correction and the shared text options change words only: timing, order
// and count stay, and the word sidecar still matches every changed cue.
func TestRecognitionRevisionKeepsTimingAndEvidence(t *testing.T) {
	var seenSystem string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		for _, m := range body.Messages {
			if m.Role == "system" {
				seenSystem = m.Content
			}
		}
		var payload struct{ Units []struct{ ID, Text string } }
		json.Unmarshal([]byte(body.Messages[len(body.Messages)-1].Content), &payload)
		answer := map[string]string{}
		for _, u := range payload.Units {
			answer[u.ID] = strings.Replace(u.Text, "再这里", "在这里", 1)
		}
		raw, _ := json.Marshal(answer)
		content, _ := json.Marshal(string(raw))
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", content)
	}))
	defer server.Close()
	words := []subtitle.Word{{Text: "我们", StartMs: 0, EndMs: 300}, {Text: "再这里,", StartMs: 300, EndMs: 900}, {Text: "OK.", StartMs: 1000, EndMs: 1500}}
	evidence, err := subtitle.MarshalOneAsrWords(words)
	if err != nil {
		t.Fatal(err)
	}
	doc, _, err := subtitle.AttachOneAsrWords(subtitle.Document{Format: "srt", Cues: []subtitle.Cue{{ID: "a", StartMs: 0, EndMs: 900, Text: "我们再这里,"}, {ID: "b", StartMs: 1000, EndMs: 1500, Text: "OK."}}}, evidence)
	if err != nil {
		t.Fatal(err)
	}
	prefs := settings.Default()
	prefs.Providers = []settings.Provider{{ID: "local", URL: server.URL + "/v1", API: "chat-completions"}}
	prefs.CorrectRecognition, prefs.CorrectionProvider, prefs.CorrectionModel = true, "local", "fixer"
	prefs.CorrectionPrompt = "张四之类的读音或者名词正确的应该都是「章事」"
	prefs.StripPunctuation = false
	result := recognitionResult{Document: doc, Words: evidence}
	if err = (toolset{}).reviseRecognition(t.Context(), prefs, &result, func(recognitionStep) {}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seenSystem, prefs.CorrectionPrompt) {
		t.Fatalf("custom correction prompt did not reach model system prompt: %q (warning=%q corrected=%d)", seenSystem, result.Warning, result.Corrected)
	}
	got := result.Document.Cues
	if result.Corrected != 1 || result.Warning != "" || got[0].Text != "我们在这里，" || got[1].Text != "OK," {
		t.Fatalf("revised = %q %q, corrected %d, warning %q", got[0].Text, got[1].Text, result.Corrected, result.Warning)
	}
	if got[0].StartMs != 0 || got[0].EndMs != 900 || got[1].StartMs != 1000 || len(got) != 2 {
		t.Fatal("revision changed timing or cue count", got)
	}
	again, warnings, err := subtitle.AttachOneAsrWords(subtitle.Document{Format: "srt", Cues: []subtitle.Cue{{ID: "a", StartMs: 0, EndMs: 900, Text: got[0].Text}, {ID: "b", StartMs: 1000, EndMs: 1500, Text: got[1].Text}}}, result.Words)
	if err != nil || len(warnings) != 0 || len(again.Cues[0].Words) != 2 {
		t.Fatal("the word sidecar no longer matches the revised text", err, warnings, again.Cues[0].Words)
	}

	prefs.CorrectionModel = ""
	if err = (toolset{}).reviseRecognition(t.Context(), prefs, &recognitionResult{Document: doc}, func(recognitionStep) {}); err == nil {
		t.Fatal("an unfinished correction choice was ignored")
	}
}
