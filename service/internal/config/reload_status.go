package config

import (
	"os"
	"slices"
	"sync"
	"time"
)

const maxRecordedLoadAttempts = 20

// ConfigFileStatus is a config file read during a load attempt. ModTime is
// taken before the file is read, so a file edited while it was being read
// shows its older time, and the edit is only reported as loaded once a later
// load has read it.
type ConfigFileStatus struct {
	Path    string
	ModTime time.Time
	Error   string
}

// ConfigLoadAttempt is one attempt to load the config, at startup or on a
// reload. A rejected reload leaves the previously accepted config running.
type ConfigLoadAttempt struct {
	StartedAt  time.Time
	FinishedAt time.Time
	Error      string
	Files      []ConfigFileStatus
	Startup    bool
	Accepted   bool
}

var (
	loadStatusMu       sync.Mutex
	currentLoadAttempt *ConfigLoadAttempt
	loadAttempts       []ConfigLoadAttempt
	lastAcceptedLoad   *ConfigLoadAttempt
)

// loadMu serializes config loads, as a change to config.yaml and a change in
// the include directory can each start a reload at the same time.
var loadMu sync.Mutex

func beginLoadAttempt(startup bool) {
	loadStatusMu.Lock()
	defer loadStatusMu.Unlock()

	currentLoadAttempt = &ConfigLoadAttempt{
		Startup:   startup,
		StartedAt: time.Now(),
	}
}

// recordLoadAttemptFile records a file about to be read in the current load
// attempt. Call it before the file is read; see ConfigFileStatus.
func recordLoadAttemptFile(path string) {
	modTime := time.Time{}
	if info, err := os.Stat(path); err == nil {
		modTime = info.ModTime()
	}

	loadStatusMu.Lock()
	defer loadStatusMu.Unlock()

	if currentLoadAttempt == nil || loadAttemptFileIndex(path) >= 0 {
		return
	}

	currentLoadAttempt.Files = append(currentLoadAttempt.Files, ConfigFileStatus{Path: path, ModTime: modTime})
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
