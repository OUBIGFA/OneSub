package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
)

// Edits always reach the project; "saved" means written to a subtitle file.
// Each track (0 source, 1 translation) remembers the file it was last
// written to and a digest of what was written, so undoing back to that
// state is not reported as unsaved.

func trackHash(doc subtitle.Document, track int) string {
	h := sha256.New()
	for _, cue := range doc.Cues {
		text := subtitle.SourceText(cue)
		if track == 1 {
			// File-level dirty state follows the translation-only save format.
			// Rebuilt source corrections remain in the recovery project.
			text = "\x00"
			if cue.Translated {
				text = cue.Text
			}
		}
		fmt.Fprintf(h, "%s\x1f%d\x1f%d\x1f%s\x1e", cue.ID, cue.StartMs, cue.EndMs, text)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// setSnapshot replaces the shown project state and re-evaluates which tracks
// differ from their files.
func (a *NativeApp) setSnapshot(state project.Snapshot) {
	if a.snapshot == nil || a.snapshot.Manifest.ID != state.Manifest.ID {
		a.subtitleChecked = [2]map[string]bool{}
		a.retranslation, a.retranslationNext = nil, nil
		a.problems = subtitleProblemState{} // Font diagnoses belong to this project.
	}
	for track, checked := range a.subtitleChecked {
		present := map[string]bool{}
		for _, cue := range state.TrackDocument(track).Cues {
			present[cue.ID] = true
		}
		for id := range checked {
			if !present[id] {
				delete(checked, id)
			}
		}
	}
	a.snapshot = &state
	a.recheckError()
	a.splitSkipped = nil
	a.selected = min(a.selected, len(a.activeDocument().Cues)-1)
	if a.selected < 0 && len(a.activeDocument().Cues) > 0 {
		a.selected = 0
	}
	a.previewPending = true
	a.refreshUnsaved()
}
func (a *NativeApp) refreshUnsaved() {
	for track := range a.unsaved {
		if track == 2 && !a.proofreadingSourceTracked {
			a.unsaved[track] = false
			continue
		}
		// Deleting the last row must still leave a saved track dirty.
		a.unsaved[track] = a.snapshot != nil && (track == 0 || a.trackHasContent(track) || a.savedPath[track] != "") && trackHash(a.snapshot.TrackDocument(track), track) != a.savedHash[track]
	}
}
func (a *NativeApp) markSaved(track int, path string) {
	a.savedPath[track] = path
	a.savedHash[track] = ""
	if a.snapshot != nil {
		a.savedHash[track] = trackHash(a.snapshot.TrackDocument(track), track)
	}
	// Subtitles without a file of their own, as recognition results, stay
	// unsaved until written somewhere.
	if track == 0 && path == "" && a.snapshot != nil && len(a.snapshot.TrackDocument(0).Cues) > 0 {
		a.savedHash[track] = ""
	}
	a.refreshUnsaved()
}
func (a *NativeApp) trackUnsaved(track int) bool {
	editing := a.subtitleTab
	if a.proofreadingSourceTracked && a.subtitleTab == 1 && a.editRebuiltSource {
		editing = 2
	}
	return a.unsaved[track] || a.editPending && track == editing
}
func (a *NativeApp) trackHasContent(track int) bool {
	if a.snapshot == nil {
		return false
	}
	if track == 0 {
		return len(a.snapshot.TrackDocument(0).Cues) > 0
	}
	for _, cue := range a.snapshot.Document.Cues {
		if track == 2 {
			if strings.TrimSpace(subtitle.SourceText(cue)) != "" {
				return true
			}
			continue
		}
		if track == 0 || cue.Translated {
			return true
		}
	}
	return false
}

// originalSubtitlePath is the imported subtitle file the source track may
// overwrite; recognition output inside the app's data is not one.
func (a *NativeApp) originalSubtitlePath() string {
	if a.snapshot == nil || a.snapshot.Manifest.SubtitlePath == "" {
		return ""
	}
	path := a.snapshot.Manifest.SubtitlePath
	if rel, err := filepath.Rel(a.dataRoot, path); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
		return ""
	}
	return path
}

// trackFormats lists the formats a track can be written in. ASS/SSA keeps
// its own format first; SRT and VTT are always available.
func (a *NativeApp) trackFormats() []string {
	formats := []string{"srt", "vtt"}
	if a.snapshot != nil && (a.snapshot.Document.Format == "ass" || a.snapshot.Document.Format == "ssa") {
		formats = append([]string{a.snapshot.Document.Format}, formats...)
	} else if a.snapshot != nil && a.snapshot.Document.Format == "vtt" {
		formats = []string{"vtt", "srt"}
	}
	return formats
}

func (a *NativeApp) trackFileFormats(track int) []string {
	if file := a.proofreadingFiles[track]; file != nil {
		if file.document.Format == "ass" || file.document.Format == "ssa" {
			return []string{file.document.Format, "srt", "vtt"}
		}
		if file.document.Format == "vtt" {
			return []string{"vtt", "srt"}
		}
	}
	return a.trackFormats()
}

// defaultTrackPath proposes a name next to the subtitle or the video:
// lesson.srt for the source, lesson-zh.srt for the translation, in the
// folder chosen for translations if there is one.
func (a *NativeApp) defaultTrackPath(track int) string {
	if a.savedPath[track] != "" {
		return a.savedPath[track]
	}
	base := ""
	if original := a.originalSubtitlePath(); original != "" {
		base = strings.TrimSuffix(original, filepath.Ext(original))
	} else if a.snapshot != nil && a.snapshot.Manifest.MediaPath != "" {
		base = strings.TrimSuffix(a.snapshot.Manifest.MediaPath, filepath.Ext(a.snapshot.Manifest.MediaPath))
	} else if a.snapshot != nil {
		base = a.snapshot.Manifest.Name
	}
	if track == 1 {
		base += "-" + translationSuffix(a.settings.TargetLanguage)
		if a.settings.TranslationDir != "" {
			base = filepath.Join(a.settings.TranslationDir, filepath.Base(base))
		}
	}
	if track == 2 {
		base += "-source"
	}
	return base + "." + a.trackFileFormats(track)[0]
}

func (a *NativeApp) saveTrack(track int, saveAs bool) {
	if track == 1 && a.showsTranslationProgress() {
		return
	}
	if a.proofreading || a.subtitleTab == 1 && a.proofreadingSourceTracked {
		tracks := []int{}
		for _, side := range []int{2, 1} {
			if a.trackUnsaved(side) || saveAs && a.trackHasContent(side) {
				tracks = append(tracks, side)
			}
		}
		if len(tracks) > 0 {
			a.saveTracks(tracks, saveAs, nil)
		}
		return
	}
	a.saveTracks([]int{track}, saveAs, nil)
}

// saveTracks writes tracks one after another. A track without a file asks
// where to save it; a cancelled dialog stops before next runs.
func (a *NativeApp) saveTracks(tracks []int, saveAs bool, next func()) {
	if a.busy || a.snapshot == nil || !a.commitEdit(true) {
		return
	}
	if !a.proofreadingSourceTracked && subtitle.MissingTranslations(a.snapshot.Document) > 0 {
		for _, track := range tracks {
			if track == 1 {
				a.missingSaveOpen = true
				a.missingSaveNext = func() {
					a.run(locales.TaskSaveSubtitles(), a.saveTracksWork(tracks, saveAs, next, true))
				}
				return
			}
		}
	}
	a.run(locales.TaskSaveSubtitles(), a.saveTracksWork(tracks, saveAs, next))
}

// Freeze the save inputs before the task starts; completion only acknowledges
// tracks whose files were actually replaced.
func (a *NativeApp) saveTracksWork(tracks []int, saveAs bool, next func(), skipMissing ...bool) func(context.Context) (func(), error) {
	state := *a.snapshot
	formatsByTrack := [3][]string{a.trackFileFormats(0), a.trackFileFormats(1), a.trackFileFormats(2)}
	paths := [3]string{a.defaultTrackPath(0), a.defaultTrackPath(1), a.defaultTrackPath(2)}
	known := a.savedPath
	return func(ctx context.Context) (func(), error) {
		written := map[int]string{}
		finish := func(proceed bool) func() {
			return func() {
				for track, path := range written {
					switch track {
					case 0:
						a.clearError("recognition-save")
					case 1:
						a.clearError("translation-save")
					}
					a.savedPath[track] = path
					a.savedHash[track] = trackHash(state.TrackDocument(track), track)
				}
				a.refreshUnsaved()
				if len(written) > 0 {
					names := []string{}
					for _, track := range tracks {
						if path, ok := written[track]; ok {
							names = append(names, filepath.Base(path))
						}
					}
					a.status = locales.StatusSavedFiles(strings.Join(names, locales.ListSeparator()))
				}
				if proceed && next != nil {
					next()
				}
			}
		}
		for _, track := range tracks {
			formats := formatsByTrack[track]
			path := known[track]
			if saveAs || path == "" {
				filters := []mygo.FileFilter{}
				for _, format := range formats {
					filters = append(filters, mygo.FileFilter{Name: strings.ToUpper(format), Extensions: []string{format}})
				}
				title := locales.SaveSourceTitle()
				if track == 1 {
					title = locales.SaveTranslationTitle(translationOutputLabel(hasOptimizedTimeline(&state)))
				}
				chosen, err := a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: title, DefaultPath: paths[track], Filters: filters})
				if err != nil {
					return finish(false), err
				}
				if chosen == "" {
					return finish(false), nil
				}
				path = chosen
			}
			format := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
			allowed := false
			for _, candidate := range formats {
				allowed = allowed || candidate == format
			}
			if !allowed {
				format = formats[0]
				path += "." + format
			}
			data, err := a.encodeTrackWithSkipping(ctx, state.TrackDocument(track), track, format, len(skipMissing) > 0 && skipMissing[0])
			if err != nil {
				return finish(false), err
			}
			// The file dialog confirmed any overwrite; the original is also
			// kept byte for byte inside the project.
			if err = subtitle.Replace(path, data); err != nil {
				return finish(false), err
			}
			written[track] = path
		}
		return finish(true), nil
	}
}

