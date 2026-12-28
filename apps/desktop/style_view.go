package main

import (
	"fmt"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

// stylePanel keeps one shared heading above independently scrolling panes.
// The left pane chooses content and presets; the right edits that layer's style.
func (a *NativeApp) stylePanel() {
	c := ui.Current()
	width := c.Size().Get().Width
	a.stylePanelAtWidth(width)
}

func (a *NativeApp) stylePanelAtWidth(width float32) {
	c := ui.Current()
	height := c.Size().Get().Height
	a.stylePanelAtSize(width, height)
}

func (a *NativeApp) stylePanelAtSize(width, height float32) {
	c := ui.Current()
	hasCues := a.snapshot != nil && len(a.snapshot.Document.Cues) > 0
	ready := hasCues && len(a.styleCatalog.Presets) > 0
	ass := a.snapshot != nil && (a.snapshot.Document.Format == "ass" || a.snapshot.Document.Format == "ssa")
	bilingual := !ass && a.settings.SubtitleOutput.Normalized().Mode == "bilingual"
	panel := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Label(locales.A11yStylePanel())
	initial := float32(a.settings.StyleContentWidth)
	split := &initial
	contentScroll := a.styleContentScroll.raw()
	// Use this frame's allocated width. Temporary viewport clamps must not
	// overwrite the saved ratio or wait for a measured second frame.
	fit := func(value float32) float32 {
		room, left, right := width-1, em(220), em(360)
		if bilingual {
			// Keep both full layer names visible in the horizontal selector.
			left = em(320)
		}
		if room >= left+right {
			return min(100-right/room*100, max(left/room*100, value))
		}
		return value
	}
	shown := fit(*split)
	panel.Children(func() {
		panelHeader(nil, func() { panelTitle(locales.StyleTitle()) }, func() {
			a.panelDisclosure(&a.settings.StylePanelCollapsed, height, locales.StyleCollapse(), locales.StyleExpand(), func() {
				a.splitY = float32(settings.Default().TopHeight)
			})
		})
		separator()
		if a.settings.StylePanelCollapsed || height <= em(headerSize)+1.01 {
			return
		}
		switch {
		case !hasCues:
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(em(8)), s.Padding(em(16))).Children(func() {
				ui.Icon(icons["sliders-horizontal"]).Style(s.Width(em(24)), s.Height(em(24)), s.TextColor(s.Palette.TextMuted))
				muted(locales.StyleNeedsSubtitles()).Style(s.TextAlign(s.Center))
			})
		case !ready:
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(em(8)), s.Padding(em(16))).Children(func() {
				ui.Icon(icons["sliders-horizontal"]).Style(s.Width(em(24)), s.Height(em(24)), s.TextColor(s.Palette.TextMuted))
				muted(locales.StyleLoading()).Style(s.TextAlign(s.Center))
			})
		default:
			leftBg := studioColors().panel
			if c.Preferences().HighContrast {
				leftBg = s.Palette.Background
			}
			ratio := ui.NewSignal(shown)
			ui.SplitPercent(ratio, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(leftBg)).TrackScroll(contentScroll).Children(func() {
					ui.Column().Style(s.Padding(em(8), em(12)), s.Gap(em(8))).Children(func() {
						if bilingual {
							segmentedFill(&a.styleLayer, locales.StylePrimaryLayer(), locales.StyleSecondaryLayer()).Label(locales.A11yStyleLayers())
						}
						layer := a.editedLayer()
						cells := a.outputFields(false)
						if !ass {
							cells = append(cells, func() {
								designField(locales.StylePreset(), func() ui.Element {
									var sel ui.Element
									ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() { sel = a.presetControls(layer) })
									return sel
								})
							})
						}
						for _, cell := range cells {
							cell()
						}
					})
				})
			}, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(studioColors().panel)).TrackScroll(a.styleScroll.raw()).Children(func() {
					ui.Column().Style(s.Padding(em(6), em(16)), s.Gap(em(6))).Children(func() {
						if ass {
							muted(locales.StyleKeepAss())
							return
						}
						// Panel navigation uses tabs; this segmented choice switches
						// properties of the same subtitle style without another tab bar.
						segmentedFill(&a.styleTab, locales.StyleText(), locales.StyleAppearance(), locales.StyleLayout()).Label(locales.StyleProperties()).OnChange(viewAction(func() { a.styleScroll.ScrollTo(0, 0) }))
						// The selected native tab already groups these properties cleanly
						// with whitespace and alignment, without nested cards.
						ui.Column().Style(s.Gap(em(6))).Children(func() { a.styleControls(a.editedLayer()) })
					})
				})
			}).Style(s.Grow(1)).OnChange(func() {
				// Match saved pane bounds so a narrow drag survives a restart.
				*split = fit(min(90, max(10, ratio.Peek())))
				a.settings.StyleContentWidth = float64(*split)
				a.schedulePrefsSave(c)
			})
		}
	})
}

