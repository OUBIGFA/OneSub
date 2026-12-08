package subtitle

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Korean orthographic words (eojeol) have internal particles, but dependent
// nouns and auxiliaries are often separate words. Inspect adjacent Hangul
// runs across whitespace only; punctuation resets the grammatical context.
func protectKoreanPhrases(text string, ws *splitAnalysis) {
	prior, left := "", ""
	priorEnd, leftStart, leftEnd := 0, 0, 0
	for i := 0; i < len(ws.runes); {
		if !unicode.Is(unicode.Hangul, ws.runes[i]) {
			if !unicode.IsSpace(ws.runes[i]) {
				prior, left = "", ""
			}
			i++
			continue
		}
		start := i
		for i < len(ws.runes) && unicode.Is(unicode.Hangul, ws.runes[i]) {
			i++
		}
		right := text[ws.bytes[start]:ws.bytes[i]]
		if left != "" {
			// -(으)ㄹ 수 있다/없다 and -(으)ㄴ 적이 있다 are three-word
			// constructions. 수도 on its own can instead mean a capital city.
			auxiliary := strings.HasPrefix(right, "있") || strings.HasPrefix(right, "없")
			joined := auxiliary && (koreanEnding(prior, 8) && koreanNounForm(left, "수") || koreanEnding(prior, 4) && koreanNounForm(left, "적"))
			if joined {
				for cut := priorEnd; cut <= leftStart; cut++ {
					ws.blocked[cut] = true
				}
			}
			if joined || koreanEnding(left, 8) && koreanNounForm(right, "때") || koreanConnective(left) {
				for cut := leftEnd; cut <= start; cut++ {
					ws.blocked[cut] = true
				}
			} else if koreanConnective(right) || koreanClauseEnd(left) {
				for cut := leftEnd; cut <= start; cut++ {
					ws.clauseHeads[cut] = true
				}
			}
		}
		prior, left = left, right
		priorEnd, leftStart, leftEnd = leftEnd, start, i
	}
}

// Unicode's precomposed Hangul syllables store jongseong in 28 positions:
// position 8 is ㄹ (할, 먹을), position 4 is ㄴ (본, 읽은).
func koreanEnding(word string, jongseong rune) bool {
	r, _ := utf8.DecodeLastRuneInString(word)
	return r >= 0xac00 && r <= 0xd7a3 && (r-0xac00)%28 == jongseong
}

var koreanParticles = strings.Fields("가 이 는 은 도 만 에 에도 에는 마다 부터 까지 까지도 밖에 밖에는")

func koreanNounForm(word, noun string) bool {
	ending, ok := strings.CutPrefix(word, noun)
	return ok && (ending == "" || slices.Contains(koreanParticles, ending))
}

func koreanConnective(word string) bool {
	switch word {
	case "하지만", "그러나", "그래서", "따라서", "그리고", "그러면", "그런데", "및", "또는", "혹은":
		return true
	}
	return false
}

func koreanClauseEnd(word string) bool {
	for _, suffix := range []string{"지만", "는데", "으면", "라면", "으므로", "면서"} {
		if len(word) > len(suffix) && strings.HasSuffix(word, suffix) {
			return true
		}
	}
	return false
}
