package onebot

// Adapted from FreeFolio internal/agent/protocols.go. Both protocols use
// the same weft tools, event stream and workspace review policy.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"slices"
	"time"

	"github.com/openai/openai-go/packages/ssestream"
	"github.com/weftbase/weft"
)

type responsesModel struct {
	client                  *http.Client
	url, key, model, effort string
}

func (m *responsesModel) body(req weft.ModelRequest) map[string]any {
	var tools, messages []any
	for _, t := range req.Tools {
		tools = append(tools, map[string]any{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.InputSchema, "strict": false})
	}
	for _, msg := range req.Messages {
		for _, part := range msg.Content {
			switch p := part.(type) {
			case weft.TextPart:
				if p.Text != "" {
					messages = append(messages, map[string]any{"role": string(msg.Role), "content": p.Text})
				}
			case weft.ToolCallPart:
				messages = append(messages, map[string]any{"type": "function_call", "call_id": p.ID, "name": p.Name, "arguments": string(p.Args)})
			case weft.ToolResultPart:
				messages = append(messages, map[string]any{"type": "function_call_output", "call_id": p.CallID, "output": p.Content})
			}
		}
	}
	body := map[string]any{"model": m.model, "input": messages, "stream": true, "store": false, "instructions": req.System}
	if len(tools) > 0 {
		body["tools"] = tools
		body["parallel_tool_calls"] = !req.SequentialTools
	}
	if req.Params.MaxTokens != nil {
		body["max_output_tokens"] = *req.Params.MaxTokens
	}
	if m.effort != "" {
		body["reasoning"] = map[string]any{"effort": m.effort}
	}
	return body
}

type responseItem struct {
	Type, Name, Arguments string
	CallID                string `json:"call_id"`
	Content               []struct{ Type, Text string }
}

type responseEvent struct {
	Type, Delta, Message, Code string
	Index                      int `json:"output_index"`
	Item                       responseItem
	Response                   struct {
		Error      struct{ Message, Code string }
		Usage      weft.Usage
		Output     []responseItem
		Incomplete struct{ Reason string } `json:"incomplete_details"`
	}
}

func (m *responsesModel) Stream(ctx context.Context, req weft.ModelRequest) iter.Seq2[weft.ModelEvent, error] {
	return func(yield func(weft.ModelEvent, error) bool) {
		requestCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		const timeout = 2 * time.Minute
		idle := time.AfterFunc(timeout, cancel)
		defer idle.Stop()
		if err := m.stream(requestCtx, req, func() { idle.Reset(timeout) }, yield); err != nil {
			if ctx.Err() != nil {
				err = ctx.Err()
			} else if requestCtx.Err() != nil {
				err = context.DeadlineExceeded
			}
			yield(nil, err)
		}
	}
}

func (m *responsesModel) stream(ctx context.Context, req weft.ModelRequest, alive func(), yield func(weft.ModelEvent, error) bool) error {
	payload, err := json.Marshal(m.body(req))
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, m.url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/event-stream")
	r.Header.Set("Accept-Encoding", "identity")
	if m.key != "" {
		r.Header.Set("Authorization", "Bearer "+m.key)
	}
	res, err := m.client.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var api struct {
			Error struct{ Message, Code string }
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&api); err != nil {
			return errors.New(res.Status)
		}
		return fmt.Errorf("%s: %s %s", res.Status, api.Error.Code, api.Error.Message)
	}
	decoder := ssestream.NewDecoder(res)
	calls := map[int]responseItem{}
	sentText := false
	for decoder.Next() {
		alive()
		data := decoder.Event().Data
		if bytes.Equal(data, []byte("[DONE]")) {
			break
		}
		var ev responseEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			return err
		}
		switch ev.Type {
		case "response.output_text.delta":
			sentText = sentText || ev.Delta != ""
			if !yield(weft.ModelTextDelta{Text: ev.Delta}, nil) {
				return nil
			}
		case "response.reasoning_summary_text.delta":
			if !yield(weft.ModelReasoningDelta{Text: ev.Delta}, nil) {
				return nil
			}
		case "response.output_item.added", "response.output_item.done":
			if ev.Item.Type == "function_call" {
				calls[ev.Index] = ev.Item
			}
		case "response.function_call_arguments.delta":
			item := calls[ev.Index]
			item.Arguments += ev.Delta
			calls[ev.Index] = item
		case "error":
			return fmt.Errorf("%s: %s", ev.Code, ev.Message)
		case "response.failed":
			return fmt.Errorf("%s: %s", ev.Response.Error.Code, ev.Response.Error.Message)
		case "response.completed", "response.incomplete":
			end := weft.ModelFinish{Reason: weft.StopEndTurn, Usage: ev.Response.Usage}
			for i, item := range ev.Response.Output {
				if item.Type == "function_call" {
					calls[i] = item
				}
				if !sentText && item.Type == "message" {
					for _, part := range item.Content {
						if part.Type == "output_text" && !yield(weft.ModelTextDelta{Text: part.Text}, nil) {
							return nil
						}
					}
				}
			}
			if ev.Type == "response.incomplete" {
				if ev.Response.Incomplete.Reason != "max_output_tokens" {
					return fmt.Errorf("response.incomplete: %s", ev.Response.Incomplete.Reason)
				}
				end.Reason = weft.StopMaxTokens
			} else if len(calls) > 0 {
				var indexes []int
				for i := range calls {
					indexes = append(indexes, i)
				}
				slices.Sort(indexes)
				for _, i := range indexes {
					call := calls[i]
					if !json.Valid([]byte(call.Arguments)) {
						return errors.New("invalid function arguments")
					}
					if !yield(weft.ModelToolCall{ID: call.CallID, Name: call.Name, Args: json.RawMessage(call.Arguments)}, nil) {
						return nil
					}
				}
				end.Reason = weft.StopToolCalls
			}
			yield(end, nil)
			return nil
		}
	}
	if err := decoder.Err(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}
