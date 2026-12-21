package config_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"spixr/internal/config"
)

func ptr[T any](v T) *T { return &v }

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestDefault(t *testing.T) {
	want := config.Config{
		StartDir:           "~/Pictures",
		Mode:               "normal",
		Sort:               "natural",
		Recursive:          false,
		IncludeHidden:      false,
		Wrap:               true,
		FullscreenOnStart:  false,
		FitUpscale:         false,
		Background:         "#12141a",
		Resample:           "auto",
		ShowInfo:           false,
		PrefetchCount:      1,
		DecodeWorkers:      1,
		MemoryBudgetMB:     64,
		MaxImageMegapixels: 80,
	}
	got := config.Default()
	if got != want {
		t.Fatalf("Default() = %+v, want %+v", got, want)
	}
	if again := config.Default(); again != want {
		t.Fatalf("second Default() = %+v, want %+v", again, want)
	}
}

func TestDefaultTOMLParsesToDefault(t *testing.T) {
	text := config.DefaultTOML()
	if text == "" {
		t.Fatal("DefaultTOML() is empty")
	}
	if !strings.HasSuffix(text, "\n") {
		t.Error("DefaultTOML() does not end with a newline")
	}
	if !strings.Contains(text, "#") {
		t.Error("DefaultTOML() should contain explanatory comments")
	}

	var decoded config.Config
	md, err := toml.Decode(text, &decoded)
	if err != nil {
		t.Fatalf("DefaultTOML() does not parse: %v", err)
	}
	if undecoded := md.Undecoded(); len(undecoded) != 0 {
		t.Errorf("DefaultTOML() has undecoded keys: %v", undecoded)
	}
	if want := config.Default(); decoded != want {
		t.Errorf("decoded DefaultTOML() = %+v, want %+v", decoded, want)
	}

	// The generated file must also load cleanly through Load.
	dir := t.TempDir()
	path := writeFile(t, dir, "config.toml", text)
	got, warnings, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(DefaultTOML file): %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("Load(DefaultTOML file) warnings = %v, want none", warnings)
	}
	if want := config.Default(); got != want {
		t.Errorf("Load(DefaultTOML file) = %+v, want %+v", got, want)
	}
}

func TestConfigPath(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG_CONFIG_HOME semantics are Linux-specific")
	}

	t.Run("XDG_CONFIG_HOME", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		got, err := config.ConfigPath()
		if err != nil {
			t.Fatalf("ConfigPath(): %v", err)
		}
		want := filepath.Join(dir, "spixr", "config.toml")
		if got != want {
			t.Errorf("ConfigPath() = %q, want %q", got, want)
		}
	})

	t.Run("HOME fallback", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("HOME", home)
		got, err := config.ConfigPath()
		if err != nil {
			t.Fatalf("ConfigPath(): %v", err)
		}
		want := filepath.Join(home, ".config", "spixr", "config.toml")
		if got != want {
			t.Errorf("ConfigPath() = %q, want %q", got, want)
		}
	})

	t.Run("relative XDG_CONFIG_HOME", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", "relative/config")
		if _, err := config.ConfigPath(); err == nil {
			t.Error("ConfigPath() with relative XDG_CONFIG_HOME: got nil error, want error")
		}
	})
}

func TestLoadMissing(t *testing.T) {
	t.Run("default path missing", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		got, warnings, err := config.Load("")
		if err != nil {
			t.Fatalf("Load(\"\") = error %v, want nil", err)
		}
		if len(warnings) != 0 {
			t.Errorf("Load(\"\") warnings = %v, want none", warnings)
		}
		if want := config.Default(); got != want {
			t.Errorf("Load(\"\") = %+v, want %+v", got, want)
		}
	})

	t.Run("explicit path missing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "nope.toml")
		got, warnings, err := config.Load(path)
		if err == nil {
			t.Fatal("Load(missing explicit path) = nil error, want error")
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Load(missing explicit path) error %v does not wrap fs.ErrNotExist", err)
		}
		if !strings.Contains(err.Error(), path) {
			t.Errorf("error %q does not mention path %q", err, path)
		}
		if len(warnings) != 0 {
			t.Errorf("warnings = %v, want none", warnings)
		}
		if want := config.Default(); got != want {
			t.Errorf("config = %+v, want defaults %+v", got, want)
		}
	})
}

