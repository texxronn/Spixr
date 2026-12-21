package view

import (
	"fmt"
	"math"
	"testing"
)

const testEps = 1e-9

func approxFloat(got, want float64) bool {
	diff := math.Abs(got - want)
	if diff <= testEps {
		return true
	}
	mag := math.Max(math.Abs(got), math.Abs(want))
	return diff <= testEps*mag
}

func requireApprox(t *testing.T, what string, got, want float64) {
	t.Helper()
	if !approxFloat(got, want) {
		t.Errorf("%s = %v, want %v (tolerance %g)", what, got, want, testEps)
	}
}

func requireFiniteFloats(t *testing.T, context string, s State) {
	t.Helper()
	if math.IsNaN(s.Zoom) || math.IsInf(s.Zoom, 0) {
		t.Errorf("%s: Zoom = %v, want finite", context, s.Zoom)
	}
	if math.IsNaN(s.PanX) || math.IsInf(s.PanX, 0) {
		t.Errorf("%s: PanX = %v, want finite", context, s.PanX)
	}
	if math.IsNaN(s.PanY) || math.IsInf(s.PanY, 0) {
		t.Errorf("%s: PanY = %v, want finite", context, s.PanY)
	}
}

func requireValidRotation(t *testing.T, context string, rotation int) {
	t.Helper()
	switch rotation {
	case 0, 90, 180, 270:
	default:
		t.Errorf("%s: Rotation = %d, want 0, 90, 180, or 270", context, rotation)
	}
}

func requireFiniteState(t *testing.T, context string, s State) {
	t.Helper()
	requireFiniteFloats(t, context, s)
	requireValidRotation(t, context, s.Rotation)
}

func TestNormalizeRotation(t *testing.T) {
	tests := []struct {
		name string
		deg  int
		want int
	}{
		{"zero", 0, 0},
		{"90", 90, 90},
		{"180", 180, 180},
		{"270", 270, 270},
		{"360", 360, 0},
		{"450", 450, 90},
		{"540", 540, 180},
		{"630", 630, 270},
		{"720", 720, 0},
		{"810", 810, 90},
		{"negative90", -90, 270},
		{"negative180", -180, 180},
		{"negative270", -270, 90},
		{"negative360", -360, 0},
		{"negative450", -450, 270},
		{"negative540", -540, 180},
		{"negative720", -720, 0},
		{"largePositive", 360*1000 + 270, 270},
		{"largeNegative", -360*1000 - 90, 270},
		{"roundDown44", 44, 0},
		{"roundUp45", 45, 90},
		{"roundUp89", 89, 90},
		{"roundDown91", 91, 90},
		{"roundDown134", 134, 90},
		{"roundUp135", 135, 180},
		{"roundAcross360Down", 314, 270},
		{"roundAcross360Up", 315, 0},
		{"negativeNearZero", -1, 0},
		{"negative46", -46, 270},
		{"maxInt", math.MaxInt, 0},
		{"minInt", math.MinInt, 0},
		{"minIntPlus90", math.MinInt + 90, 90},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeRotation(tc.deg); got != tc.want {
				t.Fatalf("NormalizeRotation(%d) = %d, want %d", tc.deg, got, tc.want)
			}
		})
	}
}

func TestNormalizeRotationProperties(t *testing.T) {
	for deg := -2000; deg <= 2000; deg++ {
		got := NormalizeRotation(deg)
		switch got {
		case 0, 90, 180, 270:
		default:
			t.Fatalf("NormalizeRotation(%d) = %d, not a quarter turn", deg, got)
		}
		if again := NormalizeRotation(got); again != got {
			t.Fatalf("NormalizeRotation(NormalizeRotation(%d)) = %d, want %d", deg, again, got)
		}
		for _, turns := range []int{-3, -1, 1, 2, 7} {
			if shifted := NormalizeRotation(deg + turns*360); shifted != got {
				t.Fatalf("NormalizeRotation(%d + %d*360) = %d, want %d", deg, turns, shifted, got)
			}
		}
		if deg%90 == 0 {
			want := ((deg % 360) + 360) % 360
			if got != want {
				t.Fatalf("NormalizeRotation(%d) = %d, want %d", deg, got, want)
			}
		}
	}
}

