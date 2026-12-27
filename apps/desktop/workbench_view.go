package main

import (
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/action"
	lobeTheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

func (a *NativeApp) translationWorkspace(c *ui.Context, look studio) {
	x, y, subtitles, editor := a.paneSizes(c)
	width, height := a.workspaceSize(c)
	// The split percentage and viewport are known in this frame; the list
	// can choose its compact controls without measuring an earlier layout.
	insets := em(c, 2*workbenchInset)
	subtitleWidth := ((width-panelGap)*(100-x)/100-panelGap)*editor/100 - insets
	paneHeight := height - em(c, toolbarSize+statusBarSize) - 3*panelGap
	// Three independent columns: preview/style, subtitles/editor, workflow.
	// Native splitters retain pointer, keyboard and same-frame layout.
	panelSplit(c, false, &x, func() {
		panelSplit(c, true, &y, func() {
			workbenchPanel(c, look, func() { a.playerViewAtWidth(c, (width-panelGap)*x/100-insets) })
		}, func() {
			workbenchPanel(c, look, func() { a.stylePanelAtSize(c, (width-panelGap)*x/100-insets, paneHeight*(100-y)/100-insets) })
		}, func() {
			previous := a.splitY
			a.settings.StylePanelCollapsed = false
			a.splitY = y
			_, a.splitY, _, _ = a.paneSizes(c)
			if paneHeight*(100-a.splitY)/100-insets <= em(c, headerSize)+1.01 {
				// A drag to the title folds without discarding the height
				// that the disclosure must restore on its next click.
				a.settings.StylePanelCollapsed, a.splitY = true, previous
			}
			a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
		}).Fill()
	}, func() {
		panelSplit(c, false, &editor, func() {
			// Live rows cannot be edited. Give them the empty editor's space
			// without changing the split restored when translation finishes.
			if a.showsTranslationProgress() {
				a.editing, a.composing = false, false
				workbenchPanel(c, look, func() { a.subtitlesViewAtWidth(c, subtitleWidth) })
				return
			}
			panelSplit(c, true, &subtitles, func() {
				workbenchPanel(c, look, func() { a.subtitlesViewAtWidth(c, subtitleWidth) })
			}, func() {
				workbenchPanel(c, look, func() { a.editorViewAtHeight(c, paneHeight*(100-subtitles)/100-insets) })
			}, func() {
				previous := a.subtitleSplit
				a.settings.EditorPanelCollapsed = false
				a.subtitleSplit = subtitles
				_, _, a.subtitleSplit, _ = a.paneSizes(c)
				if paneHeight*(100-a.subtitleSplit)/100-insets <= em(c, headerSize)+1.01 {
					a.settings.EditorPanelCollapsed, a.subtitleSplit = true, previous
				}
				a.prefsSaveDue = c.Now().Add(400 * time.Millisecond)
			}).Fill()
		}, func() {
			workbenchPanel(c, look, func() { a.workflowColumn(c) })
		}, func() {
			a.editorSplit = editor
			_, _, _, a.editorSplit = a.paneSizes(c)
		}).Fill()
	}, func() {
		a.splitX = x
		a.splitX, _, _, _ = a.paneSizes(c)
	}).Grow(1)
}

func (a *NativeApp) view(c *ui.Context) {
	look := applyStudioTheme(c)
	surface := ui.Column(c).Fill()
	surface.Children(func() {
		if a.playerFullscreen {
			a.playerView(c)
			return
		}
		// Reserve the body first, but process workspace selection before
		// building the title, actions and panes for this frame.
		body := ui.Column(c).Grow(1).MinHeight(0)
		// The status bar is a panel too: the same gutter parts it from the
		// panels above.
		ui.Box(c).Height(panelGap).Shrink(0)
		a.statusBar(c, look)
		body.Children(func() {
			a.topBar(c, look)
			ui.Box(c).Height(panelGap).Shrink(0)
			a.withOneBot(c, look, func() {
				if a.studioPage == 0 {
					a.translationWorkspace(c, look)
				} else {
					a.productionView(c, look)
				}
			})
		})
	})
	if paths := surface.DroppedFiles(); len(paths) > 0 {
		if a.studioPage == 1 {
			a.addStudioMedia(paths)
		} else {
			a.acceptFiles(paths)
		}
	}
	a.settingsView(c)
	a.modelManagerView(c)
	a.modelRecycleView(c)
	a.routePromptView(c)
	a.storageConfirmView(c)
	a.candidatesView(c)
	a.proofreadingImportView(c)
	a.exportView(c)
	a.composeView(c)
	a.compressView(c)
	a.translationView(c)
	a.missingSaveView(c)
	a.retranslationView(c)
	a.providerDeleteView(c)
	a.savePromptView(c)
	a.clearView(c)
	a.presetDialogView(c)
	a.insertSubtitleView(c)
	a.findReplaceView(c)
	a.speakersView(c)
	a.commandPaletteView(c)
	a.coverView(c)
	a.prompterView(c)
	a.startupRecoveryView(c)
	a.toastHostView(c)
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
			c.After(a.prefsSaveDue.Sub(c.Now()))
		}
	}
	a.autosaveWorkflow(c)
	// Edits reach the project after a pause in typing, never in the middle of
	// an input-method composition.
	if a.editPending && !a.composing && !a.editDue.IsZero() {
		if !c.Now().Before(a.editDue) {
			a.commitEdit(false)
		} else {
			c.After(a.editDue.Sub(c.Now()))
		}
	}
	// Style previews use their own worker and revision checks. Unrelated
	// background work must not delay a visible style change until it finishes.
	if a.previewPending && !a.previewRunning && !a.storage.cleaning && !a.editPending && a.playerReady && a.mediaPath != "" && len(a.styleCatalog.Presets) > 0 {
		if !c.Now().Before(a.previewDue) {
			a.refreshSubtitles()
		} else {
			c.After(a.previewDue.Sub(c.Now()))
		}
	}
	if c.Shortcut(0, ui.KeyF11) && !c.ShortcutRepeated() {
		a.setPlayerFullscreen(!a.playerFullscreen)
	} else if a.playerFullscreen && c.Shortcut(0, ui.KeyEscape) {
		a.setPlayerFullscreen(false)
	}
	if a.studioPage != 0 && !a.playerFullscreen && !a.anyModalOpen() {
		if a.studioPage != 1 {
			a.production.timelineHovered = false
		}
		if c.Shortcut(ui.Cmd, ui.KeyComma) {
			a.reloadTranslationProfiles()
			a.settingsOpen = true
		}
		if c.Shortcut(ui.Cmd, ui.KeyK) {
			a.openCommandPalette()
		}
		if c.Shortcut(ui.Cmd, ui.KeyJ) {
			a.toggleOneBot()
		}
		if c.Shortcut(ui.Cmd, ui.KeyS) && a.store != nil {
			a.saveProject(true)
		}
		if a.studioPage == 1 {
			if c.Shortcut(ui.Cmd, ui.KeyZ) {
				a.production.history(false)
			}
			if c.Shortcut(ui.Cmd, ui.KeyY) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ) {
				a.production.history(true)
			}
		}
		if c.Shortcut(ui.Cmd, ui.KeyO) && !a.editActionBusy() {
			a.openWorkspaceFiles()
		}
		// Space plays and pauses wherever the focus is, as in an editor: the
		// window takes it without a focus, and the surface around the focus
		// takes it before a focused button, tab or scroller does. Only text
		// fields keep it.
		if a.studioPage != 3 && !c.FocusTakesText() {
			window, around := c.Shortcut(0, ui.KeySpace), surface.Shortcut(0, ui.KeySpace)
			switch {
			case !window && !around:
			case a.studioPage == 1 && a.production.timelineHovered && a.visibleProgram() != nil:
				a.playTimelineFromSpace()
			case a.showsProgram():
				a.toggleProgram()
			case a.production.monitorPlayer != nil:
				a.production.toggleMonitor()
			default:
				a.togglePlayback()
			}
		}
		a.programKeys(c)
		a.sourceKeys(c)
		return
	}
	a.production.timelineHovered = false
	if !a.playerFullscreen && !a.anyModalOpen() {
		if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyS) && !a.busy && a.store != nil {
			a.saveProject(true)
		}
		if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyO) && !a.workbenchBusy() {
			a.openProjectDialog()
		}
		if c.Shortcut(ui.Cmd, ui.KeyK) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyP) {
			a.openCommandPalette()
		}
		if c.Shortcut(ui.Cmd, ui.KeyJ) {
			a.toggleOneBot()
		}
		if c.Shortcut(ui.Cmd, ui.KeyO) && !a.workbenchBusy() {
			a.pickFiles()
		}
		if c.Shortcut(ui.Cmd, ui.KeyComma) {
			a.reloadTranslationProfiles()
			a.settingsOpen = true
		}
		if c.Shortcut(ui.Cmd, ui.KeyH) && !a.workbenchBusy() {
			a.openFindReplace()
		}
		if c.Shortcut(ui.Cmd, ui.KeyF) && len(a.activeDocument().Cues) > 0 && !a.showsTranslationProgress() {
			a.focusSearch = true
		}
		if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyS) && !a.busy && !a.showsTranslationProgress() && len(a.activeDocument().Cues) > 0 && (a.trackHasContent(a.subtitleTab) || a.proofreading && a.trackHasContent(2)) {
			a.saveTrack(a.subtitleTab, true)
		} else if c.Shortcut(ui.Cmd, ui.KeyS) && !a.busy {
			a.saveTrack(a.subtitleTab, false)
		}
		if c.Shortcut(ui.Cmd, ui.KeyE) && !a.busy && a.snapshot != nil && len(a.snapshot.Document.Cues) > 0 {
			a.requestExport()
		}
		if c.Shortcut(ui.Cmd, ui.KeyL) && len(a.activeDocument().Cues) > 0 && !a.subtitleSelectionMode() {
			a.locateCurrent()
		}
		if !c.FocusTakesText() && !a.workbenchBusy() && a.snapshot != nil {
			if c.Shortcut(ui.Cmd, ui.KeyZ) && (a.snapshot.CanUndo || a.editPending) {
				a.undo(false)
			} else if (c.Shortcut(ui.Cmd, ui.KeyY) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ)) && a.snapshot.CanRedo {
				a.undo(true)
			}
		}
		if c.Shortcut(ui.Cmd, ui.Key1) && !a.proofreading {
			a.changeSubtitleTab(0)
		} else if c.Shortcut(ui.Cmd, ui.Key2) && !a.proofreading {
			a.changeSubtitleTab(1)
		}
		if c.Shortcut(ui.Alt, ui.KeyUp) {
			a.stepPlayerCue(-1)
		} else if c.Shortcut(ui.Alt, ui.KeyDown) {
			a.stepPlayerCue(1)
		}
		if c.Shortcut(ui.Alt, ui.KeyLeft) && a.playbackAvailable() {
			a.seekBy(-15)
		} else if c.Shortcut(ui.Alt, ui.KeyRight) && a.playbackAvailable() {
			a.seekBy(15)
		}
		if c.Shortcut(ui.Alt, ui.KeyM) && a.snapshot != nil && a.snapshot.Manifest.MediaPath != "" {
			a.toggleMute(c.Now())
		}
		if c.Shortcut(0, ui.KeyEscape) {
			if a.subtitleSelectionMode() {
				a.subtitleChecked[a.subtitleTab] = nil
			} else if a.query != "" {
				a.query = ""
			}
		}
	}
	if a.playbackShortcut(c) {
		a.togglePlayback()
	}
	if !a.playerFullscreen && !a.workbenchBusy() && a.list.Shortcut(c, 0, ui.KeyDelete) {
		if a.subtitleSelectionMode() {
			a.deleteCheckedSubtitles()
		} else if cues := a.activeDocument().Cues; a.selected >= 0 && a.selected < len(cues) {
			a.deleteSubtitle(cues[a.selected].ID)
		}
	}
}

