package imaging

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestPreviewNilAndInvalid(t *testing.T) {
	src := gridNRGBA(4, 3)
	if got := Preview(nil, 100); got != nil {
		t.Errorf("Preview(nil, 100) = %v, want nil", got)
	}
	for _, maxEdge := range []int{0, -1, -100} {
		if got := Preview(src, maxEdge); got != nil {
			t.Errorf("Preview(src, %d) = %v, want nil", maxEdge, got)
		}
	}
	if got := Preview(image.NewNRGBA(image.Rect(0, 0, 0, 0)), 10); got != nil {
		t.Errorf("Preview(empty, 10) = %v, want nil", got)
	}
}

func TestPreviewNoUpscaleAndIndependentCopy(t *testing.T) {
	sizes := [][2]int{{4, 3}, {10, 10}, {7, 2}, {2, 7}}
	for _, sz := range sizes {
		src := gridNRGBAWithAlpha(sz[0], sz[1])
		orig := cloneNRGBA(src)
		for _, maxEdge := range []int{10, 100} {
			got := Preview(src, maxEdge)
			if got == nil {
				t.Fatalf("%dx%d maxEdge=%d: got nil", sz[0], sz[1], maxEdge)
			}
			if got == src {
				t.Fatalf("%dx%d maxEdge=%d: returned source pointer", sz[0], sz[1], maxEdge)
			}
			want := cloneNRGBA(orig)
			assertNRGBAEqual(t, got, want, "no-upscale preview")
			if len(got.Pix) > 0 && len(src.Pix) > 0 && &got.Pix[0] == &src.Pix[0] {
				t.Fatalf("output aliases source storage")
			}
			// Mutating the preview must not change the source.
			got.Pix[0] ^= 0xff
			assertNRGBAEqual(t, src, orig, "source after mutating preview")
		}
	}
}

func TestPreviewDownscaleDimensions(t *testing.T) {
	cases := []struct {
		w, h, maxEdge int
		wantW, wantH  int
	}{
		{400, 200, 100, 100, 50},
		{200, 400, 100, 50, 100},
		{300, 300, 100, 100, 100},
		{101, 51, 20, 20, 10},
		{51, 101, 20, 10, 20},
		{1000, 1, 10, 10, 1},
		{1, 1000, 10, 1, 10},
		{7, 5, 1, 1, 1},
		{100, 33, 20, 20, 7},
		{33, 100, 20, 7, 20},
	}
	for _, tc := range cases {
		src := gridNRGBA(tc.w, tc.h)
		got := Preview(src, tc.maxEdge)
		if got == nil {
			t.Fatalf("%dx%d maxEdge=%d: got nil", tc.w, tc.h, tc.maxEdge)
		}
		if got.Rect.Dx() != tc.wantW || got.Rect.Dy() != tc.wantH {
			t.Errorf("%dx%d maxEdge=%d: dims = %dx%d, want %dx%d",
				tc.w, tc.h, tc.maxEdge, got.Rect.Dx(), got.Rect.Dy(), tc.wantW, tc.wantH)
		}
		if got.Rect.Min != (image.Point{}) {
			t.Errorf("%dx%d: bounds min = %v", tc.w, tc.h, got.Rect.Min)
		}
		if got.Stride != got.Rect.Dx()*4 {
			t.Errorf("%dx%d: stride = %d, want %d", tc.w, tc.h, got.Stride, got.Rect.Dx()*4)
		}
		if got.Rect.Dx() > tc.maxEdge || got.Rect.Dy() > tc.maxEdge {
			t.Errorf("%dx%d: exceeds maxEdge %d: %v", tc.w, tc.h, tc.maxEdge, got.Rect)
		}
		if got.Rect.Dx() > tc.w || got.Rect.Dy() > tc.h {
			t.Errorf("%dx%d: upscaled to %v", tc.w, tc.h, got.Rect)
		}
		if got.Rect.Dx() < 1 || got.Rect.Dy() < 1 {
			t.Errorf("%dx%d: non-positive preview dims %v", tc.w, tc.h, got.Rect)
		}
		// Aspect ratio must be preserved within one output pixel unless an
		// extreme aspect ratio is clamped to a single pixel on one axis.
		if got.Rect.Dx() > 1 && got.Rect.Dy() > 1 {
			srcAspect := float64(tc.w) / float64(tc.h)
			gotAspect := float64(got.Rect.Dx()) / float64(got.Rect.Dy())
			if math.Abs(gotAspect-srcAspect) > 0.15*math.Max(1, srcAspect) {
				t.Errorf("%dx%d maxEdge=%d: aspect %.3f -> %.3f", tc.w, tc.h, tc.maxEdge, srcAspect, gotAspect)
			}
		}
	}
}

