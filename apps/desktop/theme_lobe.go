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
		t.Background = ui.Hex("#0D0D0F")
		t.Text, t.TextMuted = ui.Hex("#F4F4F6"), ui.Hex("#8C8C96")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#1E1E24"), ui.Hex("#282830"), ui.Hex("#33333D")
		t.Border = ui.Hex("#2A2A32")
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
		t.Background = ui.Hex("#F4F4F6")
		t.Text, t.TextMuted = ui.Hex("#141418"), ui.Hex("#686873")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#F2F2F5"), ui.Hex("#E8E8EE"), ui.Hex("#DCDCE4")
		t.Border = ui.Hex("#D4D4DC")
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
		chrome: ui.Hex("#F4F4F6"), panel: ui.Hex("#FFFFFF"),
		well:        ui.Hex("#F5F5F7"),
		hairline:    ui.Hex("#E5E5EA"),
		selected:    t.Accent.Alpha(0.10),
		rowSelected: ui.Hex("#EAF2FF"),
		warningSoft: t.Warning.Alpha(0.12),
		dangerSoft:  t.Danger.Alpha(0.10),
		trackViolet: ui.Hex("#6B54C9"),
		trackSteel:  ui.Hex("#2B66CC"),
		trackTeal:   ui.Hex("#128071"),
		trackAmber:  ui.Hex("#B8701A"),
	}
	if t.Dark {
		look.chrome, look.panel = ui.Hex("#0D0D0F"), ui.Hex("#121215")
		look.well = ui.Hex("#17171B")
		look.hairline = ui.Hex("#232329")
		look.selected = t.Accent.Alpha(0.16)
		look.rowSelected = ui.Hex("#1A2538")
		look.warningSoft = t.Warning.Alpha(0.16)
		look.dangerSoft = t.Danger.Alpha(0.16)
		look.trackViolet = ui.Hex("#5B4BB7")
		look.trackSteel = ui.Hex("#285EC4")
		look.trackTeal = ui.Hex("#127B6E")
		look.trackAmber = ui.Hex("#A66521")
	}
	if highContrast {
		look.chrome, look.panel, look.well, look.hairline = t.Background, t.Background, t.Background, t.Border
		look.rowSelected = t.SurfaceHover
		look.warningSoft, look.dangerSoft = t.Background, t.Background
	}
	return look
}
