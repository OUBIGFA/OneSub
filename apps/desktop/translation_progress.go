package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// translationLive is what a running translation has shown so far: its
// stage, the subtitles being translated and each one's text as the model
// writes it.
type translationLive struct {
	stage                   string // translator stages, then "check"
	done, total             int
	units                   []subtitle.Cue
	texts                   map[int]string
	final                   map[int]bool
	thinking, retry         string
	requests, input, output int
	latest                  int // the row last written to
	shown                   int // the row the list last followed
	list                    rowNavigation
	started                 time.Time
	stopped, model          string
	resume                  *translator.ResumeState
	selected, locate        int
	elapsed                 time.Duration // last durable execution interval; excludes interruption wait
	revision                uint64        // invalidates diagnostics after a streamed update
}

func newTranslationLive() *translationLive {
	return &translationLive{texts: map[int]string{}, final: map[int]bool{}, latest: -1, shown: -1, selected: -1, locate: -1, started: time.Now()}
}

func (l *translationLive) apply(ev translator.Event) {
	l.revision++
	if ev.Resume != nil {
		r := *ev.Resume
		r.Completed = map[int]string{}
		for i, text := range ev.Resume.Completed {
			r.Completed[i] = text
		}
		l.resume = &r
	}
	// Any sign of progress means the service answers again: a retry note
	// from an earlier failed request no longer describes the run.
	progressed := ev.Stage != l.stage || ev.Done > l.done || len(ev.Updates) > 0 || ev.Thinking != ""
	if ev.Stage != "" && ev.Stage != l.stage {
		l.thinking = ""
		l.started = time.Now()
	}
	l.stage, l.done, l.total = ev.Stage, ev.Done, ev.Total
	l.requests, l.input, l.output = ev.Requests, ev.Input, ev.Output
	if ev.Units != nil {
		l.units = ev.Units
	}
	for _, u := range ev.Updates {
		l.texts[u.Index] = u.Text
		l.final[u.Index] = u.Final
		if l.resume != nil && u.Final {
			l.resume.Completed[u.Index] = u.Text
		}
		l.latest = max(l.latest, u.Index)
	}
	if ev.Thinking != "" {
		l.thinking = ev.Thinking
	}
	if ev.Retry != "" {
		l.retry = ev.Retry
	} else if progressed {
		l.retry = ""
	}
}

// label says the stage a translation is in, with its count.
func (l *translationLive) label() string {
	switch l.stage {
	case "analyze":
		return locales.TranslationAnalyzing()
	case "segment":
		return locales.TranslationSegmenting(l.done, l.total)
	case "translate":
		return locales.TranslationProgress(l.done, l.total)
	case "check":
		return locales.TranslationChecking()
	}
	return locales.TranslationAnalyzing()
}

type translationStepState int

const (
	translationStepPending translationStepState = iota
	translationStepActive
	translationStepDone
	translationStepStopped
)

type translationPipelineStep struct {
	id    string
	icon  string
	title string
	state translationStepState
}

func (a *NativeApp) translationUsesSenseGroups() bool {
	if a.translationTask != nil {
		return a.translationTask.Config.OptimizeTimeline
	}
	if a.translationLive != nil && (a.translationLive.stage == "analyze" || a.translationLive.stage == "segment") {
		return true
	}
	return a.settings.OptimizeTimeline
}

func translationStageIndex(stage string) int {
	switch stage {
	case "analyze":
		return 0
	case "segment":
		return 1
	case "translate":
		return 2
	case "check":
		return 3
	default:
		return 0
	}
}

func (l *translationLive) pipelineSteps() ([]translationPipelineStep, int) {
	defs := []struct {
		id, icon, title string
	}{
		{"analyze", "scroll-text", locales.TranslationStageAnalyze()},
		{"segment", "scissors", locales.TranslationStageSegment()},
		{"translate", "languages", locales.TranslationStageTranslate()},
		{"check", "list-checks", locales.TranslationStageCheck()},
	}
	active := translationStageIndex(l.stage)
	steps := make([]translationPipelineStep, len(defs))
	for i, d := range defs {
		state := translationStepPending
		switch {
		case i < active:
			state = translationStepDone
		case i == active && l.stopped != "":
			state = translationStepStopped
		case i == active:
			state = translationStepActive
		}
		steps[i] = translationPipelineStep{id: d.id, icon: d.icon, title: d.title, state: state}
	}
	return steps, active
}

