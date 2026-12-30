package authpublic

import (
	"testing"

	"github.com/stretchr/testify/assert"

	config "github.com/OliveTin/OliveTin/internal/config"
)

func Test_parseUsergroupLine(t *testing.T) {
	tests := []struct {
		name           string
		usergroupLine  string
		sep            string
		expectedGroups []string
	}{
		{
			name:           "Default separator (space)",
			usergroupLine:  "group1 group2",
			expectedGroups: []string{"group1", "group2"},
		},
		{
			name:           "Comma-separated groups",
			usergroupLine:  "group1 , group2",
			expectedGroups: []string{"group1", "group2"},
			sep:            ",",
		},
		{
			name:           "Multiple spaces",
			usergroupLine:  "group1 , group2      , group3",
			expectedGroups: []string{"group1", "group2", "group3"},
			sep:            ",",
		},
		{
			name:           "Empty usergroup line",
			usergroupLine:  "",
			expectedGroups: []string{},
		},
		{
			name:           "Empty group names",
			usergroupLine:  "|group1| | group3|",
			expectedGroups: []string{"group1", "group3"},
			sep:            "|",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user := &AuthenticatedUser{
				Username:      "testuser",
				UsergroupLine: tt.usergroupLine,
			}

			assert.Equal(t, tt.expectedGroups, user.parseUsergroupLine(tt.sep))
		})
	}
}

func TestEffectivePolicyIsEmptyForGuestWhoMustLogIn(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AuthRequireGuestsToLogin = true
	cfg.DefaultPolicy.ShowDiagnostics = true
	cfg.DefaultPolicy.ShowLogList = true
	cfg.DefaultPolicy.ShowVersionNumber = true
	cfg.DefaultPolicy.ShowConfigReloadStatus = true

	u := &AuthenticatedUser{Username: "guest", Provider: "system"}
	u.BuildUserAcls(cfg)

	assert.False(t, u.EffectivePolicy.ShowDiagnostics)
	assert.False(t, u.EffectivePolicy.ShowLogList)
	assert.False(t, u.EffectivePolicy.ShowVersionNumber)
	assert.False(t, u.EffectivePolicy.ShowConfigReloadStatus)
}

func TestConfigReloadStatusPolicyIsOffByDefault(t *testing.T) {
	cfg := config.DefaultConfig()

	u := &AuthenticatedUser{Username: "guest", Provider: "system"}
	u.BuildUserAcls(cfg)

	assert.True(t, u.EffectivePolicy.ShowDiagnostics)
	assert.False(t, u.EffectivePolicy.ShowConfigReloadStatus)
}

func TestConfigReloadStatusPolicyIsGrantedByAnAcl(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AccessControlLists = []*config.AccessControlList{
		{
			Name:            "config-automation",
			MatchUsergroups: []string{"automation"},
			Policy:          config.ConfigurationPolicy{ShowConfigReloadStatus: true},
		},
	}

	granted := &AuthenticatedUser{Username: "deploybot", UsergroupLine: "automation", Provider: "local"}
	granted.BuildUserAcls(cfg)
	assert.True(t, granted.EffectivePolicy.ShowConfigReloadStatus)

	other := &AuthenticatedUser{Username: "alice", UsergroupLine: "users", Provider: "local"}
	other.BuildUserAcls(cfg)
	assert.False(t, other.EffectivePolicy.ShowConfigReloadStatus)
}
