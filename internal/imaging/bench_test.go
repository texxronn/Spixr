package imaging

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkDecodeJPEG12MP(b *testing.B) {
	const w, h = 4000, 3000
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := src.Pix[y*src.Stride:]
		for x := 0; x < w; x++ {
			row[x*4] = uint8(x)
			row[x*4+1] = uint8(y)
			row[x*4+2] = uint8(x + y)
			row[x*4+3] = 0xff
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 80}); err != nil {
		b.Fatalf("jpeg.Encode: %v", err)
	}
	dir := b.TempDir()
	plainPath := filepath.Join(dir, "plain.jpg")
	if err := os.WriteFile(plainPath, buf.Bytes(), 0o644); err != nil {
		b.Fatal(err)
	}

	// Orientation 6 JPEG to exercise the fused conversion + rotation path.
	app1Payload := append(append([]byte{}, exifPrefix...), buildExifTIFF(6, binary.LittleEndian)...)
	oriented := make([]byte, 0, len(buf.Bytes())+4+len(app1Payload))
	oriented = append(oriented, 0xff, 0xd8, 0xff, 0xe1)
	oriented = binary.BigEndian.AppendUint16(oriented, uint16(len(app1Payload)+2))
	oriented = append(oriented, app1Payload...)
	oriented = append(oriented, buf.Bytes()[2:]...)
	orientedPath := filepath.Join(dir, "oriented.jpg")
	if err := os.WriteFile(orientedPath, oriented, 0o644); err != nil {
		b.Fatal(err)
	}

	b.Run("Plain", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			img, info, err := Decode(plainPath, 0)
			if err != nil {
				b.Fatal(err)
			}
			if img.Rect.Dx() != w || img.Rect.Dy() != h || info.Orientation != 1 {
				b.Fatalf("unexpected result %v %+v", img.Rect, info)
			}
		}
	})
	b.Run("Orientation6", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			img, info, err := Decode(orientedPath, 0)
			if err != nil {
				b.Fatal(err)
			}
			if img.Rect.Dx() != h || img.Rect.Dy() != w || info.Orientation != 6 {
				b.Fatalf("unexpected result %v %+v", img.Rect, info)
			}
		}
	})
}
