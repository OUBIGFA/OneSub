package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/videoencoding"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

// Compose choices are stored by ID in settings, so the dialog opens with the
// user's last mode and quality whatever language the labels are in.
func composeModes() []option {
	return []option{
		{"hard-mp4", locales.ComposeHardMp4()},
		{"hard-mkv", locales.ComposeHardMkv()},
		{"soft-mkv", locales.ComposeSoftMkv()},
		{"soft-mp4", locales.ComposeSoftMp4()},
	}
}

// H.264 exposes its original fixed CRFs; AV1 and GPU use measured targets.
func composeQualities(encoder string) []option {
	labels := map[string]string{
		videoencoding.QualityNearLossless: locales.CompressQualityNearLossless(),
		videoencoding.QualityHigh:         locales.CompressQualityHigh(),
		videoencoding.QualityCompact:      locales.CompressQualityCompact(),
	}
	var options []option
	for _, id := range videoencoding.Qualities(encoder) {
		label := labels[id]
		if crf, fixed := videoencoding.H264CRF(id); fixed {
			label = fmt.Sprintf("CRF %g", crf)
		}
		options = append(options, option{id, label})
	}
	return options
}

func composeEncoders() []option {
	labels := map[string]string{
		videoencoding.EncoderCPU:     locales.ComposeEncoderCpu(),
		videoencoding.EncoderCPUH264: locales.ComposeEncoderH264(),
		videoencoding.EncoderGPU:     locales.ComposeEncoderGpu(),
	}
	var options []option
	for _, id := range videoencoding.Encoders() {
		options = append(options, option{id, labels[id]})
	}
	return options
}

// Content, encoding and destination are separate decisions. Fixed geometry
// and an anchored action row keep sample/export actions in the same place.
func (a *NativeApp) composeView(c *ui.Context) {
	var outputErr error
	var issues []composeSubtitleIssue
	fixedDialog(c, &a.composeOpen, locales.ActionCompose(), 740, 0, func() {
		hard := strings.HasPrefix(a.settings.ComposeMode, "hard")
		modes := composeModes()
		var modeWidth float32
		for _, mode := range modes {
			width, _ := c.MeasureText(0, ui.Span{Text: mode.Label})
			modeWidth = max(modeWidth, width)
		}
		encoders := composeEncoders()
		var encoderWidth float32
		for _, enc := range encoders {
			width, _ := c.MeasureText(0, ui.Span{Text: enc.Label})
			encoderWidth = max(encoderWidth, width)
		}
		qualities := composeQualities(a.settings.ComposeEncoder)
		var qualityWidth float32
		// Reserve both sets of choices in this frame to keep the form stable.
		for _, q := range append(composeQualities(videoencoding.EncoderCPU), composeQualities(videoencoding.EncoderCPUH264)...) {
			width, _ := c.MeasureText(0, ui.Span{Text: q.Label})
			qualityWidth = max(qualityWidth, width)
		}
		var potentialIssues []composeSubtitleIssue
		if a.snapshot != nil {
			options := a.settings.SubtitleOutput
			issues = composeSubtitleIssues(*a.snapshot, options, a.problems.glyphs)
			_, outputErr = subtitle.SelectOutput(a.snapshot.OutputDocument(options), options)
			potentialIssues = issues
			if len(issues) > 0 {
				outputErr = composeSubtitleError(issues)
			} else {
				// Measure the translation-error state now, before a content-mode
				// change can reveal it and move the form or its action row.
				options.Mode = "translation"
				potentialIssues = composeSubtitleIssues(*a.snapshot, options, a.problems.glyphs)
			}
		}
		cpuNote := locales.ComposeCrfNote() + "\n" + locales.ComposeCrfRecommendation()
		gpuNote := locales.ComposeGpuNote() + "\n" + locales.ComposeCrfRecommendation()
		h264Note := locales.ComposeH264Note() + "\n" + locales.ComposeH264Recommendation()
		encodingTip := cpuNote
		if a.settings.ComposeEncoder == videoencoding.EncoderGPU {
			encodingTip = gpuNote
		} else if a.settings.ComposeEncoder == videoencoding.EncoderCPUH264 {
			encodingTip = h264Note
		}
		if !hard {
			encodingTip = locales.ComposeSoftNote()
		}
		note, warning := "", false
		switch {
		case outputErr != nil && len(issues) == 0:
			note, warning = outputErr.Error(), true
		case a.settings.ComposeMode == "soft-mp4":
			note, warning = locales.ComposeMovTextNote(), true
		}
		normalNote := func() {
			stableDialogNote(c, note, warning, a.outputNoteVariants("", locales.ComposeMovTextNote())...)
		}
		dialogSection(c, locales.OutputTrackGroup(), nil, func() {
			fields := a.outputFields(c, true)
			ui.Grid(c).ColumnTracks(ui.Fr(1.4), ui.Fr(1), ui.Fr(1)).GapX(em(c, 16)).Children(func() {
				fields[0]()
				fields[1]()
				fields[2]()
			})
		})
		separator(c)
		dialogSection(c, locales.ComposeEncodingGroup(), func() { infoHint(c, encodingTip) }, func() {
			designField(c, locales.ComposeMode(), func() ui.Element {
				// Reserve every mode's label in this frame, plus the normal
				// Lobe Select insets and arrow. A shorter selected label must
				// not shrink the form's intrinsic width and move its footer.
				return idSelect(c, &a.settings.ComposeMode, modes).MinWidth(modeWidth + 48).Label(locales.ComposeMode()).OnChange(a.saveSettings)
			})
			ui.Grid(c).Columns(2).GapX(em(c, 20)).GapY(em(c, 12)).Children(func() {
				designField(c, locales.ComposeEncoder(), func() ui.Element {
					return idSelect(c, &a.settings.ComposeEncoder, encoders).MinWidth(encoderWidth + 48).Label(locales.ComposeEncoder()).Disabled(!hard).OnChange(a.saveSettings)
				})
				designField(c, locales.ComposeQuality(), func() ui.Element {
					return idSelect(c, a.settings.VideoQuality(false), qualities).MinWidth(qualityWidth + 48).Label(locales.ComposeQuality()).Disabled(!hard).OnChange(a.saveSettings)
				})
			})
		})
		if len(potentialIssues) > 0 {
			selected := 0
			if len(issues) > 0 {
				selected = 1
			}
			stableVariants(c, selected, normalNote, func() { a.composeSubtitleActions(c, potentialIssues) })
		} else {
			normalNote()
		}
		separator(c)
		a.outputDestination(c)
	}, func() {
		lobeButton(c, locales.ActionCancel()).OnClick(func() { a.composeOpen = false })
		lobeButton(c, locales.ComposeSample()).Disabled(outputErr != nil).OnClick(func() { a.composeOpen = false; a.startCompose(true) })
		lobePrimaryButton(c, locales.ComposeStart()).Disabled(outputErr != nil).OnClick(func() { a.composeOpen = false; a.startCompose(false) })
	})
}

