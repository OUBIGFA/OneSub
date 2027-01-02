package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

const (
	recognitionModelsTab = 10
	soundModelsTab       = 11
	voiceModelsTab       = 12
	modelTabsHeight      = 34
)

var modelSettingsTabs = []int{recognitionModelsTab, soundModelsTab, voiceModelsTab, comfyTab}

func isModelSettings(tab int) bool { return slices.Contains(modelSettingsTabs, tab) }

func (a *NativeApp) openWorkspaceModels() {
	switch a.studioPage {
	case soundPage:
		a.openSoundModels(false, "")
	case 2, 3:
		a.openSoundModels(true, "")
	default:
		a.openRecognitionModels(a.settings.AsrModel)
	}
}

func (a *NativeApp) openRecognitionModels(id string) {
	if id == "" {
		id = a.settings.AsrModel
	}
	a.settingsOpen, a.settingsTab, a.modelSelection = true, recognitionModelsTab, id
	a.modelCatalogFontSize = 0
}

func (a *NativeApp) openSoundModels(voice bool, id string) {
	a.settingsOpen, a.settingsTab = true, soundModelsTab
	if voice {
		a.settingsTab = voiceModelsTab
	}
	if id != "" {
		a.sound.manage = id
	}
	if a.win != nil && !a.sound.ready() {
		a.refreshSoundModels()
	}
}

func (a *NativeApp) modelSettings(height float32) {
	selected := slices.Index(modelSettingsTabs, a.settingsTab)
	segmentedFill(&selected, locales.StudioTranslate(), locales.StudioSound(), locales.ModelVoiceNodes(), "ComfyUI").
		Label(locales.ModelWorkspace()).Style(s.Height(em(modelTabsHeight)), s.NoShrink(true)).OnChange(viewAction(func() {
		switch tab := modelSettingsTabs[selected]; tab {
		case soundModelsTab, voiceModelsTab:
			a.openSoundModels(tab == voiceModelsTab, "")
		case recognitionModelsTab:
			a.openRecognitionModels(a.modelSelection)
		default:
			a.settingsTab = tab
		}
	}))
	switch a.settingsTab {
	case recognitionModelsTab:
		a.recognitionModelCatalog(height - em(modelTabsHeight+sectionGap))
	case soundModelsTab, voiceModelsTab:
		a.soundModelsView(a.settingsTab == voiceModelsTab)
	case comfyTab:
		a.comfySettings()
	}
}

// Opening settings must work before the first visit to Sounds. Read only
// the engine, models and voices without selecting a take or reloading a book.
func (a *NativeApp) refreshSoundModels() {
	p, root := &a.sound, a.dataRoot
	a.runSound(locales.SfxConnect(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		health, err := p.engine.Connect(ctx, root, c)
		if err != nil {
			return func() { p.health = soundbox.Health{} }, err
		}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		items, err := c.Models(ctx)
		if err != nil {
			return nil, err
		}
		var voices []soundbox.Entry
		if err := c.Do(ctx, "GET", "voices", nil, &voices); err != nil {
			return nil, err
		}
		return func() {
			p.health, p.models, p.voices = health, items, voices
			p.message = fmt.Sprintf("Soundbox %s · %s", health.Version, strings.ToUpper(health.Device))
			if a.audioTools() && !a.settingsOpen && !a.quitAfterTask {
				a.refreshSounds()
			}
		}, nil
	})
}

// Optional audio.cpp entries have a category before activation, but the
// live task is only available once Soundbox has enabled the model.
func voiceModel(m soundbox.Model) bool {
	return m.Task == "tts" || m.Task == "vc" || m.Category == "voice"
}

func (a *NativeApp) soundModelsView(voice bool) {
	p := &a.sound
	settingsPage(func() {
		if voice {
			a.cloningModelSettings()
		}
		settingsGroup("Soundbox", func() {
			settingsSurface(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(em(8)), s.MinHeight(em(32))).Children(func() {
					notice := p.message
					if p.failure != "" {
						notice = p.failure
					} else if !p.ready() && notice == "" {
						notice = locales.SfxStopped()
					}
					status := elidedText(notice).Style(s.Grow(1), s.MinWidth(0))
					if p.failure != "" {
						status.Style(s.TextColor(s.Palette.Danger))
					}
					if p.busy() {
						lobeProgress(p.progress).Style(s.Width(em(80))).Label(locales.StatusOwnerTask())
						svgToolIcon(locales.SfxStop(), lucide.Square(), em(26)).OnClick(viewAction(p.cancel))
					} else {
						toolIcon(locales.SfxRefresh(), "rotate-cw").OnClick(viewAction(a.refreshSoundModels))
					}
				})
				if !p.ready() {
					return
				}
				var opts []option
				for _, m := range p.models {
					if voiceModel(m) == voice {
						opts = append(opts, soundModelOption(m))
					}
				}
				if len(opts) == 0 {
					muted(locales.SfxNone())
					return
				}
				if !slices.ContainsFunc(opts, func(opt option) bool { return opt.ID == p.manage }) {
					p.manage = opts[0].ID
				}
				soundChoice(locales.SfxModel(), &p.manage, opts)
				m := p.model(p.manage)
				a.soundModelInfo(m, true)
				if m.Description != "" {
					muted(m.Description).Style(s.Wrap(true))
				}
			})
		})
		if !voice && p.ready() {
			settingsGroup(locales.SfxAssistant(), func() {
				settingsSurface(a.soundPromptModels)
			})
		}
	})
}

func (a *NativeApp) cloningModelSettings() {
	settingsGroup(locales.StudioVoiceClone(), func() {
		settingsSurface(func() {
			missing := dotsDownloads(a.dataRoot)
			var size int64
			for _, m := range missing {
				size += m.Size()
			}
			ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
				ui.Text(audiocppPins.Models[0].Label).Style(s.FontWeight(600), s.Grow(1))
				if len(missing) == 0 {
					metaPill(locales.ModelDownloaded(), pillSuccess)
				} else {
					lobeButton(locales.StudioDownloadModel()).Tooltip(locales.StudioDownloadModelHint(formatModelSize(size))).Disabled(a.modelDownloadActive(audiocppRuntimePin().ID) || a.modelDownloadActive(audiocppPins.Models[0].ID)).OnClick(viewAction(func() {
						for _, m := range missing {
							a.downloadModel(m)
						}
					}))
				}
			})
			for _, m := range missing {
				ui.Row().Key(m.ID).Style(s.Gap(em(8)), s.Align(s.Center), s.MinHeight(em(32))).Children(func() {
					elidedText(m.Files[0].Name).Style(s.Grow(1), s.MinWidth(0))
					dl := a.modelDownload(m.ID)
					switch {
					case dl.active():
						lobeProgress(dl.fraction()).Style(s.Width(em(80))).Label(locales.A11yModelDownloadProgress())
						metaPill(locales.ModelProgress(modelStageLabel(dl.stage), dl.percent()), pillAccent)
						lobeButton(locales.ModelCancelDownload()).OnClick(viewAction(func() { a.cancelModelDownload(m.ID) }))
					case dl != nil && dl.phase == modelDownloadFailed:
						metaPill(locales.ModelDownloadFailed(), pillDanger).Tooltip(dl.err)
					case dl != nil && dl.phase == modelDownloadCancelled:
						metaPill(locales.ModelDownloadCancelled(), pillWarning)
					default:
						muted(formatModelSize(m.Size()))
					}
				})
			}
		})
	})
}
