package main

import (
	"slices"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// A success only dismisses an error from the same operation. Independent
// background successes (settings autosave, player polling) must not erase an
// unrelated failure, and elapsed time does not dismiss it either.
func (a *NativeApp) showError(scope, message string) {
	if message == "" {
		a.clearError(scope)
		return
	}
	a.errorScope, a.errorText, a.errorFromTask, a.errorCheck = scope, message, false, nil
}

func (a *NativeApp) clearError(scopes ...string) {
	if a.errorScope != "" && slices.Contains(scopes, a.errorScope) {
		a.errorText, a.errorScope, a.errorFromTask, a.errorCheck = "", "", false, nil
		if a.status == locales.StatusFailed() {
			a.status = ""
		}
	}
}

// Recheck local prerequisites when the user changes them. Never start a
// task, contact a service, or repeat a failed write to test for recovery.
func (a *NativeApp) showValidationError(scope string, err error, check func() error) {
	a.showError(scope, err.Error())
	a.errorCheck = check
}

func (a *NativeApp) recheckError() {
	if a.errorCheck == nil {
		return
	}
	if err := a.errorCheck(); err != nil {
		a.errorText = err.Error()
	} else {
		a.clearError(a.errorScope)
	}
}

// Queues, settings, and downloads outlive the open project.
func (a *NativeApp) clearProjectErrors() {
	a.clearProxyError()
	a.clearError("project", "player", "preview", "timeline-preview", "edit", "import", "structure",
		"speakers", "correction", "translation-recovery", "monitor", "replace-media",
		"checkpoint", "compound", "compose-report", "output-folder", "recognition-save", "translation-save",
		locales.ActionRecognize(), locales.ActionTranslate(), locales.ActionCompose(),
		locales.StudioGenerate(), locales.StudioExportTargets(), locales.SizeExportTitle(),
		locales.TaskImport(), locales.TaskSaveSubtitles(), locales.ProjectOpen(), locales.ProjectSaveAs())
}

// A failed task's message describes a finished attempt. Starting the next
// task, with another provider or another input, supersedes it, so it must
// not stay on screen beside a run that is working.
func (a *NativeApp) clearTaskError() {
	if a.errorFromTask {
		a.clearError(a.errorScope)
	}
}
