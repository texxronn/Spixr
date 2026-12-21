package cli_test

import (
	"bytes"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"spixr/internal/cli"
	"spixr/internal/config"
)

func ptr[T any](v T) *T { return &v }

func parseOK(t *testing.T, args ...string) cli.Options {
	t.Helper()
	var buf bytes.Buffer
	opts, err := cli.Parse(args, &buf)
	if err != nil {
		t.Fatalf("Parse(%q) error = %v, want nil", args, err)
	}
	if buf.Len() != 0 {
		t.Errorf("Parse(%q) wrote to stderr: %q", args, buf.String())
	}
	return opts
}

func parseErr(t *testing.T, args ...string) error {
	t.Helper()
	var buf bytes.Buffer
	opts, err := cli.Parse(args, &buf)
	if err == nil {
		t.Fatalf("Parse(%q) = %+v, nil error; want error", args, opts)
	}
	if !reflect.DeepEqual(opts, cli.Options{}) {
		t.Errorf("Parse(%q) on error = %+v, want zero Options", args, opts)
	}
	if buf.Len() != 0 {
		t.Errorf("Parse(%q) wrote to stderr on error: %q; errors should be returned instead of dumping flag usage", args, buf.String())
	}
	return err
}

func TestParseNoArgs(t *testing.T) {
	opts := parseOK(t)
	if !reflect.DeepEqual(opts, cli.Options{}) {
		t.Errorf("Parse(no args) = %+v, want zero Options", opts)
	}
}

func TestParsePositional(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want cli.Options
	}{
		{
			name: "relative path",
			args: []string{"photos"},
			want: cli.Options{Path: "photos"},
		},
		{
			name: "absolute path",
			args: []string{"/home/user/Pictures/cat.jpg"},
			want: cli.Options{Path: "/home/user/Pictures/cat.jpg"},
		},
		{
			name: "single dash is a path",
			args: []string{"-"},
			want: cli.Options{Path: "-"},
		},
		{
			name: "flag before path",
			args: []string{"--mode", "random", "photos"},
			want: cli.Options{
				Path:      "photos",
				Overrides: config.Overrides{Mode: ptr("random")},
			},
		},
		{
			name: "flag after path",
			args: []string{"photos", "--mode", "random"},
			want: cli.Options{
				Path:      "photos",
				Overrides: config.Overrides{Mode: ptr("random")},
			},
		},
		{
			name: "flags around path",
			args: []string{"--sort", "modified", "photos", "--info"},
			want: cli.Options{
				Path:      "photos",
				Overrides: config.Overrides{Sort: ptr("modified"), ShowInfo: ptr(true)},
			},
		},
		{
			name: "boolean flag before path",
			args: []string{"--recursive", "photos"},
			want: cli.Options{
				Path:      "photos",
				Overrides: config.Overrides{Recursive: ptr(true)},
			},
		},
		{
			name: "double dash allows dash-prefixed path",
			args: []string{"--", "--weird-name.jpg"},
			want: cli.Options{Path: "--weird-name.jpg"},
		},
		{
			name: "double dash after flags",
			args: []string{"--mode", "random", "--", "-photo.jpg"},
			want: cli.Options{
				Path:      "-photo.jpg",
				Overrides: config.Overrides{Mode: ptr("random")},
			},
		},
		{
			name: "double dash stops flag parsing",
			args: []string{"--recursive", "--", "--mode"},
			want: cli.Options{
				Path:      "--mode",
				Overrides: config.Overrides{Recursive: ptr(true)},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := parseOK(t, tt.args...)
			if !reflect.DeepEqual(opts, tt.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.args, opts, tt.want)
			}
		})
	}
}

func TestParseTooManyPositionals(t *testing.T) {
	tests := [][]string{
		{"a", "b"},
		{"a", "b", "c"},
		{"--mode", "random", "a", "b"},
		{"a", "--info", "b"},
		{"--", "a", "b"},
	}
	for _, args := range tests {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			err := parseErr(t, args...)
			msg := err.Error()
			for _, sub := range []string{"at most one path", "usage", "--help"} {
				if !strings.Contains(msg, sub) {
					t.Errorf("error %q does not contain %q", msg, sub)
				}
			}
		})
	}
}

