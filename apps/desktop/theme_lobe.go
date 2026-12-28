package main

import (
	s "github.com/egoist/mygo/style"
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
	t.Font, t.FontSize = uiFont, bodySize*base.FontSize/14
	t.Radius = 6
	blue := ui.LightTheme()
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = blue.Accent, blue.AccentHover, blue.AccentPressed, blue.AccentText
	t.Selection, t.Focus = blue.Selection, blue.Focus
	if base.Dark {
		t.Background = s.Hex("#0B0B0C")
		t.Text, t.TextMuted = s.Hex("#F2F2F3"), s.Hex("#8E8E96")
		t.Surface, t.SurfaceHover, t.SurfacePressed = s.Hex("#232326"), s.Hex("#2D2D31"), s.Hex("#38383D")
		t.Border = s.Hex("#29292F")
		t.Danger = s.Hex("#FF6B6B")
		t.Warning = s.Hex("#FFB84D")
		t.Success = s.Hex("#2FD1B0")
		t.Inverse, t.InverseText = s.Hex("#232329"), s.Hex("#F4F4F6")
		t.Scrollbar = s.Hex("#3A3A44")
		t.ScrollbarWidth = 6
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 12,
			ThumbWidth: 6,
			Radius:     3,
			MinLength:  28,
			Thumb:      s.Hex("#3A3A44"),
			Hover:      s.Hex("#52525E"),
			Active:     s.Hex("#6C6C7A"),
		}
	} else {
		t.Background = s.Hex("#F2F2F5")
		t.Text, t.TextMuted = s.Hex("#141418"), s.Hex("#666671")
		t.Surface, t.SurfaceHover, t.SurfacePressed = s.Hex("#F0F0F3"), s.Hex("#E7E7EC"), s.Hex("#DBDBE2")
		t.Border = s.Hex("#DCDCE3")
		t.Danger = s.Hex("#C62828")
		t.Warning = s.Hex("#9A5800")
		t.Success = s.Hex("#0F766E")
		// Native tooltip and toast surfaces use the inverse theme role. Keep
		// their contrast independent from the light controls underneath.
		t.Inverse, t.InverseText = s.Hex("#18181B"), s.Hex("#FFFFFF")
		t.Scrollbar = s.Hex("#C2C2CC")
		t.ScrollbarWidth = 6
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 12,
			ThumbWidth: 6,
			Radius:     3,
			MinLength:  28,
			Thumb:      s.Hex("#C2C2CC"),
			Hover:      s.Hex("#9E9EAA"),
			Active:     s.Hex("#7C7C88"),
		}
	}
	t.InactiveAccent = t.Accent
	if highContrast {
		t.Border, t.TextMuted, t.Focus = t.Text, t.Text, t.Accent
	}
	return t, surfaceColors(&t, highContrast)
}

func navigationInk(t *ui.Theme) s.Color {
	if t.Dark {
		return t.Accent.Mix(t.Text, 0.45)
	}
	return t.Accent
}

func downloadedInk(t *ui.Theme) s.Color {
	if t.Dark {
		return t.Accent.Mix(t.Text, 0.48)
	}
	return t.Accent.Mix(t.Text, 0.16)
}

func studioColors() studio {
	c := ui.Current()
	return surfaceColors(c.Theme(), c.Preferences().HighContrast)
}

func surfaceColors(t *ui.Theme, highContrast bool) studio {
	look := studio{
		chrome: s.Hex("#E8E8EC"), panel: s.Hex("#FFFFFF"),
		stage:       s.Hex("#F2F2F5"),
		lane:        s.Hex("#F7F7F9"),
		well:        s.Hex("#F4F4F6"),
		hairline:    s.Hex("#EAEAEF"),
		successSoft: t.Success.Alpha(0.12),
		violet:      s.Hex("#6D4FD8"),
		selected:    t.Accent.Alpha(0.10),
		rowSelected: s.Hex("#EAF2FF"),
		warningSoft: t.Warning.Alpha(0.12),
		dangerSoft:  t.Danger.Alpha(0.10),
		trackViolet: s.Hex("#6B54C9"),
		trackSteel:  s.Hex("#2B66CC"),
		trackTeal:   s.Hex("#128071"),
		trackAmber:  s.Hex("#B8701A"),
		trackRose:   s.Hex("#B4456D"),
		trackSlate:  s.Hex("#5A6476"),
	}
	if t.Dark {
		look.chrome, look.panel = s.Hex("#060607"), s.Hex("#161618")
		look.stage, look.lane = s.Hex("#0B0B0C"), s.Hex("#0F0F11")
		look.well = s.Hex("#1C1C1F")
		look.hairline = s.Hex("#202024")
		look.selected = t.Accent.Alpha(0.18)
		look.rowSelected = s.Hex("#1A2538")
		look.successSoft = t.Success.Alpha(0.16)
		look.violet = s.Hex("#A48BFF")
		look.warningSoft = t.Warning.Alpha(0.16)
		look.dangerSoft = t.Danger.Alpha(0.16)
		look.trackViolet = s.Hex("#5B4BB7")
		look.trackSteel = s.Hex("#285EC4")
		look.trackTeal = s.Hex("#127B6E")
		look.trackAmber = s.Hex("#A66521")
		look.trackRose = s.Hex("#9E3D61")
		look.trackSlate = s.Hex("#495265")
	}
	if highContrast {
		look.chrome, look.panel, look.well, look.hairline = t.Background, t.Background, t.Background, t.Border
		look.stage, look.lane, look.successSoft, look.violet = t.Background, t.Background, t.Background, t.Text
		look.rowSelected = t.SurfaceHover
		look.warningSoft, look.dangerSoft = t.Background, t.Background
	}
	return look
}
