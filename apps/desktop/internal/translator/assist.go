package translator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// AssistPrompt is the built-in instruction of OneBot, the in-app assistant.
// It follows ASD-STE100: one instruction in each sentence, active voice and
// common words. The assistant only proposes a plan; the app shows it and the
// user applies or discards it.
const AssistPrompt = `You are OneBot, the assistant inside OneSub, a subtitle editor. You change subtitle text as the user asks.

The input is a JSON object:
- "instruction" is the request of the user.
- "track" is the subtitle text that you change: "original", "source" or "translation".
- "units" is a list of subtitles. Each unit has an "id" and a "text". A unit can also have a "source", which is the original text of a translation. Do not change "source".
- "scope" tells you if "units" holds all subtitles or only part of them.
- "commands" is a list of app commands. Each command has an "id" and a "label".
- "history" is a list of earlier requests and your replies in this conversation.

The output is a JSON object:
- "reply" is a short answer to the user, in the language of the instruction. Tell the user what you changed, or why you changed nothing.
- "edits" is a list of changed units. Each edit has the "id" of a unit and its full new "text".
- "replacements" is a list of literal find and replace operations. The app runs them on all subtitles of the track, also on subtitles that are not in "units". Each replacement has "find", "replace" and "matchCase".
- "command" is the id of one command from "commands" that does what the user asks, or "".

Obey these rules:
1. Change only what the instruction asks for. Keep all other text without changes.
2. Put a unit in "edits" only if its text changes. Use only ids from "units".
3. Keep each unit separate. Do not merge units. Do not split units. Do not move text to a different unit.
4. Keep all format marks without changes. Format marks include line breaks and tags such as <i> or {\an8}.
5. Do not add facts. Do not remove facts, unless the instruction tells you to remove words.
6. Use "replacements" for a fixed change of the same words in many subtitles, as a name or a term. Do not also put these subtitles in "edits".
7. If the request needs subtitles that are not in "units", use "replacements" when possible. Otherwise tell the user to select those subtitles.
8. Use "command" only when the user asks for an action of the app, such as translation, export or saving. Use "" in all other cases.
9. If the instruction is not clear, change nothing and ask one question in "reply".
10. Return only the JSON object.`

// AssistUnit is one subtitle the assistant may change.
type AssistUnit struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Source string `json:"source,omitempty"`
}

type AssistCommand struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type AssistTurn struct {
	Instruction string `json:"instruction"`
	Reply       string `json:"reply"`
}

// AssistRequest is one instruction with the context that it needs. Scope is
// "all" or a short description of the part of the track in Units.
type AssistRequest struct {
	Instruction string          `json:"instruction"`
	Track       string          `json:"track"`
	Scope       string          `json:"scope"`
	Units       []AssistUnit    `json:"units"`
	Commands    []AssistCommand `json:"commands,omitempty"`
	History     []AssistTurn    `json:"history,omitempty"`
}

type AssistEdit struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type AssistReplacement struct {
	Find      string `json:"find"`
	Replace   string `json:"replace"`
	MatchCase bool   `json:"matchCase"`
}

// AssistPlan is a proposal. Nothing changes until the app applies it.
type AssistPlan struct {
	Reply        string              `json:"reply"`
	Edits        []AssistEdit        `json:"edits"`
	Replacements []AssistReplacement `json:"replacements"`
	Command      string              `json:"command"`
	// Requests, InputTokens and OutputTokens are this plan's usage.
	Requests, InputTokens, OutputTokens int `json:"-"`
}

// Assist is one OneBot request.
type Assist struct {
	Phase       Phase
	Client      *http.Client
	MaxRequests int
}

var assistSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"reply": map[string]any{"type": "string"},
		"edits": map[string]any{"type": "array", "items": map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"id": map[string]any{"type": "string"}, "text": map[string]any{"type": "string"}},
			"required":             []string{"id", "text"},
			"additionalProperties": false,
		}},
		"replacements": map[string]any{"type": "array", "items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"find": map[string]any{"type": "string"}, "replace": map[string]any{"type": "string"}, "matchCase": map[string]any{"type": "boolean"},
			},
			"required":             []string{"find", "replace", "matchCase"},
			"additionalProperties": false,
		}},
		"command": map[string]any{"type": "string"},
	},
	"required":             []string{"reply", "edits", "replacements", "command"},
	"additionalProperties": false,
}

// Plan asks for a plan, and once more with the problems found when the first
// answer is invalid. A plan that is still invalid is an error: the app never
// applies part of a broken plan.
func (a Assist) Plan(ctx context.Context, r AssistRequest) (AssistPlan, error) {
	base, err := endpoint(a.Phase.Endpoint)
	if err != nil {
		return AssistPlan{}, err
	}
	if strings.TrimSpace(a.Phase.Model) == "" {
		return AssistPlan{}, errors.New(locales.ErrTranslateModel())
	}
	svc := newService(route(base, a.Phase.API), a.Phase.API, a.Phase.Model, a.Phase.Key, a.Client, a.MaxRequests)
	svc.maxOutputTokens = a.Phase.MaxOutputTokens
	req := request{system: AssistPrompt, messages: []message{{"user", marshal(r)}}, schema: assistSchema}
	var plan AssistPlan
	for round := 0; round < 2; round++ {
		got, err := svc.call(ctx, req, nil)
		if err != nil {
			return AssistPlan{}, err
		}
		var problems []string
		plan, problems = readPlan(got.text, r)
		if len(problems) == 0 {
			plan.Requests, plan.InputTokens, plan.OutputTokens = svc.usage()
			return plan, nil
		}
		req.messages = append(req.messages, message{"assistant", got.text}, message{"user", "Your plan has these problems:\n- " + strings.Join(problems, "\n- ") + "\nReturn a corrected JSON object."})
		if round == 1 {
			return AssistPlan{}, errors.New(locales.ErrAssistPlanInvalid(strings.Join(problems, "; ")))
		}
	}
	return plan, nil
}

// readPlan decodes an answer and lists what makes it unusable.
func readPlan(answer string, r AssistRequest) (AssistPlan, []string) {
	text := stripThinking(answer)
	candidates := []string{}
	for _, m := range fenceBlock.FindAllStringSubmatch(text, -1) {
		candidates = append(candidates, m[1])
	}
	if object := firstObject(text); object != "" {
		candidates = append(candidates, object)
	}
	var plan AssistPlan
	decoded := false
	for _, candidate := range candidates {
		if json.Unmarshal([]byte(strings.TrimSpace(candidate)), &plan) == nil {
			decoded = true
			break
		}
	}
	if !decoded {
		return AssistPlan{}, []string{"the answer is not a JSON object with reply, edits, replacements and command"}
	}
	units := map[string]AssistUnit{}
	for _, u := range r.Units {
		units[u.ID] = u
	}
	var problems []string
	seen := map[string]bool{}
	for _, e := range plan.Edits {
		unit, ok := units[e.ID]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("edit id %q is not in units", e.ID))
		case seen[e.ID]:
			problems = append(problems, fmt.Sprintf("edit id %q occurs more than once", e.ID))
		case strings.TrimSpace(e.Text) == "":
			problems = append(problems, fmt.Sprintf("edit %q has no text; keep at least one word in each unit", e.ID))
		case !sameMarkup(unit.Text, e.Text):
			problems = append(problems, fmt.Sprintf("edit %q changes the format marks", e.ID))
		}
		seen[e.ID] = true
	}
	for _, x := range plan.Replacements {
		if x.Find == "" {
			problems = append(problems, "a replacement has an empty find")
		}
	}
	if plan.Command != "" {
		known := false
		for _, c := range r.Commands {
			known = known || c.ID == plan.Command
		}
		if !known {
			problems = append(problems, fmt.Sprintf("command %q is not in commands", plan.Command))
		}
	}
	return plan, problems
}