func TestLoadKeepsDefaultsAndAppliesValues(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "config.toml", `
start_dir = "/srv/photos"
mode = "random"
sort = "size"
recursive = true
include_hidden = true
wrap = false
fullscreen_on_start = true
fit_upscale = true
background = "#ABC"
resample = "nearest"
show_info = true
prefetch_count = 0
decode_workers = 4
memory_budget_mb = 4096
max_image_megapixels = 1000
`)
	got, warnings, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("Load() warnings = %v, want none", warnings)
	}
	want := config.Config{
		StartDir:           "/srv/photos",
		Mode:               "random",
		Sort:               "size",
		Recursive:          true,
		IncludeHidden:      true,
		Wrap:               false,
		FullscreenOnStart:  true,
		FitUpscale:         true,
		Background:         "#ABC", // Load does not normalize; Validate/Apply do.
		Resample:           "nearest",
		ShowInfo:           true,
		PrefetchCount:      0,
		DecodeWorkers:      4,
		MemoryBudgetMB:     4096,
		MaxImageMegapixels: 1000,
	}
	if got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}

	// A partial file keeps every omitted default, notably wrap = true.
	partial := writeFile(t, dir, "partial.toml", "mode = \"random\"\nprefetch_count = 3\n")
	got, warnings, err = config.Load(partial)
	if err != nil {
		t.Fatalf("Load(partial): %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("Load(partial) warnings = %v, want none", warnings)
	}
	want = config.Default()
	want.Mode = "random"
	want.PrefetchCount = 3
	if got != want {
		t.Errorf("Load(partial) = %+v, want %+v", got, want)
	}
}

func TestLoadDoesNotValidateSemantically(t *testing.T) {
	path := writeFile(t, t.TempDir(), "config.toml", `
mode = "bogus"
prefetch_count = 99
background = "not-a-colour"
`)
	got, warnings, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("Load() warnings = %v, want none (semantic validation belongs to Validate/Apply)", warnings)
	}
	if got.Mode != "bogus" || got.PrefetchCount != 99 || got.Background != "not-a-colour" {
		t.Errorf("Load() = %+v, want raw decoded invalid values preserved", got)
	}

	fixed, vw := config.Validate(got)
	if len(vw) != 3 {
		t.Errorf("Validate() warnings = %v, want 3", vw)
	}
	if want := config.Default(); fixed != want {
		t.Errorf("Validate(loaded) = %+v, want defaults %+v", fixed, want)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"syntax error", "mode = \n"},
		{"unterminated string", "mode = \"random\n"},
		{"unclosed table", "[broken\n"},
		{"type error string as int", "prefetch_count = \"many\"\n"},
		{"type error int as string", "mode = 3\n"},
		{"type error int as bool", "wrap = 1\n"},
		{"type error array as string", "sort = [\"name\"]\n"},
		{"duplicate key", "mode = \"normal\"\nmode = \"random\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeFile(t, t.TempDir(), "config.toml", tt.content)
			got, warnings, err := config.Load(path)
			if err == nil {
				t.Fatal("Load() = nil error, want error")
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("error %q does not mention path %q", err, path)
			}
			if len(warnings) != 0 {
				t.Errorf("warnings = %v, want none", warnings)
			}
			if want := config.Default(); got != want {
				t.Errorf("config on error = %+v, want defaults %+v", got, want)
			}
		})
	}
}

func TestLoadUnknownKeys(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		warnings []string
		check    func(t *testing.T, cfg config.Config)
	}{
		{
			name:     "single unknown key",
			content:  "foo = 1\n",
			warnings: []string{`unknown config key "foo"`},
		},
		{
			name:     "multiple unknown keys in file order",
			content:  "alpha = 1\nmode = \"random\"\nbeta = \"x\"\n",
			warnings: []string{`unknown config key "alpha"`, `unknown config key "beta"`},
			check: func(t *testing.T, cfg config.Config) {
				t.Helper()
				if cfg.Mode != "random" {
					t.Errorf("Mode = %q, want random", cfg.Mode)
				}
			},
		},
		{
			name:     "unknown nested table reports top-level key once",
			content:  "mode = \"random\"\n\n[extra]\nfoo = 1\nbar = 2\n",
			warnings: []string{`unknown config key "extra"`},
			check: func(t *testing.T, cfg config.Config) {
				t.Helper()
				if cfg.Mode != "random" {
					t.Errorf("Mode = %q, want random", cfg.Mode)
				}
			},
		},
		{
			name:     "unknown inline table reports top-level key once",
			content:  "extra = { a = 1, b = \"two\" }\n",
			warnings: []string{`unknown config key "extra"`},
		},
		{
			name:     "unknown dotted key reports full path",
			content:  "extra.foo = 1\n",
			warnings: []string{`unknown config key "extra.foo"`},
		},
		{
			name:     "unknown array of tables reports top-level key once",
			content:  "[[extra]]\nfoo = 1\n[[extra]]\nfoo = 2\n",
			warnings: []string{`unknown config key "extra"`},
		},
		{
			name:     "mix of unknown forms",
			content:  "mode = \"random\"\nextra.foo = 1\n[tool]\nx = 1\n",
			warnings: []string{`unknown config key "extra.foo"`, `unknown config key "tool"`},
		},
		{
			name:     "no unknown keys",
			content:  "mode = \"random\"\n",
			warnings: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeFile(t, t.TempDir(), "config.toml", tt.content)
			cfg, warnings, err := config.Load(path)
			if err != nil {
				t.Fatalf("Load() error = %v, want nil (unknown keys are warnings)", err)
			}
			if !slices.Equal(warnings, tt.warnings) {
				t.Errorf("warnings = %q, want %q", warnings, tt.warnings)
			}
			if tt.check != nil {
				tt.check(t, cfg)
			}
		})
	}
}

