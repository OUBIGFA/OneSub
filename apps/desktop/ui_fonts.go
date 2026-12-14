package main

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// Google Sans Code (SIL OFL 1.1) is bundled in the executable and registered
// for this process only; nothing is installed into the system font folders.
// The proportional faces carry the interface; the fixed-width faces carry
// timecodes, counters and paths. Characters the fonts lack, such as CJK,
// fall back to the system's choice.
//
//go:embed fonts/*.ttf
var fontFiles embed.FS

const (
	uiFont   = "OneSub Sans"
	monoFont = "OneSub Mono"
)

func registerFonts() error {
	for family, prefix := range map[string]string{uiFont: "Proportional", monoFont: "Mono"} {
		for _, weight := range []string{"Regular", "Medium", "SemiBold", "Bold"} {
			data, err := fontFiles.ReadFile("fonts/GoogleSansCode-" + prefix + "-" + weight + ".ttf")
			if err == nil {
				err = ui.RegisterFont(data, family)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}
