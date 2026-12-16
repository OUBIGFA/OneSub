package subtitle

import "testing"

func TestRemoveFillersKeepsWordsWithMeaning(t *testing.T) {
	for in, want := range map[string]string{
		"嗯，我们开始吧":          "我们开始吧",
		"我们，嗯，开始":          "我们，开始",
		"呃呃，好的":            "好的",
		"好啊，这个金额不对":        "好啊，这个金额不对",
		"那个，就是这样":          "那个，就是这样",
		"Um, uh, let's go": "let's go",
		"So, um, we start": "So, we start",
		"an umbrella":      "an umbrella",
		"えーと、始めます":         "始めます",
		"嗯":                "嗯",
	} {
		if got := RemoveFillers(in); got != want {
			t.Errorf("RemoveFillers(%q) = %q, want %q", in, got, want)
		}
	}
	for text, want := range map[string]bool{"嗯": true, "Um.": true, "呃，啊": true, "好啊": false, "umbrella": false, "": false} {
		if IsFiller(text) != want {
			t.Errorf("IsFiller(%q) = %v", text, !want)
		}
	}
}