func TestRotatedSize(t *testing.T) {
	tests := []struct {
		name     string
		w, h     int
		rotation int
		wantW    int
		wantH    int
	}{
		{"identity", 1920, 1080, 0, 1920, 1080},
		{"cw90", 1920, 1080, 90, 1080, 1920},
		{"180", 1920, 1080, 180, 1920, 1080},
		{"cw270", 1920, 1080, 270, 1080, 1920},
		{"360", 1920, 1080, 360, 1920, 1080},
		{"450", 1920, 1080, 450, 1080, 1920},
		{"neg90", 1920, 1080, -90, 1080, 1920},
		{"neg180", 1920, 1080, -180, 1920, 1080},
		{"neg270", 1920, 1080, -270, 1080, 1920},
		{"neg450", 1920, 1080, -450, 1080, 1920},
		{"square90", 100, 100, 90, 100, 100},
		{"portrait90", 600, 1200, 90, 1200, 600},
		{"zeroWidth90", 0, 100, 90, 100, 0},
		{"zeroHeight270", 100, 0, 270, 0, 100},
		{"negativeDims90", -10, 20, 90, 20, -10},
		{"negativeDims0", -10, 20, 0, -10, 20},
		{"minIntRotation", 320, 200, math.MinInt, 320, 200},
		{"maxIntRotation", 320, 200, math.MaxInt, 320, 200},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotW, gotH := RotatedSize(tc.w, tc.h, tc.rotation)
			if gotW != tc.wantW || gotH != tc.wantH {
				t.Fatalf("RotatedSize(%d, %d, %d) = (%d, %d), want (%d, %d)",
					tc.w, tc.h, tc.rotation, gotW, gotH, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestFitScale(t *testing.T) {
	tests := []struct {
		name         string
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
		want         float64
	}{
		{"landscapeDownscale", 2000, 1000, 800, 600, false, 0.4},
		{"portraitDownscale", 1000, 2000, 800, 600, false, 0.3},
		{"widthLimits", 4000, 1000, 1000, 1000, false, 0.25},
		{"heightLimits", 1000, 4000, 1000, 1000, false, 0.25},
		{"smallNoUpscale", 200, 100, 800, 600, false, 1.0},
		{"smallUpscaleAllowed", 200, 100, 800, 600, true, 4.0},
		{"smallUpscaleHeightLimits", 100, 200, 800, 600, true, 3.0},
		{"exactFit", 800, 600, 800, 600, false, 1.0},
		{"exactFitUpscaleAllowed", 800, 600, 800, 600, true, 1.0},
		{"onePixelUpscale", 1, 1, 1600, 900, true, 900.0},
		{"tinyDownscale", 100000, 100, 100, 100, false, 0.001},
		{"zeroImgW", 0, 100, 800, 600, false, 1.0},
		{"zeroImgH", 100, 0, 800, 600, false, 1.0},
		{"zeroWinW", 100, 100, 0, 600, false, 1.0},
		{"zeroWinH", 100, 100, 800, 0, false, 1.0},
		{"allZeroUpscale", 0, 0, 0, 0, true, 1.0},
		{"negativeImg", -100, -100, 800, 600, true, 1.0},
		{"negativeWin", 100, 100, -800, -600, true, 1.0},
		{"negativeImgUpscaleOff", -1, 100, 800, 600, false, 1.0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FitScale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			if math.IsNaN(got) || math.IsInf(got, 0) {
				t.Fatalf("FitScale returned non-finite %v", got)
			}
			if !approxFloat(got, tc.want) {
				t.Fatalf("FitScale(%d, %d, %d, %d, %t) = %v, want %v",
					tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale, got, tc.want)
			}
		})
	}
}

func TestEffectiveSize(t *testing.T) {
	tests := []struct {
		name     string
		rotation int
		wantW    int
		wantH    int
	}{
		{"zero", 0, 2000, 1000},
		{"90", 90, 1000, 2000},
		{"180", 180, 2000, 1000},
		{"270", 270, 1000, 2000},
		{"360", 360, 2000, 1000},
		{"neg90", -90, 1000, 2000},
		{"neg270", -270, 1000, 2000},
		{"450", 450, 1000, 2000},
		{"unnormalized270", 270 + 720, 1000, 2000},
		{"zeroDims", 90, 0, 0},
		{"negativeDims", 90, -500, -2000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := State{Rotation: tc.rotation}
			gotW, gotH := s.EffectiveSize(2000, 1000)
			if tc.name == "zeroDims" {
				gotW, gotH = s.EffectiveSize(0, 0)
			}
			if tc.name == "negativeDims" {
				gotW, gotH = s.EffectiveSize(-2000, -500)
			}
			if gotW != tc.wantW || gotH != tc.wantH {
				t.Fatalf("EffectiveSize with rotation %d = (%d, %d), want (%d, %d)",
					tc.rotation, gotW, gotH, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestStateScale(t *testing.T) {
	tests := []struct {
		name         string
		state        State
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
		want         float64
	}{
		{
			name:  "fitLandscape",
			state: State{Mode: Fit}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.4,
		},
		{
			name:  "fitIgnoresStoredZoom",
			state: State{Mode: Fit, Zoom: 5}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.4,
		},
		{
			name:  "fitRotated90",
			state: State{Mode: Fit, Rotation: 90}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.3,
		},
		{
			name:  "fitRotated180",
			state: State{Mode: Fit, Rotation: 180}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.4,
		},
		{
			name:  "fitRotated270",
			state: State{Mode: Fit, Rotation: 270}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.3,
		},
		{
			name:  "fitUpscaleAllowed",
			state: State{Mode: Fit}, imgW: 200, imgH: 100, winW: 800, winH: 600,
			allowUpscale: true, want: 4.0,
		},
		{
			name:  "fitUpscaleDisallowed",
			state: State{Mode: Fit}, imgW: 200, imgH: 100, winW: 800, winH: 600,
			want: 1.0,
		},
		{
			name:  "fitAboveMaxZoom",
			state: State{Mode: Fit}, imgW: 1, imgH: 1, winW: 100, winH: 100,
			allowUpscale: true, want: 100.0,
		},
		{
			name:  "actualIgnoresZoomWindowAndRotation",
			state: State{Mode: Actual, Zoom: 7, Rotation: 90}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 1.0,
		},
		{
			name:  "actualZeroDims",
			state: State{Mode: Actual, Zoom: 7}, imgW: 0, imgH: 0, winW: 0, winH: 0,
			want: 1.0,
		},
		{
			name:  "manualValid",
			state: State{Mode: Manual, Zoom: 1.5}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 1.5,
		},
		{
			name:  "manualClampsToFit",
			state: State{Mode: Manual, Zoom: 0.1}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.4,
		},
		{
			name:  "manualAtFit",
			state: State{Mode: Manual, Zoom: 0.4}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.4,
		},
		{
			name:  "manualClampsToMaxZoom",
			state: State{Mode: Manual, Zoom: 100}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: MaxZoom,
		},
		{
			name:  "manualNaN",
			state: State{Mode: Manual, Zoom: math.NaN()}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.4,
		},
		{
			name:  "manualPosInf",
			state: State{Mode: Manual, Zoom: math.Inf(1)}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: MaxZoom,
		},
		{
			name:  "manualNegInf",
			state: State{Mode: Manual, Zoom: math.Inf(-1)}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.4,
		},
		{
			name:  "manualUpscaleFloorAtOne",
			state: State{Mode: Manual, Zoom: 0.2}, imgW: 100, imgH: 100, winW: 200, winH: 200,
			allowUpscale: true, want: 1.0,
		},
		{
			name:  "manualUpscaleFloorAtOneHalf",
			state: State{Mode: Manual, Zoom: 0.5}, imgW: 100, imgH: 100, winW: 200, winH: 200,
			allowUpscale: true, want: 1.0,
		},
		{
			name:  "manualUpscaleOne",
			state: State{Mode: Manual, Zoom: 1.0}, imgW: 100, imgH: 100, winW: 200, winH: 200,
			allowUpscale: true, want: 1.0,
		},
		{
			name:  "manualUpscaleWithinRange",
			state: State{Mode: Manual, Zoom: 1.5}, imgW: 100, imgH: 100, winW: 200, winH: 200,
			allowUpscale: true, want: 1.5,
		},
		{
			name:  "manualUpscaleClampMax",
			state: State{Mode: Manual, Zoom: 20}, imgW: 100, imgH: 100, winW: 200, winH: 200,
			allowUpscale: true, want: MaxZoom,
		},
		{
			name:  "manualRotatedChangesMin",
			state: State{Mode: Manual, Zoom: 0.3, Rotation: 90}, imgW: 2000, imgH: 1000, winW: 800, winH: 800,
			want: 0.4,
		},
		{
			name:  "manualZeroDimsClampLow",
			state: State{Mode: Manual, Zoom: 0.1}, imgW: 0, imgH: 0, winW: 800, winH: 600,
			allowUpscale: true, want: 1.0,
		},
		{
			name:  "manualZeroDimsWithin",
			state: State{Mode: Manual, Zoom: 2}, imgW: 0, imgH: 0, winW: 800, winH: 600,
			want: 2.0,
		},
		{
			name:  "manualNegativeDimsNaN",
			state: State{Mode: Manual, Zoom: math.NaN()}, imgW: -10, imgH: 0, winW: -5, winH: 0,
			want: 1.0,
		},
		{
			name:  "manualNegativeZoomClampsToFit",
			state: State{Mode: Manual, Zoom: -5}, imgW: 1000, imgH: 1000, winW: 500, winH: 500,
			want: 0.5,
		},
		{
			name:  "manualFitAboveMaxZoomUsesOneFloor",
			state: State{Mode: Manual, Zoom: 0.5}, imgW: 1, imgH: 1, winW: 100, winH: 100,
			allowUpscale: true, want: 1.0,
		},
		{
			name:  "manualFitAboveMaxZoomWithin",
			state: State{Mode: Manual, Zoom: 2}, imgW: 1, imgH: 1, winW: 100, winH: 100,
			allowUpscale: true, want: 2.0,
		},
		{
			name:  "unknownModeBehavesLikeFit",
			state: State{Mode: Mode(99), Zoom: 2}, imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			want: 0.4,
		},
		{
			name:  "manualFitExactlyOne",
			state: State{Mode: Manual, Zoom: 0.5}, imgW: 1000, imgH: 1000, winW: 1000, winH: 1000,
			allowUpscale: true, want: 1.0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.state.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			if math.IsNaN(got) || math.IsInf(got, 0) || got <= 0 {
				t.Fatalf("Scale = %v, want finite positive", got)
			}
			requireApprox(t, "Scale", got, tc.want)
		})
	}
}

func TestFitToWindowAndActualPixels(t *testing.T) {
	t.Run("fitToWindow", func(t *testing.T) {
		s := State{Mode: Manual, Zoom: 2.5, PanX: 40, PanY: -25, Rotation: 90}
		s.FitToWindow()
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit", s.Mode)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		if s.Rotation != 90 {
			t.Fatalf("Rotation = %d, want 90", s.Rotation)
		}
		if s.Zoom != 2.5 {
			t.Fatalf("Zoom = %v, want preserved 2.5", s.Zoom)
		}
		// Effective size is 1000x2000, fit = min(800/1000, 600/2000) = 0.3.
		requireApprox(t, "fit scale", s.Scale(2000, 1000, 800, 600, false), 0.3)
	})

	t.Run("actualPixels", func(t *testing.T) {
		s := State{Mode: Fit, Zoom: 3, PanX: 10, PanY: 20, Rotation: 270}
		s.ActualPixels()
		if s.Mode != Actual {
			t.Fatalf("Mode = %v, want Actual", s.Mode)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		if s.Rotation != 270 {
			t.Fatalf("Rotation = %d, want 270", s.Rotation)
		}
		if s.Zoom != 3 {
			t.Fatalf("Zoom = %v, want preserved 3", s.Zoom)
		}
		if got := s.Scale(2000, 1000, 50, 50, false); got != 1.0 {
			t.Fatalf("Scale = %v, want 1.0", got)
		}
		if got := s.Scale(2000, 1000, 5000, 5000, true); got != 1.0 {
			t.Fatalf("Scale = %v, want 1.0", got)
		}
	})

	t.Run("fitToWindowNonFiniteZoom", func(t *testing.T) {
		s := State{Mode: Manual, Zoom: math.NaN(), PanX: 1, PanY: 2}
		s.FitToWindow()
		requireFiniteState(t, "FitToWindow", s)
		if s.Mode != Fit || s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("state = %+v, want Fit with zero pan", s)
		}
	})

	t.Run("actualPixelsNonFiniteZoom", func(t *testing.T) {
		s := State{Mode: Manual, Zoom: math.Inf(1), PanX: 1, PanY: 2}
		s.ActualPixels()
		requireFiniteState(t, "ActualPixels", s)
		if s.Mode != Actual || s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("state = %+v, want Actual with zero pan", s)
		}
	})
}

func TestZoomInSequences(t *testing.T) {
	tests := []struct {
		name         string
		start        State
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
		wantScales   []float64
	}{
		{
			name: "fromFit", start: State{},
			imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			wantScales: []float64{0.5, 0.625, 0.78125},
		},
		{
			name: "fromActual", start: State{Mode: Actual},
			imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			wantScales: []float64{1.25, 1.5625},
		},
		{
			name: "fromManual", start: State{Mode: Manual, Zoom: 2},
			imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			wantScales: []float64{2.5, 3.125},
		},
		{
			name: "fromFitNoUpscaleAtOne", start: State{},
			imgW: 100, imgH: 100, winW: 400, winH: 400,
			wantScales: []float64{1.25, 1.5625},
		},
		{
			name: "fromFitUpscaled", start: State{},
			imgW: 100, imgH: 100, winW: 200, winH: 200, allowUpscale: true,
			wantScales: []float64{2.5, 3.125},
		},
		{
			name: "fromActualUpscaledFit", start: State{Mode: Actual},
			imgW: 100, imgH: 100, winW: 200, winH: 200, allowUpscale: true,
			wantScales: []float64{1.25, 1.5625},
		},
		{
			name: "fromRotatedFit", start: State{Rotation: 90},
			imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			wantScales: []float64{0.375, 0.46875},
		},
		{
			name: "clampAtMaxZoom", start: State{Mode: Manual, Zoom: 15},
			imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			wantScales: []float64{MaxZoom, MaxZoom},
		},
		{
			name: "aboveMaxZoom", start: State{Mode: Manual, Zoom: 100},
			imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			wantScales: []float64{MaxZoom},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.start
			startRotation := s.Rotation
			for i, want := range tc.wantScales {
				s.ZoomIn(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
				requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
				if s.Mode != Manual {
					t.Fatalf("step %d: Mode = %v, want Manual", i+1, s.Mode)
				}
				if s.Rotation != startRotation {
					t.Fatalf("step %d: Rotation = %d, want %d", i+1, s.Rotation, startRotation)
				}
				got := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
				requireApprox(t, fmt.Sprintf("step %d scale", i+1), got, want)
				requireApprox(t, fmt.Sprintf("step %d zoom", i+1), s.Zoom, want)
				if s.PanX != 0 || s.PanY != 0 {
					t.Fatalf("step %d: pan = (%v, %v), want (0, 0)", i+1, s.PanX, s.PanY)
				}
			}
		})
	}
}

func TestZoomInStrictIncreaseAndMaxClamp(t *testing.T) {
	cases := []struct {
		name         string
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
	}{
		{"fractional", 1920, 1080, 777, 555, false},
		{"oneThird", 3, 1, 1, 1, false},
		{"upscaled", 100, 100, 400, 400, true},
		{"actualWindow", 4000, 3000, 800, 600, false},
		{"rotatedStart", 2000, 1000, 800, 600, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := State{}
			if tc.name == "rotatedStart" {
				s.Rotation = 90
			}
			prev := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			reachedMax := false
			for i := 0; i < 100; i++ {
				s.ZoomIn(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
				requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
				if s.Mode != Manual {
					t.Fatalf("step %d: Mode = %v, want Manual", i+1, s.Mode)
				}
				cur := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
				if cur <= prev {
					t.Fatalf("step %d: scale %v did not strictly increase from %v", i+1, cur, prev)
				}
				if cur > MaxZoom+testEps {
					t.Fatalf("step %d: scale %v exceeds MaxZoom %v", i+1, cur, MaxZoom)
				}
				prev = cur
				if cur >= MaxZoom-testEps {
					reachedMax = true
					break
				}
			}
			if !reachedMax {
				t.Fatalf("never reached MaxZoom; final scale %v", prev)
			}
			requireApprox(t, "final scale", prev, MaxZoom)

			// Further zoom-ins stay pinned at MaxZoom.
			s.ZoomIn(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			requireFiniteState(t, "after max", s)
			if s.Mode != Manual {
				t.Fatalf("Mode after extra ZoomIn = %v, want Manual", s.Mode)
			}
			requireApprox(t, "scale after extra ZoomIn",
				s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale), MaxZoom)
		})
	}
}

func TestZoomInAtOrAboveMaxZoom(t *testing.T) {
	t.Run("fitAboveMaxZoomNoChange", func(t *testing.T) {
		// 1x1 in 400x400 with upscale allowed: fit scale is 400, above MaxZoom.
		s := State{Mode: Fit}
		s.ZoomIn(1, 1, 400, 400, true)
		requireFiniteState(t, "ZoomIn", s)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit (no change allowed when fit >= MaxZoom)", s.Mode)
		}
		requireApprox(t, "scale", s.Scale(1, 1, 400, 400, true), 400)
	})

	t.Run("fitAtMaxZoomNoChange", func(t *testing.T) {
		// 100x100 in 1600x1600 with upscale allowed: fit scale is exactly 16.
		s := State{Mode: Fit}
		s.ZoomIn(100, 100, 1600, 1600, true)
		requireFiniteState(t, "ZoomIn", s)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit", s.Mode)
		}
		requireApprox(t, "scale", s.Scale(100, 100, 1600, 1600, true), MaxZoom)
	})

	t.Run("manualAtMaxZoomStaysManualAndClampsPan", func(t *testing.T) {
		s := State{Mode: Manual, Zoom: MaxZoom, PanX: math.Inf(1), PanY: math.Inf(-1)}
		s.ZoomIn(100, 100, 1600, 1600, true)
		requireFiniteState(t, "ZoomIn", s)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		if s.Zoom != MaxZoom {
			t.Fatalf("Zoom = %v, want %v", s.Zoom, MaxZoom)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0) for exact-fit image", s.PanX, s.PanY)
		}
	})

	t.Run("manualAboveMaxZoomNormalized", func(t *testing.T) {
		s := State{Mode: Manual, Zoom: 50}
		s.ZoomIn(2000, 1000, 800, 600, false)
		requireFiniteState(t, "ZoomIn", s)
		if s.Mode != Manual || s.Zoom != MaxZoom {
			t.Fatalf("state = %+v, want Manual with Zoom %v", s, MaxZoom)
		}
	})
}

func TestZoomOutInFitIsNoOp(t *testing.T) {
	tests := []struct {
		name         string
		rotation     int
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
	}{
		{"downscaled", 0, 2000, 1000, 800, 600, false},
		{"upscaled", 0, 100, 100, 200, 200, true},
		{"oneToOne", 0, 1000, 1000, 1000, 1000, false},
		{"rotated", 90, 2000, 1000, 800, 600, false},
		{"upscaledRotated", 270, 100, 200, 400, 400, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := State{Mode: Fit, Zoom: 2.5, Rotation: tc.rotation}
			before := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			s.ZoomOut(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			requireFiniteState(t, "ZoomOut", s)
			if s.Mode != Fit || s.Rotation != tc.rotation || s.Zoom != 2.5 {
				t.Fatalf("state = %+v, want unchanged Fit state with Rotation %d and Zoom 2.5", s, tc.rotation)
			}
			if s.PanX != 0 || s.PanY != 0 {
				t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
			}
			got := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			requireApprox(t, "scale", got, before)
		})
	}
}

func TestZoomOutLandsInFitNoUpscale(t *testing.T) {
	fits := []struct {
		name       string
		imgW, imgH int
		winW, winH int
	}{
		{"landscape", 2000, 1000, 800, 600},
		{"awkward", 1920, 1080, 777, 555},
		{"oneThird", 3, 1, 1, 1},
		{"nearOne", 950, 1000, 1000, 1000},
		{"exactOne", 1000, 1000, 1000, 1000},
		{"portrait", 1000, 3000, 900, 600},
	}
	for _, tc := range fits {
		t.Run(tc.name+"/singleRoundTrip", func(t *testing.T) {
			s := State{Mode: Fit}
			fit := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, false)
			if fit > 1+testEps || fit <= 0 {
				t.Fatalf("test fit %v out of expected (0, 1]", fit)
			}
			s.ZoomIn(tc.imgW, tc.imgH, tc.winW, tc.winH, false)
			requireFiniteState(t, "ZoomIn", s)
			if s.Mode != Manual {
				t.Fatalf("after ZoomIn Mode = %v, want Manual", s.Mode)
			}
			zoomed := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, false)
			if zoomed <= fit {
				t.Fatalf("zoomed scale %v not greater than fit %v", zoomed, fit)
			}

			// Pan somewhere off-centre while zoomed in.
			s.PanBy(1e6, 1e6, tc.imgW, tc.imgH, tc.winW, tc.winH, false)
			if s.PanX == 0 && s.PanY == 0 {
				t.Fatalf("expected non-zero pan while zoomed in")
			}
			panX, panY := s.PanX, s.PanY

			s.ZoomOut(tc.imgW, tc.imgH, tc.winW, tc.winH, false)
			requireFiniteState(t, "ZoomOut", s)
			if s.Mode != Fit {
				t.Fatalf("after ZoomOut Mode = %v (pan was %v,%v), want Fit; scale = %v, fit = %v",
					s.Mode, panX, panY, s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, false), fit)
			}
			if s.PanX != 0 || s.PanY != 0 {
				t.Fatalf("pan after landing in Fit = (%v, %v), want (0, 0)", s.PanX, s.PanY)
			}
			requireApprox(t, "landed fit scale", s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, false), fit)

			// Repeated zoom-out in Fit stays put.
			s.ZoomOut(tc.imgW, tc.imgH, tc.winW, tc.winH, false)
			if s.Mode != Fit {
				t.Fatalf("repeated ZoomOut Mode = %v, want Fit", s.Mode)
			}
			requireApprox(t, "repeated fit scale", s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, false), fit)
		})

		t.Run(tc.name+"/multiStepRoundTrip", func(t *testing.T) {
			s := State{Mode: Fit}
			fit := s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, false)
			const steps = 7
			for i := 0; i < steps; i++ {
				s.ZoomIn(tc.imgW, tc.imgH, tc.winW, tc.winH, false)
			}
			if s.Mode != Manual {
				t.Fatalf("after zoom-ins Mode = %v, want Manual", s.Mode)
			}
			for i := 0; i < steps; i++ {
				s.ZoomOut(tc.imgW, tc.imgH, tc.winW, tc.winH, false)
				requireFiniteState(t, fmt.Sprintf("zoom-out %d", i+1), s)
			}
			if s.Mode != Fit {
				t.Fatalf("after %d zoom-outs Mode = %v, want Fit (scale %v, fit %v)",
					steps, s.Mode, s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, false), fit)
			}
			if s.PanX != 0 || s.PanY != 0 {
				t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
			}
			requireApprox(t, "fit scale", s.Scale(tc.imgW, tc.imgH, tc.winW, tc.winH, false), fit)
		})
	}

	t.Run("fromActualSequence", func(t *testing.T) {
		const imgW, imgH = 2000, 1000
		const winW, winH = 800, 600
		s := State{Mode: Actual}
		wantManual := []float64{0.8, 0.64, 0.512, 0.4096}
		for i, want := range wantManual {
			s.ZoomOut(imgW, imgH, winW, winH, false)
			requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
			if s.Mode != Manual {
				t.Fatalf("step %d: Mode = %v, want Manual", i+1, s.Mode)
			}
			got := s.Scale(imgW, imgH, winW, winH, false)
			requireApprox(t, fmt.Sprintf("step %d scale", i+1), got, want)
		}
		// 0.4096 * 1000 = 409.6 > 600? No: height fits; width 819.2 > 800.
		s.PanBy(5, 5, imgW, imgH, winW, winH, false)
		if s.PanX <= 0 {
			t.Fatalf("expected positive panX at scale 0.4096, got %v", s.PanX)
		}
		s.ZoomOut(imgW, imgH, winW, winH, false)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit", s.Mode)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, false), 0.4)
	})

	t.Run("fromActualDirectToFit", func(t *testing.T) {
		// fit = 0.9; 1.0/1.25 = 0.8 <= 0.9, so one zoom-out lands directly in Fit.
		const imgW, imgH = 1000, 1000
		const winW, winH = 900, 900
		s := State{Mode: Actual, PanX: 50, PanY: -50}
		s.ZoomOut(imgW, imgH, winW, winH, false)
		requireFiniteState(t, "ZoomOut", s)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit", s.Mode)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, false), 0.9)
	})

	t.Run("fromActualOneManualThenFit", func(t *testing.T) {
		// fit = 0.79; 0.8 > 0.79 stays Manual, next 0.64 <= 0.79 lands in Fit.
		s := State{Mode: Actual}
		s.ZoomOut(1000, 1000, 790, 790, false)
		if s.Mode != Manual {
			t.Fatalf("first ZoomOut Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "manual scale", s.Scale(1000, 1000, 790, 790, false), 0.8)
		s.ZoomOut(1000, 1000, 790, 790, false)
		if s.Mode != Fit {
			t.Fatalf("second ZoomOut Mode = %v, want Fit", s.Mode)
		}
		requireApprox(t, "fit scale", s.Scale(1000, 1000, 790, 790, false), 0.79)
	})

	t.Run("manualBelowFloorSnapsToFit", func(t *testing.T) {
		// Invalid stored Manual zoom below fit is clamped to fit by Scale; a
		// zoom-out step then lands in Fit.
		s := State{Mode: Manual, Zoom: 0.2}
		s.ZoomOut(2000, 1000, 800, 600, false)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit", s.Mode)
		}
		requireApprox(t, "fit scale", s.Scale(2000, 1000, 800, 600, false), 0.4)
	})
}

