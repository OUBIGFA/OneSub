package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The teleprompter keeps writing and reading apart: a script page, and a
// reading page with large text that scrolls past a reading line. It can
// follow the voice: with the microphone on, it scrolls only while the
// speaker talks.
type prompterState struct {
	open     bool
	tab      int // 0 read, 1 write
	playing  bool
	scroll   lazyScroll
	last     time.Time
	voice    bool
	mic      *prompterMic
	err      string
	lineStep float32
}

const (
	prompterLine      = 0.35 // the reading line, in fractions of the page height
	prompterQuiet     = -42  // dBFS under which the voice counts as silence
	prompterVoiceHold = 450 * time.Millisecond
)

func (a *NativeApp) openPrompter() {
	p := &a.prompter
	p.open, p.err = true, ""
	if strings.TrimSpace(a.settings.PrompterScript) == "" {
		p.tab = 1
	}
	if a.settings.PrompterSpeed == 0 {
		a.settings.PrompterSpeed = 40
	}
	if a.settings.PrompterSize == 0 {
		a.settings.PrompterSize = 44
	}
}

func (a *NativeApp) closePrompter() {
	p := &a.prompter
	p.playing = false
	if p.mic != nil {
		p.mic.stop()
		p.mic = nil
	}
}

// prompterFromSubtitles takes the visible subtitle text as the script, one
// line for each subtitle.
func (a *NativeApp) prompterFromSubtitles() {
	var lines []string
	track := a.textTarget(a.editRebuiltSource)
	for _, cue := range a.activeDocument().Cues {
		if text, ok := listTargetText(cue, track); ok && strings.TrimSpace(text) != "" {
			lines = append(lines, strings.Join(strings.Fields(text), " "))
		}
	}
	a.settings.PrompterScript = strings.Join(lines, "\n")
	a.saveSettings()
}

// advance moves the text by the speed for the time since the last frame.
// Following the voice, it moves only while the speaker talks.
func (p *prompterState) advance(now time.Time, speed float64) bool {
	if !p.playing {
		p.last = time.Time{}
		return false
	}
	if !p.last.IsZero() {
		dt := now.Sub(p.last).Seconds()
		if !p.voice || p.mic != nil && p.mic.speaking(now) {
			p.scroll.ScrollTo(0, p.scroll.Y()+float32(speed*min(dt, 0.1)))
		}
	}
	p.last = now
	return true
}

func (a *NativeApp) toggleVoiceFollow() {
	p := &a.prompter
	if p.mic != nil {
		p.mic.stop()
		p.mic = nil
	}
	if !p.voice || a.ffmpeg == "" {
		return
	}
	mic, err := startPrompterMic(a.ffmpeg, func() {
		if a.win != nil {
			a.win.Invalidate()
		}
	})
	if err != nil {
		p.voice, p.err = false, err.Error()
		return
	}
	p.mic, p.err = mic, ""
}

