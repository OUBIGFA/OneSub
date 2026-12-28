package main

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type rowNavPending struct {
	kind  uint8 // 0=none, 1=scrollTo, 2=scrollToEnd, 3=scrollToEdge
	index int
	align s.Alignment
	toEnd bool
	anim  []ui.Animation
}

// The current native list owns virtualization. Only its position, column
// widths and the pending navigation survive replacing the underlying data.
type rowNavigation struct {
	rows       *ui.ListElement[int, int]
	scroll     lazyScroll
	pending    rowNavPending
	Columns    ui.TableLayout
	RowGutter  float32
	Selected   *int
	selection  *ui.Signal[int]
	Label      func(int) string
	OnRowClick func(int, bool)
}

func rowIndices(n int) []int {
	r := make([]int, n)
	for i := range r {
		r[i] = i
	}
	return r
}
func rowIndex(i int) int { return i }
func (n *rowNavigation) attach(rows *ui.ListElement[int, int], owner ui.Element) {
	replay := n.pending.kind != 0 && (n.rows == nil || n.rows.HasPendingScroll())
	pending := n.pending
	n.pending = rowNavPending{}
	n.rows = rows
	rows.TrackScroll(n.scroll.raw())
	if n.Label != nil {
		rows.RowLabel(n.Label)
	}
	if n.Selected != nil {
		target := n.Selected
		value := ui.NewSignal(*target)
		n.selection = value
		rows.Select(value).MenuKeepsSelection()
		owner.OnChange(viewAction(func() {
			*target = value.Peek()
		}))
		if n.OnRowClick != nil {
			rows.OnRowPress(n.OnRowClick)
		}
	}
	if replay {
		n.scroll.raw().CancelRestore()
		switch pending.kind {
		case 1:
			rows.ScrollTo(pending.index, pending.align, pending.anim...)
		case 2:
			rows.ScrollToEnd()
		case 3:
			rows.ScrollToEdge(pending.toEnd, pending.anim...)
		}
	}
}
func (n *rowNavigation) list(count int, content func(int)) ui.Element {
	rows := ui.List(rowIndices(count), rowIndex, func(i int, _ ui.ListRow) { content(i) })
	n.attach(rows, rows.Element)
	return rows.Element
}
func (n *rowNavigation) ScrollTo(index int, align s.Alignment, animation ...ui.Animation) {
	n.pending = rowNavPending{kind: 1, index: index, align: align, anim: slices.Clone(animation)}
	n.scroll.raw().CancelRestore()
	if n.rows != nil {
		n.rows.ScrollTo(index, align, animation...)
	}
}
func (n *rowNavigation) ScrollToEnd() {
	n.pending = rowNavPending{kind: 2}
	n.scroll.raw().CancelRestore()
	if n.rows != nil {
		n.rows.ScrollToEnd()
	}
}
func (n *rowNavigation) ScrollToEdgeAnimated(toEnd bool, animation ui.Animation) {
	n.pending = rowNavPending{kind: 3, toEnd: toEnd, anim: []ui.Animation{animation}}
	n.scroll.raw().CancelRestore()
	if n.rows != nil {
		n.rows.ScrollToEdge(toEnd, animation)
	}
}
func (n *rowNavigation) StopScroll() {
	n.pending = rowNavPending{}
	if n.rows != nil {
		n.rows.ScrollBy(0)
	}
}
func (n *rowNavigation) Visible() (int, int) {
	if n.rows == nil {
		return 0, -1
	}
	first, last := n.rows.Visible()
	// MyGo's native list reports a half-open range. The old list state
	// exposed an inclusive last row, which the workbench navigation contract
	// and its callers still use.
	if last <= first {
		return first, first - 1
	}
	return first, last - 1
}
func (n *rowNavigation) AtEnd() bool     { return n.rows != nil && n.rows.AtEnd() }
func (n *rowNavigation) Scrolling() bool { return n.scroll.Scrolling() }
