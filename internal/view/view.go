// Package view implements Spixr's pure zoom, pan, and rotation state machine.
//
// All sizes, offsets, and scales are expressed in physical display pixels.
// Rotation is in-memory only, measured in degrees clockwise, and never touches
// image pixels. A State is a plain value and is not safe for concurrent
// mutation.
package view

import "math"

// Mode selects how a State derives its display scale.
type Mode int

const (
	// Fit scales the image to fit the viewport dimensions. Small images are
	// upscaled only when FitScale is called with allowUpscale set.
	Fit Mode = iota
	// Actual maps one image pixel to one physical display pixel (scale 1.0).
	Actual
	// Manual uses State.Zoom, clamped to the valid manual range.
	Manual
)

// Zoom step and scale bounds.
const (
	// ZoomStep is the multiplicative step used by ZoomIn and ZoomOut.
	ZoomStep = 1.25
	// MinZoom is the nominal lower zoom bound. The effective manual floor is
	// min(fit scale, 1.0), which can be smaller than MinZoom only for extreme
	// aspect ratios whose fitted scale is itself below MinZoom.
	MinZoom = 0.05
	// MaxZoom is the upper bound for manual zoom.
	MaxZoom = 16.0
)

// zoomEpsilon is a relative tolerance used to absorb floating-point
// round-off when comparing zoom-out results with the fit scale and when
// deciding whether an image exactly fills the viewport.
const zoomEpsilon = 1e-9

// State is the zoom, pan, and rotation state for one displayed image.
//
// The zero value is valid: it represents an unrotated, centred, fitted image.
// Zoom is meaningful only in Manual mode; Fit and Actual ignore it.
type State struct {
	Mode     Mode
	Zoom     float64 // manual only: physical display pixels per image pixel
	PanX     float64 // screen-space offset of image centre from viewport centre, physical pixels; +x right, +y down
	PanY     float64
	Rotation int // normalized 0, 90, 180, or 270 (clockwise degrees)
}

// NormalizeRotation reduces deg to a clockwise rotation in [0, 360) and
// rounds it to the nearest quarter turn, returning 0, 90, 180, or 270.
// Negative and arbitrarily large angles are handled without overflow.
func NormalizeRotation(deg int) int {
	r := deg % 360
	if r < 0 {
		r += 360
	}
	return ((r + 45) / 90 * 90) % 360
}

// RotatedSize returns the display dimensions of a w by h image after rotating
// it by rotation degrees clockwise. Rotations of 90 and 270 degrees swap width
// and height; other angles are normalized to the nearest quarter turn first.
// Non-positive dimensions are returned unchanged or swapped, and callers such
// as FitScale guard against them.
func RotatedSize(w, h, rotation int) (int, int) {
	switch NormalizeRotation(rotation) {
	case 90, 270:
		return h, w
	default:
		return w, h
	}
}

// FitScale returns the scale that fits an imgW by imgH image into a winW by
// winH viewport. Callers must pass effective (already rotated) image
// dimensions. The scale is min(winW/imgW, winH/imgH), capped at 1.0 when
// allowUpscale is false. If any dimension is non-positive, FitScale returns
// 1.0.
func FitScale(imgW, imgH, winW, winH int, allowUpscale bool) float64 {
	if imgW <= 0 || imgH <= 0 || winW <= 0 || winH <= 0 {
		return 1.0
	}
	scale := math.Min(float64(winW)/float64(imgW), float64(winH)/float64(imgH))
	if !allowUpscale && scale > 1.0 {
		scale = 1.0
	}
	return scale
}

// EffectiveSize returns the image dimensions after applying s.Rotation.
func (s State) EffectiveSize(imgW, imgH int) (int, int) {
	return RotatedSize(imgW, imgH, s.Rotation)
}

// Scale returns the physical display pixels per image pixel for s.
//
// Fit mode uses FitScale on the effective (rotated) dimensions, Actual mode
// always returns 1.0, and Manual mode clamps s.Zoom to
// [min(fitScale, 1.0), MaxZoom]. Fit and Actual ignore the stored Zoom value.
// Unknown modes behave like Fit. The result is always finite and positive,
// including for non-positive dimensions.
func (s State) Scale(imgW, imgH, winW, winH int, allowUpscale bool) float64 {
	effW, effH := s.EffectiveSize(imgW, imgH)
	fit := FitScale(effW, effH, winW, winH, allowUpscale)
	switch s.Mode {
	case Actual:
		return 1.0
	case Manual:
		return clampFloat(s.Zoom, minManualScale(fit), MaxZoom)
	default:
		return fit
	}
}