func TestZoomOutFitUpscaleClampsAtOne(t *testing.T) {
	t.Run("manualFromFitScale2", func(t *testing.T) {
		// 100x100 in 200x200 with upscale: fit = 2.0.
		const imgW, imgH, winW, winH = 100, 100, 200, 200
		s := State{Mode: Manual, Zoom: 2.0}
		wantScales := []float64{1.6, 1.28, 1.024, 1.0, 1.0, 1.0}
		for i, want := range wantScales {
			s.ZoomOut(imgW, imgH, winW, winH, true)
			requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
			if s.Mode != Manual {
				t.Fatalf("step %d: Mode = %v, want Manual (must not snap to upscaled Fit)", i+1, s.Mode)
			}
			got := s.Scale(imgW, imgH, winW, winH, true)
			requireApprox(t, fmt.Sprintf("step %d scale", i+1), got, want)
			requireApprox(t, fmt.Sprintf("step %d zoom", i+1), s.Zoom, want)
		}
	})

	t.Run("fitZoomInThenZoomOutNeverSnaps", func(t *testing.T) {
		const imgW, imgH, winW, winH = 100, 100, 200, 200
		s := State{Mode: Fit}
		s.ZoomOut(imgW, imgH, winW, winH, true) // no-op in Fit
		if s.Mode != Fit {
			t.Fatalf("ZoomOut in Fit changed Mode to %v", s.Mode)
		}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, true), 2.0)

		s.ZoomIn(imgW, imgH, winW, winH, true)
		if s.Mode != Manual {
			t.Fatalf("after ZoomIn Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "zoom after ZoomIn", s.Scale(imgW, imgH, winW, winH, true), 2.5)

		// Zooming out from 2.5 reaches 2.0 in Manual, not Fit.
		s.ZoomOut(imgW, imgH, winW, winH, true)
		if s.Mode != Manual {
			t.Fatalf("after ZoomOut to fit scale Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "manual scale at fit value", s.Scale(imgW, imgH, winW, winH, true), 2.0)

		want := []float64{1.6, 1.28, 1.024, 1.0, 1.0}
		for i, w := range want {
			s.ZoomOut(imgW, imgH, winW, winH, true)
			requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
			if s.Mode != Manual {
				t.Fatalf("step %d: Mode = %v, want Manual", i+1, s.Mode)
			}
			requireApprox(t, fmt.Sprintf("step %d scale", i+1),
				s.Scale(imgW, imgH, winW, winH, true), w)
		}
	})

	t.Run("manualFromFitScale2Point5", func(t *testing.T) {
		const imgW, imgH, winW, winH = 100, 100, 250, 250
		s := State{Mode: Manual, Zoom: 2.5}
		wantScales := []float64{2.0, 1.6, 1.28, 1.024, 1.0, 1.0}
		for i, want := range wantScales {
			s.ZoomOut(imgW, imgH, winW, winH, true)
			if s.Mode != Manual {
				t.Fatalf("step %d: Mode = %v, want Manual", i+1, s.Mode)
			}
			got := s.Scale(imgW, imgH, winW, winH, true)
			requireApprox(t, fmt.Sprintf("step %d scale", i+1), got, want)
		}
	})

	t.Run("actualAtOneStaysActual", func(t *testing.T) {
		const imgW, imgH, winW, winH = 100, 100, 200, 200
		s := State{Mode: Actual}
		for i := 0; i < 3; i++ {
			s.ZoomOut(imgW, imgH, winW, winH, true)
			requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
			if s.Mode != Actual {
				t.Fatalf("step %d: Mode = %v, want Actual (no change when next == cur)", i+1, s.Mode)
			}
			requireApprox(t, fmt.Sprintf("step %d scale", i+1),
				s.Scale(imgW, imgH, winW, winH, true), 1.0)
		}
	})

	t.Run("largeImageStillLandsInFit", func(t *testing.T) {
		const imgW, imgH, winW, winH = 2000, 1000, 800, 600
		s := State{Mode: Fit}
		fit := s.Scale(imgW, imgH, winW, winH, true)
		requireApprox(t, "fit", fit, 0.4)
		s.ZoomIn(imgW, imgH, winW, winH, true)
		requireApprox(t, "zoomed", s.Scale(imgW, imgH, winW, winH, true), 0.5)
		s.ZoomOut(imgW, imgH, winW, winH, true)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit when fit <= 1", s.Mode)
		}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, true), fit)
	})

	t.Run("fitExactlyOneLandsInFit", func(t *testing.T) {
		const imgW, imgH, winW, winH = 1000, 1000, 1000, 1000
		s := State{Mode: Fit}
		s.ZoomIn(imgW, imgH, winW, winH, true)
		requireApprox(t, "zoomed", s.Scale(imgW, imgH, winW, winH, true), 1.25)
		s.ZoomOut(imgW, imgH, winW, winH, true)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit", s.Mode)
		}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, true), 1.0)
	})

	t.Run("fitUpscaleDisallowedCapsAtOneAndLandsInFit", func(t *testing.T) {
		const imgW, imgH, winW, winH = 100, 100, 200, 200
		s := State{Mode: Fit}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, false), 1.0)
		s.ZoomIn(imgW, imgH, winW, winH, false)
		requireApprox(t, "zoomed", s.Scale(imgW, imgH, winW, winH, false), 1.25)
		s.ZoomOut(imgW, imgH, winW, winH, false)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit", s.Mode)
		}
		requireApprox(t, "fit scale", s.Scale(imgW, imgH, winW, winH, false), 1.0)
	})
}

