package subtitle

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// Atom is the smallest evidenced source unit. Imported cues have no invented
// word times; only verified word coverage can introduce interior cut points.
type Atom struct {
	ID        string `json:"id"`
	CueID     string `json:"cueId"`
	Text      string `json:"text"`
	StartMs   int64  `json:"startMs"`
	EndMs     int64  `json:"endMs"`
	Protected bool   `json:"protected"`
}

func TimelineAtoms(doc Document) ([]Atom, error) {
	atoms := []Atom{}
	for _, cue := range doc.Cues {
		text := SourceText(cue)
		protected := doc.Format != "srt" || cue.ReadOnly || cue.TextLocked || cue.TimeLocked || strings.ContainsAny(text, "<{\\") || strings.Contains(text, "\n")
		protected = protected || cue.Speaker != nil && (cue.Speaker.Status != "single" || cue.Speaker.Review)
		if len(cue.Words) == 0 || protected {
			atoms = append(atoms, Atom{cue.ID, cue.ID, text, cue.StartMs, cue.EndMs, protected})
			continue
		}
		var all strings.Builder
		for i, word := range cue.Words {
			if strings.TrimSpace(word.Text) == "" || word.StartMs < cue.StartMs || word.EndMs > cue.EndMs || word.EndMs <= word.StartMs || (i > 0 && word.StartMs < cue.Words[i-1].EndMs) {
				return nil, errors.New(locales.ErrAtomWords(cue.ID))
			}
			all.WriteString(word.Text)
			start, end := word.StartMs, cue.EndMs
			if i == 0 {
				start = cue.StartMs
			}
			if i+1 < len(cue.Words) {
				end = cue.Words[i+1].StartMs
			}
			atoms = append(atoms, Atom{fmt.Sprintf("%s:w%d", cue.ID, i), cue.ID, word.Text, start, end, false})
		}
		// Exact source coverage, not ASR spelling guesses or character ratios.
		if all.String() != text {
			return nil, errors.New(locales.ErrAtomText(cue.ID))
		}
	}
	return atoms, nil
}

