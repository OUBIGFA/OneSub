package media

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
)

// VideoEncoder describes a probed FFmpeg video encoder for H.264 or HEVC.
// LGPL builds omit GPL libx264/libx265; OneSub prefers hardware encoders
// (NVENC/QSV/AMF/MediaFoundation) with LGPL software fallbacks (libopenh264 /
// libkvazaar) and remains compatible when a user supplies an FFmpeg build with
// libx264/libx265.
type VideoEncoder struct {
	Name  string // FFmpeg encoder name, e.g. h264_nvenc, h264_mf, libopenh264, libx264
	Codec string // "h264" or "hevc"
	Kind  string // "nvenc", "qsv", "amf", "mf", "x264", "x265", "openh264", "kvazaar"
}

var (
	encoderCacheMu sync.Mutex
	encoderListMap = map[string]map[string]bool{}
	h264ProbeMap   = map[string]VideoEncoder{}
	hevcProbeMap   = map[string]VideoEncoder{}
)

func availableEncoders(ctx context.Context, ffmpeg string) map[string]bool {
	if strings.TrimSpace(ffmpeg) == "" {
		return nil
	}
	encoderCacheMu.Lock()
	if cached, ok := encoderListMap[ffmpeg]; ok {
		encoderCacheMu.Unlock()
		return cached
	}
	encoderCacheMu.Unlock()

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := jobs.CommandContext(probeCtx, ffmpeg, "-hide_banner", "-encoders").Output()
	if err != nil {
		return nil
	}
	found := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && len(fields[0]) == 6 && fields[0][0] == 'V' {
			found[fields[1]] = true
		}
	}
	encoderCacheMu.Lock()
	encoderListMap[ffmpeg] = found
	encoderCacheMu.Unlock()
	return found
}

func probeEncoderWorks(ctx context.Context, ffmpeg string, enc VideoEncoder) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := []string{"-hide_banner", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x192:rate=24:duration=0.25"}
	args = append(args, enc.streamArgs(23, true, "")...)
	args = append(args, "-f", "null", "-")
	return jobs.CommandContext(probeCtx, ffmpeg, args...).Run() == nil
}

// A CPU selection must never take the hardware auto-detection path.
func softwareH264Encoder(ctx context.Context, ffmpeg string) VideoEncoder {
	if availableEncoders(ctx, ffmpeg)["libx264"] {
		return VideoEncoder{Name: "libx264", Codec: "h264", Kind: "x264"}
	}
	return VideoEncoder{Name: "libopenh264", Codec: "h264", Kind: "openh264"}
}

// DetectH264Encoder selects the best working H.264 encoder for ffmpeg.
// Preference order: hardware (NVENC -> QSV -> AMF -> MediaFoundation), then
// user-supplied libx264 if present, then LGPL software libopenh264.
func DetectH264Encoder(ctx context.Context, ffmpeg string) VideoEncoder {
	if strings.TrimSpace(ffmpeg) == "" {
		return VideoEncoder{Name: "libopenh264", Codec: "h264", Kind: "openh264"}
	}
	encoderCacheMu.Lock()
	if cached, ok := h264ProbeMap[ffmpeg]; ok {
		encoderCacheMu.Unlock()
		return cached
	}
	encoderCacheMu.Unlock()

	avail := availableEncoders(ctx, ffmpeg)
	hwCandidates := []VideoEncoder{
		{Name: "h264_nvenc", Codec: "h264", Kind: "nvenc"},
		{Name: "h264_qsv", Codec: "h264", Kind: "qsv"},
		{Name: "h264_amf", Codec: "h264", Kind: "amf"},
		{Name: "h264_mf", Codec: "h264", Kind: "mf"},
	}
	chosen := VideoEncoder{Name: "libopenh264", Codec: "h264", Kind: "openh264"}
	matched := false
	for _, cand := range hwCandidates {
		if avail != nil && !avail[cand.Name] {
			continue
		}
		if probeEncoderWorks(ctx, ffmpeg, cand) {
			chosen = cand
			matched = true
			break
		}
	}
	if !matched {
		chosen = softwareH264Encoder(ctx, ffmpeg)
	}
	if ctx.Err() != nil || avail == nil {
		return chosen
	}
	encoderCacheMu.Lock()
	h264ProbeMap[ffmpeg] = chosen
	encoderCacheMu.Unlock()
	return chosen
}

