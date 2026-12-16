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
		a.win.Update(func() { a.finishTask(label, apply, err) })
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
	a.composeRunning, a.composeInBackground, a.compressRunning, a.audioExtractRunning = false, false, false, false
	a.sizeExportRunning = false
	a.recognitionRunning = false
	a.cancel = nil
	a.settleTask(label, apply, err)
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
		a.win.Update(func() { a.finishTranslation(label, apply, err) })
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

// workbenchBusy reports a task that the workbench subtitles wait for: the
// general task or a translation.
func (a *NativeApp) workbenchBusy() bool { return a.busy || a.translationRunning }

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
		}
		a.showError(label, err.Error())
		a.errorFromTask = true
		a.status = locales.StatusFailed()
	}
	if a.busy || a.translationRunning {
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