func TestZoomOutFromActualScalesPan(t *testing.T) {
	const imgW, imgH = 2000, 2000
	const winW, winH = 500, 500
	// fit = 0.25; Actual is scale 1.0; max pan at 1.0 is (750, 750).
	s := State{Mode: Actual}
	s.PanBy(600, 300, imgW, imgH, winW, winH, false)
	if s.PanX != 600 || s.PanY != 300 {
		t.Fatalf("pan after PanBy = (%v, %v), want (600, 300)", s.PanX, s.PanY)
	}
	s.ZoomOut(imgW, imgH, winW, winH, false)
	requireFiniteState(t, "ZoomOut", s)
	if s.Mode != Manual {
		t.Fatalf("Mode = %v, want Manual", s.Mode)
	}
	requireApprox(t, "scale", s.Scale(imgW, imgH, winW, winH, false), 0.8)
	// Pan scales by 0.8/1.0 = 0.8 and stays inside the new bounds (max 550).
	requireApprox(t, "PanX", s.PanX, 480)
	requireApprox(t, "PanY", s.PanY, 240)
}

func TestZoomStepPrecision(t *testing.T) {
	t.Run("exactBinaryStepsFromActual", func(t *testing.T) {
		const imgW, imgH, winW, winH = 4000, 3000, 800, 600
		s := State{Mode: Actual}
		want := []float64{1.25, 1.5625, 1.953125, 2.44140625}
		for i, w := range want {
			s.ZoomIn(imgW, imgH, winW, winH, false)
			got := s.Scale(imgW, imgH, winW, winH, false)
			if got != w {
				t.Fatalf("step %d: scale = %.17g, want exact %.17g", i+1, got, w)
			}
		}
	})

	t.Run("stepsFromFit", func(t *testing.T) {
		const imgW, imgH, winW, winH = 2000, 1000, 800, 600
		s := State{Mode: Fit}
		want := []float64{0.5, 0.625, 0.78125}
		for i, w := range want {
			s.ZoomIn(imgW, imgH, winW, winH, false)
			requireApprox(t, fmt.Sprintf("step %d", i+1),
				s.Scale(imgW, imgH, winW, winH, false), w)
		}
	})

	t.Run("panRatioUsesClampedNext", func(t *testing.T) {
		const imgW, imgH, winW, winH = 4000, 3000, 800, 600
		s := State{Mode: Manual, Zoom: 15, PanX: 1000}
		s.ZoomIn(imgW, imgH, winW, winH, false)
		requireFiniteState(t, "ZoomIn", s)
		requireApprox(t, "zoom", s.Zoom, MaxZoom)
		requireApprox(t, "scale", s.Scale(imgW, imgH, winW, winH, false), MaxZoom)
		requireApprox(t, "PanX", s.PanX, 1000*(MaxZoom/15.0))
	})
}

