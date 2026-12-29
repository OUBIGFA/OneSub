// Package styles implements SmartSub's MIT font resolver, ASS builder, and
// Apache-2.0 OpenCC Chinese converter directly in pure Go.
package styles

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

type Style struct {
	FontName        string   `json:"fontName"`
	FontSize        float64  `json:"fontSize"`
	PrimaryColor    string   `json:"primaryColor"`
	OutlineColor    string   `json:"outlineColor"`
	BackColor       string   `json:"backColor"`
	BackOpacity     float64  `json:"backOpacity"`
	Bold            bool     `json:"bold"`
	Italic          bool     `json:"italic"`
	Underline       bool     `json:"underline"`
	BorderStyle     int      `json:"borderStyle"`
	Outline         float64  `json:"outline"`
	Shadow          float64  `json:"shadow"`
	Alignment       int      `json:"alignment"`
	MarginL         float64  `json:"marginL"`
	MarginR         float64  `json:"marginR"`
	MarginV         float64  `json:"marginV"`
	SecondLineColor string   `json:"secondLineColor,omitempty"`
	HighlightColor  string   `json:"highlightColor,omitempty"`
	HighlightTerms  []string `json:"highlightTerms,omitempty"`
	GlowColor       string   `json:"glowColor,omitempty"`
	Glow            float64  `json:"glow,omitempty"`
}
type Preset struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Style Style  `json:"style"`
}
type Font struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Available   bool   `json:"available"`
}
type Catalog struct {
	Presets      []Preset `json:"presets"`
	DefaultStyle Style    `json:"defaultStyle"`
	Fonts        []Font   `json:"fonts"`
}
type Document struct {
	ASS   string `json:"ass"`
	Style Style  `json:"style"`
	Fonts []struct {
		Name   string `json:"name"`
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	} `json:"fonts"`
	Report struct {
		MissingGlyphs []string                            `json:"missingGlyphs"`
		Fallbacks     []struct{ From, To, Sample string } `json:"fallbacks"`
	} `json:"report"`
}
type Client struct{ Executable, Scratch string }

// ConvertChinese uses the embedded Apache-2.0 OpenCC dictionaries directly in Go.
func (c Client) ConvertChinese(ctx context.Context, direction string, texts []string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := convertChineseTexts(direction, texts)
	if err != nil {
		return nil, errors.New(locales.ErrStyle(workerMessage(err.Error())))
	}
	if err == nil && len(result) != len(texts) {
		err = errors.New(locales.ErrChineseResult())
	}
	return result, err
}

func (c Client) Catalog(ctx context.Context) (Catalog, error) {
	if err := ctx.Err(); err != nil {
		return Catalog{}, err
	}
	return Catalog{
		Presets:      builtinStylePresets(),
		DefaultStyle: defaultCatalogStyle(),
		Fonts:        listSubtitleFonts(),
	}, nil
}

// Build turns cues into SmartSub's ASS. frameAspect is the video's display
// width / height (0 when unknown): libass scales horizontal borders with
// the frame width, so the box padding is corrected to be equal on all sides.
func (c Client) Build(ctx context.Context, cues []subtitle.Cue, style Style, frameAspect float64) (Document, error) {
	if err := ctx.Err(); err != nil {
		return Document{}, err
	}
	sc := make([]styleCue, len(cues))
	for i, cue := range cues {
		sc[i] = styleCue{Cue: cue}
	}
	return c.buildOrResolve(sc, "", style, nil, frameAspect)
}

// BuildOutput delegates both language layers to the same SmartSub generator.
func (c Client) BuildOutput(ctx context.Context, doc subtitle.Document, style, secondary Style, options subtitle.OutputOptions, frameAspect float64) (Document, error) {
	selected, err := subtitle.SelectOutput(doc, options)
	if err != nil {
		return Document{}, err
	}
	o := options.Normalized()
	if o.Mode != "bilingual" {
		return c.Build(ctx, selected.Cues, style, frameAspect)
	}
	cues := make([]styleCue, 0, len(selected.Cues))
	for _, cue := range doc.Cues {
		if o.SkipMissing && cue.MissingTranslation() {
			continue
		}
		primary, second := cue.Text, subtitle.SourceText(cue)
		if o.Primary == "source" {
			primary, second = second, primary
		}
		if o.ShowSpeakers {
			// Prefix the first visible language layer, never both layers.
			first := primary
			if o.SourceFirst != (o.Primary == "source") {
				first = second
			}
			projected := cue
			projected.Text = first
			prefixed := subtitle.WithSpeakerNames(subtitle.Document{Speakers: doc.Speakers, Cues: []subtitle.Cue{projected}}).Cues[0].Text
			if o.SourceFirst != (o.Primary == "source") {
				second = prefixed
			} else {
				primary = prefixed
			}
		}
		cue.Text = primary
		cues = append(cues, styleCue{Cue: cue, SecondaryText: second, HasSecondaryText: true})
	}
	if err := ctx.Err(); err != nil {
		return Document{}, err
	}
	return c.buildOrResolve(cues, "", style, &bilingualOptions{
		SecondaryStyle: secondary,
		SecondaryFirst: o.SourceFirst != (o.Primary == "source"),
	}, frameAspect)
}

