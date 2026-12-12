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

func projectedLines(lines []subtitle.Cue, spans []flowSpan) []subtitle.Cue {
	var result []subtitle.Cue
	var offset int64
	for _, r := range spans {
		if r.Source == 0 {
			for index, line := range lines {
				start, end := max(line.StartMs, r.Start), min(line.EndMs, r.End)
				if start >= end {
					continue
				}
				line.Position = index + 1
				line.StartMs, line.EndMs = offset+start-r.Start, offset+end-r.Start
				result = append(result, line)
			}
		}
		offset += r.End - r.Start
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
	case "sequence":
		ext = ".mp4"
		args, duration, err = s.sequenceArgs(ctx, dir, paths, n.Clips)
		n.Spans = sequenceSpans(n.Clips)
	case "story":
		// Divide narration time equally among the supplied shots. Missing
		// footage is an error, never a silent freeze frame or a repeated shot.
		ext = ".mp4"
		voice, e := media.Probe(ctx, s.probePath(), paths[0])
		if e != nil {
			return "", nil, e
		}
		d := voice.DurationMs()
		count := int64(len(paths) - 1)
		var shots []flowSpan
		for i := range count {
			shots = append(shots, flowSpan{Source: int(i), End: d*(i+1)/count - d*i/count})
		}
		args, duration, err = s.editArgs(ctx, dir, paths[1:], shots, paths[0])
	case "overlay":
		ext = ".mp4"
		if n.Width == 0 {
			n.Width = 320
		}
		info, e := media.Probe(ctx, s.probePath(), paths[0])
		if e != nil {
			return "", nil, e
		}
		duration = info.DurationMs()
		filter := fmt.Sprintf("[1:V:0]scale=%d:-2[pip];[0:V:0][pip]overlay=x=%d:y=%d:eof_action=pass[v]", n.Width, n.X, n.Y)
		args = []string{"-i", paths[0], "-i", paths[1], "-filter_complex", filter, "-map", "[v]", "-map", "0:a:0?", "-c:v", "libx264", "-crf", "18", "-c:a", "aac"}
	case "autocut", "edit":
		if n.Kind == "autocut" {
			doc, _, e := s.readDocument(ctx, paths[1])
			if e != nil {
				return "", nil, e
			}
			n.Spans = speechSpans(doc.Cues)
			paths = paths[:1]
		}
		ext = ".mp4"
		args, duration, err = s.editArgs(ctx, dir, paths, n.Spans, "")
	case "soundtrack":
		ext = ".mp4"
		info, e := media.Probe(ctx, s.probePath(), paths[0])
		if e != nil {
			return "", nil, e
		}
		duration = info.DurationMs()
		voice, e := media.Probe(ctx, s.probePath(), paths[1])
		if e != nil {
			return "", nil, e
		}
		if voice.DurationMs() > duration+50 {
			return "", nil, errors.New("soundtrack exceeds video duration")
		}
		args = []string{"-i", paths[0], "-i", paths[1], "-map", "0:V:0", "-map", "1:a:0", "-c:v", "copy", "-af", "apad", "-t", seconds(duration), "-c:a", "aac"}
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
	if len(spans) == 0 {
		return nil, 0, errors.New("no speech intervals")
	}
	var args []string
	var filters, join strings.Builder
	var duration int64
	var width, height int
	infos := make([]media.Info, len(paths))
	for i, path := range paths {
		info, err := media.Probe(ctx, s.probePath(), path)
		if err != nil {
			return nil, 0, err
		}
		if !info.HasVideo() {
			return nil, 0, fmt.Errorf("input %d has no video", i)
		}
		infos[i] = info
		args = append(args, "-i", path)
		if i == 0 {
			for _, stream := range info.Streams {
				if stream.CodecType == "video" && stream.Disposition.AttachedPic == 0 {
					width, height = stream.Width/2*2, stream.Height/2*2
					break
				}
			}
		}
	}
	for i, r := range spans {
		info := infos[r.Source]
		if r.Start < 0 || r.Start >= r.End || r.End > info.DurationMs() {
			return nil, 0, fmt.Errorf("range %d outside source duration", i+1)
		}
		d := r.End - r.Start
		duration += d
		fmt.Fprintf(&filters, "[%d:V:0]trim=start=%s:end=%s,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p[v%d];\n", r.Source, seconds(r.Start), seconds(r.End), width, height, width, height, i)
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
			fmt.Fprintf(&filters, "[%d:a:0]atrim=start=%s:end=%s,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=stereo,apad,atrim=duration=%s[a%d];\n", r.Source, seconds(r.Start), seconds(r.End), seconds(d), i)
		} else {
			fmt.Fprintf(&filters, "anullsrc=r=48000:cl=stereo:d=%s[a%d];\n", seconds(d), i)
		}
		fmt.Fprintf(&join, "[v%d][a%d]", i, i)
	}
	// Keep long timelines out of the Windows command line.
	if narration != "" {
		args = append(args, "-i", narration)
		fmt.Fprintf(&filters, "%sconcat=n=%d:v=1:a=0[v];[%d:a:0]anull[a]", join.String(), len(spans), len(paths))
	} else {
		fmt.Fprintf(&filters, "%sconcat=n=%d:v=1:a=1[v][a]", join.String(), len(spans))
	}
	graph := filepath.Join(dir, "edit.txt")
	if err := os.WriteFile(graph, []byte(filters.String()), 0600); err != nil {
		return nil, 0, err
	}
	return append(args, "-/filter_complex", graph, "-map", "[v]", "-map", "[a]", "-c:v", "libx264", "-crf", "18", "-c:a", "aac"), duration, nil
}
