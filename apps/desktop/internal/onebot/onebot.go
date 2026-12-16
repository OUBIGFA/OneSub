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
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/weftbase/weft"
	weftopenai "github.com/weftbase/weft/openai"
)

// Prompt is the built-in instruction. It follows ASD-STE100: one
// instruction in each sentence, active voice and common words.
const Prompt = `You are OneBot, the assistant inside OneSub. OneSub is a desktop app that recognizes, edits, translates, dubs and cuts subtitles and video.

Obey these rules:
1. Work only on the current workspace and its content. The context below tells you the workspace and its state.
2. Use the tools to read content before you change it. Read only the lines that you need. Use search_subtitles to find lines.
3. A tool that changes content does not change it immediately. The app shows the changes to the user, and the user applies them. Read tools show content without these changes.
4. Change only what the user asks for. Keep all other text, timing and format marks, such as line breaks and tags like <i> or {\an8}.
5. Do not add facts. Do not remove facts, unless the user tells you to remove words.
6. Do not merge or split subtitle lines. Do not move text to a different line.
7. Use replace_text for a fixed change of the same words in many lines, such as a name or a term.
8. Use suggest_command only when the user asks for an action of the app, such as export or translation. The user starts the command.
9. If the request is not clear, ask one question and do not change content.
10. Reply in the language of the user. Keep the reply short. Tell the user what you changed, or why you changed nothing.`

// Config is the service, the model and the limits of one run.
type Config struct {
	Endpoint, Model, Key string
	// Client carries the proxy settings; nil uses a direct connection.
	Client          *http.Client
	MaxOutputTokens int
	// Thinking is "", "low", "medium" or "high". "" sends nothing.
	Thinking string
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
	sdk := openai.NewClient(option.WithBaseURL(base+"/"), option.WithAPIKey(cfg.Key), option.WithHTTPClient(client), option.WithMaxRetries(2))
	opts := []weftopenai.Option{weftopenai.Client(&sdk)}
	if cfg.MaxOutputTokens > 0 {
		opts = append(opts, weftopenai.MaxTokens(cfg.MaxOutputTokens))
	}
	return weftopenai.Model(cfg.Model, opts...), nil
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
	if custom := strings.TrimSpace(cfg.Instructions); custom != "" {
		instructions += "\n\nInstructions of the user:\n" + custom
	}
	opts := append([]weft.Option{
		weft.Name("onebot"),
		weft.Instructions(instructions),
		weft.MaxSteps(unboundedSteps),
		// Tools read and stage the state of one window; one at a time keeps
		// their order the order the model asked for.
		weft.Sequential(),
		weft.MaxResultBytes(256 << 10),
		weft.Thinking(Thinking(cfg.Thinking)),
	}, tools...)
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
