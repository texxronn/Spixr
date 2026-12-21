package imaging

import (
	"image"
	"image/color"
)

// ApplyOrientation converts src to a tightly packed *image.NRGBA whose bounds
// start at (0, 0) and applies EXIF orientation 1..8:
//
//	1 = normal             5 = transpose (flip across main diagonal)
//	2 = flip horizontal    6 = rotate 90° clockwise
//	3 = rotate 180°        7 = transverse (flip across anti-diagonal)
//	4 = flip vertical      8 = rotate 270° clockwise (90° counter-clockwise)
//
// Orientations 5..8 swap width and height. Values outside 1..8 are treated as
// 1. A nil src yields nil; a zero-area src yields an empty NRGBA.
//
// If src is already a tightly packed, origin-anchored *image.NRGBA and the
// orientation is 1, src is returned as-is without copying; its pixels are
// never modified. All other inputs produce a newly allocated image.
//
// Fast paths exist for *image.NRGBA, *image.RGBA (un-premultiplying associated
// alpha), *image.YCbCr, *image.Gray, and *image.Paletted; other types use a
// generic color.NRGBAModel conversion.
func ApplyOrientation(src image.Image, orientation int) *image.NRGBA {
	if src == nil {
		return nil
	}
	if orientation < 1 || orientation > 8 {
		orientation = 1
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return &image.NRGBA{}
	}

	if orientation == 1 {
		if n, ok := src.(*image.NRGBA); ok && isTightNRGBA(n, w, h) {
			return n
		}
	}

	dstW, dstH := w, h
	if orientation >= 5 {
		dstW, dstH = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))

	switch s := src.(type) {
	case *image.NRGBA:
		orientNRGBA(dst, s, orientation)
	case *image.RGBA:
		orientRGBA(dst, s, orientation)
	case *image.YCbCr:
		orientYCbCr(dst, s, orientation)
	case *image.Gray:
		orientGray(dst, s, orientation)
	case *image.Paletted:
		orientPaletted(dst, s, orientation)
	default:
		orientGeneric(dst, src, orientation)
	}
	return dst
}

// isTightNRGBA reports whether img is an origin-anchored, tightly packed NRGBA
// whose bounds have the given dimensions.
func isTightNRGBA(img *image.NRGBA, w, h int) bool {
	if img.Rect.Min != (image.Point{}) || img.Rect.Max != (image.Point{X: w, Y: h}) {
		return false
	}
	if w <= 0 || h <= 0 || img.Stride != 4*w || img.Stride <= 0 {
		return false
	}
	return len(img.Pix)/img.Stride >= h
}

// unpremultiply converts one alpha-premultiplied 8-bit channel to its
// non-premultiplied NRGBA value. For valid premultiplied input (c <= a) the
// result matches color.NRGBAModel.Convert(color.RGBA{...}); invalid c > a is
// clamped to 255.
func unpremultiply(c, a uint8) uint8 {
	if a == 0 || c == 0 {
		return 0
	}
	if a == 0xff {
		return c
	}
	v := uint32(c) * 0xffff / uint32(a)
	if v > 0xffff {
		return 0xff
	}
	return uint8(v >> 8)
}

func orientNRGBA(dst, src *image.NRGBA, o int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dstPix, srcPix := dst.Pix, src.Pix

	if o <= 4 {
		reverseX := o == 2 || o == 3
		reverseY := o == 3 || o == 4
		for dy := 0; dy < h; dy++ {
			sy := dy
			if reverseY {
				sy = h - 1 - dy
			}
			sx, step := 0, 4
			if reverseX {
				sx, step = w-1, -4
			}
			so := sy*src.Stride + sx*4
			do := dy * dst.Stride
			for dx := 0; dx < w; dx++ {
				dstPix[do] = srcPix[so]
				dstPix[do+1] = srcPix[so+1]
				dstPix[do+2] = srcPix[so+2]
				dstPix[do+3] = srcPix[so+3]
				so += step
				do += 4
			}
		}
		return
	}

	mirrorX := o == 7 || o == 8
	reverseY := o == 6 || o == 7
	for dy := 0; dy < w; dy++ {
		sx := dy
		if mirrorX {
			sx = w - 1 - dy
		}
		sy, step := 0, src.Stride
		if reverseY {
			sy, step = h-1, -src.Stride
		}
		so := sy*src.Stride + sx*4
		do := dy * dst.Stride
		for dx := 0; dx < h; dx++ {
			dstPix[do] = srcPix[so]
			dstPix[do+1] = srcPix[so+1]
			dstPix[do+2] = srcPix[so+2]
			dstPix[do+3] = srcPix[so+3]
			so += step
			do += 4
		}
	}
}

