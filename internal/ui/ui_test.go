package ui

import (
	"errors"
	"fmt"
	"image/color"
	"os"
	"testing"

	"gioui.org/io/key"

	"spixr/internal/config"
	"spixr/internal/imaging"
)

func TestParseColor(t *testing.T) {
	fallback := color.NRGBA{R: 1, G: 2, B: 3, A: 4}
	tests := []struct {
		in   string
		want color.NRGBA
	}{
		{"#000000", color.NRGBA{A: 0xFF}},
		{"#12141a", color.NRGBA{R: 0x12, G: 0x14, B: 0x1A, A: 0xFF}},
		{"#ABC", color.NRGBA{R: 0xAA, G: 0xBB, B: 0xCC, A: 0xFF}},
		{"  #ff8800  ", color.NRGBA{R: 0xFF, G: 0x88, B: 0x00, A: 0xFF}},
		{"112233", fallback},
		{"#12345", fallback},
		{"#gggggg", fallback},
		{"", fallback},
	}
	for _, tc := range tests {
		if got := parseColor(tc.in, fallback); got != tc.want {
			t.Errorf("parseColor(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{-5, "0 B"},
		{0, "0 B"},
		{999, "999 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1024 * 1024, "1.0 MB"},
		{5 * 1024 * 1024, "5.0 MB"},
		{3 * 1024 * 1024 * 1024, "3.0 GB"},
	}
	for _, tc := range tests {
		if got := formatBytes(tc.in); got != tc.want {
			t.Errorf("formatBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestImageCount(t *testing.T) {
	if got := imageCount(0); got != "0 images" {
		t.Errorf("imageCount(0) = %q", got)
	}
	if got := imageCount(1); got != "1 image" {
		t.Errorf("imageCount(1) = %q", got)
	}
	if got := imageCount(12); got != "12 images" {
		t.Errorf("imageCount(12) = %q", got)
	}
}

func TestKeyActionRepeatGuard(t *testing.T) {
	a := &App{held: make(map[key.Name]bool)}
	press := key.Event{Name: "R", State: key.Press}
	release := key.Event{Name: "R", State: key.Release}

	if !a.keyAction(press, true) {
		t.Fatal("first press should be handled")
	}
	if a.keyAction(press, true) {
		t.Fatal("repeated press of a toggle key should be ignored while held")
	}
	// Non-toggle actions (navigation, pan, zoom) intentionally allow repeats.
	if !a.keyAction(press, false) {
		t.Fatal("repeat should be allowed for non-toggle actions")
	}
	if a.keyAction(release, true) {
		t.Fatal("release events should never trigger an action")
	}
	if !a.keyAction(press, true) {
		t.Fatal("press after release should be handled again")
	}
}

func TestFriendlyLoadError(t *testing.T) {
	a := &App{cfg: config.Config{MaxImageMegapixels: 80}}
	tests := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("imaging: x: %w", imaging.ErrTooLarge), "image exceeds the 80 MP limit"},
		{fmt.Errorf("x: %w", imaging.ErrUnsupported), "unsupported image format"},
		{&os.PathError{Op: "open", Path: "x", Err: os.ErrNotExist}, "file no longer exists"},
		{&os.PathError{Op: "open", Path: "x", Err: os.ErrPermission}, "permission denied"},
		{errors.New("unexpected EOF"), "could not decode image (file may be corrupt)"},
	}
	for _, tc := range tests {
		if got := a.friendlyLoadError(tc.err); got != tc.want {
			t.Errorf("friendlyLoadError(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
