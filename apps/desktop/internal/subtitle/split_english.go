package subtitle

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/jdkato/prose/v3/tag"
	"github.com/jdkato/prose/v3/tokenize"
)

var englishSplitTokenizer = tokenize.New()
var englishSplitTagger = sync.OnceValue(func() *tag.Tagger {
	tagger, err := tag.New()
	if err != nil {
		panic(fmt.Errorf("invalid embedded English split model: %w", err))
	}
	return tagger
})

// English-only models must not assign grammatical constraints to every
// space-separated language. Require Latin text and several English function
// words; ambiguous short/non-English lanes retain their Unicode boundaries.
func englishSplitText(text string) bool {
	for _, r := range text {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			return false
		}
	}
	anchors, strong := 0, false
	for _, word := range strings.Fields(text) {
		word = strings.ToLower(strings.TrimFunc(word, unicode.IsPunct))
		switch word {
		case "the", "a", "an", "we", "you", "they", "he", "she", "it", "is", "are", "was", "were", "has", "have", "had", "this", "that", "these", "those", "will", "would", "should", "could", "and", "but", "because", "with", "from", "of", "to", "our", "their", "your":
			anchors++
		}
		switch word {
		case "the", "we", "you", "they", "she", "is", "are", "was", "were", "these", "those", "will", "would", "should", "could", "with", "our", "their", "your", "have", "had", "because":
			strong = true
		}
	}
	return strong && anchors >= 2
}

// POS tags describe local phrase structure, not a full syntactic parse. Lock
// determiner/modifier/noun and auxiliary/predicate connections; keep ordinary
// verb/object and subject/predicate boundaries available with a soft cost.
// The model never emits text or timing and cannot reopen protected literals.
func protectEnglishPhrases(text string, ws *splitAnalysis) {
	if !englishSplitText(text) {
		return
	}
	tokens := englishSplitTokens(text)
	// A relative clause may be a useful split, but is often a short noun
	// modifier. Offer its left edge to the length/pause planner without forcing
	// every relative into a new cue. In both kinds of opener the internal
	// boundaries stay locked, including in the lexical fallback.
	for i := range tokens {
		length := englishClauseMarker(tokens, i)
		if length == 0 {
			length = englishRelativeOpener(tokens, i)
		}
		if length > 0 && i+length < len(tokens) {
			blockEnglishGap(ws, tokens[i].End(), tokens[i+length].Start)
			if i > 0 {
				from, _ := slices.BinarySearch(ws.bytes, tokens[i-1].End())
				to, _ := slices.BinarySearch(ws.bytes, tokens[i].Start)
				for cut := from; cut <= to; cut++ {
					ws.clauseHeads[cut] = true
				}
			}
		}
		if n := englishProtectedOperators.match(tokens, i); n > 0 {
			blockEnglishGap(ws, tokens[i].End(), tokens[i+n-1].Start)
		}
	}
	for i := 1; i < len(tokens); i++ {
		left, right := tokens[i-1], tokens[i]
		gap := text[left.End():right.Start]
		if gap == "" || strings.TrimSpace(gap) != "" {
			continue
		}
		l, r := left.Tag, right.Tag
		noun := func(s string) bool { return strings.HasPrefix(s, "NN") }
		adjective := func(s string) bool { return strings.HasPrefix(s, "JJ") }
		verb := func(s string) bool { return strings.HasPrefix(s, "VB") }
		adverb := func(s string) bool { return strings.HasPrefix(s, "RB") }
		bind := (l == "DT" || l == "PDT" || l == "PRP$" || l == "POS" || l == "CD") && (noun(r) || adjective(r) || r == "CD")
		bind = bind || adjective(l) && (adjective(r) || noun(r)) || noun(l) && noun(r)
		bind = bind || (l == "MD" || l == "TO") && (verb(r) || adverb(r))
		bind = bind || (l == "PRP" || l == "EX") && (verb(r) || r == "MD" || adverb(r))
		bind = bind || adverb(l) && (verb(r) || adjective(r) || adverb(r)) || verb(l) && r == "RP"
		bind = bind || verb(l) && (r == "IN" || r == "TO")
		// Written-out numbers are one value even if the POS tagger labels
		// one component as an adjective. Units belong to that value too.
		bind = bind || englishNumberWord(left.Text) && (englishNumberWord(right.Text) || slices.Contains([]string{"percent", "percentage", "degrees", "degree"}, strings.ToLower(right.Text)))
		if strings.EqualFold(right.Text, "and") && englishNumberWord(left.Text) && i+1 < len(tokens) && englishNumberWord(tokens[i+1].Text) {
			bind = true
		}
		if strings.EqualFold(left.Text, "and") && i >= 2 && englishNumberWord(tokens[i-2].Text) && englishNumberWord(right.Text) {
			bind = true
		}
		// Taggers may label a phrasal particle as an adverb or preposition.
		// Keep the verb + particle + preposition chain together in that case.
		if verb(l) && (r == "RP" || r == "IN" || adverb(r)) && i+1 < len(tokens) && (tokens[i+1].Tag == "IN" || tokens[i+1].Tag == "TO") {
			bind = true
		}
		auxiliary := slices.Contains([]string{"am", "is", "are", "was", "were", "be", "been", "being", "have", "has", "had", "do", "does", "did", "'s", "’s", "'re", "’re", "'ve", "’ve"}, strings.ToLower(left.Text))
		bind = bind || auxiliary && (verb(r) || adverb(r) || adjective(r))
		from, _ := slices.BinarySearch(ws.bytes, left.End())
		to, _ := slices.BinarySearch(ws.bytes, right.Start)
		// Degree phrases use a noun-shaped "bit" as a modifier. Preserve
		// "a (little) bit too bright" just as ordinary adverb/adjective chains.
		if i >= 2 && strings.EqualFold(left.Text, "bit") && (adverb(r) || adjective(r)) {
			previous := strings.ToLower(tokens[i-2].Text)
			bind = bind || previous == "a" || (previous == "little" || previous == "tiny") && i >= 3 && strings.EqualFold(tokens[i-3].Text, "a")
		}
		for cut := from; cut <= to; cut++ {
			if ws.clauseHeads[cut] { // a clause can follow a verb or another noun phrase
				continue
			}
			if bind {
				ws.blocked[cut] = true
			} else if verb(l) && (r == "DT" || r == "PRP$" || noun(r)) || noun(l) && (verb(r) || r == "MD") {
				ws.phraseCosts[cut] += 16
			}
		}
	}
}