// presetControls choose a preset; its actions are in one menu, as style
// menus of editors are. Saving always makes a new preset; SmartSub's presets
// and earlier copies stay as they are, and only the user's own are renamed
// or deleted.
func (a *NativeApp) presetControls(layer int) ui.Element {
	style, preset := a.layerStyle(layer)
	sel := idSelectWithProps(preset, a.presetOptions(*preset), pickerOptions{ShowAll: true}).Style(s.Grow(1), s.MinWidth(0)).Label(locales.StylePreset()).OnChange(viewAction(func() {
		if chosen, ok := a.presetStyle(*preset); ok {
			*style = chosen
		}
	}))
	ui.Toolbar(func() {
		lobeMenuButton(locales.PresetActions(), "ellipsis", true, func() []menuCommand {
			own := a.userPreset(*preset) >= 0
			original, known := a.presetStyle(*preset)
			return []menuCommand{
				{Label: locales.PresetRestoreDefaults(), Disabled: own || !known, Run: func() { *style = original }},
				{Label: locales.PresetSaveNew(), Run: func() {
					a.presetDialog, a.presetDialogLayer = "save", layer
					a.presetName = locales.PresetNewName(len(a.settings.UserPresets) + 1)
				}},
				{Label: locales.PresetRename(), Disabled: !own, Run: func() {
					a.presetDialog, a.presetDialogLayer = "rename", layer
					a.presetName = a.settings.UserPresets[a.userPreset(*preset)].Name
				}},
				{Label: locales.PresetDelete(), Disabled: !own, Danger: true, Run: func() { a.deleteUserPreset(layer) }},
			}
		})
	}).Style(s.Padding(0))
	return sel
}

// editedLayer is 1 while the secondary style of bilingual output is shown.
func (a *NativeApp) editedLayer() int {
	if a.settings.SubtitleOutput.Normalized().Mode == "bilingual" && a.styleLayer == 1 {
		return 1
	}
	return 0
}
func (a *NativeApp) layerStyle(layer int) (*styles.Style, *string) {
	if layer == 1 {
		return &a.secondaryStyle, &a.secondaryPreset
	}
	return &a.currentStyle, &a.stylePreset
}

// presetName says SmartSub's built-in presets in the app's language.
func presetName(p styles.Preset) string {
	switch p.ID {
	case "bilibili_knowledge":
		return locales.PresetBilibili()
	case "netflix_bilingual":
		return locales.PresetNetflix()
	case "variety_glow":
		return locales.PresetVariety()
	case "classic":
		return locales.PresetClassic()
	case "movie":
		return locales.PresetMovie()
	case "youtube":
		return locales.PresetYoutube()
	case "black_box":
		return locales.PresetBlackBox()
	case "clean":
		return locales.PresetClean()
	case "bold_impact":
		return locales.PresetBold()
	}
	return p.Name
}

