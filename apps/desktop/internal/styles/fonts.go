package styles

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/go-text/typesetting/di"
	otfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

var (
	tagName = opentype.NewTag('n', 'a', 'm', 'e')
	tagOS2  = opentype.NewTag('O', 'S', '/', '2')
	tagHhea = opentype.NewTag('h', 'h', 'e', 'a')
	tagPost = opentype.NewTag('p', 'o', 's', 't')

	regularSubfamilyRE = regexp.MustCompile(`^(?i)(regular|normal|book|roman)$`)
	monoFontRE         = regexp.MustCompile(`(?i)courier|mono`)
	latinFontRE        = regexp.MustCompile(`(?i)arial|helvetica|georgia|times|verdana|roboto|impact|tahoma|sans|serif`)
	cjkFontNameRE      = regexp.MustCompile(`(?i)cjk|hiragino|noto|han`)
	fontExtRE          = regexp.MustCompile(`(?i)\.(ttf|otf|ttc|otc)$`)
	singleFontExtRE    = regexp.MustCompile(`(?i)\.(ttf|otf)$`)
)

var fallbackFontNames = []string{
	"Arial Unicode MS",
	"Heiti SC",
	"Microsoft YaHei",
	"Noto Sans CJK SC",
	"Noto Sans SC",
	"SimHei",
	"DejaVu Sans",
	"PingFang SC",
	"Apple SD Gothic Neo",
	"AppleGothic",
	"Hiragino Sans",
	"Malgun Gothic",
	"Yu Gothic",
	"Meiryo",
	"Microsoft JhengHei",
	"MS Gothic",
	"Noto Sans CJK KR",
	"Noto Sans CJK JP",
	"Noto Sans CJK TC",
	"Noto Sans KR",
	"Noto Sans JP",
	"NanumGothic",
	"WenQuanYi Micro Hei",
	"Leelawadee UI",
	"Thonburi",
	"Segoe UI Symbol",
	"Segoe UI",
	"Liberation Sans",
}

var displayLanguageOrder = []string{
	"zh", "zh-CN", "zh-Hans", "zh-TW", "zh-Hant", "zh-HK", "ja", "ko",
}

type fontFaceMeta struct {
	FamilyName      string
	SubfamilyName   string
	FullName        string
	PostscriptName  string
	PreferredFamily map[string]string
	FontFamily      map[string]string
	WeightClass     uint16
	Italic          bool
	WinAscent       float64
	WinDescent      float64
	FaceIndex       int
	Font            *otfont.Font
}

func (m *fontFaceMeta) hasGlyph(r rune) bool {
	if m == nil || m.Font == nil {
		return false
	}
	gid, ok := m.Font.NominalGlyph(r)
	return ok && gid != 0
}

