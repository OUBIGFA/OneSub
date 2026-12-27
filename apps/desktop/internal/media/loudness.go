package media

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
)

const (
	LoudnessPresetStreaming     = "streaming"
	LoudnessPresetPodcast       = "podcast"
	LoudnessPresetBroadcastEBU  = "broadcast_ebu"
	LoudnessPresetBroadcastATSC = "broadcast_atsc"
	LoudnessPresetCustom        = "custom"

	MinTargetLUFS    = -36.0
	MaxTargetLUFS    = -6.0
	MinTruePeakDBTP  = -6.0
	MaxTruePeakDBTP  = 0.0
	DefaultLoudLRA   = 11.0
	DefaultDuckLevel = 0.30
)

// LoudnessOptions configures target loudness normalization for export or clip
// auto-balancing. Zero value is disabled.
type LoudnessOptions struct {
	Enabled         bool    `json:"enabled,omitempty"`
	Preset          string  `json:"preset,omitempty"`
	TargetLUFS      float64 `json:"targetLufs,omitempty"`
	TruePeakEnabled bool    `json:"truePeakEnabled,omitempty"`
	MaxTruePeakDBTP float64 `json:"maxTruePeakDbtp,omitempty"`
}

// LoudnessMeasurement holds EBU R128 loudness and peak metrics for an audio
// stream or time range.
type LoudnessMeasurement struct {
	IntegratedLUFS  float64 `json:"integratedLufs"`
	LoudnessRangeLU float64 `json:"loudnessRangeLu"`
	TruePeakDBTP    float64 `json:"truePeakDbtp"`
	SamplePeakDBFS  float64 `json:"samplePeakDbfs,omitempty"`
}

// IsFinite reports whether measured loudness and true peak are usable finite
// numbers (silence produces -inf LUFS).
func (m LoudnessMeasurement) IsFinite() bool {
	return !math.IsNaN(m.IntegratedLUFS) && !math.IsInf(m.IntegratedLUFS, 0) &&
		!math.IsNaN(m.TruePeakDBTP) && !math.IsInf(m.TruePeakDBTP, 0) &&
		m.IntegratedLUFS > -70.0
}

// LoudnessNormalization is the computed linear/dB gain adjustment required to
// reach TargetLUFS while optionally respecting a true-peak ceiling.
type LoudnessNormalization struct {
	MeasuredLUFS     float64 `json:"measuredLufs"`
	MeasuredPeakDBTP float64 `json:"measuredPeakDbtp"`
	GainDB           float64 `json:"gainDb"`
	LinearGain       float64 `json:"linearGain"`
	PeakClamped      bool    `json:"peakClamped"`
	Applied          bool    `json:"applied"`
}

// LoudnessPresetSpec returns the standard target LUFS and true-peak ceiling for
// a named preset. Unknown presets default to streaming (-14 LUFS / -1 dBTP).
func LoudnessPresetSpec(preset string) (targetLUFS, maxTruePeakDBTP float64) {
	switch preset {
	case LoudnessPresetPodcast:
		return -16.0, -1.0
	case LoudnessPresetBroadcastEBU:
		return -23.0, -1.0
	case LoudnessPresetBroadcastATSC:
		return -24.0, -2.0
	default:
		return -14.0, -1.0
	}
}

// Normalized clamps and fills defaults for LoudnessOptions.
func (o LoudnessOptions) Normalized() LoudnessOptions {
	out := o
	if out.Preset == "" {
		if out.TargetLUFS == 0 {
			out.Preset = LoudnessPresetStreaming
		} else {
			out.Preset = LoudnessPresetCustom
		}
	}
	if out.Preset != LoudnessPresetCustom {
		out.TargetLUFS, out.MaxTruePeakDBTP = LoudnessPresetSpec(out.Preset)
		out.TruePeakEnabled = true
	} else {
		if out.TargetLUFS == 0 {
			out.TargetLUFS = -14.0
		}
		if out.TargetLUFS < MinTargetLUFS {
			out.TargetLUFS = MinTargetLUFS
		}
		if out.TargetLUFS > MaxTargetLUFS {
			out.TargetLUFS = MaxTargetLUFS
		}
		if out.MaxTruePeakDBTP < MinTruePeakDBTP {
			out.MaxTruePeakDBTP = MinTruePeakDBTP
		}
		if out.MaxTruePeakDBTP > MaxTruePeakDBTP {
			out.MaxTruePeakDBTP = MaxTruePeakDBTP
		}
	}
	return out
}