// encodeTrack writes one track in a subtitle format through libse. A
// translation with untranslated cues is refused, never filled with source.
func (a *NativeApp) encodeTrack(ctx context.Context, doc subtitle.Document, track int, format string) ([]byte, error) {
	return a.encodeTrackWithSkipping(ctx, doc, track, format, false)
}

func (a *NativeApp) encodeTrackWithSkipping(ctx context.Context, doc subtitle.Document, track int, format string, skipMissing bool) ([]byte, error) {
	if a.proofreadingSourceTracked && track != 0 {
		// A standalone language file contains its available rows only. The
		// absent side remains visibly blank in the bilingual workbench.
		cues := []subtitle.Cue{}
		for _, cue := range doc.Cues {
			text := subtitle.SourceText(cue)
			if track == 1 {
				text = ""
				if cue.Translated {
					text = cue.Text
				}
			}
			if strings.TrimSpace(text) != "" {
				cues = append(cues, cue)
			}
		}
		doc.Cues = cues
	}
	mode := "source"
	if track == 1 {
		mode = "translation"
	}
	document, err := subtitle.SelectOutput(doc, subtitle.OutputOptions{Mode: mode, SkipMissing: skipMissing})
	if err != nil {
		return nil, err
	}
	document.TargetFormat = format
	if file := a.proofreadingFiles[track]; file != nil {
		document.Format, document.Original = file.document.Format, file.document.Original
		for i := range document.Cues {
			if id, ok := file.ids[document.Cues[i].ID]; ok {
				document.Cues[i].ID = id
			}
		}
	}
	return a.worker.Write(ctx, document)
}

