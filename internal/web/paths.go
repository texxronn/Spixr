package web

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"spixr/internal/config"
	"spixr/internal/recent"
	"spixr/internal/scan"
)

const (
	maxCompletions       = 5
	maxRecentSuggestions = recent.Max
)

// resolveRoots canonicalizes the allowed roots and verifies that the startup
// folder is a directory inside them. The returned startDir is the cleaned
// absolute startup folder as supplied (not symlink-resolved), while roots are
// absolute real paths.
func resolveRoots(cfg config.Config, rootDir string) (roots []string, startDir string, err error) {
	rawStart := strings.TrimSpace(rootDir)
	if rawStart == "" || strings.IndexByte(rawStart, 0) >= 0 {
		return nil, "", errors.New("startup folder is empty")
	}
	expandedStart, err := config.ExpandHome(rawStart)
	if err != nil {
		return nil, "", err
	}
	absStart, err := filepath.Abs(expandedStart)
	if err != nil {
		return nil, "", fmt.Errorf("resolve startup folder %q: %w", rootDir, err)
	}
	absStart = filepath.Clean(absStart)
	realStart, err := filepath.EvalSymlinks(absStart)
	if err != nil {
		return nil, "", fmt.Errorf("startup folder %q: %w", absStart, err)
	}
	realStart = filepath.Clean(realStart)
	st, err := os.Stat(realStart)
	if err != nil {
		return nil, "", fmt.Errorf("startup folder %q: %w", absStart, err)
	}
	if !st.IsDir() {
		return nil, "", fmt.Errorf("startup folder %q is not a directory", absStart)
	}

	if len(cfg.Web.Roots) == 0 {
		roots = []string{realStart}
	} else {
		seen := make(map[string]struct{}, len(cfg.Web.Roots))
		for _, raw := range cfg.Web.Roots {
			r := strings.TrimSpace(raw)
			if r == "" || strings.IndexByte(r, 0) >= 0 {
				return nil, "", fmt.Errorf("web.roots: invalid root entry %q", raw)
			}
			exp, err := config.ExpandHome(r)
			if err != nil {
				return nil, "", fmt.Errorf("web.roots: %q: %w", r, err)
			}
			abs, err := filepath.Abs(exp)
			if err != nil {
				return nil, "", fmt.Errorf("web.roots: %q: %w", r, err)
			}
			real, err := filepath.EvalSymlinks(filepath.Clean(abs))
			if err != nil {
				return nil, "", fmt.Errorf("web.roots: %q: %w", r, err)
			}
			real = filepath.Clean(real)
			info, err := os.Stat(real)
			if err != nil {
				return nil, "", fmt.Errorf("web.roots: %q: %w", r, err)
			}
			if !info.IsDir() {
				return nil, "", fmt.Errorf("web.roots: %q is not a directory", r)
			}
			if _, dup := seen[real]; dup {
				continue
			}
			seen[real] = struct{}{}
			roots = append(roots, real)
		}
	}

	allowed := false
	for _, root := range roots {
		if isPathWithin(root, realStart) {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, "", fmt.Errorf("startup folder %s is outside web.roots; pass a path inside an allowed root or add it to [web] roots / --web-root", realStart)
	}
	return roots, absStart, nil
}

// isPathWithin reports whether p is root itself or a subpath of root. Both
// paths must be clean and absolute; comparison is separator-aware.
func isPathWithin(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

// pathWithinRoots reports whether p exists and its symlink-resolved absolute
// path lies within one of the server's allowed roots.
func (s *Server) pathWithinRoots(p string) bool {
	if p == "" {
		return false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(abs))
	if err != nil {
		return false
	}
	return s.realWithinRoots(filepath.Clean(real))
}

func (s *Server) realWithinRoots(real string) bool {
	for _, root := range s.roots {
		if isPathWithin(root, real) {
			return true
		}
	}
	return false
}

// entryWithinRoots is like pathWithinRoots but tolerates a missing final
// component by resolving the parent directory, so startup snapshots can keep
// entries that vanished and report them as failed during validation.
func (s *Server) entryWithinRoots(p string) bool {
	if p == "" {
		return false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	abs = filepath.Clean(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return s.realWithinRoots(filepath.Clean(real))
	}
	parent := filepath.Dir(abs)
	if realParent, err := filepath.EvalSymlinks(parent); err == nil {
		return s.realWithinRoots(filepath.Join(realParent, filepath.Base(abs)))
	}
	return s.realWithinRoots(abs)
}

func (s *Server) dirWithinRoots(p string) bool {
	if !s.pathWithinRoots(p) {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// scanFiltered scans folder and drops entries whose real paths resolve
// outside the allowed roots.
func (s *Server) scanFiltered(folder, sortBy string, recursive, hidden bool) ([]scan.Entry, error) {
	entries, err := scan.Scan(folder, scan.Options{
		Recursive:     recursive,
		IncludeHidden: hidden,
		Sort:          sortBy,
	})
	if err != nil {
		return nil, err
	}
	out := make([]scan.Entry, 0, len(entries))
	for _, entry := range entries {
		if !s.pathWithinRoots(entry.Path) {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

func (s *Server) filterStartupEntries(entries []scan.Entry) []scan.Entry {
	out := make([]scan.Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.Path == "" {
			continue
		}
		abs, err := filepath.Abs(entry.Path)
		if err != nil {
			continue
		}
		entry.Path = filepath.Clean(abs)
		if entry.Name == "" {
			entry.Name = filepath.Base(entry.Path)
		}
		if !s.entryWithinRoots(entry.Path) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// openPath validates an open-request path against the allowed roots and scans
// the resulting folder. It does not mutate any session state.
func (s *Server) openPath(folder, input, sortBy string) (newFolder, selectPath string, entries []scan.Entry, err error) {
	p := strings.TrimSpace(input)
	if p == "" {
		return "", "", nil, errors.New("Enter a directory path, for example ~/Pictures")
	}
	p, err = config.ExpandHome(p)
	if err != nil {
		return "", "", nil, err
	}
	if !filepath.IsAbs(p) && folder != "" {
		p = filepath.Join(folder, p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", "", nil, err
	}
	abs = filepath.Clean(abs)

	info, err := os.Stat(abs)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return "", "", nil, fmt.Errorf("Not found: %s", abs)
		case errors.Is(err, os.ErrPermission):
			return "", "", nil, fmt.Errorf("Permission denied: %s", abs)
		default:
			return "", "", nil, fmt.Errorf("Cannot open %s: %v", abs, err)
		}
	}

	root := abs
	selectPath = ""
	var selected scan.Entry
	if !info.IsDir() {
		entry, err := scan.EntryForFile(abs)
		if err != nil {
			return "", "", nil, fmt.Errorf("Not a supported image or folder: %s", abs)
		}
		selected = entry
		root = filepath.Dir(abs)
		selectPath = entry.Path
	}

	if !s.pathWithinRoots(abs) || !s.pathWithinRoots(root) {
		return "", "", nil, fmt.Errorf("Outside allowed folders: %s", abs)
	}

	entries, err = s.scanFiltered(root, sortBy, s.cfg.Recursive, s.cfg.IncludeHidden)
	if err != nil {
		return "", "", nil, fmt.Errorf("Cannot read %s: %v", root, err)
	}
	if selectPath != "" {
		found := false
		for _, e := range entries {
			if e.Path == selectPath {
				found = true
				break
			}
		}
		if !found && s.pathWithinRoots(selected.Path) {
			entries = append(entries, selected)
		}
	}
	return root, selectPath, entries, nil
}

type suggestionJSON struct {
	Text   string `json:"text"`
	Label  string `json:"label"`
	Recent bool   `json:"recent"`
}

type suggestionsResponse struct {
	Suggestions []suggestionJSON `json:"suggestions"`
}

func splitCompletion(input string) (dirPrefix, namePrefix string) {
	if idx := strings.LastIndexByte(input, '/'); idx >= 0 {
		return input[:idx+1], input[idx+1:]
	}
	return "", input
}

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

func (s *Server) rememberRecent(path string) {
	norm := recent.Normalize(path)
	if norm == "" {
		return
	}
	s.recentMu.Lock()
	defer s.recentMu.Unlock()
	s.recents = recent.Add(norm, s.recents)
	_ = recent.Save(s.recents)
}

func (s *Server) recentSuggestions() []suggestionJSON {
	s.recentMu.Lock()
	list := append([]string(nil), s.recents...)
	s.recentMu.Unlock()

	out := make([]suggestionJSON, 0, maxRecentSuggestions)
	seen := make(map[string]struct{}, maxRecentSuggestions)
	for _, p := range list {
		if len(out) >= maxRecentSuggestions {
			break
		}
		norm := recent.Normalize(p)
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		if !s.dirWithinRoots(norm) {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, suggestionJSON{
			Text:   norm,
			Label:  shortenHome(norm),
			Recent: true,
		})
	}
	return out
}

func (s *Server) suggestions(folder, input string) []suggestionJSON {
	if strings.TrimSpace(input) == "" {
		return s.recentSuggestions()
	}
	empty := make([]suggestionJSON, 0)

	dirPrefix, namePrefix := splitCompletion(input)
	resolved := folder
	if dirPrefix != "" {
		expanded, err := config.ExpandHome(dirPrefix)
		if err != nil {
			return empty
		}
		if filepath.IsAbs(expanded) {
			resolved = filepath.Clean(expanded)
		} else if folder != "" {
			resolved = filepath.Join(folder, expanded)
		} else {
			resolved = filepath.Clean(expanded)
		}
	}
	if resolved == "" || !s.dirWithinRoots(resolved) {
		return empty
	}
	entries, err := os.ReadDir(resolved)
	if err != nil {
		return empty
	}

	showHidden := strings.HasPrefix(namePrefix, ".")
	out := make([]suggestionJSON, 0, maxCompletions)
	for _, ent := range entries {
		if len(out) >= maxCompletions {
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
		full := filepath.Join(resolved, name)
		if !isDir && ent.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(full); err == nil && info.IsDir() && s.pathWithinRoots(full) {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		text := dirPrefix + name + "/"
		out = append(out, suggestionJSON{Text: text, Label: text, Recent: false})
	}
	return out
}
