package main

import (
	"context"
	"errors"
	"slices"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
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
	previewList    rowNavigation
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

func (a *NativeApp) speakerModelLink() {
	for _, id := range []string{"speaker-segmentation", "speaker-embedding"} {
		model, _ := models.ByID(id)
		if !model.FilesPresent(a.modelPath(id)) {
			lobeButton(locales.ModelManageTitle()).OnClick(viewAction(func() {
				a.speakers.open = false
				a.openRecognitionModels(id)
			}))
			return
		}
	}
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

func (a *NativeApp) speakersView() {
	f := &a.speakers
	fixedDialog(&f.open, locales.SpeakerTitle(), 620, 0, func() {
		look := studioColors()
		a.speakerSettings(true)
		ui.Row().Style(s.Gap(em(12)), s.Wrap(true)).Children(func() {
			speakerDownloading := a.modelDownloadActive("speaker-segmentation") || a.modelDownloadActive("speaker-embedding")
			a.speakerModelLink()
			lobeButton(locales.SpeakerAnnotate()).Disabled(a.workbenchBusy() || speakerDownloading || a.snapshot == nil || a.snapshot.Manifest.MediaPath == "").OnClick(viewAction(a.analyzeCurrentSpeakers))
		})
		// Both states participate in layout so completion does not move controls.
		variant := 0
		if f.candidate != nil {
			variant = 1
		}
		ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
			ui.Text(locales.SpeakerPreviewLabel()).Style(s.FontSize(em(captionSize)), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0)).IgnoreInput(true)
			stableVariants(variant, func() {
				metaPill(locales.SpeakerSelection(), pillNeutral)
			}, func() {
				metaPill(locales.SpeakerPreview(), pillAccent)
			})
		})
		ui.Column().Style(s.Background(look.well), s.Radius(em(10)), s.Padding(em(4)), s.Overflow(s.Clip)).Children(func() {
			if len(f.preview) == 0 {
				ui.Column().Style(s.Height(em(110)), s.MinHeight(em(110)), s.Align(s.Center), s.Justify(s.Center), s.Gap(em(6)), s.Padding(em(12))).Children(func() {
					muted(locales.SpeakerPreviewEmpty()).Style(s.FontSize(em(captionSize)), s.TextAlign(s.Center))
				})
				return
			}
			f.previewList.list(len(f.preview), func(index int) {
				cue := f.preview[index]
				ui.Row().Style(s.Gap(em(8)), s.Padding(em(4), em(8))).Children(func() {
					ui.Text(stamp(float64(cue.StartMs)/1000)).Style(s.FontFeatures("tnum"), s.FontSize(em(captionSize)), s.NoShrink(true))
					if sp := speakerText(cue, f.candidate); sp != "" {
						metaPill(sp, pillNeutral)
					}
					ui.Text(subtitle.SourceText(cue)).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1)).Tooltip(subtitle.SourceText(cue))
				})
			}).Style(s.Height(em(110)), s.MinHeight(em(110)), s.Padding(0, scrollbarLane(), 0, 0)).Label(locales.SpeakerTitle())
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
		ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(em(20))).Children(func() {
			designField(locales.SpeakerAssign(), func() ui.Element {
				return idSelect(&f.selected, options).Disabled(a.workbenchBusy()).Label(locales.SpeakerTitle()).OnChange(viewAction(func() {
					if state != nil {
						f.name = state.Names[f.selected]
					}
				}))
			})
			designField(locales.SpeakerName(), func() ui.Element {
				return lobeTextInput(&f.name).Label(locales.SpeakerName()).Disabled(a.workbenchBusy())
			})
		})
		ui.Row().Style(s.Gap(em(12)), s.Wrap(true)).Children(func() {
			lobeButton(locales.SpeakerAssign()).Disabled(a.workbenchBusy() || len(f.ids) == 0 || state == nil).OnClick(viewAction(func() {
				a.speakerChange(func() (int64, error) {
					return a.store.SetSpeakers(uuid.NewString(), a.snapshot.Revision, f.ids, f.selected, a.subtitleTab == 0)
				})
			}))
			lobeButton(locales.SpeakerRename()).Disabled(a.workbenchBusy() || f.selected == "" || f.name == "").OnClick(viewAction(func() {
				a.speakerChange(func() (int64, error) {
					return a.store.RenameSpeaker(uuid.NewString(), a.snapshot.Revision, f.selected, f.name)
				})
			}))
			lobeButton(locales.SpeakerAdd()).Disabled(a.workbenchBusy() || f.name == "" || a.snapshot == nil).OnClick(viewAction(func() {
				a.speakerChange(func() (int64, error) { return a.store.AddSpeaker(uuid.NewString(), a.snapshot.Revision, f.name) })
			}))
		})
	}, func() {
		ui.Spacer()
		stylePrimaryDisabled(lobePrimaryButton(locales.SpeakerApply()), a.workbenchBusy() || f.candidate == nil).OnClick(viewAction(func() {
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
		}))
	})
}

func (a *NativeApp) speakerSettings(manualAnalysis bool) {
	// In the speakers dialog the row is wide: the switch leads its label.
	// In the narrow side panel the label and switch share a short row.
	if manualAnalysis {
		inlineSwitch(&a.settings.Diarize, locales.SpeakerAnnotate()).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings))
	} else {
		preferenceSwitch(&a.settings.Diarize, locales.SpeakerAnnotate()).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings))
	}
	if !manualAnalysis && !a.settings.Diarize {
		return
	}
	ui.Column().Style(s.MinWidth(0), s.Gap(em(4))).Children(func() {
		ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
			ui.Text(locales.SpeakerCountLabel()).Style(s.FontSize(em(captionSize)), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0)).IgnoreInput(true)
			metaPill(locales.SpeakerAutoZeroTag(), pillNeutral).Tooltip(locales.SpeakerCount())
		})
		lobeNumberInput(&a.settings.SpeakerCount, 0, 100, 1, a.workbenchBusy(), a.saveSettings).Label(locales.SpeakerCount())
	})
}
