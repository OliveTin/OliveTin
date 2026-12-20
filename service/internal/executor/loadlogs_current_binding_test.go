package executor

import (
	"context"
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

	logs, _, err := ex.GetLogTrackingIdsACL(context.Background(), cfg, auth.UserGuest(cfg), 0, 100, "", "")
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

	logs, _, err := ex.GetLogTrackingIdsACL(context.Background(), cfg, auth.UserGuest(cfg), 0, 100, "", "")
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

	logs, _, err := ex.GetLogTrackingIdsACL(context.Background(), cfg, auth.UserGuest(cfg), 0, 100, "", "")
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
	fresh.Actions = []*config.Action{{Title: "Backup", Shell: "echo backup", Timeout: 7}}
	fresh.Sanitize()
	cfg.Actions = fresh.Actions
	ex.RebuildActionMap()

	binding := ex.CurrentBindingForLogEntry(entry)
	require.NotNil(t, binding)
	assert.Equal(t, 7, binding.Action.Timeout)
}

// reloadActions replaces the executor's actions as a config reload does.
func reloadActions(ex *Executor, cfg *config.Config, actions []*config.Action) {
	fresh := config.DefaultConfig()
	fresh.Actions = actions
	fresh.Sanitize()
	cfg.Actions = fresh.Actions
	ex.RebuildActionMap()
}

// Replacements of a private action without an id by a public one with the
// same title: only the command, only the ACLs, or both differ.
func replacementsOfPrivateActionWithoutID() map[string]*config.Action {
	return map[string]*config.Action{
		"command": {Title: "Secret", Shell: "echo public"},
		"acls":    {Title: "Secret", Shell: "echo private", Acls: []string{"guest-logs"}},
		"both":    {Title: "Secret", Shell: "echo public", Acls: []string{"guest-logs"}},
	}
}

func TestReplacedActionWithoutIDDoesNotTakeOverLogsAfterReload(t *testing.T) {
	for name, replacement := range replacementsOfPrivateActionWithoutID() {
		t.Run(name, func(t *testing.T) {
			ex, cfg := loadedLogsExecutor(t)
			reloadActions(ex, cfg, []*config.Action{{Title: "Secret", Shell: "echo private"}})
			entry := &InternalLogEntry{Binding: ex.FindBindingWithNoEntity(cfg.Actions[0])}

			reloadActions(ex, cfg, []*config.Action{replacement})

			assert.Nil(t, ex.CurrentBindingForLogEntry(entry), "the old log must not be linked to the replacement")
			assert.False(t, ex.IsLogEntryAllowed(cfg, auth.UserGuest(cfg), entry))
		})
	}
}

func TestReplacedActionWithoutIDDoesNotTakeOverSavedLogs(t *testing.T) {
	for name, replacement := range replacementsOfPrivateActionWithoutID() {
		t.Run(name, func(t *testing.T) {
			ex, cfg := loadedLogsExecutor(t)
			reloadActions(ex, cfg, []*config.Action{{Title: "Secret", Shell: "echo private"}})
			writeSavedLog(t, cfg.SaveLogs.ResultsDirectory, "saved-private", cfg.Actions[0])

			reloadActions(ex, cfg, []*config.Action{replacement})
			ex.LoadLogsFromDisk()

			entry, ok := ex.GetLog("saved-private")
			require.True(t, ok)
			assert.Nil(t, entry.Binding, "the saved log must not be linked to the replacement")

			logs, _, err := ex.GetLogTrackingIdsACL(context.Background(), cfg, auth.UserGuest(cfg), 0, 100, "", "")
			require.NoError(t, err)
			assert.Empty(t, logs)
		})
	}
}

func TestSavedLogOfUnchangedActionWithoutIDStaysLinked(t *testing.T) {
	ex, cfg := loadedLogsExecutor(t)
	reloadActions(ex, cfg, []*config.Action{{Title: "Backup", Shell: "echo backup", Acls: []string{"guest-logs"}}})
	writeSavedLog(t, cfg.SaveLogs.ResultsDirectory, "saved-backup", cfg.Actions[0])

	reloadActions(ex, cfg, []*config.Action{{Title: "Backup", Shell: "echo backup", Acls: []string{"guest-logs"}, Timeout: 7}})
	ex.LoadLogsFromDisk()

	entry, ok := ex.GetLog("saved-backup")
	require.True(t, ok)
	require.NotNil(t, entry.Binding)
	assert.Equal(t, 7, entry.Binding.Action.Timeout, "linked to the reloaded action")
	assert.True(t, ex.IsLogEntryAllowed(cfg, auth.UserGuest(cfg), entry))
}

// A log loaded while its action is not in the config is linked to the action
// again when a reload brings back an action with the same ID, and is then
// shown according to that action's current ACLs.
func TestLoadedLogOfAbsentActionIsLinkedWhenTheActionReturns(t *testing.T) {
	ex, cfg := loadedLogsExecutor(t)
	writeSavedLog(t, cfg.SaveLogs.ResultsDirectory, "saved-back", &config.Action{ID: "back", Title: "Back", Shell: "echo back"})

	ex.LoadLogsFromDisk()
	entry, ok := ex.GetLog("saved-back")
	require.True(t, ok)
	require.False(t, ex.IsLogEntryAllowed(cfg, auth.UserGuest(cfg), entry), "no action has the ID yet")

	reloadActions(ex, cfg, []*config.Action{{ID: "back", Title: "Back", Shell: "echo back", Acls: []string{"guest-logs"}}})
	ex.LoadLogsFromDisk()

	entry, ok = ex.GetLog("saved-back")
	require.True(t, ok)
	require.NotNil(t, ex.CurrentBindingForLogEntry(entry))
	assert.True(t, ex.IsLogEntryAllowed(cfg, auth.UserGuest(cfg), entry))
	assert.Len(t, ex.GetLogsByBindingId("back"), 1)

	logs, _, err := ex.GetLogTrackingIdsACL(context.Background(), cfg, auth.UserGuest(cfg), 0, 100, "", "")
	require.NoError(t, err)
	assert.Len(t, logs, 1)
}

// While the action is back, the log follows its current ACLs, not those saved
// with the log.
func TestLoadedLogOfAbsentActionIsNotShownByItsSavedAcls(t *testing.T) {
	ex, cfg := loadedLogsExecutor(t)
	writeSavedLog(t, cfg.SaveLogs.ResultsDirectory, "saved-back", &config.Action{ID: "back", Title: "Back", Shell: "echo back", Acls: []string{"guest-logs"}})

	ex.LoadLogsFromDisk()
	reloadActions(ex, cfg, []*config.Action{{ID: "back", Title: "Back", Shell: "echo back"}})

	entry, ok := ex.GetLog("saved-back")
	require.True(t, ok)
	require.NotNil(t, ex.CurrentBindingForLogEntry(entry))
	assert.False(t, ex.IsLogEntryAllowed(cfg, auth.UserGuest(cfg), entry))
}
