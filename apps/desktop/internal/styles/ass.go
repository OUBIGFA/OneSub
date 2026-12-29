package styles

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/segmenter"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

const (
	assPlayResX        = 384.0
	assPlayResY        = 288.0
	defaultBackOpacity = 50.0
)

var (
	hexColorRE   = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	rgbColorRE   = regexp.MustCompile(`(?i)^rgb\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*\)$`)
	rgbaColorRE  = regexp.MustCompile(`(?i)^rgba\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*,\s*(0(?:\.\d+)?|1(?:\.0+)?)\s*\)$`)
	assSectionRE = regexp.MustCompile(`^\s*\[.*\]\s*$`)
	assFormatRE  = regexp.MustCompile(`(?i)^\s*Format\s*:\s*(.*)$`)
	assStyleRE   = regexp.MustCompile(`(?i)^\s*Style\s*:`)
	assDialogRE  = regexp.MustCompile(`(?i)^\s*Dialogue\s*:`)
	assTokenRE   = regexp.MustCompile(`(\{[^}]*\}|\\[Nnh])`)
	assDrawRE    = regexp.MustCompile(`^\\p(\d+)\s*$`)
	assLeadingRE = regexp.MustCompile(`^(?:\{[^}]*\})*`)
	ass1aTagRE   = regexp.MustCompile(`^\\1a(?:&|$)`)
	assAlphaRE   = regexp.MustCompile(`^\\alpha(?:&|$)`)
)

var (
	noLineStart = map[string]bool{}
	noLineEnd   = map[string]bool{}
)

func init() {
	for _, r := range "，。、；：？！）》」』】〕〉’”…—·%),.;:?!]}" {
		noLineStart[string(r)] = true
	}
	for _, r := range "（《「『【〔〈‘“([{" {
		noLineEnd[string(r)] = true
	}
}

func defaultStyleBase() Style {
	return Style{
		FontName:     "Arial",
		FontSize:     24,
		PrimaryColor: "#FFFFFF",
		OutlineColor: "#000000",
		BackColor:    "#000000",
		BackOpacity:  50,
		BorderStyle:  1,
		Outline:      2,
		Shadow:       1,
		Alignment:    2,
		MarginL:      20,
		MarginR:      20,
		MarginV:      20,
	}
}

func platformDefaultFont() string {
	switch runtime.GOOS {
	case "windows":
		return "Microsoft YaHei"
	case "darwin":
		return "PingFang SC"
	default:
		return "Noto Sans CJK SC"
	}
}

func defaultCatalogStyle() Style {
	st := defaultStyleBase()
	st.FontName = platformDefaultFont()
	st.Shadow = 0
	st.BackOpacity = 0
	return st
}

func builtinStylePresets() []Preset {
	base := defaultStyleBase()
	bili := base
	bili.FontName = "Arial Unicode MS"
	bili.FontSize = 30
	bili.Bold = true
	bili.BorderStyle = 3
	bili.BackOpacity = 100
	bili.Outline = 3
	bili.Shadow = 0
	bili.HighlightColor = "#FFFF00"
	bili.HighlightTerms = []string{"SmartSub"}

	netflix := base
	netflix.FontName = "Courier New"
	netflix.FontSize = 22
	netflix.PrimaryColor = "#FFFF00"
	netflix.SecondLineColor = "#FFFFFF"
	netflix.Outline = 0.6
	netflix.Shadow = 1
	netflix.BackOpacity = 80
	netflix.MarginV = 24

	variety := base
	variety.FontName = "Arial Unicode MS"
	variety.FontSize = 32
	variety.Bold = true
	variety.Italic = true
	variety.PrimaryColor = "#FFFFFF"
	variety.OutlineColor = "#80205D"
	variety.Outline = 3.5
	variety.Shadow = 0
	variety.Glow = 3
	variety.GlowColor = "#F472B6"

	classic := base

	movie := base
	movie.FontName = "Georgia"
	movie.FontSize = 28
	movie.PrimaryColor = "#FFFFC8"
	movie.Shadow = 2
	movie.MarginL = 30
	movie.MarginR = 30
	movie.MarginV = 30

	youtube := base
	youtube.FontName = "Roboto"
	youtube.FontSize = 22
	youtube.BackOpacity = 80
	youtube.BorderStyle = 3
	youtube.Outline = 2
	youtube.Shadow = 0
	youtube.MarginV = 15

	blackBox := base
	blackBox.BackOpacity = 100
	blackBox.BorderStyle = 3
	blackBox.Outline = 3
	blackBox.Shadow = 0

	clean := base
	clean.FontName = "Helvetica Neue"
	clean.FontSize = 22
	clean.OutlineColor = "#333333"
	clean.Outline = 1
	clean.Shadow = 0
	clean.MarginV = 25

	boldImpact := base
	boldImpact.FontName = "Impact"
	boldImpact.FontSize = 26
	boldImpact.PrimaryColor = "#FFFF00"
	boldImpact.Bold = true
	boldImpact.Outline = 3
	boldImpact.Shadow = 2

	return []Preset{
		{ID: "bilibili_knowledge", Name: "B站知识区", Style: bili},
		{ID: "netflix_bilingual", Name: "Netflix 双语", Style: netflix},
		{ID: "variety_glow", Name: "综艺花字", Style: variety},
		{ID: "classic", Name: "经典白字黑边", Style: classic},
		{ID: "movie", Name: "电影字幕", Style: movie},
		{ID: "youtube", Name: "YouTube风格", Style: youtube},
		{ID: "black_box", Name: "黑底白字", Style: blackBox},
		{ID: "clean", Name: "清新简约", Style: clean},
		{ID: "bold_impact", Name: "醒目加粗", Style: boldImpact},
	}
}

