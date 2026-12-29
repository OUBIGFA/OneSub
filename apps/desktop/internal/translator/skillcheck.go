package translator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	unienc "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/width"
)

var (
	srtTimeRE           = regexp.MustCompile(`^(\d{2}):(\d{2}):(\d{2})[,.](\d{3})\s*-->\s*(\d{2}):(\d{2}):(\d{2})[,.](\d{3})$`)
	vttTimeRE           = regexp.MustCompile(`^(?:(\d{2,}):)?(\d{2}):(\d{2})\.(\d{3})\s*-->\s*(?:(\d{2,}):)?(\d{2}):(\d{2})\.(\d{3})(?:\s+.*)?$`)
	assTimeRE           = regexp.MustCompile(`^(\d+):(\d{2}):(\d{2})\.(\d{2})$`)
	vttHeaderRE         = regexp.MustCompile(`^WEBVTT(?:[ \t][^\n]*)?$`)
	blankSplitRE        = regexp.MustCompile(`\n[ \t\f\v\r]*\n`)
	assBreakRE          = regexp.MustCompile(`\\[Nn]`)
	htmlTagRE           = regexp.MustCompile(`</?([A-Za-z][\w-]*)(?:\.[^\s<>/]*)?(?:\s+[^<>]*?)?\s*/?>`)
	markupRE            = regexp.MustCompile(`</?([A-Za-z][\w-]*)(?:\.[^\s<>/]*)?(?:\s+[^<>]*?)?\s*/?>|<(?:(?:\d{2,}):)?\d{2}:\d{2}\.\d{3}>|\{\\[^}]*\}`)
	protectedMarkupRE   = regexp.MustCompile(`</?([A-Za-z][\w-]*)(?:\.[^\s<>/]*)?(?:\s+[^<>]*?)?\s*/?>|<(?:(?:\d{2,}):)?\d{2}:\d{2}\.\d{3}>|\{\\[^}]*\}|\\[NnHh]|&(?:#[0-9]+|#x[0-9A-Fa-f]+|[A-Za-z][A-Za-z0-9]*);`)
	bracketedOriginalRE = regexp.MustCompile(`\(([^()（）]*)\)|（([^()（）]*)）`)
	cjkLatinBoundaryRE  = regexp.MustCompile(`([㐀-䶿一-鿿豈-﫿぀-ヿ])([A-Za-z0-9])|([A-Za-z0-9])([㐀-䶿一-鿿豈-﫿぀-ヿ])`)
	slashAltCoreRE      = regexp.MustCompile(`[\x{4e00}-\x{9fa5}]+[a-zA-Z0-9]*\s*/\s*[a-zA-Z0-9]*[\x{4e00}-\x{9fa5}]+|[\x{4e00}-\x{9fa5}]+/[a-zA-Z0-9]+|[a-zA-Z0-9]+/[\x{4e00}-\x{9fa5}]+`)
)

const (
	skillDefaultMinDuration   = 0.833
	skillDefaultMaxDuration   = 7.0
	skillDefaultMaxLines      = 1
	skillDefaultMinSplitPiece = 1.0
	skillDefaultPauseGap      = 0.3
	skillFidelityMinSpanCost  = 6.0
	skillFidelityMinSpans     = 8
	skillFidelityPadFactor    = 1.6
	skillFidelityDropFactor   = 0.6
	skillFidelityMaxReports   = 12
	skillDisallowedTrailPunct = "。．.;；:：、,，！!"
	skillDanglingTrimChars    = " 。．,.;；：、，！？! "
)

var (
	skillInternalSegMarks = []string{"。", "；"}
	skillTailDanglingZH   = []string{
		"因为", "所以", "如果", "要是", "假如", "假若", "倘若", "虽然", "尽管", "哪怕", "即使",
		"但是", "但", "然而", "可是", "不过", "然后", "接着", "而且", "并且", "以及", "此外",
		"无论是", "无论", "不管", "不仅是", "不仅", "也就是说", "其实就是", "换句话说", "由于",
		"关于", "对于", "至于", "包括", "比如像", "就像", "比如", "类似于", "根据", "按照",
		"通过", "为了", "以便", "把", "让", "给", "被", "由", "向", "往", "朝", "从",
		"看看这个", "看看能不能", "看看能否", "去看看", "去看", "试试看", "来看看", "来看", "看看", "看",
		"试试", "准备去", "准备", "想要", "希望", "打算", "负责", "用来做", "用来进行", "用来",
		"试图", "开始", "尝试", "负责", "旨在", "意味着", "导致", "造成", "使得",
		"回到", "归到", "变成", "设成", "叫做", "弄成", "转成",
		"一种", "一条", "一份", "一段", "一位", "一个", "一些", "某种", "某位", "某个",
	}
	skillHeadParticlesZH = []string{
		"的", "地", "得", "之类", "等等", "一样", "一般", "似的", "左右", "上下", "前后",
	}
)

type skillLangProfile struct {
	TargetLanguage   string  `json:"target_language"`
	Counting         string  `json:"counting"`
	FinalPunctuation string  `json:"final_punctuation"`
	MaxCPS           float64 `json:"max_cps"`
	MaxWidth         float64 `json:"max_width"`
	Spacing          bool    `json:"spacing"`
	BanExclamation   bool    `json:"ban_exclamation"`
}

type skillCheckConfig struct {
	Lang           string
	ProfileCode    string
	MaxCPS         float64
	MaxWidth       float64
	Counting       string
	FinalPunct     bool
	BanExclamation bool
	Spacing        bool
	Strict         bool
	MinDuration    float64
	MaxDuration    float64
	MaxLines       int
	PauseGap       float64
	MinSplitPiece  float64
	MinSpanCost    float64
	MinSpans       int
	PadFactor      float64
	DropFactor     float64
	MaxReports     int
}

type skillBlock struct {
	Index       int
	HasIndex    bool
	Start       float64
	End         float64
	TimeLine    string
	Lines       []string
	CueID       string
	HasCueID    bool
	CueSettings string
	AssFields   map[string]string
	AssNonText  []string
}

