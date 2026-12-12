//go:build unix

package main

import (
	"os"
	"syscall"
)

// fileOwnerOf returns the user and group that own path.
func fileOwnerOf(path string) (int, int, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, false
	}

	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}

	return int(st.Uid), int(st.Gid), true
}
