package executor

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OliveTin/OliveTin/internal/auth"
	config "github.com/OliveTin/OliveTin/internal/config"
)

// queuedEntryRecorder keeps the entry it is given when one action is queued, so
// the test can read it again after the queue has started that action.
type queuedEntryRecorder struct {
	actionTitle string
	received    chan struct{}
	once        sync.Once
	entry       *InternalLogEntry
}

func (r *queuedEntryRecorder) OnExecutionStarted(entry *InternalLogEntry) {
	if entry.ActionTitle != r.actionTitle || !entry.Queued {
		return
	}

	r.once.Do(func() {
		r.entry = entry
		close(r.received)
	})
}

func (r *queuedEntryRecorder) OnExecutionFinished(_ *InternalLogEntry) {}

func (r *queuedEntryRecorder) OnOutputChunk(_ []byte, _ string) {}

func (r *queuedEntryRecorder) OnActionMapRebuilt() {}

func TestStartedListenersReceiveEntryThatIsNotChangedByTheQueue(t *testing.T) {
	t.Parallel()

	releaseFile := filepath.Join(t.TempDir(), "release")

	holdAction := &config.Action{
		Title:  "Hold listener group",
		Shell:  "until [ -f '" + releaseFile + "' ]; do sleep 0.02; done",
		Groups: []string{"listeners"},
	}
	queuedAction := &config.Action{
		Title:  "Queued listener job",
		Shell:  "echo queued",
		Groups: []string{"listeners"},
	}

	e, cfg := testGroupExecutor(
		[]*config.Action{holdAction, queuedAction},
		map[string]*config.ActionGroup{
			"listeners": {MaxConcurrent: 1},
		},
	)

	recorder := &queuedEntryRecorder{actionTitle: queuedAction.Title, received: make(chan struct{})}
	e.AddListener(recorder)

	wgHold, trackingHold := e.ExecRequest(&ExecutionRequest{
		Binding:           e.FindBindingWithNoEntity(holdAction),
		Cfg:               cfg,
		AuthenticatedUser: auth.UserFromSystem(cfg, "testuser"),
	})

	waitUntilExecutionStarted(t, e, trackingHold)

	wgQueued, trackingQueued := e.ExecRequest(&ExecutionRequest{
		Binding:           e.FindBindingWithNoEntity(queuedAction),
		Cfg:               cfg,
		AuthenticatedUser: auth.UserFromSystem(cfg, "testuser"),
	})

	select {
	case <-recorder.received:
	case <-time.After(2 * time.Second):
		require.FailNow(t, "the queued action was never notified to listeners")
	}

	require.NoError(t, os.WriteFile(releaseFile, nil, 0o600))

	wgHold.Wait()
	wgQueued.Wait()

	snapshot, ok := e.SnapshotLog(trackingQueued)
	require.True(t, ok)
	require.False(t, snapshot.Queued, "the queued action should have left the queue")

	assert.True(t, recorder.entry.Queued, "the entry given to listeners when queued should still say queued")
}
