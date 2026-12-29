package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/imagegen"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

type translationCandidate struct {
	ProjectID string              `json:"projectId"`
	Revision  int64               `json:"baseRevision"`
	Result    translator.Result   `json:"result"`
	Checks    translator.Findings `json:"checks"`
	Skipped   int                 `json:"skipped,omitempty"`
}

// Providers have two working views: a full-width model library for everyday
// selection, and connection details for setup. Neither is squeezed beside the
// other. The fixed settings shell remains unchanged when switching views.
func (a *NativeApp) translationSettingsView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(em(16))).Children(func() {
		ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
			a.providerSelect().Style(s.Grow(1), s.MinWidth(0))
			lobeButton(locales.TranslationAddProvider()).OnClick(viewAction(func() { a.addProvider(); a.providerSettingsTab = 1 }))
			lobeQuietButton(locales.TranslationDeleteProvider()).Disabled(a.settings.Provider() == nil).OnClick(viewAction(func() { a.providerDelete = true }))
		})
		ui.Row().Style(s.Height(em(38)), s.NoShrink(true), s.Gap(em(16)), s.Align(s.Center), s.Shadow(s.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: studioColors().hairline, Inset: true})).Children(func() {
			lobeTabs(&a.providerSettingsTab, locales.TranslationModels(), locales.TranslationService()).Style(s.Height(em(38))).OnChange(viewAction(a.commitProviderModelInput))
			ui.Spacer()
			kept := 0
			if p := a.settings.Provider(); p != nil {
				kept = len(p.Models)
			}
			notice := locales.TranslationModelsKept(kept, len(a.providerModelCatalog()))
			tone := pillNeutral
			if a.modelsLoading {
				notice = locales.TranslationModelsLoading()
			}
			if a.modelsError != "" {
				notice = locales.TranslationModelsFailed()
				tone = pillDanger
			}
			metaPill(notice, tone).Tooltip(a.modelsError)
		})
		// Both subpages determine the shared settings size before painting.
		ui.Box().Style(s.Columns(s.Repeat(1, s.Fr(1))), s.Grow(1)).Children(func() {
			for tab := 0; tab < 2; tab++ {
				page := ui.Column().Key(tab).Style(s.ColumnStart(1), s.RowStart(1))
				if tab != a.providerSettingsTab {
					page.Style(s.Invisible(true))
				}
				page.Children(func() {
					if tab == 1 {
						a.providerConnectionFields()
					} else {
						a.providerModelFields()
					}
				})
			}
		})
	})
}

func (a *NativeApp) providerModelFields() {
	ui.Column().Key("provider-models").Style(s.Grow(1), s.MinHeight(0), s.Gap(em(12))).Children(func() {
		ui.Row().Style(s.Gap(em(16)), s.Align(s.End)).Children(func() {
			designField(locales.TranslationModel(), func() ui.Element { return a.providerModelSelect() }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			lobeSearchField(&a.modelQuery, func() { a.modelList.ScrollTo(0, s.Start) }, func(frame ui.Element) {
				frame.Style(s.Grow(1), s.Basis(0)).Style(s.MinWidth(0))
			}).Placeholder(locales.TranslationSearchModels()).Label(locales.TranslationSearchModels())
			iconButton(locales.TranslationFetchModels(), "rotate-cw").Disabled(a.modelsLoading || a.settings.ProviderURL == "").OnClick(viewAction(a.fetchProviderModels))
		})
		a.providerModelsView()
		ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(em(20))).Children(func() {
			info := a.settings.ModelInfo()
			for idx, field := range []struct {
				label string
				get   func(*translator.ModelInfo) *int
			}{
				{locales.TranslationMaxInput(), func(m *translator.ModelInfo) *int { return &m.MaxInputTokens }},
				{locales.TranslationMaxOutput(), func(m *translator.ModelInfo) *int { return &m.MaxOutputTokens }},
				{locales.TranslationContextWindow(), func(m *translator.ModelInfo) *int { return &m.ContextWindow }},
			} {
				ui.Column().Style(s.MinWidth(0), s.Gap(em(4))).Children(func() {
					ui.Row().Style(s.MinHeight(em(24)), s.Gap(em(4)), s.Align(s.Center)).Children(func() {
						ui.Text(field.label).Style(s.FontSize(em(captionSize)), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0)).IgnoreInput(true)
						if idx == 2 {
							infoHint(locales.TranslationLimitsNote())
						}
					})
					value := float64(0)
					if info != nil {
						value = float64(*field.get(info))
					}
					lobeNumberInput(&value, 0, 2147483647, 1, info == nil, func() { *field.get(info) = int(value); info.LimitsSource = "manual"; a.saveSettings() }).Label(field.label)
				})
			}
		})
	})
}