func TestPreviewSubimage(t *testing.T) {
	// Outer image is blue; the subimage is solid red with non-zero origin.
	outer := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(outer.Pix); i += 4 {
		outer.Pix[i], outer.Pix[i+1], outer.Pix[i+2], outer.Pix[i+3] = 0, 0, 255, 255
	}
	crop := image.Rect(2, 1, 6, 4) // 4x3
	for y := crop.Min.Y; y < crop.Max.Y; y++ {
		for x := crop.Min.X; x < crop.Max.X; x++ {
			outer.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	sub := outer.SubImage(crop).(*image.NRGBA)

	// No scaling: exact copy of the subimage.
	got := Preview(sub, 10)
	if got.Rect.Dx() != 4 || got.Rect.Dy() != 3 {
		t.Fatalf("subimage no-scale dims = %v", got.Rect)
	}
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			if c := got.NRGBAAt(x, y); c != (color.NRGBA{R: 255, A: 255}) {
				t.Fatalf("subimage no-scale pixel (%d,%d) = %v, want red", x, y, c)
			}
		}
	}

	// Downscaled: still only red (no blue bleed from outside the subimage).
	small := Preview(sub, 2)
	if small.Rect.Dx() < 1 || small.Rect.Dx() > 2 || small.Rect.Dy() < 1 || small.Rect.Dy() > 2 {
		t.Fatalf("subimage scaled dims = %v", small.Rect)
	}
	for y := 0; y < small.Rect.Dy(); y++ {
		for x := 0; x < small.Rect.Dx(); x++ {
			c := small.NRGBAAt(x, y)
			if c.B != 0 || c.R < 240 || c.A != 255 {
				t.Fatalf("subimage scaled pixel (%d,%d) = %v, want red", x, y, c)
			}
		}
	}
}

func TestPreviewAlpha(t *testing.T) {
	// Uniform semi-transparent color must stay semi-transparent after scaling
	// and must retain its non-premultiplied color.
	const w, h = 64, 48
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	want := color.NRGBA{R: 200, G: 100, B: 50, A: 128}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			src.SetNRGBA(x, y, want)
		}
	}
	got := Preview(src, 8)
	if got.Rect.Dx() != 8 || got.Rect.Dy() != 6 {
		t.Fatalf("dims = %v, want 8x6", got.Rect)
	}
	for y := 0; y < got.Rect.Dy(); y++ {
		for x := 0; x < got.Rect.Dx(); x++ {
			c := got.NRGBAAt(x, y)
			if c.A < 127 || c.A > 129 {
				t.Fatalf("pixel (%d,%d) alpha = %d, want ~128", x, y, c.A)
			}
			if absDiff(c.R, want.R) > 3 || absDiff(c.G, want.G) > 3 || absDiff(c.B, want.B) > 3 {
				t.Fatalf("pixel (%d,%d) = %v, want color near %v", x, y, c, want)
			}
		}
	}

	// Left half opaque red, right half fully transparent red.
	split := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 64; x++ {
			if x < 32 {
				split.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			} else {
				split.SetNRGBA(x, y, color.NRGBA{R: 255, A: 0})
			}
		}
	}
	gotSplit := Preview(split, 8)
	if gotSplit.Rect.Dx() != 8 || gotSplit.Rect.Dy() != 4 {
		t.Fatalf("split dims = %v, want 8x4", gotSplit.Rect)
	}
	for y := 0; y < gotSplit.Rect.Dy(); y++ {
		if c := gotSplit.NRGBAAt(0, y); c.A != 255 || c.R != 255 {
			t.Errorf("split left edge pixel (0,%d) = %v, want opaque red", y, c)
		}
		if c := gotSplit.NRGBAAt(gotSplit.Rect.Dx()-1, y); c.A != 0 {
			t.Errorf("split right edge pixel (%d,%d) = %v, want alpha 0", gotSplit.Rect.Dx()-1, y, c)
		}
	}
}

func absDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func TestPreviewFiltersHighFrequencyDetail(t *testing.T) {
	// 1-pixel checkerboard downscaled heavily should average to mid-gray, not
	// pick a single source pixel (which BiLinear's scaled kernel avoids).
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			v := uint8(0)
			if (x+y)%2 == 0 {
				v = 255
			}
			src.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	got := Preview(src, 4)
	if got.Rect.Dx() != 4 || got.Rect.Dy() != 4 {
		t.Fatalf("dims = %v, want 4x4", got.Rect)
	}
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			c := got.NRGBAAt(x, y)
			if c.R < 100 || c.R > 155 {
				t.Errorf("checker pixel (%d,%d) = %v, want filtered mid-gray", x, y, c)
			}
			if c.A != 255 {
				t.Errorf("checker pixel (%d,%d) alpha = %d, want 255", x, y, c.A)
			}
		}
	}
}
