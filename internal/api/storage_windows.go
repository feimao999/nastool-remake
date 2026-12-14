//go:build windows

package api

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func queryDiskSpace(dir string) (freeBytes, totalBytes uint64) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	ptr, err := windows.UTF16PtrFromString(abs)
	if err != nil {
		return 0, 0
	}
	var freeAvail, total, freeTotal uint64
	if err := windows.GetDiskFreeSpaceEx(ptr, &freeAvail, &total, &freeTotal); err != nil {
		return 0, 0
	}
	return freeAvail, total
}