// presetOptions lists the default style, SmartSub's presets and the user's
// own copies. A style that matches none of them is shown as custom.
func (a *NativeApp) presetOptions(current string) []option {
	options := []option{{"default", locales.PresetDefault()}}
	for _, p := range a.styleCatalog.Presets {
		options = append(options, option{p.ID, presetName(p)})
	}
	for _, p := range a.settings.UserPresets {
		options = append(options, option{p.ID, p.Name})
	}
	for _, o := range options {
		if o.ID == current {
			return options
		}
	}
	return append(options, option{current, locales.PresetCustom()})
}
func (a *NativeApp) presetLabel(id string) string {
	for _, o := range a.presetOptions(id) {
		if o.ID == id {
			return o.Label
		}
	}
	return locales.PresetCustom()
}
func (a *NativeApp) presetStyle(id string) (styles.Style, bool) {
	if id == "default" {
		return a.styleCatalog.DefaultStyle, true
	}
	for _, p := range a.styleCatalog.Presets {
		if p.ID == id {
			return p.Style, true
		}
	}
	for _, p := range a.settings.UserPresets {
		if p.ID == id {
			return p.Style, true
		}
	}
	return styles.Style{}, false
}
func (a *NativeApp) userPreset(id string) int {
	for i, p := range a.settings.UserPresets {
		if p.ID == id {
			return i
		}
	}
	return -1
}

// colorWell edits a #RRGGBB color; its name is the property it paints.
func colorWell(label string, value *string) ui.Element {
	color := s.Hex(*value)
	before := color
	picker := lobeColorPicker(&color).Label(label).Style(s.AlignSelf(s.Start))
	if color != before {
		*value = fmt.Sprintf("#%02X%02X%02X", color.R, color.G, color.B)
	}
	return picker
}

// number is a native number input at its own size: a narrower one would
// draw its step buttons over what follows.
func number(label string, value *float64, low, high, step float64, changed ...func()) ui.Element {
	return lobeNumberInput(value, low, high, step, false, changed...).Label(label)
}

// percent is a number input for an opacity, with its unit after it.
func percent(label string, value *float64) {
	ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
		number(label, value, 0, 100, 1)
		muted("%").Style(s.SingleLine(true))
	})
}

// Font, appearance and placement are independent native inspector pages.
// Only the active page is built; no invisible controls influence its size.
func (a *NativeApp) styleControls(layer int) {
	style, _ := a.layerStyle(layer)
	switch a.styleTab {
	case 0:
		a.textSection(style)
	case 1:
		a.appearanceSection(style)
	case 2:
		if layer == 0 {
			a.layoutSection(style)
		} else {
			muted(locales.StyleSecondaryLayout())
		}
	}
}

func (a *NativeApp) textSection(style *styles.Style) {
	fonts := []string{}
	for _, font := range a.styleCatalog.Fonts {
		if font.Available {
			fonts = append(fonts, font.Name)
		}
	}
	designField(locales.StyleFont(), func() ui.Element {
		var combo ui.Element
		ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
			combo = lobeCombobox(&style.FontName, fonts, func(frame ui.Element) {
				frame.Style(s.Grow(1)).Style(s.MinWidth(0))
			}).Label(locales.StyleFont())
			toolIcon(locales.StyleReloadFonts(), "rotate-cw").Disabled(a.fontCatalogLoading).OnClick(viewAction(a.reloadFonts))
		})
		return combo
	})
	parameterGrid(120, 3, func() {
		designField(locales.StyleFontSize(), func() ui.Element { return number(locales.StyleFontSize(), &style.FontSize, 1, 72, .5) })
	}, func() {
		designField(locales.StyleColor(), func() ui.Element { return colorWell(locales.StyleTextColor(), &style.PrimaryColor) })
	}, func() {
		designField(locales.StyleEmphasis(), func() ui.Element {
			return ui.ToggleGroup(func() {
				lobeToggle(&style.Bold, "").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(em(32))).Label(locales.StyleBold()).Tooltip(locales.StyleBold()).Children(func() { icon("bold") })
				lobeToggle(&style.Italic, "").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(em(32))).Label(locales.StyleItalic()).Tooltip(locales.StyleItalic()).Children(func() { icon("italic") })
				lobeToggle(&style.Underline, "").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(em(32))).Label(locales.StyleUnderline()).Tooltip(locales.StyleUnderline()).Children(func() { icon("underline") })
			}).Label(locales.StyleEmphasis()).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(em(36)), s.Padding(em(2)))
		})
	})
}