// paneSizes clamps only the displayed shares, so startup or a narrow window
// cannot overwrite the user's proportions. Split OnChange callbacks also use
// these bounds to persist actual divider gestures, never temporary resizing.
func (a *NativeApp) paneSizes(c *ui.Context) (player, top, subtitles, editor float32) {
	player, top, subtitles, editor = a.splitX, a.splitY, a.subtitleSplit, a.editorSplit
	width, height := a.workspaceSize(c)
	toolbar := em(c, toolbarSize)
	// The gutter below the toolbar and the split's own gutter are not part
	// of either pane. Include them instead of leaving a phantom scrollbar.
	height -= toolbar + em(c, statusBarSize) + 3*panelGap
	keep := func(percent *float32, room, first, second float32) {
		// Nested percentage conversion can lose a fraction of a pixel at
		// an exact minimum. Keep the bound instead of reverting to the ratio.
		if room+.01 >= first+second {
			*percent = min(max(*percent, first/room*100), 100-second/room*100)
		}
	}
	// Clamp display sizes only when the requested ratios cannot fit the
	// inspector's fixed action and title. User proportions stay unchanged.
	workflowMinimum := em(c, 252)
	titleWidth, _ := c.MeasureText(0, ui.Span{Text: locales.TranslationOptimizeTimeline(), Size: em(c, bodySize), Weight: 600})
	// The timeline button also needs its own padding and one-DIP border
	// around the icon badge, gap and complete single-line title.
	workflowMinimum = max(workflowMinimum, float32(math.Ceil(float64(titleWidth+em(c, 2*panelPad+24+28+8)+2))))
	for _, label := range []string{locales.WorkflowStartRecognize(), locales.WorkflowStartTranslate(), locales.WorkflowRetranslate()} {
		w, _ := c.MeasureText(0, ui.Span{Text: label, Weight: 500})
		workflowMinimum = max(workflowMinimum, float32(math.Ceil(float64(w+em(c, 2*panelPad+32+iconSize+8)+2))))
	}
	// Reserve the style split's labels at the supported minimum. If the OS work
	// area is smaller, retain the compact bounds for the other two columns.
	insets := em(c, 2*workbenchInset)
	workflowMinimum += insets
	playerFloor := em(c, 160) + insets
	if a.playerCodec != nil {
		playerFloor = em(c, 324) + insets
	}
	// Leave 96 DIP of readable text after the paired monospaced timecodes,
	// number, selection gutter, scrollbar and navigation rail.
	listMinimum := min(em(c, 368)+insets, max(em(c, 160)+insets, width-2*panelGap-playerFloor-workflowMinimum))
	otherMinimum := listMinimum + workflowMinimum + panelGap
	playerMinimum := min(em(c, 700)+insets, max(playerFloor, width-panelGap-otherMinimum))
	keep(&player, width-panelGap, playerMinimum, otherMinimum)
	// Content must scroll inside a deliberately shortened pane, never
	// override a user's drag with its measured natural height.
	// Inspectors can fold to their native title bar and its separator.
	// Content visibility uses this same frame's allocation, never old bounds.
	keep(&top, height, em(c, 240)+insets, em(c, headerSize)+1+insets)
	keep(&subtitles, height, em(c, 240)+insets, em(c, headerSize)+1+insets)
	// Reserve a usable inspector at the initial proportions. Neither a
	// resize nor a temporary height constraint updates a user's saved split.
	defaults := settings.Default()
	if top == float32(defaults.TopHeight) {
		keep(&top, height, em(c, 240)+insets, min(height-em(c, 240)-insets, em(c, 210)+insets))
	}
	// The recovery instructions and wrapped actions replace the picture.
	// Temporarily borrow space from styles until the decoder is available.
	if a.playerCodec != nil {
		keep(&top, height, em(c, 368)+insets, em(c, headerSize)+1+insets)
	}
	if subtitles == float32(defaults.SubtitleHeight) && height < em(c, 880) {
		// Three wrapped toolbar rows still leave room for a complete cue.
		list := em(c, 336) + insets
		keep(&subtitles, height, list, min(height-list, em(c, 260)+insets))
	}
	// Folding is independent of the saved split: expanding restores the
	// previous working height even after a resize or application restart.
	foldedTop := max(0, 100-(em(c, headerSize)+1+insets)/max(height, 1)*100)
	if a.settings.StylePanelCollapsed {
		top = foldedTop
	}
	if a.settings.EditorPanelCollapsed {
		subtitles = foldedTop
	}
	keep(&editor, (width-panelGap)*(100-player)/100-panelGap, listMinimum, workflowMinimum)
	return
}

