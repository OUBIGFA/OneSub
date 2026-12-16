package main

import (
	"slices"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

// Selection belongs to the visible track, independently of whether a cue can
// still be matched to the other track for retranslation.
func (a *NativeApp) checkedSubtitleIDs() []string {
	ids := []string{}
	for _, cue := range a.activeDocument().Cues {
		if !cue.ReadOnly && a.subtitleChecked[a.subtitleTab][cue.ID] {
			ids = append(ids, cue.ID)
		}
	}
	return ids
}

func (a *NativeApp) checkShortSubtitles(minimum, maximum int) {
	if a.workbenchBusy() || a.snapshot == nil || a.translationLive != nil || !a.commitEdit(true) {
		return
	}
	selected := map[string]bool{}
	track := a.textTarget(a.editRebuiltSource)
	for _, cue := range a.activeDocument().Cues {
		text, ok := listTargetText(cue, track)
		if count := subtitle.CharacterCount(text); ok && count >= minimum && count <= maximum {
			selected[cue.ID] = true
		}
	}
	// Replace old checks so an earlier selection cannot delete unrelated cues.
	a.subtitleChecked[a.subtitleTab] = selected
	a.pendingClick, a.rowClick = nil, nil
}

func (a *NativeApp) shortSubtitleMenu(c *ui.Context, layout subtitleToolbarLayout) {
	label := locales.SubtitleSelectShort()
	button := subtitleMenuTool(c, label, "sliders-horizontal", layout, func() []menuCommand {
		return []menuCommand{
			{Label: locales.SubtitleSelectOne(), Run: func() { a.checkShortSubtitles(1, 1) }},
			{Label: locales.SubtitleSelectTwo(), Run: func() { a.checkShortSubtitles(2, 2) }},
			{Label: locales.SubtitleSelectOneOrTwo(), Run: func() { a.checkShortSubtitles(1, 2) }},
		}
	})
	button.Tooltip(locales.SubtitleSelectShortHint(a.textTargetLabel(a.editRebuiltSource))).Disabled(a.workbenchBusy() || a.translationLive != nil || len(a.activeDocument().Cues) == 0)
}

func (a *NativeApp) deleteCheckedSubtitles() {
	if a.workbenchBusy() || a.snapshot == nil || a.store == nil || a.translationLive != nil || !a.commitEdit(true) {
		return
	}
	ids := a.checkedSubtitleIDs()
	if len(ids) == 0 {
		return
	}
	at := slices.IndexFunc(a.activeDocument().Cues, func(cue subtitle.Cue) bool { return cue.ID == ids[0] })
	if _, err := a.store.DeleteCues(uuid.NewString(), a.snapshot.Revision, a.subtitleTab == 0, ids); err != nil {
		a.showError("structure", err.Error())
		return
	}
	a.refreshAfterStructure(at)
	a.status = locales.SubtitleDeleted()
	a.notifyProjectUndo(locales.ToastSubtitlesDeleted(len(ids)))
}
