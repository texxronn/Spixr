package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestDecodePNG(t *testing.T) {
	src := gridNRGBAWithAlpha(4, 3)
	// Ensure semi-transparent and fully transparent pixels are present.
	src.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	src.SetNRGBA(3, 2, color.NRGBA{A: 0})
	data := encodePNG(t, src)
	path := writeTemp(t, "image.png", data)

	img, info, err := Decode(path, 0)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	assertNRGBAEqual(t, img, src, "PNG decode")
	wantInfo := Info{Format: "png", Width: 4, Height: 3, RawWidth: 4, RawHeight: 3, Orientation: 1}
	if info != wantInfo {
		t.Errorf("Info = %+v, want %+v", info, wantInfo)
	}
	if !bytes.Equal(mustReadFile(t, path), data) {
		t.Error("Decode modified the source file")
	}
	// Result is independent of the file bytes.
	img.Pix[0] ^= 0xff
	if !bytes.Equal(mustReadFile(t, path), data) {
		t.Error("mutating decoded pixels affected source file")
	}
}

func TestDecodeJPEGWithOrientation(t *testing.T) {
	const w, h = 16, 8
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	quadrants := [4]color.NRGBA{
		{R: 255, A: 255},                 // top-left: red
		{G: 255, A: 255},                 // top-right: green
		{B: 255, A: 255},                 // bottom-left: blue
		{R: 255, G: 255, B: 255, A: 255}, // bottom-right: white
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			q := (y/(h/2))*2 + x/(w/2)
			src.SetNRGBA(x, y, quadrants[q])
		}
	}
	jpg := encodeJPEG(t, src, 100)

	// No EXIF: orientation 1.
	plainPath := writeTemp(t, "plain.jpg", jpg)
	img, info, err := Decode(plainPath, 0)
	if err != nil {
		t.Fatalf("Decode plain JPEG: %v", err)
	}
	wantPlain := Info{Format: "jpeg", Width: w, Height: h, RawWidth: w, RawHeight: h, Orientation: 1}
	if info != wantPlain {
		t.Errorf("plain JPEG Info = %+v, want %+v", info, wantPlain)
	}
	if img.Rect.Dx() != w || img.Rect.Dy() != h {
		t.Fatalf("plain JPEG dims = %dx%d, want %dx%d", img.Rect.Dx(), img.Rect.Dy(), w, h)
	}
	checkColorNear(t, img, 4, 2, quadrants[0], 45)
	checkColorNear(t, img, 12, 2, quadrants[1], 45)
	checkColorNear(t, img, 4, 6, quadrants[2], 45)
	checkColorNear(t, img, 12, 6, quadrants[3], 45)

	// Orientation 6 (rotate 90 CW): top row becomes [blue, red], bottom row
	// becomes [white, green]; dimensions swap to 8x16.
	rotJPEG := injectJPEGEXIF(t, jpg, buildExifTIFF(6, binary.LittleEndian))
	rotPath := writeTemp(t, "rot6.jpg", rotJPEG)
	img, info, err = Decode(rotPath, 0)
	if err != nil {
		t.Fatalf("Decode oriented JPEG: %v", err)
	}
	wantRot := Info{Format: "jpeg", Width: 8, Height: 16, RawWidth: 16, RawHeight: 8, Orientation: 6}
	if info != wantRot {
		t.Errorf("oriented JPEG Info = %+v, want %+v", info, wantRot)
	}
	checkColorNear(t, img, 2, 4, quadrants[2], 45)  // blue top-left
	checkColorNear(t, img, 6, 4, quadrants[0], 45)  // red top-right
	checkColorNear(t, img, 2, 12, quadrants[3], 45) // white bottom-left
	checkColorNear(t, img, 6, 12, quadrants[1], 45) // green bottom-right

	// Orientation 8 (rotate 270 CW): top row [green, white], bottom [red, blue].
	rot8 := injectJPEGEXIF(t, jpg, buildExifTIFF(8, binary.BigEndian))
	img, info, err = Decode(writeTemp(t, "rot8.jpg", rot8), 0)
	if err != nil {
		t.Fatalf("Decode oriented8 JPEG: %v", err)
	}
	if info.Orientation != 8 || info.Width != 8 || info.Height != 16 || info.RawWidth != 16 || info.RawHeight != 8 {
		t.Errorf("rot8 Info = %+v", info)
	}
	checkColorNear(t, img, 2, 4, quadrants[1], 45)  // green top-left
	checkColorNear(t, img, 6, 4, quadrants[3], 45)  // white top-right
	checkColorNear(t, img, 2, 12, quadrants[0], 45) // red bottom-left
	checkColorNear(t, img, 6, 12, quadrants[2], 45) // blue bottom-right
}

