package main

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/native/action"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

const (
	correctionPromptMinHeight   = 64
	correctionPromptMaxHeight   = 420
	correctionPromptAutoMinRows = 3
	correctionPromptAutoMaxRows = 10
)

// The combined action has its own fixed band above the two workflow tabs.
// Only the three main columns resize; this band follows its content height.
func (a *NativeApp) workflowColumn() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Label(locales.A11yWorkflowColumn()).Children(func() {
		ui.Column().Style(s.NoShrink(true), s.Padding(em(16), em(panelPad), em(8), em(panelPad)), s.Background(studioColors().panel)).Children(func() {
			label := a.processingLabel()
			disabled := a.workbenchBusy() || a.snapshot == nil || a.snapshot.Manifest.MediaPath == ""
			reason := locales.HintNeedsMedia()
			if a.workbenchBusy() {
				reason = locales.HintBusy()
			}
			stylePrimaryDisabled(lobePrimaryButton("").Label(label).Style(s.MinHeight(em(44)), s.Padding(em(12), em(16)), s.Justify(s.Center)), disabled).
				Tooltip(actionTooltip(label, reason, disabled)).
				OnClick(viewAction(a.processMedia)).Children(func() {
				icon("languages").Style(s.NoShrink(true))
				ui.Text(label).Style(s.MinWidth(0), s.TextAlign(s.Center))
			})
		})
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() { a.workflowPanel() })
	})
}

// The command band stays visible while the full-height inspector scrolls.
// Decoding and scheduling remain expanded below their common options.
func (a *NativeApp) workflowPanel() {
	panel := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Label(locales.WorkflowTitle())
	panel.Children(func() {
		panelTabs(&a.workflowTab, locales.WorkflowRecognize(), locales.WorkflowTranslate()).Label(locales.WorkflowTitle()).OnChange(viewAction(func() { a.workflowScroll.ScrollTo(0, 0) }))
		ui.Column().Style(s.Padding(em(8), em(panelPad), em(16), em(panelPad)), s.Gap(em(12)), s.NoShrink(true), s.Background(studioColors().panel)).Children(func() {
			if a.workflowTab == 0 {
				segmentedFill(&a.recognitionMode, locales.RecognitionCurrentFile(), locales.RecognitionFileQueue()).Label(locales.RecognitionTarget())
				hasMedia := a.snapshot != nil && a.snapshot.Manifest.MediaPath != ""
				manualUnavailable := a.settings.RecognitionMode == recognitionManual && !a.selectedAsrDownloaded()
				if a.recognitionMode == 1 {
					disabled := a.workbenchBusy() || a.pendingBatchCount() == 0 || manualUnavailable
					reason := locales.HintNeedsQueue()
					if a.workbenchBusy() {
						reason = locales.HintBusy()
					} else if manualUnavailable {
						reason = locales.HintNeedsModel()
					}
					label := locales.BatchStart()
					translateLabel := locales.BatchStartTranslate()
					if queueContinues(a.batchItems) {
						label = locales.BatchContinue()
						translateLabel = locales.BatchContinueTranslate()
					}
					// Failed or stopped translations of recognized files continue
					// here too, even when every file is recognized.
					translateDisabled := disabled
					if a.pendingBatchCount() == 0 && a.linkedTranslationsContinue() {
						translateLabel, translateDisabled = locales.BatchContinueTranslate(), a.workbenchBusy()
					}
					ui.Column().Style(s.Gap(em(8))).Children(func() {
						startButton(label, "audio-lines", disabled, a.startBatchRecognition).
							Tooltip(actionTooltip(label, reason, disabled))
						startButton(translateLabel, "languages", translateDisabled, a.startBatchRecognitionWithTranslation).
							Tooltip(actionTooltip(translateLabel, reason, translateDisabled))
					})
				} else {
					disabled := a.workbenchBusy() || !hasMedia || manualUnavailable
					reason := locales.HintNeedsMedia()
					if a.workbenchBusy() {
						reason = locales.HintBusy()
					} else if manualUnavailable {
						reason = locales.HintNeedsModel()
					}
					startButton(locales.WorkflowStartRecognize(), "audio-lines", disabled, a.recognize).
						Tooltip(actionTooltip(locales.WorkflowStartRecognize(), reason, disabled))
				}
			} else {
				segmentedFill(&a.translationMode, locales.RecognitionCurrentFile(), locales.RecognitionFileQueue()).Label(locales.TranslationTargetMode())
				if a.translationMode == 1 {
					disabled := a.workbenchBusy() || a.pendingTranslationCount() == 0
					reason := locales.HintNeedsSubtitleQueue()
					if a.workbenchBusy() {
						reason = locales.HintBusy()
					}
					label := locales.TranslationQueueStart()
					if queueContinues(a.translationItems) {
						label = locales.TranslationQueueContinue()
					}
					startButton(label, "languages", disabled, a.startBatchTranslation).
						Tooltip(actionTooltip(label, reason, disabled))
				} else {
					hasCues := a.snapshot != nil && len(a.snapshot.Document.Cues) > 0
					label := a.translationActionLabel()
					disabled := a.workbenchBusy() || !hasCues
					reason := locales.HintNeedsSubtitles()
					if a.workbenchBusy() {
						reason = locales.HintBusy()
					}
					startButton(label, "languages", disabled, a.translate).
						Tooltip(actionTooltip(label, reason, disabled))
				}
			}
		})
		separator()
		// Queue settings live on Current file. Give the queue the remaining
		// viewport directly so only its list scrolls, not another inspector.
		if a.workflowTab == 0 && a.recognitionMode == 1 {
			a.batchRecognitionView()
			return
		}
		if a.workflowTab == 1 && a.translationMode == 1 {
			a.translationQueueView()
			return
		}
		ui.ScrollView().Key(a.workflowTab).Style(s.Grow(1), s.MinHeight(0)).TrackScroll(a.workflowScroll.raw()).Children(func() {
			ui.Column().Style(s.Padding(em(20), em(panelPad), em(32), em(panelPad)), s.Gap(em(20))).Children(func() {
				if a.workflowTab == 0 {
					a.recognizeTab()
				} else {
					a.translateTab()
				}
			})
		})
	})
	panel.OnFileDrop(func(paths []string) {
		defer refreshView()
		if len(paths) > 0 {
			a.acceptFiles(paths)
		}
	})
}

