package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	l "github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func soundOptions(ids, labels string) []option {
	names := strings.Split(labels, ",")
	var out []option
	for i, id := range strings.Split(ids, ",") {
		out = append(out, option{id, names[i]})
	}
	return out
}

func soundModes() []option {
	return []option{{"sfx", l.StudioSound()}, {"music", l.SfxMusic()}, {"sep", l.SfxSep()}, {"asr", l.SfxAsr()}, {"edit", l.SfxEdit()}, {"mixer", l.SfxMixer()}, {"clip", l.SfxPanelClip()}, {"midi", l.SfxMidi()}, {"studio", l.SfxStudio()}, {"export", l.SfxExportPreset()}, {"models", l.SfxModels()}, {"jobs", l.SfxJobs()}, {"trash", l.SfxTrash()}}
}
func dubModes() []option {
	return []option{{"", l.SfxDubLines()}, {"tts", l.SfxSpeech()}, {"vc", l.SfxConvert()}, {"voices", l.SfxVoices()}, {"dialogue", l.SfxDialogue()}, {"books", l.SfxBooks()}, {"models", l.SfxModels()}, {"jobs", l.SfxJobs()}, {"trash", l.SfxTrash()}}
}
func (a *NativeApp) voiceTools() bool {
	return a.studioPage == 2 && a.production.graph.Sound != nil && a.production.graph.Sound.VoiceMode != ""
}
func (a *NativeApp) audioTools() bool { return a.studioPage == soundPage || a.voiceTools() }
func (a *NativeApp) dubSwitcher() {
	d := a.soundDraft()
	idSelect(&d.VoiceMode, dubModes()).Label(l.SfxDubTools()).Style(style.Width(em(162))).OnChange(viewAction(func() {
		a.production.closeMonitor()
		if d.VoiceMode != "" && a.win != nil {
			a.refreshSounds()
		}
	}))
}
func (a *NativeApp) soundAction() {
	if a.sound.busy() {
		toolIcon(l.SfxStop(), "pause").OnClick(viewAction(a.sound.cancel))
	}
	if a.voiceTools() {
		a.dubSwitcher()
		return
	}
	a.productionAction()
}

func soundRow(body func()) {
	ui.Row().Style(style.Gap(em(8)), style.Align(style.Center), style.Wrap(true), style.MinWidth(0)).Children(body)
}
func soundButton(label string, disabled bool, fn func()) {
	lobeButton(label).Disabled(disabled).OnClick(viewAction(fn))
}
func soundText(label string, value *string, placeholder string, multi bool) {
	designField(label, func() ui.Element {
		if multi {
			return lobeTextArea(value).Label(label).Placeholder(placeholder).Style(style.Height(em(98)), style.Width(style.Fill))
		}
		return lobeTextInput(value).Label(label).Placeholder(placeholder).Style(style.Width(style.Fill))
	})
}
func soundNumber(label string, v *float64, min, max, step float64, changed ...func()) {
	designField(label, func() ui.Element {
		return lobeNumberInput(v, min, max, step, false, changed...).Label(label).Style(style.Width(style.Fill))
	}).Style(style.Grow(1), style.Basis(0), style.MinWidth(em(124)))
}
func soundChoice(label string, v *string, opts []option) ui.Element {
	return designField(label, func() ui.Element { return idSelect(v, opts, l.SfxBlank()).Label(label).Style(style.Width(style.Fill)) })
}

