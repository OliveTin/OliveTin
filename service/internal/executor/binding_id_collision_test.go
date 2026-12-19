package executor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/configissues"
	"github.com/OliveTin/OliveTin/internal/entities"
)

// Action IDs and entity keys can both contain dots, so joining them with a
// dot would give two different action and entity pairs the same binding.
func TestEntityBindingIDsDifferWhenIDsAndKeysContainDots(t *testing.T) {
	restart := &config.Action{ID: "restart", Title: "Restart", Shell: "echo restart"}
	restartWeb := &config.Action{ID: "restart.web", Title: "Restart web", Shell: "echo restart web"}

	assert.NotEqual(t, generateActionBindingId(restart, "web.prod"), generateActionBindingId(restartWeb, "prod"))
}

func TestEntityActionsWithDottedIDsAndKeysAreBothBound(t *testing.T) {
	entities.ClearEntitiesOfType("dotted_a")
	entities.ClearEntitiesOfType("dotted_b")
	t.Cleanup(func() {
		entities.ClearEntitiesOfType("dotted_a")
		entities.ClearEntitiesOfType("dotted_b")
	})
	entities.AddEntity("dotted_a", "web.prod", map[string]any{"name": "a"})
	entities.AddEntity("dotted_b", "prod", map[string]any{"name": "b"})

	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{
		{ID: "restart", Title: "Restart", Shell: "echo a", Entity: "dotted_a"},
		{ID: "restart.web", Title: "Restart web", Shell: "echo b", Entity: "dotted_b"},
	}
	cfg.Sanitize()
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()

	ex.MapActionBindingsLock.RLock()
	defer ex.MapActionBindingsLock.RUnlock()
	assert.Len(t, ex.MapActionBindings, 2)
}

func TestBindingIDCollisionDisablesEveryBindingWithThatID(t *testing.T) {
	entities.ClearEntitiesOfType("collide")
	t.Cleanup(func() { entities.ClearEntitiesOfType("collide") })
	entities.AddEntity("collide", "web", map[string]any{"name": "web"})

	entityAction := &config.Action{ID: "per-server", Title: "Per server", Shell: "echo entity", Entity: "collide"}
	entityBindingID := generateActionBindingId(entityAction, "web")
	plainAction := &config.Action{ID: entityBindingID, Title: "Plain", Shell: "echo plain"}
	other := &config.Action{ID: "other", Title: "Other", Shell: "echo other"}

	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{entityAction, plainAction, other}
	cfg.Sanitize()
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()

	assert.Nil(t, ex.FindBindingByID(entityBindingID), "neither the entity binding nor the plain action may take the ID")
	assert.Nil(t, ex.FindBindingWithNoEntity(plainAction))
	assert.NotNil(t, ex.FindBindingByID("other"))
	assert.True(t, hasIssueWithCode(configissues.CodeActionBindingIDCollision), "the collision must be reported on the Diagnostics page")
}

func TestFixingABindingIDCollisionRestoresTheBindings(t *testing.T) {
	entities.ClearEntitiesOfType("collide_fix")
	t.Cleanup(func() { entities.ClearEntitiesOfType("collide_fix") })
	entities.AddEntity("collide_fix", "web", map[string]any{"name": "web"})

	entityAction := &config.Action{ID: "per-server", Title: "Per server", Shell: "echo entity", Entity: "collide_fix"}
	entityBindingID := generateActionBindingId(entityAction, "web")
	plainAction := &config.Action{ID: entityBindingID, Title: "Plain", Shell: "echo plain"}

	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{entityAction, plainAction}
	cfg.Sanitize()
	ex := DefaultExecutor(cfg)
	ex.RebuildActionMap()
	require.Nil(t, ex.FindBindingByID(entityBindingID))

	plainAction.ID = "plain"
	ex.RebuildActionMap()

	assert.NotNil(t, ex.FindBindingByID(entityBindingID))
	assert.NotNil(t, ex.FindBindingByID("plain"))
	assert.False(t, hasIssueWithCode(configissues.CodeActionBindingIDCollision))
}

func hasIssueWithCode(code string) bool {
	for _, issue := range configissues.List() {
		if issue.Code == code {
			return true
		}
	}
	return false
}
