package entities

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadObjectPerLineJsonFile(t *testing.T) {
	/*
		filename := "testdata/object-per-line.json"

		assert.Equal(t, "", GetEntity("testrow", "0"), "Value should match expected value")

		loadEntityFileJson(filename, "testrow")

		assert.Equal(t, "1234567890", GetEntity("testrow", "0"), "Value should match expected value")
	*/
}

func TestGetEntityInstancesOrdered_numericKeys(t *testing.T) {
	ClearEntitiesOfType("order_test")
	defer ClearEntitiesOfType("order_test")

	AddEntity("order_test", "2", map[string]any{"title": "Second"})
	AddEntity("order_test", "0", map[string]any{"title": "Zeroth"})
	AddEntity("order_test", "10", map[string]any{"title": "Tenth"})
	AddEntity("order_test", "1", map[string]any{"title": "First"})

	ordered := GetEntityInstancesOrdered("order_test")
	require.Len(t, ordered, 4, "should return 4 entities")
	assert.Equal(t, "0", ordered[0].UniqueKey, "first key should be 0")
	assert.Equal(t, "1", ordered[1].UniqueKey, "second key should be 1")
	assert.Equal(t, "2", ordered[2].UniqueKey, "third key should be 2")
	assert.Equal(t, "10", ordered[3].UniqueKey, "fourth key should be 10 (numeric order)")
}

func TestGetEntityInstancesOrdered_lexicographicKeys(t *testing.T) {
	ClearEntitiesOfType("order_test_lex")
	defer ClearEntitiesOfType("order_test_lex")

	AddEntity("order_test_lex", "zebra", map[string]any{"title": "Z"})
	AddEntity("order_test_lex", "alpha", map[string]any{"title": "A"})
	AddEntity("order_test_lex", "beta", map[string]any{"title": "B"})

	ordered := GetEntityInstancesOrdered("order_test_lex")
	require.Len(t, ordered, 3, "should return 3 entities")
	assert.Equal(t, "alpha", ordered[0].UniqueKey)
	assert.Equal(t, "beta", ordered[1].UniqueKey)
	assert.Equal(t, "zebra", ordered[2].UniqueKey)
}

func TestDisplayNameFieldKey(t *testing.T) {
	assert.Equal(t, "title", DisplayNameFieldKey(map[string]any{"title": "Car"}))
	assert.Equal(t, "name", DisplayNameFieldKey(map[string]any{"name": "Car"}))
	assert.Equal(t, "Name", DisplayNameFieldKey(map[string]any{"Name": "Car"}))
	assert.Empty(t, DisplayNameFieldKey(map[string]any{"status": "running"}))
	assert.Empty(t, DisplayNameFieldKey("not a map"))
}

func TestDisplayNameFieldKey_caseCollisionIsDeterministic(t *testing.T) {
	data := map[string]any{
		"title": "lower",
		"Title": "upper",
	}

	assert.Equal(t, "Title", DisplayNameFieldKey(data))

	ClearEntitiesOfType("display_name_collision")
	defer ClearEntitiesOfType("display_name_collision")

	AddEntity("display_name_collision", "0", data)
	ordered := GetEntityInstancesOrdered("display_name_collision")
	require.Len(t, ordered, 1)
	assert.Equal(t, "upper", ordered[0].Title)
}

func TestGetEntityInstancesOrdered_emptyOrMissing(t *testing.T) {
	ordered := GetEntityInstancesOrdered("nonexistent_type")
	assert.Nil(t, ordered)

	ClearEntitiesOfType("empty_test")
	ordered = GetEntityInstancesOrdered("empty_test")
	assert.Nil(t, ordered)
}

func TestSyncEntityFileWatchers_doesNotDuplicateWatchers(t *testing.T) {
	ResetEntityWatchersForTests()
	t.Cleanup(ResetEntityWatchersForTests)

	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "vehicles.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("- title: car1\n"), 0o600))

	cfg := config.DefaultConfig()
	cfg.SetDir(dir)
	cfg.Entities = []*config.EntityFile{
		{Name: "vehicle", File: "vehicles.yaml"},
	}

	SyncEntityFileWatchers(cfg)
	require.Equal(t, 1, watchedPathCountForTests())
	require.Len(t, GetEntityInstancesOrdered("vehicle"), 1)

	SyncEntityFileWatchers(cfg)
	assert.Equal(t, 1, watchedPathCountForTests())
}