func englishNumberWord(text string) bool {
	switch strings.ToLower(text) {
	case "zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety", "hundred", "thousand", "million", "billion", "trillion", "point":
		return true
	}
	return false
}

func blockEnglishGap(ws *splitAnalysis, fromByte, toByte int) {
	from, _ := slices.BinarySearch(ws.bytes, fromByte)
	to, _ := slices.BinarySearch(ws.bytes, toByte)
	for cut := from; cut <= to; cut++ {
		ws.blocked[cut] = true
	}
}

// Independently expressed grammar categories; not an imported collocation
// dictionary. See the dated source review in the splitting integration notes.
var englishClauseOperators = indexEnglishPhrases(
	"as soon as", "as long as", "so long as", "in order that", "in order to", "so as to",
	"on condition that", "as if", "as though", "now that",
	"provided that", "providing that", "in case", "so that", "so because", "so if", "so when",
)
var englishProtectedOperators = indexEnglishPhrases(
	"because of", "in spite of", "in front of", "as well as", "instead of", "according to",
	"not only", "but also", "rather than", "such as", "kind of", "sort of", "a little", "a tiny",
	"look forward to", "take care of",
)

type englishPhrases map[string][][]string

// Compile the small grammar once. Matching the longest phrase from its first
// token avoids repeatedly tokenizing the grammar for every word in a lecture.
func indexEnglishPhrases(phrases ...string) englishPhrases {
	index := make(englishPhrases)
	for _, phrase := range phrases {
		words := strings.Fields(phrase)
		index[words[0]] = append(index[words[0]], words)
	}
	return index
}

func (p englishPhrases) match(tokens []tokenize.Token, i int) int {
	longest := 0
	for _, phrase := range p[strings.ToLower(tokens[i].Text)] {
		if len(phrase) <= longest || i+len(phrase) > len(tokens) {
			continue
		}
		j := 1 // the first token selected this group
		for j < len(phrase) && strings.EqualFold(tokens[i+j].Text, phrase[j]) {
			j++
		}
		if j == len(phrase) {
			longest = j
		}
	}
	return longest
}

// Return the complete opener, only with evidence of a following clause/action.
// Ambiguous temporal words such as "after lunch" are prepositions, not clauses.
func englishClauseMarker(tokens []tokenize.Token, i int) int {
	// Scoping adverbs travel with the whole temporal, conditional or causal
	// clause. Require the same following predicate as the unmodified opener.
	if i+2 < len(tokens) && englishClauseModifier(tokens, i) {
		switch strings.ToLower(tokens[i+1].Text) {
		case "if", "when", "while", "before", "after", "because", "though", "as", "since", "until":
			if n := englishClauseCore(tokens, i+1); n > 0 {
				return n + 1
			}
		}
	}
	return englishClauseCore(tokens, i)
}

