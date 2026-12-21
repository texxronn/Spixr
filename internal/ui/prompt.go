package ui

import (
	"os"
	"path/filepath"
	"strings"

	"spixr/internal/config"
	"spixr/internal/recent"
)

const (
	// maxPromptDirs is the number of directory-completion rows shown at once.
	maxPromptDirs = 5
)

type promptSuggestion struct {
	text  string // inserted into the input when accepted
	label string // shown in the suggestion list
}

// splitCompletion splits input into the directory prefix (including its
// trailing slash, or "" when the input has no slash) and the partial name
// being completed.
func splitCompletion(input string) (dirPrefix, namePrefix string) {
	if idx := strings.LastIndexByte(input, '/'); idx >= 0 {
		return input[:idx+1], input[idx+1:]
	}
	return "", input
}

// completeDirs returns up to limit directory-name completions for input.
// Relative directory prefixes resolve against rootDir; "~" and absolute paths
// work as they do in the open prompt. Only directories are suggested; hidden
// directories are included only when the typed name prefix starts with ".".
func completeDirs(input, rootDir string, limit int) []promptSuggestion {
	if limit <= 0 {
		return nil
	}
	dirPrefix, namePrefix := splitCompletion(input)

	resolved := rootDir
	if dirPrefix != "" {
		expanded, err := config.ExpandHome(dirPrefix)
		if err != nil {
			return nil
		}
		if filepath.IsAbs(expanded) {
			resolved = filepath.Clean(expanded)
		} else {
			resolved = filepath.Join(rootDir, expanded)
		}
	}
	entries, err := os.ReadDir(resolved)
	if err != nil {
		return nil
	}

	showHidden := strings.HasPrefix(namePrefix, ".")
	out := make([]promptSuggestion, 0, limit)
	for _, ent := range entries {
		if len(out) >= limit {
			break
		}
		name := ent.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		if !strings.HasPrefix(name, namePrefix) {
			continue
		}
		isDir := ent.IsDir()
		if !isDir && ent.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(filepath.Join(resolved, name)); err == nil && fi.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		text := dirPrefix + name + "/"
		out = append(out, promptSuggestion{text: text, label: text})
	}
	return out
}

// recentSuggestions returns the remembered recent folders as suggestions.
func (a *App) recentSuggestions() []promptSuggestion {
	out := make([]promptSuggestion, 0, len(a.recents))
	for _, dir := range a.recents {
		if dir == "" {
			continue
		}
		out = append(out, promptSuggestion{text: dir, label: shortenHome(dir)})
	}
	return out
}

// promptSuggestions returns the open prompt's current aid list: recent folders
// while the input is empty, directory completions once something is typed.
func (a *App) promptSuggestions(input string) []promptSuggestion {
	if strings.TrimSpace(input) == "" {
		return a.recentSuggestions()
	}
	return completeDirs(input, a.rootDir, maxPromptDirs)
}

func (a *App) selectedSuggestion(sugs []promptSuggestion) (promptSuggestion, bool) {
	if len(sugs) == 0 {
		return promptSuggestion{}, false
	}
	idx := a.completionIdx
	if idx < 0 || idx >= len(sugs) {
		idx = 0
	}
	return sugs[idx], true
}

// setPromptText replaces the prompt contents and puts the caret at the end.
func (a *App) setPromptText(text string) {
	a.promptEditor.SetText(text)
	n := len([]rune(text))
	a.promptEditor.SetCaret(n, n)
}

// applySelectedSuggestion replaces the prompt input with the highlighted
// suggestion (recent folder or directory completion).
func (a *App) applySelectedSuggestion() bool {
	sugs := a.promptSuggestions(a.promptEditor.Text())
	s, ok := a.selectedSuggestion(sugs)
	if !ok {
		return false
	}
	a.setPromptText(s.text)
	a.completionIdx = 0
	a.promptErr = ""
	return true
}

// moveSuggestionSelection cycles the highlighted suggestion by delta.
func (a *App) moveSuggestionSelection(delta int) {
	sugs := a.promptSuggestions(a.promptEditor.Text())
	if len(sugs) == 0 {
		a.completionIdx = 0
		return
	}
	idx := a.completionIdx
	if idx < 0 || idx >= len(sugs) {
		idx = 0
	}
	idx = (idx + delta) % len(sugs)
	if idx < 0 {
		idx += len(sugs)
	}
	a.completionIdx = idx
}

// shortenHome replaces the user's home-directory prefix with "~" for display.
func shortenHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	home = filepath.Clean(home)
	if path == home {
		return "~"
	}
	if strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + path[len(home):]
	}
	return path
}

// rememberDir records path at the front of the recent-folder list (max 4) and
// persists it. Failures are ignored: state persistence is best-effort.
func (a *App) rememberDir(path string) {
	norm := recent.Normalize(path)
	if norm == "" {
		return
	}
	a.recents = recent.Add(norm, a.recents)
	_ = recent.Save(a.recents)
}