func (a *NativeApp) outputDestination(c *ui.Context) {
	ui.Column(c).Role(ui.RoleGroup).Label(locales.RecognitionDirectory()).Gap(em(c, 12)).Children(func() {
		ui.Row(c).Wrap().Gap(em(c, controlGap)).AlignItems(ui.Center).Children(func() {
			designHeading(c, locales.RecognitionDirectory(), groupHeadingSize, 2).Grow(1).MinWidth(0)
			lobeCheckbox(c, &a.settings.ComposeAskPath, locales.ComposeAskPath()).OnChange(a.saveSettings)
		})
		folderControls(c, a.settings.OutputDir, locales.RecognitionBesideMedia(), a.busy, a.pickComposeDir, func() { a.settings.OutputDir = ""; a.saveSettings() })
	})
}

// Progress occupies the player's media area, not a status-bar-only indicator.
// Preparation and full decode verification have unknown duration, never a fake %.
func (a *NativeApp) composeProgressView(c *ui.Context) {
	ui.Column(c).Grow(1).Center().Gap(em(c, 16)).Label(locales.A11yComposeProgressArea()).Children(func() {
		title, cancel := locales.ComposeRunning(), locales.ComposeCancel()
		if a.compressRunning {
			title, cancel = locales.CompressRunning(), locales.ActionCancelTask()
		}
		if a.audioExtractRunning {
			title, cancel = locales.AudioExtractRunning(), locales.ActionCancelTask()
		}
		if a.sizeExportRunning {
			title = locales.SizeExportRunning()
		}
		dialogTitle(c, title)
		muted(c, composeStageLabel(a.composeProgress.Stage)).Label(locales.A11yComposeStage())
		lobeProgress(c, a.composeProgress.Fraction).Width(em(c, 400)).Label(locales.A11yComposeProgress())
		if a.composeProgress.Fraction >= 0 {
			ui.Text(c, locales.Percent(100*a.composeProgress.Fraction)).FontSize(em(c, 28)).FontWeight(600).FontFeatures("tnum")
		}
		ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			if a.composeRunning && !a.compressRunning && !a.audioExtractRunning {
				iconButton(c, locales.ComposeBackground(), "arrow-down-to-line").Disabled(a.cancel == nil).OnClick(a.runComposeInBackground)
			}
			lobeButton(c, cancel).Disabled(a.cancel == nil).OnClick(func() {
				if a.cancel != nil {
					a.cancel()
				}
			})
		})
	})
}

