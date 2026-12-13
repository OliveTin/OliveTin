package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/OliveTin/OliveTin/gen/olivetin/api/v1"
	"github.com/OliveTin/OliveTin/internal/auth"
	"github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/executor"
	yamlv3 "gopkg.in/yaml.v3"
)

const queuedRunConfig = `
authLocalUsers:
  enabled: true
  users:
    - username: bob
      usergroup: users
      apiKey: bob-key
defaultPermissions:
  view: false
  exec: false
  logs: false
accessControlLists:
  - name: users
    matchUsergroups: [users]
    permissions: {view: true, exec: true, logs: true}
  - name: sys
    matchUsergroups: [system]
    permissions: {view: true, exec: true, logs: true}
actionGroups:
  g:
    maxConcurrent: 1
    queueSize: 5
actions:
  - title: Hold
    id: hold
    shell: sleep 1
    groups: [g]
    acls: [sys]
  - title: Target
    id: target
    shell: echo OLD-DEFINITION-RAN
    groups: [g]
    acls: [users]
`

// queueTargetBehindHold starts "hold" so that bob's run of "target" waits in
// the action group queue, and returns the queued run's tracking ID.
func queueTargetBehindHold(t *testing.T, s *reloadAuthServer) string {
	t.Helper()

	hold := s.ex.FindBindingByID("hold")
	require.NotNil(t, hold)
	_, holdID := s.ex.ExecRequest(&executor.ExecutionRequest{Binding: hold, Cfg: s.cfg, AuthenticatedUser: auth.UserFromSystem(s.cfg, "cron")})
	require.Eventually(t, func() bool {
		entry, ok := s.ex.GetLog(holdID)
		return ok && entry.Process != nil
	}, 2*time.Second, 10*time.Millisecond, "hold must be running")

	req := connect.NewRequest(&apiv1.StartActionRequest{BindingId: "target"})
	req.Header().Set("Authorization", "Bearer bob-key")
	resp, err := s.client.StartAction(context.Background(), req)
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		entry, ok := s.ex.GetLog(resp.Msg.ExecutionTrackingId)
		return ok && entry.Queued
	}, 2*time.Second, 10*time.Millisecond, "target must be queued behind hold")

	return resp.Msg.ExecutionTrackingId
}

func waitForQueuedRun(t *testing.T, s *reloadAuthServer, trackingID string) *executor.InternalLogEntry {
	t.Helper()

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		entry, _ := s.ex.GetLog(trackingID)
		if entry != nil && entry.ExecutionFinished {
			return entry
		}
		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("queued run %s did not finish", trackingID)
	return nil
}

func TestQueuedRunOfRemovedActionDoesNotRun(t *testing.T) {
	s := newReloadAuthServer(t, queuedRunConfig)
	trackingID := queueTargetBehindHold(t, s)

	removed, _, found := strings.Cut(queuedRunConfig, "  - title: Target")
	require.True(t, found)
	s.reload(t, removed)

	entry := waitForQueuedRun(t, s, trackingID)
	assert.True(t, entry.Blocked)
	assert.NotContains(t, entry.Output, "OLD-DEFINITION-RAN")
}

func TestQueuedRunUsesCurrentCommandAfterReload(t *testing.T) {
	s := newReloadAuthServer(t, queuedRunConfig)
	trackingID := queueTargetBehindHold(t, s)

	s.reload(t, strings.Replace(queuedRunConfig, "OLD-DEFINITION-RAN", "NEW-DEFINITION-RAN", 1))

	entry := waitForQueuedRun(t, s, trackingID)
	assert.False(t, entry.Blocked)
	assert.Contains(t, entry.Output, "NEW-DEFINITION-RAN")
	assert.NotContains(t, entry.Output, "OLD-DEFINITION-RAN")
}

func TestQueuedRunUsesCurrentAclsAfterReload(t *testing.T) {
	s := newReloadAuthServer(t, queuedRunConfig)
	trackingID := queueTargetBehindHold(t, s)

	s.reload(t, strings.Replace(queuedRunConfig, "matchUsergroups: [users]", "matchUsergroups: [admins]", 1))

	entry := waitForQueuedRun(t, s, trackingID)
	assert.True(t, entry.Blocked)
	assert.NotContains(t, entry.Output, "OLD-DEFINITION-RAN")
}

// busyGroupConfig adds group h, and an action "busy" in it that runs for the
// given time, to queuedRunConfig.
func busyGroupConfig(sleep string) string {
	return strings.Replace(queuedRunConfig, "actions:\n", `  h:
    maxConcurrent: 1
    queueSize: 5
actions:
  - title: Busy
    id: busy
    shell: sleep `+sleep+`
    groups: [h]
    acls: [sys]
`, 1)
}

