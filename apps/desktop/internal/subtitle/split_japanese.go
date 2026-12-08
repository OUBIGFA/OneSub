package subtitle

import (
	"strings"
	"unicode"
)

// BudouX predicts bunsetsu (phrases). Several bunsetsu can still belong to
// one compound particle or auxiliary. Mask their insides without weakening a
// learned no-break or crossing intervening punctuation.
var japaneseGrammarSpans = strings.Fields("について に対して に基づいて によって にもかかわらず にも関わらず ことができ こともでき ことが出来 ことも出来 なければなら なくてはなら かもしれ かも知れ")

func protectJapanesePhrases(text string, ws *splitAnalysis) {
	for i := 0; i < len(ws.runes); i++ {
		right := text[ws.bytes[i]:]
		for _, span := range japaneseGrammarSpans {
			if !strings.HasPrefix(right, span) {
				continue
			}
			end := ws.bytes[i] + len(span)
			for j := i + 1; ws.bytes[j] < end; j++ {
				ws.blocked[j] = true
			}
		}
		// In e.g. USBに接続, に begins the case marking on USB. A kana word
		// like はじめ is not inferred to be a particle just from its first rune.
		if i > 0 && (unicode.Is(unicode.Latin, ws.runes[i-1]) || unicode.IsDigit(ws.runes[i-1])) && strings.ContainsRune("をにがはへのもと", ws.runes[i]) && i+1 < len(ws.runes) && unicode.In(ws.runes[i+1], unicode.Han, unicode.Katakana) {
			ws.blocked[i] = true
		}
		left := text[:ws.bytes[i]]
		for _, ending := range []string{"けれども", "ましたが", "ますが", "ですが", "なので"} {
			if strings.HasSuffix(left, ending) {
				ws.clauseHeads[i] = true
				break
			}
		}
	}
}
