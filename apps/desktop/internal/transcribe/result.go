// Package transcribe adapts the pinned transcribe.cpp runtime without changing
// its inference or timestamp algorithms. All native calls run in a child process.
package transcribe

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

type Word struct {
	Text    string `json:"text"`
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
}
type Result struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
	Words []Word `json:"words"`
}

// TimedWords attaches whitespace and punctuation from the exact transcript.
// Missing lexical text or invalid clocks fail instead of inventing timestamps.
func (r Result) TimedWords(durationMs int64) ([]subtitle.Word, error) {
	words := make([]subtitle.Word, 0, len(r.Words))
	offset := 0
	for _, w := range r.Words {
		if w.Text == "" || w.StartMs < 0 || w.EndMs <= w.StartMs || w.EndMs > durationMs || (len(words) > 0 && w.StartMs < words[len(words)-1].StartMs) {
			return nil, fmt.Errorf("invalid Cohere word timing")
		}
		at := strings.Index(r.Text[offset:], w.Text)
		if at < 0 || !onlySeparators(r.Text[offset:offset+at]) {
			return nil, fmt.Errorf("Cohere word timestamps do not cover the transcript at byte %d", offset)
		}
		end := offset + at + len(w.Text)
		prefix := r.Text[offset : offset+at]
		if len(words) > 0 {
			// Sentence punctuation belongs to the preceding timed word, while
			// spaces and opening quotes stay with the next one for exact joining.
			closing := 0
			for _, mark := range prefix {
				if unicode.IsSpace(mark) || unicode.In(mark, unicode.Ps, unicode.Pi) {
					break
				}
				closing += utf8.RuneLen(mark)
			}
			words[len(words)-1].Text += prefix[:closing]
			prefix = prefix[closing:]
		}
		word := subtitle.Word{Text: prefix + r.Text[offset+at:end], StartMs: w.StartMs, EndMs: w.EndMs}
		// Overlapping acoustic boundaries form one indivisible split anchor.
		if len(words) > 0 && word.StartMs < words[len(words)-1].EndMs {
			last := &words[len(words)-1]
			last.Text += word.Text
			last.EndMs = max(last.EndMs, word.EndMs)
		} else {
			words = append(words, word)
		}
		offset = end
	}
	if !onlySeparators(r.Text[offset:]) || len(words) == 0 && strings.TrimSpace(r.Text) != "" {
		return nil, fmt.Errorf("Cohere returned text without complete word timestamps")
	}
	if len(words) > 0 {
		words[len(words)-1].Text += r.Text[offset:]
	}
	return words, nil
}

func onlySeparators(text string) bool {
	for _, r := range text {
		if !unicode.IsSpace(r) && !unicode.IsPunct(r) && !unicode.IsSymbol(r) {
			return false
		}
	}
	return true
}