func TestParseHelp(t *testing.T) {
	helpFlags := [][]string{
		{"-h"},
		{"--help"},
		{"-help"},
		{"--h"},
		{"--help=true"},
		{"-h=true"},
	}
	for _, args := range helpFlags {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var buf bytes.Buffer
			opts, err := cli.Parse(args, &buf)
			if err != nil {
				t.Fatalf("Parse(%q) error = %v, want nil", args, err)
			}
			if !opts.ShowHelp {
				t.Errorf("Parse(%q) ShowHelp = false, want true", args)
			}
			if !reflect.DeepEqual(opts, cli.Options{ShowHelp: true}) {
				t.Errorf("Parse(%q) = %+v, want Options{ShowHelp: true}", args, opts)
			}
			if buf.Len() != 0 {
				t.Errorf("Parse(%q) wrote to stderr: %q; help must print nothing", args, buf.String())
			}
		})
	}

	t.Run("help wins over other arguments", func(t *testing.T) {
		opts := parseOK(t, "--mode", "random", "--help", "a", "b")
		if !reflect.DeepEqual(opts, cli.Options{ShowHelp: true}) {
			t.Errorf("Parse(help with args) = %+v, want Options{ShowHelp: true}", opts)
		}
	})

	t.Run("help false", func(t *testing.T) {
		opts := parseOK(t, "--help=false")
		if !reflect.DeepEqual(opts, cli.Options{}) {
			t.Errorf("Parse(--help=false) = %+v, want zero Options", opts)
		}
	})
}

func TestParseVersion(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want cli.Options
	}{
		{
			name: "double dash",
			args: []string{"--version"},
			want: cli.Options{ShowVersion: true},
		},
		{
			name: "single dash",
			args: []string{"-version"},
			want: cli.Options{ShowVersion: true},
		},
		{
			name: "explicit true",
			args: []string{"--version=true"},
			want: cli.Options{ShowVersion: true},
		},
		{
			name: "explicit false",
			args: []string{"--version=false"},
			want: cli.Options{},
		},
		{
			name: "with path",
			args: []string{"--version", "photos"},
			want: cli.Options{Path: "photos", ShowVersion: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := parseOK(t, tt.args...)
			if !reflect.DeepEqual(opts, tt.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.args, opts, tt.want)
			}
		})
	}
}