func TestValidateEnums(t *testing.T) {
	type enumField struct {
		name    string
		key     string
		def     string
		valid   []string
		invalid []string
		get     func(config.Config) string
		set     func(*config.Config, string)
	}
	fields := []enumField{
		{
			name:    "mode",
			key:     "mode",
			def:     "normal",
			valid:   []string{"normal", "random"},
			invalid: []string{"", "Normal", "RANDOM", "bogus", " random"},
			get:     func(c config.Config) string { return c.Mode },
			set:     func(c *config.Config, v string) { c.Mode = v },
		},
		{
			name:    "sort",
			key:     "sort",
			def:     "natural",
			valid:   []string{"natural", "name", "modified", "ctime", "ctime-oldest", "size"},
			invalid: []string{"", "Natural", "date", "bogus"},
			get:     func(c config.Config) string { return c.Sort },
			set:     func(c *config.Config, v string) { c.Sort = v },
		},
		{
			name:    "resample",
			key:     "resample",
			def:     "auto",
			valid:   []string{"auto", "linear", "nearest"},
			invalid: []string{"", "Auto", "cubic", "lanczos"},
			get:     func(c config.Config) string { return c.Resample },
			set:     func(c *config.Config, v string) { c.Resample = v },
		},
	}
	for _, f := range fields {
		for _, v := range f.valid {
			t.Run(f.name+"/valid/"+v, func(t *testing.T) {
				cfg := config.Default()
				f.set(&cfg, v)
				got, warnings := config.Validate(cfg)
				if len(warnings) != 0 {
					t.Errorf("warnings = %v, want none", warnings)
				}
				if f.get(got) != v {
					t.Errorf("%s = %q, want %q", f.name, f.get(got), v)
				}
			})
		}
		for _, v := range f.invalid {
			t.Run(f.name+"/invalid/"+v, func(t *testing.T) {
				cfg := config.Default()
				f.set(&cfg, v)
				got, warnings := config.Validate(cfg)
				if f.get(got) != f.def {
					t.Errorf("%s = %q, want default %q", f.name, f.get(got), f.def)
				}
				if len(warnings) != 1 {
					t.Fatalf("warnings = %v, want exactly 1", warnings)
				}
				w := warnings[0]
				for _, sub := range []string{f.key, `"` + v + `"`, "using default", `"` + f.def + `"`, "in config"} {
					if !strings.Contains(w, sub) {
						t.Errorf("warning %q does not contain %q", w, sub)
					}
				}
			})
		}
	}
}

func TestValidateBackground(t *testing.T) {
	valid := []struct {
		in, want string
	}{
		{"#abc", "#aabbcc"},
		{"#ABC", "#aabbcc"},
		{"#a1B", "#aa11bb"},
		{"#AbCdEf", "#abcdef"},
		{"#000000", "#000000"},
		{"#12141a", "#12141a"},
		{"#FFFFFF", "#ffffff"},
	}
	for _, tt := range valid {
		t.Run("valid/"+tt.in, func(t *testing.T) {
			cfg := config.Default()
			cfg.Background = tt.in
			got, warnings := config.Validate(cfg)
			if len(warnings) != 0 {
				t.Errorf("warnings = %v, want none", warnings)
			}
			if got.Background != tt.want {
				t.Errorf("Background = %q, want %q", got.Background, tt.want)
			}
			want := cfg
			want.Background = tt.want
			if got != want {
				t.Errorf("Validate() = %+v, want %+v", got, want)
			}
		})
	}

	invalid := []string{
		"",
		"12141a",
		"#",
		"#12",
		"#1234",
		"#12345",
		"#1234567",
		"#ggg",
		"#12345g",
		"#12 456",
		" #fff",
		"#fff ",
		"#12345\n",
		"#-12345",
	}
	for _, in := range invalid {
		t.Run("invalid/"+strings.ReplaceAll(in, "\n", `\n`), func(t *testing.T) {
			cfg := config.Default()
			cfg.Background = in
			got, warnings := config.Validate(cfg)
			if got.Background != "#12141a" {
				t.Errorf("Background = %q, want default #12141a", got.Background)
			}
			if len(warnings) != 1 {
				t.Fatalf("warnings = %v, want exactly 1", warnings)
			}
			w := warnings[0]
			for _, sub := range []string{"background", "using default", `"#12141a"`, "in config"} {
				if !strings.Contains(w, sub) {
					t.Errorf("warning %q does not contain %q", w, sub)
				}
			}
		})
	}
}

