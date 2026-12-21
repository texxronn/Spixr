package view

import (
	"fmt"
	"math"
	"testing"
)

func statesExactlyEqual(a, b State) bool {
	return a.Mode == b.Mode &&
		a.Zoom == b.Zoom &&
		a.PanX == b.PanX &&
		a.PanY == b.PanY &&
		a.Rotation == b.Rotation
}

func requireAnchorInvariant(t *testing.T, context string, ax, ay, panX, panY, scale, pointX, pointY float64) {
	t.Helper()
	if math.IsNaN(scale) || math.IsInf(scale, 0) || scale <= 0 {
		t.Fatalf("%s: scale = %v, want finite positive", context, scale)
	}
	requireApprox(t, context+" anchor X", (ax-panX)/scale, pointX)
	requireApprox(t, context+" anchor Y", (ay-panY)/scale, pointY)
}

func TestZoomAtCenterEquivalence(t *testing.T) {
	states := []struct {
		name string
		s    State
	}{
		{"fit", State{Mode: Fit}},
		{"fitRotated", State{Mode: Fit, Rotation: 90}},
		{"actual", State{Mode: Actual, PanX: 100, PanY: -60}},
		{"actualRotated", State{Mode: Actual, PanX: -40, PanY: 25, Rotation: 270}},
		{"manual", State{Mode: Manual, Zoom: 2, PanX: 120, PanY: -60}},
		{"manualRotated", State{Mode: Manual, Zoom: 1.5, PanX: 50, PanY: -100, Rotation: 180}},
		{"manualNearMax", State{Mode: Manual, Zoom: 15, PanX: 1000, PanY: -500}},
		{"manualAtMax", State{Mode: Manual, Zoom: MaxZoom, PanX: 100, PanY: 50}},
		{"manualBelowFloor", State{Mode: Manual, Zoom: 0.2}},
		{"manualUpscaleFloor", State{Mode: Manual, Zoom: 1.0}},
		{"manualUpscaleFloorTransition", State{Mode: Manual, Zoom: 1.024}},
		{"manualUpscaleAboveFit", State{Mode: Manual, Zoom: 3, PanX: 10, PanY: 5}},
		{"unknownMode", State{Mode: Mode(7), PanX: 30, PanY: -20}},
	}
	dims := []struct {
		name       string
		imgW, imgH int
		winW, winH int
		allow      bool
	}{
		{"landscape", 4000, 3000, 800, 600, false},
		{"portrait", 1000, 4000, 800, 600, false},
		{"upscaled", 100, 100, 200, 200, true},
		{"upscaledOff", 100, 100, 200, 200, false},
		{"rotatedWindow", 1600, 900, 700, 1000, false},
		{"zeroWindow", 1000, 500, 0, 0, false},
		{"zeroImage", 0, 0, 800, 600, true},
		{"negativeDims", -100, -50, -10, -20, false},
		{"hugeDims", math.MaxInt, 1, 1, math.MaxInt, true},
	}

	for _, st := range states {
		for _, dm := range dims {
			t.Run(st.name+"/"+dm.name, func(t *testing.T) {
				start := st.s

				inPlain, inAt := start, start
				inPlain.ZoomIn(dm.imgW, dm.imgH, dm.winW, dm.winH, dm.allow)
				inAt.ZoomInAt(0, 0, dm.imgW, dm.imgH, dm.winW, dm.winH, dm.allow)
				requireFiniteState(t, "ZoomIn", inPlain)
				requireFiniteState(t, "ZoomInAt", inAt)
				if !statesExactlyEqual(inPlain, inAt) {
					t.Errorf("ZoomIn = %+v, ZoomInAt(0, 0) = %+v; want identical", inPlain, inAt)
				}
				sPlain := inPlain.Scale(dm.imgW, dm.imgH, dm.winW, dm.winH, dm.allow)
				sAt := inAt.Scale(dm.imgW, dm.imgH, dm.winW, dm.winH, dm.allow)
				if sPlain != sAt {
					t.Errorf("Scale after ZoomIn = %v, after ZoomInAt(0, 0) = %v; want identical", sPlain, sAt)
				}

				outPlain, outAt := start, start
				outPlain.ZoomOut(dm.imgW, dm.imgH, dm.winW, dm.winH, dm.allow)
				outAt.ZoomOutAt(0, 0, dm.imgW, dm.imgH, dm.winW, dm.winH, dm.allow)
				requireFiniteState(t, "ZoomOut", outPlain)
				requireFiniteState(t, "ZoomOutAt", outAt)
				if !statesExactlyEqual(outPlain, outAt) {
					t.Errorf("ZoomOut = %+v, ZoomOutAt(0, 0) = %+v; want identical", outPlain, outAt)
				}
				sPlain = outPlain.Scale(dm.imgW, dm.imgH, dm.winW, dm.winH, dm.allow)
				sAt = outAt.Scale(dm.imgW, dm.imgH, dm.winW, dm.winH, dm.allow)
				if sPlain != sAt {
					t.Errorf("Scale after ZoomOut = %v, after ZoomOutAt(0, 0) = %v; want identical", sPlain, sAt)
				}
			})
		}
	}
}

