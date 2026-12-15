package settings

// SizeExportPreferences are independent of ordinary quality-based compression.
// Keep the entered decimal as text so persistence never rounds a byte limit up.
type SizeExportPreferences struct {
	Value      string `json:"value"`
	Unit       string `json:"unit"`
	Format     string `json:"format"`
	Codec      string `json:"codec"`
	Resolution string `json:"resolution"`
	Audio      string `json:"audio"`
	Subtitles  string `json:"subtitles"`
	Quality    string `json:"quality"`
}

func defaultSizeExport() SizeExportPreferences {
	return SizeExportPreferences{Value: "20", Unit: "MB", Format: "mkv", Codec: "h264", Resolution: "original", Audio: "copy", Subtitles: "copy", Quality: "compact"}
}

func ValidResolutionChoice(v string) bool {
	switch v {
	case "original", "2160", "1080", "720", "480":
		return true
	default:
		return false
	}
}
