//go:build linux

package scan

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestCompareByCTimeTieBreaks(t *testing.T) {
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := Entry{Name: "z.jpg", Path: "/p/z.jpg", CTime: base.Add(time.Second)}
	older := Entry{Name: "a.jpg", Path: "/p/a.jpg", CTime: base}
	if compareByCTime(newer, older) >= 0 {
		t.Fatalf("newer ctime entry should sort first")
	}
	if compareByCTime(older, newer) <= 0 {
		t.Fatalf("older ctime entry should sort last")
	}

	n2 := Entry{Name: "img2.jpg", Path: "/p/img2.jpg", CTime: base}
	n10 := Entry{Name: "img10.jpg", Path: "/p/img10.jpg", CTime: base}
	if compareByCTime(n2, n10) >= 0 {
		t.Fatalf("equal ctimes should tie-break by natural name")
	}

	p1 := Entry{Name: "img.jpg", Path: "/p/a/img.jpg", CTime: base}
	p2 := Entry{Name: "img.jpg", Path: "/p/b/img.jpg", CTime: base}
	if compareByCTime(p1, p2) >= 0 {
		t.Fatalf("equal names should tie-break by path")
	}
}

// TestScanCTimeSort verifies that Scan can order files by inode change time
// ("saved" time) independently of modification time. On Linux chmod updates
// ctime without touching mtime, which lets us construct a deterministic
// disagreement between the two orders.
func TestScanCTimeSort(t *testing.T) {
	root := t.TempDir()
	names := []string{"a.jpg", "b.jpg", "c.jpg"}
	for _, name := range names {
		writeTestFile(t, filepath.Join(root, name), "x")
		time.Sleep(10 * time.Millisecond)
	}

	// Give the files mtimes whose newest-first order is a, c, b. Calling
	// Chtimes also bumps ctime, so ctimes are fixed afterwards by chmod.
	mtimes := map[string]time.Time{
		"a.jpg": time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC),
		"c.jpg": time.Date(2025, 2, 1, 12, 0, 0, 0, time.UTC),
		"b.jpg": time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC),
	}
	for name, tm := range mtimes {
		setTestModTime(t, filepath.Join(root, name), tm)
	}

	// Bump ctimes oldest-to-newest as c, a, b so the newest-first ctime order
	// becomes b, a, c.
	for i, name := range []string{"c.jpg", "a.jpg", "b.jpg"} {
		time.Sleep(10 * time.Millisecond)
		mode := os.FileMode(0o644)
		if i%2 == 1 {
			mode = 0o600
		}
		if err := os.Chmod(filepath.Join(root, name), mode); err != nil {
			t.Fatalf("chmod %s: %v", name, err)
		}
	}

	modified, err := Scan(root, Options{Sort: "modified"})
	if err != nil {
		t.Fatalf("Scan(modified): %v", err)
	}
	if got, want := entryNames(modified), []string{"a.jpg", "c.jpg", "b.jpg"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("modified order = %v, want %v", got, want)
	}

	saved, err := Scan(root, Options{Sort: "ctime"})
	if err != nil {
		t.Fatalf("Scan(ctime): %v", err)
	}
	if got, want := entryNames(saved), []string{"b.jpg", "a.jpg", "c.jpg"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ctime order = %v, want %v", got, want)
	}

	oldest, err := Scan(root, Options{Sort: "ctime-oldest"})
	if err != nil {
		t.Fatalf("Scan(ctime-oldest): %v", err)
	}
	if got, want := entryNames(oldest), []string{"c.jpg", "a.jpg", "b.jpg"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ctime-oldest order = %v, want %v", got, want)
	}
	for _, e := range saved {
		if e.CTime.IsZero() {
			t.Errorf("%s: CTime was not populated", e.Name)
		}
		// mtime must remain the value set above and differ from ctime.
		if !e.ModTime.Equal(mtimes[e.Name]) {
			t.Errorf("%s: ModTime = %v, want %v", e.Name, e.ModTime, mtimes[e.Name])
		}
		if e.CTime.Equal(e.ModTime) {
			t.Errorf("%s: CTime unexpectedly equals ModTime", e.Name)
		}
	}

	// EntryForFile populates the same change time.
	single, err := EntryForFile(filepath.Join(root, "b.jpg"))
	if err != nil {
		t.Fatalf("EntryForFile: %v", err)
	}
	if single.CTime.IsZero() || !single.CTime.Equal(saved[0].CTime) {
		t.Errorf("EntryForFile CTime = %v, want %v", single.CTime, saved[0].CTime)
	}
}

func TestScanCTimeEqualTieBreak(t *testing.T) {
	// Pure sort check with identical ctimes: natural filename order.
	root := t.TempDir()
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	entries := []Entry{
		{Name: "img10.jpg", Path: filepath.Join(root, "img10.jpg"), CTime: base},
		{Name: "img2.jpg", Path: filepath.Join(root, "img2.jpg"), CTime: base},
		{Name: "img1.jpg", Path: filepath.Join(root, "img1.jpg"), CTime: base},
	}
	sortEntries(entries, "ctime")
	want := []string{"img1.jpg", "img2.jpg", "img10.jpg"}
	if got := entryNames(entries); !reflect.DeepEqual(got, want) {
		t.Fatalf("ctime tie order = %v, want %v", got, want)
	}

	// Oldest-first reverses only the time comparison; ties stay in natural order.
	entries = []Entry{
		{Name: "old10.jpg", Path: filepath.Join(root, "old10.jpg"), CTime: base},
		{Name: "old2.jpg", Path: filepath.Join(root, "old2.jpg"), CTime: base},
		{Name: "new.jpg", Path: filepath.Join(root, "new.jpg"), CTime: base.Add(time.Hour)},
	}
	sortEntries(entries, "ctime-oldest")
	want = []string{"old2.jpg", "old10.jpg", "new.jpg"}
	if got := entryNames(entries); !reflect.DeepEqual(got, want) {
		t.Fatalf("ctime-oldest order = %v, want %v", got, want)
	}
}
