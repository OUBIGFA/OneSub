// Package settings persists user choices separately from projects and secrets.
package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/videoencoding"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// OneBotAssistant describes a local role. It never changes tool access.
type OneBotAssistant struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prompt string `json:"prompt"`
}

// UserPreset is a named copy of a style the user saved. Built-in SmartSub
// presets are never changed; editing starts from a copy.
type UserPreset struct {
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Style styles.Style `json:"style"`
}

// PendingProcessing records completed pipeline steps, not model secrets or
// generated media. It lets an interrupted recognition/translation reopen safely.
type PendingProcessing struct {
	ProjectPath string    `json:"projectPath"`
	Stage       string    `json:"stage"` // recognize, save-recognition, translate
	Translate   bool      `json:"translate"`
	SavedHash   [3]string `json:"savedHash"`
	SavedPath   [3]string `json:"savedPath"`
}

type Settings struct {
	// RecentProjects are projects saved or opened outside the data folder,
	// newest first, for the project menu.
	RecentProjects []string `json:"recentProjects,omitempty"`
	Diarize        bool     `json:"diarize"`
	SpeakerCount   float64  `json:"speakerCount"`
	ShowSpeakers   bool     `json:"showSpeakers"`
	Version        int      `json:"version"`
	UILanguage     string   `json:"uiLanguage"` // "" follows the system
	Appearance     string   `json:"appearance"` // "dark", "light" or "system"
	CloseToTray    bool     `json:"closeToTray"`
	// AutoUpdate defaults on for new and older settings. An explicit false
	// survives loading; updates never replace the user's data directory.
	AutoUpdate   bool              `json:"autoUpdate"`
	NetworkProxy ProxySettings     `json:"networkProxy"`
	ModelPaths   map[string]string `json:"modelPaths"`
	AsrModel     string            `json:"asrModel"`
	Aligner      string            `json:"aligner"`
	Backend      string            `json:"backend"`
	// Cohere keeps native timestamps unless the user explicitly requests CTC
	// realignment. Separate options never reinterpret the OneSub preferences.
	CohereMode          string `json:"cohereMode"`
	CohereBackend       string `json:"cohereBackend"`
	CohereRealign       bool   `json:"cohereRealign"`
	CohereCUDAFolder    string `json:"cohereCUDAFolder,omitempty"`
	CohereCUDASelection string `json:"cohereCUDASelection,omitempty"`
	// CohereSettingsExpanded stores an explicit user fold/unfold choice
	// (nil = automatic: collapsed by default, auto-expands once when Cohere
	// is selected and requires configuration to run).
	CohereSettingsExpanded     *bool `json:"cohereSettingsExpanded,omitempty"`
	CohereSettingsAutoExpanded bool  `json:"cohereSettingsAutoExpanded,omitempty"`
	// RecognitionMode is "route": detect the language and use the model
	// LanguageModels names for its group (or the group's default model); or
	// "manual": AsrModel with Language, which is "auto" only for a model
	// that detects the language itself.
	RecognitionMode string            `json:"recognitionMode"`
	Language        string            `json:"language"`
	LanguageModels  map[string]string `json:"languageModels"`
	// ManualLanguages remembers the source-language choice per ASR model.
	// A detecting model defaults to auto once; later explicit choices survive
	// switching models or recognition modes.
	ManualLanguages    map[string]string `json:"manualLanguages,omitempty"`
	ChunkSeconds       float64           `json:"chunkSeconds"`
	MaxTokens          float64           `json:"maxTokens"`
	VocalSeparation    bool              `json:"vocalSeparation"`
	VocalModel         string            `json:"vocalModel"`
	StemModel          string            `json:"stemModel"`
	StemOutput         string            `json:"stemOutput"`
	StemDevice         string            `json:"stemDevice"`
	StemQuality        string            `json:"stemQuality"`
	StemDereverb       bool              `json:"stemDereverb"`
	Hotwords           string            `json:"hotwords"`
	ProviderAPI        string            `json:"providerApi"` // translator.APIChatCompletions or APIResponses
	ProviderURL        string            `json:"providerUrl"`
	ProviderModel      string            `json:"providerModel"`
	ActiveProvider     string            `json:"activeProvider,omitempty"`
	Providers          []Provider        `json:"providers,omitempty"`
	TargetLanguage     string            `json:"targetLanguage"`
	Glossary           string            `json:"glossary"`
	Domain3D           bool              `json:"domain3D"`
	TranslationProfile string            `json:"translationProfile"`
	OptimizeTimeline   bool              `json:"optimizeTimeline"`
	// SplitRebuild sends the sense-group rebuild to RebuildProvider's
	// RebuildModel; the translation keeps the active provider and model.
	SplitRebuild           bool                   `json:"splitRebuild,omitempty"`
	RebuildProvider        string                 `json:"rebuildProvider,omitempty"`
	RebuildModel           string                 `json:"rebuildModel,omitempty"`
	MaxRequests            float64                `json:"maxRequests"`
	TranslationConcurrency int                    `json:"translationConcurrency"`
	TranslationBatchSize   int                    `json:"translationBatchSize"`
	RecognitionFormat      string                 `json:"recognitionFormat"`
	RecognitionDir         string                 `json:"recognitionDir"` // empty: beside the media
	TranslationDir         string                 `json:"translationDir"` // empty: beside the subtitle or the media
	TranslationRecovery    string                 `json:"translationRecovery,omitempty"`
	Processing             *PendingProcessing     `json:"processing,omitempty"`
	ComposeAskPath         bool                   `json:"composeAskPath"` // prompt for each export when true
	OutputDir              string                 `json:"outputDir"`      // empty: source video directory
	LastStyle              *styles.Style          `json:"lastStyle,omitempty"`
	StylePreset            string                 `json:"stylePreset,omitempty"` // preset ID
	UserPresets            []UserPreset           `json:"userPresets,omitempty"`
	SubtitleOutput         subtitle.OutputOptions `json:"subtitleOutput"`
	SecondaryStyle         *styles.Style          `json:"secondaryStyle,omitempty"`
	SecondaryPreset        string                 `json:"secondaryPreset,omitempty"`
	ComposeMode            string                 `json:"composeMode"`
	ComposeQuality         string                 `json:"composeQuality"`
	ComposeH264Quality     string                 `json:"composeH264Quality"`
	ComposeEncoder         string                 `json:"composeEncoder"`
	ComposeResolution      string                 `json:"composeResolution,omitempty"`
	ComposeBySize          bool                   `json:"composeBySize,omitempty"`
	ComposeRangeOnly       bool                   `json:"composeRangeOnly,omitempty"`
	CompressionFormat      string                 `json:"compressionFormat"`
	CompressionQuality     string                 `json:"compressionQuality"`
	CompressionH264Quality string                 `json:"compressionH264Quality"`
	CompressionEncoder     string                 `json:"compressionEncoder"`
	MediaProcessMode       string                 `json:"mediaProcessMode"` // compress, audio or stems
	AudioFormat            string                 `json:"audioFormat"`
	SizeExport             SizeExportPreferences  `json:"sizeExport"`
	Volume                 float64                `json:"volume"` // percent
	Muted                  bool                   `json:"muted"`
	SingleClickAction      string                 `json:"singleClickAction"`
	DoubleClickAction      string                 `json:"doubleClickAction"`
	FollowPlayback         bool                   `json:"followPlayback"`
	// Percentages: PlayerWidth divides the left column from the other two;
	// EditorWidth divides their remaining room. TopHeight is the player's
	// vertical share; SubtitleHeight independently divides the middle column.
	PlayerWidth    float64 `json:"playerWidth"`
	TopHeight      float64 `json:"topHeight"`
	EditorWidth    float64 `json:"editorWidth"`
	SubtitleHeight float64 `json:"subtitleHeight"`
	// ModelListHeight is the translation model list's height the user
	// dragged, in DIPs; 0 fills the settings page.
	ModelListHeight float64 `json:"modelListHeight,omitempty"`
	// ProgramPreview is the timeline monitor's resolution: "" (auto, the
	// full frame up to 1080p), "full", "half" or "quarter".
	ProgramPreview string `json:"programPreview,omitempty"`
	// MonitorSplit is the source viewer's share of the split monitor's
	// width; 0 halves it.
	MonitorSplit  float64 `json:"monitorSplit,omitempty"`
	WaveExpanded  bool    `json:"waveExpanded,omitempty"`
	StudioBinView int     `json:"studioBinView,omitempty"`
	StudioBinZoom float64 `json:"studioBinZoom,omitempty"`
	StudioBinSort string  `json:"studioBinSort,omitempty"`
	StudioBinDesc bool    `json:"studioBinDesc,omitempty"`
	StudioPanes   [4]struct {
		Left   float32 `json:"left"`
		Right  float32 `json:"right"`
		Bottom float32 `json:"bottom"`
	} `json:"studioPanes"`
	// StyleContentWidth is the content/preset share inside the style panel.
	StyleContentWidth float64 `json:"styleContentWidth"`
	// Folded inspectors retain their expanded split percentages above.
	StylePanelCollapsed  bool `json:"stylePanelCollapsed"`
	EditorPanelCollapsed bool `json:"editorPanelCollapsed"`
	// Local text cleanup shared by recognition and AI translation output.
	// Turning an option off leaves that output's punctuation as it was.
	StripPunctuation bool   `json:"stripPunctuation"`
	KeepPunctuation  string `json:"keepPunctuation"`
	ReplacePeriods   bool   `json:"replacePeriods"`
	AutoSpacing      bool   `json:"autoSpacing"`
	// UnifyPunctuationWidth converts punctuation to PunctuationWidth,
	// subtitle.WidthFull or subtitle.WidthHalf.
	UnifyPunctuationWidth bool   `json:"unifyPunctuationWidth"`
	PunctuationWidth      string `json:"punctuationWidth"`
	// CorrectRecognition sends finished recognition text to CorrectionModel
	// of CorrectionProvider to correct recognition errors; timing never changes.
	// CorrectionPrompt appends user rules (names, terms, homophones) to the
	// built-in proofreading prompt. CorrectionPromptHeight keeps manual DIP height.
	CorrectRecognition     bool    `json:"correctRecognition,omitempty"`
	CorrectionProvider     string  `json:"correctionProvider,omitempty"`
	CorrectionModel        string  `json:"correctionModel,omitempty"`
	CorrectionPrompt       string  `json:"correctionPrompt,omitempty"`
	CorrectionPromptHeight float64 `json:"correctionPromptHeight,omitempty"`
	// BatchSources are the media files waiting in the recognition queue.
	// The queue survives a restart, so a long list of files is not lost.
	BatchSources []string `json:"batchSources,omitempty"`
	// BatchResults keeps each started queue item's outcome by source path,
	// so a restart shows finished, failed and stopped files as they were.
	BatchResults map[string]QueueResult `json:"batchResults,omitempty"`
	// TranslationBatchSources and TranslationBatchResults are the subtitle
	// files of the AI translation queue and their outcomes.
	TranslationBatchSources []string               `json:"translationBatchSources,omitempty"`
	TranslationBatchResults map[string]QueueResult `json:"translationBatchResults,omitempty"`
	// ImageProvider and ImageModel draw cover backgrounds, with the image
	// protocol of that provider (Provider.ImageAPI).
	ImageProvider string `json:"imageProvider,omitempty"`
	ImageModel    string `json:"imageModel,omitempty"`
	// OneBot uses OneBotModel of OneBotProvider; an empty provider follows
	// the translation service and model in use. OneBotAutoApply applies
	// staged changes when a run ends instead of waiting for review.
	OneBotProvider     string            `json:"oneBotProvider,omitempty"`
	OneBotModel        string            `json:"oneBotModel,omitempty"`
	OneBotInstructions string            `json:"oneBotInstructions,omitempty"`
	OneBotThinking     string            `json:"oneBotThinking,omitempty"`
	OneBotAutoApply    bool              `json:"oneBotAutoApply,omitempty"`
	OneBotAssistants   []OneBotAssistant `json:"oneBotAssistants,omitempty"`
	OneBotRole         string            `json:"oneBotRole,omitempty"`
	OneBotPosition     string            `json:"oneBotPosition,omitempty"`
	OneBotHeight       float64           `json:"oneBotHeight,omitempty"`
	OneBotReplySize    string            `json:"oneBotReplySize,omitempty"`
	OneBotEnterSend    bool              `json:"oneBotEnterSend,omitempty"`
	OneBotNoFollow     bool              `json:"oneBotNoFollow,omitempty"`
	// Independent dock dimensions in DIP survive temporary window constraints.
	OneBotOpen        bool    `json:"oneBotOpen,omitempty"`
	OneBotWidth       float64 `json:"oneBotWidth,omitempty"`
	OneBotInputHeight float64 `json:"oneBotInputHeight,omitempty"`
	// The teleprompter's script, scrolling speed in DIP a second and text
	// size in DIP.
	PrompterScript string  `json:"prompterScript,omitempty"`
	PrompterSpeed  float64 `json:"prompterSpeed,omitempty"`
	PrompterSize   float64 `json:"prompterSize,omitempty"`
}

