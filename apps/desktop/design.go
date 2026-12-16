package main

import (
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/action"
	lobeChoice "github.com/lobehub/lobe-mygo/pkg/choice"
	lobeDisplay "github.com/lobehub/lobe-mygo/pkg/display"
	lobeFeedback "github.com/lobehub/lobe-mygo/pkg/feedback"
	lobeField "github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	lobeMotion "github.com/lobehub/lobe-mygo/pkg/motion"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

// Shared native typography: controls stay compact; subtitle content and the
// editor carry the larger reading sizes, as the work rather than the chrome.
const (
	bodySize         = 13   // GoCut-grade compact studio chrome body text
	captionSize      = 11.5 // metadata, units, status bar, hints
	groupHeadingSize = 12   // inspector parameter group headings (level 3)
	headingSize      = 13   // panel titles and dialog section headings (level 2)
	titleSize        = 16   // dialog titles (level 1)
	headerSize       = 40   // common panel navigation/title row (matches MyGo split fold clamp)
	workbenchInset   = 0  // panels sit flush against the dark gutters between them
	panelGap         = 3  // dark gutter between workspace panels, as GoCut's
	panelPad         = 12 // refined breathing room around inspector content
	iconSize         = 14 // refined linear icon beside 12–13 studio text
	subtitleSize     = 16
	editSize         = 18
	controlGap       = 6
	fieldGap         = 10
	sectionGap       = 16
	groupGap         = 24 // between unrelated groups: over twice the 10 inside one
	formInset        = 16
)

// studio holds the colors the theme has no field for.
type studio struct {
	chrome, panel, stage, lane, well, hairline, selected, rowSelected ui.Color
	warningSoft, dangerSoft, successSoft, violet                      ui.Color
	trackViolet, trackSteel, trackTeal, trackAmber                    ui.Color
	trackRose, trackSlate                                             ui.Color
}

// Switch foregrounds and surfaces atomically. Lobe's color transitions would
// otherwise paint the previous light fill underneath the new dark text until
// their next animation frame. Ordinary hover and subtitle motion stay enabled.
func applyStudioTheme(c *ui.Context) studio {
	t, look := studioTheme(c.Theme(), c.Preferences().HighContrast)
	type appearance struct{ dark, contrast bool }
	now := appearance{t.Dark, c.Preferences().HighContrast}
	previous := ui.Local(c.Root(), "studio-appearance", func() appearance { return now })
	if *previous != now {
		c.DisableAnimations()
		*previous = now
	}
	c.SetTheme(&t)
	c.Root().Background(look.chrome)
	// Text-edit and table-header system commands stay native, but render in
	// the same themed window rather than opening an unrelated Windows menu.
	c.SetMenuPresentation(ui.PopoverMenus)
	return look
}

// em scales a design size in DIPs with the theme's text size.
func em(c *ui.Context, size float32) float32 { return size * c.Theme().FontSize / bodySize }

// appearances are the app's light/dark choices; dark is the default, as in
// video editors, where the picture is judged against a dark surround.
func appearances() []option {
	return []option{
		{string(mygo.ThemeDark), locales.AppearanceDark()},
		{string(mygo.ThemeLight), locales.AppearanceLight()},
		{string(mygo.ThemeSystem), locales.AppearanceSystem()},
	}
}

// icon is a Solar Linear icon at the size every button and bar uses.
func icon(c *ui.Context, name string) ui.Element {
	return ui.Icon(c, icons[name]).Size(em(c, iconSize), em(c, iconSize))
}

// Use the same optical alignment in every command variant, including the
// borderless tools that sit together on a shared toolbar.
func iconButton(c *ui.Context, label, name string) ui.Element {
	return commandButton(c, label, name, lobeAction.Default)
}

// primaryIconButton is iconButton in the accent color, one per area.
func primaryIconButton(c *ui.Context, label, name string) ui.Element {
	return commandButton(c, label, name, lobeAction.Primary)
}

func quietIconButton(c *ui.Context, label, name string) ui.Element {
	return commandButton(c, label, name, lobeAction.Text)
}

func commandButton(c *ui.Context, label, name string, variant lobeAction.ButtonVariant) ui.Element {
	return lobeAction.Button(c, "", lobeAction.ButtonProps{Variant: variant}).Label(label).Children(func() {
		icon(c, name).Label(locales.A11yIconOf(label))
		ui.Text(c, label).SingleLine().Top(-1)
	})
}

// primaryPillButton renders the top bar's single high-contrast pill action
// button, matching the studio benchmark's clean pill silhouette.
func primaryPillButton(c *ui.Context, label, name string) ui.Element {
	return primaryIconButton(c, label, name).MinHeight(em(c, 28)).Height(em(c, 28)).Padding(0, em(c, 12)).Radius(em(c, 14))
}

// toolIcon is an icon-only native button, square and with the icon in its
// middle; the tooltip and the accessible name carry the action.
func toolIcon(c *ui.Context, label, name string) ui.Element {
	return lobeAction.ActionIcon(c, icons[name], lobeAction.ActionIconProps{Size: lobeTheme.Middle, IconLabel: locales.A11yIconOf(label)}).Label(label).Tooltip(label).Size(em(c, 26), em(c, 26))
}

// toolGroup is GoCut's recessed group of icon tools: one quiet well with a
// hairline edge, its tools flush inside it.
func toolGroup(c *ui.Context, tools func()) ui.Element {
	look := studioColors(c)
	return ui.Row(c).Gap(em(c, 2)).Padding(em(c, 2)).Radius(em(c, 6)).Background(look.stage).Border(1, look.hairline).AlignItems(ui.Center).Shrink(0).Children(tools)
}

// toolCommand is a labeled quiet toolbar command: icon and short label in
// the muted ink, the shortcut in its tooltip.
func toolCommand(c *ui.Context, label, glyph, shortcut string, disabled bool) ui.Element {
	b := quietIconButton(c, label, glyph).MinHeight(em(c, 24)).Height(em(c, 24)).Padding(0, em(c, 8)).FontSize(em(c, 12)).Shrink(0).
		Tooltip(tooltipWithShortcut(label, shortcut)).Disabled(disabled)
	if !b.Hovered() && !disabled {
		b.TextColor(c.Theme().Text.Mix(c.Theme().TextMuted, 0.35))
	}
	return b
}

func tooltipWithShortcut(label, shortcut string) string {
	if shortcut == "" {
		return label
	}
	return label + " · " + shortcut
}

func actionTooltip(normal, disabledReason string, disabled bool) string {
	if disabled && disabledReason != "" {
		return disabledReason
	}
	return normal
}

// The wrappers keep the existing view code's event chains while replacing each
// primitive with its Lobe MyGo counterpart. This is one migration seam, so
// later upstream kit updates do not require editing every view.
func lobeButton(c *ui.Context, label string) ui.Element {
	return lobeAction.Button(c, label, lobeAction.ButtonProps{})
}

func lobeQuietButton(c *ui.Context, label string) ui.Element {
	return lobeAction.Button(c, label, lobeAction.ButtonProps{Variant: lobeAction.Text})
}

func lobePrimaryButton(c *ui.Context, label string) ui.Element {
	return lobeAction.Button(c, label, lobeAction.ButtonProps{Variant: lobeAction.Primary})
}

// stylePrimaryDisabled gives disabled primary actions a clean neutral keycap
// surface instead of half-transparent lime over a dark studio canvas.
func stylePrimaryDisabled(c *ui.Context, button ui.Element, disabled bool) ui.Element {
	if !disabled {
		return button
	}
	t := c.Theme()
	look := studioColors(c)
	return button.Disabled(true).Background(look.well).Border(1, look.hairline).TextColor(t.TextMuted)
}
func lobeTextInput(c *ui.Context, value *string) ui.Element {
	return lobeField.Input(c, value, lobeField.InputProps{Variant: lobeField.InputOutlined})
}

func lobeTextArea(c *ui.Context, value *string) ui.Element {
	return lobeField.TextArea(c, value, lobeField.TextAreaProps{Variant: lobeField.InputOutlined, Fixed: true})
}

// Single-line content reveals its full value only when it has been elided.
func elidedText(c *ui.Context, value string) ui.Element {
	return lobeField.ChoiceLabel(c, value)
}

func lobeSearchField(c *ui.Context, value *string, changed func(), frame ...func(ui.Element)) ui.Element {
	props := lobeField.SearchBarProps{Variant: lobeField.InputOutlined, OnClear: changed, ClearLabel: locales.ActionClearInput()}
	if len(frame) > 0 {
		props.Frame = frame[0]
	}
	return lobeField.SearchBar(c, value, props).OnChange(changed)
}

func lobeNumberInput(c *ui.Context, value *float64, low, high, step float64, disabled bool, changed ...func()) ui.Element {
	props := lobeField.InputNumberProps{Min: low, Max: high, Step: step, Variant: lobeField.InputOutlined, Disabled: disabled, IncreaseLabel: locales.ActionIncrease(), DecreaseLabel: locales.ActionDecrease()}
	if len(changed) > 0 {
		props.OnChange = func(float64) { changed[0]() }
	}
	return lobeField.InputNumber(c, value, props)
}

func lobeSelect(c *ui.Context, selected *string, options []string) ui.Element {
	items := make([]lobeField.SelectOption, len(options))
	for i, option := range options {
		items[i] = lobeField.SelectOption{Value: option, Label: option}
	}
	return lobeField.Select(c, selected, lobeField.SelectProps{Options: items, Variant: lobeField.InputOutlined}).MinWidth(0)
}

// stableSelectWidth reserves one fixed width across every option label so an
// inline selector never changes size or shifts neighbors when its choice changes.
func stableSelectWidth(c *ui.Context, labels []string, floor float32) float32 {
	var widest float32
	for _, label := range labels {
		w, _ := c.MeasureText(0, ui.Span{Text: label})
		widest = max(widest, w)
	}
	// Include horizontal field padding, label-to-chevron gap, chevron icon, and border.
	return max(floor, widest+em(c, 52))
}

func lobeCombobox(c *ui.Context, selected *string, options []string, frame ...func(ui.Element)) ui.Element {
	items := make([]lobeField.AutoCompleteOption, len(options))
	for i, option := range options {
		items[i] = lobeField.AutoCompleteOption{Value: option, Label: option}
	}
	props := lobeField.AutoCompleteProps{Options: items, Variant: lobeField.InputOutlined, DropdownLabel: locales.ActionShowChoices()}
	if len(frame) > 0 {
		props.Frame = frame[0]
	}
	return lobeField.AutoComplete(c, selected, props)
}

func lobeCheckbox(c *ui.Context, checked *bool, label string) ui.Element {
	return lobeChoice.Checkbox(c, checked, label, lobeChoice.CheckboxProps{})
}

// A preference reads from its wrapping label to a right-aligned native switch.
// LabelledBy preserves label clicks, keyboard focus and the accessible name.
func preferenceSwitch(c *ui.Context, checked *bool, label string) ui.Element {
	var control ui.Element
	ui.Row(c).MinHeight(em(c, 30)).Gap(em(c, fieldGap)).AlignItems(ui.Center).Children(func() {
		caption := ui.Text(c, label).Grow(1).MinWidth(0)
		control = ui.Switch(c, checked).LabelledBy(caption).Shrink(0)
	})
	return control
}

// inlineSwitch is a switch followed by its label, for a choice that sits
// among other controls in a row rather than on a settings row of its own.
func inlineSwitch(c *ui.Context, checked *bool, label string) ui.Element {
	var control ui.Element
	ui.Row(c).MinHeight(em(c, 26)).Gap(em(c, 6)).AlignItems(ui.Center).Shrink(0).Children(func() {
		control = ui.Switch(c, checked)
		caption := ui.Text(c, label).SingleLine()
		control.LabelledBy(caption)
	})
	return control
}

func lobeToggle(c *ui.Context, checked *bool, label string) ui.Element {
	variant := lobeAction.Filled
	if *checked {
		variant = lobeAction.Default
	}
	// StyleButton supports native button bases, including ToggleBase. Keep
	// the toggle's bound value, keyboard behavior and change notifications.
	button := lobeAction.StyleButton(c, ui.ToggleBase(c, checked), label, lobeAction.ButtonProps{Variant: variant}).Label(label)
	// Match Lobe's segmented selection: an elevated selected surface over a
	// neutral track, independent of the containing page's background.
	t := c.Theme()
	background := t.Surface
	if *checked {
		if t.Dark {
			background = ui.Hex("#2C2C33")
		} else {
			background = ui.Hex("#FFFFFF")
		}
	}
	return button.Background(background)
}

func lobeSlider(c *ui.Context, value *float64, low, high float64) ui.Element {
	return lobeChoice.Slider(c, value, lobeChoice.SliderProps{Min: low, Max: high})
}

type underlineTabsMatch struct{ selected *int }

// underlineTabs builds an underlined tab strip whose active bar sits directly
// on the single bottom baseline, never stacking a second border line beneath
// the tab underline. When stretch is true, tabs fill the full panel width.
func underlineTabs(c *ui.Context, selected *int, stretch, hairline bool, height float32, labels ...string) ui.Element {
	t := c.Theme()
	look := studioColors(c)
	tabs := ui.TabsBase(c, selected, len(labels))
	list := tabs.List.Row().AlignItems(ui.Stretch).MinWidth(0)
	if height > 0 {
		list.Height(height).Shrink(0)
	}
	if stretch {
		list.FillWidth().PaddingX(em(c, 2)).Gap(0).Background(look.panel)
	} else {
		list.Gap(em(c, 20))
	}
	if hairline {
		list.InsetShadow(0, -1, 0, 0, look.hairline)
	}
	slide := ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: lobeMotion.EaseOut, Position: true, Match: underlineTabsMatch{selected}}
	barColor := navigationInk(t)
	if t.Dark && !c.Preferences().HighContrast {
		barColor = t.Text
	}
	list.Children(func() {
		for i, label := range labels {
			tab := tabs.Tab(i).FillHeight().AlignItems(ui.Center).Justify(ui.Center).
				FontSize(em(c, bodySize)).Cursor(ui.CursorPointer).
				Transition(ui.ElementTransition{Duration: 120 * time.Millisecond, Ease: lobeMotion.EaseOut, Colors: true})
			if stretch {
				labelW, _ := c.MeasureText(0, ui.Span{Text: label, Size: em(c, bodySize), Weight: 600})
				tab.Basis(labelW + em(c, 8)).Grow(1).Shrink(0).PaddingX(em(c, 3))
			} else {
				tab.Shrink(0).PaddingX(em(c, 2))
			}
			fg := t.TextMuted
			weight := 500
			if i == *selected {
				fg = t.Text
				if !t.Dark {
					fg = navigationInk(t)
				}
				weight = 600
			} else if tab.Hovered() {
				fg = t.Text
			}
			tab.TextColor(fg).FontWeight(weight).Label(label).Children(func() {
				ui.Text(c, label).SingleLine()
				if i == *selected {
					ind := ui.Box(c).Absolute().Bottom(0).Height(2).Radius(1).Background(barColor).ZIndex(-1).IgnoreInput(true).Transition(slide)
					if stretch {
						ind.Left(em(c, 4)).Right(em(c, 4))
					} else {
						ind.Left(0).Right(0)
					}
				}
			})
		}
	})
	return list
}

