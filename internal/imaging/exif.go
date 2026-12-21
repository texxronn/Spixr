package imaging

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"os"
)

const (
	exifOrientationTag = 0x0112
	tiffTypeShort      = 3
	tiffMagic          = 42

	maxJPEGMarkers   = 512
	maxJPEGFillBytes = 1024
	maxJPEGScanBytes = 8 << 20
	maxWebPChunks    = 4096
)

var exifPrefix = []byte("Exif\x00\x00")

// Orientation returns the EXIF orientation value (1..8) for the file at path.
// It understands JPEG APP1 Exif segments, TIFF IFD0 entries, and WebP EXIF
// chunks (both raw TIFF streams and streams prefixed with "Exif\x00\x00").
// It returns 1 when the orientation is absent, invalid, the format does not
// carry EXIF orientation, or the file cannot be read or parsed. It never
// panics and never modifies the file.
func Orientation(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 1
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil || st.IsDir() || !st.Mode().IsRegular() {
		return 1
	}
	return orientationFromReaderAt(f, st.Size())
}

// orientationFromReaderAt sniffs the image container from r and extracts its
// EXIF orientation. r must expose at least size bytes. It returns 1 on any
// error, unknown format, or missing/invalid orientation.
func orientationFromReaderAt(r io.ReaderAt, size int64) int {
	if size < 8 {
		return 1
	}
	var hdr [12]byte
	n := size
	if n > int64(len(hdr)) {
		n = int64(len(hdr))
	}
	if !readAtFull(r, hdr[:n], 0) {
		return 1
	}

	switch {
	case n >= 4 && hdr[0] == 'I' && hdr[1] == 'I' && hdr[2] == 0x2a && hdr[3] == 0x00,
		n >= 4 && hdr[0] == 'M' && hdr[1] == 'M' && hdr[2] == 0x00 && hdr[3] == 0x2a:
		return parseTIFFOrientationAt(r, 0, size)
	case n >= 3 && hdr[0] == 0xff && hdr[1] == 0xd8 && hdr[2] == 0xff:
		return parseJPEGOrientation(r, size)
	case n >= 12 && string(hdr[0:4]) == "RIFF" && string(hdr[8:12]) == "WEBP":
		return parseWebPOrientation(r, size)
	default:
		return 1
	}
}

// readAtFull reports whether r returned exactly len(b) bytes at off.
func readAtFull(r io.ReaderAt, b []byte, off int64) bool {
	if off < 0 {
		return false
	}
	n, err := r.ReadAt(b, off)
	if n != len(b) {
		return false
	}
	return err == nil || err == io.EOF
}

// parseJPEGOrientation scans JPEG marker segments up to the start of scan and
// parses the first APP1 Exif segment it encounters. Scanning is bounded in
// both marker count and bytes read.
func parseJPEGOrientation(r io.ReaderAt, size int64) int {
	if size < 4 {
		return 1
	}
	var soi [2]byte
	if !readAtFull(r, soi[:], 0) || soi[0] != 0xff || soi[1] != 0xd8 {
		return 1
	}

	pos := int64(2)
	var b [1]byte
	for markers := 0; markers < maxJPEGMarkers && pos < size; markers++ {
		if pos > maxJPEGScanBytes {
			return 1
		}
		if !readAtFull(r, b[:], pos) || b[0] != 0xff {
			return 1
		}
		pos++

		// Skip any 0xff fill bytes and read the marker code.
		var marker byte
		filled := 0
		for {
			if pos >= size || filled > maxJPEGFillBytes {
				return 1
			}
			if !readAtFull(r, b[:], pos) {
				return 1
			}
			pos++
			if b[0] != 0xff {
				marker = b[0]
				break
			}
			filled++
		}

		switch {
		case marker == 0xd9 || marker == 0xda:
			// EOI or SOS: EXIF metadata must precede the scan data.
			return 1
		case marker == 0x01 || (marker >= 0xd0 && marker <= 0xd8):
			// Standalone markers without a length field.
			continue
		}

		if size-pos < 2 {
			return 1
		}
		var lb [2]byte
		if !readAtFull(r, lb[:], pos) {
			return 1
		}
		segLen := int64(binary.BigEndian.Uint16(lb[:]))
		pos += 2
		if segLen < 2 {
			return 1
		}
		payloadLen := segLen - 2
		if payloadLen > size-pos {
			return 1
		}

		if marker == 0xe1 && payloadLen >= int64(len(exifPrefix)) {
			// APP1 segments are at most 65533 payload bytes.
			data := make([]byte, payloadLen)
			if !readAtFull(r, data, pos) {
				return 1
			}
			if bytes.HasPrefix(data, exifPrefix) {
				return parseTIFFOrientationAt(
					bytes.NewReader(data),
					int64(len(exifPrefix)),
					int64(len(data)-len(exifPrefix)),
				)
			}
		}
		pos += payloadLen
	}
	return 1
}

