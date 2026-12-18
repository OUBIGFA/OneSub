package main

import (
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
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
func subtitleSelectionColumn(c *ui.Context) ui.TableColumn {
	width := em(c, subtitleNavigationRailSize)
	return ui.TableColumn{ID: "selection", Width: width, MinWidth: width, Fixed: true}
}

// The native table owns the row background underneath the navigation capsule.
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
	// Reserve text space inside the row, keeping the scrollbar outside it.
	rail := em(c, subtitleNavigationRailSize)
	gap := em(c, 4)
	columns = append(columns, ui.TableColumn{ID: "navigation-gutter", Width: rail + gap, Fixed: true})
	state.RoundRows = true
	state.RowGutter = scrollbarLane(c)
	state.RowPadY, state.RowGap = em(c, 4), em(c, 2)
	state.CellElement = func(target ui.Element, row, col int) {
		if col < contentColumns && len(cellMenu) > 0 {
			cellMenu[0](row, target)
		}
	}
	var table ui.Element
	ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).PaddingLeft(em(c, 8)).ClipY().Children(func() {
		table = ui.Table(c, state, columns, count, func(row, col int) {
			if col < contentColumns {
				cell(row, col)
			}
		}).Grow(1).MinWidth(0)
		if guide != nil {
			guide.view(c, width-state.RowGutter-gap)
		}
		if count == 0 && emptyState != nil {
			ui.Column(c).Absolute().Top(em(c, 36)).Bottom(0).Left(em(c, 8)).Right(state.RowGutter + rail + gap).
				Center().Gap(em(c, 12)).Padding(em(c, 16)).Children(func() { emptyState(c) })
		}
		ui.Column(c).Absolute().Bottom(em(c, 8)).Right(state.RowGutter+gap).Width(rail).
			Background(studioColors(c).panel).Border(1, normal.Border).Radius(rail / 2).
			Padding(gap).Gap(em(c, 8)).AlignItems(ui.Center).KeepFocus().Children(func() {
			if locate != nil {
				locate(c)
			}
			subtitleNavButton(c, toolIcon(c, locales.ListTop(), "arrow-up-to-line")).Disabled(count == 0).OnClick(func() {
				onNavigate(false)
				state.ScrollToEdgeAnimated(false, subtitleNavigationAnimation)
			})
			subtitleNavButton(c, toolIcon(c, locales.ListBottom(), "arrow-down-to-line")).Disabled(count == 0).OnClick(func() {
				onNavigate(true)
				// Include the bottom of an unusually tall last row in the landing.
				state.ScrollToEdgeAnimated(true, subtitleNavigationAnimation)
			})
			if actions != nil {
				actions(c)
			}
		})
	})
	return table
}

func subtitleNavButton(c *ui.Context, button ui.Element) ui.Element {
	size := em(c, subtitleNavigationRailSize-8)
	return button.Size(size, size).Radius(size / 2).Shrink(0)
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