func (a *NativeApp) providerConnectionFields() {
	c := ui.Current()
	ui.Column().Key("provider-connection").Style(s.Grow(1), s.Gap(em(16))).Children(func() {
		ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(em(20)), s.GapY(em(16)), s.Align(s.Start)).Children(func() {
			designField(locales.TranslationProviderName(), func() ui.Element {
				p := a.settings.Provider()
				name := ""
				if p != nil {
					name = p.Name
				}
				return lobeTextInput(&name).Style(s.MinHeight(em(36))).Label(locales.TranslationProviderName()).Tooltip(name).Disabled(p == nil).OnChange(viewAction(func() { p.Name = name; a.saveSettings() }))
			})
			designField(locales.TranslationRequestLimit(), func() ui.Element {
				return lobeNumberInput(&a.settings.MaxRequests, 1, 10000, 1, false, a.saveSettings).Label(locales.TranslationRequestLimit())
			})
		})
		// Inputs reserve the same minimum line height for empty, CJK and Latin
		// values, so adding an account cannot move the shared settings shell.
		// Protocol names are product labels, not user content. Reserve a full
		// row so the selected API never becomes an ambiguous ellipsis.
		designField(locales.TranslationApi(), func() ui.Element {
			return idSelect(&a.settings.ProviderAPI, []option{{translator.APIChatCompletions, "OpenAI Chat Completions"}, {translator.APIResponses, "OpenAI Responses"}}).Label(locales.TranslationApi()).Disabled(a.settings.Provider() == nil).OnChange(viewAction(func() {
				a.modelChecks = nil
				a.saveSettings()
			}))
		})
		designField(locales.ProviderImageApi(), func() ui.Element {
			p := a.settings.Provider()
			value := ""
			if p != nil {
				value = p.ImageAPI
			}
			return idSelect(&value, imageProtocolOptions()).Label(locales.ProviderImageApi()).Tooltip(locales.ProviderImageApiHint()).Disabled(p == nil).OnChange(viewAction(func() {
				p.ImageAPI = value
				a.saveSettings()
			}))
		})
		designField(locales.TranslationEndpoint(), func() ui.Element {
			return lobeTextInput(&a.settings.ProviderURL).Style(s.MinHeight(em(36))).Placeholder(locales.TranslationEndpointPlaceholder()).Label(locales.TranslationEndpoint()).Tooltip(a.settings.ProviderURL).Disabled(a.settings.Provider() == nil).OnChange(viewAction(func() {
				a.providerKey, a.keyStatus, a.modelsError = "", "", ""
				a.providerKeyVisible = false
				a.modelsGeneration++
				a.modelsLoading = false
				a.modelChecks = nil
				if p := a.settings.Provider(); p != nil {
					p.Catalog = nil // invalidate discovery, not retained models or manual limits
				}
				a.saveSettings()
			}))
		})
		designField("API Key", func() ui.Element {
			// A shared native grid cell places the action inside the input.
			// Reserve text padding in this frame, without measuring prior bounds.
			var input ui.Element
			ui.Box().Style(s.Columns(s.Repeat(1, s.Fr(1)))).Children(func() {
				t := c.Theme()
				edit := textField(&a.providerKey).Password(!a.providerKeyVisible)
				input = edit.Style(s.ColumnStart(1), s.RowStart(1), s.MinHeight(em(36)), s.MinWidth(0), s.Padding(t.Space(1.5), em(40), t.Space(1.5), t.Space(2.5))).Placeholder(locales.TranslationKeyPlaceholder()).Label("API Key").Disabled(a.settings.Provider() == nil)

				label, glyph := locales.TranslationShowKey(), "eye"
				if a.providerKeyVisible {
					label, glyph = locales.TranslationHideKey(), "eye-off"
				}
				toolIcon(label, glyph).Style(s.ColumnStart(1), s.RowStart(1), s.JustifySelf(s.End), s.AlignSelf(s.Center), s.Width(em(28)), s.Height(em(28)), s.Margin(0, em(4)), s.Padding(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent)).Disabled(a.settings.Provider() == nil).OnClick(viewAction(a.toggleProviderKey))
			})
			return input
		}).Role(ui.RoleGroup).Label("API Key")
		ui.Row().Style(s.Gap(em(12)), s.Margin(em(8), 0, 0, 0), s.Align(s.Center)).Children(func() {
			muted(a.keyStatus).Style(s.FontSize(em(captionSize)), s.Grow(1))
			lobeButton(locales.TranslationDeleteKey()).Disabled(a.settings.Provider() == nil).OnClick(viewAction(func() {
				if err := security.DeleteKey(a.settings.CredentialScope()); err != nil {
					a.showError("provider-key", err.Error())
					return
				}
				a.clearError("provider-key")
				a.providerKey, a.keyStatus, a.modelsError = "", locales.TranslationKeyDeleted(), ""
				a.providerKeyVisible = false
				a.modelsGeneration++
				a.modelsLoading = false
				a.modelChecks = nil
			}))
			stylePrimaryDisabled(lobePrimaryButton(locales.TranslationSaveKey()), a.providerKey == "" || a.settings.ProviderURL == "").OnClick(viewAction(func() {
				if err := security.SaveKey(a.settings.CredentialScope(), a.providerKey); err != nil {
					a.showError("provider-key", err.Error())
					return
				}
				a.clearError("provider-key")
				a.recheckError()
				a.providerKey, a.keyStatus, a.modelsError = "", locales.TranslationKeySaved(), ""
				a.providerKeyVisible = false
				a.modelsGeneration++
				a.modelsLoading = false
				a.modelChecks = nil
				a.providerSettingsTab = 0
			}))
		})
	})
}

