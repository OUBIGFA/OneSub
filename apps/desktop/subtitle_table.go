package main

import (
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The floating navigation capsule mirrors the left selection gutter.
const subtitleNavigationRailSize = 40

// A quick departure and a longer, non-bouncing tail confirm edge navigation
// without changing the shorter cadence used for ordinary playback following.
var subtitleNavigationAnimation = ui.Animation{
	Duration: 420 * time.Millisecond,
	Ease:     ui.CubicBezier(0.22, 1, 0.36, 1),
}

// subtitleSelectionColumn reserves the mirrored left gutter for row checks.
// The column remains present when selection is off; its cells are empty then.
func subtitleSelectionColumn() ui.TableColumn {
	width := em(subtitleNavigationRailSize)
	return ui.TableColumn{ID: "selection", Width: width, MinWidth: width, Fixed: true}
}

// The native table owns the row background underneath the navigation capsule.
func subtitleTable(state *rowNavigation, columns []ui.TableColumn, count int, cell func(int, int), onNavigate func(toEnd bool), cellMenu ...func(row int, target ui.Element)) ui.Element {
	return subtitleTableWithGuide(state, columns, count, cell, onNavigate, nil, nil, nil, 0, cellMenu...)
}

func subtitleTableWithGuide(state *rowNavigation, columns []ui.TableColumn, count int, cell func(int, int), onNavigate func(toEnd bool), locate, actions func(), guide *subtitleLengthGuide, width float32, cellMenu ...func(row int, target ui.Element)) ui.Element {
	return subtitleTableWithEmpty(state, columns, count, cell, onNavigate, locate, actions, guide, width, nil, cellMenu...)
}

func subtitleTableWithEmpty(state *rowNavigation, columns []ui.TableColumn, count int, cell func(int, int), onNavigate func(toEnd bool), locate, actions func(), guide *subtitleLengthGuide, width float32, emptyState func(), cellMenu ...func(row int, target ui.Element)) ui.Element {
	// Keep every header whole even when that leaves little room for text:
	// MyGo scrolls the table horizontally instead of ellipsizing labels.
	c := ui.Current()
	for i := range columns {
		width, _ := textExtent(0, ui.Span{Text: columns[i].Title, Style: s.FontWeight(600)})
		columns[i].MinWidth = max(columns[i].MinWidth, width+c.Theme().Space(5))
	}
	contentColumns := len(columns)

	// Header alignment is independent of body cells; retain their existing
	// reading alignment and center only the list's non-subtitle headings.
	headerCell := func(header ui.Element, col int) {
		header.Style(s.FontSize(em(captionSize))).Style(s.FontWeight(600)).Style(s.TextColor(s.Palette.TextMuted))
		if col < contentColumns && columns[col].Title != locales.ListColumnText() && columns[col].Title != locales.TabSource() && columns[col].Title != locales.TabTranslation() {
			header.Style(s.Justify(s.Center))
		}
	}
	// Keep native blue and white even while the editor has focus.

	// Reserve text space inside the row, keeping the scrollbar outside it.
	// MyGo 1.0's Table already subtracts TrackWidth from the row's column room,
	// so only the remaining navigation-rail width needs an explicit gutter column.
	rail := em(subtitleNavigationRailSize)
	gap := em(4)
	barRoom := c.Theme().ScrollbarStyle.Resolve(c.Theme()).TrackWidth
	if navGutter := rail + gap - barRoom; navGutter > 0 {
		columns = append(columns, ui.TableColumn{ID: "navigation-gutter", Width: navGutter, Fixed: true})
	}

	state.RowGutter = scrollbarLane()

	cellElement := func(target ui.Element, row, col int) {
		if col < contentColumns && len(cellMenu) > 0 {
			cellMenu[0](row, target)
		}
	}
	var table ui.Element
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Padding(0, 0, 0, em(8)), s.Overflow(s.ClipY)).Children(func() {
		grid := ui.Table(rowIndices(count), rowIndex, columns, func(row, col int) {
			if col < contentColumns {
				cell(row, col)
			}
		}).RowHeight(0).HeaderCell(headerCell).CellElement(cellElement).RoundRows().Style(s.Grow(1), s.MinWidth(0))
		table = grid.Element
		layout := ui.NewSignalFunc(state.Columns, ui.TableLayout.Equal)
		grid.Columns(layout)
		ui.WatchFunc(layout.Get, func(v, _ ui.TableLayout) { state.Columns = v }, ui.TableLayout.Equal)
		grid.Rows.KeepAccent().SelectionColor(c.Theme().Accent).SelectionTextColor(c.Theme().AccentText).Style(s.Padding(em(4), state.RowGutter, em(4), 0), s.Gap(em(2)))
		state.attach(grid.Rows, table)
		if guide != nil {
			guide.view(width - state.RowGutter - gap)
		}
		if count == 0 && emptyState != nil {
			ui.Column().Style(s.Position(s.Absolute), s.Top(em(36)), s.Bottom(0), s.Left(em(8)), s.Right(state.RowGutter+rail+gap), s.Align(s.Center), s.Justify(s.Center), s.Gap(em(12)), s.Padding(em(16))).Children(func() { emptyState() })
		}
		ui.Column().Style(s.Position(s.Absolute), s.Bottom(em(8)), s.Right(state.RowGutter+gap), s.Width(rail), s.Background(studioColors().panel), s.BorderWidth(1), s.BorderColor(s.Palette.
			Border), s.Radius(rail/2), s.Padding(gap), s.Gap(em(8)), s.Align(s.Center)).KeepFocus().Children(func() {
			if locate != nil {
				locate()
			}
			subtitleNavButton(toolIcon(locales.ListTop(), "arrow-up-to-line")).Disabled(count == 0).OnClick(func() {
				onNavigate(false)
				state.ScrollToEdgeAnimated(false, subtitleNavigationAnimation)
			})
			subtitleNavButton(toolIcon(locales.ListBottom(), "arrow-down-to-line")).Disabled(count == 0).OnClick(func() {
				onNavigate(true)
				// Include the bottom of an unusually tall last row in the landing.
				state.ScrollToEdgeAnimated(true, subtitleNavigationAnimation)
			})
			if actions != nil {
				actions()
			}
		})
	})
	return table
}

func subtitleNavButton(button ui.Element) ui.Element {
	size := em(subtitleNavigationRailSize - 8)
	return button.Style(s.Width(size), s.Height(size)).Style(s.Radius(size / 2)).Style(s.Shrink(0))
}

// Selected secondary cells inherit the table's white foreground.
func subtitleSecondary(text string, chosen bool) ui.Element {
	if chosen {
		return ui.Text(text)
	}
	return muted(text)
}

func subtitleMetadata(text string, chosen bool) ui.Element {
	if chosen {
		return ui.Text(text)
	}
	return rowFaint(text, false)
}

// scrollbarLane is the width a scroll container reserves for its bar: the
// bar's track and a gap, so the bar never lies over a row, a block or text.
func scrollbarLane() float32 {
	c := ui.Current()
	return c.Theme().ScrollbarStyle.Resolve(c.Theme()).TrackWidth + em(2)
}
