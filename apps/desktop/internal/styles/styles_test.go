package styles

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

func TestOpenCCConversionAndTagProtection(t *testing.T) {
	client := Client{Scratch: t.TempDir()}
	simp, err := client.ConvertChinese(context.Background(), "simplified", []string{
		"這是简體與繁体混合，臺灣裏面的軟體。",
		"發展與頭髮，乾燥的幹部。",
	})
	if err != nil {
		t.Fatalf("simplified conversion failed: %v", err)
	}
	wantSimp := []string{"这是简体与繁体混合，台湾里面的软体。", "发展与头发，干燥的干部。"}
	if !reflect.DeepEqual(simp, wantSimp) {
		t.Fatalf("simplified mismatch:\ngot:  %#v\nwant: %#v", simp, wantSimp)
	}

	trad, err := client.ConvertChinese(context.Background(), "traditional", []string{
		"这是简體与繁体混合。",
		"发展与头发，乾燥的幹部。",
	})
	if err != nil {
		t.Fatalf("traditional conversion failed: %v", err)
	}
	wantTrad := []string{"這是簡體與繁體混合。", "發展與頭髮，乾燥的幹部。"}
	if !reflect.DeepEqual(trad, wantTrad) {
		t.Fatalf("traditional mismatch:\ngot:  %#v\nwant: %#v", trad, wantTrad)
	}

	tagged := `{\fn微軟正黑體}這是<b title="繁體">繁體</b>\NEnglish 123，日本語 &amp; test`
	gotTagged, err := client.ConvertChinese(context.Background(), "simplified", []string{tagged})
	if err != nil {
		t.Fatalf("tagged conversion failed: %v", err)
	}
	wantTagged := []string{`{\fn微軟正黑體}这是<b title="繁體">繁体</b>\NEnglish 123，日本语 &amp; test`}
	if !reflect.DeepEqual(gotTagged, wantTagged) {
		t.Fatalf("tagged conversion mismatch:\ngot:  %#v\nwant: %#v", gotTagged, wantTagged)
	}

	if _, err := client.ConvertChinese(context.Background(), "invalid", []string{"字"}); err == nil {
		t.Fatalf("expected invalid direction error")
	}
}

func TestFontUTF16BEDecoding(t *testing.T) {
	if got := decodeUTF16BE([]byte{0, 87, 0, 105, 0, 110, 0, 103}); got != "Wing" {
		t.Fatalf("decodeUTF16BE = %q, want %q", got, "Wing")
	}
}

func TestSmartSubStylesBilingualAndValidation(t *testing.T) {
	base := defaultStyleBase()
	cues := []styleCue{{Cue: subtitle.Cue{StartMs: 1000, EndMs: 3000, Text: "字幕"}}}
	if err := validateStyleCues([]subtitle.Cue{cues[0].Cue}); err != nil {
		t.Fatalf("valid cue rejected: %v", err)
	}
	ass, err := buildAssDocument(cues, base, nil, nil, 0)
	if err != nil {
		t.Fatalf("buildAssDocument failed: %v", err)
	}
	if !strings.Contains(ass, "PlayResX: 384") || !strings.Contains(ass, "Dialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,字幕") {
		t.Fatalf("unexpected ASS output:\n%s", ass)
	}
	presets := builtinStylePresets()
	hasClassic, hasNetflix := false, false
	for _, p := range presets {
		if p.ID == "classic" {
			hasClassic = true
		}
		if p.ID == "netflix_bilingual" {
			hasNetflix = true
		}
	}
	if !hasClassic || !hasNetflix {
		t.Fatalf("missing expected presets")
	}

	biCues := []styleCue{{Cue: subtitle.Cue{StartMs: 1000, EndMs: 3000, Text: "main"}, SecondaryText: "次字幕", HasSecondaryText: true}}
	secStyle := base
	secStyle.FontSize = 16
	secStyle.Italic = true
	secStyle.PrimaryColor = "#FFFF00"
	for _, secFirst := range []bool{true, false} {
		biAss, err := buildAssDocument(biCues, base, &bilingualOptions{SecondaryStyle: secStyle, SecondaryFirst: secFirst}, nil, 0)
		if err != nil {
			t.Fatalf("bilingual build failed: %v", err)
		}
		if !strings.Contains(biAss, "Style: Secondary,") || !strings.Contains(biAss, ",16,&H0000FFFF,") {
			t.Fatalf("missing Secondary style:\n%s", biAss)
		}
		want := `{\rDefault}main\N{\rSecondary}次字幕`
		if secFirst {
			want = `{\rSecondary}次字幕\N{\rDefault}main`
		}
		if !strings.Contains(biAss, want) {
			t.Fatalf("expected %q in:\n%s", want, biAss)
		}
		if count := len(assEvents(biAss)); count != 1 {
			t.Fatalf("expected 1 dialogue event, got %d", count)
		}
	}

	if err := validateStyleCues([]subtitle.Cue{{StartMs: 1, EndMs: 2, Text: "too short"}}); err == nil {
		t.Fatalf("expected error for quantized zero-duration cue")
	}
	if err := validateStyleCues([]subtitle.Cue{{StartMs: 100, EndMs: 200, Text: ""}}); err == nil {
		t.Fatalf("expected error for empty text cue")
	}
	if err := validateStyleCues([]subtitle.Cue{{StartMs: -1, EndMs: 200, Text: "invalid"}}); err == nil {
		t.Fatalf("expected error for negative start cue")
	}
}