// Retrieve a saved credential only after an explicit reveal. Toggling keeps
// an unsaved draft intact and never writes a key into preferences or logs.
func (a *NativeApp) toggleProviderKey() {
	if !a.providerKeyVisible && a.providerKey == "" {
		key, err := security.ReadKey(a.settings.CredentialScope())
		if err != nil {
			a.showError("provider-key", err.Error())
			return
		}
		a.providerKey = key
	}
	a.clearError("provider-key")
	a.providerKeyVisible = !a.providerKeyVisible
}

// Language rules are independent of service credentials. Giving them their own
// settings page leaves room to actually edit a glossary without crowding keys.
func (a *NativeApp) translationRulesView() {
	settingsSoleGroup(locales.SettingsTranslationRules(), func() {
		settingsSurface(func() {
			designFieldError(locales.TranslationStyle(), a.profilesError, func() ui.Element {
				var sel ui.Element
				// Both actions carry their name: two bare icons beside an
				// empty select did not say what they act on.
				ui.Row().Style(s.Gap(em(8)), s.Wrap(true), s.Align(s.Center)).Children(func() {
					sel = a.styleSelect().Style(s.Grow(1), s.Basis(em(240)), s.MinWidth(0))
					ui.Row().Style(s.Gap(em(8)), s.NoShrink(true)).Children(func() {
						iconButton(locales.TranslationReloadStyles(), "rotate-cw").OnClick(viewAction(a.reloadTranslationProfiles))
						iconButton(locales.TranslationStyleFolder(), "folder-open").OnClick(viewAction(func() {
							path := filepath.Join(a.dataRoot, "translation-styles")
							if err := os.MkdirAll(path, 0700); err != nil {
								a.showError("style-folder", err.Error())
								return
							}
							if err := mygo.Shell.OpenPath(path); err != nil {
								a.showError("style-folder", err.Error())
							} else {
								a.clearError("style-folder")
							}
						}))
					})
				})
				return sel
			})
			designField(locales.TranslationGlossary(), func() ui.Element {
				return lobeTextArea(&a.settings.Glossary).Style(s.Height(em(180)), s.Padding(em(12)), s.Radius(em(8))).Label(locales.TranslationGlossary()).Placeholder(locales.TranslationGlossaryPlaceholder()).OnChange(viewAction(a.saveSettings))
			})
		})
	})
}

