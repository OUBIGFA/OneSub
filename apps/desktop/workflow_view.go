package main

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/action"
	lobeField "github.com/lobehub/lobe-mygo/pkg/field"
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
func (a *NativeApp) workflowColumn(c *ui.Context) {
	ui.Column(c).Fill().Label(locales.A11yWorkflowColumn()).Children(func() {
		ui.Column(c).Shrink(0).Padding(em(c, 16), em(c, panelPad), em(c, 8), em(c, panelPad)).Background(studioColors(c).panel).Children(func() {
			label := a.processingLabel()
			disabled := a.workbenchBusy() || a.snapshot == nil || a.snapshot.Manifest.MediaPath == ""
			reason := locales.HintNeedsMedia()
			if a.workbenchBusy() {
				reason = locales.HintBusy()
			}
			stylePrimaryDisabled(c, lobePrimaryButton(c, "").Label(label).MinHeight(em(c, 44)).Padding(em(c, 12), em(c, 16)).Justify(ui.Center), disabled).
				Tooltip(actionTooltip(label, reason, disabled)).
				OnClick(a.processMedia).Children(func() {
				icon(c, "languages").Shrink(0)
				ui.Text(c, label).MinWidth(0).TextAlign(ui.Center)
			})
		})
		ui.Column(c).Grow(1).MinHeight(0).Children(func() { a.workflowPanel(c) })
	})
}

