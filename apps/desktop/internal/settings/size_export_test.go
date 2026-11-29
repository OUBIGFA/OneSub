package settings

import (
	"path/filepath"
	"testing"
)

func TestSizeExportPreferencesPersistIndependently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Default()
	if s.SizeExport.Value != "20" || s.SizeExport.Unit != "MB" || s.SizeExport.Format != "mkv" || s.SizeExport.Audio != "copy" || s.SizeExport.Subtitles != "copy" {
		t.Fatal(s.SizeExport)
	}
	s.SizeExport.Value, s.SizeExport.Unit, s.SizeExport.Codec = "0.75", "GB", "h265"
	s.SizeExport.Audio, s.SizeExport.Subtitles, s.SizeExport.Resolution = "aac", "none", "720"
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil || loaded.SizeExport != s.SizeExport || loaded.CompressionEncoder != s.CompressionEncoder || loaded.CompressionQuality != s.CompressionQuality {
		t.Fatal(loaded.SizeExport, err)
	}
}
