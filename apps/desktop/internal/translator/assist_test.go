package translator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// OneBot sends the instruction and only the listed units, and asks once
// more with the problems when the first plan is invalid.
func TestAssistCorrectsAnInvalidPlanOnce(t *testing.T) {
	f, config := serve(t, func(s seen, n int) (string, string, int) {
		if n == 1 {
			return `{"reply":"done","edits":[{"id":"9","text":"x"},{"id":"1","text":"<i>Hi</i>"}],"replacements":[],"command":"delete-everything"}`, "stop", 0
		}
		return `{"reply":"Removed the filler","edits":[{"id":"1","text":"<i>Hello</i>"}],"replacements":[{"find":"Zhang Wey","replace":"Zhang Wei","matchCase":true}],"command":""}`, "stop", 0
	})
	request := AssistRequest{Instruction: "remove um", Track: "original", Scope: "all",
		Units:    []AssistUnit{{ID: "1", Text: "<i>Um, hello</i>"}, {ID: "2", Text: "Zhang Wey"}},
		Commands: []AssistCommand{{ID: "save", Label: "Save"}}}
	plan, err := Assist{Phase: Phase{Endpoint: config.Endpoint, Model: config.Model, Key: config.Key}, Client: config.Client, MaxRequests: 5}.Plan(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Reply != "Removed the filler" || len(plan.Edits) != 1 || plan.Edits[0].Text != "<i>Hello</i>" || len(plan.Replacements) != 1 || plan.Requests != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	requests := f.seen()
	if len(requests) != 2 || requests[0].System != AssistPrompt || requests[0].Format == "" {
		t.Fatalf("unexpected requests %+v", requests)
	}
	var sent AssistRequest
	if err := json.Unmarshal([]byte(requests[0].Messages[0].Content), &sent); err != nil || sent.Instruction != "remove um" || len(sent.Units) != 2 {
		t.Fatal("the request did not carry the instruction and units", err)
	}
	correction := requests[1].Messages[len(requests[1].Messages)-1].Content
	for _, problem := range []string{`edit id "9" is not in units`, `command "delete-everything" is not in commands`} {
		if !strings.Contains(correction, problem) {
			t.Fatalf("correction lacks %q: %s", problem, correction)
		}
	}
}

func TestAssistRefusesAPlanThatStaysInvalid(t *testing.T) {
	_, config := serve(t, func(s seen, n int) (string, string, int) {
		return `{"reply":"","edits":[{"id":"1","text":""}],"replacements":[],"command":""}`, "stop", 0
	})
	_, err := Assist{Phase: Phase{Endpoint: config.Endpoint, Model: config.Model, Key: config.Key}, Client: config.Client, MaxRequests: 5}.Plan(context.Background(), AssistRequest{Instruction: "x", Units: []AssistUnit{{ID: "1", Text: "a"}}})
	if err == nil || !strings.Contains(err.Error(), `edit "1" has no text`) {
		t.Fatal("an invalid plan was accepted", err)
	}
}
