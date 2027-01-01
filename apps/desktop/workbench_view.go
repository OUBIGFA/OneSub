package main

import (
	"fmt"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *NativeApp) translationWorkspace(look studio) {
	c := ui.Current()
	follow := a.syncSubtitlePlayback(c.Now())
	x, y, subtitles, editor := a.paneSizes()
	width, height := a.workspaceSize()
	// The split percentage and viewport are known in this frame; the list
	// can choose its compact controls without measuring an earlier layout.
	insets := em(2 * workbenchInset)
	subtitleWidth := func() float32 {
		return ((width-panelGap)*(100-x)/100-panelGap)*editor/100 - insets
	}
	paneHeight := height - em(toolbarSize+statusBarSize) - 3*panelGap
	// Three independent columns: preview/style, subtitles/editor, workflow.
	// Native splitters retain pointer, keyboard and same-frame layout.
	panelSplit(false, &x, func() {
		panelSplit(true, &y, func() {
			workbenchPanel(look, func() { a.playerViewAtWidth((width-panelGap)*x/100 - insets) })
		}, func() {
			workbenchPanel(look, func() { a.stylePanelAtSize((width-panelGap)*x/100-insets, paneHeight*(100-y)/100-insets) })
		}, func() {
			previous := a.splitY
			a.settings.StylePanelCollapsed = false
			a.splitY = y
			_, a.splitY, _, _ = a.paneSizes()
			if paneHeight*(100-a.splitY)/100-insets <= em(headerSize)+1.01 {
				// A drag to the title folds without discarding the height
				// that the disclosure must restore on its next click.
				a.settings.StylePanelCollapsed, a.splitY = true, previous
			}
			a.settings.TopHeight = float64(a.splitY)
			a.schedulePrefsSave(c)
		}, ui.SplitLimits{FirstMin: em(240), SecondMin: em(headerSize) + 1}).Style(style.Width(style.Fill), style.Height(style.Fill))
	}, func() {
		panelSplit(false, &editor, func() {
			// Live rows cannot be edited. Give them the empty editor's space
			// without changing the split restored when translation finishes.
			if a.showsTranslationProgress() {
				a.editing, a.composing = false, false
				workbenchPanel(look, func() { a.subtitlesViewAtWidth(subtitleWidth(), follow) })
				return
			}
			panelSplit(true, &subtitles, func() {
				workbenchPanel(look, func() { a.subtitlesViewAtWidth(subtitleWidth(), follow) })
			}, func() {
				workbenchPanel(look, func() { a.editorViewAtHeight(paneHeight*(100-subtitles)/100 - insets) })
			}, func() {
				previous := a.subtitleSplit
				a.settings.EditorPanelCollapsed = false
				a.subtitleSplit = subtitles
				_, _, a.subtitleSplit, _ = a.paneSizes()
				if paneHeight*(100-a.subtitleSplit)/100-insets <= em(headerSize)+1.01 {
					a.settings.EditorPanelCollapsed, a.subtitleSplit = true, previous
				}
				a.settings.SubtitleHeight = float64(a.subtitleSplit)
				a.schedulePrefsSave(c)
			}, ui.SplitLimits{FirstMin: em(240), SecondMin: em(headerSize) + 1}).Style(style.Width(style.Fill), style.Height(style.Fill))
		}, func() {
			workbenchPanel(look, func() { a.workflowColumn() })
		}, func() {
			a.editorSplit = editor
			_, _, _, a.editorSplit = a.paneSizes()
			a.settings.EditorWidth = float64(a.editorSplit)
			a.schedulePrefsSave(c)
		}).Style(style.Width(style.Fill), style.Height(style.Fill))
	}, func() {
		a.splitX = x
		a.splitX, _, _, _ = a.paneSizes()
		a.settings.PlayerWidth = float64(a.splitX)
		a.schedulePrefsSave(c)
	}).Style(style.Grow(1))
}

func (a *NativeApp) schedulePrefsSave(c *ui.Context) {
	a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
	scheduleViewRefresh(c, 400*time.Millisecond)
}

