package config

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestIncludeWatcher(t *testing.T) (*IncludeDirWatcher, *atomic.Int32) {
	t.Helper()

	var changes atomic.Int32
	watcher := NewIncludeDirWatcher(func() {
		changes.Add(1)
	})
	watcher.delay = 50 * time.Millisecond
	t.Cleanup(watcher.Stop)
	require.NoError(t, watcher.Watch(t.TempDir()))

	return watcher, &changes
}

func scheduleTestChange(watcher *IncludeDirWatcher) uint64 {
	watcher.mu.Lock()
	defer watcher.mu.Unlock()

	watcher.scheduleChangeLocked()
	return watcher.generation
}

// A timer can fire while a new change is being scheduled, and then wait for
// the lock. When it gets the lock it must see that it was superseded.
func TestSupersededIncludeChangeTimerDoesNotCallOnChange(t *testing.T) {
	watcher, changes := newTestIncludeWatcher(t)

	superseded := scheduleTestChange(watcher)
	scheduleTestChange(watcher)
	watcher.fireChange(superseded)

	assert.Eventually(t, func() bool { return changes.Load() == 1 }, time.Second, 10*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	assert.Equal(t, int32(1), changes.Load(), "a burst of changes must call onChange once")
}

func TestIncludeChangeTimerDoesNotCallOnChangeAfterTheWatchStops(t *testing.T) {
	watcher, changes := newTestIncludeWatcher(t)

	scheduled := scheduleTestChange(watcher)
	watcher.Stop()
	watcher.fireChange(scheduled)

	time.Sleep(200 * time.Millisecond)
	assert.Equal(t, int32(0), changes.Load())
}