func (m *fontFaceMeta) names() []string {
	out := make([]string, 0, 4+len(m.PreferredFamily))
	if m.FamilyName != "" {
		out = append(out, m.FamilyName)
	}
	if m.FullName != "" {
		out = append(out, m.FullName)
	}
	if m.PostscriptName != "" {
		out = append(out, m.PostscriptName)
	}
	for _, v := range m.PreferredFamily {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (m *fontFaceMeta) localizedDisplayName() string {
	english := normFontKey(m.FamilyName)
	records := []map[string]string{m.PreferredFamily, m.FontFamily}
	for _, lang := range displayLanguageOrder {
		for _, rec := range records {
			if name := rec[lang]; name != "" && normFontKey(name) != english {
				return name
			}
		}
	}
	return ""
}

type fontRecord struct {
	FontName string
	FilePath string
	Face     *fontFaceMeta
}

type cachedFontFile struct {
	stamp string
	size  int64
	faces []*fontFaceMeta
}

type fontCatalogState struct {
	mu                sync.Mutex
	scannedAt         time.Time
	signature         [32]byte
	files             map[string]*cachedFontFile
	aliases           map[string]string
	aliasPriorities   map[string]int
	installedFamilies map[string]map[string]bool
	presetFallbacks   map[rune]string
	presetChecked     map[rune]bool
	measuredFaces     map[string]*measuredFace
}

type measuredFace struct {
	face    *otfont.Face
	meta    *fontFaceMeta
	upem    float64
	ascent  float64
	descent float64
}

var globalFonts = &fontCatalogState{
	files:             map[string]*cachedFontFile{},
	aliases:           map[string]string{},
	aliasPriorities:   map[string]int{},
	installedFamilies: map[string]map[string]bool{},
	presetFallbacks:   map[rune]string{},
	presetChecked:     map[rune]bool{},
	measuredFaces:     map[string]*measuredFace{},
}

var fontRoots = platformFontRoots

func normFontKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func windowsSystemRoot() string {
	if dir := os.Getenv("WINDIR"); dir != "" {
		return dir
	}
	if dir := os.Getenv("SystemRoot"); dir != "" {
		return dir
	}
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	return filepath.Join(drive+string(os.PathSeparator), "Windows")
}

func platformCandidateFonts() map[string][]string {
	switch runtime.GOOS {
	case "windows":
		dir := filepath.Join(windowsSystemRoot(), "Fonts")
		raw := map[string][]string{
			"Microsoft YaHei":    {"msyh.ttc", "msyh.ttf"},
			"SimHei":             {"simhei.ttf"},
			"SimSun":             {"simsun.ttc"},
			"KaiTi":              {"simkai.ttf"},
			"Malgun Gothic":      {"malgun.ttf"},
			"Yu Gothic":          {"YuGothR.ttc", "YuGothM.ttc"},
			"Meiryo":             {"meiryo.ttc"},
			"Microsoft JhengHei": {"msjh.ttc", "msjh.ttf"},
			"MS Gothic":          {"msgothic.ttc"},
			"Segoe UI":           {"segoeui.ttf"},
			"Segoe UI Symbol":    {"seguisym.ttf"},
			"Leelawadee UI":      {"LeelawUI.ttf"},
			"Arial":              {"arial.ttf"},
			"Verdana":            {"verdana.ttf"},
			"Georgia":            {"georgia.ttf"},
			"Times New Roman":    {"times.ttf"},
			"Impact":             {"impact.ttf"},
			"Tahoma":             {"tahoma.ttf"},
			"Courier New":        {"cour.ttf"},
		}
		out := make(map[string][]string, len(raw))
		for name, files := range raw {
			paths := make([]string, len(files))
			for i, f := range files {
				paths[i] = filepath.Join(dir, f)
			}
			out[name] = paths
		}
		return out
	case "darwin":
		return map[string][]string{
			"PingFang SC":         {"/System/Library/Fonts/PingFang.ttc"},
			"Hiragino Sans GB":    {"/System/Library/Fonts/Hiragino Sans GB.ttc"},
			"Heiti SC":            {"/System/Library/Fonts/STHeiti Medium.ttc"},
			"Songti SC":           {"/System/Library/Fonts/Supplemental/Songti.ttc"},
			"Apple SD Gothic Neo": {"/System/Library/Fonts/AppleSDGothicNeo.ttc"},
			"AppleGothic":         {"/System/Library/Fonts/Supplemental/AppleGothic.ttf"},
			"Arial Unicode MS":    {"/System/Library/Fonts/Supplemental/Arial Unicode.ttf"},
			"Helvetica":           {"/System/Library/Fonts/Helvetica.ttc"},
			"Helvetica Neue":      {"/System/Library/Fonts/HelveticaNeue.ttc"},
			"Arial":               {"/System/Library/Fonts/Supplemental/Arial.ttf"},
			"Georgia":             {"/System/Library/Fonts/Supplemental/Georgia.ttf"},
			"Times New Roman":     {"/System/Library/Fonts/Supplemental/Times New Roman.ttf"},
			"Verdana":             {"/System/Library/Fonts/Supplemental/Verdana.ttf"},
			"Impact":              {"/System/Library/Fonts/Supplemental/Impact.ttf"},
			"Tahoma":              {"/System/Library/Fonts/Supplemental/Tahoma.ttf"},
			"Courier New":         {"/System/Library/Fonts/Supplemental/Courier New.ttf"},
		}
	default:
		return map[string][]string{
			"DejaVu Sans":         {"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"},
			"DejaVu Sans Mono":    {"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"},
			"Liberation Sans":     {"/usr/share/fonts/truetype/liberation2/LiberationSans-Regular.ttf", "/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf"},
			"Liberation Mono":     {"/usr/share/fonts/truetype/liberation2/LiberationMono-Regular.ttf", "/usr/share/fonts/truetype/liberation/LiberationMono-Regular.ttf"},
			"Noto Sans CJK SC":    {"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc", "/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc", "/usr/share/fonts/opentype/noto/NotoSansCJKsc-Regular.otf"},
			"Noto Sans SC":        {"/usr/share/fonts/truetype/noto/NotoSansSC-Regular.ttf", "/usr/share/fonts/opentype/noto/NotoSansSC-Regular.otf"},
			"WenQuanYi Micro Hei": {"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc"},
		}
	}
}

func platformFontRoots() []string {
	switch runtime.GOOS {
	case "windows":
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			if home, err := os.UserHomeDir(); err == nil {
				localAppData = filepath.Join(home, "AppData", "Local")
			}
		}
		roots := []string{filepath.Join(windowsSystemRoot(), "Fonts")}
		if localAppData != "" {
			roots = append(roots, filepath.Join(localAppData, "Microsoft", "Windows", "Fonts"))
		}
		return roots
	case "darwin":
		home, _ := os.UserHomeDir()
		return []string{"/System/Library/Fonts", "/Library/Fonts", filepath.Join(home, "Library", "Fonts")}
	default:
		home, _ := os.UserHomeDir()
		return []string{"/usr/share/fonts", "/usr/local/share/fonts", filepath.Join(home, ".fonts"), filepath.Join(home, ".local", "share", "fonts")}
	}
}

func windowsLCIDTag(langID uint16) string {
	switch langID {
	case 0x0409:
		return "en"
	case 0x0804, 0x1004:
		return "zh-CN"
	case 0x0404:
		return "zh-TW"
	case 0x0C04, 0x1404:
		return "zh-HK"
	case 0x0411:
		return "ja"
	case 0x0412:
		return "ko"
	default:
		return fmt.Sprintf("lcid-%04x", langID)
	}
}

func decodeUTF16BE(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	n := len(b) / 2
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16[i] = binary.BigEndian.Uint16(b[i*2 : i*2+2])
	}
	return strings.ReplaceAll(string(utf16.Decode(u16)), "\x00", "")
}

