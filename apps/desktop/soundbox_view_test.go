package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestSoundboxWorkspace(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		inLocale(t, lang, func() {
			a := draftApp(t)
			a.studioPage = soundPage
			d, p := a.soundDraft(), &a.sound
			tt := newViewTester(t, a.view, 900, 720)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			captureRedesign(t, tt, "setup-"+lang)
			p.health = soundbox.Health{Status: "ok", Version: "0.11.1"}
			for _, mode := range []string{"sfx", "music", "tts", "vc", "sep", "asr"} {
				m := soundbox.Model{ID: mode, Name: "Studio " + mode, Category: mode, Task: mode, Enabled: true, Verified: true, Provider: "local", Status: "installed",
					Supports: map[string]bool{"steps": true, "seed": true, "cfg": true, "lyrics": mode == "music", "repaint": mode == "music"}}
				m.License.Name = "MIT"
				p.models = append(p.models, m)
			}
			p.export.presets = []soundPreset{{ID: "godot", Name: "Godot", Format: "wav", Rate: 44100, Bits: 16, Channels: "mono", Case: "snake", Naming: "{name}", BuiltIn: true}}
			p.library.Total = 3000
			for i := range 50 {
				p.library.Items = append(p.library.Items, soundbox.Sound{ID: fmt.Sprint(i), Name: fmt.Sprintf("%02d · Rain on a metal roof near the open window", i), Duration: 3.5, Tags: []string{"rain", "foley"}, Model: "sfx"})
			}
			p.selectTake(d, p.library.Items[0])
			p.stories = []soundbox.Entry{{ID: "one", Builder: "music", Title: "Film"}}
			d.Story = "one"
			for _, width := range []int{900, 1440} {
				tt.Resize(float32(width), 760)
				tt.SetDark(width > 900)
				for _, mode := range soundModes() {
					d.Mode = mode.ID
					publishTestEdit(tt)
					tt.Frame()
					r, ok := tt.Find(locales.SfxMode())
					if !ok || r.X < 300 || r.X+r.W > float32(width) {
						t.Fatalf("%s %s tool bounds: %v", lang, d.Mode, r)
					}
					for _, label := range []string{locales.SfxToTrack(), locales.SfxExport(), locales.SfxToBin(), locales.SfxPreview()} {
						r, ok = tt.Find(label)
						if !ok || r.X < 4 || r.Y+r.H > 760-statusBarSize || r.X+r.W > p.split-3 {
							t.Errorf("%s %d %q %q %v split %v", lang, width, d.Mode, label, r, p.split)
						}
					}
					if mode.ID == "models" || mode.ID == "export" || mode.ID == "midi" || mode.ID == "mixer" || mode.ID == "sfx" || mode.ID == "studio" || mode.ID == "music" || mode.ID == "edit" {
						captureRedesign(t, tt, fmt.Sprintf("%s-%s-%d", mode.ID, lang, width))
					}
				}
				a.studioPage = 2
				p.books = []soundbox.Entry{{ID: "book", Title: "Chapter one"}}
				d.Book = "book"
				p.book = bookEditor{ID: "book", Title: "Chapter one", Chapters: []soundbox.Entry{{ID: "ch", Title: "Intro"}}, chapter: "ch", lines: []bookLine{{ID: "line", Text: "The rain stopped."}}}
				for _, mode := range dubModes() {
					d.VoiceMode = mode.ID
					publishTestEdit(tt)
					tt.Frame()
					r, ok := tt.Find(locales.SfxDubTools())
					if !ok || r.X < 0 || r.X+r.W > float32(width)-4 || r.Y+r.H > toolbarSize {
						t.Errorf("voice tools %s %s %d: %v", lang, mode.ID, width, r)
					}
					if mode.ID == "voices" || mode.ID == "dialogue" || mode.ID == "books" || mode.ID == "" || mode.ID == "tts" {
						captureRedesign(t, tt, fmt.Sprintf("voice-%s-%s-%d", mode.ID, lang, width))
					}
				}
				a.studioPage = soundPage
			}
		})
	}
}