// parseWebPOrientation scans the RIFF chunks of a WebP file for an EXIF chunk
// and parses its TIFF payload.
func parseWebPOrientation(r io.ReaderAt, size int64) int {
	if size < 12 {
		return 1
	}
	var hdr [12]byte
	if !readAtFull(r, hdr[:], 0) {
		return 1
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WEBP" {
		return 1
	}
	riffSize := int64(binary.LittleEndian.Uint32(hdr[4:8]))
	if riffSize < 4 {
		return 1
	}
	end := 8 + riffSize
	if end < 12 || end > size {
		return 1
	}

	var ch [8]byte
	for chunks, pos := 0, int64(12); chunks < maxWebPChunks && pos+8 <= end; chunks++ {
		if !readAtFull(r, ch[:], pos) {
			return 1
		}
		fourCC := string(ch[0:4])
		chunkSize := int64(binary.LittleEndian.Uint32(ch[4:8]))
		dataStart := pos + 8
		if chunkSize > end-dataStart {
			return 1
		}

		if fourCC == "EXIF" {
			if chunkSize == 0 {
				return 1
			}
			base := dataStart
			tiffSize := chunkSize
			var prefix [6]byte
			if chunkSize >= int64(len(prefix)) &&
				readAtFull(r, prefix[:], dataStart) &&
				bytes.Equal(prefix[:], exifPrefix) {
				base += int64(len(prefix))
				tiffSize -= int64(len(prefix))
			}
			return parseTIFFOrientationAt(r, base, tiffSize)
		}

		pos = dataStart + chunkSize
		if chunkSize%2 == 1 && pos < end {
			// RIFF chunks are padded to a two-byte boundary.
			pos++
		}
	}
	return 1
}

// parseTIFFOrientationAt parses IFD0 of a TIFF stream of tiffSize bytes
// starting at base in r and returns tag 0x0112 (Orientation) if it has type
// SHORT, count 1, and a value in 1..8. It returns 1 on any error or absence.
func parseTIFFOrientationAt(r io.ReaderAt, base, tiffSize int64) int {
	if base < 0 || tiffSize < 8 || base > math.MaxInt64-tiffSize {
		return 1
	}

	var hdr [8]byte
	if !readAtFull(r, hdr[:], base) {
		return 1
	}
	var bo binary.ByteOrder
	switch {
	case hdr[0] == 'I' && hdr[1] == 'I':
		bo = binary.LittleEndian
	case hdr[0] == 'M' && hdr[1] == 'M':
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(hdr[2:4]) != tiffMagic {
		return 1
	}

	ifdOff := int64(bo.Uint32(hdr[4:8]))
	if ifdOff < 8 || ifdOff > tiffSize-2 {
		return 1
	}
	var cntBuf [2]byte
	if !readAtFull(r, cntBuf[:], base+ifdOff) {
		return 1
	}
	count := int(bo.Uint16(cntBuf[:]))
	if count == 0 {
		return 1
	}

	const entriesPerChunk = 64
	var buf [entriesPerChunk * 12]byte
	remaining := count
	pos := ifdOff + 2
	for remaining > 0 {
		k := remaining
		if k > entriesPerChunk {
			k = entriesPerChunk
		}
		chunkLen := int64(k * 12)
		if pos > tiffSize-chunkLen {
			return 1
		}
		if !readAtFull(r, buf[:chunkLen], base+pos) {
			return 1
		}
		for i := 0; i < k; i++ {
			e := buf[i*12 : (i+1)*12]
			if bo.Uint16(e[0:2]) != exifOrientationTag {
				continue
			}
			typ := bo.Uint16(e[2:4])
			cnt := bo.Uint32(e[4:8])
			if typ != tiffTypeShort || cnt != 1 {
				return 1
			}
			// A single SHORT is stored inline in the first two bytes of the
			// value/offset field, in the header's byte order.
			v := bo.Uint16(e[8:10])
			if v >= 1 && v <= 8 {
				return int(v)
			}
			return 1
		}
		pos += chunkLen
		remaining -= k
	}
	return 1
}
