package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

type pickerOption struct {
	Value, Label string
	Disabled     bool
}
type pickerOptions struct {
	Options                               []pickerOption
	Placeholder                           string
	Size                                  lobeTheme.Size
	Borderless, Filled, Disabled, ShowAll bool
	RenderLabel                           func(pickerOption, bool)
}

func optionPicker(value *string, p pickerOptions) ui.Element {
	v := ui.NewSignal(*value)
	parts := ui.SelectBase(v)
	holdViewWhile(parts.Open)
	b := parts.Trigger.Disabled(p.Disabled).OnChange(viewAction(func() { *value = v.Peek() }))
	b.Style(s.MinWidth(0), s.Align(s.Center), s.Gap(em(6)), s.Padding(em(4), em(8)), s.Radius(em(6)), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)))
	if !p.Borderless {
		b.Style(s.Background(s.Palette.Surface))
		if !p.Filled {
			b.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		}
	}
	if p.Size == lobeTheme.Small {
		b.Style(s.MinHeight(em(22)), s.FontSize(em(11.5)))
	} else {
		b.Style(s.MinHeight(em(28)))
	}
	label := func(o pickerOption, inMenu bool) {
		if p.RenderLabel != nil {
			p.RenderLabel(o, inMenu)
		} else {
			elidedText(o.Label).Style(s.Grow(1))
		}
	}
	b.Children(func() {
		ui.Dynamic(func() {
			for _, o := range p.Options {
				if o.Value == v.Get() {
					label(o, false)
					return
				}
			}
			elidedText(p.Placeholder).Style(s.Grow(1))
		})
		icon("chevron-down")
	})
	parts.Popup(func(panel ui.Element) {
		height := min(ui.Current().Size().Get().Height-em(40), em(360))
		if p.ShowAll {
			height = ui.Current().Size().Get().Height - em(40)
		}
		panel.Style(s.Direction(s.Vertical), s.Overflow(s.Scroll), s.Padding(em(4), scrollbarLane(), em(4), em(4)), s.Background(studioColors().panel), s.Radius(em(8)), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.MaxHeight(height))
		for _, o := range p.Options {
			parts.Item(o.Value).Label(o.Label).Disabled(o.Disabled).Style(s.Padding(em(6), em(10)), s.MinHeight(em(28)), s.Align(s.Center), s.Radius(em(5)), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(studioColors().selected))).Children(func() { label(o, true) })
		}
	})
	return b
}