// FitToWindow switches to Fit mode and recentres the image. Rotation is
// preserved. The stored Zoom is ignored in Fit mode; a non-finite value is
// reset to zero and any finite value is left untouched.
func (s *State) FitToWindow() {
	s.Mode = Fit
	s.PanX, s.PanY = 0, 0
	if !isFinite(s.Zoom) {
		s.Zoom = 0
	}
}

// ActualPixels switches to Actual (1:1) mode and recentres the image. Rotation
// is preserved. The stored Zoom is ignored in Actual mode; a non-finite value
// is reset to zero and any finite value is left untouched.
func (s *State) ActualPixels() {
	s.Mode = Actual
	s.PanX, s.PanY = 0, 0
	if !isFinite(s.Zoom) {
		s.Zoom = 0
	}
}

// ZoomIn zooms in by one ZoomStep anchored at the viewport centre, becoming
// Manual and clamping the new scale to MaxZoom. Existing pan is scaled by
// next/cur before ClampPan so that the image point under the viewport centre
// stays in place. It is equivalent to ZoomInAt(0, 0, ...).
//
// From Fit or Actual the resulting scale is strictly greater than the current
// scale. When the current scale is already at or above MaxZoom the call does
// not change mode or scale: Manual stays Manual with Zoom clamped to MaxZoom,
// while Fit and Actual keep their mode and scale (so a Fit scale above MaxZoom
// is left as is).
func (s *State) ZoomIn(imgW, imgH, winW, winH int, allowUpscale bool) {
	s.ZoomInAt(0, 0, imgW, imgH, winW, winH, allowUpscale)
}

// ZoomInAt zooms in one ZoomStep around the given anchor, which is the
// pointer position in physical screen pixels relative to the viewport centre
// (+x right, +y down), and then clamps panning. ZoomIn(...) is equivalent to
// ZoomInAt(0, 0, ...). Non-finite anchor components are treated as zero.
//
// The new Manual scale is clamped to MaxZoom, and pan moves so the image point
// under the anchor stays fixed: Pan' = anchor - (anchor - Pan) * (next/cur),
// followed by ClampPan. A zero anchor reduces to Pan' = Pan * next/cur. The
// step size, mode transition, bounds, and no-op rules match ZoomIn exactly;
// when no zoom occurs pan is not moved by the anchor and is only passed
// through ClampPan.
func (s *State) ZoomInAt(anchorX, anchorY float64, imgW, imgH, winW, winH int, allowUpscale bool) {
	anchorX = sanitizeAnchor(anchorX)
	anchorY = sanitizeAnchor(anchorY)
	s.sanitizeStored(imgW, imgH, winW, winH, allowUpscale)
	cur := s.Scale(imgW, imgH, winW, winH, allowUpscale)
	if cur >= MaxZoom {
		if s.Mode == Manual {
			s.Zoom = MaxZoom
		}
		s.ClampPan(imgW, imgH, winW, winH, allowUpscale)
		return
	}

	next := cur * ZoomStep
	if next <= cur {
		// Guard against floating-point stagnation for extreme scales.
		next = math.Nextafter(cur, math.Inf(1))
	}
	if next > MaxZoom {
		next = MaxZoom
	}
	if next <= cur {
		s.ClampPan(imgW, imgH, winW, winH, allowUpscale)
		return
	}

	s.Mode = Manual
	s.Zoom = next
	s.zoomPanToAnchor(anchorX, anchorY, next/cur)
	s.ClampPan(imgW, imgH, winW, winH, allowUpscale)
}

// ZoomOut zooms out by one ZoomStep anchored at the viewport centre. It is
// equivalent to ZoomOutAt(0, 0, ...).
//
// Let fit be FitScale for the effective dimensions and minManual be
// min(fit, 1.0). In Fit mode ZoomOut is a no-op. When fit <= 1, a step that
// reaches or passes fit (within a small relative tolerance) switches to Fit
// mode and resets pan to zero. When fit > 1 (possible only with allowUpscale),
// manual zoom never drops below 1.0: the step clamps to Manual at 1.0 instead
// of returning to the larger Fit scale. If the resulting scale equals the
// current scale, zoom and mode are unchanged; an invalid stored Manual zoom is
// normalized. Otherwise pan scales by next/cur before ClampPan.
func (s *State) ZoomOut(imgW, imgH, winW, winH int, allowUpscale bool) {
	s.ZoomOutAt(0, 0, imgW, imgH, winW, winH, allowUpscale)
}

