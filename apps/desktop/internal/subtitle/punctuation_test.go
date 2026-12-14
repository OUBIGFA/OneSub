package subtitle

import "testing"

func TestPunctuationOptions(t *testing.T) {
	for _, tc := range []struct {
		text, want string
		options    PunctuationOptions
	}{
		{"First. Next。 End．", "First, Next， End,", PunctuationOptions{ReplacePeriods: true}},
		{"First. Next。 End．", "First, Next， End", PunctuationOptions{ReplacePeriods: true, StripTrailing: true}},
		{"Really? 真的吗？", "Really? 真的吗？", PunctuationOptions{StripTrailing: true, Keep: "?"}},
		{"First. Next.", "First. Next.", PunctuationOptions{}},
		{"3.14。然后。", "3.14，然后，", PunctuationOptions{ReplacePeriods: true}},
		{"<i>First. Next.</i>", "<i>First, Next</i>", PunctuationOptions{ReplacePeriods: true, StripTrailing: true}},
		{`{\fs12.5}First. Next.\NSecond。Next。`, `{\fs12.5}First, Next\NSecond，Next`, PunctuationOptions{ReplacePeriods: true, StripTrailing: true}},
		{`<a href="https://example.test">First. Next.</a>`, `<a href="https://example.test">First, Next,</a>`, PunctuationOptions{ReplacePeriods: true}},
		{"他说“好的。”", "他说“好的，”", PunctuationOptions{ReplacePeriods: true}},
		{"他说“好的。”", "他说“好的”", PunctuationOptions{StripTrailing: true}},
		{"...", "...", PunctuationOptions{ReplacePeriods: true, StripTrailing: true}},
		{"Done.\r\nNext。", "Done\nNext", PunctuationOptions{StripTrailing: true}},
	} {
		if got := tc.options.Apply(tc.text); got != tc.want {
			t.Errorf("%q => %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestPunctuationWidth(t *testing.T) {
	full, half := PunctuationOptions{Width: WidthFull}, PunctuationOptions{Width: WidthHalf}
	for _, tc := range []struct {
		text, want string
		options    PunctuationOptions
	}{
		{"你好, 世界. 真的吗? 好!", "你好，世界。真的吗？好！", full},
		{"他说: \"来(这里)\"", "他说：“来（这里）”", full},
		{"Hello, world.", "Hello, world.", full},
		{"价格1,000元, 时间10:30, 版本3.14, 网址https://a.test/x,y", "价格1,000元，时间10:30，版本3.14，网址https://a.test/x,y", full},
		{"等等...好", "等等...好", full},
		{"<i>你好,</i>{\b1}世界.", "<i>你好，</i>{\b1}世界。", full},
		{"你好，世界。真的吗？好！", "你好,世界.真的吗?好!", half},
		{"Hello，world。", "Hello, world.", half},
		{"他说：“好的（对）”", "他说:\"好的(对)\"", half},
		{"First. 你好.", "First，你好", PunctuationOptions{Width: WidthFull, ReplacePeriods: true, StripTrailing: true}},
	} {
		if got := tc.options.Apply(tc.text); got != tc.want {
			t.Errorf("%q => %q, want %q", tc.text, got, tc.want)
		}
		if got := tc.options.Apply(tc.options.Apply(tc.text)); got != tc.options.Apply(tc.text) {
			t.Errorf("%q is not stable: %q", tc.text, got)
		}
	}
}
