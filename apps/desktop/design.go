package main

import (
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/native/action"
	lobeMotion "github.com/lobehub/lobe-mygo/pkg/native/motion"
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
	workbenchInset   = 0    // panels sit flush against the dark gutters between them
	panelGap         = 3    // dark gutter between workspace panels, as GoCut's
	panelPad         = 12   // refined breathing room around inspector content
	iconSize         = 14   // refined linear icon beside 12–13 studio text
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
	chrome, panel, stage, lane, well, hairline, selected, rowSelected style.Color
	warningSoft, dangerSoft, successSoft, violet                      style.Color
	trackViolet, trackSteel, trackTeal, trackAmber                    style.Color
	trackRose, trackSlate                                             style.Color
}

// Switch foregrounds and surfaces atomically. Lobe's color transitions would
// otherwise paint the previous light fill underneath the new dark text until
// their next animation frame. Ordinary hover and subtitle motion stay enabled.
func applyStudioTheme() studio {
	c := ui.Current()
	prefs := c.Preferences()
	light, _ := studioTheme(ui.LightTheme().WithPreferences(prefs), prefs.HighContrast)
	dark, _ := studioTheme(ui.DarkTheme().WithPreferences(prefs), prefs.HighContrast)
	c.SetThemes(&light, &dark)
	look := studioColors()
	c.Root().Style(style.Background(look.chrome))
	// Text-edit and table-header system commands stay native, but render in
	// the same themed window rather than opening an unrelated Windows menu.
	c.SetMenuPresentation(ui.PopoverMenus)
	if !c.Theme().Dark {
		c.SetTooltipStyle(style.Shadow(style.BoxShadow{}))
	} else {
		c.SetTooltipStyle(style.Attr{})
	}
	return look
}

// em scales a design size in DIPs with the theme's text size.
func em(size float32) float32 { c := ui.Current(); return size * c.Theme().FontSize / bodySize }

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
func icon(name string) ui.Element {
	return ui.Icon(icons[name]).Style(style.Width(em(iconSize)), style.Height(em(iconSize)))
}

// Use the same optical alignment in every command variant, including the
// borderless tools that sit together on a shared toolbar.
func iconButton(label, name string) ui.Element {
	return commandButton(label, name, lobeAction.Default)
}

// primaryIconButton is iconButton in the accent color, one per area.
func primaryIconButton(label, name string) ui.Element {
	return commandButton(label, name, lobeAction.Primary)
}

func quietIconButton(label, name string) ui.Element {
	return commandButton(label, name, lobeAction.Text)
}

func commandButton(label, name string, variant lobeAction.ButtonVariant) ui.Element {
	return lobeAction.Button("", lobeAction.ButtonProps{Variant: variant}).Label(label).Children(func() {
		icon(name).Label(locales.A11yIconOf(label))
		ui.Text(label).Style(style.SingleLine(true), style.Top(-em(1)))
	})
}

// primaryPillButton renders the top bar's single high-contrast pill action
// button, matching the studio benchmark's clean pill silhouette.
func primaryPillButton(label, name string) ui.Element {
	return primaryIconButton(label, name).Style(style.MinHeight(em(28)), style.Height(em(28)), style.Padding(0, em(12)), style.Radius(em(14)))
}

// toolIcon is an icon-only native button, square and with the icon in its
// middle; the tooltip and the accessible name carry the action.
func toolIcon(label, name string) ui.Element {
	return lobeAction.ActionIcon(icons[name], lobeAction.ActionIconProps{Size: lobeTheme.Middle, IconLabel: locales.A11yIconOf(label)}).Label(label).Tooltip(label).Style(style.Width(em(26)), style.Height(em(26)))
}

// toolGroup is GoCut's recessed group of icon tools: one quiet well with a
// hairline edge, its tools flush inside it.
func toolGroup(tools func()) ui.Element {
	look := studioColors()
	return ui.Row().Style(style.Gap(em(2)), style.Padding(em(2)), style.Radius(em(6)), style.Background(look.stage), style.BorderWidth(1), style.BorderColor(look.hairline), style.Align(style.Center), style.NoShrink(true)).Children(tools)
}