func TestZoomInAtAnchorInvariance(t *testing.T) {
	cases := []struct {
		name         string
		start        State
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
		ax, ay       float64
	}{
		{
			name: "fitToManual", start: State{Mode: Fit},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600,
			ax: 100, ay: 50,
		},
		{
			name: "fitToManualUpscale", start: State{Mode: Fit},
			imgW: 400, imgH: 300, winW: 800, winH: 620, allowUpscale: true,
			ax: 100, ay: 120,
		},
		{
			name: "actualToManual", start: State{Mode: Actual, PanX: 100, PanY: -80},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600,
			ax: 200, ay: 150,
		},
		{
			name: "manualLandscape", start: State{Mode: Manual, Zoom: 2, PanX: 120, PanY: -60},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600,
			ax: -150, ay: 80,
		},
		{
			name: "manualPortrait", start: State{Mode: Manual, Zoom: 1, PanX: 30, PanY: -20},
			imgW: 1000, imgH: 4000, winW: 1200, winH: 500,
			ax: 240, ay: -120,
		},
		{
			name: "manualRotated90", start: State{Mode: Manual, Zoom: 1.5, PanX: 50, PanY: -100, Rotation: 90},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600,
			ax: 120, ay: -60,
		},
		{
			name: "manualRotated180", start: State{Mode: Manual, Zoom: 1.2, PanX: -100, PanY: 50, Rotation: 180},
			imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			ax: 150, ay: -80,
		},
		{
			name: "manualRotated270", start: State{Mode: Manual, Zoom: 0.9, PanX: 20, PanY: -30, Rotation: 270},
			imgW: 1600, imgH: 900, winW: 700, winH: 1000,
			ax: -180, ay: 120,
		},
		{
			name: "upscaleAboveFit", start: State{Mode: Manual, Zoom: 3, PanX: 10, PanY: 5},
			imgW: 100, imgH: 100, winW: 200, winH: 200, allowUpscale: true,
			ax: 50, ay: 30,
		},
		{
			name: "actualUpscale", start: State{Mode: Actual, PanX: 50, PanY: -30},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600, allowUpscale: true,
			ax: 100, ay: 80,
		},
		{
			name: "manualHighZoom", start: State{Mode: Manual, Zoom: 10, PanX: 2000, PanY: -1000},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600,
			ax: 300, ay: 200,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cur := tc.start.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			ratio := (cur * ZoomStep) / cur
			next := cur * ZoomStep
			if next > MaxZoom+testEps {
				t.Fatalf("test case setup would clamp at MaxZoom: cur=%v next=%v", cur, next)
			}
			pointX := (tc.ax - tc.start.PanX) / cur
			pointY := (tc.ay - tc.start.PanY) / cur
			wantPanX := tc.ax - (tc.ax-tc.start.PanX)*ratio
			wantPanY := tc.ay - (tc.ay-tc.start.PanY)*ratio

			s := tc.start
			s.ZoomInAt(tc.ax, tc.ay, tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			requireFiniteState(t, "ZoomInAt", s)
			if s.Mode != Manual {
				t.Fatalf("Mode = %v, want Manual", s.Mode)
			}
			if s.Rotation != tc.start.Rotation {
				t.Errorf("Rotation = %d, want %d", s.Rotation, tc.start.Rotation)
			}
			scale := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			requireApprox(t, "Zoom", s.Zoom, next)
			requireApprox(t, "Scale", scale, next)
			requireApprox(t, "PanX", s.PanX, wantPanX)
			requireApprox(t, "PanY", s.PanY, wantPanY)
			requireAnchorInvariant(t, "ZoomInAt", tc.ax, tc.ay, s.PanX, s.PanY, scale, pointX, pointY)
		})
	}
}

