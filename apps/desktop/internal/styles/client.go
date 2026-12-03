// Package styles calls SmartSub's font and ASS modules (with the registered
// font-alias fix) through a one-shot worker. There is deliberately no second ASS builder in Go.
package styles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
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

// ConvertChinese uses the bundled OpenCC dictionaries in one batch process.
func (c Client) ConvertChinese(ctx context.Context, direction string, texts []string) ([]string, error) {
	var result []string
	err := c.call(ctx, "chinese", map[string]any{"direction": direction, "texts": texts}, &result)
	if err == nil && len(result) != len(texts) {
		err = errors.New(locales.ErrChineseResult())
	}
	return result, err
}

func (c Client) Catalog(ctx context.Context) (Catalog, error) {
	var result Catalog
	err := c.call(ctx, "catalog", nil, &result)
	return result, err
}

// Build turns cues into SmartSub's ASS. frameAspect is the video's display
// width / height (0 when unknown): libass scales horizontal borders with
// the frame width, so the box padding is corrected to be equal on all sides.
func (c Client) Build(ctx context.Context, cues []subtitle.Cue, style Style, frameAspect float64) (Document, error) {
	var result Document
	err := c.call(ctx, "build", map[string]any{"cues": cues, "style": style, "frameAspect": frameAspect}, &result)
	return result, err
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
	type bilingualCue struct {
		subtitle.Cue
		SecondaryText string `json:"secondaryText"`
	}
	cues := make([]bilingualCue, 0, len(selected.Cues))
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
		cues = append(cues, bilingualCue{cue, second})
	}
	var result Document
	err = c.call(ctx, "build", map[string]any{"cues": cues, "style": style, "frameAspect": frameAspect, "bilingual": map[string]any{"secondaryStyle": secondary, "secondaryFirst": o.SourceFirst != (o.Primary == "source")}}, &result)
	return result, err
}

func (c Client) Resolve(ctx context.Context, ass string, style Style) (Document, error) {
	var result Document
	err := c.call(ctx, "resolve", map[string]any{"ass": ass, "style": style}, &result)
	return result, err
}
func (c Client) call(ctx context.Context, operation string, input any, result any) error {
	dir, err := os.MkdirTemp(c.Scratch, "style-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	inputPath, outputPath := filepath.Join(dir, "input.json"), filepath.Join(dir, "output.json")
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		if err = os.WriteFile(inputPath, data, 0600); err != nil {
			return err
		}
	}
	request, err := json.Marshal(map[string]any{"protocol": 1, "requestId": filepath.Base(dir), "operation": operation, "inputPath": inputPath, "outputPath": outputPath, "fontsPath": filepath.Join(c.Scratch, "fonts")})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := jobs.CommandContext(ctx, c.Executable)
	cmd.Stdin = bytes.NewReader(request)
	stdout := &jobs.BoundedBuffer{Limit: 1024 * 1024}
	stderr := &jobs.BoundedBuffer{Limit: 64 * 1024}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	runErr := cmd.Run()
	var reply struct {
		Protocol  int
		RequestID string
		OK        bool
		Error     string
	}
	if err = json.Unmarshal(stdout.Bytes(), &reply); err != nil || reply.Protocol != 1 || reply.RequestID != filepath.Base(dir) {
		return apperr.Wrap(locales.ErrStyleWorker(fmt.Sprint(runErr)), runErr)
	}
	if !reply.OK {
		return errors.New(locales.ErrStyle(workerMessage(reply.Error)))
	}
	if runErr != nil {
		return runErr
	}
	output, err := os.Open(outputPath)
	if err != nil {
		return err
	}
	defer output.Close()
	info, err := output.Stat()
	if err != nil {
		return err
	}
	if info.Size() > 64*1024*1024 {
		return errors.New(locales.ErrStyleSize())
	}
	// Read the checked file through a limit as well, so growth after Stat
	// cannot bypass the artifact bound.
	data, err := io.ReadAll(io.LimitReader(output, 64*1024*1024+1))
	if err != nil {
		return err
	}
	if len(data) > 64*1024*1024 {
		return errors.New(locales.ErrStyleSize())
	}
	return json.Unmarshal(data, result)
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
