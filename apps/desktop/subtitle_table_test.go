package main

import (
	"fmt"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A selected row may cover the whole rail. One continuous neutral backing
// must cover the gaps as well as the icons, while the row still reaches the edge.
func TestSubtitleNavigationCapsuleSeparatesSelectedRow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := storeApp(t, navigationCues(1)...)
		a.selected = 0
		a.list.Selected = &a.selected
		var panel, rowSelected s.Color
		tt := settled(t, func() {
			look := applyStudioTheme()
			panel, rowSelected = look.panel, ui.Current().Theme().Accent
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(panel)).Children(func() {
				subtitleTableWithGuide(&a.list, []ui.TableColumn{{Title: "Subtitle"}}, 1, func(int, int) {
					ui.Text("Selected subtitle").Style(s.Height(800))
				}, func(bool) {}, func() {
					subtitleNavButton(toolIcon(locales.ListLocate(), "locate-fixed"))
				}, func() {
					subtitleNavButton(toolIcon(locales.SubtitleActionsMenu(), "ellipsis"))
				}, nil, 0)
			})
		}, 600, 500)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.SetDark(dark)
		tt.Frame()
		locate, _ := tt.Find(locales.ListLocate())
		top, _ := tt.Find(locales.ListTop())
		bottom, _ := tt.Find(locales.ListBottom())
		actions, _ := tt.Find(locales.SubtitleActionsMenu())
		for _, y := range []float32{(locate.Y + locate.H + top.Y) / 2, (top.Y + top.H + bottom.Y) / 2, (bottom.Y + bottom.H + actions.Y) / 2} {
			pixel := tt.Image().RGBAAt(int(top.X+top.W/2), int(y))
			if pixel != (color.RGBA{panel.R, panel.G, panel.B, 255}) {
				t.Fatal("navigation group has no continuous theme-colored capsule", dark, pixel, panel)
			}
			// Blue on both sides proves the capsule floats over the row.
			for _, x := range []int{int(top.X) - 8, int(top.X+top.W) + 6} {
				if edge := tt.Image().RGBAAt(x, int(y)); edge != (color.RGBA{rowSelected.R, rowSelected.G, rowSelected.B, 255}) {
					t.Fatal("selected row does not extend under the capsule", x, edge, rowSelected)
				}
			}
			if lane := tt.Image().RGBAAt(600-int(a.list.RowGutter)+1, int(y)); lane != (color.RGBA{panel.R, panel.G, panel.B, 255}) {
				t.Fatal("selected row reaches the scroll lane", lane, panel)
			}
		}
		captureRedesign(t, tt, fmt.Sprintf("subtitle-navigation-capsule-dark%t", dark))
	}
}

func TestSubtitleLocateAndActionsShareBottomNavigationRail(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := storeApp(t, navigationCues(80)...)
			a.query = "not in the subtitles"
			a.browseHeld = true
			tt := settled(t, a.subtitlesView, 550, 600)
			for _, scale := range []float32{1, 1.5, 2} {
				tt.Resize(float32(550*scale), float32(600*scale))
				tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
				tt.Frame()
				table, _ := tt.Find(locales.A11ySubtitleList())
				locate, found := tt.Find(locales.ListLocate())
				top, _ := tt.Find(locales.ListTop())
				bottom, _ := tt.Find(locales.ListBottom())
				actions, actionsFound := tt.Find(locales.SubtitleActionsMenu())
				gap := top.Y - (locate.Y + locate.H)
				// The group sits inside the list, just before its scrollbar.
				unit := top.W / 32
				groupGap := 8 * unit
				if !found || locate.X != top.X || locate.W != top.W || top.X != bottom.X || locate.Y < table.Y ||
					math.Abs(float64(table.X+table.W-a.list.RowGutter-top.X-top.W-8*unit)) > 1 ||
					math.Abs(float64(gap-groupGap)) > 1 || bottom.Y+bottom.H > table.Y+table.H+1 {
					t.Fatal("locate must sit one group gap above the return buttons", locate, top, bottom, table)
				}
				if !actionsFound || actions.X != bottom.X || actions.W != bottom.W ||
					math.Abs(float64(actions.Y-bottom.Y-bottom.H-groupGap)) > 1 ||
					math.Abs(float64(table.Y+table.H-actions.Y-actions.H-12*unit-1)) > 1 {
					t.Fatal("actions must sit at the rail bottom, one group gap below the return buttons", actions, bottom, table)
				}
			}
			// Return buttons have no search result, but Locate can still clear
			// the search and restore playback following.
			if err := tt.Click(locales.ListLocate()); err != nil || a.query != "" || a.browseHeld {
				t.Fatal("locate did not clear the search and restore following", err, a.query, a.browseHeld)
			}
		})
	}
}