func TestFontVariantsCollectionMissingGlyphsAndResets(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows fonts test")
	}
	globalFonts.prepare(false)
	dir := t.TempDir()

	globalFonts.mu.Lock()
	expected := globalFonts.loadFontDataLocked("Microsoft YaHei")
	globalFonts.mu.Unlock()
	if expected == nil {
		t.Fatalf("expected Microsoft YaHei on Windows")
	}
	fonts, err := collectFonts([]string{"Microsoft YaHei"}, dir)
	if err != nil {
		t.Fatalf("collectFonts failed: %v", err)
	}
	if len(fonts) != 1+len(expected.Variants) {
		t.Fatalf("collected %d fonts, want %d", len(fonts), 1+len(expected.Variants))
	}
	hasBold := false
	for _, f := range fonts {
		raw, err := os.ReadFile(f.Path)
		if err != nil {
			t.Fatalf("read collected font %s: %v", f.Path, err)
		}
		faces, err := parseFontBytes(raw, false)
		if err != nil {
			t.Fatalf("parse collected font %s: %v", f.Path, err)
		}
		for _, face := range faces {
			if strings.Contains(strings.ToLower(face.SubfamilyName), "bold") {
				hasBold = true
			}
		}
	}
	if !hasBold {
		t.Fatalf("expected bold variant in collected Microsoft YaHei fonts")
	}
	fonts2, err := collectFonts([]string{"Microsoft YaHei"}, dir)
	if err != nil || !reflect.DeepEqual(fonts, fonts2) {
		t.Fatalf("repeated collectFonts mismatch: %v", err)
	}

	// Missing glyph diagnostics cover every affected subtitle (55 PUA runes).
	style := defaultStyleBase()
	style.FontName = "Microsoft YaHei"
	puaCues := make([]styleCue, 55)
	for i := range puaCues {
		puaCues[i] = styleCue{Cue: subtitle.Cue{StartMs: int64(i * 5000), EndMs: int64((i + 1) * 5000), Text: string(rune(0xf0000 + i))}}
	}
	ass, err := buildAssDocument(puaCues, style, nil, nil, 0)
	if err != nil {
		t.Fatalf("build pua cues: %v", err)
	}
	report := newFontFallbackReport()
	if _, _, err := resolveAssFonts(ass, style.FontName, report); err != nil {
		t.Fatalf("resolveAssFonts: %v", err)
	}
	if len(report.missingOrder) != 55 {
		t.Fatalf("missingOrder len = %d, want 55", len(report.missingOrder))
	}
	foundLast := false
	for _, m := range report.missingOrder {
		if m == string(rune(0xf0036)) {
			foundLast = true
		}
	}
	if !foundLast {
		t.Fatalf("expected last PUA rune U+F0036 in missing glyphs")
	}

	// Both bilingual families and sizes survive named style resets.
	mainStyle := defaultStyleBase()
	mainStyle.FontName = "Arial"
	mainStyle.FontSize = 30
	secStyle := defaultStyleBase()
	secStyle.FontName = "Courier New"
	secStyle.FontSize = 16
	secStyle.Italic = true
	for _, secFirst := range []bool{false, true} {
		biAss, err := buildAssDocument([]styleCue{{Cue: subtitle.Cue{StartMs: 0, EndMs: 2000, Text: "Main text"}, SecondaryText: "Secondary text", HasSecondaryText: true}}, mainStyle, &bilingualOptions{SecondaryStyle: secStyle, SecondaryFirst: secFirst}, nil, 0)
		if err != nil {
			t.Fatalf("build bilingual: %v", err)
		}
		resolved, fontNames, err := resolveAssFonts(biAss, mainStyle.FontName, nil)
		if err != nil {
			t.Fatalf("resolve bilingual: %v", err)
		}
		if !containsString(fontNames, "Arial") || !containsString(fontNames, "Courier New") {
			t.Fatalf("fontNames missing Arial or Courier New: %#v", fontNames)
		}
		if !strings.Contains(resolved, "Style: Default,Arial,30,") || !strings.Contains(resolved, "Style: Secondary,Courier New,16,") || !strings.Contains(resolved, `{\rSecondary}Secondary text`) {
			t.Fatalf("unexpected bilingual ASS:\n%s", resolved)
		}
	}

	// Event style and bare resets select the event font rather than global default.
	customAss := "[V4+ Styles]\nFormat: Name, Fontname\nStyle: Default,Arial\nStyle: Subtitle,Courier New\n[Events]\nFormat: Layer, Start, End, Style, Text\nDialogue: 0,0:00:00.00,0:00:02.00,Subtitle,Text{\\fnArial}other{\\r}rest\n"
	resolved, fontNames, err := resolveAssFonts(customAss, "Arial", nil)
	if err != nil {
		t.Fatalf("resolve custom ASS: %v", err)
	}
	if !containsString(fontNames, "Courier New") || !strings.Contains(resolved, `{\r}rest`) {
		t.Fatalf("bare reset failed: fonts=%#v ass=%s", fontNames, resolved)
	}
}

