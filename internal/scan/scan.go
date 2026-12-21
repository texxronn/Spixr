// Package scan discovers supported image files in a directory tree and
// provides stable, deterministic sorting for the resulting entries.
//
// The package is strictly read-only: it only stats and lists files.
package scan

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Entry describes a supported image file found by Scan or EntryForFile.
type Entry struct {
	Path    string    // absolute, cleaned path
	Name    string    // base name
	Size    int64     // size in bytes of the target regular file
	ModTime time.Time // modification time of the target regular file
	CTime   time.Time // inode change time ("saved" time); equals ModTime off Linux
}

// Options controls directory traversal and result ordering for Scan.
type Options struct {
	Recursive     bool
	IncludeHidden bool
	Sort          string // "natural" | "name" | "modified" | "ctime" | "ctime-oldest" | "size"
}

// Extensions is the base set of supported image file extensions, including
// the leading dot. Keys are lowercase; IsImageName matches case-insensitively.
var Extensions = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
	".bmp":  true,
	".tif":  true,
	".tiff": true,
	".gif":  true,
}

// IsImageName reports whether name has a supported image extension,
// compared case-insensitively.
func IsImageName(name string) bool {
	ext := filepath.Ext(name)
	if ext == "" {
		return false
	}
	return Extensions[strings.ToLower(ext)]
}

