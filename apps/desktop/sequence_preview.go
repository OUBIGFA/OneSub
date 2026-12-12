package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// Only the monitor owns this temporary render. Never publish it as a graph
// result or let a cancelled revision replace a newer edit.
func (p *productionState) releaseProxy() {
	if p.proxyDir != "" {
		os.RemoveAll(p.proxyDir)
		p.proxyDir = ""
	}
}

func (a *NativeApp) prepareSequenceProxy() {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || len(n.Clips) == 0 || a.ffmpeg == "" {
		return
	}
	paths := make([]string, len(n.Inputs))
	for i := range paths {
		m := p.source(i)
		if m == nil || m.path == "" {
			return
		}
		paths[i] = m.path
	}
	clips := slices.Clone(n.Clips)
	if !slices.ContainsFunc(clips, func(cl sequenceClip) bool { return cl.Track < 2 }) {
		return
	}
	p.closeMonitor()
	a.pausePlayback()
	ctx, cancel := context.WithCancel(context.Background())
	p.proxyCancel = cancel
	s, win, id := mcpServer{tools: a.toolset()}, a.win, n.ID
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(350 * time.Millisecond):
		}
		dir, err := os.MkdirTemp(s.tools.worker.Scratch, "timeline-")
		var info media.Info
		if err == nil {
			info, err = s.renderProxy(ctx, dir, paths, clips)
		}
		win.Update(func() {
			if ctx.Err() != nil || err != nil || a.studioPage != 1 || p.sequence != id {
				if dir != "" {
					os.RemoveAll(dir)
				}
				if ctx.Err() == nil {
					cancel()
					p.proxyCancel = nil
					if err != nil {
						a.showError("timeline-preview", err.Error())
					}
				}
				return
			}
			a.clearError("timeline-preview")
			a.showStudioMedia(id, filepath.Join(dir, "preview.mp4"), info)
			p.proxyDir = dir
			if p.monitorPlayer == nil {
				p.releaseProxy()
				return
			}
			p.monitorPlayer.Seek(min(p.playhead, p.end()))
		})
	}()
}

func (s mcpServer) renderProxy(ctx context.Context, dir string, paths []string, clips []sequenceClip) (media.Info, error) {
	args, duration, err := s.sequenceOutput(ctx, dir, paths, clips, true)
	if err != nil {
		return media.Info{}, err
	}
	path := filepath.Join(dir, "preview.mp4")
	if err := s.ff(ctx, append(args, "-preset", "ultrafast", "-threads", "4", path)...); err != nil {
		return media.Info{}, err
	}
	info, err := media.Probe(ctx, s.probePath(), path)
	if err == nil && (!info.HasVideo() || info.DurationMs() < duration-100 || info.DurationMs() > duration+100) {
		err = errors.New(locales.StudioPreviewInvalid())
	}
	return info, err
}