// toolCommand is a labeled quiet toolbar command: icon and short label in
// the muted ink, the shortcut in its tooltip.
func toolCommand(label, glyph, shortcut string, disabled bool) ui.Element {
	c := ui.Current()
	b := quietIconButton(label, glyph).Style(style.MinHeight(em(24)), style.Height(em(24)), style.Padding(0, em(8)), style.FontSize(em(12)), style.NoShrink(true)).
		Tooltip(tooltipWithShortcut(label, shortcut)).Disabled(disabled)
	if !disabled {
		b.Style(style.TextColor(c.Theme().Text.Mix(c.Theme().TextMuted, 0.35)), style.Hover(style.TextColor(style.Palette.Text)))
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
func lobeButton(label string) ui.Element {
	return lobeAction.Button(label, lobeAction.ButtonProps{})
}

func lobeQuietButton(label string) ui.Element {
	return lobeAction.Button(label, lobeAction.ButtonProps{Variant: lobeAction.Text})
}

func lobePrimaryButton(label string) ui.Element {
	return lobeAction.Button(label, lobeAction.ButtonProps{Variant: lobeAction.Primary})
}

// stylePrimaryDisabled gives disabled primary actions a clean neutral keycap
// surface instead of half-transparent lime over a dark studio canvas.
func stylePrimaryDisabled(button ui.Element, disabled bool) ui.Element {
	if !disabled {
		return button
	}

	look := studioColors()
	return button.Disabled(true).Style(style.Background(look.well)).Style(style.BorderWidth(1), style.BorderColor(look.hairline)).Style(style.TextColor(style.Palette.TextMuted))
}
func lobeTextInput(value *string) ui.Element {
	return textField(value).Element
}

func lobeTextArea(value *string) ui.Element {
	return multilineField(value).Element
}

// Single-line content reveals its full value only when it has been elided.
func elidedText(value string) ui.Element {
	return ui.Text(value).Style(style.SingleLine(true), style.MinWidth(0)).TooltipTruncated()
}

func lobeSearchField(value *string, changed func(), frame ...func(ui.Element)) ui.Element {
	sig := ui.NewSignal(*value)
	input := ui.SearchField(sig).OnChange(viewAction(func() {
		*value = sig.Peek()
		if changed != nil {
			changed()
		}
	}))
	if len(frame) > 0 {
		frame[0](input.Element)
	}
	return input.Element
}

func lobeNumberInput(value *float64, low, high, step float64, disabled bool, changed ...func()) ui.Element {
	sig := ui.NewSignal(*value)
	field := ui.NumberInput(sig, low, high, step).Disabled(disabled)
	field.Element.OnChange(viewAction(func() {
		*value = sig.Peek()
		if len(changed) > 0 {
			changed[0]()
		}
	}))
	return field.Input().Element
}

func lobeSelect(selected *string, options []string) ui.Element {
	trigger := bindControl(selected, func(v *ui.Signal[string]) ui.Element { return ui.Select(v, options) })
	holdViewWhile(trigger.PopupOpen)
	return trigger.Style(style.MinWidth(0))
}
func stableSelectWidth(labels []string, floor float32) float32 {
	var widest float32
	for _, label := range labels {
		w, _ := textExtent(0, ui.Span{Text: label})
		widest = max(widest, w)
	}
	// Include horizontal field padding, label-to-chevron gap, chevron icon, and border.
	return max(floor, widest+em(52))
}

func lobeCombobox(selected *string, options []string, frame ...func(ui.Element)) ui.Element {
	v := ui.NewSignal(*selected)
	input := ui.Autocomplete(v, options, ui.AutocompleteOptions{OpenOnClick: true}).OnChange(viewAction(func() { *selected = v.Peek() }))
	holdViewWhile(input.PopupOpen)
	if len(frame) > 0 {
		frame[0](input.Element)
	}
	return input.Element
}
func lobeCheckbox(checked *bool, label string) ui.Element {
	return bindControl(checked, func(v *ui.Signal[bool]) ui.Element { return ui.Checkbox(v, label) })
}

// A preference reads from its wrapping label to a right-aligned native switch.
// LabelledBy preserves label clicks, keyboard focus and the accessible name.
func preferenceSwitch(checked *bool, label string) ui.Element {
	var control ui.Element
	ui.Row().Style(style.MinHeight(em(30)), style.Gap(em(fieldGap)), style.Align(style.Center)).Children(func() {
		caption := ui.Text(label).Style(style.Grow(1), style.MinWidth(0))
		control = switchControl(checked).LabelledBy(caption).Style(style.NoShrink(true))
	})
	return control
}

// inlineSwitch is a switch followed by its label, for a choice that sits
// among other controls in a row rather than on a settings row of its own.
func inlineSwitch(checked *bool, label string) ui.Element {
	var control ui.Element
	ui.Row().Style(style.MinHeight(em(26)), style.Gap(em(6)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		control = switchControl(checked)
		caption := ui.Text(label).Style(style.SingleLine(true))
		control.LabelledBy(caption)
	})
	return control
}

func lobeToggle(checked *bool, label string) ui.Element {
	c := ui.Current()
	variant := lobeAction.Filled
	if *checked {
		variant = lobeAction.Default
	}
	// StyleButton supports native button bases, including ToggleBase. Keep
	// the toggle's bound value, keyboard behavior and change notifications.
	button := lobeAction.StyleButton(toggleControl(checked), label, lobeAction.ButtonProps{Variant: variant}).Label(label)
	// Match Lobe's segmented selection: an elevated selected surface over a
	// neutral track, independent of the containing page's background.
	t := c.Theme()
	background := style.Palette.Surface
	if *checked {
		if t.Dark {
			background = style.Hex("#2C2C33")
		} else {
			background = style.Hex("#FFFFFF")
		}
	}
	return button.Style(style.Background(background))
}

func lobeSlider(value *float64, low, high float64) ui.Element {
	return holdViewDrag(bindControl(value, func(v *ui.Signal[float64]) ui.Element { return ui.Slider(v, low, high) }))
}

type underlineTabsMatch struct{ selected *int }

// underlineTabs builds an underlined tab strip whose active bar sits directly
// on the single bottom baseline, never stacking a second border line beneath
// the tab underline. When stretch is true, tabs fill the full panel width.
func underlineTabs(selected *int, stretch, hairline bool, height float32, labels ...string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	look := studioColors()
	choice := ui.NewSignal(*selected)
	tabs := ui.TabsBase(choice)
	tabs.List.OnChange(viewAction(func() { *selected = choice.Peek() }))
	list := tabs.List.Style(style.Align(style.Stretch)).Style(style.MinWidth(0))
	if height > 0 {
		list.Style(style.Height(height)).Style(style.Shrink(0))
	}
	if stretch {
		list.Style(style.Width(style.Fill)).Style(style.PaddingX(em(2))).Style(style.Gap(0)).Style(style.Background(look.panel))
	} else {
		list.Style(style.Gap(em(20)))
	}
	if hairline {
		list.Style(style.Shadow(style.BoxShadow{Inset: true, Y: -1, Color: look.hairline}))
	}
	slide := ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: lobeMotion.EaseOut}, Colors: true})
	barColor := navigationInk(t)
	if t.Dark && !c.Preferences().HighContrast {
		barColor = style.Palette.Text
	}
	list.Children(func() {
		for i, label := range labels {
			tab := tabs.Tab().Style(style.Height(style.Fill)).Style(style.Align(style.Center)).Style(style.Justify(style.Center)).
				Style(style.FontSize(em(bodySize))).Style(style.Cursor(style.CursorPointer)).
				Style(slide)
			if stretch {
				labelW, _ := textExtent(0, ui.Span{Text: label, Style: style.Of(style.FontSize(em(bodySize)), style.FontWeight(600))})
				tab.Style(style.Basis(labelW + em(8))).Style(style.Grow(1)).Style(style.Shrink(0)).Style(style.PaddingX(em(3)))
			} else {
				tab.Style(style.Shrink(0)).Style(style.PaddingX(em(2)))
			}
			fg := style.Palette.TextMuted
			weight := 500
			if i == *selected {
				fg = style.Palette.Text
				if !t.Dark {
					fg = navigationInk(t)
				}
				weight = 600
			} else {
				tab.Style(style.Hover(style.TextColor(style.Palette.Text)))
			}
			tab.Style(style.TextColor(fg)).Style(style.FontWeight(weight)).Label(label).Children(func() {
				ui.Text(label).Style(style.SingleLine(true))
				if i == *selected {
					ind := ui.Box().Style(style.Position(style.Absolute), style.Bottom(0), style.Height(2), style.Radius(1), style.Background(barColor), style.ZIndex(-1)).IgnoreInput(true).Style(slide)
					if stretch {
						ind.Style(style.Left(em(4))).Style(style.Right(em(4)))
					} else {
						ind.Style(style.Left(0)).Style(style.Right(0))
					}
				}
			})
		}
	})
	return list
}

