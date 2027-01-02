package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// toolset is what recognition and translation run with: the bundled
// programs and the user's data folder. The window and the MCP server share
// it, so both make the same files the same way.
type toolset struct {
	audioEngine                 *soundbox.Engine
	resources, dataRoot, ffmpeg string
	worker                      subtitle.Client
	styles                      styles.Client
	verified                    models.VerifiedFiles
}

func (a *NativeApp) toolset() toolset {
	return toolset{resources: a.resources, dataRoot: a.dataRoot, ffmpeg: a.ffmpeg, worker: a.worker, styles: a.styleClient, audioEngine: &a.sound.engine}
}

// modelPath is where a model's files are: the folder the user chose, or
// the default one in the data folder.
func (t toolset) modelPath(prefs settings.Settings, id string) string {
	if path := prefs.ModelPaths[id]; path != "" {
		return path
	}
	return filepath.Join(t.dataRoot, "models", id)
}

// Keep the missing model's identity separate from the localized error so
// the workbench can open the exact catalog entry for a manual selection.
type missingRecognitionModel struct {
	id, message string
}

func (e *missingRecognitionModel) Error() string { return e.message }

// Use the same size checks as the model picker before starting a download
// or extracting audio. Inference still verifies the contents of each file.
func (t toolset) recognitionModels(prefs settings.Settings) (asr, aligner models.Model, err error) {
	if asr, err = models.ByID(prefs.AsrModel); err != nil {
		return
	}
	if !asr.OneSub() {
		switch {
		case !asr.Supports(prefs.Language):
			return asr, aligner, errors.New(locales.ErrLanguageUnsupported(asr.Label))
		case prefs.VocalSeparation && prefs.VocalModel == models.Demucs:
			return asr, aligner, errors.New(locales.ErrVocalSeparationEngine())
		}
		if !asr.FilesPresent(t.modelPath(prefs, asr.ID)) {
			return asr, aligner, &missingRecognitionModel{asr.ID, locales.ErrAsrModelNeeded()}
		}
		if asr.Cohere() && prefs.CohereRealign {
			aligner, err = models.ByID("omniASR-CTC-300M-v2-hf")
			if err != nil {
				return
			}
			if !aligner.FilesPresent(t.modelPath(prefs, aligner.ID)) {
				return asr, aligner, &missingRecognitionModel{aligner.ID, locales.ErrRouteModelMissing(aligner.Label)}
			}
		}
	} else {
		if aligner, err = models.ByID(prefs.Aligner); err != nil {
			return
		}
		if !asr.Supports(prefs.Language) {
			return asr, aligner, errors.New(locales.ErrLanguageUnsupported(asr.Label))
		}
		if !aligner.Supports(prefs.Language) {
			return asr, aligner, errors.New(locales.ErrLanguageUnsupported(aligner.Label))
		}
		for _, m := range []models.Model{asr, aligner} {
			if !m.FilesPresent(t.modelPath(prefs, m.ID)) {
				return asr, aligner, &missingRecognitionModel{m.ID, locales.ErrModelsNeeded()}
			}
		}
	}
	if strings.TrimSpace(prefs.Hotwords) != "" {
		// The upstream phonetic recall stage supports Qwen Chinese/English
		// only. Reject unsupported routes instead of silently losing the words.
		if !asr.OneSub() || (prefs.Language != "zh" && prefs.Language != "en") {
			return asr, aligner, errors.New(locales.ErrHotwordsUnsupported())
		}
		hotword, err := models.ByID("SenseVoiceSmall")
		if err != nil {
			return asr, aligner, err
		}
		if !hotword.FilesPresent(t.modelPath(prefs, hotword.ID)) {
			return asr, aligner, &missingRecognitionModel{"SenseVoiceSmall", locales.ErrRouteModelMissing("SenseVoiceSmall")}
		}
	}
	if prefs.VocalSeparation && prefs.VocalModel == models.Demucs {
		demucs, err := models.ByID(models.Demucs)
		if err != nil {
			return asr, aligner, err
		}
		if !demucs.FilesPresent(t.modelPath(prefs, demucs.ID)) {
			return asr, aligner, &missingRecognitionModel{demucs.ID, locales.ErrRouteModelMissing(demucs.Label)}
		}
	}
	return asr, aligner, nil
}

