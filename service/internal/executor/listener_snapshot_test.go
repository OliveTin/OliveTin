package executor

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/auth"
)

// slowStartedListener reads the entry it is given after the queue has had time
// to start the queued execution, which is when the executor updates that
// execution's log entry from another goroutine.
type slowStartedListener struct {
	mu          sync.Mutex
	queuedSeen  []bool
	readerDelay time.Duration
}

func (l *slowStartedListener) OnExecutionStarted(entry *InternalLogEntry) {
	time.Sleep(l.readerDelay)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.queuedSeen = append(l.queuedSeen, entry.Queued)
}

func (l *slowStartedListener) OnExecutionFinished(_ *InternalLogEntry) {}

func (l *slowStartedListener) OnOutputChunk(_ []byte, _ string) {}

func (l *slowStartedListener) OnActionMapRebuilt() {}

func TestStartedListenersReceiveEntryThatIsNotChangedByTheQueue(t *testing.T) {
	t.Parallel()

	holdAction := &config.Action{
		Title:  "Hold listener group",
		Shell:  "sleep 0.2",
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

	listener := &slowStartedListener{readerDelay: 600 * time.Millisecond}
	e.AddListener(listener)

	wgHold, trackingHold := e.ExecRequest(&ExecutionRequest{
		Binding:           e.FindBindingWithNoEntity(holdAction),
		Cfg:               cfg,
		AuthenticatedUser: auth.UserFromSystem(cfg, "testuser"),
	})

	waitUntilExecutionStarted(t, e, trackingHold)

	wgQueued, _ := e.ExecRequest(&ExecutionRequest{
		Binding:           e.FindBindingWithNoEntity(queuedAction),
		Cfg:               cfg,
		AuthenticatedUser: auth.UserFromSystem(cfg, "testuser"),
	})

	wgHold.Wait()
	wgQueued.Wait()

	listener.mu.Lock()
	defer listener.mu.Unlock()

	assert.Contains(t, listener.queuedSeen, true, "the queued notification should still say queued when the listener reads it")
}
