package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	l "github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

type midiNote = soundbox.MidiNote
type midiTake struct {
	TakeID, Role                    string
	Notes                           []midiNote
	BPM, Strength                   float64
	Instrument, Prompt, Model, Snap string
}

func (t midiTake) segment() *soundbox.Midi {
	s := &soundbox.Midi{Notes: t.Notes, BPM: t.BPM, Instrument: t.Instrument, Role: t.Role, TakeID: t.TakeID}
	if s.TakeID == "" {
		s.TakeID = uuid.NewString()
	}
	if s.Role == "" {
		s.Role = "dry"
	}
	if t.Prompt != "" {
		s.Cover = &soundbox.MidiCover{Prompt: t.Prompt, Strength: t.Strength}
	}
	return s
}

func midiFromSegment(s *soundbox.Midi) *midiTake {
	if s == nil {
		return nil
	}
	t := &midiTake{Notes: slices.Clone(s.Notes), BPM: s.BPM, Instrument: s.Instrument, Role: s.Role, TakeID: s.TakeID, Snap: "16"}
	if t.BPM == 0 {
		t.BPM = 120
	}
	if s.Cover != nil {
		t.Prompt, t.Strength = s.Cover.Prompt, s.Cover.Strength
	}
	return t
}

type midiEditor struct {
	backup                          *midiTake
	centered                        bool
	grid                            timeline.State
	clips                           []timeline.Clip
	pos                             time.Duration
	octave, pitch, velocity, length float64
	recording                       time.Time
	held                            map[int]midiNote
	source                          string
	input                           *midiInput
	devices                         []option
}

