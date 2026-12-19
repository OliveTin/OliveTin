package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/OliveTin/OliveTin/gen/olivetin/api/v1"
	apiv1connect "github.com/OliveTin/OliveTin/gen/olivetin/api/v1/apiv1connect"
	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/executor"
)

type reloadAuthServer struct {
	cfg    *config.Config
	ex     *executor.Executor
	client apiv1connect.OliveTinApiServiceClient
	path   string
}

func newReloadAuthServer(t *testing.T, content string) *reloadAuthServer {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

	return newReloadAuthServerAt(t, path)
}

// newReloadAuthServerAt starts a test server with the config file at path,
// for tests that need other files (such as includes) next to it.
func newReloadAuthServerAt(t *testing.T, path string) *reloadAuthServer {
	t.Helper()

	k, err := config.NewKoanfWithEnvironment()
	require.NoError(t, err)
	require.NoError(t, k.Load(file.Provider(path), yaml.Parser()))

	cfg := config.DefaultConfig()
	require.NoError(t, config.AppendSource(cfg, k, path))

	ex := executor.DefaultExecutor(cfg)
	ex.RebuildActionMap()

	ts, client := getNewTestServerAndClientWithExecutor(cfg, ex)
	t.Cleanup(ts.Close)

	return &reloadAuthServer{cfg: cfg, ex: ex, client: client, path: path}
}

func (s *reloadAuthServer) reload(t *testing.T, content string) {
	t.Helper()

	require.NoError(t, os.WriteFile(s.path, []byte(content), 0o600))
	require.NoError(t, config.ReloadFromFile(s.cfg, config.DefaultConfig(), s.path))
	s.ex.RebuildActionMap()
}

func (s *reloadAuthServer) whoAmI(t *testing.T, headers map[string]string) (*apiv1.WhoAmIResponse, error) {
	t.Helper()

	req := connect.NewRequest(&apiv1.WhoAmIRequest{})
	for name, value := range headers {
		req.Header().Set(name, value)
	}

	resp, err := s.client.WhoAmI(context.Background(), req)
	if err != nil {
		return nil, err
	}

	return resp.Msg, nil
}

func bearer(key string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + key}
}

const reloadAuthUsers = `
authRequireGuestsToLogin: true
authLocalUsers:
  enabled: true
  users:
    - username: admin
      usergroup: admins
    - username: alice
      usergroup: ops
      apiKey: alice-ci-key-0123456789abcdef
    - username: bob
      usergroup: users
`

func TestReloadRevokesRemovedAPIKey(t *testing.T) {
	s := newReloadAuthServer(t, reloadAuthUsers)

	before, err := s.whoAmI(t, bearer("alice-ci-key-0123456789abcdef"))
	require.NoError(t, err)
	require.Equal(t, "alice", before.AuthenticatedUser)

	s.reload(t, `
authRequireGuestsToLogin: true
authLocalUsers:
  enabled: true
  users:
    - username: admin
      usergroup: admins
    - username: alice
      usergroup: ops
    - username: bob
      usergroup: users
`)

	_, err = s.whoAmI(t, bearer("alice-ci-key-0123456789abcdef"))
	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestReloadDeletedUsersAPIKeyDoesNotLogInAsAnotherUser(t *testing.T) {
	s := newReloadAuthServer(t, reloadAuthUsers)

	s.reload(t, `
authRequireGuestsToLogin: true
authLocalUsers:
  enabled: true
  users:
    - username: admin
      usergroup: admins
    - username: bob
      usergroup: users
`)

	resp, err := s.whoAmI(t, bearer("alice-ci-key-0123456789abcdef"))
	require.Error(t, err, "the deleted user's key must not authenticate, got %+v", resp)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestReloadRevokesRemovedTrustedHeaderAuth(t *testing.T) {
	headers := map[string]string{"X-Remote-User": "admin", "X-Remote-Groups": "admins"}

	s := newReloadAuthServer(t, `
authRequireGuestsToLogin: true
authHttpHeaderUsername: X-Remote-User
authHttpHeaderUserGroup: X-Remote-Groups
`)

	before, err := s.whoAmI(t, headers)
	require.NoError(t, err)
	require.Equal(t, "admin", before.AuthenticatedUser)

	s.reload(t, `
authRequireGuestsToLogin: true
`)

	_, err = s.whoAmI(t, headers)
	require.Error(t, err, "spoofed trusted headers must be ignored after the setting is removed")
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestReloadNarrowedAclBlocksExec(t *testing.T) {
	const withExec = `
authLocalUsers:
  enabled: true
  users:
    - username: bob
      usergroup: users
      apiKey: bob-key
defaultPermissions:
  view: false
  exec: false
  logs: false
accessControlLists:
  - name: users
    matchUsergroups: [users]
    permissions: {view: true, exec: true, logs: true}
actions:
  - title: Ping host
    id: ping
    exec: ["echo", "still allowed"]
    acls: [users]
`

	s := newReloadAuthServer(t, withExec)

	startAsBob := func() *executor.InternalLogEntry {
		req := connect.NewRequest(&apiv1.StartActionRequest{BindingId: "ping"})
		req.Header().Set("Authorization", "Bearer bob-key")

		resp, err := s.client.StartAction(context.Background(), req)
		require.NoError(t, err)
		waitForLogFinished(t, s.ex, resp.Msg.ExecutionTrackingId)

		entry, ok := s.ex.GetLog(resp.Msg.ExecutionTrackingId)
		require.True(t, ok)

		return entry
	}

	require.False(t, startAsBob().Blocked)

	s.reload(t, `
authLocalUsers:
  enabled: true
  users:
    - username: bob
      usergroup: users
      apiKey: bob-key
defaultPermissions:
  view: false
  exec: false
  logs: false
accessControlLists:
  - name: users
    matchUsergroups: [users]
    permissions: {view: true}
actions:
  - title: Ping host
    id: ping
    exec: ["echo", "still allowed"]
    acls: [users]
`)

	entry := startAsBob()
	assert.True(t, entry.Blocked, "exec removed from the ACL must block the action")
	assert.NotContains(t, entry.Output, "still allowed")
}
