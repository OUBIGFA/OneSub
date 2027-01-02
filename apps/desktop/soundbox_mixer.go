package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	l "github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

// Soundbox v0.11.1, devices.ts. Values are seconds, dB or linear ratios.
// DSP runs in the bundled server, including the original reverb and pitch correction.
type rackParam struct {
	key                      string
	label                    int
	low, high, step, initial float64
}

const rackKinds = "gate,autotune,eq,compressor,distortion,delay,reverb,limiter"

var soundParams = map[string][]rackParam{
	"gate":       {{"threshold", 0, -80, 0, 1, -45}, {"smoothing", 1, .01, .5, .01, .06}},
	"autotune":   {{"tuneKey", 2, 0, 11, 1, 0}, {"scale", 3, 0, 2, 1, 0}, {"retune", 4, 0, .4, .01, .08}, {"amount", 5, 0, 1, .01, 1}},
	"eq":         {{"low", 6, -24, 12, .5, 0}, {"mid", 7, -24, 12, .5, 0}, {"high", 8, -24, 12, .5, 0}, {"lowFrequency", 9, 80, 1000, 10, 400}, {"highFrequency", 10, 1000, 10000, 100, 2500}},
	"compressor": {{"threshold", 0, -60, 0, 1, -24}, {"ratio", 11, 1, 20, .1, 4}, {"attack", 12, .001, .3, .001, .006}, {"release", 13, .01, 1, .01, .15}},
	"distortion": {{"distortion", 14, 0, 1, .01, .3}, {"wet", 15, 0, 1, .01, .5}},
	"delay":      {{"delayTime", 16, .01, 1, .01, .25}, {"feedback", 17, 0, .95, .01, .3}, {"wet", 15, 0, 1, .01, .25}},
	"reverb":     {{"decay", 18, .1, 10, .1, 1.8}, {"preDelay", 19, 0, .3, .01, .02}, {"wet", 15, 0, 1, .01, .25}},
	"limiter":    {{"threshold", 0, -24, 0, .5, -1}},
}

func newRackDevice(kind string) soundbox.Device {
	d := soundbox.Device{ID: uuid.NewString(), Kind: kind, Params: map[string]float64{}}
	for _, k := range soundParams[kind] {
		d.Params[k.key] = k.initial
	}
	return d
}

type rackEditor struct {
	Track, Kind string
	lane        int
	saved, edit sequenceTrackState
	chain       []soundbox.Device
}