// The command band stays visible while the full-height inspector scrolls.
// Decoding and scheduling remain expanded below their common options.
func (a *NativeApp) workflowPanel(c *ui.Context) {
	panel := ui.Column(c).Fill().Label(locales.WorkflowTitle())
	panel.Children(func() {
		panelTabs(c, &a.workflowTab, locales.WorkflowRecognize(), locales.WorkflowTranslate()).Label(locales.WorkflowTitle()).OnChange(func() { a.workflowScroll.Y = 0 })
		ui.Column(c).Padding(em(c, 8), em(c, panelPad), em(c, 16), em(c, panelPad)).Gap(em(c, 12)).Shrink(0).Background(studioColors(c).panel).Children(func() {
			if a.workflowTab == 0 {
				segmentedFill(c, &a.recognitionMode, locales.RecognitionCurrentFile(), locales.RecognitionFileQueue()).Label(locales.RecognitionTarget())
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
					ui.Column(c).Gap(em(c, 8)).Children(func() {
						startButton(c, label, "audio-lines", disabled, a.startBatchRecognition).
							Tooltip(actionTooltip(label, reason, disabled))
						startButton(c, translateLabel, "languages", translateDisabled, a.startBatchRecognitionWithTranslation).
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
					startButton(c, locales.WorkflowStartRecognize(), "audio-lines", disabled, a.recognize).
						Tooltip(actionTooltip(locales.WorkflowStartRecognize(), reason, disabled))
				}
			} else {
				segmentedFill(c, &a.translationMode, locales.RecognitionCurrentFile(), locales.RecognitionFileQueue()).Label(locales.TranslationTargetMode())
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
					startButton(c, label, "languages", disabled, a.startBatchTranslation).
						Tooltip(actionTooltip(label, reason, disabled))
				} else {
					hasCues := a.snapshot != nil && len(a.snapshot.Document.Cues) > 0
					label := a.translationActionLabel()
					disabled := a.workbenchBusy() || !hasCues
					reason := locales.HintNeedsSubtitles()
					if a.workbenchBusy() {
						reason = locales.HintBusy()
					}
					startButton(c, label, "languages", disabled, a.translate).
						Tooltip(actionTooltip(label, reason, disabled))
				}
			}
		})
		separator(c)
		// Queue settings live on Current file. Give the queue the remaining
		// viewport directly so only its list scrolls, not another inspector.
		if a.workflowTab == 0 && a.recognitionMode == 1 {
			a.batchRecognitionView(c)
			return
		}
		if a.workflowTab == 1 && a.translationMode == 1 {
			a.translationQueueView(c)
			return
		}
		ui.Scroll(c.Key(a.workflowTab)).Grow(1).MinHeight(0).TrackScroll(&a.workflowScroll).Children(func() {
			ui.Column(c).Padding(em(c, 20), em(c, panelPad), em(c, 32), em(c, panelPad)).Gap(em(c, 20)).Children(func() {
				if a.workflowTab == 0 {
					a.recognizeTab(c)
				} else {
					a.translateTab(c)
				}
			})
		})
	})
	if paths := panel.DroppedFiles(); len(paths) > 0 {
		a.acceptFiles(paths)
	}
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

func (a *NativeApp) recognizeTab(c *ui.Context) {
	hint := ""
	if a.snapshot == nil || a.snapshot.Manifest.MediaPath == "" {
		hint = locales.WorkflowNeedsVideo()
	} else if !a.workbenchBusy() && a.settings.Processing != nil && a.settings.Processing.Stage == "recognize" {
		hint = locales.RecognitionRestartNote()
	}
	if hint != "" {
		ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			icon(c, "info").TextColor(c.Theme().TextMuted).Shrink(0)
			muted(c, hint).FontSize(em(c, captionSize)).Grow(1).MinWidth(0)
		})
	}
	routed := a.settings.RecognitionMode != recognitionManual
	parameterGroup(c, locales.WorkflowRecognitionSettings(), func() {
		// Smart routing's models are set by language; a chosen model in the
		// models page.
		page := 1
		if routed {
			page = 5
		}
		toolIcon(c, locales.WorkflowModels(), "settings").OnClick(func() { a.settingsOpen, a.settingsTab = true, page })
	}, func() {
		designField(c, locales.RecognitionMode(), func() ui.Element {
			return idSelect(c, &a.settings.RecognitionMode, []option{{recognitionRouted, locales.RecognitionModeRouted()}, {recognitionManual, locales.RecognitionModeManual()}}).Label(locales.RecognitionMode()).Disabled(a.workbenchBusy()).OnChange(func() {
				// A chosen model keeps only a language it recognizes.
				a.asrModelChanged()
			})
		})
		if routed {
			return
		}
		parameterGrid(c, 210, 2, func() {
			designField(c, locales.WorkflowRecognitionModel(), func() ui.Element {
				// Management retains the full catalog; recognition lists only
				// complete local model files and never exposes a missing choice.
				options := a.downloadedAsrModels()
				placeholder := locales.RecognitionChooseDownloadedModel()
				if len(options) == 0 {
					placeholder = locales.RecognitionNoDownloadedModel()
				}
				chosen := a.settings.AsrModel
				return idSelect(c, &chosen, options, placeholder).Label(locales.WorkflowRecognitionModel()).Disabled(a.workbenchBusy() || len(options) == 0).OnChange(func() {
					a.settings.AsrModel = chosen
					a.asrModelChanged()
				})
			})
		}, func() {
			designField(c, locales.SettingsSourceLanguage(), func() ui.Element {
				return languageSelect(c, &a.settings.Language, modelLanguages(a.settings.AsrModel), a.workbenchBusy() || !a.selectedAsrDownloaded()).Label(locales.SettingsSourceLanguage()).OnChange(a.sourceLanguageChanged)
			})
		})
		if len(a.downloadedAsrModels()) == 0 {
			lobeButton(c, locales.WorkflowOpenModels()).Disabled(a.workbenchBusy()).OnClick(func() { a.settingsOpen, a.settingsTab = true, 1 })
		}
	})
	if routed || cohereSelected(a.settings.AsrModel) {
		a.maybeAutoExpandCohereSettings()
		separator(c)
		collapsibleParameterGroup(c, "cohere-settings", locales.CohereTitle(), a.cohereSettingsOpen(), func(open bool) {
			chosen := open
			a.settings.CohereSettingsExpanded = &chosen
			a.saveSettings()
		}, func() {
			designField(c, locales.CohereMode(), func() ui.Element {
				return idSelect(c, &a.settings.CohereMode, []option{{"verbatim", locales.CohereVerbatim()}, {"clean", locales.CohereClean()}}).Label(locales.CohereMode()).Tooltip(locales.CohereModeHint()).Disabled(a.workbenchBusy()).OnChange(a.saveSettings)
			})
			designField(c, locales.SettingsBackend(), func() ui.Element {
				return idSelect(c, &a.settings.CohereBackend, []option{{"auto", locales.BackendAuto()}, {"cpu", "CPU"}, {"vulkan", "Vulkan"}, {"cuda", "CUDA"}}).Label(locales.SettingsBackend()).Disabled(a.workbenchBusy()).OnChange(func() {
					a.saveSettings()
					if a.settings.CohereBackend == "cuda" {
						a.refreshCohereCUDA()
					}
				})
			})
			if a.settings.CohereBackend == "cuda" {
				a.cohereCUDAView(c)
			}
			ui.Row(c).MinHeight(em(c, 36)).Gap(em(c, fieldGap)).AlignItems(ui.Center).Children(func() {
				var caption ui.Element
				ui.Row(c).Grow(1).MinWidth(0).Gap(em(c, 4)).AlignItems(ui.Center).Children(func() {
					caption = ui.Text(c, locales.CohereRealign()).MinWidth(0)
					infoHint(c, locales.CohereRealignHint())
				})
				ui.Switch(c, &a.settings.CohereRealign).LabelledBy(caption).Tooltip(locales.CohereRealignHint()).Disabled(a.workbenchBusy()).OnChange(a.saveSettings).Shrink(0)
			})
		})
	}
	separator(c)
	parameterGroup(c, locales.WorkflowOutput(), nil, func() {
		designField(c, locales.ExportFormat(), func() ui.Element {
			return idSelect(c, &a.settings.RecognitionFormat, []option{{"srt", "SRT"}, {"vtt", "VTT"}, {"ass", "ASS"}}).Label(locales.ExportFormat()).OnChange(a.saveSettings)
		})
		folderField(c, a.settings.RecognitionDir, locales.RecognitionBesideMedia(), a.workbenchBusy(), a.pickRecognitionDir, func() { a.settings.RecognitionDir = ""; a.saveSettings() })
		preferenceSwitch(c, &a.settings.ShowSpeakers, locales.SpeakerShow()).OnChange(a.saveSettings)
	})
	separator(c)
	parameterGroup(c, locales.SpeakerTitle(), nil, func() {
		a.speakerSettings(c, false)
		if a.settings.Diarize {
			speakerDownloading := a.modelDownloadActive("speaker-segmentation") || a.modelDownloadActive("speaker-embedding")
			lobeButton(c, locales.SpeakerDownload()).Disabled(speakerDownloading).OnClick(a.downloadSpeakerModels)
		}
	})
	// Correction and text cleanup change the recognized text after the
	// output and speaker choices that decide what is recognized.
	separator(c)
	a.recognitionCorrectionGroup(c)
	separator(c)
	a.textCleanupGroup(c)
	// Backend, chunks and tokens are OneAsr's options; a sherpa-onnx model
	// runs on the CPU in inputs of its own length. Smart routing may choose
	// either, so they stay on.
	oneAsr := true
	if model, err := models.ByID(a.settings.AsrModel); err == nil && !routed {
		oneAsr = model.OneAsr()
	}
	if oneAsr {
		separator(c)
		parameterGroup(c, locales.WorkflowRecognitionAdvanced(), nil, func() {
			parameterGrid(c, 170, 3, func() {
				designField(c, locales.SettingsBackend(), func() ui.Element {
					return idSelect(c, &a.settings.Backend, []option{{"auto", locales.BackendAuto()}, {"gpu", "GPU"}, {"cpu", "CPU"}}).Label(locales.SettingsBackend()).OnChange(a.saveSettings)
				})
			}, func() {
				designField(c, locales.SettingsChunk(), func() ui.Element {
					var input ui.Element
					ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
						input = lobeNumberInput(c, &a.settings.ChunkSeconds, 30, 180, 1, false, a.saveSettings).Label(locales.SettingsChunk())
						muted(c, locales.UnitSeconds())
					})
					return input
				})
			}, func() {
				designField(c, locales.SettingsMaxTokens(), func() ui.Element {
					return lobeNumberInput(c, &a.settings.MaxTokens, 1, 32768, 1, false, a.saveSettings).Label(locales.SettingsMaxTokens())
				})
			})
		})
	}
}