func (a *NativeApp) openWorkspaceFiles() {
	if a.studioPage == 1 {
		a.importAssets()
		return
	}
	a.pickFiles()
}

// The flexible filename gives way to commands as the viewport narrows.
// Subtitle-only projects use their subtitle filename in the same slot.
func (a *NativeApp) topBar(c *ui.Context, look studio) {
	width, _ := c.Size()
	// Equal command columns keep the title on the window axis even when
	// the workspace changes the number of actions on the right.
	compact := width < em(c, 1280)
	wide := width >= em(c, 1680)
	side := em(c, 580)
	if compact {
		side = em(c, 354)
	} else if wide {
		side = em(c, 704)
		if width >= em(c, 1920) {
			side = em(c, 860)
		}
	}
	command := func(label, name string) ui.Element {
		if !wide {
			return toolIcon(c, label, name).Size(em(c, 26), em(c, 26))
		}
		btn := quietIconButton(c, label, name).MinHeight(em(c, 26)).Height(em(c, 26)).Padding(0, em(c, 8)).FontSize(em(c, 12.5))
		if !btn.Hovered() {
			btn.TextColor(c.Theme().TextMuted)
		}
		return btn
	}
	hasMedia := a.snapshot != nil && a.snapshot.Manifest.MediaPath != ""
	hasCues := a.snapshot != nil && len(a.snapshot.Document.Cues) > 0
	ui.Row(c).Height(em(c, toolbarSize)).Shrink(0).AlignItems(ui.Center).Gap(em(c, 10)).Padding(0, em(c, 10)).Background(look.panel).Label(locales.A11yToolbar()).Children(func() {
		busyHint := locales.HintBusy()
		clearReason := locales.HintNoWorkbench()
		if a.workbenchBusy() {
			clearReason = busyHint
		}
		ui.Row(c).Width(side).Gap(em(c, 4)).AlignItems(ui.Center).Shrink(0).Children(func() {
			if a.studioPage != 0 {
				a.initProduction()
				if a.studioPage != 3 {
					a.prepareTimeline(timelineViewport(c, width), a.studioPage == 1)
					a.syncProgram()
				}
				if a.studioPage == 2 {
					a.prepareDialogue()
				}
			}
			add := locales.ActionAddFiles()
			if a.studioPage == 1 {
				add = locales.StudioImportMedia()
			}
			var open ui.Element
			if width < em(c, 1500) {
				open = toolIcon(c, add, "folder-open").Size(em(c, 32), em(c, 32))
			} else {
				open = iconButton(c, add, "folder-open").MinHeight(em(c, 30)).Height(em(c, 30)).Padding(0, em(c, 10))
			}
			openBusy := a.workbenchBusy()
			if a.studioPage == 1 {
				openBusy = a.editActionBusy()
			}
			open.Disabled(openBusy).
				Tooltip(actionTooltip(tooltipWithShortcut(add, "Ctrl+O"), busyHint, openBusy)).OnClick(a.openWorkspaceFiles)
			lobeMenuButton(c, locales.ProjectMenu(), "folder", true, a.projectCommands).Tooltip(locales.ProjectMenu())
			toolIcon(c, locales.ActionClearWorkbench(), "eraser").Size(em(c, 30), em(c, 30)).Disabled(a.workbenchBusy() || a.snapshot == nil).
				Tooltip(actionTooltip(locales.ActionClearWorkbench(), clearReason, a.workbenchBusy() || a.snapshot == nil)).OnClick(a.requestClear)
		})
		path := ""
		if a.snapshot != nil {
			path = a.snapshot.Manifest.MediaPath
			if path == "" {
				path = a.snapshot.Manifest.SubtitlePath
			}
		}
		metaText := ""
		if a.studioPage == 1 && len(a.production.clips) > 0 {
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
		ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Justify(ui.Center).Gap(em(c, 1)).Children(func() {
			if path != "" {
				elidedText(c, filepath.Base(path)).FillWidth().TextAlign(ui.Center).FontSize(em(c, 13.5)).FontWeight(600).Tooltip(path)
			}
			if metaText != "" && width >= em(c, 820) {
				ui.Text(c, metaText).FillWidth().MinWidth(0).TextAlign(ui.Center).Font(monoFont).FontFeatures("tnum").FontSize(em(c, 11)).TextColor(c.Theme().TextMuted).SingleLine().Tooltip(metaText)
			}
		})
		ui.Row(c).Width(side).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Gap(em(c, 10)).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(em(c, 4)).Shrink(0).Children(func() {
				exportReason := locales.HintNeedsSubtitles()
				mediaReason := locales.HintNeedsMedia()
				if a.busy {
					exportReason, mediaReason = locales.HintBusy(), locales.HintBusy()
				}
				if a.studioPage == 0 {
					command(locales.MenuExportSubtitles(), "file-down").Disabled(a.busy || !hasCues).
						Tooltip(actionTooltip(tooltipWithShortcut(locales.MenuExportSubtitles(), "Ctrl+E"), exportReason, a.busy || !hasCues)).OnClick(a.requestExport)
					mediaDisabled := a.composeSlotBusy() || !hasMedia
					if a.composeSlotBusy() {
						mediaReason = locales.HintBusy()
					}
					command(locales.ActionCompress(), "file-video").Disabled(mediaDisabled).
						Tooltip(actionTooltip(locales.ActionCompress(), mediaReason, mediaDisabled)).OnClick(func() { a.compressOpen = true })
				}
				if !compact && (!wide || width >= em(c, 1920)) && !a.composeInBackground {
					label := locales.CommandPaletteTitle()
					labelW, _ := c.MeasureText(0, ui.Span{Text: label, Size: em(c, captionSize)})
					hotkeyW, _ := c.MeasureText(0, ui.Span{Text: "Ctrl+K", Font: monoFont, Size: em(c, 11)})
					barW := max(em(c, 168), min(em(c, 228), labelW+hotkeyW+em(c, 58)))
					searchTrigger := ui.ButtonBase(c).Label(label).
						Height(em(c, 30)).Width(barW).Padding(0, em(c, 10)).Gap(em(c, 8)).
						Radius(em(c, 8)).Background(look.well).Border(1, look.hairline).
						AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).
						Tooltip(tooltipWithShortcut(label, "Ctrl+K")).
						OnClick(a.openCommandPalette)
					if searchTrigger.Hovered() {
						searchTrigger.Background(c.Theme().SurfaceHover)
					}
					searchTrigger.Children(func() {
						icon(c, "text-search").Size(em(c, 14), em(c, 14)).TextColor(c.Theme().TextMuted.Alpha(0.72)).Shrink(0)
						ui.Text(c, label).FontSize(em(c, captionSize)).TextColor(c.Theme().TextMuted.Alpha(0.86)).SingleLine().Grow(1).MinWidth(0)
						ui.Text(c, "Ctrl+K").Font(monoFont).FontSize(em(c, 11)).TextColor(c.Theme().TextMuted.Alpha(0.45)).NoWrap().Shrink(0)
					})
				} else {
					toolIcon(c, locales.CommandPaletteTitle(), "text-search").Size(em(c, 30), em(c, 30)).
						Tooltip(tooltipWithShortcut(locales.CommandPaletteTitle(), "Ctrl+K")).OnClick(a.openCommandPalette)
				}
				oneBotToggle := svgToolIcon(c, locales.OneBotTitle(), lucide.Sparkles(), em(c, 30)).
					Tooltip(tooltipWithShortcut(locales.OneBotTitle(), "Ctrl+J")).AccessSelected(a.settings.OneBotOpen).OnClick(a.toggleOneBot)
				if a.settings.OneBotOpen {
					bg := look.selected
					if oneBotToggle.Hovered() {
						if c.Theme().Dark {
							bg = c.Theme().Accent.Alpha(0.24)
						} else {
							bg = c.Theme().Accent.Alpha(0.16)
						}
					}
					oneBotToggle.Background(bg).Border(1, c.Theme().Accent.Alpha(0.32)).TextColor(c.Theme().Accent)
				}
				toolIcon(c, locales.ActionSettings(), "settings").Size(em(c, 30), em(c, 30)).
					Tooltip(tooltipWithShortcut(locales.ActionSettings(), "Ctrl+,")).OnClick(func() { a.reloadTranslationProfiles(); a.settingsOpen = true })
			})
			separator(c).Height(em(c, 18)).AlignSelf(ui.Center).Shrink(0)
			if a.studioPage != 0 {
				a.productionAction(c)
				return
			}
			ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Shrink(0).Children(func() {
				label, disabled, run := locales.ActionCompose(), a.composeSlotBusy() || !hasMedia, a.compose
				// Reopen a background export from the same place it started.
				if a.composeRunning && a.composeInBackground && !a.compressRunning && !a.audioExtractRunning {
					label, disabled, run = locales.ComposeShowProgress(), false, a.showComposeProgress
				}
				composeReason := locales.HintNeedsMedia()
				if a.composeSlotBusy() {
					composeReason = locales.HintBusy()
				}
				stylePrimaryDisabled(c, primaryPillButton(c, label, "clapperboard"), disabled).
					Tooltip(actionTooltip(label, composeReason, disabled)).OnClick(run)
			})
		})
	})
}