func lobeTabs(selected *int, labels ...string) ui.Element {
	return underlineTabs(selected, false, false, em(headerSize), labels...)
}

func panelTabs(selected *int, labels ...string) ui.Element {
	return underlineTabs(selected, true, true, em(headerSize), labels...)
}

type trackTargetMatch struct{ selected *int }

// trackTargetPicker chooses which timeline track receives a placed clip, using
// a recessed segmented surface with colored track dots and flexible widths so
// labels never truncate in narrow sidebars or mimic view-switching underline tabs.
func trackTargetPicker(selected *int, dots []style.Color, labels ...string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	look := studioColors()
	tk := lobeTheme.TokensOf()
	choice := ui.NewSignal(*selected)
	parts := ui.SegmentedBase(choice)
	parts.Group.OnChange(viewAction(func() { *selected = choice.Peek() }))
	track := parts.Group.Style(style.Width(style.Fill)).Style(style.Padding(em(3))).Style(style.Gap(em(3))).Style(style.Radius(em(8))).Style(style.Background(look.stage)).Style(style.BorderWidth(1), style.BorderColor(look.hairline))
	slide := ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: lobeMotion.EaseOut}, Colors: true})
	indicator := tk.BgElevated
	track.Children(func() {
		for i, label := range labels {
			seg := parts.Segment().Label(label).Style(style.Grow(1)).Style(style.MinHeight(em(26))).Style(style.Padding(em(3), em(6))).Style(style.Gap(em(5))).
				Style(style.Radius(em(6))).Style(style.Align(style.Center)).Style(style.Justify(style.Center)).Style(style.Cursor(style.CursorPointer))
			fg := style.Palette.TextMuted
			weight := 500
			if i == *selected {
				fg = style.Palette.Text
				weight = 600
			} else {
				seg.Style(style.Hover(style.TextColor(style.Palette.Text)))
			}
			seg.Style(style.TextColor(fg)).Style(style.FontSize(em(12.5))).Style(style.FontWeight(weight)).Children(func() {
				if i == *selected {
					pill := ui.Box().IgnoreInput(true).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(em(6)), style.Background(indicator), style.ZIndex(-1)).Style(slide)
					if !t.Dark {
						pill.Style(style.BorderWidth(1), style.BorderColor(look.hairline))
					}
				}
				if i < len(dots) && dots[i] != (style.Color{}) {
					ui.Box().Style(style.Width(em(6)), style.Height(em(6)), style.Radius(em(3)), style.Background(dots[i]), style.NoShrink(true)).IgnoreInput(true)
				}
				ui.Text(label).Style(style.SingleLine(true))
			})
		}
	})
	return track
}