// Scan collects supported image files under root.
//
// root may be relative; all returned Entry paths are absolute and cleaned.
// Files whose base name starts with "." are skipped unless opts.IncludeHidden
// is set, and the same applies to directories that are not descended. A root
// passed explicitly is always scanned, even if its own name starts with ".".
// The root itself may be a symlink to a directory because it was explicitly
// selected by the caller.
//
// When opts.Recursive is true, real subdirectories are traversed. Directory
// symlinks encountered inside the tree are never followed, which prevents loops. Symbolic links to regular
// files are included when their own name has a supported extension; their
// target's size, modification time, and change time are reported. Broken or unstat-able
// entries are skipped. Unreadable subdirectories are skipped without aborting
// the scan, while an unreadable root or a root that is not a directory is an
// error.
//
// The result is sorted according to opts.Sort. An unknown sort value falls
// back to natural order.
func Scan(root string, opts Options) ([]Entry, error) {
	if root == "" {
		return nil, fmt.Errorf("scan: empty root path")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("scan: resolve root %q: %w", root, err)
	}
	absRoot = filepath.Clean(absRoot)

	info, err := os.Stat(absRoot)
	if err != nil {
		return nil, fmt.Errorf("scan: stat root %q: %w", absRoot, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("scan: root %q is not a directory", absRoot)
	}

	dirEntries, err := os.ReadDir(absRoot)
	if err != nil {
		return nil, fmt.Errorf("scan: read root %q: %w", absRoot, err)
	}

	var entries []Entry
	collectDir(absRoot, dirEntries, opts, &entries)
	sortEntries(entries, opts.Sort)
	return entries, nil
}

// collectDir inspects the already-read entries of dir and appends matching
// image files to out. When recursive traversal is requested it recurses into
// real subdirectories, silently skipping those that cannot be read.
func collectDir(dir string, dirEntries []os.DirEntry, opts Options, out *[]Entry) {
	var subdirs []string

	for _, de := range dirEntries {
		name := de.Name()
		if !opts.IncludeHidden && isHiddenName(name) {
			continue
		}

		full := filepath.Join(dir, name)
		info, err := de.Info()
		if err != nil {
			// Entry disappeared or cannot be stat-ed: skip it.
			continue
		}

		if info.Mode()&os.ModeSymlink != 0 {
			// Follow file symlinks only far enough to check their target.
			// Directory symlinks are never followed, so loops are impossible.
			targetInfo, err := os.Stat(full)
			if err != nil || !targetInfo.Mode().IsRegular() {
				continue
			}
			if IsImageName(name) {
				*out = append(*out, Entry{
					Path:    full,
					Name:    name,
					Size:    targetInfo.Size(),
					ModTime: targetInfo.ModTime(),
					CTime:   infoCTime(targetInfo),
				})
			}
			continue
		}

		if info.IsDir() {
			if opts.Recursive {
				subdirs = append(subdirs, full)
			}
			continue
		}

		if !info.Mode().IsRegular() || !IsImageName(name) {
			continue
		}
		*out = append(*out, Entry{
			Path:    full,
			Name:    name,
			Size:    info.Size(),
			ModTime: info.ModTime(),
			CTime:   infoCTime(info),
		})
	}

	if !opts.Recursive {
		return
	}
	for _, sub := range subdirs {
		children, err := os.ReadDir(sub)
		if err != nil {
			// Unreadable or vanished subdirectory: skip this subtree.
			continue
		}
		collectDir(sub, children, opts, out)
	}
}

// EntryForFile builds an Entry for a single explicit file path.
//
// The path is made absolute and cleaned. The file must exist, have a supported
// image extension, and resolve (following symbolic links) to a regular file.
func EntryForFile(path string) (Entry, error) {
	if path == "" {
		return Entry{}, fmt.Errorf("scan: empty path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return Entry{}, fmt.Errorf("scan: resolve path %q: %w", path, err)
	}
	abs = filepath.Clean(abs)
	name := filepath.Base(abs)
	if !IsImageName(name) {
		return Entry{}, fmt.Errorf("scan: %q does not have a supported image extension", path)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return Entry{}, fmt.Errorf("scan: stat %q: %w", abs, err)
	}
	if !info.Mode().IsRegular() {
		return Entry{}, fmt.Errorf("scan: %q is not a regular file", path)
	}
	return Entry{
		Path:    abs,
		Name:    name,
		Size:    info.Size(),
		ModTime: info.ModTime(),
		CTime:   infoCTime(info),
	}, nil
}

func isHiddenName(name string) bool {
	return strings.HasPrefix(name, ".")
}

// sortEntries orders entries in place according to sortBy. Unknown values
// fall back to natural order.
func sortEntries(entries []Entry, sortBy string) {
	switch sortBy {
	case "name":
		sort.SliceStable(entries, func(i, j int) bool {
			return compareByName(entries[i], entries[j]) < 0
		})
	case "modified":
		sort.SliceStable(entries, func(i, j int) bool {
			return compareByModified(entries[i], entries[j]) < 0
		})
	case "ctime":
		sort.SliceStable(entries, func(i, j int) bool {
			return compareByCTime(entries[i], entries[j]) < 0
		})
	case "ctime-oldest":
		sort.SliceStable(entries, func(i, j int) bool {
			return compareByCTimeOldest(entries[i], entries[j]) < 0
		})
	case "size":
		sort.SliceStable(entries, func(i, j int) bool {
			return compareBySize(entries[i], entries[j]) < 0
		})
	default: // "natural" and any unknown value
		sort.SliceStable(entries, func(i, j int) bool {
			return compareByNatural(entries[i], entries[j]) < 0
		})
	}
}

func compareByNatural(a, b Entry) int {
	if c := naturalCompare(a.Name, b.Name); c != 0 {
		return c
	}
	return strings.Compare(a.Path, b.Path)
}

func compareByName(a, b Entry) int {
	la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
	if c := strings.Compare(la, lb); c != 0 {
		return c
	}
	if c := strings.Compare(a.Path, b.Path); c != 0 {
		return c
	}
	return strings.Compare(a.Name, b.Name)
}

func compareByModified(a, b Entry) int {
	if !a.ModTime.Equal(b.ModTime) {
		if a.ModTime.After(b.ModTime) {
			return -1 // newest first
		}
		return 1
	}
	if c := naturalCompare(a.Name, b.Name); c != 0 {
		return c
	}
	return strings.Compare(a.Path, b.Path)
}

func compareByCTime(a, b Entry) int {
	if !a.CTime.Equal(b.CTime) {
		if a.CTime.After(b.CTime) {
			return -1 // newest first
		}
		return 1
	}
	if c := naturalCompare(a.Name, b.Name); c != 0 {
		return c
	}
	return strings.Compare(a.Path, b.Path)
}

func compareByCTimeOldest(a, b Entry) int {
	if !a.CTime.Equal(b.CTime) {
		if a.CTime.Before(b.CTime) {
			return -1 // oldest first
		}
		return 1
	}
	if c := naturalCompare(a.Name, b.Name); c != 0 {
		return c
	}
	return strings.Compare(a.Path, b.Path)
}

func compareBySize(a, b Entry) int {
	if a.Size != b.Size {
		if a.Size > b.Size {
			return -1 // largest first
		}
		return 1
	}
	if c := naturalCompare(a.Name, b.Name); c != 0 {
		return c
	}
	return strings.Compare(a.Path, b.Path)
}