func loadSkillLanguageProfiles(path string) (map[string]skillLangProfile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot load language configuration %s: %w", path, err)
	}
	var generic map[string]map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("cannot load language configuration %s: %w", path, err)
	}
	if _, ok := generic["default"]; !ok {
		return nil, errors.New("language configuration must be an object with a default profile")
	}
	required := []string{"target_language", "counting", "final_punctuation", "max_cps", "max_width"}
	profiles := make(map[string]skillLangProfile, len(generic))
	for code, item := range generic {
		if item == nil {
			return nil, fmt.Errorf("language profile %s is missing required fields", code)
		}
		for _, field := range required {
			if _, ok := item[field]; !ok {
				return nil, fmt.Errorf("language profile %s is missing required fields", code)
			}
		}
		counting, _ := item["counting"].(string)
		if counting != "cjk" && counting != "raw" {
			return nil, fmt.Errorf("language profile %s has unsupported counting mode", code)
		}
		finalPunct, _ := item["final_punctuation"].(string)
		if finalPunct != "none" && finalPunct != "standard" {
			return nil, fmt.Errorf("language profile %s has unsupported final punctuation mode", code)
		}
		targetLang, ok := item["target_language"].(string)
		if !ok || strings.TrimSpace(targetLang) == "" {
			return nil, fmt.Errorf("language profile %s needs a target_language name", code)
		}
		maxCPS, ok := item["max_cps"].(float64)
		if !ok || math.IsNaN(maxCPS) || math.IsInf(maxCPS, 0) || maxCPS <= 0 {
			return nil, fmt.Errorf("language profile %s needs a finite positive max_cps", code)
		}
		maxWidth, ok := item["max_width"].(float64)
		if !ok || math.IsNaN(maxWidth) || math.IsInf(maxWidth, 0) || maxWidth <= 0 {
			return nil, fmt.Errorf("language profile %s needs a finite positive max_width", code)
		}
		spacing := false
		if v, exists := item["spacing"]; exists {
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("language profile %s needs a boolean spacing", code)
			}
			spacing = b
		}
		banExcl := false
		if v, exists := item["ban_exclamation"]; exists {
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("language profile %s needs a boolean ban_exclamation", code)
			}
			banExcl = b
		}
		profiles[code] = skillLangProfile{
			TargetLanguage:   targetLang,
			Counting:         counting,
			FinalPunctuation: finalPunct,
			MaxCPS:           maxCPS,
			MaxWidth:         maxWidth,
			Spacing:          spacing,
			BanExclamation:   banExcl,
		}
	}
	return profiles, nil
}

func resolveSkillLanguageProfile(lang string, profiles map[string]skillLangProfile) (skillLangProfile, string) {
	normalized := strings.ReplaceAll(strings.ToLower(lang), "_", "-")
	if normalized == "" {
		normalized = "default"
	}
	if p, ok := profiles[normalized]; ok {
		return p, normalized
	}
	candidate := normalized
	switch normalized {
	case "zh-tw", "zh-hk", "zh-mo":
		candidate = "zh-hant"
	}
	for candidate != "" {
		if p, ok := profiles[candidate]; ok {
			return p, candidate
		}
		if idx := strings.LastIndex(candidate, "-"); idx >= 0 {
			candidate = candidate[:idx]
		} else {
			candidate = ""
		}
	}
	return profiles["default"], "default"
}

func normalizeSkillFormat(format string) (string, error) {
	switch strings.ToLower(strings.TrimPrefix(format, ".")) {
	case "srt":
		return "srt", nil
	case "vtt":
		return "vtt", nil
	case "ass", "ssa":
		return "ass", nil
	default:
		return "", fmt.Errorf("cannot detect format of %s — pass --format srt|vtt|ass", format)
	}
}

func decodeSkillBytes(raw []byte, name string, requireUTF8 bool) (string, error) {
	if requireUTF8 {
		if !utf8.Valid(raw) {
			return "", fmt.Errorf("%s must be UTF-8 (UTF-8 BOM is allowed)", name)
		}
		raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		return normalizeNewlines(string(raw)), nil
	}
	tryUTF8 := func() (string, bool) {
		if !utf8.Valid(raw) {
			return "", false
		}
		return string(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})), true
	}
	tryUTF16 := func(endian unienc.Endianness, bomPolicy unienc.BOMPolicy) (string, bool) {
		dec := unienc.UTF16(endian, bomPolicy).NewDecoder()
		out, err := dec.Bytes(raw)
		if err != nil {
			return "", false
		}
		return string(bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF})), true
	}
	tryGB18030 := func() (string, bool) {
		out, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw)
		if err != nil {
			return "", false
		}
		return string(out), true
	}
	if bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) {
		if s, ok := tryUTF16(unienc.LittleEndian, unienc.UseBOM); ok {
			return normalizeNewlines(s), nil
		}
	} else if bytes.HasPrefix(raw, []byte{0xFE, 0xFF}) {
		if s, ok := tryUTF16(unienc.BigEndian, unienc.UseBOM); ok {
			return normalizeNewlines(s), nil
		}
	} else if bytes.IndexByte(raw, 0) >= 0 {
		sample := raw
		if len(sample) > 4096 {
			sample = sample[:4096]
		}
		evenZero, oddZero := 0, 0
		for i, b := range sample {
			if b == 0 {
				if i%2 == 0 {
					evenZero++
				} else {
					oddZero++
				}
			}
		}
		first, second := unienc.LittleEndian, unienc.BigEndian
		if evenZero > oddZero {
			first, second = unienc.BigEndian, unienc.LittleEndian
		}
		if s, ok := tryUTF16(first, unienc.IgnoreBOM); ok {
			return normalizeNewlines(s), nil
		}
		if s, ok := tryUTF16(second, unienc.IgnoreBOM); ok {
			return normalizeNewlines(s), nil
		}
		if s, ok := tryUTF8(); ok {
			return normalizeNewlines(s), nil
		}
		if s, ok := tryGB18030(); ok {
			return normalizeNewlines(s), nil
		}
	} else {
		if s, ok := tryUTF8(); ok {
			return normalizeNewlines(s), nil
		}
		if s, ok := tryGB18030(); ok {
			return normalizeNewlines(s), nil
		}
		if s, ok := tryUTF16(unienc.LittleEndian, unienc.UseBOM); ok {
			return normalizeNewlines(s), nil
		}
	}
	return "", fmt.Errorf("cannot decode %s as utf-8/gb18030/utf-16", name)
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func validSkillClock(m, s string) bool {
	mi, err1 := strconv.Atoi(m)
	si, err2 := strconv.Atoi(s)
	return err1 == nil && err2 == nil && mi >= 0 && mi < 60 && si >= 0 && si < 60
}

func toSkillSeconds(h, m, s, frac string, fracUnit float64) float64 {
	hi := 0
	if h != "" {
		hi, _ = strconv.Atoi(h)
	}
	mi, _ := strconv.Atoi(m)
	si, _ := strconv.Atoi(s)
	fi, _ := strconv.Atoi(frac)
	return float64(hi)*3600 + float64(mi)*60 + float64(si) + float64(fi)/fracUnit
}

func fmtSkillTime(t float64) string {
	ms := int64(math.Round(t * 1000))
	h := ms / 3600000
	ms %= 3600000
	m := ms / 60000
	ms %= 60000
	s := ms / 1000
	ms %= 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}

func firstRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}

func isAllASCIIOrUnicodeDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func parseSkillSRT(text string) ([]skillBlock, []string) {
	var blocks []skillBlock
	var errs []string
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return blocks, errs
	}
	for _, chunk := range blankSplitRE.Split(trimmed, -1) {
		var lines []string
		for _, ln := range strings.Split(chunk, "\n") {
			if strings.TrimSpace(ln) != "" {
				lines = append(lines, ln)
			}
		}
		if len(lines) == 0 {
			continue
		}
		idxLine := ""
		hasIdxLine := false
		timePos := 0
		if srtTimeRE.MatchString(lines[0]) {
			errs = append(errs, fmt.Sprintf("SRT block is missing a sequential index near: %s", firstRunes(lines[0], 60)))
			timePos = 0
		} else if len(lines) > 1 && srtTimeRE.MatchString(lines[1]) {
			idxLine = strings.TrimSpace(lines[0])
			hasIdxLine = true
			timePos = 1
			if !isAllASCIIOrUnicodeDigits(idxLine) {
				errs = append(errs, fmt.Sprintf("invalid SRT index near: %s", firstRunes(lines[0], 60)))
			}
		} else {
			errs = append(errs, fmt.Sprintf("unparseable block near: %s", firstRunes(lines[0], 60)))
			continue
		}
		m := srtTimeRE.FindStringSubmatch(lines[timePos])
		if !validSkillClock(m[2], m[3]) {
			errs = append(errs, fmt.Sprintf("invalid SRT timestamp near: %s", firstRunes(lines[timePos], 60)))
		}
		if !validSkillClock(m[6], m[7]) {
			errs = append(errs, fmt.Sprintf("invalid SRT timestamp near: %s", firstRunes(lines[timePos], 60)))
		}
		for _, extra := range lines[timePos+1:] {
			if srtTimeRE.MatchString(extra) {
				errs = append(errs, "SRT block contains another timestamp; missing blank-line separator")
				break
			}
		}
		blk := skillBlock{
			Start:    toSkillSeconds(m[1], m[2], m[3], m[4], 1000.0),
			End:      toSkillSeconds(m[5], m[6], m[7], m[8], 1000.0),
			TimeLine: strings.TrimSpace(lines[timePos]),
			Lines:    append([]string{}, lines[timePos+1:]...),
		}
		if hasIdxLine && isAllASCIIOrUnicodeDigits(idxLine) {
			if val, err := strconv.Atoi(idxLine); err == nil {
				blk.Index = val
				blk.HasIndex = true
			}
		}
		blocks = append(blocks, blk)
	}
	return blocks, errs
}

func isSkillVTTStatic(line string) bool {
	return line == "STYLE" || line == "REGION" || line == "NOTE" ||
		strings.HasPrefix(line, "NOTE ") || strings.HasPrefix(line, "NOTE\t")
}

func parseSkillVTT(text string) ([]skillBlock, []string) {
	var blocks []skillBlock
	var errs []string
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		errs = append(errs, "file does not start with a valid WEBVTT header")
		return blocks, errs
	}
	chunks := blankSplitRE.Split(trimmed, -1)
	header := strings.TrimLeft(chunks[0], "\ufeff")
	firstHeaderLine := strings.SplitN(header, "\n", 2)[0]
	if !vttHeaderRE.MatchString(firstHeaderLine) || strings.Contains(header, "-->") {
		errs = append(errs, "file does not start with a valid WEBVTT header")
	} else {
		chunks = chunks[1:]
	}
	for _, chunk := range chunks {
		var lines []string
		for _, ln := range strings.Split(chunk, "\n") {
			if strings.TrimSpace(ln) != "" {
				lines = append(lines, ln)
			}
		}
		if len(lines) == 0 {
			continue
		}
		if isSkillVTTStatic(lines[0]) {
			if len(blocks) > 0 && (lines[0] == "STYLE" || lines[0] == "REGION") {
				errs = append(errs, "VTT STYLE/REGION blocks must precede the first cue")
			}
			continue
		}
		timePos := 1
		if strings.Contains(lines[0], "-->") {
			timePos = 0
		}
		if timePos >= len(lines) || !vttTimeRE.MatchString(lines[timePos]) {
			errs = append(errs, fmt.Sprintf("unparseable cue near: %s", firstRunes(lines[0], 60)))
			continue
		}
		loc := vttTimeRE.FindStringSubmatchIndex(lines[timePos])
		m := vttTimeRE.FindStringSubmatch(lines[timePos])
		if !validSkillClock(m[2], m[3]) {
			errs = append(errs, fmt.Sprintf("invalid VTT timestamp near: %s", firstRunes(lines[timePos], 60)))
		}
		if !validSkillClock(m[6], m[7]) {
			errs = append(errs, fmt.Sprintf("invalid VTT timestamp near: %s", firstRunes(lines[timePos], 60)))
		}
		settings := ""
		if end8 := loc[17]; end8 >= 0 && end8 < len(lines[timePos]) {
			settings = strings.TrimSpace(lines[timePos][end8:])
		}
		blk := skillBlock{
			Start:       toSkillSeconds(m[1], m[2], m[3], m[4], 1000.0),
			End:         toSkillSeconds(m[5], m[6], m[7], m[8], 1000.0),
			TimeLine:    strings.TrimSpace(lines[timePos]),
			Lines:       append([]string{}, lines[timePos+1:]...),
			CueSettings: settings,
		}
		if timePos == 1 {
			blk.CueID = strings.TrimSpace(lines[0])
			blk.HasCueID = true
		}
		blocks = append(blocks, blk)
	}
	return blocks, errs
}

func parseSkillASS(text string) ([]skillBlock, []string) {
	var blocks []skillBlock
	var errs []string
	var fields []string
	inEvents := false
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "[") {
			inEvents = strings.ToLower(line) == "[events]"
			continue
		}
		if !inEvents || line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "format:") {
			rest := strings.SplitN(line, ":", 2)[1]
			parts := strings.Split(rest, ",")
			fields = make([]string, len(parts))
			for i, f := range parts {
				fields[i] = strings.ToLower(strings.TrimSpace(f))
			}
			continue
		}
		if !strings.HasPrefix(lower, "dialogue:") {
			continue
		}
		startIdx, endIdx, textIdx := -1, -1, -1
		unique := make(map[string]bool, len(fields))
		for i, f := range fields {
			unique[f] = true
			switch f {
			case "start":
				startIdx = i
			case "end":
				endIdx = i
			case "text":
				textIdx = i
			}
		}
		if len(fields) == 0 || startIdx < 0 || endIdx < 0 || textIdx < 0 || fields[len(fields)-1] != "text" || len(unique) != len(fields) {
			errs = append(errs, fmt.Sprintf("Dialogue line before a usable Format line (unique fields, Text last): %s", firstRunes(line, 60)))
			continue
		}
		payload := strings.SplitN(line, ":", 2)[1]
		parts := strings.SplitN(payload, ",", len(fields))
		if len(parts) < len(fields) {
			errs = append(errs, fmt.Sprintf("Dialogue line with too few fields: %s", firstRunes(line, 60)))
			continue
		}
		ms := assTimeRE.FindStringSubmatch(strings.TrimSpace(parts[startIdx]))
		me := assTimeRE.FindStringSubmatch(strings.TrimSpace(parts[endIdx]))
		if ms == nil || me == nil {
			errs = append(errs, fmt.Sprintf("bad ASS timestamp in: %s", firstRunes(line, 60)))
			continue
		}
		if !validSkillClock(ms[2], ms[3]) {
			errs = append(errs, fmt.Sprintf("invalid ASS timestamp in: %s", firstRunes(line, 60)))
		}
		if !validSkillClock(me[2], me[3]) {
			errs = append(errs, fmt.Sprintf("invalid ASS timestamp in: %s", firstRunes(line, 60)))
		}
		start := toSkillSeconds(ms[1], ms[2], ms[3], ms[4], 100.0)
		end := toSkillSeconds(me[1], me[2], me[3], me[4], 100.0)
		textField := parts[textIdx]
		assFields := make(map[string]string, len(fields))
		assNonText := make([]string, 0, len(fields)-1)
		for i, f := range fields {
			assFields[f] = parts[i]
			if f != "text" {
				assNonText = append(assNonText, parts[i])
			}
		}
		blocks = append(blocks, skillBlock{
			Start:      start,
			End:        end,
			TimeLine:   fmt.Sprintf("%s --> %s", strings.TrimSpace(parts[startIdx]), strings.TrimSpace(parts[endIdx])),
			Lines:      assBreakRE.Split(textField, -1),
			AssFields:  assFields,
			AssNonText: assNonText,
		})
	}
	if len(blocks) == 0 && len(errs) == 0 {
		errs = append(errs, "no Dialogue lines found in the [Events] section")
	}
	return blocks, errs
}

