package main

import "os"

// chownFile is a variable so tests can check the ids it is given.
var chownFile = func(f *os.File, uid, gid int) error {
	return f.Chown(uid, gid)
}

// keepOwner gives tmp the user and group that own path, so that replacing the
// config (for example when run with sudo) does not hand it to another user.
func keepOwner(tmp *os.File, path string) error {
	uid, gid, ok := fileOwnerOf(path)
	if !ok {
		return nil
	}

	return chownFile(tmp, uid, gid)
}