func TestZoomAnchorsAtViewportCentre(t *testing.T) {
	const imgW, imgH = 4000, 3000
	const winW, winH = 800, 600

	t.Run("manualZoomInScalesPan", func(t *testing.T) {
		s := State{Mode: Manual, Zoom: 2, PanX: 120, PanY: -60}
		startScale := s.Scale(imgW, imgH, winW, winH, false)
		pointX, pointY := -s.PanX/startScale, -s.PanY/startScale

		s.ZoomIn(imgW, imgH, winW, winH, false)
		requireFiniteState(t, "ZoomIn", s)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "zoom", s.Scale(imgW, imgH, winW, winH, false), 2.5)
		requireApprox(t, "PanX", s.PanX, 150)
		requireApprox(t, "PanY", s.PanY, -75)

		newScale := s.Scale(imgW, imgH, winW, winH, false)
		requireApprox(t, "image point under viewport centre X", -s.PanX/newScale, pointX)
		requireApprox(t, "image point under viewport centre Y", -s.PanY/newScale, pointY)
	})

	t.Run("zoomOutScalesPanThenClamps", func(t *testing.T) {
		// At scale 2, max pan is (3600, 2700). Zooming out to 1.6 would
		// scale pan to (2880, -2160), but max pan at 1.6 is (2800, 2100).
		s := State{Mode: Manual, Zoom: 2, PanX: 3600, PanY: -2700}
		s.ZoomOut(imgW, imgH, winW, winH, false)
		requireFiniteState(t, "ZoomOut", s)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "scale", s.Scale(imgW, imgH, winW, winH, false), 1.6)
		requireApprox(t, "PanX", s.PanX, 2800)
		requireApprox(t, "PanY", s.PanY, -2100)

		s.ZoomIn(imgW, imgH, winW, winH, false)
		requireApprox(t, "PanX after zoom back in", s.PanX, 3500)
		requireApprox(t, "PanY after zoom back in", s.PanY, -2625)
	})

	t.Run("actualZoomInScalesPan", func(t *testing.T) {
		s := State{Mode: Actual, PanX: 200, PanY: -100}
		startScale := s.Scale(imgW, imgH, winW, winH, false)
		pointX, pointY := -s.PanX/startScale, -s.PanY/startScale

		s.ZoomIn(imgW, imgH, winW, winH, false)
		requireFiniteState(t, "ZoomIn", s)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "scale", s.Scale(imgW, imgH, winW, winH, false), 1.25)
		requireApprox(t, "PanX", s.PanX, 250)
		requireApprox(t, "PanY", s.PanY, -125)
		newScale := s.Scale(imgW, imgH, winW, winH, false)
		requireApprox(t, "image point under viewport centre X", -s.PanX/newScale, pointX)
		requireApprox(t, "image point under viewport centre Y", -s.PanY/newScale, pointY)
	})

	t.Run("fitZoomInStartsCentred", func(t *testing.T) {
		s := State{Mode: Fit}
		s.ZoomIn(imgW, imgH, winW, winH, false)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "scale", s.Scale(imgW, imgH, winW, winH, false), 0.25)
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
	})

	t.Run("anchorInvariantAcrossSequence", func(t *testing.T) {
		s := State{Mode: Manual, Zoom: 1.5, PanX: 300, PanY: -150}
		scale := s.Scale(imgW, imgH, winW, winH, false)
		pointX, pointY := -s.PanX/scale, -s.PanY/scale

		ops := []struct {
			name string
			zoom func()
		}{
			{"zoomIn1", func() { s.ZoomIn(imgW, imgH, winW, winH, false) }},
			{"zoomIn2", func() { s.ZoomIn(imgW, imgH, winW, winH, false) }},
			{"zoomOut1", func() { s.ZoomOut(imgW, imgH, winW, winH, false) }},
			{"zoomOut2", func() { s.ZoomOut(imgW, imgH, winW, winH, false) }},
		}
		for _, op := range ops {
			op.zoom()
			requireFiniteState(t, op.name, s)
			if s.Mode != Manual {
				t.Fatalf("%s: Mode = %v, want Manual", op.name, s.Mode)
			}
			cur := s.Scale(imgW, imgH, winW, winH, false)
			requireApprox(t, op.name+" image point X", -s.PanX/cur, pointX)
			requireApprox(t, op.name+" image point Y", -s.PanY/cur, pointY)
		}
		requireApprox(t, "final scale", s.Scale(imgW, imgH, winW, winH, false), 1.5)
		requireApprox(t, "final PanX", s.PanX, 300)
		requireApprox(t, "final PanY", s.PanY, -150)
	})
}

func TestClampPan(t *testing.T) {
	tests := []struct {
		name         string
		state        State
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
		inX, inY     float64
		wantX, wantY float64
	}{
		{
			name: "fitDownscaled", state: State{Mode: Fit},
			imgW: 2000, imgH: 1000, winW: 800, winH: 600,
			inX: 999, inY: -999, wantX: 0, wantY: 0,
		},
		{
			name: "fitUpscaled", state: State{Mode: Fit},
			imgW: 100, imgH: 100, winW: 400, winH: 400, allowUpscale: true,
			inX: 50, inY: 50, wantX: 0, wantY: 0,
		},
		{
			name: "actualLandscape", state: State{Mode: Actual},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 1000, inY: -1000, wantX: 300, wantY: -50,
		},
		{
			name: "actualPositiveInBounds", state: State{Mode: Actual},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 123.5, inY: -45.25, wantX: 123.5, wantY: -45.25,
		},
		{
			name: "actualSmallerWidth", state: State{Mode: Actual},
			imgW: 200, imgH: 1000, winW: 400, winH: 400,
			inX: 50, inY: 1000, wantX: 0, wantY: 300,
		},
		{
			name: "actualExactViewport", state: State{Mode: Actual},
			imgW: 400, imgH: 400, winW: 400, winH: 400,
			inX: 10, inY: 10, wantX: 0, wantY: 0,
		},
		{
			name: "manualZoomOne", state: State{Mode: Manual, Zoom: 1},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: -1000, inY: 1000, wantX: -300, wantY: 50,
		},
		{
			name: "manualZoomTwo", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 10000, inY: -10000, wantX: 800, wantY: -300,
		},
		{
			name: "manualZoomTwoInside", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 123.5, inY: -45.25, wantX: 123.5, wantY: -45.25,
		},
		{
			name: "manualZoomHalf", state: State{Mode: Manual, Zoom: 0.5},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 100, inY: 100, wantX: 50, wantY: 0,
		},
		{
			name: "rotation90", state: State{Mode: Manual, Zoom: 1, Rotation: 90},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 1000, inY: -1000, wantX: 50, wantY: -300,
		},
		{
			name: "rotation270", state: State{Mode: Manual, Zoom: 1, Rotation: 270},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: -1000, inY: 1000, wantX: -50, wantY: 300,
		},

		{
			name: "rotation180", state: State{Mode: Manual, Zoom: 1, Rotation: 180},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 1000, inY: -1000, wantX: 300, wantY: -50,
		},
		{
			name: "rotatedActual", state: State{Mode: Actual, Rotation: 90},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 1000, inY: -1000, wantX: 50, wantY: -300,
		},
		{
			name: "rotation90WideImage", state: State{Mode: Manual, Zoom: 1, Rotation: 90},
			imgW: 500, imgH: 2000, winW: 800, winH: 600,
			inX: -1000, inY: 100, wantX: -600, wantY: 0,
		},
		{
			name: "manualAtFractionalFit", state: State{Mode: Manual, Zoom: FitScale(151, 151, 100, 100, false)},
			imgW: 151, imgH: 151, winW: 100, winH: 100,
			inX: 10, inY: -10, wantX: 0, wantY: 0,
		},
		{
			name: "manualAtExactFit", state: State{Mode: Manual, Zoom: 0.4},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 10, inY: 10, wantX: 0, wantY: 0,
		},
		{
			name: "manualAboveMaxZoom", state: State{Mode: Manual, Zoom: 100},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 1e9, inY: -1e9, wantX: 7800, wantY: -3800,
		},
		{
			name: "manualBelowMin", state: State{Mode: Manual, Zoom: 0.01},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: 10, inY: 10, wantX: 0, wantY: 0,
		},
		{
			name: "upscaleManualBelowFloor", state: State{Mode: Manual, Zoom: 0.5},
			imgW: 100, imgH: 100, winW: 400, winH: 400, allowUpscale: true,
			inX: 10, inY: 10, wantX: 0, wantY: 0,
		},
		{
			name: "upscaleManualZoom2Fits", state: State{Mode: Manual, Zoom: 2},
			imgW: 100, imgH: 100, winW: 400, winH: 400, allowUpscale: true,
			inX: 100, inY: -100, wantX: 0, wantY: 0,
		},
		{
			name: "upscaleManualZoom5", state: State{Mode: Manual, Zoom: 5},
			imgW: 100, imgH: 100, winW: 400, winH: 400, allowUpscale: true,
			inX: 100, inY: 100, wantX: 50, wantY: 50,
		},
		{
			name: "zeroWindowWidth", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 0, winH: 400,
			inX: 10, inY: 20, wantX: 0, wantY: 0,
		},
		{
			name: "zeroWindowHeight", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 400, winH: 0,
			inX: 10, inY: 20, wantX: 0, wantY: 0,
		},
		{
			name: "negativeWindow", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: -400, winH: -600,
			inX: 10, inY: 20, wantX: 0, wantY: 0,
		},
		{
			name: "zeroImage", state: State{Mode: Manual, Zoom: 2},
			imgW: 0, imgH: 0, winW: 400, winH: 400,
			inX: 10, inY: 20, wantX: 0, wantY: 0,
		},
		{
			name: "negativeImage", state: State{Mode: Manual, Zoom: 2},
			imgW: -100, imgH: -100, winW: 400, winH: 400,
			inX: 10, inY: 20, wantX: 0, wantY: 0,
		},
		{
			name: "nanPan", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: math.NaN(), inY: math.NaN(), wantX: 0, wantY: 0,
		},
		{
			name: "infPan", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			inX: math.Inf(1), inY: math.Inf(-1), wantX: 800, wantY: -300,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.state
			s.PanX = tc.inX
			s.PanY = tc.inY
			s.ClampPan(tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
			requireFiniteState(t, "ClampPan", s)
			if s.Mode != tc.state.Mode {
				t.Errorf("Mode = %v, want preserved %v", s.Mode, tc.state.Mode)
			}
			if s.Zoom != tc.state.Zoom {
				t.Errorf("Zoom = %v, want preserved %v", s.Zoom, tc.state.Zoom)
			}
			if s.Rotation != tc.state.Rotation {
				t.Errorf("Rotation = %d, want preserved %d", s.Rotation, tc.state.Rotation)
			}
			requireApprox(t, "PanX", s.PanX, tc.wantX)
			requireApprox(t, "PanY", s.PanY, tc.wantY)
		})
	}
}

