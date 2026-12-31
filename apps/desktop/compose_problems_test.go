package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

func TestCompositionRejectsDirectStartBeforeOpeningOutputPicker(t *testing.T) {
	for _, sample := range []bool{false, true} {
		a := storeApp(t, subtitle.Cue{ID: "bad", Text: "Text\U0004e7fd", EndMs: 5000})
		a.snapshot.Manifest.MediaPath = "source.mp4"
		a.settings.ComposeAskPath = true
		a.startCompose(sample)
		if a.busy || a.composeRunning || !a.composeOpen || !strings.Contains(a.errorText, "#1") {
			t.Fatal("direct composition start bypassed the subtitle gate", sample, a.busy, a.composeRunning, a.errorText)
		}
	}
}

// Original-track edits after translation deliberately have different IDs.
// They must not create missing translations on the working timeline.
func TestCompositionAcceptsOriginalSplitAndMergeAfterTranslation(t *testing.T) {
	for _, operation := range []string{"split", "merge"} {
		t.Run(operation, func(t *testing.T) {
			a := storeApp(t,
				subtitle.Cue{ID: "a", Text: "Please check every single file. Then run the whole program.", EndMs: 12000},
				subtitle.Cue{ID: "b", Text: "Second source", StartMs: 12000, EndMs: 17000})
			revision, err := a.store.ApplyTranslation("translate", a.snapshot.Revision, []project.Edit{{ID: "a", Text: "请检查每个文件，再运行程序。", StartMs: 0, EndMs: 12000}, {ID: "b", Text: "第二条原文", StartMs: 12000, EndMs: 17000}})
			if err != nil {
				t.Fatal(err)
			}
			if operation == "split" {
				_, err = a.store.SplitCue(context.Background(), "split-original", revision, true, "a", subtitle.PunctuationOptions{})
			} else {
				_, err = a.store.MergeCues("merge-original", revision, true, "a", "b")
			}
			if err != nil {
				t.Fatal(err)
			}
			state, err := a.store.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if issues := composeSubtitleIssues(state, subtitle.OutputOptions{Mode: "translation"}, nil); len(issues) > 0 {
				t.Fatal("valid original segmentation was reported as missing translation", composeSubtitleError(issues))
			}
		})
	}
}

// Every composition entry uses the same blocking policy, including soft
// subtitles, five-second samples and a stale output-skip preference.
func TestCompositionRefusesSeriousSubtitlesWithTheirNumbers(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		for _, problem := range []string{"missing-translation", "empty-source", "empty-original", "empty-original-proofreading", "characters", "glyphs"} {
			t.Run(language+"/"+problem, func(t *testing.T) {
				inLocale(t, language, func() {
					a := storeApp(t,
						subtitle.Cue{ID: "a", Text: "First source", StartMs: 0, EndMs: 5000},
						subtitle.Cue{ID: "b", Text: "Second source", StartMs: 6000, EndMs: 11000})
					state := *a.snapshot
					state.Document.Cues = slices.Clone(state.Document.Cues)
					for i := range state.Document.Cues {
						cue := &state.Document.Cues[i]
						cue.TranslationSource, cue.Text, cue.Translated = cue.Text, "译文", true
					}
					bad := &state.Document.Cues[1]
					switch problem {
					case "missing-translation":
						bad.Text, bad.Translated = bad.TranslationSource, false
					case "empty-source":
						bad.TranslationSource = ""
					case "empty-original", "empty-original-proofreading":
						state.SourceDocument.Cues = slices.Clone(state.SourceDocument.Cues)
						state.SourceDocument.Cues[1].Text = ""
						a.proofreading = problem == "empty-original-proofreading"
					case "characters":
						bad.Text += "\U0004e7fd"
					case "glyphs":
						bad.Text += "\U000f0000"
						a.problems.glyphs = []string{"\U000f0000"}
					}
					a.snapshot = &state
					a.snapshot.Manifest.MediaPath = "test.mp4"
					a.settings.SubtitleOutput.Mode, a.composeOpen = "translation", true
					if problem == "empty-source" {
						a.settings.SubtitleOutput.Mode = "bilingual"
					} else if strings.HasPrefix(problem, "empty-original") {
						a.settings.SubtitleOutput = subtitle.OutputOptions{Mode: "source", SourceTrack: "original"}
					}
					a.editRebuiltSource = problem != "empty-source"
					a.settings.SubtitleOutput.SkipMissing = true
					tt := settled(t, a.composeView, 900, 640)
					if !strings.Contains(strings.Join(tt.Texts(), "\n"), "#2") {
						t.Fatal("composition error did not identify subtitle #2", tt.Texts())
					}
					if !tt.HasText(locales.SubtitleIssuesToggle()) || tt.HasText(locales.TranslationSkipMissing()) {
						t.Fatal("composition must offer correction without a skip bypass", tt.Texts())
					}
					for _, mode := range []string{"hard-mp4", "soft-mkv"} {
						a.settings.ComposeMode = mode
						publishTestEdit(tt)
						tt.Frame()
						for _, label := range []string{locales.ComposeSample(), locales.ComposeStart()} {
							control, found := tt.AccessNamed(label)
							if !found || !control.Disabled {
								t.Fatal("invalid subtitles can still start composition", label, control, found)
							}
						}
					}
					if err := tt.Click(locales.SubtitleIssuesToggle()); err != nil {
						t.Fatal(err)
					}
					wantTrack := 1
					if strings.HasPrefix(problem, "empty-original") {
						wantTrack = 0
					}
					if a.composeOpen || a.subtitleTab != wantTrack || a.selected != 1 || !a.problems.filter {
						t.Fatal("correction did not open the precise subtitle", a.composeOpen, a.subtitleTab, a.selected)
					}
					if wantTrack == 1 && a.editRebuiltSource != (problem == "empty-source") {
						t.Fatal("correction opened the wrong text field", a.editRebuiltSource, a.draft)
					}
				})
			})
		}
	}
}

