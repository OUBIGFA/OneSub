package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestDialogPressSurvivesRefresh(t *testing.T) {
	open, result := true, -1
	message := "Ready"
	tt := settled(t, func() {
		applyStudioTheme()
		confirmationDialog(func(choice int) { result = choice }, &open, "Review", message, "Back", "Apply")
	}, 1100, 720)
	button, ok := tt.Find("Apply")
	if !ok {
		t.Fatal("missing confirmation action")
	}
	press := func() {
		tt.Press(button.Center(), 0)
		testViews[tt].requestRefresh()
		tt.Frame()
	}
	for _, end := range []struct {
		label string
		run   func()
	}{
		{"Backdrop", func() { tt.Release(ui.Point{X: 10, Y: 10}) }},
		{"Outside", func() { tt.Release(ui.Point{X: -10, Y: -10}) }},
		{"Cancelled", tt.CancelPress},
		{"Focus lost", func() { tt.SetFocused(false); tt.SetFocused(true) }},
	} {
		message = end.label
		press()
		end.run()
		tt.Frame()
		if !open || result != -1 || !tt.HasText(message) {
			t.Fatalf("%s: stale or activated dialog, result %d, text %v", message, result, tt.Texts())
		}
	}
	press()
	tt.Release(button.Center())
	if open || result != 1 || tt.HasText("Apply") {
		t.Fatal("refresh lost the confirmation click", open, result)
	}
}

func TestWorkspacePickersSurviveRefresh(t *testing.T) {
	for _, name := range []string{"font", "voice", "mode"} {
		t.Run(name, func(t *testing.T) {
			a := nativeForTest(t)
			value := ""
			status := "ready"
			a.production.voices = []string{"Alpha", "Beta"}
			tt := settled(t, func() {
				applyStudioTheme()
				switch name {
				case "font":
					lobeCombobox(&value, a.production.voices).Label(name)
				case "voice":
					a.voiceField("windows", &value, name)
				case "mode":
					lobeSelect(&value, a.production.voices).Label(name)
				}
				ui.Text(status)
			}, 400, 400)
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("Alpha") {
				t.Fatal("no choices on click")
			}
			if name != "mode" {
				tt.Type("Al")
			}
			status = "completed"
			testViews[tt].requestRefresh()
			tt.Advance(400 * time.Millisecond)
			if err := tt.Click("Alpha"); err != nil || value != "Alpha" {
				t.Fatalf("lost choice after refresh: %q %v", value, err)
			}
			tt.Frame()
			if !tt.HasText(status) {
				t.Fatal("selection did not release refresh")
			}
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("Beta") {
				t.Fatal("cannot reopen choices")
			}
			status = "updated"
			testViews[tt].requestRefresh()
			if name == "mode" {
				tt.Key(0, ui.KeyEscape)
			} else {
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("No match")
			}
			tt.Frame()
			if !tt.HasText(status) || tt.HasText("Beta") {
				t.Fatal("a dismissed or empty picker blocked updates")
			}
		})
	}
}

func TestSubtitleEscapeClearsSelectionBeforeSearch(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "1", Text: "Hello", EndMs: 1000})
	a.query = "Hello"
	a.checkAllSubtitles()
	tt := settled(t, a.view, 1280, 800)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.subtitleSelectionMode() || a.query != "Hello" {
		t.Fatal("Escape should first clear checked subtitles and keep the search")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.query != "" {
		t.Fatal("Escape did not clear the remaining search")
	}
}

