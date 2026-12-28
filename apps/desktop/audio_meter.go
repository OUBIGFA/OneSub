package main

import (
	"fmt"
	"math"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// AudioMeterSnapshot is a point-in-time stereo output level and momentary LUFS
// reading from the live program audio mixer.
type AudioMeterSnapshot struct {
	LeftPeakDBFS  float64
	RightPeakDBFS float64
	LeftRMSDBFS   float64
	RightRMSDBFS  float64
	LeftHoldDBFS  float64
	RightHoldDBFS float64
	MomentaryLUFS float64
	Clipped       bool
	Active        bool
}

// audioMeterState receives interleaved 48kHz stereo float32 frames on the
// audio thread and serves smooth decayed snapshots to the UI thread.
type audioMeterState struct {
	mu           sync.Mutex
	leftPeak     float64
	rightPeak    float64
	leftRMS      float64
	rightRMS     float64
	leftHold     float64
	rightHold    float64
	holdAtL      time.Time
	holdAtR      time.Time
	clippedAt    time.Time
	updatedAt    time.Time
	ringEnergy   [8]float64 // 8 x 50ms = 400ms momentary LUFS window
	ringCursor   int
	ringFilled   int
	windowSumSq  float64
	windowFrames int
}

func newAudioMeterState() *audioMeterState {
	return &audioMeterState{
		leftPeak:  -96,
		rightPeak: -96,
		leftRMS:   -96,
		rightRMS:  -96,
		leftHold:  -96,
		rightHold: -96,
	}
}

func (m *audioMeterState) Reset() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.leftPeak, m.rightPeak = -96, -96
	m.leftRMS, m.rightRMS = -96, -96
	m.leftHold, m.rightHold = -96, -96
	m.ringCursor, m.ringFilled = 0, 0
	m.windowSumSq, m.windowFrames = 0, 0
	m.updatedAt = time.Time{}
	m.clippedAt = time.Time{}
}

// Ingest processes interleaved stereo 48kHz float32 samples in [-1, 1].
func (m *audioMeterState) Ingest(interleaved []float32) {
	if m == nil || len(interleaved) < 2 {
		return
	}
	frames := len(interleaved) / 2
	var peakL, peakR, sumSqL, sumSqR float64
	clipped := false
	for i := 0; i < frames; i++ {
		l := math.Abs(float64(interleaved[i*2]))
		r := math.Abs(float64(interleaved[i*2+1]))
		if l > peakL {
			peakL = l
		}
		if r > peakR {
			peakR = r
		}
		if l >= 0.995 || r >= 0.995 {
			clipped = true
		}
		sumSqL += l * l
		sumSqR += r * r
	}
	now := time.Now()
	pL := ampToDBFS(peakL)
	pR := ampToDBFS(peakR)
	rL := ampToDBFS(math.Sqrt(sumSqL / float64(frames)))
	rR := ampToDBFS(math.Sqrt(sumSqR / float64(frames)))

	m.mu.Lock()
	defer m.mu.Unlock()
	m.leftPeak = pL
	m.rightPeak = pR
	m.leftRMS = rL
	m.rightRMS = rR
	m.updatedAt = now
	if clipped {
		m.clippedAt = now
	}
	if pL >= m.leftHold || now.Sub(m.holdAtL) > 1200*time.Millisecond {
		m.leftHold = pL
		m.holdAtL = now
	}
	if pR >= m.rightHold || now.Sub(m.holdAtR) > 1200*time.Millisecond {
		m.rightHold = pR
		m.holdAtR = now
	}

	// Accumulate exact 50ms (2400-frame) stereo mean-square buckets for the
	// 400ms momentary LUFS window. Audio callbacks can contain more than one
	// bucket, so consume every frame instead of dropping the remainder.
	const bucketFrames = 2400
	for i := 0; i < frames; i++ {
		l := float64(interleaved[i*2])
		r := float64(interleaved[i*2+1])
		m.windowSumSq += l*l + r*r
		m.windowFrames++
		if m.windowFrames == bucketFrames {
			m.ringEnergy[m.ringCursor] = m.windowSumSq / float64(bucketFrames)
			m.ringCursor = (m.ringCursor + 1) % len(m.ringEnergy)
			if m.ringFilled < len(m.ringEnergy) {
				m.ringFilled++
			}
			m.windowSumSq = 0
			m.windowFrames = 0
		}
	}
}

