package main

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestCommandPaletteAndShortcuts(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := storeApp(t,
				subtitle.Cue{ID: "c1", Position: 0, StartMs: 0, EndMs: 2500, Text: "First line"},
				subtitle.Cue{ID: "c2", Position: 1, StartMs: 3000, EndMs: 5500, Text: "Second line"},
			)
			tt := newViewTester(t, a.view, 1360, 800)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			for range 4 {
				tt.Frame()
			}
			// Ctrl+K opens the command palette and settles on its first frame.
			firstFrameSettled(t, tt, "command-palette", func() {
				tt.Key(ui.Cmd, ui.KeyK)
			})
			if !a.palette.open || !tt.HasText(locales.CommandPaletteTitle()) {
				t.Fatalf("Ctrl+K did not open command palette: open=%v texts=%v", a.palette.open, tt.Texts())
			}
			// Filter to Settings and execute via keyboard Enter.
			tt.Type(locales.ActionSettings())
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
			if a.palette.open || !a.settingsOpen {
				t.Fatalf("command palette did not execute command on Enter: palette=%v settings=%v", a.palette.open, a.settingsOpen)
			}
			a.settingsOpen = false
			publishTestEdit(tt)
			tt.Frame()

			// Zero-match state in palette exposes Clear search recovery button.
			tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
			tt.Frame()
			tt.Type("zzzznonexistentquery")
			tt.Frame()
			if !tt.HasText(locales.CommandPaletteEmpty()) || !tt.HasText(locales.ActionClearSearch()) {
				t.Fatalf("command palette missing zero-match recovery: %v", tt.Texts())
			}
			if err := tt.Click(locales.ActionClearSearch()); err != nil || a.palette.query != "" {
				t.Fatal("command palette clear search failed", err, a.palette.query)
			}
			tt.Key(0, ui.KeyEscape)
			if a.palette.open {
				t.Fatal("Escape did not close command palette")
			}

			// Dark mode palette screenshot audit check (no white control surfaces).
			tt.SetDark(true)
			a.openCommandPalette()
			publishTestEdit(tt)
			tt.Frame()
			captureRedesign(t, tt, "command-palette-"+language+"-dark")
			a.palette.open = false
			tt.SetDark(false)
			tt.Frame()

			// Keyboard-first workbench shortcuts: track switching & Escape clears search.
			tt.Key(ui.Cmd, ui.Key2)
			if a.subtitleTab != 1 {
				t.Fatalf("Ctrl+2 did not switch to translation track: %d", a.subtitleTab)
			}
			tt.Key(ui.Cmd, ui.Key1)
			if a.subtitleTab != 0 {
				t.Fatalf("Ctrl+1 did not switch to original track: %d", a.subtitleTab)
			}
			a.query = "Second"
			publishTestEdit(tt)
			tt.Frame()
			tt.Key(0, ui.KeyEscape)
			if a.query != "" {
				t.Fatalf("Escape did not clear active search: %q", a.query)
			}

			// Ctrl+F focuses the search input directly.
			tt.Key(ui.Cmd, ui.KeyF)
			tt.Frame()
			tt.Type("First")
			if a.query != "First" {
				t.Fatalf("Ctrl+F did not focus search bar: query=%q", a.query)
			}
			a.query = ""
			publishTestEdit(tt)
			tt.Frame()

			// Delete cue then Ctrl+Z (with list focus, not text input) restores it.
			if err := tt.Click("First line"); err != nil {
				t.Fatal(err)
			}
			a.deleteSubtitle("c2")
			if len(a.activeDocument().Cues) != 1 {
				t.Fatal("cue not deleted", len(a.activeDocument().Cues))
			}
			tt.Frame()
			tt.Key(ui.Cmd, ui.KeyZ)
			if len(a.activeDocument().Cues) != 2 {
				t.Fatalf("Ctrl+Z did not undo cue deletion: %d", len(a.activeDocument().Cues))
			}
			tt.Key(ui.Cmd, ui.KeyY)
			if len(a.activeDocument().Cues) != 1 {
				t.Fatalf("Ctrl+Y did not redo cue deletion: %d", len(a.activeDocument().Cues))
			}
		})
	}
}

