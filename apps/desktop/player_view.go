package main

import (
	"math"
	"strconv"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The global file bar names the document. Give the entire monitor above
// the transport to the picture, including before a file has been opened.
func (a *NativeApp) playerView() {
	c := ui.Current()
	width := c.Size().Get().Width
	a.playerViewAtWidth(width)
}

func (a *NativeApp) playerViewAtWidth(width float32) {
	scale := 1.0
	if a.win != nil {
		// Window bounds select the display's pixel density only; native layout
		// still determines every control and media rectangle in this frame.
		scale = mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor
	}
	a.subtitleTargetWidth = int(math.Ceil(float64(width) * max(1, scale)))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Label(locales.A11yPlayer()).Children(func() {
		a.playerSurface()
		if a.playerCodec == nil {
			a.transportBar(width)
		}
	})
}

// Video and ASS are ordinary native scene layers. They share a contained
// viewport resolved by this frame's layout, including during fullscreen resize.
func (a *NativeApp) playerSurface() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip), s.Background(s.RGB(0, 0, 0))).Label(locales.A11yPlayerSurface()).Children(func() {
		aspect := a.frameAspect
		if !(aspect > 0) || math.IsInf(aspect, 0) {
			aspect = 16.0 / 9
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center)).Label(locales.A11yPlayerViewport()).Children(func() {
			if a.player != nil && a.player.video != nil {
				// System textures contain coded pixels. Correct non-square pixels
				// with a native transform before fitting to the display aspect.
				correction := 1.0
				if a.player.codedAspect > 0 {
					correction = aspect / a.player.codedAspect
				}
				if w, h := a.player.video.Size(); w > 0 && h > 0 {
					correction = aspect / (float64(w) / float64(h))
				}
				ui.Video(a.player.video).Fit(ui.Contain).Style(s.Width(s.Percent(float32(100/correction))), s.Height(s.Percent(100)), s.MinWidth(0), s.MinHeight(0), s.NoShrink(true)).Style(s.ScaleX(float32(correction)), s.ScaleY(1))
			}
			if a.subtitleBitmap != nil {
				ui.Image(a.subtitleBitmap).Fit(ui.Contain).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0))
			}
		})
		ui.Column().Key("player-overlay").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0)).Children(func() {
			switch {
			case a.recognitionRunning && a.studioPage == 0:
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() { a.recognitionProgressView() })
			case a.composeRunning && !a.composeInBackground && a.composeShowsInWorkspace():
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() { a.composeProgressView() })
			default:
				a.playerOverlay()
			}
		})
	})
	// Video advances its native state while building its element. Read that
	// state before controls and subtitles so the final frame shows paused.
	a.syncPlayer()
	a.renderNativeSubtitles()
}

