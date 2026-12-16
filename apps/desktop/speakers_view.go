package main

import (
	"context"
	"errors"
	"slices"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

type speakerUI struct {
	open           bool
	selected, name string
	candidate      *subtitle.SpeakerState
	project        string
	revision       int64
	ids            []string
	preview        []subtitle.Cue
	previewList    ui.ListState
}

func speakerText(cue subtitle.Cue, state *subtitle.SpeakerState) string {
	if cue.Speaker == nil {
		return ""
	}
	label := subtitle.SpeakerLabel(cue, state)
	if label == "" {
		label = locales.SpeakerUnknown()
		if cue.Speaker.Status == "mixed" || cue.Speaker.Status == "overlap" {
			label = locales.SpeakerMixed()
		}
	}
	if cue.Speaker.Review {
		label += " · " + locales.SpeakerReview()
	}
	return label
}

func (a *NativeApp) openSpeakers() {
	if a.workbenchBusy() || a.snapshot == nil || !a.commitEdit(true) {
		return
	}
	if a.speakers.project != a.snapshot.Manifest.ID {
		a.speakers.candidate = nil
		a.speakers.preview = nil
		a.speakers.selected = ""
		a.speakers.name = ""
	}
	a.speakers.selected, a.speakers.name = "", ""
	a.speakers.open = true
	a.speakers.ids = a.checkedRetranslationIDs()
	if len(a.speakers.ids) == 0 && a.selected >= 0 && a.selected < len(a.activeDocument().Cues) {
		a.speakers.ids = []string{a.activeDocument().Cues[a.selected].ID}
	}
	if a.selected >= 0 && a.selected < len(a.activeDocument().Cues) {
		cue := a.activeDocument().Cues[a.selected]
		if cue.Speaker != nil && len(cue.Speaker.IDs) == 1 {
			a.speakers.selected = cue.Speaker.IDs[0]
			if a.snapshot.Document.Speakers != nil {
				a.speakers.name = a.snapshot.Document.Speakers.Names[a.speakers.selected]
			}
		}
	}

	a.speakers.project = a.snapshot.Manifest.ID
}

func (a *NativeApp) speakerChange(change func() (int64, error)) {
	if a.store == nil || a.workbenchBusy() || !a.commitEdit(true) {
		return
	}
	if _, err := change(); err != nil {
		a.showError("speakers", err.Error())
		return
	}
	state, err := a.store.Snapshot()
	if err != nil {
		a.showError("speakers", err.Error())
		return
	}
	a.clearError("speakers")
	a.setSnapshot(state)
	a.loadDraft()
}

func (a *NativeApp) analyzeCurrentSpeakers() {
	if a.snapshot == nil || a.snapshot.Manifest.MediaPath == "" || !a.commitEdit(true) {
		return
	}
	prefs := a.recognitionPreferences()
	source := a.snapshot.Manifest.MediaPath
	revision := a.snapshot.Revision
	projectID := a.snapshot.Manifest.ID
	t := a.toolset()
	a.run(locales.SpeakerAnnotate(), func(ctx context.Context) (func(), error) {
		state, err := t.analyzeSpeakers(ctx, prefs, source, "", func(recognitionStep) {})
		if err != nil {
			return nil, err
		}
		return func() {
			a.speakers.candidate = state
			a.speakers.project = projectID
			a.speakers.revision = revision
			a.speakers.preview = subtitle.AttachSpeakers(a.activeDocument(), state).Cues
		}, nil
	})
}

func (a *NativeApp) downloadSpeakerModels() {
	for _, id := range []string{"speaker-segmentation", "speaker-embedding"} {
		model, err := models.ByID(id)
		if err != nil {
			a.showError("model-download:"+id, err.Error())
			continue
		}
		if model.FilesPresent(a.modelPath(id)) {
			continue
		}
		a.downloadModel(model)
	}
}

func (a *NativeApp) speakersView(c *ui.Context) {
	f := &a.speakers
	fixedDialog(c, &f.open, locales.SpeakerTitle(), 620, 0, func() {
		look := studioColors(c)
		a.speakerSettings(c, true)
		ui.Row(c).Gap(em(c, 12)).Wrap().Children(func() {
			speakerDownloading := a.modelDownloadActive("speaker-segmentation") || a.modelDownloadActive("speaker-embedding")
			lobeButton(c, locales.SpeakerDownload()).Disabled(speakerDownloading).OnClick(a.downloadSpeakerModels)
			lobeButton(c, locales.SpeakerAnnotate()).Disabled(a.workbenchBusy() || speakerDownloading || a.snapshot == nil || a.snapshot.Manifest.MediaPath == "").OnClick(a.analyzeCurrentSpeakers)
		})
		// Both states participate in layout so completion does not move controls.
		variant := 0
		if f.candidate != nil {
			variant = 1
		}
		ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.SpeakerPreviewLabel()).FontSize(em(c, captionSize)).FontWeight(500).TextColor(c.Theme().TextMuted).IgnoreInput(true).Grow(1).MinWidth(0)
			stableVariants(c, variant, func() {
				metaPill(c, locales.SpeakerSelection(), pillNeutral)
			}, func() {
				metaPill(c, locales.SpeakerPreview(), pillAccent)
			})
		})
		ui.Column(c).Background(look.well).Radius(em(c, 10)).Padding(em(c, 4)).Clip().Children(func() {
			if len(f.preview) == 0 {
				ui.Column(c).Height(em(c, 110)).MinHeight(em(c, 110)).Center().Gap(em(c, 6)).Padding(em(c, 12)).Children(func() {
					muted(c, locales.SpeakerPreviewEmpty()).FontSize(em(c, captionSize)).TextAlign(ui.Center)
				})
				return
			}
			ui.List(c, &f.previewList, len(f.preview), func(index int) {
				cue := f.preview[index]
				ui.Row(c).Gap(em(c, 8)).Padding(em(c, 4), em(c, 8)).Children(func() {
					ui.Text(c, stamp(float64(cue.StartMs)/1000)).FontFeatures("tnum").FontSize(em(c, captionSize)).Shrink(0)
					if sp := speakerText(cue, f.candidate); sp != "" {
						metaPill(c, sp, pillNeutral)
					}
					ui.Text(c, subtitle.SourceText(cue)).SingleLine().MinWidth(0).Grow(1).Tooltip(subtitle.SourceText(cue))
				})
			}).Height(em(c, 110)).MinHeight(em(c, 110)).Padding(0, scrollbarLane(c), 0, 0).Label(locales.SpeakerTitle())
		})
		options := []option{{"", locales.SpeakerUnknown()}}
		var state *subtitle.SpeakerState
		if a.snapshot != nil {
			state = a.snapshot.Document.Speakers
		}
		if state != nil {
			ids := []string{}
			for id := range state.Names {
				ids = append(ids, id)
			}
			slices.Sort(ids)
			for _, id := range ids {
				options = append(options, option{id, state.Names[id]})
			}
		}
		ui.Grid(c).Columns(2).GapX(em(c, 20)).Children(func() {
			designField(c, locales.SpeakerAssign(), func() ui.Element {
				return idSelect(c, &f.selected, options).Disabled(a.workbenchBusy()).Label(locales.SpeakerTitle()).OnChange(func() {
					if state != nil {
						f.name = state.Names[f.selected]
					}
				})
			})
			designField(c, locales.SpeakerName(), func() ui.Element {
				return lobeTextInput(c, &f.name).Label(locales.SpeakerName()).Disabled(a.workbenchBusy())
			})
		})
		ui.Row(c).Gap(em(c, 12)).Wrap().Children(func() {
			lobeButton(c, locales.SpeakerAssign()).Disabled(a.workbenchBusy() || len(f.ids) == 0 || state == nil).OnClick(func() {
				a.speakerChange(func() (int64, error) {
					return a.store.SetSpeakers(uuid.NewString(), a.snapshot.Revision, f.ids, f.selected, a.subtitleTab == 0)
				})
			})
			lobeButton(c, locales.SpeakerRename()).Disabled(a.workbenchBusy() || f.selected == "" || f.name == "").OnClick(func() {
				a.speakerChange(func() (int64, error) {
					return a.store.RenameSpeaker(uuid.NewString(), a.snapshot.Revision, f.selected, f.name)
				})
			})
			lobeButton(c, locales.SpeakerAdd()).Disabled(a.workbenchBusy() || f.name == "" || a.snapshot == nil).OnClick(func() {
				a.speakerChange(func() (int64, error) { return a.store.AddSpeaker(uuid.NewString(), a.snapshot.Revision, f.name) })
			})
		})
	}, func() {
		ui.Spacer(c)
		stylePrimaryDisabled(c, lobePrimaryButton(c, locales.SpeakerApply()), a.workbenchBusy() || f.candidate == nil).OnClick(func() {
			a.speakerChange(func() (int64, error) {
				if a.snapshot.Manifest.ID != f.project {
					return 0, errors.New(locales.TranslationResumeStale())
				}
				revision, err := a.store.ApplySpeakers(uuid.NewString(), f.revision, f.candidate)
				if err == nil {
					f.candidate = nil
					f.preview = nil
				}
				return revision, err
			})
		})
	})
}

func (a *NativeApp) speakerSettings(c *ui.Context, manualAnalysis bool) {
	// In the speakers dialog the row is wide: the switch leads its label.
	// In the narrow side panel the label and switch share a short row.
	if manualAnalysis {
		inlineSwitch(c, &a.settings.Diarize, locales.SpeakerAnnotate()).Disabled(a.workbenchBusy()).OnChange(a.saveSettings)
	} else {
		preferenceSwitch(c, &a.settings.Diarize, locales.SpeakerAnnotate()).Disabled(a.workbenchBusy()).OnChange(a.saveSettings)
	}
	if !manualAnalysis && !a.settings.Diarize {
		return
	}
	ui.Column(c).MinWidth(0).Gap(em(c, 4)).Children(func() {
		ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.SpeakerCountLabel()).FontSize(em(c, captionSize)).FontWeight(500).TextColor(c.Theme().TextMuted).IgnoreInput(true).Grow(1).MinWidth(0)
			metaPill(c, locales.SpeakerAutoZeroTag(), pillNeutral).Tooltip(locales.SpeakerCount())
		})
		lobeNumberInput(c, &a.settings.SpeakerCount, 0, 100, 1, a.workbenchBusy(), a.saveSettings).Label(locales.SpeakerCount())
	})
}
