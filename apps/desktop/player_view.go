package main

import (
	"math"
	"strconv"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The global file bar names the document. Give the entire monitor above
// the transport to the picture, including before a file has been opened.
func (a *NativeApp) playerView(c *ui.Context) {
	width, _ := c.Size()
	a.playerViewAtWidth(c, width)
}

func (a *NativeApp) playerViewAtWidth(c *ui.Context, width float32) {
	scale := 1.0
	if a.win != nil {
		// Window bounds select the display's pixel density only; native layout
		// still determines every control and media rectangle in this frame.
		scale = mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor
	}
	a.subtitleTargetWidth = int(math.Ceil(float64(width) * max(1, scale)))
	ui.Column(c).Fill().Label(locales.A11yPlayer()).Children(func() {
		a.playerSurface(c)
		if a.playerCodec == nil {
			a.transportBar(c, width)
		}
	})
}

// Video and ASS are ordinary native scene layers. They share a contained
// viewport resolved by this frame's layout, including during fullscreen resize.
func (a *NativeApp) playerSurface(c *ui.Context) {
	ui.Column(c).Grow(1).MinHeight(0).Center().Clip().Background(ui.RGB(0, 0, 0)).Label(locales.A11yPlayerSurface()).Children(func() {
		aspect := a.frameAspect
		if !(aspect > 0) || math.IsInf(aspect, 0) {
			aspect = 16.0 / 9
		}
		ui.Column(c).Fill().MinHeight(0).Center().Label(locales.A11yPlayerViewport()).Children(func() {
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
				ui.Video(c, a.player.video).WidthPercent(float32(100/correction)).HeightPercent(100).MinWidth(0).MinHeight(0).Shrink(0).Fit(ui.Contain).Scale(float32(correction), 1)
			}
			if a.subtitleBitmap != nil {
				ui.Image(c, a.subtitleBitmap).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain)
			}
		})
		ui.Column(c.Key("player-overlay")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Children(func() {
			switch {
			case a.recognitionRunning && a.studioPage == 0:
				ui.Column(c).Fill().Background(c.Theme().Background).Children(func() { a.recognitionProgressView(c) })
			case a.composeRunning && !a.composeInBackground && a.composeShowsInWorkspace():
				ui.Column(c).Fill().Background(c.Theme().Background).Children(func() { a.composeProgressView(c) })
			default:
				a.playerOverlay(c)
			}
		})
	})
	// Video advances its native state while building its element. Read that
	// state before controls and subtitles so the final frame shows paused.
	a.syncPlayer(c)
	a.renderNativeSubtitles()
}