// writeUnpremul writes an alpha-premultiplied RGBA pixel as NRGBA at do.
func writeUnpremul(dstPix []byte, do int, r, g, b, a uint8) {
	if a == 0 {
		dstPix[do] = 0
		dstPix[do+1] = 0
		dstPix[do+2] = 0
		dstPix[do+3] = 0
		return
	}
	if a == 0xff {
		dstPix[do] = r
		dstPix[do+1] = g
		dstPix[do+2] = b
		dstPix[do+3] = 0xff
		return
	}
	dstPix[do] = unpremultiply(r, a)
	dstPix[do+1] = unpremultiply(g, a)
	dstPix[do+2] = unpremultiply(b, a)
	dstPix[do+3] = a
}

func orientRGBA(dst *image.NRGBA, src *image.RGBA, o int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dstPix, srcPix := dst.Pix, src.Pix

	if o <= 4 {
		reverseX := o == 2 || o == 3
		reverseY := o == 3 || o == 4
		for dy := 0; dy < h; dy++ {
			sy := dy
			if reverseY {
				sy = h - 1 - dy
			}
			sx, step := 0, 4
			if reverseX {
				sx, step = w-1, -4
			}
			so := sy*src.Stride + sx*4
			do := dy * dst.Stride
			for dx := 0; dx < w; dx++ {
				writeUnpremul(dstPix, do, srcPix[so], srcPix[so+1], srcPix[so+2], srcPix[so+3])
				so += step
				do += 4
			}
		}
		return
	}

	mirrorX := o == 7 || o == 8
	reverseY := o == 6 || o == 7
	for dy := 0; dy < w; dy++ {
		sx := dy
		if mirrorX {
			sx = w - 1 - dy
		}
		sy, step := 0, src.Stride
		if reverseY {
			sy, step = h-1, -src.Stride
		}
		so := sy*src.Stride + sx*4
		do := dy * dst.Stride
		for dx := 0; dx < h; dx++ {
			writeUnpremul(dstPix, do, srcPix[so], srcPix[so+1], srcPix[so+2], srcPix[so+3])
			so += step
			do += 4
		}
	}
}

func orientYCbCr(dst *image.NRGBA, src *image.YCbCr, o int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dstPix := dst.Pix
	write := func(do int, sx, sy int) {
		yy := src.Y[sy*src.YStride+sx]
		ci := src.COffset(b.Min.X+sx, b.Min.Y+sy)
		r, g, bl := color.YCbCrToRGB(yy, src.Cb[ci], src.Cr[ci])
		dstPix[do] = r
		dstPix[do+1] = g
		dstPix[do+2] = bl
		dstPix[do+3] = 0xff
	}

	if o <= 4 {
		reverseX := o == 2 || o == 3
		reverseY := o == 3 || o == 4
		for dy := 0; dy < h; dy++ {
			sy := dy
			if reverseY {
				sy = h - 1 - dy
			}
			sx, step := 0, 1
			if reverseX {
				sx, step = w-1, -1
			}
			do := dy * dst.Stride
			for dx := 0; dx < w; dx++ {
				write(do, sx, sy)
				sx += step
				do += 4
			}
		}
		return
	}

	mirrorX := o == 7 || o == 8
	reverseY := o == 6 || o == 7
	for dy := 0; dy < w; dy++ {
		sx := dy
		if mirrorX {
			sx = w - 1 - dy
		}
		sy, step := 0, 1
		if reverseY {
			sy, step = h-1, -1
		}
		do := dy * dst.Stride
		for dx := 0; dx < h; dx++ {
			write(do, sx, sy)
			sy += step
			do += 4
		}
	}
}