func (a *NativeApp) soundWorkspace(look studio) {
	p, d := &a.sound, a.soundDraft()
	w, _ := a.workspaceSize()
	voice := a.voiceTools()
	mode := d.Mode
	if voice {
		mode = d.VoiceMode
	}
	def := max(em(312), min(em(404), w*.31))
	if p.split <= 0 {
		p.split = def
	}
	studioSplit(false, false, &p.split, panelGap, def, ui.SplitLimits{FirstMin: em(310), SecondMin: em(380)}, func() {
		studioPane(look, func() {
			ui.Row().Style(style.Padding(em(6), em(10)), style.Align(style.Center), style.Gap(em(6)), style.NoShrink(true)).Children(func() {
				if !voice {
					segments(&p.tab, []string{l.SfxLibrary(), l.StudioMedia(), l.StudioMonitor()}, nil, false).Label(l.SfxTools())
				} else {
					studioHeading(l.SfxLibrary(), "soundwave")
				}
			})
			tab := p.tab
			if voice {
				tab = 0
			}
			switch tab {
			case 1:
				a.mediaBin(look, false, p.split)
			case 2:
				a.monitor(look, p.split)
			default:
				a.soundLibraryView(look, d)
			}
		})
	}, func() {
		studioPane(look, func() {
			ui.Column().Style(style.Padding(em(12), em(16)), style.Gap(em(8)), style.NoShrink(true)).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(em(10))).Children(func() {
					if voice {
						for _, v := range dubModes() {
							if mode == v.ID {
								stepHeading(1, v.Label)
							}
						}
						ui.Box().Style(style.Grow(1))
					} else {
						stepHeading(1, l.SfxMode())
						idSelect(&d.Mode, soundModes()).Label(l.SfxMode()).Style(style.Grow(1), style.MinWidth(0)).OnChange(viewAction(func() {
							if d.Mode != "midi" {
								p.midi.stopInputs()
							}
						}))
					}
					toolIcon(l.SfxRefresh(), "rotate-cw").Disabled(p.busy()).OnClick(viewAction(a.refreshSounds))
				})
				if p.failure != "" {
					ui.Text(p.failure).Style(style.TextColor(style.Palette.Danger), style.MinWidth(0), style.SingleLine(true)).Tooltip(p.failure)
				} else if p.message != "" && p.ready() || p.busy() {
					elidedText(p.message).Style(style.TextColor(style.Palette.TextMuted))
				}
				if p.busy() {
					lobeProgress(p.progress).Style(style.Width(style.Fill))
				}
			})
			studioScroll(func() {
				switch {
				case mode == "clip":
					a.clipInspector()
				case mode == "mixer":
					a.soundMixer()
				case !p.ready():
					if p.busy() {
						muted(l.SfxSetupHint())
					} else {
						soundButton(l.SfxRefresh(), false, a.refreshSounds)
					}
				case mode == "export":
					a.soundExportView()
				case mode == "midi":
					a.soundMidiView(d)
				case mode == "edit":
					a.soundEditView(d)
				case mode == "studio" || mode == "books" || mode == "dialogue":
					a.soundStudioView(d)
				case mode == "jobs" || mode == "trash":
					a.soundActivity(d, mode)
				case mode == "voices":
					a.soundVoiceView(d)
				case mode == "models":
					a.soundModelsView()
				default:
					a.soundCreateView(d, mode)
				}
			})
		})
	}, nil)
}