// styleSelect chooses the translation style: the same choice in the
// settings and where a translation starts.
func (a *NativeApp) styleSelect() ui.Element {
	options := []option{}
	for _, p := range a.translationProfiles {
		options = append(options, option{p.ID, profileName(p)})
	}
	return idSelect(&a.settings.TranslationProfile, options).Label(locales.TranslationStyle()).OnChange(viewAction(func() {
		a.profilesError = ""
		a.saveSettings()
	}))
}

// skillTools returns the subtitle skill's directory; subtitle checking runs in-process in Go.
func (a *NativeApp) skillTools() (root, worker string) {
	root = filepath.Join(a.resources, "srt-subtitle-translator")
	if value := os.Getenv("ONESUB_SKILL_ROOT"); value != "" {
		root = value
	}
	return root, ""
}

// translationFile is where a finished translation is saved: beside the
// subtitles, or the video, as lesson-zh.srt, or in the folder chosen for
// translations. "" when the project has no file to name it after.
func (a *NativeApp) translationFile() string {
	base := a.originalSubtitlePath()
	if base == "" && a.snapshot != nil {
		base = a.snapshot.Manifest.MediaPath
	}
	if base == "" {
		return ""
	}
	dir := a.settings.TranslationDir
	if dir == "" {
		dir = filepath.Dir(base)
	}
	stem := strings.TrimSuffix(filepath.Base(base), filepath.Ext(base)) + "-" + translationSuffix(a.settings.TargetLanguage)
	return filepath.Join(dir, stem+"."+a.trackFormats()[0])
}

// startTranslation translates the whole subtitle file at once, without a
// second confirmation: the service and model are the user's own settings.
// The list shows each subtitle's translation as the model writes it. The
// finished, checked translation becomes the translation track in one
// undoable step and is saved beside its source; one the checker finds
// errors in is kept in the project, unsaved. Checks remain available from
// the subtitle toolbar without interrupting the workbench.
func (a *NativeApp) startTranslation() {
	a.startTranslationConfigured(a.translationConfig())
}

func (a *NativeApp) startTranslationConfigured(config translator.Config) {
	if a.workbenchBusy() || a.snapshot == nil || !a.commitEdit(true) {
		return
	}
	prefs := a.settings
	task := &translationTask{ProjectID: a.snapshot.Manifest.ID, ProjectPath: a.snapshot.Path, Revision: a.snapshot.Revision, Source: a.snapshot.Document, Config: config, CredentialScope: prefs.CredentialScope(), Target: a.translationFile(), Format: a.trackFormats()[0], SavedHash: a.savedHash, SavedPath: a.savedPath}
	if p := prefs.Provider(); p != nil {
		task.ProviderName = p.Name
	}
	live := newTranslationLive()
	if config.OnlyMissing && a.taskTimes[timingTranslation] != nil {
		live.elapsed = a.taskTimes[timingTranslation].duration(time.Now())
	}
	a.executeTranslationTask(task, live)
}

