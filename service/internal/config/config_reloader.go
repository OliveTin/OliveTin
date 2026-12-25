package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/OliveTin/OliveTin/internal/configissues"
	"github.com/go-viper/mapstructure/v2"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	log "github.com/sirupsen/logrus"
)

var (
	metricConfigActionCount = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "olivetin_config_action_count",
		Help: "The number of actions in the config file",
	})

	metricConfigReloadedCount = promauto.NewCounter(prometheus.CounterOpts{
		Name: "olivetin_config_reloaded_count",
		Help: "The number of times the config has been reloaded",
	})

	listeners []func()
)

func AddListener(l func()) {
	listeners = append(listeners, l)
}

// ErrIncludedConfigNotLoaded means an included config file could not be
// loaded. Everything in it would be quietly missing from the config, so a
// config without it is not used.
var ErrIncludedConfigNotLoaded = errors.New("an included config file could not be loaded")

var errConfigNotDecoded = errors.New("the configuration could not be decoded")

// AppendSource loads the config at startup. It returns an error when OliveTin
// must not start with the config. A config that could only be partly decoded
// is still used, with its security settings failed closed, and its decode
// error is shown on the Diagnostics page.
func AppendSource(cfg *Config, k *koanf.Koanf, configPath string) error {
	loadMu.Lock()
	defer loadMu.Unlock()

	log.WithFields(log.Fields{
		"configPath": configPath,
	}).Info("Appending cfg source")

	beginLoadAttempt(true)
	err := loadSource(cfg, k, configPath)
	publishLoadIssues()

	if errors.Is(err, ErrIncludedConfigNotLoaded) {
		finishLoadAttempt(false, err)
		return err
	}

	finishLoadAttempt(true, err)
	rememberLiveLoadIssues()

	if err == nil {
		notifyListeners()
	}

	return nil
}

// NewKoanfWithEnvironment returns a new koanf instance with the environment
// loaded, ready for the base config file to be loaded on top.
func NewKoanfWithEnvironment() (*koanf.Koanf, error) {
	k := koanf.New(".")
	err := k.Load(env.Provider(".", ".", nil), nil)

	return k, err
}

// ReloadFromFile loads the base config file again, the same way it was loaded
// at startup, and replaces the live config with the result. See reloadSource.
//
// If the new config cannot be loaded, for example because of a YAML syntax
// error, the live config is kept, the problem is shown on the Diagnostics
// page, and an error is returned.
func ReloadFromFile(cfg *Config, fresh *Config, configPath string) error {
	loadMu.Lock()
	defer loadMu.Unlock()

	beginLoadAttempt(false)
	err := reloadFromFile(cfg, fresh, configPath)
	finishLoadAttempt(err == nil, err)

	return err
}

func reloadFromFile(cfg *Config, fresh *Config, configPath string) error {
	k, err := NewKoanfWithEnvironment()
	if err != nil {
		return rejectReloadWithError(fmt.Errorf("loading environment variables: %w", err))
	}

	recordLoadAttemptFile(configPath)
	if err := k.Load(file.Provider(configPath), yaml.Parser()); err != nil {
		recordLoadAttemptFileError(configPath, err)
		return rejectReloadWithError(fmt.Errorf("loading config file %s: %w", configPath, err))
	}

	return reloadSource(cfg, fresh, k, configPath)
}

// reloadSource replaces the live config with one built from scratch, so that
// settings removed from the config files are really removed. Decoding into the
// live config would keep removed values: deleted API keys, passwords, ACL
// permissions and trusted-header settings would stay active, and removing a
// list entry would leave its fields on the entry that took its place.
//
// k must be a new koanf instance that has only just loaded the environment and
// the base config file. If the new config cannot be decoded, or an included
// file cannot be loaded, the live config is left as it was and an error is
// returned.
func reloadSource(cfg *Config, fresh *Config, k *koanf.Koanf, configPath string) error {
	log.WithFields(log.Fields{
		"configPath": configPath,
	}).Info("Reloading cfg source")

	if err := loadSource(fresh, k, configPath); err != nil {
		rejectReload()
		return err
	}

	rememberLiveLoadIssues()
	publishLoadIssues()
	replaceChangedFields(cfg, fresh)

	notifyListeners()

	return nil
}