func TestPanBy(t *testing.T) {
	tests := []struct {
		name         string
		state        State
		imgW, imgH   int
		winW, winH   int
		allowUpscale bool
		steps        [][2]float64
		wantX, wantY float64
	}{
		{
			name: "fitStaysCentred", state: State{Mode: Fit, Zoom: 1.5, Rotation: 90},
			imgW: 1000, imgH: 500, winW: 400, winH: 400, allowUpscale: false,
			steps: [][2]float64{{500, -500}}, wantX: 0, wantY: 0,
		},
		{
			name: "fitUpscaleStaysCentred", state: State{Mode: Fit},
			imgW: 100, imgH: 100, winW: 400, winH: 400, allowUpscale: true,
			steps: [][2]float64{{100, 100}}, wantX: 0, wantY: 0,
		},
		{
			name: "actualClamps", state: State{Mode: Actual},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{100, 20}, {-500, -1000}}, wantX: -300, wantY: -50,
		},
		{
			name: "actualAccumulates", state: State{Mode: Actual},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{-100, -20}, {50, 10}}, wantX: -50, wantY: -10,
		},
		{
			name: "manualZoomTwoClamps", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{1000, 1000}}, wantX: 800, wantY: 300,
		},
		{
			name: "manualZoomTwoAccumulates", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{100, 50}, {200, -30}}, wantX: 300, wantY: 20,
		},
		{
			name: "manualZoomTwoNegativeClamp", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{-1e6, -1e6}}, wantX: -800, wantY: -300,
		},
		{
			name: "manualZoomOne", state: State{Mode: Manual, Zoom: 1},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{1000, -1000}}, wantX: 300, wantY: -50,
		},
		{
			name: "rotated90", state: State{Mode: Manual, Zoom: 1, Rotation: 90},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{1000, -1000}}, wantX: 50, wantY: -300,
		},
		{
			name: "rotated270", state: State{Mode: Manual, Zoom: 1, Rotation: 270},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{1000, -1000}}, wantX: 50, wantY: -300,
		},
		{
			name: "actualSmallerWidth", state: State{Mode: Actual},
			imgW: 200, imgH: 1000, winW: 400, winH: 400,
			steps: [][2]float64{{50, 1000}}, wantX: 0, wantY: 300,
		},
		{
			name: "zeroWindow", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: 0, winH: 0,
			steps: [][2]float64{{10, 10}}, wantX: 0, wantY: 0,
		},
		{
			name: "negativeWindow", state: State{Mode: Manual, Zoom: 2},
			imgW: 1000, imgH: 500, winW: -10, winH: -20,
			steps: [][2]float64{{10, 10}}, wantX: 0, wantY: 0,
		},
		{
			name: "nonFiniteDeltas", state: State{Mode: Manual, Zoom: 2, PanX: 100},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{math.NaN(), 10}, {math.Inf(1), math.Inf(-1)}},
			wantX: 800, wantY: -300,
		},
		{
			name: "nanExistingPan", state: State{Mode: Manual, Zoom: 2, PanX: math.NaN(), PanY: math.NaN()},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{0, 0}}, wantX: 0, wantY: 0,
		},
		{
			name: "fitWithExistingPan", state: State{Mode: Fit, PanX: 10, PanY: 20},
			imgW: 1000, imgH: 500, winW: 400, winH: 400,
			steps: [][2]float64{{0, 0}}, wantX: 0, wantY: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.state
			for i, step := range tc.steps {
				s.PanBy(step[0], step[1], tc.imgW, tc.imgH, tc.winW, tc.winH, tc.allowUpscale)
				requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
				if s.Mode != tc.state.Mode {
					t.Fatalf("step %d: Mode = %v, want preserved %v", i+1, s.Mode, tc.state.Mode)
				}
				if s.Zoom != tc.state.Zoom {
					t.Fatalf("step %d: Zoom = %v, want preserved %v", i+1, s.Zoom, tc.state.Zoom)
				}
				if s.Rotation != tc.state.Rotation {
					t.Fatalf("step %d: Rotation = %d, want preserved %d", i+1, s.Rotation, tc.state.Rotation)
				}
			}
			requireApprox(t, "PanX", s.PanX, tc.wantX)
			requireApprox(t, "PanY", s.PanY, tc.wantY)
		})
	}
}

func TestRotateKeepsModeResetsPanAndNormalizes(t *testing.T) {
	rotationCases := []struct {
		name      string
		start     int
		delta     int
		wantDelta int
	}{
		{"zeroDelta", 0, 0, 0},
		{"plus90", 0, 90, 90},
		{"plus180", 0, 180, 180},
		{"plus270", 0, 270, 270},
		{"plus360", 0, 360, 0},
		{"plus450", 0, 450, 90},
		{"minus90", 0, -90, 270},
		{"minus180", 0, -180, 180},
		{"minus270", 0, -270, 90},
		{"minus450", 0, -450, 270},
		{"accumulate90", 90, 90, 180},
		{"accumulate180", 180, 180, 0},
		{"wrap270Plus90", 270, 90, 0},
		{"from270Minus90", 270, -90, 180},
		{"from90Minus180", 90, -180, 270},
		{"from180Plus270", 180, 270, 90},
		{"unnormalizedStart", 450, 90, 180},
		{"unnormalizedNegativeStart", -90, 90, 0},
		{"largeDelta", 0, 360*1000 + 270, 270},
		{"largeNegativeDelta", 180, -360*1000 - 90, 90},
	}
	modes := []struct {
		name string
		mode Mode
	}{
		{"fit", Fit},
		{"actual", Actual},
		{"manual", Manual},
	}
	for _, mc := range modes {
		for _, tc := range rotationCases {
			t.Run(mc.name+"/"+tc.name, func(t *testing.T) {
				s := State{
					Mode:     mc.mode,
					Zoom:     1.0,
					PanX:     12,
					PanY:     -8,
					Rotation: tc.start,
				}
				s.Rotate(tc.delta, 1000, 1000, 500, 500, false)
				requireFiniteState(t, "Rotate", s)
				if s.Mode != mc.mode {
					t.Errorf("Mode = %v, want preserved %v", s.Mode, mc.mode)
				}
				if s.Rotation != tc.wantDelta {
					t.Errorf("Rotation = %d, want %d", s.Rotation, tc.wantDelta)
				}
				if s.PanX != 0 || s.PanY != 0 {
					t.Errorf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
				}
				if s.Zoom != 1.0 {
					t.Errorf("Zoom = %v, want preserved 1.0", s.Zoom)
				}
				if got := s.Scale(1000, 1000, 500, 500, false); math.IsNaN(got) || math.IsInf(got, 0) || got <= 0 {
					t.Errorf("Scale = %v, want finite positive", got)
				}
			})
		}
	}
}

