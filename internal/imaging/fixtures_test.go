package imaging

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

// tinyWebP is a 3x2 lossless WebP image with these exact pixels:
//
//	(255,0,0)   (0,255,0)   (0,0,255)
//	(255,255,0) (255,0,255) (0,255,255)
const tinyWebPHex = "5249464630000000574542505650384c240000002f024000002f201048da1f7a8df9171014f93fdafc071f44028340800cf1e24844ff2316"

func mustDecodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("decode hex: %v", err)
	}
	return b
}

func tinyWebPBytes(t *testing.T) []byte {
	t.Helper()
	return mustDecodeHex(t, tinyWebPHex)
}

var tinyWebPPixels = [2][3]color.NRGBA{
	{
		{R: 255, A: 255},
		{G: 255, A: 255},
		{B: 255, A: 255},
	},
	{
		{R: 255, G: 255, A: 255},
		{R: 255, B: 255, A: 255},
		{G: 255, B: 255, A: 255},
	},
}

// writeTemp writes data to a new temporary file and returns its path.
func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeGIF(t *testing.T, img *image.Paletted) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatalf("gif.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeBMP(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, img); err != nil {
		t.Fatalf("bmp.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeTIFF(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := tiff.Encode(&buf, img, nil); err != nil {
		t.Fatalf("tiff.Encode: %v", err)
	}
	return buf.Bytes()
}

func gridNRGBA(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, gridColor(x, y))
		}
	}
	return img
}

func gridColor(x, y int) color.NRGBA {
	return color.NRGBA{
		R: uint8(x*40 + 10),
		G: uint8(y*50 + 20),
		B: uint8((x+y)*30 + 5),
		A: 0xff,
	}
}

// opaquePaletted returns a 4x3 paletted image with distinct colors.
func opaquePaletted(w, h int) *image.Paletted {
	pal := color.Palette{
		color.NRGBA{R: 255, A: 255},
		color.NRGBA{G: 255, A: 255},
		color.NRGBA{B: 255, A: 255},
		color.NRGBA{R: 255, G: 255, A: 255},
		color.NRGBA{R: 255, B: 255, A: 255},
		color.NRGBA{G: 255, B: 255, A: 255},
	}
	img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetColorIndex(x, y, uint8((y*w+x)%len(pal)))
		}
	}
	return img
}

// tiffEntry is a single IFD0 entry used by the TIFF fixture builders.
type tiffEntry struct {
	tag   uint16
	typ   uint16
	count uint32
	value uint32
}

func tiffDTShort() uint16 { return 3 }
func tiffDTLong() uint16  { return 4 }

// buildTIFF assembles a little- or big-endian uncompressed RGB TIFF containing
// gridColor pixels plus an IFD0 Orientation entry.
func buildTIFF(w, h int, orientation int, bo binary.ByteOrder) []byte {
	const headerLen = 8
	entries := []tiffEntry{
		{tag: 256, typ: tiffDTLong(), count: 1, value: uint32(w)},            // ImageWidth
		{tag: 257, typ: tiffDTLong(), count: 1, value: uint32(h)},            // ImageLength
		{tag: 258, typ: tiffDTShort(), count: 3, value: 0},                   // BitsPerSample (patched)
		{tag: 259, typ: tiffDTShort(), count: 1, value: 1},                   // Compression=none
		{tag: 262, typ: tiffDTShort(), count: 1, value: 2},                   // Photometric=RGB
		{tag: 273, typ: tiffDTLong(), count: 1, value: 0},                    // StripOffsets (patched)
		{tag: 274, typ: tiffDTShort(), count: 1, value: uint32(orientation)}, // Orientation
		{tag: 277, typ: tiffDTShort(), count: 1, value: 3},                   // SamplesPerPixel
		{tag: 278, typ: tiffDTLong(), count: 1, value: uint32(h)},            // RowsPerStrip
		{tag: 279, typ: tiffDTLong(), count: 1, value: uint32(w * h * 3)},    // StripByteCounts
		{tag: 284, typ: tiffDTShort(), count: 1, value: 1},                   // PlanarConfiguration
	}
	ifdLen := 2 + len(entries)*12 + 4
	bitsOff := headerLen + ifdLen
	pixelOff := bitsOff + 6
	if pixelOff%2 == 1 {
		pixelOff++
	}
	for i := range entries {
		switch entries[i].tag {
		case 258:
			entries[i].value = uint32(bitsOff)
		case 273:
			entries[i].value = uint32(pixelOff)
		}
	}

	buf := make([]byte, pixelOff+w*h*3)
	if bo == binary.LittleEndian {
		copy(buf[0:2], "II")
	} else {
		copy(buf[0:2], "MM")
	}
	bo.PutUint16(buf[2:4], 42)
	bo.PutUint32(buf[4:8], headerLen)
	off := headerLen
	bo.PutUint16(buf[off:off+2], uint16(len(entries)))
	off += 2
	for _, e := range entries {
		bo.PutUint16(buf[off:off+2], e.tag)
		bo.PutUint16(buf[off+2:off+4], e.typ)
		bo.PutUint32(buf[off+4:off+8], e.count)
		if e.typ == tiffDTShort() && e.count == 1 {
			bo.PutUint16(buf[off+8:off+10], uint16(e.value))
		} else {
			bo.PutUint32(buf[off+8:off+12], e.value)
		}
		off += 12
	}
	bo.PutUint32(buf[off:off+4], 0) // no next IFD

	bo.PutUint16(buf[bitsOff:bitsOff+2], 8)
	bo.PutUint16(buf[bitsOff+2:bitsOff+4], 8)
	bo.PutUint16(buf[bitsOff+4:bitsOff+6], 8)

	p := pixelOff
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := gridColor(x, y)
			buf[p], buf[p+1], buf[p+2] = c.R, c.G, c.B
			p += 3
		}
	}
	return buf
}

