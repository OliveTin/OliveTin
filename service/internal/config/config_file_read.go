package config

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"sync"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
)

// configFileSnapshot is a config file as it was read. The hash is of the same
// bytes that are parsed, so a file changed after it was read is never reported
// with the hash of content that was not loaded.
type configFileSnapshot struct {
	status  ConfigFileStatus
	content []byte
}

var (
	pendingStartupFileMu sync.Mutex
	pendingStartupFile   *ConfigFileStatus
)

func readConfigFile(path string) (configFileSnapshot, error) {
	snapshot := configFileSnapshot{status: ConfigFileStatus{Path: path}}

	// The modification time is taken before the file is read. It is only a hint;
	// see ConfigFileStatus.
	if info, err := os.Stat(path); err == nil {
		snapshot.status.ModTime = info.ModTime()
	}

	content, err := os.ReadFile(path) // #nosec G304 -- the base config file, or a file listed from the include directory, both chosen by the operator
	if err != nil {
		snapshot.status.Error = err.Error()
		return snapshot, err
	}

	sum := sha256.Sum256(content)
	snapshot.status.SHA256 = hex.EncodeToString(sum[:])
	snapshot.content = content

	return snapshot, nil
}

// loadConfigFile reads a config file once, records it in the current load
// attempt, and parses the bytes that were recorded.
func loadConfigFile(k *koanf.Koanf, path string, opts ...koanf.Option) error {
	snapshot, err := readConfigFile(path)
	recordLoadAttemptSnapshot(snapshot.status)
	if err != nil {
		return err
	}

	return k.Load(rawbytes.Provider(snapshot.content), yaml.Parser(), opts...)
}

// LoadBaseConfigFile loads the base config file at startup, before the
// startup load attempt begins, and keeps what was read for that attempt.
func LoadBaseConfigFile(k *koanf.Koanf, path string) error {
	snapshot, err := readConfigFile(path)
	if err != nil {
		return err
	}

	if err := k.Load(rawbytes.Provider(snapshot.content), yaml.Parser()); err != nil {
		return err
	}

	pendingStartupFileMu.Lock()
	defer pendingStartupFileMu.Unlock()
	pendingStartupFile = &snapshot.status

	return nil
}

func takePendingStartupFile(path string) (ConfigFileStatus, bool) {
	pendingStartupFileMu.Lock()
	defer pendingStartupFileMu.Unlock()

	pending := pendingStartupFile
	pendingStartupFile = nil

	if pending == nil || pending.Path != path {
		return ConfigFileStatus{}, false
	}

	return *pending, true
}

// statusOfFileReadEarlier is for a file its caller read before the load
// attempt began, such as the base config file at startup. When the file was
// not read through LoadBaseConfigFile, it is read again, so its hash is of the
// file as it is now, which may not be the version that was parsed.
func statusOfFileReadEarlier(path string) ConfigFileStatus {
	if pending, ok := takePendingStartupFile(path); ok {
		return pending
	}

	snapshot, _ := readConfigFile(path)
	return snapshot.status
}