func parseNameTable(raw []byte) (family, subfamily, full, ps string, prefFam, fontFam map[string]string) {
	prefFam = map[string]string{}
	fontFam = map[string]string{}
	if len(raw) < 6 {
		return
	}
	count := int(binary.BigEndian.Uint16(raw[2:4]))
	strOffset := int(binary.BigEndian.Uint16(raw[4:6]))
	if 6+count*12 > len(raw) || strOffset > len(raw) {
		return
	}
	bestPri := map[uint16]int{}
	bestVal := map[uint16]string{}
	for i := 0; i < count; i++ {
		rec := raw[6+i*12 : 6+(i+1)*12]
		platformID := binary.BigEndian.Uint16(rec[0:2])
		encodingID := binary.BigEndian.Uint16(rec[2:4])
		langID := binary.BigEndian.Uint16(rec[4:6])
		nameID := binary.BigEndian.Uint16(rec[6:8])
		length := int(binary.BigEndian.Uint16(rec[8:10]))
		offset := int(binary.BigEndian.Uint16(rec[10:12]))
		start := strOffset + offset
		end := start + length
		if start < 0 || end > len(raw) || length == 0 {
			continue
		}
		var text string
		langTag := ""
		pri := 0
		switch platformID {
		case 3:
			if encodingID == 0 || encodingID == 1 || encodingID == 10 {
				text = decodeUTF16BE(raw[start:end])
				langTag = windowsLCIDTag(langID)
				if langID == 0x0409 {
					pri = 10
				} else {
					pri = 5
				}
			}
		case 0:
			text = decodeUTF16BE(raw[start:end])
			langTag = "en"
			pri = 7
		case 1:
			if encodingID == 0 {
				text = strings.ReplaceAll(string(raw[start:end]), "\x00", "")
				if langID == 0 {
					langTag = "en"
					pri = 8
				} else {
					pri = 3
				}
			}
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if nameID == 16 && langTag != "" {
			if _, exists := prefFam[langTag]; !exists || platformID == 3 {
				prefFam[langTag] = text
			}
		}
		if nameID == 1 && langTag != "" {
			if _, exists := fontFam[langTag]; !exists || platformID == 3 {
				fontFam[langTag] = text
			}
		}
		if pri > bestPri[nameID] {
			bestPri[nameID] = pri
			bestVal[nameID] = text
		}
	}
	family = bestVal[1]
	subfamily = bestVal[2]
	full = bestVal[4]
	ps = bestVal[6]
	return
}

func parseFontBytes(data []byte, loadGlyphs bool) ([]*fontFaceMeta, error) {
	loaders, err := opentype.NewLoaders(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	faces := make([]*fontFaceMeta, 0, len(loaders))
	for idx, ld := range loaders {
		nameRaw, _ := ld.RawTable(tagName)
		fam, sub, full, ps, prefFam, fontFam := parseNameTable(nameRaw)
		meta := &fontFaceMeta{
			FamilyName:      fam,
			SubfamilyName:   sub,
			FullName:        full,
			PostscriptName:  ps,
			PreferredFamily: prefFam,
			FontFamily:      fontFam,
			WeightClass:     400,
			FaceIndex:       idx,
		}
		if os2Raw, err := ld.RawTable(tagOS2); err == nil && len(os2Raw) >= 6 {
			meta.WeightClass = binary.BigEndian.Uint16(os2Raw[4:6])
			if len(os2Raw) >= 78 {
				meta.WinAscent = float64(binary.BigEndian.Uint16(os2Raw[74:76]))
				meta.WinDescent = float64(binary.BigEndian.Uint16(os2Raw[76:78]))
			}
		}
		if meta.WinAscent == 0 && meta.WinDescent == 0 {
			if hheaRaw, err := ld.RawTable(tagHhea); err == nil {
				if hh, _, err := tables.ParseHhea(hheaRaw); err == nil {
					meta.WinAscent = float64(hh.Ascender)
					meta.WinDescent = float64(-hh.Descender)
				}
			}
		}
		if postRaw, err := ld.RawTable(tagPost); err == nil && len(postRaw) >= 8 {
			italicFixed := int32(binary.BigEndian.Uint32(postRaw[4:8]))
			meta.Italic = italicFixed != 0
		}
		if loadGlyphs {
			if f, err := otfont.NewFont(ld); err == nil {
				meta.Font = f
			}
		}
		faces = append(faces, meta)
	}
	return faces, nil
}

func (s *fontCatalogState) registerFacesLocked(filePath string, faces []*fontFaceMeta) {
	for _, face := range faces {
		if face.FamilyName == "" || strings.HasPrefix(face.FamilyName, ".") {
			continue
		}
		for _, name := range face.names() {
			key := normFontKey(name)
			exact := 1
			if normFontKey(face.FamilyName) == key {
				exact = 4
			} else if normFontKey(face.FullName) == key || normFontKey(face.PostscriptName) == key {
				exact = 3
			}
			regBonus := 0
			if regularSubfamilyRE.MatchString(face.SubfamilyName) {
				regBonus = 1
			}
			priority := exact*2 + regBonus
			if _, exists := s.aliases[key]; !exists || priority > s.aliasPriorities[key] {
				s.aliases[key] = filePath
				s.aliasPriorities[key] = priority
			}
		}
		if s.installedFamilies[face.FamilyName] == nil {
			s.installedFamilies[face.FamilyName] = map[string]bool{}
		}
		s.installedFamilies[face.FamilyName][filePath] = true
	}
}

func (s *fontCatalogState) readFacesLocked(filePath string, loadGlyphs bool) ([]*fontFaceMeta, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return nil, err
	}
	if info.Size() > 64*1024*1024 {
		return nil, errors.New("font file too large")
	}
	stamp := fmt.Sprintf("%d:%d", info.ModTime().UnixNano(), info.Size())
	if cached, ok := s.files[filePath]; ok && cached.stamp == stamp {
		if !loadGlyphs || (len(cached.faces) > 0 && cached.faces[0].Font != nil) {
			return cached.faces, nil
		}
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	faces, err := parseFontBytes(data, loadGlyphs)
	if err != nil {
		return nil, err
	}
	s.files[filePath] = &cachedFontFile{stamp: stamp, size: info.Size(), faces: faces}
	s.registerFacesLocked(filePath, faces)
	return faces, nil
}

func (s *fontCatalogState) rebuildIndexesLocked() {
	s.aliases = map[string]string{}
	s.aliasPriorities = map[string]int{}
	s.installedFamilies = map[string]map[string]bool{}
	s.presetFallbacks = map[rune]string{}
	s.presetChecked = map[rune]bool{}
	s.measuredFaces = map[string]*measuredFace{}
	paths := make([]string, 0, len(s.files))
	for fp := range s.files {
		paths = append(paths, fp)
	}
	sort.Strings(paths)
	for _, fp := range paths {
		s.registerFacesLocked(fp, s.files[fp].faces)
	}
}

func (s *fontCatalogState) prepare(force bool) {
	roots := fontRoots()
	sig := fontSignature(roots)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !force && !s.scannedAt.IsZero() && s.signature == sig {
		return
	}
	const maxScanned = 20000
	count := 0
	seen := map[string]bool{}
	changed := s.scannedAt.IsZero() || s.signature != sig
	var visit func(dir string, depth int)
	visit = func(dir string, depth int) {
		if depth > 8 || count >= maxScanned {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			full := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				visit(full, depth+1)
				continue
			}
			if !fontExtRE.MatchString(entry.Name()) {
				continue
			}
			count++
			if count > maxScanned {
				return
			}
			seen[full] = true
			prev := s.files[full]
			if _, err := s.readFacesLocked(full, false); err != nil {
				if prev != nil {
					delete(s.files, full)
					changed = true
				}
				continue
			}
			if prev == nil || s.files[full] != prev {
				changed = true
			}
		}
	}
	for _, root := range roots {
		visit(root, 0)
	}
	for fp := range s.files {
		if !seen[fp] {
			delete(s.files, fp)
			changed = true
		}
	}
	if changed || force {
		s.rebuildIndexesLocked()
	}
	s.signature = sig
	s.scannedAt = time.Now()
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func (s *fontCatalogState) resolveFontFilePathLocked(fontName string) string {
	key := normFontKey(fontName)
	if cached, ok := s.aliases[key]; ok && fileExists(cached) {
		return cached
	}
	for name, paths := range platformCandidateFonts() {
		if normFontKey(name) == key {
			for _, p := range paths {
				if fileExists(p) {
					return p
				}
			}
		}
	}
	return ""
}

func (s *fontCatalogState) resolveFaceLocked(fontName string, loadGlyphs bool) *fontRecord {
	filePath := s.resolveFontFilePathLocked(fontName)
	if filePath == "" {
		for _, paths := range platformCandidateFonts() {
			for _, p := range paths {
				if fileExists(p) {
					_, _ = s.readFacesLocked(p, false)
					break
				}
			}
		}
		filePath = s.resolveFontFilePathLocked(fontName)
	}
	if filePath == "" {
		return nil
	}
	allFaces, err := s.readFacesLocked(filePath, loadGlyphs)
	if err != nil || len(allFaces) == 0 {
		return nil
	}
	key := normFontKey(fontName)
	var exact, matching []*fontFaceMeta
	for _, face := range allFaces {
		if normFontKey(face.FullName) == key || normFontKey(face.PostscriptName) == key {
			exact = append(exact, face)
		}
		for _, n := range face.names() {
			if normFontKey(n) == key {
				matching = append(matching, face)
				break
			}
		}
	}
	pool := matching
	if len(exact) > 0 {
		pool = exact
	}
	if len(pool) == 0 {
		return nil
	}
	chosen := pool[0]
	for _, face := range pool {
		if regularSubfamilyRE.MatchString(face.SubfamilyName) {
			chosen = face
			break
		}
	}
	return &fontRecord{FontName: chosen.FamilyName, FilePath: filePath, Face: chosen}
}

func (s *fontCatalogState) resolveSharedFontLocked(fontName string) *fontRecord {
	if direct := s.resolveFaceLocked(fontName, true); direct != nil {
		return direct
	}
	var fallbacks []string
	if monoFontRE.MatchString(fontName) {
		fallbacks = []string{"Courier New", "DejaVu Sans Mono", "Liberation Mono"}
	} else if latinFontRE.MatchString(fontName) && !cjkFontNameRE.MatchString(fontName) {
		fallbacks = []string{"Arial", "DejaVu Sans", "Liberation Sans"}
	} else {
		fallbacks = []string{"Arial Unicode MS", "Heiti SC", "Microsoft YaHei", "Noto Sans CJK SC", "Noto Sans SC", "Arial", "DejaVu Sans", "Liberation Sans"}
	}
	for _, name := range fallbacks {
		if rec := s.resolveFaceLocked(name, true); rec != nil {
			return rec
		}
	}
	return nil
}

func resolveBurnFontName(chosenFont string) (string, error) {
	globalFonts.mu.Lock()
	defer globalFonts.mu.Unlock()
	rec := globalFonts.resolveSharedFontLocked(chosenFont)
	if rec == nil {
		return "", fmt.Errorf("No preview/export font available for: %s", chosenFont)
	}
	return rec.FontName, nil
}

type resolvedFontData struct {
	FontName       string
	FullName       string
	PostscriptName string
	FilePath       string
	Data           []byte
	Variants       [][]byte
}

func (s *fontCatalogState) loadFontDataLocked(fontName string) *resolvedFontData {
	rec := s.resolveSharedFontLocked(fontName)
	if rec == nil {
		return nil
	}
	mainData, err := os.ReadFile(rec.FilePath)
	if err != nil {
		return nil
	}
	siblingSet := map[string]bool{}
	for fp := range s.installedFamilies[rec.FontName] {
		siblingSet[fp] = true
	}
	if strings.ToLower(filepath.Ext(rec.FilePath)) != ".ttc" {
		base := strings.TrimSuffix(filepath.Base(rec.FilePath), filepath.Ext(rec.FilePath))
		dir := filepath.Dir(rec.FilePath)
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if !e.IsDir() && singleFontExtRE.MatchString(e.Name()) {
					stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
					if strings.HasPrefix(stem, base) {
						siblingSet[filepath.Join(dir, e.Name())] = true
					}
				}
			}
		}
	}
	var siblingPaths []string
	for fp := range siblingSet {
		if fp == rec.FilePath {
			continue
		}
		faces, err := s.readFacesLocked(fp, false)
		if err != nil {
			continue
		}
		for _, f := range faces {
			if f.FamilyName == rec.FontName {
				siblingPaths = append(siblingPaths, fp)
				break
			}
		}
	}
	sort.Strings(siblingPaths)
	variants := make([][]byte, 0, len(siblingPaths))
	for _, fp := range siblingPaths {
		if b, err := os.ReadFile(fp); err == nil {
			variants = append(variants, b)
		}
	}
	return &resolvedFontData{
		FontName:       rec.FontName,
		FullName:       rec.Face.FullName,
		PostscriptName: rec.Face.PostscriptName,
		FilePath:       rec.FilePath,
		Data:           mainData,
		Variants:       variants,
	}
}

