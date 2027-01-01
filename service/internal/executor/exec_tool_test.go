//go:build !windows

package executor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	authpublic "github.com/OliveTin/OliveTin/internal/auth/authpublic"
	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installExecTool puts a fake exec tool called olivetin-fake in PATH, and
// returns the directory it is in.
func installExecTool(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, execToolPrefix+"fake")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\ncd "+dir+"\n"+script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func newExecToolRequest(action *config.Action, args map[string]string, tags ...string) (*Executor, *ExecutionRequest) {
	cfg := config.DefaultConfig()
	e := DefaultExecutor(cfg)
	cfg.Actions = append(cfg.Actions, action)
	cfg.Sanitize()
	e.RebuildActionMap()

	return e, &ExecutionRequest{
		AuthenticatedUser: &authpublic.AuthenticatedUser{Username: "u"},
		Cfg:               cfg,
		Arguments:         args,
		Tags:              tags,
		Binding:           e.FindBindingWithNoEntity(action),
	}
}

func runExecTool(action *config.Action, args map[string]string, tags ...string) *InternalLogEntry {
	e, req := newExecToolRequest(action, args, tags...)
	wg, _ := e.ExecRequest(req)
	wg.Wait()
	return req.LogEntry()
}

func testExecToolAction(toolConfig map[string]any) *config.Action {
	return &config.Action{
		Title:     "tool",
		ExecTool:  &config.ExecToolConfig{Name: "fake", Config: toolConfig},
		Arguments: []config.ActionArgument{{Name: "target", Type: "raw_string_multiline"}},
	}
}

func readExecToolPayload(t *testing.T, path string) execToolPayload {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	var payload execToolPayload
	require.NoError(t, json.Unmarshal(data, &payload))
	return payload
}

// Webhook runs are included because values reach the tool as JSON, so nothing
// that they contain can become a command or change the config around them.
func TestExecToolGetsValuesAsDataOnStdin(t *testing.T) {
	hostile := `"}, "image": "evil"; $(touch pwned) {{ .Arguments.target }}`

	for _, tag := range []string{"", "webhook"} {
		dir := installExecTool(t, `echo "$1" > args; cat > payload; echo "$OLIVETIN_ACTION_TITLE"`)
		action := testExecToolAction(map[string]any{
			"image":   "busybox",
			"command": []any{"ping", "{{ target }}"},
			"limits":  map[string]any{"cpu": 2},
		})

		entry := runExecTool(action, map[string]string{"target": hostile}, tag)
		assert.Equal(t, "tool\n", entry.Output)
		assert.Equal(t, int32(0), entry.ExitCode)

		payload := readExecToolPayload(t, filepath.Join(dir, "payload"))
		assert.Equal(t, map[string]any{
			"image":   "busybox",
			"command": []any{"ping", hostile},
			"limits":  map[string]any{"cpu": float64(2)},
		}, payload.Config)
		assert.Equal(t, hostile, payload.Arguments["target"])
		assert.Equal(t, entry.ExecutionTrackingID, payload.TrackingID)
		assert.Equal(t, 3, payload.Timeout)
		assert.NoFileExists(t, filepath.Join(dir, "pwned"))
	}
}

func TestExecToolChecksArgumentTypes(t *testing.T) {
	dir := installExecTool(t, "touch ran")
	action := testExecToolAction(map[string]any{"image": "busybox"})
	action.Arguments[0].Type = "int"

	entry := runExecTool(action, map[string]string{"target": "not a number"})

	assert.NotEqual(t, int32(0), entry.ExitCode)
	assert.NoFileExists(t, filepath.Join(dir, "ran"))
}