func parseSkillByFormat(fmtName, text string) ([]skillBlock, []string) {
	switch fmtName {
	case "srt":
		return parseSkillSRT(text)
	case "vtt":
		return parseSkillVTT(text)
	case "ass":
		return parseSkillASS(text)
	default:
		return nil, []string{"unsupported format: " + fmtName}
	}
}

func protectedMarkupSequence(text string) []string {
	return protectedMarkupRE.FindAllString(text, -1)
}

func protectedMarkupSignature(text string) map[string]int {
	sig := map[string]int{}
	for _, tok := range protectedMarkupSequence(text) {
		sig[tok]++
	}
	return sig
}

func skillBlockMarkup(b skillBlock) []string {
	if b.AssFields != nil {
		if text, ok := b.AssFields["text"]; ok {
			return protectedMarkupSequence(text)
		}
	}
	return protectedMarkupSequence(strings.Join(b.Lines, "\n"))
}

func skillMarkupErrors(text string) []string {
	var stack []string
	matches := htmlTagRE.FindAllStringSubmatch(text, -1)
	for _, m := range matches {
		tag := m[0]
		name := strings.ToLower(m[1])
		switch name {
		case "b", "i", "u", "s", "font", "ruby", "rt":
		default:
			continue
		}
		if strings.HasSuffix(tag, "/>") {
			continue
		}
		if (name == "ruby" || name == "rt") && len(stack) > 0 && stack[len(stack)-1] == "rt" {
			stack = stack[:len(stack)-1]
			if strings.HasPrefix(tag, "</rt") {
				continue
			}
		}
		if strings.HasPrefix(tag, "</") {
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return []string{fmt.Sprintf("unbalanced or crossed subtitle markup near %s", tag)}
			}
			stack = stack[:len(stack)-1]
		} else {
			stack = append(stack, name)
		}
	}
	if len(stack) > 0 {
		return []string{fmt.Sprintf("unclosed subtitle markup: %s", strings.Join(stack, ", "))}
	}
	return nil
}

type optionalLine struct {
	present bool
	value   string
}

func skillVTTStructure(text string, keepCuePositions bool) (string, []optionalLine) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", nil
	}
	chunks := blankSplitRE.Split(trimmed, -1)
	header := strings.TrimSpace(chunks[0])
	var static []optionalLine
	for _, chunk := range chunks[1:] {
		var lines []string
		for _, ln := range strings.Split(chunk, "\n") {
			if strings.TrimSpace(ln) != "" {
				lines = append(lines, ln)
			}
		}
		if len(lines) > 0 && isSkillVTTStatic(lines[0]) {
			static = append(static, optionalLine{present: true, value: strings.TrimSpace(chunk)})
		} else if len(lines) > 0 && keepCuePositions {
			static = append(static, optionalLine{present: false})
		}
	}
	return header, static
}

func skillASSStructure(text string) []optionalLine {
	var static []optionalLine
	inEvents := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inEvents = strings.ToLower(trimmed) == "[events]"
		}
		if trimmed != "" {
			if inEvents && strings.HasPrefix(strings.ToLower(strings.TrimLeft(line, " \t")), "dialogue:") {
				static = append(static, optionalLine{present: false})
			} else {
				static = append(static, optionalLine{present: true, value: line})
			}
		}
	}
	return static
}

func optionalLinesEqual(a, b []optionalLine) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func stringMapsEqual(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

type indexedBlock struct {
	idx   int
	block skillBlock
}

func overlappingSourceBlocks(sourceBlocks []skillBlock, output skillBlock) []indexedBlock {
	ordered := make([]indexedBlock, len(sourceBlocks))
	for i, b := range sourceBlocks {
		ordered[i] = indexedBlock{idx: i, block: b}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].block.Start < ordered[j].block.Start
	})
	var out []indexedBlock
	for _, item := range ordered {
		if math.Min(item.block.End, output.End)-math.Max(item.block.Start, output.Start) > 1e-6 {
			out = append(out, item)
		}
	}
	return out
}

type timeInterval struct {
	start, end float64
}

func mergeSkillIntervals(intervals []timeInterval, joinGap float64) []timeInterval {
	sorted := append([]timeInterval{}, intervals...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].start != sorted[j].start {
			return sorted[i].start < sorted[j].start
		}
		return sorted[i].end < sorted[j].end
	})
	var merged []timeInterval
	for _, iv := range sorted {
		if iv.end <= iv.start {
			continue
		}
		if len(merged) > 0 && (iv.start <= merged[len(merged)-1].end || iv.start-merged[len(merged)-1].end < joinGap) {
			if iv.end > merged[len(merged)-1].end {
				merged[len(merged)-1].end = iv.end
			}
		} else {
			merged = append(merged, iv)
		}
	}
	return merged
}

func uncoveredSkillIntervals(sourceIntervals, outputIntervals []timeInterval, tolerance float64) []timeInterval {
	var missing []timeInterval
	index := 0
	for _, src := range sourceIntervals {
		cursor := src.start
		for index < len(outputIntervals) && outputIntervals[index].end <= src.start {
			index++
		}
		for _, out := range outputIntervals[index:] {
			if out.start >= src.end {
				break
			}
			if out.start > cursor+tolerance {
				missing = append(missing, timeInterval{start: cursor, end: math.Min(out.start, src.end)})
			}
			if out.end > cursor {
				cursor = out.end
			}
			if cursor >= src.end-tolerance {
				break
			}
		}
		if cursor < src.end-tolerance {
			missing = append(missing, timeInterval{start: cursor, end: src.end})
		}
	}
	return missing
}