func (l *translationLive) barFraction() float64 {
	fraction := l.progress()
	if fraction == 0 && l.stopped == "" {
		return -1
	}
	return fraction
}

func (a *NativeApp) translationActionButton(stopped bool) {
	if stopped {
		stylePrimaryDisabled(lobePrimaryButton(locales.TranslationResume()), a.workbenchBusy()).OnClick(viewAction(a.retryTranslation))
		return
	}
	lobeButton(locales.ActionCancelTask()).Disabled(a.translationCancel == nil).OnClick(viewAction(a.cancelTranslation))
}

func translationStageBadge(size, iconPx, radius float32, iconName string, stopped bool) {
	look := studioColors()
	bg, fg := look.selected, s.Palette.Accent
	if stopped {
		bg, fg, iconName = s.Palette.Surface, s.Palette.Warning, "triangle-alert"
	}
	ui.Box().Style(s.Width(em(size)), s.Height(em(size)), s.Radius(em(radius)), s.Background(bg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		ui.Icon(icons[iconName]).Style(s.Width(em(iconPx)), s.Height(em(iconPx)), s.TextColor(fg))
	})
}

func (l *translationLive) liveActivityContent() {

	switch {
	case l.stopped != "":
		ui.Column().Style(s.Gap(em(4)), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
				ui.Icon(icons["triangle-alert"]).Style(s.Width(em(14)), s.Height(em(14)), s.TextColor(s.Palette.Warning), s.NoShrink(true))
				ui.Text(l.stopped).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.Warning), s.Grow(1), s.MinWidth(0))
			})
			muted(locales.TranslationResumeNote()).Style(s.FontSize(em(captionSize)))
		})
	case l.retry != "":
		ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
			ui.Icon(icons["rotate-cw"]).Style(s.Width(em(14)), s.Height(em(14)), s.TextColor(s.Palette.Warning), s.NoShrink(true))
			ui.Text(l.retry).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.Warning), s.Grow(1), s.MinWidth(0))
		})
	case l.thinking != "":
		elidedText(locales.TranslationThinking(l.thinking)).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted))
	default:
		muted(locales.TranslationWaiting(max(0, int(time.Since(l.started).Seconds())))).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"))
		restartViewAfter(time.Second)
	}
}

// translationProgressView takes the list's place while a translation runs:
// its stage, progress and use of the service, the model's reasoning when it
// shows any, and every subtitle with its translation as it is written. The
// project's subtitles are left alone until the whole file is translated and
// checked.
func (a *NativeApp) translationProgressView() {
	c := ui.Current()
	width := c.Size().Get().Width
	height := c.Size().Get().Height
	a.translationProgressViewAtSize(width, height)
}

func (a *NativeApp) translationProgressViewAtWidth(width float32) {
	c := ui.Current()
	height := c.Size().Get().Height
	a.translationProgressViewAtSize(width, height)
}

func (a *NativeApp) translationProgressViewAtSize(width, height float32) {
	l := a.translationLive
	senseGroups := a.translationUsesSenseGroups()
	steps, active := l.pipelineSteps()
	if len(l.units) == 0 {
		a.translationPreTableView(width, height, l, senseGroups, steps, active)
		return
	}
	a.translationStreamingHeader(width, height, l, senseGroups, steps, active)
	separator()
	if l.stopped != "" {
		// Review interrupted rows without bringing back the editing toolbar.
		a.subtitleProblemSummary()
	}
	a.translationStreamingTable(width, l)
}