// The right gutter is part of the native selected row, even though the edge
// navigation buttons stay fixed while rows scroll underneath that gutter.
func TestSubtitleSelectionReachesRightEdge(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 1.5, 2} {
			t.Run(fmt.Sprintf("dark%t/%g", dark, scale), func(t *testing.T) {
				nativeForTest(t)
				selected := 0
				state := rowNavigation{Selected: &selected}
				var accent s.Color
				tt := newViewTester(t, func() {
					c := ui.Current()
					applyStudioTheme()
					accent = c.Theme().Accent
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						subtitleTable(&state, []ui.TableColumn{{Title: "Subtitle"}}, 3, func(row, col int) {
							ui.Textf("Row %d", row)
						}, func(bool) {}).Label("Selection table")
					})
				}, float32(600*scale), float32(400*scale))
				tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
				tt.SetDark(dark)
				for _, index := range []int{0, 1} {
					selected = index
					publishTestEdit(tt)
					tt.Frame()
					row, found := tt.Find(fmt.Sprintf("Row %d", index))
					if !found {
						t.Fatal("selected row is missing")
					}
					y := int(row.Y + row.H/2)
					pixels := tt.Image()
					edge := pixels.RGBAAt(1, y)
					if edge.R == accent.R && edge.G == accent.G && edge.B == accent.B {
						t.Fatal("selected row must not draw a left accent bar", edge, accent)
					}
					// The chosen row is an inset block: tinted from the list's
					// left inset to its scroll lane, the background beyond.
					inset := int(8 * scale)
					laneStart := int(600*scale - state.RowGutter)
					left, right := pixels.RGBAAt(inset+int(3*scale), y), pixels.RGBAAt(laneStart-int(4*scale), y)
					if left != right {
						t.Fatal("selected background stops before the scroll lane", left, right)
					}
					if lane := pixels.RGBAAt(laneStart+2, y); lane == left {
						t.Fatal("selected background runs under the scroll bar", lane)
					}
					if left.R != accent.R || left.G != accent.G || left.B != accent.B {
						t.Fatal("unfocused subtitle selection lost its blue background", left, accent)
					}
					assertSelectedText(t, tt, dark, fmt.Sprintf("Row %d", index))
				}
				captureRedesign(t, tt, fmt.Sprintf("selection-edge-dark%t-%g", dark, scale))
			})
		}
	}
}

// Exercise the actual navigation rail and virtual table. A distant jump must
// still have a visible landing, including the bottom of an oversized last row.
func TestSubtitleNavigationEasesToRest(t *testing.T) {
	duration := subtitleNavigationAnimation.Duration
	for _, toEnd := range []bool{false, true} {
		for _, tallLast := range []bool{false, true} {
			t.Run(fmt.Sprintf("end=%t/tall=%t", toEnd, tallLast), func(t *testing.T) {
				nativeForTest(t) // Load the same licensed icons as the workbench.
				var state rowNavigation
				const count = 20000
				jump := count / 2
				tt := settled(t, func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						subtitleTable(&state, []ui.TableColumn{{Title: "Subtitle"}}, count, func(row, col int) {
							height := float32(32 + row%3*12)
							if tallLast && row == count-1 {
								height = 720
							}
							// A small label at the cell's bottom stays measurable even
							// when the tall cell itself covers the whole viewport.
							ui.Column().Style(s.Height(height), s.Justify(s.End)).Children(func() {
								ui.Text(fmt.Sprint("Row ", row))
							})
						}, func(bool) {}).Label("Navigation table")
						if jump >= 0 {
							state.ScrollTo(jump, s.Center)
							jump = -1
						}
					})
				}, 600, 400)
				label, target, sign := locales.ListTop(), "Row 1", float32(1)
				if toEnd {
					label, target, sign = locales.ListBottom(), fmt.Sprint("Row ", count-1), -1
				}
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				first, _ := state.Visible()
				if !state.Scrolling() || toEnd && state.AtEnd() || !toEnd && first == 0 {
					t.Fatal("navigation snapped to its destination without feedback", first, state.AtEnd())
				}
				tt.Advance(duration / 2)
				early, ok := tt.Find(target)
				if !ok || !state.Scrolling() {
					t.Fatal("landing ended before its slow tail", target)
				}
				tt.Advance(duration / 4)
				middle, ok := tt.Find(target)
				if !ok || !state.Scrolling() {
					t.Fatal("landing lost its destination", target)
				}
				tt.Advance(duration/4 + 20*time.Millisecond)
				after, ok := tt.Find(target)
				first, last := state.Visible()
				if !ok || state.Scrolling() || toEnd && (!state.AtEnd() || last != count-1) || !toEnd && first != 0 {
					t.Fatal("navigation did not settle at the exact edge", first, last)
				}
				fast, slow := sign*(middle.Y-early.Y), sign*(after.Y-middle.Y)
				if !(fast > slow && slow > 0) {
					t.Fatal("landing did not decelerate toward rest", fast, slow)
				}
			})
		}
	}
}
