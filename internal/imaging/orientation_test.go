package imaging

import (
	"fmt"
	"image"
	"image/color"
	"testing"
)

// referenceOrient applies orientation o using a push-style coordinate mapping
// derived independently from the pull-style loops in ApplyOrientation.
func referenceOrient(src *image.NRGBA, o int) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if o >= 5 && o <= 8 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 1:
				dx, dy = x, y
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetNRGBA(dx, dy, src.NRGBAAt(x, y))
		}
	}
	return dst
}

func gridNRGBAWithAlpha(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := gridColor(x, y)
			c.A = uint8(200 + (x+y*2)%56) // includes semi-transparent pixels
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func assertNRGBAEqual(t *testing.T, got, want *image.NRGBA, label string) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: got nil image, want %v", label, want.Rect)
	}
	if got.Rect.Min != (image.Point{}) {
		t.Errorf("%s: bounds min = %v, want (0,0)", label, got.Rect.Min)
	}
	if got.Rect.Dx() != want.Rect.Dx() || got.Rect.Dy() != want.Rect.Dy() {
		t.Fatalf("%s: size = %dx%d, want %dx%d", label, got.Rect.Dx(), got.Rect.Dy(), want.Rect.Dx(), want.Rect.Dy())
	}
	if got.Stride != want.Rect.Dx()*4 {
		t.Errorf("%s: stride = %d, want %d", label, got.Stride, want.Rect.Dx()*4)
	}
	for y := 0; y < want.Rect.Dy(); y++ {
		for x := 0; x < want.Rect.Dx(); x++ {
			g := got.NRGBAAt(x, y)
			w := want.NRGBAAt(x, y)
			if g != w {
				t.Fatalf("%s: pixel (%d,%d) = %v, want %v", label, x, y, g, w)
			}
		}
	}
}

func TestApplyOrientationHardcoded2x3(t *testing.T) {
	// 2x3 grid with labels A..F; R encodes the label so expected layouts can
	// be written out literally.
	src := image.NewNRGBA(image.Rect(0, 0, 2, 3))
	for i := 0; i < 6; i++ {
		src.SetNRGBA(i%2, i/2, color.NRGBA{R: uint8((i + 1) * 10), A: 255})
	}
	want := map[int][]string{
		1: {"AB", "CD", "EF"},
		2: {"BA", "DC", "FE"},
		3: {"FE", "DC", "BA"},
		4: {"EF", "CD", "AB"},
		5: {"ACE", "BDF"},
		6: {"ECA", "FDB"},
		7: {"FDB", "ECA"},
		8: {"BDF", "ACE"},
	}
	for o := 1; o <= 8; o++ {
		got := ApplyOrientation(src, o)
		rows := want[o]
		if got.Rect.Dy() != len(rows) || got.Rect.Dx() != len(rows[0]) {
			t.Fatalf("orientation %d: size = %dx%d, want %dx%d", o, got.Rect.Dx(), got.Rect.Dy(), len(rows[0]), len(rows))
		}
		for y, row := range rows {
			for x := 0; x < len(row); x++ {
				idx := int(row[x] - 'A')
				wantColor := color.NRGBA{R: uint8((idx + 1) * 10), A: 255}
				if c := got.NRGBAAt(x, y); c != wantColor {
					t.Errorf("orientation %d: pixel (%d,%d) = %v, want label %c (%v)", o, x, y, c, row[x], wantColor)
				}
			}
		}
	}
}

func TestApplyOrientationAllOrientationsAndSizes(t *testing.T) {
	sizes := [][2]int{{2, 3}, {3, 2}, {4, 3}, {3, 4}, {1, 5}, {5, 1}, {1, 1}, {5, 5}}
	for _, sz := range sizes {
		src := gridNRGBAWithAlpha(sz[0], sz[1])
		for o := 1; o <= 8; o++ {
			got := ApplyOrientation(src, o)
			want := referenceOrient(src, o)
			label := fmt.Sprintf("%dx%d o=%d", sz[0], sz[1], o)
			assertNRGBAEqual(t, got, want, label)
			if o >= 5 && (got.Rect.Dx() != sz[1] || got.Rect.Dy() != sz[0]) {
				t.Errorf("%s: expected swapped dims, got %dx%d", label, got.Rect.Dx(), got.Rect.Dy())
			}
			if o <= 4 && (got.Rect.Dx() != sz[0] || got.Rect.Dy() != sz[1]) {
				t.Errorf("%s: expected unswapped dims, got %dx%d", label, got.Rect.Dx(), got.Rect.Dy())
			}
		}
	}
}

func TestApplyOrientationInvalidValues(t *testing.T) {
	src := gridNRGBA(4, 3)
	want := ApplyOrientation(src, 1)
	for _, o := range []int{0, -1, 9, 42, -100} {
		got := ApplyOrientation(src, o)
		assertNRGBAEqual(t, got, want, fmt.Sprintf("invalid orientation %d", o))
	}
}

