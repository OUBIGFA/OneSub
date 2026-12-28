package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

type providerModelDraft struct {
	provider, selected, text string
}

type providerModelCheck struct {
	running bool
	err     string
	elapsed time.Duration
}

// fetchProviderModels asks the configured endpoint what models it offers.
// A successful answer replaces the catalog and removes unavailable choices.
// A failed request leaves saved models and their selection intact.
func (a *NativeApp) fetchProviderModels() {
	if a.modelsLoading || a.win == nil || a.settings.ProviderURL == "" {
		return
	}
	// Snapshot the selected account only on this explicit command. Rendering
	// settings must never perform discovery or use a half-edited connection.
	a.commitProviderModelInput()
	a.settings.SyncProvider()
	endpoint := a.settings.ProviderURL
	providerID := a.settings.ActiveProvider
	a.modelsGeneration++
	generation := a.modelsGeneration
	a.modelChecks = nil
	key, err := security.ReadKey(a.settings.CredentialScope())
	if err != nil {
		a.modelsError = err.Error()
		return
	}
	client, err := a.settings.NetworkProxy.HTTPClient(0)
	if err != nil {
		a.modelsError = err.Error()
		return
	}
	a.modelsLoading = true
	a.modelsError = ""
	go func() {
		items, err := translator.ModelCatalog(context.Background(), endpoint, key, client)
		a.update(func() {
			if a.settings.ProviderURL != endpoint || a.settings.ActiveProvider != providerID || a.modelsGeneration != generation {
				return
			}
			a.modelsLoading = false
			if err != nil {
				a.modelsError = err.Error()
				return
			}
			a.modelsError = ""
			a.settings.ReplaceProviderCatalog(items)
			a.modelEdit = providerModelDraft{}
			a.saveSettings()
		})
	}()
}

// Each model is probed without selecting or retaining it. Results belong only
// to this exact provider, endpoint, protocol and saved credential generation.
func (a *NativeApp) testProviderModel(id string) {
	if a.win == nil || id == "" || a.settings.Provider() == nil || a.settings.ProviderURL == "" {
		return
	}
	if previous := a.modelChecks[id]; previous != nil && previous.running {
		return
	}
	a.settings.SyncProvider()
	endpoint, api, providerID := a.settings.ProviderURL, a.settings.ProviderAPI, a.settings.ActiveProvider
	generation := a.modelsGeneration
	check := &providerModelCheck{running: true}
	if a.modelChecks == nil {
		a.modelChecks = map[string]*providerModelCheck{}
	}
	a.modelChecks[id] = check
	key, err := security.ReadKey(a.settings.CredentialScope())
	if err != nil {
		check.running, check.err = false, err.Error()
		return
	}
	client, err := a.settings.NetworkProxy.HTTPClient(0)
	if err != nil {
		check.running, check.err = false, err.Error()
		return
	}
	go func() {
		elapsed, err := translator.CheckModel(context.Background(), endpoint, api, id, key, client)
		a.update(func() {
			if a.settings.ActiveProvider != providerID || a.settings.ProviderURL != endpoint || a.settings.ProviderAPI != api || a.modelsGeneration != generation || a.modelChecks[id] != check {
				return
			}
			check.running, check.elapsed = false, elapsed
			if err != nil {
				check.err = err.Error()
			}
		})
	}()
}

func (a *NativeApp) providerSelectionChanged(id string) {
	a.commitProviderModelInput()
	if !a.settings.SelectProvider(id) {
		return
	}
	a.modelsGeneration++
	a.modelChecks = nil
	a.providerKey, a.keyStatus, a.modelsError = "", "", ""
	a.providerKeyVisible = false
	a.modelsLoading = false
	a.modelQuery = ""
	a.modelList.ScrollTo(0, s.Start)
	a.saveSettings()
}