func TestCompositionDialogKeepsGeometryWhenContentRevealsIssues(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := storeApp(t, subtitle.Cue{ID: "a", Text: "A valid original without a translation yet", EndMs: 5000})
			a.composeOpen = true
			tt := settled(t, func() { applyStudioTheme(); a.composeView() }, 1360, 768)
			before, _ := tt.Find(locales.ActionCompose())
			action, _ := tt.Find(locales.ComposeStart())
			for _, mode := range []string{"translation", "bilingual", "source"} {
				a.settings.SubtitleOutput.Mode = mode
				firstFrameSettled(t, tt, "composition-content", func() {})
				after, _ := tt.Find(locales.ActionCompose())
				start, _ := tt.Find(locales.ComposeStart())
				if after != before || start != action || after.Y < 0 || after.Y+after.H > 768 {
					t.Fatal("content choice moved or clipped the composition form", mode, before, after, action, start)
				}
			}
		})
	}
}

func TestCompositionDetectsGlyphsFromFreshStyleReport(t *testing.T) {
	a := withStyleCatalog(t)
	a.styleClient = styles.Client{Executable: os.Getenv("ONESUB_STYLE_WORKER"), Scratch: t.TempDir()}
	state := project.Snapshot{Document: subtitle.Document{Format: "srt", Cues: []subtitle.Cue{{ID: "private", Text: "Private use \U000f0000", EndMs: 5000}}}}
	options := subtitle.OutputOptions{Mode: "source"}
	if issues := composeSubtitleIssues(state, options, nil); len(issues) > 0 {
		t.Fatal("valid private-use text was guessed to be an abnormal character", issues)
	}
	document, err := a.styledDocument(context.Background(), state, a.currentStyle, a.currentStyle, options, 16.0/9)
	if err != nil {
		t.Fatal(err)
	}
	issues := composeSubtitleIssues(state, options, document.Report.MissingGlyphs)
	if len(issues) != 1 || !strings.Contains(composeSubtitleError(issues).Error(), "U+F0000") {
		t.Fatal("fresh font resolution did not identify the unrenderable subtitle", document.Report, issues)
	}
}

func TestCompositionKeepsAdvisoryWarningsNonblocking(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "long", Text: strings.Repeat("Long readable subtitle. ", 8), StartMs: 0, EndMs: 400})
	a.composeOpen = true
	tt := settled(t, a.composeView, 1200, 900)
	for _, label := range []string{locales.ComposeSample(), locales.ComposeStart()} {
		control, found := tt.AccessNamed(label)
		if !found || control.Disabled {
			t.Fatal("reading advice blocked composition", label, control, found)
		}
	}
}

