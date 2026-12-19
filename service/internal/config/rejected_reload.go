package config

import (
	"fmt"
	"sync"

	"github.com/OliveTin/OliveTin/internal/configissues"
	log "github.com/sirupsen/logrus"
)

// Loading a config clears the issues found while loading, and records the new
// config's. A rejected reload leaves the live config in use, so the Diagnostics
// page must go back to the live config's load issues, plus the reason the
// reload was rejected. Otherwise it would show problems of a config that is not
// in use, such as a setting it would have turned off, and lose the live
// config's own problems.
var (
	liveLoadIssuesMu sync.Mutex
	liveLoadIssues   []configissues.Issue
)

func rememberLiveLoadIssues() {
	liveLoadIssuesMu.Lock()
	defer liveLoadIssuesMu.Unlock()

	liveLoadIssues = configissues.CopySticky()
}

func rejectReload() {
	restoreLiveLoadIssues(reasonsReloadWasRejected(configissues.CopySticky()))
}

func rejectReloadWithError(err error) error {
	log.WithError(err).Error("The config could not be reloaded, so the running config is kept")

	restoreLiveLoadIssues([]configissues.Issue{{
		Severity: configissues.SeverityError,
		Code:     configissues.CodeConfigDecode,
		Message:  fmt.Sprintf("Configuration could not be reloaded, so the running configuration is kept: %v", err),
	}})

	return err
}

func reasonsReloadWasRejected(issues []configissues.Issue) []configissues.Issue {
	out := make([]configissues.Issue, 0)

	for _, issue := range issues {
		if issue.Code == configissues.CodeConfigDecode || issue.Code == configissues.CodeIncludeParse {
			out = append(out, issue)
		}
	}

	return out
}

func restoreLiveLoadIssues(reasons []configissues.Issue) {
	liveLoadIssuesMu.Lock()
	issues := append(append([]configissues.Issue{}, liveLoadIssues...), reasons...)
	liveLoadIssuesMu.Unlock()

	configissues.ReplaceSticky(issues)
	publishLoadIssues()
}

func publishLoadIssues() {
	configissues.ReplaceLoadIssues(configissues.CopySticky())
}
