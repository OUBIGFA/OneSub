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
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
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
func (s mcpServer) sequenceArgs(ctx context.Context, dir string, paths []string, n flowNode) ([]string, int64, error) {
	return s.sequenceOutput(ctx, dir, paths, n, false)
}

func (s mcpServer) sequenceOutput(ctx context.Context, dir string, paths []string, n flowNode, preview bool) ([]string, int64, error) {
	clips := n.Clips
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
	width, height = sequenceFrame(n.Aspect, width, height)
	if preview && max(width, height) > 960 {
		long := max(width, height)
		width, height = max(2, width*480/long*2), max(2, height*480/long*2)
	}
	fps := sequenceFPS(n.FPS)
	var f, mix strings.Builder
	fmt.Fprintf(&f, "color=black:s=%dx%d:r=%d:d=%s[base];\n", width, height, fps, seconds(duration))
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
	// The look, then the titles and captions, finish the picture in the
	// same order as the monitor draws them.
	if filter := lookFilter(n.Look); filter != "" {
		fmt.Fprintf(&f, "[%s]%s[look];\n", video, filter)
		video = "look"
	}
	captions, err := s.sequenceCaptionCues(ctx, n)
	if err != nil {
		return nil, 0, err
	}
	if len(n.Titles) > 0 || len(captions) > 0 {
		style := defaultCaptionStyle()
		if n.Captions != nil && n.Captions.Style != nil {
			style = *n.Captions.Style
		}
		ass := filepath.Join(dir, "overlay.ass")
		if err := os.WriteFile(ass, []byte(timelineASS(n.Titles, captions, style, width, height)), 0600); err != nil {
			return nil, 0, err
		}
		fmt.Fprintf(&f, "[%s]ass=filename=%s[text];\n", video, filterPath(ass))
		video = "text"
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
	return append(args, "-/filter_complex", path, "-map", "["+video+"]", "-map", "[sound]", "-r", fmt.Sprint(fps), "-c:v", "libx264", "-crf", "18", "-pix_fmt", "yuv420p", "-c:a", "aac"), duration, nil
}

// sequenceTitle is a text title on the title track, drawn over the picture
// with one of the title presets.
type sequenceTitle struct {
	Text   string `json:"text"`
	Preset string `json:"preset,omitempty" jsonschema:"title preset: standard, headline, lower or accent"`
	Start  int64  `json:"start_ms"`
	Length int64  `json:"length_ms"`
}

// sequenceCaptions are subtitles on the source clock of one input, moved
// with that input's V1 clips, so a cut keeps every line on its words.
type sequenceCaptions struct {
	Path   string        `json:"path,omitempty" jsonschema:"absolute subtitle file; the desktop fills it from the workbench when generating"`
	Source int           `json:"source" jsonschema:"zero-based input index whose clock the subtitles follow"`
	Style  *styles.Style `json:"style,omitempty"`
}

var sequenceAspects = []string{"16:9", "9:16", "1:1", "4:3"}
var sequenceRates = []int{24, 25, 30, 60}

func (n flowNode) validateSequenceSettings() error {
	if n.Aspect != "" && !slices.Contains(sequenceAspects, n.Aspect) {
		return errors.New("invalid sequence aspect")
	}
	if n.FPS != 0 && !slices.Contains(sequenceRates, n.FPS) {
		return errors.New("invalid sequence frame rate")
	}
	if n.Look != "" && lookFilter(n.Look) == "" {
		return errors.New("invalid sequence look")
	}
	if len(n.Titles) > 512 {
		return errors.New("too many titles")
	}
	for i, t := range n.Titles {
		if strings.TrimSpace(t.Text) == "" || len(t.Text) > 2000 || t.Start < 0 || t.Length <= 0 || max(t.Start, t.Length) > 1<<40 || t.Preset != "" && titlePresetIndex(t.Preset) < 0 {
			return fmt.Errorf("invalid title %d", i+1)
		}
	}
	if c := n.Captions; c != nil && (c.Source < 0 || c.Source >= max(1, len(n.Inputs)) || c.Path != "" && !filepath.IsAbs(c.Path)) {
		return errors.New("invalid sequence captions")
	}
	return nil
}

// sequenceFrame is the output frame of an aspect: the standard HD frame of
// that shape, or the V1 source's own size when the aspect follows it.
func sequenceFrame(aspect string, w, h int) (int, int) {
	switch aspect {
	case "16:9":
		return 1920, 1080
	case "9:16":
		return 1080, 1920
	case "1:1":
		return 1080, 1080
	case "4:3":
		return 1440, 1080
	}
	return w, h
}

func sequenceFPS(fps int) int {
	if fps == 0 {
		return 30
	}
	return fps
}

// sequenceCaptionCues reads the captions and moves them with the V1 clips
// of their input: lines under removed footage go, the rest shift with it.
func (s mcpServer) sequenceCaptionCues(ctx context.Context, n flowNode) ([]subtitle.Cue, error) {
	c := n.Captions
	if c == nil || c.Path == "" {
		return nil, nil
	}
	doc, _, err := s.readDocument(ctx, c.Path)
	if err != nil {
		return nil, err
	}
	return captionCues(doc.Cues, n.Clips, c.Source), nil
}

// captionCues projects cues on input source's clock through the V1 cut.
func captionCues(cues []subtitle.Cue, clips []sequenceClip, source int) []subtitle.Cue {
	spans := sequenceSpans(clips)
	for i := range spans {
		switch spans[i].Source {
		case source:
			spans[i].Source = 0
		case -1:
		default:
			// Footage of another input keeps its room on the clock without
			// borrowing this input's lines.
			spans[i] = flowSpan{Source: -1, End: spans[i].End - spans[i].Start}
		}
	}
	return projectedLines(cues, spans)
}

// filterPath quotes a file for an FFmpeg filter option, whose colons and
// backslashes are separators.
func filterPath(path string) string {
	p := strings.NewReplacer(`\`, "/", ":", `\:`, "'", `\'`).Replace(path)
	return "'" + p + "'"
}