func rackJSON(chain []soundbox.Device) string {
	if len(chain) == 0 {
		return ""
	}
	b, _ := json.Marshal(chain)
	return string(b)
}
func readRack(raw string) ([]soundbox.Device, error) {
	var chain []soundbox.Device
	if raw == "" {
		return chain, nil
	}
	if err := json.Unmarshal([]byte(raw), &chain); err != nil {
		return nil, err
	}
	for _, d := range chain {
		if len(soundParams[d.Kind]) == 0 || d.Params == nil {
			return nil, fmt.Errorf("Soundbox: %s", d.Kind)
		}
	}
	return chain, nil
}
func (a *NativeApp) soundMixer() {
	p, r := &a.production, &a.sound.rack
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	v, ac := p.trackCounts()
	var opts []option
	for k := range ac {
		id := strconv.Itoa(k + 1)
		opts = append(opts, option{id, trackLabelDynamic(laneMedia+v+k, v, ac)})
	}
	order, _ := strconv.Atoi(r.Track)
	if order < 1 || order > ac {
		order = min(2, ac)
		r.Track = strconv.Itoa(order)
	}
	lane := laneMedia + v + order - 1
	var state sequenceTrackState
	if lane < len(n.Tracks) {
		state = n.Tracks[lane]
	}
	stepHeading(2, l.SfxTrack())
	soundRow(func() {
		idSelect(&r.Track, opts).Label(l.SfxTrack())
		soundButton(l.StudioAddAudioTrack(), ac >= maxAudioTracks, func() {
			if p.addAudioTrack() {
				r.Track = strconv.Itoa(ac + 1)
			}
		})
	})
	if r.lane != lane || r.saved != state {
		chain, err := readRack(state.Rack)
		if err != nil {
			ui.Text(err.Error())
			return
		}
		r.chain, r.saved, r.edit, r.lane = chain, state, state, lane
	}
	locked := state.Locked || p.edit.Dragging()
	soundText(l.SfxName(), &r.edit.Name, "", false)
	soundNumber(l.SfxGain(), &r.edit.GainDB, -40, 24, .5)
	soundRow(func() { inlineSwitch(&r.edit.Muted, l.SfxMute()); inlineSwitch(&r.edit.Solo, l.SfxSolo()) })
	stepHeading(3, l.SfxRack())
	kinds := soundOptions(rackKinds, l.SfxDevices())
	if r.Kind == "" {
		r.Kind = "eq"
	}
	soundRow(func() {
		idSelect(&r.Kind, kinds).Label(l.SfxRack())
		soundButton(l.SfxAddEffect(), locked || len(r.chain) >= 16, func() { r.chain = append(r.chain, newRackDevice(r.Kind)) })
	})
	labels := strings.Split(l.SfxKnobs(), ",")
	for i := range r.chain {
		d := &r.chain[i]
		soundRow(func() {
			for _, k := range kinds {
				if k.ID == d.Kind {
					ui.Text(fmt.Sprintf("%d · %s", i+1, k.Label))
				}
			}
			inlineSwitch(&d.Bypassed, l.SfxBypass())
			toolIcon(l.SfxPrevious(), "arrow-up").Disabled(i == 0 || locked).OnClick(viewAction(func() { r.chain[i-1], r.chain[i] = r.chain[i], r.chain[i-1] }))
			toolIcon(l.SfxNext(), "arrow-down").Disabled(i == len(r.chain)-1 || locked).OnClick(viewAction(func() { r.chain[i], r.chain[i+1] = r.chain[i+1], r.chain[i] }))
			toolIcon(l.StudioRemove(), "trash-2").Disabled(locked).OnClick(viewAction(func() { r.chain = slices.Delete(r.chain, i, i+1) }))
		})
		soundRow(func() {
			for _, k := range soundParams[d.Kind] {
				val := d.Params[k.key]
				if k.key == "tuneKey" || k.key == "scale" {
					names := strings.Split(l.SfxScales(), ",")
					if k.key == "tuneKey" {
						names = strings.Split("C,C♯,D,D♯,E,F,F♯,G,G♯,A,A♯,B", ",")
					}
					var choices []option
					for j, label := range names {
						choices = append(choices, option{strconv.Itoa(j), label})
					}
					id := strconv.Itoa(int(val))
					idSelect(&id, choices).Label(labels[k.label]).OnChange(viewAction(func() { d.Params[k.key], _ = strconv.ParseFloat(id, 64) }))
				} else {
					soundNumber(labels[k.label], &val, k.low, k.high, k.step, func() { d.Params[k.key] = val })
				}
			}
		})
	}
	apply := func() {
		r.edit.Rack = rackJSON(r.chain)
		if r.edit == state {
			return
		}
		p.pushNodeEdit(l.SfxSaveMix())
		ensureTrackStatesN(&n.Tracks, lane+1)
		n.Tracks[lane] = r.edit
		p.invalidateSequence()
	}
	soundRow(func() {
		soundButton(l.SfxSaveMix(), locked, apply)
		soundButton(l.SfxPrint(), locked || a.sound.busy() || ac >= maxAudioTracks, func() { apply(); a.mixTimeline(order, false) })
	})
	muted(l.SfxMixNote())
	stepHeading(4, l.SfxMix())
	soundRow(func() {
		soundButton(l.SfxMix(), a.sound.busy() || locked, func() { apply(); a.mixTimeline(0, false) })
		soundButton(l.SfxSaveStory(), a.sound.busy() || locked, func() { apply(); a.mixTimeline(0, true) })
	})
}

