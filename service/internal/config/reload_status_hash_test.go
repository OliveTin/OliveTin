package config_test

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"testing"

	"github.com/OliveTin/OliveTin/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sha256Hex(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func TestReloadRecordsTheHashOfEachFileAsParsed(t *testing.T) {
	cfg, path, includePath := loadConfigWithInclude(t, includedActions)

	edited := includedActions + "  - id: restore\n    title: Restore\n    shell: echo restore\n"
	writeReloadTestConfig(t, includePath, edited)
	require.NoError(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	_, lastAccepted := config.ConfigLoadAttempts()
	require.NotNil(t, lastAccepted)

	assert.Equal(t, sha256Hex(edited), findFileStatus(t, lastAccepted, includePath).SHA256)
	assert.Equal(t, sha256Hex("include: config.d\n"), findFileStatus(t, lastAccepted, path).SHA256)
}

func TestRejectedReloadRecordsTheHashOfTheBrokenFile(t *testing.T) {
	cfg, path, includePath := loadConfigWithInclude(t, includedActions)

	broken := includedActions + "  - title: broken\n    shell: [\n"
	writeReloadTestConfig(t, includePath, broken)
	require.Error(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	attempts, lastAccepted := config.ConfigLoadAttempts()

	brokenFile := findFileStatus(t, &attempts[0], includePath)
	assert.Equal(t, sha256Hex(broken), brokenFile.SHA256, "an app must be able to tell that its broken version is the one that was rejected")
	assert.NotEmpty(t, brokenFile.Error)

	assert.Equal(t, sha256Hex(includedActions), findFileStatus(t, lastAccepted, includePath).SHA256, "the running config still has the version from before")
}

// The base config file is read before the startup load attempt begins. Its
// hash must be of the bytes that were parsed, even if the file changed since.
func TestStartupRecordsTheHashOfTheBaseFileAsParsed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	parsed := "logLevel: WARN\n"
	writeReloadTestConfig(t, path, parsed)

	k, err := config.NewKoanfWithEnvironment()
	require.NoError(t, err)
	require.NoError(t, config.LoadBaseConfigFile(k, path))

	writeReloadTestConfig(t, path, "logLevel: DEBUG\n")

	cfg := config.DefaultConfig()
	require.NoError(t, config.AppendSource(cfg, k, path))

	_, lastAccepted := config.ConfigLoadAttempts()
	require.NotNil(t, lastAccepted)
	assert.Equal(t, sha256Hex(parsed), findFileStatus(t, lastAccepted, path).SHA256)
	assert.Equal(t, "WARN", cfg.LogLevel)
}

func TestStartupHashIsRecordedWhenTheBaseFileWasNotLoadedThroughOliveTin(t *testing.T) {
	_, path := loadReloadTestConfigIn(t, t.TempDir(), "logLevel: INFO\n")

	_, lastAccepted := config.ConfigLoadAttempts()
	require.NotNil(t, lastAccepted)
	assert.Equal(t, sha256Hex("logLevel: INFO\n"), findFileStatus(t, lastAccepted, path).SHA256)
}

func TestAFileThatCannotBeReadHasNoHash(t *testing.T) {
	cfg, path := loadReloadTestConfigIn(t, t.TempDir(), "logLevel: INFO\n")
	missing := filepath.Join(t.TempDir(), "config.yaml")

	require.Error(t, config.ReloadFromFile(cfg, config.DefaultConfig(), missing))

	attempts, _ := config.ConfigLoadAttempts()
	file := findFileStatus(t, &attempts[0], missing)
	assert.Empty(t, file.SHA256)
	assert.NotEmpty(t, file.Error)
	assert.NotEqual(t, path, missing)
}

// Every file can load while the combined config still cannot be decoded. The
// attempt then carries the error, the files do not, and the file's hash still
// shows which version was rejected.
func TestDecodeRejectionIsRecordedOnTheAttemptWithTheHashOfTheFile(t *testing.T) {
	cfg, path, includePath := loadConfigWithInclude(t, includedActions)

	undecodable := "actions:\n  - id: backup\n    title: Backup\n    shell: echo backup\n    timeout: [not, a, number]\n"
	writeReloadTestConfig(t, includePath, undecodable)
	require.Error(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	attempts, _ := config.ConfigLoadAttempts()

	assert.False(t, attempts[0].Accepted)
	assert.NotEmpty(t, attempts[0].Error)
	for _, file := range attempts[0].Files {
		assert.Empty(t, file.Error, "%s loaded, so it has no error of its own", file.Path)
	}
	assert.Equal(t, sha256Hex(undecodable), findFileStatus(t, &attempts[0], includePath).SHA256)
}