func (a *NativeApp) workbench() {
	c := ui.Current()
	look := studioColors()
	surface := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill))
	surface.Children(func() {
		if a.playerFullscreen {
			a.playerView()
			return
		}
		// Reserve the body first, but process workspace selection before
		// building the title, actions and panes for this frame.
		body := ui.Column().Style(style.Grow(1), style.MinHeight(0))
		// The status bar is a panel too: the same gutter parts it from the
		// panels above.
		ui.Box().Style(style.Height(panelGap), style.NoShrink(true))
		a.statusBar(look)
		body.Children(func() {
			a.topBar(look)
			ui.Box().Style(style.Height(panelGap), style.NoShrink(true))
			a.withOneBot(look, func() {
				if a.studioPage == 0 {
					a.translationWorkspace(look)
				} else if a.voiceTools() {
					a.soundWorkspace(look)
				} else {
					a.productionView(look)
				}
			})
		})
	})
	surface.OnFileDrop(func(paths []string) {
		defer refreshView()
		if len(paths) > 0 {
			if a.audioTools() {
				a.soundImport(paths)
			} else if a.studioPage == 1 {
				a.addStudioMedia(paths)
			} else {
				a.acceptFiles(paths)
			}
		}
	})
	a.settingsView()
	a.modelManagerView()
	a.modelRecycleView()
	a.routePromptView()
	a.storageConfirmView()
	a.candidatesView()
	a.proofreadingImportView()
	a.exportView()
	a.composeView()
	a.compressView()
	a.translationView()
	a.missingSaveView()
	a.retranslationView()
	a.providerDeleteView()
	a.savePromptView()
	a.clearView()
	a.presetDialogView()
	a.insertSubtitleView()
	a.findReplaceView()
	a.speakersView()
	a.commandPaletteView()
	a.coverView()
	a.prompterView()
	a.startupRecoveryView()
	a.toastHostView()
	a.observeStyle(c.Now())
	// The panes keep the sizes the user drags them to, saved once the drag
	// stops, as the other preferences.
	if w, h, e, s := float64(a.splitX), float64(a.splitY), float64(a.editorSplit), float64(a.subtitleSplit); w != a.settings.PlayerWidth || h != a.settings.TopHeight || e != a.settings.EditorWidth || s != a.settings.SubtitleHeight {
		a.settings.PlayerWidth, a.settings.TopHeight, a.settings.EditorWidth, a.settings.SubtitleHeight = w, h, e, s
		a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
	}
	if !a.prefsSaveDue.IsZero() {
		if !c.Now().Before(a.prefsSaveDue) {
			a.saveSettings()
			a.prefsSaveDue = time.Time{}
		} else {
			restartViewAfter(a.prefsSaveDue.Sub(c.Now()))
		}
	}
	a.autosaveWorkflow()
	// Edits reach the project after a pause in typing, never in the middle of
	// an input-method composition.
	if a.editPending && !a.composing && !a.editDue.IsZero() {
		if !c.Now().Before(a.editDue) {
			a.commitEdit(false)
		} else {
			restartViewAfter(a.editDue.Sub(c.Now()))
		}
	}
	// Style previews use their own worker and revision checks. Unrelated
	// background work must not delay a visible style change until it finishes.
	if a.previewPending && !a.previewRunning && !a.storage.cleaning && !a.editPending && a.playerReady && a.mediaPath != "" && len(a.styleCatalog.Presets) > 0 {
		if !c.Now().Before(a.previewDue) {
			a.refreshSubtitles()
		} else {
			restartViewAfter(a.previewDue.Sub(c.Now()))
		}
	}
	ui.Shortcut(0, ui.KeyF11, viewAction(func() {
		if !c.ShortcutRepeated() {
			a.setPlayerFullscreen(!a.playerFullscreen)
		}
	}))
	if a.playerFullscreen {
		ui.Shortcut(0, ui.KeyEscape, viewAction(func() { a.setPlayerFullscreen(false) }))
	}
	if a.studioPage != 0 && !a.playerFullscreen && !a.anyModalOpen() {
		if !a.timelineWorkspace() {
			a.production.timelineHovered = false
		}
		ui.Shortcut(ui.Cmd, ui.KeyComma, viewAction(func() {
			a.reloadTranslationProfiles()
			a.settingsOpen = true
		}))
		ui.Shortcut(ui.Cmd, ui.KeyK, viewAction(func() {
			a.openCommandPalette()
		}))
		ui.Shortcut(ui.Cmd, ui.KeyJ, viewAction(func() {
			a.toggleOneBot()
		}))
		ui.Shortcut(ui.Cmd, ui.KeyS, viewAction(func() {
			if !(a.store != nil) {
				return
			}
			a.saveProject(true)
		}))
		if a.timelineWorkspace() {
			ui.Shortcut(ui.Cmd, ui.KeyZ, viewAction(func() {
				a.production.history(false)
			}))
			ui.Shortcut(ui.Cmd, ui.KeyY, viewAction(func() {
				a.production.history(true)
			}))
			ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ, viewAction(func() {
				a.production.history(true)
			}))
		}
		ui.Shortcut(ui.Cmd, ui.KeyO, viewAction(func() {
			if !(!a.editActionBusy()) {
				return
			}
			a.openWorkspaceFiles()
		}))
		// Space plays and pauses wherever the focus is, as in an editor: the
		// window takes it without a focus, and the surface around the focus
		// takes it before a focused button, tab or scroller does. Only text
		// fields keep it.
		if a.studioPage != 3 && !c.FocusTakesText() {
			play := func() {
				if c.FocusTakesText() {
					return
				}
				switch {
				case a.timelineWorkspace() && a.production.timelineHovered && a.visibleProgram() != nil:
					a.playTimelineFromSpace()
				case a.audioTools() && (a.visibleProgram() == nil || a.sound.tab == 0 && a.selectedSound().ID != ""):
					a.soundPreview()
				case a.showsProgram():
					a.toggleProgram()
				case a.production.monitorPlayer != nil:
					a.production.toggleMonitor()
				default:
					a.togglePlayback()
				}
			}
			ui.Shortcut(0, ui.KeySpace, viewAction(play))
			surface.OnShortcut(0, ui.KeySpace, viewAction(play))
		}
		a.programKeys()
		a.monitorRangeKeys()
		return
	}
	a.production.timelineHovered = false
	if !a.playerFullscreen && !a.anyModalOpen() {
		ui.Shortcut(ui.Cmd|ui.Alt, ui.KeyS, viewAction(func() {
			if !(!a.busy && a.store != nil) {
				return
			}
			a.saveProject(true)
		}))
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyO, viewAction(func() {
			if !(!a.workbenchBusy()) {
				return
			}
			a.openProjectDialog()
		}))
		ui.Shortcut(ui.Cmd, ui.KeyK, viewAction(func() {
			a.openCommandPalette()
		}))
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyP, viewAction(func() {
			a.openCommandPalette()
		}))
		ui.Shortcut(ui.Cmd, ui.KeyJ, viewAction(func() {
			a.toggleOneBot()
		}))
		ui.Shortcut(ui.Cmd, ui.KeyO, viewAction(func() {
			if !(!a.workbenchBusy()) {
				return
			}
			a.pickFiles()
		}))
		ui.Shortcut(ui.Cmd, ui.KeyComma, viewAction(func() {
			a.reloadTranslationProfiles()
			a.settingsOpen = true
		}))
		ui.Shortcut(ui.Cmd, ui.KeyH, viewAction(func() {
			if !(!a.workbenchBusy()) {
				return
			}
			a.openFindReplace()
		}))
		ui.Shortcut(ui.Cmd, ui.KeyF, viewAction(func() {
			if !(len(a.activeDocument().Cues) > 0 && !a.showsTranslationProgress()) {
				return
			}
			a.focusSearch = true
		}))
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, viewAction(func() {
			if !a.busy && !a.showsTranslationProgress() && len(a.activeDocument().Cues) > 0 && (a.trackHasContent(a.subtitleTab) || a.proofreading && a.trackHasContent(2)) {
				a.saveTrack(a.subtitleTab, true)
			}
		}))
		ui.Shortcut(ui.Cmd, ui.KeyS, viewAction(func() {
			if !(!a.busy) {
				return
			}
			a.saveTrack(a.subtitleTab, false)
		}))
		ui.Shortcut(ui.Cmd, ui.KeyE, viewAction(func() {
			if a.busy || !a.hasSubtitleTracks() {
				return
			}
			a.requestExport()
		}))
		ui.Shortcut(ui.Cmd, ui.KeyL, viewAction(func() {
			if !(len(a.activeDocument().Cues) > 0 && !a.subtitleSelectionMode()) {
				return
			}
			a.locateCurrent()
		}))
		if !c.FocusTakesText() && !a.workbenchBusy() && a.snapshot != nil {
			ui.Shortcut(ui.Cmd, ui.KeyZ, viewAction(func() {
				if a.snapshot.CanUndo || a.editPending {
					a.undo(false)
				}
			}))
			ui.Shortcut(ui.Cmd, ui.KeyY, viewAction(func() {
				if a.snapshot.CanRedo {
					a.undo(true)
				}
			}))
			ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ, viewAction(func() {
				if a.snapshot.CanRedo {
					a.undo(true)
				}
			}))
		}
		ui.Shortcut(ui.Cmd, ui.Key1, viewAction(func() {
			if !a.proofreading {
				a.changeSubtitleTab(0)
			}
		}))
		ui.Shortcut(ui.Cmd, ui.Key2, viewAction(func() {
			if !(!a.proofreading) {
				return
			}
			a.changeSubtitleTab(1)
		}))
		ui.Shortcut(ui.Alt, ui.KeyUp, viewAction(func() {
			a.stepPlayerCue(-1)
		}))
		ui.Shortcut(ui.Alt, ui.KeyDown, viewAction(func() {
			a.stepPlayerCue(1)
		}))
		ui.Shortcut(ui.Alt, ui.KeyLeft, viewAction(func() {
			if a.playbackAvailable() {
				a.seekBy(-15)
			}
		}))
		ui.Shortcut(ui.Alt, ui.KeyRight, viewAction(func() {
			if !(a.playbackAvailable()) {
				return
			}
			a.seekBy(15)
		}))
		ui.Shortcut(ui.Alt, ui.KeyM, viewAction(func() {
			if !(a.snapshot != nil && a.snapshot.Manifest.MediaPath != "") {
				return
			}
			a.toggleMute(c.Now())
		}))
		ui.Shortcut(0, ui.KeyEscape, viewAction(func() {
			if a.subtitleSelectionMode() {
				a.subtitleChecked[a.subtitleTab] = nil
			} else if a.query != "" {
				a.query = ""
			}
		}))
	}
	a.playbackShortcut(a.togglePlayback)
	if !a.playerFullscreen && !a.workbenchBusy() && a.list.rows != nil {
		a.list.rows.OnShortcut(0, ui.KeyDelete, viewAction(func() {
			if a.subtitleSelectionMode() {
				a.deleteCheckedSubtitles()
			} else if cues := a.activeDocument().Cues; a.selected >= 0 && a.selected < len(cues) {
				a.deleteSubtitle(cues[a.selected].ID)
			}
		}))
	}
}