func (a *NativeApp) addProvider() {
	a.settings.SyncProvider()
	id := uuid.NewString()
	a.settings.Providers = append(a.settings.Providers, settings.Provider{ID: id, Name: fmt.Sprintf("%s %d", locales.TranslationProvider(), len(a.settings.Providers)+1), API: translator.APIChatCompletions})
	a.providerSelectionChanged(id)
}

func (a *NativeApp) providerSelect() ui.Element {
	options := a.providerOptions()
	if len(options) == 0 {
		options = append(options, option{"", locales.WorkflowNoService()})
	}
	id := a.settings.ActiveProvider
	return idSelect(&id, options).Label(locales.TranslationProvider()).OnChange(viewAction(func() { a.providerSelectionChanged(id) }))
}

// rebuildModelOptions are the models kept for the rebuild provider, and the
// chosen one even when it is no longer kept.
func (a *NativeApp) rebuildModelOptions() []option {
	return a.keptModelOptions(a.settings.RebuildProvider, a.settings.RebuildModel)
}

// keptModelOptions are the models kept for provider, and chosen even when it
// is no longer kept.
func (a *NativeApp) keptModelOptions(provider, chosen string) []option {
	options := []option{}
	for _, p := range a.settings.Providers {
		if p.ID != provider {
			continue
		}
		for _, m := range p.Models {
			options = append(options, option{m.ID, m.ID})
		}
		if p.ID == a.settings.ActiveProvider && a.settings.ProviderModel != "" && !p.KeepsModel(a.settings.ProviderModel) {
			options = append(options, option{a.settings.ProviderModel, a.settings.ProviderModel})
		}
	}
	if chosen != "" && !slices.ContainsFunc(options, func(o option) bool { return o.ID == chosen }) {
		options = append(options, option{chosen, chosen})
	}
	return options
}

// providerOptions name the providers, numbered where two share a name.
func (a *NativeApp) providerOptions() []option {
	options := []option{}
	counts := map[string]int{}
	for _, p := range a.settings.Providers {
		counts[p.Name]++
	}
	for i, p := range a.settings.Providers {
		label := p.Name
		if label == "" {
			label = locales.TranslationProvider()
		}
		if counts[p.Name] > 1 {
			label += fmt.Sprintf(" (%d)", i+1)
		}
		options = append(options, option{p.ID, label})
	}
	return options
}

