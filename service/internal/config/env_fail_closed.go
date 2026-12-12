package config

import (
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"

	"github.com/OliveTin/OliveTin/internal/configissues"
)

// unsetEnvRef is a config value that refers to an environment variable that is
// not set. ${{ VAR }} is expanded to an empty string while decoding, and the
// decoder does not know which setting it is decoding, so the raw config is
// scanned first to find out.
type unsetEnvRef struct {
	key      string
	variable string
}

// unsetEnvRefs is keyed by config path, for example
// actions.0.execOnWebhook.1.secret. The decoder matches config field names
// without regard to case, so field names in the path are spelled as in the
// koanf tags, whatever case the config file uses. Map keys, such as OAuth2
// provider names, are matched exactly by the decoder, so they are kept as they
// are written, after ${{ VAR }} is expanded in them as the decoder does.
//
// Map keys are chosen by the user and can contain dots, so every path is built
// with joinConfigPath, which escapes each part. A provider named
// prod.clientSecret then has a different path from the clientSecret setting of
// a provider named prod.
//
// Two raw map keys can expand to the same name, so a path can hold more than
// one reference, and each one is reported.
type unsetEnvRefs map[string][]unsetEnvRef

var configType = reflect.TypeFor[Config]()

func findUnsetEnvRefs(raw map[string]any) unsetEnvRefs {
	refs := unsetEnvRefs{}
	collectUnsetEnvFromMap("", raw, configType, refs)
	return refs
}

// typ is the type the value is decoded into, or nil when it is not known.
func collectUnsetEnv(path string, value any, typ reflect.Type, refs unsetEnvRefs) {
	// The decoder accepts a single mapping or value where a list is expected,
	// and decodes it as a list of one.
	if elemType, single := singleValueForList(value, typ); single {
		collectUnsetEnv(joinConfigPath(path, "0"), value, elemType, refs)
		return
	}

	collectUnsetEnvByKind(path, value, typ, refs)
}

func collectUnsetEnvByKind(path string, value any, typ reflect.Type, refs unsetEnvRefs) {
	switch v := value.(type) {
	case map[string]any:
		collectUnsetEnvFromMap(path, v, typ, refs)
	case []any:
		collectUnsetEnvFromSlice(path, v, typ, refs)
	case string:
		collectUnsetEnvFromString(path, v, refs)
	}
}

func singleValueForList(value any, typ reflect.Type) (reflect.Type, bool) {
	if _, isList := value.([]any); isList || value == nil {
		return nil, false
	}

	elemType := sliceElemType(typ)
	return elemType, elemType != nil
}

func collectUnsetEnvFromMap(path string, values map[string]any, typ reflect.Type, refs unsetEnvRefs) {
	for key, value := range values {
		name, valueType := decodedChild(typ, key)
		if isMapType(typ) {
			collectUnsetEnvInMapKey(joinConfigPath(path, name), joinConfigPath(path, key), key, refs)
		}
		collectUnsetEnv(joinConfigPath(path, name), value, valueType, refs)
	}
}

// A map key that uses an unset variable is recorded at the path of its entry,
// so that the entry, such as an OAuth2 provider, can be turned off.
func collectUnsetEnvInMapKey(entryPath string, rawPath string, key string, refs unsetEnvRefs) {
	if variable := firstUnsetEnvVariable(key); variable != "" {
		refs.add(entryPath, unsetEnvRef{key: rawPath, variable: variable})
	}
}

// The decoder also accepts a list of mappings where a mapping is expected, and
// merges them into one, so each element is walked at the same path.
func collectUnsetEnvFromSlice(path string, values []any, typ reflect.Type, refs unsetEnvRefs) {
	if isMapType(typ) {
		for _, value := range values {
			collectUnsetEnv(path, value, typ, refs)
		}
		return
	}

	elemType := sliceElemType(typ)
	for idx, value := range values {
		collectUnsetEnv(joinConfigPath(path, strconv.Itoa(idx)), value, elemType, refs)
	}
}

func collectUnsetEnvFromString(path string, value string, refs unsetEnvRefs) {
	if variable := firstUnsetEnvVariable(value); variable != "" {
		refs.add(path, unsetEnvRef{key: path, variable: variable})
	}
}

func (refs unsetEnvRefs) add(path string, ref unsetEnvRef) {
	refs[path] = append(refs[path], ref)
}

func derefType(typ reflect.Type) reflect.Type {
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	return typ
}

func isMapType(typ reflect.Type) bool {
	typ = derefType(typ)
	return typ != nil && typ.Kind() == reflect.Map
}