// recognize publishes locally segmented original subtitles for every engine.
// Desktop, batch and MCP callers all pass through this post-ASR boundary.
func (t toolset) recognize(ctx context.Context, prefs settings.Settings, source string, step func(recognitionStep)) (srt string, words []byte, cleanup func(), err error) {
	result, err := t.recognizeDocument(ctx, prefs, source, step)
	if err != nil {
		return "", nil, nil, err
	}
	return result.Path, result.Words, result.Cleanup, nil
}

type recognitionResult struct {
	Document subtitle.Document
	Path     string
	Words    []byte
	Cleanup  func()
	// Corrected counts the cues the correction model changed; Warning says
	// why correction stopped early while the recognized text was kept.
	Corrected int
	Warning   string
}

// Preserve metadata through the business boundary; SRT is only an output.
func (t toolset) recognizeDocument(ctx context.Context, prefs settings.Settings, source string, step func(recognitionStep)) (result recognitionResult, err error) {
	if prefs.Diarize {
		if err = t.speakerModels(ctx, prefs); err != nil {
			return
		}
	}
	result.Path, result.Words, result.Cleanup, err = t.recognizeNative(ctx, prefs, source, step)
	if err != nil {
		return
	}
	defer func() {
		if err != nil {
			result.Cleanup()
		}
	}()
	result.Document, err = t.worker.Read(ctx, result.Path)
	if err != nil {
		return
	}
	result.Document, _, err = subtitle.AttachWords(result.Document, result.Words)
	if err != nil {
		return
	}
	if prefs.Diarize {
		var state *subtitle.SpeakerState
		state, err = t.analyzeSpeakers(ctx, prefs, source, filepath.Join(filepath.Dir(result.Path), "input.wav"), step)
		if err != nil {
			return
		}
		if state.OffsetMs != 0 {
			for i := range result.Document.Cues {
				cue := &result.Document.Cues[i]
				cue.StartMs += state.OffsetMs
				cue.EndMs += state.OffsetMs
				for j := range cue.Words {
					cue.Words[j].StartMs += state.OffsetMs
					cue.Words[j].EndMs += state.OffsetMs
				}
			}
			evidence, parseErr := subtitle.ParseWords(result.Words)
			if parseErr != nil {
				err = parseErr
				return
			}
			for i := range evidence {
				evidence[i].StartMs += state.OffsetMs
				evidence[i].EndMs += state.OffsetMs
			}
			result.Words, err = subtitle.MarshalWords(evidence)
			if err != nil {
				return
			}
		}
		result.Document = subtitle.SplitSpeakerChanges(subtitle.AttachSpeakers(result.Document, state))
	}
	result.Document, err = subtitle.SegmentRecognition(ctx, result.Document)
	if err != nil {
		return
	}
	if result.Document.Speakers != nil {
		result.Document = subtitle.AttachSpeakers(result.Document, result.Document.Speakers)
	}
	if err = t.reviseRecognition(ctx, prefs, &result, step); err != nil {
		return
	}
	var data []byte
	data, err = t.worker.Write(ctx, result.Document)
	if err == nil {
		err = os.WriteFile(result.Path, data, 0600)
	}
	return
}

// correctionCache keeps corrected batches beside the translation cache; a
// toolset without a data folder keeps none.
func (t toolset) correctionCache() string {
	if t.dataRoot == "" {
		return ""
	}
	return filepath.Join(t.dataRoot, "cache", "translation")
}