func TestSoundboxTimeline(t *testing.T) {
	t.Run("LegacyVoiceDraft", func(t *testing.T) {
		for _, mode := range []string{"tts", "vc", "voices", "books"} {
			a := draftApp(t)
			raw := fmt.Sprintf(`{"soundbox":{"Mode":%q,"Selected":"take","Voice":"reader","Story":"script","Book":"book","ChapterText":"draft","Speech":{"Model":"local"}},"nodes":[{"id":"dub","kind":"dub","model":"mirli:local","voices":{"5":"reader"}}],"targets":["dub"]}`, mode)
			if err := json.Unmarshal([]byte(raw), &a.production.graph); err != nil {
				t.Fatal(err)
			}
			a.soundDraft()
			var saved workflowInput
			if err := json.Unmarshal(a.workflowJSON(), &saved); err != nil {
				t.Fatal(err)
			}
			if err := saved.validateDraft(); err != nil {
				t.Fatal(err)
			}
			d := saved.Sound
			if d == nil || d.Mode != "sfx" || d.VoiceMode != mode || d.Book != "book" || d.ChapterText != "draft" || d.Story != "script" ||
				d.Selected != "take" || d.Voice != "reader" || d.Speech.Model != "local" || saved.Nodes[0].Model != "mirli:local" || saved.Nodes[0].Voices["5"] != "reader" {
				t.Fatalf("lost old %s data: %+v", mode, saved)
			}
		}
	})
	t.Run("CompoundTrackGain", func(t *testing.T) {
		a := draftApp(t)
		a.initProduction()
		a.prepareTimeline(750, true)
		p := &a.production
		n := p.node(p.sequence)
		p.assets[n.Inputs[0]] = &studioAsset{path: "track.wav", audio: true, length: 2000}
		v, ac := sequenceTrackCounts(n)
		ensureTrackStatesN(&n.Tracks, laneMedia+v+ac)
		n.Tracks[laneMedia+v+1].GainDB = -6
		clip := sequenceClip{Track: audioTrackID(2), Length: 1000}
		n.Clips = []sequenceClip{clip, {Source: -1, Track: 1, Start: 1000, Length: 1000, Compound: encodeCompoundChildren([]sequenceClip{clip})}}
		p.restoreTimeline(n)
		sources, _, _ := p.programSources()
		if len(sources) != 2 || sources[0].trackGainDB != -6 || sources[1].trackGainDB != -6 {
			t.Fatalf("track gain differs inside compound: %+v", sources)
		}
	})
	a := draftApp(t)
	if a.toolset().audioEngine != &a.sound.engine {
		t.Fatal("dubbing must use the workspace audio engine")
	}
	a.studioPage = soundPage
	a.initProduction()
	legacy := a.workflowJSON()
	var old workflowInput
	if err := json.Unmarshal(legacy, &old); err != nil || old.Sound != nil || old.validateDraft() != nil || strings.Contains(string(legacy), "soundbox") {
		t.Fatal("old workflow should not require sound data", err)
	}
	d := a.soundDraft()
	d.Music.Prompt = "original composition"
	d.Selected = "rain"
	a.sound.selectTake(d, soundbox.Sound{ID: "rain", Duration: 3})
	a.setSoundLoop(d, &soundbox.LoopPoints{Start: .25, End: 1.75})
	copy := a.production.snapshotGraph()
	a.setSoundLoop(d, nil)
	if copy.Sound.Loops["rain"].End != 1.75 || a.sound.selected.Loop != nil {
		t.Fatal("mutable loop points")
	}
	a.setSoundLoop(d, &soundbox.LoopPoints{Start: .25, End: 1.75})
	d.Music.Prompt = "changed"
	if copy.Sound.Music.Prompt != "original composition" {
		t.Fatal("mutable snapshot")
	}
	info := media.Info{Streams: []media.Stream{{CodecType: "audio", Channels: 2}}}
	info.Format.Duration = "2.5"
	p := &a.production
	p.playhead = 3 * time.Second
	targets := slices.Clone(p.graph.Targets)
	a.placeSoundID("rain", "rain", "rain.wav", info, true)
	n := p.node(p.sequence)
	if n == nil || len(n.Clips) == 0 {
		t.Fatal("no clip")
	}
	last := n.Clips[len(n.Clips)-1]
	if last.Track != 3 || last.Start != 3000 || last.Length != 2500 || !slices.Equal(targets, p.graph.Targets) {
		t.Fatal(last, targets, p.graph.Targets)
	}
	var saved workflowInput
	if err := json.Unmarshal(a.workflowJSON(), &saved); err != nil || saved.Sound.Selected != "rain" || saved.Sound.Music.Prompt != "changed" {
		t.Fatal(err, saved.Sound)
	}
	a.sound.selectTake(saved.Sound, soundbox.Sound{ID: "rain", Duration: 3})
	if a.sound.start != .25 || a.sound.end != 1.75 {
		t.Fatal("lost loop points")
	}
	count := len(p.clips)
	p.history(false)
	if len(p.clips) != count-1 {
		t.Fatal("undo did not remove sound")
	}
	p.history(true)
	if len(p.clips) != count {
		t.Fatal("redo lost sound")
	}
	a.applyWorkflowTemplate(builtinWorkflowTemplates[0])
	d.ChapterText = "Keep my draft"
	if p.graph.Sound != d || !p.undoGraph(false) || p.graph.Sound != d || !p.undoGraph(true) || p.graph.Sound != d {
		t.Fatal("canvas template or history changed the sound project")
	}
	a.sound.selectTake(d, soundbox.Sound{ID: "one"})
	a.sound.clearProject()
	if a.sound.selected.ID != "" || d.Selected != "one" {
		t.Fatal("project selection leaked or was erased from the saved draft")
	}
}