// Resegment resolves ordered closed ranges into times on the host. It rejects
// missing/duplicate coverage, protected edits, and overlap-crossing joins.
func Resegment(doc Document, ranges []SourceRange) (Document, []string, error) {
	var speakerEvidence speakerIndex
	if doc.Speakers != nil {
		speakerEvidence = newSpeakerIndex(doc.Speakers.Turns)
	}
	atoms, err := TimelineAtoms(doc)
	if err != nil {
		return Document{}, nil, err
	}
	lookup := map[string]int{}
	cues := map[string]Cue{}
	for i, atom := range atoms {
		if _, exists := lookup[atom.ID]; exists {
			return Document{}, nil, errors.New(locales.ErrAtomDuplicate())
		}
		lookup[atom.ID] = i
	}
	for _, cue := range doc.Cues {
		cues[cue.ID] = cue
	}
	out := doc
	out.Cues = []Cue{}
	warnings := []string{}
	next := 0
	for _, r := range ranges {
		first, ok := lookup[r.FirstAtom]
		last, lastOK := lookup[r.LastAtom]
		if !ok || !lastOK || first != next || last < first {
			return Document{}, nil, errors.New(locales.ErrRangeInvalid())
		}
		group := atoms[first : last+1]
		for i := 1; i < len(group); i++ {
			if group[i].CueID != group[i-1].CueID && !SpeakerCompatible(cues[group[i-1].CueID].Speaker, cues[group[i].CueID].Speaker) {
				return Document{}, nil, errors.New("cannot rebuild across a speaker boundary")
			}
		}
		start, end := group[0].StartMs, group[len(group)-1].EndMs
		ids := []string{}
		var text strings.Builder
		words := []Word{}
		allWords := true
		for i, atom := range group {
			if atom.Protected && len(group) != 1 {
				return Document{}, nil, errors.New(locales.ErrRangeProtected())
			}
			var word Word
			hasWord := false
			if _, idxStr, ok := strings.Cut(atom.ID, ":w"); ok {
				var idx int
				if _, err := fmt.Sscanf(idxStr, "%d", &idx); err == nil && idx >= 0 && idx < len(cues[atom.CueID].Words) {
					word = cues[atom.CueID].Words[idx]
					hasWord = true
				}
			}
			if !hasWord {
				allWords = false
			}
			if i > 0 && atom.CueID != group[i-1].CueID {
				if atom.StartMs < group[i-1].EndMs {
					return Document{}, nil, errors.New(locales.ErrRangeOverlap())
				}
				if atom.StartMs > group[i-1].EndMs {
					if strings.TrimSpace(r.Reason) == "" {
						return Document{}, nil, errors.New(locales.ErrRangeGapReason())
					}
					warnings = append(warnings, locales.WarnRangeGap(int(group[i-1].EndMs), int(atom.StartMs), r.Reason))
				}
				// Joined cues are one text: a space between words, none
				// between characters of scripts written without one.
				if spaced(text.String(), atom.Text) {
					text.WriteString(" ")
					if hasWord {
						word.Text = " " + word.Text
					}
				}
			}
			if len(ids) == 0 || ids[len(ids)-1] != atom.CueID {
				ids = append(ids, atom.CueID)
			}
			text.WriteString(atom.Text)
			if hasWord {
				words = append(words, word)
			}
		}
		original := cues[ids[0]]
		unchanged := len(ids) == 1 && start == original.StartMs && end == original.EndMs && text.String() == SourceText(original)
		if !unchanged && strings.TrimSpace(r.Reason) == "" {
			return Document{}, nil, errors.New(locales.ErrRangeReason())
		}
		cue := original
		if !unchanged {
			if doc.Format != "srt" {
				return Document{}, nil, errors.New(locales.ErrRangeFormat())
			}
			// A piece divided out of a cue starts with its first word, not
			// the space before it.
			value := strings.TrimSpace(text.String())
			cue = Cue{ID: fmt.Sprintf("seg-%x", sha256.Sum256([]byte(r.FirstAtom+"/"+r.LastAtom)))[:28], StartMs: start, EndMs: end, Text: value, OriginalText: value, SourceCueIDs: ids, TimingQuality: "cue_boundary"}
			// Retain original word evidence only if every atom in this range has
			// verified word timing; cue-level evidence must not turn into fictional word evidence.
			if allWords && len(words) > 0 {
				// The words still spell the text exactly, trimmed alike.
				words[0].Text = strings.TrimLeftFunc(words[0].Text, unicode.IsSpace)
				words[len(words)-1].Text = strings.TrimRightFunc(words[len(words)-1].Text, unicode.IsSpace)
				var check strings.Builder
				for _, w := range words {
					check.WriteString(w.Text)
				}
				if check.String() == value {
					cue.Words = words
					cue.TimingQuality = "aligned"
				}
			}
		}
		if cue.EndMs <= cue.StartMs {
			return Document{}, nil, errors.New(locales.ErrRangeDuration())
		}
		var manualSpeaker *SpeakerAssignment
		for _, id := range ids {
			if value := cues[id].Speaker; value != nil && value.Manual {
				manualSpeaker = value
				break
			}
		}
		if !unchanged && manualSpeaker != nil {
			// A confirmed identity belongs to the source, not the old model
			// guess. Cross-cue compatibility was checked before rebuilding.
			assignment := *manualSpeaker
			assignment.IDs = append([]string{}, manualSpeaker.IDs...)
			cue.Speaker = &assignment
		} else if doc.Speakers != nil && !unchanged {
			cue.Speaker = speakerEvidence.assign(cue, doc.Speakers.AnalysisID)
		}
		if !cue.ReadOnly && !cue.TextLocked {
			copyRange := r
			cue.SourceRange = &copyRange
		}
		cue.Position = len(out.Cues)
		out.Cues = append(out.Cues, cue)
		next = last + 1
	}
	if next != len(atoms) {
		return Document{}, nil, errors.New(locales.ErrRangeCoverage())
	}
	return out, warnings, nil
}