func sliceElemType(typ reflect.Type) reflect.Type {
	typ = derefType(typ)
	if typ == nil || typ.Kind() != reflect.Slice {
		return nil
	}
	return typ.Elem()
}

// decodedChild returns the name of key as the decoder sees it, and the type its
// value is decoded into. A key that is not a known field keeps its spelling. Map
// keys, such as OAuth2 provider names, are expanded by the decoder like values.
func decodedChild(typ reflect.Type, key string) (string, reflect.Type) {
	typ = derefType(typ)
	if typ == nil {
		return key, nil
	}

	switch typ.Kind() {
	case reflect.Struct:
		return structFieldChild(typ, key)
	case reflect.Map:
		return expandEnvRefs(key), typ.Elem()
	}

	return key, nil
}

func structFieldChild(typ reflect.Type, key string) (string, reflect.Type) {
	for field := range typ.Fields() {
		if name := decodedFieldName(field); strings.EqualFold(name, key) {
			return name, field.Type
		}
	}
	return key, nil
}

func decodedFieldName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("koanf"), ",")
	if name == "" {
		return field.Name
	}
	return name
}

// joinConfigPath adds key to path as one part, escaping any dot or backslash
// in key, so that different settings never share a path.
func joinConfigPath(path string, key string) string {
	key = configPathEscaper.Replace(key)
	if path == "" {
		return key
	}
	return path + "." + key
}