// The whole-file action always starts a new task. Keep it visibly distinct
// from Continue processing, which retains completed answers after interruption.
func (a *NativeApp) translationActionLabel() string {
	if a.snapshot != nil {
		for _, cue := range a.snapshot.Document.Cues {
			if cue.Translated {
				return locales.WorkflowRetranslate()
			}
		}
	}
	if a.translationLive != nil && len(a.translationLive.texts) > 0 {
		return locales.WorkflowRetranslate()
	}
	return locales.WorkflowStartTranslate()
}

func (a *NativeApp) recognizeTab() {
	hint := ""
	if a.snapshot == nil || a.snapshot.Manifest.MediaPath == "" {
		hint = locales.WorkflowNeedsVideo()
	} else if !a.workbenchBusy() && a.settings.Processing != nil && a.settings.Processing.Stage == "recognize" {
		hint = locales.RecognitionRestartNote()
	}
	if hint != "" {
		ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
			icon("info").Style(s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			muted(hint).Style(s.FontSize(em(captionSize)), s.Grow(1), s.MinWidth(0))
		})
	}
	routed := a.settings.RecognitionMode != recognitionManual
	parameterGroup(locales.WorkflowRecognitionSettings(), func() {
		// Smart routing's models are set by language; a chosen model in the
		// models page.
		page := 1
		if routed {
			page = 5
		}
		toolIcon(locales.WorkflowModels(), "settings").OnClick(viewAction(func() { a.settingsOpen, a.settingsTab = true, page }))
	}, func() {
		designField(locales.RecognitionMode(), func() ui.Element {
			return idSelect(&a.settings.RecognitionMode, []option{{recognitionRouted, locales.RecognitionModeRouted()}, {recognitionManual, locales.RecognitionModeManual()}}).Label(locales.RecognitionMode()).Disabled(a.workbenchBusy()).OnChange(viewAction(func() {
				// A chosen model keeps only a language it recognizes.
				a.asrModelChanged()
			}))
		})
		if routed {
			return
		}
		parameterGrid(210, 2, func() {
			designField(locales.WorkflowRecognitionModel(), func() ui.Element {
				// Management retains the full catalog; recognition lists only
				// complete local model files and never exposes a missing choice.
				options := a.downloadedAsrModels()
				placeholder := locales.RecognitionChooseDownloadedModel()
				if len(options) == 0 {
					placeholder = locales.RecognitionNoDownloadedModel()
				}
				chosen := a.settings.AsrModel
				return idSelect(&chosen, options, placeholder).Label(locales.WorkflowRecognitionModel()).Disabled(a.workbenchBusy() || len(options) == 0).OnChange(viewAction(func() {
					a.settings.AsrModel = chosen
					a.asrModelChanged()
				}))
			})
		}, func() {
			designField(locales.SettingsSourceLanguage(), func() ui.Element {
				return languageSelect(&a.settings.Language, modelLanguages(a.settings.AsrModel), a.workbenchBusy() || !a.selectedAsrDownloaded()).Label(locales.SettingsSourceLanguage()).OnChange(viewAction(a.sourceLanguageChanged))
			})
		})
		if len(a.downloadedAsrModels()) == 0 {
			lobeButton(locales.WorkflowOpenModels()).Disabled(a.workbenchBusy()).OnClick(viewAction(func() { a.settingsOpen, a.settingsTab = true, 1 }))
		}
	})
	if routed || cohereSelected(a.settings.AsrModel) {
		a.maybeAutoExpandCohereSettings()
		separator()
		collapsibleParameterGroup("cohere-settings", locales.CohereTitle(), a.cohereSettingsOpen(), func(open bool) {
			chosen := open
			a.settings.CohereSettingsExpanded = &chosen
			a.saveSettings()
		}, func() {
			designField(locales.CohereMode(), func() ui.Element {
				return idSelect(&a.settings.CohereMode, []option{{"verbatim", locales.CohereVerbatim()}, {"clean", locales.CohereClean()}}).Label(locales.CohereMode()).Tooltip(locales.CohereModeHint()).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings))
			})
			designField(locales.SettingsBackend(), func() ui.Element {
				return idSelect(&a.settings.CohereBackend, []option{{"auto", locales.BackendAuto()}, {"cpu", "CPU"}, {"vulkan", "Vulkan"}, {"cuda", "CUDA"}}).Label(locales.SettingsBackend()).Disabled(a.workbenchBusy()).OnChange(viewAction(func() {
					a.saveSettings()
					if a.settings.CohereBackend == "cuda" {
						a.refreshCohereCUDA()
					}
				}))
			})
			if a.settings.CohereBackend == "cuda" {
				a.cohereCUDAView()
			}
			ui.Row().Style(s.MinHeight(em(36)), s.Gap(em(fieldGap)), s.Align(s.Center)).Children(func() {
				var caption ui.Element
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(4)), s.Align(s.Center)).Children(func() {
					caption = ui.Text(locales.CohereRealign()).Style(s.MinWidth(0))
					infoHint(locales.CohereRealignHint())
				})
				switchControl(&a.settings.CohereRealign).LabelledBy(caption).Tooltip(locales.CohereRealignHint()).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings)).Style(s.NoShrink(true))
			})
		})
	}
	separator()
	parameterGroup(locales.WorkflowOutput(), nil, func() {
		designField(locales.ExportFormat(), func() ui.Element {
			return idSelect(&a.settings.RecognitionFormat, []option{{"srt", "SRT"}, {"vtt", "VTT"}, {"ass", "ASS"}}).Label(locales.ExportFormat()).OnChange(viewAction(a.saveSettings))
		})
		folderField(a.settings.RecognitionDir, locales.RecognitionBesideMedia(), a.workbenchBusy(), a.pickRecognitionDir, func() { a.settings.RecognitionDir = ""; a.saveSettings() })
		preferenceSwitch(&a.settings.ShowSpeakers, locales.SpeakerShow()).OnChange(viewAction(a.saveSettings))
	})
	separator()
	parameterGroup(locales.SpeakerTitle(), nil, func() {
		a.speakerSettings(false)
		if a.settings.Diarize {
			speakerDownloading := a.modelDownloadActive("speaker-segmentation") || a.modelDownloadActive("speaker-embedding")
			lobeButton(locales.SpeakerDownload()).Disabled(speakerDownloading).OnClick(viewAction(a.downloadSpeakerModels))
		}
	})
	// Correction and text cleanup change the recognized text after the
	// output and speaker choices that decide what is recognized.
	separator()
	a.recognitionCorrectionGroup()
	separator()
	a.textCleanupGroup()
	// Backend, chunks and tokens are OneSub's options; a sherpa-onnx model
	// runs on the CPU in inputs of its own length. Smart routing may choose
	// either, so they stay on.
	onesubModel := true
	if model, err := models.ByID(a.settings.AsrModel); err == nil && !routed {
		onesubModel = model.OneSub()
	}
	if onesubModel {
		separator()
		parameterGroup(locales.WorkflowRecognitionAdvanced(), nil, func() {
			parameterGrid(170, 3, func() {
				designField(locales.SettingsBackend(), func() ui.Element {
					return idSelect(&a.settings.Backend, []option{{"auto", locales.BackendAuto()}, {"gpu", "GPU"}, {"cpu", "CPU"}}).Label(locales.SettingsBackend()).OnChange(viewAction(a.saveSettings))
				})
			}, func() {
				designField(locales.SettingsChunk(), func() ui.Element {
					var input ui.Element
					ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
						input = lobeNumberInput(&a.settings.ChunkSeconds, 30, 180, 1, false, a.saveSettings).Label(locales.SettingsChunk())
						muted(locales.UnitSeconds())
					})
					return input
				})
			}, func() {
				designField(locales.SettingsMaxTokens(), func() ui.Element {
					return lobeNumberInput(&a.settings.MaxTokens, 1, 32768, 1, false, a.saveSettings).Label(locales.SettingsMaxTokens())
				})
			})
		})
	}
}