func orientGray(dst *image.NRGBA, src *image.Gray, o int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dstPix, srcPix := dst.Pix, src.Pix

	if o <= 4 {
		reverseX := o == 2 || o == 3
		reverseY := o == 3 || o == 4
		for dy := 0; dy < h; dy++ {
			sy := dy
			if reverseY {
				sy = h - 1 - dy
			}
			sx, step := 0, 1
			if reverseX {
				sx, step = w-1, -1
			}
			so := sy*src.Stride + sx
			do := dy * dst.Stride
			for dx := 0; dx < w; dx++ {
				v := srcPix[so]
				dstPix[do] = v
				dstPix[do+1] = v
				dstPix[do+2] = v
				dstPix[do+3] = 0xff
				so += step
				do += 4
			}
		}
		return
	}

	mirrorX := o == 7 || o == 8
	reverseY := o == 6 || o == 7
	for dy := 0; dy < w; dy++ {
		sx := dy
		if mirrorX {
			sx = w - 1 - dy
		}
		sy, step := 0, src.Stride
		if reverseY {
			sy, step = h-1, -src.Stride
		}
		so := sy*src.Stride + sx
		do := dy * dst.Stride
		for dx := 0; dx < h; dx++ {
			v := srcPix[so]
			dstPix[do] = v
			dstPix[do+1] = v
			dstPix[do+2] = v
			dstPix[do+3] = 0xff
			so += step
			do += 4
		}
	}
}

func orientPaletted(dst *image.NRGBA, src *image.Paletted, o int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dstPix, srcPix := dst.Pix, src.Pix

	palette := make([][4]uint8, len(src.Palette))
	for i, c := range src.Palette {
		if c == nil {
			continue
		}
		n := color.NRGBAModel.Convert(c).(color.NRGBA)
		palette[i] = [4]uint8{n.R, n.G, n.B, n.A}
	}
	write := func(do int, idx byte) {
		if int(idx) < len(palette) {
			p := palette[idx]
			dstPix[do] = p[0]
			dstPix[do+1] = p[1]
			dstPix[do+2] = p[2]
			dstPix[do+3] = p[3]
			return
		}
		// Match image.Paletted.At for an out-of-range palette index
		// (transparent black).
		dstPix[do] = 0
		dstPix[do+1] = 0
		dstPix[do+2] = 0
		dstPix[do+3] = 0
	}

	if o <= 4 {
		reverseX := o == 2 || o == 3
		reverseY := o == 3 || o == 4
		for dy := 0; dy < h; dy++ {
			sy := dy
			if reverseY {
				sy = h - 1 - dy
			}
			sx, step := 0, 1
			if reverseX {
				sx, step = w-1, -1
			}
			so := sy*src.Stride + sx
			do := dy * dst.Stride
			for dx := 0; dx < w; dx++ {
				write(do, srcPix[so])
				so += step
				do += 4
			}
		}
		return
	}

	mirrorX := o == 7 || o == 8
	reverseY := o == 6 || o == 7
	for dy := 0; dy < w; dy++ {
		sx := dy
		if mirrorX {
			sx = w - 1 - dy
		}
		sy, step := 0, src.Stride
		if reverseY {
			sy, step = h-1, -src.Stride
		}
		so := sy*src.Stride + sx
		do := dy * dst.Stride
		for dx := 0; dx < h; dx++ {
			write(do, srcPix[so])
			so += step
			do += 4
		}
	}
}

func orientGeneric(dst *image.NRGBA, src image.Image, o int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := dst.Rect.Dx(), dst.Rect.Dy()
	dstPix := dst.Pix

	for dy := 0; dy < dh; dy++ {
		var sx, sy, stepX, stepY int
		switch o {
		case 1:
			sx, sy, stepX, stepY = 0, dy, 1, 0
		case 2:
			sx, sy, stepX, stepY = w-1, dy, -1, 0
		case 3:
			sx, sy, stepX, stepY = w-1, h-1-dy, -1, 0
		case 4:
			sx, sy, stepX, stepY = 0, h-1-dy, 1, 0
		case 5:
			sx, sy, stepX, stepY = dy, 0, 0, 1
		case 6:
			sx, sy, stepX, stepY = dy, h-1, 0, -1
		case 7:
			sx, sy, stepX, stepY = w-1-dy, h-1, 0, -1
		case 8:
			sx, sy, stepX, stepY = w-1-dy, 0, 0, 1
		}
		do := dy * dst.Stride
		for dx := 0; dx < dw; dx++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+sx, b.Min.Y+sy)).(color.NRGBA)
			dstPix[do] = c.R
			dstPix[do+1] = c.G
			dstPix[do+2] = c.B
			dstPix[do+3] = c.A
			do += 4
			sx += stepX
			sy += stepY
		}
	}
}
