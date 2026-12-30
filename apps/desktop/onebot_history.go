package main

// Based on FreeFolio onebothistory.go and onebot_enhancements.go. Use a
// private file per conversation. Never deserialize workspace mutations,
// executable commands, service credentials or a running request.
import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/google/uuid"
	"github.com/weftbase/weft"
)

type savedConversation struct {
	ID, Title, Draft, Usage, Mode, FollowUpMode, RunMode string
	CustomTitle, Pinned, Resumable                       bool
	Updated                                              time.Time
	Entries                                              []savedOneBotEntry
	History                                              []weft.Message
	Plan                                                 []oneBotPlanStep
	Mentions                                             []oneBotMention
	Queued                                               []oneBotQueuedMessage
}
type savedOneBotEntry struct {
	User, Tool, Done, Failed                                           bool
	Text, Detail, Reasoning, Name, Args, Result, Summary, Model, Usage string
	Duration                                                           int64
	HistoryLen                                                         int
	Mentions                                                           []oneBotMention
	Card                                                               *oneBotChoiceCard
	Selections                                                         map[string][]string
	Submitted                                                          bool
}

func (s *oneBotSession) indexText() {
	var text strings.Builder
	text.WriteString(s.title + "\n" + s.draft)
	for _, e := range s.entries {
		text.WriteString("\n" + e.text)
		if e.choiceCard != nil {
			text.WriteString("\n" + e.choiceCard.Title)
		}
	}
	s.searchText = text.String()
}

func (a *NativeApp) saveOneBotSession(s oneBotSession) {
	if a.dataRoot == "" {
		return
	}
	file := savedConversation{ID: s.id, Title: s.title, Draft: s.draft, Usage: s.usage, Mode: s.mode, RunMode: s.runMode, FollowUpMode: s.followUpMode, CustomTitle: s.customTitle, Pinned: s.pinned, Resumable: s.resumable, Updated: s.updatedAt, History: s.history, Plan: s.livePlan, Mentions: s.mentions, Queued: s.queued}
	for _, e := range s.entries {
		item := savedOneBotEntry{User: e.user, Tool: e.tool, Done: e.done, Failed: e.failed, Text: e.text, Detail: e.detail, Reasoning: e.reasoning, Name: e.toolName, Args: e.args, Result: e.result, Summary: e.summary, Model: e.model, Usage: e.usage, Duration: e.durationMs, HistoryLen: e.historyLen, Card: e.choiceCard, Mentions: e.mentions}
		if e.choiceCard != nil {
			item.Selections = e.choiceCard.Selections
			item.Submitted = e.choiceCard.Submitted
		}
		file.Entries = append(file.Entries, item)
	}
	raw, err := json.Marshal(file)
	if err == nil {
		err = settings.WritePrivateFile(filepath.Join(a.dataRoot, "onebot", s.id+".json"), raw)
	}
	a.oneBot.historyError = ""
	if err != nil {
		a.oneBot.historyError = locales.OneBotHistoryFailed() + ": " + err.Error()
	}
}

func (f savedConversation) session() oneBotSession {
	s := oneBotSession{id: f.ID, title: f.Title, draft: f.Draft, usage: f.Usage, mode: f.Mode, runMode: f.RunMode, followUpMode: f.FollowUpMode, customTitle: f.CustomTitle, pinned: f.Pinned, resumable: f.Resumable, updatedAt: f.Updated, history: f.History, livePlan: f.Plan, mentions: f.Mentions, queued: f.Queued}
	for _, e := range f.Entries {
		if e.Card != nil {
			e.Card.Selections = e.Selections
			if e.Card.Selections == nil {
				e.Card.Selections = map[string][]string{}
			}
			e.Card.Submitted = e.Submitted
		}
		s.entries = append(s.entries, oneBotEntry{user: e.User, tool: e.Tool, done: e.Done || e.Tool, failed: e.Failed || e.Tool && !e.Done, text: e.Text, detail: e.Detail, reasoning: e.Reasoning, toolName: e.Name, args: e.Args, result: e.Result, summary: e.Summary, model: e.Model, usage: e.Usage, durationMs: e.Duration, historyLen: e.HistoryLen, choiceCard: e.Card, mentions: e.Mentions, readOnly: isOneBotReadOnlyTool(e.Name), nodeID: oneBotToolNodeID(e.Name, e.Args)})
	}
	s.indexText()
	return s
}

func (a *NativeApp) loadOneBotHistory() {
	b := &a.oneBot
	if b.historyLoaded || a.dataRoot == "" {
		return
	}
	dir := filepath.Join(a.dataRoot, "onebot")
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		b.err = locales.OneBotHistoryFailed() + ": " + err.Error()
		return
	}
	b.historyLoaded = true
	known := map[string]bool{}
	for _, sess := range b.sessions {
		known[sess.id+".json"] = true
	}
	for _, entry := range files {
		name := entry.Name()
		if known[name] || !entry.Type().IsRegular() || !strings.HasSuffix(name, ".json") || uuid.Validate(strings.TrimSuffix(name, ".json")) != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		var saved savedConversation
		if err != nil || json.Unmarshal(data, &saved) != nil || saved.ID+".json" != name {
			b.err = locales.OneBotHistoryFailed() + ": " + name
			continue
		}
		b.sessions = append(b.sessions, saved.session())
	}
	a.sortOneBotSessions()
}

func (a *NativeApp) removeOneBotHistoryFile(id string, recycle func(string) error) bool {
	if a.dataRoot == "" {
		return true
	}
	if uuid.Validate(id) != nil {
		return false
	}
	path := filepath.Join(a.dataRoot, "onebot", id+".json")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return true
	}
	if err := recycle(path); err != nil {
		a.oneBot.err = locales.OneBotHistoryFailed() + ": " + err.Error()
		return false
	}
	return true
}

func extractHistoryMatchSnippet(searchText, query string) string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" || searchText == "" {
		return ""
	}
	terms := strings.Fields(q)
	if len(terms) == 0 {
		return ""
	}
	lower := strings.ToLower(searchText)
	pos := strings.Index(lower, q)
	if pos < 0 {
		for _, term := range terms {
			if idx := strings.Index(lower, term); idx >= 0 {
				pos = idx
				break
			}
		}
	}
	if pos < 0 {
		return ""
	}
	// Map byte offset in lower back onto rune boundaries safely using original text.
	orig := searchText
	if len(orig) != len(lower) {
		orig = lower
	}
	start := max(0, pos-40)
	for start > 0 && !utf8RuneStartByte(orig[start]) {
		start--
	}
	end := min(len(orig), pos+120)
	for end < len(orig) && !utf8RuneStartByte(orig[end]) {
		end++
	}
	snip := clipOneBotPreview(strings.Join(strings.Fields(orig[start:end]), " "), 90)
	if start > 0 {
		snip = "…" + snip
	}
	if end < len(orig) && !strings.HasSuffix(snip, "…") {
		snip += "…"
	}
	return snip
}

func utf8RuneStartByte(b byte) bool {
	return b&0xc0 != 0x80
}

func matchAllQueryTerms(haystack, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	lower := strings.ToLower(haystack)
	if strings.Contains(lower, q) {
		return true
	}
	for _, term := range strings.Fields(q) {
		if !strings.Contains(lower, term) {
			return false
		}
	}
	return true
}