func lobeTabs(c *ui.Context, selected *int, labels ...string) ui.Element {
	return underlineTabs(c, selected, false, false, em(c, headerSize), labels...)
}

func panelTabs(c *ui.Context, selected *int, labels ...string) ui.Element {
	return underlineTabs(c, selected, true, true, em(c, headerSize), labels...)
}

type trackTargetMatch struct{ selected *int }

// trackTargetPicker chooses which timeline track receives a placed clip, using
// a recessed segmented surface with colored track dots and flexible widths so
// labels never truncate in narrow sidebars or mimic view-switching underline tabs.
func trackTargetPicker(c *ui.Context, selected *int, dots []ui.Color, labels ...string) ui.Element {
	t := c.Theme()
	look := studioColors(c)
	tk := lobeTheme.TokensOf(c)
	parts := ui.SegmentedBase(c, selected, len(labels))
	track := parts.Track.FillWidth().Padding(em(c, 3)).Gap(em(c, 3)).Radius(em(c, 8)).Background(look.stage).Border(1, look.hairline)
	slide := ui.ElementTransition{Duration: 180 * time.Millisecond, Ease: lobeMotion.EaseOut, Position: true, Match: trackTargetMatch{selected}}
	indicator := tk.BgElevated
	track.Children(func() {
		for i, label := range labels {
			seg := parts.Segment(i).Label(label).Grow(1).MinHeight(em(c, 26)).Padding(em(c, 3), em(c, 6)).Gap(em(c, 5)).
				Radius(em(c, 6)).AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer)
			fg := t.TextMuted
			weight := 500
			if i == *selected {
				fg = t.Text
				weight = 600
			} else if seg.Hovered() {
				fg = t.Text
			}
			seg.TextColor(fg).FontSize(em(c, 12.5)).FontWeight(weight).Children(func() {
				if i == *selected {
					pill := ui.Box(c).IgnoreInput(true).Absolute().Top(0).Left(0).Right(0).Bottom(0).
						Radius(em(c, 6)).Background(indicator).ZIndex(-1).Transition(slide)
					if !t.Dark {
						pill.Border(1, look.hairline)
					}
				}
				if i < len(dots) && dots[i] != (ui.Color{}) {
					ui.Box(c).Size(em(c, 6), em(c, 6)).Radius(em(c, 3)).Background(dots[i]).Shrink(0).IgnoreInput(true)
				}
				ui.Text(c, label).SingleLine()
			})
		}
	})
	return track
}

