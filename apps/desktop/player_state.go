package main

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func stamp(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		seconds = 0
	}
	ms := int64(math.Round(seconds * 1000))
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
func (a *NativeApp) loadVideo() {
	a.closePlayer()
	if a.mediaPath == "" || a.win == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.playerLoadCancel = cancel
	path, generation := a.mediaPath, a.mediaGeneration
	go func() {
		info, err := media.Probe(ctx, a.probe, path)
		var missing *playbackCodec
		var codecErr error
		if err == nil {
			missing, codecErr = missingPlaybackCodec(info, runtime.GOOS, media.SystemVideoDecoderAvailable)
		}
		if ctx.Err() != nil {
			return
		}
		a.update(func() {
			if generation != a.mediaGeneration {
				return
			}
			cancel()
			a.playerLoadCancel = nil
			if err == nil {
				a.position, a.duration, a.paused = 0, float64(info.DurationMs())/1000, true
				a.frameAspect = info.FrameAspect()
			}
			if missing != nil {
				a.playerCodec = missing
				a.playerError = locales.PlayerCodecMissing(missing.name)
				a.showError("player", a.playerError)
				return
			}
			if err == nil {
				a.player, err = openNativePlayer(path, a.ffmpeg, info)
			}
			if err != nil {
				if codecErr != nil {
					err = fmt.Errorf("%w; decoder check: %v", err, codecErr)
				}
				a.playerError = locales.ErrPlayer(err.Error())
				a.showError("player", a.playerError)
				return
			}
			a.applyPlayerSettings()
			a.playerReady, a.previewPending = true, true
			a.clearError("player")
		})
	}()
}

// MyGo repaints just the video texture. Sample the same clock for the
// transport, ASS overlay and cue list even when there is no other input.
func (a *NativeApp) syncPlayer() {
	if a.player == nil {
		return
	}
	p := a.player
	paused := !p.Playing()
	if a.paused && !paused && !a.followHeld && a.pendingClick == nil {
		a.list.StopScroll()
		a.activeCue = -1
		a.resumeFollow()
	}
	if p.Ready() {
		a.position, a.paused = p.Position().Seconds(), paused
		if duration := p.Duration().Seconds(); duration > 0 {
			a.duration = duration
		}
	}
	message := ""
	if err := p.Err(); err != nil {
		message = locales.ErrPlayer(err.Error())
	}
	if message != a.playerError {
		a.playerError = message
		a.showError("player", message)
	}
	if message == "" && !p.Ready() {
		restartViewAfter(33 * time.Millisecond)
	}
}

// Playback advances independently of window edits in MyGo 1.0. Keep the
// transport and ASS layer live without replacing every panel on every frame.
func (a *NativeApp) playbackClock() *ui.Signal[float64] {
	clock := ui.NewSignal(a.position)
	p := a.player
	if p == nil || !p.Ready() || !p.Playing() || a.playerError != "" {
		return clock
	}
	cues := a.activeDocument().Cues
	if a.showsTranslationProgress() {
		cues = a.translationLive.units
	}
	// In fullscreen the previous/next buttons use the playhead, including
	// gaps between cues, even when list following is disabled.
	if !a.playerFullscreen && (!a.settings.FollowPlayback || a.followHeld) {
		cues = nil
	}
	last := cueAt(cues, a.position)
	ui.OnFrame(func(ui.Frame) bool {
		if a.player != p {
			return false
		}
		if !p.Playing() || !p.Ready() || p.Err() != nil {
			a.refresh()
			return false
		}
		a.position = p.Position().Seconds()
		clock.Set(a.position)
		a.renderNativeSubtitles()
		if current := cueAt(cues, a.position); current != last && (current >= 0 || a.playerFullscreen) {
			last = current
			a.viewState.publishFrameRefresh()
		}
		return true
	})
	return clock
}

func (a *NativeApp) applyPlayerSettings() {
	if m := a.production.monitorPlayer; m != nil {
		m.SetVolume(a.audibleVolume()/100, a.settings.Muted)
	}
	if m := a.production.program; m != nil {
		m.SetVolume(a.audibleVolume()/100, a.settings.Muted)
	}
	if a.player == nil {
		return
	}
	a.player.SetVolume(a.audibleVolume()/100, a.settings.Muted)
	a.player.SetRate(a.playbackRate())
	a.player.SetLoop(a.loop)
}

func (a *NativeApp) pausePlayback() {
	if a.player != nil {
		a.player.Pause()
	}
	a.paused = true
}

func (a *NativeApp) seekPlayback(seconds float64) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return
	}
	seconds = max(0, seconds)
	if a.duration > 0 {
		seconds = min(seconds, a.duration)
	}
	a.position = seconds
	a.subtitleEpoch++
	a.subtitleFrameTime = -1
	if a.player != nil {
		a.player.Seek(time.Duration(seconds * float64(time.Second)))
	}
}

func (a *NativeApp) closePlayer() {
	a.mediaGeneration++
	if a.playerLoadCancel != nil {
		a.playerLoadCancel()
		a.playerLoadCancel = nil
	}
	if a.previewCancel != nil {
		a.previewCancel()
	}
	a.previewRunning = false
	if a.player != nil {
		a.player.Close()
		a.player = nil
	}
	a.clearNativeSubtitles()
	a.playerReady = false
	a.playerError = ""
	a.playerCodec = nil
	a.clearError("player")
}