// boxOpacity is SmartSub's default opacity of the background box. A box
// chosen while the opacity is 0, OneSub's default for the shadow, gets it:
// a box no one can see is not what choosing one asks for.
const boxOpacity = 50

func (a *NativeApp) appearanceSection(style *styles.Style) {
	box := style.BorderStyle == 3
	border := 0
	if box {
		border = 1
	}
	designField(locales.StyleBorder(), func() ui.Element {
		seg := segmentedFill(&border, locales.StyleBorderOutline(), locales.StyleBorderBox()).Label(locales.StyleBorder())
		seg.OnChange(viewAction(func() {
			style.BorderStyle = 1
			if border == 1 {
				style.BorderStyle = 3
				if style.BackOpacity == 0 {
					style.BackOpacity = boxOpacity
				}
			}
		}))
		return seg
	})
	if box {
		parameterGrid(210, 2, func() {
			designField(locales.StylePadding(), func() ui.Element { return number(locales.StyleBoxPadding(), &style.Outline, 0, 10, .1) })
		}, func() {
			designField(locales.StyleBackground(), func() ui.Element { return colorWell(locales.StyleBoxColor(), &style.BackColor) })
		}, func() {
			designField(locales.StyleBoxOpacityShort(), func() ui.Element { percent(locales.StyleBoxOpacity(), &style.BackOpacity); return ui.Element{} })
		})
		return
	}
	parameterGrid(200, 2, func() {
		designField(locales.StyleBorderOutline(), func() ui.Element {
			ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
				colorWell(locales.StyleOutlineColor(), &style.OutlineColor)
				number(locales.StyleOutlineWidth(), &style.Outline, 0, 10, .1)
			})
			return ui.Element{}
		})
	}, func() {
		designField(locales.StyleShadow(), func() ui.Element {
			ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
				colorWell(locales.StyleShadowColor(), &style.BackColor)
				number(locales.StyleShadowDistance(), &style.Shadow, 0, 10, .1)
			})
			return ui.Element{}
		})
	}, func() {
		designField(locales.StyleShadowOpacityShort(), func() ui.Element { percent(locales.StyleShadowOpacity(), &style.BackOpacity); return ui.Element{} })
	})
}

func (a *NativeApp) layoutSection(style *styles.Style) {
	row, column := (style.Alignment-1)/3, (style.Alignment-1)%3
	designField(locales.StylePosition(), func() ui.Element {
		return segmentedFill(&row, locales.PositionBottom(), locales.PositionMiddle(), locales.PositionTop()).Label(locales.StylePosition())
	})
	designField(locales.StyleAlign(), func() ui.Element {
		return ui.ToggleGroup(func() {
			for i, name := range []string{"align-left", "align-center", "align-right"} {
				on := column == i
				label := []string{locales.AlignLeft(), locales.AlignCenterH(), locales.AlignRight()}[i]
				lobeToggle(&on, "").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(em(32))).Label(label).Tooltip(label).Children(func() { icon(name) }).OnChange(viewAction(func() {
					column = i
				}))
			}
		}).Label(locales.StyleAlign()).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(em(36)), s.Padding(em(2)))
	})
	style.Alignment = row*3 + column + 1
	parameterGrid(160, 3, func() {
		designField(locales.StyleMarginLeft(), func() ui.Element { return number(locales.StyleMarginLeft(), &style.MarginL, 0, 384, 1) })
	}, func() {
		designField(locales.StyleMarginRight(), func() ui.Element { return number(locales.StyleMarginRight(), &style.MarginR, 0, 384, 1) })
	}, func() {
		designField(locales.StyleMarginVertical(), func() ui.Element { return number(locales.StyleMarginVertical(), &style.MarginV, 0, 288, 1) })
	})
}

