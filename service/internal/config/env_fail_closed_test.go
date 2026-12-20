package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OliveTin/OliveTin/internal/configissues"
)

const unsetEnvVar = "OLIVETIN_TEST_DEFINITELY_UNSET"

func loadFailClosedConfig(t *testing.T, body string) *Config {
	t.Helper()

	require.NoError(t, os.Unsetenv(unsetEnvVar))
	t.Cleanup(configissues.BeginConfigLoad)

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))

	k := koanf.New(".")
	require.NoError(t, k.Load(file.Provider(path), yaml.Parser()))

	cfg := DefaultConfig()
	require.NoError(t, loadSource(cfg, k, path))

	return cfg
}

func assertOneErrorIssue(t *testing.T, code string) {
	t.Helper()

	issues := stickyIssuesWithCode(code)
	require.Len(t, issues, 1)
	assert.Equal(t, configissues.SeverityError, issues[0].Severity, issues[0].Message)
}

// withJwtSecret adds a working HMAC secret, unless the setting under test is the
// secret itself, so that the test shows the secret being cleared.
func withJwtSecret(key string, line string) string {
	if key == "authJwtHmacSecret" {
		return line + "\n"
	}
	return "authJwtHmacSecret: shared-idp-secret\n" + line + "\n"
}

func assertJwtAuthOff(t *testing.T, cfg *Config) {
	t.Helper()

	assert.Empty(t, cfg.AuthJwtHmacSecret)
	assert.Empty(t, cfg.AuthJwtCertsURL)
	assert.Empty(t, cfg.AuthJwtPubKeyPath)
}

func TestUnsetEnvInJwtAudienceTurnsOffJwtAuth(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
authJwtHmacSecret: "shared-idp-secret"
authJwtAud: "${{ `+unsetEnvVar+` }}"
authJwtHeader: Authorization
`)

	assertJwtAuthOff(t, cfg)
	assertOneErrorIssue(t, configissues.CodeEnvUnset)
}

func TestUnsetEnvInJwtKeySettingsTurnsOffJwtAuth(t *testing.T) {
	for _, key := range []string{"authJwtHmacSecret", "authJwtCertsUrl", "authJwtPubKeyPath"} {
		t.Run(key, func(t *testing.T) {
			cfg := loadFailClosedConfig(t, withJwtSecret(key, key+`: "${{ `+unsetEnvVar+` }}-suffix"`))

			assertJwtAuthOff(t, cfg)
			assertOneErrorIssue(t, configissues.CodeEnvUnset)
		})
	}
}

func TestUnsetEnvInRequireGuestsToLoginRequiresLogin(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
authRequireGuestsToLogin: ${{ `+unsetEnvVar+` }}
defaultPermissions:
  view: true
  exec: true
`)

	assert.True(t, cfg.AuthRequireGuestsToLogin)
	assert.False(t, cfg.DefaultPermissions.View)
	assert.False(t, cfg.DefaultPermissions.Exec)
	assertOneErrorIssue(t, configissues.CodeEnvUnset)
}

func TestUnsetEnvInFrontendListenAddressRefusesListener(t *testing.T) {
	t.Setenv("PORT", "8080")

	cfg := loadFailClosedConfig(t, `
listenAddressSingleHTTPFrontend: "${{ `+unsetEnvVar+` }}:1337"
`)

	assert.True(t, cfg.FrontendListenerRefused())
	assert.Equal(t, ":1337", cfg.ListenAddressSingleHTTPFrontend, "PORT must not turn the address into a working one")
	assertOneErrorIssue(t, configissues.CodeEnvUnset)
}

func TestFrontendListenerNotRefusedByDefault(t *testing.T) {
	cfg := loadFailClosedConfig(t, `pageTitle: test`)

	assert.False(t, cfg.FrontendListenerRefused())
}

