// Package recent persists Spixr's most recently opened directories in an XDG
// state file.
//
// State is stored as a JSON array of absolute directory paths, most recent
// first, capped at Max entries. Reading state is tolerant of missing, corrupt,
// or unreadable files and treats them as empty. Saving is atomic: the new
// contents are written to a temporary file in the same directory, synced,
// closed, and renamed over the destination so a failed write cannot destroy
// the previous state file.
package recent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Max is the maximum number of recent directories retained.
const Max = 4

const (
	stateDirName  = "spixr"
	stateFileName = "recent.json"
)

// StatePath returns $XDG_STATE_HOME/spixr/recent.json, falling back to
// ~/.local/state/spixr/recent.json when XDG_STATE_HOME is unset or empty.
func StatePath() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, stateDirName, stateFileName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("recent: resolve state path: %w", err)
	}
	if home == "" {
		return "", fmt.Errorf("recent: resolve state path: home directory is empty")
	}
	return filepath.Join(home, ".local", "state", stateDirName, stateFileName), nil
}

// Normalize returns path as a cleaned absolute path, or "" if path is empty or
// invalid. Leading and trailing whitespace is trimmed; paths containing a NUL
// byte are rejected. A leading "~" is not expanded (the UI is expected to
// expand it before calling Normalize).
func Normalize(path string) string {
	path = strings.TrimSpace(path)
	if path == "" || strings.IndexByte(path, 0) >= 0 {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	return filepath.Clean(abs)
}

// normalizeList returns a new, non-nil slice containing the valid normalized
// unique entries from list, in order, capped at Max.
func normalizeList(list []string) []string {
	out := make([]string, 0, Max)
	seen := make(map[string]struct{}, Max)
	for _, entry := range list {
		if len(out) == Max {
			break
		}
		p := Normalize(entry)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// Add returns a new list with path moved to the front, deduplicated and capped
// at Max. Existing entries are normalized and invalid/empty ones dropped.
// Pure function: does not mutate the input slice.
func Add(path string, list []string) []string {
	out := make([]string, 0, Max)
	seen := make(map[string]struct{}, Max)
	if p := Normalize(path); p != "" {
		out = append(out, p)
		seen[p] = struct{}{}
	}
	for _, entry := range list {
		if len(out) == Max {
			break
		}
		p := Normalize(entry)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// Load reads StatePath and returns up to Max normalized, de-duplicated paths
// that currently exist and are directories. Missing/corrupt/unreadable state
// or invalid entries are ignored (return nil/empty, no error, no writes).
func Load() []string {
	path, err := StatePath()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	// Decode via any so wrong top-level shapes and non-string elements are
	// rejected outright rather than partially accepted.
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	entries := make([]string, 0, len(items))
	for _, item := range items {
		entry, ok := item.(string)
		if !ok {
			return nil
		}
		entries = append(entries, entry)
	}

	var out []string
	seen := make(map[string]struct{}, Max)
	for _, entry := range entries {
		if len(out) == Max {
			break
		}
		p := Normalize(entry)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || !info.IsDir() {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// Save writes list (normalized, deduped, capped at Max) atomically as JSON.
// Creates the parent directory (0755) and writes the file with mode 0644
// using a temp file in the same directory + rename. Should not lose the
// original file if writing fails. Empty list is allowed (writes an empty JSON
// array). Existing non-directory entries are NOT filtered by Save.
func Save(list []string) error {
	statePath, err := StatePath()
	if err != nil {
		return err
	}

	entries := normalizeList(list)
	payload, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("recent: encode state: %w", err)
	}
	payload = append(payload, '\n')

	dir := filepath.Dir(statePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("recent: create state directory: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".recent-*.tmp")
	if err != nil {
		return fmt.Errorf("recent: create temp state file: %w", err)
	}
	tmpName := tmp.Name()
	removeTmp := true
	defer func() {
		if removeTmp {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("recent: set state file mode: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("recent: write state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("recent: sync state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("recent: close state file: %w", err)
	}
	if err := os.Rename(tmpName, statePath); err != nil {
		return fmt.Errorf("recent: replace state file: %w", err)
	}
	removeTmp = false
	return nil
}

// Remember loads, moves path to the front, saves and returns the new list.
// If StatePath/Save fails, it still returns the updated in-memory list along
// with the error. Empty/invalid path is a no-op returning Load(), nil.
func Remember(path string) ([]string, error) {
	if Normalize(path) == "" {
		return Load(), nil
	}
	updated := Add(path, Load())
	if err := Save(updated); err != nil {
		return updated, err
	}
	return updated, nil
}
