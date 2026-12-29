package main

import (
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestTeleprompterReadingShortcuts(t *testing.T) {
	a := nativeForTest(t)
	a.settings.PrompterScript = strings.Repeat("A long script\n", 100)
	a.openPrompter()
	tt := settled(t, a.view, 1280, 800)
	tt.Advance(time.Second)
	if a.prompter.scroll.MaxY() < a.prompter.lineStep {
		t.Fatal("long script does not scroll within its reading area")
	}
	start, ok := tt.Find(locales.PrompterScript())
	if !ok {
		t.Fatal("no visible script")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.prompter.scroll.Y() != a.prompter.lineStep {
		t.Error("Down did not advance the script")
	}
	if line, ok := tt.Find(locales.PrompterScript()); !ok || line.Y >= start.Y {
		t.Errorf("script did not move up on the stage: %v -> %v", start, line)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.prompter.scroll.Y() != 0 {
		t.Error("Up did not return to the first line")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !a.prompter.open || !a.prompter.playing {
		t.Fatal("Space did not start the script")
	}
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if a.prompter.scroll.Y() <= 0 {
		t.Fatal("playback did not move the visible script")
	}
	tt.Key(0, ui.KeySpace)
	if !a.prompter.open || a.prompter.playing {
		t.Fatal("Space did not pause the script")
	}
	tt.Frame()
	speed, ok := tt.AccessByRole(ui.RoleTextField, locales.PrompterSpeed())
	if !ok {
		t.Fatal("no speed field")
	}
	tt.ClickAt(ui.Point{X: speed.Bounds.X + speed.Bounds.W/2, Y: speed.Bounds.Y + speed.Bounds.H/2})
	before, rate := a.prompter.scroll.Y(), a.settings.PrompterSpeed
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.prompter.scroll.Y() != before || a.settings.PrompterSpeed != rate-5 {
		t.Errorf("Down in speed field: scroll %v -> %v, speed %v -> %v", before, a.prompter.scroll.Y(), rate, a.settings.PrompterSpeed)
	}
	if err := tt.Click(locales.PrompterWrite()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus(locales.PrompterScript()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeySpace)
	if a.prompter.playing || !a.prompter.open {
		t.Fatal("writing a space triggered a reading command")
	}
}

// The teleprompter scrolls at its speed while it plays; following the
// voice, it scrolls only while the microphone heard speech.
func TestTeleprompterScrollsAndFollowsTheVoice(t *testing.T) {
	var p prompterState
	start := time.Now()
	p.playing = true
	p.advance(start, 40)
	p.advance(start.Add(50*time.Millisecond), 40)
	if p.scroll.Y() < 1.9 || p.scroll.Y() > 2.1 {
		t.Fatal("the text did not move at its speed", p.scroll.Y())
	}
	p.voice, p.mic = true, &prompterMic{}
	before := p.scroll.Y()
	p.advance(start.Add(100*time.Millisecond), 40)
	if p.scroll.Y() != before {
		t.Fatal("the text moved in silence")
	}
	p.mic.heard = start.Add(100 * time.Millisecond)
	p.advance(start.Add(150*time.Millisecond), 40)
	if p.scroll.Y() <= before {
		t.Fatal("the text did not move while the speaker talked")
	}
}

// The script comes from the visible subtitles and reads on a dark stage.
func TestTeleprompterTakesSubtitleTextAndReads(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			a := storeApp(t, subtitle.Cue{ID: "a", Text: "第一句", OriginalText: "第一句", StartMs: 0, EndMs: 1000}, subtitle.Cue{ID: "b", Text: "第二句", OriginalText: "第二句", StartMs: 1000, EndMs: 2000})
			a.openPrompter()
			if a.prompter.tab != 1 {
				t.Fatal("an empty script does not open on the write page")
			}
			a.prompterFromSubtitles()
			if a.settings.PrompterScript != "第一句\n第二句" {
				t.Fatalf("script %q", a.settings.PrompterScript)
			}
			a.prompter.tab = 0
			tt := settled(t, func() { applyStudioTheme(); a.prompterView() }, 1280, 800)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Advance(time.Second)
			for _, label := range []string{locales.PrompterVoice(), locales.PrompterSpeed(), locales.PrompterLineDown()} {
				if _, ok := tt.Find(label); !ok {
					t.Fatalf("%s: %q is missing", lang, label)
				}
			}
			captureRedesign(t, tt, "teleprompter-"+lang)
			if err := tt.Click(locales.PlayerPlay()); err != nil || !a.prompter.playing {
				t.Fatal("play did not start the teleprompter", err)
			}
		})
	}
}