func TestWorkspaceEditsSurviveSwitching(t *testing.T) {
	a := draftApp(t)
	tt := settled(t, a.view, 1440, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	move := func(page int, label string) {
		t.Helper()
		bar, _ := tt.Find(locales.StudioWorkspace())
		for _, el := range tt.AccessAll() {
			if el.Role == ui.RoleRadio && el.Name == label && el.Bounds.Y >= bar.Y {
				tt.ClickAt(ui.Point{X: el.Bounds.X + el.Bounds.W/2, Y: el.Bounds.Y + el.Bounds.H/2})
				tt.Frame()
				if a.studioPage == page {
					return
				}
			}
		}
		t.Fatalf("could not switch to %q, current page %d", label, a.studioPage)
	}
	typeText := func(label, value string) {
		t.Helper()
		field, ok := tt.AccessByRole(ui.RoleTextField, label)
		if !ok {
			t.Fatalf("no field %q", label)
		}
		tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
		tt.Key(ui.Cmd, ui.KeyA)
		for _, ch := range value {
			tt.Type(string(ch))
			tt.Frame()
		}
	}
	typeText(locales.A11yCueText(), "Hello")
	move(1, locales.StudioCut())
	if a.activeDocument().Cues[0].Text != "Hello" {
		t.Fatalf("subtitle changed while leaving translation: %q", a.activeDocument().Cues[0].Text)
	}
	tt.Key(0, ui.KeyM)
	tt.Frame()
	p := &a.production
	move(2, locales.StudioVoice())
	typeText(locales.A11yCueText(), "Hello again")
	move(3, locales.StudioNodes())
	if a.activeDocument().Cues[0].Text != "Hello again" {
		t.Fatalf("voice edit changed while switching pages: %q", a.activeDocument().Cues[0].Text)
	}
	typeText(locales.NodeName(), "Interview")
	nodeID := p.selected
	move(4, locales.StudioDeliver())
	target, ok := tt.AccessByRole(ui.RoleSwitch, kindLabel("dub"))
	if !ok {
		t.Fatal("no dub target")
	}
	tt.ClickAt(ui.Point{X: target.Bounds.X + target.Bounds.W/2, Y: target.Bounds.Y + target.Bounds.H/2})
	tt.Frame()
	move(0, locales.StudioTranslate())
	tt.Advance(2 * time.Second)
	tt.Frame()
	if a.draft != "Hello again" || p.node(nodeID).Name != "Interview" || !slices.Contains(p.graph.Targets, "dub") || len(p.node("cut").Markers) != 1 {
		t.Fatalf("lost workspace edit: draft=%q, name=%q targets=%v markers=%v", a.draft, p.node(nodeID).Name, p.graph.Targets, p.node("cut").Markers)
	}
	_, raw, err := a.store.Workflow(0)
	if err != nil || string(raw) != string(a.workflowJSON()) {
		t.Fatalf("workflow on disk is stale after switching workspaces: %v", err)
	}
}

// The real SmartSub catalog is read once per test binary: each worker launch
// costs about a second and the catalog never changes during a run. Every app
// decodes its own copy so tests that edit presets cannot leak into others.
var styleCatalogOnce = sync.OnceValues(func() ([]byte, error) {
	scratch, err := os.MkdirTemp("", "onesub-style-catalog-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	catalog, err := styles.Client{Executable: os.Getenv("ONESUB_STYLE_WORKER"), Scratch: scratch}.Catalog(context.Background())
	if err != nil {
		return nil, err
	}
	return json.Marshal(catalog)
})

func withStyleCatalog(t *testing.T) *NativeApp {
	t.Helper()
	a := nativeForTest(t)
	raw, err := styleCatalogOnce()
	if err != nil {
		t.Fatal(err)
	}
	var catalog styles.Catalog
	if err = json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	a.styleCatalog = catalog
	a.currentStyle = catalog.DefaultStyle
	a.stylePreset = "default"
	a.snapshot = &project.Snapshot{Document: subtitle.Document{Format: "srt", Cues: []subtitle.Cue{{ID: "c1", Text: "source", OriginalText: "source", StartMs: 0, EndMs: 2000}}}}
	a.selected = 0
	a.loadDraft()
	return a
}

func TestStyleColorSelection(t *testing.T) {
	value := "#000000"
	tt := settled(t, func() { colorWell(locales.StyleTextColor(), &value) }, 400, 500)
	if err := tt.Click(locales.StyleTextColor()); err != nil {
		t.Fatal(err)
	}
	testViews[tt].requestRefresh()
	tt.Advance(400 * time.Millisecond)
	if err := tt.Click("Green"); err != nil {
		t.Fatal(err)
	}
	if value != "#22C55E" {
		t.Fatalf("selected green, style has %q", value)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if testViews[tt].dragHolds != 0 || tt.HasText("Green") {
		t.Fatal("color picker did not release the workbench")
	}
}

func TestWorkbenchRegionsAndStyleSections(t *testing.T) {
	a := withStyleCatalog(t)
	a.splitY = 40
	tt := settled(t, a.view, 1700, 1100)
	video, ok := tt.Find("视频播放区")
	if !ok {
		t.Fatal(tt.Texts())
	}
	original, ok := tt.Find(locales.A11ySubtitleTabs())
	if !ok {
		t.Fatal(tt.Texts())
	}
	editor, _ := tt.Find("字幕编辑")
	style, _ := tt.Find("字幕样式")
	if original.X <= video.X+video.W || editor.Y <= original.Y || style.X >= editor.X || style.Y <= video.Y+video.H || style.Y >= editor.Y {
		t.Fatal(video, original, editor, style)
	}
	if tt.HasText("左边距") {
		t.Fatal("placement fields crowd the text page")
	}
	if err := tt.Click("布局"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	for _, label := range []string{"左边距", "右边距", "垂直边距"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("placement page missing margin", label)
		}
	}
	captureRedesign(t, tt, "workbench-layout-before-text")
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	if tt.HasText("左边距") || !tt.HasText("字幕字体") {
		t.Fatal("style page navigation did not isolate its controls")
	}
	narrow := settled(t, a.stylePanel, 360, 1000)
	for range 4 {
		narrow.Frame()
	}
	for _, label := range []string{"文字", "外观", "布局", "字幕字体", "字号", "字形"} {
		r, ok := narrow.Find(label)
		if !ok || r.W <= 0 || r.X < 0 || r.X+r.W > 360 {
			t.Fatal("narrow style property clipped", label, r)
		}
	}
	for _, label := range []string{"更新预览", "更多样式"} {
		if tt.HasText(label) {
			t.Fatal("obsolete tab/manual preview", label)
		}
	}
	tt = settled(t, a.view, 1700, 1100)
	for range 4 {
		tt.Frame()
	}
	before := a.previewRevision
	if err := tt.Click("粗体"); err != nil {
		t.Fatal(err)
	}
	if !a.currentStyle.Bold || a.previewRevision <= before || !a.previewPending || a.busy {
		t.Fatal("bold did not queue non-blocking preview")
	}
	before = a.previewRevision
	if err := tt.Click("斜体"); err != nil {
		t.Fatal(err)
	}
	if !a.currentStyle.Italic || a.previewRevision <= before {
		t.Fatal("italic did not queue preview")
	}
}

func TestEveryStyleFieldInvalidatesPreview(t *testing.T) {
	a := withStyleCatalog(t)
	a.observeStyle(time.Now())
	// Reflection intentionally enumerates the production style schema: adding a
	// parameter without automatic invalidation must fail this test.
	value := reflect.ValueOf(&a.currentStyle).Elem()
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		before := a.previewRevision
		switch field.Kind() {
		case reflect.String:
			field.SetString(field.String() + " changed")
		case reflect.Float64:
			field.SetFloat(field.Float() + 1)
		case reflect.Int:
			field.SetInt(field.Int() + 1)
		case reflect.Bool:
			field.SetBool(!field.Bool())
		case reflect.Slice:
			field.Set(reflect.ValueOf([]string{"term"}))
		default:
			t.Fatalf("uncovered style field: %s", value.Type().Field(i).Name)
		}
		a.observeStyle(time.Now())
		if a.previewRevision != before+1 || !a.previewPending || a.busy {
			t.Fatal("not invalidated", value.Type().Field(i).Name)
		}
	}
}
func TestInitialWindowFitsWorkAreaWithoutDoubleScaling(t *testing.T) {
	for _, work := range []mygo.Rectangle{{Width: 3440, Height: 1392}, {Width: 1920, Height: 1040}, {Width: 1280, Height: 680}, {X: -1280, Y: 100, Width: 1280, Height: 720}} {
		got := initialWindowBounds(work)
		if got.X < work.X || got.Y < work.Y || got.X+got.Width > work.X+work.Width || got.Y+got.Height > work.Y+work.Height {
			t.Fatal(work, got)
		}
		if got.Height < work.Height*8/10 {
			t.Fatal("default remains too small", work, got)
		}
		if work.Width >= 1920 && got.Width <= 1280 {
			t.Fatal("large display still uses old default", got)
		}
	}
}
func TestSourceAndTranslationTabsRemainDistinct(t *testing.T) {
	cue := subtitle.Cue{Text: "edited source", OriginalText: "raw source"}
	if cueDisplayText(cue, 0) != "edited source" || cueDisplayText(cue, 1) != "" {
		t.Fatal("untranslated source appeared as translation")
	}
	cue.Translated = true
	cue.TranslationSource = "edited source"
	cue.Text = "译文"
	if cueDisplayText(cue, 0) != "edited source" || cueDisplayText(cue, 1) != "译文" {
		t.Fatal("source overwritten by translation")
	}
}

// Outline and box each show only their own parameters, named after what
// they paint.
func TestAppearanceShowsTheChosenBorderParameters(t *testing.T) {
	a := withStyleCatalog(t)
	a.currentStyle.BorderStyle = 1
	a.styleTab, a.splitY = 1, 35
	tt := settled(t, a.view, 1700, 1100)
	for _, label := range []string{"描边宽度", "描边颜色", "阴影距离", "阴影颜色"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("outline mode lacks", label)
		}
	}
	for _, label := range []string{"背景框边距", "背景不透明度（%）"} {
		if _, ok := tt.Find(label); ok {
			t.Fatal("outline mode shows box parameter", label)
		}
	}
	a.currentStyle.BorderStyle = 3
	publishTestEdit(tt)
	tt.Frame()
	for _, label := range []string{"背景框边距", "背景颜色", "背景不透明度（%）"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("box mode lacks", label)
		}
	}
	for _, label := range []string{"描边宽度", "阴影距离", "描边颜色"} {
		if _, ok := tt.Find(label); ok {
			t.Fatal("box mode shows outline parameter", label)
		}
	}
}

