package executor

import (
	"context"
	"testing"

	"github.com/OliveTin/OliveTin/internal/logfilter"
	"github.com/stretchr/testify/require"
)

func TestFilterEntriesRejectsNilEntry(t *testing.T) {
	program, err := logfilter.Compile(`Status == Completed`)
	require.NoError(t, err)

	_, err = filterEntries(logfilter.NewEvaluator(t.Context(), program), []*InternalLogEntry{nil})
	require.Error(t, err)
	require.Contains(t, err.Error(), "log entry is nil")
}

func TestApplyLogFilterStopsWhenContextIsCancelled(t *testing.T) {
	program, err := logfilter.Compile(`backup`)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	entries := []*InternalLogEntry{{ActionTitle: "backup", ExecutionFinished: true}}
	_, err = applyLogFilter(ctx, entries, program)
	require.ErrorIs(t, err, context.Canceled)
}
