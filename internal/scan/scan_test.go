package scan

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func setTestModTime(t *testing.T, path string, tm time.Time) {
	t.Helper()
	if err := os.Chtimes(path, tm, tm); err != nil {
		t.Fatalf("chtimes %s: %v", path, err)
	}
}

func TestExtensionsAndIsImageName(t *testing.T) {
	wantExt := map[string]bool{
		".jpg":  true,
		".jpeg": true,
		".png":  true,
		".webp": true,
		".bmp":  true,
		".tif":  true,
		".tiff": true,
		".gif":  true,
	}
	if !reflect.DeepEqual(Extensions, wantExt) {
		t.Fatalf("Extensions = %v, want %v", Extensions, wantExt)
	}

	tests := []struct {
		name string
		want bool
	}{
		{"a.jpg", true},
		{"a.JPG", true},
		{"a.Jpeg", true},
		{"a.jpeg", true},
		{"a.png", true},
		{"a.PNG", true},
		{"a.webp", true},
		{"a.WEBP", true},
		{"a.bmp", true},
		{"a.tif", true},
		{"a.TIFF", true},
		{"a.gif", true},
		{"a.GiF", true},
		{"dir/a.PNG", true},
		{".hidden.jpg", true},
		{"noext", false},
		{"", false},
		{"a.", false},
		{"a.txt", false},
		{"a.jpg.txt", false},
		{"a.jpe", false},
		{"a.jp", false},
		{"archive.tar.gz", false},
		{"a.jpg ", false},
	}
	for _, tc := range tests {
		if got := IsImageName(tc.name); got != tc.want {
			t.Errorf("IsImageName(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestScanBasicAndHidden(t *testing.T) {
	root := t.TempDir()
	t1 := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	t2 := time.Date(2024, 2, 3, 4, 5, 6, 0, time.UTC)

	top1 := filepath.Join(root, "top1.jpg")
	top2 := filepath.Join(root, "top2.PNG")
	writeTestFile(t, top1, "12345")
	writeTestFile(t, top2, "abc")
	setTestModTime(t, top1, t1)
	setTestModTime(t, top2, t2)
	writeTestFile(t, filepath.Join(root, "notes.txt"), "ignore")
	writeTestFile(t, filepath.Join(root, "sub", "inner.jpg"), "inner")
	writeTestFile(t, filepath.Join(root, "sub", "deep", "deep.gif"), "d")
	writeTestFile(t, filepath.Join(root, ".secret.jpg"), "s")
	writeTestFile(t, filepath.Join(root, ".hiddendir", "inside.jpg"), "h")

	t.Run("non-recursive", func(t *testing.T) {
		got, err := Scan(root, Options{})
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}
		names := entryNames(got)
		want := []string{"top1.jpg", "top2.PNG"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
		for _, e := range got {
			if !filepath.IsAbs(e.Path) || filepath.Clean(e.Path) != e.Path {
				t.Errorf("path %q is not absolute and clean", e.Path)
			}
		}
		if got[0].Path != top1 || got[0].Name != "top1.jpg" || got[0].Size != 5 || !got[0].ModTime.Equal(t1) {
			t.Errorf("top1 entry = %+v", got[0])
		}
		if got[1].Path != top2 || got[1].Size != 3 || !got[1].ModTime.Equal(t2) {
			t.Errorf("top2 entry = %+v", got[1])
		}
	})

	t.Run("recursive", func(t *testing.T) {
		got, err := Scan(root, Options{Recursive: true})
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}
		names := entryNames(got)
		want := []string{"deep.gif", "inner.jpg", "top1.jpg", "top2.PNG"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
		// Ensure nested path is absolute and cleaned.
		for _, e := range got {
			if e.Name == "inner.jpg" && e.Path != filepath.Join(root, "sub", "inner.jpg") {
				t.Errorf("inner path = %q", e.Path)
			}
		}
	})

	t.Run("include hidden non-recursive", func(t *testing.T) {
		got, err := Scan(root, Options{IncludeHidden: true})
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}
		names := entryNames(got)
		want := []string{".secret.jpg", "top1.jpg", "top2.PNG"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
	})

	t.Run("include hidden recursive", func(t *testing.T) {
		got, err := Scan(root, Options{Recursive: true, IncludeHidden: true})
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}
		names := entryNames(got)
		want := []string{".secret.jpg", "deep.gif", "inner.jpg", "inside.jpg", "top1.jpg", "top2.PNG"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
		contains := map[string]bool{}
		for _, e := range got {
			contains[e.Path] = true
		}
		hiddenInside := filepath.Join(root, ".hiddendir", "inside.jpg")
		if !contains[hiddenInside] {
			t.Errorf("hidden directory was not descended; paths = %v", contains)
		}
	})

	t.Run("hidden root is explicit and scanned", func(t *testing.T) {
		parent := t.TempDir()
		hiddenRoot := filepath.Join(parent, ".album")
		pic := filepath.Join(hiddenRoot, "pic.jpg")
		writeTestFile(t, pic, "x")

		got, err := Scan(hiddenRoot, Options{})
		if err != nil {
			t.Fatalf("Scan hidden root: %v", err)
		}
		if names := entryNames(got); !reflect.DeepEqual(names, []string{"pic.jpg"}) {
			t.Fatalf("names = %v, want [pic.jpg]", names)
		}

		got, err = Scan(parent, Options{Recursive: true})
		if err != nil {
			t.Fatalf("Scan parent: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("hidden dir should be skipped from parent, got %v", entryNames(got))
		}
	})
}

func TestScanNaturalSort(t *testing.T) {
	root := t.TempDir()
	names := []string{"img10.jpg", "img2.jpg", "IMG3.jpg", "img02.jpg", "10.jpg", "2.jpg", "a.PNG"}
	for _, name := range names {
		writeTestFile(t, filepath.Join(root, name), "x")
	}

	got, err := Scan(root, Options{Sort: "natural"})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	want := []string{"2.jpg", "10.jpg", "a.PNG", "img2.jpg", "img02.jpg", "IMG3.jpg", "img10.jpg"}
	if got := entryNames(got); !reflect.DeepEqual(got, want) {
		t.Fatalf("natural order = %v, want %v", got, want)
	}

	unknown, err := Scan(root, Options{Sort: "bogus"})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if got := entryNames(unknown); !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown sort order = %v, want natural %v", got, want)
	}
}

func TestScanNameSort(t *testing.T) {
	root := t.TempDir()
	names := []string{"C.jpg", "b2.jpg", "A.jpg", "b.jpg", "B10.jpg", "a.jpg"}
	for _, name := range names {
		writeTestFile(t, filepath.Join(root, name), "x")
	}

	got, err := Scan(root, Options{Sort: "name"})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	// Case-insensitive lexicographic on Name (not natural), then Path.
	want := []string{"A.jpg", "a.jpg", "b.jpg", "B10.jpg", "b2.jpg", "C.jpg"}
	if got := entryNames(got); !reflect.DeepEqual(got, want) {
		t.Fatalf("name order = %v, want %v", got, want)
	}
}

func TestScanModifiedSort(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)
	files := []struct {
		name string
		tm   time.Time
	}{
		{"a.jpg", base.Add(2 * time.Hour)},
		{"t10.jpg", base.Add(time.Hour)},
		{"t2.jpg", base.Add(time.Hour)},
		{"old.jpg", base},
	}
	for _, f := range files {
		p := filepath.Join(root, f.name)
		writeTestFile(t, p, "x")
		setTestModTime(t, p, f.tm)
	}

	got, err := Scan(root, Options{Sort: "modified"})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	want := []string{"a.jpg", "t2.jpg", "t10.jpg", "old.jpg"}
	if names := entryNames(got); !reflect.DeepEqual(names, want) {
		t.Fatalf("modified order = %v, want %v", names, want)
	}
}

func TestScanSizeSort(t *testing.T) {
	root := t.TempDir()
	files := []struct {
		name    string
		content string
	}{
		{"big.jpg", "0123456789"},
		{"mid10.jpg", "12345"},
		{"mid2.jpg", "abcde"},
		{"small.jpg", "x"},
		{"empty.jpg", ""},
	}
	for _, f := range files {
		writeTestFile(t, filepath.Join(root, f.name), f.content)
	}

	got, err := Scan(root, Options{Sort: "size"})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	want := []string{"big.jpg", "mid2.jpg", "mid10.jpg", "small.jpg", "empty.jpg"}
	if names := entryNames(got); !reflect.DeepEqual(names, want) {
		t.Fatalf("size order = %v, want %v", names, want)
	}
}

func TestScanSymlinks(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real.jpg")
	other := filepath.Join(root, "other.txt")
	sub := filepath.Join(root, "sub")
	inside := filepath.Join(sub, "inside.jpg")
	tm := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

	writeTestFile(t, real, "12345")
	setTestModTime(t, real, tm)
	writeTestFile(t, other, "abc")
	writeTestFile(t, inside, "xx")

	links := []struct {
		oldname, newname string
	}{
		{real, filepath.Join(root, "link.jpg")},
		{filepath.Join(root, "missing.jpg"), filepath.Join(root, "broken.jpg")},
		{sub, filepath.Join(root, "dirlink")},
		{sub, filepath.Join(root, "dirlink.jpg")},
		{root, filepath.Join(root, "loop")},
		{real, filepath.Join(root, "link.txt")},
		{other, filepath.Join(root, "to_txt.jpg")},
	}
	for _, l := range links {
		if err := os.Symlink(l.oldname, l.newname); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
	}

	got, err := Scan(root, Options{Recursive: true, Sort: "natural"})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	want := []string{"inside.jpg", "link.jpg", "real.jpg", "to_txt.jpg"}
	if names := entryNames(got); !reflect.DeepEqual(names, want) {
		t.Fatalf("recursive symlink scan names = %v, want %v", names, want)
	}

	byName := map[string]Entry{}
	for _, e := range got {
		byName[e.Name] = e
	}
	linkEntry := byName["link.jpg"]
	if linkEntry.Path != filepath.Join(root, "link.jpg") {
		t.Errorf("link path = %q", linkEntry.Path)
	}
	if linkEntry.Size != 5 || !linkEntry.ModTime.Equal(tm) {
		t.Errorf("link entry should report target size/mtime, got size=%d mtime=%v", linkEntry.Size, linkEntry.ModTime)
	}
	if toTxt := byName["to_txt.jpg"]; toTxt.Size != 3 {
		t.Errorf("to_txt.jpg entry = %+v", toTxt)
	}
	for _, e := range got {
		if e.Name == "inside.jpg" && e.Path != inside {
			t.Errorf("inside path = %q, want %q", e.Path, inside)
		}
		if e.Name == "broken.jpg" || e.Name == "link.txt" || e.Name == "dirlink" || e.Name == "dirlink.jpg" || e.Name == "loop" {
			t.Errorf("unexpected entry %q", e.Name)
		}
	}

	nonRec, err := Scan(root, Options{Sort: "natural"})
	if err != nil {
		t.Fatalf("non-recursive Scan: %v", err)
	}
	wantNonRec := []string{"link.jpg", "real.jpg", "to_txt.jpg"}
	if names := entryNames(nonRec); !reflect.DeepEqual(names, wantNonRec) {
		t.Fatalf("non-recursive symlink scan names = %v, want %v", names, wantNonRec)
	}
}

func TestScanUnreadableSubdirSkipped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits not enforced the same way on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("running as root; permission bits are ignored")
	}

	root := t.TempDir()
	okPic := filepath.Join(root, "ok.jpg")
	locked := filepath.Join(root, "locked")
	writeTestFile(t, okPic, "ok")
	writeTestFile(t, filepath.Join(locked, "secret.jpg"), "secret")

	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatalf("chmod locked: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	got, err := Scan(root, Options{Recursive: true})
	if err != nil {
		t.Fatalf("Scan should skip unreadable subdir, got error: %v", err)
	}
	if names := entryNames(got); !reflect.DeepEqual(names, []string{"ok.jpg"}) {
		t.Fatalf("names = %v, want [ok.jpg]", names)
	}
}

func TestScanUnreadableRootError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits not enforced the same way on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("running as root; permission bits are ignored")
	}

	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "pic.jpg"), "x")
	if err := os.Chmod(root, 0o000); err != nil {
		t.Fatalf("chmod root: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	if _, err := Scan(root, Options{}); err == nil {
		t.Fatal("Scan on unreadable root should fail")
	}
}