// buildExifTIFF returns a minimal TIFF stream (for a JPEG APP1 or WebP EXIF
// payload) whose IFD0 contains a few metadata entries and the requested
// Orientation value, encoded in the given byte order.
func buildExifTIFF(orientation int, bo binary.ByteOrder) []byte {
	entries := []tiffEntry{
		{tag: 0x0100, typ: tiffDTLong(), count: 1, value: 640},  // ImageWidth
		{tag: 0x010f, typ: tiffDTLong(), count: 1, value: 1234}, // Make (fake type, skipped)
		{tag: 0x0112, typ: tiffDTShort(), count: 1, value: 0},   // Orientation (patched)
		{tag: 0x0131, typ: tiffDTLong(), count: 1, value: 5678}, // Software (skipped)
		{tag: 0x011a, typ: 5, count: 1, value: 72},              // XResolution (type RATIONAL, skipped)
	}
	for i := range entries {
		if entries[i].tag == 0x0112 {
			entries[i].value = uint32(orientation)
		}
	}
	size := 8 + 2 + len(entries)*12 + 4
	buf := make([]byte, size)
	if bo == binary.LittleEndian {
		copy(buf[0:2], "II")
	} else {
		copy(buf[0:2], "MM")
	}
	bo.PutUint16(buf[2:4], 42)
	bo.PutUint32(buf[4:8], 8)
	off := 8
	bo.PutUint16(buf[off:off+2], uint16(len(entries)))
	off += 2
	for _, e := range entries {
		bo.PutUint16(buf[off:off+2], e.tag)
		bo.PutUint16(buf[off+2:off+4], e.typ)
		bo.PutUint32(buf[off+4:off+8], e.count)
		if e.typ == tiffTypeShort && e.count == 1 {
			bo.PutUint16(buf[off+8:off+10], uint16(e.value))
		} else {
			bo.PutUint32(buf[off+8:off+12], e.value)
		}
		off += 12
	}
	bo.PutUint32(buf[off:off+4], 0)
	return buf
}

// buildTIFFWithEntries builds a TIFF stream with an arbitrary IFD0 entry list.
func buildTIFFWithEntries(bo binary.ByteOrder, entries []tiffEntry) []byte {
	size := 8 + 2 + len(entries)*12 + 4
	buf := make([]byte, size)
	if bo == binary.LittleEndian {
		copy(buf[0:2], "II")
	} else {
		copy(buf[0:2], "MM")
	}
	bo.PutUint16(buf[2:4], 42)
	bo.PutUint32(buf[4:8], 8)
	off := 8
	bo.PutUint16(buf[off:off+2], uint16(len(entries)))
	off += 2
	for _, e := range entries {
		bo.PutUint16(buf[off:off+2], e.tag)
		bo.PutUint16(buf[off+2:off+4], e.typ)
		bo.PutUint32(buf[off+4:off+8], e.count)
		if e.typ == tiffTypeShort && e.count == 1 {
			bo.PutUint16(buf[off+8:off+10], uint16(e.value))
		} else {
			bo.PutUint32(buf[off+8:off+12], e.value)
		}
		off += 12
	}
	bo.PutUint32(buf[off:off+4], 0)
	return buf
}