func TestRotateBehaviour(t *testing.T) {
	t.Run("fitRecalculates", func(t *testing.T) {
		const imgW, imgH, winW, winH = 2000, 1000, 800, 600
		s := State{Mode: Fit}
		requireApprox(t, "fit at 0", s.Scale(imgW, imgH, winW, winH, false), 0.4)
		s.Rotate(90, imgW, imgH, winW, winH, false)
		if s.Mode != Fit || s.Rotation != 90 {
			t.Fatalf("state = %+v, want Fit at 90", s)
		}
		requireApprox(t, "fit at 90", s.Scale(imgW, imgH, winW, winH, false), 0.3)
		if w, h := s.EffectiveSize(imgW, imgH); w != 1000 || h != 2000 {
			t.Fatalf("EffectiveSize = (%d, %d), want (1000, 2000)", w, h)
		}
		s.Rotate(90, imgW, imgH, winW, winH, false)
		requireApprox(t, "fit at 180", s.Scale(imgW, imgH, winW, winH, false), 0.4)
		s.Rotate(90, imgW, imgH, winW, winH, false)
		requireApprox(t, "fit at 270", s.Scale(imgW, imgH, winW, winH, false), 0.3)
		s.Rotate(90, imgW, imgH, winW, winH, false)
		if s.Rotation != 0 {
			t.Fatalf("Rotation = %d, want 0", s.Rotation)
		}
		requireApprox(t, "fit at 360", s.Scale(imgW, imgH, winW, winH, false), 0.4)

		s.Rotate(-90, imgW, imgH, winW, winH, false)
		if s.Rotation != 270 {
			t.Fatalf("Rotation after -90 = %d, want 270", s.Rotation)
		}
		requireApprox(t, "fit at -90", s.Scale(imgW, imgH, winW, winH, false), 0.3)
	})

	t.Run("fitRecalculatesWithUpscale", func(t *testing.T) {
		// Effective sizes: 100x1000 (fit 0.4) and 1000x100 (fit 2.0).
		const imgW, imgH, winW, winH = 100, 1000, 2000, 400
		s := State{Mode: Fit}
		requireApprox(t, "fit at 0", s.Scale(imgW, imgH, winW, winH, true), 0.4)
		s.Rotate(90, imgW, imgH, winW, winH, true)
		if s.Mode != Fit {
			t.Fatalf("Mode = %v, want Fit", s.Mode)
		}
		requireApprox(t, "fit at 90", s.Scale(imgW, imgH, winW, winH, true), 2.0)
	})

	t.Run("actualStaysOneToOne", func(t *testing.T) {
		const imgW, imgH = 2000, 1000
		s := State{Mode: Actual, PanX: 300, PanY: 50}
		requireApprox(t, "initial scale", s.Scale(imgW, imgH, 800, 600, false), 1.0)

		steps := []struct {
			delta    int
			winW     int
			winH     int
			rotation int
		}{
			{90, 800, 600, 90},
			{90, 100, 100, 180},
			{90, 3000, 2000, 270},
			{90, 1, 1, 0},
			{-90, 50, 5000, 270},
			{180, 800, 600, 90},
			{270, 4000, 3000, 0},
		}
		for i, st := range steps {
			s.Rotate(st.delta, imgW, imgH, st.winW, st.winH, true)
			requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
			if s.Mode != Actual {
				t.Fatalf("step %d: Mode = %v, want Actual", i+1, s.Mode)
			}
			if s.PanX != 0 || s.PanY != 0 {
				t.Fatalf("step %d: pan = (%v, %v), want (0, 0)", i+1, s.PanX, s.PanY)
			}
			if s.Rotation != st.rotation {
				t.Fatalf("step %d: Rotation = %d, want %d", i+1, s.Rotation, st.rotation)
			}
			if got := s.Scale(imgW, imgH, st.winW, st.winH, true); got != 1.0 {
				t.Fatalf("step %d: Scale = %v, want exactly 1.0", i+1, got)
			}
		}
	})

	t.Run("manualKeepsZoomWhenValid", func(t *testing.T) {
		const imgW, imgH, winW, winH = 2000, 1000, 800, 600
		s := State{Mode: Manual, Zoom: 2, PanX: 100, PanY: 50}
		s.Rotate(90, imgW, imgH, winW, winH, false)
		requireFiniteState(t, "Rotate", s)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		if s.Zoom != 2 {
			t.Fatalf("Zoom = %v, want 2", s.Zoom)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		requireApprox(t, "scale", s.Scale(imgW, imgH, winW, winH, false), 2)
		s.Rotate(-90, imgW, imgH, winW, winH, false)
		if s.Rotation != 0 || s.Zoom != 2 || s.Mode != Manual {
			t.Fatalf("state = %+v, want Manual Zoom 2 Rotation 0", s)
		}
	})

	t.Run("manualClampsUpToNewFit", func(t *testing.T) {
		// Unrotated fit = min(500/1000, 800/500) = 0.5; rotated 90 makes the
		// effective size 500x1000, so fit = min(500/500, 800/1000) = 0.8.
		const imgW, imgH, winW, winH = 1000, 500, 500, 800
		s := State{Mode: Manual, Zoom: 0.6, PanX: 10, PanY: -5}
		requireApprox(t, "fit before", FitScale(imgW, imgH, winW, winH, false), 0.5)
		s.Rotate(90, imgW, imgH, winW, winH, false)
		requireFiniteState(t, "Rotate", s)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "Zoom after rotate", s.Zoom, 0.8)
		requireApprox(t, "Scale after rotate", s.Scale(imgW, imgH, winW, winH, false), 0.8)
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}

		// Rotating back leaves manual zoom at its kept value, not the lower fit.
		s.Rotate(-90, imgW, imgH, winW, winH, false)
		if s.Rotation != 0 || s.Mode != Manual {
			t.Fatalf("state = %+v, want Manual Rotation 0", s)
		}
		requireApprox(t, "Zoom after rotating back", s.Zoom, 0.8)
		requireApprox(t, "Scale after rotating back", s.Scale(imgW, imgH, winW, winH, false), 0.8)
	})

	t.Run("manualClampsToMaxZoom", func(t *testing.T) {
		const imgW, imgH, winW, winH = 1000, 500, 500, 800
		s := State{Mode: Manual, Zoom: 100, PanX: 5}
		s.Rotate(90, imgW, imgH, winW, winH, false)
		requireFiniteState(t, "Rotate", s)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		if s.Zoom != MaxZoom {
			t.Fatalf("Zoom = %v, want %v", s.Zoom, MaxZoom)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		requireApprox(t, "scale", s.Scale(imgW, imgH, winW, winH, false), MaxZoom)
	})

	t.Run("manualUpscaleFloorAtOneNotFit", func(t *testing.T) {
		const imgW, imgH, winW, winH = 100, 100, 400, 400
		s := State{Mode: Manual, Zoom: 0.5, PanX: 10}
		s.Rotate(90, imgW, imgH, winW, winH, true)
		requireFiniteState(t, "Rotate", s)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		requireApprox(t, "Zoom", s.Zoom, 1.0)
		requireApprox(t, "Scale", s.Scale(imgW, imgH, winW, winH, true), 1.0)
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		s.Rotate(180, imgW, imgH, winW, winH, true)
		requireApprox(t, "Zoom after second rotate", s.Zoom, 1.0)
	})

	t.Run("manualUpscaleRotateIntoUpscaledFit", func(t *testing.T) {
		// 100x1000 in 2000x400, upscale allowed: fit is 0.4 unrotated and 2.0 at 90.
		const imgW, imgH, winW, winH = 100, 1000, 2000, 400
		s := State{Mode: Manual, Zoom: 0.5, PanX: 7}
		requireApprox(t, "fit before", FitScale(imgW, imgH, winW, winH, true), 0.4)
		s.Rotate(90, imgW, imgH, winW, winH, true)
		requireFiniteState(t, "Rotate", s)
		if s.Mode != Manual {
			t.Fatalf("Mode = %v, want Manual", s.Mode)
		}
		if s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
		}
		// New fit is 2.0, but manual floor is min(2.0, 1.0) = 1.0.
		requireApprox(t, "Zoom", s.Zoom, 1.0)
		requireApprox(t, "Scale", s.Scale(imgW, imgH, winW, winH, true), 1.0)
	})

	t.Run("manualOneToOneStaysOneToOne", func(t *testing.T) {
		const imgW, imgH, winW, winH = 1000, 1000, 200, 200
		s := State{Mode: Manual, Zoom: 1.0}
		requireApprox(t, "fit", FitScale(imgW, imgH, winW, winH, false), 0.2)
		for i, delta := range []int{90, 90, 90, 90, -90, 180} {
			s.Rotate(delta, imgW, imgH, winW, winH, false)
			requireFiniteState(t, fmt.Sprintf("step %d", i+1), s)
			if s.Mode != Manual {
				t.Fatalf("step %d: Mode = %v, want Manual", i+1, s.Mode)
			}
			requireApprox(t, fmt.Sprintf("step %d Zoom", i+1), s.Zoom, 1.0)
			requireApprox(t, fmt.Sprintf("step %d Scale", i+1),
				s.Scale(imgW, imgH, winW, winH, false), 1.0)
		}
		s.Rotate(90, imgW, imgH, 3000, 3000, false)
		requireApprox(t, "Scale after window change", s.Scale(imgW, imgH, 3000, 3000, false), 1.0)
	})

	t.Run("deltaZeroStillResetsPan", func(t *testing.T) {
		s := State{Mode: Manual, Zoom: 2, PanX: 50, PanY: -50, Rotation: 90}
		s.Rotate(0, 2000, 1000, 800, 600, false)
		if s.Rotation != 90 || s.Mode != Manual || s.Zoom != 2 || s.PanX != 0 || s.PanY != 0 {
			t.Fatalf("state = %+v, want Rotation 90, Manual, Zoom 2, zero pan", s)
		}
	})

	t.Run("manualNonFiniteZoomClamped", func(t *testing.T) {
		cases := []struct {
			name string
			zoom float64
			want float64
		}{
			{"nan", math.NaN(), 0.5},
			{"posInf", math.Inf(1), MaxZoom},
			{"negInf", math.Inf(-1), 0.5},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				s := State{Mode: Manual, Zoom: tc.zoom}
				s.Rotate(90, 1000, 1000, 500, 500, false)
				requireFiniteState(t, "Rotate", s)
				if s.Mode != Manual {
					t.Fatalf("Mode = %v, want Manual", s.Mode)
				}
				requireApprox(t, "Zoom", s.Zoom, tc.want)
			})
		}
	})
}

