package transcribe

import "testing"

func TestResultPreservesTextAndRejectsMissingTiming(t *testing.T) {
	for _, r := range []Result{
		{Text: "Hello, world!", Words: []Word{{Text: "Hello", StartMs: 100, EndMs: 400}, {Text: "world", StartMs: 500, EndMs: 900}}},
		{Text: "你好，世界！", Words: []Word{{Text: "你好", StartMs: 100, EndMs: 400}, {Text: "世界", StartMs: 500, EndMs: 900}}},
		{Text: "昆虫是动物", Words: []Word{{Text: "昆", StartMs: 100, EndMs: 250}, {Text: "虫", StartMs: 250, EndMs: 400}, {Text: "是", StartMs: 400, EndMs: 500}, {Text: "动物", StartMs: 500, EndMs: 900}}},
		{Text: "こんにちは、世界", Words: []Word{{Text: "こんにちは", StartMs: 100, EndMs: 400}, {Text: "世界", StartMs: 500, EndMs: 900}}},
		{Text: "مرحبا بالعالم", Words: []Word{{Text: "مرحبا", StartMs: 100, EndMs: 400}, {Text: "بالعالم", StartMs: 500, EndMs: 900}}},
	} {
		words, err := r.TimedWords(1000)
		if err != nil {
			t.Fatal(err)
		}
		text := ""
		for _, w := range words {
			text += w.Text
		}
		if text != r.Text {
			t.Fatalf("%q != %q", text, r.Text)
		}
		if r.Text == "Hello, world!" && words[0].Text != "Hello," {
			t.Fatal("closing punctuation moved to next word", words)
		}
	}
	for _, r := range []Result{
		{Text: "hello"},
		{Text: "hello missing", Words: []Word{{Text: "hello", StartMs: 1, EndMs: 20}}},
		{Text: "hello", Words: []Word{{Text: "hello", StartMs: -1, EndMs: 20}}},
		{Text: "hello", Words: []Word{{Text: "hello", StartMs: 1, EndMs: 1001}}},
		{Text: "hello", Words: []Word{{Text: "hello", StartMs: 20, EndMs: 1}}},
	} {
		if _, err := r.TimedWords(1000); err == nil {
			t.Fatal("accepted invalid word evidence", r)
		}
	}
}
