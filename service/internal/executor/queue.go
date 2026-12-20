package executor

import (
	authpublic "github.com/OliveTin/OliveTin/internal/auth/authpublic"
	config "github.com/OliveTin/OliveTin/internal/config"
)

func isActiveQueueEntry(entry *InternalLogEntry) bool {
	return entry != nil && !entry.ExecutionFinished
}

func (e *Executor) isQueueEntryVisible(cfg *config.Config, user *authpublic.AuthenticatedUser, entry *InternalLogEntry) bool {
	return isActiveQueueEntry(entry) && e.IsLogEntryAllowed(cfg, user, entry)
}

// GetActiveExecutionsACL returns copies of unfinished executions the user may view in the queue.
// The executor keeps writing to running entries, so callers must not share them.
func (e *Executor) GetActiveExecutionsACL(cfg *config.Config, user *authpublic.AuthenticatedUser) []*InternalLogEntry {
	e.logmutex.RLock()
	defer e.logmutex.RUnlock()

	active := make([]*InternalLogEntry, 0)

	for _, trackingID := range e.logsTrackingIdsByDate {
		entry := e.logs[trackingID]
		if e.isQueueEntryVisible(cfg, user, entry) {
			active = append(active, cloneInternalLogEntry(entry))
		}
	}

	return active
}
