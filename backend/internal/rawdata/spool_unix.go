//go:build linux || darwin

package rawdata

import (
	"os"

	"golang.org/x/sys/unix"
)

func lockSpool(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}

func diskAvailable(path string, required int64) bool {
	var stats unix.Statfs_t
	if err := unix.Statfs(path, &stats); err != nil || stats.Bsize <= 0 {
		return false
	}
	blocks := uint64((required + int64(stats.Bsize) - 1) / int64(stats.Bsize))
	return stats.Bavail >= blocks
}
