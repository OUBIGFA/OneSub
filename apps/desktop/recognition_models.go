package main

import (
	"slices"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Refresh on startup and model-management changes, not on every UI frame.
// File presence lists a model; Verify still authorizes its use for inference.
func (a *NativeApp) refreshDownloadedAsrModels() {
	// Speech models download through the same path; their files change too.
	a.speechModels = localSpeechModels(a.dataRoot)
	a.downloadedAsr = make([]option, 0)
	for _, model := range models.Catalog() {
		if model.Kind == "asr" && model.FilesPresent(a.modelPath(model.ID)) {
			a.downloadedAsr = append(a.downloadedAsr, option{model.ID, model.Label})
		}
	}
	a.recheckError()
}

func (a *NativeApp) downloadedAsrModels() []option {
	if a.downloadedAsr == nil {
		a.refreshDownloadedAsrModels()
	}
	return a.downloadedAsr
}

func (a *NativeApp) asrDownloaded(id string) bool {
	return slices.ContainsFunc(a.downloadedAsrModels(), func(model option) bool { return model.ID == id })
}

func (a *NativeApp) selectedAsrDownloaded() bool { return a.asrDownloaded(a.settings.AsrModel) }

// Keep the complete catalog in the Lobe selector, with missing models disabled.
// Their separate download manager remains available without changing selection.
func (a *NativeApp) settingsAsrSelect() ui.Element {
	items := []pickerOption{}
	for _, model := range models.Catalog() {
		if model.Kind == "asr" {
			items = append(items, pickerOption{Value: model.ID, Label: model.Label, Disabled: !a.asrDownloaded(model.ID)})
		}
	}
	return optionPicker(&a.settings.AsrModel, pickerOptions{
		Options: items, Disabled: a.busy, Placeholder: a.settings.AsrModel,
		RenderLabel: func(option pickerOption, inMenu bool) {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(8)), s.Align(s.Center)).Children(func() {
				elidedText(option.Label).Style(s.Grow(1))
				if inMenu && option.Disabled {
					muted(locales.ModelNotDownloaded()).Style(s.FontSize(em(captionSize)), s.NoWrap(true), s.NoShrink(true))
				}
			})
		},
	}).Style(s.MinWidth(0)).OnChange(viewAction(a.asrModelChanged))
}
