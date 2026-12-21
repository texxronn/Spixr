// Package cli parses Spixr's command-line arguments using only the standard
// library flag package.
//
// Parse translates explicitly provided flags into config.Overrides so that
// config.Apply can merge them with the loaded configuration and validate the
// final values. Parse itself only parses flag syntax (for example integer
// conversion); enum and range validation is left to config.Apply.
package cli

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"spixr/internal/config"
)

// Options is the result of parsing the command line.
type Options struct {
	Path         string // optional positional path (file or dir); "" if absent
	ConfigPath   string // --config value; "" if not set
	InitConfig   bool   // --init-config
	ShowHelp     bool   // -h/--help
	ShowVersion  bool   // --version
	Headless     bool   // --headless (or --headless=token|open)
	HeadlessMode string // explicit --headless=token|open value; "" otherwise
	Overrides    config.Overrides
}

// headlessValue implements --headless as a boolean flag that also accepts
// the explicit mode values "token" and "open".
type headlessValue struct {
	enabled bool
	mode    string
}

func (h *headlessValue) String() string {
	if h.mode != "" {
		return h.mode
	}
	return strconv.FormatBool(h.enabled)
}

func (h *headlessValue) Set(value string) error {
	h.enabled = false
	h.mode = ""
	switch value {
	case "token", "open":
		h.enabled = true
		h.mode = value
		return nil
	}
	enabled, err := strconv.ParseBool(value)
	if err != nil {
		return fmt.Errorf("want true, false, token, or open")
	}
	h.enabled = enabled
	return nil
}

func (h *headlessValue) IsBoolFlag() bool { return true }

// stringListValue implements a repeatable string flag.
type stringListValue []string

func (s *stringListValue) String() string {
	if s == nil {
		return ""
	}
	return strings.Join(*s, ",")
}

func (s *stringListValue) Set(value string) error {
	*s = append(*s, value)
	return nil
}