func TestSoundboxRequest(t *testing.T) {
	lines := []soundbox.Segment{{Start: 4.25, Duration: 1, Text: "Next"}, {Kind: "pause", Duration: 1}, {Start: .012, Duration: 1.123, Text: "A & B"}}
	for _, example := range []struct{ format, want string }{
		{"srt", "1\n00:00:00,012 --> 00:00:01,135\nA & B\n\n2\n00:00:04,250 --> 00:00:05,250\nNext\n\n"},
		{"vtt", "WEBVTT\n\n00:00:00.012 --> 00:00:01.135\nA &amp; B\n\n00:00:04.250 --> 00:00:05.250\nNext\n\n"},
	} {
		raw, err := dialogueCaptions(lines, example.format)
		if err != nil || string(raw) != example.want {
			t.Fatal(err, string(raw))
		}
	}
	if _, err := dialogueCaptions([]soundbox.Segment{{Text: "unread"}}, "srt"); err == nil {
		t.Fatal("exported a line without timing")
	}
	if !slices.Equal(soundTags("rain, room， wind "), []string{"rain", "room", "wind"}) {
		t.Fatal("tag whitespace")
	}
	m := soundbox.Model{ID: "local", Supports: map[string]bool{"lyrics": true, "seed": true, "repaint": true}}
	f := soundForm{Prompt: "Room", Lyrics: "Original words", Negative: "unused", Duration: 6, Variations: 3, Seed: "0", Steps: "8", CFG: "5", Tags: "indoor，room", Edit: "repaint", Start: 1, End: 3, Strength: .7}
	body, err := f.generation(m, "take")
	b, _ := json.Marshal(body)
	if err != nil || strings.Contains(string(b), "unused") || body["steps"] != nil || body["cfg"] != nil || body["seed"] != float64(0) || body["lyrics"] == nil || body["source_sound_id"] != "take" || body["edit_options"] == nil {
		t.Fatal(string(b), err)
	}
	if _, err := f.generation(m, ""); err == nil {
		t.Fatal("missing source")
	}
	m.Task, m.Status, m.Provider = "tts", "installed", "local"
	if !localMirliVoice(m) {
		t.Fatal("local voice unavailable")
	}
	m.Metered = true
	if localMirliVoice(m) {
		t.Fatal("metered voice offered to project")
	}
}

func TestSoundboxMidi(t *testing.T) {
	raw := []byte("MThd\x00\x00\x00\x06\x00\x00\x00\x01\x00\x60MTrk\x00\x00\x00\x0b\x00\x90\x3c\x7f\x60\x3c\x00\x00\xff\x2f\x00")
	notes, bpm, err := readMidi(raw)
	if err != nil || bpm != 120 || len(notes) != 1 || notes[0].Duration != .5 || notes[0].Pitch != 60 {
		t.Fatal(notes, bpm, err)
	}
	if _, _, err = readMidi(raw[:len(raw)-1]); err == nil {
		t.Fatal("truncated file accepted")
	}
	m := midiEditor{pitch: 60, velocity: .7, length: .25}
	take := midiTake{BPM: 120, Snap: "16", Instrument: "keys"}
	tt := newViewTester(t, func() { m.roll(&take) }, 680, 300)
	tt.Frame()
	r, ok := tt.Find(locales.SfxMidi())
	if !ok {
		t.Fatal("missing roll")
	}
	y := r.Y + m.grid.TopOffset() + m.grid.LaneTop(67) - m.grid.ScrollY() + 10
	tt.Drag(ui.Point{X: r.X + 100, Y: y}, ui.Point{X: r.X + 162, Y: y})
	if len(take.Notes) != 1 || take.Notes[0].Pitch != 60 || take.Notes[0].Duration != .5 {
		t.Fatal(take.Notes, y, r, m.grid.ScrollY())
	}
	tt.Drag(ui.Point{X: r.X + 123, Y: y}, ui.Point{X: r.X + 185, Y: y - 22})
	if take.Notes[0].Pitch != 61 || take.Notes[0].Start < .5 {
		t.Fatal("move", take.Notes)
	}
	captureRedesign(t, tt, "sound-piano-roll")
}
