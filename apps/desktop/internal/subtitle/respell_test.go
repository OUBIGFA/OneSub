package subtitle

import "testing"

func TestReplaceTextsKeepsTimingAndWordEvidence(t *testing.T) {
	words := []Word{{"我们", 0, 400}, {"再", 400, 600}, {"这里", 600, 900}, {"。", 900, 1000}, {"Next", 2000, 2400}, {" one.", 2400, 2900}}
	evidence, err := MarshalOneAsrWords(words)
	if err != nil {
		t.Fatal(err)
	}
	doc := Document{Format: "srt", Cues: []Cue{{ID: "a", StartMs: 0, EndMs: 1000, Text: "我们再这里。"}, {ID: "b", StartMs: 2000, EndMs: 3000, Text: "Next one."}}}
	doc, _, err = AttachOneAsrWords(doc, evidence)
	if err != nil {
		t.Fatal(err)
	}
	got, sidecar, err := ReplaceTexts(doc, evidence, map[int]string{0: "我们在这里", 1: "Next one."})
	if err != nil {
		t.Fatal(err)
	}
	cue := got.Cues[0]
	if cue.Text != "我们在这里" || cue.StartMs != 0 || cue.EndMs != 1000 || len(cue.Words) != 3 || cue.Words[2].Text != "这里" || cue.Words[1].Text != "在" || cue.Words[1].StartMs != 400 || cue.Words[2].EndMs != 1000 {
		t.Fatalf("respelled cue = %q %+v", cue.TimingQuality, cue.Words)
	}
	again, warnings, err := AttachOneAsrWords(Document{Format: "srt", Cues: []Cue{{ID: "a", StartMs: 0, EndMs: 1000, Text: cue.Text}, {ID: "b", StartMs: 2000, EndMs: 3000, Text: "Next one."}}}, sidecar)
	if err != nil || len(warnings) != 0 || len(again.Cues[0].Words) != 3 || len(again.Cues[1].Words) != 2 {
		t.Fatalf("sidecar no longer matches: %v %v %+v", err, warnings, again.Cues)
	}
	if got.Cues[1].Text != "Next one." || len(got.Cues[1].Words) != 2 {
		t.Fatal("an unchanged cue was rewritten", got.Cues[1])
	}
}