func TestSyncEntityFileWatchers_removedPathDoesNotReload(t *testing.T) {
	ResetEntityWatchersForTests()
	t.Cleanup(func() {
		ResetEntityWatchersForTests()
		ClearEntitiesOfType("vehicle")
	})

	dir := t.TempDir()
	vehiclePath := filepath.Join(dir, "vehicles.yaml")
	require.NoError(t, os.WriteFile(vehiclePath, []byte("- title: car1\n"), 0o600))

	cfg := config.DefaultConfig()
	cfg.SetDir(dir)
	cfg.Entities = []*config.EntityFile{
		{Name: "vehicle", File: "vehicles.yaml"},
	}

	SyncEntityFileWatchers(cfg)
	require.Equal(t, 1, watchedPathCountForTests())
	require.Len(t, GetEntityInstancesOrdered("vehicle"), 1)

	cfg.Entities = nil
	SyncEntityFileWatchers(cfg)
	assert.Equal(t, 0, watchedPathCountForTests())
	assert.Empty(t, GetEntityInstancesOrdered("vehicle"))

	require.NoError(t, os.WriteFile(vehiclePath, []byte("- title: car2\n"), 0o600))
	entityFileWatchCallback(vehiclePath)
	assert.Empty(t, GetEntityInstancesOrdered("vehicle"))
}

func TestSyncEntityFileWatchers_replacedPathUsesNewBinding(t *testing.T) {
	ResetEntityWatchersForTests()
	t.Cleanup(func() {
		ResetEntityWatchersForTests()
		ClearEntitiesOfType("vehicle")
	})

	dir := t.TempDir()
	vehiclePath := filepath.Join(dir, "vehicles.yaml")
	carsPath := filepath.Join(dir, "cars.yaml")
	require.NoError(t, os.WriteFile(vehiclePath, []byte("- title: car1\n"), 0o600))
	require.NoError(t, os.WriteFile(carsPath, []byte("- title: car2\n"), 0o600))

	cfg := config.DefaultConfig()
	cfg.SetDir(dir)
	cfg.Entities = []*config.EntityFile{
		{Name: "vehicle", File: "vehicles.yaml"},
	}

	SyncEntityFileWatchers(cfg)
	require.Equal(t, 1, watchedPathCountForTests())
	require.Equal(t, "car1", GetEntityInstancesOrdered("vehicle")[0].Title)

	cfg.Entities = []*config.EntityFile{
		{Name: "vehicle", File: "cars.yaml"},
	}
	SyncEntityFileWatchers(cfg)
	require.Equal(t, 1, watchedPathCountForTests())
	require.Equal(t, "car2", GetEntityInstancesOrdered("vehicle")[0].Title)

	require.NoError(t, os.WriteFile(vehiclePath, []byte("- title: stale\n"), 0o600))
	entityFileWatchCallback(vehiclePath)
	assert.Equal(t, "car2", GetEntityInstancesOrdered("vehicle")[0].Title, "obsolete path should not reload")

	require.NoError(t, os.WriteFile(carsPath, []byte("- title: car3\n"), 0o600))
	entityFileWatchCallback(carsPath)
	assert.Equal(t, "car3", GetEntityInstancesOrdered("vehicle")[0].Title)
}

func TestSyncEntityFileWatchers_picksUpNewEntityType(t *testing.T) {
	ResetEntityWatchersForTests()
	t.Cleanup(func() {
		ResetEntityWatchersForTests()
		ClearEntitiesOfType("vehicle")
		ClearEntitiesOfType("server")
	})

	dir := t.TempDir()
	vehiclePath := filepath.Join(dir, "vehicles.yaml")
	serverPath := filepath.Join(dir, "servers.yaml")
	require.NoError(t, os.WriteFile(vehiclePath, []byte("- title: car1\n"), 0o600))

	cfg := config.DefaultConfig()
	cfg.SetDir(dir)
	cfg.Entities = []*config.EntityFile{
		{Name: "vehicle", File: "vehicles.yaml"},
	}

	SyncEntityFileWatchers(cfg)
	require.Equal(t, 1, watchedPathCountForTests())

	require.NoError(t, os.WriteFile(serverPath, []byte("- name: srv1\n"), 0o600))
	cfg.Entities = append(cfg.Entities, &config.EntityFile{Name: "server", File: "servers.yaml"})

	SyncEntityFileWatchers(cfg)
	require.Equal(t, 2, watchedPathCountForTests())
	require.Len(t, GetEntityInstancesOrdered("vehicle"), 1)
	require.Len(t, GetEntityInstancesOrdered("server"), 1)
}

func TestLoadEntityFile_preservesEntitiesOnTransientFailure(t *testing.T) {
	const entityName = "preserve_on_fail"
	ClearEntitiesOfType(entityName)
	defer ClearEntitiesOfType(entityName)

	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "hosts.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("- title: kept\n"), 0o600))

	loadEntityFile(yamlPath, entityName)
	require.Len(t, GetEntityInstancesOrdered(entityName), 1)

	loadEntityFile(filepath.Join(dir, "missing.yaml"), entityName)
	require.Len(t, GetEntityInstancesOrdered(entityName), 1, "read failure should keep last good entities")

	require.NoError(t, os.WriteFile(yamlPath, []byte("not: valid: yaml: ["), 0o600))
	loadEntityFile(yamlPath, entityName)
	require.Len(t, GetEntityInstancesOrdered(entityName), 1, "parse failure should keep last good entities")

	jsonPath := filepath.Join(dir, "hosts.json")
	require.NoError(t, os.WriteFile(jsonPath, []byte("{\"title\":\"json-kept\"}\n"), 0o600))
	loadEntityFile(jsonPath, entityName)
	require.Len(t, GetEntityInstancesOrdered(entityName), 1)

	require.NoError(t, os.WriteFile(jsonPath, []byte("{bad json"), 0o600))
	loadEntityFile(jsonPath, entityName)
	ordered := GetEntityInstancesOrdered(entityName)
	require.Len(t, ordered, 1, "JSON parse failure should keep last good entities")
	assert.Equal(t, "json-kept", ordered[0].Title)
}

