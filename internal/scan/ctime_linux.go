//go:build linux

package scan

import (
	"os"
	"syscall"
	"time"
)

// infoCTime returns the inode status-change time (ctime). On Linux this is
// updated whenever the file is written, created, renamed over, or has its
// metadata changed; for downloaded files it therefore tracks when the file
// last landed or changed on disk, even when the downloader restored the
// server's modification time (mtime).
func infoCTime(info os.FileInfo) time.Time {
	if info == nil {
		return time.Time{}
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		return time.Unix(int64(st.Ctim.Sec), int64(st.Ctim.Nsec))
	}
	return info.ModTime()
}
