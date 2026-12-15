package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

var timecodePattern = regexp.MustCompile(`^([0-9]{2,}):([0-9]{2}):([0-9]{2})\.([0-9]{3})$`)

// Timecodes are durations, not times of day: hours can exceed 23. Parse to
// integer milliseconds before converting to the editor's existing seconds.
func parseTimecode(text string) (float64, bool) {
	parts := timecodePattern.FindStringSubmatch(text)
	if parts == nil {
		return 0, false
	}
	hours, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return 0, false
	}
	minutes, _ := strconv.ParseInt(parts[2], 10, 64)
	seconds, _ := strconv.ParseInt(parts[3], 10, 64)
	millis, _ := strconv.ParseInt(parts[4], 10, 64)
	remainder := minutes*60000 + seconds*1000 + millis
	const maxMillis = int64(9007199254740991)
	if minutes > 59 || seconds > 59 || hours > (maxMillis-remainder)/3600000 {
		return 0, false
	}
	return float64(hours*3600000+remainder) / 1000, true
}

// parseSeekInput parses user-typed playback jump inputs:
// HH:MM:SS(.mmm), MM:SS(.mmm), or plain seconds (e.g. "90", "12.5").
func parseSeekInput(raw string, duration float64) (float64, bool) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, ",", "."))
	if s == "" {
		return 0, false
	}
	var total float64
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		if len(parts) < 2 || len(parts) > 3 {
			return 0, false
		}
		var h, m float64
		var sec float64
		var err error
		if len(parts) == 3 {
			h, err = strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			if err != nil || h < 0 {
				return 0, false
			}
			m, err = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if err != nil || m < 0 {
				return 0, false
			}
			sec, err = strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
			if err != nil || sec < 0 {
				return 0, false
			}
		} else {
			m, err = strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			if err != nil || m < 0 {
				return 0, false
			}
			sec, err = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if err != nil || sec < 0 {
				return 0, false
			}
		}
		total = h*3600 + m*60 + sec
	} else {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		total = v
	}
	if math.IsNaN(total) || math.IsInf(total, 0) || total < 0 {
		return 0, false
	}
	if duration > 0 && total > duration {
		total = duration
	}
	return total, true
}

type inlineSeekState struct {
	editing  bool
	draft    string
	initial  string
	dirty    bool
	justOpen bool
	wasFocus bool
}

// editableTimecode renders a tabular monospace playback clock that enters an
// inline numeric input on double-click so users can type a timestamp or seconds
// and press Enter to seek directly without moving layout.
func editableTimecode(c *ui.Context, key string, seconds, duration float64, fontSize float32, weight int, color ui.Color, disabled bool, onSeek func(float64)) ui.Element {
	t := c.Theme()
	look := studioColors(c)
	display := stamp(seconds)
	measuredW, _ := c.MeasureText(0, ui.Span{Text: display, Font: monoFont, Size: fontSize, Weight: weight, Features: "tnum"})
	boxW := float32(math.Ceil(float64(measuredW))) + em(c, 10)
	boxH := max(em(c, 22), fontSize+em(c, 6))
	host := ui.Box(c.Key(key)).MinWidth(boxW).Height(boxH).AlignItems(ui.Center).Justify(ui.Start).Shrink(0)
	st := ui.Local(host, "inline-seek", func() inlineSeekState { return inlineSeekState{} })
	if disabled {
		st.editing = false
	}
	host.Children(func() {
		if st.editing {
			in := ui.TextInputBase(c, &st.draft).Width(boxW).Height(boxH).Padding(em(c, 2), em(c, 4)).
				Radius(em(c, 5)).Background(look.well).Border(1, t.Accent).FocusRing(false).
				Font(monoFont).FontSize(fontSize).FontWeight(weight).FontFeatures("tnum").TextColor(t.Text).
				NoWrap().Label(locales.PlayerTimeSeekHint())
			if st.justOpen {
				in.Focus()
				st.justOpen = false
			}
			if in.Changed() {
				st.dirty = true
			}
			cancel := false
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					cancel = true
					return true
				}
				return false
			})
			commit := func() {
				trimmed := strings.TrimSpace(st.draft)
				if st.dirty && trimmed != st.initial {
					if target, ok := parseSeekInput(trimmed, duration); ok && onSeek != nil && math.Abs(target-seconds) >= 0.0005 {
						onSeek(target)
					}
				}
				st.editing = false
				st.wasFocus = false
				st.dirty = false
			}
			switch {
			case cancel:
				st.editing = false
				st.wasFocus = false
				st.dirty = false
			case in.Submitted():
				commit()
			case st.wasFocus && !in.Focused():
				commit()
			}
			if st.editing && in.Focused() {
				st.wasFocus = true
			}
			return
		}
		btn := ui.Box(c).FillWidth().FillHeight().PaddingX(em(c, 4)).Radius(em(c, 5)).AlignItems(ui.Center).Justify(ui.Start).
			Role(ui.RoleButton).Label(fmt.Sprintf("%s · %s", display, locales.PlayerTimeSeekHint()))
		if !disabled {
			btn.Cursor(ui.CursorText).Tooltip(locales.PlayerTimeSeekHint())
			if btn.Hovered() {
				btn.Background(t.SurfaceHover.Alpha(0.65))
			}
			if btn.DoubleClicked() {
				st.editing = true
				st.draft = display
				st.initial = display
				st.dirty = false
				st.justOpen = true
				st.wasFocus = false
			}
		}
		btn.Children(func() {
			ui.Text(c, display).Font(monoFont).FontSize(fontSize).FontFeatures("tnum").FontWeight(weight).TextColor(color).NoWrap()
		})
	})
	return host
}
type timecodeHold struct {
	down, cancelled, stepped bool
	started, next            time.Time
}