func TestUnsetEnvInPrometheusListenAddressDisablesPrometheus(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
prometheus:
  enabled: true
listenAddressPrometheus: "${{ `+unsetEnvVar+` }}:1341"
`)

	assert.False(t, cfg.Prometheus.Enabled)
	assertOneErrorIssue(t, configissues.CodeEnvUnset)
}

func TestUnsetEnvInWebhookSecretClearsSecret(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
actions:
  - title: first
    shell: echo
  - title: hooked
    shell: echo
    execOnWebhook:
      - authType: bearer
        secret: "keep-me"
      - authType: bearer
        secret: "${{ `+unsetEnvVar+` }}-weak"
`)

	hooks := cfg.Actions[1].ExecOnWebhook
	assert.Equal(t, "keep-me", hooks[0].Secret)
	assert.Empty(t, hooks[1].Secret)
	assertOneErrorIssue(t, configissues.CodeEnvUnset)
}

func TestUnsetEnvInOAuth2ClientSettingsRemovesProvider(t *testing.T) {
	for _, key := range []string{"clientSecret", "clientId"} {
		t.Run(key, func(t *testing.T) {
			cfg := loadFailClosedConfig(t, `
authOAuth2Providers:
  github:
    clientId: id
    clientSecret: secret
  broken:
    `+key+`: "${{ `+unsetEnvVar+` }}"
`)

			assert.Contains(t, cfg.AuthOAuth2Providers, "github")
			assert.NotContains(t, cfg.AuthOAuth2Providers, "broken")
			assertOneErrorIssue(t, configissues.CodeEnvUnset)
		})
	}
}

func TestUnsetEnvInOrdinaryKeyIsWarning(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
pageTitle: "OliveTin ${{ `+unsetEnvVar+` }}"
`)

	assert.Equal(t, "OliveTin ", cfg.PageTitle)

	issues := stickyIssuesWithCode(configissues.CodeEnvUnset)
	require.Len(t, issues, 1)
	assert.Equal(t, configissues.SeverityWarning, issues[0].Severity)
}

func TestTemplateTextInJwtSettingsTurnsOffJwtAuth(t *testing.T) {
	for _, key := range []string{"authJwtHmacSecret", "authJwtAud"} {
		t.Run(key, func(t *testing.T) {
			cfg := loadFailClosedConfig(t, withJwtSecret(key, key+`: "{{ .Env.OLIVETIN_JWT_SECRET }}"`))

			assertJwtAuthOff(t, cfg)
			assertOneErrorIssue(t, configissues.CodeSecretTemplateText)
		})
	}
}

func TestTemplateTextInWebhookSecretClearsSecret(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
actions:
  - title: hooked
    shell: echo
    execOnWebhook:
      - authType: bearer
        secret: "{{ .Env.HOOK_SECRET }}"
`)

	assert.Empty(t, cfg.Actions[0].ExecOnWebhook[0].Secret)
	assertOneErrorIssue(t, configissues.CodeSecretTemplateText)
}

