package onebot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/weftbase/weft"
	"github.com/weftbase/weft/wefttest"
)

func TestResponsesStreamAndToolRoundTrip(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model, Instructions string
			Input               []struct {
				Type, Role, Output string
				CallID             string `json:"call_id"`
			}
			Tools []struct {
				Name       string
				Parameters map[string]any
			}
			Reasoning struct{ Effort string }
			Store     bool
			Max       int `json:"max_output_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "bad", 400)
			return
		}
		if r.URL.Path != "/v1/responses" || body.Model != "studio" || body.Store || body.Max != 4096 || body.Reasoning.Effort != "medium" || !strings.Contains(body.Instructions, "term editor") || len(body.Tools) != 1 || body.Tools[0].Parameters["type"] != "object" {
			t.Errorf("unexpected request %s %+v", r.URL, body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if requests.Add(1) == 1 {
			fmt.Fprint(w, "data: "+`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","call_id":"call_1","name":"read"}}`+"\n\n")
			fmt.Fprint(w, "data: "+`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"line\":3}"}`+"\n\n")
			fmt.Fprint(w, "data: "+`{"type":"response.completed","response":{"usage":{"input_tokens":80,"output_tokens":10}}}`+"\n\n")
			return
		}
		if len(body.Input) != 3 || body.Input[1].Type != "function_call" || body.Input[2].CallID != "call_1" || body.Input[2].Type != "function_call_output" || !strings.Contains(body.Input[2].Output, "quoted 3") {
			t.Errorf("lost tool messages %+v", body.Input)
		}
		fmt.Fprint(w, "data: "+`{"type":"response.reasoning_summary_text.delta","delta":"checking"}`+"\n\n")
		fmt.Fprint(w, "data: "+`{"type":"response.output_text.delta","delta":"done"}`+"\n\n")
		fmt.Fprint(w, "data: "+`{"type":"response.completed","response":{"usage":{"input_tokens":50,"output_tokens":8},"output":[{"type":"message","content":[{"type":"output_text","text":"done"}]}]}}`+"\n\n")
	}))
	defer srv.Close()
	cfg := Config{Endpoint: srv.URL + "/v1/responses", API: translator.APIResponses, Model: "studio", MaxOutputTokens: 4096, Thinking: "medium", Assistant: "term editor"}
	m, err := Model(cfg)
	if err != nil {
		t.Fatal(err)
	}
	read := weft.Tool("read", "read a line", func(ctx context.Context, in struct {
		Line int `json:"line"`
	}) (string, error) {
		return fmt.Sprintf("quoted %d", in.Line), nil
	}, weft.NoApproval())
	trace := ""
	out, err := Run(context.Background(), m, cfg, "", []weft.Option{read}, nil, "inspect", func(ev Event) { trace += ev.Reasoning })
	if err != nil || out.Reply != "done" || trace != "checking" || out.Usage.InputTokens != 130 || out.Steps != 2 || requests.Load() != 2 {
		t.Fatalf("result: %+v, err=%v trace=%q", out, err, trace)
	}
}

func TestContextBudgetOverflowAndPartialReply(t *testing.T) {
	history := []weft.Message{weft.User(strings.Repeat("第一轮", 4000)), weft.Assistant("previous")}
	for _, known := range []bool{true, false} {
		m := wefttest.Script(wefttest.Say("ok"))
		cfg := Config{}
		if known {
			cfg.ContextWindow = 4096
		} else {
			m = wefttest.Script(wefttest.Fail(weft.ErrContextOverflow), wefttest.Say("ok"))
		}
		out, err := Run(t.Context(), m, cfg, "", nil, history, "last request", func(Event) {})
		if err != nil || !out.Compacted || out.Reply != "ok" || len(out.Messages) != 4 || out.Messages[0].Text() != history[0].Text() {
			t.Fatalf("known=%v compacted=%v err=%v count=%d", known, out.Compacted, err, len(out.Messages))
		}
		got := m.LastRequest().Messages
		if got[len(got)-1].Text() != "last request" || EstimateTokens(got) >= EstimateTokens(history) {
			t.Fatal("did not preserve current request in a smaller context")
		}
	}
	m := wefttest.Script(wefttest.SayThenFail("unfinished", weft.ErrContextOverflow), wefttest.Say("must not retry"))
	out, err := Run(t.Context(), m, Config{}, "", nil, history, "last request", func(Event) {})
	if err == nil || len(m.Requests()) != 1 || out.Reply != "unfinished" {
		t.Fatalf("partial reply lost or duplicated: %v %s", err, out.Reply)
	}
}

func TestQuotaStopsRetries(t *testing.T) {
	for _, api := range []string{translator.APIResponses, translator.APIChatCompletions} {
		var n atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"message":"no credit","code":"insufficient_quota"}}`)
		}))
		cfg := Config{Endpoint: srv.URL, API: api, Model: "studio"}
		m, err := Model(cfg)
		if err != nil {
			t.Fatal(err)
		}
		_, err = Run(t.Context(), m, cfg, "", nil, nil, "question", func(Event) {})
		srv.Close()
		if err == nil || n.Load() != 1 {
			t.Fatalf("%s quota: requests=%d err=%v", api, n.Load(), err)
		}
	}
}
