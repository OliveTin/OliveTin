package config

import (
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

func AppendSource(cfg *Config, k *koanf.Koanf, configPath string) {
	log.WithFields(log.Fields{
		"configPath": configPath,
	}).Info("Appending cfg source")

	if !loadSource(cfg, k, configPath) {
		return
	}

	notifyListeners()
}

// NewKoanfWithEnvironment returns a new koanf instance with the environment
// loaded, ready for the base config file to be loaded on top.
func NewKoanfWithEnvironment() (*koanf.Koanf, error) {
	k := koanf.New(".")
	err := k.Load(env.Provider(".", ".", nil), nil)

	return k, err
}

// ReloadFromFile loads the base config file again, the same way it was loaded
// at startup, and replaces the live config with the result. See ReloadSource.
func ReloadFromFile(cfg *Config, fresh *Config, configPath string) error {
	k, err := NewKoanfWithEnvironment()
	if err != nil {
		return fmt.Errorf("loading environment variables: %w", err)
	}

	if err := k.Load(file.Provider(configPath), yaml.Parser()); err != nil {
		return fmt.Errorf("loading config file %s: %w", configPath, err)
	}

	ReloadSource(cfg, fresh, k, configPath)

	return nil
}

// ReloadSource replaces the live config with one built from scratch, so that
// settings removed from the config files are really removed. Decoding into the
// live config would keep removed values: deleted API keys, passwords, ACL
// permissions and trusted-header settings would stay active, and removing a
// list entry would leave its fields on the entry that took its place.
//
// k must be a new koanf instance that has only just loaded the environment and
// the base config file. If the new config cannot be decoded, the live config is
// left as it was.
func ReloadSource(cfg *Config, fresh *Config, k *koanf.Koanf, configPath string) {
	log.WithFields(log.Fields{
		"configPath": configPath,
	}).Info("Reloading cfg source")

	if !loadSource(fresh, k, configPath) {
		return
	}

	replaceChangedFields(cfg, fresh)

	notifyListeners()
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

func loadSource(cfg *Config, k *koanf.Koanf, configPath string) bool {
	configissues.BeginConfigLoad()
	BeginLoadedSources()
	RecordLoadedSource(configPath)
	stampLoadedConfigSources(k, configPath)
	loadIncludedConfigsFromDir(k, configPath)

	unsetEnv := findUnsetEnvRefs(k.Raw())
	decoded := unmarshalRoot(k, cfg)

	// The decoder keeps the settings it could decode when another setting
	// fails, and at startup that partly decoded config is still used, so its
	// security settings fail closed whether or not decoding succeeded.
	failClosedOnUnsafeSettings(cfg, unsetEnv)
	reportUnsetEnvWarnings(unsetEnv)

	if !decoded {
		return false
	}

	applyStampedSourceFiles(k, cfg)
	afterLoadFinalize(cfg, configPath)

	return true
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

// A decode failure stops AppendSource before the issue list is rebuilt, so the
// issue is published to the live list immediately as well as kept for later
// rebuilds.
func reportDecodeFailure(err error) {
	issue := configissues.Issue{
		Severity: configissues.SeverityError,
		Code:     configissues.CodeConfigDecode,
		Message:  fmt.Sprintf("Configuration could not be decoded: %v", err),
	}
	configissues.ReportSticky(issue)
	configissues.Report(issue)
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

// buildIncludePath constructs the full path to the include directory.
func buildIncludePath(k *koanf.Koanf, baseConfigPath string) string {
	relativeIncludePath := k.String("include")
	return filepath.Join(filepath.Dir(baseConfigPath), relativeIncludePath)
}

// loadAndMergeYamlFiles loads and merges all YAML files from the include directory.
func loadAndMergeYamlFiles(k *koanf.Koanf, includePath string, yamlFiles []string) {
	sort.Strings(yamlFiles)
	for _, filename := range yamlFiles {
		loadAndMergeIncludedFile(k, includePath, filename)
	}
	log.Infof("Finished loading %d included config file(s)", len(yamlFiles))
}

// loadIncludedConfigsFromDir loads configuration files from an include directory and merges them
func loadIncludedConfigsFromDir(k *koanf.Koanf, baseConfigPath string) {
	relativeIncludePath := k.String("include")
	if relativeIncludePath == "" {
		return
	}

	includePath := buildIncludePath(k, baseConfigPath)
	log.WithFields(log.Fields{
		"includePath": includePath,
	}).Infof("Loading included configs from dir")

	yamlFiles, ok := listYamlFiles(includePath)
	if !ok || len(yamlFiles) == 0 {
		return
	}

	loadAndMergeYamlFiles(k, includePath, yamlFiles)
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

func loadAndMergeIncludedFile(k *koanf.Koanf, includePath, filename string) {
	filePath := filepath.Join(includePath, filename)

	if err := k.Load(file.Provider(filePath), yaml.Parser(), koanf.WithMergeFunc(mergeFuncForSource(filePath))); err != nil {
		configissues.ReportSticky(configissues.Issue{
			Severity:   configissues.SeverityError,
			Code:       configissues.CodeIncludeParse,
			Message:    fmt.Sprintf("Included config file could not be loaded: %v", err),
			ConfigFile: filePath,
		})
		log.Errorf("Error loading included config file %s: %v", filePath, err)
		return
	}

	RecordLoadedSource(filePath)

	log.WithFields(log.Fields{
		"filePath": filePath,
	}).Info("Successfully loaded included config file")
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
