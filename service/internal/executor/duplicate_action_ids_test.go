package executor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OliveTin/OliveTin/internal/auth"
	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/entities"
)

func TestDuplicateActionIDsAreNotBound(t *testing.T) {
	cfg := config.DefaultConfig()
	first := reloadedAction("restart", "Restart web", "web")
	second := reloadedAction("restart", "Restart db", "db")
	other := reloadedAction("other", "Other", "other")
	cfg.Actions = []*config.Action{first, second, other}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()

	assert.Nil(t, ex.FindBindingByID("restart"))
	assert.Nil(t, ex.FindBindingWithNoEntity(first), "a cron, startup, file or webhook trigger of the first action must not run")
	assert.Nil(t, ex.FindBindingWithNoEntity(second), "a cron, startup, file or webhook trigger of the second action must not run")
	assert.Nil(t, ex.findBindingByActionTitle("Restart web", ""), "an action trigger must not find the first action")
	assert.Nil(t, ex.findBindingByActionTitle("Restart db", ""), "an action trigger must not find the second action")
	assert.NotNil(t, ex.FindBindingByID("other"))
}

func TestThreeActionsWithTheSameIDAreNotBound(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{
		reloadedAction("x", "One", "1"),
		reloadedAction("x", "Two", "2"),
		reloadedAction("x", "Three", "3"),
	}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()

	assert.Nil(t, ex.FindBindingByID("x"))
	for _, action := range cfg.Actions {
		assert.Nil(t, ex.FindBindingWithNoEntity(action))
	}
}

func TestEntityActionsWithTheSameIDAreNotBound(t *testing.T) {
	entities.ClearEntitiesOfType("dupserver")
	t.Cleanup(func() { entities.ClearEntitiesOfType("dupserver") })
	entities.AddEntity("dupserver", "0", map[string]any{"name": "a"})

	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{
		{ID: "per-server", Title: "Start", Exec: []string{"echo", "start"}, Entity: "dupserver"},
		{ID: "per-server", Title: "Stop", Exec: []string{"echo", "stop"}, Entity: "dupserver"},
	}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()

	ex.MapActionBindingsLock.RLock()
	defer ex.MapActionBindingsLock.RUnlock()
	assert.Empty(t, ex.MapActionBindings)
}

func TestTriggerOfDuplicatedActionIDDoesNotRun(t *testing.T) {
	cfg := config.DefaultConfig()
	first := reloadedAction("restart", "Restart web", "web")
	second := reloadedAction("restart", "Restart db", "db")
	first.MaxConcurrent = 1
	second.MaxConcurrent = 1
	cfg.Actions = []*config.Action{first, second}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()

	req := &ExecutionRequest{
		Binding:           ex.FindBindingWithNoEntity(first),
		Cfg:               cfg,
		AuthenticatedUser: auth.UserFromSystem(cfg, "cron"),
	}
	wg, _ := ex.ExecRequest(req)
	wg.Wait()

	entry := req.LogEntry()
	require.NotNil(t, entry)
	assert.False(t, entry.ExecutionStarted)
	assert.NotEqual(t, "Restart db", entry.ActionTitle)
	assert.NotContains(t, entry.Output, "web")
	assert.NotContains(t, entry.Output, "db")
}

func TestFixingDuplicateActionIDsRestoresTheBindings(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{reloadedAction("restart", "Restart web", "web"), reloadedAction("restart", "Restart db", "db")}
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()
	require.Nil(t, ex.FindBindingByID("restart"))

	cfg.Actions = []*config.Action{reloadedAction("restart_web", "Restart web", "web"), reloadedAction("restart", "Restart db", "db")}
	ex.RebuildActionMap()

	binding := ex.FindBindingByID("restart")
	require.NotNil(t, binding)
	assert.Equal(t, "Restart db", binding.Action.Title)
	assert.NotNil(t, ex.FindBindingByID("restart_web"))
}
