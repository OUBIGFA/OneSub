package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type subtitleLengthGuide struct {
	visible     bool
	initialized bool
	position    ui.Point
}

// The guide uses MyGo's own Divider and bounded horizontal Draggable. It lives
// above the table, outside the virtual rows, so scrolling and text layout stay
// unchanged. A wider transparent hit area makes the thin line easy to grab.
func (guide *subtitleLengthGuide) view(width float32) {
	if !guide.visible {
		return
	}
	hitWidth := em(12)
	maximum := max(0, width-em(subtitleNavigationRailSize)-hitWidth)
	if !guide.initialized {
		guide.position.X, guide.initialized = maximum*.75, true
	}
	// MyGo clamps the bound offset even at rest. Do not bind an out-of-view
	// position while a pane resize excludes it; only dragging changes it.
	if guide.position.X > maximum {
		return
	}
	offset := ui.NewSignal(guide.position)
	ui.Watch(offset.Get, func(v, _ ui.Point) { guide.position = v })
	ui.Row().Key("subtitle-length-guide").Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(hitWidth), s.Justify(s.Center), s.Cursor(s.CursorResizeEW)).KeepFocus().Label(locales.SubtitleLengthGuide()).
		Draggable(offset, ui.DraggableOptions{Axis: s.Horizontal, Bounds: &ui.Rect{W: maximum}, Rigid: true}).
		Children(func() {
			ui.Divider().Style(s.Width(em(2)), s.Height(s.Fill), s.Background(s.Hex("#ec4899")))
		})
}
