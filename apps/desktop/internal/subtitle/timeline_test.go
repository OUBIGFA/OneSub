package subtitle

import (
	"reflect"
	"testing"
)

func timelineFixture() Document {
	return Document{Format: "srt", Cues: []Cue{
		{ID: "c1", Position: 0, StartMs: 100, EndMs: 2000, Text: "Hello world", OriginalText: "Hello world", Words: []Word{{Text: "Hello", StartMs: 200, EndMs: 800}, {Text: " world", StartMs: 1100, EndMs: 1800}}},
		{ID: "c2", Position: 1, StartMs: 2300, EndMs: 4000, Text: "again", OriginalText: "again"},
	}}
}
func TestResegmentWordCutsKeepOuterBoundariesAndCoverage(t *testing.T) {
	doc := timelineFixture()
	ranges := []SourceRange{{"c1:w0", "c1:w0", "分开完整语义单元"}, {"c1:w1", "c2", "修复跨句悬空词尾"}}
	out, warnings, err := Resegment(doc, ranges)
	if err != nil {
		t.Fatal(err)
	}
	if out.Cues[0].StartMs != 100 || out.Cues[0].EndMs != 1100 || out.Cues[1].StartMs != 1100 || out.Cues[1].EndMs != 4000 || out.Cues[1].Text != "world again" || len(warnings) != 1 {
		t.Fatal(out, warnings)
	}
	if _, err := TimelineAtoms(out); err != nil {
		t.Fatal("resegmented word evidence must remain reusable:", err)
	}
	for i := range out.Cues {
		out.Cues[i].Translated = true
		out.Cues[i].TranslationSource = out.Cues[i].Text
		out.Cues[i].Text = "译文"
	}
	if err := ValidateTranslation(doc, out); err != nil {
		t.Fatal(err)
	}
	out.Cues[0].EndMs++
	if err := ValidateTranslation(doc, out); err == nil {
		t.Fatal("tampered time accepted")
	}
	if doc.Cues[0].Text != "Hello world" || doc.Cues[0].EndMs != 2000 {
		t.Fatal("source mutated")
	}
}
func TestResegmentTrimsSplitTextAndWordsWithoutMutatingSource(t *testing.T) {
	// Whitespace belongs to the source's word coverage, but not to the
	// outside of a newly split subtitle. Trim both representations alike.
	doc := Document{Format: "srt", Cues: []Cue{{
		ID: "c1", StartMs: 0, EndMs: 2000,
		Text: "\u2003Hello\t world\u00a0", OriginalText: "\u2003Hello\t world\u00a0",
		Words: []Word{{Text: "\u2003Hello\t", StartMs: 100, EndMs: 800}, {Text: " world\u00a0", StartMs: 1100, EndMs: 1800}},
	}}}
	wantWords := append([]Word(nil), doc.Cues[0].Words...)
	out, _, err := Resegment(doc, []SourceRange{{"c1:w0", "c1:w0", "split"}, {"c1:w1", "c1:w1", "split"}})
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"Hello", "world"} {
		cue := out.Cues[i]
		if cue.Text != text || cue.OriginalText != text || len(cue.Words) != 1 || cue.Words[0].Text != text || cue.TimingQuality != "aligned" {
			t.Fatalf("split %d: %+v", i, cue)
		}
		if cue.Words[0].StartMs != wantWords[i].StartMs || cue.Words[0].EndMs != wantWords[i].EndMs {
			t.Fatal("word times changed")
		}
	}
	if _, err := TimelineAtoms(out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(doc.Cues[0].Words, wantWords) {
		t.Fatal("source words mutated")
	}
	unchanged, _, err := Resegment(doc, []SourceRange{{"c1:w0", "c1:w1", ""}})
	if err != nil || unchanged.Cues[0].Text != doc.Cues[0].Text || !reflect.DeepEqual(unchanged.Cues[0].Words, wantWords) {
		t.Fatal("untouched cue must retain exact whitespace:", unchanged, err)
	}
}