// paneSizes clamps only the displayed shares, so startup or a narrow window
// cannot overwrite the user's proportions. Split OnChange callbacks also use
// these bounds to persist actual divider gestures, never temporary resizing.
func (a *NativeApp) paneSizes() (player, top, subtitles, editor float32) {

	player, top, subtitles, editor = a.splitX, a.splitY, a.subtitleSplit, a.editorSplit
	width, height := a.workspaceSize()
	toolbar := em(toolbarSize)
	// The gutter below the toolbar and the split's own gutter are not part
	// of either pane. Include them instead of leaving a phantom scrollbar.
	height -= toolbar + em(statusBarSize) + 3*panelGap
	keep := func(percent *float32, room, first, second float32) {
		// Nested percentage conversion can lose a fraction of a pixel at
		// an exact minimum. Keep the bound instead of reverting to the ratio.
		if room+.01 >= first+second {
			*percent = min(max(*percent, first/room*100), 100-second/room*100)
		}
	}
	// Clamp display sizes only when the requested ratios cannot fit the
	// inspector's fixed action and title. User proportions stay unchanged.
	workflowMinimum := em(252)
	titleWidth, _ := textExtent(0, ui.Span{Text: locales.TranslationOptimizeTimeline(), Style: style.Of(style.FontSize(em(bodySize)), style.FontWeight(600))})
	// The timeline button also needs its own padding and one-DIP border
	// around the icon badge, gap and complete single-line title.
	workflowMinimum = max(workflowMinimum, float32(math.Ceil(float64(titleWidth+em(2*panelPad+24+28+8)+2))))
	for _, label := range []string{locales.WorkflowStartRecognize(), locales.WorkflowStartTranslate(), locales.WorkflowRetranslate()} {
		w, _ := textExtent(0, ui.Span{Text: label, Style: style.FontWeight(500)})
		workflowMinimum = max(workflowMinimum, float32(math.Ceil(float64(w+em(2*panelPad+32+iconSize+8)+2))))
	}
	// Reserve the style split's labels at the supported minimum. If the OS work
	// area is smaller, retain the compact bounds for the other two columns.
	insets := em(2 * workbenchInset)
	workflowMinimum += insets
	playerFloor := em(160) + insets
	if a.playerCodec != nil {
		playerFloor = em(324) + insets
	}
	// Leave 96 DIP of readable text after the paired monospaced timecodes,
	// number, selection gutter, scrollbar and navigation rail.
	listMinimum := min(em(368)+insets, max(em(160)+insets, width-2*panelGap-playerFloor-workflowMinimum))
	otherMinimum := listMinimum + workflowMinimum + panelGap
	playerMinimum := min(em(700)+insets, max(playerFloor, width-panelGap-otherMinimum))
	keep(&player, width-panelGap, playerMinimum, otherMinimum)
	// Content must scroll inside a deliberately shortened pane, never
	// override a user's drag with its measured natural height.
	// Inspectors can fold to their native title bar and its separator.
	// Content visibility uses this same frame's allocation, never old bounds.
	keep(&top, height, em(240)+insets, em(headerSize)+1+insets)
	keep(&subtitles, height, em(240)+insets, em(headerSize)+1+insets)
	// Reserve a usable inspector at the initial proportions. Neither a
	// resize nor a temporary height constraint updates a user's saved split.
	defaults := settings.Default()
	if top == float32(defaults.TopHeight) {
		keep(&top, height, em(240)+insets, min(height-em(240)-insets, em(210)+insets))
	}
	// The recovery instructions and wrapped actions replace the picture.
	// Temporarily borrow space from styles until the decoder is available.
	if a.playerCodec != nil {
		keep(&top, height, em(368)+insets, em(headerSize)+1+insets)
	}
	if subtitles == float32(defaults.SubtitleHeight) && height < em(880) {
		// Three wrapped toolbar rows still leave room for a complete cue.
		list := em(336) + insets
		keep(&subtitles, height, list, min(height-list, em(260)+insets))
	}
	// Folding is independent of the saved split: expanding restores the
	// previous working height even after a resize or application restart.
	foldedTop := max(0, 100-(em(headerSize)+1+insets)/max(height, 1)*100)
	// Old projects saved the divider ratio without a folded flag. If
	// there is no room for even one control, expose the expand action.
	minInspector := em(headerSize+26) + 1 + insets
	if a.settings.StylePanelCollapsed || height*(100-top)/100 < minInspector {
		top = foldedTop
	}
	if a.settings.EditorPanelCollapsed || height*(100-subtitles)/100 < minInspector {
		subtitles = foldedTop
	}
	keep(&editor, (width-panelGap)*(100-player)/100-panelGap, listMinimum, workflowMinimum)
	return
}