func fixedMeasure(charWidth float64) *fontMeasure {
	return &fontMeasure{
		lineHeight: 24,
		ascent:     20,
		width:      func(text string) float64 { return float64(len([]rune(text))) * charWidth },
		ink: func(text string) (float64, float64, bool) {
			if strings.TrimSpace(text) == "" {
				return 0, 0, false
			}
			return 15, 3, true
		},
	}
}

func assEvents(ass string) []string {
	var out []string
	for _, line := range strings.Split(ass, "\n") {
		if strings.HasPrefix(line, "Dialogue:") {
			out = append(out, line)
		}
	}
	return out
}

var tagStripRE = regexp.MustCompile(`\{[^}]*\}`)

func visibleLines(event string) []string {
	parts := strings.SplitN(event, ",", 10)
	if len(parts) < 10 {
		return nil
	}
	clean := tagStripRE.ReplaceAllString(parts[9], "")
	return strings.Split(clean, `\N`)
}

func TestExactBackgroundBoxesAndOS2Metrics(t *testing.T) {
	fixed := fixedMeasure(10)
	box := defaultStyleBase()
	box.BorderStyle = 3
	box.Outline = 2
	box.Alignment = 2
	box.MarginL = 20
	box.MarginR = 20
	box.MarginV = 20

	text := "这是一条很长很长的字幕，用来检查自动换行之后每一行的背景框都与文字保持同样的边距"
	lines := wrapSubtitleLine(text, fixed, 200)
	if strings.Join(lines, "") != text || len(lines) != 2 {
		t.Fatalf("unexpected wrapped lines: %#v", lines)
	}
	if diff := len([]rune(lines[0])) - len([]rune(lines[1])); diff < -1 || diff > 1 {
		t.Fatalf("unbalanced wrap: %d vs %d", len([]rune(lines[0])), len([]rune(lines[1])))
	}
	for _, ln := range lines {
		if strings.HasPrefix(ln, "，") || strings.HasPrefix(ln, "。") || strings.HasPrefix(ln, "、") {
			t.Fatalf("closing mark at line start: %q", ln)
		}
	}
	english := "Mixed English words stay whole when wrapped"
	if strings.Join(wrapSubtitleLine(english, fixed, 200), "") != english {
		t.Fatalf("english wrap lost text")
	}

	ass, err := buildAssDocument([]styleCue{{Cue: subtitle.Cue{StartMs: 0, EndMs: 1000, Text: "第一行\n第二行"}}}, box, nil, func(Style) *fontMeasure { return fixed }, 16.0/9.0)
	if err != nil {
		t.Fatalf("build box ASS: %v", err)
	}
	ev := assEvents(ass)
	if len(ev) != 3 {
		t.Fatalf("expected 3 events, got %d\n%s", len(ev), ass)
	}
	if !strings.Contains(ev[0], `\clip(m 0 223.00 l 384 223.00 384 245.00 0 245.00)`) ||
		!strings.Contains(ev[1], `\clip(m 0 247.00 l 384 247.00 384 269.00 0 269.00)`) ||
		!strings.Contains(ev[0], `{\q2\1a&HFF&\shad0\clip(`) ||
		!strings.Contains(ev[0], `{\xbord1.5\ybord2}第一行\N{\bord0}第二行`) ||
		!strings.Contains(ev[1], `{\bord0}第一行\N{\xbord1.5\ybord2}第二行`) ||
		!strings.HasPrefix(ev[2], "Dialogue: 2,") || !strings.HasSuffix(ev[2], `{\q2\bord0\shad0}第一行\N第二行`) {
		t.Fatalf("unexpected box events:\n%s", strings.Join(ev, "\n"))
	}

	boxPad4 := box
	boxPad4.Outline = 4
	assPad4, err := buildAssDocument([]styleCue{{Cue: subtitle.Cue{StartMs: 0, EndMs: 1000, Text: "第一行\n第二行"}}}, boxPad4, nil, func(Style) *fontMeasure { return fixed }, 0)
	if err != nil {
		t.Fatalf("build pad4 ASS: %v", err)
	}
	if !strings.Contains(assPad4, `\clip(m 0 221.00 l 384 221.00 384 246.00 0 246.00)`) ||
		!strings.Contains(assPad4, `\clip(m 0 246.00 l 384 246.00 384 271.00 0 271.00)`) {
		t.Fatalf("touching bands did not split at 246:\n%s", assPad4)
	}

	overlapAss, err := buildAssDocument([]styleCue{
		{Cue: subtitle.Cue{StartMs: 0, EndMs: 2000, Text: "甲"}},
		{Cue: subtitle.Cue{StartMs: 1000, EndMs: 3000, Text: "乙"}},
		{Cue: subtitle.Cue{StartMs: 4000, EndMs: 5000, Text: "丙"}},
	}, box, nil, func(Style) *fontMeasure { return fixed }, 0)
	if err != nil {
		t.Fatalf("overlap box ASS: %v", err)
	}
	if !strings.Contains(overlapAss, "Dialogue: 0,0:00:00.00,0:00:02.00,Default,,0,0,0,,甲") ||
		!strings.Contains(overlapAss, "Dialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,乙") ||
		strings.Count(overlapAss, `\clip(`) != 1 {
		t.Fatalf("unexpected overlap box ASS:\n%s", overlapAss)
	}

	outlineStyle := box
	outlineStyle.BorderStyle = 1
	outlineAss, err := buildAssDocument([]styleCue{{Cue: subtitle.Cue{StartMs: 0, EndMs: 1000, Text: "字幕"}}}, outlineStyle, nil, func(Style) *fontMeasure { return fixed }, 0)
	if err != nil || strings.Contains(outlineAss, `\clip(`) {
		t.Fatalf("outline mode unexpectedly got clip: %v\n%s", err, outlineAss)
	}

	if runtime.GOOS == "windows" {
		globalFonts.prepare(false)
		yahei := box
		yahei.FontName = "Microsoft YaHei"
		yahei.FontSize = 24
		m := measureStyleFont(yahei)
		if m == nil {
			t.Fatalf("measureStyleFont returned nil for Microsoft YaHei")
		}
		if m.lineHeight != 24 {
			t.Fatalf("lineHeight = %v, want 24", m.lineHeight)
		}
		wantAscent := (24.0 * 2167.0) / 2703.0
		if math.Abs(m.ascent-wantAscent) > 0.005 {
			t.Fatalf("ascent = %v, want ~%v", m.ascent, wantAscent)
		}
		top, bot, ok := m.ink("字幕测试中文")
		if !ok {
			t.Fatalf("expected non-empty ink")
		}
		wantTop := (24.0 * 1723.0) / 2703.0
		wantBot := (24.0 * 283.0) / 2703.0
		if math.Abs(top-wantTop) > 0.005 || math.Abs(bot-wantBot) > 0.005 {
			t.Fatalf("ink = (%v, %v), want (~%v, ~%v)", top, bot, wantTop, wantBot)
		}
		if _, _, ok := m.ink("   "); ok {
			t.Fatalf("expected empty ink for whitespace")
		}
	}
}