func TestZoomOutAtAnchorInvariance(t *testing.T) {
	cases := []struct {
		name         string
		start        State
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
		ax, ay       float64
		wantScale    float64
		wantPanX     float64
		wantPanY     float64
	}{
		{
			name: "manualNonSnap", start: State{Mode: Manual, Zoom: 2.5, PanX: 187.5, PanY: -95},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600,
			ax: -150, ay: 80,
			wantScale: 2.0, wantPanX: 120, wantPanY: -60,
		},
		{
			name: "actualToManual", start: State{Mode: Actual, PanX: 100, PanY: -50},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600,
			ax: 150, ay: 100,
			wantScale: 0.8, wantPanX: 110, wantPanY: -20,
		},
		{
			name: "manualRotated90", start: State{Mode: Manual, Zoom: 1.5, PanX: 50, PanY: -100, Rotation: 90},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600,
			ax: 120, ay: -60,
			wantScale: 1.2, wantPanX: 64, wantPanY: -92,
		},
		{
			name: "manualRotated180", start: State{Mode: Manual, Zoom: 1.5, PanX: -100, PanY: 50, Rotation: 180},
			imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			ax: 150, ay: -80,
			wantScale: 1.2, wantPanX: -50, wantPanY: 24,
		},
		{
			name: "manualPortrait", start: State{Mode: Manual, Zoom: 1.5, PanX: 20, PanY: -1000},
			imgW: 1000, imgH: 4000, winW: 1100, winH: 500,
			ax: 100, ay: 200,
			wantScale: 1.2, wantPanX: 36, wantPanY: -760,
		},
		{
			name: "upscaleAboveFit", start: State{Mode: Manual, Zoom: 3, PanX: 10, PanY: 5},
			imgW: 100, imgH: 100, winW: 200, winH: 200, allowUpscale: true,
			ax: 50, ay: 30,
			wantScale: 2.4, wantPanX: 18, wantPanY: 10,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cur := tc.start.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			next := cur / ZoomStep
			requireApprox(t, "test setup next scale", next, tc.wantScale)
			pointX := (tc.ax - tc.start.PanX) / cur
			pointY := (tc.ay - tc.start.PanY) / cur

			s := tc.start
			s.ZoomOutAt(tc.ax, tc.ay, tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			requireFiniteState(t, "ZoomOutAt", s)
			if s.Mode != Manual {
				t.Fatalf("Mode = %v, want Manual", s.Mode)
			}
			if s.Rotation != tc.start.Rotation {
				t.Errorf("Rotation = %d, want %d", s.Rotation, tc.start.Rotation)
			}
			scale := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			requireApprox(t, "Zoom", s.Zoom, tc.wantScale)
			requireApprox(t, "Scale", scale, tc.wantScale)
			requireApprox(t, "PanX", s.PanX, tc.wantPanX)
			requireApprox(t, "PanY", s.PanY, tc.wantPanY)
			requireAnchorInvariant(t, "ZoomOutAt", tc.ax, tc.ay, s.PanX, s.PanY, scale, pointX, pointY)
		})
	}
}