// reviseRecognition corrects recognition errors with the chosen model, then
// applies the punctuation and spacing options shared with translation. Only
// text changes: timing, order and cue count stay, and word evidence follows
// the new text. A correction that stops early keeps what it accepted and the
// recognized text of the rest, and says why.
func (t toolset) reviseRecognition(ctx context.Context, prefs settings.Settings, result *recognitionResult, step func(recognitionStep)) error {
	doc := result.Document
	texts := map[int]string{}
	phase, scope, err := prefs.CorrectionPhase()
	if err != nil {
		return err
	}
	if phase != nil {
		step(recognitionStep{Stage: "correct"})
		var corrected map[int]string
		if phase.Key, err = security.ReadKey(scope); err == nil {
			var client *http.Client
			if client, err = prefs.NetworkProxy.HTTPClient(0); err == nil {
				// Routing picks the language per file; the model reads it from the text.
				language := prefs.Language
				if language == "auto" || prefs.RecognitionMode == recognitionRouted {
					language = ""
				}
				corrected, err = translator.Correct(ctx, translator.Correction{
					Phase: *phase, Language: language, CustomPrompt: prefs.CorrectionPrompt, Client: client, MaxRequests: int(prefs.MaxRequests),
					Concurrency: prefs.TranslationConcurrency, BatchSize: prefs.TranslationBatchSize,
					Observe:  func(done, total int) { step(recognitionStep{Stage: "correct", Done: done, Total: total}) },
					CacheDir: t.correctionCache(),
				}, doc)
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			result.Warning = locales.CorrectionIncomplete(err.Error())
		}
		texts, result.Corrected = corrected, len(corrected)
		if texts == nil {
			texts = map[int]string{}
		}
	}
	for i, cue := range doc.Cues {
		if cue.ReadOnly {
			continue
		}
		text, ok := texts[i]
		if !ok {
			text = cue.Text
		}
		cleaned, err := prefs.CleanupText(text)
		if err != nil {
			return err
		}
		if strings.TrimSpace(cleaned) == "" {
			cleaned = text
		}
		if cleaned == cue.Text {
			delete(texts, i)
		} else {
			texts[i] = cleaned
		}
	}
	result.Document, result.Words, err = subtitle.ReplaceTexts(doc, result.Words, texts)
	return err
}

// segmentRecognition preserves the sidecar's original evidence. Loading the
// final subtitle attaches that evidence again and reports unmatched cues; the
// automatic splitter leaves those cues intact rather than estimating times.
func (t toolset) segmentRecognition(ctx context.Context, srt string, words []byte) error {
	doc, err := t.worker.Read(ctx, srt)
	if err != nil {
		return err
	}
	doc, _, err = subtitle.AttachWords(doc, words)
	if err != nil {
		return err
	}
	doc, err = subtitle.SegmentRecognition(ctx, doc)
	if err != nil {
		return err
	}
	data, err := t.worker.Write(ctx, doc)
	if err != nil {
		return err
	}
	return os.WriteFile(srt, data, 0600)
}

// recognizeNative retains each engine's text and boundaries before local
// subtitle segmentation. The scratch artifacts are owned by cleanup.
func (t toolset) recognizeNative(ctx context.Context, prefs settings.Settings, source string, step func(recognitionStep)) (srt string, words []byte, cleanup func(), err error) {
	if prefs.VocalSeparation && prefs.VocalModel != models.Demucs {
		// Headless callers can bypass the workbench preflight. A missing
		// recognizer must not trigger a multi-gigabyte separation download.
		if err := t.checkRecognitionSetup(prefs); err != nil {
			return "", nil, nil, err
		}
		work, e := os.MkdirTemp(t.worker.Scratch, "stem-asr-")
		if e != nil {
			return "", nil, nil, e
		}
		defer os.RemoveAll(work)
		opts := stemOptions{Model: prefs.VocalModel, Output: "vocals", Device: prefs.StemDevice, Quality: prefs.StemQuality, Dereverb: prefs.StemDereverb}
		if e = t.separateAudio(ctx, prefs, source, work, work, opts, step); e != nil {
			return "", nil, nil, e
		}
		source = filepath.Join(work, "vocals.wav")
		// Avoid a second pass through the Qwen CLI's built-in HTDemucs.
		prefs.VocalSeparation = false
	}
	if prefs.RecognitionMode == recognitionRouted {
		// Detect the language first, then recognize with its model.
		var route recognitionRoute
		if prefs, route, err = t.routeRecognition(ctx, prefs, source, step); err != nil {
			return "", nil, nil, err
		}
		step(recognitionStep{Stage: "routed", Route: route})
	}
	asr, aligner, err := t.recognitionModels(prefs)
	if err != nil {
		return "", nil, nil, err
	}
	asrDir, alignDir := t.modelPath(prefs, asr.ID), t.modelPath(prefs, aligner.ID)
	step(recognitionStep{Stage: "verify"})
	checks := []struct {
		model models.Model
		dir   string
	}{{asr, asrDir}}
	if aligner.ID != "" {
		checks = append(checks, struct {
			model models.Model
			dir   string
		}{aligner, alignDir})
	}
	if strings.TrimSpace(prefs.Hotwords) != "" {
		hotword, lookupErr := models.ByID("SenseVoiceSmall")
		if lookupErr != nil {
			return "", nil, nil, lookupErr
		}
		checks = append(checks, struct {
			model models.Model
			dir   string
		}{hotword, t.modelPath(prefs, hotword.ID)})
	}
	for _, m := range checks {
		if err = t.verified.Verify(ctx, m.model, m.dir); err != nil {
			return "", nil, nil, err
		}
	}
	install := filepath.Join(t.resources, "onesub")
	if value := os.Getenv("ONESUB_ASR_ROOT"); value != "" {
		install = value
	}
	if asr.Sherpa() {
		return t.recognizeWithSherpa(ctx, asr, asrDir, install, prefs.Language, source, step)
	}
	if asr.Cohere() {
		return t.recognizeWithCohere(ctx, prefs, asr, asrDir, install, source, step)
	}
	root, removeRoot, err := models.RuntimeRoot(ctx, t.worker.Scratch, map[string]string{asr.ID: asrDir, aligner.ID: alignDir})
	if err != nil {
		return "", nil, nil, err
	}
	defer removeRoot()
	if prefs.VocalSeparation {
		model, err := models.ByID("htdemucs_ft")
		if err != nil {
			return "", nil, nil, err
		}
		if err = t.verified.Verify(ctx, model, t.modelPath(prefs, model.ID)); err != nil {
			return "", nil, nil, err
		}
	}
	scratch, err := os.MkdirTemp(t.worker.Scratch, "asr-")
	if err != nil {
		return "", nil, nil, err
	}
	removeScratch := func() { os.RemoveAll(scratch) }
	cleanup = removeScratch
	defer func() {
		if err != nil {
			// Error returns clear the cleanup result; retain the owned closure
			// instead of calling that now-nil named return value.
			removeScratch()
		}
	}()
	wav := filepath.Join(scratch, "input.wav")
	step(recognitionStep{Stage: "extract"})
	args := []string{"-v", "error", "-i", source, "-map", "0:a:0", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav}
	if err = jobs.Run(ctx, jobs.CommandContext(ctx, t.ffmpeg, args...), nil); err != nil {
		return "", nil, nil, apperr.Wrap(locales.ErrAudioExtract(err.Error(), ""), err)
	}
	step(recognitionStep{Stage: "vad"})
	regions, err := detectSpeech(ctx, install, wav, 0)
	if err != nil {
		return "", nil, nil, err
	}
	if len(regions) == 0 {
		return "", nil, nil, errors.New(locales.RecognitionNoSpeech())
	}
	inputs := make([]recognitionRegionInput, len(regions))
	for i, region := range regions {
		// OneSub's own VAD plans continuous chunks; it does not remove silence.
		// Give it only this speech region, then map both artifacts back to the
		// original recording. Its models, decoder and chunk settings stay intact.
		regionStep := func(s recognitionStep) {
			s.Region, s.Regions = i+1, len(regions)
			step(s)
		}
		regionStep(recognitionStep{Stage: "extract"})
		part := filepath.Join(scratch, fmt.Sprintf("region-%06d", i))
		args = []string{"-v", "error", "-ss", strconv.FormatFloat(float64(region.StartMs)/1000, 'f', 3, 64), "-i", wav, "-t", strconv.FormatFloat(float64(region.EndMs-region.StartMs)/1000, 'f', 3, 64), "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", part + ".wav"}
		if err = jobs.Run(ctx, jobs.CommandContext(ctx, t.ffmpeg, args...), nil); err != nil {
			return "", nil, nil, apperr.Wrap(locales.ErrAudioExtract(err.Error(), ""), err)
		}
		inputs[i] = recognitionRegionInput{Input: part + ".wav", Output: part + ".srt", WordsJSON: part + ".json"}
	}
	manifest, err := json.Marshal(struct {
		Version int                      `json:"version"`
		Regions []recognitionRegionInput `json:"regions"`
	}{Version: 1, Regions: inputs})
	if err != nil {
		return "", nil, nil, err
	}
	manifestPath := filepath.Join(scratch, "regions.json")
	if err = os.WriteFile(manifestPath, manifest, 0600); err != nil {
		return "", nil, nil, err
	}
	args = []string{"transcribe-regions", "--input", inputs[0].Input, "--regions-json", manifestPath, "--app-root", install, "--data-root", root, "--asr", asr.ID, "--aligner", aligner.ID, "--language", prefs.Language, "--backend", prefs.Backend, "--chunk-seconds", strconv.Itoa(int(prefs.ChunkSeconds)), "--max-new-tokens", strconv.Itoa(int(prefs.MaxTokens))}
	args = append(args, "--script", "original", "--asr-model-dir", asrDir, "--aligner-model-dir", alignDir)
	if hotwords := strings.TrimSpace(prefs.Hotwords); hotwords != "" {
		args = append(args, "--hotwords", hotwords, "--sensevoice-model-dir", t.modelPath(prefs, "SenseVoiceSmall"))
	}
	if prefs.VocalSeparation {
		args = append(args, "--vocal-separation", "--demucs-model-dir", t.modelPath(prefs, "htdemucs_ft"))
	}
	step(recognitionStep{Stage: "infer", Regions: len(regions)})
	command := jobs.CommandContext(ctx, filepath.Join(install, "onesub-cli.exe"), args...)
	command.Env = append(command.Environ(), "PATH="+filepath.Dir(t.ffmpeg)+string(os.PathListSeparator)+os.Getenv("PATH"))
	currentRegion := 0
	if err = jobs.RunLines(ctx, command, nil, func(line string) {
		if progress, ok := parseCLIRegion(line); ok {
			if progress.Regions == len(regions) {
				currentRegion = progress.Region
			}
			return
		}
		if progress, ok := parseCLIStage(line); ok {
			progress.Region, progress.Regions = currentRegion, len(regions)
			step(progress)
		}
	}); err != nil {
		return "", nil, nil, apperr.Wrap(locales.ErrRecognition(err.Error(), ""), err)
	}
	combined := subtitle.Document{Format: "srt", TargetFormat: "srt"}
	allWords := []subtitle.Word{}
	for i, region := range regions {
		doc, readErr := t.worker.Read(ctx, inputs[i].Output)
		if readErr != nil {
			return "", nil, nil, readErr
		}
		for _, cue := range recognitionRegion(doc, region).Cues {
			cue.Position = len(combined.Cues)
			cue.ID = fmt.Sprintf("asr-%d", cue.Position)
			combined.Cues = append(combined.Cues, cue)
		}
		raw, readErr := os.ReadFile(inputs[i].WordsJSON)
		if readErr != nil {
			return "", nil, nil, apperr.Wrap(locales.ErrWordTimingMissing(readErr.Error()), readErr)
		}
		partWords, readErr := subtitle.ParseWords(raw)
		if readErr != nil {
			return "", nil, nil, readErr
		}
		allWords = append(allWords, recognitionWordRegion(partWords, region)...)
	}
	step(recognitionStep{Stage: "save"})
	data, err := t.worker.Write(ctx, combined)
	if err != nil {
		return "", nil, nil, err
	}
	srt = filepath.Join(scratch, "result.srt")
	if err = os.WriteFile(srt, data, 0600); err != nil {
		return "", nil, nil, err
	}
	if words, err = subtitle.MarshalWords(allWords); err != nil {
		return "", nil, nil, err
	}
	return srt, words, cleanup, nil
}

// recognitionFile is the recognized subtitle file in the chosen format:
// zero-length cues given a time, punctuation preserved,
// word timings checked, an ASS file styled with style. It also reports how
// many cues had no length.
func (t toolset) recognitionFile(ctx context.Context, srt string, prefs settings.Settings, style styles.Style, aspect float64) ([]byte, int, error) {
	doc, err := t.worker.Read(ctx, srt)
	if err != nil {
		return nil, 0, err
	}
	doc, repaired := subtitle.NormalizeRecognition(doc)
	data, err := t.renderRecognition(ctx, doc, prefs, style, aspect)
	return data, repaired, err
}

// renderRecognition writes the cues in the chosen format. Word timings
// only refine later splits and are checked as the window loads the file,
// where a fault is a notice, not a failed recognition.
func (t toolset) renderRecognition(ctx context.Context, doc subtitle.Document, prefs settings.Settings, style styles.Style, aspect float64) ([]byte, error) {
	if prefs.ShowSpeakers {
		doc = subtitle.WithSpeakerNames(doc)
	}
	switch prefs.RecognitionFormat {
	case "ass":
		result, err := t.styles.Build(ctx, doc.Cues, style, aspect)
		if err != nil {
			return nil, err
		}
		return []byte(result.ASS), nil
	case "srt", "vtt":
		doc.TargetFormat = prefs.RecognitionFormat
		return t.worker.Write(ctx, doc)
	}
	return nil, errors.New(locales.RecognitionFormatInvalid())
}

// publishBeside writes data as stem.ext in directory, never over a file:
// a taken name gets -OneSub, then -OneSub-2 and on. Publish reserves the
// name atomically, so a file that appears meanwhile is not overwritten.
func publishBeside(directory, stem, ext string, data []byte) (string, error) {
	for n := 0; ; n++ {
		name := stem
		if n == 1 {
			name += "-OneSub"
		} else if n > 1 {
			name += fmt.Sprintf("-OneSub-%d", n)
		}
		path := filepath.Join(directory, name+"."+ext)
		err := subtitle.Publish(path, data)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
}
