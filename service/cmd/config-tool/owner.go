package main

import (
	"errors"
	"os"
)

// errOwnershipUnsupported is returned by fileOwnerOf on platforms where files
// do not have a Unix user and group, so there is no owner to keep.
var errOwnershipUnsupported = errors.New("file ownership is not supported on this platform")

// chownFile is a variable so tests can check the ids it is given.
var chownFile = func(f *os.File, uid, gid int) error {
	return f.Chown(uid, gid)
}

// lookupOwner is a variable so tests can make the owner lookup fail.
var lookupOwner = fileOwnerOf

// keepOwner gives tmp the user and group that own path, so that replacing the
// config (for example when run with sudo) does not hand it to another user.
// Only a platform without file ownership is skipped; any other failure to
// read the owner is returned, so the config is not replaced.
func keepOwner(tmp *os.File, path string) error {
	uid, gid, err := lookupOwner(path)
	if errors.Is(err, errOwnershipUnsupported) {
		return nil
	}

	if err != nil {
		return err
	}

	return chownFile(tmp, uid, gid)
}
