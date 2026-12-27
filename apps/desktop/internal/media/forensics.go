package media

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
)

// TimeSpan represents a millisecond interval [StartMs, EndMs].
type TimeSpan struct {
	StartMs int64 `json:"startMs"`
	EndMs   int64 `json:"endMs"`
}

// AudioLevelBin holds per-second RMS and peak levels in dBFS for audio
// forensics inspection.
type AudioLevelBin struct {
	Second   int     `json:"second"`
	RMSDBFS  float64 `json:"rmsDbfs"`
	PeakDBFS float64 `json:"peakDbfs"`
}

// MediaAnalysisOptions controls what pre-scan detectors run and their thresholds.
type MediaAnalysisOptions struct {
	SilenceNoiseDB  float64 `json:"silenceNoiseDb,omitempty"`
	SilenceMinSec   float64 `json:"silenceMinSec,omitempty"`
	SceneThreshold  float64 `json:"sceneThreshold,omitempty"`
	IncludeScenes   bool    `json:"includeScenes,omitempty"`
	IncludeBeats    bool    `json:"includeBeats,omitempty"`
	IncludeLoudness bool    `json:"includeLoudness,omitempty"`
	IncludeLevels   bool    `json:"includeLevels,omitempty"`
}

// Normalized fills default detector thresholds.
func (o MediaAnalysisOptions) Normalized() MediaAnalysisOptions {
	out := o
	if out.SilenceNoiseDB == 0 {
		out.SilenceNoiseDB = -35.0
	}
	if out.SilenceNoiseDB < -80 {
		out.SilenceNoiseDB = -80
	}
	if out.SilenceNoiseDB > -5 {
		out.SilenceNoiseDB = -5
	}
	if out.SilenceMinSec <= 0 {
		out.SilenceMinSec = 0.6
	}
	if out.SilenceMinSec < 0.05 {
		out.SilenceMinSec = 0.05
	}
	if out.SceneThreshold <= 0 {
		out.SceneThreshold = 10.0
	}
	return out
}

// MediaAnalysis is the cached local pre-scan summary for a media file.
type MediaAnalysis struct {
	Path          string               `json:"path"`
	DurationMs    int64                `json:"durationMs"`
	Width         int                  `json:"width,omitempty"`
	Height        int                  `json:"height,omitempty"`
	NoiseDB       float64              `json:"silenceNoiseDb"`
	MinSilenceSec float64              `json:"silenceMinSec"`
	Silences      []TimeSpan           `json:"silences"`
	SpeechRanges  []TimeSpan           `json:"speechRanges"`
	Scenes        []int64              `json:"scenes,omitempty"`
	Beats         []int64              `json:"beats,omitempty"`
	Loudness      *LoudnessMeasurement `json:"loudness,omitempty"`
	AudioLevels   []AudioLevelBin      `json:"audioLevels,omitempty"`
	Cached        bool                 `json:"cached"`
}

// FrameExtractOptions configures single-frame extraction with optional
// platform/broadcast safe-zone overlays.
type FrameExtractOptions struct {
	InputPath  string `json:"inputPath"`
	OutputPath string `json:"outputPath"`
	AtMs       int64  `json:"atMs"`
	MaxWidth   int    `json:"maxWidth,omitempty"`
	SafeZone   string `json:"safeZone,omitempty"` // "", "broadcast", "tiktok", "reels", "shorts"
}

// ContactSheetOptions configures tiled thumbnail grid generation.
type ContactSheetOptions struct {
	InputPath  string `json:"inputPath"`
	OutputPath string `json:"outputPath"`
	StartMs    int64  `json:"startMs,omitempty"`
	EndMs      int64  `json:"endMs,omitempty"`
	Cols       int    `json:"cols,omitempty"`
	Rows       int    `json:"rows,omitempty"`
	TileWidth  int    `json:"tileWidth,omitempty"`
}

// ExtractFrame extracts a PNG frame at opts.AtMs and optionally draws
// platform/broadcast safe-zone guide overlays onto the image.
func ExtractFrame(ctx context.Context, ffmpeg string, opts FrameExtractOptions) (int, int, error) {
	if strings.TrimSpace(opts.InputPath) == "" || strings.TrimSpace(opts.OutputPath) == "" {
		return 0, 0, errors.New("input and output paths are required")
	}
	if err := os.MkdirAll(filepath.Dir(opts.OutputPath), 0700); err != nil {
		return 0, 0, err
	}
	args := []string{"-nostdin", "-hide_banner", "-v", "error"}
	if opts.AtMs > 0 {
		args = append(args, "-ss", mediaTimestamp(float64(opts.AtMs)/1000.0))
	}
	args = append(args, "-i", opts.InputPath, "-frames:v", "1")
	if opts.MaxWidth > 0 {
		args = append(args, "-vf", fmt.Sprintf("scale='min(%d,iw)':-2", opts.MaxWidth))
	}
	args = append(args, "-y", opts.OutputPath)
	if err := jobs.Run(ctx, exec.Command(ffmpeg, args...), nil); err != nil {
		return 0, 0, err
	}
	return DrawSafeZoneOverlayOnPNG(opts.OutputPath, opts.SafeZone)
}

