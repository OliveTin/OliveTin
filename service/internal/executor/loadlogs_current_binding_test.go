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
	"github.com/OliveTin/OliveTin/internal/entities"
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

func TestLoadedLogIsNotLinkedToAnotherActionWithTheSameTitle(t *testing.T) {
	ex, cfg := loadedLogsExecutor(t)
	cfg.Actions = []*config.Action{{ID: "public-id", Title: "Secret", Shell: "echo public", Acls: []string{"guest-logs"}}}
	cfg.Sanitize()
	ex.RebuildActionMap()
	writeSavedLog(t, cfg.SaveLogs.ResultsDirectory, "saved-private", &config.Action{ID: "private-id", Title: "Secret", Shell: "echo private"})

	ex.LoadLogsFromDisk()

	entry, ok := ex.GetLog("saved-private")
	require.True(t, ok)
	assert.Nil(t, entry.Binding, "a log is only linked to the action with the same ID")

	logs, _, err := ex.GetLogTrackingIdsACL(cfg, auth.UserGuest(cfg), 0, 100, "", "")
	require.NoError(t, err)
	assert.Empty(t, logs)
}

// An action without an id keeps the same binding ID when the config is loaded
// again, so its logs are linked to it after a restart or reload.
func TestActionWithoutIDKeepsBindingIDAcrossLoads(t *testing.T) {
	load := func() string {
		cfg := config.DefaultConfig()
		cfg.Actions = []*config.Action{{Title: "Backup", Shell: "echo backup"}}
		cfg.Sanitize()
		ex := DefaultExecutor(cfg)
		ex.RebuildActionMap()

		return ex.FindBindingWithNoEntity(cfg.Actions[0]).ID
	}

	first, second := load(), load()
	assert.Equal(t, first, second)
}

func TestEntityBindingIDsDependOnTheAction(t *testing.T) {
	entities.ClearEntitiesOfType("server")
	t.Cleanup(func() { entities.ClearEntitiesOfType("server") })
	entities.AddEntity("server", "web", map[string]any{"title": "web"})

	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{
		{ID: "private-id", Title: "Restart", Shell: "echo private", Entity: "server"},
		{ID: "public-id", Title: "Restart", Shell: "echo public", Entity: "server"},
	}
	cfg.Sanitize()
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()

	assert.NotEqual(t, generateActionBindingId(cfg.Actions[0], "web"), generateActionBindingId(cfg.Actions[1], "web"))
	assert.Len(t, ex.MapActionBindings, 2)
}

func TestLogOfActionWithoutIDStaysLinkedAfterReload(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{{Title: "Backup", Shell: "echo backup"}}
	cfg.Sanitize()
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()
	entry := &InternalLogEntry{Binding: ex.FindBindingWithNoEntity(cfg.Actions[0])}

	fresh := config.DefaultConfig()
	fresh.Actions = []*config.Action{{Title: "Backup", Shell: "echo changed"}}
	fresh.Sanitize()
	cfg.Actions = fresh.Actions
	ex.RebuildActionMap()

	binding := ex.CurrentBindingForLogEntry(entry)
	require.NotNil(t, binding)
	assert.Equal(t, "echo changed", binding.Action.Shell)
}
