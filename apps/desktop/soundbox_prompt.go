package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	l "github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

type promptModel struct {
	ID, Name, License string
	Installed         bool
	Bytes             int64 `json:"size_bytes"`
}

type promptAssistant struct {
	Mode                 string
	Engine               struct{ Installed bool }
	Model                promptModel
	Catalog              []promptModel
	selected, suggestion string
	lyrics               bool
	form                 *soundForm
}

// Probe local model availability only on request. Normal sound-library refresh
// must not wait for upstream detection of optional inference servers.
func (a *NativeApp) readPromptModels() {
	p := &a.sound.assistant
	a.runSound(l.SfxAssistant(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		var status promptAssistant
		if err := c.Do(ctx, "GET", "llm/status", nil, &status); err != nil {
			return nil, err
		}
		return func() {
			p.Mode, p.Engine, p.Model, p.Catalog = status.Mode, status.Engine, status.Model, status.Catalog
			if p.selected == "" {
				p.selected = p.Model.ID
			}
		}, nil
	})
}

func (a *NativeApp) soundPromptModels() {
	p := &a.sound.assistant
	busy := a.sound.busy()
	stepHeading(2, l.SfxAssistant())
	soundButton(l.SfxAssistantCheck(), busy, a.readPromptModels)
	if len(p.Catalog) == 0 {
		return
	}
	var opts []option
	var selected promptModel
	for _, m := range p.Catalog {
		opts = append(opts, option{m.ID, m.Name})
		if m.ID == p.selected {
			selected = m
		}
	}
	soundChoice(l.SfxModel(), &p.selected, opts)
	if selected.ID == "" {
		return
	}
	muted(fmt.Sprintf("%s · %.2f GB", selected.License, float64(selected.Bytes)/1e9))
	install := func(path string) {
		a.runSound(l.SfxDownload(), func(ctx context.Context, c soundbox.Client) (func(), error) {
			if _, err := c.Run(ctx, path, nil, a.soundProgress); err != nil {
				return nil, err
			}
			return a.readPromptModels, nil
		})
	}
	soundRow(func() {
		if !p.Engine.Installed {
			soundButton(l.SfxAssistantInstall(), busy, func() { install("llm/engine/install") })
		}
		if !selected.Installed {
			soundButton(l.SfxDownload(), busy, func() { install("llm/models/" + url.PathEscape(selected.ID) + "/download") })
		}
		if p.Engine.Installed && selected.Installed {
			active := p.Mode == "managed" && p.Model.ID == selected.ID
			inlineSwitch(&active, l.SfxAssistantUse()).Disabled(busy).OnChange(viewAction(func() {
				mode := "off"
				if active {
					mode = "managed"
				}
				a.runSound(l.SfxAssistant(), func(ctx context.Context, c soundbox.Client) (func(), error) {
					if err := c.Do(ctx, "PATCH", "settings", soundbox.Body{"llm_mode": mode, "llm_model": selected.ID}, nil); err != nil {
						return nil, err
					}
					return a.readPromptModels, nil
				})
			}))
		}
	})
}

func (a *NativeApp) soundPromptTools(f *soundForm, mode string, m soundbox.Model) {
	p := &a.sound.assistant
	run := func(lyrics bool) {
		input, model := strings.TrimSpace(f.Prompt), m.ID
		a.runSound(l.SfxAssistant(), func(ctx context.Context, c soundbox.Client) (func(), error) {
			var settings struct {
				Mode string `json:"llm_mode"`
			}
			if err := c.Do(ctx, "GET", "settings", nil, &settings); err != nil {
				return nil, err
			}
			if settings.Mode != "managed" {
				return nil, errors.New(l.SfxAssistantHint())
			}
			var out struct {
				Variations []string
				Lyrics     string
			}
			path, body := "enhance", soundbox.Body{"prompt": input, "model": model, "category": mode, "n": 1}
			if lyrics {
				path, body = "enhance/lyrics", soundbox.Body{"theme": input}
			}
			if err := c.Do(ctx, "POST", path, body, &out); err != nil {
				return nil, err
			}
			text := out.Lyrics
			if !lyrics && len(out.Variations) > 0 {
				text = out.Variations[0]
			}
			if strings.TrimSpace(text) == "" {
				return nil, errors.New(l.SfxNone())
			}
			return func() { p.form, p.lyrics, p.suggestion = f, lyrics, text }, nil
		})
	}
	soundRow(func() {
		disabled := a.sound.busy() || strings.TrimSpace(f.Prompt) == ""
		soundButton(l.SfxEnhance(), disabled, func() { run(false) })
		if m.Supports["lyrics"] {
			soundButton(l.SfxDraftLyrics(), disabled, func() { run(true) })
		}
	})
	if p.form == f && p.suggestion != "" {
		ui.Text(p.suggestion)
		soundRow(func() {
			soundButton(l.SfxUse(), a.sound.busy(), func() {
				if p.lyrics {
					f.Lyrics = p.suggestion
				} else {
					f.Prompt = p.suggestion
				}
				p.suggestion = ""
			})
			soundButton(l.ActionCancel(), false, func() { p.suggestion = "" })
		})
	}
}