func (c Client) Resolve(ctx context.Context, ass string, style Style) (Document, error) {
	if err := ctx.Err(); err != nil {
		return Document{}, err
	}
	if strings.TrimSpace(ass) == "" {
		return Document{}, errors.New(locales.ErrStyle(workerMessage("E_NO_ASS")))
	}
	return c.buildOrResolve(nil, ass, style, nil, 0)
}

func (c Client) buildOrResolve(cues []styleCue, importedASS string, style Style, bilingual *bilingualOptions, frameAspect float64) (Document, error) {
	globalFonts.prepare(false)
	if importedASS == "" {
		plainCues := make([]subtitle.Cue, len(cues))
		for i, cue := range cues {
			plainCues[i] = cue.Cue
		}
		if err := validateStyleCues(plainCues); err != nil {
			return Document{}, errors.New(locales.ErrStyle(workerMessage(err.Error())))
		}
	}
	resolvedFont, err := resolveBurnFontName(style.FontName)
	if err != nil {
		return Document{}, errors.New(locales.ErrStyle(workerMessage(err.Error())))
	}
	style.FontName = resolvedFont
	var biCopy *bilingualOptions
	if bilingual != nil {
		secCues := make([]subtitle.Cue, len(cues))
		for i, cue := range cues {
			secCues[i] = cue.Cue
			secCues[i].Text = cue.SecondaryText
		}
		if err := validateStyleCues(secCues); err != nil {
			return Document{}, errors.New(locales.ErrStyle(workerMessage(err.Error())))
		}
		secFont, err := resolveBurnFontName(bilingual.SecondaryStyle.FontName)
		if err != nil {
			return Document{}, errors.New(locales.ErrStyle(workerMessage(err.Error())))
		}
		cp := *bilingual
		cp.SecondaryStyle.FontName = secFont
		biCopy = &cp
	}
	assText := importedASS
	if assText == "" {
		assText, err = buildAssDocument(cues, style, biCopy, measureStyleFont, frameAspect)
		if err != nil {
			return Document{}, errors.New(locales.ErrStyle(workerMessage(err.Error())))
		}
	}
	report := newFontFallbackReport()
	resolvedASS, fontNames, err := resolveAssFonts(assText, style.FontName, report)
	if err != nil {
		return Document{}, errors.New(locales.ErrStyle(workerMessage(err.Error())))
	}
	if importedASS != "" && resolvedASS != importedASS {
		return Document{}, errors.New(locales.ErrStyle(workerMessage("E_ASS_FONT")))
	}
	fontsDir := filepath.Join(c.Scratch, "fonts")
	if c.Scratch == "" {
		fontsDir = ""
	}
	collected, err := collectFonts(fontNames, fontsDir)
	if err != nil {
		return Document{}, errors.New(locales.ErrStyle(workerMessage(err.Error())))
	}
	var doc Document
	doc.ASS = resolvedASS
	doc.Style = style
	doc.Fonts = make([]struct {
		Name   string `json:"name"`
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	}, len(collected))
	for i, f := range collected {
		doc.Fonts[i].Name = f.Name
		doc.Fonts[i].Path = f.Path
		doc.Fonts[i].SHA256 = f.SHA256
	}
	doc.Report.MissingGlyphs = append([]string{}, report.missingOrder...)
	for _, key := range report.fallbackOrder {
		e := report.fallbacks[key]
		doc.Report.Fallbacks = append(doc.Report.Fallbacks, struct{ From, To, Sample string }{From: e.From, To: e.To, Sample: e.Sample})
	}
	return doc, nil
}

// workerMessage says the style worker's stable E_ codes in the app's
// language. Library messages, such as an unreadable font, pass unchanged.
func workerMessage(message string) string {
	switch message {
	case "E_CHINESE_INPUT":
		return locales.ErrChineseResult()
	case "E_NO_CUES":
		return locales.ErrStyleNoCues()
	case "E_INVALID_CUE":
		return locales.ErrStyleInvalidCue()
	case "E_FONT_CACHE":
		return locales.ErrStyleFontCache()
	case "E_CONTROL_SIZE", "E_INPUT_SIZE":
		return locales.ErrStyleInputSize()
	case "E_PROTOCOL", "E_OPERATION", "E_FONT_DIR":
		return locales.ErrStyleProtocol()
	case "E_NO_ASS":
		return locales.ErrStyleNoAss()
	case "E_ASS_FONT":
		return locales.ErrStyleAssFont()
	}
	if name, ok := strings.CutPrefix(message, "E_FONT_UNAVAILABLE:"); ok {
		return locales.ErrStyleFontUnavailable(name)
	}
	return message
}