func TestValidateStartDir(t *testing.T) {
	for _, empty := range []string{"", "   ", "\t\n"} {
		t.Run("empty/"+strings.ReplaceAll(empty, "\n", `\n`), func(t *testing.T) {
			cfg := config.Default()
			cfg.StartDir = empty
			got, warnings := config.Validate(cfg)
			if got.StartDir != "~/Pictures" {
				t.Errorf("StartDir = %q, want ~/Pictures", got.StartDir)
			}
			if len(warnings) != 1 {
				t.Fatalf("warnings = %v, want exactly 1", warnings)
			}
			for _, sub := range []string{"start_dir", "using default", `"~/Pictures"`, "in config"} {
				if !strings.Contains(warnings[0], sub) {
					t.Errorf("warning %q does not contain %q", warnings[0], sub)
				}
			}
		})
	}

	for _, valid := range []string{"/", "~", "~/Photos", "/abs/path", "relative/dir", "dir with spaces"} {
		t.Run("valid/"+valid, func(t *testing.T) {
			cfg := config.Default()
			cfg.StartDir = valid
			got, warnings := config.Validate(cfg)
			if len(warnings) != 0 {
				t.Errorf("warnings = %v, want none", warnings)
			}
			if got.StartDir != valid {
				t.Errorf("StartDir = %q, want %q", got.StartDir, valid)
			}
		})
	}
}

func TestValidateIntRanges(t *testing.T) {
	type intField struct {
		name string
		key  string
		def  int
		min  int
		max  int
		get  func(config.Config) int
		set  func(*config.Config, int)
	}
	fields := []intField{
		{
			name: "prefetch_count", key: "prefetch_count", def: 1, min: 0, max: 8,
			get: func(c config.Config) int { return c.PrefetchCount },
			set: func(c *config.Config, v int) { c.PrefetchCount = v },
		},
		{
			name: "decode_workers", key: "decode_workers", def: 1, min: 1, max: 4,
			get: func(c config.Config) int { return c.DecodeWorkers },
			set: func(c *config.Config, v int) { c.DecodeWorkers = v },
		},
		{
			name: "memory_budget_mb", key: "memory_budget_mb", def: 64, min: 32, max: 4096,
			get: func(c config.Config) int { return c.MemoryBudgetMB },
			set: func(c *config.Config, v int) { c.MemoryBudgetMB = v },
		},
		{
			name: "max_image_megapixels", key: "max_image_megapixels", def: 80, min: 1, max: 1000,
			get: func(c config.Config) int { return c.MaxImageMegapixels },
			set: func(c *config.Config, v int) { c.MaxImageMegapixels = v },
		},
	}
	for _, f := range fields {
		validValues := []int{f.min, f.max, (f.min + f.max) / 2}
		for _, v := range validValues {
			t.Run(f.name+"/valid", func(t *testing.T) {
				cfg := config.Default()
				f.set(&cfg, v)
				got, warnings := config.Validate(cfg)
				if len(warnings) != 0 {
					t.Errorf("warnings = %v, want none", warnings)
				}
				if f.get(got) != v {
					t.Errorf("%s = %d, want %d", f.name, f.get(got), v)
				}
			})
		}

		invalidValues := []int{f.min - 1, f.max + 1, -1, 1 << 20}
		for _, v := range invalidValues {
			t.Run(f.name+"/invalid", func(t *testing.T) {
				cfg := config.Default()
				f.set(&cfg, v)
				got, warnings := config.Validate(cfg)
				if f.get(got) != f.def {
					t.Errorf("%s = %d, want default %d", f.name, f.get(got), f.def)
				}
				if len(warnings) != 1 {
					t.Fatalf("warnings = %v, want exactly 1", warnings)
				}
				w := warnings[0]
				for _, sub := range []string{f.key, "using default", "in config"} {
					if !strings.Contains(w, sub) {
						t.Errorf("warning %q does not contain %q", w, sub)
					}
				}
			})
		}
	}
}

