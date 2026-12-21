// Command spixr is a keyboard-first, read-only image viewer for Linux.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gioui.org/app"

	"spixr/internal/cli"
	"spixr/internal/config"
	"spixr/internal/scan"
	"spixr/internal/ui"
	"spixr/internal/web"
)

// version is the user-visible release version. It can be overridden at build
// time with -ldflags "-X main.version=...".
var version = "1.0.0"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	opts, err := cli.Parse(args, os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "spixr: %v\n\n%s", err, cli.Usage())
		return 2
	}

	switch {
	case opts.ShowHelp:
		fmt.Print(cli.Usage())
		return 0
	case opts.ShowVersion:
		fmt.Printf("spixr %s\n", version)
		return 0
	case opts.InitConfig:
		return initConfig(opts.ConfigPath)
	}

	cfg, warnings, err := config.Load(opts.ConfigPath)
	if err != nil {
		if opts.ConfigPath != "" {
			fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
			return 1
		}
		// A broken default config should never prevent the viewer from
		// starting; warn and continue with built-in defaults.
		fmt.Fprintf(os.Stderr, "spixr: warning: %v; using built-in defaults\n", err)
		cfg = config.Default()
		warnings = nil
	}

	seen := make(map[string]bool)
	report := func(ws []string) {
		for _, w := range ws {
			if w == "" || seen[w] {
				continue
			}
			seen[w] = true
			fmt.Fprintf(os.Stderr, "spixr: warning: %s\n", w)
		}
	}
	report(warnings)

	cfg, warnings = config.Apply(cfg, opts.Overrides)
	report(warnings)

	if opts.Headless {
		rootDir, entries, initialPath, code := resolveStart(headlessStartArg(opts.Path, cfg), cfg)
		if code != 0 {
			return code
		}
		if err := web.Serve(web.Options{
			Config:      cfg,
			RootDir:     rootDir,
			Entries:     entries,
			InitialPath: initialPath,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
			return 1
		}
		return 0
	}

	if err := configureBackend(); err != nil {
		fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
		return 1
	}

	rootDir, entries, initialPath, code := resolveStart(opts.Path, cfg)
	if code != 0 {
		return code
	}

	// Gio requires app.Main on the program's main goroutine; the window event
	// loop runs alongside it and exits the process when the window closes.
	go func() {
		if err := ui.Run(ui.Options{
			Config:      cfg,
			RootDir:     rootDir,
			Entries:     entries,
			InitialPath: initialPath,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
	return 0
}

// initConfig writes a commented default configuration file.
func initConfig(path string) int {
	if path == "" {
		p, err := config.ConfigPath()
		if err != nil {
			fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
			return 1
		}
		path = p
	} else {
		p, err := config.ExpandHome(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
			return 1
		}
		path = p
	}
	if err := config.WriteDefault(path); err != nil {
		fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
		return 1
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	fmt.Printf("Wrote default configuration to %s\n", path)
	return 0
}

// headlessStartArg chooses the path used to resolve the startup folder in
// headless mode. An explicit positional path always wins. Otherwise, when
// web.roots is non-empty, headless mode starts in the first configured allowed
// root (so `spixr --headless --web-root=.` serves the current folder). With no
// roots configured, "" is returned so the normal start_dir logic applies.
func headlessStartArg(path string, cfg config.Config) string {
	if path != "" {
		return path
	}
	for _, root := range cfg.Web.Roots {
		if trimmed := strings.TrimSpace(root); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// resolveStart determines the folder to browse, its image snapshot, and an
// optional initial file to select. It prints errors to stderr and returns a
// non-zero exit code on failure.
func resolveStart(arg string, cfg config.Config) (rootDir string, entries []scan.Entry, initialPath string, code int) {
	scanOpts := scan.Options{
		Recursive:     cfg.Recursive,
		IncludeHidden: cfg.IncludeHidden,
		Sort:          cfg.Sort,
	}

	if arg != "" {
		p, err := config.ExpandHome(arg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
			return "", nil, "", 1
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
			return "", nil, "", 1
		}
		info, err := os.Stat(abs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
			return "", nil, "", 1
		}
		if info.IsDir() {
			entries, err = scan.Scan(abs, scanOpts)
			if err != nil {
				fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
				return "", nil, "", 1
			}
			return abs, entries, "", 0
		}

		entry, err := scan.EntryForFile(abs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
			return "", nil, "", 1
		}
		parent := filepath.Dir(abs)
		entries, err = scan.Scan(parent, scanOpts)
		if err != nil {
			// The image itself is readable but its folder is not listable;
			// still show the single file.
			return parent, []scan.Entry{entry}, abs, 0
		}
		found := false
		for _, e := range entries {
			if e.Path == abs {
				found = true
				break
			}
		}
		if !found {
			entries = append(entries, entry)
		}
		return parent, entries, abs, 0
	}

	start, err := config.ExpandHome(cfg.StartDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
		return "", nil, "", 1
	}
	abs, err := filepath.Abs(start)
	if err != nil {
		fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
		return "", nil, "", 1
	}
	info, statErr := os.Stat(abs)
	if statErr != nil || !info.IsDir() {
		if cfg.StartDir == config.Default().StartDir {
			if home, herr := os.UserHomeDir(); herr == nil {
				if hs, herr := os.Stat(home); herr == nil && hs.IsDir() {
					if entries, serr := scan.Scan(home, scanOpts); serr == nil {
						fmt.Fprintf(os.Stderr, "spixr: warning: %s is not available; using %s\n", abs, home)
						return home, entries, "", 0
					}
				}
			}
		}
		if statErr == nil {
			statErr = fmt.Errorf("not a directory")
		}
		fmt.Fprintf(os.Stderr, "spixr: cannot open start_dir %q: %v\n", cfg.StartDir, statErr)
		return "", nil, "", 1
	}
	entries, err = scan.Scan(abs, scanOpts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "spixr: %v\n", err)
		return "", nil, "", 1
	}
	return abs, entries, "", 0
}
