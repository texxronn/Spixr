package ui

import (
	"image"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"

	"spixr/internal/config"
	"spixr/internal/imaging"
	"spixr/internal/loader"
	"spixr/internal/scan"
	"spixr/internal/sequence"
	"spixr/internal/view"
)

func newZoomTestApp(mode view.Mode) *App {
	entries := []scan.Entry{{Path: "/only.jpg", Name: "only.jpg"}}
	a := &App{
		cfg:       config.Default(),
		winW:      1200,
		winH:      800,
		pxPerDp:   1,
		tex:       &texture{w: 2400, h: 1600},
		seq:       sequence.New(entries, sequence.Ordered, true, rand.New(rand.NewSource(1))),
		rotations: map[string]int{},
		failed:    map[string]string{},
		held:      map[key.Name]bool{},
	}
	a.view = view.State{Mode: mode}
	return a
}

func pressPrimary(a *App, now time.Time, x, y float32) {
	a.handlePointer(layout.Context{Now: now}, pointer.Event{
		Kind:      pointer.Press,
		Source:    pointer.Mouse,
		PointerID: 1,
		Buttons:   pointer.ButtonPrimary,
		Position:  f32.Pt(x, y),
	})
}

func releasePrimary(a *App, now time.Time, x, y float32) {
	a.handlePointer(layout.Context{Now: now}, pointer.Event{
		Kind:      pointer.Release,
		Source:    pointer.Mouse,
		PointerID: 1,
		Position:  f32.Pt(x, y),
	})
}

func TestDoubleClickTogglesFitAndActual(t *testing.T) {
	a := newZoomTestApp(view.Fit)
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	clickAt := func(t time.Time, x, y float32) {
		pressPrimary(a, t, x, y)
		releasePrimary(a, t.Add(25*time.Millisecond), x, y)
	}

	clickAt(base, 100, 100)
	if a.view.Mode != view.Fit {
		t.Fatalf("single click in Fit changed mode to %v", a.view.Mode)
	}
	// Second click nearby within the double-click window: Fit -> Actual.
	clickAt(base.Add(120*time.Millisecond), 104, 103)
	if a.view.Mode != view.Actual {
		t.Fatalf("double click in Fit: mode = %v, want Actual", a.view.Mode)
	}
	if !strings.Contains(a.toastText, "Actual pixels") {
		t.Fatalf("toast = %q, want Actual pixels", a.toastText)
	}

	// The click that completed the double-click clears the tracker, so an
	// immediate third click must not toggle back.
	clickAt(base.Add(200*time.Millisecond), 104, 103)
	if a.view.Mode != view.Actual {
		t.Fatalf("triple click changed mode to %v, want Actual", a.view.Mode)
	}

	// A later double-click returns to Fit.
	t2 := base.Add(800 * time.Millisecond)
	clickAt(t2, 300, 300)
	clickAt(t2.Add(90*time.Millisecond), 302, 299)
	if a.view.Mode != view.Fit {
		t.Fatalf("double click in Actual: mode = %v, want Fit", a.view.Mode)
	}
	if !strings.Contains(a.toastText, "Fit to window") {
		t.Fatalf("toast = %q, want Fit to window", a.toastText)
	}

	// Double-click from a manual zoom also returns to Fit.
	a.view = view.State{Mode: view.Manual, Zoom: 2.5, PanX: 20}
	a.resetPointer()
	t3 := base.Add(2 * time.Second)
	clickAt(t3, 50, 50)
	clickAt(t3.Add(80*time.Millisecond), 52, 50)
	if a.view.Mode != view.Fit || a.view.Zoom != 2.5 || a.view.PanX != 0 || a.view.PanY != 0 {
		t.Fatalf("double click in Manual: %+v, want Fit with pan reset", a.view)
	}

	// Clicks far apart, or too slow, are not a double-click.
	a.view = view.State{Mode: view.Manual, Zoom: 2}
	a.resetPointer()
	t4 := base.Add(3 * time.Second)
	clickAt(t4, 100, 100)
	clickAt(t4.Add(100*time.Millisecond), 300, 100)
	if a.view.Mode != view.Manual {
		t.Fatalf("distant clicks toggled zoom: %v", a.view.Mode)
	}
	a.resetPointer()
	clickAt(t4.Add(500*time.Millisecond), 100, 100)
	clickAt(t4.Add(1000*time.Millisecond), 100, 100)
	if a.view.Mode != view.Manual {
		t.Fatalf("slow clicks toggled zoom: %v", a.view.Mode)
	}

	// Non-primary buttons do not toggle.
	a.resetPointer()
	press := pointer.Event{Kind: pointer.Press, PointerID: 2, Buttons: pointer.ButtonSecondary, Position: f32.Pt(10, 10)}
	a.handlePointer(layout.Context{Now: t4.Add(2 * time.Second)}, press)
	a.handlePointer(layout.Context{Now: t4.Add(2*time.Second + 50*time.Millisecond)}, press)
	if a.view.Mode != view.Manual {
		t.Fatalf("secondary-button presses toggled zoom: %v", a.view.Mode)
	}
}

