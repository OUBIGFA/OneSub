// Package media probes real streams instead of trusting file extensions.
package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

type Stream struct {
	Index         int               `json:"index"`
	CodecType     string            `json:"codec_type"`
	CodecName     string            `json:"codec_name"`
	CodecTag      string            `json:"codec_tag_string"`
	Width         int               `json:"width"`
	Height        int               `json:"height"`
	Channels      int               `json:"channels"`
	ExtraDataSize int64             `json:"extradata_size"`
	TimeBase      string            `json:"time_base"`
	RFrameRate    string            `json:"r_frame_rate"`
	StartTime     string            `json:"start_time"`
	Tags          map[string]string `json:"tags"`
	ColorSpace    string            `json:"color_space"`
	ColorTransfer string            `json:"color_transfer"`
	PixFmt        string            `json:"pix_fmt"`
	SampleAspect  string            `json:"sample_aspect_ratio"`
	Disposition   struct {
		Default     int `json:"default"`
		Forced      int `json:"forced"`
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
}

// Chapter times are ffprobe's seconds, independent of a container's time base.
// IDs may be renumbered on remux, so preservation compares titles and times.
type Chapter struct {
	ID        int               `json:"id"`
	StartTime string            `json:"start_time"`
	EndTime   string            `json:"end_time"`
	Tags      map[string]string `json:"tags"`
}

type Info struct {
	Streams  []Stream  `json:"streams"`
	Chapters []Chapter `json:"chapters"`
	Format   struct {
		Duration   string `json:"duration"`
		StartTime  string `json:"start_time"`
		FormatName string `json:"format_name"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
}

// HasVideo excludes cover art, which ffprobe also reports as a video stream.
// A cover must not enable video composition or automatic video association.
func (i Info) HasVideo() bool {
	for _, stream := range i.Streams {
		if stream.CodecType == "video" && stream.Disposition.AttachedPic == 0 {
			return true
		}
	}
	return false
}

// FrameAspect is the main video's display width / height, with its sample
// aspect ratio; 0 without a video stream.
func (i Info) FrameAspect() float64 {
	for _, s := range i.Streams {
		if s.CodecType != "video" || s.Disposition.AttachedPic != 0 || s.Width <= 0 || s.Height <= 0 {
			continue
		}
		aspect := float64(s.Width) / float64(s.Height)
		var n, d float64
		if _, err := fmt.Sscanf(s.SampleAspect, "%g:%g", &n, &d); err == nil && n > 0 && d > 0 {
			aspect *= n / d
		}
		return aspect
	}
	return 0
}
func (i Info) DurationMs() int64 {
	seconds, _ := strconv.ParseFloat(i.Format.Duration, 64)
	return int64(seconds * 1000)
}

// Probe bounds both runtime and output; stderr is not surfaced with local paths.
func Probe(ctx context.Context, executable, path string) (Info, error) {
	var info Info
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := jobs.CommandContext(ctx, executable, "-v", "error", "-show_streams", "-show_format", "-show_chapters", "-of", "json", "-i", path)
	stdout := &jobs.BoundedBuffer{Limit: 1024 * 1024, Overflow: errors.New(locales.ErrProbeTooLarge())}
	stderr := &jobs.BoundedBuffer{Limit: 1024 * 1024, Overflow: errors.New(locales.ErrProbeTooLarge())}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return info, apperr.Wrap(locales.ErrProbe(err.Error()), err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &info); err != nil {
		return info, apperr.Wrap(locales.ErrProbeInvalid(err.Error()), err)
	}
	for _, stream := range info.Streams {
		if stream.CodecType == "audio" || stream.CodecType == "video" {
			return info, nil
		}
	}
	return info, errors.New(locales.ErrProbeNoStreams())
}
