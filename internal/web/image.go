package web

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"strconv"

	"spixr/internal/imaging"
)

// imageMeta is header-only image information used for state responses and
// validation.
type imageMeta struct {
	Width  int
	Height int
	Format string
}

// inspectImage decodes only the image header. It enforces the megapixel limit
// before any full decode and reports dimensions oriented per EXIF.
func inspectImage(path string, maxMegapixels int) (imageMeta, error) {
	f, err := os.Open(path)
	if err != nil {
		return imageMeta{}, fmt.Errorf("web: open %q: %w", path, err)
	}
	defer f.Close()

	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return imageMeta{}, fmt.Errorf("%w: %s", imaging.ErrUnsupported, path)
		}
		return imageMeta{}, fmt.Errorf("web: read image header %q: %w", path, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return imageMeta{}, fmt.Errorf("web: %q: invalid image dimensions %dx%d", path, cfg.Width, cfg.Height)
	}
	if maxMegapixels > 0 {
		limit := int64(maxMegapixels) * 1_000_000
		w, h := int64(cfg.Width), int64(cfg.Height)
		if w > limit/h {
			return imageMeta{}, fmt.Errorf("%w: %dx%d exceeds %d MP", imaging.ErrTooLarge, cfg.Width, cfg.Height, maxMegapixels)
		}
	}

	orientation := imaging.Orientation(path)
	width, height := cfg.Width, cfg.Height
	if orientation >= 5 && orientation <= 8 {
		width, height = height, width
	}
	return imageMeta{Width: width, Height: height, Format: format}, nil
}

func friendlyImageError(err error, maxMegapixels int) string {
	switch {
	case errors.Is(err, imaging.ErrTooLarge):
		return fmt.Sprintf("image exceeds the %d MP limit", maxMegapixels)
	case errors.Is(err, imaging.ErrUnsupported):
		return "unsupported image format"
	case errors.Is(err, os.ErrNotExist):
		return "file no longer exists"
	case errors.Is(err, os.ErrPermission):
		return "permission denied"
	default:
		return "could not decode image (file may be corrupt)"
	}
}

func imageContentType(format string) string {
	switch format {
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "bmp":
		return "image/bmp"
	case "tiff":
		return "image/tiff"
	default:
		return ""
	}
}

func (s *Server) handleImage(w http.ResponseWriter, r *http.Request, sid, snapshotStr, indexStr string) {
	sess := s.getSession(sid)
	if sess == nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	snapshot, err := strconv.ParseInt(snapshotStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	index, err := strconv.Atoi(indexStr)
	if err != nil {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}

	sess.mu.Lock()
	if snapshot != sess.snapshot || index < 0 || index >= len(sess.entries) {
		sess.mu.Unlock()
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	entry := sess.entries[index]
	sess.mu.Unlock()

	if entry.Path == "" || !s.pathWithinRoots(entry.Path) {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	f, err := os.Open(entry.Path)
	if err != nil {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	_, format, err := image.DecodeConfig(f)
	if err != nil {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	contentType := imageContentType(format)
	if contentType == "" {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}

	ctime := entry.CTime
	if ctime.IsZero() {
		ctime = info.ModTime()
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d",
		entry.Path, info.Size(), info.ModTime().UnixNano(), ctime.UnixNano())))
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("ETag", etag)
	http.ServeContent(w, r, "", info.ModTime(), f)
}
