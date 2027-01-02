package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"time"
)

// ScrollState owns reactive signals and must be constructed before binding.
// Views and tests build NativeApp literals in several ways, so create each
// state on first use while preserving it for later frames.
type lazyScroll struct {
	state *ui.ScrollState
}

func (s *lazyScroll) raw() *ui.ScrollState {
	if s.state == nil {
		s.state = ui.NewScrollState()
	}
	return s.state
}

func (s *lazyScroll) X() float32 { return s.raw().X() }
func (s *lazyScroll) Y() float32 {
	if _, target, pending := s.raw().Target(); pending {
		return target
	}
	return s.raw().Y()
}
func (s *lazyScroll) MaxX() float32   { return s.raw().MaxX() }
func (s *lazyScroll) MaxY() float32   { return s.raw().MaxY() }
func (s *lazyScroll) Scrolling() bool { return s.raw().Scrolling() }
func (s *lazyScroll) ScrollTo(x, y float32, a ...ui.Animation) {
	s.raw().ScrollTo(x, y, a...)
}

// The workbench owns plain project data as well as asynchronous jobs.
// Changes to that data publish a new revision on the window thread.
type viewState struct {
	revision       *ui.Signal[uint64]
	refreshFrame   *ui.FrameLoop
	owner          *viewState
	dragHolds      int
	pointerHeld    bool
	pendingRefresh bool
	cancelDelayed  func()
	reviewTexts    map[string]string
}

var workbenches = map[*ui.Context]*viewState{}

func (state *viewState) target() *viewState {
	if state != nil && state.owner != nil {
		return state.owner
	}
	return state
}

func (state *viewState) requestRefresh() {
	state = state.target()
	if state == nil || state.refreshFrame == nil {
		return
	}
	state.pendingRefresh = true
	if state.dragHolds == 0 {
		state.refreshFrame.Start()
	}
}

// publishFrameRefresh applies a frame callback's state change to that same
// frame. An existing frame loop cannot be started again from inside the frame.
func (state *viewState) publishFrameRefresh() {
	state = state.target()
	if state == nil || state.revision == nil || state.dragHolds > 0 {
		state.requestRefresh()
		return
	}
	state.pendingRefresh = false
	state.revision.Update(func(v uint64) uint64 { return v + 1 })
}

func (state *viewState) setDragHold(down bool) {
	state = state.target()
	if state == nil {
		return
	}
	if down {
		state.dragHolds++
		return
	}
	if state.dragHolds > 0 {
		state.dragHolds--
	}
	if state.dragHolds == 0 && state.pendingRefresh {
		state.requestRefresh()
	}
}

// Overlays have their own input roots. Share the hold across them so a
// release over the backdrop or outside the window also ends the press.
func (state *viewState) holdPointer(down bool) {
	if state.pointerHeld == down {
		return
	}
	state.pointerHeld = down
	state.setDragHold(down)
}

func (state *viewState) observePointer(ev ui.InputEvent) {
	if ev.Button != 0 {
		return
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		state.holdPointer(true)
	case ui.InputPointerUp:
		state.holdPointer(false)
	}
}

func (state *viewState) scheduleRefresh(c *ui.Context, d time.Duration) {
	state = state.target()
	if state == nil || c == nil {
		return
	}
	if state.cancelDelayed != nil {
		state.cancelDelayed()
		state.cancelDelayed = nil
	}
	state.cancelDelayed = c.After(d, func() {
		state.cancelDelayed = nil
		state.requestRefresh()
	})
}

func (a *NativeApp) refresh() {
	a.viewState.requestRefresh()
}
func refreshView() {
	workbenches[ui.Current()].requestRefresh()
}
func scheduleViewRefresh(c *ui.Context, d time.Duration) {
	workbenches[c].scheduleRefresh(c, d)
}

// A window revision replaces native elements. Keep transient input alive
// through background updates, then publish the latest state once it closes.
func holdViewWhile(active func() bool) {
	state := workbenches[ui.Current()]
	ui.Watch(active, func(on, _ bool) {
		if on {
			state.setDragHold(true)
			ui.OnCleanup(func() { state.setDragHold(false) })
		}
	})
}

func holdViewDrag(el ui.Element) ui.Element {
	c := ui.Current()
	held := false
	el.OnPress(func(down bool) {
		if down == held {
			return
		}
		held = down
		workbenches[c].setDragHold(down)
	})
	ui.OnCleanup(func() {
		if held {
			held = false
			workbenches[c].setDragHold(false)
		}
	})
	return el
}

// Publish application edits after their handlers finish. MyGo batches
// signal writes in the same event, including chained change handlers.
func viewAction(run func()) func() {
	if run == nil {
		return nil
	}
	return func() {
		run()
		refreshView()
	}
}

func (a *NativeApp) view() {
	if parent := workbenches[ui.Current()]; parent != nil {
		a.viewState.revision = parent.revision
		a.viewState.owner = parent
		applyStudioTheme()
		a.workbench()
		return
	}
	a.viewState.mount(func() { applyStudioTheme(); a.workbench() })
}

