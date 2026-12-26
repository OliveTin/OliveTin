package config

import (
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	log "github.com/sirupsen/logrus"
)

const includeDirChangeDelay = 300 * time.Millisecond

// Kubernetes mounts ConfigMaps as symlinks through this entry, and updates
// them by replacing it, so no YAML file in the directory changes by name.
const kubernetesConfigMapDataLink = "..data"

const includeDirChangeOps = fsnotify.Create | fsnotify.Write | fsnotify.Remove | fsnotify.Rename

// IncludeDirWatcher calls onChange when YAML files in the include directory
// are created, written, removed or renamed. Changes that arrive close
// together, such as an editor saving through a temporary file, call onChange
// once.
type IncludeDirWatcher struct {
	watcher  *fsnotify.Watcher
	timer    *time.Timer
	onChange func()
	dir      string
	delay    time.Duration
	// generation identifies the latest scheduled change. A timer that fires
	// after it was superseded, or after the watch stopped, has an older
	// generation and does nothing, so a burst of changes calls onChange once.
	generation uint64
	mu         sync.Mutex
}

func NewIncludeDirWatcher(onChange func()) *IncludeDirWatcher {
	return &IncludeDirWatcher{
		delay:    includeDirChangeDelay,
		onChange: onChange,
	}
}

// Watch starts watching dir, and stops watching the directory watched before.
// An empty dir only stops the watch. Watching the directory already watched
// keeps the running watch, so no change is missed while it is replaced.
func (w *IncludeDirWatcher) Watch(dir string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.watcher != nil && dir == w.dir {
		return nil
	}

	w.stopLocked()
	if dir == "" {
		return nil
	}

	return w.startLocked(dir)
}

func (w *IncludeDirWatcher) startLocked(dir string) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}

	if err := watcher.Add(dir); err != nil {
		closeIncludeWatcher(watcher)
		return err
	}

	w.dir = dir
	w.watcher = watcher
	go w.run(watcher)

	log.WithFields(log.Fields{
		"includePath": dir,
	}).Info("Watching include directory for config changes")

	return nil
}

func (w *IncludeDirWatcher) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.stopLocked()
}

func (w *IncludeDirWatcher) stopLocked() {
	w.generation++
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}

	if w.watcher != nil {
		closeIncludeWatcher(w.watcher)
	}

	w.watcher = nil
	w.dir = ""
}

func closeIncludeWatcher(watcher *fsnotify.Watcher) {
	if err := watcher.Close(); err != nil {
		log.WithError(err).Warn("Could not close include directory watcher")
	}
}

func (w *IncludeDirWatcher) run(watcher *fsnotify.Watcher) {
	for w.handleNext(watcher) {
	}
}

func (w *IncludeDirWatcher) handleNext(watcher *fsnotify.Watcher) bool {
	select {
	case event, ok := <-watcher.Events:
		if ok {
			w.onEvent(watcher, event)
		}
		return ok
	case err, ok := <-watcher.Errors:
		if ok {
			log.WithError(err).Warn("Error watching include directory")
		}
		return ok
	}
}

func (w *IncludeDirWatcher) onEvent(watcher *fsnotify.Watcher, event fsnotify.Event) {
	if !isIncludeDirChange(event) {
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	// A watch that has been replaced may still deliver events it had queued.
	if w.watcher != watcher {
		return
	}

	w.scheduleChangeLocked()
}

func isIncludeDirChange(event fsnotify.Event) bool {
	if event.Op&includeDirChangeOps == 0 {
		return false
	}

	name := filepath.Base(event.Name)
	return isYamlFile(name) || name == kubernetesConfigMapDataLink
}

// A timer that has already fired may be waiting for the lock, so it is
// replaced rather than reset. Resetting it would run its callback twice.
func (w *IncludeDirWatcher) scheduleChangeLocked() {
	if w.timer != nil {
		w.timer.Stop()
	}

	w.generation++
	generation := w.generation
	w.timer = time.AfterFunc(w.delay, func() {
		w.fireChange(generation)
	})
}

func (w *IncludeDirWatcher) fireChange(generation uint64) {
	w.mu.Lock()
	current := generation == w.generation && w.watcher != nil
	if current {
		w.timer = nil
	}
	w.mu.Unlock()

	if current {
		w.onChange()
	}
}
