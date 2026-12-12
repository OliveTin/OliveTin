package main

import (
	"os"
	"path/filepath"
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
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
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
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file may be left behind")
}
