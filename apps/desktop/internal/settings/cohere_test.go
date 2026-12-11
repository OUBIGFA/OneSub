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
		if err != nil || s.CohereRealign || s.CohereMode != "verbatim" || s.CohereBackend != "auto" || s.CohereCUDASelection != "" || s.CohereSettingsExpanded != nil || s.CohereSettingsAutoExpanded {
			t.Fatal(s, err)
		}
		cudaDir := filepath.Join(t.TempDir(), "cuda", "v12.8", "bin")
		cudaKey := filepath.Join(cudaDir, "cudart64_12.dll") + "|" + filepath.Join(cudaDir, "cublaslt64_12.dll") + "|" + filepath.Join(cudaDir, "cublas64_12.dll")
		expanded := true
		s.CohereMode, s.CohereBackend, s.CohereRealign, s.CohereCUDASelection = "clean", "cuda", true, cudaKey
		s.CohereSettingsExpanded, s.CohereSettingsAutoExpanded = &expanded, true
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || !got.CohereRealign || got.CohereMode != "clean" || got.CohereBackend != "cuda" || got.CohereCUDASelection != cudaKey || got.CohereSettingsExpanded == nil || !*got.CohereSettingsExpanded || !got.CohereSettingsAutoExpanded {
			t.Fatal(got, err)
		}
		collapsed := false
		s.CohereSettingsExpanded = &collapsed
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		got, err = Load(path)
		if err != nil || got.CohereSettingsExpanded == nil || *got.CohereSettingsExpanded {
			t.Fatal(got.CohereSettingsExpanded, err)
		}
	}
}