func TestParseSingleFlagsPopulateOverrides(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want cli.Options
	}{
		{
			name: "config separate value",
			args: []string{"--config", "/tmp/spixr.toml"},
			want: cli.Options{ConfigPath: "/tmp/spixr.toml"},
		},
		{
			name: "config equals value",
			args: []string{"--config=/tmp/spixr.toml"},
			want: cli.Options{ConfigPath: "/tmp/spixr.toml"},
		},
		{
			name: "init-config",
			args: []string{"--init-config"},
			want: cli.Options{InitConfig: true},
		},
		{
			name: "init-config explicit true",
			args: []string{"--init-config=true"},
			want: cli.Options{InitConfig: true},
		},
		{
			name: "init-config explicit false",
			args: []string{"--init-config=false"},
			want: cli.Options{},
		},
		{
			name: "mode random",
			args: []string{"--mode", "random"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("random")}},
		},
		{
			name: "mode normal",
			args: []string{"--mode", "normal"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("normal")}},
		},
		{
			name: "mode equals form",
			args: []string{"--mode=random"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("random")}},
		},
		{
			name: "mode single dash",
			args: []string{"-mode", "random"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("random")}},
		},
		{
			name: "mode invalid value left to config validation",
			args: []string{"--mode", "bogus"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("bogus")}},
		},
		{
			name: "sort",
			args: []string{"--sort", "modified"},
			want: cli.Options{Overrides: config.Overrides{Sort: ptr("modified")}},
		},
		{
			name: "sort invalid value left to config validation",
			args: []string{"--sort", "bogus"},
			want: cli.Options{Overrides: config.Overrides{Sort: ptr("bogus")}},
		},
		{
			name: "recursive",
			args: []string{"--recursive"},
			want: cli.Options{Overrides: config.Overrides{Recursive: ptr(true)}},
		},
		{
			name: "recursive single dash",
			args: []string{"-recursive"},
			want: cli.Options{Overrides: config.Overrides{Recursive: ptr(true)}},
		},
		{
			name: "recursive explicit true",
			args: []string{"--recursive=true"},
			want: cli.Options{Overrides: config.Overrides{Recursive: ptr(true)}},
		},
		{
			name: "recursive explicit false",
			args: []string{"--recursive=false"},
			want: cli.Options{Overrides: config.Overrides{Recursive: ptr(false)}},
		},
		{
			name: "hidden",
			args: []string{"--hidden"},
			want: cli.Options{Overrides: config.Overrides{IncludeHidden: ptr(true)}},
		},
		{
			name: "hidden explicit false",
			args: []string{"--hidden=false"},
			want: cli.Options{Overrides: config.Overrides{IncludeHidden: ptr(false)}},
		},
		{
			name: "wrap true",
			args: []string{"--wrap"},
			want: cli.Options{Overrides: config.Overrides{Wrap: ptr(true)}},
		},
		{
			name: "wrap explicit true",
			args: []string{"--wrap=true"},
			want: cli.Options{Overrides: config.Overrides{Wrap: ptr(true)}},
		},
		{
			name: "wrap explicit false",
			args: []string{"--wrap=false"},
			want: cli.Options{Overrides: config.Overrides{Wrap: ptr(false)}},
		},
		{
			name: "fullscreen",
			args: []string{"--fullscreen"},
			want: cli.Options{Overrides: config.Overrides{FullscreenOnStart: ptr(true)}},
		},
		{
			name: "fullscreen explicit false",
			args: []string{"--fullscreen=false"},
			want: cli.Options{Overrides: config.Overrides{FullscreenOnStart: ptr(false)}},
		},
		{
			name: "fit-upscale",
			args: []string{"--fit-upscale"},
			want: cli.Options{Overrides: config.Overrides{FitUpscale: ptr(true)}},
		},
		{
			name: "fit-upscale explicit false",
			args: []string{"--fit-upscale=false"},
			want: cli.Options{Overrides: config.Overrides{FitUpscale: ptr(false)}},
		},
		{
			name: "info",
			args: []string{"--info"},
			want: cli.Options{Overrides: config.Overrides{ShowInfo: ptr(true)}},
		},
		{
			name: "info explicit false",
			args: []string{"--info=false"},
			want: cli.Options{Overrides: config.Overrides{ShowInfo: ptr(false)}},
		},
		{
			name: "background raw value",
			args: []string{"--background", "#AABBCC"},
			want: cli.Options{Overrides: config.Overrides{Background: ptr("#AABBCC")}},
		},
		{
			name: "background invalid value left to config validation",
			args: []string{"--background", "nope"},
			want: cli.Options{Overrides: config.Overrides{Background: ptr("nope")}},
		},
		{
			name: "resample",
			args: []string{"--resample", "linear"},
			want: cli.Options{Overrides: config.Overrides{Resample: ptr("linear")}},
		},
		{
			name: "resample invalid value left to config validation",
			args: []string{"--resample", "cubic"},
			want: cli.Options{Overrides: config.Overrides{Resample: ptr("cubic")}},
		},
		{
			name: "prefetch",
			args: []string{"--prefetch", "3"},
			want: cli.Options{Overrides: config.Overrides{PrefetchCount: ptr(3)}},
		},
		{
			name: "prefetch equals form",
			args: []string{"--prefetch=0"},
			want: cli.Options{Overrides: config.Overrides{PrefetchCount: ptr(0)}},
		},
		{
			name: "prefetch negative accepted into override",
			args: []string{"--prefetch", "-1"},
			want: cli.Options{Overrides: config.Overrides{PrefetchCount: ptr(-1)}},
		},
		{
			name: "prefetch out of range accepted into override",
			args: []string{"--prefetch", "99"},
			want: cli.Options{Overrides: config.Overrides{PrefetchCount: ptr(99)}},
		},
		{
			name: "workers",
			args: []string{"--workers", "4"},
			want: cli.Options{Overrides: config.Overrides{DecodeWorkers: ptr(4)}},
		},
		{
			name: "workers out of range accepted into override",
			args: []string{"--workers=0"},
			want: cli.Options{Overrides: config.Overrides{DecodeWorkers: ptr(0)}},
		},
		{
			name: "memory-mb",
			args: []string{"--memory-mb", "512"},
			want: cli.Options{Overrides: config.Overrides{MemoryBudgetMB: ptr(512)}},
		},
		{
			name: "max-megapixels",
			args: []string{"--max-megapixels", "120"},
			want: cli.Options{Overrides: config.Overrides{MaxImageMegapixels: ptr(120)}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := parseOK(t, tt.args...)
			if !reflect.DeepEqual(opts, tt.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.args, opts, tt.want)
			}
		})
	}
}

