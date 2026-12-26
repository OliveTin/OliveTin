package config

import (
	"crypto/rand"
	"slices"
	"sync"
	"time"
)

const maxRecordedLoadAttempts = 20

// ConfigFileStatus is a config file read during a load attempt. ModTime is
// taken before the file is read. It is only a hint: a file replaced in
// between, or copied with its modification time kept, can show a time that
// does not match the content that was loaded. SHA256 is the hex SHA-256 of the
// bytes that were parsed, which does identify that content, and is empty if
// the file could not be read.
type ConfigFileStatus struct {
	ModTime time.Time
	Path    string
	SHA256  string
	Error   string
}

// ConfigLoadAttempt is one attempt to load the config, at startup or on a
// reload. A rejected reload leaves the previously accepted config running.
// Sequence orders attempts by when they began, starting at 1, and does not
// depend on the wall clock, which can be set back while OliveTin runs.
type ConfigLoadAttempt struct {
	StartedAt  time.Time
	FinishedAt time.Time
	Error      string
	Files      []ConfigFileStatus
	Sequence   uint32
	Startup    bool
	Accepted   bool
}

var (
	loadStatusMu       sync.Mutex
	currentLoadAttempt *ConfigLoadAttempt
	loadAttempts       []ConfigLoadAttempt
	lastAcceptedLoad   *ConfigLoadAttempt
	loadAttemptCount   uint32
)

// loadStatusInstanceID changes each time OliveTin starts, because attempt
// sequence numbers start again at 1, so a client that polls across a restart
// can tell that the numbers it saw before no longer apply.
var loadStatusInstanceID = rand.Text()

// LoadStatusInstanceID identifies this run of OliveTin for the reload status.
func LoadStatusInstanceID() string {
	return loadStatusInstanceID
}

// loadMu serializes config loads, as a change to config.yaml and a change in
// the include directory can each start a reload at the same time.
var loadMu sync.Mutex

func beginLoadAttempt(startup bool) {
	loadStatusMu.Lock()
	defer loadStatusMu.Unlock()

	loadAttemptCount++
	currentLoadAttempt = &ConfigLoadAttempt{
		Sequence:  loadAttemptCount,
		Startup:   startup,
		StartedAt: time.Now(),
	}
}

// recordFileReadEarlier records a file its caller read before the current load
// attempt began, unless the attempt already has it.
func recordFileReadEarlier(path string) {
	if loadAttemptHasFile(path) {
		return
	}

	recordLoadAttemptSnapshot(statusOfFileReadEarlier(path))
}

func loadAttemptHasFile(path string) bool {
	loadStatusMu.Lock()
	defer loadStatusMu.Unlock()

	return currentLoadAttempt != nil && loadAttemptFileIndex(path) >= 0
}

func recordLoadAttemptSnapshot(status ConfigFileStatus) {
	loadStatusMu.Lock()
	defer loadStatusMu.Unlock()

	if currentLoadAttempt == nil || loadAttemptFileIndex(status.Path) >= 0 {
		return
	}

	currentLoadAttempt.Files = append(currentLoadAttempt.Files, status)
}

func recordLoadAttemptFileError(path string, err error) {
	loadStatusMu.Lock()
	defer loadStatusMu.Unlock()

	if currentLoadAttempt == nil {
		return
	}

	if index := loadAttemptFileIndex(path); index >= 0 {
		currentLoadAttempt.Files[index].Error = err.Error()
	}
}

func loadAttemptFileIndex(path string) int {
	return slices.IndexFunc(currentLoadAttempt.Files, func(file ConfigFileStatus) bool {
		return file.Path == path
	})
}

func finishLoadAttempt(accepted bool, err error) {
	loadStatusMu.Lock()
	defer loadStatusMu.Unlock()

	if currentLoadAttempt == nil {
		return
	}

	attempt := *currentLoadAttempt
	currentLoadAttempt = nil
	attempt.FinishedAt = time.Now()
	attempt.Accepted = accepted
	if err != nil {
		attempt.Error = err.Error()
	}

	loadAttempts = append([]ConfigLoadAttempt{attempt}, loadAttempts...)
	if len(loadAttempts) > maxRecordedLoadAttempts {
		loadAttempts = loadAttempts[:maxRecordedLoadAttempts]
	}

	if accepted {
		lastAcceptedLoad = &attempt
	}
}

// ConfigLoadAttempts returns the most recent config load attempts, newest
// first, and the last one that was accepted, which may be older than all of
// them. The last accepted attempt is nil until a config has been accepted.
func ConfigLoadAttempts() ([]ConfigLoadAttempt, *ConfigLoadAttempt) {
	loadStatusMu.Lock()
	defer loadStatusMu.Unlock()

	attempts := make([]ConfigLoadAttempt, len(loadAttempts))
	for i, attempt := range loadAttempts {
		attempts[i] = copyLoadAttempt(attempt)
	}

	if lastAcceptedLoad == nil {
		return attempts, nil
	}

	accepted := copyLoadAttempt(*lastAcceptedLoad)
	return attempts, &accepted
}

func copyLoadAttempt(attempt ConfigLoadAttempt) ConfigLoadAttempt {
	attempt.Files = slices.Clone(attempt.Files)
	return attempt
}
