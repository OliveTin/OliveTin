package executor

import (
	"fmt"
	"slices"
	"sync"

	authpublic "github.com/OliveTin/OliveTin/internal/auth/authpublic"
	config "github.com/OliveTin/OliveTin/internal/config"
	log "github.com/sirupsen/logrus"
)

type groupLimit struct {
	name          string
	maxConcurrent int
	queueSize     int
}

type queuedExecution struct {
	req *ExecutionRequest
	wg  *sync.WaitGroup

	// removed is set when the action was removed from the config while the
	// request was queued. Only read or written under groupQueueMu, or by
	// runDequeuedExecution once the request has left the queue.
	removed bool
}

func actionGroupLimits(req *ExecutionRequest) []groupLimit {
	if !hasActionGroupContext(req) {
		return nil
	}

	limits := make([]groupLimit, 0, len(req.Binding.Action.Groups))

	for _, groupName := range req.Binding.Action.Groups {
		if limit, ok := groupLimitFromConfig(req.Cfg, groupName); ok {
			limits = append(limits, limit)
		}
	}

	return limits
}

func hasActionGroupContext(req *ExecutionRequest) bool {
	return req != nil && req.Binding != nil && req.Binding.Action != nil && req.Cfg != nil
}

func groupLimitFromConfig(cfg *config.Config, groupName string) (groupLimit, bool) {
	group, found := cfg.ActionGroups[groupName]
	if !found || group == nil || group.MaxConcurrent < 1 {
		return groupLimit{}, false
	}

	return groupLimit{
		name:          groupName,
		maxConcurrent: group.MaxConcurrent,
		queueSize:     group.QueueSize,
	}, true
}

func actionNeedsGroupLimit(req *ExecutionRequest) bool {
	return len(actionGroupLimits(req)) > 0
}

func actionInGroup(action *config.Action, groupName string) bool {
	if action == nil {
		return false
	}

	return slices.Contains(action.Groups, groupName)
}

func (e *Executor) countActiveInGroup(groupName string) int {
	e.logmutex.RLock()
	defer e.logmutex.RUnlock()

	return e.countActiveInGroupLocked(groupName)
}

func (e *Executor) countActiveInGroupLocked(groupName string) int {
	count := 0

	for _, logEntry := range e.logs {
		if logEntryIsActiveInGroup(logEntry, groupName) {
			count++
		}
	}

	return count
}

func (e *Executor) countQueuedInGroupLocked(groupName string) int {
	count := 0

	for _, logEntry := range e.logs {
		if queuedLogEntryInGroup(logEntry, groupName) {
			count++
		}
	}

	return count
}

func queuedLogEntryInGroup(logEntry *InternalLogEntry, groupName string) bool {
	if !logEntryIsBound(logEntry) {
		return false
	}

	if !logEntry.Queued || logEntry.ExecutionFinished {
		return false
	}

	return actionInGroup(logEntry.Binding.Action, groupName)
}

func logEntryIsBound(logEntry *InternalLogEntry) bool {
	return logEntry != nil && logEntry.Binding != nil && logEntry.Binding.Action != nil
}

func groupIsAtActiveCapacity(activeCount int, limit groupLimit) bool {
	return activeCount >= (limit.maxConcurrent + 1)
}

func (e *Executor) fullGroupWithQueueExceededLocked(req *ExecutionRequest) string {
	for _, limit := range actionGroupLimits(req) {
		if !groupIsAtActiveCapacity(e.countActiveInGroupLocked(limit.name), limit) {
			continue
		}

		if e.countQueuedInGroupLocked(limit.name) >= limit.queueSize {
			return limit.name
		}
	}

	return ""
}

func (e *Executor) blockRequestForGroupQueue(req *ExecutionRequest, groupName string) {
	log.WithFields(log.Fields{
		"actionTitle": req.logEntry.ActionTitle,
		"groupName":   groupName,
	}).Warnf("Blocked from executing due to action group queue limit")

	req.mutateLogEntry(func(entry *InternalLogEntry) {
		entry.Output = fmt.Sprintf("Blocked from executing due to action group %q queue limit", groupName)
		entry.Blocked = true
	})
}

func logEntryIsActiveInGroup(logEntry *InternalLogEntry, groupName string) bool {
	if inactiveLogEntry(logEntry) {
		return false
	}

	return actionInGroup(logEntry.Binding.Action, groupName)
}

func inactiveLogEntry(logEntry *InternalLogEntry) bool {
	if logEntry == nil {
		return true
	}

	return logEntryIsInactive(logEntry)
}

func logEntryIsInactive(logEntry *InternalLogEntry) bool {
	if logEntry.ExecutionFinished || logEntry.Queued {
		return true
	}

	return logEntry.Binding == nil || logEntry.Binding.Action == nil
}

func (e *Executor) groupsHaveCapacityForActive(req *ExecutionRequest) bool {
	for _, limit := range actionGroupLimits(req) {
		if e.countActiveInGroup(limit.name) >= (limit.maxConcurrent + 1) {
			return false
		}
	}

	return true
}

