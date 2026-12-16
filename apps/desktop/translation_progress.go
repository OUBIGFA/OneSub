package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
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
	list                    ui.ListState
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

func (a *NativeApp) translationActionButton(c *ui.Context, stopped bool) {
	if stopped {
		stylePrimaryDisabled(c, lobePrimaryButton(c, locales.TranslationResume()), a.workbenchBusy()).OnClick(a.retryTranslation)
		return
	}
	lobeButton(c, locales.ActionCancelTask()).Disabled(a.translationCancel == nil).OnClick(a.cancelTranslation)
}

func translationStageBadge(c *ui.Context, size, iconPx, radius float32, iconName string, stopped bool) {
	t := c.Theme()
	look := studioColors(c)
	bg, fg := look.selected, t.Accent
	if stopped {
		bg, fg, iconName = t.Surface, t.Warning, "triangle-alert"
	}
	ui.Box(c).Size(em(c, size), em(c, size)).Radius(em(c, radius)).Background(bg).Center().Shrink(0).Children(func() {
		ui.Icon(c, icons[iconName]).Size(em(c, iconPx), em(c, iconPx)).TextColor(fg)
	})
}

func (l *translationLive) liveActivityContent(c *ui.Context) {
	t := c.Theme()
	switch {
	case l.stopped != "":
		ui.Column(c).Gap(em(c, 4)).MinWidth(0).Children(func() {
			ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons["triangle-alert"]).Size(em(c, 14), em(c, 14)).TextColor(t.Warning).Shrink(0)
				ui.Text(c, l.stopped).FontSize(em(c, captionSize)).TextColor(t.Warning).Grow(1).MinWidth(0)
			})
			muted(c, locales.TranslationResumeNote()).FontSize(em(c, captionSize))
		})
	case l.retry != "":
		ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons["rotate-cw"]).Size(em(c, 14), em(c, 14)).TextColor(t.Warning).Shrink(0)
			ui.Text(c, l.retry).FontSize(em(c, captionSize)).TextColor(t.Warning).Grow(1).MinWidth(0)
		})
	case l.thinking != "":
		elidedText(c, locales.TranslationThinking(l.thinking)).FontSize(em(c, captionSize)).TextColor(t.TextMuted)
	default:
		muted(c, locales.TranslationWaiting(max(0, int(time.Since(l.started).Seconds())))).FontSize(em(c, captionSize)).FontFeatures("tnum")
		c.After(time.Second)
	}
}

// translationProgressView takes the list's place while a translation runs:
// its stage, progress and use of the service, the model's reasoning when it
// shows any, and every subtitle with its translation as it is written. The
// project's subtitles are left alone until the whole file is translated and
// checked.
func (a *NativeApp) translationProgressView(c *ui.Context) {
	width, height := c.Size()
	a.translationProgressViewAtSize(c, width, height)
}

func (a *NativeApp) translationProgressViewAtWidth(c *ui.Context, width float32) {
	_, height := c.Size()
	a.translationProgressViewAtSize(c, width, height)
}

func (a *NativeApp) translationProgressViewAtSize(c *ui.Context, width, height float32) {
	l := a.translationLive
	senseGroups := a.translationUsesSenseGroups()
	steps, active := l.pipelineSteps()
	if len(l.units) == 0 {
		a.translationPreTableView(c, width, height, l, senseGroups, steps, active)
		return
	}
	a.translationStreamingHeader(c, width, height, l, senseGroups, steps, active)
	separator(c)
	if l.stopped != "" {
		// Review interrupted rows without bringing back the editing toolbar.
		a.subtitleProblemSummary(c)
	}
	a.translationStreamingTable(c, width, l)
}