// QueueResult is the outcome of one file queue item. Status is "running",
// "done", "failed" or "cancelled"; a waiting item has no result.
type QueueResult struct {
	Status string `json:"status"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
	// Scope identifies the item's translation cache, so a stopped file
	// resumes without paying again for the batches already finished.
	Scope string `json:"scope,omitempty"`
}

// version is that of the settings written now. Version 1 had full volume
// and SmartSub's shadow as defaults; Load moves them to version 2's.
const version = 7

// VideoQuality keeps fixed H.264 CRFs separate from perceptual quality targets
// so switching encoders never reinterprets or overwrites a saved choice.
func (s *Settings) VideoQuality(compress bool) *string {
	if compress {
		if s.CompressionEncoder == videoencoding.EncoderCPUH264 {
			return &s.CompressionH264Quality
		}
		return &s.CompressionQuality
	}
	if s.ComposeEncoder == videoencoding.EncoderCPUH264 {
		return &s.ComposeH264Quality
	}
	return &s.ComposeQuality
}

func Default() Settings {
	return Settings{
		TranslationConcurrency: translator.DefaultConcurrency,
		TranslationBatchSize:   translator.DefaultBatchSize,
		SubtitleOutput:         subtitle.OutputOptions{SourceTrack: "original"},
		Version:                version,
		CloseToTray:            true,
		AutoUpdate:             true,
		NetworkProxy:           ProxySettings{Mode: ProxyModeSystem},
		Appearance:             "dark",
		ModelPaths:             map[string]string{},
		AsrModel:               "Qwen3-ASR-0.6B-hf",
		Aligner:                "Qwen3-ForcedAligner-Ultra",
		Backend:                "auto",
		CohereMode:             "verbatim",
		CohereBackend:          "auto",
		RecognitionMode:        "route",
		Language:               "zh",
		LanguageModels:         map[string]string{},
		ManualLanguages:        map[string]string{},
		RecognitionFormat:      "srt",
		ChunkSeconds:           60,
		MaxTokens:              2048,
		ProviderAPI:            "chat-completions",
		TargetLanguage:         "zh-CN",
		MaxRequests:            100,
		OptimizeTimeline:       true,
		ComposeMode:            "hard-mp4",
		ComposeQuality:         videoencoding.QualityNearLossless,
		ComposeH264Quality:     videoencoding.QualityCRF20,
		ComposeEncoder:         videoencoding.EncoderCPU,
		ComposeResolution:      "original",
		CompressionFormat:      "mp4",
		CompressionQuality:     videoencoding.QualityNearLossless,
		CompressionH264Quality: videoencoding.QualityCRF23,
		CompressionEncoder:     videoencoding.EncoderCPU,
		MediaProcessMode:       "compress",
		VocalModel:             models.StemSmall,
		StemModel:              models.StemSmall,
		StemOutput:             "pair",
		StemDevice:             "cpu",
		StemQuality:            "default",
		AudioFormat:            "mp3",
		SizeExport:             defaultSizeExport(),
		Volume:                 50,
		SingleClickAction:      "seek-pause",
		DoubleClickAction:      "seek-play",
		FollowPlayback:         true,
		PlayerWidth:            300.0 / 7,
		TopHeight:              75,
		EditorWidth:            75,
		SubtitleHeight:         75,
		StudioBinZoom:          0.5,
		StyleContentWidth:      100.0 / 3,
		StripPunctuation:       true,
		ReplacePeriods:         true,
		AutoSpacing:            true,
		KeepPunctuation:        "?",
		UnifyPunctuationWidth:  true,
		PunctuationWidth:       subtitle.WidthFull,
	}
}

// TextPunctuation freezes the local punctuation options for a task.
func (s Settings) TextPunctuation() *subtitle.PunctuationOptions {
	options := &subtitle.PunctuationOptions{StripTrailing: s.StripPunctuation, Keep: s.KeepPunctuation, ReplacePeriods: s.ReplacePeriods}
	if s.UnifyPunctuationWidth {
		options.Width = s.PunctuationWidth
	}
	return options
}

// CleanupText applies the shared punctuation and spacing options, the same
// way to recognized and to translated text.
func (s Settings) CleanupText(text string) (string, error) {
	text = s.TextPunctuation().Apply(text)
	if s.AutoSpacing {
		return subtitle.AutoSpace(text)
	}
	return text, nil
}

func Load(path string) (Settings, error) {
	s := Default()
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	// An absent mode belongs to an older settings file. Do not replace a
	// user's fixed model/language with routing merely by opening it.
	s.RecognitionMode = ""
	s.VocalModel = ""
	if err = json.Unmarshal(raw, &s); err != nil {
		return Default(), err
	}
	// Older profiles with separation enabled must keep their Qwen HTDemucs pipeline.
	if s.VocalModel == "" {
		s.VocalModel = models.StemSmall
		if s.VocalSeparation {
			s.VocalModel = models.Demucs
		}
	}
	if s.PunctuationWidth != subtitle.WidthFull && s.PunctuationWidth != subtitle.WidthHalf {
		s.PunctuationWidth = subtitle.WidthFull
	}
	if s.CohereMode != "verbatim" && s.CohereMode != "clean" {
		return Default(), errors.New("invalid Cohere transcript mode")
	}
	if !s.NetworkProxy.ValidMode() {
		return Default(), errors.New(locales.ErrProxyMode())
	}
	s.NetworkProxy.Mode = s.NetworkProxy.NormalizedMode()
	switch s.CohereBackend {
	case "auto", "cpu", "vulkan", "cuda":
	default:
		return Default(), errors.New("invalid Cohere backend")
	}
	if err = s.translationSchedulingError(); err != nil {
		return Default(), err
	}
	if s.Version < 1 || s.Version > version {
		return Default(), errors.New(locales.ErrSettingsVersion())
	}
	if s.Version < version {
		upgrade(&s)
	}
	// Preserve existing perceptual choices independently of the fixed CRFs.
	for _, quality := range []*string{&s.ComposeQuality, &s.CompressionQuality} {
		if !videoencoding.ValidQuality(videoencoding.EncoderCPU, *quality) {
			*quality = videoencoding.DefaultQuality(videoencoding.EncoderCPU)
		}
	}
	for _, encoder := range []*string{&s.ComposeEncoder, &s.CompressionEncoder} {
		if !videoencoding.ValidEncoder(*encoder) {
			*encoder = videoencoding.EncoderCPU
		}
	}
	for quality, fallback := range map[*string]string{&s.ComposeH264Quality: videoencoding.QualityCRF20, &s.CompressionH264Quality: videoencoding.QualityCRF23} {
		if !videoencoding.ValidQuality(videoencoding.EncoderCPUH264, *quality) {
			*quality = fallback
		}
	}
	if !ValidResolutionChoice(s.ComposeResolution) {
		s.ComposeResolution = "original"
	}
	if !ValidResolutionChoice(s.SizeExport.Resolution) {
		s.SizeExport.Resolution = "original"
	}
	if s.ModelPaths == nil {
		s.ModelPaths = map[string]string{}
	}
	if s.LanguageModels == nil {
		s.LanguageModels = map[string]string{}
	}
	if s.LanguageModels["ja-ko"] == "" {
		if ja := s.LanguageModels["ja"]; ja != "" {
			s.LanguageModels["ja-ko"] = ja
		} else if ko := s.LanguageModels["ko"]; ko != "" {
			s.LanguageModels["ja-ko"] = ko
		}
	}
	delete(s.LanguageModels, "ja")
	delete(s.LanguageModels, "ko")
	if s.RecognitionMode == "" && s.Language != "auto" {
		s.RecognitionMode = "manual"
	}
	if s.RecognitionMode != "manual" {
		s.RecognitionMode = "route"
	}
	if s.ManualLanguages == nil {
		s.ManualLanguages = map[string]string{}
	}
	if s.RecognitionMode == "manual" {
		// An existing fixed-language workflow is an explicit choice, not
		// a new model selection that should revert to automatic detection.
		if _, remembered := s.ManualLanguages[s.AsrModel]; !remembered {
			s.ManualLanguages[s.AsrModel] = s.Language
		}
	}
	s.restoreProviders()
	// Retire seek-with-current-state without changing pane ratios or other
	// preferences. Both click menus now have the same three explicit actions.
	for _, action := range []*string{&s.SingleClickAction, &s.DoubleClickAction} {
		if *action == "seek" {
			*action = "seek-play"
		}
	}
	s.Volume = max(0, min(100, s.Volume))
	// A pane is never made too small to show or to drag back.
	d := Default()
	for _, pane := range []struct{ value, fallback *float64 }{{&s.PlayerWidth, &d.PlayerWidth}, {&s.EditorWidth, &d.EditorWidth}, {&s.StyleContentWidth, &d.StyleContentWidth}} {
		if !(*pane.value >= 10 && *pane.value <= 90) {
			*pane.value = *pane.fallback
		}
	}
	// Vertical inspectors may retain only a title bar (less than 10% of a
	// tall window). The live layout enforces their measured title height.
	for _, pane := range []struct{ value, fallback *float64 }{{&s.TopHeight, &d.TopHeight}, {&s.SubtitleHeight, &d.SubtitleHeight}} {
		if !(*pane.value > 0 && *pane.value < 100) {
			*pane.value = *pane.fallback
		}
	}
	return s, nil
}

// Version 6 changes the split hierarchy to three columns (3:3:1), with two
// independent 3:1 vertical splits. Old ratios describe different dividers;
// reset only that geometry once and retain all other user preferences.
func upgrade(s *Settings) {
	// Retire the old aligner configuration. Its four-file folder cannot be
	// reused as Ultra; retain unrelated preferences and downloaded models.
	if s.Version < 7 {
		s.Aligner = Default().Aligner
		delete(s.ModelPaths, "Qwen3-ForcedAligner-0.6B-hf")
	}
	d := Default()
	if s.Version < 6 {
		s.PlayerWidth, s.TopHeight = d.PlayerWidth, d.TopHeight
		s.EditorWidth, s.SubtitleHeight = d.EditorWidth, d.SubtitleHeight
	}
	if s.Version >= 2 {
		s.Version = version
		return
	}
	if s.Volume == 100 {
		s.Volume = 50
	}
	noShadow := func(style *styles.Style, preset string) {
		if style != nil && (preset == "" || preset == "default") && style.BorderStyle == 1 && style.Shadow == 1 && style.BackOpacity == 50 {
			style.Shadow, style.BackOpacity = 0, 0
		}
	}
	noShadow(s.LastStyle, s.StylePreset)
	noShadow(s.SecondaryStyle, s.SecondaryPreset)
	s.Version = version
}
func Save(path string, s Settings) error {
	if s.CohereMode != "verbatim" && s.CohereMode != "clean" {
		return errors.New("invalid Cohere transcript mode")
	}
	if !s.NetworkProxy.ValidMode() {
		return errors.New(locales.ErrProxyMode())
	}
	s.NetworkProxy.Mode = s.NetworkProxy.NormalizedMode()
	switch s.CohereBackend {
	case "auto", "cpu", "vulkan", "cuda":
	default:
		return errors.New("invalid Cohere backend")
	}
	if err := s.translationSchedulingError(); err != nil {
		return err
	}
	s.SyncProvider()
	if s.RecognitionFormat != "srt" && s.RecognitionFormat != "vtt" && s.RecognitionFormat != "ass" {
		return errors.New(locales.RecognitionFormatInvalid())
	}
	if s.ChunkSeconds < 30 || s.ChunkSeconds > 180 {
		return errors.New(locales.ErrSettingsChunk())
	}
	if s.MaxTokens < 1 || s.MaxTokens > 32768 {
		return errors.New(locales.ErrSettingsMaxTokens())
	}
	if s.MaxRequests < 1 || s.MaxRequests > 10000 {
		return errors.New(locales.ErrSettingsMaxRequests())
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return WritePrivateFile(path, raw)
}

// WritePrivateFile atomically replaces a local settings or conversation file.
func WritePrivateFile(path string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "settings-*.partial")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// Both loading and saving keep fractional, zero and unbounded task settings
// out of the runtime; omitted fields retain Default's values on older installs.
func (s Settings) translationSchedulingError() error {
	if s.TranslationConcurrency < 1 || s.TranslationConcurrency > 10000 {
		return errors.New(locales.ErrTranslationConcurrency())
	}
	if s.TranslationBatchSize < 1 || s.TranslationBatchSize > 10000 {
		return errors.New(locales.ErrTranslationBatchSize())
	}
	return nil
}