// Parse parses args, which must not include the program name.
//
// Errors are returned rather than printed. The flag package's own output is
// discarded (stderr is accepted for API symmetry but is not written to), so
// callers can print the returned error and Usage once without duplicate
// diagnostics.
//
// Help (-h or --help) returns Options{ShowHelp: true} with a nil error before
// positional or conflict checks, and prints nothing. Flags may appear before
// or after the single optional positional PATH; "--" terminates flag parsing.
//
// Only flags that were explicitly present populate Overrides. Boolean flags
// support the =false form (for example --recursive=false or --wrap=false).
// --random is a boolean alias for --mode: --random means random, while
// --random=false selects normal mode. If both --mode and --random are given
// with disagreeing values, Parse returns a conflict error.
//
// --headless enables headless web mode. A bare --headless (or =true) uses
// the mode from the config file; --headless=token and --headless=open set
// Overrides.WebMode explicitly; --headless=false disables headless mode.
// --web-root is repeatable and collects each value into Overrides.WebRoots.
func Parse(args []string, stderr io.Writer) (Options, error) {
	// stderr is part of the documented API so callers can pass their
	// diagnostic stream; Parse keeps output side-effect free and returns
	// descriptive errors instead.
	_ = stderr

	fs := flag.NewFlagSet("spixr", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	var (
		configPath    string
		initConfig    bool
		showHelp      bool
		showVersion   bool
		mode          string
		random        bool
		sortBy        string
		recursive     bool
		includeHidden bool
		wrap          bool
		fullscreen    bool
		fitUpscale    bool
		info          bool
		background    string
		resample      string
		prefetch      int
		workers       int
		memoryMB      int
		maxMegapixels int
		headless      headlessValue
		webBind       string
		webPort       int
		webPublicURL  string
		webRoots      stringListValue
	)

	fs.StringVar(&configPath, "config", "", "path to config file")
	fs.BoolVar(&initConfig, "init-config", false, "write default config file and exit")
	fs.BoolVar(&showVersion, "version", false, "print version and exit")
	fs.BoolVar(&showHelp, "h", false, "show help")
	fs.BoolVar(&showHelp, "help", false, "show help")
	fs.StringVar(&mode, "mode", "", "navigation mode: normal or random")
	fs.BoolVar(&random, "random", false, "alias for --mode random")
	fs.StringVar(&sortBy, "sort", "", "sort order: natural, name, modified, ctime, ctime-oldest, or size")
	fs.BoolVar(&recursive, "recursive", false, "include images in subdirectories")
	fs.BoolVar(&includeHidden, "hidden", false, "include hidden files and directories")
	fs.BoolVar(&wrap, "wrap", true, "wrap around at folder ends")
	fs.BoolVar(&fullscreen, "fullscreen", false, "start in fullscreen")
	fs.BoolVar(&fitUpscale, "fit-upscale", false, "allow fit mode to upscale")
	fs.BoolVar(&info, "info", false, "show image info overlay")
	fs.StringVar(&background, "background", "", "letterbox background colour")
	fs.StringVar(&resample, "resample", "", "resampling filter: auto, linear, or nearest")
	fs.IntVar(&prefetch, "prefetch", 0, "number of neighbours to prefetch on each side")
	fs.IntVar(&workers, "workers", 0, "number of decode workers")
	fs.IntVar(&memoryMB, "memory-mb", 0, "preview cache budget in MiB")
	fs.IntVar(&maxMegapixels, "max-megapixels", 0, "maximum image size in megapixels")
	fs.Var(&headless, "headless", "run the headless web viewer (optional value: token or open)")
	fs.StringVar(&webBind, "web-bind", "", "headless server bind address")
	fs.IntVar(&webPort, "web-port", 0, "headless server port")
	fs.StringVar(&webPublicURL, "web-public-url", "", "public base URL for headless mode")
	fs.Var(&webRoots, "web-root", "allowed web root folder; repeatable")

	flagArgs, positionals := splitArgs(fs, args)
	if err := fs.Parse(flagArgs); err != nil {
		return Options{}, fmt.Errorf("parse flags: %w", err)
	}

	if showHelp {
		return Options{ShowHelp: true}, nil
	}

	if len(positionals) > 1 {
		return Options{}, fmt.Errorf(
			"expected at most one path argument, got %d (%q); see \"spixr --help\" for usage",
			len(positionals), positionals,
		)
	}

	visited := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		visited[f.Name] = true
	})

	opts := Options{
		InitConfig:  initConfig,
		ShowVersion: showVersion,
	}
	if len(positionals) == 1 {
		opts.Path = positionals[0]
	}
	if visited["config"] {
		opts.ConfigPath = configPath
	}

	modeVisited := visited["mode"]
	randomVisited := visited["random"]
	switch {
	case modeVisited && randomVisited:
		randomMode := "normal"
		if random {
			randomMode = "random"
		}
		if mode != randomMode {
			return Options{}, fmt.Errorf(
				"conflicting flags: --mode %q disagrees with --random=%t; use either --mode or --random",
				mode, random,
			)
		}
		opts.Overrides.Mode = ptr(mode)
	case modeVisited:
		opts.Overrides.Mode = ptr(mode)
	case randomVisited:
		if random {
			opts.Overrides.Mode = ptr("random")
		} else {
			opts.Overrides.Mode = ptr("normal")
		}
	}

	if visited["sort"] {
		opts.Overrides.Sort = ptr(sortBy)
	}
	if visited["recursive"] {
		opts.Overrides.Recursive = ptr(recursive)
	}
	if visited["hidden"] {
		opts.Overrides.IncludeHidden = ptr(includeHidden)
	}
	if visited["wrap"] {
		opts.Overrides.Wrap = ptr(wrap)
	}
	if visited["fullscreen"] {
		opts.Overrides.FullscreenOnStart = ptr(fullscreen)
	}
	if visited["fit-upscale"] {
		opts.Overrides.FitUpscale = ptr(fitUpscale)
	}
	if visited["background"] {
		opts.Overrides.Background = ptr(background)
	}
	if visited["resample"] {
		opts.Overrides.Resample = ptr(resample)
	}
	if visited["info"] {
		opts.Overrides.ShowInfo = ptr(info)
	}
	if visited["prefetch"] {
		opts.Overrides.PrefetchCount = ptr(prefetch)
	}
	if visited["workers"] {
		opts.Overrides.DecodeWorkers = ptr(workers)
	}
	if visited["memory-mb"] {
		opts.Overrides.MemoryBudgetMB = ptr(memoryMB)
	}
	if visited["max-megapixels"] {
		opts.Overrides.MaxImageMegapixels = ptr(maxMegapixels)
	}
	if visited["headless"] {
		opts.Headless = headless.enabled
		opts.HeadlessMode = headless.mode
		if headless.mode != "" {
			opts.Overrides.WebMode = ptr(headless.mode)
		}
	}
	if visited["web-bind"] {
		opts.Overrides.WebBind = ptr(webBind)
	}
	if visited["web-port"] {
		opts.Overrides.WebPort = ptr(webPort)
	}
	if visited["web-public-url"] {
		opts.Overrides.WebPublicURL = ptr(webPublicURL)
	}
	if visited["web-root"] {
		roots := append([]string(nil), []string(webRoots)...)
		opts.Overrides.WebRoots = &roots
	}

	return opts, nil
}