func TestExecToolThatCannotRunFails(t *testing.T) {
	tests := map[string]string{
		"missing":    "not found in PATH",
		"../fake":    "invalid exec tool name",
		"fake extra": "invalid exec tool name",
	}

	for name, message := range tests {
		action := testExecToolAction(map[string]any{})
		action.ExecTool.Name = name

		entry := runExecTool(action, nil)
		assert.Contains(t, entry.Output, message, name)
		assert.NotEqual(t, int32(0), entry.ExitCode, name)
		assert.True(t, entry.ExecutionFinished, name)
	}
}

func TestExecToolMetadataIsTakenOutOfOutput(t *testing.T) {
	tests := []struct {
		attributes map[string]string
		name       string
		script     string
		output     string
	}{
		{name: "metadata then output", script: `echo 'OLIVETIN_METADATA {"kill_id":"1"}'; echo hi`, output: "hi\n", attributes: map[string]string{"kill_id": "1", "helper": "fake"}},
		{name: "metadata with no newline", script: `printf 'OLIVETIN_METADATA {"kill_id":"1"}'`, output: "", attributes: map[string]string{"kill_id": "1", "helper": "fake"}},
		{name: "another helper is ignored", script: `echo 'OLIVETIN_METADATA {"kill_id":"1","helper":"other"}'`, output: "", attributes: map[string]string{"kill_id": "1", "helper": "fake"}},
		{name: "no metadata", script: `echo one; echo two`, output: "one\ntwo\n"},
		{name: "output with no newline is kept", script: `printf hi`, output: "hi"},
		{name: "invalid metadata is shown", script: `echo 'OLIVETIN_METADATA nope'`, output: "OLIVETIN_METADATA nope\n"},
		{name: "only the first line counts", script: `echo one; echo 'OLIVETIN_METADATA {"kill_id":"1"}'`, output: "one\nOLIVETIN_METADATA {\"kill_id\":\"1\"}\n"},
		{name: "long first line", script: `head -c 100000 /dev/zero | tr '\0' a`, output: strings.Repeat("a", 100000)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installExecTool(t, tt.script)
			entry := runExecTool(testExecToolAction(map[string]any{}), nil)
			assert.Equal(t, tt.output, entry.Output)
			assert.Equal(t, tt.attributes, entry.Attributes)
		})
	}
}

const killableExecTool = `
if [ "$1" = kill ]; then echo "$2" > killed; exit; fi
echo 'OLIVETIN_METADATA {"kill_id":"job-7"}'
exec sleep 20
`

func assertExecToolKilled(t *testing.T, dir string) {
	t.Helper()
	assert.EventuallyWithT(t, func(c *assert.CollectT) {
		killed, err := os.ReadFile(filepath.Join(dir, "killed"))
		assert.NoError(c, err)
		assert.Equal(c, "job-7\n", string(killed))
	}, 5*time.Second, 20*time.Millisecond)
}

func TestKillAsksTheExecToolToKill(t *testing.T) {
	dir := installExecTool(t, killableExecTool)
	action := testExecToolAction(map[string]any{})
	action.Timeout = 15
	e, req := newExecToolRequest(action, nil)
	wg, trackingID := e.ExecRequest(req)

	require.Eventually(t, func() bool {
		entry, ok := e.GetLog(trackingID)
		return ok && entry.Attributes["kill_id"] == "job-7"
	}, 5*time.Second, 20*time.Millisecond)

	entry, _ := e.GetLog(trackingID)
	require.NoError(t, e.Kill(entry))
	wg.Wait()

	assertExecToolKilled(t, dir)
	assert.False(t, req.LogEntry().TimedOut)
}

func TestTimeoutAsksTheExecToolToKill(t *testing.T) {
	dir := installExecTool(t, killableExecTool)

	entry := runExecTool(testExecToolAction(map[string]any{}), nil)

	assert.True(t, entry.TimedOut)
	assertExecToolKilled(t, dir)
}

func TestKillWithoutAProcessIsAnError(t *testing.T) {
	e := DefaultExecutor(config.DefaultConfig())
	require.Error(t, e.Kill(nil))
	require.Error(t, e.Kill(&InternalLogEntry{}))
}
