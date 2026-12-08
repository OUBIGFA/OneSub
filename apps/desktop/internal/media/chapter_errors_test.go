package media

import (
	"strings"
	"testing"
)

// The footer receives this error unchanged, so a mismatch must identify the
// chapter and the actual field values instead of listing every possible cause.
func TestChapterValidationExplainsMismatch(t *testing.T) {
	source := []Chapter{{StartTime: "0", EndTime: "2307", Tags: map[string]string{"title": "Final Touches"}}}
	for _, tc := range []struct {
		name   string
		output []Chapter
		want   []string
	}{
		{"count", nil, []string{"expected 1, got 0"}},
		{"title", []Chapter{{StartTime: "0", EndTime: "2307", Tags: map[string]string{"title": "Renamed"}}}, []string{"Chapter 1", "expected “Final Touches”, got “Renamed”"}},
		{"start", []Chapter{{StartTime: "0.05", EndTime: "2307", Tags: source[0].Tags}}, []string{"Chapter 1", "Final Touches", "start differs: expected 00:00:00.000, got 00:00:00.050"}},
		{"end", []Chapter{{StartTime: "0", EndTime: "2307.390113", Tags: source[0].Tags}}, []string{"Chapter 1", "Final Touches", "end differs: expected 00:38:27.000, got 00:38:27.390"}},
		{"invalid", []Chapter{{StartTime: "0", EndTime: "NaN", Tags: source[0].Tags}}, []string{"1", "Final Touches", "NaN"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateChapters(source, tc.output, 0, false)
			if err == nil {
				t.Fatal("mismatch accepted")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("missing %q in %q", want, err)
				}
			}
		})
	}
	// Clipping a sample changes the expected count, but diagnostics must still
	// identify the original source chapter rather than renumbering its position.
	source = []Chapter{{StartTime: "0", EndTime: "1"}, {StartTime: "2", EndTime: "8", Tags: map[string]string{"title": "Retained"}}, {StartTime: "9", EndTime: "12"}}
	output := []Chapter{{StartTime: "0", EndTime: "5.2", Tags: source[1].Tags}}
	err := validateChapters(source, output, 2, true)
	if err == nil || !strings.Contains(err.Error(), "Chapter 2") || !strings.Contains(err.Error(), "expected 00:00:05.000, got 00:00:05.200") {
		t.Fatal("sample diagnostic used the wrong chapter or timeline", err)
	}
}
