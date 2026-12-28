package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestSenseGroupPreTableProgressStates(t *testing.T) {
	states := []struct {
		name    string
		stage   string
		done    int
		total   int
		stopped string
	}{
		{name: "analyze", stage: "analyze"},
		{name: "segment", stage: "segment", done: 1, total: 2},
		{name: "segment-stopped", stage: "segment", done: 1, total: 2, stopped: "Request timed out"},
	}
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, st := range states {
				for _, vp := range []struct {
					w, h  int
					scale float32
				}{
					{900, 640, 1},
					{1440, 900, 1},
					{900, 640, 1.5},
					{900, 640, 2},
				} {
					t.Run(fmt.Sprintf("%s/%s/%dx%d/%g", language, st.name, vp.w, vp.h, vp.scale), func(t *testing.T) {
						a := storeApp(t,
							subtitle.Cue{ID: "c1", Position: 0, Text: "We left just before sunrise.", StartMs: 0, EndMs: 2400},
							subtitle.Cue{ID: "c2", Position: 1, Text: "The street was still quiet.", StartMs: 2500, EndMs: 5000},
						)
						a.subtitleTab = 1
						a.settings.OptimizeTimeline = true
						a.translationLive = newTranslationLive()
						live := a.translationLive
						live.stage, live.done, live.total = st.stage, st.done, st.total
						live.stopped = st.stopped
						live.model = "gpt-5.4"
						live.thinking = "Checking natural phrase seams across pause boundaries"
						live.requests, live.input, live.output = 3, 2400, 480
						a.translationRunning = st.stopped == ""
						a.busy = a.translationRunning

						tt := newViewTester(t, a.view, float32(float32(vp.w)*vp.scale), float32(float32(vp.h)*vp.scale))
						tt.SetPreferences(ui.Preferences{TextScale: vp.scale, ReduceMotion: true})
						tt.Advance(250 * time.Millisecond)

						var light []ui.AccessInfo
						for _, dark := range []bool{false, true} {
							tt.SetDark(dark)
							tt.Frame()
							tt.Frame()

							for _, label := range []string{
								locales.TranslationStageAnalyze(),
								locales.TranslationStageSegment(),
								locales.TranslationStageTranslate(),
								locales.TranslationStageCheck(),
								locales.TranslationUsage(3, 2400, 480),
							} {
								if !tt.HasText(label) {
									t.Errorf("missing pre-table text %q in %v", label, tt.Texts())
								}
							}

							if st.stopped != "" {
								visibleRedesign(t, tt, locales.TranslationInterrupted(), locales.TranslationResume(), locales.TranslationStepStopped())
							} else {
								visibleRedesign(t, tt, locales.ActionCancelTask())
							}
							if st.stage == "segment" {
								if !tt.HasText(locales.TranslationStepDone()) {
									t.Errorf("missing completed status for analyze step: %v", tt.Texts())
								}
							}

							controls := auditControls(tt)
							if !dark {
								light = controls
							} else {
								if len(light) != len(controls) {
									t.Errorf("appearance changes control count: %d -> %d", len(light), len(controls))
								}
								for i := range min(len(light), len(controls)) {
									if light[i].Role != controls[i].Role || light[i].Name != controls[i].Name || light[i].Bounds != controls[i].Bounds {
										t.Errorf("dark differs from light layout: %s %v -> %s %v", light[i].Name, light[i].Bounds, controls[i].Name, controls[i].Bounds)
									}
								}
								checkDarkControls(t, tt, controls)
							}
							if vp.scale == 1 {
								captureRedesign(t, tt, fmt.Sprintf("progress-%s-%s-%dx%d-dark%t", language, st.name, vp.w, vp.h, dark))
							}
						}
					})
				}
			}
		})
	}
}