// Kubernetes mounts each ConfigMap file as a symlink to ..data/<name>, and
// updates it by pointing ..data at a new directory, so the file is never
// written in place.
func TestSyncEntityFileWatchers_reloadsConfigMapUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges on Windows")
	}

	ResetEntityWatchersForTests()
	t.Cleanup(func() {
		ResetEntityWatchersForTests()
		ClearEntitiesOfType("vehicle")
	})

	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "..v1"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "..v1", "vehicles.yaml"), []byte("- title: car1\n"), 0o600))
	require.NoError(t, os.Symlink("..v1", filepath.Join(dir, "..data")))
	require.NoError(t, os.Symlink(filepath.Join("..data", "vehicles.yaml"), filepath.Join(dir, "vehicles.yaml")))

	cfg := config.DefaultConfig()
	cfg.SetDir(dir)
	cfg.Entities = []*config.EntityFile{
		{Name: "vehicle", File: "vehicles.yaml"},
	}

	SyncEntityFileWatchers(cfg)
	require.Len(t, GetEntityInstancesOrdered("vehicle"), 1)

	require.NoError(t, os.Mkdir(filepath.Join(dir, "..v2"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "..v2", "vehicles.yaml"), []byte("- title: car1\n- title: car2\n"), 0o600))
	require.NoError(t, os.Symlink("..v2", filepath.Join(dir, "..data_tmp")))
	require.NoError(t, os.Rename(filepath.Join(dir, "..data_tmp"), filepath.Join(dir, "..data")))
	require.NoError(t, os.RemoveAll(filepath.Join(dir, "..v1")))

	require.Eventually(t, func() bool {
		return len(GetEntityInstancesOrdered("vehicle")) == 2
	}, 3*time.Second, 50*time.Millisecond, "entities were not reloaded after a ConfigMap update")
}

func TestSyncEntityFileWatchers_marksLoadAttemptedWhenWatchFails(t *testing.T) {
	ResetEntityWatchersForTests()
	t.Cleanup(func() {
		ResetEntityWatchersForTests()
		ClearEntitiesOfType("watch_failure")
	})

	dir := t.TempDir()

	cfg := config.DefaultConfig()
	cfg.SetDir(dir)
	cfg.Entities = []*config.EntityFile{
		{Name: "watch_failure", File: filepath.Join(dir, "missing-dir", "servers.yaml")},
	}

	SyncEntityFileWatchers(cfg)

	assert.True(t, HasEntityLoadAttempted("watch_failure"), "a failed watch should not leave the entity type waiting for a load")
}

func TestSyncEntityFileWatchers_marksLoadAttemptedForTypesSharingAFile(t *testing.T) {
	ResetEntityWatchersForTests()
	t.Cleanup(func() {
		ResetEntityWatchersForTests()
		ClearEntitiesOfType("shared_file_a")
		ClearEntitiesOfType("shared_file_b")
	})

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "servers.yaml"), []byte("- name: srv1\n"), 0o600))

	cfg := config.DefaultConfig()
	cfg.SetDir(dir)
	cfg.Entities = []*config.EntityFile{
		{Name: "shared_file_a", File: "servers.yaml"},
		{Name: "shared_file_b", File: "servers.yaml"},
	}

	SyncEntityFileWatchers(cfg)

	assert.True(t, HasEntityLoadAttempted("shared_file_a"), "a type whose file is used by another type should not wait for a load forever")
	assert.True(t, HasEntityLoadAttempted("shared_file_b"))
}

func TestSyncEntityFileWatchers_remembersWatchFailureUntilWatchSucceeds(t *testing.T) {
	ResetEntityWatchersForTests()
	t.Cleanup(func() {
		ResetEntityWatchersForTests()
		ClearEntitiesOfType("watch_failure_kept")
	})

	dir := t.TempDir()
	path := filepath.Join(dir, "missing-dir", "servers.yaml")

	cfg := config.DefaultConfig()
	cfg.SetDir(dir)
	cfg.Entities = []*config.EntityFile{{Name: "watch_failure_kept", File: path}}

	SyncEntityFileWatchers(cfg)

	_, failed := EntityWatchFailure(path)
	assert.True(t, failed, "the failure should be kept after the fallback load")

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("- name: srv1\n"), 0o600))

	SyncEntityFileWatchers(cfg)

	_, failed = EntityWatchFailure(path)
	assert.False(t, failed, "a successful watch should clear the failure")
}
