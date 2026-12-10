package entities

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/filehelper"
	log "github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"
)

var (
	EntityChangedSender chan bool
	listeners           []func()

	reconcileMu     sync.Mutex
	watchedMu       sync.Mutex
	watchedBindings = map[string]entityWatchBinding{}
	watchFailures   = map[string]string{}
)

type entityWatchBinding struct {
	entityName string
	sourceFile string
}

type Entity struct {
	Data      any
	UniqueKey string
	Title     string
}

func AddListener(l func()) {
	listeners = append(listeners, l)
}

func SetupEntityFileWatchers(cfg *config.Config) {
	SyncEntityFileWatchers(cfg)
}

// SyncEntityFileWatchers ensures each configured entity file has a watcher and reloads
// entity data. Safe to call on config reload; obsolete watchers are stopped.
func SyncEntityFileWatchers(cfg *config.Config) {
	reconcileMu.Lock()
	defer reconcileMu.Unlock()

	baseDir := ResolveEntitiesBaseDir(cfg.GetDir())
	desired := desiredEntityWatchers(baseDir, cfg.Entities)
	markEntityTypesWithoutWatcher(cfg.Entities, desired)
	reconcileEntityWatchers(desired)
}

// Watchers are keyed by file path, so when two entity types name the same file only
// one of them is loaded. The others are marked as attempted, so checks that wait for
// entity data report the missing data instead of waiting for a load that never comes.
func markEntityTypesWithoutWatcher(entityFiles []*config.EntityFile, desired map[string]entityWatchBinding) {
	watched := make(map[string]struct{}, len(desired))
	for _, binding := range desired {
		watched[binding.entityName] = struct{}{}
	}

	for _, ef := range entityFiles {
		if _, ok := watched[ef.Name]; ok {
			continue
		}

		log.WithFields(log.Fields{
			"entityName": ef.Name,
			"entityFile": ef.File,
		}).Warnf("Entity type is not loaded because its file is already used by another entity type")

		MarkEntityLoadAttempted(ef.Name)
	}
}

// ResolveEntitiesBaseDir returns the directory used to resolve relative entity file paths.
func ResolveEntitiesBaseDir(configDir string) string {
	return resolveEntitiesBaseDir(configDir)
}

//gocyclo:ignore
func resolveEntitiesBaseDir(configDir string) string {
	absConfigDir, err := filepath.Abs(configDir)

	if err != nil {
		log.Errorf("Error getting absolute path for %s: %v", configDir, err)
		return configDir
	}

	if strings.Contains(absConfigDir, "integration-tests") {
		return configDir
	}

	devVar := filepath.Join(configDir, "var")

	if _, err := os.Stat(devVar); err == nil {
		return devVar
	}
	return absConfigDir
}

func resolveEntityFilePath(baseDir string, file string) string {
	p := file
	if !filepath.IsAbs(p) {
		p = filepath.Join(baseDir, p)
		log.WithFields(log.Fields{"entityFile": p}).Debugf("Adding config dir to entity file path")
	}
	return p
}

func desiredEntityWatchers(baseDir string, entityFiles []*config.EntityFile) map[string]entityWatchBinding {
	desired := make(map[string]entityWatchBinding, len(entityFiles))
	for i := range entityFiles { // #337 - iterate by key, not by value
		ef := entityFiles[i]
		path := resolveEntityFilePath(baseDir, ef.File)
		desired[path] = entityWatchBinding{
			entityName: ef.Name,
			sourceFile: ef.SourceFile,
		}
	}
	return desired
}

func reconcileEntityWatchers(desired map[string]entityWatchBinding) {
	stopObsoleteEntityWatchers(desired)
	for path, binding := range desired {
		ensureEntityFileWatcher(path, binding)
	}
	clearUnreferencedEntityTypes(desired)
}

func clearUnreferencedEntityTypes(desired map[string]entityWatchBinding) {
	referenced := make(map[string]struct{}, len(desired))
	for _, binding := range desired {
		referenced[binding.entityName] = struct{}{}
	}

	for entityName := range GetEntities() {
		if _, ok := referenced[entityName]; !ok {
			ClearEntitiesOfType(entityName)
		}
	}
}

func stopObsoleteEntityWatchers(desired map[string]entityWatchBinding) {
	watchedMu.Lock()
	defer watchedMu.Unlock()

	forgetObsoleteWatchFailures(desired)

	for path, binding := range watchedBindings {
		wanted, ok := desired[path]
		if ok && wanted == binding {
			continue
		}
		filehelper.StopFileWatch(path)
		delete(watchedBindings, path)
	}
}

func forgetObsoleteWatchFailures(desired map[string]entityWatchBinding) {
	for path := range watchFailures {
		if _, ok := desired[path]; !ok {
			delete(watchFailures, path)
		}
	}
}

