package imaging

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func orientationOfBytes(t *testing.T, name string, data []byte) int {
	t.Helper()
	return Orientation(writeTemp(t, name, data))
}

func TestOrientationJPEGExifAllValuesBothEndian(t *testing.T) {
	baseJPEG := encodeJPEG(t, gridNRGBA(8, 6), 80)
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for o := 1; o <= 8; o++ {
			jpg := injectJPEGEXIF(t, baseJPEG, buildExifTIFF(o, bo))
			path := writeTemp(t, "exif.jpg", jpg)
			before := append([]byte(nil), jpg...)
			if got := Orientation(path); got != o {
				t.Errorf("endian %v orientation %d: got %d", bo, o, got)
			}
			if !bytes.Equal(mustReadFile(t, path), before) {
				t.Errorf("Orientation modified file")
			}
		}
	}
}

func TestOrientationTIFFAllValuesBothEndian(t *testing.T) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for o := 1; o <= 8; o++ {
			data := buildTIFF(4, 3, o, bo)
			if got := orientationOfBytes(t, "exif.tiff", data); got != o {
				t.Errorf("TIFF endian %v orientation %d: got %d", bo, o, got)
			}
		}
	}
}

func TestOrientationTIFFOrientationEntryBeyondChunk(t *testing.T) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		var entries []tiffEntry
		for i := 0; i < 70; i++ {
			entries = append(entries, tiffEntry{tag: 0x9000 + uint16(i), typ: tiffDTLong(), count: 1, value: uint32(i)})
		}
		entries = append(entries, tiffEntry{tag: exifOrientationTag, typ: tiffTypeShort, count: 1, value: 7})
		data := buildTIFFWithEntries(bo, entries)
		if got := orientationOfBytes(t, "chunked.tiff", data); got != 7 {
			t.Errorf("endian %v: got %d, want 7", bo, got)
		}
	}
}

func TestOrientationWebPEXIF(t *testing.T) {
	base := tinyWebPBytes(t)
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for _, withPrefix := range []bool{true, false} {
			for o := 1; o <= 8; o++ {
				exif := buildExifTIFF(o, bo)
				// Odd-sized payloads exercise RIFF padding handling.
				if o%2 == 1 {
					exif = append(exif, 0xaa)
				}
				data := buildWebPWithEXIF(t, base, 3, 2, exif, withPrefix, []byte("trailing"))
				if got := orientationOfBytes(t, "exif.webp", data); got != o {
					t.Errorf("WebP endian %v prefix=%v orientation %d: got %d", bo, withPrefix, o, got)
				}
			}
		}
	}

	// Odd-sized XMP chunk before EXIF must be padded correctly.
	exif := buildExifTIFF(6, binary.LittleEndian)
	var body []byte
	body = appendRIFFChunk(body, "XMP ", []byte{1, 2, 3})
	body = appendRIFFChunk(body, "EXIF", exif)
	webp := []byte("RIFF\x00\x00\x00\x00WEBP")
	binary.LittleEndian.PutUint32(webp[4:8], uint32(4+len(body)))
	webp = append(webp, body...)
	if got := orientationOfBytes(t, "padded.webp", webp); got != 6 {
		t.Errorf("WebP with odd XMP chunk: got %d, want 6", got)
	}

	// WebP without an EXIF chunk is orientation 1.
	if got := orientationOfBytes(t, "plain.webp", base); got != 1 {
		t.Errorf("plain WebP: got %d, want 1", got)
	}
}

func TestOrientationAbsentAndOtherFormats(t *testing.T) {
	plainJPEG := encodeJPEG(t, gridNRGBA(4, 3), 80)
	// A non-Exif APP1 (e.g. XMP) followed by no Exif segment.
	xmp := insertJPEGSegment(t, plainJPEG, 0xe1, []byte("http://ns.adobe.com/xap/1.0/\x00<x/>"))
	cases := []struct {
		name string
		data []byte
	}{
		{"plain.jpg", plainJPEG},
		{"xmp.jpg", xmp},
		{"image.png", encodePNG(t, gridNRGBA(4, 3))},
		{"image.gif", encodeGIF(t, opaquePaletted(4, 3))},
		{"image.bmp", encodeBMP(t, gridNRGBA(4, 3))},
		{"plain.tiff", buildTIFFWithEntries(binary.LittleEndian, []tiffEntry{
			{tag: 256, typ: tiffDTLong(), count: 1, value: 4},
		})},
	}
	for _, tc := range cases {
		if got := orientationOfBytes(t, tc.name, tc.data); got != 1 {
			t.Errorf("%s: got orientation %d, want 1", tc.name, got)
		}
	}
}

func TestOrientationXMPThenExifJPEG(t *testing.T) {
	jpg := encodeJPEG(t, gridNRGBA(8, 6), 80)
	// Insert Exif first, then an XMP segment before it (closest to SOI), so
	// the scanner must skip the XMP APP1 and keep looking.
	jpg = injectJPEGEXIF(t, jpg, buildExifTIFF(8, binary.BigEndian))
	xmpPayload := append([]byte("http://ns.adobe.com/xap/1.0/\x00"), []byte("<x/>")...)
	jpg = insertJPEGSegment(t, jpg, 0xe1, xmpPayload)
	if got := orientationOfBytes(t, "xmp-first.jpg", jpg); got != 8 {
		t.Errorf("JPEG with XMP APP1 before Exif APP1: got %d, want 8", got)
	}
}