func folderField(dir, fallback string, busy bool, choose, reset func()) {
	designField(locales.RecognitionDirectory(), func() ui.Element {
		folderControls(dir, fallback, busy, choose, reset)
		return ui.Element{}
	})
}

func folderControls(dir, fallback string, busy bool, choose, reset func()) {
	pathRow(dir, fallback, busy, true, choose, reset)
}

// pathRow is the one destination control: a recessed row whose primary
// text is the folder in use (or the default it falls back to), with its
// commands at the end. Compact rows, as in a side panel, use icon commands
// with their names in tooltips; dialogs show the names.
func pathRow(dir, fallback string, busy, compact bool, choose, reset func()) ui.Element {
	look := studioColors()

	text := fallback
	if dir != "" {
		text = dir
	}
	return ui.Row().Style(s.MinWidth(0), s.MinHeight(em(40)), s.Gap(em(8)), s.Padding(em(4), em(4), em(4), em(12)), s.Radius(em(8)), s.Background(look.well), s.Align(s.Center)).Role(ui.RoleGroup).Label(locales.RecognitionDirectory()).Children(func() {
		icon("folder").Style(s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		elidedText(text).Style(s.Grow(1), s.MinWidth(0))
		if compact {
			toolIcon(locales.RecognitionResetFolder(), "rotate-cw").Style(s.Width(em(30)), s.Height(em(30))).Disabled(busy || dir == "").OnClick(viewAction(reset))
			toolIcon(locales.RecognitionChooseFolder(), "folder-open").Style(s.Width(em(30)), s.Height(em(30))).Disabled(busy).OnClick(viewAction(choose))
			return
		}
		lobeQuietButton(locales.RecognitionResetFolder()).Style(s.MinHeight(em(30)), s.Height(em(30)), s.Padding(0, em(10)), s.NoShrink(true)).Disabled(busy || dir == "").OnClick(viewAction(reset))
		lobeButton(locales.RecognitionChooseFolder()).Style(s.MinHeight(em(30)), s.Height(em(30)), s.Padding(0, em(12)), s.NoShrink(true)).Disabled(busy).OnClick(viewAction(choose))
	})
}

func (a *NativeApp) translateTab() {
	a.timelineRebuildChoice()
	if a.translationProfiles == nil {
		a.reloadTranslationProfiles()
	}
	parameterGroup(locales.WorkflowAIService(), func() {
		toolIcon(locales.WorkflowService(), "settings").OnClick(viewAction(func() { a.reloadTranslationProfiles(); a.settingsOpen, a.settingsTab = true, 2 }))
	}, func() {
		// The rebuild comes first, as it runs first; the translation model
		// below then works on the rebuilt subtitles.
		providerLabel, modelLabel := locales.TranslationProvider(), locales.TranslationModel()
		preferenceSwitch(&a.settings.SplitRebuild, locales.TranslationSplitRebuild()).Tooltip(locales.TranslationSplitRebuildHint()).Disabled(a.workbenchBusy()).OnChange(viewAction(func() {
			if a.settings.SplitRebuild && a.settings.RebuildProvider == "" {
				a.settings.RebuildProvider = a.settings.ActiveProvider
			}
			a.saveSettings()
		}))
		if a.settings.SplitRebuild {
			providerLabel, modelLabel = locales.TranslationTranslateProvider(), locales.TranslationTranslateModel()
			parameterGrid(190, 2, func() {
				designField(locales.TranslationRebuildProvider(), func() ui.Element {
					return idSelect(&a.settings.RebuildProvider, a.providerOptions(), locales.WorkflowNoService()).Label(locales.TranslationRebuildProvider()).Disabled(a.workbenchBusy()).OnChange(viewAction(func() {
						a.settings.RebuildModel = ""
						a.saveSettings()
					}))
				})
			}, func() {
				designField(locales.TranslationRebuildModel(), func() ui.Element {
					return idSelect(&a.settings.RebuildModel, a.rebuildModelOptions(), locales.TranslationModelPlaceholder()).Label(locales.TranslationRebuildModel()).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings))
				})
			})
			// The rebuild pair and the translation pair are two steps: the room
			// between them is over twice the room inside each.
			ui.Box().Style(s.Height(em(fieldGap)), s.NoShrink(true))
		}
		parameterGrid(190, 2, func() {
			designField(providerLabel, func() ui.Element { return a.providerSelect() })
		}, func() {
			designField(modelLabel, func() ui.Element { return a.providerModelSelect() })
		})
		if strings.TrimSpace(a.settings.ProviderURL) == "" || strings.TrimSpace(a.settings.ProviderModel) == "" {
			ui.Row().Style(s.Gap(em(8)), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				metaPill(locales.TranslationUnconfiguredShort(), pillWarning).Tooltip(locales.TranslationServiceUnconfigured())
				lobeButton(locales.TranslationConfigureShort()).Label(locales.TranslationConfigureService()).Tooltip(locales.TranslationConfigureService()).Disabled(a.workbenchBusy()).Style(s.NoShrink(true)).OnClick(viewAction(func() {
					a.reloadTranslationProfiles()
					a.settingsOpen, a.settingsTab = true, 2
				}))
			})
		}
	})
	separator()
	parameterGroup(locales.WorkflowTranslationSettings(), nil, func() {
		parameterGrid(210, 2, func() {
			designField(locales.TranslationTarget(), func() ui.Element {
				return languageSelect(&a.settings.TargetLanguage, targetLanguages(), a.workbenchBusy()).Label(locales.TranslationTarget()).OnChange(viewAction(a.saveSettings))
			})
		}, func() {
			designFieldError(locales.TranslationStyle(), a.profilesError, func() ui.Element {
				return a.styleSelect().Disabled(a.workbenchBusy())
			})
		})
		folderField(a.settings.TranslationDir, locales.TranslationBesideSource(), a.workbenchBusy(), a.pickTranslationDir, func() { a.settings.TranslationDir = ""; a.saveSettings() })
	})
	separator()
	parameterGroup(locales.WorkflowTranslationAdvanced(), nil, func() {
		// Scheduling stays paired above three aligned preferences. The marks
		// field belongs directly below the punctuation switch it depends on.
		ui.Column().Style(s.Gap(em(16))).Children(func() {
			cells := []func(){}
			for _, field := range []struct {
				label string
				value *int
			}{
				{locales.TranslationConcurrency(), &a.settings.TranslationConcurrency},
				{locales.TranslationBatchSize(), &a.settings.TranslationBatchSize},
			} {
				cells = append(cells, func() {
					designField(field.label, func() ui.Element {
						value := float64(*field.value)
						return number(field.label, &value, 1, 10000, 1, func() { *field.value = int(value); a.saveSettings() })
					})
				})
			}
			parameterGrid(160, 2, cells...)
		})
	})
	separator()
	a.textCleanupGroup()
}

