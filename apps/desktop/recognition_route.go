package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

const (
	languageAuto = "auto"
	// recognitionRouted and recognitionManual are the recognition modes.
	recognitionRouted = "route"
	recognitionManual = "manual"
	// probeSeconds of the recording's start are searched for speech to
	// detect its language; a recording without speech there is searched
	// whole.
	probeSeconds = 300
	// probeWindows of at most probeWindowMs speech each are identified.
	// Whisper reads 30 s at once; a few seconds of speech make it reliable,
	// 1.5 s did not (Cantonese was read as Japanese).
	probeWindows  = 3
	probeWindowMs = 10000
)

// recognitionRoute is the outcome of automatic recognition: the language
// detected, the model and aligner chosen for it, and whether fallbacks or
// aligner switching were needed.
type recognitionRoute struct {
	Language, Model, Aligner  string
	Fallback, AlignerSwitched bool
}

// missingRouteModelError identifies which required model(s) smart routing
// could not resolve on disk so the UI can prompt the user to download them.
type missingRouteModelError struct {
	Language           string
	Detector           bool
	MissingAsr         string
	MissingAligner     string
	AlignerUnsupported bool
	Message            string
}

func (e *missingRouteModelError) Error() string { return e.Message }

// Reuse the detected language after a download. Checking the route needs
// neither another pass over the media nor a new recognition task.
func (a *NativeApp) checkMissingRoute(missing *missingRouteModelError) error {
	if a.settings.RecognitionMode != recognitionRouted || missing.Detector {
		return a.recognitionSetupError(a.settings)
	}
	_, _, err := resolveRoute(a.settings, missing.Language, missing.Language != "", func(m models.Model) bool {
		return m.FilesPresent(a.modelPath(m.ID))
	})
	return err
}

func (e *missingRouteModelError) PrimaryModelID() string {
	switch {
	case e.Detector:
		return models.LanguageDetector
	case e.MissingAsr != "":
		return e.MissingAsr
	default:
		return e.MissingAligner
	}
}

func (a *NativeApp) routePromptView() {
	if a.routePrompt == nil {
		return
	}
	open := true
	confirmationDialog(func(choice int) {
		targetID := a.routePrompt.PrimaryModelID()
		if !open {
			a.routePrompt = nil
		}
		if choice == 1 && targetID != "" {
			a.modelSelection = targetID
			a.modelOpen = true
		}
	}, &open, locales.RouteMissingModelTitle(), a.routePrompt.Message, locales.ActionClose(), locales.ModelGoDownload())
}

// routeModel is the model the user chose for a language group, or the
// group's default.
func routeModel(prefs settings.Settings, group string) string {
	if id := prefs.LanguageModels[group]; id != "" {
		if model, err := models.ByID(id); err == nil && model.GroupSupported(group) {
			return id
		}
	}
	return models.DefaultRoute(group)
}

// pickAligner chooses a downloaded forced aligner that supports language.
// If the configured aligner is missing or does not support language, another
// downloaded compatible aligner is selected automatically.
func pickAligner(prefs settings.Settings, language string, downloaded func(models.Model) bool) (chosen models.Model, switched bool, neededID string, unsupported bool, ok bool) {
	configured, err := models.ByID(prefs.Aligner)
	if err == nil && configured.Kind == "aligner" && configured.Supports(language) {
		if downloaded(configured) {
			return configured, false, "", false, true
		}
		neededID = configured.ID
	} else {
		unsupported = true
	}
	for _, m := range models.Catalog() {
		if m.Kind == "aligner" && m.Supports(language) && downloaded(m) {
			return m, m.ID != prefs.Aligner, "", false, true
		}
	}
	if neededID == "" {
		for _, m := range models.Catalog() {
			if m.Kind == "aligner" && m.Supports(language) {
				neededID = m.ID
				break
			}
		}
	}
	return models.Model{}, false, neededID, unsupported, false
}

