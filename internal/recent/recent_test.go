package recent_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"spixr/internal/recent"
)

func setupXDG(t *testing.T) (stateHome, statePath string) {
	t.Helper()
	stateHome = t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	return stateHome, filepath.Join(stateHome, "spixr", "recent.json")
}

// unsetenv removes key for the duration of the test, restoring its original
// state via t.Setenv's cleanup.
func unsetenv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
}

func mkdir(t *testing.T, parent, name string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	return dir
}

func writeState(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create state dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write state file: %v", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %v: %v", v, err)
	}
	return data
}

func stateJSON(t *testing.T, list ...string) string {
	t.Helper()
	return string(mustJSON(t, list)) + "\n"
}

func TestStatePathXDG(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)

	got, err := recent.StatePath()
	if err != nil {
		t.Fatalf("StatePath() error = %v", err)
	}
	want := filepath.Join(stateHome, "spixr", "recent.json")
	if got != want {
		t.Errorf("StatePath() = %q, want %q", got, want)
	}

	// Trailing separator on XDG_STATE_HOME is cleaned by filepath.Join.
	t.Setenv("XDG_STATE_HOME", stateHome+string(filepath.Separator))
	got, err = recent.StatePath()
	if err != nil {
		t.Fatalf("StatePath() with trailing slash error = %v", err)
	}
	if got != want {
		t.Errorf("StatePath() with trailing slash = %q, want %q", got, want)
	}
}

func TestStatePathFallback(t *testing.T) {
	home := t.TempDir()
	want := filepath.Join(home, ".local", "state", "spixr", "recent.json")

	t.Run("XDG_STATE_HOME unset", func(t *testing.T) {
		t.Setenv("HOME", home)
		unsetenv(t, "XDG_STATE_HOME")
		got, err := recent.StatePath()
		if err != nil {
			t.Fatalf("StatePath() error = %v", err)
		}
		if got != want {
			t.Errorf("StatePath() = %q, want %q", got, want)
		}
	})

	t.Run("XDG_STATE_HOME empty", func(t *testing.T) {
		t.Setenv("HOME", home)
		t.Setenv("XDG_STATE_HOME", "")
		got, err := recent.StatePath()
		if err != nil {
			t.Fatalf("StatePath() error = %v", err)
		}
		if got != want {
			t.Errorf("StatePath() = %q, want %q", got, want)
		}
	})
}

func TestStatePathErrorWithoutHome(t *testing.T) {
	unsetenv(t, "XDG_STATE_HOME")
	unsetenv(t, "HOME")
	if got, err := recent.StatePath(); err == nil {
		t.Fatalf("StatePath() with unset XDG_STATE_HOME and HOME = %q, nil; want error", got)
	}
}