func lobeProgress(fraction float64) ui.Element {
	c := ui.Current()
	if fraction < 0 {
		tokens := lobeTheme.TokensOf()
		if c.Preferences().ReduceMotion {
			return ui.Row().Style(style.Width(style.Fill), style.Height(em(4)), style.Radius(em(2)), style.Overflow(style.Clip), style.Background(tokens.FillTertiary), style.Justify(style.Center)).Role(ui.RoleProgress).Children(func() {
				ui.Box().Style(style.Width(style.Percent(30)), style.Height(style.Fill), style.Radius(em(2)), style.Background(style.Palette.Accent))
			})
		}
		return ui.ProgressBar(fraction).Style(style.Height(em(4)), style.Radius(em(2)), style.Background(tokens.FillTertiary))
	}
	return ui.ProgressBar(fraction)
}

func lobeBadge(text string) ui.Element {
	return ui.Text(text).Style(style.Radius(em(4)), style.Background(style.Palette.SurfaceHover)).Style(style.Height(em(20))).Style(style.Padding(em(2), em(6))).Style(style.FontSize(em(captionSize))).Style(style.Align(style.Center))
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
func metaPill(text string, tone pillTone) ui.Element {
	c := ui.Current()
	look := studioColors()
	t := c.Theme()
	highContrast := c.Preferences().HighContrast
	pill := ui.Box().Style(style.Height(em(20)), style.Padding(0, em(6)), style.Radius(em(5)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true))
	var bg, fg, border style.Color
	weight := 400
	switch tone {
	case pillAccent:
		bg, fg, border, weight = look.selected, downloadedInk(t), style.Palette.Accent.Alpha(0.28), 500
		if highContrast {
			bg, fg, border = style.Palette.Background, style.Palette.Accent, style.Palette.Accent
		}
	case pillWarning:
		bg, fg, border, weight = look.warningSoft, style.Palette.Warning, style.Palette.Warning.Alpha(0.32), 500
		if highContrast {
			bg, fg, border = style.Palette.Background, style.Palette.Warning, style.Palette.Warning
		}
	case pillDanger:
		bg, fg, border, weight = look.dangerSoft, style.Palette.Danger, style.Palette.Danger.Alpha(0.32), 500
		if highContrast {
			bg, fg, border = style.Palette.Background, style.Palette.Danger, style.Palette.Danger
		}
	case pillSuccess:
		bg, fg, border, weight = look.successSoft, style.Palette.Success, style.Palette.Success.Alpha(0.32), 500
		if highContrast {
			bg, fg, border = style.Palette.Background, style.Palette.Success, style.Palette.Success
		}
	case pillViolet:
		bg, fg, border, weight = look.violet.Alpha(0.14), look.violet, look.violet.Alpha(0.32), 500
		if highContrast {
			bg, fg, border = style.Palette.Background, style.Palette.Text, style.Palette.Border
		}
	default:
		bg, fg, border = style.Palette.Surface, style.Palette.TextMuted, style.Palette.Border
		if highContrast {
			bg, fg, border = style.Palette.Background, style.Palette.Text, style.Palette.Border
		}
	}
	pill.Style(style.Background(bg))
	if border != (style.Color{}) {
		pill.Style(style.BorderWidth(1), style.BorderColor(border))
	}
	pill.Children(func() {
		ui.Text(text).Style(style.FontSize(em(captionSize)), style.FontWeight(style.Weight(weight)), style.FontFeatures("tnum"), style.TextColor(fg), style.NoWrap(true))
	})
	return pill
}

// infoHint renders a compact hover-tooltip info icon so optional explanations
// stay out of the primary reading path while remaining one hover away.
func infoHint(tip string) ui.Element {
	box := ui.Box().Style(style.Width(em(20)), style.Height(em(20)), style.Radius(em(5)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer)).Tooltip(tip).Label(tip)
	box.Style(style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)))
	box.Children(func() {
		icon("info")
	})
	return box
}

// dialogCloseButton renders a lightweight borderless top-right close trigger
// without a resting fill box, revealing a soft hover surface only on pointer hover.
func dialogCloseButton(onClose func()) ui.Element {
	btn := ui.ButtonBase().Style(style.Width(em(26)), style.Height(em(26)), style.Radius(em(6)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent)).
		Label(locales.ActionClose()).Tooltip(tooltipWithShortcut(locales.ActionClose(), "Esc")).
		OnClick(viewAction(onClose))
	btn.Style(style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)), style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text)))
	btn.Children(func() {
		ui.Icon(lucide.X()).Style(style.Width(em(14)), style.Height(em(14))).Label(locales.A11yIconOf(locales.ActionClose()))
	})
	return btn
}

// metaPillStrip lays out secondary metadata capsules in a calm wrapping row.
func metaPillStrip(pills ...specPill) ui.Element {
	return ui.Row().Style(style.Wrap(true), style.GapX(em(8)), style.GapY(em(4)), style.Align(style.Center)).Children(func() {
		for _, item := range pills {
			if item.Text == "" {
				continue
			}
			pill := metaPill(item.Text, item.Tone)
			if item.Tooltip != "" {
				pill.Tooltip(item.Tooltip)
			}
		}
	})
}

