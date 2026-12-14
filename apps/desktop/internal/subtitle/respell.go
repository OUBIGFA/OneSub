package subtitle

import (
	"slices"
	"strings"
	"unicode"
)

// ReplaceTexts writes new texts into cues by index without changing their
// timing. Word evidence follows the text: each word keeps its clock and takes
// the new characters aligned with its old ones. A cue whose words cannot
// spell the new text loses its words and keeps cue-level timing. The returned
// sidecar holds the same evidence, so attaching it again matches the cues.
func ReplaceTexts(doc Document, evidence []byte, texts map[int]string) (Document, []byte, error) {
	out := doc
	out.Cues = slices.Clone(doc.Cues)
	changed := []Cue{}
	for i, text := range texts {
		if i < 0 || i >= len(out.Cues) || out.Cues[i].Text == text {
			continue
		}
		out.Cues[i] = respell(out.Cues[i], text)
		changed = append(changed, out.Cues[i])
	}
	if len(changed) == 0 || len(evidence) == 0 {
		return out, evidence, nil
	}
	words, err := ParseOneAsrWords(evidence)
	if err != nil {
		return Document{}, nil, err
	}
	kept := []Word{}
	for _, word := range words {
		if !slices.ContainsFunc(changed, func(c Cue) bool { return word.StartMs >= c.StartMs && word.EndMs <= c.EndMs }) {
			kept = append(kept, word)
		}
	}
	for _, cue := range changed {
		kept = append(kept, cue.Words...)
	}
	slices.SortStableFunc(kept, func(a, b Word) int { return int(a.StartMs - b.StartMs) })
	data, err := MarshalOneAsrWords(kept)
	return out, data, err
}

func respell(cue Cue, text string) Cue {
	old := cue.Text
	cue.Text = text
	if len(cue.Words) == 0 {
		return cue
	}
	words := cue.Words
	cue.Words = nil
	if cue.TimingQuality == "aligned" {
		cue.TimingQuality = "cue_boundary"
	}
	spelled := ""
	for _, w := range words {
		spelled += w.Text
	}
	if !strings.HasSuffix(old, spelled) || strings.TrimSpace(old[:len(old)-len(spelled)]) != "" {
		return cue
	}
	from, to := []rune(old), []rune(text)
	if len(from)*len(to) > 4_000_000 {
		return cue
	}
	at := alignRunes(from, to)
	// Word boundaries in runes of the old text, first word's start included.
	bounds := []int{len(from) - len([]rune(spelled))}
	for _, w := range words {
		bounds = append(bounds, bounds[len(bounds)-1]+len([]rune(w.Text)))
	}
	result := []Word{}
	for i, w := range words {
		start, end := at[bounds[i]], at[bounds[i+1]]
		if i == 0 && bounds[0] == 0 {
			start = 0
		}
		if i == len(words)-1 {
			end = len(to)
		}
		w.Text = string(to[start:end])
		switch {
		case w.Text != "":
			result = append(result, w)
		case len(result) > 0:
			// A word whose characters are gone lends its time to the one before.
			result[len(result)-1].EndMs = max(result[len(result)-1].EndMs, w.EndMs)
		}
	}
	if len(result) == 0 {
		return cue
	}
	spelled = ""
	for _, w := range result {
		spelled += w.Text
	}
	if !strings.HasSuffix(text, spelled) || strings.TrimFunc(text[:len(text)-len(spelled)], unicode.IsSpace) != "" {
		return cue
	}
	cue.Words, cue.TimingQuality = result, "aligned"
	return cue
}

// alignRunes maps each position of from to a position of to through their
// longest common subsequence. Text inserted before an old character belongs
// to the word before it; a replaced character maps to its replacement.
func alignRunes(from, to []rune) []int {
	n, m := len(from), len(to)
	lcs := make([][]int32, n+1)
	for i := range lcs {
		lcs[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if from[i] == to[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	at := make([]int, n+1)
	i, j := 0, 0
	for i < n {
		switch {
		case j < m && from[i] == to[j]:
			at[i] = j
			i, j = i+1, j+1
		case j == m || lcs[i+1][j] >= lcs[i][j+1]:
			at[i] = j
			i++
		default:
			j++
		}
	}
	at[n] = m
	return at
}
