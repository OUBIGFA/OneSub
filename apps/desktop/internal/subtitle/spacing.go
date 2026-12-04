package subtitle

import (
	"errors"
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vinta/pangu/v4"
)

// Recognize tag names (including VTT classes/voice tags and timestamps), not
// arbitrary angle-bracket text: 1<数值<10且结果>0 is visible mathematics.
var spacingTokens = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9]*(?:[. \t][^>\r\n]*)?/?>|<\d{2}:\d{2}(?::\d{2})?\.\d{3}>|\{\\[^}\r\n]*\}|\\[Nnh]|` + splitEntity.String())

// AutoSpace applies Pangu's CJK/letter/number/symbol spacing to visible text.
// Only its added spaces are retained: punctuation spelling, existing whitespace,
// subtitle tags, attributes, entities and line breaks remain byte-for-byte intact.
func AutoSpace(text string) (string, error) {
	type character struct {
		value      rune
		start, end int
	}
	var chars []character
	var visible strings.Builder
	appendText := func(value string, start, end int, literal bool) {
		for offset, r := range value {
			at, until := start, end
			if literal {
				at, until = start+offset, start+offset+utf8.RuneLen(r)
			}
			chars = append(chars, character{r, at, until})
			// Real tags were removed above. Delegate visible comparisons to
			// Pangu's operator rule, avoiding its paired-angle-quote trimming.
			if r == '<' || r == '>' {
				visible.WriteRune('=')
			} else {
				visible.WriteRune(r)
			}
		}
	}
	at := 0
	for _, span := range spacingTokens.FindAllStringIndex(text, -1) {
		appendText(text[at:span[0]], at, span[0], true)
		token := text[span[0]:span[1]]
		switch {
		case token == `\N` || token == `\n` || strings.EqualFold(token, "<br>") || strings.EqualFold(token, "<br/>") || strings.EqualFold(token, "<br />"):
			appendText("\n", span[0], span[1], false)
		case token == `\h`:
			appendText("\u00a0", span[0], span[1], false)
		case strings.HasPrefix(token, "&"):
			appendText(html.UnescapeString(token), span[0], span[1], false)
		}
		at = span[1]
	}
	appendText(text[at:], at, len(text), true)

	// Map the upstream result back onto original character offsets. Upstream
	// also normalizes colons/middle dots; those substitutions are intentionally
	// not part of an "add spaces" command. Reject any other content change.
	var insert []int
	index, gap := 0, false
	for _, r := range pangu.SpaceText(visible.String()) {
		if r == ' ' {
			gap = true
			continue
		}
		for index < len(chars) && chars[index].value == ' ' {
			index++
		}
		if index == len(chars) {
			return "", errors.New("subtitle spacing changed visible content")
		}
		ch := chars[index]
		if r != ch.value && !(r == '=' && (ch.value == '<' || ch.value == '>')) && !(r == '：' && ch.value == ':') && !(r == '・' && strings.ContainsRune("·•‧", ch.value)) {
			return "", errors.New("subtitle spacing changed visible content")
		}
		if gap && index > 0 && !unicode.IsSpace(ch.value) && !unicode.IsSpace(chars[index-1].value) && ch.start >= chars[index-1].end {
			insert = append(insert, ch.start)
		}
		index++
		gap = false
	}
	for index < len(chars) && chars[index].value == ' ' {
		index++
	}
	if index != len(chars) {
		return "", errors.New("subtitle spacing changed visible content")
	}
	var out strings.Builder
	at = 0
	for _, pos := range insert {
		out.WriteString(text[at:pos])
		out.WriteByte(' ')
		at = pos
	}
	out.WriteString(text[at:])
	return out.String(), nil
}