// The correction runs after recognition, so it follows the recognition
// settings. Its service pair appears only when it is on, as the rebuild's.
func (a *NativeApp) recognitionCorrectionGroup() {
	parameterGroup(locales.CorrectionTitle(), nil, func() {
		preferenceSwitch(&a.settings.CorrectRecognition, locales.CorrectRecognition()).Tooltip(locales.CorrectRecognitionHint()).Disabled(a.workbenchBusy()).OnChange(viewAction(func() {
			if a.settings.CorrectRecognition && a.settings.CorrectionProvider == "" {
				a.settings.CorrectionProvider = a.settings.ActiveProvider
			}
			a.saveSettings()
		}))
		if !a.settings.CorrectRecognition {
			return
		}
		parameterGrid(190, 2, func() {
			designField(locales.CorrectionProvider(), func() ui.Element {
				return idSelect(&a.settings.CorrectionProvider, a.providerOptions(), locales.WorkflowNoService()).Label(locales.CorrectionProvider()).Disabled(a.workbenchBusy()).OnChange(viewAction(func() {
					a.settings.CorrectionModel = ""
					a.saveSettings()
				}))
			})
		}, func() {
			designField(locales.CorrectionModel(), func() ui.Element {
				options := a.keptModelOptions(a.settings.CorrectionProvider, a.settings.CorrectionModel)
				return idSelect(&a.settings.CorrectionModel, options, locales.TranslationModelPlaceholder()).Label(locales.CorrectionModel()).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings))
			})
		})
		a.recognitionCorrectionPromptField()
	})
}

