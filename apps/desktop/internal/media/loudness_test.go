package media

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
)

func TestParseEBU128SummaryAndGainClamp(t *testing.T) {
	sample := `
[Parsed_ebur128_0 @ 000001] Summary:
  Integrated loudness:
    I:         -20.5 LUFS
    Threshold: -30.5 LUFS
  Loudness range:
    LRA:         6.2 LU
    Threshold: -40.5 LUFS
  True peak:
    Peak:       -2.0 dBFS
`
	m, err := ParseEBU128Summary(sample)
	if err != nil {
		t.Fatal(err)
	}
	if !m.IsFinite() || math.Abs(m.IntegratedLUFS-(-20.5)) > 0.01 || math.Abs(m.TruePeakDBTP-(-2.0)) > 0.01 || math.Abs(m.LoudnessRangeLU-6.2) > 0.01 {
		t.Fatalf("unexpected measurement: %+v", m)
	}

	// Streaming target (-14 LUFS / -1 dBTP) wants +6.5 dB, but peak ceiling (-1 - (-2) = +1 dB) must clamp it!
	norm := ComputeNormalizationGain(m, LoudnessOptions{Enabled: true, Preset: LoudnessPresetStreaming})
	if !norm.PeakClamped || math.Abs(norm.GainDB-1.0) > 0.01 || !norm.Applied {
		t.Fatalf("expected peak-clamped +1.0 dB gain, got %+v", norm)
	}

	// Broadcast EBU (-23 LUFS / -1 dBTP) needs -2.5 dB, not peak clamped.
	ebu := ComputeNormalizationGain(m, LoudnessOptions{Enabled: true, Preset: LoudnessPresetBroadcastEBU})
	if ebu.PeakClamped || math.Abs(ebu.GainDB-(-2.5)) > 0.01 {
		t.Fatalf("expected -2.5 dB gain without clamp, got %+v", ebu)
	}

	// Two-pass loudnorm filter includes measured values.
	flt := LoudnormFilter(LoudnessOptions{Enabled: true, Preset: LoudnessPresetPodcast}, &m)
	if !strings.Contains(flt, "I=-16.00") || !strings.Contains(flt, "measured_I=-20.50") || !strings.Contains(flt, "linear=true") {
		t.Fatalf("unexpected loudnorm filter: %s", flt)
	}
}

func TestParseEBU128SilenceIsNotFinite(t *testing.T) {
	silence := `
[Parsed_ebur128_0 @ 000001] Summary:
  Integrated loudness:
    I:         -inf LUFS
  True peak:
    Peak:      -inf dBFS
`
	m, err := ParseEBU128Summary(silence)
	if err != nil {
		t.Fatal(err)
	}
	if m.IsFinite() {
		t.Fatalf("silence must not be finite: %+v", m)
	}
	norm := ComputeNormalizationGain(m, LoudnessOptions{Enabled: true, Preset: LoudnessPresetStreaming})
	if norm.Applied || norm.LinearGain != 1.0 {
		t.Fatalf("silence must remain untouched: %+v", norm)
	}
}

func TestComposeFilteredWithLoudnessNormalizesInsideFilterComplex(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	fp := os.Getenv("ONESUB_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("ONESUB_FFMPEG / ONESUB_FFPROBE not set")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "input.mp4")
	fixArgs := []string{"-nostdin", "-hide_banner", "-v", "error",
		"-f", "lavfi", "-i", "color=c=black:s=160x90:r=25:d=1",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
	}
	fixArgs = append(fixArgs, H264EncodeArgs(context.Background(), ff, 23, true)...)
	fixArgs = append(fixArgs, "-c:a", "aac", "-y", src)
	cmd := exec.Command(ff, fixArgs...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create fixture failed: %v %s", err, string(out))
	}
	scriptPath := filepath.Join(dir, "graph.txt")
	if err := os.WriteFile(scriptPath, []byte("[0:V:0]null[vout];\n[0:a:0]anull[sound];\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "normalized.mp4")
	loud := LoudnessOptions{Enabled: true, Preset: LoudnessPresetStreaming}.Normalized()
	rep, err := Compose(context.Background(), ff, fp, filepath.Join(dir, "scratch"), ComposeOptions{
		Source:      src,
		Destination: dest,
		Mode:        "hard",
		Quality:     "crf23",
		Encoder:     "cpu-h264",
		Loudness:    &loud,
		Filter: &FilterSource{
			Inputs:     []string{"-i", src},
			ScriptPath: scriptPath,
			VideoMap:   "[vout]",
			AudioMap:   "[sound]",
			Width:      160,
			Height:     90,
			FPS:        25,
			DurationMs: 1000,
		},
	}, styles.Document{}, func(ComposeProgress) {})
	if err != nil {
		t.Fatalf("filtered compose with loudness failed: %v", err)
	}
	if rep.IntegratedLUFS == nil || rep.TruePeakDBTP == nil || rep.SizeBytes <= 0 {
		t.Fatalf("missing loudness receipt metrics: %+v", rep)
	}
}
