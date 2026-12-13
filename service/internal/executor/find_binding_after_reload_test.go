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

// An action without an id is found again after a reload while what it runs
// and who may use it stay the same.
func TestFindBindingWithNoEntityFindsUnchangedReloadedActionWithoutID(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{reloadedAction("", "Backup", "same")}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()
	heldByCron := cfg.Actions[0]

	reloaded := reloadedAction("", "Backup", "same")
	reloaded.Timeout = 7
	cfg.Actions = []*config.Action{reloadedAction("", "Other", "other"), reloaded}
	ex.RebuildActionMap()

	binding := ex.FindBindingWithNoEntity(heldByCron)
	require.NotNil(t, binding)
	assert.Same(t, reloaded, binding.Action)
}

// A trigger of an action without an id must not run a different command that
// has taken its title after a reload.
func TestFindBindingWithNoEntityDoesNotFindChangedActionWithoutID(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{reloadedAction("", "Backup", "old")}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()
	heldByCron := cfg.Actions[0]

	cfg.Actions = []*config.Action{reloadedAction("", "Backup", "new")}
	ex.RebuildActionMap()

	assert.Nil(t, ex.FindBindingWithNoEntity(heldByCron))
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
