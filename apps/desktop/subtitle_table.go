package main

import (
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// subtitleNavigationRailSize is shared by the fixed right navigation rail and
// the always-present left selection gutter, so the list keeps a mirrored frame.
const subtitleNavigationRailSize = 40

// A quick departure and a longer, non-bouncing tail confirm edge navigation
// without changing the shorter cadence used for ordinary playback following.
var subtitleNavigationAnimation = ui.Animation{
	Duration: 420 * time.Millisecond,
	Ease:     ui.CubicBezier(0.22, 1, 0.36, 1),
}

// subtitleSelectionColumn reserves the mirrored left gutter for row checks.
// The column remains present when selection is off; its cells are empty then.
func subtitleSelectionColumn(c *ui.Context) ui.TableColumn {
	width := em(c, subtitleNavigationRailSize)
	return ui.TableColumn{ID: "selection", Width: width, MinWidth: width, Fixed: true}
}

// The navigation rail sits beside the native table; the table keeps the
// scroll bar a lane of its own, so no control or row block overlaps it.
func subtitleTable(c *ui.Context, state *ui.ListState, columns []ui.TableColumn, count int, cell func(int, int), onNavigate func(toEnd bool), cellMenu ...func(row int, target ui.Element)) ui.Element {
	return subtitleTableWithGuide(c, state, columns, count, cell, onNavigate, nil, nil, nil, 0, cellMenu...)
}

func subtitleTableWithGuide(c *ui.Context, state *ui.ListState, columns []ui.TableColumn, count int, cell func(int, int), onNavigate func(toEnd bool), locate, actions func(*ui.Context), guide *subtitleLengthGuide, width float32, cellMenu ...func(row int, target ui.Element)) ui.Element {
	return subtitleTableWithEmpty(c, state, columns, count, cell, onNavigate, locate, actions, guide, width, nil, cellMenu...)
}

func subtitleTableWithEmpty(c *ui.Context, state *ui.ListState, columns []ui.TableColumn, count int, cell func(int, int), onNavigate func(toEnd bool), locate, actions func(*ui.Context), guide *subtitleLengthGuide, width float32, emptyState func(*ui.Context), cellMenu ...func(row int, target ui.Element)) ui.Element {
	// Keep every header whole even when that leaves little room for text:
	// MyGo scrolls the table horizontally instead of ellipsizing labels.
	for i := range columns {
		width, _ := c.MeasureText(0, ui.Span{Text: columns[i].Title, Weight: 600})
		columns[i].MinWidth = max(columns[i].MinWidth, width+c.Theme().Space(5))
	}
	contentColumns := len(columns)
	normal := c.Theme()
	// Header alignment is independent of body cells; retain their existing
	// reading alignment and center only the list's non-subtitle headings.
	state.HeaderCell = func(header ui.Element, col int) {
		header.FontSize(em(c, captionSize)).FontWeight(600).TextColor(normal.TextMuted)
		if col < contentColumns && columns[col].Title != locales.ListColumnText() && columns[col].Title != locales.TabSource() && columns[col].Title != locales.TabTranslation() {
			header.Justify(ui.Center)
		}
	}
	// Keep native blue and white even while the editor has focus.
	state.KeepAccent = true
	// A chosen row is a rounded block inset from everything around it: the
	// pane's edge, the header divider, the neighbouring rows and the scroll
	// bar, which keeps a lane of its own between the rows and the rail.
	state.RoundRows = true
	state.RowGutter = scrollbarLane(c)
	state.RowPadY, state.RowGap = em(c, 4), em(c, 2)
	state.CellElement = func(target ui.Element, row, col int) {
		if len(cellMenu) > 0 {
			cellMenu[0](row, target)
		}
	}
	var table ui.Element
	// The navigation rail is a column of its own beside the list, never a
	// layer over its rows or its scroll bar.
	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).PaddingLeft(em(c, 8)).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			table = ui.Table(c, state, columns, count, func(row, col int) {
				if col < contentColumns {
					cell(row, col)
				}
			}).Grow(1).MinWidth(0)
			if guide != nil {
				guide.view(c, width)
			}
			if count == 0 && emptyState != nil {
				ui.Column(c).Absolute().Top(em(c, 36)).Bottom(0).Left(0).Right(0).
					Center().Gap(em(c, 12)).Padding(em(c, 16)).Children(func() { emptyState(c) })
			}
		})
		// The rail holds its buttons and a 2 DIP margin each side; groups are
		// spaced by one button gap, so a short list still shows every group.
		const buttonSize, groupGap = 32, 8
		ui.Column(c).Width(em(c, buttonSize+4)).Shrink(0).MinHeight(0).ClipY().Justify(ui.End).AlignItems(ui.Center).
			Padding(em(c, 4), 0, em(c, 4), 0).Gap(em(c, groupGap)).KeepFocus().Children(func() {
			if locate != nil {
				ui.Column(c).Width(em(c, buttonSize)).Children(func() { locate(c) })
			}
			ui.Column(c).Width(em(c, buttonSize)).Gap(em(c, 8)).Children(func() {
				toolIcon(c, locales.ListTop(), "arrow-up-to-line").Disabled(count == 0).OnClick(func() {
					onNavigate(false)
					state.ScrollToEdgeAnimated(false, subtitleNavigationAnimation)
				})
				toolIcon(c, locales.ListBottom(), "arrow-down-to-line").Disabled(count == 0).OnClick(func() {
					onNavigate(true)
					// Include the bottom of an unusually tall last row in the landing.
					state.ScrollToEdgeAnimated(true, subtitleNavigationAnimation)
				})
			})
			if actions != nil {
				ui.Column(c).Width(em(c, buttonSize)).Children(func() { actions(c) })
			}
		})
	})
	return table
}

// Selected secondary cells inherit the table's white foreground.
func subtitleSecondary(c *ui.Context, text string, chosen bool) ui.Element {
	if chosen {
		return ui.Text(c, text)
	}
	return muted(c, text)
}

func subtitleMetadata(c *ui.Context, text string, chosen bool) ui.Element {
	if chosen {
		return ui.Text(c, text)
	}
	return rowFaint(c, text, false)
}

// scrollbarLane is the width a scroll container reserves for its bar: the
// bar's track and a gap, so the bar never lies over a row, a block or text.
func scrollbarLane(c *ui.Context) float32 {
	return c.Theme().ScrollbarStyle.Resolve(c.Theme()).TrackWidth + em(c, 2)
}