func TestParseCombinedFlags(t *testing.T) {
	args := []string{
		"--config", "/tmp/spixr.toml",
		"--init-config",
		"--version",
		"--mode", "random",
		"--sort", "size",
		"--recursive",
		"--hidden",
		"--wrap=false",
		"--fullscreen",
		"--fit-upscale",
		"--info",
		"--background", "#112233",
		"--resample", "nearest",
		"--prefetch", "2",
		"--workers", "3",
		"--memory-mb", "1024",
		"--max-megapixels", "120",
		"photos",
	}
	want := cli.Options{
		Path:        "photos",
		ConfigPath:  "/tmp/spixr.toml",
		InitConfig:  true,
		ShowVersion: true,
		Overrides: config.Overrides{
			Mode:               ptr("random"),
			Sort:               ptr("size"),
			Recursive:          ptr(true),
			IncludeHidden:      ptr(true),
			Wrap:               ptr(false),
			FullscreenOnStart:  ptr(true),
			FitUpscale:         ptr(true),
			ShowInfo:           ptr(true),
			Background:         ptr("#112233"),
			Resample:           ptr("nearest"),
			PrefetchCount:      ptr(2),
			DecodeWorkers:      ptr(3),
			MemoryBudgetMB:     ptr(1024),
			MaxImageMegapixels: ptr(120),
		},
	}
	opts := parseOK(t, args...)
	if !reflect.DeepEqual(opts, want) {
		t.Errorf("Parse(combined) = %+v, want %+v", opts, want)
	}
}

func TestParseRepeatedFlagsLastWins(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want cli.Options
	}{
		{
			name: "mode",
			args: []string{"--mode", "normal", "--mode", "random"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("random")}},
		},
		{
			name: "boolean on then off",
			args: []string{"--recursive", "--recursive=false"},
			want: cli.Options{Overrides: config.Overrides{Recursive: ptr(false)}},
		},
		{
			name: "wrap off then on",
			args: []string{"--wrap=false", "--wrap"},
			want: cli.Options{Overrides: config.Overrides{Wrap: ptr(true)}},
		},
		{
			name: "config",
			args: []string{"--config", "a.toml", "--config", "b.toml"},
			want: cli.Options{ConfigPath: "b.toml"},
		},
		{
			name: "int",
			args: []string{"--prefetch", "1", "--prefetch", "5"},
			want: cli.Options{Overrides: config.Overrides{PrefetchCount: ptr(5)}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := parseOK(t, tt.args...)
			if !reflect.DeepEqual(opts, tt.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.args, opts, tt.want)
			}
		})
	}
}

