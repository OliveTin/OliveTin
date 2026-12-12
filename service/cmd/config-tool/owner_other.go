//go:build !unix

package main

// fileOwnerOf reports that file ownership is not kept on this platform, where
// files do not have a Unix user and group.
func fileOwnerOf(string) (int, int, error) {
	return 0, 0, errOwnershipUnsupported
}