// translationConfig freezes the same service, language and rules for whole-file
// translation and selected retranslation. Keys stay outside the stored config.
func (a *NativeApp) translationConfig() translator.Config {
	a.commitProviderModelInput()
	prefs := a.settings
	root, _ := a.skillTools()
	config := translator.Config{Endpoint: prefs.ProviderURL, API: prefs.ProviderAPI, Model: prefs.ProviderModel, TargetLanguage: prefs.TargetLanguage, SkillRoot: root, Glossary: prefs.Glossary, Domain3D: prefs.Domain3D, ProfileID: prefs.TranslationProfile, ProfilesDir: filepath.Join(a.dataRoot, "translation-styles"), OptimizeTimeline: prefs.OptimizeTimeline, MaxRequests: int(prefs.MaxRequests), CacheDir: filepath.Join(a.dataRoot, "cache", "translation")}
	// A new translation starts fresh, including after clearing the workbench.
	// Continue/recovery retains the saved task config and its cache scope.
	config.CacheScope = uuid.NewString()
	config.Concurrency, config.BatchSize = prefs.TranslationConcurrency, prefs.TranslationBatchSize
	config.Punctuation = prefs.TextPunctuation()
	config.AutoSpacing = prefs.AutoSpacing
	if info := prefs.ModelInfo(); info != nil {
		config.MaxOutputTokens = info.MaxOutputTokens
	}
	return config
}

func (a *NativeApp) showTranslationSetupError(scope string, err error) {
	a.showValidationError(scope, err, func() error { return translationReady(a.settings) })
}