func lobeProgress(c *ui.Context, fraction float64) ui.Element {
	if fraction < 0 {
		tokens := lobeTheme.TokensOf(c)
		if c.Preferences().ReduceMotion {
			return ui.Row(c).FillWidth().Height(em(c, 4)).Radius(em(c, 2)).Clip().
				Background(tokens.FillTertiary).Justify(ui.Center).Role(ui.RoleProgress).Children(func() {
				ui.Box(c).WidthPercent(30).FillHeight().Radius(em(c, 2)).Background(c.Theme().Accent)
			})
		}
		return ui.Progress(c, fraction).Height(em(c, 4)).Radius(em(c, 2)).Background(tokens.FillTertiary)
	}
	return lobeFeedback.Progress(c, float32(fraction*100), lobeFeedback.ProgressProps{Color: c.Theme().Accent})
}

func lobeBadge(c *ui.Context, text string) ui.Element {
	return lobeDisplay.Tag(c, text, lobeDisplay.TagProps{}).Height(em(c, 20)).Padding(em(c, 2), em(c, 6)).FontSize(em(c, captionSize)).AlignItems(ui.Center)
}

type pillTone int

const (
	pillNeutral pillTone = iota
	pillAccent
	pillWarning
	pillDanger
	pillSuccess
	pillViolet
)