func TestTemplateTextInOAuth2ClientSecretRemovesProvider(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
authOAuth2Providers:
  github:
    clientId: id
    clientSecret: "{{ .Env.GITHUB_SECRET }}"
`)

	assert.NotContains(t, cfg.AuthOAuth2Providers, "github")
	assertOneErrorIssue(t, configissues.CodeSecretTemplateText)
}

// loadConfigThatFailsToDecode loads a config that cannot be decoded. At startup
// the partly decoded config is still used, so its security settings must fail
// closed as well.
func loadConfigThatFailsToDecode(t *testing.T, body string) *Config {
	t.Helper()

	require.NoError(t, os.Unsetenv(unsetEnvVar))
	t.Cleanup(configissues.BeginConfigLoad)

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(body+"\nlogHistoryLimit: invalid\n"), 0o600))

	k := koanf.New(".")
	require.NoError(t, k.Load(file.Provider(path), yaml.Parser()))

	cfg := DefaultConfig()
	require.Error(t, loadSource(cfg, k, path))

	return cfg
}

func TestUnsetEnvInFrontendListenAddressRefusesListenerWhenDecodeFails(t *testing.T) {
	cfg := loadConfigThatFailsToDecode(t, `listenAddressSingleHTTPFrontend: "${{ `+unsetEnvVar+` }}:1337"`)

	assert.True(t, cfg.FrontendListenerRefused())
}

func TestUnsetEnvInSecuritySettingsFailsClosedWhenDecodeFails(t *testing.T) {
	cfg := loadConfigThatFailsToDecode(t, `
authRequireGuestsToLogin: ${{ `+unsetEnvVar+` }}
authJwtHmacSecret: "${{ `+unsetEnvVar+` }}-weak"
prometheus:
  enabled: true
listenAddressPrometheus: "${{ `+unsetEnvVar+` }}:1341"
authOAuth2Providers:
  broken:
    clientId: id
    clientSecret: "${{ `+unsetEnvVar+` }}"
actions:
  - title: hooked
    shell: echo
    execOnWebhook:
      - authType: bearer
        secret: "${{ `+unsetEnvVar+` }}-weak"
`)

	assert.True(t, cfg.AuthRequireGuestsToLogin)
	assertJwtAuthOff(t, cfg)
	assert.False(t, cfg.Prometheus.Enabled)
	assert.NotContains(t, cfg.AuthOAuth2Providers, "broken")
	assert.Empty(t, cfg.Actions[0].ExecOnWebhook[0].Secret)
}

// Provider names are map keys, which are matched exactly when decoding, so
// providers whose names differ only in case are different providers.
func TestUnsetEnvInOAuth2ProviderRemovesOnlyThatProviderWhenNamesDifferInCase(t *testing.T) {
	// Map iteration order is random, so load several times.
	for range 20 {
		cfg := loadFailClosedConfig(t, `
authOAuth2Providers:
  Prod:
    clientId: id
    clientSecret: "${{ `+unsetEnvVar+` }}"
  prod:
    clientId: id
    clientSecret: secret
`)

		require.NotContains(t, cfg.AuthOAuth2Providers, "Prod")
		require.Contains(t, cfg.AuthOAuth2Providers, "prod")
	}
}

func TestUnsetEnvMatchesConfigFieldNamesWithoutRegardToCase(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
authoauth2providers:
  Prod:
    clientid: id
    CLIENTSECRET: "${{ `+unsetEnvVar+` }}"
`)

	assert.NotContains(t, cfg.AuthOAuth2Providers, "Prod")
	assertOneErrorIssue(t, configissues.CodeEnvUnset)
}

func TestUnsetEnvInDashboardInlineActionWebhookSecretClearsSecret(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
dashboards:
  - title: top
    contents:
      - title: direct
        inlineAction:
          shell: echo direct
          execOnWebhook:
            - authType: bearer
              secret: "${{ `+unsetEnvVar+` }}-weak"
      - title: folder
        contents:
          - title: nested
            inlineAction:
              shell: echo nested
              execOnWebhook:
                - authType: bearer
                  secret: "keep-me"
                - authType: bearer
                  secret: "${{ `+unsetEnvVar+` }}-weak"
`)

	direct := cfg.Dashboards[0].Contents[0].InlineAction
	nested := cfg.Dashboards[0].Contents[1].Contents[0].InlineAction
	assert.Empty(t, direct.ExecOnWebhook[0].Secret)
	assert.Equal(t, "keep-me", nested.ExecOnWebhook[0].Secret)
	assert.Empty(t, nested.ExecOnWebhook[1].Secret)
	assert.Len(t, stickyIssuesWithCode(configissues.CodeEnvUnset), 2)

	for _, action := range cfg.Actions {
		for _, hook := range action.ExecOnWebhook {
			assert.NotEqual(t, "-weak", hook.Secret)
		}
	}
}

func TestTemplateTextInDashboardInlineActionWebhookSecretClearsSecret(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
dashboards:
  - title: top
    contents:
      - title: direct
        inlineAction:
          shell: echo direct
          execOnWebhook:
            - authType: bearer
              secret: "{{ .Env.HOOK_SECRET }}"
`)

	assert.Empty(t, cfg.Dashboards[0].Contents[0].InlineAction.ExecOnWebhook[0].Secret)
	assertOneErrorIssue(t, configissues.CodeSecretTemplateText)
}