func (a *NativeApp) openWorkspaceFiles() {
	if a.audioTools() {
		a.soundImport(nil)
		return
	}
	if a.studioPage == 1 {
		a.importAssets()
		return
	}
	a.pickFiles()
}

// The flexible filename gives way to commands as the viewport narrows.
// Subtitle-only projects use their subtitle filename in the same slot.
func (a *NativeApp) topBar(look studio) {
	c := ui.Current()
	width := c.Size().Get().Width
	// Equal command columns keep the title on the window axis even when
	// the workspace changes the number of actions on the right.
	compact := width < em(1280)
	wide := width >= em(1680)
	side, actionGap := em(580), em(10)
	if compact {
		side = em(354)
		if a.studioPage == 2 && !a.voiceTools() {
			// Leave 40 DIP for the centered filename in addition to the
			// toolbar's two outer insets and two gaps.
			side = min((width-em(80))/2, em(418))
			actionGap = em(6)
		}
	} else if wide {
		side = em(704)
		if width >= em(1920) {
			side = em(860)
		}
	}
	command := func(label, name string) ui.Element {
		if !wide {
			return toolIcon(label, name).Style(style.Width(em(26)), style.Height(em(26)))
		}
		btn := quietIconButton(label, name).Style(style.MinHeight(em(26)), style.Height(em(26)), style.Padding(0, em(8)), style.FontSize(em(12.5)))
		{
			btn.Style(style.TextColor(style.Palette.TextMuted), style.Hover(style.TextColor(style.Palette.Text)))
		}
		return btn
	}
	hasMedia := a.snapshot != nil && a.snapshot.Manifest.MediaPath != ""
	hasCues := a.hasSubtitleTracks()
	ui.Row().Style(style.Height(em(toolbarSize)), style.NoShrink(true), style.Align(style.Center), style.Gap(em(10)), style.Padding(0, em(10)), style.Background(look.panel)).Label(locales.A11yToolbar()).Children(func() {
		busyHint := locales.HintBusy()
		clearReason := locales.HintNoWorkbench()
		if a.workbenchBusy() {
			clearReason = busyHint
		}
		ui.Row().Style(style.Width(side), style.Gap(em(4)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			if a.studioPage != 0 {
				a.initProduction()
				if a.studioPage != 3 {
					a.prepareTimeline(timelineViewport(width), a.timelineWorkspace())
					a.syncProgram()
				}
				if a.studioPage == 2 {
					a.prepareDialogue()
				}
			}
			add := locales.ActionAddFiles()
			if a.audioTools() {
				add = locales.SfxImport()
			}
			if a.studioPage == 1 {
				add = locales.StudioImportMedia()
			}
			var open ui.Element
			if width < em(1500) {
				open = toolIcon(add, "folder-open").Style(style.Width(em(32)), style.Height(em(32)))
			} else {
				open = iconButton(add, "folder-open").Style(style.MinHeight(em(30)), style.Height(em(30)), style.Padding(0, em(10)))
			}
			openBusy := a.workbenchBusy()
			if a.audioTools() {
				openBusy = a.sound.busy() || !a.sound.ready()
			}
			if a.studioPage == 1 {
				openBusy = a.editActionBusy()
			}
			open.Disabled(openBusy).
				Tooltip(actionTooltip(tooltipWithShortcut(add, "Ctrl+O"), busyHint, openBusy)).OnClick(viewAction(a.openWorkspaceFiles))
			lobeMenuButton(locales.ProjectMenu(), "folder", true, a.projectCommands).Tooltip(locales.ProjectMenu())
			toolIcon(locales.ActionClearWorkbench(), "eraser").Style(style.Width(em(30)), style.Height(em(30))).Disabled(a.workbenchBusy() || a.snapshot == nil).
				Tooltip(actionTooltip(locales.ActionClearWorkbench(), clearReason, a.workbenchBusy() || a.snapshot == nil)).OnClick(viewAction(a.requestClear))
		})
		path := ""
		if a.snapshot != nil {
			path = a.snapshot.Manifest.MediaPath
			if path == "" {
				path = a.snapshot.Manifest.SubtitlePath
			}
		}
		metaText := ""
		if a.timelineWorkspace() && len(a.production.clips) > 0 {
			metaText = a.sequenceMeta()
		} else if hasMedia && a.duration > 0 {
			original, _ := a.subtitleCounts()
			if original > 0 {
				metaText = fmt.Sprintf("%s  ·  %s", stamp(a.duration), locales.StatusOriginalCount(original))
			} else {
				metaText = stamp(a.duration)
			}
		} else if hasCues {
			original, translated := a.subtitleCounts()
			if translated > 0 {
				metaText = locales.StatusOriginalCount(original) + "  ·  " + locales.StatusTranslationCount(translated)
			} else {
				metaText = locales.StatusOriginalCount(original)
			}
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Justify(style.Center), style.Gap(em(1))).Children(func() {
			if path != "" {
				elidedText(filepath.Base(path)).Style(style.Width(style.Fill), style.TextAlign(style.Center), style.FontSize(em(13.5)), style.FontWeight(600)).Tooltip(path)
			}
			if metaText != "" && width >= em(820) {
				ui.Text(metaText).Style(style.Width(style.Fill), style.MinWidth(0), style.TextAlign(style.Center), style.Font(monoFont), style.FontFeatures("tnum"), style.FontSize(em(11)), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(metaText)
			}
		})
		ui.Row().Style(style.Width(side), style.NoShrink(true), style.Justify(style.End), style.Align(style.Center), style.Gap(actionGap)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(em(4)), style.NoShrink(true)).Children(func() {
				exportReason := locales.HintNeedsSubtitles()
				mediaReason := locales.HintNeedsMedia()
				if a.busy {
					exportReason, mediaReason = locales.HintBusy(), locales.HintBusy()
				}
				if a.studioPage == 0 {
					command(locales.MenuExportSubtitles(), "file-down").Disabled(a.busy || !hasCues).
						Tooltip(actionTooltip(tooltipWithShortcut(locales.MenuExportSubtitles(), "Ctrl+E"), exportReason, a.busy || !hasCues)).OnClick(viewAction(a.requestExport))
					mediaDisabled := a.composeSlotBusy() || !hasMedia
					if a.composeSlotBusy() {
						mediaReason = locales.HintBusy()
					}
					command(locales.ActionCompress(), "file-video").Disabled(mediaDisabled).
						Tooltip(actionTooltip(locales.ActionCompress(), mediaReason, mediaDisabled)).OnClick(viewAction(func() { a.compressOpen = true }))
				}
				if !compact && (!wide || width >= em(1920)) && !a.composeInBackground {
					label := locales.CommandPaletteTitle()
					labelW, _ := textExtent(0, ui.Span{Text: label, Style: style.FontSize(em(captionSize))})
					hotkeyW, _ := textExtent(0, ui.Span{Text: "Ctrl+K", Style: style.Of(style.Font(monoFont), style.FontSize(em(11)))})
					barW := max(em(168), min(em(228), labelW+hotkeyW+em(58)))
					searchTrigger := ui.ButtonBase().Label(label).
						Style(style.Height(em(30)), style.Width(barW), style.Padding(0, em(10)), style.Gap(em(8)), style.Radius(em(8)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(look.hairline), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer)).
						Tooltip(tooltipWithShortcut(label, "Ctrl+K")).
						OnClick(viewAction(a.openCommandPalette))
					{
						searchTrigger.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
					}
					searchTrigger.Children(func() {
						icon("text-search").Style(style.Width(em(14)), style.Height(em(14)), style.TextColor(style.Palette.TextMuted.Alpha(0.72)), style.NoShrink(true))
						ui.Text(label).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted.Alpha(0.86)), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						ui.Text("Ctrl+K").Style(style.Font(monoFont), style.FontSize(em(11)), style.TextColor(style.Palette.TextMuted.Alpha(0.45)), style.NoWrap(true), style.NoShrink(true))
					})
				} else {
					toolIcon(locales.CommandPaletteTitle(), "text-search").Style(style.Width(em(30)), style.Height(em(30))).
						Tooltip(tooltipWithShortcut(locales.CommandPaletteTitle(), "Ctrl+K")).OnClick(viewAction(a.openCommandPalette))
				}
				oneBotToggle := svgToolIcon(locales.OneBotTitle(), lucide.Sparkles(), em(30)).
					Tooltip(tooltipWithShortcut(locales.OneBotTitle(), "Ctrl+J")).AccessSelected(a.settings.OneBotOpen).OnClick(viewAction(a.toggleOneBot))
				if a.settings.OneBotOpen {
					bg := look.selected
					hover := float32(.16)
					if c.Theme().Dark {
						hover = .24
					}
					oneBotToggle.Style(style.Background(bg), style.Hover(style.Background(style.Palette.Accent.Alpha(hover)))).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.32))).Style(style.TextColor(style.Palette.Accent))
				}
				toolIcon(locales.ActionSettings(), "settings").Style(style.Width(em(30)), style.Height(em(30))).
					Tooltip(tooltipWithShortcut(locales.ActionSettings(), "Ctrl+,")).OnClick(viewAction(func() { a.reloadTranslationProfiles(); a.settingsOpen = true }))
			})
			separator().Style(style.Height(em(18)), style.AlignSelf(style.Center), style.NoShrink(true))
			if a.studioPage != 0 {
				if !a.voiceTools() {
					a.productionAction()
				}
				if a.studioPage == 2 {
					a.dubSwitcher()
				}
				return
			}
			ui.Row().Style(style.Gap(em(8)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				label, disabled, run := locales.ActionCompose(), a.composeSlotBusy() || !hasMedia, a.compose
				// Reopen a background export from the same place it started.
				if a.composeRunning && a.composeInBackground && !a.compressRunning && !a.audioExtractRunning {
					label, disabled, run = locales.ComposeShowProgress(), false, a.showComposeProgress
				}
				composeReason := locales.HintNeedsMedia()
				if a.composeSlotBusy() {
					composeReason = locales.HintBusy()
				}
				stylePrimaryDisabled(primaryPillButton(label, "clapperboard"), disabled).
					Tooltip(actionTooltip(label, composeReason, disabled)).OnClick(viewAction(run))
			})
		})
	})
}