// ZoomOutAt is the zoom-out counterpart of ZoomInAt. It zooms out one
// ZoomStep around the given anchor (pointer position in physical screen pixels
// relative to the viewport centre, +x right, +y down) and clamps panning.
// Non-finite anchor components are treated as zero.
//
// Step size, mode transitions, bounds, Fit-landing, and no-op rules match
// ZoomOut. A manual step moves pan to anchor - (anchor - Pan) * (next/cur)
// before ClampPan, keeping the image point under the anchor in place; a zero
// anchor reduces to Pan * next/cur. Snapping to Fit resets pan to zero. When
// the step is a no-op (Fit zoom-out or already at the manual floor), pan is
// not moved by the anchor and is only passed through ClampPan.
func (s *State) ZoomOutAt(anchorX, anchorY float64, imgW, imgH, winW, winH int, allowUpscale bool) {
	anchorX = sanitizeAnchor(anchorX)
	anchorY = sanitizeAnchor(anchorY)
	s.sanitizeStored(imgW, imgH, winW, winH, allowUpscale)
	effW, effH := s.EffectiveSize(imgW, imgH)
	fit := FitScale(effW, effH, winW, winH, allowUpscale)

	if s.Mode == Fit {
		// Pressing zoom-out in Fit changes nothing; Fit pan is always centred.
		s.PanX, s.PanY = 0, 0
		return
	}

	cur := s.Scale(imgW, imgH, winW, winH, allowUpscale)
	next := cur / ZoomStep
	if !(next < cur) {
		// Defensive: cur/ZoomStep is strictly less than cur for finite cur in
		// this package's range, but keep the call a no-op if that ever fails.
		if s.Mode == Manual {
			s.Zoom = cur
		}
		s.ClampPan(imgW, imgH, winW, winH, allowUpscale)
		return
	}

	if fit <= 1 && atOrBelow(next, fit, zoomEpsilon) {
		s.Mode = Fit
		s.PanX, s.PanY = 0, 0
		return
	}

	minManual := minManualScale(fit)
	if next < minManual {
		next = minManual
	}
	if next >= cur {
		// Clamped at the manual floor (for example 1.0 when Fit is upscaled
		// above 1:1): the displayed scale does not change.
		if s.Mode == Manual {
			s.Zoom = cur
		}
		s.ClampPan(imgW, imgH, winW, winH, allowUpscale)
		return
	}

	s.Mode = Manual
	s.Zoom = next
	s.zoomPanToAnchor(anchorX, anchorY, next/cur)
	s.ClampPan(imgW, imgH, winW, winH, allowUpscale)
}

// PanBy adds a screen-space offset in physical pixels (+x right, +y down) and
// clamps the result to the pannable bounds. Mode, Zoom, and Rotation are not
// changed: panning in Fit mode clamps to zero. NaN offset components are
// ignored, infinite offsets clamp to the bounds, and the stored pan is left
// finite.
func (s *State) PanBy(dx, dy float64, imgW, imgH, winW, winH int, allowUpscale bool) {
	s.sanitizeStored(imgW, imgH, winW, winH, allowUpscale)
	if !math.IsNaN(dx) {
		s.PanX += dx
	}
	if !math.IsNaN(dy) {
		s.PanY += dy
	}
	s.ClampPan(imgW, imgH, winW, winH, allowUpscale)
}

// ClampPan clamps PanX and PanY to the pannable range at the current scale:
// half of the image's display overflow past each viewport dimension, or zero
// when the image fits in that dimension. Fit mode always recentres (pan zero),
// and non-positive viewport dimensions clamp both axes to zero. Non-finite pan
// values are replaced with finite clamped values; NaN becomes zero.
func (s *State) ClampPan(imgW, imgH, winW, winH int, allowUpscale bool) {
	s.sanitizeStored(imgW, imgH, winW, winH, allowUpscale)
	if winW <= 0 || winH <= 0 || s.Mode == Fit {
		s.PanX, s.PanY = 0, 0
		return
	}
	effW, effH := s.EffectiveSize(imgW, imgH)
	scale := s.Scale(imgW, imgH, winW, winH, allowUpscale)
	s.PanX = clampPanValue(s.PanX, panLimit(effW, scale, winW))
	s.PanY = clampPanValue(s.PanY, panLimit(effH, scale, winH))
}