func TestDragPansOnlyInZoomModes(t *testing.T) {
	a := newZoomTestApp(view.Actual) // 2400x1600 at 1:1 in 1200x800: pan limits 600x400
	base := time.Now()
	pressPrimary(a, base, 600, 400)
	if !a.pointerDown {
		t.Fatal("press in Actual should start a drag")
	}
	a.handlePointer(layout.Context{Now: base.Add(20 * time.Millisecond)}, pointer.Event{
		Kind: pointer.Drag, PointerID: 1, Position: f32.Pt(500, 350),
	})
	if math.Abs(a.view.PanX-(-100)) > 1e-9 || math.Abs(a.view.PanY-(-50)) > 1e-9 {
		t.Fatalf("pan after drag = (%v, %v), want (-100, -50)", a.view.PanX, a.view.PanY)
	}
	// A drag with a different pointer ID is ignored.
	a.handlePointer(layout.Context{Now: base.Add(30 * time.Millisecond)}, pointer.Event{
		Kind: pointer.Drag, PointerID: 9, Position: f32.Pt(0, 0),
	})
	if math.Abs(a.view.PanX-(-100)) > 1e-9 || math.Abs(a.view.PanY-(-50)) > 1e-9 {
		t.Fatalf("drag with wrong pointer ID changed pan: (%v, %v)", a.view.PanX, a.view.PanY)
	}
	// Huge drag is clamped to the image bounds.
	a.handlePointer(layout.Context{Now: base.Add(40 * time.Millisecond)}, pointer.Event{
		Kind: pointer.Drag, PointerID: 1, Position: f32.Pt(-2000, -2000),
	})
	if math.Abs(a.view.PanX-(-600)) > 1e-9 || math.Abs(a.view.PanY-(-400)) > 1e-9 {
		t.Fatalf("clamped pan = (%v, %v), want (-600, -400)", a.view.PanX, a.view.PanY)
	}
	releasePrimary(a, base.Add(50*time.Millisecond), -2000, -2000)
	if a.pointerDown {
		t.Fatal("release should end the drag")
	}
	// Dragging after release is ignored.
	a.handlePointer(layout.Context{Now: base.Add(60 * time.Millisecond)}, pointer.Event{
		Kind: pointer.Drag, PointerID: 1, Position: f32.Pt(0, 0),
	})
	if math.Abs(a.view.PanX-(-600)) > 1e-9 {
		t.Fatalf("drag after release changed pan: %v", a.view.PanX)
	}

	// In Fit mode, presses do not start a drag and drag events do not pan.
	b := newZoomTestApp(view.Fit)
	pressPrimary(b, base, 100, 100)
	if b.pointerDown {
		t.Fatal("press in Fit should not start a drag")
	}
	b.handlePointer(layout.Context{Now: base.Add(20 * time.Millisecond)}, pointer.Event{
		Kind: pointer.Drag, PointerID: 1, Position: f32.Pt(300, 300),
	})
	if b.view.PanX != 0 || b.view.PanY != 0 || b.view.Mode != view.Fit {
		t.Fatalf("Fit drag changed state: %+v", b.view)
	}
	releasePrimary(b, base.Add(30*time.Millisecond), 300, 300)

	// Cancel ends an active drag.
	c := newZoomTestApp(view.Actual)
	pressPrimary(c, base, 600, 400)
	c.handlePointer(layout.Context{Now: base.Add(10 * time.Millisecond)}, pointer.Event{Kind: pointer.Cancel, PointerID: 1})
	if c.pointerDown {
		t.Fatal("cancel should end the drag")
	}
	c.handlePointer(layout.Context{Now: base.Add(20 * time.Millisecond)}, pointer.Event{
		Kind: pointer.Drag, PointerID: 1, Position: f32.Pt(500, 300),
	})
	if c.view.PanX != 0 || c.view.PanY != 0 {
		t.Fatalf("drag after cancel changed pan: %+v", c.view)
	}
}

