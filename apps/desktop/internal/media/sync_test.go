package media

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestAlignPCMWaveformAndRejectNoise(t *testing.T) {
	const sr = 8000
	// Create a distinct 4s reference signal with 3 sharp bursts at 0.6s, 1.8s, 2.7s.
	ref := make([]float32, sr*4)
	bursts := []struct{ at, freq float64 }{
		{0.6, 440},
		{1.8, 660},
		{2.7, 520},
	}
	for _, b := range bursts {
		start := int(b.at * sr)
		for i := 0; i < sr/5 && start+i < len(ref); i++ {
			w := math.Sin(math.Pi * float64(i) / float64(sr/5))
			ref[start+i] = float32(0.75 * w * math.Sin(2*math.Pi*b.freq*float64(i)/sr))
		}
	}
	// Target is delayed by +450ms (starts at 450ms of ref => ref[i] == target[i-shift]).
	const shiftMs = 450
	shiftSamples := shiftMs * sr / 1000
	target := make([]float32, len(ref)-shiftSamples)
	copy(target, ref[shiftSamples:])

	res, err := AlignPCM(ref, target, sr, WaveformSyncOptions{MaxOffsetSec: 5})
	if err != nil {
		t.Fatalf("AlignPCM failed: %v", err)
	}
	if math.Abs(float64(res.OffsetMs-shiftMs)) > 15 {
		t.Fatalf("expected offset ~%dms, got %dms (confidence=%.3f)", shiftMs, res.OffsetMs, res.Confidence)
	}

	// Pure silence / flat target must fail cleanly without creating false alignment.
	flat := make([]float32, sr*2)
	if _, err := AlignPCM(ref, flat, sr, WaveformSyncOptions{MaxOffsetSec: 5}); err == nil {
		t.Fatal("expected flat target to fail waveform sync")
	}
}

func TestReadBWFTimecodeAndFallback(t *testing.T) {
	dir := t.TempDir()
	bwfPath := filepath.Join(dir, "bwf.wav")
	// Build minimal RIFF WAVE with fmt (48000 Hz) + bext (TimeReference = 48000 * 3661 = 01:01:01.000).
	const sr = uint32(48000)
	const timeRef = uint64(sr) * 3661
	fmtChunk := make([]byte, 16)
	binary.LittleEndian.PutUint16(fmtChunk[0:2], 1)
	binary.LittleEndian.PutUint16(fmtChunk[2:4], 1)
	binary.LittleEndian.PutUint32(fmtChunk[4:8], sr)
	binary.LittleEndian.PutUint32(fmtChunk[8:12], sr*2)
	binary.LittleEndian.PutUint16(fmtChunk[12:14], 2)
	binary.LittleEndian.PutUint16(fmtChunk[14:16], 16)

	bext := make([]byte, 346)
	binary.LittleEndian.PutUint32(bext[338:342], uint32(timeRef&0xffffffff))
	binary.LittleEndian.PutUint32(bext[342:346], uint32(timeRef>>32))

	var wav []byte
	wav = append(wav, []byte("RIFF")...)
	wav = append(wav, 0, 0, 0, 0)
	wav = append(wav, []byte("WAVE")...)
	wav = append(wav, []byte("fmt ")...)
	wav = binary.LittleEndian.AppendUint32(wav, uint32(len(fmtChunk)))
	wav = append(wav, fmtChunk...)
	wav = append(wav, []byte("bext")...)
	wav = binary.LittleEndian.AppendUint32(wav, uint32(len(bext)))
	wav = append(wav, bext...)
	binary.LittleEndian.PutUint32(wav[4:8], uint32(len(wav)-8))
	if err := os.WriteFile(bwfPath, wav, 0600); err != nil {
		t.Fatal(err)
	}

	got, err := ReadBWFTimecode(bwfPath)
	if err != nil {
		t.Fatalf("ReadBWFTimecode failed: %v", err)
	}
	if got.StartMs != 3661000 || got.Formatted != "01:01:01.000" {
		t.Fatalf("unexpected BWF timecode: %+v", got)
	}

	// Plain WAV without bext must return an error cleanly.
	plainPath := filepath.Join(dir, "plain.wav")
	var plain []byte
	plain = append(plain, []byte("RIFF")...)
	plain = append(plain, 0, 0, 0, 0)
	plain = append(plain, []byte("WAVEfmt ")...)
	plain = binary.LittleEndian.AppendUint32(plain, uint32(len(fmtChunk)))
	plain = append(plain, fmtChunk...)
	binary.LittleEndian.PutUint32(plain[4:8], uint32(len(plain)-8))
	_ = os.WriteFile(plainPath, plain, 0600)
	if _, err := ReadBWFTimecode(plainPath); err == nil {
		t.Fatal("expected plain WAV without bext to report missing timecode")
	}
}

func TestParseSMPTETimecodeRejectsOutOfRangeFrame(t *testing.T) {
	if ms, err := ParseSMPTETimecode("00:00:01:29", 30); err != nil || ms <= 0 {
		t.Fatalf("valid frame 29 at 30fps rejected: ms=%d err=%v", ms, err)
	}
	if _, err := ParseSMPTETimecode("00:00:01:30", 30); err == nil {
		t.Fatal("expected frame 30 at 30fps to be rejected")
	}
}
