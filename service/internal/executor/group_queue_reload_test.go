package executor

import (
	"testing"
	"time"

	auth "github.com/OliveTin/OliveTin/internal/auth"
	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/stretchr/testify/require"
)

func TestQueuedRunStartsWhenAReloadMovesItToAGroupWithRoom(t *testing.T) {
	t.Parallel()

	slowAction := &config.Action{
		ID:     "slow",
		Title:  "Slow job",
		Shell:  "sleep 5",
		Groups: []string{"busy"},
	}
	queuedAction := &config.Action{
		ID:     "queued",
		Title:  "Queued job",
		Shell:  "echo moved",
		Groups: []string{"busy"},
	}

	e, cfg := testGroupExecutor(
		[]*config.Action{slowAction, queuedAction},
		map[string]*config.ActionGroup{
			"busy": {MaxConcurrent: 1},
			"free": {MaxConcurrent: 1},
		},
	)

	_, slowTracking := e.ExecRequest(&ExecutionRequest{
		Binding:           e.FindBindingWithNoEntity(slowAction),
		Cfg:               cfg,
		AuthenticatedUser: auth.UserFromSystem(cfg, "testuser"),
	})
	waitUntilExecutionStarted(t, e, slowTracking)

	queuedWg, queuedTracking := e.ExecRequest(&ExecutionRequest{
		Binding:           e.FindBindingWithNoEntity(queuedAction),
		Cfg:               cfg,
		AuthenticatedUser: auth.UserFromSystem(cfg, "testuser"),
	})
	require.Eventually(t, func() bool {
		snapshot, ok := e.SnapshotLog(queuedTracking)
		return ok && snapshot.Queued
	}, time.Second, 10*time.Millisecond)

	queuedAction.Groups = []string{"free"}
	e.RebuildActionMap()

	finished := make(chan struct{})
	go func() {
		queuedWg.Wait()
		close(finished)
	}()

	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("the queued run kept waiting for the busy group after a reload moved its action to a group with room")
	}

	snapshot, ok := e.SnapshotLog(queuedTracking)
	require.True(t, ok)
	require.Contains(t, snapshot.Output, "moved")
}

func TestQueuedRunIsBlockedAtTheReloadThatRemovesItsAction(t *testing.T) {
	t.Parallel()

	slowAction := &config.Action{ID: "slow", Title: "Slow job", Shell: "sleep 5", Groups: []string{"busy"}}
	queuedAction := &config.Action{ID: "queued", Title: "Queued job", Shell: "echo should-not-run", Groups: []string{"busy"}}

	e, cfg := testGroupExecutor(
		[]*config.Action{slowAction, queuedAction},
		map[string]*config.ActionGroup{"busy": {MaxConcurrent: 1}},
	)

	_, slowTracking := e.ExecRequest(&ExecutionRequest{
		Binding:           e.FindBindingWithNoEntity(slowAction),
		Cfg:               cfg,
		AuthenticatedUser: auth.UserFromSystem(cfg, "testuser"),
	})
	waitUntilExecutionStarted(t, e, slowTracking)

	_, queuedTracking := e.ExecRequest(&ExecutionRequest{
		Binding:           e.FindBindingWithNoEntity(queuedAction),
		Cfg:               cfg,
		AuthenticatedUser: auth.UserFromSystem(cfg, "testuser"),
	})
	require.Eventually(t, func() bool {
		snapshot, ok := e.SnapshotLog(queuedTracking)
		return ok && snapshot.Queued
	}, time.Second, 10*time.Millisecond)

	cfg.Actions = []*config.Action{slowAction}
	e.RebuildActionMap()

	require.Eventually(t, func() bool {
		snapshot, ok := e.SnapshotLog(queuedTracking)
		return ok && snapshot.Blocked && !snapshot.Queued
	}, 2*time.Second, 10*time.Millisecond, "a queued run whose action was removed must be blocked at the reload, not when the busy group frees up")

	snapshot, _ := e.SnapshotLog(queuedTracking)
	require.NotContains(t, snapshot.Output, "should-not-run")
}
