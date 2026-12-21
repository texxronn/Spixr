//go:build linux

package ui

import (
	"image"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/io/key"

	"spixr/internal/config"
	"spixr/internal/imaging"
	"spixr/internal/loader"
	"spixr/internal/scan"
	"spixr/internal/sequence"
	"spixr/internal/view"
)

func TestToggleCTimeSortPreservesCurrentImageAndView(t *testing.T) {
	root := t.TempDir()
	// Creation order c, a, b gives newest-first ctime order b, a, c while
	// natural order is a, b, c.
	for _, name := range []string{"c.jpg", "a.jpg", "b.jpg"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	entries, err := scan.Scan(root, scan.Options{Sort: "natural"})
	if err != nil {
		t.Fatal(err)
	}
	decode := func(string, int) (*image.NRGBA, imaging.Info, error) {
		return image.NewNRGBA(image.Rect(0, 0, 4, 4)), imaging.Info{}, nil
	}
	preview := func(src *image.NRGBA, _ int) *image.NRGBA { return src }
	ld := loader.New(loader.Options{Workers: 1, CacheBytes: 1 << 20, Decode: decode, MakePreview: preview})
	t.Cleanup(ld.Close)

	a := &App{
		w:           new(app.Window),
		cfg:         config.Default(),
		rootDir:     root,
		currentSort: "natural",
		seq:         sequence.New(entries, sequence.Ordered, true, rand.New(rand.NewSource(1))),
		ld:          ld,
		rotations:   map[string]int{},
		failed:      map[string]string{},
		held:        map[key.Name]bool{},
		winW:        1200,
		winH:        800,
		pxPerDp:     1,
	}
	a.seq.SelectPath(filepath.Join(root, "a.jpg"))
	cur, _ := a.seq.Current()
	a.showEntry(cur, 1, false)
	a.tex = &texture{w: 4, h: 4}
	wantView := view.State{Mode: view.Manual, Zoom: 1.5, PanX: 12, PanY: -8, Rotation: 90}
	a.view = wantView

	if a.seq.Index() != 0 {
		t.Fatalf("initial natural index of a.jpg = %d, want 0", a.seq.Index())
	}

	// Toggle on: ctime order newest-first is b, a, c; a.jpg is still current
	// and keeps its zoom/pan/rotation.
	a.toggleCTimeSort()
	if a.scanSort() != "ctime" {
		t.Fatalf("sort after toggle on = %q, want ctime", a.scanSort())
	}
	if got := a.scanOptions().Sort; got != "ctime" {
		t.Fatalf("scan options after toggle on = %q, want ctime (used by F5 and new folders)", got)
	}
	if a.currentPath != filepath.Join(root, "a.jpg") {
		t.Fatalf("current path changed to %q", a.currentPath)
	}
	if a.view != wantView {
		t.Fatalf("view changed across sort toggle: %+v, want %+v", a.view, wantView)
	}
	if a.tex == nil {
		t.Fatal("current texture was dropped by sort toggle")
	}
	if a.seq.Index() != 1 {
		t.Fatalf("ctime index of a.jpg = %d, want 1", a.seq.Index())
	}
	if got, ok := a.seq.Peek(-1, 1); !ok || got.Name != "b.jpg" {
		t.Fatalf("previous in ctime order = %+v (%v), want b.jpg", got, ok)
	}
	if got, ok := a.seq.Peek(1, 1); !ok || got.Name != "c.jpg" {
		t.Fatalf("next in ctime order = %+v (%v), want c.jpg", got, ok)
	}
	if !strings.Contains(a.toastText, "ctime order on") {
		t.Fatalf("toast = %q, want ctime order on", a.toastText)
	}

	// Toggle off: back to configured natural order, still on a.jpg.
	a.toggleCTimeSort()
	if a.scanSort() != "natural" {
		t.Fatalf("sort after toggle off = %q, want natural", a.scanSort())
	}
	if a.currentPath != filepath.Join(root, "a.jpg") || a.view != wantView || a.tex == nil {
		t.Fatalf("state changed on toggle off: path=%q view=%+v tex=%v", a.currentPath, a.view, a.tex)
	}
	if a.seq.Index() != 0 {
		t.Fatalf("natural index of a.jpg = %d, want 0", a.seq.Index())
	}
	if got, ok := a.seq.Peek(1, 1); !ok || got.Name != "b.jpg" {
		t.Fatalf("next in natural order = %+v (%v), want b.jpg", got, ok)
	}
	if !strings.Contains(a.toastText, "ctime order off") {
		t.Fatalf("toast = %q, want ctime order off", a.toastText)
	}

	// If the configured sort is itself ctime, toggling off falls back to natural.
	a.cfg.Sort = "ctime"
	a.toggleCTimeSort() // natural -> ctime
	if a.scanSort() != "ctime" {
		t.Fatalf("sort = %q, want ctime", a.scanSort())
	}
	a.toggleCTimeSort() // ctime -> natural because configured sort is ctime
	if a.scanSort() != "natural" {
		t.Fatalf("sort with ctime configured base = %q, want natural", a.scanSort())
	}
	if a.currentPath != filepath.Join(root, "a.jpg") {
		t.Fatalf("current path after base fallback = %q", a.currentPath)
	}
}

func TestSortDisplayNames(t *testing.T) {
	tests := map[string]string{
		"natural":  "natural order",
		"name":     "name order",
		"modified": "modified-time order (newest first)",
		"ctime":    "ctime order (saved time, newest first)",
		"size":     "size order (largest first)",
		"":         "natural order",
		"bogus":    "natural order",
	}
	for in, want := range tests {
		if got := sortDisplayName(in); got != want {
			t.Errorf("sortDisplayName(%q) = %q, want %q", in, got, want)
		}
	}
}