func folderField(c *ui.Context, dir, fallback string, busy bool, choose, reset func()) {
	designField(c, locales.RecognitionDirectory(), func() ui.Element {
		folderControls(c, dir, fallback, busy, choose, reset)
		return ui.Element{}
	})
}

func folderControls(c *ui.Context, dir, fallback string, busy bool, choose, reset func()) {
	pathRow(c, dir, fallback, busy, true, choose, reset)
}

// pathRow is the one destination control: a recessed row whose primary
// text is the folder in use (or the default it falls back to), with its
// commands at the end. Compact rows, as in a side panel, use icon commands
// with their names in tooltips; dialogs show the names.
func pathRow(c *ui.Context, dir, fallback string, busy, compact bool, choose, reset func()) ui.Element {
	look := studioColors(c)
	t := c.Theme()
	text := fallback
	if dir != "" {
		text = dir
	}
	return ui.Row(c).MinWidth(0).MinHeight(em(c, 40)).Gap(em(c, 8)).Padding(em(c, 4), em(c, 4), em(c, 4), em(c, 12)).
		Radius(em(c, 8)).Background(look.well).AlignItems(ui.Center).Role(ui.RoleGroup).Label(locales.RecognitionDirectory()).Children(func() {
		icon(c, "folder").TextColor(t.TextMuted).Shrink(0)
		elidedText(c, text).Grow(1).MinWidth(0)
		if compact {
			toolIcon(c, locales.RecognitionResetFolder(), "rotate-cw").Size(em(c, 30), em(c, 30)).Disabled(busy || dir == "").OnClick(reset)
			toolIcon(c, locales.RecognitionChooseFolder(), "folder-open").Size(em(c, 30), em(c, 30)).Disabled(busy).OnClick(choose)
			return
		}
		lobeQuietButton(c, locales.RecognitionResetFolder()).MinHeight(em(c, 30)).Height(em(c, 30)).Padding(0, em(c, 10)).Shrink(0).Disabled(busy || dir == "").OnClick(reset)
		lobeButton(c, locales.RecognitionChooseFolder()).MinHeight(em(c, 30)).Height(em(c, 30)).Padding(0, em(c, 12)).Shrink(0).Disabled(busy).OnClick(choose)
	})
}

