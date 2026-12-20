package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OliveTin/OliveTin/internal/config"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeReloadTestConfig(t *testing.T, path string, content string) {
	t.Helper()

	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func loadReloadTestConfig(t *testing.T, content string) (*config.Config, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")
	writeReloadTestConfig(t, path, content)

	k, err := config.NewKoanfWithEnvironment()
	require.NoError(t, err)
	require.NoError(t, k.Load(file.Provider(path), yaml.Parser()))

	cfg := config.DefaultConfig()
	require.NoError(t, config.AppendSource(cfg, k, path))

	return cfg, path
}

func reloadTestConfig(t *testing.T, cfg *config.Config, path string, content string) {
	t.Helper()

	writeReloadTestConfig(t, path, content)
	require.NoError(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))
}

const reloadTestUsers = `
authLocalUsers:
  enabled: true
  users:
    - username: admin
      usergroup: admins
      password: admin-hash
    - username: alice
      usergroup: ops
      password: alice-hash
      apiKey: alice-key
    - username: bob
      usergroup: users
      password: bob-hash
`

func TestReloadRemovesDeletedAPIKey(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, reloadTestUsers)
	require.Equal(t, "alice-key", cfg.FindUserByUsername("alice").ApiKey)

	reloadTestConfig(t, cfg, path, `
authLocalUsers:
  enabled: true
  users:
    - username: admin
      usergroup: admins
      password: admin-hash
    - username: alice
      usergroup: ops
      password: alice-hash
    - username: bob
      usergroup: users
      password: bob-hash
`)

	assert.Empty(t, cfg.FindUserByUsername("alice").ApiKey)
}

func TestReloadRemovesDeletedPassword(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, reloadTestUsers)

	reloadTestConfig(t, cfg, path, `
authLocalUsers:
  enabled: true
  users:
    - username: admin
      usergroup: admins
      password: admin-hash
    - username: alice
      usergroup: ops
      apiKey: alice-key
    - username: bob
      usergroup: users
      password: bob-hash
`)

	assert.Empty(t, cfg.FindUserByUsername("alice").Password)
}

func TestReloadDeletedUserLeavesNoFieldsOnTheNextUser(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, reloadTestUsers)

	reloadTestConfig(t, cfg, path, `
authLocalUsers:
  enabled: true
  users:
    - username: admin
      usergroup: admins
      password: admin-hash
    - username: bob
      usergroup: users
      password: bob-hash
`)

	require.Len(t, cfg.AuthLocalUsers.Users, 2)
	assert.Nil(t, cfg.FindUserByUsername("alice"))

	bob := cfg.FindUserByUsername("bob")
	require.NotNil(t, bob)
	assert.Empty(t, bob.ApiKey, "bob must not inherit alice's API key")
	assert.Equal(t, "bob-hash", bob.Password)
	assert.Equal(t, "users", bob.Usergroup)
}

func TestReloadNarrowsAclPermissions(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, `
accessControlLists:
  - name: users
    matchUsergroups: [users]
    addToEveryAction: true
    permissions: {view: true, exec: true, logs: true, kill: true}
    policy: {showDiagnostics: true}
`)

	reloadTestConfig(t, cfg, path, `
accessControlLists:
  - name: users
    matchUsergroups: [users]
    permissions: {view: true}
`)

	require.Len(t, cfg.AccessControlLists, 1)
	acl := cfg.AccessControlLists[0]
	assert.True(t, acl.Permissions.View)
	assert.False(t, acl.Permissions.Exec)
	assert.False(t, acl.Permissions.Logs)
	assert.False(t, acl.Permissions.Kill)
	assert.False(t, acl.AddToEveryAction)
	assert.False(t, acl.Policy.ShowDiagnostics)
}

func TestReloadRemovesTrustedHeaderSettings(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, `
authHttpHeaderUsername: X-Remote-User
authHttpHeaderUserGroup: X-Remote-Groups
`)
	require.Equal(t, "X-Remote-User", cfg.AuthHttpHeaderUsername)

	reloadTestConfig(t, cfg, path, `
logLevel: INFO
`)

	assert.Empty(t, cfg.AuthHttpHeaderUsername)
	assert.Empty(t, cfg.AuthHttpHeaderUserGroup)
}

func TestReloadRemovesInsecureSettings(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, `
insecureAllowDumpVars: true
`)
	require.True(t, cfg.InsecureAllowDumpVars)

	reloadTestConfig(t, cfg, path, `
logLevel: INFO
`)

	assert.False(t, cfg.InsecureAllowDumpVars)
}

func TestReloadRestoresDefaultsForRemovedSettings(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, `
defaultPermissions:
  view: false
  exec: false
`)
	require.False(t, cfg.DefaultPermissions.Exec)

	reloadTestConfig(t, cfg, path, `
logLevel: INFO
`)

	defaults := config.DefaultConfig()
	assert.Equal(t, defaults.DefaultPermissions, cfg.DefaultPermissions)
}

func TestReloadRemovesDeletedActionsAndIncludes(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, `
include: config.d
actions:
  - title: Base action
    shell: echo base
  - title: Removed action
    shell: echo removed
`)

	includeDir := filepath.Join(filepath.Dir(path), "config.d")
	require.NoError(t, os.Mkdir(includeDir, 0o750))
	includeFile := filepath.Join(includeDir, "10-extra.yaml")
	writeReloadTestConfig(t, includeFile, `
actions:
  - title: Included action
    shell: echo included
`)

	reloadTestConfig(t, cfg, path, `
include: config.d
actions:
  - title: Base action
    shell: echo base
`)

	titles := []string{}
	for _, action := range cfg.Actions {
		titles = append(titles, action.Title)
	}
	assert.Equal(t, []string{"Base action", "Included action"}, titles)

	require.NoError(t, os.Remove(includeFile))
	require.NoError(t, config.ReloadFromFile(cfg, config.DefaultConfig(), path))

	require.Len(t, cfg.Actions, 1)
	assert.Equal(t, "Base action", cfg.Actions[0].Title)
}

func TestReloadKeepsLiveConfigWhenNewConfigCannotBeDecoded(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, reloadTestUsers)

	rejectedReloadTestConfig(t, cfg, path, `
authLocalUsers:
  enabled: true
  users: not-a-list-of-users
defaultPermissions: [1, 2]
`)

	require.Len(t, cfg.AuthLocalUsers.Users, 3)
	assert.Equal(t, "alice-key", cfg.FindUserByUsername("alice").ApiKey)
}

func TestReloadKeepsTheSameConfigPointer(t *testing.T) {
	cfg, path := loadReloadTestConfig(t, reloadTestUsers)
	heldByAnotherPackage := cfg

	reloadTestConfig(t, cfg, path, `
authLocalUsers:
  enabled: true
  users:
    - username: carol
      usergroup: users
`)

	assert.Same(t, cfg, heldByAnotherPackage)
	require.Len(t, heldByAnotherPackage.AuthLocalUsers.Users, 1)
	assert.Equal(t, "carol", heldByAnotherPackage.AuthLocalUsers.Users[0].Username)
}
