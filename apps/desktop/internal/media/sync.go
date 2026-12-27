package media

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

const (
	SyncMethodWaveform = "waveform"
	SyncMethodTimecode = "timecode"
)

// SyncResult is the verified offset to shift target relative to reference.
// Positive OffsetMs means target starts later than reference (target.Start =
// ref.Start + OffsetMs).
type SyncResult struct {
	Method     string  `json:"method"`
	OffsetMs   int64   `json:"offsetMs"`
	Confidence float64 `json:"confidence"`
	RefTC      string  `json:"refTimecode,omitempty"`
	TargetTC   string  `json:"targetTimecode,omitempty"`
}

// WaveformSyncOptions bounds the search window and minimum confidence required
// to accept a waveform alignment.
type WaveformSyncOptions struct {
	MaxOffsetSec  float64
	MinConfidence float64
}

// SyncByWaveform aligns targetPath against refPath using normalized envelope
// cross-correlation followed by fine PCM refinement. Low-confidence matches
// return an error instead of creating a false alignment.
func SyncByWaveform(ctx context.Context, ffmpeg, refPath, targetPath string, opts WaveformSyncOptions) (SyncResult, error) {
	if opts.MaxOffsetSec <= 0 {
		opts.MaxOffsetSec = 30.0
	}
	if opts.MinConfidence <= 0 {
		opts.MinConfidence = 0.35
	}
	const sr = 8000
	refPCM, err := decodeMonoFloatPCM(ctx, ffmpeg, refPath, sr, 0, 0)
	if err != nil {
		return SyncResult{}, fmt.Errorf("decode reference audio: %w", err)
	}
	tgtPCM, err := decodeMonoFloatPCM(ctx, ffmpeg, targetPath, sr, 0, 0)
	if err != nil {
		return SyncResult{}, fmt.Errorf("decode target audio: %w", err)
	}
	return AlignPCM(refPCM, tgtPCM, sr, opts)
}

// AlignPCM computes the sub-frame offset between two mono PCM signals using
// coarse 10ms RMS-envelope cross-correlation and fine sample correlation.
func AlignPCM(ref, target []float32, sampleRate int, opts WaveformSyncOptions) (SyncResult, error) {
	if sampleRate <= 0 || len(ref) < sampleRate/10 || len(target) < sampleRate/10 {
		return SyncResult{}, errors.New("audio clips are too short for waveform sync")
	}
	if opts.MaxOffsetSec <= 0 {
		opts.MaxOffsetSec = 30.0
	}
	if opts.MinConfidence <= 0 {
		opts.MinConfidence = 0.35
	}

	hop := max(1, sampleRate/100) // 10ms envelope step (100 Hz)
	refEnv := rmsEnvelope(ref, hop)
	tgtEnv := rmsEnvelope(target, hop)
	if !hasSignalVariance(refEnv) || !hasSignalVariance(tgtEnv) {
		return SyncResult{}, errors.New("audio track is too quiet or uniform for reliable waveform sync")
	}

	maxLag := min(int(math.Round(opts.MaxOffsetSec*float64(sampleRate)/float64(hop))), max(len(refEnv), len(tgtEnv))-5)
	minOverlap := max(10, min(len(refEnv), len(tgtEnv))/4)
	bestLag := 0
	bestCorr := -1.0
	secondCorr := -1.0
	for lag := -maxLag; lag <= maxLag; lag++ {
		c := normalizedCorrelation(refEnv, tgtEnv, lag, minOverlap)
		if c > bestCorr {
			if absInt(lag-bestLag) > 3 {
				secondCorr = bestCorr
			}
			bestCorr = c
			bestLag = lag
		} else if absInt(lag-bestLag) > 3 && c > secondCorr {
			secondCorr = c
		}
	}

	margin := math.Max(0, bestCorr-math.Max(0, secondCorr))
	confidence := bestCorr*0.75 + math.Min(1.0, margin*3.0)*0.25
	if bestCorr < 0.35 || confidence < opts.MinConfidence {
		return SyncResult{Method: SyncMethodWaveform, Confidence: math.Round(confidence*1000) / 1000},
			fmt.Errorf("waveform sync confidence too low (corr=%.2f, confidence=%.2f); clips left unchanged", bestCorr, confidence)
	}

	centerSample := bestLag * hop
	fineRadius := max(hop, sampleRate*15/1000)
	fineLag := centerSample
	fineBest := -2.0
	refF := float32SliceTo64(ref)
	tgtF := float32SliceTo64(target)
	minSampleOverlap := max(sampleRate/10, min(len(ref), len(target))/4)
	step := max(1, sampleRate/2000)
	for lag := centerSample - fineRadius; lag <= centerSample+fineRadius; lag += step {
		c := normalizedCorrelation(refF, tgtF, lag, minSampleOverlap)
		if c > fineBest {
			fineBest = c
			fineLag = lag
		}
	}
	offsetMs := int64(math.Round(float64(fineLag) * 1000.0 / float64(sampleRate)))
	return SyncResult{
		Method:     SyncMethodWaveform,
		OffsetMs:   offsetMs,
		Confidence: math.Round(confidence*1000) / 1000,
	}, nil
}