// Keep MyGo Stepper's 400 ms delay and 80 ms cadence. The requested
// duration-based acceleration preserves millisecond precision before seconds.
const (
	timecodeRepeatDelay    = 400 * time.Millisecond
	timecodeRepeatInterval = 80 * time.Millisecond
)

func timecodeHoldStep(step float64, held time.Duration) float64 {
	switch {
	case held >= 4*time.Second:
		return max(step, 1)
	case held >= 2*time.Second:
		return max(step, .1)
	case held >= time.Second:
		return max(step, .01)
	default:
		return step
	}
}

type timecodeDraft struct {
	text    string
	value   float64
	focused bool
	invalid bool
	stepped bool
}

// Use the native text field, with the very same formatter as the list/player.
// MyGo's time-of-day input omits milliseconds and cannot represent long media.
// Incomplete typing stays local; only a complete valid time updates the cue.
func timecodeField(c *ui.Context, label string, value *float64, step float64, disabled bool, changed func()) ui.Element {
	box := ui.Column(c.Key(label)).Shrink(0)
	draft := ui.Local(box, "timecode", func() timecodeDraft { return timecodeDraft{text: stamp(*value), value: *value} })
	if draft.value != *value {
		draft.text, draft.value, draft.invalid = stamp(*value), *value, false
	}
	set := func(seconds float64) {
		if seconds != *value {
			*value, draft.value = seconds, seconds
			if changed != nil {
				changed()
			}
		}
	}
	var input ui.Element
	box.Children(func() {
		ui.Column(c).Gap(em(c, 4)).Shrink(0).Children(func() {
			var lbl ui.Element
			look := studioColors(c)
			t := c.Theme()
			ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Shrink(0).Children(func() {
				lbl = ui.Text(c, label).FontSize(em(c, captionSize)).FontWeight(500).TextColor(c.Theme().TextMuted).SingleLine().Shrink(0)
				borderColor := t.Border
				if draft.invalid {
					borderColor = t.Danger
				} else if draft.focused {
					borderColor = t.Accent
				}
				ui.Row(c).Gap(0).AlignItems(ui.Center).Shrink(0).MinHeight(em(c, 30)).
					Background(look.well).Border(1, borderColor).Radius(em(c, 6)).Clip().Children(func() {
					// Measure the exact text style and own the field's padding. Kit
					// defaults must not consume the final milliseconds after migration.
					fontSize, padding := em(c, captionSize+1), em(c, 8)
					width, _ := c.MeasureText(0, ui.Span{Text: stamp(*value), Font: monoFont, Size: fontSize, Features: "tnum"})
					width = float32(math.Ceil(float64(width + 2*padding + 4)))
					input = ui.TextInputBase(c, &draft.text).Width(width).MinWidth(width).Shrink(0).
						MinHeight(em(c, 28)).Padding(em(c, 4), padding).Background(ui.Transparent).Border(0, ui.Transparent).
						FocusRing(false).Font(monoFont).FontSize(fontSize).FontFeatures("tnum").TextColor(t.Text).NoWrap().
						Disabled(disabled).LabelledBy(lbl)
					input.OnTextKey(func(k ui.TextKey) bool {
						if disabled || k.Mods != 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown) {
							return false
						}
						seconds, valid := parseTimecode(k.Text())
						if valid {
							if k.Key == ui.KeyDown {
								seconds -= step
							} else {
								seconds += step
							}
							k.SetText(stamp(max(0, min(9007199254740, seconds))))
							draft.stepped = true
						}
						return true
					})
					if input.Changed() || draft.stepped {
						draft.stepped = false
						seconds, valid := parseTimecode(draft.text)
						draft.invalid = !valid
						if valid {
							set(seconds)
						}
					}
					if input.Submitted() && !draft.invalid || draft.focused && !input.Focused() {
						// Invalid input never silently changes the time: restore the
						// last valid value on blur and retain the inline error message.
						draft.text = stamp(*value)
					}
					draft.focused = input.Focused()
					ui.Box(c).Width(1).Height(em(c, 16)).Background(look.hairline).Shrink(0)
					for _, button := range []struct {
						text, name string
						delta      float64
					}{{"−", locales.EditorDecreaseTime(label), -step}, {"+", locales.EditorIncreaseTime(label), step}} {
						arrow := ui.ButtonBase(c).MinWidth(em(c, 24)).MinHeight(em(c, 28)).Padding(em(c, 2), em(c, 4)).
							Center().Radius(0).Background(ui.Transparent).TextColor(t.TextMuted).Cursor(ui.CursorPointer).
							KeepFocus().Label(button.name).
							Tooltip(button.name + "\n" + locales.EditorTimeStepHint(int(step*1000))).
							Disabled(disabled || button.delta < 0 && *value <= 0 || button.delta > 0 && *value >= 9007199254740)
						if arrow.Hovered() && !disabled {
							arrow.Background(t.SurfaceHover).TextColor(t.Text)
						}
						arrow.Children(func() {
							ui.Text(c, button.text).FontSize(em(c, bodySize)).FontWeight(600).SingleLine()
						})
						hold := ui.Local(arrow, "hold", func() timecodeHold { return timecodeHold{} })
						arrow.HandleInput(func(ev ui.InputEvent) bool {
							if ev.Button == 0 {
								switch ev.Kind {
								case ui.InputPointerDown:
									*hold = timecodeHold{down: true}
								case ui.InputPointerUp:
									hold.down = false
								}
							}
							// Observe the primary button without replacing native capture,
							// focus, click or accessibility behavior.
							return false
						})
						apply := func(delta float64) {
							// Use the shared formatter to keep every increment in whole
							// milliseconds, without accumulating floating-point drift.
							draft.text = stamp(max(0, min(9007199254740, *value+delta)))
							seconds, _ := parseTimecode(draft.text)
							draft.invalid = false
							set(seconds)
							input.Focus()
							c.After(0)
						}
						if arrow.Pressed() && hold.down && !hold.cancelled {
							now := c.Now()
							if !hold.stepped {
								hold.stepped, hold.started, hold.next = true, now, now.Add(timecodeRepeatDelay)
								apply(button.delta)
							} else if !now.Before(hold.next) {
								delta := timecodeHoldStep(step, now.Sub(hold.started))
								if button.delta < 0 {
									delta = -delta
								}
								apply(delta)
								// A delayed UI frame must not cause a burst of large steps.
								hold.next = now.Add(timecodeRepeatInterval)
							}
							c.After(hold.next.Sub(now))
						} else {
							// Keyboard/accessibility activation still steps once. A
							// pointer release must not repeat the press's last step.
							if arrow.Clicked() && !hold.stepped {
								apply(button.delta)
							}
							if hold.down {
								// Leaving or disabling a held button cancels this gesture,
								// even if the pointer returns before it is released.
								hold.cancelled = true
							} else {
								*hold = timecodeHold{}
							}
						}
					}
				})
			})
			if draft.invalid {
				ui.Text(c, locales.EditorTimecodeFormat()).FontSize(em(c, captionSize)).TextColor(c.Theme().Danger)
			}
		})
	})
	return input
}