// Saving makes a new preset and leaves SmartSub's presets untouched; only
// the user's own presets can be renamed or deleted.
func TestUserPresetsAreCopies(t *testing.T) {
	a := withStyleCatalog(t)
	builtin := a.styleCatalog.Presets[0]
	a.stylePreset = builtin.ID
	a.currentStyle = builtin.Style
	a.currentStyle.FontSize = 31
	tt := settled(t, a.view, 1700, 1000)
	if err := tt.Click("预设操作"); err != nil {
		t.Fatal(err)
	}
	if err := choosePopup(tt, "保存为新预设"); err != nil {
		t.Fatal(err, popupLabels(tt))
	}
	tt.Frame()
	if a.presetDialog != "save" || !tt.HasText("预设名称") {
		t.Fatal(tt.Texts())
	}
	a.presetName = "访谈"
	publishTestEdit(tt)
	tt.Frame()
	if err := tt.Click("保存预设"); err != nil {
		t.Fatal(err)
	}
	if len(a.settings.UserPresets) != 1 || a.settings.UserPresets[0].Style.FontSize != 31 || a.stylePreset != a.settings.UserPresets[0].ID {
		t.Fatal(a.settings.UserPresets, a.stylePreset)
	}
	if a.styleCatalog.Presets[0].Style.FontSize == 31 {
		t.Fatal("built-in preset changed")
	}
	a.presetDialog, a.presetDialogLayer, a.presetName = "rename", 0, "访谈 · 竖屏"
	publishTestEdit(tt)
	tt.Frame()
	if err := tt.Click("保存名称"); err != nil {
		t.Fatal(err)
	}
	if a.settings.UserPresets[0].Name != "访谈 · 竖屏" || a.presetLabel(a.stylePreset) != "访谈 · 竖屏" {
		t.Fatal(a.settings.UserPresets)
	}
	a.stylePreset = builtin.ID
	publishTestEdit(tt)
	tt.Frame()
	if err := tt.Click("预设操作"); err != nil {
		t.Fatal(err)
	}
	if err := choosePopup(tt, "重命名"); err == nil || a.presetDialog != "" {
		t.Fatal("built-in preset renamable")
	}
	dismissPopup(tt)
	a.stylePreset = a.settings.UserPresets[0].ID
	a.presetDialog, a.presetDialogLayer = "delete", 0
	publishTestEdit(tt)
	tt.Frame()
	if err := tt.Click("删除预设"); err != nil {
		t.Fatal(err)
	}
	if len(a.settings.UserPresets) != 0 || a.currentStyle.FontSize != 31 || a.presetLabel(a.stylePreset) != "自定义" {
		t.Fatal("delete changed the current style or label", a.currentStyle, a.stylePreset)
	}
	prefs, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
	if err != nil || len(prefs.UserPresets) != 0 {
		t.Fatal(prefs, err)
	}
}