func isInvisibleRune(r rune) bool {
	return r == 0x00ad ||
		(r >= 0x200b && r <= 0x200f) ||
		(r >= 0x2028 && r <= 0x202e) ||
		(r >= 0x2060 && r <= 0x206f) ||
		(r >= 0xfe00 && r <= 0xfe0f) ||
		r == 0xfeff ||
		(r >= 0xe0100 && r <= 0xe01ef)
}

type fontFallbackReport struct {
	fallbacks     map[string]*fallbackEntry
	fallbackOrder []string
	missing       map[string]bool
	missingOrder  []string
}

type fallbackEntry struct {
	From, To, Sample string
}

func newFontFallbackReport() *fontFallbackReport {
	return &fontFallbackReport{
		fallbacks: map[string]*fallbackEntry{},
		missing:   map[string]bool{},
	}
}

func (r *fontFallbackReport) noteFallback(from, to, ch string) {
	if r == nil {
		return
	}
	key := from + "\x00" + to
	entry, ok := r.fallbacks[key]
	if !ok {
		entry = &fallbackEntry{From: from, To: to}
		r.fallbacks[key] = entry
		r.fallbackOrder = append(r.fallbackOrder, key)
	}
	if len([]rune(entry.Sample)) < 8 && !strings.Contains(entry.Sample, ch) {
		entry.Sample += ch
	}
}

