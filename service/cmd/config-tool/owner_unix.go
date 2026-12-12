//go:build unix

package main

import (
	"fmt"
	"os"
	"syscall"
)

// fileOwnerOf returns the user and group that own path.
func fileOwnerOf(path string) (int, int, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, err
	}

	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, fmt.Errorf("cannot read the owner of %s", path)
	}

	return int(st.Uid), int(st.Gid), nil
}
