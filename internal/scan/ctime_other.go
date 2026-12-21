//go:build !linux

package scan

import (
	"os"
	"time"
)

// infoCTime falls back to mtime on platforms where the inode change time is
// not exposed through syscall.Stat_t. Spixr targets Linux; this keeps the
// package buildable elsewhere.
func infoCTime(info os.FileInfo) time.Time {
	if info == nil {
		return time.Time{}
	}
	return info.ModTime()
}