func TestWheelZoomAnchoredAtPointer(t *testing.T) {
	a := newZoomTestApp(view.Actual) // fit scale 0.5, actual 1.0
	now := time.Now()
	pos := f32.Pt(900, 300) // anchor offset from centre (600,400) is (300,-100)
	scroll := func(at time.Time, dx, dy float32) {
		a.handleScroll(at, pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: pos, Scroll: f32.Pt(dx, dy)})
	}

	scroll(now, 0, -10) // one notch up: zoom in at pointer
	if a.view.Mode != view.Manual {
		t.Fatalf("mode = %v, want Manual", a.view.Mode)
	}
	if math.Abs(a.view.Zoom-1.25) > 1e-9 {
		t.Fatalf("zoom = %v, want 1.25", a.view.Zoom)
	}
	// Anchor invariance: (anchor - pan) / zoom must equal the original offset.
	if ax := (300 - a.view.PanX) / a.view.Zoom; math.Abs(ax-300) > 1e-6 {
		t.Fatalf("anchor X drifted: %v, want 300", ax)
	}
	if ay := (-100 - a.view.PanY) / a.view.Zoom; math.Abs(ay-(-100)) > 1e-6 {
		t.Fatalf("anchor Y drifted: %v, want -100", ay)
	}
	if math.Abs(a.view.PanX-(-75)) > 1e-6 || math.Abs(a.view.PanY-25) > 1e-6 {
		t.Fatalf("pan = (%v, %v), want (-75, 25)", a.view.PanX, a.view.PanY)
	}
	if !strings.Contains(a.toastText, "125%") {
		t.Fatalf("toast = %q, want 125%%", a.toastText)
	}

	// One notch down at the same pointer returns to 1:1 with no drift.
	scroll(now.Add(50*time.Millisecond), 0, 10)
	if a.view.Mode != view.Manual || math.Abs(a.view.Zoom-1) > 1e-9 {
		t.Fatalf("after zoom out: %+v, want Manual 1.0", a.view)
	}
	if math.Abs(a.view.PanX) > 1e-6 || math.Abs(a.view.PanY) > 1e-6 {
		t.Fatalf("pan = (%v, %v), want (0, 0)", a.view.PanX, a.view.PanY)
	}

	// Continue zooming out: 0.8, 0.64, 0.512, then Fit (fit scale 0.5).
	for i := 1; i <= 4; i++ {
		scroll(now.Add(time.Duration(50+i*20)*time.Millisecond), 0, 10)
		if i < 4 {
			if a.view.Mode != view.Manual {
				t.Fatalf("step %d: mode = %v, want Manual", i, a.view.Mode)
			}
		}
	}
	if a.view.Mode != view.Fit {
		t.Fatalf("mode after zooming below fit = %v, want Fit", a.view.Mode)
	}
	if a.view.PanX != 0 || a.view.PanY != 0 {
		t.Fatalf("pan after Fit = (%v, %v), want zero", a.view.PanX, a.view.PanY)
	}

	// Horizontal wheel/trackpad motion pans in zoom modes.
	a.view = view.State{Mode: view.Actual}
	scroll(now.Add(2*time.Second), 10, 0)
	if math.Abs(a.view.PanX-(-80)) > 1e-9 || a.view.PanY != 0 {
		t.Fatalf("horizontal scroll pan = (%v, %v), want (-80, 0)", a.view.PanX, a.view.PanY)
	}
	if a.view.Mode != view.Actual {
		t.Fatalf("horizontal scroll changed mode to %v", a.view.Mode)
	}

	// Small trackpad deltas accumulate before one zoom step, and leftover
	// partial scroll is discarded after an idle pause.
	a.view = view.State{Mode: view.Actual}
	a.resetPointer()
	t0 := now.Add(3 * time.Second)
	scroll(t0, 0, -4)
	scroll(t0.Add(10*time.Millisecond), 0, -5)
	if a.view.Mode != view.Actual {
		t.Fatalf("partial scroll changed zoom: %+v", a.view)
	}
	scroll(t0.Add(20*time.Millisecond), 0, -1) // total -10 -> one step
	if a.view.Mode != view.Manual || math.Abs(a.view.Zoom-1.25) > 1e-9 {
		t.Fatalf("accumulated scroll: %+v, want Manual 1.25", a.view)
	}
	scroll(t0.Add(400*time.Millisecond), 0, -5) // idle gap resets leftover, below threshold
	if math.Abs(a.view.Zoom-1.25) > 1e-9 {
		t.Fatalf("idle gap did not reset partial scroll: zoom %v", a.view.Zoom)
	}
}

