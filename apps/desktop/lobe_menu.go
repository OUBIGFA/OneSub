package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/native/action"
)

// Command availability and effects are shared by toolbar and context menus;
// MyGo owns their actual rendering, focus, keyboard and popup behavior.
type menuCommand struct {
	Key, Label, Icon, Hotkey                      string
	Disabled, Checkable, Checked, Danger, Divider bool
	Run                                           func()
}

type commandItem struct {
	Key, Label, Hotkey, Extra                     string
	Icon                                          *ui.SVG
	Disabled, Checkable, Checked, Danger, Divider bool
}
type menuContent struct {
	ItemsFunc func() []commandItem
	OnOpen    func()
}

func commandMenu(build func() []menuCommand, onOpen []func(), commands *[]menuCommand) menuContent {
	p := menuContent{ItemsFunc: func() []commandItem {
		*commands = build()
		items := make([]commandItem, 0, len(*commands))
		for _, cmd := range *commands {
			k := cmd.Key
			if k == "" {
				k = cmd.Label
			}
			items = append(items, commandItem{Key: k, Label: cmd.Label, Icon: icons[cmd.Icon], Hotkey: cmd.Hotkey, Disabled: cmd.Disabled, Checkable: cmd.Checkable, Checked: cmd.Checked, Danger: cmd.Danger, Divider: cmd.Divider})
		}
		return items
	}}
	if len(onOpen) > 0 {
		p.OnOpen = onOpen[0]
	}
	return p
}
func (p menuContent) build(choose func(string)) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if p.OnOpen != nil {
			p.OnOpen()
		}
		for _, entry := range p.ItemsFunc() {
			if entry.Divider {
				m.Separator()
				continue
			}
			item := m.Item(entry.Label).ID(entry.Key).Disabled(entry.Disabled)
			if entry.Danger {
				item.Danger()
			}
			if entry.Checkable {
				item.Checked(entry.Checked)
			}
			if entry.Icon != nil {
				if ic, err := mygo.NewMenuIconSVG(entry.Icon, true); err == nil {
					item.Icon(ic)
				}
			}
			if entry.Hotkey != "" {
				item.Trailing(entry.Hotkey)
			} else if entry.Extra != "" {
				item.Trailing(entry.Extra)
			}
			item.OnClick(func() { choose(entry.Key); refreshView() })
		}
	}
}
func popupCommands(p menuContent, styleButton func(ui.Element), choose func(string)) {
	button := ui.ButtonBase()
	styleButton(button)
	button.PopoverMenuButton(p.build(choose))
}
func contextCommands(target ui.Element, p menuContent, choose func(string)) {
	target.ContextMenu(p.build(choose))
}
func runMenuCommand(chosen string, commands []menuCommand) {
	if chosen == "" {
		return
	}
	for _, command := range commands {
		key := command.Key
		if key == "" {
			key = command.Label
		}
		if key == chosen && !command.Disabled && !command.Divider && command.Run != nil {
			command.Run()
			return
		}
	}
}

func lobeMenuButton(label, glyph string, compact bool, build func() []menuCommand, onOpen ...func()) ui.Element {
	return menuButtonWithVariant(label, glyph, compact, lobeAction.Default, build, onOpen...)
}

func quietMenuButton(label, glyph string, compact bool, build func() []menuCommand, onOpen ...func()) ui.Element {
	return menuButtonWithVariant(label, glyph, compact, lobeAction.Text, build, onOpen...)
}

func menuButtonWithVariant(label, glyph string, compact bool, variant lobeAction.ButtonVariant, build func() []menuCommand, onOpen ...func()) ui.Element {
	var trigger ui.Element
	var commands []menuCommand
	props := commandMenu(build, onOpen, &commands)
	popupCommands(props, func(t ui.Element) {
		if compact {
			trigger = lobeAction.StyleActionIcon(t, icons[glyph], lobeAction.ActionIconProps{Title: label, IconLabel: locales.A11yIconOf(label)}).Style(s.Width(em(26)), s.Height(em(26)))
		} else {
			trigger = lobeAction.StyleButton(t, "", lobeAction.ButtonProps{Variant: variant}).Label(label).Children(func() {
				if glyph != "" && glyph != "chevron-down" {
					icon(glyph).Label(locales.A11yIconOf(label))
				}
				ui.Text(label).Style(s.SingleLine(true))
				if glyph == "chevron-down" {
					icon(glyph).Label(locales.A11yIconOf(label))
				}
			})
		}
		if variant == lobeAction.Text {
			trigger.Style(s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
		}
	}, func(chosen string) { runMenuCommand(chosen, commands) })
	return trigger
}

func subtitleMenuTool(label, glyph string, layout subtitleToolbarLayout, build func() []menuCommand) ui.Element {
	var trigger ui.Element
	var commands []menuCommand
	props := commandMenu(build, nil, &commands)
	popupCommands(props, func(t ui.Element) {
		if layout.iconOnly(label) {
			trigger = lobeAction.StyleButton(t, "", lobeAction.ButtonProps{Variant: lobeAction.Text}).
				Label(label).Tooltip(label).Style(s.Height(em(32))).Style(s.Padding(0, em(6))).Style(s.Gap(em(2))).
				Style(s.Align(s.Center)).Style(s.Justify(s.Center)).Style(s.Shrink(0)).Children(func() {
				icon(glyph).Label(locales.A11yIconOf(label))
				ui.Icon(icons["chevron-down"]).Style(s.Width(em(10)), s.Height(em(10)), s.NoShrink(true))
			})
		} else {
			trigger = layout.button(label, lobeAction.StyleButton(t, "", lobeAction.ButtonProps{Variant: lobeAction.Text}).Label(label).Children(func() {
				icon(glyph).Label(locales.A11yIconOf(label))
				ui.Text(label).Style(s.SingleLine(true), s.Top(-1))
				ui.Icon(icons["chevron-down"]).Style(s.Width(em(12)), s.Height(em(12)), s.NoShrink(true))
			}))
		}
		{
			trigger.Style(s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
		}
	}, func(chosen string) { runMenuCommand(chosen, commands) })
	return trigger
}

func lobeContextMenu(target ui.Element, build func() []menuCommand, onOpen ...func()) {
	var commands []menuCommand
	props := commandMenu(build, onOpen, &commands)
	contextCommands(target, props, func(chosen string) { runMenuCommand(chosen, commands) })
}