func (a *NativeApp) translateTab(c *ui.Context) {
	a.timelineRebuildChoice(c)
	if a.translationProfiles == nil {
		a.reloadTranslationProfiles()
	}
	parameterGroup(c, locales.WorkflowAIService(), func() {
		toolIcon(c, locales.WorkflowService(), "settings").OnClick(func() { a.reloadTranslationProfiles(); a.settingsOpen, a.settingsTab = true, 2 })
	}, func() {
		// The rebuild comes first, as it runs first; the translation model
		// below then works on the rebuilt subtitles.
		providerLabel, modelLabel := locales.TranslationProvider(), locales.TranslationModel()
		preferenceSwitch(c, &a.settings.SplitRebuild, locales.TranslationSplitRebuild()).Tooltip(locales.TranslationSplitRebuildHint()).Disabled(a.workbenchBusy()).OnChange(func() {
			if a.settings.SplitRebuild && a.settings.RebuildProvider == "" {
				a.settings.RebuildProvider = a.settings.ActiveProvider
			}
			a.saveSettings()
		})
		if a.settings.SplitRebuild {
			providerLabel, modelLabel = locales.TranslationTranslateProvider(), locales.TranslationTranslateModel()
			parameterGrid(c, 190, 2, func() {
				designField(c, locales.TranslationRebuildProvider(), func() ui.Element {
					return idSelect(c, &a.settings.RebuildProvider, a.providerOptions(), locales.WorkflowNoService()).Label(locales.TranslationRebuildProvider()).Disabled(a.workbenchBusy()).OnChange(func() {
						a.settings.RebuildModel = ""
						a.saveSettings()
					})
				})
			}, func() {
				designField(c, locales.TranslationRebuildModel(), func() ui.Element {
					return idSelect(c, &a.settings.RebuildModel, a.rebuildModelOptions(), locales.TranslationModelPlaceholder()).Label(locales.TranslationRebuildModel()).Disabled(a.workbenchBusy()).OnChange(a.saveSettings)
				})
			})
			// The rebuild pair and the translation pair are two steps: the room
			// between them is over twice the room inside each.
			ui.Box(c).Height(em(c, fieldGap)).Shrink(0)
		}
		parameterGrid(c, 190, 2, func() {
			designField(c, providerLabel, func() ui.Element { return a.providerSelect(c) })
		}, func() {
			designField(c, modelLabel, func() ui.Element { return a.providerModelSelect(c) })
		})
		if strings.TrimSpace(a.settings.ProviderURL) == "" || strings.TrimSpace(a.settings.ProviderModel) == "" {
			ui.Row(c).Gap(em(c, 8)).Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				metaPill(c, locales.TranslationUnconfiguredShort(), pillWarning).Tooltip(locales.TranslationServiceUnconfigured())
				lobeButton(c, locales.TranslationConfigureShort()).Label(locales.TranslationConfigureService()).Tooltip(locales.TranslationConfigureService()).Disabled(a.workbenchBusy()).Shrink(0).OnClick(func() {
					a.reloadTranslationProfiles()
					a.settingsOpen, a.settingsTab = true, 2
				})
			})
		}
	})
	separator(c)
	parameterGroup(c, locales.WorkflowTranslationSettings(), nil, func() {
		parameterGrid(c, 210, 2, func() {
			designField(c, locales.TranslationTarget(), func() ui.Element {
				return languageSelect(c, &a.settings.TargetLanguage, targetLanguages(), a.workbenchBusy()).Label(locales.TranslationTarget()).OnChange(a.saveSettings)
			})
		}, func() {
			designFieldError(c, locales.TranslationStyle(), a.profilesError, func() ui.Element {
				return a.styleSelect(c).Disabled(a.workbenchBusy())
			})
		})
		folderField(c, a.settings.TranslationDir, locales.TranslationBesideSource(), a.workbenchBusy(), a.pickTranslationDir, func() { a.settings.TranslationDir = ""; a.saveSettings() })
	})
	separator(c)
	parameterGroup(c, locales.WorkflowTranslationAdvanced(), nil, func() {
		// Scheduling stays paired above three aligned preferences. The marks
		// field belongs directly below the punctuation switch it depends on.
		ui.Column(c).Gap(em(c, 16)).Children(func() {
			cells := []func(){}
			for _, field := range []struct {
				label string
				value *int
			}{
				{locales.TranslationConcurrency(), &a.settings.TranslationConcurrency},
				{locales.TranslationBatchSize(), &a.settings.TranslationBatchSize},
			} {
				cells = append(cells, func() {
					designField(c, field.label, func() ui.Element {
						value := float64(*field.value)
						return number(c, field.label, &value, 1, 10000, 1, func() { *field.value = int(value); a.saveSettings() })
					})
				})
			}
			parameterGrid(c, 160, 2, cells...)
		})
	})
	separator(c)
	a.textCleanupGroup(c)
}