type parsedColor struct {
	r, g, b int
	opacity float64
}

func parseSubtitleColor(value string) (parsedColor, bool) {
	if hexColorRE.MatchString(value) {
		rv, _ := strconv.ParseInt(value[1:3], 16, 32)
		gv, _ := strconv.ParseInt(value[3:5], 16, 32)
		bv, _ := strconv.ParseInt(value[5:7], 16, 32)
		return parsedColor{r: int(rv), g: int(gv), b: int(bv), opacity: 1}, true
	}
	if m := rgbColorRE.FindStringSubmatch(value); m != nil {
		rv, _ := strconv.Atoi(m[1])
		gv, _ := strconv.Atoi(m[2])
		bv, _ := strconv.Atoi(m[3])
		if rv <= 255 && gv <= 255 && bv <= 255 {
			return parsedColor{r: rv, g: gv, b: bv, opacity: 1}, true
		}
	}
	if m := rgbaColorRE.FindStringSubmatch(value); m != nil {
		rv, _ := strconv.Atoi(m[1])
		gv, _ := strconv.Atoi(m[2])
		bv, _ := strconv.Atoi(m[3])
		ov, _ := strconv.ParseFloat(m[4], 64)
		if rv <= 255 && gv <= 255 && bv <= 255 {
			return parsedColor{r: rv, g: gv, b: bv, opacity: ov}, true
		}
	}
	return parsedColor{}, false
}

func cssColorToAss(cssColor string, alpha float64) (string, error) {
	c, ok := parseSubtitleColor(cssColor)
	if !ok {
		return "", fmt.Errorf("Invalid subtitle color: %s", cssColor)
	}
	a := math.Max(0, math.Min(255, alpha))
	opacity := c.opacity * (1.0 - a/255.0)
	clampedAlpha := int(math.Round((1.0 - opacity) * 255.0))
	return fmt.Sprintf("&H%02X%02X%02X%02X", clampedAlpha, c.b, c.g, c.r), nil
}

func assPrimaryColorTags(color string) (string, error) {
	ass, err := cssColorToAss(color, 0)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`{\1c&H%s&\1a&H%s&}`, ass[4:], ass[2:4]), nil
}

func backOpacityToAssAlpha(backOpacity float64) float64 {
	op := backOpacity
	if math.IsNaN(op) || math.IsInf(op, 0) {
		op = defaultBackOpacity
	}
	op = math.Max(0, math.Min(100, op))
	return math.Round((1.0 - op/100.0) * 255.0)
}

