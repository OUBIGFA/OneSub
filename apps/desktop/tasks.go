package main

import (
	"context"
	"errors"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

func (a *NativeApp) run(label string, work func(context.Context) (func(), error)) {
	a.runTimed(timingNone, false, label, work)
}

// A new operation replaces its module's previous result. Explicit continuation
// adds only a new execution interval, leaving every other module unchanged.
func (a *NativeApp) runTimed(module taskModule, continuing bool, label string, work func(context.Context) (func(), error)) {
	if a.busy {
		return
	}
	if !a.commitEdit(true) {
		return
	}
	a.busy = true
	a.clearError(label)
	a.clearTaskError()
	a.status = label
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	var clock *taskTiming
	if module != timingNone {
		var previous time.Duration
		if continuing && a.taskTimes[module] != nil {
			previous = a.taskTimes[module].duration(time.Now())
		}
		clock = &taskTiming{started: time.Now(), elapsed: previous}
		a.taskTimes[module], a.activeTaskTiming = clock, clock
		ctx = context.WithValue(ctx, taskTimingKey{}, clock)
	}
	go func() {
		apply, err := work(ctx)
		if clock != nil {
			clock.stop(time.Now())
		}
		cancel()
		a.dispatchUI(func() { a.finishTask(label, apply, err) })
	}()
}

// finishTask reconciles worker results on the UI thread before exit or update.
func (a *NativeApp) finishTask(label string, apply func(), err error) {
	// Finalize before apply: recognition may start translation from this
	// callback, and the next module must not extend the completed ASR clock.
	if a.activeTaskTiming != nil {
		a.activeTaskTiming.stop(time.Now())
		a.activeTaskTiming = nil
	}
	a.busy = false
	if a.composeCancel == nil {
		a.composeRunning, a.composeInBackground, a.compressRunning, a.audioExtractRunning = false, false, false, false
		a.sizeExportRunning = false
	}
	a.recognitionRunning = false
	a.cancel = nil
	a.settleTask(label, apply, err)
}

// runCompose runs video export, compression, audio extraction, timeline export,
// and delivery export in their own task slot. Because inputs are frozen before
// launch, editing subtitles, cutting on the timeline, adjusting track heights,
// dubbing, and editing nodes all stay interactive without blocking one another.
func (a *NativeApp) runCompose(module taskModule, label string, work func(context.Context) (func(), error)) {
	if a.composeCancel != nil {
		return
	}
	if !a.commitEdit(true) {
		return
	}
	a.clearError(label)
	a.clearTaskError()
	a.status = label
	ctx, cancel := context.WithCancel(context.Background())
	a.composeCancel = cancel
	var clock *taskTiming
	if module != timingNone {
		clock = &taskTiming{started: time.Now()}
		a.taskTimes[module], a.composeTaskTiming = clock, clock
		ctx = context.WithValue(ctx, taskTimingKey{}, clock)
	}
	go func() {
		apply, err := work(ctx)
		if clock != nil {
			clock.stop(time.Now())
		}
		cancel()
		a.dispatchUI(func() { a.finishCompose(label, apply, err) })
	}()
}

func (a *NativeApp) finishCompose(label string, apply func(), err error) {
	if a.composeTaskTiming != nil {
		a.composeTaskTiming.stop(time.Now())
		a.composeTaskTiming = nil
	}
	a.composeRunning, a.composeInBackground, a.compressRunning, a.audioExtractRunning = false, false, false, false
	a.sizeExportRunning = false
	a.composeCancel = nil
	a.stemRunning = false
	a.settleTask(label, apply, err)
}

func (a *NativeApp) cancelCompose() {
	if a.composeCancel != nil {
		a.composeCancel()
	} else if a.composeRunning && a.cancel != nil {
		a.cancel()
	}
}

func (a *NativeApp) composeCanCancel() bool {
	return a.composeCancel != nil || (a.composeRunning && a.cancel != nil)
}

// runEdit runs Edit-workspace async tasks (importing media, stickers, silence
// detection, cover generation) in their own task slot so Subtitle translation,
// video export, Dubbing and Nodes never block Edit.
func (a *NativeApp) runEdit(label string, work func(context.Context) (func(), error)) {
	if a.editTaskCancel != nil {
		return
	}
	a.editTaskRunning = true
	a.clearError(label)
	a.clearTaskError()
	a.status = label
	ctx, cancel := context.WithCancel(context.Background())
	a.editTaskCancel = cancel
	go func() {
		apply, err := work(ctx)
		cancel()
		a.dispatchUI(func() {
			a.editTaskRunning, a.editTaskCancel = false, nil
			a.settleTask(label, apply, err)
		})
	}()
}

// runVoice runs Dubbing-workspace async tasks (audition, reference voice clone,
// dubbing synthesis) independently of Subtitles, Edit, Nodes, and Compose.
func (a *NativeApp) runVoice(label string, work func(context.Context) (func(), error)) {
	if a.voiceTaskCancel != nil {
		return
	}
	a.voiceTaskRunning = true
	a.clearError(label)
	a.clearTaskError()
	a.status = label
	ctx, cancel := context.WithCancel(context.Background())
	a.voiceTaskCancel = cancel
	go func() {
		apply, err := work(ctx)
		cancel()
		a.dispatchUI(func() {
			a.voiceTaskRunning, a.voiceTaskCancel = false, nil
			a.settleTask(label, apply, err)
		})
	}()
}

// runNodes runs Node-workspace DAG executions (single node, from node, stale,
// selected, or full graph) in their own task slot so every other workspace
// stays responsive.
func (a *NativeApp) runNodes(label string, work func(context.Context) (func(), error)) {
	if a.nodeTaskCancel != nil {
		return
	}
	a.nodeTaskRunning = true
	a.clearError(label)
	a.clearTaskError()
	a.status = label
	ctx, cancel := context.WithCancel(context.Background())
	a.nodeTaskCancel = cancel
	go func() {
		apply, err := work(ctx)
		cancel()
		a.dispatchUI(func() {
			a.nodeTaskRunning, a.nodeTaskCancel = false, nil
			a.nodeRunningIDs = nil
			a.settleTask(label, apply, err)
		})
	}()
}

// runTranslation runs a subtitle translation in its own task slot, beside
// the general one. The other workspaces keep working; only actions that
// change the workbench subtitles wait for it (workbenchBusy).
func (a *NativeApp) runTranslation(continuing bool, label string, work func(context.Context) (func(), error)) {
	if a.translationCancel != nil || !a.commitEdit(true) {
		a.translationRunning = a.translationCancel != nil
		return
	}
	a.translationRunning = true
	a.clearError(label)
	a.clearTaskError()
	a.status = label
	ctx, cancel := context.WithCancel(context.Background())
	a.translationCancel = cancel
	var previous time.Duration
	if continuing && a.taskTimes[timingTranslation] != nil {
		previous = a.taskTimes[timingTranslation].duration(time.Now())
	}
	clock := &taskTiming{started: time.Now(), elapsed: previous}
	a.taskTimes[timingTranslation] = clock
	ctx = context.WithValue(ctx, taskTimingKey{}, clock)
	go func() {
		apply, err := work(ctx)
		clock.stop(time.Now())
		cancel()
		a.dispatchUI(func() { a.finishTranslation(label, apply, err) })
	}()
}

func (a *NativeApp) finishTranslation(label string, apply func(), err error) {
	if a.taskTimes[timingTranslation] != nil {
		a.taskTimes[timingTranslation].stop(time.Now())
	}
	if err != nil && a.translationLive != nil {
		a.translationLive.stopped = err.Error()
		if errors.Is(err, context.Canceled) {
			a.translationLive.stopped = locales.StatusCancelled()
		}
	}
	a.translationRunning, a.translationCancel = false, nil
	a.settleTask(label, apply, err)
}

// workbenchBusy reports a task that mutates the workbench subtitles or project
// store (recognition, project load/save, subtitle batch edit, translation).
// Independent video export, Edit, Dubbing, and Node tasks never block it.
func (a *NativeApp) workbenchBusy() bool { return a.busy || a.translationRunning }

// anyTaskRunning reports whether any workspace background task is active
// (used for exit prompts and automatic update deferral).
func (a *NativeApp) anyTaskRunning() bool {
	return a.busy || a.translationRunning || a.composeRunning || a.editTaskRunning || a.voiceTaskRunning || a.nodeTaskRunning || a.sound.busy()
}

// editActionBusy reports whether an async Edit-workspace operation is active.
// Synchronous timeline/inspector edits (track height resize, clip trim, color,
// keyframes, markers, mute/solo/lock, etc.) never depend on this.
func (a *NativeApp) editActionBusy() bool { return a.editTaskRunning }

// voiceActionBusy reports whether a Dubbing-workspace synthesis/audition task is active.
func (a *NativeApp) voiceActionBusy() bool { return a.voiceTaskRunning }

// nodeActionBusy reports whether a Node-workspace execution task is active.
func (a *NativeApp) nodeActionBusy() bool { return a.nodeTaskRunning }

// composeSlotBusy reports whether the video export/compression slot is active.
func (a *NativeApp) composeSlotBusy() bool { return a.composeRunning || a.composeCancel != nil }

// cancelAllWorkspaceTasks cancels every active background slot on quit.
func (a *NativeApp) cancelAllWorkspaceTasks() {
	if a.sound.cancel != nil {
		a.sound.cancel()
	}
	if a.cancel != nil {
		a.cancel()
	}
	a.cancelTranslation()
	a.cancelCompose()
	if a.editTaskCancel != nil {
		a.editTaskCancel()
	}
	if a.voiceTaskCancel != nil {
		a.voiceTaskCancel()
	}
	if a.nodeTaskCancel != nil {
		a.nodeTaskCancel()
	}
}

func (a *NativeApp) cancelTranslation() {
	if a.translationCancel != nil {
		a.translationCancel()
	}
}

// settleTask reconciles a finished task's result and error on the UI thread.
func (a *NativeApp) settleTask(label string, apply func(), err error) {
	if err == nil {
		a.clearError(label)
		a.status = ""
		if apply != nil {
			a.status = locales.StatusDone()
		}
	}
	// A worker may have committed part of its result before a later error or
	// cancellation. Reconcile it, then keep the failure as the final status.
	if apply != nil {
		apply()
	}
	if errors.Is(err, context.Canceled) {
		a.status = locales.StatusCancelled()
	} else if err != nil {
		var missing *missingRouteModelError
		if errors.As(err, &missing) {
			a.routePrompt = missing
			a.showValidationError(label, err, func() error { return a.checkMissingRoute(missing) })
		} else {
			a.showError(label, err.Error())
		}
		a.errorFromTask = true
		a.status = locales.StatusFailed()
	}
	if a.anyTaskRunning() {
		return
	}
	if a.quitAfterTask {
		if !a.hasActiveModelDownloads() {
			a.quitAfterTask = false
			a.requestExit()
		}
	} else if !a.hasActiveModelDownloads() {
		a.installAutomaticUpdate()
	}
}