func checkColorNear(t *testing.T, img *image.NRGBA, x, y int, want color.NRGBA, tol int) {
	t.Helper()
	got := img.NRGBAAt(x, y)
	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}
	if abs(int(got.R)-int(want.R)) > tol ||
		abs(int(got.G)-int(want.G)) > tol ||
		abs(int(got.B)-int(want.B)) > tol {
		t.Errorf("pixel (%d,%d) = %v, want within %d of %v", x, y, got, tol, want)
	}
	if got.A != 255 {
		t.Errorf("pixel (%d,%d) alpha = %d, want 255", x, y, got.A)
	}
}

func TestDecodeGIFFirstFrameOnly(t *testing.T) {
	pal := color.Palette{
		color.NRGBA{R: 255, A: 255},
		color.NRGBA{G: 255, A: 255},
		color.NRGBA{B: 255, A: 255},
		color.NRGBA{R: 255, G: 255, A: 255},
	}
	first := image.NewPaletted(image.Rect(0, 0, 4, 3), pal)
	second := image.NewPaletted(image.Rect(0, 0, 4, 3), pal)
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			first.SetColorIndex(x, y, uint8((x+y)%2))
			second.SetColorIndex(x, y, uint8(2+(x+y)%2))
		}
	}
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{first, second},
		Delay: []int{0, 0},
	})
	if err != nil {
		t.Fatalf("gif.EncodeAll: %v", err)
	}
	path := writeTemp(t, "anim.gif", buf.Bytes())

	img, info, err := Decode(path, 0)
	if err != nil {
		t.Fatalf("Decode GIF: %v", err)
	}
	wantInfo := Info{Format: "gif", Width: 4, Height: 3, RawWidth: 4, RawHeight: 3, Orientation: 1}
	if info != wantInfo {
		t.Errorf("Info = %+v, want %+v", info, wantInfo)
	}
	want := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			want.SetNRGBA(x, y, color.NRGBAModel.Convert(first.At(x, y)).(color.NRGBA))
		}
	}
	assertNRGBAEqual(t, img, want, "GIF first frame")
}

func TestDecodeBMP(t *testing.T) {
	src := gridNRGBA(4, 3)
	path := writeTemp(t, "image.bmp", encodeBMP(t, src))
	img, info, err := Decode(path, 0)
	if err != nil {
		t.Fatalf("Decode BMP: %v", err)
	}
	wantInfo := Info{Format: "bmp", Width: 4, Height: 3, RawWidth: 4, RawHeight: 3, Orientation: 1}
	if info != wantInfo {
		t.Errorf("Info = %+v, want %+v", info, wantInfo)
	}
	assertNRGBAEqual(t, img, src, "BMP")
}

func TestDecodeTIFF(t *testing.T) {
	src := gridNRGBAWithAlpha(4, 3)
	path := writeTemp(t, "image.tiff", encodeTIFF(t, src))
	img, info, err := Decode(path, 0)
	if err != nil {
		t.Fatalf("Decode TIFF: %v", err)
	}
	wantInfo := Info{Format: "tiff", Width: 4, Height: 3, RawWidth: 4, RawHeight: 3, Orientation: 1}
	if info != wantInfo {
		t.Errorf("Info = %+v, want %+v", info, wantInfo)
	}
	assertNRGBAEqual(t, img, src, "TIFF")

	// Hand-built TIFFs with IFD0 orientation, both byte orders.
	base := gridNRGBA(4, 3)
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for _, o := range []int{6, 8, 2} {
			data := buildTIFF(4, 3, o, bo)
			img, info, err := Decode(writeTemp(t, "oriented.tiff", data), 0)
			if err != nil {
				t.Fatalf("Decode orientation %d endian %v: %v", o, bo, err)
			}
			if info.Orientation != o || info.Format != "tiff" || info.RawWidth != 4 || info.RawHeight != 3 {
				t.Errorf("orientation %d endian %v Info = %+v", o, bo, info)
			}
			dw, dh := 4, 3
			if o >= 5 {
				dw, dh = 3, 4
			}
			if info.Width != dw || info.Height != dh {
				t.Errorf("orientation %d Info dims = %dx%d, want %dx%d", o, info.Width, info.Height, dw, dh)
			}
			want := referenceOrient(base, o)
			assertNRGBAEqual(t, img, want, "oriented TIFF")
		}
	}
}

