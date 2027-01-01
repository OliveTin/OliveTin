package config

import (
	"testing"

	"github.com/OliveTin/OliveTin/internal/configissues"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSanitizeConfig(t *testing.T) {
	c := DefaultConfig()

	a := &Action{
		Title: "Mr Waffles",
		Arguments: []ActionArgument{
			{
				Name: "Carrots",
				Choices: []ActionArgumentChoice{
					{
						Value: "Waffle",
					},
				},
			},
			{
				Name: "foobar",
			},
		},
	}

	c.Actions = append(c.Actions, a)
	c.Sanitize()

	a2 := c.findAction("Mr Waffles")

	assert.NotNil(t, a2, "Found action after adding it")
	assert.Equal(t, 3, a2.Timeout, "Default timeout is set")
	assert.Equal(t, "hugeicons:CommandLineIcon", a2.Icon, "Default icon is the neutral CLI glyph")
	assert.Equal(t, "Carrots", a2.Arguments[0].Title, "Arg title is set to name")
	assert.Equal(t, "Waffle", a2.Arguments[0].Choices[0].Title, "Choice title is set to name")
}

func TestSanitizePopupOnStartHistory(t *testing.T) {
	c := DefaultConfig()
	c.DefaultPopupOnStart = "nothing"

	c.Actions = append(c.Actions, &Action{
		Title:        "With history",
		PopupOnStart: "history",
		Shell:        "true",
	})
	c.Sanitize()

	a := c.findAction("With history")
	if assert.NotNil(t, a) {
		assert.Equal(t, "history", a.OnClick, "history must be preserved on onclick")
		assert.Equal(t, "history", a.PopupOnStart, "legacy popupOnStart must mirror onclick")
	}
}

func TestSanitizeMigratesPopupOnStartToOnClick(t *testing.T) {
	c := DefaultConfig()
	c.Actions = append(c.Actions, &Action{
		Title:        "Legacy popup",
		PopupOnStart: "execution-dialog",
		Shell:        "true",
	})
	c.Sanitize()

	a := c.findAction("Legacy popup")
	require.NotNil(t, a)
	assert.Equal(t, "execution-dialog", a.OnClick)
	assert.Equal(t, "execution-dialog", a.PopupOnStart)
}

func TestSanitizeOnClickPreferredOverPopupOnStart(t *testing.T) {
	c := DefaultConfig()
	c.Actions = append(c.Actions, &Action{
		Title:        "Preferred onclick",
		OnClick:      "history",
		PopupOnStart: "execution-dialog",
		Shell:        "true",
	})
	c.Sanitize()

	a := c.findAction("Preferred onclick")
	require.NotNil(t, a)
	assert.Equal(t, "history", a.OnClick)
	assert.Equal(t, "history", a.PopupOnStart)
}

func TestSanitizeMigratesDefaultPopupOnStartToDefaultOnClick(t *testing.T) {
	c := DefaultConfig()
	c.DefaultPopupOnStart = "execution-dialog"
	c.DefaultOnClick = ""
	c.Sanitize()

	assert.Equal(t, "execution-dialog", c.DefaultOnClick)
	assert.Equal(t, "execution-dialog", c.DefaultPopupOnStart)
}

func TestSanitizeMigratesDefaultPopupOnStartWhenDefaultOnClickUnchanged(t *testing.T) {
	c := DefaultConfig()
	c.DefaultPopupOnStart = "execution-dialog"
	c.Actions = append(c.Actions, &Action{
		Title: "Uses default onclick",
		Shell: "true",
	})
	c.Sanitize()

	assert.Equal(t, "execution-dialog", c.DefaultOnClick)
	assert.Equal(t, "execution-dialog", c.DefaultPopupOnStart)

	a := c.findAction("Uses default onclick")
	require.NotNil(t, a)
	assert.Equal(t, "execution-dialog", a.OnClick)
	assert.Equal(t, "execution-dialog", a.PopupOnStart)
}

func TestSanitizeConfigInlineDashboardActions(t *testing.T) {
	c := DefaultConfig()

	inline := &Action{
		Shell: "date",
	}

	dashboardActionTitle := "Inline Dashboard Action"

	c.Dashboards = []*DashboardComponent{
		{
			Title: "My Dashboard",
			Contents: []*DashboardComponent{
				{
					Title:        dashboardActionTitle,
					InlineAction: inline,
				},
			},
		},
	}

	c.Sanitize()

	// Inline action should have been appended to the global Actions slice.
	assert.GreaterOrEqual(t, len(c.Actions), 1, "At least one action should exist after sanitization")

	// It should be discoverable by the dashboard component title when no explicit title was set.
	found := c.findAction(dashboardActionTitle)
	if assert.NotNil(t, found, "Inline dashboard action should be discoverable by title") {
		assert.Equal(t, dashboardActionTitle, found.Title, "Inline action title should default from dashboard component title")
		assert.Equal(t, 3, found.Timeout, "Inline action should have default timeout applied")
		assert.NotEmpty(t, found.Icon, "Inline action should have default icon applied")
		assert.NotEmpty(t, found.ID, "Inline action should have a generated ID")
	}
}

func TestValidateReservedActionArgumentNames(t *testing.T) {
	c := DefaultConfig()
	c.Actions = append(c.Actions, &Action{
		Title: "Reserved arg",
		Arguments: []ActionArgument{
			{Name: "ot_custom", Type: "ascii"},
		},
	})

	err := c.validateReservedActionArgumentNames()

	require.Error(t, err)
	assert.Contains(t, err.Error(), `action "Reserved arg" argument "ot_custom" uses reserved prefix "ot_"`)
}

func TestSanitizeActionGroupsDedupesGroupNames(t *testing.T) {
	c := DefaultConfig()
	c.ActionGroups = map[string]*ActionGroup{
		"unity": {MaxConcurrent: 1},
	}
	c.Actions = append(c.Actions, &Action{
		Title:  "Build",
		Shell:  "true",
		Groups: []string{"unity", "unity", ""},
	})

	c.Sanitize()

	action := c.findAction("Build")
	require.NotNil(t, action)
	assert.Equal(t, []string{"unity"}, action.Groups)
}

func TestSanitizeActionGroupsResolvesIcons(t *testing.T) {
	c := DefaultConfig()
	c.ActionGroups = map[string]*ActionGroup{
		"backup-jobs": {MaxConcurrent: 1, Icon: "backup"},
	}

	c.Sanitize()

	assert.Equal(t, "&#128190;", c.ActionGroups["backup-jobs"].Icon)
}

func TestSanitizeActionGroupsDefaultsQueueSize(t *testing.T) {
	c := DefaultConfig()
	c.ActionGroups = map[string]*ActionGroup{
		"unity": {MaxConcurrent: 1},
	}

	c.Sanitize()

	assert.Equal(t, defaultActionGroupQueueSize, c.ActionGroups["unity"].QueueSize)
}

func TestSanitizeActionGroupsPreservesExplicitQueueSize(t *testing.T) {
	c := DefaultConfig()
	c.ActionGroups = map[string]*ActionGroup{
		"unity": {MaxConcurrent: 1, QueueSize: 2},
	}

	c.Sanitize()

	assert.Equal(t, 2, c.ActionGroups["unity"].QueueSize)
}

func TestValidateReservedActionArgumentNamesAllowsNonReserved(t *testing.T) {
	c := DefaultConfig()
	c.Actions = append(c.Actions, &Action{
		Title: "Allowed arg",
		Arguments: []ActionArgument{
			{Name: "target", Type: "ascii"},
		},
	})

	require.NoError(t, c.validateReservedActionArgumentNames())
}

func TestValidateReservedActionArgumentNamesChecksInlineActions(t *testing.T) {
	c := DefaultConfig()
	c.Dashboards = []*DashboardComponent{
		{
			Title: "Dashboard",
			Contents: []*DashboardComponent{
				{
					Title: "Inline reserved arg",
					InlineAction: &Action{
						Shell: "echo test",
						Arguments: []ActionArgument{
							{Name: "ot_custom", Type: "ascii"},
						},
					},
				},
			},
		},
	}

	c.sanitizeDashboardsForInlineActions()
	err := c.validateReservedActionArgumentNames()

	require.Error(t, err)
	assert.Contains(t, err.Error(), `action "Inline reserved arg" argument "ot_custom" uses reserved prefix "ot_"`)
}

func TestValidateUniqueLocalUserAPIKeys(t *testing.T) {
	t.Parallel()

	err := validateUniqueLocalUserAPIKeys([]*LocalUser{
		{Username: "a", ApiKey: "same"},
		{Username: "b", ApiKey: "same"},
	})
	require.Error(t, err)

	err = validateUniqueLocalUserAPIKeys([]*LocalUser{
		{Username: "a", ApiKey: "one"},
		{Username: "b", ApiKey: "two"},
	})
	require.NoError(t, err)
}

func TestValidateChecklistChoiceValuesAllowsCommas(t *testing.T) {
	t.Parallel()

	c := DefaultConfig()
	c.Actions = append(c.Actions, &Action{
		Title: "Checklist commas",
		Shell: "true",
		Arguments: []ActionArgument{
			{
				Name: "segments",
				Type: "checklist",
				Choices: []ActionArgumentChoice{
					{Value: "kitchen,bedroom"},
				},
			},
		},
	})

	err := c.validateChecklistChoiceValues()
	require.NoError(t, err)
}

func stickyIssuesWithCode(code string) []configissues.Issue {
	out := make([]configissues.Issue, 0)
	for _, issue := range configissues.CopySticky() {
		if issue.Code == code {
			out = append(out, issue)
		}
	}
	return out
}

func TestSanitizeReportsUnknownOnClick(t *testing.T) {
	configissues.BeginConfigLoad()
	c := DefaultConfig()
	c.Actions = append(c.Actions, &Action{Title: "Ping", OnClick: "myexample"})
	c.Sanitize()

	issues := stickyIssuesWithCode(configissues.CodeOnClickUnknown)
	require.Len(t, issues, 1)
	assert.Equal(t, "Ping", issues[0].ActionTitle)
	assert.Equal(t, "myexample", issues[0].Source)
	assert.Equal(t, "nothing", c.findAction("Ping").OnClick, "Unknown onclick still falls back to the default")
}

func TestSanitizeAcceptsKnownOnClickValues(t *testing.T) {
	configissues.BeginConfigLoad()
	c := DefaultConfig()
	for _, value := range []string{"", "default", "nothing", "execution-dialog", "execution-dialog-output-html", "execution-dialog-stdout-only", "execution-button", "history"} {
		c.Actions = append(c.Actions, &Action{Title: "Action " + value, OnClick: value})
	}
	c.Sanitize()

	assert.Empty(t, stickyIssuesWithCode(configissues.CodeOnClickUnknown))
}

func TestSanitizeReportsUnknownDefaultOnClickOnce(t *testing.T) {
	configissues.BeginConfigLoad()
	c := DefaultConfig()
	c.DefaultOnClick = "myexample"
	c.Actions = append(c.Actions, &Action{Title: "Ping"})
	c.Sanitize()
	c.Sanitize()

	issues := stickyIssuesWithCode(configissues.CodeOnClickUnknown)
	require.NotEmpty(t, issues)
	for _, issue := range issues {
		assert.Empty(t, issue.ActionTitle, "Only defaultOnClick is reported, not each action inheriting it")
	}
}

func TestActionsWithoutIDGetTheSameIDEachLoad(t *testing.T) {
	load := func() []*Action {
		cfg := DefaultConfig()
		cfg.Actions = []*Action{{Title: "Backup"}, {Title: "Twin"}, {Title: "Twin"}, {ID: "explicit", Title: "Explicit"}}
		cfg.Sanitize()

		return cfg.Actions
	}

	first, second := load(), load()

	assert.Equal(t, first[0].ID, second[0].ID, "an action without an id keeps the same ID")
	assert.NotEqual(t, first[1].ID, first[2].ID, "actions that share a title must not share an ID")
	assert.NotEqual(t, first[1].ID, second[1].ID, "actions that share a title get no lasting ID")
	assert.Equal(t, "explicit", first[3].ID)
}

// The ID of an action without an id changes when what it runs or who may use
// it changes, so its old logs are not linked to the new definition.
func TestGeneratedActionIDChangesWithCommandAndAccess(t *testing.T) {
	sanitizedID := func(action *Action) string {
		cfg := DefaultConfig()
		cfg.Actions = []*Action{action}
		cfg.Sanitize()

		return cfg.Actions[0].ID
	}

	base := sanitizedID(&Action{Title: "Secret", Shell: "echo private"})
	changed := map[string]*Action{
		"shell":     {Title: "Secret", Shell: "echo public"},
		"exec":      {Title: "Secret", Exec: []string{"echo", "private"}},
		"execTool":  {Title: "Secret", ExecTool: &ExecToolConfig{Name: "k8s", Config: map[string]any{"image": "busybox"}}},
		"acls":      {Title: "Secret", Shell: "echo private", Acls: []string{"guests"}},
		"entity":    {Title: "Secret", Shell: "echo private", Entity: "server"},
		"after":     {Title: "Secret", Shell: "echo private", ShellAfterCompleted: "echo done"},
		"arguments": {Title: "Secret", Shell: "echo private", Arguments: []ActionArgument{{Name: "a", Type: "int"}}},
	}

	for name, action := range changed {
		assert.NotEqual(t, base, sanitizedID(action), name)
	}

	assert.Equal(t, base, sanitizedID(&Action{Title: "Secret", Shell: "echo private", Icon: "x", Timeout: 9}), "other settings keep the ID")
}

func TestActionsWithoutIDThatShareATitleButDifferGetLastingIDs(t *testing.T) {
	load := func() []*Action {
		cfg := DefaultConfig()
		cfg.Actions = []*Action{{Title: "Restart", Shell: "echo a"}, {Title: "Restart", Shell: "echo b"}}
		cfg.Sanitize()

		return cfg.Actions
	}

	first, second := load(), load()

	assert.NotEqual(t, first[0].ID, first[1].ID)
	assert.Equal(t, first[0].ID, second[0].ID)
	assert.Equal(t, first[1].ID, second[1].ID)
}

// Issues about an action without an id name the ID it ends up with, so that
// they are shown to the users who may see that action.
func TestIssuesOfActionWithoutIDNameItsFinalID(t *testing.T) {
	configissues.BeginConfigLoad()
	c := DefaultConfig()
	c.Actions = []*Action{{Title: "Ping", Shell: "echo {{ host }}", OnClick: "myexample", Arguments: []ActionArgument{{Name: "host"}}}}
	c.Dashboards = []*DashboardComponent{{Title: "Dash", Contents: []*DashboardComponent{
		{Title: "Inline", InlineAction: &Action{Shell: "echo {{ name }}", Arguments: []ActionArgument{{Name: "name"}}}},
	}}}
	c.Sanitize()

	idsByTitle := map[string]string{}
	for _, action := range c.Actions {
		idsByTitle[action.Title] = action.ID
	}

	issues := append(stickyIssuesWithCode(configissues.CodeArgTypeUnset), stickyIssuesWithCode(configissues.CodeOnClickUnknown)...)
	require.Len(t, issues, 3)
	for _, issue := range issues {
		assert.Equal(t, idsByTitle[issue.ActionTitle], issue.ActionID, "%s issue of %q", issue.Code, issue.ActionTitle)
	}
}

// An action without an id whose generated ID would equal another action's
// configured id keeps a random ID, so the two never share an ID.
func TestGeneratedActionIDDoesNotTakeAConfiguredID(t *testing.T) {
	taken := GeneratedActionID(&Action{Title: "Backup", Shell: "echo backup"})

	c := DefaultConfig()
	c.Actions = []*Action{{Title: "Backup", Shell: "echo backup"}, {ID: taken, Title: "Other", Shell: "echo other"}}
	c.Sanitize()

	assert.Equal(t, taken, c.Actions[1].ID, "a configured id is kept")
	assert.NotEqual(t, c.Actions[0].ID, c.Actions[1].ID)
}

func TestSanitizeLogOutputMaxBytes(t *testing.T) {
	cfg := DefaultConfig()
	assert.Equal(t, DefaultLogOutputMaxBytes, cfg.LogOutputMaxBytes)

	cfg.LogOutputMaxBytes = 0
	cfg.Sanitize()
	assert.Equal(t, DefaultLogOutputMaxBytes, cfg.LogOutputMaxBytes)

	cfg.LogOutputMaxBytes = 4096
	cfg.Sanitize()
	assert.Equal(t, 4096, cfg.LogOutputMaxBytes)
}

func TestSanitizeActionExecutionMode(t *testing.T) {
	t.Run("execTool with shell clears shell and exec", func(t *testing.T) {
		a := &Action{Title: "Mixed", Shell: "echo hi", ExecTool: &ExecToolConfig{Name: "k8s", Config: map[string]any{"image": "busybox"}}}
		sanitizeActionExecutionMode(a)
		assert.Empty(t, a.Shell)
		assert.Nil(t, a.Exec)
		assert.NotNil(t, a.ExecTool)
	})
	t.Run("shell and exec keeps exec only", func(t *testing.T) {
		a := &Action{Title: "Both", Shell: "echo hi", Exec: []string{"echo", "hi"}}
		sanitizeActionExecutionMode(a)
		assert.Empty(t, a.Shell)
		assert.NotEmpty(t, a.Exec)
	})
	t.Run("execTool with empty name cleared", func(t *testing.T) {
		a := &Action{Title: "Bad", ExecTool: &ExecToolConfig{Name: "", Config: map[string]any{}}}
		sanitizeActionExecutionMode(a)
		assert.Nil(t, a.ExecTool)
	})
}