func TestValidateMultipleInvalidFields(t *testing.T) {
	cfg := config.Default()
	cfg.StartDir = ""
	cfg.Mode = "bogus"
	cfg.Sort = "bogus"
	cfg.Background = "#zzz"
	cfg.Resample = "cubic"
	cfg.PrefetchCount = 99
	cfg.DecodeWorkers = 0
	cfg.MemoryBudgetMB = 1
	cfg.MaxImageMegapixels = 1001

	got, warnings := config.Validate(cfg)
	if want := config.Default(); got != want {
		t.Errorf("Validate() = %+v, want defaults %+v", got, want)
	}
	if len(warnings) != 9 {
		t.Fatalf("got %d warnings, want 9: %v", len(warnings), warnings)
	}
	wantOrder := []string{
		"start_dir", "mode", "sort", "background", "resample",
		"prefetch_count", "decode_workers", "memory_budget_mb", "max_image_megapixels",
	}
	for i, key := range wantOrder {
		if !strings.Contains(warnings[i], key) {
			t.Errorf("warning[%d] = %q, want mention of %q", i, warnings[i], key)
		}
	}
}

func TestValidateLeavesBoolsAlone(t *testing.T) {
	cfg := config.Default()
	cfg.Recursive = true
	cfg.IncludeHidden = true
	cfg.Wrap = false
	cfg.FullscreenOnStart = true
	cfg.FitUpscale = true
	cfg.ShowInfo = true

	got, warnings := config.Validate(cfg)
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	if got != cfg {
		t.Errorf("Validate() = %+v, want %+v", got, cfg)
	}
}

func TestValidateDoesNotAliasOrMutateInput(t *testing.T) {
	cfg := config.Default()
	cfg.Mode = "bogus"
	original := cfg

	got, warnings := config.Validate(cfg)
	if cfg != original {
		t.Errorf("Validate() mutated its input: %+v", cfg)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want 1", warnings)
	}
	if got != config.Default() {
		t.Errorf("Validate() = %+v, want defaults", got)
	}
}

func TestApplyAllOverrides(t *testing.T) {
	base := config.Default()
	ov := config.Overrides{
		StartDir:           ptr("/override/photos"),
		Mode:               ptr("random"),
		Sort:               ptr("size"),
		Recursive:          ptr(true),
		IncludeHidden:      ptr(true),
		Wrap:               ptr(false),
		FullscreenOnStart:  ptr(true),
		FitUpscale:         ptr(true),
		Background:         ptr("#A0B1C2"),
		Resample:           ptr("nearest"),
		ShowInfo:           ptr(true),
		PrefetchCount:      ptr(8),
		DecodeWorkers:      ptr(4),
		MemoryBudgetMB:     ptr(4096),
		MaxImageMegapixels: ptr(1000),
	}
	got, warnings := config.Apply(base, ov)
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	want := config.Config{
		StartDir:           "/override/photos",
		Mode:               "random",
		Sort:               "size",
		Recursive:          true,
		IncludeHidden:      true,
		Wrap:               false,
		FullscreenOnStart:  true,
		FitUpscale:         true,
		Background:         "#a0b1c2",
		Resample:           "nearest",
		ShowInfo:           true,
		PrefetchCount:      8,
		DecodeWorkers:      4,
		MemoryBudgetMB:     4096,
		MaxImageMegapixels: 1000,
	}
	if got != want {
		t.Errorf("Apply() = %+v, want %+v", got, want)
	}
}

func TestApplyBooleanOverridesExplicitFalse(t *testing.T) {
	base := config.Default()
	base.FullscreenOnStart = true
	base.FitUpscale = true
	base.ShowInfo = true
	base.Recursive = true
	base.IncludeHidden = true
	base.Wrap = true

	got, warnings := config.Apply(base, config.Overrides{
		Recursive:         ptr(false),
		IncludeHidden:     ptr(false),
		Wrap:              ptr(false),
		FullscreenOnStart: ptr(false),
		FitUpscale:        ptr(false),
		ShowInfo:          ptr(false),
	})
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	want := base
	want.Recursive = false
	want.IncludeHidden = false
	want.Wrap = false
	want.FullscreenOnStart = false
	want.FitUpscale = false
	want.ShowInfo = false
	if got != want {
		t.Errorf("Apply() = %+v, want %+v", got, want)
	}

	// Explicit true overrides false base values.
	base = config.Default()
	got, warnings = config.Apply(base, config.Overrides{
		Recursive:         ptr(true),
		IncludeHidden:     ptr(true),
		Wrap:              ptr(true),
		FullscreenOnStart: ptr(true),
		FitUpscale:        ptr(true),
		ShowInfo:          ptr(true),
	})
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	want = base
	want.Recursive = true
	want.IncludeHidden = true
	want.FullscreenOnStart = true
	want.FitUpscale = true
	want.ShowInfo = true
	if got != want {
		t.Errorf("Apply() = %+v, want %+v", got, want)
	}
}

