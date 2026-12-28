package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/style"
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
	draft   string
	initial string
	dirty   bool
}

// editableTimecode renders a tabular monospace playback clock that enters an
// inline numeric input on double-click so users can type a timestamp or seconds
// and press Enter to seek directly without moving layout.
func editableTimecode(key string, clock *ui.Signal[float64], duration float64, fontSize float32, weight int, color style.Color, disabled bool, onSeek func(float64)) ui.Element {
	look := studioColors()
	display := func() string { return stamp(clock.Get()) }
	measuredW, _ := textExtent(0, ui.Span{Text: display(), Style: style.Of(style.Font(monoFont), style.FontSize(fontSize), style.FontWeight(style.Weight(weight)), style.FontFeatures("tnum"))})
	boxW := float32(math.Ceil(float64(measuredW))) + em(10)
	boxH := max(em(22), fontSize+em(6))
	host := ui.Box().Key(key).Style(style.MinWidth(boxW), style.Height(boxH), style.Align(style.Center), style.Justify(style.Start), style.NoShrink(true))
	st := &inlineSeekState{}
	editing := ui.NewSignal(false)
	holdViewWhile(editing.Get)
	host.Children(func() {
		ui.DynamicOn(editing.Get, func(active bool) {
			if active {
				sig := ui.NewSignal(st.draft)
				in := ui.TextInputBase(sig)
				in.Style(style.Width(boxW), style.Height(boxH), style.Padding(em(2), em(4)), style.Radius(em(5)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(style.Palette.
					Accent), style.Font(monoFont), style.FontSize(fontSize), style.FontWeight(style.Weight(

					weight)), style.FontFeatures("tnum"), style.TextColor(style.Palette.
					Text), style.NoWrap(true)).FocusRing(false).
					Label(locales.PlayerTimeSeekHint())
				in.Focus()
				in.OnChange(func() {
					st.draft = sig.Peek()
					st.dirty = true
				})
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape {
						st.dirty = false
						editing.Set(false)
						return true
					}
					return false
				})
				commit := func() {
					trimmed := strings.TrimSpace(st.draft)
					if st.dirty && trimmed != st.initial {
						if target, ok := parseSeekInput(trimmed, duration); ok && onSeek != nil && math.Abs(target-clock.Peek()) >= 0.0005 {
							onSeek(target)
							refreshView()
						}
					}
					st.dirty = false
					editing.Set(false)
				}
				in.OnSubmit(commit)
				in.OnFocus(func(f bool) {
					if !f && editing.Peek() {
						commit()
					}
				})
				return
			}
			btn := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, em(4), 0, em(4)), style.Radius(em(5)), style.Align(style.Center), style.Justify(style.Start)).
				Role(ui.RoleButton).Label(func() string { return fmt.Sprintf("%s · %s", display(), locales.PlayerTimeSeekHint()) })
			if !disabled {
				btn.Style(style.Cursor(style.CursorText)).Tooltip(locales.PlayerTimeSeekHint())
				{
					btn.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.65))))
				}
				btn.OnPointer(func(e ui.PointerEvent) {
					if e.Kind != ui.PointerPress || e.Clicks != 2 {
						return
					}
					st.draft = display()
					st.initial = st.draft
					st.dirty = false
					editing.Set(true)
				})
			}
			btn.Children(func() {
				ui.Text(display).Style(style.Font(monoFont), style.FontSize(fontSize), style.FontFeatures("tnum"), style.FontWeight(style.Weight(weight)), style.TextColor(color), style.NoWrap(true))
			})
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
func timecodeField(label string, value *float64, step float64, disabled bool, changed func()) *ui.TextInputElement {
	c := ui.Current()
	box := ui.Column().Key(label).Style(style.NoShrink(true))
	draft := &timecodeDraft{text: stamp(*value), value: *value}
	sig := ui.NewSignal(draft.text)
	invalid := ui.NewSignal(false)
	// A partial timestamp lives only in the field until all digits are valid.
	holdViewWhile(invalid.Get)
	set := func(seconds float64) {
		if seconds != *value {
			*value, draft.value = seconds, seconds
			if changed != nil {
				changed()
			}
		}
	}
	var input *ui.TextInputElement
	box.Children(func() {
		ui.Column().Style(style.Gap(em(4)), style.NoShrink(true)).Children(func() {
			var lbl ui.Element
			look := studioColors()

			ui.Row().Style(style.Gap(em(6)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				lbl = ui.Text(label).Style(style.FontSize(em(captionSize)), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
				ui.Row().Style(style.Gap(0), style.Align(style.Center), style.NoShrink(true), style.MinHeight(em(30)), style.Background(look.well), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.When(invalid, style.BorderColor(style.Palette.Danger)), style.Radius(em(6)), style.Overflow(style.Clip)).Children(func() {
					// Measure the exact text style and own the field's padding. Kit
					// defaults must not consume the final milliseconds after migration.
					fontSize, padding := em(captionSize+1), em(8)
					width, _ := textExtent(0, ui.Span{Text: stamp(*value), Style: style.Of(style.Font(monoFont), style.FontSize(fontSize), style.FontFeatures("tnum"))})
					width = float32(math.Ceil(float64(width + 2*padding + 4)))
					input = ui.TextInputBase(sig)
					input.Style(style.Width(width), style.MinWidth(width), style.NoShrink(true), style.MinHeight(em(28)), style.Padding(em(4), padding), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent), style.Font(monoFont), style.FontSize(fontSize), style.FontFeatures("tnum"), style.TextColor(style.Palette.
						Text), style.NoWrap(true)).FocusRing(false).
						Disabled(disabled).Label(label).LabelledBy(lbl)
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
							seconds = max(0, min(9007199254740, seconds))
							k.SetText(stamp(seconds))
							set(seconds)
						}
						return true
					})
					input.OnChange(func() {
						seconds, valid := parseTimecode(sig.Peek())
						invalid.Set(!valid)
						if valid {
							set(seconds)
							refreshView()
						}
					})
					input.OnSubmit(viewAction(func() {
						if !invalid.Peek() {
							sig.Set(stamp(*value))
						}
					}))
					input.OnFocus(func(f bool) {
						if !f {
							invalid.Set(false)
							sig.Set(stamp(*value))
						}
					})
					ui.Box().Style(style.Width(1), style.Height(em(16)), style.Background(look.hairline), style.NoShrink(true))
					for _, button := range []struct {
						text, name string
						delta      float64
					}{{"−", locales.EditorDecreaseTime(label), -step}, {"+", locales.EditorIncreaseTime(label), step}} {
						arrow := ui.ButtonBase().Style(style.MinWidth(em(24)), style.MinHeight(em(28)), style.Padding(em(2), em(4)), style.Align(style.Center), style.Justify(style.Center), style.Radius(0), style.Background(style.Transparent), style.TextColor(style.Palette.
							TextMuted), style.Cursor(style.CursorPointer)).
							KeepFocus().Label(button.name).
							Tooltip(button.name + "\n" + locales.EditorTimeStepHint(int(step*1000))).
							Disabled(func() bool {
								return disabled || button.delta < 0 && *value <= 0 || button.delta > 0 && *value >= 9007199254740
							})
						if !disabled {
							arrow.Style(style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)))
						}
						arrow.Children(func() {
							ui.Text(button.text).Style(style.FontSize(em(bodySize)), style.FontWeight(600), style.SingleLine(true))
						})
						hold := &timecodeHold{}
						apply := func(delta float64) {
							// Use the shared formatter to keep every increment in whole
							// milliseconds, without accumulating floating-point drift.
							draft.text = stamp(max(0, min(9007199254740, *value+delta)))
							seconds, _ := parseTimecode(draft.text)
							invalid.Set(false)
							sig.Set(draft.text)
							set(seconds)
							input.Focus()
						}
						var cancel func()
						var repeat func()
						repeat = func() {
							if !hold.down || !c.WindowActive().Get() {
								return
							}
							delta := timecodeHoldStep(step, c.Now().Sub(hold.started))
							if button.delta < 0 {
								delta = -delta
							}
							apply(delta)
							cancel = c.After(timecodeRepeatInterval, repeat)
						}
						stopHold := func() {
							hold.down = false
							if cancel != nil {
								cancel()
								cancel = nil
							}
						}
						arrow.OnHover(func(over bool) {
							if !over {
								stopHold()
							}
						})
						arrow.OnPointer(func(ev ui.PointerEvent) {
							if ev.Kind == ui.PointerMove && hold.down {
								b := arrow.Bounds()
								if ev.X < 0 || ev.Y < 0 || ev.X > b.W || ev.Y > b.H {
									stopHold()
								}
							}
						})
						arrow.OnPress(func(down bool) {
							if cancel != nil {
								cancel()
								cancel = nil
							}
							hold.down = down
							if down {
								hold.started = c.Now()
								hold.stepped = true
								apply(button.delta)
								cancel = c.After(timecodeRepeatDelay, repeat)
							}
						})
						arrow.OnClick(viewAction(func() {
							if !hold.stepped {
								apply(button.delta)
							}
							hold.stepped = false
						}))
						ui.OnCleanup(func() {
							if cancel != nil {
								cancel()
							}
						})
					}
				})
				ui.Show(invalid, func() {
					ui.Text(locales.EditorTimecodeFormat()).Style(style.FontSize(em(captionSize)), style.TextColor(style.Palette.Danger))
				})
			})
		})
	})
	return input
}