func lobeColorPicker(color *style.Color) ui.Element {
	well := bindControl(color, ui.ColorWell)
	holdViewWhile(well.PopupOpen)
	return well
}

// panelHeader is the row every panel starts with, the same height in each,
// so titles and actions line up across the workbench. A native grid of
// equal flexible sides around the middle centers it in the panel in the
// same layout pass, as the top bar does; the middle shrinks, as a file name
// does.
func panelHeader(start, middle, end func()) {
	panelHeaderBox(false, start, middle, end)
}

func panelHeaderRule(start, middle, end func()) {
	panelHeaderBox(true, start, middle, end)
}

func panelHeaderBox(hairline bool, start, middle, end func()) {
	look := studioColors()
	grid := ui.Box().Style(style.Columns(style.Tracks(style.Fr(1), style.FitContent(), style.Fr(1))), style.Height(em(headerSize)), style.Padding(0, em(8)), style.GapX(em(4)), style.Align(style.Center), style.NoShrink(true), style.Background(look.panel))
	if hairline {
		grid.Style(style.Shadow(style.BoxShadow{Inset: true, Y: -1, Color: look.hairline}))
	}
	grid.Children(func() {
		side := func(justify style.Alignment, gap float32, content func()) {
			row := ui.Row().Style(style.Gap(gap), style.Justify(justify), style.Align(style.Center), style.MinWidth(0))
			if content != nil {
				row.Children(content)
			}
		}
		side(style.Start, em(8), start)
		ui.Row().Style(style.MinWidth(0), style.Gap(em(8)), style.Align(style.Center)).Children(func() {
			if middle != nil {
				middle()
			}
		})
		side(style.End, em(4), end)
	})
}

// Use MyGo's disclosure for native click, keyboard and expanded-state
// semantics. The existing splitter owns body sizing in the same frame;
// Collapsible.Panel's intrinsic-height animation would resize our scroll panes.
func (a *NativeApp) panelDisclosure(collapsed *bool, height float32, collapseLabel, expandLabel string, restoreHeight func()) {
	c := ui.Current()
	wasCollapsed := *collapsed
	open := !wasCollapsed && height > em(headerSize)+1.01
	label, angle := expandLabel, float32(0)
	if open {
		label, angle = collapseLabel, 180
	}
	// The editor's undo toolbar disappears when folded. Keep this identity
	// stable so its keyboard focus survives that sibling being removed.
	disclosure := disclosureControl(&open)
	disclosure.Trigger.Key("panel-disclosure")
	trigger := disclosure.Trigger.Style(style.Width(em(26)), style.Height(em(26))).Style(style.Align(style.Center), style.Justify(style.Center)).Style(style.Radius(c.Theme().Radius)).Label(label).Tooltip(label).OnChange(viewAction(func() {
		if open && !wasCollapsed {
			// A title-only ratio saved before disclosures has no expanded
			// height to restore. Reopen it at the existing default ratio.
			restoreHeight()
		}
		*collapsed = !open
		a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
	}))
	{
		trigger.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}
	trigger.Children(func() {
		icon("chevron-down").Style(style.Rotate(angle))
	})
}

func designHeading(text string, size float32, level int) ui.Element {
	return ui.Text(text).Role(ui.RoleHeading).Level(level).Style(style.FontSize(em(size)), style.FontWeight(600))
}

func panelTitle(text string) ui.Element {
	return designHeading(text, headingSize, 2).Style(style.SingleLine(true))
}

// dialogTitle opens every dialog.
func dialogTitle(text string) ui.Element {
	return designHeading(text, titleSize, 1)
}

// Forms take their natural content height while keeping one fixed dialog width.
// A positive height is reserved for unbounded readers/lists; locking width for
// every dialog guarantees dropdown options and inner content never resize the shell.
func fixedDialog(open *bool, title string, width, height float32, body, actions func()) {
	fixedDialogShell(open, title, width, height, true, body, actions)
}