// Equal grid tracks center transport on the picture, independently of the
// side controls. Narrow panes put those controls below the centered transport.
func (a *NativeApp) transportBar(c *ui.Context, width float32) {
	if width < em(c, 320) && !a.playerFullscreen {
		a.compactTransport(c, width)
		return
	}
	disabled := !a.playbackAvailable()
	look := studioColors(c)
	t := c.Theme()
	ui.Column(c).Padding(em(c, 8), em(c, 14), em(c, 10), em(c, 14)).Gap(em(c, 6)).Shrink(0).Background(look.panel).Label(locales.A11yPlayerControls()).Children(func() {
		ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			posColor := t.TextMuted
			if a.playbackAvailable() {
				posColor = t.Text
			}
			editableTimecode(c, "wb-pos", a.position, a.duration, em(c, 15), 600, posColor, disabled, a.seekPlayback)
			value := a.position
			lobeSlider(c, &value, 0, math.Max(a.duration, .001)).Grow(1).MinWidth(0).Label(locales.PlayerPosition()).Disabled(disabled).OnChange(func() { a.seekPlayback(value) })
			ui.Text(c, stamp(a.duration)).Font(monoFont).FontSize(em(c, captionSize)).FontFeatures("tnum").TextColor(t.TextMuted.Alpha(0.75)).NoWrap().Shrink(0)
		})
		compact := width < em(c, 640)
		commands := ui.Grid(c).ColumnTracks(ui.Fr(1), ui.FitContent(), ui.Fr(1)).Gap(em(c, 6)).AlignItems(ui.Center)
		if compact {
			commands.ColumnTracks(ui.FitContent(), ui.Fr(1))
		}
		commands.Children(func() {
			transport := ui.Toolbar(c, func() {
				toolIcon(c, locales.PlayerStart(), "skip-back").Size(em(c, 26), em(c, 26)).Disabled(disabled).OnClick(a.seekStart)
				toolIcon(c, locales.PlayerBack(), "rewind").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.PlayerBack(), "Alt+←")).Disabled(disabled).OnClick(func() { a.seekBy(-15) })
				toolIcon(c, locales.PlayerPreviousCue(), "chevron-left").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.PlayerPreviousCue(), "Alt+↑")).Disabled(a.adjacentPlayerCue(-1) < 0).OnClick(func() { a.stepPlayerCue(-1) })
				label, name := locales.PlayerPlay(), "play"
				if !a.paused {
					label, name = locales.PlayerPause(), "pause"
				}
				playBtn := toolIcon(c, label, name).Size(em(c, 30), em(c, 30)).Radius(em(c, 6)).Tooltip(locales.PlayerSpaceShortcut()).Disabled(disabled).OnClick(a.togglePlayback)
				if !c.Preferences().HighContrast {
					ink := t.Text
					if disabled {
						ink = t.TextMuted
					}
					playBtn.Border(0, ui.Transparent).TextColor(ink)
					if !playBtn.Hovered() && !playBtn.Pressed() {
						playBtn.Background(ui.Transparent)
					}
				}
				toolIcon(c, locales.PlayerNextCue(), "chevron-right").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.PlayerNextCue(), "Alt+↓")).Disabled(a.adjacentPlayerCue(1) < 0).OnClick(func() { a.stepPlayerCue(1) })
				toolIcon(c, locales.PlayerForward(), "fast-forward").Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(locales.PlayerForward(), "Alt+→")).Disabled(disabled).OnClick(func() { a.seekBy(15) })
				toolIcon(c, locales.PlayerEnd(), "skip-forward").Size(em(c, 26), em(c, 26)).Disabled(disabled || a.duration <= 0).OnClick(a.seekEnd)
			}).Gap(em(c, 2)).Padding(0).AlignItems(ui.Center).JustifySelf(ui.Center).ColumnStart(2).RowStart(1)
			sideRow, audioColumn := 1, 3
			if compact {
				transport.ColumnStart(1).ColumnSpan(2)
				sideRow, audioColumn = 2, 2
			}
			ui.Toolbar(c, func() {
				rates := make([]menuCommand, len(playbackRates))
				for i, rate := range playbackRates {
					rates[i] = menuCommand{Label: rateLabel(rate), Checkable: true, Checked: rate == a.playbackRate(), Run: func() { a.setPlaybackRate(rate) }}
				}
				quietMenuButton(c, rateLabel(a.playbackRate()), "", false, func() []menuCommand { return rates }).MinHeight(em(c, 24)).Height(em(c, 24)).Padding(0, em(c, 7)).FontSize(em(c, captionSize)).Label(locales.PlayerSpeed()).Tooltip(locales.PlayerSpeed()).Disabled(disabled).FontFeatures("tnum")
				loop := lobeToggle(c, &a.loop, "").Size(em(c, 26), em(c, 26)).Padding(0).Label(locales.PlayerLoop()).Tooltip(locales.PlayerLoop()).Disabled(disabled)
				if a.loop {
					loop.Background(studioColors(c).selected).TextColor(c.Theme().Accent).Border(0, ui.Transparent)
				} else {
					loop.Background(ui.Transparent).Border(0, ui.Transparent)
					if loop.Hovered() && !disabled {
						loop.Background(c.Theme().SurfaceHover)
					}
				}
				if loop.Children(func() { icon(c, "repeat") }).Changed() {
					a.applyPlayerSettings()
				}
			}).Padding(0).Gap(em(c, 4)).ColumnStart(1).RowStart(sideRow).JustifySelf(ui.Start)
			ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).ColumnStart(audioColumn).RowStart(sideRow).JustifySelf(ui.End).Children(func() {
				muteLabel, muteIcon := locales.PlayerMute(), "volume-2"
				if a.settings.Muted || a.settings.Volume == 0 {
					muteLabel, muteIcon = locales.PlayerUnmute(), "volume-x"
				}
				ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Toolbar(c, func() { toolIcon(c, muteLabel, muteIcon).Size(em(c, 26), em(c, 26)).Tooltip(tooltipWithShortcut(muteLabel, "Alt+M")).OnClick(func() { a.toggleMute(c.Now()) }) }).Padding(0)
					volume := a.audibleVolume()
					lobeSlider(c, &volume, 0, 100).Width(em(c, 76)).Label(locales.PlayerVolume()).Tooltip(locales.PlayerVolumeValue(int(math.Round(volume)))).OnChange(func() { a.setVolume(volume, false, c.Now()) })
				})
				label, glyph := locales.PlayerFullscreen(), "maximize"
				if a.playerFullscreen {
					label, glyph = locales.PlayerExitFullscreen(), "minimize"
				}
				toolIcon(c, label, glyph).Size(em(c, 26), em(c, 26)).Tooltip(label + " · F11").Disabled(!a.playerFullscreen && disabled).OnClick(func() { a.setPlayerFullscreen(!a.playerFullscreen) })
			})
		})
	})
}