// estimateCorrectionPromptHeight estimates the current auto-grown height of the
// correction prompt textarea so dragging starts smoothly without jumping.
func (a *NativeApp) estimateCorrectionPromptHeight(minH, maxH float32) float32 {
	text := a.settings.CorrectionPrompt
	lines := max(strings.Count(text, "\n")+1, correctionPromptAutoMinRows)
	if text != "" {
		const approxCharsPerLine = 24
		wrapped := 0
		for _, para := range strings.Split(text, "\n") {
			n := utf8.RuneCountInString(para)
			wrapped += max((n+approxCharsPerLine-1)/approxCharsPerLine, 1)
		}
		lines = max(lines, wrapped)
	}
	lines = min(lines, correctionPromptAutoMaxRows)
	estimated := float32(lines)*em(20) + em(16)
	return min(max(estimated, minH), maxH)
}

// recognitionCorrectionPromptField renders the user-defined correction prompt
// input directly below the model selector. It auto-grows with content length
// by default and lets the user drag its bottom edge to set a custom height.
func (a *NativeApp) recognitionCorrectionPromptField() {
	c := ui.Current()
	if !a.correctionPromptHeightLoaded {
		if a.settings.CorrectionPromptHeight > 0 {
			a.correctionPromptHeight = em(float32(a.settings.CorrectionPromptHeight))
		}
		a.correctionPromptHeightLoaded = true
	}
	minH := em(correctionPromptMinHeight)
	maxH := em(correctionPromptMaxHeight)

	ui.Column().Style(s.MinWidth(0), s.Gap(em(4))).Children(func() {
		ui.Row().Style(s.MinWidth(0), s.Gap(em(4)), s.Align(s.Center)).Children(func() {
			ui.Text(locales.CorrectionPrompt()).Style(s.FontSize(em(captionSize)), s.FontWeight(500), s.TextColor(s.Palette.TextMuted)).IgnoreInput(true)
			infoHint(locales.CorrectionPromptHint())
			ui.Spacer()
			if a.correctionPromptHeight > 0 {
				lobeAction.Button(locales.CorrectionPromptAutoHeight(), lobeAction.ButtonProps{
					Variant: lobeAction.Link,
					Size:    lobeTheme.Small,
				}).Style(s.Shrink(0)).OnClick(viewAction(func() {
					a.correctionPromptHeight = 0
					a.settings.CorrectionPromptHeight = 0
					a.saveSettings()
				}))
			}
		})
		ui.Column().Style(s.MinWidth(0), s.Gap(0)).Children(func() {
			edit := multilineField(&a.settings.CorrectionPrompt)
			if a.correctionPromptHeight <= 0 {
				edit.Lines(correctionPromptAutoMinRows, correctionPromptAutoMaxRows)
			}
			area := edit.Placeholder(locales.CorrectionPromptPlaceholder()).
				Style(s.Width(s.Fill)).
				Label(locales.CorrectionPrompt()).
				Disabled(a.workbenchBusy()).
				OnChange(viewAction(a.saveSettings))
			if a.correctionPromptHeight > 0 {
				area.Style(s.Height(min(max(a.correctionPromptHeight, minH), maxH)))
			}

			grip := ui.Box().Style(s.Width(s.Fill), s.Height(em(10)), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorResizeNS)).
				Label(locales.CorrectionPromptResize()).Tooltip(locales.CorrectionPromptResize()).Focusable()
			pillColor := s.Palette.TextMuted.Alpha(0.28)
			over := ui.NewSignal(false)
			grip.OnHover(over.Set)
			pillColorActive := s.Palette.Accent.Alpha(0.85)
			resizeGrip(grip, func() {
				a.correctionPromptHeight = 0
				a.settings.CorrectionPromptHeight = 0
				a.saveSettings()
			}, func(dy float32) {
				if a.correctionPromptHeight <= 0 {
					a.correctionPromptHeight = a.estimateCorrectionPromptHeight(minH, maxH)
				}
				a.correctionPromptHeight = min(max(a.correctionPromptHeight+dy, minH), maxH)
				a.settings.CorrectionPromptHeight = float64(a.correctionPromptHeight / em(1))
				a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
			})
			grip.OnShortcut(0, ui.KeyDown, viewAction(func() {
				if a.correctionPromptHeight <= 0 {
					a.correctionPromptHeight = a.estimateCorrectionPromptHeight(minH, maxH)
				}
				a.correctionPromptHeight = min(a.correctionPromptHeight+em(24), maxH)
				a.settings.CorrectionPromptHeight = float64(a.correctionPromptHeight / em(1))
				a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
			}))
			grip.OnShortcut(0, ui.KeyUp, viewAction(func() {
				if a.correctionPromptHeight <= 0 {
					a.correctionPromptHeight = a.estimateCorrectionPromptHeight(minH, maxH)
				}
				a.correctionPromptHeight = max(a.correctionPromptHeight-em(24), minH)
				a.settings.CorrectionPromptHeight = float64(a.correctionPromptHeight / em(1))
				a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
			}))

			grip.Children(func() {
				ui.Box().Style(s.Width(em(36)), s.Height(em(3)), s.Radius(em(2)), s.Background(pillColor), s.When(over, s.Background(pillColorActive)))
			})
		})
	})
}

