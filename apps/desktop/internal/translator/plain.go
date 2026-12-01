package translator

import (
	"errors"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// Older identity checkpoints can resume, but an optimized timeline must never
// be silently applied to an ordinary run. Old context and budgets are ignored.
func validatePlainResume(doc subtitle.Document, resume *ResumeState) error {
	if len(doc.Cues) != len(resume.Units.Cues) {
		return errors.New(locales.TranslationResumeStale())
	}
	for i, cue := range doc.Cues {
		old := resume.Units.Cues[i]
		if cue.ID != old.ID || cue.StartMs != old.StartMs || cue.EndMs != old.EndMs || cue.Text != old.Text {
			return errors.New(locales.TranslationResumeStale())
		}
	}
	for i, text := range resume.Completed {
		if i < 0 || i >= len(doc.Cues) || strings.TrimSpace(text) == "" {
			return errors.New(locales.TranslationResumeStale())
		}
		cue := doc.Cues[i]
		if cue.ReadOnly || cue.TextLocked || !sameMarkup(cue.Text, text) {
			return errors.New(locales.TranslationResumeStale())
		}
	}
	return nil
}