func (a *NativeApp) prompterView() {
	c := ui.Current()
	p := &a.prompter
	if !p.open {
		if p.mic != nil || p.playing {
			a.closePrompter()
		}
		return
	}

	s := &a.settings
	now := c.Now()
	if p.advance(now, s.PrompterSpeed) {
		restartViewAfter(16 * time.Millisecond)
	}
	if p.mic != nil {
		restartViewAfter(100 * time.Millisecond)
	}
	fixedDialog(&p.open, locales.PrompterTitle(), 4000, 4000, func() {
		// Window shortcuts outside a modal are suspended while it is open.
		if p.tab == 0 {
			ui.Shortcut(0, ui.KeySpace, viewAction(func() {
				p.playing = !p.playing
			}))
			ui.Shortcut(0, ui.KeyDown, viewAction(func() {
				p.scroll.ScrollTo(0, p.scroll.Y()+p.lineStep)
			}))
			ui.Shortcut(0, ui.KeyUp, viewAction(func() {
				p.scroll.ScrollTo(0, max(0, p.scroll.Y()-p.lineStep))
			}))
		}
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(em(12)), style.Padding(em(4), em(formInset), em(formInset), em(formInset))).Children(func() {
			ui.Row().Style(style.Gap(em(12)), style.Align(style.Center), style.NoShrink(true), style.Wrap(true)).Children(func() {
				segmentedFill(&p.tab, locales.PrompterRead(), locales.PrompterWrite()).Style(style.Width(em(220))).Label(locales.PrompterTitle())
				if p.tab == 1 {
					ui.Spacer()
					lobeButton(locales.PrompterFromSubtitles()).Disabled(len(a.activeDocument().Cues) == 0).OnClick(viewAction(a.prompterFromSubtitles))
					return
				}
				label, glyph := locales.PlayerPlay(), "play"
				if p.playing {
					label, glyph = locales.PlayerPause(), "pause"
				}
				iconButton(label, glyph).AutoFocus().Tooltip(tooltipWithShortcut(label, "Space")).OnClick(viewAction(func() { p.playing = !p.playing }))
				toolIcon(locales.PrompterRestart(), "skip-back").OnClick(viewAction(func() { p.scroll.ScrollTo(0, 0); p.playing = false }))
				toolIcon(locales.PrompterLineUp(), "arrow-up-to-line").Tooltip(tooltipWithShortcut(locales.PrompterLineUp(), "↑")).OnClick(viewAction(func() { p.scroll.ScrollTo(0, max(0, p.scroll.Y()-p.lineStep)) }))
				toolIcon(locales.PrompterLineDown(), "arrow-down-to-line").Tooltip(tooltipWithShortcut(locales.PrompterLineDown(), "↓")).OnClick(viewAction(func() { p.scroll.ScrollTo(0, p.scroll.Y()+p.lineStep) }))
				ui.Row().Style(style.Gap(em(8)), style.Align(style.Center)).Children(func() {
					muted(locales.PrompterSpeed()).Style(style.FontSize(em(captionSize)))
					number(locales.PrompterSpeed(), &s.PrompterSpeed, 5, 300, 5, a.saveSettings).Style(style.Width(em(96)))
				})
				ui.Row().Style(style.Gap(em(8)), style.Align(style.Center)).Children(func() {
					muted(locales.PrompterSize()).Style(style.FontSize(em(captionSize)))
					number(locales.PrompterSize(), &s.PrompterSize, 20, 120, 2, a.saveSettings).Style(style.Width(em(96)))
				})
				ui.Spacer()
				inlineSwitch(&p.voice, locales.PrompterVoice()).Tooltip(locales.PrompterVoiceHint()).OnChange(viewAction(a.toggleVoiceFollow))
				if p.mic != nil {
					level := p.mic.level()
					tone := pillNeutral
					if p.mic.speaking(now) {
						tone = pillSuccess
					}
					metaPill(locales.PrompterLevel(int(math.Round(level))), tone).Tooltip(p.mic.device)
				}
			})
			if p.err != "" {
				ui.Text(p.err).Style(style.TextColor(style.Palette.Danger), style.NoShrink(true))
			}
			if p.tab == 1 {
				lobeTextArea(&s.PrompterScript).Style(style.Grow(1), style.MinHeight(0)).Label(locales.PrompterScript()).Placeholder(locales.PrompterScriptHint()).OnChange(viewAction(a.saveSettings))
				return
			}
			size := em(float32(s.PrompterSize))
			p.lineStep = size * 1.5
			stage := ui.Box().Style(style.Columns(style.Tracks(style.Fr(1))), style.Rows(style.Tracks(style.Fr(1))), style.Grow(1), style.Basis(0), style.MinHeight(0), style.Background(style.RGB(0, 0, 0)), style.Radius(em(8)), style.Overflow(style.Clip))
			stage.Children(func() {
				h := c.Size().Get().Height
				// The reading band: the line to read sits in it.
				ui.Box().Style(style.ColumnStart(1), style.RowStart(1), style.Height(p.lineStep), style.Margin(h*prompterLine, 0, 0, 0), style.AlignSelf(style.Start), style.Background(style.Palette.Accent.Alpha(0.22))).IgnoreInput(true)
				ui.ScrollView().Style(style.ColumnStart(1), style.RowStart(1), style.MinHeight(0)).TrackScroll(p.scroll.raw()).Children(func() {
					ui.Column().Style(style.Padding(h*prompterLine, em(64), h, em(64))).Children(func() {
						ui.Text(s.PrompterScript).Style(style.FontSize(size), style.LineHeight(1.5), style.FontWeight(600), style.TextColor(style.RGB(255, 255, 255)), style.TextAlign(style.Center), style.Width(style.Fill)).Label(locales.PrompterScript())
					})
				})
			})
		})
	}, nil)
}

// prompterMic reads the default microphone through FFmpeg and keeps the
// level of the last 50 ms and when the voice was last heard.
type prompterMic struct {
	device string
	cancel context.CancelFunc
	mu     sync.Mutex
	db     float64
	heard  time.Time
}

var dshowAudio = regexp.MustCompile(`"([^"]+)" \(audio\)`)

func startPrompterMic(ff string, wake func()) (*prompterMic, error) {
	list, _ := jobs.CommandContext(context.Background(), ff, "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy").CombinedOutput()
	m := dshowAudio.FindSubmatch(list)
	if m == nil {
		return nil, errNoMicrophone
	}
	ctx, cancel := context.WithCancel(context.Background())
	mic := &prompterMic{device: string(m[1]), cancel: cancel, db: -90}
	cmd := jobs.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-f", "dshow", "-i", "audio="+mic.device, "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	go func() {
		defer cmd.Wait()
		r := bufio.NewReader(out)
		frame := make([]byte, 800) // 400 samples: 50 ms at 8 kHz
		for {
			if _, err := io.ReadFull(r, frame); err != nil {
				return
			}
			var sum float64
			for i := 0; i < len(frame); i += 2 {
				v := float64(int16(binary.LittleEndian.Uint16(frame[i:]))) / 32768
				sum += v * v
			}
			db := 20 * math.Log10(math.Sqrt(sum/400)+1e-9)
			mic.mu.Lock()
			mic.db = db
			if db > prompterQuiet {
				mic.heard = time.Now()
			}
			mic.mu.Unlock()
			wake()
		}
	}()
	return mic, nil
}

func (m *prompterMic) level() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.db
}

func (m *prompterMic) speaking(now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.heard.IsZero() && now.Sub(m.heard) < prompterVoiceHold
}

func (m *prompterMic) stop() { m.cancel() }

var errNoMicrophone = prompterError("no microphone")

type prompterError string

func (e prompterError) Error() string { return locales.PrompterNoMicrophone() }
