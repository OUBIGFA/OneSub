package media

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// SizeExportOptions is an independent export policy, frozen before the job.
// Track removal and resizing require explicit choices; no retry changes them.
type SizeExportOptions struct {
	TargetBytes int64  `json:"targetBytes"`
	Codec       string `json:"codec"`     // h264 or h265
	MaxHeight   int    `json:"maxHeight"` // 0 keeps dimensions; portrait uses the transposed box
	Audio       string `json:"audio"`     // copy, aac (all tracks and channels), none
	Subtitles   string `json:"subtitles"` // copy or none, embedded tracks only
	Quality     string `json:"quality"`   // existing XPSNR thresholds
}

// SizeExportReport records actual bytes and sampled quality, not a whole-film guarantee.
type SizeExportReport struct {
	width, height int // expected visible frame after auto-rotation and optional scaling
	SizeExportOptions
	OutputBytes   int64   `json:"outputBytes"`
	Attempts      int     `json:"attempts"`
	VideoKbps     int     `json:"videoKbps"`
	TargetXPSNR   float64 `json:"targetXpsnr"`
	MeasuredXPSNR float64 `json:"measuredXpsnr"`
	DurationMs    int64   `json:"durationMs"` // retained streams, excluding deliberately removed tails
}

var decimalSize = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)

// ParseSizeLimit uses decimal units and exact arithmetic, never rounding a cap up.
func ParseSizeLimit(value, unit string) (int64, error) {
	value = strings.TrimSpace(value)
	multiplier := map[string]int64{"KB": 1000, "MB": 1000000, "GB": 1000000000}[unit]
	if len(value) > 24 || !decimalSize.MatchString(value) || multiplier == 0 {
		return 0, errors.New(locales.ErrSizeValue())
	}
	n, ok := new(big.Rat).SetString(value)
	if !ok {
		return 0, errors.New(locales.ErrSizeValue())
	}
	n.Mul(n, new(big.Rat).SetInt64(multiplier))
	if !n.IsInt() || !n.Num().IsInt64() || n.Sign() <= 0 || n.Num().Int64() > 1000000000000 {
		return 0, errors.New(locales.ErrSizeValue())
	}
	return n.Num().Int64(), nil
}

func sizeExportInfo(options ComposeOptions, info Info) (Info, error) {
	s := options.Size
	if s == nil || s.TargetBytes <= 0 || s.TargetBytes > 1000000000000 || options.Sample ||
		(s.Codec != "h264" && s.Codec != "h265") ||
		(s.Audio != "copy" && s.Audio != "aac" && s.Audio != "none") ||
		(s.Subtitles != "copy" && s.Subtitles != "none") ||
		!ValidResolutionCap(s.MaxHeight) {
		return Info{}, errors.New(locales.ErrSizeOptions())
	}
	if _, ok := CompressPresetFor(s.Quality); !ok {
		return Info{}, errors.New(locales.ErrComposeQuality())
	}
	kept := info
	kept.Streams = nil
	for _, stream := range info.Streams {
		if stream.CodecType == "audio" && s.Audio == "none" || stream.CodecType == "subtitle" && s.Subtitles == "none" {
			continue
		}
		// The existing ordinary MP4 export converts text subtitles. This mode
		// promises copy, so require MKV instead of silently discarding styling.
		if strings.EqualFold(filepath.Ext(options.Destination), ".mp4") && stream.CodecType == "subtitle" && stream.CodecName != "mov_text" {
			return Info{}, errors.New(locales.ErrSizeMp4Subtitles())
		}
		kept.Streams = append(kept.Streams, stream)
	}
	if _, err := planCompositionStreams(options, kept); err != nil {
		return Info{}, err
	}
	return kept, nil
}

func sizeVideoBitrate(target, durationMs, fixedBytes int64) (int, error) {
	// Reserve both proportional mux overhead and a small absolute header budget.
	available := target - max(target*3/100, 16384) - fixedBytes
	if durationMs <= 0 || available <= 0 {
		return 0, errors.New(locales.ErrSizeBudget())
	}
	kbps := float64(available) * 8 / float64(durationMs)
	if kbps < 40 || kbps > float64(math.MaxInt32) {
		return 0, errors.New(locales.ErrSizeBudget())
	}
	return int(kbps), nil
}