func newWheelNavTestApp(t *testing.T) *App {
	t.Helper()
	entries := []scan.Entry{
		{Path: "/a.jpg", Name: "a.jpg"},
		{Path: "/b.jpg", Name: "b.jpg"},
		{Path: "/c.jpg", Name: "c.jpg"},
	}
	decode := func(string, int) (*image.NRGBA, imaging.Info, error) {
		return image.NewNRGBA(image.Rect(0, 0, 4, 4)), imaging.Info{}, nil
	}
	preview := func(src *image.NRGBA, _ int) *image.NRGBA { return src }
	ld := loader.New(loader.Options{Workers: 1, CacheBytes: 1 << 20, Decode: decode, MakePreview: preview})
	t.Cleanup(ld.Close)

	a := &App{
		w:           new(app.Window),
		cfg:         config.Default(),
		rootDir:     "/",
		seq:         sequence.New(entries, sequence.Ordered, true, rand.New(rand.NewSource(1))),
		ld:          ld,
		rotations:   map[string]int{},
		failed:      map[string]string{},
		held:        map[key.Name]bool{},
		winW:        1200,
		winH:        800,
		pxPerDp:     1,
		lastClickAt: time.Time{},
	}
	first, _ := a.seq.Current()
	a.showEntry(first, 1, false)
	// Simulate the current image having finished loading; the fake loader
	// result is not drained in these unit tests.
	a.tex = &texture{w: 4, h: 4}
	return a
}