// The correction runs after recognition, so it follows the recognition
// settings. Its service pair appears only when it is on, as the rebuild's.
func (a *NativeApp) recognitionCorrectionGroup(c *ui.Context) {
	parameterGroup(c, locales.CorrectionTitle(), nil, func() {
		preferenceSwitch(c, &a.settings.CorrectRecognition, locales.CorrectRecognition()).Tooltip(locales.CorrectRecognitionHint()).Disabled(a.workbenchBusy()).OnChange(func() {
			if a.settings.CorrectRecognition && a.settings.CorrectionProvider == "" {
				a.settings.CorrectionProvider = a.settings.ActiveProvider
			}
			a.saveSettings()
		})
		if !a.settings.CorrectRecognition {
			return
		}
		parameterGrid(c, 190, 2, func() {
			designField(c, locales.CorrectionProvider(), func() ui.Element {
				return idSelect(c, &a.settings.CorrectionProvider, a.providerOptions(), locales.WorkflowNoService()).Label(locales.CorrectionProvider()).Disabled(a.workbenchBusy()).OnChange(func() {
					a.settings.CorrectionModel = ""
					a.saveSettings()
				})
			})
		}, func() {
			designField(c, locales.CorrectionModel(), func() ui.Element {
				options := a.keptModelOptions(a.settings.CorrectionProvider, a.settings.CorrectionModel)
				return idSelect(c, &a.settings.CorrectionModel, options, locales.TranslationModelPlaceholder()).Label(locales.CorrectionModel()).Disabled(a.workbenchBusy()).OnChange(a.saveSettings)
			})
		})
		a.recognitionCorrectionPromptField(c)
	})
}