// Other packages read the live config while a reload happens, so only the
// settings that actually changed are replaced. Unchanged settings are never
// written.
func replaceChangedFields(live *Config, fresh *Config) {
	liveValue := reflect.ValueOf(live).Elem()
	freshValue := reflect.ValueOf(fresh).Elem()

	for i := range liveValue.NumField() {
		replaceFieldIfChanged(liveValue.Field(i), freshValue.Field(i))
	}

	if !reflect.DeepEqual(live.sourceFiles, fresh.sourceFiles) {
		live.sourceFiles = fresh.sourceFiles
	}
}

func replaceFieldIfChanged(live reflect.Value, fresh reflect.Value) {
	if !live.CanSet() || reflect.DeepEqual(live.Interface(), fresh.Interface()) {
		return
	}

	live.Set(fresh)
}

func loadSource(cfg *Config, k *koanf.Koanf, configPath string) error {
	configissues.BeginConfigLoad()
	BeginLoadedSources()
	RecordLoadedSource(configPath)
	recordLoadAttemptFile(configPath)
	stampLoadedConfigSources(k, configPath)

	if err := loadIncludedConfigsFromDir(k, configPath); err != nil {
		return err
	}

	unsetEnv := findUnsetEnvRefs(k.Raw())
	decoded := unmarshalRoot(k, cfg)

	// The decoder keeps the settings it could decode when another setting
	// fails, and at startup that partly decoded config is still used, so its
	// security settings fail closed whether or not decoding succeeded.
	failClosedOnUnsafeSettings(cfg, unsetEnv)
	reportUnsetEnvWarnings(unsetEnv)

	if !decoded {
		return errConfigNotDecoded
	}

	applyStampedSourceFiles(k, cfg)
	afterLoadFinalize(cfg, configPath)

	return nil
}

func notifyListeners() {
	for _, l := range listeners {
		l()
	}
}

func unmarshalRoot(k *koanf.Koanf, cfg *Config) bool {
	err := k.UnmarshalWithConf("", cfg, koanf.UnmarshalConf{
		Tag: "koanf",
		DecoderConfig: &mapstructure.DecoderConfig{
			DecodeHook: mapstructure.ComposeDecodeHookFunc(
				envDecodeHookFunc,
				justificationDecodeHookFunc,
				mapstructure.StringToTimeDurationHookFunc(),
				mapstructure.TextUnmarshallerHookFunc(),
			),
			WeaklyTypedInput: true,
		},
	})

	if err != nil {
		reportDecodeFailure(err)
		return false
	}
	return true
}

func reportDecodeFailure(err error) {
	configissues.ReportSticky(configissues.Issue{
		Severity: configissues.SeverityError,
		Code:     configissues.CodeConfigDecode,
		Message:  fmt.Sprintf("Configuration could not be decoded: %v", err),
	})
}

func afterLoadFinalize(cfg *Config, configPath string) {
	metricConfigReloadedCount.Inc()
	metricConfigActionCount.Set(float64(len(cfg.Actions)))

	cfg.SetDir(filepath.Dir(configPath))
	cfg.Sanitize()

	// PORT would turn the refused address into one that listens on every interface.
	if !cfg.frontendListenerRefused {
		applyPortEnvironmentOverride(cfg)
	}
}

// applyPortEnvironmentOverride lets the PORT environment variable take precedence
// over the configured HTTP frontend port.
func applyPortEnvironmentOverride(cfg *Config) {
	envPort := strings.TrimSpace(os.Getenv("PORT"))
	if envPort == "" {
		return
	}

	port, ok := parseEnvPort(envPort)
	if !ok {
		return
	}

	host, ok := listenHostOrDefault(cfg.ListenAddressSingleHTTPFrontend)
	if !ok {
		log.WithFields(log.Fields{
			"PORT":          envPort,
			"listenAddress": cfg.ListenAddressSingleHTTPFrontend,
		}).Error("Ignoring PORT environment variable because listenAddressSingleHTTPFrontend is invalid")
		return
	}

	cfg.ListenAddressSingleHTTPFrontend = net.JoinHostPort(host, strconv.Itoa(port))

	log.WithFields(log.Fields{
		"address": cfg.ListenAddressSingleHTTPFrontend,
	}).Info("Using PORT environment variable for single HTTP frontend listen address")
}

func parseEnvPort(envPort string) (int, bool) {
	port, err := strconv.Atoi(envPort)
	if err != nil || port < 1 || port > 65535 {
		log.WithFields(log.Fields{
			"PORT":  envPort,
			"error": err,
		}).Error("Ignoring invalid PORT environment variable")
		return 0, false
	}

	return port, true
}