// Equal grid tracks center transport on the picture, independently of the
// side controls. Narrow panes put those controls below the centered transport.
func (a *NativeApp) transportBar(width float32) {
	c := ui.Current()
	if width < em(320) && !a.playerFullscreen {
		a.compactTransport(width)
		return
	}
	disabled := !a.playbackAvailable()
	look := studioColors()

	ui.Column().Style(s.Padding(em(8), em(14), em(10), em(14)), s.Gap(em(6)), s.NoShrink(true), s.Background(look.panel)).Label(locales.A11yPlayerControls()).Children(func() {
		ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
			posColor := s.Palette.TextMuted
			if a.playbackAvailable() {
				posColor = s.Palette.Text
			}
			editableTimecode("wb-pos", a.position, a.duration, em(15), 600, posColor, disabled, a.seekPlayback)
			value := a.position
			lobeSlider(&value, 0, math.Max(a.duration, .001)).Style(s.Grow(1), s.MinWidth(0)).Label(locales.PlayerPosition()).Disabled(disabled).OnChange(viewAction(func() { a.seekPlayback(value) }))
			ui.Text(stamp(a.duration)).Style(s.Font(monoFont), s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted.Alpha(0.75)), s.NoWrap(true), s.NoShrink(true))
		})
		compact := width < em(640)
		commands := ui.Box().Style(s.Columns(s.Tracks(s.Fr(1), s.FitContent(), s.Fr(1))), s.Gap(em(6)), s.Align(s.Center))
		if compact {
			commands.Style(s.Columns(s.Tracks(s.FitContent(), s.Fr(1))))
		}
		commands.Children(func() {
			transport := ui.Toolbar(func() {
				toolIcon(locales.PlayerStart(), "skip-back").Style(s.Width(em(26)), s.Height(em(26))).Disabled(disabled).OnClick(viewAction(a.seekStart))
				toolIcon(locales.PlayerBack(), "rewind").Style(s.Width(em(26)), s.Height(em(26))).Tooltip(tooltipWithShortcut(locales.PlayerBack(), "Alt+←")).Disabled(disabled).OnClick(viewAction(func() { a.seekBy(-15) }))
				toolIcon(locales.PlayerPreviousCue(), "chevron-left").Style(s.Width(em(26)), s.Height(em(26))).Tooltip(tooltipWithShortcut(locales.PlayerPreviousCue(), "Alt+↑")).Disabled(a.adjacentPlayerCue(-1) < 0).OnClick(viewAction(func() { a.stepPlayerCue(-1) }))
				label, name := locales.PlayerPlay(), "play"
				if !a.paused {
					label, name = locales.PlayerPause(), "pause"
				}
				playBtn := toolIcon(label, name).Style(s.Width(em(30)), s.Height(em(30)), s.Radius(em(6))).Tooltip(locales.PlayerSpaceShortcut()).Disabled(disabled).OnClick(viewAction(a.togglePlayback))
				if !c.Preferences().HighContrast {
					ink := s.Palette.Text
					if disabled {
						ink = s.Palette.TextMuted
					}
					playBtn.Style(s.BorderWidth(0), s.BorderColor(s.Transparent)).Style(s.TextColor(ink))
					{
						playBtn.Style(s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
					}
				}
				toolIcon(locales.PlayerNextCue(), "chevron-right").Style(s.Width(em(26)), s.Height(em(26))).Tooltip(tooltipWithShortcut(locales.PlayerNextCue(), "Alt+↓")).Disabled(a.adjacentPlayerCue(1) < 0).OnClick(viewAction(func() { a.stepPlayerCue(1) }))
				toolIcon(locales.PlayerForward(), "fast-forward").Style(s.Width(em(26)), s.Height(em(26))).Tooltip(tooltipWithShortcut(locales.PlayerForward(), "Alt+→")).Disabled(disabled).OnClick(viewAction(func() { a.seekBy(15) }))
				toolIcon(locales.PlayerEnd(), "skip-forward").Style(s.Width(em(26)), s.Height(em(26))).Disabled(disabled || a.duration <= 0).OnClick(viewAction(a.seekEnd))
			}).Style(s.Gap(em(2)), s.Padding(0), s.Align(s.Center), s.JustifySelf(s.Center), s.ColumnStart(2), s.RowStart(1))
			sideRow, audioColumn := 1, 3
			if compact {
				transport.Style(s.ColumnStart(1)).Style(s.ColumnSpan(2))
				sideRow, audioColumn = 2, 2
			}
			ui.Toolbar(func() {
				rates := make([]menuCommand, len(playbackRates))
				for i, rate := range playbackRates {
					rates[i] = menuCommand{Label: rateLabel(rate), Checkable: true, Checked: rate == a.playbackRate(), Run: func() { a.setPlaybackRate(rate) }}
				}
				quietMenuButton(rateLabel(a.playbackRate()), "", false, func() []menuCommand { return rates }).Style(s.MinHeight(em(24)), s.Height(em(24)), s.Padding(0, em(7)), s.FontSize(em(captionSize)), s.FontFeatures("tnum")).Label(locales.PlayerSpeed()).Tooltip(locales.PlayerSpeed()).Disabled(disabled)
				loop := lobeToggle(&a.loop, "").Style(s.Width(em(26)), s.Height(em(26)), s.Padding(0)).Label(locales.PlayerLoop()).Tooltip(locales.PlayerLoop()).Disabled(disabled)
				if a.loop {
					loop.Style(s.Background(studioColors().selected)).Style(s.TextColor(s.Palette.Accent)).Style(s.BorderWidth(0), s.BorderColor(s.Transparent))
				} else {
					loop.Style(s.Background(s.Transparent)).Style(s.BorderWidth(0), s.BorderColor(s.Transparent))
					if !disabled {
						loop.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
					}
				}
				loop.Children(func() { icon("repeat") }).OnChange(viewAction(func() {
					a.applyPlayerSettings()
				}))
			}).Style(s.Padding(0), s.Gap(em(4)), s.ColumnStart(1), s.RowStart(int16(sideRow)), s.JustifySelf(s.Start))
			ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.ColumnStart(int16(audioColumn)), s.RowStart(int16(sideRow)), s.JustifySelf(s.End)).Children(func() {
				muteLabel, muteIcon := locales.PlayerMute(), "volume-2"
				if a.settings.Muted || a.settings.Volume == 0 {
					muteLabel, muteIcon = locales.PlayerUnmute(), "volume-x"
				}
				ui.Row().Style(s.Gap(em(6)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Toolbar(func() {
						toolIcon(muteLabel, muteIcon).Style(s.Width(em(26)), s.Height(em(26))).Tooltip(tooltipWithShortcut(muteLabel, "Alt+M")).OnClick(viewAction(func() { a.toggleMute(c.Now()) }))
					}).Style(s.Padding(0))
					volume := a.audibleVolume()
					lobeSlider(&volume, 0, 100).Style(s.Width(em(76))).Label(locales.PlayerVolume()).Tooltip(locales.PlayerVolumeValue(int(math.Round(volume)))).OnChange(viewAction(func() { a.setVolume(volume, false, c.Now()) }))
				})
				label, glyph := locales.PlayerFullscreen(), "maximize"
				if a.playerFullscreen {
					label, glyph = locales.PlayerExitFullscreen(), "minimize"
				}
				toolIcon(label, glyph).Style(s.Width(em(26)), s.Height(em(26))).Tooltip(label + " · F11").Disabled(!a.playerFullscreen && disabled).OnClick(viewAction(func() { a.setPlayerFullscreen(!a.playerFullscreen) }))
			})
		})
	})
}

