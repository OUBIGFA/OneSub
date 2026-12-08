package subtitle

import (
	"context"
	"strings"
	"testing"
)

// Check the actual subtitle boundary, source envelope and per-word clocks.
func TestEnglishSubtitleKeepsWholeClauseOpener(t *testing.T) {
	for _, tc := range []struct{ left, right string }{
		{"The crew can read the map from the sheltered deck", "even when the rain covers most of the windows."},
		{"We can move the youngest seedlings into the garden", "only if the temperature stays above freezing overnight."},
		{"You should check the pressure in the main supply line", "just before the second pump begins its morning cycle."},
		{"We had to cancel the outdoor recording session", "especially because the wind was picking up near the coast."},
		{"We took a closer look at the support brackets", "that can't carry the additional weight of the rear panel."},
		{"The diagram shows several narrow service passages", "that you can reach from the stairs at the end of the hall."},
		{"The new cabinet was designed by a small team of engineers", "who had worked on earlier versions of the instrument."},
		{"We can now inspect the second set of recording instruments", "which the technicians calibrated earlier this morning."},
		{"We checked the large steel frame above the entrance", "on which the entire wooden staircase rests during the winter."},
	} {
		t.Run(tc.right, func(t *testing.T) {
			cue := punctuatedRecognitionCue(tc.left + " " + tc.right)
			out, err := SegmentRecognition(context.Background(), Document{Format: "srt", Cues: []Cue{cue}})
			if err != nil {
				t.Fatal(err)
			}
			var parts []string
			var words []Word
			for _, c := range out.Cues {
				parts = append(parts, c.Text)
				words = append(words, c.Words...)
			}
			if len(parts) != 2 || parts[0] != tc.left || parts[1] != tc.right {
				t.Fatalf("unexpected boundary: %q", parts)
			}
			assertSplitEnvelope(t, cue, out.Cues)
			assertWordClockAfterPadding(t, words, cue.Words)
		})
	}
}

func TestEnglishSubtitleProtectsUnusableClauseEdge(t *testing.T) {
	// The recognizer timed the first word of the opener together with the
	// previous word. A tempting pause *inside* the opener cannot replace the
	// missing clock at its left edge. Another measured cut is available.
	for _, tc := range []struct{ phrase, text string }{
		{"even when", "We can inspect the entire platform from the observation deck even when we cannot reach the other end of the station."},
		{"that you", "We can carefully inspect all the service passages that you can reach from the stairs opposite the station entrance."},
	} {
		cue := punctuatedRecognitionCue(tc.text)
		for i := range cue.Words {
			if strings.TrimSpace(cue.Words[i].Text) != strings.Fields(tc.phrase)[0] {
				continue
			}
			cue.Words[i-1].Text += cue.Words[i].Text
			cue.Words[i-1].EndMs = cue.Words[i].EndMs
			cue.Words = append(cue.Words[:i], cue.Words[i+1:]...)
			for j := i; j < len(cue.Words); j++ {
				cue.Words[j].StartMs += 500
				cue.Words[j].EndMs += 500
			}
			cue.EndMs += 500
			break
		}
		doc, err := SegmentRecognition(context.Background(), Document{Format: "srt", Cues: []Cue{cue}})
		if err != nil {
			t.Fatal(err)
		}
		assertSplitEnvelope(t, cue, doc.Cues)
		found := false
		var words []Word
		for _, part := range doc.Cues {
			found = found || strings.Contains(part.Text, tc.phrase)
			words = append(words, part.Words...)
		}
		if !found {
			t.Fatalf("split %q at an internal pause: %v", tc.phrase, doc.Cues)
		}
		assertWordClockAfterPadding(t, words, cue.Words)
	}
}

func TestEnglishSubtitleKeepsIndependentUses(t *testing.T) {
	for _, pair := range [][2]string{
		{"The two rows of tiles have to stay perfectly even", "when the heavy cabinet is lowered into position."},
		{"Our records give us enough evidence to confirm that", "when the final inspection report arrives from the laboratory."},
	} {
		cue := punctuatedRecognitionCue(strings.Join(pair[:], " "))
		doc, err := SegmentRecognition(context.Background(), Document{Format: "srt", Cues: []Cue{cue}})
		if err != nil || len(doc.Cues) != 2 || doc.Cues[0].Text != pair[0] || doc.Cues[1].Text != pair[1] {
			t.Fatalf("independent use: %v %v", doc.Cues, err)
		}
	}
}
