package main

import (
	"image"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

func TestWorkbenchHidesOnlyDividersBetweenPanels(t *testing.T) {
	a := nativeForTest(t)
	tt := settled(t, a.view, 1440, 1000)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		player, _ := tt.Find(locales.A11yPlayer())
		editor, _ := tt.Find(locales.A11yEditorPanel())
		style, _ := tt.Find(locales.A11yStylePanel())
		workflow, _ := tt.Find(locales.A11yWorkflowColumn())
		controls, _ := tt.Find(locales.A11yPlayerControls())
		// The window's chrome shows in the gutters between the panels.
		canvas, panel, ruleColor := s.Hex("#E8E8EC"), s.Hex("#FFFFFF"), s.Hex("#E8E8EC")
		if dark {
			canvas, panel, ruleColor = s.Hex("#060607"), s.Hex("#161618"), s.Hex("#060607")
		}
		pixel := func(x, y float32, want s.Color) {
			t.Helper()
			got := tt.Image().RGBAAt(int(x), int(y))
			if got.R != want.R || got.G != want.G || got.B != want.B || got.A != 255 {
				t.Fatalf("dark=%t at (%.1f, %.1f): got %v; want %v", dark, x, y, got, want)
			}
		}
		pixel(player.X+18, player.Y+18, s.Hex("#000000"))
		for _, r := range []ui.Rect{style, editor, workflow, controls} {
			pixel(r.X+16, r.Y+2, panel)
		}
		pixel(editor.X+16, player.Y+2, panel)
		// In contrast, the editor's title rule remains painted inside its
		// own panel. A fractional divider may cover either neighboring pixel.
		pixels := tt.Image()
		xRule, yRule := int(editor.X+18), int(editor.Y+headerSize)
		rule, next := pixels.RGBAAt(xRule, yRule), pixels.RGBAAt(xRule, yRule+1)
		if rule == next && rule.R == panel.R && rule.G == panel.G && rule.B == panel.B {
			t.Fatal("the internal editor divider disappeared", dark, rule)
		}
		// At rest, all four boundaries between the five main panels are the
		// same dark gutter. Hovering a boundary shows the resize cursor only:
		// no grip icon is drawn over the groove.
		_ = canvas
		paneCenterY := (player.Y + style.Y + style.H) / 2
		gaps := []struct {
			name             string
			vertical         bool
			hoverX, hoverY   float32
			centerX, centerY float32
			offCenterX, offY float32
		}{
			{"player-middle", false, player.X + player.W + workbenchInset + panelGap/2, player.Y + player.H/2, player.X + player.W + workbenchInset + panelGap/2, paneCenterY, player.X + player.W + workbenchInset + panelGap/2, player.Y + 24},
			{"player-style", true, player.X + 24, style.Y - workbenchInset - panelGap/2, player.X + player.W/2, style.Y - workbenchInset - panelGap/2, player.X + 24, style.Y - workbenchInset - panelGap/2},
			{"middle-workflow", false, workflow.X - workbenchInset - panelGap/2, workflow.Y + 24, workflow.X - workbenchInset - panelGap/2, paneCenterY, workflow.X - workbenchInset - panelGap/2, workflow.Y + 24},
			{"subtitles-editor", true, editor.X + 24, editor.Y - workbenchInset - panelGap/2, editor.X + editor.W/2, editor.Y - workbenchInset - panelGap/2, editor.X + 24, editor.Y - workbenchInset - panelGap/2},
		}
		hasGrip := func(cx, cy float32, vertical bool) bool {
			img := tt.Image()
			rx, ry := 3, 7
			if vertical {
				rx, ry = 7, 3
			}
			for py := int(cy) - ry; py <= int(cy)+ry; py++ {
				for px := int(cx) - rx; px <= int(cx)+rx; px++ {
					got := img.RGBAAt(px, py)
					samePanel := got.R == panel.R && got.G == panel.G && got.B == panel.B
					sameRule := got.R == ruleColor.R && got.G == ruleColor.G && got.B == ruleColor.B
					sameBlack := got.R == 0 && got.G == 0 && got.B == 0
					if !samePanel && !sameRule && !sameBlack {
						return true
					}
				}
			}
			return false
		}
		tt.MoveTo(ui.Point{X: player.X + 18, Y: player.Y + 18})
		tt.Frame()
		for _, g := range gaps {
			pixel(g.centerX, g.centerY, ruleColor)
			pixel(g.offCenterX, g.offY, ruleColor)
		}
		for i, g := range gaps {
			tt.MoveTo(ui.Point{X: g.hoverX, Y: g.hoverY})
			tt.Frame()
			// The splitter may show a uniform hover line along the groove;
			// a grip icon would make its centre differ from the rest of it.
			img := tt.Image()
			for _, other := range gaps {
				if img.RGBAAt(int(other.centerX), int(other.centerY)) != img.RGBAAt(int(other.offCenterX), int(other.offY)) {
					t.Fatalf("dark=%t hovering %s drew a grip icon on %s", dark, g.name, other.name)
				}
			}
			_, _ = i, hasGrip
		}
		tt.MoveTo(ui.Point{X: player.X + 18, Y: player.Y + 18})
		tt.Frame()
		for _, g := range gaps {
			pixel(g.centerX, g.centerY, ruleColor)
		}
	}
}

