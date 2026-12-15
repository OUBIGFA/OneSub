package main

import (
	"embed"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

// Google Sans and Google Sans Code (SIL OFL 1.1) are bundled in the
// executable and registered for this process only; nothing is installed into
// the system font folders. Letters come from Google Sans (Latin subset) and
// digits from Google Sans Code (digit subset), which is listed first so it
// wins for 0-9. The fixed-width Google Sans Code faces carry timecodes,
// counters and paths. Chinese comes from Noto Sans SC (GB2312 subset), an
// installer resource registered when present; characters none of them has
// fall back to the system's choice.
//
//go:embed fonts/*.ttf
var fontFiles embed.FS

const (
	digitFont = "OneSub Digits"
	cjkFont   = "OneSub CJK"
	uiFont    = digitFont + ", OneSub Sans, " + cjkFont
	monoFont  = "OneSub Mono, " + cjkFont
)

func registerFonts(resources string) error {
	for _, face := range []struct{ family, file string }{
		{digitFont, "GoogleSansCode-Digits"}, {"OneSub Sans", "GoogleSans-Latin"}, {"OneSub Mono", "GoogleSansCode-Mono"},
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
	for _, weight := range []string{"Regular", "Medium", "Bold"} {
		data, err := os.ReadFile(filepath.Join(resources, "fonts", "noto-sans-sc", "NotoSansSC-GB2312-"+weight+".ttf"))
		if os.IsNotExist(err) {
			break
		}
		if err == nil {
			err = ui.RegisterFont(data, cjkFont)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
