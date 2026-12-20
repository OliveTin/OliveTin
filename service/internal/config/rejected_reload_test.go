package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/configissues"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const rejectedReloadUnsetEnvVar = "OLIVETIN_TEST_REJECTED_RELOAD_UNSET"

const includedActions = `
actions:
  - id: backup
    title: Backup
    shell: echo backup
`

func loadConfigWithInclude(t *testing.T, include string) (*config.Config, string, string) {
	t.Helper()

	dir := t.TempDir()
	includeDir := filepath.Join(dir, "config.d")
	require.NoError(t, os.Mkdir(includeDir, 0o750))
	includePath := filepath.Join(includeDir, "10-actions.yaml")
	writeReloadTestConfig(t, includePath, include)

	cfg, path := loadReloadTestConfigIn(t, dir, "include: config.d\n")
	return cfg, path, includePath
}

func loadReloadTestConfigIn(t *testing.T, dir string, content string) (*config.Config, string) {
	t.Helper()

	path := filepath.Join(dir, "config.yaml")
	writeReloadTestConfig(t, path, content)

	k, err := config.NewKoanfWithEnvironment()
	require.NoError(t, err)
	require.NoError(t, k.Load(file.Provider(path), yaml.Parser()))

	cfg := config.DefaultConfig()
	require.NoError(t, config.AppendSource(cfg, k, path))

	return cfg, path
}

// Applying the rest of a reload without a broken included file would quietly
// drop everything in that file, so the live config is kept instead.
func TestReloadKeepsLiveConfigWhenAnIncludedFileCannotBeParsed(t *testing.T) {
	cfg, path, includePath := loadConfigWithInclude(t, includedActions)
	require.Len(t, cfg.Actions, 1)

	writeReloadTestConfig(t, includePath, includedActions+"  - title: broken\n    shell: [\n")
	err := config.ReloadFromFile(cfg, config.DefaultConfig(), path)

	require.ErrorIs(t, err, config.ErrIncludedConfigNotLoaded)
	require.Len(t, cfg.Actions, 1, "a broken include must not remove the actions it held from the running config")
	assert.Equal(t, "backup", cfg.Actions[0].ID)
	assert.True(t, hasLiveIssue(configissues.CodeIncludeParse), "the broken include must be shown on the Diagnostics page")
}

func TestAppendSourceFailsWhenAnIncludedFileCannotBeParsed(t *testing.T) {
	dir := t.TempDir()
	includeDir := filepath.Join(dir, "config.d")
	require.NoError(t, os.Mkdir(includeDir, 0o750))
	writeReloadTestConfig(t, filepath.Join(includeDir, "10-actions.yaml"), includedActions+"  - title: broken\n    shell: [\n")

	path := filepath.Join(dir, "config.yaml")
	writeReloadTestConfig(t, path, "include: config.d\n")
	k, err := config.NewKoanfWithEnvironment()
	require.NoError(t, err)
	require.NoError(t, k.Load(file.Provider(path), yaml.Parser()))

	err = config.AppendSource(config.DefaultConfig(), k, path)

	require.ErrorIs(t, err, config.ErrIncludedConfigNotLoaded, "OliveTin must not start without the settings in a broken included file")
}

func TestReloadKeepsLiveConfigWhenTheBaseFileCannotBeParsed(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, reloadTestUsers)

	writeReloadTestConfig(t, path, "authLocalUsers: [\n")
	err := config.ReloadFromFile(cfg, config.DefaultConfig(), path)

	require.Error(t, err)
	require.Len(t, cfg.AuthLocalUsers.Users, 3)
	assert.True(t, hasLiveIssue(configissues.CodeConfigDecode), "the syntax error must be shown on the Diagnostics page")
}

// A rejected reload leaves the live config in place, so the Diagnostics page
// must keep describing the live config: not the settings the rejected config
// would have turned off, and not without the live config's own issues.
func TestRejectedReloadKeepsTheIssuesOfTheLiveConfig(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, `
authJwtHmacSecret: "live-secret"
pageTitle: "${{ `+rejectedReloadUnsetEnvVar+` }}"
`)
	require.True(t, hasStickyIssueMentioning(rejectedReloadUnsetEnvVar), "the live config's unset variable should be reported")

	rejectedReloadTestConfig(t, cfg, path, `
authJwtHmacSecret: "${{ `+rejectedReloadUnsetEnvVar+` }}"
defaultPermissions: [1, 2]
`)

	assert.Equal(t, "live-secret", cfg.AuthJwtHmacSecret)
	assert.False(t, hasStickyIssueMentioning("JWT authentication is turned off"), "JWT is still on, so the Diagnostics page must not say it is off")
	assert.True(t, hasStickyIssueMentioning(rejectedReloadUnsetEnvVar), "the live config's own issues must survive a rejected reload")
	assert.NotNil(t, findStickyIssue(configissues.CodeConfigDecode), "the reason the reload was rejected must be shown")
}

func TestReloadAfterARejectedReloadClearsTheRejection(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, reloadTestUsers)
	rejectedReloadTestConfig(t, cfg, path, "defaultPermissions: [1, 2]\n")
	require.NotNil(t, findStickyIssue(configissues.CodeConfigDecode))

	reloadTestConfig(t, cfg, path, reloadTestUsers)

	assert.Nil(t, findStickyIssue(configissues.CodeConfigDecode))
	assert.False(t, hasLiveIssue(configissues.CodeConfigDecode))
}

func rejectedReloadTestConfig(t *testing.T, cfg *config.Config, path string, content string) {
	t.Helper()

	writeReloadTestConfig(t, path, content)
	require.Error(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path), "the reload should be rejected")
}

func hasStickyIssueMentioning(text string) bool {
	for _, issue := range configissues.CopySticky() {
		if strings.Contains(issue.Message, text) {
			return true
		}
	}
	return false
}
