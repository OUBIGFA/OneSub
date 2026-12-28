package main

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/waveform"
)

// The audition uses the same synthesis cache as a full dub without writing
// a delivery file or changing the source monitor's playback position.
func (a *NativeApp) previewVoice(n flowNode, text, voice string, tuning voiceTuning, durationMS int64) {
	n.Kind, n.Text, n.Voice = "speak", text, voice
	n.Voices, n.Roles, n.Speakers, n.Tuning = nil, nil, nil, nil
	n.Rate, n.Pitch, n.LevelDB = tuning.Rate, tuning.Pitch, tuning.LevelDB
	s := mcpServer{tools: a.toolset()}
	a.pausePlayback()
	if m := a.production.monitorPlayer; m != nil {
		m.Pause()
	}
	if m := a.production.program; m != nil {
		m.Pause()
	}
	if m := a.production.audition; m != nil {
		m.Close()
		a.production.audition = nil
	}
	a.runVoice(locales.StudioAudition(), func(ctx context.Context) (func(), error) {
		dir, err := os.MkdirTemp(s.tools.worker.Scratch, "audition-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		_, _, err = s.speechTrack(ctx, n, []subtitle.Cue{{Text: text, EndMs: durationMS}}, dir)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(filepath.Join(dir, "track.pcm"))
		if err != nil {
			return nil, err
		}
		sound := audio.NewSound(24000, 1, voiceSamples(data))
		return func() {
			if a.studioPage != 2 && a.studioPage != 3 {
				return
			}
			m := &nativePlayer{audio: sound.NewPlayer()}
			m.SetVolume(a.audibleVolume()/100, a.settings.Muted)
			a.production.audition = m
			m.Play()
		}, nil
	})
}

func (a *NativeApp) voiceTuningFields(v voiceTuning, changed func(voiceTuning)) {
	ui.Row().Style(style.Wrap(true), style.Gap(em(12))).Children(func() {
		field := func(label string, value *int, low, high float64) {
			designField(label, func() ui.Element {
				number := float64(*value)
				return lobeNumberInput(&number, low, high, 1, a.voiceActionBusy(), func() {
					*value = int(number)
					changed(v)
				}).Label(label).Style(style.Width(style.Fill))
			}).Style(style.Basis(em(124)), style.Grow(1))
		}
		field(locales.StudioRate(), &v.Rate, -10, 10)
		field(locales.StudioPitch(), &v.Pitch, -12, 12)
		field(locales.StudioLevel(), &v.LevelDB, -36, 12)
	})
}

func voiceSamples(pcm []byte) []float32 {
	samples := make([]float32, len(pcm)/2)
	for i := range samples {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
	}
	return samples
}

// Reduce the source in blocks so the audio view never retains a whole
// recording. Each bucket covers an equal interval of the source clock.
func sourcePeaks(ctx context.Context, ff, path string, duration float64) ([]waveform.Peak, error) {
	cmd := jobs.CommandContext(ctx, ff, "-nostdin", "-v", "error", "-i", path, "-map", "0:a:0", "-ac", "1", "-ar", "8000", "-f", "s16le", "-")
	r, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	const buckets = 16384
	block := make([]byte, 2*min(65536, max(1, int(duration*8000/buckets))))
	peaks := make([]waveform.Peak, 0, buckets)
	for {
		n, e := io.ReadFull(r, block)
		if n > 1 {
			peaks = append(peaks, waveform.Peaks(voiceSamples(block[:n]), 1)...)
		}
		if e != nil {
			break
		}
	}
	if err = cmd.Wait(); err != nil {
		return nil, err
	}
	return peaks, nil
}

func (a *NativeApp) prepareWave() {
	p := &a.production
	path, duration := a.mediaPath, a.duration
	var clips []programClip
	if a.showsProgram() {
		path, duration, clips = p.programKey(), p.program.Duration().Seconds(), p.program.clips
	} else if m := p.monitorPlayer; m != nil {
		path, duration = p.monitorPath, m.Duration().Seconds()
	}
	if path == "" || duration <= 0 {
		return
	}
	if p.wavePath != path && a.win != nil {
		if p.waveCancel != nil {
			p.waveCancel()
		}
		ctx, cancel := context.WithCancel(context.Background())
		p.wavePath, p.waveCancel, p.wave, p.peaks = path, cancel, waveform.State{}, nil
		ff := a.ffmpeg
		go func() {
			var peaks []waveform.Peak
			var err error
			if clips != nil {
				peaks, err = programPeaks(ctx, ff, clips, time.Duration(duration*float64(time.Second)))
			} else {
				peaks, err = sourcePeaks(ctx, ff, path, duration)
			}
			if ctx.Err() != nil {
				return
			}
			a.update(func() {
				if ctx.Err() != nil {
					return
				}
				cancel()
				p.waveCancel = nil
				if err == nil {
					p.peaks = peaks
				}
			})
		}()
	}
}

func (a *NativeApp) voiceStrip(look studio) {
	c := ui.Current()
	p := &a.production
	duration, label := a.duration, locales.StudioWave()
	pos := a.position
	if a.showsProgram() {
		duration, label, pos = p.program.Duration().Seconds(), locales.StudioProgramAudio(), p.program.Position().Seconds()
	} else if p.monitorPlayer != nil {
		duration, label = p.monitorPlayer.Duration().Seconds(), filepath.Base(p.monitorPath)
		pos = p.monitorPlayer.Position().Seconds()
	}
	ready := duration > 0 && len(p.peaks) > 0
	if ready {
		p.wave.Playhead = max(0, min(1, pos/duration))
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, em(14), 0, em(14)), style.Background(look.panel)).Children(func() {
		ui.Row().Style(style.Height(em(headerSize)), style.NoShrink(true), style.Gap(em(12)), style.Align(style.Center)).Children(func() {
			action, angle := locales.StudioExpandWave(), float32(0)
			if a.settings.WaveExpanded {
				action, angle = locales.StudioCollapseWave(), 180
			}
			trigger := disclosureControl(&a.settings.WaveExpanded).Trigger.Label(action).Tooltip(action).
				Style(style.Height(em(32))).Style(style.MinWidth(0)).Style(style.PaddingX(em(8))).Style(style.Radius(em(6))).Style(style.Gap(em(8))).Style(style.Align(style.Center)).
				OnChange(viewAction(func() { a.prefsSaveDue = c.Now().Add(400 * time.Millisecond) }))
			{
				trigger.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			}
			trigger.Children(func() {
				icon("chevron-down").Style(style.Rotate(angle)).Style(style.NoShrink(true))
				elidedText(label).Style(style.FontWeight(600)).Tooltip(label)
			})
			if ready {
				ui.Text(stamp(pos)).Style(style.Font(monoFont), style.FontSize(em(captionSize)), style.FontFeatures("tnum"), style.FontWeight(600), style.TextColor(navigationInk(c.Theme())))
				ui.Box().Style(style.Grow(1))
				muted(stamp(duration)).Style(style.Font(monoFont), style.FontSize(em(captionSize)), style.FontFeatures("tnum"))
			}
		})
		if !a.settings.WaveExpanded {
			return
		}
		if !ready {
			// Same place, same size: what is missing, said in the middle.
			text := locales.StudioNoAudioTrack()
			if duration > 0 {
				text = locales.StudioReadingAudio()
			}
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				muted(text).Style(style.FontSize(em(captionSize)), style.TextAlign(style.Center))
			})
			return
		}
		waveform.View(&p.wave, p.peaks).Style(style.Grow(1)).Style(style.MinHeight(0)).Style(style.Width(style.Fill)).Label(label).OnChange(viewAction(func() {
			at := p.wave.Playhead * duration
			if a.showsProgram() {
				a.seekProgram(time.Duration(at * float64(time.Second)))
			} else if p.monitorPlayer != nil {
				p.monitorPlayer.Seek(time.Duration(at * float64(time.Second)))
			} else {
				a.seekPlayback(at)
			}
		}))
	})
}