var configPathEscaper = strings.NewReplacer(`\`, `\\`, ".", `\.`)

func firstUnsetEnvVariable(value string) string {
	for _, match := range envRegex.FindAllStringSubmatch(value, -1) {
		if _, set := os.LookupEnv(match[1]); !set {
			return match[1]
		}
	}
	return ""
}

// take removes and returns the references for a config path, so that the
// settings that are handled here are not reported a second time as warnings.
func (refs unsetEnvRefs) take(path string) []unsetEnvRef {
	found := refs[path]
	delete(refs, path)
	return found
}

// takeAny is take for several settings that turn off the same feature. Every
// setting found is reported.
func (refs unsetEnvRefs) takeAny(consequence string, paths ...string) bool {
	found := false
	for _, path := range paths {
		for _, ref := range refs.take(path) {
			reportUnsetSecuritySetting(ref, consequence)
			found = true
		}
	}
	return found
}

func reportUnsetEnvWarnings(refs unsetEnvRefs) {
	for _, pathRefs := range refs {
		reportUnsetEnvWarningsAt(pathRefs)
	}
}

func reportUnsetEnvWarningsAt(refs []unsetEnvRef) {
	for _, ref := range refs {
		configissues.ReportSticky(configissues.Issue{
			Severity: configissues.SeverityWarning,
			Code:     configissues.CodeEnvUnset,
			Message:  fmt.Sprintf("Config file references unset environment variable %q", ref.variable),
			Source:   ref.variable,
		})
	}
}

func reportUnsetSecuritySetting(ref unsetEnvRef, consequence string) {
	configissues.ReportSticky(configissues.Issue{
		Severity: configissues.SeverityError,
		Code:     configissues.CodeEnvUnset,
		Message:  fmt.Sprintf("%s uses unset environment variable %q, so %s", ref.key, ref.variable, consequence),
		Source:   ref.variable,
	})
}

func reportSecretTemplateText(key string, consequence string) {
	configissues.ReportSticky(configissues.Issue{
		Severity: configissues.SeverityError,
		Code:     configissues.CodeSecretTemplateText,
		Message: fmt.Sprintf("%s contains template text ({{ ... }}), which is not expanded in this setting, so %s. "+
			"Use ${{ VAR }} to read an environment variable", key, consequence),
		Source: key,
	})
}

func hasTemplateText(value string) bool {
	return strings.Contains(value, "{{")
}

// failClosedOnUnsafeSettings turns off a feature when one of its security
// settings refers to an unset environment variable, or holds template text that
// would otherwise be used as a secret. Expanding the variable to an empty string
// would loosen these settings: an empty audience skips the audience check, an
// empty host listens on every interface, and so on. OliveTin keeps running, and
// each problem is reported as an error on the Diagnostics page.
func failClosedOnUnsafeSettings(cfg *Config, refs unsetEnvRefs) {
	failClosedJwt(cfg, refs)
	failClosedGuestLogin(cfg, refs)
	failClosedListeners(cfg, refs)
	failClosedOAuth2Providers(cfg, refs)
	failClosedWebhooks(cfg, refs)
}

const jwtOff = "JWT authentication is turned off"

func failClosedJwt(cfg *Config, refs unsetEnvRefs) {
	unset := refs.takeAny(jwtOff, "authJwtAud", "authJwtHmacSecret", "authJwtCertsUrl", "authJwtPubKeyPath")
	templated := jwtSettingsHaveTemplateText(cfg)

	if unset || templated {
		cfg.AuthJwtHmacSecret = ""
		cfg.AuthJwtCertsURL = ""
		cfg.AuthJwtPubKeyPath = ""
	}
}

func jwtSettingsHaveTemplateText(cfg *Config) bool {
	found := false
	for key, value := range map[string]string{"authJwtHmacSecret": cfg.AuthJwtHmacSecret, "authJwtAud": cfg.AuthJwtAud} {
		if hasTemplateText(value) {
			reportSecretTemplateText(key, jwtOff)
			found = true
		}
	}
	return found
}

func failClosedGuestLogin(cfg *Config, refs unsetEnvRefs) {
	if refs.takeAny("guests must log in", "authRequireGuestsToLogin") {
		cfg.AuthRequireGuestsToLogin = true
	}
}

func failClosedListeners(cfg *Config, refs unsetEnvRefs) {
	if refs.takeAny("OliveTin will not start", "listenAddressSingleHTTPFrontend") {
		cfg.frontendListenerRefused = true
	}

	if refs.takeAny("the Prometheus listener is not started", "listenAddressPrometheus") {
		cfg.Prometheus.Enabled = false
	}
}

func failClosedOAuth2Providers(cfg *Config, refs unsetEnvRefs) {
	for name, provider := range cfg.AuthOAuth2Providers {
		if oauth2ProviderIsUnsafe(name, provider, refs) {
			delete(cfg.AuthOAuth2Providers, name)
		}
	}
}

func oauth2ProviderIsUnsafe(name string, provider *OAuth2Provider, refs unsetEnvRefs) bool {
	path := joinConfigPath("authOAuth2Providers", name)
	secretPath := joinConfigPath(path, "clientSecret")
	consequence := fmt.Sprintf("OAuth2 provider %q is turned off", name)
	unset := refs.takeAny(consequence, path, joinConfigPath(path, "clientId"), secretPath)

	if provider != nil && hasTemplateText(provider.ClientSecret) {
		reportSecretTemplateText(secretPath, consequence)
		return true
	}

	return unset
}

// Actions are defined in the actions list, including actions from included
// files, which are appended to it before decoding, and as inline actions in
// dashboards, which Sanitize later adds to the actions list.
func failClosedWebhooks(cfg *Config, refs unsetEnvRefs) {
	for actionIdx, action := range cfg.Actions {
		failClosedActionWebhooks(action, fmt.Sprintf("actions.%d", actionIdx), refs)
	}

	failClosedDashboardWebhooks(cfg.Dashboards, "dashboards", refs)
}

func failClosedDashboardWebhooks(components []*DashboardComponent, path string, refs unsetEnvRefs) {
	for idx, component := range components {
		if component == nil {
			continue
		}

		componentPath := fmt.Sprintf("%s.%d", path, idx)
		failClosedActionWebhooks(component.InlineAction, componentPath+".inlineAction", refs)
		failClosedDashboardWebhooks(component.Contents, componentPath+".contents", refs)
	}
}

func failClosedActionWebhooks(action *Action, path string, refs unsetEnvRefs) {
	if action == nil {
		return
	}

	for hookIdx := range action.ExecOnWebhook {
		failClosedWebhook(&action.ExecOnWebhook[hookIdx], fmt.Sprintf("%s.execOnWebhook.%d.secret", path, hookIdx), refs)
	}
}

// A webhook that needs a secret refuses every request when the secret is empty.
func failClosedWebhook(hook *WebhookConfig, path string, refs unsetEnvRefs) {
	const consequence = "the webhook refuses every request"
	unset := refs.takeAny(consequence, path)

	if hasTemplateText(hook.Secret) {
		reportSecretTemplateText(path, consequence)
		unset = true
	}

	if unset {
		hook.Secret = ""
	}
}

// FrontendListenerRefused is true when listenAddressSingleHTTPFrontend refers to
// an unset environment variable. OliveTin then refuses to start, rather than
// listen on an address that was not intended, such as every interface.
func (cfg *Config) FrontendListenerRefused() bool {
	return cfg.frontendListenerRefused
}
