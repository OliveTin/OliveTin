package otoauth2

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addToUsergroup decides what a user may do, so a session must follow the
// live config: removing it from a provider must take away the group from
// users who are already logged in, not only from new logins.
func TestOAuth2SessionUsesAddToUsergroupFromTheLiveConfig(t *testing.T) {
	h := newTestOAuth2Handler()
	h.cfg.AuthOAuth2Providers["test"].AddToUsergroup = "admins"

	sessionID, err := h.issueOAuthSession("alice", "staff", "test")
	require.NoError(t, err)

	user, found := h.lookupOAuth2UserBySession(sessionID)
	require.True(t, found)
	assert.Equal(t, "staff admins", user.UsergroupLine)

	h.cfg.AuthOAuth2Providers["test"].AddToUsergroup = ""
	user, found = h.lookupOAuth2UserBySession(sessionID)
	require.True(t, found)
	assert.Equal(t, "staff", user.UsergroupLine, "a reload that removes addToUsergroup must take the group away from existing sessions")

	h.cfg.AuthOAuth2Providers["test"].AddToUsergroup = "viewers"
	user, found = h.lookupOAuth2UserBySession(sessionID)
	require.True(t, found)
	assert.Equal(t, "staff viewers", user.UsergroupLine)
}

func TestOAuth2SessionUsesTheLiveUsergroupSeparator(t *testing.T) {
	h := newTestOAuth2Handler()
	h.cfg.AuthOAuth2Providers["test"].AddToUsergroup = "admins"

	sessionID, err := h.issueOAuthSession("alice", "staff", "test")
	require.NoError(t, err)

	h.cfg.AuthHttpHeaderUserGroupSep = ","
	user, found := h.lookupOAuth2UserBySession(sessionID)
	require.True(t, found)
	assert.Equal(t, "staff,admins", user.UsergroupLine)
}