// estimateCorrectionPromptHeight estimates the current auto-grown height of the
// correction prompt textarea so dragging starts smoothly without jumping.
func (a *NativeApp) estimateCorrectionPromptHeight(c *ui.Context, minH, maxH float32) float32 {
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
	estimated := float32(lines)*em(c, 20) + em(c, 16)
	return min(max(estimated, minH), maxH)
}

// recognitionCorrectionPromptField renders the user-defined correction prompt
// input directly below the model selector. It auto-grows with content length
// by default and lets the user drag its bottom edge to set a custom height.
func (a *NativeApp) recognitionCorrectionPromptField(c *ui.Context) {
	t := c.Theme()
	if !a.correctionPromptHeightLoaded {
		if a.settings.CorrectionPromptHeight > 0 {
			a.correctionPromptHeight = em(c, float32(a.settings.CorrectionPromptHeight))
		}
		a.correctionPromptHeightLoaded = true
	}
	minH := em(c, correctionPromptMinHeight)
	maxH := em(c, correctionPromptMaxHeight)

	ui.Column(c).MinWidth(0).Gap(em(c, 4)).Children(func() {
		ui.Row(c).MinWidth(0).Gap(em(c, 4)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.CorrectionPrompt()).FontSize(em(c, captionSize)).FontWeight(500).TextColor(t.TextMuted).IgnoreInput(true)
			infoHint(c, locales.CorrectionPromptHint())
			ui.Spacer(c)
			if a.correctionPromptHeight > 0 {
				lobeAction.Button(c, locales.CorrectionPromptAutoHeight(), lobeAction.ButtonProps{
					Variant: lobeAction.Link,
					Size:    lobeTheme.Small,
				}).Shrink(0).OnClick(func() {
					a.correctionPromptHeight = 0
					a.settings.CorrectionPromptHeight = 0
					a.saveSettings()
				})
			}
		})
		ui.Column(c).MinWidth(0).Gap(0).Children(func() {
			props := lobeField.TextAreaProps{
				Variant:     lobeField.InputOutlined,
				Placeholder: locales.CorrectionPromptPlaceholder(),
				MinRows:     correctionPromptAutoMinRows,
				MaxRows:     correctionPromptAutoMaxRows,
				Fixed:       a.correctionPromptHeight > 0,
			}
			area := lobeField.TextArea(c, &a.settings.CorrectionPrompt, props).
				FillWidth().
				Label(locales.CorrectionPrompt()).
				Disabled(a.workbenchBusy()).
				OnChange(a.saveSettings)
			if a.correctionPromptHeight > 0 {
				area.Height(min(max(a.correctionPromptHeight, minH), maxH))
			}

			grip := ui.Box(c).FillWidth().Height(em(c, 10)).Center().Cursor(ui.CursorResizeNS).
				Label(locales.CorrectionPromptResize()).Tooltip(locales.CorrectionPromptResize()).Focusable()
			pillColor := t.TextMuted.Alpha(0.28)
			if grip.Hovered() || grip.Pressed() {
				pillColor = t.Accent.Alpha(0.85)
			}
			if grip.DoubleClicked() {
				a.correctionPromptHeight = 0
				a.settings.CorrectionPromptHeight = 0
				a.saveSettings()
			} else if _, dy, ok := grip.Dragged(); ok && dy != 0 {
				if a.correctionPromptHeight <= 0 {
					a.correctionPromptHeight = a.estimateCorrectionPromptHeight(c, minH, maxH)
				}
				a.correctionPromptHeight = min(max(a.correctionPromptHeight+dy, minH), maxH)
				a.settings.CorrectionPromptHeight = float64(a.correctionPromptHeight / em(c, 1))
				a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
			}
			switch {
			case grip.Shortcut(0, ui.KeyDown):
				if a.correctionPromptHeight <= 0 {
					a.correctionPromptHeight = a.estimateCorrectionPromptHeight(c, minH, maxH)
				}
				a.correctionPromptHeight = min(a.correctionPromptHeight+em(c, 24), maxH)
				a.settings.CorrectionPromptHeight = float64(a.correctionPromptHeight / em(c, 1))
				a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
			case grip.Shortcut(0, ui.KeyUp):
				if a.correctionPromptHeight <= 0 {
					a.correctionPromptHeight = a.estimateCorrectionPromptHeight(c, minH, maxH)
				}
				a.correctionPromptHeight = max(a.correctionPromptHeight-em(c, 24), minH)
				a.settings.CorrectionPromptHeight = float64(a.correctionPromptHeight / em(c, 1))
				a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
			}
			grip.Children(func() {
				ui.Box(c).Width(em(c, 36)).Height(em(c, 3)).Radius(em(c, 2)).Background(pillColor)
			})
		})
	})
}