func tighterSizeBitrate(kbps int, actual, target, fixed int64) int {
	if actual <= target {
		return kbps
	}
	if kbps <= 40 || actual <= fixed || target <= fixed {
		return 0
	}
	// Audio/attachments cannot shrink when reducing video bitrate. Correct only
	// the video's share, keeping a 2% margin for the next mux.
	next := int(float64(kbps) * float64(target-fixed) / float64(actual-fixed) * .98)
	return max(40, min(kbps-1, next))
}

func sizeAudioKbps(s Stream) int { return max(64, s.Channels*64) }

// Count packets incrementally rather than trusting often absent stream bitrates.
// This also budgets copied subtitle, cover and attachment data without loading it.
func sizeFixedBytes(ctx context.Context, probe, source string, info Info, options SizeExportOptions) (fixed, durationMs, videoMs int64, err error) {
	streams := map[int]Stream{}
	for _, s := range compositionStreams(info) {
		streams[s.Index] = s
	}
	origin, _ := strconv.ParseFloat(info.Format.StartTime, 64)
	end, videoEnd := math.Inf(-1), math.Inf(-1)
	var parseErr error
	cmd := exec.Command(probe, "-v", "error", "-show_entries", "packet=stream_index,size,pts_time,duration_time", "-of", "compact=p=0:nk=0", "-i", source)
	err = jobs.Run(ctx, cmd, func(line string) {
		index, bytes := -1, int64(-1)
		pts, duration := math.NaN(), float64(0)
		for _, field := range strings.Split(line, "|") {
			key, value, _ := strings.Cut(field, "=")
			switch key {
			case "stream_index":
				index, _ = strconv.Atoi(value)
			case "size":
				bytes, _ = strconv.ParseInt(value, 10, 64)
			case "pts_time":
				if n, e := strconv.ParseFloat(value, 64); e == nil {
					pts = n
				}
			case "duration_time":
				if n, e := strconv.ParseFloat(value, 64); e == nil {
					duration = max(0, n)
				}
			}
		}
		s, retained := streams[index]
		if !retained {
			return
		}
		mainVideo := s.CodecType == "video" && s.Disposition.AttachedPic == 0
		if mainVideo || s.CodecType == "audio" || s.CodecType == "subtitle" {
			if !math.IsNaN(pts) && !math.IsInf(pts, 0) && !math.IsInf(duration, 0) {
				end = max(end, pts+duration)
				if mainVideo {
					videoEnd = max(videoEnd, pts+duration)
				}
			}
		}
		if mainVideo || s.CodecType == "audio" && options.Audio == "aac" {
			return
		}
		if bytes < 0 || bytes > math.MaxInt64-fixed {
			parseErr = errors.New(locales.ErrSizeBudget())
			return
		}
		fixed += bytes
	})
	if err != nil {
		return 0, 0, 0, err
	}
	if parseErr != nil {
		return 0, 0, 0, parseErr
	}
	if !(end > origin) || !(videoEnd > origin) {
		return 0, 0, 0, errors.New(locales.ErrComposeDuration())
	}
	durationMs, videoMs = int64(math.Round((end-origin)*1000)), int64(math.Round((videoEnd-origin)*1000))
	for _, s := range streams {
		if s.CodecType == "video" && s.Disposition.AttachedPic == 0 {
			continue
		}
		fixed += s.ExtraDataSize
		if s.CodecType == "audio" && options.Audio == "aac" {
			fixed += int64(math.Ceil(float64(sizeAudioKbps(s)) * float64(durationMs) / 8))
		}
	}
	return fixed, durationMs, videoMs, nil
}

// Ask the same FFmpeg filter chain for the visible dimensions. Rotation and
// rounding during proportional scaling can both change the coded frame size.
func sizeFrameDimensions(ctx context.Context, ffmpeg, source string, index, maxHeight int) (int, int, error) {
	filter := "crop=trunc(iw/2)*2:trunc(ih/2)*2:0:0"
	if sf := resolutionScaleFilter(maxHeight); sf != "" {
		filter = sf + "," + filter
	}
	out, err := jobs.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-i", source,
		"-map", fmt.Sprintf("0:%d", index), "-vf", filter, "-frames:v", "1",
		"-c:v", "wrapped_avframe", "-f", "framecrc", "-").Output()
	if err != nil {
		return 0, 0, err
	}
	for _, line := range strings.Split(string(out), "\n") {
		var w, h int
		if n, _ := fmt.Sscanf(line, "#dimensions 0: %dx%d", &w, &h); n == 2 && w > 0 && h > 0 {
			return w, h, nil
		}
	}
	return 0, 0, errors.New(locales.ErrSizeDimensions())
}

