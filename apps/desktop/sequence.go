package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
)

type canvasPoint struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

type sequenceClip struct {
	Source int      `json:"source" jsonschema:"zero-based input index"`
	Track  int      `json:"track" jsonschema:"0 V2 foreground, 1 V1 background, 2 A1, 3 A2"`
	Start  int64    `json:"start_ms"`
	Length int64    `json:"length_ms"`
	In     int64    `json:"in_ms,omitempty"`
	Gain   *float64 `json:"gain,omitempty" jsonschema:"audio only, linear gain 0..16"`
}

func validateSequence(clips []sequenceClip, ports string) error {
	if len(clips) == 0 || len(clips) > 4096 {
		return errors.New("sequence needs 1..4096 clips")
	}
	var ends [4]int64
	sorted := slices.Clone(clips)
	const maxMS = 1 << 40
	for i, c := range clips {
		if c.Source < 0 || c.Source >= len(ports) || c.Track < 0 || c.Track >= len(ends) || c.Track < 2 && ports[c.Source] == 'A' ||
			c.Start < 0 || c.In < 0 || c.Length <= 0 || max(c.Start, c.In, c.Length) > maxMS ||
			c.Gain != nil && (c.Track < 2 || *c.Gain < 0 || *c.Gain > 16) {
			return fmt.Errorf("invalid sequence clip %d", i+1)
		}
	}
	slices.SortFunc(sorted, func(a, b sequenceClip) int { return int(a.Start - b.Start) })
	for _, c := range sorted {
		if ends[c.Track] > c.Start {
			return fmt.Errorf("overlap on track %d", c.Track)
		}
		ends[c.Track] = c.Start + c.Length
	}
	if ends[0]+ends[1] == 0 {
		return errors.New("sequence requires a video clip")
	}
	return nil
}

// V1 carries the dialogue clock. An overlay must not duplicate a line.
// Adjacent halves of a split with continuous source time are one utterance.
func sequenceSpans(clips []sequenceClip) []flowSpan {
	sorted := slices.Clone(clips)
	slices.SortFunc(sorted, func(a, b sequenceClip) int { return int(a.Start - b.Start) })
	var spans []flowSpan
	var cursor int64
	for _, c := range sorted {
		if c.Track != 1 {
			continue
		}
		if c.Start > cursor {
			spans = append(spans, flowSpan{Source: -1, End: c.Start - cursor})
		}
		if i := len(spans) - 1; i >= 0 && spans[i].Source == c.Source && spans[i].End == c.In {
			spans[i].End += c.Length
		} else {
			spans = append(spans, flowSpan{Source: c.Source, Start: c.In, End: c.In + c.Length})
		}
		cursor = c.Start + c.Length
	}
	return spans
}

// Video and sound are independent tracks. Gaps are black or silent, never
// filled by extending the preceding clip or reviving the source soundtrack.
func (s mcpServer) sequenceArgs(ctx context.Context, dir string, paths []string, clips []sequenceClip) ([]string, int64, error) {
	return s.sequenceOutput(ctx, dir, paths, clips, false)
}

func (s mcpServer) sequenceOutput(ctx context.Context, dir string, paths []string, clips []sequenceClip, preview bool) ([]string, int64, error) {
	var args []string
	var width, height int
	var duration int64
	infos := make([]media.Info, len(paths))
	for i, path := range paths {
		info, err := media.Probe(ctx, s.probePath(), path)
		if err != nil {
			return nil, 0, err
		}
		infos[i] = info
		args = append(args, "-i", path)
	}
	for i, c := range clips {
		info := infos[c.Source]
		if c.In+c.Length > info.DurationMs() {
			return nil, 0, fmt.Errorf("clip %d exceeds source duration", i+1)
		}
		duration = max(duration, c.Start+c.Length)
		if c.Track < 2 {
			if !info.HasVideo() {
				return nil, 0, fmt.Errorf("clip %d has no video", i+1)
			}
			if width == 0 || c.Track == 1 {
				for _, v := range info.Streams {
					if v.CodecType == "video" && v.Disposition.AttachedPic == 0 {
						width, height = v.Width/2*2, v.Height/2*2
						break
					}
				}
			}
		} else if !slices.ContainsFunc(info.Streams, func(st media.Stream) bool { return st.CodecType == "audio" }) {
			return nil, 0, fmt.Errorf("clip %d has no audio", i+1)
		}
	}
	if preview && max(width, height) > 960 {
		long := max(width, height)
		width, height = max(2, width*480/long*2), max(2, height*480/long*2)
	}
	var f, mix strings.Builder
	fmt.Fprintf(&f, "color=black:s=%dx%d:r=30:d=%s[base];\n", width, height, seconds(duration))
	video := "base"
	for _, track := range []int{1, 0} {
		for i, c := range clips {
			if c.Track != track {
				continue
			}
			fmt.Fprintf(&f, "[%d:V:0]trim=start=%s:duration=%s,setpts=PTS-STARTPTS+%s/TB,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1[shot%d];\n", c.Source, seconds(c.In), seconds(c.Length), seconds(c.Start), width, height, width, height, i)
			fmt.Fprintf(&f, "[%s][shot%d]overlay=eof_action=pass:repeatlast=0:enable='gte(t,%s)*lt(t,%s)'[v%d];\n", video, i, seconds(c.Start), seconds(c.Start+c.Length), i)
			video = fmt.Sprintf("v%d", i)
		}
	}
	fmt.Fprintf(&f, "anullsrc=r=48000:cl=stereo:d=%s[bed];\n", seconds(duration))
	count := 1
	for i, c := range clips {
		if c.Track < 2 {
			continue
		}
		gain := 1.0
		if c.Gain != nil {
			gain = *c.Gain
		}
		fmt.Fprintf(&f, "[%d:a:0]atrim=start=%s:duration=%s,asetpts=PTS-STARTPTS,aresample=48000,volume=%f,adelay=%d:all=1[a%d];\n", c.Source, seconds(c.In), seconds(c.Length), gain, c.Start, i)
		fmt.Fprintf(&mix, "[a%d]", i)
		count++
	}
	fmt.Fprintf(&f, "[bed]%samix=inputs=%d:duration=first:normalize=0,alimiter=level=false:latency=true[sound]", mix.String(), count)
	path := filepath.Join(dir, "sequence.txt")
	if err := os.WriteFile(path, []byte(f.String()), 0600); err != nil {
		return nil, 0, err
	}
	return append(args, "-/filter_complex", path, "-map", "["+video+"]", "-map", "[sound]", "-c:v", "libx264", "-crf", "18", "-pix_fmt", "yuv420p", "-c:a", "aac"), duration, nil
}
