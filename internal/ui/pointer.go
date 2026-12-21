package ui

import (
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"

	"spixr/internal/view"
)

const (
	// Gio reports one wheel notch as 10 scroll units on both X11 and Wayland.
	wheelScrollStep = 10.0
	// A pause longer than this discards leftover partial trackpad scroll.
	wheelIdleGap = 300 * time.Millisecond
	// At most one wheel-navigation step per cooldown, so trackpad inertia does
	// not race through a folder.
	wheelNavCooldown = 140 * time.Millisecond
	// Two primary clicks within this window and close together toggle Fit/1:1.
	doubleClickWindow = 350 * time.Millisecond
	// Horizontal scroll pans by this many pixels per scroll unit in zoom mode.
	horizontalPanScale = 8.0
)

func (a *App) pointerFilter() pointer.Filter {
	return pointer.Filter{
		Target:  &a.pointerTag,
		Kinds:   pointer.Scroll | pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
		ScrollX: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
		ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
	}
}

// resetPointerGesture clears in-progress drag, click and scroll accumulation
// while keeping wheel-navigation timing intact (so switching images does not
// immediately let trackpad inertia skip another one).
func (a *App) resetPointerGesture() {
	a.pointerDown = false
	a.pointerID = 0
	a.scrollAccum = f32.Point{}
	a.lastScrollValid = false
	a.lastClickValid = false
}

// resetPointer clears all pointer state, including wheel timing.
func (a *App) resetPointer() {
	a.resetPointerGesture()
	a.lastScrollAt = time.Time{}
	a.lastNavAt = time.Time{}
}

func (a *App) pollPointer(gtx layout.Context) {
	f := a.pointerFilter()
	for {
		ev, ok := gtx.Event(f)
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		a.handlePointer(gtx, pe)
	}
}

// isZoomMode reports whether mouse-wheel zooming and drag panning apply.
// Fit is the regular browsing mode, where the wheel changes images instead.
func (a *App) isZoomMode() bool {
	return a.view.Mode != view.Fit
}

func (a *App) clickTolerance() float32 {
	tol := 10 * a.pxPerDp
	if tol < 8 {
		tol = 8
	}
	return tol
}

func (a *App) isDoubleClick(now time.Time, pos f32.Point) bool {
	if !a.lastClickValid || a.lastClickAt.IsZero() {
		return false
	}
	dt := now.Sub(a.lastClickAt)
	if dt < 0 || dt > doubleClickWindow {
		return false
	}
	dist := math.Hypot(float64(pos.X-a.lastClickPos.X), float64(pos.Y-a.lastClickPos.Y))
	return dist <= float64(a.clickTolerance())
}

func (a *App) clickMovedTooFar(pos f32.Point) bool {
	dist := math.Hypot(float64(pos.X-a.lastClickPos.X), float64(pos.Y-a.lastClickPos.Y))
	return dist > float64(a.clickTolerance())
}

func (a *App) handlePointer(gtx layout.Context, ev pointer.Event) {
	if a.helpOpen || a.promptOpen {
		a.pointerDown = false
		a.scrollAccum = f32.Point{}
		return
	}
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}

	switch ev.Kind {
	case pointer.Cancel:
		a.pointerDown = false
		a.scrollAccum = f32.Point{}

	case pointer.Press:
		if !ev.Buttons.Contain(pointer.ButtonPrimary) {
			return
		}
		if a.isDoubleClick(now, ev.Position) {
			a.toggleFitActual()
			return
		}
		a.lastClickAt = now
		a.lastClickPos = ev.Position
		a.lastClickValid = true
		if a.tex != nil && a.isZoomMode() {
			a.pointerDown = true
			a.pointerID = ev.PointerID
			a.dragLast = ev.Position
		}

	case pointer.Drag:
		if !a.pointerDown || a.tex == nil || ev.PointerID != a.pointerID {
			return
		}
		dx := float64(ev.Position.X - a.dragLast.X)
		dy := float64(ev.Position.Y - a.dragLast.Y)
		a.dragLast = ev.Position
		if dx != 0 || dy != 0 {
			a.view.PanBy(dx, dy, a.tex.w, a.tex.h, a.winW, a.winH, a.cfg.FitUpscale)
			if a.clickMovedTooFar(ev.Position) {
				a.lastClickValid = false
			}
		}

	case pointer.Release:
		if a.pointerDown && (ev.PointerID == a.pointerID || ev.PointerID == 0) {
			a.pointerDown = false
		}

	case pointer.Scroll:
		a.handleScroll(now, ev)
	}
}