// runComposeInBackground releases only the player surface. The same context,
// frozen export options and cancellation handle continue on the worker.
func (a *NativeApp) runComposeInBackground() {
	if !a.composeRunning || a.compressRunning || a.audioExtractRunning || a.cancel == nil {
		return
	}
	a.composeInBackground = true
}

// showComposeProgress is the return path for a video export that continues
// after its player overlay was dismissed.
func (a *NativeApp) showComposeProgress() {
	if a.composeRunning && a.composeInBackground && !a.compressRunning && !a.audioExtractRunning {
		a.composeInBackground = false
	}
}

// composeStageLabel says media.Compose's stage IDs in the app's language.
func composeStageLabel(stage string) string {
	switch stage {
	case media.StageChooseOutput:
		return locales.ComposeStageChooseOutput()
	case media.StagePrepare:
		return locales.ComposeStagePrepare()
	case media.StageVerifyInput:
		return locales.ComposeStageVerifyInput()
	case media.StageAnalyze:
		return locales.ComposeStageAnalyze()
	case media.StageEncode:
		return locales.ComposeStageEncode()
	case media.StageMux:
		return locales.ComposeStageMux()
	case media.StageVerifyOutput:
		return locales.ComposeStageVerifyOutput()
	case media.StageSizePass1:
		return locales.SizeExportPass1()
	case media.StageSizePass2:
		return locales.SizeExportPass2()
	case media.StageSizeQuality:
		return locales.SizeExportQualityCheck()
	}
	return stage
}

func composeFilename(source, extension string, sample bool) string {
	name := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source)) + "-OneSub"
	if sample {
		name += "-preview"
	}
	return name + "." + extension
}

func (a *NativeApp) startCompose(sample bool) {
	a.startVideoExport(sample, false)
}

