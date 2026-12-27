package media

import (
	"bufio"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
// When intensity is in (0, 1), it blends the original and LUT-graded streams
// in RGB space using default pad labels suitable for single-chain -vf filters.
func CubeLUTFilter(path string, intensity float64) string {
	return CubeLUTFilterTagged(path, intensity, "lut")
}

// CubeLUTFilterTagged builds an FFmpeg filter expression applying a .cube 3D LUT
// with intensity blending using unique pad names derived from tag so multiple
// clips in one filter_complex graph never collide.
func CubeLUTFilterTagged(path string, intensity float64, tag string) string {
	if strings.TrimSpace(path) == "" || intensity <= 0 {
		return ""
	}
	if intensity > 1 {
		intensity = 1
	}
	base := fmt.Sprintf("lut3d=file=%s:interp=tetrahedral", EscapeFFmpegFilterPath(path))
	if intensity >= 0.999 {
		return base
	}
	safeTag := sanitizeFilterTag(tag)
	inv := 1.0 - intensity
	return fmt.Sprintf(
		"format=rgb24,split[lo_%s][lg_%s];[lg_%s]%s[la_%s];[lo_%s][la_%s]blend=all_expr='A*%.4f+B*%.4f'",
		safeTag, safeTag, safeTag, base, safeTag, safeTag, safeTag, inv, intensity,
	)
}

func sanitizeFilterTag(tag string) string {
	var b strings.Builder
	for _, r := range tag {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "lut"
	}
	return b.String()
}

type parsedCubeLUT struct {
	size      int
	domainMin [3]float64
	domainMax [3]float64
	table     [][3]float64
	fileSize  int64
	modTimeNS int64
}

var (
	cubeLUTCacheMu sync.Mutex
	cubeLUTCache   = map[string]*parsedCubeLUT{}
)

func loadParsedCubeLUT(path string) (*parsedCubeLUT, error) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return nil, errors.New("LUT path is empty")
	}
	st, err := os.Stat(clean)
	if err != nil {
		return nil, err
	}
	key := strings.ToLower(filepath.Clean(clean))
	cubeLUTCacheMu.Lock()
	cached := cubeLUTCache[key]
	cubeLUTCacheMu.Unlock()
	if cached != nil && cached.fileSize == st.Size() && cached.modTimeNS == st.ModTime().UnixNano() {
		return cached, nil
	}

	if _, err := ValidateCubeLUT(clean); err != nil {
		return nil, err
	}
	f, err := os.Open(clean)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	lut := &parsedCubeLUT{
		domainMin: [3]float64{0, 0, 0},
		domainMax: [3]float64{1, 1, 1},
		fileSize:  st.Size(),
		modTimeNS: st.ModTime().UnixNano(),
	}
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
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
		case "TITLE", "LUT_3D_INPUT_RANGE":
			continue
		case "LUT_3D_SIZE":
			lut.size, _ = strconv.Atoi(fields[1])
			lut.table = make([][3]float64, 0, lut.size*lut.size*lut.size)
			continue
		case "DOMAIN_MIN":
			if len(fields) >= 4 {
				lut.domainMin[0], _ = strconv.ParseFloat(fields[1], 64)
				lut.domainMin[1], _ = strconv.ParseFloat(fields[2], 64)
				lut.domainMin[2], _ = strconv.ParseFloat(fields[3], 64)
			}
			continue
		case "DOMAIN_MAX":
			if len(fields) >= 4 {
				lut.domainMax[0], _ = strconv.ParseFloat(fields[1], 64)
				lut.domainMax[1], _ = strconv.ParseFloat(fields[2], 64)
				lut.domainMax[2], _ = strconv.ParseFloat(fields[3], 64)
			}
			continue
		}
		if len(fields) == 3 {
			r, _ := strconv.ParseFloat(fields[0], 64)
			g, _ := strconv.ParseFloat(fields[1], 64)
			b, _ := strconv.ParseFloat(fields[2], 64)
			lut.table = append(lut.table, [3]float64{r, g, b})
		}
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if lut.size < 2 || len(lut.table) != lut.size*lut.size*lut.size {
		return nil, errors.New("invalid 3D LUT table")
	}
	cubeLUTCacheMu.Lock()
	if len(cubeLUTCache) > 32 {
		clear(cubeLUTCache)
	}
	cubeLUTCache[key] = lut
	cubeLUTCacheMu.Unlock()
	return lut, nil
}

// ApplyCubeLUTRGBA applies a .cube 3D LUT in-place onto an RGBA preview image
// using trilinear interpolation blended by intensity (0..1, 0 treated as 1).
func ApplyCubeLUTRGBA(img *image.RGBA, path string, intensity float64) {
	if img == nil || strings.TrimSpace(path) == "" {
		return
	}
	if intensity <= 0 {
		intensity = 1.0
	}
	if intensity > 1.0 {
		intensity = 1.0
	}
	lut, err := loadParsedCubeLUT(path)
	if err != nil || lut == nil {
		return
	}
	n := lut.size
	maxIdx := float64(n - 1)
	spanR := max(1e-6, lut.domainMax[0]-lut.domainMin[0])
	spanG := max(1e-6, lut.domainMax[1]-lut.domainMin[1])
	spanB := max(1e-6, lut.domainMax[2]-lut.domainMin[2])
	table := lut.table
	inv := 1.0 - intensity
	pix := img.Pix
	for p := 0; p+3 < len(pix); p += 4 {
		rf := (float64(pix[p])/255.0 - lut.domainMin[0]) / spanR
		gf := (float64(pix[p+1])/255.0 - lut.domainMin[1]) / spanG
		bf := (float64(pix[p+2])/255.0 - lut.domainMin[2]) / spanB
		rf = min(1, max(0, rf)) * maxIdx
		gf = min(1, max(0, gf)) * maxIdx
		bf = min(1, max(0, bf)) * maxIdx

		r0, g0, b0 := int(rf), int(gf), int(bf)
		r1, g1, b1 := min(n-1, r0+1), min(n-1, g0+1), min(n-1, b0+1)
		dr, dg, db := rf-float64(r0), gf-float64(g0), bf-float64(b0)

		idx := func(r, g, b int) [3]float64 {
			return table[(b*n+g)*n+r]
		}
		c000 := idx(r0, g0, b0)
		c100 := idx(r1, g0, b0)
		c010 := idx(r0, g1, b0)
		c110 := idx(r1, g1, b0)
		c001 := idx(r0, g0, b1)
		c101 := idx(r1, g0, b1)
		c011 := idx(r0, g1, b1)
		c111 := idx(r1, g1, b1)

		var out [3]float64
		for ch := 0; ch < 3; ch++ {
			c00 := c000[ch]*(1-dr) + c100[ch]*dr
			c10 := c010[ch]*(1-dr) + c110[ch]*dr
			c01 := c001[ch]*(1-dr) + c101[ch]*dr
			c11 := c011[ch]*(1-dr) + c111[ch]*dr
			c0 := c00*(1-dg) + c10*dg
			c1 := c01*(1-dg) + c11*dg
			out[ch] = c0*(1-db) + c1*db
		}
		origR, origG, origB := float64(pix[p]), float64(pix[p+1]), float64(pix[p+2])
		pix[p] = uint8(min(255, max(0, int(math.Round(origR*inv+out[0]*255.0*intensity)))))
		pix[p+1] = uint8(min(255, max(0, int(math.Round(origG*inv+out[1]*255.0*intensity)))))
		pix[p+2] = uint8(min(255, max(0, int(math.Round(origB*inv+out[2]*255.0*intensity)))))
	}
}
