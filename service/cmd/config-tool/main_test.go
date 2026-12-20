package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBackupOriginalConfigIsPrivate(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte("authLocalUsers: {}\n"), 0o644))

	backupOriginalConfig(configPath)

	info, err := os.Stat(filepath.Join(dir, "config.original.yaml"))
	require.NoError(t, err)
	assertPermissions(t, os.FileMode(0o600), info)
}

func TestWriteFileAtomicKeepsModeAndLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte("old: true\n"), 0o640))
	require.NoError(t, os.Chmod(configPath, 0o640))

	require.NoError(t, writeFileAtomic(configPath, []byte("new: true\n")))

	data, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Equal(t, "new: true\n", string(data))

	info, err := os.Stat(configPath)
	require.NoError(t, err)
	assertPermissions(t, os.FileMode(0o640), info)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file may be left behind")
}

func TestWriteFileAtomicWritesThroughSymlink(t *testing.T) {
	targetDir := t.TempDir()
	linkDir := t.TempDir()
	target := filepath.Join(targetDir, "config.yaml")
	link := filepath.Join(linkDir, "config.yaml")
	require.NoError(t, os.WriteFile(target, []byte("old: true\n"), 0o600))
	require.NoError(t, os.Symlink(target, link))

	require.NoError(t, writeFileAtomic(link, []byte("new: true\n")))

	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "new: true\n", string(data), "the link target holds the new config")

	info, err := os.Lstat(link)
	require.NoError(t, err)
	assert.Equal(t, os.ModeSymlink, info.Mode()&os.ModeSymlink, "the link is kept")

	entries, err := os.ReadDir(targetDir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file may be left behind")
}

func TestWriteFileAtomicGivesTempFileTheOriginalOwner(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte("old: true\n"), 0o600))

	wantUID, wantGID, err := fileOwnerOf(configPath)
	if errors.Is(err, errOwnershipUnsupported) {
		t.Skip("file ownership is not available on this platform")
	}
	require.NoError(t, err)

	var gotUID, gotGID int
	called := false
	stubChown(t, func(f *os.File, uid, gid int) error {
		called = true
		gotUID, gotGID = uid, gid
		return f.Chown(uid, gid)
	})

	require.NoError(t, writeFileAtomic(configPath, []byte("new: true\n")))

	assert.True(t, called, "the temporary file is given the original owner")
	assert.Equal(t, wantUID, gotUID)
	assert.Equal(t, wantGID, gotGID)
}

func TestWriteFileAtomicKeepsConfigWhenOwnerCannotBeKept(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte("old: true\n"), 0o600))

	if _, _, err := fileOwnerOf(configPath); errors.Is(err, errOwnershipUnsupported) {
		t.Skip("file ownership is not available on this platform")
	}

	stubChown(t, func(*os.File, int, int) error { return errors.New("operation not permitted") })

	require.Error(t, writeFileAtomic(configPath, []byte("new: true\n")))
	assertConfigUnchanged(t, dir, configPath)
}

func TestWriteFileAtomicKeepsConfigWhenOwnerCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte("old: true\n"), 0o600))

	if _, _, err := fileOwnerOf(configPath); errors.Is(err, errOwnershipUnsupported) {
		t.Skip("file ownership is not available on this platform")
	}

	stubLookupOwner(t, func(string) (int, int, error) { return 0, 0, errors.New("stat failed") })
	stubChown(t, func(*os.File, int, int) error {
		t.Error("the temporary file must not be given an owner when the lookup failed")
		return nil
	})

	require.Error(t, writeFileAtomic(configPath, []byte("new: true\n")))
	assertConfigUnchanged(t, dir, configPath)
}

func TestKeepOwnerSkipsPlatformsWithoutOwnership(t *testing.T) {
	stubLookupOwner(t, func(string) (int, int, error) { return 0, 0, errOwnershipUnsupported })
	stubChown(t, func(*os.File, int, int) error {
		t.Error("chown must not be called when the platform has no file ownership")
		return nil
	})

	assert.NoError(t, keepOwner(nil, "config.yaml"))
}

func assertConfigUnchanged(t *testing.T, dir, configPath string) {
	t.Helper()

	data, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Equal(t, "old: true\n", string(data), "the config is not replaced")

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file may be left behind")
}

func stubLookupOwner(t *testing.T, fn func(string) (int, int, error)) {
	t.Helper()
	orig := lookupOwner
	lookupOwner = fn
	t.Cleanup(func() { lookupOwner = orig })
}

func stubChown(t *testing.T, fn func(*os.File, int, int) error) {
	t.Helper()
	orig := chownFile
	chownFile = fn
	t.Cleanup(func() { chownFile = orig })
}

// Windows does not have Unix permission bits; Go reports 0666 or 0444 there.
func assertPermissions(t *testing.T, want os.FileMode, info os.FileInfo) {
	t.Helper()

	if runtime.GOOS == "windows" {
		return
	}

	assert.Equal(t, want, info.Mode().Perm())
}

func TestFailedBackupLeavesNoPartialBackup(t *testing.T) {
	dir := t.TempDir()
	backupPath := filepath.Join(dir, "config.original.yaml")

	original := writeBackupData
	t.Cleanup(func() { writeBackupData = original })
	writeBackupData = func(file *os.File, data []byte) error {
		_, _ = file.Write(data[:3])
		_ = file.Close()
		return errors.New("disk full")
	}

	require.Error(t, writeNewPrivateFile(backupPath, []byte("authLocalUsers: {}\n")))

	_, err := os.Stat(backupPath)
	assert.True(t, os.IsNotExist(err), "a partial backup would make the next run skip the backup")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries, "no temporary file may be left behind")
}

func TestBackupIsNotReplacedIfItAppearsWhileWriting(t *testing.T) {
	dir := t.TempDir()
	backupPath := filepath.Join(dir, "config.original.yaml")
	require.NoError(t, os.WriteFile(backupPath, []byte("first: true\n"), 0o600))

	require.Error(t, writeNewPrivateFile(backupPath, []byte("second: true\n")))

	data, err := os.ReadFile(backupPath)
	require.NoError(t, err)
	assert.Equal(t, "first: true\n", string(data))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file may be left behind")
}