func (m *midiEditor) stopInputs() {
	if m.input != nil {
		m.input.close()
		m.input = nil
	}
	m.recording = time.Time{}
	m.held = nil
}
func noteName(pitch int) string {
	return fmt.Sprintf("%s%d", strings.Split("C,C♯,D,D♯,E,F,F♯,G,G♯,A,A♯,B", ",")[pitch%12], pitch/12-1)
}
func (t midiTake) snap(sec float64) float64 {
	div, _ := strconv.Atoi(t.Snap)
	if div <= 0 || t.BPM <= 0 {
		return sec
	}
	step := 240 / t.BPM / float64(div)
	return math.Round(sec/step) * step
}
func (t *midiTake) press(m *midiEditor, key int, velocity float64, now time.Time) {
	if m.recording.IsZero() {
		return
	}
	at := now.Sub(m.recording).Seconds()
	if velocity > 0 {
		if _, ok := m.held[key]; !ok {
			m.held[key] = midiNote{Pitch: key, Start: at, Velocity: velocity}
		}
	} else if n, ok := m.held[key]; ok {
		delete(m.held, key)
		n.Duration = max(.025, at-n.Start)
		t.Notes = append(t.Notes, n)
		m.clips = nil
	}
}
func (a *NativeApp) soundMidiView(d *soundDraft) {
	t, m, p := &d.MIDI, &a.sound.midi, &a.sound
	if m.velocity == 0 {
		m.octave = 4
		m.pitch = 60
		m.velocity = .8
		m.length = .25
		m.devices = midiDevices()
	}
	if t.BPM == 0 {
		t.BPM = 120
		t.Snap = "16"
		t.Instrument = "keys"
		t.Strength = .75
	}
	busy := p.busy()
	stepHeading(2, l.SfxMidiNotes())
	soundRow(func() {
		soundNumber("BPM", &t.BPM, 20, 240, 1)
		idSelect(&t.Snap, []option{{"", l.SfxBlank()}, {"4", "1/4"}, {"8", "1/8"}, {"16", "1/16"}, {"32", "1/32"}}).Label(l.SfxMidiGrid())
		soundButton(l.SfxMidiImport(), busy || !m.recording.IsZero(), func() {
			a.runSound(l.SfxMidiImport(), func(ctx context.Context, c soundbox.Client) (func(), error) {
				files, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: l.SfxMidiImport()})
				if err != nil || len(files) == 0 {
					return nil, err
				}
				data, err := os.ReadFile(files[0])
				if err != nil {
					return nil, err
				}
				notes, bpm, err := readMidi(data)
				if err != nil {
					return nil, err
				}
				return func() { m.remember(*t); t.Notes = notes; t.BPM = clampF(bpm, 20, 240); m.resetRoll() }, nil
			})
		})
	})
	soundRow(func() {
		idSelect(&m.source, m.devices).Label(l.SfxMidiDevice()).Disabled(!m.recording.IsZero())
		if m.recording.IsZero() {
			soundButton(l.SfxMidiRecord(), busy, func() {
				m.held = map[int]midiNote{}
				m.recording = time.Now()
				if m.source != "" {
					input, err := openMidiInput(m.source)
					if err != nil {
						m.stopInputs()
						p.failure = err.Error()
						return
					}
					m.input = input
					go func() {
						for e := range input.events {
							a.dispatchUI(func() {
								if m.input == input {
									t.press(m, e.key, e.velocity, e.at)
								}
							})
						}
					}()
				}
			})
		} else {
			soundButton(l.SfxStop(), false, func() {
				for key := range m.held {
					t.press(m, key, 0, time.Now())
				}
				m.stopInputs()
			})
		}
		soundButton(l.SfxMidiClear(), len(t.Notes) == 0 || !m.recording.IsZero(), func() { m.remember(*t); t.Notes = nil; m.resetRoll() })
		soundButton(l.SfxMidiQuantize(), len(t.Notes) == 0 || t.Snap == "" || !m.recording.IsZero(), func() {
			m.remember(*t)
			for i := range t.Notes {
				t.Notes[i].Start = t.snap(t.Notes[i].Start)
			}
			m.clips = nil
		})
	})
	soundNumber(l.SfxMidiOctave(), &m.octave, -1, 8, 1)
	keyboard := ui.Row().Focusable().Style(style.Wrap(true), style.Gap(em(4))).Label(l.SfxMidiScreen())
	keyboard.Children(func() {
		keys := []ui.Key{ui.KeyA, ui.KeyW, ui.KeyS, ui.KeyE, ui.KeyD, ui.KeyF, ui.KeyT, ui.KeyG, ui.KeyY, ui.KeyH, ui.KeyU, ui.KeyJ, ui.KeyK}
		for i, key := range keys {
			pitch := int(m.octave+1)*12 + i
			if pitch > 127 {
				break
			}
			play := func(down bool) {
				if m.recording.IsZero() {
					if down {
						m.pitch = float64(pitch)
						m.insert(t)
					}
				} else {
					vel := 0.
					if down {
						vel = m.velocity
					}
					t.press(m, pitch, vel, time.Now())
				}
				refreshView()
			}
			lobeButton(noteName(pitch)).OnPress(play)
			keyboard.OnShortcut(0, key, func() { play(true) })
		}
		keyboard.OnKeyUp(func(e ui.KeyEvent) bool {
			if i := slices.Index(keys, e.Key); i >= 0 {
				t.press(m, int(m.octave+1)*12+i, 0, time.Now())
				refreshView()
				return true
			}
			return false
		})
	})
	m.roll(t)
	soundRow(func() {
		soundNumber(l.SfxMidiKey(), &m.pitch, 0, 127, 1)
		soundNumber(l.SfxMidiVel(), &m.velocity, .01, 1, .01)
		soundNumber(l.SfxMidiLength(), &m.length, .01, 600, .01)
	})
	soundRow(func() {
		soundButton(l.SfxMidiAdd(), busy, func() { m.insert(t) })
		if i, ok := m.grid.Chosen(); ok && i >= 0 && i < len(t.Notes) {
			soundButton(l.SfxBookSave(), busy, func() {
				m.remember(*t)
				n := &t.Notes[i]
				n.Pitch, n.Velocity, n.Duration = int(m.pitch), m.velocity, m.length
				m.clips = nil
			})
			soundButton(l.StudioRemove(), busy, func() { m.remember(*t); t.Notes = slices.Delete(t.Notes, i, i+1); m.clips = nil; m.grid.Select(-1) })
		}
		if _, src := a.selectedMidi(); src != nil && src.Midi != nil {
			soundButton(l.SfxMidiEdit(), busy || !m.recording.IsZero(), func() {
				m.remember(*t)
				*t = *src.Midi
				t.Notes = slices.Clone(t.Notes)
				m.resetRoll()
			})
		}
		if m.backup != nil {
			soundButton(l.SfxMidiRestore(), busy || !m.recording.IsZero(), func() { *t = *m.backup; m.backup = nil; m.resetRoll() })
		}
	})
	stepHeading(3, l.SfxMidiSynth())
	opts := soundOptions("bowed,plucked,keys,reed", l.SfxMidiKeys())
	for _, inst := range p.instruments {
		opts = append(opts, option{inst.ID, inst.Label})
	}
	soundChoice(l.SfxMidiSynth(), &t.Instrument, opts)
	for _, inst := range p.instruments {
		if t.Instrument == inst.ID && !inst.Installed {
			soundButton(l.SfxMidiSample()+" · CC0", busy, func() { a.soundJob("instruments/"+url.PathEscape(inst.ID)+"/download", nil) })
			return
		}
	}
	disabled := busy || len(t.Notes) == 0 || !m.recording.IsZero()
	soundRow(func() {
		soundButton(l.SfxPreview(), disabled, func() { a.renderMidi(*t, "preview") })
		soundButton(l.SfxMidiTake(), disabled, func() { a.renderMidi(*t, "dry") })
		_, src := a.selectedMidi()
		soundButton(l.SfxMidiApply(), disabled || src == nil || src.Midi == nil, func() { a.renderMidi(*t, "replace") })
	})
	var models []option
	for _, model := range p.models {
		if model.Supports["cover"] && model.Provider == "local" && model.Enabled && !model.Metered && (model.Status == "installed" || model.Status == "loaded") {
			models = append(models, option{model.ID, model.Name})
		}
	}
	if len(models) > 0 {
		soundChoice(l.SfxModel(), &t.Model, models)
		soundText(l.SfxPrompt(), &t.Prompt, l.SfxMidiSynth(), false)
		soundNumber(l.SfxStrength(), &t.Strength, 0, 1, .01)
		soundButton(l.SfxMidiGen(), disabled || t.Model == "" || strings.TrimSpace(t.Prompt) == "", func() { a.renderMidi(*t, "cover") })
	}
}
func (m *midiEditor) remember(t midiTake) {
	if len(t.Notes) == 0 {
		return
	}
	t.Notes = slices.Clone(t.Notes)
	m.backup = &t
}
func (m *midiEditor) resetRoll() {
	m.grid.Select(-1)
	m.centered = false
	m.clips = nil
	m.pos = 0
}