// Both split sizing and the toolbar use this height in the first frame.
const (
	toolbarSize   = 54
	statusBarSize = 44
)

// The stored pane slots and command targets for Cut, Dubbing, Nodes and
// Delivery keep their existing IDs. Display order is independent of them.
const soundPage = 5

func (a *NativeApp) timelineWorkspace() bool { return a.studioPage == 1 || a.studioPage == soundPage }

var workspaceOrder = []int{0, 1, soundPage, 2, 3, 4}

func workspaceLabels() []string {
	return []string{locales.StudioTranslate(), locales.StudioCut(), locales.StudioSound(), locales.StudioVoice(), locales.StudioNodes(), locales.StudioDeliver()}
}
func workspaceIndex(id int) int {
	for i, page := range workspaceOrder {
		if page == id {
			return i
		}
	}
	return 0
}
func (a *NativeApp) workspaceBar() {
	c := ui.Current()
	labels := workspaceLabels()
	index := workspaceIndex(a.studioPage)
	glyphs := []*ui.SVG{icons["languages"], icons["clapperboard"], icons["music"], icons["audio-lines"], icons["route"], icons["file-down"]}
	theme := *c.Theme()
	theme.FontSize = em(captionSize)
	ui.Themed(&theme).Style(style.Background(style.Transparent), style.NoShrink(true)).Children(func() {
		segments(&index, labels, glyphs, false).Label(locales.StudioWorkspace()).OnChange(viewAction(func() { a.studioPage = workspaceOrder[index]; a.workspaceChanged() }))
	})
}