func TestUnsetEnvInIncludedWebhookSecretsClearsSecrets(t *testing.T) {
	require.NoError(t, os.Unsetenv(unsetEnvVar))
	t.Cleanup(configissues.BeginConfigLoad)

	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "conf.d"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "conf.d", "hooks.yaml"), []byte(`
actions:
  - title: included
    shell: echo
    execOnWebhook:
      - authType: bearer
        secret: "${{ `+unsetEnvVar+` }}-weak"
dashboards:
  - title: included
    contents:
      - title: inline
        inlineAction:
          shell: echo inline
          execOnWebhook:
            - authType: bearer
              secret: "${{ `+unsetEnvVar+` }}-weak"
`), 0o600))

	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
include: conf.d
actions:
  - title: base
    shell: echo
    execOnWebhook:
      - authType: bearer
        secret: "keep-me"
dashboards:
  - title: base
    contents:
      - title: plain
`), 0o600))

	k := koanf.New(".")
	require.NoError(t, k.Load(file.Provider(path), yaml.Parser()))

	cfg := DefaultConfig()
	require.NoError(t, loadSource(cfg, k, path))

	secrets := []string{}
	for _, action := range cfg.Actions {
		for _, hook := range action.ExecOnWebhook {
			secrets = append(secrets, hook.Secret)
		}
	}
	assert.ElementsMatch(t, []string{"keep-me", "", ""}, secrets)
}

// The decoder accepts a single mapping, or a single value, where a list is
// expected, and decodes it as a list of one.
func TestUnsetEnvInSingletonWebhookSecretClearsSecret(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
actions:
  - title: hooked
    shell: echo
    execOnWebhook:
      authType: bearer
      secret: "${{ `+unsetEnvVar+` }}-weak"
`)

	require.Len(t, cfg.Actions[0].ExecOnWebhook, 1)
	assert.Empty(t, cfg.Actions[0].ExecOnWebhook[0].Secret)
	assertOneErrorIssue(t, configissues.CodeEnvUnset)
}

func TestUnsetEnvInWebhookSecretsInSingletonListsClearsSecrets(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
actions:
  title: hooked
  shell: echo
  execOnWebhook:
    authType: bearer
    secret: "${{ `+unsetEnvVar+` }}-weak"
dashboards:
  title: top
  contents:
    title: direct
    inlineAction:
      shell: echo direct
      execOnWebhook:
        authType: bearer
        secret: "${{ `+unsetEnvVar+` }}-weak"
`)

	hooked := cfg.Actions[0].ExecOnWebhook
	inline := cfg.Dashboards[0].Contents[0].InlineAction.ExecOnWebhook
	require.Len(t, hooked, 1)
	require.Len(t, inline, 1)
	assert.Empty(t, hooked[0].Secret)
	assert.Empty(t, inline[0].Secret)
	assert.Len(t, stickyIssuesWithCode(configissues.CodeEnvUnset), 2)
}

func TestUnsetEnvInSingleValueListIsFoundAtFirstElement(t *testing.T) {
	require.NoError(t, os.Unsetenv(unsetEnvVar))

	refs := findUnsetEnvRefs(map[string]any{
		"actions": map[string]any{"exec": "${{ " + unsetEnvVar + " }}"},
	})

	assert.Contains(t, refs, "actions.0.exec.0")
}

// The decoder also accepts a list of mappings where a mapping is expected, and
// merges them.
func TestUnsetEnvInOAuth2ProvidersWrittenAsListRemovesProvider(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
authOAuth2Providers:
  - github:
      clientId: id
      clientSecret: secret
  - broken:
      clientId: id
      clientSecret: "${{ `+unsetEnvVar+` }}"
`)

	assert.Contains(t, cfg.AuthOAuth2Providers, "github")
	assert.NotContains(t, cfg.AuthOAuth2Providers, "broken")
	assertOneErrorIssue(t, configissues.CodeEnvUnset)
}

const providerNameEnvVar = "OLIVETIN_TEST_PROVIDER_NAME"

