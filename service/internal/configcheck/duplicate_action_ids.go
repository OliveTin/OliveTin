package configcheck

import (
	"fmt"

	"github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/configissues"
)

// collectDuplicateActionIDIssues reports each id that more than one action
// has. The executor does not bind any of those actions (see
// Executor.RebuildActionMap), so they cannot be run until the ids are unique.
// The message names only the id, not the other actions' titles, because it is
// shown to users who may view the first action but not the others.
// It is collected on every rebuild, so the issue goes away once the config is
// fixed and reloaded.
func collectDuplicateActionIDIssues(cfg *config.Config) []configissues.Issue {
	out := make([]configissues.Issue, 0)

	for _, duplicate := range cfg.DuplicateActionIDs() {
		out = append(out, duplicateActionIDIssue(duplicate))
	}

	return out
}

func duplicateActionIDIssue(duplicate config.DuplicateActionID) configissues.Issue {
	first := duplicate.Actions[0]

	return actionIssue(first, configissues.SeverityError, configissues.CodeActionIDDuplicate,
		fmt.Sprintf("Action ID %q is used by %d actions. All of them are disabled until each action has its own id",
			duplicate.ID, len(duplicate.Actions)), duplicate.ID, "")
}