func (a *NativeApp) translationPreTableView(c *ui.Context, width, height float32, l *translationLive, senseGroups bool, steps []translationPipelineStep, active int) {
	t := c.Theme()
	model := l.model
	if task := a.translationTask; task != nil && task.Config.Rebuild != nil && (l.stage == "analyze" || l.stage == "segment") {
		model = task.Config.Rebuild.Model
	}
	look := studioColors(c)
	compact := width < em(c, 420) || height < em(c, 440)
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

	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(em(c, padY), em(c, padX)).AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(em(c, 520)).Gap(em(c, tierGap)).Label(locales.TranslationRunning()).Children(func() {
				// Tier 1: Hero Header Row
				ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().Children(func() {
					ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).Grow(1).MinWidth(em(c, heroMinWidth)).Children(func() {
						translationStageBadge(c, badgeSize, badgeIcon, badgeRadius, activeIcon, stopped)
						ui.Column(c).Gap(em(c, 4)).Grow(1).MinWidth(0).Children(func() {
							ui.Text(c, label).Role(ui.RoleHeading).Level(2).FontSize(em(c, titleSize)).FontWeight(600).FontFeatures("tnum")
							subLabel := l.label()
							if senseGroups && (!stopped || compact) {
								subLabel = locales.TranslationStepProgress(active+1, len(steps))
							}
							muted(c, subLabel).FontSize(em(c, captionSize)).FontFeatures("tnum")
						})
					})
					ui.Row(c).Shrink(0).Children(func() {
						a.translationActionButton(c, stopped)
					})
				})

				// Tier 2: Progress Row
				ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).Children(func() {
					lobeProgress(c, barFraction).Grow(1).Label(label)
					if fraction >= 0 && l.total > 0 {
						ui.Text(c, locales.Percent(100*fraction)).FontSize(em(c, bodySize)).FontWeight(600).FontFeatures("tnum").Shrink(0)
					}
				})

				// Tier 3: 4-Step Vertical Pipeline (or plain live activity)
				if senseGroups {
					separator(c)
					ui.Column(c).Gap(0).Children(func() {
						for i, step := range steps {
							step := step
							isLast := i == len(steps)-1
							ui.Row(c.Key(step.id)).Gap(em(c, 12)).AlignItems(ui.Stretch).Children(func() {
								ui.Column(c).Width(em(c, circleSize)).AlignItems(ui.Center).Shrink(0).Children(func() {
									circle := ui.Box(c).Size(em(c, circleSize), em(c, circleSize)).Radius(em(c, circleSize/2)).Center().Shrink(0)
									switch step.state {
									case translationStepDone:
										circle.Background(look.selected).Children(func() {
											ui.Icon(c, icons[step.icon]).Size(em(c, circleIcon), em(c, circleIcon)).TextColor(t.Accent)
										})
									case translationStepActive:
										circle.Background(t.Accent).Children(func() {
											ui.Icon(c, icons[step.icon]).Size(em(c, circleIcon), em(c, circleIcon)).TextColor(t.AccentText)
										})
									case translationStepStopped:
										circle.Background(t.Surface).Border(1, t.Warning).Children(func() {
											ui.Icon(c, icons["triangle-alert"]).Size(em(c, circleIcon), em(c, circleIcon)).TextColor(t.Warning)
										})
									default:
										circle.Border(1, t.Border).Children(func() {
											ui.Text(c, fmt.Sprint(i+1)).FontSize(em(c, captionSize)).FontWeight(500).FontFeatures("tnum").TextColor(t.TextMuted)
										})
									}
									if !isLast {
										lineColor := look.hairline
										if step.state == translationStepDone {
											lineColor = t.Accent
										}
										ui.Box(c).Width(1).Grow(1).MinHeight(em(c, connMinH)).Margin(em(c, 4), 0).Background(lineColor)
									}
								})

								bottomPad := stepPad
								if isLast {
									bottomPad = 0
								}
								ui.Column(c).Grow(1).MinWidth(0).Gap(em(c, 4)).Padding(em(c, 4), 0, em(c, bottomPad), 0).Children(func() {
									ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
										title := ui.Text(c, step.title).FontSize(em(c, bodySize))
										switch step.state {
										case translationStepActive, translationStepStopped:
											title.FontWeight(600)
										case translationStepPending:
											title.TextColor(t.TextMuted)
										}
										switch step.state {
										case translationStepDone:
											muted(c, locales.TranslationStepDone()).FontSize(em(c, captionSize)).FontFeatures("tnum").Shrink(0)
										case translationStepActive:
											statusText := locales.TranslationStepRunning()
											if l.total > 0 {
												statusText = fmt.Sprintf("%d / %d", l.done, l.total)
											}
											ui.Text(c, statusText).FontSize(em(c, captionSize)).FontWeight(600).FontFeatures("tnum").TextColor(navigationInk(t)).Shrink(0)
										case translationStepStopped:
											ui.Text(c, locales.TranslationStepStopped()).FontSize(em(c, captionSize)).FontWeight(600).FontFeatures("tnum").TextColor(t.Warning).Shrink(0)
										}
									})
									if step.state == translationStepActive || step.state == translationStepStopped {
										l.liveActivityContent(c)
									}
								})
							})
						}
					})
				} else {
					separator(c)
					l.liveActivityContent(c)
				}

				// Tier 4: Quiet Telemetry Footer
				separator(c)
				ui.Row(c).GapX(em(c, 16)).GapY(em(c, 8)).Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					if model != "" {
						ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).MinWidth(0).Children(func() {
							ui.Icon(c, icons["server"]).Size(em(c, 14), em(c, 14)).TextColor(t.TextMuted).Shrink(0)
							elidedText(c, model).FontSize(em(c, captionSize)).TextColor(t.TextMuted).Tooltip(model)
						})
					}
					muted(c, locales.TranslationUsage(l.requests, l.input, l.output)).FontSize(em(c, captionSize)).FontFeatures("tnum").Shrink(0)
				})
			})
		})
	})
}