// Both split sizing and the toolbar use this height in the first frame.
const (
	toolbarSize   = 54
	statusBarSize = 44
)

func (a *NativeApp) workspaceBar(c *ui.Context) {
	labels := []string{locales.StudioTranslate(), locales.StudioCut(), locales.StudioVoice(), locales.StudioNodes(), locales.StudioDeliver()}
	props := lobeAction.SegmentedProps{
		Size:  lobeTheme.Small,
		Icons: []*ui.SVG{icons["languages"], icons["clapperboard"], icons["audio-lines"], icons["route"], icons["file-down"]},
	}
	theme := *c.Theme()
	theme.FontSize = em(c, captionSize)
	ui.Themed(c, &theme).Background(ui.Transparent).Shrink(0).Children(func() {
		lobeAction.Segmented(c, &a.studioPage, labels, props).Label(locales.StudioWorkspace()).OnChange(a.workspaceChanged)
	})
}

func (a *NativeApp) workspaceChanged() {
	a.production.closeMonitor()
	if a.production.program != nil {
		a.production.program.Pause()
	}
	a.production.linesNode = ""
	if a.studioPage == 3 {
		a.pausePlayback()
	} else if a.studioPage == 4 {
		a.previewTargets(a.production.graph.Targets)
	}
	if !a.commitEdit(true) {
		a.studioPage = 0
	}
}

