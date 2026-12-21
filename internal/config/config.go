// Package config defines Spixr's user configuration, its built-in defaults,
// loading from TOML, semantic validation, and merging of command-line
// overrides.
//
// Load reads and decodes a TOML file without applying semantic validation;
// callers are expected to pass the loaded configuration through Apply
// (or Validate) before use. Apply and Validate report semantic problems as
// warnings and replace invalid values with safe fallbacks, so a Config
// returned by them is always usable.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// WebConfig holds settings for the headless web mode.
type WebConfig struct {
	Mode      string   `toml:"mode"`       // "token" default | "open"
	Bind      string   `toml:"bind"`       // default "127.0.0.1"
	Port      int      `toml:"port"`       // default 7749, range 1..65535
	PublicURL string   `toml:"public_url"` // default "", optional http(s) base URL, normalized without trailing "/"
	Roots     []string `toml:"roots"`      // default nil (startup folder only); "~"/"~/..." allowed
}

// Config holds the persistent user configuration for Spixr.
//
// The TOML file at $XDG_CONFIG_HOME/spixr/config.toml (default
// ~/.config/spixr/config.toml) is decoded over a value obtained from
// Default, so fields omitted from the file keep their built-in defaults.
type Config struct {
	StartDir           string    `toml:"start_dir"`            // default "~/Pictures"
	Mode               string    `toml:"mode"`                 // "normal" | "random", default "normal"
	Sort               string    `toml:"sort"`                 // "natural" | "name" | "modified" | "ctime" | "ctime-oldest" | "size", default "natural"
	Recursive          bool      `toml:"recursive"`            // default false
	IncludeHidden      bool      `toml:"include_hidden"`       // default false
	Wrap               bool      `toml:"wrap"`                 // default true
	FullscreenOnStart  bool      `toml:"fullscreen_on_start"`  // default false
	FitUpscale         bool      `toml:"fit_upscale"`          // default false
	Background         string    `toml:"background"`           // "#rgb" or "#rrggbb" hex, default "#12141a"
	Resample           string    `toml:"resample"`             // "auto" | "linear" | "nearest", default "auto"
	ShowInfo           bool      `toml:"show_info"`            // default false
	PrefetchCount      int       `toml:"prefetch_count"`       // neighbours each side, default 1, range 0..8
	DecodeWorkers      int       `toml:"decode_workers"`       // default 1, range 1..4
	MemoryBudgetMB     int       `toml:"memory_budget_mb"`     // preview-cache budget, default 64, range 32..4096
	MaxImageMegapixels int       `toml:"max_image_megapixels"` // default 80, range 1..1000
	Web                WebConfig `toml:"web"`                  // headless web mode settings
}

// Overrides carries command-line values that take precedence over the loaded
// configuration. A nil pointer means "not specified on the command line".
type Overrides struct {
	StartDir           *string
	Mode               *string
	Sort               *string
	Recursive          *bool
	IncludeHidden      *bool
	Wrap               *bool
	FullscreenOnStart  *bool
	FitUpscale         *bool
	Background         *string
	Resample           *string
	ShowInfo           *bool
	PrefetchCount      *int
	DecodeWorkers      *int
	MemoryBudgetMB     *int
	MaxImageMegapixels *int
	WebMode            *string
	WebBind            *string
	WebPort            *int
	WebPublicURL       *string
	WebRoots           *[]string
}

// Default returns a fresh copy of the built-in configuration.
func Default() Config {
	return Config{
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
		Web: WebConfig{
			Mode:      "token",
			Bind:      "127.0.0.1",
			Port:      7749,
			PublicURL: "",
			Roots:     nil,
		},
	}
}

// ConfigPath returns the default configuration file path, respecting
// XDG_CONFIG_HOME via os.UserConfigDir:
//
//	$XDG_CONFIG_HOME/spixr/config.toml
//	~/.config/spixr/config.toml (when XDG_CONFIG_HOME is unset)
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("determine user config directory: %w", err)
	}
	return filepath.Join(dir, "spixr", "config.toml"), nil
}

// Load reads the TOML configuration at path.
//
// If path is empty, the file is discovered with ConfigPath; a missing file
// then yields Default with no warnings and a nil error. If path is non-empty
// it must exist, and a missing file is an error. Syntax and type errors are
// always errors. Keys present in the file that do not map to a Config field
// are ignored and reported as warnings, one per key. Load does not perform
// semantic validation; pass the result to Apply or Validate for that.
func Load(path string) (Config, []string, error) {
	explicit := path != ""
	if !explicit {
		defaultPath, err := ConfigPath()
		if err != nil {
			return Default(), nil, fmt.Errorf("locate config file: %w", err)
		}
		path = defaultPath
	}

	cfg := Default()
	md, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		if !explicit && errors.Is(err, fs.ErrNotExist) {
			return Default(), nil, nil
		}
		return Default(), nil, fmt.Errorf("load config %q: %w", path, err)
	}

	return cfg, unknownKeyWarnings(md), nil
}

