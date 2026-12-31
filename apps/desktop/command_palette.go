package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type commandPaletteState struct {
	open     bool
	query    string
	selected int
	list     rowNavigation
}

type paletteCommand struct {
	ID       string
	Group    string
	Label    string
	Detail   string
	Keywords string
	Icon     string
	Hotkey   string
	Disabled bool
	Run      func()
}

func (a *NativeApp) anyModalOpen() bool {
	return a.palette.open ||
		a.startup.dialogOpen ||
		a.production.cover.open ||
		a.production.runReview.open ||
		a.prompter.open ||
		a.settingsOpen ||
		a.modelOpen ||
		a.modelRecycle != "" ||
		a.routePrompt != nil ||
		a.storage.confirm != "" ||
		a.candidatesOpen ||
		(a.proofreadingImport != nil && a.proofreadingImport.open) ||
		a.exportOpen ||
		a.composeOpen ||
		a.compressOpen ||
		a.missingSaveOpen ||
		(a.retranslation != nil && a.retranslation.open) ||
		a.retranslationNext != nil ||
		a.providerDelete ||
		a.savePromptOpen ||
		a.clearOpen ||
		a.presetDialog != "" ||
		a.insertOpen ||
		a.findReplace.open ||
		a.speakers.open ||
		a.translationReview
}

func (a *NativeApp) openCommandPalette() {
	if a.playerFullscreen || a.composing {
		return
	}
	a.palette.query = ""
	a.palette.selected = 0
	a.palette.list.StopScroll()
	a.palette.open = true
}

