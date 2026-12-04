package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAutoSpacingDefaultsOnAndKeepsSavedChoice(t *testing.T) {
	if !Default().AutoSpacing {
		t.Fatal("automatic spacing is not enabled for new settings")
	}
	for _, tc := range []struct {
		json string
		want bool
	}{{`{"version":7}`, true}, {`{"version":7,"autoSpacing":false}`, false}, {`{"version":7,"autoSpacing":true}`, true}} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(tc.json), 0600); err != nil {
			t.Fatal(err)
		}
		prefs, err := Load(path)
		if err != nil || prefs.AutoSpacing != tc.want {
			t.Fatal("load changed the spacing choice", prefs.AutoSpacing, err)
		}
		if err := Save(path, prefs); err != nil {
			t.Fatal(err)
		}
		loaded, err := Load(path)
		if err != nil || loaded.AutoSpacing != tc.want {
			t.Fatal("saved spacing choice was lost", loaded.AutoSpacing, err)
		}
	}
}