func TestNormalize(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	// Ensure tilde expansion is not implemented by accident.
	t.Setenv("HOME", base)

	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"whitespace only", " \t\n ", ""},
		{"nul byte", filepath.Join(base, "a") + "\x00b", ""},
		{"absolute clean", filepath.Join(base, "a", "b") + string(filepath.Separator), filepath.Join(base, "a", "b")},
		{"relative", "a/../b", filepath.Join(base, "b")},
		{"dot", ".", base},
		{"double slashes", base + "//x///y", filepath.Join(base, "x", "y")},
		{"trimmed whitespace", "  \t" + filepath.Join(base, "a", "b") + "\n ", filepath.Join(base, "a", "b")},
		{"tilde not expanded", "~", filepath.Join(base, "~")},
		{"tilde path not expanded", "~/Pictures", filepath.Join(base, "~", "Pictures")},
		{"internal spaces preserved", "my dir/sub", filepath.Join(base, "my dir", "sub")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := recent.Normalize(tc.in); got != tc.want {
				t.Errorf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestAdd(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	a := filepath.Join(base, "a")
	b := filepath.Join(base, "b")
	c := filepath.Join(base, "c")
	d := filepath.Join(base, "d")
	e := filepath.Join(base, "e")

	cases := []struct {
		name string
		path string
		list []string
		want []string
	}{
		{"add to nil", b, nil, []string{b}},
		{"prepend", b, []string{a}, []string{b, a}},
		{"new front keeps order", c, []string{a, b}, []string{c, a, b}},
		{"move existing front to front", a, []string{a, b, c}, []string{a, b, c}},
		{"move middle existing to front", b, []string{a, b, c}, []string{b, a, c}},
		{"move last existing to front", c, []string{a, b, c}, []string{c, a, b}},
		{"dedupe existing entries", d, []string{a, a, filepath.Join(base, "x", "..", "a"), b}, []string{d, a, b}},
		{"cap at max", e, []string{a, b, c, d}, []string{e, a, b, c}},
		{"cap after invalid and duplicates", e, []string{"", a, " ", a, b, c, d}, []string{e, a, b, c}},
		{"invalid entries dropped", c, []string{"", "  ", "\x00", a, "b\x00c"}, []string{c, a}},
		{"normalizes relative entries", d, []string{"a", "./b", filepath.Join(base, "a", ".")}, []string{d, a, b}},
		{"already capped list", d, []string{a, b, c, d}, []string{d, a, b, c}},
		{"invalid new path keeps cleaned list", "", []string{a, a, b}, []string{a, b}},
		{"whitespace new path keeps cleaned list", "  \t", []string{b, a, b}, []string{b, a}},
		{"invalid new path nil list", "\x00", nil, []string{}},
		{"invalid new path invalid list", " ", []string{"", "\x00"}, []string{}},
		{"empty path and list", "", nil, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := recent.Add(tc.path, tc.list)
			if !slices.Equal(got, tc.want) {
				t.Errorf("Add(%q, %q) = %q, want %q", tc.path, tc.list, got, tc.want)
			}
		})
	}
}

func TestAddDoesNotMutateInput(t *testing.T) {
	base := t.TempDir()
	a := filepath.Join(base, "a")
	b := filepath.Join(base, "b")
	c := filepath.Join(base, "c")

	in := make([]string, 4, 16)
	copy(in, []string{b, "", a, b})
	orig := slices.Clone(in)

	got := recent.Add(c, in)
	if !slices.Equal(in, orig) {
		t.Fatalf("Add mutated input: got %q, want %q", in, orig)
	}
	want := []string{c, b, a}
	if !slices.Equal(got, want) {
		t.Fatalf("Add() = %q, want %q", got, want)
	}

	// The result must not alias the input's backing array.
	got[0] = "/mutated"
	got[1] = "/mutated"
	if !slices.Equal(in, orig) {
		t.Errorf("mutating result changed input: got %q, want %q", in, orig)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	_, statePath := setupXDG(t)
	root := t.TempDir()
	d1 := mkdir(t, root, "one")
	d2 := mkdir(t, root, "two")
	d3 := mkdir(t, root, "three")
	d4 := mkdir(t, root, "four")
	d5 := mkdir(t, root, "five")

	list := []string{d3, d1, d3, "", "   ", "\x00", d2, d4, d5}
	if err := recent.Save(list); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	want := []string{d3, d1, d2, d4}
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	if got := string(data); got != stateJSON(t, want...) {
		t.Errorf("state file = %q, want %q", got, stateJSON(t, want...))
	}

	var decoded []string
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("state file is not a JSON string array: %v", err)
	}
	if !slices.Equal(decoded, want) {
		t.Errorf("decoded state = %q, want %q", decoded, want)
	}

	if got := recent.Load(); !slices.Equal(got, want) {
		t.Errorf("Load() = %q, want %q", got, want)
	}
}

func TestSaveNormalizesRelativeEntries(t *testing.T) {
	_, statePath := setupXDG(t)
	root := t.TempDir()
	a := mkdir(t, root, "a")
	b := mkdir(t, root, "b")
	t.Chdir(root)

	if err := recent.Save([]string{"a", "./a/", filepath.Join(root, "b"), "  b  "}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	want := []string{a, b}
	if got := string(data); got != stateJSON(t, want...) {
		t.Errorf("state file = %q, want %q", got, stateJSON(t, want...))
	}
	if got := recent.Load(); !slices.Equal(got, want) {
		t.Errorf("Load() = %q, want %q", got, want)
	}
}

func TestSaveEmptyList(t *testing.T) {
	cases := []struct {
		name string
		list []string
	}{
		{"nil", nil},
		{"empty", []string{}},
		{"only invalid", []string{"", "  ", "\x00"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, statePath := setupXDG(t)
			if err := recent.Save(tc.list); err != nil {
				t.Fatalf("Save() error = %v", err)
			}
			data, err := os.ReadFile(statePath)
			if err != nil {
				t.Fatalf("read state file: %v", err)
			}
			if got := string(data); got != "[]\n" {
				t.Errorf("state file = %q, want %q", got, "[]\n")
			}
			if got := recent.Load(); len(got) != 0 {
				t.Errorf("Load() = %q, want empty", got)
			}
		})
	}
}

func TestLoadMissing(t *testing.T) {
	stateHome, statePath := setupXDG(t)

	if got := recent.Load(); len(got) != 0 {
		t.Errorf("Load() = %q, want empty", got)
	}
	if _, err := os.Stat(statePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("state file exists after Load (err = %v)", err)
	}
	if _, err := os.Stat(filepath.Join(stateHome, "spixr")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("state directory was created by Load (err = %v)", err)
	}
}

func TestLoadCorruptOrWrongTypes(t *testing.T) {
	_, statePath := setupXDG(t)
	dir := mkdir(t, t.TempDir(), "existing")
	q := string(mustJSON(t, dir))

	cases := []struct {
		name    string
		content string
	}{
		{"empty file", ""},
		{"whitespace only", " \n\t "},
		{"garbage", "not json"},
		{"truncated", `["` + strings.Trim(q, `"`) + `"`},
		{"trailing garbage", `[` + q + `] extra`},
		{"object", `{"paths":[` + q + `]}`},
		{"string", q},
		{"number", `42`},
		{"boolean", `true`},
		{"null top level", `null`},
		{"numbers array", `[1,2,3]`},
		{"mixed array", `[` + q + `, 1]`},
		{"null element", `[` + q + `, null]`},
		{"nested array", `[[` + q + `]]`},
		{"booleans array", `[true,false]`},
		{"object elements", `[{"path":` + q + `}]`},
		{"mixed array beyond max", `[` + q + `,` + q + `,` + q + `,` + q + `, 5]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			writeState(t, statePath, tc.content)
			if got := recent.Load(); len(got) != 0 {
				t.Errorf("Load() = %q, want empty for %q", got, tc.content)
			}
		})
	}
}

func TestLoadFiltersMissingFilesAndDuplicates(t *testing.T) {
	_, statePath := setupXDG(t)
	root := t.TempDir()
	a := mkdir(t, root, "a")
	b := mkdir(t, root, "b")
	c := mkdir(t, root, "c")
	d := mkdir(t, root, "d")
	e := mkdir(t, root, "e")

	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write file entry: %v", err)
	}
	missing := filepath.Join(root, "missing")

	entries := []string{
		file,
		missing,
		"  " + c + "  ",
		a,
		filepath.Join(c, "."),
		"",
		b,
		d,
		e, // dropped by the cap after filtering
	}
	writeState(t, statePath, string(mustJSON(t, entries)))

	want := []string{c, a, b, d}
	if got := recent.Load(); !slices.Equal(got, want) {
		t.Errorf("Load() = %q, want %q", got, want)
	}
}

func TestLoadNormalizesRelativeEntries(t *testing.T) {
	_, statePath := setupXDG(t)
	root := t.TempDir()
	a := mkdir(t, root, "a")
	b := mkdir(t, root, "b")
	t.Chdir(root)

	writeState(t, statePath, string(mustJSON(t, []string{"  ./a  ", "b"})))
	want := []string{a, b}
	if got := recent.Load(); !slices.Equal(got, want) {
		t.Errorf("Load() = %q, want %q", got, want)
	}
}

func TestLoadStatePathIsDirectory(t *testing.T) {
	_, statePath := setupXDG(t)
	if err := os.MkdirAll(statePath, 0o755); err != nil {
		t.Fatalf("mkdir state path: %v", err)
	}
	if got := recent.Load(); len(got) != 0 {
		t.Errorf("Load() = %q, want empty when state path is a directory", got)
	}
}

func TestLoadPermissionDenied(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read mode 000 files")
	}
	_, statePath := setupXDG(t)
	root := t.TempDir()
	a := mkdir(t, root, "a")
	writeState(t, statePath, string(mustJSON(t, []string{a})))
	if err := os.Chmod(statePath, 0); err != nil {
		t.Fatalf("chmod state file: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(statePath, 0o644) })

	if got := recent.Load(); len(got) != 0 {
		t.Errorf("Load() = %q, want empty for unreadable state", got)
	}
}

func TestLoadStatePathError(t *testing.T) {
	unsetenv(t, "XDG_STATE_HOME")
	unsetenv(t, "HOME")
	if got := recent.Load(); len(got) != 0 {
		t.Errorf("Load() = %q, want empty when StatePath fails", got)
	}
}

func TestSaveKeepsNonDirectoryEntries(t *testing.T) {
	_, statePath := setupXDG(t)
	root := t.TempDir()
	dir := mkdir(t, root, "dir")
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	missing := filepath.Join(root, "missing")

	list := []string{missing, file, dir}
	if err := recent.Save(list); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	var entries []string
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if !slices.Equal(entries, list) {
		t.Errorf("saved entries = %q, want %q", entries, list)
	}
	if got := recent.Load(); !slices.Equal(got, []string{dir}) {
		t.Errorf("Load() = %q, want %q", got, []string{dir})
	}
}

func TestSaveAtomicOverwrite(t *testing.T) {
	_, statePath := setupXDG(t)
	root := t.TempDir()
	a := mkdir(t, root, "a")
	b := mkdir(t, root, "b")
	c := mkdir(t, root, "c")

	if err := recent.Save([]string{a, b}); err != nil {
		t.Fatalf("first Save() error = %v", err)
	}
	before, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("stat state before overwrite: %v", err)
	}

	if err := recent.Save([]string{c}); err != nil {
		t.Fatalf("second Save() error = %v", err)
	}
	after, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("stat state after overwrite: %v", err)
	}
	if os.SameFile(before, after) {
		t.Error("Save overwrote state file in place; expected rename of a new temp file")
	}

	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	if got, want := string(data), stateJSON(t, c); got != want {
		t.Errorf("state file = %q, want %q", got, want)
	}
	if got := recent.Load(); !slices.Equal(got, []string{c}) {
		t.Errorf("Load() = %q, want %q", got, []string{c})
	}

	entries, err := os.ReadDir(filepath.Dir(statePath))
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "recent.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("state dir contains %q, want only recent.json", names)
	}
}

func TestSaveReplacesCorruptState(t *testing.T) {
	_, statePath := setupXDG(t)
	root := t.TempDir()
	a := mkdir(t, root, "a")
	writeState(t, statePath, "not json at all")

	if err := recent.Save([]string{a}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	if got, want := string(data), stateJSON(t, a); got != want {
		t.Errorf("state file = %q, want %q", got, want)
	}
	if got := recent.Load(); !slices.Equal(got, []string{a}) {
		t.Errorf("Load() = %q, want %q", got, []string{a})
	}
}

func TestSavePermissions(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	root := t.TempDir()
	a := mkdir(t, root, "a")

	if err := recent.Save([]string{a}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	stateDir := filepath.Join(stateHome, "spixr")
	dirInfo, err := os.Stat(stateDir)
	if err != nil {
		t.Fatalf("stat state dir: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o755 {
		t.Errorf("state dir mode = %04o, want 0755", got)
	}

	fileInfo, err := os.Stat(filepath.Join(stateDir, "recent.json"))
	if err != nil {
		t.Fatalf("stat state file: %v", err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o644 {
		t.Errorf("state file mode = %04o, want 0644", got)
	}
}

func TestSaveStatePathError(t *testing.T) {
	unsetenv(t, "XDG_STATE_HOME")
	unsetenv(t, "HOME")
	if err := recent.Save([]string{"/tmp"}); err == nil {
		t.Fatal("Save() succeeded when StatePath fails")
	}
}

func TestSaveStateHomeIsFile(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	t.Setenv("XDG_STATE_HOME", blocker)

	if err := recent.Save([]string{"/tmp"}); err == nil {
		t.Fatal("Save() succeeded when XDG_STATE_HOME is a file")
	}
	data, err := os.ReadFile(blocker)
	if err != nil {
		t.Fatalf("read blocker: %v", err)
	}
	if string(data) != "x" {
		t.Errorf("blocker modified: %q", data)
	}
}

func TestSaveRenameFailureCleansTemp(t *testing.T) {
	_, statePath := setupXDG(t)
	root := t.TempDir()
	a := mkdir(t, root, "a")

	// Make the destination a non-empty directory so rename must fail.
	if err := os.MkdirAll(statePath, 0o755); err != nil {
		t.Fatalf("mkdir state path: %v", err)
	}
	keep := filepath.Join(statePath, "keep")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatalf("write keep file: %v", err)
	}

	if err := recent.Save([]string{a}); err == nil {
		t.Fatal("Save() succeeded when target is a non-empty directory")
	}

	if data, err := os.ReadFile(keep); err != nil || string(data) != "keep" {
		t.Errorf("destination directory contents changed: data=%q err=%v", data, err)
	}
	entries, err := os.ReadDir(filepath.Dir(statePath))
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	for _, e := range entries {
		if e.Name() != "recent.json" {
			t.Errorf("temp file %q was not cleaned up", e.Name())
		}
	}
}

func TestSaveFailurePreservesOriginal(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only directories")
	}
	_, statePath := setupXDG(t)
	root := t.TempDir()
	a := mkdir(t, root, "a")
	b := mkdir(t, root, "b")

	if err := recent.Save([]string{a}); err != nil {
		t.Fatalf("initial Save() error = %v", err)
	}
	oldData, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	stateDir := filepath.Dir(statePath)
	if err := os.Chmod(stateDir, 0o555); err != nil {
		t.Fatalf("chmod state dir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(stateDir, 0o755) })

	if err := recent.Save([]string{b}); err == nil {
		t.Fatal("Save() succeeded in read-only state directory")
	}
	newData, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state after failed save: %v", err)
	}
	if string(newData) != string(oldData) {
		t.Errorf("state file changed after failed Save: got %q, want %q", newData, oldData)
	}
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "recent.json" {
		t.Errorf("state dir has unexpected entries after failed Save: %v", entries)
	}
}

func TestRemember(t *testing.T) {
	_, _ = setupXDG(t)
	root := t.TempDir()
	a := mkdir(t, root, "a")
	b := mkdir(t, root, "b")
	c := mkdir(t, root, "c")
	d := mkdir(t, root, "d")
	e := mkdir(t, root, "e")

	if err := recent.Save([]string{b, a}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	steps := []struct {
		path string
		want []string
	}{
		{c, []string{c, b, a}},
		{a, []string{a, c, b}},
		{"  " + filepath.Join(root, "b", ".") + "  ", []string{b, a, c}},
		{d, []string{d, b, a, c}},
		{e, []string{e, d, b, a}},
	}
	for _, step := range steps {
		got, err := recent.Remember(step.path)
		if err != nil {
			t.Fatalf("Remember(%q) error = %v", step.path, err)
		}
		if !slices.Equal(got, step.want) {
			t.Errorf("Remember(%q) = %q, want %q", step.path, got, step.want)
		}
		if loaded := recent.Load(); !slices.Equal(loaded, step.want) {
			t.Errorf("Load() after Remember(%q) = %q, want %q", step.path, loaded, step.want)
		}
	}
}

func TestRememberInvalidPathNoOp(t *testing.T) {
	t.Run("preserves valid state", func(t *testing.T) {
		_, statePath := setupXDG(t)
		root := t.TempDir()
		a := mkdir(t, root, "a")
		b := mkdir(t, root, "b")
		if err := recent.Save([]string{b, a}); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
		before, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatalf("read state: %v", err)
		}

		for _, p := range []string{"", "   ", "\t\n", "\x00", "a\x00b"} {
			got, err := recent.Remember(p)
			if err != nil {
				t.Errorf("Remember(%q) error = %v", p, err)
			}
			if want := []string{b, a}; !slices.Equal(got, want) {
				t.Errorf("Remember(%q) = %q, want %q", p, got, want)
			}
		}
		after, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatalf("read state after no-ops: %v", err)
		}
		if string(after) != string(before) {
			t.Errorf("state file rewritten by invalid Remember: got %q, want %q", after, before)
		}
	})

	t.Run("does not rewrite corrupt state", func(t *testing.T) {
		_, statePath := setupXDG(t)
		writeState(t, statePath, "not-json")
		got, err := recent.Remember("  ")
		if err != nil {
			t.Fatalf("Remember() error = %v", err)
		}
		if len(got) != 0 {
			t.Errorf("Remember() = %q, want empty", got)
		}
		data, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatalf("read state: %v", err)
		}
		if string(data) != "not-json" {
			t.Errorf("corrupt state file was rewritten to %q", data)
		}
	})
}

func TestRememberSaveFailure(t *testing.T) {
	t.Run("state home is a file", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		t.Setenv("XDG_STATE_HOME", blocker)
		root := t.TempDir()
		a := mkdir(t, root, "a")
		b := mkdir(t, root, "b")

		got, err := recent.Remember(a)
		if err == nil {
			t.Fatal("Remember() succeeded when XDG_STATE_HOME is a file")
		}
		if want := []string{a}; !slices.Equal(got, want) {
			t.Errorf("Remember() = %q, want %q alongside error", got, want)
		}

		// Load still fails, so the updated in-memory list contains only the
		// newly remembered path while Save reports the error.
		got, err = recent.Remember(b)
		if err == nil {
			t.Fatal("second Remember() succeeded when XDG_STATE_HOME is a file")
		}
		if want := []string{b}; !slices.Equal(got, want) {
			t.Errorf("second Remember() = %q, want %q alongside error", got, want)
		}
	})

	t.Run("state path error", func(t *testing.T) {
		unsetenv(t, "XDG_STATE_HOME")
		unsetenv(t, "HOME")
		root := t.TempDir()
		a := mkdir(t, root, "a")

		got, err := recent.Remember(a)
		if err == nil {
			t.Fatal("Remember() succeeded when StatePath fails")
		}
		if want := []string{a}; !slices.Equal(got, want) {
			t.Errorf("Remember() = %q, want %q alongside error", got, want)
		}
	})

	t.Run("unwritable state directory preserves old state", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can write to read-only directories")
		}
		_, statePath := setupXDG(t)
		root := t.TempDir()
		a := mkdir(t, root, "a")
		b := mkdir(t, root, "b")
		c := mkdir(t, root, "c")

		if err := recent.Save([]string{b, a}); err != nil {
			t.Fatalf("initial Save() error = %v", err)
		}
		oldData, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatalf("read state: %v", err)
		}
		stateDir := filepath.Dir(statePath)
		if err := os.Chmod(stateDir, 0o555); err != nil {
			t.Fatalf("chmod state dir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(stateDir, 0o755) })

		got, err := recent.Remember(c)
		if err == nil {
			t.Fatal("Remember() succeeded in read-only state directory")
		}
		if want := []string{c, b, a}; !slices.Equal(got, want) {
			t.Errorf("Remember() = %q, want %q alongside error", got, want)
		}
		newData, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatalf("read state after failed Remember: %v", err)
		}
		if string(newData) != string(oldData) {
			t.Errorf("state file changed after failed Remember: got %q, want %q", newData, oldData)
		}

		if err := os.Chmod(stateDir, 0o755); err != nil {
			t.Fatalf("restore state dir mode: %v", err)
		}
		if loaded := recent.Load(); !slices.Equal(loaded, []string{b, a}) {
			t.Errorf("Load() after failed Remember = %q, want %q", loaded, []string{b, a})
		}
	})
}