func (a *NativeApp) paletteCommands() []paletteCommand {
	hasSnapshot := a.snapshot != nil
	hasMedia := hasSnapshot && a.snapshot.Manifest.MediaPath != ""
	hasCues := hasSnapshot && len(a.snapshot.Document.Cues) > 0
	canExportSubtitles := a.hasSubtitleTracks()
	live := a.showsTranslationProgress()
	activeCues := a.activeDocument().Cues
	hasActiveCues := len(activeCues) > 0
	unsaved := a.trackUnsaved(a.subtitleTab) || a.subtitleTab == 1 && a.trackUnsaved(2)
	manualUnavailable := a.settings.RecognitionMode == recognitionManual && !a.selectedAsrDownloaded()
	canUndo := a.snapshot != nil && (a.snapshot.CanUndo || a.editPending)
	canRedo := a.snapshot != nil && a.snapshot.CanRedo

	disabledReason := func(cond bool, fallback string) string {
		if a.busy {
			return locales.HintBusy()
		}
		if cond {
			return fallback
		}
		return ""
	}
	undoDetail := locales.CommandPaletteGroupEdit()
	if !canUndo {
		undoDetail = locales.HintNothingToUndo()
	}
	redoDetail := locales.CommandPaletteGroupEdit()
	if !canRedo {
		redoDetail = locales.HintNothingToRedo()
	}

	nextAppearance := string(mygo.ThemeDark)
	switch mygo.ThemeSource(a.settings.Appearance) {
	case mygo.ThemeDark:
		nextAppearance = string(mygo.ThemeLight)
	case mygo.ThemeLight:
		nextAppearance = string(mygo.ThemeSystem)
	default:
		nextAppearance = string(mygo.ThemeDark)
	}

	cmds := []paletteCommand{
		// File & Output
		{
			ID: "add-files", Group: locales.CommandPaletteGroupFile(), Label: locales.ActionAddFiles(),
			Detail: disabledReason(false, ""), Keywords: "open import video audio subtitle file 打开 导入 视频 音频 字幕",
			Icon: "folder-open", Hotkey: "mod+o", Disabled: a.workbenchBusy(), Run: a.pickFiles,
		},
		{
			ID: "import-subtitle", Group: locales.CommandPaletteGroupFile(), Label: locales.ListImport(),
			Detail: disabledReason(false, ""), Keywords: "import srt vtt ass subtitle 导入 字幕",
			Icon: "folder-open", Disabled: a.workbenchBusy(), Run: a.pickSubtitle,
		},
		{
			ID: "save", Group: locales.CommandPaletteGroupFile(), Label: locales.ListSave(),
			Detail: disabledReason(!unsaved, ""), Keywords: "save write srt 保存",
			Icon: "save", Hotkey: "mod+s", Disabled: a.workbenchBusy() || live || a.snapshot == nil || !unsaved,
			Run: func() { a.saveTrack(a.subtitleTab, false) },
		},
		{
			ID: "save-as", Group: locales.CommandPaletteGroupFile(), Label: locales.ListSaveAs(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "save as copy 另存为",
			Icon: "file-down", Hotkey: "mod+shift+s", Disabled: a.workbenchBusy() || live || !hasActiveCues || !(a.trackHasContent(a.subtitleTab) || a.proofreading && a.trackHasContent(2)),
			Run: func() { a.saveTrack(a.subtitleTab, true) },
		},
		{
			ID: "export-subtitles", Group: locales.CommandPaletteGroupFile(), Label: locales.MenuExportSubtitles(),
			Detail: disabledReason(!canExportSubtitles, locales.HintNeedsSubtitles()), Keywords: "export srt vtt ass bilingual 导出 字幕",
			Icon: "file-down", Hotkey: "mod+e", Disabled: a.busy || !canExportSubtitles, Run: a.requestExport,
		},
		{
			ID: "compose-video", Group: locales.CommandPaletteGroupFile(), Label: locales.ActionCompose(),
			Detail: disabledReason(!hasMedia, locales.HintNeedsMedia()), Keywords: "compose burn embed mp4 mkv size target mb 合成 压制 视频 按大小 导出",
			Icon: "clapperboard", Disabled: a.composeSlotBusy() || !hasMedia, Run: a.compose,
		},
		{
			ID: "media-tools", Group: locales.CommandPaletteGroupFile(), Label: locales.ActionCompress(),
			Detail: disabledReason(!hasMedia, locales.HintNeedsMedia()), Keywords: "compress extract audio mp4 wav 压缩 音视频 提取",
			Icon: "file-video", Disabled: a.composeSlotBusy() || !hasMedia, Run: func() { a.compressOpen = true },
		},
		{
			ID: "clear-workbench", Group: locales.CommandPaletteGroupFile(), Label: locales.ActionClearWorkbench(),
			Detail: disabledReason(!hasSnapshot, locales.HintNoWorkbench()), Keywords: "clear close reset 清空 关闭",
			Icon: "eraser", Disabled: a.workbenchBusy() || !hasSnapshot, Run: a.requestClear,
		},

		// Workflow
		{
			ID: "one-click", Group: locales.CommandPaletteGroupWorkflow(), Label: a.processingLabel(),
			Detail: disabledReason(!hasMedia, locales.HintNeedsMedia()), Keywords: "recognize translate one click 一键 识别 翻译",
			Icon: "languages", Disabled: a.workbenchBusy() || !hasMedia, Run: a.processMedia,
		},
		{
			ID: "start-recognize", Group: locales.CommandPaletteGroupWorkflow(), Label: locales.WorkflowStartRecognize(),
			Detail: disabledReason(!hasMedia || manualUnavailable, locales.HintNeedsMedia()), Keywords: "asr transcribe speech recognition cohere qwen sherpa cuda 识别 语音 转写",
			Icon: "audio-lines", Disabled: a.workbenchBusy() || !hasMedia || manualUnavailable,
			Run: func() { a.workflowTab, a.recognitionMode = 0, 0; a.recognize() },
		},
		{
			ID: "batch-queue", Group: locales.CommandPaletteGroupWorkflow(), Label: locales.RecognitionFileQueue(),
			Detail: "", Keywords: "batch queue files 批量 队列 识别",
			Icon: "list-checks",
			Run:  func() { a.workflowTab, a.recognitionMode = 0, 1; a.workflowScroll.ScrollTo(0, 0) },
		},
		{
			ID: "translation-queue", Group: locales.CommandPaletteGroupWorkflow(), Label: locales.TranslationQueueTitle(),
			Detail: "", Keywords: "batch queue subtitles translate 批量 队列 翻译 字幕",
			Icon: "list-checks",
			Run:  func() { a.workflowTab, a.translationMode = 1, 1; a.workflowScroll.ScrollTo(0, 0) },
		},
		{
			ID: "hide-fillers", Group: locales.CommandPaletteGroupWorkflow(), Label: locales.SubtitleHideFillers(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "filler um uh remove 口头禅 语气词 嗯 呃 删除",
			Icon: "eraser", Disabled: a.workbenchBusy() || live || !hasActiveCues, Run: a.hideFillers,
		},
		{
			ID: "cover", Group: locales.CommandPaletteGroupWorkflow(), Label: locales.StudioCover(),
			Detail: "", Keywords: "cover thumbnail youtube bilibili xiaohongshu douyin 封面 缩略图 片头 安全区",
			Icon: "palette", Disabled: a.editActionBusy(), Run: func() { a.initProduction(); a.studioPage = 1; a.openCover() },
		},
		{
			ID: "teleprompter", Group: locales.CommandPaletteGroupWorkflow(), Label: locales.PrompterTitle(),
			Detail: "", Keywords: "teleprompter script read prompter 提词器 读稿 写稿",
			Icon: "scroll-text", Run: a.openPrompter,
		},
		{
			ID: "onebot", Group: locales.CommandPaletteGroupWorkflow(), Label: locales.OneBotTitle(),
			Detail: "", Keywords: "onebot ai assistant agent chat edit 助手 智能 对话 修改 编辑",
			Icon: "text-format", Hotkey: "mod+j", Run: a.toggleOneBot,
		},
		{
			ID: "start-translate", Group: locales.CommandPaletteGroupWorkflow(), Label: a.translationActionLabel(),
			Detail: disabledReason(!hasCues, locales.HintNeedsSubtitles()), Keywords: "translate retranslate ai llm 翻译 重译",
			Icon: "languages", Disabled: a.workbenchBusy() || !hasCues,
			Run: func() { a.workflowTab = 1; a.translate() },
		},
		{
			ID: "manage-models", Group: locales.CommandPaletteGroupWorkflow(), Label: locales.WorkflowModels(),
			Detail: "", Keywords: "model download qwen cohere sherpa 模型 下载 管理",
			Icon: "settings", Disabled: a.busy,
			Run: func() { a.settingsOpen, a.settingsTab = true, 1 },
		},

		// Edit & Review
		{
			ID: "undo", Group: locales.CommandPaletteGroupEdit(), Label: locales.EditorUndo(),
			Detail: undoDetail, Keywords: "undo revert 撤销",
			Icon: "undo-2", Hotkey: "mod+z", Disabled: a.workbenchBusy() || a.snapshot == nil || !(a.snapshot.CanUndo || a.editPending),
			Run: func() { a.undo(false) },
		},
		{
			ID: "redo", Group: locales.CommandPaletteGroupEdit(), Label: locales.EditorRedo(),
			Detail: redoDetail, Keywords: "redo 重做",
			Icon: "redo-2", Hotkey: "mod+y", Disabled: a.workbenchBusy() || a.snapshot == nil || !a.snapshot.CanRedo,
			Run: func() { a.undo(true) },
		},
		{
			ID: "focus-search", Group: locales.CommandPaletteGroupEdit(), Label: locales.ListSearch(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "search filter cue 搜索 筛选 字幕",
			Icon: "text-search", Hotkey: "mod+f", Disabled: !hasActiveCues || live,
			Run: func() { a.focusSearch = true },
		},
		{
			ID: "find-replace", Group: locales.CommandPaletteGroupEdit(), Label: locales.FindReplace(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "find replace text 查找 替换",
			Icon: "text-search", Hotkey: "mod+h", Disabled: a.workbenchBusy() || !hasActiveCues || live,
			Run: a.openFindReplace,
		},
		{
			ID: "smart-split", Group: locales.CommandPaletteGroupEdit(), Label: locales.ReadingSplit(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "split long lines readability 智能 拆分 断句 长句",
			Icon: "scissors", Disabled: a.workbenchBusy() || !hasActiveCues || live || a.subtitleSelectionMode(),
			Run: a.smartSplitSubtitles,
		},
		{
			ID: "auto-space", Group: locales.CommandPaletteGroupEdit(), Label: locales.TextAutoSpace(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "space pangu cjk latin format 自动 空格 排版",
			Icon: "text-format", Disabled: a.workbenchBusy() || live || !hasActiveCues,
			Run: a.autoSpaceSubtitles,
		},
		{
			ID: "to-simplified", Group: locales.CommandPaletteGroupEdit(), Label: locales.ChineseToSimplified(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "chinese simplified convert 简繁 简体",
			Icon: "languages", Disabled: a.workbenchBusy() || live || !hasActiveCues,
			Run: func() { a.convertChinese("simplified") },
		},
		{
			ID: "to-traditional", Group: locales.CommandPaletteGroupEdit(), Label: locales.ChineseToTraditional(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "chinese traditional convert 简繁 繁体",
			Icon: "languages", Disabled: a.workbenchBusy() || live || !hasActiveCues,
			Run: func() { a.convertChinese("traditional") },
		},
		{
			ID: "to-full-width", Group: locales.CommandPaletteGroupEdit(), Label: locales.ToFullWidth(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "punctuation full width 全角 标点",
			Icon: "type", Disabled: a.workbenchBusy() || live || !hasActiveCues,
			Run: func() { a.convertPunctuationWidth(subtitle.WidthFull) },
		},
		{
			ID: "to-half-width", Group: locales.CommandPaletteGroupEdit(), Label: locales.ToHalfWidth(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "punctuation half width 半角 标点",
			Icon: "type", Disabled: a.workbenchBusy() || live || !hasActiveCues,
			Run: func() { a.convertPunctuationWidth(subtitle.WidthHalf) },
		},
		{
			ID: "strip-trailing", Group: locales.CommandPaletteGroupEdit(), Label: locales.TextStripTrailing(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "punctuation strip comma 标点 去除 句末",
			Icon: "eraser", Disabled: a.workbenchBusy() || live || !hasActiveCues || a.subtitleSelectionMode(),
			Run: func() { a.cleanListPunctuation(true) },
		},
		{
			ID: "replace-periods", Group: locales.CommandPaletteGroupEdit(), Label: locales.TextReplacePeriods(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "punctuation period space 句号 空格",
			Icon: "text-format", Disabled: a.workbenchBusy() || live || !hasActiveCues || a.subtitleSelectionMode(),
			Run: func() { a.cleanListPunctuation(false) },
		},
		{
			ID: "speakers", Group: locales.CommandPaletteGroupEdit(), Label: locales.SpeakerTitle(),
			Detail: disabledReason(!hasSnapshot, locales.HintNeedsSubtitles()), Keywords: "speaker diarization name 说话人 标注",
			Icon: "audio-lines", Disabled: a.workbenchBusy() || !hasSnapshot, Run: a.openSpeakers,
		},
		{
			ID: "proofreading", Group: locales.CommandPaletteGroupEdit(), Label: locales.ProofreadingEnter(),
			Detail: "", Keywords: "proofreading bilingual edit 校对 模式",
			Icon: "scroll-text", Disabled: a.workbenchBusy() || a.translationLive != nil, Run: a.toggleProofreading,
		},
		{
			ID: "problem-filter", Group: locales.CommandPaletteGroupEdit(), Label: locales.SubtitleIssuesToggle(),
			Detail: "", Keywords: "problems errors warning issues 异常 问题 筛选",
			Icon: "triangle-alert", Disabled: a.subtitleSelectionMode(),
			Run: func() {
				a.problems.filter = !a.problems.filter
				a.query = ""
				if a.problems.filter {
					a.locateSubtitleProblem(1, true)
				}
			},
		},
		{
			ID: "length-guide", Group: locales.CommandPaletteGroupEdit(), Label: locales.SubtitleLengthGuideToggle(),
			Detail: "", Keywords: "ruler guide length wrap 标尺 长度",
			Icon: "ruler", Disabled: !hasActiveCues,
			Run: func() { a.subtitleGuide.visible = !a.subtitleGuide.visible },
		},

		// Playback & Navigation
		{
			ID: "play-pause", Group: locales.CommandPaletteGroupPlayback(), Label: locales.PlayerPlay(),
			Detail: disabledReason(!a.playbackAvailable(), locales.HintNeedsMedia()), Keywords: "play pause toggle 播放 暂停",
			Icon: "play", Hotkey: "space", Disabled: !a.playbackAvailable(), Run: a.togglePlayback,
		},
		{
			ID: "locate-cue", Group: locales.CommandPaletteGroupPlayback(), Label: locales.ListLocate(),
			Detail: disabledReason(!hasActiveCues, locales.HintNeedsSubtitles()), Keywords: "locate follow playhead current 定位 当前 字幕",
			Icon: "locate-fixed", Hotkey: "mod+l", Disabled: !hasActiveCues || a.subtitleSelectionMode(),
			Run: a.locateCurrent,
		},
		{
			ID: "prev-cue", Group: locales.CommandPaletteGroupPlayback(), Label: locales.PlayerPreviousCue(),
			Detail: disabledReason(a.adjacentPlayerCue(-1) < 0, locales.HintNeedsSubtitles()), Keywords: "previous cue subtitle 上一条 字幕",
			Icon: "chevron-left", Hotkey: "alt+up", Disabled: a.adjacentPlayerCue(-1) < 0,
			Run: func() { a.stepPlayerCue(-1) },
		},
		{
			ID: "next-cue", Group: locales.CommandPaletteGroupPlayback(), Label: locales.PlayerNextCue(),
			Detail: disabledReason(a.adjacentPlayerCue(1) < 0, locales.HintNeedsSubtitles()), Keywords: "next cue subtitle 下一条 字幕",
			Icon: "chevron-right", Hotkey: "alt+down", Disabled: a.adjacentPlayerCue(1) < 0,
			Run: func() { a.stepPlayerCue(1) },
		},
		{
			ID: "seek-back", Group: locales.CommandPaletteGroupPlayback(), Label: locales.PlayerBack(),
			Detail: disabledReason(!a.playbackAvailable(), locales.HintNeedsMedia()), Keywords: "rewind back 15s 快退",
			Icon: "rewind", Hotkey: "alt+left", Disabled: !a.playbackAvailable(), Run: func() { a.seekBy(-15) },
		},
		{
			ID: "seek-forward", Group: locales.CommandPaletteGroupPlayback(), Label: locales.PlayerForward(),
			Detail: disabledReason(!a.playbackAvailable(), locales.HintNeedsMedia()), Keywords: "forward 15s 快进",
			Icon: "fast-forward", Hotkey: "alt+right", Disabled: !a.playbackAvailable(), Run: func() { a.seekBy(15) },
		},
		{
			ID: "toggle-mute", Group: locales.CommandPaletteGroupPlayback(), Label: locales.PlayerMute(),
			Detail: disabledReason(!hasMedia, locales.HintNeedsMedia()), Keywords: "mute unmute audio volume 静音 音量",
			Icon: "volume-x", Hotkey: "alt+m", Disabled: !hasMedia, Run: func() { a.toggleMute(time.Now()) },
		},
		{
			ID: "fullscreen", Group: locales.CommandPaletteGroupPlayback(), Label: locales.PlayerFullscreen(),
			Detail: disabledReason(!a.playbackAvailable(), locales.HintNeedsMedia()), Keywords: "fullscreen player preview 全屏",
			Icon: "maximize", Hotkey: "f11", Disabled: !a.playbackAvailable(), Run: func() { a.setPlayerFullscreen(true) },
		},
		{
			ID: "tab-original", Group: locales.CommandPaletteGroupView(), Label: locales.TabOriginal(),
			Detail: "", Keywords: "original track source 原文 轨道",
			Icon: "scroll-text", Disabled: a.proofreading, Run: func() { a.changeSubtitleTab(0) }, Hotkey: "mod+1",
		},
		{
			ID: "tab-translation", Group: locales.CommandPaletteGroupView(), Label: a.translationTrackLabel(),
			Detail: "", Keywords: "translation rebuilt track 译文 轨道",
			Icon: "languages", Disabled: a.proofreading, Run: func() { a.changeSubtitleTab(1) }, Hotkey: "mod+2",
		},

		{ID: "open-soundbox", Group: locales.CommandPaletteGroupView(), Label: locales.StudioSound(), Keywords: "soundbox mirli music sfx studio 音效 音乐", Icon: "music", Run: func() { a.studioPage = soundPage; a.workspaceChanged() }},
		{ID: "open-audiobooks", Group: locales.CommandPaletteGroupView(), Label: locales.SfxBooks(), Keywords: "soundbox audiobooks voice 有声书 配音", Icon: "audio-lines", Run: func() { a.soundDraft().VoiceMode = "books"; a.studioPage = 2; a.workspaceChanged() }},
		// Settings & View
		{
			ID: "settings", Group: locales.CommandPaletteGroupSettings(), Label: locales.ActionSettings(),
			Detail: "", Keywords: "settings preferences general 设置 偏好",
			Icon: "settings", Hotkey: "mod+comma",
			Run: func() { a.reloadTranslationProfiles(); a.settingsOpen = true },
		},
		{
			ID: "settings-recognition", Group: locales.CommandPaletteGroupSettings(), Label: locales.SettingsRecognition(),
			Detail: "CUDA / Cohere / Qwen", Keywords: "cuda cohere transcribe 2.0 gpu vulkan asr recognition settings stem fission vocal separation separate vocals 识别 设置 显卡 人声分离 去混响",
			Icon: "audio-lines",
			Run:  func() { a.settingsOpen, a.settingsTab = true, 1 },
		},
		{
			ID: "settings-routes", Group: locales.CommandPaletteGroupSettings(), Label: locales.SettingsLanguageRoutes(),
			Detail: "", Keywords: "routing language models 语种 路由",
			Icon: "route",
			Run:  func() { a.settingsOpen, a.settingsTab = true, 5 },
		},
		{
			ID: "settings-translation", Group: locales.CommandPaletteGroupSettings(), Label: locales.SettingsTranslation(),
			Detail: "", Keywords: "api openai deepseek provider service model 翻译 服务 模型",
			Icon: "languages",
			Run:  func() { a.reloadTranslationProfiles(); a.settingsOpen, a.settingsTab = true, 2 },
		},
		{
			ID: "settings-mcp", Group: locales.CommandPaletteGroupSettings(), Label: locales.SettingsMcp(),
			Detail: "", Keywords: "mcp claude cursor server config 配置",
			Icon: "server",
			Run:  func() { a.settingsOpen, a.settingsTab = true, 4 },
		},
		{
			ID: "settings-storage", Group: locales.CommandPaletteGroupSettings(), Label: locales.SettingsStorage(),
			Detail: "", Keywords: "storage disk cache cleanup models 存储 清理 空间",
			Icon: "folder-open",
			Run:  func() { a.settingsOpen, a.settingsTab = true, 7; a.refreshStorage() },
		},
		{
			ID: "toggle-style-panel", Group: locales.CommandPaletteGroupView(), Label: locales.StyleTitle(),
			Detail: "", Keywords: "style panel collapse expand 样式 面板 折叠 展开",
			Icon: "sliders-horizontal",
			Run:  func() { a.settings.StylePanelCollapsed = !a.settings.StylePanelCollapsed; a.saveSettings() },
		},
		{
			ID: "toggle-editor-panel", Group: locales.CommandPaletteGroupView(), Label: locales.EditorTitle(),
			Detail: "", Keywords: "editor panel collapse expand 编辑 面板 折叠 展开",
			Icon: "scroll-text",
			Run:  func() { a.settings.EditorPanelCollapsed = !a.settings.EditorPanelCollapsed; a.saveSettings() },
		},
		{
			ID: "cycle-appearance", Group: locales.CommandPaletteGroupView(), Label: locales.SettingsAppearance(),
			Detail: nextAppearance, Keywords: "theme dark light system appearance 深色 浅色 外观 主题",
			Icon: "eye",
			Run: func() {
				a.settings.Appearance = nextAppearance
				mygo.Theme.SetSource(mygo.ThemeSource(nextAppearance))
				a.saveSettings()
			},
		},
	}
	if a.timelineWorkspace() {
		p := &a.production
		chosenIdx, hasChosen := p.edit.Chosen()
		hasChosen = hasChosen && chosenIdx < len(p.clips) && !isCaption(p.clips[chosenIdx]) && !p.isLaneLocked(p.clips[chosenIdx].Track)
		vCount, _ := p.trackCounts()
		hasVideoChosen := hasChosen && p.clips[chosenIdx].Input >= 0 && isVideoLane(p.clips[chosenIdx].Track, vCount)
		n := p.node(p.sequence)
		hasRange := n != nil && n.RangeOut > n.RangeIn
		editCmds := []paletteCommand{
			{
				ID: "cut-split", Group: locales.StudioCut(), Label: locales.StudioSplitAll(),
				Keywords: "split cut razor blade 分割 剪断", Icon: "scissors", Hotkey: "mod+b",
				Disabled: !p.canSplitAny(), Run: func() { p.splitAtPlayhead() },
			},
			{
				ID: "cut-duplicate", Group: locales.StudioCut(), Label: locales.StudioDuplicateClip(),
				Keywords: "duplicate copy clip 复制 片段", Icon: "copy-check", Hotkey: "mod+d",
				Disabled: !hasChosen, Run: func() { p.duplicateClip(chosenIdx) },
			},
			{
				ID: "cut-freeze", Group: locales.StudioCut(), Label: locales.StudioFreeze(),
				Keywords: "freeze frame still 定格 静帧", Icon: "pause", Hotkey: "f",
				Disabled: len(p.clips) == 0, Run: func() { p.freezeAtPlayhead() },
			},
			{
				ID: "cut-dissolve", Group: locales.StudioCut(), Label: locales.StudioToggleDissolve(),
				Keywords: "dissolve transition fade 转场 叠化", Icon: "sliders-horizontal", Hotkey: "d",
				Disabled: !hasVideoChosen, Run: func() { p.toggleDissolve(chosenIdx) },
			},
			{
				ID: "cut-marker", Group: locales.StudioCut(), Label: locales.StudioAddMarker(),
				Keywords: "marker bookmark flag 标记 书签", Icon: "info", Hotkey: "m",
				Disabled: n == nil, Run: func() { p.addMarker(p.playhead) },
			},
			{
				ID: "cut-range-in", Group: locales.StudioCut(), Label: locales.StudioSetIn(),
				Keywords: "in point range start 入点 区间", Icon: "chevron-right", Hotkey: "i",
				Disabled: n == nil, Run: func() { p.setRangeIn(p.playhead) },
			},
			{
				ID: "cut-range-out", Group: locales.StudioCut(), Label: locales.StudioSetOut(),
				Keywords: "out point range end 出点 区间", Icon: "chevron-left", Hotkey: "o",
				Disabled: n == nil, Run: func() { p.setRangeOut(p.playhead) },
			},
			{
				ID: "cut-range-clear", Group: locales.StudioCut(), Label: locales.StudioClearRange(),
				Keywords: "clear range in out 清除 区间", Icon: "eraser", Hotkey: "alt+x",
				Disabled: !hasRange, Run: p.clearRange,
			},
			{
				ID: "cut-snap", Group: locales.StudioCut(), Label: locales.StudioSnap(),
				Keywords: "snap magnetic align 吸附 对齐", Icon: "locate-fixed", Hotkey: "n",
				Run: func() { p.edit.SnapDisabled = !p.edit.SnapDisabled },
			},
			{
				ID: "cut-safe-zones", Group: locales.StudioCut(), Label: locales.StudioSafeZones(),
				Keywords: "safe zones overlay guide tiktok reels shorts 安全区 参考线", Icon: "ruler",
				Run: func() { p.showSafeZones = !p.showSafeZones },
			},
			{
				ID: "cut-prev", Group: locales.StudioCut(), Label: locales.StudioPrevCut(),
				Keywords: "previous cut marker jump 上一 剪辑点", Icon: "chevron-left", Hotkey: "up",
				Disabled: p.program == nil, Run: func() { a.seekProgram(p.jumpBoundary(p.playhead, -1)); p.edit.Reveal(p.playhead) },
			},
			{
				ID: "cut-next", Group: locales.StudioCut(), Label: locales.StudioNextCut(),
				Keywords: "next cut marker jump 下一 剪辑点", Icon: "chevron-right", Hotkey: "down",
				Disabled: p.program == nil, Run: func() { a.seekProgram(p.jumpBoundary(p.playhead, 1)); p.edit.Reveal(p.playhead) },
			},
		}
		cmds = append(editCmds, cmds...)
	}
	return cmds
}

func filterPaletteCommands(commands []paletteCommand, query string) []paletteCommand {
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	var enabled, disabled []paletteCommand
	for _, cmd := range commands {
		if len(tokens) > 0 {
			hay := strings.ToLower(cmd.Label + " " + cmd.Group + " " + cmd.Detail + " " + cmd.Keywords)
			matched := true
			for _, tok := range tokens {
				if !strings.Contains(hay, tok) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}
		if cmd.Disabled {
			disabled = append(disabled, cmd)
		} else {
			enabled = append(enabled, cmd)
		}
	}
	return append(enabled, disabled...)
}

func (a *NativeApp) runPaletteCommand(cmd paletteCommand) {
	if cmd.Disabled || cmd.Run == nil {
		return
	}
	a.palette.open = false
	cmd.Run()
}

func (a *NativeApp) commandPaletteView() {
	c := ui.Current()
	if !a.palette.open {
		return
	}
	look := studioColors()
	t := c.Theme()
	filtered := filterPaletteCommands(a.paletteCommands(), a.palette.query)
	if len(filtered) == 0 {
		a.palette.selected = -1
	} else {
		if a.palette.selected < 0 {
			a.palette.selected = 0
		} else if a.palette.selected >= len(filtered) {
			a.palette.selected = len(filtered) - 1
		}
	}
	step := func(delta int) {
		if len(filtered) == 0 {
			return
		}
		a.palette.selected = (a.palette.selected + delta + len(filtered)) % len(filtered)
		a.palette.list.ScrollTo(a.palette.selected, s.Center)
	}
	run := func() {
		if a.palette.open && a.palette.selected >= 0 && a.palette.selected < len(filtered) {
			a.runPaletteCommand(filtered[a.palette.selected])
		}
	}
	fixedDialog(&a.palette.open, locales.CommandPaletteTitle(), 580, 460, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(em(16), em(formInset)), s.Gap(em(12))).Children(func() {
			search := lobeSearchField(&a.palette.query, func() {
				a.palette.selected = 0
				a.palette.list.StopScroll()
			}).AutoFocus().Placeholder(locales.CommandPalettePlaceholder()).Label(locales.CommandPalettePlaceholder())
			search.OnShortcut(0, ui.KeyDown, viewAction(func() { step(1) })).OnShortcut(0, ui.KeyUp, viewAction(func() { step(-1) })).OnShortcut(0, ui.KeyEnter, viewAction(run))
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Background(look.well), s.Radius(em(8)), s.Padding(em(4)), s.Overflow(s.Clip)).Children(func() {
				if len(filtered) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(em(12)), s.Padding(em(16))).Children(func() {
						ui.Icon(icons["text-search"]).Style(s.Width(em(28)), s.Height(em(28)), s.TextColor(s.Palette.TextMuted))
						muted(locales.CommandPaletteEmpty()).Style(s.TextAlign(s.Center))
						lobeButton(locales.ActionClearSearch()).OnClick(viewAction(func() {
							a.palette.query = ""
							a.palette.selected = 0
						}))
					})
					return
				}

				a.palette.list.Label = func(i int) string { return filtered[i].Label }
				a.palette.list.list(len(filtered), func(i int) {
					cmd := filtered[i]
					selected := i == a.palette.selected
					row := ui.ButtonBase().Key(cmd.ID).Label(cmd.Label).Disabled(cmd.Disabled).
						Style(s.Width(s.Fill), s.Padding(em(8), em(10)), s.Gap(em(10)), s.Radius(em(6)), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer))
					switch {
					case selected:
						row.Style(s.Background(look.rowSelected))
					default:
						row.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
						row.Style(s.Background(s.Transparent))
					}
					row.Children(func() {
						glyph := cmd.Icon
						if glyph == "" {
							glyph = "sliders-horizontal"
						}
						ic := icon(glyph).Style(s.NoShrink(true))
						if cmd.Disabled {
							ic.Style(s.TextColor(s.Palette.TextMuted))
						} else if selected {
							ic.Style(s.TextColor(navigationInk(t)))
						} else {
							ic.Style(s.TextColor(s.Palette.TextMuted))
						}
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(2))).Children(func() {
							title := ui.Text(cmd.Label).Style(s.SingleLine(true), s.FontWeight(500))
							if cmd.Disabled {
								title.Style(s.TextColor(s.Palette.TextMuted))
							}
							meta := cmd.Group
							if cmd.Disabled && cmd.Detail != "" {
								meta = cmd.Detail
							} else if cmd.Detail != "" {
								meta = cmd.Group + " · " + cmd.Detail
							}
							muted(meta).Style(s.FontSize(em(captionSize)), s.SingleLine(true))
						})
						if cmd.Hotkey != "" {
							ui.Text(formatPaletteHotkey(cmd.Hotkey)).Style(s.Font(monoFont), s.FontSize(em(12)), s.TextColor(s.Palette.TextMuted.Alpha(0.75)), s.NoWrap(true), s.NoShrink(true))
						}
					}).OnClick(viewAction(func() { a.runPaletteCommand(cmd) }))
				}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, scrollbarLane(), 0, 0)).Label(locales.CommandPaletteTitle())
			})
			ui.Row().Style(s.Gap(em(16)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				muted("↑↓ "+locales.CommandPaletteNavigateHint()).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted.Alpha(0.8)))
				muted("Enter "+locales.CommandPaletteRunHint()).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted.Alpha(0.8)))
				muted("Esc "+locales.CommandPaletteCloseHint()).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted.Alpha(0.8)))
			})
		})
	}, nil)

}

func formatPaletteHotkey(spec string) string {
	parts := strings.Split(spec, "+")
	for i, part := range parts {
		if len(part) == 0 {
			continue
		}
		switch strings.ToLower(part) {
		case "mod":
			parts[i] = "Ctrl"
		case "shift":
			parts[i] = "Shift"
		case "alt":
			parts[i] = "Alt"
		default:
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, "+")
}