func fixedDialogShell(open *bool, title string, width, height float32, showClose bool, body, actions func(), dismiss ...func()) {
	c := ui.Current()
	vw := c.Size().Get().Width
	vh := c.Size().Get().Height
	look := studioColors()

	dialogWidth := min(em(width+40), vw-em(40))
	// Short windows keep the same order with tighter room between groups.
	between, edge := float32(groupGap), float32(20)
	if vh < em(760) {
		between, edge = 16, 14
	}
	showModal(open, func(panel ui.Element) {
		// The Lobe modal sizes all fields in this frame, without wrapping the
		// whole form in a scroll view or leaving a dismissing panel mounted.
		shell := panel.Style(style.Direction(style.Vertical)).Style(style.Width(dialogWidth)).Style(style.MaxWidth(dialogWidth)).Style(style.Radius(em(12))).Style(style.Background(look.panel)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Label(title)
		if height > 0 {
			shell.Style(style.Height(min(em(height+40), vh-em(40))))
		}
		// Title, body and actions are told apart by position and room, not
		// by rules: a dialog draws no line under its title or above its
		// actions, as GoCut's dialogs do. Groups inside the body are
		// separated by sectionGap.
		shell.Children(func() {
			ui.Row().Style(style.Padding(em(edge-2), em(14), em(8), em(formInset)), style.Gap(em(16)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				dialogTitle(title).Style(style.Grow(1), style.MinWidth(0))
				if showClose {
					dialogCloseButton(func() { *open = false })
				}
			})
			content := ui.Column().Style(style.Gap(em(fieldGap)))
			if height > 0 {
				content.Style(style.Grow(1)).Style(style.MinHeight(0))
			}
			if actions != nil {
				content.Style(style.Gap(em(between))).Style(style.Padding(em(8), em(formInset), em(4), em(formInset)))
			}
			content.Children(body)
			if actions != nil {
				ui.Row().Style(style.Padding(em(edge-4), em(formInset), em(edge), em(formInset)), style.Gap(em(8)), style.Justify(style.End), style.Align(style.Center), style.NoShrink(true), style.Background(look.panel)).Children(actions)
			}
		})
	}, dismiss...)
}

// Confirmations use the same native modal chrome, but size to their message.
// Modal retains focus trapping, Escape and focus restoration; callers keep
// AlertDialog's chosen-index contract, including cancellation via Escape.
const dialogDismissed = -2

func confirmationDialog(done func(int), open *bool, title, message string, buttons ...string) {
	if !*open {
		return
	}
	finish := func(index int) {
		if !*open {
			return
		}
		*open = false
		if done != nil {
			done(index)
		}
		refreshView()
	}
	fixedDialogShell(open, title, 600, 0, false, func() {
		ui.Text(message).Style(style.LineHeight(1.5))
	}, func() {
		for i, label := range buttons {
			button := lobeButton
			if i == len(buttons)-1 {
				button = lobePrimaryButton
			}
			button(label).Style(style.NoShrink(true)).OnClick(viewAction(func() { finish(i) }))
		}
	}, func() { finish(dialogDismissed) })
}

// muted is secondary text, as units, counts and hints.
func muted(text string) ui.Element {
	return ui.Text(text).Style(style.TextColor(style.Palette.TextMuted))
}

// Selected rows use a soft studio tint with primary ink, so secondary row
// text keeps a high-contrast muted tone that lifts subtly on selection.
func rowMuted(text string, chosen bool) ui.Element {
	c := ui.Current()
	t := c.Theme()
	color := style.Palette.TextMuted
	if chosen {
		color = t.Text.Mix(t.TextMuted, 0.45)
		if c.Preferences().HighContrast {
			color = style.Palette.Text
		}
	}
	return ui.Text(text).Style(style.TextColor(color))
}

// rowFaint is a row's reference metadata (numbers, times): one step below
// muted, so it never competes with the row's own text, chosen or not.
func rowFaint(text string, chosen bool) ui.Element {
	c := ui.Current()
	color := style.Palette.TextMuted.Alpha(0.7)
	if chosen {
		color = style.Palette.TextMuted
	}
	if c.Preferences().HighContrast {
		color = style.Palette.TextMuted
	}
	return ui.Text(text).Style(style.TextColor(color))
}

// Within a panel, headings and tool groups retain their normal native rule.
func separator() ui.Element {
	return ui.Divider().Style(style.Background(studioColors().hairline))
}

// Each resizable region is a flat pane; the window's dark chrome shows in the
// gutters between panes, which separate them without drawing lines.
func workbenchPanel(look studio, content func()) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip), style.Background(look.panel)).Children(content)
}

// Every resizable boundary across all five workspaces is the same dark
// gutter at rest and reveals a subtle centered grip icon when hovered.
func splitTheme(normal *ui.Theme) ui.Theme {
	look := studioColors()
	quiet := *normal
	quiet.Border = look.hairline
	quiet.Accent = look.hairline.Mix(normal.Text, 0.25)
	return quiet
}

func panelSplit(vertical bool, share *float32, first, second, changed func(), limits ...ui.SplitLimits) ui.Element {
	c := ui.Current()
	normal := c.Theme()
	quiet := splitTheme(normal)
	split := ui.SplitPercent
	if vertical {
		split = ui.SplitVerticalPercent
	}
	paneRev := ui.NewSignal(uint64(0))
	var firstPane, secondPane ui.Element
	pane := func(dst *ui.Element, content func()) func() {
		return func() {
			*dst = ui.Themed(normal).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Transparent)).Children(func() {
				ui.DynamicOn(paneRev.Get, func(uint64) {
					content()
				})
			})
		}
	}
	return ui.Themed(&quiet).Style(style.MinHeight(0), style.MinWidth(0), style.Background(style.Transparent)).Children(func() {
		// The groove itself is the handle: the resize cursor shows it, with
		// no grip icon drawn over the panels.
		v := ui.NewSignal(*share)
		sp := split(v, pane(&firstPane, first), pane(&secondPane, second)).Gap(panelGap)
		if len(limits) > 0 {
			sp.Limits(limits[0])
		}
		sp.Style(style.Width(style.Fill), style.Height(style.Fill)).OnChange(func() {
			*share = v.Peek()
			if changed != nil {
				changed()
			}
			paneRev.Update(func(n uint64) uint64 { return n + 1 })
		})
	})
}