func (a *NativeApp) translationStreamingHeader(c *ui.Context, width, height float32, l *translationLive, senseGroups bool, steps []translationPipelineStep, active int) {
	t := c.Theme()
	look := studioColors(c)
	compact := width < em(c, 500)
	compactActions := width < em(c, 380) || height < em(c, 440)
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

	ui.Column(c).Padding(em(c, padY), em(c, padX)).Gap(em(c, rowGap)).Shrink(0).Label(locales.TranslationRunning()).Children(func() {
		// Row 1: Stage badge, title and Cancel / Continue action
		ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
				translationStageBadge(c, 24, 14, 8, activeIcon, stopped)
				ui.Text(c, label).FontSize(em(c, groupHeadingSize)).FontWeight(600).FontFeatures("tnum").Grow(1).MinWidth(0)
			})
			if !(compactActions && stopped) {
				ui.Row(c).Shrink(0).Children(func() {
					a.translationActionButton(c, stopped)
				})
			}
		})

		// Row 2: Compact 4-step trail when sense-group timing rebuild is enabled
		if senseGroups {
			showConnectors := width >= em(c, 320)
			ui.Row(c).GapX(em(c, 8)).GapY(em(c, 4)).Wrap().AlignItems(ui.Center).Children(func() {
				for i, step := range steps {
					step := step
					showTitle := !compact || step.state == translationStepActive || step.state == translationStepStopped
					stepRow := ui.Row(c.Key(step.id)).Gap(em(c, 4)).AlignItems(ui.Center).Shrink(0).Tooltip(step.title)
					if !showTitle {
						stepRow.Label(step.title)
					}
					stepRow.Children(func() {
						circle := ui.Box(c).Size(em(c, 20), em(c, 20)).Radius(em(c, 10)).Center().Shrink(0)
						switch step.state {
						case translationStepDone:
							circle.Background(look.selected).Children(func() {
								ui.Icon(c, icons[step.icon]).Size(em(c, 12), em(c, 12)).TextColor(t.Accent)
							})
						case translationStepActive:
							circle.Background(t.Accent).Children(func() {
								ui.Icon(c, icons[step.icon]).Size(em(c, 12), em(c, 12)).TextColor(t.AccentText)
							})
						case translationStepStopped:
							circle.Background(t.Surface).Border(1, t.Warning).Children(func() {
								ui.Icon(c, icons["triangle-alert"]).Size(em(c, 12), em(c, 12)).TextColor(t.Warning)
							})
						default:
							circle.Border(1, t.Border).Children(func() {
								ui.Icon(c, icons[step.icon]).Size(em(c, 12), em(c, 12)).TextColor(t.TextMuted)
							})
						}
						if showTitle {
							stepTitle := ui.Text(c, step.title).FontSize(em(c, captionSize)).SingleLine()
							if step.state == translationStepActive || step.state == translationStepStopped {
								stepTitle.FontWeight(600)
							} else {
								stepTitle.TextColor(t.TextMuted)
							}
						}
					})
					if showConnectors && i < len(steps)-1 {
						lineColor := look.hairline
						if step.state == translationStepDone {
							lineColor = t.Accent
						}
						ui.Box(c).Height(1).Grow(1).MinWidth(em(c, 12)).MaxWidth(em(c, 32)).Background(lineColor)
					}
				}
			})
		}

		// Row 3: Progress bar + numeric percentage
		ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).Children(func() {
			lobeProgress(c, barFraction).Grow(1).Label(label)
			if fraction >= 0 && l.total > 0 {
				ui.Text(c, locales.Percent(100*fraction)).FontSize(em(c, captionSize)).FontWeight(600).FontFeatures("tnum").Shrink(0)
			}
		})

		// Row 4: Live note / error on left, model + token telemetry on right
		ui.Row(c).GapX(em(c, 12)).GapY(em(c, 4)).Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Row(c).Gap(em(c, 4)).AlignItems(ui.Center).Grow(1).MinWidth(em(c, 120)).Children(func() {
				switch {
				case stopped:
					ui.Icon(c, icons["triangle-alert"]).Size(em(c, 14), em(c, 14)).TextColor(t.Warning).Shrink(0)
					elidedText(c, l.stopped).FontSize(em(c, captionSize)).TextColor(t.Warning).Tooltip(l.stopped + "\n" + locales.TranslationResumeNote())
				case l.retry != "":
					ui.Icon(c, icons["rotate-cw"]).Size(em(c, 14), em(c, 14)).TextColor(t.Warning).Shrink(0)
					elidedText(c, l.retry).FontSize(em(c, captionSize)).TextColor(t.Warning)
				case l.thinking != "":
					elidedText(c, locales.TranslationThinking(l.thinking)).FontSize(em(c, captionSize)).TextColor(t.TextMuted)
				default:
					muted(c, locales.TranslationWaiting(max(0, int(time.Since(l.started).Seconds())))).FontSize(em(c, captionSize)).FontFeatures("tnum")
					c.After(time.Second)
				}
			})
			ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).Shrink(0).Wrap().Children(func() {
				if l.model != "" && !compact {
					elidedText(c, l.model).FontSize(em(c, captionSize)).TextColor(t.TextMuted).MaxWidth(em(c, 180))
				}
				usage := muted(c, locales.TranslationUsage(l.requests, l.input, l.output)).FontSize(em(c, captionSize)).FontFeatures("tnum").Shrink(0)
				if l.model != "" && compact {
					usage.Tooltip(l.model)
				}
			})
		})

		// Row 5: Interrupted actions (compact pane merges Resume + icon actions onto one row)
		if stopped {
			missing := len(l.missingIndices())
			if compactActions {
				ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
					a.translationActionButton(c, true)
					if missing > 0 {
						toolIcon(c, locales.TranslationLocateMissing(), "locate-fixed").Tooltip(locales.TranslationLocateMissing() + " · " + locales.TranslationMissingCount(missing)).OnClick(a.locateMissingTranslation)
						toolIcon(c, locales.TranslationSkipMissing(), "fast-forward").Disabled(a.workbenchBusy() || l.resume == nil).Tooltip(locales.TranslationSkipMissing() + "\n" + locales.TranslationSkipNote()).OnClick(a.skipTranslation)
					}
				})
			} else if missing > 0 {
				ui.Row(c).GapX(em(c, 8)).GapY(em(c, 4)).Wrap().AlignItems(ui.Center).Children(func() {
					ui.Text(c, locales.TranslationMissingCount(missing)).FontSize(em(c, captionSize)).FontWeight(600).FontFeatures("tnum").TextColor(t.Warning)
					lobeButton(c, locales.TranslationLocateMissing()).OnClick(a.locateMissingTranslation)
					lobeButton(c, locales.TranslationSkipMissing()).Disabled(a.workbenchBusy() || l.resume == nil).Tooltip(locales.TranslationSkipNote()).OnClick(a.skipTranslation)
				})
			}
		}
	})
}

