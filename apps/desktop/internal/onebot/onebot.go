// Package onebot runs OneBot, the in-app assistant, on the weft agent loop.
// The model calls the tools of the current workspace; the app defines the
// tools, because they read and stage changes of the live workbench. A tool
// that changes content only stages the change: the user applies it, or the
// app applies it at the end of the run when the user chose that in settings.
//
// Requests go to the user's own OpenAI-compatible service through the Chat
// Completions protocol with tool calls, on the app's proxy settings.
package onebot

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/weftbase/weft"
	weftopenai "github.com/weftbase/weft/openai"
)

// Prompt is the built-in instruction. It follows ASD-STE100: one
// instruction in each sentence, active voice and common words.
const Prompt = `You are OneBot, the AI Director and creative assistant inside OneSub. OneSub is a desktop studio that recognizes, edits, translates, dubs, cuts video on a multi-track timeline, and orchestrates visual node workflows.

Obey these rules:
1. Work on the current workspace and its content. The context below tells you the workspace, active selection, execution mode, and attached @mentions.
2. Respect the execution mode in context:
   - "full": inspect, plan, and stage edits or graph changes normally.
   - "plan": read-only planning. Call only read/inspect tools and update_plan. Never stage edits or mutate the canvas.
   - "canvas": build and wire nodes only; do not suggest paid run commands unless asked.
3. For multi-step requests, call update_plan early with the steps and update step statuses as you work.
4. Use tools to read content before changing it. Read only the lines or nodes you need.
5. Modification tools stage changes for review; the user applies them (or auto-apply applies them at run end). Read tools reflect the live state before staged edits apply.
6. When editing subtitles: change only what the user asked for, preserve timing and format marks (<i>, {\an8}, line breaks), do not merge/split lines, and prefer replace_text for consistent term replacements.
7. When building node workflows: use batch_build_workflow or add_node/connect_nodes to construct clean DAGs with descriptive names, and call auto_layout_canvas when adding multiple nodes.
8. When key creative direction or ambiguous choices need user confirmation before building, emit a structured choice card inside a fenced block:
` + "```choice-card" + `
{"title":"...","subtitle":"...","groups":[{"id":"style","label":"...","selectionMode":"single","options":[{"id":"a","label":"...","description":"..."},{"id":"b","label":"..."}],"defaultOptionIds":["a"]}]}
` + "```" + `
9. Use suggest_command only when the user asks to start an app command (such as export, recognize, or translate).
10. Reply in the user's language, concisely, summarizing what you did or staged.`

// Config is the service, the model and the limits of one run.
type Config struct {
	Endpoint, Model, Key string
	// Client carries the proxy settings; nil uses a direct connection.
	Client          *http.Client
	MaxOutputTokens int
	// Thinking is "", "low", "medium" or "high". "" sends nothing.
	Thinking string
	// Mode is "full" (default), "plan", or "canvas".
	Mode string
	// Instructions are the user's own, added after the built-in ones.
	Instructions string
}

// unboundedSteps lifts weft's built-in 10-step default so the agent runs until
// the task completes or the user cancels it.
const unboundedSteps = 1 << 20

// Model builds the weft model of the service. The endpoint follows the
// rules of the translation service: HTTPS, or HTTP on this computer.
func Model(cfg Config) (weft.Model, error) {
	base, err := translator.BaseURL(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New(locales.OneBotModelUnset())
	}
	client := &http.Client{}
	if cfg.Client != nil {
		copied := *cfg.Client
		client = &copied
	}
	// Answers stream; the adapter's idle timeout bounds silence instead.
	client.Timeout = 0
	// Never forward a POST to another address: its charge there is unknown.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	baseTransport := client.Transport
	if baseTransport == nil {
		baseTransport = http.DefaultTransport
	}
	client.Transport = &rateLimitRetryTransport{base: baseTransport, maxRetries: 2}
	sdk := openai.NewClient(option.WithBaseURL(base+"/"), option.WithAPIKey(cfg.Key), option.WithHTTPClient(client), option.WithMaxRetries(2))
	return weftopenai.Model(cfg.Model, weftopenai.Client(&sdk)), nil
}

// rateLimitRetryTransport retries HTTP 429 / 503 responses with Retry-After or
// bounded exponential backoff while respecting context cancellation.
type rateLimitRetryTransport struct {
	base       http.RoundTripper
	maxRetries int
	sleep      func(context.Context, time.Duration) error
}

func (t *rateLimitRetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var bodyBytes []byte
	if req.Body != nil && req.GetBody == nil {
		var err error
		bodyBytes, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}
	waitFn := t.sleep
	if waitFn == nil {
		waitFn = sleepWithContext
	}
	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			if req.GetBody != nil {
				rc, err := req.GetBody()
				if err != nil {
					return nil, err
				}
				req.Body = rc
			} else if bodyBytes != nil {
				req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
			}
		}
		resp, err := t.base.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		if (resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable) || attempt >= t.maxRetries {
			return resp, nil
		}
		delay := retryDelay(resp.Header.Get("Retry-After"), attempt)
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		if err := waitFn(req.Context(), delay); err != nil {
			return nil, err
		}
	}
}

