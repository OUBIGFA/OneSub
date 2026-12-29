package translator

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// Findings is the unchanged subtitle skill's complete-file report. Warnings
// remain visible and are not evidence of semantic or acoustic correctness.
type Findings struct {
	Format   string   `json:"format"`
	Language string   `json:"lang"`
	Blocks   int      `json:"blocks"`
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
	Notes    []string `json:"notes"`
}

type Checker struct {
	Executable, SkillRoot, Scratch string
	Subtitle                       subtitle.Client
}

// Check serializes one whole document with libse before invoking the original
// checker. We do not concatenate batch fragments or normalize strict ASS with
// an assembler: the original document's metadata remains authoritative.
// strict compares block by block, for a timeline kept as it was; a rebuilt
// one is checked against the source's speech, as the skill checks it.
func (c Checker) Check(ctx context.Context, source, candidate subtitle.Document, language string, strict bool) (Findings, error) {
	result, _, err := c.CheckFile(ctx, source, candidate, language, strict)
	return result, err
}

// CheckFile returns the exact candidate bytes checked by the built-in Go checker. Callers
// publishing in the original format can reuse them after checking Errors.
func (c Checker) CheckFile(ctx context.Context, source, candidate subtitle.Document, language string, strict bool) (Findings, []byte, error) {
	var result Findings
	if source.Format != candidate.Format {
		return result, nil, errors.New(locales.ErrCheckFormatChange())
	}
	switch source.Format {
	case "srt", "vtt", "ass", "ssa":
	default:
		return result, nil, errors.New(locales.ErrCheckFormat())
	}
	if err := ctx.Err(); err != nil {
		return result, nil, err
	}
	source.TargetFormat, candidate.TargetFormat = source.Format, source.Format
	sourceBytes, err := c.Subtitle.Write(ctx, source)
	if err != nil {
		return result, nil, apperr.Wrap(locales.ErrCheckSubtitle(err.Error()), err)
	}
	encoded, err := c.Subtitle.Write(ctx, candidate)
	if err != nil {
		return result, nil, apperr.Wrap(locales.ErrCheckSubtitle(err.Error()), err)
	}
	langConfig := filepath.Join(c.SkillRoot, "config", "language_profiles.json")
	result, err = checkSubtitleDocuments(encoded, sourceBytes, candidate.Format, language, langConfig, strict)
	if err != nil {
		return result, nil, errors.New(locales.ErrCheck(checkerMessage(err.Error())))
	}
	if result.Blocks != len(candidate.Cues) {
		return result, nil, errors.New(locales.ErrCheckCount())
	}
	if err != nil || len(result.Errors) != 0 {
		return result, nil, err
	}
	return result, encoded, nil
}

// checkerMessage says the skill checker worker's stable E_ codes in the
// app's language; the checker's own findings are reported unchanged.
func checkerMessage(message string) string {
	switch message {
	case "E_CONTROL_SIZE", "E_PROTOCOL":
		return locales.ErrCheckProtocol()
	case "E_INPUT":
		return locales.ErrCheckInput()
	case "E_RESULT":
		return locales.ErrCheckResult()
	}
	return message
}
