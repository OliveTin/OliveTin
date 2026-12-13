package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDuplicateActionIDsAfterSanitize(t *testing.T) {
	c := DefaultConfig()
	c.Actions = []*Action{
		{Title: "One", ID: "x", Shell: "echo 1"},
		{Title: "Unique", ID: "y", Shell: "echo y"},
		{Title: "Two", ID: "x", Shell: "echo 2"},
		{Title: "A", ID: "z", Shell: "echo a"},
		{Title: "Three", ID: "x", Shell: "echo 3"},
		{Title: "B", ID: "z", Shell: "echo b"},
	}
	c.Sanitize()

	duplicates := c.DuplicateActionIDs()
	require.Len(t, duplicates, 2)
	assert.Equal(t, "x", duplicates[0].ID)
	assert.Equal(t, []*Action{c.Actions[0], c.Actions[2], c.Actions[4]}, duplicates[0].Actions)
	assert.Equal(t, "z", duplicates[1].ID)
	assert.Len(t, duplicates[1].Actions, 2)
	assert.Equal(t, map[string]bool{"x": true, "z": true}, c.DuplicateActionIDSet())
}

// Generated IDs never collide: an action without an id whose generated ID
// would match another action's keeps a random one.
func TestActionsWithoutIDAreNeverDuplicates(t *testing.T) {
	first := &Action{Title: "Same", Shell: "echo same"}
	c := DefaultConfig()
	c.Actions = []*Action{first, {Title: "Same", Shell: "echo same"}}
	c.Sanitize()

	c.Actions = append(c.Actions, &Action{Title: "Configured", ID: GeneratedActionID(first), Shell: "echo same"})
	c.Sanitize()

	assert.Empty(t, c.DuplicateActionIDs())
}

// An inline dashboard action with the id of a top-level action refers to that
// action, so it is not added as a second action with the same id.
func TestInlineActionWithTopLevelIDIsNotADuplicate(t *testing.T) {
	c := DefaultConfig()
	c.Actions = []*Action{{Title: "Restart", ID: "restart", Shell: "echo top"}}
	c.Dashboards = []*DashboardComponent{{
		Title:    "Ops",
		Contents: []*DashboardComponent{{Title: "Restart", InlineAction: &Action{ID: "restart", Shell: "echo inline"}}},
	}}
	c.Sanitize()

	require.Len(t, c.Actions, 1)
	assert.Empty(t, c.DuplicateActionIDs())
}

func TestDuplicateActionIDsIgnoresNilAndEmpty(t *testing.T) {
	c := DefaultConfig()
	c.Actions = []*Action{nil, {Title: "A"}, {Title: "B"}, nil}

	assert.Empty(t, c.DuplicateActionIDs())
}
