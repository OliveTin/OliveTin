package configcheck_test

import (
	"path/filepath"
	"testing"

	"github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/configcheck"
	"github.com/OliveTin/OliveTin/internal/configissues"
	"github.com/OliveTin/OliveTin/internal/entities"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRebuildWatcherPathMissingDir(t *testing.T) {
	configissues.BeginConfigLoad()
	configissues.Replace(nil)

	missing := filepath.Join(t.TempDir(), "does-not-exist")
	cfg := config.DefaultConfig()
	cfg.Actions = []*config.Action{
		{
			Title:                  "On create",
			ID:                     "on_create",
			SourceFile:             "/etc/OliveTin/config.yaml",
			ExecOnFileCreatedInDir: []string{missing},
		},
	}

	configcheck.Rebuild(cfg)

	issues := configissues.List()
	require.True(t, hasCode(issues, configissues.CodeWatcherPath))

	var found *configissues.Issue
	for i := range issues {
		if issues[i].Code == configissues.CodeWatcherPath {
			found = &issues[i]
			break
		}
	}
	require.NotNil(t, found)
	assert.Equal(t, missing, found.Source)
	assert.Equal(t, "/etc/OliveTin/config.yaml", found.ConfigFile)
	assert.Contains(t, found.Message, missing)
	assert.Contains(t, found.Message, "Could not create watcher")
}

func TestRebuildKeepsEntityWatchFailureReportedByTheWatcher(t *testing.T) {
	entities.ResetEntityWatchersForTests()
	t.Cleanup(func() {
		entities.ResetEntityWatchersForTests()
		entities.ClearEntitiesOfType("rebuild_watch_failure")
	})
	configissues.BeginConfigLoad()
	configissues.Replace(nil)

	dir := t.TempDir()
	path := filepath.Join(dir, "missing-dir", "servers.yaml")
	cfg := config.DefaultConfig()
	cfg.SetDir(dir)
	cfg.Entities = []*config.EntityFile{{Name: "rebuild_watch_failure", File: path}}

	entities.SyncEntityFileWatchers(cfg)
	failure, failed := entities.EntityWatchFailure(path)
	require.True(t, failed)

	configcheck.Rebuild(cfg)

	watcherIssues := make([]configissues.Issue, 0)
	for _, issue := range configissues.List() {
		if issue.Code == configissues.CodeWatcherPath {
			watcherIssues = append(watcherIssues, issue)
		}
	}
	require.Len(t, watcherIssues, 1, "the rebuild should keep the watcher's own issue rather than add another")
	assert.Contains(t, watcherIssues[0].Message, failure)
}