func TestScanRootErrorsAndEmpty(t *testing.T) {
	dir := t.TempDir()
	if _, err := Scan(filepath.Join(dir, "does-not-exist"), Options{}); err == nil {
		t.Fatal("Scan on missing root should fail")
	}

	file := filepath.Join(dir, "file.jpg")
	writeTestFile(t, file, "x")
	if _, err := Scan(file, Options{}); err == nil {
		t.Fatal("Scan on a file root should fail")
	}

	if _, err := Scan("", Options{}); err == nil {
		t.Fatal("Scan with empty root should fail")
	}

	empty := t.TempDir()
	got, err := Scan(empty, Options{Recursive: true})
	if err != nil {
		t.Fatalf("Scan empty dir: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Scan empty dir returned %v", entryNames(got))
	}

	t.Run("explicit root symlink to directory", func(t *testing.T) {
		linkRoot := filepath.Join(dir, "rootlink")
		if err := os.Symlink(dir, linkRoot); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
		got, err := Scan(linkRoot, Options{})
		if err != nil {
			t.Fatalf("Scan root symlink: %v", err)
		}
		want := filepath.Join(linkRoot, "file.jpg")
		if paths := entryPaths(got); !reflect.DeepEqual(paths, []string{want}) {
			t.Fatalf("paths = %v, want [%s]", paths, want)
		}
	})
}

