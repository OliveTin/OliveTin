package executor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	log "github.com/sirupsen/logrus"
)

const execToolKillTimeout = 30 * time.Second

var errNoProcess = errors.New("the execution has no running process")

// Kill stops a running execution: its local process, and whatever an exec tool
// said it had started elsewhere. The local process goes first, because the
// tool may take a while, and by then the process ID could have been reused.
func (e *Executor) Kill(entry *InternalLogEntry) error {
	if entry == nil || entry.Process == nil {
		return errNoProcess
	}

	err := killProcess(entry.Process)

	if toolErr := runExecToolKill(entry); toolErr != nil {
		log.WithFields(log.Fields{
			"trackingId": entry.ExecutionTrackingID,
			"error":      toolErr,
		}).Warnf("The exec tool could not kill what it started; it may still be running")
	}

	return err
}

func runExecToolKill(entry *InternalLogEntry) error {
	killID := entry.Attributes["kill_id"]
	if entry.ExecutionFinished || killID == "" {
		return nil
	}

	program, err := execToolProgram(entry.Attributes["helper"])
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), execToolKillTimeout)
	defer cancel()

	if output, err := exec.CommandContext(ctx, program, "kill", killID).CombinedOutput(); err != nil {
		return fmt.Errorf("%s kill failed: %w: %.500q", program, err, output)
	}

	return nil
}