func TestWrappingAndLibassBurn(t *testing.T) {
	metric := fixedMeasure(14)
	text := "了解这些着色器的功能如何运作，会很有帮助，也能让你更轻松地组合不同的着色器来构建材质。"
	cue := styleCue{Cue: subtitle.Cue{StartMs: 120, EndMs: 3200, Text: text}}
	base := defaultStyleBase()

	prevCount := 1
	for _, aspect := range []float64{16.0 / 9.0, 9.0 / 16.0} {
		ass, err := buildAssDocument([]styleCue{cue}, base, nil, func(Style) *fontMeasure { return metric }, aspect)
		if err != nil {
			t.Fatalf("build wrap ASS: %v", err)
		}
		ev := assEvents(ass)
		if len(ev) != 1 || !strings.HasPrefix(ev[0], "Dialogue: 0,0:00:00.12,0:00:03.20,") || !strings.Contains(ev[0], `{\q2}`) {
			t.Fatalf("unexpected wrapped event: %#v", ev)
		}
		lines := visibleLines(ev[0])
		if len(lines) <= prevCount {
			t.Fatalf("expected more lines at narrower aspect %v: %d <= %d", aspect, len(lines), prevCount)
		}
		prevCount = len(lines)
		if strings.Join(lines, "") != text {
			t.Fatalf("wrapped text changed")
		}
		avail := (384.0 - base.MarginL - base.MarginR) * aspect / (384.0 / 288.0)
		for _, ln := range lines {
			if metric.width(ln) > avail {
				t.Fatalf("line %q wider than %v", ln, avail)
			}
			if strings.HasPrefix(ln, "，") || strings.HasPrefix(ln, "。") || strings.HasPrefix(ln, "、") {
				t.Fatalf("closing mark at start of %q", ln)
			}
		}
	}

	second := "Short second language\nwith an authored break"
	glowStyle := base
	glowStyle.Glow = 1
	glowStyle.SecondLineColor = "#00FF00"
	glowStyle.HighlightTerms = []string{text}
	glowStyle.HighlightColor = "#FF0000"
	secStyle := base
	secStyle.FontSize = 12
	halfMetric := fixedMeasure(7)
	biAss, err := buildAssDocument(
		[]styleCue{{Cue: subtitle.Cue{StartMs: 120, EndMs: 3200, Text: text + "\n手动换行"}, SecondaryText: second, HasSecondaryText: true}},
		glowStyle,
		&bilingualOptions{SecondaryFirst: true, SecondaryStyle: secStyle},
		func(s Style) *fontMeasure {
			if s.FontSize == glowStyle.FontSize {
				return metric
			}
			return halfMetric
		},
		4.0/3.0,
	)
	if err != nil {
		t.Fatalf("bilingual glow wrap failed: %v", err)
	}
	ev := assEvents(biAss)
	if len(ev) != 2 {
		t.Fatalf("expected 2 glow events, got %d", len(ev))
	}
	lines := visibleLines(ev[1])
	if !reflect.DeepEqual(lines, visibleLines(ev[0])) {
		t.Fatalf("glow lines mismatch: %#v vs %#v", lines, visibleLines(ev[0]))
	}
	if !reflect.DeepEqual(lines[:2], strings.Split(second, "\n")) {
		t.Fatalf("secondary lines mismatch: %#v", lines[:2])
	}
	if len(lines)-3 <= 1 || strings.Join(lines[2:len(lines)-1], "") != text {
		t.Fatalf("primary wrapped lines mismatch: %#v", lines[2:])
	}
	if !strings.HasSuffix(ev[1], `\N{\1c&H00FF00&\1a&H00&}手动换行`) || !strings.Contains(ev[1], `{\rSecondary}`) || !strings.Contains(ev[1], `{\rDefault}{\1c&H0000FF&\1a&H00&}`) {
		t.Fatalf("missing expected style tags in %s", ev[1])
	}

	// Grapheme cluster breaking.
	cluster := "e\u0301"
	word := strings.Repeat(cluster, 25)
	gAss, err := buildAssDocument([]styleCue{{Cue: subtitle.Cue{StartMs: 120, EndMs: 3200, Text: word}}}, base, nil, func(Style) *fontMeasure { return metric }, 9.0/16.0)
	if err != nil {
		t.Fatalf("grapheme wrap failed: %v", err)
	}
	gLines := visibleLines(assEvents(gAss)[0])
	if len(gLines) <= 1 || strings.Join(gLines, "") != word {
		t.Fatalf("unexpected grapheme wrap: %#v", gLines)
	}
	reCluster := regexp.MustCompile("^(?:e\u0301)+$")
	for _, ln := range gLines {
		if !reCluster.MatchString(ln) {
			t.Fatalf("broken grapheme cluster in %q", ln)
		}
	}

	// Optional FFmpeg + libass pixel burn check (same as wrapping.test.ts).
	ffmpeg := os.Getenv("ONESUB_FFMPEG")
	if runtime.GOOS != "windows" || ffmpeg == "" {
		return
	}
	globalFonts.prepare(false)
	scratch := t.TempDir()
	burnStyle := defaultStyleBase()
	burnStyle.FontName = "Arial"
	burnStyle.Bold = true
	burnStyle.FontSize = 24
	burnStyle.Shadow = 0
	for _, dims := range [][2]int{{640, 360}, {360, 640}} {
		w, h := dims[0], dims[1]
		c0 := cue
		c0.StartMs = 0
		ass, err := buildAssDocument([]styleCue{c0}, burnStyle, nil, measureStyleFont, float64(w)/float64(h))
		if err != nil {
			t.Fatalf("build burn ASS: %v", err)
		}
		resolved, fontNames, err := resolveAssFonts(ass, burnStyle.FontName, nil)
		if err != nil {
			t.Fatalf("resolve burn ASS: %v", err)
		}
		if len(fontNames) <= 1 {
			t.Fatalf("expected CJK fallback font for Arial, got %#v", fontNames)
		}
		if _, err := collectFonts(fontNames, filepath.Join(scratch, "fonts")); err != nil {
			t.Fatalf("collect burn fonts: %v", err)
		}
		if err := os.WriteFile(filepath.Join(scratch, "render.ass"), []byte(resolved), 0600); err != nil {
			t.Fatalf("write render.ass: %v", err)
		}
		sizeArg := "color=black:s=" + itoa(w) + "x" + itoa(h) + ":r=1"
		burnCmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", sizeArg,
			"-vf", "ass=render.ass:fontsdir=fonts", "-frames:v", "1", "-pix_fmt", "gray", "-f", "rawvideo", "pipe:1")
		burnCmd.Dir = scratch
		out, err := burnCmd.Output()
		if err != nil {
			t.Fatalf("ffmpeg burn %dx%d failed: %v", w, h, err)
		}
		if len(out) != w*h {
			t.Fatalf("rawvideo len = %d, want %d", len(out), w*h)
		}
		minX, maxX, bands, lastInk := w, -1, 0, -10
		for y := 0; y < h; y++ {
			ink := false
			for x := 0; x < w; x++ {
				if out[y*w+x] < 128 {
					continue
				}
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				ink = true
			}
			if ink {
				if y-lastInk > 4 {
					bands++
				}
				lastInk = y
			}
		}
		wantBands := len(visibleLines(assEvents(ass)[0]))
		if bands != wantBands || bands <= 1 {
			t.Fatalf("burn %dx%d bands=%d want=%d", w, h, bands, wantBands)
		}
		if minX < int(math.Floor(float64(w)*burnStyle.MarginL/384.0)) || maxX >= w-int(math.Floor(float64(w)*burnStyle.MarginR/384.0)) {
			t.Fatalf("burn %dx%d clipped margins: minX=%d maxX=%d", w, h, minX, maxX)
		}
	}
}