func TestApplyOrientationNilAndEmpty(t *testing.T) {
	if got := ApplyOrientation(nil, 1); got != nil {
		t.Errorf("nil src: got %v, want nil", got)
	}
	if got := ApplyOrientation(nil, 6); got != nil {
		t.Errorf("nil src with rotation: got %v, want nil", got)
	}
	empty := image.NewNRGBA(image.Rect(0, 0, 0, 0))
	for o := 1; o <= 8; o++ {
		got := ApplyOrientation(empty, o)
		if got == nil {
			t.Fatalf("empty src o=%d: got nil", o)
		}
		if got.Rect.Dx() != 0 || got.Rect.Dy() != 0 {
			t.Errorf("empty src o=%d: got %v", o, got.Rect)
		}
	}
}

func TestApplyOrientationNRGBANoCopyAndTightness(t *testing.T) {
	src := gridNRGBAWithAlpha(4, 3)

	// Orientation 1 with a tightly packed origin-anchored NRGBA returns src.
	if got := ApplyOrientation(src, 1); got != src {
		t.Errorf("orientation 1 tight NRGBA: got new image, want same pointer")
	}
	// Non-1 orientations always allocate.
	for o := 2; o <= 8; o++ {
		if got := ApplyOrientation(src, o); got == src {
			t.Errorf("orientation %d: returned source pointer", o)
		}
	}

	// A tight NRGBA with extra stride padding must be copied into a tight
	// destination rather than returned as-is.
	padded := &image.NRGBA{
		Pix:    make([]byte, 4*6*2),
		Stride: 6 * 4,
		Rect:   image.Rect(0, 0, 4, 2),
	}
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x++ {
			padded.SetNRGBA(x, y, gridColor(x, y))
		}
	}
	got := ApplyOrientation(padded, 1)
	if got == padded {
		t.Fatal("padded NRGBA: returned source pointer")
	}
	if got.Stride != 4*4 {
		t.Errorf("padded NRGBA: stride = %d, want 16", got.Stride)
	}
	assertNRGBAEqual(t, got, referenceOrient(gridNRGBA(4, 2), 1), "padded NRGBA orientation 1")
}

func TestApplyOrientationRGBAUnpremultiplied(t *testing.T) {
	// Valid alpha-premultiplied pixels including fully transparent, fully
	// opaque, and several semi-transparent values.
	pixels := []color.RGBA{
		{R: 0, G: 0, B: 0, A: 0},
		{R: 10, G: 20, B: 30, A: 0xff},
		{R: 64, G: 32, B: 16, A: 128},
		{R: 128, G: 128, B: 128, A: 128},
		{R: 1, G: 0, B: 0, A: 1},
		{R: 200, G: 100, B: 50, A: 200},
		{R: 254, G: 127, B: 0, A: 254},
		{R: 100, G: 100, B: 100, A: 101},
		{R: 50, G: 25, B: 12, A: 50},
		{R: 128, G: 0, B: 64, A: 190},
		{R: 0, G: 255, B: 0, A: 0xff},
		{R: 255, G: 128, B: 255, A: 255},
	}
	src := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for i, p := range pixels {
		src.SetRGBA(i%4, i/4, p)
	}

	// Explicit checks for known conversions.
	got := ApplyOrientation(src, 1)
	checks := map[image.Point]color.NRGBA{
		{1, 0}: {R: 10, G: 20, B: 30, A: 0xff},
		{2, 0}: {R: 127, G: 63, B: 31, A: 128},
		{3, 0}: {R: 255, G: 255, B: 255, A: 128},
		{0, 0}: {R: 0, G: 0, B: 0, A: 0},
	}
	for pt, want := range checks {
		if c := got.NRGBAAt(pt.X, pt.Y); c != want {
			t.Errorf("RGBA unpremultiply at %v = %v, want %v", pt, c, want)
		}
	}

	// For every orientation, the fast RGBA path must match generic
	// color.NRGBAModel conversion of each source pixel.
	expectedSrc := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	for i, p := range pixels {
		expectedSrc.SetNRGBA(i%4, i/4, color.NRGBAModel.Convert(p).(color.NRGBA))
	}
	for o := 1; o <= 8; o++ {
		got := ApplyOrientation(src, o)
		want := referenceOrient(expectedSrc, o)
		assertNRGBAEqual(t, got, want, fmt.Sprintf("RGBA o=%d", o))
	}
}

