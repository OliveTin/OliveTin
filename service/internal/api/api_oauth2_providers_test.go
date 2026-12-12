package api

import (
	"testing"

	config "github.com/OliveTin/OliveTin/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A config reload replaces provider entries with ones that only hold what the
// user wrote, so the login page fills in the built-in title and icon itself.
func TestBuildPublicOAuth2ProvidersListUsesBuiltInDefaults(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AuthOAuth2Providers = map[string]*config.OAuth2Provider{
		"github": {ClientID: "id"},
		"custom": {Title: "Custom", Icon: "key"},
		"broken": nil,
	}

	providers := buildPublicOAuth2ProvidersList(cfg)

	require.Len(t, providers, 2)
	assert.Equal(t, "custom", providers[0].Key)
	assert.Equal(t, "Custom", providers[0].Title)
	assert.Equal(t, "github", providers[1].Key)
	assert.Equal(t, "GitHub", providers[1].Title)
	assert.NotEmpty(t, providers[1].Icon)
	assert.Empty(t, cfg.AuthOAuth2Providers["github"].Title, "the live config is not changed")
}