// Recognition and AI translation share one set of text options. Both tabs
// show the same group, bound to the same settings.
func (a *NativeApp) textCleanupGroup() {
	parameterGroup(locales.WorkflowTextCleanup(), func() {
		infoHint(locales.WorkflowTextCleanupHint())
	}, func() {
		ui.Column().Style(s.Gap(em(8))).Children(func() {
			preferenceSwitch(&a.settings.StripPunctuation, locales.WorkflowStripPunctuation()).OnChange(viewAction(a.saveSettings))
			ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
				label := muted(locales.WorkflowKeepPunctuation()).Style(s.FontSize(em(captionSize)), s.Grow(1), s.MinWidth(0))
				lobeTextInput(&a.settings.KeepPunctuation).Style(s.Width(em(96)), s.NoShrink(true)).Placeholder("?").LabelledBy(label).OnChange(viewAction(a.saveSettings))
			})
		})
		preferenceSwitch(&a.settings.ReplacePeriods, locales.WorkflowReplacePeriods()).Tooltip(locales.WorkflowReplacePeriodsHint()).OnChange(viewAction(a.saveSettings))
		// The width stays editable while the switch is off, as every setting.
		ui.Column().Style(s.Gap(em(8))).Children(func() {
			preferenceSwitch(&a.settings.UnifyPunctuationWidth, locales.WorkflowUnifyWidth()).Tooltip(locales.WorkflowUnifyWidthHint()).OnChange(viewAction(a.saveSettings))
			widths, chosen := []string{subtitle.WidthFull, subtitle.WidthHalf}, 0
			if a.settings.PunctuationWidth == subtitle.WidthHalf {
				chosen = 1
			}
			segmentedFill(&chosen, locales.PunctuationFull(), locales.PunctuationHalf()).Label(locales.PunctuationWidth()).OnChange(viewAction(func() {
				a.settings.PunctuationWidth = widths[chosen]
				a.saveSettings()
			}))
		})
		preferenceSwitch(&a.settings.AutoSpacing, locales.TextAutoSpace()).Tooltip(locales.WorkflowAutoSpaceHint()).OnChange(viewAction(a.saveSettings))
	})
}