// ComputeNormalizationGain calculates the gain change to align measured audio
// to opts. When TruePeakEnabled is set, positive gain is clamped so the peak
// does not exceed MaxTruePeakDBTP.
func ComputeNormalizationGain(m LoudnessMeasurement, opts LoudnessOptions) LoudnessNormalization {
	n := opts.Normalized()
	res := LoudnessNormalization{
		MeasuredLUFS:     m.IntegratedLUFS,
		MeasuredPeakDBTP: m.TruePeakDBTP,
		LinearGain:       1.0,
	}
	if !m.IsFinite() {
		return res
	}
	gainDB := n.TargetLUFS - m.IntegratedLUFS
	if n.TruePeakEnabled {
		maxGain := n.MaxTruePeakDBTP - m.TruePeakDBTP
		if gainDB > maxGain {
			gainDB = maxGain
			res.PeakClamped = true
		}
	}
	if gainDB < -36.0 {
		gainDB = -36.0
	}
	if gainDB > 24.0 {
		gainDB = 24.0
	}
	res.GainDB = math.Round(gainDB*100) / 100
	res.LinearGain = math.Pow(10.0, res.GainDB/20.0)
	res.Applied = math.Abs(res.GainDB) >= 0.05
	return res
}

// LoudnormFilter returns an FFmpeg EBU R128 loudnorm audio filter expression.
// When measured is valid, two-pass linear parameters are emitted so dynamics
// are preserved cleanly; otherwise single-pass loudnorm is used.
func LoudnormFilter(opts LoudnessOptions, measured *LoudnessMeasurement) string {
	n := opts.Normalized()
	tp := n.MaxTruePeakDBTP
	if !n.TruePeakEnabled {
		tp = 0.0
	}
	if measured != nil && measured.IsFinite() {
		lra := measured.LoudnessRangeLU
		if lra < 1.0 || math.IsNaN(lra) || math.IsInf(lra, 0) {
			lra = DefaultLoudLRA
		}
		return fmt.Sprintf(
			"loudnorm=I=%.2f:TP=%.2f:LRA=%.2f:measured_I=%.2f:measured_TP=%.2f:measured_LRA=%.2f:linear=true:print_format=none",
			n.TargetLUFS, tp, DefaultLoudLRA, measured.IntegratedLUFS, measured.TruePeakDBTP, lra,
		)
	}
	return fmt.Sprintf("loudnorm=I=%.2f:TP=%.2f:LRA=%.2f:print_format=none", n.TargetLUFS, tp, DefaultLoudLRA)
}

var (
	reEbuIntegrated = regexp.MustCompile(`^[ \t]*I:[ \t]*(-?[0-9]+(?:\.[0-9]+)?|-inf)[ \t]+LUFS`)
	reEbuLRA        = regexp.MustCompile(`^[ \t]*LRA:[ \t]*(-?[0-9]+(?:\.[0-9]+)?|-inf)[ \t]+LU`)
	reEbuTruePeak   = regexp.MustCompile(`^[ \t]*Peak:[ \t]*(-?[0-9]+(?:\.[0-9]+)?|-inf)[ \t]+dBFS`)
)

