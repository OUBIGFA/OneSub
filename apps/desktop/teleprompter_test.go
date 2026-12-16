package main

import (
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// The teleprompter scrolls at its speed while it plays; following the
// voice, it scrolls only while the microphone heard speech.
func TestTeleprompterScrollsAndFollowsTheVoice(t *testing.T) {
	var p prompterState
	start := time.Now()
	p.playing = true
	p.advance(start, 40)
	p.advance(start.Add(50*time.Millisecond), 40)
	if p.scroll.Y < 1.9 || p.scroll.Y > 2.1 {
		t.Fatal("the text did not move at its speed", p.scroll.Y)
	}
	p.voice, p.mic = true, &prompterMic{}
	before := p.scroll.Y
	p.advance(start.Add(100*time.Millisecond), 40)
	if p.scroll.Y != before {
		t.Fatal("the text moved in silence")
	}
	p.mic.heard = start.Add(100 * time.Millisecond)
	p.advance(start.Add(150*time.Millisecond), 40)
	if p.scroll.Y <= before {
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
			tt := settled(func(c *ui.Context) { applyStudioTheme(c); a.prompterView(c) }, 1280, 800)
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