// DetectHEVCEncoder selects the best working HEVC encoder for ffmpeg.
// Preference order: hardware (NVENC -> QSV -> AMF -> MediaFoundation), then
// user-supplied libx265 if present, then LGPL software libkvazaar.
func DetectHEVCEncoder(ctx context.Context, ffmpeg string) VideoEncoder {
	if strings.TrimSpace(ffmpeg) == "" {
		return VideoEncoder{Name: "libkvazaar", Codec: "hevc", Kind: "kvazaar"}
	}
	encoderCacheMu.Lock()
	if cached, ok := hevcProbeMap[ffmpeg]; ok {
		encoderCacheMu.Unlock()
		return cached
	}
	encoderCacheMu.Unlock()

	avail := availableEncoders(ctx, ffmpeg)
	hwCandidates := []VideoEncoder{
		{Name: "hevc_nvenc", Codec: "hevc", Kind: "nvenc"},
		{Name: "hevc_qsv", Codec: "hevc", Kind: "qsv"},
		{Name: "hevc_amf", Codec: "hevc", Kind: "amf"},
		{Name: "hevc_mf", Codec: "hevc", Kind: "mf"},
	}
	chosen := VideoEncoder{Name: "libkvazaar", Codec: "hevc", Kind: "kvazaar"}
	matched := false
	for _, cand := range hwCandidates {
		if avail != nil && !avail[cand.Name] {
			continue
		}
		if probeEncoderWorks(ctx, ffmpeg, cand) {
			chosen = cand
			matched = true
			break
		}
	}
	if !matched {
		if avail != nil && avail["libx265"] {
			chosen = VideoEncoder{Name: "libx265", Codec: "hevc", Kind: "x265"}
		} else {
			chosen = VideoEncoder{Name: "libkvazaar", Codec: "hevc", Kind: "kvazaar"}
		}
	}
	if ctx.Err() != nil || avail == nil {
		return chosen
	}
	encoderCacheMu.Lock()
	hevcProbeMap[ffmpeg] = chosen
	encoderCacheMu.Unlock()
	return chosen
}

// DetectH264EncoderForSize returns a working H.264 encoder for the given frame
// dimensions, avoiding hardware encoders whose minimum dimensions exceed width/height.
func DetectH264EncoderForSize(ctx context.Context, ffmpeg string, width, height int) VideoEncoder {
	enc := DetectH264Encoder(ctx, ffmpeg)
	if enc.Kind == "nvenc" && ((width > 0 && width < 160) || (height > 0 && height < 64)) {
		return softwareH264Encoder(ctx, ffmpeg)
	}
	return enc
}

// DetectHEVCEncoderForSize returns a working HEVC encoder for the given frame
// dimensions, avoiding hardware encoders whose minimum dimensions exceed width/height.
func DetectHEVCEncoderForSize(ctx context.Context, ffmpeg string, width, height int) VideoEncoder {
	enc := DetectHEVCEncoder(ctx, ffmpeg)
	if enc.Kind == "nvenc" && ((width > 0 && width < 160) || (height > 0 && height < 64)) {
		avail := availableEncoders(ctx, ffmpeg)
		if avail != nil && avail["libx265"] {
			return VideoEncoder{Name: "libx265", Codec: "hevc", Kind: "x265"}
		}
		return VideoEncoder{Name: "libkvazaar", Codec: "hevc", Kind: "kvazaar"}
	}
	return enc
}

// H264EncodeArgs returns -c:v ... arguments for general H.264 encoding (e.g.
// proxy clips, sequence exports, workflow nodes, and tests).
func H264EncodeArgs(ctx context.Context, ffmpeg string, crf float64, fast bool) []string {
	return DetectH264Encoder(ctx, ffmpeg).streamArgs(crf, fast, "")
}

// H264EncodeArgsForSize returns -c:v ... arguments while avoiding hardware
// encoders (like NVENC) on tiny dimensions below their hardware minimum.
func H264EncodeArgsForSize(ctx context.Context, ffmpeg string, width, height int, crf float64, fast bool, streamSpec string) []string {
	return DetectH264EncoderForSize(ctx, ffmpeg, width, height).streamArgs(crf, fast, streamSpec)
}