func TestDecodeWebP(t *testing.T) {
	base := tinyWebPBytes(t)
	baseNRGBA := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			baseNRGBA.SetNRGBA(x, y, tinyWebPPixels[y][x])
		}
	}

	// Plain WebP.
	img, info, err := Decode(writeTemp(t, "image.webp", base), 0)
	if err != nil {
		t.Fatalf("Decode WebP: %v", err)
	}
	wantInfo := Info{Format: "webp", Width: 3, Height: 2, RawWidth: 3, RawHeight: 2, Orientation: 1}
	if info != wantInfo {
		t.Errorf("Info = %+v, want %+v", info, wantInfo)
	}
	assertNRGBAEqual(t, img, baseNRGBA, "WebP")

	// WebP with an EXIF chunk carrying orientation 6.
	for _, withPrefix := range []bool{true, false} {
		exif := buildExifTIFF(6, binary.LittleEndian)
		data := buildWebPWithEXIF(t, base, 3, 2, exif, withPrefix, []byte("pad"))
		img, info, err := Decode(writeTemp(t, "oriented.webp", data), 0)
		if err != nil {
			t.Fatalf("Decode oriented WebP prefix=%v: %v", withPrefix, err)
		}
		wantInfo := Info{Format: "webp", Width: 2, Height: 3, RawWidth: 3, RawHeight: 2, Orientation: 6}
		if info != wantInfo {
			t.Errorf("oriented WebP prefix=%v Info = %+v, want %+v", withPrefix, info, wantInfo)
		}
		assertNRGBAEqual(t, img, referenceOrient(baseNRGBA, 6), "oriented WebP")
	}
}

func TestDecodePixelLimit(t *testing.T) {
	// 1000x1000 == exactly 1,000,000 pixels; 1001x1000 exceeds it.
	okPNG := encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 1000, 1000)))
	okPath := writeTemp(t, "exact.png", okPNG)
	img, info, err := Decode(okPath, 1)
	if err != nil {
		t.Fatalf("Decode exact limit: %v", err)
	}
	if img.Rect.Dx() != 1000 || img.Rect.Dy() != 1000 || info.Width != 1000 || info.Height != 1000 {
		t.Errorf("Decode exact limit dims = %v, info %+v", img.Rect, info)
	}

	bigPNG := encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 1001, 1000)))
	bigPath := writeTemp(t, "over.png", bigPNG)
	img, info, err = Decode(bigPath, 1)
	if err == nil {
		t.Fatal("Decode over limit: expected error")
	}
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("Decode over limit: error %v does not wrap ErrTooLarge", err)
	}
	if img != nil {
		t.Errorf("Decode over limit: got non-nil image")
	}
	wantInfo := Info{Format: "png", Width: 1001, Height: 1000, RawWidth: 1001, RawHeight: 1000, Orientation: 1}
	if info != wantInfo {
		t.Errorf("Decode over limit Info = %+v, want %+v", info, wantInfo)
	}

	// maxMegapixels <= 0 is unlimited.
	for _, maxMP := range []int{0, -1} {
		img, _, err := Decode(bigPath, maxMP)
		if err != nil {
			t.Fatalf("Decode unlimited maxMP=%d: %v", maxMP, err)
		}
		if img.Rect.Dx() != 1001 || img.Rect.Dy() != 1000 {
			t.Errorf("Decode unlimited dims = %v", img.Rect)
		}
	}

	// Too-large TIFF with orientation: Info should already reflect EXIF
	// orientation and oriented dimensions.
	tiffData := buildTIFF(1001, 1000, 6, binary.LittleEndian)
	img, info, err = Decode(writeTemp(t, "over.tiff", tiffData), 1)
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("too-large TIFF error = %v, want ErrTooLarge", err)
	}
	if img != nil {
		t.Errorf("too-large TIFF returned non-nil image")
	}
	wantTIFFInfo := Info{Format: "tiff", Width: 1000, Height: 1001, RawWidth: 1001, RawHeight: 1000, Orientation: 6}
	if info != wantTIFFInfo {
		t.Errorf("too-large TIFF Info = %+v, want %+v", info, wantTIFFInfo)
	}
}