func (a *NativeApp) translationPreTableView(width, height float32, l *translationLive, senseGroups bool, steps []translationPipelineStep, active int) {
	c := ui.Current()
	t := c.Theme()
	model := l.model
	if task := a.translationTask; task != nil && task.Config.Rebuild != nil && (l.stage == "analyze" || l.stage == "segment") {
		model = task.Config.Rebuild.Model
	}
	look := studioColors()
	compact := width < em(420) || height < em(440)
	stopped := l.stopped != ""
	label := l.label()
	if stopped {
		label = locales.TranslationInterrupted()
	}
	fraction := l.progress()
	barFraction := l.barFraction()
	activeIcon := steps[active].icon

	padY, padX := float32(24), float32(24)
	tierGap, stepPad := float32(20), float32(16)
	circleSize, circleIcon, connMinH := float32(28), float32(14), float32(16)
	badgeSize, badgeIcon, badgeRadius := float32(36), float32(18), float32(12)
	titleSize := float32(headingSize)
	heroMinWidth := float32(180)
	if compact {
		padY, padX = 8, 16
		tierGap, stepPad = 8, 6
		circleSize, circleIcon, connMinH = 24, 12, 4
		badgeSize, badgeIcon, badgeRadius = 32, 16, 10
		titleSize = groupHeadingSize
		heroMinWidth = 120
	}

	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(em(padY), em(padX)), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(em(520)), s.Gap(em(tierGap))).Label(locales.TranslationRunning()).Children(func() {
				// Tier 1: Hero Header Row
				ui.Row().Style(s.Gap(em(12)), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true)).Children(func() {
					ui.Row().Style(s.Gap(em(12)), s.Align(s.Center), s.Grow(1), s.MinWidth(em(heroMinWidth))).Children(func() {
						translationStageBadge(badgeSize, badgeIcon, badgeRadius, activeIcon, stopped)
						ui.Column().Style(s.Gap(em(4)), s.Grow(1), s.MinWidth(0)).Children(func() {
							ui.Text(label).Role(ui.RoleHeading).Level(2).Style(s.FontSize(em(titleSize)), s.FontWeight(600), s.FontFeatures("tnum"))
							subLabel := l.label()
							if senseGroups && (!stopped || compact) {
								subLabel = locales.TranslationStepProgress(active+1, len(steps))
							}
							muted(subLabel).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"))
						})
					})
					ui.Row().Style(s.NoShrink(true)).Children(func() {
						a.translationActionButton(stopped)
					})
				})

				// Tier 2: Progress Row
				ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
					lobeProgress(barFraction).Style(s.Grow(1)).Label(label)
					if fraction >= 0 && l.total > 0 {
						ui.Text(locales.Percent(100*fraction)).Style(s.FontSize(em(bodySize)), s.FontWeight(600), s.FontFeatures("tnum"), s.NoShrink(true))
					}
				})

				// Tier 3: 4-Step Vertical Pipeline (or plain live activity)
				if senseGroups {
					separator()
					ui.Column().Style(s.Gap(0)).Children(func() {
						for i, step := range steps {
							step := step
							isLast := i == len(steps)-1
							ui.Row().Key(step.id).Style(s.Gap(em(12)), s.Align(s.Stretch)).Children(func() {
								ui.Column().Style(s.Width(em(circleSize)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
									circle := ui.Box().Style(s.Width(em(circleSize)), s.Height(em(circleSize)), s.Radius(em(circleSize/2)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
									switch step.state {
									case translationStepDone:
										circle.Style(s.Background(look.selected)).Children(func() {
											ui.Icon(icons[step.icon]).Style(s.Width(em(circleIcon)), s.Height(em(circleIcon)), s.TextColor(s.Palette.Accent))
										})
									case translationStepActive:
										circle.Style(s.Background(s.Palette.Accent)).Children(func() {
											ui.Icon(icons[step.icon]).Style(s.Width(em(circleIcon)), s.Height(em(circleIcon)), s.TextColor(s.Palette.AccentText))
										})
									case translationStepStopped:
										circle.Style(s.Background(s.Palette.Surface)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Warning)).Children(func() {
											ui.Icon(icons["triangle-alert"]).Style(s.Width(em(circleIcon)), s.Height(em(circleIcon)), s.TextColor(s.Palette.Warning))
										})
									default:
										circle.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
											ui.Text(fmt.Sprint(i+1)).Style(s.FontSize(em(captionSize)), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
										})
									}
									if !isLast {
										lineColor := look.hairline
										if step.state == translationStepDone {
											lineColor = s.Palette.Accent
										}
										ui.Box().Style(s.Width(1), s.Grow(1), s.MinHeight(em(connMinH)), s.Margin(em(4), 0), s.Background(lineColor))
									}
								})

								bottomPad := stepPad
								if isLast {
									bottomPad = 0
								}
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(em(4)), s.Padding(em(4), 0, em(bottomPad), 0)).Children(func() {
									ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
										title := ui.Text(step.title).Style(s.FontSize(em(bodySize)))
										switch step.state {
										case translationStepActive, translationStepStopped:
											title.Style(s.FontWeight(600))
										case translationStepPending:
											title.Style(s.TextColor(s.Palette.TextMuted))
										}
										switch step.state {
										case translationStepDone:
											muted(locales.TranslationStepDone()).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoShrink(true))
										case translationStepActive:
											statusText := locales.TranslationStepRunning()
											if l.total > 0 {
												statusText = fmt.Sprintf("%d / %d", l.done, l.total)
											}
											ui.Text(statusText).Style(s.FontSize(em(captionSize)), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(navigationInk(t)), s.NoShrink(true))
										case translationStepStopped:
											ui.Text(locales.TranslationStepStopped()).Style(s.FontSize(em(captionSize)), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(s.Palette.Warning), s.NoShrink(true))
										}
									})
									if step.state == translationStepActive || step.state == translationStepStopped {
										l.liveActivityContent()
									}
								})
							})
						}
					})
				} else {
					separator()
					l.liveActivityContent()
				}

				// Tier 4: Quiet Telemetry Footer
				separator()
				ui.Row().Style(s.GapX(em(16)), s.GapY(em(8)), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					if model != "" {
						ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.MinWidth(0)).Children(func() {
							ui.Icon(icons["server"]).Style(s.Width(em(14)), s.Height(em(14)), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							elidedText(model).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted)).Tooltip(model)
						})
					}
					muted(locales.TranslationUsage(l.requests, l.input, l.output)).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoShrink(true))
				})
			})
		})
	})
}

