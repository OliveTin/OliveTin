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

func findFileStatus(t *testing.T, attempt *config.ConfigLoadAttempt, path string) config.ConfigFileStatus {
	t.Helper()

	for _, file := range attempt.Files {
		if file.Path == path {
			return file
		}
	}

	require.Failf(t, "file not recorded", "%s was not recorded in the load attempt", path)
	return config.ConfigFileStatus{}
}

func setModTime(t *testing.T, path string, modTime time.Time) {
	t.Helper()

	require.NoError(t, os.Chtimes(path, modTime, modTime))
}

func TestStartupLoadIsRecordedAsAccepted(t *testing.T) {
	_, path, includePath := loadConfigWithInclude(t, includedActions)

	attempts, lastAccepted := config.ConfigLoadAttempts()

	require.NotEmpty(t, attempts)
	assert.True(t, attempts[0].Startup)
	assert.True(t, attempts[0].Accepted)
	assert.Empty(t, attempts[0].Error)
	assert.False(t, attempts[0].FinishedAt.Before(attempts[0].StartedAt))

	require.NotNil(t, lastAccepted)
	assert.Equal(t, path, lastAccepted.Files[0].Path, "the base config file is read first")
	findFileStatus(t, lastAccepted, includePath)
}

func TestAcceptedReloadRecordsTheModTimeOfEachIncludedFile(t *testing.T) {
	cfg, path, includePath := loadConfigWithInclude(t, includedActions)

	edited := time.Date(2026, 12, 25, 10, 30, 0, 123456789, time.UTC)
	writeReloadTestConfig(t, includePath, includedActions+"  - id: restore\n    title: Restore\n    shell: echo restore\n")
	setModTime(t, includePath, edited)
	require.NoError(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	attempts, lastAccepted := config.ConfigLoadAttempts()

	assert.False(t, attempts[0].Startup)
	assert.True(t, attempts[0].Accepted)
	require.NotNil(t, lastAccepted)
	assert.Equal(t, attempts[0].StartedAt, lastAccepted.StartedAt)

	file := findFileStatus(t, lastAccepted, includePath)
	assert.True(t, edited.Equal(file.ModTime), "mod time %v must match the edited file's %v", file.ModTime, edited)
	assert.Empty(t, file.Error)
}

func TestRejectedReloadIsRecordedWithTheBrokenFileAndKeepsTheLastAccepted(t *testing.T) {
	cfg, path, includePath := loadConfigWithInclude(t, includedActions)
	_, acceptedBefore := config.ConfigLoadAttempts()
	require.NotNil(t, acceptedBefore)

	writeReloadTestConfig(t, includePath, includedActions+"  - title: broken\n    shell: [\n")
	require.Error(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	attempts, lastAccepted := config.ConfigLoadAttempts()

	assert.False(t, attempts[0].Accepted)
	assert.NotEmpty(t, attempts[0].Error)
	assert.NotEmpty(t, findFileStatus(t, &attempts[0], includePath).Error, "the broken included file must carry its error")
	assert.Empty(t, findFileStatus(t, &attempts[0], path).Error, "the base config file loaded")

	require.NotNil(t, lastAccepted)
	assert.Equal(t, acceptedBefore.StartedAt, lastAccepted.StartedAt, "a rejected reload must not replace the last accepted load")
}

func TestReloadRejectedForABrokenBaseFileIsRecorded(t *testing.T) {
	cfg, path := loadReloadTestConfigIn(t, t.TempDir(), "logLevel: INFO\n")

	writeReloadTestConfig(t, path, "logLevel: [\n")
	require.Error(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	attempts, _ := config.ConfigLoadAttempts()

	assert.False(t, attempts[0].Accepted)
	assert.NotEmpty(t, findFileStatus(t, &attempts[0], path).Error)
}

func TestOnlyRecentLoadAttemptsAreKept(t *testing.T) {
	cfg, path := loadReloadTestConfigIn(t, t.TempDir(), "logLevel: INFO\n")

	for range 30 {
		require.NoError(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))
	}

	attempts, _ := config.ConfigLoadAttempts()
	assert.Len(t, attempts, 20)
	assert.False(t, attempts[0].StartedAt.Before(attempts[len(attempts)-1].StartedAt), "attempts are newest first")
}

func TestLoadAttemptsAreNumberedInTheOrderTheyBegan(t *testing.T) {
	cfg, path := loadReloadTestConfigIn(t, t.TempDir(), "logLevel: INFO\n")
	require.NoError(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	writeReloadTestConfig(t, path, "logLevel: [\n")
	require.Error(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	attempts, lastAccepted := config.ConfigLoadAttempts()
	require.GreaterOrEqual(t, len(attempts), 3)

	assert.NotZero(t, attempts[2].Sequence)
	assert.Equal(t, attempts[2].Sequence+1, attempts[1].Sequence)
	assert.Equal(t, attempts[1].Sequence+1, attempts[0].Sequence)

	require.NotNil(t, lastAccepted)
	assert.Equal(t, attempts[1].Sequence, lastAccepted.Sequence, "the last accepted attempt keeps its number")
}

func TestSequenceShowsWhenOlderAttemptsWereDropped(t *testing.T) {
	cfg, path := loadReloadTestConfigIn(t, t.TempDir(), "logLevel: INFO\n")
	before, _ := config.ConfigLoadAttempts()
	noted := before[0].Sequence

	for range 25 {
		require.NoError(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))
	}

	attempts, _ := config.ConfigLoadAttempts()
	assert.Equal(t, noted+25, attempts[0].Sequence)
	assert.Greater(t, attempts[len(attempts)-1].Sequence, noted+1, "a gap after the noted attempt means some attempts are no longer listed")
}

func TestReturnedLoadAttemptsAreCopies(t *testing.T) {
	loadConfigWithInclude(t, "logLevel: DEBUG\n")

	attempts, lastAccepted := config.ConfigLoadAttempts()
	attempts[0].Files[0].Path = "changed"
	lastAccepted.Files[0].Path = "changed"

	again, acceptedAgain := config.ConfigLoadAttempts()
	assert.NotEqual(t, "changed", again[0].Files[0].Path)
	assert.NotEqual(t, "changed", acceptedAgain.Files[0].Path)
	assert.Equal(t, "config.yaml", filepath.Base(again[0].Files[0].Path))
}