// Share the monitor's short controls on displays too narrow for the full
// transport. Fullscreen still exposes all playback and volume controls.
func (a *NativeApp) compactTransport(width float32) {
	ui.Row().Style(s.Height(em(42)), s.NoShrink(true), s.Padding(0, em(10), 0, em(10)), s.Gap(em(6)), s.Align(s.Center)).Label(locales.A11yPlayerControls()).Children(func() {
		name, glyph := locales.PlayerPlay(), "play"
		if !a.paused {
			name, glyph = locales.PlayerPause(), "pause"
		}
		toolIcon(name, glyph).Style(s.Width(em(26)), s.Height(em(26))).Disabled(!a.playbackAvailable()).OnClick(viewAction(a.togglePlayback))
		if width >= em(260) {
			editableTimecode("wb-compact-pos", a.position, a.duration, em(captionSize), 500, s.Palette.TextMuted, !a.playbackAvailable(), a.seekPlayback)
		}
		at := a.position
		lobeSlider(&at, 0, max(.001, a.duration)).Style(s.Grow(1), s.MinWidth(0)).Label(locales.PlayerPosition()).Disabled(!a.playbackAvailable()).OnChange(viewAction(func() { a.seekPlayback(at) }))
		if width >= em(460) {
			muted(stamp(a.duration)).Style(s.FontFeatures("tnum"))
		}
		toolIcon(locales.PlayerFullscreen(), "maximize").Style(s.Width(em(26)), s.Height(em(26))).Disabled(!a.playbackAvailable()).OnClick(viewAction(func() { a.setPlayerFullscreen(true) }))
	})
}

