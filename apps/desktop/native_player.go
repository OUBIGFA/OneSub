package main

import (
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

// nativePlayer keeps one playback clock: the system video player, or MyGo's
// audio player for files without a video stream. All controls run on the UI thread.
type nativePlayer struct {
	video       *ui.VideoPlayer
	audio       *audio.Player
	decoder     *media.PCMDecoder
	codedAspect float64 // available before the first native texture arrives
	pausedAt    time.Duration
	hasPausedAt bool
}

func openNativePlayer(path, ffmpeg string, info media.Info) (*nativePlayer, error) {
	if info.HasVideo() {
		v, err := video.Open(path)
		if err != nil {
			return nil, err
		}
		v.Pause()
		v.Seek(0)
		p := &nativePlayer{video: v, pausedAt: 0, hasPausedAt: true}
		for _, stream := range info.Streams {
			if stream.CodecType == "video" && stream.Disposition.AttachedPic == 0 && stream.Width > 0 && stream.Height > 0 {
				p.codedAspect = float64(stream.Width) / float64(stream.Height)
				break
			}
		}
		return p, nil
	}
	d := media.NewPCMDecoder(ffmpeg, path, time.Duration(info.DurationMs())*time.Millisecond)
	return &nativePlayer{audio: audio.NewPlayer(d).SetPreservesPitch(true), decoder: d}, nil
}

func (p *nativePlayer) Play() {
	if p.video != nil {
		p.hasPausedAt = false
		p.video.Play()
	} else if p.audio != nil {
		p.audio.Play()
	}
}
func (p *nativePlayer) Pause() {
	if p.video != nil {
		wasPlaying := p.video.Playing()
		p.video.Pause()
		if wasPlaying {
			p.pausedAt = p.video.Position()
			p.hasPausedAt = true
		}
	} else if p.audio != nil {
		p.audio.Pause()
	}
}
func (p *nativePlayer) Playing() bool {
	if p.video != nil {
		return p.video.Playing()
	}
	return p.audio != nil && p.audio.Playing()
}
func (p *nativePlayer) Seek(position time.Duration) {
	position = max(0, position)
	if d := p.Duration(); d > 0 && position > d {
		position = d
	}
	if p.video != nil {
		if !p.video.Playing() {
			if p.hasPausedAt && p.video.Ready() && (position-p.pausedAt).Abs() < 500*time.Microsecond {
				return
			}
			p.pausedAt = position
			p.hasPausedAt = true
		} else {
			p.hasPausedAt = false
		}
		p.video.Seek(position)
	} else if p.audio != nil {
		p.audio.Seek(position)
	}
}
func (p *nativePlayer) Position() time.Duration {
	if p.video != nil {
		if !p.video.Playing() && p.hasPausedAt {
			if d := p.video.Duration(); d > 0 && p.pausedAt > d {
				return d
			}
			return p.pausedAt
		}
		return p.video.Position()
	}
	if p.audio != nil {
		return p.audio.Position()
	}
	return 0
}
func (p *nativePlayer) Duration() time.Duration {
	if p.video != nil {
		return p.video.Duration()
	}
	if p.audio != nil {
		return p.audio.Duration()
	}
	return 0
}
func (p *nativePlayer) SetRate(rate float64) {
	if p.video != nil {
		p.video.SetRate(rate)
	} else if p.audio != nil {
		p.audio.SetSpeed(rate)
	}
}
func (p *nativePlayer) SetLoop(loop bool) {
	if p.video != nil {
		p.video.SetLoop(loop)
	} else if p.audio != nil {
		p.audio.SetLoop(loop)
	}
}
func (p *nativePlayer) SetVolume(volume float64, muted bool) {
	if muted {
		volume = 0
	}
	if p.video != nil {
		// MyGo treats SetMuted videos as decorative motion and may suspend
		// them. A subtitle editor's explicit playback remains media at zero
		// volume, including with ReduceMotion or while its window is hidden.
		p.video.SetVolume(volume)
	} else if p.audio != nil {
		p.audio.SetVolume(volume)
	}
}
func (p *nativePlayer) Ready() bool { return p.video == nil || p.video.Ready() }
func (p *nativePlayer) Err() error {
	if p.video != nil {
		return p.video.Err()
	}
	if p.decoder != nil {
		return p.decoder.Err()
	}
	return nil
}
func (p *nativePlayer) Close() {
	if p.video != nil {
		p.video.Close()
		p.video = nil
	}
	if p.decoder != nil {
		p.decoder.Close()
		p.decoder = nil
	}
	if p.audio != nil {
		p.audio.Close()
		p.audio = nil
	}
}
