package main

import (
	"context"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// recognize invokes the chosen model's CLI: OneAsr, or sherpa-onnx. The CLI
// remains the ASR/aligner authority; there is no replacement recognition
// implementation in the UI.
// Its result replaces the subtitles, so unsaved files are offered first.
func (a *NativeApp) recognize() {
	a.recognizeWithTranslation(false)
}

func (a *NativeApp) recognizeWithTranslation(translate bool, continuing ...bool) {
	if a.workbenchBusy() || a.snapshot == nil || a.snapshot.Manifest.MediaPath == "" {
		return
	}
	if translate {
		a.commitProviderModelInput()
	}
	if translate && (a.settings.ProviderURL == "" || a.settings.ProviderModel == "") {
		a.settingsOpen, a.settingsTab = true, 2
		return
	}
	source := a.snapshot.Manifest.MediaPath
	t := a.toolset()
	if a.settings.RecognitionMode == recognitionRouted {
		if detector, err := models.ByID(models.LanguageDetector); err != nil {
			a.showError(locales.ActionRecognize(), err.Error())
			return
		} else if !detector.FilesPresent(t.modelPath(a.settings, detector.ID)) {
			missing := &missingRouteModelError{Detector: true, Message: locales.ErrLanguageDetectorNeeded()}
			a.routePrompt = missing
			a.showError(locales.ActionRecognize(), missing.Message)
			return
		}
	} else if _, _, err := t.recognitionModels(a.settings); err != nil {
		// Missing models open the settings that get them.
		if err.Error() == locales.ErrModelsNeeded() {
			a.settingsOpen = true
			a.settingsTab = 1
		}
		if isCohereConfigError(err) {
			a.maybeAutoExpandCohereSettings()
		}
		a.showError(locales.ActionRecognize(), err.Error())
		return
	}
	if _, _, err := a.settings.CorrectionPhase(); err != nil {
		a.showError(locales.ActionRecognize(), err.Error())
		return
	}
	if a.guardUnsaved(func() { a.recognizeWithTranslation(translate) }) {
		return
	}
	if !a.rememberProcessing("recognize", translate) {
		return
	}
	prefs, style, aspect := a.recognitionPreferences(), a.currentStyle, a.frameAspect
	a.recognitionRunning = true
	a.recognitionStarted = time.Now()
	a.recognitionStep, a.recognitionRoute = recognitionStep{Stage: "verify"}, recognitionRoute{}
	a.pausePlayback()
	a.runTimed(timingRecognition, len(continuing) > 0 && continuing[0], locales.ActionRecognize(), func(ctx context.Context) (func(), error) {
		recognized, err := t.recognizeDocument(ctx, prefs, source, a.recognitionStepChanged)
		if err != nil {
			if isCohereConfigError(err) {
				return func() { a.maybeAutoExpandCohereSettings() }, err
			}
			return nil, err
		}
		defer recognized.Cleanup()
		apply, err := a.finishRecognition(ctx, source, recognized.Path, recognized.Words, prefs, style, aspect, &recognized.Document)
		if err != nil {
			return apply, err
		}
		return func() {
			apply()
			a.reportCorrection(recognized)
		}, nil
	})
}

// reportCorrection adds the correction count to the recognition status and
// keeps an early stop visible until the next recognition replaces it.
func (a *NativeApp) reportCorrection(r recognitionResult) {
	if r.Corrected > 0 {
		a.status += locales.ListSeparator() + locales.CorrectionApplied(r.Corrected)
	}
	if r.Warning != "" {
		a.showError("correction", r.Warning)
	} else {
		a.clearError("correction")
	}
}

func boundedText(data []byte) string {
	if len(data) > 2000 {
		data = data[len(data)-2000:]
	}
	return strings.TrimSpace(string(data))
}

// translate starts a translation at once. Without a service or model it
// opens the settings that set them instead.
func (a *NativeApp) translate() {
	if a.workbenchBusy() || a.snapshot == nil {
		return
	}
	if !a.commitEdit(true) {
		return
	}
	a.commitProviderModelInput()
	a.reloadTranslationProfiles()
	if a.settings.ProviderURL == "" || a.settings.ProviderModel == "" {
		a.settingsOpen = true
		a.settingsTab = 2
		return
	}
	a.startTranslation()
}
func (a *NativeApp) compose() {
	if a.snapshot == nil || a.snapshot.Manifest.MediaPath == "" {
		return
	}
	if !a.commitEdit(true) {
		return
	}
	a.composeScope = composeScopeWorkbench
	a.composeOpen = true
}

func (a *NativeApp) openEditExport() {
	if a.composeSlotBusy() || !a.commitEdit(true) {
		return
	}
	a.initProduction()
	a.composeScope = composeScopeEdit
	a.composeOpen = true
}

func (a *NativeApp) deliverHasVideoTarget() bool {
	p := &a.production
	for _, id := range p.graph.Targets {
		if n := p.node(id); n != nil && isVideoOutputNodeKind(n.Kind) {
			return true
		}
	}
	return false
}

func (a *NativeApp) openDeliverExport() {
	if a.composeSlotBusy() || !a.commitEdit(true) {
		return
	}
	a.initProduction()
	if !a.deliverHasVideoTarget() {
		a.executeProduction(true)
		return
	}
	a.composeScope = composeScopeDeliver
	a.composeOpen = true
}