// Keep the failure reason visible until its operation clears or replaces it.
// Elapsed time alone cannot resolve an error; long reasons remain in a tooltip.
func (a *NativeApp) statusBar(c *ui.Context, look studio) {
	width, _ := c.Size()
	compact := width < em(c, 680) || a.lastOutput != "" && width < em(c, 1600)
	ui.Row(c).Height(em(c, statusBarSize)).Shrink(0).Padding(0, em(c, 14)).Gap(em(c, 12)).AlignItems(ui.Center).Background(look.panel).FontSize(em(c, captionSize)).Label(locales.A11yStatusBar()).Children(func() {
		// Each side keeps its message or actions and its module times on one
		// line when they fit, and wraps the times to a second line otherwise.
		left := ui.Row(c).Wrap().GapX(em(c, 12)).AlignItems(ui.Center).Grow(1).Basis(0).MinWidth(0)
		a.workspaceBar(c)
		left.Children(func() {
			if a.hasStatusMessage() {
				ui.Row(c).AlignItems(ui.Center).Gap(em(c, 8)).MinWidth(0).Children(func() { a.statusMessages(c, compact) })
			}
			if a.studioPage == 0 {
				a.moduleTimesView(c, timingRecognition, timingTranslation)
			}
		})
		// Reverse wrapping keeps the actions on the upper line and the times
		// below them, the same order as the left side.
		ui.Row(c).WrapReverse().GapX(em(c, 12)).AlignItems(ui.Center).Justify(ui.End).Grow(1).Basis(0).MinWidth(0).Children(func() {
			if a.studioPage == 0 {
				a.moduleTimesView(c, timingMedia, timingCompose)
			}
			a.statusActions(c, compact, width)
		})
	})
}