func TestScanPathsAbsoluteCleanAndDeterministic(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.jpg"), "a")
	writeTestFile(t, filepath.Join(dir, "sub", "b.png"), "bb")

	messy := filepath.Join(dir, ".", "sub", "..") + string(filepath.Separator)
	got, err := Scan(messy, Options{Recursive: true})
	if err != nil {
		t.Fatalf("Scan messy: %v", err)
	}
	wantPaths := []string{filepath.Join(dir, "a.jpg"), filepath.Join(dir, "sub", "b.png")}
	if paths := entryPaths(got); !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("paths = %v, want %v", paths, wantPaths)
	}

	// Relative root resolves to the same absolute paths.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	rel, err := filepath.Rel(cwd, dir)
	if err != nil {
		t.Fatalf("rel: %v", err)
	}
	gotRel, err := Scan(rel, Options{Recursive: true})
	if err != nil {
		t.Fatalf("Scan relative: %v", err)
	}
	if paths := entryPaths(gotRel); !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("relative scan paths = %v, want %v", paths, wantPaths)
	}

	// Repeated scans produce deterministic output.
	again, err := Scan(dir, Options{Recursive: true})
	if err != nil {
		t.Fatalf("Scan again: %v", err)
	}
	if !reflect.DeepEqual(entryPaths(got), entryPaths(again)) {
		t.Fatalf("non-deterministic scan: %v vs %v", entryPaths(got), entryPaths(again))
	}
}

func TestEntryForFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pic.JPG")
	tm := time.Date(2024, 6, 7, 8, 9, 10, 0, time.UTC)
	writeTestFile(t, file, "hello")
	setTestModTime(t, file, tm)
	writeTestFile(t, filepath.Join(dir, "notes.txt"), "nope")
	writeTestFile(t, filepath.Join(dir, "sub", "inner.png"), "x")
	writeTestFile(t, filepath.Join(dir, ".hidden.jpg"), "h")
	if err := os.MkdirAll(filepath.Join(dir, "dir.jpg"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	t.Run("absolute path", func(t *testing.T) {
		e, err := EntryForFile(file)
		if err != nil {
			t.Fatalf("EntryForFile: %v", err)
		}
		want := Entry{Path: file, Name: "pic.JPG", Size: 5, ModTime: tm}
		if e.Path != want.Path || e.Name != want.Name || e.Size != want.Size || !e.ModTime.Equal(want.ModTime) {
			t.Fatalf("entry = %+v, want %+v", e, want)
		}
	})

	t.Run("relative and messy path", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatalf("getwd: %v", err)
		}
		rel, err := filepath.Rel(cwd, file)
		if err != nil {
			t.Fatalf("rel: %v", err)
		}
		e, err := EntryForFile(rel)
		if err != nil {
			t.Fatalf("EntryForFile relative: %v", err)
		}
		if e.Path != file {
			t.Fatalf("path = %q, want %q", e.Path, file)
		}

		messy := filepath.Join(dir, ".", "sub", "..", "pic.JPG")
		e, err = EntryForFile(messy)
		if err != nil {
			t.Fatalf("EntryForFile messy: %v", err)
		}
		if e.Path != file {
			t.Fatalf("messy path = %q, want %q", e.Path, file)
		}
	})

	t.Run("hidden explicit file allowed", func(t *testing.T) {
		e, err := EntryForFile(filepath.Join(dir, ".hidden.jpg"))
		if err != nil {
			t.Fatalf("EntryForFile hidden: %v", err)
		}
		if e.Size != 1 || e.Name != ".hidden.jpg" {
			t.Fatalf("entry = %+v", e)
		}
	})

	t.Run("symlink to regular file", func(t *testing.T) {
		link := filepath.Join(dir, "link.jpg")
		if err := os.Symlink(file, link); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
		e, err := EntryForFile(link)
		if err != nil {
			t.Fatalf("EntryForFile symlink: %v", err)
		}
		if e.Path != link || e.Name != "link.jpg" || e.Size != 5 || !e.ModTime.Equal(tm) {
			t.Fatalf("symlink entry = %+v", e)
		}
	})

	t.Run("errors", func(t *testing.T) {
		bad := []string{
			"",
			filepath.Join(dir, "missing.jpg"),
			filepath.Join(dir, "notes.txt"),
			filepath.Join(dir, "sub"),
			filepath.Join(dir, "dir.jpg"),
		}
		for _, p := range bad {
			if _, err := EntryForFile(p); err == nil {
				t.Errorf("EntryForFile(%q) should fail", p)
			}
		}

		broken := filepath.Join(dir, "broken.jpg")
		if err := os.Symlink(filepath.Join(dir, "missing-target.jpg"), broken); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
		if _, err := EntryForFile(broken); err == nil {
			t.Error("EntryForFile on broken symlink should fail")
		}
	})
}

func entryNames(entries []Entry) []string {
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return names
}

func entryPaths(entries []Entry) []string {
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.Path
	}
	return paths
}