func TestDegenerateInputsStayFinite(t *testing.T) {
	states := []struct {
		name string
		s    State
	}{
		{"zero", State{}},
		{"fitInfZoom", State{Mode: Fit, Zoom: math.Inf(1), PanX: math.Inf(1), PanY: math.Inf(-1)}},
		{"actualNaN", State{Mode: Actual, Zoom: math.NaN(), PanX: math.NaN(), PanY: math.NaN()}},
		{"manualNaN", State{Mode: Manual, Zoom: math.NaN(), PanX: math.NaN(), PanY: math.NaN(), Rotation: 270}},
		{"manualPosInfZoom", State{Mode: Manual, Zoom: math.Inf(1), PanX: math.Inf(1), PanY: math.Inf(-1)}},
		{"manualNegInfZoom", State{Mode: Manual, Zoom: math.Inf(-1), PanX: 1e308, PanY: -1e308}},
		{"manualNegativeZoom", State{Mode: Manual, Zoom: -5}},
		{"manualZeroZoom", State{Mode: Manual, Zoom: 0}},
		{"manualHugeZoom", State{Mode: Manual, Zoom: 1e300, PanX: 1e300, PanY: -1e300}},
		{"manualTinyZoom", State{Mode: Manual, Zoom: 1e-300, Rotation: 90}},
		{"unknownMode", State{Mode: Mode(42), Zoom: math.NaN(), PanX: math.Inf(1), PanY: math.NaN(), Rotation: 270}},
	}
	dims := []struct {
		name       string
		w, h       int
		winW, winH int
	}{
		{"allZero", 0, 0, 0, 0},
		{"allNegative", -100, -50, -10, -20},
		{"zeroImageW", 0, 100, 800, 600},
		{"zeroImageH", 100, 0, 800, 600},
		{"zeroWin", 1000, 500, 0, 0},
		{"zeroWinW", 1000, 500, 0, 600},
		{"zeroWinH", 1000, 500, 800, 0},
		{"negativeWin", 1000, 500, -800, -600},
		{"negativeImage", -1000, -500, 800, 600},
		{"hugeImage", math.MaxInt, math.MaxInt, 1, 1},
		{"hugeWin", 1, 1, math.MaxInt, math.MaxInt},
		{"hugeBoth", math.MaxInt / 2, math.MaxInt / 2, math.MaxInt / 2, math.MaxInt / 2},
		{"mixedHuge", math.MaxInt, 1, 1, math.MaxInt},
	}

	for _, st := range states {
		for _, dm := range dims {
			for _, allow := range []bool{false, true} {
				name := fmt.Sprintf("%s/%s/upscale=%t", st.name, dm.name, allow)
				t.Run(name, func(t *testing.T) {
					imgW, imgH, winW, winH := dm.w, dm.h, dm.winW, dm.winH

					checkScale := func(context string, s State) float64 {
						t.Helper()
						sc := s.Scale(imgW, imgH, winW, winH, allow)
						if math.IsNaN(sc) || math.IsInf(sc, 0) || sc <= 0 {
							t.Errorf("%s: Scale = %v, want finite positive", context, sc)
						}
						requireFiniteFloats(t, context, s)
						return sc
					}
					checkBounds := func(context string, s State) {
						t.Helper()
						sc := checkScale(context, s)
						effW, effH := s.EffectiveSize(imgW, imgH)
						if winW <= 0 || winH <= 0 || s.Mode == Fit {
							// Fit pan is always zero; non-positive viewport clamps all pan.
							if s.PanX != 0 || s.PanY != 0 {
								t.Errorf("%s: pan = (%v, %v), want (0, 0)", context, s.PanX, s.PanY)
							}
							return
						}
						maxX := 0.0
						if effW > 0 {
							maxX = math.Max(0, (float64(effW)*sc-float64(winW))/2)
						}
						maxY := 0.0
						if effH > 0 {
							maxY = math.Max(0, (float64(effH)*sc-float64(winH))/2)
						}
						tolX := testEps*math.Max(1, maxX) + 1e-12
						tolY := testEps*math.Max(1, maxY) + 1e-12
						if math.Abs(s.PanX) > maxX+tolX {
							t.Errorf("%s: PanX = %v exceeds bound %v", context, s.PanX, maxX)
						}
						if math.Abs(s.PanY) > maxY+tolY {
							t.Errorf("%s: PanY = %v exceeds bound %v", context, s.PanY, maxY)
						}
					}

					// Package-level guards.
					if fit := FitScale(imgW, imgH, winW, winH, allow); math.IsNaN(fit) || math.IsInf(fit, 0) || fit <= 0 {
						t.Errorf("FitScale = %v, want finite positive", fit)
					}
					_, _ = RotatedSize(imgW, imgH, math.MinInt)
					_ = NormalizeRotation(math.MaxInt)

					base := st.s

					// Scale itself never mutates state and never returns NaN/Inf,
					// even when the input state contains non-finite fields.
					if sc := base.Scale(imgW, imgH, winW, winH, allow); math.IsNaN(sc) || math.IsInf(sc, 0) || sc <= 0 {
						t.Errorf("initial Scale = %v, want finite positive", sc)
					}

					// FitToWindow.
					s := base
					s.FitToWindow()
					requireFiniteState(t, "FitToWindow", s)
					if s.Mode != Fit {
						t.Errorf("FitToWindow: Mode = %v, want Fit", s.Mode)
					}
					if s.PanX != 0 || s.PanY != 0 {
						t.Errorf("FitToWindow: pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
					}
					checkBounds("FitToWindow", s)

					// ActualPixels.
					s = base
					s.ActualPixels()
					requireFiniteState(t, "ActualPixels", s)
					if s.Mode != Actual {
						t.Errorf("ActualPixels: Mode = %v, want Actual", s.Mode)
					}
					if s.PanX != 0 || s.PanY != 0 {
						t.Errorf("ActualPixels: pan = (%v, %v), want (0, 0)", s.PanX, s.PanY)
					}
					if sc := checkScale("ActualPixels", s); sc != 1.0 {
						t.Errorf("ActualPixels: Scale = %v, want 1.0", sc)
					}

					// ZoomIn repeatedly.
					s = base
					for i := 0; i < 4; i++ {
						s.ZoomIn(imgW, imgH, winW, winH, allow)
						context := fmt.Sprintf("ZoomIn %d", i+1)
						requireFiniteState(t, context, s)
						sc := checkScale(context, s)
						if s.Mode == Manual && sc > MaxZoom+testEps {
							t.Errorf("%s: Scale = %v exceeds MaxZoom", context, sc)
						}
						checkBounds(context, s)
					}

					// ZoomOut repeatedly.
					s = base
					for i := 0; i < 5; i++ {
						s.ZoomOut(imgW, imgH, winW, winH, allow)
						context := fmt.Sprintf("ZoomOut %d", i+1)
						requireFiniteState(t, context, s)
						sc := checkScale(context, s)
						if s.Mode == Manual && sc > MaxZoom+testEps {
							t.Errorf("%s: Scale = %v exceeds MaxZoom", context, sc)
						}
						if s.Mode == Actual && sc != 1.0 {
							t.Errorf("%s: Actual Scale = %v, want 1.0", context, sc)
						}
						checkBounds(context, s)
					}

					// PanBy with huge and non-finite offsets.
					s = base
					deltas := [][2]float64{
						{1e300, -1e300},
						{math.NaN(), math.NaN()},
						{math.Inf(1), math.Inf(-1)},
						{math.Inf(-1), math.Inf(1)},
					}
					for i, d := range deltas {
						s.PanBy(d[0], d[1], imgW, imgH, winW, winH, allow)
						context := fmt.Sprintf("PanBy %d", i+1)
						requireFiniteState(t, context, s)
						checkBounds(context, s)
					}

					// ClampPan with non-finite pans.
					s = base
					s.PanX = math.Inf(1)
					s.PanY = math.NaN()
					s.ClampPan(imgW, imgH, winW, winH, allow)
					requireFiniteState(t, "ClampPan", s)
					checkBounds("ClampPan", s)

					// Rotate with positive, negative, zero, and turn deltas.
					s = base
					for _, delta := range []int{90, -450, 0, 180} {
						beforeMode := s.Mode
						s.Rotate(delta, imgW, imgH, winW, winH, allow)
						context := fmt.Sprintf("Rotate %d", delta)
						requireFiniteState(t, context, s)
						if s.Mode != beforeMode {
							t.Errorf("%s: Mode = %v, want preserved %v", context, s.Mode, beforeMode)
						}
						if s.PanX != 0 || s.PanY != 0 {
							t.Errorf("%s: pan = (%v, %v), want (0, 0)", context, s.PanX, s.PanY)
						}
						sc := checkScale(context, s)
						if s.Mode == Manual && (s.Zoom > MaxZoom+testEps || sc > MaxZoom+testEps) {
							t.Errorf("%s: Manual zoom = %v, scale = %v, want <= MaxZoom", context, s.Zoom, sc)
						}
						checkBounds(context, s)
					}
				})
			}
		}
	}
}