func TestApplyOrientationYCbCr(t *testing.T) {
	ratios := []image.YCbCrSubsampleRatio{
		image.YCbCrSubsampleRatio444,
		image.YCbCrSubsampleRatio422,
		image.YCbCrSubsampleRatio420,
		image.YCbCrSubsampleRatio440,
		image.YCbCrSubsampleRatio411,
		image.YCbCrSubsampleRatio410,
	}
	const w, h = 5, 4
	for ri, ratio := range ratios {
		src := image.NewYCbCr(image.Rect(0, 0, w, h), ratio)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				src.Y[src.YOffset(x, y)] = uint8((x*37 + y*53 + ri*11 + 7) % 256)
			}
		}
		for i := range src.Cb {
			src.Cb[i] = uint8((i*61 + ri*17 + 3) % 256)
			src.Cr[i] = uint8((i*83 + ri*29 + 19) % 256)
		}
		base := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				yy := src.Y[src.YOffset(x, y)]
				ci := src.COffset(x, y)
				r, g, b := color.YCbCrToRGB(yy, src.Cb[ci], src.Cr[ci])
				base.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 0xff})
			}
		}
		for o := 1; o <= 8; o++ {
			got := ApplyOrientation(src, o)
			want := referenceOrient(base, o)
			assertNRGBAEqual(t, got, want, fmt.Sprintf("YCbCr %v o=%d", ratio, o))
		}
	}
}

func TestApplyOrientationGrayPalettedAndGeneric(t *testing.T) {
	const w, h = 4, 3
	grid := gridNRGBAWithAlpha(w, h)

	// Gray fast path.
	gray := image.NewGray(image.Rect(0, 0, w, h))
	grayBase := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(x*60 + y*20 + 5)
			gray.SetGray(x, y, color.Gray{Y: v})
			grayBase.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}

	// Paletted fast path, mixing NRGBA and RGBA palette entries including
	// semi-transparent alpha.
	pal := color.Palette{
		color.NRGBA{R: 200, G: 100, B: 50, A: 128},
		color.RGBA{R: 64, G: 32, B: 16, A: 128},
		color.NRGBA{R: 0, G: 0, B: 0, A: 0},
		color.NRGBA{R: 12, G: 34, B: 56, A: 255},
	}
	paletted := image.NewPaletted(image.Rect(0, 0, w, h), pal)
	palettedBase := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := uint8((x + y*2) % len(pal))
			paletted.SetColorIndex(x, y, idx)
			palettedBase.SetNRGBA(x, y, color.NRGBAModel.Convert(pal[idx]).(color.NRGBA))
		}
	}

	// Generic fallback: NRGBA64 is not one of the fast-path types.
	nrgba64 := image.NewNRGBA64(image.Rect(0, 0, w, h))
	nrgba64Base := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := color.NRGBA64{
				R: uint16(x*9000 + 1234),
				G: uint16(y*11000 + 4321),
				B: uint16((x+y)*7000 + 888),
				A: uint16(40000 + x*1000),
			}
			nrgba64.SetNRGBA64(x, y, p)
			nrgba64Base.SetNRGBA(x, y, color.NRGBAModel.Convert(p).(color.NRGBA))
		}
	}

	cases := []struct {
		name string
		src  image.Image
		base *image.NRGBA
	}{
		{"gray", gray, grayBase},
		{"paletted", paletted, palettedBase},
		{"generic NRGBA64", nrgba64, nrgba64Base},
		// NRGBA fast path comparison too.
		{"NRGBA", grid, grid},
	}
	for _, tc := range cases {
		for o := 1; o <= 8; o++ {
			got := ApplyOrientation(tc.src, o)
			want := referenceOrient(tc.base, o)
			assertNRGBAEqual(t, got, want, fmt.Sprintf("%s o=%d", tc.name, o))
		}
	}
}