func fmtNum(v float64) string {
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func fmtFixedTrim(v float64, decimals int) string {
	pow := math.Pow10(decimals)
	rounded := math.Round(v*pow) / pow
	if rounded == 0 {
		return "0"
	}
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

func buildAssStyleLine(style Style, name string) (string, error) {
	assAlpha := backOpacityToAssAlpha(style.BackOpacity)
	isBoxMode := style.BorderStyle == 3
	primaryColour, err := cssColorToAss(style.PrimaryColor, 0)
	if err != nil {
		return "", err
	}
	var outlineColour string
	if isBoxMode {
		outlineColour, err = cssColorToAss(style.BackColor, assAlpha)
	} else {
		outlineColour, err = cssColorToAss(style.OutlineColor, 0)
	}
	if err != nil {
		return "", err
	}
	backColour, err := cssColorToAss(style.BackColor, assAlpha)
	if err != nil {
		return "", err
	}
	effectiveOutline := style.Outline
	if isBoxMode && effectiveOutline < 1 {
		effectiveOutline = 1
	}
	effectiveShadow := style.Shadow
	if isBoxMode {
		effectiveShadow = 0
	}
	safeFontName := strings.TrimSpace(strings.NewReplacer(",", " ", "\r", " ", "\n", " ").Replace(style.FontName))
	boolStr := func(b bool) string {
		if b {
			return "-1"
		}
		return "0"
	}
	fields := []string{
		name,
		safeFontName,
		fmtNum(style.FontSize),
		primaryColour,
		"&H000000FF",
		outlineColour,
		backColour,
		boolStr(style.Bold),
		boolStr(style.Italic),
		boolStr(style.Underline),
		"0",
		"100",
		"100",
		"0",
		"0",
		strconv.Itoa(style.BorderStyle),
		fmtNum(effectiveOutline),
		fmtNum(effectiveShadow),
		strconv.Itoa(style.Alignment),
		fmtNum(style.MarginL),
		fmtNum(style.MarginR),
		fmtNum(style.MarginV),
		"1",
	}
	return "Style: " + strings.Join(fields, ","), nil
}

func mapAssOverrideTags(block string, transform func(string) string) string {
	var b strings.Builder
	start := 0
	depth := 0
	for i := 0; i <= len(block); i++ {
		var ch byte
		if i < len(block) {
			ch = block[i]
		}
		if i == len(block) || (ch == '\\' && depth == 0) {
			part := block[start:i]
			if strings.HasPrefix(part, `\`) {
				b.WriteString(transform(part))
			} else {
				b.WriteString(part)
			}
			start = i
		}
		if ch == '(' {
			depth++
		} else if ch == ')' && depth > 0 {
			depth--
		}
	}
	return b.String()
}

var assBlockRE = regexp.MustCompile(`\{([^}]*)\}`)

func mapAssOverrideBlocks(text string, transform func(string) string) string {
	return assBlockRE.ReplaceAllStringFunc(text, func(m string) string {
		body := m[1 : len(m)-1]
		updated := mapAssOverrideTags(body, transform)
		if updated == "" {
			return ""
		}
		return "{" + updated + "}"
	})
}

func subtitleGlowVal(st Style) float64 {
	if math.IsNaN(st.Glow) || math.IsInf(st.Glow, 0) {
		return 0
	}
	return math.Max(0, math.Min(10, st.Glow))
}

func assGlowTags(st Style) (string, error) {
	glow := subtitleGlowVal(st)
	if glow <= 0 {
		return "", nil
	}
	gc := st.GlowColor
	if gc == "" {
		gc = "#FFFFFF"
	}
	color, err := cssColorToAss(gc, 96)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`{\1a&HFF&\3c&H%s&\3a&H%s&\bord%s\blur%s\shad0}`, color[4:], color[2:4], fmtNum(st.Outline+glow), fmtNum(glow)), nil
}

func assGlowText(text string, st Style) (string, error) {
	tags, err := assGlowTags(st)
	if err != nil {
		return "", err
	}
	if tags == "" {
		return text, nil
	}
	inner := tags[1 : len(tags)-1]
	return tags + mapAssOverrideBlocks(text, func(tag string) string {
		if strings.HasPrefix(tag, `\r`) {
			return tag + inner
		}
		if ass1aTagRE.MatchString(tag) {
			return `\1a&HFF&`
		}
		if assAlphaRE.MatchString(tag) {
			return tag + `\1a&HFF&`
		}
		return tag
	}), nil
}

type textColorRun struct {
	text  string
	color string
}

func subtitleTextRuns(text string, st Style) []textColorRun {
	seen := map[string]bool{}
	var terms []string
	for _, t := range st.HighlightTerms {
		t = strings.TrimSpace(t)
		if t != "" && !seen[t] {
			seen[t] = true
			terms = append(terms, t)
		}
	}
	sort.Slice(terms, func(i, j int) bool { return len(terms[i]) > len(terms[j]) })
	norm := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(norm, "\n")
	var runs []textColorRun
	hlColor := st.HighlightColor
	if hlColor == "" {
		hlColor = "#FFFF00"
	}
	for idx, line := range lines {
		if idx > 0 {
			runs = append(runs, textColorRun{text: "\n", color: st.PrimaryColor})
		}
		base := st.PrimaryColor
		if idx > 0 && st.SecondLineColor != "" {
			base = st.SecondLineColor
		}
		offset := 0
		for offset < len(line) {
			start := len(line)
			match := ""
			for _, term := range terms {
				found := strings.Index(line[offset:], term)
				if found >= 0 && offset+found < start {
					start = offset + found
					match = term
				}
			}
			if start > offset {
				runs = append(runs, textColorRun{text: line[offset:start], color: base})
			}
			if match == "" {
				break
			}
			runs = append(runs, textColorRun{text: match, color: hlColor})
			offset = start + len(match)
		}
	}
	return runs
}

func escapeAssText(text string) string {
	s := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	s = strings.ReplaceAll(s, "{", "｛")
	s = strings.ReplaceAll(s, "}", "｝")
	return strings.ReplaceAll(s, "\n", `\N`)
}

func styledAssText(text string, st Style, breaks []int) (string, error) {
	styled := st.SecondLineColor != "" || len(st.HighlightTerms) > 0
	var runs []textColorRun
	if styled {
		runs = subtitleTextRuns(text, st)
	} else {
		runs = []textColorRun{{text: text, color: st.PrimaryColor}}
	}
	var b strings.Builder
	offset := 0
	next := 0
	for _, run := range runs {
		if styled {
			tag, err := assPrimaryColorTags(run.color)
			if err != nil {
				return "", err
			}
			b.WriteString(tag)
		}
		start := 0
		for next < len(breaks) && breaks[next] < offset+len(run.text) {
			index := breaks[next] - offset
			next++
			b.WriteString(escapeAssText(run.text[start:index]))
			b.WriteString(`\N`)
			start = index
		}
		offset += len(run.text)
		b.WriteString(escapeAssText(run.text[start:]))
	}
	return b.String(), nil
}

type fontMeasure struct {
	lineHeight float64
	ascent     float64
	width      func(string) float64
	ink        func(string) (top, bottom float64, ok bool)
}

func graphemeClusters(s string) []string {
	if s == "" {
		return nil
	}
	var seg segmenter.Segmenter
	_ = seg.InitWithString(s)
	iter := seg.GraphemeIterator()
	var out []string
	for iter.Next() {
		out = append(out, string(iter.Grapheme().Text))
	}
	return out
}

func isWideGrapheme(g string) bool {
	for _, r := range g {
		if unicode.Is(unicode.Ideographic, r) ||
			unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) ||
			unicode.Is(unicode.Hangul, r) ||
			(r >= 0x3000 && r <= 0x303f) ||
			(r >= 0xff01 && r <= 0xff60) {
			return true
		}
	}
	return false
}

func breakUnits(text string, measureWidth func(string) float64, maxWidth float64) []string {
	clusters := graphemeClusters(text)
	var units []string
	prev := ""
	for _, seg := range clusters {
		if len(units) > 0 && (seg == " " || noLineStart[seg] || noLineEnd[prev] ||
			(prev != " " && !isWideGrapheme(prev) && !isWideGrapheme(seg))) {
			units[len(units)-1] += seg
		} else {
			units = append(units, seg)
		}
		prev = seg
	}
	var out []string
	for _, unit := range units {
		if measureWidth(unit) <= maxWidth {
			out = append(out, unit)
		} else {
			out = append(out, graphemeClusters(unit)...)
		}
	}
	return out
}

func trimASCIISpaces(s string) string {
	return strings.Trim(s, " ")
}

func wrapSubtitleLine(text string, measure *fontMeasure, maxWidth float64) []string {
	if measure.width(trimASCIISpaces(text)) <= maxWidth {
		return []string{text}
	}
	measured := map[string]float64{}
	widthOf := func(val string) float64 {
		key := trimASCIISpaces(val)
		if w, ok := measured[key]; ok {
			return w
		}
		w := measure.width(key)
		measured[key] = w
		return w
	}
	units := breakUnits(text, widthOf, maxWidth)
	greedy := func(limit float64) []string {
		var lines []string
		current := ""
		for _, u := range units {
			if widthOf(current) > 0 && widthOf(current+u) > limit {
				lines = append(lines, current)
				current = u
			} else {
				current += u
			}
		}
		if current != "" {
			lines = append(lines, current)
		}
		return lines
	}
	count := len(greedy(maxWidth))
	low, high := 0.0, maxWidth
	for step := 0; step < 16; step++ {
		mid := (low + high) / 2.0
		if len(greedy(mid)) <= count {
			high = mid
		} else {
			low = mid
		}
	}
	return greedy(high)
}

type subtitleLine struct {
	text    string
	style   Style
	measure *fontMeasure
}

type laidOutPart struct {
	text    string
	lines   []subtitleLine
	wrapped bool
}

func layoutSubtitlePart(text string, st Style, measure *fontMeasure, maxWidth float64) (laidOutPart, error) {
	source := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), `\N`, "\n")
	var lines []subtitleLine
	var breaks []int
	if measure != nil {
		offset := 0
		for _, para := range strings.Split(source, "\n") {
			wrapped := wrapSubtitleLine(para, measure, maxWidth)
			for idx, line := range wrapped {
				if idx > 0 {
					breaks = append(breaks, offset)
				}
				lines = append(lines, subtitleLine{text: line, style: st, measure: measure})
				offset += len(line)
			}
			offset++
		}
	}
	styled, err := styledAssText(source, st, breaks)
	if err != nil {
		return laidOutPart{}, err
	}
	return laidOutPart{text: styled, lines: lines, wrapped: len(breaks) > 0}, nil
}

type styleCue struct {
	subtitle.Cue
	SecondaryText    string
	HasSecondaryText bool
}

type bilingualOptions struct {
	SecondaryStyle Style
	SecondaryFirst bool
}

func validateStyleCues(cues []subtitle.Cue) error {
	if len(cues) == 0 {
		return errors.New("E_NO_CUES")
	}
	for _, cue := range cues {
		if strings.TrimSpace(cue.Text) == "" || cue.StartMs < 0 || cue.EndMs <= cue.StartMs ||
			int64(math.Round(float64(cue.EndMs)/10.0)) <= int64(math.Round(float64(cue.StartMs)/10.0)) {
			return errors.New("E_INVALID_CUE")
		}
	}
	return nil
}

func formatAssTime(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3600000
	m := (ms % 3600000) / 60000
	s := (ms % 60000) / 1000
	cs := (ms % 1000) / 10
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

func overlappingCueIndices(cues []styleCue) map[int]bool {
	type entry struct {
		idx int
		cue styleCue
	}
	ordered := make([]entry, len(cues))
	for i, c := range cues {
		ordered[i] = entry{idx: i, cue: c}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].cue.StartMs < ordered[j].cue.StartMs
	})
	over := map[int]bool{}
	longestIdx := -1
	var longestEnd int64
	for _, item := range ordered {
		if longestIdx >= 0 && item.cue.StartMs < longestEnd {
			over[item.idx] = true
			over[longestIdx] = true
		}
		if longestIdx < 0 || item.cue.EndMs > longestEnd {
			longestIdx = item.idx
			longestEnd = item.cue.EndMs
		}
	}
	return over
}

type boxBand struct {
	line   int
	y1, y2 float64
}

func exactBoxEvents(text string, lines []subtitleLine, timing, position string, st Style, bilingual *bilingualOptions, horizontal float64) ([]string, error) {
	totalHeight := 0.0
	for _, ln := range lines {
		totalHeight += ln.measure.lineHeight
	}
	row := (st.Alignment - 1) / 3
	var top float64
	switch row {
	case 0:
		top = assPlayResY - st.MarginV - totalHeight
	case 1:
		top = (assPlayResY - totalHeight) / 2.0
	default:
		top = st.MarginV
	}
	var bands []boxBand
	for idx, ln := range lines {
		inkTop, inkBot, ok := ln.measure.ink(ln.text)
		if ln.style.BorderStyle == 3 && ok {
			baseline := top + ln.measure.ascent
			padding := math.Max(0, ln.style.Outline)
			band := boxBand{line: idx, y1: baseline - inkTop - padding, y2: baseline + inkBot + padding}
			if len(bands) > 0 {
				prev := &bands[len(bands)-1]
				if prev.line == idx-1 && prev.y2 > band.y1 {
					mid := (prev.y2 + band.y1) / 2.0
					prev.y2 = mid
					band.y1 = mid
				}
			}
			bands = append(bands, band)
		}
		top += ln.measure.lineHeight
	}
	if len(bands) == 0 {
		return nil, nil
	}
	styleOf := func(name string) Style {
		if name == "Secondary" && bilingual != nil {
			return bilingual.SecondaryStyle
		}
		return st
	}
	retag := func(source string, tagsFn func(Style) string) string {
		return mapAssOverrideBlocks(source, func(tag string) string {
			if strings.HasPrefix(tag, `\r`) {
				return tag + tagsFn(styleOf(strings.TrimSpace(tag[2:])))
			}
			return tag
		})
	}
	hidden := func(s Style) string {
		if s.BorderStyle == 3 {
			return `\1a&HFF&\shad0`
		}
		return `\alpha&HFF&\bord0\shad0`
	}
	hiddenTagged := mapAssOverrideBlocks(retag(text, hidden), func(tag string) string {
		if ass1aTagRE.MatchString(tag) {
			return `\1a&HFF&`
		}
		return tag
	})
	segments := strings.Split(hiddenTagged, `\N`)
	if len(segments) != len(lines) {
		return nil, nil
	}
	lineTags := func(segment, tags string) string {
		leading := assLeadingRE.FindString(segment)
		return leading + "{" + tags + "}" + segment[len(leading):]
	}
	borderStr := func(v float64) string {
		r := math.Round(v*1000.0) / 1000.0
		if r < 0.01 {
			r = 0.01
		}
		return fmtNum(r)
	}
	var events []string
	for layer, band := range bands {
		boxed := make([]string, len(segments))
		for idx, seg := range segments {
			s := lines[idx].style
			if idx == band.line {
				boxed[idx] = lineTags(seg, fmt.Sprintf(`\xbord%s\ybord%s`, borderStr(s.Outline*horizontal), borderStr(s.Outline)))
			} else {
				boxed[idx] = lineTags(seg, `\bord0`)
			}
		}
		clip := fmt.Sprintf("m 0 %.2f l %s %.2f %s %.2f 0 %.2f", band.y1, fmtNum(assPlayResX), band.y1, fmtNum(assPlayResX), band.y2, band.y2)
		events = append(events, fmt.Sprintf("Dialogue: %d,%s%s{\\q2%s\\clip(%s)}%s", layer, timing, position, hidden(st), clip, strings.Join(boxed, `\N`)))
	}
	textTags := func(s Style) string {
		if s.BorderStyle == 3 {
			return `\bord0\shad0`
		}
		return ""
	}
	shown := fmt.Sprintf(`{\q2%s}%s`, textTags(st), retag(text, textTags))
	glow, err := assGlowTags(st)
	if err != nil {
		return nil, err
	}
	if glow != "" {
		gt, err := assGlowText(text, st)
		if err != nil {
			return nil, err
		}
		events = append(events, fmt.Sprintf("Dialogue: %d,%s%s{\\q2}%s", len(events), timing, position, gt))
	}
	events = append(events, fmt.Sprintf("Dialogue: %d,%s%s%s", len(events), timing, position, shown))
	return events, nil
}

func buildAssDocument(cues []styleCue, st Style, bilingual *bilingualOptions, measure func(Style) *fontMeasure, frameAspect float64) (string, error) {
	defaultLine, err := buildAssStyleLine(st, "Default")
	if err != nil {
		return "", err
	}
	styleLines := []string{defaultLine}
	if bilingual != nil {
		secLine, err := buildAssStyleLine(bilingual.SecondaryStyle, "Secondary")
		if err != nil {
			return "", err
		}
		styleLines = append(styleLines, secLine)
	}
	header := fmt.Sprintf(`[Script Info]
ScriptType: v4.00+
Collisions: Normal
PlayResX: %s
PlayResY: %s
WrapStyle: 0
ScaledBorderAndShadow: yes

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
%s

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
`, fmtNum(assPlayResX), fmtNum(assPlayResY), strings.Join(styleLines, "\n"))

	var shown []styleCue
	for _, c := range cues {
		if c.EndMs > c.StartMs {
			shown = append(shown, c)
		}
	}
	anyBox := st.BorderStyle == 3 || (bilingual != nil && bilingual.SecondaryStyle.BorderStyle == 3)
	var overlapping map[int]bool
	if anyBox {
		overlapping = overlappingCueIndices(shown)
	}
	horizontal := 1.0
	if frameAspect > 0 && !math.IsNaN(frameAspect) && !math.IsInf(frameAspect, 0) {
		horizontal = (assPlayResX / assPlayResY) / frameAspect
	}
	marginWidth := assPlayResX - (st.MarginL + st.MarginR)
	maxWidthOf := func(part Style) float64 {
		var edge float64
		if part.BorderStyle == 3 {
			edge = math.Max(1, part.Outline) * math.Max(1, horizontal)
		} else {
			edge = part.Outline + part.Shadow + 2*subtitleGlowVal(part)
		}
		return math.Max(1, (marginWidth-2*edge)/horizontal)
	}
	var primaryMeasure, secondaryMeasure *fontMeasure
	if measure != nil {
		primaryMeasure = measure(st)
		if bilingual != nil {
			secondaryMeasure = measure(bilingual.SecondaryStyle)
		}
	}
	primaryWidth := maxWidthOf(st)
	secondaryWidth := primaryWidth
	if bilingual != nil {
		secondaryWidth = maxWidthOf(bilingual.SecondaryStyle)
	}
	var events []string
	for idx, cue := range shown {
		timing := fmt.Sprintf("%s,%s,Default,,0,0,0,,", formatAssTime(cue.StartMs), formatAssTime(cue.EndMs))
		primary, err := layoutSubtitlePart(cue.Text, st, primaryMeasure, primaryWidth)
		if err != nil {
			return "", err
		}
		var secondary *laidOutPart
		if bilingual != nil && cue.HasSecondaryText {
			sec, err := layoutSubtitlePart(cue.SecondaryText, bilingual.SecondaryStyle, secondaryMeasure, secondaryWidth)
			if err != nil {
				return "", err
			}
			secondary = &sec
		}
		var parts []laidOutPart
		var isPrimary []bool
		if secondary != nil {
			if bilingual.SecondaryFirst {
				parts = []laidOutPart{*secondary, primary}
				isPrimary = []bool{false, true}
			} else {
				parts = []laidOutPart{primary, *secondary}
				isPrimary = []bool{true, false}
			}
		} else {
			parts = []laidOutPart{primary}
			isPrimary = []bool{true}
		}
		partTexts := make([]string, len(parts))
		allHaveLines := true
		anyWrapped := false
		var allLines []subtitleLine
		for i, p := range parts {
			if len(p.lines) == 0 {
				allHaveLines = false
			}
			if p.wrapped {
				anyWrapped = true
			}
			allLines = append(allLines, p.lines...)
			prefix := ""
			if secondary != nil {
				if isPrimary[i] {
					prefix = `{\rDefault}`
				} else {
					prefix = `{\rSecondary}`
				}
			}
			partTexts[i] = prefix + p.text
		}
		text := strings.Join(partTexts, `\N`)
		if anyBox && !overlapping[idx] && allHaveLines {
			exact, err := exactBoxEvents(text, allLines, timing, "", st, bilingual, horizontal)
			if err != nil {
				return "", err
			}
			if len(exact) > 0 {
				events = append(events, exact...)
				continue
			}
		}
		prefix := ""
		if anyWrapped && allHaveLines {
			prefix = `{\q2}`
		}
		glow, err := assGlowTags(st)
		if err != nil {
			return "", err
		}
		if glow != "" {
			gt, err := assGlowText(text, st)
			if err != nil {
				return "", err
			}
			events = append(events, fmt.Sprintf("Dialogue: 0,%s%s%s", timing, prefix, gt))
			events = append(events, fmt.Sprintf("Dialogue: 1,%s%s%s", timing, prefix, text))
		} else {
			events = append(events, fmt.Sprintf("Dialogue: 0,%s%s%s", timing, prefix, text))
		}
	}
	return header + strings.Join(events, "\n") + "\n", nil
}

func resolveAssFonts(content, defaultFont string, report *fontFallbackReport) (string, []string, error) {
	fontOrder := []string{defaultFont}
	fontSeen := map[string]bool{defaultFont: true}
	addFont := func(name string) {
		if !fontSeen[name] {
			fontSeen[name] = true
			fontOrder = append(fontOrder, name)
		}
	}
	styleFonts := map[string]string{}
	var format []string
	section := ""
	lines := strings.Split(content, "\n")
	outLines := make([]string, len(lines))
	for li, line := range lines {
		if assSectionRE.MatchString(line) {
			section = strings.ToLower(strings.TrimSpace(line))
			format = nil
		}
		if m := assFormatRE.FindStringSubmatch(line); m != nil {
			parts := strings.Split(strings.ToLower(m[1]), ",")
			format = make([]string, len(parts))
			for i, p := range parts {
				format[i] = strings.TrimSpace(p)
			}
		}
		if (section == "[v4+ styles]" || section == "[v4 styles]") && assStyleRE.MatchString(line) {
			colon := strings.IndexByte(line, ':')
			vals := strings.Split(line[colon+1:], ",")
			nameIdx, fontIdx := -1, -1
			for i, f := range format {
				if f == "name" {
					nameIdx = i
				} else if f == "fontname" {
					fontIdx = i
				}
			}
			if nameIdx >= 0 && nameIdx < len(vals) && fontIdx >= 0 && fontIdx < len(vals) {
				sname := strings.TrimSpace(vals[nameIdx])
				fname := strings.TrimSpace(vals[fontIdx])
				if sname != "" && fname != "" {
					styleFonts[sname] = fname
				}
			}
		}
		if section != "[events]" || !assDialogRE.MatchString(line) {
			outLines[li] = line
			continue
		}
		textIdx, styleIdx := -1, -1
		for i, f := range format {
			if f == "text" {
				textIdx = i
			} else if f == "style" {
				styleIdx = i
			}
		}
		if textIdx < 0 || textIdx != len(format)-1 {
			return "", nil, errors.New("Unsupported ASS event format")
		}
		colon := strings.IndexByte(line, ':')
		start := colon + 1
		for i := 0; i < textIdx; i++ {
			comma := strings.IndexByte(line[start:], ',')
			if comma < 0 {
				return "", nil, errors.New("Invalid ASS dialogue")
			}
			start += comma + 1
		}
		eventFields := strings.Split(line[colon+1:start-1], ",")
		eventStyle := ""
		if styleIdx >= 0 && styleIdx < len(eventFields) {
			eventStyle = strings.TrimSpace(eventFields[styleIdx])
		}
		eventFont := defaultFont
		if f, ok := styleFonts[eventStyle]; ok {
			eventFont = f
		}
		activeFont := eventFont
		addFont(activeFont)
		drawing := false
		rawText := line[start:]
		var tb strings.Builder
		pos := 0
		locs := assTokenRE.FindAllStringIndex(rawText, -1)
		processPlain := func(tok string) {
			if drawing || tok == "" || tok == `\N` || tok == `\n` {
				tb.WriteString(tok)
				return
			}
			checkStr := tok
			if tok == `\h` {
				checkStr = "\u00a0"
			}
			runs := fontTextRuns(checkStr, activeFont, report)
			if len(runs) == 1 && runs[0].FontName == activeFont {
				tb.WriteString(tok)
				return
			}
			for _, run := range runs {
				addFont(run.FontName)
				if tok == `\h` {
					tb.WriteString(`{\fn` + run.FontName + `}` + tok)
				} else {
					tb.WriteString(`{\fn` + run.FontName + `}` + run.Text)
				}
			}
			tb.WriteString(`{\fn` + activeFont + `}`)
		}
		for _, loc := range locs {
			if loc[0] > pos {
				processPlain(rawText[pos:loc[0]])
			}
			tok := rawText[loc[0]:loc[1]]
			if strings.HasPrefix(tok, "{") {
				var resolveErr error
				updated := mapAssOverrideBlocks(tok, func(tag string) string {
					if strings.HasPrefix(tag, `\fn`) {
						name := strings.TrimSpace(tag[3:])
						if name == "" {
							activeFont = eventFont
						} else {
							resolved, err := resolveBurnFontName(name)
							if err != nil {
								resolveErr = err
								return tag
							}
							activeFont = resolved
						}
						addFont(activeFont)
						return `\fn` + activeFont
					}
					if strings.HasPrefix(tag, `\r`) {
						sname := strings.TrimSpace(tag[2:])
						if sname != "" {
							if sf, ok := styleFonts[sname]; ok {
								activeFont = sf
							} else {
								activeFont = eventFont
							}
						} else {
							activeFont = eventFont
						}
						addFont(activeFont)
						drawing = false
					}
					if dm := assDrawRE.FindStringSubmatch(tag); dm != nil {
						v, _ := strconv.Atoi(dm[1])
						drawing = v > 0
					}
					return tag
				})
				if resolveErr != nil {
					return "", nil, resolveErr
				}
				tb.WriteString(updated)
			} else {
				processPlain(tok)
			}
			pos = loc[1]
		}
		if pos < len(rawText) {
			processPlain(rawText[pos:])
		}
		outLines[li] = line[:start] + tb.String()
	}
	return strings.Join(outLines, "\n"), fontOrder, nil
}