func rmsEnvelope(samples []float32, hop int) []float64 {
	n := len(samples) / hop
	env := make([]float64, n)
	for i := 0; i < n; i++ {
		var s float64
		base := i * hop
		for j := 0; j < hop; j++ {
			v := float64(samples[base+j])
			s += v * v
		}
		env[i] = math.Sqrt(s / float64(hop))
	}
	return env
}

func float32SliceTo64(in []float32) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		out[i] = float64(v)
	}
	return out
}

func hasSignalVariance(xs []float64) bool {
	if len(xs) < 4 {
		return false
	}
	var sum, sumSq float64
	for _, x := range xs {
		sum += x
		sumSq += x * x
	}
	n := float64(len(xs))
	mean := sum / n
	variance := sumSq/n - mean*mean
	return variance > 1e-8
}

func normalizedCorrelation(ref, target []float64, lag, minOverlap int) float64 {
	rStart := max(0, lag)
	tStart := max(0, -lag)
	overlap := min(len(ref)-rStart, len(target)-tStart)
	if overlap < minOverlap {
		return -1.0
	}
	var sumR, sumT float64
	for i := 0; i < overlap; i++ {
		sumR += ref[rStart+i]
		sumT += target[tStart+i]
	}
	meanR := sumR / float64(overlap)
	meanT := sumT / float64(overlap)
	var num, denR, denT float64
	for i := 0; i < overlap; i++ {
		dr := ref[rStart+i] - meanR
		dt := target[tStart+i] - meanT
		num += dr * dt
		denR += dr * dr
		denT += dt * dt
	}
	den := math.Sqrt(denR * denT)
	if den <= 1e-12 {
		return -1.0
	}
	return num / den
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// BWFTimecode holds parsed Broadcast Wave Format (RIFF bext) start timecode.
type BWFTimecode struct {
	SampleOffset uint64 `json:"sampleOffset"`
	SampleRate   uint32 `json:"sampleRate"`
	StartMs      int64  `json:"startMs"`
	Formatted    string `json:"formatted"`
}

// ReadBWFTimecode parses the RIFF WAV "bext" chunk TimeReference and "fmt "
// sample rate directly without invoking external processes.
func ReadBWFTimecode(path string) (BWFTimecode, error) {
	f, err := os.Open(path)
	if err != nil {
		return BWFTimecode{}, err
	}
	defer f.Close()

	var hdr [12]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return BWFTimecode{}, errors.New("not a RIFF WAVE file")
	}
	if string(hdr[0:4]) != "RIFF" && string(hdr[0:4]) != "RF64" {
		return BWFTimecode{}, errors.New("not a RIFF/RF64 WAVE file")
	}
	if string(hdr[8:12]) != "WAVE" {
		return BWFTimecode{}, errors.New("not a WAVE container")
	}

	var sampleRate uint32
	var timeRef uint64
	hasFmt, hasBext := false, false
	for {
		var ch [8]byte
		if _, err := io.ReadFull(f, ch[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return BWFTimecode{}, err
		}
		id := string(ch[0:4])
		size := int64(binary.LittleEndian.Uint32(ch[4:8]))
		switch id {
		case "fmt ":
			if size >= 16 {
				buf := make([]byte, 16)
				if _, err := io.ReadFull(f, buf); err != nil {
					return BWFTimecode{}, err
				}
				sampleRate = binary.LittleEndian.Uint32(buf[4:8])
				hasFmt = sampleRate > 0
				if rem := size - 16; rem > 0 {
					if _, err := f.Seek(rem, io.SeekCurrent); err != nil {
						return BWFTimecode{}, err
					}
				}
			} else if _, err := f.Seek(size, io.SeekCurrent); err != nil {
				return BWFTimecode{}, err
			}
		case "bext":
			if size >= 346 {
				buf := make([]byte, 346)
				if _, err := io.ReadFull(f, buf); err != nil {
					return BWFTimecode{}, err
				}
				lo := binary.LittleEndian.Uint32(buf[338:342])
				hi := binary.LittleEndian.Uint32(buf[342:346])
				timeRef = uint64(lo) | (uint64(hi) << 32)
				hasBext = true
				if rem := size - 346; rem > 0 {
					if _, err := f.Seek(rem, io.SeekCurrent); err != nil {
						return BWFTimecode{}, err
					}
				}
			} else if _, err := f.Seek(size, io.SeekCurrent); err != nil {
				return BWFTimecode{}, err
			}
		default:
			if _, err := f.Seek(size, io.SeekCurrent); err != nil {
				return BWFTimecode{}, err
			}
		}
		if size%2 == 1 {
			if _, err := f.Seek(1, io.SeekCurrent); err != nil {
				break
			}
		}
		if hasFmt && hasBext {
			break
		}
	}
	if !hasBext || !hasFmt {
		return BWFTimecode{}, errors.New("file has no BWF bext timecode metadata")
	}
	startMs := int64(math.Round(float64(timeRef) * 1000.0 / float64(sampleRate)))
	const maxDayMs = int64(24 * 60 * 60 * 1000)
	if startMs < 0 || startMs > maxDayMs*2 {
		return BWFTimecode{}, errors.New("BWF timecode value is out of range")
	}
	return BWFTimecode{
		SampleOffset: timeRef,
		SampleRate:   sampleRate,
		StartMs:      startMs,
		Formatted:    FormatTimecodeMs(startMs),
	}, nil
}

// ParseSMPTETimecode parses HH:MM:SS:FF or HH:MM:SS;FF into milliseconds.
func ParseSMPTETimecode(tc string, fps float64) (int64, error) {
	if fps <= 0 {
		fps = 30.0
	}
	clean := strings.TrimSpace(tc)
	parts := strings.FieldsFunc(clean, func(r rune) bool { return r == ':' || r == ';' })
	if len(parts) != 4 {
		return 0, fmt.Errorf("invalid timecode %q", tc)
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	s, err3 := strconv.Atoi(parts[2])
	f, err4 := strconv.Atoi(parts[3])
	maxFrame := int(math.Ceil(fps)) - 1
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || h < 0 || h > 48 || m < 0 || m >= 60 || s < 0 || s >= 60 || f < 0 || f > maxFrame {
		return 0, fmt.Errorf("invalid timecode %q", tc)
	}
	totalSec := float64(h*3600+m*60+s) + float64(f)/fps
	return int64(math.Round(totalSec * 1000.0)), nil
}

// FormatTimecodeMs renders milliseconds as HH:MM:SS.mmm.
func FormatTimecodeMs(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3600000
	ms %= 3600000
	m := ms / 60000
	ms %= 60000
	s := ms / 1000
	rem := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, rem)
}

// ReadSourceTimecodeMs returns a media file's start timecode in milliseconds
// from BWF bext metadata (WAV) or ffprobe timecode tags (MP4/MOV/MXF/WAV).
func ReadSourceTimecodeMs(ctx context.Context, ffprobe, path string) (int64, string, error) {
	if bwf, err := ReadBWFTimecode(path); err == nil {
		return bwf.StartMs, bwf.Formatted, nil
	}
	info, err := Probe(ctx, ffprobe, path)
	if err != nil {
		return 0, "", err
	}
	fps := 30.0
	for _, st := range info.Streams {
		if st.CodecType == "video" && st.RFrameRate != "" {
			if r := parseRational(st.RFrameRate); r > 1 && r <= 240 {
				fps = r
			}
		}
	}
	if tc := tagIgnoreCase(info.Format.Tags, "timecode"); tc != "" {
		ms, err := ParseSMPTETimecode(tc, fps)
		if err == nil {
			return ms, tc, nil
		}
	}
	for _, st := range info.Streams {
		if tc := tagIgnoreCase(st.Tags, "timecode"); tc != "" {
			ms, err := ParseSMPTETimecode(tc, fps)
			if err == nil {
				return ms, tc, nil
			}
		}
	}
	return 0, "", errors.New("source has no BWF or SMPTE timecode metadata")
}

func tagIgnoreCase(tags map[string]string, key string) string {
	for k, v := range tags {
		if strings.EqualFold(k, key) && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseRational(s string) float64 {
	parts := strings.Split(s, "/")
	if len(parts) != 2 {
		v, _ := strconv.ParseFloat(s, 64)
		return v
	}
	n, err1 := strconv.ParseFloat(parts[0], 64)
	d, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil || d == 0 {
		return 0
	}
	return n / d
}

// SyncByTimecode aligns targetPath to refPath using BWF or SMPTE source
// timecode metadata. Missing timecode returns a clear error without jumping.
func SyncByTimecode(ctx context.Context, ffprobe, refPath, targetPath string) (SyncResult, error) {
	refMs, refTC, err := ReadSourceTimecodeMs(ctx, ffprobe, refPath)
	if err != nil {
		return SyncResult{}, fmt.Errorf("reference clip: %w", err)
	}
	tgtMs, tgtTC, err := ReadSourceTimecodeMs(ctx, ffprobe, targetPath)
	if err != nil {
		return SyncResult{}, fmt.Errorf("target clip: %w", err)
	}
	delta := tgtMs - refMs
	const maxReasonableDelta = int64(12 * 3600 * 1000)
	if delta < -maxReasonableDelta || delta > maxReasonableDelta {
		return SyncResult{}, fmt.Errorf("timecode delta (%s vs %s) exceeds 12 hours; clips left unchanged", refTC, tgtTC)
	}
	return SyncResult{
		Method:     SyncMethodTimecode,
		OffsetMs:   delta,
		Confidence: 1.0,
		RefTC:      refTC,
		TargetTC:   tgtTC,
	}, nil
}
