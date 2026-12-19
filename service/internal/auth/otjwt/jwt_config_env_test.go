package otjwt

import (
	"os"
	"path/filepath"
	"testing"

	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/OliveTin/OliveTin/internal/configissues"
	"github.com/golang-jwt/jwt/v5"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadJwtConfigFromYaml(t *testing.T, body string) *config.Config {
	t.Helper()
	t.Cleanup(configissues.BeginConfigLoad)

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))

	k := koanf.New(".")
	require.NoError(t, k.Load(file.Provider(path), yaml.Parser()))

	cfg := config.DefaultConfig()
	require.NoError(t, config.AppendSource(cfg, k, path))

	return cfg
}

func signHmacToken(t *testing.T, secret string, claims jwt.MapClaims) string {
	t.Helper()

	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	require.NoError(t, err)

	return token
}

func TestJwtWithUnsetAudienceVariableIsRefused(t *testing.T) {
	require.NoError(t, os.Unsetenv("OLIVETIN_TEST_UNSET_JWT_AUD"))

	cfg := loadJwtConfigFromYaml(t, `
authJwtHmacSecret: "shared-idp-secret"
authJwtAud: "${{ OLIVETIN_TEST_UNSET_JWT_AUD }}"
authJwtHeader: Authorization
authJwtClaimUsername: sub
`)

	token := signHmacToken(t, "shared-idp-secret", jwt.MapClaims{"sub": "admin", "aud": "some-other-app"})

	assert.Nil(t, parseJwt(cfg, token))
}

func TestJwtSignedWithTemplateTextIsRefused(t *testing.T) {
	t.Setenv("OLIVETIN_TEST_JWT_SECRET", "real-secret-value")

	cfg := loadJwtConfigFromYaml(t, `
authJwtHmacSecret: "{{ .Env.OLIVETIN_TEST_JWT_SECRET }}"
authJwtHeader: Authorization
authJwtClaimUsername: sub
`)

	for _, secret := range []string{"{{ .Env.OLIVETIN_TEST_JWT_SECRET }}", "real-secret-value"} {
		token := signHmacToken(t, secret, jwt.MapClaims{"sub": "admin"})
		assert.Nil(t, parseJwt(cfg, token), secret)
	}
}