func TestOrientationJPEGMarkerHandling(t *testing.T) {
	base := encodeJPEG(t, gridNRGBA(8, 6), 80)
	exif := injectJPEGEXIF(t, base, buildExifTIFF(3, binary.LittleEndian))

	// Insert fill 0xff bytes and standalone markers (TEM, RST0) before Exif.
	// Layout: SOI, TEM (FF 01), RST0 (FF D0), fill FF FF, APP1 ...
	withFill := []byte{0xff, 0xd8, 0xff, 0x01, 0xff, 0xd0, 0xff, 0xff}
	withFill = append(withFill, exif[2:]...)
	if got := orientationOfBytes(t, "fill.jpg", withFill); got != 3 {
		t.Errorf("JPEG with fill/standalone markers: got %d, want 3", got)
	}

	// Exif APP1 after a segment with a payload (COM followed by APP1).
	withCOM := injectJPEGEXIF(t, base, buildExifTIFF(5, binary.LittleEndian))
	withCOM = insertJPEGSegment(t, withCOM, 0xfe, []byte("comment payload"))
	if got := orientationOfBytes(t, "com-first.jpg", withCOM); got != 5 {
		t.Errorf("JPEG with COM before Exif: got %d, want 5", got)
	}

	// A malformed marker stream (no leading 0xff) must return 1.
	badMarker := append([]byte{0xff, 0xd8, 0x00, 0x00}, exif[2:]...)
	if got := orientationOfBytes(t, "badmarker.jpg", badMarker); got != 1 {
		t.Errorf("bad marker: got %d, want 1", got)
	}

	// SOS before Exif stops scanning.
	sos := []byte{0xff, 0xd8, 0xff, 0xda, 0x00, 0x02}
	sos = append(sos, exif[2:]...)
	if got := orientationOfBytes(t, "sos.jpg", sos); got != 1 {
		t.Errorf("SOS before Exif: got %d, want 1", got)
	}

	// EOI before Exif stops scanning.
	eoi := []byte{0xff, 0xd8, 0xff, 0xd9}
	eoi = append(eoi, exif[2:]...)
	if got := orientationOfBytes(t, "eoi.jpg", eoi); got != 1 {
		t.Errorf("EOI before Exif: got %d, want 1", got)
	}

	// Segment length < 2 is invalid.
	shortLen := []byte{0xff, 0xd8, 0xff, 0xe1, 0x00, 0x01}
	if got := orientationOfBytes(t, "shortlen.jpg", shortLen); got != 1 {
		t.Errorf("segment length 1: got %d, want 1", got)
	}

	// APP1 claiming more bytes than the file contains is truncated.
	truncSeg := []byte{0xff, 0xd8, 0xff, 0xe1, 0x00, 0x40, 'E', 'x', 'i', 'f', 0, 0}
	if got := orientationOfBytes(t, "truncseg.jpg", truncSeg); got != 1 {
		t.Errorf("truncated APP1 segment: got %d, want 1", got)
	}

	// Exif APP1 whose payload is truncated mid-TIFF.
	tiff := buildExifTIFF(6, binary.LittleEndian)
	truncTIFF := append(append([]byte{}, exifPrefix...), tiff[:len(tiff)-5]...)
	truncJPEG := insertJPEGSegment(t, base, 0xe1, truncTIFF)
	if got := orientationOfBytes(t, "trunctiff.jpg", truncJPEG); got != 1 {
		t.Errorf("truncated TIFF in APP1: got %d, want 1", got)
	}
}