// DrawSafeZoneOverlayOnPNG applies a safe-zone guide onto an existing PNG file.
func DrawSafeZoneOverlayOnPNG(path, safeZone string) (int, int, error) {
	img, err := decodePNG(path)
	if err != nil {
		return 0, 0, err
	}
	b := img.Bounds()
	if strings.TrimSpace(safeZone) != "" {
		rgba := image.NewRGBA(b)
		draw.Draw(rgba, b, img, b.Min, draw.Src)
		drawSafeZoneOverlay(rgba, strings.ToLower(strings.TrimSpace(safeZone)))
		if err := encodePNG(path, rgba); err != nil {
			return 0, 0, err
		}
	}
	return b.Dx(), b.Dy(), nil
}

// ExtractContactSheet generates a tiled Cols x Rows PNG grid of evenly spaced
// frames across [StartMs, EndMs] (or the full video duration).
func ExtractContactSheet(ctx context.Context, ffmpeg, ffprobe string, opts ContactSheetOptions) (int, int, int, error) {
	if strings.TrimSpace(opts.InputPath) == "" || strings.TrimSpace(opts.OutputPath) == "" {
		return 0, 0, 0, errors.New("input and output paths are required")
	}
	cols := opts.Cols
	if cols <= 0 {
		cols = 4
	}
	if cols > 8 {
		cols = 8
	}
	rows := opts.Rows
	if rows <= 0 {
		rows = 3
	}
	if rows > 8 {
		rows = 8
	}
	tileW := opts.TileWidth
	if tileW <= 0 {
		tileW = 320
	}
	if tileW > 640 {
		tileW = 640
	}
	info, err := Probe(ctx, ffprobe, opts.InputPath)
	if err != nil {
		return 0, 0, 0, err
	}
	durMs := info.DurationMs()
	startMs := max(int64(0), opts.StartMs)
	endMs := opts.EndMs
	if endMs <= 0 || endMs > durMs {
		endMs = durMs
	}
	if endMs <= startMs {
		endMs = startMs + 1000
	}
	spanSec := float64(endMs-startMs) / 1000.0
	frames := cols * rows
	fps := float64(frames) / math.Max(spanSec, 0.2)
	if err := os.MkdirAll(filepath.Dir(opts.OutputPath), 0700); err != nil {
		return 0, 0, 0, err
	}
	vf := fmt.Sprintf("fps=%.6f,scale=%d:-2,tile=%dx%d:padding=4:margin=4:color=0x16181c", fps, tileW, cols, rows)
	args := []string{"-nostdin", "-hide_banner", "-v", "error"}
	if startMs > 0 {
		args = append(args, "-ss", mediaTimestamp(float64(startMs)/1000.0))
	}
	args = append(args, "-t", mediaTimestamp(spanSec), "-i", opts.InputPath, "-vf", vf, "-frames:v", "1", "-y", opts.OutputPath)
	if err := jobs.Run(ctx, exec.Command(ffmpeg, args...), nil); err != nil {
		return 0, 0, 0, err
	}
	img, err := decodePNG(opts.OutputPath)
	if err != nil {
		return 0, 0, 0, err
	}
	return img.Bounds().Dx(), img.Bounds().Dy(), frames, nil
}

func decodePNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

func encodePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = png.Encode(f, img)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func drawSafeZoneOverlay(img *image.RGBA, kind string) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 16 || h < 16 {
		return
	}
	cyan := color.RGBA{R: 56, G: 189, B: 248, A: 220}
	amber := color.RGBA{R: 251, G: 191, B: 36, A: 220}
	danger := color.RGBA{R: 239, G: 68, B: 68, A: 80}

	switch kind {
	case "tiktok", "reels", "shorts":
		topH := int(math.Round(float64(h) * 0.12))
		botH := int(math.Round(float64(h) * 0.22))
		rightW := int(math.Round(float64(w) * 0.16))
		if kind == "reels" {
			botH = int(math.Round(float64(h) * 0.25))
		}
		blendFillRect(img, image.Rect(0, 0, w, topH), danger)
		blendFillRect(img, image.Rect(0, h-botH, w, h), danger)
		blendFillRect(img, image.Rect(w-rightW, topH, w, h-botH), danger)
		strokeRect(img, image.Rect(int(float64(w)*0.05), topH, w-rightW, h-botH), 2, cyan)
	default:
		ax, ay := int(math.Round(float64(w)*0.05)), int(math.Round(float64(h)*0.05))
		tx, ty := int(math.Round(float64(w)*0.10)), int(math.Round(float64(h)*0.10))
		strokeRect(img, image.Rect(ax, ay, w-ax, h-ay), 2, cyan)
		strokeRect(img, image.Rect(tx, ty, w-tx, h-ty), 2, amber)
	}
}

func blendFillRect(dst *image.RGBA, r image.Rectangle, c color.RGBA) {
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	alpha := float64(c.A) / 255.0
	inv := 1.0 - alpha
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			off := dst.PixOffset(x, y)
			dst.Pix[off+0] = uint8(float64(dst.Pix[off+0])*inv + float64(c.R)*alpha)
			dst.Pix[off+1] = uint8(float64(dst.Pix[off+1])*inv + float64(c.G)*alpha)
			dst.Pix[off+2] = uint8(float64(dst.Pix[off+2])*inv + float64(c.B)*alpha)
			dst.Pix[off+3] = 255
		}
	}
}

func strokeRect(dst *image.RGBA, r image.Rectangle, thick int, c color.RGBA) {
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	for t := 0; t < thick; t++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if y := r.Min.Y + t; y < r.Max.Y {
				dst.SetRGBA(x, y, c)
			}
			if y := r.Max.Y - 1 - t; y >= r.Min.Y {
				dst.SetRGBA(x, y, c)
			}
		}
		for y := r.Min.Y; y < r.Max.Y; y++ {
			if x := r.Min.X + t; x < r.Max.X {
				dst.SetRGBA(x, y, c)
			}
			if x := r.Max.X - 1 - t; x >= r.Min.X {
				dst.SetRGBA(x, y, c)
			}
		}
	}
}

var (
	reSilenceLine = regexp.MustCompile(`silence_(start|end):\s*(-?[0-9.]+)`)
	reSceneTime   = regexp.MustCompile(`lavfi\.scd\.time:\s*([0-9.]+)`)
)

// AnalyzeMedia runs local silence, scene-cut, beat-onset, loudness and audio
// level detectors on path, caching the structured result in cacheDir keyed by
// file fingerprint and detector parameters.
func AnalyzeMedia(ctx context.Context, ffmpeg, ffprobe, cacheDir, path string, opts MediaAnalysisOptions) (MediaAnalysis, error) {
	opts = opts.Normalized()
	st, err := os.Stat(path)
	if err != nil {
		return MediaAnalysis{}, err
	}
	cacheKey := analysisCacheKey(path, st.Size(), st.ModTime().UnixNano(), opts)
	var cachePath string
	if strings.TrimSpace(cacheDir) != "" {
		cachePath = filepath.Join(cacheDir, cacheKey+".json")
		if raw, readErr := os.ReadFile(cachePath); readErr == nil {
			var cached MediaAnalysis
			if json.Unmarshal(raw, &cached) == nil && cached.DurationMs > 0 {
				cached.Cached = true
				return cached, nil
			}
		}
	}

	info, err := Probe(ctx, ffprobe, path)
	if err != nil {
		return MediaAnalysis{}, err
	}
	durMs := info.DurationMs()
	res := MediaAnalysis{
		Path:          path,
		DurationMs:    durMs,
		NoiseDB:       opts.SilenceNoiseDB,
		MinSilenceSec: opts.SilenceMinSec,
		Silences:      []TimeSpan{},
		SpeechRanges:  []TimeSpan{},
	}
	for _, s := range info.Streams {
		if s.CodecType == "video" && res.Width == 0 {
			res.Width, res.Height = s.Width, s.Height
		}
	}
	hasAudio := false
	for _, s := range info.Streams {
		if s.CodecType == "audio" {
			hasAudio = true
			break
		}
	}

	if hasAudio {
		silences, err := detectSilences(ctx, ffmpeg, path, durMs, opts.SilenceNoiseDB, opts.SilenceMinSec)
		if err != nil {
			return MediaAnalysis{}, err
		}
		res.Silences = silences
		res.SpeechRanges = InvertSpans(silences, durMs, 150, 100)

		if opts.IncludeLoudness {
			if m, mErr := MeasureLoudness(ctx, ffmpeg, path, 0, 0); mErr == nil {
				res.Loudness = &m
			}
		}
		if opts.IncludeBeats || opts.IncludeLevels {
			samples, sErr := decodeMonoFloatPCM(ctx, ffmpeg, path, 8000, 0, 0)
			if sErr == nil && len(samples) > 0 {
				if opts.IncludeBeats {
					res.Beats = DetectBeatsFromPCM(samples, 8000)
				}
				if opts.IncludeLevels {
					res.AudioLevels = ComputeAudioLevelsFromPCM(samples, 8000)
				}
			}
		}
	}
	if opts.IncludeScenes && info.HasVideo() {
		if scenes, sErr := detectScenes(ctx, ffmpeg, path, opts.SceneThreshold); sErr == nil {
			res.Scenes = scenes
		}
	}

	if cachePath != "" {
		if err := os.MkdirAll(filepath.Dir(cachePath), 0700); err == nil {
			if encoded, mErr := json.Marshal(res); mErr == nil {
				_ = os.WriteFile(cachePath, encoded, 0600)
			}
		}
	}
	return res, nil
}