// Both surfaces share one editable Lobe field and its native dropdown.
// Typed drafts commit on Enter/blur; choosing a model commits immediately.
func (a *NativeApp) providerModelSelect() ui.Element {
	disabled := a.settings.Provider() == nil
	row := ui.Row().Key(a.settings.ActiveProvider).Style(
		s.Gap(em(4)), s.MinWidth(0), s.MinHeight(em(30)), s.Align(s.Center),
		s.Padding(0, em(6), 0, em(8)), s.Radius(em(6)),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Disabled(disabled)
	if a.modelEdit.provider != a.settings.ActiveProvider || a.modelEdit.selected != a.settings.ProviderModel {
		a.modelEdit = providerModelDraft{a.settings.ActiveProvider, a.settings.ProviderModel, a.settings.ProviderModel}
	}

	names := a.providerModelNames()
	row.Children(func() {
		v := ui.NewSignal(a.modelEdit.text)
		cb := ui.ComboboxBase(v)
		holdViewWhile(cb.Open)
		cb.Input.Placeholder(locales.TranslationModelPlaceholder()).
			OnSubmit(viewAction(a.commitProviderModelInput))
		cb.Input.Style(s.Grow(1), s.MinWidth(0), s.Padding(em(4), 0), s.Background(s.Transparent), s.BorderWidth(0)).
			Label(locales.TranslationModel()).Tooltip(a.modelEdit.text).
			OnChange(func() {
				a.modelEdit.text = v.Peek()
			}).
			OnFocus(func(focused bool) {
				if !focused {
					a.commitProviderModelInput()
				}
			})
		ui.ButtonBase().KeepFocus().Label(locales.TranslationSwitchModel()).Tooltip(locales.TranslationSwitchModel()).
			Disabled(disabled || len(names) == 0).
			Style(s.Width(em(20)), s.Height(em(24)), s.Padding(0), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(em(4)), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
			OnClick(func() {
				cb.Input.Focus()
				cb.SetOpen(!cb.Open())
			}).
			Children(func() {
				icon("chevron-down").Style(s.TextColor(s.Palette.TextMuted))
			})
		cb.Popup(func(panel ui.Element) {
			height := min(ui.Current().Size().Get().Height-em(40), em(320))
			panel.Style(s.Direction(s.Vertical), s.Overflow(s.Scroll), s.Padding(em(4), scrollbarLane(), em(4), em(4)), s.Background(studioColors().panel), s.Radius(em(8)), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.MaxHeight(height))
			ui.For(func() []string {
				q := strings.ToLower(strings.TrimSpace(cb.Filter()))
				if q == "" {
					return names
				}
				var matched []string
				for _, name := range names {
					if strings.Contains(strings.ToLower(name), q) {
						matched = append(matched, name)
					}
				}
				return matched
			}, func(name string) string { return name }, func(name string) {
				cb.Item(name).Role(ui.RoleListItem).Label(name).
					Style(s.Padding(em(6), em(10)), s.MinHeight(em(28)), s.Align(s.Center), s.Radius(em(5)), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(studioColors().selected))).
					OnClick(viewAction(func() {
						a.useProviderModel(name)
					})).
					Children(func() {
						elidedText(name).Style(s.Grow(1))
					})
			})
		})
	})
	return row
}

// Commit before switching accounts or starting a task too: those callbacks
// may run before the input observes its blur. A draft never crosses providers.
func (a *NativeApp) commitProviderModelInput() {
	edit := a.modelEdit
	if edit.provider == a.settings.ActiveProvider && edit.selected == a.settings.ProviderModel && edit.text != a.settings.ProviderModel {
		a.useProviderModel(edit.text)
	}
}

// Manual IDs remain available offline. Explicit successful discovery prunes
// expired choices; manually edited limits of surviving models take precedence.
func (a *NativeApp) providerModelCatalog() []translator.ModelInfo {
	p := a.settings.Provider()
	if p == nil {
		return nil
	}
	byID := map[string]translator.ModelInfo{}
	for _, info := range p.Catalog {
		byID[info.ID] = info
	}
	for _, info := range p.Models {
		byID[info.ID] = info
	}
	if id := a.settings.ProviderModel; id != "" {
		if _, exists := byID[id]; !exists {
			byID[id] = translator.ModelInfo{ID: id}
		}
	}
	items := make([]translator.ModelInfo, 0, len(byID))
	for _, info := range byID {
		items = append(items, info)
	}
	slices.SortFunc(items, func(x, y translator.ModelInfo) int { return strings.Compare(x.ID, y.ID) })
	return items
}

func (a *NativeApp) providerModelNames() []string {
	items := a.providerModelCatalog()
	names := make([]string, 0, len(items))
	// Only enabled models belong in the switcher. Discovery does not opt a
	// model into use; manual IDs remain enabled through the same saved list.
	for _, info := range items {
		if a.settings.Provider().KeepsModel(info.ID) {
			names = append(names, info.ID)
		}
	}
	return names
}

// Keeping a model and choosing it are distinct actions. Multi-select must
// never change the model a translation will use behind the user's back.
func (a *NativeApp) keepProviderModel(id string) {
	p := a.settings.Provider()
	if p == nil || id == "" {
		return
	}
	info := translator.ModelInfo{ID: id}
	for _, m := range a.providerModelCatalog() {
		if m.ID == id {
			info = m
			break
		}
	}
	p.KeepModel(info)
	a.saveSettings()
}

func (a *NativeApp) useProviderModel(id string) {
	if a.settings.Provider() == nil {
		return
	}
	id = strings.TrimSpace(id)
	a.settings.ProviderModel = id
	a.modelEdit = providerModelDraft{a.settings.ActiveProvider, id, id}
	if id == "" {
		a.saveSettings()
	} else {
		a.keepProviderModel(id)
	}
}

// dropProviderModel takes a model out of the kept ones. The model in use
// cannot be taken out: a provider without a model cannot translate.
func (a *NativeApp) dropProviderModel(id string) {
	p := a.settings.Provider()
	if p == nil || id == "" || p.Model == id {
		return
	}
	p.DropModel(id)
	a.saveSettings()
}

// providerModelLimits says the limits of the model in use, or of the model
// the user is looking at.
func providerModelLimits(info *translator.ModelInfo) (int, int, int) {
	if info == nil {
		return 0, 0, 0
	}
	return info.MaxInputTokens, info.MaxOutputTokens, info.ContextWindow
}

func (a *NativeApp) providerDeleteView() {
	if !a.providerDelete {
		return
	}
	confirmationDialog(func(choice int) {
		if choice != 1 {
			return
		}
		i := slices.IndexFunc(a.settings.Providers, func(p settings.Provider) bool { return p.ID == a.settings.ActiveProvider })
		if i < 0 {
			return
		}
		if err := security.DeleteKey(a.settings.CredentialScope()); err != nil {
			a.showError("provider-key", err.Error())
			return
		}
		a.clearError("provider-key")
		a.settings.Providers = slices.Delete(a.settings.Providers, i, i+1)
		a.settings.ActiveProvider, a.settings.ProviderURL, a.settings.ProviderModel = "", "", ""
		a.providerKey, a.keyStatus, a.modelsError = "", "", ""
		a.providerKeyVisible = false
		a.modelQuery, a.modelsLoading = "", false
		a.modelChecks = nil
		if len(a.settings.Providers) > 0 {
			a.providerSelectionChanged(a.settings.Providers[0].ID)
		} else {
			a.saveSettings()
		}
	}, &a.providerDelete, locales.TranslationDeleteProviderTitle(), locales.TranslationDeleteProviderNote(), locales.ActionCancel(), locales.TranslationDeleteProvider())
}

// The model directory is a native table: retention, model ID and use action
// have stable columns. Long identifiers elide in their own column, never push
// controls away, and keep their complete name and limits in a tooltip.
func (a *NativeApp) providerModelsView() {
	c := ui.Current()
	p := a.settings.Provider()
	items := a.providerModelCatalog()
	models := slices.DeleteFunc(items, func(info translator.ModelInfo) bool {
		return !strings.Contains(strings.ToLower(info.ID), strings.ToLower(strings.TrimSpace(a.modelQuery)))
	})
	// A provider lists dozens of models. The list fills the settings page
	// under the fixed rows, computed from the window in this frame, and its
	// grip lets the user drag it taller or shorter; that height is kept.
	// Fetching or filtering models never changes the page's size.
	vh := c.Size().Get().Height
	dialogHeight := min(max(vh*0.8, em(560)), em(960), vh-em(48))
	fill := max(em(200), dialogHeight-em(340))
	height := float32(a.settings.ModelListHeight)
	if height <= 0 {
		height = fill
	}
	resizableArea(&height, em(160), func() {
		a.settings.ModelListHeight = float64(height)
		a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(studioColors().well), s.Radius(em(8)), s.Overflow(s.Clip)).Label(locales.A11yModelCatalog()).Children(func() {
			if len(models) == 0 {
				label := locales.TranslationModelsEmpty()
				if a.modelQuery != "" {
					label = locales.TranslationModelsNoMatch()
				}
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(em(16))).Children(func() { muted(label).Style(s.TextAlign(s.Center)) })
				return
			}
			measure := func(labels ...string) float32 {
				width := float32(0)
				for _, label := range labels {
					w, _ := textExtent(0, ui.Span{Text: label})
					width = max(width, w)
				}
				return width + em(24)
			}
			statusWidth := measure(locales.TranslationModelInUse(), locales.TranslationUseModel(), locales.TranslationModelUnused())
			testWidth := measure(locales.TranslationTestModel(), locales.TranslationModelTesting(), locales.TranslationModelTestPassed(), locales.TranslationModelTestFailed())

			a.modelList.Label = func(i int) string { return models[i].ID }
			grid := ui.Table(rowIndices(len(models)), rowIndex, []ui.TableColumn{
				{Title: locales.TranslationKeep(), Width: measure(locales.TranslationKeep()), Fixed: true, Align: s.Center},
				{Title: locales.TranslationModel(), MinWidth: em(80), Fixed: true},
				{Title: locales.TranslationModelState(), Width: max(statusWidth+em(24), measure(locales.TranslationModelInUse(), locales.TranslationModelState())), Fixed: true, Align: s.Center},
				{Title: locales.TranslationModelConnection(), Width: max(testWidth+em(24), measure(locales.TranslationModelConnection())), Fixed: true, Align: s.Center},
				// MyGo scrollbars overlay their content. A native empty column
				// reserves a stable gutter in both the header and every row.
				{ID: "scrollbar-gutter", Width: em(20), Fixed: true},
			}, func(i, col int) {
				info := models[i]
				switch col {
				case 0:
					kept := p.KeepsModel(info.ID)
					lobeCheckbox(&kept, "").Label(locales.TranslationKeepModel(info.ID)).Tooltip(locales.TranslationKeepModel(info.ID)).
						Disabled(a.settings.ProviderModel == info.ID).OnChange(viewAction(func() {
						if kept {
							a.keepProviderModel(info.ID)
						} else {
							a.dropProviderModel(info.ID)
						}
					}))
				case 1:
					label := elidedText(info.ID)
					if input, output, window := providerModelLimits(&info); input > 0 || output > 0 || window > 0 {
						label.Tooltip(info.ID + "\n" + locales.TranslationModelLimits(strconv.Itoa(input), strconv.Itoa(output), strconv.Itoa(window)))
					}
					if !p.KeepsModel(info.ID) {
						label.Style(s.TextColor(s.Palette.TextMuted))
					}
				case 2:
					label := locales.TranslationUseModel()
					if a.settings.ProviderModel == info.ID {
						label = locales.TranslationModelInUse()
					} else if !p.KeepsModel(info.ID) {
						label = locales.TranslationModelUnused()
					}
					// Every state uses the same native button geometry, including
					// the current model; only unused models are disabled/muted.
					lobeButton(label).Style(s.Width(statusWidth), s.NoShrink(true), s.Padding(em(2), em(8))).Disabled(!p.KeepsModel(info.ID)).
						Label(locales.TranslationUseModelNamed(info.ID)).OnClick(viewAction(func() { a.useProviderModel(info.ID) }))
				case 3:
					check := a.modelChecks[info.ID]
					label, detail := locales.TranslationTestModel(), locales.TranslationTestModelHint()
					if check != nil {
						switch {
						case check.running:
							label = locales.TranslationModelTesting()
						case check.err != "":
							label, detail = locales.TranslationModelTestFailed(), check.err
						default:
							label, detail = locales.TranslationModelTestPassed(), locales.TranslationModelTestLatency(int(check.elapsed.Milliseconds()))
						}
					}
					button := lobeButton(label).Style(s.Width(testWidth), s.NoShrink(true), s.Padding(em(2), em(8))).
						Disabled(a.modelsLoading || a.settings.ProviderURL == "" || check != nil && check.running).
						Label(locales.TranslationTestModelNamed(info.ID)).Tooltip(detail).OnClick(viewAction(func() { a.testProviderModel(info.ID) }))
					if check != nil && check.err != "" {
						button.Style(s.TextColor(s.Palette.Danger))
					}
				}
			}).Style(s.Width(s.Fill), s.Height(s.Fill)).Label(locales.TranslationModels())
			a.modelList.attach(grid.Rows, grid.Element)
		})
	})
}
