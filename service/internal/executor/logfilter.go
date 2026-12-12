package executor

import (
	"context"
	"fmt"

	"github.com/OliveTin/OliveTin/internal/logfilter"
	"github.com/expr-lang/expr/vm"
)

func filterRecordFromEntry(entry *InternalLogEntry) logfilter.Record {
	return logfilter.Record{
		Status:   logfilter.StatusLabel(entry.ExecutionFinished, entry.Blocked, entry.TimedOut, entry.Queued),
		Action:   entry.ActionTitle,
		User:     entry.Username,
		Tags:     entry.Tags,
		Blocked:  entry.Blocked,
		TimedOut: entry.TimedOut,
		Running:  !entry.ExecutionFinished,
		ExitCode: entry.ExitCode,
		Output:   entry.Output,
	}
}

func applyLogFilter(ctx context.Context, entries []*InternalLogEntry, program *vm.Program) ([]*InternalLogEntry, error) {
	if program == nil {
		return entries, nil
	}
	return filterEntries(logfilter.NewEvaluator(ctx, program), entries)
}

func filterEntries(evaluator *logfilter.Evaluator, entries []*InternalLogEntry) ([]*InternalLogEntry, error) {
	filtered := make([]*InternalLogEntry, 0, len(entries))
	for _, entry := range entries {
		var err error
		filtered, err = appendMatchingEntry(filtered, entry, evaluator)
		if err != nil {
			return nil, err
		}
	}
	return filtered, nil
}

func appendMatchingEntry(filtered []*InternalLogEntry, entry *InternalLogEntry, evaluator *logfilter.Evaluator) ([]*InternalLogEntry, error) {
	if entry == nil {
		return nil, fmt.Errorf("log entry is nil")
	}
	matched, err := entryMatchesFilter(entry, evaluator)
	if err != nil {
		return nil, err
	}
	if matched {
		filtered = append(filtered, entry)
	}
	return filtered, nil
}

func entryMatchesFilter(entry *InternalLogEntry, evaluator *logfilter.Evaluator) (bool, error) {
	matched, err := evaluator.Match(filterRecordFromEntry(entry))
	if err != nil {
		return false, fmt.Errorf("filter evaluation failed: %w", err)
	}
	return matched, nil
}