func TestZoomOutAtSnapAndFloor(t *testing.T) {
	t.Run("snapToFitResetsPan", func(t *testing.T) {
		const imgW, imgH, winW, winH = 2000, 1000, 800, 600
		s := State{Mode: Manual, Zoom: 0.5, PanX: 50, PanY: 0}
		requireApprox(t, "start scale", s.Scale(imgW, imgH, winW, winH, false), 0.5)
		s.ZoomOutAt(200, 150, imgW, imgH, winW, winH, false)
		requireFiniteState(t, "ZoomOutAt", s)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit", s.Mode)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan after Fit snap = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, false), 0.4)
	})

	t.Run("snapPreservesRotation", func(t *testing.T) {
		const imgW, imgH, winW, winH = 2000, 1000, 800, 600
		s := State{Mode: Manual, Zoom: 0.5, PanX: 0, PanY: 100, Rotation: 90}
		fit := FitScale(1000, 2000, winW, winH, false) // 0.3
		requireApprox(t, "fit", fit, 0.3)
		requireApprox(t, "bounds at 0.5", s.Scale(imgW, imgH, winW, winH, false), 0.5)
		// 0.5 / 1.25 = 0.4 > fit 0.3: first step is Manual.
		s.ZoomOutAt(100, 100, imgW, imgH, winW, winH, false)
		if s.Mode != Manual {
			t.Fatalf("Mode after first ZoomOutAt = %v, want Manual", s.Mode)
		}
		requireApprox(t, "manual scale", s.Scale(imgW, imgH, winW, winH, false), 0.4)
		// 0.4 / 1.25 = 0.32 > 0.3: still Manual.
		s.ZoomOutAt(100, 100, imgW, imgH, winW, winH, false)
		if s.Mode != Manual {
			t.Fatalf("Mode after second ZoomOutAt = %v, want Manual", s.Mode)
		}
		requireApprox(t, "manual scale", s.Scale(imgW, imgH, winW, winH, false), 0.32)
		// 0.32 / 1.25 = 0.256 <= 0.3: snaps to Fit and resets pan.
		s.ZoomOutAt(100, 100, imgW, imgH, winW, winH, false)
		requireFiniteState(t, "ZoomOutAt", s)
		if s.Mode != Fit {
			t.Fatalf("Mode after snap = %v, want Fit", s.Mode)
		}
		if s.Rotation != 90 {
			t.Fatalf("Rotation = %d, want 90", s.Rotation)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan after snap = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, false), fit)
	})

	t.Run("anchoredSequenceLandsInFit", func(t *testing.T) {
		const imgW, imgH, winW, winH = 4000, 3000, 1000, 750
		const ax, ay = 30.0, 20.0
		s := State{Mode: Actual}
		// fit = 0.25 (same aspect as the window). cur = 1 and pan = 0, so
		// the image point under the anchor is (30, 20); the anchor is small
		// enough that pan stays within bounds until the final Fit snap.
		pointX, pointY := ax, ay
		wantScales := []float64{0.8, 0.64, 0.512, 0.4096, 0.32768, 0.262144}
		for i, want := range wantScales {
			s.ZoomOutAt(ax, ay, imgW, imgH, winW, winH, false)
			requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
			if s.Mode != Manual {
				t.Fatalf("step %d: Mode = %v, want Manual", i+1, s.Mode)
			}
			scale := s.Scale(imgW, imgH, winW, winH, false)
			requireApprox(t, fmt.Sprintf("step %d scale", i+1), scale, want)
			requireApprox(t, fmt.Sprintf("step %d PanX", i+1), s.PanX, ax-pointX*scale)
			requireApprox(t, fmt.Sprintf("step %d PanY", i+1), s.PanY, ay-pointY*scale)
			requireAnchorInvariant(t, fmt.Sprintf("step %d", i+1), ax, ay, s.PanX, s.PanY, scale, pointX, pointY)
		}
		s.ZoomOutAt(ax, ay, imgW, imgH, winW, winH, false)
		requireFiniteState(t, "snap", s)
		if s.Mode != Fit {
			t.Fatalf("Mode after snap = %v, want Fit", s.Mode)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan after snap = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, false), 0.25)
	})

	t.Run("fitUpscaleFloorAnchored", func(t *testing.T) {
		const imgW, imgH, winW, winH = 100, 100, 200, 200
		const ax, ay = 50.0, 30.0
		s := State{Mode: Manual, Zoom: 3, PanX: 10, PanY: 5}
		cur := s.Scale(imgW, imgH, winW, winH, true)
		requireApprox(t, "start scale", cur, 3)
		pointX := (ax - 10) / cur
		pointY := (ay - 5) / cur

		// First step: 3 -> 2.4 (still above the upscaled fit of 2.0).
		s.ZoomOutAt(ax, ay, imgW, imgH, winW, winH, true)
		requireFiniteState(t, "step 1", s)
		if s.Mode != Manual {
			t.Fatalf("step 1: Mode = %v, want Manual", s.Mode)
		}
		scale := s.Scale(imgW, imgH, winW, winH, true)
		requireApprox(t, "step 1 scale", scale, 2.4)
		requireApprox(t, "step 1 PanX", s.PanX, 18)
		requireApprox(t, "step 1 PanY", s.PanY, 10)
		requireAnchorInvariant(t, "step 1", ax, ay, s.PanX, s.PanY, scale, pointX, pointY)

		// Later steps pass through fit=2.0 and clamp at the 1.0 manual floor.
		// Once the image fits inside the viewport, pan clamps to zero.
		rest := []float64{1.92, 1.536, 1.2288, 1.0, 1.0}
		for i, want := range rest {
			s.ZoomOutAt(ax, ay, imgW, imgH, winW, winH, true)
			requireFiniteState(t, fmt.Sprintf("rest step %d", i+1), s)
			if s.Mode != Manual {
				t.Fatalf("rest step %d: Mode = %v, want Manual (must not snap to upscaled Fit)", i+1, s.Mode)
			}
			got := s.Scale(imgW, imgH, winW, winH, true)
			requireApprox(t, fmt.Sprintf("rest step %d scale", i+1), got, want)
			requireApprox(t, fmt.Sprintf("rest step %d Zoom", i+1), s.Zoom, want)
			if s.PanX != 0 || s.PanY != 0 {
				t.Fatalf("rest step %d: pan = (%v, %v), want (0, 0) after clamp", i+1, s.PanX, s.PanY)
			}
		}
	})
}