func (a *NativeApp) executeTranslationTask(task *translationTask, live *translationLive) {
	if a.workbenchBusy() || a.snapshot == nil {
		return
	}
	if !a.commitEdit(true) {
		return
	}
	state := *a.snapshot
	key, err := security.ReadKey(task.CredentialScope)
	if err != nil {
		a.showTranslationSetupError(locales.ActionTranslate(), err)
		return
	}
	client, err := a.settings.NetworkProxy.HTTPClient(0)
	if err != nil {
		a.showTranslationSetupError(locales.ActionTranslate(), err)
		return
	}
	root, executable := a.skillTools()
	// Before a checkpoint, retry with the currently selected rebuild service
	// as well as the current translator. The task's timing mode stays frozen.
	if live.resume == nil && task.Config.OptimizeTimeline && !task.Config.OnlyMissing {
		prefs := a.settings
		prefs.OptimizeTimeline = true
		task.Config.Rebuild, task.RebuildScope, err = prefs.RebuildPhase()
		if err != nil {
			a.showTranslationSetupError(locales.ActionTranslate(), err)
			return
		}
	}
	config := task.Config
	config.Key, config.Resume, config.Client = key, live.resume, client
	if config.Resume != nil {
		config.Rebuild = nil // the frozen units need no second rebuild
	} else if config.Rebuild != nil {
		rebuild := *config.Rebuild
		if rebuild.Key, err = security.ReadKey(task.RebuildScope); err != nil {
			a.showTranslationSetupError(locales.ActionTranslate(), err)
			return
		}
		config.Rebuild = &rebuild
	}
	if err = a.rememberTranslationTask(task, live); err != nil {
		a.showError(locales.ActionTranslate(), err.Error())
		return
	}
	a.clearError("translation-recovery", "translation-save")
	baseRequests, baseInput, baseOutput := live.requests, live.input, live.output
	continuing := a.translationLive == live || config.OnlyMissing
	var progressErr error
	var stopTask context.CancelFunc
	var runClock *taskTiming
	config.Observe = func(ev translator.Event) {
		ev.Requests += baseRequests
		ev.Input += baseInput
		ev.Output += baseOutput
		elapsed := runClock.duration(time.Now())
		if err := writeTranslationRecord(task.ProjectPath, translationRecord{Event: &ev, Elapsed: &elapsed}, false); err != nil && progressErr == nil {
			progressErr = fmt.Errorf("%s", locales.TranslationProgressWriteError(err.Error()))
			if stopTask != nil {
				stopTask()
			}
		}
		a.update(func() {
			if a.translationLive == live {
				live.apply(ev)
			}
		})
	}
	a.translationLive = live
	a.translationTask = task
	live.stopped, live.retry, live.model = "", "", config.Model
	live.started = time.Now()
	a.changeSubtitleTab(1)
	a.translationRunning = true
	checker := translator.Checker{Executable: executable, SkillRoot: root, Scratch: a.worker.Scratch, Subtitle: a.worker}
	target, format := task.Target, task.Format
	a.runTranslation(continuing, locales.ActionTranslate(), func(ctx context.Context) (apply func(), runErr error) {
		runClock, _ = ctx.Value(taskTimingKey{}).(*taskTiming)
		ctx, stopTask = context.WithCancel(ctx)
		defer stopTask()
		defer func() {
			elapsed := runClock.duration(time.Now())
			record := translationRecord{Elapsed: &elapsed}
			if runErr != nil {
				record.Error = runErr.Error()
				if errors.Is(runErr, context.Canceled) {
					record.Error = locales.StatusCancelled()
				}
			}
			if err := writeTranslationRecord(task.ProjectPath, record, false); err != nil {
				if runErr != nil {
					runErr = fmt.Errorf("%s; %s", runErr, locales.TranslationProgressWriteError(err.Error()))
				} else {
					runErr = errors.New(locales.TranslationProgressWriteError(err.Error()))
				}
			}
		}()
		// Always translate the retained source, not a previous machine translation.
		// Locked hand edits stay in place and never enter the writable candidate set.
		source := task.Source
		source.Cues = append([]subtitle.Cue{}, source.Cues...)
		for i := range source.Cues {
			if !config.OnlyMissing && !source.Cues[i].TextLocked && !source.Cues[i].ReadOnly && source.Cues[i].Translated {
				source.Cues[i].Text = cueDisplayText(source.Cues[i], 0)
			}
		}
		result, err := translator.Translate(ctx, config, source)
		if progressErr != nil {
			return nil, progressErr
		}
		if writeErr := writeTranslationRecord(task.ProjectPath, translationRecord{Result: &result}, false); writeErr != nil {
			return nil, fmt.Errorf("%s", locales.TranslationProgressWriteError(writeErr.Error()))
		}
		if err != nil {
			return nil, err
		}
		a.update(func() { live.stage = "check" })
		var checks translator.Findings
		if config.OnlyMissing {
			ids := []string{}
			for _, cue := range source.Cues {
				if cue.MissingTranslation() && !cue.TextLocked {
					ids = append(ids, cue.ID)
				}
			}
			checks, err = checker.CheckSelected(ctx, source, result.Document, ids, config.TargetLanguage)
		} else {
			checks, err = checker.Check(ctx, source, result.Document, config.TargetLanguage, !result.Report.Rebuilt)
		}
		if err != nil {
			return nil, err
		}
		candidate := &translationCandidate{ProjectID: state.Manifest.ID, Revision: state.Revision, Result: result, Checks: checks}
		data, err := json.MarshalIndent(candidate, "", "  ")
		if err != nil {
			return nil, err
		}
		artifacts := filepath.Join(state.Path, "artifacts")
		if err = os.MkdirAll(artifacts, 0700); err != nil {
			return nil, err
		}
		if err = subtitle.Publish(filepath.Join(artifacts, "translation-"+uuid.NewString()+".json"), data); err != nil {
			return nil, err
		}
		// The file is written only for a translation without check errors.
		var file []byte
		if len(checks.Errors) == 0 && target != "" {
			if file, err = a.encodeTrack(ctx, result.Document, 1, format); err != nil {
				return nil, err
			}
		}
		return func() { a.applyTranslation(candidate, target, file) }, nil
	})
}