type specPill struct {
	Text    string
	Tooltip string
	Tone    pillTone
}

// metaPill renders a compact corner/metadata capsule that visually separates
// secondary attributes and states from primary headings and content.
func metaPill(c *ui.Context, text string, tone pillTone) ui.Element {
	look := studioColors(c)
	t := c.Theme()
	highContrast := c.Preferences().HighContrast
	pill := ui.Box(c).Height(em(c, 20)).Padding(0, em(c, 6)).Radius(em(c, 5)).Center().Shrink(0)
	var bg, fg, border ui.Color
	weight := 400
	switch tone {
	case pillAccent:
		bg, fg, border, weight = look.selected, downloadedInk(t), t.Accent.Alpha(0.28), 500
		if highContrast {
			bg, fg, border = t.Background, t.Accent, t.Accent
		}
	case pillWarning:
		bg, fg, border, weight = look.warningSoft, t.Warning, t.Warning.Alpha(0.32), 500
		if highContrast {
			bg, fg, border = t.Background, t.Warning, t.Warning
		}
	case pillDanger:
		bg, fg, border, weight = look.dangerSoft, t.Danger, t.Danger.Alpha(0.32), 500
		if highContrast {
			bg, fg, border = t.Background, t.Danger, t.Danger
		}
	case pillSuccess:
		bg, fg, border, weight = look.successSoft, t.Success, t.Success.Alpha(0.32), 500
		if highContrast {
			bg, fg, border = t.Background, t.Success, t.Success
		}
	case pillViolet:
		bg, fg, border, weight = look.violet.Alpha(0.14), look.violet, look.violet.Alpha(0.32), 500
		if highContrast {
			bg, fg, border = t.Background, t.Text, t.Border
		}
	default:
		bg, fg, border = t.Surface, t.TextMuted, t.Border
		if highContrast {
			bg, fg, border = t.Background, t.Text, t.Border
		}
	}
	pill.Background(bg)
	if border != (ui.Color{}) {
		pill.Border(1, border)
	}
	pill.Children(func() {
		ui.Text(c, text).FontSize(em(c, captionSize)).FontWeight(weight).FontFeatures("tnum").TextColor(fg).NoWrap()
	})
	return pill
}

// infoHint renders a compact hover-tooltip info icon so optional explanations
// stay out of the primary reading path while remaining one hover away.
func infoHint(c *ui.Context, tip string) ui.Element {
	t := c.Theme()
	box := ui.Box(c).Size(em(c, 20), em(c, 20)).Radius(em(c, 5)).Center().Shrink(0).
		Tooltip(tip).Label(tip).Cursor(ui.CursorPointer)
	ink := t.TextMuted
	if box.Hovered() {
		box.Background(t.SurfaceHover)
		ink = t.Text
	}
	box.Children(func() {
		icon(c, "info").TextColor(ink)
	})
	return box
}