func (a *NativeApp) translationStreamingTable(c *ui.Context, width float32, l *translationLive) {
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
		numberColumn(c, len(l.units)),
		timeColumn(c, locales.ListColumnStart(), maximumTime),
		{Title: locales.TabSource(), Fixed: true},
		{Title: locales.TabTranslation(), Fixed: true},
	}
	selected := slices.Index(rows, l.selected)
	l.list.Selected = &selected
	l.list.Key = func(i int) any { return l.units[rows[i]].ID }
	speakers := a.activeDocument().Speakers
	table := subtitleTableWithGuide(c, &l.list, cols, len(rows), func(row, col int) {
		chosen := row == selected
		row = rows[row]
		cue := l.units[row]
		cell := func(value string) ui.Element {
			return subtitleMetadata(c, value, chosen).Font(monoFont).FontSize(em(c, captionSize)).FontFeatures("tnum").NoWrap().Shrink(0)
		}
		switch col {
		case 0:
			cell(fmt.Sprint(row + 1))
		case 1:
			cell(stamp(float64(cue.StartMs) / 1000)).FontWeight(subtitleTimeWeight)
		case 2:
			ui.Column(c).Gap(em(c, 4)).Padding(em(c, 8), em(c, 4)).Children(func() {
				if label := speakerText(cue, speakers); label != "" {
					subtitleSecondary(c, label, chosen).FontSize(em(c, captionSize)).SingleLine().Tooltip(label)
				}
				subtitleSecondary(c, subtitle.SourceText(cue), chosen).FontSize(em(c, bodySize)).LineHeight(1.5)
			})
		default:
			ui.Column(c).Gap(em(c, 4)).Padding(em(c, 8), em(c, 4)).Children(func() {
				if l.final[row] {
					text := l.texts[row]
					if a.translationTask != nil && a.translationTask.Config.Punctuation != nil {
						text = a.translationTask.Config.Punctuation.Apply(text)
					}
					ui.Text(c, text).FontSize(em(c, bodySize)).LineHeight(1.5)
				} else if l.texts[row] != "" {
					subtitleSecondary(c, l.texts[row], chosen).FontSize(em(c, bodySize)).LineHeight(1.5)
				}
				a.subtitleProblemDetail(c, row, chosen)
			})
		}
	}, func(bool) { a.noteBrowse(c.Now()) }, func(c *ui.Context) {
		a.subtitleLocateButton(c, len(a.activeDocument().Cues) > 0)
	}, a.subtitleActionsMenu, &a.subtitleGuide, width).Label(locales.TranslationLive())
	if table.Changed() && selected >= 0 && selected < len(rows) {
		l.selected = rows[selected]
		a.followHeld = true
	}
	if row := slices.Index(rows, l.locate); row >= 0 {
		l.list.ScrollTo(row, ui.Center)
		l.locate = -1
	}
	// The live list follows the playback like the subtitle list does, and
	// yields the viewport the same way: the reader's own scrolling keeps
	// the list where they left it until the grace is over.
	table.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputScroll && !a.paused {
			a.noteBrowse(ev.Time)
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
				l.list.ScrollToAnimated(row, ui.Center, subtitleFollowAnimation)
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