func TestValidateDimensions(t *testing.T) {
	if err := validateDimensions(1000, 1000, 1); err != nil {
		t.Errorf("exact limit rejected: %v", err)
	}
	for _, tc := range []struct {
		name    string
		w, h    int
		maxMP   int
		wantErr bool
		tooBig  bool
	}{
		{"limit+1 pixel", 1000, 1001, 1, true, true},
		{"limit+1 pixel reversed", 1001, 1000, 1, true, true},
		{"unlimited zero", 1000, 1001, 0, false, false},
		{"unlimited negative", 1000, 1001, -5, false, false},
		{"huge maxMP overflow treated unlimited", 1000, 1001, math.MaxInt, false, false},
		{"zero width", 0, 10, 0, true, false},
		{"negative width", -1, 10, 0, true, false},
		{"zero height", 10, 0, 0, true, false},
		{"negative height", 10, -2, 0, true, false},
		{"pixel count overflow", math.MaxInt, 2, 0, true, true},
		{"both max int", math.MaxInt, math.MaxInt, 0, true, true},
		{"byte size overflow", math.MaxInt / 4, 2, 0, true, true},
	} {
		err := validateDimensions(tc.w, tc.h, tc.maxMP)
		if tc.wantErr && err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
		}
		if tc.wantErr && tc.tooBig && !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: error %v does not wrap ErrTooLarge", tc.name, err)
		}
		if tc.wantErr && !tc.tooBig && errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: error %v unexpectedly wraps ErrTooLarge", tc.name, err)
		}
	}
}

func TestDecodeRejectsInvalidConfigDimensions(t *testing.T) {
	// Register fake formats whose headers report invalid dimensions. Their
	// Decode functions must never be reached.
	register := func(name, magic string, cfg image.Config) {
		image.RegisterFormat(name, magic,
			func(io.Reader) (image.Image, error) {
				panic("decoder called for invalid dimensions")
			},
			func(io.Reader) (image.Config, error) { return cfg, nil },
		)
	}
	register("spixr-test-zero", "SPXRZERO", image.Config{Width: 0, Height: 10})
	register("spixr-test-neg", "SPXRNEG", image.Config{Width: 10, Height: -3})
	register("spixr-test-overflow", "SPXROVFL", image.Config{Width: math.MaxInt, Height: 2})

	for _, tc := range []struct {
		name         string
		magic        string
		wantTooLarge bool
	}{
		{"zero width", "SPXRZERO", false},
		{"negative height", "SPXRNEG", false},
		{"overflowing pixel count", "SPXROVFL", true},
	} {
		path := writeTemp(t, tc.magic+".fake", []byte(tc.magic+"payload"))
		img, _, err := Decode(path, 0)
		if err == nil {
			t.Errorf("%s: expected error", tc.name)
			continue
		}
		if img != nil {
			t.Errorf("%s: got non-nil image on error", tc.name)
		}
		if errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: error %v unexpectedly wraps ErrUnsupported", tc.name, err)
		}
		if got := errors.Is(err, ErrTooLarge); got != tc.wantTooLarge {
			t.Errorf("%s: errors.Is(err, ErrTooLarge) = %v, want %v (err=%v)", tc.name, got, tc.wantTooLarge, err)
		}
	}
}