// dialogCloseButton renders a lightweight borderless top-right close trigger
// without a resting fill box, revealing a soft hover surface only on pointer hover.
func dialogCloseButton(c *ui.Context, onClose func()) ui.Element {
	t := c.Theme()
	btn := ui.ButtonBase(c).Size(em(c, 26), em(c, 26)).Radius(em(c, 6)).Center().Shrink(0).
		Cursor(ui.CursorPointer).Background(ui.Transparent).Border(0, ui.Transparent).
		Label(locales.ActionClose()).Tooltip(tooltipWithShortcut(locales.ActionClose(), "Esc")).
		OnClick(onClose)
	ink := t.TextMuted
	if btn.Pressed() {
		btn.Background(t.SurfacePressed)
		ink = t.Text
	} else if btn.Hovered() {
		btn.Background(t.SurfaceHover)
		ink = t.Text
	}
	btn.Children(func() {
		ui.Icon(c, lucide.X()).Size(em(c, 14), em(c, 14)).TextColor(ink).Label(locales.A11yIconOf(locales.ActionClose()))
	})
	return btn
}

// metaPillStrip lays out secondary metadata capsules in a calm wrapping row.
func metaPillStrip(c *ui.Context, pills ...specPill) ui.Element {
	return ui.Row(c).Wrap().GapX(em(c, 8)).GapY(em(c, 4)).AlignItems(ui.Center).Children(func() {
		for _, item := range pills {
			if item.Text == "" {
				continue
			}
			pill := metaPill(c, item.Text, item.Tone)
			if item.Tooltip != "" {
				pill.Tooltip(item.Tooltip)
			}
		}
	})
}

func lobeColorPicker(c *ui.Context, color *ui.Color) ui.Element {
	return lobeChoice.ColorPicker(c, color, lobeChoice.ColorPickerProps{Trigger: lobeChoice.ColorTriggerField})
}

// panelHeader is the row every panel starts with, the same height in each,
// so titles and actions line up across the workbench. A native grid of
// equal flexible sides around the middle centers it in the panel in the
// same layout pass, as the top bar does; the middle shrinks, as a file name
// does.
func panelHeader(c *ui.Context, start, middle, end func()) {
	panelHeaderBox(c, false, start, middle, end)
}

func panelHeaderRule(c *ui.Context, start, middle, end func()) {
	panelHeaderBox(c, true, start, middle, end)
}

func panelHeaderBox(c *ui.Context, hairline bool, start, middle, end func()) {
	look := studioColors(c)
	grid := ui.Grid(c).ColumnTracks(ui.Fr(1), ui.FitContent(), ui.Fr(1)).Height(em(c, headerSize)).Padding(0, em(c, 8)).GapX(em(c, 4)).AlignItems(ui.Center).Shrink(0).Background(look.panel)
	if hairline {
		grid.InsetShadow(0, -1, 0, 0, look.hairline)
	}
	grid.Children(func() {
		side := func(justify ui.Align, gap float32, content func()) {
			row := ui.Row(c).Gap(gap).Justify(justify).AlignItems(ui.Center).MinWidth(0)
			if content != nil {
				row.Children(content)
			}
		}
		side(ui.Start, em(c, 8), start)
		ui.Row(c).MinWidth(0).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			if middle != nil {
				middle()
			}
		})
		side(ui.End, em(c, 4), end)
	})
}

// Use MyGo's disclosure for native click, keyboard and expanded-state
// semantics. The existing splitter owns body sizing in the same frame;
// Collapsible.Panel's intrinsic-height animation would resize our scroll panes.
func (a *NativeApp) panelDisclosure(c *ui.Context, collapsed *bool, height float32, collapseLabel, expandLabel string, restoreHeight func()) {
	wasCollapsed := *collapsed
	open := !wasCollapsed && height > em(c, headerSize)+1.01
	label, angle := expandLabel, float32(0)
	if open {
		label, angle = collapseLabel, 180
	}
	// The editor's undo toolbar disappears when folded. Keep this identity
	// stable so its keyboard focus survives that sibling being removed.
	disclosure := ui.CollapsibleBase(c.Key("panel-disclosure"), &open)
	trigger := disclosure.Trigger.Size(em(c, 26), em(c, 26)).Center().Radius(c.Theme().Radius).Label(label).Tooltip(label).OnChange(func() {
		if open && !wasCollapsed {
			// A title-only ratio saved before disclosures has no expanded
			// height to restore. Reopen it at the existing default ratio.
			restoreHeight()
		}
		*collapsed = !open
		a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
	})
	if trigger.Hovered() {
		trigger.Background(c.Theme().SurfaceHover)
	}
	trigger.Children(func() { icon(c, "chevron-down").Rotate(angle) })
}

func designHeading(c *ui.Context, text string, size float32, level int) ui.Element {
	return ui.Text(c, text).Role(ui.RoleHeading).Level(level).FontSize(em(c, size)).FontWeight(600)
}

func panelTitle(c *ui.Context, text string) ui.Element {
	return designHeading(c, text, headingSize, 2).SingleLine()
}

// dialogTitle opens every dialog.
func dialogTitle(c *ui.Context, text string) ui.Element {
	return designHeading(c, text, titleSize, 1)
}