func (r *fontFallbackReport) noteMissing(ch string) {
	if r == nil || r.missing[ch] {
		return
	}
	r.missing[ch] = true
	r.missingOrder = append(r.missingOrder, ch)
}

func (s *fontCatalogState) presetFallbackFontLocked(codes []rune) *fontRecord {
	if len(codes) == 1 && s.presetChecked[codes[0]] {
		if name := s.presetFallbacks[codes[0]]; name != "" {
			return s.resolveFaceLocked(name, true)
		}
		return nil
	}
	var found *fontRecord
	for _, name := range fallbackFontNames {
		if s.resolveFontFilePathLocked(name) == "" {
			continue
		}
		rec := s.resolveFaceLocked(name, true)
		if rec == nil {
			continue
		}
		ok := true
		for _, code := range codes {
			if !rec.Face.hasGlyph(code) {
				ok = false
				break
			}
		}
		if ok {
			found = rec
			break
		}
	}
	if len(codes) == 1 {
		s.presetChecked[codes[0]] = true
		if found != nil {
			s.presetFallbacks[codes[0]] = found.FontName
		}
	}
	return found
}

type fontTextRun struct {
	Text     string
	FontName string
}

func fontTextRuns(text, fontName string, report *fontFallbackReport) []fontTextRun {
	globalFonts.mu.Lock()
	defer globalFonts.mu.Unlock()
	return globalFonts.fontTextRunsLocked(text, fontName, report)
}