func TestZoomAtEdgeClamping(t *testing.T) {
	tests := []struct {
		name         string
		start        State
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
		zoomOut      bool
		ax, ay       float64
		wantScale    float64
		wantPanX     float64
		wantPanY     float64
	}{
		{
			name: "zoomInCornerFromFit", start: State{Mode: Fit},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600,
			ax: 400, ay: 300,
			wantScale: 0.25, wantPanX: -100, wantPanY: -75,
		},
		{
			name: "zoomOutClampsPositive", start: State{Mode: Manual, Zoom: 2, PanX: 800, PanY: 300},
			imgW: 1000, imgH: 500, winW: 400, winH: 400, zoomOut: true,
			ax: 150, ay: -150,
			wantScale: 1.6, wantPanX: 600, wantPanY: 200,
		},
		{
			name: "zoomOutClampsNegative", start: State{Mode: Manual, Zoom: 2, PanX: -800, PanY: -300},
			imgW: 1000, imgH: 500, winW: 400, winH: 400, zoomOut: true,
			ax: -150, ay: 150,
			wantScale: 1.6, wantPanX: -600, wantPanY: -200,
		},
		{
			name: "zoomInFarAnchorClamps", start: State{Mode: Manual, Zoom: 2, PanX: 800, PanY: 300},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			ax: 10000, ay: -10000,
			wantScale: 2.5, wantPanX: -1050, wantPanY: 425,
		},
		{
			name: "zoomOutFarAnchorClamps", start: State{Mode: Manual, Zoom: 2, PanX: 100, PanY: 50},
			imgW: 1000, imgH: 500, winW: 400, winH: 400, zoomOut: true,
			ax: -10000, ay: 10000,
			wantScale: 1.6, wantPanX: -600, wantPanY: 200,
		},
		{
			name: "zoomOutRotated90Clamps", start: State{Mode: Manual, Zoom: 2, PanX: 2600, PanY: 3700, Rotation: 90},
			imgW: 4000, imgH: 3000, winW: 800, winH: 600, zoomOut: true,
			ax: 350, ay: 250,
			wantScale: 1.6, wantPanX: 2000, wantPanY: 2900,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.start
			if tc.zoomOut {
				s.ZoomOutAt(tc.ax, tc.ay, tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			} else {
				s.ZoomInAt(tc.ax, tc.ay, tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			}
			requireFiniteState(t, "zoom", s)
			if s.Mode != Manual {
				t.Fatalf("Mode = %v, want Manual", s.Mode)
			}
			if s.Rotation != tc.start.Rotation {
				t.Errorf("Rotation = %d, want %d", s.Rotation, tc.start.Rotation)
			}
			scale := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			requireApprox(t, "Scale", scale, tc.wantScale)
			requireApprox(t, "PanX", s.PanX, tc.wantPanX)
			requireApprox(t, "PanY", s.PanY, tc.wantPanY)

			// Verify the clamped pan lies on the exact pannable bound where the
			// anchor would have pushed it past the edge.
			effW, effH := s.EffectiveSize(tc.imgW, tc.imgH)
			maxX := math.Max(0, (float64(effW)*scale-float64(tc.winW))/2)
			maxY := math.Max(0, (float64(effH)*scale-float64(tc.winH))/2)
			if math.Abs(s.PanX) > maxX+testEps || math.Abs(s.PanY) > maxY+testEps {
				t.Errorf("pan = (%v, %v) outside bounds (%v, %v)", s.PanX, s.PanY, maxX, maxY)
			}
		})
	}
}

func TestZoomAtNonFiniteAnchors(t *testing.T) {
	anchors := []struct {
		name   string
		ax, ay float64
		wantX  float64
		wantY  float64
	}{
		{"nanNan", math.NaN(), math.NaN(), 0, 0},
		{"posInfNegInf", math.Inf(1), math.Inf(-1), 0, 0},
		{"negInfPosInf", math.Inf(-1), math.Inf(1), 0, 0},
		{"nanAndValue", math.NaN(), 50, 0, 50},
		{"valueAndNan", 50, math.NaN(), 50, 0},
		{"posInfAndValue", math.Inf(1), 50, 0, 50},
		{"valueAndNegInf", 50, math.Inf(-1), 50, 0},
	}
	const imgW, imgH, winW, winH = 4000, 3000, 800, 600
	for _, ac := range anchors {
		t.Run("zoomIn/"+ac.name, func(t *testing.T) {
			start := State{Mode: Manual, Zoom: 2, PanX: 120, PanY: -60}
			got, want := start, start
			got.ZoomInAt(ac.ax, ac.ay, imgW, imgH, winW, winH, false)
			want.ZoomInAt(ac.wantX, ac.wantY, imgW, imgH, winW, winH, false)
			requireFiniteState(t, "ZoomInAt", got)
			if !statesExactlyEqual(got, want) {
				t.Errorf("ZoomInAt(%v, %v) = %+v, want same as sanitized (%v, %v) = %+v",
					ac.ax, ac.ay, got, ac.wantX, ac.wantY, want)
			}
		})
		t.Run("zoomOut/"+ac.name, func(t *testing.T) {
			start := State{Mode: Manual, Zoom: 2.5, PanX: 187.5, PanY: -95}
			got, want := start, start
			got.ZoomOutAt(ac.ax, ac.ay, imgW, imgH, winW, winH, false)
			want.ZoomOutAt(ac.wantX, ac.wantY, imgW, imgH, winW, winH, false)
			requireFiniteState(t, "ZoomOutAt", got)
			if !statesExactlyEqual(got, want) {
				t.Errorf("ZoomOutAt(%v, %v) = %+v, want same as sanitized (%v, %v) = %+v",
					ac.ax, ac.ay, got, ac.wantX, ac.wantY, want)
			}
		})
	}

	t.Run("degenerateStatesAndDims", func(t *testing.T) {
		states := []struct {
			name string
			s    State
		}{
			{"zero", State{}},
			{"fitInf", State{Mode: Fit, Zoom: math.Inf(1), PanX: math.Inf(1), PanY: math.Inf(-1)}},
			{"actualNaN", State{Mode: Actual, Zoom: math.NaN(), PanX: math.NaN(), PanY: math.NaN()}},
			{"manualNaN", State{Mode: Manual, Zoom: math.NaN(), PanX: math.NaN(), PanY: math.NaN(), Rotation: 270}},
			{"manualInf", State{Mode: Manual, Zoom: math.Inf(1), PanX: math.Inf(-1), PanY: math.Inf(1), Rotation: 90}},
			{"unknown", State{Mode: Mode(42), Zoom: math.NaN(), PanX: math.Inf(1), PanY: math.NaN()}},
		}
		dims := []struct {
			name       string
			w, h       int
			winW, winH int
		}{
			{"allZero", 0, 0, 0, 0},
			{"negative", -100, -50, -10, -20},
			{"zeroWindow", 1000, 500, 0, 0},
			{"huge", math.MaxInt, math.MaxInt, 1, 1},
		}
		anchorPairs := [][2]float64{
			{math.NaN(), math.Inf(1)},
			{math.Inf(-1), math.NaN()},
		}
		for _, st := range states {
			for _, dm := range dims {
				for _, allow := range []bool{false, true} {
					for _, ap := range anchorPairs {
						for _, zoomOut := range []bool{false, true} {
							op := "ZoomInAt"
							if zoomOut {
								op = "ZoomOutAt"
							}
							context := fmt.Sprintf("%s/%s/%s/%v/%v,%v", op, st.name, dm.name, allow, ap[0], ap[1])
							s := st.s
							if zoomOut {
								s.ZoomOutAt(ap[0], ap[1], dm.w, dm.h, dm.winW, dm.winH, allow)
							} else {
								s.ZoomInAt(ap[0], ap[1], dm.w, dm.h, dm.winW, dm.winH, allow)
							}
							requireFiniteState(t, context, s)
							sc := s.Scale(dm.w, dm.h, dm.winW, dm.winH, allow)
							if math.IsNaN(sc) || math.IsInf(sc, 0) || sc <= 0 {
								t.Errorf("%s: Scale = %v, want finite positive", context, sc)
							}
						}
					}
				}
			}
		}
	})
}

func TestZoomAtNoOpCases(t *testing.T) {
	t.Run("zoomInAtMaxZoomLeavesPan", func(t *testing.T) {
		const imgW, imgH, winW, winH = 1000, 500, 400, 400
		s := State{Mode: Manual, Zoom: MaxZoom, PanX: 100, PanY: 50}
		s.ZoomInAt(200, 100, imgW, imgH, winW, winH, false)
		requireFiniteState(t, "ZoomInAt", s)
		if s.Mode != Manual || s.Zoom != MaxZoom {
			t.Fatalf("state = %+v, want Manual with Zoom %v", s, MaxZoom)
		}
		if s.PanX != 100 || s.PanY != 50 {
			t.Fatalf("pan = (%v, %v), want unchanged (100, 50) at MaxZoom no-op", s.PanX, s.PanY)
		}
		requireApprox(t, "scale", s.Scale(imgW, imgH, winW, winH, false), MaxZoom)
	})

	t.Run("zoomInAtFitAtOrAboveMaxZoom", func(t *testing.T) {
		cases := []struct {
			name       string
			imgW, imgH int
			winW, winH int
			want       float64
		}{
			{"exactMax", 100, 100, 1600, 1600, MaxZoom},
			{"aboveMax", 1, 1, 400, 400, 400},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				s := State{Mode: Fit}
				before := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, true)
				requireApprox(t, "setup fit", before, tc.want)
				s.ZoomInAt(300, 200, tc.imgW, tc.imgH, tc.winW, tc.winH, true)
				requireFiniteState(t, "ZoomInAt", s)
				if s.Mode != Fit {
					t.Fatalf("Mode = %v, want Fit (no change allowed when fit >= MaxZoom)", s.Mode)
				}
				if s.PanX != 0 || s.PanY != 0 {
					t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
				}
				requireApprox(t, "scale", s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, true), tc.want)
			})
		}
	})

	t.Run("zoomOutAtFitIsNoOp", func(t *testing.T) {
		cases := []struct {
			name         string
			start        State
			imgW, imgH   int
			winW, winH   int
			allowUpscale bool
		}{
			{
				name: "downscaledRotated", start: State{Mode: Fit, Zoom: 2.5, Rotation: 90},
				imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			},
			{
				name: "upscaled", start: State{Mode: Fit, Zoom: 2.5},
				imgW: 100, imgH: 100, winW: 200, winH: 200, allowUpscale: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				before := tc.start.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
				s := tc.start
				s.ZoomOutAt(200, 100, tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
				requireFiniteState(t, "ZoomOutAt", s)
				if s.Mode != Fit || s.Rotation != tc.start.Rotation || s.Zoom != tc.start.Zoom {
					t.Fatalf("state = %+v, want unchanged Fit state", s)
				}
				if s.PanX != 0 || s.PanY != 0 {
					t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
				}
				requireApprox(t, "scale", s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale), before)
			})
		}
	})

	t.Run("zoomOutAtManualFloorNoOp", func(t *testing.T) {
		const imgW, imgH, winW, winH = 100, 100, 200, 200
		s := State{Mode: Manual, Zoom: 1.0}
		for i := 0; i < 2; i++ {
			s.ZoomOutAt(100, 50, imgW, imgH, winW, winH, true)
			requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
			if s.Mode != Manual {
				t.Fatalf("step %d: Mode = %v, want Manual", i+1, s.Mode)
			}
			requireApprox(t, fmt.Sprintf("step %d Zoom", i+1), s.Zoom, 1.0)
			requireApprox(t, fmt.Sprintf("step %d Scale", i+1),
				s.Scale(imgW, imgH, winW, winH, true), 1.0)
			if s.PanX != 0 || s.PanY != 0 {
				t.Fatalf("step %d: pan = (%v, %v), want (0, 0)", i+1, s.PanX, s.PanY)
			}
		}
	})

	t.Run("zoomOutAtActualUpscaledNoOp", func(t *testing.T) {
		const imgW, imgH, winW, winH = 100, 100, 200, 200
		s := State{Mode: Actual}
		for i := 0; i < 2; i++ {
			s.ZoomOutAt(100, 50, imgW, imgH, winW, winH, true)
			requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
			if s.Mode != Actual {
				t.Fatalf("step %d: Mode = %v, want Actual", i+1, s.Mode)
			}
			requireApprox(t, fmt.Sprintf("step %d Scale", i+1),
				s.Scale(imgW, imgH, winW, winH, true), 1.0)
			if s.PanX != 0 || s.PanY != 0 {
				t.Fatalf("step %d: pan = (%v, %v), want (0, 0)", i+1, s.PanX, s.PanY)
			}
		}
	})
}

