package main

import (
	"bufio"
	"context"
	"fmt"
	"image"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

// A look is one 3×3 colour matrix. The same numbers drive the style
// cards, the timeline monitor and FFmpeg's colorchannelmixer in the
// export, so what a card shows is what the file gets.
type look struct {
	id     string
	matrix [9]float64 // rows: red, green, blue out; columns: red, green, blue in
}

func saturation(s float64) [9]float64 {
	r, g, b := 0.2126*(1-s), 0.7152*(1-s), 0.0722*(1-s)
	return [9]float64{r + s, g, b, r, g + s, b, r, g, b + s}
}

var looks = []look{
	{"", [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}},
	{"film", [9]float64{1.08, 0.06, -0.06, 0.02, 1.0, 0, -0.06, 0.04, 0.92}},
	{"golden", [9]float64{1.12, 0.08, 0, 0.04, 1.02, 0, 0, 0, 0.78}},
	{"coast", [9]float64{0.88, 0, 0, 0, 1.02, 0.06, 0, 0.1, 1.12}},
	{"faded", saturation(0.55)},
	{"mono", saturation(0)},
}

func lookIndex(id string) int {
	for i, l := range looks {
		if l.id == id {
			return i
		}
	}
	return -1
}

// lookFilter is the look's FFmpeg filter, empty for the source's colours
// or an unknown look.
func lookFilter(id string) string {
	i := lookIndex(id)
	if i <= 0 {
		return ""
	}
	m := looks[i].matrix
	names := []string{"rr", "rg", "rb", "gr", "gg", "gb", "br", "bg", "bb"}
	parts := make([]string, len(names))
	for k, name := range names {
		parts[k] = name + "=" + strconv.FormatFloat(m[k], 'f', 4, 64)
	}
	return "colorchannelmixer=" + strings.Join(parts, ":")
}

// applyLook recolours img in place, as colorchannelmixer does.
func applyLook(img *image.RGBA, id string) {
	i := lookIndex(id)
	if i <= 0 {
		return
	}
	m := looks[i].matrix
	var f [9]int32
	for k, v := range m {
		f[k] = int32(math.Round(v * 1024))
	}
	clamp := func(v int32) uint8 { return uint8(min(255, max(0, v>>10))) }
	pix := img.Pix
	for p := 0; p+3 < len(pix); p += 4 {
		r, g, b := int32(pix[p]), int32(pix[p+1]), int32(pix[p+2])
		pix[p] = clamp(f[0]*r + f[1]*g + f[2]*b)
		pix[p+1] = clamp(f[3]*r + f[4]*g + f[5]*b)
		pix[p+2] = clamp(f[6]*r + f[7]*g + f[8]*b)
	}
}

// lookedImage is a recoloured copy of a picture, for a style card.
func lookedImage(src image.Image, id string) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := range b.Dy() {
		for x := range b.Dx() {
			dst.Set(x, y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	applyLook(dst, id)
	return dst
}

// titlePreset is how a title looks, in the ASS script space shared with
// SmartSub's captions: 288 units high.
type titlePreset struct {
	id               string
	size             float64
	bold, box        bool
	color            string
	alignment        int
	marginH, marginV float64
	outline, opacity float64
}

var titlePresets = []titlePreset{
	{id: "standard", size: 30, bold: true, color: "#FFFFFF", alignment: 5, outline: 1.6},
	{id: "headline", size: 44, bold: true, color: "#FFFFFF", alignment: 8, marginV: 26, outline: 2},
	{id: "lower", size: 17, color: "#FFFFFF", alignment: 1, marginH: 22, marginV: 30, box: true, outline: 6, opacity: 62},
	{id: "accent", size: 32, bold: true, color: "#FFD60A", alignment: 2, marginV: 64, outline: 2},
}

func titlePresetIndex(id string) int {
	if id == "" {
		return 0
	}
	for i, p := range titlePresets {
		if p.id == id {
			return i
		}
	}
	return -1
}

// defaultCaptionStyle is used when captions carry no workbench style.
func defaultCaptionStyle() styles.Style {
	return styles.Style{FontName: "Microsoft YaHei", FontSize: 16, PrimaryColor: "#FFFFFF", OutlineColor: "#000000", BackColor: "#000000", BorderStyle: 1, Outline: 1, Alignment: 2, MarginL: 10, MarginR: 10, MarginV: 10}
}

// assColor turns #RRGGBB and an opacity in percent into &HAABBGGRR.
func assColor(hex string, opacity float64) string {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		hex = "FFFFFF"
	}
	alpha := 255 - int(math.Round(max(0, min(100, opacity))*2.55))
	return fmt.Sprintf("&H%02X%s%s%s", alpha, strings.ToUpper(hex[4:6]), strings.ToUpper(hex[2:4]), strings.ToUpper(hex[0:2]))
}

func assTime(ms int64) string {
	cs := max(ms, 0) / 10
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}

func assText(text string) string {
	text = strings.NewReplacer("\\", "\\\\", "{", "\\{", "}", "\\}").Replace(strings.TrimSpace(text))
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\\N")
}

func assBool(b bool) int {
	if b {
		return -1
	}
	return 0
}

// timelineASS writes the titles and captions of a timeline as one ASS
// script. The script is 288 units high, as SmartSub's, and as wide as the
// frame's shape, so nothing is stretched in a vertical or square frame.
// The monitor renders it with the packaged libass and the export burns it
// with FFmpeg's ass filter: one script, one result.
func timelineASS(titles []sequenceTitle, captions []subtitle.Cue, caption styles.Style, secondary *styles.Style, w, h int) string {
	const resY = 288
	resX := int(math.Round(resY * float64(w) / float64(max(1, h))))
	var b strings.Builder
	fmt.Fprintf(&b, "[Script Info]\nScriptType: v4.00+\nPlayResX: %d\nPlayResY: %d\nScaledBorderAndShadow: yes\nWrapStyle: 0\n\n", resX, resY)
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	font := caption.FontName
	if font == "" {
		font = "Microsoft YaHei"
	}
	writeCaptionStyle(&b, "Caption", font, caption)
	if secondary != nil {
		second := *secondary
		if second.FontName == "" {
			second.FontName = font
		}
		writeCaptionStyle(&b, "Caption2", second.FontName, second)
	}
	for _, p := range titlePresets {
		border, outline, back := 1, p.outline, assColor("#000000", 0)
		if p.box {
			border, back = 3, assColor("#000000", p.opacity)
		}
		fmt.Fprintf(&b, "Style: Title-%s,Microsoft YaHei,%g,%s,&H000000FF,%s,%s,%d,0,0,0,100,100,0,0,%d,%g,0,%d,%g,%g,%g,1\n",
			p.id, p.size, assColor(p.color, 100), back, back, assBool(p.bold), border, outline, p.alignment, p.marginH, p.marginH, p.marginV)
	}
	b.WriteString("\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	layers := strings.NewReplacer(captionPrimaryMark, `{\rCaption}`, captionSecondaryMark, `{\rCaption2}`)
	if secondary == nil {
		layers = strings.NewReplacer(captionPrimaryMark, "", captionSecondaryMark, "")
	}
	for _, c := range captions {
		if text := layers.Replace(assText(c.Text)); text != "" && c.EndMs > c.StartMs {
			fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Caption,,0,0,0,,%s\n", assTime(c.StartMs), assTime(c.EndMs), text)
		}
	}
	for _, t := range titles {
		preset := titlePresets[max(0, titlePresetIndex(t.Preset))]
		if assText(t.Text) == "" {
			continue
		}
		for _, e := range titleEvents(t, preset, resX, resY) {
			fmt.Fprintf(&b, "Dialogue: 1,%s,%s,Title-%s,,0,0,0,,%s\n", assTime(e.start), assTime(e.end), preset.id, e.text)
		}
	}
	return b.String()
}

func writeCaptionStyle(b *strings.Builder, name, font string, s styles.Style) {
	fmt.Fprintf(b, "Style: %s,%s,%g,%s,&H000000FF,%s,%s,%d,%d,%d,0,100,100,0,0,%d,%g,%g,%d,%g,%g,%g,1\n",
		name, font, max(1, s.FontSize), assColor(s.PrimaryColor, 100), assColor(s.OutlineColor, 100), assColor(s.BackColor, s.BackOpacity),
		assBool(s.Bold), assBool(s.Italic), assBool(s.Underline), max(1, s.BorderStyle), s.Outline, s.Shadow, max(1, s.Alignment), s.MarginL, s.MarginR, s.MarginV)
}

// titleEvent is one ASS event of a title: a title with animations plays as
// an entry, a hold and an exit event, so each phase has its own tags and a
// slide in and a slide out never fight over one \move.
type titleEvent struct {
	start, end int64
	text       string
}

// titleEvents writes a title as one event, or as entry, hold and exit
// events when it has animations. Times of \t, \move and \fad are relative
// to each event.
func titleEvents(t sequenceTitle, preset titlePreset, resX, resY int) []titleEvent {
	var base strings.Builder
	if t.Size > 0 {
		fmt.Fprintf(&base, `\fs%g`, clampF(t.Size, 8, 96))
	}
	if c := strings.TrimSpace(t.Color); c != "" {
		hex := strings.TrimPrefix(c, "#")
		if len(hex) == 6 {
			fmt.Fprintf(&base, `\1c&H%s%s%s&`, strings.ToUpper(hex[4:6]), strings.ToUpper(hex[2:4]), strings.ToUpper(hex[0:2]))
		}
	}
	align := preset.alignment
	if t.Alignment >= 1 && t.Alignment <= 9 {
		align = t.Alignment
		fmt.Fprintf(&base, `\an%d`, align)
	}
	text := assText(t.Text)
	end := t.Start + t.Length
	wrap := func(tags string) string {
		if tags = base.String() + tags; tags == "" {
			return ""
		}
		return "{" + tags + "}"
	}
	if t.AnimIn == "" && t.AnimOut == "" && t.AnimHold == "" {
		return []titleEvent{{t.Start, end, wrap("") + text}}
	}
	dur := t.AnimMs
	if dur <= 0 {
		dur = 300
	}
	dur = min(dur, max(80, t.Length/3))
	din, dout := int64(0), int64(0)
	if t.AnimIn != "" {
		din = dur
	}
	if t.AnimOut != "" {
		dout = dur
	}
	// The anchor a slide moves to and from: \move needs the point the
	// alignment would place the title at.
	px, py := resX/2, resY/2
	switch (align - 1) % 3 {
	case 0:
		px = int(max(24, preset.marginH))
	case 2:
		px = resX - int(max(24, preset.marginH))
	}
	switch (align - 1) / 3 {
	case 0:
		py = resY - int(max(24, preset.marginV))
	case 2:
		py = int(max(24, preset.marginV)) + 20
	}
	var events []titleEvent
	if din > 0 {
		in := ""
		switch t.AnimIn {
		case "fade":
			in = fmt.Sprintf(`\fad(%d,0)`, din)
		case "pop":
			in = fmt.Sprintf(`\fscx65\fscy65\t(0,%d,\fscx100\fscy100)\fad(%d,0)`, din, min(din, 180))
		case "zoom":
			in = fmt.Sprintf(`\fscx140\fscy140\t(0,%d,\fscx100\fscy100)\fad(%d,0)`, din, din)
		case "slide-up", "slide-down":
			dy := 26
			if t.AnimIn == "slide-down" {
				dy = -26
			}
			in = fmt.Sprintf(`\move(%d,%d,%d,%d,0,%d)\fad(%d,0)`, px, py+dy, px, py, din, min(din, 200))
		case "typewriter":
			events = append(events, typewriterEvents(t.Text, t.Start, din, wrap(""))...)
		}
		if t.AnimIn != "typewriter" {
			events = append(events, titleEvent{t.Start, t.Start + din, wrap(in) + text})
		}
	}
	if hold := holdTags(t.AnimHold, end-dout-(t.Start+din)); end-dout > t.Start+din {
		events = append(events, titleEvent{t.Start + din, end - dout, wrap(hold) + text})
	}
	if dout > 0 {
		out := ""
		switch t.AnimOut {
		case "fade":
			out = fmt.Sprintf(`\fad(0,%d)`, dout)
		case "pop":
			out = fmt.Sprintf(`\t(0,%d,\fscx60\fscy60)\fad(0,%d)`, dout, dout)
		case "zoom":
			out = fmt.Sprintf(`\t(0,%d,\fscx140\fscy140)\fad(0,%d)`, dout, dout)
		case "slide-up", "slide-down":
			dy := 26
			if t.AnimOut == "slide-up" {
				dy = -26
			}
			out = fmt.Sprintf(`\move(%d,%d,%d,%d,0,%d)\fad(0,%d)`, px, py, px, py+dy, dout, dout)
		}
		events = append(events, titleEvent{end - dout, end, wrap(out) + text})
	}
	return events
}

// holdTags repeat a short loop through the hold phase. A transform runs
// once, so a loop is a series of transforms; it stops after 60 cycles.
func holdTags(kind string, length int64) string {
	var period int64
	var on, off string
	switch kind {
	case "breathe":
		period, on, off = 1200, `\fscx106\fscy106`, `\fscx100\fscy100`
	case "wobble":
		period, on, off = 800, `\frz3`, `\frz-3`
	case "blink":
		period, on, off = 1000, `\alpha&H90&`, `\alpha&H00&`
	default:
		return ""
	}
	var o strings.Builder
	for k := int64(0); k < 60 && k*period < length; k++ {
		at := k * period
		fmt.Fprintf(&o, `\t(%d,%d,%s)\t(%d,%d,%s)`, at, at+period/2, on, at+period/2, at+period, off)
	}
	return o.String()
}

// typewriterEvents reveal the text a few characters at a time. Hidden
// characters stay in the line, transparent, so the layout never moves.
func typewriterEvents(raw string, start, length int64, tags string) []titleEvent {
	runes := []rune(strings.TrimSpace(raw))
	steps := min(len(runes), 40)
	if steps == 0 {
		return nil
	}
	var events []titleEvent
	for k := 1; k <= steps; k++ {
		shown := len(runes) * k / steps
		from, to := start+length*int64(k-1)/int64(steps), start+length*int64(k)/int64(steps)
		text := assText(string(runes[:shown]))
		if rest := assText(string(runes[shown:])); rest != "" {
			text += `{\alpha&HFF&}` + rest
		}
		events = append(events, titleEvent{from, to, tags + text})
	}
	return events
}

var silenceLine = regexp.MustCompile(`silence_(start|end): (-?[0-9.]+)`)

// speechRanges finds where a source speaks: FFmpeg's silencedetect marks
// the quiet stretches, and what is left, padded so words keep their
// breath, is kept. A recording with no silence is one range.
func speechRanges(ctx context.Context, ff, path string, length time.Duration) ([]flowSpan, error) {
	cmd := jobs.CommandContext(ctx, ff, "-nostdin", "-hide_banner", "-i", path, "-map", "0:a:0", "-af", "silencedetect=noise=-35dB:d=0.6", "-f", "null", "-")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	end := length.Milliseconds()
	const pad = 150
	var spans []flowSpan
	cursor, quietFrom := int64(0), int64(-1)
	scan := bufio.NewScanner(stderr)
	for scan.Scan() {
		m := silenceLine.FindStringSubmatch(scan.Text())
		if m == nil {
			continue
		}
		at, _ := strconv.ParseFloat(m[2], 64)
		ms := max(0, min(end, int64(at*1000)))
		if m[1] == "start" {
			quietFrom = ms
			continue
		}
		if quietFrom >= 0 {
			if stop := min(end, quietFrom+pad); stop > cursor {
				spans = append(spans, flowSpan{Start: cursor, End: stop})
			}
			cursor, quietFrom = max(0, ms-pad), -1
		}
	}
	if err = cmd.Wait(); err != nil {
		return nil, err
	}
	if quietFrom < 0 && cursor < end {
		spans = append(spans, flowSpan{Start: cursor, End: end})
	} else if quietFrom > cursor {
		spans = append(spans, flowSpan{Start: cursor, End: min(end, quietFrom+pad)})
	}
	// Ranges that touch after padding are one.
	var merged []flowSpan
	for _, s := range spans {
		if s.End-s.Start < 100 {
			continue
		}
		if k := len(merged) - 1; k >= 0 && s.Start <= merged[k].End {
			merged[k].End = max(merged[k].End, s.End)
			continue
		}
		merged = append(merged, s)
	}
	return merged, nil
}