// guardUnsaved asks before an action that replaces or closes the workbench
// while a subtitle track differs from its file. next repeats the action.
func (a *NativeApp) guardUnsaved(next func()) bool {
	if !a.commitEdit(true) {
		return true
	}
	if a.skipGuard {
		a.skipGuard = false
		return false
	}
	if !a.unsaved[0] && !a.unsaved[1] && !a.unsaved[2] {
		return false
	}
	if !a.savePromptOpen {
		a.afterSave = next
		a.savePromptOpen = true
	}
	return true
}

func (a *NativeApp) finishSavePrompt(choice string) {
	next := a.afterSave
	a.savePromptOpen, a.afterSave = false, nil
	switch choice {
	case "save":
		tracks := []int{}
		for track, unsaved := range a.unsaved {
			if unsaved {
				tracks = append(tracks, track)
			}
		}
		a.saveTracks(tracks, false, next)
	case "discard":
		a.skipGuard = true
		if next != nil {
			next()
		}
		a.skipGuard = false
	}
}

// unsavedText names each track with unsaved changes and what saving does
// to it, one line each.
func (a *NativeApp) unsavedText() string {
	lines := []string{}
	for track, unsaved := range a.unsaved {
		if !unsaved {
			continue
		}
		name := locales.TabOriginal()
		if track == 2 {
			name = locales.TabSource()
		}
		if track == 1 {
			name = translationOutputLabel(hasOptimizedTimeline(a.snapshot))
		}
		line := locales.SaveNewFile(name)
		if a.savedPath[track] != "" {
			line = locales.SaveOverwrite(name, filepath.Base(a.savedPath[track]))
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// savePromptView asks before an action that would close unsaved subtitles.
// Cancel and Escape close it and keep the work; afterSave is replaced by the
// next prompt.
func (a *NativeApp) savePromptView() {
	if !a.savePromptOpen {
		return
	}
	a.saveChoiceDialog(&a.savePromptOpen, locales.SavePromptTitle(), a.unsavedText(), locales.SaveDiscard(), locales.SaveConfirm(),
		func() { a.finishSavePrompt("discard") }, func() { a.finishSavePrompt("save") })
}

// Save, discard and cancel share the confirmation presentation and preserve
// the existing save transaction; only the affirmative choice writes files.
func (a *NativeApp) saveChoiceDialog(open *bool, title, message, discard, save string, onDiscard, onSave func()) {
	confirmationDialog(func(choice int) {
		switch choice {
		case 1:
			onDiscard()
		case 2:
			onSave()
		}
	}, open, title, message, locales.ActionCancel(), discard, save)
}

func (a *NativeApp) requestExport() {
	if !a.commitEdit(true) {
		return
	}
	if a.subtitleTab == 0 {
		a.settings.SubtitleOutput.Mode, a.settings.SubtitleOutput.SourceTrack = "source", "original"
	} else if a.trackHasContent(1) {
		// Translation export starts with one language even when the preview
		// or previous video export used a bilingual layout.
		a.settings.SubtitleOutput.Mode, a.settings.SubtitleOutput.SourceTrack = "translation", ""
	}
	a.exportLines = "all"
	a.exportSkipMissing = false
	a.exportOpen = true
}

// Hiding to the tray keeps the project and its edits; nothing is lost.
func (a *NativeApp) hideToTray() {
	if !a.commitEdit(true) {
		return
	}
	a.setPlayerFullscreen(false)
	a.win.Hide()
}

func (a *NativeApp) requestClear() {
	if !a.commitEdit(true) {
		return
	}
	a.clearOpen = true
}

// clearView is the second confirmation for clearing the workbench, with the
// save choice included when a track has unsaved changes.
func (a *NativeApp) clearView() {
	if !a.clearOpen {
		return
	}
	if !a.unsaved[0] && !a.unsaved[1] && !a.unsaved[2] {
		confirmationDialog(func(choice int) {
			if choice == 1 {
				a.clearWorkbench()
			}
		}, &a.clearOpen, locales.ClearTitle(), locales.ClearBody(), locales.ActionCancel(), locales.ClearConfirm())
		return
	}
	a.saveChoiceDialog(&a.clearOpen, locales.ClearTitle(), locales.ClearBody()+"\n"+a.unsavedText(), locales.ClearDiscard(), locales.ClearSave(),
		a.clearWorkbench, func() {
			tracks := []int{}
			for track, unsaved := range a.unsaved {
				if unsaved {
					tracks = append(tracks, track)
				}
			}
			a.saveTracks(tracks, false, a.clearWorkbench)
		})
}

// clearWorkbench closes the project and the video. No file is deleted.
func (a *NativeApp) clearWorkbench() {
	if a.workbenchBusy() {
		return
	}
	if err := a.flushWorkflow(); err != nil {
		a.showError("project-save", err.Error())
		return
	}
	if a.store != nil {
		if err := a.store.Close(); err != nil {
			a.showError("project", err.Error())
			return
		}
		a.store = nil
	}
	a.snapshot = nil
	a.production.closeProjectPreview()
	a.production = productionState{}
	a.sound.clearProject()
	a.selected = -1
	a.loadDraft()
	a.pending, a.candidatesOpen = nil, false
	a.translationCandidate, a.translationReview = nil, false
	a.retranslation, a.retranslationNext = nil, nil
	a.subtitleChecked = [2]map[string]bool{}
	a.translationTask, a.translationLive = nil, nil
	a.settings.TranslationRecovery = ""
	a.settings.Processing = nil
	a.saveSettings()
	a.savedHash, a.savedPath, a.unsaved = [3]string{}, [3]string{}, [3]bool{}
	a.proofreadingSourceTracked = false
	a.proofreadingFiles = [3]*proofreadingFile{}
	a.subtitleTab = 0
	if a.proofreading {
		a.subtitleTab = 1
	}
	a.query = ""
	// Keep the footer action only while its output belongs to the workbench.
	a.lastOutput = ""
	a.mediaPath = ""
	a.setPlayerFullscreen(false)
	a.position, a.duration, a.paused, a.activeCue, a.frameAspect = 0, 0, true, -1, 0
	a.pendingClick, a.rowClick = nil, nil
	a.browseHeld = false
	a.resumeFollow()
	a.loadVideo()
	a.clearError("project-save")
	a.clearProjectErrors()
	a.status = locales.StatusCleared()
}
