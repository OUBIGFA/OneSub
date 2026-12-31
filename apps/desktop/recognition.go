package main

import (
	"context"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// recognitionPreferences freezes the settings used by both input targets.
// Model paths are the only mutable collection consumed by the ASR pipeline;
// later edits must not change the model loaded for another file in a queue.
func (a *NativeApp) recognitionPreferences() settings.Settings {
	prefs := a.settings
	prefs.ModelPaths = maps.Clone(prefs.ModelPaths)
	prefs.LanguageModels = maps.Clone(prefs.LanguageModels)
	return prefs
}

func (a *NativeApp) pickTranslationDir() {
	a.run(locales.RecognitionChooseFolder(), func(context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.RecognitionChooseFolder(), Directory: true, DefaultPath: a.settings.TranslationDir})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return func() { a.settings.TranslationDir = paths[0]; a.saveSettings() }, nil
	})
}

// translationSuffix names a translation's file after its language, as
// lesson-zh.srt: the language's code, with the region only where the
// language has scripts of its own (zh-TW).
func translationSuffix(language string) string {
	switch language {
	case "zh-CN", "zh":
		return "zh"
	}
	return strings.ToLower(language)
}

func (a *NativeApp) pickRecognitionDir() {
	a.run(locales.RecognitionChooseFolder(), func(context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.RecognitionChooseFolder(), Directory: true, DefaultPath: a.settings.RecognitionDir})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return func() { a.settings.RecognitionDir = paths[0]; a.saveSettings() }, nil
	})
}

// recognitionStep is where a recognition is: a stage, and in a stage done
// in chunks, the chunk it is at of Total.
type recognitionStep struct {
	Stage           string
	Done, Total     int
	Region, Regions int
	// Route is the language and model that "routed" reports.
	Route recognitionRoute
}

// cliStages are the stage names the pinned OneSub v1.3.0 CLI writes to
// stderr, as "[阶段] 转写 3/12" or "[stage] Transcribing 3/12" in the
// language of the system; the chunk count only when a stage has more than
// one. The names are its AsrStage labels, by stage.
var cliStages = map[string]string{
	"转码音频": "convert", "Converting audio": "convert",
	"人声分离": "separate", "Separating vocals": "separate",
	"分段规划": "plan", "Planning segments": "plan",
	"热词提取": "hotwords", "Extracting hotwords": "hotwords",
	"加载识别模型": "load-asr", "Loading ASR model": "load-asr",
	"转写": "transcribe", "Transcribing": "transcribe",
	"加载对齐模型": "load-aligner", "Loading aligner model": "load-aligner",
	"打轴": "align", "Aligning": "align",
	"导出字幕": "export", "Exporting subtitles": "export",
}

// Region zero identifies the shared model-loading stages, not an input file.
func parseCLIRegion(line string) (recognitionStep, bool) {
	rest, found := strings.CutPrefix(line, "[region] ")
	if !found {
		return recognitionStep{}, false
	}
	current, total, found := strings.Cut(rest, "/")
	if !found {
		return recognitionStep{}, false
	}
	region, regionErr := strconv.Atoi(current)
	regions, totalErr := strconv.Atoi(total)
	if regionErr != nil || totalErr != nil || regions < 1 || region < 0 || region > regions {
		return recognitionStep{}, false
	}
	return recognitionStep{Region: region, Regions: regions}, true
}

// parseCLIStage reads a stage line of the CLI; other lines are not.
func parseCLIStage(line string) (recognitionStep, bool) {
	rest, ok := strings.CutPrefix(line, "[阶段] ")
	if !ok {
		if rest, ok = strings.CutPrefix(line, "[stage] "); !ok {
			return recognitionStep{}, false
		}
	}
	step := recognitionStep{}
	if i := strings.LastIndexByte(rest, ' '); i > 0 {
		if done, total, found := strings.Cut(rest[i+1:], "/"); found {
			d, err1 := strconv.Atoi(done)
			t, err2 := strconv.Atoi(total)
			if err1 == nil && err2 == nil && d >= 1 && d <= t {
				step.Done, step.Total, rest = d, t, rest[:i]
			}
		}
	}
	if step.Stage, ok = cliStages[rest]; !ok {
		return recognitionStep{}, false
	}
	return step, true
}

// routeLabel says the language and model automatic recognition chose.
func routeLabel(route recognitionRoute) string {
	if route.Language == languageAuto {
		return locales.RecognitionRouteUnclear(route.Model)
	}
	name := detectedLanguageName(route.Language)
	model := route.Model
	if route.AlignerSwitched && route.Aligner != "" {
		model += " + " + route.Aligner
	}
	if route.Fallback {
		return locales.RecognitionRouteFallback(name, model)
	}
	return locales.RecognitionRouted(name, model)
}