func TestParseRandomAlias(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want cli.Options
	}{
		{
			name: "random",
			args: []string{"--random"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("random")}},
		},
		{
			name: "random explicit true",
			args: []string{"--random=true"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("random")}},
		},
		{
			name: "random explicit false selects normal",
			args: []string{"--random=false"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("normal")}},
		},
		{
			name: "mode random plus random agree",
			args: []string{"--mode", "random", "--random"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("random")}},
		},
		{
			name: "random then mode random agree",
			args: []string{"--random", "--mode=random"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("random")}},
		},
		{
			name: "mode normal plus random=false agree",
			args: []string{"--mode", "normal", "--random=false"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("normal")}},
		},
		{
			name: "random=false then mode normal agree",
			args: []string{"--random=false", "--mode=normal"},
			want: cli.Options{Overrides: config.Overrides{Mode: ptr("normal")}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := parseOK(t, tt.args...)
			if !reflect.DeepEqual(opts, tt.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.args, opts, tt.want)
			}
		})
	}

	conflicts := []struct {
		name string
		args []string
	}{
		{"mode normal plus random", []string{"--mode", "normal", "--random"}},
		{"random then mode normal", []string{"--random", "--mode", "normal"}},
		{"mode random plus random=false", []string{"--mode", "random", "--random=false"}},
		{"random=false then mode random", []string{"--random=false", "--mode", "random"}},
		{"unknown mode plus random", []string{"--mode", "bogus", "--random"}},
		{"unknown mode plus random=false", []string{"--mode", "bogus", "--random=false"}},
		{"last mode disagrees", []string{"--mode", "normal", "--mode", "random", "--random=false"}},
		{"last random disagrees", []string{"--mode", "normal", "--random=false", "--random"}},
	}
	for _, tt := range conflicts {
		t.Run("conflict/"+tt.name, func(t *testing.T) {
			err := parseErr(t, tt.args...)
			msg := err.Error()
			for _, sub := range []string{"conflict", "--mode", "--random"} {
				if !strings.Contains(msg, sub) {
					t.Errorf("error %q does not contain %q", msg, sub)
				}
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		contains []string
	}{
		{
			name:     "unknown long flag",
			args:     []string{"--bogus"},
			contains: []string{"bogus"},
		},
		{
			name:     "unknown short flag",
			args:     []string{"-x"},
			contains: []string{"x"},
		},
		{
			name:     "missing mode value",
			args:     []string{"--mode"},
			contains: []string{"mode"},
		},
		{
			name:     "missing config value",
			args:     []string{"--config"},
			contains: []string{"config"},
		},
		{
			name:     "missing prefetch value",
			args:     []string{"--prefetch"},
			contains: []string{"prefetch"},
		},
		{
			name:     "invalid int",
			args:     []string{"--prefetch", "abc"},
			contains: []string{"prefetch", "abc"},
		},
		{
			name:     "invalid int equals form",
			args:     []string{"--workers=1.5"},
			contains: []string{"workers", "1.5"},
		},
		{
			name:     "invalid bool",
			args:     []string{"--recursive=maybe"},
			contains: []string{"recursive", "maybe"},
		},
		{
			name:     "invalid wrap bool",
			args:     []string{"--wrap=yes"},
			contains: []string{"wrap", "yes"},
		},
		{
			name:     "malformed triple dash",
			args:     []string{"---x"},
			contains: []string{"bad flag syntax"},
		},
		{
			name:     "bad flag syntax",
			args:     []string{"-=x"},
			contains: []string{"bad flag syntax"},
		},
		{
			name:     "unknown flag after path",
			args:     []string{"photos", "--bogus"},
			contains: []string{"bogus"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := parseErr(t, tt.args...)
			msg := err.Error()
			for _, sub := range tt.contains {
				if !strings.Contains(msg, sub) {
					t.Errorf("error %q does not contain %q", msg, sub)
				}
			}
		})
	}
}

func TestParseNilStderr(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		opts, err := cli.Parse([]string{"--mode", "random", "photos"}, nil)
		if err != nil {
			t.Fatalf("Parse() error = %v, want nil", err)
		}
		if opts.Path != "photos" || opts.Overrides.Mode == nil || *opts.Overrides.Mode != "random" {
			t.Errorf("Parse() = %+v", opts)
		}
	})

	t.Run("error", func(t *testing.T) {
		if _, err := cli.Parse([]string{"--bogus"}, nil); err == nil {
			t.Error("Parse(--bogus, nil) = nil error, want error")
		}
	})
}