func (s *fontCatalogState) fontTextRunsLocked(text, fontName string, report *fontFallbackReport) []fontTextRun {
	primary := s.resolveFaceLocked(fontName, true)
	covered := func(r rune) bool {
		return r < 32 || (primary != nil && primary.Face.hasGlyph(r))
	}
	seenMissing := map[rune]bool{}
	var missing []rune
	for _, r := range text {
		if isInvisibleRune(r) || covered(r) || seenMissing[r] {
			continue
		}
		seenMissing[r] = true
		missing = append(missing, r)
	}
	if len(missing) == 0 {
		return []fontTextRun{{Text: text, FontName: fontName}}
	}
	single := s.presetFallbackFontLocked(missing)
	perChar := map[rune]*fontRecord{}
	fallbackFor := func(r rune) *fontRecord {
		if single != nil {
			return single
		}
		if fb, ok := perChar[r]; ok {
			return fb
		}
		fb := s.presetFallbackFontLocked([]rune{r})
		perChar[r] = fb
		return fb
	}
	var runs []fontTextRun
	for _, r := range text {
		ch := string(r)
		chosen := fontName
		if !isInvisibleRune(r) && !covered(r) {
			if fb := fallbackFor(r); fb != nil {
				chosen = fb.FontName
				report.noteFallback(fontName, fb.FontName, ch)
			} else {
				report.noteMissing(ch)
			}
		}
		if len(runs) > 0 && runs[len(runs)-1].FontName == chosen {
			runs[len(runs)-1].Text += ch
		} else {
			runs = append(runs, fontTextRun{Text: ch, FontName: chosen})
		}
	}
	if len(runs) == 0 {
		return []fontTextRun{{Text: text, FontName: fontName}}
	}
	return runs
}

