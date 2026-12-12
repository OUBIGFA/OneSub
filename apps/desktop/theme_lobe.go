package main

import (
	"github.com/egoist/mygo/ui"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

// OneSub Studio Precision palette: obsidian-olive dark studio surfaces paired
// with electric studio lime (#D4FF3F), and a mineral-stone Studio Daylight
// light theme paired with deep moss-lime (#2D5E0F). Every text/surface pair
// is calibrated for >= 4.5:1 WCAG AA contrast across light, dark and HC modes.
func studioTheme(base *ui.Theme, highContrast bool) (ui.Theme, studio) {
	tokens := lobeTheme.Light()
	if base.Dark {
		tokens = lobeTheme.Dark()
	}
	t := *tokens.Theme()
	t.Font, t.FontSize = base.Font, bodySize*base.FontSize/14
	t.Radius = 6
	if base.Dark {
		t.Background = ui.Hex("#0F110F")
		t.Text, t.TextMuted = ui.Hex("#ECEFE6"), ui.Hex("#939A8D")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#22261F"), ui.Hex("#2B3027"), ui.Hex("#343A2F")
		t.Border = ui.Hex("#2D332A")
		t.Accent = ui.Hex("#D4FF3F")
		t.AccentHover = ui.Hex("#DEFF6B")
		t.AccentPressed = ui.Hex("#BFE832")
		t.AccentText = ui.Hex("#131A00")
		t.Selection = t.Accent.Alpha(0.28)
		t.Focus = t.Accent
		t.Danger = ui.Hex("#FF6B6B")
		t.Warning = ui.Hex("#FFB84D")
		t.Success = ui.Hex("#2FD1B0")
		t.Inverse, t.InverseText = ui.Hex("#22261F"), ui.Hex("#ECEFE6")
		t.Scrollbar = ui.Hex("#394035")
		t.ScrollbarWidth = 6
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 12,
			ThumbWidth: 6,
			Radius:     3,
			MinLength:  28,
			Thumb:      ui.Hex("#394035"),
			Hover:      ui.Hex("#4D5647"),
			Active:     ui.Hex("#64705C"),
		}
	} else {
		t.Background = ui.Hex("#EFF1EC")
		t.Text, t.TextMuted = ui.Hex("#141713"), ui.Hex("#535B4E")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#E9ECE4"), ui.Hex("#DFE3D9"), ui.Hex("#D4D9CC")
		t.Border = ui.Hex("#C4C9BC")
		t.Accent = ui.Hex("#2D5E0F")
		t.AccentHover = ui.Hex("#254F0C")
		t.AccentPressed = ui.Hex("#1D4009")
		t.AccentText = ui.Hex("#FFFFFF")
		t.Selection = t.Accent.Alpha(0.20)
		t.Focus = t.Accent
		t.Danger = ui.Hex("#C62828")
		t.Warning = ui.Hex("#9A5800")
		t.Success = ui.Hex("#0F766E")
		// Native tooltip and toast surfaces use the inverse theme role. Keep
		// their contrast independent from the light controls underneath.
		t.Inverse, t.InverseText = ui.Hex("#171917"), ui.Hex("#FFFFFF")
		t.Scrollbar = ui.Hex("#B9C0B1")
		t.ScrollbarWidth = 6
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 12,
			ThumbWidth: 6,
			Radius:     3,
			MinLength:  28,
			Thumb:      ui.Hex("#B9C0B1"),
			Hover:      ui.Hex("#99A38F"),
			Active:     ui.Hex("#798470"),
		}
	}
	t.InactiveAccent = t.Accent
	if highContrast {
		t.Border, t.TextMuted, t.Focus = t.Text, t.Text, t.Accent
	}
	return t, surfaceColors(&t, highContrast)
}

func navigationInk(t *ui.Theme) ui.Color {
	return t.Accent
}

func downloadedInk(t *ui.Theme) ui.Color {
	return t.Accent
}

func studioColors(c *ui.Context) studio {
	return surfaceColors(c.Theme(), c.Preferences().HighContrast)
}

func surfaceColors(t *ui.Theme, highContrast bool) studio {
	look := studio{
		chrome: ui.Hex("#EFF1EC"), panel: ui.Hex("#FAFBFA"),
		well:        ui.Hex("#FFFFFF"),
		hairline:    ui.Hex("#DDE1D7"),
		selected:    t.Accent.Alpha(0.10),
		rowSelected: ui.Hex("#E6EEE0"),
		warningSoft: t.Warning.Alpha(0.12),
		dangerSoft:  t.Danger.Alpha(0.10),
		trackViolet: ui.Hex("#7C5CE0"),
		trackSteel:  ui.Hex("#2F6FD6"),
		trackTeal:   ui.Hex("#0F8A72"),
		trackAmber:  ui.Hex("#C47A14"),
	}
	if t.Dark {
		look.chrome, look.panel = ui.Hex("#0F110F"), ui.Hex("#171917")
		look.well = ui.Hex("#121412")
		look.hairline = ui.Hex("#1F231D")
		look.selected = t.Accent.Alpha(0.12)
		look.rowSelected = ui.Hex("#22281C")
		look.warningSoft = t.Warning.Alpha(0.16)
		look.dangerSoft = t.Danger.Alpha(0.16)
		look.trackViolet = ui.Hex("#B197FF")
		look.trackSteel = ui.Hex("#5B9BFF")
		look.trackTeal = ui.Hex("#2FD1B0")
		look.trackAmber = ui.Hex("#FFB84D")
	}
	if highContrast {
		look.chrome, look.panel, look.well, look.hairline = t.Background, t.Background, t.Background, t.Border
		look.rowSelected = t.SurfaceHover
		look.warningSoft, look.dangerSoft = t.Background, t.Background
	}
	return look
}