// Share the monitor's short controls on displays too narrow for the full
// transport. Fullscreen still exposes all playback and volume controls.
func (a *NativeApp) compactTransport(c *ui.Context, width float32) {
	ui.Row(c).Height(em(c, 42)).Shrink(0).PaddingX(em(c, 10)).Gap(em(c, 6)).AlignItems(ui.Center).Label(locales.A11yPlayerControls()).Children(func() {
		name, glyph := locales.PlayerPlay(), "play"
		if !a.paused {
			name, glyph = locales.PlayerPause(), "pause"
		}
		toolIcon(c, name, glyph).Size(em(c, 26), em(c, 26)).Disabled(!a.playbackAvailable()).OnClick(a.togglePlayback)
		if width >= em(c, 260) {
			editableTimecode(c, "wb-compact-pos", a.position, a.duration, em(c, captionSize), 500, c.Theme().TextMuted, !a.playbackAvailable(), a.seekPlayback)
		}
		at := a.position
		lobeSlider(c, &at, 0, max(.001, a.duration)).Grow(1).MinWidth(0).Label(locales.PlayerPosition()).Disabled(!a.playbackAvailable()).OnChange(func() { a.seekPlayback(at) })
		if width >= em(c, 460) {
			muted(c, stamp(a.duration)).FontFeatures("tnum")
		}
		toolIcon(c, locales.PlayerFullscreen(), "maximize").Size(em(c, 26), em(c, 26)).Disabled(!a.playbackAvailable()).OnClick(func() { a.setPlayerFullscreen(true) })
	})
}

// playerOverlay handles native clicks, imports and the context menu.
func (a *NativeApp) playerOverlay(c *ui.Context) {
	// Empty and populated viewports share the same native import target.
	layer := ui.Column(c).Fill().Center().OnClick(a.togglePlayback)
	dragOver := layer.FileDragOver() && !a.workbenchBusy()
	if dragOver {
		layer.Border(2, c.Theme().Accent)
	}
	if a.mediaPath == "" {
		layer.Gap(em(c, 10)).Padding(em(c, 12)).Children(func() {
			monitorInk := ui.Hex("#8C8C96")
			if c.Preferences().HighContrast {
				monitorInk = c.Theme().TextMuted
			}
			ui.Icon(c, icons["file-video"]).Size(em(c, 28), em(c, 28)).TextColor(monitorInk)
			button := iconButton(c, locales.PlayerAddVideo(), "folder-open").MinHeight(em(c, 34)).Padding(em(c, 6), em(c, 16)).Radius(em(c, 8)).Disabled(a.workbenchBusy()).OnClick(a.pickFiles)
			if !c.Preferences().HighContrast {
				bg, border := ui.Hex("#1C1C22"), ui.Hex("#2C2C34")
				if button.Hovered() && !a.workbenchBusy() {
					bg, border = ui.Hex("#26262E"), ui.Hex("#3C3C48")
				}
				button.Background(bg).Border(1, border).TextColor(ui.Hex("#F4F4F6"))
			}
			hint := locales.PlayerDropHint()
			if dragOver {
				hint = locales.PlayerDropRelease()
			}
			ui.Text(c, hint).FontSize(em(c, captionSize)).TextColor(monitorInk).TextAlign(ui.Center)
		})
		if paths := layer.DroppedFiles(); len(paths) > 0 && !a.workbenchBusy() {
			a.acceptFiles(paths)
		}
		return
	}
	if paths := layer.DroppedFiles(); len(paths) > 0 && !a.workbenchBusy() {
		a.acceptFiles(paths)
	}
	if dragOver {
		layer.Children(func() {
			pill := ui.Row(c).Padding(em(c, 8), em(c, 16)).Radius(em(c, 6)).Background(c.Theme().Surface).Border(1, c.Theme().Accent).Children(func() {
				ui.Text(c, locales.PlayerDropRelease()).FontWeight(500)
			})
			_ = pill
		})
	}
	layer.Label(locales.A11yVideo())
	if a.playerCodec != nil {
		layer.Children(func() { a.playerCodecView(c) })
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
	lobeContextMenu(c, layer, func() []menuCommand {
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
func (a *NativeApp) playbackShortcut(c *ui.Context) bool {
	return a.playbackAvailable() && c.Shortcut(0, ui.KeySpace)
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
