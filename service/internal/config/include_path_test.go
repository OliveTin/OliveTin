package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OliveTin/OliveTin/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeIncludeDirOutsideConfigDir(t *testing.T) (string, string) {
	t.Helper()

	root := t.TempDir()
	configDir := filepath.Join(root, "etc", "OliveTin")
	includeDir := filepath.Join(root, "opt", "olivetin-actions")
	require.NoError(t, os.MkdirAll(configDir, 0o750))
	require.NoError(t, os.MkdirAll(includeDir, 0o750))

	return configDir, includeDir
}

func TestAbsoluteIncludePathIsUsedAsIs(t *testing.T) {
	configDir, includeDir := makeIncludeDirOutsideConfigDir(t)
	includeFile := filepath.Join(includeDir, "10-actions.yaml")
	writeReloadTestConfig(t, includeFile, includedActions)

	cfg, _ := loadReloadTestConfigIn(t, configDir, "include: "+includeDir+"\n")

	require.Len(t, cfg.Actions, 1)
	assert.Equal(t, "backup", cfg.Actions[0].ID)
	assert.Equal(t, includeFile, cfg.Actions[0].SourceFile)
}

func TestRelativeIncludePathCanLeaveTheConfigDir(t *testing.T) {
	configDir, includeDir := makeIncludeDirOutsideConfigDir(t)
	writeReloadTestConfig(t, filepath.Join(includeDir, "10-actions.yaml"), includedActions)

	cfg, _ := loadReloadTestConfigIn(t, configDir, "include: ../../opt/olivetin-actions\n")

	require.Len(t, cfg.Actions, 1)
	assert.Equal(t, "backup", cfg.Actions[0].ID)
}

func TestReloadPicksUpChangesInAnAbsoluteIncludeDir(t *testing.T) {
	configDir, includeDir := makeIncludeDirOutsideConfigDir(t)
	includeFile := filepath.Join(includeDir, "10-actions.yaml")
	writeReloadTestConfig(t, includeFile, includedActions)

	cfg, path := loadReloadTestConfigIn(t, configDir, "include: "+includeDir+"\n")
	require.Len(t, cfg.Actions, 1)

	writeReloadTestConfig(t, includeFile, includedActions+"  - id: restore\n    title: Restore\n    shell: echo restore\n")
	require.NoError(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	require.Len(t, cfg.Actions, 2)
	assert.Equal(t, "restore", cfg.Actions[1].ID)
}