// Rotate turns the view clockwise by delta degrees, keeps Mode, and resets pan
// to zero. The resulting Rotation is normalized to 0, 90, 180, or 270 and no
// image pixels are modified.
//
// Fit recalculates naturally through Scale on the next call. Actual stays at
// 1:1. In Manual mode Zoom is kept when valid and clamped to
// [min(newFit, 1.0), MaxZoom] for the rotated effective dimensions, keeping
// Mode Manual.
func (s *State) Rotate(delta, imgW, imgH, winW, winH int, allowUpscale bool) {
	s.Rotation = (NormalizeRotation(s.Rotation) + NormalizeRotation(delta)) % 360
	s.PanX, s.PanY = 0, 0
	if s.Mode == Manual {
		effW, effH := s.EffectiveSize(imgW, imgH)
		fit := FitScale(effW, effH, winW, winH, allowUpscale)
		s.Zoom = clampFloat(s.Zoom, minManualScale(fit), MaxZoom)
		return
	}
	if !isFinite(s.Zoom) {
		s.Zoom = 0
	}
}

// minManualScale returns the effective lower bound for Manual zoom. With an
// upscaled fit above 1.0, manual zoom is still allowed down to actual pixels.
func minManualScale(fit float64) float64 {
	return math.Min(fit, 1.0)
}

// clampFloat clamps v into [lo, hi]. NaN maps to lo, +Inf to hi, and -Inf to
// lo. It assumes lo <= hi and finite bounds.
func clampFloat(v, lo, hi float64) float64 {
	if math.IsNaN(v) || v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// isFinite reports whether v is neither NaN nor an infinity.
func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// sanitizeStored keeps a non-finite Zoom supplied by a caller from leaking out
// of state-mutating methods. In Manual mode it becomes the clamped effective
// scale; in other modes the ignored value is reset to zero. Finite values are
// left untouched.
func (s *State) sanitizeStored(imgW, imgH, winW, winH int, allowUpscale bool) {
	if isFinite(s.Zoom) {
		return
	}
	if s.Mode == Manual {
		s.Zoom = s.Scale(imgW, imgH, winW, winH, allowUpscale)
		return
	}
	s.Zoom = 0
}

// sanitizeAnchor treats non-finite pointer coordinates as zero so anchored
// zoom calls always leave state finite.
func sanitizeAnchor(v float64) float64 {
	if isFinite(v) {
		return v
	}
	return 0
}

// zoomPanToAnchor moves pan so the image point under (anchorX, anchorY) stays
// under the anchor when the scale changes by ratio. The caller follows this
// with ClampPan, which also restores finite values if extreme inputs overflow.
func (s *State) zoomPanToAnchor(anchorX, anchorY, ratio float64) {
	s.PanX = anchorX - (anchorX-s.PanX)*ratio
	s.PanY = anchorY - (anchorY-s.PanY)*ratio
}

// atOrBelow reports whether a <= b allowing a tiny relative tolerance for
// floating-point round-off. Inputs are positive finite values.
func atOrBelow(a, b, eps float64) bool {
	if a <= b {
		return true
	}
	return a-b <= eps*math.Max(math.Abs(a), math.Abs(b))
}

// panLimit returns half the display overflow of one axis, or zero when the
// axis fits in the viewport. A tiny relative tolerance treats floating-point
// residue around an exact fit as zero so a fitted or 1:1 image cannot pan.
func panLimit(extent int, scale float64, viewport int) float64 {
	if extent <= 0 || viewport <= 0 {
		return 0
	}
	display := float64(extent) * scale
	overflow := display - float64(viewport)
	tol := zoomEpsilon * math.Max(display, float64(viewport))
	if overflow <= tol {
		return 0
	}
	return overflow / 2
}

// clampPanValue clamps one pan axis to [-limit, limit]. A non-positive limit
// yields zero; NaN yields zero; infinities clamp to the bounds.
func clampPanValue(v, limit float64) float64 {
	if limit <= 0 || math.IsNaN(v) {
		return 0
	}
	if v > limit {
		return limit
	}
	if v < -limit {
		return -limit
	}
	return v
}