func TestFontCatalogRefreshesOnInstallReplaceAndUninstall(t *testing.T) {
	fontA, err := os.ReadFile(filepath.Join("..", "..", "fonts", "GoogleSans-Latin-Regular.ttf"))
	if err != nil {
		t.Fatalf("read first bundled font: %v", err)
	}
	fontB, err := os.ReadFile(filepath.Join("..", "..", "fonts", "GoogleSansCode-Mono-Regular.ttf"))
	if err != nil {
		t.Fatalf("read second bundled font: %v", err)
	}
	facesA, err := parseFontBytes(fontA, false)
	if err != nil || len(facesA) == 0 || facesA[0].FamilyName == "" {
		t.Fatalf("parse first font: %v", err)
	}
	facesB, err := parseFontBytes(fontB, false)
	if err != nil || len(facesB) == 0 || facesB[0].FamilyName == "" {
		t.Fatalf("parse second font: %v", err)
	}
	familyA, familyB := facesA[0].FamilyName, facesB[0].FamilyName
	if familyA == familyB {
		t.Fatalf("expected distinct font families, both %q", familyA)
	}

	fontDir := t.TempDir()
	prevRoots := fontRoots
	resetCatalog := func() {
		globalFonts.mu.Lock()
		globalFonts.scannedAt = time.Time{}
		globalFonts.signature = [32]byte{}
		globalFonts.files = map[string]*cachedFontFile{}
		globalFonts.rebuildIndexesLocked()
		globalFonts.mu.Unlock()
	}
	fontRoots = func() []string { return []string{fontDir} }
	resetCatalog()
	t.Cleanup(func() {
		fontRoots = prevRoots
		resetCatalog()
	})

	client := Client{Scratch: t.TempDir()}
	hasAvailable := func(cat Catalog, family string) bool {
		for _, f := range cat.Fonts {
			if f.Name == family && f.Available {
				return true
			}
		}
		return false
	}
	hasListed := func(cat Catalog, family string) bool {
		for _, f := range cat.Fonts {
			if f.Name == family {
				return true
			}
		}
		return false
	}

	cat0, err := client.Catalog(context.Background())
	if err != nil {
		t.Fatalf("initial catalog: %v", err)
	}
	if hasListed(cat0, familyA) || hasListed(cat0, familyB) {
		t.Fatalf("empty directory unexpectedly listed %q or %q", familyA, familyB)
	}

	target := filepath.Join(fontDir, "custom.ttf")
	if err := os.WriteFile(target, fontA, 0644); err != nil {
		t.Fatal(err)
	}
	cat1, err := client.Catalog(context.Background())
	if err != nil {
		t.Fatalf("catalog after install: %v", err)
	}
	if !hasAvailable(cat1, familyA) {
		t.Fatalf("installed font %q not immediately available", familyA)
	}
	styleA := defaultCatalogStyle()
	styleA.FontName = familyA
	docA, err := client.Build(context.Background(), []subtitle.Cue{{StartMs: 0, EndMs: 1500, Text: "Hello"}}, styleA, 16.0/9.0)
	if err != nil || docA.Style.FontName != familyA || len(docA.Fonts) == 0 {
		t.Fatalf("build with installed font failed: doc=%+v err=%v", docA, err)
	}

	// Replace the file in place with another font family and bump mtime.
	if err := os.WriteFile(target, fontB, 0644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(target, later, later)
	cat2, err := client.Catalog(context.Background())
	if err != nil {
		t.Fatalf("catalog after replace: %v", err)
	}
	if hasListed(cat2, familyA) || !hasAvailable(cat2, familyB) {
		t.Fatalf("replace did not swap %q -> %q cleanly", familyA, familyB)
	}
	styleB := defaultCatalogStyle()
	styleB.FontName = familyB
	docB, err := client.Build(context.Background(), []subtitle.Cue{{StartMs: 0, EndMs: 1500, Text: "Hello"}}, styleB, 16.0/9.0)
	if err != nil || docB.Style.FontName != familyB || len(docB.Fonts) == 0 || docB.Fonts[0].SHA256 == docA.Fonts[0].SHA256 {
		t.Fatalf("build after replace did not use updated font bytes: docA=%+v docB=%+v err=%v", docA.Fonts, docB.Fonts, err)
	}

	// Uninstall the font file and confirm stale catalog/alias/measure caches clear.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	cat3, err := client.Catalog(context.Background())
	if err != nil {
		t.Fatalf("catalog after uninstall: %v", err)
	}
	if hasListed(cat3, familyB) {
		t.Fatalf("uninstalled font %q remained in catalog", familyB)
	}
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
