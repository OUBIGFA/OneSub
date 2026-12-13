package main

import (
	"github.com/egoist/mygo/ui"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

// OneSub Studio palette: pure neutral obsidian-slate dark surfaces and crisp
// daylight light surfaces paired with OneSub's signature blue accent. Every
// text/surface pair is calibrated for >= 4.5:1 WCAG AA contrast across light,
// dark and high-contrast modes.
func studioTheme(base *ui.Theme, highContrast bool) (ui.Theme, studio) {
	tokens := lobeTheme.Light()
	if base.Dark {
		tokens = lobeTheme.Dark()
	}
	t := *tokens.Theme()
	t.Font, t.FontSize = base.Font, bodySize*base.FontSize/14
	t.Radius = 8
	blue := ui.LightTheme()
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = blue.Accent, blue.AccentHover, blue.AccentPressed, blue.AccentText
	t.Selection, t.Focus = blue.Selection, blue.Focus
	if base.Dark {
		t.Background = ui.Hex("#0B0B0C")
		t.Text, t.TextMuted = ui.Hex("#F2F2F3"), ui.Hex("#8E8E96")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#232326"), ui.Hex("#2D2D31"), ui.Hex("#38383D")
		t.Border = ui.Hex("#2E2E33")
		t.Danger = ui.Hex("#FF6B6B")
		t.Warning = ui.Hex("#FFB84D")
		t.Success = ui.Hex("#2FD1B0")
		t.Inverse, t.InverseText = ui.Hex("#232329"), ui.Hex("#F4F4F6")
		t.Scrollbar = ui.Hex("#3A3A44")
		t.ScrollbarWidth = 6
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 12,
			ThumbWidth: 6,
			Radius:     3,
			MinLength:  28,
			Thumb:      ui.Hex("#3A3A44"),
			Hover:      ui.Hex("#52525E"),
			Active:     ui.Hex("#6C6C7A"),
		}
	} else {
		t.Background = ui.Hex("#F2F2F5")
		t.Text, t.TextMuted = ui.Hex("#141418"), ui.Hex("#666671")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#F0F0F3"), ui.Hex("#E7E7EC"), ui.Hex("#DBDBE2")
		t.Border = ui.Hex("#D6D6DD")
		t.Danger = ui.Hex("#C62828")
		t.Warning = ui.Hex("#9A5800")
		t.Success = ui.Hex("#0F766E")
		// Native tooltip and toast surfaces use the inverse theme role. Keep
		// their contrast independent from the light controls underneath.
		t.Inverse, t.InverseText = ui.Hex("#18181B"), ui.Hex("#FFFFFF")
		t.Scrollbar = ui.Hex("#C2C2CC")
		t.ScrollbarWidth = 6
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 12,
			ThumbWidth: 6,
			Radius:     3,
			MinLength:  28,
			Thumb:      ui.Hex("#C2C2CC"),
			Hover:      ui.Hex("#9E9EAA"),
			Active:     ui.Hex("#7C7C88"),
		}
	}
	t.InactiveAccent = t.Accent
	if highContrast {
		t.Border, t.TextMuted, t.Focus = t.Text, t.Text, t.Accent
	}
	return t, surfaceColors(&t, highContrast)
}

func navigationInk(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Accent.Mix(t.Text, 0.45)
	}
	return t.Accent
}

func downloadedInk(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Accent.Mix(t.Text, 0.48)
	}
	return t.Accent.Mix(t.Text, 0.16)
}

func studioColors(c *ui.Context) studio {
	return surfaceColors(c.Theme(), c.Preferences().HighContrast)
}

func surfaceColors(t *ui.Theme, highContrast bool) studio {
	look := studio{
		chrome: ui.Hex("#E8E8EC"), panel: ui.Hex("#FFFFFF"),
		stage:       ui.Hex("#F2F2F5"),
		lane:        ui.Hex("#F7F7F9"),
		well:        ui.Hex("#F4F4F6"),
		hairline:    ui.Hex("#E6E6EB"),
		successSoft: t.Success.Alpha(0.12),
		violet:      ui.Hex("#6D4FD8"),
		selected:    t.Accent.Alpha(0.10),
		rowSelected: ui.Hex("#EAF2FF"),
		warningSoft: t.Warning.Alpha(0.12),
		dangerSoft:  t.Danger.Alpha(0.10),
		trackViolet: ui.Hex("#6B54C9"),
		trackSteel:  ui.Hex("#2B66CC"),
		trackTeal:   ui.Hex("#128071"),
		trackAmber:  ui.Hex("#B8701A"),
		trackRose:   ui.Hex("#B4456D"),
		trackSlate:  ui.Hex("#5A6476"),
	}
	if t.Dark {
		look.chrome, look.panel = ui.Hex("#060607"), ui.Hex("#161618")
		look.stage, look.lane = ui.Hex("#0B0B0C"), ui.Hex("#0F0F11")
		look.well = ui.Hex("#1C1C1F")
		look.hairline = ui.Hex("#242427")
		look.selected = t.Accent.Alpha(0.18)
		look.rowSelected = ui.Hex("#1A2538")
		look.successSoft = t.Success.Alpha(0.16)
		look.violet = ui.Hex("#A48BFF")
		look.warningSoft = t.Warning.Alpha(0.16)
		look.dangerSoft = t.Danger.Alpha(0.16)
		look.trackViolet = ui.Hex("#5B4BB7")
		look.trackSteel = ui.Hex("#285EC4")
		look.trackTeal = ui.Hex("#127B6E")
		look.trackAmber = ui.Hex("#A66521")
		look.trackRose = ui.Hex("#9E3D61")
		look.trackSlate = ui.Hex("#495265")
	}
	if highContrast {
		look.chrome, look.panel, look.well, look.hairline = t.Background, t.Background, t.Background, t.Border
		look.stage, look.lane, look.successSoft, look.violet = t.Background, t.Background, t.Background, t.Text
		look.rowSelected = t.SurfaceHover
		look.warningSoft, look.dangerSoft = t.Background, t.Background
	}
	return look
}
