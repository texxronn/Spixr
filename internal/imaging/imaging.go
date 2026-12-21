// Package imaging provides read-only image decoding, EXIF auto-orientation,
// preview scaling, and transparency detection for Spixr.
//
// Supported base formats are JPEG, PNG, GIF (first frame only), WebP, BMP, and
// TIFF. These formats are registered with the standard image package when this
// package is imported. Decoded images and previews are represented as tightly
// packed *image.NRGBA values with bounds starting at (0, 0).
//
// No function in this package ever writes to, modifies, or replaces an input
// image file.
package imaging

import (
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"

	// Register the standard and extended base-format decoders.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

var (
	// ErrTooLarge is returned (wrapped) when an image exceeds the configured
	// pixel limit or has dimensions too large to represent safely.
	ErrTooLarge = errors.New("image exceeds maximum pixel limit")

	// ErrUnsupported is returned (wrapped) when the input is not in one of the
	// registered image formats.
	ErrUnsupported = errors.New("unsupported image format")
)

// Info describes a decoded image.
type Info struct {
	Format      string // image.DecodeConfig format name: "jpeg", "png", "gif", "webp", "bmp", "tiff"
	Width       int    // oriented display width
	Height      int    // oriented display height
	RawWidth    int    // dimensions before EXIF orientation
	RawHeight   int
	Orientation int // EXIF orientation applied, 1..8
}

const pixelsPerMegapixel = 1_000_000

// Decode opens path, checks its dimensions before decoding via
// image.DecodeConfig, decodes the image, applies EXIF orientation, and returns
// a newly allocated *image.NRGBA together with Info.
//
// maxMegapixels is the maximum allowed pixel count in megapixels (1,000,000
// pixels each); values <= 0 mean unlimited. Images whose dimensions exceed
// the limit are rejected before decoding with an error wrapping ErrTooLarge.
// Unknown formats are rejected with an error wrapping ErrUnsupported.
//
// For GIF input only the first frame is decoded. The returned image never
// shares storage with a source file; the file is opened read-only and is never
// modified.
func Decode(path string, maxMegapixels int) (*image.NRGBA, Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, Info{}, fmt.Errorf("imaging: open %q: %w", path, err)
	}
	defer f.Close()

	size := int64(-1)
	if st, err := f.Stat(); err == nil && !st.IsDir() {
		size = st.Size()
	}

	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil, Info{}, fmt.Errorf("%w: %s", ErrUnsupported, path)
		}
		return nil, Info{}, fmt.Errorf("imaging: read image header %q: %w", path, err)
	}

	orientation := 1
	if size >= 0 && formatHasEXIF(format) {
		orientation = orientationFromReaderAt(f, size)
	}

	info := Info{
		Format:      format,
		RawWidth:    cfg.Width,
		RawHeight:   cfg.Height,
		Orientation: orientation,
	}
	info.Width, info.Height = orientedSize(cfg.Width, cfg.Height, orientation)

	if err := validateDimensions(cfg.Width, cfg.Height, maxMegapixels); err != nil {
		return nil, info, fmt.Errorf("imaging: %q: %w", path, err)
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, info, fmt.Errorf("imaging: rewind %q: %w", path, err)
	}

	img, _, err := image.Decode(f)
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil, info, fmt.Errorf("%w: %s", ErrUnsupported, path)
		}
		return nil, info, fmt.Errorf("imaging: decode %q: %w", path, err)
	}

	bounds := img.Bounds()
	rawW, rawH := bounds.Dx(), bounds.Dy()
	if rawW <= 0 || rawH <= 0 {
		return nil, info, fmt.Errorf("imaging: %q: decoded image has invalid dimensions %dx%d", path, rawW, rawH)
	}
	// Re-check the actually decoded bounds: decoders normally agree with
	// DecodeConfig, but malformed files must not slip past the limit or cause
	// arithmetic overflow in the NRGBA allocation.
	if err := validateDimensions(rawW, rawH, maxMegapixels); err != nil {
		info.RawWidth, info.RawHeight = rawW, rawH
		info.Width, info.Height = orientedSize(rawW, rawH, orientation)
		return nil, info, fmt.Errorf("imaging: %q: %w", path, err)
	}

	info.RawWidth, info.RawHeight = rawW, rawH
	info.Width, info.Height = orientedSize(rawW, rawH, orientation)

	out := ApplyOrientation(img, orientation)
	return out, info, nil
}

// HasTransparency reports whether any pixel in img has alpha less than 255.
// A nil or empty image is reported as opaque.
func HasTransparency(img *image.NRGBA) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return false
	}
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for i := 3; i < len(row); i += 4 {
			if row[i] != 0xff {
				return true
			}
		}
	}
	return false
}

// formatHasEXIF reports whether format can carry EXIF orientation metadata
// that this package knows how to read.
func formatHasEXIF(format string) bool {
	switch format {
	case "jpeg", "tiff", "webp":
		return true
	default:
		return false
	}
}

// orientedSize returns the display dimensions of a w x h image after applying
// EXIF orientation o. Orientations 5..8 swap width and height.
func orientedSize(w, h, o int) (int, int) {
	if o >= 5 && o <= 8 {
		return h, w
	}
	return w, h
}

// validateDimensions checks that width and height are positive, that the pixel
// count and NRGBA allocation size cannot overflow, and that the pixel count
// does not exceed maxMegapixels when it is positive. Limit violations wrap
// ErrTooLarge.
func validateDimensions(w, h, maxMegapixels int) error {
	if w <= 0 || h <= 0 {
		return fmt.Errorf("invalid image dimensions %dx%d", w, h)
	}
	wi, hi := int64(w), int64(h)
	if wi > math.MaxInt64/hi {
		return fmt.Errorf("%w: dimensions %dx%d overflow pixel count", ErrTooLarge, w, h)
	}
	pixels := wi * hi
	// NRGBA uses four bytes per pixel; keep both the pixel count and the byte
	// count within int so image.NewNRGBA cannot overflow.
	if pixels > int64(math.MaxInt)/4 {
		return fmt.Errorf("%w: dimensions %dx%d are too large to allocate", ErrTooLarge, w, h)
	}
	if maxMegapixels > 0 && int64(maxMegapixels) <= math.MaxInt64/pixelsPerMegapixel {
		limit := int64(maxMegapixels) * pixelsPerMegapixel
		if pixels > limit {
			return fmt.Errorf("%w: %dx%d (%d pixels) exceeds %d megapixel limit (%d pixels)",
				ErrTooLarge, w, h, pixels, maxMegapixels, limit)
		}
	}
	return nil
}