func (a *NativeApp) soundLibraryView(look studio, d *soundDraft) {
	p := &a.sound
	busy := p.busy() || !p.ready()
	if p.sort == "" {
		p.sort = "newest"
	}
	ui.Column().Style(style.Padding(em(4), em(12), em(8)), style.Gap(em(6)), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(em(6))).Children(func() {
			lobeTextInput(&p.query).Label(l.SfxSearch()).Placeholder(l.SfxSearch()).Style(style.Grow(1), style.MinWidth(0), style.Basis(0))
			lobeTextInput(&p.tag).Label(l.SfxTag()).Placeholder(l.SfxTag()).Style(style.Width(em(92)))
			toolIcon(l.SfxFind(), "text-search").Disabled(busy).OnClick(viewAction(func() { a.soundLibrary(true) }))
		})
		ui.Row().Style(style.Align(style.Center), style.Gap(em(8))).Children(func() {
			idSelect(&p.sort, soundOptions("newest,oldest,longest,shortest,name", l.SfxSorts())).Style(style.Grow(1), style.MinWidth(0)).Label(l.SfxSort()).Disabled(busy).OnChange(viewAction(func() { a.soundLibrary(true) }))
			inlineSwitch(&p.favorites, l.SfxFavorites()).Disabled(busy).OnChange(viewAction(func() { a.soundLibrary(true) }))
		})
	})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Padding(em(4), scrollbarLane(), em(8), em(8)), style.Gap(em(4))).Children(func() {
			if len(p.library.Items) == 0 {
				text := l.SfxEmpty()
				if p.query != "" || p.tag != "" || p.favorites {
					text = l.SfxNone()
				}
				if !p.ready() {
					text = l.SfxStopped()
				}
				muted(text).Style(style.Padding(em(12)))
			}
			mediaIDs := map[string]string{}
			for _, n := range a.production.graph.Nodes {
				if n.Kind == "media" && n.SoundID != "" && a.production.assets[n.ID] != nil {
					mediaIDs[n.SoundID] = n.ID
				}
			}
			for _, s := range p.library.Items {
				row := ui.ButtonBase().Key(s.ID).Label(s.Name).Style(style.Width(style.Fill), style.Justify(style.Start), style.Align(style.Center), style.Gap(em(8)), style.Padding(em(8), em(12)), style.Radius(em(7)), style.MinWidth(0), style.Hover(style.Background(style.Palette.SurfaceHover)), style.Cursor(style.CursorPointer))
				if s.ID == d.Selected {
					row.Style(style.Background(look.selected)).AccessSelected(true)
				}
				if a.timelineWorkspace() && !a.editActionBusy() {
					if id := mediaIDs[s.ID]; id != "" {
						row.Drag(binItem{id: id})
					} else if !busy {
						row.Drag(binItem{soundID: s.ID})
					}
				}
				row.OnClick(viewAction(func() {
					if p.selected.ID != s.ID {
						a.production.closeMonitor()
					}
					p.selectTake(d, s)
				})).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Basis(0), style.Gap(em(4))).Children(func() {
						elidedText(s.Name).Style(style.FontWeight(600))
						label := s.Model
						if len(s.Tags) > 0 {
							label = strings.Join(s.Tags, " · ")
						}
						if s.Favorite {
							label = l.SfxFavorite() + " · " + label
						}
						elidedText(label).Style(style.TextColor(style.Palette.TextMuted), style.FontSize(em(captionSize)))
					})
					ui.Text(fmt.Sprintf("%.2f s", s.Duration)).Style(style.NoShrink(true), style.FontFeatures("tnum"))
				})
			}
		})
	})
	ui.Column().Style(style.Padding(em(6), em(12)), style.Gap(em(5)), style.NoShrink(true)).Children(func() {
		if p.offset > 0 || p.library.Total > 50 {
			soundRow(func() {
				toolIcon(l.SfxPrevious(), "chevron-left").Disabled(busy || p.offset == 0).OnClick(viewAction(func() { p.offset = max(0, p.offset-50); a.soundLibrary(false) }))
				muted(fmt.Sprintf("%d / %d", p.offset/50+1, (p.library.Total+49)/50))
				toolIcon(l.SfxNext(), "chevron-right").Disabled(busy || p.offset+50 >= p.library.Total).OnClick(viewAction(func() { p.offset += 50; a.soundLibrary(false) }))
			})
		}
		s := p.selected
		if s.ID == "" {
			return
		}
		if q := s.QA; q != nil {
			info := q.Verdict + "  " + strings.Join(q.Reasons, ", ")
			if q.LUFS != nil {
				info += fmt.Sprintf(" · %.1f LUFS", *q.LUFS)
			}
			if q.Peak != nil {
				info += fmt.Sprintf(" · %.1f dBTP", *q.Peak)
			}
			line := elidedText(info)
			if q.Verdict != "pass" {
				line.Style(style.TextColor(style.Palette.Danger))
			}
		}
		soundRow(func() {
			glyph := "play"
			if player := a.production.monitorPlayer; player != nil && player.Playing() {
				glyph = "pause"
			}
			toolIcon(l.SfxPreview(), glyph).Disabled(busy).OnClick(viewAction(a.soundPreview))
			fav := s.Favorite
			inlineSwitch(&fav, l.SfxFavorite()).Disabled(busy).OnChange(viewAction(func() { a.soundChange("PATCH", "sounds/"+url.PathEscape(s.ID), soundbox.Body{"favorite": fav}, nil) }))
			toolIcon(l.SfxEdit(), "sliders-horizontal").OnClick(viewAction(func() {
				d.Mode = "edit"
				if a.voiceTools() {
					a.studioPage = soundPage
					a.workspaceChanged()
				}
			}))
			toolIcon(l.SfxExport(), "file-down").Disabled(busy).OnClick(viewAction(func() { a.useSound("export") }))
			toolIcon(l.SfxRetain(), "trash-2").Disabled(busy).OnClick(viewAction(func() {
				a.soundChange("DELETE", "sounds/"+url.PathEscape(s.ID), nil, func(soundbox.Entry) { p.selectTake(d, soundbox.Sound{}); a.production.closeMonitor() })
			}))
		})
		soundRow(func() {
			soundButton(l.SfxToBin(), busy || a.editActionBusy(), func() { a.useSound("bin") })
			soundButton(l.SfxToTrack(), busy || a.editActionBusy(), func() { a.useSound("track") })
		})
	})
}
func (p *soundPanel) modelOptions(mode string) []option {
	var out []option
	for _, m := range p.models {
		if mode != "" {
			if mode == "sfx" || mode == "music" {
				if m.Category != mode {
					continue
				}
			} else if m.Task != mode {
				continue
			}
			if (mode == "tts" || mode == "vc") && (m.Metered || m.Provider != "local") {
				continue
			}
		}
		label := m.Name
		if !m.Enabled {
			label += " · " + l.SfxDisabled()
		}
		if m.Metered {
			label += " · " + l.SfxMetered()
		}
		out = append(out, option{m.ID, label})
	}
	return out
}
func (p *soundPanel) voiceOptions(model string, cloneOnly bool) []option {
	opts := []option{{"", l.SfxDefault()}}
	for _, v := range p.voices {
		if cloneOnly && v.Kind == "builtin" {
			continue
		}
		if model != "" && v.Kind == "builtin" && v.Model != model {
			continue
		}
		opts = append(opts, option{v.ID, v.Name})
	}
	if !cloneOnly {
		for _, v := range p.model(model).Voices {
			opts = append(opts, option{"builtin:" + v, v})
		}
	}
	return opts
}
func (a *NativeApp) soundModelInfo(m soundbox.Model, manage bool) bool {
	p := &a.sound
	if m.ID == "" {
		return false
	}
	status := m.Status
	switch status {
	case "":
		status = l.SfxDisabled()
	case "not_installed":
		status = l.SfxMissing()
	case "needs_runtime":
		status = l.SfxNeedsRuntime()
	case "incomplete":
		status = l.SfxIncomplete()
	case "error":
		status = l.SfxUnavailable()
	case "downloading":
		status = l.ModelStageDownload()
	case "installed", "loaded":
		status = l.SfxReady()
	}
	soundRow(func() {
		metaPill(status, pillAccent)
		if !m.Verified && m.Provider != "endpoint" {
			muted(l.SfxVerify())
		}
		if strings.HasPrefix(m.License.URL, "https://") {
			lobeQuietButton(m.License.Name).Tooltip(m.License.Note).OnClick(viewAction(func() { ui.Current().OpenURL(m.License.URL) }))
		} else {
			muted(m.License.Name)
		}
	})
	if m.Metered {
		ui.Text(l.SfxMetered()).Style(style.TextColor(style.Palette.Danger))
	}
	if m.Error != "" {
		ui.Text(m.Error).Style(style.TextColor(style.Palette.Danger))
	}
	if !m.Enabled {
		soundButton(l.SfxEnable(), p.busy(), func() { a.soundEnable(m.ID) })
		return false
	}
	switch m.Status {
	case "needs_runtime", "not_installed", "incomplete":
		if m.License.Note != "" {
			muted(m.License.Note)
		}
		action := l.SfxDownload()
		if m.Status == "needs_runtime" {
			action = l.SfxInstallEngine()
		} else if m.Status == "incomplete" {
			action = l.SfxRepair()
		}
		soundButton(action, p.busy(), func() { a.soundModelDownload(m) })
		return false
	case "downloading", "error", "":
		return false
	}
	if manage && m.Provider == "local" {
		path := "models/" + url.PathEscape(m.ID)
		soundRow(func() {
			soundButton(l.SfxLoad(), p.busy() || m.Status == "loaded", func() { a.soundChange("POST", path+"/load", nil, nil) })
			soundButton(l.SfxUnload(), p.busy() || m.Status != "loaded", func() { a.soundChange("POST", path+"/unload", nil, nil) })
			if !m.Metered && (m.Task == "gen" || m.Task == "tts") && !m.RequiresReference {
				soundButton(l.SfxSelfTest(), p.busy(), func() {
					a.runSound(l.SfxSelfTest(), func(ctx context.Context, c soundbox.Client) (func(), error) {
						var report struct {
							OK            bool
							Device, Error string
							Elapsed       float64 `json:"elapsed_s"`
						}
						if err := c.Do(ctx, "POST", path+"/selftest", nil, &report); err != nil {
							return nil, err
						}
						if !report.OK {
							return nil, fmt.Errorf("%s: %s", m.Name, report.Error)
						}
						return func() { p.message = fmt.Sprintf("%s · %s · %.2f s", m.Name, report.Device, report.Elapsed) }, nil
					})
				})
			}
			soundButton(l.SfxDeleteWeights(), p.busy(), func() { a.confirmSoundRemoval(path+"/weights", l.SfxDeleteWeights(), m.Name, nil) })
		})
	}
	return true
}
func (a *NativeApp) soundModelsView() {
	p := &a.sound
	if p.manage == "" && len(p.models) > 0 {
		p.manage = p.models[0].ID
	}
	soundChoice(l.SfxModel(), &p.manage, p.modelOptions(""))
	m := p.model(p.manage)
	a.soundModelInfo(m, true)
	if m.Description != "" {
		muted(m.Description)
	}
	a.soundPromptModels()
}
func (a *NativeApp) soundCreateView(d *soundDraft, mode string) {
	p := &a.sound
	f := d.modeForm(mode)
	opts := p.modelOptions(mode)
	if f.Model == "" {
		for _, opt := range opts {
			if m := p.model(opt.ID); m.Enabled && !m.Metered {
				f.Model = opt.ID
				break
			}
		}
	}
	if len(opts) == 0 {
		muted(l.SfxNotReady())
		soundButton(l.SfxModels(), false, func() {
			if a.voiceTools() {
				d.VoiceMode = "models"
			} else {
				d.Mode = "models"
			}
		})
		return
	}
	stepHeading(2, l.SfxModel())
	idSelect(&f.Model, opts, l.SfxModel()).Label(l.SfxModel()).OnChange(viewAction(func() {
		f.Steps, f.CFG, f.Edit = "", "", ""
		f.Duration = 0
		if mode == "tts" || mode == "vc" {
			d.Voice = ""
		}
	}))
	m := p.model(f.Model)
	ready := a.soundModelInfo(m, false)
	disabled := !ready || p.busy()
	switch mode {
	case "sfx", "music":
		stepHeading(3, l.SfxPrompt())
		hint := l.SfxPromptHint()
		if mode == "music" {
			hint = l.SfxMusicHint()
		}
		lobeTextArea(&f.Prompt).Label(l.SfxPrompt()).Placeholder(hint).Style(style.Height(em(104)), style.Width(style.Fill))
		a.soundPromptTools(f, mode, m)
		disabled = disabled || strings.TrimSpace(f.Prompt) == ""
		if m.Supports["lyrics"] {
			soundText(l.SfxLyrics(), &f.Lyrics, "", true)
		}
		if m.Supports["negative_prompt"] {
			soundText(l.SfxNegative(), &f.Negative, "", false)
		}
		if f.Duration <= 0 {
			f.Duration = m.Defaults.Duration
			if f.Duration <= 0 {
				f.Duration = 5
			}
		}
		if f.Variations <= 0 {
			f.Variations = 1
		}
		limit := m.MaxDuration
		if limit <= 0 || f.Edit == "extend" {
			limit = 300
		}
		edits := []option{{"", l.SfxNew()}}
		for _, o := range []option{{"extend", l.SfxExtend()}, {"cover", l.SfxCover()}, {"repaint", l.SfxRepaint()}} {
			if m.Supports[o.ID] {
				edits = append(edits, o)
			}
		}
		if len(edits) > 1 {
			idSelect(&f.Edit, edits).Label(l.SfxOp()).OnChange(viewAction(func() { f.Loop = false; f.Strength = 0.5; f.End = p.selected.Duration }))
		}
		if f.Edit != "" && d.Selected == "" {
			muted(l.SfxChoose())
			disabled = true
		}
		soundRow(func() {
			soundNumber(l.SfxDuration(), &f.Duration, 0.1, limit, 0.1)
			soundNumber(l.SfxVariations(), &f.Variations, 1, 4, 1)
		})
		if f.Edit == "repaint" {
			soundRow(func() { soundNumber(l.SfxStart(), &f.Start, 0, 300, 0.1); soundNumber(l.SfxEnd(), &f.End, 0, 300, 0.1) })
		}
		if f.Edit == "cover" || f.Edit == "repaint" {
			soundNumber(l.SfxStrength(), &f.Strength, 0, 1, .05)
		}
		if f.Edit == "" {
			preferenceSwitch(&f.Loop, l.SfxLoop())
		}
		soundRow(func() {
			for _, param := range []struct {
				key, label string
				value      *string
			}{{"seed", l.SfxSeed(), &f.Seed}, {"steps", l.SfxSteps(), &f.Steps}, {"cfg", l.SfxCfg(), &f.CFG}} {
				if !m.Supports[param.key] {
					continue
				}
				designField(param.label, func() ui.Element { return lobeTextInput(param.value).Label(param.label).Placeholder(l.SfxDefault()) }).Style(style.Basis(0), style.Grow(1), style.MinWidth(em(120)))
			}
		})
		soundText(l.SfxName(), &f.Name, "", false)
		soundText(l.SfxTags(), &f.Tags, "", false)
	case "tts", "vc":
		disabled = disabled || m.Provider != "local" || m.Metered
		soundChoice(l.SfxVoice(), &d.Voice, p.voiceOptions(m.ID, mode == "vc"))
		if mode == "tts" {
			soundText(l.SfxScript(), &d.Script, "", true)
			soundButton(l.SfxFromCues(), !a.hasSubtitleTracks(), func() {
				lines := []string{}
				for _, cue := range a.activeDocument().Cues {
					lines = append(lines, strings.ReplaceAll(cue.Text, "\n", " "))
				}
				d.Script = strings.Join(lines, "\n")
			})
			disabled = disabled || strings.TrimSpace(d.Script) == ""
		} else {
			disabled = disabled || d.Voice == ""
		}
	case "sep":
		soundText(l.SfxStemKeep(), &d.Stems, "vocals, drums, bass", false)
		preferenceSwitch(&d.Merge, l.SfxMerge())
	case "asr":
		soundText(l.SfxLanguage(), &d.Language, "", false)
		soundText(l.SfxTranscript(), &d.Recognition.Prompt, "", true)
	}
	if mode == "vc" || mode == "sep" || mode == "asr" {
		if d.Selected == "" {
			muted(l.SfxChoose())
			disabled = true
		}
		soundButton(l.SfxFromMedia(), a.mediaPath == "" || p.busy(), func() { a.soundImport([]string{a.mediaPath}) })
	}
	label := l.SfxRun()
	if m.Metered {
		label = l.SfxConsent()
	}
	primaryPillButton(label, "play").Disabled(disabled).OnClick(viewAction(a.generateSound))
}