// playerOverlay handles native clicks, imports and the context menu.
func (a *NativeApp) playerOverlay() {
	// Empty and populated viewports share the same native import target.
	c := ui.Current()
	layer := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).OnClick(viewAction(a.togglePlayback))
	dragOver := ui.NewSignal(false)
	layer.OnFileDragOver(func(over bool) { dragOver.Set(over && !a.workbenchBusy()) }).Style(s.When(dragOver, s.BorderWidth(2), s.BorderColor(s.Palette.Accent)))
	if a.mediaPath == "" {
		layer.Style(s.Gap(em(10))).Style(s.Padding(em(12))).Children(func() {
			monitorInk := s.Hex("#8C8C96")
			if c.Preferences().HighContrast {
				monitorInk = s.Palette.TextMuted
			}
			ui.Icon(icons["file-video"]).Style(s.Width(em(28)), s.Height(em(28)), s.TextColor(monitorInk))
			button := iconButton(locales.PlayerAddVideo(), "folder-open").Style(s.MinHeight(em(34)), s.Padding(em(6), em(16)), s.Radius(em(8))).Disabled(a.workbenchBusy()).OnClick(viewAction(a.pickFiles))
			if !c.Preferences().HighContrast {
				bg, border := s.Hex("#1C1C22"), s.Hex("#2C2C34")
				button.Style(s.Hover(s.Background(s.Hex("#26262E")), s.BorderColor(s.Hex("#3C3C48"))))
				button.Style(s.Background(bg)).Style(s.BorderWidth(1), s.BorderColor(border)).Style(s.TextColor(s.Hex("#F4F4F6")))
			}
			ui.Text(func() string {
				if dragOver.Get() {
					return locales.PlayerDropRelease()
				}
				return locales.PlayerDropHint()
			}).Style(s.FontSize(em(captionSize)), s.TextColor(monitorInk), s.TextAlign(s.Center))
		})
		layer.OnFileDrop(func(paths []string) {
			defer refreshView()
			if len(paths) > 0 && !a.workbenchBusy() {
				a.acceptFiles(paths)
			}
		})
		return
	}
	layer.OnFileDrop(func(paths []string) {
		defer refreshView()
		if len(paths) > 0 && !a.workbenchBusy() {
			a.acceptFiles(paths)
		}
	})
	ui.Show(dragOver, func() {
		layer.Children(func() {
			pill := ui.Row().Style(s.Padding(em(8), em(16)), s.Radius(em(6)), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent)).Children(func() {
				ui.Text(locales.PlayerDropRelease()).Style(s.FontWeight(500))
			})
			_ = pill
		})
	})
	layer.Label(locales.A11yVideo())
	if a.playerCodec != nil {
		layer.Children(func() { a.playerCodecView() })
		return
	}
	disabled := !a.playbackAvailable()
	playLabel := locales.PlayerPlay()
	if !a.paused {
		playLabel = locales.PlayerPause()
	}
	muteLabel := locales.PlayerMute()
	if a.settings.Muted || a.settings.Volume == 0 {
		muteLabel = locales.PlayerUnmute()
	}
	lobeContextMenu(layer, func() []menuCommand {
		return []menuCommand{
			{Label: playLabel, Disabled: disabled, Run: a.togglePlayback},
			{Label: locales.PlayerStart(), Disabled: disabled, Run: a.seekStart},
			{Label: locales.PlayerBack(), Disabled: disabled, Run: func() { a.seekBy(-15) }},
			{Label: locales.PlayerForward(), Disabled: disabled, Run: func() { a.seekBy(15) }},
			{Label: locales.PlayerEnd(), Disabled: disabled || a.duration <= 0, Run: a.seekEnd},
			{Divider: true},
			{Label: muteLabel, Run: func() { a.toggleMute(time.Now()) }},
		}
	})
}