func (a *NativeApp) hasStatusMessage() bool {
	return a.errorText != "" || a.status != "" || !a.showsTranslationProgress() && a.cueReading(a.selected).Problem()
}

func (a *NativeApp) statusMessages(c *ui.Context, compact bool) {
	readingHint := false
	if !a.showsTranslationProgress() {
		if load := a.cueReading(a.selected); load.Problem() {
			label, detail := a.readingLabel(a.activeDocument().Cues[a.selected], load)
			ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).Shrink(0).Children(func() {
				icon(c, "triangle-alert").TextColor(c.Theme().Danger).Label(locales.A11yWarningIcon()).Tooltip(locales.StatusOwnerSubtitle() + detail)
				if !compact {
					muted(c, locales.StatusOwnerSubtitle()+label).TextColor(c.Theme().Danger).SingleLine().Shrink(0).Tooltip(locales.StatusOwnerSubtitle() + detail)
				}
			})
			readingHint = true
		}
	}
	if readingHint && (a.errorText != "" || a.status != "") {
		separator(c).Height(em(c, 16)).AlignSelf(ui.Center)
	}
	if a.errorText == "" && a.status == "" {
		return
	}
	message, ink := locales.StatusOwnerStatus()+a.status, c.Theme().TextMuted
	if a.errorText != "" {
		message, ink = locales.StatusOwnerError()+a.errorText, c.Theme().Danger
		icon(c, "triangle-alert").TextColor(ink).Label(locales.A11yWarningIcon()).Tooltip(message)
	}
	label := ui.Text(c, message).SingleLine().TextColor(ink).Grow(1).MinWidth(0)
	if label.Truncated() || strings.ContainsAny(message, "\r\n") {
		label.Tooltip(message)
	}
}

