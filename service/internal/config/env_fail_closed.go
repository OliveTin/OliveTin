package config

import (
	"fmt"
	"os"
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

// unsetEnvRefs is keyed by the lower-cased config path, for example
// actions.0.execonwebhook.1.secret, because config keys are matched without
// regard to case when decoding.
type unsetEnvRefs map[string]unsetEnvRef

func findUnsetEnvRefs(raw map[string]any) unsetEnvRefs {
	refs := unsetEnvRefs{}
	collectUnsetEnvFromMap("", raw, refs)
	return refs
}

func collectUnsetEnv(path string, value any, refs unsetEnvRefs) {
	switch v := value.(type) {
	case map[string]any:
		collectUnsetEnvFromMap(path, v, refs)
	case []any:
		collectUnsetEnvFromSlice(path, v, refs)
	case string:
		collectUnsetEnvFromString(path, v, refs)
	}
}

func collectUnsetEnvFromMap(path string, values map[string]any, refs unsetEnvRefs) {
	for key, value := range values {
		collectUnsetEnv(joinConfigPath(path, key), value, refs)
	}
}

func collectUnsetEnvFromSlice(path string, values []any, refs unsetEnvRefs) {
	for idx, value := range values {
		collectUnsetEnv(joinConfigPath(path, strconv.Itoa(idx)), value, refs)
	}
}

func collectUnsetEnvFromString(path string, value string, refs unsetEnvRefs) {
	if variable := firstUnsetEnvVariable(value); variable != "" {
		refs[strings.ToLower(path)] = unsetEnvRef{key: path, variable: variable}
	}
}

func joinConfigPath(path string, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func firstUnsetEnvVariable(value string) string {
	for _, match := range envRegex.FindAllStringSubmatch(value, -1) {
		if _, set := os.LookupEnv(match[1]); !set {
			return match[1]
		}
	}
	return ""
}

// take removes and returns the reference for a config path, so that the
// settings that are handled here are not reported a second time as warnings.
func (refs unsetEnvRefs) take(path string) (unsetEnvRef, bool) {
	key := strings.ToLower(path)
	ref, found := refs[key]
	delete(refs, key)
	return ref, found
}

// takeAny is take for several settings that turn off the same feature. Every
// setting found is reported.
func (refs unsetEnvRefs) takeAny(consequence string, paths ...string) bool {
	found := false
	for _, path := range paths {
		if ref, ok := refs.take(path); ok {
			reportUnsetSecuritySetting(ref, consequence)
			found = true
		}
	}
	return found
}

func reportUnsetEnvWarnings(refs unsetEnvRefs) {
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
	path := "authOAuth2Providers." + name
	consequence := fmt.Sprintf("OAuth2 provider %q is turned off", name)
	unset := refs.takeAny(consequence, path+".clientId", path+".clientSecret")

	if provider != nil && hasTemplateText(provider.ClientSecret) {
		reportSecretTemplateText(path+".clientSecret", consequence)
		return true
	}

	return unset
}

func failClosedWebhooks(cfg *Config, refs unsetEnvRefs) {
	for actionIdx, action := range cfg.Actions {
		if action == nil {
			continue
		}
		for hookIdx := range action.ExecOnWebhook {
			failClosedWebhook(&action.ExecOnWebhook[hookIdx], fmt.Sprintf("actions.%d.execOnWebhook.%d.secret", actionIdx, hookIdx), refs)
		}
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