func (m *midiEditor) insert(t *midiTake) {
	n := midiNote{Pitch: int(m.pitch), Start: t.snap(m.pos.Seconds()), Duration: m.length, Velocity: m.velocity}
	t.Notes = append(t.Notes, n)
	m.clips = nil
	m.pos = time.Duration((n.Start + n.Duration) * 1e9)
}
func (m *midiEditor) roll(t *midiTake) {
	// Reuse the native clip editor for move, trim, resize and pitch changes.
	labels := make([]string, 128)
	for i := range labels {
		labels[i] = noteName(127 - i)
	}
	if m.clips == nil {
		for i, n := range t.Notes {
			if n.Pitch < 0 || n.Pitch > 127 {
				continue
			}
			m.clips = append(m.clips, timeline.Clip{Input: i, Name: noteName(n.Pitch), Track: 127 - n.Pitch, Start: time.Duration(n.Start * 1e9), Length: time.Duration(n.Duration * 1e9), In: time.Minute * 10, Source: time.Minute * 20, Gain: n.Velocity, Speed: 1})
		}
	}
	m.grid.LaneHeight = em(22)
	m.grid.MinLaneHeight = em(22)
	m.grid.TrackHeaderWidth = em(62)
	m.grid.ZoomLabel = l.StudioZoom()
	m.grid.ExternalShortcuts = true
	m.grid.SnapDisabled = true // align to beats rather than neighbouring clips
	m.grid.ZoomOutIcon, m.grid.ZoomInIcon = icons["zoom-out"], icons["zoom-in"]
	m.grid.Content = func(c timeline.Clip, w, h float32) {
		if w >= 36 {
			ui.Text(c.Name).Style(style.SingleLine(true), style.Padding(0, em(4)), style.FontSize(em(11)))
		}
	}
	if !m.centered {
		key := int(m.pitch)
		if len(t.Notes) > 0 {
			key = t.Notes[0].Pitch
		}
		m.grid.SetScrollY(float32(127-key-4) * m.grid.LaneHeight)
		m.grid.Fit(em(620), 0)
		m.centered = true
	}
	m.grid.OnDrawRange = func(lane int, a, b time.Duration, free bool) {
		if lane < 0 || lane >= 128 || !m.recording.IsZero() {
			return
		}
		start, end := min(a, b).Seconds(), max(a, b).Seconds()
		if !free {
			start, end = t.snap(start), t.snap(end)
		}
		m.pitch = float64(127 - lane)
		m.pos = time.Duration(start * 1e9)
		length := m.length
		if end > start {
			length = clampF(end-start, .01, 600)
		}
		t.Notes = append(t.Notes, midiNote{Pitch: 127 - lane, Start: start, Duration: length, Velocity: m.velocity})
		m.grid.Select(len(t.Notes) - 1)
		m.clips = nil
	}
	m.grid.OnClipDrop = func(i int, free bool) {
		if i < 0 || i >= len(m.clips) {
			return
		}
		c := m.clips[i]
		if c.Input < 0 || c.Input >= len(t.Notes) {
			return
		}
		n := &t.Notes[c.Input]
		start, duration := c.Start.Seconds(), c.Length.Seconds()
		if !free {
			start = t.snap(start)
			if c.Length != time.Duration(n.Duration*1e9) {
				duration = t.snap(duration)
			}
		}
		n.Pitch, n.Start, n.Duration = 127-c.Track, start, clampF(duration, .01, 600)
		m.clips = nil
	}
	m.grid.TrackControls = func(i int) {
		toolIcon(l.SfxMidiAdd(), "plus").OnClick(viewAction(func() { m.pitch = float64(127 - i); m.insert(t) }))
	}
	m.grid.OnClipContext = func(el ui.Element, i int) {
		el.OnMenuPress(func(ui.Point) {
			if i >= 0 && i < len(t.Notes) {
				m.remember(*t)
				t.Notes = slices.Delete(t.Notes, i, i+1)
				m.grid.Select(-1)
				m.clips = nil
				refreshView()
			}
		})
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(em(254)), style.NoShrink(true)).Children(func() {
		timeline.View(&m.grid, labels, &m.clips, &m.pos).Label(l.SfxMidi()).Style(style.Width(style.Fill)).OnChange(viewAction(func() {
			if i, ok := m.grid.Chosen(); ok && i >= 0 && i < len(t.Notes) && !m.grid.Dragging() {
				n := t.Notes[i]
				m.pitch, m.length, m.velocity = float64(n.Pitch), n.Duration, n.Velocity
			}
		}))
	})
}
func (a *NativeApp) selectedMidi() (int, *flowNode) {
	p := &a.production
	n := p.node(p.sequence)
	if i, ok := p.edit.Chosen(); ok && i >= 0 && i < len(p.clips) && n != nil {
		cl := p.clips[i]
		if cl.Input >= 0 && cl.Input < len(n.Inputs) && !p.isLaneLocked(cl.Track) {
			return i, p.node(n.Inputs[cl.Input])
		}
	}
	return -1, nil
}
func (a *NativeApp) renderMidi(t midiTake, mode string) {
	t.Notes = slices.Clone(t.Notes)
	p := &a.production
	d := a.soundDraft()
	at := p.playhead.Milliseconds()
	model := a.sound.model(t.Model)
	if mode == "cover" && (!model.Supports["cover"] || model.Provider != "local" || model.Metered) {
		a.sound.failure = l.SfxNotReady()
		return
	}
	oldID := ""
	if i, src := a.selectedMidi(); src != nil {
		oldID = clipExtra(&p.clips[i]).ID
	}
	a.runSound(l.SfxMidiTake(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		dir, err := os.MkdirTemp(a.dataRoot, "midi-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		wav := filepath.Join(dir, "take.wav")
		length, err := t.render(ctx, c, a.ffmpeg, wav)
		if err != nil {
			return nil, err
		}
		if mode == "preview" {
			path := filepath.Join(a.dataRoot, "cache", uuid.NewString()+".wav")
			if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return nil, err
			}
			if err = os.Rename(wav, path); err != nil {
				return nil, err
			}
			info, err := media.Probe(ctx, a.probe, path)
			if err != nil {
				return nil, err
			}
			return func() {
				if a.studioPage == soundPage {
					p.activateSource()
					a.showStudioMedia("midi", path, info)
					if p.monitorPlayer != nil {
						p.toggleMonitor()
					}
				}
			}, nil
		}
		s, err := c.Upload(ctx, wav, "MIDI · "+t.Instrument)
		if err != nil {
			return nil, err
		}
		var j soundbox.Job
		if mode == "cover" {
			f := soundForm{Prompt: t.Prompt, Model: t.Model, Edit: "cover", Variations: 1, Duration: length, Strength: t.Strength}
			body, err := f.generation(model, s.ID)
			if err != nil {
				return nil, err
			}
			j, err = c.Run(ctx, "generate", body, a.soundProgress)
			if err != nil {
				return nil, err
			}
		}
		j.Result.Sounds = append([]string{s.ID}, j.Result.Sounds...)
		return a.collectSounds(ctx, c, d, j, func(ids []string) {
			t.TakeID = uuid.NewString()
			for i, id := range ids {
				take := t
				take.Role = "dry"
				if i > 0 {
					take.Role = "cover"
				}
				p.setSoundMidi(id, &take)
			}
			n := p.node(p.sequence)
			if n == nil || len(ids) == 0 || p.edit.Dragging() {
				a.sound.failure = l.SfxChanged()
				return
			}

			if mode == "replace" {
				if i, src := a.selectedMidi(); src != nil && src.Midi != nil && oldID != "" && clipExtra(&p.clips[i]).ID == oldID {
					cl := &p.clips[i]
					cl.Input = len(n.Inputs)
					n.Inputs = append(n.Inputs, ids[0])
					cl.In = 0
					cl.Source = time.Duration(p.assets[ids[0]].length) * time.Millisecond
					cl.Length = cl.Source
					p.commitSequence()
				} else {
					a.sound.failure = l.SfxChanged()
				}
				return
			}
			v, ac := p.trackCounts()
			if ac+len(ids) > maxAudioTracks {
				a.sound.failure = l.SfxNoSpace()
				return
			}
			p.pushNodeEdit(l.SfxMidiTake())
			n.AudioTracks = ac + len(ids)
			ensureTrackStatesN(&n.Tracks, laneMedia+v+n.AudioTracks)
			for i, id := range ids {
				n.Clips = append(n.Clips, sequenceClip{ID: uuid.NewString(), Source: len(n.Inputs), Track: audioTrackID(ac + i + 1), Start: at, Length: p.assets[id].length})
				n.Inputs = append(n.Inputs, id)
			}
			p.restoreTimeline(n)
			p.invalidateSequence()
			p.edit.Select(len(p.clips) - 1)
		})
	})
}

