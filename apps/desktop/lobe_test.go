package main

import (
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

// Lobe and the native table/split substrate must share one palette. The kit
// migration must not replace OneSub's blue emphasis with black/white selection.
func TestLobeThemeOwnsWorkbench(t *testing.T) {
	var native ui.Theme
	var tokens *theme.Tokens
	tt := newViewTester(t, func() {
		c := ui.Current()
		applyStudioTheme()
		ui.DynamicOn(func() bool { return c.Theme().Dark }, func(bool) {
			applyStudioTheme()
			native, tokens = *c.Theme(), theme.TokensOf()
		})
	}, 200, 100)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		if tokens.Dark != dark || tokens.BgLayout != native.Background || tokens.Primary != native.Accent || tokens.Text != native.Text || tokens.FontSize != native.FontSize {
			t.Fatalf("Lobe and native themes disagree: dark=%v", dark)
		}
		blue := ui.LightTheme()
		wantAccent, wantText := blue.Accent, blue.AccentText
		if native.Accent != wantAccent || native.AccentText != wantText {
			t.Fatalf("studio emphasis lost: dark=%v got=(%v,%v)", dark, native.Accent, native.AccentText)
		}
	}
}

// A theme switch must not leave the old light surfaces under the new dark
// text. Color transitions also need to settle on the very first dark frame.
func TestLobeDarkControlsSwitchTogether(t *testing.T) {
	inLocale(t, "zh-Hans", func() {
		a := nativeForTest(t)
		a.settingsOpen, a.settingsTab = true, 2
		tt := settled(t, a.view, 1400, 800)
		tt.SetDark(true)
		tt.Frame()
		check := func(phase string) {
			t.Helper()
			for _, label := range []string{locales.ActionClose(), locales.TranslationSearchModels(), locales.TranslationMaxInput(), locales.TranslationMaxOutput()} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%s: missing %s", phase, label)
				}
				p := tt.Image().RGBAAt(int(r.X+r.W-8), int(r.Y+r.H/2))
				if int(p.R)+int(p.G)+int(p.B) > 3*150 {
					t.Errorf("%s: %s retains a light surface: %v", phase, label, p)
				}
			}
			captureRedesign(t, tt, "lobe-dark-"+phase)
		}
		check("first")
		tt.Advance(time.Second)
		check("settled")
	})
}

func TestToggleSelectionAndButtonHoverFeedback(t *testing.T) {
	for _, dark := range []bool{false, true} {
		selected := false
		tt := newViewTester(t, func() {
			applyStudioTheme()
			ui.Column().Style(s.Padding(20), s.Gap(20)).Children(func() {
				lobeToggle(&selected, "Toggle").Style(s.Width(160))
				iconButton("Compose", "clapperboard")
				toolIcon("Clear workspace", "eraser")
			})
		}, 300, 240)
		tt.SetDark(dark)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		r, _ := tt.Find("Toggle")
		sample := func() uint8 { return tt.Image().RGBAAt(int(r.X+8), int(r.Y+r.H/2)).R }
		before := sample()
		if err := tt.Click("Toggle"); err != nil {
			t.Fatal(err)
		}
		tt.MoveTo(ui.Point{X: 290, Y: 230})
		tt.Advance(time.Second)
		if !selected || sample() <= before {
			t.Fatalf("selected surface is not elevated: dark=%t before=%d after=%d", dark, before, sample())
		}
		for _, name := range []string{"Compose", "Clear workspace"} {
			r, _ = tt.Find(name)
			tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			tt.Advance(2 * time.Second)
			shown := false
			for _, node := range tt.AccessAll() {
				if node.Role == ui.RoleTooltip {
					shown = true
				}
			}
			if shown != (name == "Clear workspace") {
				t.Fatalf("incorrect tooltip for %s: shown=%t", name, shown)
			}
		}
	}
}

func TestElidedTextKeepsNaturalHeaderWidth(t *testing.T) {
	var required float32
	tt := settled(t, func() {

		applyStudioTheme()
		required, _ = textExtent(0, ui.Span{Text: "test.mp4"})
		panelHeader(nil, func() { elidedText("test.mp4").Style(s.Shrink(1)) }, nil)
	}, 700, 80)
	r, ok := tt.Find("test.mp4")
	if !ok || r.W < required-1 {
		t.Fatalf("short file name was collapsed: %v, required=%g", r, required)
	}
}

// A full-value hint is useful only while the native input actually elides it.
// Extra instructions must still appear, even for a short editable value.
func TestInputValueTooltipOnlyWhenElided(t *testing.T) {
	for _, combo := range []bool{false, true} {
		for _, mode := range []string{"short", "long", "instruction"} {
			value := "model-a"
			if mode == "long" {
				value = strings.Repeat("long-model-name-", 8)
			}
			hint := value
			if mode == "instruction" {
				hint = "Choose a model or enter its ID"
			}
			tt := settled(t, func() {
				applyStudioTheme()
				ui.Column().Style(s.Padding(20)).Children(func() {
					var input ui.Element
					if combo {
						input = lobeCombobox(&value, []string{value})
					} else {
						input = lobeTextInput(&value)
					}
					input.Label("field").Tooltip(hint)
				})
			}, 240, 200)
			r, _ := tt.Find("field")
			tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			tt.Advance(2 * time.Second)
			shown := false
			for _, node := range tt.AccessAll() {
				shown = shown || node.Role == ui.RoleTooltip
			}
			if shown != (mode != "short") {
				t.Fatalf("combo=%t mode=%s: incorrect value tooltip, shown=%t", combo, mode, shown)
			}
		}
	}
}