// Recognition and AI translation share one set of text options. Both tabs
// show the same group, bound to the same settings.
func (a *NativeApp) textCleanupGroup(c *ui.Context) {
	parameterGroup(c, locales.WorkflowTextCleanup(), func() {
		infoHint(c, locales.WorkflowTextCleanupHint())
	}, func() {
		ui.Column(c).Gap(em(c, 8)).Children(func() {
			preferenceSwitch(c, &a.settings.StripPunctuation, locales.WorkflowStripPunctuation()).OnChange(a.saveSettings)
			ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).Children(func() {
				label := muted(c, locales.WorkflowKeepPunctuation()).FontSize(em(c, captionSize)).Grow(1).MinWidth(0)
				lobeTextInput(c, &a.settings.KeepPunctuation).Width(em(c, 96)).Shrink(0).Placeholder("?").LabelledBy(label).OnChange(a.saveSettings)
			})
		})
		preferenceSwitch(c, &a.settings.ReplacePeriods, locales.WorkflowReplacePeriods()).Tooltip(locales.WorkflowReplacePeriodsHint()).OnChange(a.saveSettings)
		// The width stays editable while the switch is off, as every setting.
		ui.Column(c).Gap(em(c, 8)).Children(func() {
			preferenceSwitch(c, &a.settings.UnifyPunctuationWidth, locales.WorkflowUnifyWidth()).Tooltip(locales.WorkflowUnifyWidthHint()).OnChange(a.saveSettings)
			widths, chosen := []string{subtitle.WidthFull, subtitle.WidthHalf}, 0
			if a.settings.PunctuationWidth == subtitle.WidthHalf {
				chosen = 1
			}
			segmentedFill(c, &chosen, locales.PunctuationFull(), locales.PunctuationHalf()).Label(locales.PunctuationWidth()).OnChange(func() {
				a.settings.PunctuationWidth = widths[chosen]
				a.saveSettings()
			})
		})
		preferenceSwitch(c, &a.settings.AutoSpacing, locales.TextAutoSpace()).Tooltip(locales.WorkflowAutoSpaceHint()).OnChange(a.saveSettings)
	})
}

