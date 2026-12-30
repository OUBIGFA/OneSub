package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

func speechSpans(lines []subtitle.Cue) []flowSpan {
	var spans []flowSpan
	for _, line := range lines {
		spans = append(spans, flowSpan{Start: line.StartMs, End: line.EndMs})
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	// Overlapping speakers share the same video; never repeat the overlap.
	out := spans[:0]
	for _, r := range spans {
		if i := len(out) - 1; i >= 0 && r.Start <= out[i].End {
			out[i].End = max(out[i].End, r.End)
		} else {
			out = append(out, r)
		}
	}
	return out
}

func srtClock(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func (span flowSpan) duration() int64 {
	if span.timing != nil {
		return span.timing.Length
	}
	return span.End - span.Start
}

func (span flowSpan) timelineOffset(at int64) int64 {
	if span.timing == nil {
		return at - span.Start
	}
	progress := timelineFraction(span.timing.SpeedCurve, float64(at-span.Start)/float64(span.End-span.Start))
	if span.timing.Reverse {
		progress = 1 - progress
	}
	return int64(math.Round(progress * float64(span.timing.Length)))
}

func projectedLines(lines []subtitle.Cue, spans []flowSpan) []subtitle.Cue {
	var result []subtitle.Cue
	var offset int64
	for _, r := range spans {
		if r.Source == 0 {
			first := len(result)
			for index, line := range lines {
				start, end := max(line.StartMs, r.Start), min(line.EndMs, r.End)
				if start >= end {
					continue
				}
				line.Position = index + 1
				start, end = r.timelineOffset(start), r.timelineOffset(end)
				if start == end {
					continue
				}
				line.StartMs, line.EndMs = offset+min(start, end), offset+max(start, end)
				result = append(result, line)
			}
			if r.timing != nil && r.timing.Reverse {
				reversed := result[first:]
				sort.SliceStable(reversed, func(left, right int) bool { return reversed[left].StartMs < reversed[right].StartMs })
			}
		}
		offset += r.duration()
	}
	return result
}

// Project into a fresh, plain SRT. Never rewrite or unlock the source document.
func projectLines(path string, lines []subtitle.Cue, spans []flowSpan) error {
	var text strings.Builder
	for i, line := range projectedLines(lines, spans) {
		fmt.Fprintf(&text, "%d\n%s --> %s\n%s\n\n", i+1, srtClock(line.StartMs), srtClock(line.EndMs), line.Text)
	}
	if text.Len() == 0 {
		return errors.New("no subtitles in the selected ranges")
	}
	return subtitle.Publish(path, []byte(text.String()))
}

func (s mcpServer) ff(ctx context.Context, args ...string) error {
	cmd := jobs.CommandContext(ctx, s.tools.ffmpeg, append([]string{"-nostdin", "-n", "-v", "error", "-xerror"}, args...)...)
	return jobs.Run(ctx, cmd, nil)
}

func isVideoOutputNodeKind(kind string) bool {
	switch kind {
	case "sequence", "story", "overlay", "autocut", "edit", "soundtrack", "compose":
		return true
	default:
		return false
	}
}

func (s mcpServer) videoNodeFilter(ctx context.Context, dir string, n flowNode, paths []string, maxHeight int) (media.FilterSource, []flowSpan, error) {
	switch n.Kind {
	case "sequence":
		f, err := s.sequenceFilter(ctx, dir, paths, n, false, maxHeight)
		return f, sequenceSpans(n.Clips), err
	case "story":
		voice, err := media.Probe(ctx, s.probePath(), paths[0])
		if err != nil {
			return media.FilterSource{}, nil, err
		}
		d := voice.DurationMs()
		count := int64(len(paths) - 1)
		var shots []flowSpan
		for i := range count {
			shots = append(shots, flowSpan{Source: int(i), End: d*(i+1)/count - d*i/count})
		}
		f, err := s.editFilter(ctx, dir, paths[1:], shots, paths[0], maxHeight)
		return f, nil, err
	case "overlay":
		w := n.Width
		if w == 0 {
			w = 320
		}
		info, err := media.Probe(ctx, s.probePath(), paths[0])
		if err != nil {
			return media.FilterSource{}, nil, err
		}
		var bw, bh int
		hasAudio := false
		for _, st := range info.Streams {
			if st.CodecType == "video" && st.Disposition.AttachedPic == 0 && bw == 0 {
				bw, bh = st.Width/2*2, st.Height/2*2
			}
			if st.CodecType == "audio" {
				hasAudio = true
			}
		}
		ow, oh := capSequenceDimensions(bw, bh, maxHeight)
		scaleBase := ""
		pipW, pipX, pipY := w, n.X, n.Y
		if maxHeight > 0 && bw > 0 && ow < bw {
			ratio := float64(ow) / float64(bw)
			pipW = max(2, int(math.Round(float64(w)*ratio))/2*2)
			pipX = int(math.Round(float64(n.X) * ratio))
			pipY = int(math.Round(float64(n.Y) * ratio))
			scaleBase = fmt.Sprintf("[0:V:0]scale=%d:%d[bg];", ow, oh)
		}
		bgRef := "[0:V:0]"
		if scaleBase != "" {
			bgRef = "[bg]"
		}
		filter := fmt.Sprintf("%s[1:V:0]scale=%d:-2[pip];%s[pip]overlay=x=%d:y=%d:eof_action=pass[v]", scaleBase, pipW, bgRef, pipX, pipY)
		audioMap := ""
		if hasAudio {
			audioMap = "0:a:0?"
		}
		return media.FilterSource{
			Inputs:     []string{"-i", paths[0], "-i", paths[1]},
			Inline:     filter,
			VideoMap:   "[v]",
			AudioMap:   audioMap,
			Width:      ow,
			Height:     oh,
			DurationMs: info.DurationMs(),
		}, nil, nil
	case "autocut", "edit":
		spans := n.Spans
		srcPaths := paths
		if n.Kind == "autocut" {
			doc, _, err := s.readDocument(ctx, paths[1])
			if err != nil {
				return media.FilterSource{}, nil, err
			}
			spans = speechSpans(doc.Cues)
			srcPaths = paths[:1]
		}
		f, err := s.editFilter(ctx, dir, srcPaths, spans, "", maxHeight)
		return f, spans, err
	case "soundtrack":
		info, err := media.Probe(ctx, s.probePath(), paths[0])
		if err != nil {
			return media.FilterSource{}, nil, err
		}
		duration := info.DurationMs()
		voice, err := media.Probe(ctx, s.probePath(), paths[1])
		if err != nil {
			return media.FilterSource{}, nil, err
		}
		if voice.DurationMs() > duration+50 {
			return media.FilterSource{}, nil, errors.New("soundtrack exceeds video duration")
		}
		var bw, bh int
		for _, st := range info.Streams {
			if st.CodecType == "video" && st.Disposition.AttachedPic == 0 && bw == 0 {
				bw, bh = st.Width/2*2, st.Height/2*2
			}
		}
		ow, oh := capSequenceDimensions(bw, bh, maxHeight)
		return media.FilterSource{
			Inputs:     []string{"-i", paths[0], "-i", paths[1]},
			VideoMap:   "0:V:0",
			AudioMap:   "1:a:0",
			ExtraArgs:  []string{"-af", "apad", "-t", seconds(duration)},
			CopyVideo:  true,
			Width:      ow,
			Height:     oh,
			DurationMs: duration,
		}, nil, nil
	default:
		return media.FilterSource{}, nil, errors.New("not a video filter node")
	}
}

func (s mcpServer) renderNode(ctx context.Context, n flowNode, paths []string, base string) (string, []flowSpan, error) {
	dir, err := os.MkdirTemp(filepath.Dir(base), ".render-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(dir)
	var duration int64
	var args []string
	ext := ".wav"
	switch n.Kind {
	case "sequence", "story", "overlay", "autocut", "edit", "soundtrack":
		ext = ".mp4"
		var f media.FilterSource
		f, n.Spans, err = s.videoNodeFilter(ctx, dir, n, paths, 0)
		if err == nil {
			duration = f.DurationMs
			args = append(args, f.Inputs...)
			if f.ScriptPath != "" {
				args = append(args, "-/filter_complex", f.ScriptPath)
			} else if f.Inline != "" {
				args = append(args, "-filter_complex", f.Inline)
			}
			args = append(args, "-map", f.VideoMap)
			if f.AudioMap != "" {
				args = append(args, "-map", f.AudioMap)
			}
			args = append(args, f.ExtraArgs...)
			if f.FPS > 0 {
				args = append(args, "-r", fmt.Sprint(f.FPS))
			}
			if f.CopyVideo {
				args = append(args, "-c:v", "copy")
			} else {
				args = append(args, media.H264EncodeArgsForSize(ctx, s.tools.ffmpeg, f.Width, f.Height, 18, false, "")...)
			}
			if f.AudioMap != "" {
				args = append(args, "-c:a", "aac")
			}
		}
	case "mix":
		var filters, labels strings.Builder
		for i, path := range paths {
			args = append(args, "-i", path)
			gain := 1.0
			if len(n.Gains) > 0 {
				gain = n.Gains[i]
			}
			fmt.Fprintf(&filters, "[%d:a:0]volume=%f[a%d];", i, gain, i)
			fmt.Fprintf(&labels, "[a%d]", i)
		}
		args = append(args, "-filter_complex", fmt.Sprintf("%s%samix=inputs=%d:normalize=0,alimiter=level=false:latency=true", filters.String(), labels.String(), len(paths)))
	case "speak", "dub":
		args, duration, err = s.speechArgs(ctx, n, paths, dir)
	default:
		return "", nil, errors.New("no renderer for node")
	}
	if err != nil {
		return "", nil, err
	}
	temp := filepath.Join(dir, "render"+ext)
	if err = s.ff(ctx, append(args, temp)...); err != nil {
		return "", nil, err
	}
	info, err := media.Probe(ctx, s.probePath(), temp)
	if err != nil {
		return "", nil, err
	}
	if info.DurationMs() <= 0 || duration > 0 && math.Abs(float64(info.DurationMs()-duration)) > 100 || info.HasVideo() != (ext == ".mp4") {
		return "", nil, fmt.Errorf("unexpected output streams or duration: %d ms, expected %d ms", info.DurationMs(), duration)
	}
	if err = s.ff(ctx, "-i", temp, "-map", "0", "-f", "null", "-"); err != nil {
		return "", nil, err
	}
	if err = ctx.Err(); err != nil {
		return "", nil, err
	}
	return base + ext, n.Spans, os.Link(temp, base+ext)
}

func seconds(ms int64) string { return fmt.Sprintf("%.3f", float64(ms)/1000) }

func (s mcpServer) editArgs(ctx context.Context, dir string, paths []string, spans []flowSpan, narration string) ([]string, int64, error) {
	f, err := s.editFilter(ctx, dir, paths, spans, narration, 0)
	if err != nil {
		return nil, 0, err
	}
	args := append([]string{}, f.Inputs...)
	args = append(args, "-/filter_complex", f.ScriptPath, "-map", f.VideoMap, "-map", f.AudioMap)
	args = append(args, media.H264EncodeArgsForSize(ctx, s.tools.ffmpeg, f.Width, f.Height, 18, false, "")...)
	args = append(args, "-c:a", "aac")
	return args, f.DurationMs, nil
}

func (s mcpServer) editFilter(ctx context.Context, dir string, paths []string, spans []flowSpan, narration string, maxHeight int) (media.FilterSource, error) {
	if len(spans) == 0 {
		return media.FilterSource{}, errors.New("no speech intervals")
	}
	var fInputs []string
	inputCount := 0
	var filters, join strings.Builder
	var duration int64
	var width, height int
	infos := make([]media.Info, len(paths))
	for i, path := range paths {
		info, err := media.Probe(ctx, s.probePath(), path)
		if err != nil {
			return media.FilterSource{}, err
		}
		if !info.HasVideo() {
			return media.FilterSource{}, fmt.Errorf("input %d has no video", i)
		}
		infos[i] = info
		if i == 0 {
			for _, stream := range info.Streams {
				if stream.CodecType == "video" && stream.Disposition.AttachedPic == 0 {
					width, height = stream.Width/2*2, stream.Height/2*2
					break
				}
			}
		}
	}
	width, height = capSequenceDimensions(width, height, maxHeight)
	for i, r := range spans {
		info := infos[r.Source]
		stillSrc := hasAlpha(info)
		if r.Start < 0 || r.Start >= r.End || (!stillSrc && r.End > info.DurationMs()) {
			return media.FilterSource{}, fmt.Errorf("range %d outside source duration", i+1)
		}
		d := r.End - r.Start
		duration += d
		inIdx := inputCount
		inputCount++
		if r.Start > 0 {
			fInputs = append(fInputs, "-ss", seconds(r.Start))
		}
		if stillSrc {
			if info.DurationMs() > r.Start+d+2000 {
				fInputs = append(fInputs, "-t", seconds(d+2000))
			}
			fInputs = append(fInputs, "-i", paths[r.Source])
			fmt.Fprintf(&filters, "[%d:V:0]fps=30,tpad=stop_mode=clone:stop_duration=%s,trim=start=0:duration=%s,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p[v%d];\n", inIdx, seconds(d), seconds(d), width, height, width, height, i)
		} else {
			fInputs = append(fInputs, "-t", seconds(d+50), "-i", paths[r.Source])
			fmt.Fprintf(&filters, "[%d:V:0]trim=start=0:duration=%s,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p[v%d];\n", inIdx, seconds(d), width, height, width, height, i)
		}
		if narration != "" {
			fmt.Fprintf(&join, "[v%d]", i)
			continue
		}
		audio := false
		for _, st := range info.Streams {
			if st.CodecType == "audio" {
				audio = true
				break
			}
		}
		if audio {
			fmt.Fprintf(&filters, "[%d:a:0]atrim=start=0:duration=%s,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=stereo,apad,atrim=duration=%s[a%d];\n", inIdx, seconds(d), seconds(d), i)
		} else {
			fmt.Fprintf(&filters, "anullsrc=r=48000:cl=stereo:d=%s[a%d];\n", seconds(d), i)
		}
		fmt.Fprintf(&join, "[v%d][a%d]", i, i)
	}
	// Keep long timelines out of the Windows command line.
	if narration != "" {
		narIdx := inputCount
		inputCount++
		fInputs = append(fInputs, "-i", narration)
		fmt.Fprintf(&filters, "%sconcat=n=%d:v=1:a=0[v];[%d:a:0]anull[a]", join.String(), len(spans), narIdx)
	} else {
		fmt.Fprintf(&filters, "%sconcat=n=%d:v=1:a=1[v][a]", join.String(), len(spans))
	}
	graph := filepath.Join(dir, "edit.txt")
	if err := os.WriteFile(graph, []byte(filters.String()), 0600); err != nil {
		return media.FilterSource{}, err
	}
	return media.FilterSource{
		Inputs:     fInputs,
		ScriptPath: graph,
		VideoMap:   "[v]",
		AudioMap:   "[a]",
		Width:      width,
		Height:     height,
		DurationMs: duration,
	}, nil
}