// Exercise the shared native tooltip, including its rendered edge. Changing a
// toolbar wrapper alone would leave input and settings hints with the old look.
func TestLightTooltipsUseDarkFillWhiteTextWithoutShadow(t *testing.T) {
	nativeForTest(t)
	for _, variant := range []string{"native", "lobe"} {
		t.Run(variant, func(t *testing.T) {
			tt := settled(t, func() {
				applyStudioTheme()
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Padding(90, 100)).Children(func() {
					if variant == "native" {
						toolIcon("悬停提示 Tooltip", "file-warning")
					} else {
						lobeMenuButton("悬停提示 Tooltip", "file-warning", true, func() []menuCommand { return nil })
					}
				})
			}, 420, 250)
			tt.SetDark(false)
			tt.Frame()
			before := tt.Image()
			button, _ := tt.Find("悬停提示 Tooltip")
			tt.MoveTo(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
			tt.Advance(2 * time.Second)
			var tip ui.Rect
			for _, node := range tt.AccessAll() {
				if node.Role == ui.RoleTooltip {
					tip = node.Bounds
				}
			}
			if tip.W == 0 {
				t.Fatal("native hover tooltip did not appear")
			}
			after := tt.Image()
			bounds := image.Rect(int(tip.X), int(tip.Y), int(tip.X+tip.W), int(tip.Y+tip.H))
			dark, white := 0, 0
			for y := bounds.Min.Y + 4; y < bounds.Max.Y-4; y++ {
				for x := bounds.Min.X + 4; x < bounds.Max.X-4; x++ {
					p := after.RGBAAt(x, y)
					if p.R <= 60 && p.G <= 60 && p.B <= 60 {
						dark++
					}
					if p.R >= 245 && p.G >= 245 && p.B >= 245 {
						white++
					}
				}
			}
			if dark < (bounds.Dx()-8)*(bounds.Dy()-8)/2 || white < 10 {
				t.Errorf("tooltip is not dark with white text: dark=%d white=%d bounds=%v", dark, white, bounds)
			}
			// The top edge is away from the button's hover feedback and rounded corners.
			for y := bounds.Min.Y - 8; y < bounds.Min.Y-1; y++ {
				for x := bounds.Min.X + 8; x < bounds.Max.X-8; x++ {
					if after.RGBAAt(x, y) != before.RGBAAt(x, y) {
						t.Fatal("tooltip still casts a shadow outside its bounds", x, y)
					}
				}
			}
			captureRedesign(t, tt, "light-tooltip-"+variant)
		})
	}
}

func TestLobePaletteKeepsBlueAndTextScaling(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 1.5, 2} {
			base := *ui.LightTheme()
			if dark {
				base = *ui.DarkTheme()
			}
			base.Font, base.FontSize = "system-test-font", 14*scale
			got, _ := studioTheme(&base, false)
			bg, ink, secondary := s.Hex("#F2F2F5"), s.Hex("#141418"), s.Hex("#666671")
			surface, border := s.Hex("#F0F0F3"), s.Hex("#DCDCE3")
			blue := ui.LightTheme()
			accent, hover, pressed, accentText := blue.Accent, blue.AccentHover, blue.AccentPressed, blue.AccentText
			if dark {
				bg, ink, secondary = s.Hex("#0B0B0C"), s.Hex("#F2F2F3"), s.Hex("#8E8E96")
				surface, border = s.Hex("#232326"), s.Hex("#29292F")
			}
			if got.Background != bg || got.Surface != surface || got.Border != border || got.Radius != 6 || got.Text != ink || got.TextMuted != secondary {
				t.Fatalf("not the studio palette: dark=%v %+v", dark, got)
			}
			if got.Accent != accent || got.AccentHover != hover || got.AccentPressed != pressed || got.AccentText != accentText {
				t.Fatalf("studio accent was lost: dark=%v got=%+v", dark, got)
			}
			if got.Font != uiFont || got.FontSize != bodySize*scale || got.Dark != dark {
				t.Fatal("theme lost native font/scale/appearance", got)
			}
			high, _ := studioTheme(&base, true)
			if high.Border != high.Text || high.TextMuted != high.Text || high.Focus != high.Accent {
				t.Fatal("high contrast adaptation was lost")
			}
		}
	}
}

func TestLobeSurfaceRoles(t *testing.T) {
	var look studio
	tt := settled(t, func() {
		applyStudioTheme()
		look = studioColors()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(look.panel))
	}, 300, 200)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		blue := ui.LightTheme().Accent
		frame, panel, well, hairline, selected, rowSelected := s.Hex("#E8E8EC"), s.Hex("#FFFFFF"), s.Hex("#F4F4F6"), s.Hex("#EAEAEF"), blue.Alpha(0.10), s.Hex("#EAF2FF")
		if dark {
			frame, panel, well, hairline, selected, rowSelected = s.Hex("#060607"), s.Hex("#161618"), s.Hex("#1C1C1F"), s.Hex("#202024"), blue.Alpha(0.18), s.Hex("#1A2538")
		}
		if look.chrome != frame || look.panel != panel || look.well != well || look.hairline != hairline || look.selected != selected || look.rowSelected != rowSelected {
			t.Fatal("the neutral canvas, shared panel surface or selection changed", look)
		}
		tokens := lobeTheme.Light()
		if dark {
			tokens = lobeTheme.Dark()
		}
		if look.hairline == tokens.BgElevated || look.hairline == tokens.BgContainer {
			t.Fatal("separator disappears on dialog or content surface")
		}
	}
}