// unknownKeyWarnings converts undecoded TOML keys into user-facing warnings.
// BurntSushi/toml records both table names and leaf keys for undecoded
// nested tables, inline tables, and arrays of tables, so only the shallowest
// unknown key of each branch is reported (for example "extra" rather than
// also "extra.foo"). Order and duplicate suppression follow the file.
func unknownKeyWarnings(md toml.MetaData) []string {
	undecoded := md.Undecoded()
	if len(undecoded) == 0 {
		return nil
	}
	unknown := make(map[string]struct{}, len(undecoded))
	for _, key := range undecoded {
		unknown[key.String()] = struct{}{}
	}

	warnings := make([]string, 0, len(undecoded))
	seen := make(map[string]struct{}, len(undecoded))
	for _, key := range undecoded {
		covered := false
		for i := 1; i < len(key); i++ {
			if _, ok := unknown[key[:i].String()]; ok {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		name := key.String()
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		warnings = append(warnings, fmt.Sprintf("unknown config key %q", name))
	}
	return warnings
}

// Validate normalizes and validates c without applying CLI overrides.
// It is equivalent to Apply(c, Overrides{}).
//
// Each invalid field is replaced by its built-in default and a warning is
// appended. Background colours are normalized to lowercase "#rrggbb", with
// the three-digit form expanded (for example "#ABC" becomes "#aabbcc").
// Boolean fields are always valid and are left unchanged.
func Validate(c Config) (Config, []string) {
	return Apply(c, Overrides{})
}

// Apply merges command-line overrides into base, validates the result, and
// returns the normalized configuration along with any warnings.
//
// Non-nil override fields replace the corresponding values from base.
// If an override value is invalid, Apply falls back to the value from base
// when that value is itself valid, otherwise to the built-in default; a
// warning describing the fallback is appended. Base fields that are not
// overridden and are invalid are reset to built-in defaults with a warning.
// Background colours are normalized to lowercase "#rrggbb", expanding the
// three-digit form. Boolean fields are always valid.
func Apply(base Config, ov Overrides) (Config, []string) {
	def := Default()
	var warnings []string
	out := base

	setResolved(&warnings, "start_dir", "start_dir override", &out.StartDir, base.StartDir, def.StartDir, ov.StartDir, normalizeStartDir)
	setResolved(&warnings, "mode", "--mode", &out.Mode, base.Mode, def.Mode, ov.Mode, normalizeMode)
	setResolved(&warnings, "sort", "--sort", &out.Sort, base.Sort, def.Sort, ov.Sort, normalizeSort)
	setResolved(&warnings, "background", "--background", &out.Background, base.Background, def.Background, ov.Background, normalizeBackground)
	setResolved(&warnings, "resample", "--resample", &out.Resample, base.Resample, def.Resample, ov.Resample, normalizeResample)
	setResolved(&warnings, "prefetch_count", "--prefetch", &out.PrefetchCount, base.PrefetchCount, def.PrefetchCount, ov.PrefetchCount, normalizeRange(0, 8))
	setResolved(&warnings, "decode_workers", "--workers", &out.DecodeWorkers, base.DecodeWorkers, def.DecodeWorkers, ov.DecodeWorkers, normalizeRange(1, 4))
	setResolved(&warnings, "memory_budget_mb", "--memory-mb", &out.MemoryBudgetMB, base.MemoryBudgetMB, def.MemoryBudgetMB, ov.MemoryBudgetMB, normalizeRange(32, 4096))
	setResolved(&warnings, "max_image_megapixels", "--max-megapixels", &out.MaxImageMegapixels, base.MaxImageMegapixels, def.MaxImageMegapixels, ov.MaxImageMegapixels, normalizeRange(1, 1000))

	setResolved(&warnings, "web.mode", "--headless", &out.Web.Mode, base.Web.Mode, def.Web.Mode, ov.WebMode, normalizeWebMode)
	setResolved(&warnings, "web.bind", "--web-bind", &out.Web.Bind, base.Web.Bind, def.Web.Bind, ov.WebBind, normalizeWebBind)
	setResolved(&warnings, "web.port", "--web-port", &out.Web.Port, base.Web.Port, def.Web.Port, ov.WebPort, normalizeRange(1, 65535))
	setResolved(&warnings, "web.public_url", "--web-public-url", &out.Web.PublicURL, base.Web.PublicURL, def.Web.PublicURL, ov.WebPublicURL, normalizeWebPublicURL)
	resolveWebRoots(&warnings, base.Web.Roots, def.Web.Roots, ov.WebRoots, &out.Web.Roots)

	if ov.Recursive != nil {
		out.Recursive = *ov.Recursive
	}
	if ov.IncludeHidden != nil {
		out.IncludeHidden = *ov.IncludeHidden
	}
	if ov.Wrap != nil {
		out.Wrap = *ov.Wrap
	}
	if ov.FullscreenOnStart != nil {
		out.FullscreenOnStart = *ov.FullscreenOnStart
	}
	if ov.FitUpscale != nil {
		out.FitUpscale = *ov.FitUpscale
	}
	if ov.ShowInfo != nil {
		out.ShowInfo = *ov.ShowInfo
	}

	return out, warnings
}

// setResolved resolves and validates one field, storing the result in dst
// and appending any warning to warnings.
func setResolved[T any](
	warnings *[]string,
	configKey, overrideName string,
	dst *T,
	base, def T,
	override *T,
	normalize func(T) (T, bool),
) {
	if override != nil {
		if v, ok := normalize(*override); ok {
			*dst = v
			return
		}
		if baseVal, ok := normalize(base); ok {
			*dst = baseVal
			*warnings = append(*warnings, fmt.Sprintf(
				"invalid %s %s: using config value %s",
				overrideName, formatValue(*override), formatValue(baseVal),
			))
			return
		}
		*dst = def
		*warnings = append(*warnings, fmt.Sprintf(
			"invalid %s %s: using default %s",
			overrideName, formatValue(*override), formatValue(def),
		))
		return
	}

	if v, ok := normalize(base); ok {
		*dst = v
		return
	}
	*dst = def
	*warnings = append(*warnings, fmt.Sprintf(
		"invalid %s %s in config: using default %s",
		configKey, formatValue(base), formatValue(def),
	))
}

// formatValue formats a configuration value for warnings, quoting strings.
func formatValue(v any) string {
	if s, ok := v.(string); ok {
		return strconv.Quote(s)
	}
	return fmt.Sprintf("%v", v)
}

func normalizeStartDir(s string) (string, bool) {
	if strings.TrimSpace(s) == "" {
		return "", false
	}
	return s, true
}

func normalizeMode(s string) (string, bool) {
	switch s {
	case "normal", "random":
		return s, true
	default:
		return "", false
	}
}

func normalizeSort(s string) (string, bool) {
	switch s {
	case "natural", "name", "modified", "ctime", "ctime-oldest", "size":
		return s, true
	default:
		return "", false
	}
}

func normalizeResample(s string) (string, bool) {
	switch s {
	case "auto", "linear", "nearest":
		return s, true
	default:
		return "", false
	}
}

func normalizeWebMode(s string) (string, bool) {
	switch strings.TrimSpace(s) {
	case "token":
		return "token", true
	case "open":
		return "open", true
	default:
		return "", false
	}
}

// normalizeWebBind accepts an IP literal (IPv4 or IPv6) or a hostname
// consisting of ASCII letters, digits, hyphens, and dots.
func normalizeWebBind(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	if net.ParseIP(s) != nil {
		return s, true
	}
	if strings.Contains(s, ":") || !isHostname(s) {
		return "", false
	}
	return s, true
}

func isHostname(s string) bool {
	if len(s) > 253 {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
				(c >= '0' && c <= '9') || c == '-' {
				continue
			}
			return false
		}
	}
	return true
}

// normalizeWebPublicURL accepts an empty string or an http(s) base URL with
// a host and no query or fragment, stripping trailing slashes.
func normalizeWebPublicURL(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if strings.ContainsAny(s, "?#") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", false
	}
	return strings.TrimRight(s, "/"), true
}