func listSubtitleFonts() []Font {
	globalFonts.prepare(false)
	globalFonts.mu.Lock()
	defer globalFonts.mu.Unlock()
	nameSet := map[string]bool{}
	for name := range platformCandidateFonts() {
		nameSet[name] = true
	}
	for fam := range globalFonts.installedFamilies {
		nameSet[fam] = true
	}
	options := make([]Font, 0, len(nameSet))
	for name := range nameSet {
		rec := globalFonts.resolveFaceLocked(name, false)
		displayName := ""
		if rec != nil {
			displayName = rec.Face.localizedDisplayName()
		}
		options = append(options, Font{
			Name:        name,
			DisplayName: displayName,
			Available:   rec != nil,
		})
	}
	sort.Slice(options, func(i, j int) bool {
		if options[i].Available != options[j].Available {
			return options[i].Available
		}
		return strings.ToLower(options[i].Name) < strings.ToLower(options[j].Name)
	})
	return options
}

func (s *fontCatalogState) styleMeasuredFaceLocked(fontName string, bold, italic bool) *measuredFace {
	key := fmt.Sprintf("%s\x00%v\x00%v", fontName, bold, italic)
	if cached, ok := s.measuredFaces[key]; ok {
		return cached
	}
	loaded := s.loadFontDataLocked(fontName)
	if loaded == nil {
		s.measuredFaces[key] = nil
		return nil
	}
	var allMetas []*fontFaceMeta
	allBlobs := append([][]byte{loaded.Data}, loaded.Variants...)
	for _, blob := range allBlobs {
		if metas, err := parseFontBytes(blob, true); err == nil {
			allMetas = append(allMetas, metas...)
		}
	}
	var regular *fontFaceMeta
	for _, m := range allMetas {
		if m.PostscriptName == loaded.PostscriptName && m.Font != nil {
			regular = m
			break
		}
	}
	if regular == nil && len(allMetas) > 0 {
		regular = allMetas[0]
	}
	chosen := regular
	if regular != nil && (bold || italic) {
		for _, m := range allMetas {
			if m.Font != nil && m.FamilyName == regular.FamilyName && (m.WeightClass >= 600) == bold && m.Italic == italic {
				chosen = m
				break
			}
		}
	}
	if chosen == nil || chosen.Font == nil || chosen.WinAscent+chosen.WinDescent <= 0 {
		s.measuredFaces[key] = nil
		return nil
	}
	mf := &measuredFace{
		face:    otfont.NewFace(chosen.Font),
		meta:    chosen,
		upem:    float64(chosen.Font.Upem()),
		ascent:  chosen.WinAscent,
		descent: chosen.WinDescent,
	}
	s.measuredFaces[key] = mf
	return mf
}

