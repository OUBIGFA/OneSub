package subtitle

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// PunctuationOptions is deterministic text cleanup. Automatic translation uses
// it only on unlocked output; explicit list commands may apply it to the chosen
// existing text track. Timing and markup are never changed here.
type PunctuationOptions struct {
	StripTrailing  bool   `json:"stripTrailing"`
	Keep           string `json:"keep"`
	ReplacePeriods bool   `json:"replacePeriods"`
	// Width converts punctuation after the steps above: WidthFull or
	// WidthHalf. Empty keeps each mark as it is.
	Width string `json:"width,omitempty"`
}

const (
	WidthFull = "full"
	WidthHalf = "half"
)

var fullMarks = map[rune]rune{',': '，', '.': '。', ';': '；', ':': '：', '?': '？', '!': '！', '(': '（', ')': '）'}
var halfMarks = map[rune]rune{'，': ',', '、': ',', '。': '.', '．': '.', '；': ';', '：': ':', '？': '?', '！': '!', '（': '(', '）': ')', '“': '"', '”': '"', '‘': '\'', '’': '\''}

var punctuationMarkup = regexp.MustCompile(`<[^>\n]+>|\{\\[^}\n]*\}|\\[Nnh]`)
var pairedMarks = map[rune]rune{'?': '？', '!': '！', ',': '，', '.': '。', ';': '；', ':': '：', '？': '?', '！': '!', '，': ',', '。': '.', '；': ';', '：': ':'}

// Apply treats both real and ASS line breaks as line endings. Tags and literal
// data remain byte-for-byte intact; only sentence periods become commas.
func (p PunctuationOptions) Apply(text string) string {
	if !p.StripTrailing && !p.ReplacePeriods && p.Width == "" {
		return text
	}
	kept := map[rune]bool{}
	for _, r := range p.Keep {
		kept[r] = true
		if pair, ok := pairedMarks[r]; ok {
			kept[pair] = true
		}
	}
	var out strings.Builder
	var chars []rune
	var protected []bool
	flush := func() {
		// Match the previous trailing-cleanup behavior without trimming
		// protected markup or the line breaks themselves.
		if p.StripTrailing {
			for len(chars) > 0 && !protected[len(chars)-1] && unicode.IsSpace(chars[len(chars)-1]) {
				chars, protected = chars[:len(chars)-1], protected[:len(protected)-1]
			}
		}
		visible, plainAt := []int{}, []int{}
		var plain []rune
		for i, r := range chars {
			if protected[i] {
				continue
			}
			plain, plainAt = append(plain, r), append(plainAt, i)
			if !unicode.IsSpace(r) {
				visible = append(visible, i)
			}
		}
		// Recognize the visible string once, so <i>bbc</i>.co.uk is the same
		// literal as bbc.co.uk. Keep the original tag positions on output.
		literals := literalRunes(string(plain))
		literalAt, periods := make([]bool, len(chars)), make([]bool, len(chars))
		for j, i := range plainAt {
			literalAt[i], periods[i] = literals[j], sentencePeriod(plain, j, literals)
		}
		// Closing quotes/brackets do not make a preceding stop internal.
		end := len(visible)
		for end > 0 && closingPunctuation(chars[visible[end-1]]) && !literalAt[visible[end-1]] {
			end--
		}
		start := end
		for start > 0 && unicode.IsPunct(chars[visible[start-1]]) && !closingPunctuation(chars[visible[start-1]]) && !literalAt[visible[start-1]] {
			start--
		}
		remove := map[int]bool{}
		if p.StripTrailing && start > 0 {
			for j := end - 1; j >= start; j-- {
				i := visible[j]
				if kept[chars[i]] {
					break
				}
				remove[i] = true
			}
		}
		// Full width suits lines in CJK text only; a Latin-only line keeps
		// its half-width marks.
		width := p.Width
		if width == WidthFull && !slices.ContainsFunc(plain, isWideRune) {
			width = ""
		}
		quoteOpen, skipSpace := false, false
		for i, r := range chars {
			if remove[i] || skipSpace && r == ' ' && !protected[i] {
				skipSpace = false
				continue
			}
			skipSpace = false
			if p.ReplacePeriods && periods[i] {
				switch r {
				case '.', '．':
					r = ','
				case '。':
					r = '，'
				}
			}
			if width == "" || protected[i] || literalAt[i] || digitSeparator(chars, i) {
				out.WriteRune(r)
				continue
			}
			switch {
			case width == WidthFull && r == '"':
				r, quoteOpen = '“', !quoteOpen
				if !quoteOpen {
					r = '”'
				}
			case width == WidthFull && fullMarks[r] != 0 && (r != '.' || periods[i]):
				r = fullMarks[r]
				// Full-width marks carry their own spacing.
				skipSpace = r != '（'
			case width == WidthHalf && halfMarks[r] != 0:
				r = halfMarks[r]
				out.WriteRune(r)
				// Half-width marks before a Latin letter or digit need a space.
				if strings.ContainsRune(",.;:?!)", r) && i+1 < len(chars) && !protected[i+1] && (unicode.IsLetter(chars[i+1]) || unicode.IsDigit(chars[i+1])) && !isWideRune(chars[i+1]) {
					out.WriteRune(' ')
				}
				continue
			}
			out.WriteRune(r)
		}
		chars, protected = nil, nil
	}
	appendText := func(s string, markup bool) {
		for _, r := range s {
			if r == '\n' {
				flush()
				out.WriteRune(r)
				continue
			}
			chars = append(chars, r)
			protected = append(protected, markup)
		}
	}
	at := 0
	for _, span := range punctuationMarkup.FindAllStringIndex(text, -1) {
		appendText(text[at:span[0]], false)
		tag := text[span[0]:span[1]]
		if tag == `\N` || tag == `\n` {
			flush()
			out.WriteString(tag)
		} else {
			appendText(tag, true)
		}
		at = span[1]
	}
	appendText(text[at:], false)
	flush()
	return out.String()
}

// digitSeparator is a comma, colon or point between digits: 1,000 and 10:30.
func digitSeparator(chars []rune, i int) bool {
	return strings.ContainsRune(",:.，：。", chars[i]) && i > 0 && i+1 < len(chars) && unicode.IsDigit(chars[i-1]) && unicode.IsDigit(chars[i+1])
}

// isWideRune is a CJK ideograph, kana or hangul syllable.
func isWideRune(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func closingPunctuation(r rune) bool {
	return unicode.In(r, unicode.Pe, unicode.Pf) || r == '"' || r == '\''
}
