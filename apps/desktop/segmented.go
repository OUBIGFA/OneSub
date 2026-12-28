package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func segmentedFill(selected *int, labels ...string) ui.Element {
	return segments(selected, labels, nil, true)
}
func segments(selected *int, labels []string, glyphs []*ui.SVG, stretch bool) ui.Element {
	value := ui.NewSignal(*selected)
	parts := ui.SegmentedBase(value)
	group := parts.Group.Style(s.Align(s.Stretch), s.Padding(em(2)), s.Gap(em(2)), s.Radius(em(7)), s.Background(s.Palette.Surface)).OnChange(viewAction(func() { *selected = value.Peek() }))
	if stretch {
		group.Style(s.Width(s.Fill))
	}
	group.Children(func() {
		for i, label := range labels {
			b := parts.Segment().Label(label).Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(em(5)), s.Radius(em(5)), s.Padding(em(4), em(8)), s.MinHeight(em(24)), s.Cursor(s.CursorPointer), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(studioColors().panel), s.TextColor(s.Palette.Text)))
			if stretch {
				b.Style(s.Grow(1))
			} else {
				b.Style(s.MinHeight(em(30)))
			}
			b.Children(func() {
				if i < len(glyphs) {
					ui.Icon(glyphs[i]).Style(s.Width(em(14)), s.Height(em(14)), s.NoShrink(true))
				}
				ui.Text(label).Style(s.SingleLine(true))
			})
		}
	})
	return group
}

type settingsTab struct {
	Label string
	Icon  *ui.SVG
}

func settingsTabs(selected *int, items []settingsTab) ui.Element {
	v := ui.NewSignal(*selected)
	tabs := ui.TabsBase(v)
	return tabs.List.Style(s.Direction(s.Vertical), s.Gap(em(4))).OnChange(viewAction(func() { *selected = v.Peek() })).Children(func() {
		for _, it := range items {
			tabs.Tab().Label(it.Label).Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Start), s.Padding(em(8), em(12)), s.Gap(em(10)), s.Radius(em(6)), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(studioColors().selected), s.TextColor(navigationInk(ui.Current().Theme())))).Children(func() {
				if it.Icon != nil {
					ui.Icon(it.Icon).Style(s.Width(em(16)), s.Height(em(16)))
				}
				ui.Text(it.Label).Style(s.SingleLine(true))
			})
		}
	})
}