// Exports freeze inputs and share atomic publication and cancellation.
// Compression and audio extraction bypass the subtitle pipeline.
func (a *NativeApp) startVideoExport(sample, compress bool, sizeOptions ...*media.SizeExportOptions) {
	if a.busy || a.snapshot == nil || a.snapshot.Manifest.MediaPath == "" {
		return
	}
	if !a.commitEdit(true) {
		return
	}
	state, style, mode, aspect := *a.snapshot, a.currentStyle, a.settings.ComposeMode, a.frameAspect
	secondary, outputOptions := a.secondaryStyle, a.settings.SubtitleOutput
	// Composition cannot omit incomplete or broken subtitles. Check before
	// starting a task or opening a file picker, including the sample path.
	if !compress {
		if err := composeSubtitleError(composeSubtitleIssues(state, outputOptions, a.problems.glyphs)); err != nil {
			a.composeOpen = true
			a.showError(locales.ActionCompose(), err.Error())
			return
		}
	}
	language := a.settings.TargetLanguage
	if outputOptions.Normalized().Mode == "source" {
		// Smart routing does not keep the language it detected.
		language = "und"
		if a.settings.RecognitionMode == recognitionManual {
			language = a.settings.Language
		}
	}
	if outputOptions.Normalized().Mode == "bilingual" {
		language = "mul"
	}
	quality, encoder, title := *a.settings.VideoQuality(false), a.settings.ComposeEncoder, locales.ActionCompose()
	var size *media.SizeExportOptions
	if len(sizeOptions) > 0 && sizeOptions[0] != nil {
		frozen := *sizeOptions[0]
		size = &frozen
	}
	audio := compress && size == nil && a.settings.MediaProcessMode == "audio"
	if compress {
		mode, quality, encoder, title = "compress-"+a.settings.CompressionFormat, *a.settings.VideoQuality(true), a.settings.CompressionEncoder, locales.ActionCompress()
	}
	if audio {
		mode, title = "audio-"+a.settings.AudioFormat, locales.MediaExtractAudio()
	}
	if size != nil {
		mode, title = "size-"+a.settings.SizeExport.Format, locales.SizeExportTitle()
	}
	outputDir, askPath := a.settings.OutputDir, a.settings.ComposeAskPath
	a.composeRunning, a.compressRunning = true, compress
	a.audioExtractRunning = audio
	a.sizeExportRunning = size != nil
	a.composeInBackground = false
	a.composeProgress = media.ComposeProgress{Stage: media.StageChooseOutput, Fraction: -1}
	a.pausePlayback()
	module := timingCompose
	if compress {
		module = timingMedia
	}
	a.runTimed(module, false, title, func(ctx context.Context) (func(), error) {
		progress := func(p media.ComposeProgress) {
			a.win.Update(func() { a.composeProgress = p; a.status = composeStageLabel(p.Stage) })
		}
		var document styles.Document
		var err error
		if !compress {
			progress(media.ComposeProgress{Stage: media.StagePrepare, Fraction: -1})
			document, err = a.styledDocument(ctx, state, style, secondary, outputOptions, aspect)
			if err != nil {
				return nil, err
			}
			// The actual selected fonts, including their fallbacks, are resolved
			// by the shared style worker. Cached preview results are insufficient.
			if err = composeSubtitleError(composeSubtitleIssues(state, outputOptions, document.Report.MissingGlyphs)); err != nil {
				return func() {
					a.problems.glyphs = append([]string(nil), document.Report.MissingGlyphs...)
					a.problems.glyphRevision++
					a.composeOpen = true
				}, err
			}
		}
		extension := "mp4"
		if strings.HasSuffix(mode, "mkv") {
			extension = "mkv"
		}
		if audio {
			extension = strings.TrimPrefix(mode, "audio-")
		}
		name := composeFilename(state.Manifest.MediaPath, extension, sample)
		if audio {
			name = strings.TrimSuffix(name, "."+extension) + "-audio." + extension
		} else if size != nil {
			name = strings.TrimSuffix(name, "."+extension) + "-sized." + extension
		} else if compress {
			name = strings.TrimSuffix(name, "."+extension) + "-compressed." + extension
		}
		output, err := uniqueVideoOutputPath(state.Manifest.MediaPath, outputDir, name)
		if err != nil {
			return nil, err
		}
		if askPath {
			resumeTiming := pauseTaskTiming(ctx)
			output, err = a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: title, DefaultPath: output, Filters: []mygo.FileFilter{{Name: strings.ToUpper(extension), Extensions: []string{extension}}}})
			resumeTiming()
			if err != nil || output == "" {
				return nil, err
			}
		}
		if !strings.EqualFold(filepath.Ext(output), "."+extension) {
			output += "." + extension
		}
		progress(media.ComposeProgress{Stage: media.StagePrepare, Fraction: -1})
		subtitleMode := "compress"
		if audio {
			subtitleMode = "audio"
		}
		if size != nil {
			subtitleMode = "size"
		}
		if !compress {
			subtitleMode = "hard"
			if strings.HasPrefix(mode, "soft") {
				subtitleMode = "soft"
			}
		}
		options := media.ComposeOptions{Source: state.Manifest.MediaPath, Destination: output, Mode: subtitleMode, Quality: quality, Encoder: encoder, Sample: sample, Language: language, Revision: state.Revision}
		options.Size = size
		report, err := media.Compose(ctx, a.ffmpeg, a.probe, filepath.Join(a.dataRoot, "cache", "worker"), options, document, progress)
		if err != nil {
			if audio {
				return nil, apperr.Wrap(locales.ErrAudioExport(err.Error()), err)
			}
			if compress {
				return nil, apperr.Wrap(locales.ErrCompress(err.Error()), err)
			}
			return nil, apperr.Wrap(locales.ErrCompose(err.Error()), err)
		}
		reportErr := saveComposeReport(state.Path, report)
		return func() {
			a.lastOutput, a.status = output, locales.StatusExported(filepath.Base(output))
			if reportErr != nil {
				// The validated media is already published. Keep it reachable
				// instead of reporting a failed encode and inviting a rerun.
				a.showError("compose-report", locales.ErrComposeReport(reportErr.Error()))
			} else {
				a.clearError("compose-report")
			}
		}, nil
	})
}

// Automatic exports use the source folder unless explicitly configured. A
// collision chooses a new name; Compose's atomic publish still refuses a race.
func composeOutputPath(source, directory, extension string, sample bool) (string, error) {
	return uniqueVideoOutputPath(source, directory, composeFilename(source, extension, sample))
}

func uniqueVideoOutputPath(source, directory, name string) (string, error) {
	if directory == "" {
		directory = filepath.Dir(source)
	}
	extension := strings.TrimPrefix(filepath.Ext(name), ".")
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	for suffix := 1; ; suffix++ {
		candidate := name
		if suffix > 1 {
			candidate = fmt.Sprintf("%s (%d).%s", stem, suffix, extension)
		}
		path := filepath.Join(directory, candidate)
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return path, nil
		} else if err != nil {
			return "", err
		}
	}
}

func (a *NativeApp) pickComposeDir() {
	a.run(locales.RecognitionChooseFolder(), func(context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.RecognitionChooseFolder(), Directory: true, DefaultPath: a.settings.OutputDir})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return func() { a.settings.OutputDir = paths[0]; a.saveSettings() }, nil
	})
}

// saveComposeReport retains validation evidence inside the recovery project;
// media/output directories contain only the user's requested deliverables.
func saveComposeReport(projectPath string, report media.ComposeReport) error {
	artifacts := filepath.Join(projectPath, "artifacts")
	if err := os.MkdirAll(artifacts, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return subtitle.Publish(filepath.Join(artifacts, "compose-"+uuid.NewString()+".json"), data)
}
