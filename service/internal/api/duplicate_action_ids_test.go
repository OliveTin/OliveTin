package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/OliveTin/OliveTin/gen/olivetin/api/v1"
	"github.com/OliveTin/OliveTin/internal/configissues"
)

const duplicateIDConfig = `
actions:
  - title: Restart web server
    id: restart
    shell: echo WEB
  - title: Restart database
    id: restart
    shell: echo DB
  - title: Unrelated
    id: unrelated
    shell: echo UNRELATED
`

const uniqueIDConfig = `
actions:
  - title: Restart web server
    id: restart_web
    shell: echo WEB
  - title: Restart database
    id: restart
    shell: echo DB
  - title: Unrelated
    id: unrelated
    shell: echo UNRELATED
`

func duplicateIDIssues(t *testing.T, s *reloadAuthServer) []*apiv1.ConfigIssue {
	t.Helper()

	res, err := s.client.GetDiagnostics(context.Background(), connect.NewRequest(&apiv1.GetDiagnosticsRequest{}))
	require.NoError(t, err)

	out := make([]*apiv1.ConfigIssue, 0)
	for _, issue := range res.Msg.ConfigIssues {
		if issue.Code == configissues.CodeActionIDDuplicate {
			out = append(out, issue)
		}
	}

	return out
}

func startAndWait(s *reloadAuthServer, id string) (*connect.Response[apiv1.StartActionAndWaitResponse], error) {
	return s.client.StartActionAndWait(context.Background(), connect.NewRequest(&apiv1.StartActionAndWaitRequest{ActionId: id}))
}

func TestDuplicateActionIDsAreReportedAndCannotStart(t *testing.T) {
	configissues.BeginConfigLoad()
	s := newReloadAuthServer(t, duplicateIDConfig)

	issues := duplicateIDIssues(t, s)
	require.Len(t, issues, 1)
	assert.Equal(t, configissues.SeverityError, issues[0].Severity)
	assert.Contains(t, issues[0].Message, `"restart"`)
	assert.Contains(t, issues[0].Message, "used by 2 actions")
	assert.NotContains(t, issues[0].Message, "Restart web server", "the issue is shown to users who may see only the first action")
	assert.NotContains(t, issues[0].Message, "Restart database", "the issue is shown to users who may see only the first action")

	_, err := s.client.StartAction(context.Background(), connect.NewRequest(&apiv1.StartActionRequest{BindingId: "restart"}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	_, err = startAndWait(s, "restart")
	require.Error(t, err)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	res, err := startAndWait(s, "unrelated")
	require.NoError(t, err)
	assert.Contains(t, res.Msg.LogEntry.Output, "UNRELATED")
}

func TestFixingDuplicateActionIDsAndReloadingRestoresTheActions(t *testing.T) {
	configissues.BeginConfigLoad()
	s := newReloadAuthServer(t, duplicateIDConfig)
	require.Len(t, duplicateIDIssues(t, s), 1)

	s.reload(t, uniqueIDConfig)

	assert.Empty(t, duplicateIDIssues(t, s))

	res, err := startAndWait(s, "restart")
	require.NoError(t, err)
	assert.Contains(t, res.Msg.LogEntry.Output, "DB")

	res, err = startAndWait(s, "restart_web")
	require.NoError(t, err)
	assert.Contains(t, res.Msg.LogEntry.Output, "WEB")

	s.reload(t, duplicateIDConfig)

	assert.Len(t, duplicateIDIssues(t, s), 1)
	_, err = startAndWait(s, "restart")
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestDuplicateActionIDInAnIncludedFileIsReported(t *testing.T) {
	configissues.BeginConfigLoad()

	dir := t.TempDir()
	includeDir := filepath.Join(dir, "config.d")
	require.NoError(t, os.Mkdir(includeDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(includeDir, "10-extra.yaml"), []byte(`
actions:
  - title: Included restart
    id: restart
    shell: echo INCLUDED
`), 0o600))

	configPath := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(`
include: config.d
actions:
  - title: Base restart
    id: restart
    shell: echo BASE
`), 0o600))

	s := newReloadAuthServerAt(t, configPath)

	issues := duplicateIDIssues(t, s)
	require.Len(t, issues, 1)
	assert.Contains(t, issues[0].Message, `"restart"`)
	assert.Contains(t, issues[0].Message, "used by 2 actions")

	_, err := startAndWait(s, "restart")
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestInlineDashboardActionWithATopLevelIDIsNotADuplicate(t *testing.T) {
	configissues.BeginConfigLoad()
	s := newReloadAuthServer(t, `
actions:
  - title: Restart
    id: restart
    shell: echo TOPLEVEL
dashboards:
  - title: Ops
    contents:
      - title: Restart
        inlineAction:
          id: restart
          shell: echo INLINE
`)

	assert.Empty(t, duplicateIDIssues(t, s))

	res, err := startAndWait(s, "restart")
	require.NoError(t, err)
	assert.Contains(t, res.Msg.LogEntry.Output, "TOPLEVEL")
}