func (a *NativeApp) workspaceChanged() {
	if a.studioPage != soundPage {
		a.sound.midi.stopInputs()
	}
	a.production.closeMonitor()
	if a.production.program != nil {
		a.production.program.Pause()
	}
	a.production.linesNode = ""
	if a.studioPage == 3 || a.studioPage == soundPage {
		a.pausePlayback()
	} else if a.studioPage == 4 {
		a.previewTargets(a.production.graph.Targets)
	}
	if !a.commitEdit(true) {
		a.studioPage = 0
	} else if a.audioTools() && a.win != nil {
		a.refreshSounds()
	}
}

// Keep the failure reason visible until its operation clears or replaces it.
// Elapsed time alone cannot resolve an error; long reasons remain in a tooltip.
func (a *NativeApp) statusBar(look studio) {
	c := ui.Current()
	width := c.Size().Get().Width
	compact := width < em(680) || a.lastOutput != "" && width < em(1600)
	ui.Row().Style(style.Height(em(statusBarSize)), style.NoShrink(true), style.Padding(0, em(14)), style.Gap(em(12)), style.Align(style.Center), style.Background(look.panel), style.FontSize(em(captionSize))).Label(locales.A11yStatusBar()).Children(func() {
		// Each side keeps its message or actions and its module times on one
		// line when they fit, and wraps the times to a second line otherwise.
		left := ui.Row().Style(style.Wrap(true), style.GapX(em(12)), style.Align(style.Center), style.Grow(1), style.Basis(0), style.MinWidth(0))
		a.workspaceBar()
		left.Children(func() {
			if a.hasStatusMessage() {
				messages := ui.Row().Style(style.Align(style.Center), style.Gap(em(8)), style.MinWidth(0))
				if a.audioTools() {
					messages.Style(style.Width(style.Fill))
				}
				messages.Children(func() { a.statusMessages(compact) })
			}
			if a.studioPage == 0 {
				a.moduleTimesView(timingRecognition, timingTranslation)
			}
		})
		// Reverse wrapping keeps the actions on the upper line and the times
		// below them, the same order as the left side.
		ui.Row().Style(style.WrapReverse(true), style.GapX(em(12)), style.Align(style.Center), style.Justify(style.End), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			if a.studioPage == 0 {
				a.moduleTimesView(timingMedia, timingCompose)
			}
			a.statusActions(compact, width)
		})
	})
}

func (a *NativeApp) hasStatusMessage() bool {
	return a.errorText != "" || a.status != "" || a.soundStatusMessage() != "" || !a.showsTranslationProgress() && a.cueReading(a.selected).Problem()
}