func TestZoomAtWheelSequences(t *testing.T) {
	t.Run("sameAnchorSameAspectRoundTrip", func(t *testing.T) {
		const imgW, imgH, winW, winH = 4000, 3000, 800, 600
		const ax, ay = 320.0, 240.0
		s := State{Mode: Fit}
		fit := s.Scale(imgW, imgH, winW, winH, false)
		requireApprox(t, "fit", fit, 0.2)
		pointX, pointY := ax/fit, ay/fit
		wantScale := fit

		for i := 0; i < 6; i++ {
			wantScale *= ZoomStep
			s.ZoomInAt(ax, ay, imgW, imgH, winW, winH, false)
			requireFiniteState(t, fmt.Sprintf("zoom in %d", i+1), s)
			if s.Mode != Manual {
				t.Fatalf("zoom in %d: Mode = %v, want Manual", i+1, s.Mode)
			}
			scale := s.Scale(imgW, imgH, winW, winH, false)
			requireApprox(t, fmt.Sprintf("zoom in %d scale", i+1), scale, wantScale)
			requireApprox(t, fmt.Sprintf("zoom in %d Zoom", i+1), s.Zoom, wantScale)
			requireApprox(t, fmt.Sprintf("zoom in %d PanX", i+1), s.PanX, ax-pointX*scale)
			requireApprox(t, fmt.Sprintf("zoom in %d PanY", i+1), s.PanY, ay-pointY*scale)
			requireAnchorInvariant(t, fmt.Sprintf("zoom in %d", i+1), ax, ay, s.PanX, s.PanY, scale, pointX, pointY)
		}

		for i := 0; i < 5; i++ {
			wantScale /= ZoomStep
			s.ZoomOutAt(ax, ay, imgW, imgH, winW, winH, false)
			requireFiniteState(t, fmt.Sprintf("zoom out %d", i+1), s)
			if s.Mode != Manual {
				t.Fatalf("zoom out %d: Mode = %v, want Manual", i+1, s.Mode)
			}
			scale := s.Scale(imgW, imgH, winW, winH, false)
			requireApprox(t, fmt.Sprintf("zoom out %d scale", i+1), scale, wantScale)
			requireApprox(t, fmt.Sprintf("zoom out %d PanX", i+1), s.PanX, ax-pointX*scale)
			requireApprox(t, fmt.Sprintf("zoom out %d PanY", i+1), s.PanY, ay-pointY*scale)
			requireAnchorInvariant(t, fmt.Sprintf("zoom out %d", i+1), ax, ay, s.PanX, s.PanY, scale, pointX, pointY)
		}

		// One more step lands cleanly in Fit and recentres.
		s.ZoomOutAt(ax, ay, imgW, imgH, winW, winH, false)
		requireFiniteState(t, "final zoom out", s)
		if s.Mode != Fit {
			t.Fatalf("final Mode = %v, want Fit", s.Mode)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("final pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		requireApprox(t, "final scale", s.Scale(imgW, imgH, winW, winH, false), fit)
	})

	t.Run("mixedInOutFromActualRoundTrip", func(t *testing.T) {
		const imgW, imgH, winW, winH = 4000, 3000, 800, 600
		const startPanX, startPanY = 100.0, -50.0
		const ax, ay = 150.0, 100.0
		s := State{Mode: Actual, PanX: startPanX, PanY: startPanY}
		cur0 := s.Scale(imgW, imgH, winW, winH, false)
		pointX := (ax - startPanX) / cur0
		pointY := (ay - startPanY) / cur0
		ops := []struct {
			name      string
			zoomOut   bool
			wantScale float64
		}{
			{"in1", false, 1.25},
			{"in2", false, 1.5625},
			{"out1", true, 1.25},
			{"out2", true, 1.0},
		}
		for _, op := range ops {
			if op.zoomOut {
				s.ZoomOutAt(ax, ay, imgW, imgH, winW, winH, false)
			} else {
				s.ZoomInAt(ax, ay, imgW, imgH, winW, winH, false)
			}
			requireFiniteState(t, op.name, s)
			if s.Mode != Manual {
				t.Fatalf("%s: Mode = %v, want Manual", op.name, s.Mode)
			}
			scale := s.Scale(imgW, imgH, winW, winH, false)
			requireApprox(t, op.name+" scale", scale, op.wantScale)
			requireApprox(t, op.name+" PanX", s.PanX, ax-pointX*scale)
			requireApprox(t, op.name+" PanY", s.PanY, ay-pointY*scale)
			requireAnchorInvariant(t, op.name, ax, ay, s.PanX, s.PanY, scale, pointX, pointY)
		}
		if s.Mode != Manual {
			t.Fatalf("final Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "final Zoom", s.Zoom, 1.0)
		requireApprox(t, "final PanX", s.PanX, startPanX)
		requireApprox(t, "final PanY", s.PanY, startPanY)
	})
}