const midiRate = 44100

type sfRegion struct {
	Sample                                     string
	LoKey, HiKey, PitchKeycenter, LoVel, HiVel int
	Volume, Tune, AmpegAttack, AmpegRelease    float64
}

func (t midiTake) render(ctx context.Context, c soundbox.Client, ff, path string) (float64, error) {
	end := 0.
	for _, n := range t.Notes {
		if n.Start < 0 || n.Duration <= 0 || n.Pitch < 0 || n.Pitch > 127 || n.Velocity < 0 || n.Velocity > 1 || n.Duration > 600 || n.Start > 3600 {
			return 0, errors.New(l.SfxMidiBad())
		}
		end = max(end, n.Start+n.Duration)
	}
	if end <= 0 || len(t.Notes) > 10000 {
		return 0, errors.New(l.SfxMidiBad())
	}
	var sf struct{ Regions []sfRegion }
	builtin := slices.Contains([]string{"keys", "bowed", "plucked", "reed"}, t.Instrument)
	if !builtin {
		if err := c.Do(ctx, "GET", "instruments/"+url.PathEscape(t.Instrument), nil, &sf); err != nil {
			return 0, err
		}
	}
	cache := map[string][]byte{}
	raw := path + ".pcm"
	file, err := os.Create(raw)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	slices.SortStableFunc(t.Notes, func(a, b midiNote) int {
		if a.Start < b.Start {
			return -1
		}
		if a.Start > b.Start {
			return 1
		}
		return 0
	})
	frames := int((end + 1) * midiRate)
	first := 0
	for pos := 0; pos < frames; pos += midiRate {
		if err = ctx.Err(); err != nil {
			return 0, err
		}
		out := make([]float32, min(midiRate, frames-pos))
		for first < len(t.Notes) && (t.Notes[first].Start+t.Notes[first].Duration+1)*midiRate < float64(pos) {
			first++
		}
		for _, n := range t.Notes[first:] {
			start := int(n.Start * midiRate)
			if start >= pos+len(out) {
				break
			}
			freq := 440 * math.Exp2(float64(n.Pitch-69)/12)
			vol, attack, release := n.Velocity*.24, .008, .22
			var sample []byte
			if !builtin {
				vel := int(math.Round(n.Velocity * 127))
				idx := slices.IndexFunc(sf.Regions, func(r sfRegion) bool {
					return n.Pitch >= r.LoKey && n.Pitch <= r.HiKey && vel >= r.LoVel && vel <= r.HiVel
				})
				if idx < 0 {
					return 0, fmt.Errorf("%s: %s", t.Instrument, noteName(n.Pitch))
				}
				r := sf.Regions[idx]
				key := fmt.Sprintf("%s-%d", r.Sample, n.Pitch)
				sample = cache[key]
				if sample == nil {
					data, err := c.InstrumentSample(ctx, t.Instrument, r.Sample)
					if err != nil {
						return 0, err
					}
					rate := int(math.Round(midiRate * math.Exp2((float64(n.Pitch-r.PitchKeycenter)+r.Tune/100)/12)))
					cmd := jobs.CommandContext(ctx, ff, "-v", "error", "-i", "pipe:0", "-af", fmt.Sprintf("aresample=44100,asetrate=%d,aresample=44100", rate), "-ac", "1", "-f", "f32le", "pipe:1")
					cmd.Stdin = bytes.NewReader(data)
					sample, err = cmd.Output()
					if err != nil {
						return 0, err
					}
					cache[key] = sample
				}
				vol *= math.Pow(10, r.Volume/20)
				attack = max(.001, r.AmpegAttack)
				release = clampF(r.AmpegRelease, .02, 1)
			}
			for i := max(0, start-pos); i < len(out); i++ {
				k := pos + i - start
				sec := float64(k) / midiRate
				if sec >= n.Duration+release {
					break
				}
				phase := 2 * math.Pi * freq * sec
				var y float64
				switch t.Instrument {
				case "keys":
					y = (math.Sin(phase) + .28*math.Sin(2.002*phase) + .12*math.Sin(3.01*phase)) * math.Exp(-1.8*sec)
				case "bowed":
					attack = .09
					phase += .18 * math.Sin(2*math.Pi*5*sec)
					y = math.Sin(phase) + .4*math.Sin(phase*2) + .2*math.Sin(phase*3)
				case "plucked":
					y = (math.Sin(phase) + .6*math.Sin(2*phase) + .32*math.Sin(3*phase)) * math.Exp(-5*sec)
				case "reed":
					y = math.Sin(phase) + .38*math.Sin(3*phase) + .16*math.Sin(5*phase)
				default:
					if k*4+4 > len(sample) {
						break
					}
					y = float64(math.Float32frombits(binary.LittleEndian.Uint32(sample[k*4:])))
				}
				out[i] += float32(vol * y * min(1, sec/attack) * min(1, (n.Duration+release-sec)/release))
			}
		}
		if err = binary.Write(file, binary.LittleEndian, out); err != nil {
			return 0, err
		}
	}
	if err = file.Close(); err != nil {
		return 0, err
	}
	return end + 1, jobs.Run(ctx, jobs.CommandContext(ctx, ff, "-v", "error", "-f", "f32le", "-ar", "44100", "-ac", "1", "-i", raw, "-c:a", "pcm_s16le", path), nil)
}