func sizeEncodeArgs(options ComposeOptions, info Info, output, passlog string, pass, bitrate int, enc VideoEncoder, width, height int) ([]string, error) {
	plan, err := planCompositionStreams(options, info)
	if err != nil {
		return nil, err
	}
	s := options.Size
	twoPass := enc.supportsTwoPass()
	args := []string{"-hide_banner", "-nostdin", "-v", "error", "-i", options.Source}
	if (!twoPass || pass == 2) && options.Mode == "soft" {
		args = append(args, "-i", "render.ass")
	}
	args = append(args, "-map", fmt.Sprintf("0:%d", plan.mainVideo.Index))
	if !twoPass || pass == 2 {
		for _, streams := range [][]Stream{plan.covers, plan.audio} {
			for _, stream := range streams {
				args = append(args, "-map", fmt.Sprintf("0:%d", stream.Index))
			}
		}
		if options.Mode == "soft" {
			args = append(args, "-map", "1:s:0")
		}
		for _, streams := range [][]Stream{plan.subs, plan.attachments} {
			for _, stream := range streams {
				args = append(args, "-map", fmt.Sprintf("0:%d", stream.Index))
			}
		}
		args = append(args, "-map_metadata", "0", "-map_chapters", "0")
	}
	var filters []string
	if sf := resolutionScaleFilter(s.MaxHeight); sf != "" {
		filters = append(filters, sf)
	}
	if options.Mode == "hard" {
		filters = append(filters, "ass=render.ass:fontsdir=fonts")
	}
	filters = append(filters, "crop=trunc(iw/2)*2:trunc(ih/2)*2:0:0")
	if enc.Kind == "kvazaar" && (width%8 != 0 || height%8 != 0) {
		// Kvazaar requires multiples of eight. Hide only the added padding
		// with the HEVC conformance window, preserving every source pixel.
		filters = append(filters, "pad=ceil(iw/8)*8:ceil(ih/8)*8:0:0")
		args = append(args, "-bsf:v:0", fmt.Sprintf("hevc_metadata=crop_right=%d:crop_bottom=%d", (8-width%8)%8, (8-height%8)%8))
	}
	filter := strings.Join(filters, ",")
	args = append(args, "-c", "copy", "-filter:v:0", filter)
	args = append(args, enc.sizeBitrateArgs(bitrate, pass, passlog)...)
	if twoPass && pass == 1 {
		args = append(args, "-an", "-sn", "-dn", "-f", "null")
	} else {
		if s.Audio == "aac" {
			for i, stream := range plan.audio {
				// Match audio export's verified coder: FFmpeg 9.1 twoloop can
				// stall on silence followed by sound, even in a short source.
				args = append(args, fmt.Sprintf("-c:a:%d", i), "aac", fmt.Sprintf("-aac_coder:a:%d", i), "fast", fmt.Sprintf("-b:a:%d", i), strconv.Itoa(sizeAudioKbps(stream))+"k")
			}
		}
		if options.Mode == "soft" {
			if plan.ext == ".mp4" {
				args = append(args, "-c:s:0", "mov_text")
			} else {
				args = append(args, "-c:s:0", "ass")
			}
			args = append(args, "-disposition:s:0", "default", "-metadata:s:s:0", "language="+containerLanguage(options.Language))
			for i, sub := range plan.subs {
				if sub.Disposition.Default != 0 {
					args = append(args, fmt.Sprintf("-disposition:s:%d", i+1), "-default")
				}
			}
		}
		if plan.ext == ".mp4" {
			args = append(args, mp4MuxArgs()...)
		}
	}
	return append(args, "-avoid_negative_ts", "disabled", "-progress", "pipe:1", "-nostats", "-y", output), nil
}