func (a *NativeApp) deleteUserPreset(layer int) {
	style, preset := a.layerStyle(layer)
	index := a.userPreset(*preset)
	if index < 0 {
		return
	}
	removed := a.settings.UserPresets[index]
	oldPreset := *preset
	// The current values stay; only the saved copy goes, with one-click Undo.
	a.settings.UserPresets = append(a.settings.UserPresets[:index], a.settings.UserPresets[index+1:]...)
	*preset = "custom"
	a.saveSettings()
	a.notifyUndo(locales.ToastPresetDeleted(removed.Name), func() {
		if a.busy || a.userPreset(removed.ID) >= 0 {
			return
		}
		at := min(index, len(a.settings.UserPresets))
		restored := make([]settings.UserPreset, 0, len(a.settings.UserPresets)+1)
		restored = append(restored, a.settings.UserPresets[:at]...)
		restored = append(restored, removed)
		restored = append(restored, a.settings.UserPresets[at:]...)
		a.settings.UserPresets = restored
		*preset = oldPreset
		*style = removed.Style
		a.saveSettings()
	})
}

// presetDialogView names a new or renamed preset, or confirms a deletion
// in an alert.
func (a *NativeApp) presetDialogView() {
	style, preset := a.layerStyle(a.presetDialogLayer)
	index := a.userPreset(*preset)
	if a.presetDialog == "delete" {
		open := index >= 0
		if !open {
			a.presetDialog = ""
			return
		}
		confirmationDialog(func(choice int) {
			switch choice {
			case 1:
				// The current values stay; only the saved copy goes.
				a.settings.UserPresets = append(a.settings.UserPresets[:index], a.settings.UserPresets[index+1:]...)
				*preset = "custom"
				a.saveSettings()
			}
			if !open {
				a.presetDialog = ""
			}
		}, &open, locales.PresetDeleteTitle(a.settings.UserPresets[index].Name), locales.PresetDeleteBody(), locales.ActionCancel(), locales.PresetDeleteConfirm())
		return
	}
	open := a.presetDialog != ""
	title, confirm := locales.PresetSaveNew(), locales.PresetSaveConfirm()
	if a.presetDialog == "rename" {
		title, confirm = locales.PresetRename(), locales.PresetRenameConfirm()
	}
	savePreset := func(name string) {
		if a.presetDialog == "rename" && index >= 0 {
			a.settings.UserPresets[index].Name = name
		} else {
			id := "user-" + uuid.NewString()
			a.settings.UserPresets = append(a.settings.UserPresets, settings.UserPreset{ID: id, Name: name, Style: *style})
			*preset = id
		}
		a.presetDialog = ""
		a.saveSettings()
	}

	fixedDialog(&open, title, 480, 0, func() {
		designField(locales.PresetNameLabel(), func() ui.Element {
			input := lobeTextInput(&a.presetName).AutoFocus().Label(locales.PresetNameLabel()).Placeholder(locales.PresetNameLabel())
			input.OnShortcut(0, ui.KeyEnter, viewAction(func() {
				if name := strings.TrimSpace(a.presetName); name != "" {
					savePreset(name)
				}
			}))
			return input
		})
	}, func() {
		name := strings.TrimSpace(a.presetName)
		lobeButton(locales.ActionCancel()).OnClick(viewAction(func() { a.presetDialog = "" }))
		stylePrimaryDisabled(lobePrimaryButton(confirm), name == "").OnClick(viewAction(func() { savePreset(name) }))
	})
	if !open {
		a.presetDialog = ""
	}
}