// groupBlockingQueued returns the first of the request's groups that has no
// room for it to leave the queue, or "" when they all have room. The request
// is not active while it is queued, so a group is full at maxConcurrent.
func (e *Executor) groupBlockingQueued(req *ExecutionRequest) string {
	for _, limit := range actionGroupLimits(req) {
		if e.countActiveInGroup(limit.name) >= limit.maxConcurrent {
			return limit.name
		}
	}

	return ""
}

func firstFullGroupNameLocked(e *Executor, req *ExecutionRequest) string {
	for _, limit := range actionGroupLimits(req) {
		if e.countActiveInGroupLocked(limit.name) >= (limit.maxConcurrent + 1) {
			return limit.name
		}
	}

	return ""
}

func (e *Executor) queueRequest(req *ExecutionRequest, wg *sync.WaitGroup) bool {
	e.groupQueueMu.Lock()

	e.logmutex.RLock()
	groupName := e.fullGroupWithQueueExceededLocked(req)
	e.logmutex.RUnlock()

	if groupName != "" {
		e.groupQueueMu.Unlock()
		e.blockRequestForGroupQueue(req, groupName)
		return true
	}

	var waitingForGroup string

	req.mutateLogEntry(func(entry *InternalLogEntry) {
		waitingForGroup = firstFullGroupNameLocked(e, req)
		entry.Queued = true
		setQueuedForGroup(entry, waitingForGroup)
	})

	e.groupQueue = append(e.groupQueue, &queuedExecution{req: req, wg: wg})
	e.groupQueueMu.Unlock()

	e.drainGroupQueue()

	log.WithFields(log.Fields{
		"actionTitle": req.logEntry.ActionTitle,
		"groupName":   waitingForGroup,
	}).Infof("Action queued due to action group concurrency limit")

	return false
}

func (e *Executor) drainGroupQueue() {
	e.groupQueueMu.Lock()
	next := e.takeAdmittedLocked()
	e.groupQueueMu.Unlock()

	if next != nil {
		go e.runDequeuedExecution(next)
	}
}

// takeAdmittedLocked removes the first queued request from the queue when its
// groups have room, and returns it. The request is first moved to its action
// as it is configured now, so the groups checked are the ones the action is in
// now, not when it was queued. A request whose action has been removed is
// taken at once, to be blocked.
func (e *Executor) takeAdmittedLocked() *queuedExecution {
	if len(e.groupQueue) == 0 {
		return nil
	}

	next := e.groupQueue[0]
	next.removed = !e.refreshQueuedBinding(next.req)

	if !next.removed && !e.admitQueued(next.req) {
		return nil
	}

	e.groupQueue = e.groupQueue[1:]

	next.req.mutateLogEntry(func(entry *InternalLogEntry) {
		entry.Queued = false
		entry.QueuedForGroup = ""
	})

	return next
}

// admitQueued reports whether the request's groups have room for it. When
// they do not, the request is shown as waiting for the group that is full now,
// which can differ from the group it was queued for once a reload has moved
// its action to other groups.
func (e *Executor) admitQueued(req *ExecutionRequest) bool {
	groupName := e.groupBlockingQueued(req)
	if groupName == "" {
		return true
	}

	req.mutateLogEntry(func(entry *InternalLogEntry) {
		setQueuedForGroup(entry, groupName)
	})

	return false
}

func setQueuedForGroup(entry *InternalLogEntry, groupName string) {
	entry.QueuedForGroup = groupName
	entry.Output = fmt.Sprintf("Queued waiting for action group %q", groupName)
}

func (e *Executor) runDequeuedExecution(queued *queuedExecution) {
	req := queued.req

	req.skipRequestRegistration = true

	if queued.removed {
		blockQueuedRequestForRemovedAction(req)
	} else {
		req.AuthenticatedUser = userWithCurrentAcls(req.Cfg, req.AuthenticatedUser)
		e.runExecutionSteps(req)
	}

	e.finishExecChain(req)
	queued.wg.Done()
}

// The config can be reloaded while a request waits in the queue. The request
// still holds the action and the user's ACLs as they were when it was queued,
// so before it is admitted it is moved to the action as it is configured now,
// and before it runs the user's ACLs are rebuilt from the current config. It
// returns false when the action has since been removed.
func (e *Executor) refreshQueuedBinding(req *ExecutionRequest) bool {
	binding := e.currentBindingByID(req.Binding.ID)
	if binding == nil {
		return false
	}

	req.Binding = binding
	req.mutateLogEntry(func(entry *InternalLogEntry) {
		entry.Binding = binding
	})

	return true
}

func blockQueuedRequestForRemovedAction(req *ExecutionRequest) {
	const msg = "Blocked from executing because the action was removed from the configuration while queued"

	req.mutateLogEntry(func(entry *InternalLogEntry) {
		entry.Output = msg
		entry.Blocked = true
	})

	log.WithFields(log.Fields{
		"actionTitle": req.logEntry.ActionTitle,
		"bindingId":   req.Binding.ID,
	}).Warn(msg)
}

func userWithCurrentAcls(cfg *config.Config, user *authpublic.AuthenticatedUser) *authpublic.AuthenticatedUser {
	refreshed := *user
	refreshed.Acls = nil
	refreshed.BuildUserAcls(cfg)

	return &refreshed
}