func TestCompositionRespectsOptimizedEdits(t *testing.T) {
	a := storeApp(t,
		subtitle.Cue{ID: "a", Text: "First", StartMs: 0, EndMs: 4000},
		subtitle.Cue{ID: "b", Text: "Second", StartMs: 4000, EndMs: 8000},
		subtitle.Cue{ID: "c", Text: "Remove me", StartMs: 8000, EndMs: 12000},
		subtitle.Cue{ID: "d", Text: "Last", StartMs: 12000, EndMs: 16000})
	doc, _, err := subtitle.Resegment(a.snapshot.Document, []subtitle.SourceRange{
		{FirstAtom: "a", LastAtom: "b", Reason: "complete thought"},
		{FirstAtom: "c", LastAtom: "c"}, {FirstAtom: "d", LastAtom: "d"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"合并译文", "删除这条", "最后一句"} {
		c := &doc.Cues[i]
		c.TranslationSource, c.Text, c.Translated = c.Text, text, true
	}
	if _, err := a.store.ApplyTranslationDocument("rebuilt", a.snapshot.Revision, doc); err != nil {
		t.Fatal(err)
	}
	a.refreshAfterStructure(0)
	a.changeSubtitleTab(1)
	a.settings.SubtitleOutput.Mode = "translation"
	a.deleteSubtitle(doc.Cues[1].ID)
	check := func(want int) {
		t.Helper()
		if len(a.snapshot.Document.Cues) != want || len(a.snapshot.SourceDocument.Cues) != 4 {
			t.Fatal("edit crossed timelines", a.snapshot)
		}
		for _, mode := range []string{"translation", "bilingual", "source"} {
			o := subtitle.OutputOptions{Mode: mode}
			if err := composeSubtitleError(composeSubtitleIssues(*a.snapshot, o, nil)); err != nil {
				t.Fatal(mode, err)
			}
			out, err := subtitle.SelectOutput(a.snapshot.OutputDocument(o), o)
			if err != nil || len(out.Cues) != want || out.Cues[want-1].StartMs != 12000 {
				t.Fatal("wrong output timeline", mode, out, err)
			}
		}
	}
	check(2)
	a.undo(false)
	check(3)
	a.undo(true)
	check(2)
	a.changeSubtitleTab(0)
	for _, problems := range a.subtitleProblems() {
		if subtitleProblemDetails(problems) != "" {
			t.Fatal("a deleted working row marked the original as untranslated", problems)
		}
	}
	a.composeOpen = true
	tt := settled(t, a.composeView, 1200, 900)
	for _, action := range []string{locales.ComposeStart(), locales.ComposeSample()} {
		if control, ok := tt.AccessNamed(action); !ok || control.Disabled {
			t.Fatal("manual deletion blocked composition", action, tt.Texts())
		}
	}
	t.Run("mux-and-read-back", func(t *testing.T) {
		ff, probe := os.Getenv("ONESUB_FFMPEG"), os.Getenv("ONESUB_FFPROBE")
		if ff == "" || probe == "" {
			t.Skip("run with build/test.ps1 -CoreOnly")
		}
		ctx, dir := context.Background(), t.TempDir()
		src, dst := filepath.Join(dir, "clip.mp4"), filepath.Join(dir, "result.mkv")
		if out, err := testFFmpegH264(ctx, ff, 320, 180, []string{"-v", "error", "-f", "lavfi", "-i", "color=s=320x180:r=5:d=16"}, []string{src}).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		style := withStyleCatalog(t).currentStyle
		a.styleClient.Scratch = dir
		styled, err := a.styledDocument(ctx, *a.snapshot, style, style, a.settings.SubtitleOutput, 16.0/9)
		if err != nil {
			t.Fatal(err)
		}
		opts := media.ComposeOptions{Source: src, Destination: dst, Mode: "soft", Quality: "high", Language: "zh-CN"}
		if _, err := media.Compose(ctx, ff, probe, dir, opts, styled, func(media.ComposeProgress) {}); err != nil {
			t.Fatal(err)
		}
		raw, err := jobs.CommandContext(ctx, ff, "-v", "error", "-i", dst, "-map", "0:s:0", "-f", "srt", "-").CombinedOutput()
		text := string(raw)
		if err != nil || strings.Count(text, "-->") != 2 || !strings.Contains(text, "合并译文") || !strings.Contains(text, "最后一句") ||
			strings.Contains(text, "删除这条") || strings.Contains(text, "Remove me") || !strings.Contains(text, "00:00:12,000") {
			t.Fatal("unexpected subtitles in composed video", err, text)
		}
	})
}

func TestCompositionFirstTranslationSurvivesFilter(t *testing.T) {
	for _, path := range []string{"compose", "export"} {
		t.Run(path, func(t *testing.T) {
			a := storeApp(t, subtitle.Cue{ID: "a", Text: "First source", EndMs: 4000})
			a.settings.SubtitleOutput.Mode = "translation"
			a.editRebuiltSource = true
			a.settings.OptimizeTimeline = true
			if path == "compose" {
				a.composeOpen = true
				dialog := settled(t, a.composeView, 1200, 900)
				if err := dialog.Click(locales.SubtitleIssuesToggle()); err != nil {
					t.Fatal(err)
				}
			} else {
				a.exportOpen, a.problems.filter = true, true
				dialog := settled(t, a.exportView, 1200, 900)
				if err := dialog.Click(locales.TranslationLocateMissing()); err != nil {
					t.Fatal(err)
				}
			}
			if a.translationTrackLabel() != locales.TabTranslation() || a.subtitleTab != 1 || a.selected != 0 ||
				a.editRebuiltSource || a.draft != "" || len(a.activeDocument().Cues) != 1 {
				t.Fatal("first missing translation is not editable", a.subtitleTab, a.selected, a.editRebuiltSource, a.draft, len(a.activeDocument().Cues))
			}
			if a.problems.filter != (path == "compose") {
				t.Fatal("unexpected filter after locating the missing translation", a.problems.filter)
			}
			a.draft, a.editPending = "第一句", true
			if a.problems.filter {
				list := settled(t, a.subtitlesView, 1100, 640)
				if err := list.Click(locales.SubtitleIssuesToggle()); err != nil {
					t.Fatal(err)
				}
			}
			if !a.commitEdit(true) {
				t.Fatal(a.errorText)
			}
			cue := a.snapshot.Document.Cues[0]
			if !cue.Translated || cue.Text != "第一句" || cue.TranslationSource != "First source" ||
				a.snapshot.SourceDocument.Cues[0].Text != "First source" || len(composeSubtitleIssues(*a.snapshot, a.settings.SubtitleOutput, nil)) != 0 {
				t.Fatal("leaving the filter lost the first translation", cue, a.draft, a.editPending, a.errorText)
			}
			a.undo(false)
			if a.subtitleTab != 0 || a.translationTrackLabel() != locales.TabRebuilt() {
				t.Fatal("undoing the first translation kept the temporary working view")
			}
			a.changeSubtitleTab(1)
			if len(a.activeDocument().Cues) != 0 {
				t.Fatal("source mirror appeared as a translation after leaving the tab")
			}
		})
	}
}

func TestCompositionChecksOnlySelectedFields(t *testing.T) {
	state := project.Snapshot{
		SourceDocument: subtitle.Document{Cues: []subtitle.Cue{{ID: "old", Text: "原始\uFFFD", EndMs: 3000}}},
		Document: subtitle.Document{Cues: []subtitle.Cue{
			{ID: "new", TranslationSource: "原文", Text: "译文", Translated: true, EndMs: 3000},
		}},
	}
	original := subtitle.OutputOptions{Mode: "source", SourceTrack: "original"}
	source := subtitle.OutputOptions{Mode: "source"}
	translated := subtitle.OutputOptions{Mode: "translation", SourceTrack: "original", SkipMissing: true}
	both := subtitle.OutputOptions{Mode: "bilingual", Primary: "source", SourceFirst: true}
	check := func(o subtitle.OutputOptions, wantTrack int, wantKind, wantField string) {
		t.Helper()
		got := composeSubtitleIssues(state, o, []string{"缺"})
		if wantKind == "" {
			if len(got) != 0 {
				t.Fatal(o, composeSubtitleError(got))
			}
			return
		}
		if len(got) != 1 || got[0].track != wantTrack || len(got[0].problems) != 1 ||
			got[0].problems[0].Kind != wantKind || got[0].problems[0].Track != wantField {
			t.Fatalf("output %+v: unexpected issues %+v", o, got)
		}
	}
	check(original, 0, "characters", "source")
	for _, o := range []subtitle.OutputOptions{source, translated, both} {
		check(o, 1, "", "")
	}
	cue := &state.Document.Cues[0]
	cue.TranslationSource = "缺"
	check(translated, 1, "", "")
	check(source, 1, "glyphs", "source")
	check(both, 1, "glyphs", "source")
	cue.TranslationSource, cue.Text = "Source", "\uFFFD"
	check(source, 1, "", "")
	check(translated, 1, "characters", "translation")
	cue.Text, cue.Translated = "Unfinished", false
	check(source, 1, "", "")
	check(translated, 1, "missing", "translation")
	check(both, 1, "missing", "translation")
	cue.Speaker = &subtitle.SpeakerAssignment{IDs: []string{"p"}, Status: "single"}
	state.Document.Speakers = &subtitle.SpeakerState{Names: map[string]string{"p": "缺"}}
	cue.Text, cue.Translated = " ", true
	translated.ShowSpeakers = true
	check(translated, 1, "empty", "translation")
	cue.Text = "OK"
	both.ShowSpeakers = true
	check(both, 1, "glyphs", "source")
	both.SourceFirst = false
	check(both, 1, "glyphs", "translation")
	state.Document.Cues = nil
	check(original, 0, "characters", "source")
	check(translated, 1, "", "")
}

func TestCompositionLocatesRemainingOptimizedIssues(t *testing.T) {
	a := storeApp(t,
		subtitle.Cue{ID: "removed", Text: "Remove", EndMs: 2000},
		subtitle.Cue{ID: "kept", Text: "Keep", StartMs: 2000, EndMs: 4000},
		subtitle.Cue{ID: "missing", Text: "Translate", StartMs: 4000, EndMs: 6000},
		subtitle.Cue{ID: "bad", Text: "Fix", StartMs: 6000, EndMs: 8000})
	if _, err := a.store.ApplyTranslation("partial", a.snapshot.Revision, []project.Edit{
		{ID: "removed", Text: "去掉", EndMs: 2000},
		{ID: "kept", Text: "保留", StartMs: 2000, EndMs: 4000},
		{ID: "bad", Text: "修正\uFFFD", StartMs: 6000, EndMs: 8000},
	}); err != nil {
		t.Fatal(err)
	}
	a.refreshAfterStructure(0)
	a.changeSubtitleTab(1)
	a.setSubtitleChecked("removed", true)
	a.deleteCheckedSubtitles()
	a.selected = 0
	a.editRebuiltSource = true
	a.loadDraft()
	a.draft, a.editPending = "未输出的原文\uFFFD", true
	if !a.commitEdit(true) {
		t.Fatal(a.errorText)
	}
	a.composeOpen, a.editRebuiltSource, a.query = true, true, "no matches"
	a.settings.SubtitleOutput.Mode = "translation"
	tt := settled(t, a.composeView, 1200, 900)
	if text := strings.Join(tt.Texts(), "\n"); !strings.Contains(text, locales.TabRebuilt()+" #2") || strings.Contains(text, locales.TabOriginal()+" #") {
		t.Fatal("issue labels use another timeline", text)
	}
	if err := tt.Click(locales.SubtitleIssuesToggle()); err != nil {
		t.Fatal(err)
	}
	if a.subtitleTab != 1 || a.selected != 1 || a.locateCue != 1 || a.query != "" || !a.followHeld || a.editRebuiltSource || a.draft != "" {
		t.Fatal("wrong row or language after deletion", a.subtitleTab, a.selected, a.draft)
	}
	a.draft, a.editPending = "已补译", true
	if rows := a.subtitleProblems(); len(rows[0]) != 0 || len(rows[1]) != 0 || len(rows[2]) != 1 {
		t.Fatal("output filter included hidden source or corrected translation", rows)
	}
	a.locateSubtitleProblem(1, false)
	if a.selected != 2 || a.draft != "修正\uFFFD" {
		t.Fatal("next did not find the remaining translation issue", a.selected, a.draft)
	}
	a.draft, a.editPending = "修正", true
	if !a.commitEdit(true) || len(composeSubtitleIssues(*a.snapshot, a.settings.SubtitleOutput, nil)) != 0 {
		t.Fatal("fixing both translations should enable composition", a.errorText)
	}
	a.problems.filter = false
	if rows := a.subtitleProblems(); len(rows[0]) == 0 || rows[0][0].Track != "source" {
		t.Fatal("general diagnostics did not restore source checks", rows)
	}
	a.changeSubtitleTab(0)
	if a.problems.filter || len(a.activeDocument().Cues) != 4 || a.activeDocument().Cues[0].Text != "Remove" {
		t.Fatal("output issue navigation leaked into the original track")
	}
}