// studioSplit applies the same groove splitter as panelSplit to fixed-pixel
// studio workspaces.
func studioSplit(vertical, secondSide bool, size *float32, gap, reset float32, limits ui.SplitLimits, first, second, changed func()) ui.Element {
	c := ui.Current()
	normal := c.Theme()
	quiet := splitTheme(normal)
	split := ui.Split
	if vertical {
		split = ui.SplitVertical
	}
	paneRev := ui.NewSignal(uint64(0))
	var firstPane, secondPane ui.Element
	pane := func(dst *ui.Element, content func()) func() {
		return func() {
			*dst = ui.Themed(normal).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Transparent)).Children(func() {
				ui.DynamicOn(paneRev.Get, func(uint64) {
					content()
				})
			})
		}
	}
	return ui.Themed(&quiet).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.MinWidth(0), style.Background(style.Transparent)).Children(func() {
		v := ui.NewSignal(*size)
		s := split(v, pane(&firstPane, first), pane(&secondPane, second))
		if secondSide {
			s.Second()
		}
		s.Gap(gap).Reset(reset).Limits(limits).Style(style.Width(style.Fill), style.Height(style.Fill)).OnChange(func() {
			*size = v.Peek()
			if changed != nil {
				changed()
			}
			paneRev.Update(func(n uint64) uint64 { return n + 1 })
		})
	})
}

// inspectorScroll is an inspector's scrolling body without side padding, so
// each inspectorBlock can draw its full-width dividing hairline.
func inspectorScroll(body func()) {
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Padding(0, em(4), 0, 0)).Children(body)
	})
}