func TestParseDoesNotShareStateAcrossCalls(t *testing.T) {
	first := parseOK(t, "--recursive", "--mode", "random", "photos")
	if first.Overrides.Recursive == nil || !*first.Overrides.Recursive {
		t.Fatalf("first Parse() = %+v, want Recursive=true", first)
	}
	second := parseOK(t)
	if !reflect.DeepEqual(second, cli.Options{}) {
		t.Errorf("second Parse(no args) = %+v, want zero Options (state leaked from first call)", second)
	}
	// Mutating the first result must not affect later parses.
	*first.Overrides.Mode = "mutated"
	third := parseOK(t, "--mode", "normal")
	if third.Overrides.Mode == nil || *third.Overrides.Mode != "normal" {
		t.Errorf("third Parse() = %+v, want Mode=normal", third)
	}
}

func TestParseHeadless(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want cli.Options
	}{
		{
			name: "bare",
			args: []string{"--headless"},
			want: cli.Options{Headless: true},
		},
		{
			name: "single dash bare",
			args: []string{"-headless"},
			want: cli.Options{Headless: true},
		},
		{
			name: "explicit true",
			args: []string{"--headless=true"},
			want: cli.Options{Headless: true},
		},
		{
			name: "explicit token",
			args: []string{"--headless=token"},
			want: cli.Options{
				Headless:     true,
				HeadlessMode: "token",
				Overrides:    config.Overrides{WebMode: ptr("token")},
			},
		},
		{
			name: "explicit open",
			args: []string{"--headless=open"},
			want: cli.Options{
				Headless:     true,
				HeadlessMode: "open",
				Overrides:    config.Overrides{WebMode: ptr("open")},
			},
		},
		{
			name: "single dash open",
			args: []string{"-headless=open"},
			want: cli.Options{
				Headless:     true,
				HeadlessMode: "open",
				Overrides:    config.Overrides{WebMode: ptr("open")},
			},
		},
		{
			name: "explicit false",
			args: []string{"--headless=false"},
			want: cli.Options{},
		},
		{
			name: "bare with path",
			args: []string{"--headless", "~/Pictures"},
			want: cli.Options{Path: "~/Pictures", Headless: true},
		},
		{
			name: "open with path",
			args: []string{"--headless=open", "~/Pictures"},
			want: cli.Options{
				Path:         "~/Pictures",
				Headless:     true,
				HeadlessMode: "open",
				Overrides:    config.Overrides{WebMode: ptr("open")},
			},
		},
		{
			name: "false overrides previous mode",
			args: []string{"--headless=open", "--headless=false"},
			want: cli.Options{},
		},
		{
			name: "mode after false",
			args: []string{"--headless=false", "--headless=token"},
			want: cli.Options{
				Headless:     true,
				HeadlessMode: "token",
				Overrides:    config.Overrides{WebMode: ptr("token")},
			},
		},
		{
			name: "bare clears previous mode",
			args: []string{"--headless=open", "--headless"},
			want: cli.Options{Headless: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := parseOK(t, tt.args...)
			if !reflect.DeepEqual(opts, tt.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.args, opts, tt.want)
			}
		})
	}
}

func TestParseHeadlessErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		contains []string
	}{
		{
			name:     "invalid mode",
			args:     []string{"--headless=maybe"},
			contains: []string{"headless", "maybe"},
		},
		{
			name:     "empty value",
			args:     []string{"--headless="},
			contains: []string{"headless"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := parseErr(t, tt.args...)
			msg := err.Error()
			for _, sub := range tt.contains {
				if !strings.Contains(msg, sub) {
					t.Errorf("error %q does not contain %q", msg, sub)
				}
			}
		})
	}
}

func TestParseWebFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want cli.Options
	}{
		{
			name: "bind separate value",
			args: []string{"--web-bind", "0.0.0.0"},
			want: cli.Options{Overrides: config.Overrides{WebBind: ptr("0.0.0.0")}},
		},
		{
			name: "bind equals value",
			args: []string{"--web-bind=::1"},
			want: cli.Options{Overrides: config.Overrides{WebBind: ptr("::1")}},
		},
		{
			name: "port",
			args: []string{"--web-port", "8080"},
			want: cli.Options{Overrides: config.Overrides{WebPort: ptr(8080)}},
		},
		{
			name: "port equals form accepts out of range for config validation",
			args: []string{"--web-port=0"},
			want: cli.Options{Overrides: config.Overrides{WebPort: ptr(0)}},
		},
		{
			name: "port negative consumes next argument",
			args: []string{"--web-port", "-1"},
			want: cli.Options{Overrides: config.Overrides{WebPort: ptr(-1)}},
		},
		{
			name: "public url raw value",
			args: []string{"--web-public-url", "https://photos.example.com/"},
			want: cli.Options{Overrides: config.Overrides{WebPublicURL: ptr("https://photos.example.com/")}},
		},
		{
			name: "single web root",
			args: []string{"--web-root", "~/Pictures"},
			want: cli.Options{Overrides: config.Overrides{WebRoots: ptr([]string{"~/Pictures"})}},
		},
		{
			name: "repeated web roots keep order",
			args: []string{"--web-root", "~/Pictures", "--web-root=/srv/photos", "--web-root", "~/Pictures"},
			want: cli.Options{Overrides: config.Overrides{WebRoots: ptr([]string{"~/Pictures", "/srv/photos", "~/Pictures"})}},
		},
		{
			name: "combined headless flags",
			args: []string{
				"--headless=open",
				"--web-bind", "127.0.0.1",
				"--web-port=8080",
				"--web-public-url", "https://photos.example.com/",
				"--web-root", "~/Pictures",
				"--web-root", "/srv/photos",
				"~/Pictures",
			},
			want: cli.Options{
				Path:         "~/Pictures",
				Headless:     true,
				HeadlessMode: "open",
				Overrides: config.Overrides{
					WebMode:      ptr("open"),
					WebBind:      ptr("127.0.0.1"),
					WebPort:      ptr(8080),
					WebPublicURL: ptr("https://photos.example.com/"),
					WebRoots:     ptr([]string{"~/Pictures", "/srv/photos"}),
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := parseOK(t, tt.args...)
			if !reflect.DeepEqual(opts, tt.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.args, opts, tt.want)
			}
		})
	}
}

func TestParseWebFlagErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		contains []string
	}{
		{
			name:     "missing bind value",
			args:     []string{"--web-bind"},
			contains: []string{"web-bind"},
		},
		{
			name:     "invalid port",
			args:     []string{"--web-port", "abc"},
			contains: []string{"web-port", "abc"},
		},
		{
			name:     "missing port value",
			args:     []string{"--web-port"},
			contains: []string{"web-port"},
		},
		{
			name:     "missing public url value",
			args:     []string{"--web-public-url"},
			contains: []string{"web-public-url"},
		},
		{
			name:     "missing web root value",
			args:     []string{"--web-root"},
			contains: []string{"web-root"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := parseErr(t, tt.args...)
			msg := err.Error()
			for _, sub := range tt.contains {
				if !strings.Contains(msg, sub) {
					t.Errorf("error %q does not contain %q", msg, sub)
				}
			}
		})
	}
}

