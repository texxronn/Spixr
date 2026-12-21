package ui

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"spixr/internal/recent"
)

func TestSplitCompletion(t *testing.T) {
	tests := []struct {
		in       string
		wantDir  string
		wantName string
	}{
		{"", "", ""},
		{"foo", "", "foo"},
		{"/tmp/op", "/tmp/", "op"},
		{"/tmp/op/", "/tmp/op/", ""},
		{"~/Pic", "~/", "Pic"},
		{"beta/", "beta/", ""},
		{"a/b/c", "a/b/", "c"},
		{"/", "/", ""},
	}
	for _, tc := range tests {
		dir, name := splitCompletion(tc.in)
		if dir != tc.wantDir || name != tc.wantName {
			t.Errorf("splitCompletion(%q) = (%q, %q), want (%q, %q)", tc.in, dir, name, tc.wantDir, tc.wantName)
		}
	}
}

func makeTestDirs(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func labelsOf(sugs []promptSuggestion) []string {
	out := make([]string, len(sugs))
	for i, s := range sugs {
		out[i] = s.label
	}
	return out
}

func TestCompleteDirs(t *testing.T) {
	root := t.TempDir()
	makeTestDirs(t, root, "alpha", "alpine", "beta", "beta/inner", ".hidden", "space dir")
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		input string
		limit int
		want  []string
	}{
		{"prefix match sorted", "al", 5, []string{"alpha/", "alpine/"}},
		{"limit", "al", 1, []string{"alpha/"}},
		{"no slash resolves against root", "be", 5, []string{"beta/"}},
		{"list subdirectories after slash", "beta/", 5, []string{"beta/inner/"}},
		{"absolute prefix", filepath.Join(root, "al"), 5, []string{filepath.Join(root, "alpha") + "/", filepath.Join(root, "alpine") + "/"}},
		{"space directory", "sp", 5, []string{"space dir/"}},
		{"files are not suggested", "fi", 5, nil},
		{"hidden only when typed", ".", 5, []string{".hidden/"}},
		{"hidden excluded for normal prefix", "", 10, []string{"alpha/", "alpine/", "beta/", "space dir/"}},
		{"no match", "zzz", 5, nil},
		{"missing directory", "nope/", 5, nil},
		{"zero limit", "al", 0, nil},
		{"negative limit", "al", -1, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := labelsOf(completeDirs(tc.input, root, tc.limit))
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("completeDirs(%q, limit=%d) = %v, want %v", tc.input, tc.limit, got, tc.want)
			}
		})
	}

	// Symlinks to directories are suggested like real directories.
	t.Run("symlink to directory included", func(t *testing.T) {
		if err := os.Symlink("alpha", filepath.Join(root, "alink")); err != nil {
			t.Skipf("cannot create symlink: %v", err)
		}
		want := []string{"alink/", "alpha/", "alpine/"}
		if got := labelsOf(completeDirs("al", root, 5)); !reflect.DeepEqual(got, want) {
			t.Fatalf("completeDirs(al) with symlink = %v, want %v", got, want)
		}
		if got := labelsOf(completeDirs(filepath.Join(root, "al"), root, 5)); !reflect.DeepEqual(got, []string{
			filepath.Join(root, "alink") + "/",
			filepath.Join(root, "alpha") + "/",
			filepath.Join(root, "alpine") + "/",
		}) {
			t.Fatalf("absolute completion with symlink = %v", got)
		}
	})
}

func TestCompleteDirsWithHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	makeTestDirs(t, home, "docs", "downloads", "pictures")
	got := completeDirs("~/do", home, 5)
	want := []string{"~/docs/", "~/downloads/"}
	if !reflect.DeepEqual(labelsOf(got), want) {
		t.Fatalf("home completion = %v, want %v", labelsOf(got), want)
	}
	if got[0].text != "~/docs/" {
		t.Fatalf("text = %q, want %q", got[0].text, "~/docs/")
	}
}

func TestPromptSuggestionsAndRecents(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	pics := filepath.Join(home, "Pictures")
	docs := filepath.Join(home, "docs")
	makeTestDirs(t, pics, "trip")
	makeTestDirs(t, docs, "notes")
	other := t.TempDir()

	a := &App{rootDir: pics, recents: []string{pics, docs, other}}

	// Empty or whitespace-only input offers the remembered recent folders,
	// with home-prefixed labels.
	for _, in := range []string{"", "   "} {
		got := a.promptSuggestions(in)
		if len(got) != 3 {
			t.Fatalf("recent suggestions for %q = %v", in, got)
		}
		if got[0].text != pics || got[0].label != "~/Pictures" {
			t.Errorf("first recent = %+v, want Pictures shortened with ~", got[0])
		}
		if got[1].label != "~/docs" || got[2].label != other {
			t.Errorf("recent labels = %v", labelsOf(got))
		}
	}

	// Typed input switches to directory completion relative to rootDir.
	got := a.promptSuggestions("tr")
	if len(got) != 1 || got[0].text != "trip/" {
		t.Fatalf("typed suggestions = %+v, want trip/", got)
	}
	got = a.promptSuggestions("~/do")
	if len(got) != 1 || got[0].label != "~/docs/" {
		t.Fatalf("home suggestions = %+v, want ~/docs/", got)
	}
}