func englishClauseCore(tokens []tokenize.Token, i int) int {
	if n := englishClauseOperators.match(tokens, i); n > 0 && englishClauseOpening(tokens[i+n:]) {
		return n
	}
	if i+1 >= len(tokens) {
		return 0
	}
	word := strings.ToLower(tokens[i].Text)
	if word == "so" && englishResultSo(tokens, i) {
		return 1
	}
	switch word {
	case "and", "or", "but", "nor", "yet", "because", "although", "though", "while", "whereas", "unless", "if", "when", "before", "after", "since", "until", "once", "as", "whether", "provided", "providing",
		"however", "therefore", "nevertheless", "nonetheless", "moreover", "furthermore", "otherwise", "meanwhile", "then", "anyway":
		if englishClauseOpening(tokens[i+1:]) {
			return 1
		}
	}
	return 0
}

func englishClauseModifier(tokens []tokenize.Token, i int) bool {
	switch strings.ToLower(tokens[i].Text) {
	case "just", "only", "especially", "particularly":
		return true
	case "even":
		// The tagger also labels predicative "perfectly even" as an adverb.
		// A linking verb (or "break even") supplies evidence for the left cue.
		j := i - 1
		for j >= 0 && strings.HasPrefix(tokens[j].Tag, "RB") {
			j--
		}
		if j >= 0 {
			switch strings.ToLower(tokens[j].Text) {
			case "be", "is", "was", "were", "are", "been", "stay", "stays", "stayed", "remain", "remains", "remained", "break", "breaks", "broke", "broken":
				return false
			}
		}
		return !strings.HasPrefix(tokens[i].Tag, "JJ")
	}
	return false
}

// Check both sides: a noun can have a relative clause, and a verb can take a
// content clause. In either case the following predicate distinguishes these
// from standalone "that". A fronted preposition travels with "which/whom".
func englishRelativeOpener(tokens []tokenize.Token, i int) int {
	if i == 0 || i+1 >= len(tokens) {
		return 0
	}
	end := i
	if tokens[i].Tag == "IN" || tokens[i].Tag == "TO" {
		next := strings.ToLower(tokens[i+1].Text)
		if next == "which" || next == "whom" {
			end++
		}
	}
	switch strings.ToLower(tokens[end].Text) {
	case "that", "which", "who", "whom", "whose", "where":
	default:
		return 0
	}
	left := tokens[i-1].Tag
	if !strings.HasPrefix(left, "NN") && !strings.HasPrefix(left, "VB") && left != "PRP" && left != "CD" {
		return 0
	}
	// "on which the carriage rests" already identifies the clause even if
	// a local tagger reads the ambiguous "rests" as a plural noun.
	if end > i && end+1 < len(tokens) && englishSubjectStart(tokens[end+1].Tag) {
		return end - i + 1
	}
	if englishClauseOpening(tokens[end+1:]) {
		return end - i + 1
	}
	return 0
}

// "So" introducing a result/restart differs from degree modifiers such as
// "so bright" and "so much brighter". Keep a following causal opener with it.
func englishResultSo(tokens []tokenize.Token, i int) bool {
	if !strings.EqualFold(tokens[i].Text, "so") || i+1 >= len(tokens) {
		return false
	}
	next := strings.ToLower(tokens[i+1].Text)
	if next == "because" || next == "if" || next == "when" {
		return true
	}
	return englishClauseOpening(tokens[i+1:])
}

func englishSplitTokens(text string) []tokenize.Token {
	tokens := englishSplitTokenizer.Tokenize(text)
	// Reset the model's previous-tag context at sentence punctuation.
	start := 0
	for i, token := range tokens {
		if strings.ContainsAny(token.Text, ".!?") && len(token.Text) == 1 || i == len(tokens)-1 {
			englishSplitTagger().TagTokens(tokens[start : i+1])
			start = i + 1
		}
	}
	return tokens
}

func englishClauseOpening(tokens []tokenize.Token) bool {
	i := 0
	for i < len(tokens) && strings.HasPrefix(tokens[i].Tag, "RB") {
		i++
	}
	if i == len(tokens) {
		return false
	}
	first := tokens[i].Tag
	if strings.HasPrefix(first, "VB") || first == "MD" {
		return true
	}
	// An explicit noun subject needs a finite predicate. An infinitive in
	// "models and textures to download" does not make it a new clause.
	if !englishSubjectStart(first) {
		return false
	}
	for _, t := range tokens[i+1:] {
		switch t.Tag {
		case "VBP", "VBZ", "VBD", "MD":
			return true
		case "TO", "IN", "CC", ".", ",", ":":
			return false
		}
	}
	return false
}

func englishSubjectStart(tag string) bool {
	return tag == "DT" || tag == "PRP$" || tag == "PRP" || tag == "EX" || strings.HasPrefix(tag, "NN")
}
