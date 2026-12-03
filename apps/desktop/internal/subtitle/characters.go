package subtitle

import (
	"unicode"

	"github.com/go-text/typesetting/segmenter"
)

// CharacterCount counts visible graphemes, excluding punctuation and spacing.
// Formatting tags do not turn a one-character caption into a longer caption.
func CharacterCount(text string) int {
	var seg segmenter.Segmenter
	seg.Init([]rune(visibleReadingText(text)))
	it := seg.GraphemeIterator()
	count := 0
	for it.Next() {
		r := it.Grapheme().Text[0]
		if !unicode.IsPunct(r) && !unicode.IsSpace(r) && !unicode.IsControl(r) && !unicode.Is(unicode.Cf, r) {
			count++
		}
	}
	return count
}
