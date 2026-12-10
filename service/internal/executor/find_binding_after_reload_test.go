package executor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/OliveTin/OliveTin/internal/config"
)

func reloadedAction(id string, title string, command string) *config.Action {
	return &config.Action{ID: id, Title: title, Exec: []string{"echo", command}}
}

func TestFindBindingWithNoEntityFindsReloadedActionByID(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{reloadedAction("backup", "Backup", "old")}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()
	heldByCron := cfg.Actions[0]

	cfg.Actions = []*config.Action{reloadedAction("backup", "Backup", "new")}
	ex.RebuildActionMap()

	binding := ex.FindBindingWithNoEntity(heldByCron)
	require.NotNil(t, binding)
	assert.Equal(t, []string{"echo", "new"}, binding.Action.Exec)
}

func TestFindBindingWithNoEntityFindsReloadedActionByTitle(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{reloadedAction("", "Backup", "old")}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()
	heldByCron := cfg.Actions[0]

	cfg.Actions = []*config.Action{reloadedAction("", "Other", "other"), reloadedAction("", "Backup", "new")}
	ex.RebuildActionMap()

	binding := ex.FindBindingWithNoEntity(heldByCron)
	require.NotNil(t, binding)
	assert.Equal(t, "Backup", binding.Action.Title)
	assert.Equal(t, []string{"echo", "new"}, binding.Action.Exec)
}

func TestFindBindingWithNoEntityReturnsNilForRemovedAction(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{reloadedAction("", "Removed", "removed"), reloadedAction("", "Kept", "kept")}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()
	heldByCron := cfg.Actions[0]

	cfg.Actions = []*config.Action{reloadedAction("", "Kept", "kept")}
	ex.RebuildActionMap()

	assert.Nil(t, ex.FindBindingWithNoEntity(heldByCron), "a trigger for a removed action must not run another action")
}

func TestFindBindingWithNoEntityIgnoresEntityActionsAndNil(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{{ID: "per-server", Title: "Per server", Exec: []string{"echo"}, Entity: "server"}}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()

	assert.Nil(t, ex.FindBindingWithNoEntity(cfg.Actions[0]))
	assert.Nil(t, ex.FindBindingWithNoEntity(nil))
}