// splitArgs separates flag tokens from positional arguments so that flags
// work in any position, including after PATH, while still letting the flag
// package parse and validate every flag. It understands both single- and
// double-dash forms, "=" values, the "--" terminator, and whether a known
// flag consumes a following value.
func splitArgs(fs *flag.FlagSet, args []string) (flagArgs, positionals []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]

		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			positionals = append(positionals, arg)
			continue
		}

		// Strip one or two leading dashes. Malformed forms such as "---x"
		// or "-=x" are handed to the flag package to report.
		name := arg[1:]
		if name[0] == '-' {
			name = name[1:]
		}
		if name == "" || name[0] == '-' || name[0] == '=' {
			flagArgs = append(flagArgs, arg)
			continue
		}

		hasValue := false
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name = name[:eq]
			hasValue = true
		}

		f := fs.Lookup(name)
		if f == nil {
			// Let fs.Parse produce the unknown-flag error; later arguments
			// are irrelevant once parsing fails.
			flagArgs = append(flagArgs, args[i:]...)
			return flagArgs, positionals
		}

		flagArgs = append(flagArgs, arg)
		if hasValue || isBoolFlag(f) {
			continue
		}
		// A non-boolean flag consumes the next argument as its value even if
		// that argument begins with a dash.
		if i+1 < len(args) {
			i++
			flagArgs = append(flagArgs, args[i])
		}
	}
	return flagArgs, positionals
}

func isBoolFlag(f *flag.Flag) bool {
	bf, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && bf.IsBoolFlag()
}

func ptr[T any](v T) *T { return &v }

// Usage returns concise help text for the command line.
func Usage() string {
	return usageText
}

const usageText = `NAME
    spixr - keyboard-driven image viewer

USAGE
    spixr [OPTIONS] [PATH]

DESCRIPTION
    Open PATH, which may be an image file or a directory. With no PATH,
    Spixr opens start_dir from its configuration file. Flags may appear
    before or after PATH; use "--" to pass a path that starts with "-".
    Long flags accept either one or two leading dashes (for example
    -mode or --mode).

    Spixr is keyboard-driven; press ? in app for the key summary.
    With --headless, Spixr serves the web viewer instead of opening a
    window; the [web] config section supplies its defaults.

OPTIONS
    --config PATH           use PATH instead of the default config file
    --init-config           write the default config file and exit
    --version               print version information and exit
    -h, --help              show this help and exit

    --mode MODE             navigation mode: normal or random
    --random[=BOOL]         alias for --mode random (--random=false selects normal)
    --sort ORDER            sort order: natural, name, modified, ctime, ctime-oldest, or size

    --recursive             include images in subdirectories
    --hidden                include hidden files and directories
    --wrap[=BOOL]           wrap around at folder ends (default: true)
    --fullscreen            start in fullscreen
    --fit-upscale           allow fit mode to upscale small images
    --info[=BOOL]           show the image info overlay

    --background COLOR      letterbox colour as #rgb or #rrggbb
    --resample MODE         resampling filter: auto, linear, or nearest

    --prefetch N            prefetch neighbours on each side (0-8)
    --workers N             decode workers (1-4)
    --memory-mb N           preview cache budget in MiB (32-4096)
    --max-megapixels N      maximum image size in megapixels (1-1000)

    --headless[=MODE]       serve the web viewer without a window; MODE is
                            token (one-time URL, default) or open (persistent,
                            no authentication)
    --web-bind ADDR         web server interface/IP (default: loopback)
    --web-port N            web server port (default: 7749)
    --web-public-url URL    public base URL for links behind a proxy
    --web-root DIR          allowed folder for web clients; repeatable

CONFIG
    $XDG_CONFIG_HOME/spixr/config.toml
    (~/.config/spixr/config.toml when XDG_CONFIG_HOME is unset)
    [web] sets headless defaults: mode, bind, port, public_url, and roots.

ENVIRONMENT
    SPIXR_BACKEND=auto|x11|wayland
                            auto (default) prefers X11 when an X display is
                            available (under Wayland this is usually XWayland)
                            so 1:1 maps to physical pixels; otherwise Spixr
                            uses native Wayland. x11 or wayland force a backend.

EXAMPLES
    spixr ~/Pictures
    spixr --mode random --recursive --wrap=false ~/Pictures
    spixr --sort modified --info vacation/photo.jpg
    spixr --config /path/to/config.toml ~/Pictures
    spixr --init-config
    spixr --headless ~/Pictures
    spixr --headless=open --web-port 8080 ~/Pictures
`
