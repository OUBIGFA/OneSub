package main

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func firstInkOffsetX(img *image.RGBA, r ui.Rect) (float32, bool) {
	b := img.Bounds()
	x0 := max(b.Min.X, int(math.Floor(float64(r.X)))+2)
	x1 := min(b.Max.X, int(math.Ceil(float64(r.X+r.W)))-2)
	y0 := max(b.Min.Y, int(math.Floor(float64(r.Y)))+3)
	y1 := min(b.Max.Y, int(math.Ceil(float64(r.Y+r.H)))-3)
	if x0 >= x1 || y0 >= y1 {
		return 0, false
	}
	bg := img.RGBAAt(x0, y0)
	diff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	for x := x0; x < x1; x++ {
		for y := y0; y < y1; y++ {
			px := img.RGBAAt(x, y)
			if diff(px.R, bg.R)+diff(px.G, bg.G)+diff(px.B, bg.B) >= 24 {
				return float32(x) - r.X, true
			}
		}
	}
	return 0, false
}

// TestNodeCanvasMenusLeftAlignedAndDismissOutside verifies that:
//  1. Canvas context menus (pane/node/link) and quick-connect menus align every
//     menu item's leading ink to a shared reading-start edge (left-aligned)
//     regardless of label length, instead of inheriting ButtonBase centering.
//  2. Clicking blank canvas or other outside regions dismisses both overlays,
//     clicking inside the menu chrome keeps it open, and right-clicking another
//     canvas spot repositions the menu without immediately closing it.
func TestNodeCanvasMenusLeftAlignedAndDismissOutside(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			a := withStyleCatalog(t)
			morningWalk(a)
			a.studioPage = 3
			a.initProduction()

			tt := newViewTester(t, a.view, 1440, 920)
			tt.SetDark(true)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			for range 3 {
				tt.Frame()
			}

			assertMenuLeftAligned := func(menuName string) ui.Rect {
				t.Helper()
				menu, ok := tt.AccessByRole(ui.RoleMenu, menuName)
				if !ok {
					t.Fatalf("lang=%s: menu %q is not visible", lang, menuName)
				}
				img := tt.Image()
				var itemCount int
				var baseInkX float32 = -1
				for _, node := range tt.AccessAll() {
					if node.Role != ui.RoleMenuItem {
						continue
					}
					r := node.Bounds
					if r.W <= 0 || r.H <= 0 {
						continue
					}
					if r.X < menu.Bounds.X-1 || r.X+r.W > menu.Bounds.X+menu.Bounds.W+1 ||
						r.Y < menu.Bounds.Y-1 || r.Y+r.H > menu.Bounds.Y+menu.Bounds.H+1 {
						continue
					}
					itemCount++
					offset, found := firstInkOffsetX(img, r)
					if !found {
						t.Fatalf("lang=%s menu=%q item=%q: no rendered ink inside item rect %v", lang, menuName, node.Name, r)
					}
					if offset < 6 || offset > 18 {
						t.Fatalf("lang=%s menu=%q item=%q: item content is not left-aligned (ink offset=%.1f, rect=%v)", lang, menuName, node.Name, offset, r)
					}
					inkX := r.X + offset
					if baseInkX < 0 {
						baseInkX = inkX
					} else if math.Abs(float64(inkX-baseInkX)) > 3.5 {
						t.Fatalf("lang=%s menu=%q item=%q: inconsistent left scan line (inkX=%.1f vs base=%.1f)", lang, menuName, node.Name, inkX, baseInkX)
					}
				}
				if itemCount < 2 {
					t.Fatalf("lang=%s menu=%q: expected at least 2 menu items, got %d", lang, menuName, itemCount)
				}
				return menu.Bounds
			}

			// 1. Right-click empty canvas area to open the pane context menu.
			openX, openY := float32(340), float32(160)
			tt.RightClickAt(ui.Point{X: openX, Y: openY})
			tt.Frame()
			if !a.production.canvasCtx.open || a.production.canvasCtx.kind != "pane" {
				t.Fatalf("lang=%s: right-click on blank canvas did not open pane context menu: %+v", lang, a.production.canvasCtx)
			}
			menuRect := assertMenuLeftAligned(locales.NodeContextMenu())
			captureRedesign(t, tt, "node-canvas-pane-menu-"+lang)

			// 2. Clicking the menu header chrome keeps the menu open.
			tt.ClickAt(ui.Point{X: menuRect.X + 24, Y: menuRect.Y + 14})
			tt.Frame()
			if !a.production.canvasCtx.open {
				t.Fatalf("lang=%s: clicking menu header unexpectedly closed canvas context menu", lang)
			}

			// 3. Right-clicking another blank canvas location repositions the menu and keeps it open.
			reopenX, reopenY := float32(620), float32(160)
			tt.RightClickAt(ui.Point{X: reopenX, Y: reopenY})
			tt.Frame()
			if !a.production.canvasCtx.open {
				t.Fatalf("lang=%s: right-clicking another canvas point closed menu instead of repositioning it", lang)
			}
			movedRect := assertMenuLeftAligned(locales.NodeContextMenu())
			if math.Abs(float64(movedRect.X-menuRect.X)) < 40 {
				t.Fatalf("lang=%s: context menu did not move to new right-click point: old=%v new=%v", lang, menuRect, movedRect)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.production.canvasCtx.open {
				t.Fatal("Escape did not dismiss the canvas menu")
			}
			tt.RightClickAt(ui.Point{X: reopenX, Y: reopenY})
			tt.Frame()
			assertMenuLeftAligned(locales.NodeContextMenu())

			// 4. Left-clicking blank canvas outside the menu dismisses it immediately.
			blankX, blankY := float32(360), float32(720)
			tt.ClickAt(ui.Point{X: blankX, Y: blankY})
			tt.Frame()
			if a.production.canvasCtx.open {
				t.Fatalf("lang=%s: clicking blank canvas did not close canvas context menu", lang)
			}
			if _, ok := tt.AccessByRole(ui.RoleMenu, locales.NodeContextMenu()); ok {
				t.Fatalf("lang=%s: canvas context menu remained in UI tree after blank click", lang)
			}

			// 5. Re-open and verify clicking an unrelated panel (left rail) also dismisses it.
			tt.RightClickAt(ui.Point{X: openX, Y: openY})
			tt.Frame()
			if !a.production.canvasCtx.open {
				t.Fatalf("lang=%s: failed to reopen canvas context menu", lang)
			}
			tt.ClickAt(ui.Point{X: 120, Y: 420})
			tt.Frame()
			if a.production.canvasCtx.open {
				t.Fatalf("lang=%s: clicking outside panel did not close canvas context menu", lang)
			}

			// 6. Node context menu: verify left alignment and dismissal on blank click.
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			if len(a.production.graph.Nodes) == 0 {
				a.addStudioNode("text")
			}
			a.production.canvasCtx = canvasContextPopup{
				open:    true,
				seq:     a.production.canvasCtx.seq + 1,
				kind:    "node",
				nodeID:  a.production.graph.Nodes[0].ID,
				screenX: 460,
				screenY: 220,
			}
			publishTestEdit(tt)
			tt.Frame()
			assertMenuLeftAligned(locales.NodeContextMenu())
			captureRedesign(t, tt, "node-canvas-node-menu-"+lang)
			tt.ClickAt(ui.Point{X: blankX, Y: blankY})
			tt.Frame()
			if a.production.canvasCtx.open {
				t.Fatalf("lang=%s: clicking blank canvas did not close node context menu", lang)
			}

			// 7. Quick-connect overlay: verify left alignment and click-outside dismissal.
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			a.production.quickConnect = quickConnectPopup{
				open:    true,
				seq:     a.production.quickConnect.seq + 1,
				nodeID:  a.production.graph.Nodes[0].ID,
				output:  true,
				screenX: 600,
				screenY: 320,
			}
			publishTestEdit(tt)
			tt.Frame()
			assertMenuLeftAligned(locales.NodeQuickConnectTitle())
			captureRedesign(t, tt, "node-canvas-quick-connect-"+lang)
			tt.ClickAt(ui.Point{X: blankX, Y: blankY})
			tt.Frame()
			if a.production.quickConnect.open {
				t.Fatalf("lang=%s: clicking blank canvas did not close quick-connect menu", lang)
			}

			// 8. Double-click blank canvas opens pane menu, and clicking another blank spot closes it.
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			tt.ClickAt(ui.Point{X: openX, Y: openY})
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			tt.ClickAt(ui.Point{X: openX, Y: openY})
			tt.Frame()
			if !a.production.canvasCtx.open || a.production.canvasCtx.kind != "pane" {
				t.Fatalf("lang=%s: double-click blank canvas did not open pane menu", lang)
			}
			assertMenuLeftAligned(locales.NodeContextMenu())
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			tt.ClickAt(ui.Point{X: blankX, Y: blankY})
			tt.Frame()
			if a.production.canvasCtx.open {
				t.Fatalf("lang=%s: clicking blank canvas did not close double-clicked pane menu", lang)
			}
		})
	}
}