// This is a native toggle with a prominent pressed state, not a second submit
// button. Native focus, keyboard and accessibility semantics remain intact.
func (a *NativeApp) timelineRebuildChoice() {
	look := studioColors()
	hint := locales.TranslationOptimizeTimelineHint(locales.TabRebuilt())
	choice := lobeToggle(&a.settings.OptimizeTimeline, "").Label(locales.TranslationOptimizeTimeline()).Description(hint).
		Style(s.MinHeight(em(76)), s.Padding(em(12), em(12)), s.Gap(em(8)), s.Radius(em(12)), s.Justify(s.Start), s.Align(s.Center)).Disabled(a.workbenchBusy()).OnChange(viewAction(a.saveSettings))
	choice.Style(s.TextColor(s.Palette.Text))
	dotColor, iconColor, badgeBg := s.Palette.Border, s.Palette.TextMuted, s.Palette.SurfaceHover
	if a.settings.OptimizeTimeline {
		dotColor, iconColor, badgeBg = s.Palette.Accent, s.Palette.Accent, s.Palette.Accent.Alpha(0.14)
		choice.Style(s.Background(look.selected)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Accent))
		if !a.workbenchBusy() {
			choice.Style(s.Hover(s.Background(s.Palette.Accent.Alpha(0.16))))
		}
	} else {
		choice.Style(s.Background(s.Palette.Surface)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		if !a.workbenchBusy() {
			choice.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
		}
	}
	if a.workbenchBusy() {
		iconColor = s.Palette.TextMuted
	}
	choice.Children(func() {
		ui.Box().Style(s.Width(em(28)), s.Height(em(28)), s.Radius(em(8)), s.Background(badgeBg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			icon("scissors").Style(s.TextColor(iconColor))
		})
		// Center the title and the result hint as one block. Wrapped lines stay
		// centered too, so narrow columns keep the same visual axis.
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(4)), s.Align(s.Center)).Children(func() {
			ui.Text(locales.TranslationOptimizeTimeline()).Style(s.FontSize(em(bodySize)), s.FontWeight(600), s.TextAlign(s.Center))
			muted(hint).Style(s.FontSize(em(captionSize)), s.LineHeight(1.35), s.TextAlign(s.Center))
		})
		ui.Box().Style(s.Width(em(12)), s.Height(em(28)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).IgnoreInput(true).Children(func() {
			ui.Box().Style(s.Width(em(8)), s.Height(em(8)), s.Radius(em(4)), s.Background(dotColor))
		})
	})
}

func startButton(label, name string, disabled bool, run func()) ui.Element {
	// The blue command runs both stages. A single-stage command stays visible
	// below its tab with a neutral outline and its full action name.
	return lobeButton("").Label(label).Style(s.MinHeight(em(40)), s.Justify(s.Center), s.Padding(em(8), em(16))).Disabled(disabled).OnClick(viewAction(run)).Children(func() {
		icon(name)
		ui.Text(label).Style(s.SingleLine(true))
	})
}