// This is a native toggle with a prominent pressed state, not a second submit
// button. Native focus, keyboard and accessibility semantics remain intact.
func (a *NativeApp) timelineRebuildChoice(c *ui.Context) {
	t := c.Theme()
	look := studioColors(c)
	hint := locales.TranslationOptimizeTimelineHint(locales.TabRebuilt())
	choice := lobeToggle(c, &a.settings.OptimizeTimeline, "").Label(locales.TranslationOptimizeTimeline()).Description(hint).
		MinHeight(em(c, 76)).Padding(em(c, 12), em(c, 12)).Gap(em(c, 8)).Radius(em(c, 12)).
		Justify(ui.Start).AlignItems(ui.Center).Disabled(a.workbenchBusy()).OnChange(a.saveSettings)
	choice.TextColor(t.Text)
	dotColor, iconColor, badgeBg := t.Border, t.TextMuted, t.SurfaceHover
	if a.settings.OptimizeTimeline {
		dotColor, iconColor, badgeBg = t.Accent, t.Accent, t.Accent.Alpha(0.14)
		choice.Background(look.selected).Border(1, t.Accent)
		if choice.Hovered() && !a.workbenchBusy() {
			choice.Background(t.Accent.Alpha(0.16))
		}
	} else {
		choice.Background(t.Surface).Border(1, t.Border)
		if choice.Hovered() && !a.workbenchBusy() {
			choice.Background(t.SurfaceHover)
		}
	}
	if a.workbenchBusy() {
		iconColor = t.TextMuted
	}
	choice.Children(func() {
		ui.Box(c).Size(em(c, 28), em(c, 28)).Radius(em(c, 8)).Background(badgeBg).Center().Shrink(0).Children(func() {
			icon(c, "scissors").TextColor(iconColor)
		})
		// Center the title and the result hint as one block. Wrapped lines stay
		// centered too, so narrow columns keep the same visual axis.
		ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 4)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.TranslationOptimizeTimeline()).FontSize(em(c, bodySize)).FontWeight(600).TextAlign(ui.Center)
			muted(c, hint).FontSize(em(c, captionSize)).LineHeight(1.35).TextAlign(ui.Center)
		})
		ui.Box(c).Size(em(c, 12), em(c, 28)).Center().Shrink(0).IgnoreInput(true).Children(func() {
			ui.Box(c).Size(em(c, 8), em(c, 8)).Radius(em(c, 4)).Background(dotColor)
		})
	})
}

func startButton(c *ui.Context, label, name string, disabled bool, run func()) ui.Element {
	// The blue command runs both stages. A single-stage command stays visible
	// below its tab with a neutral outline and its full action name.
	return lobeButton(c, "").Label(label).MinHeight(em(c, 40)).Justify(ui.Center).Padding(em(c, 8), em(c, 16)).Disabled(disabled).OnClick(run).Children(func() {
		icon(c, name)
		ui.Text(c, label).SingleLine()
	})
}