func (a *NativeApp) statusMessages(compact bool) {
	soundMessage := a.soundStatusMessage()
	readingHint := false
	if !a.showsTranslationProgress() {
		if load := a.cueReading(a.selected); load.Problem() {
			label, detail := a.readingLabel(a.activeDocument().Cues[a.selected], load)
			ui.Row().Style(style.Gap(em(4)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				icon("triangle-alert").Style(style.TextColor(style.Palette.Danger)).Label(locales.A11yWarningIcon()).Tooltip(locales.StatusOwnerSubtitle() + detail)
				if !compact && soundMessage == "" {
					muted(locales.StatusOwnerSubtitle()+label).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true), style.NoShrink(true)).Tooltip(locales.StatusOwnerSubtitle() + detail)
				}
			})
			readingHint = true
		}
	}
	message, ink := "", style.Palette.TextMuted
	if a.errorText != "" {
		message, ink = locales.StatusOwnerError()+a.errorText, style.Palette.Danger
	} else if a.status != "" {
		message = locales.StatusOwnerStatus() + a.status
	}
	if readingHint && (message != "" || soundMessage != "") {
		separator().Style(style.Height(em(16)), style.AlignSelf(style.Center))
	}
	if message != "" {
		if a.errorText != "" {
			icon("triangle-alert").Style(style.TextColor(ink)).Label(locales.A11yWarningIcon()).Tooltip(message)
		}
		label := elidedText(message).Style(style.TextColor(ink), style.Grow(1))
		if soundMessage != "" {
			label.Style(style.Basis(0))
		}
		if strings.ContainsAny(message, "\r\n") {
			label.Tooltip(message)
		}
	}
	if soundMessage == "" {
		return
	}
	if message != "" {
		separator().Style(style.Height(em(16)), style.AlignSelf(style.Center))
	}
	label := elidedText(soundMessage).Style(style.Grow(1), style.Basis(0), style.TextColor(style.Palette.TextMuted))
	if a.sound.failure != "" {
		label.Style(style.TextColor(style.Palette.Danger))
	}
	if strings.ContainsAny(soundMessage, "\r\n") {
		label.Tooltip(soundMessage)
	}
	if a.sound.busy() && a.sound.progress > 0 {
		lobeProgress(a.sound.progress).Style(style.Width(em(56)), style.NoShrink(true)).Label(locales.StatusOwnerTask())
	}
}

func (a *NativeApp) soundStatusMessage() string {
	if !a.audioTools() {
		return ""
	}
	if a.sound.failure != "" {
		return a.sound.failure
	}
	return a.sound.message
}