func moveTargetToGroupH(config string) string {
	return strings.Replace(config, "echo OLD-DEFINITION-RAN\n    groups: [g]", "echo OLD-DEFINITION-RAN\n    groups: [h]", 1)
}

// When a reload moves a queued run to another full group, the queue shows the
// group it now waits for.
func TestQueuedRunShowsTheGroupItWaitsForAfterReload(t *testing.T) {
	config := busyGroupConfig("3")
	s := newReloadAuthServer(t, config)

	busyWg, _ := s.ex.ExecRequest(&executor.ExecutionRequest{Binding: s.ex.FindBindingByID("busy"), Cfg: s.cfg, AuthenticatedUser: auth.UserFromSystem(s.cfg, "cron")})
	t.Cleanup(busyWg.Wait)
	trackingID := queueTargetBehindHold(t, s)
	t.Cleanup(func() { waitForQueuedRun(t, s, trackingID) })

	s.reload(t, moveTargetToGroupH(config))

	// Once hold finishes, g has room but h is still full.
	assert.Eventually(t, func() bool {
		entry, ok := s.ex.GetLog(trackingID)
		return ok && entry.QueuedForGroup == "h"
	}, 2500*time.Millisecond, 20*time.Millisecond, "the queued run must show it waits for group h")

	entry, ok := s.ex.GetLog(trackingID)
	require.True(t, ok)
	assert.True(t, entry.Queued)
	assert.False(t, entry.ExecutionStarted, "busy must still fill group h")
	assert.Equal(t, `Queued waiting for action group "h"`, entry.Output)
}

// The queued run is moved to group h by a reload, while "busy" fills h. It
// must wait for h, not start as soon as g has room.
func TestQueuedRunWaitsForItsCurrentGroupAfterReload(t *testing.T) {
	withBusyGroup := busyGroupConfig("2")
	s := newReloadAuthServer(t, withBusyGroup)

	busyWg, busyID := s.ex.ExecRequest(&executor.ExecutionRequest{Binding: s.ex.FindBindingByID("busy"), Cfg: s.cfg, AuthenticatedUser: auth.UserFromSystem(s.cfg, "cron")})
	trackingID := queueTargetBehindHold(t, s)

	s.reload(t, moveTargetToGroupH(withBusyGroup))

	entry := waitForQueuedRun(t, s, trackingID)
	busyWg.Wait()
	busy, ok := s.ex.GetLog(busyID)
	require.True(t, ok)

	assert.False(t, entry.Blocked)
	assert.False(t, entry.DatetimeFinished.Before(busy.DatetimeFinished), "the queued run ran while its current group was full")
}

const logAclConfig = `
authLocalUsers:
  enabled: true
  users:
    - username: bob
      usergroup: users
      apiKey: bob-key
defaultPermissions:
  view: false
  exec: false
  logs: false
  kill: false
accessControlLists:
  - name: users
    matchUsergroups: [users]
    permissions: {view: true, exec: true, logs: true, kill: true}
actions:
  - title: Secret
    id: secret
    shell: echo SECRET-LOG-OUTPUT
    acls: [users]
  - title: Long
    id: long
    shell: sleep 5
    timeout: 10
    acls: [users]
`

func startAsBob(t *testing.T, s *reloadAuthServer, bindingID string) string {
	t.Helper()

	req := connect.NewRequest(&apiv1.StartActionRequest{BindingId: bindingID})
	req.Header().Set("Authorization", "Bearer bob-key")
	resp, err := s.client.StartAction(context.Background(), req)
	require.NoError(t, err)

	return resp.Msg.ExecutionTrackingId
}

func asBob[T any](msg *T) *connect.Request[T] {
	req := connect.NewRequest(msg)
	req.Header().Set("Authorization", "Bearer bob-key")
	return req
}

func requireLogsHiddenFromBob(t *testing.T, s *reloadAuthServer, trackingID string) {
	t.Helper()

	_, err := s.client.ExecutionStatus(context.Background(), asBob(&apiv1.ExecutionStatusRequest{ExecutionTrackingId: trackingID}))
	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	logs, err := s.client.GetLogs(context.Background(), asBob(&apiv1.GetLogsRequest{}))
	require.NoError(t, err)
	assert.Empty(t, logs.Msg.Logs)

	actionLogs, err := s.client.GetActionLogs(context.Background(), asBob(&apiv1.GetActionLogsRequest{ActionId: "secret"}))
	require.NoError(t, err)
	assert.Empty(t, actionLogs.Msg.Logs)
}

