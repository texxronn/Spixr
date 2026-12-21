package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// configureBackend selects the Gio windowing backend before the window is
// created.
//
// Gio's native Wayland backend renders into an integer-scaled buffer. On
// outputs using fractional scaling, the compositor then downsamples that
// buffer, so one Gio drawing unit is no longer one physical display pixel.
// That breaks true physical-pixel 1:1 output and native-size Fit limits.
// Gio's X11 backend draws directly in physical pixels; under a Wayland
// session this normally means XWayland.
//
// Therefore "auto" (the default) prefers X11 when a reachable X display is
// advertised and otherwise uses native Wayland. SPIXR_BACKEND=wayland or
// SPIXR_BACKEND=x11 forces a specific backend.
func configureBackend() error {
	pref := strings.ToLower(strings.TrimSpace(os.Getenv("SPIXR_BACKEND")))
	switch pref {
	case "", "auto":
		if x11Available(os.Getenv("DISPLAY")) {
			_ = os.Unsetenv("WAYLAND_DISPLAY")
		}
		return nil
	case "x11":
		if os.Getenv("DISPLAY") == "" {
			return errors.New("SPIXR_BACKEND=x11 requires DISPLAY to be set")
		}
		_ = os.Unsetenv("WAYLAND_DISPLAY")
		return nil
	case "wayland":
		if os.Getenv("WAYLAND_DISPLAY") == "" {
			return errors.New("SPIXR_BACKEND=wayland requires WAYLAND_DISPLAY to be set")
		}
		return nil
	default:
		return fmt.Errorf("unknown SPIXR_BACKEND %q (want auto, x11, or wayland)", pref)
	}
}

// x11Available reports whether display names a usable X11 display. Local
// displays are checked by their Unix socket; remote/TCP displays are trusted.
func x11Available(display string) bool {
	if display == "" {
		return false
	}
	host, rest, ok := strings.Cut(display, ":")
	if !ok || rest == "" {
		return false
	}
	num, _, _ := strings.Cut(rest, ".")
	if num == "" {
		return false
	}
	for _, r := range num {
		if r < '0' || r > '9' {
			return false
		}
	}
	if host != "" && host != "unix" {
		return true
	}
	fi, err := os.Stat("/tmp/.X11-unix/X" + num)
	return err == nil && fi.Mode()&os.ModeSocket != 0
}
