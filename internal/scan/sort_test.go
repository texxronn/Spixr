package scan

import (
	"testing"
	"time"
)

func TestCompareByNaturalUsesNameThenPath(t *testing.T) {
	a := Entry{Name: "img2.jpg", Path: "/z/img2.jpg"}
	b := Entry{Name: "img10.jpg", Path: "/a/img10.jpg"}
	if compareByNatural(a, b) >= 0 {
		t.Fatalf("img2 should sort before img10 regardless of directory")
	}

	c := Entry{Name: "same.jpg", Path: "/pics/a/same.jpg"}
	d := Entry{Name: "same.jpg", Path: "/pics/b/same.jpg"}
	if compareByNatural(c, d) >= 0 {
		t.Fatalf("same names should be ordered by full path")
	}
	if compareByNatural(c, c) != 0 {
		t.Fatalf("identical entries should compare equal")
	}

	// Different case, same case-insensitive natural key: raw Name tie-break.
	e := Entry{Name: "Same.jpg", Path: "/pics/z/Same.jpg"}
	f := Entry{Name: "same.jpg", Path: "/pics/a/same.jpg"}
	if compareByNatural(e, f) >= 0 {
		t.Fatalf("raw name tie-break should put uppercase before lowercase")
	}
}

func TestCompareByName(t *testing.T) {
	a := Entry{Name: "B.jpg", Path: "/x/B.jpg"}
	b := Entry{Name: "a.jpg", Path: "/x/a.jpg"}
	if compareByName(a, b) <= 0 {
		t.Fatalf("case-insensitive lexicographic should put a before B")
	}

	c := Entry{Name: "a.jpg", Path: "/x/z/a.jpg"}
	d := Entry{Name: "A.jpg", Path: "/x/a/A.jpg"}
	if compareByName(c, d) <= 0 {
		t.Fatalf("case-insensitive equal names should be ordered by path")
	}
}

func TestCompareByModifiedTieBreaks(t *testing.T) {
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := Entry{Name: "z.jpg", Path: "/p/z.jpg", ModTime: base.Add(time.Second)}
	older := Entry{Name: "a.jpg", Path: "/p/a.jpg", ModTime: base}
	if compareByModified(newer, older) >= 0 {
		t.Fatalf("newer entry should sort first")
	}

	n2 := Entry{Name: "img2.jpg", Path: "/p/img2.jpg", ModTime: base}
	n10 := Entry{Name: "img10.jpg", Path: "/p/img10.jpg", ModTime: base}
	if compareByModified(n2, n10) >= 0 {
		t.Fatalf("equal modtimes should tie-break by natural name")
	}

	p1 := Entry{Name: "img.jpg", Path: "/p/a/img.jpg", ModTime: base}
	p2 := Entry{Name: "img.jpg", Path: "/p/b/img.jpg", ModTime: base}
	if compareByModified(p1, p2) >= 0 {
		t.Fatalf("equal names should tie-break by path")
	}
}

func TestCompareBySizeTieBreaks(t *testing.T) {
	big := Entry{Name: "z.jpg", Path: "/p/z.jpg", Size: 10}
	small := Entry{Name: "a.jpg", Path: "/p/a.jpg", Size: 5}
	if compareBySize(big, small) >= 0 {
		t.Fatalf("larger entry should sort first")
	}

	s2 := Entry{Name: "img2.jpg", Path: "/p/img2.jpg", Size: 5}
	s10 := Entry{Name: "img10.jpg", Path: "/p/img10.jpg", Size: 5}
	if compareBySize(s2, s10) >= 0 {
		t.Fatalf("equal sizes should tie-break by natural name")
	}

	p1 := Entry{Name: "img.jpg", Path: "/p/a/img.jpg", Size: 5}
	p2 := Entry{Name: "img.jpg", Path: "/p/b/img.jpg", Size: 5}
	if compareBySize(p1, p2) >= 0 {
		t.Fatalf("equal names should tie-break by path")
	}
}
