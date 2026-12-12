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

// The navigation gutter belongs to the native table, so its header divider
// and selected-row background reach the pane edge. Fixed buttons occupy only
// that empty column and leave the native scrollbar accessible at the edge.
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
	look := studioColors(c)
	// Header alignment is independent of body cells; retain their existing
	// reading alignment and center only the list's non-subtitle headings.
	state.HeaderCell = func(header ui.Element, col int) {
		header.FontSize(em(c, captionSize)).FontWeight(600).TextColor(normal.TextMuted)
		if col < contentColumns && columns[col].Title != locales.ListColumnText() && columns[col].Title != locales.TabSource() && columns[col].Title != locales.TabTranslation() {
			header.Justify(ui.Center)
		}
	}
	railWidth := em(c, subtitleNavigationRailSize)
	columns = append(columns, ui.TableColumn{ID: "navigation-gutter", Width: railWidth, MinWidth: railWidth, Fixed: true})
	// Use GoCut's soft tinted active row surface with a 2 DIP left accent bar
	// instead of a blinding full-width solid selection fill.
	state.KeepAccent = true
	state.SelectionColor = look.rowSelected
	state.SelectionTextColor = normal.Text
	accentEdge := em(c, 2)
	accentColor := normal.Accent
	selectedRow := -1
	if state.Selected != nil {
		selectedRow = *state.Selected
	}
	state.CellElement = func(target ui.Element, row, col int) {
		if row == selectedRow && col == 0 {
			target.InsetShadow(accentEdge, 0, 0, 0, accentColor)
		}
		if len(cellMenu) > 0 {
			cellMenu[0](row, target)
		}
	}
	var table ui.Element
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		table = ui.Table(c, state, columns, count, func(row, col int) {
			if col < contentColumns {
				cell(row, col)
			}
		}).Grow(1).MinWidth(0)
		if guide != nil {
			guide.view(c, width)
		}
		const buttonSize, edgeGap, bottomInset = 32, 8, 8
		if count == 0 && emptyState != nil {
			ui.Column(c).Absolute().Top(em(c, 36)).Bottom(0).Left(0).Right(railWidth).
				Center().Gap(em(c, 12)).Padding(em(c, 16)).Children(func() { emptyState(c) })
		}
		actionsHeight := float32(0)
		if actions != nil {
			actionsHeight = 2 * buttonSize // The menu and one button-height of separation.
		}
		// Anchor each group to the same bottom edge. A short viewport clips
		// the upper controls instead of pushing the actions menu below the list.
		ui.Column(c).Absolute().Top(0).Bottom(0).Right(0).Width(railWidth).
			ClipY().KeepFocus().PassThrough().Children(func() {
			// One continuous backing matches the list at rest and separates all
			// rail actions from a selected row, including the gaps between them.
			if locate != nil || actions != nil {
				capsuleHeight := 2*buttonSize + edgeGap + actionsHeight
				if locate != nil {
					capsuleHeight += 2 * buttonSize
				}
				ui.Box(c).Absolute().Right(em(c, 4)).Bottom(em(c, bottomInset-4)).
					Width(em(c, buttonSize+8)).Height(em(c, capsuleHeight+8)).
					Radius(em(c, 8)).Background(look.panel).Border(1, look.hairline).IgnoreInput(true)
			}
			ui.Column(c).Absolute().Right(em(c, 8)).Bottom(em(c, bottomInset+actionsHeight)).
				Width(em(c, buttonSize)).Gap(em(c, edgeGap)).PassThrough().Children(func() {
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
				ui.Column(c).Absolute().Right(em(c, 8)).Bottom(em(c, bottomInset)).
					Width(em(c, buttonSize)).PassThrough().Children(func() { actions(c) })
			}
			if locate != nil {
				ui.Column(c).Absolute().Right(em(c, 8)).Bottom(em(c, bottomInset+edgeGap+3*buttonSize+actionsHeight)).
					Width(em(c, buttonSize)).PassThrough().Children(func() { locate(c) })
			}
		})
	})
	return table
}
