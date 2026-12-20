package configissues

import (
	"context"
	"maps"
	"sync"
	"time"

	health "github.com/jamesread/armature-health/v2"
	log "github.com/sirupsen/logrus"
)

// Issues are kept by armature-health in memory, grouped by where they come from.
// A rebuild replaces the "config" and "config.load" sources, and leaves "runtime"
// alone, so issues found while OliveTin is running survive config reloads.
const (
	sourceConfig     = "config"
	sourceConfigLoad = "config.load"
	sourceRuntime    = "runtime"
)

var sourceOrder = []string{sourceConfigLoad, sourceRuntime, sourceConfig}

// OliveTin only shows open issues, so resolved ones are not kept for long.
const resolvedRetention = time.Hour

var (
	service = health.NewService(nil, nil, nil, health.Options{
		SourceTitles: map[string]string{
			sourceConfig:     "Configuration",
			sourceConfigLoad: "Configuration loading",
			sourceRuntime:    "Runtime",
		},
		ResolvedRetention: resolvedRetention,
	})

	stickyMu sync.Mutex
	sticky   []Issue

	// writeMu makes each change and the logging of the issues it adds one step,
	// so concurrent reports cannot log the same new issue twice.
	writeMu sync.Mutex

	// current is the ordered issue list, rebuilt after each change. Every change
	// goes through this package, so it always matches what is stored.
	snapshotMu        sync.RWMutex
	current           []Issue
	currentSeverities map[string]string
)

// BeginConfigLoad clears sticky issues captured during config decode/include load.
func BeginConfigLoad() {
	stickyMu.Lock()
	defer stickyMu.Unlock()
	sticky = nil
}

// ReportSticky records an issue that cannot be re-derived after config decode
// (for example unset environment variables that were already expanded).
func ReportSticky(issue Issue) {
	stickyMu.Lock()
	defer stickyMu.Unlock()
	sticky = append(sticky, issue)
}

// ReplaceSticky sets the sticky load-time issues, for example to go back to
// those of the live config when a reload is rejected.
func ReplaceSticky(issues []Issue) {
	stickyMu.Lock()
	defer stickyMu.Unlock()
	sticky = append([]Issue(nil), issues...)
}

// CopySticky returns a copy of sticky load-time issues.
func CopySticky() []Issue {
	stickyMu.Lock()
	defer stickyMu.Unlock()
	out := make([]Issue, len(sticky))
	copy(out, sticky)
	return out
}

// Replace sets the issues derived from the current configuration. Issues that
// were already present are kept (and not logged again), and missing ones are
// resolved.
func Replace(next []Issue) {
	setSource(sourceConfig, next)
}

// ReplaceLoadIssues sets the issues found while loading configuration.
func ReplaceLoadIssues(next []Issue) {
	setSource(sourceConfigLoad, next)
}

// Report adds a live issue if it is not already present and logs it when new.
// Use this for runtime discoveries that happen outside Rebuild (for example
// filesystem watcher setup failures). The next Rebuild resolves it unless the
// rebuild finds it again.
func Report(issue Issue) {
	raise(sourceConfig, issue)
}

// List returns the current issues.
func List() []Issue {
	snapshotMu.RLock()
	defer snapshotMu.RUnlock()
	out := make([]Issue, len(current))
	copy(out, current)
	return out
}

// Count returns the number of current issues.
func Count() int {
	snapshotMu.RLock()
	defer snapshotMu.RUnlock()
	return len(current)
}

func setSource(sourceID string, next []Issue) {
	writeMu.Lock()
	defer writeMu.Unlock()

	before := copyCurrentSeverities()
	rememberOrder(sourceID, next)

	if err := service.SetIssues(context.Background(), sourceID, toHealthIssues(next)); err != nil {
		log.WithError(err).WithField("source", sourceID).Error("Could not save configuration issues")
		return
	}

	refreshSnapshot()
	logNewIssues(before, copyCurrentSeverities(), next)
}

func raise(sourceID string, issue Issue) {
	writeMu.Lock()
	defer writeMu.Unlock()

	before := copyCurrentSeverities()

	if err := service.Raise(context.Background(), sourceID, toHealthIssue(issue)); err != nil {
		log.WithError(err).WithField("source", sourceID).Error("Could not save configuration issue")
		return
	}

	// Raising an issue that is already listed with the same severity only adds an
	// occurrence, so the list does not need rebuilding. This keeps repeated reports,
	// such as every call to a deprecated API method, cheap.
	if before[issueKey(issue)] == string(healthSeverity(issue.Severity)) {
		return
	}

	refreshSnapshot()
	logNewIssues(before, copyCurrentSeverities(), []Issue{issue})
}

// refreshSnapshot rebuilds the list returned by List after a change, so that
// reading the list does not have to sort every stored issue each time.
func refreshSnapshot() {
	stored, err := service.ListIssues(context.Background(), false, true)
	if err != nil {
		log.WithError(err).Error("Could not list configuration issues")
		return
	}

	// Severities are keyed by the stored key rather than one worked out again from
	// the listed issue, because armature-health shortens long titles and attributes.
	views := orderedIssueViews(stored)
	ordered := make([]Issue, 0, len(views))
	severities := make(map[string]string, len(views))
	for _, view := range views {
		ordered = append(ordered, fromHealthIssue(view))
		severities[view.IssueKey] = view.Severity
	}

	snapshotMu.Lock()
	defer snapshotMu.Unlock()
	current = ordered
	currentSeverities = severities
}

func copyCurrentSeverities() map[string]string {
	snapshotMu.RLock()
	defer snapshotMu.RUnlock()
	out := make(map[string]string, len(currentSeverities))
	maps.Copy(out, currentSeverities)
	return out
}

// logNewIssues logs issues that were not open before, or whose severity changed,
// in the order they were collected, so startup and reloads do not repeat the
// same warnings.
// An issue is logged when the severity it is now listed with is new, and that
// severity is the one it was reported with. The same problem reported as both a
// warning and an error is listed once as an error, so only the error is logged,
// and an unchanged rebuild logs nothing.
func logNewIssues(before map[string]string, after map[string]string, issues []Issue) {
	for _, issue := range issues {
		key := issueKey(issue)
		listed := after[key]
		if listed == before[key] || listed != string(healthSeverity(issue.Severity)) {
			continue
		}
		before[key] = listed
		logNewIssue(issue)
	}
}

func logNewIssue(issue Issue) {
	fields := log.Fields{
		"code":         issue.Code,
		"actionTitle":  issue.ActionTitle,
		"argumentName": issue.ArgumentName,
		"configFile":   issue.ConfigFile,
		"source":       issue.Source,
	}

	if issue.Severity == SeverityError {
		log.WithFields(fields).Error(issue.Message)
		return
	}
	log.WithFields(fields).Warn(issue.Message)
}
