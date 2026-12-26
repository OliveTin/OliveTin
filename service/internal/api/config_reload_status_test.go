package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/OliveTin/OliveTin/gen/olivetin/api/v1"
	"github.com/OliveTin/OliveTin/gen/olivetin/api/v1/apiv1connect"
	config "github.com/OliveTin/OliveTin/internal/config"
)

func loadConfigWithBrokenIncludeReload(t *testing.T) (*config.Config, string) {
	t.Helper()

	dir := t.TempDir()
	includeDir := filepath.Join(dir, "config.d")
	require.NoError(t, os.Mkdir(includeDir, 0o750))
	includePath := filepath.Join(includeDir, "10-actions.yaml")
	require.NoError(t, os.WriteFile(includePath, []byte("actions:\n  - id: backup\n    title: Backup\n    shell: echo backup\n"), 0o600))

	basePath := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte("include: config.d\n"), 0o600))

	k, err := config.NewKoanfWithEnvironment()
	require.NoError(t, err)
	require.NoError(t, k.Load(file.Provider(basePath), yaml.Parser()))

	cfg := config.DefaultConfig()
	require.NoError(t, config.AppendSource(cfg, k, basePath))

	require.NoError(t, os.WriteFile(includePath, []byte("actions:\n  - title: broken\n    shell: [\n"), 0o600))
	require.Error(t, config.ReloadFromFile(cfg, config.DefaultConfig(), basePath))

	return cfg, includePath
}

const configReloadStatusTestUserHeader = "X-Ot-User"

func grantConfigReloadStatusToAutomationUser(cfg *config.Config) {
	cfg.AuthHttpHeaderUsername = configReloadStatusTestUserHeader
	cfg.AccessControlLists = append(cfg.AccessControlLists, &config.AccessControlList{
		Name:           "automation",
		MatchUsernames: []string{"automation"},
		Policy: config.ConfigurationPolicy{
			ShowConfigReloadStatus: true,
		},
	})
}

func callGetConfigReloadStatusAs(client apiv1connect.OliveTinApiServiceClient, username string) (*connect.Response[apiv1.GetConfigReloadStatusResponse], error) {
	req := connect.NewRequest(&apiv1.GetConfigReloadStatusRequest{})
	if username != "" {
		req.Header().Set(configReloadStatusTestUserHeader, username)
	}

	return client.GetConfigReloadStatus(context.Background(), req)
}

func TestGetConfigReloadStatusReportsRejectedReloadAndRunningConfig(t *testing.T) {
	cfg, includePath := loadConfigWithBrokenIncludeReload(t)
	grantConfigReloadStatusToAutomationUser(cfg)

	testServer, client := getNewTestServerAndClient(cfg)
	defer testServer.Close()

	res, err := callGetConfigReloadStatusAs(client, "automation")
	require.NoError(t, err)

	require.NotEmpty(t, res.Msg.Attempts)
	latest := res.Msg.Attempts[0]
	assert.False(t, latest.Accepted)
	assert.False(t, latest.Startup)
	assert.NotEmpty(t, latest.Error)

	var brokenFile *apiv1.ConfigFileLoadStatus
	for _, f := range latest.Files {
		if f.Path == includePath {
			brokenFile = f
		}
	}
	require.NotNil(t, brokenFile)
	assert.NotEmpty(t, brokenFile.Error)
	brokenSum := sha256.Sum256([]byte("actions:\n  - title: broken\n    shell: [\n"))
	assert.Equal(t, hex.EncodeToString(brokenSum[:]), brokenFile.Sha256)
	_, err = time.Parse(time.RFC3339Nano, brokenFile.ModTime)
	require.NoError(t, err, "mod time must be RFC 3339")

	require.NotNil(t, res.Msg.LastAccepted)
	assert.True(t, res.Msg.LastAccepted.Accepted)
	assert.True(t, res.Msg.LastAccepted.Startup, "the startup config is still the one running")
	assert.Less(t, res.Msg.LastAccepted.Sequence, latest.Sequence, "the rejected reload began after the running config's load")

	again, err := callGetConfigReloadStatusAs(client, "automation")
	require.NoError(t, err)
	assert.NotEmpty(t, res.Msg.InstanceId)
	assert.Equal(t, res.Msg.InstanceId, again.Msg.InstanceId, "the instance id only changes when OliveTin restarts")

	started, err := time.Parse(time.RFC3339Nano, latest.StartedAt)
	require.NoError(t, err)
	finished, err := time.Parse(time.RFC3339Nano, latest.FinishedAt)
	require.NoError(t, err)
	assert.False(t, finished.Before(started))
}

// The reload status lists every config file without the per-action filtering
// that Diagnostics applies, so showDiagnostics, which everyone has by default,
// must not be enough to read it.
func TestGetConfigReloadStatusIsDeniedByDefault(t *testing.T) {
	cfg, _ := loadConfigWithBrokenIncludeReload(t)
	require.True(t, cfg.DefaultPolicy.ShowDiagnostics)
	require.False(t, cfg.DefaultPolicy.ShowConfigReloadStatus)

	testServer, client := getNewTestServerAndClient(cfg)
	defer testServer.Close()

	_, err := callGetConfigReloadStatusAs(client, "")
	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestGetConfigReloadStatusIsOnlyAllowedForUsersGrantedThePolicy(t *testing.T) {
	cfg, _ := loadConfigWithBrokenIncludeReload(t)
	grantConfigReloadStatusToAutomationUser(cfg)

	testServer, client := getNewTestServerAndClient(cfg)
	defer testServer.Close()

	_, err := callGetConfigReloadStatusAs(client, "automation")
	require.NoError(t, err)

	for _, username := range []string{"someone-else", ""} {
		_, err := callGetConfigReloadStatusAs(client, username)
		require.Error(t, err, "user %q was not granted the policy", username)
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	}
}

func TestGetConfigReloadStatusFollowsTheDefaultPolicy(t *testing.T) {
	cfg, _ := loadConfigWithBrokenIncludeReload(t)
	cfg.DefaultPolicy.ShowConfigReloadStatus = true

	testServer, client := getNewTestServerAndClient(cfg)
	defer testServer.Close()

	_, err := callGetConfigReloadStatusAs(client, "")
	require.NoError(t, err)
}

func TestInitReportsTheConfigReloadStatusPolicy(t *testing.T) {
	cfg, _ := loadConfigWithBrokenIncludeReload(t)
	grantConfigReloadStatusToAutomationUser(cfg)

	testServer, client := getNewTestServerAndClient(cfg)
	defer testServer.Close()

	for username, want := range map[string]bool{"automation": true, "someone-else": false} {
		req := connect.NewRequest(&apiv1.InitRequest{})
		req.Header().Set(configReloadStatusTestUserHeader, username)
		res, err := client.Init(context.Background(), req)
		require.NoError(t, err)
		assert.Equal(t, want, res.Msg.EffectivePolicy.ShowConfigReloadStatus, username)
	}
}