// Snapshot returns a current reading; levels smoothly settle toward -96 dBFS
// after playback stops.
func (m *audioMeterState) Snapshot(playing bool) AudioMeterSnapshot {
	if m == nil {
		return AudioMeterSnapshot{LeftPeakDBFS: -96, RightPeakDBFS: -96, LeftRMSDBFS: -96, RightRMSDBFS: -96, LeftHoldDBFS: -96, RightHoldDBFS: -96, MomentaryLUFS: -96}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	idleSec := 0.0
	if !playing || m.updatedAt.IsZero() {
		if m.updatedAt.IsZero() {
			idleSec = 10
		} else {
			idleSec = max(0, now.Sub(m.updatedAt).Seconds())
		}
	} else if gap := now.Sub(m.updatedAt).Seconds(); gap > 0.15 {
		idleSec = gap - 0.15
	}
	decay := idleSec * 45.0 // 45 dB/sec smooth settle
	lPeak := max(-96.0, m.leftPeak-decay)
	rPeak := max(-96.0, m.rightPeak-decay)
	lRMS := max(-96.0, m.leftRMS-decay)
	rRMS := max(-96.0, m.rightRMS-decay)
	lHold := max(-96.0, m.leftHold-max(0, idleSec-0.6)*36.0)
	rHold := max(-96.0, m.rightHold-max(0, idleSec-0.6)*36.0)

	lufs := -96.0
	if m.ringFilled > 0 && playing {
		var total float64
		for i := 0; i < m.ringFilled; i++ {
			total += m.ringEnergy[i]
		}
		avg := total / float64(m.ringFilled)
		if avg > 1e-12 {
			// ITU-R BS.1770 stereo loudness approximation (-0.691 + 10*log10(sum_ch z_i)).
			lufs = max(-70.0, -0.691+10.0*math.Log10(avg))
		}
	}
	clipped := !m.clippedAt.IsZero() && now.Sub(m.clippedAt) < 2*time.Second
	return AudioMeterSnapshot{
		LeftPeakDBFS:  lPeak,
		RightPeakDBFS: rPeak,
		LeftRMSDBFS:   lRMS,
		RightRMSDBFS:  rRMS,
		LeftHoldDBFS:  lHold,
		RightHoldDBFS: rHold,
		MomentaryLUFS: lufs,
		Clipped:       clipped,
		Active:        playing && (lPeak > -60 || rPeak > -60),
	}
}

func ampToDBFS(amp float64) float64 {
	if amp <= 1e-5 {
		return -96.0
	}
	return max(-96.0, min(0.0, 20.0*math.Log10(amp)))
}

func meterFillFraction(dbfs float64) float32 {
	// Map [-60, 0] dBFS to [0, 1].
	if dbfs <= -60 {
		return 0
	}
	if dbfs >= 0 {
		return 1
	}
	return float32((dbfs + 60.0) / 60.0)
}

// outputMeterBar renders a compact stereo L/R level meter and momentary LUFS
// badge inside the Program Monitor transport bar using native MyGo primitives.
func outputMeterBar(snap AudioMeterSnapshot, look studio, onClick func()) {
	lufsText := "-∞ LUFS"
	if snap.MomentaryLUFS > -70 {
		lufsText = fmt.Sprintf("%.1f LUFS", snap.MomentaryLUFS)
	}
	tip := fmt.Sprintf("L %.1f dBFS  R %.1f dBFS  %s", snap.LeftPeakDBFS, snap.RightPeakDBFS, lufsText)
	b := ui.ButtonBase().Key("output-meter").Style(s.Height(em(24)), s.Padding(0, em(6)), s.Radius(em(5)), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(em(6)), s.Cursor(s.CursorPointer)).Tooltip(tip).OnClick(viewAction(onClick))
	{
		b.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
	}
	b.Children(func() {
		meterW := em(54)
		barH := em(4)
		ui.Column().Style(s.Width(meterW), s.Gap(em(2))).Children(func() {
			for idx, db := range []float64{snap.LeftPeakDBFS, snap.RightPeakDBFS} {
				frac := meterFillFraction(db)
				fillColor := s.Palette.Success
				if db >= -3 {
					fillColor = s.Palette.Danger
				} else if db >= -12 {
					fillColor = s.Palette.Warning
				}
				ui.Box().Key(fmt.Sprintf("ch-%d", idx)).Style(s.Width(meterW), s.Height(barH), s.Radius(em(2)), s.Background(look.well)).Children(func() {
					if w := meterW * frac; w >= 1 {
						ui.Box().Style(s.Width(w), s.Height(barH), s.Radius(em(2)), s.Background(fillColor))
					}
				})
			}
		})
		ink := s.Palette.TextMuted
		if snap.Clipped {
			ink = s.Palette.Danger
		}
		ui.Text(lufsText).Style(s.Font(monoFont), s.FontSize(em(10.5)), s.TextColor(ink), s.SingleLine(true))
	})
}