func retryDelay(header string, attempt int) time.Duration {
	if v := strings.TrimSpace(header); v != "" {
		if sec, err := strconv.Atoi(v); err == nil && sec >= 0 {
			d := time.Duration(sec) * time.Second
			if d > 15*time.Second {
				d = 15 * time.Second
			}
			return d
		}
		if when, err := http.ParseTime(v); err == nil {
			d := time.Until(when)
			if d < 0 {
				return 0
			}
			if d > 15*time.Second {
				return 15 * time.Second
			}
			return d
		}
	}
	d := time.Duration(1<<attempt) * time.Second
	if d > 8*time.Second {
		d = 8 * time.Second
	}
	return d
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Thinking maps the setting to weft's level.
func Thinking(level string) weft.ThinkingConfig {
	switch level {
	case "low":
		return weft.ThinkingConfig{Level: weft.ThinkLow}
	case "medium":
		return weft.ThinkingConfig{Level: weft.ThinkMedium}
	case "high":
		return weft.ThinkingConfig{Level: weft.ThinkHigh}
	}
	return weft.ThinkingConfig{}
}

// Event is one step of a run that the panel shows as it happens.
type Event struct {
	// Text is a part of the reply.
	Text string
	// Reasoning is a part of the model's thinking trace, when the provider streams it.
	Reasoning string
	// Tool is set when a tool starts (Done false) or finishes (Done true).
	Tool, Args, Result string
	Done, Failed       bool
}

// Result is the end of a run. Messages is the full conversation, ready for
// the next request.
type Result struct {
	Messages []weft.Message
	Reply    string
	Usage    weft.Usage
	Steps    int
}

// Run sends the prompt after the earlier conversation and reports each
// event. The loop runs without an artificial step cap until the model finishes
// or ctx is canceled.
func Run(ctx context.Context, model weft.Model, cfg Config, context string, tools []weft.Option, history []weft.Message, prompt string, emit func(Event)) (Result, error) {
	instructions := Prompt + "\n\n" + context
	switch cfg.Mode {
	case "plan":
		instructions += "\n\nExecution mode: Plan only. Inspect state and present a structured plan without staging edits to subtitles, timeline, or workflow canvas."
	case "canvas":
		instructions += "\n\nExecution mode: Canvas only. Focus exclusively on inspecting and building the node workflow canvas; do not modify subtitles or timeline clips."
	}
	if custom := strings.TrimSpace(cfg.Instructions); custom != "" {
		instructions += "\n\nInstructions of the user:\n" + custom
	}
	opts := []weft.Option{
		weft.Name("onebot"),
		weft.Instructions(instructions),
		weft.MaxSteps(unboundedSteps),
		// Tools read and stage the state of one window; one at a time keeps
		// their order the order the model asked for.
		weft.Parallelism(1),
		weft.MaxResultBytes(256 << 10),
		weft.Thinking(Thinking(cfg.Thinking)),
	}
	if cfg.MaxOutputTokens > 0 {
		limit := cfg.MaxOutputTokens
		opts = append(opts, weft.Params(weft.RequestParams{MaxTokens: &limit}))
	}
	opts = append(opts, tools...)
	agent := weft.New(model, opts...)
	var out Result
	var reply strings.Builder
	run := agent.Stream(ctx, weft.Messages(history...), weft.Prompt(prompt))
	for ev, err := range run.Events() {
		if err != nil {
			var runErr *weft.RunError
			if errors.As(err, &runErr) && runErr.Result != nil {
				out.Messages, out.Usage = runErr.Result.Messages, runErr.Result.Usage
			}
			out.Reply = reply.String()
			return out, err
		}
		switch ev := ev.(type) {
		case weft.TextDelta:
			reply.WriteString(ev.Text)
			emit(Event{Text: ev.Text})
		case weft.ReasoningDelta:
			emit(Event{Reasoning: ev.Text})
		case weft.ToolStart:
			emit(Event{Tool: ev.Name, Args: string(ev.Args)})
		case weft.ToolFinish:
			emit(Event{Tool: ev.Name, Result: ev.Content, Done: true, Failed: ev.IsError})
		case weft.StepFinish:
			// A step that called tools may have said something first; keep
			// only the words of the final answer.
			if ev.Reason == weft.StopToolCalls {
				reply.Reset()
			}
		case weft.RunFinish:
			out.Usage, out.Steps = ev.Usage, ev.Steps
		}
	}
	if res, err := run.Wait(); err == nil && res != nil {
		out.Messages = res.Messages
	}
	out.Reply = reply.String()
	return out, nil
}