func (a *NativeApp) soundActivity(d *soundDraft, mode string) {
	p := &a.sound
	if mode == "trash" {
		if len(p.trash) == 0 {
			muted(l.SfxNoTrash())
		}
		for _, v := range p.trash {
			elidedText(v.Name)
			soundButton(l.SfxRestore(), p.busy(), func() {
				a.soundChange("POST", "trash/"+url.PathEscape(v.Kind)+"/"+url.PathEscape(v.ID)+"/restore", nil, nil)
			})
		}
		return
	}
	if len(p.jobs) == 0 {
		muted(l.SfxNoJobs())
	}
	for _, j := range p.jobs {
		soundRow(func() { metaPill(j.Kind, pillAccent); elidedText(j.Status + " · " + j.Message) })
		if j.Error != "" {
			ui.Text(j.Error).Style(style.TextColor(style.Palette.Danger))
		}
		if j.Status == "running" || j.Status == "queued" {
			soundRow(func() {
				soundButton(l.SfxCancelTask(), p.busy(), func() { a.soundChange("POST", "jobs/"+url.PathEscape(j.ID)+"/cancel", nil, nil) })
				soundButton(l.SfxResume(), p.busy(), func() {
					a.runSound(j.Kind, func(ctx context.Context, c soundbox.Client) (func(), error) {
						done, err := c.Wait(ctx, j.ID, a.soundProgress)
						if err != nil {
							return nil, err
						}
						return a.collectSounds(ctx, c, d, done, nil)
					})
				})
			})
		}
	}
}

func (a *NativeApp) openClipAudio(command string, idx int) {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || idx < 0 || idx >= len(p.clips) {
		return
	}
	cl := p.clips[idx]
	if cl.Input < 0 || cl.Input >= len(n.Inputs) {
		return
	}
	src := p.node(n.Inputs[cl.Input])
	if src == nil {
		return
	}
	d := a.soundDraft()
	switch command {
	case "midi":
		if src.Midi == nil || p.isLaneLocked(cl.Track) {
			return
		}
		m := &a.sound.midi
		m.stopInputs()
		m.remember(d.MIDI)
		d.MIDI = *midiFromSegment(src.Midi.segment())
		d.MIDI.Model, d.MIDI.Snap = src.Midi.Model, src.Midi.Snap
		m.resetRoll()
		d.Mode = "midi"
	case "audio-mixer":
		v, _ := p.trackCounts()
		a.sound.rack.Track = strconv.Itoa(cl.Track - laneMedia - v + 1)
		d.Mode = "mixer"
	case "edit-sound", "stems":
		d.Selected = src.SoundID
		a.sound.tab = 0
		d.Mode = "edit"
		if command == "stems" {
			d.Mode = "sep"
		}
	}
	a.studioPage = soundPage
	a.workspaceChanged()
}