// inspectorBlock is one GoCut inspector section: a level-3 heading, its
// rows and controls, generous padding and one full-width hairline below.
// Blocks, not lines between fields, separate unrelated groups.
func inspectorBlock(title string, action, body func()) ui.Element {
	look := studioColors()
	return ui.Column().Style(style.MinWidth(0), style.Padding(em(12), em(panelPad)), style.Gap(em(8)), style.Shadow(style.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: look.hairline, Inset: true})).Role(ui.RoleGroup).Label(title).
		Children(func() {
			if title != "" {
				ui.Row().Style(style.MinWidth(0), style.MinHeight(em(20)), style.Gap(em(controlGap)), style.Align(style.Center)).Children(func() {
					designHeading(title, groupHeadingSize, 3).Style(style.Grow(1), style.MinWidth(0))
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
func parameterGroup(title string, action, fields func()) {
	ui.Column().Style(style.MinWidth(0), style.Gap(em(12))).Role(ui.RoleGroup).Label(title).Children(func() {
		ui.Row().Style(style.MinWidth(0), style.Gap(em(controlGap)), style.Align(style.Center)).Children(func() {
			designHeading(title, groupHeadingSize, 3).Style(style.Grow(1), style.MinWidth(0))
			if action != nil {
				action()
			}
		})
		ui.Column().Style(style.MinWidth(0), style.Gap(em(fieldGap))).Children(fields)
	})
}

// collapsibleParameterGroup pairs a flat level-3 inspector heading with native
// disclosure semantics without multi-frame height animations.
func collapsibleParameterGroup(key, title string, open bool, onToggle func(bool), fields func()) {
	ui.Column().Style(style.MinWidth(0), style.Gap(em(12))).Role(ui.RoleGroup).Children(func() {
		expanded := open
		disclosure := disclosureControl(&expanded)
		disclosure.Trigger.Key(key)
		trigger := disclosure.Trigger.Style(style.Width(style.Fill)).Style(style.MinWidth(0)).Style(style.MinHeight(em(32))).
			Style(style.Padding(em(4), 0)).Style(style.Radius(em(6))).Style(style.Gap(em(controlGap))).
			Style(style.Align(style.Center)).Style(style.Cursor(style.CursorPointer)).Label(title).OnChange(viewAction(func() {
			onToggle(expanded)
		}))
		{
			trigger.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
		}
		angle := float32(0)
		if open {
			angle = 180
		}
		trigger.Children(func() {
			designHeading(title, groupHeadingSize, 3).Style(style.Grow(1), style.MinWidth(0)).IgnoreInput(true)
			ui.Box().Style(style.Width(em(24)), style.Height(em(24)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).IgnoreInput(true).Children(func() {
				icon("chevron-down").Style(style.TextColor(style.Palette.TextMuted)).Style(style.Rotate(angle))
			})
		})
		if open {
			ui.Column().Style(style.MinWidth(0), style.Gap(em(fieldGap))).Children(fields)
		}
	})
}

func formSection(title string, level int, action, fields func()) ui.Element {
	size := float32(headingSize)
	if level == 3 {
		size = groupHeadingSize
	}
	return ui.Column().Style(style.MinWidth(0), style.Gap(em(fieldGap))).Role(ui.RoleGroup).Label(title).Children(func() {
		ui.Row().Style(style.MinWidth(0), style.Gap(em(controlGap)), style.Align(style.Center)).Children(func() {
			designHeading(title, size, level).Style(style.Grow(1), style.MinWidth(0))
			if action != nil {
				action()
			}
		})
		ui.Column().Style(style.MinWidth(0), style.Gap(em(fieldGap))).Children(fields)
	})
}

// dialogSection renders a flat modal group led by a Level-2 heading, keeping
// clean spacing without nested card boxes.
func dialogSection(title string, action, fields func()) ui.Element {
	return ui.Column().Style(style.MinWidth(0), style.Gap(em(10))).Role(ui.RoleGroup).Label(title).Children(func() {
		// Reserve one capsule/infoHint height so toggling an optional section
		// hint never shifts dialog geometry.
		ui.Row().Style(style.MinWidth(0), style.MinHeight(em(24)), style.Gap(em(controlGap)), style.Align(style.Center)).Children(func() {
			designHeading(title, headingSize, 2).Style(style.Grow(1), style.MinWidth(0))
			if action != nil {
				action()
			}
		})
		ui.Column().Style(style.MinWidth(0), style.Gap(em(12))).Children(fields)
	})
}

// designField gives vertical form fields a 3-tier typographic hierarchy:
// section heading (16-18 semibold Text) > field label (13 medium TextMuted) >
// control value (15 Text). Each child control keeps its own native Label.
func designField(label string, content func() ui.Element) ui.Element {
	return designFieldError(label, "", content)
}

func designFieldError(label, errText string, content func() ui.Element) ui.Element {
	return ui.Column().Style(style.MinWidth(0), style.Gap(em(4))).Children(func() {
		// Mark the static caption non-interactive so headless/accessibility
		// clicks targeting the field name always hit the control below it.
		ui.Text(label).Style(style.FontSize(em(captionSize)), style.FontWeight(500), style.TextColor(style.Palette.TextMuted)).IgnoreInput(true)
		content()
		if errText != "" {
			ui.Text(errText).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Danger))
		}
	})
}

// settingsSurface holds one group's controls on a single recessed surface:
// the surface, not lines, tells which controls belong together. Surfaces
// are never nested.
func settingsSurface(content func()) ui.Element {
	return ui.Column().Style(style.MinWidth(0), style.Gap(em(12)), style.Padding(em(14)), style.Radius(em(8)), style.Background(studioColors().well)).Children(content)
}

// settingsListSurface is settingsSurface for label and control rows, which
// hairlines inside the surface divide.
func settingsListSurface(content func()) ui.Element {
	return ui.Column().Style(style.MinWidth(0), style.Padding(em(2), em(14)), style.Radius(em(8)), style.Background(studioColors().well)).Children(content)
}

// modalInsetSurface gives recessed list, code and detail containers inside
// dialogs a clean depth contrast in both appearances.
func modalInsetSurface() style.Color {
	look := studioColors()
	return look.well
}

// parameterGrid sets a deliberate density ceiling instead of packing every
// field that happens to fit on one line: at most maximum cells a line, each
// at least minimum wide; narrow panes become one column without shrinking
// text. Native flex wrapping decides the lines from the real width in the
// same layout pass. No size measured in an earlier frame decides the
// layout, so a page is placed correctly in its first frame (see
// layout_frame_test.go).
func parameterGrid(minimum float32, maximum int, cells ...func()) ui.Element {
	// A basis between 1/(maximum+1) and 1/maximum of the line lets at most
	// maximum cells share it; growing fills it.
	share := 50 * (1/float32(maximum) + 1/float32(maximum+1))
	return ui.Row().Style(style.Wrap(true), style.GapX(em(20)), style.GapY(em(16)), style.Align(style.Start)).Children(func() {
		for _, cell := range cells {
			ui.Column().Style(style.Grow(1), style.Basis(style.Percent(share)), style.MinWidth(em(minimum))).Children(cell)
		}
	})
}

// resizableArea is a list or panel of a height the user drags with the
// grip under it, as a resizable table in a settings page: long content
// gets room instead of a fixed small box. changed is called as the
// height changes, to keep it.
func resizableArea(height *float32, minimum float32, changed func(), body func()) {
	*height = max(minimum, *height)
	ui.Column().Style(style.NoShrink(true), style.Gap(0)).Children(func() {
		ui.Column().Style(style.Height(*height), style.NoShrink(true), style.MinHeight(0)).Children(body)
		// The edge is the handle, as the panels' grooves: the resize cursor
		// and a hairline while hovered, no grip icon.
		grip := ui.Box().Style(style.Width(style.Fill), style.Height(em(10)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorResizeNS)).Label(locales.A11yResizeList()).Focusable()
		line := style.Transparent
		over := ui.NewSignal(false)
		grip.OnHover(over.Set)
		lineActive := style.Palette.TextMuted.Alpha(0.5)
		resizeGrip(grip, nil, func(dy float32) {
			*height = max(minimum, *height+dy)
			changed()
		})
		grip.OnShortcut(0, ui.KeyDown, viewAction(func() {
			*height += em(24)
			changed()
		}))
		grip.OnShortcut(0, ui.KeyUp, viewAction(func() {
			*height = max(minimum, *height-em(24))
			changed()
		}))

		grip.Children(func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(line), style.When(over, style.Background(lineActive)))
		})
	})
}