func (a *NativeApp) translationStreamingHeader(width, height float32, l *translationLive, senseGroups bool, steps []translationPipelineStep, active int) {

	look := studioColors()
	compact := width < em(500)
	compactActions := width < em(380) || height < em(440)
	stopped := l.stopped != ""
	label := l.label()
	if stopped {
		label = locales.TranslationInterrupted()
	}
	fraction := l.progress()
	barFraction := l.barFraction()
	activeIcon := steps[active].icon

	padY, padX, rowGap := float32(12), float32(16), float32(8)
	if compact {
		padY, padX, rowGap = 8, 12, 4
	}

	ui.Column().Style(s.Padding(em(padY), em(padX)), s.Gap(em(rowGap)), s.NoShrink(true)).Label(locales.TranslationRunning()).Children(func() {
		// Row 1: Stage badge, title and Cancel / Continue action
		ui.Row().Style(s.Gap(em(12)), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
				translationStageBadge(24, 14, 8, activeIcon, stopped)
				ui.Text(label).Style(s.FontSize(em(groupHeadingSize)), s.FontWeight(600), s.FontFeatures("tnum"), s.Grow(1), s.MinWidth(0))
			})
			if !(compactActions && stopped) {
				ui.Row().Style(s.NoShrink(true)).Children(func() {
					a.translationActionButton(stopped)
				})
			}
		})

		// Row 2: Compact 4-step trail when sense-group timing rebuild is enabled
		if senseGroups {
			showConnectors := width >= em(320)
			ui.Row().Style(s.GapX(em(8)), s.GapY(em(4)), s.Wrap(true), s.Align(s.Center)).Children(func() {
				for i, step := range steps {
					step := step
					showTitle := !compact || step.state == translationStepActive || step.state == translationStepStopped
					stepRow := ui.Row().Key(step.id).Style(s.Gap(em(4)), s.Align(s.Center), s.NoShrink(true)).Tooltip(step.title)
					if !showTitle {
						stepRow.Label(step.title)
					}
					stepRow.Children(func() {
						circle := ui.Box().Style(s.Width(em(20)), s.Height(em(20)), s.Radius(em(10)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
						switch step.state {
						case translationStepDone:
							circle.Style(s.Background(look.selected)).Children(func() {
								ui.Icon(icons[step.icon]).Style(s.Width(em(12)), s.Height(em(12)), s.TextColor(s.Palette.Accent))
							})
						case translationStepActive:
							circle.Style(s.Background(s.Palette.Accent)).Children(func() {
								ui.Icon(icons[step.icon]).Style(s.Width(em(12)), s.Height(em(12)), s.TextColor(s.Palette.AccentText))
							})
						case translationStepStopped:
							circle.Style(s.Background(s.Palette.Surface)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Warning)).Children(func() {
								ui.Icon(icons["triangle-alert"]).Style(s.Width(em(12)), s.Height(em(12)), s.TextColor(s.Palette.Warning))
							})
						default:
							circle.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
								ui.Icon(icons[step.icon]).Style(s.Width(em(12)), s.Height(em(12)), s.TextColor(s.Palette.TextMuted))
							})
						}
						if showTitle {
							stepTitle := ui.Text(step.title).Style(s.FontSize(em(captionSize)), s.SingleLine(true))
							if step.state == translationStepActive || step.state == translationStepStopped {
								stepTitle.Style(s.FontWeight(600))
							} else {
								stepTitle.Style(s.TextColor(s.Palette.TextMuted))
							}
						}
					})
					if showConnectors && i < len(steps)-1 {
						lineColor := look.hairline
						if step.state == translationStepDone {
							lineColor = s.Palette.Accent
						}
						ui.Box().Style(s.Height(1), s.Grow(1), s.MinWidth(em(12)), s.MaxWidth(em(32)), s.Background(lineColor))
					}
				}
			})
		}

		// Row 3: Progress bar + numeric percentage
		ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
			lobeProgress(barFraction).Style(s.Grow(1)).Label(label)
			if fraction >= 0 && l.total > 0 {
				ui.Text(locales.Percent(100*fraction)).Style(s.FontSize(em(captionSize)), s.FontWeight(600), s.FontFeatures("tnum"), s.NoShrink(true))
			}
		})

		// Row 4: Live note / error on left, model + token telemetry on right
		ui.Row().Style(s.GapX(em(12)), s.GapY(em(4)), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(em(4)), s.Align(s.Center), s.Grow(1), s.MinWidth(em(120))).Children(func() {
				switch {
				case stopped:
					ui.Icon(icons["triangle-alert"]).Style(s.Width(em(14)), s.Height(em(14)), s.TextColor(s.Palette.Warning), s.NoShrink(true))
					elidedText(l.stopped).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.Warning)).Tooltip(l.stopped + "\n" + locales.TranslationResumeNote())
				case l.retry != "":
					ui.Icon(icons["rotate-cw"]).Style(s.Width(em(14)), s.Height(em(14)), s.TextColor(s.Palette.Warning), s.NoShrink(true))
					elidedText(l.retry).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.Warning))
				case l.thinking != "":
					elidedText(locales.TranslationThinking(l.thinking)).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted))
				default:
					muted(locales.TranslationWaiting(max(0, int(time.Since(l.started).Seconds())))).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"))
					restartViewAfter(time.Second)
				}
			})
			ui.Row().Style(s.Gap(em(12)), s.Align(s.Center), s.NoShrink(true), s.Wrap(true)).Children(func() {
				if l.model != "" && !compact {
					elidedText(l.model).Style(s.FontSize(em(captionSize)), s.TextColor(s.Palette.TextMuted), s.MaxWidth(em(180)))
				}
				usage := muted(locales.TranslationUsage(l.requests, l.input, l.output)).Style(s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoShrink(true))
				if l.model != "" && compact {
					usage.Tooltip(l.model)
				}
			})
		})

		// Row 5: Interrupted actions (compact pane merges Resume + icon actions onto one row)
		if stopped {
			missing := len(l.missingIndices())
			if compactActions {
				ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
					a.translationActionButton(true)
					if missing > 0 {
						toolIcon(locales.TranslationLocateMissing(), "locate-fixed").Tooltip(locales.TranslationLocateMissing() + " · " + locales.TranslationMissingCount(missing)).OnClick(viewAction(a.locateMissingTranslation))
						toolIcon(locales.TranslationSkipMissing(), "fast-forward").Disabled(a.workbenchBusy() || l.resume == nil).Tooltip(locales.TranslationSkipMissing() + "\n" + locales.TranslationSkipNote()).OnClick(viewAction(a.skipTranslation))
					}
				})
			} else if missing > 0 {
				ui.Row().Style(s.GapX(em(8)), s.GapY(em(4)), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Text(locales.TranslationMissingCount(missing)).Style(s.FontSize(em(captionSize)), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(s.Palette.Warning))
					lobeButton(locales.TranslationLocateMissing()).OnClick(viewAction(a.locateMissingTranslation))
					lobeButton(locales.TranslationSkipMissing()).Disabled(a.workbenchBusy() || l.resume == nil).Tooltip(locales.TranslationSkipNote()).OnClick(viewAction(a.skipTranslation))
				})
			}
		}
	})
}