func TestUndoOverConfirmation(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := storeApp(t,
				subtitle.Cue{ID: "c1", Position: 0, StartMs: 0, EndMs: 2500, Text: "Cue one"},
				subtitle.Cue{ID: "c2", Position: 1, StartMs: 3000, EndMs: 5500, Text: "Cue two"},
			)
			preset := settings.UserPreset{ID: "user-1", Name: "Cinema", Style: a.currentStyle}
			a.settings.UserPresets = []settings.UserPreset{preset}
			a.settings.EditorPanelCollapsed = true
			a.stylePreset = preset.ID
			a.currentStyle = preset.Style
			tt := newViewTester(t, a.view, 1360, 800)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()

			// Deleting a user preset via helper/menu deletes optimistically without modal confirmation and exposes Undo toast.
			a.deleteUserPreset(0)
			if len(a.settings.UserPresets) != 0 || a.presetDialog != "" {
				t.Fatalf("expected optimistic delete without modal: presets=%d dialog=%q", len(a.settings.UserPresets), a.presetDialog)
			}
			tt.Frame()
			tt.Frame()
			if !tt.HasText(locales.ToastPresetDeleted("Cinema")) || !tt.HasText(locales.EditorUndo()) {
				t.Fatalf("undo toast not shown after preset delete: %v", tt.Texts())
			}
			captureRedesign(t, tt, "undo-toast-"+language)
			tt.SetDark(true)
			tt.Frame()
			captureRedesign(t, tt, "undo-toast-"+language+"-dark")
			tt.SetDark(false)
			tt.Frame()
			if err := tt.Click(locales.EditorUndo()); err != nil {
				t.Fatal(err)
			}
			if len(a.settings.UserPresets) != 1 || a.stylePreset != "user-1" {
				t.Fatalf("toast Undo did not restore preset: %+v active=%q", a.settings.UserPresets, a.stylePreset)
			}
			prefs, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
			if err != nil || len(prefs.UserPresets) != 1 {
				t.Fatalf("restored preset not persisted: %+v err=%v", prefs.UserPresets, err)
			}

			// Batch queue item removal and clear use Undo toast instead of losing items permanently.
			item1 := batchItem{Source: filepath.Join(t.TempDir(), "alpha.mp4"), Status: batchWaiting}
			item2 := batchItem{Source: filepath.Join(t.TempDir(), "beta.mp4"), Status: batchWaiting}
			a.batchItems = []batchItem{item1, item2}
			a.removeBatchFile(item1.Source)
			if len(a.batchItems) != 1 {
				t.Fatal("batch item not removed")
			}
			tt.Frame()
			if !tt.HasText(locales.ToastBatchItemRemoved("alpha.mp4")) {
				t.Fatalf("missing batch remove toast: %v", tt.Texts())
			}
			if err := tt.Click(locales.EditorUndo()); err != nil {
				t.Fatal(err)
			}
			if len(a.batchItems) != 2 || a.batchItems[0].Source != item1.Source {
				t.Fatalf("batch item undo failed: %+v", a.batchItems)
			}

			a.clearBatchFiles()
			publishTestEdit(tt)
			tt.Frame()
			if len(a.batchItems) != 0 || !tt.HasText(locales.ToastBatchCleared(2)) {
				t.Fatalf("batch clear toast missing: len=%d texts=%v", len(a.batchItems), tt.Texts())
			}
			if err := tt.Click(locales.EditorUndo()); err != nil {
				t.Fatal(err)
			}
			if len(a.batchItems) != 2 {
				t.Fatalf("batch clear undo failed: %d", len(a.batchItems))
			}

			// Subtitle deletion shows project Undo toast that restores deleted cue.
			a.deleteSubtitle("c2")
			publishTestEdit(tt)
			tt.Frame()
			if len(a.activeDocument().Cues) != 1 || !tt.HasText(locales.SubtitleDeleted()) {
				t.Fatal("subtitle delete toast missing", tt.Texts())
			}
			if err := tt.Click(locales.EditorUndo()); err != nil {
				t.Fatal(err)
			}
			if len(a.activeDocument().Cues) != 2 {
				t.Fatal("subtitle delete toast Undo did not restore cue")
			}
		})
	}
}