func TestResegmentRejectsUnsafeRanges(t *testing.T) {
	for name, ranges := range map[string][]SourceRange{
		"missing":       {{"c1:w0", "c1:w1", ""}},
		"duplicate":     {{"c1:w0", "c1:w1", ""}, {"c1:w1", "c2", "bad"}},
		"out-of-bounds": {{"c1:w0", "absent", "bad"}},
		"no-reason":     {{"c1:w0", "c2", ""}},
		"invented-word": {{"c1:w0", "c1:w1", ""}, {"c2:w0", "c2:w1", "bad"}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := Resegment(timelineFixture(), ranges); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	for _, format := range []string{"ass", "ssa", "vtt"} {
		doc := timelineFixture()
		doc.Format = format
		if _, _, err := Resegment(doc, []SourceRange{{"c1", "c2", "merge"}}); err == nil {
			t.Fatal(format)
		}
	}
	for _, lock := range []string{"text", "time", "drawing", "overlap"} {
		doc := timelineFixture()
		doc.Cues[0].Words = nil
		switch lock {
		case "text":
			doc.Cues[0].TextLocked = true
		case "time":
			doc.Cues[0].TimeLocked = true
		case "drawing":
			doc.Cues[0].ReadOnly = true
		case "overlap":
			doc.Cues[1].StartMs = 1500
		}
		if _, _, err := Resegment(doc, []SourceRange{{"c1", "c2", "merge"}}); err == nil {
			t.Fatal(lock)
		}
	}
}
func TestResegmentCrossCuePreservesAlignedWordEvidenceForSmartSplit(t *testing.T) {
	// Merging two ASR cues with verified word timestamps during optimized
	// resegmentation must retain aligned word timing so subsequent SmartSplit
	// aligns to real word boundaries instead of falling back to estimated times.
	doc := Document{Format: "srt", Cues: []Cue{
		{
			ID: "c1", Position: 0, StartMs: 0, EndMs: 4000,
			Text: "So far, we've mainly looked at image processing,", OriginalText: "So far, we've mainly looked at image processing,",
			Words: []Word{
				{Text: "So", StartMs: 0, EndMs: 400},
				{Text: " far,", StartMs: 400, EndMs: 900},
				{Text: " we've", StartMs: 900, EndMs: 1400},
				{Text: " mainly", StartMs: 1400, EndMs: 2000},
				{Text: " looked", StartMs: 2000, EndMs: 2600},
				{Text: " at", StartMs: 2600, EndMs: 2900},
				{Text: " image", StartMs: 2900, EndMs: 3400},
				{Text: " processing,", StartMs: 3400, EndMs: 4000},
			},
			TimingQuality: "aligned",
		},
		{
			ID: "c2", Position: 1, StartMs: 4000, EndMs: 9000,
			Text: "which naturally plays to Affinity's strengths, because all features are in one app.", OriginalText: "which naturally plays to Affinity's strengths, because all features are in one app.",
			Words: []Word{
				{Text: "which", StartMs: 4000, EndMs: 4400},
				{Text: " naturally", StartMs: 4400, EndMs: 5000},
				{Text: " plays", StartMs: 5000, EndMs: 5400},
				{Text: " to", StartMs: 5400, EndMs: 5600},
				{Text: " Affinity's", StartMs: 5600, EndMs: 6300},
				{Text: " strengths,", StartMs: 6300, EndMs: 6900},
				{Text: " because", StartMs: 6900, EndMs: 7300},
				{Text: " all", StartMs: 7300, EndMs: 7600},
				{Text: " features", StartMs: 7600, EndMs: 8100},
				{Text: " are", StartMs: 8100, EndMs: 8300},
				{Text: " in", StartMs: 8300, EndMs: 8500},
				{Text: " one", StartMs: 8500, EndMs: 8700},
				{Text: " app.", StartMs: 8700, EndMs: 9000},
			},
			TimingQuality: "aligned",
		},
	}}
	resegmented, _, err := Resegment(doc, []SourceRange{{FirstAtom: "c1:w0", LastAtom: "c2:w12", Reason: "合并完整意群"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resegmented.Cues) != 1 {
		t.Fatalf("expected 1 merged cue, got %d", len(resegmented.Cues))
	}
	merged := resegmented.Cues[0]
	if merged.TimingQuality != "aligned" || len(merged.Words) != 21 {
		t.Fatalf("cross-cue resegment dropped word timestamps: quality=%q words=%d", merged.TimingQuality, len(merged.Words))
	}
	if _, err := TimelineAtoms(resegmented); err != nil {
		t.Fatalf("merged word coverage invalid: %v", err)
	}
	// Simulate optimized Chinese translation on the merged cue, then SmartSplit.
	merged.Translated = true
	merged.TranslationSource = merged.Text
	merged.Text = "到目前为止，我们主要看的是图像处理，这自然发挥了 Affinity 的优势，因为所有功能都集成在一个应用里"
	resegmented.Cues[0] = merged
	report, err := SmartSplit(t.Context(), resegmented, "opt-split", false, PunctuationOptions{StripTrailing: true, ReplacePeriods: true})
	if err != nil {
		t.Fatal(err)
	}
	if report.Estimated != 0 {
		t.Fatalf("smart split fell back to estimated timing instead of word clock: %+v", report)
	}
	if len(report.Document.Cues) != 2 && len(report.Document.Cues) != 3 {
		t.Fatalf("expected 2 or 3 chunks, got %d: %+v", len(report.Document.Cues), report.Document.Cues)
	}
	if report.Document.Cues[0].Text != "到目前为止，我们主要看的是图像处理" {
		t.Fatalf("unexpected first chunk: %q (all: %+v)", report.Document.Cues[0].Text, report.Document.Cues)
	}
	for _, c := range report.Document.Cues {
		if c.TimingQuality != "aligned" || len(c.Words) == 0 {
			t.Fatalf("split cue lost aligned word timing: %+v", c)
		}
	}
}

func TestOneAsrWordsExactMappingAndFallback(t *testing.T) {
	doc := timelineFixture()
	doc.Cues[0].Words = nil
	raw := []byte(`{"unit":"aligner_token","word_count":3,"words":[{"text":"Hello","start":0.2,"end":0.8},{"text":"world","start":1.1,"end":1.8},{"text":"different","start":2.4,"end":3.8}]}`)
	out, warnings, err := AttachOneAsrWords(doc, raw)
	if err != nil || len(warnings) != 1 || !reflect.DeepEqual(out.Cues[0].Words, timelineFixture().Cues[0].Words) || len(out.Cues[1].Words) != 0 {
		t.Fatal(out, warnings, err)
	}
}
func TestSelectOutputPreservesEditedSourceAndOrder(t *testing.T) {
	doc := Document{Format: "srt", Cues: []Cue{{ID: "c1", Text: "译文", TranslationSource: "corrected source", OriginalText: "raw", Translated: true}}}
	for _, primary := range []string{"source", "translation"} {
		for _, first := range []bool{true, false} {
			out, err := SelectOutput(doc, OutputOptions{Mode: "bilingual", Primary: primary, SourceFirst: first})
			want := "译文\ncorrected source"
			if first {
				want = "corrected source\n译文"
			}
			if err != nil || out.Cues[0].Text != want {
				t.Fatal(out, err)
			}
		}
	}
	out, err := SelectOutput(doc, OutputOptions{Mode: "source"})
	if err != nil || out.Cues[0].Text != "corrected source" {
		t.Fatal(out, err)
	}
	doc.Cues[0].Translated = false
	if _, err := SelectOutput(doc, OutputOptions{Mode: "translation"}); err == nil {
		t.Fatal("missing translation silently filled")
	}
}
