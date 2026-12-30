package onebot

// Adapted from FreeFolio internal/agent/compaction.go. Compact only the
// model request. The app keeps the complete transcript and retry positions.
import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/weftbase/weft"
)

var (
	rateLimitRe = regexp.MustCompile(`(?i)rate limit|too many requests|throttl`)
	overflowRe  = regexp.MustCompile(`(?i)context[_ ](?:length|window).*(?:exceed|limit)|exceeds.*context (?:window|length)|maximum context|prompt (?:is )?too long|input token count.*exceeds|maximum prompt length|prompt token limit exceeded|exceeded model token limit|context window exceeds|reduce the length of the messages|exceeds the available context size|exceeded the model's context size`)
)

func estimateUnits(s string) int {
	units := 0
	for _, r := range s {
		if r < utf8.RuneSelf {
			units++
		} else {
			units += 3
		}
	}
	return units
}

func EstimateTokens(messages []weft.Message) int {
	total := 0
	for _, m := range messages {
		units := 0
		for _, part := range m.Content {
			switch p := part.(type) {
			case weft.TextPart:
				units += estimateUnits(p.Text)
			case weft.ReasoningPart:
				units += estimateUnits(p.Text)
			case weft.ToolCallPart:
				units += estimateUnits(p.Name) + len(p.Args)
			case weft.ToolResultPart:
				units += estimateUnits(p.Content)
			}
		}
		total += 4 + (units+3)/4
	}
	return total
}

func (cfg Config) inputBudget() int {
	limit := cfg.MaxInputTokens
	if cfg.ContextWindow > 0 {
		reserve := 16384
		if cfg.MaxOutputTokens > 0 {
			reserve = min(cfg.MaxOutputTokens, 32768)
		}
		room := cfg.ContextWindow - min(reserve, cfg.ContextWindow/4)
		if limit <= 0 || room < limit {
			limit = room
		}
	}
	return limit
}

// Compact retains recent turns verbatim and groups older tool calls with
// their results. The most recent user instruction is never clipped.
func Compact(msgs []weft.Message, budget int) []weft.Message {
	if len(msgs) < 2 {
		return msgs
	}
	lastUser := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == weft.RoleUser {
			lastUser = i
			break
		}
	}
	if lastUser < 0 {
		return msgs
	}
	cut := lastUser
	kept := EstimateTokens(msgs[lastUser:])
	for i := lastUser - 1; i > 0; i-- {
		if msgs[i].Role != weft.RoleUser {
			continue
		}
		cost := EstimateTokens(msgs[i:cut])
		if kept+cost > budget/2 {
			break
		}
		kept += cost
		cut = i
	}
	var summary strings.Builder
	const prefix = "Earlier conversation (excerpts):\n"
	if cut > 0 {
		summary.WriteString(prefix)
		var lines []string
		room := min(budget/3, max(0, budget-kept))*4 - len(prefix)
		for i := cut - 1; i >= 0 && room > 0; i-- {
			m := msgs[i]
			if m.Role == weft.RoleTool {
				continue
			}
			text := strings.Join(strings.Fields(strings.TrimPrefix(m.Text(), prefix)), " ")
			if text == "" {
				continue
			}
			line := clipUnits(string(m.Role)+": "+text, min(room, max(80, budget/3)))
			if line != "" {
				lines = append(lines, line)
				room -= estimateUnits(line) + 1
			}
		}
		for i := len(lines) - 1; i >= 0; i-- {
			summary.WriteString(lines[i] + "\n")
		}
	}
	out := make([]weft.Message, 0, len(msgs)-cut+1)
	if summary.Len() > len(prefix) {
		out = append(out, weft.User(summary.String()))
	}
	out = append(out, msgs[cut:]...)
	// A single long tool loop has no earlier user boundary. Shorten the
	// result bodies in the request only, retaining every call ID and name.
	if EstimateTokens(out) > budget {
		var count, used int
		for _, m := range out {
			if m.Role == weft.RoleTool {
				count += len(m.Content)
			} else {
				used += EstimateTokens([]weft.Message{m})
			}
		}
		room := max(32, (budget-used)*4/max(1, count)-24)
		for i, m := range out {
			if m.Role != weft.RoleTool {
				continue
			}
			out[i].Content = append([]weft.Part(nil), m.Content...)
			for j, part := range m.Content {
				if p, ok := part.(weft.ToolResultPart); ok {
					p.Content = clipUnits(p.Content, room)
					out[i].Content[j] = p
				}
			}
		}
	}
	if EstimateTokens(out) >= EstimateTokens(msgs) {
		return msgs
	}
	return out
}

func clipUnits(s string, budget int) string {
	for i, r := range s {
		if r < utf8.RuneSelf {
			budget--
		} else {
			budget -= 3
		}
		if budget < 0 {
			return s[:i] + "…"
		}
	}
	return s
}

type contextModel struct {
	weft.Model
	cfg       Config
	compacted bool
}

func (m *contextModel) Stream(ctx context.Context, req weft.ModelRequest) iter.Seq2[weft.ModelEvent, error] {
	return func(yield func(weft.ModelEvent, error) bool) {
		budget := m.cfg.inputBudget()
		if budget > 0 {
			schema, _ := json.Marshal(req.Tools)
			budget = max(1, budget-(estimateUnits(req.System)+len(schema)+3)/4)
		}
		before := EstimateTokens(req.Messages)
		if budget > 0 && before > budget {
			req.Messages = Compact(req.Messages, budget)
			m.compacted = m.compacted || EstimateTokens(req.Messages) < before
		}
		for attempt := 0; ; attempt++ {
			started, retry := false, false
			for ev, err := range m.Model.Stream(ctx, req) {
				if err != nil && !started && attempt == 0 && ctx.Err() == nil && !rateLimitRe.MatchString(err.Error()) && (errors.Is(err, weft.ErrContextOverflow) || overflowRe.MatchString(err.Error())) {
					n := EstimateTokens(req.Messages)
					if smaller := Compact(req.Messages, n/2); EstimateTokens(smaller) < n {
						req.Messages = smaller
						m.compacted, retry = true, true
						break
					}
				}
				started = true
				if !yield(ev, err) || err != nil {
					return
				}
			}
			if !retry {
				return
			}
		}
	}
}