func encodeSizeExport(ctx context.Context, ffmpeg, probe, scratch, partial string, options ComposeOptions, info Info, durationMs, extraFixedBytes int64, progress func(ComposeProgress)) (*SizeExportReport, error) {
	s := *options.Size
	report := &SizeExportReport{SizeExportOptions: s}
	progress(ComposeProgress{Stage: StageAnalyze, Fraction: -1})
	fixed, retainedMs, videoMs, err := sizeFixedBytes(ctx, probe, options.Source, info, s)
	if err != nil {
		return report, err
	}
	if options.Mode == "soft" && extraFixedBytes > 0 {
		fixed += extraFixedBytes + 4096
	}
	report.DurationMs = retainedMs
	bitrate, err := sizeVideoBitrate(s.TargetBytes, videoMs, fixed)
	if err != nil {
		return report, err
	}
	plan, err := planCompositionStreams(options, info)
	if err != nil {
		return report, err
	}
	vw, vh, err := sizeFrameDimensions(ctx, ffmpeg, options.Source, plan.mainVideo.Index, s.MaxHeight)
	if err != nil {
		return report, err
	}
	report.width, report.height = vw, vh
	var enc VideoEncoder
	if s.Codec == "h265" {
		enc = DetectHEVCEncoderForSize(ctx, ffmpeg, vw, vh)
	} else {
		enc = DetectH264EncoderForSize(ctx, ffmpeg, vw, vh)
	}
	passes := 1
	if enc.supportsTwoPass() {
		passes = 2
	}
	for attempt := 1; attempt <= 3; attempt++ {
		report.Attempts, report.VideoKbps = attempt, bitrate
		for pass := 1; pass <= passes; pass++ {
			out := partial
			if passes == 2 && pass == 1 {
				out = os.DevNull
			}
			args, err := sizeEncodeArgs(options, info, out, filepath.Join(scratch, "size-pass"), pass, bitrate, enc, vw, vh)
			if err != nil {
				return report, err
			}
			cmd := exec.Command(ffmpeg, args...)
			cmd.Dir = scratch
			stage := StageSizePass1
			if pass == passes {
				stage = StageSizePass2
			}
			progress(ComposeProgress{Stage: stage, Fraction: 0})
			if err := jobs.Run(ctx, cmd, func(line string) {
				if f, ok := composeFraction(line, durationMs); ok {
					progress(ComposeProgress{Stage: stage, Fraction: f})
				}
			}); err != nil {
				return report, err
			}
		}
		stat, err := os.Stat(partial)
		if err != nil {
			return report, err
		}
		report.OutputBytes = stat.Size()
		if stat.Size() <= s.TargetBytes {
			break
		}
		bitrate = tighterSizeBitrate(bitrate, stat.Size(), s.TargetBytes, fixed)
		if attempt == 3 || bitrate == 0 {
			return report, errors.New(locales.ErrSizeExceeded())
		}
	}
	preset, _ := CompressPresetFor(s.Quality)
	report.TargetXPSNR = preset.TargetXPSNR
	report.MeasuredXPSNR, err = measureSizeQuality(ctx, ffmpeg, scratch, options.Source, partial, options.Mode == "hard", videoMs, progress)
	if err != nil {
		return report, err
	}
	if report.MeasuredXPSNR < report.TargetXPSNR {
		return report, errors.New(locales.ErrSizeQuality())
	}
	return report, nil
}

func measureSizeQuality(ctx context.Context, ffmpeg, scratch, source, output string, burnASS bool, durationMs int64, progress func(ComposeProgress)) (float64, error) {
	windows := sampleWindows(durationMs, false)
	var sum float64
	refPrefix := ""
	if burnASS {
		refPrefix = "ass=render.ass:fontsdir=fonts,"
	}
	for i, w := range windows {
		progress(ComposeProgress{Stage: StageSizeQuality, Fraction: float64(i) / float64(len(windows))})
		at, length := strconv.FormatFloat(w.StartSec, 'f', 3, 64), strconv.FormatFloat(w.DurationSec, 'f', 3, 64)
		// Compare at source dimensions so downscaling cannot earn a free score.
		// Normalize only measurement to 8-bit to match the existing XPSNR path.
		graph := fmt.Sprintf("[0:V:0]setpts=PTS-STARTPTS,format=yuv420p[d];[1:V:0]%scrop=trunc(iw/2)*2:trunc(ih/2)*2:0:0,setpts=PTS-STARTPTS,format=yuv420p[r];[d][r]scale2ref=flags=bicubic[a][b];[b][a]xpsnr=ts_sync_mode=nearest", refPrefix)
		cmd := exec.Command(ffmpeg, "-hide_banner", "-nostdin", "-v", "info", "-ss", at, "-t", length, "-i", output, "-ss", at, "-t", length, "-i", source, "-filter_complex", graph, "-an", "-sn", "-dn", "-f", "null", "-")
		if scratch != "" {
			cmd.Dir = scratch
		}
		score, found := 0.0, false
		err := jobs.RunLines(ctx, cmd, nil, func(line string) {
			if n, ok := parseXPSNR(line); ok {
				score, found = n, true
			}
		})
		if err != nil {
			return 0, err
		}
		if !found {
			return 0, errors.New(locales.ErrSizeQualityMeasure())
		}
		sum += score
	}
	return sum / float64(len(windows)), nil
}