func TestApplyOrientationSubimages(t *testing.T) {
	const ow, oh = 7, 6
	crop := image.Rect(2, 1, 6, 4) // 4x3 with non-zero origin

	// NRGBA subimage.
	outerNRGBA := gridNRGBAWithAlpha(ow, oh)
	subNRGBA := outerNRGBA.SubImage(crop).(*image.NRGBA)
	baseNRGBA := image.NewNRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	for y := 0; y < crop.Dy(); y++ {
		for x := 0; x < crop.Dx(); x++ {
			baseNRGBA.SetNRGBA(x, y, subNRGBA.NRGBAAt(crop.Min.X+x, crop.Min.Y+y))
		}
	}

	// RGBA subimage (valid premultiplied values).
	outerRGBA := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			a := uint8(120 + (x*13+y*7)%136)
			outerRGBA.SetRGBA(x, y, color.RGBA{
				R: uint8(int(a) * (x + 1) / ow),
				G: uint8(int(a) * (y + 1) / oh),
				B: uint8(int(a) * (x + y + 1) / (ow + oh)),
				A: a,
			})
		}
	}
	subRGBA := outerRGBA.SubImage(crop).(*image.RGBA)
	baseRGBA := image.NewNRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	for y := 0; y < crop.Dy(); y++ {
		for x := 0; x < crop.Dx(); x++ {
			baseRGBA.SetNRGBA(x, y, color.NRGBAModel.Convert(subRGBA.RGBAAt(crop.Min.X+x, crop.Min.Y+y)).(color.NRGBA))
		}
	}

	// Gray subimage.
	outerGray := image.NewGray(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			outerGray.SetGray(x, y, color.Gray{Y: uint8(x*31 + y*17)})
		}
	}
	subGray := outerGray.SubImage(crop).(*image.Gray)
	baseGray := image.NewNRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	for y := 0; y < crop.Dy(); y++ {
		for x := 0; x < crop.Dx(); x++ {
			v := subGray.GrayAt(crop.Min.X+x, crop.Min.Y+y).Y
			baseGray.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}

	// Paletted subimage.
	outerPal := opaquePaletted(ow, oh)
	subPal := outerPal.SubImage(crop).(*image.Paletted)
	basePal := image.NewNRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	for y := 0; y < crop.Dy(); y++ {
		for x := 0; x < crop.Dx(); x++ {
			basePal.SetNRGBA(x, y, color.NRGBAModel.Convert(subPal.At(crop.Min.X+x, crop.Min.Y+y)).(color.NRGBA))
		}
	}

	// YCbCr 4:2:0 subimage.
	outerYCbCr := image.NewYCbCr(image.Rect(0, 0, ow, oh), image.YCbCrSubsampleRatio420)
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			outerYCbCr.Y[outerYCbCr.YOffset(x, y)] = uint8(x*29 + y*41)
		}
	}
	for i := range outerYCbCr.Cb {
		outerYCbCr.Cb[i] = uint8(i*47 + 13)
		outerYCbCr.Cr[i] = uint8(i*71 + 31)
	}
	subYCbCr := outerYCbCr.SubImage(crop).(*image.YCbCr)
	baseYCbCr := image.NewNRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	for y := 0; y < crop.Dy(); y++ {
		for x := 0; x < crop.Dx(); x++ {
			gx, gy := crop.Min.X+x, crop.Min.Y+y
			yy := subYCbCr.Y[subYCbCr.YOffset(gx, gy)]
			ci := subYCbCr.COffset(gx, gy)
			r, g, b := color.YCbCrToRGB(yy, subYCbCr.Cb[ci], subYCbCr.Cr[ci])
			baseYCbCr.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}

	cases := []struct {
		name string
		src  image.Image
		base *image.NRGBA
	}{
		{"NRGBA", subNRGBA, baseNRGBA},
		{"RGBA", subRGBA, baseRGBA},
		{"Gray", subGray, baseGray},
		{"Paletted", subPal, basePal},
		{"YCbCr", subYCbCr, baseYCbCr},
	}
	for _, tc := range cases {
		for o := 1; o <= 8; o++ {
			got := ApplyOrientation(tc.src, o)
			want := referenceOrient(tc.base, o)
			assertNRGBAEqual(t, got, want, fmt.Sprintf("subimage %s o=%d", tc.name, o))
		}
	}
}

func TestApplyOrientationDoesNotMutateSource(t *testing.T) {
	src := gridNRGBAWithAlpha(4, 3)
	before := append([]byte(nil), src.Pix...)
	for o := 2; o <= 8; o++ {
		got := ApplyOrientation(src, o)
		got.Pix[0] ^= 0xff // mutate the result
	}
	if !equalBytes(src.Pix, before) {
		t.Error("ApplyOrientation mutated its NRGBA source")
	}

	rgba := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for i := range rgba.Pix {
		rgba.Pix[i] = uint8(i)
	}
	rgbaBefore := append([]byte(nil), rgba.Pix...)
	for o := 1; o <= 8; o++ {
		got := ApplyOrientation(rgba, o)
		got.Pix[0] ^= 0xff
	}
	if !equalBytes(rgba.Pix, rgbaBefore) {
		t.Error("ApplyOrientation mutated its RGBA source")
	}
}

func TestUnpremultiplyMatchesNRGBAModel(t *testing.T) {
	// Exhaustively compare every valid premultiplied (channel <= alpha)
	// combination against the standard library conversion.
	for a := 0; a <= 255; a++ {
		for c := 0; c <= a; c++ {
			got := unpremultiply(uint8(c), uint8(a))
			rgba := color.RGBA{R: uint8(c), G: uint8(c), B: uint8(c), A: uint8(a)}
			want := color.NRGBAModel.Convert(rgba).(color.NRGBA).R
			if got != want {
				t.Fatalf("unpremultiply(%d, %d) = %d, want %d", c, a, got, want)
			}
		}
	}
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