// resolveWebRoots validates web.roots (or the --web-root override list),
// trims entries, and drops empty or NUL-containing entries with warnings.
// An explicitly empty override clears the roots; an override whose entries
// are all invalid falls back to the valid config roots or to the default.
func resolveWebRoots(warnings *[]string, base, def []string, override *[]string, dst *[]string) {
	if override != nil {
		cleaned := cleanWebRoots(*override, "--web-root", warnings)
		if len(cleaned) > 0 {
			*dst = cleaned
			return
		}
		if len(*override) == 0 {
			*dst = nil
			return
		}
		var baseWarnings []string
		if baseCleaned := cleanWebRoots(base, "web.roots", &baseWarnings); len(baseCleaned) > 0 {
			*warnings = append(*warnings, baseWarnings...)
			*dst = baseCleaned
			*warnings = append(*warnings, fmt.Sprintf(
				"invalid --web-root %s: using config value %s",
				formatValue(*override), formatValue(baseCleaned),
			))
			return
		}
		*dst = def
		*warnings = append(*warnings, fmt.Sprintf(
			"invalid --web-root %s: using default %s",
			formatValue(*override), formatValue(def),
		))
		return
	}
	*dst = cleanWebRoots(base, "web.roots", warnings)
}

func cleanWebRoots(roots []string, source string, warnings *[]string) []string {
	var out []string
	for _, raw := range roots {
		if strings.ContainsRune(raw, '\x00') {
			*warnings = append(*warnings, fmt.Sprintf(
				"invalid %s entry %s: contains NUL byte; ignoring",
				source, strconv.Quote(raw),
			))
			continue
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			*warnings = append(*warnings, fmt.Sprintf(
				"invalid %s entry %s: empty path; ignoring",
				source, strconv.Quote(raw),
			))
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

// normalizeBackground accepts "#rgb" or "#rrggbb" (case-insensitive) and
// returns lowercase "#rrggbb".
func normalizeBackground(s string) (string, bool) {
	if len(s) != 4 && len(s) != 7 {
		return "", false
	}
	if s[0] != '#' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		if !isHexDigit(s[i]) {
			return "", false
		}
	}
	lower := strings.ToLower(s)
	if len(lower) == 4 {
		return "#" + string([]byte{lower[1], lower[1], lower[2], lower[2], lower[3], lower[3]}), true
	}
	return lower, true
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func normalizeRange(min, max int) func(int) (int, bool) {
	return func(v int) (int, bool) {
		if v < min || v > max {
			return 0, false
		}
		return v, true
	}
}

// ExpandHome expands a leading "~" or "~/" using os.UserHomeDir. Paths that
// do not begin with "~" are returned unchanged, as are paths beginning with
// "~" in any other form (for example "~other/file"), which are not supported.
func ExpandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	if home == "" {
		return "", errors.New("determine home directory: home directory is empty")
	}
	if path == "~" {
		return home, nil
	}
	return filepath.Join(home, path[2:]), nil
}

// DefaultTOML returns the commented default configuration file. Decoding its
// contents with a TOML parser produces exactly Default.
func DefaultTOML() string {
	return defaultTOML
}

const defaultTOML = `# Spixr configuration.
#
# Default location: $XDG_CONFIG_HOME/spixr/config.toml
#                   (~/.config/spixr/config.toml when XDG_CONFIG_HOME is unset)
#
# Command-line flags override values in this file.

# Directory opened when Spixr starts without a path argument.
# Supports "~" and "~/..." for the current user's home directory.
start_dir = "~/Pictures"

# Navigation mode: "normal" or "random".
mode = "normal"

# Sort order: "natural", "name", "modified", "ctime", "ctime-oldest", or "size".
sort = "natural"

# Include images in subdirectories.
recursive = false

# Include hidden files and directories (names starting with a dot).
include_hidden = false

# Wrap around at the start and end of the folder.
wrap = true

# Start the viewer in fullscreen mode.
fullscreen_on_start = false

# Allow fit mode to upscale images smaller than the window.
fit_upscale = false

# Letterbox background colour as "#rgb" or "#rrggbb".
background = "#12141a"

# Resampling filter: "auto", "linear", or "nearest".
resample = "auto"

# Show the image info overlay on start.
show_info = false

# Number of neighbouring images to prefetch on each side (0-8).
prefetch_count = 1

# Number of image decode workers (1-4).
decode_workers = 1

# Preview cache memory budget in MiB (32-4096).
memory_budget_mb = 64

# Maximum image size in megapixels (1-1000); larger images are skipped.
max_image_megapixels = 80

# Headless web mode (spixr --headless). See docs/headless.md.
[web]
# Authentication: "token" (one-time URL) or "open" (persistent URL, no auth).
mode = "token"
# Interface/IP and port for the built-in HTTP server.
bind = "127.0.0.1"
port = 7749
# Public base URL printed when running behind Caddy/Tailscale (optional).
public_url = ""
# Folders web clients may browse; empty means only the startup folder.
# Supports "~" and "~/...".
# roots = ["~/Pictures", "~/Downloads"]
`

// WriteDefault writes DefaultTOML to path with mode 0644, creating parent
// directories (mode 0755) as needed. It fails without modifying anything if
// path already exists; the returned error wraps fs.ErrExist in that case.
func WriteDefault(path string) error {
	if path == "" {
		return errors.New("write default config: empty path")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config directory %q: %w", dir, err)
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("config file %q already exists: %w", path, err)
		}
		return fmt.Errorf("create config file %q: %w", path, err)
	}
	if _, err := io.WriteString(f, DefaultTOML()); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("write config file %q: %w", path, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("write config file %q: %w", path, err)
	}
	return nil
}
