//go:build !windows

package api

import "golang.org/x/sys/unix"

func queryDiskSpace(dir string) (freeBytes, totalBytes uint64) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, 0
	}
	free := stat.Bavail * uint64(stat.Bsize)
	total := stat.Blocks * uint64(stat.Bsize)
	return free, total
}