func TestApplyPartialOverridePreservesBase(t *testing.T) {
	base := config.Config{
		StartDir:           "/photos",
		Mode:               "random",
		Sort:               "modified",
		Recursive:          true,
		IncludeHidden:      false,
		Wrap:               false,
		FullscreenOnStart:  true,
		FitUpscale:         false,
		Background:         "#00ff00",
		Resample:           "linear",
		ShowInfo:           true,
		PrefetchCount:      4,
		DecodeWorkers:      2,
		MemoryBudgetMB:     512,
		MaxImageMegapixels: 40,
	}
	got, warnings := config.Apply(base, config.Overrides{Sort: ptr("size")})
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	want := base
	want.Sort = "size"
	if got != want {
		t.Errorf("Apply() = %+v, want %+v", got, want)
	}
}

func TestApplyEqualsValidateWithoutOverrides(t *testing.T) {
	base := config.Default()
	base.Mode = "bogus"
	base.Background = "#ABC"
	base.PrefetchCount = 99

	fromValidate, validateWarnings := config.Validate(base)
	fromApply, applyWarnings := config.Apply(base, config.Overrides{})
	if fromApply != fromValidate {
		t.Errorf("Apply(no overrides) = %+v, Validate = %+v", fromApply, fromValidate)
	}
	if !slices.Equal(applyWarnings, validateWarnings) {
		t.Errorf("Apply warnings = %v, Validate warnings = %v", applyWarnings, validateWarnings)
	}
	if len(applyWarnings) != 2 {
		t.Errorf("warnings = %v, want 2", applyWarnings)
	}
	// Background was valid after normalization, so only Mode and Prefetch warn.
	if fromApply.Background != "#aabbcc" {
		t.Errorf("Background = %q, want #aabbcc", fromApply.Background)
	}
}

func TestApplyInvalidOverrideFallsBackToValidBase(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(*config.Config, *config.Overrides)
		get      func(config.Config) any
		want     any
		contains []string
	}{
		{
			name: "start_dir",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.StartDir = "/from/config"
				o.StartDir = ptr("")
			},
			get:      func(c config.Config) any { return c.StartDir },
			want:     "/from/config",
			contains: []string{"start_dir", "using config value", `"/from/config"`},
		},
		{
			name: "mode",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.Mode = "random"
				o.Mode = ptr("weird")
			},
			get:      func(c config.Config) any { return c.Mode },
			want:     "random",
			contains: []string{"--mode", `"weird"`, "using config value", `"random"`},
		},
		{
			name: "sort",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.Sort = "modified"
				o.Sort = ptr("sideways")
			},
			get:      func(c config.Config) any { return c.Sort },
			want:     "modified",
			contains: []string{"--sort", `"sideways"`, "using config value", `"modified"`},
		},
		{
			name: "background",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.Background = "#F0A"
				o.Background = ptr("#12")
			},
			get:      func(c config.Config) any { return c.Background },
			want:     "#ff00aa",
			contains: []string{"--background", `"#12"`, "using config value", `"#ff00aa"`},
		},
		{
			name: "resample",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.Resample = "linear"
				o.Resample = ptr("cubic")
			},
			get:      func(c config.Config) any { return c.Resample },
			want:     "linear",
			contains: []string{"--resample", `"cubic"`, "using config value", `"linear"`},
		},
		{
			name: "prefetch_count",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.PrefetchCount = 5
				o.PrefetchCount = ptr(99)
			},
			get:      func(c config.Config) any { return c.PrefetchCount },
			want:     5,
			contains: []string{"--prefetch", "99", "using config value", "5"},
		},
		{
			name: "decode_workers",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.DecodeWorkers = 3
				o.DecodeWorkers = ptr(0)
			},
			get:      func(c config.Config) any { return c.DecodeWorkers },
			want:     3,
			contains: []string{"--workers", "0", "using config value", "3"},
		},
		{
			name: "memory_budget_mb",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.MemoryBudgetMB = 512
				o.MemoryBudgetMB = ptr(31)
			},
			get:      func(c config.Config) any { return c.MemoryBudgetMB },
			want:     512,
			contains: []string{"--memory-mb", "31", "using config value", "512"},
		},
		{
			name: "max_image_megapixels",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.MaxImageMegapixels = 50
				o.MaxImageMegapixels = ptr(1001)
			},
			get:      func(c config.Config) any { return c.MaxImageMegapixels },
			want:     50,
			contains: []string{"--max-megapixels", "1001", "using config value", "50"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := config.Default()
			var ov config.Overrides
			tt.mutate(&base, &ov)

			got, warnings := config.Apply(base, ov)
			if g := tt.get(got); g != tt.want {
				t.Errorf("value = %v, want %v", g, tt.want)
			}
			if len(warnings) != 1 {
				t.Fatalf("warnings = %v, want exactly 1", warnings)
			}
			for _, sub := range tt.contains {
				if !strings.Contains(warnings[0], sub) {
					t.Errorf("warning %q does not contain %q", warnings[0], sub)
				}
			}
		})
	}
}