func TestWheelNavigatesInFitModeWithX11Dedupe(t *testing.T) {
	a := newWheelNavTestApp(t)
	a.x11Backend = true
	now := time.Now()
	mk := func(scrollX, scrollY float32, ts time.Duration) pointer.Event {
		return pointer.Event{
			Kind:     pointer.Scroll,
			Source:   pointer.Mouse,
			Position: f32.Pt(600, 400),
			Scroll:   f32.Pt(scrollX, scrollY),
			Time:     ts,
		}
	}

	if a.currentPath != "/a.jpg" {
		t.Fatalf("initial path = %q, want /a.jpg", a.currentPath)
	}

	// Wheel down notch: Gio X11 delivers a press-half and release-half pair.
	// The first navigates exactly once; the matching second half is ignored.
	a.handleScroll(now, mk(0, 10, 100*time.Millisecond))
	if a.currentPath != "/b.jpg" || a.seq.Index() != 1 {
		t.Fatalf("after first notch: path=%q index=%d, want /b.jpg index 1", a.currentPath, a.seq.Index())
	}
	a.handleScroll(now.Add(10*time.Millisecond), mk(0, 10, 101*time.Millisecond))
	if a.currentPath != "/b.jpg" {
		t.Fatalf("release half of notch navigated again to %q", a.currentPath)
	}

	// Another notch inside the cooldown is dropped, including its pair.
	a.handleScroll(now.Add(40*time.Millisecond), mk(0, 10, 200*time.Millisecond))
	a.handleScroll(now.Add(45*time.Millisecond), mk(0, 10, 201*time.Millisecond))
	if a.currentPath != "/b.jpg" {
		t.Fatalf("notch during cooldown navigated to %q", a.currentPath)
	}

	// After the cooldown, one press+release pair advances exactly one image.
	now2 := now.Add(300 * time.Millisecond)
	a.handleScroll(now2, mk(0, 10, 300*time.Millisecond))
	a.handleScroll(now2.Add(10*time.Millisecond), mk(0, 10, 302*time.Millisecond))
	if a.currentPath != "/c.jpg" || a.seq.Index() != 2 {
		t.Fatalf("after second notch: path=%q index=%d, want /c.jpg index 2", a.currentPath, a.seq.Index())
	}

	// Wheel up goes back one image.
	now3 := now2.Add(250 * time.Millisecond)
	a.handleScroll(now3, mk(0, -10, 500*time.Millisecond))
	a.handleScroll(now3.Add(10*time.Millisecond), mk(0, -10, 501*time.Millisecond))
	if a.currentPath != "/b.jpg" || a.seq.Index() != 1 {
		t.Fatalf("after wheel up: path=%q index=%d, want /b.jpg index 1", a.currentPath, a.seq.Index())
	}

	// Positive horizontal scroll also advances; its pair counts once.
	now4 := now3.Add(250 * time.Millisecond)
	a.handleScroll(now4, mk(20, 0, 700*time.Millisecond))
	a.handleScroll(now4.Add(10*time.Millisecond), mk(20, 0, 701*time.Millisecond))
	if a.currentPath != "/c.jpg" {
		t.Fatalf("after horizontal notch: path=%q, want /c.jpg", a.currentPath)
	}
}

func TestWheelNavigationWithoutX11Dedupe(t *testing.T) {
	a := newWheelNavTestApp(t)
	a.x11Backend = false
	now := time.Now()
	ev := pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(600, 400), Scroll: f32.Pt(0, 10)}
	// On non-X11 backends every scroll event is a real event, not a pair.
	a.handleScroll(now, ev)
	if a.currentPath != "/b.jpg" {
		t.Fatalf("path = %q, want /b.jpg", a.currentPath)
	}
	a.handleScroll(now.Add(250*time.Millisecond), ev)
	if a.currentPath != "/c.jpg" {
		t.Fatalf("path = %q, want /c.jpg", a.currentPath)
	}
}

func TestTrackpadScrollAccumulatesBeforeNavigating(t *testing.T) {
	a := newWheelNavTestApp(t)
	a.x11Backend = false
	now := time.Now()
	ev := func(y float32) pointer.Event {
		return pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(600, 400), Scroll: f32.Pt(0, y)}
	}
	a.handleScroll(now, ev(4))
	a.handleScroll(now.Add(10*time.Millisecond), ev(3))
	if a.currentPath != "/a.jpg" {
		t.Fatalf("partial trackpad scroll navigated to %q", a.currentPath)
	}
	a.handleScroll(now.Add(20*time.Millisecond), ev(3)) // total 10
	if a.currentPath != "/b.jpg" {
		t.Fatalf("accumulated scroll should navigate to /b.jpg, got %q", a.currentPath)
	}
}

func TestPointerIgnoredWhileOverlayOpen(t *testing.T) {
	a := newWheelNavTestApp(t)
	a.helpOpen = true
	a.view = view.State{Mode: view.Actual}
	a.handleScroll(time.Now(), pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(900, 300), Scroll: f32.Pt(0, -10)})
	if a.view.Mode != view.Actual || a.view.Zoom != 0 {
		t.Fatalf("scroll during help overlay changed view: %+v", a.view)
	}
	pressPrimary(a, time.Now(), 100, 100)
	if a.pointerDown {
		t.Fatal("press during help overlay started drag")
	}
	// Close help and confirm Fit-mode wheel navigation still works afterwards.
	a.helpOpen = false
	a.view = view.State{Mode: view.Fit}
	now := time.Now()
	a.handleScroll(now, pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(600, 400), Scroll: f32.Pt(0, 10)})
	if a.currentPath != "/b.jpg" {
		t.Fatalf("after closing overlay, wheel should navigate to /b.jpg, got %q", a.currentPath)
	}
}