func compareSkillStructure(sourceText, outputText, fmtName string, sourceBlocks, outputBlocks []skillBlock, strict bool) []string {
	var errs []string
	switch fmtName {
	case "vtt":
		srcHeader, srcStatic := skillVTTStructure(sourceText, strict)
		outHeader, outStatic := skillVTTStructure(outputText, strict)
		if srcHeader != outHeader {
			errs = append(errs, "VTT header metadata changed")
		}
		if !optionalLinesEqual(srcStatic, outStatic) {
			errs = append(errs, "VTT NOTE/STYLE/REGION structure changed")
		}
		srcIDs := map[string]bool{}
		var srcIDCount int
		for _, b := range sourceBlocks {
			if b.HasCueID && b.CueID != "" {
				srcIDs[b.CueID] = true
				srcIDCount++
			}
		}
		outIDSeen := map[string]bool{}
		var outIDs []string
		for _, b := range outputBlocks {
			if b.HasCueID && b.CueID != "" {
				outIDs = append(outIDs, b.CueID)
			}
		}
		srcSettings := map[string]bool{}
		for _, b := range sourceBlocks {
			if b.CueSettings != "" {
				srcSettings[b.CueSettings] = true
			}
		}
		var outSettings []string
		for _, b := range outputBlocks {
			if b.CueSettings != "" {
				outSettings = append(outSettings, b.CueSettings)
			}
		}
		if srcIDCount > 0 && len(outIDs) == 0 {
			errs = append(errs, "VTT cue identifiers were removed")
		}
		dupID := false
		unknownID := false
		for _, id := range outIDs {
			if outIDSeen[id] {
				dupID = true
			}
			outIDSeen[id] = true
			if !srcIDs[id] {
				unknownID = true
			}
		}
		if dupID {
			errs = append(errs, "VTT cue identifier is duplicated")
		}
		if unknownID {
			errs = append(errs, "VTT cue identifier changed")
		}
		if len(srcSettings) > 0 && len(outSettings) == 0 {
			errs = append(errs, "VTT cue settings were removed")
		}
		for _, setting := range outSettings {
			if !srcSettings[setting] {
				errs = append(errs, "VTT cue settings changed")
				break
			}
		}
		identifiedSources := map[int]bool{}
		for position, output := range outputBlocks {
			covered := overlappingSourceBlocks(sourceBlocks, output)
			if len(covered) == 0 {
				continue
			}
			first := covered[0]
			expectedHasID := false
			expectedID := ""
			if !identifiedSources[first.idx] && first.block.HasCueID {
				expectedHasID = true
				expectedID = first.block.CueID
			}
			identifiedSources[first.idx] = true
			if output.HasCueID != expectedHasID || output.CueID != expectedID {
				errs = append(errs, fmt.Sprintf("VTT cue #%d identifier does not match the first covered source cue", position+1))
			}
			if output.CueSettings != first.block.CueSettings {
				errs = append(errs, fmt.Sprintf("VTT cue #%d settings do not match the first covered source cue", position+1))
			}
		}
	case "ass":
		if !optionalLinesEqual(skillASSStructure(sourceText), skillASSStructure(outputText)) {
			errs = append(errs, "ASS non-Dialogue structure changed")
		}
		if len(sourceBlocks) != len(outputBlocks) {
			errs = append(errs, "ASS Text-only translation cannot merge or drop events with non-Text fields")
		}
		limit := len(sourceBlocks)
		if len(outputBlocks) < limit {
			limit = len(outputBlocks)
		}
		for i := 0; i < limit; i++ {
			if !stringSlicesEqual(sourceBlocks[i].AssNonText, outputBlocks[i].AssNonText) {
				errs = append(errs, fmt.Sprintf("ASS event #%d non-Text fields changed", i+1))
			}
		}
	}

	if !stringMapsEqual(protectedMarkupSignature(sourceText), protectedMarkupSignature(outputText)) {
		errs = append(errs, "protected subtitle markup changed")
	}
	if strict || fmtName == "ass" {
		limit := len(sourceBlocks)
		if len(outputBlocks) < limit {
			limit = len(outputBlocks)
		}
		for i := 0; i < limit; i++ {
			if !stringSlicesEqual(skillBlockMarkup(sourceBlocks[i]), skillBlockMarkup(outputBlocks[i])) {
				errs = append(errs, fmt.Sprintf("block #%d ordered protected markup changed", i+1))
			}
		}
	}
	if strict {
		if len(sourceBlocks) != len(outputBlocks) {
			errs = append(errs, "strict mode requires the source and output block counts to match")
		} else {
			for i := range sourceBlocks {
				src, out := sourceBlocks[i], outputBlocks[i]
				if src.TimeLine != out.TimeLine {
					errs = append(errs, fmt.Sprintf("strict block #%d changed its timestamp line", i+1))
				}
				if fmtName == "srt" && (src.HasIndex != out.HasIndex || src.Index != out.Index) {
					errs = append(errs, fmt.Sprintf("strict block #%d changed its index", i+1))
				}
				if fmtName == "vtt" && (src.HasCueID != out.HasCueID || src.CueID != out.CueID || src.CueSettings != out.CueSettings) {
					errs = append(errs, fmt.Sprintf("strict VTT cue #%d changed its identifier or settings", i+1))
				}
				if fmtName == "ass" && !stringSlicesEqual(src.AssNonText, out.AssNonText) {
					errs = append(errs, fmt.Sprintf("strict ASS event #%d changed a non-Text field", i+1))
				}
			}
		}
	}
	return errs
}

func skillVisibleText(text string) string {
	stripped := markupRE.ReplaceAllString(text, "")
	unescaped := html.UnescapeString(stripped)
	unescaped = strings.ReplaceAll(unescaped, `\h`, " ")
	return strings.ReplaceAll(unescaped, `\H`, " ")
}

func isLatinOnlyOriginal(inner string) bool {
	for _, r := range inner {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			return false
		}
	}
	return true
}

func stripSkillBracketedOriginals(text string) string {
	for {
		stripped := bracketedOriginalRE.ReplaceAllStringFunc(text, func(m string) string {
			sub := bracketedOriginalRE.FindStringSubmatch(m)
			inner := sub[1]
			if inner == "" {
				inner = sub[2]
			}
			if isLatinOnlyOriginal(inner) {
				return ""
			}
			return m
		})
		if stripped == text {
			return stripped
		}
		text = stripped
	}
}

func skillDisplayWidth(text, counting string) float64 {
	cleaned := stripSkillBracketedOriginals(skillVisibleText(text))
	if counting == "raw" {
		return float64(len([]rune(strings.TrimSpace(cleaned))))
	}
	total := 0.0
	for _, r := range cleaned {
		if unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.Is(unicode.Z, r) || unicode.Is(unicode.C, r) {
			continue
		}
		k := width.LookupRune(r).Kind()
		if k == width.EastAsianWide || k == width.EastAsianFullwidth {
			total += 1.0
		} else {
			total += 0.5
		}
	}
	return total
}

func skillBlockText(b skillBlock) string {
	return strings.TrimSpace(strings.Join(b.Lines, " "))
}

func skillTextVolume(text string) float64 {
	return skillDisplayWidth(text, "cjk")
}

func findSlashAlternative(plain string) string {
	locs := slashAltCoreRE.FindAllStringIndex(plain, -1)
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		if start > 0 {
			prev, _ := utf8.DecodeLastRuneInString(plain[:start])
			if prev == ':' || prev == '/' {
				continue
			}
		}
		if end < len(plain) {
			next, _ := utf8.DecodeRuneInString(plain[end:])
			if next == '/' {
				continue
			}
		}
		return strings.TrimSpace(plain[start:end])
	}
	return ""
}

type spanCost struct {
	cost  float64
	first string
}

type fidelityRatio struct {
	ratio   float64
	spanIdx int
	srcCost float64
	outCost float64
}

type fidelityFlag struct {
	severity float64
	spanIdx  int
	ratio    float64
	outCost  float64
	srcCost  float64
	kind     string
}

