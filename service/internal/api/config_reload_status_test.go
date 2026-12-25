package api

import (
	"context"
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

func TestGetConfigReloadStatusReportsRejectedReloadAndRunningConfig(t *testing.T) {
	cfg, includePath := loadConfigWithBrokenIncludeReload(t)

	testServer, client := getNewTestServerAndClient(cfg)
	defer testServer.Close()

	res, err := client.GetConfigReloadStatus(context.Background(), connect.NewRequest(&apiv1.GetConfigReloadStatusRequest{}))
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
	_, err = time.Parse(time.RFC3339Nano, brokenFile.ModTime)
	require.NoError(t, err, "mod time must be RFC 3339")

	require.NotNil(t, res.Msg.LastAccepted)
	assert.True(t, res.Msg.LastAccepted.Accepted)
	assert.True(t, res.Msg.LastAccepted.Startup, "the startup config is still the one running")

	started, err := time.Parse(time.RFC3339Nano, latest.StartedAt)
	require.NoError(t, err)
	finished, err := time.Parse(time.RFC3339Nano, latest.FinishedAt)
	require.NoError(t, err)
	assert.False(t, finished.Before(started))
}

func TestGetConfigReloadStatusRequiresDiagnosticsPermission(t *testing.T) {
	cfg, _ := loadConfigWithBrokenIncludeReload(t)
	cfg.DefaultPolicy.ShowDiagnostics = false

	testServer, client := getNewTestServerAndClient(cfg)
	defer testServer.Close()

	_, err := client.GetConfigReloadStatus(context.Background(), connect.NewRequest(&apiv1.GetConfigReloadStatusRequest{}))
	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}