// Progress owns the player's interaction until the task ends. All native
// playback entry points share this gate; unrelated busy operations do not.
func (a *NativeApp) playbackAvailable() bool {
	return a.mediaPath != "" && a.playerLoadCancel == nil && a.playerError == "" && (!a.composeRunning || a.composeInBackground || !a.composeShowsInWorkspace()) && !(a.recognitionRunning && a.studioPage == 0)
}

func (a *NativeApp) togglePlayback() {
	if a.playbackAvailable() {
		if a.player != nil {
			if a.player.Playing() {
				a.player.Pause()
			} else {
				a.player.Play()
			}
		}
	}
}

// Native shortcut routing leaves spaces to text inputs and focused controls,
// and suppresses workbench shortcuts behind a dialog.
func (a *NativeApp) playbackShortcut(play func()) {
	c := ui.Current()
	ui.Shortcut(0, ui.KeySpace, viewAction(func() {
		if a.playbackAvailable() && !a.anyModalOpen() && !c.FocusTakesText() {
			play()
		}
	}))
}

// Seeking to the beginning must not change play/pause, speed, or loop state.
func (a *NativeApp) seekStart() {
	if a.playbackAvailable() {
		a.seekPlayback(0)
	}
}

func (a *NativeApp) seekBy(seconds float64) {
	if !a.playbackAvailable() {
		return
	}
	a.seekPlayback(a.position + seconds)
}

// Pause before seeking so an enabled loop cannot restart at the end.
func (a *NativeApp) seekEnd() {
	if a.playbackAvailable() && a.duration > 0 {
		a.position, a.paused = a.duration, true
		a.pausePlayback()
		a.seekPlayback(a.duration)
	}
}

func (a *NativeApp) setPlayerFullscreen(full bool) {
	if full == a.playerFullscreen || full && (!a.playbackAvailable() || a.composing || !a.commitEdit(true)) {
		return
	}
	a.playerFullscreen = full
	a.editing = false
	a.pendingClick, a.rowClick = nil, nil
	if a.win != nil {
		a.win.SetFullScreen(full)
	}
}

// setVolume applies the level at once and remembers it shortly after the
// slider stops, as other preferences are.
func (a *NativeApp) setVolume(percent float64, muted bool, now time.Time) {
	a.settings.Volume = max(0, min(100, percent))
	a.settings.Muted = muted
	a.applyPlayerSettings()
	a.prefsSaveDue = now.Add(400 * time.Millisecond)
}

// toggleMute restores a silent slider to the default volume, else flips mute.
func (a *NativeApp) toggleMute(now time.Time) {
	if a.settings.Volume == 0 {
		a.setVolume(settings.Default().Volume, false, now)
		return
	}
	a.setVolume(a.settings.Volume, !a.settings.Muted, now)
}

// Keep the saved level while muted, but show and send the audible level as
// zero. Unmuting restores the saved value; dragging the slider unmutes it.
func (a *NativeApp) audibleVolume() float64 {
	if a.settings.Muted {
		return 0
	}
	return a.settings.Volume
}

// playbackRates are the supported forward playback speeds, slow to fast.
var playbackRates = []float64{0.5, 0.75, 1, 1.25, 1.5, 2}

// playbackRate is the speed chosen for this session, normal until one is.
func (a *NativeApp) playbackRate() float64 {
	if a.rate == 0 {
		return 1
	}
	return a.rate
}

// setPlaybackRate plays at rate, also the next videos: a new source starts
// at the default rate, which is set with it.
func (a *NativeApp) setPlaybackRate(rate float64) {
	a.rate = rate
	a.applyPlayerSettings()
}

// rateLabel writes a speed as players do: 0.75×, 1×, 2×.
func rateLabel(rate float64) string {
	return strconv.FormatFloat(rate, 'f', -1, 64) + "×"
}
