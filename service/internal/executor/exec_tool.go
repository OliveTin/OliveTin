package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"regexp"

	"github.com/OliveTin/OliveTin/internal/tpl"
)

const execToolPrefix = "olivetin-"

// The name becomes part of a program name that is looked up in PATH, so it
// must not be able to name a path.
var validExecToolNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_\-]*$`)

type execToolPayload struct {
	Config     map[string]any    `json:"config"`
	Arguments  map[string]string `json:"arguments"`
	TrackingID string            `json:"tracking_id"`
	Timeout    int               `json:"timeout"`
}

func hasExecTool(req *ExecutionRequest) bool {
	return req.Binding.Action.ExecTool != nil
}

func execToolProgram(name string) (string, error) {
	if !validExecToolNamePattern.MatchString(name) {
		return "", fmt.Errorf("invalid exec tool name %q", name)
	}

	program := execToolPrefix + name
	if _, err := exec.LookPath(program); err != nil {
		return "", fmt.Errorf("exec tool %s not found in PATH", program)
	}

	return program, nil
}

func handleExecToolBranch(req *ExecutionRequest) bool {
	payload, err := buildExecToolPayload(req)
	if err != nil {
		return fail(req, err)
	}

	req.useExecTool = true
	req.execToolPayload = payload
	return true
}

func buildExecToolPayload(req *ExecutionRequest) ([]byte, error) {
	tool := req.Binding.Action.ExecTool

	if _, err := execToolProgram(tool.Name); err != nil {
		return nil, err
	}

	if err := validateArguments(req.Arguments, req.Binding.Action); err != nil {
		return nil, err
	}

	toolConfig, err := tpl.ApplyTemplatesToExecToolConfig(tool.Config, req.Binding.Entity, req.Arguments)
	if err != nil {
		return nil, err
	}

	return json.Marshal(execToolPayload{
		Config:     toolConfig,
		Arguments:  req.Arguments,
		Timeout:    req.Binding.Action.Timeout,
		TrackingID: req.TrackingID,
	})
}

func wrapCommandExecTool(ctx context.Context, name string) *exec.Cmd {
	return wrapCommandDirect(ctx, []string{execToolPrefix + name, "exec"})
}

func prepareExecToolCommand(cmd *exec.Cmd, streamer *OutputStreamer, req *ExecutionRequest) {
	cmd.Stdin = bytes.NewReader(req.execToolPayload)
	cmd.Stdout = &metadataStreamFilter{w: streamer, req: req}
	cmd.Env = append(cmd.Env,
		"OLIVETIN_TRACKING_ID="+req.TrackingID,
		"OLIVETIN_ACTION_TITLE="+req.logEntry.ActionTitle,
		fmt.Sprintf("OLIVETIN_TIMEOUT=%d", req.Binding.Action.Timeout),
	)
}

func flushExecToolOutput(cmd *exec.Cmd) {
	if filter, ok := cmd.Stdout.(*metadataStreamFilter); ok {
		filter.flush()
	}
}

const metadataMaxFirstLineLen = 64 * 1024

var metadataPrefix = []byte("OLIVETIN_METADATA ")

// metadataStreamFilter takes the metadata line that an exec tool may print
// first out of its stdout, and passes everything else on.
type metadataStreamFilter struct {
	w    io.Writer
	req  *ExecutionRequest
	buf  []byte
	done bool
}

func (m *metadataStreamFilter) Write(p []byte) (int, error) {
	if m.done {
		return m.w.Write(p)
	}

	m.buf = append(m.buf, p...)

	if bytes.IndexByte(m.buf, '\n') >= 0 || len(m.buf) > metadataMaxFirstLineLen {
		m.flush()
	}

	return len(p), nil
}

// flush is also called when the tool exits, so that output with no newline is
// not lost.
func (m *metadataStreamFilter) flush() {
	if m.done {
		return
	}

	m.done = true
	rest := m.takeMetadata(m.buf)
	m.buf = nil

	if len(rest) > 0 {
		_, _ = m.w.Write(rest)
	}
}

func (m *metadataStreamFilter) takeMetadata(output []byte) []byte {
	line, rest, _ := bytes.Cut(output, []byte{'\n'})

	metadata, found := bytes.CutPrefix(line, metadataPrefix)
	if !found {
		return output
	}

	var attrs map[string]string
	if err := json.Unmarshal(metadata, &attrs); err != nil {
		return output
	}

	m.req.mutateLogEntry(func(entry *InternalLogEntry) {
		if entry.Attributes == nil {
			entry.Attributes = make(map[string]string)
		}
		maps.Copy(entry.Attributes, attrs)
		// The tool's output must not choose which helper is run to kill it.
		entry.Attributes["helper"] = m.req.Binding.Action.ExecTool.Name
	})

	return rest
}

func (req *ExecutionRequest) attributes() map[string]string {
	var attrs map[string]string
	req.mutateLogEntry(func(entry *InternalLogEntry) {
		attrs = maps.Clone(entry.Attributes)
	})
	return attrs
}