// Forms take their natural content height while keeping one fixed dialog width.
// A positive height is reserved for unbounded readers/lists; locking width for
// every dialog guarantees dropdown options and inner content never resize the shell.
func fixedDialog(c *ui.Context, open *bool, title string, width, height float32, body, actions func()) {
	fixedDialogShell(c, open, title, width, height, true, body, actions)
}

func fixedDialogShell(c *ui.Context, open *bool, title string, width, height float32, showClose bool, body, actions func()) {
	vw, vh := c.Size()
	look := studioColors(c)
	t := c.Theme()
	dialogWidth := min(em(c, width+40), vw-em(c, 40))
	// Short windows keep the same order with tighter room between groups.
	between, edge := float32(groupGap), float32(20)
	if vh < em(c, 760) {
		between, edge = 16, 14
	}
	lobeFeedback.Modal(c, open, lobeFeedback.ModalProps{Width: dialogWidth, NoFooter: true, Instant: true, Panel: func(panel ui.Element) {
		// The Lobe modal sizes all fields in this frame, without wrapping the
		// whole form in a scroll view or leaving a dismissing panel mounted.
		shell := panel.Column().Width(dialogWidth).MaxWidth(dialogWidth).Radius(em(c, 12)).Background(look.panel).Border(1, t.Border).Label(title)
		shell.NoShadow()
		if !c.Preferences().HighContrast {
			alpha := float32(0.14)
			if c.Theme().Dark {
				alpha = 0.52
			}
			shell.Shadow(0, em(c, 18), em(c, 48), 0, ui.RGB(0, 0, 0).Alpha(alpha))
		}
		if height > 0 {
			shell.Height(min(em(c, height+40), vh-em(c, 40)))
		}
		// Title, body and actions are told apart by position and room, not
		// by rules: a dialog draws no line under its title or above its
		// actions, as GoCut's dialogs do. Groups inside the body are
		// separated by sectionGap.
		shell.Children(func() {
			ui.Row(c).Padding(em(c, edge-2), em(c, 14), em(c, 8), em(c, formInset)).Gap(em(c, 16)).AlignItems(ui.Center).Shrink(0).Children(func() {
				dialogTitle(c, title).Grow(1).MinWidth(0)
				if showClose {
					dialogCloseButton(c, func() { *open = false })
				}
			})
			content := ui.Column(c).Gap(em(c, fieldGap))
			if height > 0 {
				content.Grow(1).MinHeight(0)
			}
			if actions != nil {
				content.Gap(em(c, between)).Padding(em(c, 8), em(c, formInset), em(c, 4), em(c, formInset))
			}
			content.Children(body)
			if actions != nil {
				ui.Row(c).Padding(em(c, edge-4), em(c, formInset), em(c, edge), em(c, formInset)).Gap(em(c, 8)).Justify(ui.End).AlignItems(ui.Center).Shrink(0).Background(look.panel).Children(actions)
			}
		})
	}}, nil)
}

// Confirmations use the same native modal chrome, but size to their message.
// Modal retains focus trapping, Escape and focus restoration; callers keep
// AlertDialog's chosen-index contract, including cancellation via Escape.
func confirmationDialog(c *ui.Context, open *bool, title, message string, buttons ...string) int {
	if !*open {
		return -1
	}
	chosen := -1
	fixedDialogShell(c, open, title, 600, 0, false, func() {
		ui.Text(c, message).LineHeight(1.5)
	}, func() {
		for i, label := range buttons {
			button := lobeButton
			if i == len(buttons)-1 {
				button = lobePrimaryButton
			}
			if button(c, label).Shrink(0).Clicked() {
				chosen, *open = i, false
			}
		}
	})
	if !*open && chosen < 0 {
		return ui.AlertDismissed
	}
	return chosen
}

// muted is secondary text, as units, counts and hints.
func muted(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).TextColor(c.Theme().TextMuted)
}

// Selected rows use a soft studio tint with primary ink, so secondary row
// text keeps a high-contrast muted tone that lifts subtly on selection.
func rowMuted(c *ui.Context, text string, chosen bool) ui.Element {
	t := c.Theme()
	color := t.TextMuted
	if chosen {
		color = t.Text.Mix(t.TextMuted, 0.45)
		if c.Preferences().HighContrast {
			color = t.Text
		}
	}
	return ui.Text(c, text).TextColor(color)
}

// rowFaint is a row's reference metadata (numbers, times): one step below
// muted, so it never competes with the row's own text, chosen or not.
func rowFaint(c *ui.Context, text string, chosen bool) ui.Element {
	t := c.Theme()
	color := t.TextMuted.Alpha(0.7)
	if chosen {
		color = t.TextMuted
	}
	if c.Preferences().HighContrast {
		color = t.TextMuted
	}
	return ui.Text(c, text).TextColor(color)
}

// Within a panel, headings and tool groups retain their normal native rule.
func separator(c *ui.Context) ui.Element {
	return ui.Divider(c).Background(studioColors(c).hairline)
}

// Each resizable region is a flat pane; the window's dark chrome shows in the
// gutters between panes, which separate them without drawing lines.
func workbenchPanel(c *ui.Context, look studio, content func()) {
	ui.Column(c).Fill().MinWidth(0).MinHeight(0).Clip().Background(look.panel).Children(content)
}

// Every resizable boundary across all five workspaces is the same dark
// gutter at rest and reveals a subtle centered grip icon when hovered.
func splitTheme(c *ui.Context, normal *ui.Theme) ui.Theme {
	look := studioColors(c)
	quiet := *normal
	quiet.Border = look.hairline
	quiet.Accent = look.hairline.Mix(normal.Text, 0.25)
	return quiet
}