// Merge SMF 0/1 tracks in ticks before applying the tempo map. Keep
// overlapping notes on different channels separate.
func readMidi(b []byte) ([]midiNote, float64, error) {
	bad := errors.New(l.SfxMidiBad())
	if len(b) < 14 || string(b[:4]) != "MThd" || binary.BigEndian.Uint32(b[4:]) != 6 || binary.BigEndian.Uint16(b[8:]) > 1 {
		return nil, 0, bad
	}
	div := int(binary.BigEndian.Uint16(b[12:]))
	if div == 0 || div >= 32768 {
		return nil, 0, bad
	}
	tracks := int(binary.BigEndian.Uint16(b[10:]))
	b = b[14:]
	type event struct{ tick, tempo, channel, key, vel int }
	var events []event
	for range tracks {
		if len(b) < 8 || string(b[:4]) != "MTrk" {
			return nil, 0, bad
		}
		size := int(binary.BigEndian.Uint32(b[4:]))
		if size > len(b)-8 {
			return nil, 0, bad
		}
		r := bytes.NewReader(b[8 : 8+size])
		b = b[8+size:]
		variable := func() (int, error) {
			v := 0
			for range 4 {
				x, e := r.ReadByte()
				if e != nil {
					return 0, bad
				}
				v = v*128 + int(x&127)
				if x < 128 {
					return v, nil
				}
			}
			return 0, bad
		}
		tick := 0
		var status byte
		for r.Len() > 0 {
			delta, e := variable()
			if e != nil {
				return nil, 0, bad
			}
			tick += delta
			v, e := r.ReadByte()
			if e != nil {
				return nil, 0, bad
			}
			if v < 128 {
				if status < 128 {
					return nil, 0, bad
				}
				r.UnreadByte()
				v = status
			}
			if v == 255 || v == 240 || v == 247 {
				var kind byte
				if v == 255 {
					kind, e = r.ReadByte()
					if e != nil {
						return nil, 0, bad
					}
				}
				count, e := variable()
				if e != nil || count > r.Len() {
					return nil, 0, bad
				}
				if kind == 81 && count == 3 {
					a, _ := r.ReadByte()
					x, _ := r.ReadByte()
					y, _ := r.ReadByte()
					tempo := int(a)<<16 | int(x)<<8 | int(y)
					if tempo == 0 {
						return nil, 0, bad
					}
					events = append(events, event{tick: tick, tempo: tempo})
				} else {
					r.Seek(int64(count), io.SeekCurrent)
				}
				continue
			}
			if v >= 240 {
				return nil, 0, bad
			}
			status = v
			key, e := r.ReadByte()
			if e != nil || key > 127 {
				return nil, 0, bad
			}
			if v>>4 == 12 || v>>4 == 13 {
				continue
			}
			vel, e := r.ReadByte()
			if e != nil || vel > 127 {
				return nil, 0, bad
			}
			if v>>4 == 8 {
				vel = 0
			}
			if v>>4 == 8 || v>>4 == 9 {
				events = append(events, event{tick: tick, channel: int(v & 15), key: int(key), vel: int(vel)})
			}
		}
	}
	slices.SortStableFunc(events, func(a, b event) int { return a.tick - b.tick })
	active := map[int]midiNote{}
	var notes []midiNote
	last, tempo := 0, 500000
	sec, bpm := 0., 120.
	for _, e := range events {
		sec += float64(e.tick-last) * float64(tempo) / (1e6 * float64(div))
		last = e.tick
		if e.tempo > 0 {
			tempo = e.tempo
			if e.tick == 0 {
				bpm = 6e7 / float64(tempo)
			}
			continue
		}
		id := e.key + 128*e.channel
		if e.vel > 0 {
			active[id] = midiNote{Pitch: e.key, Start: sec, Velocity: float64(e.vel) / 127}
		} else if n, ok := active[id]; ok {
			n.Duration = sec - n.Start
			if n.Duration > 0 {
				notes = append(notes, n)
			}
			delete(active, id)
		}
	}
	if len(notes) == 0 || len(notes) > 10000 {
		return nil, 0, bad
	}
	return notes, bpm, nil
}