func (a *NativeApp) statusActions(c *ui.Context, compact bool, width float32) {
	original, optimized := a.subtitleCounts()
	counts := []string{}
	if original > 0 {
		counts = append(counts, locales.StatusOriginalCount(original))
	}
	if optimized > 0 {
		label := locales.StatusTranslationCount(optimized)
		if a.hasOptimizedTimeline() {
			label = locales.StatusOptimizedCount(optimized)
		}
		counts = append(counts, label)
	}
	ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Justify(ui.End).Children(func() {
		activeDownloads := a.activeModelDownloads()
		hasDownloads := len(activeDownloads) > 0
		backgroundCompose := a.composeRunning && (a.composeInBackground || !a.composeShowsInWorkspace()) && !a.compressRunning && !a.audioExtractRunning
		canCancel := a.busy && a.cancel != nil && !a.choosingFile && !a.recognitionRunning
		canCancelCompose := a.composeRunning && !backgroundCompose && !a.composeShowsInWorkspace() && a.composeCanCancel()
		canCancelNodes := a.nodeTaskRunning && a.nodeTaskCancel != nil
		canOpenOutput := a.lastOutput != "" && !a.busy && !a.composeRunning
		compact = compact || hasDownloads && width < em(c, 1920)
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
			dlBtn := ui.ButtonBase(c).MinHeight(em(c, 24)).Height(em(c, 24)).Padding(0, em(c, 8)).Radius(em(c, 6)).Gap(em(c, 8)).AlignItems(ui.Center).Shrink(0).Background(studioColors(c).panel).Border(1, c.Theme().Border).Cursor(ui.CursorPointer).Label(label).Tooltip(label).OnClick(a.openActiveModelDownload)
			if dlBtn.Hovered() {
				dlBtn.Background(c.Theme().SurfaceHover)
			}
			dlBtn.Children(func() {
				icon(c, "download").TextColor(c.Theme().Accent).Shrink(0)
				if compact && len(counts) > 0 && (backgroundCompose || canCancel || canOpenOutput) {
					return
				}
				if !compact {
					elidedText(c, label).FontSize(em(c, captionSize)).TextColor(c.Theme().TextMuted).MaxWidth(em(c, 160)).Shrink(0)
				}
				lobeProgress(c, fraction).Width(em(c, 72)).Shrink(0).Label(locales.StatusOwnerTask() + locales.A11yModelDownloadProgress())
				if fraction >= 0 {
					muted(c, locales.Percent(100*fraction)).SingleLine().FontFeatures("tnum").Shrink(0)
				}
			})
			if backgroundCompose || canCancel || len(counts) > 0 || canOpenOutput {
				separator(c).Height(em(c, 16)).AlignSelf(ui.Center)
			}
		}
		if backgroundCompose {
			// The same worker fraction drives both progress surfaces. Negative
			// fractions retain the native indeterminate bar during preparation/checks.
			ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Shrink(0).Children(func() {
				muted(c, locales.StatusOwnerTask()).SingleLine().Shrink(0)
				progressWidth := float32(120)
				if len(counts) > 1 && width < em(c, 1600) {
					progressWidth = 64
				}
				lobeProgress(c, a.composeProgress.Fraction).Width(em(c, progressWidth)).Shrink(0).Label(locales.A11yComposeProgress()).Tooltip(composeStageLabel(a.composeProgress.Stage))
				if a.composeProgress.Fraction >= 0 {
					muted(c, locales.Percent(100*a.composeProgress.Fraction)).SingleLine().FontFeatures("tnum").Shrink(0)
				}
				if a.composeCanCancel() && !a.composeShowsInWorkspace() {
					lobeButton(c, locales.ActionCancelTask()).MinHeight(em(c, 22)).Height(em(c, 22)).FontSize(em(c, captionSize)).Padding(em(c, 2), em(c, 8)).Shrink(0).OnClick(a.cancelCompose)
				}
			})
		} else if canCancelCompose {
			lobeButton(c, locales.StatusOwnerTask()+locales.ActionCancelTask()).MinHeight(em(c, 24)).Height(em(c, 24)).FontSize(em(c, captionSize)).LineHeight(1.1).Padding(em(c, 4), em(c, 12)).Shrink(0).OnClick(a.cancelCompose)
		} else if canCancel {
			lobeButton(c, locales.StatusOwnerTask()+locales.ActionCancelTask()).MinHeight(em(c, 24)).Height(em(c, 24)).FontSize(em(c, captionSize)).LineHeight(1.1).Padding(em(c, 4), em(c, 12)).Shrink(0).OnClick(func() { a.cancel() })
		}
		if canCancelNodes {
			lobeButton(c, locales.StatusOwnerTask()+locales.ActionCancelTask()).MinHeight(em(c, 24)).Height(em(c, 24)).FontSize(em(c, captionSize)).LineHeight(1.1).Padding(em(c, 4), em(c, 12)).Shrink(0).OnClick(func() { a.nodeTaskCancel() })
		}
		// A translation runs beside other work; it can be stopped from any
		// workspace without its progress view.
		if a.translationCancel != nil && !a.showsTranslationProgress() {
			lobeButton(c, locales.TranslationStop()).MinHeight(em(c, 24)).Height(em(c, 24)).FontSize(em(c, captionSize)).LineHeight(1.1).Padding(em(c, 4), em(c, 12)).Shrink(0).OnClick(a.cancelTranslation)
		}
		if (backgroundCompose || canCancel || canCancelCompose || canCancelNodes || (a.translationCancel != nil && !a.showsTranslationProgress())) && len(counts) > 0 {
			separator(c).Height(em(c, 16)).AlignSelf(ui.Center)
		}
		if len(counts) > 0 {
			ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).Shrink(0).Children(func() {
				for _, label := range counts {
					muted(c, label).FontFeatures("tnum").LineHeight(1.1).SingleLine().Shrink(0)
				}
			})
		}
		if len(counts) > 0 && canOpenOutput {
			separator(c).Height(em(c, 16)).AlignSelf(ui.Center)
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
				toolIcon(c, label, "folder-open").Size(em(c, 24), em(c, 24)).Shrink(0).OnClick(open)
			} else {
				lobeButton(c, label).MinHeight(em(c, 24)).Height(em(c, 24)).FontSize(em(c, captionSize)).LineHeight(1.1).Padding(em(c, 4), em(c, 12)).Shrink(0).OnClick(open)
			}
		}
	})
}

// run owns one cancellable operation. Closing to tray does not end this context.
// Callers that replace the workbench ask about unsaved subtitle files first.
