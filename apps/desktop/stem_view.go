package main

import (
	"context"
	"path/filepath"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func stemModels(includeDemucs bool) []option {
	choices := []option{}
	for _, m := range models.Catalog() {
		if m.Kind == "separation" && (includeDemucs || m.ID != models.Demucs) {
			choices = append(choices, option{m.ID, m.Label})
		}
	}
	return choices
}

func (a *NativeApp) stemRecognitionControls() {
	parameterGroup(locales.ModelKindDemucs(), func() {
		toolIcon(locales.ModelManage(), "settings").OnClick(viewAction(func() { a.modelSelection = a.settings.VocalModel; a.modelOpen = true }))
	}, func() {
		preferenceSwitch(&a.settings.VocalSeparation, locales.SettingsVocalSeparation()).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings))
		designField(locales.StemModel(), func() ui.Element {
			return idSelect(&a.settings.VocalModel, stemModels(true)).Label(locales.StemModel()).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings))
		})
		if a.settings.VocalModel == models.Demucs {
			muted(locales.ModelSummaryDemucs()).Style(s.FontSize(em(captionSize)), s.Wrap(true))
			return
		}
		parameterGrid(165, 2, a.stemDeviceField, a.stemQualityField)
		preferenceSwitch(&a.settings.StemDereverb, locales.StemDereverb()).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings))
		muted(locales.StemSizeHint()).Style(s.FontSize(em(captionSize)), s.Wrap(true))
	})
}

func (a *NativeApp) stemDeviceField() {
	designField(locales.StemDevice(), func() ui.Element {
		return idSelect(&a.settings.StemDevice, []option{{"cpu", "CPU · 149 MB"}, {"cuda", "CUDA 12.8 · 2.79 GB"}}).Label(locales.StemDevice()).OnChange(viewAction(a.saveSettings))
	})
}

func (a *NativeApp) stemQualityField() {
	designField(locales.StemQuality(), func() ui.Element {
		return idSelect(&a.settings.StemQuality, []option{{"default", locales.StemDefault()}, {"medium", locales.StemMedium()}, {"high", locales.StemHigh()}, {"highest", locales.StemHighest()}}).Label(locales.StemQuality()).OnChange(viewAction(a.saveSettings))
	})
}

func (a *NativeApp) stemExportFields() {
	ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(em(20)), s.GapY(em(12))).Children(func() {
		designField(locales.StemModel(), func() ui.Element {
			return idSelect(&a.settings.StemModel, stemModels(false)).Label(locales.StemModel()).Tooltip(locales.StemSizeHint()).OnChange(viewAction(a.saveSettings))
		})
		a.stemDeviceField()
		a.stemQualityField()
		ui.Column().Style(s.Justify(s.End)).Children(func() {
			preferenceSwitch(&a.settings.StemDereverb, locales.StemDereverb()).OnChange(viewAction(a.saveSettings))
		})
	})
}

func (a *NativeApp) startStemExport() {
	if a.composeSlotBusy() || a.snapshot == nil || a.snapshot.Manifest.MediaPath == "" || !a.commitEdit(true) {
		return
	}
	a.compressOpen = false
	source, t, prefs := a.snapshot.Manifest.MediaPath, a.toolset(), a.recognitionPreferences()
	opts := stemOptions{Model: prefs.StemModel, Output: prefs.StemOutput, Quality: prefs.StemQuality, Device: prefs.StemDevice, Dereverb: prefs.StemDereverb}
	a.composeScope = composeScopeWorkbench
	a.composeRunning, a.compressRunning, a.stemRunning, a.composeInBackground = true, true, true, false
	a.composeProgress = media.ComposeProgress{Stage: media.StageChooseOutput, Fraction: -1}
	a.pausePlayback()
	a.runCompose(timingMedia, locales.StemExport(), func(ctx context.Context) (func(), error) {
		dir := prefs.OutputDir
		if prefs.ComposeAskPath {
			if dir == "" {
				dir = filepath.Dir(source)
			}
			resume := pauseTaskTiming(ctx)
			paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.RecognitionChooseFolder(), Directory: true, DefaultPath: dir})
			resume()
			if err != nil {
				return nil, err
			}
			if len(paths) == 0 {
				return nil, context.Canceled
			}
			dir = paths[0]
		}
		paths, err := t.exportStems(ctx, prefs, source, dir, opts, func(p recognitionStep) {
			stage, fraction := recognitionStepLabel(p), float64(-1)
			if p.Total > 0 {
				fraction = float64(p.Done) / float64(p.Total)
				stage = recognitionStepLabel(recognitionStep{Stage: p.Stage})
			}
			a.update(func() {
				a.composeProgress = media.ComposeProgress{Stage: stage, Fraction: fraction}
				a.status = stage
			})
		})
		if err != nil {
			return nil, err
		}
		return func() {
			a.lastOutput = paths["vocals"]
			a.status = locales.StatusExported(filepath.Base(filepath.Dir(a.lastOutput)))
		}, nil
	})
}
