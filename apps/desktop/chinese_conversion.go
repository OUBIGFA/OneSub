package main

import (
	"context"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func (a *NativeApp) chineseConversionMenu(c *ui.Context, layout subtitleToolbarLayout) {
	label := locales.ChineseConvert()
	button := subtitleMenuTool(c, label, "languages", layout, func() []menuCommand {
		return []menuCommand{
			{Label: locales.ChineseToSimplified(), Run: func() { a.convertChinese("simplified") }},
			{Label: locales.ChineseToTraditional(), Run: func() { a.convertChinese("traditional") }},
		}
	})
	hint := locales.ChineseConvertAllHint(a.textTargetLabel(a.editRebuiltSource))
	if a.subtitleSelectionMode() {
		hint = locales.ChineseConvertSelectedHint(a.textTargetLabel(a.editRebuiltSource))
	}
	button.Tooltip(hint).Disabled(a.workbenchBusy() || a.showsTranslationProgress() || len(a.activeDocument().Cues) == 0)
}

func (a *NativeApp) convertChinese(direction string) {
	if a.workbenchBusy() || a.snapshot == nil || a.showsTranslationProgress() || !a.commitEdit(true) {
		return
	}
	a.runTimed(timingSubtitle, false, locales.ChineseConvert(), a.chineseConversionWork(direction))
}

// Freeze the text layer and selection before the worker starts. Apply through
// the normal atomic text-edit path, preserving format checks, locks and undo.
func (a *NativeApp) chineseConversionWork(direction string) func(context.Context) (func(), error) {
	doc, revision, client := a.activeDocument(), a.snapshot.Revision, a.styleClient
	track := a.textTarget(a.editRebuiltSource)
	selected := a.subtitleChecked[a.subtitleTab]
	selectionMode := a.subtitleSelectionMode()
	edits := []project.Edit{}
	texts := []string{}
	for _, cue := range doc.Cues {
		text, ok := listTargetText(cue, track)
		if !ok || selectionMode && !selected[cue.ID] {
			continue
		}
		edits = append(edits, project.Edit{ID: cue.ID, Track: track, StartMs: cue.StartMs, EndMs: cue.EndMs})
		texts = append(texts, text)
	}
	return func(ctx context.Context) (func(), error) {
		if len(texts) == 0 {
			return nil, nil
		}
		converted, err := client.ConvertChinese(ctx, direction, texts)
		if err != nil {
			return nil, err
		}
		changed := []project.Edit{}
		for i, text := range converted {
			if text != texts[i] {
				edit := edits[i]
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
