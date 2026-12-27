package media

import (
	"math"
	"strings"
	"testing"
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