func TestProgressiveDisclosureAndContextAware(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.settings.RecognitionMode = recognitionManual
			a.settings.AsrModel = "cohere-transcribe-2.0-nano-q8_0"
			tt := settled(t, a.workflowPanel, 420, 1400)
			if tt.HasText(locales.WorkflowRecognitionAdvanced()) {
				t.Fatal("OneSub decoding options should stay hidden for non-OneSub model")
			}
			a.settings.AsrModel = "Qwen3-ASR-0.6B-hf"
			publishTestEdit(tt)
			tt.Frame()
			if !tt.HasText(locales.WorkflowRecognitionAdvanced()) {
				t.Fatal("OneSub decoding options missing for OneSub model")
			}
			a.settings.RecognitionMode = recognitionRouted
			publishTestEdit(tt)
			tt.Frame()
			if !tt.HasText(locales.WorkflowRecognitionAdvanced()) {
				t.Fatal("OneSub decoding options missing in smart routing mode")
			}

			// Empty Translation tab when Original cues exist shows direct translate CTA.
			b := storeApp(t, subtitle.Cue{ID: "s1", Position: 0, StartMs: 0, EndMs: 2500, Text: "Hello"})
			b.changeSubtitleTab(1)
			subView := settled(t, b.subtitlesView, 640, 600)
			if !subView.HasText(locales.WorkflowStartTranslate()) {
				t.Fatalf("empty translation track missing direct Start translation CTA: %v", subView.Texts())
			}

			// Unconfigured translation provider shows direct Configure service CTA.
			a.workflowTab = 1
			a.settings.ProviderURL, a.settings.ProviderModel = "", ""
			publishTestEdit(tt)
			tt.Frame()
			if !tt.HasText(locales.TranslationConfigureService()) {
				t.Fatalf("translate tab missing configure service CTA: %v", tt.Texts())
			}
			_ = fmt.Sprint("")
		})
	}
}

func TestEdgeStatesAndZeroMatch(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := storeApp(t,
				subtitle.Cue{ID: "c1", Position: 0, StartMs: 0, EndMs: 2500, Text: "Hello world"},
				subtitle.Cue{ID: "c2", Position: 1, StartMs: 3000, EndMs: 5500, Text: "Another line"},
			)
			tt := settled(t, a.subtitlesView, 640, 600)
			a.query = "unmatchedkeyword"
			publishTestEdit(tt)
			tt.Frame()
			if !tt.HasText(locales.ListNoMatches()) || !tt.HasText(locales.ActionClearSearch()) {
				t.Fatalf("zero-match search overlay missing: %v", tt.Texts())
			}
			if err := tt.Click(locales.ActionClearSearch()); err != nil {
				t.Fatal(err)
			}
			if a.query != "" || !tt.HasText("Hello world") {
				t.Fatal("clear search recovery failed", a.query)
			}

			a.problems.filter = true
			publishTestEdit(tt)
			tt.Frame()
			if !tt.HasText(locales.ListNoProblems()) || !tt.HasText(locales.ActionShowAllSubtitles()) {
				t.Fatalf("zero-problem filter overlay missing: %v", tt.Texts())
			}
			if err := tt.Click(locales.ActionShowAllSubtitles()); err != nil {
				t.Fatal(err)
			}
			if a.problems.filter {
				t.Fatal("show all subtitles recovery failed")
			}

			// Speaker preview empty state inside speakersView.
			a.openSpeakers()
			sp := settled(t, func() { applyStudioTheme(); a.speakersView() }, 900, 700)
			if !sp.HasText(locales.SpeakerPreviewEmpty()) {
				t.Fatalf("speaker dialog missing preview empty hint: %v", sp.Texts())
			}

			// Player empty state drop hint.
			p := nativeForTest(t)
			pv := settled(t, p.playerView, 640, 480)
			if !pv.HasText(locales.PlayerDropHint()) {
				t.Fatalf("player empty state missing drop hint: %v", pv.Texts())
			}
		})
	}
}