func skillLengthFidelity(segs []timeInterval, srcBlocks []skillBlock, spanCosts []spanCost, cfg skillCheckConfig) ([]string, []string) {
	var warnings, notes []string
	var ratios []fidelityRatio
	for j, seg := range segs {
		srcCost := 0.0
		for _, b := range srcBlocks {
			if b.Start >= seg.start-1e-6 && b.End <= seg.end+1e-6 {
				srcCost += skillTextVolume(skillBlockText(b))
			}
		}
		sc := spanCosts[j]
		if srcCost >= cfg.MinSpanCost && sc.cost > 0 {
			ratios = append(ratios, fidelityRatio{
				ratio:   sc.cost / srcCost,
				spanIdx: j,
				srcCost: srcCost,
				outCost: sc.cost,
			})
		}
	}
	if len(ratios) < cfg.MinSpans {
		return warnings, notes
	}
	vals := make([]float64, len(ratios))
	for i, r := range ratios {
		vals[i] = r.ratio
	}
	sort.Float64s(vals)
	var median float64
	mid := len(vals) / 2
	if len(vals)%2 == 1 {
		median = vals[mid]
	} else {
		median = (vals[mid-1] + vals[mid]) / 2.0
	}
	notes = append(notes, fmt.Sprintf("length fidelity: median %.2f output chars per source char, over %d speech spans", median, len(ratios)))
	padAt, dropAt := median*cfg.PadFactor, median*cfg.DropFactor
	var flagged []fidelityFlag
	for _, r := range ratios {
		if r.ratio > padAt {
			flagged = append(flagged, fidelityFlag{
				severity: r.ratio / median,
				spanIdx:  r.spanIdx,
				ratio:    r.ratio,
				outCost:  r.outCost,
				srcCost:  r.srcCost,
				kind:     "pad",
			})
		} else if r.ratio < dropAt {
			flagged = append(flagged, fidelityFlag{
				severity: median / r.ratio,
				spanIdx:  r.spanIdx,
				ratio:    r.ratio,
				outCost:  r.outCost,
				srcCost:  r.srcCost,
				kind:     "drop",
			})
		}
	}
	sort.Slice(flagged, func(i, j int) bool {
		if flagged[i].severity != flagged[j].severity {
			return flagged[i].severity > flagged[j].severity
		}
		if flagged[i].spanIdx != flagged[j].spanIdx {
			return flagged[i].spanIdx > flagged[j].spanIdx
		}
		return flagged[i].ratio > flagged[j].ratio
	})
	limit := cfg.MaxReports
	if len(flagged) < limit {
		limit = len(flagged)
	}
	for _, fl := range flagged[:limit] {
		span := fmt.Sprintf("%s --> %s", fmtSkillTime(segs[fl.spanIdx].start), fmtSkillTime(segs[fl.spanIdx].end))
		first := spanCosts[fl.spanIdx].first
		if fl.kind == "pad" {
			warnings = append(warnings, fmt.Sprintf(
				"speech span %s: %.0f output chars for %.0f source chars (%.1fx the file's %.2f norm) — check for padding the audio never had — %s",
				span, fl.outCost, fl.srcCost, fl.ratio/median, median, first,
			))
		} else {
			warnings = append(warnings, fmt.Sprintf(
				"speech span %s: only %.0f output chars for %.0f source chars (%.0f%% of the file's %.2f norm) — check for dropped payload — %s",
				span, fl.outCost, fl.srcCost, 100.0*fl.ratio/median, median, first,
			))
		}
	}
	return warnings, notes
}