func (e VideoEncoder) streamArgs(crf float64, fast bool, streamSpec string) []string {
	cFlag := "-c:v"
	bFlag := "-b:v"
	pixFlag := "-pix_fmt"
	if streamSpec != "" {
		cFlag += ":" + streamSpec
		bFlag += ":" + streamSpec
		pixFlag += ":v:" + streamSpec
	}
	qInt := int(math.Round(crf))
	if qInt < 1 {
		qInt = 1
	}
	if qInt > 51 {
		qInt = 51
	}
	qStr := strconv.Itoa(qInt)
	switch e.Kind {
	case "x264":
		preset := "medium"
		if fast {
			preset = "veryfast"
		}
		return []string{cFlag, "libx264", "-preset", preset, "-crf", formatCRF(crf), pixFlag, "yuv420p"}
	case "x265":
		preset := "medium"
		if fast {
			preset = "fast"
		}
		return []string{cFlag, "libx265", "-preset", preset, "-crf", formatCRF(crf), pixFlag, "yuv420p", "-x265-params", "log-level=error"}
	case "nvenc":
		preset := "p5"
		if fast {
			preset = "p3"
		}
		return []string{cFlag, e.Name, "-preset", preset, "-rc", "vbr", "-cq", qStr, bFlag, "0", pixFlag, "yuv420p"}
	case "qsv":
		preset := "medium"
		if fast {
			preset = "veryfast"
		}
		return []string{cFlag, e.Name, "-preset", preset, "-global_quality", qStr, pixFlag, "nv12"}
	case "amf":
		return []string{cFlag, e.Name, "-usage", "transcoding", "-rc", "qvbr", "-qvbr_quality_level", qStr, pixFlag, "yuv420p"}
	case "mf":
		// Map CRF 18..28 to MediaFoundation quality 85..55.
		mfQ := int(math.Round(100 - crf*1.5))
		if mfQ < 35 {
			mfQ = 35
		}
		if mfQ > 95 {
			mfQ = 95
		}
		return []string{cFlag, e.Name, "-rate_control", "quality", "-quality", strconv.Itoa(mfQ), pixFlag, "yuv420p"}
	case "kvazaar":
		return []string{cFlag, "libkvazaar", "-kvazaar-params", "qp=" + qStr, pixFlag, "yuv420p"}
	default: // openh264
		return []string{cFlag, "libopenh264", "-rc_mode", "quality", "-qmin", qStr, "-qmax", qStr, bFlag, "8000k", pixFlag, "yuv420p"}
	}
}

func (e VideoEncoder) supportsTwoPass() bool {
	return e.Kind == "x264" || e.Kind == "x265"
}

func (e VideoEncoder) sizeBitrateArgs(bitrateKbps, pass int, passlog string) []string {
	rate := strconv.Itoa(bitrateKbps) + "k"
	maxRate := strconv.Itoa(max(bitrateKbps+bitrateKbps/4, bitrateKbps+32)) + "k"
	bufSize := strconv.Itoa(max(bitrateKbps*2, 128)) + "k"
	switch e.Kind {
	case "x264":
		return []string{"-c:v:0", "libx264", "-preset:v:0", "medium", "-b:v:0", rate, "-pix_fmt:v:0", "yuv420p", "-fps_mode:v:0", "passthrough", "-pass", strconv.Itoa(pass), "-passlogfile", passlog}
	case "x265":
		return []string{"-c:v:0", "libx265", "-preset:v:0", "medium", "-b:v:0", rate, "-pix_fmt:v:0", "yuv420p", "-fps_mode:v:0", "passthrough", "-pass", strconv.Itoa(pass), "-passlogfile", passlog, "-x265-params", "log-level=error", "-tag:v:0", "hvc1"}
	case "nvenc":
		args := []string{"-c:v:0", e.Name, "-preset", "p5", "-rc", "vbr", "-multipass", "fullres", "-b:v:0", rate, "-maxrate:v:0", maxRate, "-bufsize:v:0", bufSize, "-pix_fmt:v:0", "yuv420p", "-fps_mode:v:0", "passthrough"}
		if e.Codec == "hevc" {
			args = append(args, "-tag:v:0", "hvc1")
		}
		return args
	case "qsv":
		args := []string{"-c:v:0", e.Name, "-b:v:0", rate, "-maxrate:v:0", maxRate, "-bufsize:v:0", bufSize, "-pix_fmt:v:0", "nv12", "-fps_mode:v:0", "passthrough"}
		if e.Codec == "hevc" {
			args = append(args, "-tag:v:0", "hvc1")
		}
		return args
	case "amf":
		args := []string{"-c:v:0", e.Name, "-usage", "transcoding", "-rc", "vbr_peak", "-b:v:0", rate, "-maxrate:v:0", maxRate, "-bufsize:v:0", bufSize, "-pix_fmt:v:0", "yuv420p", "-fps_mode:v:0", "passthrough"}
		if e.Codec == "hevc" {
			args = append(args, "-tag:v:0", "hvc1")
		}
		return args
	case "mf":
		args := []string{"-c:v:0", e.Name, "-rate_control", "cbr", "-b:v:0", rate, "-pix_fmt:v:0", "yuv420p", "-fps_mode:v:0", "passthrough"}
		if e.Codec == "hevc" {
			args = append(args, "-tag:v:0", "hvc1")
		}
		return args
	case "kvazaar":
		return []string{"-c:v:0", "libkvazaar", "-b:v:0", rate, "-pix_fmt:v:0", "yuv420p", "-fps_mode:v:0", "passthrough", "-tag:v:0", "hvc1"}
	default: // openh264
		return []string{"-c:v:0", "libopenh264", "-rc_mode", "bitrate", "-b:v:0", rate, "-maxrate:v:0", maxRate, "-pix_fmt:v:0", "yuv420p", "-fps_mode:v:0", "passthrough"}
	}
}
