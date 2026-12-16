package subtitle

import (
	"regexp"
	"strings"
	"unicode"
)

// fillerWord is one interjection between word boundaries: the start of the
// text, a space or punctuation before it, and a space, punctuation or the end
// after it. "好啊" keeps its particle and "umbrella" keeps its letters; "那个"
// and "就是" are words with meanings and never fillers.
var fillerWord = regexp.MustCompile(`(?i)(^|[\s\p{P}])(嗯+|呃+|额+|啊+|哦+|噢+|唔+|诶+|欸+|えー+|えっと|えーと|あのー+|うーん|음+|어+|um+|uh+|erm+|er|hmm+|hm+|mm+)([\s\p{P}]+|$)`)

// IsFiller reports whether a whole word or line is made of interjections.
func IsFiller(text string) bool {
	return strings.TrimSpace(text) != "" && fillerWord.MatchString(text) && strings.TrimFunc(stripFillers(text), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }) == ""
}

// RemoveFillers deletes interjections from text and the punctuation that
// followed them. A text with nothing else keeps its interjections: a
// subtitle cannot be empty, so the line is left for the user to delete.
func RemoveFillers(text string) string {
	if out := stripFillers(text); strings.TrimSpace(out) != "" {
		return out
	}
	return text
}

var repeatedSpaces = regexp.MustCompile(` {2,}`)

func stripFillers(text string) string {
	out := text
	for {
		next := fillerWord.ReplaceAllStringFunc(out, func(m string) string {
			parts := fillerWord.FindStringSubmatch(m)
			before, after := parts[1], parts[3]
			switch {
			case before == "", after == "":
				return ""
			default:
				// "我们，嗯，开始" keeps one comma; "so, um, we" one space.
				return before
			}
		})
		if next == out {
			break
		}
		out = next
	}
	out = strings.TrimLeftFunc(out, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) && !strings.ContainsRune("\"'“‘([（【《<{", r)
	})
	return repeatedSpaces.ReplaceAllString(strings.TrimRightFunc(out, unicode.IsSpace), " ")
}