func TestSuggestionSelectionAndAccept(t *testing.T) {
	root := t.TempDir()
	makeTestDirs(t, root, "alpha", "alpine", "beta")
	a := &App{rootDir: root}
	a.setPromptText("al")

	a.moveSuggestionSelection(1)
	if a.completionIdx != 1 {
		t.Fatalf("completionIdx = %d, want 1", a.completionIdx)
	}
	sugs := a.promptSuggestions(a.promptEditor.Text())
	if sel, ok := a.selectedSuggestion(sugs); !ok || sel.text != "alpine/" {
		t.Fatalf("selected = %+v, want alpine/", sel)
	}
	a.moveSuggestionSelection(1) // wraps to 0
	if a.completionIdx != 0 {
		t.Fatalf("completionIdx after wrap = %d, want 0", a.completionIdx)
	}
	a.moveSuggestionSelection(-1) // wraps back to 1
	if a.completionIdx != 1 {
		t.Fatalf("completionIdx after back wrap = %d, want 1", a.completionIdx)
	}
	if !a.applySelectedSuggestion() {
		t.Fatal("applySelectedSuggestion returned false")
	}
	if got := a.promptEditor.Text(); got != "alpine/" {
		t.Fatalf("prompt text = %q, want alpine/", got)
	}
	if a.completionIdx != 0 {
		t.Fatalf("completionIdx after accept = %d, want 0", a.completionIdx)
	}

	// The completed directory now offers its children.
	makeTestDirs(t, root, "alpine/sub")
	a.moveSuggestionSelection(0)
	sugs = a.promptSuggestions(a.promptEditor.Text())
	if sel, ok := a.selectedSuggestion(sugs); !ok || sel.text != "alpine/sub/" {
		t.Fatalf("after descending, selected = %+v, want alpine/sub/", sel)
	}

	// No suggestions: selection helpers are safe no-ops.
	if _, ok := a.selectedSuggestion(nil); ok {
		t.Fatal("selectedSuggestion(nil) should be false")
	}
	a.moveSuggestionSelection(2)
	if a.completionIdx != 0 {
		t.Fatalf("completionIdx = %d, want 0 when no suggestions", a.completionIdx)
	}
	a2 := &App{rootDir: root}
	a2.setPromptText("zzzz")
	if a2.applySelectedSuggestion() {
		t.Fatal("applySelectedSuggestion should be false with no matches")
	}
	if got := a2.promptEditor.Text(); got != "zzzz" {
		t.Fatalf("text changed unexpectedly to %q", got)
	}
}

func TestShortenHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := shortenHome(home); got != "~" {
		t.Errorf("shortenHome(home) = %q", got)
	}
	sub := filepath.Join(home, "Pictures", "x")
	if got := shortenHome(sub); got != "~/Pictures/x" {
		t.Errorf("shortenHome(sub) = %q", got)
	}
	if got := shortenHome("/opt/images"); got != "/opt/images" {
		t.Errorf("shortenHome(/opt/images) = %q", got)
	}
	// A sibling whose name starts with the home path string must not be shortened.
	if got := shortenHome(home + "-other"); got != home+"-other" {
		t.Errorf("shortenHome(sibling) = %q", got)
	}
}

func TestRememberDirPersistsFourMostRecent(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	var dirs []string
	for _, name := range []string{"one", "two", "three", "four", "five"} {
		d := filepath.Join(root, name)
		makeTestDirs(t, root, name)
		dirs = append(dirs, d)
	}

	a := &App{}
	for _, d := range dirs {
		a.rememberDir(d)
	}
	// Duplicate moves to front without growing the list.
	a.rememberDir(dirs[2])
	want := []string{dirs[2], dirs[4], dirs[3], dirs[1]}
	if !reflect.DeepEqual(a.recents, want) {
		t.Fatalf("recents = %v, want %v", a.recents, want)
	}
	if got := recent.Load(); !reflect.DeepEqual(got, want) {
		t.Fatalf("persisted recents = %v, want %v", got, want)
	}
	if len(a.recents) != recent.Max {
		t.Fatalf("recents length = %d, want %d", len(a.recents), recent.Max)
	}

	// Empty and invalid paths do not disturb the list.
	a.rememberDir("")
	if len(a.recents) != recent.Max || !strings.HasPrefix(a.recents[0], root) {
		t.Fatalf("recents changed after empty remember: %v", a.recents)
	}
}