func (a *NativeApp) statusActions(compact bool, width float32) {
	original, optimized := a.subtitleCounts()
	counts := []string{}
	if original > 0 {
		counts = append(counts, locales.StatusOriginalCount(original))
	}
	if optimized > 0 {
		label := locales.StatusTranslationCount(optimized)
		if hasOptimizedTimeline(a.snapshot) {
			label = locales.StatusOptimizedCount(optimized)
		}
		counts = append(counts, label)
	}
	ui.Row().Style(style.Gap(em(8)), style.Align(style.Center), style.Justify(style.End)).Children(func() {
		activeDownloads := a.activeModelDownloads()
		hasDownloads := len(activeDownloads) > 0
		backgroundCompose := a.composeRunning && (a.composeInBackground || !a.composeShowsInWorkspace()) && !a.compressRunning && !a.audioExtractRunning
		canCancel := a.busy && a.cancel != nil && !a.choosingFile && !a.recognitionRunning
		canCancelCompose := a.composeRunning && !backgroundCompose && !a.composeShowsInWorkspace() && a.composeCanCancel()
		canCancelNodes := a.nodeTaskRunning && a.nodeTaskCancel != nil
		canCancelVoice := a.voiceTaskRunning && a.voiceTaskCancel != nil
		canCancelEdit := a.editTaskRunning && a.editTaskCancel != nil
		canOpenOutput := a.lastOutput != "" && !a.busy && !a.composeRunning
		compact = compact || hasDownloads && width < em(1920)
		if hasDownloads {
			var sumDone, sumTotal int64
			for _, dl := range activeDownloads {
				sumDone += dl.done
				sumTotal += dl.total
			}
			fraction := float64(-1)
			if sumTotal > 0 {
				fraction = max(0, min(1, float64(sumDone)/float64(sumTotal)))
			}
			label := locales.StatusModelDownloads(len(activeDownloads))
			if len(activeDownloads) == 1 {
				label = locales.StatusModelDownloadSingle(activeDownloads[0].label)
			}
			dlBtn := ui.ButtonBase().Style(style.MinHeight(em(24)), style.Height(em(24)), style.Padding(0, em(8)), style.Radius(em(6)), style.Gap(em(8)), style.Align(style.Center), style.NoShrink(true), style.Background(studioColors().panel), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Cursor(style.CursorPointer)).Label(label).Tooltip(label).OnClick(viewAction(a.openActiveModelDownload))
			{
				dlBtn.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			}
			dlBtn.Children(func() {
				icon("download").Style(style.TextColor(style.Palette.Accent), style.NoShrink(true))
				if compact && len(counts) > 0 && (backgroundCompose || canCancel || canOpenOutput) {
					return
				}
				if !compact {
					elidedText(label).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted), style.MaxWidth(em(160)), style.NoShrink(true))
				}
				lobeProgress(fraction).Style(style.Width(em(72)), style.NoShrink(true)).Label(locales.StatusOwnerTask() + locales.A11yModelDownloadProgress())
				if fraction >= 0 {
					muted(locales.Percent(100*fraction)).Style(style.SingleLine(true), style.FontFeatures("tnum"), style.NoShrink(true))
				}
			})
			if backgroundCompose || canCancel || len(counts) > 0 || canOpenOutput {
				separator().Style(style.Height(em(16)), style.AlignSelf(style.Center))
			}
		}
		if backgroundCompose {
			// The same worker fraction drives both progress surfaces. Negative
			// fractions retain the native indeterminate bar during preparation/checks.
			ui.Row().Style(style.Gap(em(8)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				muted(locales.StatusOwnerTask()).Style(style.SingleLine(true), style.NoShrink(true))
				progressWidth := float32(120)
				if len(counts) > 1 && width < em(1600) {
					progressWidth = 64
				}
				lobeProgress(a.composeProgress.Fraction).Style(style.Width(em(progressWidth)), style.NoShrink(true)).Label(locales.A11yComposeProgress()).Tooltip(composeStageLabel(a.composeProgress.Stage))
				if a.composeProgress.Fraction >= 0 {
					muted(locales.Percent(100*a.composeProgress.Fraction)).Style(style.SingleLine(true), style.FontFeatures("tnum"), style.NoShrink(true))
				}
				if a.composeCanCancel() && !a.composeShowsInWorkspace() {
					lobeButton(locales.ActionCancelTask()).Style(style.MinHeight(em(22)), style.Height(em(22)), style.FontSize(em(captionSize)), style.Padding(em(2), em(8)), style.NoShrink(true)).OnClick(viewAction(a.cancelCompose))
				}
			})
		} else if canCancelCompose {
			lobeButton(locales.StatusOwnerTask()+locales.ActionCancelTask()).Key("status-cancel-compose").Style(style.MinHeight(em(24)), style.Height(em(24)), style.FontSize(em(captionSize)), style.LineHeight(1.1), style.Padding(em(4), em(12)), style.NoShrink(true)).OnClick(viewAction(a.cancelCompose))
		} else if canCancel {
			lobeButton(locales.StatusOwnerTask()+locales.ActionCancelTask()).Key("status-cancel-main").Style(style.MinHeight(em(24)), style.Height(em(24)), style.FontSize(em(captionSize)), style.LineHeight(1.1), style.Padding(em(4), em(12)), style.NoShrink(true)).OnClick(viewAction(func() {
				if a.cancel != nil {
					a.cancel()
				}
			}))
		}
		if canCancelNodes {
			lobeButton(locales.StatusOwnerTask()+locales.ActionCancelTask()).Key("status-cancel-nodes").Style(style.MinHeight(em(24)), style.Height(em(24)), style.FontSize(em(captionSize)), style.LineHeight(1.1), style.Padding(em(4), em(12)), style.NoShrink(true)).OnClick(viewAction(func() {
				if a.nodeTaskCancel != nil {
					a.nodeTaskCancel()
				}
			}))
		}
		if canCancelVoice {
			lobeButton(locales.StatusOwnerTask()+locales.ActionCancelTask()).Key("status-cancel-voice").Style(style.MinHeight(em(24)), style.Height(em(24)), style.FontSize(em(captionSize)), style.LineHeight(1.1), style.Padding(em(4), em(12)), style.NoShrink(true)).OnClick(viewAction(func() {
				if a.voiceTaskCancel != nil {
					a.voiceTaskCancel()
				}
			}))
		}
		if canCancelEdit {
			lobeButton(locales.StatusOwnerTask()+locales.ActionCancelTask()).Key("status-cancel-edit").Style(style.MinHeight(em(24)), style.Height(em(24)), style.FontSize(em(captionSize)), style.LineHeight(1.1), style.Padding(em(4), em(12)), style.NoShrink(true)).OnClick(viewAction(func() {
				if a.editTaskCancel != nil {
					a.editTaskCancel()
				}
			}))
		}
		// A translation runs beside other work; it can be stopped from any
		// workspace without its progress view.
		if a.translationCancel != nil && !a.showsTranslationProgress() {
			lobeButton(locales.TranslationStop()).Style(style.MinHeight(em(24)), style.Height(em(24)), style.FontSize(em(captionSize)), style.LineHeight(1.1), style.Padding(em(4), em(12)), style.NoShrink(true)).OnClick(viewAction(a.cancelTranslation))
		}
		if (backgroundCompose || canCancel || canCancelCompose || canCancelNodes || canCancelVoice || canCancelEdit || (a.translationCancel != nil && !a.showsTranslationProgress())) && len(counts) > 0 {
			separator().Style(style.Height(em(16)), style.AlignSelf(style.Center))
		}
		if len(counts) > 0 {
			ui.Row().Style(style.Gap(em(12)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				for _, label := range counts {
					muted(label).Style(style.FontFeatures("tnum"), style.LineHeight(1.1), style.SingleLine(true), style.NoShrink(true))
				}
			})
		}
		if len(counts) > 0 && canOpenOutput {
			separator().Style(style.Height(em(16)), style.AlignSelf(style.Center))
		}
		if canOpenOutput {
			label := locales.StatusOwnerOutput() + locales.ResultOpenFolder()
			open := func() {
				if err := mygo.Shell.OpenPath(filepath.Dir(a.lastOutput)); err != nil {
					a.showError("output-folder", err.Error())
				} else {
					a.clearError("output-folder")
				}
			}
			if compact {
				toolIcon(label, "folder-open").Style(style.Width(em(24)), style.Height(em(24)), style.NoShrink(true)).OnClick(viewAction(open))
			} else {
				lobeButton(label).Style(style.MinHeight(em(24)), style.Height(em(24)), style.FontSize(em(captionSize)), style.LineHeight(1.1), style.Padding(em(4), em(12)), style.NoShrink(true)).OnClick(viewAction(open))
			}
		}
	})
}

// run owns one cancellable operation. Closing to tray does not end this context.
// Callers that replace the workbench ask about unsaved subtitle files first.