// recognitionStepLabel says a step in the app's language: OneSub's own
// stages around the CLI, and the CLI's, with the chunk. A sherpa-onnx
// recognition reports its inputs as the chunks of "transcribe".
func recognitionStepLabel(step recognitionStep) string {
	label := map[string]func() string{
		"verify": locales.RecognitionVerify, "extract": locales.RecognitionExtract,
		"stem-install": locales.StemInstall, "stem-download": locales.StemDownload, "stem-dereverb": locales.StemDereverbStage,
		"stem-write": locales.StemWrite,
		"vad":        locales.RecognitionDetectSpeech,
		"infer":      locales.RecognitionInfer, "save": locales.RecognitionSave,
		"convert": locales.RecognitionStageConvert, "separate": locales.RecognitionStageSeparate,
		"plan": locales.RecognitionStagePlan, "hotwords": locales.RecognitionStageHotwords,
		"load-asr": locales.RecognitionStageLoadAsr, "transcribe": locales.RecognitionStageTranscribe,
		"load-aligner": locales.RecognitionStageLoadAligner, "align": locales.RecognitionStageAlign,
		"diarize": locales.SpeakerAnnotate, "export": locales.RecognitionStageExport, "punctuate": locales.RecognitionStagePunctuate,
		"lid": locales.RecognitionDetectLanguage, "correct": locales.RecognitionStageCorrect,
	}[step.Stage]
	if step.Stage == "routed" {
		return routeLabel(step.Route)
	}
	if label == nil {
		return ""
	}
	text := label()
	if step.Total > 1 {
		text = locales.RecognitionStageChunk(text, step.Done, step.Total)
	}
	if step.Regions > 1 {
		text = locales.RecognitionStageRegion(text, step.Region, step.Regions)
	}
	return text
}

// recognitionProgressView takes the player's place while OneSub
// recognizes: the stage the CLI reports, its chunks done in a determinate
// bar, and the time it has taken. A stage without chunks has no
// percentage; none is estimated.
func (a *NativeApp) recognitionProgressView() {
	c := ui.Current()
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(em(16))).Label(locales.RecognitionProgressArea()).Children(func() {
		label := recognitionStepLabel(a.recognitionStep)
		dialogTitle(locales.ActionRecognize())
		muted(label).Style(s.FontFeatures("tnum"))
		fraction := float64(-1)
		if step := a.recognitionStep; step.Total > 1 {
			fraction = float64(step.Done) / float64(step.Total)
		}
		lobeProgress(fraction).Style(s.Width(em(400))).Label(label)
		seconds := max(0, int(c.Now().Sub(a.recognitionStarted).Seconds()))
		if clock := a.taskTimes[timingRecognition]; clock != nil {
			seconds = int(clock.duration(c.Now()).Seconds())
		}
		muted(locales.RecognitionElapsed(seconds)).Style(s.FontFeatures("tnum"))
		restartViewAfter(time.Second)
		lobeButton(locales.ActionCancelTask()).Disabled(a.cancel == nil).OnClick(viewAction(func() {
			if a.cancel != nil {
				a.cancel()
			}
		}))
	})
}

// recognitionStepChanged takes a step from the recognition's goroutine.
func (a *NativeApp) recognitionStepChanged(step recognitionStep) {
	a.update(func() {
		if step.Stage == "routed" {
			a.recognitionRoute = step.Route
		}
		a.recognitionStep = step
		a.status = recognitionStepLabel(step)
	})
}

// Recognition never overwrites an existing subtitle, including symlink/hardlink
// aliases. The saved filename is also the UI receipt.
func publishRecognition(source, directory, format string, data []byte) (string, error) {
	if directory == "" {
		directory = filepath.Dir(source)
	}
	return publishBeside(directory, strings.TrimSuffix(filepath.Base(source), filepath.Ext(source)), format, data)
}

// finishRecognition validates the CLI artifacts, saves the selected format,
// then loads that exact file. A save failure still leaves the recognized text
// editable and explicitly unsaved; it never masquerades as a successful export.
func (a *NativeApp) finishRecognition(ctx context.Context, source, srt string, words []byte, prefs settings.Settings, style styles.Style, aspect float64, recognized ...*subtitle.Document) (func(), error) {
	var data []byte
	var repaired int
	var err error
	if len(recognized) > 0 {
		var doc subtitle.Document
		doc, repaired = subtitle.NormalizeRecognition(*recognized[0])
		data, err = a.toolset().renderRecognition(ctx, doc, prefs, style, aspect)
	} else {
		data, repaired, err = a.toolset().recognitionFile(ctx, srt, prefs, style, aspect)
	}
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	path, saveErr := publishRecognition(source, prefs.RecognitionDir, prefs.RecognitionFormat, data)
	input := path
	if saveErr != nil || prefs.ShowSpeakers {
		input = srt
	}
	var speakers *subtitle.SpeakerState
	if len(recognized) > 0 {
		speakers = recognized[0].Speakers
	}
	apply, err := a.importFilesEvidence(ctx, []string{source, input}, [][]byte{words}, speakers)
	if err != nil {
		return nil, err
	}
	return func() {
		apply()
		continueTranslation := prefs.Processing != nil && prefs.Processing.Translate
		if saveErr != nil {
			a.markSaved(0, "")
			a.rememberProcessing("save-recognition", continueTranslation)
			a.showError("recognition-save", locales.RecognitionSaveFailed(saveErr.Error()))
			a.status = locales.StatusFailed()
			return
		}
		if prefs.ShowSpeakers {
			a.markSaved(0, "")
		} else {
			a.markSaved(0, path)
		}
		a.lastOutput = path
		a.status = locales.RecognitionSaved(len(a.snapshot.Document.Cues), path)
		if repaired > 0 {
			a.status += locales.ListSeparator() + locales.RecognitionRepaired(repaired)
		}
		if a.recognitionRoute.Model != "" {
			a.status += locales.ListSeparator() + routeLabel(a.recognitionRoute)
		}
		if a.rememberProcessing("translate", continueTranslation) {
			a.recognitionFinished()
		}
	}, nil
}