// resolveRoute picks an available ASR model and (for OneSub models) compatible
// forced aligner for the detected language, or returns a missingRouteModelError.
func resolveRoute(prefs settings.Settings, language string, decided bool, downloaded func(models.Model) bool) (settings.Settings, recognitionRoute, error) {
	out := prefs
	fallback, fallbackErr := models.ByID(models.FallbackModel)
	if fallbackErr != nil {
		return prefs, recognitionRoute{}, fallbackErr
	}
	if !decided {
		if !downloaded(fallback) {
			return prefs, recognitionRoute{}, &missingRouteModelError{
				MissingAsr: fallback.ID,
				Message:    locales.ErrRouteModelMissing(fallback.Label),
			}
		}
		out.AsrModel, out.Language = fallback.ID, languageAuto
		return out, recognitionRoute{Language: languageAuto, Model: fallback.Label, Fallback: true}, nil
	}
	language = models.NormalizeLanguageCode(language)
	catalog := models.Catalog()
	anySupports := false
	for _, m := range catalog {
		if m.Kind == "asr" && m.Supports(language) {
			anySupports = true
			break
		}
	}
	if !anySupports {
		return prefs, recognitionRoute{}, errors.New(locales.ErrLanguageNoModel(detectedLanguageName(language)))
	}
	group := models.RouteGroup(language)
	preferred, err := models.ByID(routeModel(prefs, group))
	if err != nil {
		return prefs, recognitionRoute{}, err
	}

	var chosenAsr models.Model
	asrFound, fallbackUsed := false, false
	if preferred.Supports(language) && downloaded(preferred) {
		chosenAsr, asrFound = preferred, true
	}
	if !asrFound {
		for _, m := range catalog {
			if m.Kind == "asr" && m.GroupSupported(group) && m.Supports(language) && downloaded(m) {
				chosenAsr, asrFound, fallbackUsed = m, true, true
				break
			}
		}
	}
	if !asrFound && fallback.Supports(language) && downloaded(fallback) {
		chosenAsr, asrFound, fallbackUsed = fallback, true, true
	}
	if !asrFound {
		for _, m := range catalog {
			if m.Kind == "asr" && m.Supports(language) && downloaded(m) {
				chosenAsr, asrFound, fallbackUsed = m, true, true
				break
			}
		}
	}

	if !asrFound {
		targetAsr := preferred
		if !targetAsr.Supports(language) {
			for _, m := range catalog {
				if m.Kind == "asr" && m.Supports(language) {
					targetAsr = m
					break
				}
			}
		}
		var missingAlignerID, missingAlignerLabel string
		var alignerUnsupported bool
		if targetAsr.OneSub() {
			if _, _, neededID, unsupported, ok := pickAligner(prefs, language, downloaded); !ok && neededID != "" {
				missingAlignerID = neededID
				alignerUnsupported = unsupported
				if needed, err := models.ByID(neededID); err == nil {
					missingAlignerLabel = needed.Label
				}
			}
		}
		msg := locales.ErrRouteModelMissing(targetAsr.Label)
		if missingAlignerLabel != "" {
			msg = locales.ErrRouteAsrAndAlignerMissing(detectedLanguageName(language), targetAsr.Label, missingAlignerLabel)
		} else if group == "other" {
			msg = locales.ErrRouteLanguageModelMissing(detectedLanguageName(language), targetAsr.Label)
		}
		return prefs, recognitionRoute{}, &missingRouteModelError{
			Language:           language,
			MissingAsr:         targetAsr.ID,
			MissingAligner:     missingAlignerID,
			AlignerUnsupported: alignerUnsupported,
			Message:            msg,
		}
	}

	route := recognitionRoute{Language: language, Model: chosenAsr.Label, Fallback: fallbackUsed}
	if chosenAsr.OneSub() {
		aligner, switched, neededID, unsupported, ok := pickAligner(prefs, language, downloaded)
		if !ok {
			needed, err := models.ByID(neededID)
			if err != nil {
				return prefs, recognitionRoute{}, err
			}
			msg := locales.ErrRouteAlignerMissing(detectedLanguageName(language), needed.Label)
			if unsupported {
				msg = locales.ErrRouteAlignerUnsupportedMissing(detectedLanguageName(language), needed.Label)
			}
			return prefs, recognitionRoute{}, &missingRouteModelError{
				Language:           language,
				MissingAligner:     needed.ID,
				AlignerUnsupported: unsupported,
				Message:            msg,
			}
		}
		out.Aligner = aligner.ID
		route.Aligner, route.AlignerSwitched = aligner.Label, switched
	}
	if chosenAsr.Cohere() && prefs.CohereRealign {
		aligner, err := models.ByID("omniASR-CTC-300M-v2-hf")
		if err != nil {
			return prefs, recognitionRoute{}, err
		}
		if !downloaded(aligner) {
			return prefs, recognitionRoute{}, &missingRouteModelError{Language: language, MissingAligner: aligner.ID, Message: locales.ErrRouteModelMissing(aligner.Label)}
		}
		route.Aligner = aligner.Label
	}
	out.AsrModel, out.Language = chosenAsr.ID, language
	return out, route, nil
}