func TestDecodeErrors(t *testing.T) {
	// Unknown format.
	unknown := writeTemp(t, "note.txt", []byte("this is not an image"))
	if img, _, err := Decode(unknown, 0); err == nil || img != nil || !errors.Is(err, ErrUnsupported) {
		t.Errorf("unknown format: img=%v err=%v, want ErrUnsupported", img, err)
	}

	// Zero-byte file.
	empty := writeTemp(t, "empty.png", nil)
	if img, _, err := Decode(empty, 0); err == nil || img != nil || !errors.Is(err, ErrUnsupported) {
		t.Errorf("empty file: img=%v err=%v, want ErrUnsupported", img, err)
	}

	// Missing file.
	if _, _, err := Decode(filepath.Join(t.TempDir(), "missing.jpg"), 0); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: err=%v, want os.ErrNotExist", err)
	}

	// Directory.
	if _, _, err := Decode(t.TempDir(), 0); err == nil {
		t.Error("directory path: expected error")
	}

	// Corrupt JPEG header (valid magic, broken header).
	corruptHeader := append([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10}, []byte("JFIF\x00")...)
	if img, _, err := Decode(writeTemp(t, "corrupt-header.jpg", corruptHeader), 0); err == nil || img != nil {
		t.Errorf("corrupt JPEG header: img=%v err=%v, want error", img, err)
	}

	// JPEG with a valid header but truncated scan data: DecodeConfig should
	// succeed and image.Decode should fail with a wrapped decoder error.
	jpg := encodeJPEG(t, gridNRGBA(64, 64), 90)
	truncJPG := jpg[:len(jpg)/2]
	if _, _, err := Decode(writeTemp(t, "corrupt-data.jpg", truncJPG), 0); err == nil || errors.Is(err, ErrUnsupported) || errors.Is(err, ErrTooLarge) {
		t.Errorf("truncated JPEG data: err=%v, want wrapped decoder error", err)
	}

	// PNG with a valid IHDR but truncated IDAT data.
	pngData := encodePNG(t, gridNRGBA(32, 32))
	truncPNG := pngData[:len(pngData)-20]
	if _, _, err := Decode(writeTemp(t, "corrupt-data.png", truncPNG), 0); err == nil || errors.Is(err, ErrUnsupported) || errors.Is(err, ErrTooLarge) {
		t.Errorf("truncated PNG data: err=%v, want wrapped decoder error", err)
	}

	// Truncated WebP.
	webp := tinyWebPBytes(t)
	for _, data := range [][]byte{
		webp[:len(webp)-5],
		append(append([]byte{}, webp[:20]...), 0, 0, 0, 0),
	} {
		if _, _, err := Decode(writeTemp(t, "corrupt.webp", data), 0); err == nil {
			t.Errorf("truncated WebP: expected error")
		}
	}
}

func TestHasTransparency(t *testing.T) {
	if HasTransparency(nil) {
		t.Error("nil image reported transparent")
	}
	if HasTransparency(image.NewNRGBA(image.Rect(0, 0, 0, 0))) {
		t.Error("empty image reported transparent")
	}
	if HasTransparency(gridNRGBA(4, 3)) {
		t.Error("opaque image reported transparent")
	}

	semi := gridNRGBA(4, 3)
	semi.SetNRGBA(2, 1, color.NRGBA{R: 10, G: 20, B: 30, A: 254})
	if !HasTransparency(semi) {
		t.Error("image with alpha 254 not reported transparent")
	}

	clear := gridNRGBA(4, 3)
	clear.SetNRGBA(0, 2, color.NRGBA{A: 0})
	if !HasTransparency(clear) {
		t.Error("image with alpha 0 not reported transparent")
	}

	// Subimage should only inspect its own bounds.
	full := image.NewNRGBA(image.Rect(0, 0, 5, 5))
	for i := range full.Pix {
		full.Pix[i] = 0xff
	}
	full.SetNRGBA(0, 0, color.NRGBA{A: 100})
	opaqueCenter := full.SubImage(image.Rect(1, 1, 4, 4)).(*image.NRGBA)
	if HasTransparency(opaqueCenter) {
		t.Error("opaque subimage reported transparent due to pixels outside bounds")
	}
	if !HasTransparency(full) {
		t.Error("full image with transparent corner not reported transparent")
	}
}
