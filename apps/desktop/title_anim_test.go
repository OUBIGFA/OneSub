package main

import (
	"strings"
	"testing"
)

// A title with entry, hold and exit animations plays as three events, so a
// slide in and a slide out each have their own \move; a typewriter keeps the
// hidden characters in the line.
func TestTitleAnimationsPlayAsEntryHoldAndExit(t *testing.T) {
	preset := titlePresets[0]
	plain := titleEvents(sequenceTitle{Text: "Hi", Start: 0, Length: 3000}, preset, 512, 288)
	if len(plain) != 1 || plain[0].text != "Hi" {
		t.Fatalf("a title without animations changed: %+v", plain)
	}
	events := titleEvents(sequenceTitle{Text: "Hello", Start: 1000, Length: 3000, AnimIn: "slide-up", AnimHold: "breathe", AnimOut: "slide-down", AnimMs: 400}, preset, 512, 288)
	if len(events) != 3 || events[0].start != 1000 || events[0].end != 1400 || events[1].end != 3600 || events[2].end != 4000 {
		t.Fatalf("phases %+v", events)
	}
	if !strings.Contains(events[0].text, `\move(`) || !strings.Contains(events[2].text, `\move(`) || !strings.Contains(events[1].text, `\t(0,600,\fscx106\fscy106)`) {
		t.Fatalf("phase tags %+v", events)
	}
	if strings.Count(events[1].text, `\t(`) != 2*int((2200+1199)/1200) {
		t.Fatal("the loop does not cover the hold", events[1].text)
	}
	typed := titleEvents(sequenceTitle{Text: "abcd", Start: 0, Length: 3000, AnimIn: "typewriter", AnimMs: 400}, preset, 512, 288)
	if len(typed) != 5 || typed[0].text != `a{\alpha&HFF&}bcd` || typed[3].text != "abcd" || typed[4].start != 400 {
		t.Fatalf("typewriter %+v", typed)
	}
	ass := timelineASS([]sequenceTitle{{Text: "Hello", Start: 0, Length: 2000, AnimIn: "zoom", AnimOut: "pop"}}, nil, defaultCaptionStyle(), nil, 1920, 1080)
	if strings.Count(ass, "Dialogue: 1,") != 3 || !strings.Contains(ass, `\fscx140\fscy140\t(0,300,\fscx100\fscy100)`) || !strings.Contains(ass, `\t(0,300,\fscx60\fscy60)\fad(0,300)`) {
		t.Fatal(ass)
	}
}