// toggleFitActual is the mouse double-click action: Fit switches to 1:1 and
// any zoom mode returns to Fit.
func (a *App) toggleFitActual() {
	if a.tex == nil {
		return
	}
	if a.view.Mode == view.Fit {
		a.view.ActualPixels()
	} else {
		a.view.FitToWindow()
	}
	a.resetPointerGesture()
	a.zoomToast()
}

// isDuplicateX11Scroll filters the release half of an X11 wheel-button pair.
// Gio's X11 backend reports both ButtonPress and ButtonRelease for wheel
// buttons 4-7 as scroll events, so one physical notch arrives twice with the
// same position, delta and nearly identical timestamp.
func (a *App) isDuplicateX11Scroll(ev pointer.Event) bool {
	samePos := math.Abs(float64(ev.Position.X-a.lastScroll.Position.X)) <= 2 &&
		math.Abs(float64(ev.Position.Y-a.lastScroll.Position.Y)) <= 2
	dup := a.lastScrollValid &&
		ev.Scroll == a.lastScroll.Scroll &&
		samePos &&
		ev.Modifiers == a.lastScroll.Modifiers &&
		(ev.Time == a.lastScroll.Time || absDuration(ev.Time-a.lastScroll.Time) <= 5*time.Millisecond)
	if dup {
		a.lastScrollValid = false
		return true
	}
	a.lastScroll = ev
	a.lastScrollValid = true
	return false
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func (a *App) handleScroll(now time.Time, ev pointer.Event) {
	if a.helpOpen || a.promptOpen || a.allFailed || a.seq.Len() == 0 {
		return
	}
	// Fit-mode wheel navigation must keep working while the current image is
	// still decoding (a.tex is nil until a preview or full decode arrives).
	if a.isZoomMode() && a.tex == nil {
		return
	}
	if a.x11Backend && a.isDuplicateX11Scroll(ev) {
		return
	}
	if !a.lastScrollAt.IsZero() && now.Sub(a.lastScrollAt) > wheelIdleGap {
		a.scrollAccum = f32.Point{}
	}
	a.lastScrollAt = now

	if a.isZoomMode() {
		a.handleZoomScroll(ev)
		return
	}

	// Fit mode: the wheel scrolls through images.
	if now.Sub(a.lastNavAt) < wheelNavCooldown {
		a.scrollAccum = f32.Point{}
		return
	}
	a.scrollAccum = f32.Pt(a.scrollAccum.X+ev.Scroll.X, a.scrollAccum.Y+ev.Scroll.Y)
	dominantY := math.Abs(float64(a.scrollAccum.Y)) >= math.Abs(float64(a.scrollAccum.X))
	val := float64(a.scrollAccum.X)
	if dominantY {
		val = float64(a.scrollAccum.Y)
	}
	if math.Abs(val) < wheelScrollStep {
		return
	}
	dir := 1
	if val < 0 {
		dir = -1
	}
	a.scrollAccum = f32.Point{}
	a.lastNavAt = now
	a.lastClickValid = false
	a.navigate(dir)
}

func (a *App) handleZoomScroll(ev pointer.Event) {
	if ev.Scroll.Y != 0 {
		a.scrollAccum.Y += ev.Scroll.Y
		steps := 0
		for a.scrollAccum.Y <= -wheelScrollStep && steps < 4 {
			a.scrollAccum.Y += wheelScrollStep
			a.zoomAtPointer(ev.Position, true)
			steps++
		}
		for a.scrollAccum.Y >= wheelScrollStep && steps < 4 {
			a.scrollAccum.Y -= wheelScrollStep
			a.zoomAtPointer(ev.Position, false)
			steps++
		}
	}
	if ev.Scroll.X != 0 && a.isZoomMode() && a.tex != nil {
		// Horizontal wheel/trackpad motion pans; Shift+wheel on X11 arrives as
		// horizontal scroll.
		a.view.PanBy(-float64(ev.Scroll.X)*horizontalPanScale, 0, a.tex.w, a.tex.h, a.winW, a.winH, a.cfg.FitUpscale)
	}
}

// zoomAtPointer applies one zoom step anchored at pos (window coordinates in
// Gio units, which equal physical pixels on the X11 backend).
func (a *App) zoomAtPointer(pos f32.Point, in bool) {
	if a.tex == nil {
		return
	}
	ax := float64(pos.X) - float64(a.winW)/2
	ay := float64(pos.Y) - float64(a.winH)/2
	if in {
		a.view.ZoomInAt(ax, ay, a.tex.w, a.tex.h, a.winW, a.winH, a.cfg.FitUpscale)
	} else {
		a.view.ZoomOutAt(ax, ay, a.tex.w, a.tex.h, a.winW, a.winH, a.cfg.FitUpscale)
	}
	a.pointerDown = false
	a.zoomToast()
}
