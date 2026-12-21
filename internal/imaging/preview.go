package imaging

import (
	"image"
	"math"

	"golang.org/x/image/draw"
)

// Preview returns a new, independent *image.NRGBA scaled down to fit within
// maxEdge x maxEdge while preserving the aspect ratio of src. Images that
// already fit are not upscaled; they are copied at their original size.
// The result never shares backing storage with src.
//
// Preview returns nil when src is nil, maxEdge <= 0, or src has no pixels.
func Preview(src *image.NRGBA, maxEdge int) *image.NRGBA {
	if src == nil || maxEdge <= 0 {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}

	if w <= maxEdge && h <= maxEdge {
		return cloneNRGBA(src)
	}

	scale := math.Min(float64(maxEdge)/float64(w), float64(maxEdge)/float64(h))
	dstW := int(math.Round(float64(w) * scale))
	dstH := int(math.Round(float64(h) * scale))
	// Rounding can collapse an extreme aspect ratio to zero or overshoot the
	// box by a pixel; clamp into [1, maxEdge].
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	if dstW > maxEdge {
		dstW = maxEdge
	}
	if dstH > maxEdge {
		dstH = maxEdge
	}
	if dstW > w {
		dstW = w
	}
	if dstH > h {
		dstH = h
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	// BiLinear uses a scaled kernel when minifying, giving smooth
	// anti-aliased results at a modest cost compared with CatmullRom.
	draw.BiLinear.Scale(dst, dst.Rect, src, b, draw.Src, nil)
	return dst
}

// cloneNRGBA returns a tightly packed copy of src with bounds at the origin.
func cloneNRGBA(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return dst
	}
	n := w * 4
	for y := 0; y < h; y++ {
		copy(dst.Pix[y*dst.Stride:y*dst.Stride+n], src.Pix[y*src.Stride:y*src.Stride+n])
	}
	return dst
}
