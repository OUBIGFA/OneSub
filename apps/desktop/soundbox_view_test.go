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
					if mode.ID == "sfx" || mode.ID == "studio" || mode.ID == "music" || mode.ID == "edit" {
						captureRedesign(t, tt, fmt.Sprintf("%s-%s-%d", mode.ID, lang, width))
					}
				}
			}
		})
	}
}

func TestSoundboxTimeline(t *testing.T) {
	a := draftApp(t)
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
	copy := a.production.snapshotGraph()
	d.Music.Prompt = "changed"
	if copy.Sound.Music.Prompt != "original composition" {
		t.Fatal("mutable snapshot")
	}
	info := media.Info{Streams: []media.Stream{{CodecType: "audio", Channels: 2}}}
	info.Format.Duration = "2.5"
	p := &a.production
	p.playhead = 3 * time.Second
	targets := slices.Clone(p.graph.Targets)
	a.placeSound("rain", "rain.wav", info, true)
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