func ensureEntityFileWatcher(path string, binding entityWatchBinding) {
	watchedMu.Lock()
	existing, watching := watchedBindings[path]
	if watching && existing == binding {
		watchedMu.Unlock()
		loadEntityFile(path, binding.entityName)
		return
	}
	watchedMu.Unlock()

	if err := filehelper.WatchFileWrite(path, makeEntityFileWatchCallback(path), filehelper.WatchMeta{
		ConfigFile: binding.sourceFile,
	}); err != nil {
		filehelper.StopFileWatch(path)
		watchedMu.Lock()
		delete(watchedBindings, path)
		watchFailures[path] = err.Error()
		watchedMu.Unlock()
		// Still load the file, without live reload, so the entity data is available and
		// checks waiting for this entity type are not left pending.
		loadEntityFile(path, binding.entityName)
		return
	}

	watchedMu.Lock()
	watchedBindings[path] = binding
	delete(watchFailures, path)
	watchedMu.Unlock()

	loadEntityFile(path, binding.entityName)
}

// EntityWatchFailure returns the error from the last failed attempt to watch an
// entity file. Loading the file anyway rebuilds the configuration issues, so the
// failure is kept here for the rebuild to report until a watch succeeds.
func EntityWatchFailure(path string) (string, bool) {
	watchedMu.Lock()
	defer watchedMu.Unlock()
	failure, ok := watchFailures[path]
	return failure, ok
}

func makeEntityFileWatchCallback(path string) func(string) {
	return func(_ string) {
		entityFileWatchCallback(path)
	}
}

func entityFileWatchCallback(path string) {
	watchedMu.Lock()
	binding, ok := watchedBindings[path]
	watchedMu.Unlock()
	if !ok {
		return
	}
	loadEntityFile(path, binding.entityName)
}

func loadEntityFile(filename string, entityname string) {
	defer func() {
		MarkEntityLoadAttempted(entityname)
		notifyEntityListeners()
	}()

	if strings.HasSuffix(filename, ".json") {
		loadEntityFileJson(filename, entityname)
		return
	}
	loadEntityFileYaml(filename, entityname)
}

func notifyEntityListeners() {
	for _, l := range listeners {
		l()
	}
}

func loadEntityFileJson(filename string, entityname string) {
	log.WithFields(log.Fields{
		"file": filename,
		"name": entityname,
	}).Infof("Loading entity file with JSON format")

	jfile, err := os.ReadFile(filename)

	if err != nil {
		log.Errorf("ReadIn: %v", err)
		return
	}

	data := make([]map[string]any, 0)

	decoder := json.NewDecoder(bytes.NewReader(jfile))

	for decoder.More() {
		d := make(map[string]any)

		err := decoder.Decode(&d)

		if err != nil {
			log.Errorf("%v", err)
			return
		}

		data = append(data, d)
	}

	replaceEntitiesFromFile(entityname, data)
}

func loadEntityFileYaml(filename string, entityname string) {
	log.WithFields(log.Fields{
		"file": filename,
		"name": entityname,
	}).Infof("Loading entity file with YAML format")

	yfile, err := os.ReadFile(filename)

	if err != nil {
		log.Errorf("ReadIn: %v", err)
		return
	}

	var data []map[string]any

	err = yaml.Unmarshal(yfile, &data)

	if err != nil {
		log.Errorf("Unmarshal: %v", err)
		return
	}

	replaceEntitiesFromFile(entityname, data)
}

func replaceEntitiesFromFile(entityname string, data []map[string]any) {
	rwmutex.Lock()
	defer rwmutex.Unlock()

	delete(entities, entityname)

	if len(data) == 0 {
		return
	}

	entities[entityname] = make(entityInstancesByKey, 0)
	for i, mapp := range data {
		entityKey := fmt.Sprintf("%d", i)
		entities[entityname][entityKey] = &Entity{
			Data:      mapp,
			UniqueKey: entityKey,
			Title:     findEntityTitle(mapp),
		}
	}
}

/*
//gocyclo:ignore
func serializeValueToSv(prefix string, value any) {
	if m, ok := value.(map[string]any); ok { // if value is a map we need to flatten it
		serializeMapToSv(prefix, m)
	} else if s, ok := value.([]any); ok { // if value is a slice we need to flatten it
		serializeSliceToSv(prefix, s)
	} else if f, ok := value.(float64); ok {
		if canConvertToInt64(f) {
			s := int64(f)
			sv.Set(prefix, fmt.Sprintf("%d", s))
		} else {
			sv.Set(prefix, fmt.Sprintf("%f", f))
		}
	} else {
		sv.Set(prefix, fmt.Sprintf("%v", value))
	}
}

func canConvertToInt64(f float64) bool {
	return f >= math.MinInt64 && f <= math.MaxInt64 && f == math.Trunc(f)
}

func serializeMapToSv(prefix string, m map[string]any) {
	for k, v := range m {
		serializeValueToSv(prefix+"."+k, v)
	}
}

func serializeSliceToSv(prefix string, s []any) {
	sv.Set(prefix+".count", fmt.Sprintf("%v", len(s)))

	for i, v := range s {
		serializeValueToSv(prefix+"."+fmt.Sprintf("%v", i), v)
	}
}
*/