// applyTranslation makes a checked translation the translation track, as one
// undoable transaction, then saves it as a new file: an existing one is
// never overwritten. The store repeats the revision and lock checks.
func (a *NativeApp) applyTranslation(candidate *translationCandidate, target string, file []byte) {
	fail := func(detail string) {
		a.showError(locales.ActionTranslate(), locales.TranslationApplyError(detail))
		a.status = locales.StatusFailed()
		if a.translationLive != nil {
			a.translationLive.stopped = a.errorText
		}
	}
	if a.snapshot == nil || candidate.ProjectID != a.snapshot.Manifest.ID || candidate.Revision != a.snapshot.Revision {
		fail(locales.ErrTranslationStale())
		return
	}
	if _, err := a.store.ApplyTranslationDocument(uuid.NewString(), candidate.Revision, candidate.Result.Document, candidate.Skipped > 0); err != nil {
		fail(err.Error())
		return
	}
	state, err := a.store.Snapshot()
	if err != nil {
		fail(err.Error())
		return
	}
	a.clearError(locales.ActionTranslate(), "translation-save")
	a.setSnapshot(state)
	if candidate.Skipped > 0 {
		defer func() { a.status += locales.ListSeparator() + locales.TranslationSkipped(candidate.Skipped) }()
	}
	// The accepted project is now visible and editable. Keep its recovery
	// pointer until publishing finishes, in case the output write fails.
	a.translationLive = nil
	a.subtitleTab = 1
	// Keep preview and export on the accepted translation, never an implicit
	// source fallback. Users can explicitly switch to source or bilingual.
	a.settings.SubtitleOutput.Mode = "translation"
	a.saveSettings()
	a.loadDraft()
	a.translationCandidate = candidate
	a.translationCheckTab, a.translationIssueSelected, a.translationIssueQuery = reviewAllFindings, 0, ""
	a.translationIssueList = rowNavigation{}
	report, checks := candidate.Result.Report, candidate.Checks
	if len(checks.Errors) > 0 {
		a.completeTranslationRecovery()
		a.status = locales.TranslationDoneUnsaved(report.Translated, len(checks.Errors))
		return
	}
	if file == nil {
		a.completeTranslationRecovery()
		a.status = locales.TranslationDoneNoFile(report.Translated)
		return
	}
	stem := strings.TrimSuffix(filepath.Base(target), filepath.Ext(target))
	path, err := publishBeside(filepath.Dir(target), stem, strings.TrimPrefix(filepath.Ext(target), "."), file)
	if err != nil {
		a.showError("translation-save", err.Error())
		a.status = locales.TranslationDoneNoFile(report.Translated)
		return
	}
	a.markSaved(1, path)
	a.completeTranslationRecovery()
	a.lastOutput = path
	a.status = locales.TranslationDone(report.Translated, filepath.Base(path), len(checks.Warnings)+len(report.Warnings))
}

// imageProtocolOptions names each image protocol by the API it speaks.
func imageProtocolOptions() []option {
	labels := map[string]string{
		imagegen.OpenAIImages: "OpenAI Images",
		imagegen.Responses:    "OpenAI Responses (image_generation)",
		imagegen.ChatImage:    locales.ImageProtocolChat(),
		imagegen.Gemini:       "Google Gemini (generateContent)",
		imagegen.Imagen:       "Google Imagen (predict)",
	}
	options := make([]option, len(imagegen.Protocols))
	for i, p := range imagegen.Protocols {
		id := p
		if p == imagegen.OpenAIImages {
			id = ""
		}
		options[i] = option{id, labels[p]}
	}
	return options
}