func listenHostOrDefault(listenAddress string) (string, bool) {
	if strings.TrimSpace(listenAddress) == "" {
		return "0.0.0.0", true
	}

	host, _, err := net.SplitHostPort(listenAddress)
	if err != nil {
		return "", false
	}

	if host == "" {
		return "0.0.0.0", true
	}

	return host, true
}

func buildIncludePath(k *koanf.Koanf, baseConfigPath string) string {
	return resolveIncludePath(k.String("include"), filepath.Dir(baseConfigPath))
}

// resolveIncludePath resolves a relative include against the base config
// file's directory, and uses an absolute include as it is, so included configs
// can live outside the config directory.
func resolveIncludePath(include string, configDir string) string {
	if filepath.IsAbs(include) {
		return filepath.Clean(include)
	}

	return filepath.Join(configDir, include)
}

// loadAndMergeYamlFiles loads and merges all YAML files from the include directory.
// Every file is tried, so that each broken one is reported, before the load
// fails.
func loadAndMergeYamlFiles(k *koanf.Koanf, includePath string, yamlFiles []string) error {
	sort.Strings(yamlFiles)
	var failed error
	for _, filename := range yamlFiles {
		if err := loadAndMergeIncludedFile(k, includePath, filename); err != nil {
			failed = ErrIncludedConfigNotLoaded
		}
	}
	log.Infof("Finished loading %d included config file(s)", len(yamlFiles))
	return failed
}

// loadIncludedConfigsFromDir loads configuration files from an include directory and merges them
func loadIncludedConfigsFromDir(k *koanf.Koanf, baseConfigPath string) error {
	if k.String("include") == "" {
		return nil
	}

	includePath := buildIncludePath(k, baseConfigPath)
	log.WithFields(log.Fields{
		"includePath": includePath,
	}).Infof("Loading included configs from dir")

	yamlFiles, ok := listYamlFiles(includePath)
	if !ok || len(yamlFiles) == 0 {
		return nil
	}

	return loadAndMergeYamlFiles(k, includePath, yamlFiles)
}

// validateIncludeDirectory checks if the given path exists and is a directory.
func validateIncludeDirectory(includePath string) bool {
	dirInfo, err := os.Stat(includePath)
	if err != nil {
		log.Warnf("Include directory not found: %s", includePath)
		return false
	}
	if !dirInfo.IsDir() {
		log.Warnf("Include path is not a directory: %s", includePath)
		return false
	}
	return true
}

// isYamlFile checks if a filename has a YAML extension.
func isYamlFile(name string) bool {
	return strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")
}

// filterYamlFilesFromEntries extracts YAML file names from directory entries.
func filterYamlFilesFromEntries(entries []os.DirEntry) []string {
	var yamlFiles []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if isYamlFile(entry.Name()) {
			yamlFiles = append(yamlFiles, entry.Name())
		}
	}
	return yamlFiles
}

func listYamlFiles(includePath string) ([]string, bool) {
	if !validateIncludeDirectory(includePath) {
		return nil, false
	}

	entries, err := os.ReadDir(includePath)
	if err != nil {
		log.Errorf("Error reading include directory: %v", err)
		return nil, false
	}

	yamlFiles := filterYamlFilesFromEntries(entries)
	if len(yamlFiles) == 0 {
		log.Infof("No YAML files found in include directory: %s", includePath)
	}

	return yamlFiles, true
}

func loadAndMergeIncludedFile(k *koanf.Koanf, includePath, filename string) error {
	filePath := filepath.Join(includePath, filename)
	recordLoadAttemptFile(filePath)

	if err := k.Load(file.Provider(filePath), yaml.Parser(), koanf.WithMergeFunc(mergeFuncForSource(filePath))); err != nil {
		recordLoadAttemptFileError(filePath, err)
		configissues.ReportSticky(configissues.Issue{
			Severity:   configissues.SeverityError,
			Code:       configissues.CodeIncludeParse,
			Message:    fmt.Sprintf("Included config file could not be loaded: %v", err),
			ConfigFile: filePath,
		})
		log.Errorf("Error loading included config file %s: %v", filePath, err)
		return err
	}

	RecordLoadedSource(filePath)

	log.WithFields(log.Fields{
		"filePath": filePath,
	}).Info("Successfully loaded included config file")

	return nil
}