func TestLogsUseCurrentActionAclsAfterReload(t *testing.T) {
	s := newReloadAuthServer(t, logAclConfig)
	trackingID := startAsBob(t, s, "secret")
	waitForLogFinished(t, s.ex, trackingID)

	s.reload(t, strings.Replace(logAclConfig, "    shell: echo SECRET-LOG-OUTPUT\n    acls: [users]\n", "    shell: echo SECRET-LOG-OUTPUT\n    acls: []\n", 1))

	requireLogsHiddenFromBob(t, s, trackingID)
}

func TestLogsOfRemovedActionAreHidden(t *testing.T) {
	s := newReloadAuthServer(t, logAclConfig)
	trackingID := startAsBob(t, s, "secret")
	waitForLogFinished(t, s.ex, trackingID)

	s.reload(t, strings.Replace(logAclConfig, "  - title: Secret\n    id: secret\n    shell: echo SECRET-LOG-OUTPUT\n    acls: [users]\n", "", 1))
	require.Nil(t, s.ex.FindBindingByID("secret"))

	requireLogsHiddenFromBob(t, s, trackingID)
}

func TestKillUsesCurrentActionAclsAfterReload(t *testing.T) {
	s := newReloadAuthServer(t, logAclConfig)
	trackingID := startAsBob(t, s, "long")
	t.Cleanup(func() {
		if entry, ok := s.ex.GetLog(trackingID); ok {
			_ = s.ex.Kill(entry)
		}
	})

	require.Eventually(t, func() bool {
		entry, ok := s.ex.GetLog(trackingID)
		return ok && entry.Process != nil
	}, 2*time.Second, 10*time.Millisecond)

	s.reload(t, strings.Replace(logAclConfig, "    timeout: 10\n    acls: [users]\n", "    timeout: 10\n    acls: []\n", 1))

	resp, err := s.client.KillAction(context.Background(), asBob(&apiv1.KillActionRequest{ExecutionTrackingId: trackingID}))
	if err == nil {
		assert.False(t, resp.Msg.Killed)
	}

	entry, ok := s.ex.GetLog(trackingID)
	require.True(t, ok)
	assert.False(t, entry.ExecutionFinished, "the run must not have been killed")
}

// loadSavedSecretLog loads a saved log of the "secret" action, as an earlier
// run would have written it.
func loadSavedSecretLog(t *testing.T, s *reloadAuthServer, trackingID string) {
	t.Helper()

	action := &config.Action{ID: "secret", Title: "Secret", Shell: "echo SECRET-LOG-OUTPUT"}
	entry := &executor.InternalLogEntry{
		Binding:             &executor.ActionBinding{ID: "secret", Action: action},
		ExecutionTrackingID: trackingID,
		ActionTitle:         "Secret",
		ActionConfigTitle:   "Secret",
		Output:              "SECRET-LOG-OUTPUT",
		DatetimeStarted:     time.Now(),
		DatetimeFinished:    time.Now(),
		ExecutionStarted:    true,
		ExecutionFinished:   true,
	}

	data, err := yamlv3.Marshal(entry)
	require.NoError(t, err)

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Secret."+trackingID+".yaml"), data, 0o600))
	s.cfg.SaveLogs.ResultsDirectory = dir
	s.ex.LoadLogsFromDisk()
}

// A saved log loaded while its action is not in the config is shown again,
// by the action's current ACLs, once a reload brings the action back.
func TestSavedLogOfAbsentActionIsShownWhenTheActionReturns(t *testing.T) {
	withoutSecret := strings.Replace(logAclConfig, "  - title: Secret\n    id: secret\n    shell: echo SECRET-LOG-OUTPUT\n    acls: [users]\n", "", 1)
	s := newReloadAuthServer(t, withoutSecret)
	loadSavedSecretLog(t, s, "saved-secret")
	requireLogsHiddenFromBob(t, s, "saved-secret")

	s.reload(t, logAclConfig)

	status, err := s.client.ExecutionStatus(context.Background(), asBob(&apiv1.ExecutionStatusRequest{ExecutionTrackingId: "saved-secret"}))
	require.NoError(t, err)
	assert.Equal(t, "SECRET-LOG-OUTPUT", status.Msg.LogEntry.Output)

	logs, err := s.client.GetLogs(context.Background(), asBob(&apiv1.GetLogsRequest{}))
	require.NoError(t, err)
	assert.Len(t, logs.Msg.Logs, 1)

	actionLogs, err := s.client.GetActionLogs(context.Background(), asBob(&apiv1.GetActionLogsRequest{ActionId: "secret"}))
	require.NoError(t, err)
	assert.Len(t, actionLogs.Msg.Logs, 1)
}