func TestApplyInvalidOverrideFallsBackToDefaultWhenBaseInvalid(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(*config.Config, *config.Overrides)
		get      func(config.Config) any
		want     any
		contains []string
	}{
		{
			name: "mode",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.Mode = "also-bad"
				o.Mode = ptr("weird")
			},
			get:      func(c config.Config) any { return c.Mode },
			want:     "normal",
			contains: []string{"--mode", `"weird"`, "using default", `"normal"`},
		},
		{
			name: "sort",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.Sort = "also-bad"
				o.Sort = ptr("weird")
			},
			get:      func(c config.Config) any { return c.Sort },
			want:     "natural",
			contains: []string{"--sort", `"weird"`, "using default", `"natural"`},
		},
		{
			name: "background",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.Background = "also-bad"
				o.Background = ptr("weird")
			},
			get:      func(c config.Config) any { return c.Background },
			want:     "#12141a",
			contains: []string{"--background", `"weird"`, "using default", `"#12141a"`},
		},
		{
			name: "prefetch_count",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.PrefetchCount = 99
				o.PrefetchCount = ptr(-5)
			},
			get:      func(c config.Config) any { return c.PrefetchCount },
			want:     1,
			contains: []string{"--prefetch", "-5", "using default", "1"},
		},
		{
			name: "start_dir",
			mutate: func(b *config.Config, o *config.Overrides) {
				b.StartDir = ""
				o.StartDir = ptr("  ")
			},
			get:      func(c config.Config) any { return c.StartDir },
			want:     "~/Pictures",
			contains: []string{"start_dir", "using default", `"~/Pictures"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := config.Default()
			var ov config.Overrides
			tt.mutate(&base, &ov)

			got, warnings := config.Apply(base, ov)
			if g := tt.get(got); g != tt.want {
				t.Errorf("value = %v, want %v", g, tt.want)
			}
			if len(warnings) != 1 {
				t.Fatalf("warnings = %v, want exactly 1", warnings)
			}
			for _, sub := range tt.contains {
				if !strings.Contains(warnings[0], sub) {
					t.Errorf("warning %q does not contain %q", warnings[0], sub)
				}
			}
		})
	}
}

func TestApplyValidOverrideSilencesInvalidBase(t *testing.T) {
	base := config.Default()
	base.Mode = "bad"
	base.Background = "bad"
	got, warnings := config.Apply(base, config.Overrides{
		Mode:       ptr("random"),
		Background: ptr("#ABC"),
	})
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none when overrides replace invalid base values", warnings)
	}
	if got.Mode != "random" || got.Background != "#aabbcc" {
		t.Errorf("Apply() = %+v, want mode random and background #aabbcc", got)
	}
}

func TestApplyWarnsForRemainingInvalidBaseFields(t *testing.T) {
	base := config.Default()
	base.Mode = "bad"
	base.Sort = "bad"
	base.PrefetchCount = 99

	got, warnings := config.Apply(base, config.Overrides{Sort: ptr("size")})
	if got.Mode != "normal" || got.Sort != "size" || got.PrefetchCount != 1 {
		t.Errorf("Apply() = %+v, want mode normal, sort size, prefetch 1", got)
	}
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v, want 2", warnings)
	}
	if !strings.Contains(warnings[0], "mode") || !strings.Contains(warnings[1], "prefetch_count") {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	for _, w := range warnings {
		if strings.Contains(w, "sort") {
			t.Errorf("warning %q should not mention overridden sort", w)
		}
	}
}

func TestApplyDoesNotMutateInputs(t *testing.T) {
	base := config.Default()
	base.Background = "#ABC"
	baseSnapshot := base
	mode := "random"
	prefetch := 3
	ov := config.Overrides{Mode: &mode, PrefetchCount: &prefetch}
	ovSnapshot := ov

	got, warnings := config.Apply(base, ov)
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	if base != baseSnapshot {
		t.Errorf("Apply() mutated base: %+v", base)
	}
	if ov.Mode != ovSnapshot.Mode || ov.PrefetchCount != ovSnapshot.PrefetchCount || *ov.Mode != "random" || *ov.PrefetchCount != 3 {
		t.Errorf("Apply() mutated overrides: %+v", ov)
	}
	if got.Mode != "random" || got.PrefetchCount != 3 || got.Background != "#aabbcc" {
		t.Errorf("Apply() = %+v", got)
	}
}

func TestExpandHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME-based expansion test assumes Unix environment semantics")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)

	tests := []struct {
		name string
		in   string
		want string
	}{
		{"tilde", "~", home},
		{"tilde slash", "~/", home},
		{"tilde subdir", "~/Pictures", filepath.Join(home, "Pictures")},
		{"tilde nested", "~/Pictures/2026", filepath.Join(home, "Pictures", "2026")},
		{"tilde cleans", "~/Pictures/../Other", filepath.Join(home, "Other")},
		{"absolute unchanged", "/abs/path", "/abs/path"},
		{"relative unchanged", "relative/path", "relative/path"},
		{"empty unchanged", "", ""},
		{"embedded tilde unchanged", "foo/~/bar", "foo/~/bar"},
		{"unsupported tilde user unchanged", "~other/photos", "~other/photos"},
		{"double tilde unchanged", "~~/photos", "~~/photos"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := config.ExpandHome(tt.in)
			if err != nil {
				t.Fatalf("ExpandHome(%q): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("ExpandHome(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestExpandHomeErrorsWithoutHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME-based expansion test assumes Unix environment semantics")
	}
	t.Setenv("HOME", "")

	for _, in := range []string{"~", "~/Pictures"} {
		if got, err := config.ExpandHome(in); err == nil {
			t.Errorf("ExpandHome(%q) = %q, nil; want error with unset HOME", in, got)
		}
	}
	// Non-tilde paths never need the home directory.
	if got, err := config.ExpandHome("/abs/path"); err != nil || got != "/abs/path" {
		t.Errorf("ExpandHome(/abs/path) = %q, %v; want unchanged, nil", got, err)
	}
}

func TestWriteDefault(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "nested", "spixr", "config.toml")

	if err := config.WriteDefault(path); err != nil {
		t.Fatalf("WriteDefault(): %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}
	if string(data) != config.DefaultTOML() {
		t.Errorf("written content does not match DefaultTOML()")
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat written config: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Errorf("config file mode = %o, want 644", perm)
	}

	for _, dir := range []string{filepath.Dir(path), filepath.Join(root, "nested")} {
		dirInfo, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat dir %s: %v", dir, err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0o755 {
			t.Errorf("dir %s mode = %o, want 755", dir, perm)
		}
	}

	cfg, warnings, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(written config): %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	if want := config.Default(); cfg != want {
		t.Errorf("Load(written config) = %+v, want %+v", cfg, want)
	}
}

func TestWriteDefaultRefusesExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "config.toml", "existing content\n")

	err := config.WriteDefault(path)
	if err == nil {
		t.Fatal("WriteDefault() over existing file = nil error, want error")
	}
	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("error %v does not wrap fs.ErrExist", err)
	}
	if !strings.Contains(err.Error(), "exists") {
		t.Errorf("error %q does not explain that the file exists", err)
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("read existing config: %v", readErr)
	}
	if string(data) != "existing content\n" {
		t.Errorf("WriteDefault() modified existing file: %q", data)
	}
}

func TestWriteDefaultErrors(t *testing.T) {
	t.Run("empty path", func(t *testing.T) {
		if err := config.WriteDefault(""); err == nil {
			t.Error("WriteDefault(\"\") = nil error, want error")
		}
	})

	t.Run("parent is a file", func(t *testing.T) {
		dir := t.TempDir()
		file := writeFile(t, dir, "not-a-dir", "x")
		if err := config.WriteDefault(filepath.Join(file, "config.toml")); err == nil {
			t.Error("WriteDefault() under a file = nil error, want error")
		}
	})

	t.Run("target is a directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := config.WriteDefault(dir); err == nil {
			t.Error("WriteDefault(directory) = nil error, want error")
		}
	})
}

func TestWarningMessagesAreStable(t *testing.T) {
	cfg := config.Default()
	cfg.Mode = "weird"
	_, warnings := config.Validate(cfg)
	want := []string{`invalid mode "weird" in config: using default "normal"`}
	if !slices.Equal(warnings, want) {
		t.Errorf("warnings = %q, want %q", warnings, want)
	}
}