func TestSenseGroupStreamingAndPlainProgressStates(t *testing.T) {
	cases := []struct {
		name        string
		senseGroups bool
		stage       string
		done, total int
		stopped     string
	}{
		{name: "streaming-translate", senseGroups: true, stage: "translate", done: 1, total: 3},
		{name: "streaming-check", senseGroups: true, stage: "check", done: 3, total: 3},
		{name: "streaming-stopped", senseGroups: true, stage: "translate", done: 1, total: 3, stopped: "Rate limit exceeded"},
		{name: "plain-translate", senseGroups: false, stage: "translate", done: 1, total: 3},
	}
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, tc := range cases {
				for _, vp := range []struct{ w, h int }{{1440, 900}, {900, 640}} {
					t.Run(fmt.Sprintf("%s/%s/%dx%d", language, tc.name, vp.w, vp.h), func(t *testing.T) {
						a := storeApp(t,
							subtitle.Cue{ID: "u1", Position: 0, Text: "We left just before sunrise.", StartMs: 0, EndMs: 3200},
							subtitle.Cue{ID: "u2", Position: 1, Text: "The street was still quiet.", StartMs: 3200, EndMs: 6400},
							subtitle.Cue{ID: "u3", Position: 2, Text: "At the corner, a bakery had opened.", StartMs: 6400, EndMs: 9600},
						)
						a.subtitleTab = 1
						a.settings.OptimizeTimeline = tc.senseGroups
						a.translationTask = &translationTask{
							ProjectID: a.snapshot.Manifest.ID,
							Revision:  a.snapshot.Revision,
							Config:    translator.Config{OptimizeTimeline: tc.senseGroups, Model: "gpt-5.4"},
						}
						a.translationLive = newTranslationLive()
						live := a.translationLive
						live.stage, live.done, live.total = tc.stage, tc.done, tc.total
						live.stopped = tc.stopped
						live.model = "gpt-5.4"
						live.thinking = "Keeping consistent phrasing across adjacent cues"
						live.requests, live.input, live.output = 4, 3200, 640
						live.units = []subtitle.Cue{
							{ID: "u1", Position: 0, Text: "We left just before sunrise.", StartMs: 0, EndMs: 3200},
							{ID: "u2", Position: 1, Text: "The street was still quiet.", StartMs: 3200, EndMs: 6400},
							{ID: "u3", Position: 2, Text: "At the corner, a bakery had opened.", StartMs: 6400, EndMs: 9600},
						}
						live.texts[0], live.final[0] = "我们在日出前出发", true
						live.texts[1], live.final[1] = "街道还很安静", false
						a.translationRunning = tc.stopped == ""
						a.busy = a.translationRunning

						tt := newViewTester(t, a.view, float32(vp.w), float32(vp.h))
						tt.SetPreferences(ui.Preferences{ReduceMotion: true})
						for _, dark := range []bool{false, true} {
							tt.SetDark(dark)
							tt.Frame()
							tt.Frame()

							hasTrail := tt.HasText(locales.TranslationStageAnalyze()) && tt.HasText(locales.TranslationStageSegment())
							if hasTrail != tc.senseGroups {
								t.Errorf("sense-group trail visible=%t, want %t (texts=%v)", hasTrail, tc.senseGroups, tt.Texts())
							}
							for _, text := range []string{"We left just before sunrise.", "我们在日出前出发", locales.TranslationUsage(4, 3200, 640)} {
								if !tt.HasText(text) {
									t.Errorf("missing streaming content %q", text)
								}
							}
							srcCol, okSrc := tt.Find(locales.TabSource())
							dstCol, okDst := tt.Find(locales.TabTranslation())
							if !okSrc || !okDst || srcCol.X >= dstCol.X {
								t.Errorf("source and translation headers are not side-by-side: src=%v (%t), dst=%v (%t)", srcCol, okSrc, dstCol, okDst)
							}
							srcText, okSrcText := tt.Find("We left just before sunrise.")
							dstText, okDstText := tt.Find("我们在日出前出发")
							if !okSrcText || !okDstText || srcText.X >= dstText.X {
								t.Errorf("source and translation cells are not side-by-side: src=%v (%t), dst=%v (%t)", srcText, okSrcText, dstText, okDstText)
							}
							if tc.stopped != "" {
								visibleRedesign(t, tt, locales.TranslationResume(), locales.TranslationLocateMissing(), locales.TranslationSkipMissing())
							}
							if dark {
								checkDarkControls(t, tt, auditControls(tt))
							}
							captureRedesign(t, tt, fmt.Sprintf("progress-%s-%s-%dx%d-dark%t", language, tc.name, vp.w, vp.h, dark))
						}
					})
				}
			}
		})
	}
}

func TestTranslationProgressFirstFrame(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, withUnits := range []bool{false, true} {
				a := storeApp(t, subtitle.Cue{ID: "u1", Position: 0, Text: "Hello world.", StartMs: 0, EndMs: 2500})
				a.subtitleTab = 1
				a.settings.OptimizeTimeline = true
				tt := newViewTester(t, a.view, 1280, 800)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.Frame()
				tt.Frame()
				firstFrameSettled(t, tt, fmt.Sprintf("progress-units-%t", withUnits), func() {
					a.translationRunning = true
					a.busy = true
					a.translationLive = newTranslationLive()
					a.translationLive.stage = "segment"
					a.translationLive.done = 1
					a.translationLive.total = 3
					a.translationLive.model = "gpt-5.4"
					if withUnits {
						a.translationLive.stage = "translate"
						a.translationLive.units = []subtitle.Cue{{ID: "u1", Position: 0, Text: "Hello world.", StartMs: 0, EndMs: 2500}}
						a.translationLive.texts[0], a.translationLive.final[0] = "你好世界", true
					}
				})
			}
		})
	}
}
