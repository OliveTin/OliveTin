package executor

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	auth "github.com/OliveTin/OliveTin/internal/auth"
	config "github.com/OliveTin/OliveTin/internal/config"
)

// writeSavedLog writes a log file as an older config would have saved it: the
// binding inside it carries that config's action, ACLs included.
func writeSavedLog(t *testing.T, dir string, trackingID string, action *config.Action) {
	t.Helper()

	entry := &InternalLogEntry{
		Binding:             &ActionBinding{ID: action.ID, Action: action},
		ExecutionTrackingID: trackingID,
		ActionTitle:         action.Title,
		ActionConfigTitle:   action.Title,
		Output:              "saved output",
		DatetimeStarted:     time.Now(),
		DatetimeFinished:    time.Now(),
		ExecutionStarted:    true,
		ExecutionFinished:   true,
	}

	data, err := yaml.Marshal(entry)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, action.Title+"."+trackingID+".yaml"), data, 0o600))
}

func loadedLogsExecutor(t *testing.T) (*Executor, *config.Config) {
	t.Helper()

	cfg := config.DefaultConfig()
	cfg.SaveLogs.ResultsDirectory = t.TempDir()
	cfg.DefaultPermissions.Logs = false
	cfg.AccessControlLists = []*config.AccessControlList{
		{Name: "guest-logs", MatchUsernames: []string{"guest"}, Permissions: config.PermissionsList{Logs: true}},
	}
	cfg.Actions = []*config.Action{{ID: "secret", Title: "Secret", Shell: "echo now"}}
	cfg.Sanitize()

	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()

	return ex, cfg
}

func TestLoadedLogsUseCurrentActionNotSavedOne(t *testing.T) {
	ex, cfg := loadedLogsExecutor(t)
	writeSavedLog(t, cfg.SaveLogs.ResultsDirectory, "saved-secret", &config.Action{ID: "secret", Title: "Secret", Shell: "echo then", Acls: []string{"guest-logs"}})

	ex.LoadLogsFromDisk()

	entry, ok := ex.GetLog("saved-secret")
	require.True(t, ok)
	require.NotNil(t, entry.Binding)
	assert.Same(t, ex.FindBindingByID("secret").Action, entry.Binding.Action)
	assert.Empty(t, entry.Binding.Action.Acls)

	logs, _, err := ex.GetLogTrackingIdsACL(cfg, auth.UserGuest(cfg), 0, 100, "", "")
	require.NoError(t, err)
	assert.Empty(t, logs, "the saved ACLs must not grant access to the log")
}

func TestLoadedLogsOfRemovedActionHaveNoBinding(t *testing.T) {
	ex, cfg := loadedLogsExecutor(t)
	writeSavedLog(t, cfg.SaveLogs.ResultsDirectory, "saved-gone", &config.Action{ID: "gone", Title: "Gone", Shell: "echo gone", Acls: []string{"guest-logs"}})

	ex.LoadLogsFromDisk()

	entry, ok := ex.GetLog("saved-gone")
	require.True(t, ok)
	assert.Nil(t, entry.Binding)

	logs, _, err := ex.GetLogTrackingIdsACL(cfg, auth.UserGuest(cfg), 0, 100, "", "")
	require.NoError(t, err)
	assert.Empty(t, logs)
}