func TestParseWebRootsDoNotShareStateAcrossCalls(t *testing.T) {
	first := parseOK(t, "--web-root", "~/Pictures", "--web-root", "/srv/photos")
	if first.Overrides.WebRoots == nil || len(*first.Overrides.WebRoots) != 2 {
		t.Fatalf("first Parse() = %+v, want two web roots", first)
	}
	second := parseOK(t, "--web-root", "/only")
	if !reflect.DeepEqual(*second.Overrides.WebRoots, []string{"/only"}) {
		t.Errorf("second Parse() WebRoots = %q, want [/only]", *second.Overrides.WebRoots)
	}
	*first.Overrides.WebRoots = append(*first.Overrides.WebRoots, "/extra")
	third := parseOK(t, "--web-root", "/only")
	if !reflect.DeepEqual(*third.Overrides.WebRoots, []string{"/only"}) {
		t.Errorf("third Parse() WebRoots = %q, want [/only] (state leaked)", *third.Overrides.WebRoots)
	}
}

func TestCLIHeadlessOverridesFlowIntoConfigApply(t *testing.T) {
	opts := parseOK(t,
		"--headless=open",
		"--web-bind", "0.0.0.0",
		"--web-port", "8080",
		"--web-public-url", "https://photos.example.com/",
		"--web-root", "~/Pictures",
		"--web-root", "/srv/photos",
		"photos",
	)
	cfg, warnings := config.Apply(config.Default(), opts.Overrides)
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	want := config.WebConfig{
		Mode:      "open",
		Bind:      "0.0.0.0",
		Port:      8080,
		PublicURL: "https://photos.example.com",
		Roots:     []string{"~/Pictures", "/srv/photos"},
	}
	if !reflect.DeepEqual(cfg.Web, want) {
		t.Errorf("merged Web = %+v, want %+v", cfg.Web, want)
	}
}

func TestUsage(t *testing.T) {
	usage := cli.Usage()
	if usage == "" {
		t.Fatal("Usage() is empty")
	}
	if !strings.HasSuffix(usage, "\n") {
		t.Error("Usage() does not end with a newline")
	}
	if strings.Contains(usage, "```") {
		t.Error("Usage() must not contain code fences")
	}
	if usage != cli.Usage() {
		t.Error("Usage() is not deterministic")
	}
	if regexp.MustCompile(`\b\d+\.\d+\.\d+\b`).MatchString(usage) {
		t.Error("Usage() appears to contain a baked-in version number")
	}

	mustContain := []string{
		"spixr",
		"spixr [OPTIONS] [PATH]",
		"--config",
		"--init-config",
		"--version",
		"--help",
		"-h",
		"--mode",
		"--random",
		"--sort",
		"--recursive",
		"--hidden",
		"--wrap",
		"--fullscreen",
		"--fit-upscale",
		"--info",
		"--background",
		"--resample",
		"--prefetch",
		"--workers",
		"--memory-mb",
		"--max-megapixels",
		"--headless",
		"--web-bind",
		"--web-port",
		"--web-public-url",
		"--web-root",
		"[web]",
		"$XDG_CONFIG_HOME/spixr/config.toml",
		"~/.config/spixr/config.toml",
		"press ? in app",
		"EXAMPLES",
		"spixr --init-config",
		"spixr --headless ~/Pictures",
		"spixr --headless=open --web-port 8080 ~/Pictures",
	}
	for _, sub := range mustContain {
		if !strings.Contains(usage, sub) {
			t.Errorf("Usage() does not contain %q", sub)
		}
	}
}

func TestCLIOverridesFlowIntoConfigApply(t *testing.T) {
	opts := parseOK(t,
		"--mode", "random",
		"--sort", "size",
		"--recursive=false",
		"--wrap=false",
		"--background", "#ABC",
		"--prefetch", "99",
		"photos",
	)
	cfg, warnings := config.Apply(config.Default(), opts.Overrides)
	if cfg.Mode != "random" || cfg.Sort != "size" || cfg.Recursive || cfg.Wrap {
		t.Errorf("merged config = %+v", cfg)
	}
	if cfg.Background != "#aabbcc" {
		t.Errorf("Background = %q, want #aabbcc", cfg.Background)
	}
	if cfg.PrefetchCount != 1 {
		t.Errorf("PrefetchCount = %d, want fallback default 1", cfg.PrefetchCount)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "--prefetch") {
		t.Errorf("warnings = %v, want one warning about --prefetch", warnings)
	}
}
