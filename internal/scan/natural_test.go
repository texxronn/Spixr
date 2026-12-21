package scan

import "testing"

func TestNaturalCompareCases(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want int
	}{
		{"natural number order", "img2.jpg", "img10.jpg", -1},
		{"natural number order reversed", "img10.jpg", "img2.jpg", 1},
		{"leading zero tie-break fewer first", "img2.jpg", "img02.jpg", -1},
		{"leading zero tie-break more later", "img02.jpg", "img2.jpg", 1},
		{"case tie-break raw bytes", "IMG2.jpg", "img2.jpg", -1},
		{"case tie-break raw bytes reversed", "img2.jpg", "IMG2.jpg", 1},
		{"case-insensitive numeric primary", "IMG2.jpg", "img10.jpg", -1},
		{"case-insensitive numeric primary reversed", "img10.jpg", "IMG2.jpg", 1},
		{"case-insensitive numeric with zeros", "IMG2.jpg", "img02.jpg", -1},
		{"numeric filenames", "2.jpg", "10.jpg", -1},
		{"numeric strings", "10", "2", 1},
		{"zero vs one", "0", "1", -1},
		{"zero padding 01 vs 1", "01", "1", 1},
		{"zero padding 001 vs 01", "001", "01", 1},
		{"only zeros lengths", "00", "0", 1},
		{"huge digit run lower", "img9999999999999999999999999999.jpg", "img10000000000000000000000000000.jpg", -1},
		{"huge digit run higher", "img10000000000000000000000000000.jpg", "img9999999999999999999999999999.jpg", 1},
		{"huge digit run with zeros", "img0000000000000000000000000002.jpg", "img0000000000000000000000000010.jpg", -1},
		{"alpha before digits on mismatch", "a2", "b1", -1},
		{"digits before letters", "2", "a", -1},
		{"prefix shorter first", "file", "file2", -1},
		{"prefix shorter first reversed", "file2", "file", 1},
		{"same natural key different suffix", "img2a", "img2b", -1},
		{"same natural key different ext", "img2.jpg", "img2.png", -1},
		{"alpha case primary", "a", "B", -1},
		{"raw tie-break uppercase first", "A", "a", -1},
		{"raw tie-break lowercase later", "a", "A", 1},
		{"equal", "img2.jpg", "img2.jpg", 0},
		{"equal empty", "", "", 0},
		{"empty before text", "", "a", -1},
		{"empty before number", "", "0", -1},
		{"trailing digits", "a1b02", "a1b2", 1},
		{"different run boundaries", "a1b2", "a1b10", -1},
		{"non-digit separators", "photo-2.jpg", "photo-10.jpg", -1},
		{"multiple digit runs", "2x10", "2x2", 1},
		{"unicode case fold", "Ä", "ä", -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := naturalCompare(tc.a, tc.b); got != tc.want {
				t.Fatalf("naturalCompare(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
			if got := naturalCompare(tc.b, tc.a); got != -tc.want {
				t.Fatalf("naturalCompare(%q, %q) = %d, want %d", tc.b, tc.a, got, -tc.want)
			}
		})
	}
}

func TestNaturalCompareTotalOrder(t *testing.T) {
	samples := []string{
		"", "0", "00", "000", "1", "01", "001", "2", "02", "10", "010",
		"img", "IMG", "img0", "img1", "img01", "img2", "img02", "img002",
		"img10", "img010", "img2.jpg", "IMG2.jpg", "img02.jpg", "img10.jpg",
		"a", "A", "b", "B", ".hidden", "-dash", "_under",
		"file99999999999999999999999", "file100000000000000000000000",
		"x/2", "x/10", "x/y", "ä", "Ä", "z",
	}

	// Antisymmetry and equality only for identical strings.
	for _, a := range samples {
		for _, b := range samples {
			ab := naturalCompare(a, b)
			ba := naturalCompare(b, a)
			if ab != -ba {
				t.Fatalf("antisymmetry violated: cmp(%q,%q)=%d, cmp(%q,%q)=%d", a, b, ab, b, a, ba)
			}
			if (ab == 0) != (a == b) {
				t.Fatalf("cmp(%q,%q)=%d, but equality expected only for identical strings", a, b, ab)
			}
		}
	}

	// Transitivity.
	for _, a := range samples {
		for _, b := range samples {
			if naturalCompare(a, b) >= 0 {
				continue
			}
			for _, c := range samples {
				if naturalCompare(b, c) < 0 && naturalCompare(a, c) >= 0 {
					t.Fatalf("transitivity violated: %q < %q < %q but cmp(%q,%q)=%d",
						a, b, c, a, c, naturalCompare(a, c))
				}
			}
		}
	}
}