// insertJPEGSegment inserts a marker segment immediately after the JPEG SOI.
func insertJPEGSegment(t *testing.T, jpg []byte, marker byte, payload []byte) []byte {
	t.Helper()
	if len(jpg) < 2 || jpg[0] != 0xff || jpg[1] != 0xd8 {
		t.Fatal("not a JPEG")
	}
	if len(payload)+2 > 0xffff {
		t.Fatal("JPEG segment payload too long")
	}
	out := make([]byte, 0, len(jpg)+4+len(payload))
	out = append(out, jpg[0], jpg[1], 0xff, marker)
	out = binary.BigEndian.AppendUint16(out, uint16(len(payload)+2))
	out = append(out, payload...)
	out = append(out, jpg[2:]...)
	return out
}

// injectJPEGEXIF inserts an APP1 Exif segment containing the given TIFF stream.
func injectJPEGEXIF(t *testing.T, jpg, tiffStream []byte) []byte {
	t.Helper()
	payload := append(append([]byte{}, exifPrefix...), tiffStream...)
	return insertJPEGSegment(t, jpg, 0xe1, payload)
}

type riffChunk struct {
	fourCC  string
	payload []byte
}

func appendRIFFChunk(dst []byte, fourCC string, payload []byte) []byte {
	dst = append(dst, fourCC...)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(payload)))
	dst = append(dst, payload...)
	if len(payload)%2 == 1 {
		dst = append(dst, 0)
	}
	return dst
}

// buildWebPWithEXIF wraps an existing WebP file and adds a VP8X header chunk
// and an EXIF chunk. If withExifPrefix is true the EXIF payload is prefixed
// with "Exif\0\0"; otherwise it is a raw TIFF stream. If trailing is non-nil,
// it is appended as a final chunk to exercise RIFF padding handling.
func buildWebPWithEXIF(t *testing.T, base []byte, w, h int, exifTIFF []byte, withExifPrefix bool, trailing []byte) []byte {
	t.Helper()
	if len(base) < 12 || string(base[0:4]) != "RIFF" || string(base[8:12]) != "WEBP" {
		t.Fatal("invalid base WebP")
	}
	var chunks []riffChunk
	pos := 12
	for pos+8 <= len(base) {
		fcc := string(base[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(base[pos+4 : pos+8]))
		start := pos + 8
		if start+size > len(base) {
			t.Fatal("truncated base WebP chunk")
		}
		payload := append([]byte{}, base[start:start+size]...)
		chunks = append(chunks, riffChunk{fourCC: fcc, payload: payload})
		pos = start + size
		if size%2 == 1 && pos < len(base) {
			pos++
		}
	}

	// VP8X: flags (EXIF bit = 0x08), 3 reserved bytes, canvas width-1 and
	// height-1 as 24-bit little-endian values.
	vp8x := make([]byte, 10)
	vp8x[0] = 0x08
	wm1 := uint32(w - 1)
	hm1 := uint32(h - 1)
	vp8x[4], vp8x[5], vp8x[6] = byte(wm1), byte(wm1>>8), byte(wm1>>16)
	vp8x[7], vp8x[8], vp8x[9] = byte(hm1), byte(hm1>>8), byte(hm1>>16)

	var body []byte
	body = appendRIFFChunk(body, "VP8X", vp8x)
	for _, c := range chunks {
		body = appendRIFFChunk(body, c.fourCC, c.payload)
	}
	exif := append([]byte{}, exifTIFF...)
	if withExifPrefix {
		exif = append(append([]byte{}, exifPrefix...), exif...)
	}
	body = appendRIFFChunk(body, "EXIF", exif)
	if trailing != nil {
		body = appendRIFFChunk(body, "XMP ", trailing)
	}

	out := make([]byte, 0, 12+len(body))
	out = append(out, "RIFF"...)
	out = binary.LittleEndian.AppendUint32(out, uint32(4+len(body)))
	out = append(out, "WEBP"...)
	out = append(out, body...)
	return out
}