func panelSplit(c *ui.Context, vertical bool, share *float32, first, second, changed func()) ui.Element {
	normal := c.Theme()
	quiet := splitTheme(c, normal)
	split := ui.SplitPercent
	if vertical {
		split = ui.SplitVerticalPercent
	}
	var firstPane, secondPane ui.Element
	pane := func(dst *ui.Element, content func()) func() {
		return func() {
			*dst = ui.Themed(c, normal).Fill().Background(ui.Transparent).Children(content)
		}
	}
	return ui.Themed(c, &quiet).MinHeight(0).MinWidth(0).Background(ui.Transparent).Children(func() {
		// The groove itself is the handle: the resize cursor shows it, with
		// no grip icon drawn over the panels.
		split(c, share, pane(&firstPane, first), pane(&secondPane, second)).SplitGap(panelGap).Fill().OnChange(changed)
	})
}

// studioSplit applies the same groove splitter as panelSplit to fixed-pixel
// studio workspaces.
func studioSplit(c *ui.Context, vertical, secondSide bool, size *float32, gap, reset float32, limits ui.SplitLimits, first, second, changed func()) ui.Element {
	normal := c.Theme()
	quiet := splitTheme(c, normal)
	split := ui.Split
	if vertical {
		split = ui.SplitVertical
	}
	var firstPane, secondPane ui.Element
	pane := func(dst *ui.Element, content func()) func() {
		return func() {
			*dst = ui.Themed(c, normal).Fill().Background(ui.Transparent).Children(content)
		}
	}
	return ui.Themed(c, &quiet).Fill().MinHeight(0).MinWidth(0).Background(ui.Transparent).Children(func() {
		s := split(c, size, pane(&firstPane, first), pane(&secondPane, second))
		if secondSide {
			s.SplitSecond()
		}
		s.SplitGap(gap).SplitReset(reset).SplitLimits(limits).Fill().OnChange(changed)
	})
}

// inspectorScroll is an inspector's scrolling body without side padding, so
// each inspectorBlock can draw its full-width dividing hairline.
func inspectorScroll(c *ui.Context, body func()) {
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).PaddingRight(em(c, 4)).Children(body)
	})
}

// inspectorBlock is one GoCut inspector section: a level-3 heading, its
// rows and controls, generous padding and one full-width hairline below.
// Blocks, not lines between fields, separate unrelated groups.
func inspectorBlock(c *ui.Context, title string, action, body func()) ui.Element {
	look := studioColors(c)
	return ui.Column(c).MinWidth(0).Role(ui.RoleGroup).Label(title).Padding(em(c, 12), em(c, panelPad)).Gap(em(c, 8)).
		InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
		if title != "" {
			ui.Row(c).MinWidth(0).MinHeight(em(c, 20)).Gap(em(c, controlGap)).AlignItems(ui.Center).Children(func() {
				designHeading(c, title, groupHeadingSize, 3).Grow(1).MinWidth(0)
				if action != nil {
					action()
				}
			})
		}
		body()
	})
}

// A section heading leads one flat native inspector group without nested cards;
// whitespace, typography and optional section actions separate related controls.
func parameterGroup(c *ui.Context, title string, action, fields func()) {
	ui.Column(c).MinWidth(0).Role(ui.RoleGroup).Label(title).Gap(em(c, 12)).Children(func() {
		ui.Row(c).MinWidth(0).Gap(em(c, controlGap)).AlignItems(ui.Center).Children(func() {
			designHeading(c, title, groupHeadingSize, 3).Grow(1).MinWidth(0)
			if action != nil {
				action()
			}
		})
		ui.Column(c).MinWidth(0).Gap(em(c, fieldGap)).Children(fields)
	})
}

// collapsibleParameterGroup pairs a flat level-3 inspector heading with native
// disclosure semantics without multi-frame height animations.
func collapsibleParameterGroup(c *ui.Context, key, title string, open bool, onToggle func(bool), fields func()) {
	ui.Column(c).MinWidth(0).Role(ui.RoleGroup).Gap(em(c, 12)).Children(func() {
		expanded := open
		disclosure := ui.CollapsibleBase(c.Key(key), &expanded)
		trigger := disclosure.Trigger.FillWidth().MinWidth(0).MinHeight(em(c, 32)).
			Padding(em(c, 4), 0).Radius(em(c, 6)).Gap(em(c, controlGap)).
			AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(title).OnChange(func() {
			onToggle(expanded)
		})
		if trigger.Hovered() {
			trigger.Background(c.Theme().SurfaceHover)
		}
		angle := float32(0)
		if open {
			angle = 180
		}
		trigger.Children(func() {
			designHeading(c, title, groupHeadingSize, 3).Grow(1).MinWidth(0).IgnoreInput(true)
			ui.Box(c).Size(em(c, 24), em(c, 24)).Center().Shrink(0).IgnoreInput(true).Children(func() {
				icon(c, "chevron-down").TextColor(c.Theme().TextMuted).Rotate(angle)
			})
		})
		if open {
			ui.Column(c).MinWidth(0).Gap(em(c, fieldGap)).Children(fields)
		}
	})
}

