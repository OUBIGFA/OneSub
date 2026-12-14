package main

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// Google Sans and Google Sans Code (SIL OFL 1.1) are bundled in the
// executable and registered for this process only; nothing is installed into
// the system font folders. Letters come from Google Sans (Latin subset) and
// digits from Google Sans Code (digit subset), which is listed first so it
// wins for 0-9. The fixed-width Google Sans Code faces carry timecodes,
// counters and paths. Characters none of them has, such as CJK, fall back to
// the system's choice.
//
//go:embed fonts/*.ttf
var fontFiles embed.FS

const (
	digitFont = "OneSub Digits"
	uiFont    = digitFont + ", OneSub Sans"
	monoFont  = "OneSub Mono"
)

func registerFonts() error {
	for _, face := range []struct{ family, file string }{
		{digitFont, "GoogleSansCode-Digits"}, {"OneSub Sans", "GoogleSans-Latin"}, {monoFont, "GoogleSansCode-Mono"},
	} {
		for _, weight := range []string{"Regular", "Medium", "SemiBold", "Bold"} {
			data, err := fontFiles.ReadFile("fonts/" + face.file + "-" + weight + ".ttf")
			if err == nil {
				err = ui.RegisterFont(data, face.family)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}