// ParseEBU128Summary parses the Summary section printed by FFmpeg's
// ebur128=peak=true filter.
func ParseEBU128Summary(output string) (LoudnessMeasurement, error) {
	m := LoudnessMeasurement{
		IntegratedLUFS: math.Inf(-1),
		TruePeakDBTP:   math.Inf(-1),
	}
	inSummary := false
	inTruePeak := false
	found := false
	scan := bufio.NewScanner(strings.NewReader(output))
	for scan.Scan() {
		line := scan.Text()
		if strings.Contains(line, "Summary:") {
			inSummary = true
			inTruePeak = false
			continue
		}
		if !inSummary {
			continue
		}
		if strings.Contains(line, "True peak:") {
			inTruePeak = true
			continue
		}
		if strings.Contains(line, "Sample peak:") {
			inTruePeak = false
			continue
		}
		if sub := reEbuIntegrated.FindStringSubmatch(line); sub != nil {
			if v, err := parseEbuFloat(sub[1]); err == nil {
				m.IntegratedLUFS = v
				found = true
			}
		}
		if sub := reEbuLRA.FindStringSubmatch(line); sub != nil {
			if v, err := parseEbuFloat(sub[1]); err == nil {
				m.LoudnessRangeLU = v
			}
		}
		if sub := reEbuTruePeak.FindStringSubmatch(line); sub != nil {
			if v, err := parseEbuFloat(sub[1]); err == nil {
				if inTruePeak {
					m.TruePeakDBTP = v
					found = true
				} else {
					m.SamplePeakDBFS = v
				}
			}
		}
	}
	if !found {
		return m, errors.New("no EBU R128 loudness summary found")
	}
	return m, nil
}

func parseEbuFloat(raw string) (float64, error) {
	if strings.EqualFold(strings.TrimSpace(raw), "-inf") {
		return math.Inf(-1), nil
	}
	return strconv.ParseFloat(strings.TrimSpace(raw), 64)
}

// MeasureLoudness measures EBU R128 integrated loudness, loudness range and
// true peak for a media file (optionally trimmed to [inMs, inMs+durMs]).
func MeasureLoudness(ctx context.Context, ffmpeg, path string, inMs, durMs int64) (LoudnessMeasurement, error) {
	if strings.TrimSpace(ffmpeg) == "" {
		return LoudnessMeasurement{}, errors.New("ffmpeg path is required")
	}
	args := []string{"-nostdin", "-hide_banner", "-v", "info"}
	if inMs > 0 {
		args = append(args, "-ss", mediaTimestamp(float64(inMs)/1000.0))
	}
	if durMs > 0 {
		args = append(args, "-t", mediaTimestamp(float64(durMs)/1000.0))
	}
	args = append(args, "-i", path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-af", "ebur128=peak=true:framelog=quiet", "-f", "null", "-")
	cmd := jobs.CommandContext(ctx, ffmpeg, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return LoudnessMeasurement{}, fmt.Errorf("measure loudness: %w", err)
	}
	return ParseEBU128Summary(string(out))
}

// populateComposeReceipt fills verified output metrics (byte size, video
// dimensions, integrated loudness and true peak) into report.
func populateComposeReceipt(ctx context.Context, ffmpeg, partial string, output Info, report *ComposeReport) {
	if st, err := os.Stat(partial); err == nil {
		report.SizeBytes = st.Size()
	}
	for _, s := range output.Streams {
		if s.CodecType == "video" && s.Disposition.AttachedPic == 0 && s.Width > 0 && s.Height > 0 {
			report.Width = s.Width
			report.Height = s.Height
			break
		}
	}
	if report.Streams["audio"] > 0 && strings.TrimSpace(ffmpeg) != "" {
		if m, err := MeasureLoudness(ctx, ffmpeg, partial, 0, 0); err == nil && m.IsFinite() {
			lufs := math.Round(m.IntegratedLUFS*10) / 10
			tp := math.Round(m.TruePeakDBTP*10) / 10
			report.IntegratedLUFS = &lufs
			report.TruePeakDBTP = &tp
		}
	}
}