func formSection(c *ui.Context, title string, level int, action, fields func()) ui.Element {
	size := float32(headingSize)
	if level == 3 {
		size = groupHeadingSize
	}
	return ui.Column(c).MinWidth(0).Role(ui.RoleGroup).Label(title).Gap(em(c, fieldGap)).Children(func() {
		ui.Row(c).MinWidth(0).Gap(em(c, controlGap)).AlignItems(ui.Center).Children(func() {
			designHeading(c, title, size, level).Grow(1).MinWidth(0)
			if action != nil {
				action()
			}
		})
		ui.Column(c).MinWidth(0).Gap(em(c, fieldGap)).Children(fields)
	})
}

// dialogSection renders a flat modal group led by a Level-2 heading, keeping
// clean spacing without nested card boxes.
func dialogSection(c *ui.Context, title string, action, fields func()) ui.Element {
	return ui.Column(c).MinWidth(0).Role(ui.RoleGroup).Label(title).Gap(em(c, 10)).Children(func() {
		// Reserve one capsule/infoHint height so toggling an optional section
		// hint never shifts dialog geometry.
		ui.Row(c).MinWidth(0).MinHeight(em(c, 24)).Gap(em(c, controlGap)).AlignItems(ui.Center).Children(func() {
			designHeading(c, title, headingSize, 2).Grow(1).MinWidth(0)
			if action != nil {
				action()
			}
		})
		ui.Column(c).MinWidth(0).Gap(em(c, 12)).Children(fields)
	})
}

// designField gives vertical form fields a 3-tier typographic hierarchy:
// section heading (16-18 semibold Text) > field label (13 medium TextMuted) >
// control value (15 Text). Each child control keeps its own native Label.
func designField(c *ui.Context, label string, content func() ui.Element) ui.Element {
	return designFieldError(c, label, "", content)
}

func designFieldError(c *ui.Context, label, errText string, content func() ui.Element) ui.Element {
	return ui.Column(c).MinWidth(0).Gap(em(c, 4)).Children(func() {
		// Mark the static caption non-interactive so headless/accessibility
		// clicks targeting the field name always hit the control below it.
		ui.Text(c, label).FontSize(em(c, captionSize)).FontWeight(500).TextColor(c.Theme().TextMuted).IgnoreInput(true)
		content()
		if errText != "" {
			ui.Text(c, errText).FontSize(em(c, captionSize)).TextColor(c.Theme().Danger)
		}
	})
}

// settingsSurface holds one group's controls on a single recessed surface:
// the surface, not lines, tells which controls belong together. Surfaces
// are never nested.
func settingsSurface(c *ui.Context, content func()) ui.Element {
	return ui.Column(c).MinWidth(0).Gap(em(c, 12)).Padding(em(c, 14)).Radius(em(c, 8)).Background(studioColors(c).well).Children(content)
}

// settingsListSurface is settingsSurface for label and control rows, which
// hairlines inside the surface divide.
func settingsListSurface(c *ui.Context, content func()) ui.Element {
	return ui.Column(c).MinWidth(0).Padding(em(c, 2), em(c, 14)).Radius(em(c, 8)).Background(studioColors(c).well).Children(content)
}

// modalInsetSurface gives recessed list, code and detail containers inside
// dialogs a clean depth contrast in both appearances.
func modalInsetSurface(c *ui.Context) ui.Color {
	look := studioColors(c)
	return look.well
}

// parameterGrid sets a deliberate density ceiling instead of packing every
// field that happens to fit on one line: at most maximum cells a line, each
// at least minimum wide; narrow panes become one column without shrinking
// text. Native flex wrapping decides the lines from the real width in the
// same layout pass. No size measured in an earlier frame decides the
// layout, so a page is placed correctly in its first frame (see
// layout_frame_test.go).
func parameterGrid(c *ui.Context, minimum float32, maximum int, cells ...func()) ui.Element {
	// A basis between 1/(maximum+1) and 1/maximum of the line lets at most
	// maximum cells share it; growing fills it.
	share := 50 * (1/float32(maximum) + 1/float32(maximum+1))
	return ui.Row(c).Wrap().GapX(em(c, 20)).GapY(em(c, 16)).AlignItems(ui.Start).Children(func() {
		for _, cell := range cells {
			ui.Column(c).Grow(1).BasisPercent(share).MinWidth(em(c, minimum)).Children(cell)
		}
	})
}

// resizableArea is a list or panel of a height the user drags with the
// grip under it, as a resizable table in a settings page: long content
// gets room instead of a fixed small box. changed is called as the
// height changes, to keep it.
func resizableArea(c *ui.Context, height *float32, minimum float32, changed func(), body func()) {
	*height = max(minimum, *height)
	ui.Column(c).Shrink(0).Gap(0).Children(func() {
		ui.Column(c).Height(*height).Shrink(0).MinHeight(0).Children(body)
		// The edge is the handle, as the panels' grooves: the resize cursor
		// and a hairline while hovered, no grip icon.
		grip := ui.Box(c).FillWidth().Height(em(c, 10)).Center().Cursor(ui.CursorResizeNS).Label(locales.A11yResizeList()).Focusable()
		line := ui.Transparent
		if grip.Hovered() || grip.Pressed() {
			line = c.Theme().TextMuted.Alpha(0.5)
		}
		if _, dy, ok := grip.Dragged(); ok && dy != 0 {
			*height = max(minimum, *height+dy)
			changed()
		}
		switch {
		case grip.Shortcut(0, ui.KeyDown):
			*height += em(c, 24)
			changed()
		case grip.Shortcut(0, ui.KeyUp):
			*height = max(minimum, *height-em(c, 24))
			changed()
		}
		grip.Children(func() {
			ui.Box(c).FillWidth().Height(1).Background(line)
		})
	})
}