func runSkillCheck(outBytes, srcBytes []byte, outName, srcName, fmtName, srcFmt string, cfg skillCheckConfig) ([]skillBlock, []string, []string, []string) {
	var errs, warnings, notes []string
	outText, err := decodeSkillBytes(outBytes, outName, true)
	if err != nil {
		return nil, []string{err.Error()}, warnings, notes
	}
	blocks, parseErrs := parseSkillByFormat(fmtName, outText)
	errs = append(errs, parseErrs...)
	if len(blocks) == 0 {
		errs = append(errs, fmt.Sprintf("no subtitle blocks found in %s", outName))
		return blocks, errs, warnings, notes
	}

	chronological := make([]indexedBlock, len(blocks))
	for i, b := range blocks {
		chronological[i] = indexedBlock{idx: i + 1, block: b}
	}
	sort.SliceStable(chronological, func(i, j int) bool {
		return chronological[i].block.Start < chronological[j].block.Start
	})
	latestEnd := -1.0
	for _, item := range chronological {
		if item.block.Start < latestEnd-1e-6 {
			msg := fmt.Sprintf("#%d %s: overlaps an earlier block", item.idx, item.block.TimeLine)
			if fmtName == "ass" {
				warnings = append(warnings, msg+" — fine for layered signs/dialogue")
			} else {
				errs = append(errs, msg)
			}
		}
		if item.block.End > latestEnd {
			latestEnd = item.block.End
		}
	}

	for i, b := range blocks {
		pos := fmt.Sprintf("#%d %s", i+1, b.TimeLine)
		if fmtName == "srt" && (!b.HasIndex || b.Index != i+1) {
			idxStr := "None"
			if b.HasIndex {
				idxStr = strconv.Itoa(b.Index)
			}
			errs = append(errs, fmt.Sprintf("%s: index is %s, expected %d", pos, idxStr, i+1))
		}
		if fmtName != "ass" && i > 0 && b.Start < blocks[i-1].Start-1e-6 {
			errs = append(errs, fmt.Sprintf("%s: block is out of chronological order", pos))
		}
		text := skillBlockText(b)
		for _, mErr := range skillMarkupErrors(text) {
			errs = append(errs, fmt.Sprintf("%s: %s", pos, mErr))
		}
		if strings.TrimSpace(skillVisibleText(text)) == "" {
			errs = append(errs, fmt.Sprintf("%s: empty subtitle text", pos))
			continue
		}
		if b.End <= b.Start {
			errs = append(errs, fmt.Sprintf("%s: end time is not after start time", pos))
		}
		dur := math.Max(b.End-b.Start, 1e-6)
		w := skillDisplayWidth(text, cfg.Counting)
		cps := w / dur
		preview := firstRunes(text, 30)
		if dur < cfg.MinDuration {
			warnings = append(warnings, fmt.Sprintf("%s: only %.2fs on screen — %s", pos, dur, preview))
		}
		if dur > cfg.MaxDuration {
			warnings = append(warnings, fmt.Sprintf("%s: %.1fs on screen, longer than %.1fs", pos, dur, cfg.MaxDuration))
		}
		if cps > cfg.MaxCPS {
			warnings = append(warnings, fmt.Sprintf("%s: %.1f chars/s (limit %.1f for lang=%s), %.0f chars in %.2fs — %s", pos, cps, cfg.MaxCPS, cfg.Lang, w, dur, preview))
			if dur <= 2.5 && w >= 10.0 {
				warnings = append(warnings, fmt.Sprintf("%s: short-duration overload (%.2fs carries %.0f chars, %.1f chars/s) — high risk of unreadable flash or collapsed/shifted timeline; verify audio alignment — %s", pos, dur, w, cps, preview))
			}
		}
		lineWidth := 0.0
		for _, ln := range b.Lines {
			if lw := skillDisplayWidth(ln, cfg.Counting); lw > lineWidth {
				lineWidth = lw
			}
		}
		if lineWidth > cfg.MaxWidth {
			warnings = append(warnings, fmt.Sprintf("%s: line spans %.0f chars — beyond the one-glance comfort zone (%.0f for lang=%s); split at a thought-unit boundary or condense — %s", pos, lineWidth, cfg.MaxWidth, cfg.Lang, preview))
		}
		if len(b.Lines) > cfg.MaxLines {
			warnings = append(warnings, fmt.Sprintf("%s: %d lines — a block is one line; condense the text instead of wrapping it", pos, len(b.Lines)))
		}
		if cfg.FinalPunct {
			for _, ln := range b.Lines {
				stripped := strings.TrimRightFunc(skillVisibleText(ln), unicode.IsSpace)
				if stripped != "" {
					last, _ := utf8.DecodeLastRuneInString(stripped)
					if strings.ContainsRune(skillDisallowedTrailPunct, last) {
						warnings = append(warnings, fmt.Sprintf("%s: line ends with '%c'", pos, last))
					}
				}
			}
		}
		if cfg.BanExclamation {
			for _, ln := range b.Lines {
				plain := strings.TrimSpace(markupRE.ReplaceAllString(ln, ""))
				if plain == "" {
					continue
				}
				if strings.Contains(plain, "！") || strings.Contains(plain, "!") {
					warnings = append(warnings, fmt.Sprintf("%s: contains exclamation mark ('！'/'!') — forbidden in subtitles; rewrite or remove", pos))
				}
			}
		}
		profileCode := cfg.ProfileCode
		if profileCode == "" {
			profileCode = cfg.Lang
		}
		if profileCode == "zh" || profileCode == "zh-hant" {
			for _, ln := range b.Lines {
				plain := strings.TrimSpace(markupRE.ReplaceAllString(ln, ""))
				if plain == "" {
					continue
				}
				for _, mark := range skillInternalSegMarks {
					start := 0
					for {
						idx := strings.Index(plain[start:], mark)
						if idx < 0 {
							break
						}
						at := start + idx
						if at+len(mark) != len(plain) {
							warnings = append(warnings, fmt.Sprintf("%s: internal '%s' — review whether a rephrase or split reads better", pos, mark))
						}
						start = at + len(mark)
					}
				}
				if matched := findSlashAlternative(plain); matched != "" {
					warnings = append(warnings, fmt.Sprintf("%s: contains slash-separated alternative ('%s') — deliver only one final screen-ready rendering; slash alternatives are forbidden in subtitles", pos, matched))
				}
			}
		}
		if cfg.Spacing {
			for _, m := range cjkLatinBoundaryRE.FindAllString(text, -1) {
				notes = append(notes, fmt.Sprintf("%s: missing space at '%s'", pos, m))
			}
		}
		if (profileCode == "zh" || profileCode == "zh-hant") && i+1 < len(blocks) {
			nxt := blocks[i+1]
			gap := nxt.Start - b.End
			if fmtName != "ass" && gap >= 0 && gap < cfg.PauseGap {
				cleanText := strings.TrimRight(skillVisibleText(text), skillDanglingTrimChars)
				for _, word := range skillTailDanglingZH {
					if strings.HasSuffix(cleanText, word) {
						warnings = append(warnings, fmt.Sprintf("%s: thought-unit boundary broken — ends on dangling connector/verb '%s' before #%d; move '%s' to the start of the next block or merge", pos, word, i+2, word))
						break
					}
				}
				nxtText := skillBlockText(nxt)
				nxtClean := strings.TrimLeftFunc(markupRE.ReplaceAllString(nxtText, ""), unicode.IsSpace)
				for _, p := range skillHeadParticlesZH {
					if strings.HasPrefix(nxtClean, p) && len(nxtClean) > len(p) {
						nextRune, _ := utf8.DecodeRuneInString(nxtClean[len(p):])
						if !unicode.IsSpace(nextRune) {
							nextPos := fmt.Sprintf("#%d %s", i+2, nxt.TimeLine)
							warnings = append(warnings, fmt.Sprintf("%s: thought-unit boundary broken — starts with stranded particle '%s' from #%d; attach to preceding phrase or rebalance", nextPos, p, i+1))
							break
						}
					}
				}
			}
		}
	}

	if srcBytes != nil {
		if srcFmt != fmtName {
			errs = append(errs, fmt.Sprintf("source is %s but output is %s — formats must match; converting requires an explicit user request and cannot be verified here", srcFmt, fmtName))
			return blocks, errs, warnings, notes
		}
		srcText, err := decodeSkillBytes(srcBytes, srcName, false)
		if err != nil {
			errs = append(errs, "source: "+err.Error())
			return blocks, errs, warnings, notes
		}
		src, srcParseErrs := parseSkillByFormat(srcFmt, srcText)
		for _, e := range srcParseErrs {
			errs = append(errs, "source: "+e)
		}
		if len(src) == 0 {
			errs = append(errs, "source has no subtitle blocks")
		}
		for idx, b := range src {
			if b.End <= b.Start {
				errs = append(errs, fmt.Sprintf("source block #%d: end time is not after start time", idx+1))
			}
		}
		errs = append(errs, compareSkillStructure(srcText, outText, fmtName, src, blocks, cfg.Strict)...)
		if cfg.Strict && len(src) == len(blocks) {
			for idx := range src {
				if math.Abs(src[idx].Start-blocks[idx].Start) > 0.001 || math.Abs(src[idx].End-blocks[idx].End) > 0.001 {
					errs = append(errs, fmt.Sprintf("strict block #%d changed its time boundary", idx+1))
				}
			}
		}
		srcStarts := make(map[int64]bool, len(src))
		srcEnds := make(map[int64]bool, len(src))
		srcRawIntervals := make([]timeInterval, len(src))
		for i, b := range src {
			srcStarts[int64(math.Round(b.Start*1000))] = true
			srcEnds[int64(math.Round(b.End*1000))] = true
			srcRawIntervals[i] = timeInterval{start: b.Start, end: b.End}
		}
		outRawIntervals := make([]timeInterval, len(blocks))
		for i, b := range blocks {
			outRawIntervals[i] = timeInterval{start: b.Start, end: b.End}
		}
		const tol = 0.002
		sourceIntervals := mergeSkillIntervals(srcRawIntervals, 0)
		outputIntervals := mergeSkillIntervals(outRawIntervals, 0)
		var sourceGaps []timeInterval
		for i := 0; i+1 < len(sourceIntervals); i++ {
			sourceGaps = append(sourceGaps, timeInterval{start: sourceIntervals[i].end, end: sourceIntervals[i+1].start})
		}
		segs := mergeSkillIntervals(sourceIntervals, cfg.PauseGap)
		spanCosts := make([]spanCost, len(segs))
		newEdges := 0
		for i, b := range blocks {
			pos := fmt.Sprintf("#%d %s", i+1, b.TimeLine)
			okStart := srcStarts[int64(math.Round(b.Start*1000))]
			okEnd := srcEnds[int64(math.Round(b.End*1000))]
			if !okStart {
				newEdges++
			}
			if !okEnd {
				newEdges++
			}
			if cfg.Strict {
				if !okStart {
					errs = append(errs, fmt.Sprintf("%s: start time does not exist in the source (strict)", pos))
				}
				if !okEnd {
					errs = append(errs, fmt.Sprintf("%s: end time does not exist in the source (strict)", pos))
				}
			}
			type overlapItem struct {
				spanIdx int
				secs    float64
			}
			var overlaps []overlapItem
			for j, seg := range segs {
				t := math.Min(b.End, seg.end) - math.Max(b.Start, seg.start)
				if t > 1e-6 {
					overlaps = append(overlaps, overlapItem{spanIdx: j, secs: t})
				}
			}
			if len(overlappingSourceBlocks(src, b)) == 0 {
				errs = append(errs, fmt.Sprintf("%s: block lies outside source speech", pos))
				continue
			}
			var silence []float64
			for _, g := range sourceGaps {
				t := math.Min(b.End, g.end) - math.Max(b.Start, g.start)
				if t > tol {
					silence = append(silence, t)
				}
			}
			if len(silence) > 0 {
				var detail string
				if len(silence) == 1 {
					detail = fmt.Sprintf("a source gap of %.2fs", silence[0])
				} else {
					maxSil := silence[0]
					for _, s := range silence[1:] {
						if s > maxSil {
							maxSil = s
						}
					}
					detail = fmt.Sprintf("%d source gaps (largest %.2fs)", len(silence), maxSil)
				}
				warnings = append(warnings, fmt.Sprintf("%s: crosses %s — a pause proxy, not proof of silence; keep the merge only with a nameable defect it fixes", pos, detail))
			}
			if len(segs) > 0 {
				if b.Start < segs[0].start-tol {
					warnings = append(warnings, fmt.Sprintf("%s: lingers %.2fs before source speech starts", pos, segs[0].start-b.Start))
				}
				if b.End > segs[len(segs)-1].end+tol {
					warnings = append(warnings, fmt.Sprintf("%s: lingers %.2fs after source speech ends", pos, b.End-segs[len(segs)-1].end))
				}
			}
			vol := skillTextVolume(skillBlockText(b))
			shareTotal := 0.0
			for _, ov := range overlaps {
				shareTotal += ov.secs
			}
			if shareTotal == 0 {
				shareTotal = 1.0
			}
			for _, ov := range overlaps {
				spanCosts[ov.spanIdx].cost += vol * (ov.secs / shareTotal)
				if spanCosts[ov.spanIdx].first == "" {
					spanCosts[ov.spanIdx].first = firstRunes(skillBlockText(b), 30)
				}
			}
			if (!okStart || !okEnd) && b.End-b.Start < cfg.MinSplitPiece-tol {
				warnings = append(warnings, fmt.Sprintf("%s: re-placed piece is only %.2fs — the boundary sits in the wrong place or the split was unnecessary", pos, b.End-b.Start))
			}
			coveredCount := 0
			for _, s := range src {
				if s.Start >= b.Start-tol && s.End <= b.End+tol {
					coveredCount++
				}
			}
			if coveredCount >= 3 {
				notes = append(notes, fmt.Sprintf("%s: merges %d source blocks — re-audit each removed boundary", pos, coveredCount))
			}
		}
		for _, miss := range uncoveredSkillIntervals(sourceIntervals, outputIntervals, tol) {
			errs = append(errs, fmt.Sprintf("source speech %s --> %s: %.2fs uncovered", fmtSkillTime(miss.start), fmtSkillTime(miss.end), miss.end-miss.start))
		}
		if newEdges > 0 {
			notes = append(notes, fmt.Sprintf("%d block edges re-placed to fit target-language phrasing", newEdges))
		}
		fidWarnings, fidNotes := skillLengthFidelity(segs, src, spanCosts, cfg)
		warnings = append(warnings, fidWarnings...)
		notes = append(notes, fidNotes...)
		denom := len(src)
		if denom < 1 {
			denom = 1
		}
		kept := 100.0 * float64(len(blocks)) / float64(denom)
		notes = append(notes, fmt.Sprintf("blocks: %d source -> %d output (%.0f%% kept)", len(src), len(blocks), kept))
		if kept < 70 {
			warnings = append(warnings, fmt.Sprintf("output kept only %.0f%% of the source blocks — check for over-merging", kept))
		}
	}
	return blocks, errs, warnings, notes
}