// routeRecognition detects the spoken language of source and returns the
// preferences that recognize it: that language and its group's model.
// Detection votes over windows of speech: the language most windows agree
// on wins. Whisper does not tell Cantonese from Chinese and confuses short
// East Asian speech, so SenseVoiceSmall, which names its five languages,
// confirms a Chinese, Japanese or Korean vote when it is downloaded.
// Speech no window majority agrees on goes to SenseVoiceSmall with its own
// language detection, as does a language whose chosen model is missing
// when SenseVoiceSmall recognizes it.
func (t toolset) routeRecognition(ctx context.Context, prefs settings.Settings, source string, step func(recognitionStep)) (settings.Settings, recognitionRoute, error) {
	detector, err := models.ByID(models.LanguageDetector)
	if err != nil {
		return prefs, recognitionRoute{}, err
	}
	detectorDir := t.modelPath(prefs, detector.ID)
	if !detector.FilesPresent(detectorDir) {
		return prefs, recognitionRoute{}, &missingRouteModelError{
			Detector: true,
			Message:  locales.ErrLanguageDetectorNeeded(),
		}
	}
	step(recognitionStep{Stage: "lid"})
	if err = t.verified.Verify(ctx, detector, detectorDir); err != nil {
		return prefs, recognitionRoute{}, err
	}
	scratch, err := os.MkdirTemp(t.worker.Scratch, "lid-")
	if err != nil {
		return prefs, recognitionRoute{}, err
	}
	defer os.RemoveAll(scratch)
	windows, wav, err := t.probeWindows(ctx, source, scratch)
	if err != nil {
		return prefs, recognitionRoute{}, err
	}
	if len(windows) == 0 {
		return prefs, recognitionRoute{}, errors.New(locales.RecognitionNoSpeech())
	}
	votes, err := t.identifyLanguages(ctx, detector, detectorDir, wav, scratch, windows)
	if err != nil {
		return prefs, recognitionRoute{}, err
	}
	language, decided := majority(votes)
	downloaded := func(m models.Model) bool {
		return m.FilesPresent(t.modelPath(prefs, m.ID))
	}
	fallback, fallbackErr := models.ByID(models.FallbackModel)
	if fallbackErr != nil {
		return prefs, recognitionRoute{}, fallbackErr
	}
	fallbackDir := t.modelPath(prefs, fallback.ID)
	senseVoice := downloaded(fallback)
	if decided && senseVoice && (language == "zh" || language == "ja" || language == "ko") {
		tags, err := t.senseVoiceLanguages(ctx, fallback, fallbackDir, wav, scratch, windows)
		if err != nil {
			return prefs, recognitionRoute{}, err
		}
		if confirmed, ok := majority(tags); ok {
			language = confirmed
		}
	}
	return resolveRoute(prefs, language, decided, downloaded)
}

