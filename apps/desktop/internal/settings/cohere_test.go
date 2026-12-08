package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCoherePreferencesDefaultAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, raw := range []string{`{}`, `{"version":7,"asrModel":"Qwen3-ASR-0.6B-hf"}`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil || s.CohereRealign || s.CohereMode != "verbatim" || s.CohereBackend != "auto" {
			t.Fatal(s, err)
		}
		s.CohereMode, s.CohereBackend, s.CohereRealign = "clean", "vulkan", true
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || !got.CohereRealign || got.CohereMode != "clean" || got.CohereBackend != "vulkan" {
			t.Fatal(got, err)
		}
	}
}
