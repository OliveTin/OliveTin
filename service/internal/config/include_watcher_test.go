package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OliveTin/OliveTin/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const includeChangeWait = 2 * time.Second

func newCountingIncludeWatcher(t *testing.T) (*config.IncludeDirWatcher, chan struct{}) {
	t.Helper()

	changes := make(chan struct{}, 10)
	watcher := config.NewIncludeDirWatcher(func() {
		changes <- struct{}{}
	})
	t.Cleanup(watcher.Stop)

	return watcher, changes
}

func requireIncludeChange(t *testing.T, changes chan struct{}) {
	t.Helper()

	select {
	case <-changes:
	case <-time.After(includeChangeWait):
		require.Fail(t, "a change in the include directory was not reported")
	}
}

func requireNoIncludeChange(t *testing.T, changes chan struct{}) {
	t.Helper()

	select {
	case <-changes:
		require.Fail(t, "a change was reported that should not have been")
	case <-time.After(time.Second):
	}
}

func writeFile(t *testing.T, path string, content string) {
	t.Helper()

	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestIncludeWatcherReportsYamlChanges(t *testing.T) {
	dir := t.TempDir()
	watcher, changes := newCountingIncludeWatcher(t)
	require.NoError(t, watcher.Watch(dir))

	path := filepath.Join(dir, "10-actions.yaml")
	writeFile(t, path, includedActions)
	requireIncludeChange(t, changes)

	writeFile(t, path, includedActions+"  - title: More\n    shell: echo more\n")
	requireIncludeChange(t, changes)

	require.NoError(t, os.Remove(path))
	requireIncludeChange(t, changes)
}

func TestIncludeWatcherReportsYamlCreatedByRename(t *testing.T) {
	dir := t.TempDir()
	watcher, changes := newCountingIncludeWatcher(t)
	require.NoError(t, watcher.Watch(dir))

	temp := filepath.Join(dir, ".10-actions.yaml.tmp")
	writeFile(t, temp, includedActions)
	require.NoError(t, os.Rename(temp, filepath.Join(dir, "10-actions.yml")))

	requireIncludeChange(t, changes)
}

func TestIncludeWatcherIgnoresFilesThatAreNotYaml(t *testing.T) {
	dir := t.TempDir()
	watcher, changes := newCountingIncludeWatcher(t)
	require.NoError(t, watcher.Watch(dir))

	writeFile(t, filepath.Join(dir, "notes.txt"), "not config")
	writeFile(t, filepath.Join(dir, ".10-actions.yaml.swp"), "editor swap file")

	requireNoIncludeChange(t, changes)
}

func TestIncludeWatcherReportsChangesCloseTogetherOnce(t *testing.T) {
	dir := t.TempDir()
	watcher, changes := newCountingIncludeWatcher(t)
	require.NoError(t, watcher.Watch(dir))

	for i := range 5 {
		writeFile(t, filepath.Join(dir, "10-actions.yaml"), includedActions+"# "+string(rune('a'+i))+"\n")
	}

	requireIncludeChange(t, changes)
	requireNoIncludeChange(t, changes)
}

func TestIncludeWatcherFollowsTheIncludeDirectory(t *testing.T) {
	oldDir := t.TempDir()
	newDir := t.TempDir()
	watcher, changes := newCountingIncludeWatcher(t)
	require.NoError(t, watcher.Watch(oldDir))
	require.NoError(t, watcher.Watch(newDir))

	writeFile(t, filepath.Join(oldDir, "10-actions.yaml"), includedActions)
	requireNoIncludeChange(t, changes)

	writeFile(t, filepath.Join(newDir, "10-actions.yaml"), includedActions)
	requireIncludeChange(t, changes)
}

func TestIncludeWatcherStopsWhenTheIncludeIsRemoved(t *testing.T) {
	dir := t.TempDir()
	watcher, changes := newCountingIncludeWatcher(t)
	require.NoError(t, watcher.Watch(dir))
	require.NoError(t, watcher.Watch(""))

	writeFile(t, filepath.Join(dir, "10-actions.yaml"), includedActions)
	requireNoIncludeChange(t, changes)
}

func TestIncludeWatcherReportsAMissingDirectory(t *testing.T) {
	watcher, _ := newCountingIncludeWatcher(t)

	assert.Error(t, watcher.Watch(filepath.Join(t.TempDir(), "missing")))
}

// An edit to an included file must reach the running config without
// config.yaml changing.
func TestIncludeWatcherReloadsTheConfigWhenAnIncludedFileChanges(t *testing.T) {
	cfg, path, includePath := loadConfigWithInclude(t, includedActions)
	require.Len(t, cfg.Actions, 1)

	reloaded := make(chan error, 10)
	watcher := config.NewIncludeDirWatcher(func() {
		reloaded <- config.ReloadFromFile(cfg, config.DefaultConfig(), path)
	})
	t.Cleanup(watcher.Stop)
	require.NoError(t, watcher.Watch(cfg.IncludeDir()))

	writeFile(t, includePath, includedActions+"  - id: restore\n    title: Restore\n    shell: echo restore\n")

	select {
	case err := <-reloaded:
		require.NoError(t, err)
	case <-time.After(includeChangeWait):
		require.Fail(t, "the config was not reloaded")
	}

	require.Len(t, cfg.Actions, 2)
	assert.Equal(t, "restore", cfg.Actions[1].ID)
}