// probeWindows extracts the first probeSeconds of source, or all of it
// when they hold no speech, and returns up to probeWindows speech windows
// of it: the first, middle and last regions, each at most probeWindowMs,
// on the clock of the returned WAV.
func (t toolset) probeWindows(ctx context.Context, source, scratch string) ([]speechRegion, string, error) {
	install := filepath.Join(t.resources, "onesub")
	if value := os.Getenv("ONESUB_ASR_ROOT"); value != "" {
		install = value
	}
	wav := filepath.Join(scratch, "probe.wav")
	for _, whole := range []bool{false, true} {
		args := []string{"-v", "error", "-y", "-i", source, "-map", "0:a:0", "-vn"}
		if !whole {
			args = append(args, "-t", fmt.Sprint(probeSeconds))
		}
		args = append(args, "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav)
		if err := jobs.Run(ctx, jobs.CommandContext(ctx, t.ffmpeg, args...), nil); err != nil {
			return nil, "", apperr.Wrap(locales.ErrAudioExtract(err.Error(), ""), err)
		}
		regions, err := detectSpeech(ctx, install, wav, probeWindowMs)
		if err != nil {
			return nil, "", err
		}
		pcm, err := openPCM(wav)
		if err != nil {
			return nil, "", err
		}
		short := pcm.length/pcmBytesPerMs < probeSeconds*1000
		pcm.Close()
		// The start was the whole recording, or it has speech.
		if len(regions) > 0 || short || whole {
			return pickWindows(regions), wav, nil
		}
	}
	return nil, wav, nil
}

// pickWindows takes the first, middle and last of regions, distinct.
func pickWindows(regions []speechRegion) []speechRegion {
	picked := []speechRegion{}
	seen := map[int]bool{}
	for _, i := range []int{0, len(regions) / 2, len(regions) - 1} {
		if i >= 0 && i < len(regions) && !seen[i] && len(picked) < probeWindows {
			seen[i] = true
			picked = append(picked, regions[i])
		}
	}
	return picked
}

// identifyLanguages runs the language detector on each window. Its CLI
// takes one file a run and prints the language code on stdout.
func (t toolset) identifyLanguages(ctx context.Context, detector models.Model, dir, wav, scratch string, windows []speechRegion) ([]string, error) {
	rel, names, cleanup, err := t.prepareWindows(ctx, detector, dir, wav, scratch, windows)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	cli := filepath.Join(t.sherpaRuntime(), "sherpa-onnx-offline-language-identification.exe")
	votes := []string{}
	for _, name := range names {
		var output strings.Builder
		command := jobs.CommandContext(ctx, cli, "--whisper-encoder="+filepath.ToSlash(filepath.Join(rel, detector.Part("tiny-encoder"))), "--whisper-decoder="+filepath.ToSlash(filepath.Join(rel, detector.Part("tiny-decoder"))), "--num-threads=2", name)
		command.Dir = scratch
		if err = jobs.Run(ctx, command, func(line string) { output.WriteString(strings.TrimSpace(line)) }); err != nil {
			return nil, apperr.Wrap(locales.ErrSherpaRecognition(err.Error(), ""), err)
		}
		language := output.String()
		if language == "" || len(language) > 8 || strings.ContainsAny(language, " {") {
			return nil, errors.New(locales.ErrSherpaOutput())
		}
		votes = append(votes, language)
	}
	return votes, nil
}

// senseVoiceLanguages are the language tags SenseVoiceSmall gives the
// windows when it detects the language itself.
func (t toolset) senseVoiceLanguages(ctx context.Context, model models.Model, dir, wav, scratch string, windows []speechRegion) ([]string, error) {
	rel, names, cleanup, err := t.prepareWindows(ctx, model, dir, wav, scratch, windows)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	command := jobs.CommandContext(ctx, filepath.Join(t.sherpaRuntime(), "sherpa-onnx-offline.exe"), append(sherpaArgs(model, rel, languageAuto), names...)...)
	command.Dir = scratch
	var output strings.Builder
	if err = jobs.Run(ctx, command, func(line string) {
		if strings.HasPrefix(line, "{") {
			output.WriteString(line + "\n")
		}
	}); err != nil {
		return nil, apperr.Wrap(locales.ErrSherpaRecognition(err.Error(), ""), err)
	}
	results, err := subtitle.ParseSherpaResults(output.String())
	if err != nil {
		return nil, err
	}
	tags := []string{}
	for _, r := range results {
		if tag := strings.Trim(r.Lang, "<|>"); tag != "" && r.Text != "" {
			tags = append(tags, tag)
		}
	}
	return tags, nil
}

// prepareWindows writes the windows as WAV files in scratch and mounts the
// model folder there, so the CLI opens only ASCII relative paths.
func (t toolset) prepareWindows(ctx context.Context, model models.Model, dir, wav, scratch string, windows []speechRegion) (string, []string, func(), error) {
	root, remove, err := models.RuntimeRoot(ctx, scratch, map[string]string{model.ID: dir})
	if err != nil {
		return "", nil, nil, err
	}
	cleanup := func() { remove() }
	rel, err := filepath.Rel(scratch, filepath.Join(root, "models", model.ID))
	if err != nil {
		cleanup()
		return "", nil, nil, err
	}
	pcm, err := openPCM(wav)
	if err != nil {
		cleanup()
		return "", nil, nil, err
	}
	defer pcm.Close()
	names := []string{}
	for i, window := range windows {
		name := fmt.Sprintf("window-%d.wav", i)
		if err = pcm.write(filepath.Join(scratch, name), window); err != nil {
			cleanup()
			return "", nil, nil, err
		}
		names = append(names, name)
	}
	return rel, names, cleanup, nil
}

// majority is the value more than half of votes agree on.
func majority(votes []string) (string, bool) {
	counts := map[string]int{}
	for _, v := range votes {
		counts[v]++
		if counts[v]*2 > len(votes) {
			return v, true
		}
	}
	return "", false
}