// Map keys are expanded too, so a provider is matched by its expanded name.
func TestUnsetEnvInOAuth2ProviderNamedByEnvRemovesProvider(t *testing.T) {
	t.Setenv(providerNameEnvVar, "Prod")

	cfg := loadFailClosedConfig(t, `
authOAuth2Providers:
  github:
    clientId: id
    clientSecret: secret
  "${{ `+providerNameEnvVar+` }}":
    clientId: id
    clientSecret: "${{ `+unsetEnvVar+` }}"
`)

	assert.Contains(t, cfg.AuthOAuth2Providers, "github")
	assert.NotContains(t, cfg.AuthOAuth2Providers, "Prod")
	assertOneErrorIssue(t, configissues.CodeEnvUnset)
}

func TestUnsetEnvInOAuth2ProviderNameRemovesProvider(t *testing.T) {
	for name, key := range map[string]string{"": "${{ " + unsetEnvVar + " }}", "-prod": "${{ " + unsetEnvVar + " }}-prod"} {
		t.Run(key, func(t *testing.T) {
			cfg := loadFailClosedConfig(t, `
authOAuth2Providers:
  github:
    clientId: id
    clientSecret: secret
  "`+key+`":
    clientId: id
    clientSecret: secret
`)

			assert.Contains(t, cfg.AuthOAuth2Providers, "github")
			assert.NotContains(t, cfg.AuthOAuth2Providers, name)
			assertOneErrorIssue(t, configissues.CodeEnvUnset)
		})
	}
}

// A provider name can contain dots, so a provider named prod.clientSecret must
// not be mistaken for the clientSecret setting of a provider named prod.
func TestUnsetEnvInOAuth2ProviderIsNotTakenByProviderWithDottedName(t *testing.T) {
	// Map iteration order is random, so load several times.
	for range 30 {
		cfg := loadFailClosedConfig(t, `
authOAuth2Providers:
  prod:
    clientId: id
    clientSecret: "${{ `+unsetEnvVar+` }}-weak"
  prod.clientSecret:
    clientId: id
    clientSecret: secret
`)

		require.NotContains(t, cfg.AuthOAuth2Providers, "prod")
		require.Contains(t, cfg.AuthOAuth2Providers, "prod.clientSecret")
	}
}

const secondUnsetEnvVar = "OLIVETIN_TEST_DEFINITELY_UNSET_TOO"

// Two provider names that expand to the same name decode to one provider, so
// the unset variables in both are reported, not just one of them.
func TestUnsetEnvInOAuth2ProvidersExpandingToSameNameReportsEach(t *testing.T) {
	t.Setenv(providerNameEnvVar, "prod")
	require.NoError(t, os.Unsetenv(secondUnsetEnvVar))

	cfg := loadFailClosedConfig(t, `
authOAuth2Providers:
  prod:
    clientId: id
    clientSecret: "${{ `+unsetEnvVar+` }}"
  "${{ `+providerNameEnvVar+` }}":
    clientId: id
    clientSecret: "${{ `+secondUnsetEnvVar+` }}"
`)

	assert.NotContains(t, cfg.AuthOAuth2Providers, "prod")
	issues := stickyIssuesWithCode(configissues.CodeEnvUnset)
	require.Len(t, issues, 2)
	assert.ElementsMatch(t, []string{unsetEnvVar, secondUnsetEnvVar}, []string{issues[0].Source, issues[1].Source})
}

// A top-level key written with dots is not a setting the decoder knows, so it
// is not mistaken for the setting of the provider its dots spell out.
func TestUnsetEnvInDottedTopLevelKeyDoesNotRemoveProvider(t *testing.T) {
	cfg := loadFailClosedConfig(t, `
authOAuth2Providers.prod.clientSecret: "${{ `+unsetEnvVar+` }}"
authOAuth2Providers:
  prod:
    clientId: id
    clientSecret: secret
`)

	require.Contains(t, cfg.AuthOAuth2Providers, "prod")
	assert.Equal(t, "secret", cfg.AuthOAuth2Providers["prod"].ClientSecret)
	issues := stickyIssuesWithCode(configissues.CodeEnvUnset)
	require.Len(t, issues, 1)
	assert.Equal(t, configissues.SeverityWarning, issues[0].Severity)
}