func (a *NativeApp) translationStreamingTable(width float32, l *translationLive) {
	c := ui.Current()
	rows := []int{}
	problems := a.subtitleProblems()
	var maximumTime int64
	for i, cue := range l.units {
		maximumTime = max(maximumTime, cue.StartMs)
		if a.problems.filter && len(problems[i]) == 0 {
			continue
		}
		if strings.Contains(strings.ToLower(subtitle.SourceText(cue)+"\n"+l.texts[i]), strings.ToLower(a.query)) {
			rows = append(rows, i)
		}
	}
	cols := []ui.TableColumn{
		numberColumn(len(l.units)),
		timeColumn(locales.ListColumnStart(), maximumTime),
		{Title: locales.TabSource(), Fixed: true},
		{Title: locales.TabTranslation(), Fixed: true},
	}
	selected := slices.Index(rows, l.selected)
	l.list.Selected = &selected

	speakers := a.activeDocument().Speakers
	table := subtitleTableWithGuide(&l.list, cols, len(rows), func(row, col int) {
		chosen := row == selected
		row = rows[row]
		cue := l.units[row]
		cell := func(value string) ui.Element {
			return subtitleMetadata(value, chosen).Style(s.Font(monoFont), s.FontSize(em(captionSize)), s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
		}
		switch col {
		case 0:
			cell(fmt.Sprint(row + 1))
		case 1:
			cell(stamp(float64(cue.StartMs) / 1000)).Style(s.FontWeight(subtitleTimeWeight))
		case 2:
			ui.Column().Style(s.Gap(em(4)), s.Padding(em(8), em(4))).Children(func() {
				if label := speakerText(cue, speakers); label != "" {
					subtitleSecondary(label, chosen).Style(s.FontSize(em(captionSize)), s.SingleLine(true)).Tooltip(label)
				}
				subtitleSecondary(subtitle.SourceText(cue), chosen).Style(s.FontSize(em(bodySize)), s.LineHeight(1.5))
			})
		default:
			ui.Column().Style(s.Gap(em(4)), s.Padding(em(8), em(4))).Children(func() {
				if l.final[row] {
					text := l.texts[row]
					if a.translationTask != nil && a.translationTask.Config.Punctuation != nil {
						text = a.translationTask.Config.Punctuation.Apply(text)
					}
					ui.Text(text).Style(s.FontSize(em(bodySize)), s.LineHeight(1.5))
				} else if l.texts[row] != "" {
					subtitleSecondary(l.texts[row], chosen).Style(s.FontSize(em(bodySize)), s.LineHeight(1.5))
				}
				a.subtitleProblemDetail(row, chosen)
			})
		}
	}, func(bool) { a.noteBrowse(c.Now()) }, func() {
		a.subtitleLocateButton(len(a.activeDocument().Cues) > 0)
	}, a.subtitleActionsMenu, &a.subtitleGuide, width).Label(locales.TranslationLive())
	table.OnChange(viewAction(func() {
		if !(selected >= 0 && selected < len(rows)) {
			return
		}
		l.selected = rows[selected]
		a.followHeld = true
	}))
	if row := slices.Index(rows, l.locate); row >= 0 {
		l.list.ScrollTo(row, s.Center)
		l.locate = -1
	}
	// The live list follows the playback like the subtitle list does, and
	// yields the viewport the same way: the reader's own scrolling keeps
	// the list where they left it until the grace is over.
	table.OnScroll(func(ev ui.ScrollEvent) bool {
		if !a.paused {
			a.noteBrowse(c.Now())
		}
		return false
	})
	target := l.latest
	if a.settings.FollowPlayback && !a.paused {
		target = cueAt(l.units, a.position)
	}
	if target >= 0 && target != l.shown && !a.browsing(c.Now()) && !a.followHeld {
		l.shown = target
		for row, index := range rows {
			if index == target {
				l.list.ScrollTo(row, s.Center, subtitleFollowAnimation)
				break
			}
		}
	}
	if target >= 0 && target == l.shown && a.browsing(c.Now()) {
		// The follow is waiting for the reading to be over; the row it
		// would show is kept, so it takes the list back when it returns.
		l.shown = -1
	}
}

// Progress is accepted units/windows, never the amount of streamed text.
// Interrupted analysis has no active job and must not keep an indeterminate
// animation running. Unknown-duration running stages remain indeterminate.
func (l *translationLive) progress() float64 {
	if (l.stage == "translate" || l.stage == "segment") && l.total > 0 {
		return min(1, max(0, float64(l.done)/float64(l.total)))
	}
	if l.stopped != "" {
		return 0
	}
	return -1
}

func (a *NativeApp) showsTranslationProgress() bool {
	return a.subtitleTab == 1 && a.translationLive != nil && (a.translationRunning || a.translationLive.stopped != "")
}
