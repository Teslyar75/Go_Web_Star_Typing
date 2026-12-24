//go:build !windows

package main

import "syscall"

// freeSpace — доля свободного места на диске.
func freeSpace(dir string) (float64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return float64(s.Bavail) / float64(max(s.Blocks, 1)), nil
}