func (mf *measuredFace) shape(text string) shaping.Output {
	var shaper shaping.HarfbuzzShaper
	runes := []rune(text)
	return shaper.Shape(shaping.Input{
		Text:      runes,
		RunStart:  0,
		RunEnd:    len(runes),
		Direction: di.DirectionLTR,
		Face:      mf.face,
		Size:      fixed.I(int(mf.upem)),
	})
}

func measureStyleFont(st Style) *fontMeasure {
	globalFonts.mu.Lock()
	mf := globalFonts.styleMeasuredFaceLocked(st.FontName, st.Bold, st.Italic)
	globalFonts.mu.Unlock()
	if mf == nil || mf.ascent+mf.descent <= 0 {
		return nil
	}
	scale := st.FontSize / (mf.ascent + mf.descent)
	advance := func(m *measuredFace, text string, fontScale float64) float64 {
		if text == "" {
			return 0
		}
		out := m.shape(text)
		return (float64(out.Advance) / 64.0) * fontScale
	}
	fallbacks := map[string]func(string) float64{}
	return &fontMeasure{
		lineHeight: st.FontSize,
		ascent:     mf.ascent * scale,
		width: func(text string) float64 {
			runs := fontTextRuns(text, st.FontName, nil)
			total := 0.0
			for _, run := range runs {
				if run.FontName == st.FontName {
					total += advance(mf, run.Text, scale)
					continue
				}
				fn, ok := fallbacks[run.FontName]
				if !ok {
					globalFonts.mu.Lock()
					fb := globalFonts.styleMeasuredFaceLocked(run.FontName, st.Bold, st.Italic)
					globalFonts.mu.Unlock()
					if fb != nil && fb.ascent+fb.descent > 0 {
						fbScale := st.FontSize / (fb.ascent + fb.descent)
						fn = func(t string) float64 { return advance(fb, t, fbScale) }
					} else {
						fn = func(t string) float64 { return advance(mf, t, scale) }
					}
					fallbacks[run.FontName] = fn
				}
				total += fn(run.Text)
			}
			return total
		},
		ink: func(text string) (float64, float64, bool) {
			if text == "" {
				return 0, 0, false
			}
			out := mf.shape(text)
			top := math.Inf(-1)
			bottom := math.Inf(-1)
			for _, g := range out.Glyphs {
				// In typesetting/shaping, Height is negative (downward from YBearing).
				if g.Height >= 0 {
					continue
				}
				maxY := float64(g.YBearing) / 64.0
				minY := float64(g.YBearing+g.Height) / 64.0
				if maxY > top {
					top = maxY
				}
				if -minY > bottom {
					bottom = -minY
				}
			}
			if math.IsInf(top, -1) {
				return 0, 0, false
			}
			return top * scale, bottom * scale, true
		},
	}
}

type collectedFont struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

func collectFonts(names []string, directory string) ([]collectedFont, error) {
	if directory == "" {
		return nil, errors.New("E_FONT_DIR")
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		return nil, err
	}
	var fonts []collectedFont
	seen := map[string]bool{}
	globalFonts.mu.Lock()
	loadedList := make([]*resolvedFontData, len(names))
	for i, name := range names {
		loadedList[i] = globalFonts.loadFontDataLocked(name)
	}
	globalFonts.mu.Unlock()
	for i, name := range names {
		loaded := loadedList[i]
		if loaded == nil {
			return nil, fmt.Errorf("E_FONT_UNAVAILABLE:%s", name)
		}
		blobs := append([][]byte{loaded.Data}, loaded.Variants...)
		for _, data := range blobs {
			sum := sha256.Sum256(data)
			digest := hex.EncodeToString(sum[:])
			if seen[digest] {
				continue
			}
			seen[digest] = true
			target := filepath.Join(directory, digest+".ttf")
			f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
			if err != nil {
				if !os.IsExist(err) {
					return nil, err
				}
				existing, readErr := os.ReadFile(target)
				if readErr != nil {
					return nil, readErr
				}
				existSum := sha256.Sum256(existing)
				if hex.EncodeToString(existSum[:]) != digest {
					return nil, errors.New("E_FONT_CACHE")
				}
			} else {
				_, wErr := f.Write(data)
				sErr := f.Sync()
				cErr := f.Close()
				if wErr != nil {
					return nil, wErr
				}
				if sErr != nil {
					return nil, sErr
				}
				if cErr != nil {
					return nil, cErr
				}
			}
			fonts = append(fonts, collectedFont{Name: name, Path: target, SHA256: digest})
		}
	}
	return fonts, nil
}
