package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// testLocale is the language the package's messages are said in. Tests pin
// it, as the app's own choice follows the system they run on.
var testLocale = "zh-Hans"

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "cohere-probe" {
		if err := runCohereProbe(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) >= 2 && os.Args[1] == "cohere" {
		if err := runCohere(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	// The test binary is also the punctuation child, as OneSub.exe is.
	if len(os.Args) >= 2 && os.Args[1] == punctuateArgument {
		if err := runPunctuate(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if err := registerFonts(""); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	i18n.SetLocaleFunc(func() string { return testLocale })
	if len(os.Args) == 3 && os.Args[1] == modelRecycleTestArgument {
		if err := runModelRecycleTestChild(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	code := m.Run()
	if studioMedia.dir != "" {
		os.RemoveAll(studioMedia.dir)
	}
	os.Exit(code)
}

// inLocale runs fn with the messages in another language.
func inLocale(t *testing.T, tag string, fn func()) {
	t.Helper()
	previous := testLocale
	testLocale = tag
	defer func() { testLocale = previous }()
	fn()
}

// settled drains ordinary native focus/input invalidations for interaction
// tests. First-frame layout tests must use FrameOnce instead of this helper.
func settled(t *testing.T, view func(), width, height int) *ui.Tester {
	tt := newViewTester(t, view, float32(width), float32(height))
	tt.Frame()
	tt.Frame()
	return tt
}

// Tests that mutate plain application fields directly publish the same
// revision as a window update. User actions still go through native events.
var testViews = map[*ui.Tester]*viewState{}

func newViewTester(t testing.TB, view func(), width, height float32) *ui.Tester {
	state := &viewState{}
	tt := ui.NewTester(func() { state.mount(view) }, width, height)
	testViews[tt] = state
	t.Cleanup(func() { delete(testViews, tt); tt.Close() })
	return tt
}

func publishTestEdit(tt *ui.Tester) {
	testViews[tt].revision.Update(func(v uint64) uint64 { return v + 1 })
}

// Popover menus are painted inside the window. Use the accessible items
// and actual hit targets rather than the system menu's test backend.
func popupRows(tt *ui.Tester) []ui.AccessInfo {
	var rows []ui.AccessInfo
	for _, n := range tt.AccessAll() {
		switch n.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			rows = append(rows, n)
		}
	}
	return rows
}
func popupLabels(tt *ui.Tester) []string {
	if menu := tt.Menu(); menu != nil {
		return menu
	}
	var out []string
	for _, n := range popupRows(tt) {
		out = append(out, n.Name)
	}
	return out
}
func choosePopup(tt *ui.Tester, label string) error {
	if tt.Menu() != nil {
		return tt.ChooseMenuItem(label)
	}
	for _, n := range popupRows(tt) {
		if n.Name != label {
			continue
		}
		if n.Disabled {
			return fmt.Errorf("menu item %q is disabled", label)
		}
		r := n.Bounds
		if n.Offscreen {
			// Long native menus scroll within the space above or below the trigger.
			for _, panel := range tt.AccessAll() {
				if panel.ID == n.ParentID {
					p := panel.Bounds
					center := ui.Point{X: p.X + p.W/2, Y: p.Y + p.H/2}
					tt.Scroll(center, 0, n.UnclippedBounds.Y-center.Y)
					break
				}
			}
			for _, row := range popupRows(tt) {
				if row.ID == n.ID {
					r = row.Bounds
					break
				}
			}
		}
		if r.W <= 0 || r.H <= 0 {
			return fmt.Errorf("menu item %q is clipped", label)
		}
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		return nil
	}
	return fmt.Errorf("no menu item %q among %v", label, popupLabels(tt))
}
func dismissPopup(tt *ui.Tester) {
	if tt.Menu() != nil {
		tt.CloseMenu()
		return
	}
	if len(popupRows(tt)) > 0 {
		tt.Key(0, ui.KeyEscape)
	}
}

func nativeForTest(t *testing.T) *NativeApp {
	t.Helper()
	entries, err := iconFiles.ReadDir("icons")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := iconFiles.ReadFile("icons/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		icons[strings.TrimSuffix(e.Name(), ".svg")] = ui.MustParseSVG(data)
	}
	prefs := settings.Default()
	a := &NativeApp{dataRoot: t.TempDir(), settings: prefs, splitX: float32(prefs.PlayerWidth), splitY: float32(prefs.TopHeight), editorSplit: float32(prefs.EditorWidth), subtitleSplit: float32(prefs.SubtitleHeight), selected: -1, paused: true, activeCue: -1, locateCue: -1, modelStates: map[string]string{}, exportFormat: "srt"}
	// General UI tests use a populated availability snapshot, as a configured
	// workbench does. Discovery tests clear it and exercise real local files.
	for _, model := range models.Catalog() {
		if model.Kind == "asr" {
			a.downloadedAsr = append(a.downloadedAsr, option{model.ID, model.Label})
		}
	}
	return a
}

// storeApp opens a real project store with the given cues as the workbench.
func storeApp(t *testing.T, cues ...subtitle.Cue) *NativeApp {
	t.Helper()
	a := nativeForTest(t)
	s, err := project.Create(filepath.Join(t.TempDir(), "edit.onesub"), "", "", subtitle.Document{Format: "srt", Cues: cues})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	state, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a.store = s
	a.selected = 0
	a.setSnapshot(state)
	a.markSaved(0, "original.srt")
	a.markSaved(1, "")
	a.loadDraft()
	return a
}

func TestNativeWorkbenchUsesDirectActionsAndSettings(t *testing.T) {
	a := nativeForTest(t)
	tt := settled(t, a.view, 1280, 800)
	for _, label := range []string{"添加文件", "清空工作台", "识别与翻译", "开始识别字幕", "合成视频", "设置"} {
		if !tt.HasText(label) {
			t.Fatal("missing action", label)
		}
	}
	for _, label := range []string{"准备", "从视频或字幕开始", "创建工程并开始", "打开工程"} {
		if tt.HasText(label) {
			t.Fatal("unexpected preparation flow", label)
		}
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen || !tt.HasText("关闭窗口") || !tt.HasText("最小化到托盘") || !tt.HasText("语言") || !tt.HasText("跟随系统") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click(locales.SettingsRecognition()); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("语音识别") || !tt.HasText("时间轴对齐") || !tt.HasText("热词召回") || !tt.HasText("人声分离") {
		t.Fatal(tt.Texts())
	}
}

// Recognition and translation are a panel beside the style, each a tab that
// ends in the button starting it; the list's tabs stay centred.
func TestActionsMovedBesideTheirContent(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "c1", Text: "原句", OriginalText: "原句", StartMs: 0, EndMs: 1000})
	tt := settled(t, a.view, 1600, 1000)
	style, _ := tt.Find("字幕样式")
	panel, ok := tt.Find("识别与翻译")
	if !ok || panel.X <= style.X || panel.Y > style.Y+20 {
		t.Fatal("recognition and translation not right of the style", style, panel)
	}
	// Smart routing is the default; it asks for no model or language.
	if !tt.HasText("开始识别字幕") || !tt.HasText("智能路由") || tt.HasText("源语言") || !tt.HasText("解码设置") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("AI 翻译"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("开始翻译字幕") || !tt.HasText("目标语言") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("开始翻译字幕"); err != nil {
		t.Fatal(err)
	}
	// No service yet: the button opens its settings.
	if !a.settingsOpen || a.settingsTab != 2 {
		t.Fatal("translation without a service did not open its settings")
	}
	a.settingsOpen = false
	list, _ := tt.Find(locales.A11ySubtitleTabs())
	source, _ := tt.Find("原始字幕")
	translation, _ := tt.Find("优化字幕")
	panelCentre := list.X + list.W/2
	tabsCentre := (source.X + translation.X + translation.W) / 2
	if d := tabsCentre - panelCentre; d > 30 || d < -30 {
		t.Fatal("tabs not centred", tabsCentre, panelCentre)
	}
}

func TestEditingIsLiveAndCommitsAfterAPause(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "c1", Text: "原文", OriginalText: "原文", StartMs: 0, EndMs: 1000}, subtitle.Cue{ID: "c2", Text: "第二句", OriginalText: "第二句", StartMs: 1000, EndMs: 2000})
	tt := settled(t, a.view, 1400, 900)
	for _, label := range []string{"字幕文字", "锁定文字", "播放当前句", "第 1 条"} {
		if label != "字幕文字" && tt.HasText(label) {
			t.Fatal("removed control still shown", label)
		}
	}
	if !tt.HasText("# 1") || !tt.HasText("#") || tt.HasText("序号\n") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("字幕文字"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("中文修改")
	if !tt.HasText("中文修改") || !a.editPending || !tt.HasText("未保存") {
		t.Fatal("draft not shown live", tt.Texts())
	}
	save, _ := tt.Find("保存")
	unsaved, found := tt.Find("未保存")
	if !found || unsaved.X < save.X || unsaved.Y < save.Y || unsaved.X+unsaved.W > save.X+save.W || unsaved.Y+unsaved.H > save.Y+save.H {
		t.Fatal("unsaved status occupies space outside the save action", save, unsaved)
	}
	before, _ := a.store.Snapshot()
	if before.Revision != 0 {
		t.Fatal("committed before the pause")
	}
	tt.Advance(time.Second)
	tt.Frame()
	saved, err := a.store.Snapshot()
	if err != nil || saved.Document.Cues[0].Text != "中文修改" || saved.Document.Cues[0].TextLocked || saved.Revision != 1 {
		t.Fatal(saved.Document.Cues[0], err)
	}
	a.undo(false)
	if a.snapshot.Document.Cues[0].Text != "原文" || a.trackUnsaved(0) {
		t.Fatal("undo did not return to the saved file state", a.snapshot.Document.Cues[0])
	}
	a.undo(true)
	if a.snapshot.Document.Cues[0].Text != "中文修改" || !a.trackUnsaved(0) {
		t.Fatal("redo lost the edit")
	}
}

// Leaving a cue commits the draft; an invalid draft is restored instead.
func TestLeavingCueCommitsOrRestores(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Text: "原文", OriginalText: "原文", StartMs: 100, EndMs: 2000}, subtitle.Cue{ID: "b", Text: "第二句", StartMs: 2000, EndMs: 3000})
	a.draft = "修改"
	a.changed(time.Now())
	a.selectSubtitle(1, "none")
	if a.selected != 1 || a.snapshot.Document.Cues[0].Text != "修改" || a.savePromptOpen {
		t.Fatal("switching cues did not commit", a.snapshot.Document.Cues[0])
	}
	a.draft = ""
	a.changed(time.Now())
	a.selectSubtitle(0, "none")
	if a.selected != 0 || a.snapshot.Document.Cues[1].Text != "第二句" || a.errorText == "" {
		t.Fatal("empty draft was not restored", a.snapshot.Document.Cues[1], a.errorText)
	}
}

// Playback follows the cue at the playhead, but a hand scroll keeps the
// viewport where the reader left it until the locate button is pressed.
func TestPlaybackKeepsManualScrollUntilLocate(t *testing.T) {
	a := storeApp(t, navigationCues(160)...)
	a.mediaPath = "http://127.0.0.1/fixture"
	tt := settled(t, a.view, 1400, 900)
	centered := func(row int) bool {
		first, last := a.list.Visible()
		return first < row && row < last && row-first >= (last-first)/2-2 && last-row >= (last-first)/2-2
	}
	a.paused, a.position = false, 80.2
	tt.Frame()
	tt.Advance(time.Second)
	if a.selected != 80 || !centered(80) {
		t.Fatal("initial playback locate failed", a.selected)
	}
	list, _ := tt.Find("字幕列表")
	tt.Scroll(ui.Point{X: list.X + list.W/2, Y: list.Y + list.H/2}, 0, -600)
	tt.Advance(time.Second)
	// The wheel moved the list away from the playhead's cue; the follow
	// must not pull it back while the reader browses.
	first, last := a.list.Visible()
	if a.selected != 80 && !centered(80) {
		t.Fatal("manual scrolling lost the cue at the playhead", a.selected)
	}
	if a.selected == 80 && centered(80) {
		t.Fatal("manual scrolling did not move the list away from the playhead", first, last)
	}
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	a.position = 81.2
	publishTestEdit(tt)
	tt.Frame()
	tt.Advance(time.Second)
	// The cue at the playhead is still chosen, and the list stayed put.
	if a.selected != 81 {
		t.Fatal("browsing stopped the cue at the playhead from being chosen", a.selected)
	}
	tt.Type("Subtitle")
	if a.query != "Subtitle" {
		t.Fatal("following stole focus from the search input", a.query)
	}
	// Waiting past the old timeout must never take the viewport back.
	tt.Advance(time.Minute)
	tt.Frame()
	tt.Advance(time.Second)
	if a.selected != 81 {
		t.Fatal("playback stopped choosing its current cue", a.selected)
	}
	if afterFirst, afterLast := a.list.Visible(); afterFirst != first || afterLast != last {
		t.Fatal("waiting moved the manually scrolled viewport", first, last, afterFirst, afterLast)
	}
	// Track changes and explicit playback actions must not release a scroll
	// hold. They may locate their requested cue, but cannot restart following.
	a.changeSubtitleTab(0)
	a.selectSubtitle(81, "seek-pause")
	a.paused, a.position = false, 90.2
	publishTestEdit(tt)
	tt.Advance(time.Minute)
	if afterFirst, afterLast := a.list.Visible(); afterFirst != first || afterLast != last {
		t.Fatal("another action resumed scrolling without locate", first, last, afterFirst, afterLast)
	}
	// The locate button takes the viewport back and restores later following.
	if err := tt.Click(locales.ListLocate()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	if !centered(a.selected) {
		t.Fatal("the locate button did not center the cue at the playhead", a.selected)
	}
	a.position = 110.2
	publishTestEdit(tt)
	tt.Frame()
	tt.Advance(time.Second)
	if a.selected != 110 || !centered(110) {
		t.Fatal("locate did not restore following for later cues", a.selected)
	}
	a.paused = true
	if err := tt.Click("返回顶部"); err != nil {
		t.Fatal(err)
	}
	a.position = 85.2
	publishTestEdit(tt)
	tt.Frame()
	tt.Advance(time.Second)
	if first, _ := a.list.Visible(); first != 0 {
		t.Fatal("a paused video moved the viewport", first)
	}
}

// Manual browsing on either track also stays put when playback starts after
// the scroll. Current-cue selection keeps updating independently of scrolling.
func TestManualScrollHoldOnBothSubtitleTracks(t *testing.T) {
	for _, track := range []int{0, 1} {
		for _, paused := range []bool{false, true} {
			t.Run(fmt.Sprintf("track=%d/paused=%t", track, paused), func(t *testing.T) {
				cues := navigationCues(160)
				for i := range cues {
					cues[i].Translated, cues[i].TranslationSource = true, cues[i].Text
				}
				a := storeApp(t, cues...)
				a.subtitleTab, a.position, a.paused = track, 80.2, false
				tt := settled(t, a.subtitlesView, 900, 500)
				tt.Advance(time.Second)
				a.paused = paused
				list, _ := tt.Find("字幕列表")
				tt.Scroll(ui.Point{X: list.X + list.W/2, Y: list.Y + list.H/2}, 0, -600)
				tt.Advance(time.Second)
				first, last := a.list.Visible()
				if first <= 80 && last >= 80 {
					t.Fatal("scroll did not leave the current cue", first, last)
				}
				a.paused, a.position = false, 110.2
				publishTestEdit(tt)
				tt.Frame()
				tt.Advance(time.Minute)
				if afterFirst, afterLast := a.list.Visible(); afterFirst != first || afterLast != last || a.selected != 110 {
					t.Fatal("playback moved the manual viewport or lost current selection", first, last, afterFirst, afterLast, a.selected)
				}
				if err := tt.Click(locales.ListLocate()); err != nil {
					t.Fatal(err)
				}
				tt.Advance(time.Second)
				if first, last = a.list.Visible(); first >= 110 || last <= 110 {
					t.Fatal("locate did not show the current cue", first, last)
				}
			})
		}
	}
}

// The locate button finds the cue at the playhead while paused too, and the
// cue before the playhead between cues.
func TestLocateFindsTheCueAtThePlayhead(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Text: "一", StartMs: 0, EndMs: 1000}, subtitle.Cue{ID: "b", Text: "二", StartMs: 2000, EndMs: 3000}, subtitle.Cue{ID: "c", Text: "三", StartMs: 4000, EndMs: 5000})
	tt := settled(t, a.view, 1400, 900)
	a.position = 3.5
	tt.Frame()
	if err := tt.Click(locales.ListLocate()); err != nil {
		t.Fatal(err)
	}
	if a.selected != 1 {
		t.Fatal("chose", a.selected)
	}
}

// Multi-line subtitles are shown whole: their rows grow to the text.
func TestListRowsGrowForEveryLine(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "one", Text: "单行", StartMs: 0, EndMs: 1000}, subtitle.Cue{ID: "two", Text: "第一行\n第二行也完整显示", StartMs: 1000, EndMs: 2000})
	tt := settled(t, a.view, 1400, 900)
	first, ok1 := tt.Find("单行")
	second, ok2 := tt.Find("第一行\n第二行也完整显示")
	if !ok1 || !ok2 || second.H < first.H*1.6 {
		t.Fatal("second line clipped", first, second, tt.Texts())
	}
}

func TestEnglishInterface(t *testing.T) {
	inLocale(t, "en", func() {
		a := storeApp(t, subtitle.Cue{ID: "c1", Text: "Hello", OriginalText: "Hello", StartMs: 0, EndMs: 1000})
		tt := settled(t, a.view, 1400, 900)
		for _, label := range []string{"Add files", "Clear workbench", "Export subtitles", "Transcribe & translate", "Transcribe subtitles", "Export video", "Original subtitles", "Optimized subtitles", "Subtitle editor", "# 1", "Save as", "Subtitle style"} {
			if !tt.HasText(label) {
				t.Fatal("missing English text", label, tt.Texts())
			}
		}
		for _, text := range tt.Texts() {
			for _, r := range text {
				if r >= 0x4e00 && r <= 0x9fff && text != "Hello" {
					t.Fatal("Chinese text in the English interface", text)
				}
			}
		}
	})
}
