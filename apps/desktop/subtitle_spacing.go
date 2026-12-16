package main

import (
	"context"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func (a *NativeApp) subtitleSpacingButton(c *ui.Context, layout subtitleToolbarLayout) {
	hint := locales.TextAutoSpaceAllHint(a.textTargetLabel(a.editRebuiltSource))
	if a.subtitleSelectionMode() {
		hint = locales.TextAutoSpaceSelectedHint(a.textTargetLabel(a.editRebuiltSource))
	}
	subtitleTool(c, locales.TextAutoSpace(), "text-format", layout).Tooltip(hint).
		Disabled(a.workbenchBusy() || a.showsTranslationProgress() || len(a.activeDocument().Cues) == 0).
		OnClick(a.autoSpaceSubtitles)
}

func (a *NativeApp) autoSpaceSubtitles() {
	if a.workbenchBusy() || a.snapshot == nil || a.showsTranslationProgress() || !a.commitEdit(true) {
		return
	}
	a.runTimed(timingSubtitle, false, locales.TextAutoSpace(), a.subtitleSpacingWork())
}

func (a *NativeApp) punctuationWidthMenu(c *ui.Context, layout subtitleToolbarLayout) {
	button := subtitleMenuTool(c, locales.PunctuationWidth(), "type", layout, func() []menuCommand {
		return []menuCommand{
			{Label: locales.ToFullWidth(), Run: func() { a.convertPunctuationWidth(subtitle.WidthFull) }},
			{Label: locales.ToHalfWidth(), Run: func() { a.convertPunctuationWidth(subtitle.WidthHalf) }},
		}
	})
	hint := locales.PunctuationWidthAllHint(a.textTargetLabel(a.editRebuiltSource))
	if a.subtitleSelectionMode() {
		hint = locales.PunctuationWidthSelectedHint(a.textTargetLabel(a.editRebuiltSource))
	}
	button.Tooltip(hint).Disabled(a.workbenchBusy() || a.showsTranslationProgress() || len(a.activeDocument().Cues) == 0)
}

// The toolbar command converts the chosen text now, whatever the shared
// recognition and translation option says.
func (a *NativeApp) convertPunctuationWidth(width string) {
	if a.workbenchBusy() || a.snapshot == nil || a.showsTranslationProgress() || !a.commitEdit(true) {
		return
	}
	options := subtitle.PunctuationOptions{Width: width}
	a.runTimed(timingSubtitle, false, locales.PunctuationWidth(), a.textTransformWork(func(text string) (string, error) { return options.Apply(text), nil }))
}

// Freeze the target and selection before background processing. The existing
// text-edit transaction validates formats and gives the whole batch one undo.
func (a *NativeApp) subtitleSpacingWork() func(context.Context) (func(), error) {
	return a.textTransformWork(subtitle.AutoSpace)
}

// textTransformWork changes the chosen text track of every cue, or of the
// selected cues, with transform.
func (a *NativeApp) textTransformWork(transform func(string) (string, error)) func(context.Context) (func(), error) {
	doc, revision := a.activeDocument(), a.snapshot.Revision
	track := a.textTarget(a.editRebuiltSource)
	selectionMode := a.subtitleSelectionMode()
	edits := []project.Edit{}
	for _, cue := range doc.Cues {
		text, ok := listTargetText(cue, track)
		if !ok || selectionMode && !a.subtitleChecked[a.subtitleTab][cue.ID] {
			continue
		}
		edits = append(edits, project.Edit{ID: cue.ID, Track: track, Text: text, StartMs: cue.StartMs, EndMs: cue.EndMs})
	}
	return func(ctx context.Context) (func(), error) {
		changed := []project.Edit{}
		for _, edit := range edits {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			text, err := transform(edit.Text)
			if err != nil {
				return nil, err
			}
			if text != edit.Text {
				edit.Text = text
				changed = append(changed, edit)
			}
		}
		apply, err := a.listTextEditWorkFor(doc, revision, changed)(ctx)
		if err != nil {
			return nil, err
		}
		return func() {
			if apply != nil {
				apply()
			}
			a.status = locales.TextProcessResult(len(changed))
			if len(changed) > 0 {
				a.notifyProjectUndo(a.status)
			}
		}, nil
	}
}