// checkSubtitleDocuments runs the pure-Go subtitle skill checker on serialized
// candidate and source subtitle bytes using the pinned language_profiles.json.
func checkSubtitleDocuments(candidateBytes, sourceBytes []byte, format, language, langConfigPath string, strict bool) (Findings, error) {
	if len(candidateBytes) > 64*1024*1024 || len(sourceBytes) > 64*1024*1024 {
		return Findings{}, errors.New("E_INPUT")
	}
	fmtName, err := normalizeSkillFormat(format)
	if err != nil {
		return Findings{}, err
	}
	profiles, err := loadSkillLanguageProfiles(langConfigPath)
	if err != nil {
		return Findings{}, err
	}
	lang := strings.ReplaceAll(strings.ToLower(language), "_", "-")
	profile, profileCode := resolveSkillLanguageProfile(lang, profiles)
	cfg := skillCheckConfig{
		Lang:           lang,
		ProfileCode:    profileCode,
		MaxCPS:         profile.MaxCPS,
		MaxWidth:       profile.MaxWidth,
		Counting:       profile.Counting,
		FinalPunct:     profile.FinalPunctuation == "none",
		BanExclamation: profile.BanExclamation,
		Spacing:        profile.Spacing,
		Strict:         strict,
		MinDuration:    skillDefaultMinDuration,
		MaxDuration:    skillDefaultMaxDuration,
		MaxLines:       skillDefaultMaxLines,
		PauseGap:       skillDefaultPauseGap,
		MinSplitPiece:  skillDefaultMinSplitPiece,
		MinSpanCost:    skillFidelityMinSpanCost,
		MinSpans:       skillFidelityMinSpans,
		PadFactor:      skillFidelityPadFactor,
		DropFactor:     skillFidelityDropFactor,
		MaxReports:     skillFidelityMaxReports,
	}
	outName := filepath.Join("candidate." + format)
	srcName := filepath.Join("source." + format)
	blocks, errs, warnings, notes := runSkillCheck(candidateBytes, sourceBytes, outName, srcName, fmtName, fmtName, cfg)
	if profileCode == "default" && lang != "default" && lang != "" {
		notes = append(notes, fmt.Sprintf("language %s is not configured; used the explicit default profile", lang))
	} else if profileCode != lang {
		notes = append(notes, fmt.Sprintf("language %s uses the %s profile", lang, profileCode))
	}
	if errs == nil {
		errs = []string{}
	}
	if warnings == nil {
		warnings = []string{}
	}
	if notes == nil {
		notes = []string{}
	}
	return Findings{
		Format:   fmtName,
		Language: lang,
		Blocks:   len(blocks),
		Errors:   errs,
		Warnings: warnings,
		Notes:    notes,
	}, nil
}