// ValidateTranslation repeats provenance/locks against the current store, not
// against a report supplied by a model or a stale review window.
// sameCue compares two cues field by field, an empty list equal to none: a
// checkpoint read back from JSON drops empty lists, which mean the same.
func sameCue(a, b Cue) bool {
	for _, c := range []*Cue{&a, &b} {
		if len(c.Words) == 0 {
			c.Words = nil
		}
		if len(c.SourceCueIDs) == 0 {
			c.SourceCueIDs = nil
		}
		if len(c.MergedCueIDs) == 0 {
			c.MergedCueIDs = nil
		}
		if len(c.SplitCueIDs) == 0 {
			c.SplitCueIDs = nil
		}
		if c.Speaker != nil && len(c.Speaker.IDs) == 0 {
			speaker := *c.Speaker
			speaker.IDs = nil
			c.Speaker = &speaker
		}
	}
	return reflect.DeepEqual(a, b)
}

func ValidateTranslation(base, candidate Document, allowMissing ...bool) error {
	if base.Format != candidate.Format || base.Original != candidate.Original {
		return errors.New(locales.ErrTranslationFormat())
	}
	// Direct translations preserve all source metadata, including an existing
	// provenance range. Validate them without rebuilding an identity timeline.
	if len(base.Cues) == len(candidate.Cues) {
		direct := true
		for i, source := range base.Cues {
			got := candidate.Cues[i]
			want := source
			if !source.ReadOnly && !source.TextLocked {
				if len(allowMissing) > 0 && allowMissing[0] && got.MissingTranslation() {
					// Skipping a failed fresh run replaces old answers with source
					// gaps, while still requiring unchanged source metadata.
					want.Text = SourceText(source)
					want.Translated, want.TranslationSource = false, ""
				} else {
					want.TranslationSource, want.Translated, want.Text = SourceText(source), true, got.Text
					if strings.TrimSpace(got.Text) == "" || len(got.Text) > 24000 {
						direct = false
					}
				}
			}
			direct = direct && sameCue(want, got)
		}
		if direct {
			return nil
		}
	}
	atoms, err := TimelineAtoms(base)
	if err != nil {
		return err
	}
	ranges := []SourceRange{}
	for _, cue := range candidate.Cues {
		if cue.SourceRange != nil && !cue.ReadOnly && !cue.TextLocked {
			ranges = append(ranges, *cue.SourceRange)
			continue
		}
		found := []Atom{}
		for _, atom := range atoms {
			if atom.CueID == cue.ID {
				found = append(found, atom)
			}
		}
		if len(found) == 0 {
			return errors.New(locales.ErrTranslationSource())
		}
		ranges = append(ranges, SourceRange{FirstAtom: found[0].ID, LastAtom: found[len(found)-1].ID})
	}
	rebuilt, _, err := Resegment(base, ranges)
	if err != nil {
		return err
	}
	if len(rebuilt.Cues) != len(candidate.Cues) {
		return errors.New(locales.ErrTranslationCount())
	}
	for i, want := range rebuilt.Cues {
		got := candidate.Cues[i]
		if want.ReadOnly || want.TextLocked {
			// Position can move when earlier unlocked cues merge.
			want.Position = got.Position
			if !sameCue(want, got) {
				return errors.New(locales.ErrTranslationLocked())
			}
			continue
		}
		// Explicit skipping accepts an unchanged source gap, not a modified
		// source disguised as an incomplete translation. Coverage and locks
		// above are still checked against the full document.
		if len(allowMissing) > 0 && allowMissing[0] && got.MissingTranslation() {
			want.Text = SourceText(want)
			want.Translated, want.TranslationSource = false, ""
			if !sameCue(want, got) {
				return errors.New(locales.ErrTranslationMetadata())
			}
			continue
		}
		want.TranslationSource = SourceText(want)
		want.Translated = true
		want.Text = got.Text
		if strings.TrimSpace(got.Text) == "" || len(got.Text) > 24000 || !sameCue(want, got) {
			return errors.New(locales.ErrTranslationMetadata())
		}
	}
	return nil
}
