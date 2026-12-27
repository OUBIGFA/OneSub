package media

import (
	"bufio"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// LUTInfo describes a validated .cube 3D LUT file.
type LUTInfo struct {
	Path    string `json:"path"`
	Title   string `json:"title,omitempty"`
	Size    int    `json:"size"`
	Entries int    `json:"entries"`
}

// ValidateCubeLUT parses and validates an Adobe .cube 3D LUT file so corrupt
// or truncated LUTs are rejected cleanly before FFmpeg renders a frame.
func ValidateCubeLUT(path string) (LUTInfo, error) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return LUTInfo{}, errors.New("LUT path is empty")
	}
	if !strings.EqualFold(filepath.Ext(clean), ".cube") {
		return LUTInfo{}, errors.New("only .cube 3D LUT files are supported")
	}
	st, err := os.Stat(clean)
	if err != nil {
		return LUTInfo{}, err
	}
	if st.IsDir() {
		return LUTInfo{}, errors.New("LUT path is a directory")
	}
	if st.Size() <= 0 || st.Size() > 64<<20 {
		return LUTInfo{}, errors.New("LUT file size is out of valid range")
	}
	f, err := os.Open(clean)
	if err != nil {
		return LUTInfo{}, err
	}
	defer f.Close()

	info := LUTInfo{Path: clean}
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	entries := 0
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "TITLE":
			info.Title = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, fields[0])), `"`)
			continue
		case "LUT_3D_SIZE":
			if len(fields) != 2 {
				return LUTInfo{}, errors.New("invalid LUT_3D_SIZE directive")
			}
			sz, convErr := strconv.Atoi(fields[1])
			if convErr != nil || sz < 2 || sz > 256 {
				return LUTInfo{}, fmt.Errorf("invalid LUT_3D_SIZE %q (expected 2..256)", fields[1])
			}
			info.Size = sz
			continue
		case "LUT_1D_SIZE":
			return LUTInfo{}, errors.New("1D LUT_1D_SIZE files are not supported; provide a 3D .cube LUT")
		case "DOMAIN_MIN", "DOMAIN_MAX", "LUT_3D_INPUT_RANGE":
			if len(fields) < 3 {
				return LUTInfo{}, fmt.Errorf("invalid %s directive", fields[0])
			}
			for _, tok := range fields[1:] {
				v, convErr := strconv.ParseFloat(tok, 64)
				if convErr != nil || math.IsNaN(v) || math.IsInf(v, 0) {
					return LUTInfo{}, fmt.Errorf("invalid numeric value in %s", fields[0])
				}
			}
			continue
		}
		if len(fields) != 3 {
			return LUTInfo{}, fmt.Errorf("malformed LUT entry %q", line)
		}
		for _, tok := range fields {
			v, convErr := strconv.ParseFloat(tok, 64)
			if convErr != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return LUTInfo{}, fmt.Errorf("invalid LUT value %q", tok)
			}
		}
		entries++
	}
	if err := scan.Err(); err != nil {
		return LUTInfo{}, err
	}
	if info.Size == 0 {
		return LUTInfo{}, errors.New("missing LUT_3D_SIZE header")
	}
	expected := info.Size * info.Size * info.Size
	if entries != expected {
		return LUTInfo{}, fmt.Errorf("corrupt .cube LUT: expected %d entries for size %d, found %d", expected, info.Size, entries)
	}
	info.Entries = entries
	return info, nil
}

// EscapeFFmpegFilterPath escapes a filesystem path for use inside an FFmpeg
// filter parameter value (e.g. lut3d=file='...').
func EscapeFFmpegFilterPath(path string) string {
	s := filepath.ToSlash(path)
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `:`, `\:`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return "'" + s + "'"
}

// CubeLUTFilter builds an FFmpeg filter expression applying a .cube 3D LUT.
func CubeLUTFilter(path string, intensity float64) string {
	if strings.TrimSpace(path) == "" || intensity <= 0 {
		return ""
	}
	return fmt.Sprintf("lut3d=file=%s:interp=tetrahedral", EscapeFFmpegFilterPath(path))
}
