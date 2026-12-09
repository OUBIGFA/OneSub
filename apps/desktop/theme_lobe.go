package main

import (
	"github.com/egoist/mygo/ui"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

// Lobe supplies the complete neutral palette and radii. Blue is OneSub's
// explicit selection/primary-action variant, not a second component theme.
// Native tables and split panes consume the same theme as Lobe controls.
func studioTheme(base *ui.Theme, highContrast bool) (ui.Theme, studio) {
	tokens := lobeTheme.Light()
	if base.Dark {
		tokens = lobeTheme.Dark()
	}
	t := *tokens.Theme()
	t.Font, t.FontSize = base.Font, bodySize*base.FontSize/14
	t.Radius = 8
	if base.Dark {
		t.Text, t.TextMuted = ui.Hex("#F2F2F2"), ui.Hex("#A8ABB3")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#262830"), ui.Hex("#2F323C"), ui.Hex("#383B47")
		t.Border = ui.Hex("#383A44")
	} else {
		t.Text, t.TextMuted = ui.Hex("#181818"), ui.Hex("#6A6A6A")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#F5F5F7"), ui.Hex("#EBEBF0"), ui.Hex("#E2E2E8")
		t.Border = ui.Hex("#D2D2D7")
	}
	blue := ui.LightTheme()
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = blue.Accent, blue.AccentHover, blue.AccentPressed, blue.AccentText
	t.Selection, t.Focus = blue.Selection, blue.Focus
	// Status colors are text, not bright badge fills. Use Lobe's readable
	// text/active variants on the light canvas; lift dark danger above 4.5:1
	// on dark Surface (#262830).
	if !base.Dark {
		t.Danger, t.Warning = tokens.VolcanoActive, tokens.WarningText.Mix(tokens.Text, 0.4)
	} else {
		t.Danger = tokens.Error.Mix(t.Text, 0.2)
	}
	t.Inverse, t.InverseText = tokens.BgSpotlight, tokens.Text
	if !base.Dark {
		// Native tooltip and toast surfaces use the inverse theme role. Keep
		// their contrast independent from the light controls underneath.
		t.Inverse, t.InverseText = lobeTheme.Dark().BgSpotlight, tokens.TextLightSolid
	}
	if highContrast {
		t.Border, t.TextMuted, t.Focus = t.Text, t.Text, t.Accent
	}
	return t, surfaceColors(&t, highContrast)
}

func navigationInk(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Accent.Mix(t.Text, 0.48)
	}
	return t.Accent
}

func downloadedInk(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Accent.Mix(t.Text, 0.52)
	}
	return t.Accent.Mix(t.Text, 0.22)
}

// Content, elevation and rules keep Lobe's surface roles in both appearances.
// There is no separate WinOne/Fluent palette underneath the new components.
func studioColors(c *ui.Context) studio {
	return surfaceColors(c.Theme(), c.Preferences().HighContrast)
}

func surfaceColors(t *ui.Theme, highContrast bool) studio {
	look := studio{
		chrome: ui.Hex("#F5F5F7"), panel: ui.Hex("#FFFFFF"),
		hairline: ui.Hex("#E5E5EA"),
		selected: t.Accent.Alpha(0.10), rowSelected: ui.Hex("#EDF4FF"),
		warningSoft: t.Warning.Alpha(0.12),
		dangerSoft:  t.Danger.Alpha(0.10),
	}
	if t.Dark {
		look.chrome, look.panel = ui.Hex("#111215"), ui.Hex("#1C1D22")
		look.hairline = ui.Hex("#2C2E36")
		look.selected = t.Accent.Alpha(0.18)
		look.rowSelected = ui.Hex("#1F2D47")
		look.warningSoft = t.Warning.Alpha(0.16)
		look.dangerSoft = t.Danger.Alpha(0.16)
	}
	if highContrast {
		look.chrome, look.panel, look.hairline = t.Background, t.Background, t.Border
		look.rowSelected = t.Accent
		look.warningSoft, look.dangerSoft = t.Background, t.Background
	}
	return look
}