// Mix the shared edit, not the last selected library project. Bounce each
// track through the normal cut filter before applying the official rack.
func (a *NativeApp) mixTimeline(order int, save bool) {
	p := &a.production
	n := cloneFlowNode(*p.node(p.sequence))
	paths := make([]string, len(n.Inputs))
	midi := map[int]*midiTake{}
	for i, id := range n.Inputs {
		if m := p.node(id); m != nil {
			paths[i] = m.Path
			if m.Midi != nil {
				midi[i] = cloneFlowNode(*m).Midi
			}
		}
	}
	d := a.soundDraft()
	title := strings.TrimSpace(d.Title)
	if title == "" {
		title = a.projectName()
	}
	if title == "" {
		title = l.SfxMixer()
	}
	root, ff, probe := a.dataRoot, a.ffmpeg, a.probe
	a.runSound(l.SfxMix(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		story, err := renderTimelineStory(ctx, c, root, ff, probe, title, n, paths, order, save, midi)
		if err != nil {
			return nil, err
		}
		if save {
			return func() { d.Story = story; d.Mode = "studio"; a.refreshSounds() }, nil
		}
		j, err := c.Run(ctx, "stories/"+url.PathEscape(story)+"/export?normalize=false", nil, a.soundProgress)
		if err != nil {
			return nil, err
		}
		return a.collectSounds(ctx, c, d, j, func(ids []string) {
			if order == 0 || len(ids) == 0 {
				return
			}
			cur := p.node(p.sequence)
			if cur == nil || p.edit.Dragging() || !reflect.DeepEqual(cloneFlowNode(*cur), n) {
				a.sound.failure = l.SfxChanged()
				return
			}
			v, ac := p.trackCounts()
			lane := laneMedia + v + order - 1
			p.pushNodeEdit(l.SfxPrint())
			ensureTrackStatesN(&cur.Tracks, laneMedia+v+ac+1)
			cur.Tracks[laneMedia+v+ac].Solo = cur.Tracks[lane].Solo
			cur.Tracks[lane].Muted = true
			cur.Tracks[lane].Solo = false
			cur.AudioTracks = ac + 1
			cur.Clips = append(cur.Clips, sequenceClip{ID: uuid.NewString(), Track: audioTrackID(ac + 1), Source: len(cur.Inputs), Length: p.assets[ids[0]].length})
			cur.Inputs = append(cur.Inputs, ids[0])
			p.restoreTimeline(cur)
			p.invalidateSequence()
		})
	})
}