func analysisCacheKey(path string, size, mtime int64, opts MediaAnalysisOptions) string {
	h := sha256.New()
	fmt.Fprintf(h, "v1|%s|%d|%d|%.2f|%.3f|%.2f|%t|%t|%t|%t",
		filepath.Clean(path), size, mtime,
		opts.SilenceNoiseDB, opts.SilenceMinSec, opts.SceneThreshold,
		opts.IncludeScenes, opts.IncludeBeats, opts.IncludeLoudness, opts.IncludeLevels)
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// InvertSpans turns silence spans into padded speech spans within [0, endMs].
func InvertSpans(silences []TimeSpan, endMs, padMs, minKeepMs int64) []TimeSpan {
	if endMs <= 0 {
		return nil
	}
	if len(silences) == 0 {
		return []TimeSpan{{StartMs: 0, EndMs: endMs}}
	}
	var raw []TimeSpan
	cursor := int64(0)
	for _, s := range silences {
		start := max(int64(0), min(endMs, s.StartMs))
		stop := max(start, min(endMs, s.EndMs))
		if keepEnd := min(endMs, start+padMs); keepEnd > cursor {
			raw = append(raw, TimeSpan{StartMs: cursor, EndMs: keepEnd})
		}
		cursor = max(cursor, max(int64(0), stop-padMs))
	}
	if cursor < endMs {
		raw = append(raw, TimeSpan{StartMs: cursor, EndMs: endMs})
	}
	var merged []TimeSpan
	for _, r := range raw {
		if r.EndMs-r.StartMs < minKeepMs {
			continue
		}
		if k := len(merged) - 1; k >= 0 && r.StartMs <= merged[k].EndMs {
			merged[k].EndMs = max(merged[k].EndMs, r.EndMs)
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

func detectSilences(ctx context.Context, ffmpeg, path string, endMs int64, noiseDB, minSec float64) ([]TimeSpan, error) {
	filter := fmt.Sprintf("silencedetect=noise=%.1fdB:d=%.3f", noiseDB, minSec)
	cmd := jobs.CommandContext(ctx, ffmpeg, "-nostdin", "-hide_banner", "-v", "info", "-i", path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-af", filter, "-f", "null", "-")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var spans []TimeSpan
	quietFrom := int64(-1)
	scan := bufio.NewScanner(stderr)
	for scan.Scan() {
		m := reSilenceLine.FindStringSubmatch(scan.Text())
		if m == nil {
			continue
		}
		at, _ := strconv.ParseFloat(m[2], 64)
		ms := max(int64(0), min(endMs, int64(math.Round(at*1000))))
		if m[1] == "start" {
			quietFrom = ms
			continue
		}
		if quietFrom >= 0 && ms > quietFrom {
			spans = append(spans, TimeSpan{StartMs: quietFrom, EndMs: ms})
			quietFrom = -1
		}
	}
	if err := cmd.Wait(); err != nil {
		return nil, err
	}
	if quietFrom >= 0 && endMs > quietFrom {
		spans = append(spans, TimeSpan{StartMs: quietFrom, EndMs: endMs})
	}
	return spans, nil
}

func detectScenes(ctx context.Context, ffmpeg, path string, threshold float64) ([]int64, error) {
	vf := fmt.Sprintf("scdet=t=%.2f,metadata=print:file=-", threshold)
	cmd := jobs.CommandContext(ctx, ffmpeg, "-nostdin", "-hide_banner", "-v", "error", "-i", path, "-map", "0:V:0", "-an", "-sn", "-dn", "-vf", vf, "-f", "null", "-")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, err
	}
	var cuts []int64
	scan := bufio.NewScanner(strings.NewReader(string(out)))
	for scan.Scan() {
		if m := reSceneTime.FindStringSubmatch(scan.Text()); m != nil {
			if sec, convErr := strconv.ParseFloat(m[1], 64); convErr == nil {
				ms := int64(math.Round(sec * 1000))
				if len(cuts) == 0 || ms-cuts[len(cuts)-1] >= 200 {
					cuts = append(cuts, ms)
				}
			}
		}
	}
	return cuts, nil
}

// decodeMonoFloatPCM decodes an audio stream to mono f32le PCM at sampleRate.
func decodeMonoFloatPCM(ctx context.Context, ffmpeg, path string, sampleRate int, inMs, durMs int64) ([]float32, error) {
	args := []string{"-nostdin", "-hide_banner", "-v", "error"}
	if inMs > 0 {
		args = append(args, "-ss", mediaTimestamp(float64(inMs)/1000.0))
	}
	if durMs > 0 {
		args = append(args, "-t", mediaTimestamp(float64(durMs)/1000.0))
	}
	args = append(args, "-i", path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "1", "-ar", strconv.Itoa(sampleRate), "-f", "f32le", "pipe:1")
	cmd := jobs.CommandContext(ctx, ffmpeg, args...)
	raw, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	n := len(raw) / 4
	samples := make([]float32, n)
	for i := 0; i < n; i++ {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return samples, nil
}

// DetectBeatsFromPCM detects percussive beat/onset timestamps (in ms) using
// adaptive short-time energy flux with a 250ms refractory window.
func DetectBeatsFromPCM(samples []float32, sampleRate int) []int64 {
	if sampleRate <= 0 || len(samples) == 0 {
		return nil
	}
	hop := max(1, sampleRate/50) // 20ms frames
	nFrames := len(samples) / hop
	if nFrames < 4 {
		return nil
	}
	energy := make([]float64, nFrames)
	for f := 0; f < nFrames; f++ {
		var sum float64
		base := f * hop
		for j := 0; j < hop; j++ {
			v := float64(samples[base+j])
			sum += v * v
		}
		energy[f] = math.Sqrt(sum / float64(hop))
	}
	flux := make([]float64, nFrames)
	for f := 1; f < nFrames; f++ {
		if d := energy[f] - energy[f-1]; d > 0 {
			flux[f] = d
		}
	}
	var beats []int64
	const win = 20 // +/- 400ms local baseline
	const minGapMs = int64(250)
	for f := 1; f < nFrames-1; f++ {
		if flux[f] <= 0.015 || flux[f] < flux[f-1] || flux[f] < flux[f+1] {
			continue
		}
		lo, hi := max(0, f-win), min(nFrames, f+win+1)
		var mean float64
		for k := lo; k < hi; k++ {
			mean += flux[k]
		}
		mean /= float64(hi - lo)
		if flux[f] > mean*2.1 {
			ms := int64(math.Round(float64(f*hop) * 1000.0 / float64(sampleRate)))
			if len(beats) == 0 || ms-beats[len(beats)-1] >= minGapMs {
				beats = append(beats, ms)
			}
		}
	}
	return beats
}

// ComputeAudioLevelsFromPCM computes 1-second RMS and peak dBFS buckets.
func ComputeAudioLevelsFromPCM(samples []float32, sampleRate int) []AudioLevelBin {
	if sampleRate <= 0 || len(samples) == 0 {
		return nil
	}
	nSec := (len(samples) + sampleRate - 1) / sampleRate
	bins := make([]AudioLevelBin, 0, nSec)
	for sec := 0; sec < nSec; sec++ {
		lo := sec * sampleRate
		hi := min(len(samples), lo+sampleRate)
		var sumSq, peak float64
		for i := lo; i < hi; i++ {
			v := math.Abs(float64(samples[i]))
			sumSq += v * v
			if v > peak {
				peak = v
			}
		}
		rms := math.Sqrt(sumSq / float64(max(1, hi-lo)))
		bins = append(bins, AudioLevelBin{
			Second:   sec,
			RMSDBFS:  linearToDBFS(rms),
			PeakDBFS: linearToDBFS(peak),
		})
	}
	return bins
}

func linearToDBFS(v float64) float64 {
	if v <= 1e-6 {
		return -120.0
	}
	db := 20.0 * math.Log10(v)
	return math.Round(db*10) / 10
}