func (state *viewState) mount(render func()) {
	c := ui.Current()
	state.revision = ui.NewSignal(uint64(0))
	workbenches[c] = state
	// DynamicOn replaces the hit targets immediately. A playback timer can
	// fire between frames, when their replacements have no bounds yet.
	// Publish once just before layout, rechecking for a press since the timer.
	state.refreshFrame = ui.OnFrame(func(ui.Frame) bool {
		if state.dragHolds == 0 && state.pendingRefresh {
			state.pendingRefresh = false
			state.revision.Update(func(v uint64) uint64 { return v + 1 })
		}
		return false
	})
	holdViewWhile(c.PopoverMenuOpen)
	c.Root().ObserveInput(state.observePointer)
	ui.Watch(c.WindowActive().Get, func(active, _ bool) {
		if !active {
			state.holdPointer(false)
		}
	})
	ui.OnCleanup(func() {
		if state.cancelDelayed != nil {
			state.cancelDelayed()
			state.cancelDelayed = nil
		}
		state.holdPointer(false)
		delete(workbenches, c)
	})
	size := c.Size()
	type key struct {
		revision uint64
		size     ui.Size
		dark     bool
		prefs    ui.Preferences
		zoom     float32
	}
	ui.DynamicOn(func() key {
		return key{state.revision.Get(), size.Get(), c.Theme().Dark, c.Preferences(), c.Zoom()}
	}, func(k key) {
		render()
	})
}

func (a *NativeApp) update(fn func()) {
	a.win.Update(func() { fn(); a.refresh() })
}

func textExtent(width float32, spans ...ui.Span) (float32, float32) {
	var base s.Attr
	if c := ui.Current(); c != nil {
		if theme := c.Theme(); theme != nil {
			base = s.Of(s.Font(theme.Font), s.FontSize(theme.FontSize))
		}
	}
	layout := ui.ShapeRichText(spans, base, width)
	return layout.Width, layout.Height
}

// Bind writes before the application's OnChange handlers read their field.
func bindControl[T comparable](value *T, makeControl func(*ui.Signal[T]) ui.Element) ui.Element {
	v := ui.NewSignal(*value)
	return makeControl(v).OnChange(viewAction(func() { *value = v.Peek() }))
}
func switchControl(v *bool) ui.Element {
	return bindControl(v, func(sig *ui.Signal[bool]) ui.Element { return ui.Switch(sig, "") })
}
func toggleControl(v *bool) ui.Element { return bindControl(v, ui.ToggleBase) }
func disclosureControl(open *bool) *ui.CollapsibleParts {
	v := ui.NewSignal(*open)
	p := ui.CollapsibleBase(v)
	p.Trigger.OnChange(viewAction(func() { *open = v.Peek() }))
	return p
}
func textField(v *string) *ui.TextInputElement {
	sig := ui.NewSignal(*v)
	return ui.TextInput(sig).OnChange(viewAction(func() { *v = sig.Peek() }))
}
func multilineField(v *string) *ui.TextAreaElement {
	sig := ui.NewSignal(*v)
	return ui.TextArea(sig).OnChange(viewAction(func() { *v = sig.Peek() }))
}
func showModal(open *bool, render func(ui.Element), dismiss ...func()) {
	if !*open {
		return
	}
	shown := ui.NewSignal(true)
	ui.Watch(shown.Get, func(on, _ bool) {
		if !on {
			if len(dismiss) > 0 {
				dismiss[0]()
			} else {
				*open = false
				refreshView()
			}
		}
	})
	ui.DialogBase(shown, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Padding(24), s.Background(s.RGBA(0, 0, 0, 0.4)))
		if state := workbenches[ui.Current()]; state != nil {
			backdrop.ObserveInput(state.observePointer)
			ui.OnCleanup(func() { state.holdPointer(false) })
		}
		// Only the shell paints the panel. Clip edge-to-edge children to the
		// same outline so a sidebar or action row cannot square off a corner.
		panel.Style(s.Padding(0), s.Gap(0), s.Shadow(s.BoxShadow{}),
			s.Background(studioColors().panel), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Radius(em(10)), s.Overflow(s.Clip))
		render(panel)
	})
}
func restartViewAfter(d time.Duration) {
	ui.OnCleanup(ui.Current().After(d, refreshView))
}

// Keep the captured grip mounted during a drag. Only its target's height
// changes until the workbench can refresh on release.
func resizeGrip(grip, area ui.Element, fromTop bool, reset func(), resize func(float32) float32) {
	size := area.Size()
	live := ui.NewSignal(s.Attr{})
	area.Style(s.Dynamic(live))
	adjust := func(height, dy float32) {
		if fromTop {
			dy = -dy
		}
		live.Set(s.Height(resize(height + dy)))
		// A plain click must not replace the grip between double-clicks.
		// The workbench holds this refresh until the pointer is released.
		refreshView()
	}
	grip.OnShortcut(0, ui.KeyUp, func() { adjust(size.Peek().Height, -em(24)) })
	grip.OnShortcut(0, ui.KeyDown, func() { adjust(size.Peek().Height, em(24)) })

	var startY, startHeight, lastY float32
	grip.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			startY, lastY = ev.Window.Y, ev.Window.Y
			startHeight = size.Peek().Height
			if ev.Clicks == 2 && reset != nil {
				reset()
				refreshView()
			}
		case ui.PointerMove:
			if ev.Window.Y != lastY {
				lastY = ev.Window.Y
				adjust(startHeight, lastY-startY)
			}
		}
	})
}