func TestOrientationMalformedEXIF(t *testing.T) {
	le := binary.LittleEndian
	be := binary.BigEndian

	makeJPEG := func(tiffStream []byte) []byte {
		base := encodeJPEG(t, gridNRGBA(8, 6), 70)
		payload := append(append([]byte{}, exifPrefix...), tiffStream...)
		return insertJPEGSegment(t, base, 0xe1, payload)
	}
	header := func(bo binary.ByteOrder, magic uint16, ifdOff uint32) []byte {
		b := make([]byte, 8)
		if bo == le {
			copy(b[:2], "II")
		} else {
			copy(b[:2], "MM")
		}
		bo.PutUint16(b[2:4], magic)
		bo.PutUint32(b[4:8], ifdOff)
		return b
	}

	cases := []struct {
		name string
		tiff []byte
	}{
		{"empty TIFF", nil},
		{"short header", []byte{'I', 'I', 42, 0, 8}},
		{"bad byte order", []byte{'X', 'X', 42, 0, 8, 0, 0, 0}},
		{"bad magic", header(le, 43, 8)},
		{"ifd offset zero", header(le, 42, 0)},
		{"ifd offset inside header", header(le, 42, 7)},
		{"ifd offset at EOF", header(le, 42, 8)},
		{"ifd offset huge", header(be, 42, 0xffffffff)},
		{"count truncated", header(le, 42, 8)},
		{"count zero", append(header(le, 42, 8), 0, 0, 0, 0)},
		{"entries truncated", append(header(le, 42, 8), 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0)},
		{"huge count small file", append(header(le, 42, 8), 0xff, 0xff, 0, 0)},
		{"orientation value 0", buildTIFFWithEntries(le, []tiffEntry{
			{tag: exifOrientationTag, typ: tiffTypeShort, count: 1, value: 0},
		})},
		{"orientation value 9", buildTIFFWithEntries(le, []tiffEntry{
			{tag: exifOrientationTag, typ: tiffTypeShort, count: 1, value: 9},
		})},
		{"orientation wrong type LONG", buildTIFFWithEntries(le, []tiffEntry{
			{tag: exifOrientationTag, typ: 4, count: 1, value: 6},
		})},
		{"orientation wrong type BYTE", buildTIFFWithEntries(be, []tiffEntry{
			{tag: exifOrientationTag, typ: 1, count: 1, value: 6},
		})},
		{"orientation count 2", buildTIFFWithEntries(le, []tiffEntry{
			{tag: exifOrientationTag, typ: tiffTypeShort, count: 2, value: 6},
		})},
		{"orientation count 0", buildTIFFWithEntries(le, []tiffEntry{
			{tag: exifOrientationTag, typ: tiffTypeShort, count: 0, value: 6},
		})},
	}
	for _, tc := range cases {
		if got := orientationOfBytes(t, "malformed.jpg", makeJPEG(tc.tiff)); got != 1 {
			t.Errorf("%s: got %d, want 1", tc.name, got)
		}
	}

	// Malformed standalone TIFF files.
	for _, tc := range cases {
		if got := orientationOfBytes(t, "malformed.tiff", tc.tiff); got != 1 {
			t.Errorf("standalone %s: got %d, want 1", tc.name, got)
		}
	}
}

func TestOrientationMalformedWebP(t *testing.T) {
	base := tinyWebPBytes(t)
	exif := buildExifTIFF(6, binary.LittleEndian)

	makeRIFF := func(riffSize uint32, body []byte) []byte {
		out := make([]byte, 12)
		copy(out[0:4], "RIFF")
		binary.LittleEndian.PutUint32(out[4:8], riffSize)
		copy(out[8:12], "WEBP")
		return append(out, body...)
	}

	cases := []struct {
		name string
		data []byte
	}{
		{"truncated header", []byte("RIFF")},
		{"bad form", makeRIFF(uint32(4+len(base)-12), []byte("WAVE"))},
		{"riff size too small", makeRIFF(0, base[12:])},
		{"riff size too large", makeRIFF(1<<20, base[12:])},
		{"chunk truncated header", makeRIFF(uint32(4+len([]byte("VP8L\x00\x00"))), []byte("VP8L\x00\x00"))},
		{"chunk size exceeds riff", makeRIFF(4+8, []byte("EXIF\xff\xff\xff\x7f"))},
		{"empty exif chunk", makeRIFF(uint32(4+8), []byte("EXIF\x00\x00\x00\x00"))},
		{"exif only prefix", func() []byte {
			var body []byte
			body = appendRIFFChunk(body, "EXIF", exifPrefix)
			return makeRIFF(uint32(4+len(body)), body)
		}()},
		{"exif truncated tiff", func() []byte {
			var body []byte
			body = appendRIFFChunk(body, "EXIF", exif[:10])
			return makeRIFF(uint32(4+len(body)), body)
		}()},
	}
	for _, tc := range cases {
		if got := orientationOfBytes(t, "bad.webp", tc.data); got != 1 {
			t.Errorf("%s: got %d, want 1", tc.name, got)
		}
	}
	_ = base
}

func TestOrientationUnreadableOrInvalidPaths(t *testing.T) {
	dir := t.TempDir()
	if got := Orientation(dir); got != 1 {
		t.Errorf("directory path: got %d, want 1", got)
	}
	if got := Orientation(filepath.Join(dir, "missing.jpg")); got != 1 {
		t.Errorf("missing path: got %d, want 1", got)
	}
	if got := orientationOfBytes(t, "empty.jpg", nil); got != 1 {
		t.Errorf("empty file: got %d, want 1", got)
	}
	if got := orientationOfBytes(t, "random.bin", []byte("not an image at all, just some bytes")); got != 1 {
		t.Errorf("random bytes: got %d, want 1", got)
	}
	// Truncated real JPEG.
	jpg := encodeJPEG(t, gridNRGBA(32, 24), 80)
	if got := orientationOfBytes(t, "trunc.jpg", jpg[:len(jpg)/2]); got != 1 {
		t.Errorf("truncated JPEG: got %d, want 1", got)
	}
	// Truncated TIFF.
	tif := buildTIFF(4, 3, 6, binary.LittleEndian)
	if got := orientationOfBytes(t, "trunc.tiff", tif[:10]); got != 1 {
		t.Errorf("truncated TIFF: got %d, want 1", got)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}
