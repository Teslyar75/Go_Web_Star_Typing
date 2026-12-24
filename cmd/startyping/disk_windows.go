package main

import "golang.org/x/sys/windows"

// freeSpace — доля свободного места на диске.
func freeSpace(dir string) (float64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free, total uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, nil); err != nil {
		return 0, err
	}
	return float64(free) / float64(max(total, 1)), nil
}
