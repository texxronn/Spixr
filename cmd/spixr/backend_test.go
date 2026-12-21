package main

import (
	"os"
	"testing"
)

func TestX11Available(t *testing.T) {
	tests := []struct {
		display string
		want    bool
	}{
		{"", false},
		{"host", false},
		{":", false},
		{":.0", false},
		{":abc", false},
		{":12x", false},
		{":98765", false}, // no such local socket
		{"unix:98765", false},
		{"example.com:0", true},
		{"localhost:10.0", true},
		{"127.0.0.1:0", true},
	}
	for _, tc := range tests {
		if got := x11Available(tc.display); got != tc.want {
			t.Errorf("x11Available(%q) = %v, want %v", tc.display, got, tc.want)
		}
	}
}

func TestConfigureBackend(t *testing.T) {
	tests := []struct {
		name        string
		pref        string
		display     string
		wayland     string
		wantErr     bool
		wantWayland string
	}{
		{name: "auto no display uses wayland", pref: "", display: "", wayland: "wayland-0", wantWayland: "wayland-0"},
		{name: "auto missing local x socket keeps wayland", pref: "auto", display: ":98765", wayland: "wayland-0", wantWayland: "wayland-0"},
		{name: "auto remote x preferred over wayland", pref: "auto", display: "localhost:10.0", wayland: "wayland-0", wantWayland: ""},
		{name: "auto without wayland", pref: "", display: "localhost:10.0", wayland: "", wantWayland: ""},
		{name: "forced wayland", pref: "wayland", display: "localhost:10.0", wayland: "wayland-0", wantWayland: "wayland-0"},
		{name: "forced wayland requires display", pref: "WAYLAND", display: "", wayland: "", wantErr: true},
		{name: "forced x11", pref: "X11", display: "localhost:10.0", wayland: "wayland-0", wantWayland: ""},
		{name: "forced x11 requires display", pref: "x11", display: "", wayland: "wayland-0", wantErr: true},
		{name: "unknown value", pref: "mir", display: "", wayland: "", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SPIXR_BACKEND", tc.pref)
			t.Setenv("DISPLAY", tc.display)
			t.Setenv("WAYLAND_DISPLAY", tc.wayland)

			err := configureBackend()
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("configureBackend() error: %v", err)
			}
			if got := os.Getenv("WAYLAND_DISPLAY"); got != tc.wantWayland {
				t.Fatalf("WAYLAND_DISPLAY = %q, want %q", got, tc.wantWayland)
			}
		})
	}
}