func mergeFuncForSource(sourceFile string) func(src, dest map[string]any) error {
	return func(src map[string]any, dest map[string]any) error {
		return mergeFunc(src, dest, sourceFile)
	}
}

// mergeActionsWhenBothExist merges actions when both src and dest have actions.
func mergeActionsWhenBothExist(srcActions any, destActions any, dest map[string]any, sourceFile string) {
	stampSourceOnMaps(srcActions, sourceFile)
	srcSlice, ok1 := srcActions.([]any)
	destSlice, ok2 := destActions.([]any)
	if ok1 && ok2 {
		dest["actions"] = append(destSlice, srcSlice...)
	} else {
		dest["actions"] = srcActions
	}
}

// mergeActionsFromSource merges actions from source into destination.
func mergeActionsFromSource(srcActions any, dest map[string]any, sourceFile string) {
	if destActions, ok := dest["actions"]; ok {
		mergeActionsWhenBothExist(srcActions, destActions, dest, sourceFile)
	} else {
		stampSourceOnMaps(srcActions, sourceFile)
		dest["actions"] = srcActions
	}
}

// mergeDashboardsWhenBothExist merges dashboards when both src and dest have dashboards.
func mergeDashboardsWhenBothExist(srcDashboards any, destDashboards any, dest map[string]any) {
	srcSlice, ok1 := srcDashboards.([]any)
	destSlice, ok2 := destDashboards.([]any)
	if ok1 && ok2 {
		dest["dashboards"] = append(destSlice, srcSlice...)
	} else {
		dest["dashboards"] = srcDashboards
	}
}

// mergeDashboardsFromSource merges dashboards from source into destination.
func mergeDashboardsFromSource(srcDashboards any, dest map[string]any) {
	if destDashboards, ok := dest["dashboards"]; ok {
		mergeDashboardsWhenBothExist(srcDashboards, destDashboards, dest)
	} else {
		dest["dashboards"] = srcDashboards
	}
}

// mergeEntitiesWhenBothExist merges entities when both src and dest have entities.
func mergeEntitiesWhenBothExist(srcEntities any, destEntities any, dest map[string]any, sourceFile string) {
	stampSourceOnMaps(srcEntities, sourceFile)
	srcSlice, ok1 := srcEntities.([]any)
	destSlice, ok2 := destEntities.([]any)
	if ok1 && ok2 {
		dest["entities"] = append(destSlice, srcSlice...)
	} else {
		dest["entities"] = srcEntities
	}
}

// mergeEntitiesFromSource merges entities from source into destination.
func mergeEntitiesFromSource(srcEntities any, dest map[string]any, sourceFile string) {
	if destEntities, ok := dest["entities"]; ok {
		mergeEntitiesWhenBothExist(srcEntities, destEntities, dest, sourceFile)
	} else {
		stampSourceOnMaps(srcEntities, sourceFile)
		dest["entities"] = srcEntities
	}
}

func mergeFunc(src map[string]any, dest map[string]any, sourceFile string) error {
	if srcActions, ok := src["actions"]; ok {
		mergeActionsFromSource(srcActions, dest, sourceFile)
	}

	if srcDashboards, ok := src["dashboards"]; ok {
		mergeDashboardsFromSource(srcDashboards, dest)
	}

	if srcEntities, ok := src["entities"]; ok {
		mergeEntitiesFromSource(srcEntities, dest, sourceFile)
	}

	return nil
}

var envRegex = regexp.MustCompile(`\${{ *?(\S+) *?}}`)

func justificationDecodeHookFunc(from reflect.Type, to reflect.Type, data any) (any, error) {
	if to.Kind() != reflect.String || from.Kind() != reflect.Bool {
		return data, nil
	}

	if data.(bool) {
		return JustificationRequiredNoTemplate, nil
	}

	return "", nil
}

// envDecodeHookFunc expands ${{ VAR }}. Unset variables become an empty string;
// they are found and reported before decoding, by findUnsetEnvRefs.
func envDecodeHookFunc(from reflect.Type, to reflect.Type, data any) (any, error) {
	if from.Kind() != reflect.String {
		return data, nil
	}

	return expandEnvRefs(data.(string)), nil
}

func expandEnvRefs(value string) string {
	return envRegex.ReplaceAllStringFunc(value, func(match string) string {
		return os.Getenv(envRegex.FindStringSubmatch(match)[1])
	})
}