func renderTimelineStory(ctx context.Context, c soundbox.Client, root, ff, probe, title string, n flowNode, paths []string, order int, save bool, midi map[int]*midiTake) (string, error) {
	v, ac := sequenceTrackCounts(&n)
	uploaded := map[int]string{}
	var story soundbox.Entry
	var idx int
	clips := flattenCompoundClips(n.Clips)
	// A compound can outlive the extra audio lanes it was created from.
	for _, cl := range clips {
		k := audioTrackOrder(cl.Track)
		ac = max(ac, k)
		// Reject edits the studio cannot represent before creating a project
		// or importing any earlier tracks into the sound library.
		if save && k > 0 && !cl.Disabled {
			gain := effectiveGain(cl.Gain)
			edited := cl.Reverse || effectiveSpeed(cl.Speed) != 1 || cl.Duck || cl.Denoise || cl.EQ != "" || cl.VoiceEnhance || len(cl.Keyframes) > 0
			outOfRange := gain > 0 && (gain < .01 || gain > math.Pow(10, 24.0/20))
			if edited || outOfRange || cl.Length > 600000 {
				return "", errors.New(l.SfxBounceFirst())
			}
		}
	}
	infos := make([]media.Info, len(paths))
	dir, err := os.MkdirTemp(root, "sound-mix-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	for k := 1; k <= ac; k++ {
		lane := laneMedia + v + k - 1
		if order > 0 && k != order || order == 0 && !save && audioTrackEffectiveMuted(n.Tracks, lane, v, ac) {
			continue
		}
		var state sequenceTrackState
		if lane < len(n.Tracks) {
			state = n.Tracks[lane]
		}
		devices, err := readRack(state.Rack)
		if err != nil {
			return "", err
		}
		var parts []sequenceClip
		var end int64
		for _, cl := range clips {
			if cl.Track != audioTrackID(k) || cl.Disabled || cl.Muted && !save {
				continue
			}
			if cl.Source < 0 || cl.Source >= len(paths) {
				return "", errors.New(l.SfxEmptyTrack())
			}
			if infos[cl.Source].DurationMs() == 0 {
				infos[cl.Source], err = media.Probe(ctx, probe, paths[cl.Source])
				if err != nil {
					return "", err
				}
			}
			parts = append(parts, cl)
			end = max(end, cl.Start+cl.Length)
		}
		if len(parts) == 0 {
			continue
		}
		if idx >= 33 {
			return "", errors.New(l.SfxNoSpace())
		}
		if story.ID == "" {
			if err = c.Do(ctx, "POST", "stories", soundbox.Body{"title": title, "builder": "music"}, &story); err != nil {
				return "", err
			}
		}
		base := "stories/" + url.PathEscape(story.ID)
		track := idx - 16
		idx++
		settings := soundbox.Body{"gain_db": state.GainDB, "muted": save && state.Muted, "soloed": save && state.Solo, "devices": devices}
		if len(devices) == 0 {
			delete(settings, "devices")
		}
		if state.Name != "" {
			settings["name"] = state.Name
		}
		if err = c.Do(ctx, "PATCH", base+"/tracks/"+strconv.Itoa(track), settings, nil); err != nil {
			return "", err
		}
		if !save {
			var graph strings.Builder
			var count int
			args := []string{"-v", "error", "-nostdin"}
			writeSequenceMix(&graph, n, clips, infos, end, k, func(i int, start, span int64, _ bool) int {
				args = append(args, "-ss", seconds(start), "-t", seconds(span+50), "-i", paths[i])
				count++
				return count - 1
			})
			file := filepath.Join(dir, fmt.Sprintf("A%d.wav", k))
			filter := filepath.Join(dir, "audio.txt")
			if err = os.WriteFile(filter, []byte(graph.String()), 0600); err != nil {
				return "", err
			}
			args = append(args, "-/filter_complex", filter, "-map", "[sound]", "-c:a", "pcm_s16le", file)
			if err = jobs.Run(ctx, jobs.CommandContext(ctx, ff, args...), nil); err != nil {
				return "", err
			}
			s, err := c.UploadRendered(ctx, file, fmt.Sprintf("%s · A%d", title, k))
			if err != nil {
				return "", err
			}
			if err = c.Do(ctx, "POST", base+"/segments", soundbox.Body{"sound_id": s.ID, "track_index": track, "start_s": 0}, nil); err != nil {
				return "", err
			}
			continue
		}
		for _, cl := range parts {
			if uploaded[cl.Source] == "" {
				s, err := importSoundWith(ctx, ff, root, paths[cl.Source], c.UploadRendered)
				if err != nil {
					return "", err
				}
				uploaded[cl.Source] = s.ID
			}
			gain := effectiveGain(cl.Gain)
			b := soundbox.Body{
				"sound_id": uploaded[cl.Source], "track_index": track,
				"start_s": float64(cl.Start) / 1000, "duration_s": float64(cl.Length) / 1000,
				"trim_start_s": float64(cl.In) / 1000,
				"fade_in_s":    float64(cl.FadeIn) / 1000, "fade_out_s": float64(cl.FadeOut) / 1000,
				"muted": cl.Muted || gain == 0, "gain_db": clampF(20*math.Log10(gain), -40, 24),
			}
			if take := midi[cl.Source]; take != nil {
				b["midi"] = take.segment()
			}
			if err = c.Do(ctx, "POST", base+"/segments", b, nil); err != nil {
				return "", err
			}
		}
	}
	if story.ID == "" {
		return "", errors.New(l.SfxEmptyTrack())
	}
	return story.ID, nil
}

func (a *NativeApp) insertStory(studio soundbox.Studio) {
	p := &a.production
	at := p.playhead.Milliseconds()
	a.runSound(l.SfxInsertStudio(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		assets := map[string]soundAsset{}
		for _, seg := range studio.Segments {
			id := seg.Sound.ID
			if _, ok := assets[id]; id == "" || ok {
				continue
			}
			s, err := a.copyTake(ctx, c, id)
			if err != nil {
				return nil, err
			}
			assets[id] = s
		}
		if len(assets) == 0 {
			return nil, errors.New(l.SfxEmptyTrack())
		}
		return func() {
			a.prepareTimeline(750, true)
			n := p.node(p.sequence)
			if n == nil || p.edit.Dragging() {
				a.sound.failure = l.SfxChanged()
				return
			}
			v, ac := p.trackCounts()
			var tracks []int
			for _, s := range studio.Segments {
				if s.Sound.ID != "" && !slices.Contains(tracks, s.Track) {
					tracks = append(tracks, s.Track)
				}
			}
			slices.Sort(tracks)
			if ac+len(tracks) > maxAudioTracks {
				a.sound.failure = l.SfxNoSpace()
				return
			}
			inputs := map[string]int{}
			newInputs := slices.Clone(n.Inputs)
			for _, s := range studio.Segments {
				id := s.Sound.ID
				if _, ok := inputs[id]; id == "" || ok {
					continue
				}
				asset := assets[id]
				mediaID := a.addSoundMedia(id, asset.name, asset.path, asset.info)
				if s.Midi != nil {
					p.setSoundMidi(mediaID, midiFromSegment(s.Midi))
				}
				n = p.node(p.sequence)
				inputs[id] = slices.Index(newInputs, mediaID)
				if inputs[id] < 0 {
					inputs[id] = len(newInputs)
					newInputs = append(newInputs, mediaID)
				}
			}
			p.pushNodeEdit(l.SfxInsertStudio())
			n.Inputs = newInputs
			n.AudioTracks = ac + len(tracks)
			ensureTrackStatesN(&n.Tracks, laneMedia+v+n.AudioTracks)
			for _, track := range studio.Tracks {
				if i := slices.Index(tracks, track.Index); i >= 0 {
					n.Tracks[laneMedia+v+ac+i] = sequenceTrackState{Name: track.Name, GainDB: track.Gain, Muted: track.Muted, Solo: track.Soloed, Rack: rackJSON(track.Devices)}
				}
			}
			ms := func(sec float64) int64 { return int64(math.Round(sec * 1000)) }
			for _, s := range studio.Segments {
				if s.Sound.ID == "" {
					continue
				}
				length := assets[s.Sound.ID].info.DurationMs() - ms(s.Trim)
				if s.Duration > 0 {
					length = min(length, ms(s.Duration))
				}
				gain := math.Pow(10, s.Gain/20)
				n.Clips = append(n.Clips, sequenceClip{ID: uuid.NewString(), Source: inputs[s.Sound.ID], Track: audioTrackID(ac + 1 + slices.Index(tracks, s.Track)), Start: at + ms(s.Start), In: ms(s.Trim), Length: length, Gain: &gain, Muted: s.Muted, FadeIn: ms(s.FadeIn), FadeOut: ms(s.FadeOut)})
			}
			p.invalidateSequence()
			p.restoreTimeline(n)
			p.edit.Select(len(p.clips) - 1)
		}, nil
	})
}
